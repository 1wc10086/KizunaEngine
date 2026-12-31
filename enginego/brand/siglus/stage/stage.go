// SPDX-License-Identifier: MPL-2.0

// Package stage owns Siglus picture objects, their resources and frame
// projection. The script VM supplies element chains, while the player
// receives geometry and texture bytes through the shared C API.
package stage

import (
	"image"
	"strconv"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

const (
	back = iota
	front
	next
	stageCount
)

const maxObjects = 1024

type objectList struct {
	objects []*object
	strict  bool
}

type Runtime struct {
	screenBakes map[screenBakeKey]*picture
	screenBakeBytes int
	systemOverlay      []sprite
	systemOverlayItems []SystemOverlayItem
	// mwndTextHook 非空时，MWND 的文本类调用（PRINT/NL/RUBY/SEL/KOE/
	// WAIT_MSG 等）整条转交会话层处理（见 session/mwnd_text.go）。
	// 舞台只管窗口几何与对象树，文本真值归会话，避免两份来源。
	// 坐标随回调带上：显式 EXCALL 独立舞台的窗口与主窗同名下标要能区分。
	mwndTextHook func(stageIdx, idx int32, op int32, args []vm.Value)
	// mwndHook 在窗口开/关/清空等生命周期命令后通知会话（管理显示状态、
	// 等待动画时长与焦点）。文本类命令仍走 mwndTextHook。
	mwndHook func(MwndEvent)

	// groupSelHook 在 GROUP.SEL/SEL_CANCEL 执行时由舞台回调会话：
	// 原版该命令阻塞 VM 直到按钮决定/取消（wait_key），舞台无等待通道，
	// 由会话进入内部等待并轮询 GroupDecided 后唤醒（见 session/groupwait.go）。
	// 不回调时 SEL 只置标志立即返回——脚本随后的 GET_DECIDED_NO 轮询
	// 会在单次 proc 内死循环（KMMC 标题的真实故障形态）。
	groupSelHook  func(stageIdx, idx int32, retForm int64)
	stageWaitHook StageWaitHook

	// frameActionHook 处理 OBJECT[n].FRAME_ACTION(_CH) 链（会话注册机持有
	// 状态与回调，舞台只做链形定位）。未注册时这些 op 走既有默认推 0。
	frameActionHook func(loc FrameActionLocator, faOp int32, subTail []int32, args []vm.Value, meta vm.CallMeta) (vm.Value, bool)
	// sceneNameHook 在 SET_BUTTON_CALL 时读当前场景名填进按钮的 decidedScn
	// （Rust 在该命令处快照 current_scene_name）。舞台层不知道场景名，由
	// session 注册；未注册时为空串（按钮回调只在本场景解析）。
	sceneNameHook func() string
	// buttonActions 提供普通 OBJECT 按钮的 BUTTON.ACTION 5 状态模板
	// （见 button_visual.go）。由 session 在装载 Gameexe 表后注册。
	buttonActions ButtonActionTable
	pictureSeen   func(string)
	// pushedObj 是当前被按下的按钮对象（PressButton→ReleaseButton 周期）。
	buttonFocus *object
	pushedObj   *object
	pushedStage int32
	pushedIdx   int32
	// mwndBtnOff 是 SYSCOM.SET_MWND_BTN_DISABLE 的禁用表（模板按钮下标）；
	// mwndBtnOffAll 是无参调用的全禁用标志。
	mwndBtnOff    map[int32]bool
	mwndBtnOffAll bool
	mwndHidden    bool

	// store 由指针持有：EXCALL 独立舞台与主舞台共用同一个图片/纹理仓库与
	// nextID 分配器（见 NewWithStore），否则两个舞台会分配出相同的纹理 ID，
	// 宿主按 ID 缓存的图像会错位。
	store *pictureStore
	// allObjectsUsable 对应 Rust C_elm_excall 的 use_ini=false：EXCALL 的
	// 对象槽不继承 #OBJECT.*.USE，全部可用（见 ensure_stage_form_initialized）。
	allObjectsUsable bool
	// excallFormID 是 EXCALL[1] 私有舞台形态的链头码（ELM_GLOBAL_STAGE^0x4000，
	// 见 Rust EXCALL_LOCAL_NS_XOR）。主舞台与 EXCALL 舞台都认识它，Dispatch
	// 据此把本地链路由到“当前这个形态”的对象表（见 target）。
	excallFormID int32
	// toneCurve 是 TONECURVE_FILE 整表（启动时装载一次，全程只读）；派生图
	// 缓存在 bakeCache（LRU 顺序在 bakeOrder），见 bake.go。
	toneCurve *format.ToneCurve
	bakeCache map[bakeKey]*picture
	bakeOrder []bakeKey
	// MWND/WAKU 模板表（Gameexe 解析一次，见 waku.go）。
	mwndTemplates []mwndTemplate
	wakuTemplates []wakuTemplate
	mwndFilterConfig uint32
	mwndFilterConfigSet bool
	mwndIcons []mwndIconTemplate
	mwndIcon mwndIconState

	// mwndRender 是 MWND 渲染模板的排序默认值（Rust MwndRenderTemplate 的
	// 排序子集：order 与 waku/face/filter/shadow/fuchi/moji layer rep，见 render.go）。
	mwndRender mwndRenderConfig
	// textOrdinal 把对象映射到它在最近一次 FRONT flatten 里的首个 sprite
	// 下标；textOrdinalDrawn 记录该组是否真的产出过 sprite。CollectTextNodes
	// 用它们给文字节点标 DFS 序号（见 render.go flatten）。
	textOrdinal      map[*object]int32
	textOrdinalDrawn map[*object]bool

	ganClock     ganClocks
	emoteModel   emoteModelCache
	emoteKey     *uint32
	emoteKeyRead bool
	hasEmote     bool
	emoteWait    func(func() bool, bool, bool)
	// emoteMouthHook 裁决 face_talk 喂入（见 emote.go refreshEmote）。
	emoteMouthHook func(voiceNo, mouth int32) (float64, bool)
	lists          [stageCount]objectList
	// 按 stage 分列的 MWND/BTNSELITEM/OBJBTNGROUP/QUAKE 列表（懒增长）。
	mwnds    [stageCount]mwndList
	btnsels  [stageCount][]*btnselItem
	groups   [stageCount][]*groupState
	quakes   [stageCount][]*quakeState
	worlds   [stageCount][]*worldState
	worldCnt int
	// fog is the Rust FogGlobalState mirror used by the sprite/mesh fog path
	// (GLOBAL.__FOG_*; see fog.go). The session pushes it every frame.
	fog fogGlobalState
	// Stage events share GAN's time-stop gate, but REAL events do not
	// accelerate with game time while skipping.
	worldClock, worldRealClock int64
	// 舞台自有效果（STAGE.EFFECT）与 session 下发的帧效果（见 effect.go）。
	stageEffects [stageCount][]*stageEffectState
	frameFx      FrameEffects
	fxRev        uint64
	projectedFx  uint64
	// stageFxCache/stageQuakeCache 是 project 时从舞台自有状态转出的参数帧
	// （逐对象转换太浪费；效果事件每帧推进，靠 fxRev/修订号双键失效）。
	stageFxCache    [stageCount][]EffectParam
	stageQuakeCache [stageCount][]QuakeParam
	// 遮罩绑定（session 下发，见 mask.go）。
	maskSpecs    []MaskSpec
	maskBindings map[int32]maskBinding
	maskCache    map[string]*picture
	// captureForObjectPic 是 CAPTURE_FOR_OBJECT 抓到的图（CREATE_CAPTURE 用）。
	captureForObjectPic *picture
	// 对象影片序列号与等待/结束钩子（见 movieobj.go）。序列号在共用 store 里
	// （pictureStore.movieSerial），主舞台与 EXCALL 舞台共享。
	movieClock      int64
	movieWaitHook   func(stageIdx, objIdx int32, serial uint32, keySkip, returns bool)
	movieFinishHook func(serial uint32)
	// 网格资源缓存（见 meshobj.go）：解析路径为键，场景重启保留（与图缓存一致）。
	meshCache    map[string]*format.MeshAsset
	meshTexCache map[string]*picture
	meshClock    int64
	meshDepth    []float32
	config       *format.GameexeConfig
	objectUse    [maxObjects]int8
	bounds       image.Rectangle
	cursor       mouseCursor

	revision                            uint64
	projected                           uint64
	wipeFrames                          uint64
	listGeometry                        uint64
	listCaps                            core.DrawListCapabilities
	ops, previous                       []sprite
	renderTree                          stageRenderTree
	under, over, frontTarget, oldTarget []sprite
	wipe                                wipeState
	scratch                             []byte
	// EXCALL 联合投影（见 render.go projectJoint）：主舞台与 EXCALL 舞台按
	// 全局 sorter 交织成同一棵树。joint* 是它的投影缓存与清单缓存。
	jointProj      renderProjection
	jointPrev      []sprite
	jointFlat      []sprite
	jointRev       uint64
	jointFx        uint64
	jointExcallRev uint64
	jointExcallFx  uint64
	jointOrder     uint64
	jointValid     bool
	jointList      core.DrawList
	jointListCaps  core.DrawListCapabilities
	jointListGeom  uint64
	jointListValid bool
	wipeFront      []byte
	wipeDepth      []float32
	hasWeather     bool
	list           core.DrawList
	textures       map[uint32]*picture
	bitmapRevision uint64
	lastWasList    bool
}

func New(width, height int, gameDir string, roots []string, config *format.GameexeConfig) *Runtime {
	return NewWithStore(&pictureStore{gameDir: gameDir, roots: roots}, width, height, gameDir, config)
}

// NewWithStore 建一个与既有 Runtime 共用图片仓库的独立的舞台形态。
// EXCALL[1] 在原版里有自己的 C_elm_stage_list（对象槽、MWND、分组、效果
// 各自独立），Go 侧用第二个 Runtime 承载，但与主舞台共用 store：
//   - nextID 共享 → 两个舞台的纹理 ID 不会撞车；
//   - 资源/album 缓存共享 → EXCALL 场景引用同一批 G00 时不再各解一份；
//   - config/bounds 由调用方传入，保证模板表与画布一致。
//
// allObjectsUsable 置真对应 C_elm_excall 的 use_ini=false（对象槽全可用）。
func NewWithStore(ps *pictureStore, width, height int, gameDir string, config *format.GameexeConfig) *Runtime {
	if ps == nil {
		ps = &pictureStore{}
	}
	r := &Runtime{
		store:        ps,
		config:       config,
		bounds:       image.Rect(0, 0, width, height),
		revision:     1,
		textures:     make(map[uint32]*picture),
		excallFormID: int32(vm.ELM_GLOBAL_STAGE) ^ 0x4000,
		fog:          fogGlobalState{color: DefaultFogColor},
	}
	r.toneCurve = loadToneCurve(gameDir, config)
	r.mwndTemplates = parseMwndTemplates(config)
	r.wakuTemplates = parseWakuTemplates(config)
	r.mwndIcons = parseMwndIcons(config)
	r.mwndRender = parseMwndRenderConfig(config)
	count := 256
	if config != nil {
		count = min(maxObjects, max(0, config.GetInt("OBJECT.CNT", count)))
	}
	for i := range r.lists {
		r.lists[i].objects = make([]*object, count)
	}
	worldCnt := 1
	if config != nil {
		worldCnt = min(256, max(0, config.GetInt("WORLD.CNT", worldCnt)))
	}
	r.worldCnt = worldCnt
	for i := range r.worlds {
		r.ensureWorldList(i, worldCnt)
	}
	return r
}

// EnsureGameexeLists 按 Gameexe 计数预铺 GROUP/MWND/EFFECT/QUAKE 列表
// （Rust ensure_stage_form_initialized_from_gameexe）。主舞台靠懒增长也够用，
// 但 EXCALL 场景脚本会直接读这些表的尺寸/下标，ALLOC 时一次性铺好更贴近原版。
func (r *Runtime) EnsureGameexeLists() {
	if r == nil {
		return
	}
	groupCnt := 4
	effectCnt := 4
	quakeCnt := 16
	if r.config != nil {
		if v, ok := r.config.GetI64("OBJBTNGROUP.CNT"); ok && v > 0 {
			groupCnt = int(min(v, 256))
		} else if v, ok := r.config.GetI64("BUTTON.GROUP.CNT"); ok && v > 0 {
			groupCnt = int(min(v, 256))
		}
		if v, ok := r.config.GetI64("EFFECT.CNT"); ok && v > 0 {
			effectCnt = int(min(v, 256))
		}
		if v, ok := r.config.GetI64("QUAKE.CNT"); ok && v > 0 {
			quakeCnt = int(min(v, 256))
		}
	}
	mwndCnt := len(r.mwndTemplates)
	for st := range r.lists {
		for len(r.groups[st]) < groupCnt {
			// 分组预铺必须是可用的空状态（Rust resize_with(GroupState::default)）：
			// 预铺 nil 会让 ensureGroup 返回空指针，组 INIT/START/GET_DECIDED_NO
			// 解引用即停摆（EXCALL 存读档屏组2）。
			r.groups[st] = append(r.groups[st], newGroupState())
		}
		for len(r.mwnds[st].items) < mwndCnt {
			r.mwnds[st].items = append(r.mwnds[st].items, nil)
		}
		r.ensureStageEffects(st, effectCnt)
		for i := 0; i < quakeCnt; i++ {
			r.ensureQuake(st, i)
		}
	}
}

// ExcallOrder 返回 EXCALL 顶层 OBJECT 的 sorter 偏移（Gameexe EXCALL.ORDER，
// 缺省 20000；见 Rust INIDEF_EXCALL_ORDER / configured_excall_order）。
// 只加在顶层 OBJECT 上，MWND/BTNSEL 不加（见 render.go projectJoint）。
func (r *Runtime) ExcallOrder() int32 {
	if r.config != nil {
		for _, key := range []string{"#EXCALL.ORDER", "EXCALL.ORDER"} {
			if v, ok := r.config.GetI64(key); ok {
				if v > 2147483647 {
					return 2147483647
				}
				if v < -2147483648 {
					return -2147483648
				}
				return int32(v)
			}
		}
	}
	return 20000
}

// NewExcallStage 建 EXCALL[1] 的独立舞台形态：与主舞台共用 store（纹理 ID
// 与资源缓存），但对象/MWND/分组/效果/抖动各自独立，且对象槽全可用
// （C_elm_excall 的 use_ini=false）。
func (r *Runtime) NewExcallStage() *Runtime {
	if r == nil {
		return nil
	}
	e := NewWithStore(r.store, r.bounds.Dx(), r.bounds.Dy(), r.store.gameDir, r.config)
	e.allObjectsUsable = true
	return e
}

// SetGroupSelHook 注册 GROUP.SEL 的会话回调（会话创建舞台后调用一次）。
func (r *Runtime) SetGroupSelHook(hook func(stageIdx, idx int32, retForm int64)) {
	if r != nil {
		r.groupSelHook = hook
	}
}

// Revision 返回当前舞台修订号（session 悬停刷新变化检测用）。
func (r *Runtime) Revision() uint64 { return r.revision }

// SetMwndBtnDisabled 按模板按钮下标启停命中（SYSCOM.SET_MWND_BTN_*）。
func (r *Runtime) SetMwndBtnDisabled(idx int32, disabled bool) {
	if r.mwndBtnOff == nil {
		r.mwndBtnOff = make(map[int32]bool)
	}
	if r.mwndBtnOff[idx] != disabled {
		r.mwndBtnOff[idx] = disabled
		r.revision++
	}
}

// SetMwndBtnDisableAll 切换全部 MWND 按钮禁用。
func (r *Runtime) SetMwndBtnDisableAll(disabled bool) {
	if r.mwndBtnOffAll != disabled {
		r.mwndBtnOffAll = disabled
		r.revision++
	}
}

// SetMwndHidden suppresses the entire window tree, including hit testing,
// while preserving its open state, contents and embedded objects.
func (r *Runtime) SetMwndHidden(hidden bool) {
	if r.mwndHidden == hidden {
		return
	}
	r.mwndHidden = hidden
	r.CancelButtonPress()
	r.revision++
}

// FrameActionLocator 是 OBJECT.FRAME_ACTION 链的定位结果（供会话建注册表）。
type FrameActionLocator struct {
	Stage     int32
	Kind      int32 // 0=STAGE.OBJECT 1=MWND 内嵌 2=BTNSELITEM 内嵌
	Idx       int32 // OBJECT 索引 / MWND 索引 / BTNSELITEM 索引
	Selector  int32 // MWND 时 BUTTON/FACE/OBJECT 码
	ObjIdx    int32 // MWND/BTNSELITEM 内嵌对象索引（Kind=0 时同 Idx）
	ChildPath []int32
	// ObjectChain 是 FA 码之前的完整链前缀，FrameChain 含 FA 码本身。
	ObjectChain []int32
	FrameChain  []int32
}

// SetFrameActionHook 注册对象帧动作链处理器（会话创建舞台后调用一次）。
func (r *Runtime) SetFrameActionHook(hook func(loc FrameActionLocator, faOp int32, subTail []int32, args []vm.Value, meta vm.CallMeta) (vm.Value, bool)) {
	if r != nil {
		r.frameActionHook = hook
	}
}

// tryFrameActionHook 扫描链尾定位 FRAME_ACTION(_CH) 并转交钩子。
// 链形（与 Rust parse_frame_action_object_locator 一致）：
//
//	OBJECT[ARRAY,n] (CHILD[ARRAY,c])* FA ...
//	MWND[ARRAY,w] BUTTON|FACE|OBJECT[ARRAY,m] (CHILD...)* FA ...
//	BTNSELITEM[ARRAY,w] OBJECT[ARRAY,m] (CHILD...)* FA ...
func (r *Runtime) tryFrameActionHook(t stageTarget, chain []int32, meta vm.CallMeta, args []vm.Value) (vm.Value, bool, bool) {
	if r.frameActionHook == nil {
		return vm.Value{}, false, false
	}
	loc, tail, ok := locateStageObject(t, chain)
	if !ok || len(tail) == 0 {
		return vm.Value{}, false, false
	}
	faOp := tail[0]
	if faOp != vm.ELM_OBJECT_FRAME_ACTION && faOp != vm.ELM_OBJECT_FRAME_ACTION_CH {
		return vm.Value{}, false, false
	}
	loc.FrameChain = append(append([]int32(nil), loc.ObjectChain...), faOp)
	v, handled := r.frameActionHook(loc, faOp, tail[1:], args, meta)
	return v, handled, true
}

// LocateObject recognizes the same stage paths for property events and frame
// actions. In particular a MWND button index is local to its window.
func (r *Runtime) LocateObject(chain []int32) (FrameActionLocator, []int32, bool) {
	t, ok := r.target(chain)
	if !ok || t.stage < 0 || t.stage >= stageCount {
		return FrameActionLocator{}, nil, false
	}
	return locateStageObject(t, chain)
}

func locateStageObject(t stageTarget, chain []int32) (FrameActionLocator, []int32, bool) {
	tail := t.tail
	if len(tail) < 3 || tail[1] != vm.ElmArray {
		return FrameActionLocator{}, nil, false
	}
	loc := FrameActionLocator{Stage: t.stage, Idx: tail[2], ObjIdx: tail[2]}
	pos := 3
	switch tail[0] {
	case vm.ELM_STAGE_OBJECT:
	case vm.ELM_STAGE_MWND:
		loc.Kind = 1
		if len(tail) < 6 || tail[3] != vm.ELM_MWND_BUTTON && tail[3] != vm.ELM_MWND_FACE && tail[3] != vm.ELM_MWND_OBJECT {
			return FrameActionLocator{}, nil, false
		}
	case vm.ELM_STAGE_BTNSELITEM:
		loc.Kind = 2
		if len(tail) < 6 || tail[3] != vm.ELM_BTNSELITEM_OBJECT {
			return FrameActionLocator{}, nil, false
		}
	default:
		return FrameActionLocator{}, nil, false
	}
	if loc.Kind != 0 {
		if tail[4] != vm.ElmArray {
			return FrameActionLocator{}, nil, false
		}
		loc.Selector, loc.ObjIdx = tail[3], tail[5]
		pos = 6
	}
	for pos+1 < len(tail) && tail[pos] == vm.ELM_OBJECT_CHILD && tail[pos+1] == vm.ElmArray {
		if pos+2 >= len(tail) {
			return FrameActionLocator{}, nil, false
		}
		loc.ChildPath = append(loc.ChildPath, tail[pos+2])
		pos += 3
	}
	base := len(chain) - len(tail)
	loc.ObjectChain = append([]int32(nil), chain[:base+pos]...)
	return loc, tail[pos:], true
}

// SetSceneNameHook 注册当前场景名提供者（会话创建舞台后调用一次）。
func (r *Runtime) SetSceneNameHook(hook func() string) {
	if r != nil {
		r.sceneNameHook = hook
	}
}

// SetMwndTextHook 注册 MWND 文本类调用的会话回调（会话创建舞台后调用一次）。
// stageIdx/idx 是本次命令所在窗的坐标（EXCALL 独立舞台也走同一回调，由会话
// 注册闭包区分 runtime）。
func (r *Runtime) SetMwndTextHook(hook func(stageIdx, idx int32, op int32, args []vm.Value)) {
	if r != nil {
		r.mwndTextHook = hook
	}
}

// SetMwndHook 注册 MWND 开/关/清空生命周期的会话回调。
func (r *Runtime) SetMwndHook(hook func(MwndEvent)) {
	if r != nil {
		r.mwndHook = hook
	}
}

// Reset 清空全部舞台对象与窗口状态，供场景重启/返回标题调用（对应 Rust
// reset_for_scene_restart 的舞台部分）。
//
// 保留底层的图片存储与纹理 ID 分配器：已分配的纹理 ID 不能复用，否则
// Flutter 侧按 ID 缓存的图像会和新图错位。对象列表长度保持 OBJECT.CNT
// 定长，仅清引用。
func (r *Runtime) Reset() {
	if r == nil {
		return
	}
	for i := range r.lists {
		r.lists[i].strict = false
		for j := range r.lists[i].objects {
			r.lists[i].objects[j] = nil
		}
		r.mwnds[i] = mwndList{}
		r.btnsels[i] = nil
		r.groups[i] = nil
		r.quakes[i] = nil
		r.worlds[i] = nil
		r.ensureWorldList(i, r.worldCnt)
		r.stageEffects[i] = nil
	}
	r.buttonFocus, r.pushedObj = nil, nil
	r.systemOverlay, r.systemOverlayItems = nil, nil
	r.hasWeather = false
	r.worldClock, r.worldRealClock = r.ganClock.game, r.ganClock.real
	// 网格资产/纹理缓存跨场景保留（同图缓存）；只重置推进时钟。
	r.meshClock = r.ganClock.game
	r.wipe = wipeState{}
	r.scratch, r.wipeFront, r.wipeDepth = nil, nil, nil
	// 派生色调图随场景一起释放（原图缓存保留，重新上色只是一次全图拷贝）。
	clear(r.bakeCache)
	clear(r.screenBakes)
	r.screenBakeBytes = 0
	r.bakeOrder = r.bakeOrder[:0]
	r.hasEmote, r.emoteModel = false, emoteModelCache{}
	r.ops, r.previous = r.ops[:0], r.previous[:0]
	r.under, r.over, r.frontTarget, r.oldTarget = r.under[:0], r.over[:0], r.frontTarget[:0], r.oldTarget[:0]
	r.list = core.DrawList{}
	r.lastWasList = false
	r.projected = 0
	r.revision++
}

type stageTarget struct {
	stage int32
	tail  []int32
}

// Split the concrete aliases before interpreting the array index. In
// FRONT.OBJECT[n], n names an object. In STAGE[s], the first index names
// a stage even when it numerically equals an object opcode.
func (r *Runtime) target(chain []int32) (stageTarget, bool) {
	if len(chain) == 0 {
		return stageTarget{}, false
	}
	var stage int32
	switch chain[0] {
	case vm.ELM_GLOBAL_BACK:
		stage = back
	case vm.ELM_GLOBAL_FRONT:
		stage = front
	case vm.ELM_GLOBAL_NEXT:
		stage = next
	case vm.ELM_GLOBAL_STAGE, vm.FM_STAGELIST, r.excallFormID:
		if len(chain) == 1 {
			return stageTarget{stage: -1}, true
		}
		if len(chain) < 3 || chain[1] != vm.ElmArray {
			return stageTarget{}, false
		}
		return stageTarget{stage: chain[2], tail: chain[3:]}, true
	default:
		return stageTarget{}, false
	}
	return stageTarget{stage: stage, tail: chain[1:]}, true
}

// Dispatch resolves the STAGE and OBJECT element chains without allocating a
// second chain for the common BACK/FRONT/NEXT aliases.
func (r *Runtime) Dispatch(chain []int32, meta vm.CallMeta, args []vm.Value) (vm.Value, bool) {
	t, ok := r.target(chain)
	if !ok {
		return vm.Value{}, false
	}
	tail := t.tail
	if t.stage < 0 || t.stage >= stageCount {
		if len(tail) == 0 && t.stage == -1 {
			return vm.IntValue(stageCount), true
		}
		return vm.Value{}, false
	}
	list := &r.lists[t.stage]
	switch len(tail) {
	case 0:
		if meta.RetForm == int64(vm.FM_STAGE) {
			return reference(chain), true
		}
	case 1:
		switch tail[0] {
		case vm.ELM_STAGE_CREATE_OBJECT:
			r.resize(list, intArg(args, 0))
			return vm.IntValue(0), true
		case vm.ELM_STAGE_CREATE_MWND:
			r.resizeMwnds(int(t.stage), intArg(args, 0))
			return vm.IntValue(0), true
		case vm.ELM_STAGE_OBJECT:
			if meta.RetForm == int64(vm.FM_OBJECTLIST) {
				return reference(chain), true
			}
		case vm.ELM_STAGE_MWND:
			if meta.RetForm == int64(vm.FM_MWNDLIST) {
				return reference(chain), true
			}
		case vm.ELM_STAGE_BTNSELITEM:
			if meta.RetForm == int64(vm.FM_BTNSELITEMLIST) {
				return reference(chain), true
			}
		case vm.ELM_STAGE_OBJBTNGROUP:
			if meta.RetForm == int64(vm.FM_GROUPLIST) {
				return reference(chain), true
			}
		case vm.ELM_STAGE_QUAKE:
			if meta.RetForm == int64(vm.FM_QUAKELIST) {
				return reference(chain), true
			}
		case vm.ELM_STAGE_WORLD:
			if meta.RetForm == int64(vm.FM_WORLDLIST) {
				return reference(chain), true
			}
		case vm.ELM_STAGE_EFFECT:
			if meta.RetForm == int64(vm.FM_EFFECTLIST) {
				return reference(chain), true
			}
		}
	case 2:
		switch tail[0] {
		case vm.ELM_STAGE_OBJECT:
			switch tail[1] {
			case vm.ELM_OBJECTLIST_GET_SIZE:
				return vm.IntValue(int64(len(list.objects))), true
			case vm.ELM_OBJECTLIST_RESIZE:
				r.resize(list, intArg(args, 0))
				return vm.IntValue(0), true
			}
		case vm.ELM_STAGE_MWND:
			return r.dispatchMwndList(int(t.stage), tail[1])
		case vm.ELM_STAGE_BTNSELITEM:
			return r.dispatchBtnselList(int(t.stage), tail[1], args)
		case vm.ELM_STAGE_OBJBTNGROUP:
			return r.dispatchGroupList(int(t.stage), tail[1], args)
		case vm.ELM_STAGE_WORLD:
			return r.dispatchWorldList(t.stage, tail[1], meta, args)
		case vm.ELM_STAGE_EFFECT:
			return r.dispatchStageEffectList(int(t.stage), tail[1], args)
		}
	default:
		if v, handled, _ := r.tryFrameActionHook(t, chain, meta, args); handled {
			return v, true
		}
		if tail[1] != vm.ElmArray {
			break
		}
		idx := tail[2]
		switch tail[0] {
		case vm.ELM_STAGE_OBJECT:
			if len(tail) == 3 {
				if meta.RetForm == int64(vm.FM_OBJECT) {
					return reference(chain), true
				}
				break
			}
			if len(tail) == 4 {
				return r.dispatchObject(list, t.stage, idx, tail[3], meta.AlID, meta.RetForm, args)
			}
			if tail[3] == vm.ELM_OBJECT_CHILD {
				o, def, done := r.ensureRootObject(list, idx, meta.RetForm)
				if done {
					return def, true
				}
				v, handled, _ := r.dispatchObjectChild(o, t.stage, idx, tail[4:], chain, meta.AlID, meta.RetForm, args)
				return v, handled
			}
		case vm.ELM_STAGE_MWND:
			if len(tail) == 3 {
				if meta.RetForm == int64(vm.FM_MWND) {
					return reference(chain), true
				}
				break
			}
			return r.dispatchMwndItem(t.stage, idx, tail[3], tail[4:], chain, meta.AlID, meta.RetForm, args)
		case vm.ELM_STAGE_BTNSELITEM:
			if len(tail) == 3 {
				if meta.RetForm == int64(vm.FM_BTNSELITEM) {
					return reference(chain), true
				}
				break
			}
			return r.dispatchBtnselItem(t.stage, idx, tail[3], tail[4:], chain, meta.AlID, meta.RetForm, args)
		case vm.ELM_STAGE_OBJBTNGROUP:
			if len(tail) == 3 {
				if meta.RetForm == int64(vm.FM_GROUP) {
					return reference(chain), true
				}
				break
			}
			if len(tail) == 4 {
				return r.dispatchGroupItem(t.stage, idx, tail[3], meta.AlID, meta.RetForm, args)
			}
		case vm.ELM_STAGE_QUAKE:
			if len(tail) == 3 {
				if meta.RetForm == int64(vm.FM_QUAKE) {
					return reference(chain), true
				}
				break
			}
			if len(tail) == 4 {
				return r.dispatchQuakeItem(t.stage, idx, tail[3], meta.RetForm, args)
			}
		case vm.ELM_STAGE_WORLD:
			if len(tail) == 3 {
				if meta.RetForm == int64(vm.FM_WORLD) {
					return reference(chain), true
				}
				break
			}
			return r.dispatchWorldItem(t.stage, idx, tail[3], tail[4:], meta, args)
		case vm.ELM_STAGE_EFFECT:
			if len(tail) == 3 {
				if meta.RetForm == int64(vm.FM_EFFECT) {
					return reference(chain), true
				}
				break
			}
			return r.dispatchStageEffectItem(t.stage, idx, tail[3], tail[4:], meta, args)
		}
	}
	return vm.Value{}, false
}

func reference(chain []int32) vm.Value {
	return vm.ElementValue(append([]int32(nil), chain...))
}

func (r *Runtime) resize(list *objectList, count int32) {
	list.strict = true
	n := int(min(maxObjects, max(0, count)))
	r.grow(list, n)
	clear(list.objects[n:])
	list.objects = list.objects[:n]
	r.revision++
}

func (r *Runtime) grow(list *objectList, n int) {
	if missing := n - len(list.objects); missing > 0 {
		list.objects = append(list.objects, make([]*object, missing)...)
	}
}

func (r *Runtime) enabled(index int) bool {
	if r.allObjectsUsable {
		return true
	}
	if r.config == nil {
		return true
	}
	// Gameexe is immutable. Cache the answer by object slot because a wipe
	// checks the entire stage, even when only a handful of slots are used.
	if index < 0 || index >= len(r.objectUse) {
		return false
	}
	if r.objectUse[index] == 0 {
		r.objectUse[index] = 1
		raw, ok := r.config.GetIndexedFieldUnquoted("OBJECT", index, "USE")
		if n, err := strconv.ParseInt(raw, 10, 64); ok && err == nil && n == 0 {
			r.objectUse[index] = -1
		}
	}
	return r.objectUse[index] > 0
}

func intArg(args []vm.Value, pos int) int32 {
	if pos < len(args) {
		if value, ok := args[pos].AsI64(); ok {
			return int32(value)
		}
	}
	return 0
}

func stringArg(args []vm.Value, pos int) (string, bool) {
	if pos < len(args) {
		return args[pos].AsStr()
	}
	return "", false
}
