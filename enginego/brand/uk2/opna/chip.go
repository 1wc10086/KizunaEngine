// Package opna models the PC-9801-86 YM2608 register interface and synthesizer.
// Ported from siglus_rs crates/uk2/src/engine/opna.rs (MPL-2.0).
package opna

import (
	"math"
	"sync"
)

const (
	Clock   = 7987200.0
	Rate    = Clock / 144.0
	ssgBase = Clock / 128.0
	sinLen  = 1024
)

type tables struct {
	sine   [sinLen]float32
	gain   [0x2000]float32
	rhythm [6][]float32
}

var sharedTables = sync.OnceValue(func() *tables {
	t := &tables{}
	for i := range t.sine {
		t.sine[i] = float32(math.Sin((float64(i) + 0.5) * 2 * math.Pi / sinLen))
	}
	for i := range t.gain {
		t.gain[i] = float32(math.Pow(10, -float64(i)*0.09375/20))
	}
	t.rhythm = rhythmSamples()
	return t
})

var egInc = func() [64]uint32 {
	var table [64]uint32
	for i := 2; i < 6; i++ {
		table[i] = 0x10101010
	}
	table[6], table[7] = 0x11101110, 0x11101110
	for i := 8; i < 48; i += 4 {
		table[i], table[i+1], table[i+2], table[i+3] = 0x10101010, 0x10111010, 0x11101110, 0x11111110
	}
	copy(table[48:], []uint32{0x11111111, 0x21112111, 0x21212121, 0x22212221, 0x22222222, 0x42224222, 0x42424242, 0x44424442, 0x44444444, 0x84448444, 0x84848484, 0x88848884, 0x88888888, 0x88888888, 0x88888888, 0x88888888})
	return table
}()
var detune = [4][32]uint8{
	{0},
	{
		0, 0, 0, 0, 1, 1, 1, 1, 1, 1, 1, 1, 2, 2, 2, 2, 2, 3, 3, 3, 4, 4, 4, 5, 5, 6, 6, 7, 8, 8,
		8, 8,
	},
	{
		1, 1, 1, 1, 2, 2, 2, 2, 2, 3, 3, 3, 4, 4, 4, 5, 5, 6, 6, 7, 8, 8, 9, 10, 11, 12, 13, 14,
		16, 16, 16, 16,
	},
	{
		2, 2, 2, 2, 2, 3, 3, 3, 4, 4, 4, 5, 5, 6, 6, 7, 8, 8, 9, 10, 11, 12, 13, 14, 16, 17, 19,
		20, 22, 22, 22, 22,
	},
}
var lfoHz = [8]float64{3.98, 5.56, 6.02, 6.37, 6.88, 9.63, 48.1, 72.2}
var pmsCents = [8]float64{0, 3.4, 6.7, 10, 14, 20, 40, 80}
var amsSteps = [4]float64{0, 15, 63, 126}

type envelopeState uint8

const (
	release envelopeState = iota
	attack
	decay
	sustain
)

type operator struct {
	dt, mul, tl, ks, ar, dr, sr, sl, rr uint8
	am                                  bool
	phase, incr                         uint32
	att                                 int32
	state                               envelopeState
	keyed                               bool
}

