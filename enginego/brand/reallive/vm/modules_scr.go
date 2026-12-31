package vm

import (
	"fmt"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/gfx"
)

// Screen settings and the graphics stack (1:30) and backgrounds (1:40).

// scrCommand executes module 1:30.
func scrCommand(m *Machine, command *format.Command) (Next, error) {
	gfxState := m.Sys.Gfx
	switch command.Op.Opcode {
	case 0:
		gfxState.Stack = nil
	case 1:
		count, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		for i := int32(0); i < max(count, 0); i++ {
			gfxState.Stack = append(gfxState.Stack, "")
		}
	case 2:
		count, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		keep := len(gfxState.Stack) - int(max(count, 0))
		if keep < 0 {
			keep = 0
		}
		gfxState.Stack = gfxState.Stack[:keep]
	case 3:
		m.Store = int32(len(gfxState.Stack))
	case 4:
		length, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if int(max(length, 0)) < len(gfxState.Stack) {
			gfxState.Stack = gfxState.Stack[:max(length, 0)]
		}
	case 20:
		gfxState.DrawMode = gfx.DrawAuto
	case 21:
		gfxState.DrawMode = gfx.DrawSemiAuto
	case 22:
		gfxState.DrawMode = gfx.DrawManual
	// ModeToScreenSize(mode, width, height)
	case 30:
		mode, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		width, height := int32(640), int32(480)
		switch mode {
		case 1:
			width, height = 800, 600
		case 2:
			width, height = 1024, 768
		case 3:
			width, height = 1280, 960
		case 4:
			width, height = 1600, 1200
		}
		targetWidth, err := m.IntTargetParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		targetHeight, err := m.IntTargetParam(command, 2)
		if err != nil {
			return NextAdvance, err
		}
		if err := m.SetTarget(targetWidth, width); err != nil {
			return NextAdvance, err
		}
		if err := m.SetTarget(targetHeight, height); err != nil {
			return NextAdvance, err
		}
	// GetDCPixel(x, y, dc, r, g, b)
	case 31:
		x, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		y, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		dc, err := m.IntParam(command, 2)
		if err != nil {
			return NextAdvance, err
		}
		surface, err := gfxState.DC(dc)
		if err != nil {
			return NextAdvance, err
		}
		pixel := surface.Pixel(x, y)
		for i := 0; i < 3; i++ {
			target, err := m.IntTargetParam(command, 3+i)
			if err != nil {
				return NextAdvance, err
			}
			if err := m.SetTarget(target, int32(pixel[i])); err != nil {
				return NextAdvance, err
			}
		}
	// WAIP_WITH_MESSAGEWINDOW: the text windows are already part of every
	// transition here.
	case 40:
	// ZEROBANKUPDATEBOX / _RECT(area): show DC 0.
	case 50, 51:
		gfxState.RefreshRequested = true
	// Captures used as device contexts belong to the VM so subsequent
	// script commands can read them even when the host skips a refresh.
	case 60, 61, 62, 63, 64, 65:
		windows := command.Op.Opcode != 60 && command.Op.Opcode != 62
		switch command.Op.Opcode {
		case 60, 61, 64:
			dc, err := m.IntParam(command, 0)
			if err != nil {
				return NextAdvance, err
			}
			return NextAdvance, gfxState.SetDC(dc, ScreenComposeLayers(m.Sys, windows))
		default:
			m.Sys.CapturedScreen = ScreenComposeLayers(m.Sys, windows)
		}
	case 70:
		slot, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		dc, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		x, err := m.IntParamOr(command, 2, 0)
		if err != nil {
			return NextAdvance, err
		}
		y, err := m.IntParamOr(command, 3, 0)
		if err != nil {
			return NextAdvance, err
		}
		if data, ok := sysMaxSlotData(m, slot); ok {
			thumbnail, err := SaveNativeReadThumbnail(data)
			if err != nil {
				return NextAdvance, err
			}
			if thumbnail != nil {
				target, err := gfxState.DCMut(dc)
				if err != nil {
					return NextAdvance, err
				}
				target.Blit(thumbnail, thumbnail.Rect(), x, y, 255, gfx.BlendCopy, nil)
			}
		}
	case 80, 81, 82, 83:
		values, err := m.IntParamsFrom(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		zoom := m.Sys.ScreenZoom
		if zoom == nil {
			zoom = &ScreenZoom{Percent: 100, X: gfxState.Width / 2, Y: gfxState.Height / 2}
		}
		switch command.Op.Opcode {
		case 80:
			if len(values) >= 3 {
				zoom.Percent, zoom.X, zoom.Y = values[0], values[1], values[2]
			}
		case 81, 82:
			if len(values) >= 1 {
				zoom.Percent = values[0]
			}
		case 83:
			if len(values) >= 2 {
				zoom.X, zoom.Y = values[0], values[1]
			}
		}
		m.Sys.ScreenZoom = zoom
		gfxState.Dirty = true
	case 84:
		m.Sys.ScreenZoom = nil
		gfxState.Dirty = true
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}

// scrBgr executes the background module (1:40).
func scrBgr(m *Machine, command *format.Command) (Next, error) {
	gfxState := m.Sys.Gfx
	now := m.Sys.Now()
	op := command.Op
	switch command.Op.Opcode {
	// bgrLoadHaikei([file,] sel) / HAIKEICHANGE; HAIKEI_TIME /
	// HAIKEICHANGE_TIME / HAIKEICHR_TIME with a transition time last.
	case 10, 11, 20, 21, 101:
		opcode := command.Op.Opcode
		count := len(command.Params)
		var timeOverride *int32
		if (opcode == 20 || opcode == 21 || opcode == 101) && count >= 2 {
			count--
			time, err := m.IntParam(command, count)
			if err != nil {
				return NextAdvance, err
			}
			timeOverride = &time
		}
		var name string
		hasName := count > 1
		selIndex := 0
		if hasName {
			var err error
			name, err = m.StrParam(command, 0)
			if err != nil {
				return NextAdvance, err
			}
			selIndex = 1
		}
		sel, err := m.IntParamOr(command, selIndex, 0)
		if err != nil {
			return NextAdvance, err
		}
		transition := EffectTransitionFromSel(selValues(m, sel, false))
		if timeOverride != nil {
			transition.Time = *timeOverride
		}
		before := transitionBefore(m, transition)
		if err := m.loadHaikei(name, hasName, opcode != 11 && opcode != 21); err != nil {
			return NextAdvance, err
		}
		startTransition(m, transition, before)
	// HAIKEI_FULL / HAIKEICHANGE_FULL(file, x, y, zero x, zero y, time,
	// effect, direction, op1..op5, alpha, level).
	case 30, 31:
		name, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		var v [14]int32
		for i := range v {
			value, err := m.IntParamOr(command, i+1, 0)
			if err != nil {
				return NextAdvance, err
			}
			v[i] = value
		}
		values := []int32{0, 0, gfxState.Width - 1, gfxState.Height - 1, v[0], v[1]}
		transition := EffectTransitionFromSel(append(values, v[4:]...))
		before := transitionBefore(m, transition)
		if err := m.loadHaikei(name, true, op.Opcode == 30); err != nil {
			return NextAdvance, err
		}
		startTransition(m, transition, before)
		gfxState.SetHaikeiPos([2]int32{v[2], v[3]})
	// bgrMulti(file, (file[, x, y])...): a background with pictures laid
	// over it.
	case 100:
		name, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if err := m.loadHaikei(name, true, true); err != nil {
			return NextAdvance, err
		}
		for index := 1; index < len(command.Params); index++ {
			pieces, err := m.ComplexParam(command, index)
			if err != nil {
				return NextAdvance, err
			}
			if len(pieces) == 0 {
				continue
			}
			file, err := m.EvalStr(&pieces[0])
			if err != nil {
				return NextAdvance, err
			}
			x, y := int32(0), int32(0)
			if len(pieces) > 1 {
				if x, err = m.EvalInt(&pieces[1]); err != nil {
					return NextAdvance, err
				}
			}
			if len(pieces) > 2 {
				if y, err = m.EvalInt(&pieces[2]); err != nil {
					return NextAdvance, err
				}
			}
			image, ok := m.Sys.LoadImage(file)
			if !ok {
				continue
			}
			dc0, err := gfxState.DCMut(0)
			if err != nil {
				return NextAdvance, err
			}
			dc0.Blit(gfx.SurfaceFromImage(image), format.Rect{W: int32(image.Width), H: int32(image.Height)}, x, y, 255, gfx.BlendMask, nil)
		}
	// HAIKEIBUF_LOAD(buf, file) / _FREE(buf) / _FREEALL: preloading.
	case 2000:
		buf, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		name, err := m.StrParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		return NextAdvance, m.Sys.preloadImage(10_000+buf, name)
	case 2001:
		buf, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		delete(gfxState.Preloaded, 10_000+buf)
	case 2002:
		for key := range gfxState.Preloaded {
			if key >= 10_000 {
				delete(gfxState.Preloaded, key)
			}
		}
	// HAIKEI_SCROLL_POS / _POSX / _POSY(..., time): scroll now; _NEXT
	// after the running scroll; _READY when _READY_SYNC is called.
	case 3000, 3001, 3002, 3003, 3004, 3005, 3006, 3007, 3008:
		values, err := m.IntParamsFrom(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		get := func(i int) int32 {
			if i < len(values) {
				return values[i]
			}
			return 0
		}
		var move gfx.HaikeiMove
		switch (op.Opcode - 3000) % 3 {
		case 0:
			x, y := get(0), get(1)
			move = gfx.HaikeiMove{X: &x, Y: &y, Time: uint64(max(get(2), 0))}
		case 1:
			x := get(0)
			move = gfx.HaikeiMove{X: &x, Time: uint64(max(get(1), 0))}
		default:
			y := get(0)
			move = gfx.HaikeiMove{Y: &y, Time: uint64(max(get(1), 0))}
		}
		switch (op.Opcode - 3000) / 3 {
		case 0:
			gfxState.HaikeiQueue = nil
			scroll := gfx.StartHaikeiScroll(gfxState.HaikeiPos, move, now)
			gfxState.HaikeiScroll = &scroll
		case 1:
			if gfxState.HaikeiScroll != nil {
				gfxState.HaikeiQueue = append(gfxState.HaikeiQueue, move)
			} else {
				scroll := gfx.StartHaikeiScroll(gfxState.HaikeiPos, move, now)
				gfxState.HaikeiScroll = &scroll
			}
		default:
			gfxState.HaikeiReady = append(gfxState.HaikeiReady, move)
		}
	case 3009:
		if gfxState.HaikeiScroll == nil && len(gfxState.HaikeiReady) > 0 {
			first := gfxState.HaikeiReady[0]
			gfxState.HaikeiReady = gfxState.HaikeiReady[1:]
			scroll := gfx.StartHaikeiScroll(gfxState.HaikeiPos, first, now)
			gfxState.HaikeiScroll = &scroll
		}
	// HAIKEI_SCROLL_WAIT / _CHECK / _STOP
	case 3100:
		m.PushLongOp(WaitForEvent(WaitEvent{Kind: WaitHaikeiScroll}))
	case 3101:
		if gfxState.HaikeiScroll != nil {
			m.Store = 1
		} else {
			m.Store = 0
		}
	case 3102:
		gfxState.HaikeiScroll = nil
		gfxState.HaikeiQueue = nil
		gfxState.HaikeiReady = nil
	// HAIKEI_NEXT: the HIK layers move on to their next animation.
	case 1000:
		if m.Sys.HikBackgroundActive() {
			m.Sys.hik.NextAnimation(now)
		}
	// HAIKEI_WAIT / HAIKEI_CHECK: background changes run to completion
	// before the script continues, so none is ever pending.
	case 1001:
	case 1002:
		m.Store = 0
	// HAIKEI_GET_POS(x, y) / _GET_POSX / _GET_POSY
	case 1100:
		for index, value := range gfxState.HaikeiPos {
			target, err := m.IntTargetParam(command, index)
			if err != nil {
				return NextAdvance, err
			}
			if err := m.SetTarget(target, value); err != nil {
				return NextAdvance, err
			}
		}
	case 1101:
		m.Store = gfxState.HaikeiPos[0]
	case 1102:
		m.Store = gfxState.HaikeiPos[1]
	// HAIKEI_SET_POS(x, y) / _X / _Y, HAIKEI_ADD_POS(x, y) / _X / _Y
	case 1103, 1104, 1105, 1106, 1107, 1108:
		values, err := m.IntParamsFrom(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		get := func(i int) int32 {
			if i < len(values) {
				return values[i]
			}
			return 0
		}
		pos := gfxState.HaikeiPos
		switch op.Opcode {
		case 1103:
			pos = [2]int32{get(0), get(1)}
		case 1104:
			pos[0] = get(0)
		case 1105:
			pos[1] = get(0)
		case 1106:
			pos = [2]int32{pos[0] + get(0), pos[1] + get(1)}
		case 1107:
			pos[0] += get(0)
		default:
			pos[1] += get(0)
		}
		gfxState.SetHaikeiPos(pos)
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}

// loadHaikei switches the background before the transition captures the
// destination frame. A HIK takes precedence over a still of the same name.
func (m *Machine) loadHaikei(name string, hasName, promote bool) error {
	sys := m.Sys
	gfxState := sys.Gfx
	sys.stopHikBackground()
	gfxState.HaikeiImage = nil
	if hasName && name != "" {
		if allQuestionMarks(name) {
			name = sys.DefaultBgr
		}
		sys.DefaultBgr = name
		loaded, err := sys.LoadHikBackground(name, gfxState.HaikeiPos, sys.Now())
		if err != nil {
			return err
		}
		if !loaded {
			image, ok := sys.LoadImage(name)
			if !ok {
				return fmt.Errorf("reallive: background %q was not found", name)
			}
			gfxState.HaikeiImage = &image
			markViewed(m, name)
		}
	}
	gfxState.Stack = nil
	if dc0, err := gfxState.DC(0); err == nil {
		rect := dc0.Rect()
		dc0.Fill(rect, [4]byte{0, 0, 0, 255}, 255)
	}
	gfxState.DrawHaikei()
	if promote {
		gfxState.PromoteObjects()
	}
	return nil
}

func allQuestionMarks(value string) bool {
	if value == "" {
		return false
	}
	for _, c := range value {
		if c != '?' {
			return false
		}
	}
	return true
}
