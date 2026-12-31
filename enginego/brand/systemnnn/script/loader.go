package script

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

const maxInt = int(^uint(0) >> 1)

func failure(code ErrorCode, word WordIndex, detail string) Status {
	return Status{Code: code, Word: word, Detail: detail}
}

// addressableByteCount mirrors the reference guard: the byte length must fit
// in a word index (byte/4 < NoWord) and in the host address space.
func addressableByteCount(bytes uint64) bool {
	return bytes/4 < uint64(NoWord) && bytes <= uint64(maxInt)
}

// ReadScriptFile reads an SPT file from disk. It is the default Reader for
// CExecScript.LoadFile.
func ReadScriptFile(filename string) ReadResult {
	if strings.IndexByte(filename, 0) >= 0 {
		return ReadResult{Status: failure(ErrorReadFailed, NoWord, "NUL in file path")}
	}
	info, err := os.Stat(filename)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ReadResult{Status: failure(ErrorNotFound, NoWord, "Script file not found")}
		}
		return ReadResult{Status: failure(ErrorReadFailed, NoWord, "Script is not a readable regular file")}
	}
	if !info.Mode().IsRegular() {
		return ReadResult{Status: failure(ErrorReadFailed, NoWord, "Script is not a readable regular file")}
	}
	length := uint64(info.Size())
	if !addressableByteCount(length) {
		return ReadResult{Status: failure(ErrorInvalidFormat, NoWord, "Script exceeds addressable word offsets")}
	}
	bytes, err := os.ReadFile(filename)
	if err != nil {
		return ReadResult{Status: failure(ErrorReadFailed, NoWord, "Cannot open or size script")}
	}
	if uint64(len(bytes)) != length {
		return ReadResult{Status: failure(ErrorReadFailed, NoWord, "Script changed size while reading")}
	}
	return ReadResult{Status: OKStatus(), Bytes: bytes, DeclaredSize: length}
}

// DecodeWords converts little-endian bytes to words with modulo-2^32 XOR key
// and additive increment stepping. It only checks alignment/size; SPT header
// validation happens in LoadBytes.
func DecodeWords(bytes []byte, parameters DecodeParameters) ([]Word, Status) {
	if !addressableByteCount(uint64(len(bytes))) || len(bytes)%4 != 0 {
		return nil, failure(ErrorInvalidFormat, NoWord, "Script must contain complete bounded 32-bit words")
	}
	words := make([]Word, 0, len(bytes)/4)
	key := parameters.XorKey
	increment := Word(0)
	for i := 0; i < len(bytes); i += 4 {
		encrypted := Word(bytes[i]) | Word(bytes[i+1])<<8 | Word(bytes[i+2])<<16 | Word(bytes[i+3])<<24
		words = append(words, (encrypted^key)+increment)
		key += parameters.KeyStep
		increment += parameters.IncrementStep
	}
	return words, OKStatus()
}

// CExecScript is a single-threaded, non-reentrant SPT VM. A failed load
// preserves the previous program, identity, PC and call frames.
type CExecScript struct {
	callback CallBack

	program *program
	pc      WordIndex

	callFrames [MaxCallDepth]CallFrame
	callDepth  int

	// scriptCallSlot is the independent SCRIPT source slot253; commandCallSlot
	// is the last USER COMMAND adjustment id (PC stack[254]).
	scriptCallSlot      Word
	scriptCallSlotValid bool
	commandCallSlot     Word

	selection        *ScriptSelection
	conditionalEntry WordIndex

	// prepareScript is installed only by a scheduler; bare VMs leave it nil.
	prepareScript func(code Word, target string) Status

	identity   string
	lastStatus Status
	executing  bool

	// Reusable scratch for the hot loop. The evaluator's operand stack and the
	// argument/event slices keep capacity across instructions.
	eval        Evaluator
	args        []Value
	eventParams []Value
}

// NewCExecScript creates a VM bound to a host callback. The callback must
// outlive the VM.
func NewCExecScript(callback CallBack) *CExecScript {
	vm := &CExecScript{
		callback:         callback,
		commandCallSlot:  NoWord,
		conditionalEntry: NoWord,
		lastStatus:       OKStatus(),
	}
	// The validator caps RPN stacks at 256 cells; size the reusable stack once.
	vm.eval.stack = make([]operand, 0, 256)
	return vm
}

// IsLoaded reports whether a program is installed.
func (s *CExecScript) IsLoaded() bool { return s.program != nil }

// GetPC returns the current word position.
func (s *CExecScript) GetPC() WordIndex { return s.pc }

// Identity is the filename or caller-supplied name of the loaded program.
func (s *CExecScript) Identity() string { return s.identity }

