package classic

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/text/encoding/japanese"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

// LINK3 有三种序列化器。旧版 CString 写入长度及末尾 NUL，
// SCR-Ver2 通过流运算符写 NUL 结尾的字符串，并将脚本名提前。
type linkLayout int

const (
	link400 linkLayout = 1 + iota
	link512
	linkStream
	linkVer3Line
	linkVer3History
)

func (l linkLayout) ver3() bool {
	return l == linkVer3Line || l == linkVer3History
}

func (l linkLayout) streamNames() bool {
	return l == linkStream || l.ver3()
}

type linkSnapshot struct {
	regs    map[int]int32
	pc      int
	file    string
	line    [8]byte
	names   []string
	history []byte
}

func (s *Session) initLink(root string) {
	switch {
	case s.records != nil && s.vfs.HasEntry("scr.arc", "汁ゲージスタート.scr"):
		s.linkSave = linkVer3Line
	case s.records != nil && s.vfs.HasEntry("vrm.arc", "作戦選択ベース.bmp"):
		s.linkSave = linkVer3History
	case s.vfs.HasEntry("scr.arc", "授業チェック.scr"):
		s.linkSave = linkStream
	case s.vfs.HasEntry("scr.arc", "date.scr") || s.vfs.HasEntry("vrm.arc", "cg000玲子s.bmp"):
		s.linkSave = link400
	case s.vfs.HasEntry("scr.arc", "map_jump.scr") || s.vfs.HasEntry("scr.arc", "診察イベント.scr") || s.vfs.HasEntry("scr.arc", "朝イベント.scr"):
		s.linkSave = link512
	default:
		return
	}
	s.dir = core.FindChildDirectory(root, "Save")
	if s.dir == "" {
		s.dir = filepath.Join(root, "Save")
	}
}

func (l linkLayout) limits() (int, int) {
	if l == link400 {
		return 400, 3
	}
	if l.streamNames() {
		return 512, 2
	}
	return 512, 1
}

func (l linkLayout) pack(v linkSnapshot) ([]byte, error) {
	count, names := l.limits()
	p := make([]byte, count*4)
	for i, value := range v.regs {
		if i < 0 || i >= count {
			if value != 0 {
				return nil, bad
			}
			continue
		}
		le.PutUint32(p[4*i:], uint32(value))
	}
	write := func(name string) error {
		b, err := japanese.ShiftJIS.NewEncoder().Bytes([]byte(name))
		if err != nil || len(b) > 4095 || bytes.IndexByte(b, 0) >= 0 {
			return bad
		}
		if !l.streamNames() {
			p = le.AppendUint16(p, uint16(len(b)))
		}
		p = append(p, b...)
		p = append(p, 0)
		return nil
	}
	if l.streamNames() {
		if err := write(v.file); err != nil {
			return nil, err
		}
		p = le.AppendUint32(p, uint32(v.pc))
	}
	// Ver3 用一个命令号取代原来的两个文本偏移。v01 又把它扩展成
	// 命令号向量，最后一项就是当前行，读档不能重复压入。
	switch l {
	case linkVer3Line:
		p = append(p, v.line[:4]...)
	case linkVer3History:
		if len(v.history) < 4 || len(v.history)%4 != 0 || len(v.history) > historyLimit {
			return nil, bad
		}
		p = le.AppendUint32(p, uint32(len(v.history)/4))
		p = append(p, v.history...)
	default:
		p = append(p, v.line[:]...)
	}
	for i := 0; i < names; i++ {
		if err := write(at(v.names, i)); err != nil {
			return nil, err
		}
	}
	if !l.streamNames() {
		if err := write(v.file); err != nil {
			return nil, err
		}
		p = le.AppendUint32(p, uint32(v.pc))
	}
	b := make([]byte, 41)
	copy(b, advSignature)
	le.PutUint32(b[33:], rand.Uint32()&0x7fff)
	le.PutUint32(b[37:], uint32(len(p)))
	for i := range p {
		p[i] ^= b[33]
	}
	return append(b, p...), nil
}

