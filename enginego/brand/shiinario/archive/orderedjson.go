package archive

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// jsonPair keeps an object member in source order. OpenShiina's nlohmann
// ordered_json preserves this order, and the FormatManager depends on it:
// game executables and scheme names are matched in first-inserted order.

type jsonPair struct {
	key   string
	value json.RawMessage
}

func isJSONNull(raw json.RawMessage) bool {
	return len(raw) != 0 && bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

// orderedObject decodes a JSON object without losing member order. It is only
// called for the GameMap and SchemeMap nodes; other maps (SharedData,
// CommonImages) are order-insensitive.
func orderedObject(raw json.RawMessage) ([]jsonPair, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return nil, fmt.Errorf("json object expected")
	}
	var pairs []jsonPair
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key, ok := token.(string)
		if !ok {
			return nil, fmt.Errorf("json object key expected")
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		pairs = append(pairs, jsonPair{key: key, value: value})
	}
	if _, err := decoder.Token(); err != nil { // closing '}'
		return nil, err
	}
	return pairs, nil
}

// rawString mirrors OpenShiina's GetString: a non-string value becomes "".
func rawString(raw json.RawMessage) string {
	if len(raw) == 0 || isJSONNull(raw) {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

func rawBool(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var b bool
	if json.Unmarshal(raw, &b) != nil {
		return false
	}
	return b
}

func rawInt32(raw json.RawMessage, name string) (int, error) {
	if len(raw) == 0 || isJSONNull(raw) {
		return 0, fmt.Errorf("%w: missing %q", ErrCorrupt, name)
	}
	var v int64
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0, fmt.Errorf("%w: %q is not an integer", ErrCorrupt, name)
	}
	if v < -2147483648 || v > 2147483647 {
		return 0, fmt.Errorf("%w: %q is out of the 32-bit range", ErrCorrupt, name)
	}
	return int(v), nil
}

func rawUInt32(raw json.RawMessage, name string) (uint32, error) {
	if len(raw) == 0 || isJSONNull(raw) {
		return 0, fmt.Errorf("%w: missing %q", ErrCorrupt, name)
	}
	var v int64
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0, fmt.Errorf("%w: %q is not an integer", ErrCorrupt, name)
	}
	if v < 0 || v > 0xFFFFFFFF {
		return 0, fmt.Errorf("%w: %q is out of the uint32 range", ErrCorrupt, name)
	}
	return uint32(v), nil
}
