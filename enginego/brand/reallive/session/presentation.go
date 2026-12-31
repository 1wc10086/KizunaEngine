package session

import (
	"bytes"
	"fmt"
	"strings"
	"sync"
	"unsafe"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm"
	"kizuna/enginego/brand/reallive/vm/audio"
	"kizuna/enginego/brand/reallive/vm/gfx"
	"kizuna/enginego/brand/reallive/vm/sysenv"
	"kizuna/enginego/brand/reallive/vm/text"
	"kizuna/enginego/core"
)

// Presentation: the RGBA frame, the text runs, the choice list and the audio
// events. Flutter owns the device, so nothing here draws with a font or
// opens an audio stream; the engine only lays out and describes.

var _ core.TextRunReporter = (*Session)(nil)

// Compose paints the current frame into an RGBA buffer.
//
// The buffer belongs to the host and is exactly Width*Height*4 bytes. The
// capi layer converts RGBA to the BGRA the Flutter texture expects unless a
// brand declares ComposeWritesBGRA, so this implementation stays in RGBA.
func (s *Session) Compose(dst unsafe.Pointer, n int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return false, errNotOpen
	}
	width, height := s.info.Width, s.info.Height
	size := width * height * 4
	if dst == nil || n < size {
		return false, fmt.Errorf("reallive: compose buffer has %d bytes, need %d", n, size)
	}
	graphics := s.sys.Gfx
	refresh := graphics.RefreshRequested
	graphics.RefreshRequested = false
	if graphics.DrawMode == gfx.DrawManual && !refresh && graphics.TransitionFrame == nil &&
		len(s.shownPixels) == size {
		return false, nil
	}
	if len(s.composePixels) != size {
		s.composePixels = make([]byte, size)
	}
	pixels := s.composePixels
	now := s.sys.Now()
	frame := &gfx.Surface{Width: int32(width), Height: int32(height), RGBA: pixels}
	screen, background, objects, windowShift, textShift := s.sys.SceneMotion(now)
	s.textRuns = s.textRuns[:0]
	if graphics.TransitionFrame != nil {
		clearScenePixels(pixels)
	}
	if !graphics.DrawTransition(frame) {
		s.drawLiveScene(frame, now, background, objects, windowShift, textShift)
		if s.applyTransition(frame, now) {
			s.textRuns = s.textRuns[:0]
		}
	}
	bounds := frame.Rect()
	if screen != (vm.ScreenOffset{}) {
		s.transformGlyphs(bounds, vm.ScreenShakeTarget(bounds, screen))
		frame = vm.ScreenShakeFrame(frame, screen)
	}
	if zoom := s.sys.ScreenZoom; zoom != nil && zoom.Percent > 0 && zoom.Percent != 100 {
		s.transformGlyphs(vm.ScreenZoomSource(bounds, *zoom), bounds)
		frame = vm.ScreenZoomFrame(frame, *zoom)
	}
	if flash := graphics.Flash; flash != nil {
		area := frame.Rect()
		if flash.Area != nil {
			area = *flash.Area
		}
		frame.Fill(area, [4]uint8{flash.Colour[0], flash.Colour[1], flash.Colour[2], 255}, flash.Alpha(now))
	}
	if movie := s.sys.Movie; movie != nil && movie.Picture != nil {
		// Scene text belongs below the movie. During playback rasterize those
		// runs into the engine frame so a positioned movie can clip a glyph.
		for _, run := range s.textRuns {
			for _, char := range run.Text {
				glyph := vm.SelPaintOp{
					Char: char, X: run.X, Y: run.Y - run.Size, Size: run.Size,
					Colour: [4]uint8{uint8(run.Color >> 16), uint8(run.Color >> 8), uint8(run.Color), 255},
					Alpha: uint8(run.Color >> 24),
				}
				if run.ShadowColor != 0 {
					shadow := [3]uint8{uint8(run.ShadowColor >> 16), uint8(run.ShadowColor >> 8), uint8(run.ShadowColor)}
					glyph.Shadow = &shadow
				}
				s.sys.PaintSceneGlyph(frame, glyph)
			}
		}
		s.textRuns = s.textRuns[:0]
		movie.Blit(frame)
	}
	// The engine's own dialogs and the backlog paint over everything else,
	// like the reference's draw_overlay at the end of compose. Rectangles
	// become pixels; text is reported as runs for the host's font.
	for _, item := range vm.UIDrawOverlay(s.sys, frame) {
		s.appendRun(core.TextRun{
			Text: item.Text,
			X:    item.Rect.X,
			// The layout Y is the top of the text cell; TextRun.Y is the
			// baseline.
			Y:     item.Rect.Y + item.FontSize,
			Size:  item.FontSize,
			Color: 0xFF000000 | uint32(item.Colour[0])<<16 | uint32(item.Colour[1])<<8 | uint32(item.Colour[2]),
		})
	}
	// The bridge returns text runs separately. An unchanged bitmap needs
	// neither a host buffer write nor a texture upload, even during typing.
	if bytes.Equal(s.shownPixels, frame.RGBA) {
		return false, nil
	}
	copy(unsafe.Slice((*byte)(dst), size), frame.RGBA)
	if &frame.RGBA[0] == &pixels[0] {
		s.shownPixels, s.composePixels = pixels, s.shownPixels
	} else {
		s.shownPixels = append(s.shownPixels[:0], frame.RGBA...)
	}
	return true, nil
}

