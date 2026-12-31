package format

import (
	"kizuna/enginego/brand/yuris/diag"
)

// Decode 从解密后的区段按契约切片，并用 table 把指令序号翻成命令名。
//
// 这是 CP932 兼容包装：参考实现的 `ystb::decode` 需要 codec 参数并**传播**
// 标签解码错误，Go 侧对应的严格入口是 DecodeWithCodec。保留本函数是因为
// 既有调用点只关心 CP932（原版默认），不应被迫改签名。
//
// 任何序号越界（>= 表条数）= fmt.ybn.opcode Fatal。
func Decode(segs *Segments, scriptID uint32, table *CommandTable, origin string) (DecodedScript, diag.Diag) {
	return DecodeWithCodec(segs, scriptID, table, CodecCp932, origin)
}

// DecodeWithCodec 是参考实现 `ystb::decode(segs, script_id, table, codec, origin)`
// 的 Go 形态：codec 用于解码标签引用文本（GO/GOSUB 的 `#=` 实参）。
//
// 为什么必须传 codec 而不能内部固定 CP932：汉化补丁把整包文本换成 GBK/Big5
// 后，标签名也是该编码的字节。用 CP932 解 GBK 标签名会得到另一串字符
// （或直接非法），静态标签表就此失配 —— 上层看到的症状是"标签不存在"，
// 根因却是解码器选错。所以这里和参考实现一样**严格解码并向上传播错误**，
// 不吞成"原始字节"，否则错误会被伪装成数据问题。
//
// 错误偏移与 Rust 同口径：标签解码失败的 `at_data` 偏移是**相对该标签名
// 载荷**（`inner`）的字节下标，而不是整个参数数据区的绝对偏移。
func DecodeWithCodec(segs *Segments, scriptID uint32, table *CommandTable, codec Codec, origin string) (DecodedScript, diag.Diag) {
	var out DecodedScript
	out.ScriptID = scriptID
	// 与 selfCheck 同口径：count × 4 用 uint64 求，最后与 len(inst) 比较。
	// 先转 int 在 32 位目标上会得到负数，`instBytes > len(inst)` 恒假，
	// 错误指令数就滑进下面的循环上界（Rust 的 usize 比较不会）。
	countU := uint64(segs.Count)
	instBytes := countU * 4
	if instBytes > uint64(len(segs.Inst)) {
		return out, Count(origin, 8, fmtCountNeeds(countU, instBytes, len(segs.Inst)))
	}
	// instBytes ≤ len(inst) ⇒ count 转 int 一定非负。
	count := int(countU)
	// 命令名 → 序号：**首次出现为准**，与 CommandTable.IndexOf 的 position 等价。
	byName := make(map[string]int, len(table.Commands))
	for index := range table.Commands {
		if _, ok := byName[table.Commands[index].Name]; !ok {
			byName[table.Commands[index].Name] = index
		}
	}
	out.Groups = make([]Group, 0, min(count, 4096))
	argAt := 0
	for index := 0; index < count; index++ {
		base := index * 4
		opcode := segs.Inst[base]
		argc := int(segs.Inst[base+1])
		name, ok := table.nameOfOK(int(opcode))
		if !ok {
			return out, diag.AtData(diag.Fatal(diag.CodeYbnOpcode, diag.BoundaryFormat), origin, index,
				"指令 %d 的序号 %d 超出 ysc 表（共 %d 条）", index, opcode, table.Len())
		}
		// 窗口累计按 uint64 求，再与索引区长度比较。逐项对应参考实现的
		// `argc.checked_mul(12).and_then(|n| arg_at.checked_add(n))`：
		// argc ≤ 255 使 `argc × 12` 永不可能溢出 uint64，但保留回绕判定是
		// 为了与 Rust 的 fmt.limit 分支同码（argAt 逼近 2^64 时才可能触发，
		// 实际内存下不可达）。32 位目标上先转 int 会让负长度绕过下面这道闸。
		window := uint64(argc) * 12
		need := uint64(argAt) + window
		if need < window {
			return out, Limit(origin, argAt, "参数窗口累计")
		}
		if need > uint64(len(segs.ArgsIndex)) {
			return out, diag.AtData(diag.Fatal(diag.CodeYbnArgs, diag.BoundaryFormat), origin, argAt,
				"指令 %d（%s）的参数窗口越界: 索引区共 %d 字节", index, name, len(segs.ArgsIndex))
		}
		windows := make([]Window, 0, argc)
		for i := 0; i < argc; i++ {
			var w Window
			copy(w.Bytes[:], segs.ArgsIndex[argAt:argAt+12])
			windows = append(windows, w)
			argAt += 12
		}
		if d := collectLabelRefs(codec, byName, table, name, windows, uint32(index),
			segs.ArgsData, origin, &out.Labels); d.Code != "" {
			return out, d
		}
		out.Groups = append(out.Groups, Group{Command: name, Windows: windows})
	}
	if argAt != len(segs.ArgsIndex) {
		return out, diag.AtData(diag.Fatal(diag.CodeYbnArgs, diag.BoundaryFormat), origin, argAt,
			"参数索引区剩余 %d 字节未被任何指令消费", len(segs.ArgsIndex)-argAt)
	}
	return out, diag.Diag{}
}

