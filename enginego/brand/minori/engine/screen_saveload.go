package engine

// 原生存读档页。
//
// 兼容性说明：本文件对应 Rust 参考 engine.rs 的 save_load_* 分支与
// crates/engine/src/saveload.rs 的界面状态机。状态机（分页、槽位、确认框、
// 子目录、快存）已经在 ui.SaveLoadMenu 里；这里只做宿主接入：按原程序的
// 素材名选底图、把槽位画到软件画布、把指针/按键翻译成菜单命令，并在菜单
// 提交后调用 Runtime 的存档接口。
//
// 本文件只允许新增，不能给 Runtime/Phase 加字段：页记忆与双击计时按运行时
// 指针记在一张小表里（与 screen_config.go 的快照表同一做法）。

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"kizuna/enginego/brand/minori/gallery"
	"kizuna/enginego/brand/minori/gfx"
	"kizuna/enginego/brand/minori/ui"
	"kizuna/enginego/brand/minori/vfs"
	"kizuna/enginego/core"
)

// saveLoadScreenState 是每个运行时自己的页记忆与双击计时。
//
// 原版把“上次停在哪一页”放在 Engine 字段里；Go 版 Runtime 不能在本文件里
// 扩展，所以按指针寄存。条目随 Runtime 存活，数量等于同时打开的运行时数。
type saveLoadScreenState struct {
	// page 按模式记住页码：0 保存、1 读取。原版只对保存页使用记忆值，
	// 读取页总是跳到最新存档所在页，这里保持同一规则。
	page      [2]int
	lastTap   uint8
	lastTapAt time.Time
}

var saveLoadScreenStates = struct {
	sync.Mutex
	byRuntime map[*Runtime]*saveLoadScreenState
}{byRuntime: map[*Runtime]*saveLoadScreenState{}}

// saveLoadScreenStateFor 返回运行时的状态，没有就建一个。
func saveLoadScreenStateFor(r *Runtime) *saveLoadScreenState {
	saveLoadScreenStates.Lock()
	defer saveLoadScreenStates.Unlock()
	st := saveLoadScreenStates.byRuntime[r]
	if st == nil {
		st = &saveLoadScreenState{}
		saveLoadScreenStates.byRuntime[r] = st
	}
	return st
}

// OpenSaveLoadScreen 打开存读档页：mode 0 保存、1 读取。
//
// 当前界面记到 Phase.Prev；关闭时由 SaveLoadScreenTick 恢复。
// 子目录界面族需要整屏底图和缩略图区底板同时存在，否则退回扁平版式，
// 避免用到一半没有可用的坐标表。
func (r *Runtime) OpenSaveLoadScreen(mode uint8, fromGame bool) {
	if r.Phase.Kind == PhaseSaveLoad || fromGame && r.vmFlag("prohibitSaveLoad") {
		return
	}
	mode &= 1
	st := saveLoadScreenStateFor(r)
	menu := ui.OpenSaveLoadMenu(r.SaveDir, mode, st.page[int(mode)], fromGame)
	menu.Family = r.uiFamily()
	if saveLoadScreenWantsSubdir(r.image("saveload/loadScreen.png") != nil,
		r.image("saveload/thumbAreaBase.png") != nil) {
		menu.UseSubdir()
	}
	st.page[int(mode)] = menu.Page
	prev := r.Phase
	r.Phase = Phase{Kind: PhaseSaveLoad, SaveLoad: menu, Prev: &prev}
	// 存读档页是模态输入页：脚本停住，宿主只转发指针/按键。
	r.step = core.StepAwaitInput
}

// ComposeSaveLoadScreen 把存读档页合成到 surface，文字全部交给 collector。
func (r *Runtime) ComposeSaveLoadScreen() {
	menu := r.Phase.SaveLoad
	if menu == nil || !r.beginScreenFrame() {
		return
	}
	alpha := menu.Alpha()
	if menu.Subdir {
		r.saveLoadScreenDrawSubdir(menu, alpha)
	} else {
		if r.saveLoadScreenDrawBase(r.saveLoadScreenBase(menu),alpha) { r.saveLoadNativeSheet(menu,alpha) } else { r.saveLoadScreenDrawSheet(menu,alpha) }
	}
	r.saveLoadScreenDrawConfirm(menu, alpha)
	r.finishScreenFrame()
}

// saveLoadScreenWantsSubdir 报告是否启用子目录界面族：整屏读档底图与
// 缩略图区底板必须同时存在，否则坐标表不完整。
func saveLoadScreenWantsSubdir(hasLoadScreen, hasThumbArea bool) bool {
	return hasLoadScreen && hasThumbArea
}

