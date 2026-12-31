package gallery

import (
	"fmt"
	"math"
	"time"
)

const (
	MusicModeTracks      = 16
	MusicModes           = 3
	MusicRowH            = 32.0
	MusicMeterBars       = 20
	MusicAppendInstalled = false
)

var (
	MusicTrackHit    = Rect{110.0, 34.0, 584.0, 546.0}
	MusicBtnPrev     = Rect{688.0, 160.0, 736.0, 208.0}
	MusicBtnPlay     = Rect{752.0, 160.0, 800.0, 208.0}
	MusicBtnStop     = Rect{816.0, 160.0, 864.0, 208.0}
	MusicBtnNext     = Rect{880.0, 160.0, 928.0, 208.0}
	MusicBtnMode     = Rect{96.0, 570.0, 448.0, 612.0}
	MusicBtnPrevPage = Rect{600.0, 570.0, 720.0, 612.0}
	MusicBtnNextPage = Rect{720.0, 570.0, 844.0, 612.0}
	MusicBtnExit     = Rect{844.0, 570.0, 946.0, 612.0}

	MusicTrackHitHD    = Rect{148.0, 96.0, 560.0, 608.0}
	MusicBtnPrevHD     = Rect{576.0, 560.0, 640.0, 624.0}
	MusicBtnPlayHD     = Rect{656.0, 560.0, 720.0, 624.0}
	MusicBtnStopHD     = Rect{736.0, 560.0, 800.0, 624.0}
	MusicBtnNextHD     = Rect{816.0, 560.0, 880.0, 624.0}
	MusicBtnNextPageHD = Rect{680.0, 648.0, 810.0, 700.0}
	MusicBtnExitHD     = Rect{816.0, 648.0, 930.0, 700.0}

	MusicTimeMinAt = [2]float32{769.0, 81.0}
	MusicTimeSecAt = [2]float32{865.0, 81.0}
	MusicTrackNoAt = [2]float32{896.0, 39.0}
	MusicMeterRect = Rect{760.0, 270.0, 920.0, 345.0}
)

// 子目录界面族（memories/music/）：10 列曲目格、标题栏、四个播放键、EXIT 与音量滑块，
// 坐标取自原程序数据段。曲目格数按 tracknumber.png 里实际画了编号的格子算。
const (
	MusicSubdirCols     = 10
	MusicSubdirMaxCells = 60
	MusicSubdirCellW    = 88.0
	MusicSubdirKnob     = 24.0
)

var (
	MusicSubdirCellX  = [10]float32{40.0, 164.0, 288.0, 412.0, 536.0, 660.0, 784.0, 908.0, 1032.0, 1156.0}
	MusicSubdirCellY  = [6]float32{40.0, 108.0, 180.0, 248.0, 316.0, 388.0}
	MusicSubdirCellY1 = [6]float32{72.0, 140.0, 212.0, 280.0, 352.0, 424.0}

	MusicSubdirBtnPlay = Rect{516.0, 508.0, 568.0, 556.0}
	MusicSubdirBtnStop = Rect{580.0, 508.0, 632.0, 556.0}
	MusicSubdirBtnPrev = Rect{648.0, 508.0, 700.0, 556.0}
	MusicSubdirBtnNext = Rect{712.0, 508.0, 764.0, 556.0}
	MusicSubdirBtnExit = Rect{1116.0, 580.0, 1248.0, 644.0}
	MusicSubdirTitle   = Rect{404.0, 424.0, 900.0, 460.0}
	MusicSubdirVolume  = Rect{528.0, 603.0, 752.0, 627.0}
)

// MusicSubdirCellRect 返回第 i 个曲目格的矩形（合法范围 0..59）。
func MusicSubdirCellRect(i int) Rect {
	if i < 0 {
		return Rect{}
	}
	c, r := i%MusicSubdirCols, i/MusicSubdirCols
	if r >= len(MusicSubdirCellY) {
		return Rect{}
	}
	return Rect{MusicSubdirCellX[c], MusicSubdirCellY[r], MusicSubdirCellX[c] + MusicSubdirCellW, MusicSubdirCellY1[r]}
}

// MusicSubdirKnobX 是音量滑块旋钮的左上角 x。
func MusicSubdirKnobX(volume int64) float32 {
	v := float32(min(max(volume, 0), 100))
	return MusicSubdirVolume[0] + (MusicSubdirVolume[2]-MusicSubdirVolume[0]-MusicSubdirKnob)*v/100.0
}

