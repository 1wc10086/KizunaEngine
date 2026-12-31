// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"maps"
	"math/bits"
	"slices"
	"sync/atomic"
	"time"
)

// WipeConfig carries the original basic wipe families' timing and sorter
// bounds. The stage transition changes ownership before the first frame.
type WipeConfig struct {
	Type, Speed          int32
	DurationMS, StartMS  int32
	BeginOrder, EndOrder int32
	BeginLayer, EndLayer int32
	WithLowOrder         bool
	MaskName             string
	Options              [16]int32
	OptionCount          int
	// Seed mirrors Rust WipeState.random_seed (globals.rs): derived once at
	// wipe start and consumed by the random mask generators. Appended last
	// so existing gob snapshots still decode (missing field reads as zero,
	// and seedOrDefault re-derives a deterministic value for those).
	Seed uint32
}

// nextWipeSeed mirrors Rust's static NEXT_WIPE_SEED counter (globals.rs).
var nextWipeSeed atomic.Uint32

func init() { nextWipeSeed.Store(0x6d2b79f5) }

// wipeSeedFrom mirrors globals.rs: seq XOR rotl(type,7) XOR
// rotl(duration,17) XOR rotl(start,25).
func (w WipeConfig) wipeSeedFrom(seq uint32) uint32 {
	return seq ^ bits.RotateLeft32(uint32(w.Type), 7) ^
		bits.RotateLeft32(uint32(w.DurationMS), 17) ^
		bits.RotateLeft32(uint32(w.StartMS), 25)
}

// seedOrDefault returns the stored seed, or the deterministic first-wipe
// derivation for configs that never went through BeginWipe (old snapshots,
// direct wipeMask callers).
func (w WipeConfig) seedOrDefault() uint32 {
	if w.Seed != 0 {
		return w.Seed
	}
	return w.wipeSeedFrom(0x6d2b79f5)
}

type wipeState struct {
	WipeConfig
	active   bool
	step     uint8
	now      int64
	last     time.Time
	progress float32
	mask     *picture
}

// WipeChanges identifies the slots whose session state must follow the
// stage objects. Objects maps each copied slot to whether BACK replaced FRONT.
type WipeChanges struct {
	Objects map[int32]bool
	Windows []int32
}

func (r *Runtime) BeginWipe(conf WipeConfig, now time.Time) WipeChanges {
	// Rust seeds the random mask generators once, at wipe creation, from a
	// process-wide counter stepped by the golden-ratio constant.
	conf.Seed = conf.wipeSeedFrom(nextWipeSeed.Add(0x9e3779b9) - 0x9e3779b9)
	r.EndWipe()
	b, f, n := &r.lists[back], &r.lists[front], &r.lists[next]
	r.grow(b, len(f.objects))
	r.grow(n, len(f.objects))
	changes := WipeChanges{Objects: make(map[int32]bool)}
	for i, old := range f.objects {
		if !r.enabled(i) {
			continue
		}
		prepared := b.objects[i]
		order, layer := int32(0), int32(0)
		copyFlag := int32(0)
		if old != nil {
			order, layer, copyFlag = old.order, old.layer, old.wipeCopy
		}
		inside := sorterLE(conf.BeginOrder, conf.BeginLayer, order, layer) &&
			sorterLE(order, layer, conf.EndOrder, conf.EndLayer)
		// A container with only CHILD objects is still a prepared portrait.
		hasBack := prepared != nil && (prepared.kind != 0 || len(prepared.children) != 0)
		if !inside && !hasBack {
			continue
		}
		replace := copyFlag == 0 || hasBack || (prepared != nil && prepared.wipeErase == 1)
		changes.Objects[int32(i)] = replace
		if old != nil && !replace {
			// FRONT can change expression or animation during WIPE. Copy
			// the entire tree so NEXT retains independent child state.
			n.objects[i] = cloneObjectTreeForWipe(old)
		} else {
			n.objects[i] = old
		}
		if replace {
			f.objects[i], b.objects[i] = prepared, nil
		}
	}
	changes.Windows = r.wipeMwnds(conf)
	r.wipeButtonGroups(conf)
	r.wipeWorlds(conf)
	r.wipeStageEffects()
	r.wipe = wipeState{WipeConfig: conf, active: true, last: now, mask: r.wipeMask(conf)}
	r.revision++
	return changes
}

