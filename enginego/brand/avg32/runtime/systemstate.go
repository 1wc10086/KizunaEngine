// System 的动画、名字、菜单、存读档、声音与呈现部分
// (对应 Rust crates/avg32/src/system.rs 的后半)。

package runtime

import (
	"os"
	"strconv"
	"strings"

	"kizuna/enginego/brand/avg32/animation"
	"kizuna/enginego/brand/avg32/buffer"
	"kizuna/enginego/brand/avg32/effect"
	"kizuna/enginego/brand/avg32/flags"
	"kizuna/enginego/brand/avg32/ini"
	"kizuna/enginego/brand/avg32/nls"
	"kizuna/enginego/brand/avg32/pdtmgr"
	"kizuna/enginego/brand/avg32/resource"
	"kizuna/enginego/brand/avg32/savedata"
	"kizuna/enginego/brand/avg32/sound"
)

// DetectVersion 判断引擎修订版(1604..1714)。
//
// 同一个 AVG32 在不同时期行为不同(文本位置字、拷贝标志、存档布局、语音编号),
// 所以必须按作品判定。优先 AVG32_VERSION 环境变量(调试),其次 #REGNAME 注册名表,
// 最后按 exe 大小粗分。
func DetectVersion(config *ini.Ini, root string) int32 {
	if value := os.Getenv("AVG32_VERSION"); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil {
			return int32(parsed)
		}
	}
	registry := make([]rune, 0, len(config.RegName))
	for _, c := range config.RegName {
		if c == '¥' {
			c = '\\'
		}
		registry = append(registry, c)
	}
	regName := string(registry)
	known := []struct {
		name    string
		version int32
	}{
		{"BONBEE\\RIBBON2", 1704}, {"Mebius\\絶望", 1704},
		{"KEY\\KANON_DEMO", 1613}, {"KEY\\KANON", 1613}, {"KEY\\KANON_ALL", 1713},
		{"KEY\\AIR", 1714}, {"KEY\\DEMO\\AIR_01", 1713},
		{"RAM\\NEGAI", 1613}, {"RAM\\KOIGOKORO", 1714},
		{"OTHERWISE\\SENSEOFF", 1713}, {"OZ_PROJECT\\BABYFACE", 1713},
		{"SAGAPLANETS\\P_HEART", 1713}, {"SAGAPLANETS\\DEMO\\REN", 1714},
		{"13CM\\SUKI", 1604}, {"13CM\\フロレアール", 1613}, {"13CM\\DEVOTE", 1704},
		{"13CM\\LEMON", 1713}, {"13CM\\SHIMAI", 1714}, {"13CM\\NYUIN", 1613},
		{"ZERO\\IINARI\\", 1713}, {"ZERO\\BALLET\\", 1613}, {"ZERO\\RYO_DOU", 1714},
		{"MANBOU\\MIND", 1613}, {"FLADY\\MAYAKU", 1604}, {"G-PANDA\\MAMAHAHA", 1714},
		{"G-PANDAMAMAHAHA", 1714}, {"CRAFT\\FLOWERS", 1604}, {"SIRIUS\\HIME", 1714},
		{"REX\\HAKO", 1714},
	}
	for _, entry := range known {
		if entry.name == regName {
			return entry.version
		}
	}
	size := func(name string) (int64, bool) {
		path, ok := resource.FindComponent(root, name)
		if !ok {
			return 0, false
		}
		info, err := os.Stat(path)
		if err != nil {
			return 0, false
		}
		return info.Size(), true
	}
	if bytes, ok := size("AVG3217D.EXE"); ok {
		if bytes >= 330_000 {
			return 1714
		}
		return 1704
	}
	if bytes, ok := size("AVG3217M.EXE"); ok {
		if bytes >= 310_000 {
			return 1714
		}
		return 1713
	}
	if bytes, ok := size("AVG3216D.EXE"); ok {
		if bytes >= 280_000 {
			return 1613
		}
		return 1604
	}
	return 1613
}

// ---- 动画 ---------------------------------------------------------------------

// openAnimation 打开 ANM 并把源图装进 ANMPDT。
func (s *System) openAnimation(name string) *animation.Animation {
	bytes, err := s.Game.Resources.Read("ANM", name)
	if err != nil {
		s.Warn("ANM " + name + ": " + err.Error())
		return nil
	}
	anm, err := animation.Parse(bytes)
	if err != nil {
		s.Warn("ANM " + name + ": " + err.Error())
		return nil
	}
	// `?`/`*` 直接从工作缓冲(PDT1)取图。
	source := anm.SourcePdt
	image := s.loadNamed(source)
	if image != nil || isWorkingName([]byte(source)) {
		s.Gfx.LoadFile(image, pdtmgr.AnmPDT)
	}
	return anm
}

