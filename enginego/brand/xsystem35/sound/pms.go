// 本文件提供 FM 合成与 MIDI 音序到 PCM 的渲染。
//
// 与上游的关系（重要）：xsystem35 没有 PMS 音频播放器。上游 src/pms.c 是
// PMS8/PMS16 图像解码器（头、调色板、RLE 像素），属于图形层，已由 gfx 子代理
// 按 PORTING.md 的布局移植；本文件不重复那份工作。
//
// System35 的音乐只有两种来源：MIDI（midifile.go 解析，宿主播放 .mid）和
// WAV（pcm.go 物化）。但宿主不一定有 MIDI 播放器，所以这里给出兜底：
// 把 MidiInfo 的音符音序解析成绝对时间，用双运算子 FM 合成器渲染成 16bit
// 立体声 PCM，再由 pcm.go 写成 WAV。
//
// 与其它文件的边界：midifile.go 提供事件表；本文件只做"音序 -> 样本"；
// manager.go 默认走 .mid 物化，不强制渲染。
package sound

import "math"

// FMOperator 是一个 FM 运算子的参数。
//
// Ratio 是相对基频的倍率，Level 是输出幅度（0–1），
// Attack/Decay/Release 单位是秒，Sustain 是衰减后的电平（0–1）。
type FMOperator struct {
	Ratio   float64
	Level   float64
	Attack  float64
	Decay   float64
	Sustain float64
	Release float64
}

// FMVoice 是一个双运算子 FM 音色：调制器调制载波器的相位。
type FMVoice struct {
	Carrier   FMOperator
	Modulator FMOperator
	// ModIndex 是调制深度（相位偏移的周期数）。
	ModIndex float64
}

// DefaultFMVoice 返回一个通用的拨弦/贝斯音色。
func DefaultFMVoice() FMVoice {
	return FMVoice{
		Carrier: FMOperator{
			Ratio: 1, Level: 1,
			Attack: 0.005, Decay: 0.25, Sustain: 0.35, Release: 0.3,
		},
		Modulator: FMOperator{
			Ratio: 2, Level: 1,
			Attack: 0.001, Decay: 0.12, Sustain: 0.0, Release: 0.05,
		},
		ModIndex: 2.2,
	}
}

// pmsNote 是音序里的一个音符（绝对时间，毫秒）。
type pmsNote struct {
	StartMS  int
	LengthMS int
	Note     int
	Velocity int
	Channel  int
}

// PMSSequence 是从 MidiInfo 解析出的音符音序。
type PMSSequence struct {
	Division int
	Notes    []pmsNote
	TotalMS  int
}

// activeNote 是 note-on 之后等待 note-off 的现场。
type activeNote struct {
	start int
	vel   int
	used  bool
}

// NewPMSSequence 解析 MidiInfo，把 note-on/off 配对成绝对时间的音符。
//
// 时间换算与播放器一致：事件按 tick 排序，delta tick 用当时的 tempo
// 换算成毫秒（默认 500000 微秒/四分音符）。System3.x 的跳转事件不展开：
// 兜底渲染按线性事件表播放，跳转逻辑只有真实 MIDI 音序器（midi.go）理解。
func NewPMSSequence(m *MidiInfo) *PMSSequence {
	seq := &PMSSequence{}
	if m == nil || m.Division <= 0 {
		return seq
	}
	seq.Division = m.Division
	tempo := 500000
	lastTick := 0
	nowMS := 0
	var active [16][128]activeNote

	closeNote := func(ch, note int) {
		a := &active[ch][note]
		if !a.used {
			return
		}
		length := nowMS - a.start
		if length > 0 {
			seq.Notes = append(seq.Notes, pmsNote{
				StartMS: a.start, LengthMS: length,
				Note: note, Velocity: a.vel, Channel: ch,
			})
		}
		a.used = false
	}

	for _, ev := range m.Event {
		if ev.CTime > lastTick {
			nowMS += int(int64(ev.CTime-lastTick) * int64(tempo) / int64(m.Division) / 1000)
			lastTick = ev.CTime
		}
		switch ev.Type {
		case MidiEventTempo:
			if ev.Data > 0 {
				tempo = int(ev.Data)
			}
		case MidiEventNormal:
			status := pmMessageStatus(ev.Data)
			ch := status & 0x0f
			note := pmMessageData1(ev.Data)
			if note > 127 {
				continue
			}
			switch status & 0xf0 {
			case 0x90: // note on（velocity 0 等于 note off）
				vel := pmMessageData2(ev.Data)
				if vel == 0 {
					closeNote(ch, note)
				} else {
					closeNote(ch, note) // 重叠的同音先收尾，避免丢前一个音符
					active[ch][note] = activeNote{start: nowMS, vel: vel, used: true}
				}
			case 0x80: // note off
				closeNote(ch, note)
			}
		}
	}
	for ch := 0; ch < 16; ch++ {
		for note := 0; note < 128; note++ {
			closeNote(ch, note)
		}
	}
	seq.TotalMS = nowMS
	return seq
}

// pmsSineLen 是正弦表长度（2 的幂，便于用掩码取模）。
const pmsSineLen = 1024

var pmsSine = func() [pmsSineLen]float64 {
	var t [pmsSineLen]float64
	for i := range t {
		t[i] = math.Sin((float64(i) + 0.5) * 2 * math.Pi / pmsSineLen)
	}
	return t
}()

