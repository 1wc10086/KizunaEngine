package classic

import (
	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
	"path/filepath"
	"sort"
	"strings"
)

func (s *Session) markCG(group, name string) {
	if s.parent != nil {
		return
	}
	if s.viewed == nil || name == "" || group != "cgd" && group != "cg_" {
		return
	}
	name = strings.ToLower(name)
	base := strings.TrimSuffix(name, filepath.Ext(name))
	s.viewed[base] = true
	if group == "cg_" {
		s.unlockPicture(base)
	}
}
func (s *Session) Scenes() []core.Scene {
	if s.wflBook != nil {
		return append([]core.Scene(nil), s.wflBook.scenes...)
	}
	if s.book != nil {
		return append([]core.Scene(nil), s.book.scenes...)
	}
	var keys []string
	if s.vfs != nil {
		for _, n := range s.names {
			if strings.HasSuffix(n, ".cgd") {
				keys = append(keys, n)
			}
		}
	} else if a := s.arcs["cg_"]; a != nil {
		keys = a.Names()
	}
	sort.Strings(keys)
	var out []core.Scene
	last := ""
	for _, k := range keys {
		base := strings.TrimSuffix(strings.ToLower(k), filepath.Ext(k))
		if base == "" || base == last || strings.HasPrefix(base, "w_") || s.layout.size == 0x488 && !strings.HasPrefix(base, "cg") {
			continue
		}
		// LINK3 的脸部 ALP 是合成部件，不能作为独立的全屏 CG。
		if s.vfs != nil && !s.vfs.HasEntry("cgd.arc", base+".bmp") {
			continue
		}
		id := uint32(len(out))
		out = append(out, core.Scene{ID: id, Index: id, Name: base, Title: base, Images: []string{k}, Unlocked: s.allCG || s.viewed[base]})
		last = base
	}
	return out
}

func (s *Session) galleryImage(name string, thumb bool) *gfx.Surface {
	group := "cg_"
	if s.vfs != nil {
		group = "cgd"
	}
	var b []byte
	if thumb && s.vfs == nil && strings.HasPrefix(name, "e_") {
		b, _ = s.resource("s_"+name[2:], "bg_")
	}
	if thumb && s.vfs == nil && strings.HasPrefix(name, "cg") {
		b, _ = s.resource(name+"s", "bg_")
	}
	if thumb && s.vfs != nil {
		b, _ = s.resource(name+"s", "vrm")
	}
	if len(b) == 0 {
		b, _ = s.resource(name, group)
	}
	im, err := format.DecodeGameSysPicture(b)
	if err != nil {
		return nil
	}
	return &gfx.Surface{W: im.Width, H: im.Height, Pix: im.Pix}
}

func (s *Session) drawCG(scene core.Scene, x, y, w, h int, thumb bool) {
	var im *gfx.Surface
	if thumb && s.book != nil && int(scene.ID) < len(s.book.thumbs) && s.book.thumbs[scene.ID] != "" {
		im = s.galleryImage(s.book.thumbs[scene.ID], false)
	}
	if strings.HasSuffix(strings.ToLower(scene.Name), ".scr") {
		// 回想列表项的 Name 是脚本名而不是 CG 名，缩略图从 bg_ 的 s_* 图读取，
		// 也不能拿回想下标去索引 CG 的 thumbs 表。
		if len(scene.Images) > 0 && scene.Images[0] != "" {
			if b, err := s.resource(scene.Images[0], "bg_"); err == nil {
				if pic, err := format.DecodeGameSysPicture(b); err == nil {
					im = &gfx.Surface{W: pic.Width, H: pic.Height, Pix: pic.Pix}
				}
			}
		}
		if im == nil && s.book != nil && int(scene.ID) < len(s.book.thumbs) {
			im = s.galleryImage(s.book.thumbs[scene.ID], false)
		}
	} else if im == nil {
		if thumb && s.vfs != nil && s.vfs.HasEntry("vrm.arc", scene.Name+"s.bmp") {
			im = s.galleryImage(scene.Name, true)
		} else {
			im = s.galleryImage(scene.Name, thumb && len(scene.Images) <= 1)
			if im != nil && len(scene.Images) > 1 {
				for _, k := range scene.Images[1:] {
					b, err := s.resource(k, "cgd")
					if err != nil {
						continue
					}
					part, err := format.DecodeGameSysPicture(b)
					if err != nil {
						continue
					}
					im.Blend(&gfx.Surface{W: part.Width, H: part.Height, Pix: part.Pix}, part.OffsetX, part.OffsetY, 256)
				}
			}
		}
	}
	if im == nil || im.W <= 0 || im.H <= 0 {
		return
	}
	dw := min(w, h*im.W/im.H)
	dh := min(h, w*im.H/im.W)
	if dw < 1 || dh < 1 {
		return
	}
	if dw != im.W || dh != im.H {
		im = im.Scale(dw, dh, true)
	}
	s.frame.Blit(im, x+(w-dw)/2, y+(h-dh)/2)
}

func (s *Session) unlockPicture(key string) {
	c := s.wflGalleryCatalog()
	if c == nil || s.parent != nil {
		return
	}
	if i, ok := c.pictures[key]; ok && !c.scenes[i].Unlocked {
		c.scenes[i].Unlocked = true
		c.mark(c.images, i)
	}
}
func (s *Session) markComposite(layers [16]layer) {
	if s.book == nil || s.parent != nil {
		return
	}
	var names [16]string
	n := 0
	for _, l := range layers {
		if l.group == "cgd" {
			names[n] = strings.ToLower(l.name)
			n++
		}
	}
	if n != 0 {
		s.unlockPicture(strings.Join(names[:n], "\x00"))
	}
}

// 收集率的百分号在部分版本中已经烘焙进底图，数字按个位向左排。
func (s *Session) ratePosition() (right, baseline, size int, sign bool) {
	switch s.ui.gallery {
	case "cg":
		if s.info.Width == 640 && s.book != nil && s.book.cg == 0x42da48 {
			return 561, 85, 20, false
		}
		return 147, 442, 20, false
	case "cgbg":
		if s.book != nil && s.book.cg == 0x4a9618 {
			return 129, 459, 16, false
		}
		return 601, 412, 20, false
	default:
		return s.info.Width - 20, 30, 18, true
	}
}
func (s *Session) galleryCell(i int) (x, y, w, h int) {
	left, top, right, bottom := s.info.Width/10, s.info.Height/7, s.info.Width*9/10, s.info.Height*4/5
	switch s.ui.gallery {
	case "cg":
		left, top, right, bottom = 165, 98, 588, 388
	case "cgbg":
		left, top, right, bottom = 30, 50, 610, 370
		if s.book != nil && s.book.cg == 0x4a9618 {
			left, top, right, bottom = 154, 50, 630, 402
		}
	}
	dx, dy := (right-left)/3, (bottom-top)/3
	return left + i%3*dx, top + i/3*dy, dx - 6, dy - 5
}

// 不压紧未解锁的槽位，否则玩家解锁一张早期图片会导致后续所有页重排。
// 浏览大图时仍须跳过锁定项，避免通过上一张/下一张绕过点击检查。
func (p *controls) adjacent(delta int) int {
	for i := p.selected + delta; i >= 0 && i < len(p.images); i += delta {
		if p.images[i].Unlocked {
			return i
		}
	}
	return -1
}
