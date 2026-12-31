// gameresource.go 对应上游 src/gameresource.c / src/gameresource.h：
// 解析 *.gr 资源清单，或在没有 .gr 时扫描游戏目录，得到每种 ALD 数据
// 各卷的文件名、存档文件名以及 .ain/.wai/.bgi 等附属文件。
//
// 与上游的差异只在宿主相关部分：`~` 原本展开为 $HOME，这里由调用方传入
// saveDir（Android 应用的私有存档目录）；目录扫描也不再依赖 chdir(".")，
// 而是显式传入 dir。
//
// 上游默认进程工作目录就是游戏目录，所以 .gr 里的相对路径和 readdir 得到的
// 裸文件名都能直接打开。Kizuna 宿主不会为某个引擎 chdir，因此这里把相对路径
// 按 dir 解析（等价于上游的 cwd）；`~` 开头的存档路径仍展开到 saveDir。
package ald

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/core"
)

// saveMaxNumber 对应 SAVE_MAXNUMBER（savedata.h）：.asd 存档槽数量。
const saveMaxNumber = 26

// GameResource 对应上游 GameResource（gameresource.h）。
// 上游的指针字段在这里是字符串，空字符串表示未设置。
type GameResource struct {
	GRName   string                             // 对应 gr_fname
	GameFile [DRIFileTypeMax][DRIFileMAX]string // 对应 game_fname[][]
	Count    [DRIFileTypeMax]int                // 对应 cnt[]
	SavePath string                             // 对应 save_path
	SaveFile [saveMaxNumber]string              // 对应 save_fname[]
	AIN      string
	WAI      string
	BGI      string
	SACT01   string
	Init     string
	ALK      [10]string
	MsgSkip  string
}

// LoadGameResource 对应 initGameResource。
//
// 先尝试解析 dir 下的 grName；打不开就扫描 dir（上游回退到 opendir(".")，
// 因为上游的 cwd 就是游戏目录）。扫描不到任何剧本卷时返回错误，对应上游
// 返回值 false。
func LoadGameResource(dir, grName, saveDir string) (*GameResource, error) {
	if grName != "" {
		grPath := grName
		if !filepath.IsAbs(grPath) {
			grPath = filepath.Join(dir, grName)
			if entries, err := os.ReadDir(dir); err == nil {
				for _, entry := range entries {
					if !entry.IsDir() && strings.EqualFold(entry.Name(), grName) {
						grPath = filepath.Join(dir, entry.Name())
						break
					}
				}
			}
		}
		if fp, err := os.Open(grPath); err == nil {
			defer fp.Close()
			gr := &GameResource{}
			if err := initGameResourceFromFile(gr, fp, grPath, saveDir, dir); err != nil {
				return nil, err
			}
			return gr, nil
		}
	}

	dirp, err := os.Open(dir)
	if err != nil {
		return nil, fmt.Errorf("gameresource: open %s: %w", dir, err)
	}
	defer dirp.Close()

	gr := &GameResource{}
	if !initGameResourceFromDir(gr, dirp, saveDir) {
		return nil, fmt.Errorf("gameresource: no scenario data found in %s", dir)
	}
	return gr, nil
}

// storeDataName 对应 storeDataName：记录卷文件名并更新该类型的卷数。
func storeDataName(gr *GameResource, typ, no int, src string) {
	if typ < 0 || typ >= DRIFileTypeMax || no < 0 || no >= DRIFileMAX {
		return
	}
	gr.GameFile[typ][no] = src
	if no+1 > gr.Count[typ] {
		gr.Count[typ] = no + 1
	}
}

// storeSaveName 对应 storeSaveName。
//
// 上游把开头的 `~` 展开成 $HOME；Android 上没有有意义的 HOME，改用调用方
// 传入的 saveDir。槽 0 还负责推导 SavePath（存档目录）：去掉最后一个 '/'。
func storeSaveName(gr *GameResource, no int, src, saveDir string) {
	if no < 0 || no >= saveMaxNumber {
		return
	}
	if len(src) > 0 && src[0] == '~' {
		path := saveDir + src[1:]
		gr.SaveFile[no] = path
		// 后续 save_path 推导用的是展开后的路径（上游把 src 指向了 path）。
		src = path
	} else {
		gr.SaveFile[no] = src
	}

	if no == 0 {
		if b := strings.LastIndexByte(src, '/'); b >= 0 {
			gr.SavePath = src[:b]
		} else {
			gr.SavePath = "."
		}
	}
}

