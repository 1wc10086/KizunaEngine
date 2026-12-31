package vm

import (
	"crypto/sha1"
	"encoding/binary"
	"fmt"
	"sort"
)

// X86Flow is the control-flow effect of one x86 instruction, the subset Iced
// exposes that OpenShiina's routine walk needs.
type X86Flow uint8

const (
	FlowNext X86Flow = iota
	FlowUnconditionalBranch
	FlowIndirectBranch
	FlowConditionalBranch
	FlowReturn
	FlowCall
	FlowIndirectCall
	FlowInterrupt
	FlowException
)

// String names the flow for diagnostics.
func (f X86Flow) String() string {
	switch f {
	case FlowNext:
		return "next"
	case FlowUnconditionalBranch:
		return "unconditional-branch"
	case FlowIndirectBranch:
		return "indirect-branch"
	case FlowConditionalBranch:
		return "conditional-branch"
	case FlowReturn:
		return "return"
	case FlowCall:
		return "call"
	case FlowIndirectCall:
		return "indirect-call"
	case FlowInterrupt:
		return "interrupt"
	case FlowException:
		return "exception"
	default:
		return fmt.Sprintf("X86Flow(%d)", uint8(f))
	}
}

// X86Decoded is the part of a 32-bit x86 instruction the routine walk uses:
// its length, flow control, and a near branch's target. Invalid is true when
// the bytes are not an instruction of the integer / x87 / MMX / SSE / SSE2
// subset the games' routines use.
type X86Decoded struct {
	Invalid    bool
	Length     uint32
	Flow       X86Flow
	NearBranch bool
	Target     uint32
}

// twoByteMap classifies the 0F xx map: M = ModRM, I = ModRM and an imm8, N =
// nothing more, J = Jcc rel32, 3 = the 0F38 map, A = the 0F3A map, X = no
// instruction.
const twoByteMap = "" +
	"MMMMXNNNNNXNXMNI" + // 0x: 0F 0B is UD2 (N), 0F 0F 3DNow! (ModRM and a suffix byte)
	"MMMMMMMMMMMMMMMM" + // 1x
	"MMMMXXXXMMMMMMMM" + // 2x
	"NNNNNNXN3XAXXXXX" + // 3x
	"MMMMMMMMMMMMMMMM" + // 4x
	"MMMMMMMMMMMMMMMM" + // 5x
	"MMMMMMMMMMMMMMMM" + // 6x
	"IIIIMMMNMMXXMMMM" + // 7x
	"JJJJJJJJJJJJJJJJ" + // 8x
	"MMMMMMMMMMMMMMMM" + // 9x
	"NNNMIMXXNNNMIMMM" + // Ax
	"MMMMMMMMMMIMMMMM" + // Bx
	"MMIMIIIMNNNNNNNN" + // Cx
	"MMMMMMMMMMMMMMMM" + // Dx
	"MMMMMMMMMMMMMMMM" + // Ex
	"MMMMMMMMMMMMMMMM" // Fx

type x86Cursor struct {
	code   []byte
	length int
	pos    int
}

func (c *x86Cursor) has(n int) bool { return n >= 0 && c.pos+n <= c.length }

func (c *x86Cursor) next() byte {
	b := c.code[c.pos]
	c.pos++
	return b
}

// modRM reads a ModRM byte and the SIB byte / displacement it implies. False
// means the bytes ran out.
func modRM(c *x86Cursor, address16 bool, mod, reg, rm *int) bool {
	if !c.has(1) {
		return false
	}
	m := c.next()
	*mod = int(m >> 6)
	*reg = int((m >> 3) & 7)
	*rm = int(m & 7)
	if *mod == 3 {
		return true
	}
	displacement := 0
	if address16 {
		switch {
		case *mod == 0 && *rm == 6:
			displacement = 2
		case *mod == 1:
			displacement = 1
		case *mod == 2:
			displacement = 2
		}
	} else {
		if *rm == 4 {
			if !c.has(1) {
				return false
			}
			sib := c.next()
			if *mod == 0 && sib&7 == 5 {
				displacement = 4
			}
		}
		if *mod == 0 && *rm == 5 {
			displacement = 4
		} else if *mod == 1 {
			displacement = 1
		} else if *mod == 2 {
			displacement = 4
		}
	}
	if !c.has(displacement) {
		return false
	}
	c.pos += displacement
	return true
}

