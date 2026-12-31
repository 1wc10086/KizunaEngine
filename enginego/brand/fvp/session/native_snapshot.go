package session

import (
	"fmt"
	"math"
	"math/bits"

	res "kizuna/enginego/brand/fvp/resource"
	rf "kizuna/enginego/brand/fvp/rfvpsave"
	vm "kizuna/enginego/brand/fvp/script"
)

func toRFValue(v valueDTO) rf.Value {
	out := rf.Value{Kind: uint32(v.Kind), Int: v.Int, Float: v.Float, Text: v.Str, Addr: v.ConstAddr}
	if t := v.Table; t != nil {
		out.Table = rf.Table{Entries: make(map[uint32]rf.Value, len(t.Entries)), Count: t.Count, Next: t.NextIndex}
		for k, item := range t.Entries {
			out.Table.Entries[k] = toRFValue(item)
		}
	}
	if v.HasFrame {
		addr := uint64(v.FrameRetAddr)
		if v.FrameRetAddr == math.MaxInt {
			addr = math.MaxUint64
		}
		out.Frame = rf.CallFrame{Base: uint64(v.FrameStackBase), Position: uint64(v.FrameStackPos), Return: addr, Args: uint64(v.FrameArgs)}
	}
	return out
}

func fromRFValue(v rf.Value) valueDTO {
	out := valueDTO{Kind: int32(v.Kind), Int: v.Int, Float: v.Float, Str: v.Text, ConstAddr: v.Addr}
	switch vm.ValueKind(v.Kind) {
	case vm.KindTable:
		t := v.Table
		out.Table = &tableDTO{Entries: make(map[uint32]valueDTO, len(t.Entries)), Count: t.Count, NextIndex: t.Next}
		for k, item := range t.Entries {
			out.Table.Entries[k] = fromRFValue(item)
		}
	case vm.KindSavedFrame:
		f := v.Frame
		out.HasFrame = true
		out.FrameStackBase, out.FrameStackPos, out.FrameArgs = int(f.Base), int(f.Position), int(f.Args)
		out.FrameRetAddr = int(f.Return)
		if f.Return == math.MaxUint64 {
			out.FrameRetAddr = math.MaxInt
		}
	}
	return out
}

func toRFValues(values []valueDTO) []rf.Value {
	out := make([]rf.Value, len(values))
	for i, v := range values {
		out[i] = toRFValue(v)
	}
	return out
}

func fromRFValues(values []rf.Value) []valueDTO {
	out := make([]valueDTO, len(values))
	for i, v := range values {
		out[i] = fromRFValue(v)
	}
	return out
}

func toRFPrim(p res.Prim) rf.Prim {
	return rf.Prim{
		Type: uint8(p.Type), Draw: p.Draw, Alpha: p.Alpha, Blend: p.Blend, Paused: p.Paused,
		Parent: p.Parent, Sprt: p.Sprt, Prev: p.PrevSibling, Next: p.NextSibling, First: p.FirstChild, Last: p.LastChild,
		X: p.X, Y: p.Y, W: p.W, H: p.H, U: p.U, V: p.V, OpX: p.OpX, OpY: p.OpY,
		Rotation: p.Rotation, FactorX: p.FactorX, FactorY: p.FactorY, Texture: p.TextureID,
		Z: p.Z, Tile: p.Tile, TextIndex: p.TextIndex, Attr: p.Attr,
	}
}

func fromRFPrim(p rf.Prim) res.Prim {
	return res.Prim{
		Type: res.PrimType(p.Type), Draw: p.Draw, Alpha: p.Alpha, Blend: p.Blend, Paused: p.Paused,
		Parent: p.Parent, Sprt: p.Sprt, PrevSibling: p.Prev, NextSibling: p.Next, FirstChild: p.First, LastChild: p.Last,
		X: p.X, Y: p.Y, W: p.W, H: p.H, U: p.U, V: p.V, OpX: p.OpX, OpY: p.OpY,
		Rotation: p.Rotation, FactorX: p.FactorX, FactorY: p.FactorY, TextureID: p.Texture,
		Z: p.Z, Tile: p.Tile, TextIndex: p.TextIndex, Attr: p.Attr,
	}
}

