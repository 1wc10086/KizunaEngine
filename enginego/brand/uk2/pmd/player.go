// Package pmd ports KAJA PMD v4.8 score playback from siglus_rs (MPL-2.0).
package pmd

import "kizuna/enginego/brand/uk2/opna"

const (
	partCount = 11
	partJ     = 9
	partK     = 10
)

var FNUM_DATA = [...]uint16{
	0x026a, 0x028f, 0x02b6, 0x02df, 0x030b, 0x0339, 0x036a, 0x039e, 0x03d5, 0x0410, 0x044e, 0x048f,
}
var PSG_TUNE_DATA = [...]uint16{
	0x0ee8, 0x0e12, 0x0d48, 0x0c89, 0x0bd5, 0x0b2b, 0x0a8a, 0x09f3, 0x0964, 0x08dd, 0x085e, 0x07e6,
}
var CARRIER_TABLE = [...]uint8{0x80, 0x80, 0x80, 0x80, 0xa0, 0xe0, 0xe0, 0xf0}

type lfo struct {
	delay  uint8
	speed  uint8
	step   uint8
	time   uint8
	delay2 uint8
	speed2 uint8
	step2  uint8
	time2  uint8
	mdepth uint8
	mdspd  uint8
	mdspd2 uint8
	wave   uint8
	mdc    uint8
	mdc2   uint8
	dat    uint16
}

type part struct {
	address     int
	partloop    int
	leng        uint8
	qdat        uint8
	qdata       uint8
	qdatb       uint8
	qdat2       uint8
	qdat3       uint8
	keyoff_flag uint8
	onkai       uint8
	onkai_def   uint8
	fnum        uint16
	detune      uint16
	porta_num   uint16
	porta_num2  uint16
	porta_num3  uint16
	volume      uint8
	volpush     uint8
	shift       uint8
	shift_def   uint8
	voicenum    uint8
	alg_fb      uint8
	slot        [4]uint8
	carrier     uint8
	slotmask    uint8
	neiromask   uint8
	volmask     uint8
	volmask2    uint8
	partmask    uint8
	lfoswi      uint8
	extendmode  uint8
	lfo         [2]lfo
	fmpan       uint8
	hldelay     uint8
	hldelay_c   uint8
	sdelay      uint8
	sdelay_c    uint8
	sdelay_m    uint8
	psgpat      uint8
	envf        uint8
	eenv_ar     uint8
	eenv_arc    uint8
	eenv_dr     uint8
	eenv_drc    uint8
	eenv_sr     uint8
	eenv_src    uint8
	eenv_rr     uint8
	eenv_rrc    uint8
	eenv_sl     uint8
	eenv_al     uint8
	eenv_count  uint8
	eenv_volume uint8
}

type Player struct {
	opna           *opna.Chip
	md             []byte
	parts          [partCount]part
	prgdat         int
	radtbl         int
	rhyadr         int
	playing        bool
	port           int
	partb          uint8
	tempo_d        uint8
	tempo_48       uint8
	tempo_d_push   uint8
	tempo_48_push  uint8
	tieflag        uint8
	volpush_flag   uint8
	lfo_switch     uint8
	fm_key         [6]uint8
	psnoi          uint8
	psnoi_last     uint8
	rdat           [6]uint8
	rhyvol         uint8
	fm_voldown     uint8
	ssg_voldown    uint8
	rhythm_voldown uint8
	fadeout_volume uint8
	fadeout_speed  uint8
	status         uint8
	syousetu_lng   uint8
	seed           uint16
	timer          uint32
	timer_a        uint32
}

type kind uint8

const (
	fm kind = iota
	ssg
	rhythm
)
const (
	continueFlow = false
	portaNote    = true
)

func word(data []byte, at int) uint16 {
	var value uint16
	if at >= 0 && at < len(data) {
		value = uint16(data[at])
	}
	if at+1 >= 0 && at+1 < len(data) {
		value |= uint16(data[at+1]) << 8
	}
	return value
}