// A cached base scene overwrites the full buffer, so only clear when
// drawing a fresh base or a partially covered transition.
func clearScenePixels(pixels []byte) {
	if len(pixels) < 4 {
		return
	}
	pixels[0], pixels[1], pixels[2], pixels[3] = 0, 0, 0, 255
	for filled := 4; filled < len(pixels); {
		filled += copy(pixels[filled:], pixels[:filled])
	}
}

type sceneCacheKey struct {
	instructions uint64
	background   [2]int32
	objects      [2]int32
	flags        gfx.ShowFlags
	bgr          string
}

func (s *Session) drawLiveScene(frame *gfx.Surface, now uint64, background, objects, windowShift, textShift [2]int32) {
	graphics := s.sys.Gfx
	key := sceneCacheKey{s.machine.Instructions, background, objects, vm.ScreenShowFlags(s.sys), s.sys.DefaultBgr}
	// While dialogue is being revealed, text and its cursor can change on
	// every tick over a static scene. Cache the pixels below the window.
	if s.baseFrame != nil && !graphics.Dirty && !s.sys.HikBackgroundActive() && !graphics.HasObjectMotion() && s.baseKey == key {
		copy(frame.RGBA, s.baseFrame.RGBA)
		s.textRuns = append(s.textRuns, s.baseRuns...)
	} else {
		clearScenePixels(frame.RGBA)
		if dc0, err := graphics.DC(0); err == nil {
			frame.Blit(dc0, dc0.Rect(), background[0], background[1], 255, gfx.BlendMask, nil)
		}
		s.sys.DrawHikBackground(frame, now)
		s.sys.ApplyLayerTone(frame, false)
		for _, object := range graphics.RenderObjectsWithTone(frame, now, key.flags, objects, s.sys.ObjectTone) {
			for _, run := range object.Runs {
				s.appendRun(core.TextRun{
					Text:  string(run.Char),
					X:     object.X + vm.ScreenRound(float64(run.X)*object.ScaleX),
					Y:     object.Y + vm.ScreenRound(float64(run.Y+run.Size)*object.ScaleY),
					Size:  max(1, vm.ScreenRound(float64(run.Size)*object.ScaleY)),
					Color: uint32(object.Alpha)<<24 | uint32(run.Colour[0])<<16 |
						uint32(run.Colour[1])<<8 | uint32(run.Colour[2]),
				})
			}
		}
		s.sys.ApplyLayerTone(frame, true)
		graphics.Dirty = false
		// Animated scenes invalidate every frame and never use this copy.
		if !s.sys.HikBackgroundActive() && !graphics.HasObjectMotion() {
			if s.baseFrame == nil {
				s.baseFrame = gfx.NewSurface(frame.Width, frame.Height)
			}
			copy(s.baseFrame.RGBA, frame.RGBA)
			s.baseKey = key
			s.baseRuns = append(s.baseRuns[:0], s.textRuns...)
		} else {
			s.baseFrame = nil
		}
	}
	vm.DrawMessageWindows(s.sys, frame, s.machine.WindowSelection(), windowShift, textShift, s.paintGlyph)
	s.paintSelectionButtons(frame)
}

