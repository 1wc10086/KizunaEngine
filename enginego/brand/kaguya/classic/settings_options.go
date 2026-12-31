package classic

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/core"
)

// COLORREF 以 0x00BBGGRR 保存。默认值来自原版 env.ini 构造器：
// 未读白字、既读粉色（0xd27deb），阴影/平滑默认开启。
const (
	defaultUnreadColor uint32 = 0x00ffffff
	defaultReadColor   uint32 = 0x00d27deb
)

// 文本颜色选择按钮没有独立持久化文件，只有原版 env.ini 的 COLORREF。
// 这里提供有限的、可回退的候选色，避免依赖系统颜色对话框。
var textColorChoices = [...]uint32{
	0x00ffffff, 0x00000000, 0x00d27deb, 0x0080c8ff,
	0x00aaffaa, 0x00ffff80, 0x00ffb0b0, 0x00c0c0c0,
}

func nextTextColor(cur uint32) uint32 {
	for i, v := range textColorChoices {
		if v == cur {
			return textColorChoices[(i+1)%len(textColorChoices)]
		}
	}
	return textColorChoices[0]
}

func defaultTextColor(unread bool) uint32 {
	if unread {
		return defaultUnreadColor
	}
	return defaultReadColor
}

func normalizeCastDB(v int) int {
	if v > 0 {
		return 0
	}
	if v < -10000 {
		return -10000
	}
	return v
}

func (p *playback) setAllVoiceOld(old bool) {
	for i := range p.oldVoice {
		p.oldVoice[i] = old
	}
}

func (p *playback) setRoleVoiceOld(i int, old bool) {
	if i >= 0 && i < len(p.oldVoice) {
		p.oldVoice[i] = old
	}
}

func (s *Session) voiceRoleLabel(i int) string {
	if i < 0 || i >= len(s.voices.labels) {
		return ""
	}
	label := s.voices.labels[i]
	mark := "☐"
	if !s.panel.options.muted[label] {
		mark = "☑"
	}
	out := mark + " " + label
	if s.nativeOptions.stride >= 12 && i < len(s.panel.options.oldVoice) {
		if s.panel.options.oldVoice[i] {
			out += " 旧"
		} else {
			out += " 新"
		}
	}
	if i < len(s.panel.options.castDB) && s.panel.options.castDB[i] < 0 {
		out += fmt.Sprintf(" %d", s.panel.options.castDB[i])
	}
	return out
}

func (p *playback) cycleRoleDB(i int) {
	if i < 0 || i >= len(p.castDB) {
		return
	}
	v := p.castDB[i]
	switch {
	case v <= -10000:
		v = 0
	case v <= -1000:
		v = -10000
	default:
		v -= 100
	}
	p.castDB[i] = normalizeCastDB(v)
}

// loadRoleOptions 把角色记录的位布局和每角色音量读入播放状态。
// 12 字节记录为 [标志+旧/新 dword][旧/新 dword][音量 dword]，8 字节版没有
// 新旧字段，最后一项仍是音量。角色表紧跟三个音轨，从 28 开始。
func (s *Session) loadRoleOptions(b []byte) {
	n := len(s.voices.labels)
	s.playback.oldVoice = make([]bool, n)
	s.playback.castDB = make([]int, n)
	l := s.nativeOptions
	if l.flags == 0 || l.count != n || l.stride < 8 || n == 0 {
		return
	}
	for i := 0; i < n; i++ {
		rec := 28 + i*l.stride
		if rec+l.stride > l.flags {
			break
		}
		if l.stride >= 12 {
			if rec+8 <= len(b) {
				s.playback.oldVoice[i] = num(b[rec+4:]) != 0
			}
		}
		dbo := rec + l.stride - 4
		if dbo >= rec && dbo+4 <= len(b) {
			s.playback.castDB[i] = normalizeCastDB(num(b[dbo:]))
		}
	}
}

