package session

import (
	"fmt"
	"image"
	"strings"

	"kizuna/enginego/brand/marble/resource"
	"kizuna/enginego/brand/marble/script"
	"kizuna/enginego/brand/marble/stage"
)

type treeNode struct {
	Title, Target string
	Register      string
	Group         int
	Result        int
	HasResult     bool
}

// SONIC's loader allocates twelve tables of 500 entries. The older titles
// use fewer, but share END/ALLEND and the indentation of child records.
const maxTreeLevels = 12

func parseTree(data []byte) ([][]treeNode, error) {
	var levels [][]treeNode
	var nodes []treeNode
	parent := -1
	for _, record := range script.Records(data) {
		raw := record.Text
		line := strings.TrimSpace(raw)
		switch strings.ToUpper(line) {
		case "ALLEND", "*END":
			if len(nodes) > 0 {
				levels = append(levels, nodes)
			}
			return levels, nil
		case "END":
			if len(levels) == maxTreeLevels {
				return nil, fmt.Errorf("marble: too many SELTREE levels at row %d", record.Line)
			}
			levels = append(levels, nodes)
			nodes, parent = nil, -1
			continue
		}
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		f := fields(line)
		if len(f) < 2 || len(f) > 3 || len(nodes) >= 500 || len(levels) >= maxTreeLevels {
			return nil, fmt.Errorf("marble: invalid SELTREE row %d", record.Line)
		}
		id, err := integer(f[1])
		if err != nil || id < 0 || id > 9999 {
			return nil, fmt.Errorf("marble: invalid SELTREE register %q", f[1])
		}
		n := treeNode{Title: f[0], Register: fmt.Sprintf("T%04d", id), Group: -1}
		if len(f) == 3 {
			if value, err := integer(f[2]); err == nil {
				n.Result, n.HasResult = value, true
			} else {
				n.Target = f[2]
			}
		}
		indented := strings.HasPrefix(raw, " ") || strings.HasPrefix(raw, "\t")
		switch {
		case indented && parent >= 0:
			n.Group = parent
		case n.Target == "" && !n.HasResult || !indented && n.HasResult:
			// Legacy branches have an empty parent target. SONIC instead
			// returns numeric S115/S116 values for both levels of the tree.
			parent = len(nodes)
			n.Group = parent
		default:
			parent = -1
		}
		nodes = append(nodes, n)
	}
	return nil, fmt.Errorf("marble: missing SELTREE terminator")
}

func (s *Session) openTree(args string) error {
	level, err := integer(args)
	if err != nil {
		return err
	}
	if s.tree == nil {
		data, err := s.packs.Read(resource.Script, "seltree")
		if err != nil {
			return err
		}
		levels, err := parseTree(data)
		if err != nil {
			return err
		}
		s.tree = levels
	}
	if level < 0 || level >= len(s.tree) {
		return fmt.Errorf("marble: invalid SELTREE level %d", level)
	}
	if s.sonicTree() {
		s.vm.SetVar("S115", script.IntValue(0))
		s.vm.SetVar("S116", script.IntValue(0))
	}
	s.openPanel(panelRoute)
	s.ui.page = level
	return nil
}

type treeButton struct {
	Node int
	Area image.Rectangle
	Leaf bool
}

func (s *Session) treeOn(node treeNode) bool {
	return s.reg(node.Register) != 0
}

type treeLayout struct {
	Left, Split, Right int
	Top, Pitch, Height int
	FirstChildPinned   bool
}

func (s *Session) routeLayout() treeLayout {
	switch s.packs.ScriptEdition() {
	case "elf_twin_p", "bikyaku":
		return treeLayout{100, 380, 710, 353, 46, 45, true}
	case "executive":
		return treeLayout{118, 430, 694, 239, 56, 56, true}
	case "kunoichi":
		return treeLayout{227, 491, 703, 72, 41, 41, false}
	default:
		return treeLayout{227, 491, 703, 72, 44, 41, false}
	}
}

