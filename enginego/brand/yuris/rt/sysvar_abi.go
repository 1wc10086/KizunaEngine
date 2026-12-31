package rt

import (
	"crypto/sha256"
	"embed"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"kizuna/enginego/brand/yuris/diag"
)

// 系统变量 ABI 表。
//
// 为什么需要内嵌 ABI 表：商业发行版不带编译器（实测 data.ypf 里
// ycd/yscom 命中数为 0），但 ysv.ybn 只给出 (id, type, dims)，不给名字。
// 编译产物里存的却是 id（例如 `_LC`=48、`_PINT`=53），所以 id↔语义
// 在给定引擎版本内固定，属于**引擎 ABI**，与具体游戏无关。
//
// 装载顺序（与参考实现 yu-rt::sysvar_abi 一致）：
//  1. 工程带 system/YSCom/YSCom.ycd → 用 ycd（开发工程/SDK）；
//  2. 否则用内嵌 ABI 表，按游戏自己 ysv.ybn 的 (id, type, dims) 前缀指纹选表；
//     无全等族时按结构对齐（同槽改型/插入/删除，且有界）派生出该构建的表；
//  3. 指纹与结构对齐都不成立 → 拒绝启动，不猜。
//
// 数据文件直接来自参考工程 crates/yu-rt/data（同一份官方 SDK 转储），
// 因此不需要在每个游戏里重新推导。

//go:embed data/sysvar-abi-*.tsv
var sysvarABIFS embed.FS

// SysVarDecl 是一条系统变量声明（顺序即 id）。
type SysVarDecl struct {
	Name      string
	ValueType byte // 1=INT 2=FLT 3=STR
	Dims      []uint32
}

// SysVarSource 是表的来源（进日志/诊断，便于审计）。
type SysVarSource struct {
	Kind  string // "ycd" / "abi"
	Name  string
	SHA   string
	Cover string
	// YSVFingerprint 是派生表（商业构建按结构对齐回退）的来源指纹：
	// 工程 ysv 系统变量前缀的规范化 SHA-256（官方 ycd 表为空）。
	// 参考 sysvar_abi.rs:96-100 `source_ysv_sha256`。
	YSVFingerprint string
	// Derivation 是派生说明（基线族 + 对齐统计；官方 ycd 表为空）。
	// 参考 sysvar_abi.rs:100-102 `derivation`。
	Derivation string
}

// Describe 是来源的人类可读形式（参考 sysvar_abi.rs:64-73、:625-641）。
func (s SysVarSource) Describe() string {
	if s.Kind == "ycd" {
		if s.SHA != "" {
			return fmt.Sprintf("project YSCom.ycd (%s, sha256 %s)", s.Name, s.SHA)
		}
		return fmt.Sprintf("project YSCom.ycd (%s)", s.Name)
	}
	// 派生表：官方族名 + 工程 ysv 指纹（参考 :629-636）。
	if s.YSVFingerprint != "" {
		return fmt.Sprintf("engine ABI profile %s (derived from project ysv fingerprint %s)", s.Name, s.YSVFingerprint)
	}
	if s.SHA != "" {
		return fmt.Sprintf("engine ABI profile %s (ycd sha256 %s)", s.Name, s.SHA)
	}
	// 覆盖区间由 SysVarTable.Describe 统一追加（避免 "(covers X) covers=X"）。
	return fmt.Sprintf("engine ABI profile %s", s.Name)
}

// SourceName 是诊断用的短来源名（参考 sysvar_abi.rs:304-309）。
func (t *SysVarTable) SourceName() string {
	if t == nil {
		return "system variable table <nil>"
	}
	if t.Source.Kind == "ycd" {
		return "project YSCom.ycd"
	}
	return t.Source.Name
}

// Describe 是表来源 + 覆盖区间 + 校验/派生结果的人类可读形式（参考 :625-641）。
func (t *SysVarTable) Describe() string {
	if t == nil {
		return "system variable table <nil>"
	}
	base := t.Source.Describe()
	if t.Source.Cover != "" {
		base += " covers=" + t.Source.Cover
	}
	if t.Source.Derivation != "" {
		base += " [" + t.Source.Derivation + "]"
	}
	return base
}

// SysVarTable 是系统变量表（下标 = id）。
type SysVarTable struct {
	Decls  []SysVarDecl
	Source SysVarSource
}

// Len 是表长。
func (t *SysVarTable) Len() int { return len(t.Decls) }

