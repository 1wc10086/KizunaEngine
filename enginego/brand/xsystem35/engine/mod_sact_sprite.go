// 精灵子系统（数据/绘制/更新/动画）：sprite.c、sprite_draw.c、
// sprite_update.c、sprite_anime.c、sprite_eupdate.c 的移植。
//
// 与 mod_sact_sprite_ops.go 的边界：
//   - 本文件：精灵状态与 CG 引用、绘制/混合、更新区域、动画、特效更新；
//   - ops 文件：移动、输入事件、消息、选择、菜单、按键等待、地震。
//
// 与 SACT 主体（SACT.c 与 sact*.c 的移植，见 mod_sact.go / mod_sact_util.go）
// 的边界：
//   - 主体拥有全局 sact 会话（sactStatus）与 CG 表（sactCGInfo）、音效、
//     backlog；本文件直接使用这些既有类型，不重复定义；
//   - 精灵容器（sp[]、updatelist、movelist、事件监听表、选择窗口等）由
//     sactSpriteSystem 持有，通过 (*Engine).sactSpriteSystem() 取用。
//
// 存档：上游 SACT 的精灵状态不在 .asd 里，本移植也没有序列化它；
// sactSpriteReset 在剧本重开时把状态清回初始值。
package engine

import (
	"kizuna/enginego/brand/xsystem35/gfx"
)

// SACT 模块的上限（sact.h）。
const (
	// sactSpriteMax 对应 SPRITEMAX：精灵槽位上限。
	sactSpriteMax = 21845
	// sactSpriteMsgBufMax 对应 MSGBUFMAX：消息缓冲长度。
	sactSpriteMsgBufMax = 257 * 10
	// sactSpriteSelElementMax 对应 SEL_ELEMENT_MAX：选择肢最大元素数。
	sactSpriteSelElementMax = 20
)

// sactSpriteType 对应 sact.h 的 enum spritetype。
//
// 数值是 .ain 参数的一部分，不能重排。
type sactSpriteType int

const (
	sactSpriteTypeNone   sactSpriteType = -1
	sactSpriteTypeNormal sactSpriteType = 0
	sactSpriteTypeSwitch sactSpriteType = 1
	sactSpriteTypeGeta   sactSpriteType = 2
	sactSpriteTypeGetb   sactSpriteType = 3
	sactSpriteTypePut    sactSpriteType = 4
	sactSpriteTypeAnime  sactSpriteType = 5
	sactSpriteTypeSwput  sactSpriteType = 6
	sactSpriteTypeMsg    sactSpriteType = 100
	sactSpriteTypeWP     sactSpriteType = 101
)

// sactSpriteEvent 对应 agsevent_t：SACT 内部派发给精灵回调的事件。
type sactSpriteEvent struct {
	Type   int
	Code   int
	MouseX int
	MouseY int
}

// agsevent_type（ags.h）。
const (
	sactSpriteEvMouseMotion = iota
	sactSpriteEvButtonPress
	sactSpriteEvButtonRelease
	sactSpriteEvKeyPress
	sactSpriteEvKeyRelease
	sactSpriteEvTimer
	sactSpriteEvMouseWheel
)

// agsevent_button（ags.h）。
const (
	sactSpriteBtnLeft = iota
	sactSpriteBtnMid
	sactSpriteBtnRight
)

// sactSpriteMoveState 对应上游 sprite 的 move 匿名结构。
type sactSpriteMoveState struct {
	ToX, ToY  int
	Time      int
	Speed     int
	StartTime int
	EndTime   int
	Moving    bool
}

// sactSpriteNumeralState 对应 SACT.Numeral 参数（sp_free 时刻意保留）。
type sactSpriteNumeralState struct {
	CG   [10]int
	PosX int
	PosY int
	Span int
}

// sactSpriteGetState 对应 GETA/GETB 精灵的拖动状态。
type sactSpriteGetState struct {
	Dragging   bool
	DragStartX int
	DragStartY int
}

// sactSpriteAnimeState 对应动画精灵参数。
type sactSpriteAnimeState struct {
	Interval  int
	StartTime int
	NPat      int
	Tick      uint32
}

// sactSpriteMsgItem 是消息画布上的一个文字条目。
//
// 上游把文字栅格进 ARGB 画布；本移植不栅格化，保留“画布上有什么”的列表，
// 由 sactSpriteMsgUpdate 转成 AGS 的 TextRun。
type sactSpriteMsgItem struct {
	Text  string
	X, Y  int
	Size  int
	Color int
	Font  int
}

// sactSpriteMsgState 对应消息精灵的 u.msg。
type sactSpriteMsgState struct {
	Items   []sactSpriteMsgItem
	DspCurX int
	DspCurY int
	// Emitted 是已经写进 AGS 文字层的条目数。
	Emitted int
	// Dirty 表示文字层需要整体重发（隐藏/清空/被背景覆盖之后）。
	Dirty bool
}

// sactSpriteSelState 对应 sact_t.sel 以及 sprite_sel.c 的 static 状态。
type sactSpriteSelState struct {
	Elem       [sactSpriteSelElementMax]string
	ElemSet    [sactSpriteSelElementMax]bool
	SpNo       int
	FontSize   int
	FontType   int
	FrameDot   int
	LineSpace  int
	MoveCursor int
	Align      int

	// sprite_sel.c 的 static 变量。
	SelectedItem    int
	SelectedItemCur int
	OldState        bool
	OldIndex        int
}

// 精灵的回调种类。
//
// 上游用函数指针（eventcb/teventcb/remove/update）。Go 里直接抄函数指针也能跑，
// 但存档/测试时不可比较，而且每个精灵都存闭包会多一次分配；这里用小的枚举 +
// switch 分派，行为与上游一一对应。
const (
	sactSpriteEventCBNone = iota
	sactSpriteEventCBSwitch
	sactSpriteEventCBGet
	sactSpriteEventCBPut
)

const (
	sactSpriteTEventCBNone = iota
	sactSpriteTEventCBAnime
	sactSpriteTEventCBMove
)

const (
	sactSpriteRemoveCBNone = iota
	sactSpriteRemoveCBEvent
	sactSpriteRemoveCBTevent
)

const (
	sactSpriteUpdateCBNone = iota
	sactSpriteUpdateCBDraw
	sactSpriteUpdateCBWall
	sactSpriteUpdateCBMsg
	sactSpriteUpdateCBSel
)

// sactSprite 对应上游 struct _sprite。
//
// 属性位布局（与上游字段一一对应，顺序不变）：
//
//	显示属性：Show（是否显示）、ShowSave（Z 键隐藏前的显示状态）、
//	          BlendRate（0..255 混合率）、FreezedState（0 不固定，1..3 固定到 cgN）
//	位置属性：Loc（SetPos 指定位置）、Cur（当前实际显示位置；移动/地震改它）
//	焦点属性：Focused（鼠标焦点）、Pressed（在该精灵上按下）
//	回调属性：EventCB/TEventCB/RemoveCB/UpdateCB（种类见上面的枚举）
type sactSprite struct {
	Type sactSpriteType
	No   int

	NumSound1, NumSound2, NumSound3 int

	Width, Height int

	CG1, CG2, CG3 *sactCGInfo
	CurCG         *sactCGInfo

	Show     bool
	ShowSave bool

	BlendRate int

	FreezedState int

	LocX, LocY int
	CurX, CurY int

	Focused bool
	Pressed bool

	ExpSp []*sactSprite

	Move    sactSpriteMoveState
	Numeral sactSpriteNumeralState
	Get     sactSpriteGetState
	Anime   sactSpriteAnimeState
	Msg     sactSpriteMsgState

	EventCB  int
	TEventCB int
	RemoveCB int
	UpdateCB int
}

