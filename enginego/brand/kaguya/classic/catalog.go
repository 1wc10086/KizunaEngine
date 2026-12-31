package classic

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/core"
)

// 每个版本的原程序都有独立的鉴赏目录。这里只读磁盘中的 PE 数据段，
// 不加载或执行游戏代码。VA 不是文件偏移，所有指针都要经过节边界检查。
type section struct {
	base uint64
	data []byte
}
type program []section

func sections(b []byte) program {
	if len(b) < 64 || string(b[:2]) != "MZ" {
		return nil
	}
	p := num(b[60:])
	if p < 0 || p > len(b)-56 || string(b[p:p+4]) != "PE\x00\x00" || word(b[p+24:]) != 0x10b {
		return nil
	}
	base := uint64(le.Uint32(b[p+52:]))
	n := word(b[p+6:])
	q := p + 24 + word(b[p+20:])
	if n > 96 || q > len(b)-40*n {
		return nil
	}
	var out program
	for j := 0; j < n; j++ {
		row := b[q+j*40:]
		off, size := num(row[20:]), num(row[16:])
		if off >= 0 && size > 0 && off <= len(b)-size {
			out = append(out, section{base + uint64(le.Uint32(row[12:])), b[off : off+size]})
		}
	}
	return out
}
func (p program) at(addr uint32) []byte {
	for _, s := range p {
		if i := uint64(addr) - s.base; i < uint64(len(s.data)) {
			return s.data[i:]
		}
	}
	return nil
}
func (p program) name(addr uint32) string {
	b := p.at(addr)
	if len(b) < 4 {
		return ""
	}
	b = p.at(le.Uint32(b))
	n := bytes.IndexByte(b[:min(260, len(b))], 0)
	if n < 1 {
		return ""
	}
	return strings.ToLower(plain(b[:n]))
}

type edition struct {
	cg            uint32
	stride, count int
	replay        uint32
	step, total   int
	// 存档中的字节偏移。ADV 用 DWORD，LINK3 用单字节。零表示未确认。
	size, images, events int
}

// LINK3 的三种同族版本在混音器之后序列化每人 12 字节，再写
// 12 字节选项及 102 字节姓名、显示参数和开关。随后是两张连续的
// 字节表，长度分别来自原程序的合成表行数与回想入口数。
var editions = []edition{
	{0x4e65f8, 6, 809, 0x4ebb88, 1, 57, 1108, 242, 1051},
	{0x4fd300, 2, 176, 0x4fddf8, 2, 16, 418, 226, 402},
	{0x51a3e0, 2, 540, 0x51b8d0, 2, 29, 807, 238, 778},
	{0x49ed18, 5, 657, 0x4a2af0, 2, 48, 829, 124, 781},
	{0x4cc410, 4, 468, 0x4ce730, 2, 58, 722, 196, 664},
	{0x4d7b50, 5, 958, 0x4dcbe0, 1, 48, 2330, 202, 1160},
	{0x49c158, 3, 379, 0x49d330, 5, 32, 5024, 0x59 * 4, 0x498 * 4},
	{0x42da48, 3, 372, 0x42ebd0, 5, 64, 0x80c, 0x23 * 4, 0x1bd * 4},
	{0x46c0a0, 3, 459, 0x46d638, 5, 77, 3080, 0x32 * 4, 0x2b2 * 4},
	{0x4a8790, 3, 1082, 0x4aba60, 5, 48, 4992, 0x51 * 4, 0x490 * 4},
	{0x4a43b8, 4, 732, 0x4a7190, 5, 55, 5008, 0x55 * 4, 0x494 * 4},
	{0x49aa80, 4, 473, 0x49c828, 5, 73, 0x1410, 0x54 * 4, 0x493 * 4},
	{0x4a9618, 4, 469, 0x4ab380, 5, 37, 5020, 0x58 * 4, 0x497 * 4},
}

