// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"time"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/resource"
	"kizuna/enginego/core"
)

const maxGANFileBytes = 8 << 20

type ganState struct {
	data           *format.GAN
	set            int32
	beganMS        int64
	started        bool
	loop, realTime bool
	// Next-set queue + pause (Rust GanState next_anm/pause_anm): when the
	// current set ends without looping and a next set is queued, playback
	// continues in the next set with the overshoot carried over. Paused
	// playback freezes elapsed at pausedAt. frame() resolves the queued
	// transition purely (TickGAN materializes it into these fields).
	paused   bool
	pausedAt int64
	nextSet  int32
	hasNext  bool
	nextLoop bool
	nextReal bool
}

type ganClocks struct {
	last       time.Time
	game, real int64

	// Reloadable immutable tables are shared across objects. A bounded cache
	// keeps large menus that instantiate many children from repeatedly parsing
	// the same file, while active objects retain a table after eviction.
	files map[string]*format.GAN
	order []string
}

func (g *ganState) frame(clock *ganClocks) *format.GANFrame {
	if g.data == nil || g.set < 0 || int(g.set) >= len(g.data.Sets) {
		return nil
	}
	set := &g.data.Sets[g.set]
	if len(set.Frames) == 0 {
		return nil
	}
	if !g.started || set.Duration <= 0 {
		return &set.Frames[0]
	}
	now := clock.read(g.realTime)
	if g.paused {
		now = g.pausedAt // frozen elapsed while paused
	}
	elapsed := max(0, now-g.beganMS)
	loop := g.loop
	// Pure queued-next resolution: a non-looping set that has ended hands
	// its overshoot to the queued set (Rust update_time recursion), even
	// before TickGAN materializes the transition.
	if g.hasNext && !loop && elapsed >= set.Duration && set.Duration > 0 {
		if ns := g.nextSet; ns >= 0 && int(ns) < len(g.data.Sets) && len(g.data.Sets[ns].Frames) > 0 {
			elapsed -= set.Duration
			set = &g.data.Sets[ns]
			loop = g.nextLoop
		} else {
			return nil
		}
	}
	if set.Duration <= 0 {
		return &set.Frames[0]
	}
	if elapsed >= set.Duration {
		if !loop {
			return &set.Frames[len(set.Frames)-1]
		}
		elapsed %= set.Duration
	}
	for i := range set.Frames {
		frame := &set.Frames[i]
		if frame.EndMS >= elapsed {
			return frame
		}
	}
	return nil
}

// start (re)starts a set now, clearing pause and any queued next
// (Rust GanState::start_anm).
func (g *ganState) start(set int32, loop, real bool, clock *ganClocks) {
	g.set, g.loop, g.realTime = set, loop, real
	g.started, g.beganMS = true, clock.read(real)
	g.paused, g.hasNext = false, false
}

// nextAnm queues a set to play after the current one (Rust next_anm):
// queueing stops the current set from looping; queueing a second next
// immediately starts the previously queued set (non-looping).
func (g *ganState) nextAnm(set int32, loop, real bool, clock *ganClocks) {
	if !g.started {
		g.start(set, loop, real, clock)
		return
	}
	if g.hasNext {
		g.start(g.nextSet, false, g.nextReal, clock)
	} else {
		// update_time keeps a looping set's time modulo its duration. Preserve
		// that phase when changing it into a one-shot with a queued successor.
		if g.loop && g.data != nil && g.set >= 0 && int(g.set) < len(g.data.Sets) {
			if duration := g.data.Sets[g.set].Duration; duration > 0 {
				now := clock.read(g.realTime)
				if g.paused {
					now = g.pausedAt
				}
				g.beganMS = now - max(0, now-g.beganMS)%duration
			}
		}
		g.loop = false
	}
	g.hasNext, g.nextSet, g.nextLoop, g.nextReal = true, set, loop, real
}

func (g *ganState) pauseAnm(clock *ganClocks) {
	if g.started && !g.paused {
		g.paused, g.pausedAt = true, clock.read(g.realTime)
	}
}

func (g *ganState) resumeAnm(clock *ganClocks) {
	if g.paused {
		g.beganMS += clock.read(g.realTime) - g.pausedAt
		g.paused = false
	}
}

// advanceNext materializes one queued transition whose current set has
// ended, carrying the overshoot into the next set's start time (Rust
// update_time: start_anm(next) then now_time = overshoot).
func (g *ganState) advanceNext(clock *ganClocks) {
	if !g.started || !g.hasNext || g.loop || g.data == nil {
		return
	}
	if g.set < 0 || int(g.set) >= len(g.data.Sets) {
		return
	}
	dur := int64(g.data.Sets[g.set].Duration)
	if dur <= 0 {
		return
	}
	now := clock.read(g.realTime)
	if g.paused {
		now = g.pausedAt
	}
	elapsed := now - g.beganMS
	if elapsed < dur {
		return
	}
	overshoot := elapsed - dur
	g.set, g.loop, g.realTime = g.nextSet, g.nextLoop, g.nextReal
	g.hasNext = false
	g.paused = false // Rust start_anm clears pause
	g.beganMS = clock.read(g.nextReal) - overshoot
}

func (clock *ganClocks) read(real bool) int64 {
	if real {
		return clock.real
	}
	return clock.game
}

func (r *Runtime) loadGAN(o *object, name string) {
	o.ganFile, o.gan = name, ganState{}
	if name == "" {
		return
	}
	entry, err := r.ganData(name)
	if err != nil {
		core.Logf("siglus: GAN %q: %v", name, err)
		return
	}
	o.gan.data = entry
}

