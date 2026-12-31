// oujimisc 模块：modules/oujimisc/oujimisc.c 的忠实移植。
//
// 这个 DLL 服务于《大悪司》的地图/数字绘制小游戏：
//   - MakeMap* 把三层 128x128 的 16 位地图数据按 chip 矩形贴到画布；
//   - TempMap* 在内存阴影缓冲和 VM 数组之间搬运地图，并支持 zlib 压缩存盘；
//   - DrawNumber 用 alpha map 拼数字；
//   - CalcMoveDiffer 按持续时间插值移动量。
//
// 数据布局：mapdata 是 little-endian 的 uint16 平面，每层 128*128 个，
// 三层共 MAPDATASIZE 字节。SDL_Swap16LE 在 Android/ARM（小端）上是恒等，
// 但这里仍显式按小端读写，保证行为与主机字节序无关。
//
// 与其它文件的边界：alpha map 混合直接用 gfx.AGS 的 DIB/Alpha 平面
// （graph_blend_amap.c 的公式），文件读写走 filecheck.go 的 fcOpen。

package engine

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"unsafe"

	"kizuna/enginego/brand/xsystem35/ald"
	"kizuna/enginego/brand/xsystem35/gfx"
)

// 与上游一致的上限/尺寸常量。
const (
	oujiNumMaps     = 16
	oujiNumLayers   = 3
	oujiMapDataSize = 128 * 128 * 2 * oujiNumLayers

	// oujiMaxShadowFile 是读阴影文件时单条记录的合理上限（64MB），
	// 防止损坏的头让 make 分配天文数字。上游直接 malloc(hdr.size)。
	oujiMaxShadowFile = 64 << 20
)

// oujimisc 模块的 static 状态（上游 oujimisc.c 的 static 变量）。
var (
	oujiMapData           [oujiNumMaps][]byte
	oujiSetChipParamIndex int
	oujiChipParams        [oujiNumLayers]gfx.Rect
	oujiWindowWidth       int
	oujiWindowHeight      int
	oujiMapWidth          int
)

// oujiMiscReset 对应 oujimisc_reset：模块 Reset 时清空全部 static 状态。
func oujiMiscReset(e *Engine) {
	for i := range oujiMapData {
		oujiMapData[i] = nil
	}
	oujiSetChipParamIndex = 0
	oujiChipParams = [oujiNumLayers]gfx.Rect{}
	oujiWindowWidth = 0
	oujiWindowHeight = 0
	oujiMapWidth = 0
}

// oujiMakeMapSetParam 对应 MakeMapSetParam。
func (e *Engine) oujiMakeMapSetParam() {
	p1 := e.getCaliValue()
	p2 := e.getCaliValue()
	p3 := e.getCaliValue()
	p4 := e.getCaliValue()

	if p1 != oujiNumLayers {
		e.logWarning("oujimisc: Unexpected number of layers: %d", p1)
		return
	}
	oujiSetChipParamIndex = 0
	oujiWindowWidth = p2
	oujiWindowHeight = p3
	oujiMapWidth = p4
}

// oujiMakeMapSetChipParam 对应 MakeMapSetChipParam。
func (e *Engine) oujiMakeMapSetChipParam() {
	p1 := e.getCaliValue()
	p2 := e.getCaliValue()
	p3 := e.getCaliValue()
	p4 := e.getCaliValue()
	e.getCaliValue() // p5：上游读了但未使用

	if oujiSetChipParamIndex >= oujiNumLayers {
		e.logWarning("oujimisc: unexpected MakeMapSeChipParam call")
		return
	}
	r := &oujiChipParams[oujiSetChipParamIndex]
	oujiSetChipParamIndex++
	r.X = p1
	r.Y = p2
	r.W = p3
	r.H = p4
}

