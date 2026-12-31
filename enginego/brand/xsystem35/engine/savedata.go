// 存档：savedata.c 的忠实移植。
//
// .asd 是 System3.8/3.9 的原生存档格式，布局是硬契约：
//
//	offset 0:    asd_baseHdr（4096 字节，见下）
//	stackinfo:   asd_stackHdr{size} + 序列化调用栈
//	varStr:      asd_strVarHdr{size,count,maxlen,rsv} + NUL 结尾字符串序列
//	varSys[p]:   asd_varPageHdr{size,pageNo,rsv,rsv} + uint16 数组（p 有数据时）
//	末尾:        0xff * 256 + "XS35"（非旧格式），或 "INFS" 栈信息（System3.8）
//
// asd_baseHdr 的全部字段偏移被原版存档共享，不能重排；下面按字节偏移显式
// 读写，而不是靠 Go 结构体内存布局。
package engine

import (
	"os"
)

// 存档状态码（savedata.h）。
const (
	saveSaveErr      = 255
	saveLoadErr      = 255
	saveLoadShortage = 254
	saveOtherErr     = 201
	saveLoadOK       = 0
	saveSaveOK1      = 1
	saveSaveOK0      = 0
)

// saveDataVersion 对应 SAVE_DATAVERSION。
const saveDataVersion = 0x350200

// asdBaseHdrSize 是 C 结构体 asd_baseHdr 的 sizeof（见文件头推导）。
const asdBaseHdrSize = 4096

// saveSignature 对应 save_signature[]，按 SaveFormat 下标排列。
var saveSignature = [3]string{
	"System3.5 SavaData(c)ALICE-SOFT",
	"System3.5 SaveData(c)ALICE-SOFT",
	"System3.8 SaveData(c)ALICE-SOFT",
}

// saveFormat 是当前存档格式，默认 System3.8（与上游一致）。
var saveFormat = SaveFormatSys38

// saveSetFormat 对应 save_setFormat。
func saveSetFormat(name string) bool {
	switch name {
	case "xsystem35":
		saveFormat = SaveFormatXsys35
	case "system36":
		saveFormat = SaveFormatSys36
	case "system38", "system39":
		saveFormat = SaveFormatSys38
	default:
		return false
	}
	return true
}

// baseHdr 是 asd_baseHdr 的 Go 视图（只用于打包/解包，不用于内存布局）。
type baseHdr struct {
	ID            [32]byte
	Version       int32
	GameName      [28]byte
	SelMsgSize    uint8
	SelMsgColor   uint8
	SelBackColor  uint8
	SelFrameColor uint8
	MsgMsgSize    uint8
	MsgMsgColor   uint8
	MsgBackColor  uint8
	MsgFrameColor uint8
	RsvB          [8]uint8
	ScoPage       int32
	ScoIndex      int32
	RsvI1         int32
	RsvI2         int32
	SelWinInfo    [selWinMax][4]uint16 // x,y,w,h
	MsgWinInfo    [msgWinMax][4]uint16
	StackInfo     int32
	VarStr        int32
	RsvI3         int32
	RsvI4         int32
	VarSys        [256]int32
	RsvI          [228]int32
}

// packBaseHdr 按 C 结构体偏移写出 4096 字节。
func packBaseHdr(h *baseHdr) []byte {
	buf := make([]byte, asdBaseHdrSize)
	off := 0
	put := func(b []byte) { copy(buf[off:], b); off += len(b) }
	put(h.ID[:])
	off = 32
	putLE32(buf, &off, uint32(h.Version))
	put(h.GameName[:])
	off = 64
	put([]byte{h.SelMsgSize, h.SelMsgColor, h.SelBackColor, h.SelFrameColor,
		h.MsgMsgSize, h.MsgMsgColor, h.MsgBackColor, h.MsgFrameColor})
	off = 72
	put(h.RsvB[:])
	off = 80
	putLE32(buf, &off, uint32(h.ScoPage))
	putLE32(buf, &off, uint32(h.ScoIndex))
	putLE32(buf, &off, uint32(h.RsvI1))
	putLE32(buf, &off, uint32(h.RsvI2))
	off = 96
	for _, r := range h.SelWinInfo {
		for _, v := range r {
			putLE16(buf, &off, v)
		}
	}
	off = 1120
	for _, r := range h.MsgWinInfo {
		for _, v := range r {
			putLE16(buf, &off, v)
		}
	}
	off = 2144
	putLE32(buf, &off, uint32(h.StackInfo))
	putLE32(buf, &off, uint32(h.VarStr))
	putLE32(buf, &off, uint32(h.RsvI3))
	putLE32(buf, &off, uint32(h.RsvI4))
	off = 2160
	for _, v := range h.VarSys {
		putLE32(buf, &off, uint32(v))
	}
	off = 3184
	for _, v := range h.RsvI {
		putLE32(buf, &off, uint32(v))
	}
	return buf
}

