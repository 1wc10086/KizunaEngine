package format

import (
	"errors"
	"fmt"
)

// RealLive expressions and command parameters.
//
// Bytecode grammar (all multi-byte integers little-endian):
//
//	token      := '$' ( 0xff i32            integer constant
//	                  | 0xc8                the store register
//	                  | bank '[' expr ']' ) memory reference
//	term       := token | '\' 0x00 term | '\' 0x01 term (negate) | '(' boolean ')'
//	arith      := term ('\' op term)*       op 0x02-0x09 bind tighter than 0x00/0x01
//	condition  := arith ('\' 0x28-0x2d arith)*
//	boolean    := condition ('\' '<' condition)* ('\' '=' ...)*   && then ||
//	assignment := term '\' 0x14-0x1e expr
//	data       := ',' data | '\n' i16 data | string | complex | special | expr
//	complex    := '(' data* ')'
//	special    := 'a' tag ['a' tag2] ( data | '(' data* ')' )
//
// Strings are raw bytes in the scenario encoding; ###PRINT(expr) embeds the
// string value of an expression.

// Memory bank bytes as they appear in bytecode.
const (
	BankIntA uint8 = 0
	BankIntB uint8 = 1
	BankIntC uint8 = 2
	BankIntD uint8 = 3
	BankIntE uint8 = 4
	BankIntF uint8 = 5
	BankIntG uint8 = 6
	BankIntL uint8 = 11 // per call frame
	BankIntZ uint8 = 25 // global
	BankStrK uint8 = 0x0a
	BankStrM uint8 = 0x0c
	BankStrS uint8 = 0x12
)

// IsStringBank reports whether a bytecode bank byte addresses strings.
func IsStringBank(bank uint8) bool {
	return bank == BankStrK || bank == BankStrM || bank == BankStrS
}

// Binary operator codes.
const (
	OpAdd uint8 = 0x00
	OpSub uint8 = 0x01
	OpMul uint8 = 0x02
	OpDiv uint8 = 0x03
	OpMod uint8 = 0x04
	OpAnd uint8 = 0x05
	OpOr  uint8 = 0x06
	OpXor uint8 = 0x07
	OpShl uint8 = 0x08
	OpShr uint8 = 0x09
	// OpAssignBase..OpAssign are `+=` ... `>>=` (0x14-0x1d) and `=`.
	OpAssignBase uint8 = 0x14
	OpAssign     uint8 = 0x1e
	OpEq         uint8 = 0x28
	OpNe         uint8 = 0x29
	OpLe         uint8 = 0x2a
	OpLt         uint8 = 0x2b
	OpGe         uint8 = 0x2c
	OpGt         uint8 = 0x2d
	OpLand       uint8 = 0x3c
	OpLor        uint8 = 0x3d
)

// ExprKind tags the Expr variant (Go has no sum types, and the VM switches
// on this far more often than it needs Rust's exhaustive matching).
type ExprKind uint8

const (
	ExprInt ExprKind = iota
	// ExprStr is raw string bytes (unquoted, \" unescaped).
	ExprStr
	// ExprPrint is ###PRINT(expr).
	ExprPrint
	// ExprStoreRegister is the store register.
	ExprStoreRegister
	// ExprMem is bank[index].
	ExprMem
	// ExprUnary is -x (op 0x01) or +x (op 0x00).
	ExprUnary
	// ExprBinary is arithmetic, comparison, logical or assignment.
	ExprBinary
	// ExprComplex is `( data* )`, a tuple parameter.
	ExprComplex
	// ExprSpecial is `a<tag> ...`, a tagged parameter.
	ExprSpecial
)

// Expr is one parsed expression node.
//
// The variant fields are shared instead of boxed: Left/Right hold the two
// operands of Unary/Binary, Pieces the elements of Complex/Special, and
// Bank/Int the memory reference and constant payloads.
type Expr struct {
	Kind ExprKind
	Int  int32
	Str  []byte
	Op   uint8
	Bank uint8
	// Index is a memory reference's index for ExprMem.
	Index *Expr
	// Left/Right are the operands of ExprUnary/ExprBinary.
	Left, Right *Expr
	// Pieces are the elements of ExprComplex/ExprSpecial.
	Pieces []Expr
	// Tag is the tag of ExprSpecial.
	Tag int32
}

