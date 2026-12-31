package classic

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/core"
)

// wflEdition 描述 WFL1/FL03 非 VFS 作品的 ENV 文件与 PE 鉴赏表几何。
// 与 LINK 版 catalog 分开存放（wflBook），避免触发 s.book 关联的标题美术、
// 音乐室与路线地图分支；相册界面仍使用原生 PARTS 部件布局。
type wflEdition struct {
	id                         string
	cg, replay                 uint32
	cgCount, replayCount       int
	cgGroupOff, cgEOff, cgSOff int
	images, events, size       int
	globals                    bool
	options                    optionLayout
	textRate                   int
	envInSave                  bool
	markers                    []string
	exclude                    []string
}

var commonWFL12Options = optionLayout{
	wait: 0x5c, unread: 0x34, continuation: 0x3c, voice: 0x78,
	on: [3]int{0x18, 0x20, 0x1c}, db: [3]int{0x4c, 0x54, 0x50},
}

var commonWFL2Options = optionLayout{
	wait: 0x5c, unread: 0x34, continuation: 0x3c,
	on: [3]int{0x18, 0x20, 0x1c}, db: [3]int{0x4c, 0x54, 0x50},
}

// 所有表地址与行几何均直接核对自各发行版的 PE 数据段：
//   - 16 字节 CG 行：10/12/15/16/18 为 [group, sub, e_*, s_*]（s_ 可空）；
//     02/06/20 为 [s_*, ..., group, ...]；09 为 [group, s_*, ...]。
//   - 20 字节回想行：[group, s_缩略图, 1, trigger/script名, trigger/script名]，末尾 dummy 行不计入。
var wflEditions = []wflEdition{
	{
		id: "02", cg: 0x4d2e80, cgGroupOff: 8, cgSOff: 0, cgCount: 807,
		replay: 0x4d60f8, replayCount: 48, images: 0x154, events: 0x1250, size: 0x1398,
		options: commonWFL2Options, textRate: 4, envInSave: false,
		markers: []string{"オープニング.scr"}, exclude: []string{"sal29end.scr"},
	},
	{
		id: "06", cg: 0x53a538, cgGroupOff: 8, cgSOff: 0, cgCount: 628,
		replay: 0x53cc80, replayCount: 35, images: 0x158, events: 0x1254, size: 0x13a4,
		options: commonWFL2Options, textRate: 4, envInSave: true,
		markers: []string{"sal29end.scr", "day_check.scr"},
	},
	{
		id: "09", cg: 0x539ec0, cgGroupOff: 0, cgSOff: 8, cgCount: 824,
		replay: 0x53d250, replayCount: 41, images: 0x488, events: 0x1584, size: 0x16f8,
		options: commonWFL12Options, textRate: 4, envInSave: true,
		markers: []string{"mikako_end.scr", "op00.scr"},
	},
	{
		id: "10", cg: 0x584f20, cgGroupOff: 0, cgEOff: 8, cgSOff: 12, cgCount: 777,
		replay: 0x587fc0, replayCount: 47, images: 0x488, events: 0x1584, size: 0x16d4,
		options: commonWFL12Options, textRate: 4, envInSave: true,
		markers: []string{"01_op_01.scr", "03_佳沙_74.scr"}, exclude: []string{"mikako_end.scr"},
	},
	{
		id: "12", cg: 0x59eba0, cgGroupOff: 0, cgEOff: 8, cgSOff: 12, cgCount: 941,
		replay: 0x5a2680, replayCount: 44, images: 0x488, events: 0x1584, size: 0x3654,
		globals: true, options: commonWFL12Options, textRate: 4, envInSave: true,
		markers: []string{"clear_sct.scr", "st01_01.scr"},
	},
	{
		id: "15", cg: 0x5a1170, cgGroupOff: 0, cgEOff: 8, cgSOff: 12, cgCount: 829,
		replay: 0x5a4550, replayCount: 29, images: 0x488, events: 0x1584, size: 0x3f80,
		globals: true, options: commonWFL12Options, textRate: 4, envInSave: true,
		markers: []string{"12_sao_09.scr", "01_op01.scr"},
	},
	{
		id: "16", cg: 0x5a4330, cgGroupOff: 0, cgEOff: 8, cgSOff: 12, cgCount: 577,
		replay: 0x5a6750, replayCount: 38, images: 0x488, events: 0x1584, size: 0x3f80,
		globals: true, options: commonWFL12Options, textRate: 4, envInSave: true,
		markers: []string{"st06_10_04.scr", "st01_01.scr"},
	},
	{
		id: "18", cg: 0x5a7520, cgGroupOff: 0, cgEOff: 8, cgSOff: 12, cgCount: 762,
		replay: 0x5aa4d0, replayCount: 34, images: 0x488, events: 0x1584, size: 0x3f94,
		globals: true, options: commonWFL12Options, textRate: 4, envInSave: true,
		markers: []string{"kim_op.scr", "miy_01.scr"},
	},
	{
		id: "20", cg: 0x4a6e60, cgGroupOff: 8, cgSOff: 0, cgCount: 735,
		replay: 0x4a9c58, replayCount: 55, images: 0x150, events: 0x124c, size: 0x141c,
		options: commonWFL2Options, textRate: 4, envInSave: false,
		markers: []string{"asu001.scr", "ev_end.scr"},
	},
}