// LastStatus is the most recent VM status.
func (s *CExecScript) LastStatus() Status { return s.lastStatus }

// WordCount is the program length in words, or 0 when unloaded.
func (s *CExecScript) WordCount() int {
	if s.program == nil {
		return 0
	}
	return len(s.program.words)
}

// GetData reads one program word. It returns false when unloaded or out of
// range, leaving value untouched.
func (s *CExecScript) GetData(index WordIndex, value *Word) bool {
	if s.program == nil || uint64(index) >= uint64(len(s.program.words)) {
		return false
	}
	*value = s.program.words[index]
	return true
}

// GetCallDepth is the number of active SUB frames.
func (s *CExecScript) GetCallDepth() int { return s.callDepth }

// GetCallFrame reads a bottom-based active frame. It returns false when the
// index is out of range, leaving frame untouched.
func (s *CExecScript) GetCallFrame(index int, frame *CallFrame) bool {
	if index < 0 || index >= s.callDepth {
		return false
	}
	*frame = s.callFrames[index]
	return true
}

// HasFunctionRegistry reports whether a registry was bound at load time.
func (s *CExecScript) HasFunctionRegistry() bool {
	return s.program != nil && s.program.hasFunctionRegistry
}

// FunctionRegistrySize is the bound registry's function count.
func (s *CExecScript) FunctionRegistrySize() int {
	if s.program == nil {
		return 0
	}
	return s.program.functionRegistrySize
}

// BoundStopF5ID is the bound "stopf5" function id, or NoWord.
func (s *CExecScript) BoundStopF5ID() Word {
	if s.program == nil {
		return NoWord
	}
	return s.program.stopF5ID
}

// HasForegroundControls reports whether the program was loaded with the
// foreground control profile.
func (s *CExecScript) HasForegroundControls() bool {
	return s.program != nil && s.program.scriptControlProfile == ScriptControlForeground
}

// GetScriptCallSlot returns slot253 from the last SCRIPT/SUBSCRIPT transfer.
func (s *CExecScript) GetScriptCallSlot(out *Word) bool {
	if !s.scriptCallSlotValid {
		return false
	}
	*out = s.scriptCallSlot
	return true
}

// GetCommandCallSlot returns the last USER COMMAND adjustment id.
func (s *CExecScript) GetCommandCallSlot(out *Word) bool {
	if s.commandCallSlot == NoWord {
		return false
	}
	*out = s.commandCallSlot
	return true
}

// GetSkipFlags returns the host's shared skip flags.
func (s *CExecScript) GetSkipFlags() SkipFlags { return getSkipFlags(s.callback) }

// SetSkipFlags updates the host's shared skip flags.
func (s *CExecScript) SetSkipFlags(flags SkipFlags) { setSkipFlags(s.callback, flags) }

// Fingerprint is the FNV-1a hash of the program words and text tables, used by
// snapshot restore to verify the script has not changed.
func (s *CExecScript) Fingerprint() uint64 {
	if s.program == nil {
		return 0
	}
	return s.program.fingerprint
}

func (s *CExecScript) fail(status Status) Status {
	s.lastStatus = status
	return status
}

func (s *CExecScript) resetExecution() {
	s.pc = 0
	s.callFrames = [MaxCallDepth]CallFrame{}
	s.callDepth = 0
	s.scriptCallSlot = 0
	s.scriptCallSlotValid = false
	s.commandCallSlot = NoWord
	s.selection = nil
	s.conditionalEntry = NoWord
	s.lastStatus = OKStatus()
}

// LoadFile reads and installs a script. The reader may be nil to read from the
// filesystem; the registry may be nil. On failure the previous VM state stays.
func (s *CExecScript) LoadFile(filename string, parameters DecodeParameters, reader Reader, registry *FunctionRegistry, profile ScriptControlProfile) (status Status) {
	if s.executing {
		return s.fail(failure(ErrorBusy, NoWord, "VM operation already active"))
	}
	s.executing = true
	defer func() { s.executing = false }()
	defer func() {
		if recovered := recover(); recovered != nil {
			status = s.fail(failure(ErrorReadFailed, NoWord, fmt.Sprint(recovered)))
		}
	}()
	binding, snapshot := snapshotRegistry(registry)
	if !snapshot.OK() {
		return s.fail(snapshot)
	}
	if profile != ScriptControlClosed && profile != ScriptControlForeground {
		return s.fail(failure(ErrorInvalidFormat, NoWord, "Invalid script control profile"))
	}
	var input ReadResult
	if reader != nil {
		input = reader(filename)
	} else {
		input = ReadScriptFile(filename)
	}
	if !input.Status.OK() {
		return s.fail(input.Status)
	}
	if input.DeclaredSize != uint64(len(input.Bytes)) {
		return s.fail(failure(ErrorReadFailed, NoWord, "Reader returned an incomplete script"))
	}
	return s.installBytes(input.Bytes, filename, parameters, binding, profile)
}

