package script

import "fmt"

// at resolves a word position to its validated record.
func at(p *program, pc WordIndex) (*Record, Status) {
	if uint64(pc) >= uint64(len(p.recordIndex)) || p.recordIndex[pc] == NoWord {
		return nil, failure(ErrorInvalidFormat, pc, "PC does not name a record")
	}
	return &p.records[p.recordIndex[pc]], OKStatus()
}

// afterBody returns the word after the body starting at pc. A braced body
// (CONTROL OPEN) is followed through its span instead of its own length.
func afterBody(p *program, pc WordIndex) (WordIndex, Status) {
	r, status := at(p, pc)
	if !status.OK() {
		return 0, status
	}
	if r.Identify != identifyControl || r.Code != controlOpen {
		return pc + r.Length, OKStatus()
	}
	if r.Length < 4 {
		return 0, failure(ErrorInvalidFormat, pc, "Missing block extent")
	}
	span := p.words[pc+3]
	if span < r.Length || uint64(span) > uint64(len(p.words))-uint64(pc) {
		return 0, failure(ErrorInvalidFormat, pc, "Block exceeds script")
	}
	next := pc + span
	if uint64(next) < uint64(len(p.words)) {
		if _, status := at(p, next); !status.OK() {
			return 0, status
		}
	}
	return next, OKStatus()
}

// instruction returns the record starting at pc, or nil.
func instruction(p *program, pc WordIndex) *Record {
	if uint64(pc) >= uint64(len(p.recordIndex)) || p.recordIndex[pc] == NoWord {
		return nil
	}
	return &p.records[p.recordIndex[pc]]
}

// beforeInstruction returns the record that ends exactly at pc, or nil.
func beforeInstruction(p *program, pc WordIndex) *Record {
	low, high := 0, len(p.records)
	for low < high {
		mid := int(uint(low+high) >> 1)
		if p.records[mid].PC < pc {
			low = mid + 1
		} else {
			high = mid
		}
	}
	if low == 0 {
		return nil
	}
	previous := &p.records[low-1]
	if previous.PC+previous.Length == pc {
		return previous
	}
	return nil
}

func isDialogue(r *Record) bool {
	return r.Identify == identifySystemCommand &&
		(r.Code == commandPrint || r.Code == commandLPrint || r.Code == commandAppend)
}

func (s *CExecScript) finishExec(status Status, code Word, used uint64) ExecResult {
	s.lastStatus = status
	return ExecResult{Status: status, ReturnCode: code, PC: s.pc, WorkUsed: used}
}

