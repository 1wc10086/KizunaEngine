// mod_sact.go: SACT 模块主体（modules/SACT/SACT.c 的移植）。
//
// 对应上游文件：modules/SACT/SACT.c。SACT 是 Alice Soft 的“演出/精灵/消息”
// 扩展 DLL，System35 游戏通过 .ain 的函数表按名字调用它（函数名是 ABI 的一部分，
// 必须原样注册，见文件末尾的 Module）。
//
// 实现范围：
//   - 模块函数表与 Module 注册、SACT_reset（SACT.c 末尾）；
//   - SACT 版本号（detect_sact_version）与各子系统的初始化顺序；
//   - 每条 SACT 命令的参数读取顺序与版本差异（1.0 / 1.1 / 1.2）。
//
// 与其它文件的边界：
//   - 精灵、消息精灵、选择肢、扩展菜单与事件分发（sprite*.c、sprite_msg.c、
//     sprite_sel.c、sprite_xmenu.c、sprite_event.c）在 mod_sact_sprite*.go。
//     本文件不碰 sprite_t，只通过 e.sactSprite* 方法调用。
//   - sact.h 的 struct _sact 被两个子代理拆开：精灵容器
//     （sp[]、updatelist、movelist、事件监听表、sel、dmap 等）在
//     sactSpriteSystem（mod_sact_sprite*.go），跨子系统共享的标量/链表状态
//     （origin、waittype/waitkey、waitskiplv、logging/log、strreplace 等）
//     在本文件的 sactStatus。两边都直接访问全局 sact，与上游一致。
//   - SACT 内部的 CG/掩码/字符串/音效/计时器/图表/加密/日志/文字绘制在
//     mod_sact_util.go（对应 sactcg.c、sactamask.c、sactstring.c 等）。
//   - 等待一律用 VM 协程的阻塞原语 e.keyWait / e.sleep（wait.go），
//     绝不能用 time.Sleep：那会卡住与宿主的握手。
package engine

import (
	"strings"

	"kizuna/enginego/brand/xsystem35/ald"
	"kizuna/enginego/brand/xsystem35/gfx"
)

// SACT 的版本号（SACT.c detect_sact_version 的返回值）。
const (
	sactVersion100 = 100 // 1.0: エスカレイヤー
	sactVersion110 = 110 // 1.1: Rance5D
	sactVersion120 = 120 // 1.2(後期): SACT 開発キット / 妻みぐい２ など
)

// keywait 的种类（sact.h 的 KEYWAIT_*）。精灵层的事件回调也按这些值分派。
const (
	sactKeywaitNone = iota
	sactKeywaitSimple
	sactKeywaitSprite
	sactKeywaitMessage
	sactKeywaitSelect
	sactKeywaitBacklog
)

// sactPoint 对应 SDL_Point（只用坐标，不引入 SDL）。
type sactPoint struct{ X, Y int }

// sactStrExchange 对应 strexchange_t：替换元/目标字符串。
type sactStrExchange struct {
	src string
	dst string
}

// sactStatus 是 sact.h 的 struct _sact 中跨子系统共享的标量与链表状态。
//
// 精灵容器本身（sp[]、updatelist、movelist、事件监听表、sel、dmap 等）
// 在精灵层的 sactSpriteSystem（mod_sact_sprite*.go）里；本结构保存两边
// 都要读写的字段。字段名与上游一一对应（小写），包内所有文件直接访问 sact。
type sactStatus struct {
	version int

	// 座標系の原点（SDL_Point origin）
	origin sactPoint

	// 文字列置換リスト（SList *strreplace，元素是 sactStrExchange）
	strReplace *sactSList[sactStrExchange]

	// keywait の種類と結果
	waitType    int
	waitKey     int
	spResultSw  int
	spResultGet int
	spResultPut int

	// wait skip level：0 通常 / 1 既読のみスキップ / 2 未読もスキップ
	waitSkipLv int

	// 範囲外クリック時の音
	numSoundOB int

	// Z キーによる非表示
	zhiding  bool
	zOffTime int
	zDoOff   bool

	// バックログ
	logging bool
	log     *sactSList[string] // UTF-8 文字列
}

// sact 对应 sact.h 的全局 sactprv（宏 sact）。
//
// 约定：精灵层也读写这一个变量（事件回调写 waitKey/waitSkipLv、
// sprite_msg 往 log 里追加）：不要另起同名或同义的状态，否则会分叉。
var sact sactStatus

// sactDetectVersion 对应 detect_sact_version：用 .ain 里 SACT DLL 的
// MessageOutput 参数个数区分 1.0/1.1/1.2。找不到时返回 0。
func (e *Engine) sactDetectVersion() int {
	for i := range e.AIN.DLLs {
		dll := &e.AIN.DLLs[i]
		if !strings.EqualFold(dll.Name, "SACT") {
			continue
		}
		for j := range dll.Functions {
			fn := &dll.Functions[j]
			if fn.Name != "MessageOutput" {
				continue
			}
			switch fn.Argc {
			case 8:
				return sactVersion100
			case 9:
				return sactVersion110
			case 10:
				return sactVersion120
			}
			// 上游：参数个数不认识时跳出函数循环，返回 0。
			return 0
		}
		return 0
	}
	return 0
}

// sactInit 对应 SACT.Init：SACT 全体初始化。
func (e *Engine) sactCmdInit() {
	e.getCaliValue() // ISys3x：上游读了但未使用

	sact.version = e.sactDetectVersion()
	if sact.version == 0 {
		// 上游 SYSERROR("Cannot determine SACT version")：无法继续执行。
		e.fatal("Cannot determine SACT version")
	}
	e.logInfo("SACT version = %d", sact.version)

	// 初期座標原点。
	sact.origin = sactPoint{}

	// 各子系统初始化（顺序与上游一致）。
	e.sactSpriteInit()
	sstrInit()
	e.sactSpriteSelInit()
	stimerInit()
	ssndInit()

	// SACTEFAM.KLD 是可选的掩码数据文件。
	if e.Files.SACT01 != "" {
		e.smaskInit(e.Files.SACT01)
	}

	// 深度图（sact.dmap）是精灵用的 RGB565 表面，由 sactSpriteInit 分配。

	// 改变 System35 的默认行为。
	gfx.SetFontAntialias(true)
	e.sysSetHankakuMode(2) // 全角半角変換無し
	// ags_autorepeat(false)：按键自动重复由宿主输入层决定，VM 没有对应状态。

	sact.logging = sact.version >= sactVersion120
}

// sactCreateSprite 对应 SACT.CreateSprite：创建精灵。
func (e *Engine) sactCmdCreateSprite() {
	wNum := e.getCaliValue()
	wNumCG1 := e.getCaliValue()
	wNumCG2 := e.getCaliValue()
	wNumCG3 := e.getCaliValue()
	wType := e.getCaliValue()

	e.sactSpriteNew(wNum, wNumCG1, wNumCG2, wNumCG3, wType)
}

// sactCreateTextSprite 对应 SACT.CreateTextSprite：创建消息精灵。
func (e *Engine) sactCmdCreateTextSprite() {
	wNum := e.getCaliValue()
	wX := e.getCaliValue()
	wY := e.getCaliValue()
	wWidth := e.getCaliValue()
	wHeight := e.getCaliValue()

	e.sactSpriteNewMsg(wNum, wX, wY, wWidth, wHeight)
}

// sactSetWallPaper 对应 SACT.SetWallPaper：设置背景 CG。
func (e *Engine) sactCmdSetWallPaper() {
	wNum := e.getCaliValue()
	e.sactSpriteSetWallPaper(wNum)
}

// sactClear 对应 SACT.Clear：删除全部精灵（~SP_CLR）。
func (e *Engine) sactCmdClear() { e.sactSpriteFreeAll() }