// saveLoadScreenBase 复刻参考 save_load_base 的素材优先级：
// 分模式的子目录整屏图 > 扁平 saveloadBase.png > 分模式的旧底图。
//
// 这里不依赖 menu.Subdir：子目录整屏图存在时就用它，即使因为缺少缩略图区
// 底板而退回扁平坐标表，底图仍是玩家熟悉的原图。
func (r *Runtime) saveLoadScreenBase(menu *ui.SaveLoadMenu) string {
	if menu == nil {
		return ""
	}
	screenName := "saveload/loadScreen.png"
	if menu.Mode == 0 {
		screenName = "saveload/saveScreen.png"
	}
	return saveLoadScreenBaseFor(menu.Mode, r.image(screenName) != nil,
		r.image("saveloadBase.png") != nil)
}

// saveLoadScreenBaseFor 是底图选择的纯判定，便于在没有 VFS 的测试里覆盖。
func saveLoadScreenBaseFor(mode uint8, hasScreen, hasFlat bool) string {
	if hasScreen {
		if mode == 0 {
			return "saveload/saveScreen.png"
		}
		return "saveload/loadScreen.png"
	}
	if hasFlat {
		return "saveloadBase.png"
	}
	if mode == 0 {
		return "saveBase0.png"
	}
	return "loadBase0.png"
}

// saveLoadScreenDrawBase 整屏贴底图；没有底图时铺深色回退并返回 false。
func (r *Runtime) saveLoadScreenDrawBase(name string, alpha float32) bool {
	if name != "" && r.image(name) != nil {
		r.drawImage(name, [4]float32{0, 0, r.screenW(), r.screenH()}, alpha, gfx.BlendNormal)
		return true
	}
	r.surface.Fill([4]uint8{18, 18, 24, 255})
	return false
}

// saveLoadScreenDrawSubdir 画子目录界面：8 格/页、读档页底部快存、页码与提示。
func (r *Runtime) saveLoadScreenDrawSubdir(menu *ui.SaveLoadMenu, alpha float32) {
	// The native subdirectory UI is assembled from separate background, frame,
	// text and hover sheets. Each hover uses the corresponding screen-space UV.
	mode := "save"
	load := menu.Mode != 0
	if load { mode = "load" }
	full := [4]float32{0,0,r.screenW(),r.screenH()}
	prefix := "saveload/"+mode
	if r.image(prefix+"Screen.png")==nil {
		r.saveLoadScreenDrawBase("",alpha)
		r.screenAddText(modeTitle(menu.Mode),32,62,28,screenTextColor)
		for i,slot:=range menu.Slots {
			rect:=ui.SaveSubdirSlotRect(i)
			x,y:=rect[0]+ui.SaveSubdirThumbOff[0],rect[1]+ui.SaveSubdirThumbOff[1]
			r.saveLoadScreenDrawCard(slot,fmt.Sprintf("No.%d",menu.AbsOf(i)),menu.Selection==i,
				[4]float32{x,y,x+ui.SaveSubdirThumbW,y+ui.SaveSubdirThumbH},rect[0]+ui.SaveSubdirTextOff[0],rect[1]+ui.SaveSubdirTextOff[1],16,alpha,16)
		}
		if load {
			for i,auto:=range menu.Autos {
				rect:=ui.SaveSubdirAutoRect(i)
				x,y:=rect[0]+ui.SaveSubdirAutoThumbOff[0],rect[1]+ui.SaveSubdirAutoThumbOff[1]
				r.saveLoadScreenDrawCard(auto.Slot,"QUICK",false,[4]float32{x,y,x+ui.SaveSubdirAutoThumbW,y+ui.SaveSubdirAutoThumbH},rect[0]+ui.SaveSubdirAutoTextOff[0],rect[1]+ui.SaveSubdirAutoTextOff[1],14,alpha,12)
			}
		}
		r.saveLoadScreenHint("PREV",ui.SaveSubdirPrev,alpha)
		r.saveLoadScreenHint("NEXT",ui.SaveSubdirNext,alpha)
		r.saveLoadScreenHint("BACK",ui.SaveSubdirReturn,alpha)
		return
	}
	for _, suffix := range []string{"DefaultBackground.png","Screen.png","Text.png"} {
		r.drawImage(prefix+suffix,full,alpha,gfx.BlendNormal)
	}
	hover := ui.SaveSubdirHit(load,menu.Confirm!=nil,float32(r.cursorX),float32(r.cursorY))
	r.drawSheetPart(prefix+"TextOver.png",ui.SaveSubdirPageRect(menu.Page),alpha)
	switch {
	case hover==2: r.drawSheetPart(prefix+"TextOver.png",ui.SaveSubdirPrev,alpha)
	case hover==3: r.drawSheetPart(prefix+"TextOver.png",ui.SaveSubdirNext,alpha)
	case hover==4: r.drawSheetPart(prefix+"TextOver.png",ui.SaveSubdirReturn,alpha)
	case hover>=40 && hover<=59: r.drawSheetPart(prefix+"TextOver.png",ui.SaveSubdirPageRect(int(hover-40)),alpha)
	}
	if load {
		label := "saveload/loadUser"
		if menu.Page==ui.SaveSubdirQuickPage { label="saveload/loadQuick" }
		if hover==60 { label+="Over" }
		r.drawNativeImage(label+".png",ui.SaveSubdirLabelPos[0],ui.SaveSubdirLabelPos[1],alpha)
		if hover>=120 && hover<125 { r.drawNativeImage("saveload/loadAutoOver.png",ui.SaveSubdirAutoLabelPos[0],ui.SaveSubdirAutoLabelPos[1],alpha) }
	}
	r.drawNativeImage(fmt.Sprintf("saveload/page%02d.png",menu.Page+1),ui.SaveSubdirPageImagePos[0],ui.SaveSubdirPageImagePos[1],alpha)
	r.drawImage("saveload/thumbAreaBase.png",[4]float32{0,ui.SaveSubdirThumbAreaY,r.screenW(),200},alpha,gfx.BlendNormal)
	if load { r.drawImage("saveload/loadAthumbBase.png",full,alpha,gfx.BlendNormal) }
	for i, slot := range menu.Slots {
		rect := ui.SaveSubdirSlotRect(i)
		if slot.Exists {
			x,y:=rect[0]+ui.SaveSubdirThumbOff[0],rect[1]+ui.SaveSubdirThumbOff[1]
			r.saveLoadScreenDrawThumb(slot.Thumb,[4]float32{x,y,x+ui.SaveSubdirThumbW,y+ui.SaveSubdirThumbH},alpha)
			r.drawNativeSlotText(slot,rect[0]+ui.SaveSubdirTextOff[0],rect[1]+ui.SaveSubdirTextOff[1],15,alpha)
		}
		if int(hover)==100+i || menu.Selection==i { r.drawSheetPart(prefix+"ItemOver.png",rect,alpha) }
	}
	if load {
		for i, auto := range menu.Autos {
			rect:=ui.SaveSubdirAutoRect(i)
			x,y:=rect[0]+ui.SaveSubdirAutoThumbOff[0],rect[1]+ui.SaveSubdirAutoThumbOff[1]
			r.saveLoadScreenDrawThumb(auto.Slot.Thumb,[4]float32{x,y,x+ui.SaveSubdirAutoThumbW,y+ui.SaveSubdirAutoThumbH},alpha)
			r.drawNativeSlotText(auto.Slot,rect[0]+ui.SaveSubdirAutoTextOff[0],rect[1]+ui.SaveSubdirAutoTextOff[1],13,alpha)
			if int(hover)==120+i { r.drawSheetPart(prefix+"ItemOver.png",rect,alpha) }
		}
	}
}