// DecodeX86 decodes the instruction beginning at code[0]; ip is the address of
// code[0] and is used to compute a relative branch's target. At most 15 bytes
// are considered. DecodeX86 mirrors OpenShiina's X86Decoder, including the
// validity checks Iced applies to the instruction subset the games use.
func DecodeX86(code []byte, ip uint32) X86Decoded {
	decoded := X86Decoded{Invalid: true}
	available := len(code)
	if available > 15 {
		available = 15
	}
	c := x86Cursor{code: code, length: available}
	opsize := false
	address16 := false
	for c.has(1) {
		b := c.code[c.pos]
		isPrefix := true
		switch b {
		case 0x66:
			opsize = true
		case 0x67:
			address16 = true
		case 0xF0:
			// LOCK; no change to the encoding's length beyond the prefix.
		case 0xF2, 0xF3, 0x26, 0x2E, 0x36, 0x3E, 0x64, 0x65:
			// REPNE / REP / segment prefixes.
		default:
			isPrefix = false
		}
		if !isPrefix {
			break
		}
		c.pos++
	}
	if !c.has(1) {
		return decoded
	}
	op := c.next()
	mod, reg, rm := 0, 0, 0
	iz := uint32(4)
	if opsize {
		iz = 2
	}
	modrm := func() bool { return modRM(&c, address16, &mod, &reg, &rm) }
	imm := func(n uint32) bool {
		if uint64(n) > uint64(available) || !c.has(int(n)) {
			return false
		}
		c.pos += int(n)
		return true
	}
	done := func(flow X86Flow) X86Decoded {
		decoded.Invalid = false
		decoded.Length = uint32(c.pos)
		decoded.Flow = flow
		return decoded
	}
	relative := func(size int, flow X86Flow) X86Decoded {
		if !c.has(size) {
			return decoded
		}
		var rel int32
		switch size {
		case 1:
			rel = int32(int8(c.code[c.pos]))
		case 2:
			rel = int32(int16(uint16(c.code[c.pos]) | uint16(c.code[c.pos+1])<<8))
		default:
			rel = int32(uint32(c.code[c.pos]) | uint32(c.code[c.pos+1])<<8 |
				uint32(c.code[c.pos+2])<<16 | uint32(c.code[c.pos+3])<<24)
		}
		c.pos += size
		result := done(flow)
		target := ip + uint32(c.pos) + uint32(rel)
		// 66 makes it a 16-bit branch, which is not a NearBranch32.
		result.NearBranch = !opsize
		if opsize {
			result.Target = target & 0xFFFF
		} else {
			result.Target = target
		}
		return result
	}

	if op == 0x0F {
		if !c.has(1) {
			return decoded
		}
		op2 := c.next()
		if int(op2) >= len(twoByteMap) {
			return decoded
		}
		switch twoByteMap[op2] {
		case 'X':
			return decoded
		case 'N':
			if op2 == 0x0B {
				return done(FlowException) // UD2
			}
			return done(FlowNext)
		case 'J':
			if opsize {
				return relative(2, FlowConditionalBranch)
			}
			return relative(4, FlowConditionalBranch)
		case '3':
			if !c.has(1) {
				return decoded
			}
			c.pos++
			if !modrm() {
				return decoded
			}
			return done(FlowNext)
		case 'A':
			if !c.has(1) {
				return decoded
			}
			c.pos++
			if !modrm() || !imm(1) {
				return decoded
			}
			return done(FlowNext)
		case 'I':
			if !modrm() || !imm(1) {
				return decoded
			}
			return done(FlowNext)
		default:
			if !modrm() {
				return decoded
			}
			if op2 == 0x0F && !imm(1) { // 3DNow!'s suffix
				return decoded
			}
			// Memory only / register only, as Iced checks them.
			if mod == 3 && (op2 == 0xB2 || op2 == 0xB4 || op2 == 0xB5 || op2 == 0x2B ||
				op2 == 0x13 || op2 == 0x17 || op2 == 0xE7 || op2 == 0xC3 ||
				(op2 == 0xC7 && reg == 1)) {
				return decoded
			}
			if mod != 3 && (op2 == 0xD7 || op2 == 0xF7 || op2 == 0x50) {
				return decoded
			}
			if op2 == 0xB9 || op2 == 0xFF {
				return done(FlowException) // UD1, UD0
			}
			return done(FlowNext)
		}
	}

	switch op {
	// ALU r/m, r and r, r/m; AL / eAX, imm.
	case 0x00, 0x01, 0x02, 0x03, 0x08, 0x09, 0x0A, 0x0B,
		0x10, 0x11, 0x12, 0x13, 0x18, 0x19, 0x1A, 0x1B,
		0x20, 0x21, 0x22, 0x23, 0x28, 0x29, 0x2A, 0x2B,
		0x30, 0x31, 0x32, 0x33, 0x38, 0x39, 0x3A, 0x3B,
		0x84, 0x85, 0x86, 0x87, 0x88, 0x89, 0x8A, 0x8B,
		0x8C, 0x8E, 0x63,
		0xD0, 0xD1, 0xD2, 0xD3,
		0xD8, 0xD9, 0xDA, 0xDB, 0xDC, 0xDD, 0xDE, 0xDF:
		if !modrm() {
			return decoded
		}
		return done(FlowNext)
	case 0x04, 0x0C, 0x14, 0x1C, 0x24, 0x2C, 0x34, 0x3C,
		0xA8, 0x6A, 0xD4, 0xD5, 0xE4, 0xE5, 0xE6, 0xE7:
		if !imm(1) {
			return decoded
		}
		return done(FlowNext)
	case 0x05, 0x0D, 0x15, 0x1D, 0x25, 0x2D, 0x35, 0x3D,
		0xA9, 0x68:
		if !imm(iz) {
			return decoded
		}
		return done(FlowNext)
	case 0x06, 0x07, 0x0E, 0x16, 0x17, 0x1E, 0x1F,
		0x27, 0x2F, 0x37, 0x3F,
		0x40, 0x41, 0x42, 0x43, 0x44, 0x45, 0x46, 0x47,
		0x48, 0x49, 0x4A, 0x4B, 0x4C, 0x4D, 0x4E, 0x4F,
		0x50, 0x51, 0x52, 0x53, 0x54, 0x55, 0x56, 0x57,
		0x58, 0x59, 0x5A, 0x5B, 0x5C, 0x5D, 0x5E, 0x5F,
		0x60, 0x61, 0x6C, 0x6D, 0x6E, 0x6F,
		0x90, 0x91, 0x92, 0x93, 0x94, 0x95, 0x96, 0x97,
		0x98, 0x99, 0x9B, 0x9C, 0x9D, 0x9E, 0x9F,
		0xA4, 0xA5, 0xA6, 0xA7, 0xAA, 0xAB, 0xAC, 0xAD, 0xAE, 0xAF,
		0xC9, 0xD6, 0xD7, 0xEC, 0xED, 0xEE, 0xEF,
		0xF4, 0xF5, 0xF8, 0xF9, 0xFA, 0xFB, 0xFC, 0xFD:
		return done(FlowNext)
	case 0x62, // BOUND (with mod 3 an EVEX prefix: not in the games' routines)
		0x8D, // LEA
		0xC4, 0xC5: // LES / LDS (with mod 3 a VEX prefix)
		if !modrm() || mod == 3 {
			return decoded
		}
		return done(FlowNext)
	case 0x69, 0x81, 0xC7:
		if !modrm() || !imm(iz) {
			return decoded
		}
		if op == 0xC7 && reg != 0 {
			return decoded
		}
		return done(FlowNext)
	case 0x6B, 0x80, 0x82, 0x83, 0xC0, 0xC1, 0xC6:
		if !modrm() || !imm(1) {
			return decoded
		}
		if op == 0xC6 && reg != 0 {
			return decoded
		}
		return done(FlowNext)
	case 0x8F:
		if !modrm() || reg != 0 {
			return decoded
		}
		return done(FlowNext)
	case 0x70, 0x71, 0x72, 0x73, 0x74, 0x75, 0x76, 0x77,
		0x78, 0x79, 0x7A, 0x7B, 0x7C, 0x7D, 0x7E, 0x7F,
		0xE0, 0xE1, 0xE2, 0xE3:
		return relative(1, FlowConditionalBranch)
	case 0xEB:
		return relative(1, FlowUnconditionalBranch)
	case 0xE9:
		if opsize {
			return relative(2, FlowUnconditionalBranch)
		}
		return relative(4, FlowUnconditionalBranch)
	case 0xE8:
		if opsize {
			return relative(2, FlowCall)
		}
		return relative(4, FlowCall)
	case 0x9A: // CALL ptr16:32
		if !imm(iz + 2) {
			return decoded
		}
		return done(FlowCall)
	case 0xEA: // JMP ptr16:32
		if !imm(iz + 2) {
			return decoded
		}
		return done(FlowUnconditionalBranch)
	case 0xA0, 0xA1, 0xA2, 0xA3:
		if address16 {
			if !imm(2) {
				return decoded
			}
		} else if !imm(4) {
			return decoded
		}
		return done(FlowNext)
	case 0xB0, 0xB1, 0xB2, 0xB3, 0xB4, 0xB5, 0xB6, 0xB7:
		if !imm(1) {
			return decoded
		}
		return done(FlowNext)
	case 0xB8, 0xB9, 0xBA, 0xBB, 0xBC, 0xBD, 0xBE, 0xBF:
		if !imm(iz) {
			return decoded
		}
		return done(FlowNext)
	case 0xC2, 0xCA:
		if !imm(2) {
			return decoded
		}
		return done(FlowReturn)
	case 0xC3, 0xCB, 0xCF:
		return done(FlowReturn)
	case 0xC8:
		if !imm(3) {
			return decoded
		}
		return done(FlowNext)
	case 0xCC, 0xCE, 0xF1:
		return done(FlowInterrupt)
	case 0xCD:
		if !imm(1) {
			return decoded
		}
		return done(FlowInterrupt)
	case 0xF6:
		if !modrm() {
			return decoded
		}
		if reg <= 1 && !imm(1) {
			return decoded
		}
		return done(FlowNext)
	case 0xF7:
		if !modrm() {
			return decoded
		}
		if reg <= 1 && !imm(iz) {
			return decoded
		}
		return done(FlowNext)
	case 0xFE:
		if !modrm() || reg > 1 {
			return decoded
		}
		return done(FlowNext)
	case 0xFF:
		if !modrm() || reg == 7 || (mod == 3 && (reg == 3 || reg == 5)) {
			return decoded
		}
		if reg == 2 || reg == 3 {
			return done(FlowIndirectCall)
		}
		if reg == 4 || reg == 5 {
			return done(FlowIndirectBranch)
		}
		return done(FlowNext)
	default:
		return decoded
	}
}

