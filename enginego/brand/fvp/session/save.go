// Session snapshots map runtime state to rfvp's portable slot format.
// The legacy gob decoder remains for previously written KZFV saves.
package session

import (
	"bufio"
	"bytes"
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	fvpres "kizuna/enginego/brand/fvp/resource"
	"kizuna/enginego/brand/fvp/rfvpsave"
	fvpscript "kizuna/enginego/brand/fvp/script"
	fvpsys "kizuna/enginego/brand/fvp/syscall"
	"kizuna/enginego/core"
)

const saveMagic = "KZFV1"

// valueDTO 是 script.Value 的可序列化镜像。
type valueDTO struct {
	Kind      int32
	Int       int32
	Float     float32
	Str       string
	ConstAddr uint32
	Table     *tableDTO
	// SavedFrame 的栈帧字段（重建时 Frame 指针的精确类型不可见，只保留数值供诊断，见 valueFromDTO）。
	HasFrame       bool
	FrameStackBase int
	FrameStackPos  int
	FrameRetAddr   int
	FrameArgs      int
}

type tableDTO struct {
	Entries   map[uint32]valueDTO
	Count     uint32
	NextIndex uint32
}

func valueToDTO(v fvpscript.Value, depth int) valueDTO {
	d := valueDTO{Kind: int32(v.Kind), Int: v.Int, Float: v.Float, Str: v.Str, ConstAddr: v.ConstAddr}
	if v.Table != nil && depth < 32 {
		td := &tableDTO{Entries: make(map[uint32]valueDTO, len(v.Table.Entries)), Count: v.Table.Count, NextIndex: v.Table.NextIndex}
		for k, e := range v.Table.Entries {
			td.Entries[k] = valueToDTO(e, depth+1)
		}
		d.Table = td
	}
	if v.Frame != nil {
		d.HasFrame = true
		d.FrameStackBase = v.Frame.StackBase
		d.FrameStackPos = v.Frame.StackPos
		d.FrameRetAddr = v.Frame.ReturnAddr
		d.FrameArgs = v.Frame.Args
	}
	return d
}

func valueFromDTO(d valueDTO) fvpscript.Value {
	v := fvpscript.Value{Kind: fvpscript.ValueKind(d.Kind), Int: d.Int, Float: d.Float, Str: d.Str, ConstAddr: d.ConstAddr}
	if d.Table != nil {
		t := &fvpscript.Table{Entries: make(map[uint32]fvpscript.Value, len(d.Table.Entries)), Count: d.Table.Count, NextIndex: d.Table.NextIndex}
		for k, e := range d.Table.Entries {
			t.Entries[k] = valueFromDTO(e)
		}
		v.Table = t
	}
	// SavedFrame 是 script 包的导出结构体，按 DTO 里的字段原样重建：
	// 栈里的每个调用帧都必须带 Frame 指针，否则恢复后的第一条 ret/retv/init_stack
	// 会因 Frame==nil 直接报错（帧就存在 ContextSnapshot.Stack 里）。
	if d.HasFrame {
		v.Frame = &fvpscript.SavedFrame{
			StackBase:  d.FrameStackBase,
			StackPos:   d.FrameStackPos,
			ReturnAddr: d.FrameRetAddr,
			Args:       d.FrameArgs,
		}
	}
	return v
}

func valuesToDTOs(vs []fvpscript.Value) []valueDTO {
	out := make([]valueDTO, len(vs))
	for i, v := range vs {
		out[i] = valueToDTO(v, 0)
	}
	return out
}

func valuesFromDTOs(ds []valueDTO) []fvpscript.Value {
	out := make([]fvpscript.Value, len(ds))
	for i, d := range ds {
		out[i] = valueFromDTO(d)
	}
	return out
}

// ctxDTO 是 script.ContextSnapshot 的可序列化镜像（Stack 经 valueDTO）。
type ctxDTO struct {
	ID          uint32
	Stack       []valueDTO
	Cursor      int
	StackPos    int
	StackBase   int
	StartAddr   uint32
	ReturnValue valueDTO
	State       uint32
	WaitMS      uint64
	SleepMS     uint64
	ShouldExit  bool
	ShouldBreak bool
}

func ctxToDTO(s fvpscript.ContextSnapshot) ctxDTO {
	return ctxDTO{
		ID: s.ID, Stack: valuesToDTOs(s.Stack), Cursor: s.Cursor, StackPos: s.StackPos,
		StackBase: s.StackBase, StartAddr: s.StartAddr, ReturnValue: valueToDTO(s.ReturnValue, 0),
		State: uint32(s.State), WaitMS: s.WaitMS, SleepMS: s.SleepMS,
		ShouldExit: s.ShouldExit, ShouldBreak: s.ShouldBreak,
	}
}

func ctxFromDTO(d ctxDTO) fvpscript.ContextSnapshot {
	return fvpscript.ContextSnapshot{
		ID: d.ID, Stack: valuesFromDTOs(d.Stack), Cursor: d.Cursor, StackPos: d.StackPos,
		StackBase: d.StackBase, StartAddr: d.StartAddr, ReturnValue: valueFromDTO(d.ReturnValue),
		State: fvpscript.ThreadState(d.State), WaitMS: d.WaitMS, SleepMS: d.SleepMS,
		ShouldExit: d.ShouldExit, ShouldBreak: d.ShouldBreak,
	}
}

