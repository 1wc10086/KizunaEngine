package vm

// Emulation of the DLLs games load with LoadDLL / #DLL.nnn, ported from
// siglus_rs crates/reallive/src/dll.rs (MPL-2.0).
//
// EF00 (Little Busters!) lives entirely in dll.rs: function 0 seeds eight
// tracks of 32 random control points and function 1 evaluates a uniform cubic
// B-spline through them at F[1162+track]/1000, projecting the point into
// F[1151..=1153]. PT00 (Little Busters! baseball) and DT00 (Tomoyo After's
// dungeon RPG) delegate to their native ports in pt00.go and dt00.go: the
// script's integer banks are the DLL's memory, copied in before a call and
// back out after it (PT00 uses intD as its intF; DT00 uses intA–intF, intG
// and intZ).

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
)

const (
	// DllTrack is the stride between the eight EF00 tracks: 32 control
	// points of three coordinates each.
	DllTrack = 0x60

	// DllBankD and DllBankF are the integer banks the DLLs use: D carries
	// the script's intD, F carries the effect parameters and results.
	DllBankD uint8 = 3
	DllBankF uint8 = 5
)

// DllDirections chooses the start quadrant of each track (four patterns of
// eight tracks).
var DllDirections = [32]int{
	0, 2, 1, 3, 0, 2, 1, 3, 1, 3, 2, 0, 1, 3, 2, 0, 0, 0, 0, 0, 3, 1, 2, 0, 3, 1, 3, 1, 0, 2, 3, 1,
}

// DllMemory is the integer memory a DLL reads and writes: whole banks, by
// the bank number of memory.go (A–F are 0–5, G 6, Z 7, L 8).
type DllMemory interface {
	DllBank(bank uint8) ([]int32, error)
}

// DllGet reads one word, bounds-checked like dll.rs's DllMemory::get.
func DllGet(memory DllMemory, bank uint8, index int32) (int32, error) {
	words, err := memory.DllBank(bank)
	if err != nil {
		return 0, err
	}
	if index < 0 || int(index) >= len(words) {
		return 0, fmt.Errorf("vm: bad DLL memory index %d", index)
	}
	return words[index], nil
}

// DllSet writes one word, bounds-checked like dll.rs's DllMemory::set.
func DllSet(memory DllMemory, bank uint8, index int32, value int32) error {
	words, err := memory.DllBank(bank)
	if err != nil {
		return err
	}
	if index < 0 || int(index) >= len(words) {
		return fmt.Errorf("vm: bad DLL memory index %d", index)
	}
	words[index] = value
	return nil
}

// DllBanks is the local integer memory of a machine: the Go counterpart of
// dll.rs's Banks. L comes from the current call frame because it is not part
// of the saved memory.
type DllBanks struct {
	Memory *Memory
	Frame  *FrameMemory
}

// DllBanksOf wraps a machine's memory for a DLL call. The frame may be absent
// while a long operation runs on an emptied call stack.
func DllBanksOf(m *Machine) *DllBanks {
	banks := &DllBanks{Memory: m.Memory}
	if len(m.Stack) > 0 {
		banks.Frame = m.Frame().Vars
	}
	return banks
}

// DllBank returns the words of an integer bank.
func (b *DllBanks) DllBank(bank uint8) ([]int32, error) {
	if b == nil || b.Memory == nil {
		return nil, fmt.Errorf("vm: DLL memory is not attached")
	}
	switch {
	case bank <= 5:
		return b.Memory.Local.Ints[bank], nil
	case bank == 6:
		return b.Memory.Global.IntG, nil
	case bank == BankZ:
		return b.Memory.Global.IntZ, nil
	case bank == BankL:
		if b.Frame == nil {
			return nil, fmt.Errorf("vm: DLL memory has no call frame for bank L")
		}
		return b.Frame.IntL, nil
	default:
		return nil, fmt.Errorf("vm: invalid DLL integer bank %d", bank)
	}
}

// Dll is one emulated DLL instance loaded in a slot.
type Dll interface {
	// DllName is the canonical name ("EF00", ...) or the name as loaded.
	DllName() string
	// DllCall runs one #DLL.nnn call: args[0] selects the function.
	DllCall(machine *Machine, banks *DllBanks, args [5]int32) (int32, error)
}

// DllUnknown is a DLL loaded by name but not emulated: calls return 0.
type DllUnknown struct {
	Name string
}

// DllName returns the name as loaded.
func (d *DllUnknown) DllName() string { return d.Name }

// DllCall returns 0 for unknown DLLs, like dll.rs's Dll::Unknown.
func (d *DllUnknown) DllCall(machine *Machine, banks *DllBanks, args [5]int32) (int32, error) {
	return 0, nil
}

