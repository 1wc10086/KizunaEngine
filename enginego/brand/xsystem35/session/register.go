// 品牌注册：把 xsystem35 的 VM 挂进 Kizuna 的引擎注册表。
package session

import (
	"kizuna/enginego/brand/xsystem35/ald"
	"kizuna/enginego/brand/xsystem35/engine"
	"kizuna/enginego/brand/xsystem35/sound"
	"kizuna/enginego/core"
)

type brand struct{}

func init() { core.Register(brand{}) }

func (brand) ID() string   { return "xsystem35" }
func (brand) Name() string { return "System35 (Alice Soft)" }

func (brand) Detect(dir string) bool {
	_, ok := ald.FindGameDir(dir)
	return ok
}

func (brand) New() core.Engine {
	e := engine.New()
	// 音频控制层在 session 装配：engine 只依赖 MusicEngine 接口，
	// sound 反向依赖 engine 的事件类型，两者由这里接线避免循环导入。
	e.Music = sound.NewManager()
	return e
}
