package classic

import (
	"strings"

	"kizuna/enginego/core"
)

// Jump positions are relative to the first instruction, not the file.
// SCR-Ver2 removed two bytes from the prefix and added a layout version
// before the scene count. Empty tables are normal in entry scripts.
func (c *scenario) linkHeader(b []byte) error {
	if len(b) < 16 {
		return bad
	}
	switch string(b[:10]) {
	case "[SCR-FILE]":
		c.pc = 16
	case "[SCR-Ver2]", "[SCR-Ver3]":
		c.pc = 14
	default:
		return bad
	}
	size := num(b[c.pc-4:])
	if size < 0 || size > len(b)-c.pc {
		return bad
	}
	c.code = b[:c.pc+size]
	t := b[len(c.code):]
	if c.pc == 14 && len(t) >= 2 {
		t = t[2:]
	}
	if len(t) < 4 {
		return nil
	}
	count := word(t)
	c.stride = word(t[2:])
	t = t[4:]
	if c.stride > 0 && count <= len(t)/c.stride {
		c.rows = t[:count*c.stride]
	}
	return nil
}

func (s *Session) link() error {
	b := s.code[s.pc:]
	if s.vars == nil {
		s.vars = make(map[int]int32)
	}
	op, n := word(b), word(b[2:])
	if n < 4 || n > len(b) {
		return bad
	}
	d := b[4:n]
	s.pc += n
	base := 16
	if s.code[5] == 'V' {
		base = 14
	}
	switch op {
	case 1:
		if !s.linkVarAssign(d) {
			return bad
		}
	case 2, 3:
		if len(d) < 4 {
			return bad
		}
		// sub_460b80 / sub_460ba0：vars[uint32(d)] = 1 / 0。
		v := int32(1)
		if op == 3 {
			v = 0
		}
		s.vars[int(num(d))] = v
	case 5:
		if !s.linkWait(d) {
			return bad
		}
	case 16:
		if len(d) < 4 {
			return bad
		}
		// d[2:4] 通常是事件变量寄存器索引（d[0]&2），&1 时才是立即事件号。
		ev := word(d[2:])
		if d[0]&2 != 0 {
			ev = int(s.vars[ev])
		}
		if ev == 10 && s.records != nil && s.bottleEvent() {
			return nil
		}
		if ev == 3 && s.records != nil && s.file == "map.scr" {
			return s.ver3Map()
		}
		if s.book != nil && s.book.cg == 0x4cc410 && ev == 5 {
			s.linkAudioHeader(d[4:])
			return s.schoolContract()
		}
		if s.linkProgressEvent(ev) {
			if s.book.linkDirty {
				return s.flushProgress()
			}
			break
		}
		s.linkEvent(ev)
	case 18:
		if len(d) < 4 || len(s.stack) >= 64 {
			return bad
		}
		s.stack = append(s.stack, s.scenario)
		return s.branch(num(d), base)
	case 4, 15, 19:
		s.leave()
	case 6:
		if len(d) < 6 {
			return bad
		}
		s.setSceneLink(word(d), d)
		s.linkEffect(d)
		s.linkAudioHeader(d)
	case 7:
		if s.records != nil && len(d) == 12 {
			id := num(d[8:])
			if id < 0 || id >= len(s.records.Texts) {
				return bad
			}
			s.resume, s.resumeFile = s.pc-n, s.file
			s.linkAudioHeader(d)
			name := s.records.Names[id]
			if strings.ContainsAny(name, "\ue000\ufffd") {
				name = ""
			}
			s.speak(name, at(s.records.Voices[id], 0))
			s.message(name, s.records.Texts[id])
			if s.step == core.StepAwaitInput {
				switch s.linkSave {
				case linkVer3Line:
					s.linkLog(d)
				case linkVer3History:
					if len(s.history) >= historyLimit {
						s.history = s.history[historyLimit/2:]
					}
					s.history = le.AppendUint32(s.history, uint32(id))
				}
			}
			break
		}
		if len(d) < 16 {
			return bad
		}
		s.linkAudioHeader(d)
		s.resume = s.pc - n
		s.resumeFile = s.file
		s.speak(at(s.speakers, word(d[8:])), at(s.names, word(d[10:])))
		s.message(at(s.speakers, word(d[8:])), s.textAt(num(d[12:]), false))
		if s.step == core.StepAwaitInput {
			s.linkLog(d)
		}
	case 8:
		if len(d) < 16 {
			return bad
		}
		s.linkAudioHeader(d)
		mode := int16(word(d[6:]))
		s.options = nil
		// Dokidoki 的 28 字节指令在公共头后紧跟两个文本偏移。
		// 其它版本还带有条件和占位，禁用项也占用原脚本槽号。
		stride := 8
		if n == 28 && (s.records != nil || s.book != nil && s.book.cg == 0x49ed18) {
			stride = 4
		}
		for p, slot := 16, 0; p+stride <= len(d); p, slot = p+stride, slot+1 {
			ref := num(d[p:])
			cond := -1
			if stride == 8 {
				cond = int(int16(word(d[p+4:])))
			}
			disabled := ref < 0 || cond != -1 && s.vars[cond] == 0
			label := ""
			if !disabled {
				label = s.textAt(ref, false)
			}
			s.options = append(s.options, core.Choice{Name: label, Value: int32(slot), Disabled: disabled})
		}
		// 六作命名变量表中 menu_result 都是索引 0。
		s.dest = 0
		// KATEONE 的 op8 在 mode 1 读取属性页 211 的 WORD，而不是上一次
		// 剧情分支。无偏好、目标不存在或被禁用时都必须继续显示本次菜单。
		if mode == 1 && s.linkSave == linkStream && !s.showChoice {
			slot := 0
			if !s.choiceInside {
				slot = 1
			}
			if slot < len(s.options) && !s.options[slot].Disabled {
				s.vars[s.dest] = s.options[slot].Value
				s.options = nil
				break
			}
		}
		enabled := 0
		for _, opt := range s.options {
			if !opt.Disabled {
				enabled++
			}
		}
		if enabled == 0 {
			// 空菜单或全禁用不能卡在 StepAwaitChoice，写默认槽位 0 放行。
			if s.vars == nil {
				s.vars = make(map[int]int32)
			}
			s.vars[s.dest] = 0
			s.options = nil
			break
		}
		s.routes = nil
		s.dirty = true
		// KATEONE 等开启自动存档时在显示选择肢前落盘；失败不阻塞剧情。
		if err := s.autoSaveChoice(s.pc - n); err != nil {
			s.last = "kaguya: autosave: " + err.Error()
		}
		s.step = core.StepAwaitChoice
	case 9:
		if !s.linkSound(d) {
			return bad
		}
	case 10:
		if len(d) < 4 {
			return bad
		}
		return s.branch(num(d), base)
	case 11, 13:
		if len(d) < 16 {
			return bad
		}
		a, v := num(d[4:]), num(d[8:])
		if d[0]&2 != 0 {
			a = int(s.vars[a])
		}
		if d[0]&32 != 0 {
			v = int(s.vars[v])
		}
		// LINK uses bit flags for comparisons, unlike the ADV opcodes.
		ok := false
		switch d[1] {
		case 1:
			ok = a == v
		case 2:
			ok = a != v
		case 4:
			ok = a <= v
		case 8:
			ok = a >= v
		case 16:
			ok = a < v
		case 32:
			ok = a > v
		case 64:
			// 事件检查用位掩码跳过已经看过的共通剧本。按数值相等
			// 比较会在多个标志同时置位后重复播放，阻断个人路线。
			ok = s.records != nil && a&v != 0
		case 128:
			ok = s.records != nil && a&v == 0
		}
		if ok {
			if op == 11 {
				return s.branch(num(d[12:]), base)
			}
			// 目标为 uint32(d[12:16])；狂淫学園的等待事件用 0x92 比较 R9 与 -1 并以 R9
			// 保存的文件号跳转（sub_4640b0 的 0x80 间接目标）。其它作品保持立即数目标。
			target := num(d[12:])
			if d[0]&0x80 != 0 && s.book != nil && s.book.cg == 0x4fd300 {
				target = int(s.vars[target])
			}
			return s.enter(at(s.names, target), false)
		}
	case 12, 14:
		if len(d) < 4 {
			return bad
		}
		ref := word(d[2:])
		if d[0]&2 != 0 {
			ref = int(s.vars[ref])
		}
		// op14 的子脚本（day.scr/日付変更.scr/日数表示.scr 等）末尾以 op15/op4 返回，
		// 必须压入调用脚本上下文，否则 leave() 弹空栈直接结束整个会话（实测 mahokoi/nurse/chijoku 秒退）。
		// op12 则是切换主流程不返回，保持 call=false；同脚本内的 op18/19 子程序不跨 enter。
		return s.enter(at(s.names, ref), op == 14)
	case 17:
		if s.records != nil {
			s.linkTitle = plain(d)
			break
		}
		if len(d) < 4 {
			return bad
		}
		// STRTBL 字符串长度含 NUL 填充，写入章节标题前截断并去掉首尾空白。
		title := s.textAt(num(d[0:4]), false)
		if before, _, ok := strings.Cut(title, "\x00"); ok {
			title = before
		}
		s.linkTitle = strings.TrimSpace(title)
	}
	return nil
}

