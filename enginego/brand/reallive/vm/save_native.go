package vm

// Native RealLive save format, ported from siglus_rs-main
// crates/reallive/src/save.rs and object_io.rs.
//
// A slot is a raw magic ("RLRSSAV1") followed by named, length-prefixed
// sections written with format.Writer: header, memory (local banks at the
// last savepoint), stack (frames at the last savepoint), system, text,
// graphics and extra. The global file ("RLRSGLB1") holds global memory,
// kidoku read flags, the latest slot and player settings.
//
// The layout is deliberately byte-compatible with the reference: saves
// written by one engine must load in the other. Fields the Go port added
// are only ever appended at the end of a section, where the reference
// reader stops and ignores them.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/gfx"
	"kizuna/enginego/brand/reallive/vm/text"
)

const (
	// SaveNativeSlotMagic starts a slot save.
	SaveNativeSlotMagic = "RLRSSAV1"
	// SaveNativeGlobalMagic starts the global save.
	SaveNativeGlobalMagic = "RLRSGLB1"
)

var (
	// SaveNativeErrNotASave means the data lacks the expected magic.
	SaveNativeErrNotASave = errors.New("reallive: not a save file")
	// SaveNativeErrNoHeader means the slot has no header section.
	SaveNativeErrNoHeader = errors.New("reallive: the save has no header")
	// SaveNativeErrNoStack means the slot has no call stack (nothing to
	// resume).
	SaveNativeErrNoStack = errors.New("reallive: the save has no call stack")
	// SaveNativeErrNoMachine means the method was called on an unbuilt
	// Machine.
	SaveNativeErrNoMachine = errors.New("reallive: the machine is not initialized")
	// SaveNativeErrCorruptPixels means a DC surface in a save cannot be
	// expanded.
	SaveNativeErrCorruptPixels = errors.New("reallive: corrupt pixel data in save")
)

// SaveNativeHeader is the date and title of a save.
type SaveNativeHeader struct {
	Title string
	// Date is y, m, d, weekday (Sunday = 0), hh, mm, ss, ms.
	Date  [8]int32
	Scene int32
	Line  int32
}

// SaveNativeExtra is what RealLiveMax keeps with a save besides the game:
// three comments, the text on screen when it was made, and script values
// (SET_SAVE_COMMENT*, GET_SAVE_MESSAGE, GET_SAVE_VALUE).
type SaveNativeExtra struct {
	Comments [3]string
	Message  string
	Values   []int32
}

// SaveNativeNowDate returns the local date in the reference's slot order.
func SaveNativeNowDate() [8]int32 {
	now := time.Now()
	return [8]int32{
		int32(now.Year()),
		int32(now.Month()),
		int32(now.Day()),
		int32(now.Weekday()), // Go and chrono both number Sunday as 0.
		int32(now.Hour()),
		int32(now.Minute()),
		int32(now.Second()),
		int32(now.Nanosecond() / 1_000_000),
	}
}

// SaveNativeSections strips magic and reads the named sections that follow.
func SaveNativeSections(data []byte, magic string) ([]format.Section, error) {
	if !bytes.HasPrefix(data, []byte(magic)) {
		return nil, fmt.Errorf("%w: missing %q", SaveNativeErrNotASave, magic)
	}
	return format.NewReader(data[len(magic):]).Sections()
}

// SaveNativeWriteHeader writes the header section body.
func SaveNativeWriteHeader(w *format.Writer, header SaveNativeHeader) {
	w.Str(header.Title)
	for _, value := range header.Date {
		w.I32(value)
	}
	w.I32(header.Scene)
	w.I32(header.Line)
}

// SaveNativeReadHeader reads the leading metadata without decoding DC data.
func SaveNativeReadHeader(data []byte) (SaveNativeHeader, error) {
	if !bytes.HasPrefix(data, []byte(SaveNativeSlotMagic)) {
		return SaveNativeHeader{}, SaveNativeErrNotASave
	}
	sections := format.NewReader(data[len(SaveNativeSlotMagic):])
	for !sections.IsEmpty() {
		name, err := sections.Str()
		if err != nil {
			return SaveNativeHeader{}, err
		}
		body, err := sections.Bytes()
		if err != nil {
			return SaveNativeHeader{}, err
		}
		if name != "header" {
			continue
		}
		r := format.NewReader(body)
		var header SaveNativeHeader
		if header.Title, err = r.Str(); err != nil {
			return SaveNativeHeader{}, err
		}
		for i := range header.Date {
			if header.Date[i], err = r.I32(); err != nil {
				return SaveNativeHeader{}, err
			}
		}
		if header.Scene, err = r.I32(); err != nil {
			return SaveNativeHeader{}, err
		}
		if header.Line, err = r.I32(); err != nil {
			return SaveNativeHeader{}, err
		}
		return header, nil
	}
	return SaveNativeHeader{}, SaveNativeErrNoHeader
}

func ReadSaveMetadata(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	// Both current and legacy writers put their metadata before the large
	// memory and graphics sections. Only unusual files need the full read.
	data, err := io.ReadAll(io.LimitReader(file, 4096))
	if err != nil {
		return nil, err
	}
	if _, ok := UIDialogParseSlot(data); ok {
		return data, nil
	}
	return os.ReadFile(path)
}

// SaveNativeWriteExtra writes the RealLiveMax save comment block.
func SaveNativeWriteExtra(w *format.Writer, extra *SaveNativeExtra) {
	for _, comment := range extra.Comments {
		w.Str(comment)
	}
	w.Str(extra.Message)
	w.I32s(extra.Values)
}

// SaveNativeReadExtra reads the RealLiveMax save comment block.
func SaveNativeReadExtra(r *format.Reader) (SaveNativeExtra, error) {
	var extra SaveNativeExtra
	var err error
	for i := range extra.Comments {
		if extra.Comments[i], err = r.Str(); err != nil {
			return SaveNativeExtra{}, err
		}
	}
	if extra.Message, err = r.Str(); err != nil {
		return SaveNativeExtra{}, err
	}
	extra.Values, err = r.I32s()
	return extra, err
}

// ---- thumbnails ---------------------------------------------------------

// SaveNativeThumbnailScale is the divisor applied to the screen when a slot
// stores its picture: save.rs keeps a quarter-size image (thumbnail_of).
const SaveNativeThumbnailScale = 4

