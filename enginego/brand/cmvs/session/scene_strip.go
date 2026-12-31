// 条纹擦除：对应 Rust render/scene/strip.rs（引擎 +4640 的 StripWipe，
// 0x222f..0x2233）。条纹是纯色矩形，作为附加对象进入同一绘制队列。
//
// dispatch_scene.go 建对象时只带 remaining/active 两个兼容字段；这种旧式对象
// 按倒计时退化（见 stripAdvance）。完整对象由 stripWipeNew 建立，逐条纹推进。
package session

// stripSolid 对应 Rust solid()：source 0,0,w,h；填充色带不透明 alpha；位置与层级。
func stripSolid(color uint32, size [2]uint32, position [2]uint32, layer uint32) *drawState {
	d := newDrawState()
	d.Words[2], d.Words[3], d.Words[4], d.Words[5] = 0, 0, size[0], size[1]
	d.Words[14] = color | 0xff000000
	d.Words[8], d.Words[9] = position[0], position[1]
	d.Words[10] = layer
	return d
}

// stripWipeNew 对应 StripWipe::new（0x140052700 + 0x140052740）：
// mode 0/2 为覆盖（列/行增长），10/12 为揭开（列/行收缩）。
func stripWipeNew(args [5]uint32, screen [2]uint32) (*stripState, error) {
	mode, color, size, duration, layer := args[0], args[1], args[2], args[3], args[4]
	if mode != 0 && mode != 2 && mode != 10 && mode != 12 {
		return nil, sceneErrString("strip wipe mode is not verified (expected 0, 2, 10 or 12)")
	}
	if size == 0 {
		return nil, sceneErrString("strip wipe size 0 divides by zero")
	}
	columns := mode == 0 || mode == 10
	span := screen[1]
	if columns {
		span = screen[0]
	}
	count := span / size
	if span%size != 0 {
		count++
	}
	var offset uint32
	strips := make([]*stripEntry, 0, count)
	for id := uint32(0); id < count; id++ {
		var base, full [2]uint32
		if columns {
			base, full = [2]uint32{offset, 0}, [2]uint32{size, screen[1]}
		} else {
			base, full = [2]uint32{0, offset}, [2]uint32{screen[0], size}
		}
		var start [2]uint32
		switch mode {
		case 0:
			start = [2]uint32{0, screen[1]}
		case 2:
			start = [2]uint32{screen[0], 0}
		default:
			start = full
		}
		offset += size
		strips = append(strips, &stripEntry{
			ID:     id,
			Base:   base,
			Full:   full,
			Object: &sceneObject{Children: make(map[uint16]*sceneObject), Shown: true, Draw: stripSolid(color, start, base, layer)},
		})
	}
	return &stripState{
		Mode:      mode,
		Color:     color,
		Size:      size,
		Layer:     layer,
		Screen:    screen,
		Duration:  duration,
		Strips:    strips,
		Object:    newSceneObject(),
		active:    true,
		remaining: duration,
	}, nil
}

// stripFinish 对应 0x140052d70：清条纹表并标记完成；覆盖模式（mode<10）保留
// 一个全屏纯色覆盖对象，返回是否应释放整个擦除状态。
func stripFinish(s *stripState) bool {
	if s == nil {
		return true
	}
	s.Strips = nil
	s.Finished = true
	s.active = false
	if s.Mode < 10 {
		if s.Object == nil {
			s.Object = newSceneObject()
		}
		s.Object.Draw = stripSolid(s.Color, s.Screen, [2]uint32{0, 0}, s.Layer)
		s.Object.Shown = true
		return false
	}
	return true
}

// stripAdvance 对应 0x140052e20：progress = elapsed × (count + size) / duration，
// 第 i 条在 progress 超过 i 后移动 min(progress−i, size)。返回是否释放。
func stripAdvance(s *stripState, delta uint32) bool {
	if s == nil {
		return true
	}
	if s.Finished {
		return false
	}
	// 兼容路径：dispatch 只填 remaining/active 的对象按倒计时退化。
	if s.Size == 0 && len(s.Strips) == 0 {
		if !s.active {
			return true
		}
		if delta >= s.remaining {
			s.remaining = 0
			s.active = false
			return true
		}
		s.remaining -= delta
		return false
	}
	s.Elapsed += delta
	if s.Duration == 0 || s.Elapsed >= s.Duration {
		return stripFinish(s)
	}
	count := uint32(len(s.Strips))
	progress := s.Elapsed * (count + s.Size) / s.Duration
	for i, strip := range s.Strips {
		if progress <= uint32(i) {
			continue
		}
		n := progress - uint32(i)
		if n > s.Size {
			n = s.Size
		}
		var size [2]uint32
		var position [2]uint32
		hasPosition := false
		switch s.Mode {
		case 0:
			size = [2]uint32{n, s.Screen[1]}
		case 2:
			size = [2]uint32{s.Screen[0], n}
		case 10:
			size = [2]uint32{s.Size - n, s.Screen[1]}
			position, hasPosition = [2]uint32{strip.Base[0] + n, strip.Base[1]}, true
		default:
			size = [2]uint32{s.Screen[0], s.Size - n}
			position, hasPosition = [2]uint32{strip.Base[0], strip.Base[1] + n}, true
		}
		if strip.Object != nil && strip.Object.Draw != nil {
			w := &strip.Object.Draw.Words
			w[4], w[5] = size[0], size[1]
			if hasPosition {
				w[8], w[9] = position[0], position[1]
			}
		}
	}
	if s.Elapsed < s.Duration {
		s.remaining = s.Duration - s.Elapsed
	} else {
		s.remaining = 0
	}
	return false
}

// stripRemaining 对应 0x140052e00：完成返回 u32::MAX，否则剩余时长。
func stripRemaining(s *stripState) uint32 {
	if s == nil || s.Finished {
		return ^uint32(0)
	}
	if s.Size == 0 && len(s.Strips) == 0 {
		if !s.active {
			return ^uint32(0)
		}
		return s.remaining
	}
	if s.Elapsed >= s.Duration {
		return 0
	}
	return s.Duration - s.Elapsed
}

// stripQueue 把擦除的覆盖对象与各条纹排进绘制队列（Rust：附加条纹排在普通槽位之后）。
func stripQueue(s *stripState, seq *int) []drawItem {
	if s == nil {
		return nil
	}
	var items []drawItem
	appendObj := func(o *sceneObject) {
		if o == nil || !o.Shown || o.Draw == nil {
			return
		}
		*seq++
		items = append(items, drawItem{obj: o, layer: int32(o.Draw.Words[10]), seq: *seq})
	}
	appendObj(s.Object)
	for _, strip := range s.Strips {
		appendObj(strip.Object)
	}
	return items
}
