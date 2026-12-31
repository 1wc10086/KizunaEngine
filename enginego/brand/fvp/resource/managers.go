package resource

import (
	"fmt"
	"sort"
)

// 小管理器：Flag / Color / History / Gaiji / 计时器 (命名 + 16 槽) / 输入 / 窗口。
// 均照 subsystem/resources/ 对应 Rust 文件的字段与整数语义移植。

// --- FlagManager (flag_manager.rs)：页 id → 单字节位图，bit 位置即 pos ---

// FlagManager 是标志位存储。Flags 可直接被 session 检查/快照。
type FlagManager struct {
	Flags map[uint8]uint8
	Revision uint64
}

// NewFlagManager 建空标志表。
func NewFlagManager() *FlagManager { return &FlagManager{Flags: make(map[uint8]uint8)} }

// Set 置/清 id 页的 pos 位 (pos>=8 时 Rust 的 1<<pos 溢出 u8 的行为未定义，本包钳到低三位)。
func (fm *FlagManager) Set(id, pos uint8, on bool) {
	if fm.Flags == nil {
		fm.Flags = make(map[uint8]uint8)
	}
	f := fm.Flags[id]
	if on {
		f |= 1 << (pos & 7)
	} else {
		f &^= 1 << (pos & 7)
	}
	if f != fm.Flags[id] {
		fm.Flags[id] = f
		fm.Revision++
	}
}

// Get 查 id 页 pos 位。
func (fm *FlagManager) Get(id, pos uint8) bool {
	if fm == nil || fm.Flags == nil {
		return false
	}
	return fm.Flags[id]&(1<<(pos&7)) != 0
}

// SetFlag 是 Rust 名别名 (set_flag)。
func (fm *FlagManager) SetFlag(id, pos uint8, on bool) { fm.Set(id, pos, on) }

// GetFlag 是 Rust 名别名 (get_flag)。
func (fm *FlagManager) GetFlag(id, pos uint8) bool { return fm.Get(id, pos) }

// SnapshotMap 返回 Flags 的值拷贝。
func (fm *FlagManager) SnapshotMap() map[uint8]uint8 {
	out := make(map[uint8]uint8, len(fm.Flags))
	for k, v := range fm.Flags {
		out[k] = v
	}
	return out
}

// RestoreMap 以值拷贝替换 Flags。
func (fm *FlagManager) RestoreMap(m map[uint8]uint8) {
	fm.Revision++
	fm.Flags = make(map[uint8]uint8, len(m))
	for k, v := range m {
		fm.Flags[k] = v
	}
}

// --- ColorManager (color_manager.rs)：256 项，1=黑 2=白 预置 ---

// ColorItem 是单色 (R,G,B,A 直通通道 0..255)。
type ColorItem struct {
	R, G, B, A uint8
}

// ColorBlack 是预置黑 (A=0xFF)。
func ColorBlack() ColorItem { return ColorItem{R: 0, G: 0, B: 0, A: 0xFF} }

// ColorWhite 是预置白 (A=0xFF)。
func ColorWhite() ColorItem { return ColorItem{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF} }

// Uint32 返回 0xAARRGGBB。
func (c ColorItem) Uint32() uint32 {
	return uint32(c.A)<<24 | uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
}

// ColorItemFromUint32 从 0xAARRGGBB 解包。
func ColorItemFromUint32(v uint32) ColorItem {
	return ColorItem{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: uint8(v >> 24)}
}

// ColorManager 持有 256 色表。Var 为可选的全局变量读取回调 (全局 5..8，见 TileColor 的 tile=-1 分支)；
// Var 为 nil 时 TileColor(-1) 取 SetTileGlobals 设定的 tileGlobal 值 (默认全 0)。
type ColorManager struct {
	Entries [256]ColorItem
	Var     func(idx int32) int32

	tileGlobal [4]uint8 // R,G,B,A (全局 5,6,7,8 的低字节)
}

// NewColorManager 建表并预置 [1]=黑、[2]=白。
func NewColorManager() *ColorManager {
	cm := &ColorManager{}
	cm.Entries[1] = ColorBlack()
	cm.Entries[2] = ColorWhite()
	return cm
}