func (r *Runtime) wipeMwnds(conf WipeConfig) []int32 {
	b, f, n := &r.mwnds[back], &r.mwnds[front], &r.mwnds[next]
	count := len(f.items)
	if missing := count - len(b.items); missing > 0 {
		b.items = append(b.items, make([]*mwnd, missing)...)
	}
	if missing := count - len(n.items); missing > 0 {
		n.items = append(n.items, make([]*mwnd, missing)...)
	}
	var moved []int32
	for i, old := range f.items {
		order, layer := clampToI32(r.mwndRender.order), int32(0)
		if old != nil {
			order, layer = old.object.order, old.object.layer
		}
		if !sorterLE(conf.BeginOrder, conf.BeginLayer, order, layer) ||
			!sorterLE(order, layer, conf.EndOrder, conf.EndLayer) {
			continue
		}
		n.items[i], f.items[i], b.items[i] = old, b.items[i], nil
		moved = append(moved, int32(i))
	}
	return moved
}

// Like stage_wipe_group_lists, move only groups within the FRONT sorter
// range. A staged button tree must pick up BACK's group, rather than keep
// the previous screen's click or hover result in FRONT.
func (r *Runtime) wipeButtonGroups(conf WipeConfig) {
	count := len(r.groups[front])
	if count == 0 {
		return
	}
	r.ensureGroup(back, count-1)
	r.ensureGroup(next, count-1)
	for i := range r.groups[front] {
		current := r.ensureGroup(front, i)
		if !sorterLE(conf.BeginOrder, conf.BeginLayer, current.order, current.layer) ||
			!sorterLE(current.order, current.layer, conf.EndOrder, conf.EndLayer) {
			continue
		}
		prepared := r.ensureGroup(back, i)
		r.groups[next][i] = current
		r.groups[front][i] = prepared
		// Rust reinit clears BACK's selection state and leaves its custom
		// properties in place. FRONT needs its own copy of those properties.
		reset := newGroupState()
		reset.props, reset.strProps = maps.Clone(prepared.props), maps.Clone(prepared.strProps)
		r.groups[back][i] = reset
	}
}

func (r *Runtime) wipeWorlds(conf WipeConfig) {
	current := r.worlds[front]
	prepared := r.ensureWorldList(back, len(current))
	previous := r.ensureWorldList(next, len(current))
	for i, world := range current {
		if world == nil {
			world = newWorldState(int32(i))
		}
		if !sorterLE(conf.BeginOrder, conf.BeginLayer, world.order, world.layer) ||
			!sorterLE(world.order, world.layer, conf.EndOrder, conf.EndLayer) {
			continue
		}
		backWorld := prepared[i]
		if backWorld == nil {
			backWorld = newWorldState(int32(i))
		}
		if world.wipeCopy == 0 || backWorld.wipeErase == 1 {
			previous[i], current[i], prepared[i] = world, backWorld, newWorldState(int32(i))
			continue
		}
		// NEXT's camera events keep stepping independently during the wipe.
		oldWorld := *world
		oldWorld.scriptEvents = maps.Clone(world.scriptEvents)
		for id, event := range oldWorld.scriptEvents {
			if event != nil {
				cloned := *event
				oldWorld.scriptEvents[id] = &cloned
			}
		}
		oldWorld.extraInt = maps.Clone(world.extraInt)
		oldWorld.extraStr = maps.Clone(world.extraStr)
		oldWorld.lights = slices.Clone(world.lights)
		previous[i] = &oldWorld
	}
}

func cloneObjectTreeForWipe(o *object) *object {
	clone := cloneObjectTree(o)
	var detachEmote func(*object)
	detachEmote = func(item *object) {
		if item == nil {
			return
		}
		if item.emote != nil {
			item.emote, item.picture = item.emote.clone(), nil
		}
		for _, child := range item.children {
			detachEmote(child)
		}
	}
	detachEmote(clone)
	return clone
}

