// Package vfs 移植自 Tyranor Next · Minori 的 crates/engine/src：
// vfs.rs、resource.rs、localization.rs、fuyinpak.rs 与 profile.rs。
//
// 它负责：
//   - 按槽位打开 PAZ 归档（v0/v1/v2、明文、外层整文件包裹、分卷）；
//   - 叠加引擎编号补丁包与汉化覆盖层；
//   - 挂载 override 目录、MYS 汉化包与 FUYINPAK 背景补丁；
//   - 缓存脚本、图片、ANI 与 SQZ 帧，并维护字节预算的 LRU；
//   - 从 PAZ 前缀与脚本表推导启动 profile；
//   - 读取游戏自带字体。
//
// 游戏目录始终只读；影片只是从封包物化成 cacheDir 里的普通文件，
// 平台窗口、音频、视频解码与 GPU 渲染都不在本包内。
package vfs