// Exec runs the VM until a yield, a control word, an error or the work budget.
// Work is charged before the host is invoked so a budget yield never re-runs a
// partially executed instruction.
func (s *CExecScript) Exec(workBudget uint64, yieldOnEndif bool) (result ExecResult) {
	if s.executing {
		return s.finishExec(failure(ErrorBusy, s.pc, "Reentrant execution"), 0, 0)
	}
	if s.program == nil {
		return s.finishExec(failure(ErrorNotLoaded, NoWord, "No script loaded"), 0, 0)
	}
	if s.selection != nil {
		return s.finishExec(OKStatus(), commandSelect, 0)
	}
	s.executing = true
	defer func() { s.executing = false }()
	defer func() {
		if recovered := recover(); recovered != nil {
			result = s.finishExec(failure(ErrorCallbackFailed, s.pc, fmt.Sprint(recovered)), 0, result.WorkUsed)
		}
	}()
	p := s.program
	w := p.words
	s.eval.program = p
	s.eval.host = s.callback
	var used uint64
	for uint64(s.pc) < uint64(len(w)) {
		r, status := at(p, s.pc)
		if !status.OK() {
			return s.finishExec(status, 0, used)
		}
		end := s.pc + r.Length
		// Data records are charged one word, executable records their length.
		cost := uint64(r.Length)
		if r.Identify == identifyData {
			cost = 1
		}
		if cost > workBudget-used {
			return s.finishExec(failure(ErrorBudgetExhausted, s.pc, "Execution work budget exhausted"), 0, used)
		}
		used += cost
		loop := p.loopBack[p.recordIndex[s.pc]]
		next := end
		if loop != NoWord {
			next = loop
		}
		if r.Identify == identifyData {
			s.pc = end
			continue
		}
		if r.Identify == identifyControl {
			switch r.Code {
			case controlEnd, controlNext:
				return s.finishExec(OKStatus(), r.Code, used)
			case controlExit, controlEndKoma, controlEndFilm:
				s.pc = next
				return s.finishExec(OKStatus(), r.Code, used)
			case controlEndIf:
				s.pc = next
				if yieldOnEndif {
					return s.finishExec(OKStatus(), r.Code, used)
				}
				continue
			case controlNop, controlOpen, controlClose:
				s.pc = next
				continue
			case controlIf, controlElsif, controlWhile:
				if r.Code == controlElsif && s.pc != s.conditionalEntry {
					var st Status
					s.pc, st = afterBody(p, end)
					if !st.OK() {
						return s.finishExec(st, 0, used)
					}
					continue
				}
				cursor := s.pc + 3
				test, st := s.eval.Read(&cursor, end)
				if !st.OK() {
					return s.finishExec(st, 0, used)
				}
				if cursor != end {
					return s.finishExec(failure(ErrorInvalidFormat, s.pc, "Trailing condition expression"), 0, used)
				}
				s.conditionalEntry = NoWord
				if test > 0 {
					s.pc = end
					continue
				}
				s.pc, st = afterBody(p, end)
				if !st.OK() {
					return s.finishExec(st, 0, used)
				}
				if r.Code != controlWhile && uint64(s.pc) < uint64(len(w)) {
					sibling, siblingStatus := at(p, s.pc)
					if !siblingStatus.OK() {
						return s.finishExec(siblingStatus, 0, used)
					}
					if sibling.Identify == identifyControl && sibling.Code == controlElse {
						s.pc += sibling.Length
					} else if sibling.Identify == identifyControl && sibling.Code == controlElsif {
						s.conditionalEntry = s.pc
					}
				}
				continue
			case controlElse, controlCase:
				var st Status
				s.pc, st = afterBody(p, end)
				if !st.OK() {
					return s.finishExec(st, 0, used)
				}
				continue
			case controlGoto:
				if r.Length < 4 {
					return s.finishExec(failure(ErrorInvalidFormat, s.pc, "Missing GOTO target"), 0, used)
				}
				target := w[s.pc+3]
				if _, st := at(p, target); !st.OK() {
					return s.finishExec(st, 0, used)
				}
				s.pc = target
				continue
			case controlSub:
				if r.Length < 5 || w[s.pc+3] >= Word(len(p.labels)) {
					return s.finishExec(failure(ErrorInvalidFormat, s.pc, "Invalid SUB label"), 0, used)
				}
				if s.callDepth >= len(s.callFrames) {
					return s.finishExec(failure(ErrorCallStackOverflow, s.pc, "SUB stack limit"), 0, used)
				}
				s.callFrames[s.callDepth] = CallFrame{ReturnPC: next, ID: w[s.pc+4]}
				s.callDepth++
				s.pc = p.labels[w[s.pc+3]]
				continue
			case controlReturn:
				if s.callDepth == 0 {
					return s.finishExec(failure(ErrorCallStackUnderflow, s.pc, "RETURN without SUB"), 0, used)
				}
				s.callDepth--
				s.pc = s.callFrames[s.callDepth].ReturnPC
				continue
			case controlScript, controlSubScript, controlScriptJump:
				target, ok := p.strings.Get(w[s.pc+3])
				if !ok {
					return s.finishExec(failure(ErrorInvalidFormat, s.pc, "Script transfer name outside table"), 0, used)
				}
				if s.prepareScript != nil {
					if st := s.prepareScript(r.Code, target); !st.OK() {
						return s.finishExec(st, 0, used)
					}
				}
				s.callback.ReceiveScriptCommand(r.Code, 0, target, 0)
				if r.Code != controlScriptJump {
					s.scriptCallSlotValid = r.Length == 5
					if s.scriptCallSlotValid {
						s.scriptCallSlot = w[s.pc+4]
					} else {
						s.scriptCallSlot = 0
					}
				}
				s.pc = next
				return s.finishExec(OKStatus(), r.Code, used)
			default:
				unhandledInstruction(s.callback, s.pc, r.Identify, r.Code)
				s.pc = next
				continue
			}
		}
		if r.Identify == identifyCalcu {
			cursor := s.pc + 3
			if _, st := s.eval.Read(&cursor, end); !st.OK() {
				return s.finishExec(st, 0, used)
			}
			if cursor != end {
				return s.finishExec(failure(ErrorInvalidFormat, s.pc, "Trailing calculation data"), 0, used)
			}
		} else if r.Identify == identifyFunction || r.Identify == identifyCommand {
			if r.Length < 4 {
				return s.finishExec(failure(ErrorInvalidFormat, s.pc, "Missing user argument count"), 0, used)
			}
			count := w[s.pc+3]
			if count > r.Length-4 {
				return s.finishExec(failure(ErrorInvalidFormat, s.pc, "User arguments exceed record"), 0, used)
			}
			cursor := s.pc + 4
			s.args = s.args[:0]
			for i := Word(0); i < count; i++ {
				value, st := s.eval.Read(&cursor, end)
				if !st.OK() {
					return s.finishExec(st, 0, used)
				}
				s.args = append(s.args, value)
			}
			command := r.Identify == identifyCommand
			if cursor != end && !(command && end-cursor == 1) {
				return s.finishExec(failure(ErrorInvalidFormat, s.pc, "Unexpected user record tail"), 0, used)
			}
			if command {
				s.commandCallSlot = r.CommandCallSlot
				s.pc = next
				if !receiveUserEvent(s.callback, r.Identify, r.Code, s.args) {
					unhandledInstruction(s.callback, r.PC, r.Identify, r.Code)
				}
				return s.finishExec(OKStatus(), userCommandReturn, used)
			}
			if (p.hasFunctionRegistry && uint64(r.Code) >= uint64(p.functionRegistrySize)) ||
				!receiveUserEvent(s.callback, r.Identify, r.Code, s.args) {
				unhandledInstruction(s.callback, s.pc, r.Identify, r.Code)
			}
			if p.hasFunctionRegistry && r.Code == p.stopF5ID {
				clearSkipFlags(s.callback)
			}
		} else if r.Identify == identifySystemFunction || r.Identify == identifySystemCommand {
			yield, st := s.systemEvent(r)
			if !st.OK() {
				return s.finishExec(st, 0, used)
			}
			if yield != 0 {
				if yield == commandSelect {
					s.pc = end
				} else {
					s.pc = next
				}
				return s.finishExec(OKStatus(), yield, used)
			}
		} else {
			unhandledInstruction(s.callback, s.pc, r.Identify, r.Code)
		}
		s.pc = next
	}
	return s.finishExec(OKStatus(), controlEnd, used)
}

