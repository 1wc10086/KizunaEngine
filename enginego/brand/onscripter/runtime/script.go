package runtime

// ScriptHandler.cpp 的移植。
//
// 原版到处用 char* 在剧本缓冲区里游走；这里统一换成下标（int）。越界读取
// 返回 0，等价于原版缓冲区末尾的 '\0'。本移植对应未定义 ENABLE_1BYTE_CHAR
// 的日文构建：UTF-8 剧本通过 ForceUTF8 走 UTF8_N_BYTE 分支。

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"kizuna/enginego/brand/onscripter/layout"
	"kizuna/enginego/core"
)

const scriptStringBufferLength = 4096

// 表达式运算符（原版 ScriptHandler.h 的 OP_*，值参与优先级判断：op&4 更高）。
const (
	scriptOpInvalid = 0
	scriptOpPlus    = 2
	scriptOpMinus   = 3
	scriptOpMult    = 4
	scriptOpDiv     = 5
	scriptOpMod     = 6
)

// ---------------------------------------------------------------------------
// 基础工具

// scriptAt 读剧本字节；越界返回 0。
func (s *Script) scriptAt(pos int) byte {
	if pos < 0 || pos >= len(s.ScriptBuffer) {
		return 0
	}
	return s.ScriptBuffer[pos]
}

// scriptSkipSpace 对应 SKIP_SPACE 宏。
func (s *Script) scriptSkipSpace(pos *int) {
	for {
		c := s.scriptAt(*pos)
		if c != ' ' && c != '\t' {
			return
		}
		(*pos)++
	}
}

// setStringBufferContent 写入 string_buffer 的内容并维护 NUL 终止符。
// StringBuffer 字段本身只含内容；终止符留在底层数组的 len 之后，方便
// 直接 string(s.StringBuffer) 使用。
func (s *Script) setStringBufferContent(b []byte) {
	need := len(b) + 1
	if cap(s.StringBuffer) < need {
		s.StringBuffer = make([]byte, len(b), max(scriptStringBufferLength, need))
		copy(s.StringBuffer, b)
	} else {
		s.StringBuffer = s.StringBuffer[:len(b)]
		copy(s.StringBuffer, b)
	}
	s.StringCounter = len(b)
	full := s.StringBuffer[:len(b)+1]
	full[len(b)] = 0
}

// scriptTwoBytes 取编码后字符的前两个字节（单字节时第二字节补 0）。
func scriptTwoBytes(b []byte) (byte, byte) {
	if len(b) >= 2 {
		return b[0], b[1]
	}
	if len(b) == 1 {
		return b[0], 0
	}
	return 0, 0
}

// scriptCopyVariableInfo 深拷贝 VariableInfo（原版 ArrayVariable::operator=
// 会复制 data 数组，Go 的切片赋值只复制头部，所以这里显式复制）。
func scriptCopyVariableInfo(v VariableInfo) VariableInfo {
	out := v
	if v.Array.Data != nil {
		out.Array.Data = append([]int(nil), v.Array.Data...)
	}
	return out
}

// ---------------------------------------------------------------------------
// 生命周期

// Reset 对应 ScriptHandler::reset。
func (s *Script) Reset() {
	for i := 0; i < s.VariableRange && i < len(s.VariableData); i++ {
		s.VariableData[i].Reset(true)
	}
	s.ExtendedVariableData = nil
	s.numExtendedVariable = 0
	s.maxExtendedVariable = 1
	s.RootArrayVariable = nil
	s.CurrentArrayVariable = nil

	s.ResetLog(&s.LogInfo[LabelLog])
	s.ResetLog(&s.LogInfo[FileLog])

	s.NumAliases = nil
	s.StrAliases = nil

	s.EndStatus = EndNone
	s.KidokuskipFlag = false
	s.TextFlag = true
	s.LinepageFlag = false
	s.EnglishMode = false
	s.SkipEnabled = false
	s.ClickstrList = nil

	s.IsInternalScript = true
	s.ScriptContexts = nil
}

// SetSaveDir 对应 ScriptHandler::setSaveDir。
func (s *Script) SetSaveDir(path string) {
	s.SaveDir = path
}

// Fopen 对应 ScriptHandler::fopen：useSaveDir 时以存档目录为根，否则以
// 游戏目录为根；两种分隔符都归一成当前平台的分隔符。
func (s *Script) Fopen(path, mode string, useSaveDir bool) (*os.File, error) {
	base := s.ArchivePath
	if useSaveDir && s.SaveDir != "" {
		base = s.SaveDir
	}
	// 用 filepath.Join 而不是字符串拼接：Windows 上分隔符是反斜杠，
	// 拼出来的 "dir/" + "file" 也能用，但 "dir" + "file" 会粘成一个名字。
	filename := filepath.Join(base, filepath.FromSlash(strings.ReplaceAll(path, "\\", "/")))

	flags := os.O_RDONLY
	if strings.ContainsRune(mode, '+') {
		flags = os.O_RDWR
	} else if strings.ContainsRune(mode, 'w') || strings.ContainsRune(mode, 'a') {
		flags = os.O_WRONLY
	}
	if strings.ContainsRune(mode, 'w') {
		flags |= os.O_CREATE | os.O_TRUNC
	}
	if strings.ContainsRune(mode, 'a') {
		flags |= os.O_CREATE | os.O_APPEND
	}
	return os.OpenFile(filename, flags, 0o644)
}

// SetKeyTable 对应 ScriptHandler::setKeyTable。
func (s *Script) SetKeyTable(keyTable []byte) {
	if keyTable != nil {
		s.KeyTableFlag = true
		copy(s.KeyTable[:], keyTable)
		return
	}
	s.KeyTableFlag = false
	for i := 0; i < 256; i++ {
		s.KeyTable[i] = byte(i)
	}
}

// ---------------------------------------------------------------------------
// 基本解析

