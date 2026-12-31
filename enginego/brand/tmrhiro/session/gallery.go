// 鉴赏（データ閲覧）用接口的实现。
//
// 原版的鉴赏是脚本自绘的（view 脚本 + AGRD 的 cgmode*/hsmode* 底图 +
// _var 的 [HCG] 名字表）。这里把“有哪些 CG / 怎么合成一张 / 取哪一帧”
// 接到 core 的 Gallery* 接口上：宿主用 op 33 拿目录、op 30 拿合成图，
// 都和 bishop/overdose 走同一条协议，不需要为 TMR-Hiro 新增 op。
package session

import (
	"sort"
	"strings"
	"time"

	"kizuna/enginego/brand/tmrhiro/grd"
	"kizuna/enginego/brand/tmrhiro/stage"
	"kizuna/enginego/brand/tmrhiro/vm"
	"kizuna/enginego/core"
)

// CgGroups 返回鉴赏分组。
//
// 分组规则取自名字本身：fm_A01_0001 的组是 “A01”，同组的变体按编号排序。
// 原版的鉴赏页一行是一组（A01..A19 / B01..B20 …），所以按组前缀切分即可。
func (s *Session) CgGroups() []core.CgGroup {
	if len(s.cgList) == 0 {
		return nil
	}
	groups := make(map[string][]string)
	order := make([]string, 0, 16)
	for _, name := range s.cgList {
		key := cgGroupKey(name)
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], name)
	}
	sort.Strings(order)
	out := make([]core.CgGroup, 0, len(order))
	for _, key := range order {
		variants := make([][]string, 0, len(groups[key]))
		for _, name := range groups[key] {
			// 每个“变体”就是一条宏：合成时一次性贴出所有部件。
			variants = append(variants, []string{name})
		}
		out = append(out, core.CgGroup{Name: key, Variants: variants})
	}
	return out
}

// cgGroupKey 取 fm_A01_0001 → "A01"。
func cgGroupKey(name string) string {
	trimmed := strings.TrimPrefix(name, "fm_")
	if idx := strings.Index(trimmed, "_"); idx > 0 {
		return trimmed[:idx]
	}
	return trimmed
}

// ComposeImages 把若干图片名合成一张（宿主鉴赏缩略图用）。
//
// 名字可能同时是宏（fm_*）与部件（A01_00_00-00_a），两种都走 stage 的
// 解析路径；合成时按传入顺序叠加，第一张为底。
func (s *Session) ComposeImages(names []string) (core.Frame, bool) {
	if s.stage == nil || len(names) == 0 {
		return core.Frame{}, false
	}
	var base *grd.Image
	for _, name := range names {
		img := s.stage.ResolveImage(name)
		if img == nil || img.Width <= 0 || img.Height <= 0 {
			continue
		}
		if base == nil {
			base = img
			continue
		}
		base = stage.MergeImages(base, img)
	}
	if base == nil {
		return core.Frame{}, false
	}
	return core.Frame{Width: base.Width, Height: base.Height, Pixels: base.Pixels}, true
}

// SelectFrame 返回单张图（鉴赏点开变体时用）。
func (s *Session) SelectFrame(name string) (core.Frame, bool) {
	if s.stage == nil {
		return core.Frame{}, false
	}
	img := s.stage.ResolveImage(name)
	if img == nil {
		return core.Frame{}, false
	}
	return core.Frame{Width: img.Width, Height: img.Height, Pixels: img.Pixels}, true
}

