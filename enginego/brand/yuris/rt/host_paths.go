package rt

import (
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/brand/yuris/format"
)

// 宿主路径注入（平台注入口），对应参考 yu-engine/src/host_paths.rs。
//
// 手册 `basic/svariable.html` 的四个路径系统变量由**宿主**给值，内核不猜：
// `$_SYSTEM_PATH` / `$_SAVE_PATH` / `$_APPDATA_PATH` / `$_PERSONAL_PATH`
// （`$_PROJECT_PATH` 手册无页，DIV-RT-010，保持 nil）。
//
// # 为什么要端口化
//
// 旧实现直接读 `USERPROFILE`，等于把「Windows 桌面」写死进装配层：
//   - Linux / macOS 没有 `USERPROFILE` ⇒ 注入为空，脚本拼路径的支路失效；
//   - Android 应用的「主目录 / 个人目录」不在环境变量里，必须由宿主按
//     `Context.getFilesDir()` 之类给出；读环境变量只会得到空或 `/`。
//
// 现在分两层：平台默认解析（PlatformHome.Resolve）+ 宿主显式覆盖
// （HostPathOverrides）。有真实文件系统的平台（桌面 / Android）因此都能
// 拿到**可写、可拼接**的路径，游戏侧脚本看到的语义与官方一致。
//
// # 分隔符
//
// 官方是 win32 程序，脚本里的路径拼接以 `\` 为分隔符，但也接受 `/`
// （Windows API 两者等价）。本模块输出**正斜杠**形式（跨平台字符串拼接
// 安全），并补尾斜杠 —— 脚本直接 `+ "filename"` 拼接，少一个斜杠就会拼成
// `savexxx.sd`。

// DocumentsDirName 是「我的文档」在用户主目录下的标准名。
//
// 官方引擎在 Windows 用 `Documents`（实测 `USERPROFILE\Documents`）；
// 其余平台同名即可，脚本只把它当路径前缀拼接，不参与格式判定。
const DocumentsDirName = "Documents"

// HostPathOverrides 是宿主要覆盖的路径系统变量（未给的项走平台默认）。
type HostPathOverrides struct {
	// SystemPath 是 `$_SYSTEM_PATH`（游戏起動パス；默认 = 存档根的父目录）。
	SystemPath string
	HasSystem  bool
	// AppDataPath 是 `$_APPDATA_PATH`（用户主目录；默认见 PlatformHome）。
	AppDataPath string
	HasAppData  bool
	// PersonalPath 是 `$_PERSONAL_PATH`（マイドキュメント；默认 = 主目录下 Documents）。
	PersonalPath string
	HasPersonal  bool
	// ProjectPath 是 `$_PROJECT_PATH`（手册无页；默认 nil，不猜）。
	ProjectPath    []byte
	HasProjectPath bool
}

// PlatformHome 是平台默认主目录。
//
// 只读环境变量，不探测文件系统；拿不到就是 nil（由调用方决定挂号，
// 不内置兜底目录 —— 那会把「谁都没给」伪装成「有一个可用目录」）。
type PlatformHome struct {
	Home      string
	HasHome   bool
	Documents string
	HasDocs   bool
}

// ResolvePlatformHome 从当前进程环境解析主目录与文档目录。
func ResolvePlatformHome() PlatformHome {
	home, ok := homeDir()
	if !ok {
		return PlatformHome{}
	}
	return PlatformHome{
		Home:      home,
		HasHome:   true,
		Documents: filepath.Join(home, DocumentsDirName),
		HasDocs:   true,
	}
}

// ExplicitPlatformHome 显式给值（宿主已知自己的目录时用，例如 Android
// 的 app 私有目录）。
func ExplicitPlatformHome(home string) PlatformHome {
	return PlatformHome{
		Home:      home,
		HasHome:   true,
		Documents: filepath.Join(home, DocumentsDirName),
		HasDocs:   true,
	}
}

