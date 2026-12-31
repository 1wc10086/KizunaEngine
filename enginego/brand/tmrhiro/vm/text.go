// 本文件执行旧世代（MAIMIKO 等）的文本 .sct 命令。
//
// 文本命令与二进制命令的差别不只是容器：旧世代的参数是
// “控制字节 + 逗号/空格分隔的字符串”，而新世代的参数是 u16 字段。
// 强行共用一套解析会把坐标和名字读错，所以这里单开一条分派路径，
// 只把结果写进与二进制 VM 相同的 step/screen/audio/images 队列。
//
// 设计原则：能证明语义的命令按原引擎实现；暂时无法证明的演出命令
// 只记为图像/音频请求（由 session 尽力）或 no-op，**绝不**让未知命令
// 静默改变 PC 或变量——否则玩家会卡死或跳错分支。
package vm

import (
	"fmt"
	"strconv"
	"strings"

	"kizuna/enginego/brand/tmrhiro/script"
)

// textTextOpcodes 是文本对白的全部变体：0x14..0x1B。
// 原引擎按 (cmd-0x14)>>1 的奇偶决定字段顺序，实测本作只出现 0x14/16/17。
func (v *VM) execTextRecord(r *script.Record) {
	switch r.Cmd {
	case script.TextCmdNarrate, 0x15, script.TextCmdName, script.TextCmdVoiceName, 0x18, 0x19, 0x1A, 0x1B:
		v.execTextOld(r)
	case script.TextCmdJump, script.TextCmdCall:
		v.execJumpOld(r)
	case script.TextCmdReturn:
		if !v.pop() {
			v.finish()
		}
	case script.TextCmdLabel:
		// 旧世代的界面定义段同样以标签收尾：标题菜单/地图/鉴赏的按钮列完后，
		// 下一条标签就是“停在这里等玩家点”的边界。
		if v.screen != nil && v.screenFilled {
			v.mapMenu = false
			v.screenFilled = false
			v.screen.Default = v.screenDefaultAheadText()
			v.step = StepAwaitTitle
			return
		}
		if name := strings.TrimSpace(script.DecodeText(r.Raw)); name == "end" {
			if !v.pop() {
				v.finish()
			}
		}
	case script.TextCmdCond:
		v.execConditionalOld(r)
	case script.TextCmdChoice:
		v.execChoiceOld(r)
	case script.TextCmdMenu24, script.TextCmdMenu25, script.TextCmdMenu26:
		v.execMenuOld(r)
	case script.TextCmdMenuBegin:
		// 0x28 同时把所有 $map 位打开（原版 sub_41F760(3)），树/地图
		// 按钮才有可用状态。
		for i := 0; i < 100; i++ {
			v.vars[fmt.Sprintf("$map%03d", i)] = 1
		}
		v.beginScreen()
		v.mapMenu = true
	case script.TextCmdMenuEnd:
	     	if v.screen == nil {
			v.beginScreen()
		}
	case script.TextCmdScreenBase:
		v.setScreenBaseOld(r)
	case script.TextCmdMapButton:
		v.addMapButtonOld(r)
	case script.TextCmdGraphic:
		v.setScreenGraphicOld(r)
	case script.TextCmdImage2D:
		v.execImageOld(r)
	case script.TextCmdMenu29:
		// 0x29 是地图/选择界面的多列文字定义；不解析会少画站位标签，
		// 但不会改变流程。先 no-op。
	case 0x55:
		body := strings.TrimSpace(script.DecodeText(r.Raw))
		if len(body) > 0 {
			v.chapterID = atoiOr(body, v.chapterID)
		}
	case 0xA0:
		v.chapterID = atoiOr(strings.TrimSpace(script.DecodeText(r.Raw)), v.chapterID)
	case 0xA1:
		if title := strings.TrimSpace(script.DecodeText(r.Raw)); title != "" {
			v.chapter = title
		}
	case 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39,
		0x3A, 0x3B, 0x3C, 0x3D, 0x3E, 0x3F:
		v.execImageOld(r)
	case 0x46, 0x47, 0x48, 0x49, 0x4A, 0x4B, 0x4C, 0x50, 0x51:
		v.execImageOld(r)
	case 0x5B:
		// 颜色淡入：`ff0000` + 控制字节 + 时长。当前先记颜色、透明度 0，
		// 真实淡入由宿主的时间轴逐帧推进（不改变流程）。
		text := script.DecodeText(r.Raw)
		if len(text) >= 6 {
			v.images = append(v.images, ImageOp{Kind: 4, Color: text[:6]})
		}
	case 0x5C:
		// 取消/关闭颜色过渡，不是滤镜。
		v.images = append(v.images, ImageOp{Kind: 4, Color: ""})
	case 0x59:
		// 屏幕震动/闪白等效果：不改变流程。
	case 0x5A:
		// 影片：旧世代用 MCI 播放；当前宿主没有影片路径，按 no-op 处理。
	case 0x61, 0x62, 0x63:
		// 立绘查看器：旧世代用系统对话框；当前交给 session 的 gallery。
	case 0x64, 0x65, 0x66, 0x69, 0x6A, 0x6B, 0x6E, 0x6F,
		0x73, 0x74, 0x76, 0x78:
		v.execAudioOld(r)
	case 0x82, 0x9D:
		v.setTextVarOld(r)
	case 0x83, 0x96, 0x97, 0x98, 0x99, 0x9A, 0x9B, 0x9C,
		0x8C, 0x8D, 0x8E, 0x8F, 0x90, 0x91,
		0xA3, 0xA4, 0xA5, 0xA6, 0xAA, 0xC8, 0xC9, 0xCA,
		0xD2, 0xD3, 0xD4, 0xD5:
		v.execSystemOld(r)
	}
}

