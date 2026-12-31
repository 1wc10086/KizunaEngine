package gfx

import "math"

// BlitRotated applies the script's source and target pivots to an image quad.
// Inverse sampling covers every destination pixel without holes and keeps the
// normal layer blend operation intact, including transparent foreground edges.
func (s *Surface) BlitRotated(img *Image, src, dst Rect, source, target [2]float32, angle float32, opt BlitOptions) {
	if !s.Valid() || !img.Valid() || dst.Empty() {
		return
	}
	src = src.Intersect(img.Rect())
	if src.Empty() {
		return
	}
	sin,cos:=math.Sincos(float64(angle))
	x0,y0,x1,y1:=math.Inf(1),math.Inf(1),math.Inf(-1),math.Inf(-1)
	for _,point:=range [4][2]float64{{float64(dst.X),float64(dst.Y)},{float64(dst.X+dst.W),float64(dst.Y)},{float64(dst.X),float64(dst.Y+dst.H)},{float64(dst.X+dst.W),float64(dst.Y+dst.H)}} {
		x,y:=point[0]-float64(source[0]),point[1]-float64(source[1])
		rx:=x*cos-y*sin+float64(target[0])
		ry:=x*sin+y*cos+float64(target[1])
		x0,y0=min(x0,rx),min(y0,ry)
		x1,y1=max(x1,rx),max(y1,ry)
	}
	left,top:=max(0,int(math.Floor(x0))),max(0,int(math.Floor(y0)))
	right,bottom:=min(s.W,int(math.Ceil(x1))),min(s.H,int(math.Ceil(y1)))
	for y:=top;y<bottom;y++ {
		for x:=left;x<right;x++ {
			px,py:=float64(x)+0.5-float64(target[0]),float64(y)+0.5-float64(target[1])
			u:=(px*cos+py*sin+float64(source[0])-float64(dst.X))/float64(dst.W)
			v:=(-px*sin+py*cos+float64(source[1])-float64(dst.Y))/float64(dst.H)
			if u<0 || u>=1 || v<0 || v>=1 { continue }
			sx:=float32(u*float64(src.W)-0.5)+float32(src.X)
			sy:=float32(v*float64(src.H)-0.5)+float32(src.Y)
			ix,iy:=int(math.Floor(float64(sx))),int(math.Floor(float64(sy)))
			pixel:=bilinearPixel(img,
				max(src.X,min(src.X+src.W-1,ix)),max(src.X,min(src.X+src.W-1,ix+1)),
				max(src.Y,min(src.Y+src.H-1,iy)),max(src.Y,min(src.Y+src.H-1,iy+1)),
				sx-float32(ix),sy-float32(iy))
			at:=(y*s.W+x)*4
			blendSpan(s.Pix[at:at+4],pixel[:],1,opt.opacity(),opt.Blend)
		}
	}
}