type primDTO struct {
	Index int32
	Prim  fvpres.Prim
}

type graphDTO struct {
	Index            int
	Path             string
	OffsetX, OffsetY uint16
	U, V             uint16
	Width, Height    uint16
	Typ              uint16
	Tile             int16
	R, G, B          int16
	// Snapshot 是 GraphBuffSnapshotV1 的路径版快照（含 RGBA/DisplayW/H/LoadKind，见 graph.go）。
	// 新档必填；旧档为 nil 时回退上面的旧头字段（gob 加字段不删字段，旧档照常可解）。
	Snapshot *fvpres.GraphSnapshot
}

type colorDTO struct {
	R, G, B, A uint8
}

// historyDTO 对应 history_manager.rs 的 HistoryEntry（字段是 Option）。
// Has* 是 Option 的存在标志；FlagsValid=false 表示旧档（没有标志位），恢复时按旧行为三项都写。
type historyDTO struct {
	Name       string
	Content    string
	Voice      int32
	HasName    bool
	HasContent bool
	HasVoice   bool
	FlagsValid bool
}

type trackDTO struct {
	Key    int32
	Path   string
	Type   int32
	Volume float64
	IsBGM  bool
	// 以下照 BgmSlotSnapshotV1/SePlayerSnapshotV1 的 playing/pan 字段补全：
	// 旧档没有它们（零值 = 不重播），读档后仍维持旧行为。
	Playing  bool
	Finished bool
	Pan      float64
	HasPan   bool
	Loop     bool
	HasLoop  bool
	Muted    bool
}

// textSlotDTO 是单个文本槽的存档项（TextManagerSnapshotV1.items 的下标化）。
// TextSnapshot 全是导出值字段：字符串/切片由 gob 原生编码，无指针与接口，故直接内嵌。
type textSlotDTO struct {
	Index    int32
	Snapshot fvpres.TextSnapshot
}

// snapshotDTO 是槽存档的 gob 体（内容清单见文件头）。
type snapshotDTO struct {
	GlobalsNonVolatile []valueDTO
	GlobalsVolatile    []valueDTO
	Threads            []ctxDTO
	CurrentThreadID    uint32
	// BreakAll 是 ThreadManager 的全局中断位（thread_break）。它决定主线程重启时
	// 是否继续等待，读档若丢失会让已经该退出的线程重新跑起来。
	BreakAll      bool
	Prims         []primDTO
	Graphs        []graphDTO
	FlagsBitmap   []byte // 2048 bit = 256 字节
	Colors        []colorDTO
	History       []historyDTO // 下标 0=最新（与管理器 Get 语义同序）
	TextCurrent   string
	TextLastPrint string
	// TextSlots 是全部 32 槽的 TextSnapshot（Rust TextManagerSnapshotV1.items），
	// CurrentTextSlot 对应最近一次 TextPrint 的槽。旧档没有这两项，
	// 仍靠 TextCurrent/TextLastPrint 恢复 0 号槽（旧字段保留只为兼容）。
	TextSlots       []textSlotDTO
	CurrentTextSlot int32
	ReadedText      []uint32
	TextWaitThreads [32]uint32
	FontCurrentID   int32
	// 缩略图只存尺寸：World 不持有缩略图像素（SaveThumbToTexture 由宿主绘制），无可存字节。
	ThumbW        int32
	ThumbH        int32
	CursorIndex   int32
	RenderFlag    int32
	CustomRootID  int32
	HasCustomRoot bool
	AudioTracks   []trackDTO
	Title         string
	SceneTitle    string
	Content       string
	// 以下照 MotionManagerSnapshotV1 补齐 (旧档反序列化为零值，恢复时按“有数据才应用”判断)：
	// Parts/外字是带像素的运行时资源，经 VFS 按路径重载；溶解/容器/雪/计时器是纯状态镜像。
	Parts            *fvpres.PartsManagerSnapshot
	Gaiji            []fvpres.GaijiSnapshotEntry
	Dissolve1        *fvpres.DissolveSnapshot
	DissolveMaskPath string
	Dissolve2        *fvpres.Dissolve2Snapshot
	MaskPrim         *fvpres.Prim
	MotionContainers *fvpres.MotionContainersSnapshot
	Snows            []fvpres.SnowSnapshot
	Timers           []fvpres.TimerSnapshot
	SlotTimers       *fvpres.SlotTimerManager
}

