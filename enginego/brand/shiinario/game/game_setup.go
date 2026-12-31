package game

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// ErrNoEngineVersion 表示 RIO.INI 缺失，或存在但没有 vX.Y 形式的引擎版本。
// 对应原生 GameSetup::Read 抛出的 InvalidDataError 文案。
var ErrNoEngineVersion = errors.New("shiinario: RIO.INI is missing or names no engine version")

// GameSetup 是启动一个游戏所需的最小元数据，对应 GameSetup.h。
//
// 刻意不包含 CreateVm：VM 构造依赖 ScnOps/ScnVm/主机接口，属于 session 层；
// 这里只把版本、起始脚本、窗口尺寸、色深、表面数和存档目录准备好。
type GameSetup struct {
	Version string
	// Game 是打开归档时使用的方案名（GameData.SchemeName）。
	Game string
	// StartScript 是 RIO.INI 的 Scn=；缺省 "autoexec.scn"（引擎自身默认值）。
	StartScript string
	Width       int
	Height      int
	// Bpp 是新表面的色深，来自引擎 INI 第一节的 Bpp=（原生 VM 的 IniInt，
	// 缺省 24）。这里只存解析值；是否支持（16/24/32 等）由 session 层校验。
	Bpp int
	// Vram 是原生 MakePages 要建的窗口尺寸表面数，来自同一节的 Vram=
	// （IniInt，缺省 2，0 按 1 处理）。runtime.Config 目前没有 Vram 字段，
	// 解析出来仅供上层记录，实际仍建 2 个表面。
	Vram int
	// Background 是同一节的 Background=（原生 RunsInBackground 懒读，缺省 0）：
	// 非零时游戏在别窗口在前时继续（声音照常），07E5/07E6 在运行中改写它。
	Background bool
	// SaveFolder 是游戏数据目录里的 save/。
	SaveFolder string
}

var (
	setupVersionRE = regexp.MustCompile(`(?i)v(\d+\.\d+)`)
	setupScnRE     = regexp.MustCompile(`(?i)(?:^|\n)Scn=([^\n]+)`)
)

// ReadGameSetup 读取游戏目录里的 RIO.INI（通过 GameData.LooseFile，因此也兼容旧式
// 引擎 INI），解析版本、起始脚本、窗口尺寸、色深与表面数，并计算存档目录。
//
// 解析细节保持与原生一致：
//   - 文本按 CP932 解码；
//   - 版本是在整个文本里搜索第一个 v<整数>.<整数>，不要求行首（兼容注释里的版本串）；
//   - Scn= 必须位于行首或换行之后，取到行尾后只 Trim 空格/制表/回车；
//   - WindowWidth/WindowHeight 同理，缺省 800x600，只接受十进制正整数；
//   - 起始脚本为空时回落到 autoexec.scn。
//
// SaveFolder 的创建失败会被忽略（原生 Files::CreateDirectories 也只看结果、不抛错），
// 真正写盘时再由存档层报错。
func ReadGameSetup(data *GameData) (GameSetup, error) {
	if data == nil {
		return GameSetup{}, ErrNoEngineVersion
	}
	var ini string
	if path, ok := EngineIni(data.Folder()); ok {
		if raw, err := os.ReadFile(path); err == nil {
			ini = decodeCP932(raw)
		}
	}
	setup := GameSetup{}
	if match := setupVersionRE.FindStringSubmatch(ini); match != nil {
		setup.Version = match[1]
	}
	if setup.Version == "" {
		return GameSetup{}, ErrNoEngineVersion
	}
	if match := setupScnRE.FindStringSubmatch(ini); match != nil {
		setup.StartScript = trimSetup(match[1])
	}
	if setup.StartScript == "" {
		setup.StartScript = "autoexec.scn"
	}
	setup.Game = data.SchemeName()
	setup.Width = setupNumber(ini, "WindowWidth", 800)
	setup.Height = setupNumber(ini, "WindowHeight", 600)
	// Bpp/Vram 不走上面 GameSetup::Number 的全文件正则：原生 VM 是用
	// IniInt("RIO.INI", RioSection(), ...) 懒读的，RioSection 取第一个
	// [...] 节名、只认该节内的键。
	section := rioSection(ini)
	setup.Bpp = setupSectionInt(ini, section, "Bpp", 24)
	setup.Vram = setupSectionInt(ini, section, "Vram", 2)
	setup.Background = setupSectionInt(ini, section, "Background", 0) != 0
	setup.SaveFolder = filepath.Join(data.Folder(), "save")
	_ = os.MkdirAll(setup.SaveFolder, 0o755)
	return setup, nil
}

