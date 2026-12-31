package vm

// Graphics functions (module 1:33), ported from grp.rs.
//
// Every grp function has a rec twin 1000 opcodes higher: grp functions take
// rectangles as inclusive corners x1, y1, x2, y2, rec functions as
// x, y, width, height. Overloads are told apart by their parameter counts.

import (
	"fmt"
	"strconv"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/gfx"
	"kizuna/enginego/brand/reallive/vm/text"
)

// grpArgs reads the parameters of one command.
type grpArgs struct {
	command *format.Command
	// rec is set for the *R opcodes (position and size rectangles).
	rec bool
}

func (a grpArgs) count() int { return len(a.command.Params) }

func (a grpArgs) int(m *Machine, i int) (int32, error) { return m.IntParam(a.command, i) }

func (a grpArgs) str(m *Machine, i int) (string, error) { return m.StrParam(a.command, i) }

func (a grpArgs) rect(m *Machine, i int) (format.Rect, error) {
	x1, err := a.int(m, i)
	if err != nil {
		return format.Rect{}, err
	}
	y1, err := a.int(m, i+1)
	if err != nil {
		return format.Rect{}, err
	}
	x2, err := a.int(m, i+2)
	if err != nil {
		return format.Rect{}, err
	}
	y2, err := a.int(m, i+3)
	if err != nil {
		return format.Rect{}, err
	}
	return rectFromValues([]int32{x1, y1, x2, y2}, a.rec), nil
}

func (a grpArgs) rgb(m *Machine, i int) ([4]uint8, error) {
	r, err := a.int(m, i)
	if err != nil {
		return [4]uint8{}, err
	}
	g, err := a.int(m, i+1)
	if err != nil {
		return [4]uint8{}, err
	}
	b, err := a.int(m, i+2)
	if err != nil {
		return [4]uint8{}, err
	}
	return [4]uint8{uint8(clamp(r, 0, 255)), uint8(clamp(g, 0, 255)), uint8(clamp(b, 0, 255)), 255}, nil
}

// opacity8 clamps an opacity to a byte.
func opacity8(value int32) uint8 { return uint8(clamp(value, 0, 255)) }

// rectFromValues builds a rectangle from four values: corners for grp,
// position and size for rec.
func rectFromValues(values []int32, rec bool) format.Rect {
	if rec {
		return format.NewRect(values[0], values[1], values[2], values[3])
	}
	return format.RectFromCorners(values[0], values[1], values[2], values[3])
}

// grpInts evaluates count consecutive integer parameters from index from.
func grpInts(m *Machine, args grpArgs, from, count int) ([]int32, error) {
	out := make([]int32, count)
	for i := range out {
		value, err := args.int(m, from+i)
		if err != nil {
			return nil, err
		}
		out[i] = value
	}
	return out, nil
}

// selValues are `#SEL.n` (corners) or `#SELR.n` (position and size),
// normalised to the 16-value corner form.
func selValues(m *Machine, index int32, rec bool) []int32 {
	exe := m.Gameexe
	if exe == nil {
		exe = m.Sys.Gameexe
	}
	if exe == nil {
		exe = &format.Gameexe{}
	}
	key := func(prefix string) string { return fmt.Sprintf("%s.%03d", prefix, index) }
	var values []int32
	sizes := false
	if rec {
		if entry, ok := exe.Get(key("SELR")); ok {
			values, sizes = entry.Ints(), true
		} else {
			values = exe.Ints(key("SEL"))
		}
	} else {
		if entry, ok := exe.Get(key("SEL")); ok {
			values = entry.Ints()
		} else {
			values, sizes = exe.Ints(key("SELR")), true
		}
	}
	if len(values) == 0 {
		// An undefined effect: the whole screen, instantly.
		values = []int32{0, 0, m.Sys.Gfx.Width - 1, m.Sys.Gfx.Height - 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 255, 0}
	}
	if sizes && len(values) >= 4 {
		values[2] = values[0] + values[2] - 1
		values[3] = values[1] + values[3] - 1
	}
	for len(values) < 16 {
		values = append(values, 0)
	}
	return values[:16]
}

// grpDisplay is the source area, destination and transition of an
// open/display command.
type grpDisplay struct {
	src        *format.Rect
	dest       [2]int32
	transition EffectTransition
}

// readDisplay reads `sel[, alpha]`, `sel, area, dx, dy[, alpha]` or the long
// 16-value form from the parameters at..end.
func readDisplay(m *Machine, args grpArgs, at, end int) (grpDisplay, error) {
	rest := end - at
	if rest < 0 {
		rest = 0
	}
	if rest == 0 {
		return grpDisplay{transition: EffectTransitionInstant()}, nil
	}
	if rest >= 16 {
		values, err := grpInts(m, args, at, 16)
		if err != nil {
			return grpDisplay{}, err
		}
		src := rectFromValues(values[:4], args.rec)
		transition := EffectTransitionFromSel(values)
		// Early games leave the opacity of an inline effect at 0 (RUSUR's
		// title menu); it means "unset", not "invisible".
		if values[14] == 0 {
			transition.Opacity = 255
		}
		return grpDisplay{src: &src, dest: [2]int32{values[4], values[5]}, transition: transition}, nil
	}
	sel, err := args.int(m, at)
	if err != nil {
		return grpDisplay{}, err
	}
	values := selValues(m, sel, args.rec)
	transition := EffectTransitionFromSel(values)
	src := format.RectFromCorners(values[0], values[1], values[2], values[3])
	dest := [2]int32{values[4], values[5]}
	switch rest {
	case 2:
		alpha, err := args.int(m, at+1)
		if err != nil {
			return grpDisplay{}, err
		}
		transition.Opacity = alpha
	case 6, 7:
		area, err := args.rect(m, at+1)
		if err != nil {
			return grpDisplay{}, err
		}
		src = area
		dx, err := args.int(m, at+5)
		if err != nil {
			return grpDisplay{}, err
		}
		dy, err := args.int(m, at+6)
		if err != nil {
			return grpDisplay{}, err
		}
		dest = [2]int32{dx, dy}
		if rest == 7 {
			alpha, err := args.int(m, at+7)
			if err != nil {
				return grpDisplay{}, err
			}
			transition.Opacity = alpha
		}
	}
	// Rects that cover nothing mean "the whole picture".
	display := grpDisplay{dest: dest, transition: transition}
	if src.W <= 1 && src.H <= 1 && src.X == 0 && src.Y == 0 {
		display.src = nil
	} else {
		display.src = &src
	}
	return display, nil
}

