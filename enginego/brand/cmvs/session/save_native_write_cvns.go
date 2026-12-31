// CSP1 写入使用 cmvs-rs 的 a00..a0a 快照记录。图像记录保留来源，捕获图才压缩像素。
package session

import (
	"encoding/binary"
	"kizuna/enginego/brand/cmvs/format"
	"kizuna/enginego/brand/cmvs/vm"
)

func (s *Session) encodeCVNSCheckpoint(vm *format.EngineSnapshot, history []byte) ([]byte, error) {
	starts := s.persistentStarts()
	variables, err := format.CaptureCvnsLocalVariables(cvnsSnapshotVariables{s.state}, format.CvnsStarts{Bit: starts.Bit, Integer: starts.Integer, String: starts.String})
	if err != nil {
		return nil, err
	}
	sc, host := s.cvnsScene(), &s.cvnsMessages
	out := &format.CvnsSnapshot{
		SaveTitle: vm.SaveTitle, SceneTitle: vm.SceneTitle, ScriptNames: vm.ScriptNames, ScriptSizes: vm.ScriptSizes,
		ActiveSlot: vm.ActiveSlot, Pc: vm.PC, RepeatCount: vm.RepeatCount, Timers: vm.Timers, Popup: vm.Word12092,
		Callbacks: vm.Callbacks, StackPointer: vm.StackPointer, FrameDepth: vm.FrameDepth, Frames: vm.Frames,
		Stack: vm.Stack, SystemResults: vm.SystemResults, ScriptData: vm.ScriptData, Variables: *variables,
		ClearColor: sc.ClearColor, ClearDepth: vm.DepthClear != 0, BackdropDisabled: !sc.BackdropEnabled, CgSeen: sc.CGSeen,
		TextShadow: host.TextShadow, ReadSkip: host.ReadSkip, AutoSkip: host.AutoSkip,
		AutoWaitElapsedMs: host.AutoWaitElapsedMS, ClickWaitElapsedMs: host.ClickWaitElapsedMS,
		Images: make(map[uint16]format.SavedCvnsImageBuffer), Sprites: make(map[uint16]format.CvnsSprite),
		Windows: make(map[uint16]format.CvnsWindow), Texts: make(map[uint16]*format.CvnsTextObject),
		Messages: make(map[uint16]*format.SavedCvnsMessage), History: history, Audio: s.savedCVNSAudio(),
	}
	if sc.LayerFadeAlpha != 256 {
		v := sc.LayerFadeAlpha
		out.LayerFadeAlpha = &v
	}
	if f := sc.Fade; f != nil {
		out.Fade = &format.CvnsFade{ToNormal: f.ToNormal, Color: f.Color, DurationMs: f.DurationMS, ElapsedMs: f.ElapsedMS}
	}
	if q := sc.Quake; q != nil {
		v := format.NewCvnsQuakeFromSaved(q.Kind, q.Amplitude, q.IntervalMS, q.Count, q.Phase, q.Paused, q.ElapsedMS, q.StepCount, q.OffsetX, q.OffsetY, q.rng)
		out.Quake = &v
	}
	if m := sc.MaskTransition; m != nil {
		out.MaskTransition = &format.SavedCvnsMaskTransition{SpriteSlot: m.SpriteSlot, Reveal: m.Reveal, DurationMs: m.DurationMS, RampMs: m.RampMS, ElapsedMs: m.ElapsedMS, Width: m.Width, Height: m.Height, MaskPacked: format.LZSSEncode(m.Mask)}
	}
	for i, b := range sc.Images {
		if b == nil {
			continue
		}
		buf := format.SavedCvnsImageBuffer{Layers: make([]*format.SavedCvnsLayer, len(b.Layers)), HasComposite: b.Composited != nil}
		for j, l := range b.Layers {
			buf.Layers[j] = saveCVNSLayer(l)
		}
		if m := b.Mask; m != nil {
			buf.Mask = &format.SavedMaskSource{Kind: format.CvnsMaskAsset, Name: m.Name}
			if len(m.Name) == 0 {
				buf.Mask.Kind = format.CvnsMaskRawLzss
				buf.Mask.Width = m.Width
				buf.Mask.Height = m.Height
				buf.Mask.Packed = format.LZSSEncode(m.Data)
			}
		}
		out.Images[uint16(i)] = buf
	}
	for i, sp := range sc.Sprites {
		if sp != nil {
			out.Sprites[uint16(i)] = saveCVNSSprite(sp)
		}
	}
	for i, w := range host.Windows {
		if w != nil {
			out.Windows[uint16(i)] = format.CvnsWindow{
				Position: w.Position, Size: w.Size, Area: w.Area, Cursor: w.Cursor, GlyphSize: w.GlyphSize, Spacing: w.Spacing,
				Face: w.Face, Colors: w.Colors, GradientDir: w.GradientDir, CharDelayMs: w.CharDelayMS, Reveal: w.Reveal,
				Kinsoku: w.Kinsoku, Visible: w.Visible, Z: w.Z, Ruby: w.Ruby, RubySize: w.RubySize, RubySpacing: w.RubySpacing, RubyAlways: w.RubyAlways,
			}
		}
	}
	for i, t := range s.cvnsTexts {
		if t != nil {
			out.Texts[uint16(i)] = saveCVNSText(t)
		}
	}
	for i, m := range host.Messages {
		if m != nil {
			out.Messages[uint16(i)] = saveCVNSMessage(m)
		}
	}
	return out.Encode()
}

