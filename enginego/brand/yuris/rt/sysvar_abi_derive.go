package rt

// 商业构建的系统变量 ABI 结构对齐派生（参考 yu-rt/src/sysvar_abi.rs 的
// `project_prefix` / `align_sysvars` / `SysVarTable::derive_from` /
// `name_path_insertions` / `version_distance` / `select_for` 第 2 级）。
//
// # 为什么需要
//
// 官方只归档大版本 SDK，商业构建常在**同一系列内**插入/删除少量系统变量
// （实测 0.263 删掉 32+32 个按钮数组、0.290 在 `_PROJECT_PATH` 与
// `_SYSTEM_VERSION` 之间插一个 STR）。此时任何一张官方表都不再逐项全等，
// 但工程 ysv 的 `(type,dims)` 前缀与某张官方表结构仍然成立。派生表 = 以
// 工程 ysv 前缀为准的 shapes + 就近官方族的**槽位名字**，新增槽位用
// `_SYSVAR_<id>` 占位，不猜语义。
//
// # 保守边界（相对参考的附加约束）
//
//   - 前缀/对齐规模有硬上界（maxDerivePrefix / maxAlignCells），超限直接
//     拒绝派生，不做无界 DP；
//   - 同槽改型（同 type 改 dims/跨 type）超过 alignMaxSubs 个即拒绝；
//   - 匹配槽位不足前缀一半即拒绝（防止把极小/错位前缀对齐到错误族）；
//   - 派生结果必须再用工程 ysv 自校验一遍，不通过即拒绝；
//   - 多个候选在（版本距离, 代价, 位移代价）上同分 ⇒ 明确拒绝，不猜。
//
// 这些约束只收紧、不放宽：参考测试里 0.263/0.290 两类变体与单槽改型都满足，
// 而靠"少量巧合匹配"拼出来的表会被拒绝。

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

const (
	// maxDerivePrefix 是参与对齐的工程系统变量前缀长度上界。已知官方族
	// 最大 548 项；留出余量后仍超过该值的"前缀"不是系统变量区，拒绝派生。
	maxDerivePrefix = 1024
	// maxAlignCells 是 DP 单元数上界（防止二次方内存/时间被异常 ysv 放大）。
	maxAlignCells = 1 << 20

	// 对齐代价（参考 align_sysvars）：精确 0、同 type 改 dims 1、插入/删除 2、
	// 跨 type 同槽 5（让"插入 + 后移"优于"跨 type 改型"）。
	alignGapCost   = 2
	alignSubCost   = 1
	alignCrossType = 5
	alignMaxSubs   = 4
	alignInfCost   = ^uint32(0) / 4
	alignInfShift  = ^uint64(0) / 4
)

// sysVarShape 是工程 ysv 前缀里一个槽的形态（`(type,dims)`）。
type sysVarShape struct {
	ty   byte
	dims []uint32
}

// alignStats 是结构对齐统计（进派生说明，便于审计）。
type alignStats struct {
	matches       int
	substitutions int
	insertions    int
	deletions     int
	cost          uint32
	shift         uint64
}

func (s alignStats) summary() string {
	return fmt.Sprintf("matches=%d subs=%d inserts=%d deletes=%d cost=%d shift=%d",
		s.matches, s.substitutions, s.insertions, s.deletions, s.cost, s.shift)
}

// projectPrefix 是工程 `ysv` 的系统变量前缀：从 id 0 起连续存在且
// `ty != 0` 的 kind=1 记录（同一 id 多条镜像时取第一条，参考 or_insert）。
// 第一个 `ty == 0`（只声明无初值）是用户全局变量区起点，不参与 ABI 对齐。
//
// 参考 sysvar_abi.rs:171-196。
func projectPrefix(vars *VarImage) []sysVarShape {
	if vars == nil || len(vars.Records) == 0 {
		return nil
	}
	first := make(map[uint16]sysVarShape, len(vars.Records))
	for i := range vars.Records {
		rec := &vars.Records[i]
		if rec.Kind != 1 {
			continue
		}
		if _, ok := first[rec.VarID]; ok {
			continue
		}
		first[rec.VarID] = sysVarShape{ty: rec.ValueType, dims: append([]uint32(nil), rec.Dims...)}
	}
	out := make([]sysVarShape, 0, len(first))
	for id := uint32(0); id <= 0xFFFF; id++ {
		shape, ok := first[uint16(id)]
		if !ok || shape.ty == 0 {
			break
		}
		out = append(out, shape)
	}
	return out
}

