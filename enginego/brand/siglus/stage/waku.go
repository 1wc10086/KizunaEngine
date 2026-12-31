// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"strconv"
	"strings"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/vm"
)

// MWND/WAKU 模板（Rust runtime/tables.rs 的 load_mwnd_templates /
// load_waku_templates 移植）：Gameexe 的 MWND.n.* 与 WAKU.n.BTN.i.*
// 定义消息窗几何与窗内模板按钮。SET_WAKU 时按模板重建 buttonList，
// 每个按钮带 sys_type/decided 回调——这是窗口工具条（SAVE/LOAD/AUTO…）
// 的唯一来源；没有它，按钮画得出来却点了没反应。
const (
	iniDefMwndCnt     = 2
	iniMaxMwndCnt     = 256
	iniDefWakuCnt     = 4
	iniMaxWakuCnt     = 256
	iniDefWakuBtnCnt  = 8
	iniMaxWakuBtnCnt  = 256
	iniDefWakuFaceCnt = 1
	iniMaxWakuFaceCnt = 16
	iniDefWakuObjCnt  = 1
	iniMaxWakuObjCnt  = 16
)

type mwndTemplate struct {
	windowPos, windowSize, mojiCnt [2]int32
	wakuNo, nameWakuNo             int32
	openAnimeType, openAnimeTime   int32
	closeAnimeType, closeAnimeTime int32
	// Name-window geometry (Rust MwndTemplate defaults applied when the
	// Gameexe keys are absent; consumed by MWNDTextGeometry).
	nameWindowPos, nameWindowSize [2]int32
	nameMojiSize                  int32
	nameMojiColor                 int32 // raw color-table index, -1 = default
	mojiSize                      int32 // template MOJI_SIZE default
	mojiColors                    [3]int32
	nameEdgeColors                [2]int32
	// 其余 Rust MwndTemplate 字段（消息区几何/间距/名字排版/扩展与动画
	// 默认值），缺省按 Rust Default 初始化，供几何计算与 INIT_* 命令使用。
	extendType, nameExtendType, nameWindowAlign int32
	novelMode bool
	faceHideName, rubySize, rubySpace           int32
	messagePos, mojiSpace                       [2]int32
	messageMargin                               [4]int32
	nameMojiSpace, nameMsgPos, nameMsgPosRep    [2]int32
	nameMsgMargin                               [4]int32
	nameMojiCnt                                 int32
}

type wakuButtonTemplate struct {
	file                         string
	cutNo                        int32
	posBase                      int32
	pos                          [2]int32
	actionNo, seNo               int32
	sysType, sysTypeOpt, btnMode int32
	scnName, cmdName             string
	zNo                          int32
	frameScn, frameCmd           string
}

type wakuTemplate struct {
	file, filterFile string
	filterMargin     [4]int32
	filterConfigColor, filterConfigTR bool
	filterColor uint32
	iconNo, pageIconNo int32
	iconPosType, iconPosBase int32
	iconPos [2]int32
	buttons          []wakuButtonTemplate
	facePos          [][2]int32
	objectCnt        int
}

// wakuFieldIndex 把 Gameexe 条目收成规范键索引（数字段去掉零填充），
// 只收 MWND/WAKU/ICON 子树，解析一次全程只读。
func wakuFieldIndex(cfg *format.GameexeConfig) map[string]string {
	out := make(map[string]string, 256)
	if cfg == nil {
		return out
	}
	for _, e := range cfg.Entries {
		if len(e.KeyParts) == 0 || (e.KeyParts[0] != "MWND" && e.KeyParts[0] != "WAKU" && e.KeyParts[0] != "ICON") {
			continue
		}
		parts := make([]string, len(e.KeyParts))
		for i, p := range e.KeyParts {
			if n, err := strconv.Atoi(p); err == nil {
				parts[i] = strconv.Itoa(n)
			} else {
				parts[i] = p
			}
		}
		out[strings.Join(parts, ".")] = e.Value
	}
	return out
}

func cfgRaw(idx map[string]string, key string) (string, bool) {
	v, ok := idx[key]
	return v, ok
}

