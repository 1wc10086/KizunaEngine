package rt

// 5xx 商业族（500..=555）的 TEXT[FILE,LET,CLEAR] 语义。
//
// 与 0.495 及更早的 TEXT（文本属性设置）**同名不同义**：5xx 的 TEXT 把整份
// 场景文本文件读进一个字符串一维数组，交给剧本 DSL 解释器逐行解析。
// 证据：
//   - 参考 `crates/yu-rt/src/other/handlers/text.rs`（处理体 0x452a0c）；
//   - `crates/yu-rt/src/semantics.rs` 的 `TextMode::FileArray`（只在
//     `is_v555_family_version`，即 500..=555 生效；556/600 与 0.481 保持
//     legacy 属性设置形态）。
//
// 门控**只**用 `v.isCommercial5xx()`（按工程 `ysc.ybn` 头版本），不按参数表
// 里有没有 FILE 猜语义：0.481 的表同样可能带 FILE，但处理体仍是属性设置。

import (
	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// 5xx TEXT[FILE] 的诊断码。
//
// 这两个码在参考实现的 `yu-rt/src/code.rs` 里是 `rt::TEXT_FILE` /
// `rt::TEXT_FILE_LINES`（值逐字相同）。本移植的诊断码表（brand/yuris/diag）
// 不在本次改动范围内，因此按参考码表用字面量：`rt.` 前缀已登记为 "vm" 频道，
// 不会落回兜底频道。后续若把码表收归 diag 包，只需换成常量，值不变。
const (
	scenarioCodeTextFile  = "rt.text.file"
	scenarioCodeTextLines = "rt.text.file.lines"
)

// opTextFile555 实现 5xx 的 `TEXT[FILE, LET, CLEAR]`（参考处理体 0x452a0c）。
//
// 处理次序照参考：
//  1. 按窗口顺序求值：FILE 取字符串（非字符串 → 可恢复诊断并**跳过后续参数**）、
//     LET 取左值、CLEAR 只在值为 1 时为真、其余参数只求值（保持副作用）；
//  2. 没有 FILE（合法形态只有 CLEAR）：清文本缓冲（CLEAR=1 时），返回 0；
//  3. 有 FILE 但缺 LET：先按 CLEAR 清理，再报可恢复的 cmd.slot；
//  4. 路径规范化（ASCII 小写化 + `/`→`\`，双字节前导整对跳过，同官方
//     `FUN_00464dac`）；**不补扩展名**；
//  5. 打不开 → 可恢复诊断 + 返回 -1（本帧让出，pc 已前进，由调用方回退），
//     **不执行 CLEAR**（官方 0x452a0c:61-64 直接 return -1）；
//  6. 打开成功 → 先判 CLEAR（0x452a0c:134-139），再校验 LET 是 STR 一维数组
//     （官方错误号 0x18b14），按 CRLF/CR/LF 切行、每行尾补 0x0D，写入
//     `0..N-1`；元素上限取变量一维长度，越界即停止（不报错）。
//
// `lastScenarioLines` 记的是**切出的总行数**（含末尾两个空元素），与参考
// `last_text_lines = lines.len()` 一致；只有成功装载才写它，失败路径保持原值
// （参考同样不重置）。
func (v *Vm) opTextFile555(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	if v.text == nil {
		v.text = NewTextState(v.scriptTextCodec(st.ScriptID))
	}
	var file []byte
	var haveFile bool
	var target *LValue
	clear := false
	for i := range cmd.Windows {
		w := &cmd.Windows[i]
		if w.Rec.Length == 0 {
			continue
		}
		switch argNameOf(cmd.ParamNames, int(w.Rec.Kind)) {
		case "FILE":
			val, d := v.evalWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			if val.Kind != ValueStr {
				v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeVarType, diag.BoundaryScript),
					"TEXT[FILE] 需要字符串, 得到 %s", val.TypeName()))
				return StepContinue, diag.Diag{}
			}
			file, haveFile = val.Str, true
		case "LET":
			lv, d := v.evalLvalueWindow(st, w)
			if d.Code != "" {
				return StepYield, d
			}
			lv.Var = v.canonicalVar(lv.Var)
			target = &lv
		case "CLEAR":
			// 参考用 `if let Ok(v)`：求值失败被丢弃，不算命令失败。
			if val, d := v.evalWindow(st, w); d.Code == "" {
				n, ok := val.AsInt()
				clear = ok && n == 1
			}
		default:
			// 5xx 表里没有其它参数；若未来追加，求值以保持官方「先装载
			// 全部参数」的副作用。
			_, _ = v.evalWindow(st, w)
		}
	}
	if !haveFile {
		// 只有 CLEAR 的合法形态（参考语料 s205 pc78）。没有 FILE 就没有
		// LET 要做的事；官方在 FILE 分支之外仍会执行 CLEAR。
		if clear {
			v.text.Clear()
		}
		v.emitTextFile555(st, cmd)
		return StepContinue, diag.Diag{}
	}
	if target == nil {
		// 缺 LET 的形态未逐字节取证（语料 TEXT 30 组全部带 LET）。保持参考
		// 行为：先清后报、不打开文件。
		if clear {
			v.text.Clear()
		}
		v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript),
			"TEXT[FILE] 缺 LET 目标(5xx 语义:FILE 必须配 LET)"))
		return StepContinue, diag.Diag{}
	}
	if v.store == nil {
		v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeInternal, diag.BoundaryScript),
			"TEXT[LET] 变量域未初始化(未走 Boot 的最小 VM)"))
		return StepContinue, diag.Diag{}
	}
	path := append([]byte(nil), file...)
	normalizeScenario555Path(path, v.scriptTextCodec(st.ScriptID))
	data, ok := v.openAssetBytes(path)
	if !ok {
		// 官方 0x452a0c:61-64：打开失败直接 return -1，不执行 CLEAR。
		v.emitDiag(diag.WithDetail(diag.Recoverable(scenarioCodeTextFile, diag.BoundaryScript),
			"TEXT[FILE] 打不开 %q(官方处理体返回 -1, 由调用方回退)", string(path)))
		return StepYield, diag.Diag{}
	}
	// 官方 0x452a0c:134-139：文件成功装载后才判 CLEAR。
	if clear {
		v.text.Clear()
	}
	ty, dims, declared := v.varShape(target.Var)
	if !declared {
		v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeVarUndeclared, diag.BoundaryScript),
			"TEXT[LET] 目标未声明 %s", target.Var.Display()))
		return StepContinue, diag.Diag{}
	}
	if ty != ElemStr || len(dims) != 1 {
		v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeVarShape, diag.BoundaryScript),
			"TEXT[LET] 必须是字符串一维数组, 目标 %s = %s%v(官方错误号 0x18b14)",
			target.Var.Display(), ty.String(), dims))
		return StepContinue, diag.Diag{}
	}
	if len(target.Indices) != 0 {
		v.emitDiag(diag.WithDetail(diag.Recoverable(diag.CodeCmdSlot, diag.BoundaryScript),
			"TEXT[LET] 目标带下标(5xx 语义要求整组字符串数组)"))
		return StepContinue, diag.Diag{}
	}
	limit := dims[0]
	lines := scenario555Lines(data)
	v.lastScenarioLines = len(lines)
	// 运行时翻译：文件切好的行在写 LET 之前按显示层字节替换正文 span。
	// 必须在写变量之前完成：下游剧本 lexer/parser 会对数组元素按 codec 的
	// 字节步进切词，译文必须已经是目标 codec 的合法字节。
	lines = v.rewriteScenarioLines(st, path, lines)
	v.emitDiag(diag.WithDetail(diag.New(scenarioCodeTextLines, diag.SeverityVerbose, diag.BoundaryScript),
		"TEXT[FILE] %q: %d 行 → %s (上限 %d)",
		string(path), len(lines), target.Var.Display(), limit))
	for i, line := range lines {
		// 官方：元素索引上限取自变量长度，越界即停止（不报错）。
		if i >= limit {
			break
		}
		if d := v.store.Write(target.Var, []int64{int64(i)}, StrValue(line)); d.Code != "" {
			v.emitDiag(d)
			break
		}
	}
	v.emitTextFile555(st, cmd)
	return StepContinue, diag.Diag{}
}

