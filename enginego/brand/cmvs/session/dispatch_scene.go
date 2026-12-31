// 场景分派：对象/子对象、draw state、图像加载、相机、轨道、淡变、
// 遮罩/地震/条纹等待、序列与效果对象。
// 参数布局全部按 Rust render/scene.rs 各 handle_* 的 argument 顺序。
package session

import (
	"fmt"
	"math"

	"kizuna/enginego/brand/cmvs/format"
)

// isSceneCmd 判断是否属于场景家族（等待类命令单独路由到 cmdWaitEffects）。
func (s *Session) isSceneCmd(cmd uint16) bool {
	switch cmd {
	case 0x224, 0x228, 0x22b, 0x233, 0x235, 0x2c7, 0x69, 0x271,
		0x58c, 0x58e, 0x592, 0x594:
		return false // 等待类
	}
	if cmd >= 0x20 && cmd <= 0x4f {
		return true
	}
	switch cmd {
	case 0x50, 0x56, 0x58, 0x59, 0x5a, 0x5b, 0x5c, 0x5d, 0x5e, 0x5f, 0x60, 0x61, 0x62, 0x63, 0x64, 0x65, 0x66, 0x67, 0x68, 0x6a, 0x6b, 0x6c, 0x6d, 0x6e, 0x7d, 0x9c,
		0x70, 0x71, 0x72, 0x73, 0x74, 0x75, 0x78, 0x126,
		0x220, 0x221, 0x222, 0x223,
		0x22a, 0x22d, 0x234, 0x237,
		0x250, 0x2cb,
		0x260, 0x261, 0x262, 0x263, 0x264,
		0x2c4, 0x2c5, 0x2c6,
		0x321, 0x322, 0x328, 0x329,
		0x270, 0x272, 0x273, 0x274:
		return true
	}
	if cmd >= 0x1e0 && cmd <= 0x1fd {
		return true
	}
	// CVNS 场景（幕布与图像缓冲/精灵的常用子集）。
	if cmd == 0x408 || cmd == 0x409 || cmd >= 0x40b && cmd <= 0x40d {
		return true
	}
	if cmd >= 0x450 && cmd <= 0x49d {
		return true
	}
	if cmd >= 0x588 && cmd <= 0x596 {
		return true
	}
	if cmd == 0x618 || cmd == 0x61c || cmd == 0x61e || cmd == 0x61f {
		return true
	}
	return false
}

// sceneObjArg 读对象槽并取对象（不存在时报错，与 Rust 一致）。
func (s *Session) sceneObjArg(c *callCtx, objSlot uint32) (*sceneObject, error) {
	o := s.scene.Object(objSlot)
	if o == nil {
		return nil, fmt.Errorf("cmvs: object slot %d does not exist", objSlot)
	}
	return o, nil
}

