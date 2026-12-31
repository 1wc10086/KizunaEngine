// SPDX-License-Identifier: MPL-2.0

package session

// Gameexe 表装载（对应 Rust runtime/tables.rs 的 load_color_table /
// load_sel_btn_templates / load_button_action_templates /
// load_button_se_templates / load_message_button_templates 与
// load_mwnd_render_template 的会话侧部分）。
//
// 舞台侧的 MWND/WAKU 模板已在 stage.New 里解析（见 stage/waku.go）；
// 这里只补会话需要的部分：颜色表（MWND/文字对象颜色编号→RGB）、
// SELBTN 模板、按钮动作/SE 模板、消息按钮颜色号、MWND 窗口默认几何
// （快照缺窗口位置时回落）与渲染默认值（颜色编号/竖排/默认窗号）。
// 解析失败一律回落默认值，不让坏 Gameexe 阻断启动。

import (
	"strconv"
	"strings"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/core"
)

type selbtnTemplate struct {
	baseFile, filterFile    string
	basePos, repPos         [2]int32
	xAlign, yAlign          int32
	maxYCnt, lineWidth      int32
	mojiSize                int32
	mojiSpace               [2]int32
	mojiCnt                 int32
	mojiPos                 [2]int32
	mojiXAlign, mojiYAlign  int32
	mojiColor, mojiHitColor int32
	btnActionNo             int32
	openAnime               [2]int32
	closeAnime              [2]int32
	decideAnime             [2]int32
}

type buttonActionTemplate struct {
	// 每状态 6 元组：repPatNo, repPosX, repPosY, repTR, repBright, repDark。
	states [5][6]int32
}

type buttonSeTemplate struct {
	hitNo, pushNo, decideNo int32
}

type mwndTemplateDefault struct {
	pos        [2]int32
	hasPos     bool
	size       [2]int32
	hasSize    bool
	mojiCnt    [2]int32
	hasMojiCnt bool
}

// loadTablesLocked 在 Open 成功后装载全部会话表（调用方持 s.mu）。
func (s *Session) loadTablesLocked() {
	if s.host == nil || s.host.forms == nil {
		return
	}
	f := s.host.forms
	cfg := s.gameexe
	f.colorTable = loadColorTable(cfg)
	f.selbtnTemplates = loadSelbtnTemplates(cfg)
	f.buttonActionTempl = loadButtonActionTemplates(cfg)
	f.buttonSeTemplates = loadButtonSeTemplates(cfg)
	f.msgBtnColorNos = loadMessageButtonColorNos(cfg)
	f.mwndTemplateDefs = loadMwndTemplateDefaults(cfg)
	// MWND 渲染默认值（Rust load_mwnd_render_template）。
	f.verticalWriting = cfgInt(cfg, "TATEYOKO_MODE", 0) == 1
	f.defaultMwndNo = int32(cfgInt(cfg, "MWND.DEFAULT_MWND_NO", 0))
	if v, ok := cfgIntOk(cfg, "MWND.MOJI_COLOR"); ok {
		f.mwndRenderMojiIdx = int32(v)
	}
	if v, ok := cfgIntOk(cfg, "MWND.SHADOW_COLOR"); ok {
		f.mwndRenderShadowIdx = int32(v)
	}
	if v, ok := cfgIntOk(cfg, "MWND.FUCHI_COLOR"); ok {
		f.mwndRenderFuchiIdx = int32(v)
	}
	core.Logf("siglus: tables loaded (colors=%d selbtn=%d btnAction=%d btnSe=%d mwndDefs=%d vertical=%v)",
		len(f.colorTable), len(f.selbtnTemplates), len(f.buttonActionTempl), len(f.buttonSeTemplates), len(f.mwndTemplateDefs), f.verticalWriting)
	// SAVE_THUMB 配置交 save 代理（USE/TYPE/SIZE，Gameexe 原生键）。
	use := cfgInt(cfg, "#SAVE_THUMB.USE", cfgInt(cfg, "SAVE_THUMB.USE", 0)) != 0
	typ := cfgInt(cfg, "#SAVE_THUMB.TYPE", cfgInt(cfg, "SAVE_THUMB.TYPE", 0))
	thumbW, thumbH := int64(200), int64(150)
	if e, ok := cfgEntry(cfg, "#SAVE_THUMB.SIZE"); ok && len(e.ValueItems) >= 2 {
		thumbW, thumbH = parseLooseDec(e.ValueItems[0]), parseLooseDec(e.ValueItems[1])
	} else if e, ok := cfgEntry(cfg, "SAVE_THUMB.SIZE"); ok && len(e.ValueItems) >= 2 {
		thumbW, thumbH = parseLooseDec(e.ValueItems[0]), parseLooseDec(e.ValueItems[1])
	}
	if thumbW <= 0 || thumbH <= 0 {
		thumbW, thumbH = 200, 150
	}
	s.setSaveThumbConfig(use, int32(typ), int32(thumbW), int32(thumbH))
}

