package format

import (
	"encoding/binary"
	"fmt"
	"strings"
	"unicode/utf16"
)

// params.dat 是 Kaguya 引擎的全局配置容器，结构随版本演进：
//
//	[SCR-PARAMS]v05.8
//	├─ GameSystem：分辨率、标题、默认主角名、封包挂载表、设置树、LINK6 密钥……
//	├─ Pattern：资源文件名表、文件映射表、CG/BG 分组
//	└─ SceneLabel：场景（回放）标签表
//
// 各节的读取顺序与版本分支来自 Kaguya_Tool 的 GameScriptParams.cs；
// LINK6 加密 key 的位置与 GARbro ArcLINK.cs 的 ParamsV5Deserializer.GetKey 一致。

const paramsSignaturePrefix = "[SCR-PARAMS]v0"

// paramsVersion 用 major*100+minor 编码版本号。
// 原版 C# 用 double 比较（version >= 5.3），在 Go 里整数比较更可靠且不会踩浮点误差。
type paramsVersion struct {
	major, minor int
}

func (v paramsVersion) atLeast(major, minor int) bool {
	return v.major*100+v.minor >= major*100+minor
}

func (v paramsVersion) String() string {
	return fmt.Sprintf("v0%d.%d", v.major, v.minor)
}

// Params 是 params.dat 的解析结果。
//
// 带 Field 前缀的字段对应 C# 工具里的同名字段：原版没有符号信息，只能按偏移命名，
// 运行时目前不依赖它们，保留是为了不丢信息（改写/回封时需要原样写回）。
type Params struct {
	Version string // 完整签名，如 "[SCR-PARAMS]v05.8"

	// ---- GameSystem ----
	Field4      int16 // 版本 >= 3.0 才有
	Width       int
	Height      int
	ScreenBlock []byte // C# Field_10：屏幕相关的字节块
	Title       string
	SubTitle    string
	Maker       string
	Field2C     byte
	FirstName   string // 默认主角名（玩家可改）
	LastName    string
	Install     []Mount // 需要挂载的封包（含来源介质说明）
	Field44     int32
	Field48     int32
	Field4C     int32
	Field50     int32 // 版本 >= 5.3
	Field54     byte  // 版本 >= 5.5
	// 三个设置树：声音/颜色/窗口。原版用前置标志字节表示是否存在。
	SoundSettings  *SettingTag
	ColorSettings  *SettingTag
	WindowSettings *SettingTag
	Layout         []StructA0 // C# Field_A0，版本 >= 5.3
	BmpKey         []byte     // 版本里存的密钥块（图片/LINK6 共用）
	// EncryptionKey 是 LINK6 条目解密用的 key。
	// GARbro 的读取路径：跳过头部、三个设置树、Layout(count*0xC) 之后
	// 读 int32 长度 + 数据，正好就是这个 BmpKey 块。
	EncryptionKey []byte
	Demos         []Demo      // 版本 >= 5.2
	C8            []string    // 版本 >= 5.1
	Places        []Place     // 版本 >= 5.1
	FieldE0       string      // 版本 >= 5.4
	E4            [][]string  // 版本 >= 5.4
	Thumbnails    []Thumbnail // 版本 >= 5.3
	Scenes        []string
	RegistCg      []RegistCg
	RegistScene   []RegistScene

	// ---- Pattern ----
	// PatternFileLists 保留 FileNameListCollection 的原始结构；
	// PatternFiles 是其中每个条目主名字的扁平表，下标与 FileMap 里的文件号一一对应。
	PatternFileLists []PatternFileList
	PatternFiles     []string
	PatternFileMap   [][]int32
	// PatternItems / PatternIntArrays 是 CG+BG 分组的字符串与整数数组池，
	// PatternEntries 里的下标指向它们（供 VM 的 pattern_entry 统一访问）。
	PatternItems     []string
	PatternIntArrays [][]int32
	PatternEntries   []PatternEntry
	BgGroups         []PatternGroup

	// ---- SceneLabel ----
	CgGroups     []CgGroup // CG 组：名字 + 每个变体展开后的文件名
	SceneEntries []SceneEntry
	SceneLabels  []string // 只要名字（回放菜单用）
}