// IntExpr builds an integer constant.
func IntExpr(value int32) Expr { return Expr{Kind: ExprInt, Int: value} }

// StrExpr builds a string constant.
func StrExpr(value []byte) Expr { return Expr{Kind: ExprStr, Str: value} }

// IsString reports whether the expression yields a string.
func (e *Expr) IsString() bool {
	switch e.Kind {
	case ExprStr, ExprPrint:
		return true
	case ExprMem:
		return IsStringBank(e.Bank)
	default:
		return false
	}
}

// IsMemoryReference reports whether the expression names a variable.
func (e *Expr) IsMemoryReference() bool {
	return e.Kind == ExprMem || e.Kind == ExprStoreRegister
}

// ExprPieces returns the pieces of a complex or special parameter (a plain
// expression is a one-element tuple).
func (e *Expr) ExprPieces() []Expr {
	if e.Kind == ExprComplex || e.Kind == ExprSpecial {
		return e.Pieces
	}
	return []Expr{*e}
}

// SpecialTag is the tag of a special parameter.
func (e *Expr) SpecialTag() (int32, bool) {
	if e.Kind == ExprSpecial {
		return e.Tag, true
	}
	return 0, false
}

// String renders an expression for diagnostics.
func (e *Expr) String() string {
	if e == nil {
		return "<nil>"
	}
	switch e.Kind {
	case ExprInt:
		return fmt.Sprintf("%d", e.Int)
	case ExprStr:
		return fmt.Sprintf("%q", string(e.Str))
	case ExprPrint:
		return "###PRINT(" + e.Left.String() + ")"
	case ExprStoreRegister:
		return "store"
	case ExprMem:
		return fmt.Sprintf("mem[%d][%s]", e.Bank, e.Index.String())
	case ExprUnary:
		return fmt.Sprintf("(\\%02x %s)", e.Op, e.Left.String())
	case ExprBinary:
		return fmt.Sprintf("(%s \\%02x %s)", e.Left.String(), e.Op, e.Right.String())
	case ExprComplex:
		return fmt.Sprintf("tuple%v", e.Pieces)
	case ExprSpecial:
		return fmt.Sprintf("special(%d)%v", e.Tag, e.Pieces)
	default:
		return "<expr>"
	}
}

// binaryExpr folds constant arithmetic. The compiler emits `$ 0xff n` for
// literals, so this mostly matters for negative numbers and constant
// conditions.
func binaryExpr(operation uint8, left, right Expr) Expr {
	if left.Kind == ExprInt && right.Kind == ExprInt {
		if !(operation >= OpAssignBase && operation <= OpAssign) {
			if value, ok := BinaryOp(operation, left.Int, right.Int); ok {
				return IntExpr(value)
			}
		}
	}
	return Expr{Kind: ExprBinary, Op: operation, Left: &left, Right: &right}
}

// BinaryOp applies a non-assigning binary operator (or the arithmetic part
// of an assigning one). Division and modulo by zero leave the left operand,
// shifts are masked, and arithmetic wraps like the original's 32-bit ints.
func BinaryOp(operation uint8, lhs, rhs int32) (int32, bool) {
	arithmetic := operation
	if operation >= OpAssignBase && operation < OpAssign {
		arithmetic = operation - OpAssignBase
	}
	switch arithmetic {
	case OpAdd:
		return lhs + rhs, true
	case OpSub:
		return lhs - rhs, true
	case OpMul:
		return lhs * rhs, true
	case OpDiv:
		if rhs == 0 {
			return lhs, true
		}
		return lhs / rhs, true
	case OpMod:
		if rhs == 0 {
			return lhs, true
		}
		return lhs % rhs, true
	case OpAnd:
		return lhs & rhs, true
	case OpOr:
		return lhs | rhs, true
	case OpXor:
		return lhs ^ rhs, true
	case OpShl:
		return lhs << (uint32(rhs) & 31), true
	case OpShr:
		return lhs >> (uint32(rhs) & 31), true
	case OpEq:
		return boolInt(lhs == rhs), true
	case OpNe:
		return boolInt(lhs != rhs), true
	case OpLe:
		return boolInt(lhs <= rhs), true
	case OpLt:
		return boolInt(lhs < rhs), true
	case OpGe:
		return boolInt(lhs >= rhs), true
	case OpGt:
		return boolInt(lhs > rhs), true
	case OpLand:
		return boolInt(lhs != 0 && rhs != 0), true
	case OpLor:
		return boolInt(lhs != 0 || rhs != 0), true
	default:
		return 0, false
	}
}

