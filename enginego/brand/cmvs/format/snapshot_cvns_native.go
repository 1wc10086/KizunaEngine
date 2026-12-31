// 对应 Rust：crates/cmvs-core/src/format/snapshot/cvns/native.rs
// （原版 cvns-20090203 的 CSP1 记录读取器：writer 0x44ebf0 / reader 0x451e60）。
//
// 实现范围：
//   - ParseNativeCvnsSnapshot：把原版 CSP1 快照记录流转换成与 cmvs-rs schema 相同的
//     CvnsSnapshot 运行时模型（native.rs L23-190 的 decode）。
//   - 记录 tag/槽位/长度前缀表、字段偏移表、消息/图像缓冲/精灵/窗口/历史/音频的全部解析。
//
// 与 snapshot.go 的衔接：本文件只产出 CvnsSnapshot（snapshot_cvns.go 定义），不碰根容器。
// 原版 CSP1 的 section 0 载荷由 CSS0/CSP1 容器解出后直接传入；不需要 0xa00 记录。
//
// 注意事项：
//   - 所有 u32_at/i16_at 偏移都是原版结构体偏移；缓冲区长度在进入前已由 take 校验，
//     因此固定偏移读取不会越界（与 Rust 的 try_into().unwrap() 相同前提）。
//   - Rust 在处理消息与窗口配对时对缺失窗口会索引 panic；Go 返回显式错误。
//   - 运行时恢复（图像资源、字体栅格化、音频播放）属于渲染/会话层，不在本文件。
package format

import (
	"bytes"
	"encoding/binary"
	"errors"
)

// CvnsMessageSettings 是原生 CSP1 读取需要的 CvnsMessageHost 字段子集
// （native.rs L27 只用到 text_shadow/read_skip/auto_skip）。
type CvnsMessageSettings struct {
	TextShadow bool
	ReadSkip   bool
	AutoSkip   bool
}

// CvnsNativeSave 对应 native::decode 用到的 Csv2Save 字段：
// section 0 的快照流与 section 2 的主脚本内存镜像。
type CvnsNativeSave struct {
	Snapshot    []byte
	ScriptImage []byte
}

