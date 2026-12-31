// 将 format 的原生存档对象安装到播放会话的同一套场景与文字模型。
package session

import (
	"kizuna/enginego/brand/cmvs/format"
)

func (s *Session) nativeSaveVisuals(saved *format.EngineSnapshot) (*sceneState, *messageState, error) {
	scene, messages := newSceneState(), newMessageState()
	scene.ClearColor, scene.ClearDepth = saved.ClearColor, saved.DepthClear != 0
	source, budget := nativeSaveImages{session: s}, format.RestorePixels
	for slot, native := range saved.Objects {
		obj, err := native.Load(source, &budget)
		if err != nil {
			return nil, nil, err
		}
		scene.Objects[slot] = nativeSceneObject(obj)
	}
	for slot, native := range saved.Texts {
		if native != nil {
			messages.Texts[slot] = nativeTextObject(native)
		}
	}
	for slot, native := range saved.Windows {
		if native == nil {
			continue
		}
		window, err := native.Load(source, &budget)
		if err != nil {
			return nil, nil, err
		}
		messages.Windows[slot] = nativeMessageWindow(window)
	}
	return scene, messages, nil
}

func nativeSceneObject(source *format.SceneObject) *sceneObject {
	out := newSceneObject()
	out.CollisionVertices = source.CollisionVertices
	out.Shown, out.Flags, out.LogicalSize, out.Dispose = source.Shown, source.Flags, source.LogicalSize, source.Dispose
	if source.Image != nil {
		out.Image, out.ImageName, out.ImageFilter = &source.Image.Pixels, source.Image.Name, source.Image.Filter
		out.Image.SetSourceAlpha(source.Image.Alpha)
	}
	if source.SecondaryImage != nil {
		out.Secondary = &source.SecondaryImage.Pixels
		out.SecondaryName = source.SecondaryImage.Name
	}
	if source.Draw != nil {
		out.Draw = nativeDrawState(source.Draw)
	}
	for slot, child := range source.Children {
		out.Children[slot] = nativeSceneObject(child)
	}
	if effect := source.SpecialEffect; effect != nil {
		out.SpecialEffect = &objectEffect{Words: effect.Words}
		for _, child := range effect.Children {
			out.SpecialEffect.Children = append(out.SpecialEffect.Children, nativeSceneObject(child))
		}
	}
	return out
}

func nativeSetTrackPlayback(track *scalarTrack, start, current, elapsed uint32) {
	track.startedAt = int32(start)
	track.cur, track.elapsed, track.playing = int(current), elapsed, true
}

func nativeDrawState(source *format.DrawState) *drawState {
	out := &drawState{Words: source.Words, TextureMode: source.TextureMode,
		TextureSubtract: source.TextureSubtract, DepthBias: source.DepthBias}
	if scale := source.ScaleMotion; scale != nil {
		track := newScalarTrack(scale.Base[:])
		for i, key := range scale.Keys {
			track.Keys[i] = scalarKey{Next: key.Next, Mode: key.Mode, Duration: key.Duration, Values: []uint32{key.XY[0], key.XY[1]}}
		}
		if p := scale.Playback; p != nil {
			nativeSetTrackPlayback(track, p.Start, p.Current, p.Elapsed)
		}
		out.scaleTrack, out.scaleBase = track, scale.Base
	}
	if rotation := source.RotationTrack; rotation != nil {
		base := uint32(rotation.Base)
		track := newScalarTrack([]uint32{base})
		for i, key := range rotation.Keys {
			track.Keys[i] = scalarKey{Next: key.Next, Mode: key.Mode, Duration: key.Duration, Values: []uint32{uint32(key.Value)}}
		}
		if rotation.Playing {
			nativeSetTrackPlayback(track, rotation.Start, rotation.Current, rotation.Elapsed)
		}
		out.rotTrack, out.rotBase = track, base
	}
	if opacity := source.OpacityTrack; opacity != nil {
		base := uint32(opacity.Base)
		track := newScalarTrack([]uint32{base})
		for i, key := range opacity.Keys {
			track.Keys[i] = scalarKey{Next: key.Next, Mode: key.Hold, Duration: key.Duration, Values: []uint32{uint32(key.Value)}}
		}
		if opacity.Playing {
			nativeSetTrackPlayback(track, opacity.Start, opacity.Current, opacity.Elapsed)
		}
		out.opacityTrack, out.opacityBase = track, base
	}
	if position := source.PositionMotion; position != nil {
		base := [2]uint32{out.Words[8], out.Words[9]}
		if p := position.Playback; p != nil {
			base = [2]uint32{uint32(int32(p.Base[0])), uint32(int32(p.Base[1]))}
		}
		track := newScalarTrack(base[:])
		for i, key := range position.Keys {
			x, y := uint32(int32(key.XY[0])), uint32(int32(key.XY[1]))
			track.Keys[i] = scalarKey{Next: key.Next, Mode: key.Mode, Duration: key.Duration, Values: []uint32{x, y}}
		}
		if p := position.Playback; p != nil {
			nativeSetTrackPlayback(track, p.Start, p.Current, p.Elapsed)
		}
		out.posTrack, out.posBase = track, base
	}
	if world := source.WorldMotion; world != nil {
		base := [3]uint32{out.Words[11], out.Words[12], out.Words[13]}
		if p := world.Playback; p != nil {
			base = p.Base
		}
		track := newScalarTrack(base[:])
		track.legacy = world.Legacy20070119
		for i, key := range world.Keys {
			track.Keys[i] = scalarKey{Next: key.Next, Mode: key.Mode, Duration: key.Duration, Values: []uint32{key.XYZ[0], key.XYZ[1], key.XYZ[2]}}
		}
		if p := world.Playback; p != nil {
			nativeSetTrackPlayback(track, p.Start, p.Current, p.Elapsed)
		}
		out.worldTrack, out.worldBase = track, base
	}
	if source.Animation != nil {
		anim := source.Animation
		out.frameAnim = &frameAnim{cur: int(anim.Current), playing: anim.Playing,
			startFrame: anim.Start, elapsed: anim.Elapsed}
		for i, frame := range anim.Frames {
			out.frameAnim.frames[i] = frameAnimKey{Next: frame.Next, Words: frame.Words, Duration: frame.Duration}
		}
	}
	return out
}

