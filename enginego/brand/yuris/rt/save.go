package rt

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// 存档/文件域的宿主状态机（对应参考 yu-save/src/state.rs 的 SaveState）。
//
// # 真值边界
//
//  1. 容器字节级闭环：format.ParseYssd / NewYssdWriter 对官方产物 parse→rebuild
//     逐字节一致。
//  2. 块内容 = **预约时刻的值快照**：SAVE[DNO] 在预约时取当前值压缩入表；
//     SAVE[FILE] 写文件头 + 偏移表并按 DNO 升序流出**预约时**的字节。
//     **刷盘成功后释放预约表**（官方 `FUN_00469ac0(-1)`；DIV-RT-085：
//     主存档的块若留在预约表，会被下一次系统存档（kidoku/gsd）一起写出，
//     官方读档按维数不符拒绝）。SAVEEND 仍会清（幂等）。
//     目标文件已存在时，本次未预约的旧块**原样保留**（官方 SAVE[FILE]
//     是对已有容器的更新，不是整份重建）。
//  3. FILEACT/SAVE 刷盘**默认可写**；显式构造只读状态机（单测/观察模式）
//     才拒绝并挂号。
//  4. 事件是**事实记录**；SAVE/LOAD/SAVEEND 的语义经 SaveHost 同步契约进入
//     本状态机（ApplyEvent 对它们不做事）；只有 SaveEnd() 清预约并计数，
//     事件路径不再重复清（参考 `SaveHost::apply_event` 同口径）。
//     FILEACT/SAVEINFO/FILEINFO 也走事件事实路径。

// MaxSaveDiags 是诊断环上限（与 Engine 侧 sound 诊断同量级）。
const MaxSaveDiags = 8192

// MaxSaveDNO 是 SAVE/LOAD 的 DNO 值域上限（手册 file/save.html：1~1024）。
const MaxSaveDNO uint32 = 1024

// saveCodeXxx 是存档域用到的**已登记**诊断码。
//
// 为什么不用参考实现的 `sv.*` 码表：本移植的诊断码表（diag 包）不在本次
// 改动范围内，擅自新增码会让码表唯一性/AllCodes 守卫与实际使用脱节。这里
// 明确映射到语义最接近的已登记码，并保留原语义（细节文本说明是什么事）。
const (
	// saveCodeMissing 是存档文件/目录不存在（原 sv.file.missing）。
	saveCodeMissing = diag.CodeVfsMissing
	// saveCodeWrite 是删/写/复制失败与写盘拒绝（原 sv.file.write / sv.write.refused）。
	saveCodeWrite = diag.CodeSaveIO
	// saveCodeContainer 是 YSSD 容器/载荷解析失败（原 sv.container）。
	saveCodeContainer = diag.CodeSaveCorrupt
	// saveCodeArg 是参数缺失/越界/类型不符（原 sv.arg.*）。
	saveCodeArg = diag.CodeCmdSlot
	// saveCodePath 是路径越界拒绝（原 sv.path.escape）。
	saveCodePath = diag.CodeVfsPath
	// saveCodeUnimpl 是已挂号未实现的支（图层导出/EXEC）。
	saveCodeUnimpl = diag.CodeCmdUnimplemented
	// saveCodeCorrupt 是块载荷结构损坏（与容器级 saveCodeContainer 同源，
	// 单独命名只为读取点更清楚）。
	saveCodeCorrupt = diag.CodeSaveCorrupt
)

// SlotFile 是一个存档槽文件（`save/*.sd`）的盘上事实。
type SlotFile struct {
	// Name 是文件名（save 根内相对名）。
	Name string
	// Size 是字节数。
	Size int64
	// Blocks 是块数（容器头 +0x08）。
	Blocks uint32
	// Dnos 是 DNO → 块变量 id（0 = 配置/多变量等非单变量块）。
	Dnos map[uint32]uint16
}

// ReservedFact 是一次 SAVE[DNO] 预约（**值快照**）。
//
// 形态 = 官方预约表的内核投影：块类型 0 = 单变量（整组快照）；块类型 2 =
// 多变量组（逐子块，顺序 = 工程变量表序）；块类型 1 = 图层图像；块类型 3 =
// 任务执行位（内核投影，写盘映射为 btype0 STR 值）。同 DNO 重复预约 = 替换。
type ReservedFact struct {
	// Dno 是 SAVE/LOAD 参数（1..=1024）。
	Dno uint32
	// Btype 是内核块类型（0/1/2/3）。
	Btype byte
	// VarID 是块头目标变量 id（组块 = 0，子块各带）。
	VarID uint16
	// Snap 是块类型 0 的整组快照（nil = 非块类型 0）。
	Snap *VarSnapshot
	// Subs 是块类型 2 的子变量（var_id + 快照）。
	Subs []GroupVarSnapshot
	// Image 是块类型 1 的图层图像。
	Image *CapturedImage
	// ScriptPos 是块类型 3 的执行位串与线格式。
	ScriptPos []byte
	Wire      ScriptPosWire
}

// SaveSnapshot 是槽位表的确定性快照（诊断/用例摘要用；不含时间戳等易变事实）。
type SaveSnapshot struct {
	// Slots 是盘上槽文件（按文件名排序）。
	Slots []SlotFile
	// Reservations 是当前未刷盘的 SAVE 预约（按 DNO 排序）。
	Reservations []ReservedFact
	// 累计事件计数。
	SaveCalls    uint64
	LoadCalls    uint64
	SaveendCalls uint64
	FileactCalls uint64
}

// SaveState 是存档/文件域宿主状态。
type SaveState struct {
	// root 是 save 根（唯一的盘上事实来源与写盘根）。
	root string
	// fs 是文件系统端口（平台注入口；零值退化为 NativeSaveFs）。
	fs SaveFsHandle
	// writable 是否允许 SAVE 刷盘 / FILEACT 落盘。
	writable bool
	// slots 是盘上槽表（按文件名排序；RefreshSlots 重建）。
	slots map[string]SlotFile
	// containerVersion 是宿主注入的容器版本（官方 exe 的 LOAD 校验常量）。
	//
	// 这是**写盘器常量**，不是工程 yscfg/引擎版本：实测 0.495→0x1E0、
	// 0.479→0x138、0.466→0x0C0、0.481→0x1E1。官方引擎 LOAD 精确比对它，
	// 不等即报「セーブデータのバージョンが異なります」（yse 108040），
	// 所以写盘必须用它；盘上只有本引擎旧产物时也要以它纠正。
	containerVersion uint32
	hasContainer     bool
	// learnedVersion 是盘上槽文件学到的容器版本（无官方 exe 可探测时的证据）。
	learnedVersion uint32
	hasLearned     bool
	// pathCodec 是**脚本文件名**的编码（DIV-RT-081 双投影用）。
	//
	// 只用于「脚本可见名 ↔ 盘上名」的前缀比较与还原，不参与块内文本值：
	// 存档参数是 CP932 字节原名，而 `SaveState.ConfinedPath` 拼的是真实
	// 文件系统根。零值 = CP932（官方 Windows 构建的默认代码页）。
	pathCodec format.Codec
	// blockCodec 是块载荷压缩层：从盘上 .sd 学到的值（0.495 SDK = zlib；
	// 0.481 商业包随包带 YSSnp.dll = Snappy）。nil = 还没见过存档 ⇒ 写 zlib。
	blockCodec *format.BlockCodec
	// learnedLayout 是盘上学到的容器布局（结构裁决；0.263 系统存档 =
	// 旧式记录表）。写盘必须沿用同一布局：0.263 官方 LOAD 不认识现代
	// 0x400 偏移表，内核也不该把系统的 gsd/kidoku/seld 改写成另一种结构。
	learnedLayout    format.YssdLayout
	hasLearnedLayout bool
	// containerLayout 是宿主显式注入的布局覆盖（无盘上样本时使用）。
	containerLayout    format.YssdLayout
	hasContainerLayout bool
	// imageLayoutOverride 是宿主显式注入的图像块布局（v555 与 0.495 共用
	// 容器 0x1E0，但描述符分别为 A=1680/+0x88 与 A=1600/+0x78）。
	imageLayoutOverride    ImageLayout
	hasImageLayoutOverride bool
	// learnedImageLayout 是从同目录**官方存档**的图像块学到的描述符布局。
	//
	// 容器版本 0xC0 横跨 0.2xx 与 0.45x 两代，图像布局并不随容器版本唯一
	// 确定（0.289 官方 = A=0x2B0/+0x258；0.466 = A=0x5F0/+0x68）。因此
	// 以盘上官方产物为准，学习优先于 ProfileFor 的静态表。
	learnedImageLayout    ImageLayout
	hasLearnedImageLayout bool
	// learnedBtype0 是从同目录存档学到的 btype 0 var_id 策略。
	learnedBtype0    Btype0VarID
	hasLearnedBtype0 bool
	// reservations 是未刷盘预约（DNO → 快照；同 DNO 覆盖）。
	reservations map[uint32]ReservedFact
	// stagedDNOs 是当前写盘窗口已暂存的 DNO（官方 `DAT_0086a13c` 的占用表）。
	//
	// 每次成功序列化（SAVE[FILE]/SAVE[MEM]）后清零，对应官方
	// `FUN_00469ac0(-1)` 释放全部块缓冲；重复预约只在同一窗口内成立。
	// 包含 SAVE[MEM=99999] 立即占用的 DNO=1024。
	stagedDNOs map[uint32]bool
	// stagedBlocks 是当前窗口由**普通 SAVE 预约**暂存的 DNO（不含内存包）。
	//
	// 用于区分"普通 1024 先、包后到"与已刷盘旧预约：前者包覆盖时需要
	// 留痕，后者只是更新盘上已有块。
	stagedBlocks map[uint32]bool
	// duplicateDNOError 表示带 MEM 的 SAVE 表是否把"同一写盘窗口内重复
	// 预约 DNO"当错误（0.481/0.494/0.500/0.555；0.495/0.479 是替换语义）。
	duplicateDNOError bool
	// memSlots 是 `SAVE[MEM=n]` 的内存存档槽（n → 容器字节）。
	//
	// v555 处理体：SAVE[MEM=n] 把当前预约表按与 SAVE[FILE] 相同的 YSSD
	// 容器序列化；LOAD[MEM=n] 从同一槽读。槽号是脚本表达式（实测覆盖
	// 0..=90000+），所以用稀疏表，不设人为上限。
	memSlots map[uint32][]byte
	// packedMem 是 `SAVE[MEM=99999]` 的打包结果（完整 YSSD 块体）。
	packedMem []byte
	// memPackPending 表示 packedMem 等待下一次 SAVE[FILE]/SAVE[MEM] 写出
	// （写盘成功后消费）。
	memPackPending bool
	// diags 是诊断环（容量上限 MaxSaveDiags，超限丢最旧并记账）。
	diags        []diag.Diag
	diagsDropped uint64
	saveCalls    uint64
	loadCalls    uint64
	saveendCalls uint64
	fileactCalls uint64
}

