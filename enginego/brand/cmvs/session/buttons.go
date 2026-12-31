// 按钮组与列表组：照抄 Rust runtime/buttons.rs + buttons/list.rs 的记录模型与命中判定。
//
// 关键点：按钮没有"文本"，它们靠场景子对象的图像显示（hover/pressed 三态图切换由
// apply_images 写进子对象）。宿主的 Choices() 覆盖层对 CMVS 不适用（会画空白钮），
// 所以 Choices 恒为空，玩家点击直接以指针坐标进引擎，由 0x216/0x217/0x377 轮询命令判定。
package session

import (
	"fmt"

	"kizuna/enginego/core"
)

const (
	buttonGroups  = 6
	listGroups    = 8
	buttonLimit   = 1024
	nothingResult = 0xFFFFFFFF
	cancelledRes  = 0xFFFFFFFE
	decidedElse   = 0xFFFFFFF6
)

type buttonImage struct {
	Child  int32
	Crop   [4]int16
	Origin [2]int16
}

type buttonRec struct {
	ID      uint32
	Enabled bool
	Rect    [4]int32
	Links   [4]int32
	Images  [4]buttonImage
}

type buttonGroup struct {
	Object        int
	Buttons       []buttonRec
	Current       int // -1 无
	PressedVisual bool
	PressTarget   int // -1 无
	MergedStates  bool
	PointerSize   [2]int32
}

type listGroup struct {
	Object        int
	Buttons       []buttonRec
	Active        bool
	Current       int
	PressedVisual bool
	PressTarget   int
	KeepInput     bool
	DisableNav    bool
	HitArea       [4]int32
	HitPoint      [2]int32
	HasHitPoint   bool
}

type buttonState struct {
	Groups [buttonGroups]*buttonGroup
	Lists  [listGroups]*listGroup
	// chooseIndex/choosePending 是宿主 Choose() 落点（Flutter 的选择肢浮层在
	// 无文本按钮时不会出现，但键盘/手柄操作仍可能调 Choose，见 session.Choose）。
	chooseIndex   int32
	choosePending bool
}

func newButtonState() *buttonState {
	return &buttonState{}
}

func (b *buttonState) choicesLocked() []core.Choice { return nil }

func (b *buttonState) awaitingChoiceLocked() bool { return false }

// applyButtonImages 把按钮的某状态图写到组对象子槽上（Rust apply_images）。
// 图像记录的 child 是场景子对象槽位；crop/origin 写进该子对象的 draw。
func (s *Session) applyButtonImages(objectSlot int, images []buttonImage, show bool) error {
	obj := s.scene.Object(uint32(objectSlot))
	if obj == nil {
		return fmt.Errorf("cmvs: button group object does not exist")
	}
	changed := false
	limit := s.childSlotLimit()
	for _, im := range images {
		if im.Child < 0 || im.Child >= limit {
			continue
		}
		child := obj.Children[uint16(im.Child)]
		if child == nil {
			continue
		}
		if child.Draw == nil {
			child.Draw = newDrawState()
			changed = true
		}
		if show && !child.Shown {
			child.Shown = true
			changed = true
		}
		// Repeated hover polls may set the same crop on every VM frame.
		// Only invalidate the same surface when a draw word really changes.
		words := [6]uint32{
			uint32(uint16(im.Crop[0])), uint32(uint16(im.Crop[1])),
			uint32(uint16(im.Crop[2])), uint32(uint16(im.Crop[3])),
			uint32(uint16(im.Origin[0])), uint32(uint16(im.Origin[1])),
		}
		for i, word := range words {
			if child.Draw.Words[2+i] != word {
				child.Draw.Words[2+i] = word
				changed = true
			}
		}
	}
	if changed {
		s.beatDirty()
	}
	return nil
}

func isButtonCmd(cmd uint16) bool {
	switch cmd {
	case 0x87, 0x210, 0x211, 0x212, 0x213, 0x214, 0x215, 0x21b,
		0x370, 0x371, 0x372, 0x373, 0x374, 0x375, 0x376, 0x378, 0x379, 0x37c, 0x37d, 0x37e, 0x37f,
		0x216, 0x217, 0x21a, 0x377:
		return true
	}
	return false
}

