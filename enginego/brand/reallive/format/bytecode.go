package format

import "fmt"

// Decoded RealLive bytecode.
//
// A scenario's code is a flat sequence of elements:
//
//	first byte   element
//	0x00, ','    separator
//	'\n' i16     source line number
//	'@' / '!' i16 kidoku marker, or an entrypoint when the kidoku table entry is >= 1_000_000
//	'$'          expression statement (usually an assignment)
//	'#'          command: '# modtype module opcode:u16 argc:u16 overload' + parameters
//	anything else text output
//
// Jumps address byte offsets in the decompressed code; they are resolved to
// element indices when a scenario is loaded.

// Opcode identifies a command.
type Opcode struct {
	Modtype  uint8
	Module   uint8
	Opcode   uint16
	Overload uint8
}

// NewOpcode builds an opcode.
func NewOpcode(modtype, module uint8, opcode uint16, overload uint8) Opcode {
	return Opcode{Modtype: modtype, Module: module, Opcode: opcode, Overload: overload}
}

func (o Opcode) String() string {
	return fmt.Sprintf("op<%d:%03d:%05d, %d>", o.Modtype, o.Module, o.Opcode, o.Overload)
}

// Param is one command parameter: the parsed value and the raw bytes it
// came from (parameters declared as tuples are re-read from Raw).
type Param struct {
	Raw   []byte
	Value Expr
}

// Complex re-reads the raw bytes as a complex parameter.
func (p Param) Complex(nls Nls) (Expr, error) {
	return NewParser(p.Raw, nls).Complex()
}

// Select condition effects: '0' colour, '1' title, '2' hide, '3' blank,
// '4' cursor.
const (
	SelectEffectColour uint8 = '0'
	SelectEffectTitle  uint8 = '1'
	SelectEffectHide   uint8 = '2'
	SelectEffectBlank  uint8 = '3'
	SelectEffectCursor uint8 = '4'
)

// SelectCondition is one `(condition effect argument)` group of an option.
type SelectCondition struct {
	Condition *Expr
	Effect    uint8
	Argument  *Expr
}

// SelectOption is one choice of a select command.
type SelectOption struct {
	Conditions []SelectCondition
	Text       Expr
	Line       int32
}

// Select is the decoded payload of a select command.
type Select struct {
	Window  *Expr
	Options []SelectOption
}

// CommandKind is the non-standard encoding a command uses.
type CommandKind uint8

const (
	CommandPlain CommandKind = iota
	CommandGoto
	CommandGotoIf
	CommandGotoOn
	CommandGotoCase
	CommandGosubWith
	CommandSelect
)

// Command is a decoded `#` element.
type Command struct {
	Op     Opcode
	Argc   uint16
	Params []Param
	Kind   CommandKind

	// Target is the jump target of Goto/GotoIf/GosubWith.
	Target int
	// Condition is the optional GotoIf condition.
	Condition *Expr
	// Value is the switch value of GotoOn/GotoCase.
	Value Expr
	// Targets are the jump targets of GotoOn/GotoCase.
	Targets []int
	// Cases are the case expressions of GotoCase (nil is the default).
	Cases []*Expr
	// Select is the payload of a select command.
	Select Select
}

// TargetsOf returns every jump target (element indices after resolve).
func (c *Command) TargetsOf() []int {
	switch c.Kind {
	case CommandGoto, CommandGotoIf, CommandGosubWith:
		return []int{c.Target}
	case CommandGotoOn, CommandGotoCase:
		return c.Targets
	default:
		return nil
	}
}

func (c *Command) mapTargets(mapTarget func(int) (int, error)) error {
	switch c.Kind {
	case CommandGoto, CommandGotoIf, CommandGosubWith:
		target, err := mapTarget(c.Target)
		if err != nil {
			return err
		}
		c.Target = target
	case CommandGotoOn, CommandGotoCase:
		for i, target := range c.Targets {
			mapped, err := mapTarget(target)
			if err != nil {
				return err
			}
			c.Targets[i] = mapped
		}
	}
	return nil
}

