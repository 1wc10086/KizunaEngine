// mod_sact_util.go: SACT 的子系统（modules/SACT 下的工具文件集合）。
//
// 对应上游文件：
//   - sactcg.c     SACT 内部 CG 表（scg*）
//   - sactamask.c  SACTEFAM.KLD 掩码文件（smaskInit / smaskGet / spEupdateAmap）
//   - sactchart.c  ChartPos 的线性映射（schartPos）
//   - sactcrypto.c 加密入口（上游全部 NOT IMPLEMENTED，这里保持同样的日志）
//   - sactlog.c    回溯日志（sblog*）
//   - sactsound.c  音效通道缓存（ssnd*）
//   - sactstring.c 字符串栈与替换表（sstr*）
//   - sacttimer.c  计时器（stimer*）
//   - drawtext.c   画布文字布局（dt*）
//   - list.c       通用单链表（sactSList）
//
// 另外把 SACT.Music* 需要的 BGM 状态层（bgm.sdlmixer.c 的 current_no/音量/
// 播放起点）由 MusicEngine 的流式音乐通道维护。
//
// 与其它文件的边界：精灵、消息精灵、选择肢、扩展菜单在精灵层
// （mod_sact.go 头部列出的 e.sactSprite* 接口）；本文件不定义 sprite_t，
// 只有 spEupdateAmap 会调用精灵层的 α 掩码合成。
//
// 宿主差异（PORTING.md 的三类允许改动）：
//   - 画布文字：上游把字形栅格化进 SDL 表面；Kizuna 的宿主用 Flutter 平台字体
//     绘制 core.TextRun，所以这里只保留排版并把 run 交给 AGS 文字层。
//   - 音频：上游直接操作 SDL_mixer；这里通过 MusicEngine 接口（事件模型）
//     表达播放/停止/淡出/等待，真正的解码与播放由宿主完成。
//   - 窗口/文件：SACTEFAM.KLD 用普通文件读取（Android 上没有 mmap 需求），
//     日志视图不再开窗口，而是画进主画布。
package engine

import (
	"fmt"
	"os"

	"kizuna/enginego/brand/xsystem35/ald"
	"kizuna/enginego/brand/xsystem35/gfx"
	"kizuna/enginego/core/textcodec"
)

// =====================================================================
// list.c: SList 单链表
// =====================================================================

// sactSList 对应 list.h 的 SList：单向链表节点。
//
// list.c 的 slist_free 不需要移植：Go 的 GC 在丢掉头指针后回收整条链。
// 需要 user_data 的 slist_foreach 用闭包捕获代替。
type sactSList[T any] struct {
	data T
	next *sactSList[T]
}

// sactSlistForeach 对应 slist_foreach。
func sactSlistForeach[T any](list *sactSList[T], fn func(data T)) {
	for ; list != nil; list = list.next {
		fn(list.data)
	}
}

// sactSlistAppend 对应 slist_append：追加到尾部并返回头指针。
func sactSlistAppend[T any](list *sactSList[T], data T) *sactSList[T] {
	node := &sactSList[T]{data: data}
	if list == nil {
		return node
	}
	last := list
	for last.next != nil {
		last = last.next
	}
	last.next = node
	return list
}

// sactSlistRemove 对应 slist_remove：删除第一个等于 data 的节点。
//
// C 版比较指针；Go 用可比较值：对指针元素仍是同一语义，对字符串按内容删除
// （sactlog 用字符串字面量删除指令行，正需要内容比较）。
func sactSlistRemove[T comparable](list *sactSList[T], data T) *sactSList[T] {
	if list == nil {
		return nil
	}
	if list.data == data {
		return list.next
	}
	for node := list; node.next != nil; node = node.next {
		if node.next.data == data {
			node.next = node.next.next
			break
		}
	}
	return list
}

// sactSlistIndex 对应 slist_index：找不到返回 -1。
func sactSlistIndex[T comparable](list *sactSList[T], data T) int {
	i := 0
	for ; list != nil; list = list.next {
		if list.data == data {
			return i
		}
		i++
	}
	return -1
}

// sactSlistLength 对应 slist_length。
func sactSlistLength[T any](list *sactSList[T]) int {
	n := 0
	for ; list != nil; list = list.next {
		n++
	}
	return n
}

// sactSlistNth 对应 slist_nth：越界返回 nil。
func sactSlistNth[T any](list *sactSList[T], n int) *sactSList[T] {
	for list != nil && n > 0 {
		list = list.next
		n--
	}
	return list
}

// sactSlistLast 对应 slist_last。
func sactSlistLast[T any](list *sactSList[T]) *sactSList[T] {
	if list != nil {
		for list.next != nil {
			list = list.next
		}
	}
	return list
}

// sactSlistInsertSorted 对应 slist_insert_sorted：按 cmp 升序插入，返回头。
func sactSlistInsertSorted[T any](list *sactSList[T], data T, cmp func(a, b T) int) *sactSList[T] {
	node := &sactSList[T]{data: data}
	var prev *sactSList[T]
	cur := list
	for cur != nil && cmp(cur.data, data) <= 0 {
		prev = cur
		cur = cur.next
	}
	if prev == nil {
		node.next = list
		return node
	}
	prev.next = node
	node.next = cur
	return list
}

// =====================================================================
// sacttimer.c: 计时器
// =====================================================================

const (
	sactMaxTimer            = 128 // MAX_TIMER
	sactTicksPerCentisecond = 10  // TICKS_PER_CENTISECOND
)

// sactTimerBase 对应 ticks_base[]：每个计时器的起点（VM 时钟毫秒）。
// 用 uint32 保存以保留上游的回绕语义。
var sactTimerBase [sactMaxTimer]uint32

// stimerInit 对应 stimer_init。
func stimerInit() { sactTimerBase = [sactMaxTimer]uint32{} }

// stimerReset 对应 stimer_reset：把计时器重置为 val（1/100 秒）。
func (e *Engine) stimerReset(id, val int) {
	if id < 0 || id >= sactMaxTimer {
		e.logWarning("Invalid timer ID: %d", id)
		return
	}
	sactTimerBase[id] = uint32(e.nowMS) - uint32(val*sactTicksPerCentisecond)
}