// sactSpriteDepthMap 对应上游 sact.dmap（每像素一个 uint16 精灵号）。
type sactSpriteDepthMap struct {
	W, H int
	Pix  []uint16
}

// sactSpriteXmenu 对应 sprite_xmenu.c 的 static struct _xm。
type sactSpriteXmenu struct {
	Title    string
	HasTitle bool
	Ret      [sactSpriteSelElementMax]int
	Item     [sactSpriteSelElementMax]string
	ItemSet  [sactSpriteSelElementMax]bool
}

// sactSpriteInput 记录上一次轮询时的输入状态，用来把“当前状态”的差量
// 还原成上游 SDL 事件流（按下/抬起各一次）。
type sactSpriteInput struct {
	Inited        bool
	LastMouseX    int
	LastMouseY    int
	LastButtons   int
	LastKeys      [numKeycodes]bool
	LastWheelFwd  int
	LastWheelBack int
}

// sactSpriteSystem 是 sact_t 中精灵容器的全部状态（对应上游 sact.sp、
// updatelist、movelist、事件监听表、选择窗口、深度图等）。
//
// 跨子系统共享的标量（waitType/waitKey/origin/log/...）在 mod_sact.go 的全局
// sact 里，本结构不另存一份，避免两份状态分叉。
type sactSpriteSystem struct {
	Sp [sactSpriteMax]*sactSprite

	SpZhide []*sactSprite
	SpQuake []*sactSprite

	UpdateList []*sactSprite

	MsgBuf  []byte
	MsgBuf2 []byte

	Sel sactSpriteSelState
	XM  sactSpriteXmenu

	EventListeners   []*sactSprite
	TEventListeners  []*sactSprite
	TEventRemoveList []*sactSprite

	MoveList      []*sactSprite
	MoveStartTime int
	MoveCurTime   int

	UpdateArea []gfx.Rect
	UpdateRect gfx.Rect

	DraggedSp *sactSprite
	Dropped   bool

	DMap sactSpriteDepthMap

	// NumSoundOB 对应上游 sact.numsoundob：范围外点击时播放的音效编号。
	// 主体通过 sactSpriteSoundOb 设置，事件回调在精灵交互等待里使用。
	NumSoundOB int

	// input 是 sactSpritePumpEvents 使用的持久输入基线。
	input sactSpriteInput

	// rng 对应 mt19937-1.c 的全局状态（抖动/地震用）。
	rng sactSpriteMT

	// quakeIndex 对应 screen_quake.c 的 static int i（跨调用保留）。
	quakeIndex int
}

// sactSpriteSystems 按 Engine 保存精灵子系统状态。
//
// Engine 结构体由积分器维护，本文件不能给它加字段（PORTING.md 的硬性规则），
// 所以用旁表保存；SACT 主体通过 sactSpriteSystem() 拿到同一个指针。
// VM 只在一条 goroutine 上执行，不需要加锁。
var sactSpriteSystems = map[*Engine]*sactSpriteSystem{}

// sactSpriteSystem 返回（必要时建立）本 Engine 的精灵状态。
func (e *Engine) sactSpriteSystem() *sactSpriteSystem {
	if st := sactSpriteSystems[e]; st != nil {
		return st
	}
	st := &sactSpriteSystem{}
	st.MsgBuf = make([]byte, 0, sactSpriteMsgBufMax)
	st.MsgBuf2 = make([]byte, 0, sactSpriteMsgBufMax)
	st.Sel.SelectedItem = -1
	st.Sel.FontType = gfx.FontGothic
	sactSpriteSystems[e] = st
	return st
}

// ---- 链表辅助（list.c 的 SList：append 允许重复，remove 只删第一个）----

// sactSpriteListAppend 对应 slist_append。
func sactSpriteListAppend(list []*sactSprite, sp *sactSprite) []*sactSprite {
	return append(list, sp)
}

// sactSpriteListRemove 对应 slist_remove：只删除第一个匹配节点。
func sactSpriteListRemove(list []*sactSprite, sp *sactSprite) []*sactSprite {
	for i, item := range list {
		if item == sp {
			return append(list[:i], list[i+1:]...)
		}
	}
	return list
}

// sactSpriteListInsertSorted 对应 slist_insert_sorted(compare_spriteno_smallfirst)：
// 按精灵号从小到大插入（compare 返回 <= 0 时继续前进，所以相同编号插在后面）。
func sactSpriteListInsertSorted(list []*sactSprite, sp *sactSprite) []*sactSprite {
	pos := len(list)
	for i, item := range list {
		if item.No > sp.No {
			pos = i
			break
		}
	}
	list = append(list, nil)
	copy(list[pos+1:], list[pos:])
	list[pos] = sp
	return list
}

// sactSpriteListIndexOf 对应 slist_index。
func sactSpriteListIndexOf(list []*sactSprite, sp *sactSprite) int {
	for i, item := range list {
		if item == sp {
			return i
		}
	}
	return -1
}

// ---- 与 SACT 主体的共享接口 ----

// sactSpritePlaySound 对应 ssnd_play：0 表示“没有音效”，直接忽略。
func (e *Engine) sactSpritePlaySound(no int) {
	if no == 0 {
		return
	}
	e.ssndPlay(no)
}

// sactSpriteAddRefCG 对应 scg_addref：0 表示“没有 CG”，不查表
// （上游写的是 cg ? scg_addref(cg) : NULL）。
func (e *Engine) sactSpriteAddRefCG(no int) *sactCGInfo {
	if no == 0 {
		return nil
	}
	return e.scgAddRef(no)
}

// sactSpriteCGNo 返回 CG 编号；空引用是 0（上游 NULL 判断）。
func sactSpriteCGNo(cg *sactCGInfo) int {
	if cg == nil {
		return 0
	}
	return cg.no
}

// sactSpriteAt 返回指定编号的精灵（对应 sact.sp[no]）。
// 越界返回 nil；调用方按上游的 SP_ASSERT_NO 语义处理。
func (e *Engine) sactSpriteAt(no int) *sactSprite {
	if no < 0 || no >= sactSpriteMax {
		return nil
	}
	return e.sactSpriteSystem().Sp[no]
}

// sactSpriteAssertNo 对应 SP_ASSERT_NO 宏：只查上界（上游没查负数）。
// Go 不能负索引，所以负数也一并拒绝；返回 false 时调用方直接返回。
func (e *Engine) sactSpriteAssertNo(no int) bool {
	if no < 0 || no >= sactSpriteMax {
		e.logWarning("sact: sprite no is too large (should be %d < %d)", no, sactSpriteMax)
		return false
	}
	return true
}

// ---- sprite.c ----

// sactSpriteInit 对应 sp_init：建立全部精灵槽位并设置壁纸。
//
// 上游在这里挂 nact->msgout = smsg_add 和 ags.eventcb = spev_callback。
// 本移植的两个入口分别是 sactSpriteMsgAdd 与 sactSpriteEventCallback，
// 由 SACT 主体在 sactInit 里接线（这里重复设置会覆盖主体的选择）。
func (e *Engine) sactSpriteInit() {
	st := e.sactSpriteSystem()
	// 上游 sp_init 只在启动时调用一次；这里仍然清空更新表，
	// 保证重复初始化（重开游戏）不会留下旧节点。
	st.UpdateList = nil
	st.NumSoundOB = 0
	for i := 0; i < sactSpriteMax; i++ {
		st.Sp[i] = &sactSprite{No: i, Type: sactSpriteTypeNone, Show: false}
	}
	// 深度图与主画布同尺寸（sact.dmap 归精灵层所有）。
	if e.AGS != nil && e.AGS.DIB != nil {
		st.DMap.W, st.DMap.H = e.AGS.DIB.Width, e.AGS.DIB.Height
		st.DMap.Pix = make([]uint16, st.DMap.W*st.DMap.H)
	}
	e.sactSpriteSetWallPaper(0)
	st.UpdateList = sactSpriteListAppend(st.UpdateList, st.Sp[0])
}

