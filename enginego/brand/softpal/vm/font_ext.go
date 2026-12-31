package vm

import (
	"sort"

	"kizuna/enginego/brand/softpal/gfx"
)

// ConfigureFonts loads the startup resources and applies the display fields
// before script startup. A missing optional font keeps host glyph fallback.
func (m *Machine) ConfigureFonts(a *Assets) {
	m.Font.outline = a.OutlineFont
	sections := make([]string,0,len(a.SystemINI))
	for section := range a.SystemINI { sections=append(sections,section) }
	sort.Strings(sections)
	add, ex := "default_font","font_ex"
	for _, section:=range sections {
		fields:=a.SystemINI[section]
		if v,ok:=fields.Get("def_font_type");ok { n,_:=v.AsInt(); m.Font.Type=int32(n) }
		if v,ok:=fields.Get("def_font_effect");ok { n,_:=v.AsInt(); m.Font.Effect=int32(n) }
		if v,ok:=fields.Get("add_fontname");ok { add,_=v.AsStr() }
		if v,ok:=fields.Get("ex_fontname");ok { ex,_=v.AsStr() }
	}
	m.Font.Registered = a.Registered
	m.loadBitmapFont(add,a)
	m.Font.ExName = ex
}

func (m *Machine) loadBitmapFont(name string, a *Assets) bool {
	if name=="" || a.OpenResource==nil { return false }
	for _, suffix:=range [...]string{"",".dat"} {
		raw,err:=a.OpenResource(name+suffix)
		if err!=nil { continue }
		font,err:=gfx.ParseBitmapFont(raw,a.NLS)
		if err!=nil { return false }
		m.Font.bitmap,m.Font.AddName=font,name
		m.Font.BitmapRevision++
		m.History.cache=nil
		return true
	}
	return false
}

func (m *Machine) RestoreFontResources(a *Assets) {
	m.Font.bitmap = nil
	m.Font.outline = a.OutlineFont
	m.loadBitmapFont(m.Font.AddName,a)
}

func (m *Machine) fontExt(index uint16, a *Assets) (Outcome, bool) {
	switch index {
	case 15, 20:
		args:=m.popArgs(1)
		if len(args)!=1 { return blockOutcome(), true }
		name,_:=m.resolveResourceString(args[0],a)
		if index==15 { m.loadBitmapFont(name,a) } else { m.Font.ExName=name }
		m.Text.Dirty=true
		return valueOutcome(1),true
	case 16:
		m.Font.bitmap,m.Font.AddName=nil,""
		m.Font.BitmapRevision++
		m.History.cache=nil
		m.Text.Dirty=true
		return valueOutcome(1),true
	case 19:
		args:=m.popArgs(2)
		if len(args)!=2 { return blockOutcome(),true }
		m.Text.Color,m.Text.EffectColor=uint32(args[0]),uint32(args[1])
		m.textLayout()
		return valueOutcome(1),true
	case 27:
		args:=m.popArgs(1)
		if len(args)!=1 { return blockOutcome(),true }
		old:=m.Font.Size
		m.Font.Size=max(1,int32(uint16(args[0])))
		m.textLayout()
		return valueOutcome(old),true
	case 28:
		return valueOutcome(m.Font.Size),true
	case 29:
		return valueOutcome(m.Font.Type),true
	case 30:
		args:=m.popArgs(1)
		if len(args)!=1 { return blockOutcome(),true }
		m.Font.Effect=args[0]
		return valueOutcome(1),true
	case 31:
		return valueOutcome(m.Font.Effect),true
	case 55:
		return valueOutcome(int32(m.Text.Color)),true
	}
	return Outcome{},false
}
