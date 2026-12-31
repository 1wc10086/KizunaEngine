// V 系列命令：cmdv.c 的忠实移植。
//
// 对应上游 src/cmdv.c：UnitMap（每页 UNITMAP_ATTRIB_DEPTH 个属性平面的 16 位
// 单元图）的建立、读写、波前可达性计算与贴图命令 VC/VP/VS/VG/VH/VF/VV/VR/
// VW/VE/VZ/VX/VT/VIC，以及 VA 精灵动画状态机。VB/VIP/VJ 在上游就只有
// TRACE_UNIMPLEMENTED，本移植同样只读参数并记录日志。上游没有需要跳过的
// 函数（cmdv.c 里没有窗口/调试器调用）。
//
// UnitMap 的布局与上游宏完全一致：
//
//	MAPSIZE_PER_ATTRIB = cxMap*cyMap
//	MAPSIZE_PER_PAGE   = MAPSIZE_PER_ATTRIB*UNITMAP_ATTRIB_DEPTH
//	UNITMAP_xxx(page,x,y) = UnitMap + page*MAPSIZE_PER_PAGE
//	                              + xxx*MAPSIZE_PER_ATTRIB + y*cxMap + x
//
// 见 cmdVUnitMapCell。与上游一样不做坐标检查：越界在 C 里是越界读写，
// 在 Go 里是切片越界 panic（由 Run 的 recover 转成 StepFaulted）。
//
// static 状态 → 包级 cmdV 变量（同一包内等价于上游的 translation-unit 静态
// 变量；vaReset 清零）：
//
//	UnitMap         → cmdVUnitMap
//	nPageNum        → cmdVPageNum
//	x0Map/y0Map     → cmdVX0Map/cmdVY0Map
//	cxMap/cyMap     → cmdVCxMap/cmdVCyMap
//	cxUnit/cyUnit   → cmdVCxUnit/cmdVCyUnit
//	_vh_src/_vh_dst → cmdVVhSrcBuf/cmdVVhDstBuf
//	vh_src/vh_dst   → cmdVVhSrc/cmdVVhDst（两块缓冲交换使用）
//	vh_cnt_src/dst  → cmdVVhCntSrc/cmdVVhCntDst
//	srcimg          → cmdVSrcImg
//	VAcmd           → cmdVACmd
//	inAnimation     → cmdVInAnimation
//
// 另外 nact->is_va_animation 在 engine.go 里没有字段，但同包主循环要读它，
// 所以也放在本文件：cmdVIsVaAnimation（vaReset 一并清零）。主循环在让出时应
// 像上游 nact_callback 那样在标志置位时调用 vaAnimation。
//
// 有意的偏差（均在上文或对应函数处说明）：
//   - calloc/free → make/nil（GC）；NOMEMERR 由 Go 运行时 OOM 承担。
//   - VR/VW 的裸 memcpy 改成按变量页边界的安全复制（上游越界读）。
//   - VV/VZ/VX 的页号、VA 的 p1<=0 上游不检查（越界写，UB）；这里告警跳过。
//   - vh_append_pos 的固定列表在极端地图上会溢出（C 堆溢出）；这里 append 扩容。
package engine

// ---- 上游结构体 ----

// unitMapSrcImg 对应 cmdv.c 的 UnitMapSrcImg：一页 UnitMap 的贴图来源。
type unitMapSrcImg struct {
	x0Unit  int
	y0Unit  int
	nxUnit  int
	nyUnit  int
	bSpCol  int
	fEnable bool
	useTTP  bool
	TTPunit int
}

// vaParam 对应 cmdv.c 的 VaParam：一个 VA 动画槽的状态。
type vaParam struct {
	unitWidth    int // Unit 的大小
	unitHeight   int
	patternNum   int // 图案数
	intervaltime int // 重画间隔(ms)
	srcX         int // 取得位置
	srcY         int
	startX       int // 显示位置
	startY       int
	endX         int // 移动目标
	endY         int
	saveX        int // 背景退避位置
	saveY        int
	spType       int // sprite 方式
	spCol        int // sprite 色
	state        int // 当前状态 0:停止 1:动画中
	elaspCut     int // 经过帧数（上游拼写就是 elasp，保留）
	startTime    int // 开始时刻(ms)
	totalCut     int // 总帧数
	preX         int // 上一次的位置
	preY         int
	curX         int // 当前位置
	curY         int
	draw         bool // 画 Unit？
	nomove       bool // 有无移动
	rewrite      bool // 需要刷新画面
}

// vhMark 对应 cmdv.c 的 VhMark：VH 波前列表的元素。
type vhMark struct {
	x int
	y int
}

// ---- 上游常量 ----

const (
	// UnitMap（cmdv.c 的宏）。
	unitMapDisplayPageMax     = 16  // VS 的最大页数
	unitMapVariableImmovable  = 255 // 步数涂色里“不可移动”的标记
	unitMapVariableOutOfRange = 65535
	unitMapAttribDepth        = 4
	unitMapAttribUnitNumber   = 0
	unitMapAttribVariable     = 1
	unitMapAttribWalkPaint    = 2
	unitMapAttribWalkResult   = 3

	// VA 动画状态（cmdv.c 的 VA_STOPPED/VA_RUNNING）。
	vaStopped = 0
	vaRunning = 1
	// vaCmdMax 对应 VACMD_MAX（Panyo 用到 18）。
	vaCmdMax = 20
)

// ---- cmdv.c 的 static 状态 ----

var (
	// UnitMap 是整个 UnitMap 的扁平存储（上游 vmvar_t *UnitMap）。
	cmdVUnitMap []VMVar
	// VC 命令参数。
	cmdVPageNum int
	cmdVX0Map   int
	cmdVY0Map   int
	cmdVCxMap   int
	cmdVCyMap   int
	cmdVCxUnit  int
	cmdVCyUnit  int

	// VH 命令的双缓冲波前列表：Buf 是两块原始分配，Src/Dst 是交换使用的视图。
	cmdVVhSrcBuf []vhMark
	cmdVVhDstBuf []vhMark
	cmdVVhSrc    []vhMark
	cmdVVhDst    []vhMark
	cmdVVhCntSrc int
	cmdVVhCntDst int

	// VP 命令：每页的贴图来源。
	cmdVSrcImg []unitMapSrcImg

	// VA 命令：20 个动画槽。
	cmdVACmd [vaCmdMax]vaParam

	// inAnimation 上游只写不读（画面更新中的重入标记），保留以保持状态一致。
	cmdVInAnimation bool
	// cmdVIsVaAnimation 对应 nact->is_va_animation：VA 后台动画是否在跑。
	cmdVIsVaAnimation bool
)

