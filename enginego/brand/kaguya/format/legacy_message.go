package format

import (
	"bytes"
	"fmt"
	"strings"
)

// ver3 的脚本直接引用记录号，选项与台词混排。每张表都要为每条记录
// 保留一个位置，否则遇到第一个选项后说话人、语音和正文就会错位。
func readRecordMessages(r *kaguyaReader) (*Message, error) {
	m := &Message{Version: "ver3", Encrypted: r.u8() != 0, XorKey: r.u8()}
	for r.remaining() > 0 && r.err == nil {
		idx := int32(len(m.Commands))
		data := r.take(int(r.i32()))
		if r.err != nil {
			return nil, r.err
		}
		if m.Encrypted {
			data = xorCopy(data, m.XorKey)
		}
		row := kaguyaReader{data: data}
		field := func() []byte {
			end := bytes.IndexByte(row.data[row.pos:], 0)
			if end < 0 {
				row.fail("字符串缺少终止符")
				return nil
			}
			return row.take(end + 1)[:end]
		}
		name := decodeCP932(field())
		segments := int(row.u8())
		var voices []string
		var body strings.Builder
		for i := 0; i < segments && row.err == nil; i++ {
			n := int(row.u8())
			for j := 0; j < n && row.err == nil; j++ {
				voices = append(voices, decodeCP932Plain(field()))
			}
			if row.err == nil {
				if i > 0 {
					body.WriteByte('\n')
				}
				body.WriteString(decodeCP932(field()))
			}
		}
		if row.err != nil || row.remaining() != 0 {
			return nil, fmt.Errorf("kaguya: ver3 消息记录 %d 结构错误，剩余 %d 字节", idx, row.remaining())
		}
		m.Names = append(m.Names, name)
		m.Choices = append(m.Choices, name)
		m.Texts = append(m.Texts, body.String())
		m.Voices = append(m.Voices, voices)
		m.Commands = append(m.Commands, MessageCommand{ID: idx, Params: []int32{idx}})
	}
	return m, r.err
}

// v00 和 ver2 每段总有一对以 NUL 结尾的语音名和正文。没有语音仍占一个
// 空串。零段是选项，和正文共用脚本中的记录编号，不能做独立的去重。
func readPairMessages(r *kaguyaReader, wide bool) (*Message, error) {
	m := &Message{Version: "ver2", Encrypted: true}
	if wide {
		m.Version, m.Encrypted = "v00", r.u8() != 0
	}
	m.XorKey = r.u8()
	sample := *r
	var raw []byte
	for len(raw) < 8192 && sample.remaining() >= 4 && sample.err == nil {
		row := sample.take(int(sample.i32()))
		raw = append(raw, row[:min(len(row), 8192-len(raw))]...)
	}
	if m.Encrypted {
		raw = xorCopy(raw, m.XorKey)
	}
	decode := sampleDecoder(raw)
	for r.remaining() > 0 && r.err == nil {
		id := int32(len(m.Commands))
		b := r.take(int(r.i32()))
		if r.err != nil {
			return nil, r.err
		}
		if m.Encrypted {
			b = xorCopy(b, m.XorKey)
		}
		row := kaguyaReader{data: b}
		field := func() []byte {
			n := bytes.IndexByte(b[row.pos:], 0)
			if n < 0 || row.err != nil {
				row.fail("缺少消息终止符")
				return nil
			}
			return row.take(n+1)[:n]
		}
		name := decode(field())
		var n int
		if wide {
			n = int(row.i32())
		} else {
			n = int(row.u8())
		}
		if n < 0 || n > row.remaining()/2 {
			return nil, fmt.Errorf("kaguya: invalid segment count at message %d", id)
		}
		var voices []string
		var body strings.Builder
		for j := 0; j < n && row.err == nil; j++ {
			if v := field(); len(v) > 0 {
				voices = append(voices, decodeCP932Plain(v))
			}
			body.WriteString(decode(field()))
		}
		if row.err != nil || row.remaining() != 0 {
			return nil, fmt.Errorf("kaguya: malformed %s record %d", m.Version, id)
		}
		m.Names = append(m.Names, name)
		m.Choices = append(m.Choices, name)
		m.Texts = append(m.Texts, body.String())
		m.Voices = append(m.Voices, voices)
		m.Commands = append(m.Commands, MessageCommand{ID: id, Params: []int32{id}})
	}
	return m, r.err
}