// sysVarPrefixFingerprint 是工程前缀的规范化字节串（类型 + 维数个数 + 各维
// 小端 u32），用于派生表来源身份。参考 sysvar_abi.rs:517-524。
func sysVarPrefixFingerprint(seq []sysVarShape) []byte {
	buf := make([]byte, 0, len(seq)*8)
	for _, s := range seq {
		buf = append(buf, s.ty, byte(len(s.dims)))
		for _, d := range s.dims {
			buf = append(buf, byte(d), byte(d>>8), byte(d>>16), byte(d>>24))
		}
	}
	return buf
}

// alignCell 是 DP 单元：(代价, 总位移) 字典序比较。
type alignCell struct {
	cost  uint32
	shift uint64
}

func alignCellLess(a, b alignCell) bool {
	if a.cost != b.cost {
		return a.cost < b.cost
	}
	return a.shift < b.shift
}

func addCost(a, b uint32) uint32 {
	if b > alignInfCost-a {
		return alignInfCost
	}
	return a + b
}

func addShift(a, b uint64) uint64 {
	if b > alignInfShift-a {
		return alignInfShift
	}
	return a + b
}

func absDiff(a, b int) uint64 {
	if a > b {
		return uint64(a - b)
	}
	return uint64(b - a)
}

// alignSysVars 用 Needleman-Wunsch 对齐工程 `(type,dims)` 前缀与官方表。
//
// 返回工程每个槽映射到的官方槽下标（-1 = 新增槽），以及对齐统计。
// 基线**开头**不允许被跳过（`dp[0][j] = INF`）：系统变量从 id 0 开始，
// 允许跳过基线开头会把整段前缀平移到错误的同型槽位。工程侧开头多一个
// 新槽仍可由插入路径表达。同代价时优先总位移最小（逐格先 diag、后插入、
// 最后删除），从而把 0.263 这种"删除 32 个按钮数组但保留方向槽"的块变化
// 对齐到方向槽，而不是块尾的按钮槽。
//
// 参考 sysvar_abi.rs:198-268。
func alignSysVars(seq []sysVarShape, base []SysVarDecl) ([]int, alignStats, bool) {
	n, m := len(seq), len(base)
	if n == 0 || m == 0 {
		return nil, alignStats{}, false
	}
	width := m + 1
	if cells := (n + 1) * width; cells > maxAlignCells {
		return nil, alignStats{}, false
	}
	dp := make([]alignCell, (n+1)*width)
	bt := make([]byte, (n+1)*width)
	for i := range dp {
		dp[i] = alignCell{cost: alignInfCost, shift: alignInfShift}
	}
	dp[0] = alignCell{}
	for i := 1; i <= n; i++ {
		dp[i*width] = alignCell{cost: uint32(i) * alignGapCost}
		bt[i*width] = 1 // 工程侧插入
	}
	// 基线开头禁止跳过（见函数注释）。
	for j := 1; j <= m; j++ {
		dp[j] = alignCell{cost: alignInfCost, shift: alignInfShift}
		bt[j] = 2
	}
	for i := 1; i <= n; i++ {
		shape := &seq[i-1]
		for j := 1; j <= m; j++ {
			decl := &base[j-1]
			var change uint32
			switch {
			case shape.ty == decl.ValueType && sameDims(shape.dims, decl.Dims):
				change = 0
			case shape.ty == decl.ValueType:
				change = alignSubCost
			default:
				change = alignCrossType
			}
			prev := dp[(i-1)*width+(j-1)]
			best := alignCell{
				cost:  addCost(prev.cost, change),
				shift: addShift(prev.shift, absDiff(i, j)),
			}
			op := byte(0)
			up := dp[(i-1)*width+j]
			cand := alignCell{cost: addCost(up.cost, alignGapCost), shift: up.shift}
			if alignCellLess(cand, best) {
				best, op = cand, 1 // 跳过工程槽（插入）
			}
			left := dp[i*width+(j-1)]
			cand = alignCell{cost: addCost(left.cost, alignGapCost), shift: left.shift}
			if alignCellLess(cand, best) {
				best, op = cand, 2 // 跳过官方槽（删除）
			}
			dp[i*width+j] = best
			bt[i*width+j] = op
		}
	}
	mapping := make([]int, n)
	for i := range mapping {
		mapping[i] = -1
	}
	stats := alignStats{cost: dp[n*width+m].cost, shift: dp[n*width+m].shift}
	i, j := n, m
	for i > 0 || j > 0 {
		switch bt[i*width+j] {
		case 0:
			shape := &seq[i-1]
			decl := &base[j-1]
			mapping[i-1] = j - 1
			if shape.ty == decl.ValueType && sameDims(shape.dims, decl.Dims) {
				stats.matches++
			} else {
				stats.substitutions++
			}
			i--
			j--
		case 1:
			stats.insertions++
			i--
		default:
			stats.deletions++
			j--
		}
	}
	return mapping, stats, true
}

