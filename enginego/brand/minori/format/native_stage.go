package format

// 原生 `.stage` 指令的操作数解析（Musica 运行时）。
//
// 算法参考：ShinkiEMU 94f5a10 的
// Source/Families/shinki-emu-musica/src/runtime/stage.rs（execute_stage 操作数
// 解析、parse_foreground_spec、scan_int），MIT。这里只移植解析器：没有运行时
// 状态、转场或场景校验，也没有任何作品名、坐标或标题规则。
//
// 操作数形如
// `foreground [reference-x reference-y] background-x-token background-y background-x
// (stand-resource stand-spec)*`，背景三元组从 `bg` 开始，可选参考坐标对按原生
// 代码的方式识别，每个站位规格是 `pos[,offs]`。资源名保持普通文件名：原生
// `musica:/bg/...` URI 由使用方拼装，不在本解析器里。

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	// maxStageResourceLen 是允许的最长资源名。
	maxStageResourceLen = 255
	// 原生解析器接受 4..=26 个操作数（去掉可选的末尾空字段之后）。
	minStageTokens = 4
	maxStageTokens = 26
	// maxStands 是原生舞台状态允许的最大立绘数。
	maxStands = 10
)

// NativeStage 是一条原生 stage 指令的解析结果。
type NativeStage struct {
	Foreground        ForegroundLayers `json:"foreground"`
	ReferencePosition *[2]int32        `json:"reference_position,omitempty"`
	Background        *StageLayer      `json:"background,omitempty"`
	Stands            []StandLayer     `json:"stands"`
}

// ForegroundLayers 是复合前景：`prefix:main,second,third+plus`，
// 每段 `*` 或空串表示隐藏。
type ForegroundLayers struct {
	Main   *string `json:"main,omitempty"`
	Second *string `json:"second,omitempty"`
	Third  *string `json:"third,omitempty"`
	Plus   *string `json:"plus,omitempty"`
	Prefix *string `json:"prefix,omitempty"`
}

// StageLayer 是一张带坐标的背景/前景图层。
type StageLayer struct {
	Resource string `json:"resource"`
	X        int32  `json:"x"`
	Y        int32  `json:"y"`
}

// StandLayer 是一张立绘；Filter 是该立绘单独的 HSV/覆盖图后缀。
type StandLayer struct {
	Resource          string       `json:"resource"`
	Position          int32        `json:"position"`
	ResourceParameter int32        `json:"resource_parameter"`
	Filter            *StandFilter `json:"filter,omitempty"`
}

// StandFilter 是单张立绘的滤镜覆盖值。
//
// 原程序用最后一个 `:` 拆开文件名和后缀：后缀为空保持全局值；以 `[` 开头时
// `[H,S,V]` 覆盖全局 HSV，`]` 之后是覆盖图名（为空就不套覆盖图）；不以 `[`
// 开头时只清掉覆盖图。
type StandFilter struct {
	// HSV 为 nil 时沿用 `.HSVfilter` 的立绘值。
	HSV *[3]int32 `json:"hsv,omitempty"`
	// Overlay 为 nil 时沿用 `.overlay` 的立绘值，指向空串表示不套覆盖图。
	Overlay *string `json:"overlay,omitempty"`
}