// setSceneLink 先按场景表建图层，再对 KATEONE/nurse 的 op6 尾部 4 组坐标覆盖
// 做增量修正；坐标对为 (0,0) 时不覆盖表内坐标，避免普通切场景把角色拉回原点。
func (s *Session) setSceneLink(row int, d []byte) {
	s.setScene(row)
	if len(d) < 36 || (s.stride != 76 && s.stride != 100 && s.stride != 108) || row < 0 || row >= len(s.rows)/s.stride {
		return
	}
	r := s.rows[row*s.stride : (row+1)*s.stride]
	start, planes, first, step, parts := 8, 6, 20, 12, 5
	if s.stride == 108 {
		start, planes, first, step, parts = 8, 7, 21, 13, 6
	}
	if s.stride == 76 {
		start, planes, first, step, parts = 6, 5, 15, 9, 4
	}
	valid := func(k int) bool {
		name := at(s.names, word(r[k*2:]))
		if len(name) < 5 {
			return false
		}
		switch name[len(name)-3:] {
		case "bgd", "cgd", "spd", "vrm":
			return true
		}
		return false
	}
	coord := func(j int) int { return int(int16(word(r[2*j:]))) }
	layerIdx := 0
	for j := 0; j < planes; j++ {
		if valid(start + j) {
			layerIdx++
		}
	}
	for g := 0; g < 4; g++ {
		j := first + step*g
		if j+parts > len(r)/2 {
			break
		}
		gx, gy := coord(j-2), coord(j-1)
		if s.stride == 100 || s.stride == 108 {
			gx, gy = coord(j-4), coord(j-3)
		}
		ox, oy := int(int16(word(d[20+g*4:]))), int(int16(word(d[22+g*4:])))
		count := 0
		for k := 0; k < parts; k++ {
			if valid(j + k) {
				count++
			}
		}
		if (ox != 0 || oy != 0) && layerIdx+count <= len(s.layers) {
			for i := layerIdx; i < layerIdx+count; i++ {
				s.layers[i].dx += ox - gx
				s.layers[i].dy += oy - gy
			}
			s.dirty = true
		}
		layerIdx += count
	}
}