// unpackBaseHdr 按同样的偏移读回。
func unpackBaseHdr(buf []byte) *baseHdr {
	if len(buf) < asdBaseHdrSize {
		return nil
	}
	h := &baseHdr{}
	off := 0
	take := func(n int) []byte { b := buf[off : off+n]; off += n; return b }
	copy(h.ID[:], take(32))
	h.Version = int32(getLE32(buf, &off))
	copy(h.GameName[:], take(28))
	b8 := take(8)
	h.SelMsgSize, h.SelMsgColor, h.SelBackColor, h.SelFrameColor = b8[0], b8[1], b8[2], b8[3]
	h.MsgMsgSize, h.MsgMsgColor, h.MsgBackColor, h.MsgFrameColor = b8[4], b8[5], b8[6], b8[7]
	copy(h.RsvB[:], take(8))
	h.ScoPage = int32(getLE32(buf, &off))
	h.ScoIndex = int32(getLE32(buf, &off))
	h.RsvI1 = int32(getLE32(buf, &off))
	h.RsvI2 = int32(getLE32(buf, &off))
	for i := range h.SelWinInfo {
		for j := range h.SelWinInfo[i] {
			h.SelWinInfo[i][j] = uint16(getLE16(buf, &off))
		}
	}
	for i := range h.MsgWinInfo {
		for j := range h.MsgWinInfo[i] {
			h.MsgWinInfo[i][j] = uint16(getLE16(buf, &off))
		}
	}
	h.StackInfo = int32(getLE32(buf, &off))
	h.VarStr = int32(getLE32(buf, &off))
	h.RsvI3 = int32(getLE32(buf, &off))
	h.RsvI4 = int32(getLE32(buf, &off))
	for i := range h.VarSys {
		h.VarSys[i] = int32(getLE32(buf, &off))
	}
	for i := range h.RsvI {
		h.RsvI[i] = int32(getLE32(buf, &off))
	}
	return h
}

func putLE16(buf []byte, off *int, v uint16) {
	buf[*off], buf[*off+1] = byte(v), byte(v>>8)
	*off += 2
}

func putLE32(buf []byte, off *int, v uint32) {
	buf[*off], buf[*off+1], buf[*off+2], buf[*off+3] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24)
	*off += 4
}

func getLE16(buf []byte, off *int) uint16 {
	v := uint16(buf[*off]) | uint16(buf[*off+1])<<8
	*off += 2
	return v
}

func getLE32(buf []byte, off *int) uint32 {
	v := uint32(buf[*off]) | uint32(buf[*off+1])<<8 | uint32(buf[*off+2])<<16 | uint32(buf[*off+3])<<24
	*off += 4
	return v
}

// saveStack 对应 savedata.c 的 saveStack。
func (e *Engine) saveStack(format SaveFormat, out *[]byte) int {
	data := e.slSaveStack(format)
	head := make([]byte, 16)
	off := 0
	putLE32(head, &off, uint32(len(data)))
	*out = append(*out, head...)
	*out = append(*out, data...)
	return 16 + len(data)
}

// loadStack 对应 loadStack。
func (e *Engine) loadStack(format SaveFormat, buf []byte) {
	if len(buf) < 16 {
		return
	}
	off := 0
	size := int(getLE32(buf, &off))
	if size < 0 || 16+size > len(buf) {
		size = len(buf) - 16
	}
	e.slLoadStack(format, buf[16:16+size])
}

// saveStrVars 对应 saveStrVars。
func (e *Engine) saveStrVars(format SaveFormat, out *[]byte) int {
	base := 0
	if format == SaveFormatXsys35 {
		base = 1
	}
	count := e.svarMaxIndex() + (1 - base)
	maxlen := 0
	if format == SaveFormatXsys35 {
		maxlen = 101 // 让旧版 xsystem35 也能读
	}
	headPos := len(*out)
	*out = append(*out, make([]byte, 16)...)
	size := 0
	for i := base; i <= e.svarMaxIndex(); i++ {
		s := e.svarGet(i)
		*out = append(*out, []byte(s)...)
		*out = append(*out, 0)
		size += len(s) + 1
	}
	off := headPos
	putLE32(*out, &off, uint32(size))
	putLE32(*out, &off, uint32(count))
	putLE32(*out, &off, uint32(maxlen))
	putLE32(*out, &off, 0)
	return 16 + size
}