// SettingTag 是设置树的一个节点（声音/颜色/窗口设置）。
type SettingTag struct {
	Name     string
	Values   []SettingTagItem
	Children []SettingTag
}

type SettingTagItem struct {
	Key   string
	Value string
}

// StructA0 是 C# Field_A0 里的定长记录。
type StructA0 struct {
	Field0 int32
	Field4 int32
	Field8 int32
}

// DemoCommand 是演示脚本的一条命令，Code 决定哪些字段有效：
//
//	0 End / 1 Next / 7 Update：无负载
//	2 Wait：Flags[0] + Ints[0]
//	3 Sound：Flags[0..1] + Strs[0]
//	4 Load：Flags[0] + Strs[0]
//	5 Transit：Strs[0] + Ints[0] + Strs[1]
//	6 Disp：Flags[0..1]
//	8 Move：Flags[0..1] + Ints[0..3]
type DemoCommand struct {
	Code  byte
	Flags []byte
	Ints  []int32
	Strs  []string
}

type Demo struct {
	Name     string
	Commands []DemoCommand
}

type Place struct {
	Name   string
	Field4 int32
}

type Thumbnail struct {
	Name                      string
	List                      []string // 固定 7 个
	Field20, Field24, Field28 int32
}

type RegistCgItem struct {
	Name   string
	X, Y   int32
	FieldC int32
}

type RegistCg struct {
	Name  string
	Items []RegistCgItem
}

type RegistSceneItem struct {
	Name  string
	Files []string
}

type RegistScene struct {
	Name  string
	Items []RegistSceneItem
}

// PatternFileList 对应 FileNameList：
//
//	Type 0：只有名字
//	Type 1：名字 + 一组候选文件名（FileGroup）
//	Type 2：名字 + 例外坐标（ExcPosition）
type PatternFileList struct {
	Name    string
	Type    byte
	Files   []string // Type == 1
	ExcName string   // Type 2 / 3 的原图
	Flip    int32    // Type 3 的 SurfaceFlip 位掩码
	ExcX    int32
	ExcY    int32
}

// PatternGroup 是 CG/BG 分组的一个条目：组名 + FileMap 下标列表。
type PatternGroup struct {
	Name  string
	Items []int32
}

// PatternEntry 把 CG/BG 分组统一成可索引的视图：
// Name 同时登记在 PatternItems[ItemsIndex]，
// 组内的整数列表登记在 PatternIntArrays[IntArrayIndex]。
type PatternEntry struct {
	Name          string
	IsBg          bool
	ItemsIndex    int
	IntArrayIndex int
}

// CgGroup 是鉴赏/CG 菜单用的一组 CG。
// Variants 按 Items 的顺序展开：每个 FileMap 条目可能对应多张图（本体 + 差分）。
type CgGroup struct {
	Name     string
	Items    []int32
	Variants [][]string
}

// SceneEntry 是 SceneLabel 的完整条目；SceneLabels 只收集了 Name。
type SceneEntry struct {
	Name           string
	Field4, Field8 int32
}

// ParseParams parses one complete parameter stream, including the scene labels.
func ParseParams(data []byte) (*Params, error) {
	r := &kaguyaReader{data: data}
	size := 17
	if len(data) >= 17 && string(data[:14]) == "[SCR-PARAMS]v0" && data[14] >= '2' && data[14] <= '5' && data[15] != '.' {
		size = 15
	}
	sig := string(r.take(size))
	if r.err != nil {
		return nil, fmt.Errorf("kaguya: params.dat 截断: %w", r.err)
	}
	version := sig
	if size == 15 {
		version += ".0"
	}
	v, ok := parseParamsVersion(version)
	if !ok {
		return nil, fmt.Errorf("kaguya: 不是 [SCR-PARAMS] 文件（头 %q）", sig)
	}
	if v.major < 5 && size != 15 {
		return nil, fmt.Errorf("kaguya: params.dat %s 暂不支持（参考实现只覆盖 5.x）", v)
	}
	p := &Params{Version: sig}
	readGameSystem(r, p, v)
	readPattern(r, p, v)
	if v.major <= 4 {
		readByteSceneLabels(r, p)
	} else {
		readSceneLabels(r, p)
	}
	if r.err != nil {
		return nil, r.err
	}
	if r.pos != len(data) {
		return nil, fmt.Errorf("kaguya: params.dat 在 0x%x 处解析结束，但文件长 0x%x（结构不匹配）", r.pos, len(data))
	}
	return p, nil
}

