package engine

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"path/filepath"
	"sort"
	"unsafe"

	"kizuna/enginego/brand/minori/format"
	"kizuna/enginego/brand/minori/gallery"
	"kizuna/enginego/brand/minori/vfs"
	"kizuna/enginego/brand/minori/vm"
	"kizuna/enginego/core"
)

// Info 返回作品元数据。
func (r *Runtime) Info() core.Info {
	title := filepath.Base(r.Root)
	if title == "" || title == "." {
		title = r.Profile.ID
	}
	return core.Info{
		Width: r.Width, Height: r.Height, Title: title,
		Version: "Minori", SceneCount: len(r.Scenes()),
	}
}

// Scenes 暴露场景回想目录；呈现由宿主负责。
func (r *Runtime) Scenes() []core.Scene {
	if r.Vfs == nil {
		return nil
	}
	entries := gallery.DiscoverFlashbacks(r.Vfs.ScriptNames(), r.Vfs.EntryNames("sys"))
	out := make([]core.Scene, 0, len(entries))
	for i := range entries {
		var images []string
		if entries[i].Thumb != nil {
			images = []string{*entries[i].Thumb}
		}
		out = append(out, core.Scene{
			ID: uint32(i), Name: entries[i].Script, Title: entries[i].Label,
			Group: 0, Index: uint32(i), Images: images, Unlocked: true,
		})
	}
	return out
}

