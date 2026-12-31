package stage

import (
	"fmt"
	"time"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/vm"
)

// Snapshot is the picture portion of a Kizuna save slot. Store script values
// and resource names so changing texture IDs or evicting the album cache
// cannot make a valid slot unreadable.
//
// 兼容约定：新增字段一律追加（gob 按字段名解码，旧存档缺失字段读为零值），
// 不删除/不重命名既有字段。新增的 Mwnds/Btnsels/Groups/Quakes 为 nil 时
// 等价于空列表（旧存档恢复后各列表按需重建）。
type Snapshot struct {
	Lists        [stageCount]PictureListSnapshot
	Wipe         *WipeSnapshot
	Mwnds        [stageCount]MwndListSnapshot
	Btnsels      [stageCount]BtnselListSnapshot
	Groups       [stageCount]GroupListSnapshot
	Quakes       [stageCount]QuakeListSnapshot
	Worlds       [stageCount]WorldListSnapshot
	StageEffects [stageCount]StageEffectListSnapshot
}

type IntEventSnapshot struct {
	DefValue                        int32
	Value, CurTime, EndTime         int32
	DelayTime, StartValue, CurValue int32
	EndValue, LoopType, SpeedType   int32
	RealFlag                        int32
}

type WorldSnapshot struct {
	Index                                  int
	No, Mode, ViewAngle, Mono              int32
	Order, Layer, WipeCopy, WipeErase      int32
	XZLoop, XZCur, XZEnd, XZDelay, XZSpeed int32
	Eye, Pint, Up                          [3]IntEventSnapshot
	ScriptEvents                           map[int32]IntEventSnapshot
	ExtraInt                               map[int32]int64
	ExtraStr                               map[int32]string
	// Appended (gob by name; old saves read disabled/empty).
	FogEnabled bool
	FogNear    float32
	FogFar     float32
	FogColor   [3]float32
	Lights     []WorldLight
}

type WorldListSnapshot struct {
	Items []WorldSnapshot
}

func intEventSnapshotOf(e *intEvent) IntEventSnapshot {
	return IntEventSnapshot{
		DefValue: e.defValue, Value: e.value, CurTime: e.curTime, EndTime: e.endTime,
		DelayTime: e.delayTime, StartValue: e.startValue, CurValue: e.curValue,
		EndValue: e.endValue, LoopType: e.loopType, SpeedType: e.speedType, RealFlag: e.realFlag,
	}
}

func intEventFromSnapshot(s IntEventSnapshot) intEvent {
	return intEvent{
		defValue: s.DefValue, value: s.Value, curTime: s.CurTime, endTime: s.EndTime,
		delayTime: s.DelayTime, startValue: s.StartValue, curValue: s.CurValue,
		endValue: s.EndValue, loopType: s.LoopType, speedType: s.SpeedType, realFlag: s.RealFlag,
	}
}

type PictureListSnapshot struct {
	Count   int
	Strict  bool
	Objects []PictureSnapshot
}

type PictureSnapshot struct {
	Index      int
	Kind       int32
	File       string
	Properties []PictureProperty

	// CHILD 子树（Index 为子槽位下标）；ChildCount 保留尾部空槽长度。
	Children    []PictureSnapshot
	ChildCount  int
	ChildStrict bool
	ChildSort   int32

	// kind 专属状态
	Text        string
	NumberValue int64
	Rect        [4]int32
	RectColor   int32
	StrParam    []int32
	NumParam    []int32
	WeatherA    []int32 // legacy Kizuna slot
	WeatherB    []int32 // legacy Kizuna slot
	Weather     *[21]int32
	WeatherReal bool
	ThumbNo     int32
	GanFile     string
	GAN         *GANSnapshot
	Emote       *EmoteSnapshot
	Movie       *MovieObjectSnapshot

	Button *ButtonSnapshot

	// kind=6 网格动画状态（追加字段，旧存档缺失读 nil）。
	Mesh *MeshObjectSnapshot
	// Custom CHILD axis sorting uses the authored IntEvent position.
	StoredPosition [3]int32
	StoredAxes     uint8
	ExtraRepeats   [4][]int32
}

// MeshObjectSnapshot 是 MeshAnimationState 的标量快照；恢复时按
// o.file 重新解析并（经网格缓存）加载资产，再套回本状态。
type MeshObjectSnapshot struct {
	Path                           string
	ClipName                       string
	HasClipName                    bool
	ClipIndex                      int32
	HasClipIndex                   bool
	BlendClipName                  string
	HasBlendClipName               bool
	BlendClipIndex                 int32
	HasBlendClipIndex              bool
	BlendWeight                    float32
	TimeSec, Rate, TimeOffsetSec   float32
	HoldTimeSec                    float32
	Paused, Looped                 bool
	AnimTrackNo                    uint32
	AnimShiftTimeSec               float32
	IsAnim                         bool
	PrevClipName                   string
	HasPrevClipName                bool
	PrevClipIndex                  int32
	HasPrevClipIndex               bool
	PrevTimeSec, PrevTimeOffsetSec float32
	PrevRate, TransitionElapsedSec float32
}

type MovieObjectSnapshot struct {
	Serial                              uint32
	Path                                string
	Loop, AutoFree, RealTime, Paused    bool
	Playing                             bool
	TimerMS, PositionMS, Loops, StartMS uint32
	Width, Height                       int32
	// TotalMS 是探测到的 OMV 时长（毫秒），随存档保存，读档后不必等宿主
	// 下一次请求就能继续时钟闭环（gob 追加字段，旧存档读零值）。
	TotalMS uint64
}

type EmoteSnapshot struct {
	Width, Height, RepeatX, RepeatY int32
	VoiceNo, Mouth                  int32
	ElapsedMS                       int64
	Timelines                       [8]string
	Options                         [8]int32
}