// ParseNativeCvnsSnapshot 对应 native.rs L23-190 的 decode。
//
// 记录表（native.rs L43-75）：
//
//	tag                        槽位上限/长度前缀
//	0x400                       CVNS_MESSAGES(4)，u32 长度
//	0x480                       CVNS_IMAGES(128)，u32 长度
//	0x481                       CVNS_MESSAGES(4) + 本地图像槽(6)，u32 长度
//	0x4c0                       CVNS_SPRITES(1536)，u32 长度
//	0x4c1                       CVNS_MESSAGES(4) + 本地精灵槽(20)，u32 长度
//	0x500                       CVNS_WINDOWS(8)，u32 长度
//	0xff,0x100..=0x10b,0x200..=0x204,0x280,0x281,0x288,0x300   u16 长度
//	0x282,0x283,0x2a0..=0x2a2,0x301,0x540,0x900               u32 长度
//	0x310                       固定 4 字节（BGM 循环采样点）
func ParseNativeCvnsSnapshot(save CvnsNativeSave, starts CvnsStarts, settings CvnsMessageSettings, logicalSize [2]int32) (*CvnsSnapshot, error) {
	if len(save.Snapshot) > cvnsMaxSnapshot {
		return nil, errors.New("original CVNS snapshot exceeds the 3 MiB buffer")
	}
	r := newCvnsReader(save.Snapshot)
	records := make(map[uint16][]byte)
	images := make(map[uint16]SavedCvnsImageBuffer)
	sprites := make(map[uint16]CvnsSprite)
	windows := make(map[uint16]CvnsWindow)
	texts := make(map[uint16]*CvnsTextObject)
	messages := make(map[uint16]*SavedCvnsMessage)

	var err error
	for !r.isEmpty() {
		var tag uint16
		if tag, err = r.u16(); err != nil {
			return nil, err
		}
		slots := 0
		switch tag {
		case 0x400, 0x481, 0x4c1:
			slots = CvnsMessages
		case 0x480:
			slots = CvnsImages
		case 0x4c0:
			slots = CvnsSprites
		case 0x500:
			slots = CvnsWindows
		}
		index := uint16(0)
		if slots != 0 {
			if index, err = nativeCvnsSlot(r, slots); err != nil {
				return nil, err
			}
		}
		localIndex := uint16(0)
		switch tag {
		case 0x481:
			if localIndex, err = nativeCvnsSlot(r, CvnsLocalImages); err != nil {
				return nil, err
			}
		case 0x4c1:
			if localIndex, err = nativeCvnsSlot(r, CvnsLocalSprites); err != nil {
				return nil, err
			}
		}
		length := 0
		switch {
		case tag == 0xff || (tag >= 0x100 && tag <= 0x10b) || (tag >= 0x200 && tag <= 0x204) ||
			tag == 0x280 || tag == 0x281 || tag == 0x288 || tag == 0x300:
			n, err := r.u16()
			if err != nil {
				return nil, err
			}
			length = int(n)
		case tag == 0x282 || tag == 0x283 || (tag >= 0x2a0 && tag <= 0x2a2) || tag == 0x301 ||
			tag == 0x400 || tag == 0x480 || tag == 0x481 || tag == 0x4c0 || tag == 0x4c1 ||
			tag == 0x500 || tag == 0x540 || tag == 0x900:
			n, err := r.u32()
			if err != nil {
				return nil, err
			}
			length = int(n)
		case tag == 0x310:
			length = 4
		default:
			return nil, errors.New("unsupported original CVNS snapshot tag")
		}
		body, err := r.take(length)
		if err != nil {
			return nil, err
		}
		switch tag {
		case 0x400:
			msg, err := nativeCvnsMessage(body)
			if err != nil {
				return nil, err
			}
			if err := cvnsInsertUnique(messages, index, &msg); err != nil {
				return nil, err
			}
		case 0x480:
			buf, err := nativeCvnsImageBuffer(body)
			if err != nil {
				return nil, err
			}
			if err := cvnsInsertUnique(images, index, buf); err != nil {
				return nil, err
			}
		case 0x481:
			buf, err := nativeCvnsImageBuffer(body)
			if err != nil {
				return nil, err
			}
			var base *SavedCvnsLayer
			if len(buf.Layers) != 0 {
				base = buf.Layers[0]
			}
			if base == nil {
				return nil, errors.New("CVNS message image has no base layer")
			}
			layered := false
			for _, layer := range buf.Layers[1:] {
				if layer != nil {
					layered = true
				}
			}
			if layered || buf.Mask != nil {
				return nil, errors.New("layered CVNS message image is unsupported")
			}
			msg := messages[index]
			if msg == nil {
				return nil, errors.New("CVNS local object precedes its message")
			}
			if err := nativeCvnsPutSlot(&msg.LocalImages[int(localIndex)], base); err != nil {
				return nil, err
			}
		case 0x4c0:
			sp, err := nativeCvnsSprite(body, CvnsImages)
			if err != nil {
				return nil, err
			}
			if err := cvnsInsertUnique(sprites, index, sp); err != nil {
				return nil, err
			}
		case 0x4c1:
			sp, err := nativeCvnsSprite(body, CvnsLocalImages)
			if err != nil {
				return nil, err
			}
			msg := messages[index]
			if msg == nil {
				return nil, errors.New("CVNS local object precedes its message")
			}
			if err := nativeCvnsPutSlot(&msg.LocalSprites[int(localIndex)], &sp); err != nil {
				return nil, err
			}
		case 0x500:
			win, text, err := nativeCvnsWindow(body, logicalSize)
			if err != nil {
				return nil, err
			}
			if err := cvnsInsertUnique(windows, index, win); err != nil {
				return nil, err
			}
			if err := cvnsInsertUnique(texts, index, &text); err != nil {
				return nil, err
			}
		default:
			if _, exists := records[tag]; exists {
				return nil, errors.New("duplicate CVNS snapshot slot record")
			}
			records[tag] = body
		}
	}

	for _, msg := range messages {
		key := uint16(msg.WinSlot)
		text, ok := texts[key]
		if !ok {
			return nil, errors.New("CVNS message has no paired text window")
		}
		win, ok := windows[key]
		if !ok {
			// Rust 在此处 `windows[&key]` 会 panic；Go 用显式错误代替。
			return nil, errors.New("CVNS message has no paired window")
		}
		text.Visible = win.Visible && !msg.Paused
	}

	required := func(tag uint16) ([]byte, error) {
		body, ok := records[tag]
		if !ok {
			return nil, errors.New("missing original CVNS snapshot record")
		}
		return body, nil
	}
	number := func(tag uint16) (uint32, error) {
		body, err := required(tag)
		if err != nil {
			return 0, err
		}
		words, err := nativeCvnsWords(body, 1)
		if err != nil {
			return 0, err
		}
		return words[0], nil
	}
	title := func(tag uint16, limit int) ([]byte, error) {
		body, err := required(tag)
		if err != nil {
			return nil, err
		}
		tr := newCvnsReader(body)
		value, err := tr.string(limit)
		if err != nil {
			return nil, err
		}
		if err := tr.finish(); err != nil {
			return nil, err
		}
		return append([]byte(nil), value...), nil
	}

	stack, err := required(0x283)
	if err != nil {
		return nil, err
	}
	callbacks, err := required(0x10b)
	if err != nil {
		return nil, err
	}
	mainLen, err := number(0x103)
	if err != nil {
		return nil, err
	}
	if len(stack) != 65536 || len(callbacks) != cvnsCallbackRecord ||
		uint64(mainLen) != uint64(len(save.ScriptImage)) || !bytes.HasPrefix(save.ScriptImage, []byte("PSS0")) {
		return nil, errors.New("invalid original CVNS VM size")
	}
	var systemResults [11]uint32
	body288, err := required(0x288)
	if err != nil {
		return nil, err
	}
	seven, err := nativeCvnsWords(body288, 7)
	if err != nil {
		return nil, err
	}
	copy(systemResults[:7], seven)
	body2a0, err := required(0x2a0)
	if err != nil {
		return nil, err
	}
	body2a1, err := required(0x2a1)
	if err != nil {
		return nil, err
	}
	body2a2, err := required(0x2a2)
	if err != nil {
		return nil, err
	}
	variables, err := nativeCvnsLocalVariables(starts, body2a0, body2a1, body2a2)
	if err != nil {
		return nil, err
	}
	// 0x107 是操作码暂存区；0x10a 与 0x203 是原版引擎状态，Rust VM/渲染器不暴露。
	// 这里只校验长度/可读性，与 Rust 的 words::<16>() 和 number() 结果丢弃一致。
	body107, err := required(0x107)
	if err != nil {
		return nil, err
	}
	if _, err := nativeCvnsWords(body107, 16); err != nil {
		return nil, err
	}
	if _, err := number(0x10a); err != nil {
		return nil, err
	}
	if _, err := number(0x203); err != nil {
		return nil, err
	}

	saveTitle, err := title(0x100, 256)
	if err != nil {
		return nil, err
	}
	sceneTitle, err := title(0xff, 256)
	if err != nil {
		return nil, err
	}
	scriptName0, err := title(0x101, 32)
	if err != nil {
		return nil, err
	}
	scriptName1, err := title(0x102, 32)
	if err != nil {
		return nil, err
	}
	scriptSize1, err := number(0x104)
	if err != nil {
		return nil, err
	}
	activeSlot, err := number(0x105)
	if err != nil {
		return nil, err
	}
	pc, err := number(0x106)
	if err != nil {
		return nil, err
	}
	repeatCount, err := number(0x108)
	if err != nil {
		return nil, err
	}
	body109, err := required(0x109)
	if err != nil {
		return nil, err
	}
	timers, err := nativeCvnsWords(body109, 10)
	if err != nil {
		return nil, err
	}
	popup, err := number(0x204)
	if err != nil {
		return nil, err
	}
	stackPointer, err := number(0x280)
	if err != nil {
		return nil, err
	}
	frameDepth, err := number(0x281)
	if err != nil {
		return nil, err
	}
	body282, err := required(0x282)
	if err != nil {
		return nil, err
	}
	frames, err := nativeCvnsWords(body282, 64)
	if err != nil {
		return nil, err
	}
	// Rust 字面量里 script_data 在 frames 之后、clear_color 之前求值，顺序保持一致。
	scriptData, err := required(0x900)
	if err != nil {
		return nil, err
	}
	clearColor, err := number(0x200)
	if err != nil {
		return nil, err
	}
	backdropWord, err := number(0x202)
	if err != nil {
		return nil, err
	}
	fadeAlphaWord, err := number(0x201)
	if err != nil {
		return nil, err
	}
	bgm, err := title(0x300, 64)
	if err != nil {
		return nil, err
	}
	loopSample, err := number(0x310)
	if err != nil {
		return nil, err
	}
	se, err := required(0x301)
	if err != nil {
		return nil, err
	}
	audio, err := nativeCvnsAudio(bgm, loopSample, se)
	if err != nil {
		return nil, err
	}
	historyBody, err := required(0x540)
	if err != nil {
		return nil, err
	}
	history, err := nativeCvnsHistory(historyBody)
	if err != nil {
		return nil, err
	}

	layerFadeAlpha := uint16(min(fadeAlphaWord, 256))
	var timerArray [10]uint32
	copy(timerArray[:], timers)
	var frameArray [64]uint32
	copy(frameArray[:], frames)
	snap := &CvnsSnapshot{
		SaveTitle:          saveTitle,
		SceneTitle:         sceneTitle,
		ScriptNames:        [4][]byte{scriptName0, scriptName1, nil, nil},
		ScriptSizes:        [4]uint32{mainLen, scriptSize1, 0, 0},
		ActiveSlot:         activeSlot,
		Pc:                 pc,
		RepeatCount:        repeatCount,
		Timers:             timerArray,
		Popup:              popup,
		Callbacks:          append([]byte(nil), callbacks...),
		StackPointer:       stackPointer,
		FrameDepth:         frameDepth,
		Frames:             frameArray,
		Stack:              append([]byte(nil), stack...),
		SystemResults:      systemResults,
		ScriptData:         append([]byte(nil), scriptData...),
		Variables:          *variables,
		ClearColor:         clearColor,
		ClearDepth:         false,
		BackdropDisabled:   backdropWord == 0,
		LayerFadeAlpha:     &layerFadeAlpha,
		Fade:               nil,
		MaskTransition:     nil,
		Quake:              nil,
		CgSeen:             make(map[string]struct{}),
		Images:             images,
		Sprites:            sprites,
		TextShadow:         settings.TextShadow,
		ReadSkip:           settings.ReadSkip,
		AutoSkip:           settings.AutoSkip,
		AutoWaitElapsedMs:  0,
		ClickWaitElapsedMs: 0,
		Windows:            windows,
		Texts:              texts,
		Messages:           messages,
		Audio:              audio,
		History:            history,
	}
	return snap, nil
}

