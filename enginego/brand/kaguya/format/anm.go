package format

import (
	"encoding/binary"
	"errors"
	"math"
)

// Kaguya 的 ANM/PL 是「帧序列容器」而不是单张图片：文件头给出画布锚点、
// 时间线/索引表，每帧再带自己的尺寸与通道数。帧像素是 bottom-up 的 DIB
// 行序，GARbro 用 ImageData.CreateFlipped 垂直翻转后再显示；这里翻成
// 原点左上，并保持原始的 BGR(A) 通道顺序（与 Image 的 BGRA8888 约定一致）。
//
// 参考实现：GARbro ArcFormats/Kaguya/ArcANM.cs（AN00/AN10/AN20）、
// ArcAN21.cs（AN21）、ArcPLT.cs 与 ArcPL00.cs/ArcPL10.cs（PL00/PL10）。
// 这些格式除了 4 字节 magic 没有公共头，各版本的字段位置都不同，所以下面
// 每个 decode 函数都严格按对应 C# 读取顺序逐字段推进。

var (
	anmErrShort   = errors.New("kaguya/format: ANM 数据不完整")
	anmErrHeader  = errors.New("kaguya/format: ANM 头非法")
	anmErrUnknown = errors.New("kaguya/format: 未知 ANM 格式")
)

const (
	// 与 GARbro ArchiveFormat.IsSaneCount 一致：0 < count < 0x40000。
	// AN21/PL10 的帧数是有符号 i16，负数也必须拒绝。
	anmMaxFrames = 0x40000
	// 单帧（输入或输出的 BGRA）上限。ANM 的宽高各可到 0x8000，
	// 理论上一帧 4GB；不设上限时一个伪造头就能让 make 直接 OOM。
	anmMaxFrameBytes = 128 << 20
	// 整个动画的累计上限：DecodeANM 一次性返回全部帧，调用方
	// 没有机会在中途说「够了」，只能在这里挡住超大的容器。
	anmMaxTotalBytes = 512 << 20
)

// ANMStep holds an animation frame for a number of engine ticks.
type ANMStep struct {
	Frame int // -1 leaves the layer transparent for this step.
	Ticks int
}

type ANM struct {
	Frames   []*Image
	Delays   []int // Retained for callers of the frame decoder.
	Timeline []ANMStep
	Loop     bool
	tracks   []anmTrack
	duration int64
}

func (a *ANM) setTimeline(steps []ANMStep, loop bool) {
	for _, step := range steps {
		if step.Frame < -1 || step.Frame >= len(a.Frames) {
			continue
		}
		step.Ticks = max(step.Ticks, 1)
		if last := len(a.Timeline) - 1; last >= 0 && a.Timeline[last].Frame == step.Frame {
			a.Timeline[last].Ticks += step.Ticks
		} else {
			a.Timeline = append(a.Timeline, step)
		}
	}
	a.Loop = loop
	if len(a.Timeline) != 0 {
		var keys []anmKey
		for _, step := range a.Timeline {
			keys = append(keys, anmKey{tick: a.duration, frame: step.Frame})
			a.duration += int64(step.Ticks)
		}
		a.tracks = []anmTrack{{keys: keys}}
	}
}

func (a *ANM) setLegacyTimeline(data []byte, count int) {
	steps := make([]ANMStep, count)
	for i := range steps {
		entry := data[24+i*4:]
		steps[i] = ANMStep{
			Ticks: int(binary.LittleEndian.Uint16(entry)),
			Frame: int(int16(binary.LittleEndian.Uint16(entry[2:]))),
		}
	}
	a.setTimeline(steps, binary.LittleEndian.Uint16(data[22:]) != 0)
}

// IsANM 判断是否 ANM/PL 容器（AN00/AN10/AN20/AN21/PL00/PL10）。
//
// PLT 是 .plt 扩展名家族的统称，GARbro 里没有独立的 "PLT" magic，
// 只有 PL00/PL10 两种头。
func IsANM(data []byte) bool {
	if len(data) < 4 {
		return false
	}
	switch string(data[:4]) {
	case "AN00", "AN10", "AN20", "AN21", "PL00", "PL10":
		return true
	}
	return false
}

