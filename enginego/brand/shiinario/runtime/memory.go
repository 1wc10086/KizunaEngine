package runtime

import (
	"fmt"

	"kizuna/enginego/brand/shiinario/vm"
)

// Engine memory layout, copied from ScnVm.h. The arrays (g, b, a, s, f),
// stacks, named variables and heap live in the same flat 32-bit address space
// as module code, so scripts can take and compare real addresses.
const (
	gRegion     uint32 = 0x01000000
	bRegion     uint32 = 0x02000000
	aRegion     uint32 = 0x03000000
	sRegion     uint32 = 0x04000000
	fRegion     uint32 = 0x05000000
	stackRegion   uint32 = 0x06000000
	namedRegion   uint32 = 0x07000000
	surfaceRegion uint32 = 0x08000000
	surfaceSize   uint32 = 0x2C
	surfaceCount         = 1024

	pictureRegion uint32 = 0x09300000
	pictureSlots         = 0x401

	heapRegion uint32 = 0x10000000
	codeRegion uint32 = vm.CodeRegion

	highHeapRegion uint32 = 0x90000000
	highHeapEnd    uint32 = 0xFF000000

	namedLimit = 0x01000000 // namedRegion + 16 MiB, as ScnVm::AllocateNamed
)

// Indexed address formulas. All arithmetic is 32-bit and wraps, so a negative
// index behaves like the engine's uint32 offset.
func gAddress(index int32) uint32     { return vm.Add32(gRegion, uint32(index)*4) }
func bAddress(index int32) uint32     { return vm.Add32(bRegion, uint32(index)*4) }
func aAddress(index int32) uint32     { return vm.Add32(aRegion, uint32(index)*4) }
func sAddress(index int32) uint32     { return vm.Add32(sRegion, uint32(index)) }
func fAddress(slot int, index int32) uint32 {
	return vm.Add32(fRegion, uint32(slot)*uint32(vm.StackSize)*4+uint32(index)*4)
}
func stackAddress(slot int, index int32) uint32 {
	return vm.Add32(stackRegion, uint32(slot)*uint32(vm.StackSize)*4+uint32(index)*4)
}
func namedAddressFor(address uint32) uint32 { return address }

// ReadByte reads one byte with checked bounds.
func (m *Machine) ReadByte(address uint32) (byte, error) { return m.space.ReadByte(address) }

// WriteByte stores one byte.
func (m *Machine) WriteByte(address uint32, value byte) error {
	return m.space.WriteByte(address, value)
}

// ReadU16 reads a little-endian word.
func (m *Machine) ReadU16(address uint32) (uint16, error) { return m.space.ReadU16(address) }

// ReadU32 reads a little-endian dword.
func (m *Machine) ReadU32(address uint32) (uint32, error) { return m.space.ReadU32(address) }

// ReadI32 reads a little-endian dword as a signed engine int.
func (m *Machine) ReadI32(address uint32) (int32, error) {
	value, err := m.space.ReadU32(address)
	return int32(value), err
}

// WriteU16 stores a little-endian word.
func (m *Machine) WriteU16(address uint32, value uint16) error {
	return m.space.WriteU16(address, value)
}

// WriteU32 stores a little-endian dword.
func (m *Machine) WriteU32(address uint32, value uint32) error {
	return m.space.WriteU32(address, value)
}

// ReadBytes copies length bytes. The copy wraps at 4 GiB exactly as
// ScnVm::ReadBytes does.
func (m *Machine) ReadBytes(address uint32, length int32) ([]byte, error) {
	if length < 0 {
		return nil, fmt.Errorf("runtime: negative read length %d", length)
	}
	return m.space.Read(address, int(length))
}

// WriteBytes copies data. The copy wraps at 4 GiB exactly as
// ScnVm::WriteBytes does.
func (m *Machine) WriteBytes(address uint32, data []byte) error {
	return m.space.Write(address, data)
}

