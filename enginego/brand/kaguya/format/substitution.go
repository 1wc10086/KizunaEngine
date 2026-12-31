package format

import "encoding/json"

// Only map decoded display text. File names, voice IDs and serialized
// Windows records use their original code page even with a UIF font hook.
func DisplaySubstitution(raw []byte) func(rune) rune {
	var config struct {
		Substitution struct {
			Enabled bool `json:"enable"`
			Source string `json:"source_characters"`
			Target string `json:"target_characters"`
		} `json:"character_substitution"`
	}
	if json.Unmarshal(raw, &config) != nil || !config.Substitution.Enabled {
		return nil
	}
	source, target := []rune(config.Substitution.Source), []rune(config.Substitution.Target)
	if len(source) != len(target) || len(source) == 0 {
		return nil
	}
	table := make(map[rune]rune, len(source))
	for i, r := range source {
		table[r] = target[i]
	}
	return func(r rune) rune {
		if v, ok := table[r]; ok {
			return v
		}
		return r
	}
}