// emitTextFile555 记一条 TEXT 调用事实。
//
// 参考这里发的是 `VmEvent::SystemCall`（无参数）：5xx TEXT 已在处理体内改写
// 文本缓冲/变量域，属引擎已执行完的系统动作，宿主只读事实。它与 0.495 的
// TEXT（属性设置 → 图形域事件）同名不同义，不能混用 DomainGraphics：
// 图形宿主会把 TEXT 事件当成「切换当前文本层」，那会把 5xx 的 TEXT[FILE]
// 误判成切层。
func (v *Vm) emitTextFile555(st *ExecState, cmd *Cmd) {
	v.emitSystemCall("TEXT", nil)
}

// normalizeScenario555Path 是 5xx `TEXT[FILE]` 的路径规范化（纯函数）。
//
// 官方两段处理共用同一张前导表：`FUN_00464dac` 只把 ASCII `A..Z` 加 0x20、
// 前导字节整对前进 2；处理体 0x452a0c 把 `/` 换成 `\`，同样不碰双字节字符的
// 尾字节。逐字节 `ToLower` / `ReplaceAll("/", "\\")` 会改写 GBK/Big5 尾字节
// （落 0x41..=0x5A 或 0x2F 时），不是官方行为。
//
// UTF-8 是参考实现之外的扩展 codec：按完整字符步进（UTF-8 没有「前导表」
// 概念），非法序列按 1 字节重同步，让后继 ASCII 仍参与规范化。
func normalizeScenario555Path(path []byte, codec format.Codec) {
	for i := 0; i < len(path); {
		b := path[i]
		if b >= 0x80 && codec.IsLead(b) {
			// 官方只看前导表，不校验尾字节；UTF-8 按字符宽度走。
			i += scenario555UnitLen(codec, path, i)
			continue
		}
		if b >= 'A' && b <= 'Z' {
			path[i] = b + 0x20
		} else if b == '/' {
			path[i] = '\\'
		}
		i++
	}
}

