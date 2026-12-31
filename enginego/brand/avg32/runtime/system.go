// System 服务层(对应 Rust crates/avg32/src/system.rs):输入、屏幕宏、
// 动画、震动、存读档和解释器调用的其它服务。

package runtime

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/avg32/animation"
	"kizuna/enginego/brand/avg32/buffer"
	"kizuna/enginego/brand/avg32/cgmode"
	"kizuna/enginego/brand/avg32/cursor"
	"kizuna/enginego/brand/avg32/effect"
	"kizuna/enginego/brand/avg32/flags"
	"kizuna/enginego/brand/avg32/font"
	"kizuna/enginego/brand/avg32/ini"
	"kizuna/enginego/brand/avg32/nls"
	"kizuna/enginego/brand/avg32/pdt"
	"kizuna/enginego/brand/avg32/pdtmgr"
	"kizuna/enginego/brand/avg32/resource"
	"kizuna/enginego/brand/avg32/savedata"
	"kizuna/enginego/brand/avg32/sound"
	"kizuna/enginego/brand/avg32/voicepatch"
)

// Clock 是毫秒时钟;可以是真实时间或测试用的虚拟时间。
type Clock struct {
	Virtual   bool
	NowMS     uint64
	startTime time.Time
}

// NewClock 建一个真实时钟。
func NewClock() Clock { return Clock{startTime: time.Now()} }

// NewVirtualClock 建一个虚拟时钟。
func NewVirtualClock(now uint64) Clock { return Clock{Virtual: true, NowMS: now} }

// Now 返回毫秒数。
func (c *Clock) Now() uint64 {
	if c.Virtual {
		return c.NowMS
	}
	if c.startTime.IsZero() {
		c.startTime = time.Now()
	}
	return uint64(time.Since(c.startTime).Milliseconds())
}

// Advance 只推进虚拟时钟(真实时钟忽略)。
func (c *Clock) Advance(milliseconds uint64) {
	if c.Virtual {
		c.NowMS += milliseconds
	}
}

// Key 是引擎响应的按键。
type Key uint8

const (
	KeyEnter Key = iota
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyEscape
	KeySpace
	KeyPageUp
	KeyPageDown
	KeyBackspace
)

// Code 返回记录进变量空间的键码(对应原版 GetKeyInput)。
func (k Key) Code() uint8 {
	switch k {
	case KeyEnter:
		return 0x0d
	case KeyUp:
		return 0x1e
	case KeyDown:
		return 0x1f
	case KeyLeft:
		return 0x1c
	case KeyRight:
		return 0x1d
	case KeyEscape:
		return 0x1b
	case KeySpace:
		return 0x20
	case KeyPageUp:
		return 0x0b
	case KeyPageDown:
		return 0x0c
	case KeyBackspace:
		return 0x08
	}
	return 0
}

// Mouse 是鼠标状态。
type Mouse struct {
	X, Y int32
	// click:-1 无,0 左键,1 右键。
	click     int32
	clickTime uint64
	// enable 在引擎等待点击(TextIconStart)时打开,右键菜单只在此时提供。
	enable  bool
	popup   bool
	Visible bool
}

// NewMouse 建默认鼠标。
func NewMouse() Mouse { return Mouse{X: -999, Y: -999, click: -1, Visible: true} }

func (m *Mouse) menuFlag() bool { return m.enable || m.popup }

// State 返回位置与待处理点击(点击 200ms 后过期)。
func (m *Mouse) State(now uint64) (int32, int32, int32) {
	if now-m.clickTime > 200 {
		m.click = -1
	}
	return m.X, m.Y, m.click
}

// Button 消费待处理的左键点击。
func (m *Mouse) Button(now uint64) bool {
	clicked := m.click == 0 && now-m.clickTime < 200
	m.click = -1
	return clicked
}

// Flush 丢弃待处理点击。
func (m *Mouse) Flush() { m.click = -1 }

// TextIconStart 进入"等待点击"状态。
func (m *Mouse) TextIconStart() { m.enable = true }

// TextIconEnd 退出"等待点击"状态。
func (m *Mouse) TextIconEnd() { m.enable = false }

// StartPdtDraw 表示脚本开始绘制,不再提供右键菜单。
func (m *Mouse) StartPdtDraw() { m.enable = false }

// DisablePopup 关闭右键菜单。
func (m *Mouse) DisablePopup() { m.popup = false }