// ---- UnitMap 访问宏 ----

// cmdVMapSizePerAttrib 对应 MAPSIZE_PER_ATTRIB。
func cmdVMapSizePerAttrib() int { return cmdVCxMap * cmdVCyMap }

// cmdVMapSizePerPage 对应 MAPSIZE_PER_PAGE。
func cmdVMapSizePerPage() int { return cmdVMapSizePerAttrib() * unitMapAttribDepth }

// cmdVUnitMapCell 对应 UNITMAP_UNITNUMBER/VARIABLE/WALKPAINT/WALKRESULT 宏：
// 返回 page 页 attr 属性平面 (x,y) 的单元。
//
// 偏移公式与上游宏逐项相同：page*每页大小 + attr*每属性大小 + y*cxMap + x。
// 与上游一样不做坐标检查：越界在 C 里是越界读写，在 Go 里是切片越界 panic。
func cmdVUnitMapCell(page, attr, x, y int) *VMVar {
	return &cmdVUnitMap[page*cmdVMapSizePerPage()+attr*cmdVMapSizePerAttrib()+y*cmdVCxMap+x]
}

// cmdVUnitMapPlane 返回 page 页 attr 平面的视图，供 VR/VW 的 memcpy 使用。
func cmdVUnitMapPlane(page, attr int) []VMVar {
	start := page*cmdVMapSizePerPage() + attr*cmdVMapSizePerAttrib()
	return cmdVUnitMap[start : start+cmdVMapSizePerAttrib()]
}

// cmdVAbs 是 C 的 abs：只用于 VH 的曼哈顿距离。
func cmdVAbs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// ---- 命令 ----

// commandVC 对应 cmdv.c 的 commandVC（Rance4）：建立 UnitMap。
//
// 参数依次是页数、显示原点、地图格数、单元像素尺寸。分配失败在上游是
// NOMEMERR（终止）；Go 的 make 只在真正 OOM 时由运行时终止。
func (e *Engine) commandVC() {
	cmdVPageNum = e.getCaliValue()
	cmdVX0Map = e.getCaliValue()
	cmdVY0Map = e.getCaliValue()
	cmdVCxMap = e.getCaliValue()
	cmdVCyMap = e.getCaliValue()
	cmdVCxUnit = e.getCaliValue()
	cmdVCyUnit = e.getCaliValue()

	if cmdVUnitMap != nil {
		// 上游 free(UnitMap/srcimg/_vh_src/_vh_dst)，但不清空指针，
		// 之后可能继续解引用已释放内存（UB）。这里置 nil 交给 GC，
		// 后续误用会变成明确的切片 panic 而不是内存破坏。
		cmdVUnitMap = nil
		cmdVSrcImg = nil
		cmdVVhSrcBuf = nil
		cmdVVhDstBuf = nil
		cmdVVhSrc = nil
		cmdVVhDst = nil
	}

	if cmdVPageNum > unitMapDisplayPageMax {
		e.logWarning("VC nPageNum too big %d", cmdVPageNum)
		e.SysVar[0] = 0
		return
	}

	// calloc(...)：make 同样清零。cali 的值是 uint16，乘积非负。
	cmdVUnitMap = make([]VMVar, cmdVCxMap*cmdVCyMap*cmdVPageNum*unitMapAttribDepth)
	cmdVSrcImg = make([]unitMapSrcImg, cmdVPageNum)

	cmdVVhSrcBuf = make([]vhMark, 3*(cmdVCxMap+cmdVCyMap))
	cmdVVhDstBuf = make([]vhMark, 3*(cmdVCxMap+cmdVCyMap))

	e.SysVar[0] = 1
}

// commandVP 对应 cmdv.c 的 commandVP（T2）：设置某页的单元贴图来源。
func (e *Engine) commandVP() {
	nPage := e.getCaliValue()
	x0Unit := e.getCaliValue()
	y0Unit := e.getCaliValue()
	nxUnit := e.getCaliValue()
	nyUnit := e.getCaliValue()
	bSpCol := e.getCaliValue()

	if nPage >= cmdVPageNum {
		e.logWarning("VP nPage too large %d", nPage)
		return
	}

	cmdVSrcImg[nPage].x0Unit = x0Unit
	cmdVSrcImg[nPage].y0Unit = y0Unit
	cmdVSrcImg[nPage].nxUnit = nxUnit
	cmdVSrcImg[nPage].nyUnit = nyUnit
	cmdVSrcImg[nPage].bSpCol = bSpCol
	cmdVSrcImg[nPage].useTTP = false
	cmdVSrcImg[nPage].fEnable = true
}

// commandVS 对应 cmdv.c 的 commandVS（Rance4）：写一个 UnitMap 单元。
func (e *Engine) commandVS() {
	nPage := e.getCaliValue()
	nType := e.getCaliValue()
	x := e.getCaliValue()
	y := e.getCaliValue()
	wData := e.getCaliValue()

	if nPage >= cmdVPageNum {
		e.logWarning("VS nPage too large %d", nPage)
		return
	}
	if x >= cmdVCxMap || x < 0 {
		e.logWarning("VS x out of range %d", x)
		return
	}
	if y >= cmdVCyMap || y < 0 {
		e.logWarning("VS y out of range %d", y)
		return
	}
	if wData < 0 {
		e.logWarning("VS wData illegal value %d", wData)
		return
	}

	// 上游注释：sysVar[0] 不能回写值，所以旧代码被注释掉了。
	switch nType {
	case 1:
		*cmdVUnitMapCell(nPage, unitMapAttribUnitNumber, x, y) = VMVar(wData)
	case 2:
		*cmdVUnitMapCell(nPage, unitMapAttribVariable, x, y) = VMVar(wData)
	case 3:
		*cmdVUnitMapCell(nPage, unitMapAttribWalkPaint, x, y) = VMVar(wData)
	case 4:
		*cmdVUnitMapCell(nPage, unitMapAttribWalkResult, x, y) = VMVar(wData)
	default:
		e.logWarning("VS unknown type %d", nType)
	}
}