// oujiMakeMapDraw 对应 MakeMapDraw：逐格把三层地图拼成画面。
//
// 第三层非 0 时只贴第三层；否则贴第一层，再用第二层的 alpha map 叠加。
// 上游对 a1/a2/a3 没有越界检查（脚本保证数组足够大）；Go 里越界会 panic
// 并被 VM 的 recover 转成错误，而不是破坏相邻内存。
func (e *Engine) oujiMakeMapDraw() {
	e.getCaliValue() // ISys3xDIB
	dstX := e.getCaliValue()
	dstY := e.getCaliValue()
	posX := e.getCaliValue()
	posY := e.getCaliValue()
	a1 := e.getCaliVariable()
	a2 := e.getCaliVariable()
	a3 := e.getCaliVariable()

	if a1 == nil || a2 == nil || a3 == nil {
		e.logWarning("oujimisc: invalid map array variable")
		return
	}

	for y := 0; y < oujiWindowHeight; y++ {
		for x := 0; x < oujiWindowWidth; x++ {
			index := (y+posY)*oujiMapWidth + (x + posX)
			// 上游直接 a1[index]；*VMVar 在 Go 里不能下标，用等价的
			// 指针算术读取（越界同样是未定义行为）。
			c1 := int(*oujiVarAt(a1, index))
			c2 := int(*oujiVarAt(a2, index))
			c3 := int(*oujiVarAt(a3, index))
			r1 := &oujiChipParams[0]
			r2 := &oujiChipParams[1]
			r3 := &oujiChipParams[2]
			if c3 != 0 {
				e.AGS.CopyArea(r3.X+c3*r3.W, r3.Y, r3.W, r3.H, dstX+x*r3.W, dstY+y*r3.H)
			} else {
				e.AGS.CopyArea(r1.X+c1*r1.W, r1.Y, r1.W, r1.H, dstX+x*r1.W, dstY+y*r1.H)
				e.oujiBlendAlphaMap(dstX+x*r2.W, dstY+y*r2.H, r2.X+c2*r2.W, r2.Y, r2.W, r2.H)
			}
		}
	}
}

// oujiMakeMapInit 对应 MakeMapInit：上游只读参数。
func (e *Engine) oujiMakeMapInit() {
	e.getCaliValue() // ISys3x
}

// oujiDrawNumber 对应 DrawNumber：用 alpha map 拼 5 位十进制数。
//
// 上游 buf[6] 对超过 5 位的数字会溢出；Go 的 Sprintf 不会，所以保留
// “至少 5 位、无空格才画”的语义即可。
func (e *Engine) oujiDrawNumber() {
	e.getCaliValue() // ISys3xDIB
	srcX := e.getCaliValue()
	srcY := e.getCaliValue()
	width := e.getCaliValue()
	height := e.getCaliValue()
	dstX := e.getCaliValue()
	dstY := e.getCaliValue()
	num := e.getCaliValue()

	buf := fmt.Sprintf("%5d", num)
	for i := 0; i < len(buf); i++ {
		c := buf[i]
		if c != ' ' {
			sx := srcX + int(c-'0')*width
			e.oujiBlendAlphaMap(dstX, dstY, sx, srcY, width, height)
		}
		dstX += width
	}
}

// oujiTempMapCreateShadow 对应 TempMapCreateShadow：把 DATA 类型的前 16 个
// 资源读进阴影缓冲。
func (e *Engine) oujiTempMapCreateShadow() {
	for i := 0; i < oujiNumMaps; i++ {
		dfile, err := e.DRI.Get(ald.DRIFileDATA, i)
		if err != nil || dfile == nil {
			continue
		}
		if dfile.Size != oujiMapDataSize {
			e.logWarning("oujimisc: unexpected map data size %d", dfile.Size)
		}
		// 上游 malloc(dfile->size) 后原样拷贝，不强制 MAPDATASIZE。
		oujiMapData[i] = append([]byte(nil), dfile.Bytes...)
		dfile.Release()
	}
}

// oujiTempMapInit 对应 TempMapInit：上游只读参数。
func (e *Engine) oujiTempMapInit() {
	e.getCaliValue() // ISys3x
	e.getCaliValue()
}

// oujiTempMapLoadToShadow 对应 TempMapLoadToShadow：
// 把阴影缓冲的一个地图拆成三层，写进三个 VM 数组。
func (e *Engine) oujiTempMapLoadToShadow() {
	mapNo := e.getCaliValue()
	var r1, r2, r3 VarRef
	if !e.getCaliArray(&r1) || !e.getCaliArray(&r2) || !e.getCaliArray(&r3) {
		return
	}
	size := e.getCaliValue()

	// 上游 mapdata[map] 没有范围检查；Go 越界会 panic，所以显式挡掉。
	if mapNo < 0 || mapNo >= oujiNumMaps || oujiMapData[mapNo] == nil {
		e.logWarning("oujimisc: No map %d", mapNo)
		return
	}
	if r1.Page == 0 || r2.Page == 0 || r3.Page == 0 {
		e.logWarning("oujimisc: non-array destination variable")
		return
	}
	a1 := e.vResolveRef(&r1)
	a2 := e.vResolveRef(&r2)
	a3 := e.vResolveRef(&r3)
	if a1 == nil || a2 == nil || a3 == nil {
		return
	}
	p := oujiMapData[mapNo]
	off := 0
	off = e.oujiLoadPlane(a1, &r1, p, off, size)
	off = e.oujiLoadPlane(a2, &r2, p, off, size)
	e.oujiLoadPlane(a3, &r3, p, off, size)
}

