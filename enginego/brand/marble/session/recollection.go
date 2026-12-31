package session

import (
	"fmt"
	"image"
	"strings"
	"time"

	"kizuna/enginego/brand/marble/persist"
	"kizuna/enginego/brand/marble/script"
	"kizuna/enginego/brand/marble/stage"
	"kizuna/enginego/core/textcodec"
)

const (
	maxRouteInputs = 500
	maxRoutes      = 10
)

type routeRecord struct {
	Inputs []routeInput
	Title  string
	Start  string
}

type routeInput struct {
	File   string
	Offset int
	Index  int
}

func (s *Session) beginRecording() {
	if s.replay == nil {
		s.routeRecord = &routeRecord{}
	}
	// Native REC clears the two local banks, but not system registers, read
	// flags or cross-playthrough flags. The VM owns those register namespaces.
	s.vm.ResetLocals()
}

func (s *Session) saveRecording() {
	if s.routeRecord == nil || len(s.routeRecord.Inputs) == 0 || s.replay != nil {
		return
	}
	r := *s.routeRecord
	r.Title = strings.TrimSpace(s.caption)
	if r.Title == "" {
		r.Title = fmt.Sprintf("Record Slot %d", len(s.global.Routes)+1)
	}
	s.global.Routes = append(s.global.Routes, r)
	if len(s.global.Routes) > maxRoutes {
		s.global.Routes = s.global.Routes[len(s.global.Routes)-maxRoutes:]
	}
	s.routeRecord = nil
	s.globalDirty = true
}

func (s *Session) recordBranch(index int) {
	if rec := s.routeRecord; rec != nil && s.replay == nil && !s.selection.Title && s.reg("S000") == 0 && len(rec.Inputs) < maxRouteInputs {
		if rec.Start == "" {
			rec.Start = "smain"
		}
		rec.Inputs = append(rec.Inputs, routeInput{File: s.vm.File(), Offset: s.vm.Offset(), Index: index})
	}
}

func (s *Session) openRecollections() error {
	if !s.isImage("SS_KAISO") {
		return fmt.Errorf("marble: missing SS_KAISO recollection artwork")
	}
	s.openPanel(panelRecollection)
	return nil
}

type replayIndex struct {
	Chapter, Title, Script string
	Record                 int
	NativeTarget           string // K_ wrapper, when the original catalogue supplies one
}

func readReplayIndex(data []byte) []replayIndex {
	var out []replayIndex
	chapter := ""
	for _, record := range script.Records(data) {
		line := strings.TrimSpace(record.Text)
		if strings.EqualFold(line, ":end") || strings.EqualFold(line, "*end") {
			break
		}
		if strings.HasPrefix(line, ":") {
			chapter = line[1:]
			continue
		}
		if chapter == "" || strings.EqualFold(chapter, "setting") || line == "" || strings.ContainsRune("*@;", rune(line[0])) {
			continue
		}
		name, scriptText, ok := strings.Cut(line, ",")
		if ok && strings.TrimSpace(scriptText) != "" {
			out = append(out, replayIndex{Chapter: chapter, Title: strings.TrimSpace(name), Script: strings.TrimSpace(scriptText), Record: record.Line - 1})
		}
	}
	return out
}

type replayButton struct {
	Title, Script string
	Inputs        []routeInput
	Sequence      []string
	Area          image.Rectangle
}

func (s *Session) nativeReplayButtons() []replayButton {
	var rows []replayButton
	catalogue := make(map[int32]string, len(s.replayIndex))
	for _, item := range s.replayIndex {
		if item.NativeTarget != "" {
			catalogue[int32(item.Record)] = item.NativeTarget
		}
	}
	for group, words := range s.nativeKaiso.Words {
		var sequence []string
		for _, index := range words {
			if index == 0 {
				break
			}
			target := catalogue[index]
			if target == "" {
				// A file from another edition may contain valid-looking row
				// numbers. Never drop a missing clip and run a partial route.
				sequence = nil
				break
			}
			sequence = append(sequence, target)
		}
		if len(sequence) == 0 {
			continue
		}
		caption := strings.TrimSpace(textcodec.DecodeCP932(s.nativeKaiso.GroupCaption(group)))
		if caption == "" {
			caption = fmt.Sprintf("Record Slot %d", group+1)
		}
		rows = append(rows, replayButton{Title: caption, Sequence: sequence})
	}
	return rows
}

