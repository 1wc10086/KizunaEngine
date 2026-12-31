package vm

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"kizuna/enginego/brand/softpal/format"
)

// maxTempGrow bounds on-demand growth of the temp work bank. Native memory is
// a fixed mapping; the reference grows unbounded, which a hostile offset could
// turn into an allocation attack, so the port stops at 1M words (4 MiB).
const maxTempGrow = 0x100000

// fileExt is the file/string extcall group (category 18). It ports the
// reference runtime handlers. The session supplies access to installation data.
func (m *Machine) fileExt(index uint16, a *Assets) (Outcome, bool) {
	switch index {
	case 1: // app_exec(path)
		args := m.popArgs(1)
		if len(args) != 1 {
			return blockOutcome(), true
		}
		// Native runs ShellExecuteA; the VM must not launch host programs,
		// so the resolved target is only recorded.
		m.Files.AppExecTarget = m.resolveExtString(args[0], a)
		return valueOutcome(1), true

	case 3: // string_not_equal(lhs, rhs)
		args := m.popArgs(2)
		if len(args) != 2 {
			return blockOutcome(), true
		}
		lhs := strings.ToLower(m.resolveExtString(args[0], a))
		rhs := strings.ToLower(m.resolveExtString(args[1], a))
		if lhs != rhs {
			return valueOutcome(1), true
		}
		return valueOutcome(0), true

	case 4: // strcatf_string(dst, suffix)
		args := m.popArgs(2)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		dst := args[0]
		suffix := m.resolveExtString(args[1], a)
		if slot, ok := dynamicStringIndex(dst); ok {
			m.Strings.Set(slot, m.Strings.Get(slot)+suffix)
		}
		return valueOutcome(1), true

	case 5: // strgetcf(text, offset, len)
		args := m.popArgs(3)
		if len(args) != 3 {
			return blockOutcome(), true
		}
		text := m.resolveExtString(args[0], a)
		offset := int(args[1])
		if offset < 0 {
			offset = 0
		}
		length := int(args[2])
		if length < 0 {
			length = 0
		}
		return valueOutcome(strGetCharOrInt(text, offset, length)), true

	case 6: // string_alloc
		// Native keeps a 16-slot rotating ring of empty dynamic buffers and
		// returns slot|0x10000000; later strcpy/strcat fill the slot.
		m.popArgs(1)
		slot := m.Strings.cursor % 16
		if slot < 0 {
			slot += 16
		}
		m.Strings.cursor = (slot + 1) % 16
		m.Strings.Set(slot, "")
		return valueOutcome(dynamicStringHandle(slot)), true

	case 7: // strcpyf_string(dst, source, len)
		args := m.popArgs(3)
		if len(args) < 3 {
			return blockOutcome(), true
		}
		value := m.resolveExtString(args[1], a)
		if args[2] >= 0 {
			value = truncateBytes(value, int(args[2]))
		}
		if slot, ok := dynamicStringIndex(args[0]); ok {
			m.Strings.Set(slot, value)
		}
		return valueOutcome(1), true

	case 8: // file_exist(name)
		args := m.popArgs(1)
		if len(args) != 1 {
			return blockOutcome(), true
		}
		name := m.resolveExtString(args[0], a)
		if name == "" {
			return valueOutcome(0), true
		}
		if a.ResourceExists != nil {
			return valueOutcome(boolInt(a.ResourceExists(name))), true
		}
		_, exists := assetBytesByName(name, a)
		return valueOutcome(boolInt(exists)), true

	case 9: // wsprint(dst, format, value0..value7)
		args := m.popArgs(10)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		formatted := m.wsprintFormat(args, a)
		if slot, ok := dynamicStringIndex(args[0]); ok {
			m.Strings.Set(slot, formatted)
		}
		return valueOutcome(1), true

	case 10: // check_disc(label)
		args := m.popArgs(1)
		if len(args) != 1 {
			return blockOutcome(), true
		}
		// Native scans the CD-ROM volume label; the reference takes the
		// permissive debug path. Keep that compatibility answer.
		_ = m.resolveExtString(args[0], a)
		return valueOutcome(1), true

	case 12: // strlen(value)
		// Some call sites leave seven 0x0FFFFFFF filler operands under the
		// string handle; the reference pops eight in that shape so the
		// caller's argument frame stays intact.
		count := 1
		if len(m.Stack) >= 8 {
			padded := true
			for _, v := range m.Stack[len(m.Stack)-8 : len(m.Stack)-1] {
				if v != 0x0FFF_FFFF {
					padded = false
					break
				}
			}
			if padded {
				count = 8
			}
		}
		args := m.popArgs(count)
		if len(args) == 0 {
			return valueOutcome(0), true
		}
		text, ok := m.resolveScriptString(args[0], a)
		if !ok {
			return valueOutcome(0), true
		}
		return valueOutcome(int32(len(text))), true

	case 13: // process_checkpoint_set(id)
		args := m.popArgs(1)
		id := int32(0)
		if len(args) > 0 {
			id = args[0]
		}
		m.Files.CheckpointID = id
		return valueOutcome(1), true

	case 14: // update_access(key)
		args := m.popArgs(1)
		if len(args) != 1 {
			return blockOutcome(), true
		}
		m.Files.AccessUpdates[m.accessKey(args[0], a)] = 1
		return valueOutcome(1), true

	case 15: // system_task_value
		m.popArgs(0)
		// Compatibility non-zero value expected by startup scripts.
		return valueOutcome(1), true

	case 17: // work_process_value(value)
		args := m.popArgs(1)
		if len(args) != 1 {
			return blockOutcome(), true
		}
		m.Files.WorkProcessAttached = true
		return valueOutcome(args[0]), true

	case 18: // strreplace_string(dst, needle, replacement)
		args := m.popArgs(3)
		if len(args) < 3 {
			return blockOutcome(), true
		}
		slot, ok := dynamicStringIndex(args[0])
		if !ok {
			return valueOutcome(1), true
		}
		needle, _ := m.resolveScriptString(args[1], a)
		replacement, _ := m.resolveScriptString(args[2], a)
		if needle != "" {
			m.Strings.Set(slot, strings.Replace(m.Strings.Get(slot), needle, replacement, 1))
		}
		return valueOutcome(1), true

	case 21: // strlenf(value): byte length in the archive encoding
		args := m.popArgs(1)
		if len(args) == 0 {
			return valueOutcome(0), true
		}
		text, ok := m.resolveScriptString(args[0], a)
		if !ok {
			return valueOutcome(0), true
		}
		length := len(text)
		if encoded, err := a.NLS.Encode(text); err == nil {
			length = len(encoded)
		}
		return valueOutcome(int32(length)), true

	case 28: // attach_work_process
		m.popArgs(0)
		m.Files.WorkProcessAttached = true
		return valueOutcome(1), true

	case 29: // detach_work_process
		m.popArgs(0)
		m.Files.WorkProcessAttached = false
		return valueOutcome(1), true

	case 30: // openfile(name)
		args := m.popArgs(1)
		if len(args) == 0 {
			return valueOutcome(0), true
		}
		name, ok := m.resolveExtResource(args[0], a)
		if !ok {
			return valueOutcome(0), true
		}
		var bytes []byte
		if a.OpenResource != nil {
			var err error
			bytes, err = a.OpenResource(name)
			ok = err == nil
		} else {
			bytes, ok = assetBytesByName(name, a)
		}
		if !ok {
			return valueOutcome(0), true
		}
		file := &RuntimeFile{Name: name, Bytes: bytes}
		file.Table = parseFileTable(bytes, a.NLS)
		return valueOutcome(m.Files.insert(file)), true

	case 31: // read_file(handle, temp_offset, count)
		args := m.popArgs(3)
		if len(args) != 3 {
			return blockOutcome(), true
		}
		file := m.Files.get(args[0])
		if file == nil {
			return valueOutcome(0), true
		}
		count := int(args[2])
		if count < 0 {
			count = 0
		}
		var values []int32
		if file.Table != nil {
			start := file.TableCursor / 4
			if start > len(file.Table.Entries) {
				start = len(file.Table.Entries)
			}
			readLen := len(file.Table.Entries) - start
			if count < readLen {
				readLen = count
			}
			values = append([]int32(nil), file.Table.Entries[start:start+readLen]...)
			file.TableCursor += readLen * 4
		} else {
			start := file.Cursor
			readLen := len(file.Bytes) - start
			if count < readLen {
				readLen = count
			}
			values = make([]int32, readLen)
			for i, b := range file.Bytes[start : start+readLen] {
				values[i] = int32(b)
			}
			file.Cursor = start + readLen
		}
		for i, value := range values {
			m.writeTempAbsolute(args[1]+int32(i), value)
		}
		return valueOutcome(boolInt(len(values) == count)), true

	case 32: // close_file_not_handle(handle)
		args := m.popArgs(1)
		handle := int32(0)
		if len(args) > 0 {
			handle = args[0]
		}
		m.Files.close(handle)
		return valueOutcome(1), true

	case 33: // set_file_pointer(handle, offset, origin)
		args := m.popArgs(3)
		if len(args) != 3 {
			return blockOutcome(), true
		}
		file := m.Files.get(args[0])
		if file == nil {
			return valueOutcome(0), true
		}
		tableLen := len(file.Bytes)
		if file.Table != nil {
			tableLen = len(file.Table.Entries) * 4
		}
		var base int64
		switch args[2] {
		case 0: // FILE_BEGIN
			base = 0
		case 1: // FILE_CURRENT
			base = int64(file.TableCursor)
		case 2: // FILE_END
			base = int64(tableLen)
		default:
			base = int64(file.TableCursor)
		}
		// Offsets are table words, matching the reference's *4 scaling.
		next := base + int64(args[1])*4
		if next < 0 {
			next = 0
		}
		if next > int64(tableLen) {
			next = int64(tableLen)
		}
		file.TableCursor = int(next)
		file.Cursor = file.TableCursor
		if file.Cursor > len(file.Bytes) {
			file.Cursor = len(file.Bytes)
		}
		return valueOutcome(1), true

	case 34: // file_string(handle, entry, dst_slot)
		args := m.popArgs(3)
		if len(args) != 3 {
			return blockOutcome(), true
		}
		file := m.Files.get(args[0])
		if file == nil || file.Table == nil {
			return valueOutcome(0), true
		}
		offset := args[1] & 0x7FFF_FFFF
		value := file.Table.Strings[offset]
		dst := args[2]
		if slot, ok := dynamicStringIndex(dst); ok {
			m.Strings.Set(slot, value)
			return valueOutcome(dst), true
		}
		return valueOutcome(m.storeDynamicString(value)), true

	case 35: // set_last_process(point_id)
		args := m.popArgs(1)
		point := int32(0)
		if len(args) > 0 {
			point = args[0]
		}
		m.Files.LastProcess = point
		return valueOutcome(1), true

	case 36: // sz_buf(section, key, default, dst, filename)
		args := m.popArgs(5)
		if len(args) != 5 {
			return blockOutcome(), true
		}
		section, _ := m.resolveScriptString(args[0], a)
		key, _ := m.resolveScriptString(args[1], a)
		fallback, _ := m.resolveScriptString(args[2], a)
		// The reference reads dst from args[3] and the filename from args[4]
		// (the extsig metadata lists those two slots the other way around);
		// follow the runtime.
		dst := args[3]
		value := fallback
		if configured, ok := m.profileString(section, key, a); ok {
			value = configured
		}
		if slot, ok := dynamicStringIndex(dst); ok {
			m.Strings.Set(slot, value)
			return valueOutcome(dst), true
		}
		return valueOutcome(m.storeDynamicString(value)), true

	case 37: // getprivateprofileint(section, key, default, filename)
		args := m.popArgs(4)
		if len(args) != 4 {
			return blockOutcome(), true
		}
		section, _ := m.resolveScriptString(args[0], a)
		key, _ := m.resolveScriptString(args[1], a)
		value := args[2]
		if configured, ok := m.profileString(section, key, a); ok {
			if parsed, err := strconv.ParseInt(strings.TrimSpace(configured), 10, 32); err == nil {
				value = int32(parsed)
			}
		}
		return valueOutcome(value), true

	case 38: // write_private_profile_int(section, key, value, filename)
		args := m.popArgs(4)
		if len(args) != 4 {
			return blockOutcome(), true
		}
		section, _ := m.resolveScriptString(args[0], a)
		key, _ := m.resolveScriptString(args[1], a)
		m.Files.iniSet(section, key, strconv.Itoa(int(args[2])))
		return valueOutcome(1), true

	case 39: // write_private_profile_string(section, key, value, filename)
		args := m.popArgs(4)
		if len(args) != 4 {
			return blockOutcome(), true
		}
		section, _ := m.resolveScriptString(args[0], a)
		key, _ := m.resolveScriptString(args[1], a)
		value, _ := m.resolveScriptString(args[2], a)
		m.Files.iniSet(section, key, value)
		return valueOutcome(1), true

	case 40: // access_clear(key)
		args := m.popArgs(1)
		if len(args) > 0 {
			delete(m.Files.AccessUpdates, m.accessKey(args[0], a))
			// The reference removes the raw numeric spelling; keep both so
			// either form of the key is cleared.
			delete(m.Files.AccessUpdates, strconv.Itoa(int(args[0])))
		}
		return valueOutcome(1), true

	case 119: // string_substr_bytes(dst, source, start, count)
		// Only the newer registered DLL profile exposes this coordinate.
		if !m.Registered {
			return Outcome{}, false
		}
		args := m.popArgs(4)
		if len(args) != 4 {
			return blockOutcome(), true
		}
		slot, ok := dynamicStringIndex(args[0])
		if !ok || args[2] < 0 || args[3] < -1 {
			return continueOutcome(), true
		}
		source, _ := m.resolveScriptString(args[1], a)
		encoded, err := a.NLS.Encode(source)
		if err != nil || int(args[2]) > len(encoded) {
			return continueOutcome(), true
		}
		suffix := encoded[args[2]:]
		length := len(suffix)
		if args[3] != -1 && int(args[3]) < length {
			length = int(args[3])
		}
		// Native buffers have a 2047-byte stride; bound the copy instead of
		// reproducing out-of-buffer damage.
		if length > 2046 {
			length = 2046
		}
		if decoded, err := a.NLS.Decode(suffix[:length]); err == nil {
			m.Strings.Set(slot, decoded)
		}
		return continueOutcome(), true

	case 121: // pal_time_ms
		m.popArgs(0)
		return valueOutcome(int32(m.TimeMS)), true
	}
	return Outcome{}, false
}

