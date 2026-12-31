package format

import (
	"encoding/binary"
	"errors"
)

// 本文件对应 Rust cmvs-core 的 format/ps3.rs：PS2A/PSS0 脚本容器。
//
// 解码（DecodeScript）保留原有四段视图字段，并额外保留完整 Payload；
// 写方向补齐 memory image 读写、段替换与确定性（可选 LZSS 压缩）编码。
// 文本段仍是原始编码字节，不做解码。VM 执行使用自己的可变 data 副本。

const ps3HeaderSize = 48 // ps3.rs:15 HEADER_SIZE

// Header 是 PS2A/PSS0 容器头（仅解析，不做解压/校验，见 ParseHeader）。
// Container 为原文魔数 "PS2A" 或 "PSS0"。
type Header struct {
	Container      string
	VersionRaw     uint32
	Key            uint32
	LabelCount     uint32
	CodeSize       uint32
	UnknownSize    uint32
	TextSize       uint32
	EntryPC        uint32
	CompressedSize uint32
	DecodedSize    uint32
	Reserved       uint32
}

// ScriptFormat 对应 Rust ScriptFormat：与段尺寸/压缩无关的容器字段。
type ScriptFormat struct {
	Container  string
	VersionRaw uint32
	Key        uint32
	Reserved   uint32
}

func (h Header) segmentSize() uint64 {
	return uint64(h.LabelCount)*4 + uint64(h.CodeSize) + uint64(h.UnknownSize) + uint64(h.TextSize)
}

// Format 对应 Rust Header 上的 ScriptFormat 提取（Script::format）。
func (h Header) Format() ScriptFormat {
	return ScriptFormat{Container: h.Container, VersionRaw: h.VersionRaw, Key: h.Key, Reserved: h.Reserved}
}

func ps3U32At(raw []byte, at int) uint32 {
	return binary.LittleEndian.Uint32(raw[at : at+4])
}

// ParseHeader 解析固定 48 字节脚本头；不校验各段尺寸。
func ParseHeader(raw []byte) (Header, error) {
	var container string
	if len(raw) >= 4 {
		switch string(raw[:4]) {
		case "PS2A":
			container = "PS2A"
		case "PSS0":
			container = "PSS0"
		}
	}
	if container == "" {
		return Header{}, errors.New("expected PS2A or PSS0 header")
	}
	if len(raw) < ps3HeaderSize {
		return Header{}, errors.New("truncated script header")
	}
	if ps3U32At(raw, 4) != ps3HeaderSize {
		return Header{}, errors.New("unsupported script header length")
	}
	return Header{
		Container:      container,
		VersionRaw:     ps3U32At(raw, 8),
		Key:            ps3U32At(raw, 12),
		LabelCount:     ps3U32At(raw, 16),
		CodeSize:       ps3U32At(raw, 20),
		UnknownSize:    ps3U32At(raw, 24),
		TextSize:       ps3U32At(raw, 28),
		EntryPC:        ps3U32At(raw, 32),
		CompressedSize: ps3U32At(raw, 36),
		DecodedSize:    ps3U32At(raw, 40),
		Reserved:       ps3U32At(raw, 44),
	}, nil
}

// Script 是已解码脚本的四段视图；Labels 是 code 段内的字节偏移。
// Payload 是完整解码载荷（label 表 + code + data + text），四段均为其子切片；
// Trailing 是声明载荷之后的文件尾随字节数。
type Script struct {
	Header   Header
	Labels   []uint32
	Code     []byte
	Data     []byte
	Text     []byte
	Trailing int
	Payload  []byte
}

// newScriptView 按头部段长切分 payload 并读出 label 表。调用方必须保证
// len(payload) == header.segmentSize()（Rust 的索引同样依赖这一前提）。
func newScriptView(header Header, payload []byte, trailing int) *Script {
	codeStart := int(header.LabelCount) * 4
	codeEnd := codeStart + int(header.CodeSize)
	dataEnd := codeEnd + int(header.UnknownSize)
	labels := make([]uint32, int(header.LabelCount))
	for i := range labels {
		labels[i] = binary.LittleEndian.Uint32(payload[i*4 : i*4+4])
	}
	return &Script{
		Header:   header,
		Labels:   labels,
		Code:     payload[codeStart:codeEnd],
		Data:     payload[codeEnd:dataEnd],
		Text:     payload[dataEnd:],
		Trailing: trailing,
		Payload:  payload,
	}
}

