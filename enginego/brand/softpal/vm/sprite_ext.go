package vm

import (
	"strconv"
	"strings"
)

// spriteExt ports Game.exe category 3, the sprite/face/animation lane family.
//
// Each arm mirrors the softpal-rs dispatch_sprite_ext case with the same index.
// Only script-visible lanes are kept: the session decodes textures and turns
// the Sprite table into draw ops, so handlers never decode images here.
func (m *Machine) spriteExt(index uint16, a *Assets) (Outcome, bool) {
	switch index {
	case 1: // sp_init/sp_reset: defensive reset of every sprite lane.
		m.popArgs(0)
		m.Sprites.reset()
		return valueOutcome(1), true

	case 2, 3: // sp_set, sp_set_ex
		count := 4
		if index == 3 {
			count = 5
		}
		args := m.popArgs(count)
		if len(args) < count {
			return blockOutcome(), true
		}
		return m.spriteSet(args, a), true

	case 4: // sp_set_pos
		args := m.popArgs(4)
		if len(args) < 4 {
			return blockOutcome(), true
		}
		if sp := m.spriteAt(args[0]); sp != nil {
			sp.X, sp.Y, sp.Z = args[1], args[2], args[3]
		}
		return valueOutcome(1), true

	case 5, 13: // sp_cls, sp_cls_transition
		args := m.popArgs(1)
		slot := int32(-1)
		if len(args) > 0 {
			slot = args[0]
		}
		if slot == -1 {
			m.Sprites.reset()
		} else {
			delete(m.Sprites.slots, slot)
			delete(m.Sprites.pendingMotion, slot)
			delete(m.Sprites.transitions, slot)
			delete(m.Sprites.transitionSources, slot)
		}
		return valueOutcome(1), true

	case 6: // sp_set_alpha
		args := m.popArgs(2)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		if target, ok := decodePALSpriteSlot(args[0]); ok {
			if sp := m.spriteAt(target); sp != nil {
				sp.Alpha = clampI32(args[1], 0, 255)
			}
		}
		return valueOutcome(1), true

	case 7: // set_priority: advance the shared priority cursor by 134*lane.
		args := m.popArgs(1)
		if len(args) < 1 {
			return blockOutcome(), true
		}
		next := satAdd32(m.Sprites.priorityCursor, satMul32(args[0], 134))
		if next > 5000 {
			next = 5000
		}
		m.Sprites.priorityCursor = next
		return valueOutcome(1), true

	case 8: // sp_get_filename
		args := m.popArgs(2)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		sp := m.spriteAt(args[0])
		if sp == nil {
			return valueOutcome(-1), true
		}
		dst := args[1]
		if slot, ok := dynamicStringIndex(dst); ok {
			if slot >= 0 && slot < len(m.Strings.slots) {
				m.Strings.slots[slot] = sp.Asset
			} else if slot >= 0 && slot < len(m.Strings.slots)+4096 {
				for len(m.Strings.slots) <= slot {
					m.Strings.slots = append(m.Strings.slots, "")
				}
				m.Strings.slots[slot] = sp.Asset
			}
		} else if dst >= 0 {
			m.writeTempRelative(dst, int32(m.Strings.Alloc(sp.Asset)))
		}
		return valueOutcome(1), true

	case 9: // sp_set_center
		args := m.popArgs(3)
		if len(args) < 3 {
			return blockOutcome(), true
		}
		if sp := m.spriteAt(args[0]); sp != nil {
			sp.CenterX, sp.CenterY = args[1], args[2]
		}
		return valueOutcome(1), true

	case 11: // sp_cls_ex: clear a consecutive slot range.
		args := m.popArgs(2)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		first := args[0]
		count := clampI32(args[1], 0, 1000)
		if first == -1 {
			m.Sprites.reset()
			return valueOutcome(1), true
		}
		for offset := int32(0); offset < count; offset++ {
			slot := int64(first) + int64(offset)
			if slot > int64(maxInt32) || slot < int64(minInt32) {
				break
			}
			delete(m.Sprites.slots, int32(slot))
		}
		return valueOutcome(1), true

	case 15: // sp_set_rect_pos
		args := m.popArgs(3)
		if len(args) < 3 {
			return blockOutcome(), true
		}
		if sp := m.spriteAt(args[0]); sp != nil {
			sp.CellX, sp.CellY = args[1], args[2]
			sp.UseCell = true
		}
		return valueOutcome(1), true

	case 16: // sp_set_render_mode: native passes mode+1 to PAL.
		args := m.popArgs(2)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		mode := satAdd32(args[1], 1)
		if mode < 0 {
			mode = 0
		}
		if sp := m.spriteAt(args[0]); sp != nil {
			sp.RenderMode = mode
		}
		return valueOutcome(1), true

	case 17: // sp_set_scale: raw percent, no placement recomputation.
		args := m.popArgs(2)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		if sp := m.spriteAt(args[0]); sp != nil {
			sp.ScaleX, sp.ScaleY = args[1], args[1]
		}
		return valueOutcome(1), true

	case 12: // set_filter
		args := m.popArgs(2)
		if len(args) != 2 {
			return blockOutcome(), true
		}
		target, mode := args[0], args[1]
		if target < -1 || target > 128 {
			return valueOutcome(0), true
		}
		if mode < 0 || mode >= 16 {
			mode = 0
		}
		for slot, sprite := range m.Sprites.slots {
			if sprite != nil && (slot == target && target != -1 || target == -1 && slot >= 0 && slot < 128) {
				sprite.Paints = append(sprite.Paints, PaintRequest{Kind: PaintFilter, Mode: mode})
			}
		}
		return valueOutcome(1), true

	case 14, 18: // wrapper rotation lanes
		args := m.popArgs(4)
		if len(args) < 4 {
			return blockOutcome(), true
		}
		if sp := m.spriteAt(args[0]); sp != nil {
			sp.RotX, sp.RotY, sp.RotZ = args[1], args[2], args[3]
		}
		return valueOutcome(1), true

	case 19: // face_init
		args := m.popArgs(5)
		if len(args) < 5 {
			return blockOutcome(), true
		}
		m.Sprites.faceSlots[args[0]] = FaceSlot{
			SpriteSlot: args[1], CenterX: args[2], CenterY: args[3], PriorityLane: args[4],
		}
		return valueOutcome(1), true

	case 20: // face_set
		return m.faceSet(a), true

	case 21: // sp_get_color: RGB lanes only, -1 when the slot is empty.
		args := m.popArgs(1)
		if len(args) < 1 {
			return blockOutcome(), true
		}
		sp := m.spriteAt(args[0])
		if sp == nil {
			return valueOutcome(-1), true
		}
		return valueOutcome(int32(sp.Color & 0x00FF_FFFF)), true

	case 22: // sptext
		return m.spText(a), true

	case 23: // face_cls
		args := m.popArgs(1)
		if len(args) < 1 {
			return blockOutcome(), true
		}
		slot := args[0]
		if face, ok := m.Sprites.faceSlots[slot]; ok {
			slot = face.SpriteSlot
		}
		delete(m.Sprites.slots, slot)
		return valueOutcome(1), true

	case 24: // sp_set_rect
		args := m.popArgs(5)
		if len(args) < 5 {
			return blockOutcome(), true
		}
		if sp := m.spriteAt(args[0]); sp != nil {
			sp.Rect = [4]int32{args[1], args[2], args[3], args[4]}
			sp.UseCell = false
		}
		return valueOutcome(1), true

	case 25: // sp_set_pos_move: immediate relative wrapper move.
		args := m.popArgs(4)
		if len(args) < 4 {
			return blockOutcome(), true
		}
		if sp := m.spriteAt(args[0]); sp != nil {
			sp.X = satAdd32(sp.X, args[1])
			sp.Y = satAdd32(sp.Y, args[2])
			sp.Z = satAdd32(sp.Z, args[3])
		} else if btn := m.packedSpriteButton(args[0]); btn != nil {
			btn.X, btn.Y = satAdd32(btn.X, args[1]), satAdd32(btn.Y, args[2])
			btn.Priority = satSub32(btn.Priority, args[3])
		}
		return valueOutcome(1), true

	case 26: // sp_get_alpha
		args := m.popArgs(1)
		if len(args) < 1 {
			return blockOutcome(), true
		}
		sp := m.spriteAt(args[0])
		if sp == nil {
			return valueOutcome(-1), true
		}
		return valueOutcome(sp.Alpha), true

	case 27: // sp_get_rotate
		args := m.popArgs(2)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		sp := m.spriteAt(args[0])
		if sp == nil {
			return valueOutcome(-1), true
		}
		switch args[1] {
		case 0:
			return valueOutcome(sp.RotX), true
		case 1:
			return valueOutcome(sp.RotY), true
		case 2:
			return valueOutcome(sp.RotZ), true
		default:
			return valueOutcome(args[0]), true
		}

	case 28: // sp_get_pos_to_mem
		args := m.popArgs(4)
		if len(args) < 4 {
			return blockOutcome(), true
		}
		var x, y, z int32
		if sp := m.spriteAt(args[0]); sp != nil {
			x, y, z = sp.X, sp.Y, sp.Z
		}
		for i, value := range []int32{x, y, z} {
			if dst := args[1+i]; dst >= 0 {
				m.writeMemDatWord(int(dst), value)
			}
		}
		return valueOutcome(1), true

	case 29, 30: // sp_get_width / sp_get_height
		args := m.popArgs(1)
		if len(args) < 1 {
			return blockOutcome(), true
		}
		sp := m.spriteAt(args[0])
		if sp == nil {
			return valueOutcome(0), true
		}
		if index == 29 {
			return valueOutcome(sp.Width), true
		}
		return valueOutcome(sp.Height), true

	case 31: // sp_set_anim2 / surface image lane (nine arguments).
		args := m.popArgs(9)
		if len(args) < 9 {
			return blockOutcome(), true
		}
		sp := m.spriteAt(args[0])
		if sp == nil {
			return valueOutcome(0), true
		}
		name, ok := m.resolveResourceString(args[5], a)
		if !ok {
			return valueOutcome(0), true
		}
		sp.Paints = append(sp.Paints, PaintRequest{
			Asset: name, DstX: args[1], DstY: args[2],
			Width: args[3], Height: args[4],
			SrcX: args[6], SrcY: args[7], Mode: args[8],
		})
		return valueOutcome(1), true

	case 32: // sp_create
		args := m.popArgs(1)
		if len(args) == 0 {
			return blockOutcome(), true
		}
		slot := args[0]
		m.Sprites.slots[slot] = &Sprite{
			Generation: m.nextDrawable(), Width: 1, Height: 1, CellWidth: 1, CellHeight: 1,
			ScaleX: 100, ScaleY: 100, Alpha: 255, Solid: true,
			Priority: spritePriority(slot, m.Sprites.priorityCursor),
		}
		return valueOutcome(1), true

	case 33: // sp_anime_clear
		args := m.popArgs(1)
		if len(args) != 0 {
			if sp := m.spriteAt(args[0]); sp != nil {
				sp.Motion, sp.SheetPlaying = spriteMotion{}, false
			}
		}
		return valueOutcome(1), true

	case 34: // sp_set_anim_param
		args := m.popArgs(2)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		m.Sprites.animParams[args[0]] = args[1]
		return valueOutcome(1), true

	case 35: // sp_get_anim_param
		args := m.popArgs(1)
		if len(args) < 1 {
			return blockOutcome(), true
		}
		return valueOutcome(m.Sprites.animParams[args[0]]), true

	case 36: // sp_get_scale
		args := m.popArgs(1)
		if len(args) < 1 {
			return blockOutcome(), true
		}
		if sp := m.spriteAt(args[0]); sp != nil && sp.ScaleX > 0 {
			return valueOutcome(sp.ScaleX), true
		}
		return valueOutcome(100), true

	case 37: // sp_set_color: replace RGB, keep alpha.
		args := m.popArgs(2)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		if sp := m.spriteAt(args[0]); sp != nil {
			sp.Color = 0xFF00_0000 | (uint32(args[1]) & 0x00FF_FFFF)
			sp.TintSet = true
		}
		return valueOutcome(1), true

	case 38: // sp_bitblt selects a destination source rectangle
		args := m.popArgs(5)
		if len(args) != 5 {
			return blockOutcome(), true
		}
		dst, src := m.spriteAt(args[0]), m.spriteAt(args[1])
		if dst != nil && src != nil {
			x, y := args[2], args[3]
			dst.Rect = [4]int32{x, y, satAdd32(x, src.CellWidth), satAdd32(y, src.CellHeight)}
			dst.UseCell = false
		}
		return valueOutcome(1), true

	case 40: // sp_paint replaces the complete RGBA value
		args := m.popArgs(6)
		if len(args) != 6 {
			return blockOutcome(), true
		}
		if args[0] < -1 || args[0] > 128 {
			return valueOutcome(0), true
		}
		if sprite := m.spriteAt(args[0]); sprite != nil {
			value, _ := m.resolveResourceString(args[1], a)
			rect := [4]int32{args[2], args[3], args[4], args[5]}
			sprite.Paints = append(sprite.Paints, PaintRequest{
				Kind: PaintFill, Color: paintColor(value), Rect: rect,
			})
			if rect == [4]int32{} {
				sprite.Text, sprite.Thumbnail = "", nil
			}
		}
		return valueOutcome(1), true

	case 41: // sp_set_anim
		args := m.popArgs(3)
		if len(args) != 3 {
			return blockOutcome(), true
		}
		if sp := m.spriteAt(args[0]); sp != nil {
			sp.SheetPlaying = false
			name, _ := m.resolveResourceString(args[1], a)
			if motion, found := m.openAnimation(name, a); found {
				m.bindSpriteMotion(sp, motion)
			} else {
				sp.SheetStart = m.TimeMS
				sp.SheetPlaying = sp.Width > sp.CellWidth || sp.Height > sp.CellHeight
			}
		}
		return valueOutcome(1), true

	case 46, 47: // sp_show / sp_hide
		args := m.popArgs(1)
		if len(args) < 1 {
			return blockOutcome(), true
		}
		if sp := m.spriteAt(args[0]); sp != nil {
			sp.Visible = index == 46
		}
		return valueOutcome(1), true

	case 48: // is_sp
		args := m.popArgs(1)
		if len(args) < 1 {
			return blockOutcome(), true
		}
		return valueOutcome(boolToI32(m.spriteAt(args[0]) != nil || m.packedSpriteButton(args[0]) != nil)), true

	case 49: // sp_set_child
		args := m.popArgs(5)
		if len(args) != 5 {
			return blockOutcome(), true
		}
		parent, child, lane := args[0], args[1], args[4]
		upper := int32(128)
		if m.Registered {
			upper = 127
		}
		if parent < -1 || parent > upper || child < -1 || child > upper {
			return continueOutcome(), true
		}
		if lane < 0 || lane >= 8 {
			return continueOutcome(), true
		}
		m.attachChild(parent, child, lane, args[2], args[3])
		return continueOutcome(), true

	case 50: // sp_set_transition
		args := m.popArgs(4)
		if len(args) != 4 {
			return blockOutcome(), true
		}
		return m.replaceSpriteTransition(args, a), true

	case 51: // sp_copy_image moves the current sprite into the old-image lane
		args := m.popArgs(1)
		if len(args) != 1 {
			return blockOutcome(), true
		}
		slot := args[0]
		delete(m.Sprites.transitions, slot)
		delete(m.Sprites.transitionSources, slot)
		if sprite := m.spriteAt(slot); sprite != nil {
			m.Sprites.transitionSources[slot] = m.SpriteVisual(slot, sprite)
			delete(m.Sprites.slots, slot)
		}
		return valueOutcome(1), true

	case 52: // sp_transition
		args := m.popArgs(3)
		if len(args) != 3 {
			return blockOutcome(), true
		}
		m.startSpriteTransition(args[0],args[1],args[2])
		return valueOutcome(1), true

	case 53: // set_aspect_position_type
		args := m.popArgs(2)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		aspect := args[1]
		if aspect < 0 || aspect > 3 {
			aspect = 0
		}
		if sp := m.spriteAt(args[0]); sp != nil {
			sp.AspectType = aspect
		}
		return valueOutcome(1), true

	case 54: // sp_get_backbuffer snapshots a sprite's current surface.
		args := m.popArgs(1)
		if len(args) == 0 {
			return blockOutcome(), true
		}
		slot := args[0]
		if slot < -1 || slot > 128 {
			return valueOutcome(0), true
		}
		if sp := m.spriteAt(slot); sp != nil && a.CopySpritePixels != nil {
			view := m.SpriteVisual(slot, sp)
			if image, ok := a.CopySpritePixels(view); ok {
				m.Backbuffer = &Sprite{
					Generation: m.nextDrawable(), X: view.X, Y: view.Y, Z: view.Z,
					Width: image.Width, Height: image.Height, Surface: image.RGBA,
					Priority: minInt32/2, Visible: true, ScaleX: 100, ScaleY: 100, Alpha: 255,
				}
			}
		}
		return valueOutcome(1), true

	case 59: // Registered-profile no-op pair.
		if !m.Registered {
			return Outcome{}, false
		}
		if len(m.popArgs(2)) != 2 {
			return blockOutcome(), true
		}
		return continueOutcome(), true

	case 82, 83, 84: // target render list (registered profile only).
		if !m.Registered {
			return Outcome{}, false
		}
		return m.targetRenderExt(index, a), true
	}
	return Outcome{}, false
}