func parseParamsVersion(sig string) (paramsVersion, bool) {
	if !strings.HasPrefix(sig, paramsSignaturePrefix) {
		return paramsVersion{}, false
	}
	var v paramsVersion
	if _, err := fmt.Sscanf(sig[len(paramsSignaturePrefix):], "%d.%d", &v.major, &v.minor); err != nil {
		return paramsVersion{}, false
	}
	return v, true
}

func readGameSystem(r *kaguyaReader, p *Params, v paramsVersion) {
	if v.atLeast(3, 0) {
		p.Field4 = r.i16()
	}
	p.Width = int(r.i32())
	p.Height = int(r.i32())
	p.ScreenBlock = r.take(int(r.u8()))
	if v.major <= 4 {
		readByteSystem(r, p)
		return
	}
	p.Title = r.u16String()
	p.SubTitle = r.u16String()
	p.Maker = r.u16String()
	p.Field2C = r.u8()
	p.FirstName = r.u16String()
	p.LastName = r.u16String()

	// Install 表：原版用 u8 计数，每项两个 u16 字符串。
	n := int(r.u8())
	for i := 0; i < n && r.err == nil; i++ {
		p.Install = append(p.Install, Mount{Name: r.u16String(), Source: r.u16String()})
	}

	p.Field44 = r.i32()
	p.Field48 = r.i32()
	p.Field4C = r.i32()
	// The first 5.2 writer already serializes Field50, while other
	// 5.2 streams start directly with the three optional settings tags.
	if v.atLeast(5, 3) || v == (paramsVersion{5, 2}) && r.remaining() >= 7 &&
		binary.LittleEndian.Uint32(r.data[r.pos:]) == 1 && r.data[r.pos+4] == 1 {
		p.Field50 = r.i32()
	}
	if v.atLeast(5, 5) {
		p.Field54 = r.u8()
	}

	if !v.atLeast(5, 2) {
		readLegacyScreen(r, p)
		if v.atLeast(5, 1) {
			readPlaces(r, p)
		}
		return
	}
	// 三个前置标志：非 0 时紧跟一棵 SettingTag 树。
	if r.u8() != 0 {
		p.SoundSettings = readSettingTag(r, 0)
	}
	if r.u8() != 0 {
		p.ColorSettings = readSettingTag(r, 0)
	}
	if r.u8() != 0 {
		p.WindowSettings = readSettingTag(r, 0)
	}

	if v.atLeast(5, 3) {
		n := r.count(12) // 每条 3 个 int32
		for i := 0; i < n && r.err == nil; i++ {
			p.Layout = append(p.Layout, StructA0{Field0: r.i32(), Field4: r.i32(), Field8: r.i32()})
		}
	}

	// BmpKey：int32 长度 + 原始字节。LINK6 的 key 就是它（见文件头注释）。
	n = r.count(1)
	p.BmpKey = r.take(n)
	p.EncryptionKey = p.BmpKey

	if v.atLeast(5, 2) {
		n := int(r.u8())
		for i := 0; i < n && r.err == nil; i++ {
			p.Demos = append(p.Demos, readDemo(r))
		}
	}
	readPlaces(r, p)
	if v.atLeast(5, 4) {
		p.FieldE0 = r.u16String()
		n := r.count(4) // StringListCollection：每个子表至少 4 字节计数
		for i := 0; i < n && r.err == nil; i++ {
			p.E4 = append(p.E4, readStringList(r))
		}
	}
	if v.atLeast(5, 3) {
		// ThumbnailCollection 的计数不是条目数，而是“字段总数”，每条固定 11 个字段。
		fields := r.count(6)
		if fields%11 != 0 {
			r.fail("Thumbnail 字段数 %d 不是 11 的倍数", fields)
		}
		for fields > 0 && r.err == nil {
			t := Thumbnail{Name: r.stringField()}
			for j := 0; j < 7; j++ {
				t.List = append(t.List, r.stringField())
			}
			t.Field20 = r.intField()
			t.Field24 = r.intField()
			t.Field28 = r.intField()
			p.Thumbnails = append(p.Thumbnails, t)
			fields -= 11
		}
	}

	// In early 5.2 the filename dictionary immediately follows Places.
	// An empty first name is followed by the prologue filename.
	if v == (paramsVersion{5, 2}) && hasPatternDictionary(r) {
		return
	}
	n = r.count(6) // 场景名：type(4)+长度(2)+内容
	for i := 0; i < n && r.err == nil; i++ {
		p.Scenes = append(p.Scenes, r.stringField())
	}

	p.RegistCg = readRegistCgs(r)
	p.RegistScene = readRegistScenes(r)
}