// Entry 返回 id 项的可写指针 (Rust get_entry_mut)。
func (cm *ColorManager) Entry(id uint8) *ColorItem { return &cm.Entries[id] }

// GetEntry 返回 id 项的值拷贝。
func (cm *ColorManager) GetEntry(id uint8) ColorItem { return cm.Entries[id] }

// SetTileGlobals 设定 tile=-1 时的四通道 (Rust 全局 5..8 的低字节)。
func (cm *ColorManager) SetTileGlobals(r, g, b, a uint8) {
	cm.tileGlobal = [4]uint8{r, g, b, a}
}

// TileColor 返回 tile 的颜色：tile==-1 时绕调色板，取全局 5..8 低字节
// (Rust tile_color：Var 优先，否则最近一次 SetTileGlobals)；其他 tile(含负值)按 uint8 索引映进表。
func (cm *ColorManager) TileColor(tile int16) ColorItem {
	if tile == -1 {
		if cm.Var != nil {
			return ColorItem{
				R: uint8(cm.Var(5)), G: uint8(cm.Var(6)),
				B: uint8(cm.Var(7)), A: uint8(cm.Var(8)),
			}
		}
		return ColorItem{R: cm.tileGlobal[0], G: cm.tileGlobal[1], B: cm.tileGlobal[2], A: cm.tileGlobal[3]}
	}
	return cm.Entries[uint8(tile)]
}

// --- HistoryManager (history_manager.rs)：最新在前、上限 100 ---

// HistoryFunction 选取历史项的字段 (0 Name, 1 Content, 2 Voice)。
type HistoryFunction int32

const (
	HistoryName    HistoryFunction = 0
	HistoryContent HistoryFunction = 1
	HistoryVoice   HistoryFunction = 2
)

// HistoryFunctionFromInt32 非法值回落为错误 (Rust TryFrom)。
func HistoryFunctionFromInt32(v int32) (HistoryFunction, error) {
	switch HistoryFunction(v) {
	case HistoryName, HistoryContent, HistoryVoice:
		return HistoryFunction(v), nil
	default:
		return 0, fmt.Errorf("resource: invalid HistoryFunction %d", v)
	}
}

// HistoryEntry 是单条回想项 (Rust Option 三字段，本包以 Has* 保留 None 语义)。
type HistoryEntry struct {
	Name       string
	Content    string
	Voice      int32
	HasName    bool
	HasContent bool
	HasVoice   bool
}

// HistoryManager 持有历史与当前在攒的一条 (Set*→Push)。
type HistoryManager struct {
	Entries []HistoryEntry // [0] 最新
	Current HistoryEntry
}

// NewHistoryManager 建空历史管理器。
func NewHistoryManager() *HistoryManager { return &HistoryManager{} }

// SetName 攒当前条的名字。
func (hm *HistoryManager) SetName(name string) {
	hm.Current.Name = name
	hm.Current.HasName = true
}

// SetContent 攒当前条的正文。
func (hm *HistoryManager) SetContent(content string) {
	hm.Current.Content = content
	hm.Current.HasContent = true
}

// SetVoice 攒当前条的语音 id。
func (hm *HistoryManager) SetVoice(voice int32) {
	hm.Current.Voice = voice
	hm.Current.HasVoice = true
}

// Push 把当前条插入队首，超 100 截断，并清空当前条 (Rust push)。
func (hm *HistoryManager) Push() {
	hm.Entries = append([]HistoryEntry{hm.Current}, hm.Entries...)
	if len(hm.Entries) > 100 {
		hm.Entries = hm.Entries[:100]
	}
	hm.Current = HistoryEntry{}
}

// Len 历史条数。
func (hm *HistoryManager) Len() int { return len(hm.Entries) }

// Get 按 id (0=最新) 取整条。
func (hm *HistoryManager) Get(id uint32) (HistoryEntry, bool) {
	if int(id) < len(hm.Entries) {
		return hm.Entries[id], true
	}
	return HistoryEntry{}, false
}

// GetName 取名字；条不存在或未攒过名返回 ("",false) (字面量直构且 Name 非空时亦认可)。
func (hm *HistoryManager) GetName(id uint32) (string, bool) {
	e, ok := hm.Get(id)
	if !ok {
		return "", false
	}
	if e.HasName || e.Name != "" {
		return e.Name, true
	}
	return "", false
}

