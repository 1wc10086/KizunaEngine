// SPDX-License-Identifier: MPL-2.0

package session

// 画面捕获管线（Rust runtime/forms/global.rs 的 CAPTURE 家族、syscom.rs 的
// 优先级缩略图捕获与 capture buffer/clip flags sidecar 移植）。
//
// 三条独立的线：
//   - 存档缩略图优先级缓冲（CAPTURE=CAPTURE_PRIOR_CAPTURE 3、SAVE 1、
//     END 2）：高优先级先到先得，低优先级不覆盖；SAVE 落槽时优先吃它，
//     没有才现场抓。
//   - CAPTURE_FOR_OBJECT 图：存在舞台里供 CREATE_CAPTURE 绑（见 stage/capture.go）。
//   - CAPTURE buffer：CREATE_CAPTURE_BUFFER 定尺寸、CAPTURE_TO_CAPTURE_BUFFER
//     抓帧、SAVE_CAPTURE_BUFFER_TO_FILE 落 PNG + .siglus_flags sidecar（flag/
//     str 两组全局列表的节选，LOAD 时回填）。

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "image/jpeg"

	"golang.org/x/image/bmp"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

type capturedImage struct {
	w, h int
	rgba []byte
}

const (
	capturePriorNone    = 0
	capturePriorSave    = 1
	capturePriorEnd     = 2
	capturePriorCapture = 3
)

type thumbConfig struct {
	enabled bool
	// typ：0=BMP（默认）、1=PNG，对应 Gameexe SAVE_THUMB.TYPE。
	typ    int32
	width  int
	height int
}

func (h *hostBridge) thumbConfig() thumbConfig {
	cfg := thumbConfig{width: 200, height: 150}
	// syscom 侧经 setSaveThumbConfig 显式设定的覆盖优先于 Gameexe。
	if h != nil && h.forms != nil {
		if ov, ok := h.forms.extra["saveThumbConfigOverride"]; ok {
			if oc, ok := ov.(thumbConfig); ok {
				return oc
			}
		}
	}
	if h == nil || h.s == nil || h.s.gameexe == nil {
		return cfg
	}
	g := h.s.gameexe
	if v, ok := g.GetI64("SAVE_THUMB.USE"); ok && v != 0 {
		cfg.enabled = true
	}
	if v, ok := g.GetI64("SAVE_THUMB.TYPE"); ok && v == 1 {
		cfg.typ = 1
	}
	if e, ok := g.GetEntry("SAVE_THUMB.SIZE"); ok && len(e.ValueItems) >= 2 {
		w := parseLooseInt64(e.ValueItems[0])
		ht := parseLooseInt64(e.ValueItems[1])
		if w != 0 && ht != 0 {
			cfg.width = int(w)
			cfg.height = int(ht)
		}
	}
	return cfg
}

func parseLooseInt64(s string) int64 {
	s = strings.Trim(strings.TrimSpace(s), "\"")
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		// Rust 用严格 parse::<u32>()，失败回落默认值——这里等价回 0。
		return 0
	}
	return n
}

// captureFrameRGBA 抓当前帧为 RGBA（舞台快照是 BGRA，就地换 R/B）。
func (h *hostBridge) captureFrameRGBA(hasRange bool, endOrder, endLayer int32) *capturedImage {
	if h.s == nil || h.s.stage == nil {
		return nil
	}
	bgra, w, hh := h.s.stage.CaptureFrameBGRA(hasRange, endOrder, endLayer)
	if bgra == nil {
		return nil
	}
	for i := 0; i+3 < len(bgra); i += 4 {
		bgra[i], bgra[i+2] = bgra[i+2], bgra[i]
	}
	return &capturedImage{w: w, h: hh, rgba: bgra}
}

func resizeRGBA(img *capturedImage, w, h int) *capturedImage {
	if img == nil || img.w == 0 || img.h == 0 || w <= 0 || h <= 0 {
		return img
	}
	if img.w == w && img.h == h {
		return img
	}
	out := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		sy := y * img.h / h
		for x := 0; x < w; x++ {
			sx := x * img.w / w
			copy(out[(y*w+x)*4:], img.rgba[(sy*img.w+sx)*4:(sy*img.w+sx)*4+4])
		}
	}
	return &capturedImage{w: w, h: h, rgba: out}
}

