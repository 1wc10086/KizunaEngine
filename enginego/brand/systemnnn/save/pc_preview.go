package save

// PC save preview and format-level transfer helpers. The session layer builds
// a PCSave from runtime state (ExportPC) or applies a parsed PCSave to it
// (RestorePC); everything here stays independent of game/session packages.

import (
	"bytes"
)

// PCPreview is the cheap slot-list view of a story save: date, artwork id,
// large-comment summary, optional thumbnail pixels and GAMEVAR values.
type PCPreview struct {
	Time    [7]int
	Artwork int
	Width   int
	Height  int
	Summary string
	Pixels  []uint32
	Vars    []Value
}

// PCGameDate is the in-game calendar derived from two GAMEVAR entries.
type PCGameDate struct {
	Valid               bool
	Year, Date          int
	Month, Day, Weekday int
}

// InspectPCSave parses only what a slot list needs. pictureBudget caps the
// copied thumbnail pixels (0 disables them). The returned data is fully
// validated by ParsePCSave first, so a truncated file yields an error instead
// of a partial preview.
func InspectPCSave(data []byte, pictureBudget int) (*PCPreview, error) {
	if len(data) < PCHeaderSize {
		return nil, pcInvalid("incomplete PC save header")
	}
	start := 16
	end := bytes.IndexByte(data[start:PCHeaderSize], 0)
	if end < 0 {
		end = PCHeaderSize
	} else {
		end += start
	}
	saved, err := ParsePCSave(data, string(data[start:end]))
	if err != nil {
		return nil, err
	}
	status := &saved.Status
	time := status.SavedAt
	result := &PCPreview{
		Time:    [7]int{time.Year, time.Month, time.Day, time.Hour, time.Minute, time.Second, time.Millisecond},
		Artwork: status.Remaining,
	}
	for _, comment := range status.LargeComments {
		if comment == "" {
			continue
		}
		if result.Summary != "" {
			result.Summary += "\n"
		}
		result.Summary += comment
	}
	if result.Summary == "" && (status.GameMode == pcPrintMode || status.GameMode == pcSelectMode) {
		// Older files have no automatic comment. MESSAGE has separate rows and
		// row zero can be a name, so without the game's layout keep all rows.
		// Other modes retain inactive print bytes, not current visible text.
		count := status.MessageCount
		if status.GameMode == pcSelectMode {
			count = status.SelectCount
		}
		if count < 0 {
			count = 0
		}
		if count > len(saved.Messages) {
			count = len(saved.Messages)
		}
		var text []byte
		for i := 0; i < count; i++ {
			if saved.Messages[i] == "" {
				continue
			}
			if len(text) != 0 {
				text = append(text, ' ')
			}
			text = append(text, saved.Messages[i]...)
		}
		result.Summary = pcTextSummary(text, 40, 254)
	}
	thumbnail := &saved.Thumbnail
	if pictureBudget < 0 {
		pictureBudget = 0
	}
	if thumbnail.Width <= 512 && thumbnail.Height <= 512 && len(thumbnail.Pixels) <= pictureBudget {
		result.Width = thumbnail.Width
		result.Height = thumbnail.Height
		result.Pixels = make([]uint32, len(thumbnail.Pixels))
		for i, pixel := range thumbnail.Pixels {
			result.Pixels[i] = pixel | 0xff000000
		}
	}
	result.Vars = saved.Vars
	return result, nil
}

// cp932Lead reports a CP932 lead byte (same ranges as the reference).
func cp932Lead(c byte) bool {
	return (c >= 0x81 && c <= 0x9f) || (c >= 0xe0 && c <= 0xfc)
}

