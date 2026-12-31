package stage

import (
	"strings"

	"kizuna/enginego/brand/minori/gfx"
)

// LayerMovieKey 把内嵌影片文件名归一成缓存键：去掉首尾空白并转小写。
//
// 与 Rust 参考 layer_video.rs 的 layer_movie_key 一致。舞台绘制按这个键查
// 宿主解码回来的帧，引擎分配 serial 时也按这个键登记；两边必须使用同一
// 规则，否则帧永远匹配不上图层。
func LayerMovieKey(file string) string {
	return strings.ToLower(strings.TrimSpace(file))
}

// DrawLayerMovies 在舞台常驻图层之上补画内嵌影片的已解码帧。
//
// frames 是“文件键 -> 宿主解码回来的帧”，键由 LayerMovieKey 归一。
// 遍历 VisibleStands（它已按 z 稳定排序，并合并了基础立绘、命名图层与
// 活动角色），只为 Movie != nil、可见且非全透明的层绘制：
//
//   - X 以立绘中心对齐：drawX = X - 帧宽/2；
//   - Y 以画布底边对齐：drawY = canvasH + YOff - 帧高；
//   - 帧尺寸使用解码尺寸，alpha 用 stand.Alpha，混合模式固定 Normal。
//
// 没有对应帧时退回同层的静态 Resource（存在且 ImageSource 取得到时），
// 对应 Rust 参考“解码失败降级静态图”的行为。目标矩形先与画布求交，
// 源矩形同步平移，因此负坐标既不会越界也不会错位。
//
// 宿主的 surface 解码器只提供像素来源，不直接上屏：帧必须回到本层的
// 位置参与 z 序合成。如果把它当覆盖层画在最上面，就会盖住消息窗、选项
// 和前景，破坏原程序的图层顺序。
func (s *Scene) DrawLayerMovies(dst *gfx.Surface, src ImageSource, frames map[string]*gfx.Image) {
	if s == nil || dst == nil || !dst.Valid() || dst.W <= 0 || dst.H <= 0 {
		return
	}
	for _, stand := range s.VisibleStands() {
		if stand.Movie == nil || !stand.Visible || stand.Alpha == 0 {
			continue
		}
		key := LayerMovieKey(*stand.Movie)
		if key == "" {
			continue
		}
		img := frames[key]
		fallback := false
		if img == nil || !img.Valid() {
			img = nil
			if stand.Resource != "" && src != nil {
				if static, ok := src.Image(stand.Resource); ok && static != nil && static.Valid() {
					img = static
					fallback = true
				}
			}
		}
		if img == nil {
			continue
		}
		w, h := img.W, img.H
		if fallback {
			// 静态图沿用常规立绘的逻辑尺寸（PNG 可能带密度），
			// 解码帧则就是像素尺寸。
			if img.LogicalW > 0 && img.LogicalH > 0 {
				w = int(img.LogicalW)
				h = int(img.LogicalH)
			}
		}
		if w <= 0 || h <= 0 {
			continue
		}
		drawX := int(stand.X) - w/2
		drawY := dst.H + int(stand.YOff) - h
		rect := gfx.Rect{X: drawX, Y: drawY, W: w, H: h}.Intersect(dst.Rect())
		if rect.Empty() {
			continue
		}
		opt := &gfx.BlitOptions{Blend: gfx.BlendNormal}
		if stand.Alpha < 255 {
			// gfx 约定 Alpha 0/255 都表示不透明，半透明必须落在 1..254。
			opt.Alpha = stand.Alpha
		}
		dst.Blit(img,
			gfx.Rect{X: rect.X - drawX, Y: rect.Y - drawY, W: rect.W, H: rect.H},
			rect.X, rect.Y, opt)
	}
}