// stimerGet 对应 stimer_get：返回从重置起经过的 1/100 秒数。
func (e *Engine) stimerGet(id int) int {
	if id < 0 || id >= sactMaxTimer {
		e.logWarning("Invalid timer ID: %d", id)
		return 0
	}
	diff := uint32(e.nowMS) - sactTimerBase[id] // 32 位无符号差，保留回绕
	return int(diff) / sactTicksPerCentisecond
}

// =====================================================================
// sactstring.c: 字符串栈/替换表/数值格式化
// =====================================================================

const sactStrStackSize = 100 // DEFSTACKSIZE

var sactStrStack []string

// sstrInit 对应 sstr_init：建立字符串栈。
func sstrInit() { sactStrStack = make([]string, 0, sactStrStackSize) }

// sstrReset 对应 sstr_reset：清空栈与替换表。
func sstrReset() {
	sactStrStack = nil
	sact.strReplace = nil
}

// sstrPush 对应 sstr_push：把字符串变量的副本压栈。
func (e *Engine) sstrPush(strno int) {
	sactStrStack = append(sactStrStack, e.svarGet(strno))
}

// sstrPop 对应 sstr_pop：弹出并写回字符串变量。
func (e *Engine) sstrPop(strno int) {
	n := len(sactStrStack) - 1
	if n < 0 {
		return
	}
	e.svarSet(strno, sactStrStack[n])
	sactStrStack = sactStrStack[:n]
}

// sstrRegistReplace 对应 sstr_regist_replace：登记一条替换规则。
// 替换表在 sact.strReplace，由消息精灵显示时按顺序应用。
func (e *Engine) sstrRegistReplace(sstrno, dstrno int) {
	if sstrno == dstrno {
		return
	}
	sact.strReplace = sactSlistAppend(sact.strReplace, sactStrExchange{
		src: e.svarGet(sstrno),
		dst: e.svarGet(dstrno),
	})
}

// sstrNum2Str 对应 sstr_num2str：数值按位数格式化成字符串变量。
//
// 与上游一样分两步：先构造 printf 格式串（"%0<fig>d" 或 "%<fig>d"），
// 再格式化。这样 fig 为负数等边角情况下的行为与 C 的 printf 解析一致。
func (e *Engine) sstrNum2Str(strno, fig, nzeropad, num int) {
	format := fmt.Sprintf("%%%dd", fig)
	if nzeropad != 0 {
		format = fmt.Sprintf("%%0%dd", fig)
	}
	e.svarSet(strno, fmt.Sprintf(format, num))
}

// =====================================================================
// sactchart.c: 图表坐标
// =====================================================================

// schartPos 对应 schart_pos：把分率 val 从 [val1,val2] 映射到 [pos1,pos2]。
//
// 公式：pos = ((pos2-pos1)/(val2-val1))*(val-val1) + pos1
// 整数除法与 C 一样向零截断；中间量用 int32 保留上游 32 位 int 的溢出行为，
// 最后写回 vmvar_t 时再截断成 16 位。
func schartPos(pos *VMVar, pos1, pos2, val1, val2, val int) {
	if pos == nil {
		return
	}
	if val1 == val2 {
		*pos = 0
		return
	}
	den := int32(val2 - val1)
	num := int32(pos2-pos1) * int32(val-val1)
	var v int32
	if den == -1 && num == -1<<31 {
		// INT32_MIN / -1 在 C 里回绕成 INT32_MIN；Go 会 panic，这里显式保留。
		v = num
	} else {
		v = num / den
	}
	v += int32(pos1)
	*pos = VMVar(v)
}

// =====================================================================
// sactcrypto.c: 加密
// =====================================================================

// scrypEncryptWord 对应 scryp_encrypt_word。
//
// 上游只有 WARNING("NOT IMPLEMENTED")：脚本可以正常调用，但没有效果。
// 保留函数与参数，方便以后按需要的作品补上真正的算法。
func scrypEncryptWord(e *Engine, array *VMVar, num, key int) {
	e.logWarning("NOT IMPLEMENTED")
}

// scrypDecryptWord 对应 scryp_decrypt_word（同样未实现）。
func scrypDecryptWord(e *Engine, array *VMVar, num, key int) {
	e.logWarning("NOT IMPLEMENTED")
}

// scrypEncryptStr 对应 scryp_encrypt_str（未实现）。
func scrypEncryptStr(e *Engine, strno, key int) {
	e.logWarning("NOT IMPLEMENTED")
}

// scrypDecryptStr 对应 scryp_decrypt_str（未实现，上游会先打印字符串内容）。
func scrypDecryptStr(e *Engine, strno, key int) {
	e.logWarning("str = '%s'", e.svarGet(strno))
	e.logWarning("NOT IMPLEMENTED")
}

// =====================================================================
// sactsound.c: 音效
// =====================================================================

// 音效通道缓存：使用 Wav 通道 1..20（sactsound.c 的 CACHEMAX/SLOTOFFSET）。
const (
	sactSoundCacheMax    = 20
	sactSoundSlotOffset  = 1
	sactSoundLRReverseCh = 30 // 左右反转固定用的通道
)

var (
	sactSoundCache  [sactSoundCacheMax]int
	sactSoundCacheI int
)

// ssndInit 对应 ssnd_init。
func ssndInit() {
	sactSoundCacheI = 0
	sactSoundCache = [sactSoundCacheMax]int{}
}

// ssndGetNext 对应 slt_getnext：找一个空闲槽位（循环覆盖最旧的）。
func ssndGetNext(no int) int {
	idx := sactSoundCacheI % sactSoundCacheMax
	sactSoundCache[idx] = no
	sactSoundCacheI++
	if sactSoundCacheI == sactSoundCacheMax {
		sactSoundCacheI = 0
	}
	return idx + sactSoundSlotOffset
}

// ssndFind 对应 slt_find：返回编号所在的槽位，没有返回 -1。
func ssndFind(no int) int {
	for i := 0; i < sactSoundCacheMax; i++ {
		if sactSoundCache[i] == no {
			return i + sactSoundSlotOffset
		}
	}
	return -1
}