// execTextOld 处理 0x14..0x1B 的对白。
//
// 原引擎的字段顺序（cmd-0x14 的奇偶）：
//
//	0x14 正文
//	0x15 语音,正文
//	0x16 名字,正文
//	0x17 语音,名字,正文
//	0x18 名字,正文（带表情资源）
//	0x19 语音,名字,正文
//
// 本作实际只写 0x14/0x16/0x17；其余变体按同样的“最后一段是正文”规则
// 兜底，避免误把资源名当对白。
func (v *VM) execTextOld(r *script.Record) {
	fields := r.Fields
	if len(fields) == 0 {
		fields = []string{strings.TrimSpace(script.DecodeText(r.Raw))}
	}
	text := fields[len(fields)-1]
	speaker := ""
	voice := ""
	switch r.Cmd {
	case script.TextCmdVoiceNarr: // 0x15
		if len(fields) >= 2 {
			voice = fields[0]
			text = fields[1]
		}
	case script.TextCmdName: // 0x16
		if len(fields) >= 2 {
			speaker = fields[0]
		}
	case script.TextCmdVoiceName: // 0x17
		if len(fields) >= 3 {
			voice = fields[0]
			speaker = fields[1]
			text = fields[2]
		}
	case 0x18, 0x19, 0x1A, 0x1B:
		if len(fields) >= 2 {
			speaker = fields[0]
		}
	}
	v.speaker = v.ReplaceVarsOld(speaker)
	v.text = v.ReplaceVarsOld(text)
	v.voice = strings.TrimSpace(voice)
	if v.voice != "" {
		v.audio = append(v.audio, Audio{Kind: 2, Name: v.voice, Volume: 1, Channel: 2})
	}
	v.setTextKey()
	v.step = StepAwaitInput
}

// parseHexOld 解析原版的三/四位十六进制时长。
func parseHexOld(text string) int {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0
	}
	out := 0
	for i := 0; i < len(text); i++ {
		c := text[i]
		out <<= 4
		switch {
		case c >= '0' && c <= '9':
			out += int(c - '0')
		case c >= 'a' && c <= 'f':
			out += int(c-'a') + 10
		case c >= 'A' && c <= 'F':
			out += int(c-'A') + 10
		default:
			return 0
		}
	}
	return out
}

// ReplaceVarsOld 是旧世代正文的变量替换。
//
// 旧世代变量在正文里写作 `$GLO008`/`$sys101`（半角美元），与二进制作品
// 的 `＄α` 全角变量是两套写法；这里两种都替换。
func (v *VM) ReplaceVarsOld(text string) string {
	if text == "" {
		return text
	}
	if out := v.ReplaceVars(text); out != text {
		text = out
	}
	// 半角 $变量：变量名到非字母数字为止。按最长匹配替换，避免 $GLO1
	// 抢先命中 $GLO10 的前缀。
	for i := 0; i < len(text); i++ {
		if text[i] != '$' {
			continue
		}
		j := i + 1
		for j < len(text) && isVarNameByte(text[j]) {
			j++
		}
		if j == i+1 {
			continue
		}
		key := strings.ToLower(text[i:j])
		if value, ok := v.strVars[key]; ok {
			text = text[:i] + value + text[j:]
			i += len(value) - 1
			continue
		}
		if value, ok := v.vars[key]; ok {
			repl := strconv.Itoa(int(value))
			text = text[:i] + repl + text[j:]
			i += len(repl) - 1
		}
	}
	return text
}

func isVarNameByte(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_'
}

// execJumpOld 处理 0x1E/0x1F。
//
// 操作数：`[flag][extra]name`，flag 1 = 同脚本跳转，2 = 调用脚本。
// extra=2 时名字可写成 `script,label`（调用后跳到该标签，c_maptext 等
// 地图脚本大量使用）；extra=1 时只给脚本名。
func (v *VM) execJumpOld(r *script.Record) {
	if len(r.Raw) == 0 {
		return
	}
	flag := r.Raw[0]
	name := ""
	if len(r.Raw) >= 3 {
		name = strings.TrimSpace(script.DecodeText(r.Raw[2:]))
	}
	if name == "" {
		return
	}
	scriptName := name
	label := ""
	if comma := strings.Index(name, ","); comma >= 0 {
		scriptName = strings.TrimSpace(name[:comma])
		label = strings.TrimSpace(name[comma+1:])
	}
	if flag == 1 && v.screen != nil && v.screenFilled {
		// 界面定义段收尾的自跳（hscmode 的 HC00101）不是页面切换，
		// 而是原版的“画完这一页等玩家点”。停成界面态，否则会无限重画。
		v.screen.Default = scriptName
		v.screenFilled = false
		v.mapMenu = false
		v.step = StepAwaitTitle
		return
	}
	if flag == 1 && v.current != nil {
		if target := v.current.Label(scriptName); target >= 0 {
			v.pc = target
			v.waitMs = 0
			return
		}
	}
	// 0x1E 是“替换当前脚本”的跳转，不压返回帧；只有 0x1F 是调用。
	// 以前的实现对两者都 push，open01→main0801→main0802 的连续跳转
	// 会堆满假返回帧，最后 0x20 弹回旧脚本，剧情错乱。
	if r.Cmd == script.TextCmdCall {
		v.stack = append(v.stack, frame{script: v.current, pc: v.pc})
	}
	if err := v.enter(scriptName, 0); err != nil {
		if r.Cmd == script.TextCmdCall {
			v.pop()
		}
		v.lastErr = err.Error()
		return
	}
	if label != "" {
		if target := v.current.Label(label); target >= 0 {
			v.pc = target
		}
	}
	v.screen = nil
	v.screenFilled = false
	v.mapMenu = false
	v.waitMs = 0
	v.step = StepContinue
}