// mergeRoleOptions 只写发生变化的角色字段，且不覆盖同一条记录里未知的
// 高位或相邻字节。旧/新 dword 只在新旧切换实际改变时写回。
func (s *Session) mergeRoleOptions(b []byte, p playback) {
	l := s.nativeOptions
	if l.flags == 0 || l.count == 0 || l.stride < 8 {
		return
	}
	n := min(l.count, len(s.voices.labels))
	for i := 0; i < n; i++ {
		rec := 28 + i*l.stride
		if rec+l.stride > l.flags {
			break
		}
		if l.stride >= 12 && i < len(p.oldVoice) && i < len(s.oldVoice) && p.oldVoice[i] != s.oldVoice[i] && rec+8 <= len(b) {
			v := uint32(0)
			if p.oldVoice[i] {
				v = 1
			}
			le.PutUint32(b[rec+4:], v)
		}
		if i < len(p.castDB) && i < len(s.castDB) && p.castDB[i] != s.castDB[i] {
			dbo := rec + l.stride - 4
			if rec <= dbo && dbo+4 <= len(b) {
				le.PutUint32(b[dbo:], uint32(normalizeCastDB(p.castDB[i])))
			}
		}
	}
}

func (s *Session) loadLinkDisplay(b []byte) {
	o := s.linkDisplayOffset()
	if o <= 0 || o+4 > len(b) {
		return
	}
	s.noShadow = num(b[o:]) == 0
	s.smooth = num(b[o+4:]) != 0
	// 829 字节版首次省略了两个 COLORREF，p+8/p+12 分别是动画/特效开关。
	if s.length != 829 && o+16 <= len(b) {
		s.unreadColor = le.Uint32(b[o+8:])
		s.readColor = le.Uint32(b[o+12:])
	}
	if a := s.animationOffset(); a > 0 && a+4 <= len(b) {
		s.stopAnimation = num(b[a:]) == 0
	}
	if s.length == 1108 && len(b) == 1108 {
		// sub_40f940 最后写入 32 个 WORD。第二个是三选一的单选组，
		// 前面的 DWORD 属于自动存档和保留区，不可用来存两个布尔值。
		v := word(b[kateChoiceOffset:])
		s.showChoice, s.choiceInside = v > 1, v != 1
	}
}

func (s *Session) mergeLinkDisplay(b []byte, p playback) {
	o := s.linkDisplayOffset()
	if o <= 0 || o+4 > len(b) {
		return
	}
	if o+20 <= len(b) {
		if p.noShadow != s.noShadow {
			v := uint32(1)
			if p.noShadow {
				v = 0
			}
			le.PutUint32(b[o:], v)
		}
		if p.stopAnimation != s.stopAnimation && s.animationOffset() > 0 && s.animationOffset()+4 <= len(b) {
			v := uint32(1)
			if p.stopAnimation {
				v = 0
			}
			le.PutUint32(b[s.animationOffset():], v)
		}
	}
	if s.length != 829 && o+16 <= len(b) {
		if p.unreadColor != s.unreadColor {
			le.PutUint32(b[o+8:], p.unreadColor)
		}
		if p.readColor != s.readColor {
			le.PutUint32(b[o+12:], p.readColor)
		}
	}
	if s.length == 1108 && len(b) == 1108 && (p.showChoice != s.showChoice || p.choiceInside != s.choiceInside) {
		v := uint16(0xffff)
		if !p.showChoice {
			v = uint16(boolInt32(!p.choiceInside))
		}
		le.PutUint16(b[kateChoiceOffset:], v)
	}
}

// messageColor 把 env.ini 的 COLORREF 转成宿主 TextRun 使用的 0xAARRGGBB。
func (s *Session) messageColor(unread bool) uint32 {
	c := s.readColor
	if unread {
		c = s.unreadColor
	}
	r, g, b := c&0xff, (c>>8)&0xff, (c>>16)&0xff
	return 0xff000000 | r<<16 | g<<8 | b
}

// voiceLoopEnabled 供 audio.queue 决定朗读语音是否循环；LINK3 的原生
// “音声をループして再生する”与 ADV 的 repeatVoice 都应进入同一分支。
func (s *Session) voiceLoopEnabled() bool {
	return s.effectOptions.repeatVoice || s.effectOptions.loopVoice
}