func (l linkLayout) unpack(b []byte) (linkSnapshot, error) {
	var v linkSnapshot
	count, names := l.limits()
	if len(b) < 41+4*count+12 || len(b) > l.byteLimit() || string(b[:33]) != advSignature || num(b[37:]) != len(b)-41 {
		return v, bad
	}
	p := b[41:]
	for i := range p {
		p[i] ^= b[33]
	}
	v.regs = make(map[int]int32)
	for i := 0; i < count; i++ {
		if n := num(p); n != 0 {
			v.regs[i] = int32(n)
		}
		p = p[4:]
	}
	str := func() (string, error) {
		n := bytes.IndexByte(p, 0)
		if !l.streamNames() {
			if len(p) < 2 {
				return "", bad
			}
			n = word(p)
			p = p[2:]
		}
		if n < 0 || n > 4095 || n >= len(p) || p[n] != 0 || bytes.IndexByte(p[:n], 0) >= 0 {
			return "", bad
		}
		name := plain(p[:n])
		p = p[n+1:]
		return name, nil
	}
	readPC := func() error {
		name, err := str()
		if err != nil || name == "" || len(p) < 4 {
			return bad
		}
		v.file = strings.ToLower(name)
		v.pc = num(p)
		p = p[4:]
		if !strings.HasSuffix(v.file, ".scr") || strings.ContainsAny(v.file, "/\\") || v.pc < 14 {
			return bad
		}
		return nil
	}
	if l.streamNames() {
		if err := readPC(); err != nil {
			return v, err
		}
	}
	if len(p) < 4 {
		return v, bad
	}
	switch l {
	case linkVer3History:
		count := num(p)
		p = p[4:]
		if count < 1 || count > historyLimit/4 || count > len(p)/4 {
			return v, bad
		}
		v.history, p = p[:count*4:count*4], p[count*4:]
		copy(v.line[:4], v.history[len(v.history)-4:])
	case linkVer3Line:
		copy(v.line[:4], p[:4])
		p = p[4:]
	default:
		if len(p) < 8 {
			return v, bad
		}
		copy(v.line[:], p[:8])
		p = p[8:]
	}
	for i := 0; i < names; i++ {
		name, err := str()
		if err != nil {
			return v, err
		}
		v.names = append(v.names, name)
	}
	if !l.streamNames() {
		if err := readPC(); err != nil {
			return v, err
		}
	}
	if len(p) != 0 {
		return v, bad
	}
	return v, nil
}

func (l linkLayout) byteLimit() int {
	if l == linkVer3History {
		return historyLimit + 65536
	}
	return 65536
}

func (s *Session) readLink(path string) (linkSnapshot, error) {
	var v linkSnapshot
	st, err := os.Stat(path)
	if err != nil {
		return v, err
	}
	if st.Size() > int64(s.linkSave.byteLimit()) || !st.Mode().IsRegular() {
		return v, bad
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return v, err
	}
	v, err = s.linkSave.unpack(b)
	if err != nil || !s.vfs.HasEntry("scr.arc", v.file) {
		return v, bad
	}
	return v, nil
}

func (s *Session) linkLog(d []byte) {
	if s.linkSave == 0 {
		return
	}
	// LOG 的第一个流是文本行偏移表，第二个流是 Windows 换行的 Shift-JIS 文本。
	if len(s.logText) > historyLimit || len(s.logIndex) > historyLimit {
		s.logText = nil
		s.logIndex = nil
	}
	add := func(line string) {
		b, err := japanese.ShiftJIS.NewEncoder().Bytes([]byte(line))
		if err != nil {
			return
		}
		s.logIndex = le.AppendUint32(s.logIndex, uint32(len(s.logText)))
		s.logText = append(s.logText, b...)
		s.logText = append(s.logText, 13, 10)
	}
	// Ver3 从 message.dat 取语音名。d[10:] 在这里是消息编号高位，
	// 只有更早的 LINK 才把它用作语音资源下标。
	if s.linkSave == linkVer3Line {
		add("V " + s.clip)
	} else {
		add(fmt.Sprintf("V %04X", word(d[10:])))
	}
	if s.line.Speaker != "" {
		add("N 【" + s.line.Speaker + "】")
	}
	for _, line := range strings.Split(s.line.Text, "\n") {
		add(line)
	}
}

