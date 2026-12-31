package runtime

import (
	"fmt"
	"strings"
)

// Default values mirror ScnVm.h. They are also the zero-value fallbacks used
// by NewMachine, so a caller that only sets EngineVersion gets a usable 800x600
// v2.47 machine.
const (
	DefaultEngineVersion = 247
	DefaultScreenWidth   = 800
	DefaultScreenHeight  = 600
	DefaultBpp           = 24
	DefaultBudget        = 100000
	DefaultMaxRounds     = 20000
	DefaultTextRecords   = 38
)

// Config describes one game's engine instance. Version selection follows
// RIO.INI: a ShiinaRio game names its engine as "2.47", and vm.LoadOpcodes
// selects the matching operand-layout table. EngineVersion is the integer form
// (247) and is preferred when both are set; Version accepts the RIO.INI text
// directly for callers that already have it.
type Config struct {
	// EngineVersion is the numeric engine version: 202, 211, 215, 216, 218,
	// 219, 220, 230, 231, 233, 234, 235, 236, 237, 239, 244, 247, 249, 250.
	// Zero selects DefaultEngineVersion.
	EngineVersion int
	// Version is the RIO.INI spelling ("2.47"). When non-empty it is used for
	// the opcode table lookup; EngineVersion still controls the runtime's
	// version-gated behaviour.
	Version string
	// Game is the archive scheme's display name, as OpenShiina's FormatManager
	// uses it. It selects the v2.36 table variant and the START executable
	// checksum.
	Game string
	// ScreenWidth and ScreenHeight are RIO.INI's WindowWidth/WindowHeight.
	ScreenWidth  int
	ScreenHeight int
	// Bpp is the surface colour depth (8, 16, 24 or 32); zero means 24.
	// Native MakePages always creates 24-bit pages (ScnVm::Bpp is a constant,
	// RIO.INI Bpp is never read); sessions should pass 24.
	Bpp int
	// VramPages is RIO.INI's Vram: how many window-size surfaces MakePages
	// pre-creates (native: IniInt default 2, 0 maps to 1, negative to none).
	// Zero means the default 2 for callers that do not pass a parsed value.
	VramPages int
	// Budget is the maximum instructions a task may run in one round before
	// it yields (DAT_004880C8). Zero means DefaultBudget.
	Budget int
	// MaxRounds caps rounds in one RunFrame call. Zero means DefaultMaxRounds.
	MaxRounds int
	// TextRecords is the number of text records (38 in ScnVm.h). Zero means
	// DefaultTextRecords.
	TextRecords int
	// SaveFolder is the host-visible folder for saves. The Host may override it
	// through SaveFolder(); this field is the fallback used by registry and
	// DataPath emulation.
	SaveFolder string
	// LargeAddressAware lets the module loader use the high heap above 2 GiB.
	LargeAddressAware bool
	// FileWritesEnabled forces the 0xAA82 file-write switch on at construction.
	// When false the machine derives it from the opcode table exactly as the
	// C++ engine does: before v2.44 (no 0xAA82 layout) writes are enabled.
	FileWritesEnabled bool
	// ExeChecksum overrides the START executable-checksum answer for op_03C2.
	// When nil the built-in per-game table is used (falling back to Azu Plus).
	ExeChecksum *int32
	// Background is RIO.INI's Background flag, read by op_07E8.
	Background bool
}

// normalizedVersion returns the numeric version, substituting the default for
// zero and rejecting nonsensical values.
func (c Config) normalizedVersion() int {
	if c.EngineVersion > 0 {
		return c.EngineVersion
	}
	return DefaultEngineVersion
}

// versionText returns the RIO.INI-style version string vm.LoadOpcodes uses.
// "247" becomes "2.47"; a caller-provided Version wins so unusual builds (for
// example "2.36a") survive.
func (c Config) versionText() string {
	if text := strings.TrimSpace(c.Version); text != "" {
		return text
	}
	version := c.normalizedVersion()
	return fmt.Sprintf("%d.%02d", version/100, version%100)
}

// versionNumberFromText converts "2.47" to 247. It is deliberately lenient:
// callers may pass "2.47a" or "247". Zero means the caller should use
// EngineVersion or the default.
func versionNumberFromText(text string) int {
	text = strings.TrimSpace(text)
	text = strings.TrimSuffix(text, "a")
	if text == "" {
		return 0
	}
	if !strings.Contains(text, ".") {
		value := 0
		for i := 0; i < len(text); i++ {
			if text[i] < '0' || text[i] > '9' {
				return 0
			}
			value = value*10 + int(text[i]-'0')
		}
		return value
	}
	parts := strings.SplitN(text, ".", 2)
	major, minor := 0, 0
	for i := 0; i < len(parts[0]); i++ {
		if parts[0][i] < '0' || parts[0][i] > '9' {
			return 0
		}
		major = major*10 + int(parts[0][i]-'0')
	}
	digits := 0
	for i := 0; i < len(parts[1]) && digits < 2; i++ {
		if parts[1][i] < '0' || parts[1][i] > '9' {
			break
		}
		minor = minor*10 + int(parts[1][i]-'0')
		digits++
	}
	for digits < 2 {
		minor *= 10
		digits++
	}
	return major*100 + minor
}

// validate fills defaults and rejects values the engine cannot represent.
func (c *Config) validate() error {
	if c.EngineVersion <= 0 {
		c.EngineVersion = versionNumberFromText(c.Version)
		if c.EngineVersion <= 0 {
			c.EngineVersion = DefaultEngineVersion
		}
	}
	if c.Version == "" {
		c.Version = fmt.Sprintf("%d.%02d", c.EngineVersion/100, c.EngineVersion%100)
	}
	if c.ScreenWidth <= 0 {
		c.ScreenWidth = DefaultScreenWidth
	}
	if c.ScreenHeight <= 0 {
		c.ScreenHeight = DefaultScreenHeight
	}
	switch c.Bpp {
	case 0:
		c.Bpp = DefaultBpp
	case 8, 16, 24, 32:
	default:
		return fmt.Errorf("runtime: unsupported colour depth %d", c.Bpp)
	}
	if c.VramPages == 0 {
		c.VramPages = 2
	}
	if c.Budget <= 0 {
		c.Budget = DefaultBudget
	}
	if c.MaxRounds <= 0 {
		c.MaxRounds = DefaultMaxRounds
	}
	if c.TextRecords <= 0 {
		c.TextRecords = DefaultTextRecords
	}
	if c.TextRecords > 0x10000 {
		return fmt.Errorf("runtime: %d text records", c.TextRecords)
	}
	return nil
}

// bytesPerPixel returns the colour depth as bytes for frame and surface
// geometry. Colour depths are byte-aligned for 16/24/32; 8 stays one byte.
func (c Config) bytesPerPixel() int {
	switch c.Bpp {
	case 8:
		return 1
	case 16:
		return 2
	case 32:
		return 4
	default:
		return 3
	}
}