// grpLoadImage loads an image into a surface (`???` is the default grp) and
// records it as a viewed CG.
func grpLoadImage(m *Machine, name string) (*gfx.Surface, error) {
	if name == "???" {
		name = m.Sys.DefaultGrp
	}
	image, ok := m.Sys.LoadImage(name)
	if !ok {
		return nil, fmt.Errorf("reallive: image %q not found", name)
	}
	markViewed(m, name)
	return gfx.SurfaceFromImage(image), nil
}

// markViewed records an image in the intZ flag the CG table assigns to it.
func markViewed(m *Machine, name string) {
	if !m.Sys.CgTableEnabled || m.Sys.CgTable == nil {
		return
	}
	flag, ok := m.Sys.CgTable.Flag(name)
	if !ok {
		return
	}
	if err := m.WriteInt(IntRef{Bank: BankZ, Index: flag}, 1); err != nil && m.Sys.Log != nil {
		m.Sys.Log("cgtable %s: %v", name, err)
	}
}

// pushStack records a graphics operation in the (bounded) graphics stack.
func pushStack(m *Machine, what string) {
	stack := append(m.Sys.Gfx.Stack, what)
	if len(stack) > 256 {
		stack = stack[1:]
	}
	m.Sys.Gfx.Stack = stack
}

// closeTextWindows closes every open text window (GRPCOM/WAIP window close).
func closeTextWindows(m *Machine) {
	now := m.Sys.Now()
	for index := range m.Sys.Text.States {
		text.CloseWindow(m.Sys.Text, index, now)
	}
}

// transitionBefore captures the old composed picture only when an effect
// needs it. DC 0 alone would lose objects and layers present before promotion.
func transitionBefore(m *Machine, transition EffectTransition) *gfx.Surface {
	if transition.Time <= 0 || transition.Style == 1 {
		return nil
	}
	return ScreenComposeScene(m.Sys)
}

func startTransition(m *Machine, transition EffectTransition, before *gfx.Surface) {
	if before == nil {
		return
	}
	after := ScreenComposeScene(m.Sys)
	if m.Sys.WipeClosesWindows {
		closeTextWindows(m)
	}
	m.PushLongOp(LongOpNewTransition(m, transition, before, after, nil))
}

// openOntoScreen composites image onto DC 1 (a copy of DC 0) and copies the
// result to DC 0. promote clears the foreground layer and promotes the
// background one (Bg, display and multi variants).
func openOntoScreen(m *Machine, image *gfx.Surface, display grpDisplay, mask, promote bool) error {
	before := transitionBefore(m, display.transition)
	if m.Sys.GrpClosesWindows {
		closeTextWindows(m)
	}
	graphics := m.Sys.Gfx
	blend := gfx.BlendCopy
	if mask {
		blend = gfx.BlendMask
	}
	alpha := opacity8(display.transition.Opacity)
	if image != nil {
		dc0, err := graphics.DC(0)
		if err != nil {
			return err
		}
		dc1, err := graphics.DCMut(1)
		if err != nil {
			return err
		}
		dc1.Blit(dc0, dc0.Rect(), 0, 0, 255, gfx.BlendCopy, nil)
		src := image.Rect()
		if display.src != nil {
			src = *display.src
		}
		dc1.Blit(image, src, display.dest[0], display.dest[1], alpha, blend, nil)
		dc1, err = graphics.DC(1)
		if err != nil {
			return err
		}
		dc0, err = graphics.DCMut(0)
		if err != nil {
			return err
		}
		dc0.Blit(dc1, dc0.Rect(), 0, 0, 255, gfx.BlendCopy, nil)
	} else {
		// "?": DC 1 as it is; only the given area of it reaches the
		// screen (the rest of DC 0 stays), and DC 1 is left alone.
		dc1, err := graphics.DC(1)
		if err != nil {
			return err
		}
		src := dc1.Rect()
		if display.src != nil {
			src = *display.src
		}
		dc0, err := graphics.DCMut(0)
		if err != nil {
			return err
		}
		dc0.Blit(dc1, src, display.dest[0], display.dest[1], alpha, blend, nil)
	}
	if promote {
		graphics.PromoteObjects()
	}
	startTransition(m, display.transition, before)
	return nil
}

// applyCompositors applies grpMulti compositors (specials) from index at to
// DC 1.
func applyCompositors(m *Machine, args grpArgs, at int) error {
	for index := at; index < args.count(); index++ {
		param := &args.command.Params[index]
		if param.Value.Kind != format.ExprSpecial {
			continue
		}
		pieces := param.Value.Pieces
		if len(pieces) == 0 {
			continue
		}
		name, err := m.EvalStr(&pieces[0])
		if err != nil {
			return err
		}
		image, err := grpLoadImage(m, name)
		if err != nil {
			return err
		}
		numbers := make([]int32, 0, len(pieces)-1)
		for i := 1; i < len(pieces); i++ {
			value, err := m.EvalInt(&pieces[i])
			if err != nil {
				return err
			}
			numbers = append(numbers, value)
		}
		var src format.Rect
		var dest [2]int32
		var alpha int32
		switch param.Value.Tag {
		case 0:
			src, dest, alpha = image.Rect(), [2]int32{}, 255
		case 1, 2:
			if len(numbers) < 1 {
				continue
			}
			values := selValues(m, numbers[0], args.rec)
			src = format.RectFromCorners(values[0], values[1], values[2], values[3])
			alpha = values[14]
			if len(numbers) > 1 {
				alpha = numbers[1]
			}
			dest = [2]int32{values[4], values[5]}
		case 3, 4:
			if len(numbers) < 6 {
				continue
			}
			src = rectFromValues(numbers[:4], args.rec)
			dest = [2]int32{numbers[4], numbers[5]}
			alpha = 255
			if len(numbers) > 6 {
				alpha = numbers[6]
			}
		default:
			continue
		}
		dc1, err := m.Sys.Gfx.DCMut(1)
		if err != nil {
			return err
		}
		dc1.Blit(image, src, dest[0], dest[1], opacity8(alpha), gfx.BlendMask, nil)
	}
	return nil
}

// leadingPlain counts the parameters before the first special (compositor).
func leadingPlain(command *format.Command) int {
	count := 0
	for i := range command.Params {
		if command.Params[i].Value.Kind == format.ExprSpecial {
			break
		}
		count++
	}
	return count
}