// PopupFlag 返回原版 `0x74:01` 读的"右键可用"标志。
func (m *Mouse) PopupFlag() int32 {
	if m.popup {
		return 0
	}
	return 1
}

// Shake 是画面震动状态。
type Shake struct {
	pattern int
	count   int
	base    uint64
	time    uint64
	offset  *[2]int32
}

// AnimItem 是单条动画播放状态。
type AnimItem struct {
	seen      int
	stream    int
	frame     int
	endStream int
	frames    []animation.Cell
	prevTime  uint64
	wait      uint64
}

// Animation 是单条/多条动画的状态。
type Animation struct {
	data   *animation.Animation
	name   string
	single *AnimItem
	multi  []AnimItem
}

// Loading 是读档后淡入的状态。
type Loading struct {
	count  int32
	time   uint64
	effect effect.Effect
	title  []byte
	bgm    []byte
}

// InlineBox 是场景内文本框(0x61:01),编辑字符串变量而不是角色名。
type InlineBox struct {
	Rect                   [4]int32
	Foreground, Background [3]int32
	Target                 *int32
}

// NameInput 是改名/输入状态。
type NameInput struct {
	// titles/indices 是最多两个字段的标题与 #NAME 索引(1 起;0 = 不用)。
	Titles    [2]string
	Indices   [2]int32
	Values    [2]string
	Focus     int
	InlineBox *InlineBox
}

// HostRequest 是引擎请求宿主做的事。
type HostRequest struct {
	Fullscreen bool
	IsToggle   bool
	Quit       bool
}

// BacklogPage 是一页历史消息。
type BacklogPage struct {
	Text  []byte
	Voice *int32
	Valid bool
}

// backlogPages 是历史消息上限(与 Rust 版一致)。
const backlogPages = 200

// System 是运行时服务层。
type System struct {
	Game      *Game
	Version   int32
	Gfx       *pdtmgr.PdtManager
	Flags     *flags.Flags
	Clock     Clock
	timerBase uint64
	rng       uint64

	Mouse Mouse
	key   struct {
		code  uint8
		time  uint64
		valid bool
	}
	SkipKey     bool
	SkipEnabled bool
	SkipMode    bool

	Mes MesWin
	Sel Selection

	WindowEffect effect.Effect
	windowRunner effect.EffectRunner
	EffectRunner effect.EffectRunner
	shake        Shake
	anim         Animation

	Sound *sound.Sound
	Cgm   cgmode.Mode

	macros       []savedata.MacroItem
	pendingMacro *savedata.MacroItem
	Names        [26][]byte
	menuEnabled  [32]bool
	Title        []byte
	WindowTitle  string
	Slots        []savedata.SlotSummary
	Loading      *Loading

	font          *font.Outline
	NovelFont     *font.NovelFont
	Running       bool
	HideWindow    bool
	NameInput     *NameInput
	Menu          *MenuState
	MenuResult    *int32
	Cursor        *cursor.Cursor
	VoicePatch    *voicepatch.Patch
	Requests      []HostRequest
	Warnings      []string
	PendingAction *SystemAction
	// PendingSlot 是 PendingAction 的槽位参数(存档/读档)。
	PendingSlot int32
	Backlog     []BacklogPage
	BacklogView *int
	lastVoice   *int32

	SavePath string
	Persist  bool
	// MediaDir 是解出的音频/影片写到哪。
	MediaDir string
}

