// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import (
	"encoding/binary"
	"math"
	"strconv"
	"strings"
)

// 网格变形辅助（mesh patch 的 domain/combine/interpolate 与 meshSyncChild）。
//
// 参考 vendor/eluna_rs/src/emote.rs：
//   EmoteMeshPatch / MeshSyncChildState / MeshChainEntry
//   parse_bezier_patch / parse_content_mesh_patch / parse_mesh_domain_icon
//   patch_with_domain / EmoteMeshPatch::combined_with / ::interpolate
//   mesh_sync_warp_point / apply_mesh_sync_child_state
//   advance_native_mesh_combine_chain / apply_mesh_chain_specialized_pass
//   (native MMotionPlayer::StepFrameMeshChain, sub_10353CF0)
//   evaluate_mesh_combinator_split / evaluate_one_combinator /
//   decode_raw_mesh_list（下文 meshCombinator 一节）
//
// 这些是 Siglus 专用差异：YU-RIS 的 NewPlayer 不解析 meshCombine/meshSyncChild
// mask 与 meshCombinator，行为保持不变。

// identityPatch 生成 (col/3,row/3) 的 4x4 恒等 Bezier 控制点。
func identityPatch(nx, ny int) *bezierPatch {
	p := &bezierPatch{nx: nx, ny: ny}
	for row := 0; row < 4; row++ {
		for col := 0; col < 4; col++ {
			p.xy[row*4+col] = [2]float64{float64(col) / 3, float64(row) / 3}
		}
	}
	return p
}

// patchDivision 复刻 parse_mesh_division：整数/二元列表/字典皆可，缺省 4。
func patchDivision(division any) (int, int) {
	if n := tag(division, 0); division != nil && n >= 0 {
		// 整数标量（含 0 表示缺省）。
		if _, isList := division.([]any); !isList {
			if _, isMap := division.(map[string]any); !isMap {
				return clampDivision(n), clampDivision(n)
			}
		}
	}
	if wh := values(division); len(wh) >= 2 {
		return clampDivision(tag(wh[0], 4)), clampDivision(tag(wh[1], 4))
	}
	if m := object(division); m != nil {
		x := firstNumber(m, 4, "x", "width", "divisionX")
		y := firstNumber(m, x, "y", "height", "divisionY")
		return clampDivision(int(x)), clampDivision(int(y))
	}
	return 4, 4
}

func clampDivision(n int) int {
	if n < 1 {
		return 1
	}
	if n > 256 {
		return 256
	}
	return n
}

// parseBezierPatch 复刻 parse_bezier_patch：list>=32 时逐点读取，缺省回落到
// 恒等控制点；过短/缺失返回 nil（无网格变形）。
func parseBezierPatch(bp any, division any) *bezierPatch {
	raw := values(bp)
	if len(raw) < 32 {
		return nil
	}
	nx, ny := patchDivision(division)
	p := identityPatch(nx, ny)
	for i := 0; i < 16; i++ {
		p.xy[i][0] = number(raw[i*2], float64(i%4)/3)
		p.xy[i][1] = number(raw[i*2+1], float64(i/4)/3)
	}
	return p
}

// parseContentMeshPatch 复刻 parse_content_mesh_patch：优先 content.mesh.bp，
// 其次 content.mbp。
func parseContentMeshPatch(content psbObject, division any) *bezierPatch {
	if mesh := object(content["mesh"]); mesh != nil {
		if p := parseBezierPatch(mesh["bp"], division); p != nil {
			return p
		}
	}
	return parseBezierPatch(content["mbp"], division)
}

// parseMeshDomainIcon 解析 "width:height:origin_x:origin_y" ->
// [-origin_x,-origin_y,width,height]，与参考 parse_mesh_domain_icon 一致。
func parseMeshDomainIcon(icon string) *[4]float64 {
	parts := strings.Split(icon, ":")
	if len(parts) != 4 {
		return nil
	}
	var v [4]float64
	for i, part := range parts {
		f, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil
		}
		v[i] = f
	}
	if v[0] <= 0 || v[1] <= 0 {
		return nil
	}
	out := [4]float64{-v[2], -v[3], v[0], v[1]}
	return &out
}