// sactSpriteReset 对应 sp_reset。
func (e *Engine) sactSpriteReset() {
	e.sactSpriteClearZKeyHideAll()
	e.sactSpriteClearQuakeAll()
	e.sactSpriteFreeAll()
	// 会话级的音效对象计数在 SACT_reset 时归零。
	e.sactSpriteSystem().NumSoundOB = 0
}

// sactSpriteNew 对应 sp_new：新建指定类型的精灵并登记到更新表。
func (e *Engine) sactSpriteNew(no, cg1, cg2, cg3, typ int) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	st := e.sactSpriteSystem()
	sp := st.Sp[no]

	if sp.Type != sactSpriteTypeNone {
		e.sactSpriteFree(no)
	}

	// 更新列表按编号排序：绘制顺序就是精灵号的堆叠顺序。
	st.UpdateList = sactSpriteListInsertSorted(st.UpdateList, sp)

	sp.Type = sactSpriteType(typ)
	sp.No = no

	// 上游在 set 时刻而不是 draw 时刻取 CG 引用。
	sp.CG1 = e.sactSpriteAddRefCG(cg1)
	sp.CG2 = e.sactSpriteAddRefCG(cg2)
	sp.CG3 = e.sactSpriteAddRefCG(cg3)

	sp.CurCG = sp.CG1

	sp.Show = true
	sp.BlendRate = 255
	sp.LocX, sp.LocY = 0, 0
	sp.CurX, sp.CurY = sp.LocX, sp.LocY

	if sp.CurCG == nil {
		sp.Width, sp.Height = 0, 0
	} else if sp.CurCG.sf != nil {
		sp.Width = sp.CurCG.sf.Width
		sp.Height = sp.CurCG.sf.Height
	} else {
		sp.Width, sp.Height = 0, 0
	}

	sp.FreezedState = 0
	sp.UpdateCB = sactSpriteUpdateCBDraw

	// 各精灵类型的初始化。
	switch sactSpriteType(typ) {
	case sactSpriteTypeSwitch:
		e.sactSpriteSwitchSetup(sp)
	case sactSpriteTypeGeta, sactSpriteTypeGetb:
		e.sactSpriteGetSetup(sp)
	case sactSpriteTypePut, sactSpriteTypeSwput:
		e.sactSpritePutSetup(sp)
	case sactSpriteTypeAnime:
		e.sactSpriteAnimeSetup(sp)
	}
}

// sactSpriteNewMsg 对应 sp_new_msg：消息精灵。
func (e *Engine) sactSpriteNewMsg(no, x, y, width, height int) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	st := e.sactSpriteSystem()
	sp := st.Sp[no]

	if sp.Type != sactSpriteTypeNone {
		e.sactSpriteFree(no)
	}
	st.UpdateList = sactSpriteListInsertSorted(st.UpdateList, sp)

	sp.Type = sactSpriteTypeMsg
	sp.No = no
	sp.Show = true
	sp.BlendRate = 255
	sp.FreezedState = 0
	sp.LocX = x - sact.origin.X
	sp.LocY = y - sact.origin.Y
	sp.Msg.DspCurX = 0
	sp.Msg.DspCurY = 0
	sp.Width = width
	sp.Height = height
	sp.CurX, sp.CurY = sp.LocX, sp.LocY
	sp.Msg.Items = nil
	sp.Msg.Emitted = 0
	sp.Msg.Dirty = true

	sp.UpdateCB = sactSpriteUpdateCBMsg
}

// sactSpriteSetWallPaper 对应 sp_set_wall_paper：编号 0 是壁纸精灵。
func (e *Engine) sactSpriteSetWallPaper(no int) {
	st := e.sactSpriteSystem()
	sp := st.Sp[0]

	if sp.CurCG != nil {
		scgDeref(sp.CurCG)
	}
	sp.CurCG = e.sactSpriteAddRefCG(no)

	if sp.CurCG != nil {
		sp.UpdateCB = sactSpriteUpdateCBDraw
		if sp.CurCG.sf != nil {
			sp.Width = sp.CurCG.sf.Width
			sp.Height = sp.CurCG.sf.Height
		}
	} else {
		// 黑色壁纸：宽度不动（上游也没设），高度取主画布高度。
		if e.AGS != nil && e.AGS.DIB != nil {
			sp.Height = e.AGS.DIB.Height
		}
		sp.CurCG = nil
		sp.UpdateCB = sactSpriteUpdateCBWall
	}

	sp.Type = sactSpriteTypeWP
	sp.Show = true
	sp.BlendRate = 255
	sp.CurX, sp.CurY = 0, 0
}

// sactSpriteFreeAll 对应 sp_free_all：保留壁纸 0。
func (e *Engine) sactSpriteFreeAll() {
	for i := 1; i < sactSpriteMax; i++ {
		e.sactSpriteFree(i)
	}
}

// sactSpriteFree 对应 sp_free。
func (e *Engine) sactSpriteFree(no int) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	st := e.sactSpriteSystem()
	sp := st.Sp[no]

	// 移动尚未开始：直接从移动列表删除（已开始的由 tevent 收尾）。
	if !sp.Move.Moving {
		st.MoveList = sactSpriteListRemove(st.MoveList, sp)
	}

	// 消息/选择精灵的文字是独立于像素的持久层：释放前必须收掉，
	// 否则 TextRun 会一直留在屏幕上（上游是画布随 sprite 一起销毁）。
	if e.AGS != nil {
		rect := gfx.Rect{X: sp.CurX, Y: sp.CurY, W: sp.Width, H: sp.Height}
		switch sp.UpdateCB {
		case sactSpriteUpdateCBMsg:
			if sp.Msg.Emitted > 0 {
				e.AGS.ClearTextRect(rect)
			}
		case sactSpriteUpdateCBSel:
			e.AGS.ClearTextRect(rect)
		}
	}

	scgDeref(sp.CG1)
	scgDeref(sp.CG2)
	scgDeref(sp.CG3)
	sp.CG1, sp.CG2, sp.CG3 = nil, nil, nil

	switch sp.RemoveCB {
	case sactSpriteRemoveCBEvent:
		e.sactSpriteRemoveEventlistener(sp)
	case sactSpriteRemoveCBTevent:
		e.sactSpriteRemoveTEventlistener(sp)
	}

	// 说明精灵列表：上游只释放节点，不释放被说明的精灵本身。
	sp.ExpSp = nil

	// 消息精灵的 canvas：本移植没有像素 canvas，文字条目随结构体重置。
	st.UpdateList = sactSpriteListRemove(st.UpdateList, sp)

	// SACT.Numeral_XXX 的设置要保留（上游 memcpy 回来的原因）。
	numeral := sp.Numeral
	*sp = sactSprite{
		Type:    sactSpriteTypeNone,
		No:      no,
		Show:    false,
		Numeral: numeral,
	}
}