// commandVG 对应 cmdv.c 的 commandVG（Rance4）：读一个 UnitMap 单元到 sysVar[0]。
func (e *Engine) commandVG() {
	nPage := e.getCaliValue()
	nType := e.getCaliValue()
	x := e.getCaliValue()
	y := e.getCaliValue()

	if nPage >= cmdVPageNum {
		e.logWarning("VG nPage too large %d", nPage)
		return
	}
	if x >= cmdVCxMap || x < 0 {
		e.logInfo("VG x out of range %d", x)
		e.SysVar[0] = unitMapVariableOutOfRange
		return
	}
	if y >= cmdVCyMap || y < 0 {
		e.logInfo("VG y out of range %d", y)
		e.SysVar[0] = unitMapVariableOutOfRange
		return
	}

	switch nType {
	case 1:
		e.SysVar[0] = *cmdVUnitMapCell(nPage, unitMapAttribUnitNumber, x, y)
	case 2:
		e.SysVar[0] = *cmdVUnitMapCell(nPage, unitMapAttribVariable, x, y)
	case 3:
		e.SysVar[0] = *cmdVUnitMapCell(nPage, unitMapAttribWalkPaint, x, y)
	case 4:
		e.SysVar[0] = *cmdVUnitMapCell(nPage, unitMapAttribWalkResult, x, y)
	default:
		e.logWarning("VG unknown type %d", nType)
	}
}

// commandVH 对应 cmdv.c 的 commandVH（Rance4）：从 (x,y) 起做波前扩散，
// 在 WALKRESULT 平面标出 max 步内可到达的格子（不可达/障碍为 255）。
//
// 算法：先把“超过 max 步”“障碍物”的格子标 255，其余清 0；再用两张
// VhMark 列表逐层扩展（每层曼哈顿距离 +1），遇到已标记的格子就跳过；
// 最后把仍然为 0（被障碍围住的封闭区域）标 255，起点本身恢复 0。
func (e *Engine) commandVH() {
	nPage := e.getCaliValue()
	x := e.getCaliValue()
	y := e.getCaliValue()
	width := e.getCaliValue()
	height := e.getCaliValue()
	maxWalk := e.getCaliValue()

	if nPage >= cmdVPageNum {
		e.logWarning("VH nPage too large %d", nPage)
		return
	}
	if x >= cmdVCxMap || x < 0 {
		e.logWarning("VH x out of range %d", x)
		return
	}
	if y >= cmdVCyMap || y < 0 {
		e.logWarning("VH y out of range %d", y)
		return
	}

	if maxWalk == 0 {
		for yy := 0; yy < cmdVCyMap; yy++ {
			for xx := 0; xx < cmdVCxMap; xx++ {
				*cmdVUnitMapCell(nPage, unitMapAttribWalkResult, xx, yy) = unitMapVariableImmovable
			}
		}
		// 自己本身是 0。
		*cmdVUnitMapCell(nPage, unitMapAttribWalkResult, x, y) = 0
		return
	}

	maxfoot := min(maxWalk, unitMapVariableImmovable)
	lmtx := max(0, x-maxfoot)
	lmty := max(0, y-maxfoot)
	lmtw := min(maxfoot+cmdVCxMap-x, min(cmdVCxMap, 2*maxfoot+1))
	lmth := min(maxfoot+cmdVCyMap-y, min(cmdVCyMap, 2*maxfoot+1))

	for yy := 0; yy < cmdVCyMap; yy++ {
		for xx := 0; xx < cmdVCxMap; xx++ {
			switch {
			case maxfoot < cmdVAbs(yy-y)+cmdVAbs(xx-x):
				// 超出最大步数。
				*cmdVUnitMapCell(nPage, unitMapAttribWalkResult, xx, yy) = unitMapVariableImmovable
			case *cmdVUnitMapCell(nPage, unitMapAttribWalkPaint, xx, yy) >= unitMapVariableImmovable:
				// 障碍物。
				*cmdVUnitMapCell(nPage, unitMapAttribWalkResult, xx, yy) = unitMapVariableImmovable
			default:
				// 都不是就先清 0。
				*cmdVUnitMapCell(nPage, unitMapAttribWalkResult, xx, yy) = 0
			}
		}
	}

	// 决定不可移动区域：矩形覆盖处只要有 255 就整格标 255。
	if width > 1 || height > 1 {
		for yy := 0; yy < lmth; yy++ {
			for xx := 0; xx < lmtw; xx++ {
				if vhCheckImmovableArea(nPage, xx+lmtx, yy+lmty, width, height) {
					*cmdVUnitMapCell(nPage, unitMapAttribWalkResult, xx+lmtx, yy+lmty) = unitMapVariableImmovable
				}
			}
		}
	}

	// 初始化列表：起点入队。
	cmdVVhSrc = cmdVVhSrcBuf
	cmdVVhDst = cmdVVhDstBuf
	cmdVVhSrc[0] = vhMark{x: x, y: y}
	cmdVVhCntSrc = 1
	cmdVVhCntDst = 0
	n := 1

	for {
		for i := 0; i < cmdVVhCntSrc; i++ {
			vhCheckUDLR(n, nPage, cmdVVhSrc[i].x, cmdVVhSrc[i].y)
		}
		if cmdVVhCntDst == 0 {
			break // 没有未踏地了。
		}
		vhCopyToSrc()
		if n >= maxfoot {
			break // 标到 maxfoot 了。
		}
		n++
	}

	// 封闭区域标 255。
	for yy := 0; yy < lmth; yy++ {
		for xx := 0; xx < lmtw; xx++ {
			if *cmdVUnitMapCell(nPage, unitMapAttribWalkResult, xx+lmtx, yy+lmty) == 0 {
				*cmdVUnitMapCell(nPage, unitMapAttribWalkResult, xx+lmtx, yy+lmty) = unitMapVariableImmovable
			}
		}
	}

	// 自己本身是 0。
	*cmdVUnitMapCell(nPage, unitMapAttribWalkResult, x, y) = 0
}

