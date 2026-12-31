package session

import (
	"image"
	"strconv"
	"strings"

	"kizuna/enginego/core"
)

type shortMapPage struct {
	background string
	buttons    []vrmButton
	dest       []int32
	markers    []shortMarker
}

type shortMarker struct {
	key, sprite, hover string
	x, y               int
}

// Ver4/5 的共同接口是 program(2) 后由脚本间接跳转到变量 3。
// 选中后仍由 VM 执行那条跳转，确保日期、事件进度及返回栈由原脚本维护。
func (s *Session) openShortMap() bool {
	if s.fileID < 0 || int(s.fileID) >= len(s.params.PatternFiles) ||
		!strings.EqualFold(s.params.PatternFiles[s.fileID], "マップ処理.scr") {
		return false
	}
	s.shortMap = shortMapPage{}
	switch {
	case s.vfs.HasEntry("vrm.arc","マップ１階.bmp"):
		s.diaryMap(0)
	case s.vfs.HasEntry("vrm.arc","マップベース昼.bmp"):
		s.estateMap()
	case s.vfs.HasEntry("vrm.arc","マップ板.bmp"):
		s.weekMap(true)
	case s.vfs.HasEntry("vrm.arc","マップベース.bmp"):
		s.weekMap(false)
	}
	if len(s.shortMap.buttons) == 0 {
		return false
	}
	s.spreadMapMarkers()
	s.awaitingText = false
	s.setMenu(menuShortMap)
	return true
}

func (s *Session) mapTarget(prefix string) int32 {
	for i, f := range s.params.PatternFiles {
		if len(f) > len(prefix) && strings.EqualFold(f[:len(prefix)], prefix) && strings.HasPrefix(f[len(prefix):],"　") && strings.HasSuffix(strings.ToLower(f), ".scr") {
			return int32(i)
		}
	}
	return -1
}

func (s *Session) addShortMap(b vrmButton, id int32, marker shortMarker) {
	if id == -1 || s.vrmRect(b).Empty() {
		return
	}
	p := &s.shortMap
	b.key, b.enabled = "short-map:"+strconv.Itoa(len(p.buttons)), true
	p.buttons = append(p.buttons, b)
	p.dest = append(p.dest, id)
	marker.key = b.key
	p.markers = append(p.markers, marker)
}

func (s *Session) pickShortMap(key string) (core.Step, error) {
	if s.screen != menuShortMap || s.machine == nil {
		return s.step, nil
	}
	for i, b := range s.shortMap.buttons {
		if b.key != key || !b.enabled {
			continue
		}
		id := s.shortMap.dest[i]
		s.menuHover, s.vrmPressed = "", ""
		if id < 0 {
			s.diaryMap(int(-id-2))
		s.spreadMapMarkers()
			s.invalidate()
			return s.step, nil
		}
		s.machine.Variables().Set(3,id)
		s.shortMap = shortMapPage{}
		s.screen, s.step = menuNone, core.StepContinue
		s.invalidate()
		return s.run(4096)
	}
	return s.step, nil
}

func (s *Session) drawShortMap() {
	s.vrmSprite(s.shortMap.background)
	for _, m := range s.shortMap.markers {
		if m.sprite != "" {
			s.vrmAt(m.sprite, m.x, m.y)
		}
		if m.key == s.menuHover {
			s.vrmSprite(m.hover)
		}
	}
}

func areaButton(label, stem string) vrmButton {
	base := stem+"ターゲット.alp"
	return vrmButton{label:label,base:base,mask:base,target:base,click:stem+"クリック.alp",backdrop:true}
}

