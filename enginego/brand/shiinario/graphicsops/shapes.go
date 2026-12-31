package graphicsops

import (
	"encoding/binary"
	"fmt"
	"time"
	"unicode/utf16"

	"kizuna/enginego/brand/shiinario/fileops"
	"kizuna/enginego/brand/shiinario/render"
	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
	"kizuna/enginego/core/textcodec"
)

func registerShapes(m *runtime.Machine, s *state) {
	// 006F -, v: v = a block of 32-byte face names, an empty one last
	// (ScnVm.Gdi.cpp RegisterGdi, FUN_00415630). Each name is truncated to
	// 31 bytes so its slot keeps a NUL; Allocate zeroes the last slot.
	registerIfMissing(m, 0x006F, handler(0x006F, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if len(instruction.Args) < 2 {
			return runtime.StatusScriptError, fmt.Errorf("graphicsops: 006F has %d operands", len(instruction.Args))
		}
		if _, err := m.Value(task, instruction.Args[0]); err != nil {
			return runtime.StatusScriptError, err
		}
		faces := fixedPitchJapaneseFaces(m)
		block, err := m.Allocate(int32((len(faces) + 1) * 32))
		if err != nil {
			return runtime.StatusScriptError, err
		}
		for k, face := range faces {
			n := len(face)
			if n > 31 {
				n = 31
			}
			if n == 0 {
				continue
			}
			if err := m.WriteBytes(vm.Add32(block, uint32(32*k)), []byte(face[:n])); err != nil {
				return runtime.StatusScriptError, err
			}
		}
		if err := m.Store(task, instruction.Args[1], int32(block)); err != nil {
			return runtime.StatusScriptError, err
		}
		return runtime.StatusOK, nil
	}))

	// 01A4 -, dll, function, arguments..., v: v = dll!function(arguments).
	// ScnVm.Gdi.cpp's DllCall dispatch; the GDI shapes themselves are
	// DibShapes.cpp's GDI-compatible Ellipse.
	registerIfMissing(m, 0x01A4, handler(0x01A4, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if status, err, handled := fileops.HandleCreateDirectory(m, task, instruction); handled {
			return status, err
		}
		if len(instruction.Args) < 4 {
			return runtime.StatusScriptError, fmt.Errorf("graphicsops: 01A4 has %d operands", len(instruction.Args))
		}
		if _, err := m.Value(task, instruction.Args[0]); err != nil {
			return runtime.StatusScriptError, err
		}
		dllAddress, err := m.Value(task, instruction.Args[1])
		if err != nil {
			return runtime.StatusScriptError, err
		}
		functionAddress, err := m.Value(task, instruction.Args[2])
		if err != nil {
			return runtime.StatusScriptError, err
		}
		dll, err := m.ReadString(uint32(dllAddress))
		if err != nil {
			return runtime.StatusScriptError, err
		}
		function, err := m.ReadString(uint32(functionAddress))
		if err != nil {
			return runtime.StatusScriptError, err
		}
		args := make([]int32, len(instruction.Args)-4)
		for i := range args {
			value, err := m.Value(task, instruction.Args[3+i])
			if err != nil {
				return runtime.StatusScriptError, err
			}
			args[i] = value
		}
		result, supported, err := s.dllCall(m, dllName(dll), function, args)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if !supported {
			// Native throws here (ScnVm.Gdi Register 01A4): an unsupported
			// call at boot must stop visibly, not pass over leaving the
			// result variable at whatever the script last stored.
			return runtime.StatusScriptError, fmt.Errorf("%w: graphicsops: scripts call %s!%s, which this package does not implement", runtime.ErrFatal, dll, function)
		}
		if err := m.Store(task, instruction.Args[len(instruction.Args)-1], result); err != nil {
			return runtime.StatusScriptError, err
		}
		return runtime.StatusOK, nil
	}))
}

// dllName lower-cases ASCII like ScnVm::DllName and drops every ".dll"
// occurrence. Shift-JIS trail bytes are left as they are.
func dllName(name string) string {
	lower := make([]byte, 0, len(name))
	for i := 0; i < len(name); i++ {
		b := name[i]
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		lower = append(lower, b)
		// A Shift-JIS lead byte keeps its trail byte as-is.
		if ((b >= 0x81 && b <= 0x9F) || (b >= 0xE0 && b <= 0xFC)) && i+1 < len(name) {
			i++
			lower = append(lower, name[i])
		}
	}
	out := make([]byte, 0, len(lower))
	for i := 0; i < len(lower); {
		if i+4 <= len(lower) && string(lower[i:i+4]) == ".dll" {
			i += 4
			continue
		}
		out = append(out, lower[i])
		i++
	}
	return string(out)
}

// DllCall handles and constants of ScnVm.Gdi.cpp.
const (
	dllWindowHandle   = 0x00010001
	dllLibraryHandle  = 0x10000000
	dllKernel32Module = 0x7C800000
	dllResourceBase   = 0x00080000
	// The script heap regions of runtime/memory.go (not exported): the low
	// heap runs from heapRegion to codeRegion, the large-address-aware high
	// heap from highHeapRegion to highHeapEnd.
	dllHeapRegion     = 0x10000000
	dllHighHeapRegion = 0x90000000
	dllHighHeapEnd    = 0xFF000000
	// Bounds for script-supplied lengths: a bogus huge length must become a
	// script error or an empty answer, never a multi-gigabyte allocation.
	dllMaxStringBytes = 1 << 24
	dllMaxFontBytes   = 1 << 26
)

