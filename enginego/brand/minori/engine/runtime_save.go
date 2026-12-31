package engine

import (
	"errors"
	"bytes"
	"image"
	"image/png"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/minori/save"
	"kizuna/enginego/brand/minori/gfx"
	"kizuna/enginego/brand/minori/stage"
	"kizuna/enginego/brand/minori/vfs"
	"kizuna/enginego/brand/minori/vm"
	"kizuna/enginego/core"
)

// Save 把当前 VM、舞台附加状态和循环音频写进宿主槽位。
func (r *Runtime) Save(slot uint32, title string) error {
	if r.VM == nil {
		return errors.New("minori: VM is not running")
	}
	r.snapshotProgress()
	thumb:=r.captureSaveThumbnail()
	snapshot := Snapshot{
		VM:       r.VM.Save(),
		System:   r.sceneSystem(),
		Audio:    r.audioState(),
		Progress: r.Global.Progress.Values(),
	}
	payload, err := EncodeSnapshot(snapshot)
	if err != nil {
		return err
	}
	header := save.Header{
		Comment: sanitizeTitle(title), Script: snapshot.VM.Script, PC: snapshot.VM.Line,
	}
	if header.Comment == "" && r.Scene != nil && r.Scene.Message != nil {
		header.Comment = truncateRunes(r.Scene.Message.Body, 36)
	}
	if r.Scene != nil && r.Scene.Message != nil {
		msg := r.Scene.Message
		header.Speaker = derefString(msg.Speaker)
		header.Text = truncateRunes(msg.Body, 80)
		header.Summary = fmt.Sprintf("%s:%d", snapshot.VM.Script, snapshot.VM.Line)
		if msg.MessageNo != 0 {
			header.Message = msg.MessageNo
		}
	}
	if err := r.SlotStore.Write(slot, payload, header, thumb); err != nil {
		return err
	}
	// 同时导出一份原版格式：玩家可以把文件放回原程序，汉化补丁也能读取。
	// 失败只记录，不影响宿主槽位已经写成功。
	if err := r.exportNativeSave(slot, header.Comment); err != nil {
		r.lastErr = err.Error()
	} else if err:=r.writeNativeThumbnail(r.nativeSavePath(slot),thumb);err!=nil {
		r.lastErr=err.Error()
	}
	return nil
}

// nativeSavePath 是原版存档路径。
//
// 它与 .kz 快照同目录：saveload 的原生界面只认 edenNNNN.sav + 同名 png；
// 快照用不同扩展名，所以两者可以共存而不互相覆盖。
func (r *Runtime) nativeSavePath(slot uint32) string {
	return filepath.Join(r.SaveDir, fmt.Sprintf("eden%04d.sav", slot))
}

// exportNativeSave 写原版 edenNNNN.sav。汉化覆盖存在时用 UTF-8 端口容器，
// 与原程序写回规则一致。
func (r *Runtime) exportNativeSave(slot uint32, comment string) error {
	if r.VM == nil {
		return errors.New("minori: VM is not running")
	}
	data, err := EncodeNativeSaveWithPort(r.VM, r.Scene, comment, r.Vfs.HasScriptOverrides())
	if err != nil {
		return err
	}
	path := r.nativeSavePath(slot)
	if err := core.AtomicWrite(path, data); err != nil {
		return err
	}
	r.nativeSlots[slot] = path
	return nil
}

// Load 从宿主槽位恢复并立即推进一帧。
func (r *Runtime) Load(slot uint32) (core.Step, error) {
	payload, _, exists, err := r.SlotStore.Read(slot)
	if err != nil {
		return core.StepFaulted, err
	}
	if !exists {
		if path, ok := r.nativeSlots[slot]; ok {
			return r.loadNativeSlot(slot, path)
		}
		return r.step, fmt.Errorf("minori: slot %d is empty", slot)
	}
	snapshot, err := DecodeSnapshot(payload)
	if err != nil {
		return core.StepFaulted, err
	}
	if snapshot.VM.Script == "" {
		return core.StepFaulted, errors.New("minori: snapshot has no script")
	}
	ir := r.Vfs.Script(strings.ToLower(snapshot.VM.Script))
	if ir == nil {
		return core.StepFaulted, fmt.Errorf("minori: cannot load script %q", snapshot.VM.Script)
	}
	r.VM = vm.NewVm(r.Host, strings.ToLower(snapshot.VM.Script), *ir)
	restored := snapshot.VM
	// 原版读档后从当前脚本行重新执行一次：消息节点停在 AwaitInput 时 PC
	// 还没前进，若把等待状态原样恢复，Scene.Message 永远不会重建。
	// 先置 Running 再跑一帧，既恢复对话框又能让脚本从正确位置继续。
	restored.State = vm.RunState{Tag: vm.RunStateRunning}
	r.VM.Restore(*ir, strings.ToLower(snapshot.VM.Script), restored)
	r.VM.SeedGlobals(r.Global.Seed())
	r.Scene = stage.RebuildFromSystem(snapshot.MergeSystem())
	r.Host.Scene = r.Scene
	// 先停掉当前会话的声音，再重放存档里的循环通道；否则旧 BGM 会叠在
	// 恢复的 BGM 上。
	r.Host.Audio.StopAll()
	r.Host.Audio.Restore(snapshot.Audio)
	r.closeGameMenu()
	r.sideMenu.HideNow()
	r.returnToMemories=false
	r.Phase = Phase{Kind: PhaseGame}
	r.messageHidden = false
	r.backlogOpen = false
	r.choices = nil
	r.movieActive = false
	r.step = core.StepContinue
	r.advance(0)
	return r.step, nil
}

