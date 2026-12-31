package stage

import (
	"strconv"
	"strings"

	"kizuna/enginego/brand/minori/format"
)

// eyeStep 是眨眼序列的一项：眼睛状态（0 开、1 中、2 闭）与持续 tick。
type eyeStep struct {
	S int16
	T uint16
}

// EyeSeq 是六组眨眼节奏，对应原程序的表；每组最后一项 s<0 表示回到开头。
var EyeSeq = [6][]eyeStep{
	{{0, 40}, {1, 40}, {2, 80}, {1, 40}, {0, 400}, {1, 40}, {2, 80}, {1, 40}, {0, 3600}, {1, 40}, {2, 80}, {1, 40}, {0, 1200}, {-1, 0}},
	{{0, 10}, {1, 20}, {2, 40}, {1, 20}, {0, 200}, {1, 20}, {2, 40}, {1, 20}, {0, 1800}, {1, 20}, {2, 40}, {1, 20}, {0, 600}, {-1, 0}},
	{{0, 10}, {1, 10}, {2, 20}, {1, 10}, {0, 100}, {1, 10}, {2, 20}, {1, 10}, {0, 900}, {1, 10}, {2, 20}, {1, 10}, {0, 300}, {-1, 0}},
	{{0, 5}, {1, 5}, {2, 10}, {1, 5}, {0, 100}, {1, 5}, {2, 10}, {1, 5}, {0, 450}, {1, 5}, {2, 10}, {1, 5}, {0, 150}, {-1, 0}},
	{{0, 3}, {1, 3}, {2, 7}, {1, 3}, {0, 33}, {1, 3}, {2, 7}, {1, 3}, {0, 225}, {1, 3}, {2, 7}, {1, 3}, {0, 75}, {-1, 0}},
	{{0, 30}, {1, 30}, {2, 30}, {1, 30}, {-1, 0}},
}

const (
	// EyeOpenRandMod 与 EyeOpenRandBase 是首项叠加的随机等待范围。
	EyeOpenRandMod  uint32 = 500
	EyeOpenRandBase uint32 = 50
)

// EyeWords 与 MouthWords 是 ANI 帧标签里的部件名（开/中/闭）。
var (
	EyeWords   = [3]string{"開き目", "中目", "閉じ目"}
	MouthWords = [3]string{"閉じ口", "中口", "開き口"}
)

// MouthLevelThreshold 是原程序 `0x40cf40` 口型阈值：16-bit PCM 块平均
// 绝对振幅 >= 0x320（800 / 32768）。
const MouthLevelThreshold uint32 = 0x320

// MouthStepTicks 是语音停止后按 100 Hz 时钟每约 90 ms 推进一步，
// 用于 2 -> 1 -> 0 平滑闭口。
const MouthStepTicks uint64 = 9

// EyeWalker 沿 EyeSeq 推进眨眼状态。
type EyeWalker struct {
	SeqSel    int
	SeqIdx    int
	Countdown int32
	State     int16
	started   bool
}

// NewEyeWalker 创建从序列开头开始的眨眼器。
func NewEyeWalker(seqSel int) EyeWalker {
	if seqSel < 0 {
		seqSel = 0
	}
	return EyeWalker{SeqSel: seqSel, Countdown: 1}
}

// Tick 前进一个 tick；状态改变时返回新的眼睛状态。
func (e *EyeWalker) Tick() (int16, bool) {
	if !e.started {
		e.started = true
		e.Countdown = 1
	}
	e.Countdown--
	if e.Countdown > 0 {
		return 0, false
	}
	if e.SeqSel >= len(EyeSeq) {
		e.SeqSel = 0
	}
	seq := EyeSeq[e.SeqSel]
	for {
		if e.SeqIdx >= len(seq) {
			e.SeqIdx = 0
		}
		step := seq[e.SeqIdx]
		if step.S < 0 {
			e.SeqIdx = 0
			continue
		}
		e.State = step.S
		e.Countdown = int32(step.T)
		// 原程序 0x40c999：仅在序列首项（seq_idx == 0）叠加随机等待，
		// 保留后续双眨眼间隔。
		if e.SeqIdx == 0 && e.SeqSel < 5 {
			e.Countdown += int32(sceneRand.next()%EyeOpenRandMod + EyeOpenRandBase)
		}
		break
	}
	e.SeqIdx++
	return e.State, true
}

// MouthState 是口型状态机。
type MouthState struct {
	State     uint8
	lastSeq   uint64
	prevLevel uint32
	idleTicks uint64
}

// NewMouthState 返回闭口状态。
func NewMouthState() MouthState { return MouthState{} }

