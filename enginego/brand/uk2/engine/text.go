// 窗口文本（seg007/seg009）：`U2` 格式化、带 `\r \N \n \K \k \C \W`
// 转义序列的打字机渲染、翻页，以及格式化消息用的 Borland `sprintf`。
package engine

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"kizuna/enginego/brand/uk2/font"
)

// TEXT_BUFFER 是一个窗口文本缓冲区的字节数。
const TEXT_BUFFER = 0x7d0

// PrintfArg 是原版栈上压入的格式化参数：一个字或一个远指针。
type PrintfArg struct {
	Word  uint16
	Far   FarPtr
	IsFar bool
}

// sprintf 在字/远指针参数映像上实现 Borland vsprintf。
func (e *Engine) sprintf(format []byte, args []PrintfArg) []byte {
	stack := make([]byte, 0, len(args)*4)
	for _, arg := range args {
		if arg.IsFar {
			stack = append(stack,
				byte(arg.Far), byte(arg.Far>>8),
				byte(arg.Far>>16), byte(arg.Far>>24))
		} else {
			stack = append(stack, byte(arg.Word), byte(arg.Word>>8))
		}
	}
	at := 0
	word := func() uint16 {
		var lo, hi byte
		if at < len(stack) {
			lo = stack[at]
		}
		if at+1 < len(stack) {
			hi = stack[at+1]
		}
		at += 2
		return uint16(lo) | uint16(hi)<<8
	}
	var out []byte
	i := 0
	for i < len(format) && format[i] != 0 {
		c := format[i]
		if c != '%' {
			out = append(out, c)
			i++
			continue
		}
		i++
		left, zero, plus, space := false, false, false, false
	flags:
		for i < len(format) {
			switch format[i] {
			case '-':
				left = true
			case '0':
				zero = true
			case '+':
				plus = true
			case ' ':
				space = true
			case '#':
			default:
				break flags
			}
			i++
		}
		width := 0
		if i < len(format) && format[i] == '*' {
			// Borland：负宽度等价于 '-' 加正宽度。
			w := int16(word())
			if w < 0 {
				left = true
				width = int(-w)
			} else {
				width = int(w)
			}
			i++
		} else {
			for i < len(format) && format[i] >= '0' && format[i] <= '9' {
				width = width*10 + int(format[i]-'0')
				i++
			}
		}
		precision := 0
		hasPrecision := false
		if i < len(format) && format[i] == '.' {
			i++
			if i < len(format) && format[i] == '*' {
				precision = int(word())
				i++
			} else {
				for i < len(format) && format[i] >= '0' && format[i] <= '9' {
					precision = precision*10 + int(format[i]-'0')
					i++
				}
			}
			hasPrecision = true
		}
		long := false
		for i < len(format) {
			m := format[i]
			if m != 'l' && m != 'h' && m != 'F' && m != 'N' && m != 'L' {
				break
			}
			if m == 'l' {
				long = true
			}
			i++
		}
		if i >= len(format) {
			break
		}
		conv := format[i]
		i++
		var body []byte
		numeric := true
		switch conv {
		case 'd', 'i':
			var v int64
			if long {
				lo := word()
				hi := word()
				v = int64(int32(uint32(hi)<<16 | uint32(lo)))
			} else {
				v = int64(int16(word()))
			}
			var digits []byte
			if v < 0 {
				digits = []byte(strconv.FormatUint(uint64(-v), 10))
			} else {
				digits = []byte(strconv.FormatUint(uint64(v), 10))
			}
			if hasPrecision && len(digits) < precision {
				pad := make([]byte, precision-len(digits))
				for j := range pad {
					pad[j] = '0'
				}
				digits = append(pad, digits...)
			}
			if v < 0 {
				body = append(body, '-')
			} else if plus {
				body = append(body, '+')
			} else if space {
				body = append(body, ' ')
			}
			body = append(body, digits...)
		case 'u', 'x', 'X', 'o':
			var v uint64
			if long {
				lo := word()
				hi := word()
				v = uint64(uint32(hi)<<16 | uint32(lo))
			} else {
				v = uint64(word())
			}
			var digits []byte
			switch conv {
			case 'u':
				digits = []byte(strconv.FormatUint(v, 10))
			case 'x':
				digits = []byte(strconv.FormatUint(v, 16))
			case 'X':
				digits = []byte(strings.ToUpper(strconv.FormatUint(v, 16)))
			default:
				digits = []byte(strconv.FormatUint(v, 8))
			}
			if hasPrecision && len(digits) < precision {
				pad := make([]byte, precision-len(digits))
				for j := range pad {
					pad[j] = '0'
				}
				digits = append(pad, digits...)
			}
			body = digits
		case 'c':
			numeric = false
			body = append(body, byte(word()))
		case 's':
			numeric = false
			lo := word()
			hi := word()
			ptr := FarPtr(uint32(hi)<<16 | uint32(lo))
			var s []byte
			if ptr == 0 {
				s = []byte("(null)")
			} else {
				s = e.Mem.Cstr(ptr)
			}
			if hasPrecision && len(s) > precision {
				s = s[:precision]
			}
			body = s
		case '%':
			numeric = false
			body = append(body, '%')
		default:
			numeric = false
			body = append(body, conv)
		}
		if len(body) < width {
			pad := width - len(body)
			if left {
				for j := 0; j < pad; j++ {
					body = append(body, ' ')
				}
			} else if zero && numeric && !hasPrecision {
				sign := 0
				if len(body) > 0 && (body[0] == '-' || body[0] == '+' || body[0] == ' ') {
					sign = 1
				}
				padded := make([]byte, 0, len(body)+pad)
				padded = append(padded, body[:sign]...)
				for j := 0; j < pad; j++ {
					padded = append(padded, '0')
				}
				padded = append(padded, body[sign:]...)
				body = padded
			} else {
				padded := make([]byte, pad, pad+len(body))
				for j := range padded {
					padded[j] = ' '
				}
				body = append(padded, body...)
			}
		}
		out = append(out, body...)
	}
	return out
}