// NewSystem 打开作品并建立服务层。
func NewSystem(game *Game, clock Clock, persist bool) *System {
	version := DetectVersion(&game.Ini, game.Root)
	system := &System{
		Game:        game,
		Version:     version,
		Gfx:         pdtmgr.New(),
		Flags:       flags.New(),
		Clock:       clock,
		rng:         0x853c49e6748fea9b,
		Mouse:       NewMouse(),
		SkipEnabled: true,
		Sound:       sound.New(game.Root),
		Running:     true,
		Persist:     persist,
	}
	outline, err := font.LoadOutline(os.Getenv("AVG32_FONT"))
	system.font = outline
	if err != nil {
		system.Warn(err.Error())
	}
	system.timerBase = system.Now()
	system.Sound.SetNow(system.Now())
	for index := 0; index < 26; index++ {
		system.Names[index] = nls.Encode(game.Ini.Names[index])
		system.menuEnabled[index] = true
	}
	for index := 26; index < 32; index++ {
		system.menuEnabled[index] = true
	}
	if bytes, err := game.Resources.Read("***", game.Ini.CgmFile); err == nil {
		if mode, err := cgmode.Parse(bytes); err == nil {
			system.Cgm = *mode
		}
	}
	if bytes, err := game.Resources.Read("***", "FN.DAT"); err == nil {
		system.NovelFont = font.NewNovelFont(bytes)
	}
	saveName := "SAVE.INI"
	if game.Ini.SaveFile != "" {
		saveName = game.Ini.SaveFile
	}
	saveDir := os.Getenv("AVG32_SAVE_DIR")
	if saveDir == "" {
		saveDir = game.Root
	}
	system.SavePath = filepath.Join(saveDir, saveName)
	system.VoicePatch = voicepatch.Discover(game.Root, func(seen int32) ([]byte, error) {
		return game.ReadSeen(seen)
	})
	system.SetWindowTitle(nil)
	system.Mes.Style = 1
	system.LoadGlobalFlags()
	system.RefreshSlots()
	system.MesSetup(system.Mes.Style)
	if game.Ini.Exfont != "" {
		if image := system.LoadImage(game.Ini.Exfont); image != nil {
			system.Gfx.LoadFile(image, pdtmgr.ExFontPDT)
		}
	}
	return system
}

// Ini 返回当前配置(只读)。
func (s *System) Ini() *ini.Ini { return &s.Game.Ini }

// IniMut 返回当前配置(可写)。
func (s *System) IniMut() *ini.Ini { return &s.Game.Ini }

// Warn 记录一条警告(上限 256 条,与原版一致)。
func (s *System) Warn(message string) {
	if len(s.Warnings) < 256 {
		s.Warnings = append(s.Warnings, message)
	}
}

// Now 返回时钟毫秒。
func (s *System) Now() uint64 { return s.Clock.Now() }

// ResetTimer 重置 `0x19:03` 的计时基准。
func (s *System) ResetTimer() { s.timerBase = s.Now() }

// Timer 返回自基准以来的毫秒。
func (s *System) Timer() int32 { return int32(s.Now() - s.timerBase) }

// SeedRandom 设置随机种子。
func (s *System) SeedRandom(seed uint64) { s.rng = seed }

func (s *System) nextRandom() uint32 {
	s.rng += 0x9E3779B97F4A7C15
	z := s.rng
	z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
	z = (z ^ (z >> 27)) * 0x94D049BB133111EB
	return uint32(z ^ (z >> 31))
}

// Random 返回闭区间 [low, high] 的随机数。
func (s *System) Random(low, high int32) int32 {
	if low > high {
		low, high = high, low
	}
	span := uint64(int64(high) - int64(low) + 1)
	if span == 0 {
		span = 1
	}
	return low + int32(uint64(s.nextRandom())%span)
}

// RngState 返回当前随机状态(存档用)。
func (s *System) RngState() uint64 { return s.rng }

// DateTime 返回 kind 选中的日期/时间字段。
func (s *System) DateTime(kind int32) int32 {
	now := time.Now()
	switch kind {
	case 1:
		return int32(now.Month())*100 + int32(now.Day())
	case 2:
		return int32(now.Hour())*100 + int32(now.Minute())
	case 3:
		return int32(now.Year()) - 1900
	case 4:
		return int32(now.Weekday())
	}
	return 0
}

// ---- 输入 -------------------------------------------------------------------

// MouseMove 记录指针位置(越界记 -999)。
func (s *System) MouseMove(x, y int32) {
	if x >= 0 && x < buffer.ScreenW {
		s.Mouse.X = x
	} else {
		s.Mouse.X = -999
	}
	if y >= 0 && y < buffer.ScreenH {
		s.Mouse.Y = y
	} else {
		s.Mouse.Y = -999
	}
}

// MouseUp 处理一次鼠标松开。
func (s *System) MouseUp(right bool) {
	if s.BacklogView != nil {
		s.backlogClick(right)
		return
	}
	if s.Menu != nil {
		s.menuClick(right)
		return
	}
	modalNameInput := s.NameInput != nil && s.NameInput.InlineBox == nil
	if modalNameInput && !right {
		return
	}
	if s.HideWindow {
		s.HideWindow = false
		s.MesSetup(s.Mes.Style)
		return
	}
	s.Mouse.clickTime = s.Now()
	if right {
		if s.Mouse.menuFlag() {
			s.OpenContextMenu()
		} else {
			s.Mouse.click = 1
		}
	} else {
		s.Mouse.click = 0
	}
}