// spriteSet ports sp_set/sp_set_ex. The image itself is resolved by the
// session; the VM only stores the resource name and the script lanes.
func (m *Machine) spriteSet(args []int32, a *Assets) Outcome {
	nameValue, slot := args[0], args[1]
	x, y := args[2], args[3]
	var z int32
	if len(args) > 4 {
		z = args[4]
	}
	if nameValue == 0x0FFF_FFFF {
		return valueOutcome(1)
	}
	name, ok := m.resolveResourceString(nameValue, a)
	if !ok {
		return valueOutcome(0)
	}
	if name == "" {
		return valueOutcome(1)
	}
	if name == "#" {
		delete(m.Sprites.slots, slot)
		return valueOutcome(1)
	}
	if isAnimationName(name) {
		motion, found := m.openAnimation(name, a)
		if !found {
			return valueOutcome(0)
		}
		if sprite := m.spriteAt(slot); sprite != nil {
			m.bindSpriteMotion(sprite, motion)
		} else {
			m.Sprites.pendingMotion[slot] = motion
		}
		return valueOutcome(1)
	}
	graphic, hasGraphic := a.GraphicIndex.Lookup(name)
	if hasGraphic && graphic.Image != "" {
		name = graphic.Image
	}
	movie := ""
	if a.ResourceExists != nil && a.ResourceExists(name+".mpg") {
		// PAL gives PGD precedence over MPEG, but probes MPEG before the
		// other still-image suffixes.
		if a.ImageLayout != nil {
			_, pgd := a.ImageLayout(name + ".pgd")
			if !pgd {
				movie = name + ".mpg"
			}
		} else {
			movie = name + ".mpg"
		}
	}
	info, loaded := ImageLayout{}, false
	if a.ImageLayout != nil && movie == "" {
		info, loaded = a.ImageLayout(name)
	}
	color, solid := solidColorARGB(name)
	if a.ImageLayout != nil && !loaded && !solid && movie == "" {
		delete(m.Sprites.slots, slot)
		return valueOutcome(0)
	}
	if !loaded && solid {
		info = ImageLayout{Width: a.Width, Height: a.Height, CellWidth: a.Width, CellHeight: a.Height}
	}
	if loaded || solid {
		x, y = spritePosition(x, y, len(args) >= 5, info, a.Width, a.Height)
	}
	sp := &Sprite{
		Asset: name, Generation: m.nextDrawable(), X: x, Y: y, Z: z, ScaleX: 100, ScaleY: 100,
		Alpha: 255, Visible: true, Priority: spritePriority(slot, m.Sprites.priorityCursor),
		Width: info.Width, Height: info.Height, CellWidth: info.CellWidth, CellHeight: info.CellHeight,
	}
	if !loaded && solid {
		sp.Color, sp.Solid = color, true
	}
	if movie != "" {
		sp.Asset = movie
		sp.Movie = &SpriteMovie{InitialX: x, InitialY: y, ExtendedPlacement: len(args) >= 5, Volume: 100}
	}
	if hasGraphic {
		sp.Priority = satSub32(sp.Priority, satMul32(graphic.Priority, 134))
		sp.X, sp.Y = satAdd32(sp.X, graphic.X), satAdd32(sp.Y, graphic.Y)
		if graphic.Scale > 0 {
			sp.ScaleX, sp.ScaleY = graphic.Scale, graphic.Scale
		}
		if graphic.HasColor && !sp.Solid {
			sp.Color, sp.TintSet = graphic.Color, true
		}
		if graphic.Animation != "" {
			if motion, ok := m.openAnimation(graphic.Animation, a); ok {
				m.bindSpriteMotion(sp, motion)
			}
		}
	}
	if motion, found := m.Sprites.pendingMotion[slot]; found {
		motion.Start = m.TimeMS
		m.bindSpriteMotion(sp, motion)
		delete(m.Sprites.pendingMotion, slot)
	}
	m.Sprites.slots[slot] = sp
	return valueOutcome(1)
}