func (o *operator) effectiveRate(rate, keycode uint8) uint8 {
	if rate == 0 {
		return 0
	}
	return min(rate*2+(keycode>>(3-o.ks)), 63)
}
func (o *operator) keyOn(keycode uint8) {
	if o.keyed {
		return
	}
	o.keyed = true
	o.phase = 0
	o.state = attack
	if o.effectiveRate(o.ar, keycode) >= 62 {
		o.att = 0
		o.state = decay
	}
}
func (o *operator) keyOff() {
	if o.keyed {
		o.keyed = false
		o.state = release
	}
}
func (o *operator) sustainLevel() int32 {
	if o.sl == 15 {
		return 31 << 5
	}
	return int32(o.sl) << 5
}
func (o *operator) clockEG(counter uint32, keycode uint8) {
	rate := o.rr*2 + 1
	switch o.state {
	case attack:
		rate = o.ar
	case decay:
		rate = o.dr
	case sustain:
		rate = o.sr
	}
	rate = o.effectiveRate(rate, keycode)
	if o.state == decay && o.att >= o.sustainLevel() {
		o.state = sustain
	}
	if rate == 0 {
		return
	}
	shift := uint32(max(0, 11-int(rate>>2)))
	if counter&((1<<shift)-1) != 0 {
		return
	}
	index := (counter >> shift) & 7
	inc := int32((egInc[rate] >> (index * 4)) & 15)
	if o.state == attack {
		if rate >= 62 {
			o.att = 0
		} else {
			o.att += (^o.att * inc) >> 4
		}
		if o.att <= 0 {
			o.att = 0
			o.state = decay
		}
	} else {
		o.att = min(o.att+inc, 0x3ff)
	}
}

// The phase accumulator has 20 bits; modulation uses units of 1/1024 cycle.
func (o *operator) output(modulation, am int32, t *tables) float32 {
	att := o.att + (int32(o.tl) << 3)
	if o.am {
		att += am
	}
	if att >= 0x3ff {
		return 0
	}
	index := (int32(o.phase>>10) + modulation) & (sinLen - 1)
	return t.sine[index] * t.gain[att]
}

type fmChannel struct {
	ops                               [4]operator
	fnum                              uint16
	block, latch, algorithm, feedback uint8
	left, right                       bool
	ams, pms                          uint8
	fb                                [2]float32
}

func (c *fmChannel) keycode() uint8 {
	f := c.fnum
	n4 := uint8((f >> 10) & 1)
	var n3 uint8
	if n4 != 0 && f&0x380 != 0 || n4 == 0 && f&0x380 == 0x380 {
		n3 = 1
	}
	return c.block<<2 | n4<<1 | n3
}
func (c *fmChannel) updateIncrements(pmRatio float64) {
	keycode := c.keycode()
	base := (uint32(c.fnum) << c.block) >> 1
	if pmRatio != 1 {
		base = uint32(float64(base) * pmRatio)
	}
	for i := range c.ops {
		o := &c.ops[i]
		dt := uint32(detune[o.dt&3][keycode])
		incr := base + dt
		if o.dt&4 != 0 {
			incr = base - min(base, dt)
		}
		incr &= 0x1ffff
		if o.mul == 0 {
			incr >>= 1
		} else {
			incr *= uint32(o.mul)
		}
		o.incr = incr & 0xfffff
	}
}
func (c *fmChannel) sample(am int32, t *tables) float32 {
	o1, o2, o3, o4 := &c.ops[0], &c.ops[1], &c.ops[2], &c.ops[3]
	var fb int32
	if c.feedback != 0 {
		fb = int32((c.fb[0] + c.fb[1]) * 8192 / float32(uint32(1)<<(10-c.feedback)))
	}
	s1 := o1.output(fb, am, t)
	c.fb = [2]float32{c.fb[1], s1}
	m := func(v float32) int32 { return int32(v * 4096) }
	var out float32
	switch c.algorithm {
	case 0:
		s2 := o2.output(m(s1), am, t)
		s3 := o3.output(m(s2), am, t)
		out = o4.output(m(s3), am, t)
	case 1:
		s2 := o2.output(0, am, t)
		s3 := o3.output(m(s1+s2), am, t)
		out = o4.output(m(s3), am, t)
	case 2:
		s2 := o2.output(0, am, t)
		s3 := o3.output(m(s2), am, t)
		out = o4.output(m(s1+s3), am, t)
	case 3:
		s2 := o2.output(m(s1), am, t)
		s3 := o3.output(0, am, t)
		out = o4.output(m(s2+s3), am, t)
	case 4:
		s2 := o2.output(m(s1), am, t)
		s3 := o3.output(0, am, t)
		out = s2 + o4.output(m(s3), am, t)
	case 5:
		mm := m(s1)
		out = o2.output(mm, am, t) + o3.output(mm, am, t) + o4.output(mm, am, t)
	case 6:
		out = o2.output(m(s1), am, t) + o3.output(0, am, t) + o4.output(0, am, t)
	default:
		out = s1 + o2.output(0, am, t) + o3.output(0, am, t) + o4.output(0, am, t)
	}
	for i := range c.ops {
		o := &c.ops[i]
		o.phase = (o.phase + o.incr) & 0xfffff
	}
	return min(max(out, -1), 1)
}

