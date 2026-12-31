package stage

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"kizuna/enginego/brand/minori/format"
	"kizuna/enginego/brand/minori/gfx"
	"kizuna/enginego/brand/minori/imagefx"
)

// ActiveCharsSaveKey 是活动立绘图层的宿主存档键，与原程序一致。
const ActiveCharsSaveKey = "host_ActiveChars"

// layerTargetKind 是图层动画目标的种类。
type layerTargetKind uint8

const (
	layerTargetNamed layerTargetKind = iota
	layerTargetChar
)

// layerTarget 是 @moveofs / .char moveofs 的动画目标。
type layerTarget struct {
	Kind layerTargetKind
	Name string
	Char int64
}

func (t layerTarget) equal(o layerTarget) bool {
	return t.Kind == o.Kind && t.Name == o.Name && t.Char == o.Char
}

// layerMoveAnim 是图层的平移/透明度补间。
type layerMoveAnim struct {
	Target     layerTarget
	StartX     int32
	StartY     int32
	EndX       int32
	EndY       int32
	StartAlpha uint8
	EndAlpha   *uint8
	Duration   uint32
	Elapsed    uint32
}

// Scene 是 Minori 舞台的全部状态。
//
// 字段名尽量对应 Rust 参考的公开字段；Rust 的 BTreeMap 在这里是 Go map，
// 凡是迭代顺序会影响结果的路径（立绘合并、帧动画推进、命名图层提交）
// 都显式按键排序，保持与 BTreeMap 相同的顺序。
type Scene struct {
	RuntimeError *string
	Bg           *BgSlot
	PrevBg       *BgSlot
	Stands       []SceneStand
	NamedLayers  NamedLayers
	FgLayers     []string
	FgPrefix     string
	FgX          int64
	FgY          int64
	PrevStage    *StageLayers

	PendingChars map[int64]*PendingChar
	ActiveChars  map[int64]SceneStand
	layerAnims   []layerMoveAnim

	Walk       *WalkScroll
	resumeWalk bool
	Rotation   *FgRotation

	Tr            TrSpec
	ActiveTr      *ActiveTr
	PanelMode     int64
	PanelOverride string
	PanelTr       *PanelTr
	Message       *MessageState
	Movie         *MovieState
	crossFade     *BackgroundCrossFade
	Scroll        *ScrollAnim
	Shake         *Shake
	Firefly       *Firefly
	Snow          *SnowEffect
	CgAnim        *CgAnim
	MsgTypePaused bool
	EffectTick    bool
	Filters       StageFilters
	Frame         string
	Finder        FinderTimer
	Cutin         CutinLayer
	EffectCutin   *EffectCutin
	EffectSnow    *SnowEffect
	Snow2         *Snow2Effect
	PendingSounds []string
	FinderWritten int64
	Wscroll2Ratio int64
	Skipping      bool

	// 绘制复用缓冲，不参与存档。
	fadeScratch *gfx.Surface
	maskScratch *gfx.Surface
	maskImage   *gfx.Image
}

// NewScene 对应 Rust Scene::default。
func NewScene() *Scene {
	return &Scene{
		NamedLayers:   NamedLayers{Pending: map[string]SceneStand{}},
		PendingChars:  map[int64]*PendingChar{},
		ActiveChars:   map[int64]SceneStand{},
		Tr:            TrSpec{},
		EffectTick:    true,
		Wscroll2Ratio: 5,
	}
}

// ---------------------------------------------------------------- 排序/比较辅助