func (s *Session) diaryMap(floor int) {
	floors := [...]string{"１階","２階"}
	base := "マップ"+floors[floor]
	s.shortMap = shortMapPage{background:base+".bmp"}
	places := [...]struct {
		name string
		floor, x, y int
	}{
		{"キッチン",0,542,207},{"琴音",0,336,387},{"リビング",0,615,368},
		{"庭",0,720,461},{"玄関",0,448,260},{"洗面",0,367,207},{"風呂",0,302,159},
		{"廊下",1,194,134},{"エミリー",1,272,13},{"自分",1,349,165},
		{"ベランダ",1,424,202},{"あすか",1,610,180},
	}
	for i, row := range [3][6]int{{11,4,3,4,4,10},{2,4,5,0,1,1},{9,5,6,7,8,9}} {
		n := int(s.machine.Variables().Get(int32(21+i)))
		if n < 0 || n >= len(row) {
			continue
		}
		t := places[row[n]]
		if floor != t.floor {
			continue
		}
		who := []string{"あすか","琴音","エミリー"}[i]
		id := s.mapTarget(string("bcd"[i])+"00"+string("023568"[n]))
		s.addShortMap(areaButton(t.name,base+t.name),id,shortMarker{sprite:"マップミニ"+who+".anm",hover:"マップ"+who+".alp",x:t.x,y:t.y})
	}
	next := 1-floor
	s.addShortMap(areaButton(floors[next],base+floors[next]),int32(-2-next),shortMarker{})
}

func (s *Session) estateMap() {
	phase := int(s.machine.Variables().Get(18)) & 1
	s.shortMap.background = []string{"マップベース昼.bmp","マップベース夜.bmp"}[phase]
	places := [...]struct {
		name string
		x, y int
	}{
		{"団地敷地内",232,384},{"団地内公園",322,368},{"第５棟",387,236},{"第２棟",281,392},
		{"第１棟",186,381},{"妻ノ台通り",443,350},{"妻ノ台商店街",484,410},{"自宅",153,471},
		{"旧自転車置場",180,224},{"優月の家",322,236},{"璃菜の家",244,341},{"美咲の家",223,429},
	}
	for i,row := range [3][9]int{{11,7,4,7,0,7,11,5,8},{10,6,0,7,3,7,0,5,10},{1,2,9,7,9,6,9,9,2}} {
		n := int(s.machine.Variables().Get(int32(21+i)))
		if n < 0 || n >= len(row) || []string{"010101001","000101000","000100011"}[i][n]-'0' != byte(phase) {
			continue
		}
		t := places[row[n]]
		who := []string{"美咲","璃菜","優月"}[i]
		b := areaButton(t.name,"マップ")
		b.mask, b.drawAt = "",true
		b.rect = image.Rect(t.x-5,t.y-5,t.x+36,t.y+36)
		id := s.mapTarget(string("bcd"[i])+"0"+strconv.Itoa(n)+"0")
		s.addShortMap(b,id,shortMarker{sprite:"マップコマ"+who+".anm",hover:"マップ"+t.name+".alp",x:t.x,y:t.y})
	}
	s.addShortMap(areaButton("休み","マップパス"),s.mapTarget([]string{"f000","f010"}[phase]),shortMarker{})
}

