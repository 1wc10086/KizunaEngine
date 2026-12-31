package session

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"kizuna/enginego/brand/cmvs/format"
)

// Configuration is a byte-oriented INI. Game fonts and unrelated settings may
// contain CP932 or other legacy encodings, so converting the file to UTF-8
// would corrupt settings that the engine does not own.
type preferenceField struct {
	section, key string
	defaultValue uint32
	word         *uint32
	flag         *bool
	signed       *int32
}

func (p preferenceField) value() uint32 {
	switch {
	case p.word != nil:
		return *p.word
	case p.flag != nil:
		return boolU32(*p.flag)
	default:
		return uint32(*p.signed)
	}
}

func (p preferenceField) assign(v uint32) {
	switch {
	case p.word != nil:
		*p.word = v
	case p.flag != nil:
		*p.flag = v != 0
	default:
		*p.signed = int32(v)
	}
}

func (s *Session) preferenceFields() []preferenceField {
	master, bgm, se, voice, movie := &s.settings.master, &s.settings.bgm, &s.settings.se, &s.settings.voice, &s.settings.movie
	if s.family == format.SaveFamilyCVNS {
		master, bgm, se, voice, movie = &s.settings.cvnsVol[0], &s.settings.cvnsVol[1], &s.settings.cvnsVol[2], &s.settings.cvnsVol[3], &s.settings.cvnsVol[4]
	}
	return []preferenceField{
		{section: "SYSTEM_INFO", key: "DLG_LOAD", flag: &s.popupConfirm[0]},
		{section: "SYSTEM_INFO", key: "DLG_SAVE", flag: &s.popupConfirm[1]},
		{section: "SYSTEM_INFO", key: "EFFECT_USE", defaultValue: 1, flag: &s.effectsOn},
		{section: "SYSTEM_INFO", key: "ACTIVE_DRAW", flag: &s.settingsActiveDraw},
		{section: "MOUSE_INFO", key: "AUTO_CLEAR", defaultValue: 1, word: &s.cursorAutoClear},
		{section: "MESSAGE_INFO", key: "TEXT_GANG", word: &s.textOutlineDefault},
		{section: "MESSAGE_INFO", key: "TEXT_BOLD", flag: &s.textBoldDefault},
		{section: "MESSAGE_INFO", key: "TEXT_REVISION_ALPHA", flag: &s.textRevisionAlpha},
		{section: "MESSAGE_INFO", key: "TEXT_WAIT", defaultValue: 2, word: &s.textSpeed},
		{section: "MESSAGE_INFO", key: "EFFECT_TYPE", defaultValue: 1, word: &s.revealMode},
		{section: "MESSAGE_INFO", key: "EFFECT_TIMER", defaultValue: 2, word: &s.revealDur},
		{section: "MESSAGE_INFO", key: "READ_SKIP", defaultValue: 1, flag: &s.readSkipOn},
		{section: "MESSAGE_INFO", key: "VOICE_CUT_MODE", word: &s.flags.mode1548},
		{section: "MESSAGE_INFO", key: "AUTO_MODE_1", defaultValue: 10, word: &s.autoBaseU},
		{section: "MESSAGE_INFO", key: "AUTO_MODE_2", word: &s.autoPerGlyphU},
		{section: "MESSAGE_INFO", key: "AUTO_MODE_3", word: &s.autoAcceleration},
		{section: "MESSAGE_INFO", key: "AUTO_MODE_4", word: &s.autoVoiceWaitU},
		{section: "MESSAGE_INFO", key: "AUTO_VOICE_SYNC", defaultValue: 1, flag: &s.autoSyncVoice},
		{section: "SOUND_INFO", key: "MUSIC_USE", defaultValue: 1, flag: &s.settings.bgmOn},
		{section: "SOUND_INFO", key: "SE_USE", defaultValue: 1, flag: &s.settings.seOn},
		{section: "SOUND_INFO", key: "VOICE_USE", defaultValue: 1, flag: &s.settings.voiceOn},
		{section: "SOUND_INFO", key: "MASTER_VOLUME", defaultValue: 100, word: master},
		{section: "SOUND_INFO", key: "MUSIC_VOLUME", defaultValue: 100, word: bgm},
		{section: "SOUND_INFO", key: "SE_VOLUME", defaultValue: 100, word: se},
		{section: "SOUND_INFO", key: "VOICE_VOLUME", defaultValue: 100, word: voice},
		{section: "SOUND_INFO", key: "VIDEO_VOLUME", defaultValue: 100, word: movie},
		{section: "SOUND_INFO", key: "VOICE_FADE_VOLOME", defaultValue: 100, signed: &s.ducking.percent},
		{section: "SOUND_INFO", key: "VOICE_FADE_TIMER", defaultValue: 500, word: &s.ducking.fadeMS},
		{section: "SOUND_INFO", key: "VOICE_FADE_WAIT", defaultValue: 1000, word: &s.ducking.waitMS},
		{section: "SOUND_INFO", key: "VOICE_FADE_USE", defaultValue: 1, flag: &s.ducking.includeFading},
	}
}