// KeyDown 处理按键。
func (s *System) KeyDown(key Key) {
	if s.BacklogView != nil {
		s.backlogKey(key)
		return
	}
	if s.Menu != nil {
		s.menuKey(key)
		return
	}
	if s.NameInput != nil {
		s.nameInputKey(key)
		return
	}
	switch key {
	case KeyEnter:
		if s.HideWindow {
			s.HideWindow = false
			s.MesSetup(s.Mes.Style)
		} else {
			s.Mouse.clickTime = s.Now()
			s.Mouse.click = 0
		}
		s.key = struct {
			code  uint8
			time  uint64
			valid bool
		}{code: key.Code(), time: s.Now(), valid: true}
	case KeySpace:
		if s.HideWindow {
			s.HideWindow = false
			s.MesSetup(s.Mes.Style)
		} else if s.Mes.Shown {
			s.HideWindow = true
			s.MesHideTemp()
		}
	case KeyPageUp:
		s.OpenBacklog()
	case KeyEscape:
		if s.Mouse.menuFlag() {
			s.OpenContextMenu()
		} else {
			s.Mouse.clickTime = s.Now()
			s.Mouse.click = 1
		}
	default:
		s.key = struct {
			code  uint8
			time  uint64
			valid bool
		}{code: key.Code(), time: s.Now(), valid: true}
	}
}

// KeyInput 返回最近 200ms 内按下的键码并清除。
func (s *System) KeyInput() uint8 {
	now := s.Now()
	code := uint8(0)
	if s.key.valid && now-s.key.time < 200 {
		code = s.key.code
	}
	s.key.valid = false
	return code
}

// TextInput 把 IME 文字交给改名框。
func (s *System) TextInput(text string) {
	if s.NameInput != nil {
		s.nameInputText(text)
	}
}

// CheckSkip 返回是否处于快进。
func (s *System) CheckSkip() bool {
	return (s.SkipKey || s.SkipMode) && s.SkipEnabled
}

// ---- 历史回想 -----------------------------------------------------------------

// RecordBacklog 把完成的一页加入历史。
func (s *System) RecordBacklog(text []byte) {
	hasText := false
	for _, b := range text {
		if b != 0xfe && b != 0xff && b != 0x0d && b != 0x00 {
			hasText = true
			break
		}
	}
	if !hasText {
		return
	}
	page := BacklogPage{Text: append([]byte(nil), text...), Valid: true}
	if s.lastVoice != nil {
		voice := *s.lastVoice
		page.Voice = &voice
		s.lastVoice = nil
	}
	if len(s.Backlog) > 0 {
		last := &s.Backlog[len(s.Backlog)-1]
		if string(last.Text) == string(page.Text) {
			if last.Voice == nil {
				last.Voice = page.Voice
			}
			return
		}
	}
	s.Backlog = append(s.Backlog, page)
	if len(s.Backlog) > backlogPages {
		s.Backlog = s.Backlog[1:]
	}
}

// OpenBacklog 打开历史回想(只在玩家可操作时提供)。
func (s *System) OpenBacklog() {
	current := append([]byte(nil), s.Mes.Buf[:min(s.Mes.Ptr, len(s.Mes.Buf))]...)
	s.RecordBacklog(current)
	if len(s.Backlog) > 0 && s.Menu == nil && s.NameInput == nil {
		index := len(s.Backlog) - 1
		s.BacklogView = &index
	}
}

// ReplayVoice 重播一条语音。
func (s *System) ReplayVoice(id int32) {
	s.Sound.KoePlay(s.Ini(), s.Version, id)
}

// Wheel 处理滚轮:向上打开/回翻历史,向下翻页并最终关闭。
func (s *System) Wheel(up bool) {
	if s.BacklogView == nil {
		if up {
			s.OpenBacklog()
		}
		return
	}
	page := *s.BacklogView
	if up {
		if page > 0 {
			page--
		}
	} else if page+1 < len(s.Backlog) {
		page++
	} else {
		s.BacklogView = nil
		return
	}
	s.BacklogView = &page
}

