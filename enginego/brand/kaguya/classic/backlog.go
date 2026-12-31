package classic

import (
	"strconv"
	"strings"

	"kizuna/enginego/core"
)

// 只保留用于翻阅的对白和语音资源名。脚本的已读表及原生 LOG 仍由各自
// 的序列化器维护，翻阅时不能重跑剧情指令或再次解锁事件。
type reviewLine struct{ speaker, text, voice string }
type reviewLog struct {
	rows  []reviewLine
	first int
}

func (b *reviewLog) append(v reviewLine) {
	if len(b.rows) < 256 {
		b.rows = append(b.rows, v)
		return
	}
	b.rows[b.first] = v
	b.first = (b.first + 1) % len(b.rows)
}
func (b *reviewLog) line(n int) reviewLine {
	if n < 0 || n >= len(b.rows) {
		return reviewLine{}
	}
	return b.rows[(b.first+len(b.rows)-1-n)%len(b.rows)]
}

// 历史窗口每屏固定展示 5 行对白（原标题位置在原版 640×480 与
// 800×600 底图里都按 5 行排布）。页偏移统一由下面两个函数计算，
// 让滚轮、触屏拖动、滚动条和三处翻页逻辑使用同一个上限。
const reviewVisibleRows = 5

func (s *Session) reviewPageRows() int { return reviewVisibleRows }

func (s *Session) reviewMaxOffset() int {
	return max(0, len(s.review.rows)-s.reviewPageRows())
}

// LINK3 的滚动条是四枚独立的 ALP。轨道与滑块原图都高 404，
// 滑块按可见记录比例裁切，滚动一行时不重读资源。
func (s *Session) reviewScroll() bool {
	return s.vfs != nil && s.vfs.HasEntry("vrm.arc", "縦バー中off.alp")
}

func (s *Session) reviewItems() []core.TitleMenuItem {
	w, h := s.info.Width, s.info.Height
	rows := s.reviewPageRows()
	maxOff := s.reviewMaxOffset()
	var out []core.TitleMenuItem
	if s.reviewScroll() {
		x, y := w-36, (h-456)/2
		out = append(out, button("older", "", x, y, 24, 26), button("newer", "", x, y+430, 24, 26))
		out[0].Enabled = s.panel.offset < maxOff
		out[1].Enabled = s.panel.offset > 0
	}
	for i := 0; i < rows && i+s.panel.offset < len(s.review.rows); i++ {
		n := s.panel.offset + i
		y := 16 + (rows-1-i)*(h-32)/rows
		row := button("speak:"+strconv.Itoa(n), "", w/20, y, w-48-w/20, (h-32)/rows)
		row.Enabled = s.review.line(n).voice != ""
		out = append(out, row)
	}
	// 点击正文两侧的空白返回。右键、Esc 和宿主返回键仍共用 back。
	return append(out, button("back", "", 0, 0, w, h))
}

func (s *Session) drawReview(items []core.TitleMenuItem) {
	s.panelBase()
	s.frame.MulColor(96, 96, 96)
	if !s.reviewScroll() {
		return
	}
	rows := s.reviewPageRows()
	total := len(s.review.rows)
	maxOff := s.reviewMaxOffset()
	x, y := s.info.Width-36, (s.info.Height-456)/2
	s.stamp(s.slotArt("縦バー中off"), x, y+26, 256)
	if im := s.slotArt("縦バー移off"); im != nil {
		visible := min(rows, total)
		thumb := max(18, im.Height*visible/max(rows, total))
		thumb = min(thumb, im.Height)
		pos := 0
		if maxOff > 0 {
			pos = (im.Height - thumb) * (maxOff - min(maxOff, max(0, s.panel.offset))) / maxOff
		}
		slider := *im
		slider.Height = thumb
		slider.Pix = im.Pix[:thumb*im.Width*4]
		s.stamp(&slider, x, y+26+pos, 256)
	}
	for i, name := range []string{"縦バー上", "縦バー下"} {
		if i >= len(items) {
			break
		}
		v := items[i]
		state := "off"
		if !v.Enabled {
			state = "disable"
		} else if s.focus == v.Key {
			state = "on"
		}
		s.stamp(s.slotArt(name+state), int(v.X), int(v.Y), 256)
	}
}