// cfgScalar 取第一 CSV 项并去引号（Rust get_indexed_field_unquoted 口径）。
func cfgScalar(idx map[string]string, key string) (string, bool) {
	v, ok := idx[key]
	if !ok {
		return "", false
	}
	return csvFirstUnquoted(v), true
}

func csvFirstUnquoted(v string) string {
	v = strings.TrimSpace(v)
	depth := false
	escaped := false
	for i := 0; i < len(v); i++ {
		switch {
		case v[i] == '"' && !escaped:
			depth = !depth
		case v[i] == ',' && !depth:
			return strings.Trim(strings.TrimSpace(v[:i]), `"`)
		}
		escaped = v[i] == '\\' && !escaped
	}
	return strings.Trim(strings.TrimSpace(v), `"`)
}

func cfgI64(idx map[string]string, key string) (int64, bool) {
	v, ok := cfgScalar(idx, key)
	if !ok {
		return 0, false
	}
	return parseLooseI64(v), true
}

// parseLooseI64 复刻 Rust parse_i64_like_local：可选符号 + 数字前缀。
func parseLooseI64(s string) int64 {
	s = strings.TrimSpace(s)
	i := 0
	sign := int64(1)
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		if s[i] == '-' {
			sign = -1
		}
		i++
	}
	var n int64
	digits := 0
	for ; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
		n = n*10 + int64(s[i]-'0')
		digits++
	}
	if digits == 0 {
		return 0
	}
	return n * sign
}

func cfgTuple(idx map[string]string, key string) []int64 {
	v, ok := idx[key]
	if !ok {
		return nil
	}
	parts := strings.Split(v, ",")
	out := make([]int64, 0, len(parts))
	for _, p := range parts {
		out = append(out, parseLooseI64(p))
	}
	return out
}

func cfgCount(idx map[string]string, key string, def, max int) int {
	if v, ok := cfgI64(idx, key); ok && v >= 0 {
		return int(min(v, int64(max)))
	}
	return def
}