// DllNamed maps a file name to its emulated DLL. The stem is trimmed and
// upper-cased, so "ef00.dll" and " EF00 " are the same DLL.
func DllNamed(name string) Dll {
	stem := strings.TrimSpace(name)
	// trim_end_matches removes every occurrence, not just one.
	for {
		trimmed := strings.TrimSuffix(strings.TrimSuffix(stem, ".dll"), ".DLL")
		if trimmed == stem {
			break
		}
		stem = trimmed
	}
	switch strings.ToUpper(stem) {
	case "EF00":
		return &DllEf00{}
	case "PT00":
		return &DllPt00{}
	case "DT00":
		return &DllDt00{}
	default:
		return &DllUnknown{Name: name}
	}
}

// DllEf00 is the EF00 scattered-sprite effect DLL. Params holds eight tracks
// of 32 control points (x, y, depth); an empty slice means not configured.
type DllEf00 struct {
	Params []float64
}

// DllName returns the canonical name.
func (d *DllEf00) DllName() string { return "EF00" }

// DllCall dispatches EF00's two functions.
func (d *DllEf00) DllCall(machine *Machine, banks *DllBanks, args [5]int32) (int32, error) {
	switch args[0] {
	case 0:
		return 0, d.DllConfigure(machine, [4]int32{args[1], args[2], args[3], args[4]})
	case 1:
		return 0, d.DllCalculate(banks, args[1])
	default:
		return 0, fmt.Errorf("vm: EF00 has no function %d", args[0])
	}
}

// DllConfigure seeds control points: args is the EF00 function-0 parameters
// (mode, top, size, quadrants).
func (d *DllEf00) DllConfigure(machine *Machine, args [4]int32) error {
	if machine == nil || machine.Sys == nil {
		return fmt.Errorf("vm: EF00 needs the machine's random source")
	}
	if len(d.Params) == 0 {
		d.Params = make([]float64, DllTrack*8)
	}
	top, size := int32(0), int32(0x20)
	if args[0] != 1 {
		top = args[1]
		if top < 0 {
			top = 0
		} else if top > 0x20 {
			top = 0x20
		}
		size = args[2]
		if size > 0x20-top {
			size = 0x20 - top
		}
		if size < 0 {
			size = 0
		}
	}
	for track := 0; track < 8; track++ {
		at := track*DllTrack + int(top)*3
		for point := 0; point < int(size); point++ {
			d.Params[at+point*3] = float64(machine.Sys.Random(0, 799)) - 400.0
			d.Params[at+point*3+1] = float64(machine.Sys.Random(0, 599)) - 300.0
			d.Params[at+point*3+2] = float64(machine.Sys.Random(0, 699)) - 350.0
		}
	}
	if args[3] != 1 {
		return nil
	}
	pattern := int(machine.Sys.Random(0, 3)) * 8
	for track := 0; track < 8; track++ {
		p := d.Params[track*DllTrack:]
		x := float64(machine.Sys.Random(0, 599)) - 300.0
		y := float64(machine.Sys.Random(0, 479)) - 240.0
		if x < 0.0 {
			x -= 80.0
		} else {
			x += 80.0
		}
		if y < 0.0 {
			y -= 80.0
		} else {
			y += 80.0
		}
		// Force the start into one quadrant.
		var sx, sy float64
		switch DllDirections[pattern+track] {
		case 0:
			sx, sy = 1.0, 1.0
		case 1:
			sx, sy = -1.0, 1.0
		case 2:
			sx, sy = 1.0, -1.0
		default:
			sx, sy = -1.0, -1.0
		}
		x = math.Abs(x) * sx
		y = math.Abs(y) * sy
		p[9] = x * 1.2
		p[10] = y * 1.2
		p[11] *= 1.2
		p[12] *= -0.08
		p[13] *= -0.08
		p[14] *= -0.08
		p[15] = -p[9]
		p[16] = -p[10]
		p[17] = -p[11]
	}
	return nil
}