// MusicSubdirVolumeAt 把滑块上的 x 换算成 0..100 音量。
func MusicSubdirVolumeAt(x float32) int64 {
	t := (x - MusicSubdirVolume[0] - MusicSubdirKnob/2.0) / (MusicSubdirVolume[2] - MusicSubdirVolume[0] - MusicSubdirKnob)
	t = min(max(t, 0.0), 1.0)
	return int64(math.Round(float64(t * 100.0)))
}

// TrackName 返回静态曲目表第 abs 项；空槽位不算曲目。
func TrackName(abs int) (string, bool) {
	if abs < 0 || abs >= len(MusicTracks) {
		return "", false
	}
	name := MusicTracks[abs]
	return name, name != ""
}

// MusicClick 记录最近一次点中的行与时间；原程序用它判断是否算双击。
type MusicClick struct {
	Row int32
	At  time.Time
}

// MusicMenu 是音乐鉴赏的状态：模式页、选中行、播放状态、音量与淡入淡出。
type MusicMenu struct {
	Mode       int
	Selected   int32
	Playing    bool
	PlayingAbs int32
	Highlight  int32
	Elapsed    uint32
	Spectrum   []float32
	LastClick  *MusicClick
	// DynamicTracks 为 nil 时用静态 MUSIC_TRACKS，非 nil（含空切片）时用封包发现的曲目。
	DynamicTracks []string
	HD            bool
	// Subdir 是子目录界面族版面；Cells 是素材里画了编号的格子数（素材就绪后再数）。
	Subdir     bool
	Cells      *int
	Volume     int64
	VolumeDrag bool
	Fade       uint8
	Closing    bool
	Dead       bool
}

// OpenMusicMenu 打开静态曲目表（eden 风格界面）。
func OpenMusicMenu() *MusicMenu {
	return newMusicMenu(nil, false)
}

// OpenDynamicMusicMenu 打开封包发现的曲目列表。
func OpenDynamicMusicMenu(tracks []string, hd bool) *MusicMenu {
	if tracks == nil {
		tracks = []string{}
	}
	m := newMusicMenu(tracks, hd)
	return m
}

func newMusicMenu(tracks []string, hd bool) *MusicMenu {
	return &MusicMenu{
		Mode:          0,
		Selected:      -1,
		PlayingAbs:    -1,
		Highlight:     -1,
		Spectrum:      make([]float32, MusicMeterBars),
		DynamicTracks: tracks,
		HD:            hd,
		Volume:        100,
	}
}

// PageCount 返回模式页数：动态列表按曲目数分页，静态表按是否装了追加曲包。
func (m *MusicMenu) PageCount() int {
	if m.DynamicTracks != nil {
		pages := (len(m.DynamicTracks) + MusicModeTracks - 1) / MusicModeTracks
		return max(pages, 1)
	}
	if MusicAppendInstalled {
		return 3
	}
	return 2
}

// TrackAt 返回绝对序号 abs 的曲目；空槽位和越界都返回 false。
func (m *MusicMenu) TrackAt(abs int) (string, bool) {
	if m.DynamicTracks != nil {
		if abs < 0 || abs >= len(m.DynamicTracks) {
			return "", false
		}
		name := m.DynamicTracks[abs]
		return name, name != ""
	}
	return TrackName(abs)
}

// Base 返回当前页底图资源名。
func (m *MusicMenu) Base() string {
	if m.HD {
		return fmt.Sprintf("musicPage%d.png", m.Mode+1)
	}
	return fmt.Sprintf("music%d.png", m.Mode+1)
}

// RowTrack 把当前页的行号换算成有效行；空格子返回 false。
func (m *MusicMenu) RowTrack(row int32) (int, bool) {
	if row < 0 || row >= MusicModeTracks {
		return 0, false
	}
	abs := m.Mode*MusicModeTracks + int(row)
	if _, ok := m.TrackAt(abs); !ok {
		return 0, false
	}
	return int(row), true
}

// Play 播放当前页第 row 行，返回曲目名。
func (m *MusicMenu) Play(row int32) (string, bool) {
	r, ok := m.RowTrack(row)
	if !ok {
		return "", false
	}
	abs := m.Mode*MusicModeTracks + r
	name, ok := m.TrackAt(abs)
	if !ok {
		return "", false
	}
	m.PlayingAbs = int32(abs)
	m.Playing = true
	m.Elapsed = 0
	return name, true
}

// Stop 清除播放与高亮状态。
func (m *MusicMenu) Stop() {
	m.Playing = false
	m.PlayingAbs = -1
	m.Highlight = -1
}

