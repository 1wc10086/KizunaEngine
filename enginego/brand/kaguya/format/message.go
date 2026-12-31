package format

import (
	"fmt"

	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/transform"
)

// message.dat 是人名/选项/正文/语音/命令的字符串池：
//
//	[SCR-MESSAGE]ver4.0
//	u8 encrypted, u8 xorKey
//	u32 nameCount,    { u16 len, bytes }*
//	u32 choiceCount,  { u16 len, bytes }*
//	u32 msgCount,     { u32 blockLen, block }*
//	u32 commandCount, { i32 id, u8 argc, i32 argv* }*
//
// 除命令表外，字符串负载都按 xorKey 异或（长度字段本身不异或）。
// 字符串是 Shift-JIS（CP932）字节；正文块里的语音名是 UTF-16LE、以 0x0000 结尾。
// 结构见 Kaguya_Tool 的 MsgFile.cs；本作 ver4.0 的命令表之后还有一段
// 引擎内部数据，这里作为 Trailer 原样保留。

// Message 是 message.dat 的解析结果。
type Message struct {
	Version   string // "ver4.0"
	Encrypted bool
	XorKey    byte
	Names     []string
	Choices   []string
	Texts     []string
	Voices    [][]string // 与 Texts 一一对应
	Commands  []MessageCommand
	Trailer   []byte // 命令表之后的额外数据（原版内部表，C# 工具也不解析）
}

// MessageCommand 对应 .scr opcode 7 引用的命令表条目。
type MessageCommand struct {
	ID     int32
	Params []int32
}

// ParseMessage 解析整块 message.dat（ver4.x）。
func ParseMessage(data []byte) (*Message, error) {
	r := &kaguyaReader{data: data}
	if sig := string(r.take(len("[SCR-MESSAGE]"))); r.err != nil || sig != "[SCR-MESSAGE]" {
		if r.err != nil {
			return nil, fmt.Errorf("kaguya: message.dat 截断: %w", r.err)
		}
		return nil, fmt.Errorf("kaguya: 不是 [SCR-MESSAGE] 文件（头 %q）", sig)
	}
	if r.remaining() >= 5 {
		switch string(data[r.pos:r.pos+4]) {
		case "v00\x01", "v00\x00":
			r.take(3)
			return readPairMessages(r, true)
		case "ver\x02":
			r.take(4)
			return readPairMessages(r, false)
		}
	}
	if r.remaining() >= 6 && string(r.data[r.pos:r.pos+4]) == "ver\x03" {
		r.take(4)
		return readRecordMessages(r)
	}
	ver := string(r.take(6)) // "ver4.0"
	if r.err != nil {
		return nil, fmt.Errorf("kaguya: message.dat 截断: %w", r.err)
	}
	// 与 C# 一致：只认主版本 4。
	if len(ver) != 6 || ver[3] != '4' {
		return nil, fmt.Errorf("kaguya: 不支持的 message 版本 %q", ver)
	}
	m := &Message{Version: ver}
	m.Encrypted = r.u8() != 0
	m.XorKey = r.u8()

	decode := messageDecoder(*r, m.Encrypted, m.XorKey)
	m.Names = readMessageStrings(r, m.Encrypted, m.XorKey, decode)
	m.Choices = readMessageStrings(r, m.Encrypted, m.XorKey, decode)

	n := r.count(4) // 每个正文块至少 4 字节文本长度
	for i := 0; i < n && r.err == nil; i++ {
		blen := int(r.i32())
		if r.err != nil {
			break
		}
		if blen < 5 || blen > r.remaining() {
			r.fail("正文块 %d 长度 %d 非法", i, blen)
			break
		}
		block := r.take(blen)
		if m.Encrypted {
			block = xorCopy(block, m.XorKey)
		}
		text, voices, err := parseMessageBlock(block, decode)
		if err != nil {
			r.fail("正文块 %d: %v", i, err)
			break
		}
		m.Texts = append(m.Texts, text)
		m.Voices = append(m.Voices, voices)
	}

	n = r.count(5) // 每条命令至少 id(4)+argc(1)
	for i := 0; i < n && r.err == nil; i++ {
		c := MessageCommand{ID: r.i32()}
		argc := int(r.u8())
		if argc > r.remaining()/4 {
			r.fail("命令 %d 参数个数 %d 非法", i, argc)
			break
		}
		c.Params = make([]int32, 0, argc)
		for j := 0; j < argc; j++ {
			c.Params = append(c.Params, r.i32())
		}
		m.Commands = append(m.Commands, c)
	}

	if r.err != nil {
		return nil, r.err
	}
	m.Trailer = r.data[r.pos:]
	return m, nil
}