func (s *Session) cmdScene(c *callCtx) (bool, error) {
	cmd := c.cmd
	if cmd >= 0x400 {
		return s.cvnsSceneCommand(c)
	}
	switch {
	case cmd == 0x20 || cmd == 0x21:
		v, err := c.argI(1)
		if err != nil {
			return false, err
		}
		if v < 0 || v > 255 {
			return false, fmt.Errorf("cmvs: object slot outside 0..255")
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		if cmd == 0x20 {
			s.scene.Objects[uint8(v)] = newSceneObject()
		} else {
			delete(s.scene.Objects, uint8(v))
		}
		s.beatDirty()
		return false, nil
	case cmd == 0x2f:
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		s.scene.Objects = make(map[uint8]*sceneObject)
		s.beatDirty()
		return false, nil
	case cmd == 0x2cb:
		v, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		s.scene.ClearColor = v & 0x00ffffff
		s.beatDirty()
		return false, nil
	case cmd == 0x250:
		v, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		s.scene.ClearDepth = v != 0
		return false, nil
	case cmd == 0x30 || cmd == 0x32 || cmd == 0x35 || cmd == 0x38 || cmd == 0x3b || cmd == 0x3f:
		return s.cmdSceneImage(c)
	case cmd == 0x2c4:
		return s.cmdReplaceImage(c)
	case cmd == 0x2c5:
		v, err := c.argI(1)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		if o := s.scene.Object(uint32(v)); o != nil {
			o.Change = nil
			if o.Draw != nil {
				o.Draw.Words[21] = 256
			}
		}
		return false, nil
	case cmd == 0x2c6:
		v, err := c.argI(1)
		if err != nil {
			return false, err
		}
		o := s.scene.Objects[uint8(v)]
		active := o != nil && o.Change != nil
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0b(active)
		return false, nil
	case cmd >= 0x220 && cmd <= 0x223:
		return s.cmdFade(c)
	case cmd == 0x22a || cmd == 0x22d || cmd == 0x234 || cmd == 0x237:
		return s.cmdMaskTransition(c)
	case cmd == 0x328 || cmd == 0x329:
		return s.cmdObjectEffect(c)
	case cmd == 0x27 || cmd == 0x28:
		return s.cmdObjectQueryMove(c)
	case cmd == 0x26:
		return s.cmdObjectVisibility(c)
	case cmd == 0x2a:
		return s.cmdObjectLogicalSize(c)
	case cmd == 0x33:
		return s.cmdImageInfo(c)
	case cmd == 0x34:
		return s.cmdImagePixel(c)
	case cmd == 0x4e || cmd == 0x4f:
		return s.cmdLegacyScreenDraw(c)
	case cmd == 0x22 || cmd == 0x23 || cmd == 0x25 || cmd == 0x2d || cmd == 0x2e ||
		cmd == 0x40 || cmd == 0x42 || (cmd >= 0x43 && cmd <= 0x4c) || cmd == 0x50 ||
		(cmd >= 0x70 && cmd <= 0x75) || cmd == 0x321 || cmd == 0x322 || cmd == 0x78:
		return s.cmdObjectDraw(c)
	case cmd >= 0x1e0 && cmd <= 0x1fd:
		return s.cmdMotions(c)
	case cmd >= 0x56 && cmd <= 0x6e || cmd == 0x7d || cmd == 0x9c || cmd == 0x126 || (cmd >= 0x260 && cmd <= 0x274):
		return s.cmdCamera(c)
	}
	return false, fmt.Errorf("cmvs: unhandled scene command 0x%x", cmd)
}

// ---------------- 对象/子对象 ----------------

func (s *Session) cmdObjectVisibility(c *callCtx) (bool, error) {
	slotV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	child, err := c.argI(2)
	if err != nil {
		return false, err
	}
	shown, err := c.arg(3)
	if err != nil {
		return false, err
	}
	o := s.scene.Object(slotV)
	if o == nil {
		return false, fmt.Errorf("cmvs: visibility needs an existing object")
	}
	target := o.target(child, s.childSlotLimit())
	if target == nil {
		return false, fmt.Errorf("cmvs: visibility needs an existing child")
	}
	if _, err := c.finish(3); err != nil {
		return false, err
	}
	target.Shown = shown != 0
	s.beatDirty()
	return false, nil
}

func (s *Session) cmdObjectQueryMove(c *callCtx) (bool, error) {
	slotV, err := c.argI(1)
	if err != nil {
		return false, err
	}
	second, err := c.argI(2)
	if err != nil {
		return false, err
	}
	if c.cmd == 0x28 {
		// 移动槽位：源对象剪切到目标槽（同槽拒绝，与 Rust 一致）。
		if slotV < 0 || slotV > 255 || second < 0 || second > 255 {
			return false, fmt.Errorf("cmvs: object slot outside 0..255")
		}
		if slotV == second && s.scene.Objects[uint8(slotV)] != nil {
			return false, fmt.Errorf("cmvs: moving an object onto its own slot leaves a freed pointer")
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		delete(s.scene.Objects, uint8(slotV))
		if obj, ok := s.scene.Objects[uint8(second)]; ok {
			s.scene.Objects[uint8(slotV)] = obj
			delete(s.scene.Objects, uint8(second))
		}
		return false, nil
	}
	exists := false
	if slotV >= 0 && slotV <= 255 {
		if o, ok := s.scene.Objects[uint8(slotV)]; ok {
			if second < 0 {
				exists = true
			} else if second < s.childSlotLimit() {
				_, exists = o.Children[uint16(second)]
			}
		}
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	c.set0b(exists)
	return false, nil
}

func (s *Session) cmdObjectLogicalSize(c *callCtx) (bool, error) {
	slotV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	child, err := c.argI(2)
	if err != nil {
		return false, err
	}
	w, err := c.arg(3)
	if err != nil {
		return false, err
	}
	h, err := c.arg(4)
	if err != nil {
		return false, err
	}
	o := s.scene.Object(slotV)
	if o == nil {
		return false, fmt.Errorf("cmvs: object slot does not exist")
	}
	target := o.target(child, s.childSlotLimit())
	if target == nil {
		return false, fmt.Errorf("cmvs: child object does not exist")
	}
	if _, err := c.finish(4); err != nil {
		return false, err
	}
	target.LogicalSize = [2]uint32{w, h}
	return false, nil
}

func (s *Session) cmdImageInfo(c *callCtx) (bool, error) {
	slotV, err := c.argI(1)
	if err != nil {
		return false, err
	}
	if slotV < 0 || slotV > 255 || s.scene.Objects[uint8(slotV)] == nil {
		return false, fmt.Errorf("cmvs: image query needs an existing object")
	}
	o := s.scene.Objects[uint8(slotV)]
	has := o.Image != nil
	var w, h, alpha uint32
	if has {
		w, h = uint32(o.Image.W), uint32(o.Image.H)
		hasAlpha, known := o.Image.SourceAlpha()
		alpha = boolU32(hasAlpha || !known)
	}
	if _, err := c.finish(1); err != nil {
		return false, err
	}
	c.set0(boolU32(has))
	if has {
		c.setResult(1, w)
		c.setResult(2, h)
		c.setResult(3, alpha)
	}
	return false, nil
}

func (s *Session) cmdImagePixel(c *callCtx) (bool, error) {
	slotV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	child, err := c.argI(2)
	if err != nil {
		return false, err
	}
	x, err := c.argI(3)
	if err != nil {
		return false, err
	}
	y, err := c.argI(4)
	if err != nil {
		return false, err
	}
	o := s.scene.Object(slotV)
	if o == nil {
		return false, fmt.Errorf("cmvs: object slot does not exist")
	}
	target := o.target(child, s.childSlotLimit())
	if target == nil {
		return false, fmt.Errorf("cmvs: child object does not exist")
	}
	var px uint32
	if target.Image != nil && x >= 0 && y >= 0 && x < int32(target.Image.W) && y < int32(target.Image.H) {
		i := (int(y)*target.Image.W + int(x)) * 4
		// Rust 返回 BGRA dword（0x2034 说明）；系统整数通道是原始 dword，不转 RGBA。
		px = uint32(target.Image.RGBA[i+2]) | uint32(target.Image.RGBA[i+1])<<8 | uint32(target.Image.RGBA[i+0])<<16 | uint32(target.Image.RGBA[i+3])<<24
	}
	if _, err := c.finish(4); err != nil {
		return false, err
	}
	c.set0(px)
	return false, nil
}

// ---------------- draw state 设置家族 ----------------

func (s *Session) cmdObjectDraw(c *callCtx) (bool, error) {
	cmd := c.cmd
	var count int
	switch cmd {
	case 0x40:
		count = 1
	case 0x22, 0x23, 0x25, 0x2d, 0x2e, 0x42, 0x50, 0x78:
		count = 2
	case 0x43:
		count = 5
	case 0x44:
		count = 6
	case 0x45, 0x46, 0x49:
		count = 4
	case 0x47, 0x48, 0x4a, 0x4b, 0x4c, 0x70, 0x71, 0x72, 0x73, 0x74, 0x75, 0x321, 0x322:
		count = 3
	default:
		count = 2
	}
	a, err := c.args(count)
	if err != nil {
		return false, err
	}
	slotV := int32(a[0])
	if slotV < 0 || slotV > 255 {
		return false, fmt.Errorf("cmvs: object slot outside 0..255")
	}
	parent := s.scene.Objects[uint8(slotV)]
	if parent == nil {
		return false, fmt.Errorf("cmvs: object slot does not exist")
	}
	// 清除指令可重复执行。脚本退出菜单时也会清除未使用的子槽。
	if cmd == 0x23 {
		if _, err := c.finish(count); err != nil {
			return false, err
		}
		if a[1] < uint32(s.childSlotLimit()) && parent.Children[uint16(a[1])] != nil {
			delete(parent.Children, uint16(a[1]))
			s.beatDirty()
		}
		return false, nil
	}
	// 创建子对象对超限槽位是静默忽略（部分构建），不让整条脚本死在这里。
	if cmd == 0x22 && a[1] >= uint32(s.childSlotLimit()) {
		if _, err := c.finish(count); err != nil {
			return false, err
		}
		return false, nil
	}
	var childID *uint16
	if count >= 2 && cmd != 0x40 {
		cv := int32(a[1])
		if cv >= 0 {
			if cv >= s.childSlotLimit() {
				return false, fmt.Errorf("cmvs: child slot outside this build's table")
			}
			id := uint16(cv)
			childID = &id
		}
	}
	// 非创建命令需要目标已存在（create draw 除外）。
	if cmd != 0x22 && cmd != 0x40 && cmd != 0x50 {
		if childID != nil {
			if parent.Children[*childID] == nil {
				return false, fmt.Errorf("cmvs: child object does not exist")
			}
		}
	}
	if (cmd == 0x78 || cmd >= 0x42 && cmd <= 0x4c || cmd >= 0x70 && cmd <= 0x75 || cmd == 0x321 || cmd == 0x322) && cmd != 0x42 {
		tgt := parent
		if childID != nil {
			tgt = parent.Children[*childID]
		}
		if tgt != nil && tgt.Draw == nil {
			return false, fmt.Errorf("cmvs: object has no draw state")
		}
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	target := parent
	if childID != nil {
		target = parent.Children[*childID]
	}
	switch cmd {
	case 0x22:
		if childID == nil {
			return false, fmt.Errorf("cmvs: child slot outside this build's table")
		}
		ch := newSceneObject()
		if parent.Draw != nil {
			ch.Flags = 0x7fffffff
		}
		parent.Children[*childID] = ch
		parent.Flags |= 0x80000000
	case 0x25:
		if target != nil {
			target.Flags &^= 2
		}
	case 0x2d:
		if target != nil {
			target.Flags |= 2
		}
	case 0x2e:
		if target != nil {
			target.Flags &^= 0x100
		}
	case 0x40, 0x50:
		if target == nil || cmd == 0x50 && childID == nil {
			return false, fmt.Errorf("cmvs: child object does not exist")
		}
		target.Draw = newDrawState()
	case 0x42:
		if target != nil && target.Draw != nil {
			target.Draw.Words[0] = 2
		}
	case 0x43:
		d := target.Draw
		d.Words[2], d.Words[3] = 0, 0
		d.Words[4], d.Words[5] = a[2], a[3]
		d.Words[14] = a[4] | 0xff000000
	case 0x44:
		source := [4]uint32{a[2], a[3], a[4], a[5]}
		if target.Draw.sourceRect() != source {
			target.Draw.setSourceRect(source)
			s.dirty = true
		}
		return false, nil
	case 0x45:
		// A stationary scrollbar still writes its current position every tick.
		position := [2]uint32{a[2], a[3]}
		if target.Draw.positionRaw() != position {
			target.Draw.setPositionRaw(position)
			s.dirty = true
		}
		return false, nil
	case 0x46:
		target.Draw.Words[6], target.Draw.Words[7] = a[2], a[3]
	case 0x47:
		target.Draw.Words[10] = a[2]
	case 0x48:
		target.Draw.setOpacity(a[2])
	case 0x49:
		target.Draw.Words[18], target.Draw.Words[19] = a[2], a[3]
	case 0x4a:
		rot := int32(a[2])
		abs := rot
		if abs < 0 {
			abs = -abs
		}
		target.Draw.Words[20] = uint32((abs % 360) * 100)
	case 0x4b:
		if a[2] <= 3 {
			target.Draw.Words[1] = a[2]
		}
	case 0x4c:
		if a[2] != 0 {
			target.Draw.Words[0] = 3
		} else {
			target.Draw.Words[0] = 2
		}
	case 0x321:
		target.Draw.TextureMode = a[2]
	case 0x322:
		target.Draw.TextureSubtract = boolU32(a[2] != 0)
	case 0x70:
		target.Draw.Words[15] = a[2]
	case 0x71:
		target.Draw.Words[16] = a[2]
	case 0x72, 0x73, 0x74:
		target.Draw.Words[11+cmd-0x72] = a[2]
	case 0x75:
		target.Draw.DepthBias = a[2]
	case 0x78:
		// 结果槽 8..10 保留原始浮点位。
		for i, bits := range target.Draw.Words[11:14] {
			if err := c.m.State.SetSystemFloatBits(uint32(i+8), bits); err != nil {
				return false, err
			}
		}
		return false, nil
	}
	s.beatDirty()
	return false, nil
}

func (s *Session) cmdLegacyScreenDraw(c *callCtx) (bool, error) {
	count := 2
	if c.cmd == 0x4e {
		count = 3
	}
	args, err := c.args(count)
	if err != nil {
		return false, err
	}
	parent := s.scene.Object(args[0])
	if parent == nil {
		return false, fmt.Errorf("cmvs: legacy draw command requires an existing object")
	}
	target := parent.target(int32(args[1]), 256)
	if target == nil || target.Draw == nil {
		return false, fmt.Errorf("cmvs: legacy draw command requires an existing draw state")
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	if c.cmd == 0x4e {
		target.Draw.Words[0] = boolU32(args[2] != 0)
		return false, nil
	}
	return s.windowDrawResults(c, target.Draw)
}

// ---------------- 图像加载家族 ----------------

func (s *Session) cmdSceneImage(c *callCtx) (bool, error) {
	cmd := c.cmd
	if cmd == 0x3f {
		// cache next read：不加载也不清理参数（完成时不弹栈）。
		return c.finish(0)
	}
	slotV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	nameIdx := 2
	if cmd == 0x38 {
		nameIdx = 3
	}
	nameRaw, err := c.arg(nameIdx)
	if err != nil {
		return false, err
	}
	obj := s.scene.Object(slotV)
	if obj == nil {
		return false, fmt.Errorf("cmvs: image load needs an existing object")
	}
	var child *sceneObject
	if cmd == 0x38 {
		childV, err := c.argI(2)
		if err != nil {
			return false, err
		}
		if childV < 0 || childV >= s.childSlotLimit() {
			return false, fmt.Errorf("cmvs: image load needs an existing child")
		}
		child = obj.Children[uint16(childV)]
		if child == nil {
			return false, fmt.Errorf("cmvs: image load needs an existing child")
		}
		_ = child
	}
	name, err := c.m.ResolveString(nameRaw)
	if err != nil {
		return false, err
	}
	if len(name) >= 64 {
		return false, fmt.Errorf("cmvs: image name exceeds the original 64-byte buffers")
	}
	pops := 2
	if cmd == 0x38 || cmd == 0x32 {
		pops = 3
	}
	if cmd == 0x35 {
		f1, err := c.arg(3)
		if err != nil {
			return false, err
		}
		f2, err := c.arg(4)
		if err != nil {
			return false, err
		}
		if f1 != 0 || f2 != 0 {
			return false, fmt.Errorf("cmvs: second texture nonzero load flags are not verified")
		}
		pops = 4
	}
	var filter *[3]uint32
	if cmd == 0x3b {
		args, err := c.args(5)
		if err != nil {
			return false, err
		}
		if !s.supportsLiveImageFilter(args[2]) {
			return false, fmt.Errorf("cmvs: image filter mode %d is unavailable for this build", args[2])
		}
		filter = &[3]uint32{args[2], args[3], args[4]}
		pops = 5
	}
	img, found, lerr := s.loadImage(name)
	if lerr != nil {
		return false, lerr
	}
	if img != nil && filter != nil {
		filtered := format.ObjectImage{Pixels: *img}
		if err := filtered.ApplyFilter(*filter); err != nil {
			return false, err
		}
		img = &filtered.Pixels
	}
	if _, err := c.finish(pops); err != nil {
		return false, err
	}
	loaded := found && img != nil
	c.set0b(loaded)
	target := obj
	if child != nil {
		target = child
	}
	if cmd == 0x35 {
		target.Secondary = img
		target.SecondaryName = nil
		if loaded {
			target.SecondaryName = append([]byte(nil), name...)
		}
	} else {
		target.Image, target.ImageName, target.ImageFilter = img, nil, filter
		if loaded {
			target.ImageName = append([]byte{}, name...)
		}
	}
	s.beatDirty()
	return false, nil
}

func (s *Session) supportsLiveImageFilter(mode uint32) bool {
	if mode == 1 && s.profile != nil {
		build, _ := s.profile.InspectedBuild()
		switch build {
		case InspectedCmvs20071117, InspectedCmvs20090815, InspectedCmvs20100314:
			return true
		}
		return false
	}
	switch mode {
	case 2, 17, 256, 512:
		return true
	}
	return false
}

func (s *Session) cmdReplaceImage(c *callCtx) (bool, error) {
	a, err := c.args(4)
	if err != nil {
		return false, err
	}
	name, err := c.m.ResolveString(a[1])
	if err != nil {
		return false, err
	}
	slotV := int32(a[0])
	if slotV < 0 || slotV > 255 {
		return false, fmt.Errorf("cmvs: replacement slot outside 0..255")
	}
	obj := s.scene.Objects[uint8(slotV)]
	if obj == nil {
		if _, err := c.finish(4); err != nil {
			return false, err
		}
		c.set0(0)
		return false, nil
	}
	if a[3] != 0 {
		var legacy bool
		if s.profile != nil {
			build, ok := s.profile.InspectedBuild()
			legacy = ok && build == InspectedCmvs20070119
		}
		if !legacy {
			return false, fmt.Errorf("cmvs: replacement image manager is unavailable for this build")
		}
	}
	img, _, err := s.loadImage(name)
	if err != nil {
		return false, err
	}
	prepared, err := sceneChgPrepare(obj, img, a[2])
	if err != nil {
		return false, err
	}
	if _, err := c.finish(4); err != nil {
		return false, err
	}
	c.set0(1)
	sceneChgCommit(obj, prepared)
	obj.ImageName = append([]byte(nil), name...)
	s.beatDirty()
	return false, nil
}

func (s *Session) cmdFade(c *callCtx) (bool, error) {
	switch c.cmd {
	case 0x220:
		a, err := c.args(4)
		if err != nil {
			return false, err
		}
		if a[0] > 1 {
			return false, fmt.Errorf("cmvs: unsupported fade direction (expected 0 or 1)")
		}
		if _, err := c.finish(4); err != nil {
			return false, err
		}
		op := int32(0)
		if a[0] == 1 {
			op = 255
		}
		s.scene.Fade = &fadeState{Direction: a[0], Color: a[1], Duration: a[2], Order: int32(a[3]), Opacity: op}
		c.set0(1)
		return false, nil
	case 0x221:
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		s.scene.Fade = nil
		return false, nil
	case 0x222:
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		if s.scene.Fade != nil && s.scene.Fade.finish() {
			s.scene.Fade = nil
		}
		return false, nil
	case 0x223:
		rem := uint32(^uint32(0))
		if s.scene.Fade != nil {
			rem = s.scene.Fade.remaining()
		}
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(rem)
		return false, nil
	}
	return false, fmt.Errorf("cmvs: unhandled fade command 0x%x", c.cmd)
}

func (s *Session) cmdMaskTransition(c *callCtx) (bool, error) {
	state, other := &s.scene.Mask, s.scene.SecondMask
	if c.cmd >= 0x234 {
		state, other = &s.scene.SecondMask, s.scene.Mask
	}
	if c.cmd == 0x22d || c.cmd == 0x237 {
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		maskFinish(s.scene, *state)
		*state = nil
		s.beatDirty()
		return false, nil
	}
	a, err := c.args(5)
	if err != nil {
		return false, err
	}
	if a[1] > 255 || s.scene.Object(a[1]) == nil {
		return false, fmt.Errorf("cmvs: mask target object is missing")
	}
	slot := uint8(a[1])
	if other != nil && other.Slot == slot {
		return false, fmt.Errorf("cmvs: object already has a mask transition")
	}
	if c.cmd == 0x234 && *state != nil && (*state).Slot != slot && s.scene.Objects[(*state).Slot] != nil {
		return false, fmt.Errorf("cmvs: secondary mask would leave the previous object shaded")
	}
	name, err := c.m.ResolveString(a[0])
	if err != nil {
		return false, err
	}
	img, found, err := s.loadImage(name)
	if err != nil {
		return false, err
	}
	if !found {
		return false, fmt.Errorf("cmvs: mask image %q did not decode", name)
	}
	if _, err := c.finish(5); err != nil {
		return false, err
	}
	*state = &maskState{Put: a[4] != 0, Slot: slot, Ramp: a[2] - a[3], Width: a[3], Mask: img, Name: append([]byte(nil), name...), active: true, remaining: a[2]}
	c.set0(1)
	s.beatDirty()
	return false, nil
}

func (s *Session) cmdObjectEffect(c *callCtx) (bool, error) {
	count := 10
	if c.cmd == 0x329 {
		count = 1
	}
	args, err := c.args(count)
	if err != nil {
		return false, err
	}
	object := s.scene.Object(args[0])
	if object == nil {
		return false, fmt.Errorf("cmvs: effect needs an existing object in slots 0..255")
	}
	if c.cmd == 0x329 {
		if _, err := c.finish(count); err != nil {
			return false, err
		}
		if object.SpecialEffect != nil {
			object.SpecialEffect.reset()
		}
		return false, nil
	}
	if object.Draw == nil {
		return false, fmt.Errorf("cmvs: effect needs a draw state")
	}
	var parameters [9]uint32
	copy(parameters[:], args[1:])
	effect, err := objectEffectCreate(object.Draw, object.LogicalSize, parameters)
	if err != nil {
		return false, err
	}
	if err := effect.appendPrevious(object.SpecialEffect); err != nil {
		return false, err
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	object.SpecialEffect = effect
	return false, nil
}

func (s *Session) cmdMotions(c *callCtx) (bool, error) {
	args, err := c.args(2)
	if err != nil {
		return false, err
	}
	object := s.scene.Object(args[0])
	if object == nil {
		return false, fmt.Errorf("cmvs: object slot %d does not exist", args[0])
	}
	target := object.target(int32(args[1]), s.childSlotLimit())
	if target == nil {
		return false, fmt.Errorf("cmvs: motion 0x%x child %d of object %d does not exist", c.cmd+0x2000, args[1], args[0])
	}
	return s.applyDrawMotion(c, c.cmd, target.Draw)
}

// 窗口与场景沿用同一份原生参数布局。两者只在目标查找和命令偏移上有区别。
func (s *Session) applyDrawMotion(c *callCtx, command uint16, draw *drawState) (bool, error) {
	if draw == nil {
		return false, fmt.Errorf("cmvs: motion target has no draw state")
	}
	if command >= 0x1ef && command <= 0x1f3 {
		return applyFrameMotion(c, command, draw)
	}

	var track **scalarTrack
	var words []uint32
	var first uint16
	var baseCount, keyLimit int
	switch {
	case command <= 0x1e4:
		track, words, first, baseCount, keyLimit = &draw.scaleTrack, draw.Words[18:20], 0x1e0, 2, 8
	case command <= 0x1e9:
		track, words, first, baseCount, keyLimit = &draw.rotTrack, draw.Words[20:21], 0x1e5, 1, 8
	case command <= 0x1ee:
		track, words, first, baseCount, keyLimit = &draw.opacityTrack, draw.Words[17:18], 0x1ea, 1, 8
	case command <= 0x1f8:
		track, words, first, keyLimit = &draw.posTrack, draw.Words[8:10], 0x1f4, 16
	default:
		track, words, first, keyLimit = &draw.worldTrack, draw.Words[11:14], 0x1f9, 8
	}
	action := command - first
	count := [...]int{2 + baseCount, 6 + len(words), 3, 2, 2}[action]
	args, err := c.args(count)
	if err != nil {
		return false, err
	}
	active := *track
	legacy2007 := false
	if s.profile != nil {
		build, _ := s.profile.InspectedBuild()
		legacy2007 = build == InspectedCmvs20070119
	}
	if active != nil || first == 0x1e5 || first == 0x1ea {
		if (action == 1 || action == 2) && args[2] >= uint32(keyLimit) ||
			action == 1 && int32(args[3]) >= int32(keyLimit) {
			return false, fmt.Errorf("cmvs: motion 0x%x key outside 0..%d", command+0x2000, keyLimit-1)
		}
	}
	if action == 1 {
		mode, duration := args[4], args[5]
		valid := true
		switch first {
		case 0x1e0:
			valid = active == nil || motionScaleSupported(mode)
		case 0x1e5:
			valid = (motionRotationSupported(mode) || legacy2007 && byte(mode) == 0xff) && (byte(mode) != 0x80 || duration != 0)
		case 0x1f4:
			valid = active == nil || motionPositionSupported(mode) && duration <= math.MaxInt32
		case 0x1f9:
			switch {
			case active == nil:
			case active.legacy:
				valid = byte(mode) == 0 || byte(mode) == 1 || byte(mode) == 0x10
			default:
				valid = motionWorldSupported(mode)
				if s.profile != nil && s.profile.UsesLegacySineModes() {
					valid = valid || byte(mode) == 0x20 || byte(mode) == 0x21 || byte(mode) == 0x30 || byte(mode) == 0x40
				}
			}
		}
		if !valid {
			return false, fmt.Errorf("cmvs: motion 0x%x does not support mode 0x%x or duration %d", command+0x2000, mode, duration)
		}
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	switch action {
	case 0:
		base := args[2:]
		normalizeMotionWords(first, base)
		*track = newScalarTrack(base)
		switch first {
		case 0x1e0:
			copy(draw.scaleBase[:], base)
		case 0x1e5:
			draw.rotBase = base[0]
			(*track).cur = 0
		case 0x1ea:
			draw.opacityBase = base[0]
			(*track).cur = 0
		case 0x1f9:
			(*track).legacy = legacy2007
		}
	case 1:
		if active != nil {
			values := args[6:]
			normalizeMotionWords(first, values)
			active.setKey(int(args[2]), int32(args[3]), args[4], args[5], values)
		}
	case 2:
		if active != nil {
			if first == 0x1f4 || first == 0x1f9 {
				active.Base = append(active.Base[:0], words...)
				normalizeMotionWords(first, active.Base)
				if first == 0x1f4 {
					copy(draw.posBase[:], active.Base)
				} else {
					copy(draw.worldBase[:], active.Base)
				}
			}
			active.start(int(args[2]))
		}
	case 3:
		if active != nil && active.playing {
			key, _ := active.key()
			clear(words)
			copy(words, key.Values)
		}
		*track = nil
	case 4:
		result := uint32(math.MaxUint32)
		if active != nil {
			result = motionKeyResult(active.playing, active.cur)
		}
		c.set0(result)
	}
	return false, nil
}

func normalizeMotionWords(first uint16, words []uint32) {
	for i, word := range words {
		value := int32(word)
		switch first {
		case 0x1e5:
			words[i] = uint32(value % 360 * 100)
		case 0x1ea:
			if value < 0 {
				value = -value
			}
			words[i] = uint32(value % 256)
		case 0x1f4:
			words[i] = uint32(int32(int16(word)))
		}
	}
}

func motionKeyResult(playing bool, current int) uint32 {
	if playing {
		return uint32(current)
	}
	return math.MaxUint32 - 1
}

func applyFrameMotion(c *callCtx, command uint16, draw *drawState) (bool, error) {
	count := [...]int{2, 11, 3, 2, 2}[command-0x1ef]
	args, err := c.args(count)
	if err != nil {
		return false, err
	}
	animation := draw.frameAnim
	if animation != nil &&
		((command == 0x1f0 || command == 0x1f1) && args[2] >= uint32(len(animation.frames)) ||
			command == 0x1f0 && int32(args[3]) >= int32(len(animation.frames))) {
		return false, fmt.Errorf("cmvs: animation key outside 0..63")
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	switch command {
	case 0x1ef:
		draw.frameAnim = &frameAnim{}
	case 0x1f0:
		if animation != nil {
			key := frameAnimKey{Next: int32(args[3]), Duration: args[4]}
			for i := range key.Words {
				key.Words[i] = int16(args[5+i])
			}
			animation.frames[args[2]] = key
		}
	case 0x1f1:
		if animation != nil {
			animation.start(int(args[2]), &draw.Words)
		}
	case 0x1f2:
		animation.stop(&draw.Words)
		draw.frameAnim = nil
	case 0x1f3:
		result := uint32(math.MaxUint32)
		if animation != nil {
			result = motionKeyResult(animation.playing, animation.cur)
		}
		c.set0(result)
	}
	return false, nil
}

// ---------------- 相机 ----------------

func (s *Session) cmdCamera(c *callCtx) (bool, error) {
	cmd := c.cmd
	if cmd == 0x126 {
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.setResult(1, uint32(s.screenW))
		c.setResult(2, uint32(s.screenH))
		return false, nil
	}
	if cmd >= 0x260 && cmd <= 0x274 {
		return s.deviceCameraCommand(c)
	}
	cam := &s.scene.Cameras[0]
	if cmd == 0x56 {
		a, err := c.args(7)
		if err != nil {
			return false, err
		}
		if a[0] > 1 {
			return false, fmt.Errorf("cmvs: camera index outside 0..1")
		}
		point := camProject(&s.scene.Cameras[a[0]], a[1], [3]float32{math.Float32frombits(a[2]), math.Float32frombits(a[3]), math.Float32frombits(a[4])}, math.Float32frombits(a[5]), math.Float32frombits(a[6]))
		if _, err := c.finish(7); err != nil {
			return false, err
		}
		for i, value := range point {
			c.setResult(i+1, uint32(srTruncate(value)))
		}
		return false, nil
	}
	if cmd == 0x6a {
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0b(cam.words[camWordMoving] != 0)
		return false, nil
	}
	if cmd >= 0x6b && cmd <= 0x6e || cmd == 0x7d {
		axes := []int{1}
		switch cmd {
		case 0x6b:
			axes = []int{0, 2}
		case 0x6c, 0x7d:
			axes = []int{0, 1, 2}
		case 0x6e:
			axes = []int{0}
		}
		count := len(axes) + 2
		start := 1
		maxMode := uint32(1)
		if cmd == 0x7d {
			count = 7
			start = 2
			maxMode = 2
		}
		a, err := c.args(count)
		if err != nil {
			return false, err
		}
		if a[0] > maxMode {
			return false, fmt.Errorf("cmvs: invalid camera interpolation mode")
		}
		var target [3]uint32
		copy(target[:], cam.words[1:4])
		for i, axis := range axes {
			target[axis] = math.Float32bits(camHundredths(math.Float32frombits(a[start+i])))
		}
		if _, err := c.finish(count); err != nil {
			return false, err
		}
		camCommitMove(cam, target, a[0], a[count-1])
		if cmd == 0x7d {
			cam.words[22] |= camMoveRoll | a[0]<<24
			if a[1] != 0 {
				cam.words[22] |= 1 << 26
			}
			cam.words[28] = math.Float32bits(camHundredths(math.Float32frombits(a[5])))
		}
		return false, nil
	}
	// 带相机索引的设置命令族（0x58..0x67 与 0x60..0x65 无索引版）。
	indexed := !(cmd >= 0x60 && cmd <= 0x65) && cmd != 0x68
	values := 1
	switch cmd {
	case 0x58, 0x5a, 0x60, 0x62:
		values = 3
	case 0x59, 0x5d, 0x61, 0x65, 0x67:
		values = 2
	}
	count := values
	if indexed {
		count++
	}
	a, err := c.args(count)
	if err != nil {
		return false, err
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	if cmd == 0x68 {
		camStopMove(&s.scene.Cameras[0], a[0] != 0)
		return false, nil
	}
	camIdx := 0
	vals := a
	if indexed {
		if a[0] > 1 {
			return false, fmt.Errorf("cmvs: camera index outside 0..1")
		}
		camIdx = int(a[0])
		vals = a[1:]
	}
	cam = &s.scene.Cameras[camIdx]
	f := func(i int) float32 {
		if i >= len(vals) {
			return 0
		}
		return math.Float32frombits(vals[i])
	}
	switch cmd {
	case 0x58, 0x60:
		camSetFloat(cam, 7, f(0))
		camSetFloat(cam, 8, f(1))
		camSetFloat(cam, 6, f(2))
	case 0x59, 0x61:
		camSetFloat(cam, 9, f(0))
		camSetFloat(cam, 10, f(1))
		camSetFloat(cam, 15, f(0)*0.5)
		camSetFloat(cam, 16, f(1)*0.5)
	case 0x5a, 0x62:
		for i := 0; i < 3 && i < len(vals); i++ {
			camSetFloat(cam, 1+i, camHundredths(f(i)))
		}
	case 0x5b, 0x63:
		centi := int32(f(0) * 100)
		if centi < 0 {
			centi = -centi
		}
		camSetFloat(cam, 14, float32(centi%36000)/100)
	case 0x5c, 0x64:
		camSetFloat(cam, 11, f(0))
	case 0x5d, 0x65:
		camSetFloat(cam, 15, f(0))
		camSetFloat(cam, 16, f(1))
	case 0x5e:
		cam.words[37] = vals[0]
	case 0x9c:
		cam.words[38] = vals[0]
	case 0x5f:
		cam.words[0] = vals[0]
	case 0x66:
		cam.words[39] = vals[0]
	case 0x67:
		camSetFloat(cam, 17, f(0))
		camSetFloat(cam, 18, f(1))
	}
	return false, nil
}

// ---------------- 地震/条纹 ----------------

func (s *Session) cmdQuakeStrip(c *callCtx) (bool, error) {
	switch c.cmd {
	case 0x20c:
		paused := s.scene.Quake != nil && s.scene.Quake.Paused
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0b(paused)
		return false, nil
	case 0x225:
		a, err := c.args(4)
		if err != nil {
			return false, err
		}
		if (a[0]&0xf00) == 0 && (a[0]&0xf0) == 0x20 {
			return false, fmt.Errorf("cmvs: random quake shares the unmodeled CRT rand state")
		}
		if _, err := c.finish(4); err != nil {
			return false, err
		}
		s.scene.Quake = &quakeState{Mode: a[0], Amplitude: int32(a[1]), Period: a[2], Count: a[3]}
		return false, nil
	case 0x226:
		left := uint32(^uint32(0))
		if s.scene.Quake != nil && s.scene.Quake.Count != ^uint32(0) {
			left = s.scene.Quake.Count - s.scene.Quake.Steps
		}
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(left)
		return false, nil
	case 0x227:
		pause, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		if s.scene.Quake != nil {
			s.scene.Quake.Paused = pause != 0
		}
		return false, nil
	case 0x229:
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		s.scene.Quake = nil
		return false, nil
	case 0x22f:
		a, err := c.args(5)
		if err != nil {
			return false, err
		}
		strip, err := stripWipeNew([5]uint32(a), [2]uint32{uint32(s.screenW), uint32(s.screenH)})
		if err != nil {
			return false, err
		}
		if _, err := c.finish(5); err != nil {
			return false, err
		}
		s.scene.Strip = strip
		s.beatDirty()
		c.set0(1)
		return false, nil
	case 0x230:
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		if stripFinish(s.scene.Strip) {
			s.scene.Strip = nil
		}
		s.beatDirty()
		return false, nil
	case 0x231:
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		s.scene.Strip = nil
		return false, nil
	case 0x232:
		left := uint32(^uint32(0))
		if s.scene.Strip != nil {
			left = stripRemaining(s.scene.Strip)
		}
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(left)
		return false, nil
	}
	return false, fmt.Errorf("cmvs: unhandled quake/strip command 0x%x", c.cmd)
}

// ---------------- 等待家族 ----------------

func isWaitCmd(cmd uint16) bool {
	switch cmd {
	case 0x224, 0x228, 0x22b, 0x233, 0x235, 0x2c7, 0x69, 0x271, 0x58c, 0x58e, 0x592, 0x594, 0x2b2:
		return true
	}
	return false
}

func (s *Session) cmdWaitEffects(c *callCtx) (bool, error) {
	skipHeld := s.heldAct[actionSkipKey] || s.heldAct[actionShift] || s.flags.skip
	switch c.cmd {
	case 0x224:
		skippable, err := c.arg(1)
		if err != nil {
			return false, err
		}
		fade := s.scene.Fade
		if fade == nil || int32(fade.remaining()) < 0 {
			if _, err := c.finish(1); err != nil {
				return false, err
			}
			c.set0(0)
			return false, nil
		}
		immediate := !s.effectsOn || skipHeld
		released := s.releasedAct[actionLeft]
		if skippable != 0 && (immediate || released) {
			stop, err := c.done(0xc004)
			if err != nil {
				return false, err
			}
			if !immediate && released {
				s.pressedAct[actionLeft], s.releasedAct[actionLeft] = false, false
			}
			if fade.finish() {
				s.scene.Fade = nil
			}
			s.dirty = true
			c.set0(1)
			return stop, nil
		}
		c.set0(0)
		return c.yield()
	case 0x228:
		wait, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if s.scene.Quake == nil {
			if _, err := c.finish(1); err != nil {
				return false, err
			}
			c.set0(1)
			return false, nil
		}
		if wait != 0 {
			c.set0(0)
			return c.yield()
		}
		// A zero wait operand cancels immediately and removes the displayed offset.
		stop, err := c.done(0xc004)
		if err != nil {
			return false, err
		}
		s.scene.Quake = nil
		s.dirty = true
		c.set0(1)
		return stop, nil
	case 0x233: // wait strip
		skippable, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if int32(stripRemaining(s.scene.Strip)) < 0 {
			if _, err := c.finish(1); err != nil {
				return false, err
			}
			c.set0(0)
			return false, nil
		}
		if skippable != 0 && (!s.effectsOn || skipHeld || s.releasedAct[actionLeft]) {
			stop, err := c.done(0xc004)
			if err != nil {
				return false, err
			}
			if stripFinish(s.scene.Strip) {
				s.scene.Strip = nil
			}
			if s.effectsOn && !skipHeld {
				s.releasedAct[actionLeft] = false
			}
			c.set0(1)
			s.beatDirty()
			return stop, nil
		}
		c.set0(0)
		return c.yield()
	case 0x22b, 0x235:
		skippable, err := c.arg(1)
		if err != nil {
			return false, err
		}
		state := &s.scene.Mask
		if c.cmd == 0x235 {
			state = &s.scene.SecondMask
		}
		if *state == nil {
			if _, err := c.finish(1); err != nil {
				return false, err
			}
			c.set0(0)
			return false, nil
		}
		if skippable != 0 && (!s.effectsOn || skipHeld || s.releasedAct[actionLeft]) {
			stop, err := c.done(0xc004)
			if err != nil {
				return false, err
			}
			if s.effectsOn && !skipHeld {
				s.releasedAct[actionLeft] = false
			}
			maskFinish(s.scene, *state)
			*state = nil
			c.set0(1)
			s.beatDirty()
			return stop, nil
		}
		c.set0(0)
		return c.yield()
	case 0x2c7: // wait image change
		slotV, err := c.argI(1)
		if err != nil {
			return false, err
		}
		skippable, _ := c.arg(2)
		o := s.scene.Object(uint32(slotV))
		if o == nil {
			return false, fmt.Errorf("cmvs: replacement control needs an existing object")
		}
		if o.Change == nil {
			if _, err := c.finish(2); err != nil {
				return false, err
			}
			c.set0(0)
			return false, nil
		}
		if skippable != 0 && (!s.effectsOn || skipHeld || s.releasedAct[actionLeft]) {
			o.Change = nil
			if o.Draw != nil {
				o.Draw.Words[21] = 256
			}
			s.releasedAct[actionLeft] = false
			if _, err := c.done(0xc008); err != nil {
				return false, err
			}
			c.set0(1)
			return false, nil
		}
		return c.yield()
	case 0x69, 0x271:
		skippable, err := c.arg(1)
		if err != nil {
			return false, err
		}
		cam := &s.scene.Cameras[0]
		view := &s.effectView
		moving := cam.words[camWordMoving] != 0
		if c.cmd == 0x271 {
			moving = view.Motion != nil
		}
		if !moving {
			if _, err := c.finish(1); err != nil {
				return false, err
			}
			c.set0(0)
			return false, nil
		}
		if skippable != 0 && (!s.effectsOn || skipHeld || s.releasedAct[actionLeft]) {
			stop, err := c.done(0xc004)
			if err != nil {
				return false, err
			}
			if c.cmd == 0x69 {
				camStopMove(cam, true)
			} else {
				view.Motion.camFinish(&view.Words)
				view.Motion = nil
			}
			if s.effectsOn && !skipHeld {
				s.releasedAct[actionLeft] = false
			}
			s.beatDirty()
			c.set0(1)
			return stop, nil
		}
		c.set0(0)
		return c.yield()
	case 0x58c, 0x58e, 0x592, 0x594:
		return s.cvnsSceneCommand(c)
	}
	return false, fmt.Errorf("cmvs: unhandled wait command 0x%x", c.cmd)
}

// ---------------- 序列与效果对象 ----------------

type sequenceState struct {
	entries []seqEntry
	index   int
	playing bool
	elapsed uint32
}

type seqEntry struct {
	kind     int // 0=wait 1=camera 2=image 3=world snap 4=world
	duration uint32
	slot     uint32
	name     []byte
	vals     []uint32
}

func newSequenceState() *sequenceState { return &sequenceState{} }

// 命令参数及计时顺序对应 runtime/sequence.rs。只有 wait 条目消耗序列时间。
func (s *Session) cmdSequenceEffects(c *callCtx) (bool, error) {
	if s.seqState == nil {
		s.seqState = newSequenceState()
	}
	q := s.seqState
	n := 0
	switch c.cmd {
	case 0x286:
		n = 1
	case 0x287:
		n = 5
	case 0x288, 0x28b:
		n = 3
	case 0x289, 0x28a:
		n = 6
	}
	a, err := c.args(n)
	if err != nil {
		return false, err
	}
	var entry seqEntry
	switch c.cmd {
	case 0x286:
		entry = seqEntry{duration: a[0]}
	case 0x287:
		entry = seqEntry{kind: 1, duration: a[4], vals: a[:4]}
	case 0x288, 0x28b:
		name, err := c.m.ResolveString(a[1])
		if err != nil {
			return false, err
		}
		if len(name) >= 64 && len(q.entries) < 16 {
			return false, fmt.Errorf("cmvs: sequence image name exceeds 63 bytes")
		}
		entry = seqEntry{kind: 2, slot: a[0], name: append([]byte(nil), name...), duration: a[2]}
		if c.cmd == 0x28b {
			entry.kind = 5
		}
	case 0x289, 0x28a:
		entry = seqEntry{kind: 3, slot: a[0], duration: a[5], vals: a[1:5]}
		if c.cmd == 0x28a {
			entry.kind = 4
		}
	case 0x284:
		if err := s.runSequence(true); err != nil {
			return false, err
		}
	}
	if _, err := c.finish(n); err != nil {
		return false, err
	}
	switch c.cmd {
	case 0x280, 0x284:
		s.seqState = newSequenceState()
	case 0x281:
		v := ^uint32(0)
		if q.playing {
			v = uint32(q.index)
		}
		c.set0(v)
	case 0x282:
		if !q.playing && len(q.entries) > 0 {
			q.playing = true
			q.index = 0
			q.elapsed = 0
		}
	case 0x283:
		q.playing = false
	case 0x285:
		c.set0(uint32(len(q.entries)))
	default:
		if len(q.entries) < 16 {
			q.entries = append(q.entries, entry)
		}
	}
	return false, nil
}

func (s *Session) advanceSequence(delta uint32) error {
	if s.seqState == nil || !s.seqState.playing {
		return nil
	}
	s.seqState.elapsed += delta
	return s.runSequence(false)
}

func (s *Session) runSequence(finish bool) error {
	q := s.seqState
	if q == nil || !q.playing {
		return nil
	}
	for q.index < len(q.entries) {
		e := q.entries[q.index]
		switch e.kind {
		case 0:
			if !finish {
				if q.elapsed < e.duration {
					return nil
				}
				q.elapsed -= e.duration
			}
		case 1:
			cam := &s.scene.Cameras[0]
			var target [3]uint32
			for i := range target {
				target[i] = math.Float32bits(camHundredths(math.Float32frombits(e.vals[i+1])))
			}
			if finish || e.duration == 0 {
				for i, v := range target {
					camSetFloat(cam, i+1, math.Float32frombits(v))
				}
			} else {
				if e.vals[0] > 1 {
					return fmt.Errorf("cmvs: invalid sequence camera interpolation")
				}
				camCommitMove(cam, target, e.vals[0], e.duration)
			}
		case 2, 5:
			var object *sceneObject
			if e.kind == 2 {
				if e.slot > 255 {
					return fmt.Errorf("cmvs: replacement slot outside 0..255")
				}
				object = s.scene.Object(e.slot)
			} else if window := s.message.Windows[0]; window != nil && window.Object != nil && e.slot <= 65535 {
				object = window.Object.Children[uint16(e.slot)]
			}
			if object != nil {
				image, found, err := s.loadImage(e.name)
				if err != nil {
					return err
				}
				if !found {
					return fmt.Errorf("cmvs: sequence replacement image missing")
				}
				duration := e.duration
				if finish {
					duration = 0
				}
				prepared, err := sceneChgPrepare(object, image, duration)
				if err != nil {
					return err
				}
				sceneChgCommit(object, prepared)
				object.ImageName = append([]byte(nil), e.name...)
			}
		case 3, 4:
			if e.slot > 255 {
				return fmt.Errorf("cmvs: motion slot outside 0..255")
			}
			if object := s.scene.Object(e.slot); object != nil && !(finish && e.kind == 4) {
				d := object.Draw
				if d == nil {
					return fmt.Errorf("cmvs: motion target has no draw state")
				}
				if finish {
					d.worldTrack = nil
					copy(d.Words[11:14], e.vals[:3])
				} else {
					if !motionWorldSupported(e.vals[3]) {
						return fmt.Errorf("cmvs: unsupported world motion interpolation")
					}
					d.worldBase = d.worldPositionBits()
					d.worldTrack = newScalarTrack(d.worldBase[:])
					d.worldTrack.setKey(0, -1, e.vals[3], e.duration, e.vals[:3])
					d.worldTrack.start(0)
				}
			}
		}
		q.index++
		s.beatDirty()
	}
	q.playing = false
	return nil
}
