// 资源来源：照抄 Rust 的 bootstrap 路径表与 RegisteredResources 查找顺序。
//
// 原版启动脚本先用 0x2010..0x201a/0x2268..0x226e 把各家族的包路径登记进
// 引擎的表里，之后所有按名读取都只在已登记的表里按槽位顺序找：目录表项
// 以反斜杠结尾、其余是 .cpz 档案。还没有登记任何脚本表时才回退到盘上发现的
// script.cpz。散盘包在 Android 上常见，所以表的兜底外再加一层按名找散文件，
// 但它只在表查不到时触发，不改变原版优先级。
package session

import (
	"container/list"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/brand/cmvs/format"
)

// slotKey 是 bootstrap 登记表的一格：(登记命令号, 槽位)。
type slotKey struct {
	cmd  uint16
	slot uint32
}

// 资源表命令号（0x2000+ 后的命令号，与 Rust bootstrap 的 op=command+0x2000 一致）。
const (
	resScript    = 0x10 // 0x2010 脚本档案，5 槽
	resImage     = 0x11 // 0x2011 图像档案，10 槽（启动脚本登记）
	resSE        = 0x12 // 0x2012 短音，查找 4 槽
	resMusic     = 0x13 // 0x2013 BGM
	resVoice     = 0x14 // 0x2014 语音
	resVideoDir  = 0x15 // 0x2015 全屏影片目录
	resSaveDir   = 0x16 // 0x2016 存档目录
	resStand     = 0x17 // 0x2017 立绘表（cmvs-20070119 变体），图像补充查 10 槽
	resExtra     = 0x19 // 0x2019 附加表，登记上限 7 槽
	resSceneMov  = 0x1a // 0x201a 场景影片档案
	keyedBase    = 0x268
	strScript    = 0x2010
	strImage     = 0x2011
	strSE        = 0x2012
	strMusic     = 0x2013
	strVoice     = 0x2014
	strVideoDir  = 0x2015
	strSaveDir   = 0x2016
	strSceneMov  = 0x201a
	scriptSlots  = 5
	imageSlots   = 10
	standSlots   = 10
	familySlots  = 4
	extraRegCap  = 7
	regCapOthers = 5
)

// keyedTarget 把 0x2268..0x226e 的带键登记映射到普通表命令（Rust bootstrap.rs 的 target 表）。
func keyedTarget(command uint16) (uint16, uint32, bool) {
	targets := [7]uint16{strScript, strImage, strSE, strMusic, strVoice, 0x2019, strSceneMov}
	if command < keyedBase || command >= keyedBase+7 {
		return 0, 0, false
	}
	t := targets[command-keyedBase]
	return t, 0, true
}

// regLimit 返回 bootstrap 登记时该命令允许的槽位上限（与 Rust 一致，越界直接报错）。
func regLimit(command uint16) uint32 {
	switch command {
	case resImage:
		return imageSlots
	case resStand:
		return standSlots
	case resExtra:
		return extraRegCap
	default:
		return regCapOthers
	}
}

// openArchive 打开（并缓存）一个 .cpz 档案。参数进缓存键：同一文件用不同的
// CPZ7 参数解出的索引不同，混用会读到错位的目录。
func (s *Session) openArchive(absPath string, params format.Cpz7Params) (*format.Archive, error) {
	mode := format.Cpz5Mode(s.bootSettings[0x201f])
	key := fmt.Sprintf("%s|%v|%d", absPath, params, mode)
	if a, ok := s.archives[key]; ok {
		return a, nil
	}
	a, err := format.OpenIndexedArchive(absPath, params, mode)
	if err != nil {
		return nil, err
	}
	if s.archives == nil {
		s.archives = make(map[string]*format.Archive)
	}
	s.archives[key] = a
	return a, nil
}