// Apply the same source and destination geometry as the bitmap. UI
// overlays are laid out after this, so menus remain fixed on the screen.
func (s *Session) transformGlyphs(source, dest format.Rect) {
	if source.Empty() || dest.Empty() {
		s.textRuns = s.textRuns[:0]
		return
	}
	sx, sy := float64(dest.W)/float64(source.W), float64(dest.H)/float64(source.H)
	for i := range s.textRuns {
		run := &s.textRuns[i]
		run.X = dest.X + vm.ScreenRound(float64(run.X-source.X)*sx)
		run.Y = dest.Y + vm.ScreenRound(float64(run.Y-source.Y)*sy)
		run.Size = max(1, vm.ScreenRound(float64(run.Size)*sy))
	}
}

// applyTransition draws the running #SEL screen effect over the frame: the
// transition long operation keeps the old and new pictures and its parameter
// block, so the effect is rendered at the frame's exact time.
func (s *Session) applyTransition(frame *gfx.Surface, now uint64) bool {
	if s.machine == nil || frame == nil {
		return false
	}
	op, ok := s.machine.CurrentLongOp().(*vm.LongOpTransition)
	if !ok || op == nil || op.Transition.Time <= 0 {
		return false
	}
	length := uint64(op.Transition.Time)
	if now < op.Start || now >= op.Start+length {
		return false
	}
	after := op.After
	if after == nil {
		after = frame
	}
	if after.Width != frame.Width || after.Height != frame.Height {
		return false
	}
	before := op.Before
	if before == nil {
		before = after
	}
	progress := float64(now-op.Start) / float64(length)
	progress = vm.EffectEased(op.Transition.Style, progress)
	rendered := vm.EffectRender(op.Transition, progress, before, after)
	if rendered == nil {
		return false
	}
	copy(frame.RGBA, rendered.RGBA)
	return true
}

// paintSelectionButtons applies the game's mask to the backing and draws the
// authored button patterns. The VM provides glyph positions for Flutter.
func (s *Session) paintSelectionButtons(frame *gfx.Surface) {
	for _, op := range vm.SelDrawButtons(s.sys, s.machine.ButtonSelection()) {
		switch op.Kind {
		case vm.SelPaintRect:
			mask, _ := s.sys.LoadImage(op.Image)
			vm.PaintWindowBacking(frame, op.Rect, mask, text.WindowAttr{
				R: int32(op.Colour[0]), G: int32(op.Colour[1]), B: int32(op.Colour[2]),
				Alpha: int32(op.Colour[3]), Filter: op.Filter,
			}, op.Alpha)
		case vm.SelPaintImage:
			if image, ok := s.sys.LoadImage(op.Image); ok {
				src := &gfx.Surface{Width: int32(image.Width), Height: int32(image.Height), RGBA: image.Pixels}
				region := gfx.RegionOf(image, op.Pattern)
				frame.Blit(src, region.Rect, op.X, op.Y, op.Alpha, gfx.BlendMask, nil)
			}
		case vm.SelPaintGlyph:
			s.paintGlyph(op)
		}
	}
}

func (s *Session) paintGlyph(op vm.SelPaintOp) {
	run := core.TextRun{
		Text:  string(op.Char),
		X:     op.X,
		Y:     op.Y + op.Size,
		Size:  op.Size,
		Color: uint32(op.Alpha)<<24 | uint32(op.Colour[0])<<16 | uint32(op.Colour[1])<<8 | uint32(op.Colour[2]),
	}
	if shadow := op.Shadow; shadow != nil {
		run.ShadowX, run.ShadowY = 1, 1
		run.ShadowColor = uint32(op.Alpha)<<24 | uint32(shadow[0])<<16 | uint32(shadow[1])<<8 | uint32(shadow[2])
	}
	s.appendRun(run)
}