func cfgEntry(cfg *format.GameexeConfig, key string) (*format.GameexeEntry, bool) {
	if cfg == nil {
		return nil, false
	}
	return cfg.GetEntry(key)
}

func cfgInt(cfg *format.GameexeConfig, key string, def int64) int64 {
	if cfg == nil {
		return def
	}
	if v, ok := cfg.GetI64(key); ok {
		return v
	}
	return def
}

func cfgIntOk(cfg *format.GameexeConfig, key string) (int64, bool) {
	if cfg == nil {
		return 0, false
	}
	return cfg.GetI64(key)
}

func parseLooseDec(s string) int64 {
	n, _ := parseTableNumber(s)
	return n
}

func parseTableNumber(s string) (int64, bool) {
	t := strings.Trim(strings.TrimSpace(s), `"`)
	base := 10
	if strings.HasPrefix(t, "0x") || strings.HasPrefix(t, "0X") {
		t = t[2:]
		base = 16
	}
	n, err := strconv.ParseInt(t, base, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func tableCount(cfg *format.GameexeConfig, key string, fallback, minimum, maximum int64) int {
	n := cfgInt(cfg, key, fallback)
	if n < 0 {
		n = fallback
	}
	return int(clampInt64(n, minimum, maximum))
}

func cfgField(cfg *format.GameexeConfig, prefix string, index int, field string) (string, bool) {
	if cfg == nil {
		return "", false
	}
	return cfg.GetIndexedField(prefix, index, field)
}

func cfgFieldTuple(cfg *format.GameexeConfig, prefix string, index int, field string) []int64 {
	if cfg == nil {
		return nil
	}
	raw, ok := cfg.GetIndexedField(prefix, index, field)
	if !ok {
		if v, ok2 := cfg.GetIndexedEntry(prefix, index); ok2 && field == "" {
			raw, ok = v.Value, ok2
		}
	}
	if !ok {
		return nil
	}
	return parseTableNumbers(raw)
}

func parseTableNumbers(raw string) []int64 {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\r' || r == '\n' || r == '\f'
	})
	out := make([]int64, 0, len(fields))
	for _, field := range fields {
		if value, ok := parseTableNumber(field); ok {
			out = append(out, value)
		}
	}
	return out
}

func cfgFieldNumber(cfg *format.GameexeConfig, prefix string, index int, field string) (int32, bool) {
	if raw, ok := cfgField(cfg, prefix, index, field); ok {
		n, ok := parseTableNumber(raw)
		return int32(n), ok
	}
	return 0, false
}

func cfgFieldStr(cfg *format.GameexeConfig, prefix string, index int, field string) string {
	if cfg == nil {
		return ""
	}
	if v, ok := cfg.GetIndexedFieldUnquoted(prefix, index, field); ok {
		return v
	}
	return ""
}

func tuple2(vals []int64) [2]int32 {
	var out [2]int32
	if len(vals) >= 2 {
		out = [2]int32{int32(vals[0]), int32(vals[1])}
	}
	return out
}

// defaultColorTable 与 Rust default_color_table 一致（前 8 色写死，其余白）。
func defaultColorTable() []uint32 {
	out := make([]uint32, 256)
	for i := range out {
		out[i] = 0xFFFFFFFF
	}
	out[1] = 0xFF000000
	out[2] = 0xFFFF0000
	out[3] = 0xFF00FF00
	out[4] = 0xFF0000FF
	out[5] = 0xFFFFFF00
	out[6] = 0xFFFF00FF
	out[7] = 0xFF00FFFF
	return out
}

