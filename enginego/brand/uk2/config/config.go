// Package config 解析 UK2 的启动配置 UK2.CFG。
//
// 文件是 Shift-JIS 文本、每行 KEY=VALUE、以 0x1A 结尾；键名不区分
// 大小写。原版只认识 MIDI_EXT/FM_EXT/LIB/START/FONT/EMS/MOUSE，
// 其余键原样保留在 Extra 里给后续诊断。
package config

import (
	"fmt"
	"sort"
	"strings"

	"kizuna/enginego/brand/uk2/nls"
)

// Config 是 UK2.CFG 的解析结果。
type Config struct {
	// MidiExt/FmExt 是 M0 换扩展名时用的 MIDI/FM 扩展名。
	MidiExt string
	FmExt   string
	// UseLib 对应 LIB=ON/OFF。
	UseLib bool
	// Start 是启动的 MES 名（通常是 start.mes1）。
	Start string
	// Font 是实体表文件名，默认 font.tab。
	Font  string
	Ems   bool
	Mouse bool
	// Extra 保存未识别的键，键名已大写。
	Extra map[string]string
}

// Parse 解析 UK2.CFG 的原始字节。encoding 由检测流程决定；
// 原版是 Shift-JIS。
func Parse(bytes []byte, encoding nls.Encoding) (Config, error) {
	// 0x1A 是 DOS 文本的 EOF 标记，不属于内容。
	if len(bytes) > 0 && bytes[len(bytes)-1] == 0x1a {
		bytes = bytes[:len(bytes)-1]
	}
	return ParseText(encoding.Decode(bytes))
}

// ParseText 解析已解码的文本。
func ParseText(text string) (Config, error) {
	values := map[string]string{}
	for _, raw := range strings.Split(text, "\n") {
		line := raw
		if hash := strings.IndexByte(line, '#'); hash >= 0 {
			line = line[:hash]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		values[strings.ToUpper(strings.TrimSpace(key))] = strings.TrimSpace(value)
	}
	take := func(key string) (string, error) {
		value, ok := values[key]
		if !ok {
			return "", fmt.Errorf("uk2: UK2.CFG is missing %s", key)
		}
		delete(values, key)
		return value, nil
	}
	midiExt, err := take("MIDI_EXT")
	if err != nil {
		return Config{}, err
	}
	fmExt, err := take("FM_EXT")
	if err != nil {
		return Config{}, err
	}
	lib, err := take("LIB")
	if err != nil {
		return Config{}, err
	}
	useLib, err := parseOnOff(lib, "LIB")
	if err != nil {
		return Config{}, err
	}
	start, err := take("START")
	if err != nil {
		return Config{}, err
	}
	font := "font.tab"
	if value, ok := values["FONT"]; ok {
		font = value
		delete(values, "FONT")
	}
	ems := false
	if value, ok := values["EMS"]; ok {
		if ems, err = parseOnOff(value, "EMS"); err != nil {
			return Config{}, err
		}
		delete(values, "EMS")
	}
	mouse := false
	if value, ok := values["MOUSE"]; ok {
		if mouse, err = parseOnOff(value, "MOUSE"); err != nil {
			return Config{}, err
		}
		delete(values, "MOUSE")
	}
	return Config{
		MidiExt: midiExt,
		FmExt:   fmExt,
		UseLib:  useLib,
		Start:   start,
		Font:    font,
		Ems:     ems,
		Mouse:   mouse,
		Extra:   values,
	}, nil
}

func parseOnOff(value, key string) (bool, error) {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "ON":
		return true, nil
	case "OFF":
		return false, nil
	}
	return false, fmt.Errorf("uk2: %s expects ON or OFF, got %q", key, value)
}

// ExtraValue 取一个未识别键（大小写不敏感）。
func (c Config) ExtraValue(key string) (string, bool) {
	value, ok := c.Extra[strings.ToUpper(key)]
	return value, ok
}

// ExtraKeys 返回未识别键的有序列表（诊断用）。
func (c Config) ExtraKeys() []string {
	keys := make([]string, 0, len(c.Extra))
	for key := range c.Extra {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
