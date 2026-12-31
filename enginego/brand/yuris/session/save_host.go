package session

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
	"kizuna/enginego/brand/yuris/rt"
	"kizuna/enginego/core"
)

// SaveHostFS 是 SAVE/LOAD 命令的落盘实现（内核侧 SaveHost 接口）。
//
// 存档形态对齐官方：save/ 目录下的 .sd 文件（YSSD 容器），文件名
// `save%05d.sd`。块体是官方 YssdValue / 图像块 / SCRIPTPOS 值；LOAD 反向恢复。
//
// 分层（为什么这样拆）：
//   - 脚本路径（SAVE[DNO] 预约、SAVE[FILE] 刷盘、SAVEEND、LOAD）与协议路径
//     （宿主 Save/Load/Slots）**共用同一套容器与版本策略**，但状态机实例分开：
//     脚本的预约表在写盘窗口内累积，`SAVE[FILE]` 成功后按官方
//     `FUN_00469ac0(-1)` 释放（DIV-RT-085）；协议层一次性
//     整域存档不能混进去污染脚本的 DNO 预约。
//   - 版本/压缩层来自同一个根（盘上 .sd 学习 + 宿主注入），两条路径写出的
//     容器字节级同源。
//
// 缩略图不再走协议的 OpSlotPreview 通道占位：官方形态就是 btype 1 图像块，
// 尺寸与布局由 rt 的写盘档案（ProfileFor）决定。
type SaveHostFS struct {
	root string
	// codec 是工程的文本编码（CP932/GBK/…），存档块压缩层与它无关 ——
	// 保留字段只为 NewSaveHostFS 的既有签名（会话按工程探测结果传进来），
	// 块压缩层由 SetBlockCodec（引擎代号信号）显式给出。
	codec format.Codec
	// containerVersion 是存档容器版本（官方 exe 的 LOAD 校验常量：
	// 0xC0/0x138/0x1E0/0x1E1/0x1E6；旧产物 0x1DA/0x1EF 只读兼容）。
	// 决定图像块布局与 SCRIPTPOS 线格式 —— 写错版本官方读档时脚本名会
	// 整体错位。
	containerVersion uint32
	// state 是脚本路径的同步契约状态机（预约/刷盘/拉取都在命令时刻）。
	state *rt.SaveState
	// imageW/imageH 是旧 ReserveImage 形态的尺寸注入位（见 SetImageShape）。
	imageW, imageH uint32
	// vm 是可选的回指（见 NewSaveHostFSWithVm）：SAVE[ID] 的处理器只把像素
	// 字节交给宿主，尺寸必须另找来源 —— 有了 vm 就能直接用屏幕尺寸，
	// 不必依赖会话在每帧调 SetImageShape。
	vm *rt.Vm
	mu sync.Mutex
}

// NewSaveHostFS 建存档宿主。
//
// 开机先扫一遍槽表：盘上 `.sd` 是容器版本/压缩层的**事实来源**（无官方 exe
// 常量时，新建槽必须沿用同目录既有官方档的版本，否则官方 LOAD 直接拒收）。
func NewSaveHostFS(root string, codec format.Codec) *SaveHostFS {
	h := &SaveHostFS{
		root:  root,
		codec: codec,
		state: rt.NewSaveState(root, true),
	}
	// 存档文件名按工程 name codec 投影（DIV-RT-081）。只用于脚本绝对路径
	// 的根前缀识别；块内文本值/压缩层/真实根不受影响。
	h.state.SetPathCodec(codec)
	h.state.RefreshSlots()
	return h
}

// NewSaveHostFSWithVm 同 NewSaveHostFS，并绑定运行核以解决 SAVE[ID] 的尺寸来源。
//
// 为什么需要这个入口（而不是让会话逐帧调 SetImageShape）：SAVE[ID] 的处理器
// 只把**像素字节**交给宿主（handlers 的签名不能改），而官方图像块必须带
// w/h。绑定 vm 后宿主可直接取 `ScreenWidth/ScreenHeight` —— 捕获回调返回的
// 就是整幅帧，尺寸必然等于屏幕尺寸。会话只需把注入点从
// `NewSaveHostFS(root, codec)` 换成 `NewSaveHostFSWithVm(root, codec, vm)`，
// 行为即与官方对齐（旧入口保留，调用点不改也不会崩，只是缩略图会被跳过）。
func NewSaveHostFSWithVm(root string, codec format.Codec, vm *rt.Vm) *SaveHostFS {
	h := NewSaveHostFS(root, codec)
	h.BindVm(vm)
	return h
}