// ReadToken 对应 ScriptHandler::readToken。
func (s *Script) ReadToken() []byte {
	s.CurrentScript = s.NextScript
	s.WaitScript = 0
	buf := s.CurrentScript
	s.EndStatus = EndNone
	s.CurrentVariable.Type = VarNone
	s.TextFlag = false

	s.scriptSkipSpace(&buf)
	s.MarkAsKidoku(buf)

	for {
		s.setStringBufferContent(nil)
		ch := s.scriptAt(buf)

		if ch == ';' { // 注释：连同换行一起放进 string_buffer
			s.AddStringBuffer(ch)
			for {
				buf++
				ch = s.scriptAt(buf)
				if ch == 0 {
					break
				}
				s.AddStringBuffer(ch)
				if ch == 0x0a {
					break
				}
			}
		} else if ch&0x80 != 0 ||
			(ch >= '0' && ch <= '9') ||
			ch == '@' || ch == '\\' || ch == '/' ||
			ch == '%' || ch == '?' || ch == '$' ||
			ch == '[' || ch == '(' || ch == '<' ||
			(!s.EnglishMode && ch == '>') ||
			ch == '!' || ch == '#' || ch == ',' || ch == '"' { // 文本
			ignoreClickstr := false
			for {
				if ch > 0x80 && ch != 0xff { // IS_TWO_BYTE
					start := buf
					size := s.CharLen(s.ScriptBuffer, buf)
					for i := 0; i < size && s.scriptAt(buf) != 0 && s.scriptAt(buf) != '\n'; i++ {
						s.AddStringBuffer(s.scriptAt(buf))
						buf++
					}
					if s.WaitScript == 0 && !ignoreClickstr && s.CheckClickstr(start, false) > 0 {
						s.WaitScript = buf
					}
					ignoreClickstr = false
				} else {
					ignoreClickstr = false
					if ch == '%' || ch == '?' {
						s.AddIntVariable(&buf)
						s.scriptSkipSpace(&buf)
					} else if ch == '$' {
						s.AddStrVariable(&buf)
						s.scriptSkipSpace(&buf)
					} else {
						if ch == 0x0a || ch == 0 {
							break
						}
						s.AddStringBuffer(ch)
						buf++
						if ch == '_' {
							ignoreClickstr = true
						}
						if s.WaitScript == 0 && (ch == '@' || ch == '\\') {
							s.WaitScript = buf
						}
					}
				}
				ch = s.scriptAt(buf)
			}
			s.TextFlag = true
		} else if ch == '`' {
			// ENABLE_1BYTE_CHAR 构建：反引号开启"一字节文本"，到下一个反引号、
			// 换行或结尾为止；END_1BYTE_CHAR 让后续排版逐字节处理（不做成对合并），
			// 因此行尾的 '@' / '\' 总能被当成点击等待符。
			buf++
			ch = s.scriptAt(buf)
			for ch != '`' && ch != 0x0a && ch != 0 {
				n := s.CharLen(s.ScriptBuffer, buf)
				for k := 0; k < n; k++ {
					s.AddStringBuffer(s.scriptAt(buf))
					buf++
				}
				ch = s.scriptAt(buf)
			}
			if ch == '`' {
				buf++
			}
			s.TextFlag = true
			s.EndStatus |= End1ByteChar
		} else if s.EnglishMode && ch == '>' {
			buf++
			ch = s.scriptAt(buf)
			for {
				if ch == 0x0a || ch == 0 {
					break
				}
				if ch != '\t' {
					s.AddStringBuffer(ch)
				}
				buf++
				ch = s.scriptAt(buf)
			}
			s.TextFlag = true
			s.EndStatus |= End1ByteChar
		} else if (ch >= 'a' && ch <= 'z') ||
			(ch >= 'A' && ch <= 'Z') ||
			ch == '_' { // 命令：统一小写
			for {
				if ch >= 'A' && ch <= 'Z' {
					ch += 'a' - 'A'
				}
				s.AddStringBuffer(ch)
				buf++
				ch = s.scriptAt(buf)
				if !((ch >= 'a' && ch <= 'z') ||
					(ch >= 'A' && ch <= 'Z') ||
					(ch >= '0' && ch <= '9') ||
					ch == '_') {
					break
				}
			}
		} else if ch == '*' { // 标签
			return s.ReadLabel()
		} else if ch == '~' || ch == 0x0a || ch == ':' {
			s.AddStringBuffer(ch)
			s.MarkAsKidoku(buf)
			buf++
		} else if ch != 0 {
			core.Logf("readToken: skip unknown heading character %c (%x)\n", ch, ch)
			buf++
			continue
		}
		break
	}

	s.NextScript = s.scriptCheckComma(buf)
	return s.GetStringBuffer()
}

// ReadLabel 对应 ScriptHandler::readLabel。
func (s *Script) ReadLabel() []byte {
	s.EndStatus = EndNone
	s.CurrentVariable.Type = VarNone

	s.CurrentScript = s.NextScript
	buf := s.CurrentScript
	s.scriptSkipSpace(&buf)
	s.CurrentScript = buf

	s.setStringBufferContent(nil)
	ch := s.scriptAt(buf)
	if ch == '$' {
		s.AddStrVariable(&buf)
	} else if (ch >= 'a' && ch <= 'z') ||
		(ch >= 'A' && ch <= 'Z') ||
		ch == '_' || ch == '*' {
		if ch >= 'A' && ch <= 'Z' {
			ch += 'a' - 'A'
		}
		s.AddStringBuffer(ch)
		buf++
		if ch == '*' {
			s.scriptSkipSpace(&buf)
		}
		ch = s.scriptAt(buf)
		for (ch >= 'a' && ch <= 'z') ||
			(ch >= 'A' && ch <= 'Z') ||
			(ch >= '0' && ch <= '9') ||
			ch == '_' {
			if ch >= 'A' && ch <= 'Z' {
				ch += 'a' - 'A'
			}
			s.AddStringBuffer(ch)
			buf++
			ch = s.scriptAt(buf)
		}
	}
	// 原版这里还 addStringBuffer('\0')；Go 的 StringBuffer 本身就是内容切片，省略。

	s.NextScript = s.scriptCheckComma(buf)
	return s.GetStringBuffer()
}

// ReadStr 对应 ScriptHandler::readStr。
func (s *Script) ReadStr() []byte {
	s.EndStatus = EndNone
	s.CurrentVariable.Type = VarNone

	s.CurrentScript = s.NextScript
	buf := s.CurrentScript
	s.scriptSkipSpace(&buf)
	s.CurrentScript = buf

	s.setStringBufferContent(nil)
	s.StringCounter = 0

	var result []byte
	for {
		s.scriptParseStr(&buf)
		buf = s.scriptCheckComma(buf)
		s.StringCounter += len(s.StrStringBuffer)
		if s.StringCounter+1 >= scriptStringBufferLength {
			s.ErrorAndExit("readStr: string length exceeds 2048 bytes.")
		}
		result = append(result, s.StrStringBuffer...)
		if s.scriptAt(buf) != '+' {
			break
		}
		buf++
	}
	s.NextScript = buf
	s.setStringBufferContent(result)
	return s.GetStringBuffer()
}

// ReadInt 对应 ScriptHandler::readInt。
func (s *Script) ReadInt() int {
	s.setStringBufferContent(nil)
	s.StringCounter = 0

	s.EndStatus = EndNone
	s.CurrentVariable.Type = VarNone

	s.CurrentScript = s.NextScript
	buf := s.CurrentScript
	s.scriptSkipSpace(&buf)
	s.CurrentScript = buf

	ret := s.ParseIntExpression(&buf)
	s.NextScript = s.scriptCheckComma(buf)
	return ret
}

// SkipToken 对应 ScriptHandler::skipToken。
func (s *Script) SkipToken() {
	s.scriptSkipSpace(&s.CurrentScript)
	buf := s.CurrentScript

	quatFlag := false
	textFlag := false
	for {
		ch := s.scriptAt(buf)
		if ch == 0x0a || ch == 0 ||
			(!quatFlag && !textFlag && (ch == ':' || ch == ';')) {
			break
		}
		if ch == '"' {
			quatFlag = !quatFlag
		}
		n := s.CharLen(s.ScriptBuffer, buf)
		if n < 1 {
			n = 1
		}
		if !quatFlag && n >= 2 {
			textFlag = true
		}
		buf += n
	}
	if textFlag && s.scriptAt(buf) == 0x0a {
		buf++
	}
	s.NextScript = buf
}

// ---------------------------------------------------------------------------
// 字符串缓冲

// GetStringBuffer 返回 string_buffer 的内容（不含 C 终止符）。
func (s *Script) GetStringBuffer() []byte {
	return s.StringBuffer
}

// SaveStringBuffer 对应 ScriptHandler::saveStringBuffer。
func (s *Script) SaveStringBuffer() []byte {
	s.SavedStringBuffer = append(s.SavedStringBuffer[:0], s.StringBuffer...)
	return s.SavedStringBuffer
}

// AddStringBuffer 对应 ScriptHandler::addStringBuffer。
func (s *Script) AddStringBuffer(ch byte) {
	if s.StringCounter+1 >= scriptStringBufferLength {
		s.ErrorAndExit("addStringBuffer: string length exceeds 2048.")
	}
	need := s.StringCounter + 2 // 内容 + NUL
	if cap(s.StringBuffer) < need {
		nb := make([]byte, s.StringCounter+1, max(scriptStringBufferLength, need))
		copy(nb, s.StringBuffer)
		s.StringBuffer = nb
	} else {
		s.StringBuffer = s.StringBuffer[:s.StringCounter+1]
	}
	s.StringBuffer[s.StringCounter] = ch
	s.StringCounter++
	full := s.StringBuffer[:s.StringCounter+1]
	full[s.StringCounter] = 0
	s.StringBuffer = s.StringBuffer[:s.StringCounter]
}

// ---------------------------------------------------------------------------
// 脚本地址直接操作