func boolInt(value bool) int32 {
	if value {
		return 1
	}
	return 0
}

// Parser is a cursor over bytecode for the recursive-descent decoder.
type Parser struct {
	Data []byte
	Pos  int
	Nls  Nls
}

// NewParser starts a parser at the beginning of data.
func NewParser(data []byte, nls Nls) *Parser { return &Parser{Data: data, Nls: nls} }

// At is the byte at the cursor plus offset, or 0 past the end.
func (p *Parser) At(offset int) byte {
	if p.Pos+offset < 0 || p.Pos+offset >= len(p.Data) {
		return 0
	}
	return p.Data[p.Pos+offset]
}

// Peek is the byte at the cursor.
func (p *Parser) Peek() byte { return p.At(0) }

// Rest is the unread tail.
func (p *Parser) Rest() []byte {
	if p.Pos >= len(p.Data) {
		return nil
	}
	return p.Data[p.Pos:]
}

// EOF reports whether the cursor is at the end.
func (p *Parser) EOF() bool { return p.Pos >= len(p.Data) }

func (p *Parser) expect(b byte, context string) error {
	if p.Peek() != b {
		return fmt.Errorf("format: expected %q in %s, found 0x%02x at 0x%x", b, context, p.Peek(), p.Pos)
	}
	p.Pos++
	return nil
}

// ReadI32 reads a little-endian int32.
func (p *Parser) ReadI32() (int32, error) {
	if p.Pos+4 > len(p.Data) {
		return 0, fmt.Errorf("format: truncated integer at 0x%x", p.Pos)
	}
	value := int32(uint32(p.Data[p.Pos]) | uint32(p.Data[p.Pos+1])<<8 | uint32(p.Data[p.Pos+2])<<16 | uint32(p.Data[p.Pos+3])<<24)
	p.Pos += 4
	return value, nil
}

// ReadI16 reads a little-endian int16.
func (p *Parser) ReadI16() (int16, error) {
	if p.Pos+2 > len(p.Data) {
		return 0, fmt.Errorf("format: truncated integer at 0x%x", p.Pos)
	}
	value := int16(uint16(p.Data[p.Pos]) | uint16(p.Data[p.Pos+1])<<8)
	p.Pos += 2
	return value, nil
}

func (p *Parser) token() (Expr, error) {
	switch p.Peek() {
	case 0xff:
		p.Pos++
		value, err := p.ReadI32()
		return IntExpr(value), err
	case 0xc8:
		p.Pos++
		return Expr{Kind: ExprStoreRegister}, nil
	default:
		if p.At(1) == '[' {
			bank := p.Peek()
			p.Pos += 2
			index, err := p.expression()
			if err != nil {
				return Expr{}, err
			}
			if err := p.expect(']', "memory reference"); err != nil {
				return Expr{}, err
			}
			return Expr{Kind: ExprMem, Bank: bank, Index: &index}, nil
		}
		return Expr{}, fmt.Errorf("format: unknown expression token 0x%02x at 0x%x", p.Peek(), p.Pos)
	}
}

