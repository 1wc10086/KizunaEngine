package resource

import "kizuna/enginego/core/wady"

// DecodeWADY returns PCM RIFF/WAVE from a WADY bank member.
func DecodeWADY(data []byte) ([]byte, error) { return wady.Decode(data) }