// ssndPrepare 对应 ssnd_prepare：把音效读进内存。
func (e *Engine) ssndPrepare(no int) {
	slot := ssndFind(no)
	if slot == -1 {
		slot = ssndGetNext(no)
		e.Music.WavLoad(slot, no)
	}
}

// ssndPlay 对应 ssnd_play：播放音效（循环次数 1 = 只播一遍）。
func (e *Engine) ssndPlay(no int) {
	slot := ssndFind(no)
	if slot == -1 {
		slot = ssndGetNext(no)
		e.Music.WavLoad(slot, no)
	}
	e.Music.WavPlay(slot, 1)
}

// ssndStop 对应 ssnd_stop：淡出并释放槽位。
//
// 上游把 fadeTime 原样传给 mus_wav_fadeout_start（单位毫秒，尽管文档写的是
// 1/100 秒）；这里保持同样的单位。
func (e *Engine) ssndStop(no, fadeTime int) {
	slot := ssndFind(no)
	if slot == -1 {
		return
	}
	e.Music.WavFadeoutStart(slot, fadeTime, 0, 1)
	sactSoundCache[slot-sactSoundSlotOffset] = 0
}

// ssndWait 对应 ssnd_wait：等音效播完。
func (e *Engine) ssndWait(no int) {
	slot := ssndFind(no)
	if slot == -1 {
		return
	}
	e.Music.WavWaitEnd(slot)
	// 事件后端的 WavWaitEnd 只登记等待、不阻塞；VM 必须自己让出到播放结束。
	// 播放位置非 0 表示仍在播放（停止后为 0）。
	for e.Music.WavGetPlayPosition(slot) != 0 && !e.IsQuit {
		e.sleep(10)
	}
	sactSoundCache[slot-sactSoundSlotOffset] = 0
}

// ssndWaitKey 对应 ssnd_waitkey：等音效结束或按键。
//
// 上游用 sys_keywait(25, CANCELABLE) 轮询，sact.waitkey 由事件回调写。
// 这里把输入差量交给精灵层派发（与 WaitKeySimple 相同的循环）。
func (e *Engine) ssndWaitKey(no int, res *VMVar) {
	slot := ssndFind(no)
	if slot == -1 {
		if res != nil {
			*res = 0
		}
		return
	}

	if sact.waitSkipLv > 1 || e.msgSkipIsSkipping() {
		if res != nil {
			*res = sys35KeyRET
		}
		return
	}

	sact.waitType = sactKeywaitSimple
	sact.waitKey = -1

	for sact.waitKey == -1 && e.Music.WavGetPlayPosition(slot) != 0 && !e.IsQuit {
		key := e.keyWait(25, keywaitCancelable)
		e.sactSpritePumpEvents(key)
		e.sactSpriteMain()
	}

	if sact.waitKey == -1 {
		sactSoundCache[slot-sactSoundSlotOffset] = 0
		if res != nil {
			*res = 0
		}
	} else if res != nil {
		*res = VMVar(sact.waitKey)
	}
	sact.waitType = sactKeywaitNone
}

// ssndPrepareLRRev 对应 ssnd_prepareLRrev：左右反转准备。
func (e *Engine) ssndPrepareLRRev(no int) {
	e.Music.WavLoadLRSW(sactSoundLRReverseCh, no)
}

// ssndPlayLRRev 对应 ssnd_playLRrev：左右反转播放。
func (e *Engine) ssndPlayLRRev(no int) {
	e.Music.WavLoadLRSW(sactSoundLRReverseCh, no)
	e.Music.WavPlay(sactSoundLRReverseCh, 1)
}

// ssndGetLinkNum 对应 ssnd_getlinknum：上游未实现，恒返回 0。
func (e *Engine) ssndGetLinkNum(no int) int {
	e.logWarning("NOT IMPLEMENTED")
	return 0
}

// ssndStopAll 对应 ssnd_stopall：淡出所有正在播放的音效。
func (e *Engine) ssndStopAll(t int) {
	for i := 0; i < sactSoundCacheMax; i++ {
		if sactSoundCache[i] > 0 {
			e.Music.WavFadeoutStart(i+sactSoundSlotOffset, t, 0, 1)
			sactSoundCache[i] = 0
		}
	}
}

// =====================================================================
// BGM（音乐）层
// =====================================================================

// sactMusicWait 对应 musbgm_wait，超时单位为 10 ms。
func (e *Engine) sactMusicWait(no, timeout int) {
	for timeout > 0 && e.Music.BGMPlaying(no) && !e.IsQuit {
		timeout--
		e.sleep(10)
	}
}

// =====================================================================
// sactamask.c: SACTEFAM.KLD 掩码
// =====================================================================

// sactAMaskData 对应 SACTEFAM_t。
type sactAMaskData struct {
	data    []byte // 对应 mmap_t（整个 SACTEFAM.KLD）
	datanum int    // 掩码文件个数
	no      []int  // 剧本侧编号
	offset  []int  // 数据偏移
}

var sactAM sactAMaskData

// smaskInit 对应 smask_init：读取 SACTEFAM.KLD 的索引表。
//
// 文件布局（全部小端，上游用 LittleEndian_getDW）：
// 偏移 0 是掩码文件个数；第 i 项在 16+i*16：+0 剧本侧编号，+8 数据偏移。
func (e *Engine) smaskInit(path string) bool {
	if sactAM.data != nil {
		return true // already loaded
	}
	data, err := os.ReadFile(path)
	if err != nil {
		e.logWarning("smask_init: cannot read %s: %v", path, err)
		return false
	}
	datanum := int(le32(data, 0))
	// 上游没有边界检查；Go 必须挡住损坏头里的天文数字，否则 make 会 OOM。
	if datanum < 0 || 16+datanum*16 > len(data) {
		e.logWarning("smask_init: invalid index table in %s", path)
		return false
	}
	sactAM.data = data
	sactAM.datanum = datanum
	sactAM.no = make([]int, datanum)
	sactAM.offset = make([]int, datanum)
	for i := 0; i < datanum; i++ {
		sactAM.no[i] = int(le32(data, 16+i*16))
		sactAM.offset[i] = int(le32(data, 16+i*16+8))
	}
	return true
}