// Default PGD offsets are already in stage coordinates. The four-operand
// setters use placement modes and unscaled cell dimensions, while SpSetEx
// projects absolute wrapper positions from PAL's 1920x1080 coordinate space.
func spritePosition(x, y int32, absolute bool, image ImageLayout, width, height int32) (int32, int32) {
	if x == 0xFFFF && y == 0xFFFF {
		return image.OffsetX, image.OffsetY
	}
	if absolute {
		if x <= 4096 {
			x, y = int32(float32(x)*1.5), int32(float32(y)*1.5)
		}
		return int32(float32(x) * float32(width) / 1920), int32(float32(y) * float32(height) / 1080)
	}
	switch {
	case x < 0:
		x = -image.CellWidth
	case x <= 20:
		x = width*x/20 - image.CellWidth/2
	default:
		x = width
	}
	switch {
	case y < 0:
		y = -image.CellHeight
	case y == 0:
	case y == 1:
		y = height - image.CellHeight/2
	case y == 2:
		y = height - image.CellHeight
	default:
		y -= 2
	}
	return x, y
}

// faceSet ports face_set: replace the sprite mapped to a face table entry.
func (m *Machine) faceSet(a *Assets) Outcome {
	args := m.popArgs(4)
	if len(args) < 4 {
		return blockOutcome()
	}
	nameValue, faceID, dx, dy := args[0], args[1], args[2], args[3]
	face, ok := m.Sprites.faceSlots[faceID]
	if !ok {
		face = FaceSlot{SpriteSlot: faceID, CenterX: -1, CenterY: -1}
	}
	delete(m.Sprites.slots, face.SpriteSlot)
	if nameValue == 0x0FFF_FFFF {
		return valueOutcome(1)
	}
	name, ok := m.resolveResourceString(nameValue, a)
	if !ok {
		return valueOutcome(0)
	}
	if name == "" {
		return valueOutcome(1)
	}
	x, y := dx, dy
	if face.CenterX != -1 && face.CenterY != -1 {
		// Decoded cell dimensions are unknown in the VM, so only the anchor
		// term is applied; the session centers the actual texture.
		x = satAdd32(sat32(int64(face.CenterX)*3/2), dx)
		y = satAdd32(sat32(int64(face.CenterY)*3/2), dy)
	}
	z := satSub32(
		satAdd32(satAdd32(4999, m.Sprites.priorityCursor), satMul32(face.PriorityLane, 134)),
		face.SpriteSlot,
	)
	sp := &Sprite{
		Asset: name, Generation: m.nextDrawable(), X: x, Y: y, Z: z,
		ScaleX: 100, ScaleY: 100, Alpha: 255, Visible: true,
		// face_set already folded the depth into z; compensate PAL adding z
		// to base priority again.
		Priority: satSub32(0, satAdd32(z, z)),
	}
	m.Sprites.slots[face.SpriteSlot] = sp
	return valueOutcome(1)
}