// nativeCvnsSlot 对应 native.rs L192-199。
func nativeCvnsSlot(r *cvnsReader, limit int) (uint16, error) {
	index, err := r.u16()
	if err != nil {
		return 0, err
	}
	if int(index) < limit {
		return index, nil
	}
	return 0, errors.New("original CVNS snapshot slot out of range")
}

// nativeCvnsPutSlot 对应 native.rs L201-207。
func nativeCvnsPutSlot[T any](target **T, value *T) error {
	if *target != nil {
		return errors.New("duplicate original CVNS snapshot slot")
	}
	*target = value
	return nil
}

// nativeCvnsWords 对应 native.rs L209-214：读 N 个字并确保恰好耗尽。
func nativeCvnsWords(data []byte, n int) ([]uint32, error) {
	r := newCvnsReader(data)
	out, err := r.words(n)
	if err != nil {
		return nil, err
	}
	if err := r.finish(); err != nil {
		return nil, err
	}
	return out, nil
}

// cvnsU32At / cvnsI16At 对应 native.rs L216-222（固定结构偏移读取）。
func cvnsU32At(bytes []byte, offset int) uint32 {
	return binary.LittleEndian.Uint32(bytes[offset:])
}

func cvnsI16At(bytes []byte, offset int) int16 {
	return int16(binary.LittleEndian.Uint16(bytes[offset:]))
}