// initGameResourceFromDir 对应 initGameResourceFromDir：扫描目录。
//
// 返回值表示是否至少找到一个剧本卷（上游 cnt[DRIFILE_SCO] > 0）。
// 用 File.ReadDir 保持文件系统原始顺序（os.ReadDir 会排序），与上游 readdir
// 的遍历顺序一致，重复文件名的覆盖顺序也就不变。
func initGameResourceFromDir(gr *GameResource, dir *os.File, saveDir string) bool {
	*gr = GameResource{}

	// 上游 cwd 就是 dir；Kizuna 不 chdir，所以把裸文件名解析成完整路径。
	baseDir := dir.Name()
	entries, _ := dir.ReadDir(-1)
	basename := ""
	foundXSleep := false
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		filename := entry.Name()
		full := resolvePath(baseDir, filename)
		length := len(filename)

		switch {
		case strings.EqualFold(filename, "adisk.ald"):
			// adisk.ald 是剧本卷 0 的特殊名字。
			storeDataName(gr, DRIFileSCO, 0, full)
		case strings.EqualFold(filename, "System39.ain"):
			gr.AIN = full
		case strings.EqualFold(filename, "SACTEFAM.KLD"):
			gr.SACT01 = full
		case strings.EqualFold(filename, "System39.ini"):
			gr.Init = full
		case length >= 4 && strings.EqualFold(filename[length-4:], ".wai"):
			gr.WAI = full
		case length >= 4 && strings.EqualFold(filename[length-4:], ".bgi"):
			gr.BGI = full
		case length >= 5 && strings.EqualFold(filename[length-4:], ".alk"):
			idx := 0
			if c := filename[length-5]; c >= '0' && c <= '9' {
				idx = int(c - '0')
			}
			gr.ALK[idx] = full
		case length >= 6 && strings.EqualFold(filename[length-4:], ".ald"):
			// 命名规则：<类型字母><卷字母>.ALD，例如 SA.ALD / GB.ALD。
			dno := int(asciiUpper(filename[length-5])) - 'A'
			if dno < 0 || dno > 'Z'-'A' {
				continue
			}
			switch asciiUpper(filename[length-6]) {
			case 'S':
				storeDataName(gr, DRIFileSCO, dno, full)
				if basename == "" {
					// 存档文件前缀取自第一个剧本卷名去掉最后 5 个字符
					//（卷字母 + ".ALD"）。
					basename = filename[:length-5]
				}
			case 'G':
				storeDataName(gr, DRIFileCG, dno, full)
			case 'W':
				storeDataName(gr, DRIFileWAVE, dno, full)
			case 'M':
				storeDataName(gr, DRIFileMIDI, dno, full)
			case 'D':
				storeDataName(gr, DRIFileDATA, dno, full)
			case 'R':
				storeDataName(gr, DRIFileRSC, dno, full)
			case 'B':
				storeDataName(gr, DRIFileBGM, dno, full)
			}
		case length >= 1 && strings.EqualFold(filename[1:], "sleep.asd"):
			// 目录里已有 asleep.asd 之类的旧存档，只有在给了 saveDir 时才
			// 覆盖它们。
			foundXSleep = true
		}
	}

	if basename != "" && (saveDir != "" || !foundXSleep) {
		sep := ""
		if saveDir != "" {
			sep = "/"
		}
		base := []byte(basename)
		// Android 分支（上游 __ANDROID__）：统一用小写 s[a-z].asd。
		base[len(base)-1] = 's'
		// 旧版 Windows 存档可能用大写 SZ.ASD，Android 必须复用磁盘上的实际文件名。
		existing := existingSaveNames(saveDir, baseDir)
		for i := 0; i < saveMaxNumber; i++ {
			name := fmt.Sprintf("%s%c.asd", base, 'a'+i)
			if found := existing[strings.ToLower(name)]; found != "" {
				name = found
			}
			storeSaveName(gr, i, saveDir+sep+name, saveDir)
		}
		// Emscripten 会额外生成 .msgskip，Android 不需要。
	} else {
		// 没有剧本前缀（或已有旧存档且没给 saveDir）：沿用 asleep.asd 风格的
		// 占位名 a?.asd..z?.asd。
		for i := 0; i < saveMaxNumber; i++ {
			buf := []byte("asleep.asd")
			buf[0] = byte('a' + i)
			storeSaveName(gr, i, string(buf), saveDir)
		}
	}
	return gr.Count[DRIFileSCO] > 0
}