// MaxRoutineInstructions bounds a routine walk. A real routine is a few
// thousand instructions at most.
const MaxRoutineInstructions = 20000

// ByteReader is the code source of a routine walk. AddressSpace satisfies it.
type ByteReader interface {
	ReadByte(address uint32) (byte, error)
}

// Routine is an x86 routine embedded in an SCN module as far as its code can
// be followed from the entry: every reachable instruction, the addresses some
// branch jumps to, whether the walk is open (an indirect branch, invalid bytes)
// and whether it calls code.
type Routine struct {
	Entry   uint32
	Code    map[uint32]X86Decoded
	Targets map[uint32]struct{}
	Open    bool
	Calls   bool
	// Signature is the uppercase SHA-1 hex of each reached instruction's
	// offset from Entry and its bytes, in address order.
	Signature string
}

// IdentifyRoutine follows code from entry through jumps, conditional branches
// and direct calls, then computes the routine signature used to match the
// games' native routines. It mirrors X86Routine::X86Routine.
func IdentifyRoutine(reader ByteReader, entry uint32) (*Routine, error) {
	if reader == nil {
		return nil, fmt.Errorf("%w: nil code reader", ErrMalformed)
	}
	routine := &Routine{
		Entry:   entry,
		Code:    make(map[uint32]X86Decoded),
		Targets: make(map[uint32]struct{}),
	}
	work := []uint32{entry}
	for len(work) > 0 && len(routine.Code) < MaxRoutineInstructions {
		ip := work[len(work)-1]
		work = work[:len(work)-1]
		for {
			if _, seen := routine.Code[ip]; seen {
				break
			}
			if len(routine.Code) >= MaxRoutineInstructions {
				routine.Open = true
				break
			}
			var bytes [15]byte
			readFailed := false
			for k := 0; k < 15; k++ {
				b, err := reader.ReadByte(Add32(ip, uint32(k)))
				if err != nil {
					routine.Open = true
					readFailed = true
					break
				}
				bytes[k] = b
			}
			if readFailed {
				break
			}
			instruction := DecodeX86(bytes[:], ip)
			if instruction.Invalid {
				routine.Open = true
				break
			}
			routine.Code[ip] = instruction
			if instruction.Flow == FlowReturn {
				break
			}
			if instruction.Flow == FlowUnconditionalBranch {
				if instruction.NearBranch {
					routine.Targets[instruction.Target] = struct{}{}
					work = append(work, instruction.Target)
				} else {
					routine.Open = true
				}
				break
			}
			if instruction.Flow == FlowConditionalBranch {
				routine.Targets[instruction.Target] = struct{}{}
				work = append(work, instruction.Target)
			} else if instruction.Flow == FlowCall {
				routine.Calls = true
				work = append(work, instruction.Target)
			} else if instruction.Flow == FlowIndirectBranch || instruction.Flow == FlowIndirectCall ||
				instruction.Flow == FlowInterrupt || instruction.Flow == FlowException {
				routine.Open = true
				if instruction.Flow == FlowIndirectBranch || instruction.Flow == FlowException {
					break
				}
			}
			ip = Add32(ip, instruction.Length)
		}
	}
	if len(work) > 0 {
		routine.Open = true
	}

	signature, err := routineSignature(reader, routine)
	if err != nil {
		return nil, err
	}
	routine.Signature = signature
	return routine, nil
}

