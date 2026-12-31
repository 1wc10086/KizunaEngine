package vm

import (
	"fmt"
)

// OperandKind is the type byte of a script operand after the relative (0x80)
// and address-of (0x40) bits have been removed. It is an alias for uint8 so
// callers can assign and compare a raw byte directly. Only kind 4 and 5 are
// dwords; kinds 2 through 15 (except 4 and 5) are words; 0x10 is a string, 0x11
// an expression and 0x12 / 0x13 a named variable.
//
// The even/odd pair of each class selects the indirection form: for example
// kind 6 reads the s byte at its index while kind 7 reads the byte at the
// address stored there. Operand.BaseKind applies the same 0x3E mask that
// ScnVm::AddressOf uses.
type OperandKind = uint8

const (
	OperandKindG            OperandKind = 0x02
	OperandKindCode         OperandKind = 0x04
	OperandKindS            OperandKind = 0x06
	OperandKindStack        OperandKind = 0x08
	OperandKindA            OperandKind = 0x0A
	OperandKindF            OperandKind = 0x0C
	OperandKindB            OperandKind = 0x0E
	OperandKindString       OperandKind = 0x10
	OperandKindExpression   OperandKind = 0x11
	OperandKindName         OperandKind = 0x12
	OperandKindNameIndirect OperandKind = 0x13
)

// Operand is one decoded operand. Value holds the encoded word or dword, or
// the address of a string operand; Text holds Shift-JIS bytes for kinds 0x11,
// 0x12 and 0x13.
type Operand struct {
	Kind      OperandKind
	Relative  bool
	AddressOf bool
	Value     int32
	Text      []byte
}

// IsConstant reports whether the operand is an unaddressed, non-relative
// 32-bit constant (kind 4), the form the engine treats as compile-time data.
func (o Operand) IsConstant() bool {
	return o.Kind == OperandKindCode && !o.Relative && !o.AddressOf
}

// BaseKind returns the address class of the operand: Kind with the
// indirection bit removed, as ScnVm::AddressOf matches it.
func (o Operand) BaseKind() OperandKind { return OperandKind(uint8(o.Kind) & 0x3E) }

// Instruction is one decoded SCN instruction. Address and Length are bytes in
// the flat address space; Length is a wrapped 32-bit difference from Address.
// Args are the typed operands in decode order; Raw, Targets and CaseValues
// carry the table-specific values that a handler would otherwise re-read.
type Instruction struct {
	Op         uint16
	Address    uint32
	Length     uint32
	Args       []Operand
	Raw        []int32
	Targets    []uint32
	CaseValues []int32
	// DynamicLayout means decoding evaluated a live operand. The next visit
	// must evaluate it again even when the instruction bytes are identical.
	DynamicLayout bool
}

// ValueResolver supplies the runtime value of a non-constant operand when the
// layout depends on one (SPRITE234's flags and GLYPH250's text flag). A session
// supplies it from its operand evaluator; a decoder used only for static
// analysis may leave it nil, in which case such an opcode returns
// ErrDynamicOperand.
type ValueResolver func(Operand) (int32, error)

// DecoderOptions tune safe decoding. Zero values select the defaults:
// MaxOperands 65536 and MaxTextLen 1 MiB.
type DecoderOptions struct {
	// OldEngine selects v2.34 / v2.33 name-terminator handling.
	OldEngine bool
	// Resolve evaluates non-constant operands whose value changes the layout.
	Resolve ValueResolver
	// MaxOperands caps Args plus Targets plus CaseValues for one instruction.
	MaxOperands int
	// MaxTextLen caps the bytes scanned for one string, expression or name.
	MaxTextLen int
}

// Decoder decodes SCN instructions from a flat address space using one engine
// version's opcode table. It keeps no state and is safe for concurrent use as
// long as Resolve is.
type Decoder struct {
	space *AddressSpace
	ops   *Opcodes
	opts  DecoderOptions
}

// NewDecoder returns a decoder. space and ops must be non-nil for DecodeAt to
// succeed.
func NewDecoder(space *AddressSpace, ops *Opcodes, options DecoderOptions) *Decoder {
	if options.MaxOperands <= 0 {
		options.MaxOperands = 0x10000
	}
	if options.MaxTextLen <= 0 {
		options.MaxTextLen = 1 << 20
	}
	return &Decoder{space: space, ops: ops, opts: options}
}