// DecodeScript 照抄 Rust Script::decode：PS2A 先逆字节变换再（按头）LZSS，
// PSS0 不变换、直接 LZSS；最后严格校验段长总和、EntryPC 与每个 Label。
func DecodeScript(raw []byte) (*Script, error) {
	header, err := ParseHeader(raw)
	if err != nil {
		return nil, err
	}
	total := header.segmentSize()
	if total > maxPayload || uint64(header.DecodedSize) > maxPayload {
		return nil, errors.New("script exceeds research allocation limit")
	}
	if header.CodeSize < 2 || header.EntryPC >= header.CodeSize {
		return nil, errors.New("script entry outside code segment")
	}
	// CompressedSize==0 表示未压缩：此时长度取文件剩余全部，故文件尾随字节会被算进
	// payload 并在后面因段长不符而报错——与 Rust 一致，不要在这里提前裁掉。
	var length uint64
	if header.CompressedSize == 0 {
		length = uint64(len(raw) - ps3HeaderSize)
	} else {
		length = uint64(header.CompressedSize)
	}
	if length > maxPayload {
		return nil, errors.New("encoded payload exceeds research allocation limit")
	}
	if uint64(ps3HeaderSize)+length > uint64(len(raw)) {
		return nil, errors.New("truncated script payload")
	}
	input := raw[ps3HeaderSize : ps3HeaderSize+int(length)]

	transformed := make([]byte, len(input))
	if header.Container == "PS2A" {
		// 坑：CompressedSize==0 的 PS2A 也仍要逆变换（明文写入时同样变换），
		// 不是“0 就跳过变换”。顺序是 (v-124)^xor 后整体右旋 shift 位。
		xorKey := byte((header.Key >> 3) + (header.Key >> 24))
		shift := (header.Key>>20)%5 + 1
		for i, v := range input {
			t := (v - 124) ^ xorKey
			transformed[i] = (t >> shift) | (t << (8 - shift))
		}
	} else {
		copy(transformed, input)
	}
	var payload []byte
	if header.CompressedSize == 0 {
		payload = transformed
	} else {
		payload, err = LZSSDecode(transformed, int(header.DecodedSize))
		if err != nil {
			return nil, err
		}
	}
	if uint64(len(payload)) != total {
		return nil, errors.New("script segment lengths disagree")
	}
	script := newScriptView(header, payload, len(raw)-ps3HeaderSize-int(length))
	for _, label := range script.Labels {
		if label >= header.CodeSize {
			return nil, errors.New("label outside code segment")
		}
	}
	return script, nil
}

// TextAt 返回 Text 段中 offset 处的 NUL 结尾字符串（不含 NUL），
// 越界（offset>=len）返回 nil；找不到 NUL 时读到段尾（不独立报错）。
func (s *Script) TextAt(offset uint32) []byte {
	if s == nil || uint64(offset) >= uint64(len(s.Text)) {
		return nil
	}
	start := int(offset)
	end := start
	for end < len(s.Text) && s.Text[end] != 0 {
		end++
	}
	return s.Text[start:end]
}

// DataAt 同 TextAt，只是 offset 相对 Data 段（对应 Rust StringRef::ScriptData）。
func (s *Script) DataAt(offset uint32) []byte {
	if s == nil || uint64(offset) >= uint64(len(s.Data)) {
		return nil
	}
	start := int(offset)
	end := start
	for end < len(s.Data) && s.Data[end] != 0 {
		end++
	}
	return s.Data[start:end]
}

// TextEntry 对应 Rust TextEntry：非空文本条目（不含 NUL）。
type TextEntry struct {
	Offset int
	Bytes  []byte
}

// Strings 对应 Rust Script::strings：按 NUL 切分 Text 段，跳过空串；
// 最后一条没有 NUL 终止符时报错。
func (s *Script) Strings() ([]TextEntry, error) {
	entries := make([]TextEntry, 0)
	offset := 0
	text := s.Text
	for start := 0; start < len(text); {
		end := start
		for end < len(text) && text[end] != 0 {
			end++
		}
		if end >= len(text) {
			return nil, errors.New("unterminated text string")
		}
		length := end - start + 1
		if length > 1 {
			entries = append(entries, TextEntry{Offset: offset, Bytes: text[start:end]})
		}
		offset += length
		start = end + 1
	}
	return entries, nil
}