// ParseNativeStage 解析一条原生 stage 指令的操作数。
//
// 原生脚本可能以一个空字段结尾；先去掉它再做长度检查。第二个空字段或
// 第一个字段为空都算错误。
func ParseNativeStage(tokens []string) (*NativeStage, error) {
	if len(tokens) > 0 && tokens[len(tokens)-1] == "" {
		tokens = tokens[:len(tokens)-1]
	}
	if len(tokens) < minStageTokens || len(tokens) > maxStageTokens ||
		(len(tokens) > 0 && tokens[len(tokens)-1] == "") {
		return nil, fmt.Errorf("stage 参数个数 %d 非法（应为 4..=26）", len(tokens))
	}
	foreground, err := parseForeground(tokens[0])
	if err != nil {
		return nil, err
	}
	cursor := 1
	// 原生参考坐标：两个 token 都不含小数点且以十进制整数开头
	//（sscanf("%d") 语义）；否则这对 token 属于背景字段。
	var referencePosition *[2]int32
	if len(tokens) >= 6 && !strings.Contains(tokens[1], ".") && !strings.Contains(tokens[2], ".") {
		if x, ok := scanInt(tokens[1]); ok {
			if y, ok := scanInt(tokens[2]); ok {
				cursor = 3
				referencePosition = &[2]int32{x, y}
			}
		}
	}
	if cursor+3 > len(tokens) || (len(tokens)-cursor-3)%2 != 0 {
		return nil, fmt.Errorf("stage 参数不是背景三字段加站位数对的布局")
	}
	x, _ := scanInt(tokens[cursor+1])
	y, _ := scanInt(tokens[cursor+2])
	var background *StageLayer
	backgroundResource, err := stageResource(tokens[cursor])
	if err != nil {
		return nil, err
	}
	if backgroundResource != nil {
		background = &StageLayer{Resource: *backgroundResource, X: x, Y: y}
	}
	cursor += 3
	stands := []StandLayer{}
	for cursor < len(tokens) {
		if tokens[cursor] == "*" && cursor+1 < len(tokens) && tokens[cursor+1] == "0" {
			cursor += 2
			continue
		}
		standName, filter, err := splitStandFilter(tokens[cursor])
		if err != nil {
			return nil, err
		}
		standResource, err := stageResource(standName)
		if err != nil {
			return nil, err
		}
		if standResource == nil {
			return nil, fmt.Errorf("stage 站位 %d 缺少资源名", cursor)
		}
		if cursor+1 >= len(tokens) {
			return nil, fmt.Errorf("stage 站位 %d 缺少位置参数", cursor)
		}
		spec := tokens[cursor+1]
		// 原生站位规格是 `pos[,offs]`，两半都按前导整数扫描。
		parts := strings.Split(spec, ",")
		position, _ := scanInt(parts[0])
		var resourceParameter int32
		if len(parts) > 1 {
			resourceParameter, _ = scanInt(parts[1])
		}
		if len(parts) > 2 {
			return nil, fmt.Errorf("stage 站位 %d 的位置参数超过两段", cursor)
		}
		stands = append(stands, StandLayer{
			Resource:          *standResource,
			Position:          position,
			ResourceParameter: resourceParameter,
			Filter:            filter,
		})
		cursor += 2
	}
	if len(stands) > maxStands {
		return nil, fmt.Errorf("stage 站位数 %d 超过 %d", len(stands), maxStands)
	}
	return &NativeStage{
		Foreground:        *foreground,
		ReferencePosition: referencePosition,
		Background:        background,
		Stands:            stands,
	}, nil
}

// parseForeground 解析复合前景文法：操作数先按 `:` 分成前缀层和槽列表；
// 槽列表按 `+` 拆出 plus，再按最多两个 `,` 拆成 main、second、third。
// `*` 和空片段都表示隐藏该层。
func parseForeground(spec string) (*ForegroundLayers, error) {
	prefix := (*string)(nil)
	rest := spec
	if head, tail, ok := strings.Cut(spec, ":"); ok {
		prefix = &head
		rest = tail
	}
	mainPart := rest
	var plus *string
	if head, tail, ok := strings.Cut(rest, "+"); ok {
		mainPart = head
		plus = &tail
	}
	commas := strings.SplitN(mainPart, ",", 3)
	main := commas[0]
	var second, third *string
	if len(commas) > 1 {
		second = &commas[1]
	}
	if len(commas) > 2 {
		third = &commas[2]
	}
	layers := &ForegroundLayers{}
	var err error
	if layers.Main, err = stageResource(main); err != nil {
		return nil, err
	}
	if layers.Second, err = stageResourceOptional(second); err != nil {
		return nil, err
	}
	if layers.Third, err = stageResourceOptional(third); err != nil {
		return nil, err
	}
	if layers.Plus, err = stageResourceOptional(plus); err != nil {
		return nil, err
	}
	if layers.Prefix, err = stageResourceOptional(prefix); err != nil {
		return nil, err
	}
	return layers, nil
}