// sactSpriteSetShow 对应 sp_set_show：从 wNum 起连续 wCount 个。
func (e *Engine) sactSpriteSetShow(no, count, show int) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	st := e.sactSpriteSystem()
	for i := no; i < no+count; i++ {
		// 最后一个槽位保留（上游 SPRITEMAX-1）。
		if i >= sactSpriteMax-1 {
			break
		}
		st.Sp[i].Show = show == 1
	}
}

// sactSpriteSetPos 对应 sp_set_pos。
func (e *Engine) sactSpriteSetPos(no, x, y int) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	sp := e.sactSpriteSystem().Sp[no]
	sp.LocX = x - sact.origin.X
	sp.LocY = y - sact.origin.Y
	sp.CurX, sp.CurY = sp.LocX, sp.LocY
}

// sactSpriteSetMove 对应 sp_set_move：登记移动，真正开始在所有精灵更新时。
func (e *Engine) sactSpriteSetMove(no, x, y int) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	st := e.sactSpriteSystem()
	sp := st.Sp[no]
	sp.Move.ToX = x - sact.origin.X
	sp.Move.ToY = y - sact.origin.Y
	if sp.Move.Time == 0 && sp.Move.Speed == 0 {
		sp.Move.Speed = 100
	}
	sp.CurX, sp.CurY = sp.LocX, sp.LocY
	st.MoveList = sactSpriteListAppend(st.MoveList, sp)
}

// sactSpriteSetMoveTime 对应 sp_set_movetime（单位 1/100 秒）。
func (e *Engine) sactSpriteSetMoveTime(no, t int) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	sp := e.sactSpriteSystem().Sp[no]
	sp.Move.Time = t * 10
	sp.Move.Speed = 0
}

// sactSpriteSetMoveSpeed 对应 sp_set_movespeed。
func (e *Engine) sactSpriteSetMoveSpeed(no, speed int) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	if speed == 0 {
		speed = 1
	}
	sp := e.sactSpriteSystem().Sp[no]
	sp.Move.Speed = speed
	sp.Move.Time = 0
}

// sactSpriteAddZKeyHide 对应 sp_add_zkey_hidesprite。
func (e *Engine) sactSpriteAddZKeyHide(no int) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	st := e.sactSpriteSystem()
	st.SpZhide = sactSpriteListAppend(st.SpZhide, st.Sp[no])
}

// sactSpriteClearZKeyHideAll 对应 sp_clear_zkey_hidesprite_all。
func (e *Engine) sactSpriteClearZKeyHideAll() {
	e.sactSpriteSystem().SpZhide = nil
}

// sactSpriteFreeze 对应 sp_freeze_sprite：把当前 CG 固定到 cgN。
func (e *Engine) sactSpriteFreeze(no, index int) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	sp := e.sactSpriteSystem().Sp[no]
	sp.FreezedState = index
	switch index {
	case 1:
		sp.CurCG = sp.CG1
	case 2:
		sp.CurCG = sp.CG2
	case 3:
		sp.CurCG = sp.CG3
	}
}

// sactSpriteThaw 对应 sp_thaw_sprite。
func (e *Engine) sactSpriteThaw(no int) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	e.sactSpriteSystem().Sp[no].FreezedState = 0
}

// sactSpriteAddQuake 对应 sp_add_quakesprite。
func (e *Engine) sactSpriteAddQuake(no int) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	st := e.sactSpriteSystem()
	st.SpQuake = sactSpriteListAppend(st.SpQuake, st.Sp[no])
}

// sactSpriteClearQuakeAll 对应 sp_clear_quakesprite_all。
func (e *Engine) sactSpriteClearQuakeAll() {
	e.sactSpriteSystem().SpQuake = nil
}

// sactSpriteSetAnimeInterval 对应 sp_set_animeinterval（单位 1/100 秒）。
func (e *Engine) sactSpriteSetAnimeInterval(no, t int) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	sp := e.sactSpriteSystem().Sp[no]
	if sp.Type != sactSpriteTypeAnime {
		return
	}
	sp.Anime.Interval = t * 10
}

// sactSpriteSetBlendRate 对应 sp_set_blendrate。
func (e *Engine) sactSpriteSetBlendRate(no, count, rate int) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	st := e.sactSpriteSystem()
	for i := no; i < no+count; i++ {
		if i >= sactSpriteMax-1 {
			break
		}
		st.Sp[i].BlendRate = rate
	}
}

// sactSpriteExists 对应 sp_exists。
func (e *Engine) sactSpriteExists(no int) bool {
	if no < 0 || no >= sactSpriteMax {
		return false
	}
	return e.sactSpriteSystem().Sp[no].Type != sactSpriteTypeNone
}

// sactSpriteQueryInfo 对应 sp_query_info：返回类型与三个 CG 编号。
func (e *Engine) sactSpriteQueryInfo(no int, vtype, vcg1, vcg2, vcg3 *VMVar) bool {
	if no < 0 || no >= sactSpriteMax {
		e.sactSpriteSetVar(vtype, 0)
		e.sactSpriteSetVar(vcg1, 0)
		e.sactSpriteSetVar(vcg2, 0)
		e.sactSpriteSetVar(vcg3, 0)
		return false
	}
	sp := e.sactSpriteSystem().Sp[no]
	if sp.Type == sactSpriteTypeNone {
		e.sactSpriteSetVar(vtype, 0)
		e.sactSpriteSetVar(vcg1, 0)
		e.sactSpriteSetVar(vcg2, 0)
		e.sactSpriteSetVar(vcg3, 0)
		return false
	}
	e.sactSpriteSetVar(vtype, int(sp.Type))
	e.sactSpriteSetVar(vcg1, sactSpriteCGNo(sp.CG1))
	e.sactSpriteSetVar(vcg2, sactSpriteCGNo(sp.CG2))
	e.sactSpriteSetVar(vcg3, sactSpriteCGNo(sp.CG3))
	return true
}

// sactSpriteSetVar 是 vmvar_t* 赋值的空指针保护。
//
// 上游 NULL 是未定义行为；Go 的 *VMVar 可能来自 vResolveRef 的 nil，
// 直接解引用会 panic，所以这里按“写不进去就丢弃”处理。
func (e *Engine) sactSpriteSetVar(p *VMVar, v int) {
	if p != nil {
		*p = VMVar(v)
	}
}

// sactSpriteQueryShow 对应 sp_query_show。
func (e *Engine) sactSpriteQueryShow(no int, vshow *VMVar) bool {
	if no < 0 || no >= sactSpriteMax || e.sactSpriteSystem().Sp[no].Type == sactSpriteTypeNone {
		e.sactSpriteSetVar(vshow, 0)
		return false
	}
	if e.sactSpriteSystem().Sp[no].Show {
		e.sactSpriteSetVar(vshow, 1)
	} else {
		e.sactSpriteSetVar(vshow, 0)
	}
	return true
}

// sactSpriteQueryPos 对应 sp_query_pos（返回 loc，不是 cur）。
func (e *Engine) sactSpriteQueryPos(no int, vx, vy *VMVar) bool {
	if no < 0 || no >= sactSpriteMax || e.sactSpriteSystem().Sp[no].Type == sactSpriteTypeNone {
		e.sactSpriteSetVar(vx, 0)
		e.sactSpriteSetVar(vy, 0)
		return false
	}
	sp := e.sactSpriteSystem().Sp[no]
	e.sactSpriteSetVar(vx, sp.LocX)
	e.sactSpriteSetVar(vy, sp.LocY)
	return true
}