// numbers decodes count raw words starting at first into the shared event
// buffer. The slice is borrowed by the callback only.
func (s *CExecScript) numbers(first WordIndex, count Word) []Value {
	s.eventParams = s.eventParams[:0]
	for i := Word(0); i < count; i++ {
		s.eventParams = append(s.eventParams, ValueFromWord(s.program.words[first+i]))
	}
	return s.eventParams
}

// selection decodes a SELECT record into options/prompts and the legacy
// numeric argument vector. Older writers end with just the adjustment id;
// newer ones append prompt count and timing fields.
func (s *CExecScript) decodeSelection(r *Record) (*ScriptSelection, Status) {
	p := s.program
	w := p.words
	pc := r.PC
	end := pc + r.Length
	if r.Length < 5 {
		return nil, failure(ErrorInvalidFormat, pc, "Invalid SELECT header")
	}
	options := w[pc+3]
	prompts := Word(0)
	if r.Length != options+5 {
		prompts = w[end-1]
	}
	if options == 0 || prompts > r.Length-5-options {
		return nil, failure(ErrorInvalidFormat, pc, "Invalid selection size")
	}
	total := options + prompts
	if uint64(pc)+4+uint64(total) > uint64(len(w)) {
		return nil, failure(ErrorInvalidFormat, pc, "Selection exceeds script")
	}
	out := &ScriptSelection{}
	s.eventParams = s.eventParams[:0]
	s.eventParams = append(s.eventParams, Value(options), Value(prompts))
	for i := Word(0); i < total; i++ {
		index := w[pc+4+i]
		message, ok := p.strings.Get(index)
		if !ok {
			return nil, failure(ErrorInvalidFormat, pc, "Selection string index outside table")
		}
		if i < prompts {
			// The compiler prefixes additional prompt lines with a marker byte.
			if len(message) > 0 {
				message = message[1:]
			}
			out.Messages = append(out.Messages, message)
		} else {
			out.Options = append(out.Options, message)
		}
		s.eventParams = append(s.eventParams, ValueFromWord(index))
	}
	if r.Length > total+5 {
		out.TimeLimit = ValueFromWord(w[end-2])
		out.AutoSelect = ValueFromWord(w[end-3])
	}
	if r.Length > total+6 {
		out.Special = ValueFromWord(w[end-4])
	}
	if r.Length > total+7 {
		out.Serial = ValueFromWord(w[end-5])
	}
	s.eventParams = append(s.eventParams, out.TimeLimit, out.AutoSelect, out.Special, out.Serial)
	return out, OKStatus()
}