func sorterLE(aOrder, aLayer, bOrder, bLayer int32) bool {
	return aOrder < bOrder || (aOrder == bOrder && aLayer <= bLayer)
}

// Each WIPE side retains the effect lists belonging to its own stage. Like
// stage_wipe_effect_lists, this rotates all effect slots regardless of the
// wipe's object sorter range; WIPE_COPY leaves FRONT's event independent.
func (r *Runtime) wipeStageEffects() {
	frontEffects := r.ensureStageEffects(front, len(r.stageEffects[front]))
	backEffects := r.ensureStageEffects(back, len(frontEffects))
	nextEffects := r.ensureStageEffects(next, len(frontEffects))
	for i, current := range frontEffects {
		prepared := backEffects[i]
		if current.wipeCopy == 0 || prepared.wipeErase == 1 {
			nextEffects[i], frontEffects[i] = current, prepared
			backEffects[i] = newStageEffectState()
		} else {
			nextEffects[i] = current.cloneForWipe()
		}
	}
	for i := range r.quakes[front] {
		current := r.ensureQuake(front, i)
		prepared := r.ensureQuake(back, i)
		old := r.ensureQuake(next, i)
		*old, *current = *current, *prepared
		prepared.reinit()
	}
}

func (r *Runtime) Wiping() bool {
	return r.wipe.active
}

func (r *Runtime) EndWipe() {
	if !r.wipe.active {
		return
	}
	r.wipe = wipeState{}
	clear(r.lists[next].objects)
	clear(r.mwnds[next].items)
	clear(r.groups[next])
	for _, world := range r.worlds[next] {
		if world != nil {
			world.reinit()
		}
	}
	for _, effect := range r.stageEffects[next] {
		if effect != nil {
			effect.reinit()
		}
	}
	for _, quake := range r.quakes[next] {
		if quake != nil {
			quake.reinit()
		}
	}
	clear(r.previous)
	r.previous = r.previous[:0]
	r.scratch = nil
	r.wipeFront, r.wipeDepth = nil, nil
	r.revision++
}

func (r *Runtime) TickWipe(now time.Time) {
	// host 每帧都调用 TickWipe（即便没有擦除），顺带推进 MWND 开/关动画。
	r.tickMwndAnims(now)
	w := &r.wipe
	if !w.active {
		return
	}
	// The first two engine frames hold the previous scene and then
	// install the configured start time. Loading and first present latency
	// must not jump the transition ahead.
	if w.step == 0 {
		w.step++
		w.last = now
		return
	}
	if w.step == 1 {
		w.now = int64(w.StartMS)
		w.step++
	} else {
		delta := max(int64(0), now.Sub(w.last).Milliseconds())
		if delta == 0 {
			return
		}
		w.now += delta
	}
	w.last = now
	if w.DurationMS <= 0 || w.now >= int64(w.DurationMS) {
		r.EndWipe()
		return
	}
	raw := min(1, max(0, float64(w.now)/float64(w.DurationMS)))
	switch w.Speed {
	case 1:
		raw *= raw
		raw *= raw
	case 2:
		raw = 1 - (1-raw)*(1-raw)
		raw = 1 - (1-raw)*(1-raw)
	case 3:
		raw = raw * raw * (3 - 2*raw)
	}
	progress := float32(raw)
	if w.progress != progress {
		oldFade := w.fade()
		w.progress = progress
		if w.fade() != oldFade {
			r.wipeFrames++
		}
	}
}

func (w *wipeState) fade() float32 {
	switch w.Type {
	case 1:
		return 1
	case 2:
		return 0
	default:
		return w.progress
	}
}

const (
	wipeUnder = iota
	wipeTarget
	wipeOver
)