// text_command 是 sub_16F89(mode)：U2（mode 0）/ D0（mode 1）。
func (e *Engine) textCommand(mode uint16) error {
	id, err := e.exprWord()
	if err != nil {
		return err
	}
	var obj FarPtr
	if e.objIndex(id) == -1 {
		obj, err = e.windowDefault(id)
		if err != nil {
			return err
		}
	} else {
		obj = e.objAt(e.objIndex(id))
	}
	old := e.od(obj, 0x2e)
	e.Mem.Free(old)
	e.setOd(obj, 0x2e, 0)
	e.setOd(obj, 0x32, 0)
	e.setOd(obj, 0x36, 0)
	flags := e.ow(obj, 0x28) & 0x00ef
	e.setOw(obj, 0x28, flags)
	e.SetW(TEXT_DONE, 0)
	buffer := e.Mem.Alloc(TEXT_BUFFER)
	e.setOd(obj, 0x2e, buffer)
	e.setOd(obj, 0x32, buffer)
	e.setOd(obj, 0x36, buffer)
	ox, oy := e.ow(obj, 0x1e), e.ow(obj, 0x20)
	e.setOw(obj, 0x22, ox)
	e.setOw(obj, 0x24, oy)
	var stringPtrs []FarPtr
	var args []PrintfArg
	count := 0
	for {
		if count > 0x1e {
			return e.Fatal(0x0c)
		}
		value, err := e.expression()
		if err != nil {
			return err
		}
		if value == 0 {
			break
		}
		kind := e.W(OPERAND_KIND)
		if kind == 1 || kind == 2 {
			stringPtrs = append(stringPtrs, value)
			if count != 0 {
				args = append(args, PrintfArg{Far: value, IsFar: true})
			}
		} else {
			args = append(args, PrintfArg{Word: e.Mem.Rw(value)})
		}
		count++
	}
	var format []byte
	if len(stringPtrs) > 0 {
		format = e.Mem.Cstr(stringPtrs[0])
	}
	text := e.sprintf(format, args)
	e.Mem.StrcpyBytes(buffer, text)
	if len(text) > TEXT_BUFFER {
		return e.Fatal(0x19)
	}
	for j := len(stringPtrs) - 1; j >= 0; j-- {
		e.freeExpr(stringPtrs[j])
	}
	if mode != 0 {
		// 参考实现这里只是 log::info!("uk2 D0: ...")。
		return nil
	}
	if e.ShiftState()&1 == 0 && e.W(W_28FF0) != 0 {
		e.SetW(TEXT_SPEED, e.W(W_28FF0))
	} else {
		e.SetW(TEXT_SPEED, 1000)
	}
	obj = e.objPtr(id)
	if e.Trace {
		fmt.Fprintf(os.Stderr, "U2 id=%d flags=%04x index=%d count=%d\n",
			id, e.ow(obj, 0x28), e.objIndex(id), e.objCount())
	}
	if e.W(W_27140) != 0 || e.ow(obj, 0x28)&0x0001 == 0 { // object flag::VISIBLE
		raised, err := e.objRaise(id)
		if err != nil {
			return err
		}
		if raised == 0 {
			if _, err := e.objRedraw(-1); err != nil {
				return err
			}
		}
	} else {
		saved := e.W(FORCE_REDRAW)
		e.SetW(FORCE_REDRAW, 0)
		index := e.objIndex(id)
		if _, err := e.objRedraw(index); err != nil {
			return err
		}
		e.SetW(FORCE_REDRAW, saved)
	}
	e.SetW(TEXT_SPEED, 0)
	return nil
}