// GetContent 取正文，语义同 GetName。
func (hm *HistoryManager) GetContent(id uint32) (string, bool) {
	e, ok := hm.Get(id)
	if !ok {
		return "", false
	}
	if e.HasContent || e.Content != "" {
		return e.Content, true
	}
	return "", false
}

// GetVoice 取语音 id，语义同 GetName。
func (hm *HistoryManager) GetVoice(id uint32) (int32, bool) {
	e, ok := hm.Get(id)
	if !ok || !(e.HasVoice || e.Voice != 0) {
		return 0, false
	}
	return e.Voice, true
}

// CaptureSnapshot 值拷贝 (Entries+Current)。
func (hm *HistoryManager) CaptureSnapshot() (entries []HistoryEntry, current HistoryEntry) {
	return append([]HistoryEntry(nil), hm.Entries...), hm.Current
}

// RestoreSnapshot 值拷贝恢复。
func (hm *HistoryManager) RestoreSnapshot(entries []HistoryEntry, current HistoryEntry) {
	hm.Entries = append([]HistoryEntry(nil), entries...)
	hm.Current = current
}

// --- GaijiManager (gaiji_manager.rs)：key → size → item，Get=Exact 否则 Nearest ---

// GaijiItem 是单个外字图形 (GraphBuff 指针，共享所有权)。
type GaijiItem struct {
	Key     string
	Size    uint8
	Texture *GraphBuff
}

// GaijiManager 是外字表。
type GaijiManager struct {
	items map[string]map[uint8]*GaijiItem
}

// NewGaijiManager 建空表。
func NewGaijiManager() *GaijiManager {
	return &GaijiManager{items: make(map[string]map[uint8]*GaijiItem)}
}

// Set/SetGaiji 登记 (key,size) 的图形，覆盖同键。
func (gm *GaijiManager) Set(key string, size uint8, tex *GraphBuff) {
	if gm.items == nil {
		gm.items = make(map[string]map[uint8]*GaijiItem)
	}
	if gm.items[key] == nil {
		gm.items[key] = make(map[uint8]*GaijiItem)
	}
	gm.items[key][size] = &GaijiItem{Key: key, Size: size, Texture: tex}
}

// SetGaiji 是 Rust 名别名。
func (gm *GaijiManager) SetGaiji(key string, size uint8, tex *GraphBuff) { gm.Set(key, size, tex) }

// GetExact 精确取 (key,size)。
func (gm *GaijiManager) GetExact(key string, size uint8) (*GaijiItem, bool) {
	if gm == nil || gm.items == nil {
		return nil, false
	}
	bySize := gm.items[key]
	if bySize == nil {
		return nil, false
	}
	it, ok := bySize[size]
	return it, ok
}

// GetNearest 取 size 差最小者 (同差时取小 size，照 Rust BTreeMap 升序严格小于比较)。
func (gm *GaijiManager) GetNearest(key string, size uint8) (*GaijiItem, bool) {
	if gm == nil || gm.items == nil {
		return nil, false
	}
	bySize := gm.items[key]
	if len(bySize) == 0 {
		return nil, false
	}
	sizes := make([]int, 0, len(bySize))
	for s := range bySize {
		sizes = append(sizes, int(s))
	}
	sort.Ints(sizes)
	var best *GaijiItem
	bestDelta := 0xFFFF
	for _, s := range sizes {
		d := int(s) - int(size)
		if d < 0 {
			d = -d
		}
		if d < bestDelta {
			bestDelta = d
			best = bySize[uint8(s)]
		}
	}
	return best, best != nil
}

// Get 先精确后最近。
func (gm *GaijiManager) Get(key string, size uint8) (*GaijiItem, bool) {
	if it, ok := gm.GetExact(key, size); ok {
		return it, true
	}
	return gm.GetNearest(key, size)
}

// GetTexture 是 Get 的图形便捷版 (Rust get_texture)。
func (gm *GaijiManager) GetTexture(key string, size uint8) (*GraphBuff, bool) {
	it, ok := gm.Get(key, size)
	if !ok {
		return nil, false
	}
	return it.Texture, true
}