func modeTitle(mode uint8) string {
	if mode == 0 { return "SAVE" }
	return "LOAD"
}

func (r *Runtime) drawNativeSlotText(slot ui.SaveSlot,x,y,size,alpha float32) {
	color := saveLoadScreenColor(0xFF262633,alpha)
	r.screenAddText(slot.Timestamp,x,y+size,size,color)
	r.screenAddText(saveLoadScreenClip(slot.Comment,12),x,y+2*size+4,size,color)
}

// saveLoadScreenDrawSheet 画扁平整页版式：10 格 + 版式对应的页脚。
// saveLoadNativeSheet draws the original flat save/load sheets (eden, HD and
// classic). Geometry and text colors follow the corresponding reference layout.
func (r *Runtime) saveLoadNativeSheet(menu *ui.SaveLoadMenu,a float32) {
	geom:=ui.SaveSheetGeometryFor(menu.Family)
	if menu.Family!=ui.UiFamilyStandard {
		name:="saveloadSave.png"
		if menu.Mode!=0 { name="saveloadLoad.png" }
		r.drawImage(name,geom.Title,a,gfx.BlendNormal)
	}
	rects:=ui.SaveSlotRectsFor(menu.Family)
	for i,slot:=range menu.Slots {
		if i>=len(rects) { break }
		rect:=rects[i]
		thumb:=[4]float32{rect[0]+10,rect[1]+8,rect[0]+138,rect[1]+88}
		if slot.Exists {
			r.saveLoadScreenDrawThumb(slot.Thumb,thumb,a)
			color:=saveLoadScreenColor(0xFF000000,a)
			abs:=menu.Page*10+i
			if abs==menu.Oldest || abs==menu.Newest { color=saveLoadScreenColor(0xFFFF0000,a) }
			r.screenAddText(slot.Timestamp,rect[0]+150,rect[1]+25,19,color)
			r.screenAddText(saveLoadScreenClip(slot.Comment,9),rect[0]+150,rect[1]+52,19,color)
		} else {
			r.drawImage("notsaved.png",[4]float32{thumb[0],thumb[1],128,80},a,gfx.BlendNormal)
		}
		if menu.Selection==i {
			r.drawImage("saveloadSelect.png",[4]float32{rect[0],rect[1],344,98},a,gfx.BlendNormal)
			if slot.Exists { r.saveLoadScreenHint("删除",ui.SaveDeleteBtnRectFor(menu.Family),a) }
		}
	}
	if menu.Family!=ui.UiFamilyStandard {
		if menu.Page<=9 {
			name:=fmt.Sprintf("saveload_Page%d.png",menu.Page)
			rect:=geom.Page
			if menu.Family==ui.UiFamilyClassic {
				if img:=r.image(name);img!=nil { rect[2],rect[3]=img.LogicalW,img.LogicalH }
			}
			r.drawImage(name,rect,a,gfx.BlendNormal)
		}
		r.drawImage("saveloadButtons.png",geom.Buttons,a,gfx.BlendNormal)
		return
	}
	if menu.Page<=9 {
		width,u:=float32(120),float32(0)
		if menu.Mode==0 { width,u=78,42.0/120 }
		r.drawImageUV(fmt.Sprintf("slpage0%d.png",menu.Page),[4]float32{ui.SaveTabX(menu.Mode),580,width,40},[4]float32{u,0,width/120,1},a,gfx.BlendNormal)
	}
	drawSeg:=func(x0,x1 float32) { r.drawImageUV("slmenu0.png",[4]float32{512+x0,579,x1-x0,61},[4]float32{x0/512,0,(x1-x0)/512,1},a,gfx.BlendNormal) }
	if menu.Page>=1 && (menu.Mode!=0 || menu.Page>=2) { drawSeg(0,128) }
	drawSeg(128,176)
	if menu.Page<9 { drawSeg(176,280) }
	drawSeg(280,512)
}