// commandVF 对应 cmdv.c 的 commandVF（Panyo）：把每页的单元图画到屏幕上。
func (e *Engine) commandVF() {
	for i := 0; i < cmdVPageNum; i++ {
		img := &cmdVSrcImg[i]
		if !img.fEnable {
			continue
		}
		for y := 0; y < cmdVCyMap; y++ {
			for x := 0; x < cmdVCxMap; x++ {
				unit := int(*cmdVUnitMapCell(i, unitMapAttribUnitNumber, x, y))
				if img.useTTP && img.TTPunit == unit {
					continue
				}
				// 上游不检查 nxUnit：为 0 时 C 是 SIGFPE，Go 是除零 panic。
				unitX := unit % img.nxUnit
				unitY := unit / img.nxUnit
				if img.bSpCol == 256 {
					e.AGS.CopyArea(img.x0Unit+cmdVCxUnit*unitX, img.y0Unit+cmdVCyUnit*unitY,
						cmdVCxUnit, cmdVCyUnit, cmdVX0Map+x*cmdVCxUnit, cmdVY0Map+y*cmdVCyUnit)
				} else {
					e.AGS.CopyAreaSP(img.x0Unit+cmdVCxUnit*unitX, img.y0Unit+cmdVCyUnit*unitY,
						cmdVCxUnit, cmdVCyUnit, cmdVX0Map+x*cmdVCxUnit, cmdVY0Map+y*cmdVCyUnit, uint32(img.bSpCol))
				}
			}
		}
	}
	e.AGS.UpdateArea(cmdVX0Map, cmdVY0Map, cmdVCxMap*cmdVCxUnit, cmdVCyMap*cmdVCyUnit)
}

// commandVV 对应 cmdv.c 的 commandVV（T2）：开关某页的显示。
func (e *Engine) commandVV() {
	nPage := e.getCaliValue()
	fEnable := e.getCaliValue()

	// 上游不检查页号（越界写是 UB）；这里告警跳过。
	if nPage < 0 || nPage >= len(cmdVSrcImg) {
		e.logWarning("VV nPage too large %d", nPage)
		return
	}
	cmdVSrcImg[nPage].fEnable = fEnable == 1
}

// commandVR 对应 cmdv.c 的 commandVR（Rance4）：把变量数组整块写进某页某属性平面。
//
// 上游取 getCaliVariable 的裸指针做 memcpy(dst=UnitMap, src=var)。这里用
// getCaliArray 保留 VarRef（两者读取的剧本字节完全相同），再按变量页边界复制；
// 上游越过页尾读的是相邻内存，这里停在页尾。
func (e *Engine) commandVR() {
	nPage := e.getCaliValue()
	nType := e.getCaliValue()
	var ref VarRef
	ok := e.getCaliArray(&ref)

	if nPage >= cmdVPageNum {
		e.logWarning("VR nPage too large %d", nPage)
		return
	}

	var attr int
	switch nType {
	case 1:
		attr = unitMapAttribUnitNumber
	case 2:
		attr = unitMapAttribVariable
	case 3:
		attr = unitMapAttribWalkPaint
	case 4:
		attr = unitMapAttribWalkResult
	default:
		e.logWarning("VR unknown type %d", nType)
		return
	}
	if !ok {
		// 上游拿到 NULL 指针，memcpy 立即崩溃。
		e.logWarning("VR: invalid variable reference")
		return
	}

	src := cmdVUnitMapPlane(nPage, attr)
	for i := range src {
		r := ref
		r.Index += i
		p := e.vResolveRef(&r)
		if p == nil {
			e.logWarning("%03d:%05x: VR copy exceeds variable page", e.slGetPage(), e.slGetIndex())
			break
		}
		src[i] = *p
	}
}

// commandVW 对应 cmdv.c 的 commandVW（Rance4）：把某页某属性平面整块读进变量数组。
//
// 上游 memcpy(dst=var, src=UnitMap)。与 commandVR 相同：用 VarRef 替代裸指针，
// 越过变量页时安全停止。
func (e *Engine) commandVW() {
	nPage := e.getCaliValue()
	nType := e.getCaliValue()
	var ref VarRef
	ok := e.getCaliArray(&ref)

	if nPage >= cmdVPageNum {
		e.logWarning("VW nPage too large %d", nPage)
		return
	}

	var attr int
	switch nType {
	case 1:
		attr = unitMapAttribUnitNumber
	case 2:
		attr = unitMapAttribVariable
	case 3:
		attr = unitMapAttribWalkPaint
	case 4:
		attr = unitMapAttribWalkResult
	default:
		e.logWarning("VW unknown type %d", nType)
		return
	}
	if !ok {
		e.logWarning("VW: invalid variable reference")
		return
	}

	dst := cmdVUnitMapPlane(nPage, attr)
	for i := range dst {
		r := ref
		r.Index += i
		p := e.vResolveRef(&r)
		if p == nil {
			e.logWarning("%03d:%05x: VW copy exceeds variable page", e.slGetPage(), e.slGetIndex())
			break
		}
		*p = dst[i]
	}
}

// commandVE 对应 cmdv.c 的 commandVE（T2）：按矩形区域逐格贴图。
// 区域超出地图的部分用 out_ptn 作为单元号。
func (e *Engine) commandVE() {
	x := e.getCaliValue()
	y := e.getCaliValue()
	width := e.getCaliValue()
	height := e.getCaliValue()
	outPtn := e.getCaliValue()
	flag := e.getCaliValue()

	if flag == 1 {
		e.logWarning("VE flag1 is not yet")
	}

	for i := 0; i < cmdVPageNum; i++ {
		img := &cmdVSrcImg[i]
		// 由 VV 控制。
		if !img.fEnable {
			continue
		}
		for yy := y; yy < y+height; yy++ {
			for xx := x; xx < x+width; xx++ {
				var unit int
				if xx >= cmdVCxMap || yy >= cmdVCyMap {
					unit = outPtn
				} else {
					unit = int(*cmdVUnitMapCell(i, unitMapAttribUnitNumber, xx, yy))
				}
				if img.useTTP && img.TTPunit == unit {
					continue
				}
				unitX := unit % img.nxUnit
				unitY := unit / img.nxUnit
				e.AGS.CopyAreaSP(img.x0Unit+cmdVCxUnit*unitX, img.y0Unit+cmdVCyUnit*unitY,
					cmdVCxUnit, cmdVCyUnit, cmdVX0Map+(xx-x)*cmdVCxUnit, cmdVY0Map+(yy-y)*cmdVCyUnit,
					uint32(img.bSpCol))
			}
		}
	}

	e.AGS.UpdateArea(cmdVX0Map, cmdVY0Map, cmdVCxMap*cmdVCxUnit, cmdVCyMap*cmdVCyUnit)
}