// patchWithDomain 仅在 patch 尚无 domain 时填入。
func patchWithDomain(p *bezierPatch, domain *[4]float64) *bezierPatch {
	if p != nil && p.domain == nil {
		p.domain = domain
	}
	return p
}

// combinedWith 复刻 EmoteMeshPatch::combined_with：逐点叠加相对恒等网格的位移，
// 取两者细分上限；domain 优先取 base（self）。
func (m *bezierPatch) combinedWith(next *bezierPatch) *bezierPatch {
	if m == nil {
		return next
	}
	if next == nil {
		return m
	}
	nx, ny := max(m.nx, next.nx), max(m.ny, next.ny)
	identity := identityPatch(nx, ny)
	out := *next
	out.nx, out.ny = nx, ny
	for i := range out.xy {
		out.xy[i][0] += m.xy[i][0] - identity.xy[i][0]
		out.xy[i][1] += m.xy[i][1] - identity.xy[i][1]
	}
	domain := m.domain
	if domain == nil {
		domain = next.domain
	}
	out.domain = domain
	return &out
}

// interpolatePatch 复刻 EmoteMeshPatch::interpolate：控制点与 domain 同步插值。
func interpolatePatch(a, b *bezierPatch, t float64) *bezierPatch {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	t = bounded(t, 0, 1)
	nx, ny := max(a.nx, b.nx), max(a.ny, b.ny)
	out := identityPatch(nx, ny)
	for i := range out.xy {
		out.xy[i][0] = lerp(a.xy[i][0], b.xy[i][0], t)
		out.xy[i][1] = lerp(a.xy[i][1], b.xy[i][1], t)
	}
	switch {
	case a.domain != nil && b.domain != nil:
		d := [4]float64{}
		for i := range d {
			d[i] = lerp(a.domain[i], b.domain[i], t)
		}
		out.domain = &d
	case a.domain != nil:
		d := *a.domain
		out.domain = &d
	case b.domain != nil:
		d := *b.domain
		out.domain = &d
	}
	return out
}

// --- meshCombinator / RawMesh（Siglus 专用，YU-RIS 不解析）---
//
// 复刻 vendor/eluna_rs/src/emote.rs 的 evaluate_mesh_combinator_split /
// evaluate_one_combinator / decode_raw_mesh_list / mesh_patch_from_values 与
// runtime.rs 的 collect_mesh_combinator_variables。分路规则：首条目在层
// parameterize 的 id/key/name 与其 variable.key 匹配（或层无 parameterize、
// 或 parameterize id 为字面值 "param"）时作 self patch（绝对网格进本层绘制），
// 其余条目作 child patch（相对 identity 的 delta，仅经 meshSyncChild&8 的
// 子层继承通道下传）；首条目作 self 求值失败时留在列表里按 child 重试。
// rawMeshList 是资源索引项（eluna as_u32：Int/Resource/ExtraResource 皆取
// 数值索引查普通资源表），资源字节按 f64 优先、f32 次之解成 meshCount*32 个数。

type meshCombinatorEntry struct {
	key          string // variable.key（求值查变量用）
	hasKey       bool
	varName      string // collect 用的变量名（id|key|name|label 首个非空）
	varDefault   float64
	begin, end   float64
	meshCount    int
	neutralIndex int64
	meshes       [][32]float64 // 解析期从 RawMesh 资源解出的原始值（未加 delta、未套 neutral）
	valid        bool
}

// combinatorInt64 复刻 eluna as_i64：Int 直取、Float/Double 截断，其余无值。
func combinatorInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return int64(n), true
	}
	return 0, false
}

// combinatorNumber 复刻 eluna as_f32：Int/Float/Double（NaN 保留，后续 pos 判定处理）。
func combinatorNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case int64:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

// combinatorResourceIndex 复刻 eluna as_u32 对 rawMeshList 的取值：普通整数、
// ResourceRef、ExtraResourceRef（后者按 eluna 原样把数值索引查普通资源表）。
func combinatorResourceIndex(v any) (uint32, bool) {
	switch n := v.(type) {
	case int64:
		if n >= 0 && n <= int64(^uint32(0)) {
			return uint32(n), true
		}
	case ResourceRef:
		return uint32(n), true
	case ExtraResourceRef:
		return uint32(n), true
	}
	return 0, false
}