func (r *Runtime) saveLoadScreenDrawSheet(menu *ui.SaveLoadMenu, alpha float32) {
	rects := ui.SaveSlotRectsFor(menu.Family)
	for i, rect := range rects {
		slot := ui.SaveSlot{}
		if i < len(menu.Slots) {
			slot = menu.Slots[i]
		}
		if menu.Selection == i {
			r.screenShadeRect(saveLoadScreenRect(rect),
				saveLoadScreenRGBA([4]uint8{255, 210, 74, 40}, alpha))
		}
		w, h := rect[2]-rect[0], rect[3]-rect[1]
		thumbW := min(w*0.3, 110)
		thumb := [4]float32{
			rect[0] + 10, rect[1] + 10,
			rect[0] + 10 + thumbW, rect[1] + 10 + max(h-20, 0),
		}
		r.saveLoadScreenDrawCard(slot, fmt.Sprintf("No.%d", menu.AbsOf(i)), menu.Selection == i,
			thumb, thumb[2]+14, rect[1]+10, 18, alpha, 26)
	}
	r.saveLoadScreenDrawSheetChrome(menu, alpha)
}

// saveLoadScreenDrawSheetChrome 画扁平版式的标题、页码与按钮提示。
func (r *Runtime) saveLoadScreenDrawSheetChrome(menu *ui.SaveLoadMenu, alpha float32) {
	title := "SAVE"
	if menu.Mode != 0 {
		title = "LOAD"
	}
	text := saveLoadScreenColor(screenTextColor, alpha)
	accent := saveLoadScreenColor(screenAccentColor, alpha)
	if menu.Family == ui.UiFamilyStandard {
		// 标准版式没有整页坐标表，提示按 SaveHitCmdFor 的热区摆放。
		r.screenAddText(title, 160, 592, 22, accent)
		r.screenAddText(fmt.Sprintf("PAGE %d", menu.Page+1), 360, 592, 18, text)
		r.saveLoadScreenHint("DEL", ui.SaveDeleteBtnRect, alpha)
		r.saveLoadScreenHint("PREV", [4]float32{112, 555, 342, 600}, alpha)
		r.saveLoadScreenHint("PREV", [4]float32{532, 580, 662, 612}, alpha)
		r.saveLoadScreenHint("NEXT", [4]float32{662, 580, 800, 612}, alpha)
		r.saveLoadScreenHint("BACK", [4]float32{800, 580, 894, 612}, alpha)
		return
	}
	geom := ui.SaveSheetGeometryFor(menu.Family)
	r.screenAddCenteredText(title, saveLoadScreenRect(geom.Title), 24, accent)
	r.screenAddCenteredText(fmt.Sprintf("%d", menu.Page+1), saveLoadScreenRect(geom.Page), 20, text)
	hints := [3]string{"PREV", "NEXT", "BACK"}
	for i, ctrl := range geom.Controls {
		r.saveLoadScreenHint(hints[i], ctrl, alpha)
	}
	r.saveLoadScreenHint("DEL", ui.SaveDeleteBtnRectFor(menu.Family), alpha)
}

