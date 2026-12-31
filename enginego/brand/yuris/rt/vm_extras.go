package rt

import (
	"kizuna/enginego/brand/yuris/format"
)

// 运行核的补集:剪贴板、逐命令启用表、注册表宿主、域事件出生。
//
// 这些能力在参考实现里分散在 vm.rs 与若干域模块;本移植把它们收敛到一处,
// 让 handlers 只依赖 Vm 自己的字段,不必到处翻包。

// --- 文本 codec(按脚本) ---
//
// scriptTextCodec 返回脚本解释文本用的 codec。
//
// 理想是按脚本取:v555 起同一工程的不同脚本可以来自不同语言变体
// (scenario/ 与 sc_cn_scenario/ 并存)。当前 Go 侧 TableSet 尚未按脚本记录
// codec,因此先用内核 codec;等表头出现该字段时只需在这里分流,调用点不动。
func (v *Vm) scriptTextCodec(scriptID uint32) format.Codec {
	return v.codec
}

// CharCountOf 是按 codec 推进得到的字符数(VARINFO LENGTH / 排版度量用)。
//
// 为什么不能用 len(string):UTF-8 下 ASCII 是 1 字节、汉字 3 字节,直接取长度
// 会让"半角 1 文字"的引擎语义变成 3,字符串截断类命令全部错位。
func CharCountOf(raw []byte, codec format.Codec) int {
	count := 0
	for i := 0; i < len(raw); {
		i += codec.CharLenAt(raw, i)
		count++
	}
	return count
}

// --- 剪贴板 ---

// SetClipboard 写内核剪贴板(CLIPACT 的落点)。
func (v *Vm) SetClipboard(data []byte) { v.clipboard = append([]byte(nil), data...) }

// Clipboard 读内核剪贴板(CLIPINFO 的来源)。
func (v *Vm) Clipboard() []byte { return append([]byte(nil), v.clipboard...) }

// --- 域事件 ---

// emitDomainEvent 发一条 DomainCall 事件。域分类决定宿主把事件路由给哪个域
// (图形/声音/存档/系统),未知命令归 Other。
func (v *Vm) emitDomainEvent(domain Domain, name string, args []ArgValue) {
	v.emit(&VmEvent{
		Kind:     EventDomainCall,
		Frame:    v.frame,
		Name:     name,
		Domain:   domain,
		Args:     args,
		ScriptID: v.currentScript(),
	})
}

// currentScript 返回当前正在执行的脚本号。运行核不在并发环境跑 VM,
// 所以一个当前脚本字段足够,不必把 scriptID 当参数传遍每个 emit。
func (v *Vm) currentScript() uint32 {
	if v.execSlot != nil {
		return v.execSlot.ScriptID
	}
	return 0
}