// resolveUnder 把原版的反斜杠相对路径解析到游戏根目录内，禁止逃逸。
// 大小写不一致时（Android 散盘常见）按目录项不敏感地找真实文件名。
func (s *Session) resolveUnder(rel []byte) (string, bool) {
	slash := strings.ReplaceAll(string(rel), "\\", "/")
	slash = strings.TrimPrefix(slash, "/")
	if slash == "" {
		return "", false
	}
	clean := filepath.Clean(slash)
	if clean == "." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || clean == ".." {
		return "", false
	}
	full := filepath.Join(s.root, clean)
	if full != s.root && !strings.HasPrefix(full, s.root+string(filepath.Separator)) {
		return "", false
	}
	if _, err := os.Stat(full); err == nil {
		return full, true
	}
	// 大小写不敏感回退：逐层按不敏感名匹配目录项。
	cur := s.root
	for _, part := range strings.Split(clean, string(filepath.Separator)) {
		entries, err := os.ReadDir(cur)
		if err != nil {
			return "", false
		}
		found := ""
		for _, e := range entries {
			if strings.EqualFold(e.Name(), part) {
				found = filepath.Join(cur, e.Name())
				break
			}
		}
		if found == "" {
			return "", false
		}
		cur = found
	}
	return cur, true
}

func readLooseFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("cmvs: resource is not a regular file: %s", path)
	}
	if info.Size() > 512<<20 {
		return nil, fmt.Errorf("cmvs: resource file too large: %s", path)
	}
	return os.ReadFile(path)
}

// readTable 按 Rust RegisteredResources 的顺序查一张登记表：槽位顺序、
// 目录项（路径以 \ 结尾）读散文件、其余开档案按名读。miss 返回 (nil,false,nil)。
func (s *Session) readTable(tableCmd uint16, slots uint32, name []byte) ([]byte, bool, error) {
	data, _, found, err := s.readTableEntry(tableCmd, slots, name)
	return data, found, err
}

func (s *Session) readTableEntry(tableCmd uint16, slots uint32, name []byte) ([]byte, string, bool, error) {
	for slot := uint32(0); slot < slots; slot++ {
		path, ok := s.bootPaths[slotKey{tableCmd, slot}]
		if !ok || len(path) == 0 {
			continue
		}
		params := s.bootParams[slotKey{tableCmd, slot}]
		if last := path[len(path)-1]; last == '\\' || last == '/' {
			full := append(append([]byte{}, path...), name...)
			if resolved, ok := s.resolveUnder(full); ok {
				data, err := readLooseFile(resolved)
				if err != nil {
					return nil, resolved, false, err
				}
				return data, resolved, true, nil
			}
			continue
		}
		resolved, ok := s.resolveUnder(path)
		if !ok {
			continue
		}
		arch, err := s.openArchive(resolved, params)
		if err != nil {
			return nil, resolved, false, err
		}
		data, found, err := arch.ReadRuntime(name)
		if err != nil {
			return nil, resolved, false, err
		}
		if found {
			return data, resolved, true, nil
		}
	}
	return nil, "", false, nil
}

// readScriptByName 按 Rust RegisteredScripts：无任何脚本槽登记时回退到发现的
// script.cpz（或散放的 start 脚本所在档案），登记后只查已登记的 5 槽。
func (s *Session) readScriptByName(name []byte) (*format.Script, error) {
	anyRegistered := false
	for slot := uint32(0); slot < scriptSlots; slot++ {
		if p, ok := s.bootPaths[slotKey{strScript, slot}]; ok && len(p) > 0 {
			anyRegistered = true
			break
		}
	}
	if anyRegistered {
		data, source, ok, err := s.readTableEntry(strScript, scriptSlots, name)
		if err != nil {
			return nil, err
		}
		if ok {
			return decodeScriptResource(data, name, source)
		}
		return nil, fmt.Errorf("cmvs: script %s not found in registered archives", decodeText(name))
	}
	// 回退：盘上发现的 script.cpz。
	if s.fallbackScriptArchive != "" {
		arch, err := s.openArchive(s.fallbackScriptArchive, format.Cpz7Params{})
		if err != nil {
			return nil, err
		}
		data, found, err := arch.ReadRuntime(name)
		if err != nil {
			return nil, err
		}
		if found {
			return decodeScriptResource(data, name, s.fallbackScriptArchive)
		}
	}
	// 再回退：散放脚本文件（start.ps3 同目录或游戏根下按名找）。
	if p, ok := s.resolveUnder(name); ok {
		data, err := readLooseFile(p)
		if err != nil {
			return nil, err
		}
		return decodeScriptResource(data, name, p)
	}
	return nil, fmt.Errorf("cmvs: script %s not found", decodeText(name))
}

