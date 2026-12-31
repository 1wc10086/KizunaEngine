package archive

// WARC 1.2-1.6 index range coder, ported from OpenShiina's WarcRangeDecoder.
//
// The coder is Michael Schindler's 32-bit arithmetic range coder, renormalised
// one byte at a time, over 257 symbols: byte values 0..255 plus an end mark.
// Frequencies come from a quasistatic model: cumulative totals are fixed
// between rescales, while counts grow by a per-interval step. At a rescale the
// grown counts become the cumulative totals and are halved.
//
// This format is extremely sensitive to the model's arithmetic. The constants
// and update order below intentionally match the C++ implementation exactly;
// "fixing" the interval or the spread of remainders would stop real archives
// from decoding.

const (
	rangeTotalBits                  = 12
	rangeTotal                      = 1 << rangeTotalBits
	rangeSymbols                    = 257
	rangeEndMark                    = 256
	rangeMostSymbolsBetweenRescales = 2000
	// Seven bits of the second input byte start the code value; the first byte
	// is the encoder's carry byte and is ignored.
	rangeExtraBits = 7
	rangeBottom    = 1 << 23
)

type rangeCoder struct {
	input    []byte
	position int
	value    uint32
	width    uint32
	scale    uint32
	pending  byte
}

func (c *rangeCoder) inputUsedUp() bool { return c.position >= len(c.input) }

// take reads the next byte. Returning false past the end is deliberate: a
// truncated stream decodes as zeros, and the caller's zero-scale check rejects
// it later. This mirrors OpenShiina's Coder::Take.
func (c *rangeCoder) take() (byte, bool) {
	if c.position >= len(c.input) {
		return 0, false
	}
	v := c.input[c.position]
	c.position++
	return v, true
}

func (c *rangeCoder) start() {
	_, _ = c.take() // carry byte, unused
	c.pending, _ = c.take()
	c.value = uint32(c.pending) >> (8 - rangeExtraBits)
	c.width = 1 << rangeExtraBits
}

func (c *rangeCoder) renormalise() {
	for c.width <= rangeBottom {
		c.value = c.value<<8 | uint32(c.pending<<rangeExtraBits)
		var ok bool
		if c.pending, ok = c.take(); !ok {
			return
		}
		c.value |= uint32(c.pending) >> (8 - rangeExtraBits)
		c.width <<= 8
	}
}

// target returns where the code value falls among the model totals, 0 to
// rangeTotal-1. A zero scale means truncated/bad input.
func (c *rangeCoder) target() (uint32, error) {
	c.renormalise()
	c.scale = c.width >> rangeTotalBits
	if c.scale == 0 {
		return 0, ErrRangeScale
	}
	at := c.value / c.scale
	if at>>rangeTotalBits != 0 {
		return rangeTotal - 1, nil
	}
	return at, nil
}

// narrow shrinks the coder range to the symbol's slice [start, start+size).
func (c *rangeCoder) narrow(start, size uint32) {
	below := c.scale * start
	c.value -= below
	if start+size < rangeTotal {
		c.width = c.scale * size
	} else {
		c.width -= below
	}
}

type frequencyModel struct {
	// from[s] .. from[s+1] are symbol s's cumulative totals. from[0] is always 0
	// and from[rangeSymbols] is always rangeTotal; only the interior entries are
	// recomputed by a rescale.
	from    [rangeSymbols + 1]uint32
	growing [rangeSymbols]uint32
	// symbol[t] names the symbol whose interval contains total t.
	symbol [rangeTotal]uint16

	interval         int
	leftUntilRescale int
	stillToSpread    int
	step             uint32
}

func newFrequencyModel() *frequencyModel {
	m := &frequencyModel{}
	m.from[rangeSymbols] = rangeTotal
	// The initial counts are as even as the total allows: the first
	// (Total mod Symbols) symbols get one extra.
	each := uint32(rangeTotal / rangeSymbols)
	extra := uint32(rangeTotal % rangeSymbols)
	for s := 0; s < rangeSymbols; s++ {
		m.growing[s] = each
		if uint32(s) < extra {
			m.growing[s]++
		}
	}
	m.interval = rangeSymbols>>4 | 2 // 18, as the C++ initialiser
	m.rescale()
	return m
}

func (m *frequencyModel) symbolAt(target uint32) int {
	// target is produced by rangeCoder.target and is always < rangeTotal.
	return int(m.symbol[target])
}

func (m *frequencyModel) intervalOf(symbol int) (start, size uint32) {
	return m.from[symbol], m.from[symbol+1] - m.from[symbol]
}

func (m *frequencyModel) count(symbol int) {
	if m.leftUntilRescale <= 0 {
		m.rescale()
	}
	m.leftUntilRescale--
	m.growing[symbol] += m.step
}

func (m *frequencyModel) rescale() {
	// Remainders the step could not spread evenly over the last interval are
	// given one more each for another `stillToSpread` symbols.
	if m.stillToSpread != 0 {
		m.step++
		m.leftUntilRescale = m.stillToSpread
		m.stillToSpread = 0
		return
	}
	if m.interval < rangeMostSymbolsBetweenRescales {
		m.interval *= 2
		if m.interval > rangeMostSymbolsBetweenRescales {
			m.interval = rangeMostSymbolsBetweenRescales
		}
	}

	// The grown counts become cumulative totals, then are halved but kept at
	// least 1. from[0] stays 0 and from[rangeSymbols] stays rangeTotal.
	cumulative := uint32(rangeTotal)
	unused := uint32(rangeTotal)
	for s := rangeSymbols - 1; s > 0; s-- {
		cumulative -= m.growing[s]
		m.from[s] = cumulative
		m.growing[s] = m.growing[s]>>1 | 1
		unused -= m.growing[s]
	}
	m.from[0] = 0
	m.growing[0] = m.growing[0]>>1 | 1
	unused -= m.growing[0]

	for s := 0; s < rangeSymbols; s++ {
		from, to := m.from[s], m.from[s+1]
		// Invariant of the model: intervals are non-empty and within the total.
		for t := from; t < to && t < rangeTotal; t++ {
			m.symbol[t] = uint16(s)
		}
	}

	m.step = unused / uint32(m.interval)
	m.stillToSpread = int(unused % uint32(m.interval))
	m.leftUntilRescale = m.interval - m.stillToSpread
}

// DecodeRange unpacks a WARC 1.2-1.6 index into at most maxOutput bytes. It
// stops at the end mark or when the input ends. A symbol that would exceed
// maxOutput is ErrOutputTooSmall (the C++ opener treats a zero-length result as
// a failed open). The returned slice shares the freshly allocated backing array
// and is safe to keep.
func DecodeRange(input []byte, maxOutput int) ([]byte, error) {
	if maxOutput < 0 {
		return nil, ErrCorrupt
	}
	if maxOutput == 0 {
		return []byte{}, nil
	}
	var coder rangeCoder
	coder.input = input
	coder.start()

	model := newFrequencyModel()
	out := make([]byte, maxOutput)
	written := 0
	for !coder.inputUsedUp() {
		target, err := coder.target()
		if err != nil {
			return nil, err
		}
		symbol := model.symbolAt(target)
		if symbol == rangeEndMark {
			break
		}
		if written >= maxOutput {
			return nil, ErrOutputTooSmall
		}
		out[written] = byte(symbol)
		written++
		start, size := model.intervalOf(symbol)
		coder.narrow(start, size)
		model.count(symbol)
	}

	start, size := model.intervalOf(rangeEndMark)
	coder.narrow(start, size)
	coder.renormalise()
	return out[:written], nil
}