func toRFGraph(id uint16, g res.GraphSnapshot) rf.Graph {
	out := rf.Graph{ID: id, R: uint8(g.R), G: uint8(g.G), B: uint8(g.B), Ready: g.TextureReady, Path: g.Path,
		OffsetX: g.OffsetX, OffsetY: g.OffsetY, W: g.W, H: g.H, U: g.U, V: g.V,
		DisplayW: g.DisplayW, DisplayH: g.DisplayH, LoadKind: uint32(g.LoadKind)}
	if len(g.RGBA) != 0 {
		out.Pixels = &g.RGBA
	}
	return out
}

func fromRFGraph(g rf.Graph) res.GraphSnapshot {
	out := res.GraphSnapshot{Path: g.Path, U: g.U, V: g.V, W: g.W, H: g.H,
		OffsetX: g.OffsetX, OffsetY: g.OffsetY, R: int16(g.R), G: int16(g.G), B: int16(g.B),
		TextureReady: g.Ready, DisplayW: g.DisplayW, DisplayH: g.DisplayH, LoadKind: res.GraphBuffLoadKind(g.LoadKind)}
	if g.Pixels != nil && uint64(g.W)*uint64(g.H)*4 == uint64(len(*g.Pixels)) {
		out.RGBA = *g.Pixels
	}
	return out
}

func colorToRF(argb uint32) rf.Color {
	c := res.ColorItemFromUint32(argb)
	return rf.Color(c)
}

func colorFromRF(c rf.Color) uint32 { return res.ColorItem(c).Uint32() }

func toRFText(t res.TextSnapshot) rf.TextItem {
	style := t.Style
	out := rf.TextItem{OffsetX: uint16(t.OffsetX), OffsetY: uint16(t.OffsetY),
		TextContent: t.LastPrintText, ContentText: t.ContentText, Font: style.FontIndex, RubyFont: t.FontIdx2,
		Size: uint8(style.Size), RubySize: uint8(t.Size2), Outline: uint8(style.OutlineSize), RubyOutline: uint8(t.OutlineSize2), Shadow: uint8(style.ShadowDist),
		Color: colorToRF(style.Color1), Stroke: colorToRF(style.Color2), Shade: colorToRF(style.Color3),
		SpecialMode: t.SpecialUnitMode, RubyMode: t.RubyTextMode, WaitMode: t.WaitControlMode,
		LineGap: int16(style.VerticalSpace), MainGap: int16(style.HorizontalSpace), LineStart: uint16(t.LineStartX), WrapReserve: uint16(t.WrapReserveRight),
		RubyExtra: int16(t.RubyExtraY), RubyGap: int16(t.RubyGapX), Skip: t.SkipMode, Suspended: t.Suspend,
		X: uint16(t.PosX), Y: uint16(t.PosY), W: uint16(t.W), H: uint16(t.H), Speed: style.Speed,
		Loaded: t.Loaded, Dirty: true, Elapsed: t.ElapsedMS, Visible: uint64(max(0, t.VisibleCols)),
		NextWait: uint64(t.NextWaitIndex), PendingMS: t.PendingWaitMS, PendingSpecial: t.PendingSpecialWait}
	for _, c := range t.LineHeadForbiddenChars {
		out.Forbidden = append(out.Forbidden, rf.Char(c))
	}
	var columns uint64
	for i, advance := range t.UnitCols {
		for len(out.Waits) < len(t.WaitPoints) && t.WaitPoints[len(out.Waits)].Pos == i {
			out.Waits = append(out.Waits, rf.TextWait{Column: columns, MS: t.WaitPoints[len(out.Waits)].MS})
		}
		columns += uint64(max(advance, 0))
	}
	for len(out.Waits) < len(t.WaitPoints) {
		out.Waits = append(out.Waits, rf.TextWait{Column: columns, MS: t.WaitPoints[len(out.Waits)].MS})
	}
	out.Total = columns
	return out
}

