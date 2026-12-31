package stage

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"strings"

	"kizuna/enginego/core/textcodec"
)

// Config is the fixed 0x800-byte _CONFIG.MED startup record, not the compiled
// _CONFIG script sometimes shipped with the game. The latter contains older
// source defaults and can even name a different title.
type Config struct {
	Title, GameID, Publisher    string
	DefaultName, DefaultSurname string
	Size                        image.Point
	TextMode                    byte
	FontSize                    int
	DefaultOpacity              byte
	DefaultVolumes              [5]byte
	Message, Backlog            TextLayout
	NamePlate, NameText         image.Point
	NameInWindow                bool
	QuickRelative               bool
	QuickButtons                [16]image.Point
	Waiting                     WaitLayout
	Slots                       SlotLayout
	Options                     [100]image.Rectangle
}

type SlotLayout struct {
	Thumbnail, TextInset       image.Point
	Capture                    image.Point
	CardsAt, CardStep          image.Point
	PageSize, PagesAt, PageGap image.Point
	Close, Delete              image.Rectangle
}

func (s SlotLayout) Card(index int) image.Rectangle {
	base := s.CardsAt.Add(image.Pt((index%2)*s.CardStep.X, (index/2)*s.CardStep.Y))
	return image.Rectangle{Min: base, Max: base.Add(s.Thumbnail)}
}

func (s SlotLayout) Page(index int) image.Rectangle {
	base := s.PagesAt.Add(s.PageGap.Mul(index))
	return image.Rectangle{Min: base, Max: base.Add(s.PageSize)}
}

type TextLayout struct {
	Box, Area     image.Rectangle
	Pitch         image.Point
	Columns, Rows int
}

type WaitLayout struct {
	Offset       image.Point
	Frames, Tick int
}

// readOptionGroups rebuilds the settings hit table from the shipped _CONFIG
// record. Slot indices are the ones session.settingsSelected/slider use:
//
//	0..2      screen mode (windowed / fullscreen 16:9 / fullscreen 4:3)
//	3..4      message speed     5..6   graphics effects
//	7..8      stop voice on click  9..10  memory use
//	11..13    skip unread        14..18 right-click assignment
//	19..22    BGM/voice/SE/loop-SE mute boxes
//	23..27    the five volume sliders
//	28        voice test          29    window opacity   32  auto speed
//	33..37    SEH1..SEH5 effect-sound switches
//	38..44    C01..C07 heroine voice switches
//	45..56    射精選択肢 presets (4 rows of 3)
//	57..59    OK / cancel / default pills
//
// A record that is not a real on-screen rectangle is dropped (zero rectangle)
// rather than handed to the renderer: a bad crop makes the whole composite fail,
// which the player sees as the panel freezing.
func readOptionGroups(data []byte, size image.Point) [100]image.Rectangle {
	var out [100]image.Rectangle
	rec := func(at int) image.Rectangle {
		if at < 0 || at+8 > len(data) {
			return image.Rectangle{}
		}
		word := func(o int) int { return int(int16(binary.LittleEndian.Uint16(data[o:]))) }
		r := image.Rect(word(at), word(at+2), word(at+4), word(at+6))
		if !validOptionRect(r, size) {
			return image.Rectangle{}
		}
		return r
	}
	// Main column: 33 eight-byte rectangles in one dense table from 0x2f8 to
	// 0x3ff (33*8 bytes, ending exactly where the label stream starts).
	// Verified against the shipped record: 3 buttons at y=160, 2 at y=232,
	// 2 at y=304, 3 at y=376, 2 at y=448, 2 at y=520, the 3+2 right-column
	// buttons at y=158/193, the 4 mute boxes at y=387..477, the 5 volume
	// sliders, the voice-test button at (490,511), the opacity slider at
	// (550,264) and the auto-speed slider at (550,300). That order matches the
	// manual's list exactly.
	const mainOptions = 33
	for i := 0; i < mainOptions; i++ {
		out[i] = rec(0x2f8 + 8*i)
	}
	// Sound/voice toggles: twelve entries of {4-byte ASCII label, 8-byte rect}
	// from 0x400. The labels are part of the record, not decoration: SEH1..SEH5
	// are the five effect-sound switches and C01..C07 the seven heroine voice
	// switches. A dedicated 12-byte stride is required because the label shifts
	// every second entry; a dense rect read skipped 0x41c and 0x454 and silently
	// disabled two controls.
	for i := 0; i < 12; i++ {
		out[mainOptions+i] = rec(0x400 + 12*(i+1))
	}
	// Preset grid (射精選択肢): 3 columns x 4 rows of 84x29 cells at x=796/886/
	// 976 and y=396/446/496/546. The record stores those cells as corner pairs
	// interleaved with row headers (e.g. (796,446)-(880,475) appears verbatim
	// at 0x4e2), which a fixed rect stride cannot follow; the coordinates above
	// are the ones those pairs actually contain.
	for r := 0; r < 4; r++ {
		for c := 0; c < 3; c++ {
			cell := image.Rect(796+90*c, 396+50*r, 796+90*c+84, 396+50*r+29)
			if cell.Max.X <= size.X && cell.Max.Y <= size.Y {
				out[mainOptions+12+r*3+c] = cell
			}
		}
	}
	// Footer pills: OK / cancel / default, three 61x61 buttons at y=592.
	for i := 0; i < 3; i++ {
		out[mainOptions+24+i] = rec(0x580 + 8*i)
	}
	return out
}