// Advance 在当前列表里顺序播放下一首；到末尾回到 0，没有可播曲目时停止。
func (m *MusicMenu) Advance() (string, bool) {
	idx := m.PlayingAbs + 1
	if idx < 0 {
		idx = 0
	}
	limit := m.PageCount() * MusicModeTracks
	if m.Subdir {
		limit = m.SubdirCount()
	}
	if _, ok := m.TrackAt(int(idx)); int(idx) >= limit || !ok {
		idx = 0
	}
	name, ok := m.TrackAt(int(idx))
	if !ok {
		m.Stop()
		return "", false
	}
	m.PlayingAbs = idx
	m.Elapsed = 0
	return name, true
}

// Step 在列表里前后移动选中行；跨页时换页。播放中会同步切换曲目。
func (m *MusicMenu) Step(dir int32) (string, bool) {
	total := 48
	if m.DynamicTracks != nil {
		total = max(len(m.DynamicTracks), 1)
	}
	cur := int32(0)
	if m.Selected >= 0 {
		cur = m.Selected
	}
	absCur := m.Mode*MusicModeTracks + int(cur)
	absNext := int(remEuclid(int64(absCur)+int64(dir), int64(total)))
	if _, ok := m.TrackAt(absNext); !ok {
		absNext = 0
	}
	mode := absNext / MusicModeTracks
	row := int32(absNext % MusicModeTracks)
	if mode != m.Mode {
		m.Mode = mode
		m.Selected = -1
	}
	m.Selected = row
	if m.Playing {
		name, ok := m.TrackAt(absNext)
		if !ok {
			return "", false
		}
		m.PlayingAbs = int32(absNext)
		m.Elapsed = 0
		return name, true
	}
	return "", false
}

// SubdirCount 返回子目录版面能点的曲目数。
func (m *MusicMenu) SubdirCount() int {
	tracks := 0
	if m.DynamicTracks != nil {
		tracks = len(m.DynamicTracks)
	}
	maxCells := MusicSubdirMaxCells
	if m.Cells != nil {
		maxCells = *m.Cells
	}
	return min(tracks, maxCells)
}

// PlayAbs 在子目录版面播放绝对序号 abs 的曲目。
func (m *MusicMenu) PlayAbs(abs int) (string, bool) {
	if abs < 0 || abs >= m.SubdirCount() {
		return "", false
	}
	name, ok := m.TrackAt(abs)
	if !ok {
		return "", false
	}
	m.Selected = int32(abs)
	m.PlayingAbs = int32(abs)
	m.Playing = true
	m.Elapsed = 0
	return name, true
}

// StepAbs 在子目录版面前后切歌并循环。
func (m *MusicMenu) StepAbs(dir int32) (string, bool) {
	total := m.SubdirCount()
	if total == 0 {
		return "", false
	}
	cur := m.Selected
	if m.PlayingAbs >= 0 {
		cur = m.PlayingAbs
	}
	if cur < 0 {
		cur = 0
	}
	next := int(remEuclid(int64(cur)+int64(dir), int64(total)))
	return m.PlayAbs(next)
}

// ToggleMode 在静态表里切换 0/2 页；动态列表或没有追加曲包时不可用。
func (m *MusicMenu) ToggleMode() bool {
	if m.DynamicTracks != nil || !MusicAppendInstalled {
		return false
	}
	if m.Mode == 2 {
		m.Mode = 0
	} else {
		m.Mode = 2
	}
	m.Selected = 0
	return m.modeChanged()
}

// TurnMode 循环切换模式页。
func (m *MusicMenu) TurnMode(dir int32) bool {
	pages := m.PageCount()
	next := int(remEuclid(int64(m.Mode)+int64(dir), int64(pages)))
	m.Mode = next
	m.Selected = 0
	return m.modeChanged()
}

func (m *MusicMenu) modeChanged() bool {
	m.Playing = false
	m.PlayingAbs = -1
	m.Highlight = 0
	return true
}

// ClickRow 对应通用列表里点中一行的处理；返回需要播放的曲目名。
// 双击、HD 版面或再次点同一行会立即播放，否则只选中。
func (m *MusicMenu) ClickRow(row int32, clickCount int32) (string, bool) {
	if _, ok := m.RowTrack(row); !ok {
		return "", false
	}
	if clickCount >= 2 || m.HD || m.Selected == row {
		m.Selected = row
		return m.Play(row)
	}
	m.Selected = row
	if !m.Playing {
		m.Highlight = row
	}
	return "", false
}

// StartVolumeDrag 在音量滑块上按下：更新音量并进入拖动状态。
func (m *MusicMenu) StartVolumeDrag(x float32) {
	m.Volume = MusicSubdirVolumeAt(x)
	m.VolumeDrag = true
}

// DragVolume 拖动中更新音量；调用方在松开时清 VolumeDrag。
func (m *MusicMenu) DragVolume(x float32) {
	m.Volume = MusicSubdirVolumeAt(x)
}