// GetCurrent 对应 getCurrent；useScript 且处于外部脚本时返回上下文里的位置。
func (s *Script) GetCurrent(useScript bool) int {
	if useScript && !s.IsInternalScript && len(s.ScriptContexts) > 0 {
		return s.ScriptContexts[len(s.ScriptContexts)-1].CurrentScript
	}
	return s.CurrentScript
}

// GetNext 对应 getNext。
func (s *Script) GetNext() int {
	return s.NextScript
}

// GetWait 对应 getWait。
func (s *Script) GetWait() int {
	if s.WaitScript != 0 {
		return s.WaitScript
	}
	return s.NextScript
}

// SetCurrent 对应 setCurrent。
func (s *Script) SetCurrent(pos int) {
	s.CurrentScript = pos
	s.NextScript = pos
}

// PushCurrent 对应 pushCurrent。
func (s *Script) PushCurrent(pos int) {
	s.PushedCurrentScript = s.CurrentScript
	s.PushedNextScript = s.NextScript
	s.CurrentScript = pos
	s.NextScript = pos
}

// PopCurrent 对应 popCurrent。
func (s *Script) PopCurrent() {
	s.CurrentScript = s.PushedCurrentScript
	s.NextScript = s.PushedNextScript
}

// EnterExternalScript 对应 enterExternalScript（LUA 用）。
func (s *Script) EnterExternalScript(pos int) {
	sc := ScriptContext{
		CurrentScript:   s.CurrentScript,
		NextScript:      s.NextScript,
		EndStatus:       s.EndStatus,
		CurrentVariable: scriptCopyVariableInfo(s.CurrentVariable),
		PushedVariable:  scriptCopyVariableInfo(s.PushedVariable),
	}
	s.ScriptContexts = append(s.ScriptContexts, sc)
	s.IsInternalScript = false
	s.CurrentScript = pos
	s.NextScript = pos
}

// LeaveExternalScript 对应 leaveExternalScript。
func (s *Script) LeaveExternalScript() {
	if len(s.ScriptContexts) == 0 {
		return
	}
	sc := s.ScriptContexts[len(s.ScriptContexts)-1]
	s.ScriptContexts = s.ScriptContexts[:len(s.ScriptContexts)-1]
	s.IsInternalScript = len(s.ScriptContexts) == 0

	s.CurrentScript = sc.CurrentScript
	s.NextScript = sc.NextScript
	s.EndStatus = sc.EndStatus
	s.CurrentVariable = sc.CurrentVariable
	s.PushedVariable = sc.PushedVariable
}

// IsExternalScript 对应 isExternalScript。
func (s *Script) IsExternalScript() bool {
	return !s.IsInternalScript
}

// GetOffset 对应 getOffset：Go 里地址就是下标，直接返回。
func (s *Script) GetOffset(pos int) int {
	return pos
}

// GetAddress 对应 getAddress：Go 里地址就是下标，直接返回。
func (s *Script) GetAddress(offset int) int {
	return offset
}

// GetLineByAddress 对应 ScriptHandler::getLineByAddress。
func (s *Script) GetLineByAddress(address int) int {
	label := s.GetLabelByAddress(address)
	addr := label.LabelHeader
	line := 0
	for address > addr && addr < len(s.ScriptBuffer) {
		if s.ScriptBuffer[addr] == 0x0a {
			line++
		}
		addr++
	}
	return line
}

// GetAddressByLine 对应 ScriptHandler::getAddressByLine。
func (s *Script) GetAddressByLine(line int) int {
	label := s.GetLabelByLine(line)
	l := line - label.StartLine
	addr := label.LabelHeader
	for l > 0 {
		for addr < len(s.ScriptBuffer) && s.scriptAt(addr) != 0x0a {
			addr++
		}
		addr++
		l--
	}
	return addr
}

// GetLabelByAddress 对应 ScriptHandler::getLabelByAddress。
func (s *Script) GetLabelByAddress(address int) LabelInfo {
	if s.NumOfLabels <= 0 || len(s.LabelInfo) == 0 {
		return LabelInfo{StartAddress: -1}
	}
	i := 0
	for ; i < s.NumOfLabels-1 && i+1 < len(s.LabelInfo); i++ {
		if s.LabelInfo[i+1].StartAddress > address {
			return s.LabelInfo[i]
		}
	}
	if i >= len(s.LabelInfo) {
		i = len(s.LabelInfo) - 1
	}
	return s.LabelInfo[i]
}

// GetLabelByLine 对应 ScriptHandler::getLabelByLine。
func (s *Script) GetLabelByLine(line int) LabelInfo {
	if s.NumOfLabels <= 0 || len(s.LabelInfo) == 0 {
		return LabelInfo{StartAddress: -1}
	}
	i := 0
	for ; i < s.NumOfLabels-1 && i+1 < len(s.LabelInfo); i++ {
		if s.LabelInfo[i+1].StartLine > line {
			return s.LabelInfo[i]
		}
	}
	if i >= len(s.LabelInfo) {
		i = len(s.LabelInfo) - 1
	}
	return s.LabelInfo[i]
}

// IsName 对应 ScriptHandler::isName。
func (s *Script) IsName(name string) bool {
	buf := s.StringBuffer
	if len(buf) > 0 && buf[0] == '_' {
		return strings.HasPrefix(string(buf[1:]), name)
	}
	return strings.HasPrefix(string(buf), name)
}

// IsText 对应 ScriptHandler::isText。
func (s *Script) IsText() bool {
	return s.TextFlag
}

// CompareString 对应 ScriptHandler::compareString：只把剧本一侧转小写。
// 原版的 SKIP_SPACE(next_script) 会直接推进成员，这里保持同样的副作用。
func (s *Script) CompareString(buf string) bool {
	s.scriptSkipSpace(&s.NextScript)
	pos := s.NextScript
	for i := 0; i < len(buf); i++ {
		ch := s.scriptAt(pos + i)
		if ch >= 'A' && ch <= 'Z' {
			ch += 'a' - 'A'
		}
		if ch != buf[i] {
			return false
		}
	}
	return true
}

// SetEndStatus 对应 setEndStatus（按位或）。
func (s *Script) SetEndStatus(val int) {
	s.EndStatus |= val
}

// GetEndStatus 对应 getEndStatus。
func (s *Script) GetEndStatus() int {
	return s.EndStatus
}

// SkipLine 对应 ScriptHandler::skipLine。
func (s *Script) SkipLine(no int) {
	for i := 0; i < no; i++ {
		for s.CurrentScript < len(s.ScriptBuffer) && s.scriptAt(s.CurrentScript) != 0x0a {
			s.CurrentScript++
		}
		s.CurrentScript++
	}
	s.NextScript = s.CurrentScript
}

// SetLinepage 对应 setLinepage。
func (s *Script) SetLinepage(val bool) {
	s.LinepageFlag = val
}

// SetEnglishMode 对应 setEnglishMode。
func (s *Script) SetEnglishMode(val bool) {
	s.EnglishMode = val
}

// ---------------------------------------------------------------------------
// Kidoku（已读）历史

// IsKidoku 对应 ScriptHandler::isKidoku。
func (s *Script) IsKidoku() bool {
	return s.SkipEnabled
}

// MarkAsKidoku 对应 ScriptHandler::markAsKidoku；address < 0 表示当前位置。
func (s *Script) MarkAsKidoku(address int) {
	if !s.KidokuskipFlag || !s.IsInternalScript {
		return
	}
	offset := s.CurrentScript
	if address >= 0 {
		offset = address
	}
	index := offset / 8
	if index < 0 || index >= len(s.KidokuBuffer) {
		return
	}
	mask := byte(1) << uint(offset%8)
	if s.KidokuBuffer[index]&mask != 0 {
		s.SkipEnabled = true
	} else {
		s.SkipEnabled = false
	}
	s.KidokuBuffer[index] |= mask
}

// SetKidokuskip 对应 ScriptHandler::setKidokuskip。
func (s *Script) SetKidokuskip(flag bool) {
	s.KidokuskipFlag = flag
}