func nativeTextObject(source *format.TextObject) *textObj {
	out := &textObj{
		FontFace: source.FontFace, Face: source.Face, Bold: source.Bold,
		RevisionAlpha: source.RevisionAlpha, ScaleBits: source.ScaleBits,
		Position: source.Position, Area: source.Area, Cursor: source.Cursor,
		GlyphSize: source.GlyphSize, Spacing: source.Spacing, Color: source.Color,
		DecoColor: source.DecorationColor, OutlineMode: source.OutlineMode,
		GlyphParam: source.GlyphParameter, Decoration: source.Decoration,
		Reveal: source.Reveal, CharDelay: source.CharDelay, Layer: source.Layer,
		Visible: source.Visible, Ruby: source.Ruby, RubyEvery: source.RubyEveryLine,
		RubySize: source.RubySize, RubySpacing: source.RubySpacing,
		LogicalSize: source.LogicalSize, GlyphCapacity: source.GlyphCapacity,
		LineFlags: source.RubyLines, LayoutScratch: source.LayoutScratch,
	}
	if rules := source.LineBreak; rules != nil {
		out.LineBreak = &LineBreakRules{MaxOverflow: rules.MaxOverflow, Hanging: rules.Hanging, Inseparable: rules.Inseparable}
	}
	for _, glyph := range source.Glyphs {
		encoded := msgCodeBytes(encCP932, glyph.Code)
		text := decodeText(encoded)
		out.Glyphs = append(out.Glyphs, glyphRun{
			Code: glyph.Code, Face: glyph.Face, Bold: glyph.Bold,
			RevisionAlpha: glyph.RevisionAlpha, Position: glyph.Position,
			Size: int32(glyph.Size), Colors: glyph.Colors, Gradient: glyph.Gradient,
			Outline: glyph.Outline, DelayMS: glyph.DelayMS, ElapsedMS: glyph.ElapsedMS,
			DurationMS: glyph.DurationMS, Active: glyph.Active, Shown: glyph.Shown,
			Opacity: glyph.Opacity, RevealMode: glyph.RevealMode, RevealWidth: glyph.RevealWidth,
			Text: text, X: glyph.Position[0], Y: glyph.Position[1],
			Color: glyph.Colors[0], Deco: glyph.Colors[1],
		})
	}
	return out
}

func nativeMessageWindow(source *format.MessageWindow) *msgWindow {
	window := &msgWindow{
		TextIndex: source.Text, Visible: source.Visible, Hidden: source.Hidden,
		Position: source.Position, SwitchPos: source.SwitchPositions, Size: source.Size,
		CursorMode: source.CursorMode, CursorOffset: source.CursorOffset,
		PositionSwitch: source.PositionSwitch, SwitchState: source.SwitchState,
		Object: nativeSceneObject(&source.Object), PressedButton: source.PressedButton,
	}
	for i, button := range source.Buttons {
		out := &window.Buttons[i]
		out.Enabled, out.StateWord = button.Enabled, button.StateWord
		for j, value := range button.Hit {
			out.Hit[j] = int32(value)
		}
		for j := range out.States {
			for k := range out.States[j] {
				out.States[j][k] = button.States[j][k]
			}
		}
	}
	return window
}