func existingSaveNames(saveDir, gameDir string) map[string]string {
	if saveDir == "" {
		saveDir = gameDir
	}
	entries, _ := os.ReadDir(saveDir)
	names := make(map[string]string)
	for _, entry := range entries {
		folded := strings.ToLower(entry.Name())
		if !entry.IsDir() && strings.HasSuffix(folded, ".asd") &&
			(names[folded] == "" || entry.Name() == folded) {
			names[folded] = entry.Name()
		}
	}
	return names
}

// resolvePath 把上游相对 cwd 的路径解析到 dir 下。
// 空路径、绝对路径以及 dir 为空时原样返回。
func resolvePath(dir, path string) string {
	if path == "" || dir == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}

// isCSpace 对应 C 的 isspace（只按 ASCII 判断，与 C locale 一致）。
func isCSpace(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\v', '\f', '\r':
		return true
	}
	return false
}

// trimRight 对应 trimRight：去掉行尾空白。
func trimRight(s string) string {
	i := len(s)
	for i > 0 && isCSpace(s[i-1]) {
		i--
	}
	return s[:i]
}

// sscanfKeyPath 对应 sscanf(line, "%s %[^\n]", key, path)。
//
// %s 跳过前导空白读到空白；格式串里的空格匹配任意多空白（包括换行）；
// %[^\n] 至少匹配一个非换行字符，否则 path 保持为空。
func sscanfKeyPath(line string) (key, path string) {
	i := 0
	for i < len(line) && isCSpace(line[i]) {
		i++
	}
	start := i
	for i < len(line) && !isCSpace(line[i]) {
		i++
	}
	key = line[start:i]

	for i < len(line) && isCSpace(line[i]) {
		i++
	}
	if i < len(line) && line[i] != '\n' {
		j := i
		for j < len(line) && line[j] != '\n' {
			j++
		}
		path = line[i:j]
	}
	return key, path
}

// keyByteAt 模拟 C 字符串按下标取字节：越界得到 NUL。
// 上游用 key[8] - 'A' 之类判断卷号，键太短时自然是负数并报错。
func keyByteAt(key string, i int) byte {
	if i < 0 || i >= len(key) {
		return 0
	}
	return key[i]
}

// asciiUpper 对应 toupper 的 ASCII 部分。
func asciiUpper(c byte) byte {
	if c >= 'a' && c <= 'z' {
		return c - 'a' + 'A'
	}
	return c
}