// SaveNativeThumbnailOf scales a composed frame to the size a slot stores.
func SaveNativeThumbnailOf(screen *gfx.Surface) *gfx.Surface {
	if screen == nil || screen.Width <= 0 || screen.Height <= 0 {
		return nil
	}
	width := max(screen.Width/SaveNativeThumbnailScale, 1)
	height := max(screen.Height/SaveNativeThumbnailScale, 1)
	small := gfx.NewSurface(width, height)
	small.StretchBlit(screen, screen.Rect(), small.Rect(), 255, gfx.BlendCopy)
	return small
}

// SaveNativeCapture composes a slot thumbnail without consuming a live
// refresh or mutating the host texture's publication state.
func SaveNativeCapture(m *Machine) *gfx.Surface {
	if m == nil || m.Sys == nil {
		return nil
	}
	return ScreenCapture(m.Sys)
}

// SaveNativeWriteThumbnail appends the thumbnail section when there is a
// picture. The frame is scaled to a quarter of the screen first.
func SaveNativeWriteThumbnail(w *format.Writer, frame *gfx.Surface) {
	small := SaveNativeThumbnailOf(frame)
	if small == nil {
		return
	}
	w.Section("thumbnail", func(w *format.Writer) {
		w.I32(small.Width)
		w.I32(small.Height)
		w.Bytes(small.RGBA)
	})
}

// SaveNativeReadThumbnail reads the picture saved with a slot (nil when the
// slot has none).
func SaveNativeReadThumbnail(data []byte) (*gfx.Surface, error) {
	sections, err := SaveNativeSections(data, SaveNativeSlotMagic)
	if err != nil {
		return nil, err
	}
	for _, section := range sections {
		if section.Name != "thumbnail" {
			continue
		}
		r := format.NewReader(section.Body)
		width, err := r.I32()
		if err != nil {
			return nil, err
		}
		height, err := r.I32()
		if err != nil {
			return nil, err
		}
		rgba, err := r.Bytes()
		if err != nil {
			return nil, err
		}
		if width <= 0 || height <= 0 || int64(width)*int64(height)*4 != int64(len(rgba)) {
			return nil, fmt.Errorf("%w: thumbnail size does not match its pixels", SaveNativeErrCorruptPixels)
		}
		return &gfx.Surface{Width: width, Height: height, RGBA: rgba}, nil
	}
	return nil, nil
}

// ---- local memory -------------------------------------------------------

// SaveNativeWriteLocal writes intA-intF, strS and the local name table.
func SaveNativeWriteLocal(w *format.Writer, local *LocalMemory) {
	for bank := range local.Ints {
		w.I32s(local.Ints[bank])
	}
	w.Strs(local.StrS)
	w.Strs(local.LocalNames)
}

// SaveNativeReadLocal fills intA-intF, strS and the local name table.
// format.Fill keeps slots that an older, shorter save does not cover.
func SaveNativeReadLocal(r *format.Reader, local *LocalMemory) error {
	for bank := range local.Ints {
		values, err := r.I32s()
		if err != nil {
			return err
		}
		format.Fill(local.Ints[bank], values)
	}
	values, err := r.Strs()
	if err != nil {
		return err
	}
	format.Fill(local.StrS, values)
	if values, err = r.Strs(); err != nil {
		return err
	}
	format.Fill(local.LocalNames, values)
	return nil
}

// ---- call stack ---------------------------------------------------------

// SaveNativeWriteStack writes each frame: scenario number, instruction
// pointer, frame kind and the frame's intL/strK banks.
func SaveNativeWriteStack(w *format.Writer, stack []*Frame) {
	w.Len(len(stack))
	for _, frame := range stack {
		w.I32(frame.Scenario.Number)
		w.U32(uint32(frame.IP))
		switch frame.Kind {
		case FrameGosub:
			w.U8(1)
		case FrameFarcall:
			w.U8(2)
		default:
			w.U8(0)
		}
		w.I32s(frame.Vars.IntL)
		w.Strs(frame.Vars.StrK)
	}
}

// SaveNativeReadStack rebuilds frames by resolving each scenario number in
// the archive. An empty stack is rejected: there would be nothing to resume.
func SaveNativeReadStack(r *format.Reader, m *Machine) ([]*Frame, error) {
	count, err := r.Len()
	if err != nil {
		return nil, err
	}
	stack := make([]*Frame, 0, count)
	for i := 0; i < count; i++ {
		scene, err := r.I32()
		if err != nil {
			return nil, err
		}
		ip, err := r.U32()
		if err != nil {
			return nil, err
		}
		kindByte, err := r.U8()
		if err != nil {
			return nil, err
		}
		kind := FrameRoot
		switch kindByte {
		case 1:
			kind = FrameGosub
		case 2:
			kind = FrameFarcall
		}
		if m.Archive == nil {
			return nil, fmt.Errorf("reallive: the save references SEEN%04d but there is no archive", scene)
		}
		scenario, err := m.Archive.Scenario(scene)
		if err != nil {
			return nil, err
		}
		frame := NewFrame(scenario, int(ip), kind)
		values, err := r.I32s()
		if err != nil {
			return nil, err
		}
		format.Fill(frame.Vars.IntL, values)
		if frame.Vars.StrK, err = r.Strs(); err != nil {
			return nil, err
		}
		stack = append(stack, frame)
	}
	if len(stack) == 0 {
		return nil, SaveNativeErrNoStack
	}
	return stack, nil
}

// ---- text state ---------------------------------------------------------

// SaveNativeWriteText writes the window layout at the same savepoint as the stack.
func SaveNativeWriteText(w *format.Writer, t *text.TextSystem) {
	positions, active := t.SavepointWindowLayout()
	w.Len(len(positions))
	for _, pos := range positions {
		w.I32s([]int32{pos.Origin, pos.X, pos.Y})
	}
	w.U32(uint32(active))
}

// SaveNativeReadText restores window positions and the active window.
func SaveNativeReadText(r *format.Reader, t *text.TextSystem) error {
	count, err := r.Len()
	if err != nil {
		return err
	}
	for index := 0; index < count; index++ {
		values, err := r.I32s()
		if err != nil {
			return err
		}
		if index < len(t.Windows) && len(values) == 3 {
			t.Windows[index].Pos = text.WindowPos{Origin: values[0], X: values[1], Y: values[2]}
		}
	}
	active, err := r.U32()
	if err != nil {
		return err
	}
	t.Active = int(active)
	if t.Active >= text.WindowCount {
		t.Active = text.WindowCount - 1
	}
	return nil
}