// sactDelete 对应 SACT.Delete：删除指定精灵。
func (e *Engine) sactCmdDelete() {
	wNum := e.getCaliValue()
	e.sactSpriteFree(wNum)
}

// sactSpriteDeleteCount 对应 SACT.SpriteDeleteCount：删除一段编号的精灵。
func (e *Engine) sactCmdSpriteDeleteCount() {
	wNum := e.getCaliValue()
	wCount := e.getCaliValue()
	for i := wNum; i < wNum+wCount; i++ {
		e.sactSpriteFree(i)
	}
}

// sactDraw 对应 SACT.Draw：把当前精灵状态反映到画面（~SP_UPDATE）。
func (e *Engine) sactCmdDraw() { e.sactSpriteUpdateAll(true) }

// sactDrawEffect 对应 SACT.DrawEffect：带效果的画面更新。
func (e *Engine) sactCmdDrawEffect() {
	wType := e.getCaliValue()
	wEffectTime := e.getCaliValue()
	wEffectKey := 1
	if sact.version >= sactVersion110 {
		wEffectKey = e.getCaliValue()
	}

	if sact.waitSkipLv > 1 || e.msgSkipIsSkipping() {
		e.sactSpriteUpdateAll(true)
	} else {
		e.sactSpriteEffectUpdate(wType, wEffectTime, wEffectKey)
	}
}

// sactDrawEffectAlphaMap 对应 SACT.DrawEffectAlphaMap：带 α 掩码的更新。
func (e *Engine) sactCmdDrawEffectAlphaMap() {
	nIndexAlphaMap := e.getCaliValue()
	wEffectTime := e.getCaliValue()
	wEffectKey := e.getCaliValue()

	if sact.waitSkipLv > 1 || e.msgSkipIsSkipping() {
		e.sactSpriteUpdateAll(true)
	} else {
		e.spEupdateAmap(nIndexAlphaMap, wEffectTime, wEffectKey)
	}
}

// sactQuakeScreen 对应 SACT.QuakeScreen：画面摇晃。
func (e *Engine) sactCmdQuakeScreen() {
	wType := e.getCaliValue()
	wParam1 := e.getCaliValue()
	wParam2 := e.getCaliValue()
	wCount := e.getCaliValue()
	nfKeyEnable := 1
	if sact.version >= sactVersion110 {
		nfKeyEnable = e.getCaliValue()
	}

	e.sactSpriteQuakeScreen(wType, wParam1, wParam2, wCount, nfKeyEnable)
}

// sactSetOrigin 对应 SACT.SetOrigin：改变基准坐标。
func (e *Engine) sactCmdSetOrigin() {
	wX := e.getCaliValue()
	wY := e.getCaliValue()
	sact.origin = sactPoint{X: wX, Y: wY}
}

// sactSetShow 对应 SACT.SetShow：显示/隐藏一段精灵。
func (e *Engine) sactCmdSetShow() {
	wNum := e.getCaliValue()
	wCount := e.getCaliValue()
	wShow := e.getCaliValue()
	e.sactSpriteSetShow(wNum, wCount, wShow)
}

// sactSetBlendRate 对应 SACT.SetBlendRate：设置混合率。
func (e *Engine) sactCmdSetBlendRate() {
	wNum := e.getCaliValue()
	wCount := e.getCaliValue()
	nBlendRate := e.getCaliValue()
	e.sactSpriteSetBlendRate(wNum, wCount, nBlendRate)
}

// sactSetPos 对应 SACT.SetPos：设置显示位置。
func (e *Engine) sactCmdSetPos() {
	wNum := e.getCaliValue()
	wX := e.getCaliValue()
	wY := e.getCaliValue()
	e.sactSpriteSetPos(wNum, wX, wY)
}

// sactSetMove 对应 SACT.SetMove：开始移动（立即返回）。
func (e *Engine) sactCmdSetMove() {
	wNum := e.getCaliValue()
	wX := e.getCaliValue()
	wY := e.getCaliValue()
	e.sactSpriteSetMove(wNum, wX, wY)
}

// sactSetMoveTime 对应 SACT.SetMoveTime：设置移动完成时间（1/100 秒）。
func (e *Engine) sactCmdSetMoveTime() {
	wNum := e.getCaliValue()
	wTime := e.getCaliValue()
	e.sactSpriteSetMoveTime(wNum, wTime)
}

// sactSetMoveSpeed 对应 SACT.SetMoveSpeed：设置移动速度（百分比）。
func (e *Engine) sactCmdSetMoveSpeed() {
	wNum := e.getCaliValue()
	wSpeed := e.getCaliValue()
	e.sactSpriteSetMoveSpeed(wNum, wSpeed)
}

// sactSetMoveSpeedCount 对应 SACT.SetMoveSpeedCount：批量设置移动速度。
func (e *Engine) sactCmdSetMoveSpeedCount() {
	wNum := e.getCaliValue()
	wCount := e.getCaliValue()
	wSpeed := e.getCaliValue()
	for i := wNum; i < wNum+wCount; i++ {
		e.sactSpriteSetMoveSpeed(i, wSpeed)
	}
}

// sactSetSpriteAnimeTimeInterval 对应 SACT.SetSpriteAnimeTimeInterval：
// 批量设置动画精灵的帧间隔。
func (e *Engine) sactCmdSetSpriteAnimeTimeInterval() {
	wNum := e.getCaliValue()
	wCount := e.getCaliValue()
	nTime := e.getCaliValue()
	for i := wNum; i < wNum+wCount; i++ {
		e.sactSpriteSetAnimeInterval(i, nTime)
	}
}

// sactAddZKeyHideSprite 对应 SACT.AddZKeyHideSprite：登记 Z 键隐藏的精灵。
func (e *Engine) sactCmdAddZKeyHideSprite() {
	wNum := e.getCaliValue()
	e.sactSpriteAddZKeyHide(wNum)
}

// sactClearZKeyHideSprite 对应 SACT.ClearZKeyHideSprite：清空登记表。
func (e *Engine) sactCmdClearZKeyHideSprite() { e.sactSpriteClearZKeyHideAll() }

// sactSpriteFreeze 对应 SACT.SpriteFreeze：把精灵固定在某个状态。
func (e *Engine) sactCmdSpriteFreeze() {
	wNum := e.getCaliValue()
	wIndex := e.getCaliValue()
	e.sactSpriteFreeze(wNum, wIndex)
}

// sactSpriteThaw 对应 SACT.SpriteThaw：解除固定。
func (e *Engine) sactCmdSpriteThaw() {
	wNum := e.getCaliValue()
	e.sactSpriteThaw(wNum)
}

// sactSpriteFreezeCount 对应 SACT.SpriteFreezeCount：批量固定。
func (e *Engine) sactCmdSpriteFreezeCount() {
	wNum := e.getCaliValue()
	wCount := e.getCaliValue()
	wIndex := e.getCaliValue()
	for i := wNum; i < wNum+wCount; i++ {
		e.sactSpriteFreeze(i, wIndex)
	}
}

// sactSpriteThawCount 对应 SACT.SpriteThawCount：批量解除固定。
func (e *Engine) sactCmdSpriteThawCount() {
	wNum := e.getCaliValue()
	wCount := e.getCaliValue()
	for i := wNum; i < wNum+wCount; i++ {
		e.sactSpriteThaw(i)
	}
}

// sactQuakeSpriteAdd 对应 SACT.QuakeSpriteAdd：登记要摇晃的精灵。
func (e *Engine) sactCmdQuakeSpriteAdd() {
	wNum := e.getCaliValue()
	e.sactSpriteAddQuake(wNum)
}

// sactQuakeSpriteReset 对应 SACT.QuakeSpriteReset：清空摇晃登记。
func (e *Engine) sactCmdQuakeSpriteReset() { e.sactSpriteClearQuakeAll() }

