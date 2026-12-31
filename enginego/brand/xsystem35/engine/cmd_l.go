// L 系列命令：cmdl.c 的忠实移植。
//
// 对应上游 src/cmdl.c：存档/资源加载（LD/LP/LT/LE/LL/LHG）、按文件名加载 CG
// （LC）与 X 命令族的文件接口（LXG/LXO/LXC/LXL/LXS/LXP/LXR/LXW/LXX/LXWT/
// LXWS/LXWE/LXWH/LXWHH/LXF）。LX 命令里除 LXX 的时间戳外在上游本身就是
// TRACE_UNIMPLEMENTED 的空实现，但参数必须按原顺序读完，否则剧本游标会错位。
//
// 与其它文件的边界：
//   - 存档读写来自 savedata.go（saveLoadAll/saveLoadPartial/saveVarsToFile/
//     loadVarsFromFile/saveStrsToFile/loadStrsFromFile）；
//   - 存档文件名直接读 Engine.Files.SaveFile，对应上游 save_get_file；
//   - LL 从 ALD 的 DRIFILE_DATA 页取数据，与 scenario.go 取 DRIFILE_SCO 同路；
//   - LC 的 CG 缓存/调色板/显示在 cg.go；cg.c 里“按文件名加载并显示”的
//     那一段（cg_load_with_filename）在上游只被 LC 使用，因此放在本文件。
//
// TRACE 只是调试日志，省略；TRACE_UNIMPLEMENTED 保留为 logInfo，因为它标记
// 的是上游自己也没有实现的命令分支，运行时能看出脚本用了什么。
package engine

import (
	"io"
	"os"
	"strings"
	"time"

	"kizuna/enginego/brand/xsystem35/ald"
	"kizuna/enginego/brand/xsystem35/gfx"
)

// lhgLastRegistered 对应 commandLHG 里的 static last_registered：
// 记住最近一次“注册”的编号，使紧接着的 LHG3 查询返回 1，避免
// Diabolique 报“HDD 满了或没插 CD”。Atlach-Nacha 依赖查询返回 0，
// 所以不能无条件返回 1。
var lhgLastRegistered = -1

// lTimeFields 把文件时间拆成上游 localtime 的字段顺序：
// {年, 月(1-12), 日, 时, 分, 秒, 星期(0=周日)}。
// go 的 time.Time 已经是本地时区（time.Unix 返回 Local），与 C 的 localtime 一致。
func lTimeFields(t time.Time) [7]VMVar {
	return [7]VMVar{
		VMVar(t.Year()), VMVar(int(t.Month())), VMVar(t.Day()),
		VMVar(t.Hour()), VMVar(t.Minute()), VMVar(t.Second()),
		VMVar(int(t.Weekday())),
	}
}

// lCaliVarSlice 等价于 getCaliVariable，但返回“从该变量到所在页末尾”的切片。
// 上游在这几个命令里把 vmvar_t* 当数组写（LT 6 个、LXX 7 个、LL num 个）；
// Go 的 *VMVar 不能下标，所以保留 VarRef，用 vSliceSize 夹到页内再交给
// helpers.go 的 varSlice。越界写在上游是未定义行为，这里最多写到页尾。
func (e *Engine) lCaliVarSlice() []VMVar {
	var ref VarRef
	v := e.getVar(e.slGetc(), &ref)
	if e.slGetc() != opEnd {
		e.fatal("Invalid variable expression")
	}
	return varSlice(v, e.vSliceSize(&ref))
}

// commandLD 对应 cmdl.c 的 commandLD：读取完整存档。
// 返回码写进系统变量 0；num<=0 时是 SAVE_LOADERR(255)。
func (e *Engine) commandLD() {
	num := e.getCaliValue()

	if num <= 0 {
		e.SysVar[0] = 255
	} else {
		e.SysVar[0] = VMVar(e.saveLoadAll(num - 1))
	}
}