// systemEvent decodes one system command/function and dispatches it. The
// returned yield is the control word the VM should report, or 0 to continue.
func (s *CExecScript) systemEvent(r *Record) (Word, Status) {
	p := s.program
	w := p.words
	pc := r.PC
	function := r.Identify == identifySystemFunction
	event := SystemEvent{Identify: r.Identify, Opcode: r.Code}
	var yield Word
	var choices *ScriptSelection
	if !function && (r.Code == commandPrint || r.Code == commandLPrint || r.Code == commandAppend) {
		event.Payload = SystemPayloadDialogue
		if r.Length < 3 {
			return 0, failure(ErrorInvalidFormat, pc, "Invalid dialogue fields")
		}
		event.Parameters = s.numbers(pc+3, r.Length-3)
		if len(event.Parameters) < 2 {
			return 0, failure(ErrorInvalidFormat, pc, "Invalid dialogue fields")
		}
		event.Primary = event.Parameters[1]
		if len(event.Parameters) > 2 {
			event.Trailing = event.Parameters[2]
			event.HasTrailing = true
		}
		text, ok := p.messages.Get(w[pc+3])
		if !ok {
			return 0, failure(ErrorInvalidFormat, pc, "Missing dialogue")
		}
		event.Text = text
		event.HasText = true
		yield = commandPrint
	} else if !function && r.Code == commandSelect {
		event.Payload = SystemPayloadSelection
		choice, status := s.decodeSelection(r)
		if !status.OK() {
			return 0, status
		}
		choices = choice
		event.Parameters = s.eventParams
		event.Primary = Value(len(event.Parameters))
		yield = commandSelect
	} else if function && r.Code == functionDebug {
		event.Payload = SystemPayloadDebug
		event.Primary = 1
		if r.Length < 4 {
			return 0, failure(ErrorInvalidFormat, pc, "Invalid DEBUG message index")
		}
		text, ok := p.messages.Get(w[pc+3])
		if !ok {
			return 0, failure(ErrorInvalidFormat, pc, "Missing debug message")
		}
		event.Text = text
		event.HasText = true
	} else if function && hasStringArgument(r.Code) {
		event.Payload = SystemPayloadNamed
		if r.Length < 5 {
			return 0, failure(ErrorInvalidFormat, pc, "Invalid string argument")
		}
		if r.Code == functionStoryName || r.Code == functionFilmName {
			event.Primary = 1
		} else {
			event.Primary = ValueFromWord(w[pc+3])
		}
		event.Parameters = s.numbers(pc+4, r.Length-4)
		if w[pc+4] != NoWord {
			text, ok := p.strings.Get(w[pc+4])
			if !ok {
				return 0, failure(ErrorInvalidFormat, pc, "Missing script string")
			}
			event.Text = text
			event.HasText = true
		}
	} else {
		if r.Length < 4 {
			return 0, failure(ErrorInvalidFormat, pc, "Invalid system argument count")
		}
		count := w[pc+3]
		if count > r.Length-4 {
			return 0, failure(ErrorInvalidFormat, pc, "Invalid system argument count")
		}
		event.Primary = Value(count)
		event.Parameters = s.numbers(pc+4, count)
		if r.Length-4 > count {
			event.Trailing = ValueFromWord(w[pc+4+count])
			event.HasTrailing = true
		}
		if function && r.Code == functionVoice {
			if count > 0 && w[pc+4] != NoWord {
				text, ok := p.strings.Get(w[pc+4])
				if !ok {
					return 0, failure(ErrorInvalidFormat, pc, "Missing voice name")
				}
				event.Text = text
				event.HasText = true
			}
			preReceiveOptionalScriptData(s.callback, r.Code, 1, event.Text, event.HasText)
		}
		// Adapt the original scalar callback signature while retaining every
		// physical argument above.
		if function && (r.Code == functionFilmTypeTime || r.Code == functionPrepareOverrap || r.Code == functionNoMessageWindow) {
			event.Payload = SystemPayloadScalar
			event.Primary = 0
			if len(event.Parameters) != 0 {
				event.Primary = event.Parameters[0]
			}
		}
		if !function && (r.Code == commandOverrap ||
			(r.Code == commandDraw && len(event.Parameters) != 0 && event.Parameters[0] != 0)) {
			yield = r.Code
		}
	}
	if !receiveSystemEvent(s.callback, &event) {
		unhandledInstruction(s.callback, pc, r.Identify, r.Code)
	}
	if choices != nil {
		s.selection = choices
	}
	return yield, OKStatus()
}