// commandVZ 对应 cmdv.c 的 commandVZ（T2）：杂项设置。
// 注意第一个参数是原始字节 sl_getc，不是 cali 表达式。
func (e *Engine) commandVZ() {
	p1 := int(e.slGetc())
	p2 := e.getCaliValue()
	p3 := e.getCaliValue()

	switch p1 {
	case 0:
		// 上游不检查页号（越界写是 UB）；这里告警跳过。
		if p2 < 0 || p2 >= len(cmdVSrcImg) {
			e.logWarning("VZ page out of range %d", p2)
			return
		}
		cmdVSrcImg[p2].useTTP = false
	case 1:
		if p2 < 0 || p2 >= len(cmdVSrcImg) {
			e.logWarning("VZ page out of range %d", p2)
			return
		}
		cmdVSrcImg[p2].useTTP = true
		cmdVSrcImg[p2].TTPunit = p3
	case 2:
		cmdVX0Map = p2
		cmdVY0Map = p3
	case 3:
		cmdVCxUnit = p2
		cmdVCyUnit = p3
	default:
		e.logWarning("unknown VZ %d:", p1)
	}
}

// commandVX 对应 cmdv.c 的 commandVX（T2）：修改某页的贴图来源参数。
func (e *Engine) commandVX() {
	p1 := e.getCaliValue()
	p2 := e.getCaliValue()
	p3 := e.getCaliValue()
	p4 := e.getCaliValue()

	switch p1 {
	case 0:
		if p2 < 0 || p2 >= len(cmdVSrcImg) {
			e.logWarning("VX page out of range %d", p2)
			return
		}
		cmdVSrcImg[p2].x0Unit = p3
		cmdVSrcImg[p2].y0Unit = p4
	case 1:
		if p2 < 0 || p2 >= len(cmdVSrcImg) {
			e.logWarning("VX page out of range %d", p2)
			return
		}
		cmdVSrcImg[p2].nxUnit = p3
		cmdVSrcImg[p2].nyUnit = p4
	case 2:
		if p2 < 0 || p2 >= len(cmdVSrcImg) {
			e.logWarning("VX page out of range %d", p2)
			return
		}
		cmdVSrcImg[p2].bSpCol = p3
	case 3:
		// 上游注释：かえるにょ国にょアリス 里出过问题，暂时不调用 commandVF()。
	default:
		e.logWarning("VX unknown command %d:", p1)
	}
}

// commandVT 对应 cmdv.c 的 commandVT（Panyo）：在属性平面之间整块搬运。
func (e *Engine) commandVT() {
	sp := e.getCaliValue()
	sa := e.getCaliValue()
	sx := e.getCaliValue()
	sy := e.getCaliValue()
	width := e.getCaliValue()
	height := e.getCaliValue()
	dp := e.getCaliValue()
	da := e.getCaliValue()
	dx := e.getCaliValue()
	dy := e.getCaliValue()

	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			var u int
			switch sa {
			case 1:
				u = int(*cmdVUnitMapCell(sp, unitMapAttribUnitNumber, sx+x, sy+y))
			case 2:
				u = int(*cmdVUnitMapCell(sp, unitMapAttribVariable, sx+x, sy+y))
			case 3:
				u = int(*cmdVUnitMapCell(sp, unitMapAttribWalkPaint, sx+x, sy+y))
			case 4:
				u = int(*cmdVUnitMapCell(sp, unitMapAttribWalkResult, sx+x, sy+y))
			default:
				e.logWarning("VT unknown type %d", sa)
				u = 0
			}
			switch da {
			case 1:
				*cmdVUnitMapCell(dp, unitMapAttribUnitNumber, dx+x, dy+y) = VMVar(u)
			case 2:
				*cmdVUnitMapCell(dp, unitMapAttribVariable, dx+x, dy+y) = VMVar(u)
			case 3:
				*cmdVUnitMapCell(dp, unitMapAttribWalkPaint, dx+x, dy+y) = VMVar(u)
			case 4:
				*cmdVUnitMapCell(dp, unitMapAttribWalkResult, dx+x, dy+y) = VMVar(u)
			}
		}
	}
}

// commandVB 对应 cmdv.c 的 commandVB：上游未实现，只读参数。
func (e *Engine) commandVB() {
	page := e.getCaliValue()
	typ := e.getCaliValue()
	xPos := e.getCaliValue()
	yPos := e.getCaliValue()
	xSize := e.getCaliValue()
	ySize := e.getCaliValue()
	data := e.getCaliValue()

	e.logInfo("VB unimplemented: %d,%d,%d,%d,%d,%d,%d", page, typ, xPos, yPos, xSize, ySize, data)
}

// commandVIC 对应 cmdv.c 的 commandVIC（Panyo）：从 (sx,sy) 起贴一块区域。
func (e *Engine) commandVIC() {
	sx := e.getCaliValue()
	sy := e.getCaliValue()
	width := e.getCaliValue()
	height := e.getCaliValue()

	for i := 0; i < cmdVPageNum; i++ {
		img := &cmdVSrcImg[i]
		if !img.fEnable {
			continue
		}
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				unit := int(*cmdVUnitMapCell(i, unitMapAttribUnitNumber, sx+x, sy+y))
				if img.useTTP && img.TTPunit == unit {
					continue
				}
				unitX := unit % img.nxUnit
				unitY := unit / img.nxUnit
				e.AGS.CopyAreaSP(img.x0Unit+cmdVCxUnit*unitX, img.y0Unit+cmdVCyUnit*unitY,
					cmdVCxUnit, cmdVCyUnit, cmdVX0Map+(sx+x)*cmdVCxUnit, cmdVY0Map+(sy+y)*cmdVCyUnit,
					uint32(img.bSpCol))
			}
		}
	}
	e.AGS.UpdateArea(cmdVX0Map+sx*cmdVCxUnit, cmdVY0Map+sy*cmdVCyUnit, width*cmdVCxUnit, height*cmdVCyUnit)
}