// playGalleryBGM 播放 MUSIC GALLERY 选中行的曲目。
//
// 曲目格子（op4/0x64 的 kind 30）给的是音频资源名（BGM01…），不是标签：
// 原来的实现把它当标签交给脚本，脚本里没有同名标签，于是"点了没反应"。
// 原版的鉴赏页就是引擎直接按资源名起播，这里同样走引擎的音频事件：
// 通道 1 = BGM（与 op3/0x00 一致），循环播放，音量按设置里的 BGM 档。
//
// 同一首再点一次不重启：原版不会因为重复点击把曲子从头播放（玩家点两下
// 听感会断）。要换曲直接发新事件即可，宿主侧按通道替换。
func (s *Session) playGalleryBGM(names []string) {
	if len(names) == 0 {
		return
	}
	name := strings.TrimSpace(names[0])
	if name == "" || s.set == nil {
		return
	}
	if s.galleryBGM == name {
		return
	}
	if len(s.set.EntryOrEmpty(name)) == 0 {
		core.Logf("tmrhiro: MUSIC GALLERY 缺少曲目 %q", name)
		return
	}
	s.galleryBGM = name
	s.enqueueAudio(vm.Audio{Kind: 0, Name: name, Volume: 1, Loop: true, Channel: 1})
}

// stopGalleryBGM 停止鉴赏页的曲目（kind 31 的 STOP 行）。
func (s *Session) stopGalleryBGM() {
	if s.galleryBGM == "" {
		return
	}
	s.galleryBGM = ""
	s.bgm = ""
	s.pending = append(s.pending, core.AudioEvent{Kind: 3, Channel: 1})
}

// SetPreview 保存宿主传来的预览图（原版鉴赏页右下角的“预览框”）。
func (s *Session) SetPreview(frame core.Frame) { s.preview = frame }

// Scenes 返回可回放的场景。
//
// TMR-Hiro 没有独立的“场景表”，_var 的 [HSC] 段就是可回放的 H 场景脚本名；
// 每个脚本名对应一条鉴赏条目，封面取该脚本第一张 CG（由宿主按需合成）。
func (s *Session) Scenes() []core.Scene {
	if len(s.sceneList) == 0 {
		return nil
	}
	out := make([]core.Scene, 0, len(s.sceneList))
	for i, name := range s.sceneList {
		out = append(out, core.Scene{
			ID:     uint32(i + 1),
			Name:   name,
			Title:  name,
			Group:  0,
			Index:  uint32(i),
			Images: nil,
		})
	}
	return out
}

// CgUnlockedByName 报告该 CG 是否已解锁。
//
// 原版把解锁位写在全局存档里；本移植按"剧本里真的出现过这张 CG"记进
// s.unlockedCG（见 absorb：切到整屏 CG 时置位），并且 MEMORY COMPLETE 的
// 100%/0% 按钮直接改这个集合。以前"资源存在就算解锁"会让鉴赏从一开始
// 就是全开的，与原作的收集玩法完全不符。
func (s *Session) CgUnlockedByName(name string) bool {
	if s == nil {
		return false
	}
	return s.unlockedCG[name]
}

// sceneUnlockedByName 按脚本名报告场景是否已解锁。
func (s *Session) sceneUnlockedByName(name string) bool {
	if s == nil || s.unlockedScene == nil {
		return false
	}
	for i, candidate := range s.sceneList {
		if candidate == name {
			return s.unlockedScene[i]
		}
	}
	return false
}

// SceneUnlocked 报告场景是否可见。
//
// 场景在剧本里被完整播放过才解锁（absorb 在脚本结束 H 场景时置位）；
// 越界或没解锁都返回 false，界面按 nodata 画。
func (s *Session) SceneUnlocked(index int) bool {
	if s == nil || index < 0 || index >= len(s.sceneList) {
		return false
	}
	return s.unlockedScene[index]
}

// unlockCG 记录一张 CG 已解锁（剧本切到该图时调用）。
//
// 解锁位必须**落盘**：原版写进全局存档，退出再进図鑑仍然是开着的。
// 以前只在内存里改集合，玩家关掉游戏再进来データ閲覧又变回全 NO DATA，
// 表现就是“明明看过 CG，达成率一直是 0%”。
func (s *Session) unlockCG(name string) {
	if name == "" || s.unlockedCG == nil {
		return
	}
	if s.unlockedCG[name] {
		return
	}
	s.unlockedCG[name] = true
	s.markProgressDirty()
}