func loadColorTable(cfg *format.GameexeConfig) []uint32 {
	out := defaultColorTable()
	if cfg == nil {
		return out
	}
	cnt := tableCount(cfg, "COLOR_TABLE.CNT", 256, 1, 4096)
	if len(out) < cnt {
		grown := make([]uint32, cnt)
		for i := range grown {
			grown[i] = 0xFFFFFFFF
		}
		copy(grown, out)
		out = grown
	}
	for i := 0; i < cnt; i++ {
		var vals []int64
		if e, ok := cfg.GetIndexedEntry("COLOR_TABLE", i); ok {
			vals = parseTableNumbers(e.Value)
		} else {
			if v := cfgFieldTuple(cfg, "COLOR_TABLE", i, "RGB"); len(v) >= 3 {
				vals = v
			} else if v := cfgFieldTuple(cfg, "COLOR_TABLE", i, "COLOR"); len(v) >= 3 {
				vals = v
			}
		}
		if len(vals) >= 3 {
			out[i] = 0xFF000000 |
				uint32(clampInt64(vals[0], 0, 255))<<16 |
				uint32(clampInt64(vals[1], 0, 255))<<8 |
				uint32(clampInt64(vals[2], 0, 255))
		}
	}
	return out
}

// colorFromTable 编号→颜色（负数或越界回落 fallback）。
func (h *hostBridge) colorFromTable(idx int32, fallback uint32) uint32 {
	if idx < 0 || h == nil || h.forms == nil {
		return fallback
	}
	if int(idx) < len(h.forms.colorTable) {
		return h.forms.colorTable[idx]
	}
	return fallback
}

func loadSelbtnTemplates(cfg *format.GameexeConfig) []selbtnTemplate {
	cnt := tableCount(cfg, "SELBTN.CNT", 16, 0, 256)
	out := make([]selbtnTemplate, cnt)
	for i := range out {
		t := &out[i]
		// Rust SelBtnTemplate::default()：缺字段时不是零值——
		// line_width=100、moji_size=25、moji_hit_color=5、三段动画默认
		// (type=1,time=500)。全零会让选择项没有尺寸/没有开闭动画且高亮色
		// 与默认色相同。
		t.lineWidth = 100
		t.mojiSize = 25
		t.mojiHitColor = 5
		t.openAnime = [2]int32{1, 500}
		t.closeAnime = [2]int32{1, 500}
		t.decideAnime = [2]int32{1, 500}
		fieldInt := func(name string) (int32, bool) {
			return cfgFieldNumber(cfg, "SELBTN", i, name)
		}
		t.baseFile = cfgFieldStr(cfg, "SELBTN", i, "BASE_FILE")
		t.filterFile = cfgFieldStr(cfg, "SELBTN", i, "BACK_FILE")
		if v := cfgFieldTuple(cfg, "SELBTN", i, "BASE_POS"); len(v) >= 2 {
			t.basePos = [2]int32{int32(v[0]), int32(v[1])}
		}
		if v := cfgFieldTuple(cfg, "SELBTN", i, "REP_POS"); len(v) >= 2 {
			t.repPos = [2]int32{int32(v[0]), int32(v[1])}
		}
		if v := cfgFieldTuple(cfg, "SELBTN", i, "ALIGN"); len(v) >= 2 {
			t.xAlign, t.yAlign = int32(v[0]), int32(v[1])
		}
		if v, ok := fieldInt("MAX_Y_CNT"); ok {
			t.maxYCnt = v
		}
		if v, ok := fieldInt("LINE_WIDTH"); ok {
			t.lineWidth = v
		}
		if v := cfgFieldTuple(cfg, "SELBTN", i, "MOJI_SIZE"); len(v) >= 4 {
			t.mojiSize = int32(v[0])
			t.mojiSpace = [2]int32{int32(v[1]), int32(v[2])}
			t.mojiCnt = int32(v[3])
		}
		if v := cfgFieldTuple(cfg, "SELBTN", i, "MOJI_POS"); len(v) >= 2 {
			t.mojiPos = [2]int32{int32(v[0]), int32(v[1])}
		}
		if v := cfgFieldTuple(cfg, "SELBTN", i, "MOJI_ALIGN"); len(v) >= 2 {
			t.mojiXAlign, t.mojiYAlign = int32(v[0]), int32(v[1])
		}
		if v, ok := fieldInt("MOJI_COLOR"); ok {
			t.mojiColor = v
		}
		if v, ok := fieldInt("MOJI_HIT_COLOR"); ok {
			t.mojiHitColor = v
		}
		if v, ok := fieldInt("BTN_ACTION"); ok {
			t.btnActionNo = v
		}
		if v := cfgFieldTuple(cfg, "SELBTN", i, "OPEN_ANIME"); len(v) >= 2 {
			t.openAnime = [2]int32{int32(v[0]), int32(v[1])}
		}
		if v := cfgFieldTuple(cfg, "SELBTN", i, "CLOSE_ANIME"); len(v) >= 2 {
			t.closeAnime = [2]int32{int32(v[0]), int32(v[1])}
		}
		if v := cfgFieldTuple(cfg, "SELBTN", i, "DECIDE_ANIME"); len(v) >= 2 {
			t.decideAnime = [2]int32{int32(v[0]), int32(v[1])}
		}
	}
	return out
}