// dllCall is ScnVm::DllCall (ScnVm.Gdi.cpp:252-670), in the native order:
// the function-only answers (executeAPI, the HID and Steam shims) sit where
// the native chain puts them, so a call under any dll name reaches them.
// handled=false is the native nullopt: the 01A4 handler reports the call
// unsupported, exactly as the native error path does. A few kernel32
// conveniences the native chain lacks (ticks, Sleep, the lstr* string
// functions, fake GetProcAddress results for handles handed out here) are
// answered after the native chain; they are marked as extensions.
func (s *state) dllCall(m *runtime.Machine, dll, function string, a []int32) (int32, bool, error) {
	arg := func(i int) int32 {
		if i < len(a) {
			return a[i]
		}
		return 0
	}
	is := func(d, f string) bool { return dll == d && function == f }

	if is("gdi32", "CreateSolidBrush") {
		return s.newGdiObject(gdiObject{color: arg(0) & 0xFFFFFF}), true, nil
	}
	if is("gdi32", "CreatePen") {
		return s.newGdiObject(gdiObject{pen: true, style: arg(0), width: arg(1), color: arg(2) & 0xFFFFFF}), true, nil
	}
	if is("gdi32", "SelectObject") {
		dc, handle := arg(0), arg(1)
		object, found := s.gdiObjects[handle]
		if !found {
			return 0, true, nil
		}
		brush, pen := int32(0x00050000), int32(0x00050001)
		if selected, ok := s.gdiSelected[dc]; ok {
			brush, pen = selected.brush, selected.pen
		}
		old := brush
		if object.pen {
			old = pen
			pen = handle
		} else {
			brush = handle
		}
		s.gdiSelected[dc] = gdiSelection{brush: brush, pen: pen}
		return old, true, nil
	}
	if is("gdi32", "DeleteObject") {
		handle := arg(0)
		if handle >= 0x00060000 {
			if _, ok := s.gdiObjects[handle]; ok {
				delete(s.gdiObjects, handle)
				return 1, true, nil
			}
		}
		return 0, true, nil
	}
	if is("gdi32", "Ellipse") {
		ok, err := s.gdiEllipse(m, arg(0), int(arg(1)), int(arg(2)), int(arg(3)), int(arg(4)))
		if err != nil {
			return 0, true, err
		}
		if ok {
			return 1, true, nil
		}
		return 0, true, nil
	}
	if is("user32", "GetForegroundWindow") {
		if m.Host().Active() {
			return dllWindowHandle, true, nil
		}
		return 0, true, nil
	}
	if is("user32", "AdjustWindowRect") {
		// The host makes the window around the picture; the rectangle stays.
		return 1, true, nil
	}
	if is("kernel32", "CreateDirectoryA") {
		// Unreachable through the 01A4 handler (fileops records the folder
		// first); kept so a direct dllCall still answers like the native.
		return 1, true, nil
	}
	if is("kernel32", "GlobalMemoryStatusEx") {
		p := uint32(arg(0))
		laa := s.largeAddressAware(m)
		if err := m.WriteU32(at32(p, 4), 25); err != nil {
			return 0, true, err
		}
		if err := writeU64At(m, at32(p, 8), uint64(8)<<30); err != nil {
			return 0, true, err
		}
		if err := writeU64At(m, at32(p, 16), uint64(6)<<30); err != nil {
			return 0, true, err
		}
		if err := writeU64At(m, at32(p, 24), uint64(16)<<30); err != nil {
			return 0, true, err
		}
		if err := writeU64At(m, at32(p, 32), uint64(12)<<30); err != nil {
			return 0, true, err
		}
		top := uint64(0x7FFE0000)
		if laa {
			top = 0xFFFE0000
		}
		if err := writeU64At(m, at32(p, 40), top); err != nil {
			return 0, true, err
		}
		if err := writeU64At(m, at32(p, 48), uint64(s.dllHeapFree(m))); err != nil {
			return 0, true, err
		}
		if err := writeU64At(m, at32(p, 56), 0); err != nil {
			return 0, true, err
		}
		return 1, true, nil
	}
	if is("kernel32", "GetSystemInfo") {
		p := uint32(arg(0))
		maxAddr := uint32(0x7FFEFFFF)
		if s.largeAddressAware(m) {
			maxAddr = 0xFFFEFFFF
		}
		for _, w := range []struct {
			off   uint32
			value uint32
		}{{0, 0}, {4, 4096}, {8, 0x10000}, {12, maxAddr}, {16, 15}, {20, 4}, {24, 586}, {28, 0x10000}} {
			if err := m.WriteU32(at32(p, w.off), w.value); err != nil {
				return 0, true, err
			}
		}
		if err := m.WriteU16(at32(p, 32), 6); err != nil {
			return 0, true, err
		}
		if err := m.WriteU16(at32(p, 34), 0); err != nil {
			return 0, true, err
		}
		return 0, true, nil
	}
	if is("kernel32", "VirtualAlloc") {
		// Address, size, type, protection: a block of the script heap
		// (zeroed), 0 when there is no room; a given address must already
		// be a block handed out here that covers the request.
		if arg(0) != 0 {
			if start, size, ok := s.virtualBlockAt(uint32(arg(0))); ok &&
				uint64(uint32(arg(0)))+uint64(uint32(arg(1))) <= uint64(start)+uint64(size) {
				return arg(0), true, nil
			}
			return 0, true, nil
		}
		size := (uint32(arg(1)) + 0xFFF) &^ 0xFFF
		if size > 0x7FFFFFFF {
			return 0, true, nil
		}
		at, ok := m.TryAllocate(int32(size))
		if !ok {
			return 0, true, nil
		}
		s.virtualBlocks[at] = size
		return int32(at), true, nil
	}
	if is("kernel32", "VirtualFree") {
		// Address, size, type: MEM_RELEASE (0x8000) gives the block back;
		// anything else leaves it (memory is taken as it is written). The
		// runtime exports no IsBlock, so only blocks handed out here are
		// recognized; other starts answer 0 where the native answers 1.
		if arg(2)&0x8000 != 0 {
			at := uint32(arg(0))
			if _, ok := s.virtualBlocks[at]; !ok {
				return 0, true, nil
			}
			delete(s.virtualBlocks, at)
			m.Free(at)
		}
		return 1, true, nil
	}
	if is("kernel32", "VirtualQuery") {
		// Address, MEMORY_BASIC_INFORMATION, its size (28): the block the
		// address is in, else the free room up to the next block. Only our
		// VirtualAlloc blocks are known (see VirtualFree).
		address := uint32(arg(0))
		info := uint32(arg(1))
		top := uint32(0x7FFF0000)
		if s.largeAddressAware(m) {
			top = 0xFFFF0000
		}
		if arg(2) < 28 || address >= top {
			return 0, true, nil
		}
		page := address &^ 0xFFF
		type region struct{ off, value uint32 }
		var fields []region
		if start, size, ok := s.virtualBlockAt(address); ok {
			fields = []region{{0, page}, {4, start}, {8, 4},
				{12, start + size - page}, {16, 0x1000}, {20, 4}, {24, 0x20000}}
		} else {
			end := top
			if next, ok := s.nextVirtualBlock(address); ok {
				end = next
			}
			span := end - page
			if span < 0x1000 {
				span = 0x1000
			}
			fields = []region{{0, page}, {4, 0}, {8, 0}, {12, span}, {16, 0x10000}, {20, 1}, {24, 0}}
		}
		for _, w := range fields {
			if err := m.WriteU32(at32(info, w.off), w.value); err != nil {
				return 0, true, err
			}
		}
		return 28, true, nil
	}
	if is("gdi32", "AddFontMemResourceEx") {
		// Font file, size, -, count pointer: fonts of a file the scripts
		// loaded, for this game's text alone. The Go Host has no font
		// backend yet, so without an extending Host this answers 0
		// exactly as the native does when it has no Fonts().
		fonts, ok := m.Host().(memoryFontHost)
		if arg(0) == 0 || arg(1) <= 0 || arg(1) > dllMaxFontBytes || !ok {
			return 0, true, nil
		}
		file, err := m.ReadBytes(uint32(arg(0)), arg(1))
		if err != nil {
			return 0, true, err
		}
		count := fonts.AddMemoryFonts(file)
		if arg(3) != 0 {
			if err := m.WriteU32(uint32(arg(3)), uint32(count)); err != nil {
				return 0, true, err
			}
		}
		if count <= 0 {
			return 0, true, nil
		}
		s.memoryFonts++
		return 0x00070000 + s.memoryFonts, true, nil
	}
	if is("user32", "UpdateWindow") {
		// The game window paints now where it is invalid (as 07D1); a
		// control has nothing drawn.
		if arg(0) == 0 || arg(0) == dllWindowHandle {
			m.PaintWindow()
		}
		return 1, true, nil
	}
	if is("user32", "ShowWindow") {
		return 1, true, nil
	}
	if is("user32", "SetForegroundWindow") {
		return 1, true, nil
	}
	if is("user32", "GetWindowLongA") {
		if kept, ok := s.windowLongs[[2]int32{arg(0), arg(1)}]; ok {
			return kept, true, nil
		}
		if arg(1) == -16 { // GWL_STYLE
			return 0x14CB0000, true, nil
		}
		return 0, true, nil
	}
	if is("user32", "SetWindowLongA") {
		key := [2]int32{arg(0), arg(1)}
		old, ok := s.windowLongs[key]
		if !ok && arg(1) == -16 {
			old = 0x14CB0000
		}
		s.windowLongs[key] = arg(2)
		return old, true, nil
	}
	if is("user32", "GetClientRect") {
		// The window's inside: the picture.
		r := uint32(arg(1))
		cfg := m.Config()
		for _, w := range []struct {
			off   uint32
			value uint32
		}{{0, 0}, {4, 0}, {8, uint32(cfg.ScreenWidth)}, {12, uint32(cfg.ScreenHeight)}} {
			if err := m.WriteU32(at32(r, w.off), w.value); err != nil {
				return 0, true, err
			}
		}
		return 1, true, nil
	}
	if is("user32", "ClientToScreen") {
		// The window's inside is at (0,0) of the screen: the point stays.
		return 1, true, nil
	}
	if is("kernel32", "GetDiskFreeSpaceExA") {
		// A disk of 256 GB with 64 GB free, where each pointer is not null.
		for _, w := range []struct {
			ptr   int32
			value uint64
		}{{arg(1), uint64(64) << 30}, {arg(2), uint64(256) << 30}, {arg(3), uint64(64) << 30}} {
			if w.ptr != 0 {
				if err := writeU64At(m, uint32(w.ptr), w.value); err != nil {
					return 0, true, err
				}
			}
		}
		return 1, true, nil
	}
	if is("kernel32", "GetModuleFileNameA") {
		// The game's .exe by its bare name in the game folder (the name
		// the file opcodes read back). Without an exe-name Host export
		// there is none to answer, as the native answers 0.
		buffer, size := arg(1), arg(2)
		exe, ok := exeFileNameOf(m)
		if buffer == 0 || size <= 0 || !ok {
			return 0, true, nil
		}
		fileops.MarkModuleFile(m, exe)
		n := len(exe)
		if limit := int(size) - 1; n > limit {
			n = limit
		}
		if n > 0 {
			if err := m.WriteBytes(uint32(buffer), []byte(exe[:n])); err != nil {
				return 0, true, err
			}
		}
		if err := m.WriteByte(at32(uint32(buffer), uint32(n)), 0); err != nil {
			return 0, true, err
		}
		return int32(n), true, nil
	}
	if is("user32", "GetSystemMetrics") {
		return systemMetric(arg(0)), true, nil
	}
	if is("user32", "DrawMenuBar") || is("user32", "ModifyMenuA") || is("user32", "SetMenuItemInfoW") {
		// The window has no menu bar here: done.
		return 1, true, nil
	}
	if is("user32", "GetMessageExtraInfo") {
		// The message came from a mouse, not from a pen or a finger.
		return 0, true, nil
	}
	if is("kernel32", "LoadLibraryA") {
		// No library loads; one in the game's folder seems to (a handle),
		// so that its functions below answer. plugin.dll is no file: its
		// executable makes it as it runs.
		name, err := m.ReadString(uint32(arg(0)))
		if err != nil {
			return 0, true, err
		}
		if _, loose := m.Host().LooseFileSize(name); loose || equalFoldASCII(name, "plugin.dll") {
			return dllLibraryHandle, true, nil
		}
		return 0, true, nil
	}
	if function == "executeAPI" {
		return 0, true, nil
	}
	if is("kernel32", "FreeLibrary") {
		return 1, true, nil
	}
	// HID_ONAHOLE.dll as it is without its device: version 1.0, no device.
	if function == "onahoDLLVer" {
		return 0x10000, true, nil
	}
	if function == "onahoInit" || function == "onahoEnd" || function == "onahoSetLevel" || function == "onahoSetPattern" {
		return 0, true, nil
	}
	// Libra of the Vampire Princess's Steam shim: played without Steam.
	if function == "steamInit" || function == "steamDebugMode" || function == "steamRunCallbacks" ||
		function == "steamSetAchievement" || function == "steamResetAchievement" || function == "steamEnd" {
		return 1, true, nil
	}
	if is("kernel32", "GetVersionExA") {
		// OSVERSIONINFOA as Windows 8+ give a program without a manifest:
		// 6.2, build 9200, NT.
		p := uint32(arg(0))
		size, err := m.ReadI32(p)
		if err != nil {
			return 0, true, err
		}
		for k := int32(4); k < size && k < 156; k++ {
			if err := m.WriteByte(at32(p, uint32(k)), 0); err != nil {
				return 0, true, err
			}
		}
		for _, w := range []struct {
			off   uint32
			value uint32
		}{{4, 6}, {8, 2}, {12, 9200}, {16, 2}} {
			if err := m.WriteU32(at32(p, w.off), w.value); err != nil {
				return 0, true, err
			}
		}
		return 1, true, nil
	}
	if is("kernel32", "GetModuleHandleA") {
		// Pillagers of Raillore asks whether kernel32 is there.
		name, err := m.ReadString(uint32(arg(0)))
		if err != nil {
			return 0, true, err
		}
		if equalFoldASCII(name, "kernel32.dll") {
			return dllKernel32Module, true, nil
		}
		return 0, true, nil
	}
	if is("kernel32", "GetProcAddress") {
		// Native: only kernel32!IsWow64Process. Extension (below the
		// native chain's answer): handles handed out here get a stable
		// fake address per name, so scripts that resolve then call a
		// function we admitted at LoadLibraryA do not fault on a 0.
		if arg(0) == dllKernel32Module {
			name, err := m.ReadString(uint32(arg(1)))
			if err != nil {
				return 0, true, err
			}
			if name == "IsWow64Process" {
				return dllKernel32Module + 0x1000, true, nil
			}
			return s.fakeProcAddress(arg(0), name), true, nil
		}
		if arg(0) == dllLibraryHandle {
			name, err := m.ReadString(uint32(arg(1)))
			if err != nil {
				return 0, true, err
			}
			return s.fakeProcAddress(arg(0), name), true, nil
		}
		return 0, true, nil
	}
	if is("kernel32", "GetCurrentProcess") {
		return -1, true, nil
	}
	if is("kernel32", "IsWow64Process") {
		if arg(1) != 0 {
			if err := m.WriteU32(uint32(arg(1)), 1); err != nil {
				return 0, true, err
			}
		}
		return 1, true, nil
	}
	// RIOSUB.DLL's DXGI presentation does not start; scripts draw without it.
	if is("riosub", "rsDXGIStart") || is("riosub", "rsDXGIEnd") || is("riosub", "rsDXGIWaitForVBlank") {
		return 0, true, nil
	}
	if is("riosub", "rsS25ChangeHSL") {
		// Pixels, width, height, stride, hue (unused), saturation, light.
		if err := s.rioApply(m, arg(0), arg(1), arg(2), arg(3), func(surf *render.Surface) {
			render.RioChangeHsl(surf, int(arg(5)), int(arg(6)))
		}); err != nil {
			return 0, true, err
		}
		return 0, true, nil
	}
	if is("riosub", "rsS25ChangeColorBalance") {
		if err := s.rioApply(m, arg(0), arg(1), arg(2), arg(3), func(surf *render.Surface) {
			render.RioChangeColorBalance(surf, int(arg(4)), int(arg(5)), int(arg(6)), int(arg(7)))
		}); err != nil {
			return 0, true, err
		}
		return 0, true, nil
	}
	if is("riosub", "rsS25ChangeCBHSL") {
		// Pixels, width, height, stride, red, green, blue, mode, hue
		// (unused), saturation, light.
		if err := s.rioApply(m, arg(0), arg(1), arg(2), arg(3), func(surf *render.Surface) {
			render.RioChangeCbHsl(surf, int(arg(4)), int(arg(5)), int(arg(6)), int(arg(7)), int(arg(9)), int(arg(10)))
		}); err != nil {
			return 0, true, err
		}
		return 0, true, nil
	}
	if is("riosub", "rsDialogViewText") {
		// Window, title, text, ?: a dialog showing a text file, in the
		// host's message box with the file's name as its title. The
		// length the native takes from its file-size table is not
		// exported; the string length is the same bytes up to the NUL.
		text := uint32(arg(2))
		length, err := m.StringLength(text)
		if err != nil {
			return 0, true, err
		}
		bytes, err := m.ReadBytes(text, length)
		if err != nil {
			return 0, true, err
		}
		for len(bytes) > 0 && bytes[len(bytes)-1] == 0 {
			bytes = bytes[:len(bytes)-1]
		}
		title, err := m.ReadString(uint32(arg(1)))
		if err != nil {
			return 0, true, err
		}
		m.Host().MessageBox(string(bytes), title, 0)
		return 1, true, nil
	}
	if is("kernel32", "FindResourceA") {
		// Module (0 or the game's own), name id, type id: one resource of
		// the game's executable, read from the file; a handle, 0 if none.
		if arg(1) <= 0 || arg(1) > 0xFFFF || arg(2) <= 0 || arg(2) > 0xFFFF {
			return 0, true, nil
		}
		data, ok := exeResourceOf(m, arg(1), arg(2))
		if !ok {
			return 0, true, nil
		}
		s.resources = append(s.resources, dllResource{data: data})
		return dllResourceBase + int32(len(s.resources)), true, nil
	}
	if is("kernel32", "SizeofResource") {
		if r := s.resourceAt(arg(1)); r != nil {
			return int32(len(r.data)), true, nil
		}
		return 0, true, nil
	}
	if is("kernel32", "LoadResource") {
		if s.resourceAt(arg(1)) != nil {
			return arg(1), true, nil
		}
		return 0, true, nil
	}
	if is("kernel32", "LockResource") {
		// The resource's bytes in the scripts' memory (copied there once).
		r := s.resourceAt(arg(0))
		if r == nil {
			return 0, true, nil
		}
		if r.locked == 0 {
			at, err := m.AllocateCopy(r.data)
			if err != nil {
				return 0, true, err
			}
			r.locked = at
		}
		return int32(r.locked), true, nil
	}
	if is("shlwapi", "PathStripPathA") {
		// What follows the last '\', '/' or ':' moved to the start, in
		// place; Shift-JIS lead bytes take their next byte with them.
		path := uint32(arg(0))
		length, err := m.StringLength(path)
		if err != nil {
			return 0, true, err
		}
		bytes, err := m.ReadBytes(path, length)
		if err != nil {
			return 0, true, err
		}
		name := 0
		for i := 0; i < len(bytes); {
			b := bytes[i]
			if isSjisLeadByte(b) {
				i++
				if i >= len(bytes) {
					break
				}
				i++
				continue
			}
			if b == '\\' || b == '/' || b == ':' {
				name = i + 1
			}
			i++
		}
		if name != 0 {
			if err := m.MoveMemory(path, at32(path, uint32(name)), length-int32(name)+1); err != nil {
				return 0, true, err
			}
		}
		return 0, true, nil
	}
	if is("kernel32", "MultiByteToWideChar") {
		// Code page, flags, string, bytes (-1: up to its 0, which counts),
		// out, out size. Only CP932 (the system's pages) and 65001.
		length := arg(3)
		if length < 0 {
			n, err := m.StringLength(uint32(arg(2)))
			if err != nil {
				return 0, true, err
			}
			length = n
		}
		if length < 0 || length > dllMaxStringBytes {
			return 0, true, fmt.Errorf("graphicsops: MultiByteToWideChar length %d", length)
		}
		raw, err := m.ReadBytes(uint32(arg(2)), length)
		if err != nil {
			return 0, true, err
		}
		runes, err := decodeCodePageRunes(arg(0), raw)
		if err != nil {
			return 0, true, err
		}
		units := utf16.Encode(runes)
		if arg(3) < 0 {
			units = append(units, 0)
		}
		if arg(5) == 0 {
			return int32(len(units)), true, nil
		}
		if arg(5) < int32(len(units)) {
			return 0, true, nil
		}
		if err := writeWideUnits(m, uint32(arg(4)), units); err != nil {
			return 0, true, err
		}
		return int32(len(units)), true, nil
	}
	if is("kernel32", "WideCharToMultiByte") {
		// Code page, flags, string, characters (-1: up to its 0, which
		// counts), out, out size, default character, used-default flag.
		length := arg(3)
		if length < 0 {
			n, err := wideLength(m, uint32(arg(2)))
			if err != nil {
				return 0, true, err
			}
			length = int32(n)
		}
		if length < 0 || length > dllMaxStringBytes/2 {
			return 0, true, fmt.Errorf("graphicsops: WideCharToMultiByte length %d", length)
		}
		units, err := readWideUnits(m, uint32(arg(2)), int(length))
		if err != nil {
			return 0, true, err
		}
		bytes, err := encodeCodePageBytes(arg(0), units)
		if err != nil {
			return 0, true, err
		}
		if arg(3) < 0 {
			bytes = append(bytes, 0)
		}
		if arg(5) == 0 {
			return int32(len(bytes)), true, nil
		}
		if arg(5) < int32(len(bytes)) {
			return 0, true, nil
		}
		if err := m.WriteBytes(uint32(arg(4)), bytes); err != nil {
			return 0, true, err
		}
		if arg(7) != 0 {
			if err := m.WriteU32(uint32(arg(7)), 0); err != nil {
				return 0, true, err
			}
		}
		return int32(len(bytes)), true, nil
	}

	// Extensions beyond the native chain (the native answers "not
	// supported yet" here): the tick clock and wall time scripts poll,
	// Sleep as a no-op (the frame scheduler owns real waiting), and the
	// kernel32 string helpers operating on script memory in place.
	if is("kernel32", "GetTickCount") || is("kernel32", "GetTickCount64") {
		return int32(m.ClockMs()), true, nil
	}
	if is("kernel32", "Sleep") {
		return 0, true, nil
	}
	if is("kernel32", "GetLocalTime") || is("kernel32", "GetSystemTime") {
		t := time.Now()
		if function == "GetSystemTime" {
			t = t.UTC()
		}
		fields := []uint16{uint16(t.Year()), uint16(t.Month()), uint16(t.Weekday()),
			uint16(t.Day()), uint16(t.Hour()), uint16(t.Minute()), uint16(t.Second()),
			uint16(t.Nanosecond() / 1e6)}
		for i, v := range fields {
			if err := m.WriteU16(at32(uint32(arg(0)), uint32(2*i)), v); err != nil {
				return 0, true, err
			}
		}
		return 0, true, nil
	}
	if is("kernel32", "GetCurrentProcessId") || is("kernel32", "GetCurrentThreadId") {
		return 1, true, nil
	}
	if is("kernel32", "lstrlenA") {
		n, err := m.StringLength(uint32(arg(0)))
		if err != nil {
			return 0, true, err
		}
		return n, true, nil
	}
	if is("kernel32", "lstrlenW") {
		n, err := wideLength(m, uint32(arg(0)))
		if err != nil {
			return 0, true, err
		}
		return int32(n), true, nil
	}
	if is("kernel32", "lstrcpyA") {
		n, err := m.StringLength(uint32(arg(1)))
		if err != nil {
			return 0, true, err
		}
		data, err := m.ReadBytes(uint32(arg(1)), n)
		if err != nil {
			return 0, true, err
		}
		if err := m.WriteBytes(uint32(arg(0)), data); err != nil {
			return 0, true, err
		}
		if err := m.WriteByte(at32(uint32(arg(0)), uint32(n)), 0); err != nil {
			return 0, true, err
		}
		return arg(0), true, nil
	}
	if is("kernel32", "lstrcpyW") {
		n, err := wideLength(m, uint32(arg(1)))
		if err != nil {
			return 0, true, err
		}
		units, err := readWideUnits(m, uint32(arg(1)), n)
		if err != nil {
			return 0, true, err
		}
		if err := writeWideUnits(m, uint32(arg(0)), units); err != nil {
			return 0, true, err
		}
		if err := m.WriteU16(at32(uint32(arg(0)), uint32(2*n)), 0); err != nil {
			return 0, true, err
		}
		return arg(0), true, nil
	}
	if is("kernel32", "lstrcatA") {
		dst, err := m.StringLength(uint32(arg(0)))
		if err != nil {
			return 0, true, err
		}
		src, err := m.StringLength(uint32(arg(1)))
		if err != nil {
			return 0, true, err
		}
		data, err := m.ReadBytes(uint32(arg(1)), src)
		if err != nil {
			return 0, true, err
		}
		at := at32(uint32(arg(0)), uint32(dst))
		if err := m.WriteBytes(at, data); err != nil {
			return 0, true, err
		}
		if err := m.WriteByte(at32(at, uint32(src)), 0); err != nil {
			return 0, true, err
		}
		return arg(0), true, nil
	}
	if is("kernel32", "lstrcatW") {
		dst, err := wideLength(m, uint32(arg(0)))
		if err != nil {
			return 0, true, err
		}
		src, err := wideLength(m, uint32(arg(1)))
		if err != nil {
			return 0, true, err
		}
		units, err := readWideUnits(m, uint32(arg(1)), src)
		if err != nil {
			return 0, true, err
		}
		at := at32(uint32(arg(0)), uint32(2*dst))
		if err := writeWideUnits(m, at, units); err != nil {
			return 0, true, err
		}
		if err := m.WriteU16(at32(at, uint32(2*src)), 0); err != nil {
			return 0, true, err
		}
		return arg(0), true, nil
	}
	if is("kernel32", "lstrcmpA") || is("kernel32", "lstrcmpiA") {
		n, err := m.CompareStrings(uint32(arg(0)), uint32(arg(1)), function == "lstrcmpiA")
		if err != nil {
			return 0, true, err
		}
		return n, true, nil
	}

	return 0, false, nil
}