func fromRFText(t rf.TextItem, gaiji *res.GaijiManager, measure res.TextMetrics) res.TextSnapshot {
	tm := res.NewTextManager()
	tm.SetGaijiManager(gaiji)
	tm.Measure = measure
	tm.SetBuff(int32(t.W), int32(t.H))
	snap := tm.CaptureSnapshot()
	snap.Style = res.TextStyle{FontIndex: t.Font, Size: int32(t.Size),
		Color1: colorFromRF(t.Color), Color2: colorFromRF(t.Stroke), Color3: colorFromRF(t.Shade),
		HorizontalSpace: int32(t.MainGap), VerticalSpace: int32(t.LineGap), ShadowDist: int32(t.Shadow), OutlineSize: int32(t.Outline),
		Speed: t.Speed, Skip: t.Skip != 0}
	snap.OffsetX, snap.OffsetY = int32(t.OffsetX), int32(t.OffsetY)
	snap.PosX, snap.PosY, snap.Loaded = int32(t.X), int32(t.Y), t.Loaded
	snap.FontIdx2, snap.Size2, snap.OutlineSize2 = t.RubyFont, int32(t.RubySize), int32(t.RubyOutline)
	snap.LineStartX, snap.WrapReserveRight = int32(t.LineStart), int32(t.WrapReserve)
	snap.RubyGapX, snap.RubyExtraY = int32(t.RubyGap), int32(t.RubyExtra)
	snap.SpecialUnitMode, snap.RubyTextMode, snap.WaitControlMode = t.SpecialMode, t.RubyMode, t.WaitMode
	snap.SkipMode, snap.Suspend = t.Skip, t.Suspended
	forbidden := make([]rune, len(t.Forbidden))
	for i, c := range t.Forbidden {
		forbidden[i] = rune(c)
	}
	snap.LineHeadForbiddenChars = string(forbidden)
	tm.RestoreSnapshot(snap)
	if !t.Loaded {
		return snap
	}
	content := t.TextContent
	if content == "" {
		content = t.ContentText
	}
	tm.Print(content)
	snap = tm.CaptureSnapshot()
	snap.VisibleRunes, snap.VisibleCols = 0, 0
	for _, advance := range snap.UnitCols {
		cols := snap.VisibleCols + int64(advance)
		if t.Visible < t.Total && uint64(cols) > t.Visible {
			break
		}
		snap.VisibleCols = cols
		snap.VisibleRunes++
	}
	snap.NextWaitIndex = int(min(t.NextWait, uint64(len(snap.WaitPoints))))
	snap.PendingWaitMS, snap.PendingSpecialWait, snap.ElapsedMS = t.PendingMS, t.PendingSpecial, t.Elapsed
	return snap
}

const readBitmapWords = 0x800000 / 32

func readBitmap(addrs []uint32) []uint32 {
	bitmap := make([]uint32, readBitmapWords)
	for _, addr := range addrs {
		if addr < 0x800000 {
			bitmap[addr/32] |= 1 << (addr % 32)
		}
	}
	return bitmap
}

func readAddresses(bitmap []uint32) []uint32 {
	var result []uint32
	for i, word := range bitmap {
		for word != 0 {
			bit := uint32(bits.TrailingZeros32(word))
			result = append(result, uint32(i)*32+bit)
			word &^= 1 << bit
		}
	}
	return result
}

