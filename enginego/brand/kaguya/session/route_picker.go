package session

import (
	"strconv"
	"time"

	"kizuna/enginego/brand/kaguya/vm"
	"kizuna/enginego/core"
)

const (
	programChooser = 14
	programCounter = 23
	dietStatsVar   = 58
	routeStateVar  = 78
	eventTypeVar   = 81
)

type routePicker struct {
	screen    menuScreen
	character int
	program int32
	hint      bool
	result    trainingResult
}

func (p routePicker) active() bool {
	return p.screen == menuDiet || p.screen == menuSpring || p.screen == menuEdition
}

type trainingResult struct {
	start                    time.Time
	kind                     int
	weight, stress           int32
	weightAfter, stressAfter int32
	gain                     trainingGain
	heardWeight, heardStress int32
}

func (r trainingResult) counts(now time.Time) (int32, int32) {
	elapsed := int32(now.Sub(r.start) / tickTime(1))
	loss := r.weight - r.weightAfter
	weight := min(loss, max(0, elapsed-60)/4)
	stress := min(r.stressAfter-r.stress, max(0, elapsed-80-loss*4)/10)
	return weight, stress
}

func (r trainingResult) ticks() int64 {
	loss, stress := r.weight-r.weightAfter, r.stressAfter-r.stress
	return 100 + int64(loss)*4 + int64(stress)*10
}

type trainingGain struct {
	weight, stress, intimacy, dependency int32
}

// Start.exe 0x608c40 stores one record for each character, type of
// training, and training level, in that order.
var originalTraining = [3][3][3]trainingGain{
	{
		{{1, 1, 0, 0}, {1, 1, 0, 0}, {1, 1, 0, 0}},
		{{1, 1, 3, 0}, {2, 2, 4, 0}, {2, 2, 5, 0}},
		{{2, 2, 0, 3}, {2, 3, 0, 4}, {4, 4, 0, 5}},
	},
	{
		{{1, 1, 0, 0}, {2, 1, 0, 0}, {2, 1, 0, 0}},
		{{1, 1, 2, 0}, {2, 2, 4, 0}, {3, 2, 5, 0}},
		{{2, 2, 0, 2}, {2, 2, 0, 4}, {4, 4, 0, 5}},
	},
	{
		{{1, 1, 0, 0}, {1, 1, 0, 0}, {2, 1, 0, 0}},
		{{1, 1, 3, 0}, {2, 2, 4, 0}, {3, 3, 5, 0}},
		{{2, 2, 0, 3}, {3, 3, 0, 4}, {5, 4, 0, 5}},
	},
}

func dietStats(character int) int32 {
	return dietStatsVar + int32(character)*6
}

func (s *Session) routeCanDepart() bool {
	vars := s.machine.Variables()
	for i := range originalTraining {
		base := dietStats(i)
		if vars.Get(routeStateVar+int32(i)) == 100 &&
			vars.Get(base) == 0 && (vars.Get(base+4) >= 50 || vars.Get(base+5) >= 50) {
			return true
		}
	}
	return false
}

func (h host) ProgramWait(sub int32) vm.Suspend {
	s := h.Session
	if sub == 2 && s.shortTitle && s.openShortMap() {
		return vm.Yield
	}
	if s.camoUI {
		switch sub {
		case 0:
			return s.startCamoEnding()
		case programChooser:
			s.awaitingText = false
			s.setMenu(menuCamoCharacter)
			return vm.Yield
		case camoMapProgram:
			s.normalizeFamilyDate()
			s.awaitingText = false
			s.messageStarted = time.Now()
			s.setMenu(menuCamoMap)
			s.camoPlayTrack(2) // The original map page registers BGM03.
			return vm.Yield
		}
	}
	if s.editionProgram(sub) {
		if s.edition == spiritPicker && sub != programChooser {
			s.messageStarted = time.Now()
		}
		s.awaitingText = false
		s.routePicker = routePicker{screen: menuEdition, character: -1, program: sub}
		s.setMenu(menuEdition)
		return vm.Yield
	}
	if sub == 0 && s.edition != noPicker {
		return s.startCamoEnding()
	}
	if s.edition == wardPicker && sub == programCounter {
		return s.applyWardCounter()
	}
	if !s.routeGame {
		return vm.Continue
	}
	switch sub {
	case programChooser:
		var screen menuScreen
		switch s.machine.Variables().Get(13) {
		case 0:
			screen = menuDiet
		case 1:
			screen = menuSpring
		default:
			return vm.Continue
		}
		s.awaitingText = false
		s.routePicker = routePicker{screen: screen}
		s.setMenu(screen)
		return vm.Yield
	case programCounter:
		return s.applyRouteCounter()
	}
	return vm.Continue
}