// prepareThumbCapture 按优先级抓缩略图（高优先级不被低优先级覆盖）。
// capturePending 是"已请求捕获"的会话标志，与缩略图开关无关（开关只决定
// 是否真的留像素）；CAPTURE_FREE 按优先级清除。
func (h *hostBridge) prepareThumbCapture(priority int32) {
	h.forms.capturePending = true
	cfg := h.thumbConfig()
	if !cfg.enabled {
		return
	}
	if h.forms.captureThumb != nil && priority < h.forms.captureThumbPrior {
		return
	}
	// 来源与 Rust capture_slot_thumb 一致：thumb 表映射的 G00 优先于现场抓帧。
	if img := h.s.thumbSourceImage(cfg); img != nil {
		h.forms.captureThumb = img
		h.forms.captureThumbPrior = priority
		return
	}
	img := h.captureFrameRGBA(false, 0, 0)
	if img == nil {
		return
	}
	h.forms.captureThumb = resizeRGBA(img, cfg.width, cfg.height)
	h.forms.captureThumbPrior = priority
}

func (h *hostBridge) freeThumbCapture(priority int32) {
	if priority < h.forms.captureThumbPrior {
		return
	}
	h.forms.captureThumb = nil
	h.forms.captureThumbPrior = capturePriorNone
	h.forms.capturePending = false
}

// captureThumbFromImageFile 读文件图作存档缩略图（CAPTURE_FROM_FILE）：
// 替换内容但不动优先级归属（Rust 原版语义）。文件存在即算命中并置 pending；
// 解码只为缩略图像素服务（开关关闭或解码失败时仅记日志，不清 pending）。
func (h *hostBridge) captureThumbFromImageFile(file string) bool {
	path := stage.ResolveCaptureFile(h.s.root, h.s.assetRoots, file)
	if path == "" {
		return false
	}
	h.forms.capturePending = true
	cfg := h.thumbConfig()
	if !cfg.enabled {
		return true
	}
	img, err := decodeImageFile(path)
	if err != nil {
		core.Logf("siglus: CAPTURE_FROM_FILE %q: %v", file, err)
		return true
	}
	h.forms.captureThumb = resizeRGBA(img, cfg.width, cfg.height)
	return true
}

func decodeImageFile(path string) (*capturedImage, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || w > 16384 || h > 16384 {
		return nil, fmt.Errorf("image dimensions %dx%d unsupported", w, h)
	}
	out := &capturedImage{w: w, h: h, rgba: make([]byte, w*h*4)}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bb, a := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
			i := (y*w + x) * 4
			out.rgba[i] = byte(r >> 8)
			out.rgba[i+1] = byte(g >> 8)
			out.rgba[i+2] = byte(bb >> 8)
			out.rgba[i+3] = byte(a >> 8)
		}
	}
	return out, nil
}

func writePNG(path string, img *capturedImage) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	rgba := &image.RGBA{Pix: img.rgba, Stride: img.w * 4, Rect: image.Rect(0, 0, img.w, img.h)}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	return enc.Encode(f, rgba)
}

var _ = bmp.Decode

func timeNowUnix() int64 { return time.Now().Unix() }

// fontExists 对应 Rust font_exists：游戏 font/fonts 目录里的 ttf/otf/ttc
// 文件主名（小写）与请求名小写相等，或命中平台默认字体名表。
func (h *hostBridge) fontExists(name string) bool {
	if name == "" || h.s == nil {
		return false
	}
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, def := range []string{"ms gothic", "ms mincho", "ｍｓ ゴシック", "ｍｓ 明朝", "mspgothic", "ｍｓ ｐゴシック", "courier new", "arial", "times new roman", "simsun", "simhei"} {
		if lower == def {
			return true
		}
	}
	roots := append([]string{h.s.root}, h.s.assetRoots...)
	for _, root := range roots {
		for _, sub := range []string{"font", "fonts"} {
			dir := filepath.Join(root, sub)
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				ext := strings.ToLower(filepath.Ext(e.Name()))
				if ext != ".ttf" && ext != ".otf" && ext != ".ttc" {
					continue
				}
				stem := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
				if strings.EqualFold(stem, name) {
					return true
				}
			}
		}
	}
	return false
}

