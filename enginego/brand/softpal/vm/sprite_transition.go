package vm

type SpriteTransition struct {
	Start, Duration uint32
	Generation uint32
}

func (m *Machine) startSpriteTransition(slot, id, duration int32) {
	sprite:=m.spriteAt(slot)
	if sprite==nil || id!=1 {
		delete(m.Sprites.transitions,slot)
		delete(m.Sprites.transitionSources,slot)
		return
	}
	if m.SkipState!=0 {
		duration=1
	}
	m.Sprites.transitions[slot]=SpriteTransition{Start:m.TimeMS,Duration:uint32(max(1,duration)),Generation:sprite.Generation}
}

func (m *Machine) expireSpriteTransitions() {
	for slot, transition:=range m.Sprites.transitions {
		if m.TimeMS-transition.Start >= transition.Duration {
			delete(m.Sprites.transitions,slot)
			delete(m.Sprites.transitionSources,slot)
		}
	}
}

// SpriteFade returns a draw copy of the outgoing lane and both native
// relative opacities. Neither fade weight changes script-visible alpha.
func (m *Machine) SpriteFade(slot int32, live Sprite) (*Sprite,int32,int32,bool) {
	transition,ok:=m.Sprites.transitions[slot]
	if !ok || transition.Generation!=live.Generation || transition.Duration==0 {
		return nil,0,0,false
	}
	elapsed:=min(transition.Duration,m.TimeMS-transition.Start)
	progress := float32(elapsed)/float32(transition.Duration)
	alpha := live.Alpha
	if base := m.spriteAt(slot); base != nil {
		alpha = clampI32(base.Alpha+int32(base.Motion.sample(m.TimeMS).Alpha), 0, 255)
	}
	in := int32(float32(alpha)*progress)
	old,hasOld:=m.Sprites.transitionSources[slot]
	if !hasOld { return nil,in,0,true }
	oldView := m.SpriteVisual(slot, &old)
	return &oldView,in,alpha-in,true
}

// sp_set_transition replaces the image inside a persistent native wrapper.
// Preserve committed wrapper geometry. The replacement has a new drawable
// identity, so pending action scale and position stay with the outgoing image.
func (m *Machine) replaceSpriteTransition(args []int32, a *Assets) Outcome {
	value, slot := args[0], args[1]
	if value == 0x0fffffff {
		return valueOutcome(1)
	}
	name, ok := m.resolveResourceString(value, a)
	if !ok {
		return valueOutcome(0)
	}
	if name == "" {
		return valueOutcome(1)
	}
	old := m.spriteAt(slot)
	if name == "#" {
		delete(m.Sprites.slots, slot)
		delete(m.Sprites.transitionSources, slot)
		delete(m.Sprites.transitions, slot)
		delete(m.Sprites.pendingMotion, slot)
		return valueOutcome(1)
	}
	// A transition can bind a named motion before its background exists.
	// Use the same queue and clock as sp_set.
	if isAnimationName(name) {
		return m.spriteSet([]int32{value, slot, 0xffff, 0xffff}, a)
	}
	out := m.spriteSet([]int32{value, slot, 0xffff, 0xffff}, a)
	if out.kind != outValue || out.value == 0 {
		// A failed image load must leave the previous live wrapper intact.
		if old != nil {
			m.Sprites.slots[slot] = old
		} else {
			delete(m.Sprites.slots, slot)
		}
		return out
	}
	next := m.spriteAt(slot)
	if next == nil || next == old {
		return out
	}
	if old == nil {
		m.startSpriteTransition(slot, args[2], args[3])
		return out
	}
	oldW, oldH := transitionCellSize(old)
	newW, newH := transitionCellSize(next)
	next.X = satSub32(old.X, (newW-oldW)>>1)
	next.Y = satSub32(old.Y, (newH-oldH)>>1)
	next.Z, next.Priority = old.Z, old.Priority
	next.ScaleX, next.ScaleY, next.ScaleAtOrigin = old.ScaleX, old.ScaleY, old.ScaleAtOrigin
	next.CenterX, next.CenterY = old.CenterX, old.CenterY
	next.RotX, next.RotY, next.RotZ = old.RotX, old.RotY, old.RotZ
	next.Alpha, next.Color, next.TintSet = old.Alpha, old.Color, old.TintSet
	next.RenderMode, next.Visible = old.RenderMode, old.Visible
	next.AspectType, next.Raster = old.AspectType, old.Raster
	next.OffsetX, next.OffsetY = old.OffsetX, old.OffsetY
	m.Sprites.transitionSources[slot] = *old
	m.startSpriteTransition(slot, args[2], args[3])
	return valueOutcome(1)
}

func transitionCellSize(sp *Sprite) (int32, int32) {
	if sp.Rect != [4]int32{} {
		return max(1, sp.Rect[2]-sp.Rect[0]), max(1, sp.Rect[3]-sp.Rect[1])
	}
	return max(1, sp.CellWidth), max(1, sp.CellHeight)
}