// ElementKind tags the Element variant.
type ElementKind uint8

const (
	ElementComma ElementKind = iota
	ElementLine
	ElementKidoku
	ElementEntrypoint
	// ElementTextout is raw text-output bytes (quotes and escapes in place).
	ElementTextout
	ElementExpression
	ElementCommand
)

// Element is one decoded item of a script.
type Element struct {
	Kind       ElementKind
	Line       int32
	Kidoku     int32
	Entrypoint int32
	Raw        []byte
	Expr       Expr
	Command    Command
}

// ElementText returns text-output bytes with quoting removed.
func ElementText(raw []byte, nls Nls) []byte {
	out := make([]byte, 0, len(raw))
	quoted := false
	for i := 0; i < len(raw); {
		c := raw[i]
		switch {
		case c == '"':
			quoted = !quoted
			i++
		case !quoted && c == ',':
			// Unquoted commas separate text segments.
			i++
		case quoted && c == '\\':
			if i+1 < len(raw) && raw[i+1] == '"' {
				out = append(out, '"')
				i += 2
			} else {
				out = append(out, '\\')
				i++
			}
		default:
			length := nls.CharLen(c)
			if length > len(raw)-i {
				length = len(raw) - i
			}
			out = append(out, raw[i:i+length]...)
			i += length
		}
	}
	return out
}

// Script is a scenario's decoded code.
type Script struct {
	Elements []Element
	// Offsets is the byte offset of every element in the decompressed code.
	Offsets []uint32
	// Entrypoints maps entrypoint number to element index.
	Entrypoints map[int32]int
}

type scriptReader struct {
	data             []byte
	pos              int
	nls              Nls
	kidokuTable      []int32
	entrypointMarker byte
}

// ParseScript decodes code using the scenario's kidoku table.
func ParseScript(code []byte, kidokuTable []int32, nls Nls) (*Script, error) {
	script := &Script{Entrypoints: make(map[int32]int)}
	byOffset := make(map[int]int)
	reader := &scriptReader{data: code, nls: nls, kidokuTable: kidokuTable, entrypointMarker: '@'}
	for reader.pos < len(code) {
		start := reader.pos
		element, err := reader.element()
		if err != nil {
			return nil, fmt.Errorf("format: while decoding bytecode at 0x%x: %w", start, err)
		}
		if element.Kind == ElementEntrypoint {
			script.Entrypoints[element.Entrypoint] = len(script.Elements)
		}
		byOffset[start] = len(script.Elements)
		script.Offsets = append(script.Offsets, uint32(start))
		script.Elements = append(script.Elements, element)
		if reader.pos == start {
			reader.pos++
		}
	}
	count := len(script.Elements)
	for i := range script.Elements {
		if script.Elements[i].Kind != ElementCommand {
			continue
		}
		err := script.Elements[i].Command.mapTargets(func(offset int) (int, error) {
			// A jump to the very end of the code halts.
			if offset == len(code) {
				return count, nil
			}
			index, ok := byOffset[offset]
			if !ok {
				return 0, fmt.Errorf("format: jump to 0x%x is not an element boundary", offset)
			}
			return index, nil
		})
		if err != nil {
			return nil, err
		}
	}
	return script, nil
}

// Entrypoint returns the element index of an entrypoint.
func (s *Script) Entrypoint(number int32) (int, bool) {
	index, ok := s.Entrypoints[number]
	return index, ok
}

type flowKind uint8

const (
	flowNone flowKind = iota
	flowGoto
	flowGotoIf
	flowGotoOn
	flowGotoCase
	flowGosubWith
	flowSelect
)

