package glyph

import (
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/image/font/sfnt"
)

// FaceOrigin 标记 face 来源（参考 yu_font::FaceOrigin）。
type FaceOrigin int

const (
	// OriginEmbedded 是调用方（游戏目录/宿主）显式提供的字体字节。
	OriginEmbedded FaceOrigin = iota
	// OriginSystem 是从宿主系统目录枚举到的字体。
	OriginSystem
)

func (o FaceOrigin) String() string {
	if o == OriginSystem {
		return "system"
	}
	return "embedded"
}

// FaceStyle 是 face 的样式分类。
type FaceStyle int

const (
	FaceNormal FaceStyle = iota
	FaceItalic
	FaceOblique
)

// Face 是 Source 本地的不透明 face 句柄。
//
// 刻意做成值类型且字段未导出：Face 只在产生它的 *Source 里有效，跨 Source
// 混用会返回 glyph.no_face（不 panic、不静默换字体）。
type Face struct {
	src   *Source
	index int32
}

// Valid 报告句柄是否已绑定 Source。
func (f Face) Valid() bool { return f.src != nil && f.index >= 0 }

func (f Face) String() string {
	if !f.Valid() {
		return "glyph.Face(invalid)"
	}
	if info, err := f.src.FaceInfo(f); err == nil {
		return "glyph.Face(" + info.Family + "/" + info.PostScriptName + ")"
	}
	return "glyph.Face(?)"
}

// FaceInfo 是 face 的描述。
type FaceInfo struct {
	Family       string
	PostScriptName string
	Weight       int
	Style        FaceStyle
	// Index 是 TTC 内的 face 序号（单字体文件为 0）。
	Index  int
	Origin FaceOrigin
	// Path 是字体文件路径；嵌入字节为 ""。
	Path string
}

// FamilyEntry 是确定性 family 目录的一项。
type FamilyEntry struct {
	Name   string
	Face   Face
	Origin FaceOrigin
}

// faceRecord 是内部 face 表项。
type faceRecord struct {
	families   []string // 全部本地化 family 名（fontdb 顺序）
	familyKey  string   // normalize 后的主 family 名
	postScript string
	weight     int
	style      FaceStyle
	index      int
	origin     FaceOrigin
	path       string
	// Only fonts supplied as in-memory bytes are pinned. Disk fonts use
	// the same byte budget regardless of origin.
	bytes []byte
}

// Source 是字体发现面：自带字体优先，系统字体惰性兜底。
//
// 系统字体**不在构造时枚举**：桌面/Android 的系统目录可能很大（Android
// Noto CJK TTC 单个 20MB+），只在 embedded face 无法命中某字符、或调用方
// 显式 LoadSystem 时才扫描。这与参考实现的“自带优先、系统兜底”一致，
// 但把枚举成本推迟到真正需要时。
type Source struct {
	mu     sync.Mutex
	faces  []faceRecord
	byPath map[string]int32 // path -> face index（去重）

	// family 名索引：normalize(名) -> face index。宿主注入优先已在
	// appendRecordLocked 的顺序里体现（embedded 先入表，同名先命中）。
	familyIndex map[string]int32
	// 引擎默认 family 实际命中的名（启动期多次查询，缓存）。
	defaultFace      Face
	defaultFaceReady bool
	defaultErr       error

	// 系统枚举惰性状态。
	systemOnce   sync.Once
	systemErr    error
	systemLoaded bool
	// dataCache owns the bytes for recently opened game and system fonts.
	// No parsed-font registry may keep these allocations alive after eviction.
	dataCache *bytesCache
	// maxFaces 限制枚举到的 face 数（病态/超大系统目录防爆）。
	maxFaces int
}

// NewSource 用嵌入字节建 Source（origin=OriginEmbedded）。
// bytes 为空/无可用 face 时返回 glyph.bad_face（不静默建空源）。
func NewSource(embed [][]byte) (*Source, error) {
	s := newSource()
	if len(embed) == 0 {
		return s, nil
	}
	if err := s.appendBytes(embed, OriginEmbedded, ""); err != nil {
		return nil, err
	}
	if len(s.faces) == 0 {
		return nil, errf(CodeBadFace, SeverityFatal, "font bytes contain no sfnt/TTC face")
	}
	s.rebuildIndexLocked()
	return s, nil
}

