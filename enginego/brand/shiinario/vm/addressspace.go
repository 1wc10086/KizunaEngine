package vm

import (
	"encoding/binary"
	"fmt"
	"sync"
)

// AddressSpace is the scripts' flat 32-bit memory. It owns 4 GiB of address
// space in 4096 lazily committed 1 MiB parts plus a 64 KiB guard above the top.
//
// A nil part is uncommitted and reads as zero. Accessing it commits part-sized
// zeroed storage, so CommittedBytes follows the parts the scripts actually
// touch rather than the full 4 GiB.
//
// AddressSpace is safe for concurrent use. Operations are serialized by one
// mutex; that is deliberately simpler than the C++ atomic flag table and is
// sufficient for the decode/read use this package supports.
type AddressSpace struct {
	mu           sync.Mutex
	parts        [PartCount][]byte
	guard        []byte
	committed    uint64
	beforeRelease func(base uint32, size uint64)
}

// NewAddressSpace returns an empty address space. The 64 KiB guard above 4 GiB
// is allocated immediately; ordinary parts are allocated on first use.
func NewAddressSpace() *AddressSpace {
	return &AddressSpace{guard: make([]byte, GuardSize)}
}

// SetBeforeRelease installs a callback run before whole parts are released by
// Discard. It receives the part-aligned base and byte size that are about to
// become zero. The callback runs while the address space lock is held and must
// not call back into this AddressSpace.
func (a *AddressSpace) SetBeforeRelease(fn func(base uint32, size uint64)) {
	a.mu.Lock()
	a.beforeRelease = fn
	a.mu.Unlock()
}

// CommittedBytes returns the bytes of ordinary parts currently allocated,
// excluding the guard. Released parts are not counted.
func (a *AddressSpace) CommittedBytes() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.committed
}

// CommittedRange is one copied run of committed memory (a whole 1 MiB part
// or, for the last part, the full part size).
type CommittedRange struct {
	Base uint32
	Data []byte
}

// CommittedRanges copies every committed part in ascending address order.
// It exists for whole-machine snapshots (runtime.Snapshot): restoring the
// ranges with Write reproduces code, heap and region bytes exactly.
func (a *AddressSpace) CommittedRanges() []CommittedRange {
	a.mu.Lock()
	defer a.mu.Unlock()
	var ranges []CommittedRange
	for part, data := range a.parts {
		if data == nil {
			continue
		}
		copied := make([]byte, len(data))
		copy(copied, data)
		ranges = append(ranges, CommittedRange{Base: uint32(part) * PartSize, Data: copied})
	}
	return ranges
}

// ReadByte returns the byte at address. An uncommitted part is committed first.
func (a *AddressSpace) ReadByte(address uint32) (byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.readByteLocked(address)
}

func (a *AddressSpace) readByteLocked(address uint32) (byte, error) {
	if err := a.commitWindowLocked(address); err != nil {
		return 0, err
	}
	part := int(address >> PartBits)
	return a.parts[part][int(address&(PartSize-1))], nil
}

// WriteByte stores value at address, committing the part first.
func (a *AddressSpace) WriteByte(address uint32, value byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.commitWindowLocked(address); err != nil {
		return err
	}
	part := int(address >> PartBits)
	a.parts[part][int(address&(PartSize-1))] = value
	return nil
}

