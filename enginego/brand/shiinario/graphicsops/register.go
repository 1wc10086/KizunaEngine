package graphicsops

import (
	"fmt"
	"math"

	"kizuna/enginego/brand/shiinario/render"
	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

// stackRegion is ScnVm.h's StackRegion. Embedded routines receive their
// arguments at StackAddress(slot, c.Sp): the first dword is l[0].
const stackRegion uint32 = 0x06000000

// state is the per-Machine scratch and GDI state of this family package.
// Register creates one and every registered handler captures it.
type state struct {
	scaleWork    render.ScaleWork
	enlargeWork  render.EnlargeWork
	subpixelWork render.SubpixelWork
	blurWork     render.BlurWork
	rippleWork   render.RippleWork

	scale16Work   scale16Work
	enlarge16Work enlarge16Work
	areaWork  areaWork

	gdiObjects  map[int32]gdiObject
	gdiSelected map[int32]gdiSelection
	nextGdi     int32

	// 01A4 state beyond GDI objects (ScnVm.Gdi.cpp): VirtualAlloc blocks
	// handed out here (the runtime exports no block table), window longs,
	// exe resources found by FindResourceA, the memory-font counter and
	// the GetProcAddress extension table (see dllCall).
	virtualBlocks map[uint32]uint32
	windowLongs   map[[2]int32]int32
	resources     []dllResource
	memoryFonts   int32
	procAddrs     map[procKey]int32

	nativeSignatures map[uint32]string
}

// dllResource is one FindResourceA hit: its bytes in the exe and, once
// LockResource copies them into script memory, that address (0 until then).
type dllResource struct {
	data   []byte
	locked uint32
}

// procKey identifies one fake GetProcAddress result.
type procKey struct {
	handle int32
	name   string
}

type gdiObject struct {
	pen   bool
	color int32
	style int32
	width int32
}

type gdiSelection struct {
	brush int32
	pen   int32
}

// Register installs the missing OpenShiina CPU graphics handlers on m.
// Existing handlers are left alone; the package reports what it added through
// the usual runtime fault path rather than claiming an opcode it did not take.
func Register(m *runtime.Machine) {
	if m == nil {
		return
	}
	s := &state{
		gdiObjects:       make(map[int32]gdiObject),
		gdiSelected:      make(map[int32]gdiSelection),
		nextGdi:          0x00060001,
		virtualBlocks:    make(map[uint32]uint32),
		windowLongs:      make(map[[2]int32]int32),
		procAddrs:        make(map[procKey]int32),
		nativeSignatures: make(map[uint32]string),
	}
	s.gdiObjects[0x00050000] = gdiObject{color: 0xFFFFFF}
	s.gdiObjects[0x00050001] = gdiObject{pen: true, style: 0, width: 1}
	s.gdiObjects[0x00050002] = gdiObject{style: 1}
	s.gdiObjects[0x00050003] = gdiObject{pen: true, style: 5, width: 1}

	registerEffects(m, s)
	registerShapes(m, s)
	registerNativeCalls(m, s)
}

// registerIfMissing installs h for op only when the base machine does not
// already have a handler for the running engine version.
func registerIfMissing(m *runtime.Machine, op uint16, h runtime.Handler) bool {
	if m.HasHandler(op) {
		return false
	}
	m.Register(op, h)
	return true
}

func handler(op uint16, body func(*runtime.Machine, *vm.Task, *vm.Instruction) (runtime.Status, error)) runtime.Handler {
	return func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if instruction == nil {
			return runtime.StatusScriptError, fmt.Errorf("graphicsops: %04X without an instruction", op)
		}
		return body(m, task, instruction)
	}
}

// values evaluates n operands in order. Argument evaluation order matters for
// expressions, so it stays sequential as ScnVm::Value is called.
func values(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction, n int) ([]int32, error) {
	if len(instruction.Args) < n {
		return nil, fmt.Errorf("graphicsops: opcode %04X has %d operands, want %d", instruction.Op, len(instruction.Args), n)
	}
	out := make([]int32, n)
	for i := range out {
		value, err := m.Value(task, instruction.Args[i])
		if err != nil {
			return nil, err
		}
		out[i] = value
	}
	return out, nil
}

func store(m *runtime.Machine, task *vm.Task, operand vm.Operand, value int32) error {
	return m.Store(task, operand, value)
}