// captureNamedRange 读 CAPTURE_FOR_OBJECT/LOCAL_SAVE 的命名槽 0/1（endOrder/endLayer）。
// captureForLocalSave 对应 GLOBAL.CAPTURE_FOR_LOCAL_SAVE：切线抓帧、
// 缩放到指定尺寸写 savedata/<unix秒>.png，返回该时间戳（失败 0）。
func (h *hostBridge) captureForLocalSave(args []vm.Value) int64 {
	_, endOrder, endLayer := captureNamedRange(args)
	width := int64(h.s.info.Width)
	if v, ok := namedSoundInt(args, 3); ok {
		width = v
	}
	height := int64(h.s.info.Height)
	if v, ok := namedSoundInt(args, 4); ok {
		height = v
	}
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	img := h.captureFrameRGBA(true, endOrder, endLayer)
	if img == nil {
		// 无画面可抓（未打开舞台）时写全零帧：时间戳仍是本次捕获时刻，
		// 与 Rust 先取时再写的顺序一致（Rust 抓帧失败走 Err，Go 不 fault）。
		img = &capturedImage{w: int(width), h: int(height), rgba: make([]byte, int(width)*int(height)*4)}
	}
	img = resizeRGBA(img, int(width), int(height))
	captureTime := timeNowUnix()
	path := filepath.Join(h.s.saveDir(), fmt.Sprintf("%d.png", captureTime))
	if err := writePNG(path, img); err != nil {
		core.Logf("siglus: CAPTURE_FOR_LOCAL_SAVE write %q: %v", path, err)
		return 0
	}
	return captureTime
}

func captureNamedRange(args []vm.Value) (hasRange bool, endOrder, endLayer int32) {
	endOrder = 0x7fffffff / 1024
	endLayer = 1023
	v0, ok0 := namedSoundInt(args, 0)
	v1, ok1 := namedSoundInt(args, 1)
	if ok0 || ok1 {
		hasRange = true
		if ok0 {
			endOrder = int32(v0)
		}
		if ok1 {
			endLayer = int32(v1)
		}
	}
	return hasRange, endOrder, endLayer
}

// captureBufferImage 返回当前 capture buffer（没有则抓一帧，可选缩放）。
func (h *hostBridge) captureBufferImage() *capturedImage {
	if h.forms.captureBuffer != nil {
		return h.forms.captureBuffer
	}
	img := h.captureFrameRGBA(false, 0, 0)
	if img == nil {
		return nil
	}
	if h.forms.captureSizeW > 0 && h.forms.captureSizeH > 0 {
		img = resizeRGBA(img, int(h.forms.captureSizeW), int(h.forms.captureSizeH))
	}
	h.forms.captureBuffer = img
	h.forms.capturePending = true
	return img
}

func captureFilePath(root, name, ext string) string {
	if ext != "" {
		lower := strings.ToLower(name)
		if !strings.HasSuffix(lower, "."+strings.ToLower(ext)) {
			name += "." + ext
		}
	}
	return filepath.Join(root, filepath.FromSlash(strings.ReplaceAll(name, "\\", "/")))
}

func captureFlagsPath(imagePath string) string {
	ext := filepath.Ext(imagePath)
	if ext == "" {
		return imagePath + ".siglus_flags"
	}
	return imagePath + ".siglus_flags"
}

func escapeCaptureStr(s string) string {
	var b strings.Builder
	for _, ch := range s {
		switch ch {
		case '\\':
			b.WriteString("\\\\")
		case '\n':
			b.WriteString("\\n")
		case '\r':
			b.WriteString("\\r")
		case '\t':
			b.WriteString("\\t")
		default:
			b.WriteRune(ch)
		}
	}
	return b.String()
}

func unescapeCaptureStr(s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if rs[i] == '\\' && i+1 < len(rs) {
			i++
			switch rs[i] {
			case 'n':
				b.WriteRune('\n')
			case 'r':
				b.WriteRune('\r')
			case 't':
				b.WriteRune('\t')
			case '\\':
				b.WriteRune('\\')
			default:
				b.WriteRune(rs[i])
			}
			continue
		}
		b.WriteRune(rs[i])
	}
	return b.String()
}

