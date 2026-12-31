package pmd

func (p *Player) oshift(i int, al uint8) uint8 {
	if al == 0x0f {
		return al
	}
	q := p.parts[i]
	dl := int8(q.shift + q.shift_def)
	if dl == 0 {
		return al
	}
	bh, bl := int(al>>4), int(al&15)+int(dl)
	for bl < 0 {
		bh--
		bl += 12
	}
	for bl >= 12 {
		bh++
		bl -= 12
	}
	return (uint8(bh)&15)<<4 | uint8(bl)
}
func (p *Player) fnrest(i int) {
	q := &p.parts[i]
	q.onkai = 255
	if q.lfoswi&0x11 == 0 {
		q.fnum = 0
	}
}
func (p *Player) fnumset(i int, al uint8) {
	if al&15 == 15 {
		p.fnrest(i)
		return
	}
	q := &p.parts[i]
	q.onkai = al
	var fnum uint16
	if al&15 < 12 {
		fnum = FNUM_DATA[al&15]
	}
	q.fnum = fnum | uint16((al>>1)&0x38)<<8
}
func (p *Player) fnumsetp(i int, al uint8) {
	if al&15 == 15 {
		p.fnrest(i)
		return
	}
	q := &p.parts[i]
	q.onkai = al
	octave := al >> 4
	var tune uint16
	if al&15 < 12 {
		tune = PSG_TUNE_DATA[al&15]
	}
	q.fnum = tune >> octave
	if octave > 0 && tune&(1<<(octave-1)) != 0 {
		q.fnum++
	}
}
func (p *Player) otodasi(i int) {
	q := p.parts[i]
	if q.fnum == 0 || q.slotmask == 0 {
		return
	}
	cx, ax := q.fnum&0x3800, (q.fnum&0x7ff)+q.porta_num+q.detune
	if q.lfoswi&1 != 0 {
		ax += q.lfo[0].dat
	}
	if q.lfoswi&0x10 != 0 {
		ax += q.lfo[1].dat
	}
	fmBlockCalc(&cx, &ax)
	value := ax | cx
	p.opnset(0xa4+p.partb-1, uint8(value>>8))
	p.opnset(0xa0+p.partb-1, uint8(value))
}
func (p *Player) otodasip(i int) {
	q := p.parts[i]
	if q.fnum == 0 {
		return
	}
	ax := q.fnum + q.porta_num
	if q.extendmode&1 == 0 {
		ax -= q.detune
		if q.lfoswi&1 != 0 {
			ax -= q.lfo[0].dat
		}
		if q.lfoswi&0x10 != 0 {
			ax -= q.lfo[1].dat
		}
	} else {
		scaled := func(ax, by uint16) uint16 {
			ans := (int32(int16(ax)) * int32(int16(by))) << 4
			dx := uint16(ans >> 16)
			if ans >= 0 {
				return dx + 1
			}
			return dx - 1
		}
		if q.detune != 0 {
			ax -= scaled(ax, q.detune)
		}
		var dx uint16
		if q.lfoswi&1 != 0 {
			dx = q.lfo[0].dat
		}
		if q.lfoswi&0x10 != 0 {
			dx += q.lfo[1].dat
		}
		if q.lfoswi&0x11 != 0 && dx != 0 {
			ax -= scaled(ax, dx)
		}
	}
	if ax >= 0x1000 {
		if ax&0x8000 != 0 {
			ax = 0
		} else {
			ax = 0xfff
		}
	}
	reg := (p.partb - 1) * 2
	p.opnset44(reg, uint8(ax))
	p.opnset44(reg+1, uint8(ax>>8))
}
func (p *Player) portaCalc(i int) {
	q := &p.parts[i]
	q.porta_num += q.porta_num2
	if q.porta_num3 == 0 {
		return
	}
	if q.porta_num3&0x8000 != 0 {
		q.porta_num3++
		q.porta_num--
	} else {
		q.porta_num3--
		q.porta_num++
	}
}
func (p *Player) volset(i int) {
	q := p.parts[i]
	if q.slotmask == 0 {
		return
	}
	cl := q.volume
	if q.volpush != 0 {
		cl = q.volpush - 1
	}
	if p.fm_voldown != 0 {
		cl = uint8(uint16(-p.fm_voldown) * uint16(cl) >> 8)
	}
	if p.fadeout_volume >= 2 {
		cl = uint8(uint16(-(p.fadeout_volume >> 1)) * uint16(cl) >> 8)
	}
	p.fmvs(i, cl)
}
func (p *Player) fmvs(i int, vol uint8) {
	q := p.parts[i]
	slotmask := q.slotmask
	volTbl := [4]uint8{128, 128, 128, 128}
	cl := ^vol
	carriers := slotmask & q.carrier
	bh := carriers
	for k := range volTbl {
		if carriers&(0x80>>k) != 0 {
			volTbl[k] = cl
		}
	}
	if cl != 255 {
		apply := func(mask, al uint8) {
			for k := range volTbl {
				if mask&(0x80>>k) == 0 {
					continue
				}
				slot := volTbl[k]
				if al&0x80 == 0 {
					volTbl[k] = slot - min(slot, al)
				} else if slot < al {
					volTbl[k] = slot - al
				} else {
					volTbl[k] = 255
				}
			}
		}
		if q.lfoswi&2 != 0 {
			mask := q.volmask & slotmask
			bh |= mask
			apply(mask, uint8(q.lfo[0].dat))
		}
		if q.lfoswi&0x20 != 0 {
			mask := q.volmask2 & slotmask
			bh |= mask
			apply(mask, uint8(q.lfo[1].dat))
		}
	}
	order := [4]struct {
		reg  uint8
		slot int
	}{{0x4c, 3}, {0x44, 2}, {0x48, 1}, {0x40, 0}}
	for k, item := range order {
		if bh&(0x80>>k) == 0 {
			continue
		}
		sum := min(255, int(volTbl[k])+int(q.slot[item.slot]))
		p.opnset(item.reg+p.partb-1, uint8(max(0, sum-128)))
	}
}
func (p *Player) volsetp(i int) {
	q := p.parts[i]
	if q.envf == 3 || (q.envf == 255 && q.eenv_count == 0) {
		return
	}
	dl := q.volume
	if q.volpush != 0 {
		dl = q.volpush - 1
	}
	if p.ssg_voldown != 0 {
		dl = uint8(uint16(-p.ssg_voldown) * uint16(dl) >> 8)
	}
	if p.fadeout_volume != 0 {
		dl = uint8(uint16(-p.fadeout_volume) * uint16(dl) >> 8)
	}
	for dl != 0 {
		if q.envf == 255 {
			if q.eenv_volume == 0 {
				dl = 0
				break
			}
			product := uint16(dl) * uint16(q.eenv_volume+1)
			v := uint8(product) >> 3
			dl = (v >> 1) + (v & 1)
		} else {
			v := dl + q.eenv_volume
			if v&0x80 != 0 || v == 0 {
				dl = 0
				break
			}
			dl = min(v, 15)
		}
		if q.lfoswi&0x22 == 0 {
			break
		}
		var ax uint16
		if q.lfoswi&2 != 0 {
			ax = q.lfo[0].dat
		}
		if q.lfoswi&0x20 != 0 {
			ax += q.lfo[1].dat
		}
		dx := uint16(dl) + ax
		if dx&0x8000 != 0 {
			dl = 0
		} else {
			dl = uint8(min(dx, 15))
		}
		break
	}
	p.opnset44(8+p.partb-1, dl)
}
func (p *Player) keyon(i int) {
	q := p.parts[i]
	if q.onkai == 255 {
		return
	}
	ch := p.partb - 1
	index := int(ch) + p.port*3
	al := p.fm_key[index] | q.slotmask
	if q.sdelay_c != 0 {
		al &= q.sdelay_m
	}
	p.fm_key[index] = al
	p.opnset44(0x28, ch|al|uint8(p.port*4))
}
func (p *Player) keyoff(i int) {
	if p.parts[i].onkai != 255 {
		p.kof1(i)
	}
}
func (p *Player) kof1(i int) {
	ch := p.partb - 1
	index := int(ch) + p.port*3
	al := p.fm_key[index] &^ p.parts[i].slotmask
	p.fm_key[index] = al
	p.opnset44(0x28, ch|al|uint8(p.port*4))
}
func (p *Player) psgmsk() (uint8, uint8) {
	bit := uint8(1) << (p.partb - 1)
	return p.opna.Reg(0, 7), bit | bit<<3
}
func (p *Player) keyonp(i int) {
	q := p.parts[i]
	if q.onkai == 255 {
		return
	}
	al, ah := p.psgmsk()
	p.opnset44(7, (al|ah)&^(ah&q.psgpat))
	if p.psnoi != p.psnoi_last {
		p.opnset44(6, p.psnoi)
		p.psnoi_last = p.psnoi
	}
}
func (p *Player) keyoffp(i int) {
	q := &p.parts[i]
	if q.onkai == 255 {
		return
	}
	if q.envf == 255 {
		q.eenv_count = 4
	} else {
		q.envf = 2
	}
}
func (p *Player) toneadrCalc(voice uint8) int {
	if p.prgdat < 0 {
		return -1
	}
	for bx := p.prgdat; bx+26 <= len(p.md); bx += 26 {
		if p.md[bx] == voice {
			return bx + 1
		}
	}
	return -1
}
func (p *Player) silenceFmpart(i int) bool {
	mask := p.parts[i].neiromask
	if mask == 0 {
		return false
	}
	reg := uint8(0x40) + p.partb - 1
	for k := 0; k < 4; k++ {
		if mask&(0x80>>k) != 0 {
			p.opnset(reg, 127)
			p.opnset(reg+0x40, 127)
		}
		reg += 4
	}
	p.kof1(i)
	return true
}
func (p *Player) neiroset(i int, voice uint8) {
	bx := p.toneadrCalc(voice)
	if bx < 0 {
		return
	}
	if !p.silenceFmpart(i) {
		p.neirosetTL(i, bx+4)
		return
	}
	algFB := p.byte(bx + 24)
	p.opnset(0xb0+p.partb-1, algFB)
	q := &p.parts[i]
	q.alg_fb = algFB
	carrier := CARRIER_TABLE[algFB&7]
	if q.volmask&15 == 0 {
		q.volmask = carrier
	}
	if q.volmask2&15 == 0 {
		q.volmask2 = carrier
	}
	q.carrier = carrier
	reg := uint8(0x30) + p.partb - 1
	for k := 0; k < 24; k++ {
		if q.neiromask&(0x80>>(k%8)) != 0 {
			p.opnset(reg, p.byte(bx+k))
		}
		reg += 4
	}
	p.neirosetTL(i, bx+4)
}
func (p *Player) neirosetTL(i, bx int) {
	p.parts[i].slot = [4]uint8{p.byte(bx), p.byte(bx + 2), p.byte(bx + 1), p.byte(bx + 3)}
}