func (p *Parser) term() (Expr, error) {
	switch {
	case p.Peek() == '$':
		p.Pos++
		return p.token()
	case p.Peek() == '\\' && p.At(1) == 0x00:
		p.Pos += 2
		return p.term()
	case p.Peek() == '\\' && p.At(1) == 0x01:
		p.Pos += 2
		operand, err := p.term()
		if err != nil {
			return Expr{}, err
		}
		if operand.Kind == ExprInt {
			return IntExpr(-operand.Int), nil
		}
		return Expr{Kind: ExprUnary, Op: 0x01, Left: &operand}, nil
	case p.Peek() == '(':
		p.Pos++
		inner, err := p.boolean()
		if err != nil {
			return Expr{}, err
		}
		if err := p.expect(')', "parenthesised expression"); err != nil {
			return Expr{}, err
		}
		return inner, nil
	case p.Peek() == 0 && p.EOF():
		return Expr{}, errors.New("format: unexpected end of expression")
	default:
		return Expr{}, fmt.Errorf("format: unknown expression term 0x%02x at 0x%x", p.Peek(), p.Pos)
	}
}

func (p *Parser) arithmetic() (Expr, error) {
	first, err := p.term()
	if err != nil {
		return Expr{}, err
	}
	left, err := p.highPrecedence(first)
	if err != nil {
		return Expr{}, err
	}
	for p.Peek() == '\\' && (p.At(1) == 0x00 || p.At(1) == 0x01) {
		operation := p.At(1)
		p.Pos += 2
		term, err := p.term()
		if err != nil {
			return Expr{}, err
		}
		right, err := p.highPrecedence(term)
		if err != nil {
			return Expr{}, err
		}
		left = binaryExpr(operation, left, right)
	}
	return left, nil
}

func (p *Parser) highPrecedence(left Expr) (Expr, error) {
	for p.Peek() == '\\' && p.At(1) >= 0x02 && p.At(1) <= 0x09 {
		operation := p.At(1)
		p.Pos += 2
		right, err := p.term()
		if err != nil {
			return Expr{}, err
		}
		left = binaryExpr(operation, left, right)
	}
	return left, nil
}

func (p *Parser) condition() (Expr, error) {
	left, err := p.arithmetic()
	if err != nil {
		return Expr{}, err
	}
	for p.Peek() == '\\' && p.At(1) >= OpEq && p.At(1) <= OpGt {
		operation := p.At(1)
		p.Pos += 2
		right, err := p.arithmetic()
		if err != nil {
			return Expr{}, err
		}
		left = binaryExpr(operation, left, right)
	}
	return left, nil
}

func (p *Parser) and() (Expr, error) {
	left, err := p.condition()
	if err != nil {
		return Expr{}, err
	}
	for p.Peek() == '\\' && p.At(1) == '<' {
		p.Pos += 2
		right, err := p.condition()
		if err != nil {
			return Expr{}, err
		}
		left = binaryExpr(OpLand, left, right)
	}
	return left, nil
}

func (p *Parser) boolean() (Expr, error) {
	left, err := p.and()
	if err != nil {
		return Expr{}, err
	}
	for p.Peek() == '\\' && p.At(1) == '=' {
		p.Pos += 2
		right, err := p.and()
		if err != nil {
			return Expr{}, err
		}
		left = binaryExpr(OpLor, left, right)
	}
	return left, nil
}

// expression parses a full (boolean) expression.
func (p *Parser) expression() (Expr, error) { return p.boolean() }

// Expression is the exported entry for a full expression.
func (p *Parser) Expression() (Expr, error) { return p.expression() }

// Assignment parses a `$` assignment statement.
func (p *Parser) Assignment() (Expr, error) {
	target, err := p.term()
	if err != nil {
		return Expr{}, err
	}
	if p.Peek() != '\\' {
		return Expr{}, fmt.Errorf("format: expected an assignment operator at 0x%x", p.Pos)
	}
	operation := p.At(1)
	p.Pos += 2
	if operation < OpAssignBase || operation > OpAssign {
		return Expr{}, fmt.Errorf("format: undefined assignment operator 0x%02x", operation)
	}
	value, err := p.expression()
	if err != nil {
		return Expr{}, err
	}
	return Expr{Kind: ExprBinary, Op: operation, Left: &target, Right: &value}, nil
}