// at32 is address+offset with the engine's 32-bit wrap.
func at32(address, offset uint32) uint32 { return vm.Add32(address, offset) }

// writeU64At writes a little-endian 64-bit value (two dwords, low first).
func writeU64At(m *runtime.Machine, address uint32, value uint64) error {
	if err := m.WriteU32(address, uint32(value)); err != nil {
		return err
	}
	return m.WriteU32(at32(address, 4), uint32(value>>32))
}

func (s *state) largeAddressAware(m *runtime.Machine) bool {
	return m.Config().LargeAddressAware
}

// dllHeapFree is ScnVm::HeapFree over the heap this package handed out with
// VirtualAlloc. The runtime exports no heap-in-use counter, so memory other
// opcodes allocated is not subtracted; the scripts' own probe loop (step
// VirtualAlloc down until one fits) absorbs the difference.
func (s *state) dllHeapFree(m *runtime.Machine) int64 {
	free := int64(vm.CodeRegion) - int64(dllHeapRegion)
	if s.largeAddressAware(m) {
		free += int64(dllHighHeapEnd) - int64(dllHighHeapRegion)
	}
	var inUse int64
	for _, size := range s.virtualBlocks {
		inUse += int64(size)
	}
	return free - inUse
}

func (s *state) virtualBlockAt(address uint32) (start, size uint32, ok bool) {
	for blockStart, blockSize := range s.virtualBlocks {
		if address-blockStart < blockSize {
			return blockStart, blockSize, true
		}
	}
	return 0, 0, false
}