// sactQuakeSprite 对应 SACT.QuakeSprite：摇晃登记的精灵。
func (e *Engine) sactCmdQuakeSprite() {
	wType := e.getCaliValue()
	wAmplitudeX := e.getCaliValue()
	wAmplitudeY := e.getCaliValue()
	wCount := e.getCaliValue()
	nfKeyEnable := 0
	if sact.version >= sactVersion110 {
		nfKeyEnable = e.getCaliValue()
	}
	if !e.msgSkipIsSkipping() {
		e.sactSpriteQuake(wType, wAmplitudeX, wAmplitudeY, wCount, nfKeyEnable)
	}
}

// sactQuerySpriteIsExist 对应 SACT.QuerySpriteIsExist：精灵是否已登记。
func (e *Engine) sactCmdQuerySpriteIsExist() {
	wNum := e.getCaliValue()
	v := e.getCaliVariable()
	if v != nil {
		*v = boolVar(e.sactSpriteExists(wNum))
	}
}

// sactQuerySpriteInfo 对应 SACT.QuerySpriteInfo：取得精灵类型与 CG 编号。
func (e *Engine) sactCmdQuerySpriteInfo() {
	wNum := e.getCaliValue()
	vType := e.getCaliVariable()
	vCG1 := e.getCaliVariable()
	vCG2 := e.getCaliVariable()
	vCG3 := e.getCaliVariable()
	e.sactSpriteQueryInfo(wNum, vType, vCG1, vCG2, vCG3)
}

// sactQuerySpriteShow 对应 SACT.QuerySpriteShow：取得显示状态。
func (e *Engine) sactCmdQuerySpriteShow() {
	wNum := e.getCaliValue()
	vShow := e.getCaliVariable()
	e.sactSpriteQueryShow(wNum, vShow)
}

// sactQuerySpritePos 对应 SACT.QuerySpritePos：取得显示位置。
func (e *Engine) sactCmdQuerySpritePos() {
	wNum := e.getCaliValue()
	vX := e.getCaliVariable()
	vY := e.getCaliVariable()
	e.sactSpriteQueryPos(wNum, vX, vY)
}

// sactQuerySpriteSize 对应 SACT.QuerySpriteSize：取得精灵大小。
func (e *Engine) sactCmdQuerySpriteSize() {
	wNum := e.getCaliValue()
	vWidth := e.getCaliVariable()
	vHeight := e.getCaliVariable()
	e.sactSpriteQuerySize(wNum, vWidth, vHeight)
}

// sactQueryTextPos 对应 SACT.QueryTextPos（1.2~）：消息精灵的文字位置。
func (e *Engine) sactCmdQueryTextPos() {
	wNum := e.getCaliValue()
	vX := e.getCaliVariable()
	vY := e.getCaliVariable()
	e.sactSpriteQueryTextPos(wNum, vX, vY)
}

// ---- SACT 内部 CG（sactcg.c 的入口；实现在 mod_sact_util.go） ----

// sactCGClear 对应 SACT.CG_Clear：释放全部内部 CG。
func (e *Engine) sactCmdCGClear() { e.scgFreeAll() }

// sactCGReset 对应 SACT.CG_Reset：释放指定编号的内部 CG。
func (e *Engine) sactCmdCGReset() { e.scgFree(e.getCaliValue()) }

// sactCGQueryType 对应 SACT.CG_QueryType。
func (e *Engine) sactCmdCGQueryType() {
	wNumCG := e.getCaliValue()
	vType := e.getCaliVariable()
	if vType != nil {
		*vType = VMVar(e.scgQueryType(wNumCG))
	}
}

// sactCGQuerySize 对应 SACT.CG_QuerySize。
func (e *Engine) sactCmdCGQuerySize() {
	wNumCG := e.getCaliValue()
	vWidth := e.getCaliVariable()
	vHeight := e.getCaliVariable()
	e.scgQuerySize(wNumCG, vWidth, vHeight)
}

// sactCGQueryBpp 对应 SACT.CG_QueryBpp。
func (e *Engine) sactCmdCGQueryBpp() {
	wNumCG := e.getCaliValue()
	vBpp := e.getCaliVariable()
	if vBpp != nil {
		*vBpp = VMVar(e.scgQueryBpp(wNumCG))
	}
}

// sactCGExistAlphaMap 对应 SACT.CG_ExistAlphaMap。
func (e *Engine) sactCmdCGExistAlphaMap() {
	wNumCG := e.getCaliValue()
	vMask := e.getCaliVariable()
	if vMask != nil {
		*vMask = boolVar(e.scgExistAlphaMap(wNumCG))
	}
}

// sactCGCreate 对应 SACT.CG_Create：指定大小/颜色/混合率的矩形。
func (e *Engine) sactCmdCGCreate() {
	wNumCG := e.getCaliValue()
	wWidth := e.getCaliValue()
	wHeight := e.getCaliValue()
	wR := e.getCaliValue()
	wG := e.getCaliValue()
	wB := e.getCaliValue()
	wBlendRate := e.getCaliValue()
	e.scgCreate(wNumCG, wWidth, wHeight, wR, wG, wB, wBlendRate)
}

// sactCGCreateReverse 对应 SACT.CG_CreateReverse：翻转已有的 CG。
func (e *Engine) sactCmdCGCreateReverse() {
	wNumCG := e.getCaliValue()
	wNumSrcCG := e.getCaliValue()
	wReverseX := e.getCaliValue()
	wReverseY := e.getCaliValue()
	e.scgCreateReverse(wNumCG, wNumSrcCG, wReverseX, wReverseY)
}

// sactCGCreateStretch 对应 SACT.CG_CreateStretch：缩放已有的 CG。
func (e *Engine) sactCmdCGCreateStretch() {
	wNumCG := e.getCaliValue()
	wWidth := e.getCaliValue()
	wHeight := e.getCaliValue()
	wNumSrcCG := e.getCaliValue()
	e.scgCreateStretch(wNumCG, wWidth, wHeight, wNumSrcCG)
}

// sactCGCreateBlend 对应 SACT.CG_CreateBlend：叠加两张 CG。
func (e *Engine) sactCmdCGCreateBlend() {
	wNumDstCG := e.getCaliValue()
	wNumBaseCG := e.getCaliValue()
	wX := e.getCaliValue()
	wY := e.getCaliValue()
	wNumBlendCG := e.getCaliValue()
	wAlphaMapMode := e.getCaliValue()
	e.scgCreateBlend(wNumDstCG, wNumBaseCG, wX, wY, wNumBlendCG, wAlphaMapMode)
}

// sactCGCreateText 对应 SACT.CG_CreateText：从字符串变量生成文字 CG。
func (e *Engine) sactCmdCGCreateText() {
	wNumCG := e.getCaliValue()
	wSize := e.getCaliValue()
	wR := e.getCaliValue()
	wG := e.getCaliValue()
	wB := e.getCaliValue()
	wText := e.getCaliValue()
	e.scgCreateText(wNumCG, wSize, wR, wG, wB, wText)
}

// sactCGCreateTextNum 对应 SACT.CG_CreateTextNum：从数值生成文字 CG。
func (e *Engine) sactCmdCGCreateTextNum() {
	wNumCG := e.getCaliValue()
	wSize := e.getCaliValue()
	wR := e.getCaliValue()
	wG := e.getCaliValue()
	wB := e.getCaliValue()
	wFigs := e.getCaliValue()
	wZeroPadding := e.getCaliValue()
	wValue := e.getCaliValue()
	e.scgCreateTextNum(wNumCG, wSize, wR, wG, wB, wFigs, wZeroPadding, wValue)
}

// sactCGCopy 对应 SACT.CG_Copy：复制 CG。
func (e *Engine) sactCmdCGCopy() {
	wNumDst := e.getCaliValue()
	wNumSrc := e.getCaliValue()
	e.scgCopy(wNumDst, wNumSrc)
}