// GetString looks up a script string table entry.
func (s *CExecScript) GetString(index Word) (string, bool) {
	if s.program == nil {
		return "", false
	}
	return s.program.strings.Get(index)
}

// GetMessage looks up a message table entry.
func (s *CExecScript) GetMessage(index Word) (string, bool) {
	if s.program == nil {
		return "", false
	}
	return s.program.messages.Get(index)
}

// PendingSelection is the SELECT waiting for Choose, or nil. The pointer is
// borrowed: it is invalidated by the next Exec/Choose.
func (s *CExecScript) PendingSelection() *ScriptSelection { return s.selection }

func (s *CExecScript) discardSelection() bool {
	if s.executing || s.selection == nil {
		return false
	}
	s.selection = nil
	return true
}

// rebuildSelection reconstructs the pending SELECT from the record directly
// before the PC, used by snapshot/PC restore.
func (s *CExecScript) rebuildSelection() bool {
	if s.program == nil {
		return false
	}
	previous := beforeInstruction(s.program, s.pc)
	if previous == nil || previous.PC+previous.Length != s.pc ||
		previous.Identify != identifySystemCommand || previous.Code != commandSelect {
		return false
	}
	selection, status := s.decodeSelection(previous)
	if !status.OK() {
		return false
	}
	s.selection = selection
	return true
}

