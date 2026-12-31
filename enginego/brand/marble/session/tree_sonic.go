package session

import (
	"fmt"
	"image"

	"kizuna/enginego/brand/marble/script"
	"kizuna/enginego/brand/marble/stage"
)

var (
	sonicTreeReturn = image.Rect(616, 552, 760, 580)
	sonicTreeYes    = image.Rect(239, 361, 383, 401)
	sonicTreeNo     = image.Rect(422, 361, 566, 401)
)

func (s *Session) sonicTree() bool { return s.isImage("TREE_BASE1") && s.isImage("TR_PLATE1") }

func (s *Session) sonicTreeButtons() []treeButton {
	nodes := s.tree[s.ui.page]
	var rows []treeButton
	left, right := 0, 0
	for i, node := range nodes {
		if !s.treeOn(node) {
			continue
		}
		switch {
		case node.Group == i || node.Group < 0:
			if left < 13 {
				y := 131 + left*38
				rows = append(rows, treeButton{i, image.Rect(84, y, 364, y+32), false})
				left++
			}
		case s.ui.index >= 0 && node.Group == s.ui.index:
			if right < 13 {
				y := 131 + right*38
				rows = append(rows, treeButton{i, image.Rect(440, y, 720, y+32), true})
				right++
			}
		}
	}
	return rows
}

func (s *Session) cancelTree() {
	if s.sonicTree() {
		// S115/S116 are outputs, not persistent choices from the previous day.
		s.vm.SetVar("S115", script.IntValue(0))
		s.vm.SetVar("S116", script.IntValue(0))
	}
	s.dismissPanel()
}

func (s *Session) clickSonicTree(pt image.Point) error {
	nodes := s.tree[s.ui.page]
	if selected := s.ui.variant - 1; selected >= 0 && selected < len(nodes) {
		switch {
		case pt.In(sonicTreeYes):
			node := nodes[selected]
			if node.HasResult {
				group := nodes[s.ui.index]
				s.vm.SetVar("S115", script.IntValue(int64(group.Result)))
				s.vm.SetVar("S116", script.IntValue(int64(node.Result)))
			} else if node.Target != "" {
				if err := s.vm.Call(node.Target); err != nil {
					return err
				}
			}
			s.dismissPanel()
		case pt.In(sonicTreeNo):
			s.ui.index, s.ui.variant = -1, 0
			s.dirty()
		}
		return nil
	}
	if pt.In(sonicTreeReturn) {
		s.cancelTree()
		return nil
	}
	for _, row := range s.sonicTreeButtons() {
		if !pt.In(row.Area) {
			continue
		}
		if row.Leaf {
			s.ui.variant = row.Node + 1
		} else {
			s.ui.index = row.Node
		}
		s.dirty()
		break
	}
	return nil
}

func (s *Session) paintSonicTree(f *stage.Frame, pt image.Point) {
	// These rectangles are the original plate and modal coordinates, not a
	// scaled Flutter list. The second half of each sheet is coverage.
	s.paintCoveredSheet(f, "TREE_BASE1", image.Point{})
	s.paintCoveredSheet(f, fmt.Sprintf("TRLVL%d", s.ui.page), image.Pt(50, 54))
	if s.ui.index >= 0 {
		s.paintCoveredSheet(f, "TREE_BASE2", image.Point{})
		s.paintCoveredSheet(f, fmt.Sprintf("TRLVL%d", s.ui.page), image.Pt(50, 54))
	}
	isConfirming := s.ui.variant > 0
	for _, row := range s.sonicTreeButtons() {
		name := "TR_PLATE1"
		if row.Node == s.ui.index || !isConfirming && pt.In(row.Area) {
			name = "TR_PLATE2"
		}
		s.paintCoveredSheet(f, name, row.Area.Min)
		centered(f, s.tree[s.ui.page][row.Node].Title, row.Area, 16, paper)
	}
	if !isConfirming {
		name := "TR_RET1"
		if pt.In(sonicTreeReturn) {
			name = "TR_RET2"
		}
		s.paintCoveredSheet(f, name, sonicTreeReturn.Min)
		return
	}
	s.paintCoveredSheet(f, "TR_CF_BASE", image.Pt(196, 157))
	for i, n := range [...]int{s.ui.index, s.ui.variant - 1} {
		y := 202 + i*66
		s.paintCoveredSheet(f, "TR_PLATE2", image.Pt(260, y))
		centered(f, s.tree[s.ui.page][n].Title, image.Rect(260, y, 540, y+32), 16, paper)
	}
	yes, no := "TR_CF_Y1", "TR_CF_N1"
	if pt.In(sonicTreeYes) {
		yes = "TR_CF_Y2"
	}
	if pt.In(sonicTreeNo) {
		no = "TR_CF_N2"
	}
	s.paintCoveredSheet(f, yes, sonicTreeYes.Min)
	s.paintCoveredSheet(f, no, sonicTreeNo.Min)
}

func (s *Session) paintCoveredSheet(f *stage.Frame, name string, at image.Point) {
	key := "#marble:coverage:" + name
	if s.generated[key] == nil {
		img, err := s.render.Image(name)
		if err != nil {
			return
		}
		b := img.Bounds()
		if b.Dx() < 2 || b.Dx()%2 != 0 {
			return
		}
		texture, err := sheetCoverage(img, b.Dx()/2, b.Dy(), 0)
		if err != nil {
			return
		}
		s.generated[key] = texture
	}
	f.Add(stage.Sprite(key, at.X, at.Y))
}