// NameOf 返回 id 对应的名字（越界返回空串）。
func (t *SysVarTable) NameOf(id uint16) string {
	if int(id) >= len(t.Decls) {
		return ""
	}
	return t.Decls[id].Name
}

// DeclOf 返回 id 对应的声明。
func (t *SysVarTable) DeclOf(id uint16) (SysVarDecl, bool) {
	if int(id) >= len(t.Decls) {
		return SysVarDecl{}, false
	}
	return t.Decls[id], true
}

// IndexOf 按名字取 id。
func (t *SysVarTable) IndexOf(name string) (uint16, bool) {
	for i := range t.Decls {
		if t.Decls[i].Name == name {
			return uint16(i), true
		}
	}
	return 0, false
}

// BuiltinSysVarABI 返回 0.495 引擎 ABI 表（兼容入口）。
func BuiltinSysVarABI() SysVarTable {
	text, err := sysvarABIFS.ReadFile("data/sysvar-abi-0495-a626e40a.tsv")
	if err != nil {
		return SysVarTable{}
	}
	table, _ := parseSysVarTSV(string(text), "sysvar-abi-0495-a626e40a.tsv")
	return table
}

// LoadSysVarABI 按工程 ysv 的指纹选表（内嵌 ABI 族的入口）。
//
// 选表不看版本号：官方在小版本里也会插入/追加系统变量，插入后所有后续
// id 平移；唯一可靠判据是游戏自带 ysv 的 (id, type, dims) 前缀指纹。
//
// 裁决（参考 sysvar_abi.rs:343-430 `select_for`）：
//  1. 已有 ABI 族前缀逐项全等 → 直接采用（`covers` 命中版本时优先；否则
//     新表优先，可能带尾部追加项）；
//  2. 旧版"极少数缺项"兜底（仅 wrong==0 且唯一最接近）——既有的 Go 规则，
//     先于派生（理由见 `selectSysVarProfile`）；
//  3. 把工程 ysv 的系统变量前缀与每个官方族做**结构对齐**（同槽改型 ≤4、
//     规模有界），按（版本距离, 主代价, 位移代价）取**唯一**最优候选并派生；
//  4. 全不成立 → 拒绝启动并列出逐族原因，不猜。
//
// 工程自带 `system/YSCom/YSCom.ycd` 时**不要**走这里：ycd 是编译器一手
// 来源（`LoadSysVarABIFromYcd`），内嵌表只用于商业发行版（不带编译器）。
func LoadSysVarABI(vars *VarImage) (SysVarTable, diag.Diag) {
	if vars == nil || len(vars.Records) == 0 {
		// 没有 ysv 时退回最新表：调用方（启动）已保证 ysv 存在。
		return BuiltinSysVarABI(), diag.Diag{}
	}
	profiles, err := loadSysVarProfiles()
	if err != nil {
		return SysVarTable{}, diag.WithDetail(diag.Fatal(diag.CodeTableMissing, diag.BoundaryTable),
			"内嵌 ABI 表不可读: %v", err)
	}
	return selectSysVarProfile(profiles, vars)
}

