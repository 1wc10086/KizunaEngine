package runtime

import (
	"math"

	"kizuna/enginego/brand/systemnnn/script"
)

// VoiceCharacterProfile is the original CNameList voice character data:
// token order including the initial pair and descriptions.
type VoiceCharacterProfile struct {
	Names               []string
	ConfigPresent       bool
	MappingEnabled      bool
	MappingTablePresent bool
	ButtonGroups        [][]script.Value
	PackedSliders       [12]script.Word
	SliderDelta         script.Value
}

// NewVoiceCharacterProfile returns the source defaults (slider delta 2).
func NewVoiceCharacterProfile() VoiceCharacterProfile {
	return VoiceCharacterProfile{SliderDelta: 2}
}

const maxProfileTokenBytes = 127

// foldedPrefixByte compares two C-string bytes, including a one-byte name's
// NUL, with the source's 0x20 fold.
func foldedPrefixByte(name string, index int) byte {
	var value byte
	if index < len(name) {
		value = name[index]
	}
	return value | 0x20
}

// ResolveVoiceAdjustment computes a character volume adjustment from the live
// voice name and the character profile. It mirrors the source's packing,
// mapping and overflow checks.
func ResolveVoiceAdjustment(currentName string, profile *VoiceCharacterProfile) (script.Value, error) {
	if len(currentName) > MaxVoiceNameBytes || indexByte(currentName, 0) >= 0 {
		return 0, voiceError("Invalid current voice name")
	}
	// The bounded empty-name policy does not inspect an unused profile.
	if currentName == "" {
		return 0, nil
	}
	if len(profile.Names) > MaxVoiceCharacterNames {
		return 0, voiceError("Voice character profile exceeds token limit")
	}
	for index, name := range profile.Names {
		if len(name) > maxProfileTokenBytes || indexByte(name, 0) >= 0 {
			return 0, voiceError("Invalid voice character token")
		}
		if index >= 2 && index%2 == 0 && name == "" {
			return 0, voiceError("Empty voice character prefix")
		}
	}
	first := foldedPrefixByte(currentName, 0)
	second := foldedPrefixByte(currentName, 1)
	character := 0
	for index := 2; index < len(profile.Names); index += 2 {
		prefix := profile.Names[index]
		if first == foldedPrefixByte(prefix, 0) && second == foldedPrefixByte(prefix, 1) {
			character = index / 2
			break
		}
	}
	if character == 0 {
		return 0, nil
	}
	sliderIndex := character
	if profile.ConfigPresent {
		// Even disabled/absent/unmatched configuration falls back to cn,
		// followed by the caller's unconditional minus one.
		sliderIndex = character - 1
		if profile.MappingEnabled && profile.MappingTablePresent {
			if len(profile.ButtonGroups) > MaxVoiceMappingGroups {
				return 0, voiceError("Voice mapping exceeds group limit")
			}
			items := 0
			for _, group := range profile.ButtonGroups {
				if len(group) > MaxVoiceMappingItems-items {
					return 0, voiceError("Voice mapping exceeds item limit")
				}
				items += len(group)
			}
			mapped := false
			for row := 0; row < len(profile.ButtonGroups) && !mapped; row++ {
				for _, member := range profile.ButtonGroups[row] {
					if member == script.Value(character) {
						// Source returns row+1, then the host subtracts 1.
						sliderIndex = row
						mapped = true
						break
					}
				}
			}
		}
	}
	const slidersPerWord = 6
	if sliderIndex < 0 || sliderIndex >= len(profile.PackedSliders)*slidersPerWord {
		return 0, nil
	}
	shift := uint((sliderIndex % slidersPerWord) * 5)
	raw := (profile.PackedSliders[sliderIndex/slidersPerWord] >> shift) & 31
	slider := script.Value(raw)
	if raw >= 16 {
		slider = script.Value(raw) - 32
	}
	product := int64(slider) * int64(profile.SliderDelta)
	if product < math.MinInt32 || product > math.MaxInt32 {
		return 0, voiceError("Voice character adjustment exceeds signed32 range")
	}
	return script.Value(product), nil
}