func saveCVNSLayer(l *cvnsSceneImageLayer) *format.SavedCvnsLayer {
	if l == nil || l.Pixels == nil {
		return nil
	}
	out := &format.SavedCvnsLayer{UseAlpha: l.UseAlpha, Dx: l.DX, Dy: l.DY, FilterMode: l.FilterMode, FilterArg: l.FilterArg, Monochrome: l.Monochrome, HslFrom: l.HSLFrom, HslTo: l.HSLTo, RgbMul: l.RGBMul}
	source := &out.Source
	source.Width, source.Height = uint32(l.Pixels.W), uint32(l.Pixels.H)
	switch {
	case l.HasFill:
		source.Kind, source.Color = format.CvnsPixelsBlankFill, l.FillColor
	case l.Captured || len(l.Name) == 0:
		source.Kind, source.Packed = format.CvnsPixelsRawLzss, format.LZSSEncode(l.Pixels.RGBA)
	default:
		source.Kind, source.Name, source.Part = format.CvnsPixelsAsset, l.Name, l.Part
		if l.HasFrame {
			frame := l.Frame
			source.Frame = &frame
		}
	}
	return out
}

func saveCVNSSprite(s *cvnsSceneSprite) format.CvnsSprite {
	out := format.CvnsSprite{Kind: format.CvnsSpriteKind{Kind: uint8(s.Kind), Color: s.SolidColor}, Visible: s.Visible, FinishedDelete: s.FinishedDelete,
		Dirty: s.Dirty, ImageSlot: s.ImageSlot, SrcRect: s.SrcRect, X: s.X, Y: s.Y, W: s.W, H: s.H, OriginX: s.OriginX, OriginY: s.OriginY,
		ScaleX: s.ScaleX, ScaleY: s.ScaleY, Rotation: s.Rotation, Z: s.Z, BlendMode: s.BlendMode, ColorStrength: s.ColorStrength,
		Color: s.Color, Alpha: s.Alpha, Flags: s.Flags, MaskMode: s.MaskMode, Playlists: s.Playlists}
	for _, f := range s.Frames {
		out.Frames = append(out.Frames, format.CvnsAnimFrame{ImageSlot: f.ImageSlot, Sx: f.SX, Sy: f.SY, Sw: f.SW, Sh: f.SH, Ox: f.OX, Oy: f.OY, DurationMs: f.DurationMS, NextFrame: f.NextFrame})
	}
	if a := s.Anim; a != nil {
		out.Anim = &format.CvnsSpriteAnim{Track: a.Track, CurrentFrame: a.CurrentFrame, RemainingMs: a.RemainingMS}
	}
	if m := s.MoveTween; m != nil {
		out.MoveTween = &format.CvnsMoveTween{Active: m.Active, StartX: m.StartX, StartY: m.StartY, StartAlpha: m.StartAlpha, DstX: m.DstX, DstY: m.DstY, CtrlX: m.CtrlX, CtrlY: m.CtrlY, DstAlpha: m.DstAlpha, Flags: m.Flags, DurationMs: m.DurationMS, ElapsedMs: m.ElapsedMS, DelayMs: m.DelayMS}
	}
	if c := s.Curtain; c != nil {
		out.Curtain = &format.CvnsCurtain{Mode: c.Mode, DeleteOnFinish: c.DeleteOnFinish, Cols: c.Cols, Rows: c.Rows, IntervalMs: c.IntervalMS, Steps: c.Steps, BandSize: c.BandSize, DelayStep: c.DelayStep, Speed: c.Speed, ElapsedMs: c.ElapsedMS, WavePhase: c.WavePhase}
		for _, t := range c.Tiles {
			out.Curtain.Tiles = append(out.Curtain.Tiles, format.CvnsCurtainTile{Sx: t.SX, Sy: t.SY, Ex: t.EX, Ey: t.EY, Dx: t.DX, Dy: t.DY, Alpha: t.Alpha})
		}
	}
	return out
}

