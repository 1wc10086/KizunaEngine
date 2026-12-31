package runtime

import (
	"math"
	"strings"

	"kizuna/enginego/brand/systemnnn/asset/resource"
)

// The Windows SYSTEMDATA name fields hold 16 bytes including the terminator.
// COkikaeData and CCommonSystemFile limit replacement text to 32 raw bytes.
const (
	RuntimeNameBytes        = 15
	RuntimeReplacementBytes = 32
	RuntimeReplacementCount = 100
)

// ReplacementTable is the 100-slot COkikaeData text table.
type ReplacementTable [RuntimeReplacementCount]string

// TextState is the player-visible name and replacement text state. Byte
// strings stay in the game encoding (CP932); display decoding is the caller's
// job.
type TextState struct {
	Surname            string
	GivenName          string
	SystemReplacements ReplacementTable
}

// Equal compares all text fields.
func (t *TextState) Equal(other *TextState) bool {
	return t.Surname == other.Surname && t.GivenName == other.GivenName &&
		t.SystemReplacements == other.SystemReplacements
}

// RuntimeTextState is the source name for TextState.
type RuntimeTextState = TextState

// ValidText reports whether bytes fit the limit and contain no NUL.
func ValidText(bytes string, limit int) bool {
	return len(bytes) <= limit && strings.IndexByte(bytes, 0) < 0
}

// BoundText truncates legacy config text without cutting a CP932 or SJIS
// tunnel pair. A trailing lead byte or a pair that would cross limit is
// dropped entirely.
func BoundText(bytes string, limit int) string {
	end := 0
	for end < len(bytes) && end < limit && bytes[end] != 0 {
		if resource.CP932Lead(bytes[end]) {
			if end+1 >= len(bytes) || end+1 >= limit || bytes[end+1] == 0 {
				break
			}
			end += 2
		} else {
			end++
		}
	}
	return bytes[:end]
}

// TextSummary returns a one-line preview of already expanded message bytes.
// oneByteText is nil when the codeByte setting is unknown: commands then stay
// literal (e.g. an old PC save preview). A non-nil false value still enables
// command recognition but treats commands as two-byte CP932, exactly like the
// source std::optional<bool>. The walk is CP932/tunnel-pair aware because a
// second byte may itself be '#'.
func TextSummary(bytes string, characterLimit, byteLimit int, oneByteText *bool) string {
	if byteLimit < 0 {
		byteLimit = math.MaxInt
	}
	if characterLimit < 0 {
		characterLimit = math.MaxInt
	}
	width := func(at int) int {
		if at >= len(bytes) || bytes[at] == 0 {
			return 0
		}
		if !resource.CP932Lead(bytes[at]) {
			return 1
		}
		if at+1 < len(bytes) && bytes[at+1] != 0 {
			return 2
		}
		return 0
	}
	single := false
	if oneByteText != nil {
		single = *oneByteText
	}
	ruby := "\x81\x6d"
	emphasis := "\x8b\xad"
	closeToken := "\x81\x6e"
	symbol := "\x94\x4c"
	if single {
		ruby = "["
		emphasis = "."
		closeToken = "]"
		symbol = "c"
	}
	colors := [9]string{"\x8d\x95", "\x90\xc2", "\x90\xd4", "\x8e\x87", "\x97\xce",
		"\x90\x85", "\x89\xa9", "\x94\x92", "\x9e\xf2"}

	var result strings.Builder
	initial := len(bytes)
	if initial > byteLimit {
		initial = byteLimit
	}
	result.Grow(initial)
	characters := 0
	space := false
	for at := 0; at < len(bytes); {
		size := width(at)
		if size == 0 {
			break
		}
		if oneByteText != nil && bytes[at] == '#' && at+1 < len(bytes) {
			commandLength := 2
			if single {
				commandLength = 1
			}
			command := substrClamped(bytes, at+1, commandLength)
			color := single && strings.Contains("BURPGCYWO", command)
			if !single {
				for _, item := range colors {
					if command == item {
						color = true
					}
				}
			}
			if color || command == symbol || command == closeToken {
				at += 1 + len(command)
				continue
			}
			if command == ruby || command == emphasis {
				label := at + 1 + len(command)
				valid := command == emphasis
				if !valid && label < len(bytes) {
					if bytes[label] >= '1' && bytes[label] <= '9' {
						label++
						valid = true
					} else if substrClamped(bytes, label, 1) == "\x82" && label+1 < len(bytes) &&
						bytes[label+1] >= 0x50 && bytes[label+1] <= 0x58 {
						label += 2
						valid = true
					}
				}
				if valid {
					end, glyphs := label, 0
					for end < len(bytes) && glyphs < 100 && bytes[end] != '\r' && bytes[end] != '\n' &&
						substrClamped(bytes, end, len(closeToken)) != closeToken {
						next := width(end)
						if next == 0 {
							break
						}
						end += next
						glyphs++
					}
					// Keep malformed/unknown markup rather than deleting text.
					if glyphs > 0 && glyphs < 100 && substrClamped(bytes, end, len(closeToken)) == closeToken {
						at = end + len(closeToken)
						continue
					}
				}
			}
		}
		unit := bytes[at : at+size]
		if (size == 1 && (bytes[at] == ' ' || bytes[at] == '\t' || bytes[at] == '\r' || bytes[at] == '\n')) ||
			unit == "\x81\x40" {
			space = result.Len() != 0
			at += size
			continue
		}
		gap := 0
		if space {
			gap = 1
		}
		if size+gap > byteLimit-result.Len() || 1+gap > characterLimit-characters {
			break
		}
		if space {
			result.WriteByte(' ')
			characters++
			space = false
		}
		result.WriteString(unit)
		characters++
		at += size
	}
	return result.String()
}