// Tick 复刻原程序 0x40cf40 的相邻语音块强度比较状态机。
//
// level 是 16-bit PCM 平均绝对振幅 0..=32768；语音停止时按约 90 ms
// 步进 2 -> 1 -> 0 平滑闭口，不随刷新率加速，也不卡在半开状态。
func (m *MouthState) Tick(seq uint64, playing bool, level uint32) (uint8, bool) {
	if !playing {
		if m.State == 0 {
			m.prevLevel = 0
			m.idleTicks = 0
			return 0, false
		}
		m.idleTicks++
		if m.idleTicks < MouthStepTicks {
			return 0, false
		}
		m.idleTicks = 0
		next := uint8(0)
		if m.State == 2 {
			next = 1
		}
		m.State = next
		if next == 0 {
			m.prevLevel = 0
		}
		return next, true
	}
	m.idleTicks = 0
	if m.lastSeq == seq {
		return 0, false
	}
	m.lastSeq = seq
	var next uint8
	if level >= MouthLevelThreshold {
		if level > m.prevLevel {
			if m.State != 0 {
				next = 2
			} else {
				next = 1
			}
		} else if m.State == 1 {
			if level < m.prevLevel>>1 {
				next = 0
			} else {
				next = 1
			}
		} else {
			next = 1
		}
	} else if m.State == 2 {
		next = 1
	} else {
		next = 0
	}
	m.prevLevel = level
	if m.State == next {
		return 0, false
	}
	m.State = next
	return next, true
}

// noFrame 是 [3]Option<usize> 里“没有这一帧”的哨兵。
const noFrame int32 = -1

// CgCharAnim 是一个 CG 角色的表情动画状态。
type CgCharAnim struct {
	Name          string
	CanonicalName string
	Eye           EyeWalker
	Mouth         MouthState
	EyeFrames     [3]int32
	MouthFrames   [3]int32
}

// HasMouth 报告是否有可用的口型帧。
func (c *CgCharAnim) HasMouth() bool {
	return c.MouthFrames[1] != noFrame || c.MouthFrames[2] != noFrame
}

// MatchesSpeaker 比较归一化后的说话人名。
func (c *CgCharAnim) MatchesSpeaker(normalizedSpeaker string) bool {
	return normalizedSpeaker != "" &&
		(c.CanonicalName == normalizedSpeaker || c.Name == normalizedSpeaker)
}

// CgAnim 是一张 CG 上所有角色的表情动画。
type CgAnim struct {
	PNG   string
	Chars []CgCharAnim
	Ticks uint64
}

func newCgCharAnim(name string, seq int) CgCharAnim {
	return CgCharAnim{
		Name:          name,
		CanonicalName: NormalizeAniActor(name),
		Eye:           NewEyeWalker(seq),
		Mouth:         NewMouthState(),
		EyeFrames:     [3]int32{noFrame, noFrame, noFrame},
		MouthFrames:   [3]int32{noFrame, noFrame, noFrame},
	}
}

// NewCgAnim 创建没有 ANI 帧信息的 CG 动画（只做眨眼与口型）。
func NewCgAnim(png string, charNames []string) *CgAnim {
	chars := make([]CgCharAnim, 0, len(charNames))
	for _, name := range charNames {
		chars = append(chars, newCgCharAnim(name, 2))
	}
	return &CgAnim{PNG: asciiLower(png), Chars: chars}
}

// CgAnimFromAni 从 ANI 帧标签建立 CG 动画；seq 是默认眨眼序列。
func CgAnimFromAni(png string, ani *format.Ani, seq int) *CgAnim {
	if ani == nil {
		return nil
	}
	defaultSeq := seq
	if defaultSeq > len(EyeSeq)-1 {
		defaultSeq = len(EyeSeq) - 1
	}
	if defaultSeq < 0 {
		defaultSeq = 0
	}
	var chars []CgCharAnim
	for idx, frame := range ani.Frames {
		rawName, part, seqOverride, ok := parseAniFrameLabel(frame.Label)
		if !ok {
			continue
		}
		pos := -1
		for i := range chars {
			if chars[i].Name == rawName {
				pos = i
				break
			}
		}
		if pos < 0 {
			sel := defaultSeq
			if seqOverride != nil {
				sel = *seqOverride
			}
			chars = append(chars, newCgCharAnim(rawName, sel))
			pos = len(chars) - 1
		}
		entry := &chars[pos]
		if seqOverride != nil {
			entry.Eye = NewEyeWalker(*seqOverride)
		}
		if eyeIdx := indexOfString(EyeWords[:], part); eyeIdx >= 0 {
			if entry.EyeFrames[eyeIdx] == noFrame {
				entry.EyeFrames[eyeIdx] = int32(idx)
			}
		} else if mouthIdx := indexOfString(MouthWords[:], part); mouthIdx >= 0 {
			if entry.MouthFrames[mouthIdx] == noFrame {
				entry.MouthFrames[mouthIdx] = int32(idx)
			}
		}
	}
	if len(chars) == 0 {
		return nil
	}
	return &CgAnim{PNG: asciiLower(png), Chars: chars}
}