// LoadBytes installs a script from memory. identity names it for saves.
func (s *CExecScript) LoadBytes(bytes []byte, identity string, parameters DecodeParameters, registry *FunctionRegistry, profile ScriptControlProfile) (status Status) {
	if s.executing {
		return s.fail(failure(ErrorBusy, NoWord, "VM operation already active"))
	}
	s.executing = true
	defer func() { s.executing = false }()
	defer func() {
		if recovered := recover(); recovered != nil {
			status = s.fail(failure(ErrorReadFailed, NoWord, fmt.Sprint(recovered)))
		}
	}()
	binding, snapshot := snapshotRegistry(registry)
	if !snapshot.OK() {
		return s.fail(snapshot)
	}
	if profile != ScriptControlClosed && profile != ScriptControlForeground {
		return s.fail(failure(ErrorInvalidFormat, NoWord, "Invalid script control profile"))
	}
	return s.installBytes(bytes, identity, parameters, binding, profile)
}

type functionBinding struct {
	present  bool
	size     int
	stopF5ID Word
}

func snapshotRegistry(registry *FunctionRegistry) (functionBinding, Status) {
	if registry == nil {
		return functionBinding{}, OKStatus()
	}
	if !registry.IsValid() {
		return functionBinding{}, failure(ErrorInvalidFormat, NoWord, "Function registry is invalid")
	}
	return functionBinding{present: true, size: registry.Size(), stopF5ID: registry.StopF5ID()}, OKStatus()
}

func (s *CExecScript) installBytes(bytes []byte, identity string, parameters DecodeParameters, binding functionBinding, profile ScriptControlProfile) Status {
	words, status := DecodeWords(bytes, parameters)
	if !status.OK() {
		return s.fail(status)
	}
	candidate := &program{
		words:                words,
		hasFunctionRegistry:  binding.present,
		functionRegistrySize: binding.size,
		stopF5ID:             binding.stopF5ID,
		scriptControlProfile: profile,
	}
	if status = validateProgram(candidate); !status.OK() {
		return s.fail(status)
	}
	candidate.fingerprint = fingerprintProgram(candidate)
	s.program = candidate
	s.identity = identity
	s.resetExecution()
	return s.lastStatus
}

// fingerprintProgram is the reference FNV-1a 64-bit hash over words (little
// endian) followed by string and message bytes.
func fingerprintProgram(p *program) uint64 {
	hash := uint64(14695981039346656037)
	for _, word := range p.words {
		for i := 0; i < 4; i++ {
			hash = (hash ^ uint64(byte(word>>(8*i)))) * 1099511628211
		}
	}
	for _, b := range p.strings.Bytes {
		hash = (hash ^ uint64(b)) * 1099511628211
	}
	for _, b := range p.messages.Bytes {
		hash = (hash ^ uint64(b)) * 1099511628211
	}
	return hash
}

type wordRange struct {
	first WordIndex
	end   WordIndex
}

// readTextTable expands a word-aligned text region, validates every pointer and
// requires each pointed-to string to be NUL terminated. The single backward
// terminator scan validates shared strings without rescanning suffixes.
func readTextTable(words []Word, r wordRange, count Word, output *TextTable) Status {
	if count > r.end-r.first {
		return failure(ErrorInvalidFormat, r.first, "Text pointer table exceeds record")
	}
	payload := r.first + count
	output.Bytes = make([]byte, 0, int(r.end-payload)*4)
	for i := payload; i < r.end; i++ {
		word := words[i]
		for shift := 0; shift < 32; shift += 8 {
			output.Bytes = append(output.Bytes, byte(word>>shift))
		}
	}
	terminated := len(output.Bytes)
	for terminated > 0 && output.Bytes[terminated-1] != 0 {
		terminated--
	}
	output.Offsets = make([]int, 0, count)
	for i := Word(0); i < count; i++ {
		at := words[r.first+i]
		if at < payload || at >= r.end {
			return failure(ErrorInvalidFormat, r.first+i, "Text pointer outside table")
		}
		offset := int(at-payload) * 4
		if offset >= terminated {
			return failure(ErrorInvalidFormat, at, "Unterminated text in table")
		}
		output.Offsets = append(output.Offsets, offset)
	}
	output.Values = make([]string, len(output.Offsets))
	for i, offset := range output.Offsets {
		end := offset
		for end < len(output.Bytes) && output.Bytes[end] != 0 {
			end++
		}
		output.Values[i] = string(output.Bytes[offset:end])
	}
	return OKStatus()
}

