package rt

// 外置剧本行的运行时翻译重写（对应参考
// `yu-rt/src/other/handlers/text.rs::rewrite_scenario_lines`）。
//
// 必须在写 `LET` 数组之前完成：下游剧本 lexer/parser 会对数组元素按
// `script_codec` 的字节步进切词，译文必须已经是目标 codec 的合法字节
// （CP932 工程可含隧道码，仍是合法双字节步进）。

import (
	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// rewriteScenarioLines 把 `TEXT[FILE]` 切好的行按运行时翻译表重写。
//
// 行号与导出侧一致（`index + 1`）；文件键运行期是归一化反斜杠路径，表查询
// 内部再统一成小写正斜杠。没有条目的行原样保留，但仍推进块注释状态。
//
// 路径解码用显示层 codec（`v.TextCodec()`）而不是执行层：`translate.json`
// 的文件键由导出侧按显示 codec 归一；两者在补丁路线下相同，显式取显示层
// 让「Script != Text」的路线也自洽（此时字面量/call 条目已在装载期跳过）。
func (v *Vm) rewriteScenarioLines(st *ExecState, path []byte, lines [][]byte) [][]byte {
	if v.translation == nil || v.translation.IsEmpty() {
		return lines
	}
	codec := v.TextCodec()
	file := format.NewTextCodecWithTunnel(codec, v.textTunnel).DecodeLossyString(path)
	state := format.ScenarioLexState{}
	out := make([][]byte, 0, len(lines))
	for index, line := range lines {
		lineNo := uint32(index + 1)
		units, ok := v.translation.LookupScenario(file, lineNo)
		if !ok {
			// 该行没有译文，但 `ScanScenarioUnits` 的副作用是推进块注释状态；
			// 返回的 span 本行不用（良性丢弃，不是错误吞掉）。
			_ = format.ScanScenarioUnits(codec, line, &state)
			out = append(out, line)
			continue
		}
		replacements := make([]format.ScenarioReplacement, len(units))
		for i, unit := range units {
			replacements[i] = format.ScenarioReplacement{
				Seq: unit.Seq, Kind: unit.Kind, Name: unit.Name, Bytes: unit.Bytes,
			}
		}
		rewritten, err := format.RewriteScenarioLine(codec, line, &state, replacements)
		if err != nil {
			v.translation.NoteRewriteError()
			v.emitDiag(diag.WithDetail(diag.Recoverable(scenarioCodeTextFile, diag.BoundaryScript),
				"翻译行重写失败 %s line %d: %v(保留原行)", file, lineNo, err))
			out = append(out, line)
			continue
		}
		out = append(out, rewritten)
	}
	return out
}