// sactCGCut 对应 SACT.CG_Cut：剪出 CG 的一块。
func (e *Engine) sactCmdCGCut() {
	wNumDstCG := e.getCaliValue()
	wNumSrcCG := e.getCaliValue()
	wX := e.getCaliValue()
	wY := e.getCaliValue()
	wWidth := e.getCaliValue()
	wHeight := e.getCaliValue()
	e.scgCut(wNumDstCG, wNumSrcCG, wX, wY, wWidth, wHeight)
}

// sactCGPartCopy 对应 SACT.CG_PartCopy：保持原尺寸，只处理一块区域。
func (e *Engine) sactCmdCGPartCopy() {
	wNumDstCG := e.getCaliValue()
	wNumSrcCG := e.getCaliValue()
	wX := e.getCaliValue()
	wY := e.getCaliValue()
	wWidth := e.getCaliValue()
	wHeight := e.getCaliValue()
	e.scgPartCopy(wNumDstCG, wNumSrcCG, wX, wY, wWidth, wHeight)
}

// sactWaitKeySimple 对应 SACT.WaitKeySimple：普通按键等待。
//
// 上游用 sys_keywait(25, CANCELABLE) 轮询，事件回调（sprite_event.c）
// 在按键抬起时写 sact.waitkey。这里把同样的输入差量交给精灵层派发。
func (e *Engine) sactCmdWaitKeySimple() {
	vKey := e.getCaliVariable()

	e.sactSpriteUpdateAll(true) // とりあえず全更新

	sact.waitType = sactKeywaitSimple
	sact.waitKey = -1

	// 对应 sys_keywait + nact->callback()：派发输入事件，并推进定时器事件
	// （动画/移动精灵在等待期间也要运行）。
	for sact.waitKey == -1 && !e.IsQuit {
		key := e.keyWait(25, keywaitCancelable)
		e.sactSpritePumpEvents(key)
		e.sactSpriteMain()
	}
	sact.waitType = sactKeywaitNone

	if vKey != nil {
		// 上游 *vKey = sact.waitkey：-1 写进 vmvar_t 时截断成 65535。
		*vKey = VMVar(sact.waitKey)
	}
}

// sactWaitKeyMessage 对应 SACT.WaitKeyMessage：消息按键等待。
func (e *Engine) sactCmdWaitKeyMessage() {
	wMessageMark1 := e.getCaliValue()
	wMessageMark2 := e.getCaliValue()
	wMessageLength := 0
	if sact.version >= sactVersion120 {
		wMessageLength = e.getCaliValue()
	}
	e.sactSpriteMsgKeywait(wMessageMark1, wMessageMark2, wMessageLength)
}

// sactWaitKeySprite 对应 SACT.WaitKeySprite：精灵等待。
func (e *Engine) sactCmdWaitKeySprite() {
	vOK := e.getCaliVariable()
	vRND := e.getCaliVariable()
	vRsv1 := e.getCaliVariable()
	vRsv2 := e.getCaliVariable()

	e.sactSpriteKeywait(vOK, vRND, vRsv1, vRsv2, nil, -1)
}

// sactPeekPrevKeyCode 对应 PeekKey 的 static prevKeyCode。
// 上游是函数内 static，SACT_reset 不会清它，这里同样不重置。
var sactPeekPrevKeyCode = numKeycodes

// sactPeekKey 对应 SACT.PeekKey（1.2~）：查询某个键是否按下。
func (e *Engine) sactCmdPeekKey() {
	nKeyCode := e.getCaliValue()
	vResult := e.getCaliVariable()

	// 连续用不同键码调用时只有第一次触发调度器的输入检查。
	if nKeyCode <= sactPeekPrevKeyCode {
		e.schedOnEvent(schedInputCheckHit)
	}
	sactPeekPrevKeyCode = nKeyCode

	pressed := false
	if nKeyCode >= 0 && nKeyCode < numKeycodes {
		pressed = e.rawKey[nKeyCode]
	} else {
		// 上游直接读 RawKeyInfo[nKeyCode]，越界是未定义行为；这里按未按下处理。
		e.logWarning("PeekKey: invalid key code %d", nKeyCode)
	}
	if vResult != nil {
		*vResult = boolVar(pressed)
	}
}

// sactWaitMsgSkipKeyUp 对应 SACT.WaitMsgSkipKeyUp：上游只有
// TRACE_UNIMPLEMENTED，没有读参数也没有副作用。跳过键的松手处理在
// msgskip 与 wait.go 的 keyWait 里完成。
func (e *Engine) sactCmdWaitMsgSkipKeyUp() {}

// sactWaitKeySimpleTimeOut 对应 SACT.WaitKeySimpleTimeOut：带超时的按键等待。
func (e *Engine) sactCmdWaitKeySimpleTimeOut() {
	vRND := e.getCaliVariable()
	vD03 := e.getCaliVariable()
	wTime := e.getCaliValue()

	sact.waitType = sactKeywaitSimple
	sact.waitKey = -1

	// 上游是一次 sys_keywait(wTime*10, CANCELABLE)：超时或按键即返回。
	// 这里分片等待，期间照常派发精灵事件与定时器事件。
	endTime := int(e.nowMS) + wTime*10
	for int(e.nowMS) < endTime && sact.waitKey == -1 && !e.IsQuit {
		rest := endTime - int(e.nowMS)
		if rest > 25 {
			rest = 25
		}
		key := e.keyWait(rest, keywaitCancelable)
		e.sactSpritePumpEvents(key)
		e.sactSpriteMain()
	}

	if sact.waitKey == -1 {
		if vD03 != nil {
			*vD03 = 1
		}
		if vRND != nil {
			*vRND = 0
		}
	} else {
		if vD03 != nil {
			*vD03 = 0
		}
		if vRND != nil {
			*vRND = VMVar(sact.waitKey)
		}
	}

	sact.waitType = sactKeywaitNone
}

// sactWaitKeySpriteTimeOut 对应 SACT.WaitKeySpriteTimeOut：带超时的精灵等待。
func (e *Engine) sactCmdWaitKeySpriteTimeOut() {
	vOK := e.getCaliVariable()
	vRND := e.getCaliVariable()
	vD01 := e.getCaliVariable()
	vD02 := e.getCaliVariable()
	vD03 := e.getCaliVariable()
	wTime := e.getCaliValue()

	e.sactSpriteKeywait(vOK, vRND, vD01, vD02, vD03, wTime)
}

// sactQueryMessageSkip 对应 SACT.QueryMessageSkip：是否正在跳过消息。
func (e *Engine) sactCmdQueryMessageSkip() {
	vSkip := e.getCaliVariable()
	if vSkip != nil {
		*vSkip = boolVar(e.msgSkipIsSkipping())
	}
}

// sactRegistReplaceString 对应 SACT.RegistReplaceString：登记字符串替换。
func (e *Engine) sactCmdRegistReplaceString() {
	sstr := e.getCaliValue()
	dstr := e.getCaliValue()
	e.sstrRegistReplace(sstr, dstr)
}

// sactMessageOutput 对应 SACT.MessageOutput：消息输出。
func (e *Engine) sactCmdMessageOutput() {
	wMessageSpriteNumber := e.getCaliValue()
	wMessageSize := e.getCaliValue()
	wMessageColorR := e.getCaliValue()
	wMessageColorG := e.getCaliValue()
	wMessageColorB := e.getCaliValue()
	wMessageFont := e.getCaliValue()
	wMessageSpeed := e.getCaliValue()
	wMessageLineSpace := e.getCaliValue()
	wMessageAlign := 0
	var vMessageLength *VMVar
	if sact.version >= sactVersion110 {
		wMessageAlign = e.getCaliValue()
	}
	if sact.version >= sactVersion120 {
		vMessageLength = e.getCaliVariable()
	}

	e.sactSpriteMsgOut(wMessageSpriteNumber, wMessageSize, wMessageColorR, wMessageColorG,
		wMessageColorB, wMessageFont, wMessageSpeed, wMessageLineSpace, wMessageAlign,
		0, 0, 0, vMessageLength)
}