// globalDTO 是私有全局档（global.kzv）体：只存易失全局+标志+颜色（照 global_savedata.rs 分工，
// 非易失全局归槽存档，打开时不恢复第一区）。
type globalDTO struct {
	GlobalsVolatile []valueDTO
	FlagsBitmap     []byte
	Colors          []colorDTO
	FontCurrentID   int32
	ThumbW          int32
	ThumbH          int32
	RenderFlag      int32
	// 以下照 GlobalSaveDataV1（global_savedata.rs:20-45/64/83-96/129）补齐。
	// readed_text 沿用本侧已读地址集合（[]uint32；Rust 存位图 Vec<u32>，语义同为已读集合）。
	// cursor/is_first_frame/close_immediate 由 HasRuntimeState 标记是否可信：
	// 旧档没有这些字段，零值会把默认 true 的 CloseImmediate/IsFirstFrame 误设成 false。
	ReadedText       []uint32
	CursorIndex      int32
	IsFirstFrame     bool
	CloseImmediate   bool
	HasRuntimeState  bool
	FontName         string
	NonVolatileCount uint16
	VolatileCount    uint16
}

// slotPath 槽文件路径 savedata_rs/fvp_<slot>.dat。
func (s *Session) slotPath(slot uint32) string {
	return filepath.Join(s.saveDir, fmt.Sprintf("fvp_%d.dat", slot))
}

// readSlotHeader 只读前两行文本（标题/时间）供 Slots() 快速列举，不解 gob 体。
func readSlotHeader(path string) (title, savedAt string, ok bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", false
	}
	defer f.Close()
	r := bufio.NewReader(f)
	magic, err := r.ReadString('\n')
	if err != nil || strings.TrimRight(magic, "\r\n") != saveMagic {
		return "", "", false
	}
	t, err1 := r.ReadString('\n')
	at, err2 := r.ReadString('\n')
	if err1 != nil || err2 != nil {
		return "", "", false
	}
	return strings.TrimRight(t, "\r\n"), strings.TrimRight(at, "\r\n"), true
}

// Slots projects the cached headers used by both the engine menu and Flutter.
func (s *Session) Slots() []core.Slot {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []core.Slot
	for slot, header := range s.slotHeaders {
		savedAt := ""
		if !header.Time.IsZero() {
			savedAt = header.Time.Format(time.RFC3339)
		}
		out = append(out, core.Slot{Index: slot, Title: header.Title, SavedAt: savedAt, Exists: true})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Index < out[j].Index })
	return out
}

func (s *Session) refreshSlotMetaLocked() {
	w := s.world
	if w == nil {
		return
	}
	ids := make(map[uint32]bool)
	for _, dir := range []string{s.saveDir, filepath.Join(s.dataDir, "save")} {
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			name := entry.Name()
			var suffix string
			switch {
			case dir == s.saveDir && strings.HasPrefix(name, "fvp_") && strings.HasSuffix(name, ".dat"):
				suffix = strings.TrimSuffix(strings.TrimPrefix(name, "fvp_"), ".dat")
			case strings.HasPrefix(name, "rfvp_s") && strings.HasSuffix(name, ".bin"):
				suffix = strings.TrimSuffix(strings.TrimPrefix(name, "rfvp_s"), ".bin")
			case strings.HasPrefix(name, "s") && strings.HasSuffix(name, ".bin"):
				suffix = strings.TrimSuffix(strings.TrimPrefix(name, "s"), ".bin")
			}
			if slot, err := strconv.ParseUint(suffix, 10, 16); err == nil && slot < 1000 {
				ids[uint32(slot)] = true
			}
		}
	}
	s.slotHeaders = make(map[uint32]rfvpsave.Header, len(ids))
	w.SlotMeta = make(map[uint32]fvpsys.SlotMeta, len(ids))
	for slot := range ids {
		path := s.resolveSlot(slot)
		var header rfvpsave.Header
		if strings.HasSuffix(path, ".dat") {
			title, at, ok := readSlotHeader(path)
			if !ok {
				continue
			}
			header.Title = title
			header.Time, _ = time.Parse(time.RFC3339, at)
		} else {
			file, err := os.Open(path)
			if err != nil {
				continue
			}
			header, err = rfvpsave.ReadHeader(file, s.parser.NLS)
			_ = file.Close()
			if err != nil {
				continue
			}
		}
		s.putSlotHeader(slot, header)
	}
}

func (s *Session) putSlotHeader(slot uint32, h rfvpsave.Header) {
	s.slotHeaders[slot] = h
	m := fvpsys.SlotMeta{Exists: true, Title: h.Title, SceneTitle: h.Scene, Content: h.Content}
	if t := h.Time; !t.IsZero() {
		m.Year, m.Month, m.Day = int32(t.Year()), int32(t.Month()), int32(t.Day())
		m.Weekday, m.Hour, m.Minute = int32(t.Weekday()), int32(t.Hour()), int32(t.Minute())
	}
	s.world.SlotMeta[slot] = m
}

// processPendingSlotsLocked 帧边界处理 syscall 排队的删/拷/刷新请求。
func (s *Session) processPendingSlotsLocked() {
	w := s.world
	if w == nil {
		return
	}
	for _, slot := range w.PendingDelete {
		for _, path := range s.slotCandidates(slot) {
			_ = os.Remove(path)
		}
	}
	w.PendingDelete = nil
	for _, pair := range w.PendingCopy {
		source := s.resolveSlot(pair[0])
		data, err := os.ReadFile(source)
		if err != nil {
			continue
		}
		target := s.nativeSlotPath(pair[1])
		if strings.HasSuffix(source, ".dat") {
			target = s.slotPath(pair[1])
		}
		if err := writeSaveAtomically(target, data); err == nil && target == s.slotPath(pair[1]) {
			_ = os.Remove(s.nativeSlotPath(pair[1]))
		}
	}
	w.PendingCopy = nil
	if w.SlotsDirty {
		w.SlotsDirty = false
		s.refreshSlotMetaLocked()
	}
}