// copyOperands reads the `(src, dst[, alpha])` or
// `(area, src, dx, dy, dst[, alpha])` operand forms of copy-like functions.
func copyOperands(m *Machine, args grpArgs) (srcDC int32, srcRect *format.Rect, dest [2]int32, dstDC int32, next int, err error) {
	if args.count() >= 8 {
		rect, err := args.rect(m, 0)
		if err != nil {
			return 0, nil, [2]int32{}, 0, 0, err
		}
		srcDC, err = args.int(m, 4)
		if err != nil {
			return 0, nil, [2]int32{}, 0, 0, err
		}
		dx, err := args.int(m, 5)
		if err != nil {
			return 0, nil, [2]int32{}, 0, 0, err
		}
		dy, err := args.int(m, 6)
		if err != nil {
			return 0, nil, [2]int32{}, 0, 0, err
		}
		dstDC, err = args.int(m, 7)
		if err != nil {
			return 0, nil, [2]int32{}, 0, 0, err
		}
		return srcDC, &rect, [2]int32{dx, dy}, dstDC, 8, nil
	}
	srcDC, err = args.int(m, 0)
	if err != nil {
		return 0, nil, [2]int32{}, 0, 0, err
	}
	dstDC, err = args.int(m, 1)
	if err != nil {
		return 0, nil, [2]int32{}, 0, 0, err
	}
	return srcDC, nil, [2]int32{}, dstDC, 2, nil
}

// blitBetween copies one DC into another.
func blitBetween(m *Machine, srcDC int32, srcRect *format.Rect, dest [2]int32, dstDC int32, alpha uint8, blend gfx.Blend, mask *gfx.ExternalMask) error {
	graphics := m.Sys.Gfx
	src, err := graphics.DC(srcDC)
	if err != nil {
		return err
	}
	rect := src.Rect()
	if srcRect != nil {
		rect = *srcRect
	}
	dst, err := graphics.DCMut(dstDC)
	if err != nil {
		return err
	}
	if srcDC == dstDC {
		// The reference copies the source first; an in-place blit with an
		// offset would otherwise read pixels it already wrote.
		src = src.Clone()
	}
	dst.Blit(src, rect, dest[0], dest[1], alpha, blend, mask)
	return nil
}

// copyBlend is the blend of a copy-family opcode (opcode % 1000): (blend,
// uses external mask, inverted mask).
func copyBlend(opcode uint16) (gfx.Blend, bool, bool, bool) {
	switch opcode {
	case 100:
		return gfx.BlendCopy, false, false, true
	case 101, 102:
		return gfx.BlendMask, false, false, true
	case 120:
		return gfx.BlendCopy, true, false, true
	case 121:
		return gfx.BlendMask, true, false, true
	case 140:
		return gfx.BlendCopy, true, true, true
	case 141:
		return gfx.BlendMask, true, true, true
	case 501:
		return gfx.BlendAnd, false, false, true
	case 502:
		return gfx.BlendOr, false, false, true
	case 600:
		return gfx.BlendAdd, false, false, true
	case 601:
		return gfx.BlendMaskAdd, false, false, true
	case 620:
		return gfx.BlendAdd, true, false, true
	case 621:
		return gfx.BlendMaskAdd, true, false, true
	case 640:
		return gfx.BlendAdd, true, true, true
	case 641:
		return gfx.BlendMaskAdd, true, true, true
	case 700:
		return gfx.BlendSub, false, false, true
	case 701:
		return gfx.BlendMaskSub, false, false, true
	case 720:
		return gfx.BlendSub, true, false, true
	case 721:
		return gfx.BlendMaskSub, true, false, true
	case 740:
		return gfx.BlendSub, true, true, true
	case 741:
		return gfx.BlendMaskSub, true, true, true
	}
	return gfx.BlendCopy, false, false, false
}

// isCopyOpcode is the copy/filtered-blit family.
func isCopyOpcode(opcode uint16) bool {
	switch opcode {
	case 100, 101, 102, 120, 121, 140, 141, 501, 502, 600, 601,
		620, 621, 640, 641, 700, 701, 720, 721, 740, 741:
		return true
	}
	return false
}

// readFade reads the grpFade operands: (area?, colour, time).
func readFade(m *Machine, args grpArgs) (*format.Rect, [4]uint8, int32, error) {
	n := args.count()
	colourTable := func(index int32) [4]uint8 {
		if index < 0 {
			index = 0
		}
		colours := m.Sys.Gfx.Colours
		if int(index) < len(colours) {
			rgb := colours[index]
			return [4]uint8{rgb[0], rgb[1], rgb[2], 255}
		}
		return [4]uint8{0, 0, 0, 255}
	}
	switch n {
	case 1, 2:
		index, err := args.int(m, 0)
		if err != nil {
			return nil, [4]uint8{}, 0, err
		}
		time := int32(0)
		if n == 2 {
			if time, err = args.int(m, 1); err != nil {
				return nil, [4]uint8{}, 0, err
			}
		}
		return nil, colourTable(index), time, nil
	case 3, 4:
		colour, err := args.rgb(m, 0)
		if err != nil {
			return nil, [4]uint8{}, 0, err
		}
		time := int32(0)
		if n == 4 {
			if time, err = args.int(m, 3); err != nil {
				return nil, [4]uint8{}, 0, err
			}
		}
		return nil, colour, time, nil
	case 5, 6:
		area, err := args.rect(m, 0)
		if err != nil {
			return nil, [4]uint8{}, 0, err
		}
		index, err := args.int(m, 4)
		if err != nil {
			return nil, [4]uint8{}, 0, err
		}
		time := int32(0)
		if n == 6 {
			if time, err = args.int(m, 5); err != nil {
				return nil, [4]uint8{}, 0, err
			}
		}
		return &area, colourTable(index), time, nil
	default:
		area, err := args.rect(m, 0)
		if err != nil {
			return nil, [4]uint8{}, 0, err
		}
		colour, err := args.rgb(m, 4)
		if err != nil {
			return nil, [4]uint8{}, 0, err
		}
		time := int32(0)
		if n >= 8 {
			if time, err = args.int(m, 7); err != nil {
				return nil, [4]uint8{}, 0, err
			}
		}
		return &area, colour, time, nil
	}
}