func saveCVNSText(t *fontCellText) *format.CvnsTextObject {
	out := &format.CvnsTextObject{FontFace: t.Face, Face: t.Face, Bold: t.Bold, RevisionAlpha: t.RevisionAlpha, ScaleBits: t.ScaleBits,
		LogicalSize: t.LogicalSize, Position: t.Position, Area: t.Area, Cursor: t.Cursor, RubyLines: t.RubyLines, LayoutScratch: t.LayoutScratch,
		GlyphSize: t.GlyphSize, Spacing: t.Spacing, Color: t.Color, DecorationColor: t.DecorationColor, OutlineMode: t.OutlineMode,
		GlyphParameter: t.GlyphParameter, Decoration: int32(t.Decoration), Reveal: t.Reveal, CharDelay: t.CharDelay, Layer: t.Layer,
		Visible: t.Visible, Ruby: t.Ruby, RubyEveryLine: t.RubyEveryLine, RubySize: t.RubySize, RubySpacing: t.RubySpacing, GlyphCapacity: t.GlyphCapacity}
	if r := t.LineBreak; r != nil {
		out.LineBreak = &format.CvnsLineBreakRules{MaxOverflow: r.MaxOverflow, Hanging: r.Hanging, Inseparable: r.Inseparable}
	}
	for _, g := range t.Glyphs {
		out.Glyphs = append(out.Glyphs, format.CvnsRecordedGlyph{Face: g.Face, Bold: g.Bold, RevisionAlpha: g.RevisionAlpha, Code: g.Code, Position: g.Position, Size: g.Size, Colors: g.Colors, Gradient: g.Gradient, Outline: g.Outline, DelayMs: g.DelayMS, ElapsedMs: g.ElapsedMS, DurationMs: g.DurationMS, Active: g.Active, Shown: g.Shown, Opacity: g.Opacity, RevealMode: g.RevealMode, RevealWidth: g.RevealWidth})
	}
	return out
}

