package engine

import (
	"fmt"
	"sort"

	"kizuna/enginego/brand/minori/gfx"
	"kizuna/enginego/brand/minori/stage"
	"kizuna/enginego/core"
)

// maxLayerVideos 是同时解码的图层内嵌视频上限。
//
// 每路视频都要占一个解码器和一整帧 RGBA 缓冲，而嵌入影片的层通常只是
// 背景里的小动画；手机上的 CPU/内存不足以同时解更多路。超出的层不建槽位，
// 绘制时由 DrawLayerMovies 退回同层静态图，不会黑屏。
const maxLayerVideos = 2

// maxLayerMovieSide 是宿主回传帧的单边上限，与其它品牌的提交入口一致，
// 防止损坏数据让一帧占用几 GB 内存。
const maxLayerMovieSide = 4096

// 编译期确认 Runtime 满足并发解码器协议。
var _ core.PlaybackSurfaceMovieReporter = (*Runtime)(nil)

// syncLayerMovies 把“当前可见的内嵌影片层”同步到解码槽位。
//
// 只保留按舞台 z 序第一次出现的唯一文件键，最多 maxLayerVideos 路；
// 新键分配递增 serial，消失的键连同已解码帧与 serial 反查项一起回收。
// serial 单调递增且不复用，宿主迟到的旧帧提交会因反查不到而被丢弃。
func (r *Runtime) syncLayerMovies() {
	if r == nil {
		return
	}
	if r.layerMovieFrames == nil {
		r.layerMovieFrames = map[string]*gfx.Image{}
	}
	if r.layerMovieSerials == nil {
		r.layerMovieSerials = map[string]uint32{}
	}
	if r.layerMovieFiles == nil {
		r.layerMovieFiles = map[uint32]string{}
	}

	desired := make([]string, 0, maxLayerVideos)
	wanted := make(map[string]bool, maxLayerVideos)
	if r.Scene != nil {
		for _, stand := range r.Scene.VisibleStands() {
			if stand.Movie == nil || !stand.Visible || stand.Alpha == 0 {
				continue
			}
			key := stage.LayerMovieKey(*stand.Movie)
			if key == "" || wanted[key] {
				continue
			}
			if len(desired) >= maxLayerVideos {
				// 超出并发上限的层不建槽位；每次同步都重算，前面的层
				// 消失后它们自然补位，绘制时则回退静态图。
				continue
			}
			wanted[key] = true
			desired = append(desired, key)
		}
	}

	for key, serial := range r.layerMovieSerials {
		if wanted[key] {
			continue
		}
		delete(r.layerMovieSerials, key)
		delete(r.layerMovieFrames, key)
		if r.layerMovieFiles[serial] == key {
			delete(r.layerMovieFiles, serial)
		}
	}

	for _, key := range desired {
		if _, ok := r.layerMovieSerials[key]; ok {
			continue
		}
		serial := r.nextLayerMovieSerial()
		r.layerMovieSerials[key] = serial
		r.layerMovieFiles[serial] = key
	}
}

// nextLayerMovieSerial 返回一个未被占用的非零 serial；0 表示“没有影片”。
func (r *Runtime) nextLayerMovieSerial() uint32 {
	for {
		r.layerMovieNextSerial++
		if r.layerMovieNextSerial == 0 {
			r.layerMovieNextSerial = 1
		}
		if _, used := r.layerMovieFiles[r.layerMovieNextSerial]; !used {
			return r.layerMovieNextSerial
		}
	}
}

// PlaybackSurfaceMovies 实现 core.PlaybackSurfaceMovieReporter：
// 把每个已分配的内嵌影片槽位描述成宿主解码请求。
//
// Loop=true 且 Gain=0：图层影片是循环的装饰动画，声音由脚本自己的
// BGM/SE 通道负责，再叠一份影片音轨只会重复。结果按 serial 升序，
// 宿主每帧可以稳定对比；路径解析失败的那一路不返回，错误记进 lastErr，
// 绘制继续用静态图。
func (r *Runtime) PlaybackSurfaceMovies() []core.PlaybackMovie {
	if r == nil {
		return nil
	}
	type slot struct {
		serial uint32
		file   string
	}
	slots := make([]slot, 0, len(r.layerMovieFiles))
	for serial, file := range r.layerMovieFiles {
		slots = append(slots, slot{serial: serial, file: file})
	}
	sort.Slice(slots, func(i, j int) bool { return slots[i].serial < slots[j].serial })

	out := make([]core.PlaybackMovie, 0, len(slots)+1)
	// ASS subtitles belong to the image composited by Go. Use the existing
	// surface decoder when a subtitle track exists, preserving the movie clock.
	if r.movieActive && r.movieSubtitle != nil {
		out=append(out,core.PlaybackMovie{Path:r.moviePath,Serial:r.movieSerial,Gain:1,
			StartMS:r.moviePosition,KeySkip:r.movie.SkipAllowed,X:int32(r.movie.X),Y:int32(r.movie.Y),
			W:int32(r.movie.Width),H:int32(r.movie.Height)})
	}
	for _, s := range slots {
		if r.Vfs == nil {
			r.lastErr = fmt.Sprintf("minori: layer movie %s: vfs 未打开", s.file)
			continue
		}
		path, err := r.Vfs.MovieSource(s.file).Materialize(r.CacheDir)
		if err == nil && path == "" {
			err = fmt.Errorf("empty path")
		}
		if err != nil {
			r.lastErr = fmt.Sprintf("minori: layer movie %s: %v", s.file, err)
			continue
		}
		out = append(out, core.PlaybackMovie{
			Path: path, Serial: s.serial, Loop: true, Gain: 0,
		})
	}
	return out
}

// SubmitMoviePixels 实现 core.PlaybackSurfaceMovieReporter：接收宿主解码
// 回来的一帧 RGBA 像素，按 serial 反查文件键后覆盖该层的帧。
//
// 返回 false 表示 serial 已回收或数据非法，宿主应停止这一路播放。
// position/loops 不保存：Runtime 布局没有对应字段，而且这两路影片固定
// 循环、静音，重新开始时总是从头播放，进度没有语义。
func (r *Runtime) SubmitMoviePixels(serial, position, loops uint32, width, height int, rgba []byte) bool {
	if r == nil || width <= 0 || height <= 0 ||
		width > maxLayerMovieSide || height > maxLayerMovieSide {
		return false
	}
	// 用 int64 校验长度：32 位平台上 width*height*4 可能溢出。
	if int64(width)*int64(height)*4 != int64(len(rgba)) {
		return false
	}
	if r.movieActive && r.movieSubtitle!=nil && serial==r.movieSerial {
		r.moviePosition,r.movieLoops=position,loops
		r.movieFrame=gfx.NewImageFromRGBA(width,height,append([]byte(nil),rgba...))
		return true
	}
	file, ok := r.layerMovieFiles[serial]
	if !ok || file == "" {
		return false
	}
	// 复制像素：宿主缓冲下一帧还会复用，不能让它改到已上屏的帧。
	pixels := make([]byte, len(rgba))
	copy(pixels, rgba)
	if r.layerMovieFrames == nil {
		r.layerMovieFrames = map[string]*gfx.Image{}
	}
	r.layerMovieFrames[file] = gfx.NewImageFromRGBA(width, height, pixels)
	return true
}
