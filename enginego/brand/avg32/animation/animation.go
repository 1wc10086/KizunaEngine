// Package animation 解码 AVG32 的 ANM32 动画（对应 Rust
// crates/avg32/src/animation.rs）。
//
// ANM32 是三段表结构：单元格表（源矩形、目标位置、停留微秒数）、流表
// （一串单元格下标，即一条动画序列）和场景表（引用若干条流，按顺序播放）。
// 表都从固定偏移开始，长度由头里的计数字段决定。
package animation

import (
	"fmt"

	"kizuna/enginego/brand/avg32/nls"
)

// Cell 是一帧的调度数据（对应 Rust AnimationCell）。
type Cell struct {
	SourceRect       [4]int32
	Destination      [2]int32
	WaitMicroseconds uint32
}

// Animation 是一个解析后的 ANM32 动画（对应 Rust Avg32Animation）。
type Animation struct {
	// SourcePdt 是动画作用的 PDT 名（例如 "BG"）。
	SourcePdt string

	bytes       []byte
	cells       []Cell
	streamBase  int
	sceneBase   int
	streamCount int
	sceneCount  int
}

func leU32(data []byte, at int) (uint32, error) {
	if at < 0 || at > len(data)-4 {
		return 0, fmt.Errorf("avg32: truncated ANM32 u32 at %#x", at)
	}
	return uint32(data[at]) | uint32(data[at+1])<<8 | uint32(data[at+2])<<16 | uint32(data[at+3])<<24, nil
}

func leI32(data []byte, at int) (int32, error) {
	value, err := leU32(data, at)
	return int32(value), err
}

func checkedMul(a, b int) (int, bool) {
	if a < 0 || b < 0 {
		return 0, false
	}
	maxInt := int(^uint(0) >> 1)
	if a != 0 && b > maxInt/a {
		return 0, false
	}
	return a * b, true
}

func checkedAdd(a, b int) (int, bool) {
	if b > 0 && a > int(^uint(0)>>1)-b {
		return 0, false
	}
	return a + b, true
}

// cString 读 NUL 结尾的文件名并按当前文本编码解码。
func cString(data []byte, at int) (string, error) {
	if at < 0 || at > len(data) {
		return "", fmt.Errorf("avg32: truncated ANM32 source PDT")
	}
	tail := data[at:]
	length := -1
	for i, b := range tail {
		if b == 0 {
			length = i
			break
		}
	}
	if length < 0 {
		return "", fmt.Errorf("avg32: unterminated ANM32 source PDT")
	}
	return nls.DecodeName(tail[:length]), nil
}