// clipRect is FUN_00417790 for a single [l,t,r,b] rectangle clipped to a
// width x height surface. It reports whether anything remains.
func clipRect(r *render.Rect, width, height int) bool {
	if r.L > width || r.T > height {
		return false
	}
	if r.L < 0 {
		if r.R <= 0 {
			return false
		}
		r.L = 0
	}
	if r.T < 0 {
		if r.B <= 0 {
			return false
		}
		r.T = 0
	}
	if r.R > width {
		r.R = width
	}
	if r.B > height {
		r.B = height
	}
	return true
}

// clipRectFollow is FUN_00417790 with a following rectangle, exactly as
// ScnVm::ClipRect: each destination edge moves by the matching source edge.
func clipRectFollow(r, follow *render.Rect, width, height int) bool {
	if r.L > width || r.T > height {
		return false
	}
	if r.L < 0 {
		if r.R <= 0 {
			return false
		}
		follow.L -= r.L
		follow.R -= r.R
		r.L = 0
	}
	if r.T < 0 {
		if r.B <= 0 {
			return false
		}
		follow.T -= r.T
		follow.B -= r.B
		r.T = 0
	}
	if r.R > width {
		r.R = width
	}
	if r.B > height {
		r.B = height
	}
	return true
}

// surface loads a numbered surface and reports its dimensions. A missing or
// malformed descriptor is a no-op, matching the engine's zero-pixel paths.
func surface(m *runtime.Machine, index int32) (*render.Surface, error) {
	if index < 0 {
		return nil, nil
	}
	return m.Surface(int(index))
}

// storeSurface writes pixels back to the script heap so memory-reading
// opcodes see the same bytes.
func storeSurface(m *runtime.Machine, index int32, s *render.Surface) error {
	if s == nil || index < 0 {
		return nil
	}
	return m.StoreSurface(int(index), s)
}

// finishSurface marks the changed region and presents the frame when the
// destination is the display surface.
func finishSurface(m *runtime.Machine, index int32, s *render.Surface, dirty render.Rect) error {
	if s == nil {
		return nil
	}
	dirty = dirty.Clip(s.Width, s.Height)
	if !dirty.IsEmpty() {
		s.MarkDirty(dirty)
	}
	if err := storeSurface(m, index, s); err != nil {
		return err
	}
	if index == m.DisplaySurface() {
		m.ShowFrame()
	}
	return nil
}

// checkSurface loads a surface and returns its descriptor dimensions. It also
// enforces the C++ surface-number range without needing access to runtime's
// private count: SurfaceField fails outside the table.
func checkSurface(m *runtime.Machine, index int32) (*render.Surface, int, int, error) {
	if index < 0 {
		return nil, 0, 0, nil
	}
	width, err := m.SurfaceField(int(index), 7)
	if err != nil {
		return nil, 0, 0, nil
	}
	height, err := m.SurfaceField(int(index), 8)
	if err != nil {
		return nil, 0, 0, nil
	}
	if width == 0 || height == 0 {
		return nil, 0, 0, nil
	}
	s, err := m.Surface(int(index))
	if err != nil || s == nil {
		return nil, 0, 0, err
	}
	return s, int(width), int(height), nil
}

// nativeArg reads one embedded-routine argument. The routines take their
// arguments from the stack top as l[0], l[1], ...
func nativeArg(m *runtime.Machine, task *vm.Task, index int) (int32, error) {
	if task == nil {
		return 0, fmt.Errorf("graphicsops: native call without a task")
	}
	address := vm.Add32(stackRegion,
		uint32(task.Slot)*uint32(vm.StackSize)*4+uint32(task.SP)*4+uint32(index)*4)
	return m.ReadI32(address)
}

func nativeArgs(m *runtime.Machine, task *vm.Task, count int) ([]int32, error) {
	out := make([]int32, count)
	for i := range out {
		value, err := nativeArg(m, task, i)
		if err != nil {
			return nil, err
		}
		out[i] = value
	}
	return out, nil
}

// boolInt converts a predicate to the engine's 0/1 int.
func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// add32 multiplies an offset by a stride and adds it with 32-bit wrapping.
func add32(base uint32, value int64) uint32 {
	return vm.Add32(base, uint32(value))
}