// GaijiSnapshotEntry 是外字存档项 (GraphSnapshot 经 VFS 重建)。
type GaijiSnapshotEntry struct {
	Key     string
	Size    uint8
	Texture GraphSnapshot
}

// CaptureSnapshot 导出全部条目 (顺序不限)。
func (gm *GaijiManager) CaptureSnapshot() []GaijiSnapshotEntry {
	var out []GaijiSnapshotEntry
	for key, bySize := range gm.items {
		for size, it := range bySize {
			entry := GaijiSnapshotEntry{Key: key, Size: size}
			if it.Texture != nil {
				entry.Texture = it.Texture.CloneHeader()
			}
			out = append(out, entry)
		}
	}
	return out
}

// ApplySnapshot 清表并逐条经 VFS 重建图形；任一条失败返回错误 (已建部分保留)。
func (gm *GaijiManager) ApplySnapshot(entries []GaijiSnapshotEntry, vfs *VFS) error {
	gm.items = make(map[string]map[uint8]*GaijiItem)
	for _, e := range entries {
		gb := NewGraphBuff()
		if err := gb.ApplySnapshot(e.Texture, vfs); err != nil {
			return err
		}
		gm.Set(e.Key, e.Size, gb)
	}
	return nil
}

// --- 命名计时器 (time.rs Timers)：秒为单位的 float 计时 ---

// Timer 是单个命名计时器 (Manual 到点停 / Cyclic 环绕计圈)。
type Timer struct {
	Elapsed float32 // 当前周期已过 (秒)
	Total   float32 // 周期总长 (秒)
	Cycle   bool    // true=Cyclic
	Ended   bool

	running bool
	cycles  int // 自上次 CycleCount 取走以来累计的圈数
}

// TimerManager 是命名计时器表 (Rust Timers)。
type TimerManager struct {
	Timers map[string]*Timer
}

// NewTimerManager 建空表。
func NewTimerManager() *TimerManager { return &TimerManager{Timers: make(map[string]*Timer)} }

// Add 新建计时器 (同名已存在报错，Rust add_timer 的 TimerAlreadyExists)。
func (tm *TimerManager) Add(name string, total float32, cycle bool) error {
	if tm.Timers == nil {
		tm.Timers = make(map[string]*Timer)
	}
	if _, ok := tm.Timers[name]; ok {
		return fmt.Errorf("resource: timer %q already exists", name)
	}
	tm.Timers[name] = &Timer{Total: total, Cycle: cycle, running: true}
	return nil
}

// AddTimer 是 Rust 名别名 (add_timer)。
func (tm *TimerManager) AddTimer(name string, total float32, cycle bool) error {
	return tm.Add(name, total, cycle)
}

// Delete 删除计时器，返回是否曾存在 (Rust 缺失时报错，Go 侧以 bool 表达)。
func (tm *TimerManager) Delete(name string) bool {
	if _, ok := tm.Timers[name]; !ok {
		return false
	}
	delete(tm.Timers, name)
	return true
}

// Exists 计时器是否存在。
func (tm *TimerManager) Exists(name string) bool {
	_, ok := tm.Timers[name]
	return ok
}

// GetTimer 取计时器指针，不存在 nil。
func (tm *TimerManager) GetTimer(name string) *Timer { return tm.Timers[name] }

// Get 返回已过秒数与存在性 (契约签名 (float64,bool))。
func (tm *TimerManager) Get(name string) (float64, bool) {
	t, ok := tm.Timers[name]
	if !ok {
		return 0, false
	}
	return float64(t.Elapsed), true
}

// CycleCount 取并清零累计圈数 (Rust cycle())。
func (tm *TimerManager) CycleCount(name string) (int, bool) {
	t, ok := tm.Timers[name]
	if !ok {
		return 0, false
	}
	n := t.cycles
	t.cycles = 0
	return n, true
}

// ResetTimer 重置并重新启动计时器。
func (tm *TimerManager) ResetTimer(name string) bool {
	t, ok := tm.Timers[name]
	if !ok {
		return false
	}
	t.running = true
	t.Elapsed = 0
	t.Ended = false
	t.cycles = 0
	return true
}