func (s *Session) nativeSnapshot(snap snapshotDTO) rf.Slot {
	state := rf.Slot{Version: 1, Globals: toRFValues(snap.GlobalsNonVolatile)}
	m := &state.Motion
	m.Prims.Root = uint16(snap.CustomRootID)
	for _, prim := range snap.Prims {
		m.Prims.Items = append(m.Prims.Items, toRFPrim(prim.Prim))
	}
	for _, color := range snap.Colors {
		m.Colors = append(m.Colors, rf.Color(color))
	}
	for _, graph := range snap.Graphs {
		if graph.Snapshot != nil && graph.Index < 4063 {
			m.Graphs = append(m.Graphs, toRFGraph(uint16(graph.Index), *graph.Snapshot))
		}
	}
	m.Texts.Items = make([]rf.TextItem, 32)
	for _, text := range snap.TextSlots {
		m.Texts.Items[text.Index] = toRFText(text.Snapshot)
	}
	m.Texts.Read = readBitmap(snap.ReadedText)
	if p := snap.Parts; p != nil {
		m.Parts.Pool, m.Parts.Current = p.Pool, p.CurrentID
		for _, item := range p.Items {
			m.Parts.Items = append(m.Parts.Items, rf.Part(item))
		}
		for _, motion := range p.Motions {
			m.Parts.Motions = append(m.Parts.Motions, rf.PartMotion(motion))
		}
	}
	for _, g := range snap.Gaiji {
		m.Gaiji = append(m.Gaiji, rf.Gaiji{Key: g.Key, Size: g.Size, Texture: toRFGraph(0, g.Texture)})
	}
	if d := snap.Dissolve1; d != nil {
		m.Dissolve = rf.Dissolve{Kind: uint8(d.Type), Color: uint32(d.ColorID), Duration: d.DurationMS,
			Elapsed: d.ElapsedMS, Alpha: d.Alpha}
	}
	if snap.MaskPrim != nil {
		m.Dissolve.Prim = toRFPrim(*snap.MaskPrim)
	}
	if mask := s.world.Motion.DissolveMask; mask != nil {
		m.Dissolve.Mask = toRFGraph(0, mask.CaptureSnapshot())
	}
	if d := snap.Dissolve2; d != nil {
		m.Overlay = rf.Overlay{Mode: d.Mode, Color: d.ColorID, Duration: d.DurationMS,
			Elapsed: d.ElapsedMS, Alpha: d.Alpha, Pending: d.PendingFadeOut}
	}
	state.Audio.BGMVersion, state.Audio.SoundVersion = 1, 1
	for _, t := range snap.AudioTracks {
		track := rf.AudioSlot{Type: &t.Type, Volume: float32(t.Volume), Playing: t.Playing, Repeat: t.Loop, Pan: 0.5, Muted: t.Muted}
		if t.Path != "" {
			track.Path = &t.Path
		}
		if t.HasPan {
			track.Pan = float32(t.Pan)
		}
		if t.IsBGM {
			state.Audio.BGM = append(state.Audio.BGM, rf.BGM{Slot: uint8(t.Key - 10000), Track: track})
		} else {
			state.Audio.Sounds = append(state.Audio.Sounds, rf.Sound{Slot: uint16(t.Key), Track: track})
		}
	}
	state.Threads = rf.Threads{Current: snap.CurrentThreadID, Break: snap.BreakAll}
	for _, c := range snap.Threads {
		state.Threads.Contexts = append(state.Threads.Contexts, rf.Context{ID: c.ID, Stack: toRFValues(c.Stack),
			Cursor: uint64(c.Cursor), Position: uint64(c.StackPos), Base: uint64(c.StackBase), Start: c.StartAddr,
			Result: toRFValue(c.ReturnValue), State: c.State, Wait: c.WaitMS, Sleep: c.SleepMS, Exit: c.ShouldExit, Break: c.ShouldBreak})
	}
	return state
}

