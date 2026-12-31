package runtime

import "kizuna/enginego/brand/systemnnn/script"

// Original SYS records VOICEFLAG (10), TERM (15) and CHARAVOICEFLAG (16).
const (
	VoiceRoleCount     = 256
	VoiceRoleWordCount = VoiceRoleCount / 32
	TermCount          = 1024
	VoiceFlagCount     = 65536 * 8
	VoiceWordCount     = VoiceFlagCount / 32

	TermUnlocked script.Word = 1
	TermRead     script.Word = 2
)

// OptionalProgress is the bit set of optional-content unlocks: dictionary
// terms, played voice flags and heard character-role flags.
type OptionalProgress struct {
	Terms          [TermCount]script.Word
	VoiceWords     [VoiceWordCount]script.Word
	VoiceRoleWords [VoiceRoleWordCount]script.Word
}

// Equal compares all three tables, like the source operator==.
func (p *OptionalProgress) Equal(other *OptionalProgress) bool {
	return p.Terms == other.Terms && p.VoiceWords == other.VoiceWords &&
		p.VoiceRoleWords == other.VoiceRoleWords
}

// Clone returns a deep copy (the source copies the object when it is shared).
func (p *OptionalProgress) Clone() *OptionalProgress {
	if p == nil {
		return &OptionalProgress{}
	}
	clone := *p
	return &clone
}

// TermUnlocked reports the TERM unlocked flag for a zero-based term index.
func (p *OptionalProgress) TermUnlocked(index script.Value) bool {
	return p.termFlags(index)&TermUnlocked != 0
}

// TermRead reports the TERM read flag for a zero-based term index.
func (p *OptionalProgress) TermRead(index script.Value) bool {
	return p.termFlags(index)&TermRead != 0
}

// VoicePlayed reports a played VOICEFLAG bit. Out-of-range ids are false.
func (p *OptionalProgress) VoicePlayed(index script.Value) bool {
	id := int64(index)
	return id >= 0 && id < VoiceFlagCount &&
		p.VoiceWords[id/32]&(script.Word(1)<<uint(id%32)) != 0
}

// VoiceRoleHeard reports a CHARAVOICEFLAG bit. Character zero is the
// "unknown prefix" and is never heard; ids at or above 256 are false.
func (p *OptionalProgress) VoiceRoleHeard(character script.Value) bool {
	id := int64(character)
	return id > 0 && id < VoiceRoleCount &&
		p.VoiceRoleWords[id/32]&(script.Word(1)<<uint(id%32)) != 0
}

func (p *OptionalProgress) termFlags(index script.Value) script.Word {
	id := int64(index)
	if id < 0 || id >= TermCount {
		return 0
	}
	return p.Terms[id]
}