// NewSaveState 建存档状态机。writable=false 时 FILEACT 的删除/复制与 SAVE
// 刷盘被拒绝并挂号（只读观察模式）。
func NewSaveState(root string, writable bool) *SaveState {
	return NewSaveStateWithFs(root, writable, SaveFsHandle{})
}

// NewSaveStateWithFs 建状态机并注入文件系统端口（跨平台注入口）。
func NewSaveStateWithFs(root string, writable bool, fsHandle SaveFsHandle) *SaveState {
	return &SaveState{
		root:         root,
		fs:           fsHandle,
		writable:     writable,
		slots:        map[string]SlotFile{},
		reservations: map[uint32]ReservedFact{},
		stagedDNOs:   map[uint32]bool{},
		stagedBlocks: map[uint32]bool{},
		memSlots:     map[uint32][]byte{},
		pathCodec:    format.CodecCp932,
	}
}

// Handle 是 SaveFsHandle 的别名（参数类型简写，避免调用点写长名）。
type Handle = SaveFsHandle

// Fs 返回文件系统端口句柄（宿主诊断/复用）。
func (s *SaveState) Fs() SaveFsHandle { return s.fs }

// Root 返回 save 根。
func (s *SaveState) Root() string { return s.root }

// Writable 报告 FILEACT / SAVE 是否允许落盘。
func (s *SaveState) Writable() bool { return s.writable }

// SetWritable 调整可写性（观察模式/单测用）。
func (s *SaveState) SetWritable(v bool) { s.writable = v }

// Slots 是当前盘上槽表（RefreshSlots 的缓存视图，按文件名序）。
func (s *SaveState) Slots() []SlotFile {
	names := make([]string, 0, len(s.slots))
	for name := range s.slots {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]SlotFile, 0, len(names))
	for _, name := range names {
		out = append(out, s.slots[name])
	}
	return out
}

// ReservationsLen 是当前未刷盘预约数。
func (s *SaveState) ReservationsLen() int { return len(s.reservations) }

// Reservations 是当前未刷盘预约（按 DNO 升序）。
func (s *SaveState) Reservations() []ReservedFact {
	dnos := make([]uint32, 0, len(s.reservations))
	for dno := range s.reservations {
		dnos = append(dnos, dno)
	}
	sort.Slice(dnos, func(i, j int) bool { return dnos[i] < dnos[j] })
	out := make([]ReservedFact, 0, len(dnos))
	for _, dno := range dnos {
		out = append(out, s.reservations[dno])
	}
	return out
}

// Snapshot 是确定性快照（用例摘要/诊断）。
func (s *SaveState) Snapshot() SaveSnapshot {
	return SaveSnapshot{
		Slots:        s.Slots(),
		Reservations: s.Reservations(),
		SaveCalls:    s.saveCalls,
		LoadCalls:    s.loadCalls,
		SaveendCalls: s.saveendCalls,
		FileactCalls: s.fileactCalls,
	}
}

// TakeDiags 取走诊断（最旧在前；调用方负责消费）。
func (s *SaveState) TakeDiags() []diag.Diag {
	out := s.diags
	s.diags = nil
	return out
}

// DiagsDropped 是累计被丢弃的诊断数（超限记账）。
func (s *SaveState) DiagsDropped() uint64 { return s.diagsDropped }

// pushDiag 入环；超限丢最旧并计数。
func (s *SaveState) pushDiag(d diag.Diag) {
	if len(s.diags) >= MaxSaveDiags {
		s.diags = append(s.diags[:0], s.diags[1:]...)
		s.diagsDropped++
	}
	s.diags = append(s.diags, d)
}

// atCommand 给诊断补命令名/帧号（宿主只拿得到事件帧号）。
func atCommand(d diag.Diag, frame uint64, command string) diag.Diag {
	return diag.AtScript(d, fmt.Sprintf("sv@frame%d", frame), 0, command)
}

// RefreshSlots 重新扫描 save 根，重建盘上槽表。每个 `.sd` 只读头部与偏移表
// （不逐块解压；大存档也不贵）。解析失败的文件挂号并跳过，不影响其余槽。
func (s *SaveState) RefreshSlots() {
	s.slots = map[string]SlotFile{}
	entries, err := s.fs.get().List(s.root)
	if err != nil {
		return
	}
	// 盘上容器版本样本（名字 + 版本）；循环后统一选举，见 electVersion。
	var samples []struct {
		name    string
		version uint32
	}
	// 盘上布局：同目录只该有一种；若混入了本引擎早先写错的现代容器，
	// 以旧式（Legacy）为准 —— 能写出 Legacy 的目录说明官方引擎是旧式，
	// 现代文件反而是本引擎的旧产物。
	sawLegacy, sawModern := false, false
	for _, entry := range entries {
		// 与旧口径同：大小写敏感（只认小写 .sd；官方产物都是小写）。
		if entry.IsDir || !strings.HasSuffix(entry.Name, ".sd") {
			continue
		}
		name := entry.Name
		path := filepath.Join(s.root, name)
		bytes, err := s.fs.get().Read(path)
		if err != nil {
			s.pushDiag(diag.WithDetail(diag.Recoverable(saveCodeMissing, diag.BoundaryDomain),
				"槽文件不可读: %s", name))
			continue
		}
		save, d := format.ParseYssd(bytes, name)
		if d.Code != "" {
			s.pushDiag(diag.WithDetail(diag.Recoverable(saveCodeContainer, diag.BoundaryDomain),
				"槽文件解析失败: %s: %s", name, d.Error()))
			continue
		}
		samples = append(samples, struct {
			name    string
			version uint32
		}{name, save.Version})
		switch save.Layout {
		case format.YssdLayoutLegacy:
			sawLegacy = true
		default:
			sawModern = true
		}
		// 压缩层同样只学一次：取**第一条能判定**的单层块（btype 2 的外层
		// 裸流与 DNO=1024 内存包槽判不了，跳过）。
		if s.blockCodec == nil {
			for i := range save.Entries {
				if codec, ok := format.BlockCodecZlib.Detect(&save.Entries[i]); ok {
					c := codec
					s.blockCodec = &c
					break
				}
			}
		}
		sawBtype0, nonzeroVar := false, false
		dnos := map[uint32]uint16{}
		for i := range save.Entries {
			e := &save.Entries[i]
			// 配置/多变量块没有单一目标变量 ⇒ 记 0。
			varID := uint16(0)
			if e.Btype == 0 {
				varID = e.VarID
				sawBtype0 = true
				if e.VarID != 0 {
					nonzeroVar = true
				}
			}
			dnos[e.Dno] = varID
			// 图像块布局从**官方产物**学：容器 0xC0 横跨两代，静态表不足以
			// 唯一确定（0.289 = A0x2B0，0.466 = A0x5F0）。
			if e.Btype == 1 && !s.hasLearnedImageLayout {
				if raw, dd := e.Decompress(name); dd.Code == "" {
					if layout, ok := detectImageLayout(raw); ok {
						s.learnedImageLayout = layout
						s.hasLearnedImageLayout = true
						s.pushDiag(diag.WithDetail(diag.New(saveCodeContainer, diag.SeverityInfo,
							diag.BoundaryDomain),
							"图像块布局从 %s 学到 A=%d w/h@+%#x", name, layout.DescriptorLen, layout.WHOffset))
					}
				}
			}
		}
		if sawBtype0 {
			if nonzeroVar {
				s.learnedBtype0, s.hasLearnedBtype0 = Btype0Actual, true
			} else {
				s.learnedBtype0, s.hasLearnedBtype0 = Btype0Zero, true
			}
		}
		s.slots[name] = SlotFile{
			Name: name, Size: int64(len(bytes)), Blocks: uint32(len(save.Entries)), Dnos: dnos,
		}
	}
	// 盘上没有任何可解析的 `.sd`（或目录暂时不可读）⇒ 保留旧学习值；
	// 有样本则重算（混合目录里本引擎旧产物可能污染多数票，选举规则见
	// electVersion）。
	if len(samples) > 0 {
		if version, ok := electVersion(samples); ok {
			s.learnedVersion, s.hasLearned = version, true
		}
	}
	if sawLegacy {
		s.learnedLayout, s.hasLearnedLayout = format.YssdLayoutLegacy, true
	} else if sawModern {
		s.learnedLayout, s.hasLearnedLayout = format.YssdLayoutModern, true
	}
}

// electVersion 是盘上容器版本选举（确定性）。
//
// 优先采信**系统槽**（非 `saveNNNNN.sd`：gsd/seld/kidok/extra/config/…）：
// 它们由官方脚本先于玩家槽写出，且被覆写时沿用原版本，最能代表官方写盘器
// 常量；系统槽版本一致时直接采用。否则按出现次数取多数，平票取较小版本
// （二者都只是盘上证据不足时的确定性规则）。
func electVersion(samples []struct {
	name    string
	version uint32
}) (uint32, bool) {
	if len(samples) == 0 {
		return 0, false
	}
	var system uint32
	haveSystem := false
	systemAgree := true
	for _, sm := range samples {
		if isSlotSaveName(sm.name) {
			continue
		}
		if !haveSystem {
			system, haveSystem = sm.version, true
			continue
		}
		if system != sm.version {
			systemAgree = false
			break
		}
	}
	if systemAgree && haveSystem {
		return system, true
	}
	counts := map[uint32]int{}
	for _, sm := range samples {
		counts[sm.version]++
	}
	best := uint32(0)
	bestCount := -1
	for version, count := range counts {
		if count > bestCount || (count == bestCount && version < best) {
			best, bestCount = version, count
		}
	}
	return best, bestCount >= 0
}