// sactMessageOutputEx 对应 SACT.MessageOutputEx（1.1~）：带注音的消息输出。
func (e *Engine) sactCmdMessageOutputEx() {
	wMessageSpriteNumber := e.getCaliValue()
	wMessageSize := e.getCaliValue()
	wMessageColorR := e.getCaliValue()
	wMessageColorG := e.getCaliValue()
	wMessageColorB := e.getCaliValue()
	wMessageFont := e.getCaliValue()
	wMessageSpeed := e.getCaliValue()
	wMessageLineSpace := e.getCaliValue()
	wMessageAlign := e.getCaliValue()
	wRubySize := e.getCaliValue()
	wRubyFont := e.getCaliValue()
	wRubyLineSpace := e.getCaliValue()
	var vLength *VMVar
	if sact.version >= sactVersion120 {
		vLength = e.getCaliVariable()
	}

	e.sactSpriteMsgOut(wMessageSpriteNumber, wMessageSize, wMessageColorR, wMessageColorG,
		wMessageColorB, wMessageFont, wMessageSpeed, wMessageLineSpace, wMessageAlign,
		wRubySize, wRubyFont, wRubyLineSpace, vLength)
}

// sactMessageNewLine 对应 SACT.MessageNewLine：换行（~MES_NEW_LINE）。
func (e *Engine) sactCmdMessageNewLine() {
	wMessageSpriteNumber := e.getCaliValue()
	wMessageSize := e.getCaliValue()
	e.sactSpriteMsgNewline(wMessageSpriteNumber, wMessageSize)
}

// sactMessageClear 对应 SACT.MessageClear：清空消息区域。
func (e *Engine) sactCmdMessageClear() {
	wMessageSpriteNumber := e.getCaliValue()
	e.sactSpriteMsgClear(wMessageSpriteNumber)
}

// sactMessageIsEmpty 对应 SACT.MessageIsEmpty：消息是否为空。
func (e *Engine) sactCmdMessageIsEmpty() {
	wResult := e.getCaliVariable()
	if wResult != nil {
		*wResult = boolVar(e.sactSpriteMsgIsEmpty())
	}
}

// sactMessagePeek 对应 SACT.MessagePeek（1.2~）：取出消息缓冲。
func (e *Engine) sactCmdMessagePeek() {
	vCount := e.getCaliVariable()
	nTopStringNum := e.getCaliValue()
	if vCount != nil {
		*vCount = VMVar(e.sactSpriteMsgPeek(nTopStringNum))
	}
}

// sactLogStop 对应 SACT.Log_Stop（1.2~）：停止记录日志。
func (e *Engine) sactCmdLogStop() { sact.logging = false }

// sactLogStart 对应 SACT.Log_Start（1.2~）：开始记录日志。
func (e *Engine) sactCmdLogStart() { sact.logging = true }

// sactMenuClear 对应 SACT.MenuClear：清空内部选择肢。
func (e *Engine) sactCmdMenuClear() { e.sactSpriteSelClear() }

// sactMenuAdd 对应 SACT.MenuAdd：追加选择肢字符串。
func (e *Engine) sactCmdMenuAdd() {
	nString := e.getCaliValue()
	wI := e.getCaliValue()
	e.sactSpriteSelAdd(nString, wI)
}

// sactMenuOpen 对应 SACT.MenuOpen：内部选择循环。
func (e *Engine) sactCmdMenuOpen() {
	wMenuResult := e.getCaliVariable()
	wNum := e.getCaliValue()
	wChoiceSize := e.getCaliValue()
	wMenuOutSpc := e.getCaliValue()
	wChoiceLineSpace := e.getCaliValue()
	wChoiceAutoMoveCursor := e.getCaliValue()
	nAlign := 0
	if sact.version >= sactVersion110 {
		nAlign = e.getCaliValue()
	}

	if wMenuResult != nil {
		*wMenuResult = VMVar(e.sactSpriteSelSelect(wNum, wChoiceSize, wMenuOutSpc,
			wChoiceLineSpace, wChoiceAutoMoveCursor, nAlign))
	}
}

// sactPushString 对应 SACT.PushString：把字符串变量压进 SACT 内部栈。
func (e *Engine) sactCmdPushString() { e.sstrPush(e.getCaliValue()) }

// sactPopString 对应 SACT.PopString：弹出到字符串变量。
func (e *Engine) sactCmdPopString() { e.sstrPop(e.getCaliValue()) }

// ---- Numeral（数字精灵，实现在精灵层） ----

// sactNumeralSetCG 对应 SACT.Numeral_SetCG。
func (e *Engine) sactCmdNumeralSetCG() {
	nNum := e.getCaliValue()
	nIndex := e.getCaliValue()
	nCG := e.getCaliValue()
	e.sactSpriteNumSetCG(nNum, nIndex, nCG)
}

// sactNumeralGetCG 对应 SACT.Numeral_GetCG。
func (e *Engine) sactCmdNumeralGetCG() {
	nNum := e.getCaliValue()
	nIndex := e.getCaliValue()
	vCG := e.getCaliVariable()
	e.sactSpriteNumGetCG(nNum, nIndex, vCG)
}

// sactNumeralSetPos 对应 SACT.Numeral_SetPos。
func (e *Engine) sactCmdNumeralSetPos() {
	nNum := e.getCaliValue()
	nX := e.getCaliValue()
	nY := e.getCaliValue()
	e.sactSpriteNumSetPos(nNum, nX, nY)
}

// sactNumeralGetPos 对应 SACT.Numeral_GetPos。
func (e *Engine) sactCmdNumeralGetPos() {
	nNum := e.getCaliValue()
	vX := e.getCaliVariable()
	vY := e.getCaliVariable()
	e.sactSpriteNumGetPos(nNum, vX, vY)
}

// sactNumeralSetSpan 对应 SACT.Numeral_SetSpan。
func (e *Engine) sactCmdNumeralSetSpan() {
	nNum := e.getCaliValue()
	nSpan := e.getCaliValue()
	e.sactSpriteNumSetSpan(nNum, nSpan)
}

// sactNumeralGetSpan 对应 SACT.Numeral_GetSpan。
func (e *Engine) sactCmdNumeralGetSpan() {
	nNum := e.getCaliValue()
	vSpan := e.getCaliVariable()
	e.sactSpriteNumGetSpan(nNum, vSpan)
}

// sactExpSpClear 对应 SACT.ExpSp_Clear：清空说明精灵设定。
func (e *Engine) sactCmdExpSpClear() { e.sactSpriteExpClear() }

// sactExpSpAdd 对应 SACT.ExpSp_Add：追加说明精灵。
func (e *Engine) sactCmdExpSpAdd() {
	wNumSP1 := e.getCaliValue()
	wNumSP2 := e.getCaliValue()
	e.sactSpriteExpAdd(wNumSP1, wNumSP2)
}

// sactExpSpDel 对应 SACT.ExpSp_Del：删除说明精灵。
func (e *Engine) sactCmdExpSpDel() {
	wNum := e.getCaliValue()
	e.sactSpriteExpDel(wNum)
}

// sactTimerSet 对应 SACT.TimerSet：把指定 ID 的计时器重置为 wCount。
func (e *Engine) sactCmdTimerSet() {
	wTimerID := e.getCaliValue()
	wCount := e.getCaliValue()
	e.stimerReset(wTimerID, wCount)
}