func saveCVNSMessage(m *cvnsMsgMessage) *format.SavedCvnsMessage {
	out := &format.SavedCvnsMessage{WinSlot: m.WinSlot, X: m.X, Y: m.Y, W: m.W, H: m.H, Visible: m.Visible, Paused: m.Paused, WaitCursorMode: m.WaitCursorMode, WaitCursorOffset: m.WaitCursorOffset, AttachedFlags: m.AttachedFlags, AttachedOffsets: m.AttachedOffsets, LocalImages: make([]*format.SavedCvnsLayer, len(m.LocalImages)), LocalSprites: make([]*format.CvnsSprite, len(m.LocalSprites))}
	for i, l := range m.LocalImages {
		if l == nil {
			continue
		}
		// 本地消息图像只有最终 RGBA 与资源名，保存像素可保留对它的着色。
		out.LocalImages[i] = &format.SavedCvnsLayer{Source: format.SavedLayerPixels{Kind: format.CvnsPixelsRawLzss, Width: l.Width, Height: l.Height, Packed: format.LZSSEncode(l.Pixels)}, UseAlpha: l.UseAlpha, Monochrome: 0xffffff, HslFrom: -1, HslTo: -1, RgbMul: -1}
	}
	for i, l := range m.LocalSprites {
		if l == nil {
			continue
		}
		kind := format.CvnsSpriteImage
		switch l.Kind {
		case cvnsMsgSpriteVideo:
			kind = format.CvnsSpriteVideo
		case cvnsMsgSpriteSolidRect:
			kind = format.CvnsSpriteSolidRect
		}
		sp := format.DefaultCvnsSprite()
		sp.Kind = format.CvnsSpriteKind{Kind: kind, Color: l.SolidColor}
		sp.Visible, sp.FinishedDelete, sp.Dirty = l.Visible, l.FinishedDelete, l.Dirty
		sp.ImageSlot, sp.SrcRect, sp.X, sp.Y, sp.W, sp.H = l.ImageSlot, l.SrcRect, l.X, l.Y, l.W, l.H
		sp.OriginX, sp.OriginY, sp.ScaleX, sp.ScaleY, sp.Rotation, sp.Z = l.OriginX, l.OriginY, l.ScaleX, l.ScaleY, l.Rotation, l.Z
		sp.BlendMode, sp.Alpha, sp.Flags = int16(l.BlendMode), l.Alpha, l.Flags
		sp.Frames = sp.Frames[:0]
		for _, f := range l.Frames {
			sp.Frames = append(sp.Frames, format.CvnsAnimFrame{ImageSlot: f.ImageSlot, Sx: f.SX, Sy: f.SY, Sw: f.SW, Sh: f.SH, Ox: f.OX, Oy: f.OY, DurationMs: f.DurationMS, NextFrame: f.Next})
		}
		if l.Playing && l.Frame >= 0 && l.Frame < len(l.Frames) {
			sp.Anim = &format.CvnsSpriteAnim{Track: int16(l.Playlist), CurrentFrame: int16(l.Frame), RemainingMs: uint32(max(0, int64(l.Frames[l.Frame].DurationMS)-int64(l.Elapsed)))}
		}
		out.LocalSprites[i] = &sp
	}
	for i, b := range m.Buttons {
		button := &out.Buttons[i]
		button.Enabled, button.SpriteSlot, button.CurState, button.PrevState, button.Hit = b.Enabled, b.SpriteSlot, b.CurState, b.PrevState, b.Hit
		for j, v := range b.States {
			button.States[j] = format.CvnsButtonState{ImageSlot: v.ImageSlot, Sx: v.SX, Sy: v.SY, Sw: v.SW, Sh: v.SH, Dx: v.DX, Dy: v.DY}
		}
	}
	return out
}

// 稀疏 VM 字典未分配的槽在原引擎中初值为零或空串。
type cvnsSnapshotVariables struct{ *vm.State }

func (v cvnsSnapshotVariables) Integer(i uint32) (int32, bool) {
	n, _ := v.State.Integer(i)
	return n, true
}
func (v cvnsSnapshotVariables) Bit(i uint32) (bool, bool) { n, _ := v.State.Bit(i); return n, true }
func (v cvnsSnapshotVariables) String(i uint32) ([]byte, bool) {
	n, _ := v.State.String(i)
	return n, true
}

func (s *Session) savedCVNSAudio() []byte {
	names := s.bgmNames
	if len(names[0]) == 0 {
		names[0] = []byte(encodeText(s.bgmName))
	}
	var audio []byte
	for _, name := range names {
		audio = binary.LittleEndian.AppendUint32(audio, uint32(len(name)))
		audio = append(audio, name...)
	}
	audio = binary.LittleEndian.AppendUint32(audio, 0)
	for _, ch := range s.nativeSE {
		if len(ch.name) == 0 {
			audio = append(audio, 0)
		} else {
			audio = append(audio, 1)
			audio = binary.LittleEndian.AppendUint32(audio, uint32(len(ch.name)))
			audio = append(audio, ch.name...)
			audio = append(audio, byte(nativeBool(ch.loop)))
			audio = binary.LittleEndian.AppendUint32(audio, uint32(ch.volume))
			audio = append(audio, byte(nativeBool(ch.flag)))
		}
		audio = append(audio, nativeWords(100, 0)...)
	}
	return append(audio, 0, 0, 0, 0)
}