// ---- graphics state -----------------------------------------------------

// SaveNativeWriteGraphics writes the graphics savepoint: DC surfaces (RLE
// compressed 4-byte pixels), the graphics stack, every present foreground
// and background object, and the HIK background name/offset.
//
// Only the exported Snapshot fields are written; live FG/BG/DCs may be ahead
// of the savepoint, and Images/Colours/ObjectSettings are static data
// rebuilt from the game resources, not save state.
func SaveNativeWriteGraphics(w *format.Writer, g *gfx.Graphics) {
	snapshot := g.Snapshot
	w.Len(len(snapshot.DCs))
	for _, surface := range snapshot.DCs {
		if surface == nil {
			w.Bool(false)
			continue
		}
		w.Bool(true)
		w.I32(surface.Width)
		w.I32(surface.Height)
		w.Bytes(SaveNativeCompressPixels(surface.RGBA))
	}
	w.Strs(snapshot.Stack)
	for _, layer := range [][]*gfx.Object{snapshot.FG, snapshot.BG} {
		present := 0
		for _, object := range layer {
			if object != nil {
				present++
			}
		}
		w.Len(present)
		for index, object := range layer {
			if object == nil {
				continue
			}
			w.U32(uint32(index))
			SaveNativeWriteObject(w, object)
		}
	}
	if snapshot.Hik != nil {
		w.Str(snapshot.Hik.Name)
		w.I32(snapshot.Hik.Offset[0])
		w.I32(snapshot.Hik.Offset[1])
	} else {
		// The reference always writes the trailing HIK triple; older saves
		// simply end before it.
		w.Str("")
		w.I32(0)
		w.I32(0)
	}
}

// SaveNativeReadGraphics restores DCs, the stack, FG/BG objects and the HIK
// state into the live Graphics, then refreshes the savepoint and rebases
// animation times on the current clock.
//
// Exported Graphics fields restored: DCs, FG, BG, Stack, Hik. Dirty is set so
// the host redraws. Images, Colours and ObjectSettings are left alone: they
// come from the game data and survive a load.
func SaveNativeReadGraphics(r *format.Reader, m *Machine) error {
	g := m.Sys.Gfx
	count, err := r.Len()
	if err != nil {
		return err
	}
	dcs := make([]*gfx.Surface, gfx.DCCount)
	for index := 0; index < count; index++ {
		present, err := r.Bool()
		if err != nil {
			return err
		}
		if !present {
			continue
		}
		width, err := r.I32()
		if err != nil {
			return err
		}
		height, err := r.I32()
		if err != nil {
			return err
		}
		pixels, err := r.Bytes()
		if err != nil {
			return err
		}
		rgba, err := SaveNativeDecompressPixels(pixels)
		if err != nil {
			return err
		}
		// A surface whose pixel count does not match its size is dropped,
		// like the reference does for corrupt saves.
		if index < gfx.DCCount && int64(width)*int64(height)*4 == int64(len(rgba)) {
			dcs[index] = &gfx.Surface{Width: width, Height: height, RGBA: rgba}
		}
	}
	if dcs[0] == nil {
		dcs[0] = gfx.NewSurface(g.Width, g.Height)
	}
	g.DCs = dcs
	if g.Stack, err = r.Strs(); err != nil {
		return err
	}
	for bg := 0; bg < 2; bg++ {
		layer := make([]*gfx.Object, gfx.ObjectCount)
		present, err := r.Len()
		if err != nil {
			return err
		}
		for i := 0; i < present; i++ {
			index, err := r.U32()
			if err != nil {
				return err
			}
			object, err := SaveNativeReadObject(r, m)
			if err != nil {
				return err
			}
			if int(index) < len(layer) {
				layer[int(index)] = object
			}
		}
		if bg == 0 {
			g.FG = layer
		} else {
			g.BG = layer
		}
	}
	m.Sys.stopHikBackground()
	if !r.IsEmpty() {
		name, err := r.Str()
		if err != nil {
			return err
		}
		x, err := r.I32()
		if err != nil {
			return err
		}
		y, err := r.I32()
		if err != nil {
			return err
		}
		if name != "" {
			// HIK animation data is rebuilt from assets. The save stores its
			// name and offset, with the reference's zero clock origin.
			if _, err := m.Sys.LoadHikBackground(name, [2]int32{x, y}, 0); err != nil {
				return err
			}
		}
	}
	g.Dirty = true
	g.TakeSavepoint()
	g.RebaseTimes(m.Sys.Now())
	return nil
}

// SaveNativeCompressPixels is the reference's DC compression: 4-byte pixels
// become (run length, pixel) pairs, runs up to 255.
func SaveNativeCompressPixels(data []byte) []byte {
	out := make([]byte, 0, len(data)/4)
	pixels := len(data) / 4
	var current []byte
	var run byte
	flush := func() {
		if current != nil {
			out = append(out, run)
			out = append(out, current...)
		}
	}
	for i := 0; i < pixels; i++ {
		pixel := data[i*4 : i*4+4]
		if current != nil && bytes.Equal(current, pixel) && run < 255 {
			run++
			continue
		}
		flush()
		current = pixel
		run = 1
	}
	flush()
	return out
}

// SaveNativeDecompressPixels expands the reference's DC compression.
func SaveNativeDecompressPixels(data []byte) ([]byte, error) {
	if len(data)%5 != 0 {
		return nil, fmt.Errorf("%w: %d bytes is not a whole number of pixels", SaveNativeErrCorruptPixels, len(data))
	}
	out := make([]byte, 0, len(data)/5*4)
	for at := 0; at < len(data); at += 5 {
		run := int(data[at])
		for i := 0; i < run; i++ {
			out = append(out, data[at+1], data[at+2], data[at+3], data[at+4])
		}
	}
	return out, nil
}

// ---- objects (object_io.rs) ---------------------------------------------

// SaveNativeWriteRect writes an optional rectangle as present flag + values.
func SaveNativeWriteRect(w *format.Writer, rect *format.Rect) {
	if rect == nil {
		w.Bool(false)
		return
	}
	w.Bool(true)
	w.I32s([]int32{rect.X, rect.Y, rect.W, rect.H})
}

