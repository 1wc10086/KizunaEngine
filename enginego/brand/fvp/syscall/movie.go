// movie.rs：Movie(path, flag)/MovieState(arg)/MovieStop()，
// 与 legacy.rs 的 MoviePlay 同一实现（movie_play_legacy 只是转调 movie_play，别名登记处见 handlers.go）。
// flag 语义按"类型"判定：Nil=图层影片（无音频），非 Nil=模态影片（带音频），数值真假无关。
package syscall

import (
	"strings"

	"kizuna/enginego/brand/fvp/resource"
	"kizuna/enginego/brand/fvp/script"
)

const (
	MovieGraphID = 4063
	movieGroupID = 4095
	movieSpriteID = 4094
)

// moviePlay Movie/MoviePlay 共用。
// 路径候选照 Rust movie_path_candidates：原生扩展名（wmv/asf/mpg/mpeg/m2v/ts/ps/vob/dat）
// 先原路径再 .mp4 兜底。VFS 在场且候选都不存在 → 未启动返回 Nil；启动成功返回 True、
// 宿主通过播放序号识别新的影片请求。
func moviePlay(w *World, args []script.Value) script.Value {
	path, ok := argAt(args, 0).AsString()
	if !ok || path == "" {
		return script.NilValue()
	}
	// Rust 先对候选逐个 normalize_vfs_path（反斜杠→斜杠、去一个前导 "./"）再做 VFS 查找。
	// 规范化不影响扩展名判定，故在这里一次完成。
	path = normalizeMoviePath(path)
	modal := argNonNil(args, 1)
	candidates := movieCandidates(path)
	if w.VFS != nil {
		found := ""
		for _, c := range candidates {
			if w.VFS.Exists(c) {
				found = c
				break
			}
		}
		if found == "" {
			return script.NilValue()
		}
		path = found
	}
	w.MovieSerial++
	w.CurrentMoviePath = path
	w.MoviePlaying = true
	w.MovieLoaded = true
	w.MovieWithAudio = modal
	w.Graphs.Get(MovieGraphID).Unload()
	w.installMovieLayer()
	return script.TrueValue()
}

// normalizeMoviePath 照 Rust normalize_vfs_path：反斜杠统一为斜杠，只去掉一个前导 "./"。
func normalizeMoviePath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	return strings.TrimPrefix(p, "./")
}

func movieCandidates(path string) []string {
	lower := strings.ToLower(path)
	native := false
	for _, ext := range []string{".wmv", ".asf", ".mpg", ".mpeg", ".m2v", ".ts", ".ps", ".vob", ".dat"} {
		if strings.HasSuffix(lower, ext) {
			native = true
			break
		}
	}
	if !native {
		return []string{path}
	}
	if i := strings.LastIndex(path, "."); i >= 0 {
		if mp4 := path[:i] + ".mp4"; mp4 != path {
			return []string{path, mp4}
		}
	}
	return []string{path}
}

// Movie(path, flag)。
func Movie(w *World, args []script.Value) script.Value { return moviePlay(w, args) }

// MoviePlay(path, flag)：legacy 别名（legacy.rs movie_play_legacy），与 Movie 同实现。
func MoviePlayLegacy(w *World, args []script.Value) script.Value { return moviePlay(w, args) }

// MovieState(arg)：arg==0 → 播放中 True 否则 Nil；arg==1 → 未加载（!is_loaded）True 否则 Nil；
// 其余 Nil。Loaded 在 MovieStop 后清零（Rust video_manager.stop 卸载）。
func MovieState(w *World, args []script.Value) script.Value {
	mode, ok := argInt(args, 0)
	if !ok {
		return script.NilValue()
	}
	switch mode {
	case 0:
		return trueOrNil(w.MoviePlaying)
	case 1:
		return trueOrNil(!w.MovieLoaded)
	}
	return script.NilValue()
}

// MovieStop clears the active movie exposed to the host.
func MovieStop(w *World, _ []script.Value) script.Value {
	if w.MoviePlaying {
		w.Prims.SetDraw(movieSpriteID, 0)
		w.Prims.SetDraw(movieGroupID, 0)
		w.Prims.Unlink(movieSpriteID)
		w.Prims.Unlink(movieGroupID)
	}
	w.MoviePlaying = false
	w.MovieLoaded = false
	w.CurrentMoviePath = ""
	return script.NilValue()
}

// rfvp appends the reserved movie group to prim 0. Custom-root and dissolve
// passes consequently stay above the movie even when it uses the whole stage.
func (w *World) installMovieLayer() {
	prims := w.Prims
	prims.InitWithType(movieGroupID, resource.PrimTypeGroup)
	group := prims.Get(movieGroupID)
	group.X, group.Y, group.Z, group.Draw = 0, 0, 32767, true
	prims.InitWithType(movieSpriteID, resource.PrimTypeSprt)
	sprite := prims.Get(movieSpriteID)
	sprite.TextureID = -2
	sprite.X, sprite.Y, sprite.U, sprite.V = 0, 0, 0, 0
	sprite.W, sprite.H, sprite.Z = int16(w.ScreenW), int16(w.ScreenH), 32767
	sprite.Attr |= 1
	sprite.Attr &^= 4
	sprite.Draw, sprite.Blend, sprite.Alpha = true, false, 255
	prims.GroupIn(movieGroupID, movieSpriteID)
	prims.GroupIn(0, movieGroupID)
}
