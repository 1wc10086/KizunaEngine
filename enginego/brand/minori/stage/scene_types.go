package stage

import (
	"encoding/json"
	"strconv"
	"strings"

	"kizuna/enginego/brand/minori/text"
)

// BgSlot 是一张背景：图名与窗口取样原点（左上角）。
type BgSlot struct {
	Name string
	WinX int64
	WinY int64
}

// EqualBg 比较两个背景槽（None 与空槽不同）。
func EqualBg(a, b *BgSlot) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// SceneStand 是一个舞台图层（立绘、命名图层或内嵌影片）。
//
// JSON 字段名与 Rust 参考的 serde 输出一致（resource/x/y_off/z/alpha/
// visible/movie/seq），alpha 缺省 255、visible 缺省 true，对应 serde 的
// default 函数。
type SceneStand struct {
	Resource string    `json:"resource"`
	X        int32     `json:"x"`
	YOff     int32     `json:"y_off"`
	Z        int64     `json:"z"`
	Alpha    uint8     `json:"alpha"`
	Visible  bool      `json:"visible"`
	Movie    *string   `json:"movie"`
	Seq      *FrameSeq `json:"seq"`
}

// Clone 深拷贝可变的子结构，对应 Rust 的 Clone。
func (s SceneStand) Clone() SceneStand {
	c := s
	if s.Movie != nil {
		m := *s.Movie
		c.Movie = &m
	}
	if s.Seq != nil {
		q := *s.Seq
		c.Seq = &q
	}
	return c
}

// MarshalJSON 输出完整字段（与 serde 一致，None 为 null）。
func (s SceneStand) MarshalJSON() ([]byte, error) {
	type plain struct {
		Resource string    `json:"resource"`
		X        int32     `json:"x"`
		YOff     int32     `json:"y_off"`
		Z        int64     `json:"z"`
		Alpha    uint8     `json:"alpha"`
		Visible  bool      `json:"visible"`
		Movie    *string   `json:"movie"`
		Seq      *FrameSeq `json:"seq"`
	}
	return json.Marshal(plain{s.Resource, s.X, s.YOff, s.Z, s.Alpha, s.Visible, s.Movie, s.Seq})
}