// smaskGet 对应 smask_get：按编号线性查找并展开成 CG。
func smaskGet(no int) *gfx.CG {
	i := 0
	for ; i < sactAM.datanum; i++ {
		if sactAM.no[i] == no {
			break
		}
	}
	if i == sactAM.datanum {
		return nil
	}
	off := sactAM.offset[i]
	if off < 0 || off >= len(sactAM.data) {
		return nil
	}
	cg, ok := gfx.Pms256Extract(sactAM.data[off:])
	if !ok {
		return nil
	}
	return cg
}

// spEupdateAmap 对应 sp_eupdate_amap：带 α 掩码的画面更新。
//
// 上游从 SACTEFAM.KLD 取出掩码（sactamask.c），再用 effect_sactamask
// 在 time*10 毫秒内按进度把掩码写进 alpha 通道并逐帧合成。掩码文件的解析
// 在这里；逐帧合成由精灵层的 sactSpriteEffectAMap 完成（它需要主画布与
// 精灵更新状态）。
func (e *Engine) spEupdateAmap(index, time, cancel int) {
	mask := smaskGet(index)
	if mask == nil {
		e.sactSpriteUpdateAll(true)
		return
	}
	defer mask.Free()

	e.sactSpriteEffectAMap(mask, time, cancel)
	e.AGS.UpdateFull()
}

// =====================================================================
// sactlog.c: 回溯日志
// =====================================================================

const (
	sactLogMsgLines      = 6  // LOGMSG_LINES
	sactLogIndexFontsize = 10 // INDEX_FONTSIZE
	sactLogFontsize      = 20 // FONTSIZE
)

// sactLogMsg 对应 logmsg[]：日志视图底部的操作说明（显示时临时追加）。
var sactLogMsg = [sactLogMsgLines]string{
	"\n",
	"※バックログ操作方法※",
	"[ESC]またはマウス右クリックでゲームに戻る",
	"[PageUp][PageDown]でページスクロール",
	"[↑][↓]またはマウスホイールで行スクロール",
	"\n",
}

var (
	sactLogCurline int         // curline：从底部数起的显示行
	sactLogBack    *gfx.Region // back：进入日志前的画面
)

// sactLogLineNum 对应 LOGLINENUM：一屏能显示的行数。
func (e *Engine) sactLogLineNum() int {
	if e.AGS.DIB == nil || e.AGS.DIB.Height <= 0 {
		return 1
	}
	n := e.AGS.DIB.Height / sactLogFontsize
	if n < 1 {
		n = 1
	}
	return n
}

// sactLogText 把日志里的 UTF-8 文字转成 DrawString 需要的 SJIS 字节串。
// CP932 表示不了时原样返回，由宿主字体兜底。
func sactLogText(s string) string {
	if out, err := textcodec.EncodeCP932(s); err == nil {
		return string(out)
	}
	return s
}

// sactDrawLog 对应 draw_log：把最近 curline 行画到主画布。
//
// 上游先在 main_surface 上叠一张半透明横幅和页码，再从后往前画行。
// 宿主差异：文字层没有半透明像素 blit，横幅的变暗效果省略；字体
// （明朝/哥特）在 TextRun 里也没有对应字段，只保留字号。
func (e *Engine) sactDrawLog() {
	dib := e.AGS.DIB
	if dib == nil {
		return
	}

	// 重画前先恢复进入日志时的画面：AGS 的文字 run 只能整屏清除，
	// 否则每次翻页都会把旧行叠加在新行上。
	if sactLogBack != nil {
		e.AGS.PutRegion(sactLogBack, 0, 0)
	}

	y := 0
	cur := sactLogCurline

	// 页码信息（右上角，10px）。
	pinfo := fmt.Sprintf("%d/%d", sactLogCurline, sactSlistLength(sact.log))
	e.AGS.DrawString(dib.Width-sactLogIndexFontsize*len(pinfo)/2, 0, pinfo, 255, sactLogIndexFontsize)

	// 显示起始行：从底部数第 curline 行。
	node := sactSlistNth(sact.log, sactSlistLength(sact.log)-sactLogCurline)
	lineNum := e.sactLogLineNum()
	for i := 0; i < lineNum; i++ {
		// 上游是 continue 而非 break：行数用完后 y 也不再前进。
		if cur <= 0 {
			continue
		}
		if node == nil {
			break
		}
		str := node.data
		if str == "\n" {
			// 分隔线：上游画 3px 白色半透明横线。
			e.AGS.FillRectangle(0, y+sactLogFontsize/2, dib.Width, 3, e.sactLogWhite())
		} else {
			e.AGS.DrawString(0, y, sactLogText(str), 255, sactLogFontsize)
		}
		y += sactLogFontsize
		cur--
		node = node.next
	}

	e.AGS.UpdateFull()
}

// sactLogWhite 返回白像素值：8bpp 是调色板 255，更深的模式是 0xFFFFFF。
func (e *Engine) sactLogWhite() uint32 {
	if e.AGS.WorldDepth == 8 {
		return 255
	}
	return 0xffffff
}

// sblogStart 对应 sblog_start：进入日志视图。1.2 以前返回 false。
func (e *Engine) sblogStart() bool {
	if sact.version < sactVersion120 {
		return false
	}

	// 追加操作说明。
	for i := 0; i < sactLogMsgLines; i++ {
		sact.log = sactSlistAppend(sact.log, sactLogMsg[i])
	}

	if e.AGS.DIB != nil {
		sactLogBack = e.AGS.SaveRegion(0, 0, e.AGS.DIB.Width, e.AGS.DIB.Height)
	}
	sactLogCurline = 6
	e.sactDrawLog()
	return true
}

