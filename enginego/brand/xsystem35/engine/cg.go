// CG 加载/缓存/显示：cg.c 的会话层移植。
//
// 纯解码在 gfx 包（CG、ExtractCG 等）；这里管 ALD 读取、缓存、调色板 bank、
// 显示位置策略与绘制。与上游一样按“CG 编号”缓存解码结果，缓存上限 10MB。
package engine

import (
	"kizuna/enginego/brand/xsystem35/ald"
	"kizuna/enginego/brand/xsystem35/gfx"
)

// CG 显示位置策略（cg.h 的 CG_WHERETODISP）。
const (
	cgOffsetNoMove = iota
	cgOffsetAbsoluteGC
	cgOffsetAbsoluteJC
	cgOffsetRelativeGC
	cgOffsetRelativeJC
)

// cgCacheLimit 对应上游 CG_CACHE_SIZE。
const cgCacheLimit = 10 << 20

// cgState 是 cg.c 的 static 变量集合。
type cgState struct {
	cache     map[int]*gfx.CG
	order     []int
	cacheSize int

	vspPB  int // cg_vspPB：VSP 调色板 bank 覆盖（-1 表示用 CG 自带）
	fflg   int // cg_fflg：0x01 提取/显示，0x02 应用调色板，0x04 载入调色板
	bright int // cg_brightness（PD 命令）
	// countVar 对应 cg_loadCountVar：每次载入 CG 时 countVar[no+1]++。
	countVar *VMVar

	locPolicy    int
	locPolicy0   int
	locX, locY   int
	locX0, locY0 int
}

// cgInit 对应 cg_init：重置缓存与状态。
func (e *Engine) cgInit() {
	e.cg = cgState{
		cache:  make(map[int]*gfx.CG),
		vspPB:  -1,
		fflg:   7,
		bright: 255,
	}
}

// cgReset 对应 cg_reset。
func (e *Engine) cgReset() {
	e.cg.vspPB = -1
	e.cg.fflg = 7
	e.cg.countVar = nil
	e.cg.bright = 255
	e.cg.locPolicy = cgOffsetNoMove
	e.cg.locPolicy0 = cgOffsetNoMove
	e.cg.locX, e.cg.locY = 0, 0
	e.cg.locX0, e.cg.locY0 = 0, 0
}

// checkCGFormat 对应 check_cgformat：在 gfx 的格式探测上补回
// “16/24bpp 格式需要 world_depth >= 15”的上游条件。
func (e *Engine) checkCGFormat(data []byte) int {
	typ := gfx.CheckCGFormat(data)
	switch typ {
	case gfx.CGPMS16, gfx.CGBMP24, gfx.CGJPEG:
		if e.AGS.WorldDepth < 15 {
			return gfx.CGUnknown
		}
	}
	return typ
}

// cgExtract 按类型解码，等价于上游 loader 里的 switch。
func (e *Engine) cgExtract(typ int, data []byte) *gfx.CG {
	var cg *gfx.CG
	var ok bool
	switch typ {
	case gfx.CGVSP:
		cg, ok = gfx.VspExtract(data)
	case gfx.CGPMS8:
		cg, ok = gfx.Pms256Extract(data)
	case gfx.CGPMS16:
		cg, ok = gfx.Pms64kExtract(data)
	case gfx.CGBMP8:
		cg, ok = gfx.Bmp256Extract(data)
	case gfx.CGBMP24:
		cg, ok = gfx.Bmp16mExtract(data)
	case gfx.CGQNT:
		cg, ok = gfx.QntExtract(data)
	case gfx.CGJPEG:
		cg, ok = gfx.JpegExtract(data)
	case gfx.CGWEBP:
		cg, ok = gfx.WebpExtract(data)
	default:
		return nil
	}
	if !ok {
		return nil
	}
	return cg
}

