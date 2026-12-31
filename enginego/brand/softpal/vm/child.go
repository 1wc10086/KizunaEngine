package vm

type spriteBinding struct {
	Slot int32
	Generation uint32
}

type childBinding struct {
	Slot int32
	Offset, Scale [2]int32
	Rotation [3]int32
	Color [4]int16
}

func (m *Machine) attachChild(parent, child, lane, x, y int32) {
	base, node := m.spriteAt(parent), m.spriteAt(child)
	if base == nil {
		return
	}
	key := [2]int32{parent, lane}
	if child == -1 {
		delete(m.Sprites.childLanes, key)
		return
	}
	if node == nil || parent == child {
		return
	}
	m.Sprites.childLanes[key] = childBinding{
		Slot: child, Offset: [2]int32{x, y},
		Scale: [2]int32{int32(float32(base.ScaleX)*float32(node.ScaleX-100)/100),
			int32(float32(base.ScaleY)*float32(node.ScaleY-100)/100)},
		Rotation: [3]int32{node.RotX-base.RotX, node.RotY-base.RotY, node.RotZ-base.RotZ},
		Color: [4]int16{colorByte(node, 16)-255, colorByte(node, 8)-255, colorByte(node, 0)-255, int16(node.Alpha)-255},
	}
}

func colorByte(sprite *Sprite, shift uint) int16 {
	if !sprite.TintSet {
		return 255
	}
	return int16((sprite.Color >> shift) & 255)
}

// SceneSprites resolves action and child transforms in slot/lane order.
// Applying the transform to draw copies avoids feeding the previous frame's
// scale, depth and additive color back into the parent-child chain.
func (m *Machine) SceneSprites() map[int32]Sprite {
	views := make(map[int32]Sprite, len(m.Sprites.slots))
	for slot, sprite := range m.Sprites.slots {
		if sprite != nil {
			views[slot] = m.SpriteVisual(slot, sprite)
		}
	}
	if len(m.Sprites.childLanes) == 0 {
		return views
	}
	for parent := int32(0); parent < 64; parent++ {
		base, ok := views[parent]
		if !ok {
			continue
		}
		for lane := int32(0); lane < 8; lane++ {
			binding, exists := m.Sprites.childLanes[[2]int32{parent, lane}]
			if !exists {
				continue
			}
			node, ok := views[binding.Slot]
			if !ok {
				continue
			}
			centersX := base.CellWidth/2 - node.CellWidth/2 - binding.Offset[0]
			centersY := base.CellHeight/2 - node.CellHeight/2 - binding.Offset[1]
			node.X = base.X + binding.Offset[0] + centersX - int32(float32(centersX)*float32(base.ScaleX)/100)
			node.Y = base.Y + binding.Offset[1] + centersY - int32(float32(centersY)*float32(base.ScaleY)/100)
			node.Z = base.Z
			node.ScaleX, node.ScaleY = base.ScaleX+binding.Scale[0], base.ScaleY+binding.Scale[1]
			if !m.Registered {
				node.ScaleY = node.ScaleX
			}
			node.RotX, node.RotY, node.RotZ = base.RotX+binding.Rotation[0], base.RotY+binding.Rotation[1], base.RotZ+binding.Rotation[2]
			node.Alpha = int32(max(0, min(255, int16(base.Alpha)+binding.Color[3])))
			if !node.Solid {
				node.TintSet = true
				node.Color = 0xff000000
				for i, shift := range [...]uint{16, 8, 0} {
					component := max(0, min(255, colorByte(&base, shift)+binding.Color[i]))
					node.Color |= uint32(component) << shift
				}
			}
			views[binding.Slot] = node
		}
	}
	return views
}

func (m *Machine) renderTarget(parent int32, assets *Assets) bool {
	dst := m.spriteAt(parent)
	if dst == nil || assets.RenderTarget == nil {
		return false
	}
	views := m.SceneSprites()
	sources := make([]Sprite, 0, len(m.Sprites.targetRender))
	for _, source := range m.Sprites.targetRender {
		if sprite, ok := views[source.Slot]; ok && sprite.Generation == source.Generation {
			sources = append(sources, sprite)
		}
	}
	return assets.RenderTarget(dst, sources)
}