func (s *state) nextVirtualBlock(address uint32) (uint32, bool) {
	var next uint32
	found := false
	for start := range s.virtualBlocks {
		if start >= address && (!found || start < next) {
			next, found = start, true
		}
	}
	return next, found
}

func (s *state) resourceAt(handle int32) *dllResource {
	index := int(handle - dllResourceBase)
	if index < 1 || index > len(s.resources) {
		return nil
	}
	return &s.resources[index-1]
}

// fakeProcAddress hands out a stable fake address per (handle, name).
func (s *state) fakeProcAddress(handle int32, name string) int32 {
	if s.procAddrs == nil {
		s.procAddrs = make(map[procKey]int32)
	}
	key := procKey{handle: handle, name: name}
	if at, ok := s.procAddrs[key]; ok {
		return at
	}
	at := 0x7C810000 + int32(len(s.procAddrs))*0x10
	s.procAddrs[key] = at
	return at
}

// systemMetric is ScnVm.Menus.cpp's GetSystemMetrics answer for a
// 1920x1080 screen (09DD reads the same table).
func systemMetric(index int32) int32 {
	switch index {
	case 0, 16:
		return 1920
	case 1:
		return 1080
	case 17:
		return 1080 - 23
	case 4:
		return 23
	case 5, 6:
		return 1
	case 7, 8:
		return 3
	case 15:
		return 20
	case 32, 33:
		return 4
	default:
		return 0
	}
}

