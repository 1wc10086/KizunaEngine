package session

import (
	"fmt"
	"image"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/dxlib/resource"
	"kizuna/enginego/brand/dxlib/stage"
	"kizuna/enginego/core"
	"kizuna/enginego/core/layers"
)

const radarScenario, radarResult = 800, 801

func (s *Session) openSpecial() error {
	rows, err := s.scriptText("MAPCTRL")
	if err != nil {
		// SORETUMA's MAPCTRL is optional: without it the engine simply
		// leaves the command without a screen (the native handler's load
		// failure only logs). PURE_GODDESS always ships it.
		if s.edition != "pure-goddess" {
			return nil
		}
		return err
	}
	// Both titles share opcode 0x2f but not the screen: PURE_GODDESS opens
	// the town selection board (MAPCTRL rows are event scripts), SORETUMA
	// opens the ネトラレーダー (rows are six-field radar probes).
	if s.edition == "pure-goddess" {
		return s.openBoard(rows)
	}
	selection, _ := s.vm.Var(radarScenario)
	if selection == 0 {
		return nil
	}
	radar, err := stage.ParseRadar(rows)
	if err != nil {
		return err
	}
	if err := radar.Begin(int(selection)); err != nil {
		return err
	}
	s.vm.Assign(radarResult, 0)
	s.setPanel(panelSpecial)
	s.step = core.StepAwaitSelect
	s.panel.special = specialState{radar: radar, nextTick: s.clock.now + effectTick}
	return s.radarCue(radar.Cue())
}

func (s *Session) radarCue(cue string) error {
	return s.mix.play(resource.Sound, cue, channelRadar, cue != stage.RadarBeep0, s.clock.now)
}

func (s *Session) updateSpecial() error {
	st := &s.panel.special
	if st.board != nil || s.clock.now < st.nextTick {
		return nil
	}
	cue := st.radar.Cue()
	ticks := 1 + int((s.clock.now-st.nextTick)/effectTick)
	st.nextTick += time.Duration(ticks) * effectTick
	for tick := 0; tick < min(ticks, 256); tick++ {
		if st.radar.Tick(s.cursor) {
			return s.finishRadar(st.radar.Result())
		}
	}
	if next := st.radar.Cue(); cue != next {
		if err := s.radarCue(next); err != nil {
			return err
		}
	}
	s.dirty()
	return nil
}

func (s *Session) clickSpecial(at image.Point) error {
	st := &s.panel.special
	if st.board != nil {
		return s.clickBoard(st.board, at)
	}
	cue := st.radar.Cue()
	// The radar evaluates the pointer position first (a click at the
	// checkpoint resolves the screen), then a click on the 戻る dial
	// bypasses it. Both outcomes end the screen; the result word tells the
	// script's 0x2f branch which one happened.
	if st.radar.Tick(at) {
		return s.finishRadar(st.radar.Result())
	}
	result, _ := st.radar.Click(true)
	if result == stage.RadarBypass {
		return s.finishRadar(result)
	}
	if next := st.radar.Cue(); cue != next {
		if err := s.radarCue(next); err != nil {
			return err
		}
	}
	s.dirty()
	return nil
}

func (s *Session) finishRadar(result stage.RadarResult) error {
	s.vm.Assign(radarResult, int32(result))
	s.mix.stop(channelRadar)
	s.closePanel()
	return nil
}

func (s *Session) cancelSpecial() error {
	if s.panel.special.board != nil {
		return s.leaveBoard()
	}
	return s.finishRadar(stage.RadarBypass)
}

// boardRestBit is C25, the map board's「休憩する」 flag. SMP tests it right after
// 0x2f: when set, the day's action is spent resting and the script plays the
// "今日は出歩かないで部屋に篭ることにした" line instead of an event.
const boardRestBit = 0x9c40 + 25

// leaveBoard spends the action without an event. The script is suspended at
// 0x2f while the board is up, so leaving must write the same flag the native
// screen writes and then resume. Without it a board with no selectable icons
// (every event already seen) had no exit and the scenario stalled forever.
func (s *Session) leaveBoard() error {
	if s.vm != nil {
		s.vm.SetVar(boardRestBit, 1)
	}
	s.closePanel()
	return nil
}

func (s *Session) paintSpecial(f *layers.Frame) {
	st := &s.panel.special
	f.Scene.Background("")
	f.Text = f.Text[:0]
	if st.board != nil {
		s.paintBoard(f, st.board)
		return
	}
	st.radar.Paint(f)
	if alpha := st.radar.FlashAlpha(); alpha > 0 {
		f.Add(layers.Rect(image.Rectangle{Max: s.cfg.Size}, uint32(alpha)<<24|0xffffff))
	}
}

// The four groups and two auxiliary markers share the original MAP_COLOR
// surface. Its pixels, rather than the icon bounding boxes, pick a marker.
type boardState struct {
	spots []boardSpot
	mask  image.Image
}

type boardSpot struct {
	at       image.Point
	color    uint32
	icon     int
	scenario string
}

var boardMarks = [...]struct {
	x, y int
	rgb  uint32
}{
	{283, 312, 0xff0000}, {350, 245, 0xdd0000}, {417, 312, 0xbb0000}, {484, 245, 0x990000}, {551, 312, 0x770000}, {617, 245, 0x550000},
	{626, 102, 0x00ff00}, {693, 169, 0x00dd00}, {760, 102, 0x00bb00}, {827, 169, 0x009900}, {894, 102, 0x007700}, {961, 169, 0x005500},
	{353, 545, 0x0000ff}, {420, 478, 0x0000dd}, {487, 545, 0x0000bb}, {554, 478, 0x000099}, {621, 545, 0x000077}, {688, 478, 0x000055},
	{818, 545, 0xff00ff}, {885, 478, 0xdd00dd}, {952, 545, 0xbb00bb}, {1019, 478, 0x990099}, {1086, 545, 0x770077}, {1153, 478, 0x550055},
	{693, 25, 0xffff00}, {827, 25, 0xdddc00},
}

