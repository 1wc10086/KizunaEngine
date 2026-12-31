package classic

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/text/encoding/japanese"
	"kizuna/enginego/core"
)

// 偏移以存档正文为原点。Win32 解释器把这段结构放在对象的 +0x14，
// 脚本 PC 相对 [SCRIPT] 后的正文。不能把 Go 的下一条 PC 直接存进去。
type advLayout struct {
	size, pc, script, width, picture, music, mode, variables, record int
}
type nativeStore struct {
	linkSave    linkLayout
	wflSlots    bool
	rpgNative   *rpgNativeSpec
	rpgContFile string
	rpgContPC   int
	rpgContPending, expeditionClearMap bool
	dir         string
	layout      advLayout
	extraLayers [16]string
}

func (s *Session) initStore(root string) {
	s.dir = root
	a := s.arcs["scr"]
	if a == nil {
		s.initLink(root)
		return
	}
	if s.initRPGNative(root) {
		return
	}
	switch {
	case s.wflLayout().size != 0:
		s.layout = s.wflLayout()
		s.wflSlots = true
		s.dir = s.wflSaveDirectory(root)
	case s.plain && a.Has("day_01.scr"):
		s.layout = advLayout{0x444, 4, 0x28, 16, 0x38, 0xa8, 0x120, 0x124, 0}
	case a.Has("buss.scr"):
		s.layout = advLayout{0x474, 8, 0x50, 16, 0x60, 0xd0, 0x14c, 0x154, 8}
	case a.Has("test_bg.scr") && a.Has("start.scr"):
		s.layout = advLayout{0x488, 8, 0x34, 16, 0x74, 0, 0x15c, 0x168, 8}
	case a.Has("yuuop01.scr") && s.info.Version == "Kaguya LIN2":
		s.layout = advLayout{0x20b0, 16, 0x70, 16, 0x80, 0xf0, 0x16c, 0x170, 8}
	case a.Has("chk_day.scr"):
		s.layout = advLayout{0x2124, 16, 0xc4, 16, 0xd4, 0x154, 0x1e0, 0x1e4, 8}
	case a.Has("day_chk.scr") || a.Has("day_check.scr") && s.arcs["parts"] == nil:
		s.layout = advLayout{0x2ca8, 16, 0xc4, 260, 0x1c8, 0x9e8, 0xd60, 0xd68, 28}
	case a.Has("ev_asa14.scr") || a.Has("yuuop01.scr") && s.info.Version == "Kaguya WFL1":
		s.layout = advLayout{0x2cd4, 16, 0xf0, 260, 0x1f4, 0xa14, 0xd8c, 0xd94, 28}
	case a.Has("c001.scr") && a.Has("init.scr"):
		s.layout = advLayout{0x2de0, 16, 0xfc, 260, 0x200, 0xa20, 0xe98, 0xea0, 28}
	}
	if dir := core.FindChildDirectory(root, "Save"); dir != "" {
		s.dir = dir
	}
}

const advSignature = "\x83f\x81[\x83^\x82\xf0\x89\xfc\x91\xa2\x82\xb7\x82\xe9\x82\xc6\x8c\xeb\x93\xae\x8d\xec\x82\xb5\x82\xdc\x82\xb7\x81B\x00"
const historyLimit = 8 << 20

func (l advLayout) decode(b []byte) ([]byte, []byte, error) {
	return l.decodeFrames(b, nil)
}