// scenario555UnitLen 是「按前导表跳两字节」的步进（UTF-8 走字符宽度）。
//
// 与参考 `scan_unit_len` 同口径：不做尾字节合法性校验，截断的前导也至少
// 前进 1，保证遍历一定终止。
func scenario555UnitLen(codec format.Codec, bytes []byte, i int) int {
	if codec == format.CodecUTF8 {
		if _, width := codec.NextChar(bytes, i); width > 0 {
			return width
		}
		return 1
	}
	if i >= 0 && i < len(bytes) && codec.IsLead(bytes[i]) {
		return 2
	}
	return 1
}

// scenario555Lines 是 5xx `TEXT[FILE]` 的切行规则（纯函数）。
//
// 官方处理体：读入字节 + 追加 CRLF → 按 CRLF / CR / LF 切行 → 每行末尾写
// 0x0D → 写入 LET；循环结束后再对空缓冲写两次（末行后的空行 + 终止空元素）。
// 因此返回值 = 「每条终止符一段（含 0x0D）」+ 两个空串。
func scenario555Lines(data []byte) [][]byte {
	buf := make([]byte, 0, len(data)+2)
	buf = append(buf, data...)
	buf = append(buf, '\r', '\n')
	lines := make([][]byte, 0, 8)
	start := 0
	for i := 0; i < len(buf); {
		switch buf[i] {
		case '\r':
			line := append(append([]byte(nil), buf[start:i]...), 0x0D)
			lines = append(lines, line)
			i++
			if i < len(buf) && buf[i] == '\n' {
				i++
			}
			start = i
		case '\n':
			line := append(append([]byte(nil), buf[start:i]...), 0x0D)
			lines = append(lines, line)
			i++
			start = i
		default:
			i++
		}
	}
	// 最后一个终止符之后的尾段（追加 CRLF 后通常为空）由官方的两次空缓冲
	// 调用覆盖；不把尾段再加一次 0x0D，避免多出一行。
	lines = append(lines, nil, nil)
	return lines
}

// opReturnCode555 是 5xx 的 RETURNCODE（参考处理体 0x44b920/0x44b9e4/0x44b824，
// 三族同型）。
//
// 与 0.495（0x44c390）的差别只在行尾标志：
//   - 旧版：自动模式按 AUTOCLICK/AUTORETURN/AUTOPAGE 追加 'C'/'R'/'P'，手动
//     模式置清屏请求，最后追加 'E'；
//   - 5xx：不追加 C/R/P，**无条件**置清缓冲请求，只追加 'E'。逐字控制由旧代
//     stdlib 的 `es.TX.OUTPUT.LINEEND` 在脚本侧插入。
//
// 该请求在文本任务下次被调度时由释放路径消费。缺这一步会让标志流跨行累加，
// 旧代 stdlib 的逐字符尺寸循环按 `_TEXT_FLAG` 序号扫描时错位/越界。
//
// 行号/voice 的记录与旧版完全相同：唯一窗口的 `kind` 是编译器写入的脚本内文本
// 行计数，`kind|flag<<8` 是 u32 行号（不能截成 u8），打包值 = `line|slot<<16`。
func (v *Vm) opReturnCode555(st *ExecState, cmd *Cmd) (StepOutcome, diag.Diag) {
	if v.text == nil {
		v.text = NewTextState(v.scriptTextCodec(st.ScriptID))
	}
	var lineID, packedLine, nextVoice uint32
	if len(cmd.Windows) > 0 {
		w := &cmd.Windows[0]
		lineID = uint32(w.Rec.Kind) | uint32(w.Rec.Flag)<<8
		packedLine = lineID | uint32(w.Rec.Slot)<<16
		nextVoice = w.Rec.Length
	}
	st.TextLine = int64(int32(packedLine))
	st.NextVoice = int64(int32(nextVoice))
	v.text.ClearPending = true
	v.text.PushFlag(TextFlagEnd)
	v.textLine = st.TextLine
	v.nextVoice = st.NextVoice
	v.emit(&VmEvent{Kind: EventReturnCode, Frame: v.frame, ScriptID: st.ScriptID, PC: cmd.PC, Line: lineID})
	return StepTextYield, diag.Diag{}
}
