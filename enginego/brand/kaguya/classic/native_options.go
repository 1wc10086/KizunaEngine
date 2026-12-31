package classic

import (
	"bytes"
	"fmt"
	"os"

	"kizuna/enginego/core"
)

// LINK3 在三个音轨之后按角色序列化，再写消息设置。ADV 则直接写出
// 固定长度结构体，且版本间存在字段插入。偏移为零代表该版无此映射。
// 只更新原生设置窗口实际使用的字段，绝不借用填充区存放宿主选项。
type optionLayout struct {
	flags, wait, level          int
	stride, count               int
	unread, continuation, voice int
	on, db                      [3]int
}

func linkOptions(size int) optionLayout {
	var l optionLayout
	switch size {
	case 418:
		l.stride, l.count, l.level = 12, 7, 166
	case 807:
		l.stride, l.count, l.level = 12, 8, 178
	case 1108, 1208, 2330:
		l.stride, l.count = 12, 5
	case 829:
		l.stride, l.count = 8, 6
	case 722:
		l.stride, l.count = 8, 7
	default:
		return l
	}
	l.flags = 28 + l.stride*l.count + 4
	l.wait = l.flags + 4
	l.on = [3]int{4, 12, 20}
	l.db = [3]int{8, 16, 24}
	return l
}

func advOptions(id uint32) optionLayout {
	l := optionLayout{wait: 80, unread: 44, continuation: 52, on: [3]int{16, 24, 20}, db: [3]int{64, 72, 68}}
	switch id {
	case 0x4a6634, 0x4867ec:
		return commonWFL2Options
	case 0x4e35f8, 0x516848, 0x52d188, 0x530dc0, 0x5324a8, 0x534ec4:
		return commonWFL12Options
	case 0x49c158, 0x4a8790, 0x4a9618:
	case 0x42da48:
		return optionLayout{unread: 36, on: [3]int{12, 20, 16}, db: [3]int{44, 52, 48}}
	case 0x46c0a0:
		l.wait, l.unread, l.continuation = 64, 40, 0
		l.db = [3]int{48, 56, 52}
	case 0x4a43b8, 0x49aa80:
		l.wait, l.unread, l.continuation, l.voice = 88, 48, 56, 116
		l.on = [3]int{20, 28, 24}
		l.db = [3]int{72, 80, 76}
		if id == 0x49aa80 {
			for _, p := range []*int{&l.wait, &l.unread, &l.continuation, &l.voice, &l.on[0], &l.on[1], &l.on[2], &l.db[0], &l.db[1], &l.db[2]} {
				*p += 4
			}
		}
	default:
		return optionLayout{}
	}
	return l
}

// 文速的位置与自动翻页等待独立。ADV02/03 的首项就是文速，
// 因而不能用 0 作“字段不存在”的哨兵。
func (s *Session) textRateOffset() int {
	if s.nativeOptions.flags > 0 {
		return s.nativeOptions.flags - 4
	}
	switch s.layout.size {
	case 0x444:
		return 0x2bc
	case 0x474, 0x488:
		return 0
	}
	if s.wflSpec != nil {
		return s.wflSpec.textRate
	}
	if s.book != nil {
		switch s.book.cg {
		case 0x42da48:
			return 0
		case 0x49c158, 0x46c0a0, 0x4a8790, 0x4a43b8, 0x49aa80, 0x4a9618:
			return 4
		}
	}
	return -1
}

// 新版 LINK 按姓名、文字阴影、平滑、双色、动画、特效的顺序序列化。
// 722 字节版没有姓名字段，不能直接使用内存对象的成员偏移。
func (s *Session) linkDisplayOffset() int {
	l := s.nativeOptions
	if l.flags == 0 {
		return 0
	}
	switch s.length {
	case 418, 807, 1108, 1208, 2330:
		return l.wait + 14
	case 722, 829:
		return l.wait + 4
	}
	return 0
}

// 829 字节版的 sub_407410 直接读 4af038/3c/40，显示设置在
// 4af030 开始，省略了两个颜色字段。后期版本才在两项颜色之后写动画。
func (s *Session) animationOffset() int {
	if s.length == 829 {
		return 96
	}
	return s.linkDisplayOffset() + 16
}

func (s *Session) loadOptions(root string) {
	b := s.prepareEnvironment(root)
	if b == nil {
		return
	}
	s.effectFields(b, &s.effectOptions)
	s.loadRoleOptions(b)
	l := s.nativeOptions
	if bank := s.voices.adv; bank.offset > 0 && bank.offset <= len(b)-4 {
		flags := le.Uint32(b[bank.offset:])
		for name, mask := range bank.masks {
			s.muted[name] = flags&mask == 0
		}
	}
	if off := s.textRateOffset(); off >= 0 && off <= len(b)-4 {
		s.textRate = max(0, min(4, num(b[off:])))
	}
	for i, off := range l.on {
		if off != 0 {
			s.disabled[i] = num(b[off:]) == 0
		}
		if l.db[i] == 0 {
			continue
		}
		if v := num(b[l.db[i]:]); v >= -10000 && v <= 0 {
			s.db[i] = v
		}
	}
	if v := num(b[l.wait:]); l.wait > 0 && v >= 0 && v <= 4 {
		s.speed = 100 - v*25
	}
	if l.level > 0 {
		if v := word(b[l.level:]); v <= 2 {
			s.difficulty = v
		}
	}
	if l.flags != 0 {
		bits := b[l.flags]
		s.muteSkipVoice = bits&2 != 0
		s.hideDuringVoice = bits&0x10 != 0
		s.muteSkipSE = bits&0x20 != 0
		s.loopVoice = bits&0x40 != 0
		s.loadLinkDisplay(b)
		s.readOnly = bits&1 != 0
		s.stopAtChoice = bits&8 == 0
		s.keepVoice = bits&4 == 0
		if l.count == len(s.voices.labels) {
			for i, name := range s.voices.labels {
				s.muted[name] = b[28+i*l.stride]&1 == 0
			}
		}
	} else {
		if l.unread != 0 {
			s.readOnly = num(b[l.unread:]) == 0
		}
		if l.continuation != 0 {
			s.stopAtChoice = num(b[l.continuation:]) == 0
		}
		if l.voice != 0 {
			s.keepVoice = num(b[l.voice:]) == 1
		}
	}
}

