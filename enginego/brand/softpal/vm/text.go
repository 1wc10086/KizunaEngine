package vm

// TextLine is one laid-out line of ADV text handed to the host renderer.
// The VM owns layout (wrap, pitch, baseline) because the script's coordinates
// are engine coordinates; the host only rasterizes glyphs at (X, Y).
type TextLine struct {
	Text string
	// X, Y is the line's top-left origin in logical coordinates.
	X, Y int32
	// Size is the glyph height in logical pixels.
	Size int32
	// Color and Outline are 0xAARRGGBB.
	Color   uint32
	Outline uint32
	Bold    bool
	ClipWidth int32
	Depth int32
	HasDepth bool
	Opacity uint8
	HasOpacity bool
	RevealBands []TextRevealBand `json:"-"`
}

// TextRevealBand is a horizontal segment measured from the run origin.
// Opacity is in sixty-fourths, matching the PAL threshold ramp.
type TextRevealBand struct {
	Left, Right int32
	Opacity uint8
}

// TextSystem is the ADV text subsystem: the arguments of the last text
// command, window geometry, colours and the reveal state. The glyph raster is
// the host's job; the VM only owns the script-visible state.
type TextSystem struct {
	AnimationMode int32
	AnimationConfigured bool
	AnimationFade, AnimationSpaces bool
	// InitArgs are text_init's eight geometry arguments (window rect, wrap
	// width, pitch, name offsets, record gap).
	InitArgs [8]int32
	Rect [4]int32
	Icon int32
	VoiceCutEnabled bool
	BodySize, NameSize int32
	// Args are the last text command's four values: name, body, voice, extra.
	Args [4]int32
	// Name and Body are the resolved strings of the last line.
	Name string
	Body string
	// Voice is the voice asset id of the last line, 0 when absent.
	Voice int32
	// Lines is the laid-out body text the host should draw.
	Lines []TextLine
	// NameLine is the speaker name run, when the line has one.
	NameLine TextLine
	HasName  bool

	// Base is the dynamic-string base used by text_set_base.
	Base int32
	// ButtonGroup is the ADV button group bound by text_set_btn.
	ButtonGroup int32
	// Mode is the text mode (ADV/visual-novel variants).
	Mode int32
	// Color and EffectColor are the body and outline colours (0xAARRGGBB).
	Color       uint32
	EffectColor uint32
	// Alpha is the message-window opacity set by text_window_set_alpha
	// (0..255; 0 keeps the renderer default).
	Alpha int32
	// HistoryEnabled gates backlog insertion (set_history).
	HistoryEnabled bool
	// VoiceEnabled is the global voice latch (voice_enable).
	VoiceEnabled bool
	// VoiceVolume is the 0..100 voice group volume (voice_set_volume,
	// set_voice_ex_volume); get_voice_ex_volume reads it back.
	VoiceVolume int32
	// BGVEnabled is the background-voice enable latch (bgv_enable).
	BGVEnabled bool
	// BGVVolume is the 0..100 BGV group volume.
	BGVVolume int32
	// BGVMuted latches the BGV mute (the category-2 voice_mute arm writes
	// this latch in softpal-rs; per-character voice mute lives in category 13).
	BGVMuted bool
	// SpeedPercent is the typewriter message speed (0..100, higher is
	// slower). text_get_time returns it and the SYSTEM slider shows 100-speed.
	SpeedPercent int32
	// LastEventMS is the PAL clock of the last text state change.
	LastEventMS uint32
	RevealStartMS uint32
	RevealMS uint32
	// Visible reports whether a text window is currently on screen.
	Visible bool
	// LastTextValue is the resolved body text id of the last line; 0 means
	// "no line", which is what wait_click(-1) checks.
	LastTextValue int32
	// LastTextPC is the script PC of the last text command; it is the resume
	// point written into save images.
	LastTextPC uint32
	// ShowWaitMark drives the animated click mark.
	ShowWaitMark bool
	// Dirty tells the host the text state changed.
	Dirty bool
	// Initialized tracks text_init/text_uninit pairing.
	Initialized bool
}

// newTextSystem returns the native VmCtx_Init defaults: black body text on a
// white outline, voice enabled at 50%, backlog on and the message speed at
// 50% (PAL initializes the sound volume fields to 5000, i.e. 50 percent).
func newTextSystem() TextSystem {
	return TextSystem{
		Color:          0xFF00_0000,
		EffectColor:    0xFFFF_FFFF,
		HistoryEnabled: true,
		VoiceEnabled:   true,
		VoiceVolume:    50,
		BGVEnabled:     true,
		BGVVolume:      50,
		SpeedPercent:   50,
	}
}

// resetAdv clears the ADV window so the next line starts fresh.
func (m *Machine) resetAdv() {
	m.Text.Visible = false
	m.Text.ShowWaitMark = false
	m.Text.LastTextValue = 0
	m.Text.RevealMS = 0
	m.Text.Dirty = true
}

// dispatchTextExt handles category 2. Implemented in text_ext.go.
func (m *Machine) dispatchTextExt(index uint16, a *Assets) (Outcome, bool) {
	return m.textExt(index, a)
}