// Locate the first matching key and the end of its section, using ASCII INI
// names. All other lines (including comments and line endings) stay intact.
func preferenceLocation(raw, section, key string) (start, end, insert int) {
	start, end, insert = -1, -1, -1
	active := false
	for offset := 0; offset < len(raw); {
		next := strings.IndexByte(raw[offset:], '\n')
		if next < 0 {
			next = len(raw)
		} else {
			next += offset + 1
		}
		line := strings.TrimSpace(raw[offset:next])
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			if active {
				return start, end, offset
			}
			active = strings.EqualFold(strings.TrimSpace(line[1:len(line)-1]), section)
		} else if active {
			name, _, found := strings.Cut(line, "=")
			if found && strings.EqualFold(strings.TrimSpace(name), key) && start < 0 {
				start, end = offset, next
			}
		}
		offset = next
	}
	if active {
		insert = len(raw)
	}
	return
}

func preferenceGet(raw, section, key string) (string, bool) {
	start, end, _ := preferenceLocation(raw, section, key)
	if start < 0 {
		return "", false
	}
	_, value, _ := strings.Cut(raw[start:end], "=")
	return strings.TrimSpace(value), true
}

// Native GetPrivateProfileIntA accepts a leading sign and decimal prefix.
func preferenceInteger(value string) uint32 {
	negative := strings.HasPrefix(value, "-")
	if negative || strings.HasPrefix(value, "+") {
		value = value[1:]
	}
	var n uint32
	for i := 0; i < len(value) && value[i] >= '0' && value[i] <= '9'; i++ {
		n = n*10 + uint32(value[i]-'0')
	}
	if negative {
		n = -n
	}
	return n
}

func preferenceSet(raw, section, key, value string) string {
	start, end, insert := preferenceLocation(raw, section, key)
	newline := "\n"
	if strings.Contains(raw, "\r\n") || raw == "" {
		newline = "\r\n"
	}
	line := key + "=" + value + newline
	if start >= 0 {
		return raw[:start] + line + raw[end:]
	}
	if insert < 0 {
		insert = len(raw)
		line = "[" + section + "]" + newline + line
	}
	prefix := raw[:insert]
	if prefix != "" && !strings.HasSuffix(prefix, "\n") {
		prefix += newline
	}
	return prefix + line + raw[insert:]
}

func (s *Session) loadPreferences() error {
	raw := []byte(nil)
	if s.layout.ConfigFile != "" {
		var err error
		raw, err = os.ReadFile(s.layout.ConfigFile)
		if err != nil {
			return err
		}
	}
	output, err := format.OpenProfileSystemSaveGameSavedata(s.root)
	if err != nil {
		return err
	}
	if s.family == format.SaveFamilyCVNS {
		starts := format.DefaultPersistentStarts()
		err = output.SetCSS0(&starts)
	}
	if err == nil {
		var saved []byte
		var found bool
		saved, found, err = output.ReadConfiguration()
		if found {
			raw = saved
		}
	}
	if err != nil {
		output.Close()
		return err
	}
	s.systemOutput = output
	s.preferencesRaw = string(raw)
	fields := s.preferenceFields()
	s.preferencesValues = make([]uint32, len(fields))
	for _, p := range fields {
		value := p.defaultValue
		if v, found := preferenceGet(s.preferencesRaw, p.section, p.key); found {
			value = preferenceInteger(v)
		}
		p.assign(value)
	}
	if s.cursorAutoClear > 4 {
		s.cursorAutoClear = 0
	}
	s.ducking.percent = int32(min(uint32(s.ducking.percent), 100))
	s.ducking.fadeMS = min(s.ducking.fadeMS, 2000)
	s.ducking.waitMS = min(s.ducking.waitMS, 3000)
	s.autoBase, s.autoPerGlyph = int32(s.autoBaseU), int32(s.autoPerGlyphU)
	face, found := preferenceGet(s.preferencesRaw, "MESSAGE_INFO", "FONT")
	if !found {
		face = "\x82l\x82r \x83S\x83V\x83b\x83N"
	}
	if len(face) >= 2 && face[0] == '"' && face[len(face)-1] == '"' {
		face = face[1 : len(face)-1]
	}
	if len(face) > 127 {
		face = face[:127]
	}
	s.fontFaceName = []byte(face)
	s.preferencesFont = face
	for i, p := range fields {
		s.preferencesValues[i] = p.value()
	}
	return nil
}

// The VM may update several sliders in one frame. Commit once after that
// frame, only when a persistent value changed. The profile writer handles
// backup, fsync and atomic replacement independently of the system save.
func (s *Session) savePreferences() error {
	if s.systemOutput == nil || s.preferencesValues == nil {
		return nil
	}
	fields := s.preferenceFields()
	changed := string(s.fontFaceName) != s.preferencesFont
	for i, p := range fields {
		changed = changed || p.value() != s.preferencesValues[i]
	}
	if !changed {
		s.preferencesDirty = false
		return nil
	}
	raw := s.preferencesRaw
	for _, p := range fields {
		raw = preferenceSet(raw, p.section, p.key, strconv.FormatUint(uint64(p.value()), 10))
	}
	face := string(s.fontFaceName)
	if strings.ContainsAny(face, "\r\n\x00") {
		return fmt.Errorf("cmvs: invalid configuration font name")
	}
	raw = preferenceSet(raw, "MESSAGE_INFO", "FONT", face)
	if err := s.systemOutput.WriteConfiguration([]byte(raw)); err != nil {
		return fmt.Errorf("cmvs: save configuration: %w", err)
	}
	s.preferencesRaw, s.preferencesFont = raw, face
	for i, p := range fields {
		s.preferencesValues[i] = p.value()
	}
	s.preferencesDirty = false
	return nil
}
