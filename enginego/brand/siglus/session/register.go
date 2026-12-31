package session

import (
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

type brand struct{}

func init() { core.Register(brand{}) }

// ID 是协议里的稳定英文标识（Flutter 侧的 brandLabel 会用 l10n 映射成显示名）。
func (brand) ID() string { return "siglus" }

func (brand) Name() string { return "SiglusEngine" }

// Detect 判断目录是否是一部 Siglus 作品：Scene.pck + Gameexe.dat。
// 支持传入发行包外层目录（数据在子层），与品牌内 Open 的解析口径一致，
// 否则深链接/无品牌直开路径会在 Detect 阶段就失败。
func (brand) Detect(dir string) bool {
	_, ok := FindSiglusGameDir(dir)
	return ok
}

func (brand) New() core.Engine { return New() }

// 编译期检查：会话确实实现了 VM 的宿主接口。
var _ vm.Host = (*hostBridge)(nil)