type GANSnapshot struct {
	Set                 int32
	ElapsedMS           int64
	Started, Loop, Real bool
	// Appended (gob by name; old saves read zero): queued next set and
	// pause state, mirroring OriginalGanWork's NextAnm*/AnmPause fields.
	NextSet            int32
	HasNext            bool
	NextLoop, NextReal bool
	Paused             bool
}

type ButtonSnapshot struct {
	Enabled    bool
	No         int32
	GroupNo    int32
	ActionNo   int32
	SeNo       int32
	Cut        int32
	State      int32
	DecidedZ   int32
	AlphaTest  int32
	PushKeep   bool
	Hit        bool
	DecidedScn string
	DecidedCmd string
	// 以下为追加字段（gob 按名解码，旧存档缺失读零值；语义见 object.sysType）。
	Pushed      bool
	SysType     int32
	SysTypeOpt  int32
	Mode        int32
	FrameActScn string
	FrameActCmd string
}

type PictureProperty struct {
	Op, Value int32
}

type WipeSnapshot struct {
	Config   WipeConfig
	Step     uint8
	Elapsed  int64
	Progress float32
}

type MwndListSnapshot struct {
	Count  int
	Strict bool
	Items  []MwndSnapshot
}

type MwndSnapshot struct {
	Index int
	Open  bool
	// Native slots store the WAKU number and custom files, but omit
	// template buttons. Kizuna snapshots store the live list instead.
	RebuildWakuButtons bool
	// 内嵌窗口对象（图片/几何），始终非 nil（空窗口对象也存）。
	Object *PictureSnapshot
	// Legacy engine snapshots did not initialize the window sorter. The
	// flag distinguishes those from a native save with explicit ORDER=0.
	WindowSorterValid bool

	Buttons      []PictureSnapshot
	Faces        []PictureSnapshot
	Objects      []PictureSnapshot
	ButtonStrict bool
	FaceStrict   bool
	ObjectStrict bool

	WakuNo     int32
	NameWakuNo int32
	WakuFile   string
	FilterFile string
	FaceFile   string
	FaceNo     int32
	NameText   string

	WindowPos     [2]int32
	HasWindowPos  bool
	WindowSize    [2]int32
	HasWindowSize bool
	MojiCnt       [2]int32
	HasMojiCnt    bool
	MojiSize      int32
	MojiColor     [3]int32
	RepPos        [2]int32
	MsgBtn        [4]int32
	HasMsgBtn     bool

	DefOpenAnimeType  int32
	DefOpenAnimeTime  int32
	DefCloseAnimeType int32
	DefCloseAnimeTime int32
	OpenAnimeType     int32
	OpenAnimeTime     int32
	CloseAnimeType    int32
	CloseAnimeTime    int32

	BtnLayout   [][3]int32
	TmplFacePos [][2]int32

	// 渲染态（不参与存档语义）：关闭动画进行中逻辑 Open 已为 false，但窗口
	// 仍要绘制到动画结束；文本覆盖层据此决定是否继续发字并套用动画变换。
	RenderVisible bool
	AnimActive    bool
	AnimDX        int32
	AnimDY        int32
	AnimAlpha     uint8
	AnimScaleX    float32
	AnimScaleY    float32
	AnimRotDeg    float32
	AnimPivotX    float32
	AnimPivotY    float32
}

type BtnselListSnapshot struct {
	Items []BtnselSnapshot
}

type BtnselSnapshot struct {
	Index     int
	Text      string
	Strict    bool
	Objects   []PictureSnapshot
	Generated []PictureSnapshot

	// SELBTN 项渲染/布局状态（追加字段，旧存档读零值）。
	ItemType    int32
	Color       int32
	Pos         [2]int32
	Size        [2]int32
	Visible     bool
	Selected    bool
	ActionNo    int32
	ButtonState int32
	AnimOffset  [2]int32
	AnimTR      int32
	PatTR       int32
	RepX, RepY  int32
	TextLocal   [2]int32
}

type GroupListSnapshot struct {
	Items []GroupSnapshot
}

type GroupSnapshot struct {
	Index          int
	Started        bool
	WaitFlag       bool
	CancelFlag     bool
	CancelSeNo     int32
	HitNo          int32
	PushedNo       int32
	DecidedNo      int32
	Result         int32
	ResultButtonNo int32
	Order          int32
	Layer          int32
	CancelPriority int32
	Props          map[int32]int64
	StrProps       map[int32]string
}

type QuakeListSnapshot struct {
	Items []QuakeSnapshot
}

type QuakeSnapshot struct {
	Index      int
	Active     bool
	Type       int32
	TimeMS     int32
	Cnt        int32
	EndCnt     int32
	Power      int32
	Vec        int32
	CenterX    int32
	CenterY    int32
	BeginOrder int32
	EndOrder   int32
	// 追加：计时与渐出状态（gob 按名解码，旧档读零）。
	CurTime  int32
	Ending   bool
	EndCur   int32
	EndTotal int32
}

type StageEffectSnapshot struct {
	Index                                      int
	BeginOrder, BeginLayer, EndOrder, EndLayer int32
	WipeCopy, WipeErase                        int32
	Events                                     map[int32]IntEventSnapshot
}

type StageEffectListSnapshot struct {
	Items []StageEffectSnapshot
}

