package session

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"time"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm"
	"kizuna/enginego/brand/reallive/vm/sysenv"
	"kizuna/enginego/core"
)

func resolveSaveDirectory(dataDir, gameCache string) (string, []string) {
	if dir := os.Getenv("REALLIVE_SAVE_DIR"); dir != "" {
		return dir, []string{dir}
	}
	gameDir := filepath.Join(dataDir, "savedata_rs")
	sources := []string{gameDir, filepath.Join(dataDir, "savedata"), filepath.Join(dataDir, "save")}
	if gameCache == "" {
		return gameDir, sources
	}
	privateDir := filepath.Join(gameCache, "reallive")
	fallback := filepath.Join(gameCache, "reallive-local-saves")
	fallbackSources := append([]string{fallback}, sources...)
	fallbackSources = append(fallbackSources, filepath.Join(privateDir, "savedata"), privateDir)
	// Once the game has written to private storage, keep using that save
	// set if Android later grants write access to the original directory.
	if info, err := os.Stat(fallback); err == nil && info.IsDir() {
		importFallbackSaves(gameDir, privateDir, fallback)
		return fallback, fallbackSources
	}
	// Check the same operation an atomic save requires. Android can grant
	// access to read a game directory while denying new files in that directory.
	err := os.MkdirAll(gameDir, 0o755)
	if err == nil {
		var probe *os.File
		probe, err = os.CreateTemp(gameDir, ".reallive-save-*")
		if err == nil {
			err = errors.Join(probe.Close(), os.Remove(probe.Name()))
		}
	}
	if err != nil {
		core.Logf("reallive: cannot write to %s: %v; using %s", gameDir, err, fallback)
		importFallbackSaves(gameDir, privateDir, fallback)
		return fallback, fallbackSources
	}
	if err := migratePrivateSaves(privateDir, gameDir); err != nil {
		core.Logf("reallive: migrate saves: %v", err)
	}
	return gameDir, append(sources, filepath.Join(privateDir, "savedata"), privateDir)
}

func importFallbackSaves(gameDir, privateDir, fallback string) {
	// Keep independent markers so a partial import can be retried without
	// overwriting any save already created in private storage.
	if err := migrateSaves(gameDir, fallback, ".kizuna-game-saves-imported"); err != nil {
		core.Logf("reallive: copy game saves to local storage: %v", err)
	}
	if err := migratePrivateSaves(privateDir, fallback); err != nil {
		core.Logf("reallive: copy legacy saves to local storage: %v", err)
	}
}

// Restore the reference global first. The Kizuna settings-only file predates
// that container and is used only when no valid global contains settings.
func (s *Session) loadGlobalSave(dirs []string) {
	for _, dir := range dirs {
		path := filepath.Join(dir, "global.sav")
		data, err := os.ReadFile(path)
		if err == nil {
			err = s.machine.LoadNativeGlobal(data)
			if err == nil {
				sections, _ := vm.SaveNativeSections(data, vm.SaveNativeGlobalMagic)
				for _, section := range sections {
					if section.Name == "settings" {
						return
					}
				}
				break
			}
		}
		if !errors.Is(err, os.ErrNotExist) {
			core.Logf("reallive: read %s: %v", path, err)
		}
	}
	for _, dir := range dirs {
		path := filepath.Join(dir, "settings.dat")
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil {
			r := format.NewReader(data)
			if magic, readErr := r.Str(); readErr == nil && magic == "KZRLSET1" {
				if err = vm.SettingsIORead(r, s.sys); err == nil {
					return
				}
			} else {
				err = vm.SaveNativeErrNotASave
			}
		}
		core.Logf("reallive: read %s: %v", path, err)
	}
}

// Some games implement their own options in intG/intZ or strM. Track the
// persisted fields themselves so native calls and script writes follow the
// same path. Kidoku still follows the reference's slot/exit checkpoints.
type globalPersistence struct {
	settings sysenv.Settings
	states   [sysenv.SyscomCount]int32
	memory   vm.GlobalMemory
	lastTry  time.Time
	stopped  bool
}

func (p *globalPersistence) remember(m *vm.Machine) {
	p.settings = m.Sys.Settings
	p.settings.UseKoe = maps.Clone(m.Sys.Settings.UseKoe)
	p.states = m.Sys.Syscom.States
	g := m.Memory.Global
	p.memory.IntG = append(p.memory.IntG[:0], g.IntG...)
	p.memory.IntZ = append(p.memory.IntZ[:0], g.IntZ...)
	p.memory.StrM = append(p.memory.StrM[:0], g.StrM...)
	p.memory.GlobalNames = append(p.memory.GlobalNames[:0], g.GlobalNames...)
	p.memory.AllRead = g.AllRead
}

func (p *globalPersistence) changed(m *vm.Machine) bool {
	g := m.Memory.Global
	return p.states != m.Sys.Syscom.States ||
		!reflect.DeepEqual(&p.settings, &m.Sys.Settings) ||
		p.memory.AllRead != g.AllRead ||
		!slices.Equal(p.memory.IntG, g.IntG) ||
		!slices.Equal(p.memory.IntZ, g.IntZ) ||
		!slices.Equal(p.memory.StrM, g.StrM) ||
		!slices.Equal(p.memory.GlobalNames, g.GlobalNames)
}

func (s *Session) checkpointGlobal(finished bool) {
	p := &s.global
	now := time.Now()
	// Save after the VM slice, when a setting command and its dependent
	// global writes have taken effect. Limit writes while sliders or scripts
	// update repeatedly. Retry failures without reporting them every frame.
	if !(finished && !p.stopped) &&
		(now.Sub(p.lastTry) < time.Second || !p.changed(s.machine)) {
		return
	}
	p.lastTry = now
	p.stopped = finished
	if err := vm.SaveNativeStoreGlobal(s.machine); err != nil {
		core.Logf("reallive: checkpoint global state: %v", err)
		return
	}
	p.remember(s.machine)
}