// SaveKidokuData 对应 ScriptHandler::saveKidokuData。
func (s *Script) SaveKidokuData() {
	fp, err := s.Fopen("kidoku.dat", "wb", true)
	if err != nil {
		core.Logf("can't write kidoku.dat\n")
		return
	}
	defer fp.Close()

	n := s.ScriptBufferLength / 8
	if n > len(s.KidokuBuffer) {
		n = len(s.KidokuBuffer)
	}
	fp.Write(s.KidokuBuffer[:n])
}

// LoadKidokuData 对应 ScriptHandler::loadKidokuData。
func (s *Script) LoadKidokuData() {
	s.SetKidokuskip(true)
	s.KidokuBuffer = make([]byte, max(1, s.ScriptBufferLength/8+1))

	if fp, err := s.Fopen("kidoku.dat", "rb", true); err == nil {
		defer fp.Close()
		n := s.ScriptBufferLength / 8
		if n > len(s.KidokuBuffer) {
			n = len(s.KidokuBuffer)
		}
		io.ReadFull(fp, s.KidokuBuffer[:n])
	}
}

// ---------------------------------------------------------------------------
// 变量

// AddStrVariable 对应 ScriptHandler::addStrVariable。
func (s *Script) AddStrVariable(buf *int) {
	(*buf)++
	no := s.ParseInt(buf)
	vd := s.GetVariableData(no)
	for i := 0; i < len(vd.Str); i++ {
		s.AddStringBuffer(vd.Str[i])
	}
}

// AddIntVariable 对应 ScriptHandler::addIntVariable。
func (s *Script) AddIntVariable(buf *int) {
	no := s.ParseInt(buf)
	numBuf := make([]byte, 64)
	length := s.GetStringFromInteger(numBuf, no, -1, false)
	for i := 0; i < length; i++ {
		s.AddStringBuffer(numBuf[i])
	}
}

// SetClickstr 对应 ScriptHandler::setClickstr。
func (s *Script) SetClickstr(list string) {
	s.ClickstrList = append(append([]byte(nil), []byte(list)...), 0, 0)
}

// CheckClickstr 对应 ScriptHandler::checkClickstr。
func (s *Script) CheckClickstr(offset int, recursive bool) int {
	return s.checkClickstrIn(s.ScriptBuffer, offset, recursive)
}

// ScriptHandler::checkClickstr takes a pointer. Tokenization passes a pointer
// into the script, but text processing passes one into the expanded token.
func (s *Script) checkClickstrIn(buffer []byte, offset int, recursive bool) int {
	ch := bufAt(buffer, offset)
	if ch == '@' || ch == '\\' {
		return 1
	}
	if ch == 0 {
		return 0
	}

	singleByte := false
	for i := 0; i < len(s.ClickstrList) && s.ClickstrList[i] != 0; {
		if s.ClickstrList[i] == '`' {
			singleByte = true
			i++
			continue
		}
		size := 2
		if singleByte {
			size = 1
		} else if s.ForceUTF8 {
			size = s.CharLen(s.ClickstrList, i)
		}
		if offset+size <= len(buffer) && i+size <= len(s.ClickstrList) &&
			string(buffer[offset:offset+size]) == string(s.ClickstrList[i:i+size]) {
			if !recursive && s.checkClickstrIn(buffer, offset+size, true) > 0 {
				return 0
			}
			return size
		}
		i += size
	}
	return 0
}

// SetInt 对应 ScriptHandler::setInt。
func (s *Script) SetInt(varInfo *VariableInfo, val, offset int) {
	if varInfo.Type&VarInt != 0 {
		s.SetNumVariable(varInfo.VarNo+offset, val)
	} else if varInfo.Type&VarArray != 0 {
		av, index := s.scriptArrayIndex(varInfo.VarNo, varInfo.Array, offset)
		av.Data[index] = val
	} else {
		s.ErrorAndExit("setInt: no variables.")
	}
}

// SetNumVariable 对应 ScriptHandler::setNumVariable。
func (s *Script) SetNumVariable(no, val int) {
	vd := s.GetVariableData(no)
	if vd.NumLimitFlag {
		if val < vd.NumLimitLower {
			val = vd.NumLimitLower
		} else if val > vd.NumLimitUpper {
			val = vd.NumLimitUpper
		}
	}
	vd.Num = val
}

// PushVariable 对应 ScriptHandler::pushVariable。
func (s *Script) PushVariable() {
	s.PushedVariable = scriptCopyVariableInfo(s.CurrentVariable)
}

// GetIntVariable 对应 ScriptHandler::getIntVariable；varInfo 为 nil 表示当前变量。
func (s *Script) GetIntVariable(varInfo *VariableInfo) int {
	if varInfo == nil {
		varInfo = &s.CurrentVariable
	}
	if varInfo.Type == VarInt {
		return s.GetVariableData(varInfo.VarNo).Num
	} else if varInfo.Type == VarArray {
		av, index := s.scriptArrayIndex(varInfo.VarNo, varInfo.Array, 0)
		return av.Data[index]
	}
	return 0
}

// GetStringFromInteger 对应 ScriptHandler::getStringFromInteger。
//
// CP932 路径写入的是全角数字/空格/减号的两字节编码（原版
// coding2utf16->num_str/space/minus 在 SJIS 下正是这些字符），
// ForceUTF8 时等价于 sprintf("%0*d"/"%*d")。
func (s *Script) GetStringFromInteger(buffer []byte, no, numColumn int, zeroInserted bool) int {
	numSpace := 0
	numMinus := 0
	if no < 0 {
		numMinus = 1
		no = -no
	}
	numDigit := 1
	no2 := no
	for no2 >= 10 {
		no2 /= 10
		numDigit++
	}

	if numColumn < 0 {
		numColumn = numDigit + numMinus
	}
	if numDigit+numMinus <= numColumn {
		numSpace = numColumn - (numDigit + numMinus)
	} else {
		for i := 0; i < numDigit+numMinus-numColumn; i++ {
			no /= 10
		}
		numDigit -= numDigit + numMinus - numColumn
	}

	if s.ForceUTF8 {
		sign := ""
		if numMinus == 1 {
			sign = "-"
		}
		body := strconv.Itoa(no)
		pad := numColumn - len(sign) - len(body)
		if pad < 0 {
			pad = 0
		}
		c := 0
		if zeroInserted {
			// printf("%0*d")：符号在前，零填充。
			for i := 0; i < len(sign); i++ {
				buffer[c] = sign[i]
				c++
			}
			for i := 0; i < pad; i++ {
				buffer[c] = '0'
				c++
			}
		} else {
			// printf("%*d")：空格在前，符号在后。
			for i := 0; i < pad; i++ {
				buffer[c] = ' '
				c++
			}
			for i := 0; i < len(sign); i++ {
				buffer[c] = sign[i]
				c++
			}
		}
		for i := 0; i < len(body); i++ {
			buffer[c] = body[i]
			c++
		}
		buffer[c] = 0
		return numColumn
	}

	// CP932：全角数字/空格/减号，每个字符两字节。
	fullWidthDigits := [10]string{"０", "１", "２", "３", "４", "５", "６", "７", "８", "９"}
	var numStr [10][2]byte
	for d := 0; d < 10; d++ {
		numStr[d][0], numStr[d][1] = scriptTwoBytes(s.EncodeText(fullWidthDigits[d]))
	}
	sp0, sp1 := scriptTwoBytes(s.EncodeText("　"))
	m0, m1 := scriptTwoBytes(s.EncodeText("－"))

	c := 0
	if zeroInserted {
		for i := 0; i < numSpace; i++ {
			buffer[c] = numStr[0][0]
			buffer[c+1] = numStr[0][1]
			c += 2
		}
	} else {
		for i := 0; i < numSpace; i++ {
			buffer[c] = sp0
			buffer[c+1] = sp1
			c += 2
		}
	}
	if numMinus == 1 {
		buffer[c] = m0
		buffer[c+1] = m1
		c += 2
	}
	c = (numColumn - 1) * 2
	for i := 0; i < numDigit; i++ {
		d := no % 10
		buffer[c] = numStr[d][0]
		buffer[c+1] = numStr[d][1]
		no /= 10
		c -= 2
	}
	buffer[numColumn*2] = 0
	return numColumn * 2
}