// sblogEnd 对应 sblog_end：退出日志视图并移除操作说明。
//
// 宿主差异：文字层没有“部分恢复”的接口，整屏恢复（PutRegion）会同时清掉
// 日志之前已有的文字 run；当前对白会由游戏的下一次消息输出重画。
func (e *Engine) sblogEnd() {
	if sactLogBack != nil {
		e.AGS.PutRegion(sactLogBack, 0, 0)
		sactLogBack = nil
	}
	e.AGS.UpdateFull()

	for i := 0; i < sactLogMsgLines; i++ {
		sact.log = sactSlistRemove(sact.log, sactLogMsg[i])
	}
}

// sblogPageUp 对应 sblog_pageup：向上一页（更旧的行）。
func (e *Engine) sblogPageUp() {
	sactLogCurline = min(sactSlistLength(sact.log), sactLogCurline+(e.sactLogLineNum()-1))
	e.sactDrawLog()
}

// sblogPageDown 对应 sblog_pagedown：向下一页。
func (e *Engine) sblogPageDown() {
	sactLogCurline = max(1, sactLogCurline-(e.sactLogLineNum()-1))
	e.sactDrawLog()
}

// sblogPagePre 对应 sblog_pagepre：上移一行。
func (e *Engine) sblogPagePre() {
	sactLogCurline = max(1, sactLogCurline-1)
	e.sactDrawLog()
}

// sblogPageNext 对应 sblog_pagenext：下移一行。
func (e *Engine) sblogPageNext() {
	sactLogCurline = min(sactSlistLength(sact.log), sactLogCurline+1)
	e.sactDrawLog()
}

// =====================================================================
// sactcg.c: SACT 内部 CG 表
// =====================================================================

// SACT 内部 CG 的种类（sactcg.h 的 enum sactcg_type）。
const (
	sactCGNotUsed = 0 // 未使用
	sactCGLinked  = 1 // 链接到 ALD 的 CG
	sactCGSet     = 2 // CG_Set 等创建
	sactCGReverse = 3 // 翻转创建
	sactCGStretch = 4 // 缩放创建
)

// sactCGMax 对应 CGMAX。
const sactCGMax = 65536

// sactCGText 是文本 CG 的内容。
//
// 宿主不能把字形栅格化进画布：文字连同颜色/字号保存在 CG 里，
// 合成层绘制该 CG 时应输出 core.TextRun（而不是贴像素）。
type sactCGText struct {
	str   string
	size  int
	color gfx.Color
}

// sactCGInfo 对应 cginfo_t。
//
// 表示约定：sf 统一是 24bpp 的 0xRRGGBB 像素 + 可选 8bpp alpha 平面
// （等价于上游的 XRGB8888/ARGB8888）；Depth 8 的源 CG 在载入时展开成 RGB。
type sactCGInfo struct {
	typ    int
	no     int
	sf     *gfx.Surface
	refcnt int
	text   *sactCGText // 文本 CG 的文字（sf 是透明占位画布）
}

var sactCGStore []*sactCGInfo // 对应 cg_store：首次使用时分配

// sactCGEnsureStore 对应 scg_ensure_store。
func sactCGEnsureStore() {
	if sactCGStore == nil {
		sactCGStore = make([]*sactCGInfo, sactCGMax)
	}
}

// sactCGAssertNo 对应 SPCG_ASSERT_NO：只检查上界。
// 负数在 C 里是越界写（未定义行为），Go 里会 panic，所以也一并挡住。
func sactCGAssertNo(e *Engine, no int) bool {
	if no > sactCGMax-1 {
		e.logWarning("no is too large (should be %d < %d)", no, sactCGMax)
		return false
	}
	if no < 0 {
		e.logWarning("negative CG number: %d", no)
		return false
	}
	return true
}

// scgNew 对应 scg_new：建立并登记一个 CG（同号旧 CG 先释放）。
func (e *Engine) scgNew(typ, no int, sf *gfx.Surface) *sactCGInfo {
	info := &sactCGInfo{typ: typ, no: no, sf: sf, refcnt: 1}
	sactCGEnsureStore()
	e.scgFree(no)
	sactCGStore[no] = info
	return info
}

// sactCGSurfaceFromCG 把 gfx.CG 展开成统一的 24bpp RGB + alpha 平面。
func sactCGSurfaceFromCG(cg *gfx.CG, fallback *[256]gfx.Color) *gfx.Surface {
	if cg == nil || cg.Width <= 0 || cg.Height <= 0 {
		return nil
	}
	sf := gfx.NewSurface(cg.Width, cg.Height, 24)
	n := cg.Width * cg.Height
	switch cg.Depth {
	case 8:
		// 调色板下标 -> RGB；CG 自带调色板优先，否则用系统调色板。
		for i := 0; i < n; i++ {
			idx := 0
			if i < len(cg.Pic) {
				idx = int(cg.Pic[i])
			}
			var c gfx.Color
			if idx < len(cg.Pal) {
				c = cg.Pal[idx]
			} else if fallback != nil {
				c = fallback[idx]
			}
			sf.Pix[i] = uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
		}
	case 16:
		// RGB565 小端 -> RGB888。
		for i := 0; i < n; i++ {
			off := i * 2
			if off+1 >= len(cg.Pic) {
				break
			}
			v := uint16(cg.Pic[off]) | uint16(cg.Pic[off+1])<<8
			r := uint8((v >> 11) & 0x1f)
			g := uint8((v >> 5) & 0x3f)
			b := uint8(v & 0x1f)
			sf.Pix[i] = uint32(r<<3|r>>2)<<16 | uint32(g<<2|g>>4)<<8 | uint32(b<<3|b>>2)
		}
	default: // 24bpp：B,G,R 字节序
		for i := 0; i < n; i++ {
			off := i * 3
			if off+2 >= len(cg.Pic) {
				break
			}
			sf.Pix[i] = uint32(cg.Pic[off+2])<<16 | uint32(cg.Pic[off+1])<<8 | uint32(cg.Pic[off])
		}
	}
	if cg.Alpha != nil {
		sf.Alpha = make([]byte, n)
		copy(sf.Alpha, cg.Alpha)
	}
	return sf
}