type shapeEntry struct {
	token    Word
	computed bool
}

// expressionShape validates RPN structure without evaluating values or calling
// the host. System-command numeric payloads are deliberately excluded: those
// are raw words, not expressions.
type expressionShape struct {
	program *program
	stack   []shapeEntry
}

func (e *expressionShape) operand(token Word, pc WordIndex) Status {
	kind := token & 0xffff0000
	if kind == tokenVar || kind == tokenNumber || token>>28 == 12 || token>>28 == 13 {
		return OKStatus()
	}
	if kind == tokenNumber32 {
		if token&0xffff < Word(len(e.program.constants)) {
			return OKStatus()
		}
		return failure(ErrorInvalidFormat, pc, "INT32 index outside table")
	}
	return failure(ErrorUnsupportedExpression, pc, "Invalid expression operand")
}

func shapeWritable(entry shapeEntry) bool {
	return !entry.computed && entry.token&0xffff0000 == tokenVar && entry.token&0xffff < 32768
}

func shapeArithmetic(op Word) bool {
	switch op {
	case '+', '-', '*', '/', '%', '&', '|', '^':
		return true
	}
	return false
}

func (e *expressionShape) read(cursor *WordIndex, end WordIndex) Status {
	words := e.program.words
	if *cursor >= end {
		return failure(ErrorInvalidFormat, *cursor, "Missing expression")
	}
	first := words[*cursor]
	*cursor++
	if first != tokenExpression {
		return e.operand(first, *cursor-1)
	}
	if *cursor >= end {
		return failure(ErrorInvalidFormat, *cursor, "Missing RPN length")
	}
	count := words[*cursor]
	*cursor++
	if count == 0 || count > end-*cursor {
		return failure(ErrorInvalidFormat, *cursor-1, "Invalid RPN extent")
	}
	limit := *cursor + count
	e.stack = e.stack[:0]
	for *cursor < limit {
		pc := *cursor
		*cursor++
		token := words[pc]
		kind := token & 0xffff0000
		op := token & 0xffff
		if token>>28 != 10 {
			if status := e.operand(token, pc); !status.OK() {
				return status
			}
			// The original evaluator's operand stack has 256 cells.
			if len(e.stack) >= 256 {
				return failure(ErrorInvalidFormat, pc, "RPN operand stack limit")
			}
			e.stack = append(e.stack, shapeEntry{token: token})
			continue
		}
		if kind == 0xa0000000 && op == '!' {
			if len(e.stack) == 0 {
				return failure(ErrorInvalidFormat, pc, "Missing unary operand")
			}
			entry := &e.stack[len(e.stack)-1]
			if !entry.computed && entry.token&0xffff0000 == tokenVar {
				if !shapeWritable(*entry) {
					return failure(ErrorInvalidFormat, pc, "Assignment requires a writable variable")
				}
			} else {
				*entry = shapeEntry{computed: true}
			}
			continue
		}
		assignment, known := false, false
		switch kind {
		case 0xa0000000:
			assignment = op == '='
			known = assignment || shapeArithmetic(op)
		case 0xa2000000:
			assignment = op != '='
			known = op == '=' || op == '!' || shapeArithmetic(op)
		case 0xa3000000:
			known = op == '=' || op == '&' || op == '|' || op == '^'
		case 0xa4000000:
			known = op == '<' || op == '>'
		case 0xa5000000:
			known = op == '<' || op == '>' || op == '=' || op == '!'
		}
		if !known {
			return failure(ErrorUnsupportedExpression, pc, "Unknown RPN operator")
		}
		if len(e.stack) < 2 {
			return failure(ErrorInvalidFormat, pc, "Missing binary operand")
		}
		e.stack = e.stack[:len(e.stack)-1]
		left := &e.stack[len(e.stack)-1]
		if assignment {
			if !shapeWritable(*left) {
				return failure(ErrorInvalidFormat, pc, "Assignment requires a writable variable")
			}
		} else {
			*left = shapeEntry{computed: true}
		}
	}
	if len(e.stack) != 1 {
		return failure(ErrorInvalidFormat, *cursor, "RPN did not produce one result")
	}
	return OKStatus()
}