func (s *Session) appendRun(run core.TextRun) {
	s.textRuns = append(s.textRuns, run)
}

// TextRuns are the runs of the last Compose.
func (s *Session) TextRuns() []core.TextRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.textRuns
}

// Text is the current message (speaker and the text revealed so far).
//
// It is rebuilt from the placed characters rather than the committed page so
// the host sees the typewriter effect: RealLive places one character at a
// time and the pause waits for a click after the last one.
func (s *Session) Text() core.TextState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return core.TextState{}
	}
	sys := s.sys
	active := sys.Text.Active
	if active < 0 || active >= len(sys.Text.States) {
		return core.TextState{}
	}
	state := &sys.Text.States[active]
	var lines []string
	var current strings.Builder
	lastY := int32(1 << 30)
	for _, c := range state.Chars {
		if c.Y != lastY && current.Len() > 0 {
			lines = append(lines, current.String())
			current.Reset()
		}
		lastY = c.Y
		current.WriteRune(c.C)
	}
	if current.Len() > 0 {
		lines = append(lines, current.String())
	}
	body := strings.Join(lines, "\n")
	if body == "" && len(sys.Text.Log) > 0 {
		body = sys.Text.Log[len(sys.Text.Log)-1]
	}
	speaker := state.Name
	if state.Namebox != nil {
		speaker = *state.Namebox
	}
	return core.TextState{Speaker: speaker, Text: body, Awaiting: uint32(s.step)}
}

// Choices are the visible options of the running selection.
func (s *Session) Choices() []core.Choice {
	s.mu.Lock()
	defer s.mu.Unlock()
	selection := s.sys
	if selection == nil || selection.Selection == nil {
		return nil
	}
	out := make([]core.Choice, 0, len(selection.Selection.Choices))
	for i, choice := range selection.Selection.Choices {
		out = append(out, core.Choice{
			Name:     choice.Text,
			Value:    int32(i),
			Disabled: !choice.Enabled,
		})
	}
	return out
}

// State is the per-frame snapshot the host polls.
func (s *Session) State() core.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return core.State{}
	}
	sys := s.sys
	now := sys.Now()
	state := core.State{
		PC:                   uint32(s.machine.Frame().IP),
		Scene:                uint32(s.machine.SceneNumber()),
		MessageWindowVisible: sys.Text.States[sys.Text.Active].Visible && !sys.Text.HiddenTemporarily,
		Animating: len(s.machine.LongOps) > 0 || sys.Gfx.HasObjectMotion() ||
			sys.Gfx.Flash != nil || sys.Gfx.Transition != nil || sys.HikBackgroundActive(),
		AwaitingName:         false,
		MessageUnread:        !sys.Text.KidokuRead(),
		// RealLive stops skip mode itself when it reaches unread text
		// (Machine.onKidoku), so the host never needs to police it.
		CeaseSkip:  false,
		SkipUnread: true,
		AutoWait:   int(sys.Settings.AutoBaseTime),
		// The engine draws the backlog now; it is open while the VM's view
		// index is.
		BackLogActive: vm.BacklogIsOpen(sys),
	}
	if dialog := s.namePromptLocked(); dialog.Active {
		state.AwaitingName = true
		state.EnginePrompt = true
		state.NamePrompt = dialog.Title
		state.PromptMaxLength = uint32(dialog.MaxLength)
	}
	if sys.Settings.AutoMode {
		state.PlaybackModes |= 1
	}
	if sys.Syscom.SkipMode && sys.Syscom.SkipModeAllowed {
		state.PlaybackModes |= 2
	}
	if selection := sys.Selection; selection != nil {
		state.MessageWindowVisible = true
	}
	// Surface the engine's UI requests as host actions. The serial lets the
	// host react once even though State is polled repeatedly.
	if request := s.uiHostRequest(); request != "" {
		state.HostRequest = request
		state.HostRequestSerial = s.hostRequestSerial(request)
	} else {
		s.forgetHostRequest()
	}
	// RealLive supplies the game's entire message window and choice layout.
	state.EngineMessageWindow = true
	if bgm, _, playing := sys.Sound.CurrentBgm(now); playing {
		state.Bgm = bgm
	}
	if top := s.machine.CurrentLongOp(); top != nil {
		switch top.Name() {
		case "wait":
			if wait, ok := top.(*vm.Wait); ok && wait.Until != nil && *wait.Until > now {
				state.WaitMs = uint32(*wait.Until - now)
			}
		}
	}
	return state
}