// DecodeAt decodes the instruction at address. base is the code base used by
// switch tables, which store a relative end (as ScnVm::Decode uses c.Base).
//
// The decoder reads through AddressSpace's checked accessors, so malformed
// scripts produce errors rather than panics. The returned Instruction owns all
// its slices and is safe to retain.
func (d *Decoder) DecodeAt(address, base uint32) (*Instruction, error) {
	if d == nil || d.space == nil {
		return nil, fmt.Errorf("%w: nil address space", ErrMalformed)
	}
	if d.ops == nil {
		return nil, fmt.Errorf("%w: nil opcode table", ErrMalformed)
	}
	op, err := d.space.ReadU16(address)
	if err != nil {
		return nil, err
	}
	layout, ok := d.ops.Layout(op)
	if !ok {
		return nil, fmt.Errorf("%w: opcode %04X at %08X", ErrUnknownOpcode, op, address)
	}
	ins := &Instruction{Op: op, Address: address}
	state := decodeState{
		d:           d,
		ins:         ins,
		p:           Add32(address, 2),
		maxOperands: d.opts.MaxOperands,
	}
	for _, item := range layout {
		if err := state.decodeItem(item, base); err != nil {
			return nil, err
		}
	}
	ins.Length = Sub32(state.p, address)
	return ins, nil
}

const maxInstructionTextBytes = 8 << 20

type decodeState struct {
	d           *Decoder
	ins         *Instruction
	p           uint32
	maxOperands int
	textBytes   int
}

func (s *decodeState) decodeItem(item LayoutItem, base uint32) error {
	switch item.Kind {
	case LayoutOperand:
		return s.addArg(false)
	case LayoutRawBytes:
		return s.rawBytes(item.Size)
	case LayoutCounted:
		return s.counted()
	case LayoutSwitch:
		return s.switchTable(base)
	case LayoutCase:
		return s.caseEntry()
	case LayoutUpToFF:
		// VARGS: operands up to an FF byte, which is consumed.
		return s.upToTerminator(0xFF, true)
	case LayoutUpToMinus1:
		return s.upToMinus1()
	case LayoutSprite234:
		return s.sprite234()
	case LayoutGlyph250:
		return s.glyph250()
	default:
		return fmt.Errorf("%w: layout kind %d", ErrMalformed, uint8(item.Kind))
	}
}

func (s *decodeState) addArg(declaration bool) error {
	if len(s.ins.Args) >= s.maxOperands {
		return fmt.Errorf("%w: operand count at %08X", ErrMalformed, s.p)
	}
	operand, next, err := s.d.readOperand(s.p, declaration)
	if err != nil {
		return err
	}
	if err := s.trackText(operand); err != nil {
		return err
	}
	s.p = next
	s.ins.Args = append(s.ins.Args, operand)
	return nil
}

func (s *decodeState) trackText(operand Operand) error {
	s.textBytes += len(operand.Text)
	if s.textBytes > maxInstructionTextBytes {
		return fmt.Errorf("%w: instruction text exceeds %d bytes at %08X", ErrMalformed, maxInstructionTextBytes, s.p)
	}
	return nil
}

func (s *decodeState) rawBytes(size int) error {
	if size < 0 || size > maxRawLayoutBytes {
		return fmt.Errorf("%w: raw byte count %d", ErrMalformed, size)
	}
	var value int32
	switch size {
	case 0:
		value = 0
	case 1:
		b, err := s.d.space.ReadByte(s.p)
		if err != nil {
			return err
		}
		value = int32(b)
	case 2:
		v, err := s.d.space.ReadU16(s.p)
		if err != nil {
			return err
		}
		value = int32(v)
	case 4:
		v, err := s.d.space.ReadU32(s.p)
		if err != nil {
			return err
		}
		value = int32(v)
	default:
		value = 0
	}
	s.ins.Raw = append(s.ins.Raw, value)
	s.p = Add32(s.p, uint32(size))
	return nil
}

func (s *decodeState) counted() error {
	count, err := s.d.space.ReadU16(s.p)
	if err != nil {
		return err
	}
	s.p = Add32(s.p, 2)
	s.ins.Raw = append(s.ins.Raw, int32(count))
	if int(count) > s.maxOperands-len(s.ins.Args) {
		return fmt.Errorf("%w: %d counted operands at %08X", ErrMalformed, count, s.p)
	}
	declaration := s.ins.Op == 0x03CE || s.ins.Op == 0x03CF
	for i := 0; i < int(count); i++ {
		if err := s.addArg(declaration); err != nil {
			return err
		}
	}
	return nil
}