// The parsed installation INI is immutable. Reads consult script writes
// first so a settings menu can read back changes within the running game.
func (m *Machine) profileString(section, key string, a *Assets) (string, bool) {
	if value, ok := m.Files.iniGet(section, key); ok {
		return value, true
	}
	value, ok := a.SystemINI.Section(section).Get(key)
	if !ok {
		return "", false
	}
	if text, ok := value.AsStr(); ok {
		return text, true
	}
	return strconv.FormatInt(value.Num, 10), true
}

// resolveExtStringOK mirrors the reference helper chain: script strings
// (dynamic slots, Text.dat records) first, then File.dat resource names.
func (m *Machine) resolveExtStringOK(value int32, a *Assets) (string, bool) {
	if text, ok := m.resolveScriptString(value, a); ok {
		return text, true
	}
	return m.resolveResourceString(value, a)
}

// resolveExtString resolves with an empty fallback.
func (m *Machine) resolveExtString(value int32, a *Assets) string {
	text, _ := m.resolveExtStringOK(value, a)
	return text
}

// resolveExtResource mirrors openfile's order: resource table first, then the
// script string spaces.
func (m *Machine) resolveExtResource(value int32, a *Assets) (string, bool) {
	if text, ok := m.resolveResourceString(value, a); ok {
		return text, true
	}
	return m.resolveScriptString(value, a)
}

