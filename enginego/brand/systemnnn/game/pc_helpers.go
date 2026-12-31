package game

// 本文件逐函数移植参考实现 game_session.cpp 匿名命名空间里的纯工具：
// 配置文本解析、PC 日期/随机数、CP932 列表切分、鉴赏完成度。
// 它们不持有会话状态，单独成文件便于逐条对照原实现。

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/save"
	"kizuna/enginego/brand/systemnnn/script"
)

const (
	// VariableCount 是脚本变量总数（含系统变量段）。
	VariableCount = 32768
	// FirstSystemVariable 是系统变量在 vars 数组中的起点。
	// 200..system_variable_end 由 RuntimeContext 持有，不在会话变量里。
	FirstSystemVariable = 200
	// SnapshotMagic 是本会话私有快照的魔数 'N','N','S','1'。
	SnapshotMagic = 0x31534e4e
	// SnapshotVersion 19 在 18 之后加入 chart 运行态（可选布尔 + 有界 records）
	// 与 chart 菜单的 scroll/描述/指针三字段。
	SnapshotVersion = 19

	DefaultNextMessageType = 3
	HeroineLimit           = 12
	ObjectLimit            = 1024
	BacklogCapacity        = 100
	BacklogJumpBudget      = 24 * 1024 * 1024
)

// DaysOfMonth 保留 2 月 29 日，闰年判断由调用方补一天差值。
var DaysOfMonth = [13]int{0, 31, 29, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}

// ClockFields 是脚本系统时间变量的名字表，顺序与 local_clock_fields 一致。
var ClockFields = [8]string{"systemyear", "systemmonth", "systemday", "systemhour",
	"systemminute", "systemsecond", "systemweek", "systemmillisecond"}

// fileText 读原始配置文本；读失败按空串处理（原版 read_text 对缺失文件返回空）。
func fileText(path string) string {
	if path == "" {
		return ""
	}
	text, err := nnnruntime.ReadText(path)
	if err != nil {
		return ""
	}
	return text
}

// linesOf 按行切分并去掉行尾 \r、空格与制表符，丢弃空行。
// 这是原版的配置行语义：字段解析从不看到行尾空白。
func linesOf(text string) []string {
	var lines []string
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimRight(raw, "\r \t")
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// fieldsOf 把配置按行、再按逗号切成扁平字段表。
// 逗号分隔保留空字段（原版 substr 语义），空行不贡献字段。
func fieldsOf(text string) []string {
	var out []string
	for _, line := range linesOf(text) {
		for start := 0; start < len(line); {
			comma := strings.IndexByte(line[start:], ',')
			if comma < 0 {
				out = append(out, line[start:])
				break
			}
			out = append(out, line[start:start+comma])
			start += comma + 1
		}
	}
	return out
}

// number 解析完整十进制整数；有多余字符时返回 fallback。
func number(s string, fallback int) int {
	value, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || value < -1<<31 || value > 1<<31-1 {
		return fallback
	}
	return int(value)
}

// leadingInt 模拟 C++ 流提取：读入可选符号和至少一位数字，忽略后面的字符。
// 配置里常见的 "10 // comment" 因此仍得到 10。
func leadingInt(s string) (int, bool) {
	s = strings.TrimLeft(s, " \t")
	end := 0
	if end < len(s) && (s[end] == '-' || s[end] == '+') {
		end++
	}
	digits := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
		digits++
	}
	if digits == 0 {
		return 0, false
	}
	value, err := strconv.ParseInt(s[:end], 10, 64)
	if err != nil || value < -1<<31 || value > 1<<31-1 {
		return 0, false
	}
	return int(value), true
}

// configInt 读取 "key value" 形式的整数字段；键按 CP932 折叠比较。
func configInt(text, name string, fallback int) int {
	wanted := resource.FoldCP932(name)
	for _, line := range linesOf(text) {
		tokens := strings.Fields(line)
		if len(tokens) < 2 || resource.FoldCP932(tokens[0]) != wanted {
			continue
		}
		if value, ok := leadingInt(tokens[1]); ok {
			return value
		}
	}
	return fallback
}