// readSettingTag 递归读设置树。深度设上限，避免损坏文件把递归打爆栈。
func readSettingTag(r *kaguyaReader, depth int) *SettingTag {
	if depth > 64 {
		r.fail("SettingTag 嵌套过深")
		return nil
	}
	t := &SettingTag{Name: r.u16String()}
	n := r.count(4) // 每项至少两个空字符串
	for i := 0; i < n && r.err == nil; i++ {
		t.Values = append(t.Values, SettingTagItem{Key: r.u16String(), Value: r.u16String()})
	}
	n = r.count(2)
	for i := 0; i < n && r.err == nil; i++ {
		if child := readSettingTag(r, depth+1); child != nil {
			t.Children = append(t.Children, *child)
		}
	}
	return t
}

func readDemo(r *kaguyaReader) Demo {
	d := Demo{Name: r.u16String()}
	if sig := string(r.take(9)); r.err == nil && sig != "[Demo3.0]" {
		r.fail("未支持的演示数据签名 %q", sig)
		return d
	}
	n := int(r.i16())
	if n < 0 || n > r.remaining()/2 {
		r.fail("演示命令数 %d 非法", n)
		return d
	}
	for i := 0; i < n && r.err == nil; i++ {
		start := r.pos
		cmd := DemoCommand{Code: r.u8()}
		size := int(r.u8())
		switch cmd.Code {
		case 0, 1, 7: // End / Next / Update
		case 2: // Wait
			cmd.Flags = append(cmd.Flags, r.u8())
			cmd.Ints = append(cmd.Ints, r.i32())
		case 3: // Sound
			cmd.Flags = append(cmd.Flags, r.u8(), r.u8())
			cmd.Strs = append(cmd.Strs, r.byteString())
		case 4: // Load
			cmd.Flags = append(cmd.Flags, r.u8())
			cmd.Strs = append(cmd.Strs, r.byteString())
		case 5: // Transit
			cmd.Strs = append(cmd.Strs, r.byteString())
			cmd.Ints = append(cmd.Ints, r.i32())
			cmd.Strs = append(cmd.Strs, r.byteString())
		case 6: // Disp
			cmd.Flags = append(cmd.Flags, r.u8(), r.u8())
		case 9: // Set the starting offset of a scrolling credits layer.
			cmd.Flags = append(cmd.Flags, r.u8())
			cmd.Ints = append(cmd.Ints, r.i32(), r.i32())
		case 8: // Move
			cmd.Flags = append(cmd.Flags, r.u8())
			// The original short form uses one byte for the duration,
			// the scrolling credits use a little-endian 32-bit tick count.
			if size == 23 {
				cmd.Ints = append(cmd.Ints, r.i32())
			} else {
				cmd.Ints = append(cmd.Ints, int32(r.u8()))
			}
			for range 4 {
				cmd.Ints = append(cmd.Ints, r.i32())
			}
		default:
			r.fail("未支持的演示命令 %d", cmd.Code)
		}
		if r.err == nil && r.pos != start+size {
			// size 是命令自身的字节长度（含 code/size 两字节），对不上说明解析错位。
			r.fail("演示命令 %d 长度不符：声明 %d，实际 %d", cmd.Code, size, r.pos-start)
		}
		d.Commands = append(d.Commands, cmd)
	}
	return d
}