// MouseClickForScript 给脚本一个焦点在文本框里也能看到的左键点击。
func (s *System) MouseClickForScript() {
	s.Mouse.clickTime = s.Now()
	s.Mouse.click = 0
}

// ---- 文件 -------------------------------------------------------------------

// LoadImage 按 PDT 路由读取并解码一张图。
func (s *System) LoadImage(name string) *pdt.Image {
	name = trimNameEnd(name)
	bytes, err := s.Game.Resources.Read("PDT", name)
	if err != nil {
		return nil
	}
	image, err := pdt.Decode(bytes)
	if err != nil {
		s.Warn("PDT " + name + ": " + err.Error())
		return nil
	}
	return &image
}

// trimNameEnd 去掉名字尾部的空格和 NUL(原版用固定长度字段)。
func trimNameEnd(name string) string {
	end := len(name)
	for end > 0 && (name[end-1] == ' ' || name[end-1] == 0) {
		end--
	}
	return name[:end]
}

// isWorkingName 判断 `*`/`?` 工作图名。
func isWorkingName(name []byte) bool {
	return len(name) > 0 && (name[0] == '*' || name[0] == '?')
}

// MarkCG 在载入 CG 时更新鉴赏解锁位。
func (s *System) MarkCG(name string) {
	for i := range s.Cgm.Entries {
		if equalFoldASCII(s.Cgm.Entries[i].Name, trimNameEnd(name)) {
			s.Flags.SetBit(s.Cgm.Entries[i].Flag, true)
			return
		}
	}
}

// ---- 屏幕宏 -----------------------------------------------------------------

// StackMacro 记录一条可重放的绘制宏(读档后重建画面用)。
func (s *System) StackMacro(item savedata.MacroItem) {
	s.macros = append(s.macros, item)
	if len(s.macros) > savedata.MaxMacros {
		s.macros = s.macros[1:]
	}
}

// MacroCount 返回宏条数。
func (s *System) MacroCount() int32 { return int32(len(s.macros)) }

// RedrawMacros 按记录的宏重建画面。
func (s *System) RedrawMacros() {
	macros := append([]savedata.MacroItem(nil), s.macros...)
	for _, item := range macros {
		a := &item.Args
		file := func(index int) string {
			if index < len(item.Files) {
				return nls.Decode(item.Files[index])
			}
			return ""
		}
		switch item.Cmd {
		case 0x00:
			image := s.loadNamed(file(0))
			s.Gfx.LoadFile(image, 1)
			s.Gfx.MaskCopy(pdtmgr.NewRect(a[0], a[1], a[2], a[3]), 1, a[4], a[5], 0, 0)
		case 0x02:
			image := s.loadNamed(file(0))
			s.Gfx.LoadFile(image, a[26])
		case 0x32:
			colour := [3]int32{(a[24] >> 16) & 255, (a[24] >> 8) & 255, a[24] & 255}
			s.Gfx.FillRect(pdtmgr.NewRect(a[26], a[27], a[28], a[29]), a[30], colour)
		case 0x4c:
			s.Gfx.FadeColor(pdtmgr.NewRect(a[26], a[27], a[28], a[29]), a[30],
				[3]int32{a[31], a[32], a[33]}, a[34])
		case 0x64:
			s.Gfx.Copy(pdtmgr.NewRect(a[26], a[27], a[28], a[29]), a[30], a[31], a[32], a[33], a[34])
		case 0x66:
			s.Gfx.MaskCopy(pdtmgr.NewRect(a[26], a[27], a[28], a[29]), a[30], a[31], a[32], a[33], a[34])
		case 0x68:
			colour := [3]int32{(a[34] >> 16) & 255, (a[34] >> 8) & 255, a[34] & 255}
			s.Gfx.ColorKeyCopy(pdtmgr.NewRect(a[26], a[27], a[28], a[29]), a[30], a[31], a[32], a[33], colour)
		case 0x6a:
			s.Gfx.Swap(pdtmgr.NewRect(a[26], a[27], a[28], a[29]), a[30], a[31], a[32], a[33])
		case 0x96, 0x97:
			if item.Cmd == 0x96 {
				image := s.loadNamed(file(0))
				s.Gfx.LoadBaseFile(image, 1)
			} else {
				source, _ := strconv.Atoi(trimNameEnd(file(0)))
				s.Gfx.AllCopy(int32(source), 1, 0)
			}
			for layer := 1; layer < len(item.Files); layer++ {
				name := file(layer)
				image := s.LoadImage(name)
				if image == nil {
					continue
				}
				base := 26 + (layer-1)*8
				if base < len(a) && a[base] == 2 {
					s.Gfx.LoadCopy(image, pdtmgr.NewRect(a[base+1], a[base+2], a[base+3], a[base+4]),
						a[base+5], a[base+6], 1)
				} else {
					s.Gfx.LoadCopy(image, pdtmgr.Full(), 0, 0, 1)
				}
			}
			s.Gfx.MaskCopy(pdtmgr.Full(), 1, 0, 0, 0, 0)
		}
	}
}