// configText 读取键之后到行尾的原始文本（保留内部空格）。
func configText(text, name, fallback string) string {
	wanted := resource.FoldCP932(name)
	for _, line := range linesOf(text) {
		start := strings.IndexFunc(line, func(r rune) bool { return r != ' ' && r != '\t' })
		if start < 0 {
			continue
		}
		splitRel := strings.IndexFunc(line[start:], func(r rune) bool { return r == ' ' || r == '\t' })
		if splitRel < 0 {
			continue
		}
		split := start + splitRel
		if resource.FoldCP932(line[start:split]) != wanted {
			continue
		}
		value := strings.IndexFunc(line[split:], func(r rune) bool { return r != ' ' && r != '\t' })
		if value >= 0 {
			return line[split+value:]
		}
	}
	return fallback
}

// optionalClassCreated 判断 init 配置是否启用了某个可选类。
// IsDefault 只决定缺省值：默认类除非显式禁用，否则创建。
func optionalClassCreated(init, name string) bool {
	isDefault := configInt(init, name+"IsDefault", 0) != 0
	def := 1
	if isDefault {
		def = 0
	}
	return configInt(init, name+"ClassDisable", def) == 0
}

// validEditedText 校验玩家编辑的名字/替换文本：
//   - 单字节模式：允许的 ASCII（汉字模式放宽到 0x20 以上但排除 DEL）。
//   - 双字节模式：必须是完整的 CP932 双字节序列，且汉字输入不收 0xF0 以上扩展区。
func validEditedText(text string, oneByte, kanji bool) bool {
	if strings.IndexByte(text, 0) >= 0 {
		return false
	}
	if oneByte {
		for i := 0; i < len(text); i++ {
			c := text[i]
			if kanji {
				if c < 0x20 || c == 0x7f {
					return false
				}
			} else if c < 0x20 || c > 0x7e || c == '#' {
				return false
			}
		}
		return true
	}
	if len(text)%2 != 0 {
		return false
	}
	for i := 0; i < len(text); i += 2 {
		lead := text[i]
		if !resource.CP932Lead(lead) || (kanji && lead >= 0xf0) {
			return false
		}
	}
	return true
}

// configRGB 读 nameR/nameG/nameB 三个分量并夹到 0..255，返回 0xRRGGBB。
func configRGB(text, name string, r, g, b int) int {
	clamp := func(v int) int { return min(max(v, 0), 255) }
	return clamp(configInt(text, name+"R", r))<<16 |
		clamp(configInt(text, name+"G", g))<<8 |
		clamp(configInt(text, name+"B", b))
}

// scriptStem 把脚本路径规范成不带目录与 .spt 后缀的名字。
func scriptStem(name string) string {
	name = resource.NormalizeCP932Path(name)
	if slash := strings.LastIndexByte(name, '/'); slash >= 0 {
		name = name[slash+1:]
	}
	if len(name) >= 4 && strings.EqualFold(name[len(name)-4:], ".spt") {
		name = name[:len(name)-4]
	}
	return name
}

// weekdayYMD 用 Zeller 同款的整数公式求星期（0=周日）。
// 原版对负数取模依赖 C++ 的有符号余数，这里手工补 7 保持一致。
func weekdayYMD(year, month, day int64) int {
	if month <= 2 {
		year--
		month += 12
	}
	raw := (year + year/4 - year/100 + year/400 + (13*month+8)/5 + day) % 7
	if raw < 0 {
		raw += 7
	}
	return int(raw)
}

// weekday 的 monthDay 是 MMDD 编码。
func weekday(year int64, monthDay int) int {
	return weekdayYMD(year, int64(monthDay/100), int64(monthDay%100))
}

// pcRandom 复刻 PC 的 rand()%10000：LCG 抽取，最多 50 次取小于 30000 的值。
// 调用方持有状态，保证存档能精确恢复随机序列。
func pcRandom(state *uint32) script.Value {
	draw := func() int32 {
		*state = 214013*(*state) + 2531011
		return int32((*state >> 16) & 0x7fff)
	}
	for i := 0; i < 50; i++ {
		if r := draw(); r < 30000 {
			return r % 10000
		}
	}
	return draw() % 10000
}

// LocalClockNow 采样本地时间：YYYYMMDD + 当天毫秒数。
func LocalClockNow() ScriptClockSample {
	now := time.Now()
	return ScriptClockSample{
		Date:         now.Year()*10000 + int(now.Month())*100 + now.Day(),
		Milliseconds: ((now.Hour()*60+now.Minute())*60+min(now.Second(), 59))*1000 + now.Nanosecond()/1e6,
	}
}

