package state

import (
	"strings"

	"kizuna/enginego/brand/minori/format"
)

// ScriptFacts 是一个脚本里与“是否通关”有关的事实。
//
// 原程序在标题画面查的是脚本自己写下的全局标记，名字因作品而异（XXX_CLEAR、
// 结局脚本末尾的作品标记）。这里不按作品名写死，而是从脚本结构推导：
// 既没有 .chain 又放了片尾的脚本才是结局脚本。
type ScriptFacts struct {
	// Ending 表示这是结局脚本：不再 chain 到下一个脚本，并且放了片尾
	// （.movie / .movie2 / .endScroll）。
	Ending bool
	// SetGlobals 是写成非零（或非字面量）的全局变量名，已转小写。
	SetGlobals []string
}

// ScriptFactsFromIR 从一个脚本里提取通关判断需要的事实。
//
// 结局脚本的判据是“放了片尾且不再 chain”：bad end 只停音乐就 end，
// 不算通关；章节脚本会 chain 到下一章，即使中途出现影片也不算。
func ScriptFactsFromIR(ir *format.ScriptIR) ScriptFacts {
	if ir == nil {
		return ScriptFacts{}
	}
	chains, credits := false, false
	var setGlobals []string
	for i := range ir.Nodes {
		node := &ir.Nodes[i]
		switch node.Kind.Tag {
		case format.NodeKindChain:
			chains = true
		case format.NodeKindMovie, format.NodeKindEndScroll:
			credits = true
		case format.NodeKindSetGlobal:
			if assign := node.Kind.SetGlobal; assign != nil {
				zero := assign.Value.Tag == format.AssignSimple &&
					assign.Value.Simple.Tag == format.ArgInt &&
					assign.Value.Simple.Int == 0
				if !zero {
					setGlobals = append(setGlobals, strings.ToLower(assign.Var))
				}
			}
		}
	}
	return ScriptFacts{Ending: credits && !chains, SetGlobals: setGlobals}
}

// EndingFlags 汇总出真正的结局标记（小写）。
//
// 只出现在结局脚本里的全局才算结局标记：章节里也会写的变量
// （如 EYE_SEQ_DEFAULT）必须排除，否则任意一个普通变量都会让
// “已通关”误判。
func EndingFlags(facts []ScriptFacts) map[string]struct{} {
	inEnding := make(map[string]struct{})
	elsewhere := make(map[string]struct{})
	for _, fact := range facts {
		target := elsewhere
		if fact.Ending {
			target = inEnding
		}
		for _, name := range fact.SetGlobals {
			target[strings.ToLower(name)] = struct{}{}
		}
	}
	out := make(map[string]struct{}, len(inEnding))
	for name := range inEnding {
		if _, also := elsewhere[name]; !also {
			out[name] = struct{}{}
		}
	}
	return out
}

// Nonzero 复刻原程序的字符串数值判断：能解析成整数且不为 0 才算真。
func Nonzero(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	var n int64
	negative := false
	for i, r := range value {
		if i == 0 && (r == '+' || r == '-') {
			negative = r == '-'
			continue
		}
		if r < '0' || r > '9' {
			return false
		}
		n = n*10 + int64(r-'0')
	}
	if negative {
		n = -n
	}
	return n != 0
}

// HasRouteClear 报告进度里有没有非 OP_CLEAR 的 XXX_CLEAR。
func HasRouteClear(progress map[string]string) bool {
	for key, value := range progress {
		upper := strings.ToUpper(key)
		if strings.HasSuffix(upper, "_CLEAR") && upper != "OP_CLEAR" && Nonzero(value) {
			return true
		}
	}
	return false
}

// HasAnyFlag 报告进度里有没有任何非零全局；没有就不必扫脚本。
func HasAnyFlag(progress map[string]string) bool {
	for _, value := range progress {
		if Nonzero(value) {
			return true
		}
	}
	return false
}

// HasEndingFlag 报告进度里有没有已写下的结局标记。
func HasEndingFlag(progress map[string]string, flags map[string]struct{}) bool {
	for key, value := range progress {
		if !Nonzero(value) {
			continue
		}
		if _, ok := flags[strings.ToLower(key)]; ok {
			return true
		}
	}
	return false
}
