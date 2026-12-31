package session

import (
	"strconv"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/textlayout"
	"kizuna/enginego/core"
)

type logoSlide struct {
	image             *render.Texture
	in, hold, out     uint32
	inColor, outColor [3]int
	skip              bool
}

type startupSequence struct {
	stage   nnnruntime.RuntimeMode
	next    nnnruntime.RuntimeMode
	visited uint64
	logos   []logoSlide
	elapsed uint32
}

func startupMode(value string) nnnruntime.RuntimeMode {
	switch nnnruntime.AsciiLower(value) {
	case "logo", "2":
		return nnnruntime.ModeLogo
	case "opening", "3":
		return nnnruntime.ModeOpening
	case "printmovie", "27":
		return nnnruntime.ModePrintMovie
	default:
		return nnnruntime.ModeTitle
	}
}

// Startup screens are configuration modes, independent of the story VM.
// A visited-mode mask prevents malformed NEXT chains from looping at load time.
func (s *Session) beginStartup() {
	if s.title == nil {
		return
	}
	fields := uiConfig(s.engine.UIConfig("nothing"))
	next := startupMode(textlayout.Value(fields, "nextMode", "logo"))
	s.startup = startupSequence{}
	s.enterStartup(next)
}

func (s *Session) enterStartup(mode nnnruntime.RuntimeMode) {
	for {
		stage := &s.startup
		t := s.title
		if mode == nnnruntime.ModeTitle || stage.visited&(uint64(1)<<uint(mode)) != 0 {
			s.startup = startupSequence{}
			t.image, t.script, t.elapsed = nil, "", 0
			s.prepareTitleEntrance()
			s.configureTitleBackground()
			s.lastComposeValid = false
			s.step = core.StepAwaitTitle
			return
		}
		stage.stage = mode
		stage.visited |= uint64(1) << uint(mode)
		s.lastComposeValid = false
		var key string
		switch mode {
		case nnnruntime.ModeLogo:
			key = "logo"
		case nnnruntime.ModeOpening:
			key = "opening"
		case nnnruntime.ModePrintMovie:
			key = "printmovie"
		}
		config := uiConfig(s.engine.UIConfig(key))
		stage.next = startupMode(textlayout.Value(config, "nextMode", "title"))
		if len(config) == 0 && mode == nnnruntime.ModeLogo {
			stage.next = nnnruntime.ModeOpening
		}
		switch mode {
		case nnnruntime.ModeLogo:
			stage.logos = s.loadLogos(config)
			stage.elapsed = 0
			if len(stage.logos) > 0 {
				t.image = stage.logos[0].image
				t.background.StartUIBackground("", int(mode), false)
				s.step = core.StepContinue
				return
			}
		case nnnruntime.ModeOpening:
			t.image = nil
			t.script = textlayout.Value(config, "backScriptName", "")
			if textlayout.Number(config, "backScriptFlag", 0) != 0 && t.script != "" {
				t.background.StartUIBackground(t.script, int(mode), false)
				t.background.StepUIBackground(game.DefaultInput(), false, 1)
				s.step = core.StepContinue
				return
			}
		case nnnruntime.ModePrintMovie:
			name := textlayout.Value(config, "movieFileName", "")
			if path, ok := s.findMovie(name); ok {
				s.movie.serial++
				s.movie.path, s.movie.active = path, true
				s.step = core.StepAwaitMovie
				return
			}
		}
		mode = stage.next
	}
}

func (s *Session) loadLogos(config map[string]string) []logoSlide {
	n := textlayout.Number
	period := s.engine.FrameMS()
	duration := func(key string, fallback int) uint32 {
		return uint32(textlayout.Clamp(n(config, key, fallback), 0, 10000)) * period
	}
	rgb := func(prefix string, fallback int) [3]int {
		return [3]int{n(config, prefix+"R", fallback), n(config, prefix+"G", fallback), n(config, prefix+"B", fallback)}
	}
	var slides []logoSlide
	for i := 1; i <= textlayout.Clamp(n(config, "logoNumber", 0), 0, 64); i++ {
		suffix := strconv.Itoa(i)
		name := textlayout.Value(config, "filename"+suffix, "")
		if image := s.engine.UITexture(name); image != nil {
			slide := logoSlide{image: image, in: duration("defaultFadeInTime", 0),
				hold: duration("defaultKeepTime", 0), out: duration("defaultFadeOutTime", 0),
				inColor: rgb("defaultFadeInColor", 0), outColor: rgb("defaultFadeOutColor", 0),
				skip: n(config, "defaultSkipOK", 1) != 0}
			if n(config, "useCustomTimeFlag", 0) != 0 {
				slide.in = duration("fadeInTime"+suffix, int(slide.in/period))
				slide.hold = duration("keepTime"+suffix, int(slide.hold/period))
				slide.out = duration("fadeOutTime"+suffix, int(slide.out/period))
			}
			if n(config, "useCustomSkipFlag", 0) != 0 {
				slide.skip = n(config, "skipOK"+suffix, 1) != 0
			}
			slides = append(slides, slide)
		}
	}
	return slides
}

func (s *Session) tickStartup(elapsed uint32, input game.InputState) core.Step {
	stage := &s.startup
	switch stage.stage {
	case nnnruntime.ModeLogo:
		stage.elapsed += elapsed
		for len(stage.logos) > 0 {
			slide := stage.logos[0]
			total := slide.in + slide.hold + slide.out
			if !(input.Advance && slide.skip) && stage.elapsed < total {
				return s.step
			}
			if stage.elapsed >= total {
				stage.elapsed -= total
			} else {
				stage.elapsed = 0
			}
			input.Advance = false
			stage.logos = stage.logos[1:]
			s.lastComposeValid = false
			if len(stage.logos) > 0 {
				s.title.image = stage.logos[0].image
			}
		}
	case nnnruntime.ModeOpening:
		frame := s.title.background.TickUIBackground(input, false, elapsed)
		if !input.Advance && (frame.Wait == game.WaitRunning || frame.Wait == game.WaitDraw || frame.Wait == game.WaitOverlap) {
			return s.step
		}
	}
	s.enterStartup(stage.next)
	return s.step
}

func (s *Session) logoFade() ([3]int, int) {
	if len(s.startup.logos) == 0 {
		return [3]int{}, 0
	}
	slide, elapsed := s.startup.logos[0], s.startup.elapsed
	if elapsed < slide.in {
		return slide.inColor, int((slide.in - elapsed) * 100 / slide.in)
	}
	beginOut := slide.in + slide.hold
	if slide.out != 0 && elapsed >= beginOut {
		return slide.outColor, int(min(elapsed-beginOut, slide.out) * 100 / slide.out)
	}
	return [3]int{}, 0
}

func (s *Session) findMovie(name string) (string, bool) {
	dir := resource.FindDirectory(s.dataRoot, "movie", nil)
	path := resource.FindFile(dir, name, nil)
	return path, movieFileAvailable(path)
}