// accessKey is the stable identity of an access flag: the resolved string when
// one exists, else the numeric argument spelling.
func (m *Machine) accessKey(value int32, a *Assets) string {
	if text := m.resolveExtString(value, a); text != "" {
		return text
	}
	return strconv.Itoa(int(value))
}

// storeDynamicString appends a value to StringSystem and returns its handle.
func (m *Machine) storeDynamicString(value string) int32 {
	return dynamicStringHandle(m.Strings.Alloc(value))
}

// dynamicStringHandle encodes a StringSystem slot as a script handle.
func dynamicStringHandle(index int) int32 {
	return int32(dynamicStringBase | (uint32(index) & 0x0FFF_FFFF))
}

// writeTempAbsolute ports write_temp_mem_absolute: negative offsets are
// ignored and the temp work bank grows on demand up to maxTempGrow words.
func (m *Machine) writeTempAbsolute(offset, value int32) {
	if offset < 0 {
		return
	}
	index := int(offset)
	if index >= len(m.TempMem) {
		if index >= maxTempGrow {
			return
		}
		grown := make([]int32, index+1)
		copy(grown, m.TempMem)
		m.TempMem = grown
	}
	m.TempMem[index] = value
}

// wsprintFormat ports the reference wsprintf subset. args[0] is the
// destination, args[1] the format and args[2..] the conversion operands.
func (m *Machine) wsprintFormat(args []int32, a *Assets) string {
	formatText := m.resolveExtString(args[1], a)
	runes := []rune(formatText)
	var out strings.Builder
	valueIndex := 2
	for i := 0; i < len(runes); i++ {
		ch := runes[i]
		if ch != '%' {
			out.WriteRune(ch)
			continue
		}
		// wsprintf-style conversion: %, optional zero-pad flag and width,
		// then the specifier (sound_unit%02d, save_page%02d, ...).
		zeroPad := false
		width := 0
		spec := rune(0)
		hasSpec := false
		for i++; i < len(runes); i++ {
			next := runes[i]
			switch {
			case next == '0' && width == 0 && !zeroPad:
				zeroPad = true
			case next >= '1' && next <= '9':
				width = width*10 + int(next-'0')
			default:
				spec = next
				hasSpec = true
			}
			if hasSpec {
				break
			}
		}
		if !hasSpec {
			out.WriteRune('%')
			break
		}
		if spec == '%' {
			out.WriteRune('%')
			continue
		}
		value := int32(0)
		if valueIndex < len(args) {
			value = args[valueIndex]
		}
		valueIndex++
		// Numeric conversions accept dynamic-string operands: the native
		// formatter parses the buffer text (Sound.csv passes a unit index as
		// a one-character string).
		numeric := value
		if slot, ok := dynamicStringIndex(value); ok {
			if parsed, err := strconv.ParseInt(strings.TrimSpace(m.Strings.Get(slot)), 10, 32); err == nil {
				numeric = int32(parsed)
			}
		}
		switch spec {
		case 's', 'S', 'f', 'F':
			text, ok := m.resolveExtStringOK(value, a)
			if !ok {
				text = strconv.Itoa(int(value))
			}
			out.WriteString(text)
		case 'd', 'D', 'i', 'I':
			switch {
			case zeroPad:
				out.WriteString(fmt.Sprintf("%0*d", width, numeric))
			case width > 0:
				out.WriteString(fmt.Sprintf("%*d", width, numeric))
			default:
				out.WriteString(strconv.Itoa(int(numeric)))
			}
		case 'x':
			out.WriteString(fmt.Sprintf("%x", uint32(numeric)))
		case 'X':
			out.WriteString(fmt.Sprintf("%X", uint32(numeric)))
		default:
			out.WriteRune('%')
			if zeroPad {
				out.WriteRune('0')
			}
			if width > 0 {
				out.WriteString(strconv.Itoa(width))
			}
			out.WriteRune(spec)
		}
	}
	return out.String()
}