// BindVm 绑定运行核（SAVE[ID] 的尺寸来源）；传 nil = 解绑。
func (h *SaveHostFS) BindVm(vm *rt.Vm) {
	h.vm = vm
	if vm != nil {
		h.SetImageShape(vm.ScreenWidth(), vm.ScreenHeight())
		// MEM 能力随命令表（见 ConfigureProject）；绑定时就同步一次，避免
		// 未走 ConfigureProject 的宿主漏掉重复 DNO 语义。
		commands := &vm.Tables().Boot.Yscm
		h.state.SetDuplicateDNOError(rt.CommandTableHasMEM(commands, "SAVE"))
		h.state.SetImageLayoutOverride(rt.CommercialSaveImageLayout(commands.Version))
	} else {
		h.state.SetImageLayoutOverride(nil)
	}
}

// SetContainerVersion 注入容器版本（会话按引擎版本档案调用）。
//
// 同时把版本传给状态机：写盘档案（btype0 var_id / 图像布局 / SCRIPTPOS
// 线格式）的唯一来源就是这里注入的版本。
func (h *SaveHostFS) SetContainerVersion(v uint32) {
	h.containerVersion = v
	h.state.SetContainerVersion(v)
}

// ContainerVersion 返回注入的容器版本（0 = 未注入，写盘按盘上学到的/兜底）。
func (h *SaveHostFS) ContainerVersion() uint32 { return h.containerVersion }

// SetBlockCodec 由宿主显式指定块压缩层（引擎代号信号：随包带 YSSnp.dll =
// Snappy）。优先于盘上学到的层。
func (h *SaveHostFS) SetBlockCodec(codec format.BlockCodec) { h.state.SetBlockCodec(codec) }

// ConfigureProject 按工程根目录做一次官方取证并接入存档域：
//
//  1. 容器版本 = 官方 exe 的 LOAD 校验常量（**优先于** yscfg/引擎版本与盘上
//     学习值；DIV-RT-058）。探测不到则保留既有的 vm 注入（会话在 Boot 后已按
//     IdentifyVersion 设置过，那是安全网）。
//  2. 压缩层 = 随包 `YSSnp.dll` 存在 ⇒ Snappy，否则 zlib level 1。引擎代号
//     信号优先于盘上学到的层（混合目录里以引擎为准）。
//  3. SCRIPTPOS 线格式由容器版本档案给出（rt.ProfileFor），Vm 经
//     ScriptPosWire() 接口自取，不需要另调 SetScriptPosWire。
//
// root 为空或探测无候选时不改变任何已注入状态（盘上学习与目标文件版本仍是
// 兜底来源）。绑定 vm 仅用于让线格式接口可达；nil 也可用。
func (h *SaveHostFS) ConfigureProject(root string, vm *rt.Vm) {
	if h == nil {
		return
	}
	if vm != nil && h.vm == nil {
		h.BindVm(vm)
	}
	if version, _, ok := rt.DetectSaveContainerVersion(root); ok && version != 0 {
		h.SetContainerVersion(version)
	}
	// 引擎代号信号只在**有 exe 证据**时注入：引擎根有官方 exe 却没带
	// YSSnp.dll ⇒ 该构建写 zlib；无 exe 的纯数据目录不做推断（盘上学习与
	// 目标文件版本仍是兜底来源）。
	if hasProjectExe(root) {
		h.SetBlockCodec(rt.DetectBlockCodecFromRoot(root))
	}
	// MEM 能力门控来自命令表（DIV-RT-078：不是版本号）。带 MEM 的 SAVE 表
	// 在同一写盘窗口重复预约 DNO 直接报错（0.481/0.494/0.500/0.555）；
	// 0.495/0.479 的表无 MEM，保持既有"同 DNO 替换"。
	if vm != nil {
		h.state.SetDuplicateDNOError(rt.CommandTableHasMEM(&vm.Tables().Boot.Yscm, "SAVE"))
	}
}

// hasProjectExe 报告工程根是否有候选 exe（用于判断"该目录确实是引擎根"，
// 从而让 YSSnp.dll 信号有意义）。无 exe 的纯数据目录不做压缩层推断。
func hasProjectExe(root string) bool {
	if root == "" {
		return false
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".exe") {
			return true
		}
	}
	return false
}