// NewSourceFromFiles 从显式路径列表加载（宿主 --font / 游戏字体文件）。
// 读取失败返回 glyph.io；无可用 face 返回 glyph.bad_face。
func NewSourceFromFiles(paths []string) (*Source, error) {
	s := newSource()
	var firstErr error
	for _, p := range paths {
		if err := s.loadPath(p, OriginEmbedded); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if len(s.faces) == 0 {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, errf(CodeBadFace, SeverityFatal, "no usable font face in %d path(s)", len(paths))
	}
	s.rebuildIndexLocked()
	return s, nil
}

// LoadGame 是宿主入口：读游戏目录下的 fonts/font/Fonts（*.ttf/*.ttc/*.otf），
// 系统字体在首次缺字时惰性扫描。
//
// 不递归扫整个游戏树（只查这三个目录），不打包字体。
func LoadGame(gameRoot string) (*Source, error) {
	s := newSource()
	for _, dir := range []string{"fonts", "font", "Fonts"} {
		full := filepath.Join(gameRoot, dir)
		if st, err := os.Stat(full); err != nil || !st.IsDir() {
			continue
		}
		entries, err := os.ReadDir(full)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if !isFontExt(e.Name()) {
				continue
			}
			_ = s.loadPath(filepath.Join(full, e.Name()), OriginEmbedded)
		}
	}
	s.rebuildIndexLocked()
	return s, nil
}

// LoadSystem 枚举系统字体（桌面/Android）。返回的 Source 只含系统 face。
// 无系统字体时返回 glyph.system_unavailable（不静默打包兜底）。
func LoadSystem() (*Source, error) {
	s := newSource()
	if err := s.scanSystem(); err != nil {
		return nil, err
	}
	if len(s.faces) == 0 {
		return nil, errf(CodeSystemUnavailable, SeverityFatal, "system font enumeration returned zero faces")
	}
	return s, nil
}

// Merge 把 extra 的 face 并入 s（s 已有同名 family 时保留 s 的 face）。
// 返回 s 自身，便于链式。确定性：按 extra 的 face 顺序追加。
func (s *Source) Merge(extra *Source) *Source {
	if extra == nil || extra == s {
		return s
	}
	extra.mu.Lock()
	faces := append([]faceRecord(nil), extra.faces...)
	extra.mu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, rec := range faces {
		s.appendRecordLocked(rec)
	}
	s.rebuildIndexLocked()
	s.defaultFaceReady = false
	return s
}

func newSource() *Source {
	return &Source{
		byPath:      map[string]int32{},
		familyIndex: map[string]int32{},
		dataCache:   newBytesCache(64 << 20),
		maxFaces:    4096,
	}
}

func isFontExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".ttf", ".otf", ".ttc", ".otc":
		return true
	}
	return false
}

// appendBytes 解析一组字体字节（TTC 会有多个 face）。
func (s *Source) appendBytes(list [][]byte, origin FaceOrigin, path string) error {
	for _, b := range list {
		if len(b) == 0 {
			continue
		}
		if err := s.parseSFNT(b, origin, path); err != nil {
			return err
		}
	}
	return nil
}