func New() *Player {
	p := &Player{opna: opna.New(), md: []byte{0x80}, prgdat: -1, rhyadr: -1, partb: 1, tempo_d: 200, tempo_d_push: 200, rdat: [6]uint8{0xcf, 0xcf, 0xcf, 0xcf, 0xcf, 0xcf}, rhyvol: 48, syousetu_lng: 96}
	p.silence()
	return p
}
func (p *Player) IsPlaying() bool { return p.playing }
func (p *Player) Start(file []byte) {
	p.Stop()
	if len(file) < 2+2*partCount {
		return
	}
	p.md = append([]byte(nil), file[1:]...)
	p.dataInit()
	p.playInit()
	p.opnInit()
	p.tempo_d, p.tempo_d_push = 200, 200
	p.calcTbTempo()
	p.syousetu_lng = 96
	p.timer = 0
	p.playing = true
}
func (p *Player) FadeOut(speed uint8) {
	if p.playing {
		p.fadeout_speed = speed
	}
}
func (p *Player) Stop() {
	p.playing = false
	p.fadeout_speed = 0
	p.fadeout_volume = 255
	p.silence()
	p.fadeout_volume = 0
}

// Sample advances both driver interrupts in the same clock domain as OPNA.
func (p *Player) Sample() (float32, float32) {
	if p.playing {
		if p.timer == 0 {
			p.mmain()
			p.timer = (256 - uint32(p.tempo_d)) * 16
		}
		p.timer--
		p.timer_a++
		if p.timer_a >= uint32(511) {
			p.timer_a = 0
			p.fadeout()
		}
	}
	return p.opna.Sample()
}
func (p *Player) opnset(reg, value uint8)   { p.opna.Write(p.port, reg, value) }
func (p *Player) opnset44(reg, value uint8) { p.opna.Write(0, reg, value) }
func (p *Player) silence() {
	for port := 0; port < 2; port++ {
		for ch := uint8(0); ch < 3; ch++ {
			for slot := uint8(0); slot < 4; slot++ {
				p.opna.Write(port, 0x80+slot*4+ch, 0xff)
			}
		}
	}
	for _, ch := range []uint8{0, 1, 2, 4, 5, 6} {
		p.opna.Write(0, 0x28, ch)
	}
	p.opna.Write(0, 7, 0xbf)
	p.opna.Write(0, 0x10, 0xff)
}
func (p *Player) opnInit() {
	p.opnset44(0x29, 0x83)
	p.psnoi = 0
	p.opnset44(6, 0)
	p.psnoi_last = 0
	for port := 0; port < 2; port++ {
		for reg := uint8(0x90); reg < 0x9f; reg++ {
			if reg&3 != 3 {
				p.opna.Write(port, reg, 0)
			}
		}
		for ch := uint8(0); ch < 3; ch++ {
			p.opna.Write(port, 0xb4+ch, 0xc0)
		}
	}
	p.opnset44(0x22, 0)
	p.rdat = [6]uint8{0xcf, 0xcf, 0xcf, 0xcf, 0xcf, 0xcf}
	p.opnset44(0x10, 0xff)
	level := uint8(48)
	if p.rhythm_voldown != 0 {
		level = uint8((uint16(level<<2)*uint16(-p.rhythm_voldown))>>8) >> 2
	}
	p.rhyvol = level
	p.opnset44(0x11, level)
}
func (p *Player) dataInit() {
	p.fadeout_volume, p.fadeout_speed = 0, 0
	p.parts = [partCount]part{}
	for i := range p.parts {
		p.parts[i].onkai, p.parts[i].onkai_def = 255, 255
	}
	p.tieflag, p.status = 0, 0
	p.fm_key = [6]uint8{}
	p.syousetu_lng = 96
	p.volpush_flag = 0
}
func (p *Player) playInit() {
	const tableSize = 2 * (partCount + 1)
	p.prgdat = -1
	if int(p.md[0]) != tableSize {
		p.prgdat = int(word(p.md, tableSize))
	}
	for i := range p.parts {
		a := int(word(p.md, i*2))
		if p.byte(a) == 0x80 || i == partJ {
			a = 0
		}
		q := &p.parts[i]
		q.address, q.leng, q.keyoff_flag = a, 1, 255
		q.lfo[0].mdc, q.lfo[0].mdc2, q.lfo[1].mdc, q.lfo[1].mdc2 = 255, 255, 255, 255
		q.onkai, q.onkai_def = 255, 255
		if i < 6 {
			q.volume, q.fmpan, q.slotmask, q.neiromask = 108, 0xc0, 0xf0, 255
		} else if i < 9 {
			q.volume, q.psgpat, q.envf = 8, 7, 3
		} else if i == partK {
			q.volume = 15
		}
	}
	p.radtbl = int(word(p.md, partCount*2))
	p.rhyadr = -1
}
func (p *Player) mmain() {
	for i := 6; i < 9; i++ {
		p.selectPart(i)
		p.psgmain(i)
	}
	for _, i := range []int{3, 4, 5, 0, 1, 2} {
		p.selectPart(i)
		p.fmmain(i)
	}
	p.port = 0
	p.rhythmmain()
}
func (p *Player) selectPart(i int) {
	p.partb = uint8(i%3) + 1
	p.port = 0
	if i >= 3 && i < 6 {
		p.port = 1
	}
}
func (p *Player) byte(at int) uint8 {
	if at >= 0 && at < len(p.md) {
		return p.md[at]
	}
	return 0x80
}
func (p *Player) fmmain(i int) {
	q := &p.parts[i]
	si := q.address
	if si == 0 {
		return
	}
	q.leng--
	if q.keyoff_flag&3 == 0 && q.leng <= q.qdat {
		p.keyoff(i)
		q.keyoff_flag = 255
	}
	if q.leng != 0 {
		p.mpexit(i)
		return
	}
	q.lfoswi &= 0xf7
	for count := 0; count < 65536; count++ {
		al := p.byte(si)
		si++
		if al < 0x80 {
			al = p.oshift(i, p.lfoinit(i, al))
			p.fnumset(i, al)
			q.leng = p.byte(si)
			si++
			si = p.calcQ(i, si)
			p.portaReturn(i, si)
			return
		}
		if al == 0x80 {
			q.address = si - 1
			q.onkai = 255
			if q.partloop == 0 {
				p.mpexit(i)
				return
			}
			si = q.partloop
			continue
		}
		if p.command(i, fm, al, &si) == portaNote {
			p.portaReturn(i, si)
			return
		}
	}
	q.address = 0
}
func (p *Player) portaReturn(i, si int) {
	p.volpushCheck(i)
	p.volset(i)
	p.otodasi(i)
	p.keyon(i)
	p.noteStarted(i, si)
}
func (p *Player) volpushCheck(i int) {
	q := &p.parts[i]
	if q.volpush != 0 && q.onkai != 255 {
		p.volpush_flag--
		if p.volpush_flag != 0 {
			p.volpush_flag, q.volpush = 0, 0
		}
	}
}
func (p *Player) noteStarted(i, si int) {
	q := &p.parts[i]
	q.address = si
	p.tieflag, p.volpush_flag = 0, 0
	q.keyoff_flag = 0
	if p.byte(si) == 0xfb {
		q.keyoff_flag = 2
	}
}
func (p *Player) mpexit(i int) {
	q := &p.parts[i]
	if q.hldelay_c != 0 {
		q.hldelay_c--
		if q.hldelay_c == 0 {
			p.opnset(0xb4+p.partb-1, q.fmpan)
		}
	}
	if q.sdelay_c != 0 {
		q.sdelay_c--
		if q.sdelay_c == 0 && q.keyoff_flag&1 == 0 {
			p.keyon(i)
		}
	}
	cl := q.lfoswi
	if cl == 0 {
		if p.fadeout_speed != 0 {
			p.volset(i)
		}
		return
	}
	p.runLfos(i, cl)
	if p.lfo_switch&0x19 != 0 {
		if p.lfo_switch&8 != 0 {
			p.portaCalc(i)
		}
		p.otodasi(i)
	}
	if p.lfo_switch&0x22 != 0 || p.fadeout_speed != 0 {
		p.volset(i)
	}
}
func (p *Player) runLfos(i int, cl uint8) {
	p.lfo_switch = cl & 8
	if cl&3 != 0 && p.lfo(i) {
		p.lfo_switch |= cl & 3
	}
	if cl&0x30 != 0 {
		p.lfoChange(i)
		changed := p.lfo(i)
		p.lfoChange(i)
		if changed {
			p.lfo_switch |= p.parts[i].lfoswi & 0x30
		}
	}
}
func (p *Player) calcQ(i, si int) int {
	q := &p.parts[i]
	if p.byte(si) == 0xc1 {
		q.qdat = 0
		return si + 1
	}
	dl := q.qdata
	if q.qdatb != 0 {
		dl += uint8(uint16(q.leng) * uint16(q.qdatb) >> 8)
	}
	if q.qdat3 != 0 {
		r := uint8(p.rnd(uint16(q.qdat3&0x7f) + 1))
		if q.qdat3&0x80 == 0 {
			dl += r
		} else {
			dl -= min(dl, r)
		}
	}
	if q.qdat2 != 0 {
		if q.leng < q.qdat2 {
			q.qdat = 0
			return si
		}
		dl = min(dl, q.leng-q.qdat2)
	}
	q.qdat = dl
	return si
}
func (p *Player) psgmain(i int) {
	q := &p.parts[i]
	si := q.address
	if si == 0 {
		return
	}
	q.leng--
	if q.keyoff_flag&3 == 0 && q.leng <= q.qdat {
		p.keyoffp(i)
		q.keyoff_flag = 255
	}
	if q.leng != 0 {
		p.mpexitp(i)
		return
	}
	q.lfoswi &= 0xf7
	for count := 0; count < 65536; count++ {
		al := p.byte(si)
		si++
		if al < 0x80 {
			al = p.oshift(i, p.lfoinitp(i, al))
			p.fnumsetp(i, al)
			q.leng = p.byte(si)
			si++
			si = p.calcQ(i, si)
			p.portaReturnp(i, si)
			return
		}
		if al == 0x80 {
			q.address = si - 1
			q.onkai = 255
			if q.partloop == 0 {
				p.mpexitp(i)
				return
			}
			si = q.partloop
			continue
		}
		if p.command(i, ssg, al, &si) == portaNote {
			p.portaReturnp(i, si)
			return
		}
	}
	q.address = 0
}
func (p *Player) portaReturnp(i, si int) {
	p.volpushCheck(i)
	p.volsetp(i)
	p.otodasip(i)
	p.keyonp(i)
	p.noteStarted(i, si)
}
func (p *Player) mpexitp(i int) {
	cl := p.parts[i].lfoswi
	p.lfo_switch = cl & 8
	if cl != 0 {
		p.runLfos(i, cl)
		if p.lfo_switch&0x19 != 0 {
			if p.lfo_switch&8 != 0 {
				p.portaCalc(i)
			}
			p.otodasip(i)
		}
	}
	if p.softEnv(i) || p.lfo_switch&0x22 != 0 || p.fadeout_speed != 0 {
		p.volsetp(i)
	}
}
func (p *Player) rhythmmain() {
	q := &p.parts[partK]
	si := q.address
	if si == 0 {
		return
	}
	q.leng--
	if q.leng != 0 {
		return
	}
	if p.rhyadr >= 0 && p.rhythmPattern(p.rhyadr) {
		return
	}
	for count := 0; count < 65536; count++ {
		al := p.byte(si)
		si++
		if al == 0x80 {
			q.address = si - 1
			if q.partloop == 0 {
				p.rhyadr = -1
				return
			}
			si = q.partloop
			continue
		}
		if al < 0x80 {
			q.address = si
			bx := int(word(p.md, p.radtbl+int(al)*2))
			if p.rhythmPattern(bx) {
				return
			}
			continue
		}
		p.command(partK, rhythm, al, &si)
		q.address = si
	}
	q.address = 0
}
func (p *Player) rhythmPattern(bx int) bool {
	for count := 0; count < 65536; count++ {
		al := p.byte(bx)
		bx++
		if al == 255 {
			p.rhyadr = -1
			return false
		}
		if al&0x80 != 0 {
			if al&0x40 != 0 {
				p.command(partK, rhythm, al, &bx)
				continue
			}
			shot := uint16(al&63)<<8 | uint16(p.byte(bx))
			bx++
			if shot != 0 && p.parts[partK].partmask == 0 {
				keys := uint8(shot & 63)
				if keys != 0 {
					for n, level := range p.rdat {
						if keys&(1<<n) != 0 {
							p.opna.Write(0, 0x18+uint8(n), level)
						}
					}
					p.opnset44(0x10, keys)
				}
			}
		}
		p.parts[partK].leng = p.byte(bx)
		p.rhyadr = bx + 1
		return true
	}
	p.rhyadr = -1
	return false
}
