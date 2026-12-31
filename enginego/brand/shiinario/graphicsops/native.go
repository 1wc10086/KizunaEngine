package graphicsops

import (
	"fmt"

	"kizuna/enginego/brand/shiinario/nativeops"
	"kizuna/enginego/brand/shiinario/render"
	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

type nativeKind uint8

const (
	nativeScale16 nativeKind = iota
	nativeScale32
	nativeScaleArea
	nativeEnlarge16
	nativeEnlarge32
	nativeSubpixel32
	nativeBlur32
)

type nativeSpec struct {
	kind     nativeKind
	scale    int
	opaque   bool
	subpixel render.SubpixelOptions
}

// nativeSpecs is the signature table from ScnVm.NativeKernels.cpp for the
// graphics families this package implements. Signatures are the whole-routine
// SHA-1 hex strings produced by vm.IdentifyRoutine.
var nativeSpecs = map[string]nativeSpec{
	// ScnVm.Subpixel32 (v2.47, v2.50 and the Sis/Camp and Raillore builds).
	"D39944F06B961BEDC6A0F25C3C4F5A87D184E244": {kind: nativeSubpixel32, subpixel: render.SubpixelOptions{BottomTwo: true}},
	"FDDD8FF834069B7A80B9424B868B9D71F6BDD4E8": {kind: nativeSubpixel32, subpixel: render.SubpixelOptions{BottomTwo: true}},
	"637AD9C121DB84FD693D46C61E4FF44814A8A317": {kind: nativeSubpixel32, subpixel: render.SubpixelOptions{BottomTwo: true}},
	"A7DB830A1F217956E69E27B70C2AA00DC6544167": {kind: nativeSubpixel32, subpixel: render.SubpixelOptions{V250: true, BottomTwo: true}},
	"47305BC5708566203ED531C87A4B0B177FA9EC3D": {kind: nativeSubpixel32, subpixel: render.SubpixelOptions{V250: true, BottomTwo: true}},
	"2C8D9AB9900E63A477E3F11747B09773B312EFD1": {kind: nativeSubpixel32, subpixel: render.SubpixelOptions{V250: true, BottomTwo: true}},
	"5E66FE0CE791241C0CD6FE7991B5368C3CC00308": {kind: nativeSubpixel32, subpixel: render.SubpixelOptions{AverageEdge: true, BottomTwo: true}},
	"60F3511CD794A57D2C8AFDC92BFC3D9822298A92": {kind: nativeSubpixel32, subpixel: render.SubpixelOptions{AverageEdge: true, BottomTwo: true}},
	"44E63699447A41599F15C8F84A9A5464F0C0E517": {kind: nativeSubpixel32, subpixel: render.SubpixelOptions{AverageEdge: true}},

	// ScnVm.Enlarge32.
	"67FD294324E188D2D3891314AB51537274147A92": {kind: nativeEnlarge32},
	"5F055480EAF613D53B5AAF6EE2475EA9FF247A76": {kind: nativeEnlarge32},
	"E17C33CA39A48D249E621A1EB13D0FBE757B99D8": {kind: nativeEnlarge32},
	"F420A46FA68357CAF25DF581DD343F81250B5636": {kind: nativeEnlarge32},
	"7F07033B27136BB4DD8136A878743AAE486A98B9": {kind: nativeEnlarge32},
	"3D545DD87ACBF3246E61ECA4D4FFEF7464931B44": {kind: nativeEnlarge32},
	"F7817C5CFB9F8541961DD7DE03D0EC12EE3FF7A2": {kind: nativeEnlarge32},

	// ScnVm.Scale32: the main path and the Can Fes!/Entremets/SSE2 builds.
	"3481E54756B5B7C00408FD13CDD6C7A5F211DC97": {kind: nativeScale32},
	"9122A668741F24CA756ABDBB886B20C41F54CB61": {kind: nativeScale32},
	"B4622533F3686687C2F5D363E992BE9B65E959EB": {kind: nativeScale32},
	"3A1DE43A021F4FED38650FE58BF37857FA1AEED5": {kind: nativeScale32},
	"4A0DB3210D8DF7083329F717514B2B61E42F791F": {kind: nativeScale32},
	"A3DCAB9DFB6CC480BF9F3995AEC7212737E5EB95": {kind: nativeScale32},
	"C1F86E973B6FCA437C503E634C490888735452BF": {kind: nativeScale32},

	// ScnVm.Blur32.
	"1276382986E6312B58F7F1B31302308A07B97B92": {kind: nativeBlur32},
	"CD7D21630A140CC934220F956BB41155BF171ACF": {kind: nativeBlur32},
	"E4A694FDFEB6B98B6B486A905F1B3116D4C4DBA9": {kind: nativeBlur32},
	"1C6CA4B22558BD5DDE1CBD2C2D3FF11E3ED6D1DE": {kind: nativeBlur32},
	"AD91701A1AAD2E04C4C45F84178FDADBBB22B95D": {kind: nativeBlur32},
	"C2A3BC695326D0A369634C6A4922F01C4E93C14C": {kind: nativeBlur32},
	"1D845BAE4B226F73879EBDE7E29E9CF94319678E": {kind: nativeBlur32},
	"CD2ED8094324FB68177405BE5E26B10DFF344877": {kind: nativeBlur32},

	// ScnVm.Scale16 and ScnVm.Enlarge16 (the first v2.49 build's zooms).
	"31DAD459219DC78270C7147720CA1959DFEA5AFB": {kind: nativeScale16},
	"28E03A81F50DA1148767337586B04780E33409B6": {kind: nativeScale16},
	"021A108AD93383E4DFF119DBD1AC39B5083ECE8B": {kind: nativeScale16},
	"27A535558D763B2B8F0008F2476F0FA14EB45AAB": {kind: nativeEnlarge16, scale: 257},
	"1C0B5DBD306E520A9EB62FA41DF3484C397A4C39": {kind: nativeEnlarge16, scale: 257},
	"6B79C9AED739257AEF9BAB0178FF39FFCC84D3E2": {kind: nativeEnlarge16, scale: 257},
	"B36E81F1360892F4CD8E7B6FE2C8AA0765B2FF23": {kind: nativeEnlarge16, scale: 257},
	"91176C1C026354F51ED12B93A2BB29146DD8F02D": {kind: nativeEnlarge16, scale: 257},
	"9DFA1CCFC1A847CDC5187D8F50D2C764D14068DC": {kind: nativeEnlarge16, scale: 257},
	"7D3557134327F511D131356BAA8B0659C3FA3245": {kind: nativeEnlarge16, scale: 257},
	"D6BC2828FE749484BEC89684F01FD4469FF9BA0C": {kind: nativeEnlarge16, scale: 256, opaque: true},
	"0169B9BC91EFAFDFFF4DD7F9D7796D093E121ED9": {kind: nativeEnlarge16, scale: 256, opaque: true},
	"AF7B6BFFD4E08A2B87186278BDAEE944BE215278": {kind: nativeEnlarge16, scale: 256, opaque: true},
	"B5745F19F56244981D895C895BC7568D668802F7": {kind: nativeEnlarge16, scale: 256, opaque: true},
	"39773A9714C8846EA6402C83B201C0FEA2A58775": {kind: nativeEnlarge16, scale: 256},

	// ScnVm.ScaleArea (Miko Dashi and the opaque builds).
	"50C6BCDFA745FC3B3FC7F4785C7C2BC691D7893B": {kind: nativeScaleArea},
	"DE002226CC93F6BF1FDCC5650EA61E0CE00339C7": {kind: nativeScaleArea, opaque: true},
	"3E60D8F60F11B9D53570CAA6049A3FD0D66955B1": {kind: nativeScaleArea, opaque: true},
}

// nativeArgCount returns the number of stack dwords each kernel reads.
func nativeArgCount(kind nativeKind) int {
	switch kind {
	case nativeScale16:
		return 16
	case nativeScale32, nativeEnlarge32:
		return 12
	case nativeScaleArea:
		return 14
	case nativeEnlarge16:
		return 13
	case nativeSubpixel32:
		return 10
	case nativeBlur32:
		return 8
	default:
		return 0
	}
}

func registerNativeCalls(m *runtime.Machine, s *state) {
	// 0276 target: call the embedded x86 routine at target with the stack
	// arguments. OpenShiina replaces hot routines with hand-written C++; this
	// package supplies the graphics subset and leaves everything else as an
	// explicit unsupported-routine error.
	registerIfMissing(m, 0x0276, handler(0x0276, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if len(instruction.Args) < 1 {
			return runtime.StatusScriptError, fmt.Errorf("graphicsops: 0276 has no target")
		}
		target, err := m.Value(task, instruction.Args[0])
		if err != nil {
			return runtime.StatusScriptError, err
		}
		address := uint32(target)
		signature, ok := s.nativeSignatures[address]
		if !ok {
			routine, err := vm.IdentifyRoutine(m.Space(), address)
			if err != nil {
				return runtime.StatusScriptError, err
			}
			signature = routine.Signature
			s.nativeSignatures[address] = signature
		}
			spec, ok := nativeSpecs[signature]
			if !ok {
				if status, err, handled := nativeops.HandleUnregistered(m, task, instruction); handled {
					if err != nil {
						return status, fmt.Errorf("%w: %w", runtime.ErrFatal, err)
					}
					return status, err
				}
				// Native throws for an unrunable routine (ScnVm.Native).
				return runtime.StatusScriptError, fmt.Errorf("%w: graphicsops: embedded x86 routine at %08X (signature %s) is not a CPU graphics or native routine implemented in Go", runtime.ErrFatal, address, signature)
			}
		a, err := nativeArgs(m, task, nativeArgCount(spec.kind))
		if err != nil {
			return runtime.StatusScriptError, err
		}
		switch spec.kind {
		case nativeScale16:
			err = s.scale16(m, a)
		case nativeScale32:
			err = s.scale32(m, a)
		case nativeScaleArea:
			err = s.scaleArea(m, a, spec.opaque)
		case nativeEnlarge16:
			err = s.enlarge16(m, a, spec.scale, spec.opaque)
		case nativeEnlarge32:
			err = s.enlarge32(m, a)
		case nativeSubpixel32:
			err = s.subpixel32(m, a, spec.subpixel)
		case nativeBlur32:
			err = s.blur32(m, a)
		}
		return statusFromErr(err)
	}))
}