// flowKindOf reports commands with a non-standard encoding (modtype 0).
// Modules 5 and 6 are the flow-control modules of later engine versions;
// their numbering is shifted relative to module 1.
func flowKindOf(module uint8, opcode uint16) flowKind {
	switch module {
	case 1:
		switch opcode {
		case 0, 5:
			return flowGoto
		case 1, 2, 6, 7:
			return flowGotoIf
		case 3, 8:
			return flowGotoOn
		case 4, 9:
			return flowGotoCase
		case 16:
			return flowGosubWith
		}
	case 5:
		switch opcode {
		case 1, 5:
			return flowGoto
		case 2, 6, 7:
			return flowGotoIf
		case 3, 8:
			return flowGotoOn
		case 4, 9:
			return flowGotoCase
		}
	case 6:
		switch opcode {
		case 1, 5:
			return flowGoto
		case 0, 2, 6, 7:
			return flowGotoIf
		case 3, 8:
			return flowGotoOn
		case 4, 9:
			return flowGotoCase
		case 16:
			return flowGosubWith
		}
	case 2:
		if opcode <= 3 || opcode == 16 {
			return flowSelect
		}
	}
	return flowNone
}

func (r *scriptReader) at(offset int) byte {
	if r.pos+offset < 0 || r.pos+offset >= len(r.data) {
		return 0
	}
	return r.data[r.pos+offset]
}

func (r *scriptReader) parser() *Parser { return &Parser{Data: r.data, Pos: r.pos, Nls: r.nls} }

func (r *scriptReader) readI16() (int32, error) {
	parser := r.parser()
	value, err := parser.ReadI16()
	if err != nil {
		return 0, err
	}
	r.pos = parser.Pos
	return int32(value), nil
}

func (r *scriptReader) readI32() (int32, error) {
	parser := r.parser()
	value, err := parser.ReadI32()
	if err != nil {
		return 0, err
	}
	r.pos = parser.Pos
	return value, nil
}

func (r *scriptReader) element() (Element, error) {
	switch r.at(0) {
	case 0, ',':
		r.pos++
		return Element{Kind: ElementComma}, nil
	case '\n':
		r.pos++
		line, err := r.readI16()
		return Element{Kind: ElementLine, Line: line}, err
	case '@', '!':
		marker := r.at(0)
		if marker == '!' {
			r.entrypointMarker = '!'
		}
		r.pos++
		index, err := r.readI16()
		if err != nil {
			return Element{}, err
		}
		value := int32(0)
		if index >= 0 && int(index) < len(r.kidokuTable) {
			value = r.kidokuTable[index]
		}
		if value >= 1_000_000 {
			return Element{Kind: ElementEntrypoint, Entrypoint: value - 1_000_000}, nil
		}
		return Element{Kind: ElementKidoku, Kidoku: index}, nil
	case '$':
		parser := r.parser()
		expression, err := parser.Assignment()
		if err != nil {
			return Element{}, err
		}
		r.pos = parser.Pos
		return Element{Kind: ElementExpression, Expr: expression}, nil
	case '#':
		return r.command()
	default:
		return Element{Kind: ElementTextout, Raw: r.textout()}, nil
	}
}

func (r *scriptReader) textout() []byte {
	start := r.pos
	end := start
	quoted := false
	for end < len(r.data) {
		c := r.data[end]
		if quoted {
			quoted = c != '"'
			if c == '\\' && end+1 < len(r.data) && r.data[end+1] == '"' {
				end++
			}
		} else {
			if c == ',' {
				end++
				if end < len(r.data) {
					c = r.data[end]
				} else {
					c = 0
				}
			}
			quoted = c == '"'
			if c == 0 || c == '#' || c == '$' || c == '\n' || c == '@' || c == r.entrypointMarker {
				break
			}
		}
		length := r.nls.CharLen(r.data[min(end, len(r.data)-1)])
		if length < 1 {
			length = 1
		}
		end += length
	}
	if end > len(r.data) {
		end = len(r.data)
	}
	r.pos = end
	return r.data[start:end]
}