// dispatchGrp executes the graphics command module (1:33).
func dispatchGrp(m *Machine, command *format.Command) (Next, error) {
	// BOXWAIP/BOXBG/BOXCHR/BOXBGCHR/BOXGRP/BOXBGCHRDC/BOXBGCHRKEEP (52..58)
	// are grpDisplay..BGCHRKEEP (72..78) under their newer names; 62..68 are
	// the same with a transition time as the last argument, and 82..88 are
	// the newest names.
	raw := command.Op.Opcode % 1000
	opcode := raw
	timed := false
	switch {
	case raw >= 52 && raw <= 58:
		opcode = raw + 20
	case raw >= 62 && raw <= 68:
		opcode, timed = raw+10, true
	case raw >= 82 && raw <= 88:
		opcode, timed = raw-10, true
	}
	args := grpArgs{command: command, rec: command.Op.Opcode >= 1000}
	n := args.count()
	var timeOverride *int32
	if timed && n > 0 {
		n--
		time, err := args.int(m, n)
		if err != nil {
			return NextAdvance, err
		}
		timeOverride = &time
	}

	switch {
	// allocDC(dc, w, h) / freeDC(dc)
	case opcode == 15:
		dc, err := args.int(m, 0)
		if err != nil {
			return NextAdvance, err
		}
		w, err := args.int(m, 1)
		if err != nil {
			return NextAdvance, err
		}
		h, err := args.int(m, 2)
		if err != nil {
			return NextAdvance, err
		}
		if err := m.Sys.Gfx.AllocDC(dc, w, h); err != nil {
			return NextAdvance, err
		}
		pushStack(m, "allocDC")
	case opcode == 16:
		dc, err := args.int(m, 0)
		if err != nil {
			return NextAdvance, err
		}
		if err := m.Sys.Gfx.FreeDC(dc); err != nil {
			return NextAdvance, err
		}
	// grpLoadMask(filename, mask)
	case opcode == 20:
		name, err := args.str(m, 0)
		if err != nil {
			return NextAdvance, err
		}
		index, err := args.int(m, 1)
		if err != nil {
			return NextAdvance, err
		}
		surface, err := grpLoadImage(m, name)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Gfx.SetGrpMask(index, surface)
	case opcode == 30 && !args.rec:
		return NextAdvance, grpTextout(m, args)
	// wipe(dc, r, g, b)
	case opcode == 31:
		dc, err := args.int(m, 0)
		if err != nil {
			return NextAdvance, err
		}
		colour, err := args.rgb(m, 1)
		if err != nil {
			return NextAdvance, err
		}
		surface, err := m.Sys.Gfx.DCMut(dc)
		if err != nil {
			return NextAdvance, err
		}
		surface.FillRect(surface.Rect(), colour, 255)
		pushStack(m, "wipe")
	// shake(index) / SHAKEZOOM(index) play the selected #SHAKE pattern.
	case opcode == 32 || opcode == 33:
		index, err := args.int(m, 0)
		if err != nil {
			return NextAdvance, err
		}
		startPatternShake(m, index)
	// grpLoad / grpMaskLoad / grpBuffer / grpMaskBuffer
	case opcode == 50 || opcode == 51 || opcode == 70 || opcode == 71:
		name, err := args.str(m, 0)
		if err != nil {
			return NextAdvance, err
		}
		dc, err := args.int(m, 1)
		if err != nil {
			return NextAdvance, err
		}
		image, err := grpLoadImage(m, name)
		if err != nil {
			return NextAdvance, err
		}
		src, dest, alpha := image.Rect(), [2]int32{}, int32(255)
		switch n {
		case 3:
			if alpha, err = args.int(m, 2); err != nil {
				return NextAdvance, err
			}
		case 8, 9:
			if src, err = args.rect(m, 2); err != nil {
				return NextAdvance, err
			}
			dx, err := args.int(m, 6)
			if err != nil {
				return NextAdvance, err
			}
			dy, err := args.int(m, 7)
			if err != nil {
				return NextAdvance, err
			}
			dest = [2]int32{dx, dy}
			if n == 9 {
				if alpha, err = args.int(m, 8); err != nil {
					return NextAdvance, err
				}
			}
		}
		mask := opcode == 51 || opcode == 71
		if !mask && dc > 1 && n <= 3 {
			// A full load reallocates the DC to the picture's size.
			surface := gfx.NewSurface(image.Width, image.Height)
			surface.FillRect(surface.Rect(), [4]uint8{0, 0, 0, 255}, 255)
			surface.Blit(image, src, 0, 0, opacity8(alpha), gfx.BlendCopy, nil)
			if err := m.Sys.Gfx.SetDC(dc, surface); err != nil {
				return NextAdvance, err
			}
		} else {
			if dc > 1 {
				if err := m.Sys.Gfx.EnsureDCSize(dc, dest[0]+src.W, dest[1]+src.H); err != nil {
					return NextAdvance, err
				}
			}
			blend := gfx.BlendCopy
			if mask {
				blend = gfx.BlendMask
			}
			surface, err := m.Sys.Gfx.DCMut(dc)
			if err != nil {
				return NextAdvance, err
			}
			surface.Blit(image, src, dest[0], dest[1], opacity8(alpha), blend, nil)
		}
		pushStack(m, "grpLoad")
	// grpDisplay(dc, ...)
	case opcode == 72:
		dc, err := args.int(m, 0)
		if err != nil {
			return NextAdvance, err
		}
		display, err := readDisplay(m, args, 1, n)
		if err != nil {
			return NextAdvance, err
		}
		if timeOverride != nil {
			display.transition.Time = *timeOverride
		}
		source, err := m.Sys.Gfx.DC(dc)
		if err != nil {
			return NextAdvance, err
		}
		if err := openOntoScreen(m, source.Clone(), display, false, true); err != nil {
			return NextAdvance, err
		}
		pushStack(m, "display")
	// grpOpenBg / grpMaskOpen / grpOpen
	case opcode == 73 || opcode == 74 || opcode == 76:
		name, err := args.str(m, 0)
		if err != nil {
			return NextAdvance, err
		}
		display, err := readDisplay(m, args, 1, n)
		if err != nil {
			return NextAdvance, err
		}
		if timeOverride != nil {
			display.transition.Time = *timeOverride
		}
		var image *gfx.Surface
		if name != "?" {
			image, err = grpLoadImage(m, name)
			if err != nil {
				return NextAdvance, err
			}
		}
		if opcode == 73 && name != "?" && name != "???" {
			m.Sys.DefaultGrp = name
		}
		if err := openOntoScreen(m, image, display, opcode == 74, opcode == 73); err != nil {
			return NextAdvance, err
		}
		label := "grpOpen"
		if opcode == 73 {
			label = "grpOpenBg"
		}
		pushStack(m, label)
	// grpMulti(filename | dc, effect..., compositors...)
	case opcode == 75 || opcode == 77:
		plain := leadingPlain(command)
		var base *gfx.Surface
		if opcode == 75 {
			name, err := args.str(m, 0)
			if err != nil {
				return NextAdvance, err
			}
			if name != "???" {
				m.Sys.DefaultGrp = name
			}
			base, err = grpLoadImage(m, name)
			if err != nil {
				return NextAdvance, err
			}
		} else {
			dc, err := args.int(m, 0)
			if err != nil {
				return NextAdvance, err
			}
			surface, err := m.Sys.Gfx.DC(dc)
			if err != nil {
				return NextAdvance, err
			}
			base = surface.Clone()
		}
		// The effect part is everything between the source and the
		// compositors.
		limit := n
		if plain < limit {
			limit = plain
		}
		display, err := readDisplay(m, args, 1, limit)
		if err != nil {
			return NextAdvance, err
		}
		if timeOverride != nil {
			display.transition.Time = *timeOverride
		}
		before := transitionBefore(m, display.transition)
		dc1, err := m.Sys.Gfx.DCMut(1)
		if err != nil {
			return NextAdvance, err
		}
		dc1.FillRect(dc1.Rect(), [4]uint8{0, 0, 0, 255}, 255)
		src := base.Rect()
		if display.src != nil {
			src = *display.src
		}
		dc1.Blit(base, src, display.dest[0], display.dest[1], 255, gfx.BlendCopy, nil)
		if err := applyCompositors(m, args, plain); err != nil {
			return NextAdvance, err
		}
		dc1, err = m.Sys.Gfx.DC(1)
		if err != nil {
			return NextAdvance, err
		}
		dc0, err := m.Sys.Gfx.DCMut(0)
		if err != nil {
			return NextAdvance, err
		}
		dc0.Blit(dc1, dc0.Rect(), 0, 0, opacity8(display.transition.Opacity), gfx.BlendCopy, nil)
		m.Sys.Gfx.PromoteObjects()
		startTransition(m, display.transition, before)
		pushStack(m, "grpMulti")
	// Copies and filtered blits.
	case isCopyOpcode(opcode):
		blend, withMask, inverted, ok := copyBlend(opcode)
		if !ok {
			return m.Unimplemented(command)
		}
		srcDC, srcRect, dest, dstDC, at, err := copyOperands(m, args)
		if err != nil {
			return NextAdvance, err
		}
		var mask *gfx.ExternalMask
		if withMask && at < n {
			index, err := args.int(m, at)
			if err != nil {
				return NextAdvance, err
			}
			at++
			offset := [2]int32{}
			levels, threshold := int32(0), int32(0)
			if n-at >= 4 {
				ox, err := args.int(m, at)
				if err != nil {
					return NextAdvance, err
				}
				oy, err := args.int(m, at+1)
				if err != nil {
					return NextAdvance, err
				}
				if levels, err = args.int(m, at+2); err != nil {
					return NextAdvance, err
				}
				if threshold, err = args.int(m, at+3); err != nil {
					return NextAdvance, err
				}
				offset = [2]int32{ox, oy}
				at += 4
			}
			surface, ok := m.Sys.Gfx.GrpMask(index)
			if !ok {
				return NextAdvance, fmt.Errorf("reallive: mask buffer %d is empty", index)
			}
			mask = &gfx.ExternalMask{Mask: surface, Invert: inverted, Offset: offset, Levels: levels, Threshold: threshold}
		}
		alpha := int32(255)
		if at < n {
			if alpha, err = args.int(m, at); err != nil {
				return NextAdvance, err
			}
		}
		if err := blitBetween(m, srcDC, srcRect, dest, dstDC, opacity8(alpha), blend, mask); err != nil {
			return NextAdvance, err
		}
		if dstDC == 0 {
			pushStack(m, "copy")
		}
	// grpRotate family
	case opcode >= 160 && opcode <= 165:
		values, err := grpInts(m, args, 0, 18)
		if err != nil {
			return NextAdvance, err
		}
		srcRect := rectFromValues(values[0:4], args.rec)
		origin := [2]float64{float64(values[4]), float64(values[5])}
		dstRect := rectFromValues(values[7:11], args.rec)
		destOrigin := [2]float64{float64(values[11]), float64(values[12])}
		dstDC := values[13]
		angle := values[14]
		scale := [2]float64{float64(values[15]), float64(values[16])}
		alpha := values[17]
		var blend gfx.Blend
		switch opcode {
		case 160:
			blend = gfx.BlendCopy
		case 161:
			blend = gfx.BlendMask
		case 162:
			blend = gfx.BlendAdd
		case 163:
			blend = gfx.BlendMaskAdd
		case 164:
			blend = gfx.BlendSub
		default:
			blend = gfx.BlendMaskSub
		}
		src, err := m.Sys.Gfx.DC(values[6])
		if err != nil {
			return NextAdvance, err
		}
		dst, err := m.Sys.Gfx.DCMut(dstDC)
		if err != nil {
			return NextAdvance, err
		}
		dst.RotateBlit(src.Clone(), srcRect, origin, destOrigin, dstRect, angle, scale, opacity8(alpha), blend)
	// grpOutline / grpFill
	case opcode == 200 || opcode == 201:
		at := 0
		var rect *format.Rect
		if n >= 8 {
			r, err := args.rect(m, 0)
			if err != nil {
				return NextAdvance, err
			}
			rect, at = &r, 4
		}
		dc, err := args.int(m, at)
		if err != nil {
			return NextAdvance, err
		}
		colour, err := args.rgb(m, at+1)
		if err != nil {
			return NextAdvance, err
		}
		alpha := int32(255)
		if n > at+4 {
			if alpha, err = args.int(m, at+4); err != nil {
				return NextAdvance, err
			}
		}
		surface, err := m.Sys.Gfx.DCMut(dc)
		if err != nil {
			return NextAdvance, err
		}
		area := surface.Rect()
		if rect != nil {
			area = *rect
		}
		if opcode == 200 {
			surface.Outline(area, colour, opacity8(alpha))
		} else {
			surface.FillRect(area, colour, opacity8(alpha))
		}
	// grpInvert / grpMono
	case opcode == 300 || opcode == 301:
		at := 0
		var rect *format.Rect
		if n >= 5 {
			r, err := args.rect(m, 0)
			if err != nil {
				return NextAdvance, err
			}
			rect, at = &r, 4
		}
		dc, err := args.int(m, at)
		if err != nil {
			return NextAdvance, err
		}
		alpha := int32(255)
		if n > at+1 {
			if alpha, err = args.int(m, at+1); err != nil {
				return NextAdvance, err
			}
		}
		surface, err := m.Sys.Gfx.DCMut(dc)
		if err != nil {
			return NextAdvance, err
		}
		area := surface.Rect()
		if rect != nil {
			area = *rect
		}
		if opcode == 300 {
			surface.Invert(area, opacity8(alpha))
		} else {
			surface.Mono(area, opacity8(alpha))
		}
	// grpColour(dc, r, g, b) / grpLight(dc, level)
	case opcode == 302 || opcode == 303:
		width := 4
		if opcode == 303 {
			width = 2
		}
		at := 0
		var rect *format.Rect
		if n >= width+4 {
			r, err := args.rect(m, 0)
			if err != nil {
				return NextAdvance, err
			}
			rect, at = &r, 4
		}
		dc, err := args.int(m, at)
		if err != nil {
			return NextAdvance, err
		}
		var rgb [3]int32
		if opcode == 302 {
			for c := 0; c < 3; c++ {
				if rgb[c], err = args.int(m, at+1+c); err != nil {
					return NextAdvance, err
				}
			}
		} else {
			level, err := args.int(m, at+1)
			if err != nil {
				return NextAdvance, err
			}
			rgb = [3]int32{level, level, level}
		}
		surface, err := m.Sys.Gfx.DCMut(dc)
		if err != nil {
			return NextAdvance, err
		}
		area := surface.Rect()
		if rect != nil {
			area = *rect
		}
		surface.Colour(area, rgb, 255)
	// grpSwap(dc1, dc2) / grpSwap(area, dc1, dx, dy, dc2)
	case opcode == 400:
		a, rect, dest, b, _, err := copyOperands(m, args)
		if err != nil {
			return NextAdvance, err
		}
		first, err := m.Sys.Gfx.DC(a)
		if err != nil {
			return NextAdvance, err
		}
		first = first.Clone()
		area := first.Rect()
		if rect != nil {
			area = *rect
		}
		second, err := m.Sys.Gfx.DCMut(b)
		if err != nil {
			return NextAdvance, err
		}
		second.SwapWith(first, area, dest[0], dest[1])
		if err := m.Sys.Gfx.SetDC(a, first); err != nil {
			return NextAdvance, err
		}
	// grpStretchBlt / grpMaskStretchBlt
	case opcode == 401 || opcode == 409:
		values, err := grpInts(m, args, 0, 10)
		if err != nil {
			return NextAdvance, err
		}
		srcRect := rectFromValues(values[0:4], args.rec)
		dstRect := rectFromValues(values[5:9], args.rec)
		alpha := int32(255)
		if n > 10 {
			if alpha, err = args.int(m, 10); err != nil {
				return NextAdvance, err
			}
		}
		blend := gfx.BlendCopy
		if opcode == 409 {
			blend = gfx.BlendMask
		}
		src, err := m.Sys.Gfx.DC(values[4])
		if err != nil {
			return NextAdvance, err
		}
		dst, err := m.Sys.Gfx.DCMut(values[9])
		if err != nil {
			return NextAdvance, err
		}
		if values[4] == values[9] {
			// Same DC: sample the untouched source like the reference's
			// copy-on-write clone.
			src = src.Clone()
		}
		dst.StretchBlit(src, srcRect, dstRect, opacity8(alpha), blend)
	// grpZoom(from, to, src, dest, time)
	case opcode == 402:
		values, err := grpInts(m, args, 0, 14)
		if err != nil {
			return NextAdvance, err
		}
		from := rectFromValues(values[0:4], args.rec)
		to := rectFromValues(values[4:8], args.rec)
		dest := rectFromValues(values[9:13], args.rec)
		m.PushLongOp(newGrpZoomOp(m, values[8], from, to, dest, values[13]))
	// grpFade(...)
	case opcode == 403:
		rect, colour, time, err := readFade(m, args)
		if err != nil {
			return NextAdvance, err
		}
		transition := EffectTransition{Time: time, Opacity: 255}
		before := transitionBefore(m, transition)
		surface, err := m.Sys.Gfx.DCMut(0)
		if err != nil {
			return NextAdvance, err
		}
		area := surface.Rect()
		if rect != nil {
			area = *rect
		}
		surface.FillRect(area, colour, 255)
		startTransition(m, transition, before)
	// grpFlash(r, g, b[, time]) / (area, r, g, b[, time])
	case opcode == 404:
		at := 0
		var rect *format.Rect
		if n >= 7 {
			r, err := args.rect(m, 0)
			if err != nil {
				return NextAdvance, err
			}
			rect, at = &r, 4
		}
		colour, err := args.rgb(m, at)
		if err != nil {
			return NextAdvance, err
		}
		time := int32(50)
		if n > at+3 {
			if time, err = args.int(m, at+3); err != nil {
				return NextAdvance, err
			}
		}
		m.Sys.Gfx.Flash = &gfx.Flash{
			Area:   rect,
			Colour: [3]uint8{colour[0], colour[1], colour[2]},
			Start:  m.Sys.Now(),
			Time:   uint64(max(time, 0)),
			Count:  1,
		}
		m.PushLongOp(ForMS(m, time))
	// grpPan / grpShift / grpSlide
	case opcode >= 406 && opcode <= 408:
		count := 10
		if opcode != 406 {
			count = 11
		}
		values, err := grpInts(m, args, 0, count)
		if err != nil {
			return NextAdvance, err
		}
		from := [2]int32{values[0], values[1]}
		to := [2]int32{values[2], values[3]}
		src := values[4]
		window := rectFromValues(values[5:9], args.rec)
		direction, time := int32(0), values[9]
		if opcode != 406 {
			direction, time = values[9], values[10]
		}
		m.PushLongOp(newGrpPanOp(m, src, from, to, window, direction, time))
	// grpNumber / grpMaskNumber
	case opcode == 410 || opcode == 411:
		values, err := m.IntParamsFrom(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		if len(values) < 16 {
			return NextAdvance, fmt.Errorf("reallive: grpNumber needs 16 parameters")
		}
		value, digits, pad, sign := values[0], values[1], values[2], values[3]
		cell := values[4:8]
		xmod, ymod := values[8], values[9]
		srcDC := values[10]
		dx, dy := values[11], values[12]
		dxmod, dymod := values[13], values[14]
		dstDC := values[15]
		alpha := int32(255)
		if len(values) > 16 {
			alpha = values[16]
		}
		var magnitude uint32
		if value < 0 {
			magnitude = uint32(-int64(value))
		} else {
			magnitude = uint32(value)
		}
		text := strconv.FormatUint(uint64(magnitude), 10)
		glyphs := make([]int32, 0, len(text)+1)
		for i := 0; i < len(text); i++ {
			glyphs = append(glyphs, int32(text[i]-'0'))
		}
		if pad != 0 {
			for int32(len(glyphs)) < digits {
				glyphs = append([]int32{0}, glyphs...)
			}
		}
		if value < 0 {
			glyphs = append([]int32{10}, glyphs...)
		} else if sign != 0 {
			glyphs = append([]int32{11}, glyphs...)
		}
		cw, ch := cell[2], cell[3]
		if !args.rec {
			cw, ch = cell[2]-cell[0]+1, cell[3]-cell[1]+1
		}
		blend := gfx.BlendCopy
		if opcode == 411 {
			blend = gfx.BlendMask
		}
		src, err := m.Sys.Gfx.DC(srcDC)
		if err != nil {
			return NextAdvance, err
		}
		src = src.Clone()
		dst, err := m.Sys.Gfx.DCMut(dstDC)
		if err != nil {
			return NextAdvance, err
		}
		for _, glyph := range glyphs {
			rect := format.NewRect(cell[0]+glyph*xmod, cell[1]+glyph*ymod, cw, ch)
			dst.Blit(src, rect, dx, dy, opacity8(alpha), blend, nil)
			dx += dxmod
			dy += dymod
		}
	// grpCMaskCopy(src, dst, r, g, b[, alpha])
	case opcode == 500:
		srcDC, err := args.int(m, 0)
		if err != nil {
			return NextAdvance, err
		}
		dstDC, err := args.int(m, 1)
		if err != nil {
			return NextAdvance, err
		}
		key, err := args.rgb(m, 2)
		if err != nil {
			return NextAdvance, err
		}
		alpha := int32(255)
		if n > 5 {
			if alpha, err = args.int(m, 5); err != nil {
				return NextAdvance, err
			}
		}
		src, err := m.Sys.Gfx.DC(srcDC)
		if err != nil {
			return NextAdvance, err
		}
		src = src.Clone()
		for i := 0; i+4 <= len(src.RGBA); i += 4 {
			if src.RGBA[i] == key[0] && src.RGBA[i+1] == key[1] && src.RGBA[i+2] == key[2] {
				src.RGBA[i+3] = 0
			}
		}
		dst, err := m.Sys.Gfx.DCMut(dstDC)
		if err != nil {
			return NextAdvance, err
		}
		dst.Blit(src, src.Rect(), 0, 0, opacity8(alpha), gfx.BlendMask, nil)
	// BGCHRKEEP / RECTBGCHRKEEP(sel...): keep the background and the
	// characters as they are; nothing changes on screen. GRPKEEP too.
	case opcode == 78 || opcode == 10:
	// GRPKEEPBACK(sel): the same picture, with the background objects
	// brought forward through the transition.
	case opcode == 11:
		display, err := readDisplay(m, args, 0, n)
		if err != nil {
			return NextAdvance, err
		}
		if timeOverride != nil {
			display.transition.Time = *timeOverride
		}
		if err := openOntoScreen(m, nil, display, false, true); err != nil {
			return NextAdvance, err
		}
	// BANKBANK(source, destination): a whole DC copied.
	case opcode == 17:
		from, err := args.int(m, 0)
		if err != nil {
			return NextAdvance, err
		}
		to, err := args.int(m, 1)
		if err != nil {
			return NextAdvance, err
		}
		surface, err := m.Sys.Gfx.DC(from)
		if err != nil {
			return NextAdvance, err
		}
		if err := m.Sys.Gfx.SetDC(to, surface.Clone()); err != nil {
			return NextAdvance, err
		}
	// PIXELPUT / PIXELSET(x, y, dc, r, g, b)
	case opcode == 34 || opcode == 35:
		x, err := args.int(m, 0)
		if err != nil {
			return NextAdvance, err
		}
		y, err := args.int(m, 1)
		if err != nil {
			return NextAdvance, err
		}
		dc, err := args.int(m, 2)
		if err != nil {
			return NextAdvance, err
		}
		colour, err := args.rgb(m, 3)
		if err != nil {
			return NextAdvance, err
		}
		surface, err := m.Sys.Gfx.DCMut(dc)
		if err != nil {
			return NextAdvance, err
		}
		surface.FillRect(format.NewRect(x, y, 1, 1), colour, 255)
	// ROTATE_GET_DISPERIA(grpRotate's arguments..., x1, y1, x2, y2): the
	// area a rotation would draw on.
	case opcode == 169:
		values, err := grpInts(m, args, 0, 17)
		if err != nil {
			return NextAdvance, err
		}
		srcRect := rectFromValues(values[0:4], args.rec)
		origin := [2]float64{float64(values[4]), float64(values[5])}
		dstRect := rectFromValues(values[7:11], args.rec)
		destOrigin := [2]float64{float64(values[11]), float64(values[12])}
		angle := values[14]
		scale := [2]float64{float64(values[15]), float64(values[16])}
		transform := gfx.NewTransform(origin, destOrigin, float64(angle)/10, [2]float64{scale[0] / 100, scale[1] / 100})
		area := transform.Bounds(srcRect).Intersect(dstRect)
		var out [4]int32
		if args.rec {
			out = [4]int32{area.X, area.Y, area.W, area.H}
		} else {
			out = [4]int32{area.X, area.Y, area.Right() - 1, area.Bottom() - 1}
		}
		for i, value := range out {
			target, err := m.IntTargetParam(command, 18+i)
			if err != nil {
				return NextAdvance, err
			}
			if err := m.SetTarget(target, value); err != nil {
				return NextAdvance, err
			}
		}
	// Masked grpOutline/grpFill (220/221), grpInvert/grpMono/grpColour/
	// grpLight (320..323); 240.. / 340.. use the inverted mask. The mask
	// DC's red channel weighs the effect per pixel.
	case opcode == 220 || opcode == 221 || opcode == 240 || opcode == 241 ||
		(opcode >= 320 && opcode <= 323) || (opcode >= 340 && opcode <= 343):
		anti := opcode == 240 || opcode == 241 || (opcode >= 340 && opcode <= 343)
		base := 200 + opcode%20
		if opcode >= 300 {
			base = 300 + opcode%20
		}
		// Arguments after the DC, and the optional area in front.
		width := int32(2)
		switch base {
		case 200, 201, 302:
			width = 5
		case 303:
			width = 3
		}
		at := 0
		var rect *format.Rect
		if int32(n) >= width+4 {
			r, err := args.rect(m, 0)
			if err != nil {
				return NextAdvance, err
			}
			rect, at = &r, 4
		}
		dc, err := args.int(m, at)
		if err != nil {
			return NextAdvance, err
		}
		maskDC, err := args.int(m, at+int(width)-1)
		if err != nil {
			return NextAdvance, err
		}
		mask, err := m.Sys.Gfx.DC(maskDC)
		if err != nil {
			return NextAdvance, err
		}
		surface, err := m.Sys.Gfx.DC(dc)
		if err != nil {
			return NextAdvance, err
		}
		original := surface.Clone()
		changed := original.Clone()
		area := changed.Rect()
		if rect != nil {
			area = *rect
		}
		switch base {
		case 200, 201:
			colour, err := args.rgb(m, at+1)
			if err != nil {
				return NextAdvance, err
			}
			if base == 200 {
				changed.Outline(area, colour, 255)
			} else {
				changed.FillRect(area, colour, 255)
			}
		case 300:
			changed.Invert(area, 255)
		case 301:
			changed.Mono(area, 255)
		case 302:
			var rgb [3]int32
			for c := 0; c < 3; c++ {
				if rgb[c], err = args.int(m, at+1+c); err != nil {
					return NextAdvance, err
				}
			}
			changed.Colour(area, rgb, 255)
		default:
			level, err := args.int(m, at+1)
			if err != nil {
				return NextAdvance, err
			}
			changed.Colour(area, [3]int32{level, level, level}, 255)
		}
		out := original.Clone()
		area = area.Intersect(out.Rect())
		for y := area.Y; y < area.Bottom(); y++ {
			for x := area.X; x < area.Right(); x++ {
				weight := uint32(mask.Pixel(x, y)[0])
				if anti {
					weight = 255 - weight
				}
				a := original.Pixel(x, y)
				b := changed.Pixel(x, y)
				offset := (int(y)*int(out.Width) + int(x)) * 4
				for c := 0; c < 4; c++ {
					out.RGBA[offset+c] = uint8((uint32(a[c])*(255-weight) + uint32(b[c])*weight) / 255)
				}
			}
		}
		if err := m.Sys.Gfx.SetDC(dc, out); err != nil {
			return NextAdvance, err
		}
	// BOXPIKACHU_OLD(r, g, b, count): the screen blinks, and the game
	// waits for it.
	case opcode == 405:
		colour, err := args.rgb(m, 0)
		if err != nil {
			return NextAdvance, err
		}
		count, err := args.int(m, 3)
		if err != nil {
			return NextAdvance, err
		}
		count = max(count, 1)
		m.Sys.Gfx.Flash = &gfx.Flash{
			Colour: [3]uint8{colour[0], colour[1], colour[2]},
			Start:  m.Sys.Now(),
			Time:   100,
			Count:  uint32(count),
			Blink:  true,
		}
		m.PushLongOp(ForMS(m, 100*count))
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}

// grpZoomOp animates `grpZoom`: the source rectangle grows from->to while the
// picture is scaled into dest on DC 0. Each frame restores the destination
// area first, so frames do not accumulate.
type grpZoomOp struct {
	srcDC  int32
	from   format.Rect
	to     format.Rect
	dest   format.Rect
	time   int32
	start  uint64
	before *gfx.Surface
}

func newGrpZoomOp(m *Machine, srcDC int32, from, to, dest format.Rect, time int32) *grpZoomOp {
	op := &grpZoomOp{srcDC: srcDC, from: from, to: to, dest: dest, time: time, start: m.Sys.Now()}
	if surface, err := m.Sys.Gfx.DC(0); err == nil {
		op.before = surface.Clone()
	}
	return op
}

func (o *grpZoomOp) Name() string { return "grpZoom" }

func (o *grpZoomOp) Step(m *Machine) (bool, error) {
	now := m.Sys.Now()
	progress := 1.0
	if o.time > 0 {
		if now < o.start+uint64(o.time) {
			progress = float64(now-o.start) / float64(o.time)
		}
	}
	src, err := m.Sys.Gfx.DC(o.srcDC)
	if err != nil {
		return false, err
	}
	dc0, err := m.Sys.Gfx.DCMut(0)
	if err != nil {
		return false, err
	}
	if o.before != nil {
		dc0.Blit(o.before, o.dest, o.dest.X, o.dest.Y, 255, gfx.BlendCopy, nil)
	}
	rect := interpolateRect(o.from, o.to, progress)
	dc0.StretchBlit(src, rect, o.dest, 255, gfx.BlendCopy)
	return progress >= 1, nil
}

// interpolateRect moves each edge from a to b by t.
func interpolateRect(a, b format.Rect, t float64) format.Rect {
	mix := func(x, y int32) int32 { return x + int32(float64(y-x)*t) }
	return format.NewRect(
		mix(a.X, b.X), mix(a.Y, b.Y),
		mix(a.W, b.W), mix(a.H, b.H),
	)
}

// grpPanOp animates grpPan/grpShift/grpSlide: the window area of the source
// DC moves from->to on DC 0.
type grpPanOp struct {
	srcDC     int32
	from      [2]int32
	to        [2]int32
	window    format.Rect
	direction int32
	time      int32
	start     uint64
}

func newGrpPanOp(m *Machine, srcDC int32, from, to [2]int32, window format.Rect, direction, time int32) *grpPanOp {
	return &grpPanOp{srcDC: srcDC, from: from, to: to, window: window, direction: direction, time: time, start: m.Sys.Now()}
}

func (o *grpPanOp) Name() string { return "grpPan" }

func (o *grpPanOp) Step(m *Machine) (bool, error) {
	now := m.Sys.Now()
	progress := 1.0
	if o.time > 0 {
		if now < o.start+uint64(o.time) {
			progress = float64(now-o.start) / float64(o.time)
		}
	}
	mix := func(a, b int32) int32 { return a + int32(float64(b-a)*progress) }
	// direction selects the edge for the shift/slide variants; the common
	// motion is the window travelling from a to b.
	_ = o.direction
	src, err := m.Sys.Gfx.DC(o.srcDC)
	if err != nil {
		return false, err
	}
	dst, err := m.Sys.Gfx.DCMut(0)
	if err != nil {
		return false, err
	}
	dst.Blit(src, o.window, mix(o.from[0], o.to[0]), mix(o.from[1], o.to[1]), 255, gfx.BlendCopy, nil)
	return progress >= 1, nil
}