// sactTimerGet 对应 SACT.TimerGet：读取计时器。
func (e *Engine) sactCmdTimerGet() {
	wTimerID := e.getCaliValue()
	vRND := e.getCaliVariable()
	if vRND != nil {
		*vRND = VMVar(e.stimerGet(wTimerID))
	}
}

// sactTimerWait 对应 SACT.TimerWait：等到计时器到达指定计数。
//
// 上游用 sys_keywait(msec, CTRL_CANCELABLE|SKIPPABLE)：Ctrl 或跳过时提前返回。
func (e *Engine) sactCmdTimerWait() {
	wTimerID := e.getCaliValue()
	wCount := e.getCaliValue()

	msec := (wCount - e.stimerGet(wTimerID)) * 10
	if msec > 0 {
		e.keyWait(msec, keywaitCtrlCancelable|keywaitSkippable)
	}
}

// sactWait 对应 SACT.Wait（1.1~）：停止一切指定时间（1/100 秒）。
func (e *Engine) sactCmdWait() {
	wCount := e.getCaliValue()
	e.keyWait(wCount*10, keywaitCtrlCancelable|keywaitSkippable)
}

// ---- 音效/音乐（实现在 mod_sact_util.go） ----

// sactSoundPlay 对应 SACT.SoundPlay。
func (e *Engine) sactCmdSoundPlay() { e.ssndPlay(e.getCaliValue()) }

// sactSoundStop 对应 SACT.SoundStop。
func (e *Engine) sactCmdSoundStop() {
	wNum := e.getCaliValue()
	wFadeTime := e.getCaliValue()
	e.ssndStop(wNum, wFadeTime)
}

// sactSoundStopAll 对应 SACT.SoundStopAll（1.1~）。
func (e *Engine) sactCmdSoundStopAll() { e.ssndStopAll(e.getCaliValue()) }

// sactSoundWait 对应 SACT.SoundWait。
func (e *Engine) sactCmdSoundWait() { e.ssndWait(e.getCaliValue()) }

// sactSoundWaitKey 对应 SACT.SoundWaitKey。
func (e *Engine) sactCmdSoundWaitKey() {
	wNum := e.getCaliValue()
	vKey := e.getCaliVariable()
	e.ssndWaitKey(wNum, vKey)
}

// sactSoundPrepare 对应 SACT.SoundPrepare。
func (e *Engine) sactCmdSoundPrepare() { e.ssndPrepare(e.getCaliValue()) }

// sactSoundPrepareLR 对应 SACT.SoundPrepareLR：左右反转准备。
func (e *Engine) sactCmdSoundPrepareLR() { e.ssndPrepareLRRev(e.getCaliValue()) }

// sactSoundPlayLR 对应 SACT.SoundPlayLR：左右反转播放。
func (e *Engine) sactCmdSoundPlayLR() { e.ssndPlayLRRev(e.getCaliValue()) }

// sactSpriteSound 对应 SACT.SpriteSound：给一段精灵设置音效。
func (e *Engine) sactCmdSpriteSound() {
	wNumSP := e.getCaliValue()
	nCount := e.getCaliValue()
	wNumWave1 := e.getCaliValue()
	wNumWave2 := e.getCaliValue()
	wNumWave3 := e.getCaliValue()
	for i := wNumSP; i < wNumSP+nCount; i++ {
		e.sactSpriteSoundSet(i, wNumWave1, wNumWave2, wNumWave3)
	}
}

// sactSpriteSoundWait 对应 SACT.SpriteSoundWait。
func (e *Engine) sactCmdSpriteSoundWait() { e.sactSpriteSoundWait() }

// sactSpriteSoundOB 对应 SACT.SpriteSoundOB：范围外点击音。
func (e *Engine) sactCmdSpriteSoundOB() {
	wNumWave := e.getCaliValue()
	e.sactSpriteSoundOb(wNumWave)
}

// sactMusicCheck 对应 SACT.MusicCheck：音乐数据是否存在。
func (e *Engine) sactCmdMusicCheck() {
	wNum := e.getCaliValue()
	vRND := e.getCaliVariable()
	if vRND != nil {
		*vRND = boolVar(e.DRI.Exists(ald.DRIFileBGM, wNum-1))
	}
}

// sactMusicGetLength 对应 SACT.MusicGetLength。
func (e *Engine) sactCmdMusicGetLength() {
	wNum := e.getCaliValue()
	vRND := e.getCaliVariable()
	if vRND != nil {
		length, _ := e.Music.BGMMetadata(wNum)
		*vRND = VMVar(length)
	}
}

// sactMusicGetPos 对应 SACT.MusicGetPos。
func (e *Engine) sactCmdMusicGetPos() {
	wNum := e.getCaliValue()
	vRND := e.getCaliVariable()
	if vRND != nil {
		*vRND = VMVar(e.Music.BGMPosition(wNum))
	}
}

// sactMusicPlay 对应 SACT.MusicPlay。
func (e *Engine) sactCmdMusicPlay() {
	wNum := e.getCaliValue()
	wFadeTime := e.getCaliValue()
	wVolume := e.getCaliValue()
	_, loop := e.Music.BGMMetadata(wNum)
	e.Music.BGMPlay(wNum, wFadeTime, wVolume, loop)
}

// sactMusicStop 对应 SACT.MusicStop。
func (e *Engine) sactCmdMusicStop() {
	wNum := e.getCaliValue()
	wFadeTime := e.getCaliValue()
	e.Music.BGMStop(wNum, wFadeTime)
}

// sactMusicStopAll 对应 SACT.MusicStopAll（1.2~）。
func (e *Engine) sactCmdMusicStopAll() { e.Music.BGMStop(0, e.getCaliValue()) }

// sactMusicFade 对应 SACT.MusicFade。
func (e *Engine) sactCmdMusicFade() {
	wNum := e.getCaliValue()
	_ = e.getCaliValue() // SDL_mixer 直接设音量，脚本仍传入淡变时间。
	wVolume := e.getCaliValue()
	e.Music.BGMFade(wNum, wVolume)
}

// sactMusicWait 对应 SACT.MusicWait：等待播放结束。
func (e *Engine) sactCmdMusicWait() {
	wNum := e.getCaliValue()
	nTimeOut := 0
	if sact.version >= sactVersion110 {
		nTimeOut = e.getCaliValue()
	}
	e.sactMusicWait(wNum, nTimeOut)
}

// sactMusicWaitPos 对应 SACT.MusicWaitPos：上游 TRACE_UNIMPLEMENTED，
// 只消费两个参数（位置标记没有实现）。
func (e *Engine) sactCmdMusicWaitPos() {
	e.getCaliValue()
	e.getCaliValue()
}

// sactSoundGetLinkNum 对应 SACT.SoundGetLinkNum。
func (e *Engine) sactCmdSoundGetLinkNum() {
	wNum := e.getCaliValue()
	vRND := e.getCaliVariable()
	if vRND != nil {
		*vRND = VMVar(e.ssndGetLinkNum(wNum))
	}
}

// sactChartPos 对应 SACT.ChartPos：线性映射到图表坐标。
func (e *Engine) sactCmdChartPos() {
	pos := e.getCaliVariable()
	pos1 := e.getCaliValue()
	pos2 := e.getCaliValue()
	val1 := e.getCaliValue()
	val2 := e.getCaliValue()
	val := e.getCaliValue()
	schartPos(pos, pos1, pos2, val1, val2, val)
}

// sactNumToStr 对应 SACT.NumToStr：数值转字符串变量。
func (e *Engine) sactCmdNumToStr() {
	strno := e.getCaliValue()
	fig := e.getCaliValue()
	zeropad := e.getCaliValue()
	num := e.getCaliValue()
	e.sstrNum2Str(strno, fig, zeropad, num)
}