func animItem(anm *animation.Animation, seen int, now uint64) *AnimItem {
	endStream, err := anm.SceneStreamCount(seen)
	if err != nil {
		return nil
	}
	frames, _ := anm.StreamFrames(seen, 0)
	return &AnimItem{seen: seen, endStream: endStream, frames: frames, prevTime: now}
}

// AnimationSetup 开始单条动画。
func (s *System) AnimationSetup(name string, seen int32) bool {
	anm := s.openAnimation(name)
	if anm == nil {
		s.anim.data = nil
		return false
	}
	item := animItem(anm, int(max32(seen, 0)), s.Now())
	if item == nil {
		return false
	}
	s.anim.single = item
	s.anim.data = anm
	s.anim.name = name
	return true
}

// animAdvance 推进一个动画条目;单次播放走完返回 false。
func animAdvance(item *AnimItem, anm *animation.Animation, looping bool) (animation.Cell, bool) {
	if item.frame >= len(item.frames) {
		item.frame = 0
		item.stream++
		if item.stream >= item.endStream {
			if !looping {
				return animation.Cell{}, false
			}
			item.stream = 0
		}
		item.frames, _ = anm.StreamFrames(item.seen, item.stream)
	}
	if item.frame < len(item.frames) {
		cell := item.frames[item.frame]
		item.frame++
		return cell, true
	}
	// Rust 版用空单元格兜底:动画表末尾没有帧时仍然算"推进了一帧"。
	item.frame++
	return animation.Cell{SourceRect: [4]int32{0, 0, -1, -1}}, true
}

// AnimationExec 推进一步;动画播完返回 true。
func (s *System) AnimationExec() bool {
	anm := s.anim.data
	if anm == nil || s.anim.single == nil {
		return true
	}
	item := s.anim.single
	now := s.Now()
	if now-item.prevTime < item.wait && !s.CheckSkip() {
		return false
	}
	item.prevTime += item.wait
	if item.prevTime+1000 < now {
		item.prevTime = now
	}
	cell, ok := animAdvance(item, anm, false)
	if !ok {
		s.anim.data = nil
		s.anim.single = nil
		return true
	}
	item.wait = uint64(cell.WaitMicroseconds)
	s.drawCell(cell)
	s.anim.single = item
	return false
}

func (s *System) drawCell(cell animation.Cell) {
	x1, y1, x2, y2 := cell.SourceRect[0], cell.SourceRect[1], cell.SourceRect[2], cell.SourceRect[3]
	if x2 >= x1 && y2 >= y1 {
		s.Gfx.Copy(pdtmgr.NewRect(x1, y1, x2, y2), pdtmgr.AnmPDT,
			cell.Destination[0], cell.Destination[1], 0, 0)
	}
}

// MultiAnimationSetup 启动一条多流动画。
func (s *System) MultiAnimationSetup(name string, seen int32) {
	seenValue := int(max32(seen, 0))
	for _, item := range s.anim.multi {
		if item.seen == seenValue {
			return
		}
	}
	if !equalFoldASCII(s.anim.name, name) {
		s.anim.data = nil
	}
	if s.anim.data == nil {
		anm := s.openAnimation(name)
		if anm == nil {
			return
		}
		s.anim.data = anm
		s.anim.multi = nil
		s.anim.name = name
	}
	if len(s.anim.multi) < 64 {
		if item := animItem(s.anim.data, seenValue, s.Now()); item != nil {
			s.anim.multi = append(s.anim.multi, *item)
		}
	}
}

// MultiAnimationExec 推进多流动画。
func (s *System) MultiAnimationExec() {
	anm := s.anim.data
	if anm == nil {
		return
	}
	now := s.Now()
	items := s.anim.multi
	s.anim.multi = nil
	for i := range items {
		item := &items[i]
		if now-item.prevTime < item.wait {
			continue
		}
		item.prevTime = now
		if cell, ok := animAdvance(item, anm, true); ok {
			item.wait = uint64(cell.WaitMicroseconds)
			s.drawCell(cell)
		}
	}
	s.anim.multi = items
}

// MultiAnimationClear 停止全部多流动画。
func (s *System) MultiAnimationClear() {
	s.anim.data = nil
	s.anim.name = ""
	s.anim.multi = nil
}

// MultiAnimationStop 停止某场景的动画。
func (s *System) MultiAnimationStop(seen int32) {
	kept := s.anim.multi[:0]
	for _, item := range s.anim.multi {
		if int32(item.seen) != seen {
			kept = append(kept, item)
		}
	}
	s.anim.multi = kept
}

