// CSP1 原生和 cmvs-rs 扩展快照共用同一个恢复模型。
package session

import (
	"encoding/binary"
	"fmt"

	"kizuna/enginego/brand/cmvs/format"
)

func (s *Session) loadNativeCVNS(fileNumber int, raw []byte) error {
	file, err := format.DecodeCsv2Save(raw, format.SaveFamilyCVNS)
	if err != nil {
		return err
	}
	starts := s.persistentStarts()
	expected := format.CvnsStarts{Bit: starts.Bit, Integer: starts.Integer, String: starts.String}
	var saved *format.CvnsSnapshot
	if format.HasCmvsRsRecords(file.Snapshot) {
		saved, _, err = format.ParseCvnsSnapshot(file.Snapshot)
	} else {
		if string(raw[:4]) != "CSP1" || binary.LittleEndian.Uint16(raw[544:]) != 3 {
			return fmt.Errorf("cmvs: unsupported original CSP version")
		}
		settings := format.CvnsMessageSettings{TextShadow: s.cvnsMessages.TextShadow,
			ReadSkip: s.cvnsMessages.ReadSkip, AutoSkip: s.cvnsMessages.AutoSkip}
		saved, err = format.ParseNativeCvnsSnapshot(format.CvnsNativeSave{Snapshot: file.Snapshot, ScriptImage: file.ScriptImage},
			expected, settings, [2]int32{int32(s.screenW), int32(s.screenH)})
	}
	if err != nil {
		return err
	}
	state := s.state.Clone()
	if err := saved.Variables.ApplyToState(state, expected); err != nil {
		return err
	}
	for i, value := range saved.SystemResults {
		if i < 7 {
			if err := state.SetSystemInteger(uint32(i), value); err != nil {
				return err
			}
		} else if err := state.SetSystemFloatBits(uint32(i), value); err != nil {
			return err
		}
	}
	main, err := format.ScriptFromMemoryImage(file.ScriptImage)
	if err != nil {
		return err
	}
	if len(main.Data) != len(saved.ScriptData) || saved.ActiveSlot >= 4 ||
		saved.StackPointer > uint32(len(saved.Stack)) || saved.FrameDepth >= 64 {
		return fmt.Errorf("cmvs: invalid native CSP script or stack state")
	}
	copy(main.Data, saved.ScriptData)
	image := &format.VmSnapshot{MainScript: main, ScriptNames: saved.ScriptNames, ScriptSizes: saved.ScriptSizes,
		ActiveSlot: uint8(saved.ActiveSlot), PC: saved.Pc, RepeatCount: saved.RepeatCount,
		StackPointer: int(saved.StackPointer), FrameDepth: int(saved.FrameDepth), Frames: saved.Frames, Stack: saved.Stack}
	machines, err := s.nativeSaveMachines(image, state)
	if err != nil {
		return err
	}
	budget := format.RestorePixels
	scene, err := s.restoreCVNSScene(saved, &budget)
	if err != nil {
		return err
	}
	messages, texts, err := s.restoreCVNSMessages(saved, &budget)
	if err != nil {
		return err
	}
	callbacks, auto, err := s.nativeSaveCallbacks(saved.Callbacks)
	if err != nil {
		return err
	}
	active, callers, err := prepareNativeLoadCallback(&machines, int(saved.ActiveSlot), callbacks[29])
	if err != nil {
		return err
	}
	history, err := readNativeHistory(saved.History)
	if err != nil {
		return err
	}
	var thumbnail *format.Image
	if len(file.Auxiliary) != 0 {
		thumbnail, err = decodeSaveThumbnailBMP(file.Auxiliary)
		if err != nil {
			return err
		}
	}
	names, channels, err := decodeCVNSAudio(saved.Audio)
	if err != nil {
		return err
	}
	audio, err := s.prepareNativeAudio(names, channels)
	if err != nil {
		return err
	}
	if err := s.backupCheckpointBeforeLoad(fileNumber); err != nil {
		return err
	}
	s.stopHostMovie()
	s.stopNativeMovie()
	s.nativeScenes = [3]*nativeMovie{}
	s.installNativeAudio(names, channels, audio)
	s.state, s.machines = state, machines
	s.machineName = saved.ScriptNames
	s.curSlot, s.crossCalls = active, callers
	s.scene, s.message = newSceneState(), newMessageState()
	s.cvns, s.cvnsMessages, s.cvnsTexts = scene, messages, texts
	s.history, s.timers = history, saved.Timers
	s.callbacks, s.cbAutoOn, s.armed = callbacks, auto, [64]bool{}
	s.buttons, s.seqState = newButtonState(), newSequenceState()
	s.effects = nil
	s.auxiliary = auxTextHost2{}
	s.dialogPending, s.namePending = nil, nil
	s.popupEnabled, s.secondSaveGroup = saved.Popup != 0, true
	s.saveTitleText = string(saved.SaveTitle)
	s.sceneTitle = append([]byte(nil), saved.SceneTitle...)
	s.saveHeaderWords = [3]uint32{binary.LittleEndian.Uint32(raw[528:]), binary.LittleEndian.Uint32(raw[532:]), binary.LittleEndian.Uint32(raw[536:])}
	s.saveThumbnail, s.scriptCheckpoint = thumbnail, loadedCheckpoint(raw, file)
	s.captureRequested, s.screenCapture = false, nil
	s.finished, s.quit, s.lastErr = false, false, ""
	s.beatDirty()
	return nil
}