// loadNamed 是 `*`/`?` 工作图名返回 nil 的 LoadImage。
func (s *System) loadNamed(name string) *pdt.Image {
	if isWorkingName([]byte(name)) {
		return nil
	}
	return s.LoadImage(name)
}

// findFile 在 root 下逐段大小写不敏感地查 dir/name(dir 可含 /、\ 或 :)。
//
// 与 sound 包的同名逻辑分开实现,是为了不让 runtime 依赖 sound 的内部
// 工具;两者都只是 resource.FindComponent 的薄封装。
func findFile(root, dir, name string) string {
	current := root
	for _, component := range strings.FieldsFunc(dir, func(r rune) bool {
		return r == '/' || r == '\\' || r == ':'
	}) {
		next, ok := resource.FindComponent(current, component)
		if !ok {
			return ""
		}
		current = next
	}
	path, ok := resource.FindComponent(current, name)
	if !ok {
		return ""
	}
	return path
}

// ---- 脚本 PDT 操作 -------------------------------------------------------------

// SnrScreenFade 是 0x13 淡入淡出的单步。
func (s *System) SnrScreenFade(cmd uint8, count int32, colour [3]int32) {
	if count == 0 {
		item := savedata.NewMacroItem(0x32)
		item.Args[24] = (colour[0] << 16) | (colour[1] << 8) | colour[2]
		copy(item.Args[26:31], []int32{0, 0, 639, 479, 0})
		s.StackMacro(item)
	}
	s.ScreenFade(cmd, count, colour)
}

// ScreenFade 是 16 个有序抖动相位之一(0x10/0x11 的即时变体直接整屏填色)。
func (s *System) ScreenFade(cmd uint8, count int32, colour [3]int32) {
	xTable := [16]int32{0, 2, 0, 2, 1, 3, 1, 3, 0, 2, 0, 2, 1, 3, 1, 3}
	yTable := [16]int32{0, 2, 2, 0, 1, 3, 3, 1, 1, 3, 3, 1, 0, 2, 2, 0}
	c := [3]byte{byte(clamp32(colour[0], 0, 255)), byte(clamp32(colour[1], 0, 255)), byte(clamp32(colour[2], 0, 255))}
	display := s.Gfx.Display()
	if cmd == 0x10 || cmd == 0x11 {
		for i := 0; i+2 < len(display.RGB); i += 3 {
			copy(display.RGB[i:i+3], c[:])
		}
	} else {
		phase := int(clamp32(count, 0, 15))
		for y := yTable[phase]; y < buffer.ScreenH; y += 4 {
			for x := xTable[phase]; x < buffer.ScreenW; x += 4 {
				display.SetPixel(display.At(x, y), c)
			}
		}
	}
	s.Gfx.PresentAll()
}

// SnrLoadFile 装载一张图到指定缓冲(并记录宏)。
func (s *System) SnrLoadFile(name []byte, destination int32) {
	text := nls.Decode(name)
	item := savedata.NewMacroItem(0x02)
	item.Files = append(item.Files, append([]byte(nil), name...))
	item.Args[26] = destination
	s.StackMacro(item)
	image := s.loadNamed(text)
	if image != nil || isWorkingName(name) {
		s.Gfx.LoadFile(image, destination)
	}
	s.MarkCG(text)
}