// PreviewSlot 给宿主存档卡片提供摘要和缩略图。
func (r *Runtime) PreviewSlot(slot uint32) (core.SlotPreview, bool) {
	_, header, exists, err := r.SlotStore.Read(slot)
	if err != nil || !exists {
		return r.previewNativeSlot(slot)
	}
	preview := core.SlotPreview{
		SavedAt: header.SavedAt, Summary: header.Summary,
		Speaker: header.Speaker, Text: header.Text,
	}
	if thumb, ok := r.SlotStore.Thumbnail(slot); ok && thumb != nil {
		pixels := make([]byte, len(thumb.RGBA))
		copy(pixels, thumb.RGBA)
		preview.Thumb = core.Frame{Width: thumb.W, Height: thumb.H, Pixels: pixels}
	}
	return preview, true
}

// previewNativeSlot 读原版存档同名的 .png 缩略图；没有缩略图仍返回摘要。
func (r *Runtime) previewNativeSlot(slot uint32) (core.SlotPreview, bool) {
	path, ok := r.nativeSlots[slot]
	if !ok {
		return core.SlotPreview{}, false
	}
	info, ok := r.readNativeSlotInfo(path)
	if !ok {
		return core.SlotPreview{}, false
	}
	preview := core.SlotPreview{
		SavedAt: info.SavedAt, Summary: fmt.Sprintf("%s:%d", info.Script, info.Pointer),
	}
	thumbPath := strings.TrimSuffix(path, ".sav") + ".png"
	if data, err := os.ReadFile(thumbPath); err == nil {
		if img, err := vfs.DecodePNG(data); err == nil {
			pixels := make([]byte, len(img.RGBA))
			copy(pixels, img.RGBA)
			preview.Thumb = core.Frame{Width: img.W, Height: img.H, Pixels: pixels}
		}
	}
	return preview, true
}

// DeleteSlot 删除一个槽位；核心协议没有删除 op，留给宿主菜单以后调用。
func (r *Runtime) DeleteSlot(slot uint32) error {
	err := r.SlotStore.Delete(slot)
	native := r.nativeSavePath(slot)
	if removeErr := os.Remove(native); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) && err == nil {
		err = removeErr
	}
	_ = os.Remove(strings.TrimSuffix(native, ".sav") + ".png")
	delete(r.nativeSlots, slot)
	return err
}

// loadNativeSlot 读原版存档：它只有变量表和 backlog，读档后从当前行重新执行一次。
func (r *Runtime) loadNativeSlot(slot uint32, path string) (core.Step, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return core.StepFaulted, err
	}
	native, err := DecodeNativeSave(data)
	if err != nil {
		return core.StepFaulted, err
	}
	script := strings.ToLower(native.Script)
	ir := r.Vfs.Script(script)
	if ir == nil {
		return core.StepFaulted, fmt.Errorf("minori: cannot load script %q", native.Script)
	}
	r.VM = vm.NewVm(r.Host, script, *ir)
	r.VM.SeedGlobals(r.Global.Seed())
	r.VM.RestoreSave(native.Data)
	r.Scene = stage.RebuildFromSystem(r.VM.SystemSnapshot())
	r.Host.Scene = r.Scene
	r.Host.Audio.StopAll()
	r.Host.Audio.Restore(r.VM.SystemSnapshot())
	r.closeGameMenu()
	r.sideMenu.HideNow()
	r.returnToMemories=false
	r.Phase = Phase{Kind: PhaseGame}
	r.messageHidden = false
	r.backlogOpen = false
	r.choices = nil
	r.movieActive = false
	r.step = core.StepContinue
	r.advance(0)
	_ = slot
	return r.step, nil
}