// execConditionalOld 处理 0x22。
//
// 操作数：`[cmp][type][target]VAR VALUE LABEL`。
// cmp 1..6 = == / != / <= / >= / < / >；type 1 表示 VALUE 是另一个变量，
// 否则是十进制数；target 1 = 跳转，2 = 调用脚本。
func (v *VM) execConditionalOld(r *script.Record) {
	if len(r.Raw) < 3+1 {
		return
	}
	cmp := int(r.Raw[0])
	valueType := r.Raw[1]
	targetType := r.Raw[2]
	words := strings.Fields(strings.TrimSpace(script.DecodeText(r.Raw[3:])))
	if len(words) < 2 {
		return
	}
	name := words[0]
	want := words[1]
	label := ""
	if len(words) >= 3 {
		label = words[2]
	}
	got, _ := v.textVarNumber(name)
	var rhs int32
	if valueType == 1 {
		rhs, _ = v.textVarNumber(want)
	} else {
		rhs = int32(atoiOr(want, 0))
	}
	// 原版比较码：1== 2!= 3> 4< 5>= 6<=（与二进制 0x0203 等
	// 的 operator 表不同，不能混用）。
	match := false
	switch cmp {
	case 1:
		match = got == rhs
	case 2:
		match = got != rhs
	case 3:
		match = got > rhs
	case 4:
		match = got < rhs
	case 5:
		match = got >= rhs
	case 6:
		match = got <= rhs
	}
	if !match || label == "" {
		return
	}
	if targetType == 2 {
		v.stack = append(v.stack, frame{script: v.current, pc: v.pc})
		if err := v.enter(label, 0); err != nil {
			v.pop()
		}
		return
	}
	if target := v.current.Label(label); target >= 0 {
		v.pc = target
	}
}

func (v *VM) textVarNumber(name string) (int32, bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	if value, ok := v.vars[key]; ok {
		return value, true
	}
	if value, ok := v.strVars[key]; ok {
		return int32(atoiOr(value, 0)), ok
	}
	return 0, false
}

// execChoiceOld 处理 0x23。
//
// 操作数形如 `\x14\x02 \x14\x01文本,标签 \x14\x01文本,标签`：第二个字节
// 是选项数，每个条目以 `\x14\x01` 开头、文本与标签用逗号分隔、条目之间
// 用空格分隔。文本里可能有空格，所以以控制序列而不是纯空格作边界。
func (v *VM) execChoiceOld(r *script.Record) {
	body := r.Raw
	count := 0
	if len(body) >= 2 {
		count = int(body[1])
	} else if len(body) >= 1 {
		count = int(body[0])
	}
	items := splitOldChoiceItems(body)
	v.choices = v.choices[:0]
	for _, item := range items {
		parts := strings.SplitN(item, ",", 2)
		if len(parts) < 2 {
			continue
		}
		v.choices = append(v.choices, Choice{Text: strings.TrimSpace(parts[0]), Label: strings.TrimSpace(parts[1])})
	}
	if count > 0 && len(v.choices) > count {
		v.choices = v.choices[:count]
	}
	if len(v.choices) == 0 {
		v.choices = append(v.choices, Choice{Text: "……", Label: " "})
	}
	v.step = StepAwaitChoice
}

func splitOldChoiceItems(body []byte) []string {
	if len(body) == 0 {
		return nil
	}
	text := script.DecodeText(body)
	// 以 0x14 0x01 作条目起始。解码后的字符串会把控制字节变成乱码，
	// 所以直接在原始字节上找边界，再对每段解码。
	segments := make([]string, 0, 4)
	start := -1
	for i := 0; i+1 < len(body); i++ {
		if body[i] == 0x14 && body[i+1] == 0x01 {
			if start >= 0 {
				segments = append(segments, strings.TrimSpace(script.DecodeText(body[start:i])))
			}
			start = i + 2
			i++
		}
	}
	if start >= 0 && start < len(body) {
		segments = append(segments, strings.TrimSpace(script.DecodeText(body[start:])))
	}
	if len(segments) == 0 {
		return []string{strings.TrimSpace(text)}
	}
	return segments
}

