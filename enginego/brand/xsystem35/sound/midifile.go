// 本文件是标准 MIDI 文件（SMF/RMID）解析，对应上游 midifile.c。
//
// 实现范围：RIFF/RMID 外壳、MThd/MTrk 头、running status、通道消息、
// tempo 元事件、System3.x 的 RPN 自定义命令（标签/跳转/flag/变量）。
//
// 与其它文件的边界：本文件只产出 MidiInfo（事件表 + 标签表）；通道状态机
// 和播放时钟在 midi.go，音频通道管理在 manager.go。
//
// 上游用指针直接读流，坏文件会越界。Go 里不能保留未定义行为：midiStream
// 越界时把 eof 置位、读取返回 0，解析循环随即停止（等价于"截断处结束"）。
package sound

// MIDI 文件魔数（对应 midifile.c 的 RIFF/MThd/MTrk）。
const (
	midiMagicRIFF = 0x52494646
	midiMagicMThd = 0x4d546864
	midiMagicMTrk = 0x4d54726b
)

// MIDI 命令常量。
const (
	midiControl = 0xb0

	metaEndOfTrack = 0x2f
	metaSetTempo   = 0x51
)

// System3.x 自定义命令用 RPN 序列编码，详见 midifile.c 的注释：
//
//	b0 65 64   RPN MSB = 100
//	b0 64 XX   RPN LSB = 命令号
//	b0 06 YY   data MSB
//	b0 26 ZZ   data LSB
//	b0 65 7f   取消 RPN
//	b0 64 7f   取消 RPN
//
// 命令：0 标签定义，1 标签跳转，2 flag 赋值，3 flag 跳转，4 变量赋值，
// 5 变量减一并跳转。
const (
	ccDataEntryMSB = 0x06
	ccDataEntryLSB = 0x26
	ccRPNLSB       = 0x64
	ccRPNMSB       = 0x65
	sys35RPNMSB    = 0x64
	rpnNull        = 0x7f
)

// MidiSys35EventSize 是一条 System3.x 自定义命令占用的事件数（6 条 CC）。
const MidiSys35EventSize = 6

// MidiEventType 对应上游 enum midi_event_type。
type MidiEventType uint8

const (
	// MidiEventNormal 是普通 MIDI 消息（data 按 Pm_Message 打包）。
	MidiEventNormal MidiEventType = iota
	// MidiEventTempo 是 tempo 变更（data = 微秒/四分音符）。
	MidiEventTempo
	// MidiEventSys35 是 System3.x 自定义命令的起点，后面跟 5 条普通事件。
	MidiEventSys35
)

// System3.x 自定义命令编号（enum midi_sys35_event_type）。
const (
	MidiSys35LabelDefinition = 0
	MidiSys35LabelJump       = 1
	MidiSys35FlagSet         = 2
	MidiSys35FlagJump        = 3
	MidiSys35VariableSet     = 4
	MidiSys35VariableJump    = 5
)

// MidiEvent 对应上游 struct midievent。
type MidiEvent struct {
	Type MidiEventType
	// CTime 是该事件在曲中的绝对 tick（上游注释写 steptime）。
	CTime int
	// Data 对普通事件是 Pm_Message(status,data1,data2) 的打包值，
	// 对 tempo 是微秒/四分音符，对 Sys35 是命令首条 CC 的打包值。
	Data int32
}

// MidiInfo 对应上游 struct midiinfo。
type MidiInfo struct {
	// Division 是每四分音符的 tick 数。
	Division int
	// Event 是按时间排序的事件表。
	Event []MidiEvent
	// Sys35Label 是标签号到事件下标（命令起点）的映射；未定义为 0，
	// 与上游 calloc 的初值一致。
	Sys35Label [128]int
}

// Pm_Message 的字段访问（对应 portmidi.h 的宏）。
func pmMessage(status, data1, data2 int) int32 {
	return int32(status&0xff | (data1&0xff)<<8 | (data2&0xff)<<16)
}

func pmMessageStatus(msg int32) int { return int(msg & 0xff) }

func pmMessageData1(msg int32) int { return int(msg >> 8 & 0xff) }

func pmMessageData2(msg int32) int { return int(msg >> 16 & 0xff) }

// midiStream 是带边界的字节流。
type midiStream struct {
	data []byte
	p    int
	end  int
	eof  bool
}