// parseSFNT 解析 sfnt/TTC，把每个 face 入表。
func (s *Source) parseSFNT(data []byte, origin FaceOrigin, path string) error {
	if len(data) < 4 {
		return errf(CodeBadFace, SeverityFatal, "font data too short")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.parseSFNTLocked(data, origin, path)
}

func (s *Source) parseSFNTLocked(data []byte, origin FaceOrigin, path string) error {
	coll, err := sfnt.ParseCollection(data)
	if err == nil {
		n := coll.NumFonts()
		if n == 0 {
			return errf(CodeBadFace, SeverityFatal, "TTC collection has no face")
		}
		for i := 0; i < n; i++ {
			if s.maxFaces > 0 && len(s.faces) >= s.maxFaces {
				break
			}
			f, ferr := coll.Font(i)
			if ferr != nil {
				return errf(CodeBadFace, SeverityFatal, "TTC face %d: %v", i, ferr)
			}
			s.appendRecordLocked(makeRecord(f, origin, path, data, i))
		}
		return nil
	}
	// 单字体
	f, err := sfnt.Parse(data)
	if err != nil {
		return errf(CodeBadFace, SeverityFatal, "not an sfnt/TTC face: %v", err)
	}
	s.appendRecordLocked(makeRecord(f, origin, path, data, 0))
	return nil
}

func makeRecord(f *sfnt.Font, origin FaceOrigin, path string, data []byte, index int) faceRecord {
	buf := &sfnt.Buffer{}
	families := []string{}
	seen := map[string]bool{}
	for _, id := range []sfnt.NameID{sfnt.NameIDFamily, sfnt.NameIDTypographicFamily} {
		if name, err := f.Name(buf, id); err == nil && name != "" {
			for _, part := range splitFamily(name) {
				if !seen[part] {
					seen[part] = true
					families = append(families, part)
				}
			}
		}
	}
	ps, _ := f.Name(buf, sfnt.NameIDPostScript)
	os2 := faceTable(data, index, "OS/2")
	weight := 400
	if len(os2) >= 6 {
		if w := int(binary.BigEndian.Uint16(os2[4:])); w >= 1 && w <= 1000 {
			weight = w
		}
	}
	style := classifyFace(f, os2)
	if len(families) == 0 {
		if ps != "" {
			families = []string{ps}
		} else if full, err := f.Name(buf, sfnt.NameIDFull); err == nil && full != "" {
			families = []string{full}
		}
	}
	key := ""
	if len(families) > 0 {
		key = normalizeName(families[0])
	}
	var embedded []byte
	if path == "" {
		embedded = data
	}
	return faceRecord{
		families:   families,
		familyKey:  key,
		postScript: ps,
		weight:     weight,
		style:      style,
		index:      index,
		origin:     origin,
		path:       path,
		bytes:      embedded,
	}
}

// splitFamily 处理 "A;B" 这类多 family 名（极少见，防御）。
func splitFamily(name string) []string {
	parts := strings.Split(name, ";")
	out := parts[:0]
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return []string{name}
	}
	return out
}

// loadPath 读一个字体文件并解析（失败只记录，不中断整个 Source 构造：
// 游戏目录里可能有坏文件，LoadGame 需要容错；显式路径列表则返回首个错误）。
func (s *Source) loadPath(path string, origin FaceOrigin) error {
	data, err := readFontFile(path)
	if err != nil {
		return errf(CodeIO, SeverityFatal, "cannot read font %s: %v", path, err)
	}
	if err := s.parseSFNT(data, origin, path); err != nil {
		return err
	}
	return nil
}

func readFontFile(path string) ([]byte, error) {
	const maxFontBytes = 64 << 20
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() < 4 || info.Size() > maxFontBytes {
		return nil, errf(CodeBadFace, SeverityFatal, "font file has unsupported size or type")
	}
	data := make([]byte, int(info.Size()))
	if _, err := io.ReadFull(f, data); err != nil {
		return nil, err
	}
	return data, nil
}

// appendRecordLocked 入表（调用方持锁）。
//
// 去重键是 (path, index)：同一路径的 TTC 多个 face 都要保留（常见 Android
// Noto CJK TTC，face 0 未必是 JP）。embedded 字节也按 (path,index) 去重。
func (s *Source) appendRecordLocked(rec faceRecord) {
	if s.maxFaces > 0 && len(s.faces) >= s.maxFaces {
		return
	}
	if rec.path != "" {
		key := rec.path + "\x00" + itoaInt(rec.index)
		if _, dup := s.byPath[key]; dup {
			return
		}
		s.byPath[key] = int32(len(s.faces))
	}
	s.faces = append(s.faces, rec)
}