func (r *scriptReader) command() (Element, error) {
	if r.pos+8 > len(r.data) {
		return Element{}, fmt.Errorf("format: truncated command at 0x%x", r.pos)
	}
	header := r.data[r.pos : r.pos+8]
	op := Opcode{
		Modtype:  header[1],
		Module:   header[2],
		Opcode:   uint16(header[3]) | uint16(header[4])<<8,
		Overload: header[7],
	}
	argc := uint16(header[5]) | uint16(header[6])<<8
	r.pos += 8
	flow := flowNone
	if op.Modtype == 0 {
		flow = flowKindOf(op.Module, op.Opcode)
	}
	command := Command{Op: op, Argc: argc}
	switch flow {
	case flowGoto:
		target, err := r.readI32()
		if err != nil {
			return Element{}, err
		}
		command.Kind = CommandGoto
		command.Target = int(target)
	case flowGotoIf:
		command.Kind = CommandGotoIf
		if r.at(0) == '(' {
			r.pos++
			parser := r.parser()
			condition, err := parser.Expression()
			if err != nil {
				return Element{}, err
			}
			r.pos = parser.Pos
			if r.at(0) != ')' {
				return Element{}, fmt.Errorf("format: expected ')' after a goto condition")
			}
			r.pos++
			command.Condition = &condition
		}
		target, err := r.readI32()
		if err != nil {
			return Element{}, err
		}
		command.Target = int(target)
	case flowGotoOn:
		value, err := r.expression()
		if err != nil {
			return Element{}, err
		}
		command.Kind = CommandGotoOn
		command.Value = value
		if err := r.expect('{'); err != nil {
			return Element{}, err
		}
		command.Targets = make([]int, 0, argc)
		for i := 0; i < int(argc); i++ {
			target, err := r.readI32()
			if err != nil {
				return Element{}, err
			}
			command.Targets = append(command.Targets, int(target))
		}
		if err := r.expect('}'); err != nil {
			return Element{}, err
		}
	case flowGotoCase:
		value, err := r.expression()
		if err != nil {
			return Element{}, err
		}
		command.Kind = CommandGotoCase
		command.Value = value
		if err := r.expect('{'); err != nil {
			return Element{}, err
		}
		command.Cases = make([]*Expr, 0, argc)
		command.Targets = make([]int, 0, argc)
		for i := 0; i < int(argc); i++ {
			if err := r.expect('('); err != nil {
				return Element{}, err
			}
			if r.at(0) == ')' {
				r.pos++
				command.Cases = append(command.Cases, nil)
			} else {
				expression, err := r.expression()
				if err != nil {
					return Element{}, err
				}
				if err := r.expect(')'); err != nil {
					return Element{}, err
				}
				command.Cases = append(command.Cases, &expression)
			}
			target, err := r.readI32()
			if err != nil {
				return Element{}, err
			}
			command.Targets = append(command.Targets, int(target))
		}
		if err := r.expect('}'); err != nil {
			return Element{}, err
		}
	case flowGosubWith:
		params, err := r.params()
		if err != nil {
			return Element{}, err
		}
		target, err := r.readI32()
		if err != nil {
			return Element{}, err
		}
		command.Kind = CommandGosubWith
		command.Params = params
		command.Target = int(target)
	case flowSelect:
		selectValue, err := r.selectOptions(argc)
		if err != nil {
			return Element{}, err
		}
		command.Kind = CommandSelect
		command.Select = selectValue
	default:
		params, err := r.params()
		if err != nil {
			return Element{}, err
		}
		command.Kind = CommandPlain
		command.Params = params
	}
	return Element{Kind: ElementCommand, Command: command}, nil
}

func (r *scriptReader) expect(b byte) error {
	if r.at(0) != b {
		return fmt.Errorf("format: expected %q at 0x%x, found 0x%02x", b, r.pos, r.at(0))
	}
	r.pos++
	return nil
}

func (r *scriptReader) expression() (Expr, error) {
	parser := r.parser()
	expression, err := parser.Expression()
	if err != nil {
		return Expr{}, err
	}
	r.pos = parser.Pos
	return expression, nil
}