// GetVariableData 对应 ScriptHandler::getVariableData：固定范围之外按需扩展。
func (s *Script) GetVariableData(no int) *VariableData {
	if no >= 0 && no < s.VariableRange && no < len(s.VariableData) {
		return &s.VariableData[no]
	}
	for i := 0; i < s.numExtendedVariable && i < len(s.ExtendedVariableData); i++ {
		if s.ExtendedVariableData[i].No == no {
			return &s.ExtendedVariableData[i].Vd
		}
	}
	s.numExtendedVariable++
	s.ExtendedVariableData = append(s.ExtendedVariableData, ExtendedVariableData{No: no})
	if s.maxExtendedVariable < len(s.ExtendedVariableData) {
		s.maxExtendedVariable = len(s.ExtendedVariableData)
	}
	return &s.ExtendedVariableData[len(s.ExtendedVariableData)-1].Vd
}

// ---------------------------------------------------------------------------
// 打开剧本

// OpenScript 对应 ScriptHandler::openScript。
func (s *Script) OpenScript(path string) error {
	for i := range s.LogInfo {
		if s.LogInfo[i].Filename == "" {
			if i == LabelLog {
				s.LogInfo[i].Filename = "NScrllog.dat"
			} else {
				s.LogInfo[i].Filename = "NScrflog.dat"
			}
		}
		if s.LogInfo[i].CurrentLog == nil {
			s.LogInfo[i].CurrentLog = &s.LogInfo[i].RootLog
		}
	}

	if err := s.scriptReadScript(path); err != nil {
		return err
	}
	// 含高位字节且整体是合法 UTF-8 时认为剧本本身就是 UTF-8。
	hasHigh := false
	for _, b := range s.ScriptBuffer {
		if b >= 0x80 {
			hasHigh = true
			break
		}
	}
	if !s.ForceUTF8 && hasHigh && utf8.Valid(s.ScriptBuffer) {
		s.ForceUTF8 = true
	}
	s.scriptReadConfiguration()
	s.VariableData = make([]VariableData, s.VariableRange)
	s.scriptLabelScript()
	return nil
}

// LookupLabel 对应 ScriptHandler::lookupLabel。
func (s *Script) LookupLabel(label string) LabelInfo {
	i := s.scriptFindLabel(label)
	if i < len(s.LabelInfo) {
		s.FindAndAddLog(&s.LogInfo[LabelLog], s.LabelInfo[i].Name, true)
		return s.LabelInfo[i]
	}
	return LabelInfo{StartAddress: -1}
}

// LookupLabelNext 对应 ScriptHandler::lookupLabelNext。
func (s *Script) LookupLabelNext(label string) LabelInfo {
	i := s.scriptFindLabel(label)
	if i+1 < s.NumOfLabels && i+1 < len(s.LabelInfo) {
		s.FindAndAddLog(&s.LogInfo[LabelLog], s.LabelInfo[i+1].Name, true)
		return s.LabelInfo[i+1]
	}
	if s.NumOfLabels < len(s.LabelInfo) {
		return s.LabelInfo[s.NumOfLabels]
	}
	return LabelInfo{StartAddress: -1}
}

// FindAndAddLog 对应 ScriptHandler::findAndAddLog。
func (s *Script) FindAndAddLog(info *LogInfo, name string, add bool) *LogLink {
	b := []byte(name)
	for i := range b {
		if b[i] >= 'a' && b[i] <= 'z' {
			b[i] -= 'a' - 'A'
		} else if b[i] == '/' {
			b[i] = '\\'
		}
	}
	capitalName := string(b)

	cur := info.RootLog.Next
	for cur != nil {
		if cur.Name == capitalName {
			break
		}
		cur = cur.Next
	}
	if !add || cur != nil {
		return cur
	}

	link := &LogLink{Name: capitalName}
	if info.CurrentLog == nil {
		info.CurrentLog = &info.RootLog
	}
	info.CurrentLog.Next = link
	info.CurrentLog = link
	info.NumLogs++
	return link
}

// ResetLog 对应 ScriptHandler::resetLog。
func (s *Script) ResetLog(info *LogInfo) {
	info.RootLog.Next = nil
	info.CurrentLog = &info.RootLog
	info.NumLogs = 0
}

// GetRootArrayVariable 对应 ScriptHandler::getRootArrayVariable。
func (s *Script) GetRootArrayVariable() *ArrayVariable {
	return s.RootArrayVariable
}

// AddNumAlias 对应 ScriptHandler::addNumAlias。
func (s *Script) AddNumAlias(str string, no int) {
	s.NumAliases = append(s.NumAliases, Alias{Alias: str, Num: no})
}

// AddStrAlias 对应 ScriptHandler::addStrAlias。
func (s *Script) AddStrAlias(str1, str2 string) {
	s.StrAliases = append(s.StrAliases, Alias{Alias: str1, Str: str2})
}

// ErrorAndExit 对应 ScriptHandler::errorAndExit。
func (s *Script) ErrorAndExit(str string) {
	core.Logf(" **** Script error, %s [%s] ***\n", str, string(s.StringBuffer))
	panic(&FatalError{Message: "script error: " + str})
}

// ---------------------------------------------------------------------------
// 私有方法

// scriptReadScript 对应 ScriptHandler::readScript。
func (s *Script) scriptReadScript(path string) error {
	s.ArchivePath = path
	s.NumOfLabels = 0

	names, err := core.ListFilesTop(path)
	if err != nil {
		return err
	}
	name := layout.EntryName(names)
	if name == "" {
		return fmt.Errorf("onscripter: no script file found in %s", path)
	}

	encryptMode := 0
	switch strings.ToLower(name) {
	case "nscript.dat":
		encryptMode = 1
	case "nscr_sec.dat":
		encryptMode = 2
	case "nscript.___":
		encryptMode = 3
	case "onscript.nt2":
		encryptMode = 4
	case "onscript.nt3":
		encryptMode = 5
	}

	fp, err := s.Fopen(name, "rb", false)
	if err != nil {
		return err
	}
	var script []byte
	if encryptMode > 0 {
		defer fp.Close()
		script = s.scriptReadScriptSub(fp, script, encryptMode)
	} else {
		fp.Close()
		// Linux/Android 区分大小写。复用目录清单查找分卷，优先 1.txt，
		// 其次 01.txt，保留原版拼接顺序以兼容存档偏移。
		parts := make(map[string]string, len(names))
		for _, part := range names {
			folded := strings.ToLower(part)
			if parts[folded] == "" || part == folded {
				parts[folded] = part
			}
		}
		for i := 0; i < 100; i++ {
			part := parts[fmt.Sprintf("%d.txt", i)]
			if part == "" && i < 10 {
				part = parts[fmt.Sprintf("%02d.txt", i)]
			}
			if part == "" {
				continue
			}
			f, err := s.Fopen(part, "rb", false)
			if err != nil {
				return err
			}
			script = s.scriptReadScriptSub(f, script, 0)
			f.Close()
		}
	}

	// 末尾多留一个 0 字节：原版在 C 字符串语义下到处直接解引用，
	// Go 里越界会 panic，哨兵让解析到文件尾时安全返回 0。
	s.ScriptBuffer = append(script, 0)
	s.ScriptBufferLength = len(script)
	return nil
}