func (s *state) scale32(m *runtime.Machine, a []int32) error {
	dst, dstStride := uint32(a[0]), int(a[1])
	dl, dt, dr, db := int(a[2]), int(a[3]), int(a[4]), int(a[5])
	src, srcStride := uint32(a[6]), int(a[7])
	sl, st, sr, sb := int(a[8]), int(a[9]), int(a[10]), int(a[11])
	if dstStride <= 0 || srcStride <= 0 {
		return fmt.Errorf("graphicsops: scale32 stride %d/%d", dstStride, srcStride)
	}
	width, height := dr-dl, db-dt
	sw, sh := sr-sl, sb-st
	if width == 0 || height == 0 || sw == 0 || sh == 0 {
		return nil
	}
	if width < 0 || height < 0 || sw < 0 || sh < 0 || dl < 0 || dt < 0 || sl < 0 || st < 0 {
		return fmt.Errorf("graphicsops: scale32 rectangles %d,%d,%d,%d -> %d,%d,%d,%d", sl, st, sr, sb, dl, dt, dr, db)
	}
	dx0, dy0 := dl>>4, dt>>4
	sx0, sy0 := sl>>4, st>>4
	dstRelL, dstRelT := dl-dx0*16, dt-dy0*16
	leadX := int(uint32(-dstRelL) & 15)
	leadY := int(uint32(-dstRelT) & 15)
	if width < leadX || height < leadY {
		return fmt.Errorf("graphicsops: scale32 destination %dx%d too small for %d/%d", width, height, leadX, leadY)
	}
	cols := (width - leadX) >> 4
	if leadX != 0 {
		cols++
	}
	rows := (height - leadY) >> 4
	if leadY != 0 {
		rows++
	}
	if cols <= 0 || rows <= 0 || cols > 1<<16 || rows > 1<<16 {
		return fmt.Errorf("graphicsops: scale32 output %dx%d", cols, rows)
	}
	srcW := ((sr + 15) >> 4) - sx0
	srcH := ((sb + 15) >> 4) - sy0
	if srcW <= 0 || srcH <= 0 {
		return fmt.Errorf("graphicsops: scale32 source %dx%d", srcW, srcH)
	}
	srcW = stageWidth(srcStride, srcW, 4)
	srcH++
	srcView, err := stageSurface(m, src, srcStride, sx0, sy0, srcW, srcH, 4)
	if err != nil {
		return err
	}
	dstView := render.NewSurfaceStride(cols, rows, 4, cols*4)
	dstRect := render.Rect{
		L: dl - dx0*16, T: dt - dy0*16,
		R: dr - dx0*16, B: db - dy0*16,
	}
	srcRect := render.Rect{
		L: sl - sx0*16, T: st - sy0*16,
		R: sr - sx0*16, B: sb - sy0*16,
	}
	if !render.Scale32(dstView, dstRect, srcView, srcRect, &s.scaleWork) {
		return fmt.Errorf("graphicsops: scale32 rectangles the CPU scaler cannot take")
	}
	return writeStaged(m, dst, dstStride, dx0, dy0, dstView, cols, rows)
}

