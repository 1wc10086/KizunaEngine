package session

import (
	"time"

	"kizuna/enginego/brand/yuris/rt"
	"kizuna/enginego/core"
)

type phaseTiming struct {
	count      int
	total, max time.Duration
}

func (p *phaseTiming) add(elapsed time.Duration) {
	p.count++
	p.total += elapsed
	p.max = max(p.max, elapsed)
}

func (p phaseTiming) avgUS() int64 {
	if p.count == 0 {
		return 0
	}
	return p.total.Microseconds() / int64(p.count)
}

// framePerf 在会话锁内更新。只记计数和时间，每隔一段时间汇总一行，避免
// 在每次 tick 上做日志 I/O；不含剧本、路径或按键内容。
type framePerf struct {
	nextReport         time.Time
	tick, projection   phaseTiming
	bake, raster       phaseTiming
	bakeReplay         phaseTiming
	bakeProject        phaseTiming
	bakeTextures       phaseTiming
	bakeSignature      phaseTiming
	commands           uint64
	maxTickCommands    uint64
	transitionLists    int
	reuse              rt.RenderReuseStats
	reusedLists        int
	dirtyTextures      int
	uploadBytes        int64
	rasterRetained     int
	mask, movie, blend int
	transition, dialog int
}

// addBakePhase 由 FrameComposer 的分段回调写入（与合成同在会话锁内）。
func (p *framePerf) addBakePhase(phase string, elapsed time.Duration) {
	switch phase {
	case "replay":
		p.bakeReplay.add(elapsed)
	case "project":
		p.bakeProject.add(elapsed)
	case "textures":
		p.bakeTextures.add(elapsed)
	case "signature":
		p.bakeSignature.add(elapsed)
	}
}

func (p *framePerf) recordTick(elapsed time.Duration, commands uint64) {
	if p.nextReport.IsZero() {
		core.Logf("yuris: startup first_tick_us=%d commands=%d", elapsed.Microseconds(), commands)
		p.nextReport = time.Now().Add(10 * time.Second)
	}
	p.tick.add(elapsed)
	p.commands += commands
	p.maxTickCommands = max(p.maxTickCommands, commands)
}

func (p *framePerf) addRenderReuse(stats rt.RenderReuseStats) {
	p.reuse.GroupHits += stats.GroupHits
	p.reuse.GroupMisses += stats.GroupMisses
	p.reuse.ImageHits += stats.ImageHits
	p.reuse.ImageMisses += stats.ImageMisses
	p.reuse.CopyHits += stats.CopyHits
	p.reuse.SnapshotHits += stats.SnapshotHits
	p.reuse.MergeInPlace += stats.MergeInPlace
	p.reuse.MergeClones += stats.MergeClones
	p.reuse.MergeBytesSaved += stats.MergeBytesSaved
}

func (p *framePerf) fallback(reason string) {
	switch reason {
	case "mask":
		p.mask++
	case "movie":
		p.movie++
	case "blend":
		p.blend++
	case "transition":
		p.transition++
	case "dialog":
		p.dialog++
	}
}

func (p *framePerf) report() {
	now := time.Now()
	if p.nextReport.IsZero() || now.Before(p.nextReport) {
		return
	}
	core.Logf("yuris: perf tick=%d avg_us=%d max_us=%d commands=%d tick_commands_max=%d project=%d avg_us=%d bake=%d avg_us=%d max_us=%d bake_replay_us=%d bake_project_us=%d bake_texture_us=%d bake_sig_us=%d list_reused=%d psc_lists=%d group_hits=%d group_misses=%d image_hits=%d image_misses=%d copy_hits=%d snapshot_hits=%d merge_in_place=%d merge_clones=%d merge_bytes_saved=%d tex_dirty=%d upload_bytes=%d raster=%d avg_us=%d raster_reused=%d fallback_mask=%d fallback_movie=%d fallback_blend=%d fallback_transition=%d fallback_dialog=%d",
		p.tick.count, p.tick.avgUS(), p.tick.max.Microseconds(), p.commands, p.maxTickCommands,
		p.projection.count, p.projection.avgUS(), p.bake.count, p.bake.avgUS(),
		p.bake.max.Microseconds(), p.bakeReplay.avgUS(), p.bakeProject.avgUS(),
		p.bakeTextures.avgUS(), p.bakeSignature.avgUS(),
		p.reusedLists, p.transitionLists, p.reuse.GroupHits, p.reuse.GroupMisses,
		p.reuse.ImageHits, p.reuse.ImageMisses, p.reuse.CopyHits, p.reuse.SnapshotHits,
		p.reuse.MergeInPlace, p.reuse.MergeClones, p.reuse.MergeBytesSaved,
		p.dirtyTextures, p.uploadBytes, p.raster.count, p.raster.avgUS(), p.rasterRetained,
		p.mask, p.movie, p.blend, p.transition, p.dialog)
	*p = framePerf{nextReport: now.Add(10 * time.Second)}
}