func parseMwndTemplates(cfg *format.GameexeConfig) []mwndTemplate {
	idx := wakuFieldIndex(cfg)
	cnt := cfgCount(idx, "MWND.CNT", iniDefMwndCnt, iniMaxMwndCnt)
	out := make([]mwndTemplate, cnt)
	for i := range out {
		t := &out[i]
		// Rust MwndTemplate::default 的全部缺省值；缺字段直接清零会让
		// INIT_WINDOW_POS/SIZE 把窗口设成 0x0、文字排布全错。
		t.windowPos = [2]int32{50, 400}
		t.windowSize = [2]int32{700, 150}
		t.messagePos = [2]int32{20, 20}
		t.messageMargin = [4]int32{20, 20, 20, 20}
		t.mojiCnt = [2]int32{26, 3}
		t.mojiSize = 25
		t.mojiSpace = [2]int32{-1, 10}
		t.rubySize, t.rubySpace = 10, 1
		t.nameMojiSize = 16
		t.nameMojiSpace = [2]int32{-1, 8}
		t.nameMojiCnt = 8
		t.nameWindowPos = [2]int32{0, -100}
		t.nameWindowSize = [2]int32{300, 100}
		t.nameMsgPos = [2]int32{8, 8}
		t.nameMsgMargin = [4]int32{8, 8, 8, 8}
		t.nameMojiColor = -1
		t.mojiColors = [3]int32{-1, -1, -1}
		t.nameEdgeColors = [2]int32{-1, -1}
		t.nameWakuNo = -1
		pfx := "MWND." + strconv.Itoa(i) + "."
		if v := cfgTuple(idx, pfx+"WINDOW_POS"); len(v) >= 2 {
			t.windowPos = [2]int32{int32(v[0]), int32(v[1])}
		}
		if v := cfgTuple(idx, pfx+"WINDOW_SIZE"); len(v) >= 2 {
			t.windowSize = [2]int32{int32(v[0]), int32(v[1])}
		}
		if v := cfgTuple(idx, pfx+"MESSAGE_POS"); len(v) >= 2 {
			t.messagePos = [2]int32{int32(v[0]), int32(v[1])}
		}
		if v := cfgTuple(idx, pfx+"MESSAGE_MARGIN"); len(v) >= 4 {
			t.messageMargin = [4]int32{int32(v[0]), int32(v[1]), int32(v[2]), int32(v[3])}
		}
		if v := cfgTuple(idx, pfx+"MOJI_CNT"); len(v) >= 2 {
			t.mojiCnt = [2]int32{int32(v[0]), int32(v[1])}
		}
		if v := cfgTuple(idx, pfx+"MOJI_SPACE"); len(v) >= 2 {
			t.mojiSpace = [2]int32{int32(v[0]), int32(v[1])}
		}
		if v, ok := cfgI64(idx, pfx+"EXTEND_TYPE"); ok {
			t.extendType = int32(v)
		}
		if v, ok := cfgI64(idx, pfx+"NOVEL_MODE"); ok {
			t.novelMode = v == 1
		}
		if v, ok := cfgI64(idx, pfx+"RUBY_SIZE"); ok {
			t.rubySize = int32(v)
		}
		if v, ok := cfgI64(idx, pfx+"RUBY_SPACE"); ok {
			t.rubySpace = int32(v)
		}
		if v, ok := cfgI64(idx, pfx+"WAKU_NO"); ok {
			t.wakuNo = int32(v)
		}
		if v, ok := cfgI64(idx, pfx+"NAME_WAKU_NO"); ok {
			t.nameWakuNo = int32(v)
		}
		if v, ok := cfgI64(idx, pfx+"OPEN_ANIME_TYPE"); ok {
			t.openAnimeType = int32(v)
		}
		if v, ok := cfgI64(idx, pfx+"OPEN_ANIME_TIME"); ok {
			t.openAnimeTime = int32(v)
		}
		if v, ok := cfgI64(idx, pfx+"CLOSE_ANIME_TYPE"); ok {
			t.closeAnimeType = int32(v)
		}
		if v, ok := cfgI64(idx, pfx+"CLOSE_ANIME_TIME"); ok {
			t.closeAnimeTime = int32(v)
		}
		if v := cfgTuple(idx, pfx+"NAME_WINDOW_POS"); len(v) >= 2 {
			t.nameWindowPos = [2]int32{int32(v[0]), int32(v[1])}
		}
		if v := cfgTuple(idx, pfx+"NAME_WINDOW_SIZE"); len(v) >= 2 {
			t.nameWindowSize = [2]int32{int32(v[0]), int32(v[1])}
		}
		if v := cfgTuple(idx, pfx+"NAME_MESSAGE_POS"); len(v) >= 2 {
			t.nameMsgPos = [2]int32{int32(v[0]), int32(v[1])}
		}
		if v := cfgTuple(idx, pfx+"NAME_MESSAGE_POS_REP"); len(v) >= 2 {
			t.nameMsgPosRep = [2]int32{int32(v[0]), int32(v[1])}
		}
		if v := cfgTuple(idx, pfx+"NAME_MESSAGE_MARGIN"); len(v) >= 4 {
			t.nameMsgMargin = [4]int32{int32(v[0]), int32(v[1]), int32(v[2]), int32(v[3])}
		}
		if v := cfgTuple(idx, pfx+"NAME_MOJI_SPACE"); len(v) >= 2 {
			t.nameMojiSpace = [2]int32{int32(v[0]), int32(v[1])}
		}
		if v, ok := cfgI64(idx, pfx+"NAME_MOJI_CNT"); ok {
			t.nameMojiCnt = int32(v)
		}
		if v, ok := cfgI64(idx, pfx+"NAME_EXTEND_TYPE"); ok {
			t.nameExtendType = int32(v)
		}
		if v, ok := cfgI64(idx, pfx+"NAME_WINDOW_ALIGN"); ok {
			t.nameWindowAlign = int32(v)
		}
		if v, ok := cfgI64(idx, pfx+"FACE_HIDE_NAME"); ok {
			t.faceHideName = int32(v)
		}
		if v, ok := cfgI64(idx, pfx+"NAME_MOJI_SIZE"); ok {
			t.nameMojiSize = int32(v)
		}
		if v, ok := cfgI64(idx, pfx+"NAME_MOJI_COLOR"); ok {
			t.nameMojiColor = int32(v)
		}
		for j, field := range [...]string{"MOJI_COLOR", "SHADOW_COLOR", "FUCHI_COLOR"} {
			if v, ok := cfgI64(idx, pfx+field); ok {
				t.mojiColors[j] = int32(v)
			}
		}
		for j, field := range [...]string{"NAME_SHADOW_COLOR", "NAME_FUCHI_COLOR"} {
			if v, ok := cfgI64(idx, pfx+field); ok {
				t.nameEdgeColors[j] = int32(v)
			}
		}
		if v, ok := cfgI64(idx, pfx+"MOJI_SIZE"); ok {
			t.mojiSize = int32(v)
		}
	}
	return out
}