// execMenuOld 处理 0x24/0x25/0x26（标题/地图/选择菜单定义）。
//
// 0x25 的格式：`count,base,base_on button...`。每个按钮是 12 位十六进制
// 的矩形（x1,y1,x2,y2 各 3 位）后紧跟标签名；矩形坐标是 0..600 的参考系，
// 原引擎按 1280x720 直接把 y 翻成 `599-y2`。
func (v *VM) execMenuOld(r *script.Record) {
	if v.screen == nil {
		v.beginScreen()
	}
	text := strings.TrimSpace(script.DecodeText(r.Raw))
	count := 0
	if len(r.Raw) > 0 {
		count = int(r.Raw[0])
	}
	// 头部是 `<count><mode>,base,baseOn`，按钮从第一个空格后的 token 开始。
	// 不能按整段逗号拆：baseOn 后面的第一个按钮粘在同一个字段里，
	// 以前会把 `title04 2330...` 整段当资源名，BaseOn 永远是空。
	space := strings.IndexByte(text, ' ')
	desc := ""
	header := text
	if space >= 0 {
		header = text[:space]
		desc = strings.TrimSpace(text[space+1:])
	}
	fields := strings.Split(header, ",")
	names := make([]string, 0, 2)
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if isAssetName(field) {
			names = append(names, field)
		}
	}
	if len(names) > 0 {
		v.screen.Base = names[0]
	}
	if len(names) > 1 {
		v.screen.BaseOn = names[1]
	}
	// 按钮 token = 12 位十六进制（x1,y1,x2,y2，各 3 位）+ 标签。
	if desc == "" {
		desc = text
	}
	for _, token := range strings.Fields(desc) {
		if len(token) < 13 {
			continue
		}
		x1, ok1 := hex3(token[0:3])
		y1, ok2 := hex3(token[3:6])
		x2, ok3 := hex3(token[6:9])
		y2, ok4 := hex3(token[9:12])
		if !ok1 || !ok2 || !ok3 || !ok4 || x2 <= x1 || y2 <= y1 {
			continue
		}
		label := strings.TrimSpace(token[12:])
		if label == "" {
			continue
		}
		xScale, yScale := 1, 1
		if v.frameW != 800 || v.frameH != 600 {
			xScale = v.frameW / 800
			yScale = v.frameH / 600
		}
		v.screen.Buttons = append(v.screen.Buttons, ScreenItem{
			Kind:  ScreenItemButton,
			X:     x1 * xScale,
		// title03/04 的逐像素差异证明这一代 0x25 的矩形是 top-left
			// （高亮块正好 y=250..295/300..345…）；以前按 599-y2 翻转，
			// 六个按钮全部错位，点 START 反而可能命中 DATALOAD。
			Y: y1 * yScale,
			W: (x2 - x1 + 1) * xScale,
			H: (y2 - y1 + 1) * yScale,
			Label: label,
		})
		v.screenFilled = true
	}
	if isTitleName(v.screen.Base) {
		v.titleBase, v.titleBaseOn = v.screen.Base, v.screen.BaseOn
	}
	if count > 0 && len(v.screen.Buttons) > 0 {
		v.mapMenu = true
	}
}

