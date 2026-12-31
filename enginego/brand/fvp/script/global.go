package script

// GlobalStore 是脚本全局变量存储，对应 Rust global.rs 的 Global。
// Rust 用一张以绝对键寻址的 map：[0, nonVolatile) 是非易失段，
// [nonVolatile, nonVolatile+volatile) 是易失段；init_with 把每格预置为 Nil。
// Go 侧用两条切片表达两段，键的段落由切片长度界定，与 Rust 的绝对键布局一致。
type GlobalStore struct {
	NonVolatile []Value
	Volatile    []Value
	VolatileRevision uint64
	// overflow 是段外键的溢出表：Rust 的 Global 底层是 map，set 能存任意键，
	// 切片只能表达声明过的两段；溢出表补齐这一行为（快照仍只含两段，与 Rust 一致）。
	// 存指针而不是值：Slot 要返回可写指针，而 Go 的 map 值不可取址。
	overflow map[uint16]*Value
}

// NewGlobalStore 按段长建存储，每格初始为 Nil（零 Value）。
func NewGlobalStore(nonVolatile, volatile uint16) *GlobalStore {
	return &GlobalStore{
		NonVolatile: make([]Value, int(nonVolatile)),
		Volatile:    make([]Value, int(volatile)),
	}
}

// slot 定位绝对键对应的槽指针；越界（或 store 为 nil）返回 nil。
func (g *GlobalStore) slot(key uint16) *Value {
	if g == nil {
		return nil
	}
	idx := int(key)
	if idx < len(g.NonVolatile) {
		return &g.NonVolatile[idx]
	}
	idx -= len(g.NonVolatile)
	if idx >= 0 && idx < len(g.Volatile) {
		return &g.Volatile[idx]
	}
	if g.overflow != nil {
		return g.overflow[key]
	}
	return nil
}

// Get 读绝对键；越界或未初始化为 Nil（Rust get 返回 None 时 VM 压 Nil）。
func (g *GlobalStore) Get(key uint16) Value {
	if s := g.slot(key); s != nil {
		return s.Clone()
	}
	return NilValue()
}

// Set 写绝对键；段外键落进溢出表（Rust map 版 set 同样照存）。
func (g *GlobalStore) Set(key uint16, v Value) {
	if g == nil {
		return
	}
	if s := g.slot(key); s != nil {
		if *s == v {
			return
		}
		*s = v.Clone()
		g.noteWrite(key)
		return
	}
	if g.overflow == nil {
		g.overflow = make(map[uint16]*Value)
	}
	p := &Value{}
	*p = v.Clone()
	g.overflow[key] = p
}

func (g *GlobalStore) noteWrite(key uint16) {
	idx := int(key) - len(g.NonVolatile)
	if idx >= 0 && idx < len(g.Volatile) {
		g.VolatileRevision++
	}
}

func (g *GlobalStore) setTableEntry(key uint16, index uint32, value Value) {
	slot := g.slot(key)
	if slot == nil {
		return
	}
	if slot.Kind != KindTable || slot.Table == nil {
		*slot = TableValue(NewTable())
	}
	if previous, exists := slot.Table.Get(index); exists && previous == value {
		return
	}
	slot.Table.Insert(index, value)
	g.noteWrite(key)
}

// Slot 返回绝对键的槽指针，供 pop_global_table 原地变表（非表时建表写回）。
// 段内槽由切片预分配、恒可返回；段外返回 nil，对照 Rust slot_mut 的
// “键入段才 entry-or-insert、段外仅当已有条目才返回”的可达部分。
// 注意：返回的指针在切片被整体替换/append 后失效，调用方不得久持。
func (g *GlobalStore) Slot(key uint16) *Value {
	return g.slot(key)
}

// GetInt 对照 Rust get_int_var：它把入参当易失段相对下标，实际键是
// key+nonVolatileCount（u16 环绕加），非 Int 或缺失返回 0。
func (g *GlobalStore) GetInt(key uint16) int32 {
	if g == nil {
		return 0
	}
	effective := uint16(int(key) + len(g.NonVolatile))
	if v := g.Get(effective); v.Kind == KindInt {
		return v.Int
	}
	return 0
}

// SnapshotNonVolatile 拷贝非易失段（长度为段长，缺格为 Nil），供存档。
func (g *GlobalStore) SnapshotNonVolatile() []Value {
	if g == nil {
		return []Value{}
	}
	out := make([]Value, len(g.NonVolatile))
	for i := range g.NonVolatile {
		out[i] = g.NonVolatile[i].Clone()
	}
	return out
}

// RestoreNonVolatile 把 vals 写入非易失段前 min(len, 段长) 格；多余忽略，
// 不足的尾部保持现值（对照 Rust restore_non_volatile）。
func (g *GlobalStore) RestoreNonVolatile(vals []Value) {
	if g == nil {
		return
	}
	n := len(vals)
	if len(g.NonVolatile) < n {
		n = len(g.NonVolatile)
	}
	for i := 0; i < n; i++ {
		g.NonVolatile[i] = vals[i].Clone()
	}
}

// SnapshotVolatile 拷贝易失段（段基址为非易失段长），供存档（save.bin）。
func (g *GlobalStore) SnapshotVolatile() []Value {
	if g == nil {
		return []Value{}
	}
	out := make([]Value, len(g.Volatile))
	for i := range g.Volatile {
		out[i] = g.Volatile[i].Clone()
	}
	return out
}

// RestoreVolatile 把 vals 写入易失段前 min(len, 段长) 格；不足尾部保持现值。
// Rust 版另带期望段长比对告警，Go 契约无此参数，故省略（见移植差异说明）。
func (g *GlobalStore) RestoreVolatile(vals []Value) {
	if g == nil {
		return
	}
	n := len(vals)
	if len(g.Volatile) < n {
		n = len(g.Volatile)
	}
	for i := 0; i < n; i++ {
		g.Volatile[i] = vals[i].Clone()
	}
	g.VolatileRevision++
}