func (s *state) enlarge32(m *runtime.Machine, a []int32) error {
	dst, dstStride := uint32(a[0]), int(a[1])
	dl, dt, dr, db := int(a[2]), int(a[3]), int(a[4]), int(a[5])
	src, srcStride := uint32(a[6]), int(a[7])
	sl, st, sr, sb := int(a[8]), int(a[9]), int(a[10]), int(a[11])
	if dstStride <= 0 || srcStride <= 0 {
		return fmt.Errorf("graphicsops: enlarge32 stride %d/%d", dstStride, srcStride)
	}
	width, height := dr-dl, db-dt
	if width == 0 || height == 0 || sr-sl == 0 || sb-st == 0 {
		return nil
	}
	if width < 0 || height < 0 || sr < sl || sb < st || width < sr-sl || height < sb-st || dl < 0 || dt < 0 || sl < 0 || st < 0 {
		return fmt.Errorf("graphicsops: enlarge32 rectangles %d,%d,%d,%d -> %d,%d,%d,%d", sl, st, sr, sb, dl, dt, dr, db)
	}
	dx0, dy0 := dl>>4, dt>>4
	sx0, sy0 := sl>>4, st>>4
	dstRelL, dstRelT := dl-dx0*16, dt-dy0*16
	relR, relB := dr-dx0*16, db-dy0*16
	hasLeft := dstRelL&15 != 0
	hasTop := dstRelT&15 != 0
	wholeCols := (relR >> 4) - ((dstRelL + 15) >> 4)
	wholeRows := (relB >> 4) - ((dstRelT + 15) >> 4)
	hasRight := relR&15 != 0
	hasBottom := relB&15 != 0
	cols := boolInt(hasLeft) + wholeCols + boolInt(hasRight)
	rows := boolInt(hasTop) + wholeRows + boolInt(hasBottom)
	if wholeCols <= 0 || wholeRows <= 0 || cols <= 0 || rows <= 0 || cols > 1<<16 || rows > 1<<16 {
		return fmt.Errorf("graphicsops: enlarge32 output %dx%d (whole %dx%d)", cols, rows, wholeCols, wholeRows)
	}
	srcW := ((sr + 15) >> 4) - sx0
	srcH := ((sb + 15) >> 4) - sy0
	if srcW <= 0 || srcH <= 0 {
		return fmt.Errorf("graphicsops: enlarge32 source %dx%d", srcW, srcH)
	}
	srcW = stageWidth(srcStride, srcW, 4)
	srcH++
	srcView, err := stageSurface(m, src, srcStride, sx0, sy0, srcW, srcH, 4)
	if err != nil {
		return err
	}
	dstView := render.NewSurfaceStride(cols, rows, 4, cols*4)
	dstRect := render.Rect{
		L: dstRelL, T: dstRelT, R: relR, B: relB,
	}
	srcRect := render.Rect{
		L: sl - sx0*16, T: st - sy0*16,
		R: sr - sx0*16, B: sb - sy0*16,
	}
	work := &s.enlargeWork
	if !render.Enlarge32(dstView, dstRect, srcView, srcRect, work) {
		return fmt.Errorf("graphicsops: enlarge32 rectangles the CPU scaler cannot take")
	}
	return writeStaged(m, dst, dstStride, dx0, dy0, dstView, cols, rows)
}

