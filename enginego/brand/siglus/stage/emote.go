// SPDX-License-Identifier: GPL-3.0-or-later

package stage

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/resource"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/brand/yuris/emote"
	"kizuna/enginego/core"
)

type emoteObject struct {
	player           *emote.Player
	width, height    int32
	repeatX, repeatY int32
	voiceNo, mouth   int32
	clock, elapsed   int64
	timelines        [8]string
	timelineOptions  [8]int32
	spare            *picture
}

type emoteModelCache struct {
	name   string
	player *emote.Player
}

func (r *Runtime) SetEmoteWaitHook(hook func(func() bool, bool, bool)) {
	r.emoteWait = hook
}

// SetEmoteMouthHook 注册口型喂入裁决（session 按语音状态实现）。
func (r *Runtime) SetEmoteMouthHook(hook func(voiceNo, mouth int32) (float64, bool)) {
	r.emoteMouthHook = hook
}

func (r *Runtime) createEmote(o *object, args []vm.Value) {
	resetKeepChildren(o)
	var positional [6]vm.Value
	// mouth 默认 0（Rust koe_mouth_volume 默认）；旧值 100 会让未设口型的
	// 角色一直半张嘴。
	state := &emoteObject{voiceNo: -1, mouth: 0, clock: r.ganClock.game}
	index := 0
	for _, arg := range args {
		if arg.Kind == vm.VNamed {
			value, _ := arg.AsI64()
			switch arg.Name {
			case 0:
				state.repeatX = int32(value)
			case 1:
				state.repeatY = int32(value)
			}
		} else if index < len(positional) {
			positional[index] = arg
			index++
		}
	}
	file, ok := positional[2].AsStr()
	if !ok || file == "" {
		return
	}
	state.width, state.height = intArg(positional[:], 0), intArg(positional[:], 1)
	o.kind, o.file, o.emote = 12, file, state
	o.disp, o.x, o.y = intArg(positional[:], 3), intArg(positional[:], 4), intArg(positional[:], 5)
	r.loadEmote(o)
}

func (r *Runtime) loadEmote(o *object) {
	state := o.emote
	if state == nil {
		// CHANGE_FILE 可能先于 CREATE_EMOTE 到达，或存档只恢复了类型；
		// 补一个空壳，避免空指针并让后续 refresh 有状态可查。
		state = &emoteObject{voiceNo: -1, mouth: 0, clock: r.ganClock.game}
		o.emote = state
	}
	if !r.emoteKeyRead {
		r.emoteKeyRead = true
		r.initializeEmoteKey(r.store.gameDir)
	}
	// Siglus 标准角色是多源 PSB（body|head|common）：描述符用 '|' 连接，
	// 每份自带 source/资源/easing，须按 Rust from_psb_sources 合并成一份
	// 模型。旧实现整串找文件必然落空——多源角色全灭。
	descriptor := o.file
	parts := strings.Split(descriptor, "|")
	if len(parts) > 8 {
		core.Logf("siglus: E-mote model %q has too many sources", descriptor)
		return
	}
	// Cache just the last model template. A character's live poses share
	// atlases with the template without keeping every costume resident.
	if template := &r.emoteModel; template.name == descriptor && template.player != nil {
		state.player = template.player.Fork()
	} else {
		var docs []*emote.Document
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			doc, err := r.loadEmotePart(part)
			if err != nil {
				core.Logf("siglus: E-mote %q: %v", descriptor, err)
				return
			}
			docs = append(docs, doc)
		}
		if len(docs) == 0 {
			core.Logf("siglus: E-mote model %q not found", descriptor)
			return
		}
		merged, err := emote.MergeDocuments(docs[0], docs[1:]...)
		if err != nil {
			core.Logf("siglus: E-mote %q merge: %v", descriptor, err)
			return
		}
		template, err := emote.NewSiglusPlayer(merged)
		if err != nil {
			core.Logf("siglus: E-mote %q: %v", descriptor, err)
			return
		}
		r.emoteModel = emoteModelCache{name: descriptor, player: template}
		state.player = template.Fork()
	}
	// Siglus E-mote scenes use stencilType mask groups (clipped layers);
	// enable the rasterizer's stencil clip for Siglus players only. The
	// flag lives on the shared scene model (Fork shares it), so setting
	// it here covers the template and every fork. YU-RIS players keep
	// the default disabled and render exactly as before.
	state.player.SetStencilClipEnabled(true)
	// type-10 Feedback 仅在 Siglus 入口按模型启用（HasFeedbackLayers 读共享
	// model 的 warnings），YU-RIS 的 NewPlayer 路径完全不调用，默认关闭。
	if state.player.HasFeedbackLayers() {
		state.player.SetFeedbackEnabled(true)
	}
	if !state.player.SetSiglusTarget(int(state.width), int(state.height), state.repeatX, state.repeatY) {
		core.Logf("siglus: E-mote %q target dimensions %dx%d are unsupported", descriptor, state.width, state.height)
		state.player = nil
		return
	}
	r.hasEmote = true
}