// scriptReadScriptSub 对应 ScriptHandler::readScriptSub，处理加密模式 0..5。
func (s *Script) scriptReadScriptSub(fp *os.File, out []byte, encryptMode int) []byte {
	magic := [5]byte{0x79, 0x57, 0x0d, 0x80, 0x04}
	magicCounter := 0
	newlineFlag := true
	crFlag := false
	newlabelFlag := false
	var nt3Key int32
	nt3Size := 0

	if encryptMode == 3 && !s.KeyTableFlag {
		s.ErrorAndExit("readScriptSub: the EXE file must be specified with --key-exe option.")
	}
	if encryptMode == 5 {
		if st, err := fp.Stat(); err == nil {
			nt3Size = int(st.Size())
		}
		if nt3Size <= 0x920 {
			s.ErrorAndExit("readScriptSub: nt3 script must be large than 0x920 size")
		}
		// 读完 4 字节密钥后文件位置正好是 0x920，数据从这里开始。
		if _, err := fp.Seek(0x91C, io.SeekStart); err != nil {
			s.ErrorAndExit("readScriptSub: can't seek nt3 script")
		}
		var keyBuf [4]byte
		if _, err := io.ReadFull(fp, keyBuf[:]); err == nil {
			nt3Key = int32(binary.LittleEndian.Uint32(keyBuf[:]))
		}
	}

	tmp := make([]byte, 4096)
	n, count := 0, 0
	chunkStart := 0
	if encryptMode == 5 {
		chunkStart = 0x920
	}

	for {
		if n == count {
			chunkStart += n
			read, _ := fp.Read(tmp)
			n = read
			count = 0
			if n == 0 {
				if crFlag {
					out = append(out, 0x0a)
				}
				break
			}
		}
		ch := tmp[count]
		count++

		switch encryptMode {
		case 1: // nscript.dat
			ch ^= 0x84
		case 2: // nscr_sec.dat
			ch ^= magic[magicCounter]
			magicCounter++
			if magicCounter == 5 {
				magicCounter = 0
			}
		case 3: // nscript.___（需要 EXE 的 key table）
			ch = s.KeyTable[ch] ^ 0x84
		case 4: // onscript.nt2
			ch ^= 0x85 & 0x97
			ch--
		case 5: // onscript.nt3
			pos := chunkStart + count - 0x920
			nt3Key ^= int32(ch)
			nt3Key += int32(ch)*int32((nt3Size-0x920)+1-pos) + int32(0x5D588B65)
			ch ^= byte(nt3Key)
		}

		if crFlag && ch != 0x0a {
			out = append(out, 0x0a)
			newlineFlag = true
			crFlag = false
		}

		if ch == '*' && newlineFlag && !newlabelFlag {
			s.NumOfLabels++
			newlabelFlag = true
		} else {
			newlabelFlag = false
		}

		if ch == 0x0d {
			crFlag = true
			continue
		}
		if ch == 0x0a {
			out = append(out, 0x0a)
			newlineFlag = true
			crFlag = false
		} else {
			out = append(out, ch)
			if ch != ' ' && ch != '\t' {
				newlineFlag = false
			}
		}
	}

	return append(out, 0x0a)
}

// scriptReadConfiguration 对应 ScriptHandler::readConfiguration。
func (s *Script) scriptReadConfiguration() {
	// 原版构造函数默认 640x480；Go 没有构造函数，这里补上零值默认。
	if s.ScreenWidth == 0 && s.ScreenHeight == 0 {
		s.ScreenWidth = 640
		s.ScreenHeight = 480
	}
	s.VariableRange = 4096
	s.GlobalVariableBorder = 200

	buf := 0
	for buf < s.ScriptBufferLength {
		if s.scriptAt(buf) == ';' {
			break
		}
		n := s.CharLen(s.ScriptBuffer, buf)
		if n < 1 {
			n = 1
		}
		buf += n
	}
	buf++
	if buf >= s.ScriptBufferLength {
		return
	}

	s.scriptSkipSpace(&buf)
	configFlag := false
	if s.scriptAt(buf) == '$' {
		configFlag = true
		buf++
	}

	match := func(str string) bool {
		for i := 0; i < len(str); i++ {
			if s.scriptAt(buf+i) != str[i] {
				return false
			}
		}
		return true
	}
	readDigits := func() int {
		v := 0
		for c := s.scriptAt(buf); c >= '0' && c <= '9'; c = s.scriptAt(buf) {
			v = v*10 + int(c-'0')
			buf++
		}
		return v
	}

	for s.scriptAt(buf) != 0 && s.scriptAt(buf) != 0x0a {
		s.scriptSkipSpace(&buf)
		if match("mode") {
			buf += 4
			if match("1024") {
				s.ScreenWidth, s.ScreenHeight = 1024, 768
				buf += 4
			} else if match("800") {
				s.ScreenWidth, s.ScreenHeight = 800, 600
				buf += 3
			} else if match("400") {
				s.ScreenWidth, s.ScreenHeight = 400, 300
				buf += 3
			} else if match("320") {
				s.ScreenWidth, s.ScreenHeight = 320, 240
				buf += 3
			} else {
				break
			}
		} else if match("value") || s.scriptAt(buf) == 'g' || s.scriptAt(buf) == 'G' {
			if s.scriptAt(buf) == 'g' || s.scriptAt(buf) == 'G' {
				buf++
			} else {
				buf += 5
			}
			s.scriptSkipSpace(&buf)
			s.GlobalVariableBorder = readDigits()
		} else if s.scriptAt(buf) == 'v' || s.scriptAt(buf) == 'V' {
			buf++
			s.scriptSkipSpace(&buf)
			s.VariableRange = readDigits()
		} else if s.scriptAt(buf) == 's' || s.scriptAt(buf) == 'S' {
			buf++
			if c := s.scriptAt(buf); c < '0' || c > '9' {
				break
			}
			s.ScreenWidth = readDigits()
			for {
				c := s.scriptAt(buf)
				if c != ',' && c != ' ' && c != '\t' {
					break
				}
				buf++
			}
			s.ScreenHeight = readDigits()
		} else if s.scriptAt(buf) == 'l' || s.scriptAt(buf) == 'L' {
			buf++
			s.scriptSkipSpace(&buf)
			for c := s.scriptAt(buf); c >= '0' && c <= '9'; c = s.scriptAt(buf) {
				buf++
			}
		} else if s.scriptAt(buf) != ',' {
			break
		}

		s.scriptSkipSpace(&buf)
		if !configFlag && s.scriptAt(buf) != ',' {
			break
		}
		if s.scriptAt(buf) == ',' {
			buf++
		}
	}
}

// scriptLabelScript 对应 ScriptHandler::labelScript。
func (s *Script) scriptLabelScript() {
	labelCounter := -1
	currentLine := 0
	buf := 0
	s.LabelInfo = make([]LabelInfo, s.NumOfLabels+1)

	for buf < s.ScriptBufferLength {
		s.scriptSkipSpace(&buf)
		if s.scriptAt(buf) == '*' {
			for s.scriptAt(buf+1) == '*' {
				buf++
			}
			s.SetCurrent(buf)
			s.ReadLabel()
			labelCounter++
			if labelCounter > s.NumOfLabels {
				break
			}
			sb := s.GetStringBuffer()
			name := ""
			if len(sb) > 1 {
				name = string(sb[1:])
			}
			s.LabelInfo[labelCounter].Name = name
			s.LabelInfo[labelCounter].LabelHeader = buf
			s.LabelInfo[labelCounter].NumOfLines = 1
			s.LabelInfo[labelCounter].StartLine = currentLine
			buf = s.GetNext()
			if s.scriptAt(buf) == 0x0a {
				buf++
				currentLine++
			}
			s.scriptSkipSpace(&buf)
			s.LabelInfo[labelCounter].StartAddress = buf
		} else {
			if labelCounter >= 0 {
				s.LabelInfo[labelCounter].NumOfLines++
			}
			for s.scriptAt(buf) != 0x0a && buf < s.ScriptBufferLength {
				buf++
			}
			buf++
			currentLine++
		}
	}

	// 哨兵：StartAddress = -1 表示没有下一个标签（原版是 NULL）。
	if s.NumOfLabels < len(s.LabelInfo) {
		s.LabelInfo[s.NumOfLabels].StartAddress = -1
	}
}

// scriptFindLabel 对应 ScriptHandler::findLabel。
func (s *Script) scriptFindLabel(label string) int {
	b := []byte(label)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	capitalLabel := string(b)
	for i := 0; i < s.NumOfLabels && i < len(s.LabelInfo); i++ {
		if s.LabelInfo[i].Name == capitalLabel {
			return i
		}
	}
	s.ErrorAndExit(fmt.Sprintf("Label \"%s\" is not found.", label))
	return -1
}

// scriptCheckComma 对应 ScriptHandler::checkComma。
func (s *Script) scriptCheckComma(buf int) int {
	s.scriptSkipSpace(&buf)
	if s.scriptAt(buf) == ',' {
		s.EndStatus |= EndComma
		buf++
		s.scriptSkipSpace(&buf)
	}
	return buf
}

// scriptParseStr 对应 ScriptHandler::parseStr。
func (s *Script) scriptParseStr(buf *int) {
	s.scriptSkipSpace(buf)

	ch := s.scriptAt(*buf)
	if ch == '(' {
		(*buf)++
		s.scriptParseStr(buf)
		s.scriptSkipSpace(buf)
		if s.scriptAt(*buf) != ')' {
			s.ErrorAndExit("parseStr: missing ')'.")
		}
		(*buf)++

		if s.FindAndAddLog(&s.LogInfo[FileLog], string(s.StrStringBuffer), false) != nil {
			s.scriptParseStr(buf)
			tmp := append([]byte(nil), s.StrStringBuffer...)
			s.scriptParseStr(buf)
			s.StrStringBuffer = append(s.StrStringBuffer[:0], tmp...)
		} else {
			s.scriptParseStr(buf)
			s.scriptParseStr(buf)
		}
		s.CurrentVariable.Type |= VarConst
	} else if ch == '$' {
		(*buf)++
		no := s.ParseInt(buf)
		vd := s.GetVariableData(no)
		s.StrStringBuffer = append(s.StrStringBuffer[:0], vd.Str...)
		s.CurrentVariable.Type = VarStr
		s.CurrentVariable.VarNo = no
	} else if ch == '`' {
		// ENABLE_1BYTE_CHAR：反引号文本，原版把起始反引号也保存进字符串。
		s.StrStringBuffer = s.StrStringBuffer[:0]
		s.StrStringBuffer = append(s.StrStringBuffer, s.scriptAt(*buf))
		(*buf)++
		for {
			ch = s.scriptAt(*buf)
			if ch == '`' || ch == 0x0a || ch == 0 {
				break
			}
			s.StrStringBuffer = append(s.StrStringBuffer, ch)
			(*buf)++
		}
		if s.scriptAt(*buf) == '`' {
			(*buf)++
		}
		s.CurrentVariable.Type |= VarConst
		s.EndStatus |= End1ByteChar
	} else if ch == '"' {
		(*buf)++
		s.StrStringBuffer = s.StrStringBuffer[:0]
		for {
			ch = s.scriptAt(*buf)
			if ch == '"' || ch == 0x0a || ch == 0 {
				break
			}
			s.StrStringBuffer = append(s.StrStringBuffer, ch)
			(*buf)++
		}
		if s.scriptAt(*buf) == '"' {
			(*buf)++
		}
		s.CurrentVariable.Type |= VarConst
	} else if ch == '#' { // 颜色
		s.StrStringBuffer = s.StrStringBuffer[:0]
		for i := 0; i < 7; i++ {
			s.StrStringBuffer = append(s.StrStringBuffer, s.scriptAt(*buf))
			(*buf)++
		}
		s.CurrentVariable.Type = VarNone
	} else if ch == '*' { // 标签
		s.StrStringBuffer = s.StrStringBuffer[:0]
		s.StrStringBuffer = append(s.StrStringBuffer, s.scriptAt(*buf))
		(*buf)++
		s.scriptSkipSpace(buf)
		ch = s.scriptAt(*buf)
		for (ch >= 'a' && ch <= 'z') ||
			(ch >= 'A' && ch <= 'Z') ||
			(ch >= '0' && ch <= '9') ||
			ch == '_' {
			if ch >= 'A' && ch <= 'Z' {
				ch += 'a' - 'A'
			}
			s.StrStringBuffer = append(s.StrStringBuffer, ch)
			(*buf)++
			ch = s.scriptAt(*buf)
		}
		s.CurrentVariable.Type |= VarConst
	} else { // 字符串别名
		aliasBuf := make([]byte, 0, 512)
		firstFlag := true
		for {
			if len(aliasBuf) == 511 {
				break
			}
			ch = s.scriptAt(*buf)
			if (ch >= 'a' && ch <= 'z') ||
				(ch >= 'A' && ch <= 'Z') ||
				ch == '_' {
				if ch >= 'A' && ch <= 'Z' {
					ch += 'a' - 'A'
				}
				firstFlag = false
				aliasBuf = append(aliasBuf, ch)
			} else if ch >= '0' && ch <= '9' {
				if firstFlag {
					s.ErrorAndExit("parseStr: number is not allowed for the first letter of str alias.")
				}
				firstFlag = false
				aliasBuf = append(aliasBuf, ch)
			} else {
				break
			}
			(*buf)++
		}

		if len(aliasBuf) == 0 {
			s.StrStringBuffer = s.StrStringBuffer[:0]
			s.CurrentVariable.Type = VarNone
			return
		}

		var found *Alias
		for i := range s.StrAliases {
			if s.StrAliases[i].Alias == string(aliasBuf) {
				found = &s.StrAliases[i]
				break
			}
		}
		if found == nil {
			core.Logf("can't find str alias for %s...\n", string(aliasBuf))
			panic(&FatalError{Message: "can't find str alias for " + string(aliasBuf)})
		}
		s.StrStringBuffer = append(s.StrStringBuffer[:0], found.Str...)
		s.CurrentVariable.Type |= VarConst
	}
}

// ParseInt 对应 ScriptHandler::parseInt。
func (s *Script) ParseInt(buf *int) int {
	ret := 0

	s.scriptSkipSpace(buf)

	ch := s.scriptAt(*buf)
	if ch == '%' {
		(*buf)++
		s.CurrentVariable.VarNo = s.ParseInt(buf)
		s.CurrentVariable.Type = VarInt
		return s.GetVariableData(s.CurrentVariable.VarNo).Num
	} else if ch == '?' {
		var av ArrayVariable
		s.CurrentVariable.VarNo = s.scriptParseArray(buf, &av)
		s.CurrentVariable.Type = VarArray
		s.CurrentVariable.Array = av
		root, index := s.scriptArrayIndex(s.CurrentVariable.VarNo, s.CurrentVariable.Array, 0)
		return root.Data[index]
	}

	aliasBuf := make([]byte, 0, 256)
	aliasNo := 0
	directNumFlag := false
	numAliasFlag := false

	bufStart := *buf
	for {
		ch = s.scriptAt(*buf)
		if (ch >= 'a' && ch <= 'z') ||
			(ch >= 'A' && ch <= 'Z') ||
			ch == '_' {
			if ch >= 'A' && ch <= 'Z' {
				ch += 'a' - 'A'
			}
			if directNumFlag {
				break
			}
			numAliasFlag = true
			if len(aliasBuf) < 255 {
				aliasBuf = append(aliasBuf, ch)
			}
		} else if ch >= '0' && ch <= '9' {
			if !numAliasFlag {
				directNumFlag = true
			}
			if directNumFlag {
				aliasNo = aliasNo*10 + int(ch-'0')
			} else if len(aliasBuf) < 255 {
				aliasBuf = append(aliasBuf, ch)
			}
		} else {
			break
		}
		(*buf)++
	}

	if *buf-bufStart == 0 {
		s.CurrentVariable.Type = VarNone
		return 0
	}

	// 解析数字别名。
	if numAliasFlag {
		found := false
		for i := range s.NumAliases {
			if s.NumAliases[i].Alias == string(aliasBuf) {
				aliasNo = s.NumAliases[i].Num
				found = true
				break
			}
		}
		if !found {
			s.CurrentVariable.Type = VarNone
			*buf = bufStart
			return 0
		}
	}
	s.CurrentVariable.Type = VarInt | VarConst
	ret = aliasNo

	s.scriptSkipSpace(buf)
	return ret
}

