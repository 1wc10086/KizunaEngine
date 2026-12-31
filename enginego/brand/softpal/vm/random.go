package vm

// RandomState stores the PAL seed ring and the CRT generator that filled it.
// Reading a seed only advances the cursor, so effects resume identically
// when the same ring and cursor are loaded in the reference player.
type RandomState struct {
	ring []uint32
	cursor uint32
	lcg uint32
}

func newRandomState(size int, seed uint32) RandomState {
	r := RandomState{ring: make([]uint32, size), lcg: seed}
	for i := range r.ring {
		r.lcg = r.lcg*214013 + 2531011
		r.ring[i] = (r.lcg >> 16) & 0x7fff
	}
	return r
}

func (r *RandomState) RandomEx() int32 {
	index := r.cursor % uint32(len(r.ring))
	r.cursor = (index+1)%uint32(len(r.ring))
	return int32(r.ring[index])
}

// RandomRange returns a value in [lo, hi].
func (r *RandomState) RandomRange(lo, hi int32) int32 {
	if lo > hi {
		lo, hi = hi, lo
	}
	span := uint32(hi-lo) + 1
	if span == 0 {
		return r.RandomEx()
	}
	return lo + int32(uint32(abs32(r.RandomEx()))%span)
}

func abs32(v int32) uint32 {
	if v < 0 {
		return uint32(-v)
	}
	return uint32(v)
}