// ScriptPosWire 返回本容器版本对应的 SCRIPTPOS 线格式。
//
// rt 的 Vm 通过这个接口取线格式（TASKINFO[SCRIPTPOS] 与任务块重编码都必须
// 与写盘档案同源，否则任务块在官方读档时脚本名错位）。
func (h *SaveHostFS) ScriptPosWire() rt.ScriptPosWire {
	return rt.ScriptPosWireForContainerVersion(h.containerVersion)
}

// State 返回脚本路径的同步契约状态机（诊断/快照）。
func (h *SaveHostFS) State() *rt.SaveState { return h.state }

// RefreshSlots 重扫 save 根（盘上事实）。返回当前可解析的槽文件数
// （解析失败的文件已挂号，不影响返回值口径）。
func (h *SaveHostFS) RefreshSlots() int {
	h.state.RefreshSlots()
	return len(h.state.Slots())
}

// --- 脚本路径（SaveHost 同步契约）---

// Reserve 预约一个变量块（SAVE[SET]）。
func (h *SaveHostFS) Reserve(dno uint32, varr rt.VarRef, snap rt.VarSnapshot) diag.Diag {
	return h.state.Reserve(dno, varr, snap)
}

// ReserveGroup 预约组块（SAVE[G_*]，按块内 var_id 恢复）。
//
// 官方是一个块内 N 条子记录（不是 N 个块）：DNO 只占一个槽，子记录各自带
// var_id。这里原样交给状态机，写盘时由 EncodeMultiBody 组装。
func (h *SaveHostFS) ReserveGroup(dno uint32, ty rt.ElemType, group byte, vars []rt.GroupVarSnapshot) diag.Diag {
	return h.state.ReserveGroup(dno, ty, group, vars)
}

// SetImageShape 注入旧 ReserveImage 形态的尺寸。
//
// 为什么需要：SAVE[ID] 的处理器只把像素字节交给宿主（签名改动会破坏
// handlers），而官方图像块**必须**带 w/h（描述符 A 段的尺寸字段）。宿主在
// SAVE 前把当前帧尺寸注入这里，ReserveImage 才能落成合法块。未注入时按
// 形状非法跳过并挂号（宁可少写一个缩略图，也不写一个官方读不了的块）。
func (h *SaveHostFS) SetImageShape(width, height uint32) {
	h.imageW, h.imageH = width, height
}

// ReserveImage 预约图层块（SAVE[ID] 的旧形态）。
func (h *SaveHostFS) ReserveImage(dno uint32, image []byte) diag.Diag {
	// 尺寸来源优先级：显式注入（SetImageShape）→ 绑定的 vm 屏幕尺寸 →
	// 无（退化为状态机的"形状非法"挂号，绝不猜一个尺寸写出去）。
	if (h.imageW == 0 || h.imageH == 0) && h.vm != nil {
		h.SetImageShape(h.vm.ScreenWidth(), h.vm.ScreenHeight())
	}
	if h.imageW == 0 || h.imageH == 0 {
		// 无尺寸：状态机会挂号并跳过该缩略图（返回成功，不卡存档脚本）。
		return h.state.ReserveImage(dno, image)
	}
	img, ok := rt.CapturedImageOf(h.imageW, h.imageH, image)
	if !ok {
		return diag.WithDetail(diag.Recoverable(diag.CodeSaveCorrupt, diag.BoundaryDomain),
			"SAVE[ID] 图像形状非法: %dx%d 需要 %d 字节,实有 %d",
			h.imageW, h.imageH, h.imageW*h.imageH*4, len(image))
	}
	return h.state.ReserveImageBlock(dno, img)
}

// ReserveImageBlock 预约带尺寸的图层块（新契约）。
func (h *SaveHostFS) ReserveImageBlock(dno uint32, img rt.CapturedImage) diag.Diag {
	return h.state.ReserveImageBlock(dno, img)
}

// ReserveScriptPos 预约任务执行位块（写盘映射为 btype0 的 STR 值）。
func (h *SaveHostFS) ReserveScriptPos(dno uint32, blob []byte) diag.Diag {
	return h.state.ReserveScriptPos(dno, blob, h.ScriptPosWire())
}