// equalFoldASCII compares with ASCII case folding only. It is used against
// pure-ASCII targets ("plugin.dll", "kernel32.dll"), where the native
// SjisEqualsIgnoreCase folds the same bytes.
func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

func isSjisLeadByte(b byte) bool {
	return (b >= 0x81 && b <= 0x9F) || (b >= 0xE0 && b <= 0xFC)
}

// memoryFontHost is the optional Host extension behind AddFontMemResourceEx
// (the native Fonts()->AddMemoryFonts). The runtime Host does not require
// it; without it the call answers 0.
type memoryFontHost interface {
	AddMemoryFonts(data []byte) int
}

// fontFacesHost is the optional Host extension behind 006F (the native
// Fonts()->FixedPitchJapaneseFaces, CP932 names as Go strings).
type fontFacesHost interface {
	FixedPitchJapaneseFaces() []string
}

// exeFileNameHost is the optional Host extension behind GetModuleFileNameA
// and FindResourceA (the native ExeFileName).
type exeFileNameHost interface {
	ExeFileName() (string, bool)
}

// executableCopyHost is the optional Host extension for the exe copy kept
// in the game's archives (the native ExecutableCopy).
type executableCopyHost interface {
	ExecutableCopy(name string) ([]byte, bool)
}

func exeFileNameOf(m *runtime.Machine) (string, bool) {
	if host, ok := m.Host().(exeFileNameHost); ok {
		return host.ExeFileName()
	}
	return "", false
}

