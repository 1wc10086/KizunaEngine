package gfx

import "encoding/binary"

const (
	firstImageCursor = 100
	lastImageCursor  = 255
)

// imageCursor 保存 SDL 单色光标的 data/mask 语义。透明和反色都要等到最终帧合成时处理。
type imageCursor struct {
	width, height int
	hotX, hotY    int
	pixels        []byte
}

// SetCursorType 对应 ags_setCursorType。系统形状由宿主提供，自定义形状在光栅帧合成。
func (a *AGS) SetCursorType(typ int) {
	if typ >= 1 && typ <= 13 {
		a.imageCursorType = 0
	} else if !a.NoImageCursor && a.imageCursors[typ] != nil {
		a.imageCursorType = typ
	}
}

// LoadCursor 对应 cursor_load。上游对 ANI 取最后一个可读取的单色帧。
func (a *AGS) LoadCursor(slot int, data []byte) bool {
	if a.NoImageCursor || slot < firstImageCursor || slot > lastImageCursor {
		return false
	}
	c := readMonoCursor(data)
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "ACON" {
		size := int(binary.LittleEndian.Uint32(data[4:8]))
		if size >= 4 && size <= len(data)-8 {
			c = lastANICursor(data[12:size+8], true)
		}
	}
	if c == nil {
		return false
	}
	if a.imageCursors == nil {
		a.imageCursors = make(map[int]*imageCursor)
	}
	a.imageCursors[slot] = c
	return true
}

func lastANICursor(data []byte, allowList bool) *imageCursor {
	var last *imageCursor
	for len(data) >= 8 {
		size := int(binary.LittleEndian.Uint32(data[4:8]))
		if size < 0 || size > len(data)-8 {
			break
		}
		body := data[8 : 8+size]
		var c *imageCursor
		switch string(data[:4]) {
		case "icon":
			c = readMonoCursor(body)
		case "LIST":
			if allowList && len(body) >= 4 && string(body[:4]) == "fram" {
				c = lastANICursor(body[4:], false)
			}
		}
		if c != nil {
			last = c
		}
		if advance := 8 + size + size%2; advance <= len(data) {
			data = data[advance:]
		} else {
			break
		}
	}
	return last
}

func readMonoCursor(data []byte) *imageCursor {
	if len(data) < 22 || binary.LittleEndian.Uint32(data[:4]) != 0x00020000 || binary.LittleEndian.Uint16(data[4:6]) == 0 {
		return nil
	}
	w, h := int(data[6]), int(data[7])
	length := int(binary.LittleEndian.Uint32(data[14:18]))
	offset := int(binary.LittleEndian.Uint32(data[18:22]))
	if w == 0 || h == 0 || offset < 22 || offset > len(data) || length < 48 || length > len(data)-offset {
		return nil
	}
	dib := data[offset : offset+length]
	header := int(binary.LittleEndian.Uint32(dib[:4]))
	if header < 40 || header > len(dib)-8 || int(binary.LittleEndian.Uint32(dib[4:8])) != w ||
		int(binary.LittleEndian.Uint32(dib[8:12])) != 2*h || binary.LittleEndian.Uint32(dib[12:16]) != 0x00010001 ||
		binary.LittleEndian.Uint32(dib[16:20]) != 0 {
		return nil
	}
	// BMP 掩码行以 32 位对齐，从底行存起。两个调色板项后紧跟 XOR 和 AND 平面。
	stride := ((w + 31) / 32) * 4
	size := stride * h
	if 2*size > len(dib)-header-8 {
		return nil
	}
	planes := dib[header+8:]
	c := &imageCursor{width: w, height: h, hotX: int(binary.LittleEndian.Uint16(data[10:12])),
		hotY: int(binary.LittleEndian.Uint16(data[12:14])), pixels: make([]byte, w*h)}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (h-1-y)*stride + x/8
			shift := uint(7 - x%8)
			xor := (planes[i] >> shift) & 1
			and := (planes[i+size] >> shift) & 1
			c.pixels[y*w+x] = xor | and<<1
		}
	}
	return c
}

// DrawCursorBGRA 只修改输出帧，屏幕抓取、场景拷贝和存档都仍读到原始画布。
func (a *AGS) DrawCursorBGRA(dst []byte, x, y int) {
	c := a.imageCursors[a.imageCursorType]
	view := a.ViewArea
	if c == nil || a.NoImageCursor || x < 0 || y < 0 || x >= view.W || y >= view.H || len(dst)/4/view.W < view.H {
		return
	}
	x, y = x-c.hotX, y-c.hotY
	for cy := max(0, -y); cy < min(c.height, view.H-y); cy++ {
		for cx := max(0, -x); cx < min(c.width, view.W-x); cx++ {
			pixel := (y+cy)*view.W + x + cx
			i := pixel * 4
			switch c.pixels[cy*c.width+cx] {
			case 0: // SDL mask=1, data=0: 白
				dst[i], dst[i+1], dst[i+2] = 255, 255, 255
			case 1: // SDL mask=1, data=1: 黑
				dst[i], dst[i+1], dst[i+2] = 0, 0, 0
			case 3: // SDL mask=0, data=1: 反色
				dst[i], dst[i+1], dst[i+2] = ^dst[i], ^dst[i+1], ^dst[i+2]
			}
		}
	}
}

// SetCursorMoveTime 对应 ags_setCursorMoveTime。
func (a *AGS) SetCursorMoveTime(msec int) { a.CursorMoveTime = msec }

// GetCursorMoveTime 对应 ags_getCursorMoveTime。
func (a *AGS) GetCursorMoveTime() int { return a.CursorMoveTime }