// pcTextSummary is the two-byte-text branch of runtime_text_summary: walk
// whole CP932 pairs (their second byte may be '#'), collapse whitespace, and
// stop at the byte or character limit. The one-byte markup branch is not
// needed for PC saves, which always use the two-byte text mode here.
func pcTextSummary(text []byte, characterLimit, byteLimit int) string {
	width := func(at int) int {
		if at >= len(text) || text[at] == 0 {
			return 0
		}
		if !cp932Lead(text[at]) {
			return 1
		}
		if at+1 < len(text) && text[at+1] != 0 {
			return 2
		}
		return 0
	}
	result := make([]byte, 0, minInt(len(text), byteLimit))
	characters := 0
	space := false
	for at := 0; at < len(text); {
		size := width(at)
		if size == 0 {
			break
		}
		unit := text[at : at+size]
		if (size == 1 && (unit[0] == ' ' || unit[0] == '\t' || unit[0] == '\r' || unit[0] == '\n')) ||
			(size == 2 && unit[0] == 0x81 && unit[1] == 0x40) {
			space = len(result) != 0
			at += size
			continue
		}
		gap := 0
		if space {
			gap = 1
		}
		if size+gap > byteLimit-len(result) || 1+gap > characterLimit-characters {
			break
		}
		if space {
			result = append(result, ' ')
			characters++
			space = false
		}
		result = append(result, unit...)
		characters++
		at += size
	}
	return string(result)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// GameWeekday is the reference weekday_ymd: 0 = Sunday. int64 arithmetic
// keeps absurd years (including negative ones) from overflowing.
func GameWeekday(year, month, day int) int {
	y := int64(year)
	m := int64(month)
	d := int64(day)
	if m <= 2 {
		y--
		m += 12
	}
	raw := (y + y/4 - y/100 + y/400 + (13*m+8)/5 + d) % 7
	if raw < 0 {
		raw += 7
	}
	return int(raw)
}

// ResolveGameDate derives the calendar from GAMEVAR slots. A missing year
// variable defaults to 2000 and a missing date variable to 0, matching the
// original CPrintGameDate/CGameCallBack behavior. Out-of-range indices mean
// the save's variable layout does not match this game.
func ResolveGameDate(vars []Value, yearVar, dateVar int) PCGameDate {
	out := PCGameDate{Year: 2000}
	if yearVar < 0 && dateVar < 0 {
		return out
	}
	if (yearVar >= 0 && yearVar >= len(vars)) || (dateVar >= 0 && dateVar >= len(vars)) {
		return out
	}
	out.Valid = true
	out.Year = 2000
	if yearVar >= 0 {
		out.Year = int(vars[yearVar])
	}
	if dateVar >= 0 {
		out.Date = int(vars[dateVar])
	}
	out.Month = out.Date / 100
	out.Day = out.Date % 100
	out.Weekday = GameWeekday(out.Year, out.Month, out.Day)
	return out
}

// ThumbnailFromPixels downsamples a preview image to the PC thumbnail size by
// nearest neighbor, exactly like make_pc_save: the source index is
// (y*srcH/dstH)*srcW + x*srcW/dstW. Alpha is dropped.
func ThumbnailFromPixels(pixels []uint32, pictureWidth, pictureHeight, width, height int) (PCThumbnail, error) {
	var out PCThumbnail
	if pictureWidth < 1 || pictureHeight < 1 || pictureWidth > 512 || pictureHeight > 512 {
		return out, pcInvalid("invalid PC save preview")
	}
	if width < 1 || height < 1 || width > 4096 || height > 4096 ||
		uint64(width)*uint64(height) > pcMaxThumbnailPixels {
		return out, pcInvalid("invalid PC thumbnail size")
	}
	if len(pixels) != pictureWidth*pictureHeight {
		return out, pcInvalid("invalid PC save preview length")
	}
	out.Width = width
	out.Height = height
	out.Pixels = make([]uint32, 0, width*height)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			offset := (y*pictureHeight/height)*pictureWidth + x*pictureWidth/width
			out.Pixels = append(out.Pixels, pixels[offset]&0x00ffffff)
		}
	}
	return out, nil
}

// RestorePC parses a story save with the standard SAVEDATA header. It is the
// format half of the reference restore_pc_save; the session layer applies the
// returned Save to runtime state.
func RestorePC(data []byte) (*PCSave, error) {
	return ParsePCSave(data, "SAVEDATA")
}

// PCRestoreTarget is implemented by the session layer to apply a fully
// validated PC save to runtime state.
type PCRestoreTarget interface {
	ApplyPCSave(save *PCSave) error
}

// RestorePCInto parses and validates data first, then calls target exactly
// once. A malformed file never reaches the target, so no half-applied state
// is possible.
func RestorePCInto(data []byte, target PCRestoreTarget) error {
	saved, err := RestorePC(data)
	if err != nil {
		return err
	}
	if target == nil {
		return nil
	}
	return target.ApplyPCSave(saved)
}

// ExportPC serializes a Save built by the session layer.
func ExportPC(save *PCSave) ([]byte, error) {
	return WritePCSave(save)
}

// LoadPCCandidate parses a load candidate. When the candidate carries no LOG
// block, the previous session's backlog is inherited, mirroring the reference
// load_pc_save(previous) fallback. At this layer the previous PC log is the
// only backlog representation available, so it is copied verbatim.
func LoadPCCandidate(data []byte, previous *PCSave) (*PCSave, error) {
	saved, err := ParsePCSave(data, "SAVEDATA")
	if err != nil {
		return nil, err
	}
	if saved.Log == nil && previous != nil && previous.Log != nil {
		saved.Log = clonePCLog(previous.Log)
	}
	return saved, nil
}

func clonePCLog(log *PCLog) *PCLog {
	if log == nil {
		return nil
	}
	copyLog := *log
	copyLog.Entries = append([]PCLogEntry(nil), log.Entries...)
	return &copyLog
}