func (s *Session) openBoard(rows []string) error {
	mask, err := s.gfx.Image("MAP_COLOR")
	if err != nil {
		return err
	}
	board := &boardState{mask: mask}
	var counts [6]int
	for _, row := range rows {
		fields := strings.Split(row, ",")
		if len(fields) != 4 {
			continue
		}
		id, e1 := strconv.Atoi(strings.TrimSpace(fields[0]))
		group, e2 := strconv.Atoi(strings.TrimSpace(fields[1]))
		icon, e3 := strconv.Atoi(strings.TrimSpace(fields[2]))
		if e1 != nil || e2 != nil || e3 != nil || id < 1 || group < 1 || group > len(counts) || icon < 1 || icon > 9 {
			continue
		}
		// An event already played is skipped, and each group can hold at
		// most six icons (groups 5/6 only one each). ID 40000+id is the
		// "event seen" flag the map scripts themselves set.
		seen, _ := s.vm.Var(40000 + id)
		if seen != 0 || counts[group-1] == 6 || group > 4 && counts[group-1] != 0 {
			continue
		}
		i := (group-1)*6 + counts[group-1]
		if group > 4 {
			i = 24 + group - 5
		}
		counts[group-1]++
		spot := boardMarks[i]
		board.spots = append(board.spots, boardSpot{at: image.Pt(spot.x, spot.y), color: spot.rgb,
			icon: icon, scenario: strings.TrimSpace(fields[3])})
	}
	if len(board.spots) == 0 {
		return nil
	}
	s.setPanel(panelSpecial)
	s.step = core.StepAwaitSelect
	s.panel.special = specialState{board: board}
	return nil
}

func (b *boardState) hit(at image.Point) int {
	if !at.In(b.mask.Bounds()) {
		return -1
	}
	r, g, bl, _ := b.mask.At(at.X, at.Y).RGBA()
	rgb := r>>8<<16 | g>>8<<8 | bl>>8
	for i, spot := range b.spots {
		if spot.color == rgb {
			return i
		}
	}
	return -1
}

func (s *Session) clickBoard(b *boardState, at image.Point) error {
	i := b.hit(at)
	if i < 0 {
		return nil
	}
	// The icon mark is a map *event*, not a scenario: MAPCTRL's fourth field
	// names the event script. The event runs as a normal call inside SMP's
	// own flow, so the map screen closes first and the scenario continues
	// from the instruction after the call.
	spot := b.spots[i]
	s.closePanel()
	return s.vm.Call(spot.scenario)
}

// paintBoard draws the town selection sheet. MAP_BASE1 carries the town and
// its four place labels; the character icons are the only interactive parts.
func (s *Session) paintBoard(f *layers.Frame, b *boardState) {
	// MAP_BASE1 is the town sheet with the four place labels; the icons are
	// overlaid at the marks that MAP_COLOR encodes. The native blit centres
	// each MPI sprite on its mark, and the hover variant is MPI<icon>2.
	f.Scene.Background("MAP_BASE1")
	f.Text = f.Text[:0]
	hover := b.hit(s.cursor)
	for i, spot := range b.spots {
		variant := 1
		if i == hover {
			variant = 2
		}
		icon := fmt.Sprintf("MPI%02d%d", spot.icon, variant)
		if wh, ok := s.assetDimensions(icon); ok {
			f.Add(layers.Sprite(icon, spot.at.X-wh.X/2, spot.at.Y-wh.Y/2))
			continue
		}
		// Missing hover art: keep the normal icon rather than a hole.
		icon = fmt.Sprintf("MPI%02d1", spot.icon)
		if wh, ok := s.assetDimensions(icon); ok {
			f.Add(layers.Sprite(icon, spot.at.X-wh.X/2, spot.at.Y-wh.Y/2))
		}
	}
}

func (s *Session) showInterlude(visible bool) {
	s.visual.interlude = visible
	s.dirty()
}

// setOverlayPosition implements opcode 0x3d. Native handler 0x41368e reads the
// slot index (entry stride 16 bytes in the 0x6d8d2c table) and then two u16
// *variable ids*, not raw coordinates: each is resolved through the getter at
// 0x413b64 and stored as the entry's x and y. The compiler encodes small
// literals as ids >= 0xd73c, whose getter returns id-0xd73c, so the shipped
// scripts carry e.g. 0xda4c/0xd7e5 for x=784, y=169 (SKDT line 39).
func (s *Session) setOverlayPosition(args []byte) error {
	if len(args) != 5 || int(args[0]) >= len(s.visual.overlayAt) {
		return fmt.Errorf("dxlib: malformed graphic overlay position")
	}
	x, _ := words(args, 1)
	y, _ := words(args, 3)
	px, err := s.vm.VarNumber(x)
	if err != nil {
		return fmt.Errorf("dxlib: overlay x id %d: %w", x, err)
	}
	py, err := s.vm.VarNumber(y)
	if err != nil {
		return fmt.Errorf("dxlib: overlay y id %d: %w", y, err)
	}
	s.visual.overlayAt[args[0]] = image.Pt(int(px), int(py))
	s.dirty()
	return nil
}