// selectSysVarProfile 是 `LoadSysVarABI` 的裁决核（表已解析，纯函数化便于
// 合成测试直接喂入官方族）。
//
// 裁决顺序：
//  1. 前缀全等（covers 命中版本优先，否则新表优先，可能带尾部追加项）；
//  2. 旧版"极少数缺项"兜底：wrong==0 且 missing<=2 且唯一最接近；
//  3. 结构对齐派生：按（版本距离, 主代价, 位移代价）取**唯一**最优，同分拒绝；
//  4. 失败闭合，逐族列出原因。
//
// 为什么 2 在 3 之前（参考 select_for 是 exact→derive→partial）：
// 第 2 步只在 wrong==0 时命中（即 ysv 覆盖的 id 全部吻合、仅表尾若干 id
// 缺镜像），此时既有 Go 规则返回**整张**官方表；若先走结构派生，会把表
// 截断到 ysv 前缀长度，静默改变 len()（= VM 的 sysCount / 全局槽起点）。
// 这是"保护现有选表规则"的直接要求。三类参考派生形态（0.263 块删除、
// 0.290 插入、单槽改型）实测 wrong 分别为 81/3/1，全部 >0，故不会落入
// 第 2 步——两种顺序对它们等价，因此这里无损保守。
func selectSysVarProfile(profiles []SysVarTable, vars *VarImage) (SysVarTable, diag.Diag) {
	// 1. 前缀全等。
	failures := make([]string, 0, len(profiles))
	var exact []SysVarTable
	for i := range profiles {
		table := &profiles[i]
		if d := table.verifyAgainstYSVR(vars); d.Code != "" {
			failures = append(failures, fmt.Sprintf("%s: %s", table.SourceName(), verifyDetail(table, vars)))
			continue
		}
		if table.coversVersion(vars.Version) {
			return *table, diag.Diag{}
		}
		exact = append(exact, *table)
	}
	if len(exact) > 0 {
		return exact[0], diag.Diag{}
	}

	// 2. 旧版"极少数缺项"兜底（仅 wrong==0 且唯一最接近；官方在表尾追加
	// 变量时常见）。只要有一条类型不符，该表就是错版本，绝不降级采用。
	const maxToleratedMissing = 2
	type partial struct {
		missing int
		table   SysVarTable
	}
	var parts []partial
	for i := range profiles {
		table := &profiles[i]
		wrong, missing := table.diffCounts(vars)
		if wrong == 0 && missing > 0 {
			parts = append(parts, partial{missing: missing, table: *table})
		}
	}
	sort.SliceStable(parts, func(i, j int) bool { return parts[i].missing < parts[j].missing })
	if len(parts) > 0 && parts[0].missing <= maxToleratedMissing {
		if len(parts) == 1 || parts[1].missing > parts[0].missing {
			return parts[0].table, diag.Diag{}
		}
	}

	// 3. 结构对齐派生。评分 = (版本距离, 主代价, 位移代价);同分视为
	// 不唯一，拒绝。
	type derived struct {
		distance uint32
		stats    alignStats
		table    SysVarTable
	}
	prefixLen := len(projectPrefix(vars))
	var cands []derived
	for i := range profiles {
		base := &profiles[i]
		table, stats, reason, ok := deriveSysVarTable(base, vars)
		if !ok {
			if reason == "" {
				reason = "结构对齐不成立"
			}
			failures = append(failures, fmt.Sprintf("%s: 结构对齐不成立（前缀 %d 项: %s）",
				base.SourceName(), prefixLen, reason))
			continue
		}
		cands = append(cands, derived{distance: base.versionDistance(vars.Version), stats: stats, table: table})
	}
	if len(cands) > 0 {
		sort.SliceStable(cands, func(i, j int) bool {
			a, b := cands[i], cands[j]
			if a.distance != b.distance {
				return a.distance < b.distance
			}
			if a.stats.cost != b.stats.cost {
				return a.stats.cost < b.stats.cost
			}
			return a.stats.shift < b.stats.shift
		})
		uniq := true
		for i := 1; i < len(cands); i++ {
			a, b := cands[0], cands[i]
			if a.distance == b.distance && a.stats.cost == b.stats.cost && a.stats.shift == b.stats.shift {
				uniq = false
				break
			}
		}
		if uniq {
			return cands[0].table, diag.Diag{}
		}
		tied := 0
		for i := range cands {
			if cands[i].distance == cands[0].distance && cands[i].stats.cost == cands[0].stats.cost &&
				cands[i].stats.shift == cands[0].stats.shift {
				tied++
			}
		}
		failures = append(failures, fmt.Sprintf("结构对齐有多个同分候选（%d 个），拒绝猜测", tied))
	}

	// 4. 失败闭合。
	detail := "工程 ysv.ybn 的系统变量指纹与所有已知 ABI 族都不符，且结构对齐无可唯一判定的候选；需要该构建的 ABI 表（自带 YSCom.ycd 或从其引擎 exe 提取）"
	if len(failures) > 0 {
		detail += "；逐族失配: " + strings.Join(failures, " | ")
	}
	return SysVarTable{}, diag.AtTable(diag.Fatal(diag.CodeTableVersion, diag.BoundaryTable), "ysv.ybn", detail)
}