// loadStrVars 对应 loadStrVars。
func (e *Engine) loadStrVars(format SaveFormat, buf []byte) {
	if len(buf) < 16 {
		return
	}
	off := 0
	_ = int(getLE32(buf, &off))
	cnt := int(getLE32(buf, &off))
	_ = int(getLE32(buf, &off))
	_ = int(getLE32(buf, &off))
	base := 0
	if format == SaveFormatXsys35 {
		base = 1
	}
	if (1-base)+e.svarMaxIndex() != cnt {
		e.logWarning("Unexpected number of strings in savedata (%d, expected %d)", cnt, (1-base)+e.svarMaxIndex())
		if format == SaveFormatXsys35 {
			e.svarInit(cnt)
		} else {
			e.svarInit(cnt - 1)
		}
	}
	p := 16
	for i := 0; i < cnt && p < len(buf); i++ {
		start := p
		for p < len(buf) && buf[p] != 0 {
			p++
		}
		e.svarSet(i+base, string(buf[start:p]))
		p++ // 跳过 NUL
	}
}

// saveVarPage 对应 saveVarPage：把一整页变量写进 out。
func (e *Engine) saveVarPage(page int, out *[]byte) int {
	if page < 0 || page >= PAGE_MAX {
		return 0
	}
	vp := &e.VarPage[page]
	if !vp.SaveFlag || vp.Value == nil {
		return 0
	}
	cnt := vp.Size
	head := make([]byte, 16)
	off := 0
	putLE32(head, &off, uint32(cnt*2))
	putLE32(head, &off, uint32(page))
	putLE32(head, &off, 0)
	putLE32(head, &off, 0)
	*out = append(*out, head...)
	for i := 0; i < cnt; i++ {
		var v uint16
		if i < len(vp.Value) {
			v = vp.Value[i]
		}
		*out = append(*out, byte(v), byte(v>>8))
	}
	return 16 + cnt*2
}

// loadVarPage 对应 loadVarPage。
func (e *Engine) loadVarPage(buf []byte) int {
	if len(buf) < 16 {
		return saveLoadErr
	}
	off := 0
	size := int(getLE32(buf, &off))
	page := int(getLE32(buf, &off))
	_ = getLE32(buf, &off)
	_ = getLE32(buf, &off)
	if page < 0 || page >= PAGE_MAX || size < 0 || size%2 != 0 || size > len(buf)-off {
		return saveLoadErr
	}
	cnt := size / 2
	if e.VarPage[page].Size < cnt || e.VarPage[page].Value == nil {
		if !e.vAllocatePage(page, cnt, true) {
			e.logWarning("Array allocation failed: page=%d size=%d", page, cnt)
			return saveLoadErr
		}
	}
	v := e.VarPage[page].Value
	for i := 0; i < cnt; i++ {
		v[i] = le16(buf, off+i*2)
	}
	return saveLoadOK
}

// writeAsdFooter 对应 writeAsdFooter。
func (e *Engine) writeAsdFooter(format SaveFormat, out *[]byte) {
	if format != SaveFormatXsys35 {
		for i := 0; i < 256; i++ {
			*out = append(*out, 0xff)
		}
		*out = append(*out, []byte("XS35")...)
	}
	if format == SaveFormatSys38 {
		var info StackInfo
		e.slGetStackInfo(&info)
		size := info.PageCalls*2 + info.LabelCalls
		buf := make([]int, size)
		ptr := size
		vars := -1
		labelCalls := -1
		var sfi *StackFrameInfo
		for {
			sfi = e.slNextStackFrame(sfi)
			if sfi == nil {
				break
			}
			switch sfi.Tag {
			case StackNearCall:
				if labelCalls >= 0 {
					buf[labelCalls]++
				}
				ptr--
				vars = ptr
			case StackFarCall:
				ptr--
				vars = ptr
				ptr--
				labelCalls = ptr
			case StackVariable:
				if vars >= 0 {
					buf[vars]++
				}
			}
		}
		// INFS 兼容参考引擎的 fwrite(ptr, size, 1)：写入的是小端
		// int 数组内存的前 size 个字节，包含每个 int 的高位补零。
		*out = append(*out, intsToLEBytes(buf[ptr:])[:size]...)
		sz := make([]byte, 4)
		o := 0
		putLE32(sz, &o, uint32(size))
		*out = append(*out, sz...)
		*out = append(*out, []byte("INFS")...)
	}
}

