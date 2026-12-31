// Package game 是 OpenShiina native 层游戏元数据/配置运行时在 Kizuna 里的 Go 端口。
//
// 它负责“启动一个 ShiinaRio 游戏前必须知道的事”，而不负责脚本解释器或渲染：
//
//   - GameData：扫描游戏目录里的 .WAR，按脚本使用的 Windows 风格路径（大小写不敏感、
//     反斜杠/正斜杠都认）查找文件；解析 RIO.INI / 旧式引擎 INI；处理 00DD/00DF 的
//     归档挂载；寻找游戏藏在归档里的 exe 副本。多碟游戏可用 OpenGameDataWithExtras
//     把额外资源目录一并建索引；Close 释放底层归档句柄。
//   - GameSetup：从 RIO.INI 读引擎版本、起始脚本、窗口尺寸，并给出存档目录名。
//   - SchemeDetector：当游戏 exe 不在 GameMap 里时，用已知文件头（S25/OggS/RIFF）
//     逐个尝试候选解密方案，返回能把样本全部解对的方案。
//   - TranslationTables：translation/ 下 text.tsv、names.tsv、strings.tsv 的解析、
//     按文件名折叠分组、应用到 Shift-JIS 剧本，以及运行期重载语义。
//
// 归档读取被刻意收窄为 Archive / ArchiveEntry / ArchiveOpener 三个接口：本包不依赖
// WARC 容器、密钥或 FormatManager 类型，后续接 WARC 时只需实现一个适配器。
// 除标准库外只使用本模块已有的 core/textcodec（Windows CP932 码表）。
package game