// Flush 把已预约块刷成 .sd 容器。成功后释放预约（DIV-RT-085：官方
// `FUN_00469ac0(-1)`）；SAVEEND 仍会清（幂等）。
func (h *SaveHostFS) Flush(name string) diag.Diag { return h.state.Flush(name) }

// SaveEnd 丢弃全部未刷盘预约（SAVEEND）。
func (h *SaveHostFS) SaveEnd() { h.state.SaveEnd() }

// ApplyEvent 同步应用一条域事件（FILEACT/SAVEINFO/FILEINFO 的事实）。
//
// 必须在**命令时刻**喂入：官方 FILEACT 就地删除/复制；推迟到帧末的话，
// 存档脚本的「先删旧槽、再 SAVE[FILE] 刷盘」会把刚写出的文件删掉。
func (h *SaveHostFS) ApplyEvent(ev *rt.VmEvent, yscm *rt.YscmTable) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.state.ApplyEvent(ev, yscm)
}

// ApplyEvents 是批量形态。
func (h *SaveHostFS) ApplyEvents(events []rt.VmEvent, yscm *rt.YscmTable) {
	for i := range events {
		h.ApplyEvent(&events[i], yscm)
	}
}

// ApplyVmEvents 从运行核取参数名表后批量应用事件 —— 会话 pump 里只需一行：
//
//	s.saveHost.ApplyVmEvents(events, s.vm)
//
// 放在宿主侧而不是 pump 里，是因为事件→存档域的接线只依赖"VM 的表 + 事件
// 切片"，属于存档域自己的知识；pump 不需要认识 YscmTable。
//
// 时序注记：帧末 drain 会在「FILEACT[DELETE] 旧槽 → SAVE[FILE] 新槽」这种
// 同帧序列里删掉**刚写出**的新档（官方文件处理体是命令时刻就地执行）。理想
// 接线是 Vm.emit 里逐条 FeedSaveHost（见 rt.FeedSaveHost）；本方法保留给
// 无法改 emit 的宿主，代价就是上述时序差异。
func (h *SaveHostFS) ApplyVmEvents(events []rt.VmEvent, vm *rt.Vm) {
	if vm == nil {
		return
	}
	yscm := &vm.Tables().Boot.Yscm
	for i := range events {
		h.ApplyEvent(&events[i], yscm)
	}
}

// ApplyVmEvent 是**命令时刻**的单事件入口（会话 ApplyHostEvent 调用）。
//
// 必须逐条即时执行：`FILEACT[DELETE] 旧槽 → SAVE[FILE] 新槽` 这类同帧序列
// 若攒到帧末批量回放，会删掉刚写出的新档（官方是命令内就地执行）。
func (h *SaveHostFS) ApplyVmEvent(ev *rt.VmEvent, vm *rt.Vm) {
	if vm == nil || ev == nil {
		return
	}
	if ev.Kind != rt.EventDomainCall {
		return
	}
	if ev.Domain != rt.DomainSave && ev.Domain != rt.DomainFile {
		return
	}
	h.ApplyEvent(ev, &vm.Tables().Boot.Yscm)
}

// TakeDiags 取走存档域诊断。
func (h *SaveHostFS) TakeDiags() []diag.Diag { return h.state.TakeDiags() }

// LoadBlock 读一块恢复数据（LOAD[FILE DNO=n]）。
func (h *SaveHostFS) LoadBlock(file string, dno uint32) (rt.LoadedBlock, diag.Diag) {
	return h.state.LoadBlock(file, dno)
}

// LoadImage 读回一块图层图像（LOAD[FILE DNO=n ID=]）。
func (h *SaveHostFS) LoadImage(file string, dno uint32) (rt.CapturedImage, diag.Diag) {
	return h.state.LoadImage(file, dno)
}

// --- MEM 能力（rt.SaveMemoryHost 可选接口）---

// 本文件实现 rt.SaveMemoryHost：只有带 MEM 参数的命令表（0.481/0.494/
// 0.500/0.555）才会被 VM 以类型断言探测到。0.495/0.479 的脚本不会发 MEM，
// 因此能力存在与否不影响它们的既有行为。

// PackMem 是 `SAVE[MEM=99999]`：把 0..499 号内存槽打成 DNO=1024 块体。
func (h *SaveHostFS) PackMem() diag.Diag { return h.state.PackMem() }

// SaveMem 是 `SAVE[MEM=n]`：当前块缓冲序列化到内存槽 n（成功后释放缓冲）。
func (h *SaveHostFS) SaveMem(mem uint32) diag.Diag { return h.state.SaveMem(mem) }