func (s *Session) restoreCVNSLayer(saved *format.SavedCvnsLayer, budget *int) (*cvnsSceneImageLayer, error) {
	if saved == nil {
		return nil, nil
	}
	source := saved.Source
	var pixels *format.Image
	var err error
	switch source.Kind {
	case format.CvnsPixelsAsset:
		if source.Frame != nil {
			pixels, err = s.cvnsSceneLoadFrame(source.Name, int(*source.Frame))
		} else if len(source.Part) != 0 {
			pixels, err = s.cvnsSceneLoadPart(source.Name, source.Part)
		} else {
			pixels, err = s.cvnsSceneLoad(source.Name)
		}
	case format.CvnsPixelsBlankFill, format.CvnsPixelsRawLzss:
		size := uint64(source.Width) * uint64(source.Height) * 4
		if size == 0 || size > 64<<20 || size > uint64(*budget) {
			return nil, fmt.Errorf("cmvs: CSP image exceeds restore budget")
		}
		var rgba []byte
		if source.Kind == format.CvnsPixelsRawLzss {
			rgba, err = format.LZSSDecode(source.Packed, int(size))
		} else {
			rgba = make([]byte, int(size))
			for i := 0; i < len(rgba); i += 4 {
				rgba[i], rgba[i+1], rgba[i+2], rgba[i+3] = byte(source.Color>>16), byte(source.Color>>8), byte(source.Color), 255
			}
		}
		pixels = &format.Image{W: int(source.Width), H: int(source.Height), RGBA: rgba}
	default:
		return nil, fmt.Errorf("cmvs: invalid CSP image source")
	}
	if err != nil {
		return nil, err
	}
	if pixels == nil || len(pixels.RGBA) > *budget {
		return nil, fmt.Errorf("cmvs: CSP image exceeds restore budget")
	}
	*budget -= len(pixels.RGBA)
	layer := cvnsSceneNewImageLayer(source.Name, source.Part, pixels, saved.Dx, saved.Dy, saved.UseAlpha)
	if source.Frame != nil {
		layer.Frame, layer.HasFrame = *source.Frame, true
	}
	layer.HasFill = source.Kind == format.CvnsPixelsBlankFill
	layer.FillColor = source.Color
	layer.Captured = source.Kind == format.CvnsPixelsRawLzss
	if saved.FilterMode != 0 {
		if err := cvnsSceneApplyFilter(layer, saved.FilterMode, saved.FilterArg); err != nil {
			return nil, err
		}
	}
	if saved.Monochrome != 0xffffff {
		cvnsSceneApplyMonochrome(layer, saved.Monochrome)
	}
	if saved.HslFrom >= 0 && saved.HslTo >= 0 {
		cvnsSceneApplyHSLTint(layer, uint32(saved.HslFrom), uint32(saved.HslTo))
	}
	if saved.RgbMul >= 0 {
		cvnsSceneApplyRGBMul(layer, uint32(saved.RgbMul))
	}
	return layer, nil
}