// cgLoader 对应 cg.c 的 loader：先查缓存，再从 ALD 解码。
func (e *Engine) cgLoader(no int) *gfx.CG {
	if cg, ok := e.cg.cache[no]; ok {
		cg.RefCnt++
		return cg
	}
	dfile, err := e.DRI.Get(ald.DRIFileCG, no)
	if err != nil || dfile == nil {
		return nil
	}
	defer dfile.Release()

	if p := varIndex(e.cg.countVar, no+1); p != nil {
		*p++
	}
	cg := e.cgExtract(e.checkCGFormat(dfile.Bytes), dfile.Bytes)
	if cg == nil {
		return nil
	}
	// 缓存按解码后的字节数计费；超限时清掉未引用的旧项。
	size := cg.Width * cg.Height * (cg.Depth / 8)
	cg.RefCnt = 1
	for e.cg.cacheSize+size > cgCacheLimit {
		if !e.cgEvictOne() {
			// 被引用的图像仍由精灵等调用方使用。新图像可正常返回，释放时回收。
			return cg
		}
	}
	cg.Cached = true
	e.cg.cache[no] = cg
	e.cg.order = append(e.cg.order, no)
	e.cg.cacheSize += size
	return cg
}

// cgEvictOne 淘汰最旧的一项；被引用的跳过并保留。
func (e *Engine) cgEvictOne() bool {
	for range len(e.cg.order) {
		no := e.cg.order[0]
		e.cg.order = e.cg.order[1:]
		cg, ok := e.cg.cache[no]
		if !ok {
			continue
		}
		if cg.RefCnt > 0 {
			// 仍被使用：放回队尾，稍后再试。
			e.cg.order = append(e.cg.order, no)
			continue
		}
		e.cg.cacheSize -= cg.Width * cg.Height * (cg.Depth / 8)
		delete(e.cg.cache, no)
		cg.Cached = false
		cg.Free()
		return true
	}
	return false
}

// cgRelease 对应 release_cg。
func (e *Engine) cgRelease(cg *gfx.CG) {
	if cg == nil {
		return
	}
	cg.RefCnt--
	if !cg.Cached && cg.RefCnt == 0 {
		cg.Free()
	}
}

// cgSetDisplayLoc 对应 set_display_loc：算出本次绘制的左上角。
func (e *Engine) cgSetDisplayLoc(cg *gfx.CG) (x, y int) {
	switch e.cg.locPolicy {
	case cgOffsetAbsoluteGC, cgOffsetAbsoluteJC:
		return e.cg.locX, e.cg.locY
	case cgOffsetRelativeGC, cgOffsetRelativeJC:
		return cg.X + e.cg.locX, cg.Y + e.cg.locY
	default:
		return cg.X, cg.Y
	}
}

// cgSetDisplayLocation 对应 cg_set_display_location。
func (e *Engine) cgSetDisplayLocation(x, y, policy int) {
	if policy == cgOffsetAbsoluteGC || policy == cgOffsetRelativeGC {
		if e.cg.locPolicy == cgOffsetAbsoluteJC || e.cg.locPolicy == cgOffsetRelativeJC {
			e.cg.locPolicy0 = e.cg.locPolicy
			e.cg.locX0, e.cg.locY0 = e.cg.locX, e.cg.locY
		}
	}
	e.cg.locPolicy = policy
	e.cg.locX, e.cg.locY = x, y
}

// cgClearDisplayLoc 对应 clear_display_loc。
func (e *Engine) cgClearDisplayLoc() {
	switch e.cg.locPolicy {
	case cgOffsetAbsoluteGC, cgOffsetRelativeGC:
		if e.cg.locPolicy0 == cgOffsetAbsoluteJC || e.cg.locPolicy0 == cgOffsetRelativeJC {
			e.cg.locPolicy = e.cg.locPolicy0
			e.cg.locX, e.cg.locY = e.cg.locX0, e.cg.locY0
			e.cg.locPolicy0 = cgOffsetNoMove
		} else {
			e.cg.locPolicy = cgOffsetNoMove
		}
	}
}

// cgDisplay 对应 display_cg。
func (e *Engine) cgDisplay(cg *gfx.CG, x, y, spriteColor int, alphaBlend bool) {
	e.AGS.DrawCg(cg, x, y, e.cg.bright, spriteColor, alphaBlend)
	e.AGS.UpdateArea(x, y, cg.Width, cg.Height)
}