// readMessageStrings 读 u32 计数 + u16 长度字符串表。
func readMessageStrings(r *kaguyaReader, encrypted bool, key byte, decode func([]byte) string) []string {
	n := r.count(2)
	out := make([]string, 0, n)
	for i := 0; i < n && r.err == nil; i++ {
		l := int(r.i16()) // 原版读 Int16；负数在 C# 里会直接抛异常
		if l < 0 || l > r.remaining() {
			r.fail("字符串 %d 长度 %d 非法", i, l)
			break
		}
		b := r.take(l)
		if encrypted {
			b = xorCopy(b, key)
		}
		out = append(out, decode(b))
	}
	return out
}

// parseMessageBlock 拆开一个已解密的正文块：
// i32 文本字节数 + Shift-JIS 文本 + u8 语音数 + 若干以 0x0000 结尾的 UTF-16LE 语音名。
func parseMessageBlock(block []byte, decode func([]byte) string) (string, []string, error) {
	r := &kaguyaReader{data: block}
	tlen := int(r.i32())
	if r.err != nil {
		return "", nil, fmt.Errorf("缺少文本长度")
	}
	// One translated Homestay record has bit 12 set in its length.
	// Match its padding and single voice header before repairing it. The
	// normal parser below must still consume the entire UTF-16 list.
	if tlen == 0x1017 && len(block) == 62 && block[26] == '\n' && block[27] == 1 {
		tlen = 23
	}
	if tlen < 0 || tlen > r.remaining() {
		return "", nil, fmt.Errorf("文本长度 %d 越界（剩余 %d）", tlen, r.remaining())
	}
	text := decode(r.take(tlen))

	vc := int(r.u8())
	if r.err != nil {
		return "", nil, fmt.Errorf("缺少语音数")
	}
	if vc > r.remaining()/2 {
		return "", nil, fmt.Errorf("语音数 %d 越界", vc)
	}
	voices := make([]string, 0, vc)
	for i := 0; i < vc; i++ {
		start := r.pos
		for {
			u := r.u16()
			if r.err != nil {
				return "", nil, fmt.Errorf("语音 %d 未以 NUL 结尾", i)
			}
			if u == 0 {
				break
			}
		}
		voices = append(voices, decodeUTF16LE(block[start:r.pos-2]))
	}
	if r.remaining() != 0 {
		// C# 只做 Debug.Assert；这里严格报错，便于发现解析错位。
		return "", nil, fmt.Errorf("正文块尾部多出 %d 字节", r.remaining())
	}
	return text, voices, nil
}

// xorCopy 总是返回新切片：正文块指向原始 data，不能就地改写调用方的输入。
func xorCopy(b []byte, key byte) []byte {
	out := make([]byte, len(b))
	for i, v := range b {
		out[i] = v ^ key
	}
	return out
}

// decodeCP932 按 Shift-JIS（CP932）解码。
//
// 原版用 F0 40/F0 41（CP932 用户外字区）表示主角的名/姓。标准解码器会把
// 它们变成 U+FFFD，两个占位符就无法区分；先按这对字节切段，段间插入稳定
// 的私有区哨兵 U+E000/U+E001，由呈现层替换成玩家自定义的名字。
func decodeCP932(b []byte) string {
	var out []byte
	for len(b) > 0 {
		i := -1
		for j := 0; j+1 < len(b); j++ {
			if b[j] == 0xF0 && (b[j+1] == 0x40 || b[j+1] == 0x41) {
				i = j
				break
			}
		}
		if i < 0 {
			out = append(out, decodeCP932Plain(b)...)
			break
		}
		out = append(out, decodeCP932Plain(b[:i])...)
		if b[i+1] == 0x40 {
			out = append(out, "\ue000"...)
		} else {
			out = append(out, "\ue001"...)
		}
		b = b[i+2:]
	}
	return string(out)
}

func decodeCP932Plain(b []byte) string {
	out, n, err := transform.Bytes(japanese.ShiftJIS.NewDecoder(), b)
	if err != nil {
		return string(out) + string(b[n:])
	}
	return string(out)
}