type catalog struct {
	campusItems                         map[string]campusItem
	places                              *linkPlaces
	linkRoom                            *linkRoomLayout
	special                             *railwayRoom
	railFlags                           map[int]bool
	room                                *roomLayout
	story                               *storyTables
	music                               []musicRow
	dvd                                 []dvdMount
	endings                             [6]int32
	onnaGlobals                         [20]int32
	cafeGlobals                         [22]int32
	invalidEndings, gunRoute, hiroRoute bool
	academyGlobal1140                  int32
	academyMenuEnabled                 bool
	mounts                              []albumMount
	order                               [][]int
	groups                              [6][]int
	unsaved                             bool
	prologue, linkDirty                 bool
	schoolKeys                          [2]bool
	edition
	scenes             []core.Scene
	thumbs             []string
	entries            []string
	unlocked           []bool
	replayGroup        []int
	replayThumb        []string
	cardTab            []int
	cardStart          []bool
	entryTab           []int
	dvdGlobals         map[int]int32
	pictures, triggers map[string]int
	path               string
	width              int
	pending            map[int]bool
}

func (s *Session) readCatalog(root string) {
	files, _ := os.ReadDir(root)
	for _, f := range files {
		if !strings.EqualFold(filepath.Ext(f.Name()), ".exe") {
			continue
		}
		path := filepath.Join(root, f.Name())
		st, err := os.Stat(path)
		if err != nil || !st.Mode().IsRegular() || st.Size() > 16<<20 {
			continue
		}
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		p := sections(b)
		if s.partyData==nil { s.partyData=s.dungeonStatsFrom(p) }
		if len(s.ui.dialogs) == 0 {
			s.ui.dialogs = dialogResources(b, p)
			s.ui.commands = menuCommands(b, p)
		}
		if a := s.readLink3Album(p); a != nil {
			s.linkAlbum = a
			s.readLink3Progress(root, p, a)
			return
		}
		if s.readWFLCatalog(root, p) {
			return
		}
		if s.readEarlyGallery(root, p) {
			return
		}
		if s.plain && s.layout.size == 0x444 {
			if c := s.adv01Catalog(p); c != nil {
				s.book = c
				c.bind(filepath.Join(root, "env.ini"), 4)
				return
			}
		}
		for _, e := range editions {
			if (s.vfs == nil) != (e.step == 5) {
				continue
			}
			c := s.parseCatalog(p, e)
			if c == nil {
				continue
			}
			s.book = c
			c.story = p.storyTables(e.cg)
			c.places = p.linkPlaces(e.cg)
			if e.cg == 0x4fd300 {
				c.campusItems = p.campusInventory()
			}
			c.room = p.sceneLayout(e.cg)
			c.special = p.railwayRoom(c)
			c.linkRoom = p.linkSceneLayout(c)
			c.music = p.musicRows(e.cg)
			s.readVoices(p)
			s.readOldVoiceMaps(p)
			if e.cg == 0x49aa80 {
				c.dvd = p.dvdMounts()
			}
			if s.book.cg == 0x51a3e0 {
				s.clinicTables = p.clinicTables()
				s.schedule = p.clinicSchedule()
			}
			if s.vfs == nil {
				c.bind(filepath.Join(root, "env.ini"), 4)
			} else {
				// 此版原程序只写前 1208 字节。较长的活动文件尾部有附加数据，
				// 合并时保留整个尾部，不对其作任何转换。
				if e.cg == 0x4d7b50 && s.length == 1208 {
					c.size = s.length
				}
				c.bind(s.env, 1)
			}
			return
		}
	}
}
func (s *Session) parseCatalog(p program, e edition) *catalog {
	c := &catalog{edition: e, pictures: map[string]int{}, triggers: map[string]int{}, pending: map[int]bool{}}
	for i := 0; i < e.total; i++ {
		a := e.replay + uint32(i*e.step*4)
		key := p.name(a)
		file := key
		if s.vfs == nil {
			if key == "" {
				return nil
			}
			key += ".scr"
			file = p.name(a-4) + ".scr"
			if s.arcs["scr"] == nil || !s.arcs["scr"].Has(file) {
				return nil
			}
		} else if !strings.HasSuffix(file, ".scr") || !s.vfs.HasEntry("scr.arc", file) {
			return nil
		}
		c.entries = append(c.entries, file)
		if _, found := c.triggers[key]; !found {
			c.triggers[key] = i
		}
		if s.vfs == nil && e.step == 5 {
			// WFL1 回想行首在 Go replay 指针之前 16 字节：group、缩略图、有效位、
			// 回放脚本、解锁触发串。B+16（Go 的 e.replay）是触发键而非文件名。
			if row := p.at(a - 16); len(row) >= 12 {
				c.replayGroup = append(c.replayGroup, num(row))
				c.replayThumb = append(c.replayThumb, p.name(a-12))
			} else {
				c.replayGroup = append(c.replayGroup, 0)
				c.replayThumb = append(c.replayThumb, "")
			}
			bare := strings.TrimSuffix(key, ".scr")
			if bare != "" {
				if _, found := c.triggers[bare]; !found {
					c.triggers[bare] = i
				}
			}
			// 少数脚本直接用回放脚本文件名调用 0x49；让两种名字都能查到，
			// 但不覆盖已经登记的原解锁触发键。
			if _, found := c.triggers[file]; !found {
				c.triggers[file] = i
			}
		}
	}
	c.unlocked = make([]bool, e.total)
	for i := 0; i < e.count; i++ {
		a := e.cg + uint32(i*e.stride*4)
		name := p.name(a)
		thumb := ""
		var parts []string
		if s.vfs == nil {
			if !strings.HasPrefix(name, "s_") {
				return nil
			}
			name = "e_" + name[2:]
			if arc := s.arcs["cg_"]; arc == nil || !arc.Has(name+".cg_") {
				return nil
			}
			parts = []string{name}
		} else {
			for k := range e.stride {
				r := p.at(a + uint32(k*4))
				if len(r) < 4 {
					return nil
				}
				if le.Uint32(r) == 0 {
					continue
				}
				part := p.name(a + uint32(k*4))
				if !strings.HasSuffix(part, ".cgd") {
					return nil
				}
				if e.stride == 2 && k == 0 {
					thumb = part
					continue
				}
				parts = append(parts, part)
			}
			if len(parts) == 0 {
				return nil
			}
			name = strings.TrimSuffix(parts[0], ".cgd")
			if !s.vfs.HasEntry("cgd.arc", name+".bmp") && !s.vfs.HasEntry("cgd.arc", name+".alp") {
				return nil
			}
		}
		id := uint32(i)
		sc := core.Scene{ID: id, Index: id, Name: name, Title: name, Images: parts, Unlocked: s.allCG}
		if s.vfs == nil {
			// ADV CG 行在 s_ 指针前两个 DWORD 是分组号：a-8 为大类、a-4 为角色页签。
			if raw := p.at(a - 4); len(raw) >= 4 {
				g := num(raw)
				if g >= 0 {
					sc.Group = uint32(g)
				}
			}
		}
		c.scenes = append(c.scenes, sc)
		c.thumbs = append(c.thumbs, thumb)
		// 双列版本的脚本同时引用缩略图和大图，解锁键包含两列，绘制只使用大图。
		key := strings.Join(parts, "\x00")
		if thumb != "" {
			key = thumb + "\x00" + key
		}
		c.pictures[key] = i
	}
	c.order = p.galleryOrder(e.cg)
	return c
}