// initGameResourceFromFile 对应 initGameResourceFromFile：解析 .gr 文本。
//
// 每行格式为 "<key> <path>"，'#' 开头是注释。key 只比较前缀，例如
// "ScenarioA" 表示剧本卷 A。未知 key 直接报错（上游 SYSERROR 后返回 false）。
func initGameResourceFromFile(gr *GameResource, fp *os.File, grFname, saveDir, dir string) error {
	*gr = GameResource{}

	data, err := io.ReadAll(fp)
	if err != nil {
		return fmt.Errorf("gameresource: read %s: %w", grFname, err)
	}

	linecnt := 0
	rest := data
	for len(rest) > 0 {
		// 模拟 fgets(line, 255)：最多读 254 字节，遇到换行（含换行）即停。
		// 超长行会被切成多段，和上游一样逐段解析。
		n := len(rest)
		if n > 254 {
			n = 254
		}
		if i := bytes.IndexByte(rest[:n], '\n'); i >= 0 {
			n = i + 1
		}
		line := rest[:n]
		rest = rest[n:]
		linecnt++

		if line[0] == '#' {
			continue
		}
		key, path := sscanfKeyPath(string(line))
		if path == "" {
			continue
		}
		path = trimRight(path)
		// 上游 cwd 是游戏目录：相对路径按 dir 解析。Save 行的 `~` 例外，
		// 留给 storeSaveName 展开到 saveDir。
		if !(strings.HasPrefix(key, "Save") && strings.HasPrefix(path, "~")) {
			path = resolvePath(dir, path)
		}

		illegal := fmt.Errorf("gameresource: illegal resource at line(%d) file<%s>", linecnt, grFname)
		switch {
		case strings.HasPrefix(key, "Scenario"):
			dno := int(keyByteAt(key, 8)) - 'A'
			if dno < 0 || dno >= DRIFileMAX {
				return illegal
			}
			storeDataName(gr, DRIFileSCO, dno, path)
		case strings.HasPrefix(key, "Graphics"):
			dno := int(keyByteAt(key, 8)) - 'A'
			if dno < 0 || dno >= DRIFileMAX {
				return illegal
			}
			storeDataName(gr, DRIFileCG, dno, path)
		case strings.HasPrefix(key, "Wave"):
			dno := int(keyByteAt(key, 4)) - 'A'
			if dno < 0 || dno >= DRIFileMAX {
				return illegal
			}
			storeDataName(gr, DRIFileWAVE, dno, path)
		case strings.HasPrefix(key, "Midi"):
			dno := int(keyByteAt(key, 4)) - 'A'
			if dno < 0 || dno >= DRIFileMAX {
				return illegal
			}
			storeDataName(gr, DRIFileMIDI, dno, path)
		case strings.HasPrefix(key, "Data"):
			dno := int(keyByteAt(key, 4)) - 'A'
			if dno < 0 || dno >= DRIFileMAX {
				return illegal
			}
			storeDataName(gr, DRIFileDATA, dno, path)
		case strings.HasPrefix(key, "Resource"):
			dno := int(keyByteAt(key, 8)) - 'A'
			if dno < 0 || dno >= DRIFileMAX {
				return illegal
			}
			storeDataName(gr, DRIFileRSC, dno, path)
		case strings.HasPrefix(key, "BGM"):
			dno := int(keyByteAt(key, 3)) - 'A'
			if dno < 0 || dno >= DRIFileMAX {
				return illegal
			}
			storeDataName(gr, DRIFileBGM, dno, path)
		case strings.HasPrefix(key, "Save"):
			dno := int(keyByteAt(key, 4)) - 'A'
			if dno < 0 || dno >= DRIFileMAX {
				return illegal
			}
			if dno >= saveMaxNumber {
				// 上游 save_fname[SAVE_MAXNUMBER] 在这里会越界写；Go 切片会
				// panic，所以忽略这个槽位并记录。
				core.Logf("gameresource: save slot %d out of range in %s", dno, grFname)
				continue
			}
			storeSaveName(gr, dno, path, saveDir)
		case strings.HasPrefix(key, "Ain"):
			gr.AIN = path
		case strings.HasPrefix(key, "WAIA"):
			gr.WAI = path
		case strings.HasPrefix(key, "BGIA"):
			gr.BGI = path
		case strings.HasPrefix(key, "SACT01"):
			gr.SACT01 = path
		case strings.HasPrefix(key, "Init"):
			gr.Init = path
		case strings.HasPrefix(key, "ALK"):
			dno := int(keyByteAt(key, 4)) - '0'
			if dno < 0 || dno >= 10 {
				return illegal
			}
			gr.ALK[dno] = path
		case strings.HasPrefix(key, "MsgSkip"):
			gr.MsgSkip = path
		default:
			return illegal
		}
	}

	gr.GRName = grFname
	return nil
}

// FindGameDir 在浅层目录中查找剧本卷或自定义资源清单。
func FindGameDir(root string) (string, bool) {
	found := ""
	root = filepath.Clean(root)
	// 深度上限：游戏库根目录下可能有几百 GB 的资源树，System35 的安装
	// 布局最多嵌套两三层（setupdata/gamedata 之类）。无上限遍历在 Android
	// 的 FUSE 共享存储上会把一次扫描拖到分钟级。
	const maxDepth = 4
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if rel, relErr := filepath.Rel(root, path); relErr == nil && rel != "." {
			if strings.Count(rel, string(filepath.Separator)) >= maxDepth {
				return fs.SkipDir
			}
		}
		if ScriptAnchor(path) != "" {
			found = path
			return fs.SkipAll
		}
		return nil
	})
	if found == "" {
		return "", false
	}
	return found, true
}
