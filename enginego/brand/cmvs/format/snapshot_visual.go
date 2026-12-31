// 对应 Rust: crates/cmvs-core/src/format/snapshot/visual.rs
//   - crates/cmvs-core/src/format/snapshot/visual/legacy.rs
//
// 实现范围：有界、按版本区分的可视记录。根记录 SavedImage（图像块）、SavedScene
// （场景对象树）、SavedWindow（窗口记录），以及 VisualSnapshot/VisualPreview 的
// 解码与预览。legacy.rs 的 PURIRING 无版本前缀布局（writer 0x415b70 / 0x411950，
// reader 0x415c40 / 0x413e00）作为 SavedImage/SavedScene 的 Legacy 方法并入。
//
// 边界：
//   - text.rs/window.rs 见 snapshot_visual_text.go；draw.rs/collision.rs 见
//     snapshot_visual_draw.go。
//   - 本文件同时声明快照层需要的 render::message / render::scene / host::image
//     数据类型的 Go 投影（TextObject、MessageWindow、DrawState、SceneObject、
//     ObjectImage 等）。它们只覆盖快照编解码与预览用到的字段，完整运行时行为
//     属于各自的 render 模块。
//   - 像素级图像过滤的行模式（256/512）与解码缓存属于 render/raster，本文件只
//     实现快照允许的颜色模式（1/2/17），其余给出明确边界错误。
package format

import (
	"fmt"
	"math"
	"sort"
)

const (
	maxVisualNodes  = 2048
	maxVisualDepth  = 32
	maxVisualPixels = 64 * 1024 * 1024
)

// RestorePixels 是实时 Runtime 快照恢复时重建全部对象/窗口的聚合解码像素预算。
// 单图像与离线预览仍受 maxVisualPixels（64 MiB）限制，而现代 1080p/2K 构建
// （如 hapymaher_re）常有 7+ 个同时存在的 HD 图层，总量超过 80 MiB。
const RestorePixels = 256 * 1024 * 1024

// Reader 对应 Rust visual.rs 的 Reader：带越界检查的顺序读取器。
type Reader struct {
	Bytes []byte
	At    int
}

// NewReader 构造读取器。
func NewReader(bytes []byte) *Reader { return &Reader{Bytes: bytes} }

// Take 读 count 字节；越界（含加法溢出）报错。
func (r *Reader) Take(count int) ([]byte, error) {
	if count < 0 || r.At < 0 || r.At > len(r.Bytes) || count > len(r.Bytes)-r.At {
		return nil, fmt.Errorf("truncated snapshot visual record")
	}
	out := r.Bytes[r.At : r.At+count]
	r.At += count
	return out, nil
}

// U16 读小端 u16。
func (r *Reader) U16() (uint16, error) {
	b, err := r.Take(2)
	if err != nil {
		return 0, err
	}
	return uint16(b[0]) | uint16(b[1])<<8, nil
}

// U32 读小端 u32。
func (r *Reader) U32() (uint32, error) {
	b, err := r.Take(4)
	if err != nil {
		return 0, err
	}
	return wordLE(b), nil
}

// Words 读 n 个 u32（对应 Rust 的 const generic words::<N>）。
func (r *Reader) Words(n int) ([]uint32, error) {
	out := make([]uint32, n)
	for i := range out {
		v, err := r.U32()
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// String 读 NUL 结尾字符串，最多扫描 limit 字节；无 NUL 或超界报错。
func (r *Reader) String(limit int) ([]byte, error) {
	end := -1
	for i := r.At; i < len(r.Bytes) && i-r.At < limit; i++ {
		if r.Bytes[i] == 0 {
			end = i - r.At
			break
		}
	}
	if end < 0 {
		return nil, fmt.Errorf("snapshot visual string exceeds bound or lacks NUL")
	}
	out, err := r.Take(end)
	if err != nil {
		return nil, err
	}
	if _, err := r.Take(1); err != nil {
		return nil, err
	}
	return out, nil
}

// Peek 返回下一个小端 u16，不推进；不足两字节返回 ok=false。
func (r *Reader) Peek() (uint16, bool) {
	if r.At < 0 || r.At+2 > len(r.Bytes) {
		return 0, false
	}
	return uint16(r.Bytes[r.At]) | uint16(r.Bytes[r.At+1])<<8, true
}

// Chunk 读 u32 长度前缀的数据块。
func (r *Reader) Chunk() ([]byte, error) {
	n, err := r.U32()
	if err != nil {
		return nil, err
	}
	return r.Take(int(n))
}

// Finish 要求已读到流尾。
func (r *Reader) Finish() error {
	if r.IsEmpty() {
		return nil
	}
	return fmt.Errorf("trailing snapshot visual bytes")
}

// IsEmpty 表示已到流尾。
func (r *Reader) IsEmpty() bool { return r.At == len(r.Bytes) }

// ---------- 快照层使用的宿主数据类型投影 ----------

// DecodedImage 对应 Rust host::image::DecodedImage：解码后的像素与 alpha 标志。
type DecodedImage struct {
	Pixels Image
	Alpha  bool
}

// ImageSource 对应 Rust host::image::ImageSource 的读取面。
// 解码缓存（caches_decodes/cached_decode/store_decode）是宿主优化，见 ApplyFilterCached。
type ImageSource interface {
	Read(name []byte) (*DecodedImage, error)
}

// ObjectImage 对应 Rust render::scene::ObjectImage 的快照相关子集。
type ObjectImage struct {
	Name    []byte
	Pixels  Image
	Alpha   bool
	Filter  *[3]uint32
	Surface bool
}

// NewImage 构造行主序 RGBA 图像并校验尺寸/长度。
func NewImage(width, height uint32, pixels []byte) (Image, error) {
	if uint64(width)*uint64(height)*4 != uint64(len(pixels)) || width == 0 || height == 0 {
		return Image{}, fmt.Errorf("invalid RGBA image dimensions")
	}
	return Image{W: int(width), H: int(height), RGBA: pixels}, nil
}

// ApplyFilterCached 对应 Rust ObjectImage::apply_filter_cached。
// 缓存键是像素内容摘要 + 尺寸 + 参数；内容摘要（RgbaImage::content_digest）与
// 缓存 API 属于宿主/光栅层。为避免用不完整的键错误命中缓存，这里直接计算过滤，
// 由上层在拥有内容摘要时再加缓存。
func (o *ObjectImage) ApplyFilterCached(parameters [3]uint32, source ImageSource) error {
	_ = source
	return o.ApplyFilter(parameters)
}

// ApplyFilter 对应 Rust ObjectImage::apply_filter。
func (o *ObjectImage) ApplyFilter(parameters [3]uint32) error {
	mode, color := parameters[0], parameters[1]
	switch mode {
	case 1, 2, 17:
	case 256, 512:
		pixels, err := filterImageRows(o.Pixels, mode == 256, parameters[2])
		if err != nil {
			return err
		}
		o.Pixels.RGBA, o.Filter = pixels, &parameters
		return nil
	default:
		return fmt.Errorf("image filter mode not implemented; only modes 1, 2, 17, 256 and 512 are verified")
	}
	// 原版 BGRA，这里 RGBA。颜色模式不改 alpha。
	b := byte(color)
	g := byte(color >> 8)
	rr := byte(color >> 16)
	src := o.Pixels.RGBA
	dst := make([]byte, len(src))
	for i := 0; i+3 < len(src); i += 4 {
		var out [3]byte
		switch mode {
		case 1:
			gray := (uint32(src[i])+uint32(src[i+1])+uint32(src[i+2]))/3 + 1
			out = [3]byte{byte(gray * uint32(rr) >> 8), byte(gray * uint32(g) >> 8), byte(gray * uint32(b) >> 8)}
		case 17:
			gray := (76*uint32(src[i]) + 150*uint32(src[i+1]) + 29*uint32(src[i+2])) >> 8
			out = [3]byte{byte(gray * uint32(rr) >> 8), byte(gray * uint32(g) >> 8), byte(gray * uint32(b) >> 8)}
		default: // 2
			out = [3]byte{
				byte(minU32(uint32(src[i])*uint32(rr)>>7, 255)),
				byte(minU32(uint32(src[i+1])*uint32(g)>>7, 255)),
				byte(minU32(uint32(src[i+2])*uint32(b)>>7, 255)),
			}
		}
		dst[i], dst[i+1], dst[i+2], dst[i+3] = out[0], out[1], out[2], src[i+3]
	}
	o.Pixels.RGBA = dst
	f := parameters
	o.Filter = &f
	return nil
}

func minU32(a, b uint32) uint32 {
	if a < b {
		return a
	}
	return b
}

// ObjectEffect 对应 Rust render::scene::ObjectEffect：每个对象的特效参数与
// 生成的子对象。快照序列化 Words，装载时重建 Children。
type ObjectEffect struct {
	// 活动标志、九个参数与已流逝毫秒（原生对象 +6264..+6304）。
	Words    [11]uint32
	Children []*SceneObject
	// activeStart 对应 Rust 私有字段 active_start。
	activeStart int
}

// InactiveObjectEffect 对应 Rust ObjectEffect::inactive。
func InactiveObjectEffect(words [11]uint32) *ObjectEffect {
	return &ObjectEffect{Words: words}
}

// GeneratedCount 对应 Rust ObjectEffect::generated_count。
func (e *ObjectEffect) GeneratedCount(draw *DrawState, parameters [9]uint32) (int, error) {
	d := &draw.Words
	if parameters[0] != 1 && parameters[0] != 16 {
		return 0, fmt.Errorf("object effect supports only row wave (1) and afterimages (16)")
	}
	count := d[5]
	if parameters[0] == 16 {
		count = parameters[5]
	}
	limit := uint32(2048)
	if parameters[0] == 16 {
		limit = 1024
	}
	if count > limit || d[4] > snapshotMaxI16 || d[5] > snapshotMaxI16 {
		return 0, fmt.Errorf("object effect exceeds its native index table or geometry bounds")
	}
	if parameters[0] == 1 && count != 0 && (parameters[4] == 0 || parameters[8] == 0) {
		return 0, fmt.Errorf("row wave spacing and period must be nonzero")
	}
	if parameters[0] == 1 {
		return int(count), nil
	}
	return int(count*2 - 1), nil
}

// objectEffectWave 对应 Rust ObjectEffect::wave：用行号、宽度算正弦偏移。
func objectEffectWave(words *[11]uint32, row, width uint32) uint32 {
	phase := words[10] + row*words[8]/words[5]
	angle := (phase % words[9]) * 36000 / words[9]
	radians := float64(int32(angle)) / 18000.0 * math.Pi
	return uint32(int32(math.Sin(radians) * float64(width/2)))
}

// CreateObjectEffect 对应 Rust ObjectEffect::create。
func CreateObjectEffect(draw *DrawState, logicalSize [2]uint32, parameters [9]uint32) (*ObjectEffect, error) {
	var words [11]uint32
	words[0] = 1
	copy(words[1:10], parameters[:])
	d := &draw.Words
	if _, err := (&ObjectEffect{}).GeneratedCount(draw, parameters); err != nil {
		return nil, err
	}
	count := d[5]
	if words[1] == 16 {
		count = words[6]
	}
	effect := &ObjectEffect{Words: words}
	for i := uint32(0); i < count; i++ {
		child := func(negative bool) *SceneObject {
			childDraw := &DrawState{}
			w := &childDraw.Words
			w[4] = d[4]
			if words[1] == 1 {
				w[5] = 1
				w[3] = i
			} else {
				w[5] = d[5]
			}
			copy(w[6:8], d[6:8])
			copy(w[8:10], d[8:10])
			if words[1] == 1 {
				w[10] = d[10]
				w[17] = d[17]
				w[18] = math.Float32bits(float32(words[4]) / 1000.0)
				offset := objectEffectWave(&words, i, d[4]) + d[4]/2
				w[6] = d[6] + offset
				w[8] = d[8] + offset
				w[9] = d[9] + i
			} else {
				w[10] = d[10] - i
				w[17] = 255 / (i + 1)
				offset := words[5] * i
				if negative {
					w[8] = d[8] - offset
				} else {
					w[8] = d[8] + offset
				}
			}
			childObject := NewSceneObject()
			childObject.Draw = childDraw
			childObject.LogicalSize = logicalSize
			childObject.Flags = 0
			return childObject
		}
		effect.Children = append(effect.Children, child(false))
		if words[1] == 16 && i != 0 {
			effect.Children = append(effect.Children, child(true))
		}
	}
	return effect, nil
}

// ImageChange 对应 Rust render::scene::ImageChange 的字段投影（交叉淡入替换）。
type ImageChange struct {
	Previous *SceneObject
	Common   *SceneObject
	Duration uint32
	Elapsed  uint32
}

// SceneObject 对应 Rust render::scene::SceneObject 的快照相关子集。
type SceneObject struct {
	CollisionVertices *[][3]uint32
	Image             *ObjectImage
	SecondaryImage    *ObjectImage
	Children          map[uint16]*SceneObject
	Draw              *DrawState
	Flags             uint32
	Shown             bool
	LogicalSize       [2]uint32
	Dispose           bool
	Change            *ImageChange
	SpecialEffect     *ObjectEffect
}

// NewSceneObject 对应 Rust SceneObject::default（构造器把 shown 初始化为 1）。
func NewSceneObject() *SceneObject {
	return &SceneObject{Shown: true, Children: make(map[uint16]*SceneObject)}
}

// ClearState 对应 Rust render::scene::ClearState。
type ClearState struct {
	Color uint32
	Depth bool
}

// SceneHost 对应 Rust SceneHost 的预览子集。
type SceneHost struct {
	Clear   ClearState
	Objects map[uint8]*SceneObject
}

// SnapshotPreviewScene 对应 Rust SceneHost::snapshot_preview：独立预览宿主，
// 不安装计时器、相机、VM、音频、辅助文本或全局效果。
func SnapshotPreviewScene(clear ClearState, objects map[uint8]*SceneObject) *SceneHost {
	return &SceneHost{Clear: clear, Objects: objects}
}

// MessageHost 对应 Rust MessageHost 的预览子集。
type MessageHost struct {
	Texts   [12]*TextObject
	Windows [8]*MessageWindow
}

// SnapshotPreviewMessages 对应 Rust MessageHost::snapshot_preview。
func SnapshotPreviewMessages(texts [12]*TextObject, windows [8]*MessageWindow) *MessageHost {
	return &MessageHost{Texts: texts, Windows: windows}
}

// ---------- SavedImage ----------

// SavedImage 对应 Rust SavedImage。
type SavedImage struct {
	// kind 0 的匿名图像为空：重载时重建不透明黑色像素，而非保存捕获/缩略图原内存。
	Name []byte
	Size [2]uint32
	// Filter 是 Some(参数) 时启用过滤。
	Filter *[3]uint32
	// DisabledFilter 是过滤禁用时保留的参数（装载时忽略）。
	DisabledFilter [3]uint32
	// Surface 为 Some(alpha) 表示无资源文件名的 kind-3 空白绘制面。
	Surface *bool
}

// Chunk 追加 `u16 tag, u32 length, body`（可视记录内部的块分帧）。
func Chunk(out *[]byte, tag uint16, body []byte) {
	*out = append(*out, byte(tag), byte(tag>>8))
	n := uint32(len(body))
	*out = append(*out, byte(n), byte(n>>8), byte(n>>16), byte(n>>24))
	*out = append(*out, body...)
}

func appendWords(out *[]byte, words []uint32) {
	for _, word := range words {
		*out = append(*out, byte(word), byte(word>>8), byte(word>>16), byte(word>>24))
	}
}

// EncodeWithLayout 对应 Rust SavedImage::encode_with_layout。
func (i *SavedImage) EncodeWithLayout(layout SnapshotLayout) ([]byte, error) {
	if layout == SnapshotTextV1SceneLegacy {
		return i.EncodeLegacy()
	}
	bytes := i.Encode()
	if layout == SnapshotTextV1SceneV1 {
		if i.Surface != nil && *i.Surface {
			return nil, fmt.Errorf("snapshot image v2 surfaces are not implemented")
		}
		copy(bytes[:4], []byte{2, 0, 0, 0})
		bytes = append(bytes[:36], bytes[40:]...)
	}
	return bytes, nil
}

// Encode 对应 Rust SavedImage::encode（图像写入器 0x140030030 的文件/匿名 kind-0/表面分支）。
func (i *SavedImage) Encode() []byte {
	enabled := uint32(0)
	params := i.DisabledFilter
	if i.Filter != nil {
		enabled = 1
		params = *i.Filter
	}
	kind := uint32(0)
	alpha := uint32(0)
	if i.Surface != nil {
		kind = 3
		if *i.Surface {
			alpha = 1
		}
	}
	var out []byte
	appendWords(&out, []uint32{3, 0, 0, kind, 0, enabled})
	appendWords(&out, params[:])
	appendWords(&out, []uint32{alpha})
	out = append(out, i.Name...)
	out = append(out, 0, 0)
	appendWords(&out, []uint32{0, i.Size[0], i.Size[1]})
	return out
}

// SavedImageFromImage 对应 Rust SavedImage::from_image。
func SavedImageFromImage(image *ObjectImage) (*SavedImage, error) {
	if image.Surface && image.Filter != nil {
		return nil, fmt.Errorf("saving a filtered surface image is not implemented")
	}
	name := image.Name
	if image.Surface {
		name = nil
	}
	var surface *bool
	if image.Surface {
		alpha := image.Alpha
		surface = &alpha
	}
	return &SavedImage{
		Name:           append([]byte(nil), name...),
		Size:           [2]uint32{uint32(image.Pixels.W), uint32(image.Pixels.H)},
		Filter:         image.Filter,
		DisabledFilter: [3]uint32{},
		Surface:        surface,
	}, nil
}

// DecodeWithLayout 对应 Rust SavedImage::decode_with_layout。
func (i *SavedImage) DecodeWithLayout(bytes []byte, layout SnapshotLayout) error {
	if layout == SnapshotTextV1SceneLegacy {
		return i.decodeLegacy(bytes)
	}
	textV1SceneV1 := layout == SnapshotTextV1SceneV1
	r := NewReader(bytes)
	var h [10]uint32
	if textV1SceneV1 {
		v2, err := r.Words(9)
		if err != nil {
			return err
		}
		copy(h[:9], v2)
	} else {
		v10, err := r.Words(10)
		if err != nil {
			return err
		}
		copy(h[:], v10)
	}
	wantVersion := uint32(3)
	if textV1SceneV1 {
		wantVersion = 2
	}
	if h[0] != wantVersion {
		return fmt.Errorf("unsupported snapshot image version")
	}
	// kind 3 是带 alpha 标志的空白表面；装载器忽略其 filter。
	surface := h[3] == 3
	bad := h[1] != 0 || h[2] != 0 || h[4] != 0
	if !(h[3] == 0 || (surface && h[5] == 0 && h[6] == 0 && h[7] == 0 && h[8] == 0 && h[9] <= 1)) {
		bad = true
	}
	if !surface && h[9] != 0 {
		bad = true
	}
	if bad {
		return fmt.Errorf("unsupported snapshot image kind, flags or subobject")
	}
	if h[5] > 1 {
		return fmt.Errorf("unsupported snapshot image filter flag")
	}
	var filter *[3]uint32
	if h[5] != 0 {
		f := [3]uint32{h[6], h[7], h[8]}
		filter = &f
	}
	if filter != nil {
		mode := filter[0]
		ok := mode == 2 || mode == 17 || mode == 256 || mode == 512 || (textV1SceneV1 && mode == 1)
		if !ok {
			return fmt.Errorf("unsupported snapshot image filter")
		}
	}
	name, err := r.String(64)
	if err != nil {
		return err
	}
	second, err := r.String(32)
	if err != nil {
		return err
	}
	if (surface && len(name) > 0) || len(second) > 0 {
		return fmt.Errorf("snapshot named surface or compound image is not implemented")
	}
	tail, err := r.Words(3)
	if err != nil {
		return err
	}
	if err := r.Finish(); err != nil {
		return err
	}
	if tail[0] != 0 {
		return fmt.Errorf("snapshot alternate image resource manager is not implemented")
	}
	if tail[1] == 0 || tail[2] == 0 || uint64(tail[1])*uint64(tail[2]) > uint64(maxVisualPixels/4) {
		return fmt.Errorf("snapshot image dimensions exceed preview budget")
	}
	i.Name = append([]byte(nil), name...)
	i.Size = [2]uint32{tail[1], tail[2]}
	i.Filter = filter
	i.DisabledFilter = [3]uint32{}
	if filter == nil {
		i.DisabledFilter = [3]uint32{h[6], h[7], h[8]}
	}
	i.Surface = nil
	if surface {
		alpha := h[9] != 0
		i.Surface = &alpha
	}
	return nil
}

// Load 对应 Rust SavedImage::load：先按保存尺寸检查预算再分配/解码。
func (i *SavedImage) Load(source ImageSource, budget *int) (*ObjectImage, error) {
	required := uint64(i.Size[0]) * uint64(i.Size[1]) * 4
	if required == 0 || required > uint64(maxVisualPixels) {
		return nil, fmt.Errorf("snapshot image exceeds single-image limit")
	}
	if required > uint64(*budget) {
		return nil, fmt.Errorf("snapshot preview exceeds decoded image budget")
	}
	if i.Surface != nil || len(i.Name) == 0 {
		// kind 3 建空白表面（影片记录提供帧）；空名 kind 0 调 0x140032b10(...,1)
		// 重建不透明黑色 CPU 像素。原生快照从不保存这些像素。
		*budget -= int(required)
		pixels := make([]byte, int(required))
		if i.Surface == nil {
			for p := 0; p+3 < len(pixels); p += 4 {
				pixels[p+3] = 255
			}
		}
		image, err := NewImage(i.Size[0], i.Size[1], pixels)
		if err != nil {
			return nil, err
		}
		alpha := true
		if i.Surface != nil {
			alpha = *i.Surface
		}
		return &ObjectImage{
			Filter:  nil,
			Name:    nil,
			Pixels:  image,
			Alpha:   alpha,
			Surface: i.Surface != nil,
		}, nil
	}
	decoded, err := source.Read(i.Name)
	if err != nil {
		return nil, err
	}
	if decoded == nil {
		return nil, fmt.Errorf("snapshot image is missing or has an unknown codec")
	}
	if i.Size != ([2]uint32{uint32(decoded.Pixels.W), uint32(decoded.Pixels.H)}) {
		return nil, fmt.Errorf("snapshot image dimensions disagree with resource")
	}
	if len(decoded.Pixels.RGBA) > *budget {
		return nil, fmt.Errorf("snapshot preview exceeds decoded image budget")
	}
	*budget -= len(decoded.Pixels.RGBA)
	image := &ObjectImage{
		Name:   append([]byte(nil), i.Name...),
		Pixels: decoded.Pixels,
		Alpha:  decoded.Alpha,
	}
	if i.Filter != nil {
		if err := image.ApplyFilterCached(*i.Filter, source); err != nil {
			return nil, err
		}
	}
	return image, nil
}

// ---------- SavedScene ----------

// SavedScene 对应 Rust SavedScene。
type SavedScene struct {
	Shown       bool
	Flags       uint32
	LogicalSize [2]uint32
	Image       *SavedImage
	// SecondaryImage 是 Some 时的第二纹理。
	SecondaryImage *SavedImage
	Draw           *DrawState
	// CollisionVertices 为 nil 表示没有 0x749 块；指向空切片表示“已分配但空”的网格。
	CollisionVertices *[][3]uint32
	// EffectWords 是每对象特效参数字；活动模式 1/16 装载时重建生成的子对象。
	EffectWords [11]uint32
	Children    map[uint16]*SavedScene
}

// DecodeSavedScene 对应 Rust SavedScene::decode（默认 TextV3）。
func DecodeSavedScene(bytes []byte, depth int, nodes *int) (*SavedScene, error) {
	return DecodeSavedSceneWithLayout(bytes, depth, nodes, SnapshotTextV3)
}

// DecodeSavedSceneWithLayout 对应 Rust SavedScene::decode_with_layout。
func DecodeSavedSceneWithLayout(bytes []byte, depth int, nodes *int, layout SnapshotLayout) (*SavedScene, error) {
	if depth > maxVisualDepth || *nodes == maxVisualNodes {
		return nil, fmt.Errorf("snapshot scene nesting or node budget exceeded")
	}
	*nodes = *nodes + 1
	if layout == SnapshotTextV1SceneLegacy {
		return decodeSavedSceneLegacy(bytes, depth, nodes)
	}
	r := NewReader(bytes)
	sceneV4 := layout == SnapshotTextV3SceneV4
	textV1SceneV1 := layout == SnapshotTextV1SceneV1
	first, err := r.U16()
	if err != nil {
		return nil, err
	}
	version, err := r.U16()
	if err != nil {
		return nil, err
	}
	wantVersion := uint16(3)
	switch {
	case textV1SceneV1:
		wantVersion = 1
	case layout == SnapshotTextV1SceneV2 || layout == SnapshotTextV1SceneV2Collision:
		wantVersion = 2
	case sceneV4:
		wantVersion = 4
	}
	if first != 0xffff || version != wantVersion {
		return nil, fmt.Errorf("unsupported snapshot scene version")
	}
	var h [8]uint32
	if sceneV4 {
		w, err := r.Words(5)
		if err != nil {
			return nil, err
		}
		h = [8]uint32{w[0], w[1], w[2], 0, 0, 0, w[3], w[4]}
	} else if layout.TextVersion() == 1 {
		w, err := r.Words(6)
		if err != nil {
			return nil, err
		}
		h = [8]uint32{w[0], w[1], w[2], w[3], 0, 0, w[4], w[5]}
	} else {
		w, err := r.Words(8)
		if err != nil {
			return nil, err
		}
		copy(h[:], w)
	}
	if h[0] > 1 || h[3] != 0 || h[4] != 0 || h[5] != 0 {
		return nil, fmt.Errorf("unsupported snapshot scene kind or metadata")
	}
	var image, secondaryImage *SavedImage
	var draw *DrawState
	var collisionVertices *[][3]uint32
	// 原生格式是固定顺序的可选块，其后是无 tag 的 44 字节特效块；不要扫描任意字找 tag。
	for _, tag := range []uint16{0x740, 0x741, 0x745, 0x749, 0x780} {
		if p, ok := r.Peek(); !ok || p != tag {
			continue
		}
		if _, err := r.U16(); err != nil {
			return nil, err
		}
		body, err := r.Chunk()
		if err != nil {
			return nil, err
		}
		switch tag {
		case 0x740:
			img := &SavedImage{}
			if err := img.DecodeWithLayout(body, layout); err != nil {
				return nil, err
			}
			image = img
		case 0x741:
			img := &SavedImage{}
			if err := img.DecodeWithLayout(body, layout); err != nil {
				return nil, err
			}
			secondaryImage = img
		case 0x749:
			if layout.TextVersion() != 1 || layout == SnapshotTextV1SceneV2Collision {
				vertices, err := decodeCollision(body)
				if err != nil {
					return nil, err
				}
				collisionVertices = &vertices
			} else {
				return nil, fmt.Errorf("snapshot scene special image or effect is not implemented")
			}
		case 0x780:
			d, err := decodeDrawWithLayout(body, layout)
			if err != nil {
				return nil, err
			}
			draw = d
		default: // 0x745
			return nil, fmt.Errorf("snapshot scene special image or effect is not implemented")
		}
	}
	if (h[0] == 1) != (draw != nil) {
		return nil, fmt.Errorf("snapshot scene kind disagrees with draw state")
	}
	var effectWords [11]uint32
	if !textV1SceneV1 {
		w, err := r.Words(11)
		if err != nil {
			return nil, err
		}
		copy(effectWords[:], w)
	}
	if effectWords[0] != 0 {
		if draw == nil {
			return nil, fmt.Errorf("saved object effect needs a draw state")
		}
		var params [9]uint32
		copy(params[:], effectWords[1:10])
		generated, err := (&ObjectEffect{}).GeneratedCount(draw, params)
		if err != nil {
			return nil, err
		}
		*nodes += generated
		if *nodes > maxVisualNodes {
			return nil, fmt.Errorf("saved object effects exceed the scene node budget")
		}
	}
	children := make(map[uint16]*SavedScene)
	for {
		p, ok := r.Peek()
		if !ok || p != 0x700 {
			break
		}
		if _, err := r.U16(); err != nil {
			return nil, err
		}
		slot, err := r.U16()
		if err != nil {
			return nil, err
		}
		body, err := r.Chunk()
		if err != nil {
			return nil, err
		}
		if slot >= layout.ChildSlots() {
			return nil, fmt.Errorf("snapshot child slot is invalid or duplicated")
		}
		if _, dup := children[slot]; dup {
			return nil, fmt.Errorf("snapshot child slot is invalid or duplicated")
		}
		child, err := DecodeSavedSceneWithLayout(body, depth+1, nodes, layout)
		if err != nil {
			return nil, err
		}
		children[slot] = child
	}
	if len(children) != 0 && h[2]&0x8000_0000 == 0 {
		return nil, fmt.Errorf("snapshot children lack inheritance flag")
	}
	term, err := r.U16()
	if err != nil {
		return nil, err
	}
	if term != 0xf0f0 {
		return nil, fmt.Errorf("invalid snapshot scene terminator")
	}
	if err := r.Finish(); err != nil {
		return nil, err
	}
	return &SavedScene{
		Shown:             h[1] != 0,
		Flags:             h[2],
		LogicalSize:       [2]uint32{h[6], h[7]},
		Image:             image,
		SecondaryImage:    secondaryImage,
		Draw:              draw,
		CollisionVertices: collisionVertices,
		EffectWords:       effectWords,
		Children:          children,
	}, nil
}

// Encode 对应 Rust SavedScene::encode（默认 TextV3；Rust 里仅 #[cfg(test)]）。
func (s *SavedScene) Encode() ([]byte, error) {
	return s.EncodeWithLayout(SnapshotTextV3)
}

// EncodeWithLayout 对应 Rust SavedScene::encode_with_layout（场景写入器 0x14003a4a0 的支持子集）。
func (s *SavedScene) EncodeWithLayout(layout SnapshotLayout) ([]byte, error) {
	if layout == SnapshotTextV1SceneLegacy {
		return s.encodeLegacy()
	}
	out := make([]byte, 0, 256)
	out = append(out, 0xff, 0xff)
	sceneV4 := layout == SnapshotTextV3SceneV4
	textV1SceneV1 := layout == SnapshotTextV1SceneV1
	if layout == SnapshotTextV1SceneV2 && s.CollisionVertices != nil {
		return nil, fmt.Errorf("scene v2 has no collision mesh representation")
	}
	if textV1SceneV1 && (s.CollisionVertices != nil || s.EffectWords != ([11]uint32{})) {
		return nil, fmt.Errorf("scene v1 has no collision or image-change representation")
	}
	version := uint16(3)
	switch {
	case textV1SceneV1:
		version = 1
	case layout == SnapshotTextV1SceneV2 || layout == SnapshotTextV1SceneV2Collision:
		version = 2
	case sceneV4:
		version = 4
	}
	out = append(out, byte(version), byte(version>>8))
	header := [8]uint32{0, 0, s.Flags, 0, 0, 0, s.LogicalSize[0], s.LogicalSize[1]}
	if s.Draw != nil {
		header[0] = 1
	}
	if s.Shown {
		header[1] = 1
	}
	if sceneV4 {
		appendWords(&out, header[:3])
		appendWords(&out, header[6:])
	} else if layout.TextVersion() == 1 {
		appendWords(&out, header[:4])
		appendWords(&out, header[6:])
	} else {
		appendWords(&out, header[:])
	}
	if s.Image != nil {
		body, err := s.Image.EncodeWithLayout(layout)
		if err != nil {
			return nil, err
		}
		Chunk(&out, 0x740, body)
	}
	if s.SecondaryImage != nil {
		body, err := s.SecondaryImage.EncodeWithLayout(layout)
		if err != nil {
			return nil, err
		}
		Chunk(&out, 0x741, body)
	}
	if s.CollisionVertices != nil {
		body, err := encodeCollision(*s.CollisionVertices)
		if err != nil {
			return nil, err
		}
		Chunk(&out, 0x749, body)
	}
	if s.Draw != nil {
		body, err := encodeDrawWithLayout(s.Draw, layout)
		if err != nil {
			return nil, err
		}
		Chunk(&out, 0x780, body)
	}
	if !textV1SceneV1 {
		appendWords(&out, s.EffectWords[:])
	}
	slots := make([]int, 0, len(s.Children))
	for slot := range s.Children {
		slots = append(slots, int(slot))
	}
	sort.Ints(slots)
	for _, slot := range slots {
		child := s.Children[uint16(slot)]
		if uint16(slot) >= layout.ChildSlots() {
			return nil, fmt.Errorf("snapshot child slot is invalid or duplicated")
		}
		out = append(out, 0x00, 0x07)
		out = append(out, byte(slot), byte(slot>>8))
		body, err := child.EncodeWithLayout(layout)
		if err != nil {
			return nil, err
		}
		n := uint32(len(body))
		out = append(out, byte(n), byte(n>>8), byte(n>>16), byte(n>>24))
		out = append(out, body...)
	}
	out = append(out, 0xf0, 0xf0)
	return out, nil
}

// SavedSceneFromObject 对应 Rust SavedScene::from_object：捕获活对象记录，
// 拒绝本写入器无法表达的字段。disposal 标记不保存（与原版一致）。
func SavedSceneFromObject(object *SceneObject) (*SavedScene, error) {
	if object.CollisionVertices != nil {
		if err := validateCollision(*object.CollisionVertices); err != nil {
			return nil, err
		}
	}
	children := make(map[uint16]*SavedScene)
	for slot, child := range object.Children {
		saved, err := SavedSceneFromObject(child)
		if err != nil {
			return nil, err
		}
		children[slot] = saved
	}
	var image, secondary *SavedImage
	if object.Image != nil {
		saved, err := SavedImageFromImage(object.Image)
		if err != nil {
			return nil, err
		}
		image = saved
	}
	if object.SecondaryImage != nil {
		saved, err := SavedImageFromImage(object.SecondaryImage)
		if err != nil {
			return nil, err
		}
		secondary = saved
	}
	effectWords := [11]uint32{}
	if object.SpecialEffect != nil {
		effectWords = object.SpecialEffect.Words
	}
	return &SavedScene{
		Shown:             object.Shown,
		Flags:             object.Flags,
		LogicalSize:       object.LogicalSize,
		Image:             image,
		SecondaryImage:    secondary,
		Draw:              CloneDrawState(object.Draw),
		CollisionVertices: cloneCollision(object.CollisionVertices),
		EffectWords:       effectWords,
		Children:          children,
	}, nil
}

// cloneCollision 深拷贝可选的碰撞顶点流（对应 Rust Option<Vec<_>>::clone）。
func cloneCollision(vertices *[][3]uint32) *[][3]uint32 {
	if vertices == nil {
		return nil
	}
	out := make([][3]uint32, len(*vertices))
	copy(out, *vertices)
	return &out
}

// Load 对应 Rust SavedScene::load：从记录重建场景对象（图像经 source 解码）。
func (s *SavedScene) Load(source ImageSource, budget *int) (*SceneObject, error) {
	object := &SceneObject{
		Shown:             s.Shown,
		Flags:             s.Flags,
		LogicalSize:       s.LogicalSize,
		Draw:              CloneDrawState(s.Draw),
		CollisionVertices: cloneCollision(s.CollisionVertices),
		Children:          make(map[uint16]*SceneObject),
	}
	if object.Draw != nil {
		resetDrawTransients(object.Draw)
	}
	if s.Image != nil {
		image, err := s.Image.Load(source, budget)
		if err != nil {
			return nil, err
		}
		object.Image = image
	}
	if s.SecondaryImage != nil {
		image, err := s.SecondaryImage.Load(source, budget)
		if err != nil {
			return nil, err
		}
		object.SecondaryImage = image
	}
	if s.EffectWords[0] != 0 {
		// 0x14003d740 只把九个参数传给 0x14003d190；保存的流逝字不恢复，列表重建。
		if object.Draw == nil {
			return nil, fmt.Errorf("saved object effect needs a draw state")
		}
		var params [9]uint32
		copy(params[:], s.EffectWords[1:10])
		effect, err := CreateObjectEffect(object.Draw, object.LogicalSize, params)
		if err != nil {
			return nil, err
		}
		object.SpecialEffect = effect
	} else if s.EffectWords != ([11]uint32{}) {
		object.SpecialEffect = InactiveObjectEffect(s.EffectWords)
	}
	for slot, child := range s.Children {
		loaded, err := child.Load(source, budget)
		if err != nil {
			return nil, err
		}
		object.Children[slot] = loaded
	}
	return object, nil
}

// ---------- SavedWindow ----------

// SavedWindow 对应 Rust SavedWindow：保留尚未建模行为的窗口字。
type SavedWindow struct {
	State       MessageWindow
	LogicalSize [2]uint32
	ButtonWords [32]uint32
	SwitchState uint32
	Scene       SavedScene
}

// SavedWindowFromWindow 对应 Rust SavedWindow::from_window。
func SavedWindowFromWindow(window *MessageWindow, logicalSize [2]uint32) (*SavedWindow, error) {
	state := *window
	state.Object = *NewSceneObject()
	var buttonWords [32]uint32
	for i := range buttonWords {
		buttonWords[i] = window.Buttons[i].StateWord
	}
	scene, err := SavedSceneFromObject(&window.Object)
	if err != nil {
		return nil, err
	}
	return &SavedWindow{
		State:       state,
		LogicalSize: logicalSize,
		ButtonWords: buttonWords,
		SwitchState: window.SwitchState,
		Scene:       *scene,
	}, nil
}

// Load 对应 Rust SavedWindow::load（装载器窗口 0x14005d0c0）：保存字段 +
// 新按钮缓存 + 由记录重建的场景对象。
func (w *SavedWindow) Load(source ImageSource, budget *int) (*MessageWindow, error) {
	object, err := w.Scene.Load(source, budget)
	if err != nil {
		return nil, err
	}
	window := w.State
	window.Object = *object
	window.PressedButton = -1
	return &window, nil
}

// ---------- VisualSnapshot / VisualPreview ----------

// VisualSnapshot 对应 Rust VisualSnapshot：带类型的可视子集，不是完整引擎恢复镜像。
type VisualSnapshot struct {
	clear   ClearState
	texts   [12]*TextObject
	windows [8]*SavedWindow
	objects map[uint8]*SavedScene
	// Uninterpreted 保留本层不解释的记录。
	Uninterpreted []SnapshotRecord
}

// Clear 返回清屏状态。
func (v *VisualSnapshot) Clear() ClearState { return v.clear }

// Texts 返回文本对象槽。
func (v *VisualSnapshot) Texts() [12]*TextObject { return v.texts }

// Windows 返回窗口槽。
func (v *VisualSnapshot) Windows() [8]*SavedWindow { return v.windows }

// Objects 返回场景对象槽。
func (v *VisualSnapshot) Objects() map[uint8]*SavedScene { return v.objects }

// VisualPreview 对应 Rust VisualPreview：独立的渲染/推进宿主。
type VisualPreview struct {
	Scene    *SceneHost
	Messages *MessageHost
}

// DecodeVisualSnapshot 对应 Rust VisualSnapshot::decode(save)。
func DecodeVisualSnapshot(save *Csv2Save) (*VisualSnapshot, error) {
	return DecodeVisualSnapshotRecords(save.Snapshot)
}

// DecodeVisualSnapshotRecords 对应 Rust VisualSnapshot::decode_records。
func DecodeVisualSnapshotRecords(bytes []byte) (*VisualSnapshot, error) {
	records, err := ParseSnapshotRecords(bytes)
	if err != nil {
		return nil, err
	}
	scalar := func(tag uint16) (uint32, error) {
		body, err := uniqueBody(bytes, records, tag)
		if err != nil {
			return 0, err
		}
		r := NewReader(body)
		n, err := r.U32()
		if err != nil {
			return 0, err
		}
		if err := r.Finish(); err != nil {
			return 0, err
		}
		return n, nil
	}
	color, err := scalar(0x200)
	if err != nil {
		return nil, err
	}
	depth, err := scalar(0x203)
	if err != nil {
		return nil, err
	}
	out := &VisualSnapshot{
		clear:   ClearState{Color: color, Depth: depth != 0},
		objects: make(map[uint8]*SavedScene),
	}
	nodes := 0
	for _, record := range records {
		body := bytes[record.Body.Start:record.Body.End]
		index := 0
		if record.HasIndex {
			index = int(record.Index)
		}
		switch record.Tag {
		case 0x200, 0x203:
		case 0x380:
			if index >= 12 || out.texts[index] != nil {
				return nil, fmt.Errorf("invalid or duplicate snapshot text slot")
			}
			text, err := DecodeText(body)
			if err != nil {
				return nil, err
			}
			out.texts[index] = text
		case 0x400:
			if index >= 8 || out.windows[index] != nil {
				return nil, fmt.Errorf("invalid or duplicate snapshot window slot")
			}
			window, err := DecodeWindow(body, &nodes)
			if err != nil {
				return nil, err
			}
			out.windows[index] = window
		case 0x700:
			if index >= 256 {
				return nil, fmt.Errorf("invalid or duplicate snapshot scene slot")
			}
			if _, dup := out.objects[uint8(index)]; dup {
				return nil, fmt.Errorf("invalid or duplicate snapshot scene slot")
			}
			scene, err := DecodeSavedScene(body, 0, &nodes)
			if err != nil {
				return nil, err
			}
			out.objects[uint8(index)] = scene
		default:
			out.Uninterpreted = append(out.Uninterpreted, record)
		}
	}
	for _, window := range out.windows {
		if window == nil {
			continue
		}
		if window.State.Text < 0 || window.State.Text >= len(out.texts) || out.texts[window.State.Text] == nil {
			return nil, fmt.Errorf("snapshot window references absent text")
		}
		text := out.texts[window.State.Text]
		if [2]uint32{uint32(text.LogicalSize[0]), uint32(text.LogicalSize[1])} != window.LogicalSize {
			return nil, fmt.Errorf("snapshot window and text logical sizes disagree")
		}
	}
	return out, nil
}

// Preview 对应 Rust VisualSnapshot::preview：通过调用方已有的只读图像源读取
// 具名资源；全部成功后才返回宿主，不修改任何现有引擎。
func (v *VisualSnapshot) Preview(source ImageSource) (*VisualPreview, error) {
	budget := maxVisualPixels
	objects := make(map[uint8]*SceneObject)
	for slot, saved := range v.objects {
		loaded, err := saved.Load(source, &budget)
		if err != nil {
			return nil, err
		}
		objects[slot] = loaded
	}
	texts := v.texts
	// 文本装载器 0x14005c8f0 从区域原点重新生成字形；先克隆，别改保存记录。
	for i, text := range texts {
		if text != nil {
			clone := CloneTextObject(text)
			clone.Cursor = [2]int32{clone.Area[0], clone.Area[1]}
			texts[i] = clone
		}
	}
	var windows [8]*MessageWindow
	for slot, saved := range v.windows {
		if saved == nil {
			continue
		}
		window := saved.State
		object, err := saved.Scene.Load(source, &budget)
		if err != nil {
			return nil, err
		}
		window.Object = *object
		w := window
		windows[slot] = &w
	}
	return &VisualPreview{
		Scene:    SnapshotPreviewScene(v.clear, objects),
		Messages: SnapshotPreviewMessages(texts, windows),
	}, nil
}

// ---------- legacy.rs：PURIRING 无版本前缀布局 ----------

// legacyLayout 是 legacy.rs 固定使用的布局。
const legacyLayout = SnapshotTextV1SceneLegacy

// EncodeLegacy 对应 Rust SavedImage::encode_legacy。
func (i *SavedImage) EncodeLegacy() ([]byte, error) {
	if i.Filter != nil || i.DisabledFilter != [3]uint32{} || i.Surface != nil {
		return nil, fmt.Errorf("legacy image cannot represent filters or surfaces")
	}
	out := []byte{1, 0, 0, 0}
	appendWords(&out, []uint32{0})
	out = append(out, i.Name...)
	out = append(out, 0, 0)
	appendWords(&out, []uint32{0, i.Size[0], i.Size[1]})
	// 对捕获数据与外部存档记录应用同样的边界检查。
	if _, err := decodeSavedImageLegacy(out); err != nil {
		return nil, err
	}
	return out, nil
}

// decodeSavedImageLegacy 对应 Rust SavedImage::decode_legacy。
func decodeSavedImageLegacy(bytes []byte) (*SavedImage, error) {
	r := NewReader(bytes)
	a, err := r.U16()
	if err != nil {
		return nil, err
	}
	b, err := r.U16()
	if err != nil {
		return nil, err
	}
	c, err := r.U32()
	if err != nil {
		return nil, err
	}
	if a != 1 || b != 0 || c != 0 {
		return nil, fmt.Errorf("unsupported legacy image version or kind")
	}
	name, err := r.String(64)
	if err != nil {
		return nil, err
	}
	second, err := r.String(32)
	if err != nil {
		return nil, err
	}
	if len(second) != 0 {
		return nil, fmt.Errorf("unsupported legacy second image name")
	}
	tail, err := r.Words(3)
	if err != nil {
		return nil, err
	}
	if err := r.Finish(); err != nil {
		return nil, err
	}
	if tail[0] != 0 {
		return nil, fmt.Errorf("legacy alternate image manager is not implemented")
	}
	width, height := tail[1], tail[2]
	if width == 0 || height == 0 || uint64(width)*uint64(height) > uint64(maxVisualPixels/4) {
		return nil, fmt.Errorf("legacy image dimensions exceed preview budget")
	}
	return &SavedImage{
		Name:    append([]byte(nil), name...),
		Size:    [2]uint32{width, height},
		Surface: nil,
	}, nil
}

// decodeLegacy 是 SavedImage 方法形式，供 DecodeWithLayout 分派。
func (i *SavedImage) decodeLegacy(bytes []byte) error {
	out, err := decodeSavedImageLegacy(bytes)
	if err != nil {
		return err
	}
	*i = *out
	return nil
}

// encodeLegacy 对应 Rust SavedScene::encode_legacy。
func (s *SavedScene) encodeLegacy() ([]byte, error) {
	if s.SecondaryImage != nil || s.CollisionVertices != nil || s.EffectWords != ([11]uint32{}) {
		return nil, fmt.Errorf("legacy scene cannot represent secondary images or effects")
	}
	if len(s.Children) != 0 && s.Flags&0x8000_0000 == 0 {
		return nil, fmt.Errorf("snapshot children lack inheritance flag")
	}
	var out []byte
	draw := uint32(0)
	if s.Draw != nil {
		draw = 1
	}
	shown := uint32(0)
	if s.Shown {
		shown = 1
	}
	appendWords(&out, []uint32{draw, shown, s.Flags})
	if s.Image != nil {
		body, err := s.Image.EncodeLegacy()
		if err != nil {
			return nil, err
		}
		Chunk(&out, 0x740, body)
	}
	if s.Draw != nil {
		body, err := encodeDrawWithLayout(s.Draw, legacyLayout)
		if err != nil {
			return nil, err
		}
		Chunk(&out, 0x780, body)
	}
	slots := make([]int, 0, len(s.Children))
	for slot := range s.Children {
		slots = append(slots, int(slot))
	}
	sort.Ints(slots)
	for _, slot := range slots {
		if slot >= 256 {
			return nil, fmt.Errorf("legacy child slot exceeds 255")
		}
		out = append(out, 0x00, 0x07, byte(slot), byte(slot>>8))
		body, err := s.Children[uint16(slot)].EncodeWithLayout(legacyLayout)
		if err != nil {
			return nil, err
		}
		n := uint32(len(body))
		out = append(out, byte(n), byte(n>>8), byte(n>>16), byte(n>>24))
		out = append(out, body...)
	}
	out = append(out, 0xf0, 0xf0)
	return out, nil
}

// decodeSavedSceneLegacy 对应 Rust SavedScene::decode_legacy。
func decodeSavedSceneLegacy(bytes []byte, depth int, nodes *int) (*SavedScene, error) {
	r := NewReader(bytes)
	head, err := r.Words(3)
	if err != nil {
		return nil, err
	}
	kind, shown, flags := head[0], head[1], head[2]
	if kind > 1 {
		return nil, fmt.Errorf("unsupported legacy scene kind")
	}
	var image *SavedImage
	if p, ok := r.Peek(); ok && p == 0x740 {
		if _, err := r.U16(); err != nil {
			return nil, err
		}
		body, err := r.Chunk()
		if err != nil {
			return nil, err
		}
		image, err = decodeSavedImageLegacy(body)
		if err != nil {
			return nil, err
		}
	}
	var draw *DrawState
	if p, ok := r.Peek(); ok && p == 0x780 {
		if _, err := r.U16(); err != nil {
			return nil, err
		}
		body, err := r.Chunk()
		if err != nil {
			return nil, err
		}
		draw, err = decodeDrawWithLayout(body, legacyLayout)
		if err != nil {
			return nil, err
		}
	}
	if (kind == 1) != (draw != nil) {
		return nil, fmt.Errorf("legacy scene kind disagrees with draw state")
	}
	children := make(map[uint16]*SavedScene)
	for {
		p, ok := r.Peek()
		if !ok || p != 0x700 {
			break
		}
		if _, err := r.U16(); err != nil {
			return nil, err
		}
		slot, err := r.U16()
		if err != nil {
			return nil, err
		}
		body, err := r.Chunk()
		if err != nil {
			return nil, err
		}
		if slot >= 256 || flags&0x8000_0000 == 0 {
			return nil, fmt.Errorf("invalid legacy child slot or inheritance flag")
		}
		if _, dup := children[slot]; dup {
			return nil, fmt.Errorf("invalid legacy child slot or inheritance flag")
		}
		child, err := DecodeSavedSceneWithLayout(body, depth+1, nodes, legacyLayout)
		if err != nil {
			return nil, err
		}
		children[slot] = child
	}
	term, err := r.U16()
	if err != nil {
		return nil, err
	}
	if term != 0xf0f0 {
		return nil, fmt.Errorf("invalid legacy scene terminator")
	}
	if err := r.Finish(); err != nil {
		return nil, err
	}
	return &SavedScene{
		Shown:    shown != 0,
		Flags:    flags,
		Image:    image,
		Draw:     draw,
		Children: children,
	}, nil
}
