package vm

import (
	"cmp"
	"maps"
	"slices"
)

type referenceSpriteRecord struct {
	slot int32
	sprite Sprite
	image Thumbnail
	outgoing bool
	filter uint32
	backup []byte
}

type referenceButtonRecord struct {
	button *Button
	image Thumbnail
}

func referenceImageValid(image Thumbnail, limit int) bool {
	return image.Width > 0 && image.Height > 0 && len(image.RGBA) <= limit &&
		uint64(image.Width)*uint64(image.Height)*4 == uint64(len(image.RGBA))
}

func referenceSpriteRect(sp Sprite, image Thumbnail) [4]int32 {
	if sp.UseCell && !sp.Solid {
		cw := min(image.Width, max(1, sp.CellWidth))
		ch := min(image.Height, max(1, sp.CellHeight))
		x := clampI32(satMul32(sp.CellX, cw), 0, image.Width-cw)
		y := clampI32(satMul32(sp.CellY, ch), 0, image.Height-ch)
		return [4]int32{x, y, x+cw, y+ch}
	}
	if sp.Rect != [4]int32{} {
		return sp.Rect
	}
	return [4]int32{0, 0, image.Width, image.Height}
}

func referenceColor(rgb uint32, tint bool, alpha int32) uint32 {
	if !tint {
		rgb = 0xffffff
	}
	return rgb&0xffffff | uint32(clampI32(alpha, 0, 255))<<24
}

func (m *Machine) writeReferenceSprites(w *referenceWriter, pixels func(Sprite) (Thumbnail, bool)) []referenceSpriteRecord {
	records := make([]referenceSpriteRecord, 0, 128)
	add := func(slot int32, sp Sprite, outgoing bool) {
		if len(records) >= 128 || pixels == nil {
			return
		}
		applySpriteLanes(&sp, sp.Motion.sample(m.TimeMS))
		if sp.SheetPlaying {
			applySheetFrame(&sp, m.TimeMS)
		}
		if image, ok := pixels(sp); ok && referenceImageValid(image, 64<<20) {
			filter, backup := referenceSpriteFilter(sp, pixels)
			records = append(records, referenceSpriteRecord{slot, sp, image, outgoing, filter, backup})
		}
	}
	for _, slot := range slices.Sorted(maps.Keys(m.Sprites.slots)) {
		if sp := m.Sprites.slots[slot]; sp != nil {
			add(slot, *sp, false)
		}
	}
	for _, slot := range slices.Sorted(maps.Keys(m.Sprites.transitionSources)) {
		add(slot, m.Sprites.transitionSources[slot], true)
	}
	w.word(uint32(len(records)))
	for id, record := range records {
		sp, image := record.sprite, record.image
		w.ints(record.slot, sp.X, sp.Y, sp.Z, 0, 0, sp.Priority)
		w.floats(float32(sp.ScaleX)/100)
		w.word(referenceColor(sp.Color, sp.TintSet && !sp.Solid, sp.Alpha))
		w.byteFlag(sp.Visible)
		rect := referenceSpriteRect(sp, image)
		w.ints(rect[:]...)
		w.ints(image.Width, image.Height)
		w.floats(-1, -1)
		w.byteFlag(!sp.ScaleAtOrigin)
		// New IDs introduce a texture payload. Each record here owns the
		// independent pixel copy returned by the session.
		w.word(uint32(id))
		w.blob(image.RGBA)
		w.flag(sp.ScaleY != sp.ScaleX)
		w.floats(float32(sp.ScaleY)/100)
		w.flag(record.outgoing)
	}
	return records
}

// Export the pixels before the first active filter as well as the filtered
// surface. This lets a later script filter reset restore the original image.
func referenceSpriteFilter(sp Sprite, pixels func(Sprite) (Thumbnail, bool)) (uint32, []byte) {
	filter, backup := sp.FilterOption, sp.FilterBackup
	first := -1
	for i, paint := range sp.Paints {
		if paint.Kind != PaintFilter {
			continue
		}
		if paint.Mode == 0 {
			filter, backup, first = 0, nil, -1
		} else {
			filter = uint32(paint.Mode)
			if len(backup) == 0 && first < 0 {
				first = i
			}
		}
	}
	if first >= 0 {
		sp.Paints = sp.Paints[:first]
		if image, ok := pixels(sp); ok {
			backup = image.RGBA
		}
	}
	return filter, backup
}