// FillMemory is the scripts' memset. It wraps at the top of memory in
// contiguous pieces so a large fill cannot allocate a 4 GiB temporary.
func (m *Machine) FillMemory(dst uint32, count int32, value byte) error {
	if count <= 0 {
		return nil
	}
	const chunk = 1 << 20
	left := int64(count)
	address := dst
	for left > 0 {
		n := int64(chunk)
		contiguous := vm.Contiguous(address, left)
		if contiguous < n {
			n = contiguous
		}
		if n <= 0 {
			return nil
		}
		data := make([]byte, int(n))
		for i := range data {
			data[i] = value
		}
		if err := m.space.Write(address, data); err != nil {
			return err
		}
		address = vm.Add32(address, uint32(n))
		left -= n
	}
	return nil
}

// MoveMemory is the scripts' memmove. Small moves read into a temporary first
// (which also gives exact overlap semantics); moves above 1 MiB are copied in
// 64 KiB pieces from the start, matching ScnVm::CopyMemory's bounded case.
func (m *Machine) MoveMemory(dst, src uint32, count int32) error {
	if count <= 0 || dst == src || m.space.MoveWithinParts(dst, src, int(count)) {
		return nil
	}
	if count <= 1<<20 {
		data, err := m.space.Read(src, int(count))
		if err != nil {
			return err
		}
		return m.space.Write(dst, data)
	}
	const chunk = 1 << 16
	done := int64(0)
	for done < int64(count) {
		n := int64(chunk)
		if n > int64(count)-done {
			n = int64(count) - done
		}
		data, err := m.space.Read(vm.Add32(src, uint32(done)), int(n))
		if err != nil {
			return err
		}
		if err := m.space.Write(vm.Add32(dst, uint32(done)), data); err != nil {
			return err
		}
		done += n
	}
	return nil
}

// Fill is a convenience alias for FillMemory.
func (m *Machine) Fill(dst uint32, count int32, value byte) error {
	return m.FillMemory(dst, count, value)
}

// Move is a convenience alias for MoveMemory.
func (m *Machine) Move(dst, src uint32, count int32) error {
	return m.MoveMemory(dst, src, count)
}

// ReadString returns the zero-terminated Shift-JIS byte string at address,
// capped like ScnVm::ReadString at 64 KiB. The bytes are returned verbatim; the
// Host/session decodes them when it needs UTF-8.
func (m *Machine) ReadString(address uint32) (string, error) {
	const limit = 0x10000
	out := make([]byte, 0, 32)
	for length := 0; length < limit; length++ {
		value, err := m.space.ReadByte(vm.Add32(address, uint32(length)))
		if err != nil {
			return "", err
		}
		if value == 0 {
			return string(out), nil
		}
		out = append(out, value)
	}
	return string(out), nil
}

// StringLength returns the number of non-zero bytes before the terminator,
// capped at 16 MiB like ScnVm::StringLength.
func (m *Machine) StringLength(address uint32) (int32, error) {
	const limit = 0x1000000
	for length := 0; length < limit; length++ {
		value, err := m.space.ReadByte(vm.Add32(address, uint32(length)))
		if err != nil {
			return 0, err
		}
		if value == 0 {
			return int32(length), nil
		}
	}
	return int32(limit), nil
}

// WriteString writes bytes followed by a NUL.
func (m *Machine) WriteString(address uint32, text []byte) error {
	if len(text) > 0 {
		if err := m.space.Write(address, text); err != nil {
			return err
		}
	}
	return m.space.WriteByte(vm.Add32(address, uint32(len(text))), 0)
}

// CompareStrings returns the difference of the first unequal bytes (or the
// NUL terminator), ignoring ASCII case when ignoreCase is set. It mirrors
// ScnVm::CompareStrings and intentionally does not Unicode-fold.
func (m *Machine) CompareStrings(a, b uint32, ignoreCase bool) (int32, error) {
	for offset := uint32(0); ; offset++ {
		x, err := m.space.ReadByte(vm.Add32(a, offset))
		if err != nil {
			return 0, err
		}
		y, err := m.space.ReadByte(vm.Add32(b, offset))
		if err != nil {
		return 0, err
		}
		if ignoreCase {
			if x >= 'A' && x <= 'Z' {
				x += 'a' - 'A'
			}
			if y >= 'A' && y <= 'Z' {
				y += 'a' - 'A'
			}
		}
		if x != y || x == 0 {
			return int32(x) - int32(y), nil
		}
	}
}