func restoreCVNSSprite(saved *format.CvnsSprite) *cvnsSceneSprite {
	if saved == nil {
		return nil
	}
	out := &cvnsSceneSprite{Kind: cvnsSceneSpriteKind(saved.Kind.Kind), SolidColor: saved.Kind.Color,
		Visible: saved.Visible, FinishedDelete: saved.FinishedDelete, Dirty: saved.Dirty, ImageSlot: saved.ImageSlot,
		SrcRect: saved.SrcRect, X: saved.X, Y: saved.Y, W: saved.W, H: saved.H,
		OriginX: saved.OriginX, OriginY: saved.OriginY, ScaleX: saved.ScaleX, ScaleY: saved.ScaleY,
		Rotation: saved.Rotation, Z: saved.Z, BlendMode: saved.BlendMode, ColorStrength: saved.ColorStrength,
		Color: saved.Color, Alpha: saved.Alpha, Flags: saved.Flags, MaskMode: saved.MaskMode, Playlists: saved.Playlists}
	for i, f := range saved.Frames {
		if i >= len(out.Frames) {
			break
		}
		out.Frames[i] = cvnsSceneAnimFrame{ImageSlot: f.ImageSlot, SX: f.Sx, SY: f.Sy, SW: f.Sw, SH: f.Sh, OX: f.Ox, OY: f.Oy,
			DurationMS: f.DurationMs, NextFrame: f.NextFrame}
	}
	if a := saved.Anim; a != nil {
		out.Anim = &cvnsSceneSpriteAnim{Track: a.Track, CurrentFrame: a.CurrentFrame, RemainingMS: a.RemainingMs}
	}
	if m := saved.MoveTween; m != nil {
		out.MoveTween = &cvnsSceneMoveTween{Active: m.Active, StartX: m.StartX, StartY: m.StartY, StartAlpha: m.StartAlpha,
			DstX: m.DstX, DstY: m.DstY, CtrlX: m.CtrlX, CtrlY: m.CtrlY, DstAlpha: m.DstAlpha, Flags: m.Flags,
			DurationMS: m.DurationMs, ElapsedMS: m.ElapsedMs, DelayMS: m.DelayMs}
	}
	if c := saved.Curtain; c != nil {
		out.Curtain = &cvnsSceneCurtain{Mode: c.Mode, DeleteOnFinish: c.DeleteOnFinish, Cols: c.Cols, Rows: c.Rows, IntervalMS: c.IntervalMs,
			Steps: c.Steps, BandSize: c.BandSize, DelayStep: c.DelayStep, Speed: c.Speed, ElapsedMS: c.ElapsedMs, WavePhase: c.WavePhase}
		for _, t := range c.Tiles {
			out.Curtain.Tiles = append(out.Curtain.Tiles, cvnsSceneCurtainTile{SX: t.Sx, SY: t.Sy, EX: t.Ex, EY: t.Ey, DX: t.Dx, DY: t.Dy, Alpha: t.Alpha})
		}
	}
	return out
}

func (s *Session) restoreCVNSScene(saved *format.CvnsSnapshot, budget *int) (*cvnsSceneState, error) {
	scene := cvnsSceneNewState()
	scene.ClearColor, scene.BackdropEnabled = saved.ClearColor, !saved.BackdropDisabled
	if saved.LayerFadeAlpha != nil {
		scene.LayerFadeAlpha = *saved.LayerFadeAlpha
	}
	scene.CGSeen = saved.CgSeen
	for slot, image := range saved.Images {
		if int(slot) >= len(scene.Images) {
			return nil, fmt.Errorf("cmvs: invalid CSP image slot")
		}
		buf := &cvnsSceneImageBuffer{}
		for i, layer := range image.Layers {
			if i >= len(buf.Layers) {
				return nil, fmt.Errorf("cmvs: invalid CSP image layer")
			}
			var err error
			buf.Layers[i], err = s.restoreCVNSLayer(layer, budget)
			if err != nil {
				return nil, err
			}
		}
		if image.HasComposite {
			if _, err := buf.rebuildComposite(); err != nil {
				return nil, err
			}
		}
		if mask := image.Mask; mask != nil {
			if mask.Kind == format.CvnsMaskAsset {
				pixels, err := s.cvnsSceneLoad(mask.Name)
				if err != nil {
					return nil, err
				}
				buf.Mask = cvnsSceneMakeMask(mask.Name, pixels)
			} else {
				size := uint64(mask.Width) * uint64(mask.Height)
				if size > 64<<20 || size > uint64(*budget) {
					return nil, fmt.Errorf("cmvs: CSP mask exceeds restore budget")
				}
				data, err := format.LZSSDecode(mask.Packed, int(size))
				if err != nil {
					return nil, err
				}
				*budget -= len(data)
				buf.Mask = &cvnsSceneMaskLayer{Width: mask.Width, Height: mask.Height, Data: data}
			}
		}
		scene.Images[slot] = buf
	}
	for slot, sprite := range saved.Sprites {
		if int(slot) >= len(scene.Sprites) {
			return nil, fmt.Errorf("cmvs: invalid CSP sprite slot")
		}
		scene.Sprites[slot] = restoreCVNSSprite(&sprite)
	}
	if f := saved.Fade; f != nil {
		scene.Fade = &cvnsSceneFade{ToNormal: f.ToNormal, Color: f.Color, DurationMS: f.DurationMs, ElapsedMS: f.ElapsedMs}
	}
	if q := saved.Quake; q != nil {
		scene.Quake = &cvnsSceneQuake{Kind: q.Kind, Amplitude: q.Amplitude, IntervalMS: q.IntervalMs, Count: q.Count,
			Phase: q.Phase, Paused: q.Paused, ElapsedMS: q.ElapsedMs, StepCount: q.StepCount, OffsetX: q.OffsetX, OffsetY: q.OffsetY, rng: q.RNG()}
	}
	if m := saved.MaskTransition; m != nil {
		r, err := m.Restore(budget)
		if err != nil {
			return nil, err
		}
		scene.MaskTransition = &cvnsSceneMaskTransition{SpriteSlot: r.SpriteSlot, Reveal: r.Reveal, DurationMS: r.DurationMs,
			RampMS: r.RampMs, ElapsedMS: r.ElapsedMs, Width: r.Width, Height: r.Height, Mask: r.Mask, Thresholds: r.Thresholds}
	}
	return scene, nil
}