// isSlotSaveName 报告名字是否形如 `saveNNNNN.sd`（12 字节、4..9 位全数字）。
//
// 这是"玩家槽"的判据：它们可以是本引擎旧产物，不能用来代表官方写盘器常量。
func isSlotSaveName(name string) bool {
	b := []byte(name)
	if len(b) != 12 || !strings.HasPrefix(name, "save") || !strings.HasSuffix(name, ".sd") {
		return false
	}
	for _, c := range b[4:9] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// ApplyEvent 消费一条域事件（Vm 在**命令时刻**同步喂入；只关心
// DomainSave / DomainFile）。
func (s *SaveState) ApplyEvent(ev *VmEvent, yscm *YscmTable) {
	if ev == nil || ev.Kind != EventDomainCall {
		return
	}
	if ev.Domain != DomainSave && ev.Domain != DomainFile {
		return
	}
	args := saveEventArgs(ev, yscm)
	switch ev.Name {
	case "SAVE", "LOAD":
		// 这两条经 SaveHost 同步契约处理（预约/刷盘/拉取都在命令时刻），
		// 事件流里不再重复消费（计数走同步路径）。
	case "SAVEEND":
		// 官方 `op_saveend` 只做两件事：发域事件、调宿主 `save_end()`
		// （`host.save_end()` 清块缓冲），`apply_event` 对 SAVEEND **不再**
		// 重复消费。本移植的 opSaveend 已经走这条同步调用，事件分支若再清
		// 一次会把 `saveend_calls` 记成 2；这里保持 no-op，计数/清预约的
		// 唯一落点是 [SaveState.SaveEnd]。
		// 官方 SAVEEND 连未冲刷的 500 槽内存包一起丢弃，不能留到下一次
		// SAVE[FILE] —— 该语义由 SaveEnd() 的 finishWindow() 完成。
	case "FILEACT":
		s.fileactCalls++
		s.applyFileact(ev.Frame, args)
	case "SAVEINFO":
		// 官方 no-op（REA 0x44e1c8：守卫后 xor eax,eax; ret；不读参数/不写
		// LET）。VM 已按 Noop 分派，这里保留空分支兼容旧事件流。
	case "FILEINFO":
		// 查询已全部由内核实现（opFileinfo），宿主这里**不得**再对每条事件
		// 无条件报「未实现」——那会产出与事实相反的误报。
	default:
		s.pushDiag(atCommand(diag.WithDetail(diag.Unimplemented(saveCodeUnimpl, diag.BoundaryDomain),
			"存档/文件域命令 %s 未接线", ev.Name), ev.Frame, ev.Name))
	}
}

// saveArg 是一条域事件里的参数（名字来自工程 yscm 参数表）。
//
// 为什么按名字而不是槽号：0.466→v494 的参数槽号整体位移过，写死槽号会让
// 某一代静默取到相邻参数（FILEACT 的 FILE/FILE2 尤其致命）。
type saveArg struct {
	Name  string
	Value Value
}

// saveEventArgs 是一条事件的参数表（按参数声明序）。
func saveEventArgs(ev *VmEvent, yscm *YscmTable) []saveArg {
	if yscm == nil {
		return nil
	}
	idx := yscm.IndexOf(ev.Name)
	if idx < 0 {
		return nil
	}
	out := make([]saveArg, 0, len(ev.Args))
	for _, a := range ev.Args {
		decl := yscm.Param(idx, a.Slot)
		if decl == nil {
			continue
		}
		out = append(out, saveArg{Name: decl.Name, Value: a.Value})
	}
	return out
}

// ---------------------------------------------------- 同步契约

// Reserve 是 `SAVE[DNO=n SET=@x]`：预约一块（块类型 0），**快照当前值**。
//
// DNO=1024 是嵌套容器槽（DIV-RT-056），不是普通单层变量块：拒绝预约并挂号，
// 由调用方按「让出该块」处理（与参考实现 `DNO 越界` 同族的显式拒绝）。
func (s *SaveState) Reserve(dno uint32, varr VarRef, snap VarSnapshot) diag.Diag {
	s.saveCalls++
	if d := s.checkReservableDNO(dno); d.Code != "" {
		return d
	}
	sn := snap
	s.reservations[dno] = ReservedFact{Dno: dno, Btype: 0, VarID: varr.ID, Snap: &sn}
	s.stageReservation(dno)
	return diag.Diag{}
}

// ReserveGroup 是 `SAVE[DNO=n G_<族><组>=1]`：预约一块（块类型 2），逐子块
// 快照（顺序 = 工程变量表序）。
func (s *SaveState) ReserveGroup(dno uint32, ty ElemType, group byte, vars []GroupVarSnapshot) diag.Diag {
	_, _ = ty, group
	s.saveCalls++
	if d := s.checkReservableDNO(dno); d.Code != "" {
		return d
	}
	s.reservations[dno] = ReservedFact{Dno: dno, Btype: 2, VarID: 0, Subs: append([]GroupVarSnapshot(nil), vars...)}
	s.stageReservation(dno)
	return diag.Diag{}
}

// ReserveImageBlock 是 `SAVE[DNO=n ID=图层]`：预约一块（块类型 1），内容 = 命令
// 时刻图层表面像素；形状必须自洽（rgba 长 = w*h*4 且非零）。
func (s *SaveState) ReserveImageBlock(dno uint32, image CapturedImage) diag.Diag {
	s.saveCalls++
	if d := s.checkReservableDNO(dno); d.Code != "" {
		return d
	}
	need := image.LenBytes()
	if need == 0 || len(image.RGBA) != need {
		return diag.WithDetail(diag.Recoverable(saveCodeContainer, diag.BoundaryDomain),
			"SAVE[ID] 图像形状非法: %dx%d 需要 %d 字节,实有 %d",
			image.Width, image.Height, need, len(image.RGBA))
	}
	cp := image
	s.reservations[dno] = ReservedFact{Dno: dno, Btype: 1, VarID: 0, Image: &cp}
	s.stageReservation(dno)
	return diag.Diag{}
}

// ReserveImage 是旧形态（只有像素、无尺寸）。
//
// 从像素长度**反推不出**唯一尺寸（1xN 与 Nx1 同长；且屏幕尺寸随工程变化），
// 猜一个尺寸写出去 = 官方读档时缩略图错位甚至整块拒收。因此这里**不预约**、
// 只挂一条 Recoverable 诊断（细节说明需要尺寸），并返回成功 —— 不返回错误
// 是刻意的：SAVE[ID] 的处理器把非空诊断当作"让出任务"，一个缩略图缺失不该
// 卡住整段存档脚本（变量块仍会照常写盘）。
//
// 要真正写出缩略图，用 ReserveImageBlock（带尺寸），或让宿主绑定 VM
// （SaveHostFS.BindVm 用屏幕尺寸补齐）。
func (s *SaveState) ReserveImage(dno uint32, image []byte) diag.Diag {
	s.saveCalls++
	if d := s.checkReservableDNO(dno); d.Code != "" {
		return d
	}
	s.pushDiag(diag.WithDetail(diag.Recoverable(saveCodeContainer, diag.BoundaryDomain),
		"SAVE[ID] DNO=%d: 图像缺尺寸(%d 字节像素),按未知形状跳过该缩略图块", dno, len(image)))
	return diag.Diag{}
}

// ReserveScriptPos 预约一个任务执行位块（内核投影；写盘映射为 btype0 STR 值）。
func (s *SaveState) ReserveScriptPos(dno uint32, blob []byte, wire ScriptPosWire) diag.Diag {
	s.saveCalls++
	if d := s.checkReservableDNO(dno); d.Code != "" {
		return d
	}
	s.reservations[dno] = ReservedFact{
		Dno: dno, Btype: SaveBlockTypeScriptPos,
		ScriptPos: append([]byte(nil), blob...), Wire: wire,
	}
	s.stageReservation(dno)
	return diag.Diag{}
}

// stageReservation 记录一个普通预约占用的 DNO（官方块缓冲占用表）。
func (s *SaveState) stageReservation(dno uint32) {
	s.stagedDNOs[dno] = true
	s.stagedBlocks[dno] = true
}

// DnoLimit 是当前布局允许的 SAVE/LOAD DNO 上限。
//
// 现代块表是 1..=1024（手册值域）；旧式记录表没有偏移表，官方 0.263 的
// 存档界面实际用 1301..1307 / 2010 号元数据块，因此不设人为上限。
func (s *SaveState) DnoLimit() uint32 {
	if s.ContainerLayout() == format.YssdLayoutLegacy {
		return ^uint32(0)
	}
	return MaxSaveDNO
}

// checkReservableDNO 是预约 DNO 的统一校验。
//
// The current YSSD writer only has a table address for DNO 1 and above.
// Some commercial LOAD[MEM] handlers accept a zero input, but the reference
// has no safe wire representation for writing block zero. Reject it before
// staging so neither SAVE[MEM] nor a later SAVE[FILE] can corrupt the table.
//
// **1024 不是保留号**（DIV-RT-078）：带 MEM 的 SAVE 处理体对普通
// `SAVE[DNO=1024 SET=…]` 与其它 DNO 同路（全函数无 `0x400` 比较）；
// `SAVE[MEM=99999]` 的包由 PackMem 直接写 DNO=1024 块缓冲。普通块在同一
// 写盘窗口重复预约由 SetDuplicateDNOError(true) 拒绝（0.481/0.494/0.500/0.555）；
// 0.495/0.479 仍是替换语义。包与普通 1024 相遇时包覆盖（官方不查重复）。
func (s *SaveState) checkReservableDNO(dno uint32) diag.Diag {
	limit := s.DnoLimit()
	if dno == 0 || dno > limit {
		return diag.WithDetail(diag.Recoverable(saveCodeArg, diag.BoundaryDomain),
			"SAVE DNO=%d 越界(1..=%d)", dno, limit)
	}
	if s.duplicateDNOError && s.stagedDNOs[dno] {
		return diag.WithDetail(diag.Recoverable(saveCodeArg, diag.BoundaryDomain),
			"带 MEM 的 SAVE DNO=%d 在同一写盘窗口内重复预约"+
				"(官方 SAVE 处理体的重复检查直接返回 -1,不覆盖前一块)", dno)
	}
	return diag.Diag{}
}

// SetDuplicateDNOError 声明带 MEM 的表在同一写盘窗口重复预约 DNO 是否报错。
//
// 证据：v555 `SAVE 0x44b874:155` 在写块前查 `DAT_0086a13c[DNO]` 非零即错误
// 返回 -1；0.495/0.479 保持既有替换语义。由引擎按命令表是否带 MEM 注入。
func (s *SaveState) SetDuplicateDNOError(reject bool) { s.duplicateDNOError = reject }

// ContainerVersion 是当前写盘将采用的存档容器版本（宿主注入优先，其次盘上
// 学到的；都没有 = ok=false）。
func (s *SaveState) ContainerVersion() (uint32, bool) {
	if s.hasContainer {
		return s.containerVersion, true
	}
	if s.hasLearned {
		return s.learnedVersion, true
	}
	return 0, false
}

// SetContainerVersion 注入**官方引擎的写盘容器版本**（官方 exe LOAD 校验常量）。
//
// 优先级高于盘上学到的值：混合目录（本引擎旧产物 + 官方存档）里只有它保证
// 官方读得动。传 0 = 清除注入。
func (s *SaveState) SetContainerVersion(version uint32) {
	s.containerVersion = version
	s.hasContainer = version != 0
}

// BlockCodec 是写盘将采用的块压缩层（nil = 还没见过存档，写 zlib）。
func (s *SaveState) BlockCodec() *format.BlockCodec { return s.blockCodec }

// SetBlockCodec 由宿主显式指定块压缩层（引擎代号信号：随包带 YSSnp.dll =
// Snappy）。优先于盘上学到的值：混合目录里以引擎代号为准。
func (s *SaveState) SetBlockCodec(codec format.BlockCodec) {
	c := codec
	s.blockCodec = &c
}

// ContainerLayout 是当前写盘将采用的容器布局（宿主注入优先，其次盘上学到
// 的；缺省现代）。
func (s *SaveState) ContainerLayout() format.YssdLayout {
	if s.hasContainerLayout {
		return s.containerLayout
	}
	if s.hasLearnedLayout {
		return s.learnedLayout
	}
	return format.YssdLayoutModern
}

// SetContainerLayout 是宿主显式指定容器布局（无盘上样本时的兜底；有样本时
// 以盘上为准）。
func (s *SaveState) SetContainerLayout(layout format.YssdLayout) {
	s.containerLayout = layout
	s.hasContainerLayout = true
}

// SetImageLayoutOverride 覆盖图像块描述符布局（nil/零值 = 继续按容器版本档案）。
//
// v555 与 0.495 共用容器 `0x1E0`；写侧只有语义层知道当前是 v555，因此由
// 引擎在装配时注入 `LayoutV555`。
func (s *SaveState) SetImageLayoutOverride(layout *ImageLayout) {
	if layout == nil {
		s.hasImageLayoutOverride = false
		return
	}
	s.imageLayoutOverride = *layout
	s.hasImageLayoutOverride = true
}

// EffectiveImageLayout 是本次写盘采用的图像块布局。
//
// 优先级：宿主显式覆盖（v555）→ 同目录官方存档学到的布局 →
// ProfileFor(容器版本) 静态表。容器版本 0xC0 横跨 0.2xx/0.45x 两代图像
// 布局，静态表只能兜底，盘上官方产物才是事实。
func (s *SaveState) EffectiveImageLayout(version uint32) *ImageLayout {
	if s.hasImageLayoutOverride {
		l := s.imageLayoutOverride
		return &l
	}
	if s.hasLearnedImageLayout {
		l := s.learnedImageLayout
		return &l
	}
	return LayoutForContainerVersion(version)
}

// MemSlotsLen 是当前内存存档槽数（SAVE[MEM] 写入后保留；SAVEEND 不清它们，
// 官方 SAVEEND 只清预约表）。
func (s *SaveState) MemSlotsLen() int { return len(s.memSlots) }

// MemSlot 取一个内存存档槽的原始容器字节。
func (s *SaveState) MemSlot(slot uint32) ([]byte, bool) {
	b, ok := s.memSlots[slot]
	return b, ok
}

// PackedMem 是上次 SAVE[MEM=99999] 的打包缓冲（完整 YSSD 块体）。
func (s *SaveState) PackedMem() []byte { return s.packedMem }

// SetPathCodec 注入**存档文件名**的脚本编码（DIV-RT-081）。
//
// 只影响 `ConfinedPath` 对「脚本可见绝对路径」的前缀识别；盘上真实根、
// 块内文本值与压缩层都不受它影响（块压缩层见 SetBlockCodec）。零值 = CP932。
func (s *SaveState) SetPathCodec(codec format.Codec) { s.pathCodec = codec }

// PathCodec 返回当前存档文件名编码（诊断/测试用）。
func (s *SaveState) PathCodec() format.Codec { return s.pathCodec }

// relativeNameFromScriptPath 把「脚本可见的 save 根绝对路径」还原成真实根
// 下的**相对名**；不是该前缀时返回 ok=false（调用方走原有路径逻辑）。
//
// 为什么必须做这一步（DIV-RT-081）：脚本的 `$_SAVE_PATH` 是按工程 code-page
// 编码的文本（`scriptDir`），而盘上根是 UTF-8 的真实路径。当真实根含本
// code-page 不能表示的字符时，投影里会出现 `?`，脚本拼出的绝对路径与真实
// 根**按字节不可比**；直接 `Join(root, 绝对名)` 会得到错误目标。这里只做
// **前缀识别**：投影根 + 段边界之后的部分转成相对名，再交给原有 confinement
// （`hasParentComponent`/`underRoot`/`Canonicalize`）校验，绝不放开 `..`。
//
// 只在段边界匹配：`/root/save2/x` 不能被 `/root/save` 前缀接受。
func (s *SaveState) relativeNameFromScriptPath(name string) (string, bool) {
	root := strings.TrimRight(projectScriptPath(s.root, s.pathCodec), "/")
	if root == "" {
		return "", false
	}
	if name == root {
		return ".", true
	}
	return strings.CutPrefix(name, root+"/")
}

// Flush 是 `SAVE[FILE="x"]`：刷盘。按 DNO 升序流出**预约时**的快照。
//
// 生命周期（DIV-RT-085，与参考 `SaveState::flush` 同口径）：
//   - 目标文件已存在 ⇒ 读回旧容器，**未预约的旧块原样重放**（官方 SAVE[FILE]
//     是更新已有容器，不是整份重建；`es_textkidoku.yst` 只预约 1001..1004，
//     但官方 kidoku.sd 仍有上次阅读位置块）；
//   - 写盘成功后**释放预约表**（官方 `FUN_00469ac0(-1)`）：块快照只属于
//     本次写盘窗口，留着会被下一个系统存档带走（主存档 DNO=5 写进 kidoku.sd
//     导致官方读档维数不符）。
//
// 容器版本优先级（与参考一致）：
//  1. 宿主注入的官方 exe 校验常量（SetContainerVersion）；
//  2. 同目录 `.sd` 学到的版本（官方存档是盘上事实）；
//  3. 目标文件自身的版本（读改写兼容）；
//  4. 按压缩层的现代默认，并记一条 verbose 诊断（兜底，不是取证）。
func (s *SaveState) Flush(file string) diag.Diag {
	if !s.writable {
		return diag.WithDetail(diag.Recoverable(saveCodeWrite, diag.BoundaryDomain),
			"SAVE[FILE=%s] 拒绝:save 根为只读模式(显式构造)", file)
	}
	path, d := s.ConfinedPath(file)
	if d.Code != "" {
		return d
	}
	// `SAVE[MEM=99999]` 预处理过的 500 槽内存包：紧接的文件存档把它原样写成
	// DNO=1024 块体（官方 FUN_0044d7a8 的 12 字节块头 + 500 条槽记录）。
	// 系统存档不调用 MEM=99999，因此没有该块。
	memPack := s.pendingPack()
	if memPack != nil && !isPlayerSaveName(file) {
		// 官方消费时机仍按「下一次 SAVE[FILE]」建模；系统存档先到时留痕。
		s.pushDiag(diag.WithDetail(diag.New(saveCodeContainer, diag.SeverityVerbose, diag.BoundaryDomain),
			"SAVE[FILE=%s] 带走了 SAVE[MEM=99999] 内存包(文件名不是 save*)", file))
	}
	// 旧容器读/解析失败只挂号并走“从零重建”（保持既有可玩性）；
	// 只有不存在才是真正的空表。旧块体保持原字节（不重新压缩）。
	var targetVersion uint32
	var hasTarget bool
	targetLayout := format.YssdLayoutModern
	hasTargetLayout := false
	preserved := map[uint32][]byte{}
	preservedLegacy := map[uint32]format.YssdEntry{}
	if raw, err := s.fs.get().Read(path); err != nil {
		if !isNotExist(err) {
			s.pushDiag(diag.WithDetail(diag.Recoverable(saveCodeWrite, diag.BoundaryDomain),
				"SAVE[FILE=%s] 读取旧容器失败,按从零重建覆盖(目标 %s): %v", file, path, err))
		}
	} else {
		targetVersion, hasTarget = ContainerVersionOf(raw)
		old, pd := format.ParseYssd(raw, file)
		if pd.Code != "" {
			s.pushDiag(diag.WithDetail(diag.Recoverable(saveCodeContainer, diag.BoundaryDomain),
				"SAVE[FILE=%s] 旧容器解析失败,按从零重建覆盖(目标 %s): %s", file, path, pd.Error()))
		} else {
			targetLayout, hasTargetLayout = old.Layout, true
			if old.Layout == format.YssdLayoutLegacy {
				for i := range old.Entries {
					preservedLegacy[old.Entries[i].Dno] = old.Entries[i]
				}
			} else {
				for i := range old.Entries {
					preserved[old.Entries[i].Dno] = preservedBlockBody(&old.Entries[i])
				}
			}
		}
	}
	// 布局优先级 = 宿主注入 → 目标文件自身 → 盘上学习 → 现代兜底。
	layout := format.YssdLayoutModern
	switch {
	case s.hasContainerLayout:
		layout = s.containerLayout
	case hasTargetLayout:
		layout = targetLayout
	case s.hasLearnedLayout:
		layout = s.learnedLayout
	}
	version, ok := s.ContainerVersion()
	if !ok {
		version, ok = targetVersion, hasTarget
	}
	codec := format.BlockCodecZlib
	if s.blockCodec != nil {
		codec = *s.blockCodec
	}
	if !ok {
		version = codec.DefaultContainerVersion()
		s.pushDiag(diag.WithDetail(diag.New(saveCodeContainer, diag.SeverityVerbose, diag.BoundaryDomain),
			"SAVE[FILE=%s]: 无可参照的 .sd 与官方 exe 常量,容器版本按 %s 压缩层兜底为 %#x",
			file, codec.String(), version))
	}
	var pending []diag.Diag
	bytes, bd := s.buildContainer(layout, version, codec, "SAVE[FILE="+file+"]",
		preserved, preservedLegacy, memPack, &pending)
	if bd.Code != "" {
		return bd
	}
	if err := s.fs.get().MkdirAll(s.root); err != nil {
		return diag.WithDetail(diag.Recoverable(saveCodeWrite, diag.BoundaryPlatform),
			"存档目录创建失败: %v", err)
	}
	if err := s.fs.get().Write(path, bytes); err != nil {
		// 诊断必须带**解析后的绝对路径**：只报 `config.sd` 时「写到哪、目录
		// 存不存在、是否被别的进程占着」全都看不出来。
		return diag.WithDetail(diag.Recoverable(saveCodeWrite, diag.BoundaryPlatform),
			"SAVE[FILE=%s] 写入失败: %v(目标 %s)", file, err, path)
	}
	// 官方 `FUN_00469ac0(-1)`：写完文件后释放全部块缓冲/占用表。
	// 必须连预约一起清（DIV-RT-085）：块快照是**本次写盘窗口**的数据，
	// 留着会泄漏到下一个 SAVE[FILE]（主存档块被写进 kidoku.sd）。
	s.finishWindow()
	s.RefreshSlots()
	for _, d := range pending {
		s.pushDiag(d)
	}
	return diag.Diag{}
}

// SaveMem 是 `SAVE[MEM=n]`：把当前预约表序列化到内存槽。
//
// 与 [SaveState.Flush] 的差别只有目标：不写盘、不刷新盘上槽表，也**不**受
// writable 限制（那是对游戏目录的写保护，不是运行期内存状态）。预约表同样
// 在成功后清（官方 FUN_00469ac0(-1)）。
func (s *SaveState) SaveMem(slot uint32) diag.Diag {
	codec := format.BlockCodecZlib
	if s.blockCodec != nil {
		codec = *s.blockCodec
	}
	// 官方 MEM 分支序列化的是当前块缓冲，SAVE[MEM=99999] 的包已暂存在
	// DNO=1024 缓冲里，因此内存槽容器也带该块；序列化后释放全部缓冲。
	memPack := s.pendingPack()
	version, _ := s.ContainerVersion()
	if version == 0 {
		version = codec.DefaultContainerVersion()
	}
	var pending []diag.Diag
	// 布局与文件存档同口径：宿主注入 → 盘上学习 → 现代兜底。
	layout := format.YssdLayoutModern
	switch {
	case s.hasContainerLayout:
		layout = s.containerLayout
	case s.hasLearnedLayout:
		layout = s.learnedLayout
	}
	bytes, d := s.buildContainer(layout, version, codec,
		fmt.Sprintf("SAVE[MEM=%d]", slot), nil, nil, memPack, &pending)
	if d.Code != "" {
		return d
	}
	s.memSlots[slot] = bytes
	s.finishWindow()
	for _, pd := range pending {
		s.pushDiag(pd)
	}
	return diag.Diag{}
}

// PackMem 是 `SAVE[MEM=99999]`：把 0..499 号内存槽打包成官方 500 槽块体。
//
// 证据（REA 555 FUN_0044d7a8）：
//   - 12 字节头：`0` / `1` / `u16 0` / `u32 packed_total` / `u32 unpacked_total`；
//   - 每槽 `u32 raw_len | u32 comp_len | comp`；空槽 raw/comp 均为 0、不写数据；
//   - `packed_total = Σ(8 + comp_len)`，`unpacked_total = Σ(8 + raw_len)`；
//   - 压缩分支由 `DAT_00872164` 选（0 → zlib level 1）；官方样本均 `78 01`。
//
// 产物是**完整 YSSD 块体**，立即作为 DNO=1024 暂存块；下一次 SAVE[FILE] 或
// SAVE[MEM=n] 序列化块表时写出，成功后清除缓冲。
func (s *SaveState) PackMem() diag.Diag {
	pack := format.NewMemPack()
	for slot := uint32(0); slot < format.MemPackSlots; slot++ {
		pack.SetSlot(slot, s.memSlots[slot])
	}
	body := format.EncodeMemPack(pack)
	s.packedMem = body
	s.memPackPending = true
	// 官方 FUN_0044d82c 把包直接写进块缓冲的 DNO=1024 项，即**立即暂存**；
	// 同窗口已有的普通 1024 预约被覆盖（官方不查重复），包后普通 1024 再
	// 预约则命中重复检查。
	if s.stagedBlocks[format.MemPackDNO] {
		s.pushDiag(diag.WithDetail(diag.New(saveCodeContainer, diag.SeverityVerbose, diag.BoundaryDomain),
			"SAVE[MEM=99999] 内存包覆盖同窗口预约的 DNO=1024(官方包直接写块缓冲,不执行重复检查)"))
	}
	delete(s.reservations, format.MemPackDNO)
	delete(s.stagedBlocks, format.MemPackDNO)
	s.stagedDNOs[format.MemPackDNO] = true
	return diag.Diag{}
}

// LoadMemPack 是 `LOAD[FILE DNO=1024]`：读取官方 500 槽内存打包块。
//
// 证据（v555 0x4447c8 → FUN_004453f4 / 0.481 0x447406 同型）：
//   - 文件仍是 YSSD 容器；块头 12 字节 = `btype=0 strict=1 var=0
//     clen packed_total ulen unpacked_total`，**块载荷**是 500 条
//     `u32 raw_len | u32 comp_len | comp_len 字节 zlib`，载荷里没有第二份
//     12 字节头；
//   - `raw_len == 0` 是空槽（官方同时写 comp_len=0）；
//   - 读入后填 0..499 号内存槽，更高号稀疏槽保留。
func (s *SaveState) LoadMemPack(file string) diag.Diag {
	s.loadCalls++
	path, d := s.ConfinedPath(file)
	if d.Code != "" {
		return d
	}
	bytes, err := s.fs.get().Read(path)
	if err != nil {
		if isNotExist(err) {
			return diag.WithDetail(diag.Recoverable(saveCodeMissing, diag.BoundaryDomain),
				"LOAD 目标不存在: %s", file)
		}
		return diag.WithDetail(diag.Recoverable(saveCodeWrite, diag.BoundaryDomain),
			"LOAD 读取失败: %s: %v", file, err)
	}
	save, pdd := format.ParseYssd(bytes, file)
	if pdd.Code != "" {
		return diag.WithDetail(diag.Recoverable(saveCodeContainer, diag.BoundaryDomain),
			"LOAD[FILE=%s] %s", file, pdd.Error())
	}
	entry := save.Entry(format.MemPackDNO)
	if entry == nil {
		return diag.WithDetail(diag.Recoverable(saveCodeMissing, diag.BoundaryDomain),
			"LOAD[FILE=%s DNO=1024] 不在容器", file)
	}
	pack, md := format.DecodeMemPack(entry, file)
	if md.Code != "" {
		return diag.WithDetail(diag.Recoverable(saveCodeContainer, diag.BoundaryDomain),
			"LOAD[FILE=%s] %s", file, md.Detail)
	}
	// 官方包固定覆盖 0..499；更高号稀疏槽（v555 90000+ 族）保留。
	for slot := uint32(0); slot < format.MemPackSlots; slot++ {
		if raw := pack.Slot(slot); raw != nil {
			s.memSlots[slot] = raw
		} else {
			delete(s.memSlots, slot)
		}
	}
	return diag.Diag{}
}

// LoadBlockMem 是 `LOAD[MEM=n DNO=k]`：从内存槽读一块（与文件存档同路径解码）。
func (s *SaveState) LoadBlockMem(slot, dno uint32) (LoadedBlock, diag.Diag) {
	s.loadCalls++
	raw, ok := s.memSlots[slot]
	if !ok {
		return LoadedBlock{}, diag.WithDetail(diag.Recoverable(saveCodeMissing, diag.BoundaryDomain),
			"LOAD[MEM=%d] 内存槽不存在(先 SAVE[MEM=%d])", slot, slot)
	}
	origin := fmt.Sprintf("mem[%d]", slot)
	return decodeBlockAt(raw, origin, fmt.Sprintf("LOAD[MEM=%d", slot), dno)
}

// LoadImageMem 是 `LOAD[MEM=n DNO=k ID=图层]`：从内存槽读图像块。
func (s *SaveState) LoadImageMem(slot, dno uint32) (CapturedImage, diag.Diag) {
	s.loadCalls++
	raw, ok := s.memSlots[slot]
	if !ok {
		return CapturedImage{}, diag.WithDetail(diag.Recoverable(saveCodeMissing, diag.BoundaryDomain),
			"LOAD[MEM=%d] 内存槽不存在(先 SAVE[MEM=%d])", slot, slot)
	}
	origin := fmt.Sprintf("mem[%d]", slot)
	return decodeImageAt(raw, origin, fmt.Sprintf("LOAD[MEM=%d", slot), dno)
}

// pendingPack 返回待写的内存包块体（**不清缓冲**；成功落盘后由
// [SaveState.finishWindow] 统一清，与官方"序列化成功后 FUN_00469ac0(-1)"
// 同口径 —— 写盘失败时包仍在，下一次 SAVE[FILE] 还能带出）。
func (s *SaveState) pendingPack() []byte {
	if !s.memPackPending {
		return nil
	}
	return s.packedMem
}

// finishWindow 清空本写盘窗口的预约/暂存表与包缓冲（官方 FUN_00469ac0(-1)）。
func (s *SaveState) finishWindow() {
	s.reservations = map[uint32]ReservedFact{}
	s.stagedDNOs = map[uint32]bool{}
	s.stagedBlocks = map[uint32]bool{}
	s.memPackPending = false
	s.packedMem = nil
}

// isPlayerSaveName 判定玩家存档文件名（save*.sd），用于内存包消费时机留痕。
func isPlayerSaveName(file string) bool {
	stem := strings.TrimSuffix(file, ".sd")
	return strings.HasPrefix(strings.ToLower(stem), "save")
}

// buildContainer 按预约表构造 YSSD 容器（文件存档与内存槽共用同一序列化）。
//
// 版本选择、布局、图像块布局/var_id 策略都走同一套档案；未取证版本跳过
// 图像块并通过 pending 返回挂号，变量块照常序列化。现代与旧式布局分别
// 组装（旧式记录无偏移表、不压缩）。
func (s *SaveState) buildContainer(
	layout format.YssdLayout,
	version uint32,
	codec format.BlockCodec,
	source string,
	preserved map[uint32][]byte,
	preservedLegacy map[uint32]format.YssdEntry,
	memPack []byte,
	pending *[]diag.Diag,
) ([]byte, diag.Diag) {
	if layout == format.YssdLayoutLegacy {
		return s.buildLegacyContainer(version, source, codec, preserved, preservedLegacy, memPack, pending)
	}
	writer := format.NewYssdWriter(version)
	// 先放旧块，预约块随后覆盖同 DNO（官方更新语义）。
	for dno, body := range preserved {
		writer.SetBlock(dno, body)
	}
	imageLayout := s.EffectiveImageLayout(version)
	btype0 := s.effectiveBtype0VarID(version)
	for _, fact := range s.Reservations() {
		switch fact.Btype {
		case 0:
			if fact.Snap == nil {
				continue
			}
			payload := encodeValuePayload(*fact.Snap)
			varID := fact.VarID
			if btype0 == Btype0Zero {
				varID = 0
			}
			writer.SetBlock(fact.Dno, format.EncodeBlockBodyWith(codec, 0, 1, varID, payload))
		case 2:
			subs := make([]format.YssdSubBlockRaw, 0, len(fact.Subs))
			for _, sub := range fact.Subs {
				subs = append(subs, format.YssdSubBlockRaw{
					VarID: sub.Var.ID, Raw: encodeValuePayload(sub.Snap),
				})
			}
			writer.SetBlock(fact.Dno, format.EncodeMultiBodyWith(codec, subs))
		case 1:
			if fact.Image == nil {
				continue
			}
			if imageLayout == nil {
				*pending = append(*pending, diag.WithDetail(
					diag.Recoverable(saveCodeContainer, diag.BoundaryDomain),
					"%s DNO=%d: 容器版本 %#x 的图像块描述符布局未取证,跳过该缩略图块(变量块照常写盘)",
					source, fact.Dno, version))
				continue
			}
			img := *fact.Image
			if uint64(img.Width)*uint64(img.Height)*4 != uint64(len(img.RGBA)) ||
				img.Width == 0 || img.Height == 0 {
				*pending = append(*pending, diag.WithDetail(
					diag.Recoverable(saveCodeContainer, diag.BoundaryDomain),
					"%s DNO=%d: 图像块形状非法: %dx%d 需要 %d 字节,实有 %d",
					source, fact.Dno, img.Width, img.Height, img.Width*img.Height*4, len(img.RGBA)))
				continue
			}
			raw := imageBlockEncode(int(img.Width), int(img.Height), img.RGBA, *imageLayout)
			// strict 是"严格维数标志"，现代官方产物恒 1（含图像块；见参考
			// `YssdEntry.strict` 注释与 `build_container` 的 `(1,1,0,&raw)`）。
			var body []byte
			if imageLayout.IsV555() {
				// v555 缩略图块固定 zlib level 9，与容器变量块层独立。
				body = format.EncodeBlockBodyZlib9(1, 1, 0, raw)
			} else {
				body = format.EncodeBlockBodyWith(codec, 1, 1, 0, raw)
			}
			writer.SetBlock(fact.Dno, body)
		case SaveBlockTypeScriptPos:
			block := SaveBlock{Dno: fact.Dno, BType: SaveBlockTypeScriptPos,
				ScriptPos: fact.ScriptPos, ScriptPosWire: fact.Wire}
			body, skipped, bd := blockBodyFor(block, version, codec)
			if skipped {
				if bd.Code != "" {
					*pending = append(*pending, bd)
				}
				continue
			}
			writer.SetBlock(fact.Dno, body)
		default:
			return nil, diag.WithDetail(diag.Recoverable(diag.CodeInternal, diag.BoundaryDomain),
				"未知预约块类型 %d", fact.Btype)
		}
	}
	if memPack != nil {
		writer.SetBlock(format.MemPackDNO, memPack)
	}
	return writer.Build(), diag.Diag{}
}

// buildLegacyContainer 是旧式记录容器（0.263 布局）的写盘路径。
//
// 保留块原样重放；预约的变量块写成 `id + 0/0/0 + YssdValue`（官方三份系统
// 存档的 btype/strict/var 全为 0）。图像块按容器版本档案的旧代布局写出
// （载荷不压缩）；多变量块布局未取证，跳过并挂号；内存包旧式容器不支持。
func (s *SaveState) buildLegacyContainer(
	version uint32,
	source string,
	_ format.BlockCodec,
	modern map[uint32][]byte,
	preservedLegacy map[uint32]format.YssdEntry,
	memPack []byte,
	pending *[]diag.Diag,
) ([]byte, diag.Diag) {
	writer := format.NewYssdLegacyWriter(version)
	for dno, entry := range preservedLegacy {
		raw, d := entry.Decompress(source)
		if d.Code != "" {
			*pending = append(*pending, d)
			continue
		}
		writer.SetBlock(dno, entry.Btype, entry.Strict, entry.VarID, raw)
	}
	if len(modern) > 0 {
		*pending = append(*pending, diag.WithDetail(
			diag.New(saveCodeContainer, diag.SeverityVerbose, diag.BoundaryDomain),
			"%s: 旧文件是现代块表而本次按旧式记录写,跳过 %d 块", source, len(modern)))
	}
	imageLayout := s.EffectiveImageLayout(version)
	for _, fact := range s.Reservations() {
		switch fact.Btype {
		case 0:
			if fact.Snap == nil {
				continue
			}
			writer.SetBlock(fact.Dno, 0, 0, 0, encodeValuePayload(*fact.Snap))
		case 1:
			if fact.Image == nil {
				continue
			}
			if imageLayout == nil || !imageLayout.IsLegacy() {
				// 旧式容器只有旧代描述符（A=0x2B0/+0x258）有证据；其它布局的
				// 图像载荷不进旧式记录。
				*pending = append(*pending, diag.WithDetail(
					diag.Recoverable(saveCodeContainer, diag.BoundaryDomain),
					"%s DNO=%d: 旧式容器(0.263)容器版本 %#x 的图像块布局未取证,跳过该缩略图块",
					source, fact.Dno, version))
				continue
			}
			img := *fact.Image
			// 旧式记录载荷不压缩：直接写 `[A][B][描述符][BGRA]`。
			writer.SetBlock(fact.Dno, 1, 0, 0,
				imageBlockEncode(int(img.Width), int(img.Height), img.RGBA, *imageLayout))
		case 2:
			*pending = append(*pending, diag.WithDetail(
				diag.Recoverable(saveCodeContainer, diag.BoundaryDomain),
				"%s DNO=%d: 旧式容器(0.263)的多变量块(btype 2)布局未取证,跳过该块", source, fact.Dno))
		case SaveBlockTypeScriptPos:
			// 任务块在旧式容器里也是 btype0 的 STR 值。
			wire := ScriptPosWireForContainerVersion(version)
			blob, err := reencodeScriptPos(fact.ScriptPos, wire)
			if err != nil {
				*pending = append(*pending, diag.WithDetail(
					diag.Recoverable(saveCodeCorrupt, diag.BoundaryFormat),
					"%s DNO=%d: 任务块 SCRIPTPOS 重编码失败: %v", source, fact.Dno, err))
				continue
			}
			writer.SetBlock(fact.Dno, 0, 0, 0,
				encodeValuePayload(VarSnapshot{Ty: ElemStr, Data: []Value{StrValue(blob)}}))
		default:
			return nil, diag.WithDetail(diag.Recoverable(diag.CodeInternal, diag.BoundaryDomain),
				"未知预约块类型 %d", fact.Btype)
		}
	}
	if memPack != nil {
		*pending = append(*pending, diag.WithDetail(
			diag.New(saveCodeContainer, diag.SeverityVerbose, diag.BoundaryDomain),
			"%s: 旧式容器(0.263)无 SAVE[MEM=99999] 内存包,忽略该块", source))
	}
	return writer.Build(), diag.Diag{}
}

// effectiveBtype0VarID 是本次写盘 btype 0 的 var_id 策略。
//
// 优先盘上学到的；否则按容器版本档案（0.479 写 0，0.495 系写实际 id）。
// 未取证版本保守写实际 id（不丢信息，官方 LOAD 仍忽略）。
func (s *SaveState) effectiveBtype0VarID(version uint32) Btype0VarID {
	if s.hasLearnedBtype0 {
		return s.learnedBtype0
	}
	if p := ProfileFor(version); p != nil {
		return p.Btype0
	}
	return Btype0Actual
}

// preservedBlockBody 把旧容器里的一块还原成写盘用的**块体**（12 字节块头 +
// 压缩载荷，或旧式记录的原字节布局）。
//
// 为什么保持原字节而不是重新编码：旧块的目标是"原样写回"（官方 SAVE[FILE]
// 对未预约块不做任何变换）；重新压缩会让字节不再与源档同形，无助于读档，
// 反而多一次解码/压缩成本。
func preservedBlockBody(entry *format.YssdEntry) []byte {
	body := make([]byte, 0, 12+len(entry.Compressed))
	body = append(body, entry.Btype, entry.Strict)
	body = appendLE16(body, entry.VarID)
	body = appendLE32(body, uint32(len(entry.Compressed)))
	body = appendLE32(body, entry.Ulen)
	return append(body, entry.Compressed...)
}

// SaveEnd 是 `SAVEEND[]` 的**唯一落点**：清预约/暂存/内存包并计一次。
//
// 与参考同构：`op_saveend` 发域事件后调 `host.save_end()`，而
// `SaveHost::apply_event` 对 SAVEEND 是 no-op（`SAVE/LOAD/SAVEEND` 三条都
// 走同步契约）。ApplyEvent 的 SAVEEND 分支保持空转，只有这里计数，避免
// 同一条命令把 `saveend_calls` 记成 2。
func (s *SaveState) SaveEnd() {
	s.saveendCalls++
	s.finishWindow()
}

// clearReservations 只清预约表不计数（辅助入口；SAVEEND 的唯一计数点是
// [SaveState.SaveEnd]，它经 finishWindow 一并清暂存表与内存包）。
func (s *SaveState) clearReservations() {
	s.reservations = map[uint32]ReservedFact{}
}

// LoadBlock 是 `LOAD[FILE DNO=n]`：读一块恢复数据。
//
// 块类型 0 → 单项（Var=nil，写调用方 LET 目标；若载荷是 SCRIPTPOS 串则标记
// 成任务块）；块类型 2 → 逐子块按块内 var_id 恢复（不读 LET/G_*）；块类型 1
// = 图像/配置块，段内语义不在此解释（走 LoadImage）。
func (s *SaveState) LoadBlock(file string, dno uint32) (LoadedBlock, diag.Diag) {
	s.loadCalls++
	path, d := s.ConfinedPath(file)
	if d.Code != "" {
		return LoadedBlock{}, d
	}
	bytes, err := s.fs.get().Read(path)
	if err != nil {
		if isNotExist(err) {
			return LoadedBlock{}, diag.WithDetail(diag.Recoverable(saveCodeMissing, diag.BoundaryDomain),
				"LOAD 目标不存在: %s", file)
		}
		return LoadedBlock{}, diag.WithDetail(diag.Recoverable(saveCodeWrite, diag.BoundaryDomain),
			"LOAD 读取失败: %s: %v", file, err)
	}
	return decodeBlockAt(bytes, file, "LOAD[FILE="+file, dno)
}

// decodeBlockAt 是容器 → 块（文件与内存来源共用）。
func decodeBlockAt(bytes []byte, origin, source string, dno uint32) (LoadedBlock, diag.Diag) {
	save, d := format.ParseYssd(bytes, origin)
	if d.Code != "" {
		return LoadedBlock{}, diag.WithDetail(diag.Recoverable(saveCodeContainer, diag.BoundaryDomain),
			"%s] %s", source, d.Error())
	}
	entry := save.Entry(dno)
	if entry == nil {
		return LoadedBlock{}, diag.WithDetail(diag.Recoverable(saveCodeMissing, diag.BoundaryDomain),
			"%s] DNO=%d 不在容器(共 %d 块)", source, dno, len(save.Entries))
	}
	switch entry.Btype {
	case 0:
		raw, d := entry.Decompress(origin)
		if d.Code != "" {
			return LoadedBlock{}, d
		}
		snap, _, vd := decodeValuePayload(raw)
		if vd.Code != "" {
			return LoadedBlock{}, diag.WithDetail(diag.Recoverable(saveCodeContainer, diag.BoundaryDomain),
				"%s", vd.Error())
		}
		loaded := LoadedBlock{BType: SaveBlockTypeVar, Dno: dno, Vars: []LoadedVar{{
			Dno: dno, VarID: entry.VarID, Snapshot: snap, Found: true,
		}}}
		// 官方任务块没有独立 btype：STR 标量 + SCRIPTPOS 魔数。**不改块类型**
		// （游戏自己的 LOAD 会把它当字符串恢复，LET 目标才收得下）；只额外
		// 解析出执行位挂在块上，供任务恢复路径按需消费。
		if CouldBeScriptPosValue(snap) {
			if sp, wire, err := DecodeScriptPos(snap.Data[0].Str, ScriptPosWireForContainerVersion(save.Version)); err == nil {
				loaded.ScriptPos, loaded.Wire = sp, wire
			}
		}
		return loaded, diag.Diag{}
	case 2:
		// 块类型 2 的外层是**裸多子块流**（不整体压缩）：`entry.Compressed`
		// 本身就是外层原始字节（写盘时 encode_multi_body 自己组装块体，没再
		// 套一层压缩）。把它当压缩流解会失败，子块各自才压缩。
		subs, d := format.ParseMultiPayload(entry.Compressed, origin, dno)
		if d.Code != "" {
			return LoadedBlock{}, diag.WithDetail(diag.Recoverable(saveCodeContainer, diag.BoundaryDomain),
				"%s", d.Error())
		}
		vars := make([]LoadedVar, 0, len(subs))
		for i := range subs {
			sraw, d := subs[i].Decompress(origin, dno)
			if d.Code != "" {
				return LoadedBlock{}, d
			}
			snap, _, vd := decodeValuePayload(sraw)
			if vd.Code != "" {
				return LoadedBlock{}, diag.WithDetail(diag.Recoverable(saveCodeContainer, diag.BoundaryDomain),
					"%s", vd.Error())
			}
			ref := VarRef{Space: spaceForElem(snap.Ty), ID: subs[i].VarID}
			vars = append(vars, LoadedVar{
				Var: &ref, Snapshot: snap, Dno: dno, VarID: subs[i].VarID, Found: true,
			})
		}
		return LoadedBlock{BType: 2, Dno: dno, Vars: vars}, diag.Diag{}
	case 1:
		return LoadedBlock{}, diag.WithDetail(diag.Unimplemented(saveCodeUnimpl, diag.BoundaryDomain),
			"%s DNO=%d] 图像/配置块(btype 1)不在这里解释(用 LoadImage)", source, dno)
	default:
		return LoadedBlock{}, diag.WithDetail(diag.Recoverable(saveCodeContainer, diag.BoundaryDomain),
			"%s DNO=%d] 未知块类型 %d", source, dno, entry.Btype)
	}
}

// LoadImage 是 `LOAD[FILE DNO=n ID=图层]`：读回图像块（btype 1）。
//
// 读取端同时接受 0.495 与 0.479 的描述符布局（以 A 段长度做版本指纹 +
// `w*h*4 == B` 自证）。
func (s *SaveState) LoadImage(file string, dno uint32) (CapturedImage, diag.Diag) {
	s.loadCalls++
	path, d := s.ConfinedPath(file)
	if d.Code != "" {
		return CapturedImage{}, d
	}
	bytes, err := s.fs.get().Read(path)
	if err != nil {
		if isNotExist(err) {
			return CapturedImage{}, diag.WithDetail(diag.Recoverable(saveCodeMissing, diag.BoundaryDomain),
				"LOAD 目标不存在: %s", file)
		}
		return CapturedImage{}, diag.WithDetail(diag.Recoverable(saveCodeWrite, diag.BoundaryDomain),
			"LOAD 读取失败: %s: %v", file, err)
	}
	return decodeImageAt(bytes, file, "LOAD[FILE="+file, dno)
}

// decodeImageAt 是容器 → 图像块（文件与内存来源共用）。
func decodeImageAt(bytes []byte, origin, source string, dno uint32) (CapturedImage, diag.Diag) {
	save, d := format.ParseYssd(bytes, origin)
	if d.Code != "" {
		return CapturedImage{}, diag.WithDetail(diag.Recoverable(saveCodeContainer, diag.BoundaryDomain),
			"%s] %s", source, d.Error())
	}
	entry := save.Entry(dno)
	if entry == nil {
		return CapturedImage{}, diag.WithDetail(diag.Recoverable(saveCodeMissing, diag.BoundaryDomain),
			"%s] DNO=%d 不在容器", source, dno)
	}
	if entry.Btype != 1 {
		return CapturedImage{}, diag.WithDetail(diag.Recoverable(saveCodeContainer, diag.BoundaryDomain),
			"%s DNO=%d] 不是图像块(btype=%d)", source, dno, entry.Btype)
	}
	raw, d := entry.Decompress(origin)
	if d.Code != "" {
		return CapturedImage{}, d
	}
	img, detail := DecodeImageBlockDetail(raw)
	if detail != "" {
		return CapturedImage{}, diag.WithDetail(diag.Recoverable(saveCodeContainer, diag.BoundaryDomain),
			"%s DNO=%d] 图像块解析失败: %s", source, dno, detail)
	}
	return img, diag.Diag{}
}

// ConfinedPath 把路径名解析成安全绝对路径：越出 save 根/含 `..` 一律拒绝
// （安全拒绝，不猜）。
//
// **接受 save 根内的绝对路径**：脚本用 `$es.SAVEPATH = $_SAVE_PATH`（宿主
// 注入的 save 目录绝对路径）拼文件名，`FILEACT[CREATE=1 FOLDER=$es.SAVEPATH]`
// 与删除/复制都直接传这个绝对前缀。旧实现见绝对路径即拒，把合法调用误判成
// 越界。真正的安全边界仍是「不得越出 save 根」。
func (s *SaveState) ConfinedPath(name string) (string, diag.Diag) {
	if name == "" {
		return "", diag.WithDetail(diag.Recoverable(saveCodeArg, diag.BoundaryDomain), "路径名为空")
	}
	text := strings.ReplaceAll(s.pathCodec.Decode([]byte(name)), `\`, "/")
	if strings.ContainsRune(text, 0) || strings.HasPrefix(text, "//") || hasParentComponent(text) {
		return "", diag.WithDetail(diag.Recoverable(saveCodePath, diag.BoundaryDomain), "路径不在 save 根内: %s", text)
	}
	for strings.Contains(text, "//") {
		text = strings.ReplaceAll(text, "//", "/")
	}
	text = strings.TrimRight(text, "/")
	var path string
	switch {
	case filepath.IsAbs(filepath.FromSlash(text)):
		if rel, ok := s.relativeNameFromScriptPath(text); ok {
			path = filepath.Join(s.root, filepath.FromSlash(rel))
		} else {
			path = filepath.FromSlash(text)
		}
	default:
		// Older scripts spell slot paths relative to the game directory,
		// even when the host routes their saves to a distinct directory.
		text = strings.TrimPrefix(text, "./")
		if first, rest, ok := strings.Cut(text, "/"); ok && strings.EqualFold(first, "save") {
			text = rest
		}
		if text == "" || strings.HasPrefix(text, "/") || strings.Contains(text, ":") {
			return "", diag.WithDetail(diag.Recoverable(saveCodePath, diag.BoundaryDomain), "路径不在 save 根内: %s", text)
		}
		path = filepath.Join(s.root, filepath.FromSlash(text))
	}
	if !underRoot(s.root, path) {
		return "", diag.WithDetail(diag.Recoverable(saveCodePath, diag.BoundaryDomain), "绝对路径不在 save 根内: %s", text)
	}
	fs := s.fs.get()
	root, rootOK := fs.Canonicalize(s.root)
	if rootOK {
		// A new file has no canonical path yet. Check the closest existing
		// ancestor too, so an alias to another directory cannot redirect it.
		for probe := path; ; probe = filepath.Dir(probe) {
			if resolved, ok := fs.Canonicalize(probe); ok {
				if !underRoot(root, resolved) {
					return "", diag.WithDetail(diag.Recoverable(saveCodePath, diag.BoundaryDomain), "目标解析后越出 save 根: %s", text)
				}
				if probe == path {
					return resolved, diag.Diag{}
				}
				break
			}
			if probe == s.root || probe == filepath.Dir(probe) {
				break
			}
		}
	}
	return path, diag.Diag{}
}

// IsMemPackDNO 报告 DNO 是否可能承载 `SAVE[MEM=99999]` 的 500 槽内存包。
//
// **不是保留号**（DIV-RT-078）：带 MEM 的构建里普通 `SAVE[DNO=1024]` 与
// 其它 DNO 同路；只有 `MEM=99999` 的包写在同一块号。是否按包解释由命令表
// 的 MEM 能力门控决定，不能只看 DNO。
func IsMemPackDNO(dno uint32) bool { return dno == format.MemPackDNO }

// ReservedDNO 是旧名，**语义已勘误**：DNO=1024 不是保留号，仍可普通预约。
// 保留符号只为既有调用点；返回 true 仅表示"该 DNO 可能承载内存包"。
//
// 历史注释（DIV-RT-056 的旧"嵌套容器"定性）已被 DIV-RT-075 更正：1024 是
// `SAVE[MEM=99999]` 的 500 槽固定表，不是内层 YSSD。普通预约由
// [SaveState.Reserve] 一族的统一校验放行（重复检查由 MEM 表能力决定）。
func ReservedDNO(dno uint32) bool { return dno == format.MemPackDNO }

// ContainerVersionOf 是已存在存档的容器版本：只读文件头 8 字节
// （`YSSD` + u32 版本）；非 YSSD / 太短 ⇒ ok=false。
func ContainerVersionOf(head []byte) (uint32, bool) {
	if len(head) < 8 || string(head[:4]) != format.YssdMagic {
		return 0, false
	}
	return format.U32At(head, 4), true
}

// ---------------------------------------------------- FILEACT

// applyFileact 是 `FILEACT`（手册 file/fileact.html）。
//
// 已实现 COPY / DELETE（FILE 文件 或 FOLDER 空文件夹）；EXEC 拒绝；图层导出
// （ID/BMP/PNG/JPG）仍未实现（需 gfx 提供图层像素导出面）。
func (s *SaveState) applyFileact(frame uint64, args []saveArg) {
	var file, file2, folder string
	haveFile, haveFile2, haveFolder := false, false, false
	var copy, del, execFlag, layerExport, create bool
	for _, a := range args {
		flag := func(v Value) bool {
			n, ok := v.AsInt()
			return ok && n != 0
		}
		switch a.Name {
		case "FILE":
			if a.Value.Kind == ValueStr {
				file, haveFile = string(a.Value.Str), true
			}
		case "FILE2":
			if a.Value.Kind == ValueStr {
				file2, haveFile2 = string(a.Value.Str), true
			}
		case "FOLDER":
			if a.Value.Kind == ValueStr {
				folder, haveFolder = string(a.Value.Str), true
			}
		case "COPY":
			copy = flag(a.Value)
		case "DELETE":
			del = flag(a.Value)
		case "EXEC":
			execFlag = flag(a.Value)
		case "ID", "BMP", "PNG", "JPG":
			layerExport = layerExport || flag(a.Value)
		case "CREATE":
			create = create || flag(a.Value)
		case "PARAM", "SET":
		default:
		}
	}
	if layerExport {
		s.pushDiag(atCommand(diag.WithDetail(diag.Unimplemented(saveCodeUnimpl, diag.BoundaryDomain),
			"FILEACT 图层导出(ID/BMP/PNG/JPG)未实现(需 gfx 图层像素导出面)"), frame, "FILEACT"))
	}
	if execFlag {
		s.pushDiag(atCommand(diag.WithDetail(diag.Unimplemented(saveCodeUnimpl, diag.BoundaryDomain),
			"FILEACT[EXEC] 拒绝:宿主不执行外部程序(无引擎语义取证 + 安全策略)"), frame, "FILEACT"))
	}
	if create && haveFolder {
		// 手册 file/fileact.html：CREATE=1 FOLDER=... 建目录（含父级）。
		// 这是存档脚本第一次运行时的正常路径（es_First.yst 建 save/ 目录）。
		s.fileactCreateDir(frame, folder, haveFolder)
	}
	if copy {
		s.fileactCopy(frame, file, haveFile, file2, haveFile2)
	}
	if del {
		if haveFolder && !haveFile {
			s.fileactDeleteDir(frame, folder, haveFolder)
		} else {
			s.fileactDeleteFile(frame, file, haveFile)
		}
	}
}

// fileactCreateDir 是 `FILEACT[CREATE=1 FOLDER=...]`：建目录（含父级）。
func (s *SaveState) fileactCreateDir(frame uint64, folder string, haveFolder bool) {
	if !haveFolder {
		s.pushDiag(atCommand(diag.WithDetail(diag.Recoverable(saveCodeArg, diag.BoundaryDomain),
			"FILEACT[CREATE] 缺 FOLDER"), frame, "FILEACT"))
		return
	}
	if !s.writable {
		s.pushDiag(atCommand(diag.WithDetail(diag.Recoverable(saveCodeWrite, diag.BoundaryDomain),
			"FILEACT[CREATE %s] 拒绝:当前 save 根为只读观察模式", folder), frame, "FILEACT"))
		return
	}
	path, d := s.ConfinedPath(folder)
	if d.Code != "" {
		s.pushDiag(atCommand(d, frame, "FILEACT"))
		return
	}
	if err := s.fs.get().MkdirAll(path); err != nil {
		s.pushDiag(atCommand(diag.WithDetail(diag.Recoverable(saveCodeWrite, diag.BoundaryDomain),
			"FILEACT[CREATE] 建目录失败: %s: %v", folder, err), frame, "FILEACT"))
		return
	}
	s.pushDiag(atCommand(
		diag.WithDetail(diag.New(saveCodeWrite, diag.SeverityInfo, diag.BoundaryDomain),
			"FILEACT[CREATE] 已建目录 %s", folder),
		frame, "FILEACT"))
}

func (s *SaveState) fileactCopy(frame uint64, from string, haveFrom bool, to string, haveTo bool) {
	if !haveFrom || !haveTo {
		s.pushDiag(atCommand(diag.WithDetail(diag.Recoverable(saveCodeArg, diag.BoundaryDomain),
			"FILEACT[COPY] 需要 FILE 与 FILE2"), frame, "FILEACT"))
		return
	}
	if !s.writable {
		s.pushDiag(atCommand(diag.WithDetail(diag.Recoverable(saveCodeWrite, diag.BoundaryDomain),
			"FILEACT[COPY %s -> %s] 拒绝:当前 save 根为只读观察模式", from, to), frame, "FILEACT"))
		return
	}
	src, d := s.ConfinedPath(from)
	if d.Code != "" {
		s.pushDiag(atCommand(d, frame, "FILEACT"))
		return
	}
	dst, d := s.ConfinedPath(to)
	if d.Code != "" {
		s.pushDiag(atCommand(d, frame, "FILEACT"))
		return
	}
	n, err := s.fs.get().Copy(src, dst)
	if err != nil {
		if isNotExist(err) {
			s.pushDiag(atCommand(diag.WithDetail(diag.Recoverable(saveCodeMissing, diag.BoundaryDomain),
				"FILEACT[COPY] 源不存在: %s", from), frame, "FILEACT"))
			return
		}
		s.pushDiag(atCommand(diag.WithDetail(diag.Recoverable(saveCodeWrite, diag.BoundaryDomain),
			"FILEACT[COPY] 失败: %s -> %s: %v", from, to, err), frame, "FILEACT"))
		return
	}
	s.RefreshSlots()
	s.pushDiag(atCommand(
		diag.WithDetail(diag.New(saveCodeWrite, diag.SeverityInfo, diag.BoundaryDomain),
			"FILEACT[COPY] %s -> %s(%dB)", from, to, n),
		frame, "FILEACT"))
}

func (s *SaveState) fileactDeleteFile(frame uint64, file string, haveFile bool) {
	if !haveFile {
		s.pushDiag(atCommand(diag.WithDetail(diag.Recoverable(saveCodeArg, diag.BoundaryDomain),
			"FILEACT[DELETE] 缺 FILE"), frame, "FILEACT"))
		return
	}
	if !s.writable {
		s.pushDiag(atCommand(diag.WithDetail(diag.Recoverable(saveCodeWrite, diag.BoundaryDomain),
			"FILEACT[DELETE %s] 拒绝:当前 save 根为只读观察模式", file), frame, "FILEACT"))
		return
	}
	path, d := s.ConfinedPath(file)
	if d.Code != "" {
		s.pushDiag(atCommand(d, frame, "FILEACT"))
		return
	}
	if err := s.fs.get().RemoveFile(path); err != nil {
		if isNotExist(err) {
			// 幂等删除：后置条件「该文件不存在」已成立。存档脚本常在**每次
			// 保存前**无条件删旧槽，首次保存时目标本就不存在，属正常路径。
			s.pushDiag(atCommand(
				diag.WithDetail(diag.New(saveCodeMissing, diag.SeverityVerbose, diag.BoundaryDomain),
					"FILEACT[DELETE] 目标本就不存在(幂等): %s", file),
				frame, "FILEACT"))
			return
		}
		s.pushDiag(atCommand(diag.WithDetail(diag.Recoverable(saveCodeWrite, diag.BoundaryDomain),
			"FILEACT[DELETE] 失败: %s: %v", file, err), frame, "FILEACT"))
		return
	}
	s.RefreshSlots()
	s.pushDiag(atCommand(
		diag.WithDetail(diag.New(saveCodeWrite, diag.SeverityInfo, diag.BoundaryDomain),
			"FILEACT[DELETE] 已删 %s", file),
		frame, "FILEACT"))
}

func (s *SaveState) fileactDeleteDir(frame uint64, folder string, haveFolder bool) {
	if !haveFolder {
		s.pushDiag(atCommand(diag.WithDetail(diag.Recoverable(saveCodeArg, diag.BoundaryDomain),
			"FILEACT[DELETE] 缺 FOLDER"), frame, "FILEACT"))
		return
	}
	if !s.writable {
		s.pushDiag(atCommand(diag.WithDetail(diag.Recoverable(saveCodeWrite, diag.BoundaryDomain),
			"FILEACT[DELETE FOLDER %s] 拒绝:当前 save 根为只读观察模式", folder), frame, "FILEACT"))
		return
	}
	path, d := s.ConfinedPath(folder)
	if d.Code != "" {
		s.pushDiag(atCommand(d, frame, "FILEACT"))
		return
	}
	// 手册：只删**空**文件夹；非空由底层原生失败，不递归。
	if err := s.fs.get().RemoveDir(path); err != nil {
		if isNotExist(err) {
			s.pushDiag(atCommand(diag.WithDetail(diag.Recoverable(saveCodeMissing, diag.BoundaryDomain),
				"FILEACT[DELETE] 文件夹不存在: %s", folder), frame, "FILEACT"))
			return
		}
		s.pushDiag(atCommand(diag.WithDetail(diag.Recoverable(saveCodeWrite, diag.BoundaryDomain),
			"FILEACT[DELETE] 文件夹失败(仅空文件夹): %s: %v", folder, err), frame, "FILEACT"))
		return
	}
	s.pushDiag(atCommand(
		diag.WithDetail(diag.New(saveCodeWrite, diag.SeverityInfo, diag.BoundaryDomain),
			"FILEACT[DELETE] 已删空文件夹 %s", folder),
		frame, "FILEACT"))
}

// isNotExist 报告 err 是否为"不存在"（幂等删除与缺档判定的依据）。
func isNotExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }
