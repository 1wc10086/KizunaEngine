package rt

import (
	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// CSV 族（CSV / CSVINFO）。
//
// 两代处理器的行为**按参数表结构**区分,不看版本号:
//   - 0.466 表里有 `LINE`;
//   - 0.479/0.495 表里没有 `LINE`,改用 `DATA`。
//
// 为什么按结构而不是版本:同一版本号在不同工程里可能带不同命令表(SDK 与商业
// 发行版就是两套),版本号不是行为的可靠代理。表里有哪个参数才是直接证据。

func (v *Vm) opCsv(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	var file []byte
	var target *LValue
	var line *int64

	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		name := argNameOf(cmd.ParamNames, int(w.Rec.Kind))
		switch name {
		case "LET":
			lv, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			target = &lv
		case "FILE":
			val, d := v.evalWindow(st, w)
			if d.Code == "" && val.Kind == ValueStr {
				file = append([]byte(nil), val.Str...)
			}
		case "LINE":
			val, d := v.evalWindow(st, w)
			if d.Code == "" {
				n, _ := val.AsInt()
				line = &n
			}
		default:
			// 声明但官方不读的参数:仍要求值一次（副作用必须执行），只是不用。
			_, _ = v.evalWindow(st, w)
		}
	}

	if target == nil {
		v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript), "CSV 缺少 LET 参数"))
		return StepContinue, diag.Diag{}
	}
	if len(file) == 0 {
		v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript), "CSV 缺少 FILE 参数"))
		return StepContinue, diag.Diag{}
	}
	data, ok := v.openAssetBytes(file)
	if !ok {
		// 官方 fopen 失败 ⇒ 返回 -1（本帧让出,不终止脚本）。
		v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeCSV, diag.BoundaryScript),
			"CSV 文件 `%s` 不可读(官方 fopen 失败 ⇒ 返回 -1,本帧让出)", format.DecodeText(file)))
		return StepYield, diag.Diag{}
	}
	cells := parseCsvCellsLined(data, v.codec)
	filtered := cells[:0]
	for _, c := range cells {
		if line == nil || *line <= 0 || int64(c.line) == *line {
			filtered = append(filtered, c)
		}
	}
	return v.writeCsvCells(st, target, filtered, "CSV")
}

// csvCell 是一个单元格 + 其所在的 1 基行号(LINE 过滤用)。
type csvCell struct {
	line int
	data []byte
}

// parseCsvCellsLined 复刻官方解析器(REA `0x43577c`):
//
//   - 先追加 CRLF 再切分（保证末行无终止符时也产出）;
//   - `,` 分隔;`"`/`'` 只保护分隔符,**引号本身保留在单元格里**;
//   - 行首空格/Tab 跳过;
//   - **单引号状态不在行终止复位** —— 官方 `[esp+0x148]` 同样没有清零,
//     这是既有行为,不要"修"成按行复位。
func parseCsvCellsLined(raw []byte, codec format.Codec) []csvCell {
	buf := make([]byte, 0, len(raw)+2)
	buf = append(buf, raw...)
	buf = append(buf, '\r', '\n')

	var cells []csvCell
	pos, fieldStart := 0, 0
	inDouble, inSingle := false, false
	seenNonspace, empty := false, true
	sawComma := false
	line := 1
	for pos < len(buf) {
		ch := buf[pos]
		if ch == ',' && !inDouble && !inSingle {
			cells = append(cells, csvCell{line: line, data: append([]byte(nil), buf[fieldStart:pos]...)})
			pos++
			fieldStart = pos
			seenNonspace, empty, sawComma = false, false, true
			continue
		}
		if ch == '\r' || ch == '\n' {
			advance := 1
			if ch == '\r' && pos+1 < len(buf) && buf[pos+1] == '\n' {
				advance = 2
			}
			if sawComma {
				cells = append(cells, csvCell{line: line, data: append([]byte(nil), buf[fieldStart:pos]...)})
			} else if empty {
				cells = append(cells, csvCell{line: line})
			}
			pos += advance
			fieldStart = pos
			inDouble = false
			// 单引号不复位(见上)。
			seenNonspace, empty, sawComma = false, true, false
			line++
			continue
		}
		if ch == '"' {
			inDouble = !inDouble
			pos++
			continue
		}
		if ch == '\'' {
			inSingle = !inSingle
			pos++
			continue
		}
		if !inDouble && !inSingle && !seenNonspace && (ch == ' ' || ch == '\t') {
			pos++
			fieldStart = pos
			continue
		}
		step := codec.CharLenAt(buf, pos)
		if step > len(buf)-pos {
			step = len(buf) - pos
		}
		pos += step
		seenNonspace, empty = true, false
	}
	return cells
}

// writeCsvCells 把单元格串顺序写入 LET 的字符串数组。
//
// 官方实现在目标数组不够长时会 realloc 扩容;本内核变量域是固定维长,
// 不能静默越界 —— 容量不足时停在最后一个可写单元格并挂一条可恢复诊断
// （脚本继续,不 fatal）。类型不符（官方检查类型字节 == Str）同样报可恢复错误。
func (v *Vm) writeCsvCells(st *ExecState, target *LValue, cells []csvCell, cmdName string) (StepOutcome, diag.Diag) {
	varRef := v.canonicalVar(target.Var)
	slot := v.store.Slot(varRef)
	if slot == nil {
		v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeVarUndeclared, diag.BoundaryScript),
			"%s 目标 %s 未声明", cmdName, varRef.Display()))
		return StepContinue, diag.Diag{}
	}
	if slot.Ty != ElemStr {
		v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeVarType, diag.BoundaryScript),
			"%s 目标 %s 不是字符串变量(官方检查类型并报错)", cmdName, varRef.Display()))
		return StepContinue, diag.Diag{}
	}
	capacity := ElementCount(slot.Dims)
	if capacity < 1 {
		capacity = 1
	}
	total := len(cells)
	for i, cell := range cells {
		if i >= capacity {
			v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeCSV, diag.BoundaryScript),
				"%s 单元格数 %d 超过 LET 容量 %d(官方会扩容;内核固定维长,余下忽略)", cmdName, total, capacity))
			break
		}
		indices, d := flatIndices(slot.Dims, i)
		if d.Code != "" {
			return StepYield, d
		}
		if d := v.store.WriteOwned(varRef, indices, StrValue(cell.data)); d.Code != "" {
			return StepYield, d
		}
	}
	return StepContinue, diag.Diag{}
}

// flatIndices 把连续下标 i 拆成多维下标（列优先,与官方写入顺序一致）。
func flatIndices(dims []int, i int) ([]int64, diag.Diag) {
	if len(dims) == 0 {
		return nil, diag.Diag{}
	}
	out := make([]int64, len(dims))
	rest := i
	for k := len(dims) - 1; k >= 0; k-- {
		n := dims[k]
		if n <= 0 {
			return nil, diag.WithDetail(diag.Fatal(diag.CodeVarDim, diag.BoundaryTable), "维度非正")
		}
		out[k] = int64(rest % n)
		rest /= n
	}
	return out, diag.Diag{}
}

// opCsvinfo 是 CSVINFO:SIZE 计数 / DATA 读入,口径随表结构变化。
//
// 两代处理器按**参数表结构**区分（不看版本号）：
//   - 0.466（表里有 LINE，REA 0x432050）：
//     SIZE=1 单元格计数（LINE>0 只数该 1 基行，空行不计，末行无终止符计入）；
//     SIZE=0 且 LINE 在场：写**行数**（CR/LF 序列数 + 1）；
//     两者都不在场：返回 0。
//   - 0.479/0.495（无 LINE，REA 0x43e660）：
//     DATA=1 把单元格串顺序写入 LET 字符串数组；
//     SIZE=1 计数（不追加 CRLF，末行无终止符的最后一格不计）；
//     两者同时在场：先写单元格再写计数。
func (v *Vm) opCsvinfo(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	hasLine := false
	for _, n := range cmd.ParamNames {
		if n == "LINE" {
			hasLine = true
		}
	}
	var file []byte
	var target *LValue
	sizeFlag, dataFlag := false, false
	var line *int64
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		name := argNameOf(cmd.ParamNames, int(w.Rec.Kind))
		val, d := v.evalWindow(st, w)
		if d.Code != "" {
			return StepYield, d
		}
		switch name {
		case "LET":
			lv, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			lv.Var = v.canonicalVar(lv.Var)
			target = &lv
		case "FILE":
			file = append([]byte(nil), val.CastToStr().Str...)
		case "SIZE":
			sizeFlag = truthyFloat(val)
		case "DATA":
			dataFlag = truthyFloat(val)
		case "LINE":
			n, _ := val.AsInt()
			line = &n
		}
	}
	// 0.466 的纯行数模式：SIZE=0 + LINE 窗口在场。其余无模式 ⇒ 返回 0。
	if !sizeFlag && !dataFlag && !(hasLine && line != nil) {
		return StepContinue, diag.Diag{}
	}
	if len(file) == 0 {
		v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript),
			"CSVINFO 缺少 FILE 参数(%s)", csvCode(dataFlag)))
		return StepContinue, diag.Diag{}
	}
	if target == nil {
		v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript),
			"CSVINFO 缺少 LET 参数"))
		return StepContinue, diag.Diag{}
	}
	raw, ok := v.openAssetBytes(file)
	if !ok {
		v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeCSV, diag.BoundaryScript),
			"CSVINFO 文件 `%s` 不可读(官方 fopen 失败 ⇒ 返回 -1,本帧让出)", format.DecodeText(file)))
		return StepYield, diag.Diag{}
	}
	// DATA 分支先写单元格（官方 DATA 结束跳回 SIZE 分支）。
	if dataFlag {
		cells := parseCsvCellsLined(raw, v.codec)
		if out, d := v.writeCsvCells(st, target, cells, "CSVINFO[DATA]"); d.Code != "" {
			return out, d
		}
	}
	if sizeFlag {
		count := countCsvCells(raw, v.codec, hasLine, line)
		if d := v.WriteLValueOwned(*target, IntValue(int64(count))); d.Code != "" {
			return StepYield, d
		}
	} else if hasLine && line != nil {
		// 0.466 CSVINFO[LINE]（无 SIZE）= 行数。官方把当前行号写回；行号从 1
		// 起，每遇 CR/LF +1。
		lines := csvLineCount(raw)
		if d := v.WriteLValueOwned(*target, IntValue(int64(lines))); d.Code != "" {
			return StepYield, d
		}
	}
	return StepContinue, diag.Diag{}
}

func csvCode(data bool) string {
	if data {
		return "DATA"
	}
	return "SIZE"
}

// csvLineCount 是 0.466 CSVINFO[LINE] 的行数：CR/LF 序列数 + 1。
// 引号内的换行同样计数（官方换行判断在引号判断之前）。
func csvLineCount(raw []byte) int {
	lines := 1
	for pos := 0; pos < len(raw); {
		switch raw[pos] {
		case '\r':
			if pos+1 < len(raw) && raw[pos+1] == '\n' {
				pos += 2
			} else {
				pos++
			}
			lines++
		case '\n':
			pos++
			lines++
		default:
			pos++
		}
	}
	return lines
}

// countCsvCells 的计数口径有两套,由表结构决定:
//
//   - 0.466(有 LINE):不追加 CRLF;每个引号外逗号计 1;每行终止时若有内容计 1,
//     空行计 0;**末行无终止符时计入最后一格**。
//   - 0.479/0.495(无 LINE):不追加 CRLF;末行无终止符的最后一格**不计**。
func countCsvCells(raw []byte, codec format.Codec, lined bool, line *int64) int {
	target := int64(0)
	if line != nil && *line > 0 {
		target = *line
	}
	hit := func(ln int64) bool { return target == 0 || target == ln }

	count := 0
	pos := 0
	inDouble, inSingle := false, false
	seen := false
	cur := int64(1)
	for pos < len(raw) {
		ch := raw[pos]
		if ch == ',' && !inDouble && !inSingle {
			if hit(cur) {
				count++
			}
			pos++
			seen = true
			continue
		}
		if ch == '\r' || ch == '\n' {
			advance := 1
			if ch == '\r' && pos+1 < len(raw) && raw[pos+1] == '\n' {
				advance = 2
			}
			if seen && hit(cur) {
				count++
			}
			pos += advance
			inDouble, inSingle, seen = false, false, false
			cur++
			continue
		}
		// 引号只切换保护状态，**不**置「本行有内容」标志（参考 count_csv_cells /
		// count_csv_cells_0466：两条计数路径的引号分支都只翻转 in_double/in_single，
		// 没有 `seen = true`）。给引号置位会让**仅由引号构成**的行被当成"有内容":
		// 官方 `count_csv_cells("\"\"\r\n")` = 0,置位实现得 1。
		if ch == '"' {
			inDouble = !inDouble
			pos++
			continue
		}
		if ch == '\'' {
			inSingle = !inSingle
			pos++
			continue
		}
		step := codec.CharLenAt(raw, pos)
		if step > len(raw)-pos {
			step = len(raw) - pos
		}
		pos += step
		seen = true
	}
	// 末行无终止符的最后一格:0.466 计入,0.479/0.495 不计。
	if seen && hit(cur) && lined {
		count++
	}
	return count
}
