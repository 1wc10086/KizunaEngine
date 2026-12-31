package rt

import (
	"math"
	"strconv"
	"strings"

	"kizuna/enginego/brand/yuris/diag"
)

// 稳定 JSON 序列化（对应参考 yu-gfx/src/json.rs）。
//
// 不引入 serde/encoding-json：字段顺序固定、浮点格式固定、字节串按 \u00XX
// 转义。**同一 GfxFrame 两次序列化必须逐字节一致**（A3）；所有集合都用切片
// /有序映射，不存在散列表迭代序。
//
// 两种输出：
//   - ToJSON：完整契约（含全部图层状态快照）；
//   - ToDisplayJSON：显示列表（省略不可见层快照，附 layer_count）。

func escStr(out *strings.Builder, s string) {
	out.WriteByte('"')
	for _, ch := range s {
		switch ch {
		case '"':
			out.WriteString(`\"`)
		case '\\':
			out.WriteString(`\\`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		default:
			if ch < 0x20 {
				out.WriteString(escUnicode(uint32(ch)))
			} else {
				out.WriteRune(ch)
			}
		}
	}
	out.WriteByte('"')
}

func escBytes(out *strings.Builder, b []byte) {
	out.WriteByte('"')
	for _, x := range b {
		switch x {
		case '"':
			out.WriteString(`\"`)
		case '\\':
			out.WriteString(`\\`)
		case '\n':
			out.WriteString(`\n`)
		default:
			if x >= 0x20 && x <= 0x7E {
				out.WriteByte(x)
			} else {
				out.WriteString(escUnicode(uint32(x)))
			}
		}
	}
	out.WriteByte('"')
}

// escUnicode 输出 \uXXXX（小写，四位）。
func escUnicode(v uint32) string {
	const digits = "0123456789abcdef"
	var buf [6]byte
	buf[0] = '\\'
	buf[1] = 'u'
	for i := 0; i < 4; i++ {
		buf[5-i] = digits[(v>>(4*uint(i)))&0xF]
	}
	return string(buf[:])
}

// fmtF64 是稳定、合法 JSON 的浮点格式。
//
//   - NaN/±Inf 不是合法 JSON → 输出 "null"（值不可表示，不做数字谎报）；
//   - 整数值 128.0 输出 "128.0"（不是 1.3e2）；
//   - -0.0 保留符号；
//   - 其余用最短往返格式。
func fmtF64(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "null"
	}
	if v == 0 {
		if math.Signbit(v) {
			return "-0.0"
		}
		return "0.0"
	}
	if v == math.Trunc(v) && math.Abs(v) < 1e16 {
		return strconv.FormatFloat(v, 'f', 1, 64)
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

func widJSON(out *strings.Builder, id LayerID) { escBytes(out, id) }

func engineValueJSON(out *strings.Builder, v EngineValue) {
	switch v.Kind {
	case ValueInt:
		out.WriteString(`{"t":"int","v":`)
		out.WriteString(strconv.FormatInt(v.Int, 10))
		out.WriteByte('}')
	case ValueFloat:
		out.WriteString(`{"t":"flt","v":`)
		out.WriteString(fmtF64(v.Float))
		out.WriteByte('}')
	default:
		out.WriteString(`{"t":"str","v":`)
		escBytes(out, v.Str)
		out.WriteByte('}')
	}
}

func viewportJSON(out *strings.Builder, w, h int) {
	out.WriteString(`{"width":`)
	out.WriteString(strconv.Itoa(w))
	out.WriteString(`,"height":`)
	out.WriteString(strconv.Itoa(h))
	out.WriteByte('}')
}

func clearJSON(out *strings.Builder, c Clear) {
	out.WriteString(`{"rgba":[`)
	for i, ch := range c.RGBA {
		if i > 0 {
			out.WriteByte(',')
		}
		out.WriteString(strconv.Itoa(int(ch)))
	}
	out.WriteString(`],"source":`)
	escStr(out, c.Source.AsStr())
	out.WriteByte('}')
}

func sizeJSON(out *strings.Builder, s SizeU32) {
	out.WriteString(`{"width":`)
	out.WriteString(strconv.FormatUint(uint64(s.Width), 10))
	out.WriteString(`,"height":`)
	out.WriteString(strconv.FormatUint(uint64(s.Height), 10))
	out.WriteByte('}')
}

func optSizeJSON(out *strings.Builder, s *SizeU32) {
	if s == nil {
		out.WriteString("null")
		return
	}
	sizeJSON(out, *s)
}

func rectJSON(out *strings.Builder, r RectI) {
	out.WriteString(`{"x":`)
	out.WriteString(strconv.FormatInt(r.X, 10))
	out.WriteString(`,"y":`)
	out.WriteString(strconv.FormatInt(r.Y, 10))
	out.WriteString(`,"width":`)
	out.WriteString(strconv.FormatInt(r.Width, 10))
	out.WriteString(`,"height":`)
	out.WriteString(strconv.FormatInt(r.Height, 10))
	out.WriteByte('}')
}

func filterJSON(out *strings.Builder, f TextureFilter) {
	out.WriteString(`{"mag":`)
	escStr(out, f.Mag.AsStr())
	out.WriteString(`,"min":`)
	escStr(out, f.Min.AsStr())
	out.WriteString(`,"mip":`)
	escStr(out, f.Mip.AsStr())
	out.WriteString(`,"source":`)
	escStr(out, f.Source.AsStr())
	out.WriteByte('}')
}

func imageFormatJSON(out *strings.Builder, f ImageFormat) {
	out.WriteString(`{"name":`)
	escStr(out, f.Name())
	out.WriteString(`,"code":`)
	out.WriteString(strconv.Itoa(int(f.Code())))
	out.WriteByte('}')
}

func textureJSON(out *strings.Builder, t TextureRef) {
	switch t.Kind {
	case TextureKindAsset:
		out.WriteString(`{"kind":"asset","path":`)
		escBytes(out, t.Asset)
		out.WriteByte('}')
	case TextureKindSolidBlack1x1:
		out.WriteString(`{"kind":"solid_black_1x1"}`)
	case TextureKindOffscreen:
		out.WriteString(`{"kind":"offscreen","id":`)
		widJSON(out, t.ID)
		out.WriteByte('}')
	case TextureKindSnapshot:
		out.WriteString(`{"kind":"snapshot","id":`)
		out.WriteString(strconv.FormatUint(uint64(t.CopyID), 10))
		out.WriteByte('}')
	case TextureKindMovie:
		out.WriteString(`{"kind":"movie","asset":`)
		escBytes(out, t.Asset)
		out.WriteString(`,"frame":`)
		out.WriteString(strconv.FormatUint(uint64(t.Frame), 10))
		out.WriteByte('}')
	default:
		out.WriteString(`{"kind":"none"}`)
	}
}

func transformJSON(out *strings.Builder, t Transform) {
	out.WriteString(`{"x":`)
	// 参考实现用 to_string()（Python/Rust 风格），Go 侧用最短往返。
	out.WriteString(fmtF64(t.X))
	out.WriteString(`,"y":`)
	out.WriteString(fmtF64(t.Y))
	a := t.Affine
	out.WriteString(`,"affine":{`)
	for i, kv := range []struct {
		name string
		v    float64
	}{
		{"FBX", a.BX}, {"FBY", a.BY}, {"FCX", a.CX}, {"FCY", a.CY},
		{"FRX", a.RX}, {"FRY", a.RY}, {"FRZ", a.RZ},
		{"FEX", a.EX}, {"FEY", a.EY}, {"FEZ", a.EZ},
	} {
		if i > 0 {
			out.WriteByte(',')
		}
		escStr(out, kv.name)
		out.WriteByte(':')
		out.WriteString(fmtF64(kv.v))
	}
	out.WriteString(`,"FSD":`)
	out.WriteString(strconv.FormatInt(int64(a.SD), 10))
	out.WriteString(`,"FMD":`)
	out.WriteString(strconv.FormatInt(int64(a.MD), 10))
	out.WriteString(`,"FQU":`)
	out.WriteString(strconv.FormatInt(int64(a.QU), 10))
	out.WriteString(`,"F":`)
	out.WriteString(strconv.FormatInt(int64(a.Flags), 10))
	out.WriteString("}}")
}

func transitionJSON(out *strings.Builder, t *Transition) {
	out.WriteString(`{"t":`)
	out.WriteString(strconv.FormatInt(int64(t.T), 10))
	out.WriteString(`,"ta":`)
	out.WriteString(strconv.FormatInt(int64(t.TA), 10))
	out.WriteString(`,"tid":`)
	if t.TID != nil {
		widJSON(out, *t.TID)
	} else {
		out.WriteString("null")
	}
	out.WriteString(`,"tid_raw":`)
	if t.TIDRaw != nil {
		escBytes(out, t.TIDRaw)
	} else {
		out.WriteString("null")
	}
	out.WriteString(`,"fade":`)
	if fade, ok := t.FadeValue(); ok {
		out.WriteString(fmtF64(fade))
	} else {
		out.WriteString("null")
	}
	out.WriteByte('}')
}

func blendJSON(out *strings.Builder, b BlendMode) {
	out.WriteString(`{"code":`)
	out.WriteString(strconv.Itoa(int(b.Code())))
	out.WriteString(`,"name":`)
	escStr(out, b.Name())
	out.WriteString(`,"confidence":`)
	escStr(out, b.Confidence().String())
	out.WriteString(`,"path":`)
	if b.NeedsShader() {
		escStr(out, "shader")
	} else {
		escStr(out, "fixed")
	}
	out.WriteByte('}')
}

func layerStatusJSON(out *strings.Builder, s LayerStatus) {
	if s.Executable {
		out.WriteString(`{"executable":true}`)
		return
	}
	out.WriteString(`{"executable":false,"reason":`)
	escStr(out, s.Reason)
	out.WriteByte('}')
}

// LayerJSON 写出一个图层的完整状态。
func LayerJSON(out *strings.Builder, l *Layer) {
	out.WriteString(`{"id":`)
	widJSON(out, l.ID)
	out.WriteString(`,"seq":`)
	out.WriteString(strconv.FormatUint(l.Seq, 10))
	out.WriteString(`,"z":`)
	out.WriteString(strconv.FormatInt(l.Z, 10))
	out.WriteString(`,"alpha":`)
	out.WriteString(strconv.FormatInt(int64(l.Alpha), 10))
	out.WriteString(`,"blend":`)
	blendJSON(out, l.Blend)
	out.WriteString(`,"visible":`)
	out.WriteString(strconv.FormatBool(l.Visible))
	out.WriteString(`,"kind":`)
	if l.Kind.Group {
		out.WriteString(`{"kind":"group","size":`)
		optSizeJSON(out, l.Kind.Size)
	} else {
		out.WriteString(`{"kind":"image","size":`)
		optSizeJSON(out, l.Kind.Size)
	}
	out.WriteString("}")
	out.WriteString(`,"texture":`)
	textureJSON(out, l.Texture)
	out.WriteString(`,"parts":[`)
	for i := range l.Parts {
		if i > 0 {
			out.WriteByte(',')
		}
		out.WriteString(`{"texture":`)
		textureJSON(out, l.Parts[i].Texture)
		out.WriteString(`,"raw":[`)
		for j, v := range l.Parts[i].Raw {
			if j > 0 {
				out.WriteByte(',')
			}
			out.WriteString(strconv.FormatInt(int64(v), 10))
		}
		out.WriteString("]}")
	}
	out.WriteString(`],"transform":`)
	transformJSON(out, l.Transform)
	out.WriteString(`,"display_rect":`)
	if l.DisplayRect != nil {
		out.WriteString(strconv.FormatUint(uint64(*l.DisplayRect), 10))
	} else {
		out.WriteString("null")
	}
	out.WriteString(`,"fill":`)
	if l.Fill != nil {
		out.WriteByte('[')
		for i := range l.Fill {
			if i > 0 {
				out.WriteByte(',')
			}
			out.WriteString(strconv.Itoa(int(l.Fill[i])))
		}
		out.WriteByte(']')
	} else {
		out.WriteString("null")
	}
	out.WriteString(`,"mask":`)
	if l.Mask != nil {
		widJSON(out, *l.Mask)
	} else {
		out.WriteString("null")
	}
	out.WriteString(`,"transition":`)
	if l.Transition != nil {
		transitionJSON(out, l.Transition)
	} else {
		out.WriteString("null")
	}
	out.WriteString(`,"clip":`)
	if l.Clip != nil {
		rectJSON(out, *l.Clip)
	} else {
		out.WriteString("null")
	}
	out.WriteString(`,"tex":`)
	out.WriteString(strconv.FormatInt(l.Tex, 10))
	out.WriteString(`,"alpha_aware":`)
	out.WriteString(strconv.FormatBool(l.AlphaAware))
	out.WriteString(`,"movie":`)
	if l.Movie != nil {
		out.WriteString(`{"asset":`)
		escBytes(out, l.Movie.Asset)
		out.WriteString(`,"frame":`)
		out.WriteString(strconv.FormatUint(uint64(l.Movie.Frame), 10))
		out.WriteByte('}')
	} else {
		out.WriteString("null")
	}
	out.WriteString(`,"status":`)
	layerStatusJSON(out, l.Status)
	out.WriteString(`,"texture_status":`)
	layerStatusJSON(out, l.TextureStatus)
	out.WriteString(`,"param_status":`)
	layerStatusJSON(out, l.ParamStatus)
	out.WriteString(`,"extra":[`)
	// Extra 是 map：按键名稳定排序输出（Go map 无序，必须先排序）。
	keys := make([]string, 0, len(l.Extra))
	for k := range l.Extra {
		keys = append(keys, k)
	}
	sortStrings(keys)
	for i, k := range keys {
		if i > 0 {
			out.WriteByte(',')
		}
		out.WriteString(`{"name":`)
		escStr(out, k)
		out.WriteString(`,"value":`)
		engineValueJSON(out, l.Extra[k])
		out.WriteByte('}')
	}
	out.WriteString("]}")
}

func opStatusJSON(out *strings.Builder, s OpStatus) {
	if s.Executable {
		out.WriteString(`{"executable":true}`)
		return
	}
	out.WriteString(`{"executable":false,"reason":`)
	escStr(out, s.Reason)
	out.WriteByte('}')
}

func copyRegionJSON(out *strings.Builder, r CopyRegion) {
	if r.Kind == CopyRegionFull {
		out.WriteString(`{"kind":"full"}`)
		return
	}
	out.WriteString(`{"kind":"partial","x":`)
	optI64JSON(out, r.X)
	out.WriteString(`,"y":`)
	optI64JSON(out, r.Y)
	out.WriteString(`,"x2":`)
	optI64JSON(out, r.X2)
	out.WriteString(`,"y2":`)
	optI64JSON(out, r.Y2)
	out.WriteByte('}')
}

func optI64JSON(out *strings.Builder, v *int64) {
	if v == nil {
		out.WriteString("null")
		return
	}
	out.WriteString(strconv.FormatInt(*v, 10))
}

// optF64JSON 保留小数（SIZE 目标尺寸实测 SY=825.5）。
func optF64JSON(out *strings.Builder, v *float64) {
	if v == nil {
		out.WriteString("null")
		return
	}
	out.WriteString(fmtF64(*v))
}

func copySourceJSON(out *strings.Builder, s CopySource) {
	switch s.Kind {
	case CopySourceGroup:
		out.WriteString(`{"kind":"group","id":`)
	case CopySourceScreen:
		// 与历史输出逐字节一致：屏幕源序列化为主窗口组（JSON 只是诊断投影）。
		out.WriteString(`{"kind":"group","id":`)
	default:
		out.WriteString(`{"kind":"layer","id":`)
	}
	widJSON(out, s.ID)
	out.WriteByte('}')
}

// OpJSON 写出一个显示列表操作。
func OpJSON(out *strings.Builder, o Op) {
	switch o.Kind {
	case OpLayer:
		out.WriteString(`{"op":"layer","layer":`)
		LayerJSON(out, o.Layer)
		out.WriteByte('}')
	case OpGroup:
		out.WriteString(`{"op":"group","offscreen":`)
		widJSON(out, o.Group.Offscreen)
		out.WriteString(`,"layer":`)
		LayerJSON(out, o.Group.Layer)
		out.WriteByte('}')
	case OpTransition:
		t := o.Transition
		out.WriteString(`{"op":"transition","from":`)
		textureJSON(out, t.From)
		out.WriteString(`,"to":`)
		if t.To.Kind != TextureKindNone {
			textureJSON(out, t.To)
		} else {
			out.WriteString("null")
		}
		out.WriteString(`,"fade":`)
		out.WriteString(fmtF64(t.Fade))
		out.WriteString(`,"tid":`)
		if t.TID != nil {
			widJSON(out, *t.TID)
		} else {
			out.WriteString("null")
		}
		out.WriteString(`,"layer":`)
		LayerJSON(out, t.Layer)
		out.WriteByte('}')
	case OpMask:
		out.WriteString(`{"op":"mask","mask":`)
		widJSON(out, o.Mask.Mask)
		out.WriteString(`,"layer":`)
		LayerJSON(out, o.Mask.Layer)
		out.WriteByte('}')
	case OpCopy:
		c := o.Copy
		out.WriteString(`{"op":"copy","copy":`)
		out.WriteString(strconv.FormatUint(uint64(c.ID), 10))
		out.WriteString(`,"kind":`)
		escStr(out, c.Kind.String())
		out.WriteString(`,"source":`)
		copySourceJSON(out, c.Source)
		out.WriteString(`,"dest":`)
		widJSON(out, c.Dest)
		out.WriteString(`,"region":`)
		copyRegionJSON(out, c.Region)
		out.WriteString(`,"timing":`)
		escStr(out, c.Timing.String())
		out.WriteString(`,"status":`)
		opStatusJSON(out, c.Status)
		out.WriteByte('}')
	default: // OpImage
		img := o.Image
		out.WriteString(`{"op":"image","source":`)
		widJSON(out, img.Source)
		out.WriteString(`,"target":`)
		if len(img.Target) > 0 {
			widJSON(out, img.Target)
		} else {
			out.WriteString("null")
		}
		out.WriteString(`,"action":`)
		escStr(out, img.Action.Name())
		out.WriteString(`,"set":`)
		if img.HasSet {
			engineValueJSON(out, img.Set)
		} else {
			out.WriteString("null")
		}
		out.WriteString(`,"set2":`)
		if img.HasSet2 {
			engineValueJSON(out, img.Set2)
		} else {
			out.WriteString("null")
		}
		out.WriteString(`,"setstr":`)
		if img.SetStr != nil {
			escBytes(out, img.SetStr)
		} else {
			out.WriteString("null")
		}
		out.WriteString(`,"sx":`)
		optF64JSON(out, img.SX)
		out.WriteString(`,"sy":`)
		optF64JSON(out, img.SY)
		out.WriteString(`,"x":`)
		optF64JSON(out, img.X)
		out.WriteString(`,"y":`)
		optF64JSON(out, img.Y)
		out.WriteString(`,"x2":`)
		optF64JSON(out, img.X2)
		out.WriteString(`,"y2":`)
		optF64JSON(out, img.Y2)
		out.WriteString(`,"status":`)
		opStatusJSON(out, img.Status)
		out.WriteByte('}')
	}
}

func passTargetJSON(out *strings.Builder, t PassTarget) {
	switch t.Kind {
	case PassTargetScreen:
		out.WriteString(`{"kind":"screen"}`)
	case PassTargetOffscreen:
		out.WriteString(`{"kind":"offscreen","id":`)
		widJSON(out, t.ID)
		out.WriteByte('}')
	default:
		out.WriteString(`{"kind":"texture","id":`)
		widJSON(out, t.ID)
		out.WriteByte('}')
	}
}

// PassJSON 写出一个 pass。
func PassJSON(out *strings.Builder, p Pass) {
	out.WriteString(`{"target":`)
	passTargetJSON(out, p.Target)
	out.WriteString(`,"clear":`)
	if p.Clear != nil {
		clearJSON(out, *p.Clear)
	} else {
		out.WriteString("null")
	}
	out.WriteString(`,"ops":[`)
	for i := range p.Ops {
		if i > 0 {
			out.WriteByte(',')
		}
		OpJSON(out, p.Ops[i])
	}
	out.WriteString("]}")
}

func textStyleJSON(out *strings.Builder, s *TextStyle) {
	out.WriteString(`{"name":`)
	if s.Name != nil {
		escBytes(out, s.Name)
	} else {
		out.WriteString("null")
	}
	out.WriteString(`,"font_no":`)
	if s.FontNo != nil {
		out.WriteString(strconv.FormatInt(*s.FontNo, 10))
	} else {
		out.WriteString("null")
	}
	out.WriteString(`,"color":`)
	out.WriteString(strconv.FormatUint(uint64(s.Color), 10))
	out.WriteString(`,"color2":`)
	if s.Color2 != nil {
		out.WriteString(strconv.FormatUint(uint64(*s.Color2), 10))
	} else {
		out.WriteString("null")
	}
	out.WriteString(`,"size_x":`)
	out.WriteString(strconv.FormatInt(s.SizeX, 10))
	out.WriteString(`,"size_y":`)
	out.WriteString(strconv.FormatInt(s.SizeY, 10))
	out.WriteString(`,"bold":`)
	out.WriteString(strconv.FormatBool(s.Bold))
	out.WriteString(`,"antialias":`)
	out.WriteString(strconv.FormatBool(s.Antialias))
	out.WriteString(`,"draw_mode":`)
	out.WriteString(strconv.FormatInt(s.DrawMode, 10))
	out.WriteString(`,"gradation":`)
	out.WriteString(strconv.FormatInt(s.Gradation, 10))
	out.WriteString(`,"rotation":`)
	out.WriteString(strconv.FormatInt(s.Rotation, 10))
	out.WriteString(`,"line_spacing":`)
	if s.LineSpacing != nil {
		out.WriteString(strconv.FormatInt(*s.LineSpacing, 10))
	} else {
		out.WriteString("null")
	}
	out.WriteString(`,"stroke":`)
	if s.Stroke != nil {
		out.WriteString(`{"color":`)
		out.WriteString(strconv.FormatUint(uint64(s.Stroke.Color), 10))
		out.WriteString(`,"width":`)
		out.WriteString(strconv.FormatInt(s.Stroke.Width, 10))
		out.WriteByte('}')
	} else {
		out.WriteString("null")
	}
	out.WriteString(`,"shadow":`)
	if s.Shadow != nil {
		out.WriteString(`{"offset_x":`)
		out.WriteString(strconv.FormatInt(s.Shadow.OffsetX, 10))
		out.WriteString(`,"offset_y":`)
		out.WriteString(strconv.FormatInt(s.Shadow.OffsetY, 10))
		out.WriteString(`,"color":`)
		out.WriteString(strconv.FormatUint(uint64(s.Shadow.Color), 10))
		out.WriteByte('}')
	} else {
		out.WriteString("null")
	}
	out.WriteByte('}')
}

// TextRunJSON 写出帧的 `text` 数组元素。
func TextRunJSON(out *strings.Builder, t TextRun) {
	out.WriteString(`{"id":`)
	widJSON(out, t.ID)
	out.WriteString(`,"bytes":`)
	escBytes(out, t.Bytes)
	out.WriteString(`,"style":`)
	textStyleJSON(out, &t.Style)
	out.WriteString(`,"origin":`)
	if t.Origin != nil {
		out.WriteString(`[`)
		out.WriteString(strconv.FormatInt(t.Origin[0], 10))
		out.WriteByte(',')
		out.WriteString(strconv.FormatInt(t.Origin[1], 10))
		out.WriteByte(']')
	} else {
		out.WriteString("null")
	}
	out.WriteString(`,"frame":`)
	out.WriteString(strconv.FormatUint(t.Frame, 10))
	out.WriteString(`,"flags":`)
	if t.Flags != nil {
		escBytes(out, t.Flags)
	} else {
		out.WriteString("null")
	}
	out.WriteByte('}')
}

// textFrameExtras 写出 text_layout / text_draws（帧级兄弟成员）。空时不输出，
// 保持无文本帧的 golden 稳定；每个成员自带前导逗号。
func textFrameExtras(out *strings.Builder, f *GfxFrame) {
	if l := f.TextLayout; l != nil {
		out.WriteString(`,"text_layout":{"target":`)
		if l.HasTarget {
			widJSON(out, l.Target)
		} else {
			out.WriteString("null")
		}
		out.WriteString(`,"origin":[`)
		out.WriteString(strconv.FormatInt(l.OriginX, 10))
		out.WriteByte(',')
		out.WriteString(strconv.FormatInt(l.OriginY, 10))
		out.WriteString(`],"style":{"color":`)
		out.WriteString(strconv.FormatUint(uint64(l.Style.Color), 10))
		out.WriteString(`,"size_x":`)
		out.WriteString(strconv.FormatInt(l.Style.SizeX, 10))
		out.WriteString(`,"size_y":`)
		out.WriteString(strconv.FormatInt(l.Style.SizeY, 10))
		out.WriteString(`,"bold":`)
		out.WriteString(strconv.FormatBool(l.Style.Bold))
		out.WriteString(`},"line_height":`)
		out.WriteString(strconv.FormatInt(l.LineHeight, 10))
		out.WriteString(`,"chars":`)
		out.WriteString(strconv.Itoa(l.Chars))
		out.WriteString(`,"flags_source":"text_flag","glyphs":[`)
		for i := range l.Glyphs {
			if i > 0 {
				out.WriteByte(',')
			}
			g := &l.Glyphs[i]
			out.WriteString(`{"bytes":`)
			escBytes(out, g.Bytes)
			out.WriteString(`,"full":`)
			out.WriteString(strconv.FormatBool(g.Full))
			out.WriteString(`,"x":`)
			out.WriteString(strconv.FormatInt(g.X, 10))
			out.WriteString(`,"y":`)
			out.WriteString(strconv.FormatInt(g.Y, 10))
			out.WriteString(`,"w":`)
			out.WriteString(strconv.FormatInt(int64(g.Width), 10))
			out.WriteString(`,"h":`)
			out.WriteString(strconv.FormatInt(int64(g.Height), 10))
			out.WriteString(`,"fg":`)
			out.WriteString(strconv.FormatUint(uint64(g.Style.FG), 10))
			out.WriteString(`,"bg":`)
			out.WriteString(strconv.FormatUint(uint64(g.Style.BG), 10))
			out.WriteString(`,"aa":`)
			out.WriteString(strconv.FormatBool(g.Style.Antialias))
			out.WriteString(`,"gradation":`)
			out.WriteString(strconv.FormatUint(uint64(g.Style.Gradation), 10))
			out.WriteString(`,"bold":`)
			out.WriteString(strconv.FormatBool(g.Style.Bold))
			out.WriteByte('}')
		}
		out.WriteString("]}")
	}
	if len(f.TextDraws) > 0 {
		// 按目标层 ID 稳定排序（Go map 无序，必须先排序）。
		keys := make([]string, 0, len(f.TextDraws))
		for k := range f.TextDraws {
			keys = append(keys, k)
		}
		sortStrings(keys)
		out.WriteString(`,"text_draws":[`)
		first := true
		for _, k := range keys {
			for i := range f.TextDraws[k] {
				if !first {
					out.WriteByte(',')
				}
				first = false
				d := &f.TextDraws[k][i]
				out.WriteString(`{"target":`)
				widJSON(out, d.Target)
				out.WriteString(`,"bytes":`)
				escBytes(out, d.Bytes)
				out.WriteString(`,"x":`)
				out.WriteString(strconv.FormatInt(d.X, 10))
				out.WriteString(`,"y":`)
				out.WriteString(strconv.FormatInt(d.Y, 10))
				out.WriteString(`,"set":`)
				out.WriteString(strconv.FormatInt(d.Set, 10))
				out.WriteString(`,"bno":`)
				if d.BNO != nil {
					out.WriteString(strconv.FormatInt(*d.BNO, 10))
				} else {
					out.WriteString("null")
				}
				// 非图像字形的 JSON 逐字节保持旧格式；只有外字项带 image。
				if d.Image != nil {
					out.WriteString(`,"image":{"asset":`)
					escBytes(out, d.Image.Asset)
					out.WriteString(`,"width":`)
					out.WriteString(strconv.FormatUint(uint64(d.Image.Width), 10))
					out.WriteString(`,"height":`)
					out.WriteString(strconv.FormatUint(uint64(d.Image.Height), 10))
					out.WriteString(`,"tint":`)
					if d.Image.Tint != nil {
						out.WriteString(strconv.FormatUint(uint64(*d.Image.Tint), 10))
					} else {
						out.WriteString("null")
					}
					out.WriteByte('}')
				}
				out.WriteByte('}')
			}
		}
		out.WriteByte(']')
	}
}

func diagnosticsJSON(out *strings.Builder, ds []diag.Diag) {
	out.WriteByte('[')
	for i := range ds {
		if i > 0 {
			out.WriteByte(',')
		}
		d := &ds[i]
		loc := d.LocOf()
		out.WriteString(`{"code":`)
		escStr(out, d.Code)
		out.WriteString(`,"severity":`)
		escStr(out, d.Severity.String())
		out.WriteString(`,"boundary":`)
		escStr(out, d.Boundary.String())
		out.WriteString(`,"command":`)
		escStr(out, loc.ScriptCmd)
		out.WriteString(`,"detail":`)
		escStr(out, d.Detail)
		// 位置：空时不写键，旧 golden（无位置诊断）逐字节不变。
		if loc.Kind == diag.LocScript {
			out.WriteString(`,"at":[{"script":`)
			escStr(out, loc.ScriptFile)
			out.WriteString(`,"pc":`)
			out.WriteString(strconv.Itoa(loc.ScriptPC))
			out.WriteString(`,"cmd":`)
			if loc.ScriptCmd != "" {
				escStr(out, loc.ScriptCmd)
			} else {
				out.WriteString("null")
			}
			out.WriteString("}]")
		}
		out.WriteByte('}')
	}
	out.WriteByte(']')
}

// WindowStateJSON 写出一个窗口状态（参考实现的字段集）。
func WindowStateJSON(out *strings.Builder, w *WindowState) {
	out.WriteString(`{"number":`)
	out.WriteString(strconv.Itoa(int(w.Number)))
	out.WriteString(`,"layer_set":`)
	if w.LayerSet != nil {
		widJSON(out, *w.LayerSet)
	} else {
		out.WriteString("null")
	}
	out.WriteString(`,"visible":`)
	out.WriteString(strconv.FormatBool(w.Visible))
	out.WriteString(`,"alpha":`)
	out.WriteString(strconv.FormatInt(int64(w.Alpha), 10))
	out.WriteString(`,"x":`)
	out.WriteString(strconv.FormatInt(w.X, 10))
	out.WriteString(`,"y":`)
	out.WriteString(strconv.FormatInt(w.Y, 10))
	out.WriteString(`,"size":`)
	optSizeJSON(out, w.Size)
	out.WriteString(`,"z":`)
	out.WriteString(strconv.FormatInt(w.Z, 10))
	out.WriteString(`,"outer_size":`)
	optSizeJSON(out, w.OuterSize)
	out.WriteString(`,"display_no":`)
	out.WriteString(strconv.FormatInt(w.DisplayNo, 10))
	out.WriteString(`,"fullscreen":`)
	out.WriteString(strconv.FormatInt(w.Fullscreen, 10))
	out.WriteString(`,"fullscreen_button":`)
	out.WriteString(strconv.FormatInt(w.FullscreenButton, 10))
	out.WriteString(`,"minimized":`)
	out.WriteString(strconv.FormatBool(w.Minimized))
	out.WriteString(`,"close_mode":`)
	out.WriteString(strconv.FormatInt(w.CloseMode, 10))
	out.WriteString(`,"max_mode":`)
	out.WriteString(strconv.FormatInt(w.MaxMode, 10))
	out.WriteString(`,"min_mode":`)
	out.WriteString(strconv.FormatInt(w.MinMode, 10))
	out.WriteString(`,"caption":`)
	out.WriteString(strconv.FormatInt(w.Caption, 10))
	out.WriteByte('}')
}

// frameHeaderJSON 写出帧头（viewport/clear/filter/probe order/windows）。
func frameHeaderJSON(out *strings.Builder, f *GfxFrame) {
	out.WriteString(`{"frame":`)
	out.WriteString(strconv.FormatUint(f.Frame, 10))
	out.WriteString(`,"viewport":`)
	viewportJSON(out, f.Width, f.Height)
	out.WriteString(`,"dx_mode":`)
	out.WriteString(strconv.FormatUint(uint64(f.DXMode), 10))
	out.WriteString(`,"clear":`)
	clearJSON(out, Clear{RGBA: f.Clear, Source: ClearEngineDefaultBlack})
	out.WriteString(`,"color_space":`)
	escStr(out, f.ColorSpace.AsStr())
	out.WriteString(`,"filter":`)
	filterJSON(out, f.Filter)
	out.WriteString(`,"image_probe_order":[`)
	for i, fmt := range f.ImageProbeOrder {
		if i > 0 {
			out.WriteByte(',')
		}
		imageFormatJSON(out, fmt)
	}
	out.WriteString(`],"windows":[`)
	for i := range f.Windows {
		if i > 0 {
			out.WriteByte(',')
		}
		WindowStateJSON(out, &f.Windows[i])
	}
	out.WriteByte(']')
}

// ToJSON 是完整契约 JSON（单行）。
func ToJSON(f *GfxFrame) string {
	var out strings.Builder
	frameHeaderJSON(&out, f)
	out.WriteString(`,"layers":[`)
	for i := range f.Layers {
		if i > 0 {
			out.WriteByte(',')
		}
		LayerJSON(&out, &f.Layers[i])
	}
	out.WriteString(`],"passes":[`)
	for i := range f.Passes {
		if i > 0 {
			out.WriteByte(',')
		}
		PassJSON(&out, f.Passes[i])
	}
	out.WriteString(`],"text":[`)
	for i := range f.Text {
		if i > 0 {
			out.WriteByte(',')
		}
		TextRunJSON(&out, f.Text[i])
	}
	out.WriteByte(']')
	// text_layout/text_draws 是帧级兄弟成员（每个 extra 自带前导逗号），
	// 在 "text":[...] 数组闭合之后追加，空 text + 非空 extras 也合法。
	textFrameExtras(&out, f)
	out.WriteString(`,"diagnostics":`)
	diagnosticsJSON(&out, f.Diagnostics)
	out.WriteByte('}')
	return out.String()
}

// ToDisplayJSON 是显示列表 JSON（单行；省略完整图层快照，附 layer_count）。
func ToDisplayJSON(f *GfxFrame) string {
	var out strings.Builder
	frameHeaderJSON(&out, f)
	out.WriteString(`,"layer_count":`)
	out.WriteString(strconv.Itoa(len(f.Layers)))
	out.WriteString(`,"passes":[`)
	for i := range f.Passes {
		if i > 0 {
			out.WriteByte(',')
		}
		PassJSON(&out, f.Passes[i])
	}
	out.WriteString(`],"text":[`)
	for i := range f.Text {
		if i > 0 {
			out.WriteByte(',')
		}
		TextRunJSON(&out, f.Text[i])
	}
	out.WriteByte(']')
	textFrameExtras(&out, f)
	out.WriteString(`,"diagnostics":`)
	diagnosticsJSON(&out, f.Diagnostics)
	out.WriteByte('}')
	return out.String()
}

// ToJSONL 是 JSONL（单行 + 换行；多个 frame 可直接拼接）。
func ToJSONL(frames []GfxFrame) string {
	var out strings.Builder
	for i := range frames {
		out.WriteString(ToJSON(&frames[i]))
		out.WriteByte('\n')
	}
	return out.String()
}

// BlendTableJSON 是混合模式状态表 JSON（后端初始化用；不随每帧重复）。
func BlendTableJSON() string {
	var out strings.Builder
	out.WriteByte('[')
	for i := range BlendModeAll {
		if i > 0 {
			out.WriteByte(',')
		}
		m := BlendModeAll[i]
		out.WriteString(`{"code":`)
		out.WriteString(strconv.Itoa(int(m.Code())))
		out.WriteString(`,"name":`)
		escStr(&out, m.Name())
		out.WriteString(`,"confidence":`)
		escStr(&out, m.Confidence().String())
		out.WriteString(`,"fixed":`)
		if state, ok := m.FixedState(); ok {
			fixedStateJSON(&out, &state)
		} else {
			out.WriteString("null")
		}
		out.WriteByte('}')
	}
	out.WriteByte(']')
	return out.String()
}

func stageArgJSON(out *strings.Builder, a *StageArg) {
	if a == nil {
		out.WriteString("null")
		return
	}
	out.WriteString(`{"code":`)
	out.WriteString(strconv.Itoa(int(a.D3DCode())))
	out.WriteString(`,"name":`)
	escStr(out, a.Name())
	out.WriteByte('}')
}

func stageOpJSON(out *strings.Builder, op StageOp) {
	out.WriteString(`{"code":`)
	out.WriteString(strconv.Itoa(int(op.D3DCode())))
	out.WriteString(`,"name":`)
	escStr(out, op.Name())
	out.WriteByte('}')
}

func blendFactorJSON(out *strings.Builder, b BlendFactor) {
	out.WriteString(`{"code":`)
	out.WriteString(strconv.Itoa(int(b.D3DCode())))
	out.WriteString(`,"name":`)
	escStr(out, b.Name())
	out.WriteByte('}')
}

func blendOpJSON(out *strings.Builder, op BlendOp) {
	out.WriteString(`{"code":`)
	out.WriteString(strconv.Itoa(int(op.D3DCode())))
	out.WriteString(`,"name":`)
	escStr(out, op.Name())
	out.WriteByte('}')
}

func fixedStateJSON(out *strings.Builder, s *FixedPipelineState) {
	out.WriteString(`{"stages":[`)
	for i := range s.Stages {
		if i > 0 {
			out.WriteByte(',')
		}
		st := &s.Stages[i]
		out.WriteString(`{"color_op":`)
		stageOpJSON(out, st.ColorOp)
		out.WriteString(`,"color_arg1":`)
		stageArgJSON(out, st.ColorArg1)
		out.WriteString(`,"color_arg2":`)
		stageArgJSON(out, st.ColorArg2)
		out.WriteString(`,"alpha_op":`)
		stageOpJSON(out, st.AlphaOp)
		out.WriteString(`,"alpha_arg1":`)
		stageArgJSON(out, st.AlphaArg1)
		out.WriteString(`,"alpha_arg2":`)
		stageArgJSON(out, st.AlphaArg2)
		out.WriteByte('}')
	}
	out.WriteString(`],"texture_factor":`)
	escStr(out, s.TextureFactor.Name())
	out.WriteString(`,"src_blend":`)
	blendFactorJSON(out, s.SrcBlend)
	out.WriteString(`,"dst_blend":`)
	blendFactorJSON(out, s.DstBlend)
	out.WriteString(`,"blend_op":`)
	blendOpJSON(out, s.BlendOp)
	out.WriteByte('}')
}

// sortStrings 是稳定字典序排序（避免引入 sort 包到本文件以外的地方）。
func sortStrings(ss []string) {
	for i := 1; i < len(ss); i++ {
		v := ss[i]
		j := i - 1
		for j >= 0 && ss[j] > v {
			ss[j+1] = ss[j]
			j--
		}
		ss[j+1] = v
	}
}