func (s *Session) cmdButtons(c *callCtx) (bool, error) {
	cmd := c.cmd
	// 列表家族先走。
	if cmd >= 0x370 && cmd <= 0x37f || cmd == 0x377 {
		return s.cmdListButtons(c)
	}
	switch cmd {
	case 0x87:
		v, err := c.arg(1)
		if err != nil {
			return false, err
		}
		// merge button states 是组级行为，存在组上；还没有组时先记到会话位。
		s.buttonsMergedStates = v != 0
		for _, g := range s.buttons.Groups {
			if g != nil {
				g.MergedStates = v != 0
			}
		}
		return c.finish(1)
	case 0x216:
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		g := s.buttonGroupAt(slot)
		if g == nil {
			return false, fmt.Errorf("cmvs: button group slot is empty or outside 0..5")
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		result := uint32(nothingResult)
		if g.Current >= 0 && g.Current < len(g.Buttons) {
			result = g.Buttons[g.Current].ID
		}
		c.set0(result)
		return false, nil
	case 0x217:
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		g := s.buttonGroupAt(slot)
		if g == nil {
			return false, fmt.Errorf("cmvs: button group slot is empty or outside 0..5")
		}
		result := s.planButtonFrame(g, nil, [2]int32{})
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0(result)
		return false, nil
	case 0x21a:
		return s.cmdButtonSelect(c)
	case 0x210, 0x21b:
		return s.cmdButtonCreate(c)
	case 0x211:
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if slot >= buttonGroups {
			return false, fmt.Errorf("cmvs: button group slot outside 0..5")
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		s.buttons.Groups[slot] = nil
		return false, nil
	case 0x212:
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		id, err := c.arg(2)
		if err != nil {
			return false, err
		}
		g := s.buttonGroupAt(slot)
		if g == nil {
			return false, fmt.Errorf("cmvs: button group slot is empty")
		}
		if len(g.Buttons) >= buttonLimit {
			return false, fmt.Errorf("cmvs: button count exceeds research limit")
		}
		prev := int32(-1)
		if n := len(g.Buttons); n > 0 {
			g.Buttons[n-1].Links[1] = int32(id)
			prev = int32(g.Buttons[n-1].ID)
		}
		g.Buttons = append(g.Buttons, buttonRec{ID: id, Enabled: true, Links: [4]int32{prev, -1, -1, -1}})
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		c.set0(1)
		return false, nil
	case 0x213:
		a, err := c.args(6)
		if err != nil {
			return false, err
		}
		g := s.buttonGroupAt(a[0])
		if g == nil {
			return false, fmt.Errorf("cmvs: button group slot is empty")
		}
		if _, err := c.finish(6); err != nil {
			return false, err
		}
		if b := findButton(g, a[1]); b != nil {
			for i := 0; i < 4; i++ {
				b.Rect[i] = int32(a[2+i])
			}
		}
		return false, nil
	case 0x214:
		a, err := c.args(10)
		if err != nil {
			return false, err
		}
		g := s.buttonGroupAt(a[0])
		if g == nil {
			return false, fmt.Errorf("cmvs: button group slot is empty")
		}
		if _, err := c.finish(10); err != nil {
			return false, err
		}
		if b := findButton(g, a[1]); b != nil {
			im := buttonImage{Child: int32(a[3]), Crop: [4]int16{int16(a[4]), int16(a[5]), int16(a[6]), int16(a[7])}, Origin: [2]int16{int16(a[8]), int16(a[9])}}
			records := buttonImageRecords(g.MergedStates, a[2])
			for _, r := range records {
				b.Images[r] = im
			}
		}
		return false, nil
	case 0x215:
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		g := s.buttonGroupAt(slot)
		if g == nil {
			return false, fmt.Errorf("cmvs: button group slot is empty")
		}
		var images []buttonImage
		for _, b := range g.Buttons {
			st := 0
			if !b.Enabled {
				st = 3
			}
			images = append(images, b.Images[st])
		}
		if err := s.applyButtonImages(g.Object, images, true); err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		g.Current = -1
		return false, nil
	}
	return false, fmt.Errorf("cmvs: unhandled button command 0x%x", cmd)
}

func buttonImageRecords(merged bool, state uint32) []int {
	switch state {
	case 0:
		return []int{0}
	case 1:
		if merged {
			return []int{1, 2}
		}
		return []int{1}
	case 2:
		if merged {
			return []int{3}
		}
		return []int{2}
	case 3:
		if merged {
			return []int{}
		}
		return []int{3}
	}
	return nil
}

func findButton(g *buttonGroup, id uint32) *buttonRec {
	for i := range g.Buttons {
		if g.Buttons[i].ID == id {
			return &g.Buttons[i]
		}
	}
	return nil
}

func (s *Session) buttonGroupAt(slot uint32) *buttonGroup {
	if slot >= buttonGroups {
		return nil
	}
	return s.buttons.Groups[slot]
}

func (s *Session) cmdButtonCreate(c *callCtx) (bool, error) {
	count := 2
	if c.cmd == 0x21b {
		count = 4
	}
	args, err := c.args(count)
	if err != nil {
		return false, err
	}
	if args[0] >= buttonGroups {
		return false, fmt.Errorf("cmvs: button group slot outside 0..5")
	}
	if s.scene.Object(args[1]) == nil {
		return false, fmt.Errorf("cmvs: button group needs an existing scene object")
	}
	group := &buttonGroup{Object: int(args[1]), Current: -1, PressTarget: -1, MergedStates: s.buttonsMergedStates}
	if count == 4 {
		width, height := int32(args[2]), int32(args[3])
		if width <= 0 || height <= 0 {
			return false, fmt.Errorf("cmvs: button group pointer scale must be positive")
		}
		group.PointerSize = [2]int32{width, height}
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	s.buttons.Groups[args[0]] = group
	return false, nil
}

func (s *Session) buttonPointer(group *buttonGroup) (int32, int32) {
	x, y := s.pointerX, s.pointerY
	if group.PointerSize[0] > 0 && group.PointerSize[1] > 0 && s.screenW > 0 && s.screenH > 0 {
		x = x * group.PointerSize[0] / int32(s.screenW)
		y = y * group.PointerSize[1] / int32(s.screenH)
	}
	return x, y
}

func (s *Session) warpButtonPointer(group *buttonGroup, rect [4]int32) {
	x, y := rect[0]+rect[2]/2, rect[1]+rect[3]/2
	if group.PointerSize[0] > 0 && group.PointerSize[1] > 0 {
		x = x * int32(s.screenW) / group.PointerSize[0]
		y = y * int32(s.screenH) / group.PointerSize[1]
	}
	s.pointerX, s.pointerY, s.pointerMoved = x, y, true
}

func buttonContains(rect [4]int32, x, y int32) bool {
	return x >= rect[0] && y >= rect[1] && x < rect[0]+rect[2] && y < rect[1]+rect[3]
}

// cmdButtonSelect 处理 0x21a（select button 到指定 id 并可 warp 指针）。
func (s *Session) cmdButtonSelect(c *callCtx) (bool, error) {
	a, err := c.args(3)
	if err != nil {
		return false, err
	}
	g := s.buttonGroupAt(a[0])
	if g == nil {
		return false, fmt.Errorf("cmvs: button group slot is empty or outside 0..5")
	}
	target := -1
	for i, b := range g.Buttons {
		if b.ID == a[1] && b.Enabled {
			target = i
			break
		}
	}
	var images []buttonImage
	if target >= 0 {
		if g.Current >= 0 && g.Current != target {
			images = append(images, g.Buttons[g.Current].Images[0])
		}
		images = append(images, g.Buttons[target].Images[1])
		if a[2] != 0 {
			x, y := s.buttonPointer(g)
			if rect := g.Buttons[target].Rect; !buttonContains(rect, x, y) {
				s.warpButtonPointer(g, rect)
			}
		}
	}
	if len(images) > 0 {
		if err := s.applyButtonImages(g.Object, images, false); err != nil {
			return false, err
		}
	}
	if _, err := c.finish(3); err != nil {
		return false, err
	}
	if target >= 0 {
		g.Current = target
	}
	c.set0b(target >= 0)
	return false, nil
}

// planButtonFrame 是一帧按钮输入计划的核心（对应 Rust Frame::plan）：
// 处理键盘导航链接、指针命中、press/hover 视觉与结果。
func (s *Session) planButtonFrame(g *buttonGroup, list *listGroup, offset [2]int32) uint32 {
	buttons := g.Buttons
	findByLink := func(link int32) int {
		for i, b := range buttons {
			if int32(b.ID) == link {
				return i
			}
		}
		return -1
	}
	target := -1
	dragging := list != nil && s.gesture.get(4) == 1 && s.gesture.get(120) != 0
	navigate := list == nil || !list.DisableNav && !dragging
	if navigate && s.releasedAct[2] {
		s.releasedAct[2] = false
		if g.Current >= 0 && buttons[g.Current].Links[0] >= 0 {
			target = findByLink(buttons[g.Current].Links[0])
		} else {
			target = len(buttons) - 1
		}
	}
	if navigate && s.releasedAct[3] {
		s.releasedAct[3] = false
		if g.Current >= 0 && buttons[g.Current].Links[1] >= 0 {
			target = findByLink(buttons[g.Current].Links[1])
		} else if len(buttons) > 0 {
			target = 0
		}
	}
	if target >= 0 {
		rect := buttons[target].Rect
		rect[0] += offset[0]
		rect[1] += offset[1]
		s.warpButtonPointer(g, rect)
	}
	px, py := s.buttonPointer(g)
	inside := !dragging && (list == nil || buttonContains(list.HitArea, px, py))
	hit := [2]int32{-1, -1}
	if inside {
		// Hit rectangles are local to the scrolling object. Transform the pointer
		// once instead of copying and shifting every image and rectangle in the list.
		px, py = px-offset[0], py-offset[1]
		for i := range buttons {
			button := &buttons[i]
			if button.Enabled && buttonContains(button.Rect, px, py) {
				target = i
				hit = [2]int32{px - button.Rect[0], py - button.Rect[1]}
			}
		}
	}
	if list != nil {
		list.HitPoint, list.HasHitPoint = hit, true
	}
	var images []buttonImage
	if target != g.Current {
		if g.Current >= 0 && g.Current < len(buttons) {
			images = append(images, buttons[g.Current].Images[0])
		}
		if target >= 0 {
			images = append(images, buttons[target].Images[1])
		}
		g.PressedVisual = false
	}
	pressTarget := g.PressTarget
	if s.pressedAct[actionLeft] {
		pressTarget = target
	}
	result := uint32(nothingResult)
	if s.releasedAct[actionLeft] {
		if list == nil || !list.KeepInput {
			s.pressedAct[actionLeft], s.releasedAct[actionLeft] = false, false
		}
		if target >= 0 && pressTarget == target {
			result = buttons[target].ID
		} else {
			result = decidedElse
		}
	} else {
		if s.heldAct[actionLeft] {
			if !g.PressedVisual && target >= 0 {
				images = append(images, buttons[target].Images[2])
				g.PressedVisual = true
			}
		} else {
			pressTarget = -1
			if g.PressedVisual {
				if target >= 0 {
					images = append(images, buttons[target].Images[1])
				}
				g.PressedVisual = false
			}
		}
		if s.releasedAct[actionRight] {
			if list == nil || !list.KeepInput {
				s.pressedAct[actionRight], s.releasedAct[actionRight] = false, false
			}
			result = cancelledRes
		}
	}
	// 宿主 Choose() 落点：模拟点在第 index 个按钮上（供手柄/键盘操作）。
	if s.buttons.choosePending {
		s.buttons.choosePending = false
		idx := int(s.buttons.chooseIndex)
		if idx >= 0 && idx < len(buttons) && buttons[idx].Enabled {
			result = buttons[idx].ID
		}
	}
	if len(images) > 0 {
		_ = s.applyButtonImages(g.Object, images, false)
	}
	g.Current = target
	g.PressTarget = pressTarget
	return result
}

// ---------------- 列表组 ----------------

func (s *Session) cmdListButtons(c *callCtx) (bool, error) {
	cmd := c.cmd
	switch cmd {
	case 0x370: // create list group: (slot, object, ...screen?) 按 Rust 的 create 参数读前 2 个为槽/对象
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		if a[0] >= listGroups {
			return false, fmt.Errorf("cmvs: list group slot outside 0..7")
		}
		if s.scene.Object(a[1]) == nil {
			return false, fmt.Errorf("cmvs: auxiliary list object does not exist")
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		s.buttons.Lists[a[0]] = &listGroup{Object: int(a[1]), Current: -1, PressTarget: -1,
			Active: true, HitArea: [4]int32{0, 0, int32(s.screenW), int32(s.screenH)}}
		return false, nil
	case 0x371:
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		if slot < listGroups {
			s.buttons.Lists[slot] = nil
		}
		return false, nil
	case 0x377: // update list buttons: 轮询当前列表输入
		return s.cmdListInput(c)
	case 0x372, 0x373, 0x374, 0x375, 0x376, 0x378, 0x379, 0x37c, 0x37d, 0x37e, 0x37f:
		return s.cmdListSimple(c)
	}
	return false, fmt.Errorf("cmvs: unhandled list command 0x%x", cmd)
}

func (s *Session) cmdListInput(c *callCtx) (bool, error) {
	slot, err := c.arg(1)
	if err != nil {
		return false, err
	}
	if slot >= listGroups || s.buttons.Lists[slot] == nil {
		return false, fmt.Errorf("cmvs: auxiliary list group does not exist or outside 0..7")
	}
	g := s.buttons.Lists[slot]
	obj := s.scene.Object(uint32(g.Object))
	if obj == nil || obj.Draw == nil {
		return false, fmt.Errorf("cmvs: auxiliary list object has no draw state")
	}
	offset, ok := obj.Draw.screenOffset()
	if !ok {
		return false, fmt.Errorf("cmvs: auxiliary list hit testing needs screen coordinates")
	}
	view := &buttonGroup{Object: g.Object, Buttons: g.Buttons, Current: g.Current,
		PressTarget: g.PressTarget, PressedVisual: g.PressedVisual}
	result := s.planButtonFrame(view, g, offset)
	if _, err := c.finish(1); err != nil {
		return false, err
	}
	g.Current, g.PressTarget, g.PressedVisual = view.Current, view.PressTarget, view.PressedVisual
	c.set0(result)
	return false, nil
}

func (s *Session) cmdListSimple(c *callCtx) (bool, error) {
	cmd := c.cmd
	// 参数个数与 Rust handle_list 的 count 表一致（逐项核对过，见 buttons/list.rs）。
	var count int
	switch cmd {
	case 0x370, 0x372, 0x37c, 0x37e:
		count = 2
	case 0x373, 0x379:
		count = 6
	case 0x374:
		count = 10
	case 0x37d:
		count = 5
	default:
		count = 1
	}
	a, err := c.args(count)
	if err != nil {
		return false, err
	}
	slot := a[0]
	if slot >= listGroups {
		return false, fmt.Errorf("cmvs: list group slot outside 0..7")
	}
	g := s.buttons.Lists[slot]
	if cmd != 0x371 && g == nil {
		return false, fmt.Errorf("cmvs: auxiliary list group does not exist")
	}
	if cmd == 0x375 {
		var images []buttonImage
		for _, b := range g.Buttons {
			st := 0
			if !b.Enabled {
				st = 3
			}
			images = append(images, b.Images[st])
		}
		if len(images) > 0 {
			if err := s.applyButtonImages(g.Object, images, true); err != nil {
				return false, err
			}
		}
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	switch cmd {
	case 0x372:
		if len(g.Buttons) >= buttonLimit {
			return false, fmt.Errorf("cmvs: auxiliary list research limit exceeded")
		}
		prev := int32(-1)
		if n := len(g.Buttons); n > 0 {
			g.Buttons[n-1].Links[1] = int32(a[1])
			prev = int32(g.Buttons[n-1].ID)
			_ = prev
		}
		g.Buttons = append(g.Buttons, buttonRec{ID: a[1], Enabled: true, Links: [4]int32{prev, -1, -1, -1}})
		c.set0(1)
	case 0x373:
		for i := range g.Buttons {
			if g.Buttons[i].ID == a[1] {
				for k := 0; k < 4; k++ {
					g.Buttons[i].Rect[k] = int32(a[2+k])
				}
			}
		}
	case 0x379:
		for i := range g.Buttons {
			if g.Buttons[i].ID == a[1] {
				for k := 0; k < 4; k++ {
					g.Buttons[i].Links[k] = int32(a[2+k])
				}
			}
		}
	case 0x374:
		for i := range g.Buttons {
			if g.Buttons[i].ID == a[1] && a[2] < 4 {
				g.Buttons[i].Images[a[2]] = buttonImage{Child: int32(a[3]), Crop: [4]int16{int16(a[4]), int16(a[5]), int16(a[6]), int16(a[7])}, Origin: [2]int16{int16(a[8]), int16(a[9])}}
			}
		}
	case 0x375:
		g.Current = -1
	case 0x376:
		result := uint32(nothingResult)
		if g.Current >= 0 && g.Current < len(g.Buttons) {
			result = g.Buttons[g.Current].ID
		}
		c.set0(result)
	case 0x378:
		g.Active = false
	case 0x37c:
		g.KeepInput = a[1] != 0
	case 0x37d:
		for k := 0; k < 4; k++ {
			g.HitArea[k] = int32(a[1+k])
		}
	case 0x37e:
		g.DisableNav = a[1] != 0
	case 0x37f:
		// Rust 在未初始化 hit_point 时报错；这里按 -1/-1 回（宽容处理，脚本查到 -1 即未命中）。
		hx, hy := int32(-1), int32(-1)
		if g.HasHitPoint {
			hx, hy = g.HitPoint[0], g.HitPoint[1]
		}
		c.setResult(1, uint32(hx))
		c.setResult(2, uint32(hy))
	}
	return false, nil
}