// sactSpriteQuerySize 对应 sp_query_size。
func (e *Engine) sactSpriteQuerySize(no int, vw, vh *VMVar) bool {
	if no < 0 || no >= sactSpriteMax || e.sactSpriteSystem().Sp[no].Type == sactSpriteTypeNone {
		e.sactSpriteSetVar(vw, 0)
		e.sactSpriteSetVar(vh, 0)
		return false
	}
	sp := e.sactSpriteSystem().Sp[no]
	e.sactSpriteSetVar(vw, sp.Width)
	e.sactSpriteSetVar(vh, sp.Height)
	return true
}

// sactSpriteQueryTextPos 对应 sp_query_textpos：文字精灵当前的输出位置。
func (e *Engine) sactSpriteQueryTextPos(no int, vx, vy *VMVar) bool {
	if no < 0 || no >= sactSpriteMax {
		e.sactSpriteSetVar(vx, 0)
		e.sactSpriteSetVar(vy, 0)
		return false
	}
	sp := e.sactSpriteSystem().Sp[no]
	if sp.Type != sactSpriteTypeMsg {
		e.sactSpriteSetVar(vx, 0)
		e.sactSpriteSetVar(vy, 0)
		return false
	}
	e.sactSpriteSetVar(vx, sp.Msg.DspCurX+sp.LocX)
	e.sactSpriteSetVar(vy, sp.Msg.DspCurY+sp.LocY)
	return true
}

// sactSpriteCheckNumIndex 是 numeral.cg[nIndex] 的边界检查。
// 上游不检查（越界是 UB）；Go 会 panic，所以显式拒绝并记录。
func (e *Engine) sactSpriteCheckNumIndex(index int) bool {
	if index < 0 || index >= 10 {
		e.logWarning("sact: numeral index out of range: %d", index)
		return false
	}
	return true
}

// sactSpriteNumSetCG 对应 sp_num_setcg。
func (e *Engine) sactSpriteNumSetCG(no, index, cg int) {
	if !e.sactSpriteAssertNo(no) || !e.sactSpriteCheckNumIndex(index) {
		return
	}
	e.sactSpriteSystem().Sp[no].Numeral.CG[index] = cg
}

// sactSpriteNumGetCG 对应 sp_num_getcg。
func (e *Engine) sactSpriteNumGetCG(no, index int, vcg *VMVar) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	if !e.sactSpriteCheckNumIndex(index) {
		e.sactSpriteSetVar(vcg, 0)
		return
	}
	e.sactSpriteSetVar(vcg, e.sactSpriteSystem().Sp[no].Numeral.CG[index])
}

// sactSpriteNumSetPos 对应 sp_num_setpos。
func (e *Engine) sactSpriteNumSetPos(no, x, y int) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	sp := e.sactSpriteSystem().Sp[no]
	sp.Numeral.PosX, sp.Numeral.PosY = x, y
}

// sactSpriteNumGetPos 对应 sp_num_getpos。
func (e *Engine) sactSpriteNumGetPos(no int, vx, vy *VMVar) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	sp := e.sactSpriteSystem().Sp[no]
	e.sactSpriteSetVar(vx, sp.Numeral.PosX)
	e.sactSpriteSetVar(vy, sp.Numeral.PosY)
}

// sactSpriteNumSetSpan 对应 sp_num_setspan。
func (e *Engine) sactSpriteNumSetSpan(no, span int) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	e.sactSpriteSystem().Sp[no].Numeral.Span = span
}

// sactSpriteNumGetSpan 对应 sp_num_getspan。
func (e *Engine) sactSpriteNumGetSpan(no int, vspan *VMVar) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	e.sactSpriteSetVar(vspan, e.sactSpriteSystem().Sp[no].Numeral.Span)
}

// sactSpriteExpClear 对应 sp_exp_clear：遍历更新表，清掉每个精灵的说明精灵表。
func (e *Engine) sactSpriteExpClear() {
	for _, sp := range e.sactSpriteSystem().UpdateList {
		if sp == nil {
			continue
		}
		e.sactSpriteExpDel(sp.No)
	}
}

// sactSpriteExpAdd 对应 sp_exp_add：swsp 获得焦点时显示 expsp。
func (e *Engine) sactSpriteExpAdd(no1, no2 int) {
	if !e.sactSpriteAssertNo(no1) || !e.sactSpriteAssertNo(no2) {
		return
	}
	st := e.sactSpriteSystem()
	swsp, expsp := st.Sp[no1], st.Sp[no2]
	swsp.ExpSp = sactSpriteListAppend(swsp.ExpSp, expsp)
}

// sactSpriteExpDel 对应 sp_exp_del。
func (e *Engine) sactSpriteExpDel(no int) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	sp := e.sactSpriteSystem().Sp[no]
	sp.ExpSp = nil
}

// sactSpriteSoundSet 对应 sp_sound_set。
func (e *Engine) sactSpriteSoundSet(no, wave1, wave2, wave3 int) {
	if !e.sactSpriteAssertNo(no) {
		return
	}
	sp := e.sactSpriteSystem().Sp[no]
	sp.NumSound1, sp.NumSound2, sp.NumSound3 = wave1, wave2, wave3
}

// sactSpriteSoundWait 对应 sp_sound_wait。上游本身就是 WARNING 空实现
// （音效等待由 sactsound.c 的 ssnd_wait 负责），这里保持同样的行为。
func (e *Engine) sactSpriteSoundWait() {
	e.logWarning("sact: sp_sound_wait is not implemented (same as upstream)")
}

// sactSpriteSoundOb 对应 sp_sound_ob：范围外点击音。
func (e *Engine) sactSpriteSoundOb(wave int) {
	st := e.sactSpriteSystem()
	st.NumSoundOB = wave
	// 全局 sact 里也有同名镜像（SACT 主体使用），保持两边一致。
	sact.numSoundOB = wave
}

// sactSpriteIsInSprite 对应 sp_is_insprite：查 depth map 上该坐标的精灵号。
func (e *Engine) sactSpriteIsInSprite(sp *sactSprite, x, y int) bool {
	st := e.sactSpriteSystem()
	dm := &st.DMap
	if x < 0 || y < 0 || x >= dm.W || y >= dm.H {
		return false
	}
	return dm.Pix[y*dm.W+x] == uint16(sp.No)
}

// ---- sprite_draw.c ----

// sactSpriteDraw 对应 sp_draw：把当前 CG 贴到主画布。
func (e *Engine) sactSpriteDraw(sp *sactSprite) {
	if sp == nil || sp.CurCG == nil {
		return
	}
	cg := sp.CurCG
	if cg.text != nil {
		// 文本 CG 的 sf 只是透明占位画布：真正的字形由宿主用平台字体画。
		st := e.sactSpriteSystem()
		if _, ok := gfx.Intersect(gfx.Rect{X: sp.CurX, Y: sp.CurY, W: sp.Width, H: sp.Height}, st.UpdateRect); !ok {
			return
		}
		e.AGS.DrawStringRGB(e.AGS.DIB, sp.CurX, sp.CurY, cg.text.str, cg.text.color, cg.text.size, e.AGS.FontWeight)
		return
	}
	if cg.sf == nil {
		return
	}
	sf := cg.sf
	st := e.sactSpriteSystem()

	cgRect := gfx.Rect{W: sf.Width, H: sf.Height}
	sx, sy := 0, 0
	dx, dy := sp.CurX, sp.CurY
	w, h := sf.Width, sf.Height
	if !gfx.ClipCopyRect(cgRect, st.UpdateRect, &sx, &sy, &dx, &dy, &w, &h) {
		return
	}
	e.sactSpriteBlit(sf, sx, sy, dx, dy, w, h, sp.BlendRate)
}