func (m *Machine) writeReferenceButtons(w *referenceWriter, pixels func(Sprite) (Thumbnail, bool)) []referenceButtonRecord {
	records := make([]referenceButtonRecord, 0, 128)
	for _, btn := range m.Buttons.All() {
		if len(records) == 128 || pixels == nil {
			break
		}
		sp := Sprite{Asset: btn.Asset, Width: btn.TextureWidth, Height: btn.TextureHeight, Surface: btn.Surface, Solid: btn.Solid, Color: btn.Color}
		if btn.Solid && len(btn.Surface) == 0 {
			sp.Width, sp.Height = btn.Width, btn.Height
		}
		if image, ok := pixels(sp); ok && referenceImageValid(image, 8<<20) {
			sampled := *btn
			commitButtonMotion(&sampled, btn.Motion.sample(m.TimeMS))
			records = append(records, referenceButtonRecord{&sampled, image})
		}
	}
	w.word(uint32(len(records)))
	for order, record := range records {
		btn, image := record.button, record.image
		x, y := btn.X+btn.VisualOffset[0], btn.Y+btn.VisualOffset[1]
		w.ints(btn.Group, btn.Index)
		w.raw([]byte{referenceFlag(btn.Visible), referenceFlag(btn.Enabled), btn.Alpha})
		w.ints(btn.GosubPoint, x, y, 0, btn.Priority, image.Width, image.Height, btn.Width, btn.Height)
		cellH := min(image.Height, max(1, btn.Height))
		top := clampI32(satMul32(m.Buttons.CellRow(btn, nil), cellH), 0, image.Height-cellH)
		w.ints(0, top, min(btn.Width, image.Width), top+cellH)
		w.word(referenceColor(btn.Tint, btn.TintSet, int32(btn.Alpha)))
		w.text(btn.Asset, 256)
		w.blob(image.RGBA)
		w.long(int64(order))
		w.word(btn.Flags)
		w.ints(btn.Toggle, btn.HoverEnter, btn.HoverLeave)
		dx, dy := btn.AttachmentOffset[0], btn.AttachmentOffset[1]
		if !btn.HasParentButton && dx == 0 && dy == 0 && btn.SliderOffset != 0 {
			dx = btn.SliderOffset
		}
		w.ints(x-dx, y-dy, dx, dy)
	}
	var groups []int32
	if m.Buttons.aux != nil {
		groups = slices.Sorted(maps.Keys(m.Buttons.aux.groups))
		groups = groups[:min(len(groups), 128)]
	}
	w.word(uint32(len(groups)))
	for _, group := range groups {
		g := m.Buttons.aux.groups[group]
		push := int32(-1)
		if queue := m.Buttons.pushQueue[group]; len(queue) != 0 {
			push = queue[0]
		}
		w.ints(group, g.NormalImage, g.HoverImage, g.OnmouseIndex, g.OffmouseIndex, push)
		w.flag(g.SliderEnded)
		w.flag(g.Locked)
		w.word(g.LockStartMS)
		w.word(g.LockDuration)
		voice := g.AdvVoice
		if voice < 0 {
			voice = minInt32
		}
		w.ints(g.RawToggle, voice)
	}
	return records
}