func indexOfString(list []string, v string) int {
	for i, s := range list {
		if s == v {
			return i
		}
	}
	return -1
}

// Tick 推进眨眼与口型；speaker 是当前说话人，voice 是（是否播放、块序号、强度）。
func (a *CgAnim) Tick(speaker *string, playing bool, seq uint64, level uint32) {
	a.Ticks++
	for i := range a.Chars {
		c := &a.Chars[i]
		c.Eye.Tick()
		speaking := playing && speaker != nil && c.MatchesSpeaker(*speaker)
		lvl := uint32(0)
		if speaking {
			lvl = level
		}
		c.Mouth.Tick(seq, speaking, lvl)
	}
}

// MatchesVoice 在汉化脚本改写说话人名时，按语音前缀与立绘文件名 st_<name>
// （首字母相同且为有序子序列）唯一匹配。
func (a *CgAnim) MatchesVoice(voice string) bool {
	// Rust split_once(['-', '_'])：取两个分隔符里最早出现的一个。
	cut := strings.IndexAny(voice, "-_")
	if cut < 0 {
		return false
	}
	key := voice[:cut]
	png := a.PNG
	if i := strings.LastIndexAny(png, "/\\"); i >= 0 {
		png = png[i+1:]
	}
	stem := strings.TrimPrefix(png, "st_")
	if stem == png {
		return false
	}
	nameEnd := 0
	for nameEnd < len(stem) && isASCIIAlpha(stem[nameEnd]) {
		nameEnd++
	}
	name := stem[:nameEnd]
	if len(key) < 3 || len(a.Chars) != 1 || name == "" {
		return false
	}
	key = asciiLower(key)
	firstK, firstN := key[0], name[0]
	if firstK != firstN {
		return false
	}
	nb := 0
	for kb := 1; kb < len(key); kb++ {
		found := false
		for nb < len(name) {
			c := name[nb]
			nb++
			if c == key[kb] {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// parseAniFrameLabel 拆 `名字 部件` 或 `名字 部件 序列号`。
func parseAniFrameLabel(label string) (name, part string, seqOverride *int, ok bool) {
	trimmed := strings.TrimSpace(label)
	i := strings.LastIndexByte(trimmed, ' ')
	if i < 0 {
		return "", "", nil, false
	}
	head, tail := trimmed[:i], trimmed[i+1:]
	if indexOfString(EyeWords[:], tail) >= 0 || indexOfString(MouthWords[:], tail) >= 0 {
		return head, tail, nil, true
	}
	n, err := strconv.ParseUint(tail, 10, 32)
	if err != nil || n >= uint64(len(EyeSeq)) {
		return "", "", nil, false
	}
	j := strings.LastIndexByte(head, ' ')
	if j < 0 {
		return "", "", nil, false
	}
	inner, part2 := head[:j], head[j+1:]
	if indexOfString(EyeWords[:], part2) >= 0 || indexOfString(MouthWords[:], part2) >= 0 {
		sel := int(n)
		return inner, part2, &sel, true
	}
	return "", "", nil, false
}

// NormalizeAniActor 复刻原程序 0x43ad90：剥离 .ani 角色名前导小写/`$` 标记、
// 尾部 `<...>` 与空白。
func NormalizeAniActor(name string) string {
	s := name
	if len(s) > 1 {
		first := s[0]
		if (first >= 'a' && first <= 'z') || first == '$' {
			s = s[1:]
		}
	}
	if strings.HasSuffix(s, ">") {
		if pos := strings.IndexByte(s, '<'); pos >= 0 {
			s = s[:pos]
		}
	}
	return removeSpaces(s)
}

// NormalizeSpeakerName 复刻原程序 0x43b1fd：截取 `=` 前段，并剥离
// `@`/`#`/`*` 与空白。
func NormalizeSpeakerName(speaker string) string {
	head, _, _ := strings.Cut(speaker, "=")
	head = strings.Trim(head, "@#*")
	return removeSpaces(head)
}

func removeSpaces(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '　', ' ', '\t':
			return -1
		}
		return r
	}, s)
}