// commandVIP 对应 cmdv.c 的 commandVIP：上游未实现，只读参数。
func (e *Engine) commandVIP() {
	x := e.getCaliValue()
	y := e.getCaliValue()
	width := e.getCaliValue()
	height := e.getCaliValue()

	e.logInfo("VIP unimplemented: %d,%d,%d,%d", x, y, width, height)
}

// commandVJ 对应 cmdv.c 的 commandVJ：加权步数涂色，上游未实现，只读参数。
func (e *Engine) commandVJ() {
	page := e.getCaliValue()
	x := e.getCaliValue()
	y := e.getCaliValue()
	maxWalk := e.getCaliValue()

	e.logInfo("VJ unimplemented: %d,%d,%d,%d", page, x, y, maxWalk)
}

// commandVA 对应 cmdv.c 的 commandVA（Panyo）：精灵动画控制。
//
// no 是子命令（原始字节），p1 是动画槽号（1 基，上游 p1-- 后使用）。
// no>=10 的两个参数是变量位置，其余子命令是两个 cali 值。
// p2=0 停止，p2=1 后台启动，p2=2 前台等到结束，p2=3 前台等到结束或按键。
func (e *Engine) commandVA() {
	no := int(e.slGetc())
	p1 := e.getCaliValue()
	var p2, p3 int
	var var1, var2 *VMVar

	if no >= 10 {
		var1 = e.getCaliVariable()
		var2 = e.getCaliVariable()
	} else {
		p2 = e.getCaliValue()
		p3 = e.getCaliValue()
	}

	if p1 > vaCmdMax {
		e.logWarning("VA p1 is too lagrge %d", p1) // 上游原拼写。
		return
	}
	if p1 <= 0 {
		// 上游 p1-- 后是 VAcmd[-1]，越界写（UB）。Go 里拒绝，避免 panic。
		e.logWarning("VA p1 is too small %d", p1)
		return
	}
	p1--

	switch no {
	case 0:
		if p2 == 0 {
			// 停止。
			cmdVInAnimation = true
			cmdVACmd[p1].state = vaStopped
			cmdVACmd[p1].draw = true
			if p3 == 0 {
				// 擦掉 Unit。
				e.vaRestoreUnit(p1)
				e.vaUpdatePreArea(p1)
			} else {
				// 画 Unit。
				e.vaDrawUnit(p1)
				e.vaUpdateUnit(p1)
			}
			cmdVACmd[p1].draw = false
		} else {
			// 开始（p3=帧数，0:无限？上游的实际行为是只更新一帧就停）。
			cmdVInAnimation = true
			cmdVACmd[p1].elaspCut = 0
			cmdVACmd[p1].startTime = int(e.nowMS) // sys_get_ticks
			cmdVACmd[p1].totalCut = p3

			if p3 == 0 {
				cmdVACmd[p1].nomove = true
			} else if cmdVACmd[p1].startX == cmdVACmd[p1].endX && cmdVACmd[p1].startY == cmdVACmd[p1].endY {
				cmdVACmd[p1].nomove = true
			} else {
				cmdVACmd[p1].nomove = false
			}

			cmdVIsVaAnimation = true
			cmdVACmd[p1].state = vaRunning
			cmdVACmd[p1].draw = true
			e.vaDrawUnit(p1)
			e.vaUpdateUnit(p1)

			if p2 == 2 {
				// 无按键跳过，p3=0 不可指定。
				cmdVACmd[p1].rewrite = true
				for cmdVACmd[p1].state == vaRunning {
					e.vaAnimationAlone(p1)
					e.sleep(10)
				}
				e.vaDrawUnit(p1)
				e.vaUpdateUnit(p1)
			} else if p2 == 3 {
				// 有按键跳过，p3=0 不可指定。
				key := 0
				cmdVACmd[p1].rewrite = true
				for cmdVACmd[p1].state == vaRunning {
					e.vaAnimationAlone(p1)
					e.sleep(10)
					key = e.getInputInfo()
					if key != 0 {
						e.SysVar[0] = VMVar(key)
						// 这次输入已被动画消费：清掉一次性脉冲，
						// 否则紧随其后的 keyWait 会立即返回（触摸宿主
						// 没有“按住”状态，脉冲就是唯一的按下事件）。
						e.inputPulse = 0
						break
					}
				}
				e.vaDrawUnit(p1)
				e.vaUpdateUnit(p1)
			}
			// 其它 p2：立刻把控制权还给脚本，动画由主循环的 vaAnimation 推进。
		}
	case 1:
		// 显示位置。
		cmdVACmd[p1].curX = p2
		cmdVACmd[p1].preX = p2
		cmdVACmd[p1].startX = p2
		cmdVACmd[p1].curY = p3
		cmdVACmd[p1].preY = p3
		cmdVACmd[p1].startY = p3
	case 2:
		// 移动目标（结束后自动停止）。
		cmdVACmd[p1].endX = p2
		cmdVACmd[p1].endY = p3
	case 3:
		// 尺寸。
		cmdVACmd[p1].unitWidth = p2
		cmdVACmd[p1].unitHeight = p3
	case 4:
		// 图案数、重画间隔（1/100 秒）。
		cmdVACmd[p1].patternNum = p2
		cmdVACmd[p1].intervaltime = p3 * 10
	case 5:
		// 取得位置。
		cmdVACmd[p1].srcX = p2
		cmdVACmd[p1].srcY = p3
	case 6:
		// 背景退避位置。
		cmdVACmd[p1].saveX = p2
		cmdVACmd[p1].saveY = p3
	case 7:
		// sprite 方式与颜色：p2=0 普通拷贝，1 指定色，2 阴影数据。
		cmdVACmd[p1].spType = p2
		cmdVACmd[p1].spCol = p3
	case 10:
		// 状态取得（var1=0:停止 1:动，var2=帧号）。
		if var1 == nil || var2 == nil {
			e.logWarning("VA 10: invalid variable reference")
			return
		}
		if cmdVACmd[p1].state == vaStopped {
			*var1 = 0
		} else {
			*var1 = 1
		}
		*var2 = VMVar(cmdVACmd[p1].elaspCut)
		e.schedOnEvent(schedVAStatusCheck)
	case 11:
		// 位置取得。
		if var1 == nil || var2 == nil {
			e.logWarning("VA 11: invalid variable reference")
			return
		}
		*var1 = VMVar(cmdVACmd[p1].curX)
		*var2 = VMVar(cmdVACmd[p1].curY)
		e.schedOnEvent(schedVAStatusCheck)
	default:
		e.logWarning("Unknown VA command %d", no)
	}
}