// uiHostRequest consumes one queued UI request and names the host action for
// it. Requests the VM draws itself are started as engine dialogs first; the
// host fallback only runs when no engine dialog is active.
func (s *Session) uiHostRequest() string {
	if s.machine == nil || s.sys == nil || s.sys.UI == nil {
		return ""
	}
	ui := s.sys.UI
	engineDialog := vm.UIDrawStartRequests(s.machine)
	if !engineDialog && len(ui.Requests) > 0 {
		request := ui.Requests[0]
		switch request.Kind {
		case sysenv.RequestSettingsDialog:
			ui.Requests = ui.Requests[1:]
			return "settings"
		case sysenv.RequestOpenFile:
			ui.Requests = ui.Requests[1:]
			return "file:" + request.Path
		}
	}
	if engineDialog || vm.UIDrawDialogActive(s.machine) {
		// The engine owns this dialog: the host must not open its own.
		return ""
	}
	return vm.UIDialogHostRequest(s.machine)
}

// hostRequestMemory remembers the last HostRequest of each session, so a
// dialog that stays open keeps a stable serial: the host treats a new serial
// as a new action and would reopen the dialog every frame otherwise.
var hostRequestMemory = struct {
	sync.Mutex
	last map[*Session]string
}{last: make(map[*Session]string)}

// hostRequestSerial returns the serial for request, bumping it when the
// request changed.
func (s *Session) hostRequestSerial(request string) uint32 {
	hostRequestMemory.Lock()
	defer hostRequestMemory.Unlock()
	if last, ok := hostRequestMemory.last[s]; ok && last == request {
		return s.requestSerial
	}
	s.requestSerial++
	hostRequestMemory.last[s] = request
	return s.requestSerial
}

// forgetHostRequest ends the current request so it is reported as new next
// time.
func (s *Session) forgetHostRequest() {
	hostRequestMemory.Lock()
	defer hostRequestMemory.Unlock()
	delete(hostRequestMemory.last, s)
}

// Audio drains the sound state machine's events for the host.
func (s *Session) Audio() []core.AudioEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sys == nil {
		return nil
	}
	events := s.sys.Sound.TakeEvents()
	if len(events) == 0 {
		return nil
	}
	out := make([]core.AudioEvent, 0, len(events))
	for _, event := range events {
		converted := core.AudioEvent{
			Path:    event.Path,
			Volume:  event.Volume,
			Loop:    event.Loop,
			Channel: audioHostChannel(event),
			Group:   audio.ChannelNone,
			Names:   event.Names,
			Frames:  event.Frames,
			StartMS: event.StartMS,
			Paused:  event.Paused,
			Serial:  event.Serial,
			FadeInMS: event.FadeInMS,
			HasLoopRegion: event.LoopEndMS > event.LoopStartMS,
			LoopStartMS: event.LoopStartMS,
			LoopEndMS: event.LoopEndMS,
		}
		switch event.Kind {
		case audio.EventBgmStart:
			converted.Kind = coreAudioBGM
		case audio.EventBgmStop:
			converted.Kind = coreAudioStopBGM
		case audio.EventWavStart:
			converted.Kind = coreAudioSE
			if event.Group == audio.GroupKOE {
				converted.Kind = coreAudioVoice
			}
		case audio.EventWavStop:
			converted.Kind = coreAudioStopSE
			if event.Group == audio.GroupKOE {
				converted.Kind = coreAudioStopVoice
			}
		case audio.EventKoeStart:
			converted.Kind = coreAudioVoice
		case audio.EventKoeStop:
			converted.Kind = coreAudioStopVoice
		case audio.EventMovieStart:
			converted.Kind = coreAudioBGM
		case audio.EventMovieStop:
			converted.Kind = coreAudioStopBGM
		case audio.EventVolume:
			converted.Kind = coreAudioVolume
		case audio.EventFadeOut:
			converted.Kind = coreAudioFadeOut
			converted.Frames = uint32((uint64(event.StartMS)*60 + 999) / 1000)
		case audio.EventPause:
			converted.Kind = coreAudioPause
		case audio.EventResume:
			converted.Kind = coreAudioResume
		case audio.EventLoopMode:
			converted.Kind = coreAudioLoopMode
		default:
			continue
		}
		out = append(out, converted)
	}
	return out
}