// CurrentPlaying 返回正在播放的曲目名，供音量变化后重播。
func (m *MusicMenu) CurrentPlaying() (string, bool) {
	if !m.Playing || m.PlayingAbs < 0 {
		return "", false
	}
	return m.TrackAt(int(m.PlayingAbs))
}

// Close 开始淡出。
func (m *MusicMenu) Close() {
	m.Closing = true
}

// Tick 推进淡入/淡出并同步高亮行。
func (m *MusicMenu) Tick() {
	if m.Closing {
		m.Fade = saturatingSub8(m.Fade, 10)
		if m.Fade == 0 {
			m.Dead = true
		}
	} else {
		m.Fade = saturatingAdd8(m.Fade, 10)
	}
	if m.PlayingAbs >= 0 {
		abs := int(m.PlayingAbs)
		if abs/MusicModeTracks == m.Mode {
			m.Highlight = int32(abs % MusicModeTracks)
		}
	}
}

// Alpha 是当前透明度 0..1。
func (m *MusicMenu) Alpha() float32 {
	return float32(m.Fade) / 255.0
}

// MusicHitKind 是音乐鉴赏命中的目标类型。
type MusicHitKind int

const (
	MusicHitNone MusicHitKind = iota
	MusicHitCell
	MusicHitRow
	MusicHitPrev
	MusicHitPlay
	MusicHitStop
	MusicHitNext
	MusicHitMode
	MusicHitPrevPage
	MusicHitNextPage
	MusicHitExit
	MusicHitVolume
)

// MusicHit 描述一次命中；Index 在 Cell/Row 时是格子或行号。
type MusicHit struct {
	Kind  MusicHitKind
	Index int
}

// HitTest 对应参考实现的点击分派（纯几何；响应与否由宿主的 Fade 检查决定）。
func (m *MusicMenu) HitTest(x, y float32) MusicHit {
	if m.Subdir {
		for i := 0; i < m.SubdirCount(); i++ {
			if InRect(x, y, MusicSubdirCellRect(i)) {
				return MusicHit{Kind: MusicHitCell, Index: i}
			}
		}
		switch {
		case InRect(x, y, MusicSubdirBtnPlay):
			return MusicHit{Kind: MusicHitPlay}
		case InRect(x, y, MusicSubdirBtnStop):
			return MusicHit{Kind: MusicHitStop}
		case InRect(x, y, MusicSubdirBtnPrev):
			return MusicHit{Kind: MusicHitPrev}
		case InRect(x, y, MusicSubdirBtnNext):
			return MusicHit{Kind: MusicHitNext}
		case InRect(x, y, MusicSubdirBtnExit):
			return MusicHit{Kind: MusicHitExit}
		case InRect(x, y, Rect{MusicSubdirVolume[0], MusicSubdirVolume[1] - 6, MusicSubdirVolume[2], MusicSubdirVolume[3] + 6}):
			return MusicHit{Kind: MusicHitVolume}
		}
		return MusicHit{Kind: MusicHitNone}
	}
	prev, play, stop, next := MusicBtnPrev, MusicBtnPlay, MusicBtnStop, MusicBtnNext
	nextPage, exit, trackHit := MusicBtnNextPage, MusicBtnExit, MusicTrackHit
	if m.HD {
		prev, play, stop, next = MusicBtnPrevHD, MusicBtnPlayHD, MusicBtnStopHD, MusicBtnNextHD
		nextPage, exit, trackHit = MusicBtnNextPageHD, MusicBtnExitHD, MusicTrackHitHD
	}
	switch {
	case InRect(x, y, prev):
		return MusicHit{Kind: MusicHitPrev}
	case InRect(x, y, play):
		return MusicHit{Kind: MusicHitPlay}
	case InRect(x, y, stop):
		return MusicHit{Kind: MusicHitStop}
	case InRect(x, y, next):
		return MusicHit{Kind: MusicHitNext}
	case !m.HD && InRect(x, y, MusicBtnMode):
		return MusicHit{Kind: MusicHitMode}
	case !m.HD && InRect(x, y, MusicBtnPrevPage):
		return MusicHit{Kind: MusicHitPrevPage}
	case InRect(x, y, nextPage):
		return MusicHit{Kind: MusicHitNextPage}
	case InRect(x, y, exit):
		return MusicHit{Kind: MusicHitExit}
	case InRect(x, y, trackHit):
		row := int32((y - trackHit[1]) / MusicRowH)
		if _, ok := m.RowTrack(row); ok {
			return MusicHit{Kind: MusicHitRow, Index: int(row)}
		}
	}
	return MusicHit{Kind: MusicHitNone}
}
