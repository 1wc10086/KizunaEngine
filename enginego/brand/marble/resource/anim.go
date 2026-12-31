package resource

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"io"
	"time"
)

type animSpan struct{ offset, size int64 }

type animFrame struct {
	animSpan
	position image.Point
	mode     uint16
}

// AnimationStream indexes one mg_anim entry. Frames can repeat the same
// offset and length (even across nonadjacent ticks); keeping the archive as a
// SectionReader avoids loading the roughly 100 MB opening into the Go heap.
type AnimationStream struct {
	reader        *io.SectionReader
	Width, Height int
	Interval      time.Duration
	frames        []animFrame
	audio         animSpan
}

// OpenAnimation reads ANIM's header, per-frame auxiliary tables, offsets and
// byte counts. This is the table layout documented by GARbro's MIT-licensed
// VideoANIM reader; see NOTICE alongside the other Marble decoders.
func OpenAnimation(r *io.SectionReader) (*AnimationStream, error) {
	if r == nil {
		return nil, fmt.Errorf("marble: nil ANIM entry")
	}
	var hdr [24]byte
	if _, err := r.ReadAt(hdr[:], 0); err != nil {
		return nil, fmt.Errorf("marble: read ANIM header: %w", err)
	}
	u32 := binary.LittleEndian.Uint32
	count, ms := int64(u32(hdr[:4])), int64(u32(hdr[4:8]))
	w, h := int64(u32(hdr[8:12])), int64(u32(hdr[12:16]))
	if count < 1 || count > 36000 || ms < 1 || ms > 1000 || w < 1 || h < 1 || w > 4096 || h > 4096 || w*h > 4096*2160 {
		return nil, fmt.Errorf("marble: invalid ANIM dimensions, duration or frame count")
	}
	indexEnd := 24 + count*14
	if indexEnd > r.Size() {
		return nil, fmt.Errorf("marble: truncated ANIM table")
	}
	out := &AnimationStream{reader: r, Width: int(w), Height: int(h), Interval: time.Duration(ms) * time.Millisecond,
		frames: make([]animFrame, count), audio: animSpan{int64(u32(hdr[20:24])), int64(u32(hdr[16:20]))}}
	within := func(s animSpan) bool {
		return s.offset >= indexEnd && s.offset <= r.Size() && s.size <= r.Size()-s.offset
	}
	if out.audio.size > 0 && (!within(out.audio) || out.audio.size > 64<<20) {
		return nil, fmt.Errorf("marble: invalid ANIM soundtrack range")
	}
	tbl := make([]byte, count*14)
	if _, err := r.ReadAt(tbl, 24); err != nil {
		return nil, err
	}
	u16 := binary.LittleEndian.Uint16
	for i := int64(0); i < count; i++ {
		mode := u16(tbl[i*2:])
		if mode > 2 || i == 0 && mode != 0 {
			return nil, fmt.Errorf("marble: invalid ANIM frame kind %d at %d", mode, i)
		}
		at := image.Pt(int(int16(u16(tbl[count*2+i*2:]))), int(int16(u16(tbl[count*4+i*2:]))))
		span := animSpan{int64(u32(tbl[count*6+i*4:])), int64(u32(tbl[count*10+i*4:]))}
		if mode != 1 && (!within(span) || span.size == 0 || span.size > 16<<20 ||
			out.audio.size > 0 && span.offset < out.audio.offset+out.audio.size && out.audio.offset < span.offset+span.size) {
			return nil, fmt.Errorf("marble: invalid ANIM frame range %d", i)
		}
		out.frames[i] = animFrame{span, at, mode}
	}
	return out, nil
}

func (a *AnimationStream) FrameCount() int { return len(a.frames) }

// RenderTick applies enough frames to reach to from from. A full frame starts
// a new canvas, a hold tick keeps it, and a patch modifies only its rectangle.
// On a late tick seek back to the most recent full frame as the original does;
// applying only the target JPEG would lose patches from skipped display ticks.
func (a *AnimationStream) RenderTick(dst *image.RGBA, from, to int) (bool, error) {
	if to < 0 || to >= len(a.frames) || from < -1 || from >= len(a.frames) ||
		dst == nil || dst.Bounds() != image.Rect(0, 0, a.Width, a.Height) {
		return false, fmt.Errorf("marble: invalid ANIM tick %d to %d", from, to)
	}
	if to == from {
		return false, nil
	}
	start := to
	for start > 0 && a.frames[start].mode != 0 {
		start--
	}
	if from < to {
		start = max(start, from+1)
	}
	changed := false
	for i := start; i <= to; i++ {
		cur := a.frames[i]
		if cur.mode == 1 || i > start && cur.animSpan == a.frames[i-1].animSpan && cur.position == a.frames[i-1].position && a.frames[i-1].mode != 1 {
			continue
		}
		r := io.NewSectionReader(a.reader, cur.offset, cur.size)
		cfg, err := jpeg.DecodeConfig(r)
		if err != nil {
			return false, fmt.Errorf("marble: ANIM JPEG %d: %w", i, err)
		}
		pt := cur.position
		if cur.mode == 0 {
			pt = image.Point{}
		}
		box := image.Rectangle{Min: pt, Max: pt.Add(image.Pt(cfg.Width, cfg.Height))}
		if cfg.Width < 1 || cfg.Height < 1 || !box.In(dst.Bounds()) || cur.mode == 0 && box != dst.Bounds() {
			return false, fmt.Errorf("marble: ANIM JPEG %d outside its canvas", i)
		}
		if _, err := r.Seek(0, io.SeekStart); err != nil {
			return false, err
		}
		img, err := jpeg.Decode(r)
		if err != nil {
			return false, fmt.Errorf("marble: ANIM JPEG %d: %w", i, err)
		}
		draw.Draw(dst, box, img, img.Bounds().Min, draw.Src)
		changed = true
	}
	return changed, nil
}

func (a *AnimationStream) Soundtrack() ([]byte, error) {
	if a.audio.size == 0 {
		return nil, nil
	}
	buf := make([]byte, a.audio.size)
	if _, err := a.reader.ReadAt(buf, a.audio.offset); err != nil {
		return nil, fmt.Errorf("marble: read ANIM soundtrack: %w", err)
	}
	return buf, nil
}
