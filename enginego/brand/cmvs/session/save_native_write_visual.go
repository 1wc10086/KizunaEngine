// 将当前场景和消息模型转换为原版可视快照，轨道使用原始关键帧词而非插值后的像素。
package session

import "kizuna/enginego/brand/cmvs/format"

func savedNativeScene(o *sceneObject) *format.SavedScene {
	if o == nil {
		return nil
	}
	out := &format.SavedScene{Shown: o.Shown, Flags: o.Flags, LogicalSize: o.LogicalSize, Children: make(map[uint16]*format.SavedScene)}
	out.CollisionVertices = o.CollisionVertices
	if o.Image != nil {
		out.Image = &format.SavedImage{Name: o.ImageName, Filter: o.ImageFilter, Size: [2]uint32{uint32(o.Image.W), uint32(o.Image.H)}}
	}
	if o.MoviePath != "" && out.Image != nil {
		alpha := true
		out.Image.Name = nil
		out.Image.Surface = &alpha
	}
	if o.Secondary != nil {
		out.SecondaryImage = &format.SavedImage{Name: o.SecondaryName, Size: [2]uint32{uint32(o.Secondary.W), uint32(o.Secondary.H)}}
	}
	if o.Draw != nil {
		out.Draw = savedNativeDraw(o.Draw)
	}
	if o.SpecialEffect != nil {
		out.EffectWords = o.SpecialEffect.Words
	}
	for i, child := range o.Children {
		if child != nil {
			out.Children[i] = savedNativeScene(child)
		}
	}
	return out
}

func savedNativeDraw(d *drawState) *format.DrawState {
	out := &format.DrawState{Words: d.Words, TextureMode: d.TextureMode, TextureSubtract: d.TextureSubtract, DepthBias: d.DepthBias}
	if t := d.scaleTrack; t != nil {
		m := &format.ScaleMotion{Base: d.scaleBase}
		for i, k := range t.Keys {
			if i >= 0 && i < len(m.Keys) && len(k.Values) >= 2 {
				m.Keys[i] = format.ScaleKey{Next: k.Next, XY: [2]uint32{k.Values[0], k.Values[1]}, Mode: k.Mode, Duration: k.Duration}
			}
		}
		if t.playing {
			m.Playback = &format.ScalePlayback{Start: uint32(t.startedAt), Current: uint32(t.cur), Elapsed: t.elapsed}
		}
		out.ScaleMotion = m
	}
	if t := d.rotTrack; t != nil {
		m := &format.RotationTrack{Base: int32(d.rotBase), Playing: t.playing, Start: uint32(t.startedAt), Current: uint32(t.cur), Elapsed: t.elapsed}
		for i, k := range t.Keys {
			if i >= 0 && i < len(m.Keys) && len(k.Values) >= 1 {
				m.Keys[i] = format.RotationKey{Next: k.Next, Value: int32(k.Values[0]), Mode: k.Mode, Duration: k.Duration}
			}
		}
		out.RotationTrack = m
	}
	if t := d.opacityTrack; t != nil {
		m := &format.OpacityTrack{Base: int32(d.opacityBase), Playing: t.playing, Start: uint32(t.startedAt), Current: uint32(t.cur), Elapsed: t.elapsed}
		for i, k := range t.Keys {
			if i >= 0 && i < len(m.Keys) && len(k.Values) >= 1 {
				m.Keys[i] = format.OpacityKey{Next: k.Next, Value: int32(k.Values[0]), Hold: k.Mode, Duration: k.Duration}
			}
		}
		out.OpacityTrack = m
	}
	if t := d.posTrack; t != nil {
		m := &format.PositionMotion{}
		for i, k := range t.Keys {
			if i >= 0 && i < len(m.Keys) && len(k.Values) >= 2 {
				m.Keys[i] = format.PositionKey{Next: k.Next, XY: [2]int16{int16(k.Values[0]), int16(k.Values[1])}, Mode: k.Mode, Duration: k.Duration}
			}
		}
		if t.playing {
			m.Playback = &format.PositionPlayback{Base: [2]int16{int16(d.posBase[0]), int16(d.posBase[1])}, Start: uint32(t.startedAt), Current: uint32(t.cur), Elapsed: t.elapsed}
		}
		out.PositionMotion = m
	}
	if t := d.worldTrack; t != nil {
		m := &format.WorldMotion{Legacy20070119: t.legacy}
		for i, k := range t.Keys {
			if i >= 0 && i < len(m.Keys) && len(k.Values) >= 3 {
				m.Keys[i] = format.MotionKey{Next: k.Next, XYZ: [3]uint32{k.Values[0], k.Values[1], k.Values[2]}, Mode: k.Mode, Duration: k.Duration}
			}
		}
		if t.playing {
			m.Playback = &format.MotionPlayback{Base: d.worldBase, Start: uint32(t.startedAt), Current: uint32(t.cur), Elapsed: t.elapsed}
		}
		out.WorldMotion = m
	}
	if a := d.frameAnim; a != nil {
		m := &format.Animation{Playing: a.playing, Start: a.startFrame, Current: uint32(a.cur), Elapsed: a.elapsed}
		for i, k := range a.frames {
			m.Frames[i] = format.AnimationFrame{Next: k.Next, Words: k.Words, Duration: k.Duration}
		}
		out.Animation = m
	}
	return out
}