// stageWidth gives a rectangle one extra source pixel when its row pitch
// leaves room, because the zooms may read the pixel just past the right edge.
func stageWidth(stride, width, bpp int) int {
	if width > 0 && stride >= (width+1)*bpp {
		return width + 1
	}
	return width
}

// stageSurface copies a rectangle of script memory into a render.Surface with
// a tight stride. originX/originY are the pixel (0,0) of the staged view.
func stageSurface(m *runtime.Machine, base uint32, stride, originX, originY, width, height, bpp int) (*render.Surface, error) {
	if width <= 0 || height <= 0 || (bpp != 3 && bpp != 4) {
		return nil, fmt.Errorf("graphicsops: staged region %dx%d, %d bpp", width, height, bpp)
	}
	if width > 1<<20 || height > 1<<20 || stride < width*bpp {
		return nil, fmt.Errorf("graphicsops: staged region geometry %dx%d stride %d", width, height, stride)
	}
	s := render.NewSurfaceStride(width, height, bpp, width*bpp)
	rowBytes := width * bpp
	start := add32(base, int64(originY)*int64(stride)+int64(originX)*int64(bpp))
	for y := 0; y < height; y++ {
		at := add32(start, int64(y)*int64(stride))
		data, err := m.ReadBytes(at, int32(rowBytes))
		if err != nil {
			return nil, err
		}
		copy(s.Pix[y*s.Stride:y*s.Stride+rowBytes], data)
	}
	return s, nil
}

// writeStaged copies a staged surface rectangle back to script memory.
func writeStaged(m *runtime.Machine, base uint32, stride, originX, originY int, s *render.Surface, width, height int) error {
	if s == nil || width <= 0 || height <= 0 {
		return nil
	}
	rowBytes := width * s.BPP
	start := add32(base, int64(originY)*int64(stride)+int64(originX)*int64(s.BPP))
	for y := 0; y < height; y++ {
		at := add32(start, int64(y)*int64(stride))
		if err := m.WriteBytes(at, s.Pix[y*s.Stride:y*s.Stride+rowBytes]); err != nil {
			return err
		}
	}
	return nil
}

// pictureFrame resolves a picture frame header and its geometry using the raw
// layout ScnVm.CreatePicture writes.
func pictureFrame(m *runtime.Machine, slot, frame int32) (header uint32, width, height int, ok bool, err error) {
	picture, err := m.Picture(int(slot))
	if err != nil || picture == 0 {
		return 0, 0, 0, false, err
	}
	frames, err := m.ReadU32(vm.Add32(picture, 4))
	if err != nil || uint32(frame) > frames {
		return 0, 0, 0, false, err
	}
	header, err = m.ReadU32(vm.Add32(picture, uint32(8+4*int(frame))))
	if err != nil || header == 0 {
		return 0, 0, 0, false, err
	}
	width32, err := m.ReadU32(header)
	if err != nil {
		return 0, 0, 0, false, err
	}
	height32, err := m.ReadU32(vm.Add32(header, 4))
	if err != nil {
		return 0, 0, 0, false, err
	}
	if width32 > 1<<20 || height32 > 1<<20 {
		return 0, 0, 0, false, fmt.Errorf("graphicsops: picture %d frame %d is %dx%d", slot, frame, width32, height32)
	}
	return header, int(width32), int(height32), true, nil
}

// frameBytes is ScnVm::FrameBytes: the first row's code word is negative for
// four-byte (ABGR) pixels, otherwise three.
func frameBytes(m *runtime.Machine, frame uint32) int {
	row, err := m.ReadU32(vm.Add32(frame, 0x14))
	if err != nil || row == 0 {
		return 3
	}
	code, err := m.ReadI32(row)
	if err != nil {
		return 3
	}
	if code < 0 {
		return 4
	}
	return 3
}

// frameRow returns the address of row y of a frame, or 0.
func frameRow(m *runtime.Machine, frame uint32, y int) (uint32, error) {
	if y < 0 {
		return 0, nil
	}
	address := vm.Add32(frame, uint32(0x14+4*y))
	row, err := m.ReadU32(address)
	if err != nil {
		return 0, err
	}
	return row, nil
}

// floatBits turns an operand's dword into the float the DLL-facing opcodes
// pass as an angle or zoom factor.
func floatBits(v int32) float64 {
	return float64(math.Float32frombits(uint32(v)))
}