// ExpandTextReplacements mirrors CMyMessage::GetCommand for the names and
// local/system replacement commands. Other message commands are left to the
// layout path. Replacement bytes are appended verbatim rather than being
// interpreted as new commands. local and system receive a zero-based slot.
func ExpandTextReplacements(raw string, oneByteText bool, surname, givenName string,
	local, system func(int) string) string {
	if strings.IndexByte(raw, '#') < 0 {
		return raw
	}
	surnameToken := "\x90\xa9"
	givenToken := "\x96\xbc"
	systemToken := "\x83\x56"
	if oneByteText {
		surnameToken = "L"
		givenToken = "F"
		systemToken = "S"
	}
	digit := func(p int) int {
		if p >= len(raw) {
			return -1
		}
		if oneByteText {
			return int(raw[p]) - '0'
		}
		if p+1 >= len(raw) || raw[p] != 0x82 {
			return -1
		}
		return int(raw[p+1]) - 0x4f
	}
	var result strings.Builder
	result.Grow(len(raw))
	for i := 0; i < len(raw); {
		if raw[i] == '#' && i+1 < len(raw) {
			next := i + 1
			token := substrClamped(raw, next, len(surnameToken))
			if token == surnameToken || token == givenToken {
				if token == surnameToken {
					result.WriteString(surname)
				} else {
					result.WriteString(givenName)
				}
				i = next + len(token)
				continue
			}
			useSystem := token == systemToken
			at := next
			if useSystem {
				at += len(token)
			}
			index := 0
			// GetNewSkip/GetOkikae count up to 2*codeByte digits. A system
			// marker without digits refers to slot zero.
			limit := 4
			if oneByteText {
				limit = 2
			}
			for n := 0; n < limit; n++ {
				value := digit(at)
				if value < 0 || value > 9 {
					break
				}
				index = index*10 + value
				if oneByteText {
					at++
				} else {
					at += 2
				}
			}
			if at != next {
				if index < RuntimeReplacementCount {
					if useSystem {
						result.WriteString(system(index))
					} else {
						result.WriteString(local(index))
					}
				}
				i = at
				continue
			}
		}
		width := 1
		if !oneByteText && i+1 < len(raw) && resource.CP932Lead(raw[i]) {
			width = 2
		}
		result.WriteString(raw[i : i+width])
		i += width
	}
	return result.String()
}

// substrClamped reproduces std::string_view::substr: it clamps the count to
// the remaining bytes instead of panicking.
func substrClamped(text string, start, count int) string {
	if start < 0 {
		start = 0
	}
	if start > len(text) {
		start = len(text)
	}
	end := start + count
	if end > len(text) || end < start {
		end = len(text)
	}
	return text[start:end]
}