func (r *Runtime) ganData(name string) (*format.GAN, error) {
	rel := strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	if path.Ext(rel) == "" {
		rel += ".gan"
	}

	// Search both append locations before falling back to the base game.
	// Key the immutable data by the resolved file so an append switch can't
	// reuse a same-name animation from a different story.
	var filePath string
	for _, root := range r.store.roots {
		if filePath = resource.CaseFile(root, "gan/"+rel); filePath == "" {
			filePath = resource.CaseFile(root, rel)
		}
		if filePath != "" {
			break
		}
	}
	if filePath == "" {
		for _, dir := range [...]string{"gan", "", "dat"} {
			filePath = resource.CaseFile(r.store.gameDir, path.Join(dir, rel))
			if filePath != "" {
				break
			}
		}
	}
	if filePath == "" {
		return nil, fmt.Errorf("%s: %w", path.Base(rel), os.ErrNotExist)
	}
	g := &r.ganClock
	if cached := g.files[filePath]; cached != nil {
		return cached, nil
	}
	file, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxGANFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxGANFileBytes {
		return nil, fmt.Errorf("file exceeds GAN size limit")
	}
	entry, err := format.ParseGAN(raw)
	if err != nil {
		return nil, err
	}
	if g.files == nil {
		g.files = make(map[string]*format.GAN, 16)
	}
	if len(g.order) >= 16 {
		delete(g.files, g.order[0])
		copy(g.order, g.order[1:])
		g.order = g.order[:len(g.order)-1]
	}
	g.order = append(g.order, filePath)
	g.files[filePath] = entry
	return entry, nil
}

// ResumeGANClock restarts sampling without adding time the player spent
// outside the foreground. Animation positions remain on the engine clock.
func (r *Runtime) ResumeGANClock(now time.Time) { r.ganClock.last = now }

// TickGAN invalidates presentation only when a reachable object's visible
// frame changes. An idle title or dialogue keeps the retained C API draw list.
func (r *Runtime) TickGAN(now time.Time, stageRunning, skipping bool) {
	g := &r.ganClock
	if g.last.IsZero() {
		g.last = now
		return
	}
	delta := now.Sub(g.last).Milliseconds()
	if delta <= 0 {
		return
	}
	g.last = g.last.Add(time.Duration(delta) * time.Millisecond)
	previous := ganClocks{game: g.game, real: g.real}
	gameDelta := delta
	if skipping {
		gameDelta *= 32
	}
	if stageRunning {
		g.game += gameDelta
		g.real += delta
	}
	// 天气的游戏时间不像 GAN/世界那样受 stage 时间停止门控：Rust 的
	// sync_weather_objects 在 tick_frame 里无条件收到未门控的 game_delta_ms
	// （= 真实帧间隔，skip 时 32×）。KMMC 开场 _00effects 正是先置
	// STAGE_TIME_STOP_FLAG 再创建天气，若这里跟着 g.game 一起冻结，风雨
	// 就会停在原地。real_time_flag 的粒子仍走 delta。
	r.tickWeather(gameDelta, delta)
	changed := r.ganFrameChanged(&previous, g)
	// Materialize queued next-set transitions (overshoot carried) after
	// the change scan: frame() already resolved them purely for the
	// scan, this folds them into the stored state for snapshots. Paused
	// GANs are frozen in frame() and never report a change here.
	r.advanceGANs(g)
	if changed {
		r.revision++
	}
}

// ganFrameChanged mirrors the old TickGAN scan: any reachable started
// GAN whose visible frame differs between the previous and current
// clock readings.
func (r *Runtime) ganFrameChanged(previous, current *ganClocks) bool {
	for _, stage := range [...]int{front, next} {
		for _, o := range r.lists[stage].objects {
			if ganChanged(o, previous, current) {
				return true
			}
		}
		for _, item := range r.mwnds[stage].items {
			if item == nil || !item.open {
				continue
			}
			if ganChanged(&item.object, previous, current) {
				return true
			}
			for _, objects := range [...][]*object{item.buttonList, item.faceList, item.objectList} {
				for _, o := range objects {
					if ganChanged(o, previous, current) {
						return true
					}
				}
			}
		}
		for _, item := range r.btnsels[stage] {
			if item == nil {
				continue
			}
			for _, objects := range [...][]*object{item.objects, item.generated} {
				for _, o := range objects {
					if ganChanged(o, previous, current) {
						return true
					}
				}
			}
		}
	}
	return false
}

func (r *Runtime) advanceGANs(clock *ganClocks) {
	for _, stage := range [...]int{back, front, next} {
		for _, o := range r.lists[stage].objects {
			advanceGANObject(o, clock)
		}
		for _, item := range r.mwnds[stage].items {
			if item == nil {
				continue
			}
			advanceGANObject(&item.object, clock)
			for _, objects := range [...][]*object{item.buttonList, item.faceList, item.objectList} {
				for _, o := range objects {
					advanceGANObject(o, clock)
				}
			}
		}
		for _, item := range r.btnsels[stage] {
			if item == nil {
				continue
			}
			for _, objects := range [...][]*object{item.objects, item.generated} {
				for _, o := range objects {
					advanceGANObject(o, clock)
				}
			}
		}
	}
}

func advanceGANObject(o *object, clock *ganClocks) {
	if o == nil {
		return
	}
	o.gan.advanceNext(clock)
	for _, child := range o.children {
		advanceGANObject(child, clock)
	}
}

func ganChanged(o *object, previous, current *ganClocks) bool {
	if o == nil || o.disp == 0 {
		return false
	}
	if o.gan.started && o.gan.frame(previous) != o.gan.frame(current) {
		return true
	}
	for _, child := range o.children {
		if ganChanged(child, previous, current) {
			return true
		}
	}
	return false
}