// spText ports sptext. Glyph rasterization belongs to the host, so the text is
// stored on the slot and the dimensions stay unknown.
func (m *Machine) spText(a *Assets) Outcome {
	args := m.popArgs(5)
	if len(args) < 5 {
		return blockOutcome()
	}
	slot, textValue := args[0], args[1]
	x, y, z := args[2], args[3], args[4]
	if slot < -1 || slot > 128 {
		return valueOutcome(0)
	}
	text, ok := m.resolveScriptString(textValue, a)
	if !ok {
		text, ok = m.resolveResourceString(textValue, a)
	}
	if !ok {
		return valueOutcome(0)
	}
	text, _ = textStripDirectives(text)
	if text == "" {
		return valueOutcome(0)
	}
	sp := m.spriteAt(slot)
	if sp == nil {
		sp = &Sprite{Generation: m.nextDrawable(), ScaleX: 100, ScaleY: 100, Alpha: 255, Visible: true}
		m.Sprites.slots[slot] = sp
	}
	sp.Text = text
	sp.X, sp.Y, sp.Z = x, y, z
	sp.Priority = spritePriority(slot, m.Sprites.priorityCursor)
	m.Text.LastTextValue = textValue
	m.Text.LastEventMS = m.TimeMS
	return valueOutcome(1)
}