func (s *Session) routeButtons() []treeButton {
	if s.sonicTree() {
		return s.sonicTreeButtons()
	}
	nodes := s.tree[s.ui.page]
	layout := s.routeLayout()
	var buttons []treeButton
	y, childY := layout.Top, layout.Top
	for i, n := range nodes {
		if n.Group != i && n.Group >= 0 {
			continue
		}
		// ELF's top-level list draws each parent regardless of its T bit. The
		// script still controls which table is open and supplies its leaves.
		if !layout.FirstChildPinned || s.packs.ScriptEdition() == "executive" {
			if !s.treeOn(n) {
				continue
			}
		}
		buttons = append(buttons, treeButton{i, image.Rect(layout.Left, y, layout.Split, y+layout.Height), false})
		if !layout.FirstChildPinned && i == s.ui.index {
			childY = y
		}
		y += layout.Pitch
	}
	if s.ui.index >= 0 {
		for i, n := range nodes {
			if n.Group != s.ui.index || i == s.ui.index || n.Target == "" {
				continue
			}
			if (!layout.FirstChildPinned || s.packs.ScriptEdition() == "executive") && !s.treeOn(n) {
				continue
			}
			buttons = append(buttons, treeButton{i, image.Rect(layout.Split, childY, layout.Right, childY+layout.Height), true})
			childY += layout.Pitch
		}
	}
	return buttons
}

func (s *Session) clickTree(pt image.Point) error {
	if s.sonicTree() {
		return s.clickSonicTree(pt)
	}
	for _, b := range s.routeButtons() {
		if !pt.In(b.Area) {
			continue
		}
		node := s.tree[s.ui.page][b.Node]
		if node.Target == "" {
			s.ui.index = b.Node
			s.dirty()
			return nil
		}
		if err := s.vm.Call(node.Target); err != nil {
			return err
		}
		s.dismissPanel()
		return nil
	}
	return nil
}

func (s *Session) paintTree(f *stage.Frame, pt image.Point) {
	f.Text = nil
	if s.sonicTree() {
		s.paintSonicTree(f, pt)
		return
	}
	layout := s.routeLayout()
	level := s.ui.page
	if layout.FirstChildPinned {
		if s.isImage("TREE_BASE") {
			s.stampStatus(f, "TREE_BASE", image.Pt(0, 304), true)
		}
		badge := fmt.Sprintf("TREELV%d", level+1)
		if s.isImage(badge) {
			s.stampStatus(f, badge, image.Pt(34, 248), true)
		}
	} else {
		for _, badge := range []string{fmt.Sprintf("TREELV%d", level), fmt.Sprintf("TREELV%d", level+1)} {
			if s.isImage(badge) {
				s.piece(f, badge, image.Rect(0, 0, 144, 158), image.Pt(39, 11))
				break
			}
		}
	}
	firstLeaf := true
	for _, row := range s.routeButtons() {
		name := "TREE1"
		if row.Leaf {
			name = "TREE2"
			if layout.Top == 353 && !firstLeaf {
				name = "TREE3"
			}
			firstLeaf = false
		}
		on := pt.In(row.Area) || !row.Leaf && row.Node == s.ui.index
		if on {
			name += "B"
		} else {
			name += "A"
		}
		if !layout.FirstChildPinned {
			s.piece(f, name, image.Rect(0, 0, row.Area.Dx(), row.Area.Dy()), row.Area.Min)
		} else if s.isImage(name) {
			tileAt := row.Area.Min
			if layout.Top == 353 {
				tileAt.Y--
			}
			s.stampStatus(f, name, tileAt, true)
		} else {
			// Some regional installations ship the route table without its
			// button art. Keep the original hit areas operable in those copies.
			fill := uint32(0xb0181818)
			if on {
				fill = 0xbc344f79
			}
			f.Add(stage.Rect(row.Area.Inset(2), fill))
		}
		centered(f, s.tree[level][row.Node].Title, row.Area, 19, paper)
	}
}