func decodeScriptResource(data, name []byte, source string) (*format.Script, error) {
	script, err := format.DecodeScript(data)
	if err != nil {
		return nil, fmt.Errorf("cmvs: script %q from %s: %w", decodeText(name), source, err)
	}
	return script, nil
}

// findLooseByName 在游戏根下浅层（深度 3）按不敏感名找散文件，给登记表之外
// 的散盘包兜底。只回绝对路径，找不到返回空串。
func (s *Session) findLooseByName(name string) string {
	want := strings.ToLower(filepath.Base(strings.ReplaceAll(name, "\\", "/")))
	if s.looseIndex == nil {
		s.looseIndex = make(map[string]string)
		s.indexLooseDir(s.root, 0)
	}
	if p, ok := s.looseIndex[want]; ok {
		return p
	}
	return ""
}

func (s *Session) indexLooseDir(dir string, depth int) {
	if depth > 3 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		full := filepath.Join(dir, e.Name())
		if e.IsDir() {
			s.indexLooseDir(full, depth+1)
			continue
		}
		key := strings.ToLower(e.Name())
		if _, dup := s.looseIndex[key]; !dup {
			s.looseIndex[key] = full
		}
	}
}

// readImageBytes 查图像表（0x2011 十槽 + 0x2017 立绘补充表），查不到再找散文件。
func (s *Session) readImageBytes(name []byte) ([]byte, bool, error) {
	data, ok, err := s.readTable(strImage, imageSlots, name)
	if err != nil || ok {
		return data, ok, err
	}
	data, ok, err = s.readTable(0x2017, standSlots, name)
	if err != nil || ok {
		return data, ok, err
	}
	if p := s.findLooseByName(decodeText(name)); p != "" {
		b, rerr := readLooseFile(p)
		if rerr != nil {
			return nil, false, rerr
		}
		return b, true, nil
	}
	return nil, false, nil
}

const decodedImageCacheBytes = 96 << 20

type imageResourceCache struct {
	entries map[string]*list.Element
	recency list.List
	bytes   int
}

type cachedResourceImage struct {
	name  string
	image *format.Image
}

func (cache *imageResourceCache) get(name string) *format.Image {
	if node := cache.entries[name]; node != nil {
		cache.recency.MoveToFront(node)
		return node.Value.(cachedResourceImage).image
	}
	return nil
}

func (cache *imageResourceCache) put(name string, image *format.Image) {
	size := len(image.RGBA)
	if size > decodedImageCacheBytes {
		return
	}
	// Scenes retain their own references. Eviction only releases the cache's
	// reference and bounds memory once the scene has finished using the image.
	for cache.bytes+size > decodedImageCacheBytes {
		tail := cache.recency.Back()
		old := tail.Value.(cachedResourceImage)
		delete(cache.entries, old.name)
		cache.recency.Remove(tail)
		cache.bytes -= len(old.image.RGBA)
	}
	cache.entries[name] = cache.recency.PushFront(cachedResourceImage{name, image})
	cache.bytes += size
}

func (s *Session) loadImage(name []byte) (*format.Image, bool, error) {
	var chain [16]string
	var bytes int64
	return s.loadImageReference(name, chain[:0], &bytes)
}