// namePathInsertions 给"`_PROJECT_PATH` 与 `_SYSTEM_VERSION` 之间的插入槽"
// 按官方槽位命名（证据：官方 0.450/0.455/0.460 全系在这两个锚点之间按
// `_SAVE_PATH → _APPDATA_PATH → _PERSONAL_PATH` 排列；0.290 商业构建在这
// 两个锚点之间插入 1 个 STR）。
//
// 按**锚点 + 类型 + 数量**继承名字，不看版本号；形状不符（中间还有已映射
// 槽、非 STR、超过 3 个）就不命名，保留占位符。参考 sysvar_abi.rs:436-482。
func namePathInsertions(decls []SysVarDecl) {
	project := -1
	for i := range decls {
		if decls[i].Name == "_PROJECT_PATH" {
			project = i
			break
		}
	}
	if project < 0 {
		return
	}
	version := -1
	for i := project + 1; i < len(decls); i++ {
		if decls[i].Name == "_SYSTEM_VERSION" {
			version = i
			break
		}
	}
	if version < 0 || version <= project+1 {
		return
	}
	inserted := make([]int, 0, 3)
	for i := project + 1; i < version; i++ {
		if strings.HasPrefix(decls[i].Name, "_SYSVAR_") {
			inserted = append(inserted, i)
		}
	}
	// 中间必须全部是占位插入槽；有任何继承名说明不是连续插入块。
	if len(inserted) != version-project-1 || len(inserted) > 3 {
		return
	}
	for _, i := range inserted {
		if decls[i].ValueType != 3 {
			return
		}
	}
	names := [3]string{"_SAVE_PATH", "_APPDATA_PATH", "_PERSONAL_PATH"}
	for k, i := range inserted {
		decls[i].Name = names[k]
	}
}

// deriveSysVarTable 把工程 ysv 前缀与一张官方族做结构对齐并派生该构建的表。
//
// 返回 (派生表, 统计, 拒绝原因, 是否成功)。拒绝原因是稳定短语，进逐族失配
// 列表（便于诊断"为什么这家族没被采用"）。
//
// 参考 sysvar_abi.rs:484-541。
func deriveSysVarTable(base *SysVarTable, vars *VarImage) (SysVarTable, alignStats, string, bool) {
	seq := projectPrefix(vars)
	if len(seq) == 0 {
		return SysVarTable{}, alignStats{}, "工程 ysv 无系统变量前缀", false
	}
	// 有界：不把异常长度前缀喂进二次方 DP。
	if len(seq) > maxDerivePrefix {
		return SysVarTable{}, alignStats{}, fmt.Sprintf("前缀 %d 项超出上限 %d", len(seq), maxDerivePrefix), false
	}
	limit := min(len(seq)+64, base.Len())
	if limit <= 0 {
		return SysVarTable{}, alignStats{}, "基线表为空", false
	}
	mapping, stats, ok := alignSysVars(seq, base.Decls[:limit])
	if !ok {
		return SysVarTable{}, alignStats{}, "对齐规模超出上限", false
	}
	// 同槽改型只允许极少数（如 `_DROPFILE` 维数变化）；超过 4 个说明对齐
	// 到了错误的族。插入/删除是块级差异（32 个按钮数组、尾部未声明），
	// 不按比例拒绝。
	if stats.substitutions > alignMaxSubs {
		return SysVarTable{}, alignStats{}, fmt.Sprintf("同槽改型 %d 个超出上限 %d", stats.substitutions, alignMaxSubs), false
	}
	// 保守附加约束：对齐必须真有锚点（匹配槽位不少于前缀一半），避免靠
	// 少量巧合把前缀拼成一张表。参考没有这条，此处只收紧；已核对的
	// 0.263/0.290/单槽改型三类真实形态匹配率都远高于 1/2。
	if stats.matches*2 < len(seq) {
		return SysVarTable{}, alignStats{}, fmt.Sprintf("匹配槽位 %d/%d 不足一半", stats.matches, len(seq)), false
	}
	decls := make([]SysVarDecl, 0, len(seq))
	for id, shape := range seq {
		name := fmt.Sprintf("_SYSVAR_%04d", id)
		if j := mapping[id]; j >= 0 {
			name = base.Decls[j].Name
		}
		decls = append(decls, SysVarDecl{
			Name:      name,
			ValueType: shape.ty,
			Dims:      append([]uint32(nil), shape.dims...),
		})
	}
	// 新增插入槽按官方锚点命名（仅形状完全符合时）。
	namePathInsertions(decls)
	table := SysVarTable{
		Decls: decls,
		Source: SysVarSource{
			Kind:           base.Source.Kind,
			Name:           base.Source.Name,
			SHA:            base.Source.SHA,
			Cover:          fmt.Sprintf("%04d", vars.Version),
			YSVFingerprint: sha256Hex(sysVarPrefixFingerprint(seq)),
			Derivation:     fmt.Sprintf("structurally aligned to %s (%s)",
				base.SourceName(), stats.summary()),
		},
	}
	// 派生表必须自洽：用它自己的 ysv 前缀再验一次。
	if d := table.verifyAgainstYSVR(vars); d.Code != "" {
		return SysVarTable{}, alignStats{}, "派生表自校验失败: " + d.Detail, false
	}
	return table, stats, "", true
}