// nativeCvnsLocalVariables 对应 native.rs L224-252。
func nativeCvnsLocalVariables(starts CvnsStarts, integers, bits, stringData []byte) (*CvnsLocalVariables, error) {
	checked, err := starts.Checked()
	if err != nil {
		return nil, err
	}
	starts = checked
	if len(integers) != int(starts.Integer)*4 || len(bits) != int(starts.Bit>>3) {
		return nil, errors.New("original CVNS local variable counts differ from the game")
	}
	r := newCvnsReader(stringData)
	strings := make([][]byte, 0, starts.String)
	for i := uint32(0); i < starts.String; i++ {
		s, err := r.string(1024)
		if err != nil {
			return nil, err
		}
		strings = append(strings, append([]byte(nil), s...))
	}
	if err := r.finish(); err != nil {
		return nil, err
	}
	ints := make([]int32, 0, len(integers)/4)
	for i := 0; i+4 <= len(integers); i += 4 {
		ints = append(ints, int32(cvnsU32At(integers, i)))
	}
	return &CvnsLocalVariables{
		Starts:   starts,
		Integers: ints,
		Bits:     append([]byte(nil), bits...),
		Strings:  strings,
	}, nil
}

// nativeCvnsImageBuffer 对应 native.rs L254-320：原版 0xfffd 图像缓冲。
// 每层：[u16 槽位][64 字节名][32 字节 part][12 个 u32 字段]；尾接 64 字节遮罩名。
func nativeCvnsImageBuffer(body []byte) (SavedCvnsImageBuffer, error) {
	buf := SavedCvnsImageBuffer{Layers: make([]*SavedCvnsLayer, CvnsLayers)}
	r := newCvnsReader(body)
	version, err := r.u16()
	if err != nil {
		return buf, err
	}
	if version != 0xfffd {
		return buf, errors.New("unsupported original CVNS image buffer version")
	}
	count, err := r.u16()
	if err != nil {
		return buf, err
	}
	if int(count) > CvnsLayers {
		return buf, errors.New("invalid original CVNS image layer count")
	}
	for i := 0; i < int(count); i++ {
		index, err := nativeCvnsSlot(r, CvnsLayers)
		if err != nil {
			return buf, err
		}
		nameField, err := r.take(64)
		if err != nil {
			return buf, err
		}
		name, err := nativeCvnsFixedString(nameField)
		if err != nil {
			return buf, err
		}
		partField, err := r.take(32)
		if err != nil {
			return buf, err
		}
		part, err := nativeCvnsFixedString(partField)
		if err != nil {
			return buf, err
		}
		words, err := r.words(12)
		if err != nil {
			return buf, err
		}
		var source SavedLayerPixels
		if len(name) == 0 {
			source = SavedLayerPixels{Kind: CvnsPixelsBlankFill, Width: words[0], Height: words[1]}
		} else {
			source = SavedLayerPixels{
				Kind: CvnsPixelsAsset,
				Name: append([]byte(nil), name...),
				Part: append([]byte(nil), part...),
			}
			if len(part) == 0 && words[3] != 0 {
				frame := words[3]
				source.Frame = &frame
			}
		}
		layer := &SavedCvnsLayer{
			Source:     source,
			UseAlpha:   words[2] != 0,
			Dx:         int32(words[4]),
			Dy:         int32(words[5]),
			Monochrome: words[6],
			FilterMode: words[7],
			FilterArg:  int32(words[8]),
			HslFrom:    int32(words[9]),
			HslTo:      int32(words[10]),
			RgbMul:     int32(words[11]),
		}
		if err := nativeCvnsPutSlot(&buf.Layers[index], layer); err != nil {
			return buf, err
		}
	}
	maskField, err := r.take(64)
	if err != nil {
		return buf, err
	}
	mask, err := nativeCvnsFixedString(maskField)
	if err != nil {
		return buf, err
	}
	if err := r.finish(); err != nil {
		return buf, err
	}
	buf.HasComposite = count >= 2
	if len(mask) != 0 {
		buf.Mask = &SavedMaskSource{Kind: CvnsMaskAsset, Name: append([]byte(nil), mask...)}
	}
	return buf, nil
}

