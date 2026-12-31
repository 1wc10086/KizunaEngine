package rt

import (
	"sort"
	"strconv"
	"strings"

	"kizuna/enginego/brand/yuris/diag"
)

// 变量域：声明、读、写。键 = (space,id)。
//
// # 扁平 slab（热路径去哈希）
//
// read/write 是逐命令热路径：ERIS 场景构建帧实测单帧 52.7 万次 LET。
// 变量 id 由 ysv.ybn 声明，实测分布很窄（ERIS 语料 548..4595）——够直接
// 数组索引。id 是 u16，所以 dense[space][id] 可以覆盖**全部** id：
//
//   - dense[space]：[]*VarSlot，下标 = id，零哈希零探测；
//   - overflow：仅为防御保留（当前 id: u16 ⇒ DENSE_CAP = 65536 恒覆盖）。
//
// 与单一哈希表**语义完全等价**：declare/remove/iter 都覆盖两级。

// VarSlot 是一个已声明变量槽：元素类型 + 各维长度 + 行主序数据。
type VarSlot struct {
	Ty   ElemType
	Dims []int
	Data []Value
}

// NewVarSlot 建槽。引擎写路径：标量值填满整个数组。
func NewVarSlot(ty ElemType, dims []int, init Value) *VarSlot {
	n := ElementCount(dims)
	data := make([]Value, n)
	coerced := CoerceTo(ty, init)
	for i := range data {
		data[i] = coerced.Clone()
	}
	return &VarSlot{Ty: ty, Dims: append([]int(nil), dims...), Data: data}
}

// IsScalar 报告是否标量。
func (s *VarSlot) IsScalar() bool { return len(s.Dims) == 0 }

// Clone 深拷贝值。
func (v Value) Clone() Value {
	out := v
	if v.Str != nil {
		out.Str = append([]byte(nil), v.Str...)
	}
	return out
}

// CoerceTo 按槽位类型转换值（写时转换的口径：读时转换细节未取证）。
func CoerceTo(ty ElemType, v Value) Value {
	switch ty {
	case ElemInt:
		switch v.Kind {
		case ValueInt:
			return v
		case ValueFloat:
			return IntValue(int64(v.Float))
		default:
			t := strings.TrimSpace(string(v.Str))
			n, _ := strconv.ParseInt(t, 10, 64)
			return IntValue(n)
		}
	case ElemFloat:
		switch v.Kind {
		case ValueInt:
			return FloatValue(float64(v.Int))
		case ValueFloat:
			return v
		default:
			t := strings.TrimSpace(string(v.Str))
			f, _ := strconv.ParseFloat(t, 64)
			return FloatValue(f)
		}
	default:
		switch v.Kind {
		case ValueStr:
			return v
		case ValueInt:
			return StrValue([]byte(strconv.FormatInt(v.Int, 10)))
		default:
			return StrValue([]byte(strconv.FormatFloat(v.Float, 'f', 6, 64)))
		}
	}
}

// CoerceToOwned 是 CoerceTo 的所有权版（串槽且值已是 Str 时直接搬字节）。
func CoerceToOwned(ty ElemType, v Value) Value {
	return CoerceTo(ty, v)
}

// ElementCount 是元素总数（维数积；标量 = 1），带防御上限。
func ElementCount(dims []int) int {
	const maxElems = 1 << 26
	if len(dims) == 0 {
		return 1
	}
	n := 1
	for _, d := range dims {
		if d < 0 || n > maxElems {
			return maxElems
		}
		n *= d
	}
	if n > maxElems {
		return maxElems
	}
	return n
}

// LinearOffset 是行主序线性化（最后一维最快）。
func LinearOffset(dims []int, indices []int64) (int, diag.Diag) {
	return LinearOffsetFor(VarRef{}, dims, indices)
}

// LinearOffsetFor 同 LinearOffset，但诊断里带上变量标识。
func LinearOffsetFor(varr VarRef, dims []int, indices []int64) (int, diag.Diag) {
	return variableOffset(varr, dims, indices, false, false)
}

