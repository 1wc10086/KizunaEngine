package vm

import (
	"fmt"
	"math"

	"kizuna/enginego/brand/softpal/format"
)

// ImportKoikakeSave reconstructs the audited native checkpoint in a fresh
// machine. The session swaps it in only after every resource is resolved.
func ImportKoikakeSave(save format.NativeSave, assets *Assets) (*Machine, error) {
	length := uint64(assets.Script.Len())
	next := uint64(save.Header.ResumePC) + 12
	if next+4 > length {
		return nil, fmt.Errorf("softpal: native save resume PC 0x%x is outside Script.src", next)
	}
	m := Boot(assets.Script.EntryPC())
	m.Registered, m.Extended = assets.Registered, assets.Extended
	m.PC = uint32(next)
	m.Status.PC = m.PC
	m.LoadMemDat(assets.MemDat)
	m.ConfigureFonts(assets)
	copy(m.UserMem, save.User)
	m.Stack, m.ArgumentStack, m.ArgumentBase = save.Stack, save.Arguments, save.ArgumentBase
	for _, address := range save.Returns {
		if address < 0 || uint64(address)+4 > length {
			return nil, fmt.Errorf("softpal: native save return PC 0x%x is outside Script.src", address)
		}
		m.CallStack = append(m.CallStack, uint32(address))
	}
	m.Strings.slots, m.Strings.cursor = save.Strings, save.StringCursor
	for _, rec := range save.Sprites {
		sp, err := m.restoreNativeSprite(rec.Sprite, assets)
		if err != nil {
			return nil, err
		}
		m.Sprites.slots[rec.Slot] = sp
	}
	for group, pair := range save.ButtonGroups {
		record := m.buttonGroupState(group)
		record.NormalImage, record.HoverImage = pair[0], pair[1]
	}
	for _, rec := range save.Buttons {
		sp, err := m.restoreNativeSprite(rec.Sprite, assets)
		if err != nil {
			return nil, err
		}
		wrapper := rec.Sprite.Wrapper
		m.Buttons.Register(&Button{
			Group: rec.Group, Index: rec.Index, Asset: sp.Asset, Generation: sp.Generation,
			X: sp.X, Y: sp.Y, Priority: sp.Priority, Width: sp.CellWidth, Height: sp.CellHeight,
			Visible: sp.Visible, Enabled: true, Alpha: uint8(sp.Alpha), Flags: 1,
			GosubPoint: rec.Control[1], SliderOffset: max(wrapper[3], wrapper[4]),
			Solid: sp.Solid, Color: sp.Color, VisualScale: sp.ScaleX, VisualRotation: sp.RotZ,
		})
	}
	for _, sound := range save.Sounds {
		name := sound.Name
		if name == "" {
			name, _ = m.resolveResourceString(sound.Resource, assets)
		}
		if name != "" {
			m.setAudioSlot(sound.Group, sound.Slot, &AudioSlot{Asset: name, Loop: true, Volume: 100})
		}
	}
	for i := len(save.History)-1; i >= 0; i-- {
		record := save.History[i]
		m.History.Push(HistoryRecord{Name: record.Name, Body: record.Body, VoiceAsset: record.Voice})
	}
	if f := save.Window; f != nil {
		m.Text.Visible, m.Text.Initialized, m.Text.ShowWaitMark = true, true, true
		m.Text.Mode, m.Text.Alpha = f[1], save.WindowAlpha
		m.Text.InitArgs = [8]int32{f[1], f[7], f[6], f[5], f[4], f[3], f[2], f[0]}
		m.Text.LastTextPC = save.Header.ResumePC
		m.Font.Size = max(1, f[0])
		if len(save.History) != 0 {
			rec := save.History[0]
			m.Text.Name, m.Text.Body = rec.Name, rec.Body
			m.Text.LastTextValue = m.storeDynamicString(rec.Body)
			m.Text.Args = [4]int32{0, m.Text.LastTextValue, m.storeDynamicString(rec.Name), 0x0fffffff}
			m.textLayout()
		}
		m.CurrentWait = Wait{Kind: WaitClick}
		m.Status.Kind = StatusWaitClick
	}
	m.Save.Armed, m.Save.TitleText = true, save.Header.Title
	return m, nil
}

func (m *Machine) restoreNativeSprite(raw format.NativeSprite, assets *Assets) (*Sprite, error) {
	name := raw.Name
	if name == "" {
		name, _ = m.resolveResourceString(raw.Resource, assets)
	}
	if record, exists := assets.GraphicIndex.Lookup(name); exists && record.Image != "" {
		name = record.Image
	}
	info := raw.Info
	f := func(index int) float64 {
		return float64(math.Float32frombits(uint32(info[index])))
	}
	integer := func(index int) int32 {
		return int32(max(float64(minInt32), min(float64(maxInt32), f(index))))
	}
	color, solid := solidColorARGB(name)
	if solid {
		if info[7] <= 0 || info[8] <= 0 || int64(info[7])*int64(info[8]) > 4096*4096 {
			return nil, fmt.Errorf("softpal: native save has invalid solid surface size")
		}
	} else if assets.ImageLayout != nil {
		if _, ok := assets.ImageLayout(name); !ok {
			return nil, fmt.Errorf("softpal: native save sprite %q is unavailable", name)
		}
	}
	scale := int32(max(0, min(float64(maxInt32), f(14)*100)))
	sp := &Sprite{
		Asset: name, Generation: m.nextDrawable(), X: satAdd32(integer(2), info[5]), Y: satAdd32(integer(3), info[6]),
		Z: integer(4), Visible: info[0] != 0, Priority: satSub32(0, info[13]),
		Width: info[7], Height: info[8], CellWidth: info[9], CellHeight: info[10],
		CenterX: satSub32(0, info[11]), CenterY: satSub32(0, info[12]),
		ScaleX: scale, ScaleY: scale, RotX: integer(15), RotY: integer(16), RotZ: integer(17),
		RenderMode: info[18], Alpha: int32(uint32(info[1])>>24), TintSet: !solid,
		Color: uint32(info[1]), Rect: [4]int32{0, 0, info[9], info[10]},
	}
	if solid {
		sp.Solid, sp.Color = true, color
	}
	return sp, nil
}