func (r *scriptReader) params() ([]Param, error) {
	var params []Param
	if r.at(0) != '(' {
		return params, nil
	}
	r.pos++
	for {
		// Separators: commas and line markers (which may also precede the
		// closing parenthesis).
		switch r.at(0) {
		case ',':
			r.pos++
			continue
		case '\n':
			r.pos += 3
			continue
		case ')':
			r.pos++
			return params, nil
		}
		if r.pos >= len(r.data) {
			return nil, fmt.Errorf("format: unterminated parameter list")
		}
		parser := r.parser()
		length, err := parser.DataLen()
		if err != nil {
			return nil, err
		}
		if r.pos+length > len(r.data) {
			length = len(r.data) - r.pos
		}
		raw := append([]byte(nil), r.data[r.pos:r.pos+length]...)
		value, err := NewParser(raw, r.nls).DataValue()
		if err != nil {
			return nil, err
		}
		params = append(params, Param{Raw: raw, Value: value})
		r.pos += length
	}
}

func (r *scriptReader) selectOptions(argc uint16) (Select, error) {
	var out Select
	if r.at(0) == '(' {
		r.pos++
		window, err := r.expression()
		if err != nil {
			return out, err
		}
		if err := r.expect(')'); err != nil {
			return out, err
		}
		out.Window = &window
	}
	if err := r.expect('{'); err != nil {
		return out, err
	}
	if r.at(0) == '\n' {
		r.pos += 3
	}
	out.Options = make([]SelectOption, 0, argc)
	for i := 0; i < int(argc); i++ {
		for r.at(0) == ',' {
			r.pos++
		}
		var option SelectOption
		if r.at(0) == '(' {
			r.pos++
			for r.at(0) != ')' {
				if r.pos >= len(r.data) {
					return out, fmt.Errorf("format: unterminated select condition")
				}
				var condition *Expr
				if r.at(0) == '(' {
					value, err := r.expression()
					if err != nil {
						return out, err
					}
					condition = &value
				}
				effect := r.at(0)
				r.pos++
				takesArgument := effect != '2' && effect != '3'
				var argument *Expr
				if takesArgument && r.at(0) != ')' && !(r.at(0) >= '0' && r.at(0) <= '9') {
					value, err := r.expression()
					if err != nil {
						return out, err
					}
					argument = &value
				}
				option.Conditions = append(option.Conditions, SelectCondition{
					Condition: condition,
					Effect:    effect,
					Argument:  argument,
				})
			}
			r.pos++
		}
		parser := r.parser()
		length, err := parser.StringLen()
		if err != nil {
			return out, err
		}
		if r.pos+length > len(r.data) {
			length = len(r.data) - r.pos
		}
		raw := r.data[r.pos : r.pos+length]
		if len(raw) == 0 {
			option.Text = StrExpr(nil)
		} else {
			text, err := NewParser(raw, r.nls).DataValue()
			if err != nil {
				return out, err
			}
			option.Text = text
		}
		r.pos += length
		if r.at(0) != '\n' {
			return out, fmt.Errorf("format: expected a line marker after a select option")
		}
		r.pos++
		line, err := r.readI16()
		if err != nil {
			return out, err
		}
		option.Line = line
		out.Options = append(out.Options, option)
	}
	for r.at(0) == '\n' {
		r.pos += 3
	}
	if err := r.expect('}'); err != nil {
		return out, err
	}
	return out, nil
}

// AssembleCommand builds a command element (tests and tools).
func AssembleCommand(op Opcode, argc uint16, params [][]byte) []byte {
	out := []byte{'#', op.Modtype, op.Module, byte(op.Opcode), byte(op.Opcode >> 8), byte(argc), byte(argc >> 8), op.Overload}
	if len(params) > 0 {
		out = append(out, '(')
		for _, param := range params {
			out = append(out, param...)
		}
		out = append(out, ')')
	}
	return out
}

// AssembleLine encodes a source line marker.
func AssembleLine(number int16) []byte {
	return []byte{'\n', byte(number), byte(uint16(number) >> 8)}
}

// AssembleMarker encodes a kidoku/entrypoint marker.
func AssembleMarker(index int16) []byte {
	return []byte{'@', byte(index), byte(uint16(index) >> 8)}
}