// ReadU16 returns the little-endian 16-bit word at address. A word at the very
// top may read from the guard; it does not wrap.
func (a *AddressSpace) ReadU16(address uint32) (uint16, error) {
	var data [2]byte
	if err := a.readSmall(address, data[:]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint16(data[:]), nil
}

// ReadU32 returns the little-endian 32-bit word at address. A word at the very
// top may read from the guard; it does not wrap.
func (a *AddressSpace) ReadU32(address uint32) (uint32, error) {
	var data [4]byte
	if err := a.readSmall(address, data[:]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(data[:]), nil
}

// ReadI32 returns the 32-bit word at address as a signed engine int.
func (a *AddressSpace) ReadI32(address uint32) (int32, error) {
	v, err := a.ReadU32(address)
	return int32(v), err
}

// WriteU16 stores a little-endian 16-bit word at address. It may write into the
// guard at the very top; it does not wrap.
func (a *AddressSpace) WriteU16(address uint32, value uint16) error {
	var buf [2]byte
	binary.LittleEndian.PutUint16(buf[:], value)
	return a.writeSmall(address, buf[:])
}

// WriteU32 stores a little-endian 32-bit word at address. It may write into the
// guard at the very top; it does not wrap.
func (a *AddressSpace) WriteU32(address uint32, value uint32) error {
	var buf [4]byte
	binary.LittleEndian.PutUint32(buf[:], value)
	return a.writeSmall(address, buf[:])
}

// Window returns a copy of the 16 bytes at address, including the guard above
// 4 GiB. It matches the memory that ScnAddressSpace::At makes reachable for a
// small access, but because parts are separate Go allocations the result is a
// copy, not a writable view.
func (a *AddressSpace) Window(address uint32) ([]byte, error) {
	out := make([]byte, 16)
	if err := a.readSmall(address, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (a *AddressSpace) readSmall(address uint32, out []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.guard == nil {
		a.guard = make([]byte, GuardSize)
	}
	if err := a.commitWindowLocked(address); err != nil {
		return err
	}
	// Nearly every operand is wholly within one part. Use one copy and a
	// caller-owned buffer there, retaining the guard semantics at 4 GiB.
	offset := int(address & (PartSize - 1))
	if len(out) <= PartSize-offset {
		part := address >> PartBits
		copy(out, a.parts[part][offset:offset+len(out)])
		return nil
	}
	for i := range out {
		pos := uint64(address) + uint64(i)
		if pos < Size {
			part := int(pos >> PartBits)
			if err := a.commitPartLocked(part); err != nil {
				return err
			}
			out[i] = a.parts[part][int(pos&(PartSize-1))]
			continue
		}
		out[i] = a.guard[pos-Size]
	}
	return nil
}

func (a *AddressSpace) writeSmall(address uint32, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	if uint64(address)+uint64(len(data)) > Size+GuardSize {
		return fmt.Errorf("%w: %d bytes at %08X", ErrBeyondMemory, len(data), address)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.guard == nil {
		a.guard = make([]byte, GuardSize)
	}
	if err := a.commitWindowLocked(address); err != nil {
		return err
	}
	for i, value := range data {
		pos := uint64(address) + uint64(i)
		if pos < Size {
			part := int(pos >> PartBits)
			if err := a.commitPartLocked(part); err != nil {
				return err
			}
			a.parts[part][int(pos&(PartSize-1))] = value
			continue
		}
		a.guard[pos-Size] = value
	}
	return nil
}

// Block returns a writable view of [address, address+length). The range must
// stay below 4 GiB and must lie inside one 1 MiB part; otherwise Block returns
// ErrBeyondMemory or ErrPartBoundary. Use Read/Write for ranges that may cross
// a part or the top of memory. A zero length commits the containing byte and
// returns an empty view.
func (a *AddressSpace) Block(address uint32, length int) ([]byte, error) {
	if length < 0 {
		return nil, fmt.Errorf("%w: negative length", ErrMalformed)
	}
	if uint64(address)+uint64(length) > Size {
		return nil, fmt.Errorf("%w: %d bytes at %08X", ErrBeyondMemory, length, address)
	}
	first := int(address >> PartBits)
	last := first
	if length > 0 {
		last = int((uint64(address) + uint64(length) - 1) >> PartBits)
	}
	if first != last {
		return nil, fmt.Errorf("%w: %d bytes at %08X", ErrPartBoundary, length, address)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.commitPartLocked(first); err != nil {
		return nil, err
	}
	offset := int(address & (PartSize - 1))
	return a.parts[first][offset : offset+length], nil
}

// MoveWithinParts copies contiguous spans under one lock. Overlap is safe,
// including the common case of a sprite scrolling its own surface.
func (a *AddressSpace) MoveWithinParts(dst, src uint32, length int) bool {
	d, s := int(dst&(PartSize-1)), int(src&(PartSize-1))
	if length <= 0 || length > PartSize-d || length > PartSize-s {
		return false
	}
	dest, source := int(dst>>PartBits), int(src>>PartBits)
	a.mu.Lock()
	defer a.mu.Unlock()
	_ = a.commitPartLocked(dest)
	_ = a.commitPartLocked(source)
	copy(a.parts[dest][d:d+length], a.parts[source][s:s+length])
	return true
}

// Read returns length bytes from address as a new slice. A read running past
// 4 GiB continues at address 0, exactly as ScnVm::ReadBytes does. Negative
// lengths are rejected.
func (a *AddressSpace) Read(address uint32, length int) ([]byte, error) {
	if length < 0 {
		return nil, fmt.Errorf("%w: negative length", ErrMalformed)
	}
	if length == 0 {
		return []byte{}, nil
	}
	if uint64(length) > Size {
		return nil, fmt.Errorf("%w: read of %d bytes", ErrMalformed, length)
	}
	out := make([]byte, length)
	a.ReadInto(address, out)
	return out, nil
}

// ReadInto reads across memory parts into a caller-owned buffer.
func (a *AddressSpace) ReadInto(address uint32, dst []byte) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.copyReadLocked(dst, address)
}

func (a *AddressSpace) copyReadLocked(dst []byte, address uint32) {
	done := 0
	for done < len(dst) {
		piece := int(Contiguous(Add32(address, uint32(done)), int64(len(dst)-done)))
		// address is always below Size, so piece is positive.
		start := Add32(address, uint32(done))
		for copied := 0; copied < piece; {
			pos := uint64(start) + uint64(copied)
			part := int(pos >> PartBits)
			if err := a.commitPartLocked(part); err != nil {
				// commitPartLocked cannot fail for an in-range address; the
				// caller's slice stays zero if it ever does.
				return
			}
			n := PartSize - int(pos&(PartSize-1))
			if n > piece-copied {
				n = piece - copied
			}
			copy(dst[done+copied:done+copied+n], a.parts[part][int(pos&(PartSize-1)):int(pos&(PartSize-1))+n])
			copied += n
		}
		done += piece
	}
}

// Write stores data at address. A write running past 4 GiB continues at
// address 0, exactly as ScnVm::WriteBytes does.
func (a *AddressSpace) Write(address uint32, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.copyWriteLocked(address, data)
	return nil
}

func (a *AddressSpace) copyWriteLocked(address uint32, data []byte) {
	done := 0
	for done < len(data) {
		piece := int(Contiguous(Add32(address, uint32(done)), int64(len(data)-done)))
		start := Add32(address, uint32(done))
		for copied := 0; copied < piece; {
			pos := uint64(start) + uint64(copied)
			part := int(pos >> PartBits)
			if err := a.commitPartLocked(part); err != nil {
				return
			}
			n := PartSize - int(pos&(PartSize-1))
			if n > piece-copied {
				n = piece - copied
			}
			copy(a.parts[part][int(pos&(PartSize-1)):int(pos&(PartSize-1))+n], data[done+copied:done+copied+n])
			copied += n
		}
		done += piece
	}
}

// Commit ensures the parts covering [address, address+length) are allocated.
// The range is capped at 4 GiB; it does not include the guard. A non-positive
// length commits the part containing address.
func (a *AddressSpace) Commit(address uint32, length int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if length <= 0 {
		return a.commitPartLocked(int(address >> PartBits))
	}
	end := int64(address) + length
	if end > int64(Size) {
		end = int64(Size)
	}
	for part := int64(address) >> PartBits; part<<PartBits < end; part++ {
		if err := a.commitPartLocked(int(part)); err != nil {
			return err
		}
	}
	return nil
}

// Parts returns the part-aligned base and size covering [address, address+
// length). The range must stay below 4 GiB. A non-positive length is treated as
// one byte, as ScnAddressSpace::Parts does.
func (a *AddressSpace) Parts(address uint32, length int64) (base uint32, size uint64, err error) {
	if length <= 0 {
		length = 1
	}
	if int64(address)+length > int64(Size) {
		return 0, 0, fmt.Errorf("%w: %d bytes at %08X", ErrBeyondMemory, length, address)
	}
	if err := a.Commit(address, length); err != nil {
		return 0, 0, err
	}
	first := uint64(address) &^ (PartSize - 1)
	end := AlignUp(uint64(address)+uint64(length), PartSize)
	if end > Size {
		end = Size
	}
	return uint32(first), end - first, nil
}

// Discard makes [address, address+length) read as zero again. Whole interior
// parts are released; bytes at the two edges are cleared in the parts that stay
// committed. A length running past 4 GiB is capped there.
func (a *AddressSpace) Discard(address uint32, length int64) {
	if length <= 0 {
		return
	}
	start := int64(address)
	end := start + length
	if end > int64(Size) {
		end = int64(Size)
	}
	if end <= start {
		return
	}
	first := (start + PartSize - 1) &^ (PartSize - 1)
	last := end &^ (PartSize - 1)
	a.mu.Lock()
	defer a.mu.Unlock()
	if last <= first {
		a.clearLocked(start, end-start)
		return
	}
	a.clearLocked(start, first-start)
	a.clearLocked(last, end-last)
	if a.beforeRelease != nil {
		a.beforeRelease(uint32(first), uint64(last-first))
	}
	for part := int(first >> PartBits); part < int(last>>PartBits); part++ {
		if a.parts[part] != nil {
			a.parts[part] = nil
			if a.committed >= PartSize {
				a.committed -= PartSize
			} else {
				a.committed = 0
			}
		}
	}
}

func (a *AddressSpace) clearLocked(start, length int64) {
	if length <= 0 {
		return
	}
	for done := int64(0); done < length; {
		pos := uint64(start + done)
		part := int(pos >> PartBits)
		n := int64(PartSize - int(pos&(PartSize-1)))
		if n > length-done {
			n = length - done
		}
		if a.parts[part] != nil {
			offset := int(pos & (PartSize - 1))
			clear(a.parts[part][offset : offset+int(n)])
		}
		done += n
	}
}

func (a *AddressSpace) commitWindowLocked(address uint32) error {
	// ScnAddressSpace::At commits the parts of the first and the last byte of a
	// 16-byte access, so a byte access at the end of a part also commits the
	// next part, and an access at the very top commits the guard.
	first := int(uint64(address) >> PartBits)
	last := int((uint64(address) + 15) >> PartBits)
	for part := first; part <= last; part++ {
		if err := a.commitPartLocked(part); err != nil {
			return err
		}
	}
	return nil
}

func (a *AddressSpace) commitPartLocked(part int) error {
	if part < 0 || part > PartCount {
		return fmt.Errorf("%w: part %d", ErrBeyondMemory, part)
	}
	if part == PartCount {
		if a.guard == nil {
			a.guard = make([]byte, GuardSize)
		}
		return nil
	}
	if a.parts[part] != nil {
		return nil
	}
	a.parts[part] = make([]byte, PartSize)
	a.committed += PartSize
	return nil
}
