package vm

// SystemState is the miscellaneous system configuration scripts can read and
// write: mode flags, window requests, saved screen mode and the like.
type SystemState struct {
	// Query holds key/value pairs set through set_system_data and read by
	// other extcalls.
	Query map[int32]int32
	// TouchEnabled mirrors the native touch latch.
	TouchEnabled bool
	ButtonBlockStarted, ButtonBlockDuration uint32
	ButtonRunSkip int32
	// WindowRequest is the last pending window request name ("fullscreen",
	// "quit", ...); the session forwards it to the host.
	WindowRequest string
	// SystemPaths is the archive profile selected by set_system_path.
	SystemPaths int32
	ArchiveProfileSelected bool
	// Scratch is the one-word scratch latch used by menu transitions.
	Scratch int32
	// DebugWindow mirrors PalDebugWindowGetState/SetState.
	DebugWindow int32
	// Flags holds integer flags set through set_system_flag and read by
	// get_system_flag.
	Flags map[int32]int32
	// AutoSpeedPercent is the configured auto/typewriter speed (0..100).
	AutoSpeedPercent int32
	// WindowMode is the live script window mode (task data +8).
	WindowMode int32
	WindowModeChangedMS uint32
	// WindowModeCache is the cached window/skip-type mode (task data +12).
	WindowModeCache int32
	// SkipGate is the skip-type gate: 0 skips read text only, nonzero skips
	// everything.
	SkipGate int32
	// EffectEnabled is the PAL effect enable latch.
	EffectEnabled int32
	// Language is the last font type / language value passed to set_language.
	Language int32
	// SceneSkip latches scene skipping (scene_skip/cancel_scene_skip).
	SceneSkip bool
	// HistoryTarget is the pending backlog navigation target.
	HistoryTarget int32
	// InputCancelKeys and InputCancelExtended are persistent input cancel
	// masks written by input_key_cancel.
	InputCancelKeys     uint32
	InputCancelExtended uint32
}

func newSystemState() SystemState {
	return SystemState{
		Query:            make(map[int32]int32),
		Flags:            make(map[int32]int32),
		AutoSpeedPercent: 50,
		EffectEnabled:    1,
		Language:         1,
	}
}

// dispatchSystemExt handles category 9. Implemented in system_ext.go.
func (m *Machine) dispatchSystemExt(index uint16, a *Assets) (Outcome, bool) {
	return m.systemExt(index, a)
}