func (e *wflEdition) headerID() uint32 {
	switch e.id {
	case "02":
		return 0x4a6634
	case "06":
		return 0x4867ec
	case "09":
		return 0x4e35f8
	case "10":
		return 0x516848
	case "12":
		return 0x52d188
	case "15":
		return 0x530dc0
	case "16":
		return 0x5324a8
	case "18":
		return 0x534ec4
	case "20":
		return 0x4893e0
	}
	return 0
}

func (e *wflEdition) initTemplate() []byte {
	b := make([]byte, e.size)
	set := func(off, v int) {
		if off >= 0 && off+4 <= len(b) {
			le.PutUint32(b[off:], uint32(v))
		}
	}
	set(0, int(e.headerID()))
	set(4, 2)
	switch e.id {
	case "06":
		set(0x4c, -2000)
		set(0x70, 0xcff)
	case "20":
		set(0x4c, -2000)
		set(0x70, 0x31f)
	case "12", "16", "18":
		set(0x4c, -1000)
		set(0x70, 12)
	default:
		set(0x4c, -2000)
		set(0x70, 12)
	}
	set(0x6c, -1)
	on := []int{0x8, 0x14, 0x18, 0x1c, 0x20, 0x28, 0x2c, 0x30, 0x38, 0x48, 0x58, 0x5c}
	if e.id == "06" || e.id == "20" {
		on = append(on, 0x24)
	}
	for _, off := range on {
		set(off, 1)
	}
	switch e.id {
	case "10":
		set(0x140, 1)
	case "12", "15", "16", "18":
		set(0x13c, 1)
		set(0x140, 1)
	}
	limit := 0x138
	if e.id == "02" || e.id == "06" || e.id == "20" {
		limit = 0xcc
	}
	for off := 0x74; off <= limit; off += 4 {
		set(off, 1)
	}
	if e.id == "15" {
		set(0x3f68, 3)
	}
	return b
}

func (s *Session) wflEditionPath(root string, e *wflEdition) string {
	if e.envInSave {
		dir := core.FindChildDirectory(root, "SAVE")
		if dir == "" {
			dir = filepath.Join(root, "SAVE")
		}
		return filepath.Join(dir, "env.ini")
	}
	return filepath.Join(root, "env.ini")
}