func (m *Machine) writeReferenceChildren(w *referenceWriter) {
	lanes := slices.SortedFunc(maps.Keys(m.Sprites.childLanes), func(a, b [2]int32) int {
		if a[0] != b[0] {
			return cmp.Compare(a[0], b[0])
		}
		return cmp.Compare(a[1], b[1])
	})
	lanes = lanes[:min(1024, len(lanes))]
	offsets := make(map[int32]childBinding)
	w.word(uint32(len(lanes)))
	for _, key := range lanes {
		child := m.Sprites.childLanes[key]
		w.ints(key[0], key[1], child.Slot)
		offsets[child.Slot] = child
	}
	w.word(uint32(len(offsets)))
	for _, slot := range slices.Sorted(maps.Keys(offsets)) {
		child := offsets[slot]
		w.ints(slot, child.Offset[0], child.Offset[1])
		w.floats(float32(child.Scale[0])/100, float32(child.Scale[1])/100)
		for _, rotation := range child.Rotation {
			w.floats(float32(rotation))
		}
		for _, c := range child.Color {
			w.ints(int32(c))
		}
	}
	w.word(0) // Target handles below already carry the resolved render order.
	targets := m.Sprites.targetRender[:min(4096, len(m.Sprites.targetRender))]
	w.word(uint32(len(targets)))
	for _, target := range targets {
		sp := m.spriteAt(target.Slot)
		w.flag(sp != nil && sp.Generation == target.Generation)
		w.ints(target.Slot)
	}
	w.ints(0, 0, 0)
}

func (m *Machine) writeReferenceUI(w *referenceWriter, buttons []referenceButtonRecord, history []HistoryRecord) {
	w.flag(true)
	w.ints(m.System.ButtonRunSkip)
	w.word(m.System.ButtonBlockDuration)
	attachments := make([]*Button, 0)
	for _, record := range buttons {
		if record.button.HasParentButton {
			attachments = append(attachments, record.button)
		}
	}
	w.word(uint32(len(attachments)))
	for _, btn := range attachments {
		w.ints(btn.Group, btn.Index, btn.ParentButton)
	}
	c := &m.History.icons
	w.flag(c.FaceEnabled)
	w.flag(c.FaceCapture)
	w.ints(c.FacePosition[0], c.FacePosition[1], c.FaceGroup, c.FaceClick)
	w.flag(c.SecondaryEnabled)
	w.ints(c.SecondaryPosition[0], c.SecondaryPosition[1], c.SecondaryGroup, c.SecondaryClick, c.SecondaryHover, c.SecondaryUpdate)
	w.flag(c.VoiceEnabled)
	w.text(c.SecondaryName, 256)
	w.text(c.VoiceName, 256)
	w.ints(m.History.checkpoint)
	history = history[max(0, len(history)-128):]
	w.word(uint32(len(history)))
	for _, record := range history {
		w.flag(record.FaceIcon)
		w.ints(record.Checkpoint)
	}
}

func (w *referenceWriter) wait(wait Wait) {
	// Sprite/movie waits are host-owned and cannot be restored by the
	// reference format. The resume PC is already past the wait opcode.
	if wait.Kind > WaitTextReveal {
		wait = Wait{}
	}
	w.word(uint32(wait.Kind))
	w.ints(wait.N)
}

func (m *Machine) writeReferenceCheckpoint(w *referenceWriter) {
	w.flag(true)
	w.word(m.TimeMS)
	w.wait(m.CurrentWait)
	t := &m.Thread
	w.ints(2, t.Point, t.Running, t.Point, t.ArgBase)
	pc := ^uint32(0)
	if t.HasPC {
		pc = t.PC
	}
	w.word(pc)
	w.vectorWords(t.Vars, defaultVarCount)
	w.vectorWords(t.Stack, defaultStackLimit)
	w.vectorWords(t.ArgStack, defaultStackLimit)
	w.vectorPCs(t.CallStack, defaultStackLimit)
	if t.HasPC {
		w.word(1)
		w.ints(t.Point)
		w.flag(t.Running != 0)
	} else {
		w.word(0)
	}
	w.wait(t.Wait)
	if t.Wait.Kind > WaitNone && t.Wait.Kind <= WaitTextReveal {
		w.word(t.WaitStartMS)
		w.ints(t.WaitFrames)
	}
	run := &m.Run
	w.flag(run.StackEnabled)
	w.ints(run.PendingKind, run.PendingEffectID, run.PendingArg1, run.PendingArg2)
	w.flag(run.EffectActive)
	w.flag(run.NoWaitLatch)
	w.word(run.LastRunTimeMS)
	w.ints(run.LastRunArg1)
}