type ssgChannel struct {
	period uint16
	phase  float64
	high   bool
	volume uint8
}
type rhythmVoice struct {
	pos         int
	playing     bool
	level       uint8
	left, right bool
}

// Chip holds the six FM channels, three SSG channels, and six rhythm voices.
type Chip struct {
	regs             [2][256]uint8
	fm               [6]fmChannel
	ssg              [3]ssgChannel
	noisePhase       float64
	noiseLFSR        uint32
	envPhase         float64
	envStep          int
	envHold          bool
	rhythm           [6]rhythmVoice
	rhythmTotal      uint8
	egCounter, egDiv uint32
	lfoPhase         float64
	dc, dcIn         [2]float32
}

// New resets the register state and silences all channels.
func New() *Chip {
	c := &Chip{noiseLFSR: 1, envHold: true}
	for i := range c.fm {
		ch := &c.fm[i]
		ch.left, ch.right = true, true
		for j := range ch.ops {
			ch.ops[j].att = 0x3ff
		}
	}
	c.regs[0][7] = 0xbf
	return c
}

// Reg returns the last byte written to a register.
func (c *Chip) Reg(port int, reg uint8) uint8 { return c.regs[port&1][reg] }

// Write applies one YM2608 register write, including key and rhythm events.
func (c *Chip) Write(port int, reg, value uint8) {
	port &= 1
	c.regs[port][reg] = value
	if port == 0 && reg < 0x10 {
		c.writeSSG(reg, value)
		return
	}
	if port == 0 && reg < 0x20 {
		c.writeRhythm(reg, value)
		return
	}
	if port == 0 && reg == 0x28 {
		ch := int(value & 3)
		if ch == 3 {
			return
		}
		if value&4 != 0 {
			ch += 3
		}
		fm := &c.fm[ch]
		keycode := fm.keycode()
		for i := range fm.ops {
			if value&(0x10<<i) != 0 {
				fm.ops[i].keyOn(keycode)
			} else {
				fm.ops[i].keyOff()
			}
		}
		return
	}
	if reg < 0x30 || reg&3 == 3 {
		return
	}
	ch := &c.fm[int(reg&3)+port*3]
	if reg < 0xa0 {
		// Register offsets address operators in the hardware order 1,3,2,4.
		slot := [4]int{0, 2, 1, 3}[(reg>>2)&3]
		o := &ch.ops[slot]
		switch reg & 0xf0 {
		case 0x30:
			o.dt, o.mul = (value>>4)&7, value&15
		case 0x40:
			o.tl = value & 0x7f
		case 0x50:
			o.ks, o.ar = value>>6, value&31
		case 0x60:
			o.am, o.dr = value&0x80 != 0, value&31
		case 0x70:
			o.sr = value & 31
		case 0x80:
			o.sl, o.rr = value>>4, value&15
		}
		ch.updateIncrements(1)
		return
	}
	switch reg & 0xfc {
	case 0xa4:
		ch.latch = value
	case 0xa0:
		ch.fnum = uint16(ch.latch&7)<<8 | uint16(value)
		ch.block = (ch.latch >> 3) & 7
		ch.updateIncrements(1)
	case 0xb0:
		ch.algorithm, ch.feedback = value&7, (value>>3)&7
	case 0xb4:
		ch.left, ch.right = value&0x80 != 0, value&0x40 != 0
		ch.ams, ch.pms = (value>>4)&3, value&7
	}
}
func (c *Chip) writeSSG(reg, value uint8) {
	switch {
	case reg <= 5:
		ch := reg / 2
		lo, hi := c.regs[0][ch*2], c.regs[0][ch*2+1]&15
		c.ssg[ch].period = uint16(hi)<<8 | uint16(lo)
	case reg >= 8 && reg <= 10:
		c.ssg[reg-8].volume = value & 31
	case reg == 13:
		c.envStep, c.envPhase, c.envHold = 0, 0, false
	}
}
func (c *Chip) writeRhythm(reg, value uint8) {
	switch {
	case reg == 0x10:
		for i := range c.rhythm {
			if value&(1<<i) == 0 {
				continue
			}
			voice := &c.rhythm[i]
			voice.playing = value&0x80 == 0
			if voice.playing {
				voice.pos = 0
			}
		}
	case reg == 0x11:
		c.rhythmTotal = value & 63
	case reg >= 0x18 && reg <= 0x1d:
		v := &c.rhythm[reg-0x18]
		v.level, v.left, v.right = value&31, value&0x80 != 0, value&0x40 != 0
	}
}
func (c *Chip) ssgEnvelopeLevel() uint8 {
	shape := c.regs[0][13]
	step := uint8(min(max(c.envStep, 0), 31))
	up := shape&4 != 0
	if c.envStep < 32 {
		if up {
			return step >> 1
		}
		return (31 - step) >> 1
	}
	if shape&8 == 0 {
		return 0
	}
	if shape&1 != 0 {
		var last uint8
		if up {
			last = 31
		}
		if shape&2 != 0 {
			last = 31 - last
		}
		return last >> 1
	}
	if shape&2 != 0 && (c.envStep/32)&1 == 1 {
		up = !up
	}
	s := uint8(c.envStep % 32)
	if up {
		return s >> 1
	}
	return (31 - s) >> 1
}