func routineSignature(reader ByteReader, routine *Routine) (string, error) {
	addresses := make([]uint32, 0, len(routine.Code))
	for address := range routine.Code {
		addresses = append(addresses, address)
	}
	sort.Slice(addresses, func(i, j int) bool { return addresses[i] < addresses[j] })
	hash := sha1.New()
	var offsetBytes [4]byte
	for _, address := range addresses {
		instruction := routine.Code[address]
		offset := Sub32(address, routine.Entry)
		binary.LittleEndian.PutUint32(offsetBytes[:], offset)
		if _, err := hash.Write(offsetBytes[:]); err != nil {
			return "", err
		}
		for k := uint32(0); k < instruction.Length; k++ {
			b, err := reader.ReadByte(Add32(address, k))
			if err != nil {
				return "", err
			}
			if _, err := hash.Write([]byte{b}); err != nil {
				return "", err
			}
		}
	}
	sum := hash.Sum(nil)
	// OpenShiina's Encoding::ToHex writes uppercase digits.
	return fmt.Sprintf("%X", sum), nil
}

// Loops reports whether a branch in the routine goes back, so the routine may
// run long.
func (r *Routine) Loops() bool {
	if r == nil {
		return false
	}
	for address, instruction := range r.Code {
		if (instruction.Flow == FlowConditionalBranch || instruction.Flow == FlowUnconditionalBranch) &&
			instruction.NearBranch && instruction.Target <= address {
			return true
		}
	}
	return false
}

// InstructionCount returns the number of reachable instructions found.
func (r *Routine) InstructionCount() int {
	if r == nil {
		return 0
	}
	return len(r.Code)
}