func (s *Session) unlockedRecollections() []replayButton {
	rows := s.nativeReplayButtons()
	for _, route := range s.global.Routes {
		rows = append(rows, replayButton{Title: route.Title, Script: route.Start, Inputs: route.Inputs})
	}
	for _, item := range s.replayIndex {
		file, _, _ := strings.Cut(item.Script, ":")
		if s.global.SceneVisits[strings.ToLower(file)] || persist.HasBit(s.native.Events[:], item.Record) {
			target := item.NativeTarget
			if target == "" {
				target = item.Script
			}
			rows = append(rows, replayButton{Title: item.Title, Script: target})
		}
	}
	return rows
}

const recapPerPage = 28

func (s *Session) recollectionButtons() []replayButton {
	rows := s.unlockedRecollections()
	page := min(max(0, s.ui.page), max(0, len(rows)-1)/recapPerPage)
	rows = rows[min(len(rows), page*recapPerPage):min(len(rows), (page+1)*recapPerPage)]
	for i := range rows {
		x, y := 42+(i%2)*338, 105+(i/2)*27
		rows[i].Area = image.Rect(x, y, x+330, y+25)
	}
	return rows
}

func (s *Session) paintRecollections(f *stage.Frame, pt image.Point) {
	f.Text = nil
	f.Scene.Background("SS_KAISO")
	for _, row := range s.recollectionButtons() {
		c := uint32(paper)
		if pt.In(row.Area) {
			s.piece(f, "SS_KAISO2", row.Area, row.Area.Min)
			c = 0xfff9da69
		}
		addText(f, fit(row.Title, 16, row.Area.Dx()-12), row.Area.Min.X+6, row.Area.Min.Y+18, 16, c)
	}
}

func (s *Session) clickRecollection(pt image.Point) error {
	for _, row := range s.recollectionButtons() {
		if !pt.In(row.Area) {
			continue
		}
		if len(row.Sequence) != 0 {
			return s.beginReplayList(row.Sequence)
		}
		target := row.Script
		if target == "" {
			target = "smain"
		}
		if err := s.beginReplay(target); err != nil {
			return err
		}
		if s.replay != nil {
			s.replay.route = row.Inputs
		}
		return nil
	}
	if pt.Y > 550 {
		switch {
		case pt.X < 160:
			s.scrollRecollection(-1)
		case pt.X < 320:
			s.scrollRecollection(1)
		default:
			s.dismissPanel()
		}
	}
	return nil
}

func (s *Session) scrollRecollection(delta int) {
	maxPage := max(0, len(s.unlockedRecollections())-1) / recapPerPage
	previous := s.ui.page
	s.ui.page = min(maxPage, max(0, previous+delta))
	if s.ui.page != previous {
		s.dirty()
	}
}

// A recorded branch is matched against the script file and its NUL offset,
// not only the UI index. Diverging versions must leave the player in control
// instead of silently driving an unrelated decision.
func (s *Session) recordedChoice() (int, bool) {
	if s.replay == nil || len(s.replay.route) == 0 || s.clock.now < s.replay.routeResume {
		return 0, false
	}
	next := s.replay.route[0]
	if !strings.EqualFold(next.File, s.vm.File()) || next.Offset != s.vm.Offset() {
		return 0, false
	}
	for _, row := range s.selection.Rows {
		if row.Index == next.Index {
			s.replay.route = s.replay.route[1:]
			s.replay.routeResume = s.clock.now + 150*time.Millisecond
			return next.Index, true
		}
	}
	return 0, false
}