// SnrLoadEffect 把图装进缓冲 1,之后由过渡效果揭示。
func (s *System) SnrLoadEffect(name []byte, e *effect.Effect) {
	text := nls.Decode(name)
	item := savedata.NewMacroItem(0x00)
	item.Files = append(item.Files, append([]byte(nil), name...))
	copy(item.Args[:15], []int32{
		e.Sx1, e.Sy1, e.Sx2, e.Sy2, e.Dx, e.Dy, int32(e.StepTime), e.Cmd, e.Mask,
		e.Arg1, e.Arg2, e.Arg3, e.Step, e.Arg5, e.Arg6,
	})
	s.StackMacro(item)
	image := s.loadNamed(text)
	if image != nil || isWorkingName(name) {
		s.Gfx.LoadFile(image, 1)
	}
	s.MarkCG(text)
}

// SnrMultiLoadFile 是多层图像的底图。
func (s *System) SnrMultiLoadFile(name []byte) {
	text := nls.Decode(name)
	item := savedata.NewMacroItem(0x96)
	item.Files = append(item.Files, append([]byte(nil), name...))
	s.pendingMacro = &item
	image := s.loadNamed(text)
	s.Gfx.LoadBaseFile(image, 1)
	s.MarkCG(text)
}

// SnrMultiLoadPdt 以已有缓冲作为多层底图。
func (s *System) SnrMultiLoadPdt(source int32) {
	item := savedata.NewMacroItem(0x97)
	item.Files = append(item.Files, []byte(strconv.Itoa(int(source))))
	s.pendingMacro = &item
	s.Gfx.AllCopy(source, 1, 0)
}

// SnrLoadCopy 是 0x0b 多层里的一层。
func (s *System) SnrLoadCopy(name []byte, rect pdtmgr.Rect, dx, dy int32, destination int32, method uint8) {
	text := nls.Decode(name)
	if s.pendingMacro != nil {
		item := s.pendingMacro
		layer := len(item.Files) - 1
		item.Files = append(item.Files, append([]byte(nil), name...))
		base := 26 + layer*8
		if base+7 < len(item.Args) {
			if method == 1 {
				item.Args[base] = 0
			} else {
				item.Args[base] = 2
				copy(item.Args[base+1:base+7], []int32{rect.X1, rect.Y1, rect.X2, rect.Y2, dx, dy})
			}
		}
	}
	if image := s.loadNamed(text); image != nil {
		s.Gfx.LoadCopy(image, rect, dx, dy, destination)
	}
	s.MarkCG(text)
}

// SnrCommitMulti 提交挂起的多层宏。
func (s *System) SnrCommitMulti() {
	if s.pendingMacro != nil {
		s.StackMacro(*s.pendingMacro)
		s.pendingMacro = nil
	}
}

func (s *System) copyMacro(cmd int32, rect pdtmgr.Rect, source, dx, dy, destination, extra int32) {
	item := savedata.NewMacroItem(cmd)
	copy(item.Args[26:35], []int32{rect.X1, rect.Y1, rect.X2, rect.Y2, source, dx, dy, destination, extra})
	s.StackMacro(item)
}

// SnrCopy 拷贝并记录宏。
func (s *System) SnrCopy(rect pdtmgr.Rect, source, dx, dy, destination, fade int32) {
	s.copyMacro(0x64, rect, source, dx, dy, destination, fade)
	s.Gfx.Copy(rect, source, dx, dy, destination, fade)
}

// SnrMaskCopy 掩码拷贝并记录宏。
func (s *System) SnrMaskCopy(rect pdtmgr.Rect, source, dx, dy, destination, fade int32) {
	s.copyMacro(0x66, rect, source, dx, dy, destination, fade)
	s.Gfx.MaskCopy(rect, source, dx, dy, destination, fade)
}

// SnrColorKeyCopy 色键拷贝并记录宏。
func (s *System) SnrColorKeyCopy(rect pdtmgr.Rect, source, dx, dy, destination int32, key [3]int32) {
	s.copyMacro(0x68, rect, source, dx, dy, destination, (key[0]<<16)|(key[1]<<8)|key[2])
	s.Gfx.ColorKeyCopy(rect, source, dx, dy, destination, key)
}

// SnrSwap 交换两块区域并记录宏。
func (s *System) SnrSwap(rect pdtmgr.Rect, source, dx, dy, destination int32) {
	s.copyMacro(0x6a, rect, source, dx, dy, destination, 0)
	s.Gfx.Swap(rect, source, dx, dy, destination)
}

// SnrAllCopy 整缓冲拷贝并记录宏。
func (s *System) SnrAllCopy(source, destination, fade int32) {
	s.copyMacro(0x64, pdtmgr.Full(), source, 0, 0, destination, fade)
	s.Gfx.AllCopy(source, destination, fade)
}