// DecodeANM 把 ANM/PL 动画容器解成全部帧（BGRA8888、原点左上）。
func DecodeANM(data []byte) (*ANM, error) {
	if len(data) < 4 {
		return nil, anmErrShort
	}
	switch string(data[:4]) {
	case "AN00":
		return decodeAN00(data)
	case "AN10":
		return decodeAN10(data)
	case "AN20":
		return decodeAN20(data)
	case "AN21":
		return decodeAN21(data)
	case "PL00":
		return decodePL00(data)
	case "PL10":
		return decodePL10(data)
	}
	return nil, anmErrUnknown
}

// anmReader 是带边界检查的小端顺序读取器。所有偏移都用 int，
// 每次读取前先确认剩余长度，越界只返回错误、不 panic。
type anmReader struct {
	data []byte
	pos  int
}

func (r *anmReader) remaining() int { return len(r.data) - r.pos }

func (r *anmReader) skip(n int) error {
	if n < 0 || n > r.remaining() {
		return anmErrShort
	}
	r.pos += n
	return nil
}

func (r *anmReader) u8() (int, error) {
	if r.remaining() < 1 {
		return 0, anmErrShort
	}
	v := int(r.data[r.pos])
	r.pos++
	return v, nil
}

func (r *anmReader) u16() (int, error) {
	if r.remaining() < 2 {
		return 0, anmErrShort
	}
	v := int(binary.LittleEndian.Uint16(r.data[r.pos:]))
	r.pos += 2
	return v, nil
}

func (r *anmReader) i16() (int, error) {
	v, err := r.u16()
	if err != nil {
		return 0, err
	}
	return int(int16(v)), nil
}

func (r *anmReader) u32() (uint32, error) {
	if r.remaining() < 4 {
		return 0, anmErrShort
	}
	v := binary.LittleEndian.Uint32(r.data[r.pos:])
	r.pos += 4
	return v, nil
}

func (r *anmReader) i32() (int, error) {
	v, err := r.u32()
	if err != nil {
		return 0, err
	}
	return int(int32(v)), nil
}

// bytes 返回 n 字节的切片视图；不复制，调用方只读。
func (r *anmReader) bytes(n int) ([]byte, error) {
	if n < 0 || n > r.remaining() {
		return nil, anmErrShort
	}
	b := r.data[r.pos : r.pos+n]
	r.pos += n
	return b, nil
}

func anmSaneCount(n int) bool { return n > 0 && n < anmMaxFrames }

func anmChannelOK(n int) bool { return n == 1 || n == 3 || n == 4 }

// anmReadDim 读一个 u32 宽/高。超过 imgMaxDim 的值与 GARbro 的元数据
// 校验一致地视为坏头，避免后面 w*h*4 的分配。
func anmReadDim(r *anmReader) (int, error) {
	v, err := r.u32()
	if err != nil {
		return 0, err
	}
	if v > imgMaxDim {
		return 0, anmErrHeader
	}
	return int(v), nil
}

// anmCheckFrameSize 校验一帧的输入字节数（w*h*channels）和输出
// BGRA 字节数（w*h*4），并把输出计入动画总预算。
func anmCheckFrameSize(w, h, channels int, total *int64) (int64, error) {
	if !imgSizeOK(w, h) || !anmChannelOK(channels) {
		return 0, anmErrHeader
	}
	in := int64(w) * int64(h) * int64(channels)
	out := int64(w) * int64(h) * 4
	if in > anmMaxFrameBytes || out > anmMaxFrameBytes || *total+out > anmMaxTotalBytes {
		return 0, anmErrHeader
	}
	*total += out
	return in, nil
}

// anmAnchor 把容器级锚点和帧级锚点相加。int 在 Android 上是 32 位，
// 两个 int32 直接相加会回绕；用 int64 算完再夹到 int32 范围。
func anmAnchor(base, frame int) int {
	v := int64(base) + int64(frame)
	if v > math.MaxInt32 {
		return math.MaxInt32
	}
	if v < math.MinInt32 {
		return math.MinInt32
	}
	return int(v)
}