// draw_text 是 sub_171C6：绘制对象文本的当前页。
func (e *Engine) drawText(index int32) error {
	i := index
	obj := e.objActive(&i)
	if obj == 0 {
		return nil
	}
	index = i
	base := e.od(obj, 0x2e)
	page := e.od(obj, 0x36)
	if base == 0 || e.Mem.Rb(page) == 0 {
		e.SetW(TEXT_DONE, 1)
		return nil
	}
	raw := false
	digits := false
	cursor := e.W(CURSOR_SHOWN)
	e.setOd(obj, 0x32, page)
	originX := e.ow(obj, 0x1e)
	p := page
	charStart := page
	for {
		c := e.Mem.Rb(p)
		if c == 0 {
			break
		}
		if c == '\\' {
			command := e.Mem.Rb(ptrAdd(p, 1))
			livePage := e.od(obj, 0x36)
			switch command {
			case 'r':
				if livePage <= p {
					e.setOw(obj, 0x22, originX)
					y := e.ow(obj, 0x24) + 16
					e.setOw(obj, 0x24, y)
				}
			case 'N':
				digits = true
			case 'n':
				digits = false
			case 'K':
				raw = false
			case 'k':
				raw = true
			case 'C':
				p = ptrAdd(p, 1)
				d := e.Mem.Rb(ptrAdd(p, 1))
				var colour uint16
				if d >= 'A' {
					colour = uint16(d) - 0x37
				} else {
					colour = uint16(d) - 0x30
				}
				e.SetW(TEXT_COLOUR, colour)
			case 'W':
				// 这个版本里延时被禁用（test al, 0）。
				p = ptrAdd(p, 3)
			}
			p = ptrAdd(p, 2)
			continue
		}
		charStart = p
		var glyph []byte
		if c >= '0' && c <= '9' && digits {
			glyph = []byte{0x82, 0x4f + (c - '0')}
		} else if e.textEncoding.IsSingleByte(c) {
			if raw {
				glyph = []byte{c}
			} else {
				table := e.Mem.D(ZENKAKU_TABLE)
				entry := ptrAdd(table, int32(c)*2)
				glyph = []byte{e.Mem.Rb(entry), e.Mem.Rb(ptrAdd(entry, 1))}
			}
		} else if e.textEncoding != font.ShiftJIS {
			glyph = []byte{font.ForeignGlyph, c, e.Mem.Rb(ptrAdd(p, 1))}
			p = ptrAdd(p, 1)
		} else {
			glyph = []byte{c, e.Mem.Rb(ptrAdd(p, 1))}
			p = ptrAdd(p, 1)
		}
		p = ptrAdd(p, 1)
		if e.od(obj, 0x36) > charStart {
			continue
		}
		result, err := e.drawTextChar(glyph, index)
		if err != nil {
			return err
		}
		if result != 0 {
			if e.W(W_28FF2) == 0 || e.W(TEXT_SPEED) == 0 {
				e.setOd(obj, 0x36, charStart)
				e.cursorShow(cursor)
				return nil
			}
			if err := e.textScrollLine(obj); err != nil {
				return err
			}
			e.setOd(obj, 0x36, charStart)
			e.setOd(obj, 0x32, charStart)
		}
		speed := e.W(TEXT_SPEED)
		if speed < 1000 && e.ShiftState()&1 == 0 {
			if err := e.DelayMs(uint32(speed)); err != nil {
				return err
			}
		}
	}
	start := e.od(obj, 0x32)
	e.setOd(obj, 0x36, start)
	e.SetW(TEXT_DONE, 1)
	e.cursorShow(cursor)
	return nil
}