// targetRenderExt keeps ordered references to live sprite generations, then
// delegates the temporary framebuffer copy through the session's compositor.
func (m *Machine) targetRenderExt(index uint16, a *Assets) Outcome {
	if !m.Registered {
		return Outcome{}
	}
	count := 1
	switch index {
	case 83:
		count = 3
	case 84:
		count = 2
	}
	args := m.popArgs(count)
	if len(args) < count {
		return blockOutcome()
	}
	parent := args[0]
	if parent < -1 || parent >= 128 {
		return valueOutcome(0)
	}
	if index == 82 {
		for key := range m.Sprites.childLanes {
			if key[0] == parent {
				delete(m.Sprites.childLanes, key)
			}
		}
		m.Sprites.targetRender = nil
		return valueOutcome(1)
	}
	lane := args[1]
	if index == 83 {
		lane = args[2]
	}
	if lane < 0 || lane >= 8 {
		return valueOutcome(0)
	}
	source := parent
	if index == 83 {
		source = args[1]
	}
	if source < -1 || source >= 128 {
		return valueOutcome(0)
	}
	if index == 83 {
		sprite := m.spriteAt(source)
		if m.spriteAt(parent) == nil || sprite == nil {
			return valueOutcome(0)
		}
		key := [2]int32{parent, lane}
		if attached, found := m.Sprites.childLanes[key]; found {
			attached.Slot = source
			m.Sprites.childLanes[key] = attached
		}
		m.Sprites.targetRender = append(m.Sprites.targetRender, spriteBinding{Slot: source, Generation: sprite.Generation})
		return valueOutcome(1)
	}
	if m.SkipState&0x30 != 0 {
		return valueOutcome(1)
	}
	return valueOutcome(boolInt(m.renderTarget(parent, a)))
}