func (p *Parser) isStringStart() bool {
	c := p.Peek()
	return p.Nls.IsLead(c) || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
		c == ' ' || c == '?' || c == '_' || c == '"' ||
		hasPrefix(p.Rest(), []byte("###PRINT("))
}

func (p *Parser) isUnescapedQuote(start, at int) bool {
	return at < len(p.Data) && p.Data[at] == '"' && (at == start || p.Data[at-1] != '\\')
}

// StringLen is the length of the string token at the cursor.
func (p *Parser) StringLen() (int, error) {
	start := p.Pos
	end := start
	quoted := false
	for {
		if end >= len(p.Data) {
			break
		}
		c := p.Data[end]
		if quoted {
			if p.isUnescapedQuote(start, end) {
				end++
				break
			}
		} else {
			quoted = p.isUnescapedQuote(start, end)
			if hasPrefix(p.Data[end:], []byte("###PRINT(")) {
				inner := &Parser{Data: p.Data, Pos: end + 9, Nls: p.Nls}
				if _, err := inner.expression(); err != nil {
					return 0, err
				}
				end = inner.Pos + 1
				continue
			}
			// 'a' + a control byte is the tag of a following special
			// parameter, not part of an unquoted string.
			tag := c == 'a' && end+1 < len(p.Data) && p.Data[end+1] < 0x20
			allowed := (!tag && (p.Nls.IsLead(c) || isASCIIAlnum(c))) ||
				c == ' ' || c == '?' || c == '_' || c == '"' || c == '\\'
			if !allowed {
				break
			}
		}
		end += p.Nls.CharLen(c)
	}
	if end > len(p.Data) {
		end = len(p.Data)
	}
	return end - start, nil
}

func isASCIIAlnum(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func hasPrefix(data, prefix []byte) bool {
	if len(data) < len(prefix) {
		return false
	}
	for i := range prefix {
		if data[i] != prefix[i] {
			return false
		}
	}
	return true
}

func (p *Parser) str() (Expr, error) {
	length, err := p.StringLen()
	if err != nil {
		return Expr{}, err
	}
	raw := p.Data[p.Pos : p.Pos+length]
	p.Pos += length
	if hasPrefix(raw, []byte("###PRINT(")) {
		inner := NewParser(raw[len("###PRINT("):], p.Nls)
		expression, err := inner.expression()
		if err != nil {
			return Expr{}, err
		}
		return Expr{Kind: ExprPrint, Left: &expression}, nil
	}
	body := raw
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		body = raw[1 : len(raw)-1]
	}
	return StrExpr(unescapeQuotes(body)), nil
}

// Data parses one command parameter in "data" form.
func (p *Parser) DataValue() (Expr, error) {
	for p.Peek() == ',' || p.Peek() == '\n' {
		if p.Peek() == ',' {
			p.Pos++
		} else {
			p.Pos += 3
		}
	}
	if p.isStringStart() {
		return p.str()
	}
	switch p.Peek() {
	case 'a':
		p.Pos++
		tag := int32(p.Peek())
		p.Pos++
		if p.Peek() == 'a' {
			p.Pos++
			tag |= int32(p.Peek()) << 16
			p.Pos++
		}
		var pieces []Expr
		if p.Peek() == '(' {
			p.Pos++
			var err error
			pieces, err = p.piecesUntilClose()
			if err != nil {
				return Expr{}, err
			}
		} else {
			piece, err := p.DataValue()
			if err != nil {
				return Expr{}, err
			}
			pieces = []Expr{piece}
		}
		return Expr{Kind: ExprSpecial, Tag: tag, Pieces: pieces}, nil
	case '(':
		// A parenthesised expression unless it cannot be one (a tuple of
		// several values); parameters declared as tuples are re-read with
		// Complex.
		checkpoint := p.Pos
		if expression, err := p.expression(); err == nil {
			return expression, nil
		}
		p.Pos = checkpoint + 1
		pieces, err := p.piecesUntilClose()
		if err != nil {
			return Expr{}, err
		}
		return Expr{Kind: ExprComplex, Pieces: pieces}, nil
	default:
		return p.expression()
	}
}

