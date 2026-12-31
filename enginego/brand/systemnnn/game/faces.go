package game

// Faces 移植自 platform/scene/src/dialogue_features.cpp：
// 按说话人选择立绘、维护 PC 存档里的 face 扩展字。
//
// 为什么不渲染：宿主用 Flutter 绘制立绘。这里只解析配置、决定
// "哪张图、哪个表情、哪个位置"，并把状态写进可存档的字表。

import (
	"errors"
	"strconv"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
)

const (
	faceFirstSlot  = 253
	faceSecondSlot = 252
	facePinnedFace = 254
	facePinSide    = 255
)

// FaceSaveState 是 face 扩展的存档载荷（256 个字）。
type FaceSaveState struct {
	Words       [256]int32
	PinNext     bool
	SpeakerSide int
}

type faceAnimation struct {
	Type, Frames, Speed int
	WaitMin, WaitMax    int
}

type faceCharacter struct {
	Name       string
	Image      string
	Animations []faceAnimation
}

// Faces 是立绘选择器。
type Faces struct {
	state      FaceSaveState
	characters []faceCharacter
	depth      int
	count      int
	width      int
	height     int
	x          [2]int
	y          [2]int
	saveWords  int
}

// Configure 读取 init/face.xtx 与 spt/facelist.xtx 建立角色表。
// 配置错误返回 error；调用方按参考实现记录警告并继续（不启用立绘）。
func (f *Faces) Configure(depth int, root string, encode resource.FilenameEncoder) error {
	f.depth = depth
	setupText, err := nnnruntime.Read(root, "init", "face.xtx", encode)
	if err != nil {
		return err
	}
	setup := nnnruntime.NewNameListSetup(setupText)
	if setup.Err() != nil {
		return setup.Err()
	}
	table, err := nnnruntime.Read(root, "spt", "facelist.xtx", encode)
	if err != nil {
		return err
	}
	tag, ok := setup.Field("filenameTag")
	if !ok {
		tag = "ta_sys_face"
	}
	custom := setup.Integer("customFaceNameFlag", 0) != 0
	f.count = clampInt(int(setup.Integer("facePrintNumber", 1)), 1, 2)
	f.x[0] = dialogueCoordinate(int(setup.Integer("printX", 10)))
	f.x[1] = dialogueCoordinate(int(setup.Integer("printX2", int32(f.x[0]))))
	f.y[0] = dialogueCoordinate(int(setup.Integer("printY", 400)))
	f.y[1] = dialogueCoordinate(int(setup.Integer("printY2", int32(f.y[0]))))
	f.width = clampInt(int(setup.Integer("sizeX", 160)), 1, 4096)
	f.height = clampInt(int(setup.Integer("sizeY", 160)), 1, 4096)

	cursor := 0
	var pair [2]string
	types := 1
	for len(f.characters) < faceSecondSlot {
		ok, err := nnnruntime.ReadNameRow(table, &cursor, pair[:])
		if err != nil || !ok {
			break
		}
		id := len(f.characters)
		f.characters = append(f.characters, faceCharacter{})
		if id == 0 {
			continue
		}
		character := &f.characters[id]
		suffix := strconv.Itoa(id)
		character.Name = resource.FoldCP932(pair[1])
		specific, hasSpecific := "", false
		if custom {
			specific, hasSpecific = setup.Field("filenameFace" + suffix)
		}
		if hasSpecific {
			character.Image = systemArt(specific)
		} else {
			character.Image = systemArt(tag + suffix)
		}
		types = clampInt(int(setup.Integer("face"+suffix+"TypeNumber",
			setup.Integer("faceType"+suffix, int32(types)))), 1, 256)
		animation := faceAnimation{Type: 1, Frames: 1, Speed: 1}
		for kind := 0; kind <= types; kind++ {
			key := "face" + suffix + "Type" + strconv.Itoa(kind)
			animation.Frames = clampInt(int(setup.Integer(key+"animePattern", int32(animation.Frames))), 1, 256)
			if animation.Frames > 1 {
				animation.Type = clampInt(int(setup.Integer(key+"animeType", int32(animation.Type))), 1, 8)
				animation.Speed = clampInt(int(setup.Integer(key+"animeSpeed", int32(animation.Speed))), 1, 1000)
				animation.WaitMin = clampInt(int(setup.Integer(key+"WaitMin", int32(animation.WaitMin))), 0, 100000)
				animation.WaitMax = clampInt(int(setup.Integer(key+"WaitMax", int32(animation.WaitMax))), 0, 100000)
			}
			character.Animations = append(character.Animations, animation)
		}
	}
	f.saveWords = clampInt(int(setup.Integer("maxSave", 256)), max(1, len(f.characters)), 4096)
	f.Reset()
	return nil
}

// Enabled 报告配置是否启用了立绘。
func (f *Faces) Enabled() bool { return f.depth != 0 }

// Reset 恢复初始字表：每个角色可用（1），两个显示槽为空（-1）。
func (f *Faces) Reset() {
	f.state = FaceSaveState{}
	for i := 1; i < len(f.characters); i++ {
		f.state.Words[i] = 1
	}
	f.state.Words[faceFirstSlot] = -1
	f.state.Words[faceSecondSlot] = -1
	f.Hide()
}

// Hide 只清说话人侧，不动槽位（下次 select 会重排）。
func (f *Faces) Hide() { f.state.SpeakerSide = -1 }

func (f *Faces) valid(face int) bool {
	return face > 0 && face < len(f.characters)
}

// Expression 设置某个角色的表情编号。
func (f *Faces) Expression(face, kind int) {
	if f.valid(face) {
		f.state.Words[face] = int32(max(0, kind))
	}
}

