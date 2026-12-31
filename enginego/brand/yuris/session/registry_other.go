//go:build !windows

package session

import "kizuna/enginego/brand/yuris/rt"

// newRegistryHost 在非 Windows 目标上返回 nil：官方 REGINFO 是 Windows-only
// （`RegOpenKeyExA`/`RegQueryValueExA`），没有注册表就没有读取能力。VM 在
// nil 宿主下走官方失败分支（0 / 0.0 / 空串），结果确定。
//
// Android/headless 因此保持既有桩语义，不引入任何平台假数据。
func newRegistryHost() rt.RegistryHost { return nil }