// fmSine 按周期相位取正弦值（相位可超出 [0,1)，由掩码回绕）。
func fmSine(phase float64) float64 {
	idx := int(phase * pmsSineLen)
	idx &= pmsSineLen - 1
	return pmsSine[idx]
}

// fmEnvelope 返回 t 时刻的包络值。
//
// 音符时长 dur 之前走 ADSR 的 A/D/S，之后按 Release 从 dur 时刻的电平
// 线性衰减到 0。
func fmEnvelope(t, dur float64, op FMOperator) float64 {
	level := func(x float64) float64 {
		a := op.Attack
		if a <= 0 {
			a = 0.001
		}
		if x < a {
			return x / a
		}
		d := op.Decay
		if d <= 0 {
			return op.Sustain
		}
		if x < a+d {
			return 1 + (op.Sustain-1)*(x-a)/d
		}
		return op.Sustain
	}
	if t <= dur {
		return level(t)
	}
	base := level(dur)
	r := op.Release
	if r <= 0 {
		return 0
	}
	rt := t - dur
	if rt >= r {
		return 0
	}
	return base * (1 - rt/r)
}

// Render 用默认音色渲染成立体声 16bit 样本（交错）。
func (s *PMSSequence) Render(rate int) []int16 {
	return s.RenderVoice(rate, DefaultFMVoice())
}

// RenderVoice 用指定音色渲染。
//
// 输出长度按 TotalMS 加载波释放尾巴；多个音符直接相加并饱和到 int16。
func (s *PMSSequence) RenderVoice(rate int, v FMVoice) []int16 {
	if rate <= 0 {
		rate = 44100
	}
	if s == nil || len(s.Notes) == 0 {
		return nil
	}
	tail := int(v.Carrier.Release * float64(rate))
	if tail < 0 {
		tail = 0
	}
	total := s.TotalMS*rate/1000 + tail
	if total <= 0 {
		return nil
	}
	out := make([]int16, total*2)
	for _, n := range s.Notes {
		renderFMNote(out, rate, n, v)
	}
	return out
}

// renderFMNote 把一个音符叠加到 out。
func renderFMNote(out []int16, rate int, n pmsNote, v FMVoice) {
	if n.Note < 0 || n.Note > 127 || n.LengthMS <= 0 {
		return
	}
	freq := 440 * math.Pow(2, float64(n.Note-69)/12)
	start := n.StartMS * rate / 1000
	length := n.LengthMS * rate / 1000
	if length <= 0 {
		return
	}
	tail := int(v.Carrier.Release * float64(rate))
	frames := len(out) / 2
	end := start + length + tail
	if start >= frames {
		return
	}
	if end > frames {
		end = frames
	}
	dur := float64(length) / float64(rate)
	vel := float64(n.Velocity) / 127
	if vel <= 0 {
		vel = 1
	}
	// 0.22 是留余量：多音符叠加时仍尽量不削波。
	amp := vel * 0.22 * v.Carrier.Level
	// 按通道做轻微等功率声像，避免所有声部叠在正中间。
	pan := 0.5 + float64(n.Channel%4-2)*0.08
	if pan < 0 {
		pan = 0
	} else if pan > 1 {
		pan = 1
	}
	lg := math.Cos(pan * math.Pi / 2)
	rg := math.Sin(pan * math.Pi / 2)

	cInc := freq / float64(rate)
	mInc := freq * v.Modulator.Ratio / float64(rate)
	var cPhase, mPhase float64
	for i := start; i < end; i++ {
		t := float64(i-start) / float64(rate)
		mEnv := fmEnvelope(t, dur, v.Modulator)
		cEnv := fmEnvelope(t, dur, v.Carrier)
		if mEnv == 0 && cEnv == 0 {
			break
		}
		mod := fmSine(mPhase) * v.ModIndex * mEnv
		sample := fmSine(cPhase+mod) * cEnv * amp
		li := int(sample * lg * 32767)
		ri := int(sample * rg * 32767)
		out[i*2] = clampInt16(int(out[i*2]) + li)
		out[i*2+1] = clampInt16(int(out[i*2+1]) + ri)
		cPhase += cInc
		if cPhase >= 1 {
			cPhase--
		}
		mPhase += mInc
		if mPhase >= 1 {
			mPhase--
		}
	}
}

// clampInt16 把 int 饱和到 int16。
func clampInt16(v int) int16 {
	if v > 32767 {
		return 32767
	}
	if v < -32768 {
		return -32768
	}
	return int16(v)
}

// RenderMIDIWav 把 MIDI 数据渲染成可播放的 WAV 字节。
//
// 这是给"宿主没有 MIDI 播放器"的场景用的兜底；MIDI 有效时 manager.go
// 仍然只物化 .mid，由宿主决定播放方式。
func RenderMIDIWav(m *MidiInfo, rate int) []byte {
	if rate <= 0 {
		rate = 44100
	}
	seq := NewPMSSequence(m)
	samples := seq.Render(rate)
	if len(samples) == 0 {
		return nil
	}
	pcm := &PCMData{
		SampleRate:    rate,
		Channels:      2,
		BitsPerSample: 16,
		Frames:        len(samples) / 2,
		Samples:       samples,
		Container:     "wav",
	}
	return pcm.WAVBytes()
}