// textScrollLine 把文本窗口上滚一行（sub_171C6 的一部分）。
func (e *Engine) textScrollLine(obj FarPtr) error {
	x1 := e.osw(obj, 0x0a) + e.osw(obj, 0x1e)
	x2 := e.osw(obj, 0x0e)
	y1 := e.osw(obj, 0x0c) + e.osw(obj, 0x20)
	y2 := e.osw(obj, 0x10)
	if x1 < 0 {
		x1 = 0
	}
	if x2 > 0x4f {
		x2 = 0x4f
	}
	if y1 < 0 {
		y1 = 0
	}
	if y2 > 0x27f {
		y2 = 0x27f
	}
	if x2 <= x1 || y2 <= y1 {
		return nil
	}
	e.cursorShow(0)
	page := int(e.W(DISPLAY_PAGE))
	width := int(x2 - x1 + 1)
	rows := int(y2 - (y1 + 16) + 1)
	if rows < 0 {
		rows = 0
	}
	e.Vram.CopyRows(
		page,
		int(y1)*80+int(x1),
		int(y1+16)*80+int(x1),
		width,
		rows,
	)
	y := e.ow(obj, 0x14) - e.ow(obj, 0x20)
	e.setOw(obj, 0x24, y)
	owner := uint16(e.ob(obj, 0x2b))
	chip := uint16(e.ob(obj, 0x2a)) + 4
	chips := e.Mem.D(WIN_CHIPS)
	bottom := y2 - 16
	x := x1
	for x < x2 {
		e.drawChip(x, bottom, chips, chip, 2, owner)
		x += 2
	}
	if e.ShiftState()&1 != 0 {
		wait := e.W(W_28FEC)
		if err := e.DelayMs(uint32(wait)); err != nil {
			return err
		}
	}
	return nil
}

// drawTextChar 是 sub_16BA9(glyph, index)：在文本光标处画一个字符。
func (e *Engine) drawTextChar(glyph []byte, index int32) (int32, error) {
	obj := e.objAt(index)
	w := e.osw(obj, 0x12)
	h := e.osw(obj, 0x14)
	ox := e.osw(obj, 0x1e)
	oy := e.osw(obj, 0x20)
	if e.osw(obj, 0x22) >= w-ox {
		y := e.ow(obj, 0x24) + 16
		e.setOw(obj, 0x24, y)
		e.setOsw(obj, 0x22, ox)
	}
	if e.osw(obj, 0x24) >= h-oy {
		return -1, nil
	}
	var first byte
	if len(glyph) > 0 {
		first = glyph[0]
	}
	width := int32(2)
	if first < 0x80 || (first >= 0xa0 && first < 0xe0) {
		width = 1
	}
	col := e.osw(obj, 0x0a) + e.osw(obj, 0x22)
	y := e.osw(obj, 0x0c) + e.osw(obj, 0x24)
	owner := uint16(e.ob(obj, 0x2b))
	s1 := e.cellState(col, y, owner)
	s2 := e.cellState(col+1, y, owner)
	draw := !(s1 == 0 || s1 == 4 || s2 == 0 || s2 == 4)
	if draw && e.W(FORCE_REDRAW) != 0 && s1 == 3 && s2 == 3 {
		draw = false
	}
	if draw {
		x := col * 8
		style := e.W(GLYPH_STYLE)
		variant := int32(s1)
		switch {
		case style <= 3:
			e.SetW(GLYPH_OP, 1)
			variant = int32(style)
		case style <= 7:
			e.SetW(GLYPH_OP, 3)
			variant = int32(style) - 4
		case style == 8:
			e.SetW(GLYPH_OP, 2)
			variant = int32(style) - 7
		}
		if e.osw(obj, 0x22)+width >= w {
			switch e.W(GLYPH_OP) {
			case 3:
				e.SetW(GLYPH_OP, 4)
			case 1:
				e.SetW(GLYPH_OP, 2)
			}
		}
		shadow := e.W(TEXT_SHADOW)
		outline := e.W(TEXT_OUTLINE)
		colour := e.W(TEXT_COLOUR)
		switch variant {
		case 0:
			e.drawGlyph(glyph, x-1, y-1, shadow, 0)
			e.drawGlyph(glyph, x, y, outline, 0)
		case 1:
			e.drawGlyph(glyph, x, y, colour, 1)
		case 2:
			e.drawGlyph(glyph, x, y, colour, 0)
		case 3:
			for _, d := range [][2]int32{{-1, -1}, {1, -1}, {-1, 1}, {1, 1}} {
				e.drawGlyph(glyph, x+d[0], y+d[1], shadow, 0)
			}
			e.drawGlyph(glyph, x, y, outline, 0)
		}
	}
	cx := e.osw(obj, 0x22) + width
	e.setOsw(obj, 0x22, cx)
	if h-oy > e.osw(obj, 0x24) {
		return 0, nil
	}
	return -1, nil
}

