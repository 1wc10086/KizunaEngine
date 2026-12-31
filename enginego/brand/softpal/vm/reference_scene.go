package vm

import (
	"fmt"
	"math"
	"sort"
)

func (m *Machine) readReferenceSprites(r *referenceReader, version uint32) []*Sprite {
	out := make([]*Sprite, 0, r.count(128))
	var textures [][]byte
	for range cap(out) {
		slot := r.int()
		x, y, z := r.int(), r.int(), r.int()
		dx, dy, depth := r.int(), r.int(), r.int()
		scale := referenceScale(r.float())
		color, visible := r.word(), r.byte() != 0
		rect := r.rect()
		w, h := r.int(), r.int()
		sx, sy := float32(-1), float32(-1)
		center := false
		if version >= 6 {
			sx, sy, center = r.float(), r.float(), r.byte() != 0
		}
		var rgba []byte
		if version >= 16 {
			id := r.count(len(textures))
			if id == len(textures) {
				textures = append(textures, r.blob(64<<20))
			}
			rgba = textures[id]
		} else {
			rgba = r.blob(8<<20)
		}
		scaleY := scale
		if version >= 12 {
			hasScale, value := r.word() != 0, r.word()
			if hasScale {
				f := math.Float32frombits(value)
				if f != f || math.IsInf(float64(f), 0) {
					r.err = fmt.Errorf("invalid SENARSAV scale")
				} else {
					scaleY = referenceScale(f)
				}
			}
		}
		old := version >= 16 && r.word() != 0
		sp := &Sprite{Generation: m.nextDrawable(), X: satAdd32(x, dx), Y: satAdd32(y, dy), Z: z, Priority: depth,
			ScaleX: scale, ScaleY: scaleY, Alpha: int32(color>>24), Color: color, TintSet: color&0xffffff != 0xffffff,
			Visible: visible, Rect: rect, Width: w, Height: h, CellWidth: w, CellHeight: h, Surface: r.surface(w, h, rgba),
			ScaleAtOrigin: !center}
		if sx > 0 && sy > 0 {
			sp.X, sp.Y = int32(float64(sp.X)*float64(sx)), int32(float64(sp.Y)*float64(sy))
			sp.ScaleX, sp.ScaleY = referenceScale(float32(scale)*sx/100), referenceScale(float32(scaleY)*sy/100)
		}
		if old {
			m.Sprites.transitionSources[slot] = *sp
		} else {
			m.Sprites.slots[slot] = sp
		}
		out = append(out, sp)
	}
	return out
}

func referenceScale(scale float32) int32 {
	return int32(min(100000, max(0, scale*100)))
}

func (m *Machine) readReferenceButtons(r *referenceReader, version uint32) {
	type entry struct {
		Button *Button
		Order uint64
	}
	buttons := make([]entry, 0, r.count(128))
	for range cap(buttons) {
		btn := &Button{Group: r.int(), Index: r.int(), Generation: m.nextDrawable()}
		btn.Visible, btn.Enabled, btn.Alpha = r.byte() != 0, r.byte() != 0, r.byte()
		btn.GosubPoint, btn.X, btn.Y = r.int(), r.int(), r.int()
		z, priority := r.int(), r.int()
		btn.Priority = satSub32(priority, z)
		btn.TextureWidth, btn.TextureHeight = r.int(), r.int()
		btn.Width, btn.Height = btn.TextureWidth, btn.TextureHeight
		btn.Flags, btn.VisualScale = 1, 100
		if version >= 4 {
			btn.Width, btn.Height = r.int(), r.int()
			r.rect()
			color := r.word()
			btn.Tint, btn.TintSet = color, color&0xffffff != 0xffffff
		}
		btn.Asset = r.text(256)
		btn.Surface = r.surface(btn.TextureWidth, btn.TextureHeight, r.blob(8<<20))
		order := uint64(len(buttons))
		if version >= 12 {
			order = uint64(r.long())
			btn.Flags, btn.Toggle = r.word(), r.int()
			btn.HoverEnter, btn.HoverLeave = r.int(), r.int()
		}
		if version >= 14 {
			x, y, dx, dy := r.int(), r.int(), r.int(), r.int()
			btn.X, btn.Y = satAdd32(x, dx), satAdd32(y, dy)
			btn.SliderOffset = max(dx, dy)
			btn.AttachmentOffset = [2]int32{dx, dy}
		}
		buttons = append(buttons, entry{btn, order})
	}
	sort.SliceStable(buttons, func(i, j int) bool { return buttons[i].Order < buttons[j].Order })
	for _, saved := range buttons {
		m.Buttons.Register(saved.Button)
	}
	for range r.count(128) {
		group := r.int()
		record := m.buttonGroupState(group)
		record.NormalImage, record.HoverImage, record.OnmouseIndex = r.int(), r.int(), r.int()
		if version >= 12 {
			record.OffmouseIndex = r.int()
			if push := r.int(); push >= 0 {
				m.Buttons.pushQueue[group] = []int32{push}
			}
			record.SliderEnded, record.Locked = r.word() != 0, r.word() != 0
			record.LockStartMS, record.LockDuration = r.word(), r.word()
		}
		if version >= 14 {
			record.RawToggle = r.int()
		}
		if version >= 17 {
			if voice := r.int(); voice != minInt32 {
				record.AdvVoice = voice
			}
		}
	}
	for _, btn := range m.Buttons.All() {
		if g := m.lookupButtonGroup(btn.Group); g != nil {
			btn.Locked = g.Locked
		}
	}
}