func (s *state) subpixel32(m *runtime.Machine, a []int32, opts render.SubpixelOptions) error {
	dst, dstStride := uint32(a[0]), int(a[1])
	dtx, dty := int(a[2]), int(a[3])
	w, h := int(a[4]), int(a[5])
	src, srcStride := uint32(a[6]), int(a[7])
	stx, sty := int(a[8]), int(a[9])
	if dstStride <= 0 || srcStride <= 0 || w <= 0 || h <= 0 {
		return fmt.Errorf("graphicsops: subpixel32 geometry %dx%d stride %d/%d", w, h, dstStride, srcStride)
	}
	if dtx < 0 || dty < 0 || stx < 0 || sty < 0 {
		return fmt.Errorf("graphicsops: subpixel32 positions %d,%d from %d,%d", dtx, dty, stx, sty)
	}
	dx0, dy0 := dtx>>4, dty>>4
	sx0, sy0 := stx>>4, sty>>4
	dstRelL, dstRelT := dtx-dx0*16, dty-dy0*16
	srcRelX, srcRelY := stx-sx0*16, sty-sy0*16
	ax := int(uint32(-dstRelL) & 15)
	ay := int(uint32(-dstRelT) & 15)
	by := int(uint32(-srcRelY) & 15)
	middle := (w - ax) >> 4
	tailX := (w - ax) & 15
	rowsMiddle := (h - ay) >> 4
	tailY := (h - ay) & 15
	srcTailY := (h - by) & 15
	if middle <= 0 || rowsMiddle <= 0 || middle > 1<<16 || rowsMiddle > 1<<16 {
		return fmt.Errorf("graphicsops: subpixel32 empty middle %dx%d", middle, rowsMiddle)
	}
	cols := boolInt(ax != 0) + middle + boolInt(tailX != 0)
	drawn := rowsMiddle
	middleTwo := ay != by
	if opts.V250 && middleTwo && rowsMiddle >= 2 {
		drawn--
	}
	rows := boolInt(ay != 0) + drawn
	if tailY != 0 && !opts.V250 && (tailY <= srcTailY || opts.BottomTwo) {
		rows++
	}
	if cols <= 0 || rows <= 0 {
		return fmt.Errorf("graphicsops: subpixel32 output %dx%d", cols, rows)
	}
	srcW := ((stx + w + 15) >> 4) - sx0
	srcH := ((sty + h + 15) >> 4) - sy0
	if srcW <= 0 {
		srcW = 1
	}
	if srcH <= 0 {
		srcH = 1
	}
	srcW = stageWidth(srcStride, srcW, 4)
	srcH++
	srcView, err := stageSurface(m, src, srcStride, sx0, sy0, srcW, srcH, 4)
	if err != nil {
		return err
	}
	dstView := render.NewSurfaceStride(cols, rows, 4, cols*4)
	dstRect := render.Rect{
		L: dstRelL, T: dstRelT,
		R: dstRelL + w, B: dstRelT + h,
	}
	if !render.Subpixel32(dstView, dstRect, srcView, srcRelX, srcRelY, opts, &s.subpixelWork) {
		return fmt.Errorf("graphicsops: subpixel32 rectangles the CPU scaler cannot take")
	}
	return writeStaged(m, dst, dstStride, dx0, dy0, dstView, cols, rows)
}

func (s *state) blur32(m *runtime.Machine, a []int32) error {
	dst, dstStride := uint32(a[0]), int(a[1])
	w, h := int(a[2]), int(a[3])
	src, srcStride := uint32(a[4]), int(a[5])
	rx, ry := int(a[6]), int(a[7])
	if dstStride <= 0 || srcStride <= 0 || w <= 0 || h <= 0 || rx < 0 || ry < 0 {
		return fmt.Errorf("graphicsops: blur32 geometry %dx%d radii %d/%d", w, h, rx, ry)
	}
	srcView, err := stageSurface(m, src, srcStride, 0, 0, w, h, 4)
	if err != nil {
		return err
	}
	dstView := render.NewSurfaceStride(w, h, 4, w*4)
	if !render.Blur32(dstView, render.RectOf(0, 0, w, h), srcView, rx, ry, &s.blurWork) {
		return fmt.Errorf("graphicsops: blur32 rectangles the CPU filter cannot take")
	}
	return writeStaged(m, dst, dstStride, 0, 0, dstView, w, h)
}