// SaveNativeReadRect reads an optional rectangle.
func SaveNativeReadRect(r *format.Reader) (*format.Rect, error) {
	present, err := r.Bool()
	if err != nil || !present {
		return nil, err
	}
	values, err := r.I32s()
	if err != nil || len(values) != 4 {
		return nil, err
	}
	rect := format.NewRect(values[0], values[1], values[2], values[3])
	return &rect, nil
}

// SaveNativeWriteObjectParams writes every script-settable object parameter.
// The field order is the reference's and must not change.
func SaveNativeWriteObjectParams(w *format.Writer, p *gfx.ObjectParams) {
	w.Bool(p.Visible)
	w.I32s([]int32{p.X, p.Y, p.AdjustVert, p.Origin[0], p.Origin[1], p.RepOrigin[0], p.RepOrigin[1]})
	w.I32s(p.AdjustX[:])
	w.I32s(p.AdjustY[:])
	w.I32s([]int32{p.Width, p.Height, p.HqWidth, p.HqHeight, p.Rotation, p.Pattern, p.Alpha})
	w.I32s(p.AdjustAlpha[:])
	SaveNativeWriteRect(w, p.Clip)
	SaveNativeWriteRect(w, p.OwnClip)
	w.I32s([]int32{p.Mono, p.Invert, p.Light, p.Composite})
	w.I32s(p.Tint[:])
	w.I32s(p.Colour[:])
	w.I32s([]int32{p.ScrollRate[0], p.ScrollRate[1], p.ZOrder, p.ZLayer, p.ZDepth, p.QuarterView})
	w.Bool(p.WipeCopy)
	w.Str(p.Text.Text)
	w.I32s([]int32{p.Text.Size, p.Text.XSpace, p.Text.YSpace, p.Text.CharCount, p.Text.Colour, p.Text.Shadow})
	w.I32s([]int32{p.Digits.Value, p.Digits.Digits, p.Digits.Zero, p.Digits.Sign, p.Digits.Pack, p.Digits.Space})
	w.I32s([]int32{
		p.Drift.Count, p.Drift.UseAnimation, p.Drift.StartPattern, p.Drift.EndPattern,
		p.Drift.AnimationTime, p.Drift.YTime, p.Drift.Period, p.Drift.Amplitude,
		p.Drift.UseDrift, p.Drift.Unknown, p.Drift.DriftSpeed,
		p.Drift.Area.X, p.Drift.Area.Y, p.Drift.Area.W, p.Drift.Area.H,
	})
	w.I32s([]int32{p.Button.IsButton, p.Button.Action, p.Button.SE, p.Button.Group, p.Button.Number, p.Button.State})
	w.I32s(p.Fade[:])
}

// SaveNativeReadObjectParams reads object parameters. Lists shorter than
// expected keep their defaults, so saves from older builds stay loadable.
func SaveNativeReadObjectParams(r *format.Reader) (gfx.ObjectParams, error) {
	params := gfx.DefaultObjectParams()
	var err error
	if params.Visible, err = r.Bool(); err != nil {
		return params, err
	}
	values, err := r.I32s()
	if err != nil {
		return params, err
	}
	if len(values) == 7 {
		params.X, params.Y, params.AdjustVert = values[0], values[1], values[2]
		params.Origin = [2]int32{values[3], values[4]}
		params.RepOrigin = [2]int32{values[5], values[6]}
	}
	if values, err = r.I32s(); err != nil {
		return params, err
	}
	format.Fill(params.AdjustX[:], values)
	if values, err = r.I32s(); err != nil {
		return params, err
	}
	format.Fill(params.AdjustY[:], values)
	if values, err = r.I32s(); err != nil {
		return params, err
	}
	if len(values) == 7 {
		params.Width, params.Height = values[0], values[1]
		params.HqWidth, params.HqHeight = values[2], values[3]
		params.Rotation, params.Pattern, params.Alpha = values[4], values[5], values[6]
	}
	if values, err = r.I32s(); err != nil {
		return params, err
	}
	format.Fill(params.AdjustAlpha[:], values)
	if params.Clip, err = SaveNativeReadRect(r); err != nil {
		return params, err
	}
	if params.OwnClip, err = SaveNativeReadRect(r); err != nil {
		return params, err
	}
	if values, err = r.I32s(); err != nil {
		return params, err
	}
	if len(values) == 4 {
		params.Mono, params.Invert, params.Light, params.Composite = values[0], values[1], values[2], values[3]
	}
	if values, err = r.I32s(); err != nil {
		return params, err
	}
	format.Fill(params.Tint[:], values)
	if values, err = r.I32s(); err != nil {
		return params, err
	}
	format.Fill(params.Colour[:], values)
	if values, err = r.I32s(); err != nil {
		return params, err
	}
	if len(values) == 6 {
		params.ScrollRate = [2]int32{values[0], values[1]}
		params.ZOrder, params.ZLayer, params.ZDepth = values[2], values[3], values[4]
		params.QuarterView = values[5]
	}
	if params.WipeCopy, err = r.Bool(); err != nil {
		return params, err
	}
	if params.Text.Text, err = r.Str(); err != nil {
		return params, err
	}
	if values, err = r.I32s(); err != nil {
		return params, err
	}
	if len(values) == 6 {
		params.Text.Size, params.Text.XSpace, params.Text.YSpace = values[0], values[1], values[2]
		params.Text.CharCount, params.Text.Colour, params.Text.Shadow = values[3], values[4], values[5]
	}
	if values, err = r.I32s(); err != nil {
		return params, err
	}
	if len(values) == 6 {
		params.Digits.Value, params.Digits.Digits, params.Digits.Zero = values[0], values[1], values[2]
		params.Digits.Sign, params.Digits.Pack, params.Digits.Space = values[3], values[4], values[5]
	}
	if values, err = r.I32s(); err != nil {
		return params, err
	}
	if len(values) == 15 {
		params.Drift.Count, params.Drift.UseAnimation = values[0], values[1]
		params.Drift.StartPattern, params.Drift.EndPattern = values[2], values[3]
		params.Drift.AnimationTime, params.Drift.YTime = values[4], values[5]
		params.Drift.Period, params.Drift.Amplitude = values[6], values[7]
		params.Drift.UseDrift, params.Drift.Unknown, params.Drift.DriftSpeed = values[8], values[9], values[10]
		params.Drift.Area = format.NewRect(values[11], values[12], values[13], values[14])
	}
	if values, err = r.I32s(); err != nil {
		return params, err
	}
	if len(values) == 6 {
		params.Button.IsButton, params.Button.Action, params.Button.SE = values[0], values[1], values[2]
		params.Button.Group, params.Button.Number, params.Button.State = values[3], values[4], values[5]
	}
	if values, err = r.I32s(); err != nil {
		return params, err
	}
	format.Fill(params.Fade[:], values)
	return params, nil
}