// homeDir 返回用户主目录（平台变量优先顺序）。
//
// Windows：USERPROFILE 优先，其次 HOMEDRIVE+HOMEPATH（受限服务账户只有后者）。
// 其它平台：HOME。空值/纯空白视为未设置。
func homeDir() (string, bool) {
	if value, ok := nonEmptyEnv("USERPROFILE"); ok {
		return value, true
	}
	drive, driveOK := nonEmptyEnv("HOMEDRIVE")
	path, pathOK := nonEmptyEnv("HOMEPATH")
	if driveOK && pathOK {
		return drive + path, true
	}
	if value, ok := nonEmptyEnv("HOME"); ok {
		return value, true
	}
	return "", false
}

func nonEmptyEnv(name string) (string, bool) {
	value, ok := os.LookupEnv(name)
	if !ok {
		return "", false
	}
	if strings.TrimSpace(value) == "" {
		return "", false
	}
	return value, true
}

// scriptDir returns the code-page bytes exposed to the script, always with a
// trailing slash so that scripts can append a bare file name.
func scriptDir(path string, codec format.Codec) []byte {
	text := strings.ReplaceAll(path, "\\", "/")
	if !strings.HasSuffix(text, "/") {
		text += "/"
	}
	return hostPathBytes(text, codec)
}

// projectScriptPath is for prefix comparison only. The disk root must never
// be replaced by this round-trip projection, which may contain '?' bytes.
func projectScriptPath(path string, codec format.Codec) string {
	return codec.Decode(hostPathBytes(strings.ReplaceAll(path, "\\", "/"), codec))
}

func hostPathBytes(text string, codec format.Codec) []byte {
	// The ASCII case is common on Android and needs no reverse code-page table.
	for _, ch := range text {
		if ch >= 0x80 {
			var adjusted strings.Builder
			adjusted.Grow(len(text))
			for _, c := range text {
				if !codec.CanEncode(c) {
					c = '?'
				}
				adjusted.WriteRune(c)
			}
			encoded, _ := codec.Encode(adjusted.String())
			return encoded // each character was checked against the same codec
		}
	}
	return []byte(text)
}

// ResolveHostPaths uses the default Windows code page used by the engine.
func ResolveHostPaths(saveRoot string, overrides HostPathOverrides, platform PlatformHome) HostPaths {
	return ResolveHostPathsWithCodec(saveRoot, overrides, platform, format.CodecCp932)
}

// ResolveHostPathsWithCodec projects paths into the project's name codec,
// but retains their Unicode roots for actual filesystem access.
func ResolveHostPathsWithCodec(saveRoot string, overrides HostPathOverrides, platform PlatformHome, codec format.Codec) HostPaths {
	systemRoot := saveRoot
	if overrides.HasSystem {
		systemRoot = overrides.SystemPath
	} else if parent := filepath.Dir(saveRoot); parent != "" && parent != "." && parent != saveRoot {
		// 存档根没有父目录（"save" 这类相对单段路径）时退回存档根本身，
		// 而不是 "."：脚本把 `$_SYSTEM_PATH` 当游戏目录用，"." 会指到进程
		// 工作目录，与官方语义完全不符。
		systemRoot = parent
	}

	appdata := ""
	hasAppData := false
	if overrides.HasAppData {
		appdata, hasAppData = overrides.AppDataPath, true
	} else if platform.HasHome {
		appdata, hasAppData = platform.Home, true
	}

	personal := ""
	hasPersonal := false
	if overrides.HasPersonal {
		personal, hasPersonal = overrides.PersonalPath, true
	} else if platform.HasDocs {
		personal, hasPersonal = platform.Documents, true
	}

	paths := HostPaths{
		SystemPath: scriptDir(systemRoot, codec), systemRoot: systemRoot,
		SavePath: scriptDir(saveRoot, codec), saveRoot: saveRoot,
	}
	if hasAppData {
		paths.AppDataPath, paths.appDataRoot = scriptDir(appdata, codec), appdata
	}
	if hasPersonal {
		paths.PersonalPath, paths.personalRoot = scriptDir(personal, codec), personal
	}
	if overrides.HasProjectPath {
		paths.ProjectPath = append([]byte(nil), overrides.ProjectPath...)
	}
	return paths
}

// ResolveHostPathsDefault 是「没有任何覆盖、用当前进程环境」的便捷形态
// （真实运行宿主启动时调用一次）。
func ResolveHostPathsDefault(saveRoot string) HostPaths {
	return ResolveHostPaths(saveRoot, HostPathOverrides{}, ResolvePlatformHome())
}
