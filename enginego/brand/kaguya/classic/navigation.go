package classic

import (
	"fmt"
	"strings"

	"kizuna/enginego/core"
)

// Some discs leave the location picker in the Windows executable. Keep
// its handoff distinct from a numbered dialogue choice. In particular,
// LINK3 expects a file ID in its destination register, never a list index.
type destination struct {
	file       string
	reg, value int
}

func (s *Session) offer(label, file string, reg, value int) {
	if file != "" {
		file = strings.ToLower(strings.TrimSuffix(file, ".scr")) + ".scr"
		if s.seen[file] && reg < 0 {
			return
		}
		if s.vfs != nil {
			if !s.vfs.HasEntry("scr.arc", file) {
				return
			}
		} else if arc := s.arcs["scr"]; arc != nil {
			if !arc.Has(file) {
				return
			}
		} else {
			return
		}
	}
	s.routes = append(s.routes, destination{file, reg, value})
	s.options = append(s.options, core.Choice{Name: label, Value: int32(len(s.routes) - 1)})
}

func (s *Session) showMap(group, art string) {
	if len(s.routes) == 0 {
		return
	}
	if art != "" {
		var layers [16]layer
		layers[0] = layer{group: group, name: art}
		s.replaceLayers(layers)
	}
	s.step = core.StepAwaitChoice
	s.dirty = true
}

func (s *Session) travel(i uint32) (core.Step, error) {
	r := s.routes[i]
	if s.protagonists != nil && s.book != nil && s.book.cg == 0x42da48 {
		s.selectorBank[3], s.selArr[5] = int32(r.value), 2
	} else if s.campus.active {
		if !s.campusSelect(r.value) {
			return s.step, nil
		}
	} else if r.reg >= 0 {
		s.vars[r.reg] = int32(r.value)
	}
	if r.file != "" {
		if err := s.enter(r.file, false); err != nil {
			return s.fail(err)
		}
	}
	s.protagonists = nil
	s.routes = nil
	s.options = nil
	s.step = core.StepContinue
	s.dirty = true
	return s.step, nil
}

// Location tables in these editions are compiled into Start.exe. Where
// no table is present in SCR, expose the next available scenario per
// character as a compatibility picker. Do not manufacture unlock flags.
// 旧魔法号其实是各作事件寄存器索引；op16 修正后传入真实事件号（地图 3、诊察 4/5、
// 对焦/连拍 5/6），旧号仅在原语义兼容分支保留并用 cg/文件名防止跨作误触。
func (s *Session) linkMap(id int) {
	cg := uint32(0)
	if s.book != nil {
		cg = s.book.cg
	}
	if s.vars == nil {
		s.vars = make(map[int]int32)
	}
	hasEntry := func(name string) bool {
		return s.vfs != nil && s.vfs.HasEntry("scr.arc", name)
	}
	if (id == 401 || id == 5 && cg == 0x4fd300) && s.vfs != nil && s.startFocus() {
		return
	}
	if (id == 402 || id == 6 && cg == 0x4fd300) && s.vfs != nil && s.startCamera() {
		return
	}
	if id == 33 && strings.Contains(s.file, "診察会話") || id == 4 && cg == 0x51a3e0 && strings.Contains(s.file, "診察会話") {
		s.startClinic()
		return
	}
	if s.file == "診察イベント.scr" && (id == 34 || id == 5 && cg == 0x51a3e0) {
		// sub_450ad0 只汇总候选人数。单人由 SCR 直接进入，多人写 5，
		// 让 0x2e8 的 op8 按 R55..59 显示原版五槽选项。额外弹框会让
		// 玩家重复选择，还会提供原程序没有的取消分支。
		s.vars[17] = clinicCandidate(s.vars)
		return
	}
	// Mahokoi sub_4395b0：event4 结算（LINK op16 传 4）先检查 replay==0，
	// 再按 prog_result=0..3 分别累加四名角色的完熟度（寄存器 15..18），
	// 其余值累加暗黑点（寄存器 31）。回想/子会话不改写本篇进度。
	if cg == 0x4cc410 && id == 4 && s.parent == nil && s.vars[9] == 0 {
		reg := 31
		if j := s.vars[13]; j >= 0 && j < 4 {
			reg = 15 + int(j)
		}
		s.vars[reg]++
		return
	}
	if s.file != "map.scr" {
		return
	}
	s.routes, s.options = nil, nil
	art := ""
	switch {
	case (id == 96 || id == 3 && cg == 0x4e65f8) && hasEntry("授業チェック.scr"):
		if s.openLinkPlaces() {
			return
		}
		art = "map画面"
		s.offer("授業チェック", "授業チェック", 9, 29)
		s.offer("一日の終わり", "一日の終わり", 9, 23)
	case (id == 399 || id == 3 && cg == 0x4fd300) && hasEntry("map_jump.scr"):
		s.campusMap(0)
		return
	case (id == 32 || id == 3 && cg == 0x51a3e0) && hasEntry("診察イベント.scr"):
		if s.openClinicMap() {
			return
		}
		for _, name := range []string{"早瀬　ともみ", "東十条　沙月", "久保　可奈子", "木下　愛恵", "橘　奈緒美"} {
			s.offerSeries(name, name+"（会話", "）")
		}
		s.offer("１日の終わり", "１日の終わり", 11, 38)
	case (id == 50 || id == 3 && cg == 0x4cc410) && hasEntry("date.scr"):
		if s.openLinkPlaces() {
			return
		}
		art = "map午前ベース"
		if s.vars[5] != s.vars[45] {
			art = "map午後ベース"
		}
		for _, name := range []string{"茜", "葵", "日菜乃", "ショコラ"} {
			s.offerSeries(name, name+"　イベント", "")
		}
	case (id == 97 || id == 3 && cg == 0x4d7b50) && hasEntry("朝イベント.scr"):
		if s.openLinkPlaces() {
			return
		}
		art = "map昼画面"
		for _, name := range []string{"涼子", "鈴", "舞", "沙耶香"} {
			s.offerSeries(name, name+"　会話イベント", "")
		}
		s.offer("一日の終わり", "一日の終わり", 9, 862)
	}
	s.showMap("vrm", art)
}