// Slots 列出宿主槽位。
func (r *Runtime) Slots() []core.Slot {
	slots := r.SlotStore.List()
	out := make([]core.Slot, 0, len(slots)+len(r.nativeSlots))
	present := make(map[uint32]bool, len(slots))
	for _, slot := range slots {
		present[slot.Index] = true
		out = append(out, core.Slot{
			Index: slot.Index, Title: slot.Header.Comment, SavedAt: slot.Header.SavedAt,
			Summary: slot.Header.Summary, Exists: slot.Exists,
		})
	}
	// 原版存档只在同一槽位没有宿主快照时出现；两者都有时以完整快照为准。
	for index, path := range r.nativeSlots {
		if present[index] {
			continue
		}
		info, ok := r.readNativeSlotInfo(path)
		if !ok {
			continue
		}
		out = append(out, core.Slot{
			Index: index, Title: info.Comment, SavedAt: info.SavedAt,
			Summary: fmt.Sprintf("%s:%d", info.Script, info.Pointer), Exists: true,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Index < out[j].Index })
	return out
}

// Text 是当前对白的语义状态。
func (r *Runtime) Text() core.TextState {
	if r.Scene == nil || r.Scene.Message == nil {
		return core.TextState{}
	}
	msg := r.Scene.Message
	awaiting := uint32(0)
	if !msg.Done() {
		awaiting = 1
	}
	return core.TextState{Speaker: derefString(msg.Speaker), Text: msg.Body, Awaiting: awaiting}
}

// Choices 返回当前脚本选项。
func (r *Runtime) Choices() []core.Choice {
	if r.routeActive { return nil }
	choices := r.choices
	if len(choices) == 0 && r.VM != nil {
		if st := r.VM.State(); st.Is(vm.RunStateAwaitSelect) {
			choices = st.Choices
		}
	}
	out := make([]core.Choice, len(choices))
	for i := range choices {
		out[i] = core.Choice{Name: choices[i].Text, Value: int32(i)}
	}
	return out
}

// State 是一次状态快照；字段号由 capi 统一编码。
func (r *Runtime) State() core.State {
	st := core.State{
		AutoWait:    int(r.Settings.MessageSpeedAutoPlay),
		CeaseSkip:   true,
		HostRequest: r.request, HostRequestSerial: r.requestSerial,
		EngineMessageWindow: r.Scene != nil && r.Scene.Message != nil && !r.messageHidden &&
			PanelTextVisible(r.Scene.PanelMode),
		BackLogActive:        r.backlogOpen,
		MessageWindowVisible: r.Scene != nil && r.Scene.Message != nil && !r.messageHidden,
	}
	if r.auto {
		st.PlaybackModes |= core.PlaybackModeAuto
	}
	if r.skip {
		st.PlaybackModes |= core.PlaybackModeSkip
	}
	if r.VM != nil {
		st.PC = r.VM.PC()
		st.InstructionStart = r.VM.PC()
	}
	if r.Scene != nil {
		if r.Scene.Message != nil {
			st.Scene = r.Scene.Message.MessageNo
			st.MessageUnread = !r.Scene.Message.IsRead
		}
		st.Animating = r.Scene.ActiveTr != nil || r.Scene.Scroll != nil ||
			r.Scene.Shake != nil || r.Scene.PanelTr != nil ||
			(r.Scene.Message != nil && !r.Scene.Message.Done())
	}
	if r.Host != nil && r.Host.Audio != nil {
		st.Bgm = r.Host.Audio.BGM()
	}
	return st
}

// TextList 是宿主回看/日志使用的历史文本。
func (r *Runtime) TextList() []core.TextUnit {
	if r.VM == nil {
		return nil
	}
	backlog := r.VM.Backlog()
	out := make([]core.TextUnit, 0, len(backlog))
	for i := range backlog {
		e := &backlog[i]
		value := e.Body
		if e.Speaker != "" {
			value = e.Speaker + "\n" + value
		}
		out = append(out, core.TextUnit{
			ID: fmt.Sprintf("%s:%d", e.Script, e.Line), File: e.Script, Text: value,
		})
	}
	return out
}

// LastError 返回最近的运行错误；舞台错误优先于旧日志。
func (r *Runtime) LastError() string {
	if r.Scene != nil && r.Scene.RuntimeError != nil && *r.Scene.RuntimeError != "" {
		return *r.Scene.RuntimeError
	}
	if r.lastErr != "" {
		return r.lastErr
	}
	if r.Vfs != nil {
		return r.Vfs.LocalizationError()
	}
	return ""
}

// assetCache 是 AssetSize 与 ReadAsset 两次 RPC 之间的短缓存。
type assetCache struct {
	path string
	data []byte
}

// AssetSize 返回宿主资产字节数。图片统一转成 PNG，原始资源保持封包内容。
func (r *Runtime) AssetSize(path string) int {
	data, ok := r.asset(path)
	if !ok {
		return 0
	}
	r.cachedAsset = assetCache{path: path, data: data}
	return len(data)
}

// ReadAsset 把资产写进宿主缓冲；缓冲不足时按原协议返回 0。
func (r *Runtime) ReadAsset(path string, dst unsafe.Pointer, n int) int {
	if dst == nil || n <= 0 {
		return 0
	}
	data, ok := r.asset(path)
	if !ok || len(data) > n {
		return 0
	}
	copy(unsafe.Slice((*byte)(dst), n), data)
	return len(data)
}

func (r *Runtime) asset(path string) ([]byte, bool) {
	if r.cachedAsset.path == path && r.cachedAsset.data != nil {
		return r.cachedAsset.data, true
	}
	if r.Vfs == nil {
		return nil, false
	}
	if img := r.Vfs.Image(path); img != nil {
		var buf bytes.Buffer
		enc := &png.Encoder{CompressionLevel: png.BestSpeed}
		// 引擎像素是直通 alpha（非预乘）；image.NRGBA 正好是这个约定，
		// 且只是对 Pix 的视图，不复制整张位图。
		rgba := &image.NRGBA{Pix: img.RGBA, Stride: img.W * 4, Rect: image.Rect(0, 0, img.W, img.H)}
		if err := enc.Encode(&buf, rgba); err != nil {
			return nil, false
		}
		return buf.Bytes(), true
	}
	for _, group := range []vfs.ResourceGroup{
		vfs.GroupScr, vfs.GroupBg, vfs.GroupSt, vfs.GroupSys,
		vfs.GroupBgm, vfs.GroupVoice, vfs.GroupSe, vfs.GroupMov,
	} {
		if data, ok := r.Vfs.ReadEntry(group.Name(), path); ok {
			return data, true
		}
	}
	return nil, false
}

// Close 落盘全局状态并释放封包。
func (r *Runtime) Close() error {
	if r.closed {
		return nil
	}
	r.snapshotProgress()
	r.closed = true
	if r.font!=nil { r.font.close() }
	configScreenDropBackup(r)
	saveLoadScreenStates.Lock()
	delete(saveLoadScreenStates.byRuntime,r)
	saveLoadScreenStates.Unlock()
	var err error
	if r.Global != nil {
		err = r.Global.Save(true)
	}
	if r.Vfs != nil {
		if closeErr := r.Vfs.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}
	return err
}

// Checkpoint 只落盘状态，不结束游戏；宿主在切后台/生命周期边界调用。
func (r *Runtime) Checkpoint() error {
	if r.Global == nil {
		return nil
	}
	r.snapshotProgress()
	r.cgDirty = false
	return r.Global.Save(true)
}

// PlaybackMenuOwnsPointer 报告菜单是否独占指针投递。
func (r *Runtime) PlaybackMenuOwnsPointer() bool {
	return r.Phase.Kind != PhaseGame || r.backlogOpen || r.messageHidden || r.gameMenuActive || r.sideMenu.Visible() || r.cornerMenu.Visible() || r.confirm!=nil || r.ask!=nil
}

// PlaybackTextPresentationPending 目前没有延迟的快显队列。
func (r *Runtime) PlaybackTextPresentationPending() bool { return false }

// PlaybackNativeCursorHidden 不隐藏平台光标（Minori 没有自己的光标图）。
func (r *Runtime) PlaybackNativeCursorHidden() bool { return false }

// CurrentMovie/MovieSerial/MovieAudioGain/FinishMovie 是旧 MovieExposer 路径。
func (r *Runtime) CurrentMovie() string {
	if !r.movieActive || r.movieSubtitle!=nil {
		return ""
	}
	return r.moviePath
}

func (r *Runtime) MovieSerial() int { return int(r.movieSerial) }

func (r *Runtime) MovieAudioGain() float64 { return 1 }

func (r *Runtime) FinishMovie() (core.Step, error) {
	return r.FinishPlaybackMovie(r.movieSerial)
}

// SetOption 接收宿主的自动/跳过/回看开关。
func (r *Runtime) SetOption(option uint32, active bool) {
	switch option {
	case 1: // skipOverlay
		r.skip = active
	case 2: // autoMode
		if r.auto!=active { r.autoTicks=0 }
		r.auto=active
	case 3: // closeBacklog
		if active {
			r.CloseBacklogScreen()
		}
	}
}

// formatArg 仅用于测试/日志的稳定文本。
func formatArg(a format.Arg) string { return a.String() }