// ValidClockSample 校验日期字段与毫秒范围；非法时钟会让脚本变量变成垃圾。
func ValidClockSample(sample ScriptClockSample) bool {
	year := sample.Date / 10000
	month := sample.Date / 100 % 100
	day := sample.Date % 100
	if year < 1 || year > 65535 || month < 1 || month > 12 || day < 1 ||
		sample.Milliseconds < 0 || sample.Milliseconds >= 86400000 {
		return false
	}
	leap := year%4 == 0 && (year%100 != 0 || year%400 == 0)
	limit := DaysOfMonth[month]
	if month == 2 && !leap {
		limit--
	}
	return day <= limit
}

// localClockFields 展开成脚本可见的 8 个字段：
// 年、月、日、时、分、秒、星期、毫秒。
func localClockFields(sample ScriptClockSample) [8]int {
	return [8]int{
		sample.Date / 10000,
		sample.Date / 100 % 100,
		sample.Date % 100,
		sample.Milliseconds / 3600000,
		sample.Milliseconds / 60000 % 60,
		sample.Milliseconds / 1000 % 60,
		weekday(int64(sample.Date/10000), sample.Date%10000),
		sample.Milliseconds % 1000,
	}
}

func pcSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' }

// cgAnimationSeparator 判断逗号是否是 CG 动画名的一部分（"#12/…"）。
// CG 列表形如 "a#1/2,b#3/4"，逗号只在名字边界处切分。
func cgAnimationSeparator(text string, start, comma int) bool {
	for start < comma && (text[start] == '*' || text[start] == '@' || text[start] == '!') {
		start++
	}
	if start+1 >= comma || text[start] != '#' {
		return false
	}
	start++
	digit := func(c byte) bool { return c >= '0' && c <= '9' }
	for ; start < comma; start++ {
		if !digit(text[start]) {
			return false
		}
	}
	end := comma + 1
	for end < len(text) && digit(text[end]) {
		end++
	}
	return end > comma+1 && end < len(text) && text[end] == '/'
}

// pcList 按 PC 的规则切分资源名列表：空白/逗号分隔，CP932 双字节整体前进。
// cg 为真时逗号可能属于动画名，需要额外判定。
func pcList(text string, cg bool) ([]string, error) {
	if strings.IndexByte(text, 0) >= 0 {
		return nil, errors.New("SystemNNN 列表包含 NUL")
	}
	var tokens []string
	for cursor := 0; cursor < len(text); {
		if text[cursor] == ',' {
			cursor++
		}
		for cursor < len(text) && pcSpace(text[cursor]) {
			cursor++
		}
		if cursor == len(text) {
			break
		}
		start := cursor
		for cursor < len(text) {
			c := text[cursor]
			if pcSpace(c) || (c == ',' && (!cg || !cgAnimationSeparator(text, start, cursor))) {
				break
			}
			lead := (c >= 0x81 && c <= 0x9f) || (c >= 0xe0 && c <= 0xfc)
			if lead && cursor+1 < len(text) {
				cursor += 2
			} else {
				cursor++
			}
		}
		if cursor-start > 255 || len(tokens) == 65536 {
			return nil, errors.New("SystemNNN 列表超出上限")
		}
		tokens = append(tokens, text[start:cursor])
	}
	return tokens, nil
}

// GalleryKey 生成鉴赏解锁键：kind 高 4 位、group 中 12 位、index 低 16 位。
func GalleryKey(kind nnnruntime.GalleryKind, group, index script.Word) script.Word {
	return script.Word(kind)<<28 | group<<16 | index
}

// readCGCounts 逐卷读取 spt/cglistNN.xtx（NN 从 01 到 256，十位超过 9 用 A..F）。
// 第一卷缺失即停止：原版把卷号当作连续序列。
func readCGCounts(root string) ([]int, error) {
	var counts []int
	total := 0
	for i := 1; i <= 256; i++ {
		tens := byte('0' + i/10)
		if i >= 100 {
			tens = byte('A' + (i-100)/10)
		}
		name := fmt.Sprintf("cglist%c%d.xtx", tens, i%10)
		path, err := nnnruntime.Find(root, "spt", name, nil)
		if err != nil || path == "" {
			break
		}
		items, err := pcList(fileText(path), true)
		if err != nil {
			return nil, err
		}
		total += len(items)
		if total > 65536 {
			return nil, errors.New("CG 完成度表超出上限")
		}
		counts = append(counts, len(items))
	}
	return counts, nil
}