// 绑定前校验整个表，保留未识别版本的原始进度。全开 CG 和回想不是同一开关。
func (c *catalog) bind(path string, width int) {
	if c.size == 0 || c.images == 0 || (c.events == 0 && c.total > 0) || path == "" {
		return
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() != int64(c.size) {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) != c.size {
		return
	}
	value := func(i int) int {
		if width == 1 {
			return int(b[i])
		}
		return num(b[i:])
	}
	for _, r := range [][2]int{{c.images, c.count}, {c.events, c.total}} {
		if r[0]+r[1]*width > len(b) {
			return
		}
		for j := 0; j < r[1]; j++ {
			if v := value(r[0] + j*width); v != 0 && v != 1 {
				return
			}
		}
	}
	for j := range c.scenes {
		c.scenes[j].Unlocked = value(c.images+j*width) == 1
	}
	for j := range c.unlocked {
		c.unlocked[j] = value(c.events+j*width) == 1
	}
	c.readLinkProgress(b)
	c.loadRouteFlags(b)
	c.path = path
	c.width = width
}
func (c *catalog) mark(base, j int) {
	if c.path == "" {
		c.unsaved = true
		return
	}
	// 内存态 catalog（如新建环境档前的测试/会话）width 可能尚未绑定，不能因此丢掉 unsaved。
	off := base + j*c.width
	if c.width <= 0 || j < 0 || off < 0 || off+c.width > c.size {
		return
	}
	c.pending[off] = true
}
func (s *Session) flushProgress() error {
	if wc := s.wflBook; wc != nil {
		if wc.unsaved && s.blankEnv != nil {
			return s.createEnvironment(bytes.Clone(s.blankEnv))
		}
		s.saveGlobalsToEnv(wc.path)
		if wc.path != "" && len(wc.pending) > 0 {
			b, err := os.ReadFile(wc.path)
			if err != nil || len(b) != wc.size {
				return bad
			}
			wc.mergeWFLFlags(b)
			if err = core.AtomicWrite(wc.path, b); err != nil {
				return err
			}
			clear(wc.pending)
			s.syncWFLFinishedScenes()
		}
		return nil
	}
	c := s.book
	// 未应用过设置的新游戏也要保存首个解锁。只在获得进度后创建环境档，
	// 避免仅浏览标题或取消设置就生成文件。已有未识别的文件仍然禁止覆盖。
	if c != nil && c.unsaved && s.blankEnv != nil {
		return s.createEnvironment(bytes.Clone(s.blankEnv))
	}
	// 已存在、未通过格式校验的环境档没有可写路径。保留内存进度，
	// 避免序章事件尝试读取空路径，或把不认识的版本覆盖成默认档。
	if c == nil || c.path == "" || len(c.pending) == 0 && !c.linkDirty {
		return nil
	}
	b, err := os.ReadFile(c.path)
	if err != nil {
		return err
	}
	if len(b) != c.size {
		return bad
	}
	// 重新读取，避免用打开游戏时的快照覆盖设置页或其他进程的新进度。
	for pos := range c.pending {
		if pos < 0 || pos >= len(b) || c.width == 4 && pos+4 > len(b) {
			return bad
		}
		if c.cg == 0x46c0a0 && c.width == 4 && pos >= cafeGlobalsBase && pos < cafeGlobalsBase+len(c.cafeGlobals)*4 {
			le.PutUint32(b[pos:], uint32(c.cafeGlobals[(pos-cafeGlobalsBase)/4]))
			continue
		}
		if c.cg == 0x49aa80 && c.width == 4 && dvdField(dvdEnvBase+pos) {
			le.PutUint32(b[pos:], uint32(c.dvdGlobals[dvdEnvBase+pos]))
			continue
		}
		// 初回版的物品选择器也可由脚本清零，不能像 CG 解锁位一样只做置位。
		if c.cg == 0x42da48 && c.width == 4 && pos >= onnaFlags && pos < onnaFlags+len(c.onnaGlobals)*4 {
			le.PutUint32(b[pos:], uint32(c.onnaGlobals[(pos-onnaFlags)/4]))
			continue
		}
		if c.width == 4 && num(b[pos:]) != 0 && num(b[pos:]) != 1 || b[pos] > 1 {
			return bad
		}
		b[pos] = 1
	}
	if c.linkDirty {
		c.mergeLinkProgress(b)
	}
	if err = core.AtomicWrite(c.path, b); err == nil {
		c.linkDirty = false
		clear(c.pending)
	}
	return err
}

// 鉴赏页的角色顺序独立于合成表顺序。部分作品会把开场 CG 和共通事件
// 插入不同角色的中间页，不能按文件名前缀或平均页数划分。
func (p program) galleryOrder(id uint32) [][]int {
	var table uint32
	tabs, step := 5, 2
	switch id {
	case 0x4e65f8:
		table, step = 0x4ebb74, 12
	case 0x4fd300:
		table, tabs = 0x4fdde0, 6
	case 0x51a3e0:
		table, tabs = 0x51b8b4, 7
	case 0x49ed18:
		table = 0x4a2ad8
	case 0x4cc410:
		table = 0x4ce71c
	case 0x4d7b50:
		table = 0x4dcbc8
	default:
		return nil
	}
	indices := p.at(table)
	if len(indices) < tabs*4 {
		return nil
	}
	out := make([][]int, tabs)
	for j := range tabs {
		row := p.at(le.Uint32(indices[j*4:]))
		for {
			if len(row) < 2 || len(out[j]) > 128 {
				return nil
			}
			k := word(row)
			if k == 0xffff {
				break
			}
			if len(row) < step {
				return nil
			}
			out[j] = append(out[j], k)
			row = row[step:]
		}
	}
	return out
}
