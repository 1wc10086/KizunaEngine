// 品牌注册：把 Purple SOFTWARE 的 CMVS/CVNS 接入统一的 core.Brand 注册表。
package session

import (
	"kizuna/enginego/brand/cmvs/format"
	"kizuna/enginego/core"
)

// cmvsBrand 与 cvnsBrand 是同一会话的两个注册名：family=0 的游戏走
// "cmvs"（cmd 主机名 CMVS），family=1（2004-2009 前身）走 "cvns"。
// 两者共用同一 Session 实现，只是命令映射与默认槽位不同（见 session.go）。
type cmvsBrand struct{}
type cvnsBrand struct{}

func init() {
	core.Register(cmvsBrand{})
	core.Register(cvnsBrand{})
}

func (cmvsBrand) ID() string   { return "cmvs" }
func (cmvsBrand) Name() string { return "CMVS/CVNS" }

// Detect 按 data/pack/start.ps3|ps2|pss + script.cpz + cmvs.cfg 的组合识别，
// 规则与 format.FindGameDir（照抄 Rust profile/select.rs）保持一致。
func (cmvsBrand) Detect(dir string) bool {
	layout, ok := format.FindGameDir(dir)
	return ok && layout.Family == 0
}

func (cmvsBrand) New() core.Engine { return New() }

func (cvnsBrand) ID() string   { return "cvns" }
func (cvnsBrand) Name() string { return "CMVS/CVNS (CVNS)" }

func (cvnsBrand) Detect(dir string) bool {
	layout, ok := format.FindGameDir(dir)
	return ok && layout.Family == 1
}

func (cvnsBrand) New() core.Engine { return New() }

var (
	_ core.Engine                = (*Session)(nil)
	_ core.OpenerExtras          = (*Session)(nil)
	_ core.Closer                = (*Session)(nil)
	_ core.StepReporter          = (*Session)(nil)
	_ core.TextRunReporter       = (*Session)(nil)
	_ core.NamePrompter          = (*Session)(nil)
	_ core.AudioNotifier         = (*Session)(nil)
	_ core.SerialAudioNotifier   = (*Session)(nil)
	_ core.KeyReceiver           = (*Session)(nil)
	_ core.WheelReceiver         = (*Session)(nil)
	_ core.PlaybackMovieReporter = (*Session)(nil)
	_ core.MovieExposer          = (*Session)(nil)
	_ core.MovieFinisher         = (*Session)(nil)
	_ core.SlotMediaSaver        = (*Session)(nil)
	_ core.Checkpointer          = (*Session)(nil)
)