// unlockScene 按脚本名解锁场景（场景回想列表用的是脚本名）。
func (s *Session) unlockScene(scriptName string) {
	if scriptName == "" || s.unlockedScene == nil {
		return
	}
	for i, name := range s.sceneList {
		if name != scriptName {
			continue
		}
		if s.unlockedScene[i] {
			return
		}
		s.unlockedScene[i] = true
		s.markProgressDirty()
	}
}

// markProgressDirty 记下“解锁集变了”。
//
// 不逐次写盘：H 场景里每换一张 CG 都会解锁，一次写 700 多项 JSON 会让
// 合成线程卡顿。改为“最多每 5 秒刷一次”，并在 Close/离开标题时强制刷。
func (s *Session) markProgressDirty() {
	s.progressDirty = true
	now := time.Now()
	if now.Sub(s.progressFlushedAt) < 5*time.Second {
		return
	}
	s.progressFlushedAt = now
	s.progressDirty = false
	s.saveSettings()
}

// flushProgress 强制把解锁集写盘（Close/回标题/存档时调用）。
func (s *Session) flushProgress() {
	if !s.progressDirty {
		return
	}
	s.progressDirty = false
	s.progressFlushedAt = time.Now()
	s.saveSettings()
}

// isEventCG 判断一个 fm_ 宏是“整屏事件 CG”还是“立绘”。
//
// 两者的命名区别只在第 7 个字符（下标 6）：
//
//	事件 CG：fm_A02_0001 / fm_C01_0001     → 下标 6 是 '_'
//	立绘宏：fm_C01a_01_0_0_0_01            → 下标 6 是 'a'
//
// 早期实现只看下标 3（A..F）与 4/5 的两位数字，fm_C01a 完全满足这两条，
// 于是立绘被当成“全屏 CG”贴到 CG 层（1000x2048 不缩放、居中压住画面），
// 同时还被写进 CG 解锁集——剧情里立绘一出现，鉴赏达成率就开始乱涨。
func isEventCG(name string) bool {
	if len(name) < 8 || name[:3] != "fm_" {
		return false
	}
	switch name[3] {
	case 'A', 'B', 'C', 'D', 'E', 'F':
	default:
		return false
	}
	if name[4] < '0' || name[4] > '9' || name[5] < '0' || name[5] > '9' {
		return false
	}
	return name[6] == '_'
}

// galleryPercent 返回 CG 鉴赏的达成率（0..100）。
//
// 原版按“格子”算：每个格子里是同一组 CG 的若干变体（fm_A01_0001…0012），
// 只要该格任意一张解锁，整格就算达成。用 727 个变体作分母会让一页 20 格
// 的达成率永远停在个位数，与底图上的百分比对不上。
func (s *Session) galleryPercent() int {
	cellNames := s.cgCellNames()
	if len(cellNames) == 0 {
		return 0
	}
	unlocked := 0
	for _, names := range cellNames {
		for _, name := range names {
			if s.unlockedCG[name] {
				unlocked++
				break
			}
		}
	}
	return unlocked * 100 / len(cellNames)
}

// cgCellNames 把 _var 的 [HCG] 名单按“格子”分组（fm_A02_0001 → 组 A02）。
//
// 分组顺序保留名单里的原始顺序：鉴赏页的格子位置就是照这个顺序铺的，
// 打乱顺序会让“已解锁的格子”与缩略图错位。
func (s *Session) cgCellNames() [][]string {
	if len(s.cgList) == 0 {
		return nil
	}
	cells := make([][]string, 0, 96)
	index := make(map[string]int, 96)
	for _, name := range s.cgList {
		key := cgCellKey(name)
		if pos, ok := index[key]; ok {
			cells[pos] = append(cells[pos], name)
			continue
		}
		index[key] = len(cells)
		cells = append(cells, []string{name})
	}
	return cells
}

// cgCellKey 取格子键：事件 CG 用组号（fm_A02_0001 → A02），
// 其余（BGM/立绘）退回完整名字，保证每个条目至少独占一格。
func cgCellKey(name string) string {
	if !isEventCG(name) {
		return name
	}
	return name[3:6]
}