// Sample generates one stereo frame at Rate, exactly one hardware sample step.
func (c *Chip) Sample() (float32, float32) {
	t := sharedTables()
	c.egDiv++
	if c.egDiv >= 3 {
		c.egDiv = 0
		c.egCounter++
		for i := range c.fm {
			ch := &c.fm[i]
			keycode := ch.keycode()
			for j := range ch.ops {
				ch.ops[j].clockEG(c.egCounter, keycode)
			}
		}
	}
	lfoReg := c.regs[0][0x22]
	var amValue, pmValue float64
	if lfoReg&8 != 0 {
		c.lfoPhase += lfoHz[lfoReg&7] / Rate
		if c.lfoPhase >= 1 {
			c.lfoPhase--
		}
		amValue = c.lfoPhase * 2
		if c.lfoPhase >= 0.5 {
			amValue = 2 - c.lfoPhase*2
		}
		pmValue = math.Sin(c.lfoPhase * 2 * math.Pi)
	}
	var left, right float32
	for i := range c.fm {
		ch := &c.fm[i]
		am := int32(amsSteps[ch.ams] * amValue)
		if lfoReg&8 != 0 && ch.pms != 0 {
			ch.updateIncrements(math.Pow(2, pmsCents[ch.pms]*pmValue/1200))
		}
		out := ch.sample(am, t) * 0.25
		if ch.left {
			left += out
		}
		if ch.right {
			right += out
		}
	}
	noisePeriod := float64(max(c.regs[0][6]&31, 1))
	c.noisePhase += ssgBase / noisePeriod / Rate
	for c.noisePhase >= 1 {
		c.noisePhase--
		bit := (c.noiseLFSR ^ (c.noiseLFSR >> 3)) & 1
		c.noiseLFSR = c.noiseLFSR>>1 | bit<<16
	}
	envPeriod := max(uint16(c.regs[0][11])|uint16(c.regs[0][12])<<8, 1)
	if !c.envHold {
		c.envPhase += ssgBase * 2 / float64(envPeriod) / 16 / Rate
		for c.envPhase >= 1 {
			c.envPhase--
			c.envStep++
			if c.envStep >= 64 {
				c.envStep = 32
			}
		}
	}
	envLevel := c.ssgEnvelopeLevel()
	noise := c.noiseLFSR&1 != 0
	mixer := c.regs[0][7]
	var ssgOut float32
	for i := range c.ssg {
		ch := &c.ssg[i]
		period := float64(max(ch.period, 1))
		ch.phase += ssgBase / period / 2 / Rate
		for ch.phase >= 1 {
			ch.phase--
			ch.high = !ch.high
		}
		toneOn, noiseOn := mixer&(1<<i) == 0, mixer&(8<<i) == 0
		gate := (ch.high || !toneOn) && (noise || !noiseOn)
		if !gate || (!toneOn && !noiseOn) {
			continue
		}
		level := ch.volume & 15
		if ch.volume&16 != 0 {
			level = envLevel
		}
		if level == 0 {
			continue
		}
		ssgOut += float32(math.Pow(2, (float64(level)-15)/2)) * 0.14
	}
	left += ssgOut
	right += ssgOut
	total := 63 - int(c.rhythmTotal)
	for i := range c.rhythm {
		v := &c.rhythm[i]
		if !v.playing {
			continue
		}
		sample := t.rhythm[i]
		if v.pos >= len(sample) {
			v.playing = false
			continue
		}
		value := sample[v.pos]
		v.pos++
		att := (total + 31 - int(v.level)) * 8
		out := value * t.gain[min(max(att, 0), 0x1fff)] * 0.5
		if v.left {
			left += out
		}
		if v.right {
			right += out
		}
	}
	// The SSG is unipolar; the original model applies a DC-blocking filter.
	out := [2]float32{left, right}
	for i, value := range out {
		filtered := value - c.dcIn[i] + 0.9995*c.dc[i]
		c.dcIn[i], c.dc[i], out[i] = value, filtered, filtered
	}
	return out[0], out[1]
}

