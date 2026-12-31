// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"image"
	"math"
	"strconv"
)

type numberCell struct {
	pattern int32
	visible bool
}

// numberCells follows update_number_backend. Unoccupied cells still advance
// the cursor, so fixed-width counters stay right aligned as digits change.
func numberCells(o *object) [16]numberCell {
	var cells [16]numberCell
	keta := int(min(16, max(0, o.numParam[0])))
	zeroFill := o.numParam[1] != 0
	for i := 0; zeroFill && i < keta; i++ {
		cells[i].visible = true
	}
	number := o.numberValue
	magnitude := uint64(number)
	if number < 0 {
		magnitude = -magnitude // Unsigned arithmetic also handles MinInt64.
	}
	digits := strconv.FormatUint(magnitude, 10)
	position := max(0, keta-len(digits))
	if number < 0 || o.numParam[2] != 0 {
		signPosition := 0
		if !zeroFill && o.numParam[3] != 0 {
			signPosition = max(0, position-1)
		}
		signPattern := int32(12)
		if number < 0 {
			signPattern = 10
		} else if number > 0 {
			signPattern = 11
		}
		cells[signPosition] = numberCell{signPattern, true}
		position = max(position, signPosition+1)
	}
	for i := 0; i < len(digits) && position+i < len(cells); i++ {
		cells[position+i] = numberCell{int32(digits[i] - '0'), true}
	}
	for i := range cells {
		cells[i].pattern = int32(min(math.MaxInt32, max(0, int64(o.pattern)+int64(cells[i].pattern))))
	}
	return cells
}

func (r *Runtime) ensurePatternAlbum(o *object) {
	if o.album == nil && o.file != "" && !o.patternAlbumTried {
		o.patternAlbumTried = true
		// Load frame zero to open the album even when a scripted cut
		// is currently out of range.
		o.album, _, _ = r.store.load(o.file, 0)
	}
}

func (r *Runtime) appendNumberSprites(dst []sprite, o *object, base affine, alpha int32, clip image.Rectangle, stage, rootIdx, sorterOrder, sorterLayer, rootOrder, rootLayer, tone, mask int32, fx spriteEffects) []sprite {
	if alpha == 0 {
		return dst
	}
	r.ensurePatternAlbum(o)
	if o.album == nil {
		return dst
	}
	defaultFrame, _ := r.store.frame(o.album, o.pattern)
	offset := int64(0)
	for _, cell := range numberCells(o) {
		frame, _ := r.store.frame(o.album, cell.pattern)
		if cell.visible && frame != nil {
			// The offset is local to the object, so all digits rotate
			// and scale around a shared origin.
			ax := float64(offset) - float64(frame.CenterX)
			ay := -float64(frame.CenterY)
			aff := base
			aff.tx += base.ax*ax + base.bx*ay
			aff.ty += base.ay*ax + base.by*ay
			dst = r.appendObjectSprite(dst, o, frame, aff, alpha, clip, stage, rootIdx, sorterOrder, sorterLayer, rootOrder, rootLayer, tone, mask, fx, nil)
		}
		offset = numberAdvance(offset, int64(o.numParam[5]))
		if o.numParam[4] == 0 {
			if frame == nil {
				frame = defaultFrame
			}
			if frame != nil {
				offset = numberAdvance(offset, int64(frame.Width))
			}
		}
	}
	return dst
}

func numberAdvance(offset, step int64) int64 {
	return min(math.MaxInt32, max(math.MinInt32, offset+step))
}