func restoreCVNSText(t *format.CvnsTextObject) *fontCellText {
	out := &fontCellText{Face: t.Face, Bold: t.Bold, RevisionAlpha: t.RevisionAlpha, ScaleBits: t.ScaleBits,
		LogicalSize: t.LogicalSize, Position: t.Position, Area: t.Area, Cursor: t.Cursor, RubyLines: t.RubyLines,
		LayoutScratch: t.LayoutScratch, GlyphSize: t.GlyphSize, Spacing: t.Spacing, Color: t.Color, DecorationColor: t.DecorationColor,
		OutlineMode: t.OutlineMode, GlyphParameter: t.GlyphParameter, Decoration: uint32(t.Decoration), Reveal: t.Reveal,
		CharDelay: t.CharDelay, Layer: t.Layer, Visible: t.Visible, Ruby: t.Ruby, RubyEveryLine: t.RubyEveryLine,
		RubySize: t.RubySize, RubySpacing: t.RubySpacing, GlyphCapacity: t.GlyphCapacity}
	if r := t.LineBreak; r != nil {
		out.LineBreak = &fontCellLineBreakRules{MaxOverflow: r.MaxOverflow, Hanging: r.Hanging, Inseparable: r.Inseparable}
	}
	for _, g := range t.Glyphs {
		out.Glyphs = append(out.Glyphs, fontCellGlyph{Face: g.Face, Bold: g.Bold, RevisionAlpha: g.RevisionAlpha, Code: g.Code,
			Position: g.Position, Size: g.Size, Colors: g.Colors, Gradient: g.Gradient, Outline: g.Outline,
			DelayMS: g.DelayMs, ElapsedMS: g.ElapsedMs, DurationMS: g.DurationMs, Active: g.Active, Shown: g.Shown,
			Opacity: g.Opacity, RevealMode: g.RevealMode, RevealWidth: g.RevealWidth})
	}
	return out
}