// stageResourceOptional 是 resource 的 Option<&str> 版本：nil 视作空串。
func stageResourceOptional(name *string) (*string, error) {
	if name == nil {
		return stageResource("")
	}
	return stageResource(*name)
}

// splitStandFilter 在最后一个 `:` 处拆开 `name.png:[H,S,V]overlay.png`；
// 没有 `:` 的名字不带滤镜。
func splitStandFilter(token string) (string, *StandFilter, error) {
	index := strings.LastIndex(token, ":")
	if index < 0 {
		return token, nil, nil
	}
	name, suffix := token[:index], token[index+1:]
	if suffix == "" {
		return name, nil, nil
	}
	if !strings.HasPrefix(suffix, "[") {
		empty := ""
		return name, &StandFilter{HSV: nil, Overlay: &empty}, nil
	}
	inner := suffix[1:]
	values, overlay, ok := strings.Cut(inner, "]")
	if !ok {
		return "", nil, fmt.Errorf("stage 立绘滤镜缺少 `]`：%q", token)
	}
	var hsv [3]int32
	for i, part := range strings.Split(values, ",") {
		if i >= len(hsv) {
			break
		}
		hsv[i], _ = scanInt(strings.TrimSpace(part))
	}
	overlayResource, err := stageResource(overlay)
	if err != nil {
		return "", nil, err
	}
	overlayText := ""
	if overlayResource != nil {
		overlayText = *overlayResource
	}
	return name, &StandFilter{HSV: &hsv, Overlay: &overlayText}, nil
}

// scanInt 是原生数字扫描（sscanf("%d")）：可选符号后跟十进制数字，
// 从 token 开头开始；其它情况失败。
func scanInt(value string) (int32, bool) {
	index := 0
	if index < len(value) && (value[index] == '-' || value[index] == '+') {
		index++
	}
	digits := 0
	for index+digits < len(value) && value[index+digits] >= '0' && value[index+digits] <= '9' {
		digits++
	}
	if digits == 0 {
		return 0, false
	}
	parsed, err := strconv.ParseInt(value[:index+digits], 10, 32)
	if err != nil {
		return 0, false
	}
	return int32(parsed), true
}

// stageResource 把 `*` 和空字段视为隐藏；其它必须是安全的相对资源路径
// （平面文件名或 `scroll\bg_f.png` 这样的相对子目录）。
func stageResource(name string) (*string, error) {
	if name == "" || name == "*" {
		return nil, nil
	}
	if len(name) > maxStageResourceLen {
		return nil, fmt.Errorf("stage 资源名过长（%d 字节，上限 %d）", len(name), maxStageResourceLen)
	}
	if strings.Contains(name, ":") || strings.ContainsRune(name, 0) ||
		strings.HasPrefix(name, "/") || strings.HasPrefix(name, "\\") ||
		strings.HasSuffix(name, "/") || strings.HasSuffix(name, "\\") {
		return nil, fmt.Errorf("stage 资源名不是安全的相对路径：%q", name)
	}
	for _, segment := range strings.FieldsFunc(name, func(r rune) bool { return r == '/' || r == '\\' }) {
		if segment == "" || segment == "." || segment == ".." {
			return nil, fmt.Errorf("stage 资源名包含非法路径段：%q", name)
		}
	}
	// FieldsFunc 会吞掉空段，所以单独检查连续分隔符。
	for i := 0; i+1 < len(name); i++ {
		if (name[i] == '/' || name[i] == '\\') && (name[i+1] == '/' || name[i+1] == '\\') {
			return nil, fmt.Errorf("stage 资源名包含非法路径段：%q", name)
		}
	}
	result := name
	return &result, nil
}