// UnmarshalJSON 复刻 serde 的 #[serde(default)]：缺 alpha 时为 255，
// 缺 visible 时为 true；其余字段缺省取零值。
func (s *SceneStand) UnmarshalJSON(data []byte) error {
	var aux struct {
		Resource string    `json:"resource"`
		X        int32     `json:"x"`
		YOff     int32     `json:"y_off"`
		Z        int64     `json:"z"`
		Alpha    *uint8    `json:"alpha"`
		Visible  *bool     `json:"visible"`
		Movie    *string   `json:"movie"`
		Seq      *FrameSeq `json:"seq"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*s = SceneStand{
		Resource: aux.Resource,
		X:        aux.X,
		YOff:     aux.YOff,
		Z:        aux.Z,
		Alpha:    255,
		Visible:  true,
		Movie:    aux.Movie,
		Seq:      aux.Seq,
	}
	if aux.Alpha != nil {
		s.Alpha = *aux.Alpha
	}
	if aux.Visible != nil {
		s.Visible = *aux.Visible
	}
	return nil
}

// FrameSeq 是 `.char seq` 的连号逐帧动画状态。
//
// resource 第一帧取自 `.char load` 给的文件名（xxx_0001.png），之后按
// {prefix}{帧号:04}{ext} 换图，帧号从 1 起循环。
type FrameSeq struct {
	Prefix    string  `json:"prefix"`
	Ext       string  `json:"ext"`
	Count     int64   `json:"count"`
	FPS       int64   `json:"fps"`
	Playing   bool    `json:"playing"`
	Frame     int64   `json:"frame"`
	ElapsedMS float64 `json:"elapsed_ms"`
}

// NewFrameSeqFromResource 从文件名主干末尾的 4 位数字推导帧序列；
// 没有 4 位数字返回 false。
func NewFrameSeqFromResource(resource string, count, fps int64) (FrameSeq, bool) {
	dot := strings.LastIndexByte(resource, '.')
	if dot < 0 {
		return FrameSeq{}, false
	}
	stem, ext := resource[:dot], resource[dot:]
	if len(stem) < 4 {
		return FrameSeq{}, false
	}
	digits := stem[len(stem)-4:]
	for i := 0; i < 4; i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return FrameSeq{}, false
		}
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return FrameSeq{}, false
	}
	if count < 1 {
		count = 1
	}
	frame := n - 1
	if frame < 0 {
		frame = 0
	}
	if frame > count-1 {
		frame = count - 1
	}
	if fps < 1 {
		fps = 1
	}
	return FrameSeq{
		Prefix:  stem[:len(stem)-4],
		Ext:     ext,
		Count:   count,
		FPS:     fps,
		Playing: true,
		Frame:   frame,
	}, true
}

// Resource 返回当前帧的图名。
func (s *FrameSeq) Resource() string {
	return s.Prefix + pad4(s.Frame+1) + s.Ext
}

// pad4 是 Rust `{:04}`：至少 4 位，负数时带负号（帧号不会为负）。
func pad4(v int64) string {
	raw := strconv.FormatInt(v, 10)
	for len(raw) < 4 {
		raw = "0" + raw
	}
	return raw
}

// Tick 前进一个 VM 时钟单位（10ms）；换帧时返回新文件名。
func (s *FrameSeq) Tick() (string, bool) {
	if !s.Playing {
		return "", false
	}
	s.ElapsedMS += 1000.0 / float64(DefaultTPS)
	period := 1000.0 / float64(maxI64Or(s.FPS, 1))
	steps := int64((s.ElapsedMS/period + 1e-9))
	if steps < 1 {
		return "", false
	}
	s.ElapsedMS -= float64(steps) * period
	count := maxI64Or(s.Count, 1)
	s.Frame = remEuclid64(s.Frame+steps, count)
	return s.Resource(), true
}

func maxI64Or(v, d int64) int64 {
	if v < d {
		return d
	}
	return v
}

// PendingChar 是尚未上屏的立绘状态。
type PendingChar struct {
	Resource  *string
	X         int32
	YOff      int32
	ZOverride *int64
	Alpha     uint8
	Visible   bool
	Movie     *string
	Seq       *FrameSeq
}

// DefaultPendingChar 对应 Rust PendingChar 的 Default：不透明且可见。
func DefaultPendingChar() PendingChar {
	return PendingChar{Alpha: 255, Visible: true}
}

// NamedLayers 是 @define/@load/@update 维护的命名图层。
//
// pending 是脚本写入的当前值，visible 是最近一次 commit 的可见快照；
// 两者分开是为了让 @update 整批交叉淡化，而不是逐层改 alpha。
type NamedLayers struct {
	Pending map[string]SceneStand `json:"pending"`
	Visible []SceneStand          `json:"visible"`
}

// NamedLayersSaveKey 是宿主存档键，与原程序一致。
const NamedLayersSaveKey = "host_NamedLayers"

// IsEmpty 报告两层都为空。
func (n *NamedLayers) IsEmpty() bool {
	return len(n.Pending) == 0 && len(n.Visible) == 0
}

// commit 把 pending 里真正有内容的图层按名字排序复制到 visible。
// Rust 用 BTreeMap，这里显式排序键以保持同样的顺序。
func (n *NamedLayers) commit() {
	keys := sortedStringKeys(n.Pending)
	visible := make([]SceneStand, 0, len(keys))
	for _, key := range keys {
		layer := n.Pending[key]
		if layer.Resource == "" && layer.Movie == nil {
			continue
		}
		visible = append(visible, layer.Clone())
	}
	n.Visible = visible
}

// StageLayers 是某一时刻舞台图层的快照，用于转场时保留旧画面。
type StageLayers struct {
	Bg       *BgSlot
	Stands   []SceneStand
	FgLayers []string
	FgPrefix string
	FgX      int64
	FgY      int64
}

// TrSpec 是一次转场的规格。
//
// Frames 在 Scene.Tr 里是脚本给的“速度”（每秒进度），进入 ActiveTr 后
// 已换算成 100 Hz 时钟下的持续 tick 数；这与 Rust 参考的字段复用一致。
type TrSpec struct {
	Kind   int64
	Mask   string
	Frames uint32
}

// ActiveTr 是正在播放的转场。
type ActiveTr struct {
	Spec TrSpec
	T    uint32
}

// PanelTr 是消息窗面板切换的淡入淡出。
type PanelTr struct {
	From  int64
	To    int64
	T     uint32
	Speed uint32
}

// MessageState 是消息窗的一段正文。
type MessageState struct {
	MessageNo    uint32
	Speaker      *string
	Body         string
	Voice        *string
	Revealed     int
	CharTimer    uint32
	VisibleTotal int
	IsRead       bool
	CharInterval uint32
	// Pauses 是 `\p` 断点（可见字数），原程序在这里停下等点击再接着显示。
	Pauses []int
	// PauseCursor 是已经点过的断点个数。
	PauseCursor int
}

// MessageSpeedDefault 与 MessageSpeedDiv 对应原程序的消息速度换算。
const (
	MessageSpeedDefault uint32 = 50
	MessageSpeedDiv     uint32 = 5
)

// NewMessage 按原 host 的构造方式建立一段消息：可见字数与 `\p` 断点由
// text 包从正文计算，charInterval 是每个字之间的 tick 数。
func NewMessage(messageNo uint32, speaker *string, body string, voice *string, isRead bool, charInterval uint32) *MessageState {
	return &MessageState{
		MessageNo:    messageNo,
		Speaker:      cloneString(speaker),
		Body:         body,
		Voice:        cloneString(voice),
		VisibleTotal: text.VisibleChars(body),
		IsRead:       isRead,
		CharInterval: charInterval,
		Pauses:       text.PausePoints(body),
	}
}

// AppendText 追加一段正文：断点按已有可见字数平移，speaker 只在给出时覆盖，
// voice 总是覆盖（与 Rust 参考一致）。
func (m *MessageState) AppendText(body string, visible int, speaker, voice *string) {
	base := m.VisibleTotal
	for _, p := range text.PausePoints(body) {
		m.Pauses = append(m.Pauses, base+p)
	}
	m.Body += body
	m.VisibleTotal = satAddInt(m.VisibleTotal, visible)
	if speaker != nil {
		v := *speaker
		m.Speaker = &v
	}
	if voice != nil {
		v := *voice
		m.Voice = &v
	} else {
		m.Voice = nil
	}
}

func satAddInt(a, b int) int {
	if b > 0 && a > int(^uint(0)>>1)-b {
		return int(^uint(0) >> 1)
	}
	return a + b
}

// Done 报告全文是否已经显示完。
func (m *MessageState) Done() bool {
	return m.Revealed >= m.VisibleTotal
}

// segmentLimit 是当前这一段能显示到的字数。
func (m *MessageState) segmentLimit() int {
	limit := m.VisibleTotal
	if m.PauseCursor < len(m.Pauses) {
		limit = m.Pauses[m.PauseCursor]
	}
	if limit > m.VisibleTotal {
		return m.VisibleTotal
	}
	return limit
}

// Paused 报告是否停在 `\p` 断点上等点击。
func (m *MessageState) Paused() bool {
	return !m.Done() && m.Revealed >= m.segmentLimit()
}

func (m *MessageState) typeTick() {
	if m.Done() || m.Paused() {
		return
	}
	if m.CharTimer > 0 {
		m.CharTimer--
		return
	}
	m.Revealed++
	m.CharTimer = m.CharInterval
}

// RevealAll 是点击：正在打字就补完当前段；停在断点上就接着显示下一段。
func (m *MessageState) RevealAll() {
	if m.Paused() {
		m.PauseCursor++
		m.CharTimer = 0
		return
	}
	m.Revealed = m.segmentLimit()
	m.CharTimer = 0
}

// ScrollKind 是 ScrollAnim 的判别标签。
type ScrollKind uint8

const (
	ScrollNone ScrollKind = iota
	// ScrollVertical 对应 ScrollAnim::V。
	ScrollVertical
	// ScrollHorizontal 对应 ScrollAnim::H。
	ScrollHorizontal
	// ScrollXY 对应 ScrollAnim::Xy。
	ScrollXY
	// ScrollXF 对应 ScrollAnim::Xf。
	ScrollXF
)

// ScrollAnim 是背景/前景卷轴动画。
//
// Rust 参考用枚举表示四种形态；Go 里合成一个带 Kind 的结构，
// 字段语义按 Kind 取用，保存/测试都更方便。
type ScrollAnim struct {
	Kind ScrollKind

	// V/H：Src 是起始取样坐标，Target 是终点，Speed 是每 10 tick 的像素数。
	Src    int64
	Target int64
	Speed  int64

	// XY：起始与终点的二维坐标。
	SrcX, SrcY int64
	TargetX    int64
	TargetY    int64

	// Xf：背景与前景各自的起终点、缓动模式、总 tick 数。
	BgX0, BgY0, BgX1, BgY1 int64
	FgX0, FgY0, FgX1, FgY1 int64
	Mode                   int64
	Ticks                  uint32
	T                      uint32
}

func (s ScrollAnim) ticks() uint32 { return s.T }

// ShakeMode 是震屏模式（对应原程序 ef first 的跳转表）。
type ShakeMode uint8

const (
	// ShakeRandom 是随机方向（R 或数字等）。
	ShakeRandom ShakeMode = iota
	// ShakeZoom 是缩放（Z）。
	ShakeZoom
	// ShakeVertical 是竖向（V）。
	ShakeVertical
	// ShakeHorizontal 是横向（H）。
	ShakeHorizontal
	// ShakeRotate 是以画面中心为轴随机转动（O，ef first 模式 9，0x4e2ad5）。
	ShakeRotate
)

// Shake 是震屏状态。
//
// 原引擎在震屏期间冻结画面快照（engine.rs 的 shake_snapshot），那是宿主的
// 渲染缓存策略；本包只保留状态与几何变换，是否冻结由 session 决定。
type Shake struct {
	mode      ShakeMode
	Amt       int64
	TicksLeft int64
	dirT      uint32
	DX        float32
	DY        float32
	zoomed    bool
	// nine 表示第二个参数不为正时随机方向多一个“不动”（原程序模式 13，九选一）。
	nine bool
	// Angle 是转动角度（弧度）。
	Angle float32
}

// MovieRequest 是一条影片播放请求。
type MovieRequest struct {
	File        string
	Width       int32
	Height      int32
	X           int32
	Y           int32
	SkipAllowed bool
	// Audio 是 `.movie2` 的独立音轨；空串表示没有。
	Audio string
}

// MoviePhase 对应 Rust MovieState 的两个枚举分支。
type MoviePhase uint8

const (
	// MoviePending 是已请求、尚未开始。
	MoviePending MoviePhase = iota
	// MoviePlaying 是正在播放。
	MoviePlaying
)

// MovieState 只保留影片状态；解码由宿主完成。
type MovieState struct {
	Phase   MoviePhase
	Request MovieRequest
}

// StageFilters 是 `.screen` / `.overlay` / `.HSVfilter` 的当前值。
//
// 下标与原程序一致：0 前景、1 背景、2 立绘；HSV 依次是
// bgH,bgS,bgV,stH,stS,stV。
type StageFilters struct {
	Screen  [3]string
	Overlay [3]string
	HSV     [6]int64
}

// 存档键与 Rust eden_vm::host::StageFilters 相同。
var (
	ScreenKeys  = [3]string{"screen_FGFilename", "screen_BGFilename", "screen_STFilename"}
	OverlayKeys = [3]string{"overlay_FGFilename", "overlay_BGFilename", "overlay_STFilename"}
	HSVKeys     = [6]string{"bgH", "bgS", "bgV", "stH", "stS", "stV"}
)

// StageFiltersFromSystem 从存档变量表读出滤镜状态；缺省为全部不套。
func StageFiltersFromSystem(system map[string]string) StageFilters {
	var f StageFilters
	name := func(k string) string {
		v := system[k]
		if v == "*" {
			return ""
		}
		return v
	}
	parse := func(k string) int64 {
		v, err := strconv.ParseInt(strings.TrimSpace(system[k]), 10, 64)
		if err != nil {
			return 0
		}
		return v
	}
	for i, k := range ScreenKeys {
		f.Screen[i] = name(k)
	}
	for i, k := range OverlayKeys {
		f.Overlay[i] = name(k)
	}
	for i, k := range HSVKeys {
		f.HSV[i] = parse(k)
	}
	return f
}