var pictureProperties = [...]int32{
	vm.ELM_OBJECT_DISP,
	vm.ELM_OBJECT_PATNO,
	vm.ELM_OBJECT_LAYER,
	vm.ELM_OBJECT_ORDER,
	vm.ELM_OBJECT_X,
	vm.ELM_OBJECT_Y,
	vm.ELM_OBJECT_Z,
	vm.ELM_OBJECT_X_REP,
	vm.ELM_OBJECT_Y_REP,
	vm.ELM_OBJECT_Z_REP,
	vm.ELM_OBJECT_CENTER_X,
	vm.ELM_OBJECT_CENTER_Y,
	vm.ELM_OBJECT_CENTER_Z,
	vm.ELM_OBJECT_CENTER_REP_X,
	vm.ELM_OBJECT_CENTER_REP_Y,
	vm.ELM_OBJECT_CENTER_REP_Z,
	vm.ELM_OBJECT_SCALE_X,
	vm.ELM_OBJECT_SCALE_Y,
	vm.ELM_OBJECT_SCALE_Z,
	vm.ELM_OBJECT_ROTATE_X,
	vm.ELM_OBJECT_ROTATE_Y,
	vm.ELM_OBJECT_ROTATE_Z,
	vm.ELM_OBJECT_TR,
	vm.ELM_OBJECT_TR_REP,
	vm.ELM_OBJECT_CLIP_USE,
	vm.ELM_OBJECT_CLIP_LEFT,
	vm.ELM_OBJECT_CLIP_TOP,
	vm.ELM_OBJECT_CLIP_RIGHT,
	vm.ELM_OBJECT_CLIP_BOTTOM,
	vm.ELM_OBJECT_SRC_CLIP_USE,
	vm.ELM_OBJECT_SRC_CLIP_LEFT,
	vm.ELM_OBJECT_SRC_CLIP_TOP,
	vm.ELM_OBJECT_SRC_CLIP_RIGHT,
	vm.ELM_OBJECT_SRC_CLIP_BOTTOM,
	vm.ELM_OBJECT_BLEND,
	vm.ELM_OBJECT_MONO,
	vm.ELM_OBJECT_REVERSE,
	vm.ELM_OBJECT_BRIGHT,
	vm.ELM_OBJECT_DARK,
	vm.ELM_OBJECT_COLOR_RATE,
	vm.ELM_OBJECT_COLOR_R,
	vm.ELM_OBJECT_COLOR_G,
	vm.ELM_OBJECT_COLOR_B,
	vm.ELM_OBJECT_COLOR_R,
	vm.ELM_OBJECT_COLOR_ADD_R,
	vm.ELM_OBJECT_COLOR_ADD_G,
	vm.ELM_OBJECT_COLOR_ADD_B,
	vm.ELM_OBJECT_COLOR_ADD_R,
	vm.ELM_OBJECT_WIPE_COPY,
	vm.ELM_OBJECT_WIPE_ERASE,
	vm.ELM_OBJECT_WORLD,
	vm.ELM_OBJECT_CLICK_DISABLE,
	vm.ELM_OBJECT_TONECURVE_NO,
	vm.ELM_OBJECT_MASK_NO,
	vm.ELM_OBJECT_FOG_USE,
	vm.ELM_OBJECT_CULLING,
	vm.ELM_OBJECT_ALPHA_TEST,
	vm.ELM_OBJECT_ALPHA_BLEND,
	vm.ELM_OBJECT_LIGHT_NO,
	vm.ELM_OBJECT_F,
}

func buttonSnapshotOf(o *object) *ButtonSnapshot {
	var def object
	resetButton(&def)
	if o.btnEnabled == def.btnEnabled && o.btnNo == def.btnNo && o.groupNo == def.groupNo &&
		o.actionNo == def.actionNo && o.btnSeNo == def.btnSeNo && o.decidedScn == def.decidedScn &&
		o.decidedCmd == def.decidedCmd && o.decidedZ == def.decidedZ && o.btnCut == def.btnCut &&
		o.btnState == def.btnState && o.btnPushKeep == def.btnPushKeep &&
		o.btnAlphaTest == def.btnAlphaTest && o.btnHit == def.btnHit &&
		o.btnPushed == def.btnPushed && o.sysType == def.sysType &&
		o.sysTypeOpt == def.sysTypeOpt && o.btnMode == def.btnMode &&
		o.frameActScn == def.frameActScn && o.frameActCmd == def.frameActCmd {
		return nil
	}
	return &ButtonSnapshot{
		Enabled: o.btnEnabled, No: o.btnNo, GroupNo: o.groupNo, ActionNo: o.actionNo,
		SeNo: o.btnSeNo, Cut: o.btnCut, State: o.btnState, DecidedZ: o.decidedZ,
		AlphaTest: o.btnAlphaTest, PushKeep: o.btnPushKeep, Hit: o.btnHit,
		DecidedScn: o.decidedScn, DecidedCmd: o.decidedCmd,
		Pushed: o.btnPushed, SysType: o.sysType, SysTypeOpt: o.sysTypeOpt, Mode: o.btnMode,
		FrameActScn: o.frameActScn, FrameActCmd: o.frameActCmd,
	}
}