// DllCalculate evaluates one track's B-spline and writes the projected
// position and depth to F[1151..=1153].
func (d *DllEf00) DllCalculate(banks *DllBanks, track int32) error {
	if len(d.Params) == 0 {
		return fmt.Errorf("vm: EF00 calculation before configuration")
	}
	if track < 0 {
		track = 0
	} else if track > 7 {
		track = 7
	}
	step, err := DllGet(banks, DllBankF, 1154+track)
	if err != nil {
		return err
	}
	point := func(offset int32) int {
		return int((((step + offset) & 0x1f) + track*0x20) * 3)
	}
	j, k, l, m := point(0), point(1), point(2), point(3)
	raw, err := DllGet(banks, DllBankF, 1162+track)
	if err != nil {
		return err
	}
	x := float64(raw) * 0.001
	// Uniform cubic B-spline basis.
	va := x * x * x / 6.0
	vb := (-x*x*x + 3.0*x*x - 3.0*x + 1.0) / 6.0
	vc := (3.0*x*x*x - 6.0*x*x + 4.0) / 6.0
	vd := (-3.0*x*x*x + 3.0*x*x + 3.0*x + 1.0) / 6.0
	// The DLL reads each control point one element late; kept for fidelity
	// with the original.
	at := func(i int) float64 {
		if i >= 0 && i < len(d.Params) {
			return d.Params[i]
		}
		return 0.0
	}
	blend := func(o int) float64 {
		return va*at(m+o) + vd*at(l+o) + vc*at(k+o) + vb*at(j+o)
	}
	depth := blend(3)
	px, py := blend(2), blend(1)
	if depth != 400.0 {
		px = px * 800.0 / (400.0 - depth)
		py = py * 700.0 / (400.0 - depth)
	}
	if err := DllSet(banks, DllBankF, 1151, DllFloatToInt32(px)); err != nil {
		return err
	}
	if err := DllSet(banks, DllBankF, 1152, DllFloatToInt32(py)); err != nil {
		return err
	}
	return DllSet(banks, DllBankF, 1153, DllFloatToInt32(depth))
}

// DllFloatToInt32 converts like Rust's `f64 as i32`: truncation toward zero
// with saturation, and NaN becomes 0.
func DllFloatToInt32(value float64) int32 {
	switch {
	case math.IsNaN(value):
		return 0
	case value >= float64(1<<31-1):
		return 1<<31 - 1
	case value <= float64(-1<<31):
		return -1 << 31
	default:
		return int32(value)
	}
}

// DllReadFile reads a DLL from the game directory. dll.rs goes through the
// resource root (root_file), so the name is matched case-insensitively and may
// sit in a subdirectory.
func DllReadFile(machine *Machine, name string) ([]byte, error) {
	if machine == nil || machine.Sys == nil || machine.Sys.Resources == nil {
		return nil, fmt.Errorf("vm: %s needs the game's resources", name)
	}
	path, ok := machine.Sys.Resources.RootFile(name)
	if !ok {
		return nil, fmt.Errorf("vm: %s not found in the game directory", name)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("vm: read %s: %w", name, err)
	}
	return data, nil
}

// DllRandomSeed is the initial native rand() state of PT00/DT00. dll.rs uses
// sys.random(0, i32::MAX), so the whole non-negative int32 range is used.
func DllRandomSeed(machine *Machine) uint32 {
	if machine == nil || machine.Sys == nil {
		return 0
	}
	return uint32(machine.Sys.Random(0, 1<<31-1))
}

// DllPt00 is the PT00 baseball DLL. Its native port is in pt00.go; the
// instance is built on the first call because it needs the game's own
// PT00.dll (data tables) and a random seed.
type DllPt00 struct {
	VM *PTVM
}

// DllName returns the canonical name.
func (d *DllPt00) DllName() string { return "PT00" }

// DllCall runs one function. The DLL's integer array is the script's intD,
// copied in before and out after each call, exactly like dll.rs's pt00_call.
func (d *DllPt00) DllCall(machine *Machine, banks *DllBanks, args [5]int32) (int32, error) {
	if d.VM == nil {
		dll, err := DllReadFile(machine, "PT00.dll")
		if err != nil {
			return 0, err
		}
		vm, err := PTLoad(dll, DllRandomSeed(machine))
		if err != nil {
			return 0, err
		}
		d.VM = vm
	}
	words, err := banks.DllBank(DllBankD)
	if err != nil {
		return 0, err
	}
	n := len(words)
	if n > PTFLen {
		n = PTFLen
	}
	d.VM.PTWriteF(words[:n])
	result := d.VM.PTCall(args[0], args[1], args[2], args[3], args[4])
	d.VM.PTReadF(words[:n])
	return result, nil
}

// DllAppendInt32 appends value as a little-endian word: the Go form of Rust's
// `arg.to_le_bytes()` in dll.rs's DT00 trace record.
func DllAppendInt32(out []byte, value int32) []byte {
	var word [4]byte
	binary.LittleEndian.PutUint32(word[:], uint32(value))
	return append(out, word[:]...)
}