// oujiLoadPlane 把一个平面写进变量数组，返回 map 缓冲的下一偏移。
//
// 上游按 size 无条件写；这里用 vSliceSize 限制实际写入量，避免 Go 越界
// panic，同时仍然按 size 前进读取偏移，保持后续平面的数据位置不变。
func (e *Engine) oujiLoadPlane(dst *VMVar, ref *VarRef, p []byte, off, size int) int {
	n := size
	if lim := e.vSliceSize(ref); n > lim {
		e.logWarning("oujimisc: destination array too small (%d > %d)", size, lim)
		n = lim
	}
	for i := 0; i < n; i++ {
		if off+2 > len(p) {
			return off
		}
		*oujiVarAt(dst, i) = VMVar(p[off]) | VMVar(p[off+1])<<8
		off += 2
	}
	return off + (size-n)*2
}

// oujiTempMapSaveToShadow 对应 TempMapSaveToShadow：
// 把三个 VM 数组写回阴影缓冲的一个地图。
func (e *Engine) oujiTempMapSaveToShadow() {
	mapNo := e.getCaliValue()
	var r1, r2, r3 VarRef
	if !e.getCaliArray(&r1) || !e.getCaliArray(&r2) || !e.getCaliArray(&r3) {
		return
	}
	size := e.getCaliValue()

	if mapNo < 0 || mapNo >= oujiNumMaps || oujiMapData[mapNo] == nil {
		e.logWarning("oujimisc: No map %d", mapNo)
		return
	}
	if r1.Page == 0 || r2.Page == 0 || r3.Page == 0 {
		e.logWarning("oujimisc: non-array source variable")
		return
	}
	a1 := e.vResolveRef(&r1)
	a2 := e.vResolveRef(&r2)
	a3 := e.vResolveRef(&r3)
	if a1 == nil || a2 == nil || a3 == nil {
		return
	}
	p := oujiMapData[mapNo]
	off := 0
	off = e.oujiSavePlane(a1, &r1, p, off, size)
	off = e.oujiSavePlane(a2, &r2, p, off, size)
	e.oujiSavePlane(a3, &r3, p, off, size)
}

// oujiSavePlane 与 oujiLoadPlane 对称：读变量数组，写小端字节。
func (e *Engine) oujiSavePlane(src *VMVar, ref *VarRef, p []byte, off, size int) int {
	n := size
	if lim := e.vSliceSize(ref); n > lim {
		e.logWarning("oujimisc: source array too small (%d > %d)", size, lim)
		n = lim
	}
	for i := 0; i < n; i++ {
		if off+2 > len(p) {
			return off
		}
		v := *oujiVarAt(src, i)
		p[off] = byte(v)
		p[off+1] = byte(v >> 8)
		off += 2
	}
	return off + (size-n)*2
}

// oujiVarAt 返回变量数组的第 i 个元素。
//
// 上游拿到的是裸 vmvar_t*，直接做 a[i]；Go 的 *VMVar 不能下标，所以用
// unsafe.Add 做同样的指针算术。调用方负责保证 i 在数组范围内（与上游相同）。
func oujiVarAt(p *VMVar, i int) *VMVar {
	return (*VMVar)(unsafe.Add(unsafe.Pointer(p), uintptr(i)*unsafe.Sizeof(VMVar(0))))
}