// NewScriptFromSegments 对应 Rust Script::from_segments：用新布局构建脚本，
// labels/entry 都是 code 段内的字节偏移。
func NewScriptFromSegments(format ScriptFormat, entryPC uint32, labels []uint32, code, data, text []byte) (*Script, error) {
	total := uint64(4*len(labels)) + uint64(len(code)) + uint64(len(data)) + uint64(len(text))
	if total > maxPayload {
		return nil, errors.New("script exceeds research allocation limit")
	}
	bad := len(code) < 2 || uint64(entryPC) >= uint64(len(code))
	if !bad {
		for _, pc := range labels {
			if uint64(pc) >= uint64(len(code)) {
				bad = true
				break
			}
		}
	}
	if bad {
		return nil, errors.New("entry or label outside code segment")
	}
	header := Header{
		Container:      format.Container,
		VersionRaw:     format.VersionRaw,
		Key:            format.Key,
		Reserved:       format.Reserved,
		EntryPC:        entryPC,
		LabelCount:     uint32(len(labels)),
		CodeSize:       uint32(len(code)),
		UnknownSize:    uint32(len(data)),
		TextSize:       uint32(len(text)),
		CompressedSize: 0,
		DecodedSize:    uint32(total),
	}
	payload := make([]byte, 0, int(total))
	for _, target := range labels {
		payload = append(payload, pbU32LE(target)...)
	}
	payload = append(payload, code...)
	payload = append(payload, data...)
	payload = append(payload, text...)
	return newScriptView(header, payload, 0), nil
}

// ScriptFromMemoryImage 对应 Rust Script::from_memory_image：读已解码的存档
// 内存镜像（保留原头 key/压缩字段，但不再解密/解压）。
func ScriptFromMemoryImage(raw []byte) (*Script, error) {
	header, err := ParseHeader(raw)
	if err != nil {
		return nil, err
	}
	total := header.segmentSize()
	if total > maxPayload || total != uint64(header.DecodedSize) {
		return nil, errors.New("script memory segment sizes disagree")
	}
	if uint64(len(raw)) != uint64(ps3HeaderSize)+total {
		return nil, errors.New("script memory image length differs from header")
	}
	if header.CodeSize < 2 || header.EntryPC >= header.CodeSize {
		return nil, errors.New("script entry outside code segment")
	}
	payload := append([]byte(nil), raw[ps3HeaderSize:]...)
	script := newScriptView(header, payload, 0)
	for _, label := range script.Labels {
		if label >= header.CodeSize {
			return nil, errors.New("label outside code segment")
		}
	}
	return script, nil
}

// MemoryImageLen 对应 Rust Script::memory_image_len：不分配 payload 即得镜像长度。
func (s *Script) MemoryImageLen(data []byte) (int, error) {
	if uint64(len(data)) != uint64(s.Header.UnknownSize) {
		return 0, errors.New("script data length differs from its segment")
	}
	if total := s.Header.segmentSize(); total > maxPayload || total != uint64(len(s.Payload)) {
		return 0, errors.New("script memory segment sizes disagree")
	}
	return ps3HeaderSize + len(s.Payload), nil
}

// MemoryImage 对应 Rust Script::memory_image：用 data 作为当前可变 data 段
// 序列化存档镜像（from_memory_image 的逆操作），保留原始头字段。
func (s *Script) MemoryImage(data []byte) ([]byte, error) {
	total, err := s.MemoryImageLen(data)
	if err != nil {
		return nil, err
	}
	h := s.Header
	out := make([]byte, 0, total)
	out = append(out, h.Container...)
	for _, word := range [11]uint32{
		ps3HeaderSize, h.VersionRaw, h.Key, h.LabelCount, h.CodeSize, h.UnknownSize,
		h.TextSize, h.EntryPC, h.CompressedSize, h.DecodedSize, h.Reserved,
	} {
		out = append(out, pbU32LE(word)...)
	}
	start := int(h.LabelCount)*4 + int(h.CodeSize)
	out = append(out, s.Payload[:start]...)
	out = append(out, data...)
	out = append(out, s.Payload[start+len(data):]...)
	return out, nil
}

