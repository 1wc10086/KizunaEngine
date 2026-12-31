package runtime

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"kizuna/enginego/core"
)

// 本文件补上 ONScripter.cpp 的启动选项与 onscripter_main.cpp 的
// `ons_args` 文件解析。宿主没有命令行，但很多游戏自带 ons_args
// （编码、字体、密钥 EXE 等），不读会改变原版行为。

// SetFontFile 对应 setFontFile。
func (e *Engine) SetFontFile(filename string) { e.DefaultFont = filename }

// SetRegistryFile 对应 setRegistryFile。
func (e *Engine) SetRegistryFile(filename string) { e.RegistryFile = filename }

// SetDLLFile 对应 setDLLFile。
func (e *Engine) SetDLLFile(filename string) { e.DllFile = filename }

// SetSaveDir 对应 setSaveDir。
func (e *Engine) SetSaveDir(path string) {
	e.SaveDir = path
	e.Script.SetSaveDir(path)
}

// SetFullscreenMode 对应 setFullscreenMode；2 表示拉伸。
func (e *Engine) SetFullscreenMode(mode int) {
	e.FullscreenMode = mode >= 1
	e.StretchMode = mode == 2
}

// SetWindowMode 对应 setWindowMode。
func (e *Engine) SetWindowMode() { e.WindowMode = true }

// SetWindowWidth 对应 setWindowWidth。
func (e *Engine) SetWindowWidth(width int) { e.ForceWindowWidth = width }

// SetWindowHeight 对应 setWindowHeight。
func (e *Engine) SetWindowHeight(height int) { e.ForceWindowHeight = height }

// SetSharpness 对应 setSharpness（GLES 专用，这里只记录）。
func (e *Engine) SetSharpness(sharpness float32) {
	if sharpness < 0 {
		sharpness = 0
	}
	if sharpness > 1 {
		sharpness = 1
	}
	e.Sharpness = sharpness
}

// SetVsyncOff 对应 setVsyncOff。
func (e *Engine) SetVsyncOff() { e.Vsync = false }

// SetVideoOff 对应 setVideoOff：影片命令直接跳过。
func (e *Engine) SetVideoOff() { e.Video = false }

// SetFontCache 对应 setFontCache（宿主不加载 TTF，忽略）。
func (e *Engine) SetFontCache() { e.CacheFont = true }

// EnableButtonShortCut 对应 enableButtonShortCut。
func (e *Engine) EnableButtonShortCut() { e.ForceButtonShortcutFlag = true }

// EnableWheelDownAdvance 对应 enableWheelDownAdvance。
func (e *Engine) EnableWheelDownAdvance() { e.EnableWheeldownAdvanceFlag = true }

// DisableRescale 对应 disableRescale。
func (e *Engine) DisableRescale() { e.DisableRescaleFlag = true }

// EnableRenderFontOutline 对应 renderFontOutline。
// 名字与字段 RenderFontOutline 区分开：Go 里方法与字段不能同名。
func (e *Engine) EnableRenderFontOutline() { e.RenderFontOutline = true }

// EnableEdit 对应 enableEdit。
func (e *Engine) EnableEdit() { e.EditFlag = true }

// SetKeyEXE 对应 setKeyEXE。
func (e *Engine) SetKeyEXE(filename string) { e.KeyExeFile = filename }

// EnableCDAudio 对应 enableCDAudio。
func (e *Engine) EnableCDAudio() { e.CdaudioFlag = true }

// SetCDNumber 对应 setCDNumber。
func (e *Engine) SetCDNumber(drive int) { e.CdromDriveNumber = drive }

// SetDebugLevel 对应 setDebugLevel。
func (e *Engine) SetDebugLevel(level int) { e.DebugLevel = level }

// SetEncoding 设置剧本编码（0=SJIS 1=GBK 2=UTF-8）。
func (e *Engine) SetEncoding(coding int) {
	e.Script.CodingOverride = coding
}

// ApplyArgsFile 读取游戏目录下的 ons_args 并应用。
//
// 原版在 main() 里先应用命令行、再应用 ons_args；宿主没有命令行，
// 所以只应用文件里的选项（有就生效，没有就用自动检测）。
func (e *Engine) ApplyArgsFile() {
	path := filepath.Join(e.ArchivePath, "ons_args")
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	e.ParseOptions(strings.Fields(string(data)))
	core.Logf("onscripter: applied %s", path)
}

// ParseOptions 解析与原版相同的选项集合。
func (e *Engine) ParseOptions(args []string) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			continue
		}
		name := strings.TrimLeft(arg, "-")
		next := func() string {
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch {
		case name == "f" || name == "font":
			e.SetFontFile(next())
		case name == "r" || name == "root":
			// 游戏目录已经由宿主指定，忽略 root（与原版 --root 等价）。
			next()
		case name == "save-dir":
			if dir := next(); dir != "" {
				e.SetSaveDir(dir)
			}
		case name == "debug:1":
			e.SetDebugLevel(1)
		case name == "enc:sjis":
			e.SetEncoding(CodingSJIS)
		case name == "enc:gbk":
			e.SetEncoding(CodingGBK)
		case name == "enc:utf8":
			e.SetEncoding(CodingUTF8)
		case name == "window":
			e.SetWindowMode()
		case name == "width":
			e.SetWindowWidth(atoiSafe(next()))
		case name == "height":
			e.SetWindowHeight(atoiSafe(next()))
		case name == "fullscreen":
			e.SetFullscreenMode(1)
		case name == "fullscreen2":
			e.SetFullscreenMode(2)
		case name == "sharpness":
			if v, err := strconv.ParseFloat(next(), 32); err == nil {
				e.SetSharpness(float32(v))
			}
		case name == "no-video":
			e.SetVideoOff()
		case name == "no-vsync":
			e.SetVsyncOff()
		case name == "cdaudio":
			e.EnableCDAudio()
		case name == "cdnumber":
			e.SetCDNumber(atoiSafe(next()))
		case name == "registry":
			e.SetRegistryFile(next())
		case name == "dll":
			e.SetDLLFile(next())
		case name == "force-button-shortcut":
			e.EnableButtonShortCut()
		case name == "enable-wheeldown-advance":
			e.EnableWheelDownAdvance()
		case name == "disable-rescale":
			e.DisableRescale()
		case name == "render-font-outline":
			e.EnableRenderFontOutline()
		case name == "edit":
			e.EnableEdit()
		case name == "key-exe":
			e.SetKeyEXE(next())
		case name == "fontcache":
			e.SetFontCache()
		default:
			core.Logf("onscripter: unknown option %s", arg)
		}
	}
}

func atoiSafe(s string) int {
	v, _ := strconv.Atoi(strings.TrimSpace(s))
	return v
}

// RemoveEvent 对应 removeEvent：从内部事件队列里删掉指定类型的事件。
// SDL 的事件队列在这里就是 Bridge.EventQueue。
func (e *Engine) RemoveEvent(kind HostEventKind) {
	if len(e.Bridge.EventQueue) == 0 {
		return
	}
	out := e.Bridge.EventQueue[:0]
	for _, ev := range e.Bridge.EventQueue {
		if ev.Kind != kind {
			out = append(out, ev)
		}
	}
	e.Bridge.EventQueue = out
}

// RemoveBGMFadeEvent 对应 removeBGMFadeEvent。
// 淡入淡出在移植版里是同步循环（WaitTimerFrame），没有独立的定时器事件可删。
func (e *Engine) RemoveBGMFadeEvent() {}