func (s *Session) thumbnail() []byte {
	// 缩略图在独立副本上离屏合成：不改动活动 s.stage、s.layers 的动画起点/
	// tried 缓存、stageChanged 或下次唤醒时间 s.next，保存动作不改变可见时钟。
	t := *s
	t.layers = s.layers
	t.stage = gfx.New(s.info.Width, s.info.Height)
	t.stage.Clear(0xff000000)
	t.next = time.Time{}
	now := s.clockNow()
	for i := range t.layers {
		t.paint(i, now)
	}
	const w, h = 160, 120
	im := t.stage.Scale(w, h, true)
	b := make([]byte, 54+3*w*h)
	copy(b, "BM")
	le.PutUint32(b[2:], uint32(len(b)))
	le.PutUint32(b[10:], 54)
	le.PutUint32(b[14:], 40)
	le.PutUint32(b[18:], w)
	le.PutUint32(b[22:], h)
	le.PutUint16(b[26:], 1)
	le.PutUint16(b[28:], 24)
	le.PutUint32(b[34:], 3*w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			off := 4 * ((h-1-y)*w + x)
			copy(b[54+3*(y*w+x):], im.Pix[off:off+3])
		}
	}
	return b
}

func companion(path, ext string) string {
	base := strings.TrimSuffix(path, filepath.Ext(path))
	if filepath.Ext(path) == ".dat" {
		ext = strings.ToLower(ext)
	}
	for _, suffix := range []string{ext, strings.ToLower(ext), strings.ToUpper(ext)} {
		if core.FileExists(base + suffix) {
			return base + suffix
		}
	}
	return base + ext
}

func (s *Session) saveLink(path string, env []byte) error {
	// 職員室（type21）原版「保存」按钮在脚本被 EVENT 11 阻塞时直接存盘：
	// 快照 PC 仍取最近一次对白指令边界 s.resume（原版 LINK3 存档格式只记录 op7 对白行），
	// 读档后回到该对白继续，不保存窗口状态。職員室通常处在地图调用栈内且 s.file 已切到
	// 職員室.scr，因此必须用 resumeFile 取回对白所在剧本校验边界并抄 8 字节行标识。
	office := s.campus.active && s.campus.mode == "office"
	if s.step != core.StepAwaitInput && !office {
		return errors.New("kaguya: LINK3 cannot save this instruction")
	}
	if len(s.stack) != 0 && !office {
		return errors.New("kaguya: LINK3 cannot save this instruction")
	}
	file, code := s.file, s.code
	if office && s.resumeFile != "" && s.resumeFile != s.file {
		b, err := s.read("scr", s.resumeFile)
		if err != nil {
			return errors.New("kaguya: LINK3 cannot save this instruction")
		}
		file, code = s.resumeFile, b
	}
	if s.linkSave.ver3() {
		if s.resume < 14 || s.resume > len(code)-16 || word(code[s.resume:]) != 7 || word(code[s.resume+2:]) != 16 {
			return bad
		}
	} else if err := linkResumeLineAt(code, s.resume); err != nil {
		return err
	}
	return s.writeLinkSnapshot(path, env, file, code, s.resume)
}

