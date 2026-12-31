package classic

import (
	"strings"
	"unicode/utf16"
)

// 游戏用的是 Win32 对话框资源。读取资源目录时，目录项使用相对
// .rsrc 根的偏移，而数据项使用映像 RVA，两者不能混用。
type dialogPage struct {
	id, w, h int
	title    string
	controls []winControl
}
type winControl struct {
	id, x, y, w, h int
	style          uint32
	class          int
	name, label    string
}

func resourceBlobs(b []byte, p program, typ int, ids []int) map[int][]byte {
	if len(p) == 0 || len(b) < 64 {
		return nil
	}
	h := num(b[60:])
	if h < 0 || h > len(b)-144 || word(b[h+20:]) < 120 {
		return nil
	}
	base := le.Uint32(b[h+52:])
	at := func(rva uint32) []byte {
		if base+rva < base {
			return nil
		}
		return p.at(base + rva)
	}
	root := at(le.Uint32(b[h+136:]))
	size := num(b[h+140:])
	if size < 16 || size > len(root) {
		return nil
	}
	root = root[:size]
	entries := func(off uint32) []byte {
		n := int(off & 0x7fffffff)
		if n > len(root)-16 {
			return nil
		}
		count := word(root[n+12:]) + word(root[n+14:])
		if count > 2048 || count > (len(root)-n-16)/8 {
			return nil
		}
		return root[n+16 : n+16+count*8]
	}
	find := func(off uint32, id int) uint32 {
		for d := entries(off); len(d) >= 8; d = d[8:] {
			if num(d) == id {
				return le.Uint32(d[4:])
			}
		}
		return 0
	}
	dialogs := find(0, typ)
	if dialogs>>31 == 0 {
		return nil
	}
	out := map[int][]byte{}
	for _, id := range ids {
		lang := find(dialogs, id)
		if lang>>31 == 0 {
			continue
		}
		d := entries(lang)
		if len(d) < 8 {
			continue
		}
		off := num(d[4:])
		if off < 0 || off > len(root)-16 {
			continue
		}
		blob := at(le.Uint32(root[off:]))
		n := num(root[off+4:])
		if n < 18 || n > 65536 || n > len(blob) {
			continue
		}
		out[id] = blob[:n]
	}
	return out
}
func dialogResources(b []byte, p program) []dialogPage {
	// 仅在没有独立声音页的 WFL 版本中提供 135 音量调整窗口。
	ids := []int{102, 103, 104, 105, 106, 135, 137, 180, 210, 211, 212, 216, 217}
	blobs := resourceBlobs(b, p, 5, ids)
	parsed := map[int]dialogPage{}
	for _, id := range ids {
		if len(blobs[id]) == 0 {
			continue
		}
		page, ok := parseDialog(blobs[id])
		if !ok {
			continue
		}
		// 各版本会复用编号（旧版 104 为版本信息）。同时核对标题以免
		// 把安装向导或关于窗口里的控件当成设置入口。
		title := page.title
		valid := strings.Contains(title, "設定") || strings.Contains(title, "音量") ||
			strings.Contains(title, "サウンド") || strings.Contains(title, "テキスト") ||
			strings.Contains(title, "システム") || strings.Contains(title, "ｼｽﾃﾑ") ||
			strings.Contains(title, "オプション") || strings.Contains(title, "音声")
		if id == 216 && strings.Contains(title, "ｾｰﾌﾞ") {
			valid = true
		}
		if strings.Contains(title, "バージョン情報") || strings.Contains(title, "初期化") || strings.Contains(title, "名前を入力") {
			valid = false
		}
		if !valid {
			continue
		}
		page.id = id
		parsed[id] = page
	}
	// PropertySheet 顶层面顺序按原版各作的标签顺序排列（已剔除版本信息 104/179/209 与内嵌音量页 135）。
	var order []int
	_, has216 := parsed[216]
	_, has211 := parsed[211]
	_, has137 := parsed[137]
	switch {
	case has216:
		order = []int{212, 210, 216, 211, 217} // KATEONE（209 版本信息不进入标签）
	case has211:
		order = []int{212, 210, 211} // kyouin / chijoku / mahokoi / nurse
	case has137:
		order = []int{102, 103, 137} // scd1
	default:
		order = []int{102, 103, 104, 105, 106, 180} // 其余 WFL1 或 dokidoki（179 版本信息已过滤）
	}
	if _,ok:=parsed[135];ok && !has211 {
		if _,own:=parsed[105];!own { order=append(order,135) }
	}
	var pages []dialogPage
	for _, id := range order {
		if page, ok := parsed[id]; ok {
			pages = append(pages, page)
		}
	}
	return pages
}

type dialogReader struct {
	b      []byte
	pos    int
	failed bool
}

func (r *dialogReader) take(n int) []byte {
	if r.failed || n < 0 || n > len(r.b)-r.pos {
		r.failed = true
		return nil
	}
	r.pos += n
	return r.b[r.pos-n : r.pos]
}
func (r *dialogReader) u16() int {
	b := r.take(2)
	if b == nil {
		return 0
	}
	return word(b)
}
func (r *dialogReader) u32() uint32 {
	b := r.take(4)
	if b == nil {
		return 0
	}
	return le.Uint32(b)
}
func (r *dialogReader) field() (int, string) {
	v := r.u16()
	if v == 65535 {
		return r.u16(), ""
	}
	var units []uint16
	for v != 0 {
		if len(units) >= 512 {
			r.failed = true
			return 0, ""
		}
		units = append(units, uint16(v))
		v = r.u16()
	}
	return 0, string(utf16.Decode(units))
}
func parseDialog(b []byte) (dialogPage, bool) {
	r := dialogReader{b: b}
	var d dialogPage
	ex := len(b) >= 4 && le.Uint32(b) == 0xffff0001
	if ex {
		r.take(12)
	}
	style := r.u32()
	if !ex {
		r.take(4)
	}
	count := r.u16()
	r.take(4)
	d.w, d.h = r.u16(), r.u16()
	if count > 128 || d.w < 40 || d.h < 40 || d.w > 600 || d.h > 600 {
		return d, false
	}
	r.field()
	r.field()
	_, d.title = r.field()
	if style&64 != 0 {
		r.take(2)
		if ex {
			r.take(4)
		}
		r.field()
	}
	for range count {
		r.take((-r.pos) & 3)
		var c winControl
		if ex {
			r.take(8)
		}
		c.style = r.u32()
		if !ex {
			r.take(4)
		}
		c.x, c.y = int(int16(r.u16())), int(int16(r.u16()))
		c.w, c.h = r.u16(), r.u16()
		if ex {
			c.id = int(r.u32())
		} else {
			c.id = r.u16()
		}
		c.class, c.name = r.field()
		_, c.label = r.field()
		if n := r.u16(); n > 0 {
			if !ex {
				n -= 2
			}
			r.take(n)
		}
		if r.failed {
			return dialogPage{}, false
		}
		if c.style&0x10000000 != 0 && c.x >= 0 && c.y >= 0 && c.x < d.w && c.y < d.h && c.w > 0 && c.h > 0 {
			c.w = min(c.w, d.w-c.x)
			c.h = min(c.h, d.h-c.y)
			d.controls = append(d.controls, c)
		}
	}
	return d, !r.failed && len(d.controls) > 0
}