// sactMazeCreate 对应 SACT.Maze_Create：上游 TRACE_UNIMPLEMENTED，
// 只消费两个参数。
func (e *Engine) sactCmdMazeCreate() {
	e.getCaliValue()
	e.getCaliValue()
}

// sactMazeGet 对应 SACT.Maze_Get：上游 TRACE_UNIMPLEMENTED，
// 参数是变量引用 + 两个值，必须按顺序消费。
func (e *Engine) sactCmdMazeGet() {
	e.getCaliVariable()
	e.getCaliValue()
	e.getCaliValue()
}

// sactEncryptWORD 对应 SACT.EncryptWORD。
func (e *Engine) sactCmdEncryptWORD() {
	array := e.getCaliVariable()
	num := e.getCaliValue()
	key := e.getCaliValue()
	scrypEncryptWord(e, array, num, key)
}

// sactDecryptWORD 对应 SACT.DecryptWORD。
//
// 注意：上游这里调用的是 scryp_encrypt_word（不是 decrypt_word）：
// 两个函数都是 NOT IMPLEMENTED，所以行为上没有区别，但这行代码原样保留。
func (e *Engine) sactCmdDecryptWORD() {
	array := e.getCaliVariable()
	num := e.getCaliValue()
	key := e.getCaliValue()
	scrypEncryptWord(e, array, num, key)
}

// sactEncryptString 对应 SACT.EncryptString。
func (e *Engine) sactCmdEncryptString() {
	p1 := e.getCaliValue()
	p2 := e.getCaliValue()
	scrypEncryptStr(e, p1, p2)
}

// sactDecryptString 对应 SACT.DecryptString。
func (e *Engine) sactCmdDecryptString() {
	p1 := e.getCaliValue()
	p2 := e.getCaliValue()
	scrypDecryptStr(e, p1, p2)
}

// ---- 扩展菜单（sprite_xmenu.c，精灵层） ----

// sactXMenuClear 对应 SACT.XMenuClear。
func (e *Engine) sactCmdXMenuClear() { e.sactSpriteXmenuClear() }

// sactXMenuRegister 对应 SACT.XMenuRegister。
func (e *Engine) sactCmdXMenuRegister() {
	nRegiNum := e.getCaliValue()
	nMenuID := e.getCaliValue()
	e.sactSpriteXmenuRegister(nRegiNum, nMenuID)
}

// sactXMenuGetNum 对应 SACT.XMenuGetNum。
func (e *Engine) sactCmdXMenuGetNum() {
	nRegiNum := e.getCaliValue()
	vMenuID := e.getCaliVariable()
	if vMenuID != nil {
		*vMenuID = VMVar(e.sactSpriteXmenuGetNum(nRegiNum))
	}
}

// sactXMenuGetText 对应 SACT.XMenuGetText。
func (e *Engine) sactCmdXMenuGetText() {
	nRegiNum := e.getCaliValue()
	strno := e.getCaliValue()
	e.sactSpriteXmenuGetText(nRegiNum, strno)
}

// sactXMenuTitleRegister 对应 SACT.XMenuTitleRegister。
func (e *Engine) sactCmdXMenuTitleRegister() { e.sactSpriteXmenuTitleReg() }

// sactXMenuTitleGet 对应 SACT.XMenuTitleGet。
func (e *Engine) sactCmdXMenuTitleGet() { e.sactSpriteXmenuTitleGet(e.getCaliValue()) }

// sactReset 对应 SACT_reset：模块重置（也是 Module.Reset）。
//
// 上游最后 memset(&sact, 0)：这里先让各子系统释放资源，再把 sact 清零。
func (e *Engine) sactReset() {
	ssndInit()
	e.sactSpriteXmenuClear()
	e.sactSpriteSelReset()
	sstrReset()
	e.sactSpriteReset()

	e.scgFreeAll()
	// sact.dmap 的销毁在 sactSpriteReset 内完成（深度图归精灵层所有）。
	sact = sactStatus{}
}

