package session

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	"kizuna/enginego/brand/marble/resource"
	"kizuna/enginego/brand/marble/script"
	"kizuna/enginego/brand/marble/stage"
)

type trainingAction struct {
	Label string
	Code  int
	Gate  int
}

type trainingLevel [6][]trainingAction

type trainingSelection struct {
	Rank, Phase, Group int
	Codes, Seen        [2]int
	Labels             [2]string
}

func parseTournamentTraining(data []byte) (map[int]trainingLevel, error) {
	levels := make(map[int]trainingLevel)
	rank := 0
	for _, record := range script.Records(data) {
		row := strings.TrimSpace(record.Text)
		if row == "" || strings.HasPrefix(row, ";") {
			continue
		}
		if strings.EqualFold(row, ":END") || strings.EqualFold(row, "*end") {
			break
		}
		if section, ok := strings.CutPrefix(row, ":"); ok {
			n, err := integer(section)
			if err != nil || n < 1 || n > 4 {
				return nil, fmt.Errorf("marble: MAPCTRL training section %q", section)
			}
			rank = n
			continue
		}
		f := fields(row)
		if rank == 0 || (len(f) != 3 && len(f) != 4) {
			return nil, fmt.Errorf("marble: invalid MAPCTRL training row %d", record.Line)
		}
		group, ge := integer(f[0])
		code, ce := integer(f[2])
		if ge != nil || ce != nil || group < 1 || group > 5 || code < 1 || f[1] == "" {
			return nil, fmt.Errorf("marble: invalid MAPCTRL training action at row %d", record.Line)
		}
		action := trainingAction{Label: f[1], Code: code}
		if len(f) == 4 && f[3] != "" {
			gate, err := integer(f[3])
			if err != nil || gate < 1 || gate > 999 {
				return nil, fmt.Errorf("marble: invalid MAPCTRL training flag at row %d", record.Line)
			}
			action.Gate = gate
		}
		level := levels[rank]
		if len(level[group]) >= 4 {
			return nil, fmt.Errorf("marble: too many training actions in row %d", record.Line)
		}
		level[group] = append(level[group], action)
		levels[rank] = level
	}
	return levels, nil
}

func (s *Session) openTournamentTraining(args string) error {
	if s.training == nil {
		b, err := s.packs.Read(resource.Script, "MAPCTRL")
		if err != nil {
			return err
		}
		levels, err := parseTournamentTraining(b)
		if err != nil {
			return err
		}
		s.training = levels
	}
	// The original selects the table and the art by V100. The MAP operand
	// gives the initial rank in the authored calls when V100 is unset.
	rank := s.reg("V100")
	if rank == 0 {
		rank, _ = integer(args)
		rank = max(1, rank)
	}
	if _, ok := s.training[rank]; !ok {
		return fmt.Errorf("marble: no MAPCTRL training level %d", rank)
	}
	s.openPanel(panelTournamentTraining)
	s.ui.training.Rank = rank
	return nil
}

var trainingHitCodes = [...]int{0, 1, 2, 3, 4, 0, 5, 0}

func (s *Session) tournamentGroup(pt image.Point) int {
	img, err := s.render.Image("TR_HITMAP")
	if err != nil || !pt.In(img.Bounds()) {
		return 0
	}
	c := color.NRGBAModel.Convert(img.At(pt.X, pt.Y)).(color.NRGBA)
	id := int(c.B>>7) | int(c.R>>7)<<1 | int(c.G>>7)<<2
	group := trainingHitCodes[id]
	if len(s.trainingActions(group)) == 0 {
		return 0
	}
	return group
}

func (s *Session) trainingActions(group int) []trainingAction {
	level := s.training[s.ui.training.Rank]
	var enabled []trainingAction
	for _, action := range level[group] {
		if action.Gate == 0 || s.reg(fmt.Sprintf("F%03d", action.Gate)) != 0 {
			enabled = append(enabled, action)
		}
	}
	return enabled
}

var trainingGroupAt = [...]image.Point{{}, {X: 370, Y: 225}, {X: 52, Y: 117}, {X: 335, Y: 233}, {X: 445, Y: 241}, {X: 59, Y: 293}}
var trainingActionsAt = [...]image.Point{{}, {X: 471, Y: 294}, {X: 119, Y: 314}, {X: 343, Y: 99}, {X: 515, Y: 309}, {X: 67, Y: 342}}
var trainingConfirm = image.Rect(266, 382, 394, 414)
var trainingReturn = image.Rect(407, 382, 535, 414)

