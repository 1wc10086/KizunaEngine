module kizuna/bridge

go 1.28rc1

// Apple 静态库入口复用工作区的 Go 播放引擎，不需要发布或复制模块。
require kizuna/enginego v0.0.0

require (
	github.com/jfreymuth/oggvorbis v1.0.5 // indirect
	github.com/jfreymuth/vorbis v1.0.2 // indirect
	github.com/yuin/gopher-lua v1.1.1 // indirect
	golang.org/x/image v0.47.0 // indirect
	golang.org/x/sys v0.49.0 // indirect
	golang.org/x/text v0.43.0 // indirect
)

replace kizuna/enginego => ../enginego
