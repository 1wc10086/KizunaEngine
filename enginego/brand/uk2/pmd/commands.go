package pmd

func (p *Player) calcTbTempo() {
	bl := -p.tempo_d
	al := uint8(255)
	if bl >= 18 {
		al = uint8(0x112c / uint16(bl))
		if uint8(0x112c%uint16(bl))&0x80 != 0 {
			al++
		}
	}
	p.tempo_48, p.tempo_48_push = al, al
}
func (p *Player) calcTempoTb() {
	bl := p.tempo_48
	var al uint8
	if bl >= 18 {
		al = -uint8(0x112c / uint16(bl))
		if uint8(0x112c%uint16(bl))&0x80 != 0 {
			al--
		}
	}
	p.tempo_d, p.tempo_d_push = al, al
}
func (p *Player) comt(si *int) {
	al := p.arg(si)
	if al < 251 {
		p.tempo_d, p.tempo_d_push = al, al
		p.calcTbTempo()
		return
	}
	arg := p.arg(si)
	switch al {
	case 255:
		p.tempo_48 = max(arg, 18)
		p.tempo_48_push = p.tempo_48
		p.calcTempoTb()
	case 254:
		value := uint8(min(max(int(p.tempo_d_push)+int(int8(arg)), 0), 250))
		p.tempo_d, p.tempo_d_push = value, value
		p.calcTbTempo()
	default:
		value := uint8(min(max(int(p.tempo_48_push)+int(int8(arg)), 18), 255))
		p.tempo_48, p.tempo_48_push = value, value
		p.calcTempoTb()
	}
}
func (p *Player) fadeout() {
	speed := p.fadeout_speed
	if speed == 0 {
		return
	}
	value := speed + p.fadeout_volume
	carry := value < speed
	if speed&0x80 == 0 {
		if carry {
			p.fadeout_volume, p.fadeout_speed = 255, 0
			p.Stop()
		} else {
			p.fadeout_volume = value
		}
	} else if carry {
		p.fadeout_volume = value
	} else {
		p.fadeout_volume, p.fadeout_speed = 0, 0
		p.volset2r(p.rhyvol)
	}
}
func (p *Player) arg(si *int) uint8 {
	value := p.byte(*si)
	*si++
	return value
}
func (p *Player) argWord(si *int) uint16 {
	value := word(p.md, *si)
	*si += 2
	return value
}
func (p *Player) command(i int, k kind, cmd uint8, si *int) bool {
	isFM, isSSG, isRhythm := k == fm, k == ssg, k == rhythm
	q := &p.parts[i]
	volumeMax := uint8(15)
	step := uint8(1)
	if isFM {
		volumeMax, step = 127, 4
	}
	switch {
	case cmd == 0xff && isFM:
		voice := p.arg(si)
		q.voicenum = voice
		if q.partmask != 0 {
			if bx := p.toneadrCalc(voice); bx >= 0 {
				q.alg_fb = p.byte(bx + 24)
				p.neirosetTL(i, bx+4)
			}
		} else {
			p.neiroset(i, voice)
		}
	case cmd == 0xfe && !isRhythm:
		q.qdata = p.arg(si)
		q.qdat3 = 0
	case cmd == 0xfd:
		q.volume = p.arg(si)
	case cmd == 0xfc:
		p.comt(si)
	case cmd == 0xfb:
		p.tieflag |= 1
	case cmd == 0xfa:
		q.detune = p.argWord(si)
	case cmd == 0xf9:
		at := int(p.argWord(si)) + 1
		if at < len(p.md) {
			p.md[at] = 0
		}
	case cmd == 0xf8:
		count := p.arg(si)
		jump := true
		if count != 0 {
			counter := p.byte(*si) + 1
			if *si >= 0 && *si < len(p.md) {
				p.md[*si] = counter
			}
			jump = counter != count
		}
		*si++
		if jump {
			*si = int(p.argWord(si)) + 2
		} else {
			*si += 2
		}
	case cmd == 0xf7:
		bx := int(p.argWord(si))
		if p.byte(bx)-1 == p.byte(bx+1) {
			*si = bx + 4
		}
	case cmd == 0xf6:
		q.partloop = *si
	case cmd == 0xf5 && !isRhythm:
		q.shift = p.arg(si)
	case cmd == 0xf4:
		q.volume = min(q.volume+step, volumeMax)
	case cmd == 0xf3:
		q.volume -= min(q.volume, step)
	case cmd == 0xf2 && !isRhythm:
		p.lfoset(i, si)
	case cmd == 0xf1 && !isRhythm:
		al := p.arg(si)
		if al&0xf8 != 0 {
			al = 1
		}
		q.lfoswi = q.lfoswi&0xf8 | al&7
		p.lfoinitMain(i)
	case cmd == 0xf0 && isSSG:
		var env [4]uint8
		for j := range env {
			if *si >= 0 && *si < len(p.md) {
				env[j] = p.md[*si]
			}
			*si++
		}
		q.eenv_ar, q.eenv_arc, q.eenv_dr = env[0], env[0], env[1]
		q.eenv_sr, q.eenv_src, q.eenv_rr, q.eenv_rrc = env[2], env[2], env[3], env[3]
		if q.envf == 255 {
			q.envf, q.eenv_volume = 2, 0xf1
		}
	case cmd == 0xef:
		reg, value := p.arg(si), p.arg(si)
		p.opnset(reg, value)
	case cmd == 0xee && isSSG:
		p.psnoi = p.arg(si)
	case cmd == 0xed && isSSG:
		q.psgpat = p.arg(si)
	case cmd == 0xec && isFM:
		p.panset(i, p.arg(si))
	case cmd == 0xeb:
		p.rhykey(p.arg(si))
	case cmd == 0xea:
		al := p.arg(si)
		p.rhythmLevel(al, 0xc0, al&31)
	case cmd == 0xe9:
		al := p.arg(si)
		p.rhythmLevel(al, 0x1f, (al&3)<<6)
	case cmd == 0xe8:
		dl := p.arg(si)
		if p.rhythm_voldown != 0 {
			dl = uint8(uint16(-p.rhythm_voldown) * uint16(dl) >> 8)
		}
		p.volset2r(dl)
	case cmd == 0xe7 && !isRhythm:
		q.shift += p.arg(si)
	case cmd == 0xe6:
		al := int8(p.arg(si))
		p.volset2r(uint8(min(max(int(p.rhyvol)+int(al), 0), 63)))
	case cmd == 0xe5:
		index := min(max(int(p.arg(si)), 1), 6) - 1
		delta := int8(p.arg(si))
		level := uint8(min(max(int(p.rdat[index]&31)+int(delta), 0), 31))
		p.rdat[index] = p.rdat[index]&0xe0 | level
		p.opnset44(0x18+uint8(index), p.rdat[index])
	case cmd == 0xe4 && isFM:
		q.hldelay = p.arg(si)
	case cmd == 0xe3:
		q.volume = min(q.volume+p.arg(si), volumeMax)
	case cmd == 0xe2:
		al := p.arg(si)
		q.volume -= min(q.volume, al)
	case cmd == 0xe1 && isFM:
		q.fmpan = q.fmpan&0xc0 | p.arg(si)
		if q.partmask == 0 {
			p.opnset(0xb4+p.partb-1, p.calcPanout(i))
		}
	case cmd == 0xe0 && isFM:
		p.opnset44(0x22, p.arg(si))
	case cmd == 0xdf:
		p.syousetu_lng = p.arg(si)
	case cmd == 0xde:
		q.volpush = min(p.arg(si)+q.volume, volumeMax) + 1
		p.volpush_flag = 1
	case cmd == 0xdd:
		al := p.arg(si)
		q.volpush = min(q.volume-min(q.volume, al), 254) + 1
		p.volpush_flag = 1
	case cmd == 0xdc:
		p.status = p.arg(si)
	case cmd == 0xdb:
		p.status += p.arg(si)
	case cmd == 0xda && isFM:
		return p.porta(i, si, false)
	case cmd == 0xda && isSSG:
		return p.porta(i, si, true)
	case cmd == 0xd6 && !isRhythm:
		speed, depth := p.arg(si), p.arg(si)
		q.lfo[0].mdspd, q.lfo[0].mdspd2, q.lfo[0].mdepth = speed, speed, depth
	case cmd == 0xd5:
		q.detune += p.argWord(si)
	case cmd == 0xd2:
		p.fadeout_speed = p.arg(si)
	case cmd == 0xd0 && isSSG:
		al := int8(p.arg(si))
		p.psnoi = uint8(min(max(int(p.psnoi)+int(al), 0), 31))
	case cmd == 0xcf && isFM:
		p.slotmaskSet(i, p.arg(si))
	case cmd == 0xce || cmd == 0xc6:
		*si += 6
	case cmd == 0xcd && isSSG:
		ar, dr, sr := p.arg(si)&31, p.arg(si)&31, p.arg(si)&31
		rrsl, al := p.arg(si), p.arg(si)&15
		q.eenv_ar, q.eenv_dr, q.eenv_sr = ar, dr, sr
		q.eenv_rr, q.eenv_sl, q.eenv_al = rrsl&15, (rrsl>>4)^15, al
		if q.envf != 255 {
			q.envf, q.eenv_count, q.eenv_volume = 255, 4, 0
		}
	case cmd == 0xcd:
		*si += 5
	case cmd == 0xcc && isSSG:
		q.extendmode = q.extendmode&0xfe | p.arg(si)&1
	case cmd == 0xcb && !isRhythm:
		q.lfo[0].wave = p.arg(si)
	case cmd == 0xca && !isRhythm:
		q.extendmode = q.extendmode&0xfd | (p.arg(si)&1)<<1
	case cmd == 0xc9 && isSSG:
		q.extendmode = q.extendmode&0xfb | (p.arg(si)&1)<<2
	case cmd == 0xc8 || cmd == 0xc7:
		*si += 3
	case cmd == 0xc5 && isFM:
		al := p.arg(si)
		q.volmask = q.carrier
		if al&15 != 0 {
			q.volmask = (al&15)<<4 | 15
		}
	case cmd == 0xc4 && !isRhythm:
		q.qdatb = p.arg(si)
	case cmd == 0xc3 && isFM:
		al := p.arg(si)
		*si++
		pan := uint8(2)
		if al == 0 {
			pan = 3
		} else if al&0x80 != 0 {
			pan = 1
		}
		p.panset(i, pan)
	case cmd == 0xc3:
		*si += 2
	case cmd == 0xc2 && !isRhythm:
		delay := p.arg(si)
		q.lfo[0].delay, q.lfo[0].delay2 = delay, delay
		p.lfoinitMain(i)
	case cmd == 0xc1:
	case cmd == 0xc0:
		al := p.arg(si)
		if al >= 2 {
			value := p.arg(si)
			switch al {
			case 255:
				p.fm_voldown = value
			case 0xfd:
				p.ssg_voldown = value
			case 0xf9:
				p.rhythm_voldown = value
			}
		}
	case cmd == 0xbf && !isRhythm:
		p.lfoChange(i)
		p.lfoset(i, si)
		p.lfoChange(i)
	case cmd == 0xbe && !isRhythm:
		q.lfoswi = q.lfoswi&0x8f | (p.arg(si)&7)<<4
		p.lfoChange(i)
		p.lfoinitMain(i)
		p.lfoChange(i)
	case cmd == 0xbd && !isRhythm:
		speed, depth := p.arg(si), p.arg(si)
		q.lfo[1].mdspd, q.lfo[1].mdspd2, q.lfo[1].mdepth = speed, speed, depth
	case cmd == 0xbc && !isRhythm:
		q.lfo[1].wave = p.arg(si)
	case cmd == 0xbb && !isRhythm:
		q.extendmode = q.extendmode&0xdf | (p.arg(si)&1)<<5
	case cmd == 0xba && isFM:
		al := p.arg(si)
		q.volmask2 = q.carrier
		if al&15 != 0 {
			q.volmask2 = (al&15)<<4 | 15
		}
	case cmd == 0xb9 && !isRhythm:
		delay := p.arg(si)
		p.lfoChange(i)
		q.lfo[0].delay, q.lfo[0].delay2 = delay, delay
		p.lfoinitMain(i)
		p.lfoChange(i)
	case cmd == 0xb8 && isFM:
		p.tlSet(i, si)
	case cmd == 0xb5 && isFM:
		mask, delay := p.arg(si)&15, p.arg(si)
		q.sdelay_m, q.sdelay, q.sdelay_c = (mask^15)<<4, delay, delay
	case cmd == 0xb8 || cmd == 0xb5 || cmd == 0xd6 || cmd == 0xbd:
		*si += 2
	case cmd == 0xbf:
		*si += 4
	case cmd == 0xb7 && !isRhythm:
		al := p.arg(si)
		index := al >> 7
		value := al & 127
		if value == 0 {
			value = 255
		}
		q.lfo[index].mdc, q.lfo[index].mdc2 = value, value
	case cmd == 0xb6 && isFM:
		p.fbSet(i, p.arg(si))
	case cmd == 0xb4:
		*si += 16
	case cmd == 0xb3 && !isRhythm:
		q.qdat2 = p.arg(si)
	case cmd == 0xb2 && !isRhythm:
		q.shift_def = p.arg(si)
	case cmd == 0xb1 && !isRhythm:
		q.qdat3 = p.arg(si)
	case cmd == 0xf2 || cmd == 0xf0:
		*si += 4
	case cmd < 0xb1:
		*si--
		if *si >= 0 && *si < len(p.md) {
			p.md[*si] = 0x80
		}
	default:
		*si++
	}
	return continueFlow
}
func (p *Player) lfoset(i int, si *int) {
	delay, speed, step, ticks := p.arg(si), p.arg(si), p.arg(si), p.arg(si)
	l := &p.parts[i].lfo[0]
	l.delay, l.delay2, l.speed, l.speed2, l.step, l.step2, l.time, l.time2 = delay, delay, speed, speed, step, step, ticks, ticks
	p.lfoinitMain(i)
}
func (p *Player) porta(i int, si *int, isSSG bool) bool {
	q := &p.parts[i]
	if q.partmask != 0 {
		*si++
		return continueFlow
	}
	al := p.arg(si)
	if isSSG {
		al = p.lfoinitp(i, al)
		p.fnumsetp(i, p.oshift(i, al))
	} else {
		al = p.lfoinit(i, al)
		p.fnumset(i, p.oshift(i, al))
	}
	from, onkai := q.fnum, q.onkai
	al = p.oshift(i, p.arg(si))
	if isSSG {
		p.fnumsetp(i, al)
	} else {
		p.fnumset(i, al)
	}
	to := q.fnum
	q.onkai, q.fnum = onkai, from
	ax := int32(int16(to)) - int32(int16(from))
	if !isSSG {
		octaveDiff := int8((uint8(to>>8)&0x38)-(uint8(from>>8)&0x38)) >> 3
		ax = int32(octaveDiff)*0x26a + int32(to&0x7ff) - int32(from&0x7ff)
	}
	length := p.arg(si)
	q.leng = length
	*si = p.calcQ(i, *si)
	p.setPorta(i, ax, length)
	return portaNote
}
func (p *Player) setPorta(i int, ax int32, length uint8) {
	ax = int32(int16(ax))
	divisor := int32(max(length, 1))
	q := &p.parts[i]
	q.porta_num2, q.porta_num3 = uint16(ax/divisor), uint16(ax%divisor)
	q.lfoswi |= 8
}
func (p *Player) calcPanout(i int) uint8 {
	q := p.parts[i]
	if q.hldelay_c != 0 {
		return q.fmpan & 0xc0
	}
	return q.fmpan
}
func (p *Player) panset(i int, al uint8) {
	pan := (al>>2 | al<<6) & 0xc0
	q := &p.parts[i]
	q.fmpan = q.fmpan&0x3f | pan
	if q.partmask == 0 {
		p.opnset(0xb4+p.partb-1, p.calcPanout(i))
	}
}
func (p *Player) rhykey(al uint8) {
	if al == 0 {
		return
	}
	if al&0x80 == 0 {
		for n := range p.rdat {
			if al&(1<<n) != 0 {
				p.opnset44(0x18+uint8(n), p.rdat[n])
			}
		}
	}
	p.opnset44(0x10, al)
}
func (p *Player) rhythmLevel(al, keep, value uint8) {
	index := al >> 5
	if index < 1 || index > 6 {
		return
	}
	p.rdat[index-1] = p.rdat[index-1]&keep | value
	p.opnset44(0x18+index-1, p.rdat[index-1])
}
func (p *Player) volset2r(dl uint8) {
	p.rhyvol = dl
	value := dl
	if p.fadeout_volume != 0 {
		value = uint8(uint16(^p.fadeout_volume) * uint16(dl) >> 8)
	}
	p.opnset44(0x11, value)
}
func (p *Player) slotmaskSet(i int, al uint8) {
	q := &p.parts[i]
	q.carrier = CARRIER_TABLE[q.alg_fb&7]
	if al&15 != 0 {
		q.carrier = (al & 15) << 4
	}
	mask := al & 0xf0
	if q.slotmask == mask {
		return
	}
	q.slotmask = mask
	if mask == 0 {
		q.partmask |= 0x20
	} else {
		q.partmask &= 0xdf
	}
	var neiromask uint8
	if mask&0x80 != 0 {
		neiromask |= 0x11
	}
	if mask&0x40 != 0 {
		neiromask |= 0x44
	}
	if mask&0x20 != 0 {
		neiromask |= 0x22
	}
	if mask&0x10 != 0 {
		neiromask |= 0x88
	}
	q.neiromask = neiromask
}
func (p *Player) tlSet(i int, si *int) {
	al, dl := p.arg(si), p.arg(si)
	q := &p.parts[i]
	slots := al & 15 & (q.slotmask >> 4)
	write := q.partmask == 0
	regs := [4]uint8{0, 8, 4, 12}
	base := 0x40 + p.partb - 1
	for bit, offset := range regs {
		if slots&(1<<bit) == 0 {
			continue
		}
		value := dl & 127
		if al&0x80 != 0 {
			value = q.slot[bit] + dl
			if value&0x80 != 0 {
				if dl&0x80 != 0 {
					value = 0
				} else {
					value = 127
				}
			}
		}
		q.slot[bit] = value
		if write {
			p.opnset(base+offset, value)
		}
	}
}
func (p *Player) fbSet(i int, al uint8) {
	q := &p.parts[i]
	fb := (al & 7) << 3
	if al&0x80 != 0 {
		delta := int8(al & 7)
		if al&0x40 != 0 {
			delta = int8(al)
		}
		fb = uint8(min(max(int((q.alg_fb>>3)&7)+int(delta), 0), 7)) << 3
	}
	value := q.alg_fb&7 | fb
	p.opnset(0xb0+p.partb-1, value)
	q.alg_fb = value
}

// fmBlockCalc normalizes a detuned or sliding F-number across octaves.
func fmBlockCalc(cx, ax *uint16) {
	for {
		if *ax&0x8000 == 0 && *ax >= 0x26a {
			if *ax < 0x26a*2 {
				return
			}
			*cx += 0x800
			if *cx == 0x4000 {
				*cx = 0x3800
				if *ax >= 0x800 {
					*ax = 0x7ff
				}
				return
			}
			*ax -= 0x26a
		} else {
			if *cx < 0x800 {
				*cx = 0
				if *ax&0x8000 != 0 || *ax < 8 {
					*ax = 8
				}
				return
			}
			*cx -= 0x800
			*ax += 0x26a
		}
	}
}