// nameOfOK 报告 index 是否有登记的命令；空名字但下标合法仍是"有命令"。
//
// 不能把"名字为空"当越界：ysc 表里若真有空名字记录（畸形表），那是表的问题；
// 下标越界才是 fmt.ybn.opcode。旧实现把两者混在一起，会把畸形表报成
// "序号超出表范围"，排查方向就错了。
func (t *CommandTable) nameOfOK(index int) (string, bool) {
	if index < 0 || index >= len(t.Commands) {
		return "", false
	}
	return t.Commands[index].Name, true
}

// collectLabelRefs 收集数据驱动的标签引用：凡 ysc 表里名为 `#` 的参数位、
// 且窗口载荷是 `M` 形引号串，即为静态标签引用（`#=名字` 的编译形态）；
// 其余载荷形态（H/V/数值等）= 运行期动态目标，不进引用表。
//
// 按窗口 slot id 索引（不是发射位置）：参数窗口的第 1 个 u16 是 ysc 参数表
// 下标（slot），不是它在指令里的出现位置。证据见参考实现的模块文档
// （ERIS yst00008 的 TASK 窗口 id = 0/34/3/4，第 34 项才是 `#`）。
func collectLabelRefs(codec Codec, byName map[string]int, table *CommandTable, name string,
	windows []Window, groupIndex uint32, argsData []byte, origin string, labels *LabelTable) diag.Diag {
	index, ok := byName[name]
	if !ok || index < 0 || index >= len(table.Commands) {
		return diag.Diag{}
	}
	command := table.Commands[index]
	for _, window := range windows {
		slot := int(U16At(window.Bytes[:], 0))
		if slot >= len(command.Args) {
			continue
		}
		if command.Args[slot].Name != "#" {
			continue
		}
		size := U32At(window.Bytes[:], 4)
		offset := U32At(window.Bytes[:], 8)
		// 长度/偏移必须按**无符号**判定：u32 直接转 int 在 32 位目标（本仓库
		// 确实编 armeabi-v7a）上是负数，会让"整段落在数据区内"的检查恒假，
		// 随后 argsData[offset] 直接 panic —— 那是崩溃而不是跳过。
		_, ok := u32Within(int(offset), size, len(argsData))
		if !ok || size < 5 || argsData[int(offset)] != 'M' {
			continue
		}
		// 'M' 形载荷：'M' + u16 长度 + "…"。size ≥ 5 ⇒ offset+1/+2 可读。
		length := int(U16At(argsData, int(offset)+1))
		start := int(offset) + 3
		end, ok := u32Within(start, uint32(length), len(argsData))
		if !ok || length < 2 || argsData[start] != '"' || argsData[end-1] != '"' {
			continue
		}
		inner := argsData[start+1 : end-1]
		// 标签名按运行编解码器严格解码；失败即上报，不退回原始字节。
		label, d := codec.DecodeStrict(inner, origin)
		if d.Code != "" {
			return d
		}
		labels.Entries = append(labels.Entries, LabelRef{Name: label, Group: groupIndex})
	}
	return diag.Diag{}
}

// decodeLabelName 把标签名按 CP932 宽容解成字符串。
//
// 保留给不做严格解码的旧调用点；新的标签收集路径一律走
// collectLabelRefs 里的严格解码（见 DecodeWithCodec 的说明）。
func decodeLabelName(raw []byte) string {
	return DecodeText(raw)
}