func (s *Session) mergeOptions(b []byte, m mixer, p playback) {
	l := s.nativeOptions
	s.mergeADVVoices(b, p)
	s.effectFields(b, &p.effectOptions)
	s.mergeRoleOptions(b, p)
	if l.flags > 0 {
		s.mergeLinkDisplay(b, p)
	}
	if off := s.textRateOffset(); p.textRate != s.textRate && off >= 0 && off <= len(b)-4 {
		le.PutUint32(b[off:], uint32(p.textRate))
	}
	put := func(off, v int) {
		if off > 0 {
			le.PutUint32(b[off:], uint32(v))
		}
	}
	toggle := func(off int, v bool) {
		if v {
			put(off, 1)
		} else {
			put(off, 0)
		}
	}
	bit := func(off int, mask byte, v bool) {
		if v {
			b[off] |= mask
		} else {
			b[off] &^= mask
		}
	}
	for i := range 3 {
		if m.disabled[i] != s.disabled[i] {
			toggle(l.on[i], !m.disabled[i])
		}
		if m.db[i] != s.db[i] {
			put(l.db[i], m.db[i])
		}
	}
	if p.speed != s.speed {
		put(l.wait, (100-p.speed+12)/25)
	}
	if l.level > 0 && p.difficulty != s.difficulty {
		le.PutUint16(b[l.level:], uint16(p.difficulty))
	}
	if l.flags > 0 {
		if p.hideDuringVoice != s.hideDuringVoice {
			bit(l.flags, 0x10, p.hideDuringVoice)
		}
		if p.muteSkipVoice != s.muteSkipVoice {
			bit(l.flags, 2, p.muteSkipVoice)
		}
		if p.muteSkipSE != s.muteSkipSE {
			bit(l.flags, 0x20, p.muteSkipSE)
		}
		if p.loopVoice != s.loopVoice {
			bit(l.flags, 0x40, p.loopVoice)
		}
		if p.readOnly != s.readOnly {
			bit(l.flags, 1, p.readOnly)
		}
		if p.stopAtChoice != s.stopAtChoice {
			bit(l.flags, 8, !p.stopAtChoice)
		}
		if p.keepVoice != s.keepVoice {
			bit(l.flags, 4, !p.keepVoice)
		}
		if l.count == len(s.voices.labels) {
			for j, name := range s.voices.labels {
				if s.muted[name] != p.muted[name] {
					bit(28+j*l.stride, 1, !p.muted[name])
				}
			}
		}
	} else {
		if p.readOnly != s.readOnly {
			toggle(l.unread, !p.readOnly)
		}
		if p.stopAtChoice != s.stopAtChoice {
			toggle(l.continuation, !p.stopAtChoice)
		}
		if p.keepVoice != s.keepVoice {
			toggle(l.voice, p.keepVoice)
		}
	}
}

// 一次“適用”只做一次原子替换。重读磁盘后按差异合并，防止把打开设置页
// 之后新解锁的 CG 或回想覆盖掉。写失败时不改变运行中的音量和播放选项。
func (s *Session) applyOptions(m mixer, p playback) error {
	if len(s.blankEnv) > 0 {
		next := bytes.Clone(s.blankEnv)
		s.mergeOptions(next, m, p)
		if err := s.createEnvironment(next); err != nil {
			return err
		}
	} else if s.env != "" && s.nativeOptions != (optionLayout{}) {
		st, err := os.Lstat(s.env)
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() || st.Size() != int64(s.length) {
			return fmt.Errorf("kaguya: env.ini changed size or type")
		}
		b, err := os.ReadFile(s.env)
		if err != nil {
			return err
		}
		if len(b) != s.length {
			return bad
		}
		next := bytes.Clone(b)
		s.mergeOptions(next, m, p)
		if !bytes.Equal(b, next) {
			if err := core.AtomicWrite(s.env, next); err != nil {
				return err
			}
		}
	}
	if err := s.storeDisplay(p); err != nil {
		return err
	}
	if err := s.storeWFLPreferences(m, p); err != nil { return err }
	changedMute := m.disabled[1] != s.disabled[1]
	s.applyMixer(m)
	if s.stopAnimation != p.stopAnimation {
		s.stageChanged = true
		s.dirty = true
	}
	changedLoop := p.loopSE != s.loopSE || changedMute
	s.playback = p
	if !p.hideDuringVoice {
		s.revealVoiceWindow()
	}
	if changedLoop && s.loopEffect != "" {
		s.setLoopEffect(s.loopEffect)
	}
	// 角色音量或角色静音变化时立即作用于正在播放的语音（channel 0x2000），
	// 不必等下一句台词才生效；设为 -10000 或勾选静音则停掉当前语音。
	if s.voiceLabel != "" || s.clip != "" {
		label := s.voiceLabel
		if label == "" {
			label = s.voiceName
		}
		if vg := s.voiceGain(label); vg > 0 {
			s.sounds = append(s.sounds, sound{kind: 7, ch: 0x2000, vol: vg})
		} else {
			s.queue(4, "")
		}
	}
	return nil
}
