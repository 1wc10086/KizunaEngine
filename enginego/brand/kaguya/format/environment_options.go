package format

import "encoding/binary"

// EnvironmentOptions is a view over a single env.ini buffer. Reopen the
// view after a name edit, because both names are variable-length strings.
type EnvironmentOptions struct {
	header, common, tail []byte
	compact, early bool
}

func OpenEnvironmentOptions(data []byte) (EnvironmentOptions, bool) {
	start, _, end, ok := environmentNameRange(data, true)
	if !ok {
		return EnvironmentOptions{}, false
	}
	v := EnvironmentOptions{header: data[:12], common: data[start-13:start], tail: data[end+1:]}
	version := environmentLayout(data)
	switch {
	case EarlyEnvironment(data):
		v.early = true
	case compactEnvironment(version) && version != environmentCamo && version != environmentSummer && version != 0x2910100:
		v.compact = true
		_, _, ok = EnvironmentMessagePlate(data)
	case dualWindowEnvironment(version):
		_, _, ok = LINKDisplay(data)
	default:
		return EnvironmentOptions{}, false
	}
	return v, ok
}

// A negative mask denotes an inverted checkbox. In particular bit 0 means
// "read only". Keep the high bits and unmodelled bytes intact.
var messageFlags = map[string]int{
	"skip-unread": -1, "skip-voice": 2, "cut-voice": 4,
	"skip-choice": 8, "hide-replay": 16, "skip-effects": 32,
}

var linkSwitches = map[string]int{
	"shadow": 16, "antialias": 17, "read-color": 28, "disable-effects": -31,
	"loop": 36, "thumb": 37, "history": 38, "autosave": 39, "ask-save": 40,
	"ask-load": 41, "ask-overwrite": 42, "ask-quick-save": 43,
	"ask-quick-load": 44, "ask-delete-all": 45, "ask-title": 46,
	"ask-delete": 47, "ask-quit": 48, "ask-reset-settings": 49,
}

var compactSwitches = map[string]int{
	"shadow": 9, "antialias": 8, "freeze-animation": -20, "freeze-choice": -21,
	"disable-effects": -22, "loop": 27, "thumb": 28, "history": 29, "ask-quick-save": 30,
	"ask-quick-load": 31, "autosave": 32,
}

func (v EnvironmentOptions) field(key string) (p []byte, mask int, limit int) {
	if len(v.common) == 0 {
		return nil, 0, 0
	}
	if m := messageFlags[key]; m != 0 {
		return v.common[4:5], m, 1
	}
	switch key {
	case "wait":
		return v.common[8:12], 0, 4
	case "hide-name":
		return v.common[12:], 1, 1
	case "hide-startup":
		return v.header[:1], 1, 1
	}
	// 早期版本颜色之后的字段与后期布局不同，未确认的开关不能写到相邻字段。
	if v.early {
		switch key {
		case "shadow":
			return v.tail[9:10], 1, 1
		case "antialias":
			return v.tail[8:9], 1, 1
		}
		return nil, 0, 0
	}
	switch key {
	case "effect-speed":
		if v.compact {
			return v.tail[23:27], 0, 3
		}
		return v.tail[32:36], 0, 3
	case "event-transparency":
		if !v.compact {
			return v.tail[12:16], 0, 256
		}
	case "right-click":
		if v.compact {
			return v.tail[42:46], 0, 1
		}
		return v.tail[59:63], 0, 5
	}
	offset := linkSwitches[key]
	if v.compact {
		offset = compactSwitches[key]
	}
	if offset < 0 {
		return v.tail[-offset:-offset+1], -1, 1
	}
	if offset > 0 {
		return v.tail[offset:offset+1], 1, 1
	}
	return nil, 0, 0
}

func (v EnvironmentOptions) Get(key string) (int, bool) {
	p, mask, limit := v.field(key)
	if p == nil {
		return 0, false
	}
	if mask != 0 {
		if mask < 0 && p[0]&byte(-mask) == 0 || mask > 0 && p[0]&byte(mask) != 0 {
			return 1, true
		}
		return 0, true
	}
	n := binary.LittleEndian.Uint32(p)
	return int(n), n <= uint32(limit)
}

func (v EnvironmentOptions) Set(key string, value int) bool {
	p, mask, limit := v.field(key)
	if p == nil || value < 0 || value > limit {
		return false
	}
	if mask == 0 {
		binary.LittleEndian.PutUint32(p, uint32(value))
	} else {
		if mask < 0 {
			mask, value = -mask, 1-value
		}
		p[0] = p[0] &^ byte(mask) | byte(value*mask)
	}
	return true
}