// validateProgram ports the reference SPT validator: header/table layout,
// record boundaries, label/film tables, control-body structure, RPN shape and
// per-opcode argument extents. It fills every derived index the VM uses.
func validateProgram(p *program) Status {
	w := p.words
	if len(w) < int(legacyHeaderWords) || uint64(w[0]) > uint64(len(w)) ||
		(w[0] != legacyHeaderWords && w[0] != adjustmentHeaderWords) ||
		w[1] != identifyData || w[2] != dataHeader {
		return failure(ErrorInvalidFormat, NoWord, "Invalid 20- or 32-word SPT header")
	}
	headerWords := w[0]
	hasAdjustments := headerWords == adjustmentHeaderWords
	magic := [4]Word{0x48545053, 0x45444145, 0x20203052, 0x00202020}
	for i, want := range magic {
		if w[12+i] != want {
			return failure(ErrorUnsupportedFormat, 12, "Expected SPTHEADER0")
		}
	}

	// The original VM reads text through the header's absolute pointer tables,
	// not through the enclosing DATA record lengths: translation tools may move
	// strings while keeping the producer's old DATA lengths. Text regions are
	// therefore bounded by independently typed neighbouring tables; executable
	// record lengths stay strict.
	rawTable := func(pc WordIndex, kind Word) bool {
		return pc >= headerWords && uint64(pc)+4 <= uint64(len(w)) &&
			w[pc] >= 4 && w[pc+1] == identifyData && w[pc+2] == dataTable && w[pc+3] == kind
	}
	headerTable := func(field int, kind Word) WordIndex {
		if w[field] < 4 {
			return NoWord
		}
		pc := w[field] - 4
		if rawTable(pc, kind) {
			return pc
		}
		return NoWord
	}
	messageRecord := headerTable(5, 0x44440002)
	stringRecord := headerTable(7, 0x44440001)
	constantRecord := headerTable(18, 0x44440004)
	if constantRecord != NoWord && w[constantRecord] > Word(len(w)-int(constantRecord)) {
		constantRecord = NoWord
	}
	relocatedEmptyConstants := false
	if hasAdjustments && constantRecord == NoWord {
		subRecord := headerTable(20, 0x44440005)
		// EndBuild writes STRING, INT32, SUB in order. A stale optional INT32
		// pointer is recoverable only for the exact empty table directly before
		// the independently addressed SUB table. Never infer a nonempty pool:
		// NUMBER32 accesses still require a validated entry.
		if subRecord != NoWord && subRecord >= 4 &&
			uint64(w[subRecord]) <= uint64(len(w))-uint64(subRecord) &&
			rawTable(subRecord-4, 0x44440004) && w[subRecord-4] == 4 {
			constantRecord = subRecord - 4
			relocatedEmptyConstants = true
		}
	}
	headerTextLayout := messageRecord != NoWord && stringRecord != NoWord && constantRecord != NoWord &&
		uint64(messageRecord)+4 <= uint64(stringRecord) && uint64(stringRecord)+4 <= uint64(constantRecord)
	if !headerTextLayout {
		relocatedEmptyConstants = false
	}

	p.recordIndex = make([]WordIndex, len(w))
	for i := range p.recordIndex {
		p.recordIndex[i] = NoWord
	}
	for pc := 0; pc < len(w); {
		length := w[pc]
		if headerTextLayout && WordIndex(pc) == messageRecord {
			length = stringRecord - messageRecord
		} else if headerTextLayout && WordIndex(pc) == stringRecord {
			length = constantRecord - stringRecord
		}
		if length < 3 || uint64(length) > uint64(len(w)-pc) {
			return failure(ErrorInvalidFormat, WordIndex(pc), "Record length exceeds script")
		}
		p.recordIndex[pc] = WordIndex(len(p.records))
		p.records = append(p.records, Record{PC: WordIndex(pc), Length: length, Identify: w[pc+1], Code: w[pc+2]})
		pc += int(length)
	}

	table := func(pc WordIndex, kind Word, out *wordRange) bool {
		if uint64(pc) >= uint64(len(w)) || p.recordIndex[pc] == NoWord {
			return false
		}
		r := &p.records[p.recordIndex[pc]]
		if r.Identify != identifyData || r.Code != dataTable || r.Length < 4 || w[pc+3] != kind {
			return false
		}
		out.first = pc + 4
		out.end = pc + r.Length
		return true
	}

	kinds := [7]Word{0x44440002, 0x44440001, 0x44440004, 0x44440005, 0x44440006, 0x44440007, 0x44440008}
	fields := [7]int{5, 7, 18, 20, 21, 22, 23}
	var tables [7]wordRange
	// Some 20-word scripts omit the INT32 table and leave its pointer at zero.
	legacyTableCount := 3
	if w[18] == 0 {
		legacyTableCount = 2
	}
	tableCount := legacyTableCount
	if hasAdjustments {
		tableCount = len(kinds)
	}
	for i := 0; i < tableCount; i++ {
		address := w[fields[i]]
		if i == 2 && relocatedEmptyConstants {
			address = constantRecord + 4
		}
		if address < 4 || !table(address-4, kinds[i], &tables[i]) {
			return failure(ErrorInvalidFormat, WordIndex(fields[i]), "Invalid base table pointer")
		}
	}

	status := readTextTable(w, tables[0], w[4], &p.messages)
	if !status.OK() {
		return status
	}
	status = readTextTable(w, tables[1], w[6], &p.strings)
	if !status.OK() {
		return status
	}
	if relocatedEmptyConstants {
		// Establish that the inferred empty pool immediately follows actual
		// string data rather than an unreferenced tail.
		if len(p.strings.Offsets) == 0 {
			if len(p.strings.Bytes) != 0 {
				return failure(ErrorInvalidFormat, tables[1].first, "Unexpected data after empty string table")
			}
		} else {
			last := 0
			for _, offset := range p.strings.Offsets {
				if offset > last {
					last = offset
				}
			}
			terminator := last
			for terminator < len(p.strings.Bytes) && p.strings.Bytes[terminator] != 0 {
				terminator++
			}
			end := terminator + 1
			if len(p.strings.Bytes)-end >= 4 {
				return failure(ErrorInvalidFormat, tables[1].first, "Unreferenced data after relocated string table")
			}
		}
	}
	for i := tables[2].first; i < tables[2].end; i++ {
		p.constants = append(p.constants, ValueFromWord(w[i]))
	}
	for i := 3; i < tableCount; i++ {
		r := tables[i]
		p.adjustments[i-3] = append([]Word(nil), w[r.first:r.end]...)
	}

	hasLabels := w[9] != 0 || w[16] != 0 || w[17] != 0 || w[8] != 0 || w[10] != 0
	if hasLabels {
		var labels, films, koma wordRange
		if w[9] < 4 || !table(w[9]-4, tableLabel, &labels) ||
			!table(w[16], tableLabel, &films) || !table(w[17], tableLabel, &koma) ||
			w[8] != labels.end-labels.first || w[10] > w[8] ||
			films.end-films.first != w[8]-w[10] {
			return failure(ErrorInvalidFormat, 9, "Invalid label table pointers or counts")
		}
		p.labels = append(p.labels, w[labels.first:labels.end]...)
		p.filmKomaOffsets = append(p.filmKomaOffsets, w[films.first:films.end]...)
		p.komaTargets = append(p.komaTargets, w[koma.first:koma.end]...)
		executable := func(dest Word) bool {
			return uint64(dest) < uint64(len(w)) && p.recordIndex[dest] != NoWord &&
				p.records[p.recordIndex[dest]].Identify != identifyData
		}
		for i := 0; i < len(p.labels); i++ {
			if !executable(p.labels[i]) || (i > 0 && p.labels[i-1] >= p.labels[i]) {
				return failure(ErrorInvalidFormat, labels.first+WordIndex(i), "Invalid label target or order")
			}
		}
		for i := 0; i < len(p.filmKomaOffsets); i++ {
			if uint64(p.filmKomaOffsets[i]) > uint64(len(p.komaTargets)) ||
				(i == 0 && p.filmKomaOffsets[i] != 0) ||
				(i > 0 && p.filmKomaOffsets[i-1] > p.filmKomaOffsets[i]) {
				return failure(ErrorInvalidFormat, films.first+WordIndex(i), "Invalid film koma offset")
			}
		}
		if len(p.filmKomaOffsets) == 0 && len(p.komaTargets) != 0 {
			return failure(ErrorInvalidFormat, koma.first, "Koma targets without film")
		}
		for i := 0; i < len(p.komaTargets); i++ {
			if !executable(p.komaTargets[i]) || (i > 0 && p.komaTargets[i-1] >= p.komaTargets[i]) {
				return failure(ErrorInvalidFormat, koma.first+WordIndex(i), "Invalid koma target or order")
			}
		}
		for i := 0; i < len(p.filmKomaOffsets); i++ {
			label := int(w[10]) + i
			last := len(p.komaTargets)
			if i+1 < len(p.filmKomaOffsets) {
				last = int(p.filmKomaOffsets[i+1])
			}
			for k := int(p.filmKomaOffsets[i]); k < last; k++ {
				if p.komaTargets[k] < p.labels[label] ||
					(label+1 < len(p.labels) && p.komaTargets[k] >= p.labels[label+1]) {
					return failure(ErrorInvalidFormat, koma.first+WordIndex(k), "Koma target outside film")
				}
			}
		}
	}

	p.loopBack = make([]WordIndex, len(p.records))
	for i := range p.loopBack {
		p.loopBack[i] = NoWord
	}
	expressions := expressionShape{program: p}
	type blockSpan struct{ first, second WordIndex }
	var blocks []blockSpan
	branchEnds := make([]bool, len(p.records))
	subSlot := Word(0)
	for i := 1; i < len(p.records); i++ {
		r := &p.records[i]
		pc := r.PC
		recordEnd := pc + r.Length
		if r.Identify == identifyControl {
			var required Word
			switch r.Code {
			case controlNop, controlElse, controlEnd, controlNext, controlReturn,
				controlExit, controlEndFilm, controlEndKoma, controlEndIf, controlClose:
				required = 3
			case controlOpen, controlGoto, controlCase, controlScriptJump:
				required = 4
			case controlSub:
				required = 5
			case controlScript, controlSubScript:
				if hasAdjustments {
					required = 5
				} else {
					required = 4
				}
			}
			if required != 0 && r.Length != required {
				return failure(ErrorInvalidFormat, pc, "Invalid control record length")
			}
			if r.Code == controlOpen {
				span := w[pc+3]
				if span < 4 || uint64(span) > uint64(len(w))-uint64(pc) || len(blocks) >= maxBlockDepth {
					return failure(ErrorInvalidFormat, pc, "Invalid block span or depth")
				}
				blocks = append(blocks, blockSpan{pc, span})
			} else if r.Code == controlClose {
				if len(blocks) == 0 || blocks[len(blocks)-1].first+blocks[len(blocks)-1].second != recordEnd {
					return failure(ErrorInvalidFormat, pc, "Unmatched block close")
				}
				blocks = blocks[:len(blocks)-1]
			}
			if r.Code == controlIf || r.Code == controlElsif || r.Code == controlElse ||
				r.Code == controlWhile || r.Code == controlCase {
				if (r.Code == controlElsif || r.Code == controlElse) && !branchEnds[i] {
					return failure(ErrorInvalidFormat, pc, "Orphan branch")
				}
				if i+1 >= len(p.records) || p.records[i+1].Identify == identifyData ||
					(p.records[i+1].Identify == identifyControl &&
						(p.records[i+1].Code == controlClose || p.records[i+1].Code == controlElse || p.records[i+1].Code == controlElsif)) {
					return failure(ErrorInvalidFormat, pc, "Missing control body")
				}
				if r.Code == controlIf || r.Code == controlElsif {
					body := &p.records[i+1]
					span := body.Length
					if body.Identify == identifyControl && body.Code == controlOpen && body.Length == 4 {
						span = w[body.PC+3]
					}
					if uint64(span) > uint64(len(w))-uint64(body.PC) {
						return failure(ErrorInvalidFormat, body.PC, "Invalid branch body")
					}
					after := body.PC + span
					if uint64(after) < uint64(len(w)) && p.recordIndex[after] != NoWord {
						branchEnds[p.recordIndex[after]] = true
					}
				}
			}
			if hasAdjustments && hasLabels && (r.Code == controlSub || r.Code == controlGoto) {
				if subSlot >= Word(len(p.adjustments[0])) ||
					(r.Code == controlSub && (w[pc+4] != subSlot || p.adjustments[0][subSlot] != pc)) {
					return failure(ErrorInvalidFormat, pc, "Invalid SUB adjustment registry")
				}
				subSlot++
			}
		}
		if r.Identify == identifyCalcu || (r.Identify == identifyControl &&
			(r.Code == controlIf || r.Code == controlElsif || r.Code == controlWhile)) {
			cursor := pc + 3
			if status := expressions.read(&cursor, recordEnd); !status.OK() {
				return status
			}
			if cursor != recordEnd {
				return failure(ErrorInvalidFormat, pc, "Trailing expression data")
			}
		} else if r.Identify == identifyCommand || r.Identify == identifyFunction {
			if r.Length < 4 || w[pc+3] > r.Length-4 {
				return failure(ErrorInvalidFormat, pc, "User arguments exceed record")
			}
			count := w[pc+3]
			cursor := pc + 4
			for arg := Word(0); arg < count; arg++ {
				if status := expressions.read(&cursor, recordEnd); !status.OK() {
					return status
				}
			}
			if cursor != recordEnd && !(r.Identify == identifyCommand && recordEnd-cursor == 1) {
				return failure(ErrorInvalidFormat, pc, "Unexpected user record tail")
			}
			if cursor < recordEnd {
				slot := w[cursor]
				if slot < Word(len(p.adjustments[2])) && p.adjustments[2][slot] == pc {
					r.CommandCallSlot = slot
				}
			}
		} else if r.Identify == identifyControl {
			if r.Code == controlGoto && (r.Length < 4 || uint64(w[pc+3]) >= uint64(len(w)) ||
				p.recordIndex[w[pc+3]] == NoWord || p.records[p.recordIndex[w[pc+3]]].Identify == identifyData) {
				return failure(ErrorInvalidFormat, pc, "GOTO does not name a record")
			}
			if r.Code == controlSub && (r.Length < 5 || w[pc+3] >= Word(len(p.labels))) {
				return failure(ErrorInvalidFormat, pc, "Invalid SUB label")
			}
			if r.Code == controlSub && (i+1 >= len(p.records) || p.records[i+1].Identify == identifyData) {
				return failure(ErrorInvalidFormat, pc, "SUB lacks executable return record")
			}
			if r.Code == controlScript || r.Code == controlSubScript || r.Code == controlScriptJump {
				if w[pc+3] >= Word(len(p.strings.Offsets)) {
					return failure(ErrorInvalidFormat, pc, "Invalid script transfer fields")
				}
			}
		}
		if r.Identify == identifySystemCommand || r.Identify == identifySystemFunction {
			function := r.Identify == identifySystemFunction
			dialogue := !function && (r.Code == commandPrint || r.Code == commandLPrint || r.Code == commandAppend)
			if dialogue {
				if r.Length < 5 || w[pc+3] >= Word(len(p.messages.Offsets)) {
					return failure(ErrorInvalidFormat, pc, "Invalid dialogue fields")
				}
			} else if function && r.Code == functionDebug {
				// DEBUG carries a message table index in word 3.
				if r.Length < 4 || w[pc+3] >= Word(len(p.messages.Offsets)) {
					return failure(ErrorInvalidFormat, pc, "Invalid DEBUG message index")
				}
			} else if function && hasStringArgument(r.Code) {
				if r.Length < 5 || (w[pc+4] != NoWord && w[pc+4] >= Word(len(p.strings.Offsets))) {
					return failure(ErrorInvalidFormat, pc, "Invalid string argument")
				}
				if (r.Code == functionLoadDWQ || r.Code == functionPreloadDWQ) &&
					(r.Length != 5 || w[pc+4] == NoWord) {
					return failure(ErrorInvalidFormat, pc, "Invalid graphic filename record")
				}
			} else if !function && r.Code == commandSelect {
				if r.Length < 5 || w[pc+3] > r.Length-5 {
					return failure(ErrorInvalidFormat, pc, "Invalid SELECT header")
				}
			} else {
				if r.Length < 4 || w[pc+3] > r.Length-4 || r.Length-4-w[pc+3] > 1 {
					return failure(ErrorInvalidFormat, pc, "Invalid system argument count")
				}
				count := w[pc+3]
				if count > MaxNumericEventParameters || (r.Length-4 != count && !(function && r.Code == functionVoice)) {
					return failure(ErrorInvalidFormat, pc, "Invalid numeric event extent")
				}
				var minimum Word
				switch {
				case !function && r.Code == commandDraw:
					minimum = 1
				case !function && r.Code == commandOverrap:
					minimum = 2
				case function && r.Code == functionSetEffect:
					minimum = 2
				case function && r.Code == functionSetEffectRect:
					minimum = 9
				case function && r.Code == functionClearEffectLayer:
					minimum = 1
				}
				if count < minimum {
					return failure(ErrorInvalidFormat, pc, "Too few numeric event parameters")
				}
				if function && r.Code == functionVoice && w[pc+3] > 0 && w[pc+4] != NoWord &&
					w[pc+4] >= Word(len(p.strings.Offsets)) {
					return failure(ErrorInvalidFormat, pc, "Invalid voice string index")
				}
			}
		}
		// A fallthrough at the end of a WHILE body repeats it unless the
		// compiler emitted its own back jump.
		if r.Identify != identifyControl || r.Code != controlWhile || i+1 >= len(p.records) {
			continue
		}
		body := &p.records[i+1]
		braced := body.Identify == identifyControl && body.Code == controlOpen
		if braced && body.Length < 4 {
			continue
		}
		span := body.Length
		if braced {
			span = w[body.PC+3]
		}
		if span < body.Length || uint64(span) > uint64(len(w))-uint64(body.PC) {
			continue
		}
		end := body.PC + span
		next := uint64(len(p.records))
		if uint64(end) != uint64(len(w)) {
			next = uint64(p.recordIndex[end])
		}
		if next <= uint64(i+1) || next > uint64(len(p.records)) {
			continue
		}
		backJump := func(x *Record) bool {
			return x.Identify == identifyControl && x.Code == controlGoto && x.Length >= 4 && w[x.PC+3] == pc
		}
		if next < uint64(len(p.records)) && backJump(&p.records[next]) {
			continue
		}
		p.loopBack[next-1] = pc
	}
	if len(blocks) != 0 {
		return failure(ErrorInvalidFormat, blocks[len(blocks)-1].first, "Unclosed block")
	}
	if hasAdjustments && hasLabels && subSlot != Word(len(p.adjustments[0])) {
		return failure(ErrorInvalidFormat, tables[3].first, "Extra SUB adjustment entries")
	}
	return OKStatus()
}