// Tick 以毫秒步推进全部计时器 (Manual 到 Total 停并标 Ended；Cyclic 按 Rust 公式
// cycles += (cur+dt)/Total、cur = (cur+dt)%Total，Total<=0 时直接 Ended 防除零)。
func (tm *TimerManager) Tick(dtMS uint32) {
	sec := float32(dtMS) / 1000.0
	for _, t := range tm.Timers {
		if !t.running {
			continue
		}
		if t.Total <= 0 {
			t.Ended = true
			t.running = false
			continue
		}
		if t.Cycle {
			total := t.Elapsed + sec
			t.cycles += int(total / t.Total)
			t.Elapsed = total - float32(int(total/t.Total))*t.Total
			if t.Elapsed < 0 {
				t.Elapsed = 0
			}
			// Rust 用 f32 % 求余，与上式等价 (超大值时下式更稳)
			if t.Elapsed >= t.Total {
				t.Elapsed = t.Total
			}
		} else {
			t.Elapsed += sec
			if t.Elapsed >= t.Total {
				t.running = false
				t.Ended = true
			}
		}
	}
}

// --- 16 槽计时器 (timer_manager.rs TimerManager，脚本 TimerSet/TimerGet 的对象) ---

// SlotTimer 是单槽 (启用/已过 ms/分辨率 ms；Tick 到分辨率处钳停)。
type SlotTimer struct {
	Enabled    bool
	Elapsed    uint32
	Resolution uint32
}

// SlotTimerManager 是 16 槽计时器组，可整体挂起 (TimerSuspend)。
type SlotTimerManager struct {
	Items   [16]SlotTimer
	Suspend bool
}

// NewSlotTimerManager 建 16 槽组。
func NewSlotTimerManager() *SlotTimerManager { return &SlotTimerManager{} }

// LegacyTimerManager 是 SlotTimerManager 的 Rust 名别名类型。
type LegacyTimerManager = SlotTimerManager

// SetEnabled 设槽开关。
func (tm *SlotTimerManager) SetEnabled(i int, on bool) {
	if i >= 0 && i < 16 {
		tm.Items[i].Enabled = on
	}
}

// SetElapsedMs 设槽已过值。
func (tm *SlotTimerManager) SetElapsedMs(i int, v uint32) {
	if i >= 0 && i < 16 {
		tm.Items[i].Elapsed = v
	}
}

// SetResolution 设槽分辨率。
func (tm *SlotTimerManager) SetResolution(i int, v uint32) {
	if i >= 0 && i < 16 {
		tm.Items[i].Resolution = v
	}
}

// GetEnabled 查槽开关。
func (tm *SlotTimerManager) GetEnabled(i int) bool {
	return i >= 0 && i < 16 && tm.Items[i].Enabled
}

// GetElapsedMs 查槽已过值。
func (tm *SlotTimerManager) GetElapsedMs(i int) uint32 {
	if i >= 0 && i < 16 {
		return tm.Items[i].Elapsed
	}
	return 0
}

// GetResolution 查槽分辨率。
func (tm *SlotTimerManager) GetResolution(i int) uint32 {
	if i >= 0 && i < 16 {
		return tm.Items[i].Resolution
	}
	return 0
}

// SetSuspend 整体挂起/恢复。
func (tm *SlotTimerManager) SetSuspend(b bool) { tm.Suspend = b }

// Tick 推进启用槽：Elapsed+dt 超过 Resolution 时钳到 Resolution 并停用 (TimerGet 读数归零的来源)。
func (tm *SlotTimerManager) Tick(dtMS uint32) {
	if tm.Suspend || dtMS == 0 {
		return
	}
	for i := range tm.Items {
		it := &tm.Items[i]
		if !it.Enabled {
			continue
		}
		it.Elapsed += dtMS
		if it.Elapsed > it.Resolution {
			it.Elapsed = it.Resolution
			it.Enabled = false
		}
	}
}

// --- 输入 (input_manager.rs)：位图边沿 + 暂存/冻结两段式 ---

// KeyCode 是 FVP 虚拟键码 (input_manager.rs KeyCode，值即 input_state 的位序)。
type KeyCode int32