func (r *Runtime) objectSnapshotOf(o *object, index int) PictureSnapshot {
	snap := PictureSnapshot{
		Index: index, Kind: o.kind, File: o.file,
		ChildCount: len(o.children), ChildStrict: o.childStrict, ChildSort: o.childSort,
		StoredPosition: o.storedPos, StoredAxes: o.storedAxes,
		Text: o.text, NumberValue: o.numberValue, Rect: o.rect, RectColor: o.rectColor,
		ThumbNo: o.thumbNo, GanFile: o.ganFile,
	}
	for i, values := range o.extraRepeats {
		snap.ExtraRepeats[i] = append([]int32(nil), values...)
	}
	if o.gan.started {
		now := r.ganClock.read(o.gan.realTime)
		if o.gan.paused {
			now = o.gan.pausedAt // frozen elapsed while paused
		}
		snap.GAN = &GANSnapshot{
			Set: o.gan.set, ElapsedMS: max(0, now-o.gan.beganMS),
			Started: true, Loop: o.gan.loop, Real: o.gan.realTime,
			NextSet: o.gan.nextSet, HasNext: o.gan.hasNext,
			NextLoop: o.gan.nextLoop, NextReal: o.gan.nextReal,
			Paused: o.gan.paused,
		}
	}
	if e := o.emote; e != nil {
		snap.Emote = &EmoteSnapshot{
			Width: e.width, Height: e.height, RepeatX: e.repeatX, RepeatY: e.repeatY,
			VoiceNo: e.voiceNo, Mouth: e.mouth, ElapsedMS: e.elapsed,
			Timelines: e.timelines, Options: e.timelineOptions,
		}
	}
	snap.Mesh = meshSnapshotOf(o.mesh)
	if m := o.movie; m != nil {
		snap.Movie = &MovieObjectSnapshot{
			Serial: m.serial, Path: m.path,
			Loop: m.loop, AutoFree: m.autoFree, RealTime: m.realTime, Paused: m.paused,
			Playing: m.playing, TimerMS: uint32(m.timerMS), PositionMS: m.positionMS,
			Loops: m.loops, StartMS: m.startMS, Width: m.width, Height: m.height,
			TotalMS: m.totalMS,
		}
	}
	defaults := initialObject()
	for _, op := range pictureProperties {
		value := *o.property(op)
		if value != *defaults.property(op) {
			snap.Properties = append(snap.Properties, PictureProperty{Op: op, Value: value})
		}
	}
	if o.kind == 3 {
		snap.StrParam = append([]int32(nil), o.strParam[:]...)
	}
	if o.kind == 5 {
		snap.NumParam = append([]int32(nil), o.numParam[:]...)
	}
	if o.kind == 4 {
		params := o.weather.params.disk()
		snap.Weather, snap.WeatherReal = &params, o.weather.params.real
	}
	for i, ch := range o.children {
		if ch != nil {
			snap.Children = append(snap.Children, r.objectSnapshotOf(ch, i))
		}
	}
	snap.Button = buttonSnapshotOf(o)
	return snap
}

func (r *Runtime) objectsSnapshotOf(list []*object) []PictureSnapshot {
	var out []PictureSnapshot
	for i, o := range list {
		if o != nil {
			out = append(out, r.objectSnapshotOf(o, i))
		}
	}
	return out
}