// LoadMemPack 是 `LOAD[FILE DNO=1024]`（带 MEM 的构建）：读 500 槽内存包。
func (h *SaveHostFS) LoadMemPack(file string) diag.Diag {
	return h.state.LoadMemPack(file)
}

// LoadBlockMem 是 `LOAD[MEM=n DNO=k]`：从内存槽读一块（DNO 0 基）。
func (h *SaveHostFS) LoadBlockMem(mem, dno uint32) (rt.LoadedBlock, diag.Diag) {
	return h.state.LoadBlockMem(mem, dno)
}

// LoadImageMem 是 `LOAD[MEM=n DNO=k ID=...]`：从内存槽读图像块。
func (h *SaveHostFS) LoadImageMem(mem, dno uint32) (rt.CapturedImage, diag.Diag) {
	return h.state.LoadImageMem(mem, dno)
}

// DnoLimit 是当前布局允许的 DNO 上限（旧式记录容器放宽；现代 = 1024）。
func (h *SaveHostFS) DnoLimit() uint32 { return h.state.DnoLimit() }

// LoadFile 读回一个 .sd 文件并**摊平成逐变量块**。
//
// 为什么摊平：rt 的 opLoad（handlers）按 `b.BType==2 && b.VarID==目标` 与
// `b.BType==0` 两个分支恢复；官方组块是"一 DNO 多子记录"，不摊平会让
// 处理器看不到子变量。摊平不丢信息（VarID 就是恢复键），且组块语义一致。
func (h *SaveHostFS) LoadFile(name string) ([]rt.SaveBlock, diag.Diag) {
	// 走状态机的 confined 解析：脚本给的 FILE 名可能与 SAVE 时同样含
	// `$es.SAVEPATH` 绝对前缀或相对名，安全边界由同一处代码判定。
	path, d := h.state.ConfinedPath(name)
	if d.Code != "" {
		return nil, d
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, diag.WithDetail(diag.Recoverable(diag.CodeSaveIO, diag.BoundaryPlatform),
			"存档读取失败: %v", err)
	}
	blocks, d := rt.YSSDToSaveBlocks(data, h.containerVersion)
	if d.Code != "" {
		return nil, d
	}
	out := make([]rt.SaveBlock, 0, len(blocks))
	for _, b := range blocks {
		switch b.BType {
		case rt.SaveBlockTypeGroup:
			for _, sub := range b.Subs {
				out = append(out, rt.SaveBlock{
					Dno: b.Dno, BType: rt.SaveBlockTypeGroup, VarID: sub.Var.ID, Snap: sub.Snap,
				})
			}
		default:
			b.Subs = nil
			out = append(out, b)
		}
	}
	return out, diag.Diag{}
}

// --- 协议路径（宿主 Save/Load/Slots）---

// slotFileName 是槽位的存档文件名。协议槽 0..N → save00001..。
//
// 官方自动槽命名就是 `save%05d.sd`（与玩家在标题界面看到的槽号同源）；
// 旧的 `data%05d.sd` 既不是官方名也读不进官方菜单，已废弃。
func slotFileName(slot uint32) string { return format.SaveFileName(slot + 1) }

// slotDNO 是协议槽 → 容器 DNO（1 基）。
func slotDNO(slot uint32) uint32 { return slot + 1 }

// slotNumberOf 从 `save%05d.sd` 反解协议槽号；不是槽文件返回 false。
func slotNumberOf(name string) (uint32, bool) {
	if len(name) != 12 || !strings.HasPrefix(name, "save") || !strings.HasSuffix(name, ".sd") {
		return 0, false
	}
	n := uint32(0)
	for i := 4; i < 9; i++ {
		if name[i] < '0' || name[i] > '9' {
			return 0, false
		}
		n = n*10 + uint32(name[i]-'0')
	}
	if n == 0 {
		return 0, false
	}
	return n - 1, true
}