func textHexPositions(body string) []int {
	out := make([]int, 0, 8)
	for i := 0; i+12 <= len(body); i++ {
		ok := true
		for j := i; j < i+12; j++ {
			c := body[j]
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		// 标签紧随其后；12 位必须是独立的一组（前一位不是十六进制）。
		if i > 0 && isHex(body[i-1]) {
			continue
		}
		if i+12 < len(body) && isHex(body[i+12]) {
			continue
		}
		out = append(out, i)
		i += 11
	}
	return out
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func hex3(text string) (int, bool) {
	if len(text) != 3 {
		return 0, false
	}
	out := 0
	for i := 0; i < 3; i++ {
		c := text[i]
		out <<= 4
		switch {
		case c >= '0' && c <= '9':
			out += int(c - '0')
		case c >= 'a' && c <= 'f':
			out += int(c-'a') + 10
		case c >= 'A' && c <= 'F':
			out += int(c-'A') + 10
		default:
			return 0, false
		}
	}
	return out, true
}

func isResourceName(text string) bool {
	if !isAssetName(text) {
		return false
	}
	// 纯数字是页码/坐标，不是 GRD/音频资源名。
	return text[0] < '0' || text[0] > '9'
}

func isAssetName(text string) bool {
	if text == "" {
		return false
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '_' || c == '-' || c == '$' {
			continue
		}
		return false
	}
	return true
}

// setScreenBaseOld 处理 0x2E：`\x02\x17,base,base_on`。
func (v *VM) setScreenBaseOld(r *script.Record) {
	text := script.DecodeText(r.Raw)
	fields := strings.Split(text, ",")
	names := make([]string, 0, 2)
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if isAssetName(field) {
			names = append(names, field)
		}
	}
	if len(names) == 0 {
		return
	}
	if v.screen == nil {
		v.beginScreen()
	}
	// 第一个字段是控制字节 + 名字（如 "02 17" 里的 17 不是名字），
	// isAssetName 已把纯数字控制字段过滤掉。
	v.screen.Base = names[0]
	if len(names) >= 2 {
		v.screen.BaseOn = names[1]
	}
	if isTitleName(v.screen.Base) {
		v.titleBase, v.titleBaseOn = v.screen.Base, v.screen.BaseOn
	}
	v.mapMenu = true
	v.screenFilled = true
}

// addMapButtonOld 处理 0x31。
//
// 操作数：`<三字符类型><两字节偏移><三字符 x><三字符 y>... ,标签`。
// 类型 1（"001"）是地图页按钮，类型 2（"002"）是格子按钮；旧世代
// 坐标同样是 0..600 参考系。无法解析时退化为一个 160x40 的按钮，
// 但**保留标签**——标签是流程的关键，矩形只是视觉。
func (v *VM) addMapButtonOld(r *script.Record) {
	text := script.DecodeText(r.Raw)
	if len(text) < 3 {
		return
	}
	label := ""
	if comma := strings.LastIndex(text, ","); comma >= 0 {
		label = strings.TrimSpace(text[comma+1:])
	}
	if label == "" || !isAssetName(label) {
		return
	}
	if v.screen == nil {
		v.beginScreen()
	}
	x, y, w, h := 0, 0, 160, 60
	switch text[0:3] {
	case "001":
		// 树界面条目：`001<4 个控制字节>,<变量>,<文本>,<标签>`，
		// 变量为 0 时原版不画也不响应。
		parts := strings.Split(text, ",")
		if len(parts) >= 4 {
			name := strings.ToLower(strings.TrimSpace(parts[len(parts)-3]))
			if name != "" && strings.HasPrefix(name, "$") {
				if value, _ := v.textVarNumber(name); value == 0 {
					return
				}
			}
		}
		y = 200 + 70*len(v.screen.Buttons)
		w = 600
	case "002":
		// 地图热点：`002<xIndex+20><yIndex+20><hex3 srcW><hex3 srcH>,标签`。
		// x/y 是 10 列网格的索引，不是像素；旧代码把 srcW/srcH 当 x/y，
		// 热区落在右下角，玩家点地图上的节点没反应。
		xi := int(text[3]) - 0x14
		yi := int(text[4]) - 0x14
		if xi < 0 {
			xi = 0
		}
		if yi < 0 {
			yi = 0
		}
		cellW, cellH := 80, 60
		x = xi * cellW
		y = yi * cellH
		w = cellW
		h = cellH
	default:
		return
	}
	v.screen.Buttons = append(v.screen.Buttons, ScreenItem{
		Kind: ScreenItemButton, X: x, Y: y, W: w, H: h, Label: label,
	})
	v.screenFilled = true
}

// setScreenGraphicOld 处理 0x2A：4 张界面图（空/未完成/底图/悬停）。
func (v *VM) setScreenGraphicOld(r *script.Record) {
	text := script.DecodeText(r.Raw)
	names := make([]string, 0, 4)
	for _, field := range strings.Split(text, ",") {
		field = strings.TrimSpace(field)
		if isAssetName(field) {
			names = append(names, field)
		}
	}
	if len(names) < 4 {
		return
	}
	v.applyPageGraphic(ScreenGraphic{Empty: names[0], Incomplete: names[1], Base: names[2], BaseOn: names[3]})
	v.screenFilled = true
}

// execImageOld 处理旧世代的图像命令。
//
// 32..3F 全是“载图”，差别是控制字节/坐标字段的长度；名字永远是操作数里
// 最后一个字母数字串。按名字前缀分类：AC/CG 是事件 CG，其余是背景；
// 46..4C 是立绘部件，50/51 是立绘合成列表。
func (v *VM) execImageOld(r *script.Record) {
	switch r.Cmd {
	case 0x46, 0x47, 0x48, 0x49, 0x4A, 0x4B:
		// 立绘部件单独载入：原引擎先缓存，再由 0x50/51 组装。
		if name := textAssetName(r.Raw); name != "" && name != "null" {
			v.images = append(v.images, ImageOp{Kind: 14, Name: name, Slot: -1})
		}
	case 0x4C:
		// logo：名字在操作数第 33 字节，前面的数字坐标与名字连在一起，
		// 按“最长字母数字串”会把 logo 前面的 id 当资源名而丢掉整张图。
		// 记录含命令字节时名字在偏移 33，Raw 已去掉命令，所以是 32。
		if len(r.Raw) > 32 {
			if name := strings.TrimSpace(script.DecodeText(r.Raw[32:])); name != "" && name != "null" {
				// logo 是整屏/居中图，按立绘层贴出（stage 会以屏幕中心对齐）。
				v.images = append(v.images, ImageOp{Kind: 2, Name: name, Slot: 0, Alpha: 255, Scale: 1})
			}
		}
	case 0x2D:
		// 树/状态界面：`02 24 ,sys_tree_base01`，名字在逗号后。
		text := script.DecodeText(r.Raw)
		if comma := strings.LastIndex(text, ","); comma >= 0 {
			if name := strings.TrimSpace(text[comma+1:]); isAssetName(name) {
				if v.screen == nil {
					v.beginScreen()
				}
				v.screen.Base = name
				v.mapMenu = true
				v.screenFilled = true
			}
		}
	case 0x50, 0x51:
		names := textPartNames(r.Raw)
		if len(names) == 0 {
			// mode 1 = 清空 1..10 号立绘槽；没有名字的其他模式也按清空。
			v.images = append(v.images, ImageOp{Kind: 1})
			return
		}
		v.images = append(v.images, ImageOp{Kind: 13, Names: names, Slot: 0})
	default:
		name := textAssetName(r.Raw)
		if name == "" || name == "null" {
			return
		}
		// 0x32/0x33 换背景时会先清空 1..10 号立绘槽；0x34/0x35
		// 只换背景、保留立绘。以前不区分，换背景后旧人物还挂在上面。
		if r.Cmd == 0x32 || r.Cmd == 0x33 {
			v.images = append(v.images, ImageOp{Kind: 1})
		}
		if isTextCG(name) {
			v.images = append(v.images, ImageOp{Kind: 3, Name: name})
			return
		}
		v.images = append(v.images, ImageOp{Kind: 0, Name: name})
	}
}

// textAssetName 从操作数里取最后一个字母数字资源名。
//
// 旧世代把控制字节/浮点坐标直接写在同一段里，名字是唯一连续的
// [A-Za-z0-9_-] 串（如 `\x05ABG04C`、`\x02\x02ABG04B`）。
func textAssetName(raw []byte) string {
	text := script.DecodeText(raw)
	best := ""
	start := -1
	for i := 0; i <= len(text); i++ {
		c := byte(0)
		if i < len(text) {
			c = text[i]
		}
		ok := c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '_' || c == '-'
		if ok {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			if i-start > len(best) {
				best = text[start:i]
			}
			start = -1
		}
	}
	// 纯数字串是控制字段，不是资源名。
	if best != "" && best[0] >= '0' && best[0] <= '9' {
		return ""
	}
	return best
}

func isTextCG(name string) bool {
	upper := strings.ToUpper(name)
	return strings.HasPrefix(upper, "AC") || strings.HasPrefix(upper, "CG") || strings.HasPrefix(upper, "FM_")
}

// textPartNames 从 0x50/51 的操作数取立绘部件名。
//
// 操作数形如 `\x02\x05 eye_c0801  eye_c02`，前两个字节是槽位/数量，
// 其余用空格分隔。名字里可能带逗号（换装），统一按空格拆。
func textPartNames(raw []byte) []string {
	// 操作数是 `<0x02><mode><0x20><part>...`；有空格时名字从第 3 字节，
	// 无空格（单部件）时从第 2 字节。`50 02 02 B02BA_03` 与
	// `50 02 05 eye_c0801 eye_c02` 两种写法都要支持。
	text := ""
	offset := 2
	if len(raw) > 2 && raw[2] == 0x20 {
		offset = 3
	}
	if len(raw) > offset {
		text = script.DecodeText(raw[offset:])
	} else {
		text = script.DecodeText(raw)
	}
	words := strings.Fields(text)
	out := make([]string, 0, len(words))
	for _, word := range words {
		word = strings.TrimSpace(word)
		if isAssetName(word) && word != "null" {
			out = append(out, word)
		}
	}
	return out
}

// execAudioOld 处理旧世代的音频命令。
//
// 0x64/0x65/0x74 是 BGM（曲名以 m/me 开头），0x69/0x6E/0x73 是 SE，
// 0x6A 是环境音/ME。停止命令 0x66/0x6B/0x6F/0x76/0x78 的载荷为空，
// 对应停 BGM/停 SE/停全部；原版用不同通道，这里交给 session 的通道管理。
func (v *VM) execAudioOld(r *script.Record) {
	name := textAssetName(r.Raw)
	switch r.Cmd {
	case 0x64:
		// BGM（m01..m13）；原版用单独的 BGM 通道。
		if name == "" {
			return
		}
		v.audio = append(v.audio, Audio{Kind: 0, Name: name, Volume: 1, Loop: true, Channel: 1})
	case 0x74:
		// 循环 ME：通道 2，不是主 BGM；不能覆盖 s.bgm。
		if name == "" {
			return
		}
		v.audio = append(v.audio, Audio{Kind: 1, Name: name, Volume: 1, Loop: true, Channel: 2})
	case 0x65:
		// 音量/淡出参数，不播资源。
		return
	case 0x69:
		if name != "" {
			v.audio = append(v.audio, Audio{Kind: 1, Name: name, Volume: 1, Channel: 1})
		}
	case 0x73:
		if name != "" {
			v.audio = append(v.audio, Audio{Kind: 1, Name: name, Volume: 1, Channel: 2})
		}
	case 0x6A, 0x6E:
		if name != "" {
			v.audio = append(v.audio, Audio{Kind: 1, Name: name, Volume: 1, Channel: 2})
		}
	case 0x66:
		v.audio = append(v.audio, Audio{Kind: 3, Channel: 1})
	case 0x6B, 0x6F:
		v.audio = append(v.audio, Audio{Kind: 5, Channel: 1})
	case 0x76:
		v.audio = append(v.audio, Audio{Kind: 5, Channel: 2})
	case 0x78:
		v.audio = append(v.audio, Audio{Kind: 3, Channel: 1}, Audio{Kind: 4, Channel: 0}, Audio{Kind: 5, Channel: 1})
	}
}

// execSystemOld / execMiscOld 的文本分支由 execTextRecord 中的 switch
// 调用；这些命令不改变 PC，只更新章节/等待/宿主动作。
func (v *VM) execSystemOld(r *script.Record) {
	switch r.Cmd {
	case 0x96, 0x97, 0x98, 0x99, 0x9A, 0x9B, 0x9C:
		// 等待时长是三位/四位十六进制（000007d0 = 2000ms），不是十进制。
		if ms := parseHexOld(strings.TrimSpace(script.DecodeText(r.Raw))); ms > 0 {
			v.waitMs = ms
			v.step = StepWait
		}
	case 0x8C, 0x8D, 0x8E, 0x8F, 0x90, 0x91:
		// 自动/快进/窗口开关：移植版由宿主设置页控制，脚本开关不改变流程。
	case 0x83:
		// 新游戏重置：清掉 tmp/glo 两组周目内变量。
		for key := range v.vars {
			if strings.HasPrefix(key, "$tmp") || strings.HasPrefix(key, "$glo") {
				delete(v.vars, key)
			}
		}
		v.screen = nil
		v.screenFilled = false
		v.choices = nil
		v.step = StepContinue
	case 0xA3, 0xA4, 0xA5, 0xA6, 0xAA:
		// 存档/读档/系统菜单：旧世代由脚本调用系统对话框；这里交给
		// session 的 overlay（A4=存档、A5=读档、A6=系统菜单、AA=姓名）。
		switch r.Cmd {
		case 0xAA:
			if len(r.Raw) > 0 {
				v.nameFields = int(r.Raw[0])
				if v.nameFields < 1 {
					v.nameFields = 1
				}
			}
			v.hostRequest = "name"
		case 0xA4:
			v.hostRequest = "save"
		case 0xA5:
			v.hostRequest = "load"
		case 0xA6:
			v.hostRequest = "settings"
		case 0xA3:
			v.hostRequest = "exit"
		}
	case 0xC8:
		v.setGalleryPageOld(r)
	case 0xC9:
		v.setHScenePageOld(r)
	case 0xCA:
		v.addHSceneButtonOld(r)
	case 0xD2, 0xD3, 0xD4, 0xD5:
		// 画面特效/随机/场景切换：不改变流程；效果留待后续演出层。
	}
}

// setGalleryPageOld 处理 0xC8：CG 鉴赏页。
//
// 载荷：`<count><mode><pageId><grid>,<base>,<baseOn>,<plate> <entry>...`
// entry = `<type><hex3 x1><hex3 y1><hex3 x2><hex3 y2>,<names>`；
// type1 = CG 格，type2/3 = 页面按钮/返回。
func (v *VM) setGalleryPageOld(r *script.Record) {
	text := script.DecodeText(r.Raw)
	space := strings.IndexByte(text, ' ')
	head := text
	desc := ""
	if space >= 0 {
		head, desc = text[:space], text[space+1:]
	}
	fields := strings.Split(head, ",")
	names := make([]string, 0, 3)
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if isResourceName(field) {
			names = append(names, field)
		}
	}
	if v.screen == nil {
		v.beginScreen()
	}
	if len(names) > 0 {
		v.screen.Base = names[0]
	}
	if len(names) > 1 {
		v.screen.BaseOn = names[1]
	}
	if len(names) > 2 {
		v.screen.Graphic.Incomplete = names[2]
	}
	for _, token := range strings.Fields(desc) {
		if len(token) < 14 {
			continue
		}
		kind := token[0] // 0x01/0x02/0x03，不是 ASCII 数字
		x1, ok1 := hex3(token[1:4])
		y1, ok2 := hex3(token[4:7])
		x2, ok3 := hex3(token[7:10])
		y2, ok4 := hex3(token[10:13])
		body := token[13:]
		if comma := strings.Index(body, ","); comma >= 0 {
			body = body[comma+1:]
		}
		body = strings.TrimSpace(body)
		if !ok1 || !ok2 || !ok3 || !ok4 || body == "" {
			continue
		}
		item := ScreenItem{X: x1, Y: y1, W: x2 - x1, H: y2 - y1}
		switch kind {
		case 1:
			item.Kind = ScreenItemCG
			item.Names = splitNames(body)
		case 2, 3:
			item.Kind = ScreenItemButton
			// 脚本里的 RIGHT/CGMODEEND 是真实标签，不能改写成 RETURN：
			// 改写后点击会找不到标签，鉴赏页永远退不出去。
			item.Label = body
		default:
			continue
		}
		if item.W <= 0 || item.H <= 0 {
			if item.Kind != ScreenItemButton {
				continue
			}
			// 页面导航按钮的矩形在脚本里是 0（RIGHT 这类），
				// 给它一个右下角的默认热区，否则鉴赏页退不出去。
			item.X, item.Y = v.frameW-220, v.frameH-80
			item.W, item.H = 200, 60
		}
		if item.Kind == ScreenItemButton {
			v.screen.Buttons = append(v.screen.Buttons, item)
		} else {
			v.screen.Items = append(v.screen.Items, item)
		}
		v.screenFilled = true
	}
}

