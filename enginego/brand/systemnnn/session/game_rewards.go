package session

import (
	"encoding/json"
	"os"
	"path/filepath"

	rt "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/textlayout"
)

type gameRewards struct {
	Gallery   []uint32
	System    rt.SystemVariables
	Variables [64]int32
}

func (s *Session) persistRewards() {
	if s.cacheDir == "" || s.engine == nil {
		return
	}
	ctx := s.engine.Runtime()
	out := gameRewards{Gallery: ctx.SnapshotGallery(), System: ctx.SystemVariables()}
	f := s.uiFields("minigame")
	for i := range out.Variables {
		name := textlayout.Value(f, "setVarName"+panelIndex(i), "")
		if name != "" {
			out.Variables[i] = s.engine.NamedVariable(name, false, 0)
		}
	}
	data, err := json.Marshal(out)
	if err == nil {
		_ = writeGameCache(s.cacheDir, "systemnnn-rewards.json", data)
	}
}

func (s *Session) restoreRewards() {
	if s.cacheDir == "" {
		return
	}
	path := filepath.Join(s.cacheDir, "systemnnn-rewards.json")
	st, err := os.Stat(path)
	if err != nil || st.Size() > 4<<20 {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var stored gameRewards
	if json.Unmarshal(data, &stored) != nil {
		return
	}
	ctx := s.engine.Runtime()
	ctx.MergeGallery(stored.Gallery)
	ctx.SetSystemVariables(stored.System)
	f := s.uiFields("minigame")
	for i, value := range stored.Variables {
		name := textlayout.Value(f, "setVarName"+panelIndex(i), "")
		if name != "" {
			s.engine.SetStoryVariable(name, value)
		}
	}
}

func writeGameCache(dir, name string, data []byte) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".systemnnn-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}