func clampDiv64(n int64) int {
	if n < 1 {
		return 1
	}
	if n > 256 {
		return 256
	}
	return int(n)
}

// parseMeshDivisionValue 复刻 eluna parse_mesh_division（标量/列表/字典），
// 与 Go 既有 patchDivision 的缺省 4 不同：不可解析返回 ok=false 由调用方继承。
func parseMeshDivisionValue(v any) (int, int, bool) {
	if n, ok := combinatorInt64(v); ok {
		d := clampDiv64(n)
		return d, d, true
	}
	if list := values(v); len(list) >= 2 {
		x, ok := combinatorInt64(list[0])
		if !ok {
			x = 1
		}
		y, ok := combinatorInt64(list[1])
		if !ok {
			y = x
		}
		return clampDiv64(x), clampDiv64(y), true
	}
	if m := object(v); m != nil {
		for _, k := range []string{"x", "width", "divisionX"} {
			if x, ok := combinatorInt64(m[k]); ok {
				y := x
				for _, yk := range []string{"y", "height", "divisionY"} {
					if yv, yok := combinatorInt64(m[yk]); yok {
						y = yv
						break
					}
				}
				return clampDiv64(x), clampDiv64(y), true
			}
		}
	}
	return 0, 0, false
}

// layerMeshDomain 复刻 eluna layer_mesh_domain：frameList 首个可解析 icon 的域。
func layerMeshDomain(data psbObject) *[4]float64 {
	for _, frame := range values(data["frameList"]) {
		content := object(object(frame)["content"])
		if d := parseMeshDomainIcon(text(content["icon"])); d != nil {
			return d
		}
	}
	return nil
}

// decodeRawMeshList 复刻 decode_raw_mesh_list 的数值解码（不含 delta）：
// 长度够 meshCount*32*8 按 f64 LE（经 f32 舍入与 eluna 一致），
// 否则够 *4 按 f32 LE，再否则失败。
func decodeRawMeshList(raw []byte, meshCount int64) ([][32]float64, bool) {
	if meshCount < 1 || meshCount > int64(len(raw))/128 {
		return nil, false
	}
	total := int(meshCount) * 32
	values := make([]float64, total)
	if len(raw) >= total*8 {
		for i := 0; i < total; i++ {
			bits := binary.LittleEndian.Uint64(raw[i*8 : i*8+8])
			values[i] = float64(float32(math.Float64frombits(bits)))
		}
	} else {
		for i := 0; i < total; i++ {
			bits := binary.LittleEndian.Uint32(raw[i*4 : i*4+4])
			values[i] = float64(math.Float32frombits(bits))
		}
	}
	out := make([][32]float64, int(meshCount))
	for i := range out {
		copy(out[i][:], values[i*32:(i+1)*32])
	}
	return out, true
}

func combinatorVarDefault(def psbObject) float64 {
	for _, k := range []string{"default", "defaultValue", "initial", "curValue", "value"} {
		if n, ok := combinatorNumber(def[k]); ok && !math.IsNaN(n) && !math.IsInf(n, 0) {
			return n
		}
	}
	return 0
}

