package session

import (
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
)

func (s *Session) clockNow() time.Time {
	if s.clock != nil {
		return s.clock()
	}
	return time.Now()
}

func tickTime(ticks int64) time.Duration {
	return time.Duration(ticks) * time.Second / 60
}

// 以绝对起点计算 60 Hz 时钟。起播时间向上取整到纳秒；整除时
// 不再多等 1 ns，否则恰好采到 50 ms 的一帧会延迟至下次刷新。
func animationDeadline(ticks int64) time.Duration {
	return time.Duration(ticks/60)*time.Second + time.Duration((ticks%60*int64(time.Second)+59)/60)
}

func animationTicks(elapsed time.Duration) int64 {
	if elapsed<=0 { return 0 }
	return int64(elapsed/time.Second)*60 + int64(elapsed%time.Second)*60/int64(time.Second)
}

func isAnimatedResource(name string) bool {
	ext := strings.ToLower(name)
	return strings.HasSuffix(ext, ".anm") || strings.HasSuffix(ext, ".plt")
}

func (r *resourceLoader) animated(name string) bool {
	if group := r.groups[name]; len(group) > 0 {
		name = group[0]
	}
	if entry := r.cache[name]; entry != nil {
		return entry.Value.(*cachedImage).animation != nil
	}
	return isAnimatedResource(r.vfs.ResolveLINKImage(name))
}

type sceneGraphic struct {
	item   *cachedImage
	layer  drawLayer
	still  *gfx.Surface
}

type sceneCache struct {
	prefix *gfx.Surface
	dynamic []sceneGraphic
	built bool
	capturing bool
	epoch uint64
}

// 早期版本的原生存档没有动画播放游标。解码、读盘和快进中未提交的
// 画面不应消耗首帧时长。只在真正合成时启动新轨道，连续出现的同一
// 图层保持时钟，换表情、读档和离场后再出现则从头播放。
func (cache *sceneCache) startVisibleTracks(now time.Time) {
	for i := range cache.dynamic {
		g := &cache.dynamic[i]
		if g.still == nil && g.layer.started.IsZero() {
			g.layer.started = now
		}
	}
}

func (s *Session) prepareScene() {
	cache := &s.sceneCache
	if cache.built && cache.epoch == s.patterns.epoch {
		return
	}
	if cache.prefix == nil {
		cache.prefix = gfx.New(s.frame.W, s.frame.H)
	}
	cache.prefix.Clear(0xff000000)
	var stack [8]sceneGraphic
	previous := stack[:0]
	if cache.built {
		for _, g := range cache.dynamic {
			if g.still == nil {
				previous = append(previous, g)
			}
		}
	}
	clear(cache.dynamic)
	cache.dynamic = cache.dynamic[:0]
	for _, layer := range s.patterns.visibleLayers() {
		for _, index := range s.res.refFiles(layer.ref) {
			name := s.res.fileName(index)
			if name == "" {
				continue
			}
			item := s.res.load(name)
			if item == nil {
				continue
			}
			graphic := sceneGraphic{item: item, layer: layer}
			if item.animation != nil {
				graphic.layer.started = time.Time{}
				for _, old := range previous {
					if old.item == item && old.layer.number == layer.number &&
						old.layer.ref == layer.ref && old.layer.generation == layer.generation {
						graphic.layer.started = old.layer.started
						break
					}
				}
			}
			if item.animation == nil {
				image := item.image
				surface := &gfx.Surface{W: image.Width, H: image.Height, Pix: image.Pix}
				// 镜像项与普通项共用解码缓存。只在重建场景时变换副本，
				// 避免影响后续使用同一张原图的图层。
				if s.params != nil && int(index) < len(s.params.PatternFileLists) {
					if flags := s.params.PatternFileLists[index].Flip; flags != 0 {
						surface = applyFilter(surface, 11, []int32{flags})
					}
				}
				graphic.still = applyFilter(surface, layer.filter, layer.params)
				if len(cache.dynamic) == 0 {
					graphic.drawStill(cache.prefix)
					continue
				}
			}
			cache.dynamic = append(cache.dynamic, graphic)
		}
	}
	cache.epoch, cache.built = s.patterns.epoch, true
}

func (g sceneGraphic) drawStill(dst *gfx.Surface) {
	image := g.item.image
	x, y := g.layer.x+image.OffsetX, g.layer.y+image.OffsetY
	if g.item.opaque {
		dst.Blit(g.still, x, y)
	} else {
		dst.Blend(g.still, x, y, 256)
	}
}

