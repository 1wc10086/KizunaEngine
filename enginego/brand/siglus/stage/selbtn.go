// SPDX-License-Identifier: MPL-2.0

package stage

// SELBTN 选择项界面（Rust runtime/forms/global.rs layout_selbtn_choices /
// make_selbtn_*_object / prepare_stage_btnselitems_from_state 的舞台侧移植）。
//
// 旧实现只把选项塞进 Flutter 通用按钮列表，原作的模板底图、排布、文字配色
// 与开闭动画全部丢失。这里按 Rust 把 BTNSELITEM[front] 生成为真实舞台对象：
//   generated[0] = 模板底图（BASE_FILE，按 BUTTON.ACTION 状态换 pattern）
//   generated[1] = 背景滤镜图（BACK_FILE，可选）
//   generated[2] = 文本对象（kind=3，交给会话发 TextRun，由 Flutter 画字）
// 收集时整项按 pos+animOffset+repPos 平移，透明度乘动画 TR 与动作模板 TR。
// 文本对象使用绝对坐标（核心 TextRun 路径不经过舞台父级仿射），由
// ApplySelBtnVisuals 同步更新。

// SelBtnTemplate 是舞台材质化所需的 SELBTN 模板字段（会话转换后传入）。
type SelBtnTemplate struct {
	BaseFile, FilterFile    string
	BasePos, RepPos         [2]int32
	XAlign, YAlign          int32
	MaxYCnt, LineWidth      int32
	MojiSize                int32
	MojiSpace               [2]int32
	MojiCnt                 int32
	MojiPos                 [2]int32
	MojiXAlign, MojiYAlign  int32
	MojiColor, MojiHitColor int32
	BtnActionNo             int32
}

// SelBtnChoice 是脚本给出的一个选项及其布局结果。
type SelBtnChoice struct {
	Text                 string
	ItemType             int32 // 0 不可选, 1 可选, 2 已读（显示但不可选）
	Color                int32 // -1 = 模板默认色
	BaseFile, FilterFile string
	Pos, Size            [2]int32
}

// SelBtnVisual 是一帧的项视觉参数（会话按动画/选中/按下/动作模板算好后下发）。
type SelBtnVisual struct {
	Visible     bool
	Selected    bool
	ButtonState int32
	AnimOffset  [2]int32
	AnimTR      int32 // 0..255（项动画透明度）
	PatNo       int32 // 底图 pattern（已叠加动作模板 repPatNo）
	RepX, RepY  int32 // 动作模板 repPos
	TR          int32 // 动作模板 repTR，0..255
	Bright      int32
	Dark        int32
	TextColor   int32 // 颜色表下标；<0 保持材质化时的颜色
}

