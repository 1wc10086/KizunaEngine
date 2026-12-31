package session

import (
	"kizuna/enginego/brand/systemnnn/layout"
	"kizuna/enginego/core"
)

// brand 是 SystemNNN 在引擎注册表里的条目。
//
// Detect 只做浅层目录探测（spt/sys.spt），不打开归档、不解析配置：
// 库扫描会对成百上千个目录调用它，任何 IO 放大都会拖慢整个列表。
type brand struct{}

func init() { core.Register(brand{}) }

func (brand) ID() string   { return "systemnnn" }
func (brand) Name() string { return "SystemNNN" }
func (brand) Detect(dir string) bool {
	_, ok := layout.FindDataRoot(dir)
	return ok
}
func (brand) New() core.Engine { return New() }