func sortedStringKeys(m map[string]SceneStand) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedInt64Keys(m map[int64]SceneStand) []int64 {
	keys := make([]int64, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

func sortedPendingKeys(m map[int64]*PendingChar) []int64 {
	keys := make([]int64, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

func frameSeqEqual(a, b *FrameSeq) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func ptrStringEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func sceneStandEqual(a, b SceneStand) bool {
	return a.Resource == b.Resource && a.X == b.X && a.YOff == b.YOff && a.Z == b.Z &&
		a.Alpha == b.Alpha && a.Visible == b.Visible &&
		ptrStringEqual(a.Movie, b.Movie) && frameSeqEqual(a.Seq, b.Seq)
}

func standsEqual(a, b []SceneStand) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !sceneStandEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func cloneBg(b *BgSlot) *BgSlot {
	if b == nil {
		return nil
	}
	c := *b
	return &c
}

// ---------------------------------------------------------------- 舞台

// Stage 设置背景（`.stage <图> <x> <y>`）；空名或 `*` 表示只清背景。
func (s *Scene) Stage(name string, x, y int64) {
	var bg *BgSlot
	if name != "" && name != "*" {
		bg = &BgSlot{Name: s.fxName(name, imagefx.LayerBackground, nil), WinX: x, WinY: y}
	}
	s.StageLayers(bg, nil, nil, "")
}

// LayerFX 按当前 `.screen` / `.overlay` / `.HSVfilter` 组出一张图层的滤镜。
func (s *Scene) LayerFX(kind imagefx.LayerKind, stand *format.StandFilter) imagefx.LayerFx {
	f := s.Filters
	slot := 0
	switch kind {
	case imagefx.LayerForeground:
		slot = 0
	case imagefx.LayerBackground:
		slot = 1
	case imagefx.LayerStand:
		slot = 2
	}
	var sat, val int32
	switch kind {
	case imagefx.LayerForeground:
		// 前景不做 HSV。
	case imagefx.LayerBackground:
		sat, val = int32(f.HSV[1]), int32(f.HSV[2])
	case imagefx.LayerStand:
		sat, val = int32(f.HSV[4]), int32(f.HSV[5])
	}
	overlay := f.Overlay[slot]
	if stand != nil {
		if stand.HSV != nil {
			sat, val = stand.HSV[1], stand.HSV[2]
		}
		if stand.Overlay != nil {
			overlay = *stand.Overlay
		}
	}
	return imagefx.LayerFx{Kind: kind, Sat: sat, Val: val, Overlay: overlay, Screen: f.Screen[slot]}
}

func (s *Scene) fxName(name string, kind imagefx.LayerKind, stand *format.StandFilter) string {
	return imagefx.Decorate(name, s.LayerFX(kind, stand))
}

// StageNative 应用一条解析好的原生 stage 指令。
func (s *Scene) StageNative(native *format.NativeStage) {
	if native == nil {
		return
	}
	var bg *BgSlot
	if native.Background != nil {
		b := native.Background
		bg = &BgSlot{Name: s.fxName(b.Resource, imagefx.LayerBackground, nil), WinX: int64(b.X), WinY: int64(b.Y)}
	}
	stands := make([]SceneStand, 0, len(native.Stands))
	for i := range native.Stands {
		st := native.Stands[i]
		stands = append(stands, SceneStand{
			Resource: s.fxName(st.Resource, imagefx.LayerStand, st.Filter),
			X:        st.Position,
			YOff:     st.ResourceParameter,
			Z:        int64(i),
			Alpha:    255,
			Visible:  true,
		})
	}
	var fgLayers []string
	for _, layer := range []*string{
		native.Foreground.Main, native.Foreground.Second,
		native.Foreground.Third, native.Foreground.Plus,
	} {
		if layer != nil {
			fgLayers = append(fgLayers, s.fxName(*layer, imagefx.LayerForeground, nil))
		}
	}
	prefix := ""
	if native.Foreground.Prefix != nil {
		prefix = s.fxName(*native.Foreground.Prefix, imagefx.LayerForeground, nil)
	}
	s.StageLayers(bg, stands, fgLayers, prefix)
}

// StageLayers 提交一整组舞台图层，并把旧画面留作转场。
func (s *Scene) StageLayers(newBg *BgSlot, stands []SceneStand, fgLayers []string, fgPrefix string) {
	s.FinishScroll()
	s.CgAnim = nil
	oldStage := s.StageSnapshot()
	pending := s.PendingChars
	s.PendingChars = map[int64]*PendingChar{}
	newActive := make(map[int64]SceneStand)
	for _, id := range sortedPendingKeys(pending) {
		pc := pending[id]
		if pc.Resource == nil && pc.Movie == nil {
			continue
		}
		stand := SceneStand{
			X:       pc.X,
			YOff:    pc.YOff,
			Z:       id,
			Alpha:   pc.Alpha,
			Visible: pc.Visible,
			Movie:   cloneString(pc.Movie),
			Seq:     cloneFrameSeq(pc.Seq),
		}
		if pc.Resource != nil {
			stand.Resource = *pc.Resource
		}
		if pc.ZOverride != nil {
			stand.Z = *pc.ZOverride
		}
		newActive[id] = stand
		stands = append(stands, stand.Clone())
	}
	sort.SliceStable(stands, func(i, j int) bool { return stands[i].Z < stands[j].Z })
	s.ActiveChars = newActive
	s.NamedLayers.commit()
	// VM 只会在 finish_transition 丢掉 prev_stage 之后重新下发 WScroll2。
	s.resumeWalk = s.Walk != nil && s.Bg != nil && EqualBg(s.Bg, newBg)
	s.Bg = cloneBg(newBg)
	s.Stands = stands
	s.FgLayers = fgLayers
	s.FgPrefix = fgPrefix
	s.Rotation = nil
	s.FgX = 0
	s.FgY = 0
	s.beginTransition(oldStage, false)
}

func cloneString(v *string) *string {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

func cloneFrameSeq(v *FrameSeq) *FrameSeq {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

// ClipInTransition 报告某个图名是否仍属于旧舞台（转场结束前两侧都画）。
func (s *Scene) ClipInTransition(key string) bool {
	old := s.PrevStage
	if old == nil {
		return false
	}
	if containsString(old.FgLayers, key) {
		return true
	}
	if old.FgPrefix != "" && old.FgPrefix == key {
		return true
	}
	if old.Bg != nil && old.Bg.Name == key {
		return true
	}
	for _, st := range old.Stands {
		if st.Visible && st.Movie == nil && st.Resource == key {
			return true
		}
	}
	return false
}

func containsString(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// StageSnapshot 返回当前舞台的图层快照。
func (s *Scene) StageSnapshot() StageLayers {
	return StageLayers{
		Bg:       cloneBg(s.Bg),
		Stands:   s.VisibleStands(),
		FgLayers: append([]string(nil), s.FgLayers...),
		FgPrefix: s.FgPrefix,
		FgX:      s.FgX,
		FgY:      s.FgY,
	}
}

func (s *Scene) beginTransition(old StageLayers, namedUpdate bool) {
	standsChanged := !standsEqual(old.Stands, s.VisibleStands())
	if namedUpdate && !standsChanged {
		return
	}
	changed := standsChanged || !EqualBg(old.Bg, s.Bg) ||
		!stringSlicesEqual(old.FgLayers, s.FgLayers) || old.FgPrefix != s.FgPrefix
	oldHasContent := old.Bg != nil || len(old.Stands) > 0 || len(old.FgLayers) > 0 || old.FgPrefix != ""
	if s.Tr.Frames > 0 && oldHasContent && changed {
		duration := TransitionDurationTicks(s.Tr.Kind, s.Tr.Frames)
		s.PrevBg = cloneBg(old.Bg)
		oldCopy := old
		s.PrevStage = &oldCopy
		s.ActiveTr = &ActiveTr{Spec: TrSpec{Kind: s.Tr.Kind, Mask: s.Tr.Mask, Frames: duration}}
		return
	}
	s.PrevBg = nil
	s.PrevStage = nil
	s.ActiveTr = nil
}

// combinedStands 把基础立绘与命名层按 z 稳定排序合并。
func combinedStands(base, named []SceneStand) []SceneStand {
	stands := make([]SceneStand, 0, len(base)+len(named))
	for _, st := range base {
		stands = append(stands, st.Clone())
	}
	for _, st := range named {
		stands = append(stands, st.Clone())
	}
	sort.SliceStable(stands, func(i, j int) bool { return stands[i].Z < stands[j].Z })
	return stands
}

// VisibleStands 返回上屏顺序的全部立绘（基础 + 命名 + 活动角色）。
func (s *Scene) VisibleStands() []SceneStand {
	combined := combinedStands(s.Stands, s.NamedLayers.Visible)
	for _, id := range sortedInt64Keys(s.ActiveChars) {
		active := s.ActiveChars[id]
		duplicate := false
		for _, st := range s.Stands {
			if st.Resource == active.Resource && st.Z == active.Z {
				duplicate = true
				break
			}
		}
		if !duplicate {
			combined = append(combined, active.Clone())
		}
	}
	sort.SliceStable(combined, func(i, j int) bool { return combined[i].Z < combined[j].Z })
	return combined
}

// NamedLayer 执行一条 @define/@load/@moveofs/@finish/@finishall/@update 指令。
func (s *Scene) NamedLayer(command *format.NamedLayerCommand) {
	if command == nil {
		return
	}
	if s.NamedLayers.Pending == nil {
		s.NamedLayers.Pending = map[string]SceneStand{}
	}
	switch command.Tag {
	case format.NamedDefine:
		var pos [2]int32
		if command.Position != nil {
			pos = *command.Position
		}
		x := pos[0]
		if command.KeepX {
			if prev, ok := s.NamedLayers.Pending[command.Name]; ok {
				x = prev.X
			}
		}
		y := pos[1]
		s.NamedLayers.Pending[command.Name] = SceneStand{
			X:       x,
			YOff:    satNegI32(y),
			Z:       command.Z,
			Alpha:   255,
			Visible: true,
		}
	case format.NamedLoad:
		layer, ok := s.NamedLayers.Pending[command.Name]
		if !ok {
			return
		}
		if command.File == "*" {
			layer.Resource = ""
		} else {
			layer.Resource = command.File
		}
		layer.Movie = nil
		if command.Position != nil {
			layer.X = command.Position[0]
			layer.YOff = satNegI32(command.Position[1])
		}
		s.NamedLayers.Pending[command.Name] = layer
	case format.NamedMoveOfs:
		layer, ok := s.NamedLayers.Pending[command.Name]
		if !ok {
			return
		}
		endX := satAddI32(layer.X, command.Dx)
		endY := satSubI32(layer.YOff, command.Dy)
		if command.Duration == 0 {
			layer.X = endX
			layer.YOff = endY
			if command.TargetAlpha != nil {
				layer.Alpha = *command.TargetAlpha
			}
			s.NamedLayers.Pending[command.Name] = layer
			s.NamedLayers.commit()
			return
		}
		target := layerTarget{Kind: layerTargetNamed, Name: command.Name}
		kept := s.layerAnims[:0]
		for _, a := range s.layerAnims {
			if !a.Target.equal(target) {
				kept = append(kept, a)
			}
		}
		s.layerAnims = kept
		dur := command.Duration
		if dur < 1 {
			dur = 1
		}
		s.layerAnims = append(s.layerAnims, layerMoveAnim{
			Target:     target,
			StartX:     layer.X,
			StartY:     layer.YOff,
			EndX:       endX,
			EndY:       endY,
			StartAlpha: layer.Alpha,
			EndAlpha:   command.TargetAlpha,
			Duration:   dur,
		})
	case format.NamedFinish:
		delete(s.NamedLayers.Pending, command.Name)
		target := layerTarget{Kind: layerTargetNamed, Name: command.Name}
		kept := s.layerAnims[:0]
		for _, a := range s.layerAnims {
			if !a.Target.equal(target) {
				kept = append(kept, a)
			}
		}
		s.layerAnims = kept
	case format.NamedFinishAll:
		s.NamedLayers.Pending = map[string]SceneStand{}
		kept := s.layerAnims[:0]
		for _, a := range s.layerAnims {
			if a.Target.Kind != layerTargetNamed {
				kept = append(kept, a)
			}
		}
		s.layerAnims = kept
	case format.NamedUpdate:
		// @update 与 .stage 都会提交脚本预设的立绘。动画逐帧提交仍直接用 commit。
		oldStage := s.StageSnapshot()
		s.NamedLayers.commit()
		s.beginTransition(oldStage, true)
	}
}

// ---------------------------------------------------------------- 立绘

func (s *Scene) pendingEntry(key int64) *PendingChar {
	if s.PendingChars == nil {
		s.PendingChars = map[int64]*PendingChar{}
	}
	entry, ok := s.PendingChars[key]
	if !ok || entry == nil {
		v := DefaultPendingChar()
		entry = &v
		s.PendingChars[key] = entry
	}
	return entry
}

// ensureActive 保证活动立绘表可写（零值 Scene 也能用）。
func (s *Scene) ensureActive() {
	if s.ActiveChars == nil {
		s.ActiveChars = map[int64]SceneStand{}
	}
}

// CharLoad 是 `.char load <id> <file>`。
func (s *Scene) CharLoad(id int64, file string) {
	s.CharLoadEx(id, file, nil)
}

// CharLoadEx 是带可选坐标的 `.char load`。
func (s *Scene) CharLoadEx(id int64, file string, position *[2]int32) {
	key := absI64(id)
	entry := s.pendingEntry(key)
	if file != "*" {
		v := file
		entry.Resource = &v
	} else {
		entry.Resource = nil
	}
	entry.Movie = nil
	entry.Seq = nil
	if position != nil {
		entry.X = position[0]
		entry.YOff = satNegI32(position[1])
	}
}

// CharPos 是 `.char pos <id> <x> <y>`。
func (s *Scene) CharPos(id int64, x, y int64) {
	key := absI64(id)
	entry := s.pendingEntry(key)
	entry.X = int32(x)
	entry.YOff = int32(-y)
}

// CharKeep 把已上屏的立绘复制回 pending，供下一次 `.stage` 保留。
func (s *Scene) CharKeep(id int64) {
	key := absI64(id)
	active, ok := s.ActiveChars[key]
	if !ok {
		return
	}
	if s.PendingChars == nil {
		s.PendingChars = map[int64]*PendingChar{}
	}
	pc := PendingChar{
		X:         active.X,
		YOff:      active.YOff,
		ZOverride: &active.Z,
		Alpha:     active.Alpha,
		Visible:   active.Visible,
		Movie:     cloneString(active.Movie),
		Seq:       cloneFrameSeq(active.Seq),
	}
	if active.Resource != "" {
		r := active.Resource
		pc.Resource = &r
	}
	s.PendingChars[key] = &pc
}

// CharOrder2 设置立绘的 z。
func (s *Scene) CharOrder2(id, z int64) {
	key := absI64(id)
	entry := s.pendingEntry(key)
	entry.ZOverride = &z
	if active, ok := s.ActiveChars[key]; ok {
		active.Z = z
		s.ActiveChars[key] = active
	}
}

// CharAvailable 立即把 pending 立绘上屏。
func (s *Scene) CharAvailable(id int64) {
	key := absI64(id)
	pc, ok := s.PendingChars[key]
	if !ok || pc == nil || (pc.Resource == nil && pc.Movie == nil) {
		return
	}
	s.ensureActive()
	stand := SceneStand{
		X:       pc.X,
		YOff:    pc.YOff,
		Z:       key,
		Alpha:   pc.Alpha,
		Visible: pc.Visible,
		Movie:   cloneString(pc.Movie),
		Seq:     cloneFrameSeq(pc.Seq),
	}
	if pc.Resource != nil {
		stand.Resource = *pc.Resource
	}
	if pc.ZOverride != nil {
		stand.Z = *pc.ZOverride
	}
	s.ActiveChars[key] = stand
}

// CharSeq 控制 `.char seq` 连号帧动画。
func (s *Scene) CharSeq(id int64, play bool, count, fps int64) {
	key := absI64(id)
	if !play {
		if entry, ok := s.PendingChars[key]; ok && entry != nil && entry.Seq != nil {
			entry.Seq.Playing = false
		}
		if active, ok := s.ActiveChars[key]; ok && active.Seq != nil {
			active.Seq.Playing = false
		}
		return
	}
	entry := s.pendingEntry(key)
	// 同参数重复下达时原程序不重启（0x411d0c 比较帧数、速度后跳过）。
	if entry.Seq != nil && entry.Seq.Count == count && entry.Seq.FPS == fps {
		entry.Seq.Playing = true
		return
	}
	if entry.Resource == nil {
		return
	}
	seq, ok := NewFrameSeqFromResource(*entry.Resource, count, fps)
	if ok {
		v := seq
		entry.Seq = &v
	}
}

// tickFrameSeqs 推进所有 `.char seq` 动画，换帧时同步改写已上屏立绘的文件名。
func (s *Scene) tickFrameSeqs() {
	for _, key := range sortedInt64Keys(s.ActiveChars) {
		active := s.ActiveChars[key]
		if active.Seq == nil {
			continue
		}
		next, changed := active.Seq.Tick()
		if !changed {
			continue
		}
		old := active.Resource
		active.Resource = next
		s.ActiveChars[key] = active
		for i := range s.Stands {
			if s.Stands[i].Z == active.Z && s.Stands[i].Resource == old {
				s.Stands[i].Resource = next
				s.Stands[i].Seq = cloneFrameSeq(active.Seq)
			}
		}
	}
}

// CharMovie 绑定图层内的影片；空名或 `*` 清除。
func (s *Scene) CharMovie(target, file string) {
	var movie *string
	if file != "" && file != "*" {
		v := file
		movie = &v
	}
	if name, ok := strings.CutPrefix(target, "@@"); ok {
		layer, found := s.NamedLayers.Pending[name]
		if found {
			layer.Movie = cloneString(movie)
			s.NamedLayers.Pending[name] = layer
		}
		return
	}
	if name, ok := strings.CutPrefix(target, "@"); ok {
		layer, found := s.NamedLayers.Pending[name]
		if found {
			layer.Movie = cloneString(movie)
			s.NamedLayers.Pending[name] = layer
		}
		return
	}
	id, err := strconv.ParseInt(target, 10, 64)
	if err != nil {
		return
	}
	key := absI64(id)
	s.pendingEntry(key).Movie = cloneString(movie)
	if active, ok := s.ActiveChars[key]; ok {
		active.Movie = cloneString(movie)
		s.ActiveChars[key] = active
	}
}

// CharBlendrate 设置图层透明度。
func (s *Scene) CharBlendrate(target string, rate uint8) {
	if name, ok := strings.CutPrefix(target, "@@"); ok {
		s.namedBlendrate(name, rate)
		return
	}
	if name, ok := strings.CutPrefix(target, "@"); ok {
		s.namedBlendrate(name, rate)
		return
	}
	id, err := strconv.ParseInt(target, 10, 64)
	if err != nil {
		return
	}
	key := absI64(id)
	s.pendingEntry(key).Alpha = rate
	if active, ok := s.ActiveChars[key]; ok {
		active.Alpha = rate
		s.ActiveChars[key] = active
	}
}

func (s *Scene) namedBlendrate(name string, rate uint8) {
	layer, ok := s.NamedLayers.Pending[name]
	if !ok {
		return
	}
	layer.Alpha = rate
	s.NamedLayers.Pending[name] = layer
	s.NamedLayers.commit()
}

// CharVisible 设置图层可见性。
func (s *Scene) CharVisible(target string, visible bool) {
	if name, ok := strings.CutPrefix(target, "@@"); ok {
		s.namedVisible(name, visible)
		return
	}
	if name, ok := strings.CutPrefix(target, "@"); ok {
		s.namedVisible(name, visible)
		return
	}
	id, err := strconv.ParseInt(target, 10, 64)
	if err != nil {
		return
	}
	key := absI64(id)
	s.pendingEntry(key).Visible = visible
	if active, ok := s.ActiveChars[key]; ok {
		active.Visible = visible
		s.ActiveChars[key] = active
	}
}

func (s *Scene) namedVisible(name string, visible bool) {
	layer, ok := s.NamedLayers.Pending[name]
	if !ok {
		return
	}
	layer.Visible = visible
	s.NamedLayers.Pending[name] = layer
	s.NamedLayers.commit()
}

// CharMoveofs 平移立绘并可选改透明度；有动画时登记补间。
func (s *Scene) CharMoveofs(id int64, dx, dy int32, duration uint32, targetAlpha *uint8) {
	key := absI64(id)
	active, ok := s.ActiveChars[key]
	if !ok {
		if pc, found := s.PendingChars[key]; found && pc != nil {
			pc.X = satAddI32(pc.X, dx)
			pc.YOff = satSubI32(pc.YOff, dy)
			if targetAlpha != nil {
				pc.Alpha = *targetAlpha
			}
		}
		return
	}
	endX := satAddI32(active.X, dx)
	endY := satSubI32(active.YOff, dy)
	if duration == 0 {
		active.X = endX
		active.YOff = endY
		if targetAlpha != nil {
			active.Alpha = *targetAlpha
		}
		s.ActiveChars[key] = active
		return
	}
	target := layerTarget{Kind: layerTargetChar, Char: key}
	kept := s.layerAnims[:0]
	for _, a := range s.layerAnims {
		if !a.Target.equal(target) {
			kept = append(kept, a)
		}
	}
	s.layerAnims = kept
	dur := duration
	if dur < 1 {
		dur = 1
	}
	s.layerAnims = append(s.layerAnims, layerMoveAnim{
		Target:     target,
		StartX:     active.X,
		StartY:     active.YOff,
		EndX:       endX,
		EndY:       endY,
		StartAlpha: active.Alpha,
		EndAlpha:   targetAlpha,
		Duration:   dur,
	})
}

// ---------------------------------------------------------------- 卷轴/转场

// SetTransition 设置下一次舞台变更使用的转场；mask 为空表示不用遮罩。
func (s *Scene) SetTransition(kind int64, mask string, frames uint32) {
	s.Tr = TrSpec{Kind: kind, Mask: mask, Frames: frames}
}

// FinishTransition 立即结束转场。
func (s *Scene) FinishTransition() {
	s.ActiveTr = nil
	s.PrevBg = nil
	s.PrevStage = nil
}

// SetPanel 是 `.panel <模式>` 的面板切换（speed 非正时用 16）。
func (s *Scene) SetPanel(mode, speed int64) bool {
	return s.SetPanelWithOverride(mode, speed, "")
}

// SetPanelWithOverride 是带覆盖图的版本；模式与覆盖图都没变时返回 false。
func (s *Scene) SetPanelWithOverride(mode, speed int64, overrideImg string) bool {
	if s.PanelMode == mode && s.PanelOverride == overrideImg {
		return false
	}
	speed32 := uint32(16)
	if speed > 0 {
		speed32 = uint32(speed)
	}
	from := s.PanelMode
	s.PanelMode = mode
	s.PanelOverride = overrideImg
	s.PanelTr = &PanelTr{From: from, To: mode, Speed: speed32}
	return true
}

// PanelAlpha 是面板过渡的当前 alpha 0..1。
func (s *Scene) PanelAlpha() float32 {
	if s.PanelTr == nil {
		return 1
	}
	var v uint32
	if s.PanelTr.Speed == 0 || s.PanelTr.T > 255/s.PanelTr.Speed {
		v = 255
	} else {
		v = s.PanelTr.T * s.PanelTr.Speed
	}
	return float32(v) / 255
}

// FinishPanelTransition 立即结束面板过渡。
func (s *Scene) FinishPanelTransition() { s.PanelTr = nil }

// ScrollXf 开始 `.scrollXF`；duration 是 100 Hz tick 数（Perseus 0x402a3c）。
func (s *Scene) ScrollXf(xf *format.ScrollXf) {
	if xf == nil {
		return
	}
	ticks := xf.Duration
	if ticks < 1 {
		ticks = 1
	}
	if ticks > int64(^uint32(0)) {
		ticks = int64(^uint32(0))
	}
	s.setWin(&xf.BgX0, &xf.BgY0)
	s.FgX = xf.FgX0
	s.FgY = xf.FgY0
	s.Scroll = &ScrollAnim{
		Kind:  ScrollXF,
		BgX0:  xf.BgX0,
		BgY0:  xf.BgY0,
		BgX1:  xf.BgX1,
		BgY1:  xf.BgY1,
		FgX0:  xf.FgX0,
		FgY0:  xf.FgY0,
		FgX1:  xf.FgX1,
		FgY1:  xf.FgY1,
		Mode:  xf.Mode,
		Ticks: uint32(ticks),
	}
}

// ScrollVH 开始竖向或横向卷轴。
func (s *Scene) ScrollVH(vertical bool, target, speed int64) {
	x, y := s.win()
	if vertical {
		s.Scroll = &ScrollAnim{Kind: ScrollVertical, Src: y, Target: target, Speed: speed}
	} else {
		s.Scroll = &ScrollAnim{Kind: ScrollHorizontal, Src: x, Target: target, Speed: speed}
	}
}

// ScrollXY 开始二维卷轴。
func (s *Scene) ScrollXY(tx, ty, speed int64) {
	x, y := s.win()
	s.Scroll = &ScrollAnim{Kind: ScrollXY, SrcX: x, SrcY: y, TargetX: tx, TargetY: ty, Speed: speed}
}

// EndScroll 对应 `.endscroll`；flag 为真时立即跳到终点。
func (s *Scene) EndScroll(flag bool) bool {
	if s.Scroll == nil {
		return false
	}
	if flag {
		s.FinishScroll()
	}
	return true
}

// FinishScroll 结束卷轴并落到终点。
func (s *Scene) FinishScroll() {
	if s.Scroll == nil {
		return
	}
	sa := *s.Scroll
	s.Scroll = nil
	bgX, bgY := s.win()
	switch sa.Kind {
	case ScrollVertical:
		s.setWin(&bgX, &sa.Target)
	case ScrollHorizontal:
		s.setWin(&sa.Target, &bgY)
	case ScrollXY:
		s.setWin(&sa.TargetX, &sa.TargetY)
	case ScrollXF:
		s.setWin(&sa.BgX1, &sa.BgY1)
		s.FgX = sa.FgX1
		s.FgY = sa.FgY1
	}
}

func (s *Scene) win() (int64, int64) {
	if s.Bg != nil {
		return s.Bg.WinX, s.Bg.WinY
	}
	return 0, 0
}

func (s *Scene) setWin(x, y *int64) {
	if s.Bg == nil {
		return
	}
	if x != nil {
		s.Bg.WinX = *x
	}
	if y != nil {
		s.Bg.WinY = *y
	}
}

// ShakeScreen 是 `.shakeScreen 模式 幅度 时长`。
//
// 模式取首字母（ef first 0x4d9bf0 的跳转表）：Z 缩放、V 竖、H 横、O 旋转，
// 其它（R、数字等）随机方向。时长取绝对值；随机模式下时长不为正时改用
// 九个方向（含不动）随机。
func (s *Scene) ShakeScreen(mode string, amt, dur int64) {
	kind := ShakeRandom
	if len(mode) > 0 {
		b := mode[0]
		if b >= 'a' && b <= 'z' {
			b -= 'a' - 'A'
		}
		switch b {
		case 'Z':
			kind = ShakeZoom
		case 'V':
			kind = ShakeVertical
		case 'H':
			kind = ShakeHorizontal
		case 'O':
			kind = ShakeRotate
		}
	}
	nine := kind == ShakeRandom && dur <= 0
	var dx, dy float32
	switch {
	case kind == ShakeRandom && nine:
		dx, dy = randomShakeDirection9(amt)
	case kind == ShakeRandom:
		dx, dy = randomShakeDirection(amt)
	case kind == ShakeZoom || kind == ShakeRotate:
	case kind == ShakeVertical:
		dy = float32(amt)
	case kind == ShakeHorizontal:
		dx = float32(amt)
	}
	angle := float32(0)
	if kind == ShakeRotate {
		angle = randomShakeAngle(amt)
	}
	s.Shake = &Shake{
		mode: kind,
		Amt:  amt,
		// 0x4d9c8f / 0x5353a0：单位 10ms，与 100Hz 的 VM 调度器一致。
		TicksLeft: satAbsI64(dur),
		DX:        dx,
		DY:        dy,
		zoomed:    kind == ShakeZoom,
		nine:      nine,
		Angle:     angle,
	}
}

// FinishShake 立即结束震屏。
func (s *Scene) FinishShake() { s.Shake = nil }

// ShakeClickSkippable 报告震屏是否可被点击跳过（缩放不可跳过）。
func (s *Scene) ShakeClickSkippable() bool {
	return s.Shake != nil && s.Shake.mode != ShakeZoom
}

// randomShakeDirection9 是模式 13：九个方向（含原地）等概率（ef first 0x4e14d5）。
func randomShakeDirection9(amt int64) (float32, float32) {
	a := float32(amt)
	dirs := [9][2]float32{
		{0, 0}, {0, -1}, {0, 1}, {1, 0}, {1, -1}, {1, 1}, {-1, 0}, {-1, -1}, {-1, 1},
	}
	d := dirs[sceneRand.next()%9]
	return d[0] * a, d[1] * a
}

// randomShakeAngle 是模式 9：在 [-amt, amt) 度里随机取角度再换成弧度
// （ef first 0x4e2b73）。
func randomShakeAngle(amt int64) float32 {
	u := unsignedAbs64(amt)
	if u < 1 {
		u = 1
	}
	if u > uint64(maxI32) {
		u = uint64(maxI32)
	}
	a := int64(u)
	deg := int64(sceneRand.next())%(2*a) - a
	return float32(deg%180) / 180 * float32(3.141592653589793)
}

// randomShakeDirection 是模式 8：八个方向随机。
func randomShakeDirection(amt int64) (float32, float32) {
	a := float32(amt)
	switch sceneRand.next() % 8 {
	case 0:
		return a, a
	case 1:
		return a, 0
	case 2:
		return -a, -a
	case 3:
		return -a, 0
	case 4:
		return a, -a
	case 5:
		return 0, -a
	case 6:
		return -a, a
	default:
		return 0, a
	}
}

// ---------------------------------------------------------------- 特效命令

// StartFirefly 启动默认前缀的萤火虫。
func (s *Scene) StartFirefly(count, life int64) {
	s.StartFireflyPrefix("Firefly", count, life)
}

// StartFireflyPrefix 启动指定图片前缀的萤火虫。
func (s *Scene) StartFireflyPrefix(prefix string, count, life int64) {
	s.Firefly = NewFireflyWithPrefix(prefix, count, life)
}

// FadeoutEffect 让 `.effect` 槽位的特效淡出。
func (s *Scene) FadeoutEffect() {
	if s.Firefly != nil {
		s.Firefly.FadingOut = true
	}
	if s.EffectSnow != nil {
		s.EffectSnow.FadingOut = true
	}
	if s.Snow2 != nil {
		s.Snow2.Fadeout()
	}
	if s.EffectCutin != nil {
		s.EffectCutin.Fadeout()
	}
}

// StartWalk 开始（或恢复）卷轴。
func (s *Scene) StartWalk(next WalkScroll) {
	var previous *WalkScroll
	if s.Walk != nil && s.resumeWalk && s.Walk.SameMotion(&next) {
		w := *s.Walk
		previous = &w
	}
	s.EndEffect()
	if previous != nil {
		s.Walk = previous
	} else {
		n := next
		s.Walk = &n
	}
}

// EndEffect 清空 `.effect` 槽位（不动 `.effect2` 的雪）。
func (s *Scene) EndEffect() {
	s.resumeWalk = false
	s.crossFade = nil
	s.Firefly = nil
	s.Walk = nil
	s.EffectCutin = nil
	s.EffectSnow = nil
	s.Snow2 = nil
}

// StartEffectSnow 是 `.effect Snow` / `.effect SnowH`：50 片雪。
func (s *Scene) StartEffectSnow() {
	s.EndEffect()
	s.EffectSnow = NewSnowEffect(50)
}

// StartSnow2 启动 Snow2 效果；同类且未淡出时只更新数量。
func (s *Scene) StartSnow2(effect Snow2Effect) {
	if s.Snow2 != nil && s.Snow2.SameKind(&effect) && !s.Snow2.Fading {
		s.Snow2.Target = effect.Target
		return
	}
	s.EndEffect()
	e := effect
	s.Snow2 = &e
}

// SkipEffects 报告本帧是否处于快进。
func (s *Scene) SkipEffects() bool { return s.Skipping }

// StartEffectCutin 启动 `.effect Cutin`。
func (s *Scene) StartEffectCutin(cutin EffectCutin) {
	s.EndEffect()
	c := cutin
	s.EffectCutin = &c
}

// StartSnow 是 `.effect2` 的雪（48 片）。
func (s *Scene) StartSnow() {
	s.Snow = NewSnowEffect(48)
}

// FadeoutSnow 让 `.effect2` 的雪淡出。
func (s *Scene) FadeoutSnow() {
	if s.Snow != nil {
		s.Snow.FadingOut = true
	}
}

// EndEffect2 清空 `.effect2` 的雪。
func (s *Scene) EndEffect2() { s.Snow = nil }

// StartBackgroundCrossFade 启动背景循环交叉淡化（对应 `.effect` 的
// 图名列表、步长与间隔）；参数非法时返回 false 且不改现有状态。
func (s *Scene) StartBackgroundCrossFade(list string, step, interval int64) bool {
	cf := ParseBackgroundCrossFade(list, step, interval)
	if cf == nil {
		return false
	}
	s.crossFade = cf
	return true
}

// BackgroundCrossFade 返回当前的背景交叉淡化（只读）。
func (s *Scene) BackgroundCrossFade() *BackgroundCrossFade { return s.crossFade }

// SetFrame 是 `.frame <图>`；空名或 `*` 清除。
func (s *Scene) SetFrame(file string) {
	if file == "" || file == "*" {
		s.Frame = ""
		return
	}
	s.Frame = file
}

// SetFinderCounter 是 `.set finderCounter = N`（N 为秒）。
func (s *Scene) SetFinderCounter(seconds int64) {
	s.Finder.SetSeconds(seconds)
	s.FinderWritten = s.Finder.Seconds()
}

// SetWScroll2Ratio 是 `.set wscroll2Ratio = N`：小于 1 时回到默认 5。
func (s *Scene) SetWScroll2Ratio(ratio int64) {
	if ratio >= 1 {
		s.Wscroll2Ratio = ratio
		return
	}
	s.Wscroll2Ratio = 5
}

// CutinCommand 派发 `.cutin load|present|release <图>` 与 `.cutin releaseall`。
func (s *Scene) CutinCommand(c *format.Cutin, exists func(string) bool) {
	if c == nil {
		return
	}
	switch c.Tag {
	case format.CutinLoad:
		s.Cutin.Load(c.Name, exists)
	case format.CutinPresent:
		s.Cutin.Present(c.Name, exists)
	case format.CutinRelease:
		s.Cutin.Release(c.Name)
	case format.CutinReleaseAll:
		s.Cutin.ReleaseAll()
	}
}

// ---------------------------------------------------------------- 每帧推进

// Tick 前进一个 100 Hz 舞台 tick。
func (s *Scene) Tick() {
	if s.crossFade != nil {
		s.crossFade.tick()
	}
	s.tickFrameSeqs()
	s.tickLayerAnims()
	if !s.MsgTypePaused && s.Message != nil {
		s.Message.typeTick()
	}
	if s.ActiveTr != nil {
		s.ActiveTr.T++
		if s.ActiveTr.T >= s.ActiveTr.Spec.Frames {
			s.ActiveTr = nil
			s.PrevBg = nil
			s.PrevStage = nil
		}
	}
	if s.PanelTr != nil {
		s.PanelTr.T = satAddU32(s.PanelTr.T, 1)
		if s.PanelTr.Speed == 0 || s.PanelTr.T >= 256/s.PanelTr.Speed {
			s.PanelTr = nil
		}
	}
	s.tickScroll()
	s.tickShake()
	if s.EffectTick {
		if s.Firefly != nil && !s.Firefly.Tick() {
			s.Firefly = nil
		}
		if s.Snow != nil && !s.Snow.Tick() {
			s.Snow = nil
		}
		if s.EffectSnow != nil && !s.EffectSnow.Tick() {
			s.EffectSnow = nil
		}
		if s.Snow2 != nil && !s.Snow2.Tick() {
			s.Snow2 = nil
		}
	}
	if s.EffectCutin != nil {
		if sound, ok := s.EffectCutin.Tick(); ok {
			s.PendingSounds = append(s.PendingSounds, sound)
		}
		if s.EffectCutin.Finished() {
			s.EffectCutin = nil
		}
	}
	if s.Frame == FinderFrame {
		s.Finder.Tick()
	}
	if s.Rotation != nil {
		s.Rotation.Tick(s.Skipping)
	}
	if s.EffectTick && s.Walk != nil {
		s.Walk.Tick()
	}
}

func (s *Scene) tickLayerAnims() {
	if len(s.layerAnims) == 0 {
		return
	}
	namedDirty := false
	i := 0
	for i < len(s.layerAnims) {
		anim := &s.layerAnims[i]
		anim.Elapsed = satAddU32(anim.Elapsed, 1)
		frac := float32(anim.Elapsed) / float32(maxU32(anim.Duration, 1))
		if frac > 1 {
			frac = 1
		}
		dx := float32(anim.EndX - anim.StartX)
		dy := float32(anim.EndY - anim.StartY)
		nx := anim.StartX + f64ToI32(float64(roundF32(dx*frac)))
		ny := anim.StartY + f64ToI32(float64(roundF32(dy*frac)))
		var na *uint8
		if anim.EndAlpha != nil {
			sf := float32(anim.StartAlpha)
			ef := float32(*anim.EndAlpha)
			v := roundF32(sf + (ef-sf)*frac)
			if v < 0 {
				v = 0
			}
			if v > 255 {
				v = 255
			}
			u := uint8(v)
			na = &u
		}
		done := anim.Elapsed >= anim.Duration
		target := anim.Target
		switch target.Kind {
		case layerTargetNamed:
			if layer, ok := s.NamedLayers.Pending[target.Name]; ok {
				layer.X = nx
				layer.YOff = ny
				if na != nil {
					layer.Alpha = *na
				}
				s.NamedLayers.Pending[target.Name] = layer
				namedDirty = true
			}
		case layerTargetChar:
			if active, ok := s.ActiveChars[target.Char]; ok {
				active.X = nx
				active.YOff = ny
				if na != nil {
					active.Alpha = *na
				}
				s.ActiveChars[target.Char] = active
			}
		}
		if done {
			s.layerAnims = append(s.layerAnims[:i], s.layerAnims[i+1:]...)
		} else {
			i++
		}
	}
	if namedDirty {
		s.NamedLayers.commit()
	}
}

func maxU32(a, b uint32) uint32 {
	if a > b {
		return a
	}
	return b
}

func (s *Scene) tickScroll() {
	if s.Scroll == nil {
		return
	}
	sa := *s.Scroll
	nextT := sa.ticks() + 1
	switch sa.Kind {
	case ScrollVertical:
		v := sa.Src + sa.Speed*int64(nextT)/10
		reached := v >= sa.Target
		if sa.Speed <= 0 {
			reached = v <= sa.Target
		}
		if reached {
			s.setWin(nil, &sa.Target)
			s.Scroll = nil
		} else {
			s.setWin(nil, &v)
			sa.T = nextT
			s.Scroll = &sa
		}
	case ScrollHorizontal:
		v := sa.Src + sa.Speed*int64(nextT)/10
		reached := v >= sa.Target
		if sa.Speed <= 0 {
			reached = v <= sa.Target
		}
		if reached {
			s.setWin(&sa.Target, nil)
			s.Scroll = nil
		} else {
			s.setWin(&v, nil)
			sa.T = nextT
			s.Scroll = &sa
		}
	case ScrollXY:
		d := sa.Speed * int64(nextT) / 10
		dx := absI64(sa.TargetX - sa.SrcX)
		dy := absI64(sa.TargetY - sa.SrcY)
		major := maxInt64(dx, dy)
		if major == 0 || d >= major {
			s.setWin(&sa.TargetX, &sa.TargetY)
			s.Scroll = nil
		} else {
			sx := int64(1)
			if sa.TargetX < sa.SrcX {
				sx = -1
			}
			sy := int64(1)
			if sa.TargetY < sa.SrcY {
				sy = -1
			}
			var nx, ny int64
			if dx <= dy {
				nx = sa.SrcX + d*dx/dy*sx
				ny = sa.SrcY + d*sy
			} else {
				nx = sa.SrcX + d*sx
				ny = sa.SrcY + d*dy/dx*sy
			}
			s.setWin(&nx, &ny)
			sa.T = nextT
			s.Scroll = &sa
		}
	case ScrollXF:
		if nextT >= sa.Ticks {
			s.setWin(&sa.BgX1, &sa.BgY1)
			s.FgX = sa.FgX1
			s.FgY = sa.FgY1
			s.Scroll = nil
			return
		}
		// 0x434dec..0x434e27：两个平面用同一缓动，再对绝对坐标取整（0x4cd075）。
		p := float64(nextT) / float64(sa.Ticks)
		frac := p
		switch sa.Mode {
		case 1:
			frac = p * p
		case 2:
			frac = 2*p - p*p
		}
		at := func(a, b int64) int64 {
			return f64ToI64(float64(a) + (float64(b)-float64(a))*frac)
		}
		bx, by := at(sa.BgX0, sa.BgX1), at(sa.BgY0, sa.BgY1)
		s.setWin(&bx, &by)
		s.FgX = at(sa.FgX0, sa.FgX1)
		s.FgY = at(sa.FgY0, sa.FgY1)
		sa.T = nextT
		s.Scroll = &sa
	}
}

func (s *Scene) tickShake() {
	if s.Shake == nil {
		return
	}
	sh := s.Shake
	sh.TicksLeft--
	if sh.TicksLeft <= 0 {
		s.Shake = nil
		return
	}
	sh.dirT++
	if sh.dirT < 3 {
		return
	}
	sh.dirT = 0
	switch sh.mode {
	case ShakeRandom:
		if sh.nine {
			sh.DX, sh.DY = randomShakeDirection9(sh.Amt)
		} else {
			sh.DX, sh.DY = randomShakeDirection(sh.Amt)
		}
	case ShakeRotate:
		sh.Angle = randomShakeAngle(sh.Amt)
	case ShakeVertical:
		sh.DY = -sh.DY
		if sh.DY == 0 {
			sh.DY = float32(sh.Amt)
		}
	case ShakeHorizontal:
		sh.DX = -sh.DX
		if sh.DX == 0 {
			sh.DX = float32(sh.Amt)
		}
	case ShakeZoom:
		sh.zoomed = !sh.zoomed
	}
}

// ---------------------------------------------------------------- 读档

// RebuildFromSystem 从存档变量表恢复舞台（对应 Rust rebuild_from_system）。
//
// 保留原 system key：stage_Tokens、stage_BGFilename/stage_BGX/stage_BGY、
// tr_Method/tr_Mask/tr_Param、panel_Mode、frameFilename/frameParam、
// host_WalkScroll、host_NamedLayers、host_ActiveChars 以及滤镜键。
//
// 兼容边界：原宿主把 NamedLayers/ActiveChars/WalkScroll 以 RON 文本存进
// system 变量。本移植是独立 Go 宿主，复合值优先用 encoding/json（字段名
// 与 serde 字段一致，int64 map 键编码成十进制字符串）；JSON 解析失败时再
// 尝试 ron.go 的 RON 子集解析器，以便读旧 Rust 宿主的存档。两种格式都解析
// 失败才按原行为忽略并保留默认状态。这是宿主私有的存档格式，不是游戏原始
// 存档格式；简单键（stage_BGFilename、tr_Mask、frameParam 等）仍原样兼容。
func RebuildFromSystem(system map[string]string) *Scene {
	get := func(k string) string { return system[k] }
	parseInt := func(k string) int64 {
		v, err := strconv.ParseInt(strings.TrimSpace(get(k)), 10, 64)
		if err != nil {
			return 0
		}
		return v
	}
	s := NewScene()
	s.Filters = StageFiltersFromSystem(system)
	frame := get("frameFilename")
	if frame != "" && frame != "*" {
		s.Frame = frame
	}
	if centis, err := strconv.ParseInt(strings.TrimSpace(get("frameParam")), 10, 64); err == nil && centis >= 0 {
		s.Finder.Centis = centis
		s.FinderWritten = s.Finder.Seconds()
	}
	stageTokens := get("stage_Tokens")
	if stageTokens != "" {
		tokens := strings.Split(stageTokens, " ")
		if native, err := format.ParseNativeStage(tokens); err == nil {
			s.StageNative(native)
			s.ActiveTr = nil
			s.PrevBg = nil
			s.PrevStage = nil
		}
	}
	if s.Bg == nil {
		bg := get("stage_BGFilename")
		if bg != "" && bg != "*" {
			s.Stage(bg, parseInt("stage_BGX"), parseInt("stage_BGY"))
			s.ActiveTr = nil
			s.PrevBg = nil
			s.PrevStage = nil
		}
	}
	mask := get("tr_Mask")
	if mask == "*" {
		mask = ""
	}
	trParam, err := strconv.ParseUint(strings.TrimSpace(get("tr_Param")), 10, 32)
	if err != nil {
		trParam = 0
	}
	s.SetTransition(parseInt("tr_Method"), mask, uint32(trParam))
	s.PanelMode = parseInt("panel_Mode")
	if value, ok := system[WalkScrollSaveKey]; ok {
		if walk, ok := RestoreWalkScroll(value); ok {
			s.Walk = walk
		} else if walk, ok := DecodeWalkScrollRON(value); ok {
			// 旧 Rust 宿主用 serde RON 写 host_WalkScroll。
			w := walk
			s.Walk = &w
		}
	}
	if value, ok := system[NamedLayersSaveKey]; ok {
		var layers NamedLayers
		if err := json.Unmarshal([]byte(value), &layers); err == nil {
			if layers.Pending == nil {
				layers.Pending = map[string]SceneStand{}
			}
			s.NamedLayers = layers
		} else if decoded, ok := DecodeNamedLayersRON(value); ok {
			// 旧 Rust 宿主用 serde RON 写 host_NamedLayers。
			s.NamedLayers = decoded
		}
	}
	if value, ok := system[ActiveCharsSaveKey]; ok {
		var chars map[int64]SceneStand
		if err := json.Unmarshal([]byte(value), &chars); err == nil && chars != nil {
			s.ActiveChars = chars
		} else if decoded, ok := DecodeActiveCharsRON(value); ok {
			// 旧 Rust 宿主用 serde RON 写 host_ActiveChars（BTreeMap<i64, _>）。
			s.ActiveChars = decoded
		}
	}
	return s
}

// EncodeNamedLayers 把命名图层编码成宿主存档值（JSON）。
func EncodeNamedLayers(n NamedLayers) (string, error) {
	b, err := json.Marshal(n)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// DecodeNamedLayers 解析宿主存档值。
func DecodeNamedLayers(value string) (NamedLayers, bool) {
	var n NamedLayers
	if err := json.Unmarshal([]byte(value), &n); err != nil {
		return NamedLayers{}, false
	}
	if n.Pending == nil {
		n.Pending = map[string]SceneStand{}
	}
	return n, true
}

// EncodeActiveChars 把活动立绘图层编码成宿主存档值（JSON）。
func EncodeActiveChars(chars map[int64]SceneStand) (string, error) {
	b, err := json.Marshal(chars)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// DecodeActiveChars 解析宿主存档值。
func DecodeActiveChars(value string) (map[int64]SceneStand, bool) {
	var chars map[int64]SceneStand
	if err := json.Unmarshal([]byte(value), &chars); err != nil || chars == nil {
		return nil, false
	}
	return chars, true
}

// TransitionAlpha 是转场进度 0..1。
func (s *Scene) TransitionAlpha() float32 {
	if s.ActiveTr == nil || s.ActiveTr.Spec.Frames == 0 {
		return 1
	}
	return float32(s.ActiveTr.T) / float32(s.ActiveTr.Spec.Frames)
}

// ShakeOffset 返回震屏平移。
func (s *Scene) ShakeOffset() (float32, float32) {
	if s.Shake == nil {
		return 0, 0
	}
	return s.Shake.DX, s.Shake.DY
}

// ShakeRotation 返回旋转震屏的当前角度（弧度）。
func (s *Scene) ShakeRotation() float32 {
	if s.Shake == nil {
		return 0
	}
	return s.Shake.Angle
}

// ShakeVisual 返回（dx、dy、是否放大、放大内缩量）。
func (s *Scene) ShakeVisual() (float32, float32, bool, float32) {
	if s.Shake == nil {
		return 0, 0, false, 0
	}
	amt := s.Shake.Amt
	if amt < 0 {
		amt = 0
	}
	return s.Shake.DX, s.Shake.DY, s.Shake.zoomed, float32(amt)
}

// TransitionDurationTicks 是原程序 `.transition <kind> <mask> <speed>` 的计时公式
// （100 Hz 舞台时钟，yorino.exe 0x43df8b）：
//
// 每 tick 进度 progress = elapsed_ticks * speed / 10；
// kind == 0（交叉淡化）满值 256（0x43ca5f）→ ceil(2560 / speed) ticks；
// kind == 1（遮罩过渡）满值 512（0x43cd1d）→ ceil(5120 / speed) ticks。
//
// 例如 T 0 40 为 64 ticks（640 ms）、T 0 30 为 86 ticks、T 0 900 为 3 ticks。
func TransitionDurationTicks(kind int64, speed uint32) uint32 {
	if speed == 0 {
		return 0
	}
	target := uint64(2560)
	if kind == 1 {
		target = 5120
	}
	return uint32((target + uint64(speed) - 1) / uint64(speed))
}
