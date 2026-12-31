// Package audio 只保留 Minori 音频命令里与平台无关的解析：
// 音量/声像后缀、通道编号和淡入淡出刻度。真正的解码与播放由 Flutter 宿主完成，
// Go 侧只把脚本命令翻译成 core.AudioEvent。
package audio

import (
	"strconv"
	"strings"
)

// MaxSEChannels 与 Minori 脚本的 SE 通道数一致（se1..se16）。
const MaxSEChannels = 16

// SEChannelNames 是存档表里每个 SE 通道使用的键名，顺序与通道下标一致。
var SEChannelNames = [MaxSEChannels]string{
	"se1", "se2", "se3", "se4", "se5", "se6", "se7", "se8",
	"se9", "se10", "se11", "se12", "se13", "se14", "se15", "se16",
}

// FadeTicks 是可选淡入/淡出时长（引擎 100Hz 时钟的 tick 数）。
// nil 表示命令没有指定，调用方应按原版默认立即切换。
type FadeTicks = *int64

// AuxChannel 标识非剧情通道的试听播放。
type AuxChannel uint8

const (
	AuxUI AuxChannel = iota
	AuxTestBGM
	AuxTestVoice
	AuxTestSE
)

// ParseVolPan 拆出文件名末尾的 `[音量,声像]` 参数。
//
// 脚本把参数写进资源名本身（如 `voice01.ogg[80,-20]`），原引擎在播放前解析。
// 返回去掉后缀的文件名、按基础音量缩放后的音量（0..100）与声像（-100..100）。
// 缺省音量是 100、声像是 0；无法解析的字段按原程序的 atoi 语义回退。
func ParseVolPan(name string, base int64) (file string, volume int64, pan int32) {
	volume, pan = base, 0
	left := strings.LastIndexByte(name, '[')
	if left < 0 {
		return name, volume, pan
	}
	stripped := name[:left]
	rightRel := strings.IndexByte(name[left+1:], ']')
	if rightRel < 0 {
		// 原程序在没有闭合括号时仍使用左半段文件名，但不读参数。
		return stripped, volume, pan
	}
	inner := name[left+1 : left+1+rightRel]
	valuePart, panPart := inner, ""
	if comma := strings.IndexByte(inner, ','); comma >= 0 {
		valuePart, panPart = inner[:comma], inner[comma+1:]
	}
	value := int64(100)
	if parsed, ok := scanIntPrefix(valuePart); ok {
		value = parsed
	}
	value = clamp(value, 0, 100)
	panValue := int64(0)
	if parsed, ok := scanIntPrefix(panPart); ok {
		panValue = parsed
	}
	panValue = clamp(panValue, -100, 100)
	return stripped, base * value / 100, int32(panValue)
}

// scanIntPrefix 复刻 C atoi：跳过前导空白，接受一个符号和连续数字，
// 后面的任意文字都忽略；没有数字时返回 false。
func scanIntPrefix(s string) (int64, bool) {
	s = strings.TrimLeft(s, " \t\r\n")
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == start {
		return 0, false
	}
	v, err := strconv.ParseInt(s[:i], 10, 64)
	return v, err == nil
}

func clamp(v, low, high int64) int64 {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}
