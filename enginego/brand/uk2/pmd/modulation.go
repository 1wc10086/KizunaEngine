package pmd

func (p *Player) lfoChange(i int) {
	q := &p.parts[i]
	q.lfo[0], q.lfo[1] = q.lfo[1], q.lfo[0]
	q.lfoswi = q.lfoswi<<4 | q.lfoswi>>4
	q.extendmode = q.extendmode<<4 | q.extendmode>>4
}
func (p *Player) lfoinitMain(i int) {
	l := &p.parts[i].lfo[0]
	l.dat, l.delay, l.speed, l.step, l.time, l.mdc = 0, l.delay2, l.speed2, l.step2, l.time2, l.mdc2
	if l.wave == 2 || l.wave == 3 {
		l.speed = 1
	} else {
		l.speed++
	}
}
func (p *Player) lfo(i int) bool {
	l := &p.parts[i].lfo[0]
	if l.delay != 0 {
		l.delay--
		return false
	}
	old := l.dat
	p.lfoMain(i)
	return l.dat != old
}
func (p *Player) lfoMain(i int) {
	l := &p.parts[i].lfo[0]
	var rnd uint16
	hasRnd := l.speed == 1 && l.wave == 3
	if hasRnd {
		step := int16(int8(l.step))
		if step < 0 {
			step = -step
		}
		ax := uint16(step) * uint16(l.time)
		rnd = p.rnd(ax+ax) - ax
	}
	if l.speed != 1 {
		if l.speed != 255 {
			l.speed--
		}
		return
	}
	l.speed = l.speed2
	wave := l.wave
	mdInc := false
	switch wave {
	case 0, 4, 5:
		step := int16(int8(l.step))
		delta := step
		if wave == 5 {
			abs := step
			if abs < 0 {
				abs = -abs
			}
			delta *= abs
		}
		l.dat += uint16(delta)
		mdInc = l.dat == 0
		if l.time != 255 {
			l.time--
			if l.time == 0 {
				l.time = l.time2
				if wave != 4 {
					l.time += l.time
				}
				l.step = -l.step
			}
		}
	case 1:
		l.dat += uint16(int16(int8(l.step)))
		if l.time != 255 {
			l.time--
			if l.time == 0 {
				l.dat = -l.dat
				mdInc = true
				l.time = l.time2 + l.time2
			}
		}
	case 2:
		l.dat = uint16(int16(int8(l.step)) * int16(int8(l.time)))
		mdInc = true
		l.step = -l.step
	case 6:
		if l.time != 0 {
			if l.time != 255 {
				l.time--
			}
			l.dat += uint16(int16(int8(l.step)))
		}
	default:
		if hasRnd {
			l.dat = rnd
		}
		mdInc = true
	}
	if mdInc {
		p.mdInc(i)
	}
}
func (p *Player) mdInc(i int) {
	l := &p.parts[i].lfo[0]
	l.mdspd--
	if l.mdspd != 0 {
		return
	}
	l.mdspd = l.mdspd2
	if l.mdc == 0 {
		return
	}
	if l.mdc&0x80 == 0 {
		l.mdc--
	}
	step, depth := l.step, l.mdepth
	if step&0x80 != 0 {
		al := -step + depth
		if al&0x80 != 0 {
			if depth&0x80 != 0 {
				l.step = 0
			} else {
				l.step = 0x81
			}
		} else {
			l.step = -al
		}
	} else {
		al := step + depth
		if al&0x80 != 0 {
			if depth&0x80 != 0 {
				l.step = 0
			} else {
				l.step = 0x7f
			}
		} else {
			l.step = al
		}
	}
}
func (p *Player) rnd(maximum uint16) uint16 {
	ax := (259*p.seed + 3) & 0x7fff
	p.seed = ax
	return uint16(uint32(ax) * uint32(maximum) / 32767)
}
func (p *Player) lfoinit(i int, al uint8) uint8 {
	q := &p.parts[i]
	if al&15 == 0xc {
		al = q.onkai_def
	}
	q.onkai_def = al
	if al&15 == 15 {
		p.lfoExit(i)
		return al
	}
	q.porta_num = 0
	if p.tieflag&1 == 0 {
		p.lfin1(i)
	} else {
		p.lfoExit(i)
	}
	return al
}
func (p *Player) lfoinitp(i int, al uint8) uint8 {
	q := &p.parts[i]
	if al&15 == 0xc {
		al = q.onkai_def
	}
	q.onkai_def = al
	if al&15 != 15 {
		q.porta_num = 0
		if p.tieflag&1 == 0 {
			p.seinit(i)
			return al
		}
	}
	p.softEnv(i)
	p.lfoExit(i)
	return al
}
func (p *Player) lfoExit(i int) {
	if p.parts[i].lfoswi&3 != 0 {
		p.lfo(i)
	}
	if p.parts[i].lfoswi&0x30 != 0 {
		p.lfoChange(i)
		p.lfo(i)
		p.lfoChange(i)
	}
}
func (p *Player) lfin1(i int) {
	q := &p.parts[i]
	q.hldelay_c = q.hldelay
	if q.hldelay != 0 && i < 6 {
		p.opnset(0xb4+p.partb-1, q.fmpan&0xc0)
	}
	q.sdelay_c = q.sdelay
	cl := q.lfoswi
	if cl&3 != 0 {
		if cl&4 == 0 {
			p.lfoinitMain(i)
		}
		p.lfo(i)
	}
	if cl&0x30 != 0 {
		p.lfoChange(i)
		if cl&0x40 == 0 {
			p.lfoinitMain(i)
		}
		p.lfo(i)
		p.lfoChange(i)
	}
}
func (p *Player) seinit(i int) {
	q := &p.parts[i]
	if q.envf == 255 {
		q.eenv_arc = q.eenv_ar - 16
		dr := q.eenv_dr - 16
		if dr&0x80 != 0 {
			dr += dr
		}
		q.eenv_drc = dr
		sr := q.eenv_sr - 16
		if sr&0x80 != 0 {
			sr += sr
		}
		q.eenv_src = sr
		q.eenv_rrc = q.eenv_rr*2 - 16
		q.eenv_volume, q.eenv_count = q.eenv_al, 1
		p.extSSGEnvMain(i)
	} else {
		q.envf, q.eenv_volume, q.eenv_ar = 0, 0, q.eenv_arc
		if q.eenv_ar == 0 {
			q.envf, q.eenv_volume = 1, q.eenv_dr
		}
		q.eenv_sr, q.eenv_rr = q.eenv_src, q.eenv_rrc
	}
	p.lfin1(i)
}
func (p *Player) softEnv(i int) bool {
	q := &p.parts[i]
	if q.envf == 255 {
		return p.extSSGEnvMain(i)
	}
	old := q.eenv_volume
	clamp := func() {
		if q.eenv_volume >= 15 && q.eenv_volume < 0xf1 {
			q.eenv_volume = 0xf1
		}
	}
	switch q.envf {
	case 0:
		q.eenv_ar--
		if q.eenv_ar == 0 {
			q.envf, q.eenv_volume = 1, q.eenv_dr
		}
	case 2:
		if q.eenv_rr == 0 {
			q.eenv_volume = 0xf1
		} else {
			q.eenv_rr--
			if q.eenv_rr == 0 {
				q.eenv_rr = q.eenv_rrc
				q.eenv_volume--
				clamp()
			}
		}
	default:
		if q.eenv_sr != 0 {
			q.eenv_sr--
			if q.eenv_sr == 0 {
				q.eenv_sr = q.eenv_src
				q.eenv_volume--
				clamp()
			}
		}
	}
	return q.eenv_volume != old
}
func (p *Player) extSSGEnvMain(i int) bool {
	q := &p.parts[i]
	if q.eenv_count == 0 {
		return false
	}
	old := q.eenv_volume
	switch q.eenv_count {
	case 1:
		arc := q.eenv_arc
		if (arc-1)&0x80 != 0 {
			if q.eenv_ar != 0 {
				q.eenv_arc++
			}
		} else {
			q.eenv_volume += arc
			if q.eenv_volume >= 15 {
				q.eenv_volume = 15
				q.eenv_count++
				if q.eenv_sl == 15 {
					q.eenv_count++
				}
			} else {
				q.eenv_arc = q.eenv_ar - 16
			}
		}
	case 2:
		drc := q.eenv_drc
		if (drc-1)&0x80 != 0 {
			if q.eenv_dr != 0 {
				q.eenv_drc++
			}
		} else if q.eenv_volume < drc || q.eenv_volume-drc < q.eenv_sl {
			q.eenv_volume = q.eenv_sl
			q.eenv_count++
		} else {
			q.eenv_volume -= drc
			dr := q.eenv_dr - 16
			if dr&0x80 != 0 {
				dr += dr
			}
			q.eenv_drc = dr
		}
	case 3:
		src := q.eenv_src
		if (src-1)&0x80 != 0 {
			if q.eenv_sr != 0 {
				q.eenv_src++
			}
		} else {
			q.eenv_volume -= min(q.eenv_volume, src)
			sr := q.eenv_sr - 16
			if sr&0x80 != 0 {
				sr += sr
			}
			q.eenv_src = sr
		}
	default:
		rrc := q.eenv_rrc
		if (rrc-1)&0x80 != 0 {
			if q.eenv_rr != 0 {
				q.eenv_rrc++
			}
		} else {
			q.eenv_volume -= min(q.eenv_volume, rrc)
			q.eenv_rrc = q.eenv_rr*2 - 16
		}
	}
	return q.eenv_volume != old
}