// SaveNativePropertyCode maps a Go property to the reference's (code, index)
// pair. PropertyKind is declared in the same order as the Rust enum, so the
// kind itself is the code; only indexed kinds carry an index.
func SaveNativePropertyCode(property gfx.Property) (int32, int32) {
	code := int32(property.Kind)
	switch property.Kind {
	case gfx.PropertyAdjustX, gfx.PropertyAdjustY, gfx.PropertyAdjustAlpha:
		return code, int32(property.Index & 7)
	}
	return code, 0
}

// SaveNativePropertyFromCode is the inverse of SaveNativePropertyCode.
func SaveNativePropertyFromCode(code, index int32) (gfx.Property, bool) {
	if code < 0 || code > int32(gfx.PropertyOwnClipBottom) {
		return gfx.Property{}, false
	}
	kind := gfx.PropertyKind(code)
	property := gfx.Property{Kind: kind}
	switch kind {
	case gfx.PropertyAdjustX, gfx.PropertyAdjustY, gfx.PropertyAdjustAlpha:
		property.Index = int(index & 7)
	}
	return property, true
}

// SaveNativeWriteObjectData writes what an object shows. Images and GANs
// are stored by name and resolved again on load.
func SaveNativeWriteObjectData(w *format.Writer, data *gfx.ObjectData) {
	if data == nil {
		w.U8(0)
		return
	}
	switch data.Kind {
	case gfx.ObjectDataFile:
		w.U8(1)
		w.Str(data.Name)
	case gfx.ObjectDataGan:
		w.U8(2)
		w.Str(data.Name)
		w.Str(data.GanName)
	case gfx.ObjectDataText:
		w.U8(3)
	case gfx.ObjectDataDigits:
		w.U8(4)
		w.Str(data.Name)
	case gfx.ObjectDataDrift:
		w.U8(5)
		w.Str(data.Name)
	case gfx.ObjectDataRect:
		w.U8(6)
		w.I32s([]int32{data.Rect.X, data.Rect.Y, data.Rect.W, data.Rect.H})
	case gfx.ObjectDataParent:
		w.U8(7)
		present := 0
		for _, child := range data.Children {
			if child != nil {
				present++
			}
		}
		w.Len(present)
		for index, child := range data.Children {
			if child == nil {
				continue
			}
			w.U32(uint32(index))
			SaveNativeWriteObject(w, child)
		}
	default:
		w.U8(0)
	}
}

// SaveNativeReadObjectData rebuilds object data, reloading images and GANs
// by name. Missing resources yield no data, like the reference's `.ok()`.
func SaveNativeReadObjectData(r *format.Reader, m *Machine) (*gfx.ObjectData, error) {
	tag, err := r.U8()
	if err != nil {
		return nil, err
	}
	switch tag {
	case 1:
		name, err := r.Str()
		if err != nil {
			return nil, err
		}
		image, ok := m.Sys.LoadImage(name)
		if !ok {
			return nil, nil
		}
		return &gfx.ObjectData{Kind: gfx.ObjectDataFile, Name: name, Image: image}, nil
	case 2:
		imageName, err := r.Str()
		if err != nil {
			return nil, err
		}
		ganName, err := r.Str()
		if err != nil {
			return nil, err
		}
		image, ok := m.Sys.LoadImage(imageName)
		if !ok {
			return nil, nil
		}
		gan, err := objLoadGan(m, ganName)
		if err != nil {
			return nil, nil
		}
		return &gfx.ObjectData{
			Kind: gfx.ObjectDataGan, Name: imageName, Image: image,
			GanName: ganName, Gan: gan,
		}, nil
	case 3:
		return &gfx.ObjectData{Kind: gfx.ObjectDataText}, nil
	case 4:
		name, err := r.Str()
		if err != nil {
			return nil, err
		}
		image, ok := m.Sys.LoadImage(name)
		if !ok {
			return nil, nil
		}
		return &gfx.ObjectData{Kind: gfx.ObjectDataDigits, Name: name, Image: image}, nil
	case 5:
		name, err := r.Str()
		if err != nil {
			return nil, err
		}
		image, ok := m.Sys.LoadImage(name)
		if !ok {
			return nil, nil
		}
		return &gfx.ObjectData{Kind: gfx.ObjectDataDrift, Name: name, Image: image}, nil
	case 6:
		values, err := r.I32s()
		if err != nil || len(values) != 4 {
			return nil, err
		}
		return &gfx.ObjectData{Kind: gfx.ObjectDataRect, Rect: format.NewRect(values[0], values[1], values[2], values[3])}, nil
	case 7:
		count, err := r.Len()
		if err != nil {
			return nil, err
		}
		children := make([]*gfx.Object, gfx.ObjectCount)
		for i := 0; i < count; i++ {
			index, err := r.U32()
			if err != nil {
				return nil, err
			}
			child, err := SaveNativeReadObject(r, m)
			if err != nil {
				return nil, err
			}
			if int(index) < len(children) {
				children[int(index)] = child
			}
		}
		return &gfx.ObjectData{Kind: gfx.ObjectDataParent, Children: children}, nil
	default:
		return nil, nil
	}
}

// SaveNativeWriteObject writes one object: parameters, data, animation and
// mutators.
func SaveNativeWriteObject(w *format.Writer, o *gfx.Object) {
	if o == nil {
		// The caller only writes present slots, but a defensive empty object
		// keeps the stream well formed if that ever changes.
		o = gfx.EmptyObject()
	}
	SaveNativeWriteObjectParams(w, &o.Params)
	SaveNativeWriteObjectData(w, o.Data)
	if o.Animation != nil {
		w.Bool(true)
		w.U64(o.Animation.Start)
		w.U8(uint8(o.Animation.After)) // AfterStop..AfterBlink match the reference codes.
		w.I32(o.Animation.Parameter)
		w.Bool(o.Animation.Finished)
	} else {
		w.Bool(false)
	}
	w.Len(len(o.Mutators))
	for i := range o.Mutators {
		mutator := &o.Mutators[i]
		w.I32s([]int32{mutator.ID, mutator.Repno, mutator.Duration, mutator.Delay, mutator.Curve})
		w.U64(mutator.Start)
		w.Len(len(mutator.Targets))
		for _, target := range mutator.Targets {
			code, index := SaveNativePropertyCode(target.Property)
			w.I32s([]int32{code, index, target.From, target.To})
		}
	}
}