func (r *Runtime) loadEmotePart(name string) (*emote.Document, error) {
	file := resource.Find(r.store.gameDir, r.store.roots, "dat", name, []string{".psb"})
	if file == "" {
		return nil, fmt.Errorf("model %q not found", name)
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const limit = 128 << 20
	info, err := f.Stat()
	if err != nil || info.Size() <= 0 || info.Size() > limit {
		return nil, fmt.Errorf("model %q has invalid size", name)
	}
	raw := make([]byte, int(info.Size()))
	if _, err := io.ReadFull(f, raw); err != nil {
		return nil, err
	}
	if r.emoteKey != nil {
		// ParseSiglusModel(owned) 会就地解密，失败后原 buffer 已损坏；配置了
		// 密钥时先留一份原始字节，失败再用头反推的 DWORD 重试（Rust
		// preload_emote_key 也会验证后回退恢复），避免一份坏 key.toml 让角色全灭。
		original := slices.Clone(raw)
		doc, err := emote.ParseSiglusModel(raw, r.emoteKey)
		if err != nil {
			if recovered, recErr := emote.ParseSiglusModel(original, nil); recErr == nil {
				return recovered, nil
			}
		}
		return doc, err
	}
	return emote.ParseSiglusModel(raw, nil)
}

func (r *Runtime) emoteCommand(o *object, op int32, overload, retForm int64, args []vm.Value) (vm.Value, bool) {
	e := o.emote
	if e == nil {
		switch op {
		case vm.ELM_OBJECT_EMOTE_CHECK_PLAYING, vm.ELM_OBJECT_EMOTE_PLAY_TIMELINE,
			vm.ELM_OBJECT_EMOTE_STOP_TIMELINE, vm.ELM_OBJECT_EMOTE_WAIT_PLAYING,
			vm.ELM_OBJECT_EMOTE_WAIT_PLAYING_KEY, vm.ELM_OBJECT_EMOTE_SKIP,
			vm.ELM_OBJECT_EMOTE_PASS, vm.ELM_OBJECT_EMOTE_KOE_CHARA_NO, vm.ELM_OBJECT_EMOTE_MOUTH_VOLUME:
			return vm.IntValue(0), true
		}
		return vm.Value{}, false
	}
	switch op {
	case vm.ELM_OBJECT_EMOTE_PLAY_TIMELINE:
		i := intArg(args, 0)
		name, ok := stringArg(args, 1)
		if ok && i >= 0 && i < 8 {
			// 切换时间线时清理 feedback 历史/衰减，避免旧姿态的残影串入新姿态。
			if e.player != nil {
				e.player.ResetFeedback()
			}
			e.removeTimeline(i)
			if e.player != nil && name != "" && !slices.Contains(e.timelines[:], name) {
				e.play(name, intArg(args, 2))
			}
			e.timelines[i], e.timelineOptions[i] = name, intArg(args, 2)
		}
	case vm.ELM_OBJECT_EMOTE_STOP_TIMELINE:
		if e.player != nil {
			e.player.ResetFeedback()
		}
		if overload == 0 && len(args) == 0 {
			clear(e.timelines[:])
			clear(e.timelineOptions[:])
			e.stopAll()
		} else if i := intArg(args, 0); i >= 0 && i < 8 {
			// 原版 emote_stop_timeline(buf) 在最后一条引用消失时走无参
			// StopTimeline 重载（Rust stage.rs 的 STOP_TIMELINE 分支），
			// 不是按名停止；PLAY_TIMELINE 换名才用按名停止。
			e.stopTimelineSlot(i)
		}
	case vm.ELM_OBJECT_EMOTE_CHECK_PLAYING:
		return vm.IntValue(boolToInt(e.playing())), true
	case vm.ELM_OBJECT_EMOTE_WAIT_PLAYING, vm.ELM_OBJECT_EMOTE_WAIT_PLAYING_KEY:
		if r.emoteWait != nil && e.playing() {
			r.emoteWait(e.playing, op == vm.ELM_OBJECT_EMOTE_WAIT_PLAYING_KEY, retForm != int64(vm.FM_VOID))
		}
	case vm.ELM_OBJECT_EMOTE_PASS:
		if e.player != nil {
			e.player.ReapplyPose()
		}
	case vm.ELM_OBJECT_EMOTE_SKIP:
		if e.player != nil {
			e.player.SkipTweens()
		}
	case vm.ELM_OBJECT_EMOTE_KOE_CHARA_NO, vm.ELM_OBJECT_EMOTE_MOUTH_VOLUME:
		field := &e.voiceNo
		if op == vm.ELM_OBJECT_EMOTE_MOUTH_VOLUME {
			field = &e.mouth
		}
		// 原版可写条件是 al_id==1（赋值左值）或带参数；否则回读当前值。
		if overload != 1 && len(args) == 0 {
			return vm.IntValue(int64(*field)), true
		}
		if len(args) > 0 {
			*field = intArg(args, 0)
		}
	default:
		return vm.Value{}, false
	}
	r.revision++
	return vm.IntValue(0), true
}

func (e *emoteObject) playing() bool {
	return e.player != nil && e.player.Playing("")
}

func (e *emoteObject) play(name string, option int32) {
	if !e.player.PlaySiglusTimeline(name, option) {
		core.Logf("siglus: E-mote timeline %q is unavailable (option %d)", name, option)
	}
}

func (e *emoteObject) removeTimeline(index int32) {
	old := e.timelines[index]
	e.timelines[index], e.timelineOptions[index] = "", 0
	if e.player != nil && old != "" && !slices.Contains(e.timelines[:], old) {
		e.player.Stop(old, true)
		e.player.Stop(old, false)
	}
}

// stopTimelineSlot 清除 STOP_TIMELINE 指定的槽位。原版在最后一条引用消失时
// 调用无参 StopTimeline 重载，效果是停掉玩家全部时间线（含并行轨），而不是
// 只停该名字；否则同名时间线仍可能被并行轨继续驱动。
func (e *emoteObject) stopTimelineSlot(index int32) {
	old := e.timelines[index]
	e.timelines[index], e.timelineOptions[index] = "", 0
	if old != "" && !slices.Contains(e.timelines[:], old) {
		e.stopAll()
	}
}

func (e *emoteObject) stopAll() {
	if e.player != nil {
		e.player.Stop("", false)
		e.player.Stop("", true)
	}
}

func (r *Runtime) syncEmoteMouth(e *emoteObject) {
	// Resolve face_talk before walking the pose. A new voice sample can
	// invalidate a static character even when the stage clock is stopped.
	value := float64(e.mouth) / 1000
	if r.emoteMouthHook != nil {
		var ok bool
		value, ok = r.emoteMouthHook(e.voiceNo, e.mouth)
		if !ok {
			return
		}
	}
	e.player.SetFaceTalk(value)
}

func (r *Runtime) refreshEmote(o *object) {
	e := o.emote
	if e == nil || e.player == nil {
		return
	}
	r.syncEmoteMouth(e)
	frame, changed := e.player.Render()
	if frame == nil || (!changed && o.picture != nil) {
		return
	}
	width, height := frame.Rect.Dx(), frame.Rect.Dy()
	old, next := o.picture, e.spare
	// A texture requested by Flutter stays immutable until the next list
	// is published. Reuse a previous buffer only when no bake can see it.
	if next == nil || r.textures[next.id] == next || len(next.Pixels) != len(frame.Pix) {
		next = &picture{G00Frame: format.G00Frame{Pixels: make([]byte, len(frame.Pix))}}
	}
	if old != nil {
		next.id, next.rev = old.id, max(old.rev, 1)+1
	} else {
		r.store.nextID++
		next.id, next.rev = r.store.nextID, 1
	}
	for i := 0; i < len(frame.Pix); i += 4 {
		next.Pixels[i], next.Pixels[i+1], next.Pixels[i+2], next.Pixels[i+3] =
			frame.Pix[i+2], frame.Pix[i+1], frame.Pix[i], frame.Pix[i+3]
	}
	next.Width, next.Height = width, height
	next.OriginalWidth, next.OriginalHeight = width, height
	// The native sprite has an explicit size and no texture anchor. Its
	// model offset was already applied when rendering into the target.
	next.CenterX, next.CenterY = 0, 0
	e.spare, o.picture = old, next
}

func (r *Runtime) TickEmote() {
	if !r.hasEmote {
		return
	}
	for _, stage := range [...]int{front, next, back} {
		for _, o := range r.lists[stage].objects {
			r.tickEmoteObject(o)
		}
		for _, m := range r.mwnds[stage].items {
			if m == nil {
				continue
			}
			r.tickEmoteObject(&m.object)
			for _, o := range m.buttonList {
				r.tickEmoteObject(o)
			}
			for _, o := range m.faceList {
				r.tickEmoteObject(o)
			}
			for _, o := range m.objectList {
				r.tickEmoteObject(o)
			}
		}
		for _, item := range r.btnsels[stage] {
			if item == nil {
				continue
			}
			for _, o := range item.objects {
				r.tickEmoteObject(o)
			}
			for _, o := range item.generated {
				r.tickEmoteObject(o)
			}
		}
	}
}

func (r *Runtime) tickEmoteObject(o *object) {
	if o == nil {
		return
	}
	if e := o.emote; e != nil && e.player != nil {
		clock := r.ganClock.game
		if delta := clock - e.clock; delta > 0 {
			e.clock, e.elapsed = clock, e.elapsed+delta
			e.player.Advance(float64(delta) * 60 / 1000)
		}
		r.syncEmoteMouth(e)
		if e.player.Dirty() && o.disp != 0 {
			r.revision++
		}
	}
	for _, child := range o.children {
		r.tickEmoteObject(child)
	}
}

func (r *Runtime) initializeEmoteKey(dir string) {
	if config, err := format.LoadKeyTomlFromDir(dir); err == nil && config != nil && config.HasEmoteKey {
		r.emoteKey = &config.EmoteKey
	}
}

func (e *emoteObject) clone() *emoteObject {
	if e == nil {
		return nil
	}
	out := *e
	out.spare = nil
	if out.player != nil {
		out.player = out.player.Fork()
	}
	return &out
}
