// 模块注册表：modules/modules.c 的移植。
//
// 上游把一个静态 Module 数组按 DLL 名匹配，再用二分查找把 .ain 里的函数名
// 解析成 C 函数指针。Go 里每个模块文件在 init() 里 registerModule 自己，
// 注册表用 map 按名字查找（与排序后二分等价，且不依赖注册顺序）。
package engine

import "strings"

// ModuleFunc 对应上游 ModuleFunc。
type ModuleFunc struct {
	Name  string
	Entry func(*Engine)
}

// Module 对应上游 Module。
type Module struct {
	Name  string
	Funcs []ModuleFunc
	Reset func(*Engine)
}

var moduleRegistry = map[string]*Module{}

// registerModule 由各 mod_*.go 的 init 调用。重名时保留先注册的模块
// （与上游数组里第一个匹配项一致）。
func registerModule(m Module) {
	key := strings.ToLower(m.Name)
	if _, exists := moduleRegistry[key]; exists {
		return
	}
	mod := m
	moduleRegistry[key] = &mod
}

// resolveModule 对应上游 resolve_module：把 DLL 的函数表接到 Go 实现。
func resolveModule(dll *DLLInfo) {
	if len(dll.Functions) == 0 {
		return
	}
	mod, ok := moduleRegistry[strings.ToLower(dll.Name)]
	if !ok {
		// 未知模块不是致命错误：游戏可能带着本引擎不支持的扩展 DLL。
		// 保留函数签名的空实现，脚本调用时会得到 no-op（与上游 WARNING 一致）。
		logUnknownModule(dll.Name)
		return
	}
	for i := range dll.Functions {
		f := &dll.Functions[i]
		for j := range mod.Funcs {
			if mod.Funcs[j].Name == f.Name {
				f.Entry = mod.Funcs[j].Entry
				break
			}
		}
		if f.Entry == nil {
			logUnknownFunction(mod.Name, f.Name)
		}
	}
	dll.Reset = mod.Reset
}

// logUnknownModule/logUnknownFunction 走独立函数，便于测试时替换成断言。
var logUnknownModule = func(name string) {}
var logUnknownFunction = func(module, fn string) {}
