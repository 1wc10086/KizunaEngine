// Package capi 是引擎的 C ABI 实现层：句柄表、RPC 分派、合成与状态编码。
//
// 这里刻意不导出任何 `//export` 符号——那五个 FFI 入口留在各自的 cmd 包里
// （`cmd/engine` 供 Android/桌面使用，仓库根部的 `bridge` 模块把引擎与内核
// 合成一个 Apple 静态库）。原因见 bridge/cmd/bridge/main.go 的说明：
// iOS 只能静态链接，而两个独立的 Go c-archive 会把各自的运行时符号带进来，
// 链接时报重复定义。capi 不依赖 cgo 之外的东西，因此两种入口都能复用同一份逻辑，
// 分派语义、字段号与锁顺序只在这里维护一次。
package capi

/* #include <stdlib.h> */
import "C"

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"unsafe"

	"kizuna/enginego/core"
	"kizuna/enginego/disc"
	_ "kizuna/enginego/drivers"
	"kizuna/enginego/library"
	"kizuna/enginego/wire"
)

const versionString = "kizuna-engine/1.0.0"

type handle struct {
	// mu 是逻辑锁：Run/Advance/Pointer/Choose/Key/Wheel/Load/Save/Text/State… 以及取用
	// h.engine 指针都在它下面，OpCompose 也从 1.0.4 起回到这把锁下（回退理由见
	// dispatchCompose）：Session.Compose 会经 syncScene/absorb/syncTable 读写 Machine
	// 与 Stage，而 Machine 的状态机没有为"被外部 op 并发调用"设计。
	mu sync.Mutex
	// composeMu 是合成的第二道锁，锁顺序恒为 composeMu → mu（dispatchCompose 与
	// KzEngineDestroy 都按这个顺序取）。mu 已经足以挡住"合成与点击 op 并行"和"销毁时
	// 合成还在跑"；留着它是因为合成的互斥不再按品牌分支，入口自己取锁比依赖调用点可靠。
	composeMu sync.Mutex
	engine    core.Engine
}

var (
	handlesMu sync.Mutex
	handles   = map[uintptr]*handle{}
)

func init() {
	installLogger(filepath.Join(os.TempDir(), "kizuna-engine.log"))
	// GC 参数只在这里设一次，作用域是整个进程，理由见 core/gc.go。
	core.ConfigureGC()
}

// Create 分配一个不透明句柄并登记到 handles 表。
//
// 句柄用 C 内存而不是 Go 指针：Dart 会长期保存这个地址，Go GC 看不到它，
// 地址必须保持稳定；同时把 C 指针交还给调用方也符合 cgo 的指针传递规则。
func Create() unsafe.Pointer {
	defer func() {
		if r := recover(); r != nil {
			core.Logf("panic: %v\n%s", r, debug.Stack())
		}
	}()
	p := C.malloc(1)
	if p == nil {
		return nil
	}
	handlesMu.Lock()
	handles[uintptr(p)] = &handle{}
	handlesMu.Unlock()
	return p
}

// Destroy 关闭引擎并释放句柄。
func Destroy(h unsafe.Pointer) {
	defer func() {
		if r := recover(); r != nil {
			core.Logf("panic: %v\n%s", r, debug.Stack())
		}
	}()
	if h == nil {
		return
	}
	handlesMu.Lock()
	entry, ok := handles[uintptr(h)]
	delete(handles, uintptr(h))
	handlesMu.Unlock()
	if !ok {
		return
	}
	if entry != nil {
		// 锁顺序 composeMu → mu，与 dispatchCompose 一致。销毁必须把"正在跑的合成"挡在
		// Close 之外：Close() 会关掉 resource.Set 与 Stage 的解码/音频 worker，而合成还在
		// 读它们。
		entry.composeMu.Lock()
		entry.mu.Lock()
		if closer, ok := entry.engine.(core.Closer); ok && closer != nil {
			_ = closer.Close()
		}
		entry.engine = nil
		entry.mu.Unlock()
		entry.composeMu.Unlock()
	}
	C.free(h)
}

// Invoke 执行一次 RPC 并返回响应字节。调用方负责释放响应（见 cmd 包的 C.CBytes
// 包装）。panic 会被兜住并转成错误响应：让 panic 穿过 cgo 边界会直接终止宿主进程。
func Invoke(h unsafe.Pointer, request []byte) (payload []byte) {
	defer func() {
		if r := recover(); r != nil {
			core.Logf("panic: %v\n%s", r, debug.Stack())
			payload = wire.Error(0, "engine panic")
		}
	}()
	return invokeHandleBytes(h, request)
}

