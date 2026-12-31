package game

// Cutins 移植自 dialogue_features.cpp：cutin 模式让同一条消息的
// 每一行带独立窗口样式（位置、字体增量、窗口图、配色）。
//
// 状态 words 是 [64 行][类型, 剩余行数] 的扁平表，会原样写进 PC 存档扩展。

import (
	"strconv"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/save"
)

type cutinStyle struct {
	name       string
	x, y       int
	stepX      int
	stepY      int
	windowType int
	padX       int
	padY       int
	fontDelta  int
	color      uint32
}

// Cutins 是 cutin 消息状态机。
type Cutins struct {
	Words     save.CutinWords
	WaitClick bool
	styles    []cutinStyle
	windowTag string
	enabled   bool
	printName bool
}

// Configure 读取 init/printmessage.xtx 与 spt/cutinChara.xtx。
func (c *Cutins) Configure(root string, encode resource.FilenameEncoder) error {
	c.enabled = true
	settings, err := nnnruntime.Read(root, "init", "printmessage.xtx", encode)
	if err != nil {
		return err
	}
	setup := nnnruntime.NewNameListSetup(settings)
	if setup.Err() != nil {
		return setup.Err()
	}
	c.printName = setup.Integer("cutinNamePrintFlag", 0) != 0
	if tag, ok := setup.Field("filenameCutin"); ok {
		c.windowTag = tag
	} else {
		c.windowTag = "ta_cutinwindow"
	}
	table, err := nnnruntime.Read(root, "spt", "cutinChara.xtx", encode)
	if err != nil {
		return err
	}
	cursor := 0
	var fields [16]string
	for len(c.styles) < 4096 {
		ok, err := nnnruntime.ReadNameRow(table, &cursor, fields[:])
		if err != nil || !ok {
			break
		}
		value := func(index int) int { return int(nnnruntime.NameNumber(fields[index])) }
		rgb := func(index int) uint32 { return uint32(clampInt(value(index), 0, 255)) }
		alpha := uint32(clampInt(value(12), 0, 100)) * 255 / 100
		c.styles = append(c.styles, cutinStyle{
			name:       fields[0],
			x:          dialogueCoordinate(value(2)),
			y:          dialogueCoordinate(value(3)),
			stepX:      dialogueCoordinate(value(4)),
			stepY:      dialogueCoordinate(value(5)),
			windowType: dialogueCoordinate(value(6)),
			padX:       dialogueCoordinate(value(7)),
			padY:       dialogueCoordinate(value(8)),
			fontDelta:  clampInt(value(13), -256, 256),
			color:      alpha<<24 | rgb(9)<<16 | rgb(10)<<8 | rgb(11),
		})
	}
	return nil
}

func (c *Cutins) style(kind int) *cutinStyle {
	if kind > 0 && kind < len(c.styles) {
		return &c.styles[kind]
	}
	return nil
}

// Enabled 报告 cutin 配置是否被创建。
func (c *Cutins) Enabled() bool { return c.enabled }

// Active 报告当前消息是否处于 cutin 布局。
func (c *Cutins) Active() bool { return c.enabled && c.Words[len(c.Words)-1] != 0 }

// Mode 设置当前消息的 cutin 类型（CUTIN_MODE）。
func (c *Cutins) Mode(value int32) {
	if c.enabled {
		c.Words[len(c.Words)-1] = value
	}
}

// BeginMessage 在一条新消息开始时清空类型表；追加消息保留已有行。
func (c *Cutins) BeginMessage(append bool) {
	if c.enabled && !append {
		for i := 0; i < save.PCMessageLimit*2; i++ {
			c.Words[i] = 0
		}
	}
}

// StripName 在隐藏名字时删掉首行的角色名（或带 * 前缀的样式名）。
// 返回缩短后的切片：Go 的切片头按值传递，无法像原版 vector::erase 一样
// 就地改变调用方的长度。
func (c *Cutins) StripName(rows []string, kind int) []string {
	if !c.Active() || c.Words[len(c.Words)-1] < 0 || kind == 0 || c.printName || len(rows) == 0 {
		return rows
	}
	info := c.style(kind)
	if info != nil && (rows[0] == info.name || (info.name != "" && info.name[0] == '*')) {
		copy(rows, rows[1:])
		return rows[:len(rows)-1]
	}
	return rows
}

// Tag 给新增的 existing..existing+added 行打上类型与剩余行数。
func (c *Cutins) Tag(existing, added, kind int) {
	if !c.enabled || c.Words[len(c.Words)-1] <= 0 || kind == 0 || existing >= save.PCMessageLimit {
		return
	}
	added = min(added, save.PCMessageLimit-existing)
	for i := 0; i < added; i++ {
		c.Words[(existing+i)*2] = int32(kind)
		c.Words[(existing+i)*2+1] = int32(added - i)
	}
}

// DiscardFirstRow 在超出窗口行数时整体左移两格。
func (c *Cutins) DiscardFirstRow() {
	last := save.PCMessageLimit * 2
	copy(c.Words[:], c.Words[2:last])
	c.Words[last-2], c.Words[last-1] = 0, 0
}

// Visuals 输出 cutin 行样式；rowCount 是当前消息实际行数。
func (c *Cutins) Visuals(result *DialogueVisuals, rowCount int) {
	if !c.Active() {
		return
	}
	result.Cutin = true
	previous := 0
	rowCount = min(rowCount, save.PCMessageLimit)
	for i := 0; i < rowCount; i++ {
		row := CutinRowVisual{}
		info := c.style(int(c.Words[i*2]))
		if info == nil {
			result.Rows = append(result.Rows, row)
			continue
		}
		row.Positioned = true
		row.X = dialogueCoordinate(info.x + info.stepX*i)
		row.Y = dialogueCoordinate(info.y + info.stepY*i)
		row.FontDelta = info.fontDelta
		count := clampInt(int(c.Words[i*2+1]), 0, rowCount-i)
		if count > previous {
			row.WindowType = info.windowType
			row.WindowRows = count
			row.WindowX = info.x - info.padX
			row.WindowY = info.y - info.padY
			row.PadX, row.PadY = info.padX, info.padY
			row.StepX, row.StepY = info.stepX, info.stepY
			row.WindowColor = info.color
			if info.windowType < 0 {
				row.WindowImage = systemArt(c.windowTag + strconv.Itoa(-info.windowType))
			}
		}
		previous = count
		result.Rows = append(result.Rows, row)
	}
}