// setVSPBank 对应 set_vspbank：把调色板 bank 号写进像素高 4 位。
func setVSPBank(pic []byte, bank, width, height int) {
	pixels := width * height
	if pixels > len(pic) {
		pixels = len(pic)
	}
	for i := 0; i < pixels; i++ {
		pic[i] = pic[i]&0x0f | byte(bank)
	}
}

// cgLoad 对应 cg_load。
func (e *Engine) cgLoad(no, flg int) {
	cg := e.cgLoader(no)
	if cg == nil {
		return
	}
	bank := e.cg.vspPB
	if e.cg.fflg&0x01 != 0 && cg.Type == gfx.CGVSP {
		if bank == -1 {
			bank = cg.VSPBank
		}
		setVSPBank(cg.Pic, bank<<4, cg.Width, cg.Height)
		// 把调色板 0 号 bank 复制到目标 bank。
		if bank != 0 && len(cg.Pal) >= 256 {
			copy(cg.Pal[bank*16:bank*16+16], cg.Pal[:16])
		}
		if flg != -1 {
			flg |= bank << 4
		}
	}

	if e.cg.fflg&0x04 != 0 {
		switch cg.Type {
		case gfx.CGVSP:
			e.AGS.SetPalettes(cg.Pal, bank<<4, 16)
		case gfx.CGPMS8:
			// 不覆盖 Windows 保留区（0-9, 246-255）。
			if cg.PMSBank&1 != 0 {
				e.AGS.SetPalettes(cg.Pal[10:], 10, 6)
			}
			if cg.PMSBank&(1<<15) != 0 {
				e.AGS.SetPalettes(cg.Pal[240:], 240, 6)
			}
			for i := 1; i < 15; i++ {
				if cg.PMSBank&(1<<i) != 0 {
					e.AGS.SetPalettes(cg.Pal[i*16:], i*16, 16)
				}
			}
		case gfx.CGBMP8:
			e.AGS.SetPalettes(cg.Pal[10:], 10, 236)
		}
	}

	if e.cg.fflg&0x02 != 0 && cg.Depth == 8 {
		e.AGS.SetPaletteToSystem(0, 256)
	}

	if e.cg.fflg&0x01 != 0 {
		x, y := e.cgSetDisplayLoc(cg)
		if cg.Alpha != nil {
			e.AGS.AlphaSetPixel(x, y, cg.Width, cg.Height, cg.Alpha)
		}
		e.cgDisplay(cg, x, y, flg, flg != -1)
	}
	e.cgClearDisplayLoc()
	e.cgRelease(cg)
}

// cgLoadWithAlpha 对应 cg_load_with_alpha。
func (e *Engine) cgLoadWithAlpha(cgno, shadowno int) {
	var cg, scg *gfx.CG
	if cgno >= 0 {
		cg = e.cgLoader(cgno)
		if cg == nil {
			return
		}
		if cg.Type != gfx.CGPMS16 {
			e.logWarning("commandGX cg_no != 16bitPMS")
			e.cgRelease(cg)
			return
		}
	}
	scg = e.cgLoader(shadowno)
	if scg == nil || scg.Type != gfx.CGPMS8 {
		if scg != nil {
			e.logWarning("commandGX shadow_no != 8bitPMS")
		}
		e.cgRelease(cg)
		e.cgRelease(scg)
		return
	}
	x, y := e.cgSetDisplayLoc(scg)
	e.AGS.AlphaSetPixel(x, y, scg.Width, scg.Height, scg.Pic)
	if cg != nil {
		x, y = e.cgSetDisplayLoc(cg)
		e.cgDisplay(cg, x, y, -1, true)
	}
	e.cgClearDisplayLoc()
	e.cgRelease(cg)
	e.cgRelease(scg)
}

// cgGetInfo 对应 cg_get_info。
func (e *Engine) cgGetInfo(no int, info *gfx.Rect) {
	cg := e.cgLoader(no)
	if cg == nil {
		*info = gfx.Rect{}
		return
	}
	x, y := e.cgSetDisplayLoc(cg)
	info.X, info.Y, info.W, info.H = x, y, cg.Width, cg.Height
	e.cgRelease(cg)
}