// saveCaptureFlagsSidecar 把全局 int/str 列表节选写到图片旁的 .siglus_flags。
func (h *hostBridge) saveCaptureFlagsSidecar(imagePath string, args []vm.Value) {
	flagForm, flagIndex, flagCnt, ok := captureFlagParams(h, args, 2, 3, 4)
	if !ok {
		return
	}
	var b strings.Builder
	b.WriteString("version=1\n")
	fmt.Fprintf(&b, "flag_cnt=%d\n", flagCnt)
	list := h.forms.intLists[flagForm]
	for i := 0; i < flagCnt; i++ {
		v := int32(0)
		if flagIndex+i < len(list) {
			v = list[flagIndex+i]
		}
		fmt.Fprintf(&b, "flag.%d=%d\n", i, v)
	}
	if strForm, strIndex, strCnt, ok2 := captureFlagParams(h, args, 5, 6, 7); ok2 {
		fmt.Fprintf(&b, "str_cnt=%d\n", strCnt)
		strs := h.forms.strLists[strForm]
		for i := 0; i < strCnt; i++ {
			v := ""
			if strIndex+i < len(strs) {
				v = strs[strIndex+i]
			}
			fmt.Fprintf(&b, "str.%d=%s\n", i, escapeCaptureStr(v))
		}
	}
	_ = os.WriteFile(captureFlagsPath(imagePath), []byte(b.String()), 0o644)
}

// captureFlagParams 读 sidecar 的命名参数三元组（chain, index, cnt）。
func captureFlagParams(h *hostBridge, args []vm.Value, chainID, indexID, cntID int32) (uint32, int, int, bool) {
	var chain []int32
	for _, a := range args {
		if a.Kind == vm.VNamed && a.Name == chainID {
			if el, ok := a.AsElement(); ok {
				chain = el
			}
		}
	}
	if len(chain) == 0 {
		return 0, 0, 0, false
	}
	idx, _ := namedSoundInt(args, indexID)
	cnt, _ := namedSoundInt(args, cntID)
	if idx < 0 {
		idx = 0
	}
	if cnt < 0 {
		cnt = 0
	}
	return uint32(max(0, chain[0])), int(idx), int(cnt), true
}

func (h *hostBridge) loadCaptureFlagsSidecar(imagePath string, args []vm.Value) bool {
	data, err := os.ReadFile(captureFlagsPath(imagePath))
	if err != nil {
		_, statErr := os.Stat(imagePath)
		return statErr == nil
	}
	if flagForm, flagIndex, flagCnt, ok := captureFlagParams(h, args, 2, 3, 4); ok && flagCnt > 0 {
		values := make([]int64, flagCnt)
		for _, line := range strings.Split(string(data), "\n") {
			k, v, found := strings.Cut(line, "=")
			if !found {
				continue
			}
			if iStr, hit := strings.CutPrefix(k, "flag."); hit {
				if i, perr := strconv.Atoi(iStr); perr == nil && i >= 0 && i < flagCnt {
					values[i], _ = strconv.ParseInt(strings.TrimSpace(v), 10, 64)
				}
			}
		}
		list := h.forms.intLists[flagForm]
		for len(list) < flagIndex+flagCnt {
			list = append(list, 0)
		}
		for i, v := range values {
			list[flagIndex+i] = int32(v)
		}
		h.forms.intLists[flagForm] = list
	}
	if strForm, strIndex, strCnt, ok := captureFlagParams(h, args, 5, 6, 7); ok && strCnt > 0 {
		values := make([]string, strCnt)
		for _, line := range strings.Split(string(data), "\n") {
			k, v, found := strings.Cut(line, "=")
			if !found {
				continue
			}
			if iStr, hit := strings.CutPrefix(k, "str."); hit {
				if i, perr := strconv.Atoi(iStr); perr == nil && i >= 0 && i < strCnt {
					values[i] = unescapeCaptureStr(v)
				}
			}
		}
		list := h.forms.strLists[strForm]
		for len(list) < strIndex+strCnt {
			list = append(list, "")
		}
		for i, v := range values {
			list[strIndex+i] = v
		}
		h.forms.strLists[strForm] = list
	}
	return true
}

// --- 存档缩略图落盘（SAVE_THUMB 配置 + thumb 表来源） -------------------------

