package classic

import (
	"fmt"
	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
	"strings"
	"time"
)

// Start.exe 中的 24 个按钮按总图、三张室内图排列。按钮号与场所号
// 并不相同，例如总图的 0、1、7 只切换楼层，不应消耗一次行动。
var campusButtons = [...]struct {
	x, y, place  int
	image, label string
}{
	{225, 162, -1, "mapon1", "１階"}, {144, 90, -2, "mapon2", "２階"},
	{8, 250, 10, "mapon3", ""}, {198, 345, 12, "mapon4", ""}, {316, 290, 9, "mapon5", ""},
	{470, 386, 11, "mapon6", ""}, {538, 255, 18, "mapon7", ""}, {517, 22, -3, "mapon8", "旧校舎"},
	{131, 297, 0, "ms1e1", ""}, {492, 149, 13, "ms1e2", ""}, {310, 272, 5, "ms1e3", ""},
	{131, 94, 8, "ms1e4", ""}, {131, 149, 1, "ms1e5", ""}, {312, 149, 2, "ms1e6", ""},
	{131, 399, 16, "ms1e7", ""}, {577, 15, -4, "modo1on", "戻る"},
	{131, 149, 3, "ms2e1", ""}, {198, 149, 4, "ms2e4", ""}, {310, 272, 6, "ms1e3", ""},
	{492, 149, 14, "ms1e2", ""}, {577, 15, -4, "modo1on", "戻る"},
	{125, 149, 17, "ms3e1", ""}, {410, 149, 19, "ms3e2", ""}, {577, 15, -4, "modo1on", "戻る"},
}
var campusPages = [...]int{0, 8, 16, 21, 24}

type campusPage struct {
	// 地图模式（mode == "map"）：保留原有 24 按钮 map.scr 协议。
	active bool
	items  []core.TitleMenuItem
	art    []*format.Image
	mode   string
	page   int

	// 以下为原版非地图子窗口（type21 office、type20 officechar、type19 theft、type14 endcg）
	// 的共享状态。非地图模式 items/art 保持为空，输入经 campusPointer/campusKey 直接路由，
	// 所有绘制只贴原盘 VRM/BMP 贴图，不画 FillRect 面板或字段名文字。
	character int
	hover     int
	press     int
	cache     map[string]*format.Image
	prevBGM   string
	lastTick  time.Time

	// type14 结局 CG（表 0x508a88）：逐张淡入（每帧加 fade）→ 停留 delay 帧 → 下一张。
	cgIdx    int
	cgAlpha  int
	cgPhase  int // 0=淡入，1=delay 停留
	cgFrames int

	// type19 窃盗窗口内部状态（sub_4511c0 外层与 O/I 子对象模型）。
	theft *kgTheftState
}

func (s *Session) campusMap(page int) {
	start, end := campusPages[page], campusPages[page+1]
	s.campus = campusPage{active: true, mode: "map", page: page}
	s.routes = nil
	s.options = nil
	for _, b := range campusButtons[start:end] {
		label := b.label
		if b.place >= 0 {
			reg := b.place
			if reg > 15 {
				reg--
			}
			if reg > 7 {
				reg--
			}
			label = strings.TrimSuffix(strings.TrimPrefix(at(s.names, 217+reg), "jump"), ".scr")
		}
		s.offer(label, "", 15, b.place)
		buf, err := s.resource(b.image, "vrm")
		var im *format.Image
		if err == nil {
			im, _ = format.DecodeGameSysPicture(buf)
		}
		w, h := 64, 30
		if im != nil {
			w, h = im.Width, im.Height
		}
		s.campus.art = append(s.campus.art, im)
		s.campus.items = append(s.campus.items, button(fmt.Sprintf("choice:%d", len(s.options)-1), label, b.x, b.y, min(w, s.info.Width-b.x), h))
	}
	s.showMap("vrm", [...]string{"map_bg0", "ms1_bg", "ms2_bg", "ms3_bg"}[page])
}

func (s *Session) campusSelect(place int) bool {
	if s.campus.mode != "" && s.campus.mode != "map" {
		// 非地图原版窗口不使用 travel/destination 路由，避免误清 campus 或触发脚本跳转。
		return false
	}
	if place < 0 {
		s.campusMap((-place) % 4)
		return false
	}
	// map.scr 按地点顺序把 map_jump 的结果写入 R40..57，跳过两个保留号。
	i := place
	if i > 15 {
		i--
	}
	if i > 7 {
		i--
	}
	s.vars[20] = int32(place)
	s.vars[15] = s.vars[40+i]
	s.campus = campusPage{}
	return true
}

func (s *Session) drawCampus(i int) bool {
	if !s.campus.active || s.campus.mode != "map" {
		return false
	}
	if i >= len(s.campus.art) || i >= len(s.campus.items) {
		return false
	}
	m := s.campus.art[i]
	if m == nil {
		return false
	}
	r := s.campus.items[i]
	s.frame.Blend(&gfx.Surface{W: m.Width, H: m.Height, Pix: m.Pix}, int(r.X), int(r.Y), 256)
	return true
}
