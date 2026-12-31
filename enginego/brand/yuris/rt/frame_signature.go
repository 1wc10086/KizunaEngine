package rt

import (
	"math"

	"kizuna/enginego/core"
)

// frameKey 只摘要会进入渲染的输入。脚本 tick、查询、诊断和独立的文字层不改变
// 位图；COPY 的编号则必须保留，因为同一源在不同命令时刻可能有不同像素。
type frameKey uint64

func newFrameKey() frameKey { return 14695981039346656037 }

func (k *frameKey) mix(v uint64) { *k = (*k ^ frameKey(v)) * 1099511628211 }

func (k *frameKey) flag(v bool) {
	if v {
		k.mix(1)
	} else {
		k.mix(0)
	}
}

func (k *frameKey) raw(v []byte) {
	k.mix(uint64(len(v)))
	for _, b := range v {
		k.mix(uint64(b))
	}
}

func (k *frameKey) f64(v float64) { k.mix(math.Float64bits(v)) }

func (k *frameKey) optF64(v *float64) {
	k.flag(v != nil)
	if v != nil {
		k.f64(*v)
	}
}

func (k *frameKey) optI64(v *int64) {
	k.flag(v != nil)
	if v != nil {
		k.mix(uint64(*v))
	}
}

func (k *frameKey) layerID(id *LayerID) {
	k.flag(id != nil)
	if id != nil {
		k.raw(*id)
	}
}

func (k *frameKey) size(s *SizeU32) {
	k.flag(s != nil)
	if s != nil {
		k.mix(uint64(s.Width))
		k.mix(uint64(s.Height))
	}
}

func (k *frameKey) color(c [4]uint8) { k.mix(uint64(rgbaToARGB(c))) }

func (k *frameKey) fill(c *[4]uint8) {
	k.flag(c != nil)
	if c != nil {
		k.color(*c)
	}
}

func (k *frameKey) texture(t TextureRef) {
	k.mix(uint64(t.Kind))
	k.raw(t.Asset)
	k.raw(t.ID)
	k.mix(uint64(t.CopyID))
	k.mix(uint64(t.Frame))
}

func (k *frameKey) rect(r *RectI) {
	k.flag(r != nil)
	if r != nil {
		k.mix(uint64(r.X))
		k.mix(uint64(r.Y))
		k.mix(uint64(r.Width))
		k.mix(uint64(r.Height))
	}
}

func (k *frameKey) layer(l *Layer) {
	k.raw(l.ID)
	k.mix(uint64(l.Alpha))
	k.mix(uint64(l.Blend.EngineEffective()))
	k.flag(l.Visible)
	k.flag(l.Kind.Group)
	k.size(l.Kind.Size)
	k.texture(l.Texture)
	k.mix(l.surfaceRev)
	k.flag(l.DisplayRect != nil)
	if l.DisplayRect != nil {
		k.mix(uint64(*l.DisplayRect))
	}
	k.fill(l.Fill)
	k.f64(l.Transform.X)
	k.f64(l.Transform.Y)
	k.f64(l.Transform.Affine.BX)
	k.f64(l.Transform.Affine.BY)
	k.rect(l.Clip)
	// 配对层的显示变换（REVERSE/镜像）只影响转场取样 mask 的像素，
	// 不进表面像素；不摘要会让「同一层基图、只改 mask 变换」的帧被判同帧。
	k.mix(uint64(l.maskTransform))
}

func (k *frameKey) value(v EngineValue) {
	k.mix(uint64(v.Kind))
	k.mix(uint64(v.Int))
	k.f64(v.Float)
	k.raw(v.Str)
}

func (k *frameKey) image(op *ImageOp) {
	// 位图渲染读取的是参数，不是命令序号。例如 TRANSITION 只改 SET 时，
	// 图层和 pass 类型都不变；不把 SET 纳入键就会冻住整段差分动画。
	k.raw(op.Source)
	k.raw(op.Source2)
	k.raw(op.Source3)
	k.flag(op.HasSource2)
	k.flag(op.HasSource3)
	k.raw(op.Target)
	k.texture(op.SourceTexture)
	k.flag(op.TargetBase != nil)
	if base := op.TargetBase; base != nil {
		k.texture(base.Texture)
		k.fill(base.Fill)
		k.size(base.Size)
	}
	k.mix(uint64(op.Action.Kind))
	k.raw([]byte(op.Action.OtherName))
	k.flag(op.HasSet)
	k.value(op.Set)
	k.flag(op.HasSet2)
	k.value(op.Set2)
	k.raw(op.SetStr)
	k.optF64(op.SX)
	k.optF64(op.SY)
	k.optF64(op.X)
	k.optF64(op.Y)
	k.optF64(op.X2)
	k.optF64(op.Y2)
	k.flag(op.AlphaAware)
	k.mix(uint64(op.SourceAlpha))
	k.mix(uint64(op.TargetAlpha))
	k.size(op.ResizeBase)
}