func (s *Session) activateRoute(group, value string) (core.Step, error) {
	picker := &s.routePicker
	index, _ := strconv.Atoi(value)
	switch group {
	case "route-person":
		picker.character = index
		s.invalidate()
	case "route-train":
		vars := s.machine.Variables()
		base := dietStats(picker.character)
		level := int(vars.Get(base + 2))
		gain := originalTraining[picker.character][index][level]
		weight, stress := vars.Get(base), vars.Get(base+1)
		picker.result = trainingResult{
			start: time.Now(), kind: index, weight: weight, stress: stress,
			weightAfter: max(0, weight-gain.weight), stressAfter: min(4, stress+gain.stress),
			gain: gain,
		}
		if s.vrmSkip {
			return s.finishTraining()
		}
		s.waitUntil = picker.result.start.Add(tickTime(picker.result.ticks()))
		s.step = core.StepWait
		s.invalidate()
	case "route-result":
		now := time.Now()
		hold := tickTime(20)
		if now.Add(hold).Before(s.waitUntil) {
			picker.result.start = now.Add(hold - tickTime(picker.result.ticks()))
			s.waitUntil = now.Add(hold)
			s.invalidate()
			return s.step, nil
		}
		return s.finishTraining()
	case "route-special":
		return s.finishRoutePicker(int32(picker.character), 3)
	case "route-depart":
		return s.finishRoutePicker(-1, 4)
	case "route-spring":
		return s.finishRoutePicker(int32(index), 1)
	}
	return s.step, nil
}

func (s *Session) finishTraining() (core.Step, error) {
	picker := &s.routePicker
	result := picker.result
	vars := s.machine.Variables()
	base := dietStats(picker.character)
	vars.Set(base, result.weightAfter)
	vars.Set(base+1, result.stressAfter)
	vars.Set(base+4, min(100, vars.Get(base+4)+result.gain.intimacy))
	vars.Set(base+5, min(100, vars.Get(base+5)+result.gain.dependency))
	return s.finishRoutePicker(int32(picker.character), int32(result.kind))
}

func (s *Session) finishRoutePicker(character, param int32) (core.Step, error) {
	s.setProgResult(character)
	s.machine.Variables().Set(13, param)
	s.routePicker = routePicker{}
	s.waitUntil = time.Time{}
	s.screen, s.menuHover, s.vrmPressed = menuNone, "", ""
	s.invalidate()
	return s.run(4096)
}

type routeStatEffect struct {
	gains                [3]wardGain
	gainCount            int
	start, end           time.Time
	kind                 int32
	from, to             int32
	lead, interval, hold time.Duration
	levelUp              bool
	heardSteps           int32
	heardLevel           bool
}

func (e routeStatEffect) active(now time.Time) bool { return now.Before(e.end) }

func (e routeStatEffect) count(now time.Time) int32 {
	difference := max(e.from-e.to, e.to-e.from)
	return min(difference, int32(max(0, now.Sub(e.start)-e.lead)/e.interval))
}

func (e routeStatEffect) showingLevel(now time.Time) bool {
	difference := max(e.from-e.to, e.to-e.from)
	return e.levelUp && now.Sub(e.start) >= e.lead+e.interval*time.Duration(difference)+e.hold
}

// Poll sound on the audio drain clock. Rendering save thumbnails or repeated
// frames cannot enqueue duplicate cues, and the host owns playback.
func (s *Session) updateRouteCues(now time.Time) {
	result := &s.routePicker.result
	if s.screen == menuDiet && !result.start.IsZero() {
		weight, stress := result.counts(now)
		if weight > result.heardWeight {
			result.heardWeight = weight
			s.audioEvents = append(s.audioEvents, s.audio.seEvent(s.routeHeartCue, 13))
		}
		if stress > result.heardStress {
			result.heardStress = stress
			s.audioEvents = append(s.audioEvents, s.audio.seEvent(s.routePointCue, 13))
		}
	}
	effect := &s.routeStat
	if !effect.active(now) {
		return
	}
	steps := effect.count(now)
	if steps > effect.heardSteps {
		effect.heardSteps = steps
		cue := s.routeHeartCue
		if effect.kind == 2 {
			cue = s.routeWeightCue
		}
		s.audioEvents = append(s.audioEvents, s.audio.seEvent(cue, 13))
	}
	if !effect.heardLevel && effect.showingLevel(now) {
		effect.heardLevel = true
		s.audioEvents = append(s.audioEvents, s.audio.seEvent(s.routeLevelCue, 13))
	}
}

func (s *Session) applyRouteCounter() vm.Suspend {
	vars := s.machine.Variables()
	var from, to, kind int32
	levelUp := false
	switch vars.Get(13) {
	case 0:
		from = vars.Get(15)
		to = min(100, from+vars.Get(16))
		kind = vars.Get(14)
		vars.Set(15, to)
	case 1:
		from = vars.Get(14)
		to = max(0, from-vars.Get(15))
		kind = 2
		levelUp = vars.Get(16) != 0
		vars.Set(14, to)
	default:
		return vm.Continue
	}
	if s.vrmSkip || from == to && !levelUp {
		return vm.Continue
	}
	// Original dialog uses prog_param04/05/06 for the lead-in, per-digit
	// interval and final hold. Weight events may have a second level-up panel.
	lead := tickTime(int64(min(3600, max(0, vars.Get(17)))))
	interval := tickTime(int64(min(3600, max(1, vars.Get(18)))))
	hold := tickTime(int64(min(3600, max(1, vars.Get(19)))))
	duration := lead + interval*time.Duration(max(to-from, from-to)) + hold
	if levelUp {
		duration += max(time.Second, hold)
	}
	now := time.Now()
	s.waitUntil = now.Add(duration)
	s.routeStat = routeStatEffect{
		start: now, end: s.waitUntil, kind: kind, from: from, to: to,
		lead: lead, interval: interval, hold: hold, levelUp: levelUp,
	}
	s.invalidate()
	return vm.Yield
}