func (s *Session) writeLinkSnapshot(path string, env []byte, file string, code []byte, pc int) error {
	if _, err := s.readLink(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	v := linkSnapshot{file: file, regs: s.vars, pc: pc, names: s.linkNames}
	if s.linkSave.ver3() {
		copy(v.line[:4], code[pc+12:pc+16])
		v.history = s.history
	} else {
		copy(v.line[:], code[pc+12:pc+20])
	}
	b, err := s.linkSave.pack(v)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(s.dir, 0755); err != nil {
		return err
	}
	log := le.AppendUint32(nil, uint32(len(s.logIndex)))
	log = append(log, s.logIndex...)
	log = append(log, s.logText...)
	paths := []string{companion(path, ".LOG"), companion(path, ".BMP"), path}
	contents := [][]byte{log, nil, b}
	if s.linkSave == linkVer3History {
		paths, contents = paths[1:], contents[1:]
	}
	if !s.skipThumbnail {
		contents[len(contents)-2] = s.thumbnail()
	}
	// 快存游标与文件一起提交。任何一次重命名失败都回退到上一次可快读的位置。
	if env != nil {
		paths = append(paths, s.env)
		contents = append(contents, env)
	}
	return writeSlotGroup(paths, contents)
}

// linkResumeLineAt 校验 linkSnapshot 记录的对白指令边界（与 linkResumeError 同样严格，
// 但允许指定对白所在剧本文本，用于職員室窗口存盘）。
func linkResumeLineAt(code []byte, resume int) error {
	fail := errors.New("kaguya: LINK3 cannot save this instruction")
	if resume < 14 || resume > len(code)-4 {
		return fail
	}
	base := 14
	if len(code) >= 16 && string(code[:10]) == "[SCR-FILE]" {
		base = 16
	}
	if resume < base {
		return fail
	}
	for pc := base; pc < resume; {
		if pc > len(code)-4 {
			return fail
		}
		size := word(code[pc+2:])
		if size < 4 || size > len(code)-pc {
			return fail
		}
		pc += size
		if pc > resume {
			return fail
		}
	}
	if word(code[resume:]) != 7 {
		return fail
	}
	n := word(code[resume+2:])
	if n < 20 || n > len(code)-resume {
		return fail
	}
	return nil
}

// 三个文件在同目录暂存，最后替换用于枚举的 DAT。写盘失败时恢复旧的伴随文件。
func writeSlotGroup(paths []string, contents [][]byte) error {
	temp := make([]string, len(paths))
	old := make([][]byte, len(paths))
	defer func() {
		for _, p := range temp {
			if p != "" {
				os.Remove(p)
			}
		}
	}()
	for j, path := range paths {
		if st, err := os.Lstat(path); err == nil {
			if !st.Mode().IsRegular() || st.Size() > historyLimit*3 {
				return bad
			}
			old[j], err = os.ReadFile(path)
			if err != nil {
				return err
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		// 关闭缩略图后覆盖旧槽时也要移除旧图，且后续写盘失败仍能回滚。
		if contents[j] == nil {
			continue
		}
		f, err := os.CreateTemp(filepath.Dir(path), ".save-*")
		if err != nil {
			return err
		}
		temp[j] = f.Name()
		_, err = f.Write(contents[j])
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
	}
	for j, path := range paths {
		var err error
		if temp[j] == "" {
			if old[j] != nil {
				err = os.Remove(path)
			}
		} else {
			err = os.Rename(temp[j], path)
		}
		if err != nil {
			for k := 0; k < j; k++ {
				if old[k] == nil && contents[k] == nil {
					continue
				}
				if old[k] == nil {
					err = errors.Join(err, os.Remove(paths[k]))
				} else {
					err = errors.Join(err, core.AtomicWrite(paths[k], old[k]))
				}
			}
			return err
		}
		temp[j] = ""
	}
	return nil
}

func (s *Session) loadLink(path string) (core.Step, error) {
	v, err := s.readLink(path)
	if err != nil {
		return s.step, err
	}
	t := s.newRestore()
	if err = t.enter(v.file, false); err != nil {
		return s.step, err
	}
	t.vars = v.regs
	if t.book != nil && t.book.cg == 0x4cc410 {
		t.restoreSchoolKeys()
	}
	t.linkNames = v.names
	// 不执行前缀中的赋值、跳转和声音。逐条跨过长度字段确认 PC
	// 落在真实的指令边界，禁止坏档把操作数解释为另一条指令。
	var placement []byte
	for t.pc < v.pc {
		if t.pc > len(t.code)-4 {
			return s.step, bad
		}
		size := word(t.code[t.pc+2:])
		if size < 4 || size > len(t.code)-t.pc {
			return s.step, bad
		}
		// Ver3 的 op7 只引用场景行。op6 在行表之外记录了每组立绘
		// 的最终位置，只保留本段最近的布置指令，不重放转场。
		if t.linkSave.ver3() && word(t.code[t.pc:]) == 6 {
			placement = t.code[t.pc+4 : t.pc+size]
		}
		t.pc += size
	}
	if t.pc != v.pc || t.pc > len(t.code)-4 {
		return s.step, bad
	}
	choice := t.linkSave == linkStream && word(t.code[t.pc:]) == 8
	if !choice && word(t.code[t.pc:]) != 7 {
		return s.step, bad
	}
	n := word(t.code[t.pc+2:])
	// 选择档至少含一个完整的「文本偏移、条件、占位」记录。
	// 残缺记录若被当成全禁用菜单，读档会直接选中第一项。
	if choice && (n < 28 || (n-20)%8 != 0) {
		return s.step, bad
	}
	if t.linkSave.ver3() {
		if n != 16 || n > len(t.code)-t.pc || !bytes.Equal(t.code[t.pc+12:t.pc+16], v.line[:4]) {
			return s.step, bad
		}
		if t.linkSave == linkVer3History {
			t.history = v.history[:len(v.history)-4]
			for p := max(0, len(t.history)-512*4); p < len(t.history); p += 4 {
				id := num(t.history[p:])
				if id >= 0 && id < len(t.records.Texts) {
					t.review.append(reviewLine{t.records.Names[id], t.records.Texts[id], at(t.records.Voices[id], 0)})
				}
			}
		}
	} else if n < 20 || n > len(t.code)-t.pc || !bytes.Equal(t.code[t.pc+12:t.pc+20], v.line[:]) {
		return s.step, bad
	}
	row := word(t.code[t.pc+4:])
	if len(placement) >= 36 && word(placement) == row {
		t.setSceneLink(row, placement)
	} else {
		t.setScene(row)
	}
	t.restoreGauge()
	if s.voice {
		t.voice = true
		t.queue(4, "")
	}
	if s.bgm != "" {
		t.bgm = s.bgm
		t.queue(3, "")
	}
	// 恢复自动档时只重建选择，不能再次轮转写入 asave。
	auto := t.autoSave
	t.autoSave = false
	st, err := t.Run(1)
	t.autoSave = auto
	if err != nil {
		return s.step, err
	}
	if st != core.StepAwaitInput && (!choice || st != core.StepAwaitChoice && st != core.StepContinue) {
		return s.step, bad
	}
	lp := companion(path, ".LOG")
	if info, e := os.Stat(lp); e == nil && info.Size() >= 4 && info.Size() <= historyLimit*3 {
		if b, e := os.ReadFile(lp); e == nil && len(b) >= 4 {
			n := num(b)
			if n >= 0 && n <= len(b)-4 && n%4 == 0 {
				t.logIndex = b[4 : 4+n : 4+n]
				t.logText = b[4+n:]
			}
		}
	}
	if len(t.logIndex) > 0 {
		raw := make([]byte, 4+len(t.logIndex)+len(t.logText))
		le.PutUint32(raw, uint32(len(t.logIndex)))
		copy(raw[4:], t.logIndex)
		copy(raw[4+len(t.logIndex):], t.logText)
		if rows, ok := t.linkSave.reviewFromLog(raw); ok {
			t.review = reviewLog{}
			for _, r := range rows {
				t.review.append(r)
			}
		}
	}
	if !choice {
		ensureReviewCurrent(&t, reviewLine{t.line.Speaker, t.line.Text, t.clip})
	}
	*s = t
	return st, nil
}