// readSceneRequirements 解析 spt/scene.dat：每组场景记录需要的 film 解锁键。
// 文件是 save.SnapshotReader 的格式：可选总长度、组数、每组的场景数。
func readSceneRequirements(root string) ([][]script.Word, error) {
	text, err := nnnruntime.Read(root, "spt", "scene.dat", nil)
	if err != nil || text == "" {
		return nil, err
	}
	bytes := []byte(text)
	in := save.NewSnapshotReader(bytes)
	size := in.U32()
	if in.Err() != nil {
		return nil, in.Err()
	}
	if (size != 0 && int(size) != len(bytes)) || len(bytes)%4 != 0 {
		return nil, errors.New("scene.dat 大小非法")
	}
	var scenes [][]script.Word
	groups := in.Size(256)
	for group := 0; group < groups; group++ {
		count := in.Size(4096)
		if count > 65536-len(scenes) {
			return nil, errors.New("场景完成度表超出上限")
		}
		for scene := 0; scene < count; scene++ {
			s := in.I32()
			project := s
			if project < 0 {
				project = -project
			}
			if project > 0xfff {
				return nil, errors.New("场景脚本号非法")
			}
			films := in.Size(4096)
			required := make([]script.Word, 0, films)
			for i := 0; i < films; i++ {
				film := in.I32()
				if film > 65536 || film < -65536 {
					return nil, errors.New("场景影片号非法")
				}
				if film > 0 {
					required = append(required, GalleryKey(nnnruntime.GalleryFilm, script.Word(project), script.Word(film-1)))
				}
			}
			scenes = append(scenes, required)
		}
	}
	if in.Err() != nil {
		return nil, in.Err()
	}
	if size != 0 && in.Remaining() != 0 {
		return nil, errors.New("scene.dat 尾部有多余数据")
	}
	return scenes, nil
}

// completionPercent 保证"有解锁就至少 1%"，避免进度条永远显示 0。
func completionPercent(unlocked, total int) int {
	if unlocked == 0 || total == 0 {
		return 0
	}
	return max(1, unlocked*100/total)
}

// speaking 判断消息首行是否是"带引号的名字行"，返回名字。
// 旧脚本可能省略引号的调色板项，因此只在明确的引号/括号开头时认定。
func speaking(raw string) string {
	br := strings.IndexAny(raw, "\r\n")
	if br < 0 || br == 0 || br > 72 {
		return ""
	}
	text := strings.IndexFunc(raw[br:], func(r rune) bool { return r != '\r' && r != '\n' })
	if text < 0 {
		return ""
	}
	text += br
	if raw[text] == '"' || strings.HasPrefix(raw[text:], "\x81\x67") ||
		strings.HasPrefix(raw[text:], "\x81\x75") || strings.HasPrefix(raw[text:], "\x81\x77") {
		return raw[:br]
	}
	return ""
}

// compactMessage 去掉所有空白，用于存档摘要/去重。
func compactMessage(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\r', '\n', ' ', '\t':
		default:
			b.WriteByte(text[i])
		}
	}
	return b.String()
}

// messageRows 按 CR/LF/CRLF 切行；空行保留（它们是排版的一部分）。
func messageRows(text string) []string {
	var rows []string
	for start := 0; start < len(text); {
		end := strings.IndexAny(text[start:], "\r\n")
		if end < 0 {
			rows = append(rows, text[start:])
			break
		}
		end += start
		rows = append(rows, text[start:end])
		start = end + 1
		if text[end] == '\r' && start < len(text) && text[start] == '\n' {
			start++
		}
	}
	return rows
}

// joinMessageRows 用 CRLF 重新拼接，与 PC 存档里的多行消息一致。
func joinMessageRows(rows []string) string {
	var b strings.Builder
	for i, row := range rows {
		if i > 0 {
			b.WriteString("\r\n")
		}
		b.WriteString(row)
	}
	return b.String()
}

// renderLayerCapacity 决定引擎实际使用的图层槽数。
//
// 16 层限制只在"有经典 var.fxf 而没有 var2.fxf"的旧工程生效；
// 其余一律 32 槽，因为扩展工程的高槽位也要能显示。
func renderLayerCapacity(activeLayers uint32, hasVar2, hasVar bool) uint32 {
	if activeLayers == 16 && !hasVar2 && hasVar {
		return 16
	}
	return 32
}