func (s *decodeState) switchTable(base uint32) error {
	end, err := s.d.space.ReadU32(s.p)
	if err != nil {
		return err
	}
	s.p = Add32(s.p, 4)
	s.ins.Raw = append(s.ins.Raw, int32(end))
	if err := s.addArg(false); err != nil {
		return err
	}
	// p - base is a wrapped 32-bit difference in the engine, but valid scripts
	// keep both sides in the module; the 0x10000 target cap is the C++ bound.
	for int64(s.p)-int64(base) < int64(int32(end)) && len(s.ins.Targets) < 0x10000 {
		if len(s.ins.Args)+len(s.ins.Targets)+len(s.ins.CaseValues) >= s.maxOperands {
			return fmt.Errorf("%w: switch operand count at %08X", ErrMalformed, s.p)
		}
		operand, next, err := s.d.readOperand(s.p, false)
		if err != nil {
			return err
		}
		if err := s.trackText(operand); err != nil {
			return err
		}
		s.p = next
		s.ins.Targets = append(s.ins.Targets, uint32(operand.Value))
	}
	return nil
}

func (s *decodeState) caseEntry() error {
	target, err := s.d.space.ReadU32(Add32(s.p, 4))
	if err != nil {
		return err
	}
	s.p = Add32(s.p, 8)
	for {
		b, err := s.d.space.ReadByte(s.p)
		if err != nil {
			return err
		}
		if b == 0xFF {
			break
		}
		if len(s.ins.Args)+len(s.ins.Targets)+len(s.ins.CaseValues) >= s.maxOperands {
			return fmt.Errorf("%w: case table at %08X", ErrMalformed, s.p)
		}
		operand, next, err := s.d.readOperand(s.p, false)
		if err != nil {
			return err
		}
		if err := s.trackText(operand); err != nil {
			return err
		}
		s.p = next
		s.ins.CaseValues = append(s.ins.CaseValues, operand.Value)
	}
	s.p = Add32(s.p, 1)
	nextAddress, err := s.d.space.ReadU32(s.p)
	if err != nil {
		return err
	}
	s.ins.Raw = append(s.ins.Raw, int32(target), int32(nextAddress))
	s.p = Add32(s.p, 4)
	return nil
}

func (s *decodeState) upToTerminator(terminator byte, consume bool) error {
	for {
		b, err := s.d.space.ReadByte(s.p)
		if err != nil {
			return err
		}
		if b == terminator {
			break
		}
		if len(s.ins.Args) >= s.maxOperands {
			return fmt.Errorf("%w: variadic operands at %08X", ErrMalformed, s.p)
		}
		if err := s.addArg(false); err != nil {
			return err
		}
	}
	if consume {
		s.p = Add32(s.p, 1)
	}
	return nil
}

func (s *decodeState) upToMinus1() error {
	// Operands up to the first constant -1; the scripts end the list that way.
	for {
		if err := s.addArg(false); err != nil {
			return err
		}
		last := s.ins.Args[len(s.ins.Args)-1]
		if (last.IsConstant() && last.Value == -1) || len(s.ins.Args) >= 0x100 {
			return nil
		}
	}
}