// loadGameData 对应 loadGameData。
func (e *Engine) loadGameData(no int) ([]byte, int) {
	if no < 0 || no >= len(e.Files.SaveFile) || e.Files.SaveFile[no] == "" {
		return nil, saveLoadErr
	}
	buf, err := os.ReadFile(e.Files.SaveFile[no])
	if err != nil || len(buf) == 0 {
		return nil, saveLoadErr
	}
	return buf, saveLoadOK
}

// saveGameData 对应 saveGameData。
func (e *Engine) saveGameData(no int, buf []byte) int {
	if no < 0 || no >= len(e.Files.SaveFile) || e.Files.SaveFile[no] == "" {
		return saveSaveErr
	}
	if err := os.WriteFile(e.Files.SaveFile[no], buf, 0o644); err != nil {
		return saveSaveErr
	}
	return saveSaveOK1
}

// saveLoadAll 对应 save_loadAll。
func (e *Engine) saveLoadAll(no int) int {
	buf, status := e.loadGameData(no)
	if buf == nil {
		return status
	}
	if len(buf) <= asdBaseHdrSize {
		return saveLoadErr
	}
	base := unpackBaseHdr(buf)
	if base == nil || base.Version != saveDataVersion {
		e.logWarning("save: endian mismatch")
		return saveLoadErr
	}
	format := SaveFormat(-1)
	for i, sig := range saveSignature {
		if cStringEq(base.ID[:], sig) {
			format = SaveFormat(i)
			break
		}
	}
	if format < 0 {
		e.logWarning("save: unrecognized save format")
		return saveLoadErr
	}
	if int(base.StackInfo) < asdBaseHdrSize || int(base.StackInfo) >= len(buf) ||
		int(base.VarStr) < asdBaseHdrSize || int(base.VarStr) >= len(buf) {
		return saveLoadErr
	}
	page := int(base.ScoPage)
	if format != SaveFormatXsys35 {
		page--
	}
	if err := e.slJmpFar2(page, int(base.ScoIndex)); err != nil {
		e.logWarning("save: scenario page %d is unavailable", page)
		return saveLoadErr
	}

	e.Sel.MsgFontSize = int(base.SelMsgSize)
	e.Sel.MsgFontColor = int(base.SelMsgColor)
	e.Sel.WinBackgroundColor = int(base.SelBackColor)
	e.Sel.WinFrameColor = int(base.SelFrameColor)
	e.Msg.MsgFontSize = int(base.MsgMsgSize)
	e.Msg.MsgFontColor = int(base.MsgMsgColor)
	e.Msg.WinBackgroundColor = int(base.MsgBackColor)
	e.Msg.WinFrameColor = int(base.MsgFrameColor)

	for i := 0; i < selWinMax; i++ {
		j := i
		if format == SaveFormatXsys35 {
			j = (i + 1) % selWinMax
		}
		e.Sel.WinInfo[j].X = int(base.SelWinInfo[i][0])
		e.Sel.WinInfo[j].Y = int(base.SelWinInfo[i][1])
		e.Sel.WinInfo[j].Width = int(base.SelWinInfo[i][2])
		e.Sel.WinInfo[j].Height = int(base.SelWinInfo[i][3])
	}
	for i := 0; i < msgWinMax; i++ {
		j := i
		if format == SaveFormatXsys35 {
			j = (i + 1) % msgWinMax
		}
		e.Msg.WinInfo[j].X = int(base.MsgWinInfo[i][0])
		e.Msg.WinInfo[j].Y = int(base.MsgWinInfo[i][1])
		e.Msg.WinInfo[j].Width = int(base.MsgWinInfo[i][2])
		e.Msg.WinInfo[j].Height = int(base.MsgWinInfo[i][3])
	}

	e.loadStack(format, buf[base.StackInfo:])
	e.loadStrVars(format, buf[base.VarStr:])
	for i := 0; i < 256; i++ {
		if base.VarSys[i] == 0 {
			continue
		}
		off := int(base.VarSys[i])
		if off < 0 || off >= len(buf) {
			return saveLoadErr
		}
		if e.loadVarPage(buf[off:]) != saveLoadOK {
			return saveLoadErr
		}
	}
	return saveLoadOK
}