// nativeCvnsFixedString 对应 native.rs L322-324：定长字段内必须以 NUL 结尾。
func nativeCvnsFixedString(bytes []byte) ([]byte, error) {
	return newCvnsReader(bytes).string(len(bytes))
}

// nativeCvnsHistory 对应 native.rs L326-347：原版历史记录转换成引擎的统一布局。
func nativeCvnsHistory(body []byte) ([]byte, error) {
	r := newCvnsReader(body)
	header, err := r.words(3)
	if err != nil {
		return nil, err
	}
	version, capacity, count := header[0], header[1], header[2]
	if version != 0xffff_0001 || capacity != cvnsHistoryCapacity || count > capacity {
		return nil, errors.New("unsupported original CVNS history layout")
	}
	out := make([]byte, 0, 12)
	for _, value := range []uint32{0xffff_0000, capacity, count} {
		out = binary.LittleEndian.AppendUint32(out, value)
	}
	for i := uint32(0); i < count; i++ {
		for _, limit := range []int{32, 32, cvnsMaxHistoryText + 1} {
			s, err := r.string(limit)
			if err != nil {
				return nil, err
			}
			out = append(out, s...)
			out = append(out, 0)
		}
		out = append(out, 0) // 第四个字符串只在 CMVS 出现
		tail, err := r.take(16)
		if err != nil {
			return nil, err
		}
		out = append(out, tail...)
		out = append(out, 0, 0, 0, 0, 0, 0, 0, 0) // CVNS 只有四个历史字
	}
	if err := r.finish(); err != nil {
		return nil, err
	}
	return out, nil
}