func (s *decodeState) sprite234() error {
	const count = 7
	for i := 0; i < count; i++ {
		if err := s.addArg(false); err != nil {
			return err
		}
	}
	// The engine reads the flags first and then as many more operands as they
	// ask for. The shipped tables use SPRITE234 as the only layout item of
	// 04BD, so the third of these seven is args[2] as in ScnVm::Decode.
	flags := s.ins.Args[len(s.ins.Args)-count+2]
	value, err := s.evaluate(flags)
	if err != nil {
		return err
	}
	alpha := value&0x60000000 != 0
	tint := value&0x20000000 != 0
	s.ins.Raw = append(s.ins.Raw, boolInt32(alpha), boolInt32(tint))
	if alpha {
		if err := s.addArg(false); err != nil {
			return err
		}
	}
	if tint {
		for i := 0; i < 3; i++ {
			if err := s.addArg(false); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *decodeState) glyph250() error {
	if err := s.addArg(false); err != nil {
		return err
	}
	if err := s.addArg(false); err != nil {
		return err
	}
	text := s.ins.Args[len(s.ins.Args)-1]
	value, err := s.evaluate(text)
	if err != nil {
		return err
	}
	if value != 0 {
		for i := 0; i < 3; i++ {
			if err := s.addArg(false); err != nil {
				return err
			}
		}
	}
	return nil
}

// evaluate returns the value of an operand when the layout needs it. Constants
// are available without a resolver; anything else needs DecoderOptions.Resolve.
func (s *decodeState) evaluate(operand Operand) (int32, error) {
	if operand.IsConstant() {
		return operand.Value, nil
	}
	if s.d.opts.Resolve == nil {
		return 0, fmt.Errorf("%w: kind %02X at %08X", ErrDynamicOperand, uint8(operand.Kind), s.p)
	}
	s.ins.DynamicLayout = true
	return s.d.opts.Resolve(operand)
}

func boolInt32(value bool) int32 {
	if value {
		return 1
	}
	return 0
}

// readOperand reads one typed operand at p and returns the address after it.
// The rules follow ScnVm::ReadOperand exactly; text is kept as Shift-JIS bytes.
func (d *Decoder) readOperand(p uint32, declaration bool) (Operand, uint32, error) {
	at := p
	typeByte, err := d.space.ReadByte(p)
	if err != nil {
		return Operand{}, p, err
	}
	p = Add32(p, 1)
	kind := typeByte
	addressOf := kind&0x40 != 0
	relative := kind&0x80 != 0
	if addressOf {
		kind = typeByte & 0x3F
	} else {
		kind = typeByte & 0x7F
	}
	operand := Operand{Kind: OperandKind(kind), Relative: relative, AddressOf: addressOf}
	switch {
	case kind >= 2 && kind <= 15 && kind != 4 && kind != 5:
		value, err := d.space.ReadU16(p)
		if err != nil {
			return Operand{}, p, err
		}
		operand.Value = int32(value)
		return operand, Add32(p, 2), nil
	case kind == 4 || kind == 5:
		value, err := d.space.ReadU32(p)
		if err != nil {
			return Operand{}, p, err
		}
		operand.Value = int32(value)
		return operand, Add32(p, 4), nil
	case kind == 0x10:
		// The value of a string operand is its address.
		operand.Value = int32(p)
		length, err := d.scanText(p, 0)
		if err != nil {
			return Operand{}, p, err
		}
		text, err := d.space.Read(p, length)
		if err != nil {
			return Operand{}, p, err
		}
		operand.Text = text
		return operand, Add32(p, uint32(length+1)), nil
	case kind == 0x11:
		// A leading '.' marks an expression whose result is its value.
		integer := false
		first, err := d.space.ReadByte(p)
		if err != nil {
			return Operand{}, p, err
		}
		if first == '.' {
			integer = true
			p = Add32(p, 1)
		}
		length, err := d.scanText(p, 0)
		if err != nil {
			return Operand{}, p, err
		}
		text, err := d.space.Read(p, length)
		if err != nil {
			return Operand{}, p, err
		}
		operand.Text = text
		if integer {
			operand.Value = 1
		}
		return operand, Add32(p, uint32(length+1)), nil
	case kind == 0x12 || kind == 0x13:
		// A name up to its 0 or a '}'; 03CE / 03CF read their names to the 0.
		// 2.34 goes on to the 0 for every name and names it up to the first '}'.
		whole := declaration && !d.opts.OldEngine
		length, err := d.scanName(p, whole)
		if err != nil {
			return Operand{}, p, err
		}
		text, err := d.space.Read(p, length)
		if err != nil {
			return Operand{}, p, err
		}
		operand.Text = text
		p = Add32(p, uint32(length))
		if d.opts.OldEngine {
			length, err := d.scanText(p, 0)
			if err != nil {
				return Operand{}, p, err
			}
			p = Add32(p, uint32(length+1))
		} else {
			p = Add32(p, 1)
		}
		return operand, p, nil
	default:
		return Operand{}, p, fmt.Errorf("%w: type %02X at %08X", ErrUnsupportedOperand, typeByte, at)
	}
}

// scanText returns the number of non-zero bytes at p, stopping before the
// terminator. extraLimit > 0 selects that limit instead of the text limit.
func (d *Decoder) scanText(p uint32, extraLimit int) (int, error) {
	limit := d.opts.MaxTextLen
	if extraLimit > 0 && extraLimit < limit {
		limit = extraLimit
	}
	length := 0
	for {
		b, err := d.space.ReadByte(Add32(p, uint32(length)))
		if err != nil {
			return 0, err
		}
		if b == 0 {
			return length, nil
		}
		if length >= limit {
			return 0, fmt.Errorf("%w: unterminated text at %08X", ErrMalformed, p)
		}
		length++
	}
}

// scanName returns the length of a name up to 0 or, when whole is false, a '}'.
func (d *Decoder) scanName(p uint32, whole bool) (int, error) {
	length := 0
	for {
		b, err := d.space.ReadByte(Add32(p, uint32(length)))
		if err != nil {
			return 0, err
		}
		if b == 0 || (!whole && b == '}') {
			return length, nil
		}
		if length >= d.opts.MaxTextLen {
			return 0, fmt.Errorf("%w: unterminated name at %08X", ErrMalformed, p)
		}
		length++
	}
}