func (l advLayout) decodeFrames(b []byte, frames *[]byte) ([]byte, []byte, error) {
	if l.size == 0 {
		return nil, nil, noSave
	}
	if l.record == 0 {
		if len(b) != 4+l.size || string(b[:4]) != "DATA" {
			return nil, nil, bad
		}
		return b[4:], nil, nil
	}
	if len(b) < 37+l.size || string(b[:33]) != advSignature {
		return nil, nil, bad
	}
	p := b[37 : 37+l.size]
	// 原版在签名后写入一个 DWORD，但序列化每个字节只使用其低位。
	for i := range p {
		p[i] ^= b[33]
	}
	n := num(p)
	log := b[37+l.size:]
	if l.hasCallTable() {
		if len(log) < 4 {
			return nil, nil, bad
		}
		count := num(log)
		if count < 0 || count > 64 || len(log)-4 < count*wflFrameSize {
			return nil, nil, bad
		}
		end := 4 + count*wflFrameSize
		if frames != nil {
			*frames = log[4:end]
		}
		log = log[end:]
	}
	if n < 0 || len(log) > historyLimit || len(log)%l.record != 0 || n > len(log)/l.record {
		return nil, nil, bad
	}
	return p, log[:n*l.record], nil
}

func (l advLayout) encode(p, log []byte) []byte {
	var frames []byte
	if l.hasCallTable() {
		frames = make([]byte, 4)
	}
	return l.encodeFrames(p, frames, log)
}

func (l advLayout) encodeFrames(p, frames, log []byte) []byte {
	if l.record == 0 {
		return append([]byte("DATA"), p...)
	}
	out := make([]byte, 37+len(p)+len(frames)+len(log))
	copy(out, advSignature)
	le.PutUint32(out[33:], rand.Uint32()&0x7fff)
	for i, v := range p {
		out[37+i] = v ^ out[33]
	}
	copy(out[37+len(p):], frames)
	copy(out[37+len(p)+len(frames):], log)
	return out
}

func (s *Session) logLine(d []byte, voice string) {
	n := s.layout.record
	if n == 0 {
		return
	}
	if len(s.history)+2*n > historyLimit {
		s.history = bytes.Clone(s.history[len(s.history)/2/n*n:])
	}
	off := len(s.history)
	if n == 8 {
		if num(d) >= 0 {
			s.history = append(s.history, d[:4]...)
			s.history = append(s.history, 1, 0, 0, 0)
		}
		s.history = append(s.history, d[4:8]...)
		s.history = append(s.history, 1, 0, 0, 0)
	} else {
		s.history = append(s.history, make([]byte, n)...)
		copy(s.history[off:], d[:8])
		le.PutUint32(s.history[off+8:], 1)
		if voice != "" {
			_ = putName(s.history[off+12:], voice)
		}
	}
}

func putName(dst []byte, name string) error {
	b, err := japanese.ShiftJIS.NewEncoder().Bytes([]byte(name))
	if err != nil || len(b) >= len(dst) {
		return fmt.Errorf("kaguya: invalid ADV resource name %q", name)
	}
	clear(dst)
	copy(dst, b)
	return nil
}