// invokeHandleBytes 是请求分派的实体：各入口的 cgo 薄壳只负责把 C 缓冲变成 []byte，
// 好让分派语义（含"OpCompose 也持逻辑锁"）能在不碰 cgo 的测试里被真实调用。
func invokeHandleBytes(h unsafe.Pointer, buf []byte) []byte {
	if h == nil {
		return wire.Error(0, "nil handle")
	}
	handlesMu.Lock()
	entry, ok := handles[uintptr(h)]
	handlesMu.Unlock()
	if !ok {
		return wire.Error(0, "unknown handle")
	}
	if len(buf) == 0 {
		return wire.BuildResponse(wire.StatusBadRequest, 0, nil)
	}
	op, seq, r, err := wire.ParseRequest(buf)
	if err != nil {
		return wire.BuildResponse(wire.StatusBadRequest, seq, nil)
	}
	// 合成与其余 op 一样整段持逻辑锁，见 dispatchCompose。
	if op == wire.OpCompose {
		return dispatchCompose(entry, seq, r)
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	return dispatch(entry, op, seq, r)
}

// dispatchCompose 是 OpCompose 的专用入口：连 composeMu 一起取，然后与其余 op 一样持
// handle.mu 整段执行合成。
//
// 1.0.2~1.0.3 这里曾按 core.ConcurrentCompose 放行并发品牌（不取 mu，合成与 Pointer/
// Advance/Run 真并发），1.0.4 回退，理由是数据竞争而不是性能偏好：
//   - Session.Compose 不是只读，它经 s.syncScene/s.absorb/stage.syncTable 写 Machine 与
//     Stage 的状态；Machine 的 Run/execGroup/状态机没有为"被外部 op 并发调用"设计，各自
//     加锁的读序列与 pointer 侧的写序列之间没有事务性；
//   - 真机证据：声明并发的品牌在 1.0.2/1.0.3 上 ES.FIRST 版权页黑屏 46~106s（1.0.1
//     同一台机器 1.7s），并伴随 "compose slow: layers=0 scene=266ms" 这种 0 层合成却要
//     几百毫秒的记录；不声明并发的 bishop/emon 完全正常。开发环境用不了 ThreadSanitizer，
//     但三品牌对照 + 回归时间线已经足够定罪；
//   - 双 isolate 的收益（UI isolate 不再被合成排队堵住）留在 Dart 侧，不需要 Go 侧用数据
//     竞争去换。
//
// 代价是点击延迟上限变成一次合成的耗时，补偿在合成本身：Stage.scene 的场景快照缓存把
// 稳态 compose 从"每帧全表重建 + 排序"降到一次键比较。
func dispatchCompose(h *handle, seq uint32, r *wire.Reader) []byte {
	// 锁顺序 composeMu → mu，必须与 KzEngineDestroy 保持一致。
	h.composeMu.Lock()
	defer h.composeMu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.engine == nil {
		return respondError(seq, wire.StatusError, "engine: not open")
	}
	return opCompose(h, seq, r)
}

func dispatch(h *handle, op uint16, seq uint32, r *wire.Reader) []byte {
	switch op {
	case wire.OpOpen:
		return opOpen(h, seq, r)
	case wire.OpBrands:
		return opBrands(seq)
	case wire.OpDetect:
		return opDetect(seq, r)
	case wire.OpScan:
		return opScan(seq, r)
	}
	if h.engine == nil {
		switch op {
		case wire.OpSubmitName,
			wire.OpSubmitYesNo,
			wire.OpAudioDone,
			wire.OpMapButtons,
			wire.OpMapMask,
			wire.OpSelectItems,
			wire.OpSelectFrame,
			wire.OpComposeImages,
			wire.OpSetPreview,
			wire.OpSlotPreview,
			wire.OpCgCatalog,
			wire.OpSetOption,
			wire.OpKey,
			wire.OpWheel,
			// 主界面/影片这四条和上面几条一样是"引擎还没打开时也可能被问到"的查询：
			// 宿主在 open 完成前就会开始轮询 frame，顺手问标题菜单/影片是否存在。
			// 不在这里返回空响应的话，这些查询会得到 error 状态，
			// Dart 侧会把它当成真正的失败抛出来（启动瞬间偶发报错）。
			wire.OpTitleMenu,
			wire.OpTitleSelect,
			wire.OpMovie,
			wire.OpMovieDone,
			wire.OpPromptDialog,
			wire.OpPromptText,
			wire.OpPromptButton,
			wire.OpPanelCommand:
			return wire.BuildResponse(wire.StatusOK, seq, nil)
		}
		return respondError(seq, wire.StatusError, "engine: not open")
	}
	e := h.engine
	switch op {
	case wire.OpInfo:
		info := e.Info()
		w := wire.NewWriter()
		w.U32(2, uint32(info.Width))
		w.U32(3, uint32(info.Height))
		w.Str(4, info.Title)
		w.U32(6, uint32(info.SceneCount))
		w.U32(7, uint32(info.EntryCount))
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpStart:
		step, err := e.Start(r.U32(8))
		if err != nil {
			return respondError(seq, wire.StatusError, err.Error())
		}
		w := wire.NewWriter()
		w.Bool(1, true)
		// 附带实际让出状态，宿主不必额外 Run 一帧来猜启动结果。
		w.U32(10, uint32(step))
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpRun:
		budget := r.U32(9)
		step, err := e.Run(budget)
		if err != nil {
			return respondError(seq, wire.StatusError, err.Error())
		}
		if raster, ok := e.(core.RasterFrameComposer); ok && r.Bool(1) {
			return opRasterTick(e, raster, seq, r, step)
		}
		w := wire.NewWriter()
		w.U32(10, uint32(step))
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpAdvance:
		step, err := e.Advance()
		if err != nil {
			return respondError(seq, wire.StatusError, err.Error())
		}
		w := wire.NewWriter()
		w.U32(10, uint32(step))
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpChoose:
		idx := r.U32(11)
		step, err := e.Choose(idx)
		if err != nil {
			return respondError(seq, wire.StatusError, err.Error())
		}
		w := wire.NewWriter()
		w.U32(10, uint32(step))
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpPointer:
		opCode := r.U32(12)
		x := r.I32(13)
		y := r.I32(14)
		step, err := e.Pointer(opCode, x, y)
		if err != nil {
			return respondError(seq, wire.StatusError, err.Error())
		}
		w := wire.NewWriter()
		w.U32(10, uint32(step))
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpScenes:
		scenes := e.Scenes()
		w := wire.NewWriter()
		w.List(18, func(sub *wire.Writer) {
			for i := range scenes {
				sub.List(0, func(item *wire.Writer) {
					item.U32(19, scenes[i].ID)
					item.Str(20, scenes[i].Name)
					item.U32(65, scenes[i].Group)
					item.U32(66, scenes[i].Index)
					item.Str(80, scenes[i].Title)
					item.StrList(81, scenes[i].Images)
					// f87 与 CG 解锁位共用同一个字段号：两者都是"鉴赏是否可见"，
					// 宿主用同一个读法处理，减少协议面。
					item.Bool(87, scenes[i].Unlocked)
				})
			}
		})
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpSlots:
		slots := e.Slots()
		w := wire.NewWriter()
		w.List(21, func(sub *wire.Writer) {
			for i := range slots {
				sub.List(0, func(item *wire.Writer) {
					item.U32(11, slots[i].Index)
					item.Str(22, slots[i].Title)
					item.Str(24, slots[i].SavedAt)
					item.Str(63, slots[i].Summary)
					item.Bool(64, slots[i].Exists)
				})
			}
		})
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpSave:
		slot := r.U32(11)
		title := r.Str(24)
		var err error
		if saver, ok := e.(core.SlotMediaSaver); ok {
			var audio []core.AudioPosition
			var movies []core.PlaybackMoviePosition
			r.Each(wire.FieldSaveAudioPositions, func(item *wire.Reader) {
				audio = append(audio, core.AudioPosition{
					Channel: item.U32(3), Serial: item.U32(wire.FieldAudioSerial), PositionMS: item.U32(131),
				})
			})
			r.Each(wire.FieldPlaybackMovie, func(item *wire.Reader) {
				movies = append(movies, core.PlaybackMoviePosition{
					Serial: item.U32(69), PositionMS: item.U32(131), Loops: item.U32(3),
				})
			})
			err = saver.SaveWithMedia(slot, title, audio, movies)
		} else {
			err = e.Save(slot, title)
		}
		if err != nil {
			return respondError(seq, wire.StatusError, err.Error())
		}
		w := wire.NewWriter()
		w.Bool(1, true)
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpLoad:
		slot := r.U32(11)
		step, err := e.Load(slot)
		if err != nil {
			return respondError(seq, wire.StatusError, err.Error())
		}
		w := wire.NewWriter()
		w.U32(10, uint32(step))
		if _, ok := e.(core.SlotMediaSaver); ok {
			writePlaybackMovies(w, e)
		}
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpAssetSize:
		path := r.Str(1)
		size := e.AssetSize(path)
		w := wire.NewWriter()
		w.U32(25, uint32(size))
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpReadAsset:
		path := r.Str(1)
		p := r.U64(15)
		n := r.U32(16)
		written := e.ReadAsset(path, unsafe.Add(unsafe.Pointer(nil), p), int(n))
		w := wire.NewWriter()
		w.U32(25, uint32(written))
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpFrame:
		return opFrame(e, seq)
	case wire.OpPlaybackFrame:
		return opPlaybackFrame(e, seq, r)
	case wire.OpDrawList:
		// GPU 合成清单：只有实现 DrawListReporter 的引擎（yuris）会返回内容，
		// 其余品牌返回空响应体，宿主自动退回 OpCompose 位图路径。
		return opDrawList(e, seq, r)
	case wire.OpBakeTexture:
		// 按需取单张纹理像素（零拷贝写进宿主缓冲）。
		return opBakeTexture(e, seq, r)
	case wire.OpAudio:
		audio := e.Audio()
		w := wire.NewWriter()
		writeAudioList(w, audio)
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpText:
		w := wire.NewWriter()
		writeTextField(w, e.Text())
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpChoices:
		choices := e.Choices()
		w := wire.NewWriter()
		w.List(33, func(sub *wire.Writer) {
			for i := range choices {
				sub.List(0, func(item *wire.Writer) {
					item.Str(20, choices[i].Name)
					item.I32(34, choices[i].Value)
					if choices[i].Disabled {
						item.Bool(35, true)
					}
				})
			}
		})
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpState:
		w := wire.NewWriter()
		writeStateFields(w, e.State())
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpTextList:
		units := e.TextList()
		w := wire.NewWriter()
		w.List(39, func(sub *wire.Writer) {
			for i := range units {
				sub.List(0, func(item *wire.Writer) {
					item.Str(19, units[i].ID)
					item.Str(40, units[i].Text)
					item.Str(41, units[i].File)
				})
			}
		})
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpLastError:
		msg := e.LastError()
		w := wire.NewWriter()
		w.Str(42, msg)
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpSubmitName:
		prompter, ok := e.(core.NamePrompter)
		if !ok {
			return wire.BuildResponse(wire.StatusOK, seq, nil)
		}
		value := r.Str(1)
		w := wire.NewWriter()
		w.Bool(1, prompter.SubmitName(value))
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpPromptButton:
		w := wire.NewWriter()
		if receiver, ok := e.(core.PromptButtonReceiver); ok {
			w.Bool(1, receiver.SubmitPromptButton(r.U32(3), r.U32(11)))
		}
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpSubmitYesNo:
		prompter, ok := e.(core.YesNoPrompter)
		if !ok {
			return wire.BuildResponse(wire.StatusOK, seq, nil)
		}
		w := wire.NewWriter()
		w.Bool(1, prompter.SubmitYesNo(r.Bool(2)))
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpAudioDone:
		notifier, ok := e.(core.AudioNotifier)
		if !ok {
			return wire.BuildResponse(wire.StatusOK, seq, nil)
		}
		if tagged, ok := e.(core.SerialAudioNotifier); ok && r.U32(wire.FieldAudioSerial) != 0 {
			tagged.NotifyAudioInstanceCompleted(r.Str(1), r.Bool(2), r.U32(3), r.U32(wire.FieldAudioSerial))
		} else {
			notifier.NotifyAudioCompleted(r.Str(1), r.Bool(2), r.U32(3))
		}
		w := wire.NewWriter()
		w.Bool(1, true)
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpMapButtons:
		exposer, ok := e.(core.MapExposer)
		if !ok {
			return wire.BuildResponse(wire.StatusOK, seq, nil)
		}
		buttons := exposer.MapButtons()
		w := wire.NewWriter()
		w.List(51, func(sub *wire.Writer) {
			for i := range buttons {
				sub.List(0, func(item *wire.Writer) {
					item.U32(11, buttons[i].Index)
					item.Str(1, buttons[i].Image)
					item.I32(13, buttons[i].X)
					item.I32(14, buttons[i].Y)
					item.U32(2, buttons[i].Width)
					item.U32(3, buttons[i].Height)
					item.I32(34, buttons[i].Value)
					item.Str(20, buttons[i].Label)
				})
			}
		})
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpMapMask:
		exposer, ok := e.(core.MapExposer)
		if !ok {
			return wire.BuildResponse(wire.StatusOK, seq, nil)
		}
		has, width, height := exposer.MapMask()
		if width < 0 {
			width = 0
		}
		if height < 0 {
			height = 0
		}
		w := wire.NewWriter()
		w.Bool(1, has)
		w.U32(2, uint32(width))
		w.U32(3, uint32(height))
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpSelectItems:
		exposer, ok := e.(core.SelectItemExposer)
		if !ok {
			return wire.BuildResponse(wire.StatusOK, seq, nil)
		}
		items := exposer.SelectItems()
		w := wire.NewWriter()
		w.List(52, func(sub *wire.Writer) {
			for i := range items {
				sub.List(0, func(item *wire.Writer) {
					item.U32(11, items[i].Index)
					item.Str(31, items[i].Text)
					item.Str(1, items[i].Frame)
					item.I32(13, items[i].X)
					item.I32(14, items[i].Y)
					item.U32(2, items[i].Width)
					item.U32(3, items[i].Height)
					item.I32(15, items[i].TextX)
					item.I32(16, items[i].TextY)
					item.U32(83, items[i].Alignment)
					item.U32(84, items[i].DefaultColor)
					item.U32(85, items[i].SelectColor)
				})
			}
		})
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpSelectFrame:
		composer, ok := e.(core.GalleryComposer)
		if !ok {
			return wire.BuildResponse(wire.StatusOK, seq, nil)
		}
		frame, ok := composer.SelectFrame(r.Str(1))
		return frameResponse(seq, frame, ok)
	case wire.OpComposeImages:
		composer, ok := e.(core.GalleryComposer)
		if !ok {
			return wire.BuildResponse(wire.StatusOK, seq, nil)
		}
		frame, ok := composer.ComposeImages(r.StrList(53))
		return frameResponse(seq, frame, ok)
	case wire.OpSetPreview:
		composer, ok := e.(core.GalleryComposer)
		if !ok {
			return wire.BuildResponse(wire.StatusOK, seq, nil)
		}
		width := r.U32(2)
		height := r.U32(3)
		data := r.Raw(5)
		if len(data) > 0 {
			pixels := append([]byte(nil), data...)
			swapRB(pixels)
			composer.SetPreview(core.Frame{Width: int(width), Height: int(height), Pixels: pixels})
		} else {
			composer.SetPreview(core.Frame{})
		}
		w := wire.NewWriter()
		w.Bool(1, true)
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpSlotPreview:
		previewer, ok := e.(core.SlotPreviewer)
		if !ok {
			return wire.BuildResponse(wire.StatusOK, seq, nil)
		}
		preview, ok := previewer.PreviewSlot(r.U32(11))
		w := wire.NewWriter()
		w.Str(24, preview.SavedAt)
		w.Str(63, preview.Summary)
		w.Str(30, preview.Speaker)
		w.Str(31, preview.Text)
		if ok && preview.Thumb.Width > 0 && preview.Thumb.Height > 0 && len(preview.Thumb.Pixels) > 0 {
			pixels := append([]byte(nil), preview.Thumb.Pixels...)
			swapRB(pixels)
			w.U32(2, uint32(preview.Thumb.Width))
			w.U32(3, uint32(preview.Thumb.Height))
			w.Raw(5, pixels)
		} else {
			w.U32(2, 0)
			w.U32(3, 0)
		}
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpCgCatalog:
		composer, ok := e.(core.GalleryComposer)
		if !ok {
			return wire.BuildResponse(wire.StatusOK, seq, nil)
		}
		groups := composer.CgGroups()
		// 解锁状态单独取：它来自原引擎的全局存档，和"目录里有哪些 CG"是两份数据。
		// 引擎没实现 GalleryUnlocker（旧品牌）时按"全部解锁"处理，
		// 保持鉴赏界面可用而不是整片变灰。
		unlocker, hasUnlock := e.(core.GalleryUnlocker)
		w := wire.NewWriter()
		w.List(86, func(sub *wire.Writer) {
			for i := range groups {
				sub.List(0, func(group *wire.Writer) {
					group.Str(20, groups[i].Name)
					group.List(54, func(variants *wire.Writer) {
						for _, variant := range groups[i].Variants {
							variants.List(0, func(entry *wire.Writer) {
								entry.StrList(56, variant)
								// 解锁判定按"变体里任意一张图解锁即可见"：
								// 差分图常常是同一张 CG 的不同状态，玩家看过其中一版
								// 就说明这一幕已经解锁，全锁着会让鉴赏目录大半是空的。
								visible := true
								if hasUnlock {
									visible = false
									for _, name := range variant {
										if unlocker.CgUnlockedByName(name) {
											visible = true
											break
										}
									}
								}
								entry.Bool(87, visible)
							})
						}
					})
				})
			}
		})
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpCheckpoint:
		if checkpoint, ok := e.(core.Checkpointer); ok {
			if err := checkpoint.Checkpoint(); err != nil {
				return respondError(seq, wire.StatusError, err.Error())
			}
		}
		return wire.BuildResponse(wire.StatusOK, seq, nil)
	case wire.OpSetOption:
		setter, ok := e.(core.OptionSetter)
		if !ok {
			return wire.BuildResponse(wire.StatusOK, seq, nil)
		}
		setter.SetOption(r.U32(57), r.Bool(7))
		w := wire.NewWriter()
		w.Bool(1, true)
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpKey:
		receiver, ok := e.(core.KeyReceiver)
		if !ok {
			return wire.BuildResponse(wire.StatusOK, seq, nil)
		}
		step, err := receiver.PressKey(r.U32(58))
		if err != nil {
			return respondError(seq, wire.StatusError, err.Error())
		}
		w := wire.NewWriter()
		w.U32(10, uint32(step))
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpPanelCommand:
		w := wire.NewWriter()
		w.Bool(1, true)
		step := core.StepContinue
		switch r.U32(57) {
		case 1: // 打开引擎自绘历史（classic 有 OpenBacklog 方法，其余子引擎忽略）
			if b, ok := e.(interface{ OpenBacklog() }); ok {
				b.OpenBacklog()
			}
		case 2: // 关闭当前非模态面板
			if c, ok := e.(interface{ ClosePanel() (core.Step, error) }); ok {
				st, err := c.ClosePanel()
				if err != nil {
					return respondError(seq, wire.StatusError, err.Error())
				}
				step = st
			}
		case 3: // 系统返回键分层导航：consumed=false 表示可交给宿主确认退出
			if b, ok := e.(interface{ HandleBack() (bool, core.Step, error) }); ok {
				consumed, st, err := b.HandleBack()
				if err != nil {
					return respondError(seq, wire.StatusError, err.Error())
				}
				w.Bool(1, consumed)
				step = st
			}
		}
		w.U32(10, uint32(step))
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpWheel:
		receiver, ok := e.(core.WheelReceiver)
		if !ok {
			return wire.BuildResponse(wire.StatusOK, seq, nil)
		}
		step, err := receiver.Wheel(r.I32(59))
		if err != nil {
			return respondError(seq, wire.StatusError, err.Error())
		}
		w := wire.NewWriter()
		w.U32(10, uint32(step))
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpTitleMenu:
		exposer, ok := e.(core.TitleMenuExposer)
		if !ok {
			return wire.BuildResponse(wire.StatusOK, seq, nil)
		}
		// 编码成"一个 f60 列表，内含若干 f0 子列表"，与 CgCatalog（op 33）一致。
		//
		// 不能把每个菜单项各写一个 f60：Reader 用 map 按 id 存字段，
		// 同 id 的后写会覆盖先写，最终只剩最后一项（实测解码结果是 0 项——
		// 因为保留下来的那个 f60 里装的是 Str/I32 而不是子列表）。
		// 后果是宿主拿不到菜单，标题层的点击分派整层失效。
		w := wire.NewWriter()
		w.List(60, func(outer *wire.Writer) {
			for _, item := range exposer.TitleMenu() {
				outer.List(0, func(entry *wire.Writer) {
					entry.Str(61, item.Key)
					entry.Str(62, item.Label)
					entry.I32(63, item.X)
					entry.I32(64, item.Y)
					entry.U32(65, item.Width)
					entry.U32(66, item.Height)
					entry.Bool(67, item.Enabled)
				})
			}
		})
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpTitleSelect:
		exposer, ok := e.(core.TitleMenuExposer)
		if !ok {
			return wire.BuildResponse(wire.StatusOK, seq, nil)
		}
		step, err := exposer.SelectTitleItem(r.Str(61))
		if err != nil {
			return respondError(seq, wire.StatusError, err.Error())
		}
		w := wire.NewWriter()
		w.U32(10, uint32(step))
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpMovie:
		exposer, ok := e.(core.MovieExposer)
		if !ok {
			return wire.BuildResponse(wire.StatusOK, seq, nil)
		}
		w := wire.NewWriter()
		w.Str(68, exposer.CurrentMovie())
		w.U32(69, uint32(exposer.MovieSerial()))
		// f117 = 影片音轨增益（0..1）。只有实现 MovieGainExposer 的品牌才写；
		// 宿主未读到该字段时按 1.0（满音量）——原引擎 `MOVIE[VOLUME]` 缺省
		// 就是 256，与 1.0 等价。
		if gain, ok := e.(core.MovieGainExposer); ok && gain != nil {
			w.F64(117, gain.MovieAudioGain())
		}
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpPromptDialog:
		w := wire.NewWriter()
		if exposer, ok := e.(core.PromptDialogExposer); ok {
			dialog := exposer.PromptDialog()
			w.Bool(1, dialog.Active)
			w.Bool(2, dialog.YesNo)
			if dialog.Serial != 0 {
				w.U32(3, dialog.Serial)
			}
			w.Str(93, dialog.Title)
			w.Str(94, dialog.Prompt)
			w.Str(95, dialog.Edit)
			w.U32(96, uint32(len(dialog.Buttons)))
			w.List(97, func(sub *wire.Writer) {
				for i := range dialog.Buttons {
					sub.List(0, func(item *wire.Writer) {
						item.Str(98, dialog.Buttons[i].ID)
						if label := dialog.Buttons[i].Label; label != "" {
							item.Str(102, label)
						}
						if dialog.Buttons[i].Code != 0 {
							item.U32(3, dialog.Buttons[i].Code)
						}
						item.I32(13, dialog.Buttons[i].X)
						item.I32(14, dialog.Buttons[i].Y)
						item.I32(99, dialog.Buttons[i].W)
						item.I32(100, dialog.Buttons[i].H)
					})
				}
			})
			w.Str(101, dialog.Title)
			w.U32(132, uint32(max(dialog.MaxLength, 0)))
			w.U32(133, uint32(max(dialog.DefaultButton, 0)))
			w.U32(134, uint32(max(dialog.Icon, 0)))
		} else {
			w.Bool(1, false)
		}
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpPromptText:
		if setter, ok := e.(core.PromptTextSetter); ok {
			setter.SetPromptText(r.Str(1))
		}
		w := wire.NewWriter()
		w.Bool(1, true)
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpMoviePixels:
		w := wire.NewWriter()
		if reporter, ok := e.(core.PlaybackSurfaceMovieReporter); ok {
			width, height := int(r.U32(2)), int(r.U32(3))
			address, size := r.U64(15), int(r.U32(16))
			if width > 0 && height > 0 && width <= 4096 && height <= 4096 &&
				size == width*height*4 && address != 0 {
				pixels := unsafe.Slice((*byte)(unsafe.Add(unsafe.Pointer(nil), address)), size)
				w.Bool(1, reporter.SubmitMoviePixels(r.U32(69), r.U32(131), r.U32(11), width, height, pixels))
			}
		}
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	case wire.OpMovieDone:
		if movies, ok := e.(core.PlaybackMovieReporter); ok && r.U32(69) != 0 {
			step, err := movies.FinishPlaybackMovie(r.U32(69))
			if err != nil {
				return respondError(seq, wire.StatusError, err.Error())
			}
			w := wire.NewWriter()
			w.U32(10, uint32(step))
			return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
		}
		// 宿主播完影片后回调。清状态与"接下来往哪走"都由引擎一次做完
		// （FinishMovie 内部幂等地清掉影片状态），宿主不需要知道有两种结局。
		var step core.Step
		if finisher, ok := e.(core.MovieFinisher); ok {
			var err error
			step, err = finisher.FinishMovie()
			if err != nil {
				return respondError(seq, wire.StatusError, err.Error())
			}
		} else {
			var err error
			step, err = e.Advance()
			if err != nil {
				return respondError(seq, wire.StatusError, err.Error())
			}
		}
		w := wire.NewWriter()
		w.U32(10, uint32(step))
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	default:
		return wire.BuildResponse(wire.StatusBadRequest, seq, nil)
	}
}

// opFrame 是"一次 RPC 取齐"：step + text + state + audio 事件列表合成一个响应。
// 宿主每次 _sync 原本要 text/state/audio 等 4~6 个 RPC，每个都要一次 isolate 往返 +
// handle.mu；合并后只剩一次。字段号全部复用旧 op 的字段号（step=f10，text=f30/f31/f32，
// state=f35..f79，audio 列表=f26），所以 Dart 侧用同一套读法，旧 op 也照旧保留。
// 这里刻意不返回 Choices/SelectItems/Map*：只有特定 step 才需要，宿主仍按 step 条件调旧 op。
// 注意 Audio() 是 drain 语义（取走即清空），一次响应里的 audio 列表从某个时刻起是完整的；
// 与 OpAudio 的另一个 drain 点谁先取到都不会丢事件，两边都把事件交给宿主同一个播放队列。
func opFrame(e core.Engine, seq uint32) []byte {
	// 没有实现 StepReporter 的品牌（bishop/emon）写 StepContinue：它们没有"当前步"这个
	// 无副作用读法，宿主那侧仍以 advance/pointer 的返回值为准。
	step := core.StepContinue
	if reporter, ok := e.(core.StepReporter); ok {
		step = reporter.CurrentStep()
	}
	w := wire.NewWriter()
	writeFrameSnapshot(w, e, step)
	return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
}

func writeFrameSnapshot(w *wire.Writer, e core.Engine, step core.Step) {
	w.U32(10, uint32(step))
	writeTextField(w, e.Text())
	writeStateFields(w, e.State())
	writeAudioList(w, e.Audio())
	writePlaybackMovies(w, e)
	writeTextRuns(w, e)
}

func opRasterTick(e core.Engine, raster core.RasterFrameComposer, seq uint32, r *wire.Reader, step core.Step) []byte {
	w := wire.NewWriter()
	dirty := true
	if size := r.U32(16); size != 0 {
		info := e.Info()
		dst := unsafe.Add(unsafe.Pointer(nil), r.U64(15))
		w.U32(115, uint32(info.Width))
		w.U32(116, uint32(info.Height))
		if int(r.U32(113)) == info.Width && int(r.U32(114)) == info.Height {
			var err error
			dirty, err = raster.ComposeFrame(dst, int(size))
			if err != nil {
				return respondError(seq, wire.StatusError, err.Error())
			}
		}
	}
	w.Bool(17, dirty)
	writeFrameSnapshot(w, e, step)
	return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
}

// writeTextRuns 编码引擎在最近一次 Compose 中收集的文字。
//
// 字段号 104 起是新增段：105 正文、13/14 基线坐标、106 字号、107 颜色、
// 108 描边色、109 阴影偏移、110 对齐、111 可用宽度、112 粗体。没有实现
// TextRunReporter 的引擎（或还没合成过帧）不写这个字段，宿主自然拿到空列表。
func writeTextRuns(w *wire.Writer, e core.Engine) {
	reporter, ok := e.(core.TextRunReporter)
	if !ok || reporter == nil {
		return
	}
	writeTextRunsFrom(w, reporter.TextRuns())
}

// writeTextRunsFrom encodes a detached run list; split out so the wire contract
// can be tested without constructing a full core.Engine.
func writeTextRunsFrom(w *wire.Writer, runs []core.TextRun) {
	w.List(104, func(sub *wire.Writer) {
		for i := range runs {
			sub.List(0, func(item *wire.Writer) {
				item.Str(105, runs[i].Text)
				item.I32(13, runs[i].X)
				item.I32(14, runs[i].Y)
				item.I32(106, runs[i].Size)
				item.U32(107, runs[i].Color)
				item.U32(108, runs[i].Outline)
				// These are additive YU-RIS fields; existing clients may ignore them.
				if runs[i].HasColor2 {
					item.U32(123, runs[i].Color2)
					item.Bool(124, true)
				}
				if runs[i].Gradation != 0 {
					item.U32(125, runs[i].Gradation)
				}
				if runs[i].StrokeWidth > 0 {
					item.U32(126, runs[i].StrokeColor)
					item.I32(127, runs[i].StrokeWidth)
				}
				if runs[i].ShadowX != 0 || runs[i].ShadowY != 0 || runs[i].ShadowColor != 0 {
					item.I32(128, runs[i].ShadowX)
					item.I32(129, runs[i].ShadowY)
					item.U32(130, runs[i].ShadowColor)
				}
				item.I32(109, runs[i].Shadow)
				item.U32(110, runs[i].Align)

				item.I32(111, runs[i].Width)
				if runs[i].ClipWidth > 0 {
					item.I32(167, runs[i].ClipWidth)
				}
				if mask := runs[i].RevealMask; mask != nil && len(mask.Bands) != 0 {
					item.List(168, func(list *wire.Writer) {
						for _, band := range mask.Bands {
							list.List(0, func(entry *wire.Writer) {
								entry.I32(1, band.Left)
								entry.I32(2, band.Right)
								entry.U32(3, uint32(band.Opacity))
							})
						}
					})
				}
				item.Bool(112, runs[i].Bold)
				if runs[i].FontFamily != "" {
					item.Str(145, runs[i].FontFamily)
				}
				// 118..122：外字图像（见 core.TextRun 的 ImageAsset 注释）。
				// 只有真的时外字才写，普通文字保持空串 —— 宿主按串空判型。
				if runs[i].ImageAsset != "" {
					item.Str(118, runs[i].ImageAsset)
					item.I32(119, runs[i].ImageWidth)
					item.I32(120, runs[i].ImageHeight)
					item.U32(121, runs[i].ImageTint)
					item.Bool(122, runs[i].ImageHasTint)
				}
				// 146..148：旋转/透明/竖排（Siglus 文字对象）。只在非默认时
				// 写出，稳态帧仍保持紧凑；旧宿主忽略未知字段。
				if runs[i].Rotation != 0 {
					item.F64(146, runs[i].Rotation)
				}
				if runs[i].HasAlpha {
					item.F64(147, float64(runs[i].Alpha))
				}
				if runs[i].Vertical {
					item.Bool(148, true)
				}
				// 149..153: composite sorter and WIPE band (Siglus ordered text).
				// Absent values read as zero / "no wipe", so old hosts stay intact.
				if runs[i].Order != 0 {
					item.I32(149, runs[i].Order)
				}
				if runs[i].Layer != 0 {
					item.I32(150, runs[i].Layer)
				}
				if runs[i].WipeOrder != 0 {
					item.I32(151, runs[i].WipeOrder)
				}
				if runs[i].WipeLayer != 0 {
					item.I32(152, runs[i].WipeLayer)
				}
				if runs[i].WipePartition != 0 {
					item.I32(153, runs[i].WipePartition)
				}
				if runs[i].WipeOld {
					item.Bool(154, true)
				}
				// 155/156: DFS ordinal and "before the op at that ordinal"
				// (Siglus exact text/sprite interleaving).
				if runs[i].Seq != 0 {
					item.I32(155, runs[i].Seq)
				}
				if runs[i].SeqBefore {
					item.Bool(156, true)
				}
			})
		}
	})
}

// bgraComposer 由"Compose 直接往 dst 写 BGRA"的品牌实现（见
// Session.ComposeWritesBGRA）。opCompose 的 dst 是宿主（Dart）交给本 op 独占的缓冲：
// 只有 Compose 里的 scene.Clear 与 drawLayer 往里写，缓冲的读者是宿主，读到的字节序
// 必须始终是 BGRA。所以声明了 BGRA 的品牌要跳过下面那趟换位遍历，否则颜色会被换回去。
type bgraComposer interface {
	ComposeWritesBGRA() bool
}

func composesBGRA(e core.Engine) bool {
	b, ok := e.(bgraComposer)
	return ok && b != nil && b.ComposeWritesBGRA()
}

// opCompose 是 OpCompose 的实际执行体，被 dispatchCompose 的两条路径（并发 / 持 mu）
// 共用，字段与错误路径与旧实现完全一致。
func opCompose(h *handle, seq uint32, r *wire.Reader) []byte {
	e := h.engine
	p := r.U64(15)
	n := r.U32(16)
	dst := unsafe.Add(unsafe.Pointer(nil), p)
	dirty, err := e.Compose(dst, int(n))
	if err != nil {
		return respondError(seq, wire.StatusError, err.Error())
	}
	// dirty=false 时 session 的 Compose 早退且完全不写 dst，此时再全量扫一遍
	// 做 RGBA→BGRA 交换纯属浪费：这正是每帧 3.7MB 无用内存流量的来源之一。
	// 写 BGRA 的品牌同样跳过：它写出来的就是宿主读的字节序。
	if dirty && !composesBGRA(e) {
		info := e.Info()
		if dst != nil && info.Width > 0 && info.Height > 0 {
			limit := info.Width * info.Height * 4
			if limit <= int(n) {
				swapRB(unsafe.Slice((*byte)(dst), limit))
			}
		}
	}
	// dirty 只说明位图已写入。文字独立返回，宿主可以只重绘文字，
	// 不必回拷或解码这次没有写入的那块像素缓冲。
	w := wire.NewWriter()
	w.Bool(17, dirty)
	writeTextRuns(w, e)
	return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
}

// writeTextField / writeStateFields / writeAudioList 是 OpText/OpState/OpAudio 与
// OpFrame 共用的字段编码，保证两条路径的字段号不会各自漂移。
func writeTextField(w *wire.Writer, t core.TextState) {
	w.Str(30, t.Speaker)
	w.Str(31, t.Text)
	w.U32(32, t.Awaiting)
}

func writeStateFields(w *wire.Writer, st core.State) {
	w.Str(35, st.Bgm)
	w.U32(36, st.PC)
	w.U32(37, st.Scene)
	w.Bool(38, st.Animating)
	w.U32(45, st.WaitMs)
	w.Bool(46, st.MessageWindowVisible)
	w.Bool(82, st.EngineMessageWindow)
	w.Bool(47, st.AwaitingName)
	w.Bool(92, st.PromptIsYesNo)
	w.Bool(103, st.EnginePrompt)
	w.U32(132, st.PromptMaxLength)
	w.Bool(48, st.BackLogActive)
	w.Bool(49, st.ReplayActive)
	w.U32(60, st.InstructionStart)
	w.Str(79, st.NamePrompt)
	// 宿主动作：引擎打开不了 Flutter 的设置页，也关不掉播放页，只能把请求放进
	// 状态快照里。Serial 让宿主能区分"新请求"和"每帧都在读到的同一个请求"。
	w.Str(80, st.HostRequest)
	w.U32(81, st.HostRequestSerial)
	// 88..91 是给宿主的自动推进/跳过策略：未读标记与设置必须一起到达，
	// 否则「跳过遇到未读停下」会在设置读取前后出现一帧误判。
	// 83..87 已被选择肢样式/鉴赏解锁占用，不能复用。
	w.Bool(88, st.MessageUnread)
	w.Bool(89, st.CeaseSkip)
	w.Bool(90, st.SkipUnread)
	w.U32(91, uint32(st.AutoWait))
	w.U32(165, st.PlaybackModes)
}

func writeAudioList(w *wire.Writer, audio []core.AudioEvent) {
	w.List(26, func(sub *wire.Writer) {
		for i := range audio {
			sub.List(0, func(item *wire.Writer) {
				item.U32(27, audio[i].Kind)
				item.Str(1, audio[i].Path)
				item.F64(28, audio[i].Volume)
				item.Bool(29, audio[i].Loop)
				item.U32(3, audio[i].Channel)
				item.U32(69, audio[i].Group)
				item.StrList(70, audio[i].Names)
				item.U32(71, audio[i].Frames)
				if audio[i].Paused {
					item.Bool(wire.FieldAudioPaused, true)
				}
				if audio[i].Serial != 0 {
					item.U32(wire.FieldAudioSerial, audio[i].Serial)
				}
				if audio[i].StartMS != 0 {
					item.U32(131, audio[i].StartMS)
				}
				// 150..153：循环区间/淡入/倍速（加法字段，旧宿主忽略）。
				if audio[i].HasLoopRegion {
					item.U32(wire.FieldAudioLoopStartMS, audio[i].LoopStartMS)
					item.U32(wire.FieldAudioLoopEndMS, audio[i].LoopEndMS)
				}
				if audio[i].FadeInMS != 0 {
					item.U32(wire.FieldAudioFadeInMS, audio[i].FadeInMS)
				}
				if audio[i].Rate != 0 && audio[i].Rate != 1 {
					item.F64(wire.FieldAudioRate, audio[i].Rate)
				}
			})
		}
	})
}

func frameResponse(seq uint32, frame core.Frame, ok bool) []byte {
	w := wire.NewWriter()
	if !ok || frame.Width <= 0 || frame.Height <= 0 || len(frame.Pixels) == 0 {
		w.U32(2, 0)
		w.U32(3, 0)
		return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
	}
	pixels := append([]byte(nil), frame.Pixels...)
	swapRB(pixels)
	w.U32(2, uint32(frame.Width))
	w.U32(3, uint32(frame.Height))
	w.Raw(5, pixels)
	return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
}

func swapRB(b []byte) {
	for i := 0; i+3 < len(b); i += 4 {
		b[i], b[i+2] = b[i+2], b[i]
	}
}

func opOpen(h *handle, seq uint32, r *wire.Reader) []byte {
	dir := r.Str(1)
	id := r.Str(44)
	extraDirs := r.StrList(7)
	cacheDir := r.Str(10)
	// 光盘镜像在宿主的游戏库里只是一个路径：真正进入游戏时才流式解包。
	// 解包后所有盘合并到同一个目录，Bishop 的 Graphics2.Inx/Graphics2.Snn
	// 分离在不同光盘时也能重新配对。
	if mounted, ok, err := maybeMountDisc(dir, cacheDir); err != nil {
		return respondError(seq, wire.StatusError, err.Error())
	} else if ok {
		core.Logf("engine: disc image '%s' mounted at '%s'", dir, mounted)
		dir = mounted
		// 多光盘安装的资源可能落在不同子目录，统一交给引擎作为额外资源根。
		if data, ok := library.FindDataDirectory(dir); ok {
			for _, extra := range library.CompanionDataDirs(dir, data) {
				if !containsFold(extraDirs, extra) && !strings.EqualFold(extra, dir) {
					extraDirs = append(extraDirs, extra)
				}
			}
		}
	}
	var selected core.Brand
	if id != "" {
		b, ok := core.Find(id)
		if !ok {
			core.Logf("engine: unknown brand %q for dir %s", id, dir)
			return respondError(seq, wire.StatusError, "engine: unknown brand: "+id)
		}
		selected = b
	} else {
		b, ok := core.Detect(dir)
		if !ok {
			core.Logf("engine: no brand matches directory: %s", dir)
			return respondError(seq, wire.StatusNotFound, "engine: no brand matches directory: "+dir)
		}
		selected = b
		id = b.ID()
	}
	// Auto-detection and explicit opens must agree on the log location.
	// Wait for brand selection before creating any host cache directories.
	if cacheDir != "" {
		logDir := cacheDir
		if data, ok := library.FindDataDirectory(dir); ok {
			logDir = core.GameCacheDir(cacheDir, data)
		}
		if logDir != "" {
			installLogger(filepath.Join(logDir, "engine.log"))
		} else {
			installLogger("")
		}
	}
	var e core.Engine
	if factory, ok := selected.(core.DirectoryEngineFactory); ok {
		e = factory.NewForDirectory(dir)
	} else {
		e = selected.New()
	}
	h.engine = e
	var (
		info core.Info
		err  error
	)
	if launch, ok := e.(core.YurisLaunchOpener); ok {
		info, err = launch.OpenWithYurisOptions(dir, extraDirs, cacheDir, core.YurisLaunchOptions{
			Patch:             r.Str(wire.FieldYurisPatch),
			DefaultFontFamily: r.Str(wire.FieldYurisFontFamily),
			InitialFPS:        r.U32(wire.FieldYurisInitialFPS),
		})
	} else if extras, ok := e.(core.OpenerExtras); ok {
		info, err = extras.OpenExtras(dir, extraDirs, cacheDir)
	} else {
		info, err = e.Open(dir)
	}
	if err != nil {
		core.Logf("engine: open failed brand=%q dir=%s err=%v", id, dir, err)
		return respondError(seq, wire.StatusError, err.Error())
	}
	core.Logf("engine: opened brand=%q title=%q %dx%d version=%q", id, info.Title, info.Width, info.Height, info.Version)
	// 不在首帧的同步路径上强制全量 GC；原生引擎已有进程级内存预算。
	w := wire.NewWriter()
	w.Bool(1, true)
	w.U32(2, uint32(info.Width))
	w.U32(3, uint32(info.Height))
	w.Str(4, info.Title)
	w.Str(5, info.Version)
	w.Str(44, id)
	// 子引擎变体（如 "kaguya-classic"）放进 OpOpen 空闲字段 f8：
	// brandId 同为 "kaguya" 时宿主仍需区分 classic / gamesys / VRM 三套子引擎，
	// 不能把 classic 的引擎自绘策略强加给带改名框的 VRM 会话。
	if v, ok := e.(interface{ EngineVariant() string }); ok {
		w.Str(8, v.EngineVariant())
	}
	if _, ok := e.(core.RasterFrameComposer); ok {
		w.Bool(wire.FieldRasterFrames, true)
	}
	if _, ok := e.(core.PlaybackFrameDriver); ok {
		w.Bool(wire.FieldPlaybackFrames, true)
	}
	return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
}

func containsFold(list []string, value string) bool {
	for _, item := range list {
		if strings.EqualFold(item, value) {
			return true
		}
	}
	return false
}

// maybeMountDisc 只在“目录里没有可直接游玩的脚本/归档”时才解包镜像。
// 用户常常同时保留镜像和已解包目录；优先用已解包内容，既能省掉几分钟的解包，
// 也允许用户随时删掉镜像。
func maybeMountDisc(dir, cacheDir string) (string, bool, error) {
	if !disc.IsContainer(dir) {
		return dir, false, nil
	}
	if library.HasPlayableData(dir) {
		return dir, false, nil
	}
	return disc.Prepare(dir, cacheDir)
}

func opScan(seq uint32, r *wire.Reader) []byte {
	entries := library.Scan(r.Str(1))
	w := wire.NewWriter()
	w.List(71, func(sub *wire.Writer) {
		for i := range entries {
			sub.List(0, func(item *wire.Writer) {
				item.Str(19, entries[i].BrandID)
				item.Str(20, entries[i].BrandName)
				item.Str(72, entries[i].Name)
				item.Str(73, entries[i].Directory)
				item.Str(74, entries[i].DataDirectory)
				item.Str(75, entries[i].CoverPath)
				item.StrList(76, entries[i].ExtraDirs)
				item.Str(77, entries[i].ScriptPath)
				item.Bool(78, entries[i].HasScript)
			})
		}
	})
	return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
}

func opBrands(seq uint32) []byte {
	brands := core.Brands()
	w := wire.NewWriter()
	w.List(18, func(sub *wire.Writer) {
		for i := range brands {
			sub.List(0, func(item *wire.Writer) {
				item.Str(19, brands[i].ID())
				item.Str(20, brands[i].Name())
			})
		}
	})
	return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
}

func opDetect(seq uint32, r *wire.Reader) []byte {
	dir := r.Str(1)
	w := wire.NewWriter()
	b, ok := core.Detect(dir)
	if ok {
		w.Str(19, b.ID())
		w.Str(20, b.Name())
	} else {
		w.Str(19, "")
		w.Str(20, "")
	}
	return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
}

func respondError(seq uint32, status uint16, msg string) []byte {
	w := wire.NewWriter()
	w.Str(42, msg)
	return wire.BuildResponse(status, seq, w.Bytes())
}

// Version 返回引擎版本串，形如 kizuna-engine/1.0.0。
func Version() string { return versionString }