// sactSpriteDrawWall 对应 sp_draw_wall：用黑色填满更新区域。
func (e *Engine) sactSpriteDrawWall(sp *sactSprite) {
	if e.AGS == nil {
		return
	}
	st := e.sactSpriteSystem()
	r := st.UpdateRect
	e.AGS.FillRectangle(r.X, r.Y, r.W, r.H, 0)
}

// sactSpriteDrawDMap 对应 sp_draw_dmap：把精灵占用的像素写进 depth map。
func (e *Engine) sactSpriteDrawDMap(sp *sactSprite) {
	st := e.sactSpriteSystem()
	if sp == nil || !sp.Show {
		return
	}
	// 拖动中的精灵不参与 depth map（它永远在最上层）。
	if sp == st.DraggedSp {
		return
	}
	if sp.CurCG == nil || sp.CurCG.sf == nil || e.AGS == nil || e.AGS.DIB == nil {
		return
	}
	sf := sp.CurCG.sf
	dm := &st.DMap
	if dm.Pix == nil ||
		dm.W != e.AGS.DIB.Width || dm.H != e.AGS.DIB.Height {
		dm.W, dm.H = e.AGS.DIB.Width, e.AGS.DIB.Height
		dm.Pix = make([]uint16, dm.W*dm.H)
	}

	sx, sy := 0, 0
	dx, dy := sp.CurX, sp.CurY
	w, h := sf.Width, sf.Height
	if !gfx.ClipCopyRect(gfx.Rect{W: sf.Width, H: sf.Height}, gfx.Rect{W: dm.W, H: dm.H},
		&sx, &sy, &dx, &dy, &w, &h) {
		return
	}

	val := uint16(sp.No)
	if sf.Alpha != nil {
		// alpha 平面 > 0 的地方才算精灵可见。
		for row := 0; row < h; row++ {
			src := (sy+row)*sf.Width + sx
			dst := (dy+row)*dm.W + dx
			for x := 0; x < w; x++ {
				if sf.Alpha[src+x] > 0 {
					dm.Pix[dst+x] = val
				}
			}
		}
		return
	}
	for row := 0; row < h; row++ {
		dst := (dy+row)*dm.W + dx
		for x := 0; x < w; x++ {
			dm.Pix[dst+x] = val
		}
	}
}

// sactSpriteBlit 把源表面贴到主画布。
//
// 对应上游 SDL_BlitSurface + SDL_BLENDMODE_BLEND：
//   - 源 alpha 平面（ARGB 源）和混合率相乘得到每个像素的有效不透明度；
//   - alpha=0 跳过，alpha=255 直接写，其余按 src-over 混合；
//   - 目标 8bpp 时混合结果要查最近调色板（SDL 也是把 RGB 转成调色板下标）。
func (e *Engine) sactSpriteBlit(src *gfx.Surface, sx, sy, dx, dy, w, h, blendRate int) {
	if e.AGS == nil {
		return
	}
	dst := e.AGS.DIB
	if dst == nil || src == nil {
		return
	}
	if blendRate < 0 {
		blendRate = 0
	}
	if blendRate > 255 {
		blendRate = 255
	}
	hasAlpha := src.Alpha != nil
	// 8bpp 目标要做 RGB→调色板下标的最近邻查找，每种颜色查一次后缓存。
	// SACT 的 CG 颜色重复度很高，这样热路径只付一次 256 色调色板扫描。
	var palCache map[uint32]uint32
	if dst.Depth == 8 {
		palCache = make(map[uint32]uint32, 256)
	}
	for row := 0; row < h; row++ {
		srcRow := (sy+row)*src.Width + sx
		dstRow := (dy+row)*dst.Width + dx
		for x := 0; x < w; x++ {
			si := srcRow + x
			di := dstRow + x
			alpha := 255
			if hasAlpha {
				alpha = int(src.Alpha[si])
			}
			if blendRate != 255 {
				alpha = alpha * blendRate / 255
			}
			if alpha == 0 {
				continue
			}
			sv := src.Pix[si]
			if alpha == 255 && !hasAlpha && src.Depth == dst.Depth {
				// 完全不透明且格式相同：保留原始像素值（8bpp 时是调色板下标，
				// 不能先展开成 RGB 再查表，否则会丢下标）。
				dst.Pix[di] = sv
				continue
			}
			sr, sg, sb := gfx.RGB(sv, src.Depth, &e.AGS.Pal)
			if alpha < 255 {
				dr, dg, db := gfx.RGB(dst.Pix[di], dst.Depth, &e.AGS.Pal)
				sr = uint8((int(sr)*alpha + int(dr)*(255-alpha)) / 255)
				sg = uint8((int(sg)*alpha + int(dg)*(255-alpha)) / 255)
				sb = uint8((int(sb)*alpha + int(db)*(255-alpha)) / 255)
			}
			if dst.Depth == 8 {
				key := uint32(sr)<<16 | uint32(sg)<<8 | uint32(sb)
				idx, ok := palCache[key]
				if !ok {
					idx = e.sactSpriteNearestPalette(sr, sg, sb)
					palCache[key] = idx
				}
				dst.Pix[di] = idx
			} else {
				e.sactSpriteWritePixel(dst, di, sr, sg, sb)
			}
		}
	}
}

// sactSpriteWritePixel 把 RGB 写进目标表面（按目标深度转换）。
func (e *Engine) sactSpriteWritePixel(s *gfx.Surface, i int, r, g, b uint8) {
	if s == nil || i < 0 || i >= len(s.Pix) {
		return
	}
	switch s.Depth {
	case 8:
		s.Pix[i] = e.sactSpriteNearestPalette(r, g, b)
	case 16:
		s.Pix[i] = uint32(uint16(r&0xf8)<<8 | uint16(g&0xfc)<<3 | uint16(b)>>3)
	default:
		s.Pix[i] = uint32(r)<<16 | uint32(g)<<8 | uint32(b)
	}
}

// sactSpriteNearestPalette 对应 gfx_draw.c 的 nearest_color：加权平方距离，
// 权重 30/59/11 与人眼敏感度一致。gfx 里的同名函数未导出，所以在这里保留一份。
func (e *Engine) sactSpriteNearestPalette(r, g, b uint8) uint32 {
	best, bestDist := 0, int(^uint(0)>>1)
	for i := 0; i < 256; i++ {
		c := e.AGS.Pal[i]
		dr := int(r) - int(c.R)
		dg := int(g) - int(c.G)
		db := int(b) - int(c.B)
		d := dr*dr*30 + dg*dg*59 + db*db*11
		if d < bestDist {
			bestDist = d
			best = i
		}
	}
	return uint32(best)
}

// ---- sprite_update.c ----