func exeBytesOf(m *runtime.Machine, name string) ([]byte, bool) {
	if host, ok := m.Host().(executableCopyHost); ok {
		if data, found := host.ExecutableCopy(name); found {
			return data, true
		}
	}
	return m.Host().ReadLooseFile(name)
}

// exeResourceOf is ScnVm::ExeResource: the resource of the game's
// executable with the given type and name ids (its first language), read
// from the file as data. Bounds-checked throughout; any malformed offset
// is simply "no resource", as the native's out_of_range catch makes it.
func exeResourceOf(m *runtime.Machine, nameID, typeID int32) ([]byte, bool) {
	name, ok := exeFileNameOf(m)
	if !ok {
		return nil, false
	}
	pe, ok := exeBytesOf(m, name)
	if !ok || len(pe) <= 0x40 {
		return nil, false
	}
	header, ok := peI32(pe, 0x3C)
	if !ok || header <= 0 {
		return nil, false
	}
	sections, ok1 := peU16(pe, int(header)+6)
	optional := int(header) + 0x18
	headerSize, ok2 := peU16(pe, int(header)+0x14)
	if !ok1 || !ok2 {
		return nil, false
	}
	rootRVA, ok := peI32(pe, optional+96+2*8)
	if !ok {
		return nil, false
	}
	offset := func(rva int32) (int, bool) {
		for s := 0; s < int(sections); s++ {
			at := optional + int(headerSize) + 40*s
			va, ok1 := peI32(pe, at+12)
			rawSize, ok2 := peI32(pe, at+8)
			virtSize, ok3 := peI32(pe, at+16)
			rawAt, ok4 := peI32(pe, at+20)
			if !ok1 || !ok2 || !ok3 || !ok4 {
				return 0, false
			}
			size := rawSize
			if virtSize > size {
				size = virtSize
			}
			if rva >= va && int64(rva)-int64(va) < int64(size) {
				return int(int64(rva) - int64(va) + int64(rawAt)), true
			}
		}
		return 0, false
	}
	entry := func(directory int, id int32, hasID bool) (int32, bool) {
		named, ok1 := peU16(pe, directory+12)
		ids, ok2 := peU16(pe, directory+14)
		if !ok1 || !ok2 {
			return 0, false
		}
		for e := 0; e < int(named)+int(ids); e++ {
			at := directory + 16 + 8*e
			name0, ok := peI32(pe, at)
			if !ok {
				return 0, false
			}
			if !hasID || name0 == id {
				return peI32(pe, at+4)
			}
		}
		return 0, false
	}
	root, ok := offset(rootRVA)
	if !ok {
		return nil, false
	}
	types, ok := entry(root, typeID, true)
	if !ok || types >= 0 {
		return nil, false
	}
	names, ok := entry(root+int(types&0x7FFFFFFF), nameID, true)
	if !ok || names >= 0 {
		return nil, false
	}
	language, ok := entry(root+int(names&0x7FFFFFFF), 0, false)
	if !ok || language < 0 {
		return nil, false
	}
	dataAt := root + int(language)
	rva, ok1 := peI32(pe, dataAt)
	length, ok2 := peI32(pe, dataAt+4)
	at, ok3 := offset(rva)
	if !ok1 || !ok2 || !ok3 || length < 0 || int64(at)+int64(length) > int64(len(pe)) {
		return nil, false
	}
	out := make([]byte, length)
	copy(out, pe[at:at+int(length)])
	return out, true
}