func (r *Runtime) Snapshot() Snapshot {
	var snap Snapshot
	for i, list := range r.lists {
		saved := &snap.Lists[i]
		saved.Count, saved.Strict = len(list.objects), list.strict
		saved.Objects = r.objectsSnapshotOf(list.objects)
	}
	for i, list := range r.mwnds {
		saved := &snap.Mwnds[i]
		saved.Count, saved.Strict = len(list.items), list.strict
		for index, m := range list.items {
			if m == nil {
				continue
			}
			objSnap := r.objectSnapshotOf(&m.object, index)
			var winRectW, winRectH int32 = 0, 0
			if m.hasWindowSize {
				winRectW, winRectH = m.windowSize[0], m.windowSize[1]
			} else {
				pw, ph := m.object.pictureSize(m.object.pattern)
				winRectW, winRectH = int32(pw), int32(ph)
			}
			if winRectW <= 0 || winRectH <= 0 {
				winRectW, winRectH = int32(r.bounds.Dx()), int32(r.bounds.Dy())
			}
			wx, wy := m.object.x, m.object.y
			if m.hasWindowPos {
				wx, wy = m.windowPos[0], m.windowPos[1]
			}
			anim := r.currentWindowAnim(m, wx, wy, winRectW, winRectH,
				int32(r.bounds.Dx()), int32(r.bounds.Dy()), time.Now())
			saved.Items = append(saved.Items, MwndSnapshot{
				WindowSorterValid: true,
				Index:             index, Open: m.open, Object: &objSnap,
				Buttons: r.objectsSnapshotOf(m.buttonList), Faces: r.objectsSnapshotOf(m.faceList),
				Objects:      r.objectsSnapshotOf(m.objectList),
				ButtonStrict: m.buttonStrict, FaceStrict: m.faceStrict, ObjectStrict: m.objectStrict,
				WakuNo: m.wakuNo, NameWakuNo: m.nameWakuNo, WakuFile: m.wakuFile,
				FilterFile: m.filterFile, FaceFile: m.faceFile, FaceNo: m.faceNo, NameText: m.nameText,
				WindowPos: m.windowPos, HasWindowPos: m.hasWindowPos,
				WindowSize: m.windowSize, HasWindowSize: m.hasWindowSize,
				MojiCnt: m.mojiCnt, HasMojiCnt: m.hasMojiCnt, MojiSize: m.mojiSize,
				MojiColor: m.mojiColor, RepPos: m.repPos, MsgBtn: m.msgBtn, HasMsgBtn: m.hasMsgBtn,
				DefOpenAnimeType: m.defOpenAnimeType, DefOpenAnimeTime: m.defOpenAnimeTime,
				DefCloseAnimeType: m.defCloseAnimeType, DefCloseAnimeTime: m.defCloseAnimeTime,
				OpenAnimeType: m.openAnimeType, OpenAnimeTime: m.openAnimeTime,
				CloseAnimeType: m.closeAnimeType, CloseAnimeTime: m.closeAnimeTime,
				BtnLayout: m.btnLayout, TmplFacePos: m.tmplFacePos,
				RenderVisible: r.mwndRenderVisible(m),
				AnimActive:    anim.Active,
				AnimDX:        anim.DX, AnimDY: anim.DY, AnimAlpha: anim.Alpha,
				AnimScaleX: anim.ScaleX, AnimScaleY: anim.ScaleY, AnimRotDeg: anim.RotDeg,
				AnimPivotX: anim.PivotX, AnimPivotY: anim.PivotY,
			})
		}
	}
	for i, list := range r.btnsels {
		saved := &snap.Btnsels[i]
		for index, item := range list {
			if item == nil {
				continue
			}
			saved.Items = append(saved.Items, BtnselSnapshot{
				Index: index, Text: item.text, Strict: item.strict,
				Objects: r.objectsSnapshotOf(item.objects), Generated: r.objectsSnapshotOf(item.generated),
				ItemType: item.itemType, Color: item.color, Pos: item.pos, Size: item.size,
				Visible: item.visible, Selected: item.selected,
				ActionNo: item.actionNo, ButtonState: item.buttonState,
				AnimOffset: item.animOffset, AnimTR: item.animTR, PatTR: item.patTR,
				RepX: item.repX, RepY: item.repY, TextLocal: item.textLocal,
			})
		}
	}
	for i, list := range r.groups {
		saved := &snap.Groups[i]
		for index, g := range list {
			if g == nil {
				continue
			}
			entry := GroupSnapshot{
				Index: index, Started: g.started, WaitFlag: g.waitFlag, CancelFlag: g.cancelFlag,
				CancelSeNo: g.cancelSeNo, HitNo: g.hitNo, PushedNo: g.pushedNo, DecidedNo: g.decidedNo,
				Result: g.result, ResultButtonNo: g.resultButtonNo,
				Order: g.order, Layer: g.layer, CancelPriority: g.cancelPriority,
			}
			if len(g.props) > 0 {
				entry.Props = make(map[int32]int64, len(g.props))
				for k, v := range g.props {
					entry.Props[k] = v
				}
			}
			if len(g.strProps) > 0 {
				entry.StrProps = make(map[int32]string, len(g.strProps))
				for k, v := range g.strProps {
					entry.StrProps[k] = v
				}
			}
			saved.Items = append(saved.Items, entry)
		}
	}
	for i, list := range r.quakes {
		saved := &snap.Quakes[i]
		for index, q := range list {
			if q == nil {
				continue
			}
			saved.Items = append(saved.Items, QuakeSnapshot{
				Index: index, Active: q.active, Type: q.qtype, TimeMS: q.timeMS,
				Cnt: q.cnt, EndCnt: q.endCnt, Power: q.power, Vec: q.vec,
				CenterX: q.centerX, CenterY: q.centerY,
				BeginOrder: q.beginOrder, EndOrder: q.endOrder,
				CurTime: q.curTime, Ending: q.ending, EndCur: q.endCur, EndTotal: q.endTotal,
			})
		}
	}
	for i, list := range r.worlds {
		saved := &snap.Worlds[i]
		for index, w := range list {
			if w == nil {
				continue
			}
			entry := WorldSnapshot{
				Index: index, No: w.no, Mode: w.mode, ViewAngle: w.viewAngle,
				Mono: w.mono, Order: w.order, Layer: w.layer,
				WipeCopy: w.wipeCopy, WipeErase: w.wipeErase,
				XZLoop: w.xzLoop, XZCur: w.xzCur, XZEnd: w.xzEnd, XZDelay: w.xzDelay, XZSpeed: w.xzSpeed,
				ExtraInt: w.extraInt, ExtraStr: w.extraStr,
				FogEnabled: w.fogEnabled, FogNear: w.fogNear, FogFar: w.fogFar, FogColor: w.fogColor,
				Lights: append([]WorldLight(nil), w.lights...),
			}
			for c := 0; c < 3; c++ {
				entry.Eye[c] = intEventSnapshotOf(&w.eye[c])
				entry.Pint[c] = intEventSnapshotOf(&w.pint[c])
				entry.Up[c] = intEventSnapshotOf(&w.up[c])
			}
			if len(w.scriptEvents) > 0 {
				entry.ScriptEvents = make(map[int32]IntEventSnapshot, len(w.scriptEvents))
				for k, ev := range w.scriptEvents {
					entry.ScriptEvents[k] = intEventSnapshotOf(ev)
				}
			}
			saved.Items = append(saved.Items, entry)
		}
	}
	for i, list := range r.stageEffects {
		saved := &snap.StageEffects[i]
		for index, e := range list {
			if e == nil {
				continue
			}
			entry := StageEffectSnapshot{
				Index: index, BeginOrder: e.beginOrder, BeginLayer: e.beginLayer,
				EndOrder: e.endOrder, EndLayer: e.endLayer,
				WipeCopy: e.wipeCopy, WipeErase: e.wipeErase,
			}
			if len(e.events) > 0 {
				entry.Events = make(map[int32]IntEventSnapshot, len(e.events))
				for k, ev := range e.events {
					entry.Events[k] = intEventSnapshotOf(ev)
				}
			}
			saved.Items = append(saved.Items, entry)
		}
	}
	if w := &r.wipe; w.active {
		snap.Wipe = &WipeSnapshot{
			Config: w.WipeConfig, Step: w.step, Elapsed: w.now, Progress: w.progress,
		}
	}
	return snap
}