// setHScenePageOld 处理 0xC9：H 场景回想页底图。
func (v *VM) setHScenePageOld(r *script.Record) {
	text := script.DecodeText(r.Raw)
	// 0xC9 的载荷是 `<mode><hex3 id> <base> <baseOn> <incomplete>`；
	// 底图名在空格之后，不能只取第一段。
	fields := strings.Fields(text)
	names := make([]string, 0, 3)
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if isResourceName(field) {
			names = append(names, field)
		}
	}
	if v.screen == nil {
		v.beginScreen()
	}
	// 每次 0xC9 是一张新的“场景回想”页：上一页的几十个按钮必须清掉，
	// 否则下一页的点击会撞上上一页残留的重叠热区。
	v.screen.Buttons = nil
	v.screen.Items = nil
	v.screen.Default = ""
	if len(names) > 0 {
		v.screen.Base = names[0]
	}
	if len(names) > 1 {
		v.screen.BaseOn = names[1]
	}
	if len(names) > 2 {
		v.screen.Graphic.Incomplete = names[2]
	}
	v.screenFilled = true
}

// addHSceneButtonOld 处理 0xCA 的菜单/状态定义。
//
// 0x15：`<cmd><col><row> <显示文字> <目标脚本>`。显示文字与后面补空的
// 全角空格是分开的，目标在最后一个 ASCII 空格之后。以前把最后一个字段
// （moe_hc1101A 这类资源名）当按钮文字，同时又把所有按钮堆在
// (0, 200+30n, 400x28) 一条竖线上：上百个页面条目互相重叠，玩家点到
// 的位置其实是另一个条目——点“回想”却进了某个 CG 场景。
//
// 0x16：`<cmd><hex3 x1><y1><x2><y2> 标签`，页面底部 END/RIGHT/页码按钮。
// 0x17：无坐标的 RIGHT 下一页。
func (v *VM) addHSceneButtonOld(r *script.Record) {
	if len(r.Raw) == 0 {
		return
	}
	if v.screen == nil {
		v.beginScreen()
	}
	text := script.DecodeText(r.Raw)
	switch r.Raw[0] {
	case 0x15:
		// 头 3 字节是命令 + 两个控制码，之后才是可读文字。
		space := strings.IndexByte(text, ' ')
		if space < 0 {
			return
		}
		body := text[space+1:]
		last := strings.LastIndexByte(strings.TrimRight(body, "\x00"), ' ')
		if last <= 0 {
			return
		}
		display := strings.TrimSpace(strings.Trim(body[:last], "\u3000 "))
		label := strings.TrimSpace(body[last+1:])
		if display == "" || label == "" {
			return
		}
		// hscbase01a 的中央 (约 x=140..580 / y=120..500) 是留给动态选项的
		// 空白区，左侧 x≈0..135 是原版画好的分类栏。0x15 的第二字节在
		// 0x15/0x16/0x17 之间循环，也就是 **3 列**；第三字节约 11~14 个
		// 行号。按 3 列 × 13 行铺在中央，既不会压住左侧分类栏，也不会
		// 盖住底部 y≈516 的 END/页码按钮。
		index := 0
		for _, item := range v.screen.Buttons {
			if item.Text != "" {
				index++
			}
		}
		col, row := index%3, index/3
		x := 146 + col*146
		y := 126 + row*28
		v.screen.Buttons = append(v.screen.Buttons, ScreenItem{
			Kind: ScreenItemButton, X: x, Y: y, W: 142, H: 26,
			Label: label, Text: display,
		})
		v.screenFilled = true
	case 0x16:
		// `<type><hex3 x1><y1><x2><y2> label`
		if len(r.Raw) < 12 {
			return
		}
		x1, _ := hex3(text[1:4])
		y1, _ := hex3(text[4:7])
		x2, _ := hex3(text[7:10])
		y2, _ := hex3(text[10:13])
		label := strings.TrimSpace(text[13:])
		if label == "" {
			return
		}
		text2 := label
		if strings.EqualFold(label, "END") {
			text2 = "戻る"
		} else if strings.EqualFold(label, "RIGHT") {
			text2 = "次へ"
		}
		v.screen.Buttons = append(v.screen.Buttons, ScreenItem{
			Kind: ScreenItemButton, X: x1, Y: y1, W: x2 - x1, H: y2 - y1,
			Label: label, Text: text2,
		})
		v.screenFilled = true
	case 0x17:
		label := strings.TrimSpace(text[1:])
		if label == "" {
			return
		}
		v.screen.Buttons = append(v.screen.Buttons, ScreenItem{
			Kind: ScreenItemButton, X: v.frameW - 190, Y: v.frameH - 78, W: 170, H: 46,
			Label: label, Text: "次へ",
		})
		v.screenFilled = true
	}
}

