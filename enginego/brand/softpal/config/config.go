// Package config ports the SoftPAL startup configuration layer from
// softpal-rs (pal-vm/src/config.rs): the binary config.dat and system.dat
// records, the NLS-decoded SYSTEM.INI parser, text-language selection, and
// the PAL.dll export probe used to pick a dispatch profile.
package config

import (
	"encoding/binary"
	"fmt"
	"path/filepath"

	"kizuna/enginego/brand/softpal/format"
)

// ConfigDat is the 0x24-byte window configuration written by the native
// engine. Every field is a little-endian u32; width/height are the last
// window size the player chose, not the logical game resolution.
type ConfigDat struct {
	Path         string
	WindowState0 uint32
	WindowState1 uint32
	Width        uint32
	Height       uint32
	Flags        uint32
	WindowX      uint32
	WindowY      uint32
	Field1C      uint32
	Field20      uint32
}

const (
	ConfigDatFileName = "config.dat"
	ConfigDatSize     = 0x24
)

// LoadConfigDat parses root/config.dat, returning nil when the file is absent.
func LoadConfigDat(root string) (*ConfigDat, error) {
	return ConfigDat{}.LoadOptional(root)
}

// LoadOptional mirrors the Rust ConfigDat::load_optional call shape. A missing
// file is not an error: the engine then uses its built-in window defaults.
func (ConfigDat) LoadOptional(root string) (*ConfigDat, error) {
	path := filepath.Join(root, ConfigDatFileName)
	if !format.IsFile(path) {
		return nil, nil
	}
	data, err := format.ReadAll(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", path, err)
	}
	return ParseConfigDat(path, data)
}

// ParseConfigDat decodes an already-read config.dat buffer. The native format
// is fixed-size, so any other length means the file is corrupt.
func ParseConfigDat(path string, data []byte) (*ConfigDat, error) {
	if len(data) != ConfigDatSize {
		return nil, fmt.Errorf(
			"invalid %s length: got 0x%X, expected 0x%X", path, len(data), ConfigDatSize)
	}
	le := binary.LittleEndian
	return &ConfigDat{
		Path:         path,
		WindowState0: le.Uint32(data[0x00:]),
		WindowState1: le.Uint32(data[0x04:]),
		Width:        le.Uint32(data[0x08:]),
		Height:       le.Uint32(data[0x0C:]),
		Flags:        le.Uint32(data[0x10:]),
		WindowX:      le.Uint32(data[0x14:]),
		WindowY:      le.Uint32(data[0x18:]),
		Field1C:      le.Uint32(data[0x1C:]),
		Field20:      le.Uint32(data[0x20:]),
	}, nil
}

// ClampedWindowSize keeps a restored window from being smaller than the
// renderer can lay out.
func (c *ConfigDat) ClampedWindowSize(minWidth, minHeight uint32) (uint32, uint32) {
	width, height := c.Width, c.Height
	if width < minWidth {
		width = minWidth
	}
	if height < minHeight {
		height = minHeight
	}
	return width, height
}

// SystemDat is root/system.dat: a 2-byte marker, a script check value, a
// fixed 0x330-byte engine block, and a variable tail. The fixed block starts
// at byte 2 and includes the check value; the tail is kept verbatim because
// its layout is engine-version specific.
type SystemDat struct {
	Path             string
	Marker           [2]byte
	ScriptCheckValue uint32
	FixedBlock       []byte
	RawTail          []byte
}

const (
	SystemDatFileName       = "system.dat"
	SystemDatMarkerSize     = 2
	SystemDatFixedBlockSize = 0x330
)

// LoadSystemDat parses root/system.dat, returning nil when the file is absent.
func LoadSystemDat(root string) (*SystemDat, error) {
	return SystemDat{}.LoadOptional(root)
}

// LoadOptional mirrors the Rust SystemDat::load_optional call shape.
func (SystemDat) LoadOptional(root string) (*SystemDat, error) {
	path := filepath.Join(root, SystemDatFileName)
	if !format.IsFile(path) {
		return nil, nil
	}
	data, err := format.ReadAll(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", path, err)
	}
	return ParseSystemDat(path, data)
}

// ParseSystemDat decodes an already-read system.dat buffer. At minimum the
// marker and the check value must be present.
func ParseSystemDat(path string, data []byte) (*SystemDat, error) {
	minLen := SystemDatMarkerSize + 4
	if len(data) < minLen {
		return nil, fmt.Errorf(
			"system.dat is too short: got 0x%X, expected at least 0x%X", len(data), minLen)
	}
	marker := [2]byte{data[0], data[1]}
	// Older releases may lack the full fixed block; keep whatever exists and
	// treat the rest as tail, like the Rust port.
	fixedEnd := min(SystemDatMarkerSize+SystemDatFixedBlockSize, len(data))
	fixedBlock := append([]byte(nil), data[SystemDatMarkerSize:fixedEnd]...)
	var tail []byte
	if fixedEnd < len(data) {
		tail = append([]byte(nil), data[fixedEnd:]...)
	}
	return &SystemDat{
		Path:             path,
		Marker:           marker,
		ScriptCheckValue: binary.LittleEndian.Uint32(data[SystemDatMarkerSize:]),
		FixedBlock:       fixedBlock,
		RawTail:          tail,
	}, nil
}

// MatchesScriptCheck reports whether the stored script check value equals the
// one the VM computed for the loaded script.
func (s *SystemDat) MatchesScriptCheck(value uint32) bool {
	return s.ScriptCheckValue == value
}

// EngineStartupConfig groups everything read from the game root before the VM
// starts, mirroring the Rust struct of the same name.
type EngineStartupConfig struct {
	ConfigDat *ConfigDat
	SystemDat *SystemDat
	SystemIni IniFile
}

// LoadEngineStartupConfig reads config.dat, system.dat and SYSTEM.INI. The
// binary records are optional; SYSTEM.INI decode errors are fatal because the
// logical resolution and font settings depend on it.
func LoadEngineStartupConfig(root string, nls format.Nls) (EngineStartupConfig, error) {
	configDat, err := LoadConfigDat(root)
	if err != nil {
		return EngineStartupConfig{}, err
	}
	systemDat, err := LoadSystemDat(root)
	if err != nil {
		return EngineStartupConfig{}, err
	}
	systemIni, err := LoadSystemIni(root, nls)
	if err != nil {
		return EngineStartupConfig{}, err
	}
	return EngineStartupConfig{ConfigDat: configDat, SystemDat: systemDat, SystemIni: systemIni}, nil
}

// WindowWidth returns the configured window width or the fallback.
func (c EngineStartupConfig) WindowWidth(fallback uint32) uint32 {
	if c.ConfigDat != nil {
		return c.ConfigDat.Width
	}
	return fallback
}

// WindowHeight returns the configured window height or the fallback.
func (c EngineStartupConfig) WindowHeight(fallback uint32) uint32 {
	if c.ConfigDat != nil {
		return c.ConfigDat.Height
	}
	return fallback
}

// WindowSize returns the configured window size or the fallbacks.
func (c EngineStartupConfig) WindowSize(fallbackWidth, fallbackHeight uint32) (uint32, uint32) {
	return c.WindowWidth(fallbackWidth), c.WindowHeight(fallbackHeight)
}

// LogicalSize is the game's internal resolution from SYSTEM.INI, which can
// differ from the window size (e.g. 1920x1080 logical in a smaller window).
func (c EngineStartupConfig) LogicalSize(fallbackWidth, fallbackHeight uint32) (uint32, uint32) {
	return IniGraphicsSize(c.SystemIni, fallbackWidth, fallbackHeight)
}