// textScrollRequest 是 sub_1E204(direction)：文本窗口翻页（5 下一页、
// 6 第一页）或地图/芯片视图滚动（5 下、6 上、7 右、8 左）。
// 顶层对象有文本时返回 1。
func (e *Engine) textScrollRequest(direction uint16) (uint16, error) {
	obj := e.objAt(e.objCount() - 1)
	text := e.od(obj, 0x2e)
	if text != 0 {
		if e.W(W_28FF0) != 0 {
			e.SetW(TEXT_SPEED, e.W(W_28FF0))
		}
		start := e.od(obj, 0x32)
		if direction == 6 && start != text {
			e.setOd(obj, 0x32, text)
			if err := e.objDrawContent(-1); err != nil {
				return 0, err
			}
		}
		end := e.od(obj, 0x36)
		if direction == 5 && start != end {
			e.setOd(obj, 0x32, end)
			if err := e.objDrawContent(-1); err != nil {
				return 0, err
			}
		}
		e.SetW(TEXT_SPEED, 0)
		return 1, nil
	}
	step := int32(1)
	if e.ShiftState()&1 != 0 {
		step = 4
	}
	sx := e.osw(obj, 0x22)
	sy := e.osw(obj, 0x24)
	right := sx + e.osw(obj, 0x12)/2
	bottom := sy + e.osw(obj, 0x14)/16
	mapPtr := e.od(obj, 0x4e)
	if mapPtr != 0 {
		mw := int32(int16(e.Mem.Rw(mapPtr)))
		mh := int32(int16(e.Mem.Rw(ptrAdd(mapPtr, 2))))
		moved := false
		switch direction {
		case 5:
			if mh >= bottom+step {
				e.setOsw(obj, 0x24, sy+step)
				moved = true
			} else {
				return 0, nil
			}
		case 6:
			if sy-step >= 0 {
				e.setOsw(obj, 0x24, sy-step)
				moved = true
			} else {
				return 0, nil
			}
		case 7:
			if right+step <= mw {
				e.setOsw(obj, 0x22, sx+step)
				moved = true
			} else {
				return 0, nil
			}
		case 8:
			if sx-step >= 0 {
				e.setOsw(obj, 0x22, sx-step)
				moved = true
			} else {
				return 0, nil
			}
		default:
			moved = true
		}
		if moved {
			if err := e.objDrawContent(-1); err != nil {
				return 0, err
			}
		}
	}
	if e.od(obj, 0x5a) != 0 {
		limH := e.osw(obj, 0x1c) / 16
		limW := e.osw(obj, 0x1a) / 2
		sx := e.osw(obj, 0x22)
		sy := e.osw(obj, 0x24)
		moved := false
		switch direction {
		case 5:
			if limH >= bottom+step {
				e.setOsw(obj, 0x24, sy+step)
				moved = true
			} else {
				return 0, nil
			}
		case 6:
			if sy-step >= 0 {
				e.setOsw(obj, 0x24, sy-step)
				moved = true
			} else {
				return 0, nil
			}
		case 7:
			if limW >= right+step {
				e.setOsw(obj, 0x22, sx+step)
				moved = true
			} else {
				return 0, nil
			}
		case 8:
			if sx-step >= 0 {
				e.setOsw(obj, 0x22, sx-step)
				moved = true
			} else {
				return 0, nil
			}
		default:
			moved = true
		}
		if moved {
			if err := e.objDrawContent(-1); err != nil {
				return 0, err
			}
		}
	}
	return 0, nil
}

// invertCells 是 sub_17622(x1, y1, x2, y2, id, planes)：按单元矩形反色
// （坐标相对于窗口内容，除非 id 是 1000）。
func (e *Engine) invertCells(x1, y1, x2, y2 int32, id uint16, planes uint16) {
	cursor := e.W(CURSOR_SHOWN)
	ax := x1 * 2
	bx := x2*2 + 1
	ay := y1 * 16
	by := y2*16 + 15
	if id == 1000 {
		e.Vram.Invert(int(ax), int(ay), int(bx), int(by), planes)
		e.cursorShow(cursor)
		return
	}
	obj := e.objPtr(id)
	if obj == 0 {
		return
	}
	ax += e.osw(obj, 0x0a)
	bx += e.osw(obj, 0x0a)
	ay += e.osw(obj, 0x0c)
	by += e.osw(obj, 0x0c)
	y := ay
	for y < by {
		x := ax
		for x < bx {
			state := e.cellState(x, y, id)
			if state == 1 || state == 3 {
				e.Vram.Invert(int(x), int(y), int(x+1), int(y+15), planes)
			}
			x += 2
		}
		y += 16
	}
	e.cursorShow(cursor)
}
