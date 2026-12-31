package game

import "fmt"

type aplibReader struct {
	source []byte
	tag    byte
	bits   int
	err    error
}

func (r *aplibReader) next() byte {
	if len(r.source) == 0 {
		r.err = fmt.Errorf("%w: truncated aPLib stream", errEVB)
		return 0
	}
	value := r.source[0]
	r.source = r.source[1:]
	return value
}

func (r *aplibReader) bit() int {
	if r.bits == 0 {
		r.tag = r.next()
		r.bits = 8
	}
	value := int(r.tag >> 7)
	r.tag <<= 1
	r.bits--
	return value
}

func (r *aplibReader) gamma() int {
	value := 1
	for {
		if value > (1<<30)-1 {
			r.err = fmt.Errorf("%w: aPLib gamma overflow", errEVB)
			return 0
		}
		value = 2*value + r.bit()
		if r.bit() == 0 {
			return value
		}
	}
}

// decodeAplib writes directly into its destination chunk. Match bytes may
// refer to bytes written by that same match, so normal copy is insufficient.
func decodeAplib(dst, source []byte) error {
	if len(dst) == 0 || len(source) == 0 {
		return fmt.Errorf("%w: empty aPLib chunk", errEVB)
	}
	r := aplibReader{source: source}
	dst[0] = r.next()
	written := 1
	lastOffset := 0
	lastWasMatch := false
	for r.err == nil {
		var value byte
		var offset, length int
		switch {
		case r.bit() == 0:
			value = r.next()
			length = 1
			lastWasMatch = false
		case r.bit() == 0:
			gamma := r.gamma()
			if !lastWasMatch && gamma == 2 {
				offset = lastOffset
				length = r.gamma()
			} else {
				high := gamma - 2
				if !lastWasMatch {
					high--
				}
				if high < 0 || high > (1<<23)-1 {
					return fmt.Errorf("%w: invalid aPLib offset", errEVB)
				}
				offset = high<<8 | int(r.next())
				length = r.gamma()
				if length > len(dst)-written {
					return fmt.Errorf("%w: aPLib match exceeds the chunk", errEVB)
				}
				switch {
				case offset >= 32000:
					length += 2
				case offset >= 1280:
					length++
				case offset < 128:
					length += 2
				}
			}
			if offset == 0 {
				return fmt.Errorf("%w: invalid aPLib match offset", errEVB)
			}
			lastOffset = offset
			lastWasMatch = true
		case r.bit() == 0:
			b := r.next()
			offset = int(b >> 1)
			if offset == 0 {
				if r.err != nil {
					return r.err
				}
				if written != len(dst) {
					return fmt.Errorf("%w: aPLib chunk length mismatch", errEVB)
				}
				return nil
			}
			length = 2 + int(b&1)
			lastOffset = offset
			lastWasMatch = true
		default:
			for i := 0; i < 4; i++ {
				offset = 2*offset + r.bit()
			}
			length = 1
			lastWasMatch = false
		}
		if r.err != nil {
			return r.err
		}
		if offset > written || length <= 0 || length > len(dst)-written {
			return fmt.Errorf("%w: aPLib match outside the chunk", errEVB)
		}
		if offset == 0 {
			dst[written] = value
			written++
			continue
		}
		end := written + length
		for written < end {
			dst[written] = dst[written-offset]
			written++
		}
	}
	return r.err
}