// strGetCharOrInt ports strgetcf: length zero returns the byte at offset,
// otherwise a digit-only slice is parsed as an integer.
func strGetCharOrInt(text string, offset, length int) int32 {
	bytes := []byte(text)
	if offset >= len(bytes) {
		return 0
	}
	if length == 0 {
		return int32(bytes[offset])
	}
	end := offset + length
	if end > len(bytes) || end < offset {
		end = len(bytes)
	}
	slice := bytes[offset:end]
	for _, b := range slice {
		if b < '0' || b > '9' {
			return 0
		}
	}
	value, err := strconv.ParseInt(string(slice), 10, 32)
	if err != nil {
		return 0
	}
	return int32(value)
}

// truncateBytes cuts text to at most limit bytes without splitting a UTF-8
// rune (the reference truncates a Rust String, which requires a boundary).
func truncateBytes(text string, limit int) string {
	if limit < 0 || limit >= len(text) {
		return text
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit]
}

// boolInt maps a bool onto the native 0/1 return convention.
func boolInt(value bool) int32 {
	if value {
		return 1
	}
	return 0
}

// assetBytesByName maps a resolved resource name onto asset bytes the VM
// already holds. There is no ResourceManager or archive here, so nothing is
// read from disk; unknown names do not open.
func assetBytesByName(name string, a *Assets) ([]byte, bool) {
	var bytes []byte
	switch strings.ToLower(name) {
	case "file.dat":
		bytes = a.FileDat
	case "text.dat":
		bytes = a.TextDat
	case "mem.dat":
		bytes = a.MemDat
	case "graphic.dat":
		bytes = a.GraphicDat
	default:
		return nil, false
	}
	return bytes, bytes != nil
}

