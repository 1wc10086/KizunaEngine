package session

import (
	"bufio"
	"io"
	"strings"
)

func (s *Session) voiceUnitLocked(name string) (int32, bool) {
	if !s.voiceUnitsLoaded {
		s.voiceUnitsLoaded = true
		s.loadVoiceUnitsLocked()
	}
	name = strings.ToLower(name)
	slot, longest := int32(-1), 0
	for i, prefix := range s.voiceUnits {
		if len(prefix) > longest && strings.HasPrefix(name, prefix) {
			slot, longest = int32(i), len(prefix)
		}
	}
	return slot, slot >= 0
}

func (s *Session) loadVoiceUnitsLocked() {
	name := "Sound.csv"
	if config, ok := s.assets.SystemINI.Section("sound").Get("sound_unit_listfile"); ok {
		if value, ok := config.AsStr(); ok && value != "" {
			name = value
		}
	}
	in, err := s.rm.OpenStream(name)
	if err != nil {
		return
	}
	defer in.Close()
	body, err := io.ReadAll(io.LimitReader(in, 256*1024+1))
	if err != nil || len(body) > 256*1024 {
		return
	}
	csv, err := s.nls.Decode(body)
	if err != nil {
		return
	}
	lines := bufio.NewScanner(strings.NewReader(csv))
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		header, _, _ := strings.Cut(line, ",")
		prefix := strings.ToLower(strings.Trim(strings.TrimSpace(header), "\""))
		switch prefix {
		case "-1":
			prefix = "vo99"
		case "-2":
			prefix = "vo98"
		case "-3":
			prefix = "vo97"
		}
		// Registry order is the options screen's unit index.
		s.voiceUnits = append(s.voiceUnits, prefix)
	}
}