// saveLoadScreenDrawCard 画一个槽位：缩略图（存在才画）、编号、日期与注释摘要。
// selected 只影响文字颜色，选中高亮由调用方先铺在底层。
func (r *Runtime) saveLoadScreenDrawCard(slot ui.SaveSlot, label string, selected bool,
	thumbRect [4]float32, textX, textY, line, alpha float32, clip int) {
	textColor := saveLoadScreenColor(screenTextColor, alpha)
	if selected {
		textColor = saveLoadScreenColor(screenAccentColor, alpha)
	}
	dim := saveLoadScreenColor(screenDimColor, alpha)
	if slot.Exists {
		r.saveLoadScreenDrawThumb(slot.Thumb, thumbRect, alpha)
	} else {
		r.saveLoadScreenPlaceholder(thumbRect, alpha)
	}
	r.screenAddText(label, textX, textY+line*0.8, line, textColor)
	if !slot.Exists {
		r.screenAddText("EMPTY", textX, textY+line*1.8+4, line*0.8, dim)
		return
	}
	if slot.Timestamp != "" {
		r.screenAddText(slot.Timestamp, textX, textY+line*1.8+4, line*0.8, dim)
	}
	if slot.Comment != "" {
		r.screenAddText(saveLoadScreenClip(slot.Comment, clip),
			textX, textY+line*2.8+8, line*0.8, textColor)
	}
}

// saveLoadScreenDrawThumb 贴槽位缩略图。
//
// ui 的 Thumb 是 .sav 同名的 .png 绝对路径；VFS 的 Image 支持绝对路径直读
// 并自带缓存，所以正式运行时走 VFS。没有 VFS 的单元测试/嵌入式宿主退回
// 本地解码缓存。存储后端（"~save/..."）的缩略图不在原生文件目录里，交给
// 宿主存档卡片显示。
func (r *Runtime) saveLoadScreenDrawThumb(name string, rect [4]float32, alpha float32) bool {
	if name == "" {
		return false
	}
	if img := r.image(name); img != nil {
		return r.saveLoadScreenBlit(img, rect, alpha)
	}
	return r.saveLoadScreenBlit(saveLoadScreenLocalImage(name), rect, alpha)
}

// saveLoadScreenBlit 按原图比例把位图放进矩形（与 screenDrawThumb 同一
// 居中规则），但支持整页淡入的额外透明度。
func (r *Runtime) saveLoadScreenBlit(img *gfx.Image, rect [4]float32, alpha float32) bool {
	if img == nil || img.W <= 0 || img.H <= 0 {
		return false
	}
	rw, rh := rect[2]-rect[0], rect[3]-rect[1]
	if rw <= 0 || rh <= 0 {
		return false
	}
	scale := math.Min(float64(rw)/float64(img.W), float64(rh)/float64(img.H))
	w, h := float32(float64(img.W)*scale), float32(float64(img.H)*scale)
	x := rect[0] + (rw-w)*0.5
	y := rect[1] + (rh-h)*0.5
	r.surface.BlitScaled(img, gfx.Rect{}, gfx.Rect{
		X: int(math.Round(float64(x))), Y: int(math.Round(float64(y))),
		W: int(math.Round(float64(w))), H: int(math.Round(float64(h))),
	}, &gfx.ScaleOptions{
		BlitOptions: gfx.BlitOptions{Alpha: alphaByte(alpha), Blend: gfx.BlendNormal},
		Mode:        gfx.ScaleBilinear,
	})
	return true
}

// saveLoadScreenImageEntry 是本地缩略图缓存项；mtime/size 变了才重新解码。
type saveLoadScreenImageEntry struct {
	mod  time.Time
	size int64
	img  *gfx.Image
}

var saveLoadScreenImages = struct {
	sync.Mutex
	byPath map[string]saveLoadScreenImageEntry
}{byPath: map[string]saveLoadScreenImageEntry{}}

