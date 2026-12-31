package gaiji

import (
	"kizuna/enginego/core/textcodec"
)

// OpenShiina's inverse CP932 table considers the NEC-selected IBM block
// (ED/EE) after all other double-byte blocks. The shared decoder chooses
// the first code in numeric order, so apply this preference only here.
var ibmPreferred = buildIBMPreferred()

func buildIBMPreferred() map[rune]uint16 {
	table := textcodec.WinTableFor(textcodec.Cp932)
	preferred := make(map[rune]uint16)
	for lead := 0xFA; lead <= 0xFC; lead++ {
		for trail := 0x40; trail <= 0xFC; trail++ {
			r, ok := table.RuneAt(byte(lead), byte(trail))
			if !ok {
				continue
			}
			encoded, _ := textcodec.EncodeCP932(string(r))
			if len(encoded) == 2 && (encoded[0] == 0xED || encoded[0] == 0xEE) {
				preferred[r] = uint16(lead<<8 | trail)
			}
		}
	}
	return preferred
}

func EncodeCP932(text string) ([]byte, error) {
	encoded, err := textcodec.EncodeCP932(text)
	if err != nil || !textcodec.HasHighByte(encoded) {
		return encoded, err
	}
	for at := 0; at+1 < len(encoded); {
		lead := encoded[at]
		if !textcodec.IsCP932Lead(lead) {
			at++
			continue
		}
		if lead == 0xED || lead == 0xEE {
			r, _ := textcodec.WinTableFor(textcodec.Cp932).RuneAt(lead, encoded[at+1])
			if code, ok := ibmPreferred[r]; ok {
				encoded[at], encoded[at+1] = byte(code>>8), byte(code)
			}
		}
		at += 2
	}
	return encoded, nil
}