func (s *Session) matchWFLEdition(p program) *wflEdition {
	if s.vfs != nil || s.rpgNative != nil || s.wideVars && s.rpgNative != nil {
		return nil
	}
	if s.arcs["scr"] == nil || s.arcs["cg_"] == nil || p == nil {
		return nil
	}
	for i := range wflEditions {
		e := &wflEditions[i]
		ok := true
		for _, m := range e.markers {
			if !s.arcs["scr"].Has(m) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		for _, x := range e.exclude {
			if s.arcs["scr"].Has(x) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		sn := p.name(e.cg + uint32(e.cgSOff))
		if !strings.HasPrefix(sn, "s_") && !(e.cgEOff == 0 && strings.HasPrefix(sn, "e_")) {
			continue
		}
			// 校验尾行 dummy 标记（行号与字符串指针位置按已验证几何核对），杜绝跨作误配。
		lastRow := p.at(e.cg + uint32(e.cgCount*16))
		if len(lastRow) < 16 {
			continue
		}
		dummy := false
		for j := 0; j < 4; j++ {
			v := le.Uint32(lastRow[j*4:])
			if v == 99 {
				dummy = true
			}
			if b := p.at(v); len(b) >= 5 && string(b[:5]) == "dummy" {
				dummy = true
			}
		}
		if !dummy {
			continue
		}
		return e
	}
	return nil
}

func (s *Session) readWFLCatalog(root string, p program) bool {
	e := s.matchWFLEdition(p)
	if e == nil {
		return false
	}
	c := &catalog{
		pictures: map[string]int{}, triggers: map[string]int{}, pending: map[int]bool{},
		width: 4, size: e.size, images: e.images, events: e.events, count: e.cgCount, total: e.replayCount,
	}
	c.cg = e.headerID()
	cgArc := s.arcs["cg_"]
	// 缩略图资源：PARTS 版用 s_*.parts（在 partsAlbum.picture 中读取），
	// 早期无 PARTS 版用 bg_ 中真实存在的 s_*.bg_；不存在时沿最近的真实缩略图前向填充。
	thumbExists := func(name string) bool {
		if name == "" {
			return false
		}
		if s.arcs["parts"] != nil && s.arcs["parts"].Has(name+".parts") {
			return true
		}
		if s.arcs["bg_"] != nil && s.arcs["bg_"].Has(name+".bg_") {
			return true
		}
		return false
	}
	lastThumb := ""

	for i := 0; i < e.cgCount; i++ {
		a := e.cg + uint32(i*16)
		row := p.at(a)
		if len(row) < 16 {
			return false
		}
		group := num(row[e.cgGroupOff:])
		en := ""
		sn := ""
		cardThumbRaw := ""
		isNewCard := false
		if e.cgEOff > 0 {
			en = p.name(a + uint32(e.cgEOff))
			sn = p.name(a + uint32(e.cgSOff))
			isNewCard = sn != ""
			cardThumbRaw = sn
		} else if e.id == "09" {
			// 09 行布局：+0 group(0..3)、+8 s_ 差分缩略图、+12 新卡片缩略图（非卡行指向空串）。
			sn = p.name(a + uint32(e.cgSOff))
			en = "e_" + strings.TrimPrefix(sn, "s_")
			rawThumb := p.name(a + 12)
			isNewCard = rawThumb != ""
			cardThumbRaw = rawThumb
		} else {
			// 02/06/20：+0 为 s_ 或 e_ 名，+4 为卡片缩略图（差分行为空串指针）。
			sn = p.name(a)
			if strings.HasPrefix(sn, "s_") {
				en = "e_" + sn[2:]
			} else {
				en = sn
			}
			rawThumb := p.name(a + 4)
			isNewCard = rawThumb != ""
			cardThumbRaw = rawThumb
		}
		if !strings.HasPrefix(en, "e_") || cgArc == nil || !cgArc.Has(en+".cg_") {
			return false
		}
		if cardThumbRaw != "" {
			lastThumb = cardThumbRaw
		} else if thumbExists(sn) {
			lastThumb = sn
		}
		thumbKey := lastThumb
		if thumbKey == "" {
			thumbKey = cardThumbRaw
		}
		tab := wflTabForGroup(e.id, group, en)
		sc := core.Scene{ID: uint32(i), Index: uint32(i), Name: en, Title: en, Images: []string{en}, Group: uint32(max(0, group)), Unlocked: s.allCG}
		c.cardTab = append(c.cardTab, tab)
		c.cardStart = append(c.cardStart, isNewCard)
		c.scenes = append(c.scenes, sc)
		c.thumbs = append(c.thumbs, thumbKey)
		// 同一 e_ 名在表中多次出现时，指向第一张卡片。
		if _, exists := c.pictures[en]; !exists {
			c.pictures[en] = i
		}
	}
	c.unlocked = make([]bool, e.replayCount)
	for i := 0; i < e.replayCount; i++ {
		a := e.replay + uint32(i*20)
		row := p.at(a)
		if len(row) < 20 || num(row[8:]) != 1 {
			return false
		}
		thumb := p.name(a + 4)
		trig := strings.ToLower(p.name(a + 12))
		if trig == "" || trig == "dummy" {
			// trigger 字符串若与脚本名大小写不同，直接按字节解码 PE 字符串再转 lower。
			trig = peStringLower(p, le.Uint32(row[12:]))
		}
		if trig == "" || trig == "dummy" {
			return false
		}
		file := trig
		if !strings.HasSuffix(file, ".scr") {
			file += ".scr"
		}
		if !s.arcs["scr"].Has(file) {
			alt := strings.ToLower(peStringLower(p, le.Uint32(row[16:])))
			if !strings.HasSuffix(alt, ".scr") {
				alt += ".scr"
			}
			if s.arcs["scr"].Has(alt) {
				file = alt
			} else {
				return false
			}
		}
		c.replayThumb = append(c.replayThumb, thumb)
		rg := num(row[0:])
		c.replayGroup = append(c.replayGroup, rg)
		c.entryTab = append(c.entryTab, wflTabForGroup(e.id, rg, thumb))
		c.entries = append(c.entries, file)
		for _, k := range []string{trig, file, strings.TrimSuffix(file, ".scr")} {
			if _, found := c.triggers[k]; !found {
				c.triggers[k] = i
			}
		}
	}
	envPath := s.wflEditionPath(root, e)
	c.bind(envPath, 4)
	s.wflSpec = e
	s.wflBook = c
	s.env = envPath
	s.length = e.size
	s.nativeOptions = e.options
	s.dir = root
	// 同步已解锁回想到 finishedScenes，使原生 partsAlbum 回想页无需改动判定逻辑即可解锁。
	s.syncWFLFinishedScenes()
	return true
}

// wflTabForGroup 把 PE 表的 group 列映射到 albumLayout 对应页的索引。
// 02/06/09/20 的 pages 顺序与 group 顺序不同，显式列出；10/12/15 页顺序与 group 一致。
func wflTabForGroup(id string, group int, name string) int {
	switch id {
	case "02":
		// pages: nat cre sak ris sin oth
		switch group {
		case 1:
			return 0
		case 2:
			return 1
		case 0:
			return 2
		case 4:
			return 3
		case 3:
			return 4
		}
		return 5
	case "06":
		// pages: 雪那 和佳葉 志弦 サリエル その他
		if group >= 0 && group < 5 {
			return group
		}
		return 4
	case "09":
		if group >= 0 && group < 4 {
			return group
		}
		return 3
	case "10":
		// pages: nan kaz say tou oth bad
		if group >= 0 && group < 6 {
			return group
		}
		return 4
	case "12":
		// pages: siz kus mya tom other
		if group >= 0 && group < 5 {
			return group
		}
		return 4
	case "15":
		// pages: sao1 aya1 tkm1 other
		if group >= 0 && group < 4 {
			return group
		}
		return 3
	case "16":
		// pages: fra chl nat ot1 ot2（group 3 为 har/hel/ros，group 4 为 oth）
		if group >= 0 && group < 5 {
			return group
		}
		return 4
	case "18":
		// group: 0=miy 1=mah 2=ota 3=yuu 4=kim 5=pri 6=ssr 7=ex
		// pages: miy mah pri ssr ota yuu kim ext
		switch group {
		case 0:
			return 0
		case 1:
			return 1
		case 5:
			return 2
		case 6:
			return 3
		case 2:
			return 4
		case 3:
			return 5
		case 4:
			return 6
		}
		return 7
	case "20":
		// pages: asu sat min rum kei 000
		if group >= 0 && group < 5 {
			return group
		}
		return 5
	}
	return 0
}

func peStringLower(p program, addr uint32) string {
	b := p.at(addr)
	if len(b) == 0 {
		return ""
	}
	i := bytes.IndexByte(b[:min(260, len(b))], 0)
	if i < 0 {
		return ""
	}
	return strings.ToLower(plain(b[:i]))
}

func (s *Session) wflGalleryCatalog() *catalog {
	if s.wflBook != nil {
		return s.wflBook
	}
	return s.book
}

func (s *Session) syncWFLFinishedScenes() {
	c := s.wflBook
	if c == nil {
		return
	}
	if s.finishedScenes == nil {
		s.finishedScenes = make(map[string]bool)
	}
	for j, ok := range c.unlocked {
		if ok && j < len(c.entries) {
			s.finishedScenes[c.entries[j]] = true
		}
	}
	if s.allCG {
		for _, file := range c.entries {
			s.finishedScenes[file] = true
		}
	}
}

// persistWFLProgress 将 wflBook 的变更与全局变量区写回已验证的 env.ini，
// 严格保留其它未知字段、尾部元数据和 09 的 0x14c 扩展区。
func (c *catalog) mergeWFLFlags(b []byte) {
	if c.width != 4 {
		return
	}
	for off := range c.pending {
		if off < 0 || off+4 > len(b) {
			continue
		}
		val := uint32(0)
		if off >= c.images && off < c.images+c.count*c.width && (off-c.images)%4 == 0 {
			idx := (off - c.images) / 4
			if idx < len(c.scenes) && c.scenes[idx].Unlocked {
				val = 1
			}
		} else if off >= c.events && off < c.events+c.total*c.width && (off-c.events)%4 == 0 {
			idx := (off - c.events) / 4
			if idx < len(c.unlocked) && c.unlocked[idx] {
				val = 1
			}
		}
		le.PutUint32(b[off:], val)
	}
}

func (s *Session) loadGlobalVarsFromEnv(root string) {
	if s.vars == nil {
		s.vars = make(map[int]int32)
	}
	// bind 时 wflSpec 已设置；readProfile 阶段则先探测固定路径中已验证长度的 ENV。
	if s.wflSpec != nil && s.wflSpec.globals {
		if b, err := os.ReadFile(s.wflEditionPath(root, s.wflSpec)); err == nil && len(b) == s.wflSpec.size {
			if s.vars == nil {
				s.vars = make(map[int]int32)
			}
			s.loadGlobalsFromBytes(b)
		}
		return
	}
	for i := range wflEditions {
		e := &wflEditions[i]
		if !e.globals {
			continue
		}
		for _, m := range e.markers {
			if s.arcs["scr"] != nil && s.arcs["scr"].Has(m) {
				if b, err := os.ReadFile(s.wflEditionPath(root, e)); err == nil && len(b) == e.size {
					s.wflSpec = e
					s.loadGlobalsFromBytes(b)
				}
				return
			}
		}
	}
}

func (s *Session) syncWFLGlobalsToBytes(b []byte) {
	if s.wflSpec == nil || !s.wflSpec.globals || len(b) < 0x35a4 {
		return
	}
	for i := 0; i < 2000; i++ {
		le.PutUint32(b[0x16c4+i*4:], uint32(s.vars[65536+i]))
	}
}

func (s *Session) loadGlobalsFromBytes(b []byte) {
	if s.wflSpec == nil || !s.wflSpec.globals || len(b) < 0x35a4 || s.vars == nil {
		return
	}
	for i := 0; i < 2000; i++ {
		s.vars[65536+i] = int32(le.Uint32(b[0x16c4+i*4:]))
	}
}

func (s *Session) saveGlobalsToEnv(path string) {
	if s.wflSpec == nil || !s.wflSpec.globals || path == "" || s.vars == nil {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) != s.wflSpec.size {
		return
	}
	s.syncWFLGlobalsToBytes(b)
	_ = core.AtomicWrite(path, b)
}
