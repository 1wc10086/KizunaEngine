package game

import (
	"kizuna/enginego/brand/systemnnn/asset/resource"
	"kizuna/enginego/brand/systemnnn/render"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/script"
	"strconv"
)

// CanvasSize is the configured scene canvas used by the raster presenter.
func (s *Session) CanvasSize() (int, int) { return s.renderer.Width(), s.renderer.Height() }

// NewMenuBackground shares immutable assets and the asset cache with the story.
// The caller serializes both sessions, while the preview owns its own VM and variables.
func (s *Session) NewMenuBackground() (*Session, error) {
	options := s.options
	options.AnalyzeExecutable = false
	menu, err := newSession(s.root, options, true, s.assets)
	if err != nil {
		return nil, err
	}
	if err := menu.BindUIRuntime(s.runtime); err != nil {
		return nil, err
	}
	return menu, nil
}

// UIConfig reads the line-oriented menu configuration, including init2 overrides.
func (s *Session) UIConfig(name string) string { return s.readConfig("init", name+".xtx") }

// UITexture resolves artwork in the system group, preserving the original canvas coordinates.
func (s *Session) UITexture(name string) *render.Texture {
	if name == "" {
		return nil
	}
	return s.messageArt(resource.NormalizeCP932Path(name))
}

// NamePalette returns the raw name-colour table used by the message plane.
func (s *Session) NamePalette() string { return s.readConfig("spt", "namecol.xtx") }

// IsLongMessage reports which layout command owns this message, including APPEND.
func (d DialogueState) IsLongMessage() bool { return d.LayoutCommand == lprintCommand }

// MenuMusic queues the same MUSIC command used by story playback.
func (s *Session) MenuMusic(number, loops, volume, fade int) {
	event := pcMusicEvent(script.Value(number), script.Value(loops), script.Value(volume))
	event.Parameters[3] = script.Value(fade)
	s.observeAudio(&event)
	s.queueAudio(event)
}

// EnterTitle sets the semantic mode before title artwork and input are presented.
func (s *Session) EnterTitle() { s.setMode(nnnruntime.ModeTitle) }

// PresentationPending accounts for panels that paint into their own surface.
func (s *Session) PresentationPending() bool {
	return s.frame.Wait == WaitNativePanel && s.nativePanel.NeedsPresent
}

// MessageAppendPrefix is the raw byte prefix from the already-shown line.
func (s *Session) MessageAppendPrefix() int { return s.appendPrefixBytes }

// NewStoryForTitle keeps persistent state when the player returns to the
// title while replacing the script scheduler, scene and local story variables.
func (s *Session) NewStoryForTitle() (*Session, error) {
	next, err := newSession(s.root, s.options, false, s.assets)
	if err != nil {
		return nil, err
	}
	next.runtime = s.runtime.Fork()
	next.runtime.SetSkipActive(false)
	next.runtime.SetSystemParameter(nnnruntime.ParamAutoMode, 0)
	next.runtime.SetPreviewStory(nil)
	next.syncRuntimeNames()
	next.applyParameters()
	return next, nil
}

// RestorePlayerText updates both the shared text table and the initial story names.
func (s *Session) RestorePlayerText(text nnnruntime.TextState) {
	if s.runtime.RestoreRuntimeText(text, true) {
		s.syncRuntimeNames()
	}
}

// GalleryList uses the same CP932 tokenizer as chart/gallery completion checks.
func (s *Session) GalleryList(folder, name string, cg bool) []string {
	values, _ := pcList(s.readConfig(folder, name), cg)
	return values
}

// GalleryData returns the scene table in its original byte order.
func (s *Session) GalleryData() string { return s.readConfig("spt", "scene.dat") }

// Artwork resolves a fully qualified gallery asset such as ev/foo or sys/sm/bar.
func (s *Session) Artwork(name string) *render.Texture {
	texture, _ := s.assets.Image(name, false)
	return texture
}

// NewGalleryReplay starts a private VM while keeping the parent story and
// its save history available for restoration.
func (s *Session) NewGalleryReplay(entry string, films []uint32, hidden uint32) (*Session, error) {
	options := s.options
	options.Entry = entry
	options.ReplayFilms = films
	options.ReplayHiddenLayers = hidden
	options.AnalyzeExecutable = false
	result, err := newSession(s.root, options, false, s.assets)
	if err != nil {
		return nil, err
	}
	result.runtime = s.runtime.Fork()
	result.runtime.SetSkipActive(false)
	result.runtime.SetSystemParameter(nnnruntime.ParamAutoMode, 0)
	result.syncRuntimeNames()
	result.applyParameters()
	return result, nil
}

// CompleteMiniGame applies the source's numbered variable and CG awards.
func (s *Session) CompleteMiniGame(index int) bool {
	setup := s.UIConfig("minigame")
	suffix := strconv.Itoa(index + 1)
	kind := configInt(setup, "miniGame"+suffix, 0)
	if index < 0 || index >= configInt(setup, "addMiniGame", 0) || kind < 1 || kind > 10 {
		return false
	}
	id := s.variableID(configText(setup, "setVarName"+suffix, ""))
	if id < VariableCount {
		value := uint32(s.GetVarData(id))
		switch configInt(setup, "setVarType"+suffix, 1) {
		case 1:
			s.SetVarData(id, 1)
		case 2:
			s.SetVarData(id, int32(value+1))
		case 3:
			s.SetVarData(id, int32(value|(1<<uint(index%32))))
		}
	}
	for i := 0; i < clampInt(configInt(setup, "setCGNumber"+suffix, 0), 0, 127); i++ {
		key := suffix + "_" + strconv.Itoa(i+1)
		groupFallback, cgFallback := 0, 0
		if i == 0 {
			groupFallback = configInt(setup, "setCGPlayer"+suffix, 0)
			cgFallback = configInt(setup, "setCGParam"+suffix, 0)
		}
		group := configInt(setup, "setCGPlayer"+key, groupFallback)
		cg := configInt(setup, "setCGParam"+key, cgFallback)
		if group > 0 && cg > 0 {
			s.runtime.UnlockGallery(nnnruntime.GalleryCg, uint32(group-1), uint32(cg-1))
		}
	}
	s.systemSaveRequested = true
	s.publishPreviewStory(false)
	return true
}