// parseFileTable ports the reference CSV table parser. Any bytes decode into
// some text, so the table is never nil; quoted tokens become string entries
// addressed by 0x80000000|offset.
func parseFileTable(bytes []byte, nls format.Nls) *ParsedFileTable {
	table := &ParsedFileTable{Strings: make(map[int32]string)}
	var stringOffset int32
	for _, token := range splitCSVTokens(compactCSVText(decodeFileTableText(bytes, nls))) {
		if token == "" {
			continue
		}
		if len(token) >= 2 && token[0] == '"' && token[len(token)-1] == '"' {
			value := strings.ReplaceAll(token[1:len(token)-1], `""`, `"`)
			table.Entries = append(table.Entries, int32(0x8000_0000|uint32(stringOffset)))
			table.Strings[stringOffset] = value
			next := int64(stringOffset) + 2 + int64(len(value))
			if next > 0x7FFF_FFFF {
				next = 0x7FFF_FFFF
			}
			stringOffset = int32(next)
		} else {
			table.Entries = append(table.Entries, parseTableInt(token))
		}
	}
	return table
}

// decodeFileTableText decodes table bytes with the archive NLS, trying the
// other supported encodings before a lossy decode (reference fallback order).
func decodeFileTableText(bytes []byte, nls format.Nls) string {
	if text, err := nls.Decode(bytes); err == nil {
		return text
	}
	for _, fallback := range []format.Nls{format.NlsShiftJIS, format.NlsGBK, format.NlsUTF8} {
		if fallback == nls {
			continue
		}
		if text, err := fallback.Decode(bytes); err == nil {
			return text
		}
	}
	decoded, _ := nls.Encoding().NewDecoder().Bytes(bytes)
	return string(decoded)
}