func (s *Session) importedSnapshot(h rf.Header, state rf.Slot) (snapshotDTO, error) {
	w := s.world
	m := state.Motion
	if len(m.Prims.Items) > 4096 || len(m.Prims.IDs) != 0 && len(m.Prims.IDs) != len(m.Prims.Items) ||
		len(state.Threads.Contexts) > 32 || state.Threads.Current >= 32 || len(m.Texts.Items) > 32 {
		return snapshotDTO{}, fmt.Errorf("fvp: invalid rfvp state dimensions")
	}
	t := snapshotDTO{Title: h.Title, SceneTitle: h.Scene, Content: h.Content, GlobalsNonVolatile: fromRFValues(state.Globals),
		ThumbW: w.ThumbW, ThumbH: w.ThumbH, FontCurrentID: w.FontCurrentID, RenderFlag: w.RenderFlag, CursorIndex: w.CursorIndex,
		HasCustomRoot: m.Prims.Root != 0, CustomRootID: int32(m.Prims.Root),
		CurrentThreadID: state.Threads.Current, BreakAll: state.Threads.Break, ReadedText: readAddresses(m.Texts.Read)}
	for i, p := range m.Prims.Items {
		id := i
		if len(m.Prims.IDs) != 0 {
			id = int(m.Prims.IDs[i])
		}
		if id < 4096 {
			t.Prims = append(t.Prims, primDTO{Index: int32(id), Prim: fromRFPrim(p)})
		}
	}
	for _, c := range m.Colors {
		t.Colors = append(t.Colors, colorDTO(c))
	}
	for _, g := range m.Graphs {
		if g.ID < 4063 {
			snap := fromRFGraph(g)
			t.Graphs = append(t.Graphs, graphDTO{Index: int(g.ID), Snapshot: &snap})
		}
	}
	parts := &res.PartsManagerSnapshot{Pool: m.Parts.Pool, CurrentID: m.Parts.Current}
	for _, p := range m.Parts.Items {
		parts.Items = append(parts.Items, res.PartsItemSnapshot(p))
	}
	for _, p := range m.Parts.Motions {
		parts.Motions = append(parts.Motions, res.PartsMotionSnapshot(p))
	}
	t.Parts = parts
	for _, g := range m.Gaiji {
		t.Gaiji = append(t.Gaiji, res.GaijiSnapshotEntry{Key: g.Key, Size: g.Size, Texture: fromRFGraph(g.Texture)})
	}
	d := m.Dissolve
	t.Dissolve1 = &res.DissolveSnapshot{Type: int(d.Kind), ColorID: int32(d.Color), DurationMS: d.Duration, ElapsedMS: d.Elapsed, Alpha: d.Alpha}
	t.DissolveMaskPath = d.Mask.Path
	mask := fromRFPrim(d.Prim)
	t.MaskPrim = &mask
	o := m.Overlay
	t.Dissolve2 = &res.Dissolve2Snapshot{Mode: o.Mode, ColorID: o.Color, DurationMS: o.Duration, ElapsedMS: o.Elapsed,
		Alpha: o.Alpha, PendingFadeOut: o.Pending}
	for i, item := range m.Texts.Items {
		text := fromRFText(item, w.Gaiji, w.Texts[i].Measure)
		t.TextSlots = append(t.TextSlots, textSlotDTO{Index: int32(i), Snapshot: text})
		if text.Loaded && text.ContentText != "" {
			t.CurrentTextSlot = int32(i)
		}
	}
	track := func(key int32, bgm bool, a rf.AudioSlot) {
		v := trackDTO{Key: key, IsBGM: bgm, Volume: float64(a.Volume), Playing: a.Playing,
			Pan: float64(a.Pan), HasPan: true, Loop: a.Repeat, HasLoop: true, Muted: a.Muted}
		if a.Path != nil {
			v.Path = *a.Path
		}
		if a.Type != nil {
			v.Type = *a.Type
		}
		t.AudioTracks = append(t.AudioTracks, v)
	}
	for _, a := range state.Audio.BGM {
		track(10000+int32(a.Slot), true, a.Track)
	}
	for _, a := range state.Audio.Sounds {
		track(int32(a.Slot), false, a.Track)
	}
	for _, c := range state.Threads.Contexts {
		if c.ID >= 32 || len(c.Stack) > vm.MaxStack || c.Base > vm.MaxStack || c.Position > vm.MaxStack ||
			c.Base+c.Position > vm.MaxStack || c.State != 0 && c.Cursor >= uint64(s.parser.SysDescOffset) {
			return snapshotDTO{}, fmt.Errorf("fvp: invalid restored context %d", c.ID)
		}
		t.Threads = append(t.Threads, ctxDTO{ID: c.ID, Stack: fromRFValues(c.Stack), Cursor: int(c.Cursor),
			StackPos: int(c.Position), StackBase: int(c.Base), StartAddr: c.Start, ReturnValue: fromRFValue(c.Result),
			State: c.State, WaitMS: c.Wait, SleepMS: c.Sleep, ShouldExit: c.Exit, ShouldBreak: c.Break})
	}
	return t, nil
}
