package vm

import (
	"encoding/binary"
	"strings"
)

// spriteMotion is the portable subset of named ANI records understood by
// softpal-rs. Keeping the clock and deltas in the VM lets saves resume it.
type spriteMotion struct {
	Lanes    actionLanes
	Start    uint32
	Duration uint32
	Kind uint8
	LanesByKind [3]motionTween
}

// The reference updates position, scale and alpha independently. Rebinding
// one channel samples its last value before starting the replacement tween.
type motionTween struct {
	Lanes actionLanes
	Start, Duration uint32
}

func isAnimationName(name string) bool {
	if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
		name = name[i+1:]
	}
	leaf := strings.ToUpper(name)
	return leaf == "ANI" || strings.HasPrefix(leaf, "ANI_") || strings.HasSuffix(leaf, ".ANI")
}

func (m *Machine) openAnimation(name string, a *Assets) (spriteMotion, bool) {
	if a.OpenResource == nil || name == "" {
		return spriteMotion{}, false
	}
	for _, suffix := range [...]string{"", ".ani"} {
		data, err := a.OpenResource(name + suffix)
		if err == nil {
			motion, found := parseMotion(data)
			motion.Start = m.TimeMS
			return motion, found
		}
	}
	return spriteMotion{}, false
}

func parseMotion(data []byte) (spriteMotion, bool) {
	i32 := func(offset int) int32 { return int32(binary.LittleEndian.Uint32(data[offset:])) }
	motion := spriteMotion{}
	var duration int32
	switch {
	case len(data) >= 0x1A && data[0] == 0xFC && data[1] == 0x13 && data[2] == 0xFD:
		switch data[3] {
		case 0:
			for i := range motion.Lanes.Position {
				motion.Lanes.Position[i] = float32(i32(4 + 4*i))
			}
			duration = i32(0x10)
		case 2:
			motion.Kind = 1
			motion.Lanes.Scale, duration = float32(i32(4)), i32(8)
		case 3:
			motion.Kind = 2
			motion.Lanes.Alpha, duration = int16(clampI32(i32(4), -255, 255)), i32(8)
		default:
			return spriteMotion{}, false
		}
	case len(data) >= 0x10 && data[0] == 0xFD && data[1] == 3:
		motion.Kind = 2
		motion.Lanes.Alpha, duration = int16(int8(data[2])), i32(6)
	default:
		return spriteMotion{}, false
	}
	motion.Duration = uint32(max(1, duration))
	return motion, true
}

func (tween motionTween) sample(now uint32) actionLanes {
	if tween.Duration == 0 {
		return actionLanes{}
	}
	t := float32(min(tween.Duration, now-tween.Start)) / float32(tween.Duration)
	out := tween.Lanes
	for i := range out.Position {
		out.Position[i] *= t
	}
	out.Scale *= t
	out.Alpha = int16(float32(out.Alpha) * t)
	return out
}

func (motion *spriteMotion) legacy() motionTween {
	return motionTween{motion.Lanes, motion.Start, motion.Duration}
}

func (motion *spriteMotion) sample(now uint32) actionLanes {
	out := motion.legacy().sample(now)
	for _, tween := range motion.LanesByKind {
		out = out.add(tween.sample(now))
	}
	return out
}

func (motion *spriteMotion) active(now uint32) bool {
	if now-motion.Start < motion.Duration {
		return true
	}
	for _, tween := range motion.LanesByKind {
		if now-tween.Start < tween.Duration {
			return true
		}
	}
	return false
}

func (motion *spriteMotion) finish(now uint32) actionLanes {
	out := actionLanes{}
	if motion.Duration != 0 && now-motion.Start >= motion.Duration {
		out, motion.Duration = motion.Lanes, 0
	}
	for i, tween := range motion.LanesByKind {
		if tween.Duration != 0 && now-tween.Start >= tween.Duration {
			out = out.add(tween.Lanes)
			motion.LanesByKind[i] = motionTween{}
		}
	}
	return out
}

func (motion *spriteMotion) detachChannel(kind uint8, now uint32) actionLanes {
	delta := motion.LanesByKind[kind].sample(now)
	if motion.Duration != 0 {
		// Older KZSP files only stored one tween. Bring its visible sample
		// into the committed base before switching to independent channels.
		delta = delta.add(motion.legacy().sample(now))
		motion.Duration = 0
	}
	return delta
}

func (m *Machine) bindSpriteMotion(sp *Sprite, motion spriteMotion) {
	applySpriteLanes(sp, sp.Motion.detachChannel(motion.Kind, m.TimeMS))
	switch motion.Kind {
	case 1:
		motion.Lanes.Scale = max(float32(1-sp.ScaleX), motion.Lanes.Scale)
	case 2:
		motion.Lanes.Alpha = int16(clampI32(sp.Alpha+int32(motion.Lanes.Alpha), 0, 255)-sp.Alpha)
	}
	sp.Motion.LanesByKind[motion.Kind] = motionTween{motion.Lanes, m.TimeMS, motion.Duration}
}

func commitButtonMotion(btn *Button, lane actionLanes) {
	btn.VisualOffset[0] += int32(lane.Position[0])
	btn.VisualOffset[1] += int32(lane.Position[1])
	btn.Alpha = uint8(clampI32(int32(btn.Alpha)+int32(lane.Alpha), 0, 255))
	btn.VisualScale = max(1, btn.VisualScale+int32(lane.Scale))
}

func (m *Machine) bindButtonMotion(btn *Button, motion spriteMotion) {
	commitButtonMotion(btn, btn.Motion.detachChannel(motion.Kind, m.TimeMS))
	switch motion.Kind {
	case 1:
		motion.Lanes.Scale = max(float32(1-btn.VisualScale), motion.Lanes.Scale)
	case 2:
		base := int32(btn.Alpha)
		motion.Lanes.Alpha = int16(clampI32(base+int32(motion.Lanes.Alpha), 0, 255)-base)
	}
	btn.Motion.LanesByKind[motion.Kind] = motionTween{motion.Lanes, m.TimeMS, motion.Duration}
}

func (m *Machine) commitFinishedMotions() {
	for _, sp := range m.Sprites.slots {
		if sp != nil {
			if lane := sp.Motion.finish(m.TimeMS); lane != (actionLanes{}) {
				applySpriteLanes(sp, lane)
			}
		}
	}
	for _, btn := range m.Buttons.buttons {
		if lane := btn.Motion.finish(m.TimeMS); lane != (actionLanes{}) {
			commitButtonMotion(btn, lane)
		}
	}
}

func applySheetFrame(visual *Sprite, now uint32) {
	frame := int32((now - visual.SheetStart) / 100)
	if columns := visual.Width / max(1, visual.CellWidth); columns > 1 {
		visual.CellX, visual.UseCell = frame%columns, true
	} else if rows := visual.Height / max(1, visual.CellHeight); rows > 1 {
		visual.CellY, visual.UseCell = frame%rows, true
	}
}