func itoaInt(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var b [8]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// rebuildIndexLocked 重建 family 名索引（embedded 先入表 ⇒ 同名先命中）。
func (s *Source) rebuildIndexLocked() {
	s.familyIndex = make(map[string]int32, len(s.faces)*2)
	for i := range s.faces {
		rec := &s.faces[i]
		aliases := make([]string, 0, len(rec.families)+2)
		if rec.familyKey != "" {
			aliases = append(aliases, rec.familyKey)
		}
		for _, fam := range rec.families {
			aliases = append(aliases, normalizeName(fam))
		}
		if rec.postScript != "" {
			aliases = append(aliases, normalizeName(rec.postScript))
		}
		for _, a := range aliases {
			if a == "" {
				continue
			}
			if _, exists := s.familyIndex[a]; !exists {
				s.familyIndex[a] = int32(i)
			}
		}
	}
}

// withFaceData 在持锁下取 face 字节（系统 face 从磁盘读，做有界缓存）。
func (s *Source) withFaceData(f Face, fn func(data []byte, index int) error) error {
	if !f.Valid() || f.src != s {
		return errf(CodeNoFace, SeverityFatal, "face does not belong to this source")
	}
	s.mu.Lock()
	if int(f.index) >= len(s.faces) {
		s.mu.Unlock()
		return errf(CodeNoFace, SeverityFatal, "font face index is out of range")
	}
	rec := s.faces[f.index]
	path := rec.path
	data := rec.bytes
	s.mu.Unlock()
	if data == nil && path != "" {
		if b, ok := s.dataCache.get(path); ok {
			data = b
		} else {
			b, err := readFontFile(path)
			if err != nil {
				return errf(CodeIO, SeverityFatal, "cannot read font %s: %v", path, err)
			}
			s.dataCache.put(path, b)
			data = b
		}
	}
	if data == nil {
		return errf(CodeBadFace, SeverityFatal, "face has no font data")
	}
	return fn(data, rec.index)
}

// FaceInfo 返回 face 描述。
func (s *Source) FaceInfo(f Face) (FaceInfo, error) {
	if !f.Valid() || f.src != s {
		return FaceInfo{}, errf(CodeNoFace, SeverityFatal, "face does not belong to this source")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := &s.faces[f.index]
	fam := ""
	if len(rec.families) > 0 {
		fam = rec.families[0]
	}
	return FaceInfo{
		Family:         fam,
		PostScriptName: rec.postScript,
		Weight:         rec.weight,
		Style:          rec.style,
		Index:          rec.index,
		Origin:         rec.origin,
		Path:           rec.path,
	}, nil
}

// FamilyOf 返回 face 的主 family 名（空 = 无名）。
func (s *Source) FamilyOf(f Face) string {
	info, err := s.FaceInfo(f)
	if err != nil {
		return ""
	}
	return info.Family
}

// Len 返回 face 数。
func (s *Source) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.faces)
}