func savedNativeText(t *textObj) *format.TextObject {
	if t == nil {
		return nil
	}
	out := &format.TextObject{FontFace: t.FontFace, Face: t.Face, Bold: t.Bold, RevisionAlpha: t.RevisionAlpha, ScaleBits: t.ScaleBits, LogicalSize: t.LogicalSize, Position: t.Position, Area: t.Area, Cursor: t.Cursor, RubyLines: t.LineFlags, LayoutScratch: t.LayoutScratch, GlyphSize: t.GlyphSize, Spacing: t.Spacing, Color: t.Color, DecorationColor: t.DecoColor, OutlineMode: t.OutlineMode, GlyphParameter: t.GlyphParam, Decoration: t.Decoration, Reveal: t.Reveal, CharDelay: t.CharDelay, Layer: t.Layer, Visible: t.Visible, Ruby: t.Ruby, RubyEveryLine: t.RubyEvery, RubySize: t.RubySize, RubySpacing: t.RubySpacing, GlyphCapacity: t.GlyphCapacity}
	if r := t.LineBreak; r != nil {
		out.LineBreak = &format.LineBreakRules{MaxOverflow: r.MaxOverflow, Hanging: r.Hanging, Inseparable: r.Inseparable}
	}
	for _, g := range t.Glyphs {
		out.Glyphs = append(out.Glyphs, format.RecordedGlyph{Face: g.Face, Bold: g.Bold, RevisionAlpha: g.RevisionAlpha, Code: g.Code, Position: g.Position, Size: uint32(g.Size), Colors: g.Colors, Gradient: g.Gradient, Outline: g.Outline, DelayMS: g.DelayMS, ElapsedMS: g.ElapsedMS, DurationMS: g.DurationMS, Active: g.Active, Shown: g.Shown, Opacity: g.Opacity, RevealMode: g.RevealMode, RevealWidth: g.RevealWidth})
	}
	return out
}

func savedNativeWindow(w *msgWindow, size [2]uint32) *format.SavedWindow {
	if w == nil {
		return nil
	}
	out := &format.SavedWindow{LogicalSize: size, SwitchState: w.SwitchState, State: format.MessageWindow{Text: w.TextIndex, Visible: w.Visible, Hidden: w.Hidden, Position: w.Position, SwitchPositions: w.SwitchPos, Size: w.Size, CursorMode: w.CursorMode, CursorOffset: w.CursorOffset, PositionSwitch: w.PositionSwitch, PressedButton: w.PressedButton, SwitchState: w.SwitchState}}
	if o := savedNativeScene(w.Object); o != nil {
		out.Scene = *o
	}
	for i, b := range w.Buttons {
		button := &out.State.Buttons[i]
		button.Enabled = b.Enabled
		button.StateWord = b.StateWord
		out.ButtonWords[i] = b.StateWord
		for j, k := range b.Hit {
			button.Hit[j] = uint16(k)
		}
		for j, state := range b.States {
			if j >= len(button.States) {
				break
			}
			for k, v := range state {
				button.States[j][k] = uint16(v)
			}
		}
	}
	return out
}
