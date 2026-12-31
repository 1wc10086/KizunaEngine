package capi

import (
	"kizuna/enginego/core"
	"kizuna/enginego/wire"
)

// The playback snapshot is nested so its f132 (prompt limit) cannot collide
// with the draw list's f132 (texture descriptors) in the same response.
const playbackSnapshotField = 142

func opPlaybackFrame(e core.Engine, seq uint32, r *wire.Reader) []byte {
	driver, ok := e.(core.PlaybackFrameDriver)
	if !ok {
		return wire.BuildResponse(wire.StatusBadRequest, seq, nil)
	}
	kind := core.PlaybackInputKind(r.U32(9))
	if kind > core.PlaybackReleaseAll {
		return respondError(seq, wire.StatusBadRequest, "engine: unknown playback input")
	}
	movies, hasMovie := e.(core.PlaybackMovieReporter)
	if hasMovie {
		r.Each(wire.FieldPlaybackMovie, func(item *wire.Reader) {
			movies.UpdatePlaybackMovie(item.U32(69), item.U32(131), item.U32(3))
		})
	}
	step, accepted, err := driver.RunPlaybackFrame(core.PlaybackInput{
		Kind: kind, PointerOp: r.U32(12), X: r.I32(13), Y: r.I32(14),
		HasCursor: r.Bool(17), Key: r.U32(58), Wheel: r.I32(59), PausedMS: r.U32(wire.FieldPlaybackPauseMS),
		GPUDrawList: r.Bool(16) && r.U32(2) != 0,
	}, r.Bool(7), r.Bool(11))
	if err != nil {
		return respondError(seq, wire.StatusError, err.Error())
	}

	w := wire.NewWriter()
	w.Bool(1, accepted)
	w.U32(10, uint32(step))
	if text, ok := e.(core.PlaybackTextPresenter); ok && text.PlaybackTextPresentationPending() {
		w.Bool(wire.FieldTextPresentationPending, true)
	}
	if menu, ok := e.(core.PlaybackPointerOwner); ok && menu.PlaybackMenuOwnsPointer() {
		w.Bool(wire.FieldPlaybackMenuOwnsPointer, true)
	}
	if r.Bool(16) {
		writeDrawListFrame(w, e, core.DrawListCapabilities(r.U32(2)), r.U64(wire.FieldRetainedListSig))
	}
	if cursor, ok := e.(core.PlaybackCursorPresenter); ok && cursor.PlaybackNativeCursorHidden() {
		w.Bool(wire.FieldNativeCursorHidden, true)
	}
	// Semantic runs are not draw-list data: engines without a draw list
	// (shiinario) emit them during the frame itself, and OpCompose/OpFrame
	// return them unconditionally, so a playback response must too or the
	// frame's text is lost whenever no list was requested or written. This
	// reuses the existing f104 run fields; the Dart bridge already parses
	// them from playback responses.
	writeTextRuns(w, e)
	if r.Bool(15) || step != core.Step(r.U32(10)) {
		writePlaybackMovies(w, e)
		w.List(playbackSnapshotField, func(root *wire.Writer) {
			root.List(0, func(snap *wire.Writer) {
				writeTextField(snap, e.Text())
				writeStateFields(snap, e.State())
				writeAudioList(snap, e.Audio())
			})
		})
	}
	return wire.BuildResponse(wire.StatusOK, seq, w.Bytes())
}

func writePlaybackMovie(list *wire.Writer, movie core.PlaybackMovie) {
	list.List(0, func(item *wire.Writer) {
		item.Str(68, movie.Path)
		item.U32(69, movie.Serial)
		item.F64(117, movie.Gain)
		item.U32(131, movie.StartMS)
		item.Bool(1, movie.Paused)
		item.Bool(2, movie.Loop)
		// 150..153：全局 MOV 的 x/y/w/h（引擎坐标）；W/H<=0 时不写，
		// 宿主按旧的全屏居中处理。
		if movie.W > 0 && movie.H > 0 {
			item.I32(150, movie.X)
			item.I32(151, movie.Y)
			item.I32(152, movie.W)
			item.I32(153, movie.H)
		}
		if movie.KeySkip {
			item.Bool(154, true)
		}
		if movie.CodedH > movie.PicH && movie.PicH > 0 {
			item.I32(155, movie.PicH)
			item.I32(156, movie.CodedH)
		}
	})
}

func writePlaybackMovies(w *wire.Writer, e core.Engine) {
	writeGlobalPlaybackMovie(w, e)
	if reporter, ok := e.(core.PlaybackSurfaceMovieReporter); ok {
		movies := reporter.PlaybackSurfaceMovies()
		w.List(wire.FieldPlaybackSurfaceMovies, func(list *wire.Writer) {
			for _, movie := range movies {
				writePlaybackMovie(list, movie)
			}
		})
	}
}

func writeGlobalPlaybackMovie(w *wire.Writer, e core.Engine) {
	if reporter, ok := e.(core.PlaybackMovieReporter); ok {
		movie := reporter.PlaybackMovie()
		w.List(wire.FieldPlaybackMovie, func(list *wire.Writer) {
			writePlaybackMovie(list, movie)
		})
	}
}