// SaveNativeReadObject reads one object.
func SaveNativeReadObject(r *format.Reader, m *Machine) (*gfx.Object, error) {
	params, err := SaveNativeReadObjectParams(r)
	if err != nil {
		return nil, err
	}
	data, err := SaveNativeReadObjectData(r, m)
	if err != nil {
		return nil, err
	}
	var object *gfx.Object
	if data != nil {
		object = gfx.NewObject(*data)
	} else {
		object = gfx.EmptyObject()
	}
	object.Params = params
	present, err := r.Bool()
	if err != nil {
		return nil, err
	}
	if present {
		start, err := r.U64()
		if err != nil {
			return nil, err
		}
		afterCode, err := r.U8()
		if err != nil {
			return nil, err
		}
		after := gfx.AfterStop
		switch afterCode {
		case 1:
			after = gfx.AfterClear
		case 2:
			after = gfx.AfterLoop
		case 3:
			after = gfx.AfterBlink
		}
		parameter, err := r.I32()
		if err != nil {
			return nil, err
		}
		finished, err := r.Bool()
		if err != nil {
			return nil, err
		}
		object.Animation = &gfx.Animation{
			Start: start, After: after, Parameter: parameter, Finished: finished,
		}
	}
	mutators, err := r.Len()
	if err != nil {
		return nil, err
	}
	for i := 0; i < mutators; i++ {
		values, err := r.I32s()
		if err != nil {
			return nil, err
		}
		start, err := r.U64()
		if err != nil {
			return nil, err
		}
		targetCount, err := r.Len()
		if err != nil {
			return nil, err
		}
		targets := make([]gfx.MutatorTarget, 0, targetCount)
		for j := 0; j < targetCount; j++ {
			target, err := r.I32s()
			if err != nil {
				return nil, err
			}
			if len(target) != 4 {
				continue
			}
			property, ok := SaveNativePropertyFromCode(target[0], target[1])
			if !ok {
				continue
			}
			targets = append(targets, gfx.MutatorTarget{Property: property, From: target[2], To: target[3]})
		}
		if len(values) == 5 {
			object.Mutators = append(object.Mutators, gfx.Mutator{
				ID: values[0], Repno: values[1], Targets: targets, Start: start,
				Duration: values[2], Delay: values[3], Curve: values[4],
			})
		}
	}
	return object, nil
}

// ---- slot files ---------------------------------------------------------

// SaveNativeSlot serializes the last savepoint of the machine, with the
// currently composed scene as its thumbnail.
//
// The bytes are the slot file. With persistence disabled they are also kept
// in SavedInMemory[slot] (the reference's non-persistent path); with
// persistence enabled the host writes the returned bytes. LatestSave always
// records the slot, like save_slot in the reference.
func (m *Machine) SaveNativeSlot(slot int32) ([]byte, error) {
	return m.SaveNativeSlotWithThumbnail(slot, SaveNativeCapture(m))
}

// SaveNativeSlotWithThumbnail is SaveNativeSlot with a caller-supplied
// picture (the session composes the frame itself and hands it in). A nil
// thumbnail omits the section.
func (m *Machine) SaveNativeSlotWithThumbnail(slot int32, thumbnail *gfx.Surface) ([]byte, error) {
	return m.saveNativeSlot(slot, thumbnail, "")
}

func (m *Machine) SaveNamedSlot(slot int32, thumbnail *gfx.Surface, title string) error {
	previous := m.LatestSave
	data, err := m.saveNativeSlot(slot, thumbnail, title)
	if err != nil {
		return err
	}
	if err := SaveNativeStoreSlot(m, slot, data); err != nil {
		m.LatestSave = previous
		return err
	}
	m.LatestSave = slot
	return SaveNativeStoreGlobal(m)
}

func (m *Machine) saveNativeSlot(slot int32, thumbnail *gfx.Surface, label string) ([]byte, error) {
	if m == nil || m.Memory == nil {
		return nil, SaveNativeErrNoMachine
	}
	data := m.serializeSavepoint(thumbnail, label)
	if m.Sys != nil && !m.Sys.Options.Persist {
		if m.SavedInMemory == nil {
			m.SavedInMemory = make(map[int32][]byte)
		}
		m.SavedInMemory[slot] = append([]byte(nil), data...)
	}
	m.LatestSave = slot
	return data, nil
}

// serializeSavepoint is shared by slot saves and SELPOINT. Serializing a
// choice point does not update the most recent save slot.
func (m *Machine) serializeSavepoint(thumbnail *gfx.Surface, label string) []byte {
	title, defaultGrp, defaultBgr, skip := "", "", "", false
	if m.Sys != nil {
		title = m.Sys.Title
		defaultGrp = m.Sys.DefaultGrp
		defaultBgr = m.Sys.DefaultBgr
		skip = m.Sys.Syscom.SkipMode
	}

	w := format.NewWriter()
	w.Data = append(w.Data, SaveNativeSlotMagic...)
	if label == "" {
		label = title
	}
	header := SaveNativeHeader{
		Title: label,
		Date:  SaveNativeNowDate(),
		Scene: m.SceneNumber(),
		Line:  m.Line,
	}
	w.Section("header", func(w *format.Writer) { SaveNativeWriteHeader(w, header) })

	local := m.Memory.Savepoint
	if local == nil {
		local = m.Memory.Local
	}
	w.Section("memory", func(w *format.Writer) { SaveNativeWriteLocal(w, local) })

	// A machine that never marked a savepoint still has a resumable stack;
	// writing an empty one would produce a save that cannot be loaded.
	stack := m.SavepointStack
	if len(stack) == 0 {
		stack = m.Stack
	}
	w.Section("stack", func(w *format.Writer) { SaveNativeWriteStack(w, stack) })

	w.Section("system", func(w *format.Writer) {
		w.Str(title)
		w.Str(defaultGrp)
		w.Str(defaultBgr)
		w.Bool(skip)
	})

	if m.Sys != nil {
		if m.Sys.Text != nil {
			w.Section("text", func(w *format.Writer) { SaveNativeWriteText(w, m.Sys.Text) })
		}
		if m.Sys.Gfx != nil {
			w.Section("graphics", func(w *format.Writer) { SaveNativeWriteGraphics(w, m.Sys.Gfx) })
		}
	}

	extra := SaveNativeExtra{}
	if m.Sys != nil && m.Sys.Text != nil {
		extra.Message = strings.Join(m.Sys.Text.CurrentPage.Lines, "")
	}
	w.Section("extra", func(w *format.Writer) { SaveNativeWriteExtra(w, &extra) })

	// The picture save.rs keeps with every savepoint: a quarter-size frame.
	SaveNativeWriteThumbnail(w, thumbnail)

	return w.Data
}