// readStringList 对应 C# StringList：int32 计数 + 若干 u16 字符串。
func readStringList(r *kaguyaReader) []string {
	n := r.count(2)
	out := make([]string, 0, n)
	for i := 0; i < n && r.err == nil; i++ {
		out = append(out, r.u16String())
	}
	return out
}

func readRegistCgs(r *kaguyaReader) []RegistCg {
	fields := r.count(6) // 字段总数：每组 2 + 3*条目数
	var out []RegistCg
	consumed := 0
	for consumed < fields && r.err == nil {
		g := RegistCg{Name: r.stringField()}
		consumed++
		n := int(r.intField())
		consumed++
		if n < 0 || n > (fields-consumed)/3 {
			r.fail("RegistCg 条目数 %d 非法（剩余字段 %d）", n, fields-consumed)
			break
		}
		for j := 0; j < n && r.err == nil; j++ {
			it := RegistCgItem{Name: r.stringField()}
			consumed++
			it.X, it.Y = r.coord2dField()
			consumed++
			it.FieldC = r.intField()
			consumed++
			g.Items = append(g.Items, it)
		}
		out = append(out, g)
	}
	return out
}

func readRegistScenes(r *kaguyaReader) []RegistScene {
	fields := r.count(6)
	// The modern item stores a thumbnail and a list of replay labels.
	// A thumbnail can point at more than one replay. Older files store
	// one label directly, with no list count.
	if out, ok := tryRegistScenes(r, fields, true); ok {
		return out
	}
	if out, ok := tryRegistScenes(r, fields, false); ok {
		return out
	}
	r.fail("RegistScene 表解析失败（字段总数 %d）", fields)
	return nil
}

// tryRegistScenes 在副本上试解析，成功且字段数吻合才推进原 reader。
func tryRegistScenes(r *kaguyaReader, fields int, counted bool) ([]RegistScene, bool) {
	sub := &kaguyaReader{data: r.data, pos: r.pos}
	var out []RegistScene
	for fields > 0 && sub.err == nil {
		if fields < 2 {
			return nil, false
		}
		g := RegistScene{Name: sub.stringField()}
		n := int(sub.intField())
		fields -= 2
		if n < 0 || n > fields/2 {
			return nil, false
		}
		for j := 0; j < n && sub.err == nil; j++ {
			if fields < 2 {
				return nil, false
			}
			it := RegistSceneItem{Name: sub.stringField()}
			fields--
			labels := 1
			if counted {
				labels = int(sub.intField())
				fields--
			}
			if labels < 0 || labels > fields {
				return nil, false
			}
			it.Files = make([]string, labels)
			for i := range it.Files {
				it.Files[i] = sub.stringField()
			}
			if !counted && sub.err == nil {
				// 旧版是场景名、缩略图。统一成新版顺序后，回想解锁
				// 和脚本跳转都能直接按 SceneLabel 的原始下标查询。
				it.Name, it.Files[0] = it.Files[0], it.Name
			}
			fields -= labels
			g.Items = append(g.Items, it)
		}
		out = append(out, g)
	}
	if sub.err != nil || fields != 0 {
		return nil, false
	}
	r.pos = sub.pos
	return out, true
}