func loadButtonActionTemplates(cfg *format.GameexeConfig) []buttonActionTemplate {
	cnt := tableCount(cfg, "BUTTON.ACTION.CNT", 16, 0, 256)
	out := make([]buttonActionTemplate, cnt)
	states := [5]string{"NORMAL", "HIT", "PUSH", "SELECT", "DISABLE"}
	for i := range out {
		// Rust ButtonActionTemplate::default()：每状态 repTR=255；HIT 加亮
		// 32，PUSH 加亮 32 并位移 (1,1)。全零会让未配置动作模板的按钮
		// 在悬停/按下时完全不可见（TR=0）。
		for si := range out[i].states {
			out[i].states[si] = [6]int32{0, 0, 0, 255, 0, 0}
		}
		out[i].states[1][4] = 32
		out[i].states[2][4] = 32
		out[i].states[2][1] = 1
		out[i].states[2][2] = 1
		for si, name := range states {
			raw, ok := cfgField(cfg, "BUTTON.ACTION", i, name)
			if !ok {
				continue
			}
			nums := parseTableNumbers(raw)
			if len(nums) >= 6 {
				for j := 0; j < 6; j++ {
					out[i].states[si][j] = int32(nums[j])
				}
				out[i].states[si][3] = int32(clampInt64(int64(out[i].states[si][3]), 0, 255))
				out[i].states[si][4] = int32(clampInt64(int64(out[i].states[si][4]), 0, 255))
				out[i].states[si][5] = int32(clampInt64(int64(out[i].states[si][5]), 0, 255))
			}
		}
	}
	return out
}

func loadButtonSeTemplates(cfg *format.GameexeConfig) []buttonSeTemplate {
	cnt := tableCount(cfg, "BUTTON.SE.CNT", 16, 0, 256)
	out := make([]buttonSeTemplate, cnt)
	for i := range out {
		out[i] = buttonSeTemplate{hitNo: 0, pushNo: -1, decideNo: 1}
		if v, ok := cfgFieldNumber(cfg, "BUTTON.SE", i, "HIT"); ok {
			out[i].hitNo = v
		}
		if v, ok := cfgFieldNumber(cfg, "BUTTON.SE", i, "PUSH"); ok {
			out[i].pushNo = v
		}
		if v, ok := cfgFieldNumber(cfg, "BUTTON.SE", i, "DECIDE"); ok {
			out[i].decideNo = v
		}
	}
	return out
}

func loadMessageButtonColorNos(cfg *format.GameexeConfig) [][3]int32 {
	cnt := tableCount(cfg, "MSGBTN.CNT", 16, 0, 256)
	out := make([][3]int32, cnt)
	states := [3]string{"NORMAL", "HIT", "PUSH"}
	for i := range out {
		out[i] = [3]int32{0, 2, 2}
		for si, name := range states {
			key := "MSGBTN." + strconv.Itoa(i) + "." + name + ".COLOR"
			if v, ok := cfgIntOk(cfg, key); ok {
				out[i][si] = int32(v)
			}
		}
	}
	return out
}

func loadMwndTemplateDefaults(cfg *format.GameexeConfig) []mwndTemplateDefault {
	if cfg == nil {
		return nil
	}
	cnt := int(clampInt64(cfgInt(cfg, "MWND.CNT", 2), 0, 256))
	out := make([]mwndTemplateDefault, cnt)
	for i := range out {
		if v := cfgFieldTuple(cfg, "MWND", i, "WINDOW_POS"); len(v) >= 2 {
			out[i].pos, out[i].hasPos = tuple2(v), true
		}
		if v := cfgFieldTuple(cfg, "MWND", i, "WINDOW_SIZE"); len(v) >= 2 {
			out[i].size, out[i].hasSize = tuple2(v), true
		}
		if v := cfgFieldTuple(cfg, "MWND", i, "MOJI_CNT"); len(v) >= 2 {
			out[i].mojiCnt, out[i].hasMojiCnt = tuple2(v), true
		}
	}
	return out
}