func (s *Session) reviewText() []core.TextRun {
	var out []core.TextRun
	for _, r := range s.reviewItems() {
		label := r.Label
		if strings.HasPrefix(r.Key, "speak:") {
			n, _ := strconv.Atoi(r.Key[6:])
			v := s.review.line(n)
			label = v.text
			if v.speaker != "" {
				label = "【" + v.speaker + "】" + label
			}
		}
		text := []rune(strings.ReplaceAll(label, "\n", "　"))
		w := max(1, int(r.Width))
		size := max(8, min(s.info.Height/27, 19))
		for size > 10 && ((len(text)*size+w-1)/w)*(size+2) > int(r.Height) {
			size--
		}
		color := uint32(0xffffffff)
		if r.Key == s.focus {
			color = 0xffffdf92
		}
		for y := int(r.Y) + size; len(text) > 0 && y <= int(r.Y)+int(r.Height); y += size + 2 {
			count := min(len(text), max(1, w/size))
			out = append(out, core.TextRun{X: r.X, Y: int32(y), Text: string(text[:count]), Size: int32(size), Color: color, Outline: 0xff111111})
			text = text[count:]
		}
	}
	return out
}

// parseLinkLog 解析 .LOG 伴随文件（首 DWORD 为偏移表字节数，每条索引一行记录），
// 复用与读档恢复一致的逐行聚合逻辑，把 V/N/正文行合并为完整对白。
func parseLinkLog(b []byte) ([]reviewLine, bool) {
	return linkReviewFromLog(b)
}

// reviewFromHistory 还原 ADV 原生历史记录。8 字节记录是说话人/正文
// 引用交错的 (ref, 1)，28 字节记录则在一个结构里包含说话人、正文、
// 标志与 16 字节语音名。两种记录都只引用文字表，不会重跑脚本。
func (s *Session) reviewFromHistory() ([]reviewLine, bool) {
	n := s.layout.record
	if n != 8 && n != 28 || len(s.history) < n {
		return nil, false
	}
	var rows []reviewLine
	if n == 28 {
		for off := 0; off+28 <= len(s.history); off += 28 {
			rec := s.history[off : off+28]
			spRef, bodyRef := num(rec), num(rec[4:])
			body := strings.TrimRight(s.textAt(bodyRef, true), "\r")
			if body == "" {
				continue
			}
			speaker := ""
			if spRef >= 0 {
				speaker = s.textAt(spRef, false)
			}
			voice := plain(rec[12:28])
			rows = append(rows, reviewLine{speaker: speaker, text: body, voice: voice})
		}
		return rows, true
	}
	// 8 字节格式没有类型标签：正文引用经过文字索引表，而说话人引用
	// 直接指向文字表偏移。先按正文解析，失败再当作说话人缓存到下一行。
	pending := ""
	for off := 0; off+8 <= len(s.history); off += 8 {
		ref := num(s.history[off : off+8])
		if body := s.textAt(ref, true); body != "" {
			rows = append(rows, reviewLine{speaker: pending, text: strings.TrimRight(body, "\r")})
			pending = ""
			continue
		}
		if speaker := s.textAt(ref, false); speaker != "" {
			pending = speaker
		}
	}
	return rows, true
}

// syncReview 让打开历史窗口或读档后的界面与原生序列化器保存的记录一致。
// 没有可用原生记录的版本（记录长度为 0 的明文 ADV）继续使用内存中的 review。
func (s *Session) syncReview() {
	var rows []reviewLine
	var ok bool
	if s.layout.record != 0 && len(s.history) >= s.layout.record {
		rows, ok = s.reviewFromHistory()
	} else if len(s.logIndex) > 0 && len(s.logIndex)%4 == 0 {
		b := make([]byte, 4+len(s.logIndex)+len(s.logText))
		le.PutUint32(b, uint32(len(s.logIndex)))
		copy(b[4:], s.logIndex)
		copy(b[4+len(s.logIndex):], s.logText)
		rows, ok = s.linkSave.reviewFromLog(b)
	}
	if !ok {
		return
	}
	s.review = reviewLog{}
	for _, v := range rows {
		s.review.append(v)
	}
}