func combinatorVarName(def psbObject) string {
	for _, k := range []string{"id", "key", "name", "label"} {
		if s, ok := def[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// parseMeshCombinators 解析一层 meshCombinator.combinatorList（Siglus 解析期
// 调用）。条目位置（含不可求值条目）原样保留：分路逻辑依赖首条目位置与失败
// 重试语义。返回条目与坏条目数（缺 variable/key/meshCount、rawMeshList 非
// 索引项/越界、RawMesh 字节不足）。
func parseMeshCombinators(data psbObject, resources [][]byte) ([]meshCombinatorEntry, int) {
	mc := object(data["meshCombinator"])
	if mc == nil {
		return nil, 0
	}
	list := values(mc["combinatorList"])
	if len(list) == 0 {
		return nil, 0
	}
	out := make([]meshCombinatorEntry, 0, len(list))
	bad := 0
	for _, rawComb := range list {
		e := meshCombinatorEntry{neutralIndex: -1, end: 1}
		c := object(rawComb)
		var variable psbObject
		if c != nil {
			variable = object(c["variable"])
		}
		if variable != nil {
			e.key = text(variable["key"])
			if _, isStr := variable["key"].(string); isStr {
				e.hasKey = true
			}
			e.varName = combinatorVarName(variable)
			e.varDefault = combinatorVarDefault(variable)
			if n, ok := combinatorNumber(variable["rangeBegin"]); ok {
				e.begin = n
			}
			if n, ok := combinatorNumber(variable["rangeEnd"]); ok {
				e.end = n
			}
			if n, ok := combinatorInt64(c["neutralIndex"]); ok {
				e.neutralIndex = n
			}
		}
		meshCountRaw, hasCount := combinatorInt64(variable["meshCount"])
		resIdx, hasRes := combinatorResourceIndex(c["rawMeshList"])
		switch {
		case c == nil || variable == nil || !e.hasKey || !hasCount || !hasRes:
			bad++
		case uint64(resIdx) >= uint64(len(resources)):
			bad++
		default:
			count := meshCountRaw
			if count < 1 {
				count = 1
			}
			meshes, ok := decodeRawMeshList(resources[resIdx], count)
			if !ok {
				bad++
			} else {
				e.meshCount = int(count)
				e.meshes = meshes
				e.valid = true
			}
		}
		out = append(out, e)
	}
	return out, bad
}

// meshPatchFromRawValues 复刻 mesh_patch_from_values：neutral 取恒等网格，
// 否则绝对控制点；isDelta 时先逐点相对恒等网格加位移（child 条目）。
func meshPatchFromRawValues(vals [32]float64, neutral, isDelta bool, divX, divY int) *bezierPatch {
	p := identityPatch(divX, divY)
	if neutral {
		return p
	}
	for i := 0; i < 16; i++ {
		x, y := vals[i*2], vals[i*2+1]
		if isDelta {
			x += float64(i%4) / 3
			y += float64(i/4) / 3
		}
		p.xy[i] = [2]float64{x, y}
	}
	return p
}

// evaluateOneMeshCombinator 复刻 evaluate_one_combinator：按变量在 meshCount
// 个 RawMesh 间插值，变量缺失时范围含 0 取 0、否则取范围中点。
func (e *meshCombinatorEntry) evaluateOneMeshCombinator(variables map[string]float64, divX, divY int, isDelta bool) *bezierPatch {
	if e == nil || !e.valid || len(e.meshes) == 0 {
		return nil
	}
	divX, divY = max(1, divX), max(1, divY)
	value, ok := variables[e.key]
	if !ok {
		if e.begin <= 0 && e.end >= 0 {
			value = 0
		} else {
			value = (e.begin + e.end) * 0.5
		}
	}
	pos := 0.0
	if e.meshCount > 1 && !math.IsNaN(e.begin) && !math.IsInf(e.begin, 0) &&
		!math.IsNaN(e.end) && !math.IsInf(e.end, 0) && math.Abs(e.end-e.begin) > 1.1920929e-07 {
		pos = bounded((value-e.begin)/(e.end-e.begin), 0, 1) * float64(e.meshCount-1)
	}
	if math.IsNaN(pos) {
		pos = 0 // NaN 变量为不支持输入，不向光栅传播 NaN 网格
	}
	i0 := int(math.Floor(pos))
	i1 := int(math.Ceil(pos))
	if i0 < 0 {
		i0 = 0
	}
	if i0 >= len(e.meshes) {
		i0 = len(e.meshes) - 1
	}
	p0 := meshPatchFromRawValues(e.meshes[i0], e.neutralIndex == int64(i0), isDelta, divX, divY)
	v1 := e.meshes[i0]
	if i1 >= 0 && i1 < len(e.meshes) {
		v1 = e.meshes[i1]
	}
	p1 := meshPatchFromRawValues(v1, e.neutralIndex == int64(i1), isDelta, divX, divY)
	return interpolatePatch(p0, p1, pos-float64(i0))
}

// evaluateMeshCombinatorSplit 复刻 evaluate_mesh_combinator_split 的 self/child
// 分路。parent 与 first 的 (Some("param"), _) 特判与 eluna 原样。
func (l *poseLayer) evaluateMeshCombinatorSplit(variables map[string]float64, divX, divY int) (*bezierPatch, *bezierPatch) {
	if len(l.combinators) == 0 {
		return nil, nil
	}
	parentPresent := l.param != nil && l.paramKeyPresent
	parentKey := ""
	if l.param != nil {
		parentKey = l.param.name
	}
	restore := false
	switch {
	case !parentPresent:
		restore = true
	case parentKey == "param":
		restore = true
	case l.combinators[0].hasKey:
		restore = parentKey == l.combinators[0].key
	}
	var selfPatch, childPatch *bezierPatch
	start := 0
	if restore {
		if p := l.combinators[0].evaluateOneMeshCombinator(variables, divX, divY, false); p != nil {
			selfPatch = patchWithDomain(p, l.meshLayerDomain)
			start = 1
		}
	}
	for i := start; i < len(l.combinators); i++ {
		if p := l.combinators[i].evaluateOneMeshCombinator(variables, divX, divY, true); p != nil {
			childPatch = combineMeshPatch(childPatch, patchWithDomain(p, l.meshLayerDomain))
		}
	}
	return selfPatch, childPatch
}

// combineMeshPatch 复刻 combine_patch：base 为 nil 取 patch，否则 base.combinedWith(patch)。
func combineMeshPatch(base, patch *bezierPatch) *bezierPatch {
	if base == nil {
		return patch
	}
	if patch == nil {
		return base
	}
	return base.combinedWith(patch)
}

// siglusLayerMeshResult 是一层 Siglus 网格组合的五路结果（均按 eluna 的
// draw_ctx/local/child_ctx.mesh_patch 顺序合并）。
type siglusLayerMeshResult struct {
	meshA, meshB *bezierPatch // 本层 sprite 的帧网格（已并入继承+self；meshB 供光栅帧间插值）
	localMesh    *bezierPatch // self+帧插值：MeshChain 条目 patch 源（不含 child、不含继承）
	drawMesh     *bezierPatch // 继承+self+帧插值：meshSync 源 patch
	childInherit *bezierPatch // 传给子层的继承网格（祖先链 + 本层 &8 门控的 self/child/帧）
}

// siglusLayerMesh 计算本层网格组合（仅 Siglus 调用；div 为本层已解析的继承细分）。
func (p *Player) siglusLayerMesh(l *poseLayer, parentInherit *bezierPatch, s poseState, f poseSample, divX, divY int) siglusLayerMeshResult {
	selfPatch, childPatch := l.evaluateMeshCombinatorSplit(p.effective, divX, divY)
	frameMesh := s.mesh
	if f.meshNext != nil {
		frameMesh = interpolatePatch(s.mesh, f.meshNext, f.meshT)
	}
	drawBase := combineMeshPatch(parentInherit, selfPatch)
	out := siglusLayerMeshResult{
		meshA:        combineMeshPatch(drawBase, s.mesh),
		localMesh:    combineMeshPatch(selfPatch, frameMesh),
		drawMesh:     combineMeshPatch(drawBase, frameMesh),
		childInherit: parentInherit,
	}
	if f.meshNext != nil {
		out.meshB = combineMeshPatch(drawBase, f.meshNext)
	}
	if l.meshSyncChild&0x8 != 0 {
		out.childInherit = combineMeshPatch(out.childInherit, selfPatch)
		out.childInherit = combineMeshPatch(out.childInherit, childPatch)
		out.childInherit = combineMeshPatch(out.childInherit, frameMesh)
	}
	return out
}

// meshSyncState 是 meshSyncChild 的当前继承状态（来自父层）。
type meshSyncState struct {
	patch      *bezierPatch
	mask       int
	coordinate int
}

// meshSyncWarpPoint 复刻 mesh_sync_warp_point：把子坐标经父网格 patch 映射。
func meshSyncWarpPoint(sync *meshSyncState, point [2]float64) ([2]float64, bool) {
	if sync == nil || sync.patch == nil || sync.patch.domain == nil {
		return [2]float64{}, false
	}
	d := sync.patch.domain
	width, height := d[2], d[3]
	if math.IsNaN(width) || math.IsNaN(height) || math.IsInf(width, 0) || math.IsInf(height, 0) ||
		math.Abs(width) <= physicsEpsilonTicks || math.Abs(height) <= physicsEpsilonTicks {
		return [2]float64{}, false
	}
	u := (point[0] - d[0]) / width
	v := (point[1] - d[1]) / height
	x, y := sync.patch.at(u, v)
	return [2]float64{d[0] + x*width, d[1] + y*height}, true
}

// applyMeshSyncToState 复刻 sub_10335500：用父网格的有限差分 Jacobian  warp
// 子层坐标，并按 inheritMask 叠加旋转/缩放。返回修改后的姿态。
func applyMeshSyncToState(sync *meshSyncState, st poseState, inheritMask int) poseState {
	if sync == nil {
		return st
	}
	useXZ := sync.coordinate != 0
	point := [2]float64{st.x, st.y}
	if useXZ {
		point = [2]float64{st.x, st.z}
	}
	mapped, ok := meshSyncWarpPoint(sync, point)
	if !ok {
		return st
	}
	const eps = 0.0001
	xm, okx1 := meshSyncWarpPoint(sync, [2]float64{point[0] - eps, point[1]})
	xp, okx2 := meshSyncWarpPoint(sync, [2]float64{point[0] + eps, point[1]})
	ym, oky1 := meshSyncWarpPoint(sync, [2]float64{point[0], point[1] - eps})
	yp, oky2 := meshSyncWarpPoint(sync, [2]float64{point[0], point[1] + eps})

	if sync.mask&0x2 != 0 && inheritMask&0x10 != 0 && okx1 && okx2 && oky1 && oky2 {
		dx := [2]float64{xp[0] - xm[0], xp[1] - xm[1]}
		dy := [2]float64{yp[0] - ym[0], yp[1] - ym[1]}
		if !hasNaN(dx) && !hasNaN(dy) {
			ax := math.Atan2(dx[1], dx[0])
			ay := math.Atan2(-dy[0], dy[1])
			st.linear.angle += (ax + ay) * 0.5 * 180 / math.Pi
		}
	}
	if sync.mask&0x4 != 0 && inheritMask&0x60 != 0 && okx1 && okx2 && oky1 && oky2 {
		area := triArea(xm, xp, ym) + triArea(xm, xp, yp)
		scale := math.Sqrt(2*area) / (2 * eps)
		if !math.IsNaN(scale) && !math.IsInf(scale, 0) {
			if inheritMask&0x20 != 0 {
				st.linear.sx *= scale
			}
			if inheritMask&0x40 != 0 {
				st.linear.sy *= scale
			}
		}
	}
	if sync.mask&0x1 != 0 {
		st.x = mapped[0]
		if useXZ {
			st.z = mapped[1]
		} else {
			st.y = mapped[1]
		}
	}
	return st
}

func triArea(a, b, c [2]float64) float64 {
	return math.Abs((b[0]-a[0])*(c[1]-a[1])-(b[1]-a[1])*(c[0]-a[0])) * 0.5
}

func hasNaN(v [2]float64) bool { return math.IsNaN(v[0]) || math.IsNaN(v[1]) }

// --- MeshChain 与 meshCombine 折叠（StepFrameMeshChain, sub_10353CF0）---
//
// 明确定义（与 eluna advance_native_mesh_combine_chain 逐行等价）：
//
//   - 活动节点：meshTransform==1 且 meshSyncChildMask&8!=0（shape-sync 位）。
//     活动且本帧 patch 非 nil、domain 非 nil 时，在 childCtx.meshChain 尾部
//     追加一条 MeshChainEntry{patch, transform}；transform 为该层 StepFrame
//     后的累积变换（Go 为 canvas 空间 ctx.matrix，本层未做 MeshChain warp，
//     与原生 pass 在全部 travel 之后运行一致）。活动但无可用 patch 时不追加。
//   - meshCombine 折叠：仅当当前节点活动且 meshCombine==true 时，从
//     candidateStart 起向根折叠可折叠后缀——transform 与 domain 都与当前
//     条目相同的祖先连续段（自链尾向前取连续同构段，遇到首个不同构祖先即
//     停止，该祖先不折叠），逐条 patch = patch.combinedWith(ancestor.patch)
//     （恒等位移逐点相加，非 Bezier 函数复合），被折叠祖先同时从链中删除。
//   - childCandidateStart（传给子层的折叠后缀起点）：
//       meshCombine=true ：已追加→len(chain)-1（本节点即完整可折叠段）；
//                          未追加（不活动但 combine=true 对原生父链透明）
//                          →保持 start。
//       meshCombine=false：已追加→len(chain)-1（本节点是 inclusive 停止
//                          节点，是最后一个可被后代折叠的祖先）；
//                          未追加→len(chain)（硬屏障：后代不得越过本层
//                          折叠更老的活动网格）。
//   - 消费：apply_mesh_chain_specialized_pass 只重建 layerType 1(Shape)/
//     5(Camera) 的 position（原生 sub_10347C90：(1<<type)&0x22!=0），从链尾
//     （最近祖先）向根逐条 warp_world_point；不可 warp 时保持原坐标；z 不 warp。
//     其它层（含 kind0 sprite、kind10 Feedback）不消费 MeshChain，原生 pass
//     也不回写 sprite world_transform——Go 侧等价地只 warp 锚点采样
//     （collectLayerAnchor）记录的 Shape/Camera 世界位置，不改 ctx、不影响
//     子层继承（见 pose.go/raster.go 遍历注记）。

// meshChainEntry 复刻 MeshChainEntry：patch 及其 owner 的累积变换。
type meshChainEntry struct {
	patch     *bezierPatch
	transform affine
}

// warpWorldPoint 复刻 MeshChainEntry::warp_world_point：世界点经 owner 变换
// 逆映射到 owner 局部域、域内 warp、再正映射回世界。transform 不可逆或
// patch 无 domain 时返回 false。
func (e meshChainEntry) warpWorldPoint(point [2]float64) ([2]float64, bool) {
	inv, ok := e.transform.inverse()
	if !ok || e.patch == nil {
		return [2]float64{}, false
	}
	lx, ly := inv.point(point[0], point[1])
	warped, ok := meshSyncWarpPoint(&meshSyncState{patch: e.patch, mask: 1}, [2]float64{lx, ly})
	if !ok {
		return [2]float64{}, false
	}
	x, y := e.transform.point(warped[0], warped[1])
	return [2]float64{x, y}, true
}

// nativeMeshChainPositionConsumer 复刻 sub_10347C90：仅 Shape(1)/Camera(5)。
func nativeMeshChainPositionConsumer(layerType int) bool {
	return layerType == 1 || layerType == 5
}

// applyMeshChainToPoint 复刻 apply_mesh_chain_specialized_pass 的逐条 warp：
// 自链尾（最近祖先）向根，失败条目跳过，z 不在此处理（调用方保留）。
func applyMeshChainToPoint(chain []meshChainEntry, point [2]float64) [2]float64 {
	xy := point
	for i := len(chain) - 1; i >= 0; i-- {
		if mapped, ok := chain[i].warpWorldPoint(xy); ok {
			xy = mapped
		}
	}
	return xy
}

func entryDomain(e meshChainEntry) *[4]float64 {
	if e.patch == nil {
		return nil
	}
	return e.patch.domain
}

func meshDomainEqual(a, b *[4]float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// advanceNativeMeshCombineChain 复刻 advance_native_mesh_combine_chain。
// chain 为祖先链（root→leaf），candidateStart 为本层继承的折叠后缀起点；
// current 非 nil 表示本层是活动节点且有可用 patch。返回新链（已克隆，
// 不修改入参底层数组，保证兄弟子树互不干扰，对应原生的 Arc make_mut）
// 与传给子层的 candidateStart。
func advanceNativeMeshCombineChain(chain []meshChainEntry, candidateStart int, current *meshChainEntry, currentActive, currentCombine bool) ([]meshChainEntry, int) {
	out := append([]meshChainEntry(nil), chain...)
	start := min(max(candidateStart, 0), len(out))
	appended := false
	if currentActive && current != nil {
		patch := *current
		if currentCombine {
			combineStart := start
			for i := len(out) - 1; i >= start; i-- {
				if out[i].transform != patch.transform || !meshDomainEqual(entryDomain(out[i]), entryDomain(patch)) {
					combineStart = i + 1
					break
				}
			}
			for _, ancestor := range out[combineStart:] {
				patch.patch = patch.patch.combinedWith(ancestor.patch)
			}
			out = out[:combineStart]
		}
		out = append(out, patch)
		appended = true
	}
	var childStart int
	switch {
	case currentCombine && appended:
		childStart = len(out) - 1
	case currentCombine:
		childStart = start
	case appended:
		childStart = len(out) - 1
	default:
		childStart = len(out)
	}
	return out, childStart
}