// ---- VH 的内部函数 ----

// vhCheckImmovableArea 对应 vh_checkImmovableArea：矩形越出地图，
// 或矩形内有不可移动标记（255）时返回 true。
func vhCheckImmovableArea(page, x, y, w, h int) bool {
	if x+w > cmdVCxMap {
		return true
	}
	if y+h > cmdVCyMap {
		return true
	}
	for _y := y; _y < y+h; _y++ {
		for _x := x; _x < x+w; _x++ {
			if *cmdVUnitMapCell(page, unitMapAttribWalkResult, _x, _y) == 255 {
				return true
			}
		}
	}
	return false
}

// vhAppendPos 对应 vh_append_pos：把坐标追加到 Dst 列表。
//
// 上游往固定大小的 _vh_dst（3*(cxMap+cyMap) 项）里写并自增计数；
// 大而开阔的地图上可能越过容量（C 里是堆溢出）。Go 用 append 扩容，
// 保证内存安全，算法语义不变。
func vhAppendPos(x, y int) {
	if cmdVVhCntDst >= len(cmdVVhDst) {
		cmdVVhDst = append(cmdVVhDst, vhMark{})
	}
	cmdVVhDst[cmdVVhCntDst].x = x
	cmdVVhDst[cmdVVhCntDst].y = y
	cmdVVhCntDst++
}

// vhCopyToSrc 对应 vh_copy_to_src：交换 src/dst 列表。
func vhCopyToSrc() {
	cmdVVhSrc, cmdVVhDst = cmdVVhDst, cmdVVhSrc
	cmdVVhCntSrc = cmdVVhCntDst
	cmdVVhCntDst = 0
}

// vhCheckUDLR 对应 vh_check_udlr：上下左右未踏地（0）则标成 n 并入队。
func vhCheckUDLR(n, nPage, x, y int) {
	if x > 0 {
		if *cmdVUnitMapCell(nPage, unitMapAttribWalkResult, x-1, y) == 0 {
			*cmdVUnitMapCell(nPage, unitMapAttribWalkResult, x-1, y) = VMVar(n)
			vhAppendPos(x-1, y)
		}
	}
	if x < cmdVCxMap-1 {
		if *cmdVUnitMapCell(nPage, unitMapAttribWalkResult, x+1, y) == 0 {
			*cmdVUnitMapCell(nPage, unitMapAttribWalkResult, x+1, y) = VMVar(n)
			vhAppendPos(x+1, y)
		}
	}
	if y > 0 {
		if *cmdVUnitMapCell(nPage, unitMapAttribWalkResult, x, y-1) == 0 {
			*cmdVUnitMapCell(nPage, unitMapAttribWalkResult, x, y-1) = VMVar(n)
			vhAppendPos(x, y-1)
		}
	}
	if y < cmdVCyMap-1 {
		if *cmdVUnitMapCell(nPage, unitMapAttribWalkResult, x, y+1) == 0 {
			*cmdVUnitMapCell(nPage, unitMapAttribWalkResult, x, y+1) = VMVar(n)
			vhAppendPos(x, y+1)
		}
	}
}

// ---- VA 动画 ----

// vaDrawUnit 对应 va_drawUnit：先把当前区域存到退避位置，再按当前帧画 Unit。
func (e *Engine) vaDrawUnit(no int) {
	// 上游不检查 patternNum：为 0 时 C 是 SIGFPE，Go 是除零 panic。
	unitno := cmdVACmd[no].elaspCut % cmdVACmd[no].patternNum
	unitX := unitno % 10 // 上游注释：し〜らないっと :-p
	unitY := unitno / 10

	// 保存背景。
	e.AGS.CopyArea(cmdVACmd[no].curX, cmdVACmd[no].curY, cmdVACmd[no].unitWidth, cmdVACmd[no].unitHeight,
		cmdVACmd[no].saveX, cmdVACmd[no].saveY)
	// 画 Unit。
	switch cmdVACmd[no].spType {
	case 0:
		e.AGS.CopyArea(cmdVACmd[no].srcX+cmdVACmd[no].unitWidth*unitX,
			cmdVACmd[no].srcY+cmdVACmd[no].unitHeight*unitY,
			cmdVACmd[no].unitWidth, cmdVACmd[no].unitHeight,
			cmdVACmd[no].curX, cmdVACmd[no].curY)
	case 1:
		e.AGS.CopyAreaSP(cmdVACmd[no].srcX+cmdVACmd[no].unitWidth*unitX,
			cmdVACmd[no].srcY+cmdVACmd[no].unitHeight*unitY,
			cmdVACmd[no].unitWidth, cmdVACmd[no].unitHeight,
			cmdVACmd[no].curX, cmdVACmd[no].curY,
			uint32(cmdVACmd[no].spCol))
	}
}

// vaRestoreUnit 对应 va_restoreUnit：把退避的背景贴回上一次的位置。
func (e *Engine) vaRestoreUnit(no int) {
	e.AGS.CopyArea(cmdVACmd[no].saveX, cmdVACmd[no].saveY, cmdVACmd[no].unitWidth, cmdVACmd[no].unitHeight,
		cmdVACmd[no].preX, cmdVACmd[no].preY)
}