// 原版的星期表有八行。每行压成七位，最低位对应星期一。
func (s *Session) weekMap(home bool) {
	type schedule struct {
		prefix, days string
		places []string
	}
	var rows []schedule
	wait := "h010"
	if home {
		s.shortMap.background,wait = "マップ板.bmp","g010"
		rows = []schedule{
			{"b","04031",[]string{"03","03","06","08","11"}},
			{"c","02653",[]string{"05","12","04","09","01"}},
			{"d","06020",[]string{"02","07","08","12","10"}},
		}
	} else {
		s.shortMap.background = "マップベース.bmp"
		rows = []schedule{
			{"b","040316",[]string{"スポーツクラブ","受付","マンション前","街","スポーツクラブ","プール"}},
			{"d","060605",[]string{"受付","スポーツクラブ","受付","更衣室","プール","街"}},
			{"e","030605",[]string{"廊下","玄関ホール","マイルーム","受付","中塚家","マンションテラス"}},
			{"c","020534",[]string{"プール","廊下","プール","スポーツクラブ","麗子家","駐車場"}},
		}
	}
	mask := [...]byte{127,119,59,125,118,47,94,85}
	day := uint32(s.machine.Variables().Get(17))%7
	add := func(place string, id int32, who int) {
		if home {
			name := "マップ"+place
			b := areaButton(place,name)
			b.base,b.mask,b.backdrop = name+"ノーマル.alp","",false
			m := shortMarker{hover:name+"表示.alp"}
			if who >= 0 {
				n, _ := strconv.Atoi(place)
				point := [...]image.Point{{21,124},{21,174},{21,224},{21,274},{21,324},{21,374},{21,424},{746,76},{746,126},{746,176},{746,226},{746,376}}[n-1]
				b.label = [...]string{"リビング","Ｄキッチン","綾華","階段","玄関ホール","洗面所","浴室","自分","百花","ななか","バルコニー","駅前"}[n-1]
				m.sprite, m.x, m.y = "姉マーク.anm", point.X, point.Y
			} else {
				b.label = "何もしない"
			}
			s.addShortMap(b,id,m)
			return
		}
		base := "マップターゲット"+place+".alp"
		b := vrmButton{label:place,base:base,target:base,click:"マップクリック"+place+".alp",backdrop:true}
		m := shortMarker{hover:"マップ場所名　"+place+".alp"}
		if who >= 0 {
			m.sprite = "マップコマ"+[]string{"さくら","なつき","曖璃","麗子"}[who]+".anm"
			position := map[string]image.Point{
				"マイルーム": {353,211},
				"麗子家": {133,211},
				"中塚家": {463,83},
				"廊下": {333,133},
				"駐車場": {247,108},
				"玄関ホール": {264,416},
				"スポーツクラブ": {562,336},
				"受付": {738,338},
				"更衣室": {90,422},
				"マンション前": {426,497},
				"マンションテラス": {702,219},
				"街": {740,67},
				"プール": {90,525},
			}[place]
			m.x,m.y = position.X,position.Y
		} else {
			b.backdrop = false
		}
		s.addShortMap(b,id,m)
	}
	for i,row := range rows {
		n := int(s.machine.Variables().Get(int32(21+i)))
		if n >= 0 && n < len(row.days) && mask[row.days[n]-'0'] & (1<<day) != 0 {
			add(row.places[n], s.mapTarget(row.prefix+"0"+strconv.Itoa(n)+"0"),i)
		}
	}
	if home {
		add("13",s.mapTarget(wait),-1)
	} else {
		add("何もしない",s.mapTarget(wait),-1)
	}
}

// 同一地点可能在同一天出现多个事件。把原版小头像并排放置，
// 触摸与 CAPI 均使用各自的头像范围，避免后加入的按钮遮住前者。
func (s *Session) spreadMapMarkers() {
	p := &s.shortMap
	for i := range p.buttons {
		r := s.vrmRect(p.buttons[i])
		group := []int{i}
		for j := i+1; j<len(p.buttons); j++ {
			if s.vrmRect(p.buttons[j]) == r {
				group = append(group,j)
			}
		}
		if len(group) == 1 {
			continue
		}
		im := s.vrmImage(p.markers[i].sprite)
		if im == nil {
			continue
		}
		w := im.Width + 2
		x := max(0,min(p.markers[i].x, int(s.params.Width)-w*len(group)))
		y := max(0,min(p.markers[i].y, int(s.params.Height)-im.Height))
		for _, j := range group {
			b, m := &p.buttons[j], &p.markers[j]
			m.x,m.y = x,y
			b.rect,b.mask = image.Rect(x,y,x+im.Width,y+im.Height),""
			if b.drawAt {
				b.rect = b.rect.Inset(-4)
			}
			x += w
		}
	}
}