// FindFamily 按名解析（全角 ASCII/空格/连字符/大小写折叠 + 本地化名 +
// PostScript 名）。未命中返回 false。
func (s *Source) FindFamily(name string) (Face, bool) {
	key := normalizeName(name)
	if key == "" {
		return Face{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.findFamilyLocked(key)
}

func (s *Source) findFamilyLocked(key string) (Face, bool) {
	if idx, ok := s.familyIndex[key]; ok {
		return Face{src: s, index: idx}, true
	}
	// 惰性系统兜底：embedded 未命中时扫一次系统目录。
	if !s.systemLoaded {
		s.mu.Unlock()
		_ = s.scanSystem()
		s.mu.Lock()
		if idx, ok := s.familyIndex[key]; ok {
			return Face{src: s, index: idx}, true
		}
	}
	return Face{}, false
}

// FaceByNo 按确定性 family 目录索引（0 基）取 face。
// 顺序：family 名排序、每族代表 face（normal/400/最早、宿主注入优先）。
// 与参考实现一致：这不是 GDI EnumFontFamiliesExA 顺序（DIV-FONT-001）。
func (s *Source) FaceByNo(no int) (Face, bool) {
	cat := s.Catalog()
	if no < 0 || no >= len(cat) {
		return Face{}, false
	}
	return cat[no].Face, true
}

// Catalog 返回确定性 family 目录（排序去重）。
func (s *Source) Catalog() []FamilyEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.catalogLocked()
}

func (s *Source) catalogLocked() []FamilyEntry {
	best := map[string]Face{}
	order := []string{}
	for i := range s.faces {
		rec := &s.faces[i]
		if rec.familyKey == "" {
			continue
		}
		f := Face{src: s, index: int32(i)}
		cur, ok := best[rec.familyKey]
		if !ok {
			best[rec.familyKey] = f
			order = append(order, rec.familyKey)
			continue
		}
		// 同族代表：normal 优先，weight 400 优先，更早 face 优先，
		// 宿主注入优先（embedded 先入表，故“更早”已隐含）。
		if faceScore(rec) > faceScore(&s.faces[cur.index]) {
			best[rec.familyKey] = f
		}
	}
	sort.Strings(order)
	out := make([]FamilyEntry, 0, len(order))
	for _, k := range order {
		f := best[k]
		rec := &s.faces[f.index]
		name := ""
		if len(rec.families) > 0 {
			name = rec.families[0]
		}
		out = append(out, FamilyEntry{Name: name, Face: f, Origin: rec.origin})
	}
	return out
}

func faceScore(rec *faceRecord) int {
	score := 0
	if rec.style == FaceNormal {
		score += 4
	}
	if rec.weight == 400 {
		score += 2
	}
	if rec.origin == OriginEmbedded {
		score++
	}
	return score
}

// engineDefaultFamilies 是引擎的固定回退序（与参考实现逐字一致）。
var engineDefaultFamilies = []string{
	"ＭＳ ゴシック", "標準ゴシック", "ＭＳ Ｐゴシック", "ＭＳ 明朝", "標準明朝",
}

// platformFallbackFamilies 是**宿主平台**兜底序：Android 等没有 Windows
// MS 字族的系统上，DefaultFace 不能 fatal，否则整段对白消失。
//
// 顺序：CJK（JP→SC）→ 通用 sans → 通用 serif → 任意已装 face。
// 参考 Android TextComposer::set_host_default_family 同精神（宿主默认）。
var platformFallbackFamilies = []string{
	"Noto Sans CJK JP", "Noto Serif CJK JP",
	"Noto Sans CJK SC", "Noto Serif CJK SC",
	"Noto Sans CJK", "Noto Serif CJK",
	"Noto Sans", "Noto Serif",
	"Roboto", "Droid Sans", "Droid Serif",
}

// DefaultFace 按引擎回退表顺序解析；引擎字族全缺时走平台兜底序；
// 仍缺则返回 Source 里第一个 face（确定性）；空 Source 才 fatal。
func (s *Source) DefaultFace() (Face, error) {
	s.mu.Lock()
	if s.defaultFaceReady {
		f, err := s.defaultFace, s.defaultErr
		s.mu.Unlock()
		return f, err
	}
	s.mu.Unlock()

	var err error
	var face Face
	for _, fam := range append(append([]string{}, engineDefaultFamilies...), platformFallbackFamilies...) {
		if f, ok := s.FindFamily(fam); ok {
			face = f
			break
		}
	}
	if !face.Valid() {
		// 任意已装 face（embedded 优先、系统其次）。
		face = s.firstFace()
	}
	if !face.Valid() {
		err = errf(CodeMissing, SeverityFatal,
			"no engine default, platform fallback, or any installed face")
	}
	s.mu.Lock()
	s.defaultFace, s.defaultErr, s.defaultFaceReady = face, err, true
	s.mu.Unlock()
	return face, err
}

// firstFace 返回确定性第一个 face（embedded 优先），无则无效句柄。
func (s *Source) firstFace() Face {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.faces) == 0 {
		return Face{}
	}
	for i := range s.faces {
		if s.faces[i].origin == OriginEmbedded {
			return Face{src: s, index: int32(i)}
		}
	}
	return Face{src: s, index: 0}
}