func parseWakuTemplates(cfg *format.GameexeConfig) []wakuTemplate {
	idx := wakuFieldIndex(cfg)
	cnt := cfgCount(idx, "WAKU.CNT", iniDefWakuCnt, iniMaxWakuCnt)
	btnCnt := cfgCount(idx, "WAKU.BTN.CNT", iniDefWakuBtnCnt, iniMaxWakuBtnCnt)
	faceCnt := cfgCount(idx, "WAKU.FACE.CNT", iniDefWakuFaceCnt, iniMaxWakuFaceCnt)
	objCnt := cfgCount(idx, "WAKU.OBJECT.CNT", iniDefWakuObjCnt, iniMaxWakuObjCnt)
	out := make([]wakuTemplate, cnt)
	for i := range out {
		t := &out[i]
		t.buttons = make([]wakuButtonTemplate, btnCnt)
		t.facePos = make([][2]int32, faceCnt)
		t.objectCnt = objCnt
		pfx := "WAKU." + strconv.Itoa(i) + "."
		if v, ok := cfgScalar(idx, pfx+"WAKU_FILE"); ok {
			t.file = v
		}
		if v, ok := cfgScalar(idx, pfx+"FILTER_FILE"); ok {
			t.filterFile = v
		}
		t.filterConfigColor, t.filterConfigTR = true, true
		t.filterColor = 0x800000ff
		t.iconNo, t.pageIconNo = -1, -1
		for _, field := range []struct {
			name string
			to *int32
		}{
			{"ICON_NO", &t.iconNo}, {"PAGE_ICON_NO", &t.pageIconNo},
			{"ICON_POS_TYPE", &t.iconPosType}, {"ICON_POS_BASE", &t.iconPosBase},
		} {
			if v, ok := cfgI64(idx, pfx+field.name); ok {
				*field.to = int32(v)
			}
		}
		if pos := cfgTuple(idx, pfx+"ICON_POS"); len(pos) >= 2 {
			t.iconPos = [2]int32{int32(pos[0]), int32(pos[1])}
		}
		if v, ok := cfgI64(idx, pfx+"FILTER_CONFIG_COLOR"); ok {
			t.filterConfigColor = v != 0
		}
		if v, ok := cfgI64(idx, pfx+"FILTER_CONFIG_TR"); ok {
			t.filterConfigTR = v != 0
		}
		if rgba := cfgTuple(idx, pfx+"FILTER_COLOR"); len(rgba) >= 4 {
			t.filterColor = uint32(clampByte(int32(rgba[3])))<<24 |
				uint32(clampByte(int32(rgba[0])))<<16 |
				uint32(clampByte(int32(rgba[1])))<<8 | uint32(clampByte(int32(rgba[2])))
		}
		margin := cfgTuple(idx, pfx+"FILTER_MARGIN")
		if len(margin) < 4 {
			margin = cfgTuple(idx, "WAKU.FILTER_MARGIN")
		}
		if len(margin) >= 4 {
			t.filterMargin = [4]int32{int32(margin[0]), int32(margin[1]), int32(margin[2]), int32(margin[3])}
		}
		for j := range t.buttons {
			b := &t.buttons[j]
			bpfx := pfx + "BTN." + strconv.Itoa(j) + "."
			if v, ok := cfgScalar(idx, bpfx+"FILE"); ok {
				b.file = v
			}
			if v, ok := cfgI64(idx, bpfx+"CUT_NO"); ok {
				b.cutNo = int32(v)
			}
			if v := cfgTuple(idx, bpfx+"POS"); len(v) >= 3 {
				b.posBase = int32(v[0])
				b.pos = [2]int32{int32(v[1]), int32(v[2])}
			}
			if v, ok := cfgI64(idx, bpfx+"ACTION"); ok {
				b.actionNo = int32(v)
			}
			if v, ok := cfgI64(idx, bpfx+"SE"); ok {
				b.seNo = int32(v)
			}
			// TYPE/CALL/FRAME_ACTION 的值本身含逗号分段，必须读原始值再切，
			// 不能走 cfgScalar 的第一项口径（Rust 也是 raw→split）。
			if v, ok := cfgRaw(idx, bpfx+"TYPE"); ok {
				parseWakuButtonType(v, b)
			}
			if v, ok := cfgRaw(idx, bpfx+"CALL"); ok {
				parts := splitCallParts(v)
				if len(parts) >= 2 {
					b.scnName = parts[0]
					if z, ok2 := parseLooseI64Ok(parts[1]); ok2 {
						b.zNo = int32(z)
					} else {
						b.cmdName = parts[1]
					}
				}
			}
			if v, ok := cfgRaw(idx, bpfx+"FRAME_ACTION"); ok {
				parts := splitCallParts(v)
				if len(parts) >= 2 {
					b.frameScn, b.frameCmd = parts[0], parts[1]
				}
			}
		}
		for j := range t.facePos {
			key := pfx + "FACE." + strconv.Itoa(j) + ".POS"
			if v := cfgTuple(idx, key); len(v) >= 2 {
				t.facePos[j] = [2]int32{int32(v[0]), int32(v[1])}
			}
		}
	}
	return out
}