func (s *midiStream) read8() int {
	if s.p >= s.end || s.p >= len(s.data) {
		s.eof = true
		return 0
	}
	v := int(s.data[s.p])
	s.p++
	return v
}

func (s *midiStream) read16be() int {
	if s.p+2 > s.end || s.p+2 > len(s.data) {
		s.eof = true
		return 0
	}
	v := int(s.data[s.p])<<8 | int(s.data[s.p+1])
	s.p += 2
	return v
}

func (s *midiStream) read32be() uint32 {
	if s.p+4 > s.end || s.p+4 > len(s.data) {
		s.eof = true
		return 0
	}
	v := uint32(s.data[s.p])<<24 | uint32(s.data[s.p+1])<<16 |
		uint32(s.data[s.p+2])<<8 | uint32(s.data[s.p+3])
	s.p += 4
	return v
}

// readVLQ 对应 read_vlq：7 位一组，最高位表示还有后续字节。
func (s *midiStream) readVLQ() int {
	value := 0
	for {
		c := s.read8()
		if s.eof {
			return value
		}
		value = (value << 7) | (c & 0x7f)
		if c&0x80 == 0 {
			return value
		}
	}
}

func (s *midiStream) skip(n int) {
	if n < 0 {
		n = 0
	}
	if n > s.end-s.p {
		n = s.end - s.p
	}
	if n > len(s.data)-s.p {
		n = len(s.data) - s.p
	}
	s.p += n
}

// addEvent 对应 add_event：事件表按 1.5 倍增长（几何扩容）。
func (m *MidiInfo) addEvent(typ MidiEventType, curtime int, data int32) {
	m.Event = append(m.Event, MidiEvent{Type: typ, CTime: curtime, Data: data})
}

// checkSys35Cmd 对应 check_sys35_cmd：识别 6 条连续 CC 组成的自定义命令。
//
// state 是跨事件的状态计数；任何一条不符合预期都会清零。
func checkSys35Cmd(msg int32, state *int) bool {
	if pmMessageStatus(msg)&0xf0 != midiControl {
		*state = 0
		return false
	}
	data1 := pmMessageData1(msg)
	data2 := pmMessageData2(msg)
	*state++
	switch *state {
	case 1:
		if data1 == ccRPNMSB && data2 == sys35RPNMSB {
			return false
		}
	case 2:
		if data1 == ccRPNLSB {
			return false
		}
	case 3:
		if data1 == ccDataEntryMSB {
			return false
		}
	case 4:
		if data1 == ccDataEntryLSB {
			return false
		}
	case 5:
		if data1 == ccRPNMSB && data2 == rpnNull {
			return false
		}
	case 6:
		if data1 == ccRPNLSB && data2 == rpnNull {
			*state = 0
			return true
		}
	}
	*state = 0
	return false
}

// readEvents 对应 read_events：解析 MTrk 里的事件，直到曲尾或流结束。
func readEvents(midi *MidiInfo, in *midiStream) {
	// 下标是状态字节的高半字节，值是通道消息需要的参数个数
	// （0 表示不是通道消息）。
	chantype := [16]int{
		0, 0, 0, 0, 0, 0, 0, 0, // 0x00-0x70
		2, 2, 2, 2, 1, 1, 2, 0, // 0x80-0xf0
	}

	curtime := 0
	status := 0
	running := false
	sys35cmdState := 0
	for in.p < in.end && !in.eof {
		delta := in.readVLQ()
		curtime += delta

		c := in.read8()
		if in.eof {
			return
		}
		if c&0x80 == 0 {
			running = true
		} else {
			status = c
			running = false
		}

		needed := chantype[(status>>4)&0x0f]
		if needed != 0 { // 通道消息
			var c1, c2 int
			if running {
				c1 = c
			} else {
				c1 = in.read8()
			}
			if needed > 1 {
				c2 = in.read8()
			}
			if in.eof {
				return
			}
			msg := pmMessage(status, c1, c2)
			midi.addEvent(MidiEventNormal, curtime, msg)

			if checkSys35Cmd(msg, &sys35cmdState) {
				top := len(midi.Event) - MidiSys35EventSize
				if top >= 0 {
					midi.Event[top].Type = MidiEventSys35
					cmd := pmMessageData2(midi.Event[top+1].Data)
					val1 := pmMessageData2(midi.Event[top+2].Data)
					if cmd == MidiSys35LabelDefinition && val1 >= 0 && val1 < len(midi.Sys35Label) {
						midi.Sys35Label[val1] = top
					}
				}
			}
			continue
		}

		sys35cmdState = 0
		switch c {
		case 0xff: // meta 事件
			typ := in.read8()
			length := in.readVLQ()
			if in.eof {
				return
			}
			switch typ {
			case metaEndOfTrack:
				return
			case metaSetTempo:
				// tempo 是 3 字节大端；上游直接读 p[0..2]，这里做边界检查。
				tempo := 0
				if in.p+3 <= in.end {
					tempo = int(in.data[in.p])<<16 | int(in.data[in.p+1])<<8 | int(in.data[in.p+2])
				}
				midi.addEvent(MidiEventTempo, curtime, int32(tempo))
			}
			in.skip(length)

		case 0xf0, 0xf7: // system exclusive / 续段
			in.skip(in.readVLQ())

		default:
			// 上游 WARNING("SMF: Unknown Event 0x%x", c)。未知事件没有参数
			// 信息，只能忽略；没有日志器时保持与上游一致的"继续解析"。
		}
	}
}