// SnrFillRect 填色并记录宏。
func (s *System) SnrFillRect(rect pdtmgr.Rect, buf int32, colour [3]int32) {
	item := savedata.NewMacroItem(0x32)
	item.Args[24] = (colour[0] << 16) | (colour[1] << 8) | colour[2]
	copy(item.Args[26:31], []int32{rect.X1, rect.Y1, rect.X2, rect.Y2, buf})
	s.StackMacro(item)
	s.Gfx.FillRect(rect, buf, colour)
}

// SnrClearRect 只填颜色(不动掩码)并记录宏。
func (s *System) SnrClearRect(rect pdtmgr.Rect, buf int32, colour [3]int32) {
	item := savedata.NewMacroItem(0x32)
	item.Args[24] = (colour[0] << 16) | (colour[1] << 8) | colour[2]
	copy(item.Args[26:31], []int32{rect.X1, rect.Y1, rect.X2, rect.Y2, buf})
	s.StackMacro(item)
	s.Gfx.ClearRect(rect, buf, colour)
}

// SnrFadeColor 渐变颜色并记录宏。
func (s *System) SnrFadeColor(rect pdtmgr.Rect, buf int32, colour [3]int32, count int32) {
	item := savedata.NewMacroItem(0x4c)
	copy(item.Args[26:35], []int32{rect.X1, rect.Y1, rect.X2, rect.Y2, buf, colour[0], colour[1], colour[2], count})
	s.StackMacro(item)
	s.Gfx.FadeColor(rect, buf, colour, count)
}

// ---- 过渡效果 -----------------------------------------------------------------

// CopySel 返回从缓冲 1 播到 0 的 #SEL 预设。
func (s *System) CopySel(index int32) effect.Effect {
	return s.Ini().SelAt(index, s.Now())
}

// RunEffect 推进脚本当前过渡效果一步。
func (s *System) RunEffect(e *effect.Effect) {
	if e.Active() {
		s.Mouse.StartPdtDraw()
	}
	now := s.Now()
	skip := s.CheckSkip()
	runner := s.EffectRunner
	rng := s.rng
	random := func(n int32) int32 {
		rng = rng*6364136223846793005 + 1442695040888963407
		if n <= 0 {
			return 0
		}
		return int32((rng >> 33) % uint64(n))
	}
	runner.Step(e, s.Gfx, now, skip, random)
	s.rng = rng
	s.EffectRunner = runner
}

// WindowInEffect 推进书本模式的窗口淡入淡出。
func (s *System) WindowInEffect() bool {
	if !s.WindowEffect.Active() {
		return false
	}
	s.Mouse.StartPdtDraw()
	now := s.Now()
	skip := s.CheckSkip()
	e := s.WindowEffect
	runner := s.windowRunner
	runner.Step(&e, s.Gfx, now, skip, func(int32) int32 { return 0 })
	s.windowRunner = runner
	s.WindowEffect = e
	return true
}

// ---- 画面震动 -----------------------------------------------------------------

// ShakeSetup 开始一个震动模式。
func (s *System) ShakeSetup(pattern int32) {
	s.shake = Shake{pattern: int(clamp32(pattern, 0, 15)), base: s.Now()}
}

// ShakeStep 推进一步;模式走完返回 true。
func (s *System) ShakeStep() bool {
	now := s.Now()
	if now-s.shake.base > s.shake.time || s.CheckSkip() {
		steps := s.Ini().Shake
		if s.shake.pattern >= len(steps) {
			s.shake.offset = nil
			return true
		}
		if s.shake.count >= len(steps[s.shake.pattern]) || s.CheckSkip() {
			s.shake.offset = nil
			return true
		}
		step := steps[s.shake.pattern][s.shake.count]
		s.shake.base = now
		s.shake.time = uint64(max32(step[2], 0))
		offset := [2]int32{step[0], step[1]}
		s.shake.offset = &offset
		s.shake.count++
	}
	return false
}

// ShakeOffset 返回当前震动偏移。
func (s *System) ShakeOffset() (int32, int32) {
	if s.shake.offset == nil {
		return 0, 0
	}
	return s.shake.offset[0], s.shake.offset[1]
}

func clamp32(value, low, high int32) int32 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

func max32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}
