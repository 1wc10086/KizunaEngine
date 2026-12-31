package session

import (
	"slices"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	rt "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/core"
)

type statusOverlay struct {
	model *originalModal
	last  game.ScriptModal
}

func (s *Session) syncStatusOverlays(mode rt.RuntimeMode, preferStory bool) {
	if !s.engine.HasStatusOverlays() {
		return
	}
	states := s.engine.StatusOverlays(mode, preferStory)
	var layers [2]*statusOverlay
	active := layers[:0]
	for _, state := range states {
		index := 0
		if state.Mode == rt.ModePrintParty {
			index = 1
		}
		o := s.statusViews[index]
		if o == nil {
			f := s.uiFields(rt.SystemModeName(state.Mode))
			p := &gamePanel{mode: state.Mode, config: f}
			o = &statusOverlay{model: &originalModal{s: s, p: p, f: f, images: make(map[string]*render.Texture)}}
			s.statusViews[index] = o
		}
		if o.last.Mode != state.Mode || o.last.Group != state.Group || !slices.Equal(o.last.Rows, state.Rows) {
			o.last = state
			o.model.reset()
			o.model.renderStatus(state, true)
			s.statusRevision++
		}
		active = append(active, o)
	}
	if !slices.Equal(active, s.statusActive) {
		s.statusActive = append(s.statusActive[:0], active...)
		s.statusRevision++
	}
}

func (s *Session) statusOverlayAnimating() bool {
	for _, o := range s.statusActive {
		if o.model.p.animate {
			return true
		}
	}
	return false
}

func (s *Session) paintStatusOverlays(out *render.Surface) {
	for _, o := range s.statusActive {
		p := o.model.p
		p.age = uint32(s.visualMS)
		if p.custom != nil {
			p.custom(out)
		}
	}
}

func (s *Session) appendStatusRuns(runs []core.TextRun) []core.TextRun {
	if len(s.statusActive) == 0 || s.startup.stage != 0 {
		return runs
	}
	out := append(s.statusText[:0], runs...)
	for _, o := range s.statusActive {
		out = append(out, o.model.p.runs...)
	}
	s.statusText = out
	return out
}