// readHeader 对应 read_header：校验 SMF 头并定位第一个 MTrk。
func readHeader(midi *MidiInfo, in *midiStream) bool {
	magic := in.read32be()
	if magic == midiMagicRIFF {
		in.skip(16)
		magic = in.read32be()
	}
	if magic != midiMagicMThd {
		return false
	}
	if in.read32be() != 6 { // 头长度
		return false
	}
	if in.read16be() != 0 { // format
		return false
	}
	if in.read16be() != 1 { // 轨道数
		return false
	}
	midi.Division = in.read16be()

	magic = in.read32be()
	if magic != midiMagicMTrk {
		return false
	}
	tracklen := in.read32be()
	// 上游只把 end 缩到轨道长度；tracklen 超过剩余数据时保持原 end。
	if int(tracklen) < in.end-in.p {
		in.end = in.p + int(tracklen)
	}
	return !in.eof
}

// MfReadMidifile 对应 mf_read_midifile。失败返回 nil。
func MfReadMidifile(data []byte) *MidiInfo {
	in := &midiStream{data: data, end: len(data)}
	midi := &MidiInfo{}
	if !readHeader(midi, in) {
		return nil
	}
	readEvents(midi, in)
	return midi
}

// MfRemoveMidifile 对应 mf_remove_midifile。
//
// Go 由 GC 回收事件表；这里清空引用，避免调用方继续使用已释放的对象。
func MfRemoveMidifile(m *MidiInfo) {
	if m == nil {
		return
	}
	m.Event = nil
}

// UnwrapRMID 去掉 RIFF/RMID 外壳，返回标准 SMF 字节。
//
// 上游的 read_header 能直接吃 RMID；宿主 MIDI 播放器未必支持，所以物化
// .mid 文件前先拆壳。不是 RMID 时原样返回。
func UnwrapRMID(data []byte) []byte {
	if len(data) < 20 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "RMID" {
		return data
	}
	// RIFF 之后是 chunk 序列，MIDI 数据在 "data" chunk 里。
	pos := 12
	for pos+8 <= len(data) {
		id := string(data[pos : pos+4])
		size := int(uint32(data[pos+4]) | uint32(data[pos+5])<<8 |
			uint32(data[pos+6])<<16 | uint32(data[pos+7])<<24)
		body := pos + 8
		if size < 0 || size > len(data)-body {
			size = len(data) - body
		}
		if id == "data" {
			return data[body : body+size]
		}
		pos = body + size
		if size&1 != 0 {
			pos++
		}
	}
	return data
}

// MidiTotalMS 返回一遍曲子的名义时长（毫秒）。
//
// 按事件表累计：每段 tick 差按当时的 tempo 换算，默认 tempo 是 500000
// 微秒/四分音符（120 BPM）。System3.x 的跳转不展开，因此这是"线性播放"
// 的长度，用于 MidiPlayState.Total 显示。
func MidiTotalMS(m *MidiInfo) int {
	if m == nil || m.Division <= 0 {
		return 0
	}
	tempo := 500000
	lastTick := 0
	total := int64(0)
	for _, ev := range m.Event {
		delta := ev.CTime - lastTick
		if delta > 0 {
			total += int64(delta) * int64(tempo) / int64(m.Division) / 1000
			lastTick = ev.CTime
		}
		if ev.Type == MidiEventTempo && ev.Data > 0 {
			tempo = int(ev.Data)
		}
	}
	return int(total)
}