func (r *Runtime) objectFromSnapshot(entry PictureSnapshot) *object {
	o := initialObject()
	o.kind, o.file = entry.Kind, entry.File
	o.text = entry.Text
	o.numberValue = entry.NumberValue
	o.rect = entry.Rect
	o.rectColor = entry.RectColor
	o.thumbNo = entry.ThumbNo
	if entry.GanFile != "" {
		r.loadGAN(&o, entry.GanFile)
		if saved := entry.GAN; saved != nil {
			o.gan.set, o.gan.started = saved.Set, saved.Started
			o.gan.loop, o.gan.realTime = saved.Loop, saved.Real
			o.gan.nextSet, o.gan.hasNext = saved.NextSet, saved.HasNext
			o.gan.nextLoop, o.gan.nextReal = saved.NextLoop, saved.NextReal
			o.gan.beganMS = r.ganClock.read(saved.Real) - max(0, saved.ElapsedMS)
			if saved.Paused {
				o.gan.paused = true
				o.gan.pausedAt = r.ganClock.read(saved.Real)
			}
		}
	}
	o.childSort = entry.ChildSort
	o.storedPos, o.storedAxes = entry.StoredPosition, entry.StoredAxes
	o.childStrict = entry.ChildStrict
	copy(o.strParam[:], entry.StrParam)
	copy(o.numParam[:], entry.NumParam)
	if o.kind == 4 && entry.Weather != nil {
		r.resizeWeather(&o, weatherParamsFromDisk(*entry.Weather, entry.WeatherReal))
	}
	for i, values := range entry.ExtraRepeats {
		o.extraRepeats[i] = append([]int32(nil), values[:min(len(values), ObjectRepeatSlotLimit-1)]...)
	}
	for _, p := range entry.Properties {
		if field := o.property(p.Op); field != nil {
			*field = p.Value
		}
	}
	if b := entry.Button; b != nil {
		o.btnEnabled = b.Enabled
		o.btnNo = b.No
		o.groupNo = b.GroupNo
		o.actionNo = b.ActionNo
		o.btnSeNo = b.SeNo
		o.btnCut = b.Cut
		o.btnState = b.State
		o.decidedZ = b.DecidedZ
		o.btnAlphaTest = b.AlphaTest
		o.btnPushKeep = b.PushKeep
		o.btnHit = b.Hit
		o.decidedScn = b.DecidedScn
		o.decidedCmd = b.DecidedCmd
		o.btnPushed = b.Pushed
		o.sysType, o.sysTypeOpt, o.btnMode = b.SysType, b.SysTypeOpt, b.Mode
		o.frameActScn, o.frameActCmd = b.FrameActScn, b.FrameActCmd
	}
	if entry.ChildCount > 0 {
		n := min(maxChildren, entry.ChildCount)
		o.children = make([]*object, n)
	}
	for _, childEntry := range entry.Children {
		if childEntry.Index < 0 || childEntry.Index >= maxChildren {
			continue
		}
		for len(o.children) <= childEntry.Index {
			o.children = append(o.children, nil)
		}
		o.children[childEntry.Index] = r.objectFromSnapshot(childEntry)
	}
	if o.kind == 2 && o.file != "" {
		r.bindPicture(&o, o.file)
	}
	if o.kind == 10 {
		if r.captureForObjectPic != nil {
			o.picture = r.captureForObjectPic
		} else if o.file != "" {
			r.bindCaptureFile(&o, o.file)
		}
	}
	if o.kind == 8 || o.kind == 11 {
		// 与 Rust restore_object_backend_after_load 一致：缩略图对象按
		// thumbNo 从 savedata 重载（快照不存图像素）。
		r.bindThumb(&o)
	}
	if o.kind == 1 {
		o.picture = r.solidPicture(o.rectColor)
	}
	if o.kind == 9 && entry.Movie != nil {
		s := entry.Movie
		m := &movieObjectState{
			serial: s.Serial, path: s.Path,
			loop: s.Loop, autoFree: s.AutoFree, realTime: s.RealTime, paused: s.Paused,
			playing: s.Playing, timerMS: uint64(s.TimerMS), positionMS: s.PositionMS,
			loops: s.Loops, startMS: s.StartMS, width: s.Width, height: s.Height,
			totalMS: s.TotalMS,
		}
		if m.serial == 0 {
			m.serial = r.nextMovieSerialLocked()
		} else if m.serial > r.store.movieSerial {
			r.store.movieSerial = m.serial
		}
		m.pic = r.store.newPicture(format.G00Frame{Width: 1, Height: 1, OriginalWidth: 1, OriginalHeight: 1, Pixels: []byte{0, 0, 0, 0}})
		o.movie = m
		o.picture = m.pic
		o.album = nil
	}
	if o.kind == 12 && entry.Emote != nil && o.file != "" {
		s := entry.Emote
		o.emote = &emoteObject{width: s.Width, height: s.Height, repeatX: s.RepeatX, repeatY: s.RepeatY,
			voiceNo: s.VoiceNo, mouth: s.Mouth, timelines: s.Timelines, timelineOptions: s.Options,
			clock: r.ganClock.game, elapsed: max(0, s.ElapsedMS)}
		r.loadEmote(&o)
		if o.emote.player != nil {
			for i, timeline := range s.Timelines {
				if timeline != "" {
					o.emote.play(timeline, s.Options[i])
				}
			}
			o.emote.player.Advance(float64(o.emote.elapsed) * 60 / 1000)
		}
	}
	if o.kind == 6 && o.file != "" {
		// 恢复网格：按 o.file 经缓存重解析（命中缓存不重读文件），
		// 再套回收存的动画状态并立即光栅首帧。
		if entry.Mesh != nil {
			anim := meshAnimStateFromSnapshot(entry.Mesh)
			r.attachMesh(&o, o.file, &anim)
		} else {
			r.attachMesh(&o, o.file, nil)
		}
	}
	return &o
}

func (r *Runtime) objectsFromSnapshots(entries []PictureSnapshot) []*object {
	var list []*object
	for _, entry := range entries {
		if entry.Index < 0 || entry.Index >= maxObjects {
			continue
		}
		for len(list) <= entry.Index {
			list = append(list, nil)
		}
		if list[entry.Index] == nil {
			list[entry.Index] = r.objectFromSnapshot(entry)
		}
	}
	return list
}