func (m *Machine) readReferenceTips(r *referenceReader) {
	if string(r.bytes(4)) != "TIP1" {
		r.err = fmt.Errorf("invalid SENARSAV Tips header")
		return
	}
	t := &m.Tips
	t.Count = r.count(31)
	t.Callbacks = [2]uint32{r.word(), r.word()}
	t.Mode = uint16(r.count(65535))
	t.Active, t.CustomColors, t.Paused = r.byte() != 0, r.byte() != 0, r.byte() != 0
	t.Colors = [2]int32{r.int(), r.int()}
	if r.word() != 32 {
		r.err = fmt.Errorf("invalid SENARSAV Tips record count")
		return
	}
	for i := range t.Records {
		record := &t.Records[i]
		for j := range record.Params {
			record.Params[j] = r.int()
		}
		record.Wrapped = r.byte() != 0
		for j := range record.Strings {
			record.Strings[j] = r.text(8192)
		}
	}
}

func (m *Machine) readReferenceChildren(r *referenceReader) {
	type attachment struct{ Parent, Lane, Child int32 }
	entries := make([]attachment, r.count(1024))
	for i := range entries {
		entries[i] = attachment{r.int(), r.int(), r.int()}
	}
	offsets := make(map[int32]childBinding)
	for range r.count(1024) {
		slot := r.int()
		binding := childBinding{Slot: slot, Offset: [2]int32{r.int(), r.int()}}
		binding.Scale = [2]int32{int32(r.float()*100), int32(r.float()*100)}
		binding.Rotation = [3]int32{int32(r.float()), int32(r.float()), int32(r.float())}
		for i := range binding.Color {
			binding.Color[i] = int16(r.int())
		}
		offsets[slot] = binding
	}
	for _, child := range entries {
		binding := offsets[child.Child]
		binding.Slot = child.Child
		m.Sprites.childLanes[[2]int32{child.Parent, child.Lane}] = binding
	}
	for range r.count(1024) {
		// Render lanes contribute to the resolved target list below.
		r.bytes(16)
	}
	for range r.count(4096) {
		present, slot := r.word() != 0, r.int()
		if sp := m.spriteAt(slot); present && sp != nil {
			m.Sprites.targetRender = append(m.Sprites.targetRender, spriteBinding{Slot: slot, Generation: sp.Generation})
		}
	}
	r.bytes(8) // Temporary target blend state will be reset by its next render.
	if r.word() != 0 {
		w, h := r.int(), r.int()
		r.surface(w, h, r.blob(8<<20))
	}
}

func (m *Machine) readReferenceUI(r *referenceReader) [][2]int32 {
	if r.word() == 0 {
		return nil
	}
	m.System.ButtonRunSkip = r.int()
	m.System.ButtonBlockDuration = r.word()
	for range r.count(2048) {
		group, index, parent := r.int(), r.int(), r.int()
		if btn := m.Buttons.Get(group, index); btn != nil {
			btn.ParentButton, btn.HasParentButton = parent, true
		}
	}
	c := &m.History.icons
	c.FaceEnabled, c.FaceCapture = r.word() != 0, r.word() != 0
	c.FacePosition = [2]int32{r.int(), r.int()}
	c.FaceGroup, c.FaceClick = r.int(), r.int()
	c.SecondaryEnabled = r.word() != 0
	c.SecondaryPosition = [2]int32{r.int(), r.int()}
	c.SecondaryGroup, c.SecondaryClick, c.SecondaryHover, c.SecondaryUpdate = r.int(), r.int(), r.int(), r.int()
	c.VoiceEnabled = r.word() != 0
	c.SecondaryName, c.VoiceName = r.text(256), r.text(256)
	m.History.checkpoint = r.int()
	icons := make([][2]int32, r.count(128))
	for i := range icons {
		icons[i] = [2]int32{r.int(), r.int()}
	}
	return icons
}