func variableOffset(varr VarRef, dims []int, indices []int64, partial, emptyIndex bool) (int, diag.Diag) {
	if len(indices) > len(dims) || len(indices) != len(dims) && !(partial || emptyIndex && len(indices) == 0) {
		return 0, diag.WithDetail(diag.Fatal(diag.CodeVarShape, diag.BoundaryScript),
			"数组维数不匹配: 目标 %d 维, 给了 %d 个下标", len(dims), len(indices))
	}
	flat := 0
	for k, dim := range dims {
		// A missing suffix indexes the first element of that subarray.
		// The 5xx path does not need to allocate a padded index slice.
		var idx int64
		if k < len(indices) {
			idx = indices[k]
		}
		if idx < 0 {
			return 0, diag.WithDetail(diag.Unimplemented(diag.CodeVarShape, diag.BoundaryScript),
				"%s下标[%d] 为负: %d（负下标语义未取证, 本次访问忽略）", varr.Display(), k, idx)
		}
		if idx >= int64(dim) {
			return 0, diag.WithDetail(diag.Unimplemented(diag.CodeVarShape, diag.BoundaryScript),
				"%s下标[%d]=%d 越界（第 %d 维长度 %d）; 引擎报 0x1a202, 后续行为未取证, 本次访问忽略",
				varr.Display(), k, idx, k, dim)
		}
		if flat > (int(^uint(0)>>1)-int(idx))/dim {
			return 0, diag.WithDetail(diag.Fatal(diag.CodeVarShape, diag.BoundaryScript),
				"%s数组元素位置超出地址范围", varr.Display())
		}
		flat = flat*dim + int(idx)
	}
	return flat, diag.Diag{}
}

// VariableStore 是变量域。
type VariableStore struct {
	// dense[0] = 数值域（At/LegacyNum），dense[1] = 字符串域（Dollar/LegacyStr）。
	dense [2][]*VarSlot
	// overflow 只在 id >= DENSE_CAP 时使用（u16 全域下不可达）。
	overflow map[VarRef]*VarSlot
	// generation 每次可观察状态变化 +1；VARACT[INIT] 快速路径用它判断是否需要重建。
	generation uint64
	// 5xx accepts a prefix of a multi-dimensional index and zero-fills its rest.
	partialIndex bool
}

const denseCap = 65536

func denseIndex(space VarSpace) int {
	if space == SpaceDollar || space == SpaceLegacyStr {
		return 1
	}
	return 0
}

// NewVariableStore 建空变量域。
func NewVariableStore() *VariableStore {
	return &VariableStore{overflow: map[VarRef]*VarSlot{}}
}

func (s *VariableStore) cell(r VarRef) *VarSlot {
	index := int(r.ID)
	if index >= denseCap {
		return s.overflow[r]
	}
	table := s.dense[denseIndex(r.Space)]
	if index >= len(table) {
		return nil
	}
	return table[index]
}

func (s *VariableStore) cellMut(r VarRef) *VarSlot {
	index := int(r.ID)
	if index >= denseCap {
		return s.overflow[r]
	}
	table := s.dense[denseIndex(r.Space)]
	if index >= len(table) {
		return nil
	}
	return table[index]
}

// IsDeclared 报告变量是否已声明。
func (s *VariableStore) IsDeclared(r VarRef) bool { return s.cell(r) != nil }

// ScalarInt 是标量整数快速读取（表达式热路径）。
func (s *VariableStore) ScalarInt(r VarRef) *int64 {
	slot := s.cell(r)
	if slot == nil || !slot.IsScalar() || len(slot.Data) == 0 {
		return nil
	}
	if slot.Data[0].Kind != ValueInt {
		return nil
	}
	v := slot.Data[0].Int
	return &v
}

// Slot 返回槽位（诊断与 VARINFO 用）。
func (s *VariableStore) Slot(r VarRef) *VarSlot { return s.cell(r) }

// Declare 声明变量。
func (s *VariableStore) Declare(r VarRef, ty ElemType, dims []int, init Value) {
	slot := NewVarSlot(ty, dims, init)
	index := int(r.ID)
	if index >= denseCap {
		s.overflow[r] = slot
	} else {
		table := &s.dense[denseIndex(r.Space)]
		for len(*table) <= index {
			*table = append(*table, nil)
		}
		(*table)[index] = slot
	}
	s.bump()
}

// ResetDeclared 声明并**尽量复用已有存储**：类型/维数不变时只重置元素值。
func (s *VariableStore) ResetDeclared(r VarRef, ty ElemType, dims []int, init Value) {
	if slot := s.cellMut(r); slot != nil {
		if slot.Ty == ty && intSliceEqual(slot.Dims, dims) {
			coerced := CoerceTo(ty, init)
			for i := range slot.Data {
				slot.Data[i] = coerced.Clone()
			}
			s.bump()
			return
		}
	}
	s.Declare(r, ty, dims, init)
}