// DllDt00Trace appends one DT00 call record to RL_DT00_TRACE. dll.rs keeps
// this hook so a translated call can be compared with the original DLL; it
// does nothing unless the variable is set.
func DllDt00Trace(record []byte) {
	path := os.Getenv("RL_DT00_TRACE")
	if path == "" {
		return
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = file.Write(record)
}

// DllDt00 is the DT00 dungeon-RPG DLL. Its native port is in dt00.go; the
// instance is built on the first call because it needs the game's own
// dt00.dll and a random seed.
type DllDt00 struct {
	Runtime *DTRuntime
	// imageSerial numbers RL_DT00_IMAGES dumps like dll.rs's static counter.
	imageSerial int
}

// DllName returns the canonical name.
func (d *DllDt00) DllName() string { return "DT00" }

// DllDt00DumpImage writes the DLL image after a call into RL_DT00_IMAGES as
// image_<n>.bin, when that variable names a directory.
func (d *DllDt00) DllDt00DumpImage() {
	dir := os.Getenv("RL_DT00_IMAGES")
	if dir == "" {
		return
	}
	name := filepath.Join(dir, fmt.Sprintf("image_%d.bin", d.imageSerial))
	d.imageSerial++
	_ = os.WriteFile(name, d.Runtime.DTImage(), 0o644)
}

// DllCall runs one function with the script's integer banks mapped onto the
// DLL's RealLiveState: intA–intF, intG and intZ are copied in before the call
// and back out after it, like dll.rs's dt00_call.
func (d *DllDt00) DllCall(machine *Machine, banks *DllBanks, args [5]int32) (int32, error) {
	if d.Runtime == nil {
		dll, err := DllReadFile(machine, "dt00.dll")
		if err != nil {
			return 0, err
		}
		runtime, err := DTLoad(dll, DllRandomSeed(machine))
		if err != nil {
			return 0, err
		}
		d.Runtime = runtime
	}
	// The trace record is arguments, every bank before the call, every bank
	// after it and a hash of the DLL image; only build it when it is wanted.
	trace := os.Getenv("RL_DT00_TRACE") != ""
	var record []byte
	if trace {
		record = make([]byte, 0, 5*4+2*DTBankCount*DTBankLen*4+8)
		for _, arg := range args {
			record = DllAppendInt32(record, arg)
		}
	}
	for bank := 0; bank < DTBankCount; bank++ {
		words, err := banks.DllBank(uint8(bank))
		if err != nil {
			return 0, err
		}
		if trace {
			for i := 0; i < len(words) && i < DTBankLen; i++ {
				record = DllAppendInt32(record, words[i])
			}
		}
		d.Runtime.DTWriteBank(bank, words)
	}
	result := d.Runtime.DTCall(args[0], args[1], args[2], args[3], args[4])
	for bank := 0; bank < DTBankCount; bank++ {
		words, err := banks.DllBank(uint8(bank))
		if err != nil {
			return 0, err
		}
		d.Runtime.DTReadBank(bank, words)
		if trace {
			for i := 0; i < len(words) && i < DTBankLen; i++ {
				record = DllAppendInt32(record, words[i])
			}
		}
	}
	if trace {
		var hash [8]byte
		binary.LittleEndian.PutUint64(hash[:], d.Runtime.DTImageHash())
		record = append(record, hash[:]...)
		DllDt00Trace(record)
	}
	d.DllDt00DumpImage()
	return result, nil
}

// Dlls is the DLL slot table of a running game.
type Dlls struct {
	Slots map[int32]Dll
}

// DllLoad loads a DLL by file name into a slot, replacing what was there.
func (d *Dlls) DllLoad(slot int32, name string) {
	if d.Slots == nil {
		d.Slots = make(map[int32]Dll)
	}
	d.Slots[slot] = DllNamed(name)
}

// DllUnload removes the DLL in a slot.
func (d *Dlls) DllUnload(slot int32) { delete(d.Slots, slot) }

// DllSlot returns the DLL loaded in a slot, if any.
func (d *Dlls) DllSlot(slot int32) (Dll, bool) {
	dll, ok := d.Slots[slot]
	return dll, ok
}

// DllCall invokes a slot. A missing slot is an error, like dll.rs.
func (d *Dlls) DllCall(machine *Machine, banks *DllBanks, slot int32, args [5]int32) (int32, error) {
	dll, ok := d.Slots[slot]
	if !ok {
		return 0, fmt.Errorf("vm: no DLL is loaded in slot %d", slot)
	}
	return dll.DllCall(machine, banks, args)
}

// DllCall invokes the DLL in slot with the five integer arguments of a
// `#DLL.nnn` command. Errors are recorded in Diagnostics and yield 0, so a
// broken DLL cannot abort the scenario.
func (m *Machine) DllCall(slot int32, args [5]int32) int32 {
	result, err := m.dlls.DllCall(m, DllBanksOf(m), slot, args)
	if err != nil {
		m.Report(err.Error())
		return 0
	}
	return result
}

// CallDLL is the reference spelling of DllCall: slot names the DLL loaded for
// the game (by LoadDLL) and args are the five integer arguments; the result is
// the DLL's integer return value, or 0 when the slot is empty or the DLL
// fails (the failure is recorded in Diagnostics).
func (m *Machine) CallDLL(slot int32, args [5]int32) int32 { return m.DllCall(slot, args) }