func (s *Session) slotPath(i uint32) string {
	name := fmt.Sprintf("SAVE%04d.DAT", i+1)
	if s.linkSave.ver3() {
		name = strings.ToLower(name)
	}
	if s.hasSlotBanks() {
		// 原版读档窗口的页下标 3/4 分别构造 sub_419160 与 sub_420340。
		// 两组文件都从 0001 起算，摘要、缩略图和读档必须使用同一个编号。
		switch {
		case i >= kateAutoBase:
			name = fmt.Sprintf("asave%04d.dat", i-kateAutoBase+1)
		case i >= kateQuickBase:
			name = fmt.Sprintf("qsave%04d.dat", i-kateQuickBase+1)
		default:
			name = strings.ToLower(name)
		}
	}
	return s.nativePath(name)
}
func (s *Session) nativePath(name string) string {
	path := filepath.Join(s.dir, name)
	if core.FileExists(path) {
		return path
	}
	entries, _ := os.ReadDir(s.dir)
	for _, e := range entries {
		if strings.EqualFold(e.Name(), name) {
			return filepath.Join(s.dir, e.Name())
		}
	}
	return path
}
func (s *Session) readNative(path string) ([]byte, []byte, error) {
	return s.readNativeFrames(path, nil)
}
func (s *Session) readNativeFrames(path string, frames *[]byte) ([]byte, []byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, historyLimit+0x4000+64*wflFrameSize+4))
	if err != nil {
		return nil, nil, err
	}
	p, log, err := s.layout.decodeFrames(b, frames)
	if err != nil {
		return nil, nil, err
	}
	name := s.layout.file(p)
	if !s.arcs["scr"].Has(name) {
		return nil, nil, fmt.Errorf("kaguya: unknown ADV save script %q", name)
	}
	return p, log, nil
}
func (l advLayout) file(p []byte) string {
	return strings.TrimSuffix(strings.ToLower(plain(p[l.script:l.picture])), ".scr") + ".scr"
}
func (l advLayout) stamp(p []byte) string {
	d := p[l.pc-4:]
	prefix := ""
	if l.pc == 16 {
		prefix = fmt.Sprintf("%04d-", word(p[4:]))
		d = p[6:]
	}
	return fmt.Sprintf("%s%02d-%02d %02d:%02d", prefix, d[0], d[1], d[2], d[3])
}
func (s *Session) Slots() []core.Slot {
	if s.rpgNative != nil {
		return s.rpgSlots()
	}
	if s.layout.size == 0 && s.linkSave == 0 {
		return nil
	}
	var out []core.Slot
	files, _ := os.ReadDir(s.dir)
	for _, e := range files {
		var slot uint32
		name := strings.ToUpper(e.Name())
		base, limit := uint32(0), uint32(s.slotCount())
		if s.hasSlotBanks() {
			limit = kateQuickBase
			switch {
			case strings.HasPrefix(name, "QSAVE"):
				name, base, limit = name[1:], kateQuickBase, 10
			case strings.HasPrefix(name, "ASAVE"):
				name, base, limit = name[1:], kateAutoBase, 10
			}
		}
		if len(name) != 12 || !strings.HasSuffix(name, ".DAT") {
			continue
		}
		if _, err := fmt.Sscanf(name, "SAVE%04d.DAT", &slot); err != nil || slot == 0 || slot > limit {
			continue
		}
		slot += base
		if s.linkSave != 0 {
			if v, err := s.readLink(filepath.Join(s.dir, e.Name())); err == nil {
				if st, err := e.Info(); err == nil {
					out = append(out, core.Slot{Index: slot - 1, Exists: true, Title: v.file, SavedAt: st.ModTime().Format("2006-01-02 15:04")})
				}
			}
			continue
		}
		if p, _, err := s.readNative(filepath.Join(s.dir, e.Name())); err == nil {
			out = append(out, core.Slot{Index: slot - 1, Exists: true, Title: s.layout.file(p), SavedAt: s.layout.stamp(p)})
		}
	}
	return out
}
func (s *Session) slotCount() int {
	if s.rpgNative != nil {
		return s.rpgNative.slots
	}
	return s.slotSpec().count
}