// ---- 名字 / 标题 -------------------------------------------------------------------

// SetWindowTitle 设置窗口标题(空标题时退回 #CAPTION)。
func (s *System) SetWindowTitle(title []byte) {
	caption := s.Ini().Caption
	text := nls.Decode(title)
	if text == "" {
		s.WindowTitle = caption
	} else {
		s.WindowTitle = caption + " " + text
	}
	s.Title = append([]byte(nil), title...)
}

// Name 返回第 index 个角色名。
func (s *System) Name(index int32) []byte {
	if index < 0 || int(index) >= len(s.Names) {
		return nil
	}
	return s.Names[index]
}

// SetName 写角色名:最多 15 字节,遇 NUL 截断。
func (s *System) SetName(index int32, value []byte) {
	if index < 0 || int(index) >= len(s.Names) {
		return
	}
	end := len(value)
	for i, b := range value {
		if b == 0 || i >= 15 {
			end = i
			break
		}
	}
	s.Names[index] = append([]byte(nil), value[:end]...)
}

// OpenNameInput 打开改名界面(最多两个字段,索引 1 起;0 = 不用)。
func (s *System) OpenNameInput(titles [2][]byte, indices [2]int32) {
	input := NameInput{Indices: indices}
	for field := 0; field < 2; field++ {
		input.Titles[field] = nls.Decode(titles[field])
		if indices[field] > 0 {
			input.Values[field] = nls.Decode(s.Name(indices[field] - 1))
		}
	}
	s.NameInput = &input
}

// ---- 菜单 ---------------------------------------------------------------------

// OpenContextMenu 打开右键系统菜单。
func (s *System) OpenContextMenu() {
	s.RefreshSlots()
	s.Menu = buildMenu(s, menuKindRoot)
}

// OpenLoadPicker 打开脚本请求的读档选择器(0x58:04)。
func (s *System) OpenLoadPicker() {
	s.RefreshSlots()
	s.MenuResult = nil
	s.Menu = buildMenu(s, menuKindLoadPicker)
}

// MenuEnable 设置菜单项可用性(脚本 0x74:04)。
func (s *System) MenuEnable(item int32, enabled bool) {
	if item >= 0 && int(item) < len(s.menuEnabled) {
		s.menuEnabled[item] = enabled
	}
}

// MenuEnabled 查询菜单项可用性(0x74:03)。
func (s *System) MenuEnabled(item int32) bool {
	if item < 0 || int(item) >= len(s.menuEnabled) {
		return false
	}
	return s.menuEnabled[item]
}

// ---- 存读档 ---------------------------------------------------------------------

func (s *System) banner() []byte { return nls.Encode(s.Ini().SaveHeader) }

// RefreshSlots 重新读取槽位摘要。
func (s *System) RefreshSlots() {
	count := int(clamp32(s.Ini().SaveFileCount, 1, 32))
	if s.Persist {
		s.Slots = savedata.ListSlots(s.SavePath, s.Version, count)
	} else {
		s.Slots = make([]savedata.SlotSummary, count)
	}
}

// SlotCount 返回槽位数。
func (s *System) SlotCount() int { return len(s.Slots) }

// LoadGlobalFlags 读全局存档(变量 1000-1999、位、窗口样式、名字)。
func (s *System) LoadGlobalFlags() {
	if !s.Persist {
		return
	}
	banner := s.banner()
	global := savedata.LoadGlobal(s.SavePath, s.Version, banner)
	if global == nil {
		return
	}
	for index, value := range global.Values {
		s.Flags.SetValue(1000+int32(index), value)
	}
	for index, bit := range global.Bits {
		s.Flags.SetBit(1000+int32(index), bit)
	}
	if global.WindowStyle >= 1 && global.WindowStyle <= 3 {
		s.Mes.Style = global.WindowStyle
	}
	if global.Names != nil {
		s.Names = *global.Names
	}
}

// SaveGlobalFlags 写全局存档。
func (s *System) SaveGlobalFlags() {
	if !s.Persist {
		return
	}
	banner := s.banner()
	names := s.Names
	if err := savedata.SaveGlobal(s.SavePath, s.Version, banner, s.Flags, s.Mes.Style, &names); err != nil {
		s.Warn("save global flags: " + err.Error())
	}
}

