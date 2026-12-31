package session

import (
	"encoding/binary"
	"errors"
	"unsafe"

	"kizuna/enginego/brand/systemnnn/render"
)

// composeBGRA 把引擎的 RGB8 表面写进宿主缓冲，同时补 alpha=255。
//
// 为什么直接写 BGRA：Go 引擎的 Dart 端固定按 BGRA 解释 OpCompose 的输出
// （engine_bridge.dart 对 nativeLibrary=='enginego' 置 composeBgra=true）。
// 若先写 RGBA 再让 capi 的 swapRB 全量换位，每帧要多扫 3.7MB；
// 这里在拷贝时就按目标字节序写，ComposeWritesBGRA 返回 true，零额外遍历。
func composeBGRA(dst unsafe.Pointer, n int, surface *render.Surface) (bool, error) {
	if surface == nil || surface.Width <= 0 || surface.Height <= 0 || len(surface.RGB) == 0 {
		return false, nil
	}
	pixels := surface.Width * surface.Height
	if dst == nil || n/4 < pixels {
		return false, errors.New("systemnnn: 宿主帧缓冲太小")
	}
	if len(surface.RGB) < pixels*3 {
		return false, errors.New("systemnnn: 引擎表面不完整")
	}
	out := unsafe.Slice((*byte)(dst), pixels*4)
	src := surface.RGB
	// One contiguous 32-bit store per pixel also works with unaligned host
	// buffers and keeps the memory order explicit on every platform.
	for len(src) >= 3 && len(out) >= 4 {
		pixel := uint32(src[2]) | uint32(src[1])<<8 | uint32(src[0])<<16 | 0xff000000
		binary.LittleEndian.PutUint32(out, pixel)
		src, out = src[3:], out[4:]
	}
	return true, nil
}