// LoadSysVarABIFromYcd 用工程自带 `YSCom.ycd` 构造并**校验**系统变量表。
//
// 参考 `yu-rt/src/tables.rs:821-836` 的装载顺序：ycd 命中时直接用它，
// 但两条独立来源必须交叉一致才放行（0.495 SDK 实测 548 项 ↔ ysv 前 548
// 条 kind=1 逐项吻合；0.494 商业包同样 548/548，DIV-RT-016）。
//
// ycd 缺失（商业发行版常态）不是错误：返回 (nil, 空诊断)，调用方按
// ysv 指纹走内嵌 ABI 族。ycd 存在但与 ysv 前缀不符 ⇒ `table.version` Fatal
// （表选错版本，不猜）。
func LoadSysVarABIFromYcd(ycd *YcdTable, path string, raw []byte, vars *VarImage) (*SysVarTable, diag.Diag) {
	if ycd == nil {
		return nil, diag.Diag{}
	}
	table := ycd.ToSysVarTable(path, sha256Hex(raw))
	if vars != nil && len(vars.Records) > 0 {
		if d := table.verifyAgainstYSVR(vars); d.Code != "" {
			return nil, d
		}
	}
	out := table
	return &out, diag.Diag{}
}

// sha256Hex 是表装载诊断用的内容身份（十六进制小写）。
func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%x", sum)
}

// verifyAgainstYSVR 用工程自己的 `ysv.ybn` 校验本表。
//
// 判据只看 `var_id < 表长` 的 `kind==1` 镜像，并且**逐项相等**。表外
// （`var_id >= 表长`）的 kind=1 记录不参与校验：官方在 0.480 之后多次
// **尾部追加**系统变量，追加不影响已有 id 的语义（参考 sysvar_abi.rs:394-417）。
//
// 与 `diffCounts` 的差别：本函数遇到第一条不符就返回 Fatal（用于放行判据），
// `diffCounts` 只计数（用于选族降级排序）。
func (t *SysVarTable) verifyAgainstYSVR(vars *VarImage) diag.Diag {
	if t == nil || vars == nil {
		return diag.Diag{}
	}
	seen := make([]bool, len(t.Decls))
	for i := range vars.Records {
		rec := &vars.Records[i]
		if rec.Kind != 1 {
			continue
		}
		id := int(rec.VarID)
		if id >= len(t.Decls) {
			continue
		}
		decl := &t.Decls[id]
		if rec.ValueType != decl.ValueType || !sameDims(rec.Dims, decl.Dims) {
			return diag.AtTable(diag.Fatal(diag.CodeTableVersion, diag.BoundaryTable), "ysv.ybn",
				"系统变量 ABI 校验失败: id %d(%s) 不匹配:ABI(type %d, dims %v) vs ysv(type %d, dims %v);说明该工程的引擎 ABI 与本表版本不同(DIV-RT-016)",
				id, decl.Name, decl.ValueType, decl.Dims, rec.ValueType, rec.Dims)
		}
		seen[id] = true
	}
	for id, hit := range seen {
		if !hit {
			return diag.AtTable(diag.Fatal(diag.CodeTableVersion, diag.BoundaryTable), "ysv.ybn",
				"系统变量 ABI 校验失败: id %d(%s) 在 ysv 中无镜像记录(DIV-RT-016)", id, t.Decls[id].Name)
		}
	}
	return diag.Diag{}
}

// verifyDetail 复算一条稳定失配串（供逐族失配列表；不依赖诊断文本）。
func verifyDetail(t *SysVarTable, vars *VarImage) string {
	if t == nil || vars == nil {
		return "无 ysv 镜像"
	}
	seen := make([]bool, len(t.Decls))
	for i := range vars.Records {
		rec := &vars.Records[i]
		if rec.Kind != 1 {
			continue
		}
		id := int(rec.VarID)
		if id >= len(t.Decls) {
			continue
		}
		decl := &t.Decls[id]
		if rec.ValueType != decl.ValueType || !sameDims(rec.Dims, decl.Dims) {
			return fmt.Sprintf("id %d(%s) 不匹配:ABI(type %d, dims %v) vs ysv(type %d, dims %v)",
				id, decl.Name, decl.ValueType, decl.Dims, rec.ValueType, rec.Dims)
		}
		seen[id] = true
	}
	for id, hit := range seen {
		if !hit {
			return fmt.Sprintf("id %d(%s) 在 ysv 中无镜像记录", id, t.Decls[id].Name)
		}
	}
	return "吻合"
}

// MissingIDs 返回本表中在 ysv 里**没有 kind=1 镜像**的 id（诊断/审计用）。
func (t *SysVarTable) MissingIDs(vars *VarImage) []uint32 {
	if t == nil || vars == nil {
		return nil
	}
	present := map[uint32]bool{}
	for i := range vars.Records {
		rec := &vars.Records[i]
		if rec.Kind == 1 {
			present[uint32(rec.VarID)] = true
		}
	}
	var out []uint32
	for i := range t.Decls {
		if !present[uint32(i)] {
			out = append(out, uint32(i))
		}
	}
	return out
}