// captureSnapshotLocked 采集当前世界状态（须持锁；调用点在帧边界）。
func (s *Session) captureSnapshotLocked(title, sceneTitle, content string) snapshotDTO {
	w := s.world
	snap := snapshotDTO{
		Title: title, SceneTitle: sceneTitle, Content: content,
		FontCurrentID: w.FontCurrentID, ThumbW: w.ThumbW, ThumbH: w.ThumbH,
		CursorIndex: w.CursorIndex, RenderFlag: w.RenderFlag,
		CustomRootID: w.CustomRootID, HasCustomRoot: w.HasCustomRoot,
	}
	if w.Globals != nil {
		snap.GlobalsNonVolatile = valuesToDTOs(w.Globals.SnapshotNonVolatile())
		snap.GlobalsVolatile = valuesToDTOs(w.Globals.SnapshotVolatile())
	}
	tm := w.Threads.TM
	if tm != nil {
		snap.CurrentThreadID = tm.CurrentID
		snap.BreakAll = tm.BreakAll
		for id := uint32(0); id < 32; id++ {
			ctx := tm.Context(id)
			if ctx == nil {
				continue
			}
			snap.Threads = append(snap.Threads, ctxToDTO(ctx.Snapshot()))
		}
	}
	if w.Prims != nil {
		for id := int32(0); id <= 4095; id++ {
			p := w.Prims.Get(id)
			if p == nil {
				continue
			}
			snap.Prims = append(snap.Prims, primDTO{Index: id, Prim: *p})
		}
	}
	if w.Graphs != nil {
		for i := 0; i < 4096; i++ {
			g := w.Graphs.Get(i)
			if g == nil || (!g.Ready && g.Image == nil && g.Path == "") || i == 4063 {
				continue
			}
			gd := graphDTO{
				Index: i, Path: g.Path, OffsetX: g.OffsetX, OffsetY: g.OffsetY,
				U: g.U, V: g.V, Width: g.Width, Height: g.Height, Typ: g.Typ,
				Tile: g.Tile, R: g.R, G: g.G, B: g.B,
			}
			// 照 graph_buff.rs capture_snapshot_with_id：空图不携带快照；4064..4095 是文本面
			// 保留段，由 TextSlots 重建，不嵌入像素（Go 侧文本不走图槽，分段判断为对齐 Rust 保留）。
			if g.Ready || g.Image != nil || g.Path != "" {
				gs := g.CaptureSnapshot()
				if i >= 4064 && i <= 4095 {
					gs.RGBA = nil
				}
				gd.Snapshot = &gs
			}
			snap.Graphs = append(snap.Graphs, gd)
		}
	}
	if w.Flags != nil {
		bits := make([]byte, 256)
		for b := 0; b < 256; b++ {
			for bit := 0; bit < 8; bit++ {
				if w.Flags.Get(uint8(b), uint8(bit)) {
					byteIdx := b*8 + bit
					bits[byteIdx/8] |= 1 << (uint(byteIdx) % 8)
				}
			}
		}
		snap.FlagsBitmap = bits
	}
	if w.Colors != nil {
		cols := make([]colorDTO, 256)
		for i := 0; i < 256; i++ {
			c := w.Colors.Entry(uint8(i))
			if c != nil {
				cols[i] = colorDTO{R: c.R, G: c.G, B: c.B, A: c.A}
			}
		}
		snap.Colors = cols
	}
	if w.History != nil {
		n := w.History.Len()
		for i := 0; i < n; i++ {
			name, hasName := w.History.GetName(uint32(i))
			content, hasContent := w.History.GetContent(uint32(i))
			voice, hasVoice := w.History.GetVoice(uint32(i))
			snap.History = append(snap.History, historyDTO{
				Name: name, Content: content, Voice: voice,
				HasName: hasName, HasContent: hasContent, HasVoice: hasVoice, FlagsValid: true,
			})
		}
	}
	if w.Text != nil {
		// 旧字段保留：只含 0 号槽的当前可见文本，供旧档/降级读取。
		snap.TextCurrent = w.Text.CurrentText()
		snap.TextLastPrint = w.Text.LastPrintText
	}
	// 全部 32 槽整体入档（TextManagerSnapshotV1.items）：只存当前槽会让其余槽读档后回到初始态。
	for i, tmgr := range w.Texts {
		if tmgr == nil {
			continue
		}
		snap.TextSlots = append(snap.TextSlots, textSlotDTO{Index: int32(i), Snapshot: tmgr.CaptureSnapshot()})
	}
	snap.CurrentTextSlot = w.CurrentTextSlot
	for addr := range w.ReadedText {
		snap.ReadedText = append(snap.ReadedText, addr)
	}
	sort.Slice(snap.ReadedText, func(i, j int) bool { return snap.ReadedText[i] < snap.ReadedText[j] })
	for key, t := range w.AudioState {
		if t == nil {
			continue
		}
		snap.AudioTracks = append(snap.AudioTracks, trackDTO{
			Key: key, Path: t.Path, Type: t.Type, Volume: t.Volume, IsBGM: t.IsBGM,
			Playing: t.Playing, Finished: t.Finished, Pan: t.Pan, HasPan: t.HasPan,
			Loop: t.Loop, HasLoop: true, Muted: t.Muted,
		})
	}
	sort.Slice(snap.AudioTracks, func(i, j int) bool { return snap.AudioTracks[i].Key < snap.AudioTracks[j].Key })
	// Motion 的其余运行时状态 (Rust MotionManagerSnapshotV1 的 parts/gaiji/dissolve1/dissolve2，
	// 加上本侧扩展的运动容器与雪)：全部值拷贝，不持有世界指针。
	if w.Motion != nil {
		if w.Motion.Parts != nil {
			parts := w.Motion.Parts.CaptureSnapshot()
			snap.Parts = &parts
		}
		if w.Motion.Gaiji != nil {
			snap.Gaiji = w.Motion.Gaiji.CaptureSnapshot()
		}
		d1 := w.Motion.CaptureDissolve()
		snap.Dissolve1 = &d1
		if w.Motion.DissolveMask != nil {
			snap.DissolveMaskPath = w.Motion.DissolveMask.Path
		}
		d2 := w.Motion.CaptureDissolve2()
		snap.Dissolve2 = &d2
		if w.Motion.MaskPrim != nil {
			mp := *w.Motion.MaskPrim
			snap.MaskPrim = &mp
		}
		mc := w.Motion.CaptureContainers()
		snap.MotionContainers = &mc
		snap.Snows = w.Motion.CaptureSnows()
	}
	if w.Timers != nil {
		snap.Timers = w.Timers.CaptureSnapshot()
	}
	snap.TextWaitThreads = w.TextWaitThreads
	snap.SlotTimers = w.CaptureSlotTimers()
	return snap
}

// audioChannelOf 把 AudioState 的键还原成通道号：Sound* 键=通道号本身，
// Audio* 键=BGM 基址+通道（world.go 的 10000 偏置；本文件不能引用 syscall 私有常量）。
func audioChannelOf(key int32, bgm bool) int32 {
	if bgm {
		return key - 10000
	}
	return key
}

// applySnapLocked 把快照写回世界（须持锁）。失败只记日志不阻断（图重载失败即如此）。
func (s *Session) applySnapLocked(snap snapshotDTO) {
	w := s.world
	if w == nil {
		return
	}
	// 就地恢复颜色表：w.Colors 与 Motion.Colors 是同一实例（world.go NewWorld），
	// 换指针会让 Motion 的 GraphRGB/ColorSet 与溶解/平铺颜色分叉（Rust 是单实例 clone 回 color_manager）。
	if w.Colors == nil {
		w.Colors = fvpres.NewColorManager()
	}
	if w.Motion != nil {
		w.Motion.Colors = w.Colors
	}
	w.Colors.Entries = fvpres.NewColorManager().Entries
	for i, c := range snap.Colors {
		if e := w.Colors.Entry(uint8(i)); e != nil {
			e.R, e.G, e.B, e.A = c.R, c.G, c.B, c.A
		}
	}
	w.History = fvpres.NewHistoryManager()
	// 快照下标 0=最新，重放时须从最旧开始 Push 才得同序。
	for i := len(snap.History) - 1; i >= 0; i-- {
		h := snap.History[i]
		if !h.FlagsValid {
			// 旧档没有存在标志：照旧行为三项都写（Option=None 会被写成空值，无法还原）。
			w.History.SetName(h.Name)
			w.History.SetContent(h.Content)
			w.History.SetVoice(h.Voice)
		} else {
			// Rust HistoryEntry 的 Option 字段：只在 Some 时写，None 保持未设。
			if h.HasName {
				w.History.SetName(h.Name)
			}
			if h.HasContent {
				w.History.SetContent(h.Content)
			}
			if h.HasVoice {
				w.History.SetVoice(h.Voice)
			}
		}
		w.History.Push()
	}
	if w.Prims != nil {
		for _, pd := range snap.Prims {
			p := w.Prims.Get(pd.Index)
			if p == nil {
				w.Prims.InitWithType(pd.Index, pd.Prim.Type)
				p = w.Prims.Get(pd.Index)
			}
			if p != nil {
				*p = pd.Prim
			}
		}
	}
	if w.Graphs != nil {
		w.Graphs.Clear()
		for _, gd := range snap.Graphs {
			g := w.Graphs.Get(gd.Index)
			if g == nil {
				continue
			}
			if gd.Snapshot != nil {
				// 新档优先走 GraphBuffSnapshotV1（路径图重载并重放色调，内存图连像素一起装回）；
				// 旧头字段只是旧档兼容分支。
				if err := g.ApplySnapshot(*gd.Snapshot, w.VFS); err != nil {
					core.Logf("fvp: restore graph %d: %v", gd.Index, err)
				}
				continue
			}
			if gd.Path != "" {
				if err := g.LoadFromVFS(w.VFS, gd.Path); err != nil {
					core.Logf("fvp: load graph %s on restore: %v", gd.Path, err)
				}
			}
			// 头字段与色调必须在重载之后写：LoadFromVFS 会把 R/G/B 重置为 100、
			// 尺寸取文件头，先写后载等于白写（原版是重载后重放一次 GraphRGB）。
			g.Path = gd.Path
			g.OffsetX, g.OffsetY = gd.OffsetX, gd.OffsetY
			g.U, g.V = gd.U, gd.V
			g.Width, g.Height = gd.Width, gd.Height
			g.Typ = gd.Typ
			g.Tile = gd.Tile
			g.R, g.G, g.B = gd.R, gd.G, gd.B
			if gd.Path != "" && (gd.R != 100 || gd.G != 100 || gd.B != 100) {
				g.SetColorTone(int32(gd.R), int32(gd.G), int32(gd.B))
			}
		}
	}
	// Motion 的其余运行时状态照 Rust MotionManagerSnapshotV1 的顺序在 audio/vm 之前恢复：
	// parts → 外字 → 溶解1 → 溶解2 (apply_snapshot_v1)；运动容器/雪是本侧扩展。
	// 旧档这些字段为零值，逐项按“有数据才应用”跳过，绝不用零值覆盖当前场景。
	if w.Motion != nil {
		// Parts/外字的像素都经 VFS 按 TextureName/Path 重载 (parts.go/managers.go)，与 Rust 一致。
		if snap.Parts != nil && w.Motion.Parts != nil {
			if err := w.Motion.Parts.ApplySnapshot(*snap.Parts, w.VFS); err != nil {
				core.Logf("fvp: restore parts: %v", err)
			}
		}
		if len(snap.Gaiji) > 0 && w.Motion.Gaiji != nil {
			if err := w.Motion.Gaiji.ApplySnapshot(snap.Gaiji, w.VFS); err != nil {
				core.Logf("fvp: restore gaiji: %v", err)
			}
		}
		if snap.Dissolve1 != nil {
			w.Motion.RestoreDissolve(*snap.Dissolve1)
			w.Motion.DissolveMask = nil
			if snap.DissolveMaskPath != "" {
				mask := fvpres.NewGraphBuff()
				if err := mask.LoadFromVFS(w.VFS, snap.DissolveMaskPath); err == nil && mask.LoadKind == fvpres.GraphLoadMask {
					w.Motion.DissolveMask = mask
				}
			}
		}
		if snap.MaskPrim != nil && w.Motion.MaskPrim != nil {
			*w.Motion.MaskPrim = *snap.MaskPrim
		}
		if snap.Dissolve2 != nil {
			w.Motion.RestoreDissolve2(*snap.Dissolve2)
		}
		if snap.MotionContainers != nil {
			w.Motion.ApplyContainers(*snap.MotionContainers)
		}
		if len(snap.Snows) > 0 {
			w.Motion.ApplySnows(snap.Snows)
		}
	}
	// 音频：先把读档前在播的轨道经既有命令队列停掉（Rust channels.restore 是整体替换），
	// 再按快照重建状态并对在播轨道重发 play（同路径/音量/类型/BGM 标记，session.Audio 转宿主事件）。
	w.Audio = nil
	for key, t := range w.AudioState {
		if t == nil || !t.Playing {
			continue
		}
		w.Audio = append(w.Audio, fvpsys.AudioCmd{
			Kind: "stop", Path: t.Path, Channel: audioChannelOf(key, t.IsBGM), Type: t.Type,
			Volume: t.Volume, Serial: t.Serial, BGM: t.IsBGM,
		})
	}
	w.AudioState = make(map[int32]*fvpsys.AudioTrackState, len(snap.AudioTracks))
	for _, t := range snap.AudioTracks {
		state := &fvpsys.AudioTrackState{
			Path: t.Path, Type: t.Type, Volume: t.Volume, IsBGM: t.IsBGM,
			Playing: t.Playing, Finished: t.Finished, Pan: t.Pan, HasPan: t.HasPan,
			Loop: t.Loop || !t.HasLoop && t.IsBGM, Muted: t.Muted,
		}
		w.AudioState[t.Key] = state
		if !t.Playing || t.Path == "" {
			continue
		}
		// 序号沿用同一自增序列，宿主的 play 事件不会因读档回退。
		w.AudioSerial++
		state.Serial = w.AudioSerial
		// rfvp deliberately ignores the historical muted bit during restore.
		w.Audio = append(w.Audio, fvpsys.AudioCmd{
			Kind: "play", Path: t.Path, Channel: audioChannelOf(t.Key, t.IsBGM), Type: t.Type,
			Volume: t.Volume, Serial: state.Serial, BGM: t.IsBGM,
			Loop: state.Loop, Pan: state.Pan, HasPan: state.HasPan,
		})
	}
	if w.Globals != nil {
		// Scene slots contain the first HCB region. System variables and flags
		// stay active when loading a scene, as in rfvp.
		w.Globals.RestoreNonVolatile(valuesFromDTOs(snap.GlobalsNonVolatile))
	}
	if tm := w.Threads.TM; tm != nil {
		for _, cd := range snap.Threads {
			if tm.Context(cd.ID) == nil {
				tm.ThreadStart(cd.ID, cd.StartAddr)
			}
			if ctx := tm.Context(cd.ID); ctx != nil {
				ctx.ApplySnapshot(ctxFromDTO(cd))
			}
		}
		tm.CurrentID = snap.CurrentThreadID
		tm.BreakAll = snap.BreakAll
	}
	// 文本恢复必须写回既有实例：w.Text、w.Texts[0]、Motion.Text 在 NewWorld 里是同一指针
	//（world.go），换新实例会让 TextPrint 的槽与 Motion 的版式各看一份状态。
	if w.Texts[0] == nil {
		w.Texts[0] = fvpres.NewTextManager()
	}
	w.Text = w.Texts[0]
	if w.Motion != nil {
		w.Motion.Text = w.Text
	}
	for i := 1; i < len(w.Texts); i++ {
		if w.Texts[i] == nil {
			w.Texts[i] = fvpres.NewTextManager()
		}
	}
	for _, text := range w.Texts {
		text.SetGaijiManager(w.Gaiji)
	}
	if len(snap.TextSlots) > 0 {
		for _, sd := range snap.TextSlots {
			if sd.Index < 0 || int(sd.Index) >= len(w.Texts) {
				continue
			}
			w.Texts[sd.Index].RestoreSnapshot(sd.Snapshot)
		}
		w.CurrentTextSlot = snap.CurrentTextSlot
		if w.CurrentTextSlot < 0 || int(w.CurrentTextSlot) >= len(w.Texts) {
			w.CurrentTextSlot = 0
		}
	} else {
		// 旧档只存了 0 号槽的可见文本，照旧路径写 0 号槽。
		if snap.TextCurrent != "" {
			w.Text.Print(snap.TextCurrent)
		} else if snap.TextLastPrint != "" {
			w.Text.Print(snap.TextLastPrint)
		}
		w.CurrentTextSlot = 0
	}
	w.ReadedText = make(map[uint32]bool, len(snap.ReadedText))
	for _, a := range snap.ReadedText {
		w.ReadedText[a] = true
	}
	w.CustomRootID = snap.CustomRootID
	w.HasCustomRoot = snap.HasCustomRoot
	if w.Prims != nil {
		w.Prims.SetCustomRootPrimID(w.CustomRootID)
	}
	// 命名计时器 (Rust Timers)：running/cycles 是私有字段，只能经 resource 侧
	// TimerManager.ApplySnapshot 恢复；旧档为空切片时保持现状。
	if snap.SlotTimers != nil {
		w.RestoreSlotTimers(*snap.SlotTimers)
	}
	if len(snap.Timers) > 0 && w.Timers != nil {
		w.Timers.ApplySnapshot(snap.Timers)
	}
	w.SaveTitle = snap.Title
	w.SaveSceneTitle = snap.SceneTitle
	w.SaveContent = snap.Content
	if w.SlotMeta == nil {
		w.SlotMeta = make(map[uint32]fvpsys.SlotMeta)
	}
	w.TextWaitThreads = snap.TextWaitThreads
	// Older saves used the current text slot for every wait. Reattach an
	// existing waiter from those saves so the restored thread can resume.
	if w.TextWaitThreads == ([32]uint32{}) && w.Threads != nil && w.Threads.TM != nil {
		for id, context := range w.Threads.TM.Contexts {
			if context != nil && context.State.Has(fvpscript.ThreadText) {
				if slot := w.CurrentTextSlot; slot >= 0 && slot < int32(len(w.TextWaitThreads)) {
					w.TextWaitThreads[slot] = uint32(id) + 1
				}
				break
			}
		}
	}
	s.lastSig = 0
	s.maskFrame = nil
}

func decodeSnapshotFile(data []byte) (snapshotDTO, error) {
	var snap snapshotDTO
	rest := data
	for line := 0; line < 3; line++ {
		i := bytes.IndexByte(rest, '\n')
		if i < 0 {
			return snap, fmt.Errorf("fvp: truncated KZFV header")
		}
		if line == 0 && string(rest[:i]) != saveMagic {
			return snap, fmt.Errorf("fvp: not a KZFV save (bad magic)")
		}
		rest = rest[i+1:]
	}
	dec := gob.NewDecoder(bytes.NewReader(rest))
	if err := dec.Decode(&snap); err != nil {
		return snap, err
	}
	return snap, nil
}

// Save 把当前状态写入私有槽（title 非空时覆盖槽标题）。
func (s *Session) Save(slot uint32, title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.world == nil {
		return errNotOpen
	}
	t := title
	if t == "" {
		t = s.world.SaveTitle
	}
	return s.applySaveLocked(slot, t, s.world.SaveSceneTitle, s.world.SaveContent)
}

func (s *Session) applySaveLocked(slot uint32, title, sceneTitle, content string) error {
	if s.world == nil {
		return errNotOpen
	}
	if slot >= 1000 {
		return fmt.Errorf("fvp: invalid save slot %d", slot)
	}
	now := time.Now()
	data, err := s.buildSlot(s.captureSnapshotLocked(title, sceneTitle, content), now)
	if err == nil {
		err = writeSaveAtomically(s.nativeSlotPath(slot), data)
	}
	if err != nil {
		core.Logf("fvp: write save slot %d: %v", slot, err)
		s.lastErr = err.Error()
		return err
	}
	s.putSlotHeader(slot, rfvpsave.Header{Time: now, Title: title, Scene: sceneTitle, Content: content})
	return nil
}

func (s *Session) Load(slot uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.world == nil {
		return core.StepFaulted, errNotOpen
	}
	if err := s.applyLoadLocked(slot); err != nil {
		return s.step, err
	}
	s.step = s.stepLocked()
	return s.step, nil
}

func (s *Session) applyLoadLocked(slot uint32) error {
	data, err := os.ReadFile(s.resolveSlot(slot))
	if err == nil {
		var snap snapshotDTO
		snap, err = s.readSlot(data)
		if err == nil {
			fvpsys.MovieStop(s.world, nil)
			s.applySnapLocked(snap)
			m := s.world.SlotMeta[slot]
			m.SceneTitle, m.Content = snap.SceneTitle, snap.Content
			s.world.SlotMeta[slot] = m
			return nil
		}
	}
	core.Logf("fvp: read save slot %d: %v", slot, err)
	s.lastErr = err.Error()
	return err
}

// loadPrivateGlobalLocked 打开时恢复私有全局档（仅易失全局/标志/颜色；失败静默用默认）。
func (s *Session) loadPrivateGlobalLocked() {
	w := s.world
	if w == nil || s.saveDir == "" {
		return
	}
	data, err := os.ReadFile(filepath.Join(s.saveDir, "global.kzv"))
	if err != nil {
		return
	}
	rest := data
	for line := 0; line < 3; line++ {
		i := bytes.IndexByte(rest, '\n')
		if i < 0 {
			return
		}
		if line == 0 && string(rest[:i]) != saveMagic {
			return
		}
		rest = rest[i+1:]
	}
	var g globalDTO
	if err := gob.NewDecoder(bytes.NewReader(rest)).Decode(&g); err != nil {
		return
	}
	if w.Globals != nil {
		// 段长只做校验告警（照 Rust restore 时的计数对照）；旧档没有计数则跳过。
		if g.VolatileCount != 0 && int(g.VolatileCount) != len(w.Globals.Volatile) {
			core.Logf("fvp: global save volatile count mismatch: saved=%d current=%d",
				g.VolatileCount, len(w.Globals.Volatile))
		}
		w.Globals.RestoreVolatile(valuesFromDTOs(g.GlobalsVolatile))
	}
	// readed_text：Rust 只在非空时覆盖位图；本侧地址集合沿用同一判断，旧档为空保持现状。
	if len(g.ReadedText) > 0 {
		w.ReadedText = make(map[uint32]bool, len(g.ReadedText))
		for _, a := range g.ReadedText {
			w.ReadedText[a] = true
		}
	}
	if len(g.FlagsBitmap) == 256 {
		w.Flags = fvpres.NewFlagManager()
		for idx := 0; idx < 2048; idx++ {
			if g.FlagsBitmap[idx/8]&(1<<(uint(idx)%8)) != 0 {
				w.Flags.Set(uint8(idx/8), uint8(idx%8), true)
			}
		}
	}
	if len(g.Colors) == 256 {
		// 就地恢复：w.Colors 与 Motion.Colors 共享同一实例，换指针会让两者分叉。
		if w.Colors == nil {
			w.Colors = fvpres.NewColorManager()
		}
		if w.Motion != nil {
			w.Motion.Colors = w.Colors
		}
		w.Colors.Entries = fvpres.NewColorManager().Entries
		for i, c := range g.Colors {
			if e := w.Colors.Entry(uint8(i)); e != nil {
				e.R, e.G, e.B, e.A = c.R, c.G, c.B, c.A
			}
		}
	}
	w.FontCurrentID = g.FontCurrentID
	// current_font_name：系统字体表是固定列表，只在名字已存在时换算回 id；否则保留上面的 id。
	if g.FontName != "" {
		for i, name := range w.FontNames {
			if name == g.FontName {
				w.FontCurrentID = int32(i)
				break
			}
		}
	}
	if g.ThumbW != 0 && g.ThumbH != 0 {
		w.ThumbW, w.ThumbH = g.ThumbW, g.ThumbH
	}
	w.RenderFlag = g.RenderFlag
	// cursor/is_first_frame/close_immediate 只在带标记的新档恢复：
	// 旧档没有这些字段，零值会把默认 true 的 CloseImmediate/IsFirstFrame 误设成 false。
	if g.HasRuntimeState {
		w.CursorIndex = g.CursorIndex
		w.IsFirstFrame = g.IsFirstFrame
		w.CloseImmediate = g.CloseImmediate
	}
}