func (s *Session) restoreCVNSMessages(saved *format.CvnsSnapshot, budget *int) (cvnsMsgHost, [textObjects]*fontCellText, error) {
	host := cvnsMsgHost{TextShadow: saved.TextShadow, ReadSkip: saved.ReadSkip, AutoSkip: saved.AutoSkip,
		AutoWaitElapsedMS: saved.AutoWaitElapsedMs, ClickWaitElapsedMS: saved.ClickWaitElapsedMs}
	var texts [textObjects]*fontCellText
	for i, w := range saved.Windows {
		if int(i) >= len(host.Windows) {
			return host, texts, fmt.Errorf("cmvs: invalid CSP window")
		}
		host.Windows[i] = &cvnsMsgWindow{
			Position: w.Position, Size: w.Size, Area: w.Area, Cursor: w.Cursor,
			GlyphSize: w.GlyphSize, Spacing: w.Spacing, Face: w.Face, Colors: w.Colors,
			GradientDir: w.GradientDir, CharDelayMS: w.CharDelayMs, Reveal: w.Reveal,
			Kinsoku: w.Kinsoku, Visible: w.Visible, Z: w.Z, Ruby: w.Ruby,
			RubySize: w.RubySize, RubySpacing: w.RubySpacing, RubyAlways: w.RubyAlways,
		}
	}
	for i, t := range saved.Texts {
		if int(i) >= len(texts) {
			return host, texts, fmt.Errorf("cmvs: invalid CSP text slot")
		}
		texts[i] = restoreCVNSText(t)
	}
	for i, m := range saved.Messages {
		if int(i) >= len(host.Messages) {
			return host, texts, fmt.Errorf("cmvs: invalid CSP message slot")
		}
		msg := &cvnsMsgMessage{WinSlot: m.WinSlot, X: m.X, Y: m.Y, W: m.W, H: m.H, Visible: m.Visible, Paused: m.Paused,
			WaitCursorMode: m.WaitCursorMode, WaitCursorOffset: m.WaitCursorOffset, AttachedFlags: m.AttachedFlags, AttachedOffsets: m.AttachedOffsets}
		for j, l := range m.LocalImages {
			if l == nil {
				continue
			}
			if j >= len(msg.LocalImages) {
				return host, texts, fmt.Errorf("cmvs: invalid CSP local image slot")
			}
			layer, err := s.restoreCVNSLayer(l, budget)
			if err != nil {
				return host, texts, err
			}
			pixels := layer.activePixels()
			msg.LocalImages[j] = &cvnsMsgImageLayer{Name: layer.Name, Pixels: pixels.RGBA, Width: uint32(pixels.W), Height: uint32(pixels.H), UseAlpha: layer.UseAlpha}
		}
		for j, sp := range m.LocalSprites {
			if sp == nil {
				continue
			}
			if j >= len(msg.LocalSprites) {
				return host, texts, fmt.Errorf("cmvs: invalid CSP local sprite slot")
			}
			kind := cvnsMsgSpriteImage
			switch sp.Kind.Kind {
			case format.CvnsSpriteVideo:
				kind = cvnsMsgSpriteVideo
			case format.CvnsSpriteSolidRect:
				kind = cvnsMsgSpriteSolidRect
			}
			out := &cvnsMsgSprite{Visible: sp.Visible, FinishedDelete: sp.FinishedDelete, X: sp.X, Y: sp.Y, Z: sp.Z,
				W: sp.W, H: sp.H, OriginX: sp.OriginX, OriginY: sp.OriginY, Alpha: sp.Alpha,
				SrcRect: sp.SrcRect, BlendMode: uint32(sp.BlendMode), ScaleX: sp.ScaleX, ScaleY: sp.ScaleY, Rotation: sp.Rotation,
				Kind: kind, ImageSlot: sp.ImageSlot, Flags: sp.Flags, SolidColor: sp.Kind.Color, Dirty: sp.Dirty}
			for k, f := range sp.Frames {
				if k >= len(out.Frames) {
					break
				}
				out.Frames[k] = cvnsMsgAnimFrame{Next: f.NextFrame, DurationMS: f.DurationMs, ImageSlot: f.ImageSlot,
					SW: f.Sw, SH: f.Sh, SX: f.Sx, SY: f.Sy, OX: f.Ox, OY: f.Oy}
			}
			if a := sp.Anim; a != nil {
				out.Playing = true
				out.Frame = int(a.CurrentFrame)
				out.Playlist = int32(a.Track)
				if out.Frame >= 0 && out.Frame < len(out.Frames) {
					out.Elapsed = uint32(max(0, int32(out.Frames[out.Frame].DurationMS)-int32(a.RemainingMs)))
				}
			}
			msg.LocalSprites[j] = out
		}
		for j, b := range m.Buttons {
			if j >= len(msg.Buttons) {
				break
			}
			out := &msg.Buttons[j]
			out.Enabled, out.SpriteSlot, out.CurState, out.PrevState, out.Hit = b.Enabled, b.SpriteSlot, b.CurState, b.PrevState, b.Hit
			for k, st := range b.States {
				out.States[k] = cvnsMsgButtonState{ImageSlot: st.ImageSlot, SX: st.Sx, SY: st.Sy, SW: st.Sw, SH: st.Sh, DX: st.Dx, DY: st.Dy}
			}
		}
		msg.rebuildCachedObjects()
		host.Messages[i] = msg
	}
	return host, texts, nil
}