// setTextVarOld 处理 0x82（直接赋值）与 0x9D（比较后赋值）。
//
// 0x82：`\x01\x02$GLO008 1` -> 变量 = 1。
// 0x9D：`\x04\x02,$glo002,4 \x01\x02,$map001,0` -> 逐项赋值；
// 前面的比较字节在本作里只用于“满足条件才赋值”，当前直接按赋值处理，
// 因为两项的变量互不影响，先赋值不会让流程跳错。
func (v *VM) setTextVarOld(r *script.Record) {
	if r.Cmd == 0x9D {
		v.execConditionalSetOld(r)
		return
	}
	if len(r.Raw) < 4 {
		return
	}
	op := int(r.Raw[0])
	valueType := r.Raw[1]
	body := strings.TrimSpace(script.DecodeText(r.Raw[2:]))
	words := strings.Fields(body)
	if len(words) < 2 || !strings.HasPrefix(words[0], "$") {
		return
	}
	name := strings.ToLower(words[0])
	value := words[1]
	var rhs int32
	if valueType == 1 {
		if strings.HasPrefix(value, "$") {
			rhs, _ = v.textVarNumber(value)
		} else {
			rhs = int32(atoiOr(value, 0))
		}
	} else {
		rhs = int32(atoiOr(value, 0))
	}
	cur, _ := v.textVarNumber(name)
	switch op {
	case 1:
		cur = rhs
	case 2:
		cur += rhs
	case 3:
		cur -= rhs
	case 4:
		cur *= rhs
	case 5:
		if rhs != 0 {
			cur /= rhs
		}
	}
	if cur < 0 {
		cur = 0
	}
	if cur > 255 {
		cur = 255
	}
	v.vars[name] = cur
}