func (k *frameKey) drawOp(op *Op) {
	k.mix(uint64(op.Kind))
	k.flag(op.Layer != nil)
	if op.Layer != nil {
		k.layer(op.Layer)
	}
	switch op.Kind {
	case OpCopy:
		if c := op.Copy; c != nil {
			k.mix(uint64(c.ID))
			k.raw(c.Dest)
			k.mix(uint64(c.Source.Kind))
			k.raw(c.Source.ID)
			k.texture(c.SourceTexture)
			k.mix(uint64(c.Region.Kind))
			k.optI64(c.Region.X)
			k.optI64(c.Region.Y)
			k.optI64(c.Region.X2)
			k.optI64(c.Region.Y2)
		}
	case OpImage:
		if op.Image != nil {
			k.image(op.Image)
		}
	case OpGroup:
		if op.Group != nil {
			k.raw(op.Group.Offscreen)
		}
	case OpMask:
		if op.Mask != nil {
			k.raw(op.Mask.Mask)
		}
	case OpTransition:
		if tr := op.Transition; tr != nil {
			k.texture(tr.From)
			k.texture(tr.To)
			k.texture(tr.ToBase)
			k.layerID(tr.FromLayer)
			k.layerID(tr.ToLayer)
			k.f64(tr.Fade)
			k.mix(uint64(tr.T))
			k.mix(uint64(tr.TA))
			// MaskTransform 只改配对层基图的取样像素（psC mask），
			// 不改变 From/To 引用，必须进指纹（frame_blit 的转场路径消费）。
			k.mix(uint64(tr.MaskTransform))
		}
	}
}

func (k frameKey) nonzero() uint64 {
	if k == 0 {
		return 1
	}
	return uint64(k)
}

// frameProjectionSig 是后端输入的指纹，不是游戏状态的修订号。Layers 提供
// 加工/复制会反查的基面，Passes 给出精确顺序及真正画到目标上的参数。
func frameProjectionSig(f *GfxFrame) uint64 {
	k := newFrameKey()
	k.mix(uint64(f.Width))
	k.mix(uint64(f.Height))
	k.color(f.Clear)
	k.mix(uint64(f.DXMode))
	k.mix(uint64(f.ColorSpace))
	k.mix(uint64(f.Filter.Mag))
	k.mix(uint64(f.Filter.Min))
	k.mix(uint64(f.Filter.Mip))
	k.mix(uint64(len(f.ImageProbeOrder)))
	for _, ext := range f.ImageProbeOrder {
		k.mix(uint64(ext))
	}

	k.mix(uint64(len(f.Layers)))
	for i := range f.Layers {
		k.layer(&f.Layers[i])
	}
	k.mix(uint64(len(f.Passes)))
	for i := range f.Passes {
		p := &f.Passes[i]
		k.mix(uint64(p.Target.Kind))
		k.raw(p.Target.ID)
		k.flag(p.Clear != nil)
		if p.Clear != nil {
			k.color(p.Clear.RGBA)
		}
		k.mix(uint64(len(p.Ops)))
		for j := range p.Ops {
			k.drawOp(&p.Ops[j])
		}
	}
	return k.nonzero()
}

// drawListSignature 比较的是宿主实际消费的几何与已烘焙内容。不同引擎投影
// 可以得到同一份像素；反过来，清单几何没动但 Rev 不同也必须通知宿主。
func drawListSignature(dl *core.DrawList) uint64 {
	k := newFrameKey()
	k.mix(uint64(dl.Width))
	k.mix(uint64(dl.Height))
	k.mix(uint64(dl.Clear))
	k.flag(dl.Nearest)
	k.mix(uint64(len(dl.Textures)))
	for i := range dl.Textures {
		t := &dl.Textures[i]
		k.mix(uint64(t.ID))
		k.mix(uint64(t.Rev))
		k.mix(uint64(t.W))
		k.mix(uint64(t.H))
	}
	for i := range dl.Passes {
		pass := &dl.Passes[i]
		k.mix(uint64(len(pass.Ops)))
		for j := range pass.Ops {
			op := &pass.Ops[j]
			k.mix(uint64(op.Kind))
			k.mix(uint64(op.Tex))
			k.mix(uint64(op.MaskTex))
			k.mix(uint64(op.X))
			k.mix(uint64(op.Y))
			k.mix(uint64(op.W))
			k.mix(uint64(op.H))
			k.f64(float64(op.Alpha))
			k.mix(uint64(op.Blend))
			k.flag(op.Clip != nil)
			if op.Clip != nil {
				for _, v := range op.Clip {
					k.mix(uint64(v))
				}
			}
			k.f64(op.Fade)
			k.mix(uint64(op.TA))
			k.mix(uint64(op.MaskTransform))
		}
	}
	return k.nonzero()
}