// anmImage 把 bottom-up 的原始像素翻成 top-down BGRA。
// channels：1=Gray8（alpha 补满）、3=Bgr24（alpha 补满）、4=Bgra32。
// raw 必须至少有 w*h*channels 字节；多出的部分（AN21 的差分缓冲可能比
// 显示区域大）按 GARbro 的行为忽略。
func anmImage(raw []byte, w, h, channels int) (*Image, error) {
	if !imgSizeOK(w, h) || !anmChannelOK(channels) {
		return nil, anmErrHeader
	}
	need := int64(w) * int64(h) * int64(channels)
	out := int64(w) * int64(h) * 4
	if need > int64(len(raw)) {
		return nil, anmErrShort
	}
	if out > anmMaxFrameBytes {
		return nil, anmErrHeader
	}
	pix := make([]byte, int(out))
	copyRowsBottomUp(pix, raw[:need], w, h, channels)
	return &Image{Width: w, Height: h, Pix: pix}, nil
}

// The VFS and decoder must agree on the exact pixel span. Coordinates
// belong to the layer and never increase the byte count of a stored frame.
type anmPixels struct {
	x, y, w, h, channels int
	raw                 []byte
}

func (r *anmReader) readPixels(fixed int, total *int64) (p anmPixels, err error) {
	if p.x, err = r.i32(); err != nil {
		return
	}
	if p.y, err = r.i32(); err != nil {
		return
	}
	if p.w, err = anmReadDim(r); err != nil {
		return
	}
	if p.h, err = anmReadDim(r); err != nil {
		return
	}
	p.channels = fixed
	if fixed == 0 {
		if p.channels, err = anmReadChannel(r); err != nil {
			return
		}
	}
	size, err := anmCheckFrameSize(p.w, p.h, p.channels, total)
	if err != nil {
		return p, err
	}
	p.raw, err = r.bytes(int(size))
	return
}

func anmReadFrame(r *anmReader, baseX, baseY, fixed int, total *int64) (*Image, error) {
	p, err := r.readPixels(fixed, total)
	if err != nil {
		return nil, err
	}
	img, err := anmImage(p.raw, p.w, p.h, p.channels)
	if err != nil {
		return nil, err
	}
	img.OffsetX = anmAnchor(baseX, p.x)
	img.OffsetY = anmAnchor(baseY, p.y)
	return img, nil
}

func anmReadChannel(r *anmReader) (int, error) {
	v, err := r.i32()
	if err != nil {
		return 0, err
	}
	if !anmChannelOK(v) {
		return 0, anmErrHeader
	}
	return v, nil
}

// anmReadTable 读取 AN20/AN21 的命令表与索引区。
// magic 之后是 u16 表项数，每项 1 字节类型 + 变长负载（0 无、1 八字节、
// 2..5 四字节），最后是 u16 计数和 count*8 字节的索引。出现其它类型
// 说明这不是可识别的 ANM，而不是「跳过未知类型」。
func anmReadTable(r *anmReader, commands *[]anmCommand) error {
	if err := r.skip(4); err != nil {
		return err
	}
	n, err := r.u16()
	if err != nil {
		return err
	}
	// GARbro 把位置显式设到 8：表项从 8 开始，6..8 这 2 字节不参与。
	if err := r.skip(2); err != nil {
		return err
	}
	for i := 0; i < n; i++ {
		kind, err := r.u8()
		if err != nil {
			return err
		}
		command := anmCommand{kind: byte(kind)}
		switch kind {
		case 0:
		case 1:
			if command.a, err = r.i32(); err != nil {
				return err
			}
			if command.b, err = r.i32(); err != nil {
				return err
			}
		case 2, 3, 4, 5:
			if command.a, err = r.i32(); err != nil {
				return err
			}
		default:
			return anmErrHeader
		}
		if commands != nil {
			*commands = append(*commands, command)
		}
	}
	count, err := r.u16()
	if err != nil {
		return err
	}
	return r.skip(count * 8)
}