// shiftedOrders 返回把 WIPE 的 order 边界整体平移 offset 的副本（Rust
// effective_wipe_render_order_bounds）：EXCALL 的 WIPE 在合并树里按
// EXCALL.ORDER  band 切片。MIN/MAX 哨兵保持不变。
func (w wipeState) shiftedOrders(offset int32) wipeState {
	if offset == 0 {
		return w
	}
	shift := func(v int32) int32 {
		if v == -2147483648 || v == 2147483647 {
			return v
		}
		s := int64(v) + int64(offset)
		if s < -2147483648 {
			return -2147483648
		}
		if s > 2147483647 {
			return 2147483647
		}
		return int32(s)
	}
	w.BeginOrder = shift(w.BeginOrder)
	w.EndOrder = shift(w.EndOrder)
	return w
}

func (w *wipeState) partition(s sprite) int {
	// 按整棵树的顶层排序器分区（Rust wipe_sorter_*）：子对象跟随根对象，
	// 不会被 begin/end 界线从父对象上切开单独淡入淡出。
	switch w.bounds().Partition(s.wipeOrder, s.wipeLayer) {
	case WipePartitionUnder:
		return wipeUnder
	case WipePartitionOver:
		return wipeOver
	}
	return wipeTarget
}

// WipeBounds is the exported view of the active WIPE sorter band. Text nodes
// live outside the sprite list, so the session needs the same band the stage
// uses to decide whether a run belongs under, inside or above the transition.
type WipeBounds struct {
	Active               bool
	BeginOrder, EndOrder int32
	BeginLayer, EndLayer int32
	WithLowOrder         bool
}

// Text WIPE partitions on the wire. None is the zero value so engines that
// never stamp a partition (every brand except Siglus) stay "not in a wipe".
const (
	WipePartitionNone   int32 = iota // 0
	WipePartitionUnder               // 1
	WipePartitionTarget              // 2
	WipePartitionOver                // 3
)

func (w wipeState) bounds() WipeBounds {
	return WipeBounds{
		Active:     w.active,
		BeginOrder: w.BeginOrder, EndOrder: w.EndOrder,
		BeginLayer: w.BeginLayer, EndLayer: w.EndLayer,
		WithLowOrder: w.WithLowOrder,
	}
}

// WipeBounds returns this stage's active wipe band (inactive when no WIPE runs).
func (r *Runtime) WipeBounds() WipeBounds {
	if r == nil {
		return WipeBounds{}
	}
	return r.wipe.bounds()
}

// JointWipeBounds resolves the wipe band of the joint main+EXCALL projection:
// an EXCALL wipe wins (and its order bounds shift by EXCALL.ORDER), otherwise
// the main stage's. Mirrors projectJoint so text partitions exactly like the
// sprites of the same frame.
func (r *Runtime) JointWipeBounds(excall *Runtime, excallOrder int32) WipeBounds {
	if r == nil {
		return WipeBounds{}
	}
	if excall != nil && excall.wipe.active {
		return excall.wipe.bounds().Shift(excallOrder)
	}
	return r.wipe.bounds()
}

// Shift translates the order bounds by offset, preserving MIN/MAX sentinels
// (Rust effective_wipe_render_order_bounds for an EXCALL wipe).
func (b WipeBounds) Shift(offset int32) WipeBounds {
	if !b.Active || offset == 0 {
		return b
	}
	w := wipeState{WipeConfig: WipeConfig{
		BeginOrder: b.BeginOrder, EndOrder: b.EndOrder,
		BeginLayer: b.BeginLayer, EndLayer: b.EndLayer,
		WithLowOrder: b.WithLowOrder,
	}}
	w = w.shiftedOrders(offset)
	out := b
	out.BeginOrder, out.EndOrder = w.BeginOrder, w.EndOrder
	return out
}

// Partition classifies a WIPE sorter into WipePartition{None,Under,Target,Over}
// with the same comparisons as wipeState.partition (Rust
// classify_wipe_partition).
func (b WipeBounds) Partition(order, layer int32) int32 {
	if !b.Active {
		return WipePartitionNone
	}
	if layer < b.BeginLayer {
		return WipePartitionUnder
	}
	if layer > b.EndLayer || order > b.EndOrder {
		return WipePartitionOver
	}
	if !b.WithLowOrder && order < b.BeginOrder {
		return WipePartitionUnder
	}
	return WipePartitionTarget
}