func (r *Runtime) Restore(snap Snapshot, now time.Time) error {
	var lists [stageCount]objectList
	for i, saved := range snap.Lists {
		if saved.Count < 0 || saved.Count > maxObjects || len(saved.Objects) > saved.Count {
			return fmt.Errorf("siglus: invalid stage %d object count", i)
		}
		list := &lists[i]
		list.objects, list.strict = make([]*object, saved.Count), saved.Strict
		for _, entry := range saved.Objects {
			if entry.Index < 0 || entry.Index >= saved.Count || list.objects[entry.Index] != nil {
				return fmt.Errorf("siglus: invalid stage %d object slot %d", i, entry.Index)
			}
			list.objects[entry.Index] = r.objectFromSnapshot(entry)
		}
	}

	var mwnds [stageCount]mwndList
	for i, saved := range snap.Mwnds {
		if saved.Count < 0 || saved.Count > maxObjects || len(saved.Items) > saved.Count {
			return fmt.Errorf("siglus: invalid stage %d mwnd count", i)
		}
		list := &mwnds[i]
		list.strict = saved.Strict
		list.items = make([]*mwnd, saved.Count)
		for _, entry := range saved.Items {
			if entry.Index < 0 || entry.Index >= saved.Count || list.items[entry.Index] != nil {
				return fmt.Errorf("siglus: invalid stage %d mwnd slot %d", i, entry.Index)
			}
			m := newMwnd()
			if entry.Object != nil {
				m.object = *r.objectFromSnapshot(*entry.Object)
			}
			if !entry.WindowSorterValid && m.object.order == 0 {
				m.object.order = clampToI32(r.mwndRender.order)
			}
			m.open = entry.Open
			m.buttonList = r.objectsFromSnapshots(entry.Buttons)
			for index, button := range m.buttonList {
				if button != nil {
					button.mwndBtnIdx = int32(index)
				}
			}
			m.faceList = r.objectsFromSnapshots(entry.Faces)
			m.objectList = r.objectsFromSnapshots(entry.Objects)
			m.buttonStrict = entry.ButtonStrict
			m.faceStrict = entry.FaceStrict
			m.objectStrict = entry.ObjectStrict
			m.wakuNo = entry.WakuNo
			r.applyNameWaku(m, entry.NameWakuNo)
			m.wakuFile = entry.WakuFile
			m.filterFile = entry.FilterFile
			m.faceFile = entry.FaceFile
			m.faceNo = entry.FaceNo
			m.nameText = entry.NameText
			m.windowPos = entry.WindowPos
			m.hasWindowPos = entry.HasWindowPos
			m.windowSize = entry.WindowSize
			m.hasWindowSize = entry.HasWindowSize
			m.mojiCnt = entry.MojiCnt
			m.hasMojiCnt = entry.HasMojiCnt
			m.mojiSize = entry.MojiSize
			m.mojiColor = entry.MojiColor
			m.repPos = entry.RepPos
			m.msgBtn = entry.MsgBtn
			m.hasMsgBtn = entry.HasMsgBtn
			m.defOpenAnimeType = entry.DefOpenAnimeType
			m.defOpenAnimeTime = entry.DefOpenAnimeTime
			m.defCloseAnimeType = entry.DefCloseAnimeType
			m.defCloseAnimeTime = entry.DefCloseAnimeTime
			m.openAnimeType = entry.OpenAnimeType
			m.openAnimeTime = entry.OpenAnimeTime
			m.closeAnimeType = entry.CloseAnimeType
			m.closeAnimeTime = entry.CloseAnimeTime
			m.btnLayout = entry.BtnLayout
			m.tmplFacePos = entry.TmplFacePos
			if entry.RebuildWakuButtons {
				if tmpl, ok := r.wakuTemplateAt(m.wakuNo); ok {
					r.applyWakuButtons(m, tmpl)
					m.tmplFacePos = append([][2]int32(nil), tmpl.facePos...)
				}
			}
			list.items[entry.Index] = m
		}
	}

	var btnsels [stageCount][]*btnselItem
	for i, saved := range snap.Btnsels {
		for _, entry := range saved.Items {
			if entry.Index < 0 || entry.Index >= maxObjects {
				return fmt.Errorf("siglus: invalid stage %d btnsel slot %d", i, entry.Index)
			}
			for len(btnsels[i]) <= entry.Index {
				btnsels[i] = append(btnsels[i], nil)
			}
			if btnsels[i][entry.Index] != nil {
				return fmt.Errorf("siglus: invalid stage %d btnsel slot %d", i, entry.Index)
			}
			animTR, patTR := entry.AnimTR, entry.PatTR
			legacyScriptItem := !entry.Visible && entry.ItemType == 0 &&
				entry.AnimTR == 0 && entry.PatTR == 0 && entry.ButtonState == 0 &&
				len(entry.Generated) == 0
			if animTR == 0 && patTR == 0 && !legacyScriptItem {
				// 旧存档没有这两个追加字段：按不透明恢复，不能把选项画成透明。
				animTR, patTR = 255, 255
			}
			btnsels[i][entry.Index] = &btnselItem{
				text: entry.Text, strict: entry.Strict,
				objects:   r.objectsFromSnapshots(entry.Objects),
				generated: r.objectsFromSnapshots(entry.Generated),
				itemType:  entry.ItemType, color: entry.Color,
				pos: entry.Pos, size: entry.Size,
				visible: entry.Visible, selected: entry.Selected,
				actionNo: entry.ActionNo, buttonState: entry.ButtonState,
				animOffset: entry.AnimOffset, animTR: animTR, patTR: patTR,
				repX: entry.RepX, repY: entry.RepY, textLocal: entry.TextLocal,
			}
		}
	}

	var groups [stageCount][]*groupState
	for i, saved := range snap.Groups {
		for _, entry := range saved.Items {
			if entry.Index < 0 || entry.Index >= maxObjects {
				return fmt.Errorf("siglus: invalid stage %d group slot %d", i, entry.Index)
			}
			for len(groups[i]) <= entry.Index {
				groups[i] = append(groups[i], nil)
			}
			if groups[i][entry.Index] != nil {
				return fmt.Errorf("siglus: invalid stage %d group slot %d", i, entry.Index)
			}
			g := newGroupState()
			g.started = entry.Started
			g.waitFlag = entry.WaitFlag
			g.cancelFlag = entry.CancelFlag
			g.cancelSeNo = entry.CancelSeNo
			g.hitNo = entry.HitNo
			g.pushedNo = entry.PushedNo
			g.decidedNo = entry.DecidedNo
			g.result = entry.Result
			g.resultButtonNo = entry.ResultButtonNo
			g.order = entry.Order
			g.layer = entry.Layer
			g.cancelPriority = entry.CancelPriority
			for k, v := range entry.Props {
				g.props[k] = v
			}
			for k, v := range entry.StrProps {
				g.strProps[k] = v
			}
			groups[i][entry.Index] = g
		}
	}

	var quakes [stageCount][]*quakeState
	for i, saved := range snap.Quakes {
		for _, entry := range saved.Items {
			if entry.Index < 0 || entry.Index >= maxQuakes {
				return fmt.Errorf("siglus: invalid stage %d quake slot %d", i, entry.Index)
			}
			for len(quakes[i]) <= entry.Index {
				quakes[i] = append(quakes[i], nil)
			}
			if quakes[i][entry.Index] != nil {
				return fmt.Errorf("siglus: invalid stage %d quake slot %d", i, entry.Index)
			}
			quakes[i][entry.Index] = &quakeState{
				active: entry.Active, qtype: entry.Type, timeMS: entry.TimeMS,
				cnt: entry.Cnt, endCnt: entry.EndCnt, power: entry.Power, vec: entry.Vec,
				centerX: entry.CenterX, centerY: entry.CenterY,
				beginOrder: entry.BeginOrder, endOrder: entry.EndOrder,
				curTime: entry.CurTime, ending: entry.Ending, endCur: entry.EndCur, endTotal: entry.EndTotal,
			}
		}
	}

	var worlds [stageCount][]*worldState
	for i, saved := range snap.Worlds {
		for _, entry := range saved.Items {
			if entry.Index < 0 || entry.Index >= maxObjects {
				return fmt.Errorf("siglus: invalid stage %d world slot %d", i, entry.Index)
			}
			for len(worlds[i]) <= entry.Index {
				worlds[i] = append(worlds[i], nil)
			}
			if worlds[i][entry.Index] != nil {
				return fmt.Errorf("siglus: invalid stage %d world slot %d", i, entry.Index)
			}
			w := &worldState{
				no: entry.No, mode: entry.Mode, viewAngle: entry.ViewAngle,
				mono: entry.Mono, order: entry.Order, layer: entry.Layer,
				wipeCopy: entry.WipeCopy, wipeErase: entry.WipeErase,
				xzLoop: entry.XZLoop, xzCur: entry.XZCur, xzEnd: entry.XZEnd,
				xzDelay: entry.XZDelay, xzSpeed: entry.XZSpeed,
				extraInt: entry.ExtraInt, extraStr: entry.ExtraStr,
				fogEnabled: entry.FogEnabled, fogNear: entry.FogNear,
				fogFar: entry.FogFar, fogColor: entry.FogColor,
				lights: append([]WorldLight(nil), entry.Lights...),
			}
			for c := 0; c < 3; c++ {
				w.eye[c] = intEventFromSnapshot(entry.Eye[c])
				w.pint[c] = intEventFromSnapshot(entry.Pint[c])
				w.up[c] = intEventFromSnapshot(entry.Up[c])
			}
			if len(entry.ScriptEvents) > 0 {
				w.scriptEvents = make(map[int32]*intEvent, len(entry.ScriptEvents))
				for k, ev := range entry.ScriptEvents {
					restored := intEventFromSnapshot(ev)
					w.scriptEvents[k] = &restored
				}
			}
			worlds[i][entry.Index] = w
		}
		// 恢复后保持 WORLD.CNT 默认长度语义：不足补默认空世界。
		for len(worlds[i]) < r.worldCnt {
			worlds[i] = append(worlds[i], newWorldState(int32(len(worlds[i]))))
		}
	}

	var stageEffects [stageCount][]*stageEffectState
	for i, saved := range snap.StageEffects {
		for _, entry := range saved.Items {
			if entry.Index < 0 || entry.Index >= maxObjects {
				return fmt.Errorf("siglus: invalid stage %d effect slot %d", i, entry.Index)
			}
			for len(stageEffects[i]) <= entry.Index {
				stageEffects[i] = append(stageEffects[i], nil)
			}
			if stageEffects[i][entry.Index] != nil {
				return fmt.Errorf("siglus: invalid stage %d effect slot %d", i, entry.Index)
			}
			e := &stageEffectState{
				beginOrder: entry.BeginOrder, beginLayer: entry.BeginLayer,
				endOrder: entry.EndOrder, endLayer: entry.EndLayer,
				wipeCopy: entry.WipeCopy, wipeErase: entry.WipeErase,
			}
			if len(entry.Events) > 0 {
				e.events = make(map[int32]*intEvent, len(entry.Events))
				for k, ev := range entry.Events {
					restored := intEventFromSnapshot(ev)
					e.events[k] = &restored
				}
			}
			stageEffects[i][entry.Index] = e
		}
	}

	r.EndWipe()
	r.buttonFocus, r.pushedObj = nil, nil
	r.lists = lists
	r.mwnds = mwnds
	r.btnsels = btnsels
	r.groups = groups
	r.quakes = quakes
	r.worlds = worlds
	r.stageEffects = stageEffects
	r.worldClock, r.worldRealClock = r.ganClock.game, r.ganClock.real
	if w := snap.Wipe; w != nil {
		r.wipe = wipeState{
			WipeConfig: w.Config, active: true, step: w.Step,
			now: w.Elapsed, progress: w.Progress, last: now, mask: r.wipeMask(w.Config),
		}
	}
	r.revision++
	return nil
}