// ParseIntExpression 对应 ScriptHandler::parseIntExpression。
func (s *Script) ParseIntExpression(buf *int) int {
	var num [3]int
	var op [2]int

	s.scriptSkipSpace(buf)

	s.scriptReadNextOp(buf, nil, &num[0])

	s.scriptReadNextOp(buf, &op[0], &num[1])
	if op[0] == scriptOpInvalid {
		return num[0]
	}

	for {
		s.scriptReadNextOp(buf, &op[1], &num[2])
		if op[1] == scriptOpInvalid {
			break
		}
		if op[0]&0x04 == 0 && op[1]&0x04 != 0 { // op[1] 优先级更高
			num[1] = s.scriptCalcArithmetic(num[1], op[1], num[2])
		} else {
			num[0] = s.scriptCalcArithmetic(num[0], op[0], num[1])
			op[0] = op[1]
			num[1] = num[2]
		}
	}
	return s.scriptCalcArithmetic(num[0], op[0], num[1])
}

// scriptReadNextOp 对应 ScriptHandler::readNextOp。
func (s *Script) scriptReadNextOp(buf *int, op *int, num *int) {
	minusFlag := false
	s.scriptSkipSpace(buf)
	bufStart := *buf

	if op != nil {
		ch := s.scriptAt(*buf)
		if ch == '+' {
			*op = scriptOpPlus
		} else if ch == '-' {
			*op = scriptOpMinus
		} else if ch == '*' {
			*op = scriptOpMult
		} else if ch == '/' {
			*op = scriptOpDiv
		} else if ch == 'm' &&
			s.scriptAt(*buf+1) == 'o' &&
			s.scriptAt(*buf+2) == 'd' &&
			(s.scriptAt(*buf+3) == ' ' ||
				s.scriptAt(*buf+3) == '\t' ||
				s.scriptAt(*buf+3) == '$' ||
				s.scriptAt(*buf+3) == '%' ||
				s.scriptAt(*buf+3) == '?' ||
				(s.scriptAt(*buf+3) >= '0' && s.scriptAt(*buf+3) <= '9')) {
			*op = scriptOpMod
		} else {
			*op = scriptOpInvalid
			return
		}
		if *op == scriptOpMod {
			*buf += 3
		} else {
			(*buf)++
		}
		s.scriptSkipSpace(buf)
	}

	s.scriptSkipSpace(buf)
	if s.scriptAt(*buf) == '-' {
		minusFlag = true
		(*buf)++
		s.scriptSkipSpace(buf)
	}

	if s.scriptAt(*buf) == '(' {
		(*buf)++
		*num = s.ParseIntExpression(buf)
		if minusFlag {
			*num = -*num
		}
		s.scriptSkipSpace(buf)
		if s.scriptAt(*buf) != ')' {
			s.ErrorAndExit("Missing ')' in expression")
		}
		(*buf)++
	} else {
		*num = s.ParseInt(buf)
		if minusFlag {
			*num = -*num
		}
		if s.CurrentVariable.Type == VarNone {
			if op != nil {
				*op = scriptOpInvalid
			}
			*buf = bufStart
		}
	}
}

// scriptCalcArithmetic 对应 ScriptHandler::calcArithmetic。
func (s *Script) scriptCalcArithmetic(num1, op, num2 int) int {
	ret := 0
	switch op {
	case scriptOpPlus:
		ret = num1 + num2
	case scriptOpMinus:
		ret = num1 - num2
	case scriptOpMult:
		ret = num1 * num2
	case scriptOpDiv:
		ret = num1 / num2
	case scriptOpMod:
		ret = num1 % num2
	}
	s.CurrentVariable.Type = VarInt | VarConst
	return ret
}

// scriptParseArray 对应 ScriptHandler::parseArray。
func (s *Script) scriptParseArray(buf *int, array *ArrayVariable) int {
	s.scriptSkipSpace(buf)

	(*buf)++ // 跳过 '?'
	no := s.ParseInt(buf)

	s.scriptSkipSpace(buf)
	array.NumDim = 0
	for s.scriptAt(*buf) == '[' && array.NumDim < 20 {
		(*buf)++
		array.Dim[array.NumDim] = s.ParseIntExpression(buf)
		array.NumDim++
		s.scriptSkipSpace(buf)
		if s.scriptAt(*buf) != ']' {
			s.ErrorAndExit("parseArray: missing ']'.")
		}
		(*buf)++
	}
	for i := array.NumDim; i < 20; i++ {
		array.Dim[i] = 0
	}
	return no
}

// scriptArrayIndex 对应 ScriptHandler::getArrayPtr，返回数组和下标。
func (s *Script) scriptArrayIndex(no int, array ArrayVariable, offset int) (*ArrayVariable, int) {
	av := s.RootArrayVariable
	for av != nil {
		if av.No == no {
			break
		}
		av = av.Next
	}
	if av == nil {
		s.ErrorAndExit("Array No. is not declared.")
	}

	dim := 0
	i := 0
	for i = 0; i < av.NumDim; i++ {
		if av.Dim[i] <= array.Dim[i] {
			s.ErrorAndExit("dim[i] <= array.dim[i].")
		}
		dim = dim*av.Dim[i] + array.Dim[i]
	}
	// 原版在这里直接访问 dim[i-1]；NumDim 为 0 时跳过检查避免越界。
	if i > 0 && av.Dim[i-1] <= array.Dim[i-1]+offset {
		s.ErrorAndExit("dim[i-1] <= array.dim[i-1] + offset.")
	}
	return av, dim + offset
}

// DeclareDim 对应 ScriptHandler::declareDim。
func (s *Script) DeclareDim() {
	s.CurrentScript = s.NextScript
	buf := s.CurrentScript

	if s.CurrentArrayVariable != nil {
		s.CurrentArrayVariable.Next = &ArrayVariable{}
		s.CurrentArrayVariable = s.CurrentArrayVariable.Next
	} else {
		s.RootArrayVariable = &ArrayVariable{}
		s.CurrentArrayVariable = s.RootArrayVariable
	}

	var array ArrayVariable
	s.CurrentArrayVariable.No = s.scriptParseArray(&buf, &array)

	dim := 1
	s.CurrentArrayVariable.NumDim = array.NumDim
	for i := 0; i < array.NumDim; i++ {
		s.CurrentArrayVariable.Dim[i] = array.Dim[i] + 1
		dim *= array.Dim[i] + 1
	}
	s.CurrentArrayVariable.Data = make([]int, dim)

	s.NextScript = buf
}

// ReadVariable 对应 ScriptHandler::readVariable。
func (s *Script) ReadVariable(rereadFlag bool) {
	s.EndStatus = EndNone
	s.CurrentVariable.Type = VarNone
	if rereadFlag {
		s.NextScript = s.CurrentScript
	}
	s.CurrentScript = s.NextScript
	buf := s.CurrentScript

	s.scriptSkipSpace(&buf)

	ptrFlag := false
	ch := s.scriptAt(buf)
	if ch == 'i' || ch == 's' {
		ptrFlag = true
		buf++
	}

	ch = s.scriptAt(buf)
	if ch == '%' {
		buf++
		s.CurrentVariable.VarNo = s.ParseInt(&buf)
		s.CurrentVariable.Type = VarInt
	} else if ch == '?' {
		var av ArrayVariable
		s.CurrentVariable.VarNo = s.scriptParseArray(&buf, &av)
		s.CurrentVariable.Type = VarArray
		s.CurrentVariable.Array = av
	} else if ch == '$' {
		buf++
		s.CurrentVariable.VarNo = s.ParseInt(&buf)
		s.CurrentVariable.Type = VarStr
	}

	if ptrFlag {
		s.CurrentVariable.Type |= VarPtr
	}

	s.NextScript = s.scriptCheckComma(buf)
}