func readPattern(r *kaguyaReader, p *Params, v paramsVersion) {
	// Early writers use the same filename list, but no typed scene
	// registration tables. The short form may omit an empty filename list.
	if v.major <= 4 {
		r.patternKey = r.u8()
		r.byteNames = true
	}
	if v.atLeast(5, 4) || r.byteNames || hasPatternDictionary(r) {
		n := r.count(3) // FileNameList：名字至少 2 字节 + 类型 1 字节
		for i := 0; i < n && r.err == nil; i++ {
			l := PatternFileList{Name: r.patternName()}
			// v2/v3 的资源名后直接跟下一个名字，没有候选数量。
			if v.major >= 4 {
				l.Type = r.u8()
			}
			// 5.4–5.6 store the number of alternate names in this byte.
			// 5.7 repurposed it as a tag and widened the list count.
			if !v.atLeast(5, 7) && l.Type != 0 {
				count := int(l.Type)
				l.Type = 1
				for j := 0; j < count && r.err == nil; j++ {
					l.Files = append(l.Files, r.patternName())
				}
			} else {
				switch l.Type {
			case 0:
			case 1:
				c := r.count(2)
				for j := 0; j < c && r.err == nil; j++ {
					l.Files = append(l.Files, r.patternName())
				}
			case 2:
				l.ExcName = r.u16String()
				l.ExcX = r.i32()
				l.ExcY = r.i32()
			case 3:
				// 镜像背景只记录原图和变换标志。下一项可能又是镜像，
				// 把标志当成文件数会吞掉下一条的名字和类型。
				l.ExcName = r.u16String()
				l.Flip = r.i32()
			default:
				r.fail("未知的 FileNameList 类型 %d", l.Type)
				}
			}
			p.PatternFileLists = append(p.PatternFileLists, l)
		}
		// 扁平名字表：FileMap 里的文件号直接索引这张表，所以这里只放主名字，
		// type 1 的组内候选保留在 PatternFileLists 里。
		for _, l := range p.PatternFileLists {
			name := l.Name
			if l.Type == 3 {
				name = l.ExcName
			}
			p.PatternFiles = append(p.PatternFiles, name)
		}
	}

	n := r.count(1) // FileMap：u8 计数 + int32 数组
	for i := 0; i < n && r.err == nil; i++ {
		c := int(r.u8())
		if c > r.remaining()/4 {
			r.fail("FileMap[%d] 元素数 %d 非法", i, c)
			break
		}
		arr := make([]int32, 0, c)
		for j := 0; j < c; j++ {
			arr = append(arr, r.i32())
		}
		p.PatternFileMap = append(p.PatternFileMap, arr)
	}

	cg := readGroupCollection(r, v)
	bg := readGroupCollection(r, v)
	p.BgGroups = bg

	for _, g := range cg {
		group := CgGroup{Name: g.Name, Items: g.Items}
		for _, fi := range g.Items {
			var files []string
			if fi >= 0 && int(fi) < len(p.PatternFileMap) {
				for _, idx := range p.PatternFileMap[fi] {
					if idx >= 0 && int(idx) < len(p.PatternFiles) {
						files = append(files, p.PatternFiles[idx])
					}
				}
			}
			group.Variants = append(group.Variants, files)
		}
		p.CgGroups = append(p.CgGroups, group)
	}

	addGroups := func(groups []PatternGroup, isBg bool) {
		for _, g := range groups {
			p.PatternEntries = append(p.PatternEntries, PatternEntry{
				Name:          g.Name,
				IsBg:          isBg,
				ItemsIndex:    len(p.PatternItems),
				IntArrayIndex: len(p.PatternIntArrays),
			})
			p.PatternItems = append(p.PatternItems, g.Name)
			p.PatternIntArrays = append(p.PatternIntArrays, g.Items)
		}
	}
	addGroups(cg, false)
	addGroups(bg, true)
}

func readGroupCollection(r *kaguyaReader, v paramsVersion) []PatternGroup {
	n := r.count(2)
	out := make([]PatternGroup, 0, n)
	for i := 0; i < n && r.err == nil; i++ {
		g := PatternGroup{Name: r.patternName()}
		var c int
		if v.atLeast(5, 6) {
			c = int(r.i16()) // 5.6 起元素数升级为 int16
		} else {
			c = int(r.u8())
		}
		if c < 0 || c > r.remaining()/4 {
			r.fail("分组 %q 的元素数 %d 非法", g.Name, c)
			break
		}
		g.Items = make([]int32, 0, c)
		for j := 0; j < c; j++ {
			g.Items = append(g.Items, r.i32())
		}
		out = append(out, g)
	}
	return out
}

