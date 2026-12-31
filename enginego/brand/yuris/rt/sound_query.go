package rt

import "strings"

// SOUNDINFO 查询域（对应参考实现 yu-sound 的 QueryField 全集）。
//
// 引擎 SOUNDINFO 处理体的**固定检查顺序**是硬契约:前 7 项(Exist..Pitch)
// 短路,其余按序连续写、后者覆盖前者。查询方(脚本)依赖这个顺序 —— 顺序错
// 会让"同时问 VOLUME 与 FILETYPE"时拿到另一个字段的值。

type SoundQuery int

const (
	SndQueryExist SoundQuery = iota
	SndQueryE
	SndQueryPlay
	SndQueryPause
	SndQueryVolume
	SndQueryPan
	SndQueryPitch
	SndQueryFileType
	SndQueryFile
	SndQueryStart
	SndQueryRestart
	SndQueryEnd
	SndQueryLoop
	SndQueryLoopCount
	SndQueryTime
	SndQueryTotalTime
	SndQueryChannel
	SndQueryBit
	SndQuerySampling
	SndQueryDataLeft
	SndQueryDataRight
	SndQueryCodec
	// SndQueryCount 是字段总数(位集大小上界)。
	SndQueryCount
)

// soundQueryName 把参数名解析成查询字段;未登记返回 false。
// `SAMPLING` 与 `SAMPLE` 是同义(官方两个名字都认)。
func soundQueryName(name string) (SoundQuery, bool) {
	// 参数名比较必须大小写不敏感：脚本与本内核之间没有"参数名规范化"层，
	// 同一个脚本可能写 `file`/`File`/`FILE`（官方的名字查找本身不区分大小写）。
	switch strings.ToUpper(name) {
	case "EXIST":
		return SndQueryExist, true
	case "E":
		return SndQueryE, true
	case "PLAY":
		return SndQueryPlay, true
	case "PAUSE":
		return SndQueryPause, true
	case "VOLUME":
		return SndQueryVolume, true
	case "PAN":
		return SndQueryPan, true
	case "PITCH":
		return SndQueryPitch, true
	case "FILETYPE":
		return SndQueryFileType, true
	case "FILE":
		return SndQueryFile, true
	case "START":
		return SndQueryStart, true
	case "RESTART":
		return SndQueryRestart, true
	case "END":
		return SndQueryEnd, true
	case "LOOP":
		return SndQueryLoop, true
	case "LOOPCOUNT":
		return SndQueryLoopCount, true
	case "TIME":
		return SndQueryTime, true
	case "TOTALTIME":
		return SndQueryTotalTime, true
	case "CHANNEL":
		return SndQueryChannel, true
	case "BIT":
		return SndQueryBit, true
	case "SAMPLE", "SAMPLING":
		return SndQuerySampling, true
	case "DATALEFT":
		return SndQueryDataLeft, true
	case "DATARIGHT":
		return SndQueryDataRight, true
	case "CODEC":
		return SndQueryCodec, true
	}
	return 0, false
}

// soundQueryShortCircuit 报告该字段是否属于前 7 项(命中即停止后续查询)。
func soundQueryShortCircuit(q SoundQuery) bool { return q <= SndQueryPitch }

// soundQueryInOrder 是按官方顺序排列的字段表(下标 = 顺序号)。
var soundQueryInOrder = [SndQueryCount]SoundQuery{
	SndQueryExist, SndQueryE, SndQueryPlay, SndQueryPause, SndQueryVolume,
	SndQueryPan, SndQueryPitch, SndQueryFileType, SndQueryFile, SndQueryStart,
	SndQueryRestart, SndQueryEnd, SndQueryLoop, SndQueryLoopCount, SndQueryTime,
	SndQueryTotalTime, SndQueryChannel, SndQueryBit, SndQuerySampling,
	SndQueryDataLeft, SndQueryDataRight, SndQueryCodec,
}

// soundQueryFileOrder 是 FILE 在官方检查顺序里的位号（位集下标）。
//
// 为什么单独算而不是写死 8：位号是 QueryField::order 的逆映射，脚本请求用
// 位集表示"请求了哪些字段"；把 FILE 的位号抄成常量，一旦字段表插入新项
// 就会静默错位（缺层时该返回空串却返回 0，脚本拿到 0 而不是空文件名）。
var soundQueryFileOrder = func() int {
	for i, q := range soundQueryInOrder {
		if q == SndQueryFile {
			return i
		}
	}
	return 0
}()