func splitCallParts(v string) []string {
	// Rust 先把整个值按逗号切再逐段 trim 引号（命令名不含逗号，直接切分一致）。
	parts := strings.Split(v, ",")
	for i := range parts {
		parts[i] = strings.Trim(strings.TrimSpace(parts[i]), `"`)
	}
	return parts
}

func parseLooseI64Ok(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	if i >= len(s) || s[i] < '0' || s[i] > '9' {
		return 0, false
	}
	return parseLooseI64(s), true
}

// parseWakuButtonType 复刻 Rust parse_waku_button_type 的类型表。
func parseWakuButtonType(raw string, b *wakuButtonTemplate) {
	parts := splitCallParts(raw)
	if len(parts) == 0 {
		return
	}
	num := func(i int) int32 {
		if i < len(parts) {
			return int32(parseLooseI64(parts[i]))
		}
		return 0
	}
	switch strings.ToLower(parts[0]) {
	case "none":
		b.sysType = 0
	case "save":
		b.sysType = 1
	case "load":
		b.sysType = 2
	case "read_skip":
		b.sysType, b.btnMode = 3, num(1)
	case "auto_mode":
		b.sysType, b.btnMode = 4, num(1)
	case "return_sel":
		b.sysType = 5
	case "close_mwnd":
		b.sysType = 6
	case "msg_log":
		b.sysType = 7
	case "koe_play":
		b.sysType = 8
	case "qsave":
		b.sysType, b.sysTypeOpt = 9, num(1)
	case "qload":
		b.sysType, b.sysTypeOpt = 10, num(1)
	case "config":
		b.sysType = 11
	case "local_switch":
		b.sysType, b.sysTypeOpt, b.btnMode = 12, num(1), num(2)
	case "local_mode":
		b.sysType, b.sysTypeOpt, b.btnMode = 13, num(1), num(2)
	case "global_switch":
		b.sysType, b.sysTypeOpt, b.btnMode = 14, num(1), num(2)
	case "global_mode":
		b.sysType, b.sysTypeOpt, b.btnMode = 15, num(1), num(2)
	}
}

