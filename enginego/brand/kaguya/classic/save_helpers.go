package classic

import (
	"bytes"
	"errors"
	"strings"

	"golang.org/x/text/encoding/japanese"
)

// layerSlots 返回存档 picture 区连续字符串对应的原版图层槽号。
// 小体量 ADV 只有 7 个槽（含离屏图集槽 6），DVD/WFL1/Serina 多一个槽 8。
func (l advLayout) layerSlots() []int {
	switch l.size {
	case 0x444, 0x474, 0x488, 0x20b0:
		return []int{0, 7, 2, 3, 4, 5, 6}
	case 0x3648, 0x3650, 0x3658:
		return []int{0, 7, 2, 3, 4, 6, 8}
	case 0x2124, 0x2ca8, 0x2cd4, 0x2cd8, 0x2de0, 0x34a4, 0x36e4:
		return []int{0, 7, 2, 3, 4, 5, 6, 8}
	}
	return nil
}

// advStageLayerIndex 只把真正进入舞台合成器的槽映射到 Session.layers。
// 槽 5/6/8 是原版离屏/事件辅助平面，保存在 nativeStore.extraLayers 中，
// 以免读档时误把 VRAM 图集或辅助图当成背景绘制。
func advStageLayerIndex(slot int) int {
	switch slot {
	case 0:
		return 0
	case 7:
		return 1
	case 2, 3, 4:
		return slot
	}
	return -1
}

func (l advLayout) layerRegionEnd() int {
	if l.music != 0 {
		return l.music
	}
	if l.mode > l.picture {
		return l.mode
	}
	return l.size
}

// advBoundary 从 ADV 正文起点逐条跨过指令，确认 target 是真实指令边界。
// 不能只用 len(code)-resume 或读取 target 处四字节代替边界校验。
func (s *Session) advBoundary(target int) error {
	if target < 12 || target > len(s.code)-4 {
		return bad
	}
	pc := 12
	for pc < target {
		if pc < 0 || pc > len(s.code)-4 {
			return bad
		}
		b := s.code[pc:]
		op, l, x, y := int(b[0]), int(b[1]), int(b[2]), int(b[3])
		if l < 4 || l > len(b) {
			return bad
		}
		d := b[4:l]
		n := s.extra(op, l, x, y, d)
		if n < 0 || n > len(b)-l {
			return bad
		}
		next := pc + l + n
		if next <= pc || next > target {
			return bad
		}
		pc = next
	}
	if pc != target {
		return bad
	}
	return nil
}

func (s *Session) advResumeError() error {
	if s.resume < 12 || s.resume >= len(s.code) {
		return errors.New("kaguya: ADV cannot save this instruction")
	}
	if err := s.advBoundary(s.resume); err != nil {
		return errors.New("kaguya: ADV cannot save this instruction")
	}
	if s.code[s.resume] != 0x13 {
		return errors.New("kaguya: save at an ADV dialogue line")
	}
	return nil
}

// linkResumeError 确认保存点位于真实 op7 对白指令的起点，且整条指令的
// 长度字段没有越过脚本末尾。禁止用固定的 len(code)-resume>=20 硬编码。
func (s *Session) linkResumeError() error {
	if s.resume < 14 || s.resume > len(s.code)-4 {
		return errors.New("kaguya: LINK3 cannot save this instruction")
	}
	base := 14
	if len(s.code) >= 16 && string(s.code[:10]) == "[SCR-FILE]" {
		base = 16
	}
	if s.resume < base {
		return errors.New("kaguya: LINK3 cannot save this instruction")
	}
	for pc := base; pc < s.resume; {
		if pc > len(s.code)-4 {
			return errors.New("kaguya: LINK3 cannot save this instruction")
		}
		size := word(s.code[pc+2:])
		if size < 4 || size > len(s.code)-pc {
			return errors.New("kaguya: LINK3 cannot save this instruction")
		}
		pc += size
		if pc > s.resume {
			return errors.New("kaguya: LINK3 cannot save this instruction")
		}
	}
	if word(s.code[s.resume:]) != 7 {
		return errors.New("kaguya: LINK3 cannot save this instruction")
	}
	n := word(s.code[s.resume+2:])
	if n < 20 || n > len(s.code)-s.resume {
		return errors.New("kaguya: LINK3 cannot save this instruction")
	}
	return nil
}