func readSceneLabels(r *kaguyaReader, p *Params) {
	n := r.count(14) // 每条：字符串字段(type+len) + 2 个 int32
	for i := 0; i < n && r.err == nil; i++ {
		e := SceneEntry{Name: r.u16String()} // 这里没有 type 标签
		e.Field4 = r.i32()
		e.Field8 = r.i32()
		p.SceneEntries = append(p.SceneEntries, e)
		p.SceneLabels = append(p.SceneLabels, e.Name)
	}
}

// kaguyaReader 是带粘性错误的顺序二进制读取器：越界只记录一次错误，
// 后续调用变成空操作，避免每个字段都写 if err != nil。
type kaguyaReader struct {
	patternKey byte
	byteNames bool
	data []byte
	pos  int
	err  error
}

func (r *kaguyaReader) remaining() int { return len(r.data) - r.pos }

func (r *kaguyaReader) fail(format string, args ...any) {
	if r.err == nil {
		r.err = fmt.Errorf("kaguya: offset 0x%x: %s", r.pos, fmt.Sprintf(format, args...))
	}
}

func (r *kaguyaReader) need(n int) bool {
	if r.err != nil {
		return false
	}
	if n < 0 || n > len(r.data)-r.pos {
		r.fail("需要 %d 字节，只剩 %d", n, len(r.data)-r.pos)
		return false
	}
	return true
}

func (r *kaguyaReader) u8() byte {
	if !r.need(1) {
		return 0
	}
	v := r.data[r.pos]
	r.pos++
	return v
}

func (r *kaguyaReader) u16() uint16 {
	if !r.need(2) {
		return 0
	}
	v := binary.LittleEndian.Uint16(r.data[r.pos:])
	r.pos += 2
	return v
}

func (r *kaguyaReader) i16() int16 { return int16(r.u16()) }

func (r *kaguyaReader) i32() int32 {
	if !r.need(4) {
		return 0
	}
	v := int32(binary.LittleEndian.Uint32(r.data[r.pos:]))
	r.pos += 4
	return v
}

func (r *kaguyaReader) take(n int) []byte {
	if !r.need(n) {
		return nil
	}
	b := r.data[r.pos : r.pos+n]
	r.pos += n
	return b
}

// count 读 int32 集合计数并做健全性检查：每个元素至少 minBytes，
// 这样截断/损坏的输入不会先分配巨量内存再失败。
func (r *kaguyaReader) count(minBytes int) int {
	n := int(r.i32())
	if r.err != nil {
		return 0
	}
	if n < 0 || (minBytes > 0 && n > r.remaining()/minBytes) {
		r.fail("非法元素个数 %d（剩余 %d 字节）", n, r.remaining())
		return 0
	}
	return n
}

// u16String 是原版的 "word length unicode string"：u16 字节长度 + UTF-16LE。
func (r *kaguyaReader) u16String() string {
	n := int(r.u16())
	if r.err != nil {
		return ""
	}
	return decodeUTF16LE(r.take(n))
}

// byteString 是 "byte length unicode string"（演示命令里用）。
func (r *kaguyaReader) byteString() string {
	n := int(r.u8())
	if r.err != nil {
		return ""
	}
	return decodeUTF16LE(r.take(n))
}

// stringField 是带类型标签的字符串：int32 类型 0 + u16 字符串。
func (r *kaguyaReader) stringField() string {
	t := r.i32()
	if r.err != nil {
		return ""
	}
	if t != 0 {
		r.fail("字段类型 %d，期望字符串(0)", t)
		return ""
	}
	return r.u16String()
}

// intField 是带类型标签的整数：int32 类型 1 + int32。
func (r *kaguyaReader) intField() int32 {
	t := r.i32()
	if r.err != nil {
		return 0
	}
	if t != 1 {
		r.fail("字段类型 %d，期望整数(1)", t)
		return 0
	}
	return r.i32()
}

// coord2dField 是带类型标签的坐标：int32 类型 2 + x + y。
func (r *kaguyaReader) coord2dField() (int32, int32) {
	t := r.i32()
	if r.err != nil {
		return 0, 0
	}
	if t != 2 {
		r.fail("字段类型 %d，期望坐标(2)", t)
		return 0, 0
	}
	return r.i32(), r.i32()
}

func decodeUTF16LE(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[i*2:])
	}
	return string(utf16.Decode(u))
}