// sactSpriteUnionRect 对应 SDL_GetRectUnion（空矩形被忽略）。
func sactSpriteUnionRect(a, b gfx.Rect) gfx.Rect {
	if a.Empty() {
		return b
	}
	if b.Empty() {
		return a
	}
	x0 := min(a.X, b.X)
	y0 := min(a.Y, b.Y)
	x1 := max(a.X+a.W, b.X+b.W)
	y1 := max(a.Y+a.H, b.Y+b.H)
	return gfx.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// sactSpriteGetUpdateArea 对应 get_updatearea：把登记的矩形求并集，
// 再与屏幕求交，结果写进 UpdateRect。
func (e *Engine) sactSpriteGetUpdateArea() {
	st := e.sactSpriteSystem()
	var clip gfx.Rect
	for _, r := range st.UpdateArea {
		clip = sactSpriteUnionRect(clip, r)
	}
	st.UpdateArea = nil

	screen := gfx.Rect{}
	if e.AGS != nil && e.AGS.DIB != nil {
		screen = gfx.Rect{W: e.AGS.DIB.Width, H: e.AGS.DIB.Height}
	}
	if r, ok := gfx.Intersect(screen, clip); ok {
		st.UpdateRect = r
	} else {
		st.UpdateRect = gfx.Rect{}
	}
}

// sactSpriteUpdateEach 对应 do_update_each：按编号顺序更新可见精灵。
func (e *Engine) sactSpriteUpdateEach() {
	st := e.sactSpriteSystem()
	for _, sp := range st.UpdateList {
		if sp == nil {
			continue
		}
		if !sp.Show {
			// 隐藏的消息精灵要把已经交给宿主的文字层收掉：上游隐藏后不再
			// blit canvas，而 AGS 的 TextRun 是独立于像素的持久层。
			if sp.UpdateCB == sactSpriteUpdateCBMsg && sp.Msg.Emitted > 0 {
				e.sactSpriteMsgUpdate(sp)
			}
			continue
		}
		// 拖动中的精灵最后画（sp_update_clipped 末尾）。
		if sp == st.DraggedSp {
			continue
		}
		e.sactSpriteUpdateOne(sp)
	}
}

// sactSpriteUpdateOne 调用精灵的 update 回调（对应 sp->update(sp)）。
func (e *Engine) sactSpriteUpdateOne(sp *sactSprite) {
	switch sp.UpdateCB {
	case sactSpriteUpdateCBDraw:
		e.sactSpriteDraw(sp)
	case sactSpriteUpdateCBWall:
		e.sactSpriteDrawWall(sp)
	case sactSpriteUpdateCBMsg:
		e.sactSpriteMsgUpdate(sp)
	case sactSpriteUpdateCBSel:
		e.sactSpriteSelUpdate(sp)
	}
}

// sactSpriteUpdateAll 对应 sp_update_all。
func (e *Engine) sactSpriteUpdateAll(syncScreen bool) {
	st := e.sactSpriteSystem()

	// 有登记移动的精灵：统一开始时间后启动移动。
	if st.MoveList != nil {
		st.MoveStartTime = int(e.nowMS)
		for _, sp := range st.MoveList {
			e.sactSpriteMoveSetup(sp)
		}
		st.MoveList = nil
	}

	// 更新区域 = 全屏。
	if e.AGS != nil && e.AGS.DIB != nil {
		st.UpdateRect = gfx.Rect{W: e.AGS.DIB.Width, H: e.AGS.DIB.Height}
	}
	e.sactSpriteUpdateEach()

	if syncScreen && e.AGS != nil {
		e.AGS.UpdateFull()
	}

	// 移动中的精灵全部结束再返回，保证动画同步。
	e.sactSpriteWait4MovingSp()
}

// sactSpriteUpdateClipped 对应 sp_update_clipped。
func (e *Engine) sactSpriteUpdateClipped() {
	if e.AGS == nil {
		return
	}
	st := e.sactSpriteSystem()
	e.sactSpriteGetUpdateArea()
	if st.UpdateRect.Empty() {
		return
	}
	e.sactSpriteUpdateEach()
	// 拖动中的精灵最后画，保证在最上层。
	if st.DraggedSp != nil {
		e.sactSpriteUpdateOne(st.DraggedSp)
	}
	e.AGS.UpdateArea(st.UpdateRect.X, st.UpdateRect.Y, st.UpdateRect.W, st.UpdateRect.H)
}

// sactSpriteUpdateMe 对应 sp_updateme：登记整个精灵区域。
func (e *Engine) sactSpriteUpdateMe(sp *sactSprite) {
	if sp == nil || sp.Width == 0 || sp.Height == 0 {
		return
	}
	st := e.sactSpriteSystem()
	st.UpdateArea = append(st.UpdateArea, gfx.Rect{X: sp.CurX, Y: sp.CurY, W: sp.Width, H: sp.Height})
}

// sactSpriteUpdateMePart 对应 sp_updateme_part：登记精灵内的局部区域。
func (e *Engine) sactSpriteUpdateMePart(sp *sactSprite, x, y, w, h int) {
	if sp == nil || w == 0 || h == 0 {
		return
	}
	st := e.sactSpriteSystem()
	st.UpdateArea = append(st.UpdateArea, gfx.Rect{X: sp.CurX + x, Y: sp.CurY + y, W: w, H: h})
}

// ---- sprite_anime.c ----

// sactSpriteAnimeSetup 对应 sp_anime_setup：sp_new 时初始化动画精灵。
func (e *Engine) sactSpriteAnimeSetup(sp *sactSprite) {
	n := 0
	sp.Anime.Interval = 500 // 默认 0.5 秒
	sp.Anime.StartTime = int(e.nowMS)
	sp.Anime.Tick = 0
	if sp.CG1 != nil {
		n++
	}
	if sp.CG2 != nil {
		n++
	}
	if sp.CG3 != nil {
		n++
	}
	sp.Anime.NPat = n

	e.sactSpriteAddTEventlistener(sp)
	sp.TEventCB = sactSpriteTEventCBAnime
	sp.RemoveCB = sactSpriteRemoveCBTevent
}

// sactSpriteAnimeTick 对应 eventCB_ANIM：到间隔就切下一帧。
func (e *Engine) sactSpriteAnimeTick(sp *sactSprite) int {
	now := int(e.nowMS)
	if now-sp.Anime.StartTime < sp.Anime.Interval {
		return 0
	}
	sp.Anime.StartTime = now
	// 上游直接对 npat 取模；npat=0（三张 CG 都没有）是 UB，这里显式跳过。
	if sp.Anime.NPat <= 0 {
		return 0
	}
	switch sp.Anime.Tick % uint32(sp.Anime.NPat) {
	case 0:
		sp.CurCG = sp.CG1
	case 1:
		sp.CurCG = sp.CG2
	case 2:
		sp.CurCG = sp.CG3
	}
	sp.Anime.Tick++
	e.sactSpriteUpdateMe(sp)
	return 1
}

// ---- sprite_eupdate.c ----

// sactSpriteCloneSurface 复制一块画布（像素 + alpha），供特效保存前后帧。
func (e *Engine) sactSpriteCloneSurface(s *gfx.Surface) *gfx.Surface {
	if s == nil {
		return nil
	}
	out := &gfx.Surface{Width: s.Width, Height: s.Height, Depth: s.Depth}
	out.Pix = append([]uint32(nil), s.Pix...)
	if s.Alpha != nil {
		out.Alpha = append([]byte(nil), s.Alpha...)
	}
	return out
}

// sactSpriteEffectUpdate 对应 sp_eupdate：带特效的整屏更新。
//
// 上游把特效渲染交给 effect.c。这里保留完整的计时/按键循环，逐帧用
// sactSpriteEffectFallback 合成；effect.c 的 39 种特效属于图形层，
// 未移植的特效按上游的兜底规则退化成交叉淡化。
func (e *Engine) sactSpriteEffectUpdate(typ, time, cancel int) {
	e.sactSpriteUpdateAll(false)
	if e.AGS == nil || e.AGS.DIB == nil {
		return
	}

	// 上游 effect_init(..., old=NULL, new=DIB)。交叉淡化需要“新帧”的稳定副本：
	// 特效期间画面不再变化，所以在这里各拷一份。
	oldFrame := e.sactSpriteCloneSurface(e.AGS.DIB)
	newFrame := e.sactSpriteCloneSurface(e.AGS.DIB)

	sttime := int(e.nowMS)
	edtime := sttime + time*10
	for curtime := int(e.nowMS); curtime < edtime; curtime = int(e.nowMS) {
		progress := float64(curtime-sttime) / float64(edtime-sttime)
		e.sactSpriteEffectFallback(oldFrame, newFrame, typ, progress)
		rest := 16 - (int(e.nowMS) - curtime)
		flags := keywaitNoncancelable
		if cancel != 0 {
			flags = keywaitCancelable
		}
		key := e.keyWait(rest, flags)
		if cancel != 0 && key != 0 {
			break
		}
	}
	// 收尾：画最终帧。
	e.sactSpriteEffectFallback(oldFrame, newFrame, typ, 1)
	e.AGS.UpdateFull()
}

// sact_effect 编号（effect.h），只列内建回退真正区分的几种。
const (
	sactEffectCrossfade = 1
	sactEffectFadeout   = 2
	sactEffectFadein    = 3
	sactEffectWhiteout  = 4
	sactEffectWhitein   = 5
)

// sactSpriteEffectFallback 是特效的兜底实现。
//
// 完整的 39 种特效在 effect.c；这里只实现淡入/淡出/白入/白出/交叉淡化，
// 其它类型退化成交叉淡化（上游对未知特效也是退化成 EFFECT_CROSSFADE 并警告）。
func (e *Engine) sactSpriteEffectFallback(oldFrame, newFrame *gfx.Surface, typ int, progress float64) {
	if oldFrame == nil || newFrame == nil {
		return
	}
	if progress < 0 {
		progress = 0
	}
	if progress > 1 {
		progress = 1
	}
	dst := e.AGS.DIB
	if dst == nil || dst.Width != newFrame.Width || dst.Height != newFrame.Height {
		return
	}

	// 每种特效的起点/终点：crossfade=旧→新，fadeout=新→黑，fadein=黑→新，
	// whiteout=新→白，whitein=白→新。
	var from, to *gfx.Surface
	switch typ {
	case sactEffectFadeout:
		from, to = newFrame, nil
	case sactEffectFadein:
		from, to = nil, newFrame
	case sactEffectWhiteout:
		from, to = newFrame, nil
	case sactEffectWhitein:
		from, to = nil, newFrame
	default:
		from, to = oldFrame, newFrame
	}
	white := typ == sactEffectWhiteout || typ == sactEffectWhitein

	// 8bpp 目标：混合后的 RGB 查最近调色板很贵，按颜色缓存结果。
	var palCache map[uint32]uint32
	if dst.Depth == 8 {
		palCache = make(map[uint32]uint32, 256)
	}

	for i := range dst.Pix {
		var r, g, b uint8
		if from == nil {
			r, g, b = 0, 0, 0
			if white {
				r, g, b = 255, 255, 255
			}
		} else {
			r, g, b = gfx.RGB(from.Pix[i], from.Depth, &e.AGS.Pal)
		}
		var tr, tg, tb uint8
		if to == nil {
			tr, tg, tb = 0, 0, 0
			if white {
				tr, tg, tb = 255, 255, 255
			}
		} else {
			tr, tg, tb = gfx.RGB(to.Pix[i], to.Depth, &e.AGS.Pal)
		}
		nr := uint8(float64(r) + (float64(tr)-float64(r))*progress)
		ng := uint8(float64(g) + (float64(tg)-float64(g))*progress)
		nb := uint8(float64(b) + (float64(tb)-float64(b))*progress)
		if dst.Depth == 8 {
			key := uint32(nr)<<16 | uint32(ng)<<8 | uint32(nb)
			idx, ok := palCache[key]
			if !ok {
				idx = e.sactSpriteNearestPalette(nr, ng, nb)
				palCache[key] = idx
			}
			dst.Pix[i] = idx
		} else {
			e.sactSpriteWritePixel(dst, i, nr, ng, nb)
		}
	}
}

// sactSpriteEffectAMap 对应 sp_eupdate_amap 的特效部分：用 α 掩码逐步显示新画面。
//
// 上游用一张旧画面纹理 + 新画面 + 掩码做合成。本移植只有一个 DIB，旧画面在
// sactSpriteUpdateAll 之后已经不存在，所以按掩码做“从黑场浮现”的近似：
// 每个像素的不透明度 = 掩码值 × 进度，再与黑场混合。
// 掩码是 8bpp 调色板 CG 时直接取像素值，其它深度取亮度；
// 掩码覆盖不到的屏幕区域按全不透明处理。
func (e *Engine) sactSpriteEffectAMap(mask *gfx.CG, time, cancel int) {
	if e.AGS == nil || e.AGS.DIB == nil {
		return
	}
	dst := e.AGS.DIB
	newFrame := e.sactSpriteCloneSurface(dst)

	mw, mh := 0, 0
	if mask != nil {
		mw, mh = mask.Width, mask.Height
	}
	maskValue := func(x, y int) int {
		if mask == nil || x < 0 || y < 0 || x >= mw || y >= mh {
			return 255
		}
		i := y*mw + x
		switch mask.Depth {
		case 8:
			if i < len(mask.Pic) {
				return int(mask.Pic[i])
			}
		case 16:
			if i*2+1 < len(mask.Pic) {
				v := uint16(mask.Pic[i*2]) | uint16(mask.Pic[i*2+1])<<8
				r := int((v>>11)&0x1f) << 3
				g := int((v>>5)&0x3f) << 2
				b := int(v&0x1f) << 3
				return (r*30 + g*59 + b*11) / 100
			}
		default:
			if i*3+2 < len(mask.Pic) {
				r := int(mask.Pic[i*3+2])
				g := int(mask.Pic[i*3+1])
				b := int(mask.Pic[i*3])
				return (r*30 + g*59 + b*11) / 100
			}
		}
		return 0
	}

	// 8bpp 下按 (源像素, alpha) 缓存调色板查找结果；缓存跨帧有效。
	palCache := map[uint32]uint32{}
	apply := func(progress float64) {
		if progress < 0 {
			progress = 0
		}
		if progress > 1 {
			progress = 1
		}
		for y := 0; y < dst.Height; y++ {
			row := y * dst.Width
			for x := 0; x < dst.Width; x++ {
				i := row + x
				alpha := float64(maskValue(x, y)) * progress / 255
				if alpha <= 0 {
					dst.Pix[i] = 0
					continue
				}
				sr, sg, sb := gfx.RGB(newFrame.Pix[i], newFrame.Depth, &e.AGS.Pal)
				nr := uint8(float64(sr) * alpha)
				ng := uint8(float64(sg) * alpha)
				nb := uint8(float64(sb) * alpha)
				if dst.Depth == 8 {
					key := newFrame.Pix[i]<<8 | uint32(alpha*255)
					idx, ok := palCache[key]
					if !ok {
						idx = e.sactSpriteNearestPalette(nr, ng, nb)
						palCache[key] = idx
					}
					dst.Pix[i] = idx
				} else {
					e.sactSpriteWritePixel(dst, i, nr, ng, nb)
				}
			}
		}
	}

	sttime := int(e.nowMS)
	edtime := sttime + time*10
	for curtime := int(e.nowMS); curtime < edtime; curtime = int(e.nowMS) {
		apply(float64(curtime-sttime) / float64(edtime-sttime))
		rest := 16 - (int(e.nowMS) - curtime)
		flags := keywaitNoncancelable
		if cancel != 0 {
			flags = keywaitCancelable
		}
		key := e.keyWait(rest, flags)
		if cancel != 0 && key != 0 {
			break
		}
	}
	apply(1)
	e.AGS.UpdateFull()
}