func (s *Session) Save(i uint32, _ string) (err error) {
	// 同步存档与缩略图生成期间没有可见帧提交；补偿动画时钟与唤醒期限，
	// 防止磁盘 I/O 耗时在保存后引起相位跳变。零起点轨道不受影响。
	defer func(start time.Time) {
		pause := s.clockNow().Sub(start)
		if pause <= 0 || err != nil {
			return
		}
		for k := range s.layers {
			if l := &s.layers[k]; l.animation != nil && !l.start.IsZero() {
				l.start = l.start.Add(pause)
			}
		}
		if !s.next.IsZero() {
			s.next = s.next.Add(pause)
		}
	}(s.clockNow())
	if s.parent != nil || s.train != nil {
		return noSave
	}
	if s.railway2Active() {
		return noSave
	}
	if s.rpgNative != nil {
		if i >= uint32(s.rpgNative.slots) {
			return bad
		}
		if err := s.flushProgress(); err != nil {
			return err
		}
		return s.writeRPGFile(s.slotPath(i))
	}
	if err := s.flushProgress(); err != nil {
		return err
	}
	if s.linkSave != 0 {
		if i >= uint32(s.slotCount()) || s.hasSlotBanks() && i >= kateQuickBase {
			return bad
		}
		return s.saveLink(s.slotPath(i), nil)
	}
	l := s.layout
	if l.size == 0 {
		return noSave
	}
	if i >= uint32(s.slotCount()) || s.step != core.StepAwaitInput || len(s.stack) > 0 && !l.hasCallTable() {
		return errors.New("kaguya: save at an ADV dialogue line")
	}
	if err := s.advResumeError(); err != nil {
		return err
	}
	return s.saveADV(s.slotPath(i))
}
func (s *Session) saveADV(path string) error {
	l := s.layout
	if l.size == 0 {
		return noSave
	}
	if err := s.advResumeError(); err != nil {
		return err
	}
	// 未识别的原版存档不能用空白结构覆盖。
	if _, _, err := s.readNative(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	p := make([]byte, l.size)
	copy(p, s.original)
	s.teacherSnapshot(p, true)
	s.cafeSnapshot(p, true)
	now := time.Now()
	date := l.pc - 4
	if l.pc == 16 {
		le.PutUint16(p[4:], uint16(now.Year()))
		date = 6
	}
	if date < 0 || date+4 > len(p) {
		return bad
	}
	copy(p[date:date+4], []byte{byte(now.Month()), byte(now.Day()), byte(now.Hour()), byte(now.Minute())})
	if l.record > 0 {
		le.PutUint32(p, uint32(max(0, len(s.history)/l.record-1)))
	}
	le.PutUint32(p[l.pc:], uint32(s.resume-12))
	clear(p[l.pc+4 : l.pc+8])
	if l.record != 0 {
		le.PutUint32(p[l.pc+8:], uint32(s.resume-12))
	}
	if err := putName(p[l.script:l.picture], strings.TrimSuffix(s.file, ".scr")); err != nil {
		return err
	}
	for j, slot := range l.layerSlots() {
		o := l.pictureOffset(j)
		if o < 0 || o+l.width > len(p) || o+l.width > l.layerRegionEnd() {
			return bad
		}
		name := s.extraLayers[slot]
		if idx := advStageLayerIndex(slot); idx >= 0 {
			name = s.layers[idx].name
		}
		// WFL 的读档函数按背景、事件图的顺序二选一，不能让旧背景遮住事件图。
		if s.wflSlots && slot == 0 && s.layers[1].name != "" {
			name = ""
		}
		if err := putName(p[o:o+l.width], name); err != nil {
			return err
		}
	}
	if l.music != 0 {
		if l.music+l.width > len(p) {
			return bad
		}
		if err := putName(p[l.music:l.music+l.width], s.bgm); err != nil {
			return err
		}
	}
	mode := uint32(1)
	if s.stageColor == 0xff000000 {
		mode = 0
	} else if s.stageColor == 0xffffffff {
		mode = 2
	}
	le.PutUint32(p[l.mode:], mode)
	s.wflTones(p, true)
	for j := 0; j < l.registerCount(); j++ {
		le.PutUint32(p[l.variables+j*4:], uint32(s.vars[j]))
	}
	if s.dir != "" {
		if err := os.MkdirAll(s.dir, 0755); err != nil {
			return err
		}
	}
	frames, err := s.saveFrames()
	if err != nil {
		return err
	}
	encoded := l.encodeFrames(p, frames, s.history)
	paths := []string{companion(path, ".SUM"), path}
	contents := [][]byte{advSummaryBytes(s), encoded}
	return writeSlotGroup(paths, contents)
}

func (s *Session) newRestore() Session {
	t := Session{requestSerial: s.requestSerial, profile: s.profile, assets: s.assets, nativeStore: s.nativeStore, ui: s.ui, opening: s.opening, entry: s.entry, info: s.info, title: s.title, skip: s.skip, clock: s.clock}
	t.Start(0)
	t.sceneMode = s.sceneMode
	t.movie = ""
	t.step = core.StepContinue
	t.auto, t.skip = s.auto, s.skip
	return t
}
func (s *Session) Load(i uint32) (core.Step, error) {
	if s.parent != nil {
		return s.step, noSave
	}
	if s.rpgNative != nil {
		if i >= uint32(s.rpgNative.slots) {
			return s.step, bad
		}
		return s.loadRPG(s.slotPath(i))
	}
	if s.linkSave != 0 {
		if i >= uint32(s.slotCount()) {
			return s.step, bad
		}
		return s.loadLink(s.slotPath(i))
	}
	l := s.layout
	if l.size == 0 {
		return s.step, noSave
	}
	if i >= uint32(s.slotCount()) {
		return s.step, bad
	}
	return s.loadADV(s.slotPath(i))
}
func (s *Session) loadADV(path string) (core.Step, error) {
	l := s.layout
	var frames []byte
	p, log, err := s.readNativeFrames(path, &frames)
	if err != nil {
		return s.step, err
	}
	// 在独立的 VM 状态中解析并恢复当前行。损坏的 PC 不能使正在玩的场景消失。
	t := s.newRestore()
	if err = t.restoreFrames(frames); err != nil {
		return s.step, err
	}
	if err = t.enter(l.file(p), false); err != nil {
		return s.step, err
	}
	pc := num(p[l.pc:])
	if num(p[l.pc+4:]) != 0 {
		if l.record == 0 {
			pc = num(p[l.pc+4:])
		} else {
			pc = num(p[l.pc+8:])
		}
	}
	if pc < 0 || pc+12 > len(t.code)-4 {
		return s.step, bad
	}
	t.pc = pc + 12
	if t.advBoundary(t.pc) != nil {
		return s.step, bad
	}
	t.teacherSnapshot(p, false)
	t.cafeSnapshot(p, false)
	if t.code[t.pc] != 0x13 && t.code[t.pc] != 9 {
		return s.step, bad
	}
	for j := 0; j < l.registerCount(); j++ {
		if v := num(p[l.variables+4*j:]); v != 0 {
			t.vars[j] = int32(v)
		}
	}
	t.extraLayers = [16]string{}
	for j, slot := range l.layerSlots() {
		o := l.pictureOffset(j)
		if o < 0 || o+l.width > len(p) {
			return s.step, bad
		}
		v := plain(p[o : o+l.width])
		t.extraLayers[slot] = v
		if v != "" && advStageLayerIndex(slot) >= 0 {
			t.setADVLayer(slot, v)
		}
	}
	// 所有原版布局都保存三态后台模式：0/2 直接清成纯色，1 使用图层记录。
	if l.mode != 0 {
		switch num(p[l.mode:]) {
		case 0:
			t.clearADVScene(0xff000000)
		case 2:
			t.clearADVScene(0xffffffff)
		}
	}
	t.wflTones(p, false)
	t.original = p
	t.history = bytes.Clone(log)
	if s.voice {
		t.voice = true
		t.queue(4, "")
	}
	if s.bgm != "" {
		t.bgm = s.bgm
		t.queue(3, "")
	}
	if l.music != 0 {
		if v := plain(p[l.music : l.music+l.width]); v != "" {
			t.queue(0, v)
		}
	}
	st, err := t.Run(1024)
	if err != nil {
		return s.step, err
	}
	if st != core.StepAwaitInput && st != core.StepAwaitChoice {
		return s.step, bad
	}
	t.history = dropReplayedHistory(t.history, log, l.record)
	t.syncReview()
	ensureReviewCurrent(&t, reviewLine{t.line.Speaker, t.line.Text, t.clip})
	*s = t
	return s.step, nil
}