// nativeCvnsAudio 对应 native.rs L349-378：
// [u32 len bgm][u32 len 空][u32 循环采样点]，随后 48 个 SE 通道 + 4 个 AUX 通道。
// SE 名字来自 0x1110 字节银行，每通道 64 字节；音量/声像等字段按 4 字节步长交织。
func nativeCvnsAudio(bgm []byte, loopSample uint32, se []byte) ([]byte, error) {
	if len(se) != 0x1110 {
		return nil, errors.New("invalid original CVNS audio bank size")
	}
	out := cvnsPutBytes(nil, bgm)
	out = cvnsPutBytes(out, nil)
	out = binary.LittleEndian.AppendUint32(out, loopSample)
	for index := 0; index < cvnsSeChannels; index++ {
		name, err := nativeCvnsFixedString(se[index*64 : (index+1)*64])
		if err != nil {
			return nil, err
		}
		word := func(offset int) uint32 { return cvnsU32At(se, offset+4*index) }
		if len(name) == 0 {
			out = append(out, 0)
		} else {
			out = append(out, 1)
			out = cvnsPutBytes(out, name)
			looped := word(3328) != 0
			volume := word(3536)
			out = append(out, cvnsBoolByte(looped))
			if volume == 0 {
				volume = 100
			} else if volume > 100 {
				volume = 100
			}
			out = binary.LittleEndian.AppendUint32(out, volume)
			out = append(out, cvnsBoolByte(looped && word(4160) != 0))
		}
		volume := word(3744)
		if volume > 100 {
			volume = 100
		}
		out = binary.LittleEndian.AppendUint32(out, volume)
		out = binary.LittleEndian.AppendUint32(out, word(3952))
	}
	out = append(out, make([]byte, cvnsAuxSeChannels)...)
	return out, nil
}

// nativeCvnsWindow 对应 native.rs L380-452：原版窗口 + 已保存字形。
func nativeCvnsWindow(body []byte, logicalSize [2]int32) (CvnsWindow, CvnsTextObject, error) {
	var win CvnsWindow
	var text CvnsTextObject
	r := newCvnsReader(body)
	magic, err := r.u16()
	if err != nil {
		return win, text, err
	}
	version, err := r.u16()
	if err != nil {
		return win, text, err
	}
	if magic != 0xffff || version != 1 {
		return win, text, errors.New("unsupported original CVNS text window version")
	}
	glyphSize, err := r.u16()
	if err != nil {
		return win, text, err
	}
	win.GlyphSize = int32(glyphSize)
	if _, err := r.u16(); err != nil { // font quality
		return win, text, err
	}
	face, err := r.string(64)
	if err != nil {
		return win, text, err
	}
	win.Face = append([]byte(nil), face...)
	raw, err := r.take(160)
	if err != nil {
		return win, text, err
	}
	glyphCount, err := r.u16()
	if err != nil {
		return win, text, err
	}
	if glyphCount > 4096 || win.GlyphSize < 1 || win.GlyphSize > 128 {
		return win, text, errors.New("invalid original CVNS glyph atlas fields")
	}
	savedGlyphs, err := r.take(int(glyphCount) * 124)
	if err != nil {
		return win, text, err
	}
	ruby, err := r.take(148)
	if err != nil {
		return win, text, err
	}
	if err := r.finish(); err != nil {
		return win, text, err
	}
	// raw 偏移表（native.rs L396-416）：size 0/4，position 8/12，area 16..28，
	// glyph_size 32，spacing 36/40，colors 112/116，gradient_dir 120，char_delay 140，
	// reveal 128/136，kinsoku 108，visible/z 148。
	field := func(offset int) int32 { return int32(cvnsU32At(raw, offset)) }
	win.Position = [2]int32{field(8), field(12)}
	win.Size = [2]int32{field(0), field(4)}
	win.Area = [4]int32{field(16), field(20), field(24), field(28)}
	// 原版重置笔位后重绘已保存字形，故 cursor 取文本区原点。
	win.Cursor = [2]int32{field(16), field(20)}
	win.GlyphSize = field(32)
	win.Spacing = [2]int32{field(36), field(40)}
	win.Colors = [2]uint32{uint32(field(112)), uint32(field(116))}
	win.GradientDir = uint32(field(120))
	win.CharDelayMs = field(140)
	win.Reveal = [2]int32{field(128), field(136)}
	win.Kinsoku = field(108) != 0
	win.Visible = field(148) != 0
	win.Z = field(148)
	win.Ruby = cvnsU32At(ruby, 0) != 0
	win.RubySize = int32(cvnsU32At(ruby, 12))
	win.RubySpacing = int32(cvnsU32At(ruby, 16))
	win.RubyAlways = cvnsU32At(ruby, 8) != 0
	if win.GlyphSize < 1 || win.GlyphSize > 128 {
		return win, text, errors.New("invalid original CVNS glyph size")
	}
	text = cvnsWindowNewText(&win, nil, logicalSize)
	for g := 0; g < int(glyphCount); g++ {
		glyph := savedGlyphs[g*124 : (g+1)*124]
		// 0x442c20 从原生精灵之后的 44 字节描述符重绘。
		descriptor := glyph[80:]
		words, err := nativeCvnsWords(descriptor, 11)
		if err != nil {
			return win, text, err
		}
		// [code, gradient, x, y, size, top, bottom, _, shadow, _, alpha]
		size := words[4]
		if size < 1 || size > 128 {
			return win, text, errors.New("invalid original CVNS saved glyph size")
		}
		text.Glyphs = append(text.Glyphs, CvnsRecordedGlyph{
			SnapshotIndices: nil,
			Face:            append([]byte(nil), text.Face...),
			Bold:            false,
			RevisionAlpha:   false,
			Code:            uint16(words[0] >> 16),
			Position:        [2]int32{int32(words[2]), int32(words[3])},
			Size:            size,
			Colors:          [2]uint32{words[5], words[6]},
			Gradient:        words[1] & 3,
			Outline:         [2]uint32{cvnsBoolWord(words[8] != 0), 0},
			DelayMs:         0,
			ElapsedMs:       0,
			DurationMs:      0,
			Active:          false,
			Shown:           true,
			Opacity:         min(words[10], 255),
			RevealMode:      0,
			RevealWidth:     size + 4,
		})
	}
	return win, text, nil
}