func (s *Session) linkMusic(id int) {
	name := at(s.names, id)
	if strings.HasSuffix(name, ".bgm") {
		s.queue(0, name)
	}
}

// The scene table contains overlapping numeric domains. Only inspect
// picture fields, never interpret x/y positions as resource identifiers.
func (s *Session) setScene(row int) {
	if s.stride <= 0 || row < 0 || row >= len(s.rows)/s.stride {
		return
	}
	d := s.rows[row*s.stride : (row+1)*s.stride]
	var start, planes, first, step, parts int
	switch s.stride {
	case 24, 36:
		start, planes, first, step, parts = 4, 2, 10, 6, 1
	case 56:
		start, planes, first, step, parts = 2, 5, 9, 7, 2
	case 64:
		start, planes, first, step, parts = 4, 4, 12, 8, 2
	case 76:
		start, planes, first, step, parts = 6, 5, 15, 9, 4
	case 108:
		start, planes, first, step, parts = 8, 7, 21, 13, 6
	case 100:
		start, planes, first, step, parts = 8, 6, 20, 12, 5
	default:
		return
	}
	var next [16]layer
	index := 0
	put := func(k, dx, dy int) {
		if k*2+2 > len(d) || index >= len(next) {
			return
		}
		name := at(s.names, word(d[k*2:]))
		if len(name) < 5 {
			return
		}
		group := name[len(name)-3:]
		switch group {
		case "bgd", "cgd", "spd", "vrm":
			next[index] = layer{name: name, group: group, dx: dx, dy: dy}
			index++
		}
	}
	coord := func(j int) int { return int(int16(word(d[2*j:]))) }
	bx, by := 0, 0
	if s.stride == 76 || s.stride == 100 || s.stride == 108 {
		// 大背景按场景表的镜头原点裁切，原图可以高达数倍屏幕。
		bx, by = coord(4), coord(5)
	}
	for j := 0; j < planes; j++ {
		put(start+j, bx, by)
	}
	for j := first; j+parts <= len(d)/2; j += step {
		dx, dy := 0, 0
		switch s.stride {
		case 76:
			dx, dy = coord(j-2), coord(j-1)
		case 100, 108:
			// Ver2 在起点和图像编号之间增加了终点。静态角色的终点常为零。
			dx, dy = coord(j-4), coord(j-3)
		default:
			flag := j - 4
			if s.stride == 56 {
				flag = j - 2
			}
			position := int(d[flag*2+1])
			dx = linkOrigin(s.stride, position)
			if s.stride != 56 {
				dx += coord(j - 2)
				dy = coord(j - 1)
			}
		}
		for k := range parts {
			put(j+k, dx, dy)
		}
	}
	s.replaceLayers(next)
}

// 早期 LINK 的高字节选择原程序的 POINT 表，0 表示使用资源原点。
// 两组表分别见 0x51ca30/0x4a7410 和 0x5012a8/0x4d00f8。
func linkOrigin(stride, index int) int {
	if index < 1 || index > 5 {
		return 0
	}
	if stride == 36 || stride == 64 {
		return [...]int{0, 105, -30, 250, -100, 310}[index]
	}
	return [...]int{0, 120, -30, 270, -70, 310}[index]
}