// Save 存到槽位(0 起)。
func (s *System) Save(slot, seen, position int32) {
	if slot < 0 || slot >= 32 || !s.Persist {
		return
	}
	s.SaveGlobalFlags()
	date := s.DateTime(1)
	clock := s.DateTime(2)
	data := savedata.SlotData{
		Summary: savedata.SlotSummary{
			Valid:  true,
			Month:  date / 100,
			Day:    date % 100,
			Hour:   clock / 100,
			Minute: clock % 100,
			Title:  append([]byte(nil), s.Title...),
		},
		Year:             s.DateTime(3),
		Seen:             seen,
		Position:         position,
		Bgm:              nls.Encode(s.Sound.CurrentBgm()),
		Stack:            append([]savedata.StackPair(nil), toSavedStack(s.Flags.SavedStack())...),
		Macros:           append([]savedata.MacroItem(nil), s.macros...),
		WindowStyleForce: s.Mes.StyleForce,
	}
	banner := s.banner()
	if err := savedata.SaveSlot(s.SavePath, s.Version, banner, int(slot), s.Flags, &data); err != nil {
		s.Warn("save slot " + strconv.Itoa(int(slot)) + ": " + err.Error())
	}
	s.RefreshSlots()
}

// Load 读槽位(0 起):恢复变量并安排画面重建;返回续跑点。
func (s *System) Load(slot int32) (int32, int32, bool) {
	s.SaveGlobalFlags()
	data := savedata.LoadSlot(s.SavePath, s.Version, int(slot))
	if data == nil {
		return 0, 0, false
	}
	for index, value := range data.Values {
		s.Flags.SetValue(int32(index), value)
	}
	for index, bit := range data.Bits {
		s.Flags.SetBit(int32(index), bit)
	}
	for index, text := range data.Strings {
		s.Flags.SetString(int32(index), text)
	}
	s.Flags.RestoreStack(fromSavedStack(data.Stack))
	s.macros = append([]savedata.MacroItem(nil), data.Macros...)
	s.Mes.StyleForce = data.WindowStyleForce
	s.Loading = &Loading{
		time:  s.Now(),
		title: append([]byte(nil), data.Summary.Title...),
		bgm:   append([]byte(nil), data.Bgm...),
	}
	return data.Seen, data.Position, true
}

// LoadingProc 推进一步读档淡入;恢复的画面显示出来后返回 true。
func (s *System) LoadingProc() bool {
	if s.Loading == nil {
		return true
	}
	loading := s.Loading
	now := s.Now()
	if loading.count == 0 {
		s.Mouse.StartPdtDraw()
	}
	if loading.count < 16 {
		if now-loading.time >= 50 || s.CheckSkip() {
			loading.time = now
			s.ScreenFade(1, loading.count, [3]int32{0, 0, 0})
			loading.count++
		}
	} else if loading.count == 16 {
		s.Gfx.PresentEnabled = false
		s.RedrawMacros()
		s.Gfx.AllCopy(0, pdtmgr.BackupPDT, 0)
		s.Gfx.FillRect(pdtmgr.Full(), 0, [3]int32{0, 0, 0})
		s.Gfx.PresentEnabled = true
		s.SetWindowTitle(loading.title)
		loading.count++
		loading.effect = effect.Effect{
			Sx2: 639, Sy2: 479, Cmd: 4,
			StepTime: uint32(max32(s.Ini().DefaultFadeTime, 0)),
			PrevTime: now,
			SrcPdt:   int32(pdtmgr.BackupPDT), DstPdt: 0, Step: 1,
		}
	} else {
		e := loading.effect
		s.RunEffect(&e)
		loading.effect = e
		if !e.Active() {
			bgm := nls.Decode(loading.bgm)
			if bgm != "" {
				s.BgmPlay(bgm, true, 0)
			}
			s.Loading = nil
			return true
		}
	}
	return false
}

// ---- 声音辅助 -------------------------------------------------------------------

// BgmPlay 播放 BGM。
func (s *System) BgmPlay(name string, looped bool, fadeMS uint32) {
	s.Sound.BgmPlay(s.Ini(), s.Game.Resources, name, looped, fadeMS)
}

// WavPlay 播放音效。
func (s *System) WavPlay(name string, looped bool, channel *int32) {
	s.Sound.WavPlay(s.Ini(), s.Game.Resources, name, looped, channel)
}

// PlaySE 播放 `#SE`;SE 0-3 也用于光标移动、决定、开窗和翻页。
func (s *System) PlaySE(index int32) {
	if s.CheckSkip() && index >= 2 {
		return
	}
	s.Sound.SePlay(s.Ini(), s.Game.Resources, index)
}

// KoePlay 播放语音。
func (s *System) KoePlay(id int32) {
	voice := id
	s.lastVoice = &voice
	s.Sound.KoePlay(s.Ini(), s.Version, id)
}