// Force 处理 MUST_FACE 参数：低 16 位是角色，高 16 位是有符号的固定侧。
func (f *Faces) Force(argument int32) {
	bits := uint32(argument)
	f.state.Words[0] = int32(bits & 0xffff)
	if argument != 0 {
		high := bits >> 16
		f.state.Words[facePinSide] = int32(high)
		if high >= 0x8000 {
			f.state.Words[facePinSide] = int32(high) - 65536
		}
		if f.state.Words[facePinSide] != 0 {
			f.state.PinNext = true
		}
	}
}

// Select 根据说话人名字选择立绘，并维护左右两个显示槽。
func (f *Faces) Select(name string) {
	f.Hide()
	if !f.Enabled() {
		return
	}
	words := &f.state.Words
	face := int(words[0])
	if face == 0 && name != "" {
		key := resource.FoldCP932(name)
		for i := 1; i < len(f.characters); i++ {
			if f.characters[i].Name == key {
				face = i
				break
			}
		}
	}
	if !f.valid(face) || words[face] < 1 {
		return
	}
	if f.state.PinNext {
		words[facePinnedFace] = int32(face)
		f.state.PinNext = false
	}
	pinned := words[facePinnedFace]
	rule := words[facePinSide]
	right := f.count == 2 && func() bool {
		if face == int(pinned) {
			return rule == 2 || (rule == 3 && words[faceFirstSlot] != int32(face) && words[faceSecondSlot] == int32(face))
		}
		return (rule == 1 || rule == 3) && pinned != -1 && words[faceFirstSlot] == pinned
	}()
	current, other := faceFirstSlot, faceSecondSlot
	if right {
		current, other = faceSecondSlot, faceFirstSlot
	}
	displaced := words[current]
	if displaced != -1 && displaced != int32(face) && (words[other] != pinned || words[other] == -1) {
		words[other] = displaced
	}
	words[current] = int32(face)
	if right {
		f.state.SpeakerSide = 1
	} else {
		f.state.SpeakerSide = 0
	}
}

func (f *Faces) addPortrait(result *DialogueVisuals, side int, animate bool) {
	slot := faceFirstSlot
	if side != 0 {
		slot = faceSecondSlot
	}
	face := f.state.Words[slot]
	if !f.valid(int(face)) {
		return
	}
	character := f.characters[face]
	if character.Image == "" {
		return
	}
	expression := f.state.Words[face]
	visual := PortraitVisual{
		Image: character.Image,
		X:     f.x[side],
		Y:     f.y[side],
		Width: f.width, Height: f.height,
		AnimationType: 1, Frames: 1, Speed: 1,
	}
	if expression > 1 {
		visual.Image += "__" + strconv.Itoa(int(expression))
	}
	if animate && expression > 0 && int(expression) < len(character.Animations) {
		animation := character.Animations[expression]
		visual.AnimationType = animation.Type
		visual.Frames = animation.Frames
		visual.Speed = animation.Speed
		visual.WaitMin = animation.WaitMin
		visual.WaitMax = animation.WaitMax
	}
	result.Portraits = append(result.Portraits, visual)
}

// Visuals 输出当前可见的立绘；depth 只有 1/2 才参与绘制。
func (f *Faces) Visuals(result *DialogueVisuals) {
	side := f.state.SpeakerSide
	if side < 0 || (f.depth != 1 && f.depth != 2) {
		return
	}
	result.PortraitDepth = f.depth
	f.addPortrait(result, side, true)
	if f.count == 2 {
		f.addPortrait(result, 1-side, false)
	}
}

// State 返回只读存档状态（快照用）。
func (f *Faces) State() FaceSaveState { return f.state }

// Restore 恢复快照里的状态。
func (f *Faces) Restore(state FaceSaveState) { f.state = state }

// PCPayload 生成 PC 存档的 face 扩展块：save_words 个 32 位字。
func (f *Faces) PCPayload() []byte {
	words := make([]int32, f.saveWords)
	for i := 0; i < f.saveWords && i < len(f.state.Words); i++ {
		words[i] = f.state.Words[i]
	}
	return encodeInt32s(words)
}

// RestorePC 解析 PC 存档的 face 扩展块。长度不符说明布局不同，必须报错，
// 否则会把别的扩展当成 face 写进字表。
func (f *Faces) RestorePC(payload []byte) error {
	if len(payload) != f.saveWords*4 {
		return errors.New("PC face 扩展布局不同")
	}
	f.Reset()
	for i := 0; i < f.saveWords && i < len(f.state.Words); i++ {
		offset := i * 4
		f.state.Words[i] = int32(uint32(payload[offset]) | uint32(payload[offset+1])<<8 |
			uint32(payload[offset+2])<<16 | uint32(payload[offset+3])<<24)
	}
	return nil
}

// encodeInt32s 以 little-endian 写 int32 序列；快照/扩展块共用。
func encodeInt32s(values []int32) []byte {
	out := make([]byte, len(values)*4)
	for i, value := range values {
		v := uint32(value)
		out[i*4] = byte(v)
		out[i*4+1] = byte(v >> 8)
		out[i*4+2] = byte(v >> 16)
		out[i*4+3] = byte(v >> 24)
	}
	return out
}

func dialogueCoordinate(value int) int { return clampInt(value, -16384, 16384) }

func systemArt(name string) string {
	return resource.NormalizeCP932Path("sys/" + name)
}

func clampInt(value, low, high int) int {
	if high < low {
		high = low
	}
	return min(max(value, low), high)
}