const (
	KeyShift      KeyCode = 0
	KeyCtrl       KeyCode = 1
	KeyLeftClick  KeyCode = 2 // 左键与回车共用的虚拟位
	KeyRightClick KeyCode = 3
	KeyMouseLeft  KeyCode = 4
	KeyMouseRight KeyCode = 5
	KeyEsc        KeyCode = 6
	KeyEnter      KeyCode = 7
	KeySpace      KeyCode = 8
	KeyUpArrow    KeyCode = 9
	KeyDownArrow  KeyCode = 10
	KeyLeftArrow  KeyCode = 11
	KeyRightArrow KeyCode = 12
	KeyF1         KeyCode = 13
	KeyF2         KeyCode = 14
	KeyF3         KeyCode = 15
	KeyF4         KeyCode = 16
	KeyF5         KeyCode = 17
	KeyF6         KeyCode = 18
	KeyF7         KeyCode = 19
	KeyF8         KeyCode = 20
	KeyF9         KeyCode = 21
	KeyF10        KeyCode = 22
	KeyF11        KeyCode = 23
	KeyF12        KeyCode = 24
	KeyTab        KeyCode = 25
)

// InputState 是单帧冻结的输入快照 + 暂存层。事件产生 (PressKey/Press/Release/AddWheel)
// 只写暂存，BeginFrame 冻结为本帧可见的 Down/Up/Repeat/Wheel 与 State 位图。
// Down/Up/Repeat bool 镜像的是虚拟左右键位 (LeftClick/RightClick)，鼠标左键即 Down。
type InputState struct {
	MouseX, MouseY               int32
	Down, Up, Repeat             bool  // 本帧边沿 (左虚拟键镜像)
	Wheel                        int32 // 本帧滚轮累积
	ClickMode                    int32 // 鼠标事件入队模式：按下时入队=1，抬起时入队=0 (Rust notify_mouse_*)
	CursorIn                     bool
	CursorX, CursorY             int32
	StateBits                    uint32 // 本帧按下位图 (含虚拟左右键)
	DownBits, UpBits, RepeatBits uint32
	EventQueue                   []int32 // InputGetEvent 队列 (键码值)
	ControlMasked                bool    // 屏蔽 Ctrl 位 (ControlMask)
	ControlPulse                 bool    // ControlPulse 待消费标志

	newBits       uint32
	pendingDown   uint32
	pendingUp     uint32
	pendingRepeat uint32
	pendingWheel  int32
}

func keyBit(code KeyCode) uint32 { return 1 << uint32(code) }

// NewInputState 建空输入状态。
func NewInputState() *InputState { return &InputState{} }

// BeginFrame 冻结暂存为本帧状态并清暂存 (Rust begin_frame)：
// StateBits 由 newBits 计算并补虚拟左右键 (MouseLeft|Enter→LeftClick、MouseRight→RightClick)，
// ControlMasked 时清 Ctrl 位；Wheel 取暂存累积。
func (in *InputState) BeginFrame() {
	in.StateBits = in.newBits
	applyVirtual := func(bits *uint32) {
		*bits &^= keyBit(KeyLeftClick) | keyBit(KeyRightClick)
		if *bits&(keyBit(KeyMouseLeft)|keyBit(KeyEnter)) != 0 {
			*bits |= keyBit(KeyLeftClick)
		}
		if *bits&keyBit(KeyMouseRight) != 0 {
			*bits |= keyBit(KeyRightClick)
		}
	}
	applyVirtual(&in.StateBits)
	if in.ControlMasked {
		in.StateBits &^= keyBit(KeyCtrl)
	}
	in.DownBits = in.pendingDown
	in.UpBits = in.pendingUp
	in.RepeatBits = in.pendingRepeat
	in.Wheel = in.pendingWheel
	in.pendingDown, in.pendingUp, in.pendingRepeat, in.pendingWheel = 0, 0, 0, 0
	// bool 镜像: 左右虚拟键的边沿合并 (任一为真)
	in.Down = in.DownBits&(keyBit(KeyLeftClick)|keyBit(KeyRightClick)) != 0
	in.Up = in.UpBits&(keyBit(KeyLeftClick)|keyBit(KeyRightClick)) != 0
	in.Repeat = in.RepeatBits&(keyBit(KeyLeftClick)|keyBit(KeyRightClick)) != 0
}