func peI32(pe []byte, at int) (int32, bool) {
	if at < 0 || at+4 > len(pe) {
		return 0, false
	}
	return int32(binary.LittleEndian.Uint32(pe[at:])), true
}

func peU16(pe []byte, at int) (uint16, bool) {
	if at < 0 || at+2 > len(pe) {
		return 0, false
	}
	return binary.LittleEndian.Uint16(pe[at:]), true
}

// fixedPitchJapaneseFaces is the 006F name list: the host's fixed-pitch
// Japanese faces when it has any, else the one face the native substitutes
// (“ＭＳ ゴシック” in CP932).
func fixedPitchJapaneseFaces(m *runtime.Machine) []string {
	if host, ok := m.Host().(fontFacesHost); ok {
		if faces := host.FixedPitchJapaneseFaces(); len(faces) > 0 {
			return faces
		}
	}
	return []string{string(msGothicFaceCP932)}
}

var msGothicFaceCP932 = []byte{0x82, 0x6C, 0x82, 0x72, 0x20, 0x83, 0x53, 0x83, 0x56, 0x83, 0x62, 0x83, 0x4E}

// rioApply runs a RioSub colour change on raw picture memory. The native
// works in place on four-byte pixels in A,B,G,R order; render.Surface is
// B,G,R,A, so each row is rotated A,B,G,R -> B,G,R,A going in and back on
// the way out. Width and height at or below 0 change nothing, as the
// native's EachPixel does.
func (s *state) rioApply(m *runtime.Machine, pixels, width, height, stride int32, apply func(*render.Surface)) error {
	if width <= 0 || height <= 0 {
		return nil
	}
	if width > 1<<20 || height > 1<<20 || int64(stride) < int64(width)*4 ||
		int64(width)*int64(height) > 1<<26 {
		return fmt.Errorf("graphicsops: riosub geometry %dx%d stride %d", width, height, stride)
	}
	surf := render.NewSurface(int(width), int(height), 4)
	rowBytes := int(width) * 4
	for y := 0; y < int(height); y++ {
		at := at32(uint32(pixels), uint32(int64(y)*int64(stride)))
		row, err := m.ReadBytes(at, int32(rowBytes))
		if err != nil {
			return err
		}
		dst := surf.Pix[y*surf.Stride : y*surf.Stride+rowBytes]
		for x := 0; x < rowBytes; x += 4 {
			dst[x] = row[x+1]
			dst[x+1] = row[x+2]
			dst[x+2] = row[x+3]
			dst[x+3] = row[x]
		}
	}
	apply(surf)
	for y := 0; y < int(height); y++ {
		src := surf.Pix[y*surf.Stride : y*surf.Stride+rowBytes]
		row := make([]byte, rowBytes)
		for x := 0; x < rowBytes; x += 4 {
			row[x] = src[x+3]
			row[x+1] = src[x]
			row[x+2] = src[x+1]
			row[x+3] = src[x+2]
		}
		at := at32(uint32(pixels), uint32(int64(y)*int64(stride)))
		if err := m.WriteBytes(at, row); err != nil {
			return err
		}
	}
	return nil
}