// compactCSVText strips whitespace outside quotes and removes // comments,
// keeping newlines as token separators.
func compactCSVText(text string) string {
	runes := []rune(text)
	var out strings.Builder
	inQuote := false
	for i := 0; i < len(runes); i++ {
		ch := runes[i]
		if !inQuote && ch == '/' && i+1 < len(runes) && runes[i+1] == '/' {
			for i++; i < len(runes); i++ {
				if runes[i] == '\n' {
					out.WriteRune('\n')
					break
				}
			}
			continue
		}
		if ch == '"' {
			inQuote = !inQuote
			out.WriteRune(ch)
			continue
		}
		if !inQuote && unicode.IsSpace(ch) {
			if ch == '\n' {
				out.WriteRune('\n')
			}
			continue
		}
		out.WriteRune(ch)
	}
	return out.String()
}

// splitCSVTokens splits on commas/newlines outside quotes; doubled quotes
// inside a quoted token are kept verbatim for the later unescape.
func splitCSVTokens(text string) []string {
	var tokens []string
	var current strings.Builder
	inQuote := false
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		ch := runes[i]
		if ch == '"' {
			current.WriteRune(ch)
			if inQuote && i+1 < len(runes) && runes[i+1] == '"' {
				i++
				current.WriteRune('"')
			} else {
				inQuote = !inQuote
			}
			continue
		}
		if !inQuote && (ch == ',' || ch == '\n') {
			tokens = append(tokens, strings.TrimSpace(current.String()))
			current.Reset()
			continue
		}
		current.WriteRune(ch)
	}
	if trimmed := strings.TrimSpace(current.String()); trimmed != "" {
		tokens = append(tokens, trimmed)
	}
	return tokens
}

// parseTableInt decodes a decimal or 0x-prefixed table token; bad tokens are 0
// like the reference's unwrap_or.
func parseTableInt(token string) int32 {
	if len(token) > 2 && (token[:2] == "0x" || token[:2] == "0X") {
		if value, err := strconv.ParseInt(token[2:], 16, 32); err == nil {
			return int32(value)
		}
		return 0
	}
	if value, err := strconv.ParseInt(token, 10, 32); err == nil {
		return int32(value)
	}
	return 0
}