// validOptionRect reports whether r is a usable on-screen hit zone. The
// _CONFIG tables contain zeroed and partly scrambled records; a rectangle
// outside the canvas would make the renderer fail on the first composite
// instead of merely skipping a control.
func validOptionRect(r image.Rectangle, size image.Point) bool {
	if r.Empty() || r.Min.X < 0 || r.Min.Y < 0 {
		return false
	}
	if r.Max.X > size.X || r.Max.Y > size.Y {
		return false
	}
	return r.Dx() >= 4 && r.Dy() >= 4
}

func ParseConfig(data []byte) (Config, error) {
	if len(data) != 0x800 {
		return Config{}, fmt.Errorf("dxlib: _CONFIG.MED has %d bytes, want 2048", len(data))
	}
	stringAt := func(at, n int) string {
		return textcodec.DecodeCP932(bytes.TrimRight(data[at:at+n], "\x00"))
	}
	word := func(at int) int { return int(int16(binary.LittleEndian.Uint16(data[at:]))) }
	point := func(at int) image.Point { return image.Pt(word(at), word(at+2)) }
	textLayout := func(at int) TextLayout {
		// The last two words locate the text surface within the message art.
		// Its dimensions come first, immediately after the window origin.
		origin, area := point(at+12), point(at+20)
		return TextLayout{
			Box:     image.Rectangle{Min: origin, Max: origin.Add(point(at + 8))},
			Area:    image.Rectangle{Min: area, Max: area.Add(point(at + 16))},
			Pitch:   point(at),
			Columns: word(at + 4), Rows: word(at + 6),
		}
	}
	// The stored grid is authoritative. Both shipped records hold 28x4 for the
	// window (26x34 pitch inside a 752x182 area) and 28x15 for the backlog
	// (27x40 pitch inside 960x580). Re-deriving it from the area was wrong:
	// wrapping the shipped dialogue at 28 columns never needs more than four
	// rows (verified over all 31,921 PURE_GODDESS and 28,382 SORETUMA 0x01
	// lines), so the stored counts are the real ones and an "autofit" would
	// silently rewrap text the original never rewraps. Byte 0x20b stays
	// uninterpreted rather than being given a guessed meaning.
	c := Config{
		Title: stringAt(0x40, 64), GameID: stringAt(0xa0, 32), Publisher: stringAt(0x80, 32),
		DefaultName: stringAt(0xc0, 16), DefaultSurname: stringAt(0xd0, 16),
		Size: point(0x200), TextMode: data[0x207], FontSize: int(data[0x206]),
		// The message-window art (SYS_TW) already carries its own vertical
		// alpha ramp (1..128), so "full window" is opacity 255, not 127:
		// the 127 byte is the shipped *slider* default and multiplying the
		// art by another 50% would make the box almost invisible. See
		// session.settings for how the saved slider value is applied.
		DefaultOpacity: 255, DefaultVolumes: [5]byte{200, 165, 200, 165, 165},
		Message: textLayout(0x210), Backlog: textLayout(0x230),
		NamePlate: point(0x254), NameText: point(0x25c), NameInWindow: data[0x24f] != 0,
		QuickRelative: data[0x26f] == 0,
	// The two bytes at 0x24d/0x24e differ between the titles (60/1 in
	// PURE_GODDESS, 7/10 in SORETUMA) while the wait sheet is 60 cells in
	// both, so they are default text/auto speeds, not wait frames. Frames is
	// only a fallback for a truncated sheet; PaintWait derives the real count
	// from the art (3480/58 = 60).
	Waiting: WaitLayout{Offset: point(0x268), Frames: int(data[0x24d]), Tick: int(data[0x24e])},
		Slots: SlotLayout{
			Thumbnail: point(0x5c0), TextInset: point(0x5cc), Capture: point(0x5e0),
			CardsAt: point(0x5c4), CardStep: point(0x5c8),
			PageSize: point(0x5d0), PagesAt: point(0x5d4), PageGap: point(0x5d8),
			// The art stacks two buttons: 「削除する」 on top (y 565..607 in
			// SYS_SV1/LD1) and 「戻る / 閉じる」 below it (y 617..659).
			// Delete therefore reads the 0x5f0 rect and Close the 0x5e8 one;
			// the original parse had them crossed, which made 戻る delete the
			// selected slot and left the close button dead.
			Delete: image.Rectangle{Min: point(0x5f0), Max: point(0x5f4)},
			Close:  image.Rectangle{Min: point(0x5e8), Max: point(0x5ec)},
		},
	}
	// SORETUMA stores the window opacity at 0x608 and the five default
	// volumes after it. PURE_GODDESS leaves that block zeroed, and a zero
	// opacity would hide the dialogue window completely (the 1280x240
	// SYS_TW art carries its own alpha ramp), so a zero byte keeps the
	// DefaultOpacity above instead of being taken literally.
	if strings.EqualFold(c.GameID, "soretuma") {
		if data[0x608] != 0 {
			c.DefaultOpacity = data[0x608]
		}
		copy(c.DefaultVolumes[:], data[0x609:0x60e])
	}
	// The backlog record reuses the same block but its "box" words are not a
	// window: the log screen is full-screen art (SYS_BL_BASE is 1280x720) and
	// the stored area origin (20,10) with size (960,580) is already absolute.
	// Anchoring text at Box.Min+Area.Min, which is (100,660) for this record,
	// put the first line on the screen's bottom edge and pushed every later
	// line off-screen. The box is therefore the full canvas, so the area origin
	// is the text origin, and the drawn log lands at (20,10) with a 960px
	// column — leaving room for the SYS_BL_BAR scrollbar on the right.
	c.Backlog.Box = image.Rectangle{Max: c.Size}
	for i := range c.QuickButtons {
		c.QuickButtons[i] = point(0x270 + 4*i)
	}
	// The settings sheet's hit table is three groups of explicit
	// rectangles, each group laid out as rows of three controls with a
	// fixed row pitch. The records are not a dense array: every row is
	// preceded by 4 bytes of filler, so a naive stride lands on garbage
	// The settings sheet's hit table is not a single array: it is 33 dense
	// rectangles, then twelve {label, rect} entries, then the preset grid's
	// corner pairs, then the footer pills. readOptionGroups walks that real
	// structure; a naive dense stride lands on label bytes (the old parser read
	// (957,184)-(17747,13128), which made the first composite fail and froze
	// the settings screen).
	c.Options = readOptionGroups(data, c.Size)

	if c.Title == "" || c.Size.X < 320 || c.Size.Y < 200 || c.Size.X > 4096 || c.Size.Y > 2160 || c.FontSize == 0 || c.FontSize > 128 {
		return Config{}, fmt.Errorf("dxlib: invalid title, canvas or font metrics in _CONFIG.MED")
	}
	// The message window must have a real box: it is blitted and hit-tested.
	// The backlog record reuses the same field block but its box word is zero;
	// it paints full-screen art and only its text metrics matter.
	m := c.Message
	if m.Box.Empty() || m.Area.Empty() || m.Pitch.X <= 0 || m.Pitch.Y <= 0 || m.Columns <= 0 || m.Columns > 512 || m.Rows <= 0 || m.Rows > 128 {
		return Config{}, fmt.Errorf("dxlib: invalid message window metrics in _CONFIG.MED")
	}
	b := c.Backlog
	if b.Pitch.X <= 0 || b.Pitch.Y <= 0 || b.Columns <= 0 || b.Columns > 512 || b.Rows <= 0 || b.Rows > 128 || b.Area.Empty() {
		return Config{}, fmt.Errorf("dxlib: invalid backlog metrics in _CONFIG.MED")
	}
	return c, nil
}