// spriteAt returns a slot's sprite, or nil.
func (m *Machine) spriteAt(slot int32) *Sprite {
	return m.Sprites.slots[slot]
}

// decodePALSpriteSlot ports decode_pal_sprite_slot: plain slots pass through,
// 0x01/0x02 tagged layers resolve to their low index.
func decodePALSpriteSlot(slot int32) (int32, bool) {
	if slot >= 0 && slot < 10_000 {
		return slot, true
	}
	raw := uint32(slot)
	layer := raw >> 24
	if layer == 1 || layer == 2 {
		index := int32(raw & 0x0000_FFFF)
		if index >= 0 && index < 10_000 {
			return index, true
		}
	}
	return 0, false
}

// writeTempRelative ports write_temp_mem_relative: argument-frame relative
// temp bank writes never grow the bank.
func (m *Machine) writeTempRelative(offset, value int32) {
	index := m.ArgumentBase + offset
	if index < 0 || int(index) >= len(m.TempMem) {
		return
	}
	m.TempMem[index] = value
}

// spritePriority ports game_sprite_priority: native paints smaller depths in
// front, the Go renderer paints larger priorities last, hence the sign flip.
func spritePriority(slot, cursor int32) int32 {
	return satSub32(slot, satAdd32(0x1387, cursor))
}