// commandLP 对应 cmdl.c 的 commandLP：只读取存档里的数值变量区。
// 参数顺序：槽位号、目标数组引用、个数。
func (e *Engine) commandLP() {
	var point VarRef
	num := e.getCaliValue()
	e.getCaliArray(&point)
	cnt := e.getCaliValue()

	if num <= 0 {
		e.SysVar[0] = 255
	} else {
		e.SysVar[0] = VMVar(e.saveLoadPartial(num-1, &point, cnt))
	}
}

// commandLT 对应 cmdl.c 的 commandLT：把存档文件时间戳写进 6 个变量。
// 槽位非法或文件不存在时清零并置 SAVE_LOADERR。
func (e *Engine) commandLT() {
	num := e.getCaliValue()
	vars := e.lCaliVarSlice()

	// 上游在两处失败分支里重复清零 var[0..5]。
	clearVars := func() {
		for i := 0; i < 6 && i < len(vars); i++ {
			vars[i] = 0
		}
	}

	if num <= 0 || num > saveMaxNumber || num-1 >= len(e.Files.SaveFile) {
		clearVars()
		e.SysVar[0] = 255
		return
	}

	info, err := os.Stat(e.Files.SaveFile[num-1])
	if err != nil {
		// 对应上游的 stat 失败分支（文件不存在）。
		clearVars()
		e.SysVar[0] = 255
		return
	}

	fields := lTimeFields(info.ModTime())
	for i := 0; i < 6 && i < len(vars); i++ {
		vars[i] = fields[i]
	}
	e.SysVar[0] = 0
}

// lReadPath 对应 fc_open('r') 的路径解析（复用 filecheck.go 的 fcSearch）：
// 先存档目录，再当前目录；都找不到时返回原名，让读取函数自己报错。
func (e *Engine) lReadPath(fname string) string {
	if p := fcSearch(fname, e.SavePath); p != "" {
		return p
	}
	if p := fcSearch(fname, e.GameDir); p != "" {
		return p
	}
	return fname
}

// commandLE 对应 cmdl.c 的 commandLE：从外部文件加载变量/字符串。
//
// type=0 时目标是一个数组引用；type=1 时目标从字符串变量号开始。
// 上游为了兼容旧版 QE（它不把反斜杠转成斜杠）会先用原名试一次，
// 失败后再用把 '\' 换成 '/' 的名字重试，这里保留同样的回退顺序。
func (e *Engine) commandLE(terminator byte) {
	typ := int(e.slGetc())
	filename := e.slGetString(terminator)
	fnameUTF8 := e.toUTF8(filename)
	fallbackFname := ""
	if strings.ContainsRune(fnameUTF8, '\\') {
		fallbackFname = fnameUTF8
		fnameUTF8 = strings.ReplaceAll(fnameUTF8, "\\", "/")
	}
	readPath := e.lReadPath(fnameUTF8)

	switch typ {
	case 0:
		var vref VarRef
		e.getCaliArray(&vref)
		cnt := e.getCaliValue()
		e.SysVar[0] = VMVar(e.loadVarsFromFile(readPath, &vref, cnt))
		// 与旧版 xsystem35 的 QE 生成的路径兼容：先原样，再换斜杠。
		if e.SysVar[0] == 255 && fallbackFname != "" {
			e.SysVar[0] = VMVar(e.loadVarsFromFile(e.lReadPath(fallbackFname), &vref, cnt))
		}
	case 1:
		varNo := e.getCaliValue()
		cnt := e.getCaliValue()
		e.SysVar[0] = VMVar(e.loadStrsFromFile(readPath, varNo, cnt))
		if e.SysVar[0] == 255 && fallbackFname != "" {
			e.SysVar[0] = VMVar(e.loadStrsFromFile(e.lReadPath(fallbackFname), varNo, cnt))
		}
	default:
		e.getCaliValue()
		e.getCaliValue()
		e.logWarning("Unknown LE command %d", typ)
	}
}