// nativeCvnsMessage 对应 native.rs L454-498：0xfff0 消息控制器。
func nativeCvnsMessage(body []byte) (SavedCvnsMessage, error) {
	msg := SavedCvnsMessage{
		LocalImages:  make([]*SavedCvnsLayer, CvnsLocalImages),
		LocalSprites: make([]*CvnsSprite, CvnsLocalSprites),
	}
	r := newCvnsReader(body)
	winSlot, err := nativeCvnsSlot(r, CvnsWindows)
	if err != nil {
		return msg, err
	}
	msg.WinSlot = int(winSlot)
	magic, err := r.u16()
	if err != nil {
		return msg, err
	}
	if magic != 0xfff0 {
		return msg, errors.New("unsupported original CVNS message version")
	}
	words, err := r.words(8)
	if err != nil {
		return msg, err
	}
	// [window, visible, paused, _, x, y, w, h]
	window, visible, paused := words[0], words[1], words[2]
	x, y, w, h := words[4], words[5], words[6], words[7]
	if window != uint32(winSlot) {
		return msg, errors.New("original CVNS message window slots disagree")
	}
	if msg.WaitCursorMode, err = r.u16(); err != nil {
		return msg, err
	}
	for i := range msg.WaitCursorOffset {
		raw, err := r.u16()
		if err != nil {
			return msg, err
		}
		msg.WaitCursorOffset[i] = int16(raw)
	}
	if _, err := r.take(2); err != nil {
		return msg, err
	}
	for i := range msg.Buttons {
		raw, err := r.take(128)
		if err != nil {
			return msg, err
		}
		button, err := nativeCvnsInlineButton(raw)
		if err != nil {
			return msg, err
		}
		msg.Buttons[i] = button
	}
	if _, err := r.take(4); err != nil {
		return msg, err
	}
	attached, err := r.u16()
	if err != nil {
		return msg, err
	}
	if int(attached) != CvnsLocalSprites {
		return msg, errors.New("invalid original CVNS attached sprite count")
	}
	for i := 0; i < CvnsLocalSprites; i++ {
		flag, err := r.u32()
		if err != nil {
			return msg, err
		}
		msg.AttachedFlags[i] = flag != 0
		for j := range msg.AttachedOffsets[i] {
			raw, err := r.u16()
			if err != nil {
				return msg, err
			}
			msg.AttachedOffsets[i][j] = int16(raw)
		}
	}
	if err := r.finish(); err != nil {
		return msg, err
	}
	msg.X, msg.Y, msg.W, msg.H = int32(x), int32(y), int32(w), int32(h)
	msg.Visible = visible != 0
	msg.Paused = paused != 0
	return msg, nil
}

// nativeCvnsInlineButton 对应 native.rs L500-529：128 字节按钮记录。
// 偏移：+0/+2 当前/旧状态，+4 enabled，+8.. 六个 18 字节状态，+116 精灵槽，+118..124 命中矩形。
func nativeCvnsInlineButton(body []byte) (CvnsInlineButton, error) {
	var btn CvnsInlineButton
	short := func(offset int) int16 { return cvnsI16At(body, offset) }
	spriteSlot := uint16(short(116))
	if int(spriteSlot) >= CvnsLocalSprites {
		return btn, errors.New("invalid original CVNS button sprite slot")
	}
	btn.Enabled = cvnsU32At(body, 4) != 0
	btn.SpriteSlot = spriteSlot
	btn.CurState = uint16(short(0))
	btn.PrevState = uint16(short(2))
	btn.Hit = [4]int32{int32(short(118)), int32(short(120)), int32(short(122)), int32(short(124))}
	for i := 0; i < CvnsButtonStates; i++ {
		at := 8 + i*18
		btn.States[i] = CvnsButtonState{
			ImageSlot: short(at),
			Sx:        short(at + 2),
			Sy:        short(at + 4),
			Sw:        short(at + 6),
			Sh:        short(at + 8),
			Dx:        short(at + 10),
			Dy:        short(at + 12),
		}
	}
	return btn, nil
}