// decodeCodePageRunes is ScnVm.Gdi.cpp's DecodeCodePage: the system's pages
// (0 ANSI, 1 OEM, 3 thread) are Japanese CP932, 65001 is UTF-8 (broken
// sequences give U+FFFD, consuming their continuation bytes as the native
// does), anything else is unsupported.
func decodeCodePageRunes(codePage int32, raw []byte) ([]rune, error) {
	switch {
	case codePage == 0 || codePage == 1 || codePage == 3 || codePage == 932:
		return []rune(textcodec.DecodeCP932(raw)), nil
	case codePage == 65001:
		var out []rune
		for i := 0; i < len(raw); {
			b := raw[i]
			extra := 0
			switch {
			case b < 0x80:
				extra = 0
			case b&0xE0 == 0xC0:
				extra = 1
			case b&0xF0 == 0xE0:
				extra = 2
			case b&0xF8 == 0xF0:
				extra = 3
			default:
				extra = -1
			}
			var c uint32
			switch extra {
			case 0:
				c = uint32(b)
			case 1:
				c = uint32(b & 0x1F)
			case 2:
				c = uint32(b & 0x0F)
			default:
				c = uint32(b & 0x07)
			}
			k := 1
			for ; extra > 0 && k <= extra && i+k < len(raw) && raw[i+k]&0xC0 == 0x80; k++ {
				c = c<<6 | uint32(raw[i+k]&0x3F)
			}
			whole := extra >= 0 && k == extra+1
			shortest := extra <= 0 || (extra == 1 && c >= 0x80) || (extra == 2 && c >= 0x800) || (extra == 3 && c >= 0x10000)
			if !whole || !shortest || c > 0x10FFFF || (c >= 0xD800 && c <= 0xDFFF) {
				c = 0xFFFD
			}
			out = append(out, rune(c))
			step := k
			if step < 1 {
				step = 1
			}
			if whole {
				i += k
			} else {
				i += step
			}
		}
		return out, nil
	default:
		return nil, fmt.Errorf("graphicsops: code page %d is not supported yet", codePage)
	}
}

// encodeCodePageBytes is ScnVm.Gdi.cpp's EncodeCodePage over UTF-16 units
// (a lone surrogate gives U+FFFD, as utf16.Decode produces).
func encodeCodePageBytes(codePage int32, units []uint16) ([]byte, error) {
	switch {
	case codePage == 0 || codePage == 1 || codePage == 3 || codePage == 932:
		return textcodec.EncodeCP932(string(utf16.Decode(units)))
	case codePage == 65001:
		return []byte(string(utf16.Decode(units))), nil
	default:
		return nil, fmt.Errorf("graphicsops: code page %d is not supported yet", codePage)
	}
}

// wideLength counts the UTF-16 units before the NUL, bounded like the
// byte string lengths.
func wideLength(m *runtime.Machine, address uint32) (int, error) {
	const maxUnits = dllMaxStringBytes / 2
	for n := 0; n < maxUnits; n++ {
		unit, err := m.ReadU16(at32(address, uint32(2*n)))
		if err != nil {
			return 0, err
		}
		if unit == 0 {
			return n, nil
		}
	}
	return maxUnits, nil
}

func readWideUnits(m *runtime.Machine, address uint32, count int) ([]uint16, error) {
	units := make([]uint16, 0, count)
	for i := 0; i < count; i++ {
		unit, err := m.ReadU16(at32(address, uint32(2*i)))
		if err != nil {
			return nil, err
		}
		units = append(units, unit)
	}
	return units, nil
}

func writeWideUnits(m *runtime.Machine, address uint32, units []uint16) error {
	data := make([]byte, 2*len(units))
	for i, unit := range units {
		binary.LittleEndian.PutUint16(data[2*i:], unit)
	}
	return m.WriteBytes(address, data)
}

func (s *state) newGdiObject(o gdiObject) int32 {
	handle := s.nextGdi
	s.nextGdi++
	s.gdiObjects[handle] = o
	return handle
}

// gdiEllipse draws through the device context of a numbered surface. It
// mirrors ScnVm::GdiEllipse and DibShapes.cpp's Ellipse: the brush fills when
// its style is not PS_NULL, the pen outlines when its style is not PS_NULL.
func (s *state) gdiEllipse(m *runtime.Machine, dc int32, l, t, r, b int) (bool, error) {
	surfaceIndex := dc - 0x00030000
	if surfaceIndex < 0 {
		return false, nil
	}
	handle, err := m.SurfaceField(int(surfaceIndex), 1)
	if err != nil || int32(handle) != dc {
		return false, nil
	}
	pixels, err := m.SurfaceField(int(surfaceIndex), 2)
	if err != nil || pixels == 0 {
		return false, nil
	}
	dst, err := m.Surface(int(surfaceIndex))
	if err != nil || dst == nil {
		return false, err
	}
	brushHandle, penHandle := int32(0x00050000), int32(0x00050001)
	if selected, ok := s.gdiSelected[dc]; ok {
		brushHandle, penHandle = selected.brush, selected.pen
	}
	brush, ok := s.gdiObjects[brushHandle]
	if !ok {
		brush = s.gdiObjects[0x00050000]
	}
	pen, ok := s.gdiObjects[penHandle]
	if !ok {
		pen = s.gdiObjects[0x00050001]
	}
	var fill *render.Color
	if brush.style != 1 {
		color := render.Color(uint32(brush.color) & 0xFFFFFF)
		fill = &color
	}
	var outline *render.Pen
	if pen.style != 5 {
		outline = &render.Pen{Style: int(pen.style), Width: int(pen.width), Color: render.Color(uint32(pen.color) & 0xFFFFFF)}
	}
	render.Ellipse(dst, l, t, r, b, fill, outline)

	penWidth := 0
	if outline != nil {
		penWidth = int(outline.Width)
		if penWidth < 1 {
			penWidth = 1
		}
	}
	margin := penWidth + 1
	x0 := min(l, r) - margin
	y0 := min(t, b) - margin
	x1 := max(l, r) + margin
	y1 := max(t, b) + margin
	if err := finishSurface(m, surfaceIndex, dst, render.RectOf(x0, y0, x1-x0, y1-y0)); err != nil {
		return false, err
	}
	return true, nil
}