// InitialDataMut 对应 Rust Script::initial_data_mut：返回可变 data 段。
// Go 侧 Data 字段本身就是 payload 的可变子切片，这里只是语义化入口。
func (s *Script) InitialDataMut() []byte { return s.Data }

// ApplySnapshotData 对应 Rust Script::apply_snapshot_data：快照的 data 段写回
// payload（长度必须等于头部 unknown_size）。
func (s *Script) ApplySnapshotData(data []byte) error {
	if _, err := s.MemoryImageLen(data); err != nil {
		return err
	}
	start := int(s.Header.LabelCount)*4 + int(s.Header.CodeSize)
	copy(s.Payload[start:start+len(data)], data)
	return nil
}

// WithSegments 对应 Rust Script::with_segments：替换 code/text，保留 label、
// 初始 data、容器种类与 key；code 必须保持原长度。
func (s *Script) WithSegments(code, text []byte) (*Script, error) {
	if len(code) != int(s.Header.CodeSize) {
		return nil, errors.New("script code segment length changed")
	}
	labelBytes := int(s.Header.LabelCount) * 4
	total := uint64(labelBytes) + uint64(len(code)) + uint64(len(s.Data)) + uint64(len(text))
	if total > maxPayload {
		return nil, errors.New("script exceeds research allocation limit")
	}
	payload := make([]byte, 0, int(total))
	payload = append(payload, s.Payload[:labelBytes]...)
	payload = append(payload, code...)
	payload = append(payload, s.Data...)
	payload = append(payload, text...)
	header := s.Header
	header.TextSize = uint32(len(text))
	header.CompressedSize = 0
	header.DecodedSize = uint32(total)
	return newScriptView(header, payload, 0), nil
}

// Encode 对应 Rust Script::encode：确定性未压缩容器，PS2A 仍施加字节变换。
func (s *Script) Encode() ([]byte, error) {
	return s.encodePayload(s.Payload, 0)
}

// EncodeCompressed 对应 Rust Script::encode_compressed：先用脚本 LZSS 压缩，
// 再施加容器变换（LZSS 编码器在 pb_write.go）。
func (s *Script) EncodeCompressed() ([]byte, error) {
	packed := pbLZSSEncode(s.Payload)
	if len(packed) > maxPayload {
		return nil, errors.New("compressed script exceeds payload limit")
	}
	return s.encodePayload(packed, uint32(len(packed)))
}

// encodePayload 对应 Rust Script::encode_payload：stored 是盘上（压缩后）字节，
// compressedSize 写回头部；payload 段长必须自洽。
func (s *Script) encodePayload(stored []byte, compressedSize uint32) ([]byte, error) {
	if len(s.Payload) > maxPayload || uint64(len(s.Payload)) != s.Header.segmentSize() {
		return nil, errors.New("script segment lengths disagree")
	}
	h := s.Header
	out := make([]byte, 0, ps3HeaderSize+len(stored))
	out = append(out, h.Container...)
	for _, word := range [11]uint32{
		ps3HeaderSize, h.VersionRaw, h.Key, h.LabelCount, h.CodeSize, h.UnknownSize,
		h.TextSize, h.EntryPC, compressedSize, uint32(len(s.Payload)), h.Reserved,
	} {
		out = append(out, pbU32LE(word)...)
	}
	if h.Container == "PS2A" {
		xor := byte((h.Key >> 3) + (h.Key >> 24))
		shift := (h.Key>>20)%5 + 1
		for _, b := range stored {
			rotated := (b << shift) | (b >> (8 - shift))
			out = append(out, (rotated^xor)+124)
		}
	} else {
		out = append(out, stored...)
	}
	return out, nil
}

// EncodeMemoryImage 对应 Rust encode_memory_image：
// 等价于 Script::from_memory_image(raw)?.encode()。
func EncodeMemoryImage(raw []byte) ([]byte, error) {
	script, err := ScriptFromMemoryImage(raw)
	if err != nil {
		return nil, err
	}
	return script.Encode()
}