// deleteForDeleteButton 为 KATEONE 的 0x400/0x403 提供安全删除。只删除
// 当前 Save 目录下符合 SAVE%04d.DAT 及其固定伴随后缀的文件，绝不碰
// env.ini、目录或任意其他名称。
func (s *Session) deleteSaveSlot(i uint32) error {
	if s.dir == "" {
		return fmt.Errorf("kaguya: save directory unavailable")
	}
	maxSlot := uint32(s.slotCount())
	if maxSlot == 0 || i >= maxSlot {
		return bad
	}
	stem := fmt.Sprintf("SAVE%04d", i+1)
	return removeSaveFamily(s.dir, stem)
}

// deleteSaveSet 还原 KATEONE 属性页 216 的两个同名「ｾｰﾌﾞﾃﾞｰﾀを削除」按钮：
//   - prefix="asave"：IDC 0x400 → sub_4202d0 / sub_4203a0，只清自动存档 1..10；
//   - prefix="qsave"：IDC 0x403 → sub_420730 / sub_4207c0，只清快存 1..10 并把游标重置为 -1。
//
// 原版 sub_420450 仅删除精确文件名 <prefix>%04d.dat / .log / .bmp（1..10），
// 不删手动档 SAVE*、不删 .sum、不递归、不跟随符号链接；DeleteFileA 找不到文件也视为正常。
// Go 侧保留逐项尽力删除并汇总非「不存在」错误，让 UI 能提示部分失败而非静默吞错。
func (s *Session) deleteSaveSet(prefix string) error {
	if s.dir == "" || (prefix != "asave" && prefix != "qsave") {
		return fmt.Errorf("kaguya: invalid save set delete scope %q", prefix)
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	want := make(map[string]bool, 30)
	for i := 1; i <= 10; i++ {
		for _, ext := range []string{".dat", ".log", ".bmp"} {
			want[fmt.Sprintf("%s%04d%s", prefix, i, ext)] = true
		}
	}
	var errs []error
	for _, e := range entries {
		if e.IsDir() || !want[strings.ToLower(e.Name())] {
			continue
		}
		path := filepath.Join(s.dir, e.Name())
		if filepath.Clean(filepath.Dir(path)) != filepath.Clean(s.dir) {
			continue
		}
		st, lerr := os.Lstat(path)
		if lerr != nil {
			if !os.IsNotExist(lerr) {
				errs = append(errs, lerr)
			}
			continue
		}
		// 只删普通文件（含符号链接本身也拒绝，避免误碰链接布局）；绝不使用 RemoveAll。
		if !st.Mode().IsRegular() {
			continue
		}
		if rerr := os.Remove(path); rerr != nil && !os.IsNotExist(rerr) {
			errs = append(errs, rerr)
		}
	}
	if len(errs) == 0 {
		if qerr := s.resetSaveCursor(prefix == "asave"); qerr != nil {
			errs = append(errs, qerr)
		}
	}
	return errors.Join(errs...)
}

// 两组删除分别对应 sub_4203a0 和 sub_4207c0。失败时保留原游标以便重试。
func (s *Session) resetSaveCursor(auto bool) error {
	if s.env == "" || s.length != 1108 {
		return nil
	}
	st, err := os.Lstat(s.env)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("kaguya: env.ini is not a regular file")
	}
	b, err := os.ReadFile(s.env)
	if err != nil {
		return err
	}
	pos, _, err := kateCursor(b, auto)
	if err != nil {
		return err
	}
	le.PutUint32(b[pos:], uint32(math.MaxUint32))
	return core.AtomicWrite(s.env, b)
}

func removeSaveFamily(dir, stem string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	allowed := []string{".DAT", ".LOG", ".BMP", ".SUM"}
	var firstErr error
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := strings.ToUpper(e.Name())
		if !strings.HasPrefix(name, stem) {
			continue
		}
		suffix := name[len(stem):]
		ok := false
		for _, ext := range allowed {
			if suffix == ext {
				ok = true
				break
			}
		}
		if !ok {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if filepath.Clean(filepath.Dir(path)) != filepath.Clean(dir) {
			continue
		}
		if st, err := os.Lstat(path); err == nil && st.IsDir() {
			continue
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