// discoverNativeSlots 找已有的原版存档。导出目录优先；游戏目录的 save/
// 与 savedata/ 是常见安装布局，最后才看根目录，避免被无关 .sav 干扰。
func discoverNativeSlots(root, saveDir string) map[uint32]string {
	out := map[uint32]string{}
	dirs := []string{
		saveDir,
		filepath.Join(saveDir, "native"),
		filepath.Join(root, "save"),
		filepath.Join(root, "savedata"),
		root,
	}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := strings.ToLower(entry.Name())
			if len(name) != len("eden0000.sav") || !strings.HasPrefix(name, "eden") || !strings.HasSuffix(name, ".sav") {
				continue
			}
			index, err := strconv.ParseUint(name[4:8], 10, 32)
			if err != nil {
				continue
			}
			slot := uint32(index)
			if _, exists := out[slot]; !exists {
				out[slot] = filepath.Join(dir, entry.Name())
			}
		}
	}
	return out
}

// NativeSlotInfo 是原版存档的卡片元数据。
type NativeSlotInfo struct {
	Comment string
	Script  string
	Pointer uint32
	SavedAt string
}

// readNativeSlotInfo 只解析头与变量表，供 Slots() 显示。
func (r *Runtime) readNativeSlotInfo(path string) (NativeSlotInfo, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return NativeSlotInfo{}, false
	}
	native, err := DecodeNativeSave(data)
	if err != nil {
		return NativeSlotInfo{}, false
	}
	info := NativeSlotInfo{Comment: native.Header.Comment, Script: native.Script}
	for _, kv := range native.Data.Variables {
		if kv.Key == "script_Pointer" {
			if value, err := strconv.ParseUint(kv.Value, 10, 32); err == nil {
				info.Pointer = uint32(value)
			}
		}
	}
	if stat, err := os.Stat(path); err == nil {
		info.SavedAt = stat.ModTime().Format("2006/01/02 15:04")
	} else {
		info.SavedAt = time.Now().Format("2006/01/02 15:04")
	}
	return info, true
}

// sceneSystem 把舞台的复合状态写成原版 system 键。
func (r *Runtime) sceneSystem() map[string]string {
	out := map[string]string{}
	if r.Scene == nil {
		return out
	}
	for _,kv:=range nativeSceneVariables(r.Scene) { out[kv.Key]=kv.Value }
	return out
}

// audioState 记录循环音频，读档后由 AudioMixer.Restore 重放。
func (r *Runtime) audioState() map[string]string {
	out := map[string]string{}
	if r.VM==nil { return out }
	for key,value:=range r.VM.SystemSnapshot() {
		if strings.HasPrefix(key,"bgm_") || strings.HasPrefix(key,"bgm2_") || strings.HasPrefix(key,"se") && strings.HasSuffix(key,"_Filename") {
			out[key]=value
		}
	}
	return out
}

func sanitizeTitle(title string) string {
	title = strings.ReplaceAll(title, "\n", " ")
	return strings.TrimSpace(title)
}

func truncateRunes(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit])
}


// Save the story frame itself, even if the save is initiated from a modal
// slot page. Native thumbnails are also used by the original save/load UI.
func (r *Runtime) captureSaveThumbnail() *gfx.Image {
	prev:=r.Phase
	r.Phase=Phase{Kind:PhaseGame}
	r.compose()
	thumb:=r.thumbnail()
	r.Phase=prev
	return thumb
}

func (r *Runtime) writeNativeThumbnail(path string,thumb *gfx.Image) error {
	if thumb==nil || !thumb.Valid() { return nil }
	var buf bytes.Buffer
	image:=&image.NRGBA{Pix:thumb.RGBA,Stride:thumb.W*4,Rect:image.Rect(0,0,thumb.W,thumb.H)}
	if err:=png.Encode(&buf,image);err!=nil { return err }
	pngPath:=strings.TrimSuffix(path,".sav")+".png"
	if err:=core.AtomicWrite(pngPath,buf.Bytes());err!=nil { return err }
	if r.Vfs!=nil { r.Vfs.InvalidateImage(pngPath) }
	return nil
}

func (r *Runtime) quickSaveMenu() error {
	if r.VM==nil { return errors.New("minori: VM is not running") }
	n:=min(max(r.Settings.QuickSaveFileNumber,1),100)
	path:=filepath.Join(r.SaveDir,fmt.Sprintf("edenPM%04d.sav",n))
	thumb:=r.captureSaveThumbnail()
	data,err:=EncodeNativeSaveWithPort(r.VM,r.Scene,r.saveLoadScreenMessageSummary(),r.Vfs.HasScriptOverrides())
	if err!=nil { return err }
	if err=core.AtomicWrite(path,data);err!=nil { return err }
	if err=r.writeNativeThumbnail(path,thumb);err!=nil { return err }
	r.Settings.QuickSaveFileNumber=n%100+1
	r.Settings.Persist(r.Global.SettingsPath())
	r.snapshotProgress()
	return r.Global.Save(true)
}