// nativeCvnsSprite 对应 native.rs L531-615：0xffff 精灵块（1336 字节标量区 + 幕布标志 + 80 字节 tween）。
// raw 偏移表（native.rs L547-613）：
//
//	+12 flags        +20 blend       +22 color_strength  +24 color      +28 alpha
//	+42 image_slot   +44..50 src_rect[4]                 +56 mask_mode
//	+80 visible      +88..124 x,y,w,h,origin,scale,rotation,z
//	+160 anim 标志   +164 track     +166 frame           +168 remaining
//	+172..184 playlists[6]
//	+184..1336 动画帧表（64 × 18 字节）
func nativeCvnsSprite(body []byte, imageSlots int) (CvnsSprite, error) {
	sp := DefaultCvnsSprite()
	r := newCvnsReader(body)
	magic, err := r.u16()
	if err != nil {
		return sp, err
	}
	if magic != 0xffff {
		return sp, errors.New("unsupported original CVNS sprite version")
	}
	// 写入器复制精灵的标量字段与动画表；这块内存里的裸指针在恢复进程中没有意义。
	raw, err := r.take(1336)
	if err != nil {
		return sp, err
	}
	curtainFlag, err := r.u16()
	if err != nil {
		return sp, err
	}
	if curtainFlag != 0 {
		return sp, errors.New("original CVNS sprite curtain is unsupported")
	}
	tween, err := r.take(80)
	if err != nil {
		return sp, err
	}
	if err := r.finish(); err != nil {
		return sp, err
	}
	if cvnsU32At(tween, 0) != 0 {
		return sp, errors.New("original CVNS sprite tween is unsupported")
	}
	field := func(offset int) int32 { return int32(cvnsU32At(raw, offset)) }
	short := func(offset int) int16 { return cvnsI16At(raw, offset) }
	imageSlot := short(42)
	if imageSlot < -1 || int(imageSlot) >= imageSlots {
		return sp, errors.New("invalid original CVNS sprite image slot")
	}
	alpha := uint16(short(28))
	if alpha > 256 {
		return sp, errors.New("invalid original CVNS sprite alpha")
	}
	frames := make([]CvnsAnimFrame, 0, CvnsAnimFrames)
	for at := 184; at+18 <= 1336; at += 18 {
		frames = append(frames, CvnsAnimFrame{
			ImageSlot:  cvnsI16At(raw, at),
			Sx:         cvnsI16At(raw, at+2),
			Sy:         cvnsI16At(raw, at+4),
			Sw:         cvnsI16At(raw, at+6),
			Sh:         cvnsI16At(raw, at+8),
			Ox:         cvnsI16At(raw, at+10),
			Oy:         cvnsI16At(raw, at+12),
			DurationMs: cvnsI16At(raw, at+14),
			NextFrame:  cvnsI16At(raw, at+16),
		})
	}
	var anim *CvnsSpriteAnim
	if field(160) != 0 {
		track := short(164)
		currentFrame := short(166)
		if track < 0 || track >= int16(CvnsPlaylists) || currentFrame < 0 || currentFrame >= int16(CvnsAnimFrames) {
			return sp, errors.New("invalid original CVNS sprite animation")
		}
		remaining := field(168)
		if remaining < 0 {
			remaining = 0
		}
		anim = &CvnsSpriteAnim{Track: track, CurrentFrame: currentFrame, RemainingMs: uint32(remaining)}
	}
	sp.Visible = field(80) != 0
	sp.ImageSlot = imageSlot
	sp.SrcRect = [4]int32{int32(short(44)), int32(short(46)), int32(short(48)), int32(short(50))}
	sp.X = field(88)
	sp.Y = field(92)
	sp.W = field(96)
	sp.H = field(100)
	sp.OriginX = field(104)
	sp.OriginY = field(108)
	sp.ScaleX = field(112)
	sp.ScaleY = field(116)
	sp.Rotation = field(120)
	sp.Z = field(124)
	sp.BlendMode = short(20)
	sp.ColorStrength = short(22)
	sp.Color = uint32(field(24))
	sp.Alpha = alpha
	sp.Flags = uint32(field(12))
	sp.MaskMode = short(56)
	sp.Anim = anim
	for i := 0; i < CvnsPlaylists; i++ {
		sp.Playlists[i] = short(172 + i*2)
	}
	sp.Frames = frames
	return sp, nil
}
