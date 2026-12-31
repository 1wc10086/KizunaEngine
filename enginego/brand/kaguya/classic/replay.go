package classic

import (
	"kizuna/enginego/core"
	"strings"
)

// 回想脚本可能先执行一段寄存器初始化，再跳转到正文。保留整份调用者
// 的 VM 和画面，只共享只读资源与目录，避免回想修改剧情变量或存档。
func (s *Session) startReplay(file string, index uint32) error {
	if s.parent != nil || s.book == nil {
		return bad
	}
	t := s.newRestore()
	if err := t.enter(file, false); err != nil {
		return err
	}
	// WFL1 的两版直接从正文启动。首条条件跳转依赖回想模式，
	// 同一脚本的不同入口还会读取物品开关，不能只按文件名启动。
	switch s.book.cg {
	case 0x4a43b8:
		t.vars[3] = 1
	case 0x42da48:
		// 初回版的启动脚本只设置局部变量，正文还会从独立物品栏取值。
		// 用选中项构造回想私有的物品栏，不改动玩家当前持有的物品。
		for _, slot := range firstReplayItems[index] {
			t.external[slot] = 1
			if slot >= 0 && slot < len(t.selectorBank) {
				t.selectorBank[slot] = 1
			}
		}
	case 0x49aa80:
		t.vars[4] = 1
		for _, key := range dvdReplayFlags[index] {
			t.vars[key] = 1
		}
	}
	previous := *s
	t.parent = &previous
	t.bgm, t.voice = s.bgm, s.voice
	t.queue(3, "")
	t.queue(4, "")
	*s = t
	return nil
}
func (s *Session) endReplay() {
	if s.parent == nil {
		return
	}
	prev := s.parent
	music := prev.bgm
	prev.bgm, prev.voice = s.bgm, s.voice
	prev.sounds = nil
	prev.queue(4, "")
	if music != prev.bgm {
		prev.queue(3, "")
		if music != "" {
			prev.queue(0, music)
		}
	}
	*s = *prev
	s.dirty = true
}
func (s *Session) replayMarker() {
	if s.parent != nil {
		s.endReplay()
		return
	}
	s.unlockReplay(s.file)
}
func (s *Session) unlockReplay(key string) {
	c := s.wflGalleryCatalog()
	if c == nil || s.parent != nil {
		return
	}
	key = strings.ToLower(strings.TrimSpace(key))
	if key == "" {
		return
	}
	base := strings.TrimSuffix(key, ".scr")
	for _, k := range []string{key, base, base + ".scr"} {
		if j, ok := c.triggers[k]; ok && j >= 0 && j < len(c.unlocked) && !c.unlocked[j] {
			c.unlocked[j] = true
			c.mark(c.events, j)
		}
	}
}
func (s *Session) linkEvent(id int) {
	if s.book != nil && s.book.cg == 0x4fd300 {
		s.linkKyouinEvent(id)
		return
	}
	if c := s.book; c != nil {
		var legacyMarker, reg int
		switch c.cg {
		case 0x4e65f8:
			legacyMarker, reg = 93, 9
		case 0x4fd300:
			legacyMarker, reg = 396, 9
		case 0x51a3e0:
			legacyMarker, reg = 29, 11
		case 0x49ed18:
			legacyMarker, reg = 81, 7
		case 0x4cc410:
			legacyMarker, reg = 47, 8
		case 0x4d7b50:
			legacyMarker, reg = 94, 9
		}
		// 六作 event0 都是回想标记；旧 marker 常量其实是 init 里的事件寄存器号，
		// 兼容直传旧号的调用。命中后自然跑后续脚本或玩家右键结束，不提前 endReplay。
		if reg > 0 && (id == 0 || id == legacyMarker) {
			if name := at(s.names, int(s.vars[reg])); name != "" {
				if _, ok := c.triggers[name]; ok {
					s.unlockReplay(name)
					return
				}
			}
			s.unlockReplay(s.file)
			return
		}
	}
	// nurse event4（旧寄存器 98）才是仪表盘推进；其它作 event4 是日期推进。
	if s.book != nil && s.book.cg == 0x4d7b50 && (id == 4 || id == 98) && s.vars != nil && s.startGauge() {
		return
	}
	s.linkMap(id)
}
func (s *Session) replayScenes() []core.Scene {
	var out []core.Scene
	if c := s.book; c != nil {
		for i, file := range c.entries {
			if i >= len(c.unlocked) || !c.unlocked[i] {
				continue
			}
			// ID 保留 catalog 原始下标，UI 选中后直接把它传给 startReplay。
			sc := core.Scene{
				ID:       uint32(i),
				Index:    uint32(i),
				Name:     file,
				Title:    replayTitle(c, i, file),
				Unlocked: true,
			}
			if i < len(c.replayGroup) {
				sc.Group = uint32(c.replayGroup[i])
			}
			if i < len(c.replayThumb) && c.replayThumb[i] != "" {
				sc.Images = []string{c.replayThumb[i]}
			}
			out = append(out, sc)
		}
	}
	return out
}

// 表下标与原程序的回想顺序一致，值是该项正文条件指令使用的寄存器。
var dvdReplayFlags = map[uint32][]int{
	2: {15}, 10: {16}, 21: {17}, 24: {18}, 29: {19}, 36: {20},
	48: {16}, 49: {15}, 50: {21}, 52: {19}, 54: {22},
}

// 三种组合使用三个互斥的分支变量。双物品分支另有自己的标记，
// 同时设置两个单物品标记会使脚本在第一个跳转就跳过组合段落。
var firstReplayItems = map[uint32][]int{
	2: {14}, 8: {12}, 19: {21}, 22: {17}, 25: {19}, 34: {20},
	46: {12}, 47: {14}, 48: {12, 14}, 50: {19}, 52: {13},
}

func (s *Session) replayItem(id int) int32 {
	switch id {
	case 50:
		return s.vars[16] | s.vars[21]
	case 52:
		return s.vars[15] | s.vars[21]
	case 60:
		return s.vars[17]
	case 55:
		return s.vars[18]
	case 56:
		return s.vars[19]
	case 58:
		return s.vars[20]
	case 51:
		return s.vars[22]
	}
	return 0
}

// 再診察入口对应十个独立的诊察会话，脚本自行设置 R17 和调用 33。
// 只使用已解锁角色和同一阶段的记录，回到选单时丢弃练习中的寄存器。
func clinicScript(file string) string {
	// program.name 会对整个文件名做 Unicode 小写转换，包含全角 Ｈ。
	// 只替换最后的场景后缀，避免把未编号事件当作可重玩的诊察关卡。
	name := strings.ToLower(file)
	for _, stage := range []string{"①", "②"} {
		if who, ok := strings.CutSuffix(name, "（ｈシーン"+stage+"）.scr"); ok && who != "" {
			return who + "（診察会話" + stage + "）.scr"
		}
	}
	return ""
}

func (s *Session) clinicReplays() []core.Scene {
	if s.book == nil || s.book.cg != 0x51a3e0 || s.vfs == nil {
		return nil
	}
	var out []core.Scene
	for _, r := range s.replayScenes() {
		name := clinicScript(r.Name)
		if name == "" {
			continue
		}
		if !s.vfs.HasEntry("scr.arc", name) {
			continue
		}
		r.Name = name
		r.Title = strings.TrimSuffix(name, ".scr")
		out = append(out, r)
	}
	return out
}