func (s *Session) offerSeries(label, prefix, suffix string) {
	for _, digit := range "①②③④⑤⑥⑦⑧⑨⑩" {
		file := prefix + string(digit) + suffix + ".scr"
		if s.seen[file] {
			continue
		}
		s.offer(label, file, -1, 0)
		break
	}
}

func (s *Session) advMap() {
	arc := s.arcs["scr"]
	if arc == nil {
		return
	}
	var art string
	var routes []string
	width := 3
	switch {
	case arc.Has("yuuop01.scr"):
		art = "map01"
		width = 2
		routes = []string{"kaho", "hono", "asa", "nao", "rina"}
		if s.seen["hirop01.scr"] {
			routes = []string{"hkaho", "hhono", "hasa"}
		}
	case arc.Has("ev_asa14.scr"):
		art = "bgmap"
		routes = []string{"alc", "ecl", "har", "lyr", "mil", "sil", "siz"}
	case arc.Has("chk_day.scr"):
		art = "mapbg"
		routes = []string{"aki", "kan", "ryo", "sei", "tub"}
	case arc.Has("day_check.scr"):
		art = "map1"
		routes = []string{"aya", "hik", "kat", "kyo", "may", "mir", "mis", "nak", "reo", "yun", "yuz"}
	case arc.Has("day_chk.scr"):
		art = "map1"
		width = 2
		routes = []string{"day"}
	default:
		return
	}
	for _, prefix := range routes {
		for n := 1; n < 100; n++ {
			file := fmt.Sprintf("%s%0*d", prefix, width, n)
			if !arc.Has(file+".scr") && arc.Has(file+"t.scr") {
				file += "t"
			}
			if s.seen[file+".scr"] {
				continue
			}
			if !arc.Has(file + ".scr") {
				break
			}
			label := routeNames[prefix]
			if label == "" {
				label = strings.ToUpper(prefix)
			}
			s.offer(label, file, -1, 0)
			break
		}
	}
	s.showMap("bg_", art)
}

var routeNames = map[string]string{
	"kaho": "歌穂", "hono": "炎之華", "asa": "麻美", "nao": "奈緒", "rina": "理奈",
	"hkaho": "歌穂", "hhono": "炎之華", "hasa": "麻美",
	"alc": "アルシア", "ecl": "エクレール", "mil": "ミルフィ", "sil": "シルヴィア", "siz": "シズナ",
	"kan": "佳奈絵", "ryo": "涼華", "sei": "聖亜", "day": "翌日",
}