func (r *Runtime) mwndTemplateAt(idx int) mwndTemplate {
	if idx >= 0 && idx < len(r.mwndTemplates) {
		return r.mwndTemplates[idx]
	}
	return mwndTemplate{}
}

func (r *Runtime) wakuTemplateAt(no int32) (*wakuTemplate, bool) {
	if no < 0 || int(no) >= len(r.wakuTemplates) {
		return nil, false
	}
	return &r.wakuTemplates[no], true
}

// applyWaku 把 WAKU 模板应用到窗口（Rust apply_mwnd_waku_from_gameexe）：
// requested<0 时回落到该 MWND 模板的默认 waku_no；模板缺失则清空模板字段
// （布局/文件），已建按钮对象保留（与 Rust clear 只清字段一致）。
func (r *Runtime) applyWaku(m *mwnd, mwndIdx int, requested int32) {
	no := requested
	if no < 0 && mwndIdx >= 0 && mwndIdx < len(r.mwndTemplates) {
		no = r.mwndTemplates[mwndIdx].wakuNo
	}
	t, ok := r.wakuTemplateAt(no)
	if !ok {
		m.wakuNo = -1
		m.wakuFile = ""
		m.filterFile = ""
		m.btnLayout = nil
		m.tmplFacePos = nil
		r.bindWakuFile(m, "")
		return
	}
	m.wakuNo = no
	m.wakuFile = t.file
	m.filterFile = t.filterFile
	r.bindWakuFile(m, m.wakuFile)
	r.applyWakuButtons(m, t)
	m.tmplFacePos = append([][2]int32(nil), t.facePos...)
	growEmbedded(&m.faceList, len(t.facePos))
	for i := range m.faceList {
		if m.faceList[i] == nil {
			o := initialObject()
			m.faceList[i] = &o
		}
	}
	if t.objectCnt > 0 {
		growEmbedded(&m.objectList, t.objectCnt)
		for i := range m.objectList {
			if m.objectList[i] == nil {
				o := initialObject()
				m.objectList[i] = &o
			}
		}
	}
}

func (r *Runtime) applyWakuButtons(m *mwnd, t *wakuTemplate) {
	m.btnLayout = make([][3]int32, len(t.buttons))
	for i, b := range t.buttons {
		m.btnLayout[i] = [3]int32{b.posBase, b.pos[0], b.pos[1]}
	}
	growEmbedded(&m.buttonList, len(t.buttons))
	for i := range t.buttons {
		if m.buttonList[i] == nil {
			o := initialObject()
			m.buttonList[i] = &o
		}
		r.createWakuButton(m.buttonList[i], &t.buttons[i], int32(i))
	}
}

// createWakuButton 按模板建一个窗内按钮（Rust create_mwnd_template_button_object）。
func (r *Runtime) createWakuButton(o *object, b *wakuButtonTemplate, btnIdx int32) {
	if b.file == "" {
		return
	}
	patno := max(0, b.cutNo)
	r.createPicture(o, b.file, 3, []vm.Value{
		vm.StrValue(b.file), vm.IntValue(1), vm.IntValue(0), vm.IntValue(0), vm.IntValue(int64(patno)),
	})
	o.disp = 1
	o.x, o.y = 0, 0
	// 图册先载入 CUT_NO 作为默认图；逻辑 PATNO 从零起算，
	// BUTTON.ACTION 会再叠加 CUT_NO 与该状态的 REP_PATNO。
	o.pattern = 0
	o.layer = r.mwndRender.mojiLayerRep
	o.btnEnabled = true
	o.btnNo = btnIdx
	o.groupNo = -1
	o.actionNo = b.actionNo
	o.btnSeNo = b.seNo
	o.sysType, o.sysTypeOpt, o.btnMode = b.sysType, b.sysTypeOpt, b.btnMode
	o.btnCut = b.cutNo
	o.decidedScn, o.decidedCmd, o.decidedZ = b.scnName, b.cmdName, b.zNo
	o.frameActScn, o.frameActCmd = b.frameScn, b.frameCmd
	o.mwndBtnIdx = btnIdx
}