// execConditionalSetOld 处理 0x9D：
// `cmp,var1,val1 op,var2,val2`，仅当比较成立才执行第二条赋值。
func (v *VM) execConditionalSetOld(r *script.Record) {
	cmp := int(r.Raw[0]) // 原版把比较码放在操作数第一个字节
	body := strings.TrimSpace(script.DecodeText(r.Raw[1:]))
	parts := strings.SplitN(body, " ", 2)
	if len(parts) < 2 {
		return
	}
	fields := strings.Split(parts[0], ",")
	if len(fields) < 3 {
		return
	}
	leftName := strings.TrimSpace(fields[1])
	left, _ := v.textVarNumber(leftName)
	right := int32(atoiOr(strings.TrimSpace(fields[2]), 0))
	ok := false
	switch cmp {
	case 1:
		ok = left == right
	case 2:
		ok = left != right
	case 3:
		ok = left > right
	case 4:
		ok = left < right
	case 5:
		ok = left >= right
	case 6:
		ok = left <= right
	}
	if !ok {
		return
	}
	set := strings.Split(parts[1], ",")
	if len(set) < 3 {
		return
	}
	op := 1
	// 第二段的第一个字段是 control+op（如 `02 02`），取空格后的操作码。
	words := strings.Fields(set[0])
	if len(words) > 0 {
		if n, err := strconv.Atoi(words[len(words)-1]); err == nil {
			op = n
		}
	}
	name := strings.ToLower(strings.TrimSpace(set[len(set)-2]))
	rhs := int32(atoiOr(strings.TrimSpace(set[len(set)-1]), 0))
	cur, _ := v.textVarNumber(name)
	switch op {
	case 1:
		cur = rhs
	case 2:
		cur += rhs
	case 3:
		cur -= rhs
	case 4:
		cur *= rhs
	case 5:
		if rhs != 0 {
			cur /= rhs
		}
	}
	if cur < 0 {
		cur = 0
	}
	if cur > 255 {
		cur = 255
	}
	v.vars[name] = cur
}

// screenDefaultAheadText 向后找第一条 0x1E/1F 的同脚本跳转，作为
// 点击空白/取消的默认标签。
func (v *VM) screenDefaultAheadText() string {
	if v.current == nil {
		return ""
	}
	for i := v.pc; i < len(v.current.Records); i++ {
		record := &v.current.Records[i]
		if record.Format != script.FormatText {
			continue
		}
		if record.Cmd != script.TextCmdJump && record.Cmd != script.TextCmdCall {
			continue
		}
		if len(record.Raw) < 3 || record.Raw[0] != 1 {
			continue
		}
		name := strings.TrimSpace(script.DecodeText(record.Raw[2:]))
		if comma := strings.Index(name, ","); comma >= 0 {
			name = strings.TrimSpace(name[comma+1:])
		}
		if name != "" {
			return name
		}
	}
	return ""
}