// ---- 呈现 ---------------------------------------------------------------------

// FrameRGBA 返回要显示的帧:已呈现屏幕(震动时平移)加系统覆盖层
// (菜单、改名),都是 640x480 RGBA。
func (s *System) FrameRGBA() []byte {
	width := int(buffer.Avg32Width)
	height := int(buffer.Avg32Height)
	screen := s.Gfx.Screen()
	rgba := make([]byte, width*height*4)
	ox, oy := s.ShakeOffset()
	for y := 0; y < height; y++ {
		sy := int32(y) - oy
		if sy < 0 || sy >= int32(height) {
			continue
		}
		for x := 0; x < width; x++ {
			sx := int32(x) - ox
			if sx < 0 || sx >= int32(width) {
				continue
			}
			src := (int(sy)*width + int(sx)) * 3
			dst := (y*width + x) * 4
			copy(rgba[dst:dst+3], screen[src:src+3])
		}
	}
	// 抖动露出的边缘也是不透明的黑色，与原引擎清屏后的颜色一致。
	for i := 3; i < len(rgba); i += 4 {
		rgba[i] = 255
	}
	// 覆盖层每帧重建:它们只存在于呈现层,关闭后游戏画面不受影响。
	s.drawOverlays(rgba)
	if s.Cursor != nil && s.Mouse.Visible && s.Mouse.X >= 0 && s.Mouse.Y >= 0 {
		frame := int(s.Now() / 150)
		s.Cursor.Draw(rgba, s.Mouse.X, s.Mouse.Y, frame)
	}
	return rgba
}

// Reset 回到干净的呈现状态(回标题、读档)。
func (s *System) Reset() {
	s.anim = Animation{}
	s.Mes.Reset()
	s.Sel = Selection{}
	s.SkipEnabled = true
	s.Mes.SubWindow = false
	s.MesSetup(s.Mes.Style)
	s.ResetTimer()
	s.Sound.WavStop(nil)
	s.Sound.KoeStop()
	s.Sound.MovieStop()
	s.shake.offset = nil
}

// StepState 汇总宿主关心的状态(供 session 映射 core.State)。
func (s *System) StepState() (messageWindowVisible, backlogActive, replayActive, awaitingName bool, namePrompt string) {
	messageWindowVisible = s.Mes.Shown
	backlogActive = s.BacklogView != nil
	awaitingName = s.NameInput != nil
	if s.NameInput != nil {
		namePrompt = s.NameInput.Titles[0]
	}
	return
}

// SubmitName 处理宿主改名对话框的提交(OpSubmitName)。
//
// 与键盘输入走同一条路径:先按 12 字节上限截断,再模拟回车,
// 这样内联文本框(0x61:01)也会得到脚本等待的那次点击。
func (s *System) SubmitName(name string) bool {
	if s.NameInput == nil {
		return false
	}
	focus := min(s.NameInput.Focus, 1)
	s.NameInput.Values[focus] = nameInputClamp(name)
	s.nameInputKey(KeyEnter)
	return true
}

// SetNameInputText 用宿主 IME 的当前编辑文字覆盖当前字段(OpPromptText)。
//
// 与 nameInputText 的追加语义不同:IME 每次送来的是"整段当前文字",
// 追加会把上一个字重复一遍。换行不属于名字,直接丢掉。
func (s *System) SetNameInputText(text string) {
	if s.NameInput == nil {
		return
	}
	cleaned := strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, text)
	focus := min(s.NameInput.Focus, 1)
	s.NameInput.Values[focus] = nameInputClamp(cleaned)
}

// BgmName 是当前 BGM 名(session 映射 State.Bgm)。
func (s *System) BgmName() string { return s.Sound.CurrentBgm() }

// SoundEvents 取走音频事件。
func (s *System) SoundEvents() []sound.Event { return s.Sound.DrainEvents() }

// toSavedStack 把 flags 的栈项转成 savedata 的序列化类型。
func toSavedStack(stack []flags.StackPair) []savedata.StackPair {
	out := make([]savedata.StackPair, len(stack))
	for i, item := range stack {
		out[i] = savedata.StackPair{Seen: item.Seen, Position: item.Position}
	}
	return out
}

// fromSavedStack 是 toSavedStack 的逆变换。
func fromSavedStack(stack []savedata.StackPair) []flags.StackPair {
	out := make([]flags.StackPair, len(stack))
	for i, item := range stack {
		out[i] = flags.StackPair{Seen: item.Seen, Position: item.Position}
	}
	return out
}