// scgGet 对应 scg_get：从表里取 CG，没有就从 ALD 载入。
//
// 与上游 cg_load_as_sdlsurface 一样直接从 ALD 解码（不走 cg.c 的缓存），
// 这样调色板 bank 等对缓存 CG 的修改不会影响 SACT 的副本。
func (e *Engine) scgGet(no int) *sactCGInfo {
	if no >= sactCGMax-1 || no < 0 {
		e.logWarning("no is too large (should be %d < %d)", no, sactCGMax)
		return nil
	}
	if sactCGStore != nil && sactCGStore[no] != nil {
		return sactCGStore[no]
	}
	dfile, err := e.DRI.Get(ald.DRIFileCG, no-1)
	if err != nil || dfile == nil {
		e.logWarning("load fail (%d)", no-1)
		return nil
	}
	defer dfile.Release()
	// 上游还会按审查列表（is_censored_cg）给部分 CG 打马赛克；这是调试/审查
	// 用途的宿主配置，Kizuna 不需要，省略。
	cg := e.cgExtract(e.checkCGFormat(dfile.Bytes), dfile.Bytes)
	if cg == nil {
		e.logWarning("load fail (%d)", no-1)
		return nil
	}
	sf := sactCGSurfaceFromCG(cg, &e.AGS.Pal)
	cg.Free()
	return e.scgNew(sactCGLinked, no, sf)
}

// scgAddRef 对应 scg_addref：取 CG 并增加引用计数。
func (e *Engine) scgAddRef(no int) *sactCGInfo {
	info := e.scgGet(no)
	if info != nil {
		info.refcnt++
	}
	return info
}

// scgDeref 对应 scg_deref：引用计数归零时释放表面。
func scgDeref(cg *sactCGInfo) {
	if cg == nil {
		return
	}
	cg.refcnt--
	if cg.refcnt > 0 {
		return
	}
	// Go 由 GC 回收内存；这里断开大块像素的引用，等价于 free + DestroySurface。
	cg.sf = nil
	cg.text = nil
}

// scgCreate 对应 scg_create：纯色矩形 CG（alpha = 混合率）。
func (e *Engine) scgCreate(wNumCG, wWidth, wHeight, wR, wG, wB, wBlendRate int) {
	if !sactCGAssertNo(e, wNumCG) {
		return
	}
	sf := gfx.NewSurface(wWidth, wHeight, 24)
	pix := uint32(uint8(wR))<<16 | uint32(uint8(wG))<<8 | uint32(uint8(wB))
	for i := range sf.Pix {
		sf.Pix[i] = pix
	}
	sf.Alpha = make([]byte, len(sf.Pix))
	for i := range sf.Alpha {
		sf.Alpha[i] = byte(wBlendRate)
	}
	e.scgNew(sactCGSet, wNumCG, sf)
}

// scgCreateReverse 对应 scg_create_reverse：翻转已有的 CG。
func (e *Engine) scgCreateReverse(wNumCG, wNumSrcCG, wReverseX, wReverseY int) {
	if !sactCGAssertNo(e, wNumCG) || !sactCGAssertNo(e, wNumSrcCG) {
		return
	}
	src := e.scgGet(wNumSrcCG)
	if src == nil {
		return
	}
	sf := sactCGDuplicate(src.sf)
	if wReverseX != 0 {
		e.AGS.FlipSurfaceHorizontal(sf)
	}
	if wReverseY != 0 {
		e.AGS.FlipSurfaceVertical(sf)
	}
	e.scgNew(sactCGReverse, wNumCG, sf)
}

// sactCGScaleSurface 是最近邻缩放：SDL_BlitSurfaceScaled 在 SDL3 里也是
// 整数步进的简单拉伸，没有插值。
func sactCGScaleSurface(src *gfx.Surface, w, h int) *gfx.Surface {
	dst := gfx.NewSurface(w, h, 24)
	if src == nil || src.Width <= 0 || src.Height <= 0 || dst.Width <= 0 || dst.Height <= 0 {
		return dst
	}
	if src.Alpha != nil {
		dst.Alpha = make([]byte, len(dst.Pix))
	}
	for y := 0; y < dst.Height; y++ {
		sy := y * src.Height / dst.Height
		for x := 0; x < dst.Width; x++ {
			sx := x * src.Width / dst.Width
			si := sy*src.Width + sx
			di := y*dst.Width + x
			dst.Pix[di] = src.Pix[si]
			if dst.Alpha != nil {
				dst.Alpha[di] = src.Alpha[si]
			}
		}
	}
	return dst
}

// scgCreateStretch 对应 scg_create_stretch：缩放已有的 CG。
func (e *Engine) scgCreateStretch(wNumCG, wWidth, wHeight, wNumSrcCG int) {
	if !sactCGAssertNo(e, wNumCG) || !sactCGAssertNo(e, wNumSrcCG) {
		return
	}
	src := e.scgGet(wNumSrcCG)
	if src == nil {
		return
	}
	e.scgNew(sactCGStretch, wNumCG, sactCGScaleSurface(src.sf, wWidth, wHeight))
}

// sactCGDuplicate 复制一个表面（像素 + alpha 平面）。
func sactCGDuplicate(sf *gfx.Surface) *gfx.Surface {
	if sf == nil {
		return nil
	}
	out := gfx.NewSurface(sf.Width, sf.Height, sf.Depth)
	copy(out.Pix, sf.Pix)
	if sf.Alpha != nil {
		out.Alpha = append([]byte(nil), sf.Alpha...)
	}
	return out
}

// sactCGToARGB 对应上游 `sdl_ConvertSurface(base, SDL_PIXELFORMAT_ARGB8888)`：
// 复制并保证有 alpha 平面（缺省完全不透明）。
func sactCGToARGB(sf *gfx.Surface) *gfx.Surface {
	dst := sactCGDuplicate(sf)
	if dst == nil {
		return nil
	}
	if dst.Alpha == nil {
		dst.Alpha = make([]byte, len(dst.Pix))
		for i := range dst.Alpha {
			dst.Alpha[i] = 255
		}
	}
	return dst
}