// Flash 重置状态机 (InputFlash)：清当前/暂存位图与事件队列，但保留滚轮 (Rust set_flash 原义)。
func (in *InputState) Flash() {
	in.newBits = 0
	in.StateBits = 0
	in.DownBits, in.UpBits, in.RepeatBits = 0, 0, 0
	in.pendingDown, in.pendingUp, in.pendingRepeat = 0, 0, 0
	in.Down, in.Up, in.Repeat = false, false, false
	in.EventQueue = nil
}

// SetMouse 移动 (同步 Mouse 与 Cursor 坐标)。
func (in *InputState) SetMouse(x, y int32) {
	in.MouseX, in.MouseY = x, y
	in.CursorX, in.CursorY = x, y
}

// SetCursorIn 标记光标是否在窗内 (事件的 in_screen 来源)。
func (in *InputState) SetCursorIn(b bool) { in.CursorIn = b }

// latchVirtual 边沿锁存虚拟左右键 (与 Rust latch_virtual_click_edges 同)。
func (in *InputState) latchVirtual(prevBits uint32) {
	left := func(b uint32) bool { return b&(keyBit(KeyMouseLeft)|keyBit(KeyEnter)) != 0 }
	right := func(b uint32) bool { return b&keyBit(KeyMouseRight) != 0 }
	if !left(prevBits) && left(in.newBits) {
		in.pendingDown |= keyBit(KeyLeftClick)
	}
	if left(prevBits) && !left(in.newBits) {
		in.pendingUp |= keyBit(KeyLeftClick)
	}
	if !right(prevBits) && right(in.newBits) {
		in.pendingDown |= keyBit(KeyRightClick)
	}
	if right(prevBits) && !right(in.newBits) {
		in.pendingUp |= keyBit(KeyRightClick)
	}
}

// PressKeyRepeat 键盘按下：置位、边沿入暂存；非 repeat 且码>=2 时入事件队列 (Rust notify_keycode_down)。
func (in *InputState) PressKeyRepeat(code KeyCode, repeat bool) {
	prev := in.newBits
	bit := keyBit(code)
	if in.newBits&bit == 0 {
		in.newBits |= bit
		in.pendingDown |= bit
	}
	in.pendingRepeat |= bit
	in.latchVirtual(prev)
	if !repeat && int32(code) >= 2 {
		in.PushEvent(int32(code))
	}
}

// PressKey 是非 repeat 的键盘按下。
func (in *InputState) PressKey(code KeyCode) { in.PressKeyRepeat(code, false) }

// ReleaseKey 键盘/按键释放：清位并锁存抬起边沿。
func (in *InputState) ReleaseKey(code KeyCode) {
	prev := in.newBits
	bit := keyBit(code)
	if in.newBits&bit != 0 {
		in.newBits &^= bit
		in.pendingUp |= bit
	}
	in.latchVirtual(prev)
}

// Press 鼠标左键按下 (MouseLeft 位)：ClickMode==1 时把 LeftClick 入事件队列 (Rust notify_mouse_down)。
func (in *InputState) Press() {
	prev := in.newBits
	bit := keyBit(KeyMouseLeft)
	if in.newBits&bit == 0 {
		in.newBits |= bit
		in.pendingDown |= bit
	}
	in.latchVirtual(prev)
	if in.ClickMode == 1 {
		in.PushEvent(int32(KeyLeftClick))
	}
}

// Release 鼠标左键抬起：ClickMode==0 时把 LeftClick 入事件队列 (Rust notify_mouse_up)。
func (in *InputState) Release() {
	prev := in.newBits
	bit := keyBit(KeyMouseLeft)
	if in.newBits&bit != 0 {
		in.newBits &^= bit
		in.pendingUp |= bit
	}
	in.latchVirtual(prev)
	if in.ClickMode == 0 {
		in.PushEvent(int32(KeyLeftClick))
	}
}

// PressMouseRight 右键按下 (位图/边沿；事件入队规则同左键镜像，由 session 需要时自理)。
func (in *InputState) PressMouseRight() {
	prev := in.newBits
	if in.newBits&keyBit(KeyMouseRight) == 0 {
		in.newBits |= keyBit(KeyMouseRight)
		in.pendingDown |= keyBit(KeyMouseRight)
	}
	in.latchVirtual(prev)
}