func (s *Session) drawPatterns(dst *gfx.Surface, now time.Time) {
	s.prepareScene()
	visible := !s.sceneCache.capturing && dst == s.frame
	if !visible {
		// 离屏预览与缩略图捕获不能写入可见帧的下一次唤醒期限。
		due := s.animationDue
		defer func() { s.animationDue = due }()
	}
	if visible {
		// 首次解码可能跨过数个 tick，合成前的等待时间不属于首帧；
		// 统一使用本帧 Compose 的同一个 now，不二次采样墙钟。
		s.sceneCache.startVisibleTracks(now)
	}
	// 动画前面的背景和静态立绘已经合成。保留动画上方图层的原始顺序，
	// 例如眼睛动画上面的腮红和前景，不能提前画到背景里。
	copy(dst.Pix, s.sceneCache.prefix.Pix)
	for _, graphic := range s.sceneCache.dynamic {
		if graphic.still != nil {
			graphic.drawStill(dst)
			continue
		}
		layer := graphic.layer
		if (s.camoUI || s.linkPreferences()) && (s.camoSettings.FreezeAnimation || s.camoSettings.FreezeChoice && s.menuPending) {
			// Keep animated layers in the composition at their first authored frame.
			graphic.item.animation.VisitFrames(0, func(image *format.Image) {
				drawAsset(dst, image, layer.x, layer.y, layer.filter, layer.params)
			})
			continue
		}
		if s.camoUI && s.vrmWipe.holdStoryAnimation && layer.started.Before(s.vrmWipe.storyVisibleAt) {
			layer.started = s.vrmWipe.storyVisibleAt
		}
		s.drawAnimated(dst, graphic.item, layer.started, now, layer.x, layer.y, layer.filter, layer.params)
	}
}

func (s *Session) drawAnimated(dst *gfx.Surface, item *cachedImage, start, now time.Time, x, y int, filter int8, params []int32) {
	if item == nil {
		return
	}
	if item.animation == nil {
		drawAsset(dst, item.image, x, y, filter, params)
		return
	}
	if start.IsZero() {
		start = now
	}
	elapsed := animationTicks(now.Sub(start))
	next := item.animation.VisitFrames(elapsed, func(image *format.Image) {
		drawAsset(dst, image, x, y, filter, params)
	})
	if next != 0 {
		s.scheduleAnimation(start.Add(animationDeadline(next)))
	}
}

func (s *Session) scheduleAnimation(next time.Time) {
	if s.animationDue.IsZero() || next.Before(s.animationDue) {
		s.animationDue = next
	}
}

func (s *Session) isAnimating() bool {
	now := s.clockNow()
	if s.vrmWipe.active || s.routeStat.active(now) ||
		s.screen == menuCamoMap || s.camoDemo.commands != nil ||
		(s.camoUI && s.screen == menuMusic && s.bgmTrack >= 0) ||
		(s.screen == menuDiet && !s.routePicker.result.start.IsZero() && now.Before(s.waitUntil)) {
		return true
	}
	// Unlike the static form picker, the spirit map animates each marker.
	// Before the first composition there is no frame deadline to consult.
	if s.screen == menuEdition && s.edition == spiritPicker && s.routePicker.program != programChooser {
		return !s.composed || s.revision != s.composedRevision || !s.animationDue.IsZero()
	}
	if s.screen == menuViewer {
		if s.composed && s.revision == s.composedRevision {
			return !s.animationDue.IsZero()
		}
		if s.params != nil && s.galleryItem >= 0 && s.galleryItem < len(s.params.CgGroups) {
			variants := s.params.CgGroups[s.galleryItem].Variants
			if s.galleryPart >= 0 && s.galleryPart < len(variants) {
				for _, name := range variants[s.galleryPart] {
					if s.res.animated(name) {
						return true
					}
				}
			}
		}
		return false
	}
	if s.patterns == nil || s.screen != menuNone {
		return false
	}
	if s.transition.active() || (!s.vrmSkip && s.awaitingText && s.vrmReveal.active(time.Now())) ||
		time.Now().Before(s.vrmWindowUntil) {
		return true
	}
	if s.composed && s.revision == s.composedRevision {
		return !s.animationDue.IsZero()
	}
	if s.showMessageFrame && s.awaitingText && !s.menuPending && s.hasTitleArt() {
		return true
	}
	for _, layer := range s.patterns.visibleLayers() {
		for _, index := range s.res.refFiles(layer.ref) {
			if s.res.animated(s.res.fileName(index)) {
				return true
			}
		}
	}
	return false
}