// versionDistance 是工程版本到本表覆盖区间的距离（0 = 区间内；区间外取
// 最近端点距离；未标注/不可解析 = 大值，排在最后）。
// 参考 sysvar_abi.rs:560-579。
func (t *SysVarTable) versionDistance(version uint32) uint32 {
	cover := strings.TrimSpace(t.Source.Cover)
	if cover == "" {
		return alignInfCost
	}
	if lo, hi, ok := strings.Cut(cover, "-"); ok {
		l, err1 := parseU32(lo)
		h, err2 := parseU32(hi)
		if err1 != nil || err2 != nil {
			return alignInfCost
		}
		if version >= l && version <= h {
			return 0
		}
		below := uint32(0)
		if l > version {
			below = l - version
		}
		above := uint32(0)
		if version > h {
			above = version - h
		}
		if below > above {
			return below
		}
		return above
	}
	v, err := parseU32(cover)
	if err != nil {
		return alignInfCost
	}
	if v > version {
		return v - version
	}
	return version - v
}

// parseU32 是十进制的严格解析（前缀须为数字，允许前后空白）。
func parseU32(s string) (uint32, error) {
	var v uint32
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, errors.New("空数字")
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("非数字 %q", s)
		}
		// 越界即拒绝，不静默截断。
		if v > (^uint32(0))/10 {
			return 0, fmt.Errorf("数字越界 %q", s)
		}
		v = v * 10
		d := uint32(c - '0')
		if v > ^uint32(0)-d {
			return 0, fmt.Errorf("数字越界 %q", s)
		}
		v += d
	}
	return v, nil
}

// loadSysVarProfiles 解析全部内嵌 ABI 族，按**新→旧**排序（参考
// `known_profiles` 的顺序）。新表在前：若某 5xx 构建只在 548 前缀之后
// 追加变量，其指纹会同时通过 0495 族（只看 `var_id < 表长` 的镜像），
// 应当归入 0495。
func loadSysVarProfiles() ([]SysVarTable, error) {
	files, err := sysvarABIFS.ReadDir("data")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(files))
	for _, f := range files {
		n := f.Name()
		if strings.HasPrefix(n, "sysvar-abi-") && strings.HasSuffix(n, ".tsv") {
			names = append(names, n)
		}
	}
	// 文件名 `sysvar-abi-<ver>[-<ver>-]<sha8>.tsv`：字典序倒序恰好等于
	// 参考 known_profiles 的 0495→0255 顺序（区间表名以区间下限排序）。
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	profiles := make([]SysVarTable, 0, len(names))
	for _, name := range names {
		text, err := sysvarABIFS.ReadFile("data/" + name)
		if err != nil {
			continue
		}
		table, perr := parseSysVarTSV(string(text), name)
		if perr != nil {
			continue
		}
		profiles = append(profiles, table)
	}
	if len(profiles) == 0 {
		return nil, errors.New("内嵌 ABI 表为空")
	}
	return profiles, nil
}