func selbtnDisp(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

func selbtnRuneCols(ch rune) int32 {
	// 与 Rust TextLayoutProfile::Native 一致：ASCII 与半角片假名 1 列，其余 2 列。
	if ch < 0x80 || (ch >= 0xFF61 && ch <= 0xFF9F) {
		return 1
	}
	return 2
}

// selbtnTextExtent 计算选项文字占位（Rust selbtn_text_extent 的 cell 版）。
func selbtnTextExtent(text string, tmpl SelBtnTemplate, vertical bool) (int32, int32) {
	fontPx := max(1, tmpl.MojiSize)
	spaceX := tmpl.MojiSpace[0]
	adv := int32(0)
	for _, ch := range text {
		cols := selbtnRuneCols(ch)
		if cols == 0 {
			continue
		}
		var a int32
		if cols == 1 {
			a = (fontPx + spaceX) / 2
		} else {
			a = fontPx + spaceX
		}
		if a < 1 {
			a = 1
		}
		adv += a
	}
	if text != "" {
		adv -= spaceX
	}
	if vertical {
		if adv < fontPx {
			adv = fontPx
		}
		return fontPx, adv
	}
	if adv < fontPx {
		adv = fontPx
	}
	return adv, fontPx
}

// selbtnTemplateItemSize 复刻 Rust selbtn_template_item_size：优先模板底图
// 尺寸，其次首选项文字尺寸 + MOJI_POS，最后退回 MOJI_SIZE 方块。
func (r *Runtime) selbtnTemplateItemSize(tmpl SelBtnTemplate, choices []SelBtnChoice) [2]int32 {
	if tmpl.BaseFile != "" {
		if _, pic, err := r.store.load(tmpl.BaseFile, 0); err == nil && pic != nil && pic.Width > 0 && pic.Height > 0 {
			return [2]int32{int32(pic.Width), int32(pic.Height)}
		}
	}
	if len(choices) > 0 {
		tw, th := selbtnTextExtent(choices[0].Text, tmpl, false)
		w := tw + max(0, tmpl.MojiPos[0])
		h := th + max(0, tmpl.MojiPos[1])
		if w < 1 {
			w = 1
		}
		if h < 1 {
			h = 1
		}
		return [2]int32{w, h}
	}
	s := max(1, tmpl.MojiSize)
	return [2]int32{s, s}
}

// layoutSelBtnChoices 复刻 Rust layout_selbtn_choices。
func layoutSelBtnChoices(choices []SelBtnChoice, tmpl SelBtnTemplate, itemSize [2]int32) {
	repPos := tmpl.RepPos
	if repPos == [2]int32{0, 0} {
		repPos = [2]int32{0, max(itemSize[1], max(1, tmpl.MojiSize))}
	}
	var offset, maxOffset [2]int32
	var orgOffsetX int32
	var yCnt int32
	for i := range choices {
		c := &choices[i]
		if c.ItemType == 0 {
			continue
		}
		c.Pos = offset
		c.Size = itemSize
		offset[0] += repPos[0]
		offset[1] += repPos[1]
		if offset[0] > maxOffset[0] {
			maxOffset[0] = offset[0]
		}
		if offset[1] > maxOffset[1] {
			maxOffset[1] = offset[1]
		}
		yCnt++
		if tmpl.MaxYCnt > 0 && yCnt >= tmpl.MaxYCnt {
			offset[0] = orgOffsetX + tmpl.LineWidth
			offset[1] = 0
			orgOffsetX = offset[0]
			yCnt = 0
		}
	}
	totalX := maxOffset[0] - repPos[0] + itemSize[0]
	totalY := maxOffset[1] - repPos[1] + itemSize[1]
	var alignX, alignY int32
	switch tmpl.XAlign {
	case 1:
		alignX = -totalX / 2
	case 2:
		alignX = -totalX
	}
	switch tmpl.YAlign {
	case 1:
		alignY = -totalY / 2
	case 2:
		alignY = -totalY
	}
	for i := range choices {
		c := &choices[i]
		if c.ItemType == 0 {
			continue
		}
		c.Pos[0] += alignX + tmpl.BasePos[0]
		c.Pos[1] += alignY + tmpl.BasePos[1]
	}
}

// PrepareSelBtn 在 FRONT 舞台生成 SELBTN 选项对象并返回布局后的选项。
// 旧 BTNSELITEM 列表整体替换（Rust clear_existing_stage_btnselitems +
// prepare_stage_btnselitems_from_state 语义）。
func (r *Runtime) PrepareSelBtn(tmpl SelBtnTemplate, choices []SelBtnChoice) []SelBtnChoice {
	out := make([]SelBtnChoice, len(choices))
	copy(out, choices)
	itemSize := r.selbtnTemplateItemSize(tmpl, out)
	layoutSelBtnChoices(out, tmpl, itemSize)

	items := make([]*btnselItem, len(out))
	// 固定的组件槽位顺序：base、filter、text（缺失也保留 base/filter 占位，
	// 使 ApplySelBtnVisuals 的下标语义与 Rust 一致）。
	makeImage := func(file string, visible bool) *object {
		o := initialObject()
		if file != "" {
			r.createPicture(&o, file, 0, nil)
			o.disp = selbtnDisp(visible)
			o.x, o.y = 0, 0
			o.layer = 0
			o.transparency, o.transparencyRep = 255, 255
		}
		return &o
	}
	for i := range out {
		c := &out[i]
		visible := c.ItemType == 1 || c.ItemType == 2
		baseFile := c.BaseFile
		if baseFile == "" {
			baseFile = tmpl.BaseFile
		}
		filterFile := c.FilterFile
		if filterFile == "" {
			filterFile = tmpl.FilterFile
		}
		item := &btnselItem{
			text: c.Text, itemType: c.ItemType, color: c.Color,
			pos: c.Pos, size: c.Size, visible: visible,
			actionNo: tmpl.BtnActionNo,
			animTR:   255, patTR: 255,
		}
		if c.ItemType == 2 || c.ItemType == 0 {
			item.buttonState = 4 // disable
		}
		item.generated = append(item.generated, makeImage(baseFile, visible))
		item.generated = append(item.generated, makeImage(filterFile, visible))

		if visible && c.Text != "" {
			size := max(1, tmpl.MojiSize)
			totalX, _ := selbtnTextExtent(c.Text, tmpl, false)
			var alignX, alignY int32
			switch tmpl.MojiXAlign {
			case 1:
				alignX = -totalX / 2
			case 2:
				alignX = -totalX
			}
			switch tmpl.MojiYAlign {
			case 1:
				alignY = -size / 2
			case 2:
				alignY = -size
			}
			localX := tmpl.MojiPos[0] + alignX
			localY := tmpl.MojiPos[1] + alignY
			colorNo := c.Color
			if colorNo < 0 {
				colorNo = tmpl.MojiColor
			}
			tObj := initialObject()
			tObj.kind = 3
			tObj.text = c.Text
			tObj.strParam = [8]int32{
				size, tmpl.MojiSpace[0], tmpl.MojiSpace[1], tmpl.MojiCnt,
				colorNo, -1, -1, -1,
			}
			tObj.disp = 1
			tObj.transparency, tObj.transparencyRep = 255, 255
			tObj.x = c.Pos[0] + localX
			tObj.y = c.Pos[1] + localY
			item.textLocal = [2]int32{localX, localY}
			item.generated = append(item.generated, &tObj)
		}
		items[i] = item
	}
	r.btnsels[front] = items
	r.revision++
	return out
}

// ApplySelBtnVisuals 更新每个选项的显隐/选中/动画/动作模板视觉。
func (r *Runtime) ApplySelBtnVisuals(vs []SelBtnVisual) {
	list := r.btnsels[front]
	changed := false
	for i := range vs {
		if i >= len(list) || list[i] == nil {
			continue
		}
		item := list[i]
		v := vs[i]
		vis := v.AnimTR
		if vis < 0 {
			vis = 0
		}
		if vis > 255 {
			vis = 255
		}
		tr := v.TR
		if tr < 0 {
			tr = 0
		}
		if tr > 255 {
			tr = 255
		}
		patTR := tr
		if item.visible != v.Visible || item.selected != v.Selected ||
			item.buttonState != v.ButtonState || item.animOffset != v.AnimOffset ||
			item.animTR != vis || item.patTR != patTR || item.repX != v.RepX || item.repY != v.RepY {
			changed = true
		}
		item.visible = v.Visible
		item.selected = v.Selected
		item.buttonState = v.ButtonState
		item.animOffset = v.AnimOffset
		item.animTR = vis
		item.patTR = patTR
		item.repX, item.repY = v.RepX, v.RepY

		if len(item.generated) > 0 && item.generated[0] != nil {
			base := item.generated[0]
			if base.album != nil && v.PatNo >= 0 && base.pattern != v.PatNo {
				base.pattern = v.PatNo
				r.changePattern(base)
				changed = true
			}
			if base.bright != clampByte(v.Bright) || base.dark != clampByte(v.Dark) {
				base.bright, base.dark = clampByte(v.Bright), clampByte(v.Dark)
				changed = true
			}
			base.disp = selbtnDisp(v.Visible)
		}
		if len(item.generated) > 1 && item.generated[1] != nil {
			item.generated[1].disp = selbtnDisp(v.Visible)
		}
		if len(item.generated) > 2 && item.generated[2] != nil {
			tObj := item.generated[2]
			tObj.disp = selbtnDisp(v.Visible)
			if v.TextColor >= 0 {
				tObj.strParam[4] = v.TextColor
			}
			tObj.x = item.pos[0] + item.animOffset[0] + v.RepX + item.textLocal[0]
			tObj.y = item.pos[1] + item.animOffset[1] + v.RepY + item.textLocal[1]
			tObj.transparency = vis * patTR / 255
			tObj.transparencyRep = 255
		}
	}
	if changed {
		r.revision++
	}
}

// ClearSelBtn 清掉 FRONT 的 SELBTN 项（关闭动画结束或场景重启）。
func (r *Runtime) ClearSelBtn() {
	if len(r.btnsels[front]) == 0 {
		return
	}
	r.btnsels[front] = nil
	r.revision++
}