func trainingActionRect(group, row int) image.Rectangle {
	at := trainingActionsAt[group].Add(image.Pt(0, 45*row))
	return image.Rectangle{Min: at, Max: at.Add(image.Pt(236, 45))}
}

func (s *Session) clickTournamentTraining(pt image.Point) {
	state := &s.ui.training
	if state.Phase == len(state.Codes) {
		switch {
		case pt.In(trainingConfirm):
			for i, code := range state.Codes {
				s.vm.SetVar(fmt.Sprintf("S%03d", 115+i), script.IntValue(int64(code)))
				s.vm.SetVar(fmt.Sprintf("F%03d", state.Seen[i]), script.IntValue(1))
			}
			s.dismissPanel()
		case pt.In(trainingReturn):
			s.backTournamentTraining()
		}
		return
	}
	if state.Group == 0 {
		state.Group = s.tournamentGroup(pt)
		s.dirty()
		return
	}
	for i, action := range s.trainingActions(state.Group) {
		if !pt.In(trainingActionRect(state.Group, i)) {
			continue
		}
		state.Codes[state.Phase], state.Labels[state.Phase] = action.Code, action.Label
		state.Seen[state.Phase] = 482 + state.Rank*15 + state.Group*3 + i
		state.Phase++
		break
	}
	state.Group = 0
	s.dirty()
}

func (s *Session) backTournamentTraining() {
	state := &s.ui.training
	switch {
	case state.Phase == len(state.Codes):
		*state = trainingSelection{Rank: state.Rank}
	case state.Group != 0:
		state.Group = 0
	case state.Phase == 1:
		state.Phase = 0
	}
	s.dirty()
}

func (s *Session) paintTournamentTraining(f *stage.Frame, pt image.Point) {
	state := s.ui.training
	base := fmt.Sprintf("TR_BASE%dA", state.Rank)
	f.Text = nil
	f.Scene.Background(base)
	s.stampStatus(f, fmt.Sprintf("TR_RANK%d", state.Rank), image.Pt(0, 460), true)
	if state.Phase == len(state.Codes) {
		s.stampStatus(f, "TR_CONFIRM", image.Point{}, true)
		for i, label := range state.Labels {
			centered(f, label, image.Rect(395, 235+i*45, 690, 270+i*45), 24, ink)
		}
		for i, box := range [...]image.Rectangle{trainingConfirm, trainingReturn} {
			name := [...]string{"TR_OK", "TR_RET"}[i]
			if pt.In(box) {
				name += "_OM"
			}
			s.stampStatus(f, name, box.Min, true)
		}
		return
	}
	if state.Phase == 1 {
		s.stampStatus(f, "TR_CHOICE", image.Pt(24, 541), true)
		addText(f, state.Labels[0], 210, 568, 16, ink)
	}
	if state.Group == 0 {
		if group := s.tournamentGroup(pt); group != 0 {
			name := fmt.Sprintf("%s%d:%d", trainingTexturePrefix, state.Rank, group)
			if _, err := s.render.Image(name); err == nil {
				f.Add(stage.Sprite(name, 0, 0))
			}
		}
		return
	}
	s.stampStatus(f, fmt.Sprintf("TR_SEL%d", state.Group), trainingGroupAt[state.Group], true)
	for i, action := range s.trainingActions(state.Group) {
		box := trainingActionRect(state.Group, i)
		name := "TR_SEL"
		color := uint32(ink)
		if pt.In(box) {
			name, color = "TR_SEL_OM", paper
		} else if s.reg(fmt.Sprintf("F%03d", 482+state.Rank*15+state.Group*3+i)) != 0 {
			color = shadow
		}
		s.stampStatus(f, name, box.Min, true)
		addText(f, fit(action.Label, 16, 118), box.Min.X+110, box.Min.Y+23, 16, color)
	}
}

const trainingTexturePrefix = "#marble:training:"

func (s *Session) trainingHighlight(id string) (image.Image, error) {
	level, region, _ := strings.Cut(id, ":")
	colorImage, err := s.render.Image("TR_BASE" + level + "B")
	if err != nil {
		return nil, err
	}
	mask, err := s.render.Image("TR_MASK" + level + region)
	if err != nil {
		return nil, err
	}
	return stage.ActorCoverage(colorImage, mask)
}