// Host channels are global. Keep music and voice separate from PCM slot 0,
// and give one-shot effects independent identities so they can overlap.
func audioHostChannel(event audio.Event) uint32 {
	switch event.Group {
	case audio.GroupMovie:
		return 0x5202
	case audio.GroupBGM:
		return 0x5200
	case audio.GroupKOE:
		return 0x5201
	case audio.GroupWAV:
		return 0x5300 + event.Channel
	default:
		return 0x10000000 | (event.Serial & 0x0fffffff)
	}
}

func (s *Session) NotifyAudioCompleted(file string, voice bool, channel uint32) {
	s.NotifyAudioInstanceCompleted(file, voice, channel, 0)
}

func (s *Session) NotifyAudioInstanceCompleted(file string, voice bool, channel, serial uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sys != nil {
		s.sys.Sound.Complete(file, serial)
	}
}

// The audio kind numbers are the cross-language protocol (see the Dart
// KzAudioKind constants); they are duplicated here because the Go side must
// not import Flutter.
const (
	coreAudioBGM       uint32 = 0
	coreAudioSE        uint32 = 1
	coreAudioVoice     uint32 = 2
	coreAudioStopBGM   uint32 = 3
	coreAudioStopVoice uint32 = 4
	coreAudioStopSE    uint32 = 5
	coreAudioVolume    uint32 = 7
	coreAudioFadeOut   uint32 = 8
	coreAudioPause     uint32 = 10
	coreAudioResume    uint32 = 11
	coreAudioLoopMode  uint32 = 12
)

// assetBytes resolves an asset path against the game's resource kinds. The
// host asks by file name (images for texture baking, audio for streaming).
func (s *Session) assetBytes(path string) []byte {
	if s.sys == nil || s.sys.Resources == nil {
		return nil
	}
	for _, kind := range []format.Kind{
		format.KindImage, format.KindBgm, format.KindWav, format.KindKoe,
		format.KindMovie, format.KindGan, format.KindAnm, format.KindData,
	} {
		if data, ok := s.sys.Resources.Read(kind, path); ok {
			return data
		}
	}
	return nil
}

// AssetSize is the byte length of an asset, 0 when missing.
func (s *Session) AssetSize(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.assetBytes(path))
}

// ReadAsset copies up to n bytes of an asset into the host buffer and
// returns the count written.
func (s *Session) ReadAsset(path string, dst unsafe.Pointer, n int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	data := s.assetBytes(path)
	if dst == nil || n <= 0 || len(data) == 0 {
		return 0
	}
	if n > len(data) {
		n = len(data)
	}
	copy(unsafe.Slice((*byte)(dst), n), data[:n])
	return n
}

// TextList exposes every text element of the archive for translation tools.
func (s *Session) TextList() []core.TextUnit {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.archive == nil {
		return nil
	}
	var out []core.TextUnit
	for _, number := range s.archive.Numbers() {
		scenario, err := s.archive.Scenario(number)
		if err != nil {
			continue
		}
		for index := range scenario.Script.Elements {
			element := &scenario.Script.Elements[index]
			if element.Kind != format.ElementTextout {
				continue
			}
			raw := format.ElementText(element.Raw, scenario.Nls)
			value := strings.TrimSpace(scenario.Nls.Decode(raw))
			if value == "" {
				continue
			}
			out = append(out, core.TextUnit{
				ID:   fmt.Sprintf("%04d:%d", number, index),
				File: fmt.Sprintf("SEEN%04d.TXT", number),
				Text: value,
			})
		}
	}
	return out
}