// commandLL 对应 cmdl.c 的 commandLL：从 ALD 的 DATA 页读一段 16 位数据到变量数组。
//
// type=0 (T2) 是实际使用的形式；type=1 在上游就是未实现（只读参数并置 255）。
// 数据不足时上游只告警并按实际大小截断，不报错。
func (e *Engine) commandLL() {
	typ := int(e.slGetc())
	linkNo := e.getCaliValue()

	data, err := e.DRI.Get(ald.DRIFileDATA, linkNo-1)
	if err != nil || data == nil {
		// 上游在取不到数据时仍然读掉两个参数，保持游标一致。
		e.getCaliValue()
		e.getCaliValue()
		e.SysVar[0] = 255
		return
	}
	defer data.Release()

	switch typ {
	case 0: // T2
		vars := e.lCaliVarSlice()
		num := e.getCaliValue()

		if len(data.Bytes) < num*2 {
			e.logWarning("data shortage (link_no = %d, requested %d, loaded %d)",
				linkNo, num, len(data.Bytes)/2)
			num = len(data.Bytes) / 2
		}
		if vars == nil {
			e.logWarning("LL: destination variable is NULL")
		}
		if num > len(vars) {
			// 上游会越过变量页继续写（未定义行为）；这里停在页尾。
			num = len(vars)
		}
		for i := 0; i < num; i++ {
			// 上游是 SDL_Swap16LE：小端机上就是原值，这里显式按小端读。
			vars[i] = le16(data.Bytes, i*2)
		}
	case 1:
		e.getCaliValue()
		e.getCaliValue()
		e.logInfo("LL1 not yet implemented")
		e.SysVar[0] = 255
		return // 对应上游 goto out（跳过 sysVar[0]=0）
	default:
		e.logWarning("Unknown LL command %d", typ)
		return // 对应上游 goto out
	}

	e.SysVar[0] = 0
}

// commandLHD 对应 cmdl.c 的 commandLHD：CD 数据注册到 HDD。
// X 版把所有数据都放在 HDD 上，因此不支持，只读参数并返回 255。
func (e *Engine) commandLHD() {
	e.slGetc()
	e.getCaliValue()
	e.SysVar[0] = 255
}

// commandLHG 对应 cmdl.c 的 commandLHG：CD 数据的注册/注销/查询。
func (e *Engine) commandLHG() {
	p1 := int(e.slGetc())
	no := e.getCaliValue()

	switch p1 {
	case 1: // register
		lhgLastRegistered = no
	case 2: // unregister
		lhgLastRegistered = -1
	case 3: // query
		if no == lhgLastRegistered {
			e.SysVar[0] = 1
		} else {
			e.SysVar[0] = 0
		}
	}
}

// commandLHM 对应 cmdl.c 的 commandLHM：同 LHD，不支持。
func (e *Engine) commandLHM() {
	e.slGetc()
	e.getCaliValue()
	e.SysVar[0] = 255
}

// commandLHS 对应 cmdl.c 的 commandLHS：同 LHD，不支持。
func (e *Engine) commandLHS() {
	e.slGetc()
	e.getCaliValue()
	e.SysVar[0] = 255
}

// commandLHW 对应 cmdl.c 的 commandLHW：同 LHD，不支持。
func (e *Engine) commandLHW() {
	e.slGetc()
	e.getCaliValue()
	e.SysVar[0] = 255
}

// commandLC 对应 cmdl.c 的 commandLC：按文件名加载 CG。
// 文件名是剧本编码的原始字节，先转成 UTF-8 再交给 cgLoadWithFilename。
func (e *Engine) commandLC(terminator byte) {
	x := e.getCaliValue()
	y := e.getCaliValue()
	filename := e.slGetString(terminator)

	e.SysVar[0] = VMVar(e.cgLoadWithFilename(e.toUTF8(filename), x, y))
}