// Parse 解析 ANM32 动画。
func Parse(data []byte) (*Animation, error) {
	if len(data) < 5 || string(data[:5]) != "ANM32" {
		return nil, fmt.Errorf("avg32: expected ANM32 animation")
	}
	version, err := leU32(data, 6)
	if err != nil {
		return nil, err
	}
	if version != 0x01000000 {
		return nil, fmt.Errorf("avg32: unsupported ANM32 version")
	}
	sourcePdt, err := cString(data, 0x1c)
	if err != nil {
		return nil, err
	}
	cellCount32, err := leU32(data, 0x8c)
	if err != nil {
		return nil, err
	}
	streamCount32, err := leU32(data, 0x90)
	if err != nil {
		return nil, err
	}
	sceneCount32, err := leU32(data, 0x94)
	if err != nil {
		return nil, err
	}
	cellCount := int(cellCount32)
	streamCount := int(streamCount32)
	sceneCount := int(sceneCount32)
	cellBytes, ok := checkedMul(cellCount, 0x60)
	if !ok {
		return nil, fmt.Errorf("avg32: ANM cell table overflows")
	}
	streamBase, ok := checkedAdd(0xb8, cellBytes)
	if !ok {
		return nil, fmt.Errorf("avg32: ANM stream table overflows")
	}
	streamBytes, ok := checkedMul(streamCount, 0x68)
	if !ok {
		return nil, fmt.Errorf("avg32: ANM stream table overflows")
	}
	sceneBase, ok := checkedAdd(streamBase, streamBytes)
	if !ok {
		return nil, fmt.Errorf("avg32: ANM scene table overflows")
	}
	sceneBytes, ok := checkedMul(sceneCount, 0x78)
	if !ok {
		return nil, fmt.Errorf("avg32: ANM scene table overflows")
	}
	end, ok := checkedAdd(sceneBase, sceneBytes)
	if !ok {
		return nil, fmt.Errorf("avg32: ANM scene table overflows")
	}
	if end > len(data) {
		return nil, fmt.Errorf("avg32: truncated ANM32 tables")
	}
	cells := make([]Cell, 0, cellCount)
	for index := 0; index < cellCount; index++ {
		at := 0xb8 + index*0x60
		var cell Cell
		for i := 0; i < 4; i++ {
			value, err := leI32(data, at+i*4)
			if err != nil {
				return nil, err
			}
			cell.SourceRect[i] = value
		}
		for i := 0; i < 2; i++ {
			value, err := leI32(data, at+16+i*4)
			if err != nil {
				return nil, err
			}
			cell.Destination[i] = value
		}
		wait, err := leU32(data, at+0x38)
		if err != nil {
			return nil, err
		}
		cell.WaitMicroseconds = wait
		cells = append(cells, cell)
	}
	return &Animation{
		SourcePdt:   sourcePdt,
		bytes:       data,
		cells:       cells,
		streamBase:  streamBase,
		sceneBase:   sceneBase,
		streamCount: streamCount,
		sceneCount:  sceneCount,
	}, nil
}

// SceneStreamCount 返回场景引用的流数量。
func (a *Animation) SceneStreamCount(scene int) (int, error) {
	value, err := a.sceneAt(scene, 4)
	if err != nil {
		return 0, err
	}
	return int(value), nil
}

// StreamFrames 返回某个场景中某条流的全部帧（单元格副本）。
func (a *Animation) StreamFrames(scene, stream int) ([]Cell, error) {
	streamTotal, err := a.SceneStreamCount(scene)
	if err != nil {
		return nil, err
	}
	if stream < 0 || stream >= streamTotal {
		return nil, fmt.Errorf("avg32: ANM stream %d is outside scene %d", stream, scene)
	}
	index, err := a.sceneAt(scene, 8+stream*4)
	if err != nil {
		return nil, err
	}
	streamIndex := int(index)
	if streamIndex < 0 || streamIndex >= a.streamCount {
		return nil, fmt.Errorf("avg32: ANM stream table index %d is out of range", streamIndex)
	}
	at := a.streamBase + streamIndex*0x68
	frameCount32, err := leU32(a.bytes, at+4)
	if err != nil {
		return nil, err
	}
	frameCount := int(frameCount32)
	// 预分配按已知单元格数封顶：frameCount 来自文件，直接拿来分配会被
	// 损坏文件拖垮；多出的帧在循环里会因单元格下标越界而报错。
	capacity := frameCount
	if capacity > len(a.cells) {
		capacity = len(a.cells)
	}
	frames := make([]Cell, 0, capacity)
	for frame := 0; frame < frameCount; frame++ {
		cell32, err := leU32(a.bytes, at+8+frame*4)
		if err != nil {
			return nil, err
		}
		cell := int(cell32)
		if cell < 0 || cell >= len(a.cells) {
			return nil, fmt.Errorf("avg32: ANM cell index %d is out of range", cell)
		}
		frames = append(frames, a.cells[cell])
	}
	return frames, nil
}

func (a *Animation) sceneAt(scene, offset int) (uint32, error) {
	if scene < 0 || scene >= a.sceneCount {
		return 0, fmt.Errorf("avg32: ANM scene %d is out of range", scene)
	}
	return leU32(a.bytes, a.sceneBase+scene*0x78+offset)
}