// FolderName 对应 PlayerFolders.FolderName：Windows 文件名里不允许的字符替换成 '_'。
//
// 非法集合是：" < > | : * ? \ / 以及所有 < 0x20 的控制字节。按字节遍历而非按 rune，
// 因此日文等多字节字符原样保留（与原生逐 char 实现一致）。
func FolderName(game string) string {
	out := []byte(game)
	for i, c := range out {
		if c < 0x20 || c == '"' || c == '<' || c == '>' || c == '|' || c == ':' || c == '*' || c == '?' || c == '\\' || c == '/' {
			out[i] = '_'
		}
	}
	return string(out)
}

// trimSetup 对应原生 SjisTrim 的空白类：空格、制表、回车、纵向制表、换页与
// 全角空格（U+3000）。INI 里键值头尾的这些字符在原生会被去掉。
func trimSetup(text string) string {
	return strings.Trim(text, " \t\r\v\f\u3000")
}

// setupNumber 对应 Number：在行首/换行后找 Key=<十进制>，找不到返回 fallback。
// 正则只匹配数字，因此 "WindowWidth=-1" 不会命中（原生的 (\d+) 也是如此）。
func setupNumber(ini, key string, fallback int) int {
	re := regexp.MustCompile(`(?i)(?:^|\n)` + regexp.QuoteMeta(key) + `=(\d+)`)
	match := re.FindStringSubmatch(ini)
	if match == nil {
		return fallback
	}
	value, err := strconv.Atoi(match[1])
	if err != nil {
		// 原生 std::stoi 在理论上可能抛异常；这里回落到默认值更安全。
		return fallback
	}
	return value
}

// rioSection 对应 ScnVm::RioSection：INI 文本里第一个 [...] 行的节名（去首尾
// 空格），没有节头返回空串。Bpp/Vram 等引擎自身设置都住在这一节。
func rioSection(ini string) string {
	for start := 0; start <= len(ini); {
		end := strings.IndexByte(ini[start:], '\n')
		line := ini[start:]
		next := len(ini) + 1
		if end >= 0 {
			line = ini[start : start+end]
			next = start + end + 1
		}
		start = next
		line = trimSetup(line)
		if len(line) >= 2 && line[0] == '[' && line[len(line)-1] == ']' {
			return line[1 : len(line)-1]
		}
	}
	return ""
}

// setupSectionInt 对应 IniString+IniInt 的组合：在 section 节里找 key= 的
// 第一个匹配，值按“可选符号 + 十进制数字”解析（键存在但没有数字时得 0，
// 与原生一致）；节名为空、或键不存在时返回 fallback。
func setupSectionInt(ini, section, key string, fallback int) int {
	if section == "" {
		return fallback
	}
	current := ""
	haveSection := false
	for start := 0; start <= len(ini); {
		end := strings.IndexByte(ini[start:], '\n')
		line := ini[start:]
		next := len(ini) + 1
		if end >= 0 {
			line = ini[start : start+end]
			next = start + end + 1
		}
		start = next
		line = trimSetup(line)
		if len(line) >= 2 && line[0] == '[' && line[len(line)-1] == ']' {
			current = line[1 : len(line)-1]
			haveSection = true
			continue
		}
		equals := strings.IndexByte(line, '=')
		if equals > 0 && haveSection && EqualFold(current, section) &&
			EqualFold(trimSetup(line[:equals]), key) {
			return setupIniValue(line[equals+1:])
		}
	}
	return fallback
}

// setupIniValue 对应 IniInt 对已取到字符串值的解析：先 Trim，再读可选正负号
// 和连续十进制数字，数字之后的内容不再看，没有数字则为 0。
func setupIniValue(text string) int {
	text = trimSetup(text)
	at := 0
	negative := false
	if at < len(text) && (text[at] == '-' || text[at] == '+') {
		negative = text[at] == '-'
		at++
	}
	number := 0
	for at < len(text) && text[at] >= '0' && text[at] <= '9' {
		number = number*10 + int(text[at]-'0')
		at++
	}
	if negative {
		number = -number
	}
	return number
}