func init() {
	registerModule(Module{
		Name: "SACT",
		Funcs: []ModuleFunc{
			{Name: "AddZKeyHideSprite", Entry: (*Engine).sactCmdAddZKeyHideSprite},
			{Name: "CG_Clear", Entry: (*Engine).sactCmdCGClear},
			{Name: "CG_Copy", Entry: (*Engine).sactCmdCGCopy},
			{Name: "CG_Create", Entry: (*Engine).sactCmdCGCreate},
			{Name: "CG_CreateBlend", Entry: (*Engine).sactCmdCGCreateBlend},
			{Name: "CG_CreateReverse", Entry: (*Engine).sactCmdCGCreateReverse},
			{Name: "CG_CreateStretch", Entry: (*Engine).sactCmdCGCreateStretch},
			{Name: "CG_CreateText", Entry: (*Engine).sactCmdCGCreateText},
			{Name: "CG_CreateTextNum", Entry: (*Engine).sactCmdCGCreateTextNum},
			{Name: "CG_Cut", Entry: (*Engine).sactCmdCGCut},
			{Name: "CG_ExistAlphaMap", Entry: (*Engine).sactCmdCGExistAlphaMap},
			{Name: "CG_PartCopy", Entry: (*Engine).sactCmdCGPartCopy},
			{Name: "CG_QueryBpp", Entry: (*Engine).sactCmdCGQueryBpp},
			{Name: "CG_QuerySize", Entry: (*Engine).sactCmdCGQuerySize},
			{Name: "CG_QueryType", Entry: (*Engine).sactCmdCGQueryType},
			{Name: "CG_Reset", Entry: (*Engine).sactCmdCGReset},
			{Name: "ChartPos", Entry: (*Engine).sactCmdChartPos},
			{Name: "Clear", Entry: (*Engine).sactCmdClear},
			{Name: "ClearZKeyHideSprite", Entry: (*Engine).sactCmdClearZKeyHideSprite},
			{Name: "CreateSprite", Entry: (*Engine).sactCmdCreateSprite},
			{Name: "CreateTextSprite", Entry: (*Engine).sactCmdCreateTextSprite},
			{Name: "DecryptString", Entry: (*Engine).sactCmdDecryptString},
			{Name: "DecryptWORD", Entry: (*Engine).sactCmdDecryptWORD},
			{Name: "Delete", Entry: (*Engine).sactCmdDelete},
			{Name: "Draw", Entry: (*Engine).sactCmdDraw},
			{Name: "DrawEffect", Entry: (*Engine).sactCmdDrawEffect},
			{Name: "DrawEffectAlphaMap", Entry: (*Engine).sactCmdDrawEffectAlphaMap},
			{Name: "EncryptString", Entry: (*Engine).sactCmdEncryptString},
			{Name: "EncryptWORD", Entry: (*Engine).sactCmdEncryptWORD},
			{Name: "ExpSp_Add", Entry: (*Engine).sactCmdExpSpAdd},
			{Name: "ExpSp_Clear", Entry: (*Engine).sactCmdExpSpClear},
			{Name: "ExpSp_Del", Entry: (*Engine).sactCmdExpSpDel},
			{Name: "Init", Entry: (*Engine).sactCmdInit},
			{Name: "Log_Start", Entry: (*Engine).sactCmdLogStart},
			{Name: "Log_Stop", Entry: (*Engine).sactCmdLogStop},
			{Name: "Maze_Create", Entry: (*Engine).sactCmdMazeCreate},
			{Name: "Maze_Get", Entry: (*Engine).sactCmdMazeGet},
			{Name: "MenuAdd", Entry: (*Engine).sactCmdMenuAdd},
			{Name: "MenuClear", Entry: (*Engine).sactCmdMenuClear},
			{Name: "MenuOpen", Entry: (*Engine).sactCmdMenuOpen},
			{Name: "MessageClear", Entry: (*Engine).sactCmdMessageClear},
			{Name: "MessageIsEmpty", Entry: (*Engine).sactCmdMessageIsEmpty},
			{Name: "MessageNewLine", Entry: (*Engine).sactCmdMessageNewLine},
			{Name: "MessageOutput", Entry: (*Engine).sactCmdMessageOutput},
			{Name: "MessageOutputEx", Entry: (*Engine).sactCmdMessageOutputEx},
			{Name: "MessagePeek", Entry: (*Engine).sactCmdMessagePeek},
			{Name: "MusicCheck", Entry: (*Engine).sactCmdMusicCheck},
			{Name: "MusicFade", Entry: (*Engine).sactCmdMusicFade},
			{Name: "MusicGetLength", Entry: (*Engine).sactCmdMusicGetLength},
			{Name: "MusicGetPos", Entry: (*Engine).sactCmdMusicGetPos},
			{Name: "MusicPlay", Entry: (*Engine).sactCmdMusicPlay},
			{Name: "MusicStop", Entry: (*Engine).sactCmdMusicStop},
			{Name: "MusicStopAll", Entry: (*Engine).sactCmdMusicStopAll},
			{Name: "MusicWait", Entry: (*Engine).sactCmdMusicWait},
			{Name: "MusicWaitPos", Entry: (*Engine).sactCmdMusicWaitPos},
			{Name: "NumToStr", Entry: (*Engine).sactCmdNumToStr},
			{Name: "Numeral_GetCG", Entry: (*Engine).sactCmdNumeralGetCG},
			{Name: "Numeral_GetPos", Entry: (*Engine).sactCmdNumeralGetPos},
			{Name: "Numeral_GetSpan", Entry: (*Engine).sactCmdNumeralGetSpan},
			{Name: "Numeral_SetCG", Entry: (*Engine).sactCmdNumeralSetCG},
			{Name: "Numeral_SetPos", Entry: (*Engine).sactCmdNumeralSetPos},
			{Name: "Numeral_SetSpan", Entry: (*Engine).sactCmdNumeralSetSpan},
			{Name: "PeekKey", Entry: (*Engine).sactCmdPeekKey},
			{Name: "PopString", Entry: (*Engine).sactCmdPopString},
			{Name: "PushString", Entry: (*Engine).sactCmdPushString},
			{Name: "QuakeScreen", Entry: (*Engine).sactCmdQuakeScreen},
			{Name: "QuakeSprite", Entry: (*Engine).sactCmdQuakeSprite},
			{Name: "QuakeSpriteAdd", Entry: (*Engine).sactCmdQuakeSpriteAdd},
			{Name: "QuakeSpriteReset", Entry: (*Engine).sactCmdQuakeSpriteReset},
			{Name: "QueryMessageSkip", Entry: (*Engine).sactCmdQueryMessageSkip},
			{Name: "QuerySpriteInfo", Entry: (*Engine).sactCmdQuerySpriteInfo},
			{Name: "QuerySpriteIsExist", Entry: (*Engine).sactCmdQuerySpriteIsExist},
			{Name: "QuerySpritePos", Entry: (*Engine).sactCmdQuerySpritePos},
			{Name: "QuerySpriteShow", Entry: (*Engine).sactCmdQuerySpriteShow},
			{Name: "QuerySpriteSize", Entry: (*Engine).sactCmdQuerySpriteSize},
			{Name: "QueryTextPos", Entry: (*Engine).sactCmdQueryTextPos},
			{Name: "RegistReplaceString", Entry: (*Engine).sactCmdRegistReplaceString},
			{Name: "SetBlendRate", Entry: (*Engine).sactCmdSetBlendRate},
			{Name: "SetMove", Entry: (*Engine).sactCmdSetMove},
			{Name: "SetMoveSpeed", Entry: (*Engine).sactCmdSetMoveSpeed},
			{Name: "SetMoveSpeedCount", Entry: (*Engine).sactCmdSetMoveSpeedCount},
			{Name: "SetMoveTime", Entry: (*Engine).sactCmdSetMoveTime},
			{Name: "SetOrigin", Entry: (*Engine).sactCmdSetOrigin},
			{Name: "SetPos", Entry: (*Engine).sactCmdSetPos},
			{Name: "SetShow", Entry: (*Engine).sactCmdSetShow},
			{Name: "SetSpriteAnimeTimeInterval", Entry: (*Engine).sactCmdSetSpriteAnimeTimeInterval},
			{Name: "SetWallPaper", Entry: (*Engine).sactCmdSetWallPaper},
			{Name: "SoundGetLinkNum", Entry: (*Engine).sactCmdSoundGetLinkNum},
			{Name: "SoundPlay", Entry: (*Engine).sactCmdSoundPlay},
			{Name: "SoundPlayLR", Entry: (*Engine).sactCmdSoundPlayLR},
			{Name: "SoundPrepare", Entry: (*Engine).sactCmdSoundPrepare},
			{Name: "SoundPrepareLR", Entry: (*Engine).sactCmdSoundPrepareLR},
			{Name: "SoundStop", Entry: (*Engine).sactCmdSoundStop},
			{Name: "SoundStopAll", Entry: (*Engine).sactCmdSoundStopAll},
			{Name: "SoundWait", Entry: (*Engine).sactCmdSoundWait},
			{Name: "SoundWaitKey", Entry: (*Engine).sactCmdSoundWaitKey},
			{Name: "SpriteDeleteCount", Entry: (*Engine).sactCmdSpriteDeleteCount},
			{Name: "SpriteFreeze", Entry: (*Engine).sactCmdSpriteFreeze},
			{Name: "SpriteFreezeCount", Entry: (*Engine).sactCmdSpriteFreezeCount},
			{Name: "SpriteSound", Entry: (*Engine).sactCmdSpriteSound},
			{Name: "SpriteSoundOB", Entry: (*Engine).sactCmdSpriteSoundOB},
			{Name: "SpriteSoundWait", Entry: (*Engine).sactCmdSpriteSoundWait},
			{Name: "SpriteThaw", Entry: (*Engine).sactCmdSpriteThaw},
			{Name: "SpriteThawCount", Entry: (*Engine).sactCmdSpriteThawCount},
			{Name: "TimerGet", Entry: (*Engine).sactCmdTimerGet},
			{Name: "TimerSet", Entry: (*Engine).sactCmdTimerSet},
			{Name: "TimerWait", Entry: (*Engine).sactCmdTimerWait},
			{Name: "Wait", Entry: (*Engine).sactCmdWait},
			{Name: "WaitKeyMessage", Entry: (*Engine).sactCmdWaitKeyMessage},
			{Name: "WaitKeySimple", Entry: (*Engine).sactCmdWaitKeySimple},
			{Name: "WaitKeySimpleTimeOut", Entry: (*Engine).sactCmdWaitKeySimpleTimeOut},
			{Name: "WaitKeySprite", Entry: (*Engine).sactCmdWaitKeySprite},
			{Name: "WaitKeySpriteTimeOut", Entry: (*Engine).sactCmdWaitKeySpriteTimeOut},
			{Name: "WaitMsgSkipKeyUp", Entry: (*Engine).sactCmdWaitMsgSkipKeyUp},
			{Name: "XMenuClear", Entry: (*Engine).sactCmdXMenuClear},
			{Name: "XMenuGetNum", Entry: (*Engine).sactCmdXMenuGetNum},
			{Name: "XMenuGetText", Entry: (*Engine).sactCmdXMenuGetText},
			{Name: "XMenuRegister", Entry: (*Engine).sactCmdXMenuRegister},
			{Name: "XMenuTitleGet", Entry: (*Engine).sactCmdXMenuTitleGet},
			{Name: "XMenuTitleRegister", Entry: (*Engine).sactCmdXMenuTitleRegister},
		},
		Reset: (*Engine).sactReset,
	})
}