// Complex parses a parameter declared as complex: a parenthesised list is
// always a tuple.
func (p *Parser) Complex() (Expr, error) {
	for p.Peek() == ',' {
		p.Pos++
	}
	if p.Peek() == '(' {
		p.Pos++
		pieces, err := p.piecesUntilClose()
		if err != nil {
			return Expr{}, err
		}
		return Expr{Kind: ExprComplex, Pieces: pieces}, nil
	}
	return p.DataValue()
}

func (p *Parser) piecesUntilClose() ([]Expr, error) {
	var pieces []Expr
	for {
		for p.Peek() == ',' || p.Peek() == '\n' {
			if p.Peek() == ',' {
				p.Pos++
			} else {
				p.Pos += 3
			}
		}
		if p.Peek() == ')' {
			p.Pos++
			return pieces, nil
		}
		if p.EOF() {
			return nil, errors.New("format: unterminated parameter list")
		}
		piece, err := p.DataValue()
		if err != nil {
			return nil, err
		}
		pieces = append(pieces, piece)
	}
}

// DataLen is the byte length of one data parameter at the cursor (the
// extent the original tokenizer assigns, used to split parameter lists).
func (p *Parser) DataLen() (int, error) {
	probe := *p
	if err := probe.skipData(); err != nil {
		return 0, err
	}
	return probe.Pos - p.Pos, nil
}

func (p *Parser) skipData() error {
	switch p.Peek() {
	case ',':
		p.Pos++
		return p.skipData()
	case '\n':
		p.Pos += 3
		return p.skipData()
	}
	if p.isStringStart() {
		length, err := p.StringLen()
		if err != nil {
			return err
		}
		p.Pos += length
		return nil
	}
	if p.Peek() == 'a' || p.Peek() == '(' {
		if p.Peek() == 'a' {
			p.Pos += 2
			if p.Peek() == 'a' {
				p.Pos += 2
			}
			if p.Peek() != '(' {
				return p.skipData()
			}
		}
		p.Pos++
		for {
			for p.Peek() == ',' || p.Peek() == '\n' {
				if p.Peek() == ',' {
					p.Pos++
				} else {
					p.Pos += 3
				}
			}
			if p.Peek() == ')' {
				break
			}
			if p.EOF() {
				return errors.New("format: unterminated parameter list")
			}
			if err := p.skipData(); err != nil {
				return err
			}
		}
		p.Pos++
		if p.Peek() == '\\' {
			return p.skipExpressionTail()
		}
		return nil
	}
	_, err := p.expression()
	return err
}

// skipExpressionTail handles a parenthesised group that turned out to start
// an expression.
func (p *Parser) skipExpressionTail() error {
	for p.Peek() == '\\' {
		p.Pos += 2
		if _, err := p.term(); err != nil {
			return err
		}
	}
	return nil
}

func unescapeQuotes(bytes []byte) []byte {
	out := make([]byte, 0, len(bytes))
	for i := 0; i < len(bytes); {
		if bytes[i] == '\\' && i+1 < len(bytes) && bytes[i+1] == '"' {
			out = append(out, '"')
			i += 2
		} else {
			out = append(out, bytes[i])
			i++
		}
	}
	return out
}

// EncodeInt encodes an integer constant (tests and tools).
func EncodeInt(value int32) []byte {
	return []byte{'$', 0xff, byte(value), byte(value >> 8), byte(value >> 16), byte(value >> 24)}
}

// EncodeMem encodes a memory reference (tests and tools).
func EncodeMem(bank uint8, index int32) []byte {
	out := []byte{'$', bank, '['}
	out = append(out, EncodeInt(index)...)
	return append(out, ']')
}

// EncodeBinary joins two encoded operands with an operator.
func EncodeBinary(left []byte, operation uint8, right []byte) []byte {
	out := append([]byte{}, left...)
	out = append(out, '\\', operation)
	return append(out, right...)
}

// EncodeQuoted quotes a string constant.
func EncodeQuoted(text []byte) []byte {
	out := []byte{'"'}
	out = append(out, text...)
	return append(out, '"')
}