// Choose resumes a pending SELECT at the CASE branch matching a one-based
// option. timeout selects the end of the CASE list when no branch matches.
func (s *CExecScript) Choose(option Word, timeout bool) Status {
	if s.executing {
		return Status{Code: ErrorBusy, Word: s.pc, Detail: "Cannot select during a callback"}
	}
	if s.program == nil || s.selection == nil ||
		(!timeout && (option == 0 || uint64(option) > uint64(len(s.selection.Options)))) {
		return Status{Code: ErrorInvalidFormat, Word: s.pc, Detail: "No such pending option"}
	}
	p := s.program
	cursor := s.pc
	first, status := at(p, cursor)
	if !status.OK() {
		return s.fail(status)
	}
	if first.Identify == identifyControl && first.Code == controlOpen {
		cursor += first.Length
	}
	for uint64(cursor) < uint64(len(p.words)) {
		r, status := at(p, cursor)
		if !status.OK() {
			return s.fail(status)
		}
		if r.Identify != identifyControl || r.Code != controlCase {
			break
		}
		if r.Length < 4 {
			return s.fail(failure(ErrorInvalidFormat, cursor, "Missing CASE number"))
		}
		if p.words[cursor+3]&0xffff == option {
			s.pc = cursor + r.Length
			s.selection = nil
			s.lastStatus = OKStatus()
			return s.lastStatus
		}
		cursor, status = afterBody(p, cursor+r.Length)
		if !status.OK() {
			return s.fail(status)
		}
	}
	if timeout {
		// The original GetCase returns the end of the CASE list when the
		// script's automatic option has no matching branch.
		s.pc = cursor
		s.selection = nil
		s.lastStatus = OKStatus()
		return s.lastStatus
	}
	return s.fail(Status{Code: ErrorInvalidFormat, Word: s.pc, Detail: "Selection has no matching CASE"})
}

// SavedDialogue describes the dialogue record immediately before the PC.
func (s *CExecScript) SavedDialogue() (SavedDialogue, bool) {
	if s.program == nil {
		return SavedDialogue{}, false
	}
	record := beforeInstruction(s.program, s.pc)
	if record == nil || !isDialogue(record) {
		return SavedDialogue{}, false
	}
	w := s.program.words
	result := SavedDialogue{
		Word:       record.PC,
		Command:    record.Code,
		ID:         w[record.PC+4],
		TableIndex: w[record.PC+3],
	}
	if record.Length > 5 {
		result.Cutin = ValueFromWord(w[record.PC+5])
	}
	text, ok := s.GetMessage(result.TableIndex)
	if !ok {
		return SavedDialogue{}, false
	}
	result.Text = text
	return result, true
}

// SavedUserCommand describes the USER COMMAND record immediately before PC.
func (s *CExecScript) SavedUserCommand() (SavedUserCommand, bool) {
	if s.program == nil {
		return SavedUserCommand{}, false
	}
	record := beforeInstruction(s.program, s.pc)
	if record == nil || record.Identify != identifyCommand || record.Length < 4 {
		return SavedUserCommand{}, false
	}
	return SavedUserCommand{Command: record.Code, ArgumentCount: s.program.words[record.PC+3]}, true
}

// SavedSelectionID returns the saved id of a pending SELECT: the legacy inline
// word for 20-word scripts, otherwise the SELECT adjustment table index.
func (s *CExecScript) SavedSelectionID() (Word, bool) {
	if s.program == nil || s.selection == nil {
		return 0, false
	}
	previous := beforeInstruction(s.program, s.pc)
	if previous == nil || previous.Identify != identifySystemCommand || previous.Code != commandSelect {
		return 0, false
	}
	if s.program.words[0] == legacyHeaderWords {
		offset := 4 + Word(len(s.selection.Options)) + Word(len(s.selection.Messages))
		if offset >= previous.Length {
			return 0, false
		}
		return s.program.words[previous.PC+offset], true
	}
	for i, value := range s.program.adjustments[1] {
		if value == previous.PC {
			return Word(i), true
		}
	}
	return 0, false
}