// advSummaryBytes 生成原版 SAVE%04d.SUM 的 Shift-JIS 文本。
func advSummaryBytes(s *Session) []byte {
	text := strings.TrimSpace(strings.ReplaceAll(s.line.Text, "\r\n", "\n"))
	text = strings.ReplaceAll(text, "\n", " ")
	if text == "" {
		text = strings.TrimSuffix(s.file, ".scr")
	}
	b, err := japanese.ShiftJIS.NewEncoder().Bytes([]byte(text))
	if err != nil {
		b = []byte(text)
	}
	return b
}

// linkReviewFromLog 解析 LINK3 的真实 .LOG：偏移表每项指向一行
// Shift-JIS 文本（V 标题、可选 N 姓名、正文各行），而不是一条对白一项。
func linkReviewFromLog(b []byte) ([]reviewLine, bool) {
	return linkLayout(0).reviewFromLog(b)
}

func (l linkLayout) reviewFromLog(b []byte) ([]reviewLine, bool) {
	if len(b) < 4 {
		return nil, false
	}
	n := num(b)
	if n < 0 || n > len(b)-4 || n%4 != 0 {
		return nil, false
	}
	body := b[4+n:]
	count := n / 4
	var rows []reviewLine
	var cur reviewLine
	var text []string
	active := false
	flush := func() {
		if !active {
			return
		}
		for len(text) > 0 && text[len(text)-1] == "" {
			text = text[:len(text)-1]
		}
		cur.text = strings.Join(text, "\n")
		if cur.text != "" || cur.speaker != "" {
			rows = append(rows, cur)
		}
		cur = reviewLine{}
		text = text[:0]
		active = false
	}
	feed := func(line string) {
		if strings.HasPrefix(line, "V ") {
			flush()
			if l == linkVer3Line {
				// 只接受资源名。旧档的数字索引及路径不能作为文件名交给播放器。
				name := strings.TrimPrefix(line, "V ")
				if name != "0000" && name != "FFFF" && !strings.ContainsAny(name, "/\\:") {
					cur.voice = name
				}
			}
			active = true
			return
		}
		if active && strings.HasPrefix(line, "N 【") && strings.HasSuffix(line, "】") {
			cur.speaker = strings.TrimSuffix(strings.TrimPrefix(line, "N 【"), "】")
			return
		}
		if !active {
			if line == "" {
				return
			}
			active = true
		}
		text = append(text, line)
	}
	for i := 0; i < count; i++ {
		start := int(le.Uint32(b[4+i*4:]))
		if start < 0 || start > len(body) {
			return nil, false
		}
		end := len(body)
		if i+1 < count {
			end = int(le.Uint32(b[4+(i+1)*4:]))
		}
		if end < start || end > len(body) {
			return nil, false
		}
		raw := body[start:end]
		if k := bytes.IndexByte(raw, 0); k >= 0 {
			raw = raw[:k]
		}
		decoded, err := japanese.ShiftJIS.NewDecoder().Bytes(raw)
		if err != nil {
			continue
		}
		textLine := strings.ReplaceAll(string(decoded), "\r\n", "\n")
		textLine = strings.ReplaceAll(textLine, "\r", "\n")
		textLine = strings.TrimSuffix(textLine, "\n")
		for _, line := range strings.Split(textLine, "\n") {
			feed(line)
		}
	}
	flush()
	return rows, true
}

// dropReplayedHistory 防止某些原版档已把当前对白写入尾部，重放 0x13 时
// 再次 logLine 造成同一句在历史与回溯中各出现两次。
func dropReplayedHistory(live, old []byte, record int) []byte {
	if record <= 0 || len(live) <= len(old) || len(old) < record {
		return live
	}
	added := live[len(old):]
	if len(added) < record || len(old) < len(added) {
		return live
	}
	if bytes.Equal(added, old[len(old)-len(added):]) {
		return live[:len(old)]
	}
	return live
}

// ensureReviewCurrent 在原生 LOG 填入 review 后补回当前对白。
// 若 LOG 已经含有同一句，只更新语音名，绝不重复追加一行。
func ensureReviewCurrent(s *Session, cur reviewLine) {
	if cur.text == "" || len(s.review.rows) == 0 && cur.speaker == "" {
		return
	}
	if len(s.review.rows) > 0 {
		last := s.review.line(0)
		if last.speaker == cur.speaker && last.text == cur.text {
			idx := (s.review.first + len(s.review.rows) - 1) % len(s.review.rows)
			if cur.voice != "" {
				s.review.rows[idx].voice = cur.voice
			}
			return
		}
	}
	s.review.append(cur)
}