// saveSaveAll 对应 save_saveAll。
func (e *Engine) saveSaveAll(no int) int {
	if no < 0 || no >= saveMaxNumber {
		return saveSaveErr
	}
	format := saveFormat
	base := &baseHdr{Version: saveDataVersion}
	copy(base.ID[:], saveSignature[format])
	// 与上游一致：覆盖前把旧存档改名成 "<name>."，保留一份撤回余地。
	if no >= 0 && no < len(e.Files.SaveFile) {
		fcBackupOldfile(e.Files.SaveFile[no])
	}
	base.SelMsgSize = uint8(e.Sel.MsgFontSize)
	base.SelMsgColor = uint8(e.Sel.MsgFontColor)
	base.SelBackColor = uint8(e.Sel.WinBackgroundColor)
	base.SelFrameColor = uint8(e.Sel.WinFrameColor)
	base.MsgMsgSize = uint8(e.Msg.MsgFontSize)
	base.MsgMsgColor = uint8(e.Msg.MsgFontColor)
	base.MsgBackColor = uint8(e.Msg.WinBackgroundColor)
	base.MsgFrameColor = uint8(e.Msg.WinFrameColor)
	base.ScoPage = int32(e.slGetPage())
	if format != SaveFormatXsys35 {
		base.ScoPage++
	}
	base.ScoIndex = int32(e.slGetIndex())

	for i := 0; i < selWinMax; i++ {
		j := i
		if format == SaveFormatXsys35 {
			j = (i + 1) % selWinMax
		}
		base.SelWinInfo[i] = [4]uint16{
			uint16(e.Sel.WinInfo[j].X), uint16(e.Sel.WinInfo[j].Y),
			uint16(e.Sel.WinInfo[j].Width), uint16(e.Sel.WinInfo[j].Height),
		}
	}
	for i := 0; i < msgWinMax; i++ {
		j := i
		if format == SaveFormatXsys35 {
			j = (i + 1) % msgWinMax
		}
		base.MsgWinInfo[i] = [4]uint16{
			uint16(e.Msg.WinInfo[j].X), uint16(e.Msg.WinInfo[j].Y),
			uint16(e.Msg.WinInfo[j].Width), uint16(e.Msg.WinInfo[j].Height),
		}
	}

	body := make([]byte, 0, 64*1024)
	base.StackInfo = asdBaseHdrSize
	bodyLen := e.saveStack(format, &body)
	base.VarStr = int32(asdBaseHdrSize + bodyLen)
	bodyLen += e.saveStrVars(format, &body)
	total := asdBaseHdrSize + bodyLen
	for i := 0; i < 256; i++ {
		size := e.saveVarPage(i, &body)
		if size != 0 {
			base.VarSys[i] = int32(total)
			total += size
		} else {
			base.VarSys[i] = 0
		}
	}
	out := packBaseHdr(base)
	out = append(out, body...)
	e.writeAsdFooter(format, &out)
	if e.saveGameData(no, out) != saveSaveOK1 {
		return saveSaveErr
	}
	return saveSaveOK1
}

// partialSaveRange 只访问目标变量页声明的区间。短页还可能是原版
// System3.8 存档，读取时只恢复已有的变量，避免把后一段数据当变量。
func partialSaveRange(buf []byte, ref *VarRef, count int) []byte {
	base := unpackBaseHdr(buf)
	if base == nil || base.Version != saveDataVersion || ref.Page < 0 ||
		ref.Page >= PAGE_MAX || ref.Index < 0 || count < 0 {
		return nil
	}
	header := int(base.VarSys[ref.Page])
	if header < asdBaseHdrSize || header > len(buf)-16 {
		return nil
	}
	size := int(le32(buf, header))
	if size < 0 || size%2 != 0 || size > len(buf)-header-16 || ref.Index > size/2 {
		return nil
	}
	start := header + 16 + ref.Index*2
	return buf[start : start+min(count, size/2-ref.Index)*2]
}

// saveLoadPartial 对应 LP，只恢复指定的变量。
func (e *Engine) saveLoadPartial(no int, ref *VarRef, count int) int {
	vals := varSlice(e.vResolveRef(ref), min(count, e.vSliceSize(ref)))
	buf, status := e.loadGameData(no)
	if buf == nil {
		return status
	}
	data := partialSaveRange(buf, ref, len(vals))
	if data == nil {
		return saveLoadErr
	}
	for i := range len(data) / 2 {
		vals[i] = le16(data, i*2)
	}
	return saveLoadOK
}