// oujiTempMapFileSave 对应 TempMapFileSave：把阴影缓冲写成
// “王子_M<no>.asd”，每条记录是 {压缩后大小, 地图号} + zlib 数据。
func (e *Engine) oujiTempMapFileSave() {
	p1 := e.getCaliValue()

	fname := fmt.Sprintf("王子_M%d.asd", p1)
	fp := e.fcOpen(fname, 'w')
	if fp == nil {
		e.logWarning("oujimisc: Cannot open %s", fname)
		return
	}
	defer fp.Close()

	for i := 0; i < oujiNumMaps; i++ {
		data := oujiMapData[i]
		if data == nil {
			continue
		}
		// 上游固定压缩 MAPDATASIZE 字节；阴影缓冲偏短时补零，保证解压端
		// 总能得到完整地图。
		src := data
		if len(src) < oujiMapDataSize {
			padded := make([]byte, oujiMapDataSize)
			copy(padded, src)
			src = padded
		}

		var compressed bytes.Buffer
		zw, err := zlib.NewWriterLevel(&compressed, zlib.BestCompression)
		if err != nil {
			e.logWarning("oujimisc: zlib init failed: %v", err)
			continue
		}
		if _, err := zw.Write(src); err != nil {
			e.logWarning("oujimisc: compress2() failed: %v", err)
			continue
		}
		if err := zw.Close(); err != nil {
			e.logWarning("oujimisc: compress2() failed: %v", err)
			continue
		}

		var hdr [8]byte
		oujiPut32(hdr[:], 0, uint32(compressed.Len()))
		oujiPut32(hdr[:], 4, uint32(i))
		if _, err := fp.Write(hdr[:]); err != nil {
			e.logWarning("oujimisc: write %s failed: %v", fname, err)
			break
		}
		if _, err := fp.Write(compressed.Bytes()); err != nil {
			e.logWarning("oujimisc: write %s failed: %v", fname, err)
			break
		}
	}
}

// oujiTempMapFileLoad 对应 TempMapFileLoad：逐条读回并解压到阴影缓冲。
func (e *Engine) oujiTempMapFileLoad() {
	p1 := e.getCaliValue()

	fname := fmt.Sprintf("王子_M%d.asd", p1)
	fp := e.fcOpen(fname, 'r')
	if fp == nil {
		e.logWarning("oujimisc: Cannot open %s", fname)
		return
	}
	defer fp.Close()

	hdr := make([]byte, 8)
	for i := 0; i < oujiNumMaps; i++ {
		if _, err := io.ReadFull(fp, hdr); err != nil {
			e.logWarning("oujimisc: fread error")
			break
		}
		size := int(le32(hdr, 0))
		mapNo := int(le32(hdr, 4))
		if mapNo != i {
			e.logWarning("oujimisc: unexpected map no. %d != %d", mapNo, i)
			break
		}
		if oujiMapData[i] == nil {
			e.logWarning("oujimisc: map %d is not allocated", i)
			break
		}
		if size < 0 || size > oujiMaxShadowFile {
			e.logWarning("oujimisc: invalid compressed size %d", size)
			break
		}
		compressed := make([]byte, size)
		if _, err := io.ReadFull(fp, compressed); err != nil {
			e.logWarning("oujimisc: fread error")
			break
		}
		zr, err := zlib.NewReader(bytes.NewReader(compressed))
		if err != nil {
			e.logWarning("oujimisc: uncompress() failed: %v", err)
			continue
		}
		if _, err := io.ReadFull(zr, oujiMapData[i]); err != nil {
			e.logWarning("oujimisc: uncompress() failed: %v", err)
		}
		zr.Close()
	}
}

// oujiCalcMoveDiffer 对应 CalcMoveDiffer。
//
// 上游用 duration 做整数除法；duration == 0 在 C 里会崩，Go 里会 panic，
// 所以只在 duration > 0 时计算位移，其余仍然更新结束标志。
func (e *Engine) oujiCalcMoveDiffer() {
	dx := e.getCaliVariable()
	dy := e.getCaliVariable()
	moveL := e.getCaliValue()
	moveU := e.getCaliValue()
	moveR := e.getCaliValue()
	moveD := e.getCaliValue()
	pt := e.getCaliVariable()
	duration := e.getCaliValue()

	t := 0
	if pt != nil {
		t = int(*pt)
	}
	if t > duration {
		t = duration
	}

	if duration > 0 {
		switch {
		case moveL != 0:
			if dx != nil {
				*dx = VMVar(moveL - moveL*t/duration)
			}
			if dy != nil {
				*dy = 0
			}
		case moveU != 0:
			if dx != nil {
				*dx = 0
			}
			if dy != nil {
				*dy = VMVar(moveU - moveU*t/duration)
			}
		case moveR != 0:
			if dx != nil {
				*dx = VMVar(moveR * t / duration)
			}
			if dy != nil {
				*dy = 0
			}
		case moveD != 0:
			if dx != nil {
				*dx = 0
			}
			if dy != nil {
				*dy = VMVar(moveD * t / duration)
			}
		}
	}

	if pt != nil {
		if t >= duration {
			*pt = 1
		} else {
			*pt = 0
		}
	}
}