// solidColorARGB parses the synthetic solid-layer names sp_set accepts.
func solidColorARGB(name string) (uint32, bool) {
	switch {
	case strings.EqualFold(name, "BK_BLACK"):
		return 0xFF00_0000, true
	case strings.EqualFold(name, "BK_WHITE"):
		return 0xFFFF_FFFF, true
	}
	hex, ok := strings.CutPrefix(name, "#")
	if !ok {
		return 0, false
	}
	if len(hex) == 6 {
		hex = "FF" + hex
	}
	if len(hex) != 8 {
		return 0, false
	}
	value, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return 0, false
	}
	return uint32(value), true
}

const (
	maxInt32 = int32(^uint32(0) >> 1)
	minInt32 = -maxInt32 - 1
)

// sat32 clamps a wide integer to the int32 range.
func sat32(v int64) int32 {
	if v > int64(maxInt32) {
		return maxInt32
	}
	if v < int64(minInt32) {
		return minInt32
	}
	return int32(v)
}

func satAdd32(a, b int32) int32 { return sat32(int64(a) + int64(b)) }
func satSub32(a, b int32) int32 { return sat32(int64(a) - int64(b)) }
func satMul32(a, b int32) int32 { return sat32(int64(a) * int64(b)) }

// clampI32 bounds v to [lo, hi].
func clampI32(v, lo, hi int32) int32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}


// Paint parses raw ARGB. Six digits carry zero alpha for this API.
func paintColor(value string) uint32 {
	hex, ok := strings.CutPrefix(value, "#")
	if !ok {
		return 0
	}
	if len(hex) >= 2 && (hex[:2] == "0x" || hex[:2] == "0X") {
		hex = hex[2:]
	}
	var color uint32
	for _, c := range hex {
		var digit uint32
		switch {
		case c >= '0' && c <= '9':
			digit = uint32(c - '0')
		case c >= 'A' && c <= 'F':
			digit = uint32(c-'A') + 10
		case c >= 'a' && c <= 'f':
			digit = uint32(c-'a') + 10
		default:
			return color
		}
		color = color<<4 | digit
	}
	return color
}


func (m *Machine) packedSpriteButton(raw int32) *Button {
	if uint32(raw)&0x0f000000 != 0x02000000 {
		return nil
	}
	return m.Buttons.Get(int32(uint32(raw)>>20&15), raw&0xffff)
}