// SaveNativeLoad replaces the machine state with a serialized slot.
//
// Like the reference's restore: memory, stack and system are read first,
// presentation is reset, then the text and graphics sections are applied;
// the result is marked as a fresh savepoint and JustLoaded is set.
func (m *Machine) LoadNativeSlot(data []byte) error {
	if m == nil || m.Memory == nil {
		return SaveNativeErrNoMachine
	}
	sections, err := SaveNativeSections(data, SaveNativeSlotMagic)
	if err != nil {
		return err
	}
	local := NewLocalMemory()
	var stack []*Frame
	for _, section := range sections {
		r := format.NewReader(section.Body)
		switch section.Name {
		case "memory":
			if err := SaveNativeReadLocal(r, local); err != nil {
				return err
			}
		case "stack":
			if stack, err = SaveNativeReadStack(r, m); err != nil {
				return err
			}
		case "system":
			if m.Sys == nil {
				continue
			}
			if m.Sys.Title, err = r.Str(); err != nil {
				return err
			}
			if m.Sys.DefaultGrp, err = r.Str(); err != nil {
				return err
			}
			if m.Sys.DefaultBgr, err = r.Str(); err != nil {
				return err
			}
			if m.Sys.Syscom.SkipMode, err = r.Bool(); err != nil {
				return err
			}
		}
	}
	if len(stack) == 0 {
		return SaveNativeErrNoStack
	}
	m.ClearLongOps()
	m.InInterrupt = false
	if m.Sys != nil {
		m.Sys.ResetPresentation()
	}
	m.Memory.Local = local
	m.Stack = stack
	m.Store = 0
	m.Halted = false
	// Subsystems load after the reset so they repaint the cleared screen.
	for _, section := range sections {
		r := format.NewReader(section.Body)
		switch section.Name {
		case "text":
			if m.Sys != nil && m.Sys.Text != nil {
				if err := SaveNativeReadText(r, m.Sys.Text); err != nil {
					return err
				}
			}
		case "graphics":
			if m.Sys != nil && m.Sys.Gfx != nil {
				if err := SaveNativeReadGraphics(r, m); err != nil {
					return err
				}
			}
		}
	}
	m.MarkSavepoint()
	m.JustLoaded = true
	return nil
}

// ---- slot files ---------------------------------------------------------
//
// With persistence on, slots are real files: SaveNativeSaveDir resolves the
// directory (save.rs's save_dir), SaveNativeStoreSlot writes a slot and
// SaveNativeSlotBytes reads it back. Machine.SavedInMemory stays the cache
// in front of the files, and is the only store when persistence is off.

// SaveNativeSaveDir is the directory native slot files live in.
//
// Sys.Options.SaveDir is an explicit slot directory. Without it, use the
// reference's locations:
// REALLIVE_SAVE_DIR, then <game root>/savedata_rs. "" means nowhere to write.
func SaveNativeSaveDir(m *Machine) string {
	if m == nil || m.Sys == nil {
		return ""
	}
	if m.Sys.Options.SaveDir != "" {
		return m.Sys.Options.SaveDir
	}
	if dir := os.Getenv("REALLIVE_SAVE_DIR"); dir != "" {
		return dir
	}
	if m.Sys.Root != "" {
		return filepath.Join(m.Sys.Root, "savedata_rs")
	}
	return ""
}

// SaveNativeSlotPaths are the files a slot may live in: the port's
// reference's save%03d.sav first, then the prior four-digit name.
func SaveNativeSlotPaths(m *Machine, slot int32) []string {
	dir := SaveNativeSaveDir(m)
	if dir == "" {
		return nil
	}
	return []string{
		filepath.Join(dir, fmt.Sprintf("save%03d.sav", slot)),
		filepath.Join(dir, fmt.Sprintf("%04d.sav", slot)),
	}
}

// SaveNativeGlobalPath is the global save file ("" without a save dir).
func SaveNativeGlobalPath(m *Machine) string {
	dir := SaveNativeSaveDir(m)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "global.sav")
}

// SaveNativeSlotFile returns the bytes of a slot file on disk, trying both
// names.
func SaveNativeSlotFile(m *Machine, slot int32) ([]byte, bool) {
	for _, path := range SaveNativeSlotPaths(m, slot) {
		data, err := os.ReadFile(path)
		if err == nil {
			return data, true
		}
	}
	return nil, false
}

// SaveNativeSlotBytes is a slot's data: the session cache first, then disk
// (the reference's slot_bytes).
func SaveNativeSlotBytes(m *Machine, slot int32) ([]byte, bool) {
	if m == nil {
		return nil, false
	}
	if data, ok := m.SavedInMemory[slot]; ok && len(data) > 0 {
		return data, true
	}
	return SaveNativeSlotFile(m, slot)
}

// SaveNativeStoreSlot keeps slot data in memory and, when persistence is on,
// writes it to disk (the reference's write_slot_bytes).
func SaveNativeStoreSlot(m *Machine, slot int32, data []byte) error {
	if m == nil {
		return SaveNativeErrNoMachine
	}
	if m.Sys == nil || !m.Sys.Options.Persist {
		if m.SavedInMemory == nil {
			m.SavedInMemory = make(map[int32][]byte)
		}
		m.SavedInMemory[slot] = append([]byte(nil), data...)
		return nil
	}
	paths := SaveNativeSlotPaths(m, slot)
	if len(paths) == 0 {
		return fmt.Errorf("reallive: no save directory for slot %d", slot)
	}
	if err := writeSaveAtomically(paths[0], data); err != nil {
		return err
	}
	delete(m.SavedInMemory, slot)
	return nil
}