// saveLoadScreenLocalImage 直接解码 PNG 文件（只在没有 VFS 时使用）。
func saveLoadScreenLocalImage(path string) *gfx.Image {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	saveLoadScreenImages.Lock()
	entry, ok := saveLoadScreenImages.byPath[path]
	saveLoadScreenImages.Unlock()
	if ok && entry.mod.Equal(info.ModTime()) && entry.size == info.Size() {
		return entry.img
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	img, err := vfs.DecodePNG(data)
	if err != nil {
		return nil
	}
	saveLoadScreenImages.Lock()
	// 槽位数有限；超过上限时整表清空，行为仍与 miss 一样正确。
	if len(saveLoadScreenImages.byPath) >= 128 {
		saveLoadScreenImages.byPath = map[string]saveLoadScreenImageEntry{}
	}
	saveLoadScreenImages.byPath[path] = saveLoadScreenImageEntry{
		mod: info.ModTime(), size: info.Size(), img: img,
	}
	saveLoadScreenImages.Unlock()
	return img
}

// saveLoadScreenPlaceholder 是空格子的暗色缩略图占位。
func (r *Runtime) saveLoadScreenPlaceholder(rect [4]float32, alpha float32) {
	if rect[2] <= rect[0] || rect[3] <= rect[1] {
		return
	}
	r.drawSolid([4]float32{rect[0], rect[1], rect[2] - rect[0], rect[3] - rect[1]},
		saveLoadScreenRGBA([4]uint8{10, 12, 18, 110}, alpha))
}

// saveLoadScreenDlgRects 返回确认框与是/否按钮的矩形。
//
// 原版数据段是 511..769 x 300..420（258x120），在 1280x720 上正好居中；
// 其它画布按同一尺寸居中。绘制与命中共用这一份几何，避免错位。
func (r *Runtime) saveLoadScreenDlgRects() (box, yes, no [4]float32) {
	w, h := r.screenW(), r.screenH()
	box = [4]float32{(w - 258) * 0.5, (h - 120) * 0.5, (w + 258) * 0.5, (h + 120) * 0.5}
	yes = [4]float32{box[0] + 40, box[1] + 52, box[0] + 99, box[1] + 111}
	no = [4]float32{box[0] + 164, box[1] + 52, box[0] + 223, box[1] + 111}
	return box, yes, no
}

// saveLoadScreenDlgHit 命中确认框按钮，返回 200（是）或 201（否）。
func (r *Runtime) saveLoadScreenDlgHit(x, y float32) (uint8, bool) {
	_, yes, no := r.saveLoadScreenDlgRects()
	inside := func(rect [4]float32) bool {
		return x >= rect[0] && x < rect[2] && y >= rect[1] && y < rect[3]
	}
	switch {
	case inside(yes):
		return 200, true
	case inside(no):
		return 201, true
	}
	return 0, false
}

// saveLoadScreenDrawConfirm 画居中的确认框和 Yes/No。
func (r *Runtime) saveLoadScreenDrawConfirm(menu *ui.SaveLoadMenu, alpha float32) {
	if menu.Confirm == nil {
		return
	}
	box, yes, no := r.saveLoadScreenDlgRects()
	name := ui.DlgKindImage(menu.Confirm.Kind)
	r.drawSolid([4]float32{0,0,r.screenW(),r.screenH()},saveLoadScreenRGBA([4]uint8{0,0,0,115},alpha))
	if name != "" && r.image(name) != nil {
		r.drawImage(name, [4]float32{box[0], box[1], box[2] - box[0], box[3] - box[1]},
			alpha, gfx.BlendNormal)
		yesName,noName:="dlg/dynYes.png","dlg/dynNo.png"
		x,y:=float32(r.cursorX),float32(r.cursorY)
		if InRect(x,y,Rect(yes)) { yesName="dlg/dynYesOver.png" }
		if InRect(x,y,Rect(no)) { noName="dlg/dynNoOver.png" }
		r.drawImage(yesName,[4]float32{yes[0],yes[1],yes[2]-yes[0],yes[3]-yes[1]},alpha,gfx.BlendNormal)
		r.drawImage(noName,[4]float32{no[0],no[1],no[2]-no[0],no[3]-no[1]},alpha,gfx.BlendNormal)
		return
	} else {
		r.drawSolid([4]float32{box[0], box[1], box[2] - box[0], box[3] - box[1]},
			saveLoadScreenRGBA([4]uint8{20, 20, 28, 235}, alpha))
		line := saveLoadScreenRGBA([4]uint8{255, 210, 74, 200}, alpha)
		r.drawSolid([4]float32{box[0], box[1], box[2] - box[0], 2}, line)
		r.drawSolid([4]float32{box[0], box[3] - 2, box[2] - box[0], 2}, line)
		r.screenAddCenteredText(saveLoadScreenConfirmLabel(menu.Confirm.Kind),
			saveLoadScreenRect([4]float32{box[0], box[1] + 6, box[2], box[1] + 44}),
			16, saveLoadScreenColor(screenTextColor, alpha))
	}
	text := saveLoadScreenColor(screenTextColor, alpha)
	r.screenAddCenteredText("YES", saveLoadScreenRect(yes), 20, text)
	r.screenAddCenteredText("NO", saveLoadScreenRect(no), 20, text)
}

// saveLoadScreenConfirmLabel 是确认框没有底图时的标题。
func saveLoadScreenConfirmLabel(kind ui.DlgKind) string {
	switch kind {
	case ui.DlgSave:
		return "SAVE?"
	case ui.DlgOverwrite:
		return "OVERWRITE?"
	case ui.DlgLoad:
		return "LOAD?"
	case ui.DlgTitle:
		return "TITLE?"
	case ui.DlgExit:
		return "EXIT?"
	}
	return ""
}

// SaveLoadScreenPointer 处理存读档页指针输入，返回 true 表示已消费。
//
// op 沿用 core.PlaybackInput：0 移动、1 按下、2 松开、3 tap、4 右键、
// 5 取消、6 拖动、7 系统取消。按下与松开必须落在同一命令上，菜单才执行，
// 与原程序一致；tap 在一次调用里补齐按下和松开。
func (r *Runtime) SaveLoadScreenPointer(op uint32, x, y int32) bool {
	menu := r.Phase.SaveLoad
	if menu == nil {
		return false
	}
	defer r.saveLoadScreenSyncPage(menu)
	px, py := float32(x), float32(y)
	switch op {
	case 0, 6:
		// 菜单没有悬停状态；移动事件只被消费，避免落到正文推进。
		return true
	case 1, 3:
		cmd, ok := r.saveLoadScreenHit(menu, px, py)
		if !ok {
			return true
		}
		menu.PointerPress(cmd, r.saveLoadScreenClickCount(cmd))
		if op == 3 {
			menu.PointerRelease(cmd)
		}
		return true
	case 2:
		cmd, _ := r.saveLoadScreenHit(menu, px, py)
		menu.PointerRelease(cmd)
		return true
	case 4, 5:
		// 右键/取消先关确认框，再关整页（ui.Close 的语义）。
		menu.Close()
		return true
	case 7:
		return true
	}
	return false
}

// saveLoadScreenHit 把坐标翻译成菜单命令；确认框打开时只命中是/否。
func (r *Runtime) saveLoadScreenHit(menu *ui.SaveLoadMenu, x, y float32) (uint8, bool) {
	if menu.Confirm != nil {
		return r.saveLoadScreenDlgHit(x, y)
	}
	var cmd uint8
	if menu.Subdir {
		cmd = ui.SaveSubdirHit(menu.Mode != 0, false, x, y)
	} else {
		cmd = ui.SaveHitCmdFor(menu.Family, x, y)
	}
	return cmd, cmd != 0
}

// SaveLoadScreenKey 处理键盘输入，返回 true 表示已消费。
func (r *Runtime) SaveLoadScreenKey(kind ActionKind) bool {
	menu := r.Phase.SaveLoad
	if menu == nil {
		return false
	}
	defer r.saveLoadScreenSyncPage(menu)
	switch kind {
	case ActionUp:
		menu.KeyUp()
	case ActionDown:
		menu.KeyDown()
	case ActionLeft:
		menu.KeyLeft()
	case ActionRight:
		menu.KeyRight()
	case ActionPageUp:
		menu.TurnPage(-1)
	case ActionPageDown:
		menu.TurnPage(1)
	case ActionHome:
		menu.JumpPage(menu.FirstPage())
	case ActionEnd:
		menu.JumpPage(menu.LastPage())
	case ActionAdvance:
		// Enter：确认框打开时选“是”，否则提交选中格。
		menu.ConfirmSelection()
	case ActionCancel:
		// Escape：先关确认框，再关整页。
		menu.Close()
	default:
		return false
	}
	return true
}

// SaveLoadScreenTick 推进淡入淡出，并在菜单提交后执行存档/读档/删除。
func (r *Runtime) SaveLoadScreenTick() {
	menu := r.Phase.SaveLoad
	if menu == nil {
		return
	}
	menu.Tick()
	r.saveLoadScreenSyncPage(menu)
	if menu.Dead {
		r.saveLoadScreenRestorePrev()
		return
	}
	// 扁平版式保存是“双击 → 输入注释 → 写盘”。原生页面没有文本输入框，
	// 用当前消息摘要作注释，保持确认后写盘的流程不变。
	if req := menu.TakeSaveCommentRequest(); req != nil {
		comment := r.saveLoadScreenMessageSummary()
		menu.ResolveSaveComment(*req, &comment)
	}
	if menu.PendingDelete != nil {
		abs := *menu.PendingDelete
		menu.PendingDelete = nil
		if abs >= 0 {
			if err := r.DeleteSlot(uint32(abs)); err != nil {
				r.lastErr = err.Error()
			}
		}
		menu.RefreshSummary()
		return
	}
	if menu.Pending != nil {
		abs := *menu.Pending
		menu.Pending = nil
		if abs < 0 {
			r.lastErr = "minori: invalid save slot"
			return
		}
		comment := r.saveLoadScreenMessageSummary()
		if menu.PendingComment != nil {
			comment = *menu.PendingComment
			menu.PendingComment = nil
		}
		prev := r.Phase.Prev
		var err error
		if menu.Mode == 0 {
			err = r.Save(uint32(abs), comment)
		} else {
			_, err = r.Load(uint32(abs))
		}
		if err != nil {
			// 失败时留在页面里，宿主可以从 LastError 取原因。
			r.lastErr = err.Error()
			return
		}
		r.saveLoadScreenAfterCommit(prev)
		return
	}
	if menu.PendingFile != nil {
		stem := *menu.PendingFile
		menu.PendingFile = nil
		if !ui.ValidSaveStem(stem) {
			r.lastErr = "minori: invalid quick save name"
			return
		}
		prev := r.Phase.Prev
		// 底部快存是 edenPM####.sav，不在 SlotStore 的编号槽里，
		// 直接按文件路径读原生存档。
		if _, err := r.loadNativeSlot(0, filepath.Join(r.SaveDir, stem+".sav")); err != nil {
			r.lastErr = err.Error()
			return
		}
		r.saveLoadScreenAfterCommit(prev)
	}
}

// saveLoadScreenMessageSummary 是保存时默认的注释：说话人 + 当前正文。
func (r *Runtime) saveLoadScreenMessageSummary() string {
	if r.Scene == nil || r.Scene.Message == nil {
		return ""
	}
	msg := r.Scene.Message
	body := truncateRunes(msg.Body, 36)
	if speaker := derefString(msg.Speaker); speaker != "" {
		return speaker + ": " + body
	}
	return body
}

// saveLoadScreenAfterCommit 结束存读档页。
//
// 读档成功后 Runtime.Load 已经把 Phase 设成 Game；这里按原版语义优先
// 回到进入前的 Game 界面（保留它上面的临时状态），否则保持 Game。
func (r *Runtime) saveLoadScreenAfterCommit(prev *Phase) {
	if prev != nil && prev.Kind == PhaseGame {
		r.Phase = *prev
	} else {
		r.Phase = Phase{Kind: PhaseGame}
	}
	r.setStepFromVM()
}

// saveLoadScreenRestorePrev 关闭页面后回到进入前的界面；没有上一层时
// 回到游戏（不能落到鉴赏的 Memories 兜底）。
func (r *Runtime) saveLoadScreenRestorePrev() {
	if prev := r.Phase.Prev; prev != nil {
		r.Phase = *prev
	} else {
		r.Phase = Phase{Kind: PhaseGame}
	}
	r.setStepFromVM()
}

// saveLoadScreenSyncPage 把当前页写回记忆表，下次打开保存页时恢复。
func (r *Runtime) saveLoadScreenSyncPage(menu *ui.SaveLoadMenu) {
	if menu == nil {
		return
	}
	st := saveLoadScreenStateFor(r)
	st.page[int(menu.Mode&1)] = menu.Page
}

// saveLoadScreenClickCount 复刻原程序的双击计数：同一命令在 500ms 内
// 再点一次记为第 2 次，菜单据此提交槽位。
func (r *Runtime) saveLoadScreenClickCount(cmd uint8) uint8 {
	st := saveLoadScreenStateFor(r)
	now := time.Now()
	count := uint8(1)
	if cmd != 0 && st.lastTap == cmd && now.Sub(st.lastTapAt) <= 500*time.Millisecond {
		count = 2
	}
	st.lastTap = cmd
	st.lastTapAt = now
	return count
}

// saveLoadScreenHint 在热区里居中画一个按钮提示。
func (r *Runtime) saveLoadScreenHint(label string, rect [4]float32, alpha float32) {
	if rect == [4]float32{} {
		return
	}
	r.screenAddCenteredText(label, saveLoadScreenRect(rect), 16,
		saveLoadScreenColor(screenTextColor, alpha))
}

// saveLoadScreenRect 把 [x0,y0,x1,y1] 转成 gallery.Rect。
func saveLoadScreenRect(rect [4]float32) gallery.Rect {
	return gallery.Rect{rect[0], rect[1], rect[2], rect[3]}
}

// saveLoadScreenClip 把注释压成一行并按字符截断，避免盖住相邻槽位。
func saveLoadScreenClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	for i, ch := range runes {
		if ch == '\n' || ch == '\r' || ch == '\t' {
			runes[i] = ' '
		}
	}
	if len(runes) <= limit {
		return string(runes)
	}
	if limit <= 3 {
		return string(runes[:limit])
	}
	return string(runes[:limit-3]) + "..."
}

// saveLoadScreenColor 按 0..1 的 alpha 缩放 0xAARRGGBB 的不透明度。
func saveLoadScreenColor(argb uint32, alpha float32) uint32 {
	a := float32((argb>>24)&0xFF) * saveLoadScreenClampAlpha(alpha)
	return uint32(math.Round(float64(a)))<<24 | argb&0x00FFFFFF
}

// saveLoadScreenRGBA 按 0..1 的 alpha 缩放 [4]uint8 的不透明度。
func saveLoadScreenRGBA(c [4]uint8, alpha float32) [4]uint8 {
	c[3] = uint8(math.Round(float64(float32(c[3]) * saveLoadScreenClampAlpha(alpha))))
	return c
}

func saveLoadScreenClampAlpha(a float32) float32 {
	if a < 0 {
		return 0
	}
	if a > 1 {
		return 1
	}
	return a
}