// Procedural rhythm samples match the reference because the hardware's rhythm ROM
// is unavailable. A fixed seed makes the six voices reproducible.
func rhythmSamples() [6][]float32 {
	seed := uint32(0x12345678)
	noise := func() float32 {
		seed ^= seed << 13
		seed ^= seed >> 17
		seed ^= seed << 5
		return float32(seed)/float32(^uint32(0))*2 - 1
	}
	render := func(seconds float64, f func(float64) float32) []float32 {
		out := make([]float32, int(seconds*Rate))
		for i := range out {
			out[i] = f(float64(i) / Rate)
		}
		return out
	}
	var phase float64
	bd := render(0.3, func(t float64) float32 {
		phase += (50 + 120*math.Exp(-t*30)) / Rate
		return float32(math.Sin(phase*2*math.Pi) * math.Exp(-t*12))
	})
	phase = 0
	var lp float32
	sd := render(0.2, func(t float64) float32 {
		phase += 190 / Rate
		n := noise()
		lp += (n - lp) * 0.6
		tone := math.Sin(phase*2*math.Pi) * math.Exp(-t*30)
		return float32(tone*0.5) + lp*0.7*float32(math.Exp(-t*18))
	})
	var prev float32
	top := render(0.8, func(t float64) float32 {
		n := noise()
		hp := n - prev
		prev = n
		return hp * 0.5 * float32(math.Exp(-t*5))
	})
	prev = 0
	hh := render(0.1, func(t float64) float32 {
		n := noise()
		hp := n - prev
		prev = n
		return hp * 0.5 * float32(math.Exp(-t*45))
	})
	phase = 0
	tom := render(0.35, func(t float64) float32 {
		phase += (110 + 60*math.Exp(-t*15)) / Rate
		return float32(math.Sin(phase*2*math.Pi) * math.Exp(-t*9))
	})
	phase = 0
	rim := render(0.05, func(t float64) float32 {
		phase += 1700 / Rate
		return float32(math.Sin(phase*2*math.Pi) * math.Exp(-t*90))
	})
	return [6][]float32{bd, sd, top, hh, tom, rim}
}