// WriteSlot 是协议层 Save：整域快照写到槽位文件。
//
// 用**独立**的临时状态机：脚本路径的预约表跨命令累积，协议的整域存档不能
// 混进去（否则 SAVEEND 会清掉脚本预约，或脚本预约被当作槽内容写出去）。
//
// 布局：一个 btype 2 组块（DNO=1），子记录 = 全部已声明变量（按 (space,id)
// 确定序）。选组块而不是"每变量一个块"是因为官方 DNO 值域只有 1..=1024，
// 变量 id 可到 65535；组块按块内 var_id 恢复，正好覆盖整域快照的语义。
func (h *SaveHostFS) WriteSlot(vm *rt.Vm, slot uint32, title string) error {
	if vm == nil {
		return fmt.Errorf("WriteSlot: vm 为空")
	}
	if h.vm == nil {
		h.BindVm(vm)
	}
	if err := os.MkdirAll(h.root, 0o755); err != nil {
		return err
	}
	state := rt.NewSaveState(h.root, true)
	state.SetPathCodec(h.codec)
	if h.containerVersion != 0 {
		state.SetContainerVersion(h.containerVersion)
	}
	if codec := h.state.BlockCodec(); codec != nil {
		state.SetBlockCodec(*codec)
	}
	// 未注入官方常量时先扫盘：新建槽必须沿用同目录既有官方档的版本，
	// 否则官方 LOAD 会在版本检查处拒收整份存档。
	if h.containerVersion == 0 {
		state.RefreshSlots()
	}
	var subs []rt.GroupVarSnapshot
	for _, row := range vm.Store().Iter() {
		if row.Slot == nil {
			continue
		}
		snap, ok := rt.BuildSnapshotFromSlot(row.Slot, nil, rt.Value{}, false)
		if !ok {
			continue
		}
		subs = append(subs, rt.GroupVarSnapshot{Var: row.Ref, Snap: snap})
	}
	if len(subs) == 0 {
		// 空域存档没有可写块：官方产物至少有一块，写一个零变量组块没有意义，
		// 直接报错比写出一份 LOAD 读不出东西的档好。
		return fmt.Errorf("WriteSlot: 没有已声明的变量可写")
	}
	if d := state.ReserveGroup(slotDNO(slot), rt.ElemInt, 0, subs); d.Code != "" {
		return d
	}
	if d := state.Flush(slotFileName(slot)); d.Code != "" {
		return d
	}
	return nil
}

// ReadSlot 是协议层 Load：恢复槽位文件的整域快照。
//
// 按块内 var_id 恢复（btype 2 子记录 / btype 0 的块头 var_id），不依赖
// `snap.Ty` 猜空间以外的任何信息：数值写 @、字符串写 $，与官方 LOAD 同口径。
func (h *SaveHostFS) ReadSlot(vm *rt.Vm, slot uint32) error {
	blocks, d := h.LoadFile(slotFileName(slot))
	if d.Code != "" {
		return d
	}
	for _, b := range blocks {
		// 图像/任务块不参与整域恢复（任务块由 LOAD[FILE DNO] 路径按需取）。
		if b.BType != 0 && b.BType != 2 {
			continue
		}
		space := rt.SpaceAt
		if b.Snap.Ty == rt.ElemStr {
			space = rt.SpaceDollar
		}
		if derr := vm.RestoreSnapshot(rt.VarRef{Space: space, ID: b.VarID}, b.Snap); derr.Code != "" {
			return derr
		}
	}
	return nil
}

// Slots 是协议层 Slots（盘上事实）。
//
// 只读文件头（块数/版本），不逐块解压 —— 目录里常常有几十个模板大档，
// 每次列举都解压会让打开存档界面明显卡顿。
func (h *SaveHostFS) Slots() []core.Slot {
	// 先用状态机重扫：它只读头 + 偏移表（不逐块解压），一次扫描同时刷新
	// 槽表、容器版本学习与压缩层学习三件事。
	h.state.RefreshSlots()
	facts := h.state.Slots()
	out := make([]core.Slot, 0, len(facts))
	for _, f := range facts {
		n, ok := slotNumberOf(f.Name)
		if !ok {
			// 非 `saveNNNNN.sd` 的 .sd（gsd/seld 等系统槽）不在协议槽列表里：
			// 它们是引擎内部槽，不是玩家可见的存档位。
			continue
		}
		slot := core.Slot{Index: n, Exists: true, Summary: fmt.Sprintf("%d blocks", f.Blocks)}
		// 修改时间只用于界面展示；拿不到就留空（不因一次 stat 失败丢掉整条）。
		if info, err := os.Stat(filepath.Join(h.root, f.Name)); err == nil {
			slot.SavedAt = info.ModTime().Format(time.RFC3339)
		}
		out = append(out, slot)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Index < out[j].Index })
	return out
}