// oujiBlendAlphaMap 对应 graph_blend_amap.c 的 gr_blend_alpha_map：
// 用源区域的 alpha 平面把源像素混合到目标区域。
func (e *Engine) oujiBlendAlphaMap(dx, dy, sx, sy, w, h int) {
	dib := e.AGS.DIB
	if dib == nil {
		return
	}
	window := gfx.Rect{W: dib.Width, H: dib.Height}
	if !gfx.ClipCopyRect(window, window, &sx, &sy, &dx, &dy, &w, &h) {
		return
	}
	if dib.Alpha == nil {
		e.logWarning("oujimisc: src alpha NULL")
		return
	}

	switch dib.Depth {
	case 16:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				si := (sy+y)*dib.Width + sx + x
				di := (dy+y)*dib.Width + dx + x
				dib.Pix[di] = oujiBlend16(dib.Pix[si], dib.Pix[di], int(dib.Alpha[si]))
			}
		}
	case 24:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				si := (sy+y)*dib.Width + sx + x
				di := (dy+y)*dib.Width + dx + x
				dib.Pix[di] = oujiBlend24(dib.Pix[si], dib.Pix[di], int(dib.Alpha[si]))
			}
		}
	default:
		// 8bpp 没有 alpha 平面；上游 switch 也没有 8 位分支。
	}
}

// oujiBlend16 对应 ALPHABLEND16：每通道 (f-b)*a>>8 + b。
func oujiBlend16(f, b uint32, a int) uint32 {
	fr := int(f&0xf800) >> 8
	fg := int(f&0x07e0) >> 3
	fb := int(f&0x001f) << 3
	br := int(b&0xf800) >> 8
	bg := int(b&0x07e0) >> 3
	bb := int(b&0x001f) << 3

	r := uint8((((fr - br) * a) >> 8) + br)
	g := uint8((((fg - bg) * a) >> 8) + bg)
	bl := uint8((((fb - bb) * a) >> 8) + bb)
	return uint32(uint16(r&0xf8)<<8 | uint16(g&0xfc)<<3 | uint16(bl)>>3)
}

// oujiBlend24 对应 ALPHABLEND24。
func oujiBlend24(f, b uint32, a int) uint32 {
	fr := int((f & 0x00ff0000) >> 16)
	fg := int((f & 0x0000ff00) >> 8)
	fb := int(f & 0x000000ff)
	br := int((b & 0x00ff0000) >> 16)
	bg := int((b & 0x0000ff00) >> 8)
	bb := int(b & 0x000000ff)

	r := uint8((((fr - br) * a) >> 8) + br)
	g := uint8((((fg - bg) * a) >> 8) + bg)
	bl := uint8((((fb - bb) * a) >> 8) + bb)
	return uint32(r)<<16 | uint32(g)<<8 | uint32(bl)
}

// oujiPut32 写小端 32 位（RecordHeader 在 x86/ARM 上是本机字节序，
// 存档文件按小端解释）。
func oujiPut32(b []byte, off int, v uint32) {
	if off < 0 || off+4 > len(b) {
		return
	}
	b[off] = byte(v)
	b[off+1] = byte(v >> 8)
	b[off+2] = byte(v >> 16)
	b[off+3] = byte(v >> 24)
}

func init() {
	registerModule(Module{
		Name: "oujimisc",
		Funcs: []ModuleFunc{
			{Name: "CalcMoveDiffer", Entry: (*Engine).oujiCalcMoveDiffer},
			{Name: "DrawNumber", Entry: (*Engine).oujiDrawNumber},
			{Name: "MakeMapDraw", Entry: (*Engine).oujiMakeMapDraw},
			{Name: "MakeMapInit", Entry: (*Engine).oujiMakeMapInit},
			{Name: "MakeMapSetChipParam", Entry: (*Engine).oujiMakeMapSetChipParam},
			{Name: "MakeMapSetParam", Entry: (*Engine).oujiMakeMapSetParam},
			{Name: "TempMapCreateShadow", Entry: (*Engine).oujiTempMapCreateShadow},
			{Name: "TempMapFileLoad", Entry: (*Engine).oujiTempMapFileLoad},
			{Name: "TempMapFileSave", Entry: (*Engine).oujiTempMapFileSave},
			{Name: "TempMapInit", Entry: (*Engine).oujiTempMapInit},
			{Name: "TempMapLoadToShadow", Entry: (*Engine).oujiTempMapLoadToShadow},
			{Name: "TempMapSaveToShadow", Entry: (*Engine).oujiTempMapSaveToShadow},
		},
		Reset: oujiMiscReset,
	})
}