// SaveNativeDeleteSlot removes a slot from memory and from every file name
// (DELETE_SAVEDATA).
func SaveNativeDeleteSlot(m *Machine, slot int32) error {
	if m == nil {
		return nil
	}
	delete(m.SavedInMemory, slot)
	for _, path := range SaveNativeSlotPaths(m, slot) {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// SaveNativeCopySlot copies (or swaps) two slots; an empty source clears the
// destination, like the reference's copy_slot (COPY_SAVEDATA / SWAP_SAVEDATA).
func SaveNativeCopySlot(m *Machine, from, to int32, swap bool) error {
	source, sourceOK := SaveNativeSlotBytes(m, from)
	dest, destOK := SaveNativeSlotBytes(m, to)
	if sourceOK {
		if err := SaveNativeStoreSlot(m, to, source); err != nil {
			return err
		}
	} else if err := SaveNativeDeleteSlot(m, to); err != nil {
		return err
	}
	if swap {
		if destOK {
			return SaveNativeStoreSlot(m, from, dest)
		}
		return SaveNativeDeleteSlot(m, from)
	}
	return nil
}

// SaveNativeStoreGlobal writes the global save next to the slots (the
// reference writes it after every slot save and when the game closes).
func SaveNativeStoreGlobal(m *Machine) error {
	if m == nil || m.Sys == nil || !m.Sys.Options.Persist {
		return nil
	}
	path := SaveNativeGlobalPath(m)
	if path == "" {
		return nil
	}
	data, err := m.SaveNativeGlobal()
	if err != nil {
		return err
	}
	if err := writeSaveAtomically(path, data); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// A failed write leaves the previous slot or global save intact.
func writeSaveAtomically(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".reallive-save-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

// ---- global save --------------------------------------------------------

// SaveNativeGlobal serializes the global file: memory (intG, intZ, strM and
// the global name table), already-read kidoku flags, the latest slot and
// player settings.
//
// CGTABLE progress rides in intZ: mark_viewed sets the flag the CG table
// names for a viewed image, so it is saved with every other global variable.
// AllRead is appended after the reference's lists; the reference reader
// stops before it and older saves simply lack it.
func (m *Machine) SaveNativeGlobal() ([]byte, error) {
	if m == nil || m.Memory == nil || m.Memory.Global == nil {
		return nil, SaveNativeErrNoMachine
	}
	global := m.Memory.Global
	w := format.NewWriter()
	w.Data = append(w.Data, SaveNativeGlobalMagic...)
	w.Section("memory", func(w *format.Writer) {
		w.I32s(global.IntG)
		w.I32s(global.IntZ)
		w.Strs(global.StrM)
		w.Strs(global.GlobalNames)
		w.Bool(global.AllRead)
	})
	w.Section("kidoku", func(w *format.Writer) {
		// The reference keeps kidoku in a BTreeMap; sorting the Go map keys
		// keeps the file deterministic and byte-identical.
		scenes := make([]int32, 0, len(global.Kidoku))
		for scene := range global.Kidoku {
			scenes = append(scenes, scene)
		}
		sort.Slice(scenes, func(i, j int) bool { return scenes[i] < scenes[j] })
		w.Len(len(scenes))
		for _, scene := range scenes {
			bits := global.Kidoku[scene]
			w.I32(scene)
			w.Len(len(bits))
			for _, word := range bits {
				w.U64(word)
			}
		}
	})
	w.Section("misc", func(w *format.Writer) { w.I32(m.LatestSave) })
	w.Section("settings", func(w *format.Writer) {
		if m.Sys != nil {
			SettingsIOWrite(w, m.Sys)
		}
	})
	return w.Data, nil
}

// LoadNativeGlobal restores a global file into the machine.
func (m *Machine) LoadNativeGlobal(data []byte) error {
	if m == nil || m.Memory == nil || m.Memory.Global == nil {
		return SaveNativeErrNoMachine
	}
	sections, err := SaveNativeSections(data, SaveNativeGlobalMagic)
	if err != nil {
		return err
	}
	// Decode into detached state so a corrupt candidate cannot leak values
	// into defaults or into a different global file selected by the caller.
	global := *m.Memory.Global
	global.IntG = slices.Clone(global.IntG)
	global.IntZ = slices.Clone(global.IntZ)
	global.StrM = slices.Clone(global.StrM)
	global.GlobalNames = slices.Clone(global.GlobalNames)
	global.Kidoku = maps.Clone(global.Kidoku)
	latest := m.LatestSave
	var settings *Sys
	if m.Sys != nil {
		settings = &Sys{Settings: m.Sys.Settings, Syscom: m.Sys.Syscom}
	}
	for _, section := range sections {
		r := format.NewReader(section.Body)
		switch section.Name {
		case "memory":
			values, err := r.I32s()
			if err != nil {
				return err
			}
			format.Fill(global.IntG, values)
			if values, err = r.I32s(); err != nil {
				return err
			}
			format.Fill(global.IntZ, values)
			strs, err := r.Strs()
			if err != nil {
				return err
			}
			format.Fill(global.StrM, strs)
			if strs, err = r.Strs(); err != nil {
				return err
			}
			format.Fill(global.GlobalNames, strs)
			// Go extension. A reference save ends here; a save without the
			// flag predates it, so AllRead starts cleared.
			global.AllRead = false
			if !r.IsEmpty() {
				if global.AllRead, err = r.Bool(); err != nil {
					return err
				}
			}
		case "kidoku":
			count, err := r.Len()
			if err != nil {
				return err
			}
			if global.Kidoku == nil {
				global.Kidoku = make(map[int32][]uint64)
			}
			for i := 0; i < count; i++ {
				scene, err := r.I32()
				if err != nil {
					return err
				}
				words, err := r.Len()
				if err != nil {
					return err
				}
				bits := make([]uint64, words)
				for j := range bits {
					if bits[j], err = r.U64(); err != nil {
						return err
					}
				}
				global.Kidoku[scene] = bits
			}
		case "misc":
			if latest, err = r.I32(); err != nil {
				return err
			}
		case "settings":
			if settings != nil {
				if err := SettingsIORead(r, settings); err != nil {
					return err
				}
			}
		}
	}
	*m.Memory.Global = global
	m.LatestSave = latest
	if settings != nil && settings.VolumesChanged {
		m.Sys.Settings = settings.Settings
		m.Sys.Syscom = settings.Syscom
		m.Sys.VolumesChanged = true
	}
	return nil
}
