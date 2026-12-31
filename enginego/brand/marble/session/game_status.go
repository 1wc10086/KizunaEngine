package session

import (
	"fmt"
	"image"

	"kizuna/enginego/brand/marble/stage"
)

func (s *Session) statusBackground() string {
	switch {
	case s.isImage("ST_BASE") && s.isImage("ST_TODAY"):
		return "ST_BASE"
	case s.isImage("STAT_BASE") && s.isImage("MAP_BASE"):
		return "MAP_BASE"
	}
	return ""
}

func (s *Session) paintGameStatus(f *stage.Frame) {
	base := s.statusBackground()
	if base == "" {
		return
	}
	f.Text = nil
	f.Scene.Background(base)
	if base == "ST_BASE" {
		s.paintTournamentStatus(f)
	} else {
		s.paintConquestStatus(f)
	}
}

func (s *Session) stampStatus(f *stage.Frame, name string, at image.Point, vertical bool) {
	if !vertical {
		s.paintCoveredSheet(f, name, at)
		return
	}
	key := objectTexturePrefix + name
	if _, err := s.render.Image(key); err == nil {
		f.Add(stage.Sprite(key, at.X, at.Y))
	}
}

// Bikyaku's bracket is drawn from the round and result registers. The game's
// day table maps only match days to a result slot. Rest days still move TODAY.
var tournamentRounds = [...]int{1, 2, 0, 3, 4, 0, 5, 6, 0, 7, 0, 8, 9, 0, 0}

func (s *Session) paintTournamentStatus(f *stage.Frame) {
	day := min(len(tournamentRounds), max(1, s.reg("V001")))
	rank := min(4, max(1, s.reg("V100")))
	s.stampStatus(f, fmt.Sprintf("ST_RANK%d", rank), image.Pt(410, 184), true)
	s.stampStatus(f, "ST_TODAY", image.Pt(34+(day-1)/8*368, 374+(day-1)%8*24), true)
	for i, slot := range tournamentRounds[:day-1] {
		if slot == 0 {
			continue
		}
		winner := s.reg(fmt.Sprintf("V%03d", 299+slot))
		if winner >= 1 && winner <= 10 {
			s.stampStatus(f, fmt.Sprintf("ST_WNR%02d", winner), image.Pt(246+i/8*368, 374+i%8*24), true)
		}
	}
	for i := range min(30, max(0, s.reg("V111"))) {
		s.stampStatus(f, "ST_GAGE", image.Pt(318+14*i, 268), true)
	}
}

var conquestWeakness = [...]image.Point{
	{X: 46, Y: 116}, {X: 46, Y: 166}, {X: 46, Y: 249}, {X: 46, Y: 299}, {X: 46, Y: 383}, {X: 46, Y: 433},
	{X: 423, Y: 184}, {X: 423, Y: 234}, {X: 423, Y: 317}, {X: 423, Y: 367}, {X: 423, Y: 451}, {X: 423, Y: 501},
}
var conquestComplete = [...]image.Point{{X: 218, Y: 102}, {X: 187, Y: 259}, {X: 247, Y: 414}, {X: 447, Y: 158}, {X: 514, Y: 313}, {X: 452, Y: 456}}
var conquestTarget = [...]image.Point{{X: 143, Y: 210}, {X: 105, Y: 344}, {X: 167, Y: 478}, {X: 607, Y: 276}, {X: 625, Y: 410}, {X: 605, Y: 544}}

func (s *Session) paintConquestStatus(f *stage.Frame) {
	// These coordinates and flags also drive the underlying route artwork.
	// Drawing on MAP_BASE matches the original status plane before it slides in.
	mark := 1
	switch count := s.reg("V033"); {
	case count >= 12:
		mark = 4
	case count >= 6:
		mark = 3
	case count >= 3:
		mark = 2
	}
	s.piece(f, fmt.Sprintf("STAT_MARK%d", mark), image.Rect(0, 0, 228, 95), image.Pt(572, 22))
	for i, at := range conquestWeakness {
		if s.reg(fmt.Sprintf("F%03d", 30+i)) != 0 {
			s.piece(f, "STAT_WEAK", image.Rectangle{Min: at, Max: at.Add(image.Pt(330, 44))}, at)
		}
	}
	for i, at := range conquestComplete {
		if s.reg(fmt.Sprintf("F%03d", 101+i)) != 0 {
			s.stampStatus(f, "STAT_COMP", at, false)
		}
	}
	if target := s.reg("V032"); target >= 1 && target <= len(conquestTarget) {
		s.stampStatus(f, "STAT_KOURYAKU", conquestTarget[target-1], true)
	}
}