// cgLoadWithFilename 对应 cg.c 的 cg_load_with_filename：从外部文件（不是 ALD）
// 加载并显示 CG。cg.go 已经移植了缓存、调色板和显示策略，这里只补上游这段
// “按文件名读文件”的流程。
//
// 上游只处理 BMP8/BMP24/JPEG 三种格式：其它格式即使 check_cgformat 能认出来，
// 也会在 switch 的 default 直接返回（且不清理显示位置）。这里保留同样的分支。
func (e *Engine) cgLoadWithFilename(fnameUTF8 string, x, y int) int {
	// 上游用 fc_open('r')：先搜存档目录，再搜当前目录（filecheck.go）。
	fp := e.fcOpen(fnameUTF8, 'r')
	if fp == nil {
		return saveLoadErr // SAVE_LOADERR
	}
	data, readErr := io.ReadAll(fp)
	_ = fp.Close()
	if len(data) == 0 {
		return saveLoadErr
	}
	status := saveLoadOK
	if readErr != nil {
		// 上游 fread 不足时返回 SAVE_LOADSHORTAGE，但已读到的数据仍继续处理。
		status = saveLoadShortage
	}

	e.cgSetDisplayLocation(x, y, cgOffsetAbsoluteGC)

	typ := e.checkCGFormat(data)
	var cg *gfx.CG
	switch typ {
	case gfx.CGBMP8, gfx.CGBMP24, gfx.CGJPEG:
		cg = e.cgExtract(typ, data)
	}
	if cg == nil {
		return status
	}

	// 8bpp 时按 cg_fflg 的位加载/应用调色板（与 cg_load 相同的位含义）。
	if cg.Depth == 8 {
		if e.cg.fflg&0x04 != 0 && len(cg.Pal) >= 246 {
			e.AGS.SetPalettes(cg.Pal[10:], 10, 236)
		}
		if e.cg.fflg&0x02 != 0 {
			e.AGS.SetPaletteToSystem(0, 256)
		}
	}

	if e.cg.fflg&0x01 != 0 {
		px, py := e.cgSetDisplayLoc(cg)
		e.cgDisplay(cg, px, py, -1, false)
		e.cgClearDisplayLoc()
	}

	cg.Free()
	return status
}

// commandLXG 对应 cmdl.c 的 commandLXG：选择文件。
// 上游未实现；宿主文件对话框由 Kizuna 的 session 提供，这里只读参数。
func (e *Engine) commandLXG(terminator byte) {
	fileName := e.getCaliValue()
	title := e.slGetString(terminator)
	filter := e.slGetString(terminator)

	e.logInfo("LXG unimplemented: %d,%s,%s", fileName, title, filter)
}

// commandLXO 对应 cmdl.c 的 commandLXO：创建/打开文件（上游未实现）。
func (e *Engine) commandLXO() {
	num := e.getCaliValue()
	fileName := e.getCaliValue()
	howToCreate := e.getCaliValue()

	e.SysVar[0] = 255
	e.logInfo("LXO unimplemented: %d,%d,%d", num, fileName, howToCreate)
}

// commandLXC 对应 cmdl.c 的 commandLXC：关闭文件（上游未实现）。
func (e *Engine) commandLXC() {
	num := e.getCaliValue()

	e.logInfo("LXC unimplemented: %d", num)
}

// commandLXL 对应 cmdl.c 的 commandLXL：CG 文件加载（上游未实现）。
func (e *Engine) commandLXL() {
	x := e.getCaliValue()
	y := e.getCaliValue()
	fileName := e.getCaliValue()

	e.logInfo("LXL unimplemented: %d,%d,%d", x, y, fileName)
}

// commandLXS 对应 cmdl.c 的 commandLXS：取文件大小到 hi/lo 两个变量。
func (e *Engine) commandLXS() {
	num := e.getCaliValue()
	hi := e.getCaliVariable()
	lo := e.getCaliVariable()

	hiVal, loVal := 0, 0
	if hi != nil {
		hiVal = int(*hi)
	}
	if lo != nil {
		loVal = int(*lo)
	}
	e.logInfo("LXS unimplemented: %d,%d,%d", num, hiVal, loVal)
}

// commandLXP 对应 cmdl.c 的 commandLXP：设置文件指针（上游未实现）。
func (e *Engine) commandLXP() {
	num := e.getCaliValue()
	hi := e.getCaliValue()
	lo := e.getCaliValue()

	e.logInfo("LXP unimplemented: %d,%d,%d", num, hi, lo)
}