// setSaveThumbConfig 覆盖缩略图配置（syscom 侧在存档前调用）：
// typ 0=BMP（默认）/1=PNG，w/h 为 0 时用默认 200x150。覆盖值存在
// forms.extra 里（Session 结构体由 session.go 维护，这里不加字段）。
func (s *Session) setSaveThumbConfig(use bool, typ int32, w int32, h int32) {
	if s == nil || s.host == nil {
		return
	}
	s.host.ensureForms()
	cfg := thumbConfig{enabled: use, width: 200, height: 150}
	if typ == 1 {
		cfg.typ = 1
	}
	if w > 0 {
		cfg.width = int(w)
	}
	if h > 0 {
		cfg.height = int(h)
	}
	s.host.forms.extra["saveThumbConfigOverride"] = cfg
}

func (h *hostBridge) setSaveThumbConfig(use bool, typ int32, w int32, hh int32) {
	if h != nil && h.s != nil {
		h.s.setSaveThumbConfig(use, typ, w, hh)
	}
}

// captureSaveThumb 为绝对槽位号 slotAbs 写存档缩略图文件
// （savedata/%04d.bmp|png）：
//   - USE=false：不写任何文件，并删掉该号已有的两种缩略图残留，
//     避免旧图冒充本次存档；
//   - USE=true：按 TYPE 写目标扩展名并删除另一扩展名的残留文件；
//   - 图像来源优先序：thumb 表映射的 G00 > 优先级捕获图
//     （forms.captureThumb）> 当前合成帧。
func (s *Session) captureSaveThumb(slotAbs int32) {
	if s == nil || s.host == nil || slotAbs < 0 {
		return
	}
	cfg := s.host.thumbConfig()
	stem := fmt.Sprintf("%04d", slotAbs)
	pngPath := filepath.Join(s.saveDir(), stem+".png")
	bmpPath := filepath.Join(s.saveDir(), stem+".bmp")
	removeStale := func(p string) {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			core.Logf("siglus: save thumb remove %s: %v", p, err)
		}
	}
	if !cfg.enabled {
		removeStale(pngPath)
		removeStale(bmpPath)
		return
	}
	img := s.thumbSourceImage(cfg)
	if img == nil && s.host.forms != nil && s.host.forms.captureThumb != nil {
		img = resizeRGBA(s.host.forms.captureThumb, cfg.width, cfg.height)
	}
	if img == nil {
		if frame := s.host.captureFrameRGBA(false, 0, 0); frame != nil {
			img = resizeRGBA(frame, cfg.width, cfg.height)
		}
	}
	if img == nil {
		core.Logf("siglus: save thumb slot %d: no frame to capture", slotAbs)
		return
	}
	if cfg.typ == 1 {
		removeStale(bmpPath)
		if err := writePNG(pngPath, img); err != nil {
			core.Logf("siglus: save thumb %s: %v", pngPath, err)
		}
		return
	}
	removeStale(pngPath)
	if err := writeBMP24(bmpPath, img); err != nil {
		core.Logf("siglus: save thumb %s: %v", bmpPath, err)
	}
}

func (h *hostBridge) captureSaveThumb(slotAbs int32) {
	if h != nil && h.s != nil {
		h.s.captureSaveThumb(slotAbs)
	}
}

type thumbTableCache struct {
	loaded bool
	table  *format.ThumbTable
}

// thumbTable 懒加载 THUMBTABLE_FILE（Gameexe 指定、dat/ 约定名兜底），
// 只尝试一次，结果缓存在 forms.extra；未配置时恒 nil。
func (s *Session) thumbTable() *format.ThumbTable {
	if s == nil || s.host == nil {
		return nil
	}
	s.host.ensureForms()
	forms := s.host.forms
	if v, ok := forms.extra["thumbTableCache"]; ok {
		if c, ok := v.(*thumbTableCache); ok && c != nil && c.loaded {
			return c.table
		}
	}
	cache := &thumbTableCache{loaded: true}
	forms.extra["thumbTableCache"] = cache
	if s.gameexe == nil {
		return nil
	}
	rel, ok := s.gameexe.GetUnquoted("THUMBTABLE_FILE")
	if !ok || strings.TrimSpace(rel) == "" {
		return nil
	}
	rel = strings.ReplaceAll(strings.TrimSpace(rel), "\\", "/")
	for _, cand := range thumbTableFileCandidates(rel) {
		file := s.findLooseFile(cand)
		if file == "" {
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			core.Logf("siglus: thumb table %s: %v", file, err)
			continue
		}
		tbl, err := format.ThumbTableFromBytes(raw)
		if err != nil {
			core.Logf("siglus: thumb table %s: %v", file, err)
			continue
		}
		cache.table = tbl
		return tbl
	}
	return nil
}