// vaUpdateUnit 对应 va_updateUnit：刷新当前 Unit 区域。
func (e *Engine) vaUpdateUnit(i int) {
	e.AGS.UpdateArea(cmdVACmd[i].curX, cmdVACmd[i].curY, cmdVACmd[i].unitWidth, cmdVACmd[i].unitHeight)
}

// vaUpdatePreArea 对应 va_updatePreArea：刷新上一次的 Unit 区域。
func (e *Engine) vaUpdatePreArea(i int) {
	e.AGS.UpdateArea(cmdVACmd[i].preX, cmdVACmd[i].preY, cmdVACmd[i].unitWidth, cmdVACmd[i].unitHeight)
}

// vaAnimation 对应 cmdv.c 的 va_animation：由主循环每帧调用，
// 推进所有后台动画并把待重画的 Unit 重画一遍。
func (e *Engine) vaAnimation() {
	e.vaUpdate()

	cmdVInAnimation = true

	for i := 0; i < vaCmdMax; i++ {
		if cmdVACmd[i].state == vaStopped {
			continue
		}
		if !cmdVACmd[i].rewrite {
			continue
		}
		if cmdVACmd[i].draw {
			e.vaRestoreUnit(i)
			e.vaDrawUnit(i)
		}
		x := min(cmdVACmd[i].curX, cmdVACmd[i].preX)
		y := min(cmdVACmd[i].curY, cmdVACmd[i].preY)
		w := max(cmdVACmd[i].curX+cmdVACmd[i].unitWidth, cmdVACmd[i].preX+cmdVACmd[i].unitWidth) - x
		h := max(cmdVACmd[i].curY+cmdVACmd[i].unitHeight, cmdVACmd[i].preY+cmdVACmd[i].unitHeight) - y
		e.AGS.UpdateArea(x, y, w, h)
		cmdVACmd[i].rewrite = false
	}

	cmdVInAnimation = false
}

// vaAnimationAlone 对应 va_animationAlone：只推进并重画第 i 个动画槽，
// 供 VA 命令的 p2=2/3 前台等待循环使用。
func (e *Engine) vaAnimationAlone(i int) {
	e.vaUpdate()

	if !cmdVACmd[i].rewrite {
		return
	}

	cmdVInAnimation = true

	e.vaRestoreUnit(i)
	e.vaDrawUnit(i)

	x := min(cmdVACmd[i].curX, cmdVACmd[i].preX)
	y := min(cmdVACmd[i].curY, cmdVACmd[i].preY)
	w := max(cmdVACmd[i].curX+cmdVACmd[i].unitWidth, cmdVACmd[i].preX+cmdVACmd[i].unitWidth) - x
	h := max(cmdVACmd[i].curY+cmdVACmd[i].unitHeight, cmdVACmd[i].preY+cmdVACmd[i].unitHeight) - y
	e.AGS.UpdateArea(x, y, w, h)

	cmdVACmd[i].rewrite = false
	cmdVInAnimation = false
}

// vaUpdate 对应 cmdv.c 的 va_update：按经过时间推进每个运行中的动画槽。
//
// 帧号 = (当前时刻-开始时刻)/间隔；只有还没重画过（rewrite=false）才前进一步。
// 全部帧走完后 state 变回停止；没有任何槽在跑时清掉 is_va_animation，
// 主循环就不再调用 vaAnimation。
func (e *Engine) vaUpdate() {
	proceeding := false
	curTime := int(e.nowMS) // sys_get_ticks

	for i := 0; i < vaCmdMax; i++ {
		if cmdVACmd[i].state != vaRunning {
			continue
		}
		proceeding = true
		// 上游不检查 intervaltime：为 0 时 C 是 SIGFPE，Go 是除零 panic。
		cut := (curTime - cmdVACmd[i].startTime) / cmdVACmd[i].intervaltime

		if cut > cmdVACmd[i].elaspCut {
			// 还没重画的话跳过。
			if cmdVACmd[i].rewrite {
				continue
			}
			cmdVACmd[i].rewrite = true
			cmdVACmd[i].elaspCut++
			// 旧位置。
			cmdVACmd[i].preX = cmdVACmd[i].curX
			cmdVACmd[i].preY = cmdVACmd[i].curY
			// 全部帧走完就结束。
			if cmdVACmd[i].elaspCut >= cmdVACmd[i].totalCut {
				cmdVACmd[i].state = vaStopped
				continue
			}
			// 没有移动就跳过。
			if cmdVACmd[i].nomove {
				continue
			}
			// 新位置：线性插值，保留 C 的整数除法（先乘后除、向零取整）。
			cmdVACmd[i].curX = cmdVACmd[i].startX +
				cmdVACmd[i].elaspCut*(cmdVACmd[i].endX-cmdVACmd[i].startX)/cmdVACmd[i].totalCut
			cmdVACmd[i].curY = cmdVACmd[i].startY +
				cmdVACmd[i].elaspCut*(cmdVACmd[i].endY-cmdVACmd[i].startY)/cmdVACmd[i].totalCut
		}
	}

	// 没有要更新的就停掉定时器与动画。
	if !proceeding {
		cmdVIsVaAnimation = false
	}
}

// vaReset 对应 cmdv.c 的 va_reset：释放 UnitMap 状态并清空动画槽。
// 上游在 nact_reset（重启/读档前的重置）里调用。
func (e *Engine) vaReset() {
	// free(UnitMap) 等：Go 交给 GC。
	cmdVUnitMap = nil

	cmdVPageNum = 0
	cmdVX0Map = 0
	cmdVY0Map = 0
	cmdVCxMap = 0
	cmdVCyMap = 0
	cmdVCxUnit = 0
	cmdVCyUnit = 0

	cmdVVhSrcBuf = nil
	cmdVVhDstBuf = nil
	cmdVVhSrc = nil
	cmdVVhDst = nil
	cmdVVhCntSrc = 0
	cmdVVhCntDst = 0

	cmdVSrcImg = nil

	cmdVACmd = [vaCmdMax]vaParam{}
	cmdVInAnimation = false
	// 上游 nact_reset 先 nact_init 把 is_va_animation 清掉，再 va_reset；
	// 这里一并清零，保证重置后主循环不再驱动动画。
	cmdVIsVaAnimation = false
}