func intSliceEqual(a, b []int) bool {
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

// Generation 是可观察状态代号。
func (s *VariableStore) Generation() uint64 { return s.generation }

func (s *VariableStore) bump() { s.generation++ }

// Resize1D 改变一维数组长度，**保留已有元素**（新增元素取类型零值）。
func (s *VariableStore) Resize1D(r VarRef, newLen int) diag.Diag {
	const maxElems = 1 << 26
	if newLen > maxElems || newLen < 0 {
		return diag.WithDetail(diag.Fatal(diag.CodeVarShape, diag.BoundaryScript),
			"DIMSIZE 新长度 %d 超出防御上限 %d（畸形脚本）", newLen, maxElems)
	}
	slot := s.cellMut(r)
	if slot == nil {
		return diag.WithDetail(diag.Fatal(diag.CodeVarUndeclared, diag.BoundaryScript),
			"DIMSIZE 目标未声明 %s", r.Display())
	}
	if len(slot.Dims) != 1 {
		return diag.WithDetail(diag.Fatal(diag.CodeVarShape, diag.BoundaryScript),
			"DIMSIZE 只支持一维数组, 目标 %d 维", len(slot.Dims))
	}
	if slot.Dims[0] == newLen {
		return diag.Diag{}
	}
	if newLen > len(slot.Data) {
		slot.Data = append(slot.Data, make([]Value, newLen-len(slot.Data))...)
	} else {
		slot.Data = slot.Data[:newLen]
	}
	slot.Dims[0] = newLen
	s.bump()
	return diag.Diag{}
}

// Shift1D 是一维数组的 PUSH/POP（在 pos 处插入/删除一个元素，长度不变）。
func (s *VariableStore) Shift1D(r VarRef, pos int, push bool) diag.Diag {
	slot := s.cellMut(r)
	if slot == nil {
		return diag.WithDetail(diag.Unimplemented(diag.CodeVarUndeclared, diag.BoundaryScript),
			"PUSH/POP 目标未声明 %s", r.Display())
	}
	if len(slot.Dims) != 1 {
		return diag.WithDetail(diag.Fatal(diag.CodeVarShape, diag.BoundaryScript),
			"PUSH/POP 只支持一维数组")
	}
	n := slot.Dims[0]
	if n > 0 {
		p := pos
		if p > n-1 {
			p = n - 1
		}
		zero := slot.Ty.DefaultValue()
		if push {
			// Insert a typed zero and discard the old tail without changing array shape.
			copy(slot.Data[p+1:n], slot.Data[p:n-1])
			slot.Data[p] = zero
		} else {
			copy(slot.Data[p:n-1], slot.Data[p+1:n])
			slot.Data[n-1] = zero
		}
	}
	s.bump()
	return diag.Diag{}
}

// DeclareIfAbsent 声明若不存在（用于 YSVR 初值镜像与声明命令）。
func (s *VariableStore) DeclareIfAbsent(r VarRef, ty ElemType, dims []int, init Value) {
	if s.cell(r) != nil {
		return
	}
	s.Declare(r, ty, dims, init)
}

// Remove 删除变量，返回被删的槽（可能为 nil）。
func (s *VariableStore) Remove(r VarRef) *VarSlot {
	index := int(r.ID)
	var removed *VarSlot
	if index >= denseCap {
		removed = s.overflow[r]
		delete(s.overflow, r)
	} else {
		table := s.dense[denseIndex(r.Space)]
		if index < len(table) {
			removed = table[index]
			table[index] = nil
		}
	}
	if removed != nil {
		s.bump()
	}
	return removed
}

// Read 读取（标量或数组元素）。未声明 → rt.var.undeclared。
func (s *VariableStore) Read(r VarRef, indices []int64) (Value, diag.Diag) {
	slot := s.cell(r)
	if slot == nil {
		return Value{}, diag.WithDetail(diag.Fatal(diag.CodeVarUndeclared, diag.BoundaryScript),
			"读取未声明变量 %s（声明来自工程 ysv/声明命令）", r.Display())
	}
	if slot.IsScalar() && len(indices) == 0 {
		return slot.Data[0].Clone(), diag.Diag{}
	}
	flat, d := s.slotOffset(r, slot, indices)
	if d.Code != "" {
		return Value{}, d
	}
	return slot.Data[flat].Clone(), diag.Diag{}
}

func (s *VariableStore) slotOffset(r VarRef, slot *VarSlot, indices []int64) (int, diag.Diag) {
	flat, d := variableOffset(r, slot.Dims, indices, s.partialIndex, true)
	if d.Code == "" && flat >= len(slot.Data) {
		return 0, diag.WithDetail(diag.Recoverable(diag.CodeVarShape, diag.BoundaryScript),
			"%s的元素位置 %d 超出已分配的 %d 个元素", r.Display(), flat, len(slot.Data))
	}
	return flat, d
}

// Write 写入。indices 空 = 标量；数组元素写入按**槽位当前类型**转换。
func (s *VariableStore) Write(r VarRef, indices []int64, value Value) diag.Diag {
	slot := s.cellMut(r)
	if slot == nil {
		return diag.WithDetail(diag.Fatal(diag.CodeVarUndeclared, diag.BoundaryScript),
			"写入未声明变量 %s", r.Display())
	}
	ty := slot.Ty
	if slot.IsScalar() && len(indices) == 0 {
		slot.Data[0] = CoerceTo(ty, value)
		s.bump()
		return diag.Diag{}
	}
	stored := CoerceTo(ty, value)
	flat, d := s.slotOffset(r, slot, indices)
	if d.Code != "" {
		return d
	}
	slot.Data[flat] = stored
	s.bump()
	return diag.Diag{}
}

// WriteOwned 是 Write 的所有权版（值已 owned）。
func (s *VariableStore) WriteOwned(r VarRef, indices []int64, value Value) diag.Diag {
	return s.Write(r, indices, value)
}

// RestoreElements 是整组恢复（LOAD[LET] 写回）。
func (s *VariableStore) RestoreElements(r VarRef, data []Value) diag.Diag {
	slot := s.cellMut(r)
	if slot == nil {
		return diag.WithDetail(diag.Fatal(diag.CodeVarUndeclared, diag.BoundaryScript),
			"恢复目标未声明 %s（手册: 读档前脚本须先声明）", r.Display())
	}
	if len(slot.Data) != len(data) {
		return diag.WithDetail(diag.Fatal(diag.CodeVarShape, diag.BoundaryScript),
			"恢复元素数不符: %s 槽 %d 个, 块 %d 个", r.Display(), len(slot.Data), len(data))
	}
	slot.Data = data
	s.bump()
	return diag.Diag{}
}

// Search1D 是一维数组线性查找（VARINFO SEARCH）。
func (s *VariableStore) Search1D(r VarRef, start int, needle Value, ty ElemType) *int {
	slot := s.cell(r)
	if slot == nil {
		return nil
	}
	for index := start; index < len(slot.Data); index++ {
		v := slot.Data[index]
		hit := false
		if ty == ElemStr {
			hit = v.Kind == ValueStr && needle.Kind == ValueStr && string(v.Str) == string(needle.Str)
		} else {
			a, aok := needle.AsFloat()
			b, bok := v.AsFloat()
			hit = aok && bok && a == b
		}
		if hit {
			return &index
		}
	}
	return nil
}

// Iter 是键的**确定顺序**遍历（存档/事件用）：按 (space, id) 升序。
func (s *VariableStore) Iter() []struct {
	Ref  VarRef
	Slot *VarSlot
} {
	var rows []struct {
		Ref  VarRef
		Slot *VarSlot
	}
	for tableIndex, table := range s.dense {
		space := SpaceAt
		if tableIndex == 1 {
			space = SpaceDollar
		}
		for id, slot := range table {
			if slot != nil {
				rows = append(rows, struct {
					Ref  VarRef
					Slot *VarSlot
				}{VarRef{Space: space, ID: uint16(id)}, slot})
			}
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Ref.Space != rows[j].Ref.Space {
			return rows[i].Ref.Space < rows[j].Ref.Space
		}
		return rows[i].Ref.ID < rows[j].Ref.ID
	})
	return rows
}

// Len 是已声明变量数。
func (s *VariableStore) Len() int {
	n := len(s.overflow)
	for _, table := range s.dense {
		for _, slot := range table {
			if slot != nil {
				n++
			}
		}
	}
	return n
}