// Allocate hands out zeroed script heap memory. A negative request or an
// exhausted heap becomes a fault at the current instruction.
func (m *Machine) Allocate(bytes int32) (uint32, error) {
	at, ok := m.TryAllocate(bytes)
	if !ok {
		return 0, fmt.Errorf("runtime: out of script memory: %d MB in use, %d bytes asked for",
			m.heapInUse>>20, bytes)
	}
	return at, nil
}

// TryAllocate is the heap allocator of ScnVm::TryAllocate: smallest fitting
// free range, then the region below module code, then the high heap for a
// large-address-aware game. It returns false when no block fits.
func (m *Machine) TryAllocate(bytes int32) (uint32, bool) {
	if bytes < 0 || int64(bytes) > int64(highHeapEnd)-int64(highHeapRegion) {
		return 0, false
	}
	size := (uint32(maxInt32(bytes, 4)) + 15) &^ 15
	if size == 0 {
		return 0, false
	}
	var best uint32
	bestSize := uint32(0x7FFFFFFF)
	haveBest := false
	for start, length := range m.freeRanges {
		if length >= size && (length < bestSize || (length == bestSize && start < best)) {
			best = start
			bestSize = length
			haveBest = true
		}
	}
	var at uint32
	if haveBest {
		delete(m.freeRanges, best)
		if bestSize > size {
			m.freeRanges[best+size] = bestSize - size
		}
		at = best
	} else if int64(m.heapTop)+int64(size) <= int64(codeRegion) {
		at = m.heapTop
		m.heapTop = vm.Add32(at, size)
	} else if m.tasks != nil && m.tasks.LargeAddressAware &&
		int64(m.highTop)+int64(size) <= int64(highHeapEnd) {
		at = m.highTop
		m.highTop = vm.Add32(at, size)
	} else {
		return 0, false
	}
	// ScnVm keeps free memory zero by dropping its pages; Discard gives the
	// newly handed block the same observable "reads as zero" guarantee.
	m.space.Discard(at, int64(size))
	m.blocks[at] = size
	m.heapInUse += int64(size)
	return at, true
}

// Free returns a block to the heap and merges it with its neighbours. An
// unknown address is ignored, exactly as ScnVm::Free does.
func (m *Machine) Free(address uint32) {
	size, ok := m.blocks[address]
	if !ok {
		return
	}
	delete(m.blocks, address)
	delete(m.fileSizes, address)
	m.heapInUse -= int64(size)
	m.space.Discard(address, int64(size))
	start, end := address, vm.Add32(address, size)
	for {
		merged := false
		for from, length := range m.freeRanges {
			if vm.Add32(from, length) == start {
				start = from
				delete(m.freeRanges, from)
				merged = true
				break
			}
		}
		if !merged {
			break
		}
	}
	if length, ok := m.freeRanges[end]; ok {
		after := end
		delete(m.freeRanges, after)
		end = vm.Add32(end, length)
	}
	if end == m.heapTop {
		m.heapTop = start
	} else if end == m.highTop {
		m.highTop = start
	} else {
		m.freeRanges[start] = vm.Sub32(end, start)
	}
}

// AllocateCopy allocates length+1 bytes and copies data into it, leaving the
// trailing byte zero.
func (m *Machine) AllocateCopy(data []byte) (uint32, error) {
	// Native allocates length+1 (ScnVm::AllocateCopy): scripts routinely
	// write the string NUL at block+len, which must land inside the block.
	at, err := m.Allocate(int32(len(data)) + 1)
	if err != nil {
		return 0, err
	}
	if len(data) > 0 {
		if err := m.space.Write(at, data); err != nil {
			return 0, err
		}
	}
	return at, nil
}

// maxInt32 returns the larger of a and b.
func maxInt32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

// LoadedFileSize returns the exact length saved when a file was loaded.
func (m *Machine) LoadedFileSize(address uint32) int { return int(m.fileSizes[address]) }