// anmHeader 读 AN00/AN10 共用的 0x16 字节头：offX/offY/canvasW/canvasH/
// 时间线条目数。帧解码后再用帧数校验时间线。
func anmHeader(r *anmReader) (baseX, baseY, timeline int, err error) {
	if err = r.skip(4); err != nil {
		return
	}
	if baseX, err = r.i32(); err != nil {
		return
	}
	if baseY, err = r.i32(); err != nil {
		return
	}
	canvasW, err := r.u32()
	if err != nil {
		return
	}
	canvasH, err := r.u32()
	if err != nil {
		return
	}
	if canvasW > imgMaxDim || canvasH > imgMaxDim {
		err = anmErrHeader
		return
	}
	if timeline, err = r.u16(); err != nil {
		return
	}
	// GARbro 直接 seek 到 0x18+timeline*4：时间线条目从 0x18 开始，
	// 0x16..0x18 还有 2 字节未使用字段，不能漏跳。
	err = r.skip(2 + timeline*4)
	return
}

// decodeAN00：AN00 头之后是真正的帧数，每帧 0x10 头 + w*h*4 的 BGRA 像素。
func decodeAN00(data []byte) (*ANM, error) {
	r := &anmReader{data: data}
	baseX, baseY, timeline, err := anmHeader(r)
	if err != nil {
		return nil, err
	}
	count, err := r.u16()
	if err != nil {
		return nil, err
	}
	if !anmSaneCount(count) {
		return nil, anmErrHeader
	}
	frames := make([]*Image, 0, count)
	var total int64
	for i := 0; i < count; i++ {
		img, err := anmReadFrame(r, baseX, baseY, 4, &total)
		if err != nil {
			return nil, err
		}
		frames = append(frames, img)
	}
	anim := &ANM{Frames: frames, Delays: make([]int, count)}
	anim.setLegacyTimeline(data, timeline)
	return anim, nil
}

// decodeAN10：与 AN00 相同的目录结构，但每帧头是 0x14 字节
// （offX/offY/w/h/channels），像素大小为 channels*w*h。
func decodeAN10(data []byte) (*ANM, error) {
	r := &anmReader{data: data}
	baseX, baseY, timeline, err := anmHeader(r)
	if err != nil {
		return nil, err
	}
	count, err := r.u16()
	if err != nil {
		return nil, err
	}
	if !anmSaneCount(count) {
		return nil, anmErrHeader
	}
	frames := make([]*Image, 0, count)
	var total int64
	for i := 0; i < count; i++ {
		img, err := anmReadFrame(r, baseX, baseY, 0, &total)
		if err != nil {
			return nil, err
		}
		frames = append(frames, img)
	}
	anim := &ANM{Frames: frames, Delays: make([]int, count)}
	anim.setLegacyTimeline(data, timeline)
	return anim, nil
}

// External plates end in a zero count. Only inline VRM clips have
// additional padding and another count before the canvas rectangle.
func (r *anmReader) an20Count() (int, error) {
	count, err := r.u16()
	if err != nil || count != 0 || r.remaining() == 0 {
		return count, err
	}
	if err := r.skip(2); err != nil {
		return 0, err
	}
	return r.u16()
}

// decodeAN20：先跳过变长索引表，再读 u16 帧数与画布信息
// （offX/offY/w/h），随后每帧 0x14 头（offX/offY/w/h/channels）+ 像素。
func decodeAN20(data []byte) (*ANM, error) {
	r := &anmReader{data: data}
	var commands []anmCommand
	if err := anmReadTable(r, &commands); err != nil {
		return nil, err
	}
	count, err := r.an20Count()
	if err != nil {
		return nil, err
	}
	if !anmSaneCount(count) {
		return nil, anmErrHeader
	}
	baseX, err := r.i32()
	if err != nil {
		return nil, err
	}
	baseY, err := r.i32()
	if err != nil {
		return nil, err
	}
	canvasW, err := r.u32()
	if err != nil {
		return nil, err
	}
	canvasH, err := r.u32()
	if err != nil {
		return nil, err
	}
	if canvasW > imgMaxDim || canvasH > imgMaxDim {
		return nil, anmErrHeader
	}
	frames := make([]*Image, 0, count)
	var total int64
	for i := 0; i < count; i++ {
		img, err := anmReadFrame(r, baseX, baseY, 0, &total)
		if err != nil {
			return nil, err
		}
		frames = append(frames, img)
	}
	anim := &ANM{Frames: frames, Delays: make([]int, count)}
	anim.setCommandTimeline(commands, data[6] != 0)
	return anim, nil
}