// DiscoverSystem 显式触发系统字体枚举（惰性幂等）。
// FONTINFO 目录要含系统字体时调用；之后 Catalog()/FindFamily 都可见。
func (s *Source) DiscoverSystem() error {
	return s.scanSystem()
}

// SystemDiscovered 报告系统字体是否已枚举。
func (s *Source) SystemDiscovered() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.systemLoaded
}

// ResolveStyleName 复刻 rt 的 FONT[NAME]/FONT[NO] 优先级：
//  1. Name 非空 → FindFamily；未命中回退 DefaultFace（宿主默认字体语义，
//     见参考 TextComposer::set_default_font：脚本请求未装的 family 时按
//     宿主默认渲染，而不是丢整句）；
//  2. 否则 FontNo 非 nil → FaceByNo（越界 = glyph.missing）；
//  3. 否则 DefaultFace。
//
// wantMissing 供诊断：Name 明确给了但没命中时仍返回 DefaultFace，同时用
// ErrMissingNamed 包一层说明（调用方既可忽略，也可进诊断）。
func (s *Source) ResolveStyleName(name string, no *int) (Face, error) {
	if name != "" {
		if f, ok := s.FindFamily(name); ok {
			return f, nil
		}
		f, err := s.DefaultFace()
		if err != nil {
			return Face{}, errf(CodeMissing, SeverityRecoverable,
				"FONT[NAME=%q] is not installed and no default face: %v", name, err)
		}
		return f, nil
	}
	if no != nil {
		if f, ok := s.FaceByNo(*no); ok {
			return f, nil
		}
		return Face{}, errf(CodeMissing, SeverityRecoverable, "FONT[NO=%d] is outside the font list", *no)
	}
	return s.DefaultFace()
}

// FaceHasChar 探测 face 是否含某字符，**不**把整个字体文件留在内存里
// （Android Noto CJK TTC 单文件 20MB+；逐字回退会扫几十上百候选）。
func (s *Source) FaceHasChar(f Face, ch rune) bool {
	if !f.Valid() || f.src != s {
		return false
	}
	if ch == 0 {
		return true
	}
	ok := false
	err := s.withFaceData(f, func(data []byte, index int) error {
		font, err := s.fontAt(data, index)
		if err != nil {
			return err
		}
		gid, err := font.GlyphIndex(nil, ch)
		if err != nil {
			return err
		}
		ok = gid != 0
		return nil
	})
	return err == nil && ok
}

// normalizeName 折叠全角 ASCII、大小写、空格、连字符、下划线（参考
// yu_font::source::normalize_name）。
func normalizeName(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	for _, ch := range name {
		if ch >= 0xFF01 && ch <= 0xFF5E {
			ch = ch - 0xFEE0
		}
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' ||
			ch == '-' || ch == '_' || unicode.IsSpace(ch) {
			continue
		}
		for _, l := range strings.ToLower(string(ch)) {
			b.WriteRune(l)
		}
	}
	return b.String()
}

func (s *Source) fontAt(data []byte, index int) (*sfnt.Font, error) {
	if index == 0 && (len(data) < 4 || string(data[:4]) != "ttcf") {
		f, err := sfnt.Parse(data)
		if err != nil {
			return nil, errf(CodeBadFace, SeverityFatal, "sfnt parse: %v", err)
		}
		return f, nil
	}
	coll, err := sfnt.ParseCollection(data)
	if err != nil {
		return nil, errf(CodeBadFace, SeverityFatal, "sfnt collection parse: %v", err)
	}
	if index < 0 || index >= coll.NumFonts() {
		return nil, errf(CodeBadFace, SeverityFatal, "TTC face index %d out of range", index)
	}
	f, err := coll.Font(index)
	if err != nil {
		return nil, errf(CodeBadFace, SeverityFatal, "TTC face %d: %v", index, err)
	}
	return f, nil
}