// saveSavePartial 对应 QP。保存前确认目标区间已经由剧本创建。
func (e *Engine) saveSavePartial(no int, ref *VarRef, count int) int {
	if ref.Page < 0 || ref.Page >= PAGE_MAX || !e.VarPage[ref.Page].SaveFlag {
		return saveSaveErr
	}
	vals := varSlice(e.vResolveRef(ref), min(count, e.vSliceSize(ref)))
	buf, status := e.loadGameData(no)
	if buf == nil {
		return status
	}
	data := partialSaveRange(buf, ref, len(vals))
	if data == nil || len(data) != len(vals)*2 {
		return saveSaveErr
	}
	for i, value := range vals {
		data[i*2] = byte(value)
		data[i*2+1] = byte(value >> 8)
	}
	return e.saveGameData(no, buf)
}

// saveCopyAll 对应 save_copyAll。
func (e *Engine) saveCopyAll(dstno, srcno int) int {
	if dstno >= saveMaxNumber || srcno >= saveMaxNumber {
		return saveSaveErr
	}
	buf, _ := e.loadGameData(srcno)
	if buf == nil {
		return saveSaveErr
	}
	base := unpackBaseHdr(buf)
	if base == nil || base.Version != saveDataVersion {
		e.logWarning("save: endian mismatch")
		return saveSaveErr
	}
	return e.saveGameData(dstno, buf)
}

// saveDeleteFile 对应 save_delete_file。
func (e *Engine) saveDeleteFile(index int) int {
	if index < 0 || index >= len(e.Files.SaveFile) {
		return 1
	}
	_ = os.Remove(e.Files.SaveFile[index])
	return 1
}

// saveVarsToFile 对应 save_vars_to_file（QE 命令）。
func (e *Engine) saveVarsToFile(fname string, src *VarRef, cnt int) int {
	if n := e.vSliceSize(src); cnt > n {
		e.logWarning("QE: array size too small (size = %d, data count = %d)", n, cnt)
		cnt = n
	}
	p := varSlice(e.vResolveRef(src), cnt)
	buf := make([]byte, 0, cnt*2)
	for i := 0; i < cnt && p != nil; i++ {
		buf = append(buf, byte(p[i]), byte(p[i]>>8))
	}
	if err := os.WriteFile(fname, buf, 0o644); err != nil {
		return saveSaveErr
	}
	return saveSaveOK0
}

// loadVarsFromFile 对应 load_vars_from_file（LE 命令）。
func (e *Engine) loadVarsFromFile(fname string, dest *VarRef, cnt int) int {
	buf, err := os.ReadFile(fname)
	if err != nil {
		return saveLoadErr
	}
	loaded := len(buf) / 2
	if loaded < cnt {
		e.logWarning("LE: data file too small (requested = %d, loaded = %d)", cnt, loaded)
		cnt = loaded
	}
	if n := e.vSliceSize(dest); cnt > n {
		e.logWarning("LE: array size too small (size = %d, data count = %d)", n, cnt)
		cnt = n
	}
	start := varSlice(e.vResolveRef(dest), cnt)
	for i := 0; i < cnt && start != nil; i++ {
		start[i] = uint16(buf[i*2]) | uint16(buf[i*2+1])<<8
	}
	return saveLoadOK
}

// saveStrsToFile 对应 save_strs_to_file。
func (e *Engine) saveStrsToFile(fname string, start, cnt int) int {
	var buf []byte
	for i := 0; i < cnt; i++ {
		buf = append(buf, []byte(e.svarGet(start+i))...)
		buf = append(buf, 0)
	}
	if err := os.WriteFile(fname, buf, 0o644); err != nil {
		return saveSaveErr
	}
	return 0
}

// loadStrsFromFile 对应 load_strs_from_file。
func (e *Engine) loadStrsFromFile(fname string, start, cnt int) int {
	buf, err := os.ReadFile(fname)
	if err != nil {
		return saveLoadErr
	}
	p := 0
	for i := 0; i < cnt; i++ {
		if p >= len(buf) {
			return saveLoadShortage
		}
		end := p
		for end < len(buf) && buf[end] != 0 {
			end++
		}
		e.svarSet(start+i, string(buf[p:end]))
		p = end + 1
	}
	return 0
}

// cStringEq 比较 C 字符串风格的固定数组与字符串。
func cStringEq(b []byte, s string) bool {
	for i := 0; i < len(s); i++ {
		if i >= len(b) || b[i] != s[i] {
			return false
		}
	}
	return len(b) <= len(s) || b[len(s)] == 0
}