// sactCGBlend 对应 sactcg.c 的 blend()。
//
// 上游把小端 ARGB8888 的逐像素公式写死：
//
//	alpha = 源有 α 平面 ? 源 α : 目标 α
//	alpha==0 不画；==255 直接覆盖 RGB；否则
//	    dst = (dst*(255-a) + src*a) / 255
//	mode!=0 时目标 α 累加并饱和到 255
//
// 注意上游的源指针从 (0,0) 起算而目标从 (rect.x, rect.y) 起算：
// 负坐标裁剪时源不会跟着偏移（上游的怪癖），这里原样保留。
func sactCGBlend(base *gfx.Surface, x, y int, blendSrc *gfx.Surface, mode int) *gfx.Surface {
	dst := sactCGToARGB(base)
	if dst == nil || blendSrc == nil {
		return dst
	}
	srcHasAlpha := blendSrc.Alpha != nil
	rect, ok := gfx.Intersect(
		gfx.Rect{X: 0, Y: 0, W: dst.Width, H: dst.Height},
		gfx.Rect{X: x, Y: y, W: blendSrc.Width, H: blendSrc.Height},
	)
	if !ok {
		return dst
	}
	for i := 0; i < rect.H; i++ {
		for j := 0; j < rect.W; j++ {
			di := (i+rect.Y)*dst.Width + (j + rect.X)
			si := i*blendSrc.Width + j
			if di < 0 || di >= len(dst.Pix) || si < 0 || si >= len(blendSrc.Pix) {
				continue
			}
			srcA := byte(255)
			if srcHasAlpha && si < len(blendSrc.Alpha) {
				srcA = blendSrc.Alpha[si]
			}
			dstA := dst.Alpha[di]
			alpha := dstA
			if srcHasAlpha {
				alpha = srcA
			}
			sp := blendSrc.Pix[si]
			if alpha != 0 {
				if alpha == 255 {
					dst.Pix[di] = sp & 0xffffff
				} else {
					dp := dst.Pix[di]
					a := int(alpha)
					dr, dg, db := int((dp>>16)&0xff), int((dp>>8)&0xff), int(dp&0xff)
					sr, sg, sb := int((sp>>16)&0xff), int((sp>>8)&0xff), int(sp&0xff)
					dst.Pix[di] = uint32((dr*(255-a)+sr*a)/255)<<16 |
						uint32((dg*(255-a)+sg*a)/255)<<8 |
						uint32((db*(255-a)+sb*a)/255)
				}
			}
			if mode != 0 {
				sum := int(dstA) + int(srcA)
				if sum > 255 {
					sum = 255
				}
				dst.Alpha[di] = byte(sum)
			}
		}
	}
	return dst
}

// scgCreateBlend 对应 scg_create_blend：把 blend CG 叠到 base 上生成新 CG。
func (e *Engine) scgCreateBlend(wNumDstCG, wNumBaseCG, wX, wY, wNumBlendCG, wAlphaMapMode int) {
	if !sactCGAssertNo(e, wNumDstCG) || !sactCGAssertNo(e, wNumBaseCG) || !sactCGAssertNo(e, wNumBlendCG) {
		return
	}
	basecg := e.scgGet(wNumBaseCG)
	blendcg := e.scgGet(wNumBlendCG)
	if basecg == nil || blendcg == nil {
		return
	}
	sf := sactCGBlend(basecg.sf, wX, wY, blendcg.sf, wAlphaMapMode)
	e.scgNew(sactCGSet, wNumDstCG, sf)
}

// sactCGNewText 建立文本 CG：宽度按字体度量，高度是字号；
// 像素画布保持透明，文字内容存在 text 字段里。
func (e *Engine) sactCGNewText(wNumCG, wSize, wR, wG, wB int, str string) {
	spec := gfx.FontSpec{Type: gfx.FontGothic, Weight: gfx.FontWeightBold, Size: wSize}
	w, _ := gfx.MeasureText(spec, e.toSJIS(str))
	if w <= 0 {
		w = 1
	}
	h := wSize
	if h <= 0 {
		h = 1
	}
	sf := gfx.NewSurface(w, h, 24)
	sf.Alpha = make([]byte, len(sf.Pix)) // 全透明：字形由宿主按 text 元数据绘制
	info := e.scgNew(sactCGSet, wNumCG, sf)
	info.text = &sactCGText{
		str:   str,
		size:  wSize,
		color: gfx.Color{R: uint8(wR), G: uint8(wG), B: uint8(wB), A: 255},
	}
}

// scgCreateText 对应 scg_create_text：从字符串变量生成文字 CG。
func (e *Engine) scgCreateText(wNumCG, wSize, wR, wG, wB, wText int) {
	if !sactCGAssertNo(e, wNumCG) {
		return
	}
	if e.svarLength(wText) == 0 {
		return
	}
	e.sactCGNewText(wNumCG, wSize, wR, wG, wB, e.svarGet(wText))
}

// scgCreateTextNum 对应 scg_create_textnum：从数值生成文字 CG。
func (e *Engine) scgCreateTextNum(wNumCG, wSize, wR, wG, wB, wFigs, wZeroPadding, wValue int) {
	if !sactCGAssertNo(e, wNumCG) {
		return
	}
	// 与上游一致：先构造格式串再格式化。
	format := fmt.Sprintf("%%%dd", wFigs)
	if wZeroPadding != 0 {
		format = fmt.Sprintf("%%0%dd", wFigs)
	}
	e.sactCGNewText(wNumCG, wSize, wR, wG, wB, fmt.Sprintf(format, wValue))
}

// scgCopy 对应 scg_copy：复制 CG。
func (e *Engine) scgCopy(wNumDstCG, wNumSrcCG int) {
	if !sactCGAssertNo(e, wNumDstCG) || !sactCGAssertNo(e, wNumSrcCG) {
		return
	}
	src := e.scgGet(wNumSrcCG)
	if src == nil {
		return
	}
	e.scgNew(sactCGSet, wNumDstCG, sactCGDuplicate(src.sf))
}