func (s *Session) loadImageReference(name []byte, chain []string, bytes *int64) (*format.Image, bool, error) {
	key := string(name)
	if len(chain) == cap(chain) {
		return nil, false, fmt.Errorf("cmvs: image reference depth limit exceeded")
	}
	for _, ancestor := range chain {
		if ancestor == key {
			return nil, false, fmt.Errorf("cmvs: image reference cycle for %q", decodeText(name))
		}
	}
	if s.imageCache == nil {
		s.imageCache = &imageResourceCache{entries: make(map[string]*list.Element)}
	}
	charge := func(n int) error {
		*bytes += int64(n)
		if *bytes > 1<<30 {
			return fmt.Errorf("cmvs: image reference byte budget exceeded")
		}
		return nil
	}
	if img := s.imageCache.get(key); img != nil {
		return img, true, charge(len(img.RGBA))
	}
	data, found, err := s.readImageBytes(name)
	if err != nil || !found {
		return nil, found, err
	}
	if err := charge(len(data)); err != nil {
		return nil, true, err
	}
	var base *format.Image
	if len(data) >= 4 && string(data[:4]) == "PB3B" {
		reference, overlay, err := format.PB3ReferenceName(data)
		if err != nil {
			return nil, true, err
		}
		if overlay {
			base, _, err = s.loadImageReference(reference, append(chain, key), bytes)
			if err != nil {
				return nil, true, err
			}
			if base == nil {
				return nil, true, fmt.Errorf("cmvs: image reference %q is unavailable", decodeText(reference))
			}
		}
	}
	image, err := format.DecodeResourceImage(data, base)
	if err != nil {
		return nil, true, err
	}
	if image == nil {
		return nil, false, nil
	}
	if err := charge(len(image.RGBA)); err != nil {
		return nil, true, err
	}
	s.imageCache.put(key, image)
	return image, true, nil
}

// readAudioBytes 查对应家族的音频表（SE/音乐/语音），并把原始字节物化为宿主
// 能播的文件：MV2 私有编解码转成 WAV 落盘，其余按原名落盘交给 fvp/SoLoud。
func (s *Session) readAudioBytes(tableCmd uint16, name []byte) ([]byte, bool, error) {
	data, ok, err := s.readTable(tableCmd, familySlots, name)
	if err != nil || ok {
		return data, ok, err
	}
	if p := s.findLooseByName(decodeText(name)); p != "" {
		b, rerr := readLooseFile(p)
		if rerr != nil {
			return nil, false, rerr
		}
		return b, true, nil
	}
	return nil, false, nil
}

// materializeAudio 把取到的音频字节写进会话缓存并返回绝对路径。
// mv2 不是标准容器，宿主播不了，必须在 Go 侧解成 WAV（见 format/audio_mv2.go）。
func (s *Session) materializeAudio(name []byte, data []byte) (string, error) {
	base := sanitizeMediaName(decodeText(name))
	out := ""
	if strings.HasSuffix(strings.ToLower(base), ".mv2") {
		wav, err := format.DecodeMV2ToWAV(data)
		if err != nil {
			return "", err
		}
		out = filepath.Join(s.mediaDir, strings.TrimSuffix(base, filepath.Ext(base))+".wav")
		if err := writeFileBytes(out, wav); err != nil {
			return "", err
		}
		return out, nil
	}
	out = filepath.Join(s.mediaDir, base)
	if err := writeFileBytes(out, data); err != nil {
		return "", err
	}
	return out, nil
}

// readMovieBytes 查场景影片表/全屏影片目录并物化为宿主可播文件。
// CMV/MGV 是私有编解码，fvp 不能播；这里至少把文件落盘并由上层标记不可播，
// 不在 Go 里重写四套视频解码器（与全仓"影片交给 Flutter"的约定一致）。
func (s *Session) readMovieFile(name []byte) (string, bool, error) {
	// 先查影片目录（0x2015 单项）与场景影片档案表（0x201a 四槽）。
	if dir, ok := s.bootPaths[slotKey{strVideoDir, 0}]; ok && len(dir) > 0 {
		full := append(append([]byte{}, dir...), name...)
		if resolved, ok := s.resolveUnder(full); ok {
			return resolved, true, nil
		}
	}
	if data, ok, err := s.readTable(strSceneMov, familySlots, name); err == nil && ok {
		out := filepath.Join(s.mediaDir, sanitizeMediaName(decodeText(name)))
		if werr := writeFileBytes(out, data); werr != nil {
			return "", false, werr
		}
		// 若实际是 mv2 影片音轨封装，同样转 WAV。
		return out, true, nil
	} else if err != nil {
		return "", false, err
	}
	if p := s.findLooseByName(decodeText(name)); p != "" {
		return p, true, nil
	}
	return "", false, nil
}

func sanitizeMediaName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	if name == "" || name == "." || name == ".." {
		name = "media.bin"
	}
	var b strings.Builder
	for _, r := range name {
		if r == '/' || r == 0 {
			b.WriteRune('_')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func writeFileBytes(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	return os.WriteFile(path, data, 0o644)
}