func thumbTableFileCandidates(rel string) []string {
	var out []string
	add := func(c string) {
		if c == "" || strings.HasPrefix(c, "/") || strings.Contains(c, ":") {
			return
		}
		for _, p := range out {
			if p == c {
				return
			}
		}
		out = append(out, c)
	}
	base := rel
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		base = rel[i+1:]
	}
	add(rel)
	if !strings.Contains(base, ".") {
		add(rel + ".dat")
	}
	add("dat/" + base)
	if !strings.Contains(base, ".") {
		add("dat/" + base + ".dat")
	}
	add(base)
	return out
}

// thumbSourceImage 按 Rust pick_thumb_source_name 取映射图：两个舞台
// 的对象列表自后向前找首个文件名能被 thumb 表映射的对象，解出其
// 映射 G00 并缩放到配置尺寸。无表/无命中返回 nil。
func (s *Session) thumbSourceImage(cfg thumbConfig) *capturedImage {
	if s == nil || s.stage == nil {
		return nil
	}
	tbl := s.thumbTable()
	if tbl == nil {
		return nil
	}
	snap := s.stage.Snapshot()
	for si := 0; si < 2; si++ {
		objs := snap.Lists[si].Objects
		for oi := len(objs) - 1; oi >= 0; oi-- {
			file := objs[oi].File
			if file == "" {
				continue
			}
			mapped, ok := tbl.GetByFileStem(file)
			if !ok {
				continue
			}
			frame, ok := s.decodeGalleryImageLocked(mapped)
			if !ok || frame.Width <= 0 || frame.Height <= 0 || len(frame.Pixels) < frame.Width*frame.Height*4 {
				continue
			}
			rgba := append([]byte(nil), frame.Pixels...)
			for i := 0; i+3 < len(rgba); i += 4 {
				rgba[i], rgba[i+2] = rgba[i+2], rgba[i]
			}
			return resizeRGBA(&capturedImage{w: frame.Width, h: frame.Height, rgba: rgba}, cfg.width, cfg.height)
		}
	}
	return nil
}

// encodeBMP24 把 RGBA 图编码为 24 位 BMP（BITMAPINFOHEADER 40 字节、
// 正高度自底向上、行填充到 4 字节、BGR 像素序）。
func encodeBMP24(img *capturedImage) []byte {
	if img == nil || img.w <= 0 || img.h <= 0 || len(img.rgba) < img.w*img.h*4 {
		return nil
	}
	rowSize := (img.w*3 + 3) / 4 * 4
	fileSize := 54 + rowSize*img.h
	out := make([]byte, fileSize)
	out[0], out[1] = 'B', 'M'
	binary.LittleEndian.PutUint32(out[2:], uint32(fileSize))
	binary.LittleEndian.PutUint32(out[10:], 54)
	binary.LittleEndian.PutUint32(out[14:], 40)
	binary.LittleEndian.PutUint32(out[18:], uint32(img.w))
	binary.LittleEndian.PutUint32(out[22:], uint32(img.h))
	binary.LittleEndian.PutUint16(out[26:], 1)
	binary.LittleEndian.PutUint16(out[28:], 24)
	binary.LittleEndian.PutUint32(out[34:], uint32(rowSize*img.h))
	for y := 0; y < img.h; y++ {
		srcY := img.h - 1 - y
		dst := 54 + y*rowSize
		for x := 0; x < img.w; x++ {
			src := img.rgba[(srcY*img.w+x)*4:]
			out[dst+x*3+0] = src[2]
			out[dst+x*3+1] = src[1]
			out[dst+x*3+2] = src[0]
		}
	}
	return out
}

func writeBMP24(path string, img *capturedImage) error {
	data := encodeBMP24(img)
	if data == nil {
		return fmt.Errorf("siglus: invalid thumb image for BMP: %+v", img)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return core.AtomicWrite(path, data)
}