// sactCGBlit 对应 sdl_BlitSurface 的默认（无混合）语义：把源矩形原样复制到
// 目标矩形。alpha 平面存在时一起复制；源没有 alpha 时保持目标 alpha。
func sactCGBlit(src *gfx.Surface, srcRect gfx.Rect, dst *gfx.Surface, dstRect gfx.Rect) {
	if src == nil || dst == nil || srcRect.Empty() {
		return
	}
	for row := 0; row < srcRect.H; row++ {
		sy := srcRect.Y + row
		dy := dstRect.Y + row
		if sy < 0 || sy >= src.Height || dy < 0 || dy >= dst.Height {
			continue
		}
		for col := 0; col < srcRect.W; col++ {
			sx := srcRect.X + col
			dx := dstRect.X + col
			if sx < 0 || sx >= src.Width || dx < 0 || dx >= dst.Width {
				continue
			}
			si := sy*src.Width + sx
			di := dy*dst.Width + dx
			dst.Pix[di] = src.Pix[si]
			if dst.Alpha != nil && src.Alpha != nil {
				dst.Alpha[di] = src.Alpha[si]
			}
		}
	}
}

// scgCut 对应 scg_cut：剪出源 CG 的一块生成新 CG。
func (e *Engine) scgCut(wNumDstCG, wNumSrcCG, wX, wY, wWidth, wHeight int) {
	if !sactCGAssertNo(e, wNumDstCG) || !sactCGAssertNo(e, wNumSrcCG) {
		return
	}
	src := e.scgGet(wNumSrcCG)
	if src == nil {
		return
	}
	sf := gfx.NewSurface(wWidth, wHeight, src.sf.Depth)
	if src.sf.Alpha != nil {
		sf.Alpha = make([]byte, len(sf.Pix))
	}
	sactCGBlit(src.sf, gfx.Rect{X: wX, Y: wY, W: wWidth, H: wHeight}, sf, gfx.Rect{W: wWidth, H: wHeight})
	e.scgNew(sactCGSet, wNumDstCG, sf)
}

// scgPartCopy 对应 scg_partcopy：保持原尺寸，只把指定区域贴回。
func (e *Engine) scgPartCopy(wNumDstCG, wNumSrcCG, wX, wY, wWidth, wHeight int) {
	if !sactCGAssertNo(e, wNumDstCG) || !sactCGAssertNo(e, wNumSrcCG) {
		return
	}
	src := e.scgGet(wNumSrcCG)
	if src == nil {
		return
	}
	sf := gfx.NewSurface(src.sf.Width, src.sf.Height, src.sf.Depth)
	// 上游先填不透明黑色，再把源区域贴回。
	for i := range sf.Pix {
		sf.Pix[i] = 0
	}
	sf.Alpha = make([]byte, len(sf.Pix))
	for i := range sf.Alpha {
		sf.Alpha[i] = 255
	}
	sactCGBlit(src.sf, gfx.Rect{X: wX, Y: wY, W: wWidth, H: wHeight}, sf, gfx.Rect{X: wX, Y: wY, W: wWidth, H: wHeight})
	e.scgNew(sactCGSet, wNumDstCG, sf)
}

// scgFreeAll 对应 scg_freeall。
// 上游从 1 开始循环（0 号不释放），这里保持一致。
func (e *Engine) scgFreeAll() {
	if sactCGStore == nil {
		return
	}
	for i := 1; i < sactCGMax; i++ {
		e.scgFree(i)
	}
	sactCGStore = nil
}

// scgFree 对应 scg_free：从表里移除并减少引用计数。
func (e *Engine) scgFree(no int) {
	if !sactCGAssertNo(e, no) {
		return
	}
	if sactCGStore == nil {
		return
	}
	cg := sactCGStore[no]
	if cg == nil {
		return
	}
	scgDeref(cg)
	sactCGStore[no] = nil
}

// scgQueryType 对应 scg_querytype：0 未使用 / 1 链接 / 2-4 创建。
func (e *Engine) scgQueryType(wNumCG int) int {
	if wNumCG >= sactCGMax-1 || wNumCG < 0 {
		return sactCGNotUsed
	}
	if sactCGStore != nil && sactCGStore[wNumCG] != nil {
		return sactCGStore[wNumCG].typ
	}
	// 链接 CG 即使还没载入表里也是有效的。
	if e.DRI.IsLinked(ald.DRIFileCG, wNumCG-1) {
		return sactCGLinked
	}
	return sactCGNotUsed
}

// scgQuerySize 对应 scg_querysize：取得 CG 大小。
func (e *Engine) scgQuerySize(wNumCG int, w, h *VMVar) bool {
	if w != nil {
		*w = 0
	}
	if h != nil {
		*h = 0
	}
	if wNumCG >= sactCGMax-1 || wNumCG < 0 {
		return false
	}
	var cg *sactCGInfo
	if sactCGStore != nil {
		cg = sactCGStore[wNumCG]
	}
	if cg == nil && e.DRI.IsLinked(ald.DRIFileCG, wNumCG-1) {
		cg = e.scgGet(wNumCG)
	}
	if cg == nil || cg.sf == nil {
		return false
	}
	if w != nil {
		*w = VMVar(cg.sf.Width)
	}
	if h != nil {
		*h = VMVar(cg.sf.Height)
	}
	return true
}

// scgQueryBpp 对应 scg_querybpp。
//
// 上游表面是 SDL ARGB8888/XRGB8888，SDL_BITSPERPIXEL 恒为 32；
// 本移植用 24bpp 像素 + 8bpp alpha 平面表达同一格式，所以也返回 32。
func (e *Engine) scgQueryBpp(wNumCG int) int {
	if wNumCG >= sactCGMax-1 || wNumCG < 0 {
		return 0
	}
	if sactCGStore == nil || sactCGStore[wNumCG] == nil || sactCGStore[wNumCG].sf == nil {
		return 0
	}
	return 32
}

// scgExistAlphaMap 对应 scg_existalphamap：CG 是否带 alpha 平面。
func (e *Engine) scgExistAlphaMap(wNumCG int) bool {
	if wNumCG >= sactCGMax-1 || wNumCG < 0 {
		return false
	}
	if sactCGStore == nil || sactCGStore[wNumCG] == nil || sactCGStore[wNumCG].sf == nil {
		return false
	}
	return sactCGStore[wNumCG].sf.Alpha != nil
}