// AppendedIDs 返回 ysv 里 `var_id >= 表长` 的 kind=1 记录 id（官方表尾追加
// 项；非零表示该构建在已知表之后追加了系统变量，其名字未知 ⇒ 按普通槽位处理）。
func (t *SysVarTable) AppendedIDs(vars *VarImage) []uint32 {
	if t == nil || vars == nil {
		return nil
	}
	seen := map[uint32]bool{}
	var out []uint32
	for i := range vars.Records {
		rec := &vars.Records[i]
		if rec.Kind != 1 || int(rec.VarID) < len(t.Decls) || seen[uint32(rec.VarID)] {
			continue
		}
		seen[uint32(rec.VarID)] = true
		out = append(out, uint32(rec.VarID))
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// parseSysVarTSV 解析内嵌表（头注释 + id/name/type/dims 行）。
func parseSysVarTSV(text, name string) (SysVarTable, error) {
	var table SysVarTable
	table.Source = SysVarSource{Kind: "abi", Name: name}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "# covers\t") {
			table.Source.Cover = strings.TrimSpace(strings.TrimPrefix(line, "# covers\t"))
			continue
		}
		if strings.HasPrefix(line, "# source_ycd_sha256\t") {
			table.Source.SHA = strings.TrimSpace(strings.TrimPrefix(line, "# source_ycd_sha256\t"))
			continue
		}
		// 派生/外部表可带自己的指纹头（参考 from_tsv 同名字段）。
		if strings.HasPrefix(line, "# source_ysv_sha256\t") {
			table.Source.YSVFingerprint = strings.TrimSpace(strings.TrimPrefix(line, "# source_ysv_sha256\t"))
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 3 {
			continue
		}
		ty, err := strconv.Atoi(strings.TrimSpace(parts[2]))
		if err != nil {
			ty = 0
		}
		decl := SysVarDecl{Name: parts[1], ValueType: byte(ty)}
		if len(parts) > 3 && strings.TrimSpace(parts[3]) != "" {
			for _, d := range strings.Split(parts[3], ",") {
				n, err := strconv.Atoi(strings.TrimSpace(d))
				if err == nil && n >= 0 {
					decl.Dims = append(decl.Dims, uint32(n))
				}
			}
		}
		table.Decls = append(table.Decls, decl)
	}
	if len(table.Decls) == 0 {
		return table, fmt.Errorf("ABI 表为空: %s", name)
	}
	return table, nil
}

// coversVersion 判断 # covers 区间是否包含版本（形如 0495 或 0481-0493）。
func (t *SysVarTable) coversVersion(version uint32) bool {
	cover := strings.TrimSpace(t.Source.Cover)
	if cover == "" {
		return false
	}
	if lo, hi, ok := strings.Cut(cover, "-"); ok {
		l, err1 := strconv.Atoi(strings.TrimSpace(lo))
		h, err2 := strconv.Atoi(strings.TrimSpace(hi))
		return err1 == nil && err2 == nil && int(version) >= l && int(version) <= h
	}
	v, err := strconv.Atoi(cover)
	return err == nil && uint32(v) == version
}

// diffCounts 返回（类型/维数不符项数，缺失项数）。
//
// 只看 ysv 里 kind=1 的系统变量镜像（kind=3 是脚本局部变量）。
func (t *SysVarTable) diffCounts(vars *VarImage) (int, int) {
	wrong := 0
	present := make([]bool, len(t.Decls))
	for i := range vars.Records {
		rec := &vars.Records[i]
		if rec.Kind != 1 {
			continue
		}
		id := int(rec.VarID)
		if id >= len(t.Decls) {
			continue
		}
		decl := &t.Decls[id]
		if rec.ValueType != decl.ValueType || !sameDims(rec.Dims, decl.Dims) {
			wrong++
		}
		present[id] = true
	}
	missing := 0
	for _, ok := range present {
		if !ok {
			missing++
		}
	}
	return wrong, missing
}

func sameDims(a, b []uint32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// SysVarCount 是官方 0.495 系统变量数量（548；不是代码里的语义常量，
// 只用于防御性边界检查）。
const SysVarCount = 548