// decodeAN21：索引表之后是 "[PIC]10"、i16 帧数、16 字节画布矩形、
// 0x14 的帧矩形和通道数。帧 0 是原图，后续帧是
// 「1 字节步长 + u32 压缩大小 + RLE 数据」，解压后与上一帧逐字节相加。
func decodeAN21(data []byte) (*ANM, error) {
	r := &anmReader{data: data}
	var commands []anmCommand
	if err := anmReadTable(r, &commands); err != nil {
		return nil, err
	}
	sig, err := r.bytes(7)
	if err != nil {
		return nil, err
	}
	if string(sig) != "[PIC]10" {
		return nil, anmErrHeader
	}
	count, err := r.i16()
	if err != nil {
		return nil, err
	}
	if !anmSaneCount(count) {
		return nil, anmErrHeader
	}
	anim, err := r.deltaPicture(count)
	if err != nil {
		return nil, err
	}
	anim.setCommandTimeline(commands, data[6] != 0)
	return anim, nil
}

func decodePL10(data []byte) (*ANM, error) {
	r := &anmReader{data: data, pos: 4}
	count, err := r.u16()
	if err != nil {
		return nil, err
	}
	if !anmSaneCount(count) {
		return nil, anmErrHeader
	}
	return r.deltaPicture(count)
}

// PL10 and AN21 share both rectangles. The outer origin positions
// cropped overlays on the canvas, even when the inner origin is zero.
func (r *anmReader) deltaPicture(count int) (*ANM, error) {
	x, err := r.i32()
	if err != nil {
		return nil, err
	}
	y, err := r.i32()
	if err != nil {
		return nil, err
	}
	if err := r.skip(8); err != nil {
		return nil, err
	}
	var total int64
	p, err := r.readPixels(0, &total)
	if err != nil {
		return nil, err
	}
	frames, err := anmDecodeDeltaFrames(r, p, count, total)
	if err != nil {
		return nil, err
	}
	for _, frame := range frames {
		frame.OffsetX = anmAnchor(x, p.x)
		frame.OffsetY = anmAnchor(y, p.y)
	}
	return &ANM{Frames: frames, Delays: make([]int, count)}, nil
}

// decodePL00：PL00 没有 ANM 的时间线，头是 u16 帧数 + 画布信息，
// 之后每帧 0x14 头（offX/offY/w/h/channels）+ 像素。0x26 处的通道数
// 其实就是帧 0 头的 channels 字段，解码时用每帧自己的值更可靠。
//
// GARbro 另有 ArcPLT.cs 的旧读法，把画布锚点从偏移 4 开始读（会和帧数
// 重叠）；这里采用 ArcPL00.cs 的偏移 6，帧数据起点 0x16 两者一致。
func decodePL00(data []byte) (*ANM, error) {
	r := &anmReader{data: data}
	if err := r.skip(4); err != nil {
		return nil, err
	}
	count, err := r.u16()
	if err != nil {
		return nil, err
	}
	if !anmSaneCount(count) {
		return nil, anmErrHeader
	}
	baseX, err := r.i32()
	if err != nil {
		return nil, err
	}
	baseY, err := r.i32()
	if err != nil {
		return nil, err
	}
	canvasW, err := r.u32()
	if err != nil {
		return nil, err
	}
	canvasH, err := r.u32()
	if err != nil {
		return nil, err
	}
	if canvasW > imgMaxDim || canvasH > imgMaxDim {
		return nil, anmErrHeader
	}
	frames := make([]*Image, 0, count)
	var total int64
	for i := 0; i < count; i++ {
		img, err := anmReadFrame(r, baseX, baseY, 0, &total)
		if err != nil {
			return nil, err
		}
		frames = append(frames, img)
	}
	return &ANM{Frames: frames, Delays: make([]int, count)}, nil
}

// anmDecodeDeltaFrames 读 AN21/PL10 的帧序列：帧 0 原样，之后是
// RLE 压缩的差分帧。
func anmDecodeDeltaFrames(r *anmReader, p anmPixels, count int, total int64) ([]*Image, error) {
	frames := make([]*Image, 0, count)
	raw, w, h, channels := p.raw, p.w, p.h, p.channels
	img, err := anmImage(raw, w, h, channels)
	if err != nil {
		return nil, err
	}
	frames = append(frames, img)
	prev := raw

	for i := 1; i < count; i++ {
		step, err := r.u8()
		if err != nil {
			return nil, err
		}
		if step == 0 {
			return nil, anmErrHeader
		}
		packed, err := r.u32()
		if err != nil {
			return nil, err
		}
		if int64(packed) > int64(r.remaining()) {
			return nil, anmErrShort
		}
		packedData, err := r.bytes(int(packed))
		if err != nil {
			return nil, err
		}
		// GARbro 的公式：channels*(offX+w)*(offY+h)。偏移非 0 时它比显示
		// 区域大，但 RLE 输出长度就是按这个值编码的，不能改成 w*h。
		unpacked := int64(channels) * (int64(p.x) + int64(w)) * (int64(p.y) + int64(h))
		if unpacked <= 0 || unpacked > anmMaxFrameBytes {
			return nil, anmErrHeader
		}
		pix, err := anmRLE(packedData, int(unpacked), step)
		if err != nil {
			return nil, err
		}
		// 差分帧：原版逐字节模 256 相加。两帧长度理论上相同，
		// 但坏数据可能不同，按较短的一方处理避免越界。
		n := len(pix)
		if len(prev) < n {
			n = len(prev)
		}
		for j := 0; j < n; j++ {
			pix[j] += prev[j]
		}
		out := int64(w) * int64(h) * 4
		if out > anmMaxFrameBytes || total+out > anmMaxTotalBytes {
			return nil, anmErrHeader
		}
		total += out
		img, err := anmImage(pix, w, h, channels)
		if err != nil {
			return nil, err
		}
		frames = append(frames, img)
		prev = pix
	}
	return frames, nil
}

// anmRLE 是 AN21/PL10 的按步长 RLE（GARbro An21Opener.DecompressRLE 的移植）：
// 数据按 rle_step 条「平面」交织存放，每条平面先读 1 字节，之后是
// 字面量或「重复前值」编码；计数最高位为 1 时再读一字节拼成 15 位计数。
// 步长是字节距离而不是行宽，所以必须按原样一字节一字节地走。
func anmRLE(data []byte, unpacked, step int) ([]byte, error) {
	if unpacked <= 0 || step <= 0 || step > unpacked {
		return nil, anmErrHeader
	}
	out := make([]byte, unpacked)
	pos := 0
	read := func() (byte, error) {
		if pos >= len(data) {
			return 0, anmErrShort
		}
		b := data[pos]
		pos++
		return b, nil
	}
	for i := 0; i < step; i++ {
		v1, err := read()
		if err != nil {
			return nil, err
		}
		out[i] = v1
		dst := i + step
		for dst < len(out) {
			v2, err := read()
			if err != nil {
				return nil, err
			}
			out[dst] = v2
			dst += step
			if v2 == v1 {
				c, err := read()
				if err != nil {
					return nil, err
				}
				count := int(c)
				if c&0x80 != 0 {
					hi, err := read()
					if err != nil {
						return nil, err
					}
					count = int(hi) + ((count & 0x7F) << 8) + 128
				}
				for count > 0 && dst < len(out) {
					out[dst] = v2
					dst += step
					count--
				}
				if dst < len(out) {
					v2, err = read()
					if err != nil {
						return nil, err
					}
					out[dst] = v2
					dst += step
				}
			}
			v1 = v2
		}
	}
	return out, nil
}