// commandLXR 对应 cmdl.c 的 commandLXR：从文件读数据（上游未实现）。
func (e *Engine) commandLXR() {
	num := e.getCaliValue()
	varp := e.getCaliVariable()
	size := e.getCaliValue()

	val := 0
	if varp != nil {
		val = int(*varp)
	}
	e.logInfo("LXR unimplemented: %d,%d,%d", num, val, size)
}

// commandLXW 对应 cmdl.c 的 commandLXW：向文件写数据（上游未实现）。
func (e *Engine) commandLXW() {
	num := e.getCaliValue()
	varp := e.getCaliVariable()
	size := e.getCaliValue()

	val := 0
	if varp != nil {
		val = int(*varp)
	}
	e.logInfo("LXW unimplemented: %d,%d,%d", num, val, size)
}

// commandLXX 对应 cmdl.c 的 commandLXX：取文件时间戳到 var[0..6]。
// 只有 type=5（存档）在上游有实现；其它资源类型直接返回，不改系统变量。
func (e *Engine) commandLXX() {
	typ := e.getCaliValue()
	num := e.getCaliValue()
	vars := e.lCaliVarSlice()

	switch typ {
	case 5: // save data
		if num <= 0 || num > saveMaxNumber || num-1 >= len(e.Files.SaveFile) {
			e.SysVar[0] = 255
			break
		}
		info, err := os.Stat(e.Files.SaveFile[num-1])
		if err != nil {
			e.SysVar[0] = 255
			break
		}
		fields := lTimeFields(info.ModTime())
		for i := 0; i < 7 && i < len(vars); i++ {
			vars[i] = fields[i]
		}
		e.SysVar[0] = 0

	default:
		// 0=scenario 1=CG 2=wave 3=MIDI 4=data 6=resource：上游都只打印
		// TRACE_UNIMPLEMENTED 就返回，不碰系统变量。
		val := 0
		if len(vars) > 0 {
			val = int(vars[0])
		}
		e.logInfo("LXX unimplemented: %d,%d,%d", typ, num, val)
		return
	}
}

// commandLXWT 对应 cmdsmall 0x4d：文本框写入文字（上游未实现）。
func (e *Engine) commandLXWT() {
	eNum := e.getCaliValue()
	sText := e.slGetString(0)

	e.logInfo("LXWT unimplemented: %d,%s", eNum, sText)
}

// commandLXWS 对应 cmdsmall 0x4e：文本框设置文字号（上游未实现）。
func (e *Engine) commandLXWS() {
	eNum := e.getCaliValue()
	eTextNum := e.getCaliValue()

	e.logInfo("LXWS unimplemented: %d,%d", eNum, eTextNum)
}

// commandLXWE 对应 cmdsmall 0x4f：文本框设置类型（上游未实现）。
func (e *Engine) commandLXWE() {
	eNum := e.getCaliValue()
	eType := e.getCaliValue()

	e.logInfo("LXWE unimplemented: %d,%d", eNum, eType)
}

// commandLXWH 对应 cmdsmall 0x50：文本框显示/隐藏（上游未实现）。
// 注意 nFlg 是原始字节，不是 cali 表达式。
func (e *Engine) commandLXWH() {
	eFile := e.getCaliValue()
	nFlg := int(e.slGetc())
	eNum := e.getCaliValue()

	e.logInfo("LXWH unimplemented: %d,%d,%d", eFile, nFlg, eNum)
}

// commandLXWHH 对应 cmdsmall 0x51：同 LXWH（上游未实现）。
func (e *Engine) commandLXWHH() {
	eFile := e.getCaliValue()
	nFlg := int(e.slGetc())
	eNum := e.getCaliValue()

	e.logInfo("LXWHH unimplemented: %d,%d,%d", eFile, nFlg, eNum)
}

// commandLXF 对应 cmdsmall 0x56：选择文件夹（上游未实现）。
func (e *Engine) commandLXF() {
	fileName := e.getCaliValue()
	title := e.slGetString(0)
	folder := e.slGetString(0)

	e.logInfo("LXF unimplemented: %d,%s,%s", fileName, title, folder)
}