// ReleaseMouseRight 右键抬起。
func (in *InputState) ReleaseMouseRight() {
	prev := in.newBits
	in.newBits &^= keyBit(KeyMouseRight)
	in.pendingUp |= prev & keyBit(KeyMouseRight)
	in.latchVirtual(prev)
}

// AddWheel 累积本帧待冻结的滚轮增量。
func (in *InputState) AddWheel(delta int32) { in.pendingWheel += delta }

// PushEvent 入事件队列尾。
func (in *InputState) PushEvent(code int32) {
	if len(in.EventQueue) < 63 {
		in.EventQueue = append(in.EventQueue, code)
	}
}

// PopEvent 取事件队列首码，无则 false (InputGetEvent)。
func (in *InputState) PopEvent() (int32, bool) {
	if len(in.EventQueue) == 0 {
		return 0, false
	}
	code := in.EventQueue[0]
	in.EventQueue = in.EventQueue[1:]
	return code, true
}

// IsDown 查本帧位图按下。
func (in *InputState) IsDown(code KeyCode) bool { return in.StateBits&keyBit(code) != 0 }

// WasDown 查本帧按下边沿。
func (in *InputState) WasDown(code KeyCode) bool { return in.DownBits&keyBit(code) != 0 }

// WasUp 查本帧抬起边沿。
func (in *InputState) WasUp(code KeyCode) bool { return in.UpBits&keyBit(code) != 0 }

// IsRepeat 查本帧 repeat 位。
func (in *InputState) IsRepeat(code KeyCode) bool { return in.RepeatBits&keyBit(code) != 0 }

// SetControlPulse 置待消费脉冲 (ControlPulse)。
func (in *InputState) SetControlPulse() { in.ControlPulse = true }

// TakeControlPulse 取并清脉冲。
func (in *InputState) TakeControlPulse() bool {
	v := in.ControlPulse
	in.ControlPulse = false
	return v
}

// PeekControlPulse 只看不消费 (文本 reveal 先于运动读它的 Rust 顺序)。
func (in *InputState) PeekControlPulse() bool { return in.ControlPulse }

// --- 窗口 (window.rs)：立即生效的光标/尺寸状态 ---

// WindowState 是窗口逻辑状态 (Rust Window 的 future-settings 在本包立即生效，渲染层自行择帧应用)。
type WindowState struct {
	Width, Height    int
	CursorKind       int32
	CursorVisible    bool
	CursorX, CursorY int32
	DPI              float64 // <=0 视为 1.0
}

// NewWindowState 以像素尺寸建窗口状态 (光标默认可见)。
func NewWindowState(w, h int) *WindowState {
	return &WindowState{Width: w, Height: h, CursorVisible: true, DPI: 1}
}

// Resize 改像素尺寸 (Rust set_dimensions 立即生效版；原版 resize() 是延迟到帧末)。
func (ws *WindowState) Resize(w, h int) { ws.Width, ws.Height = w, h }

// SetCursorKind 设光标种类 id (Rust set_cursor_kind 在原版只映射 Default，本包存原 id 由 session 映射)。
func (ws *WindowState) SetCursorKind(kind int32) { ws.CursorKind = kind }

// SetCursorVisible 设光标可见性。
func (ws *WindowState) SetCursorVisible(b bool) { ws.CursorVisible = b }

// SetCursorPos 设光标逻辑位置。
func (ws *WindowState) SetCursorPos(x, y int32) { ws.CursorX, ws.CursorY = x, y }

// Dims 返回像素尺寸 (width,height)。
func (ws *WindowState) Dims() (int, int) {
	if ws == nil {
		return 0, 0
	}
	return ws.Width, ws.Height
}

// LogicalWidth 返回 DPI 归一宽 (Rust width()：width/dpi 向零截断)。
func (ws *WindowState) LogicalWidth() int { return int(float64(ws.Width) / ws.dpi()) }

// LogicalHeight 返回 DPI 归一高。
func (ws *WindowState) LogicalHeight() int { return int(float64(ws.Height) / ws.dpi()) }

func (ws *WindowState) dpi() float64 {
	if ws.DPI <= 0 {
		return 1
	}
	return ws.DPI
}
