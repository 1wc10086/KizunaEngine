package archive

import "fmt"

// The pre/post transforms named by Formats.Json's "ExtraCrypt" nodes. These are
// fixed-offset algorithms on the first few hundred bytes of an entry, so every
// one of them validates the region it touches before reading or writing.
//
// Semantics follow OpenShiina exactly:
//   - flags 0x202 runs the transform before unpacking,
//   - flags 0x204 runs it after unpacking.
// A transform whose minimum length is not met is a no-op, not an error; that is
// how small entries in otherwise encrypted archives pass through.

// need checks that data[index:index+count] exists without integer overflow.
func need(data []byte, index, count int) error {
	if index < 0 || count < 0 || index > len(data) || count > len(data)-index {
		return ErrCorrupt
	}
	return nil
}

func at(data []byte, index int) (byte, error) {
	if index < 0 || index >= len(data) {
		return 0, ErrCorrupt
	}
	return data[index], nil
}

func xorDword(data []byte, at int, key uint32) error {
	if err := need(data, at, 4); err != nil {
		return err
	}
	data[at] ^= byte(key)
	data[at+1] ^= byte(key >> 8)
	data[at+2] ^= byte(key >> 16)
	data[at+3] ^= byte(key >> 24)
	return nil
}

// keyDecryptBase is the shared "pre then post" shape. pre is a function value
// (not an embedded method) so each concrete type can keep its own dynamic
// dispatch, exactly like the C++ virtual DecryptPre.
type keyDecryptBase struct {
	seed       uint32
	table      []byte
	minLength  int
	postOffset int
	pre        func(data []byte, index int, length uint32) error
}

func (k *keyDecryptBase) Decrypt(data []byte, index int, length uint32, flags uint32) error {
	if length < uint32(k.minLength) {
		return nil
	}
	if flags&0x202 == 0x202 && k.pre != nil {
		if err := k.pre(data, index, length); err != nil {
			return err
		}
	}
	if flags&0x204 == 0x204 {
		return xorDword(data, index+k.postOffset, k.seed)
	}
	return nil
}

// keyDecryptExtra is the KeyDecryptExtra family: a byte stream from a four-dword
// LCG-like state, substitution through DecodeTable, and a final dword XOR.
type keyDecryptExtra struct {
	keyDecryptBase
	encryptedSize int
	initKey       func(seed uint32) [4]uint32
}

func newKeyDecryptExtra(seed uint32, table []byte, encryptedSize, postOffset int, initKey func(uint32) [4]uint32) *keyDecryptExtra {
	e := &keyDecryptExtra{
		keyDecryptBase: keyDecryptBase{
			seed:       seed,
			table:      table,
			minLength:  0x400,
			postOffset: postOffset,
		},
		encryptedSize: encryptedSize,
		initKey:       initKey,
	}
	e.keyDecryptBase.pre = e.decryptPre
	return e
}

func (k *keyDecryptExtra) decryptPre(data []byte, index int, _ uint32) error {
	if len(k.table) == 0 {
		return fmt.Errorf("%w: empty DecodeTable", ErrCorrupt)
	}
	if err := need(data, index, k.encryptedSize); err != nil {
		return err
	}
	state := k.initKey(k.seed)
	for i := 0; i < k.encryptedSize; i++ {
		j := state[3] ^ (state[3] << 11) ^ state[0] ^ ((state[3] ^ (state[3] << 11) ^ (state[0] >> 11)) >> 8)
		state[3] = state[2]
		state[2] = state[1]
		state[1] = state[0]
		state[0] = j
		data[index+i] ^= k.table[int(j%uint32(len(k.table)))]
	}
	return nil
}

// YuruPlusCrypt: ShojoMama's layout, but 0x100 encrypted bytes and the post
// dword at +0x204.
func newYuruPlusCrypt(seed uint32, table []byte) *keyDecryptExtra {
	return newKeyDecryptExtra(seed, table, 0x100, 0x204, func(key uint32) [4]uint32 {
		return [4]uint32{key + 4, key + 3, key + 2, key + 1}
	})
}

func newShojoMamaCrypt(seed uint32, table []byte) *keyDecryptExtra {
	return newKeyDecryptExtra(seed, table, 0xFF, 0x200, func(key uint32) [4]uint32 {
		return [4]uint32{key + 1, key + 4, key + 2, key + 3}
	})
}

func newTestamentCrypt(seed uint32, table []byte) *keyDecryptExtra {
	return newKeyDecryptExtra(seed, table, 0xFF, 0x200, func(key uint32) [4]uint32 {
		return [4]uint32{key + 3, key + 2, key + 1, key}
	})
}

// MakiFesCrypt: 0x100 bytes XORed with a table indexed by a 0x343FD LCG.
type makiFesCrypt struct {
	keyDecryptBase
}

func newMakiFesCrypt(seed uint32, table []byte) *makiFesCrypt {
	m := &makiFesCrypt{keyDecryptBase: keyDecryptBase{
		seed:       seed,
		table:      table,
		minLength:  0x400,
		postOffset: 0x200,
	}}
	m.keyDecryptBase.pre = m.decryptPre
	return m
}

func (m *makiFesCrypt) decryptPre(data []byte, index int, _ uint32) error {
	if len(m.table) == 0 {
		return fmt.Errorf("%w: empty DecodeTable", ErrCorrupt)
	}
	if err := need(data, index, 0x100); err != nil {
		return err
	}
	k := m.seed
	for i := 0; i < 0x100; i++ {
		k = 0x343FD*k + 0x269EC3
		idx := uint32(int32(k>>16) & 0x7FFF)
		data[index+i] ^= m.table[int(idx%uint32(len(m.table)))]
	}
	return nil
}

// KeyAdlerCrypt: XOR the dword at +0x204 with the Adler-32 of the first 0x100
// bytes; the base class then XORs +0x200 with Seed after unpacking.
type keyAdlerCrypt struct {
	keyDecryptBase
}

func newKeyAdlerCrypt(seed uint32) *keyAdlerCrypt {
	k := &keyAdlerCrypt{keyDecryptBase: keyDecryptBase{
		seed:       seed,
		minLength:  0x400,
		postOffset: 0x200,
	}}
	k.keyDecryptBase.pre = k.decryptPre
	return k
}

func (k *keyAdlerCrypt) decryptPre(data []byte, index int, _ uint32) error {
	if err := need(data, index, 0x100); err != nil {
		return err
	}
	return xorDword(data, index+0x204, adler32(data[index:index+0x100]))
}

// rotateBytesRight rotates length bytes one bit right, carrying into the first
// byte, and returns the sum of the pre-rotation high halves. Used by Majime and
// Nyaru.
func rotateBytesRight(data []byte, index, length int) (int, error) {
	if err := need(data, index, length); err != nil {
		return 0, err
	}
	sum := 0
	var bit byte
	for i := 0; i < length; i++ {
		v := data[index+i]
		sum += int(v >> 1)
		data[index+i] = v>>1 | bit
		bit = v << 7
	}
	data[index] |= bit
	return sum, nil
}

type majimeCrypt struct{}

func (majimeCrypt) Decrypt(data []byte, index int, length uint32, flags uint32) error {
	if length < 0x200 || flags&0x202 != 0x202 {
		return nil
	}
	sum, err := rotateBytesRight(data, index, 0x100)
	if err != nil {
		return err
	}
	if err := need(data, index+0x104, 2); err != nil {
		return err
	}
	data[index+0x104] ^= byte(sum)
	data[index+0x105] ^= byte(sum >> 8)
	return nil
}

type nyaruCrypt struct{}

func (nyaruCrypt) Decrypt(data []byte, index int, length uint32, flags uint32) error {
	if length < 0x200 || flags&0x204 != 0x204 {
		return nil
	}
	sum, err := rotateBytesRight(data, index, 0x100)
	if err != nil {
		return err
	}
	if err := need(data, index+0x100, 2); err != nil {
		return err
	}
	data[index+0x100] ^= byte(sum)
	data[index+0x101] ^= byte(sum >> 8)
	return nil
}

// jokersCrypt: the first 0x200 bytes are an LZ range-coded block when they
// start with the 0x718E958D signature; +0x200 is always XORed with length.
type jokersCrypt struct{}

func (jokersCrypt) Decrypt(data []byte, index int, length uint32, flags uint32) error {
	if length < 0x400 || flags&0x204 != 0x204 {
		return nil
	}
	if err := need(data, index, 0x200); err != nil {
		return err
	}
	if leU32At(data, index) == 0x718E958D {
		input := make([]byte, 0x200)
		copy(input, data[index:index+0x200])
		remaining := int32(leU32At(input, 8))
		src := 12
		var rangesHi [0x100]uint32
		var rangesLo [0x101]uint32
		for i := 0; i < 0x100; i++ {
			v, err := at(input, src)
			if err != nil {
				return err
			}
			src++
			rangesHi[i] = uint32(v)
			rangesLo[i+1] = uint32(v) + rangesLo[i]
		}
		denominator := rangesLo[0x100]
		symbolTable := make([]byte, int(denominator))
		for i := 0; i < 0x100; i++ {
			for j := rangesLo[i]; j < rangesLo[i+1]; j++ {
				symbolTable[j] = byte(i)
			}
		}
		low := uint32(0)
		high := uint32(0xFFFFFFFF)
		if err := need(input, src, 4); err != nil {
			return err
		}
		current := beU32At(input, src)
		src += 4
		for i := 0; i < int(remaining); i++ {
			if denominator == 0 {
				return ErrCorrupt
			}
			width := high / denominator
			if width == 0 {
				return ErrCorrupt
			}
			symIndex := (current - low) / width
			if symIndex >= uint32(len(symbolTable)) {
				return ErrCorrupt
			}
			symbol := symbolTable[symIndex]
			if err := need(data, index+i, 1); err != nil {
				return err
			}
			data[index+i] = symbol
			low += rangesLo[symbol] * width
			high = rangesHi[symbol] * width
			for (low^(high+low))&0xFF000000 == 0 {
				low <<= 8
				high <<= 8
				current <<= 8
				v, err := at(input, src)
				if err != nil {
					return err
				}
				src++
				current |= uint32(v)
			}
			for high < 0x10000 {
				low <<= 8
				high = 0x1000000 - (low & 0xFFFF00)
				current <<= 8
				v, err := at(input, src)
				if err != nil {
					return err
				}
				src++
				current |= uint32(v)
			}
		}
	}
	return xorDword(data, index+0x200, length)
}

type alcotCrypt struct{}

func (alcotCrypt) Decrypt(data []byte, index int, length uint32, flags uint32) error {
	if length < 0x400 || flags&0x204 != 0x204 {
		return nil
	}
	count := int((length & 0x7E) | 1)
	if err := need(data, index, count); err != nil {
		return err
	}
	sum := int(crc16Value(data[index:index+count])) ^ 0xFFFF
	if err := need(data, index+0x104, 2); err != nil {
		return err
	}
	data[index+0x104] ^= byte(sum)
	data[index+0x105] ^= byte(sum >> 8)
	return nil
}

func xorLengthAt200(data []byte, index int, length uint32) error {
	for i := 0; i < 4; i++ {
		if length > uint32(0x200+i) {
			if err := need(data, index+0x200+i, 1); err != nil {
				return err
			}
			data[index+0x200+i] ^= byte(length >> uint(8*i))
		}
	}
	return nil
}

type dodakureCrypt struct{}

func (dodakureCrypt) Decrypt(data []byte, index int, length uint32, flags uint32) error {
	if length < 0x200 || flags&0x204 != 0x204 {
		return nil
	}
	if err := need(data, index, 0x200); err != nil {
		return err
	}
	if leU32At(data, index) == 0x718E958D {
		input := make([]byte, 0x200)
		copy(input, data[index:index+0x200])
		remaining := int32(leU32At(input, 8))
		src := 12
		dst := index
		rle := false
		for remaining > 0 {
			count, err := at(input, src)
			if err != nil {
				return err
			}
			src++
			n := int(count)
			if rle {
				if dst == 0 {
					return ErrCorrupt
				}
				v := data[dst-1]
				for i := 0; i < n; i++ {
					if err := need(data, dst, 1); err != nil {
						return err
					}
					data[dst] = v
					dst++
				}
			} else {
				if err := need(input, src, n); err != nil {
					return err
				}
				if err := need(data, dst, n); err != nil {
					return err
				}
				copy(data[dst:dst+n], input[src:src+n])
				src += n
				dst += n
			}
			remaining -= int32(n)
			if count < 0xFF {
				rle = !rle
			}
		}
	}
	return xorLengthAt200(data, index, length)
}

func adlerTransform(data []byte, index int) error {
	if err := need(data, index, 0xFF); err != nil {
		return err
	}
	return xorDword(data, index+0x200, adler32(data[index:index+0xFF]))
}

type postAdlerCrypt struct{}

func (postAdlerCrypt) Decrypt(data []byte, index int, length uint32, flags uint32) error {
	if length >= 0x400 && flags&0x204 == 0x204 {
		return adlerTransform(data, index)
	}
	return nil
}

type preAdlerCrypt struct{}

func (preAdlerCrypt) Decrypt(data []byte, index int, length uint32, flags uint32) error {
	if length >= 0x400 && flags&0x202 == 0x202 {
		return adlerTransform(data, index)
	}
	return nil
}

// binboCrypt: first 0x200 bytes are LZ-packed with the 0x718E958D signature,
// then the length is XORed at +0x200.
type binboCrypt struct{}

func (binboCrypt) Decrypt(data []byte, index int, length uint32, flags uint32) error {
	if length < 0x200 || flags&0x204 != 0x204 {
		return nil
	}
	if err := need(data, index, 0x200); err != nil {
		return err
	}
	if leU32At(data, index) == 0x718E958D {
		input := make([]byte, 0x200)
		copy(input, data[index:index+0x200])
		lz := lzComp{input: input, src: 8}
		if err := lz.unpack(data, index); err != nil {
			return err
		}
	}
	return xorLengthAt200(data, index, length)
}

type lzComp struct {
	input     []byte
	src       int
	bits      uint32
	bitsCount int
}

func (l *lzComp) take() (byte, error) {
	v, err := at(l.input, l.src)
	if err != nil {
		return 0, err
	}
	l.src++
	return v, nil
}

func (l *lzComp) fillBitCache() error {
	bits, err := leU32(l.input, l.src)
	if err != nil {
		return err
	}
	l.src += 4
	l.bits = bits
	l.bitsCount = 32
	return nil
}

func (l *lzComp) getBit() (int, error) {
	l.bitsCount--
	if l.bitsCount < 0 {
		return 0, ErrCorrupt
	}
	v := (l.bits >> uint(l.bitsCount)) & 1
	if l.bitsCount <= 0 {
		if err := l.fillBitCache(); err != nil {
			return 0, err
		}
	}
	return int(v), nil
}

func (l *lzComp) unpack(output []byte, dst int) error {
	if err := l.fillBitCache(); err != nil {
		return err
	}
	for l.src < len(l.input) {
		bit, err := l.getBit()
		if err != nil {
			return err
		}
		if bit != 0 {
			literal, err := l.take()
			if err != nil {
				return err
			}
			if err := need(output, dst, 1); err != nil {
				return err
			}
			output[dst] = literal
			dst++
			continue
		}

		var count, offset int
		next, err := l.getBit()
		if err != nil {
			return err
		}
		if next != 0 {
			v, err := leU16(l.input, l.src)
			if err != nil {
				return err
			}
			l.src += 2
			count = int(v)
			offset = count>>3 - 0x2000
			count &= 7
			if count > 0 {
				count += 2
			} else {
				c, err := l.take()
				if err != nil {
					return err
				}
				if c == 0 {
					break
				}
				count = int(c) + 9
			}
		} else {
			hi, err := l.getBit()
			if err != nil {
				return err
			}
			lo, err := l.getBit()
			if err != nil {
				return err
			}
			count = hi<<1 | lo
			count += 2
			v, err := l.take()
			if err != nil {
				return err
			}
			offset = int(v) - 0x100
		}
		if err := copyOverlapped(output, dst+offset, dst, count); err != nil {
			return err
		}
		dst += count
	}
	return nil
}

// countCrypt: XOR the counts of 0x00 and 0xFF bytes at +0x100/+0x104.
type countCrypt struct {
	minLength int
	swapped   bool
}

func (c *countCrypt) Decrypt(data []byte, index int, length uint32, flags uint32) error {
	if flags&0x204 != 0x204 || int32(length) < int32(c.minLength) {
		return nil
	}
	count := int((length & 0x7E) | 1)
	if err := need(data, index, count); err != nil {
		return err
	}
	var count00, countFF byte
	for i := 0; i < count; i++ {
		switch data[index+i] {
		case 0xFF:
			countFF++
		case 0:
			count00++
		}
	}
	if err := need(data, index+0x100, 1); err != nil {
		return err
	}
	if err := need(data, index+0x104, 1); err != nil {
		return err
	}
	if c.swapped {
		data[index+0x100] ^= countFF
		data[index+0x104] ^= count00
	} else {
		data[index+0x100] ^= count00
		data[index+0x104] ^= countFF
	}
	return nil
}

type ushimitsuCrypt struct {
	key uint32
}

func (u *ushimitsuCrypt) Decrypt(data []byte, index int, length uint32, flags uint32) error {
	if flags&0x204 != 0x204 || length < 0x100 {
		return nil
	}
	if err := need(data, index, 0x100); err != nil {
		return err
	}
	for i := 0; i < 0x40; i++ {
		if err := xorLE32(data, index+4*i, u.key); err != nil {
			return err
		}
	}
	return nil
}

type nukitashi2Crypt struct {
	key      []byte
	lengthAt int
}

func (n *nukitashi2Crypt) Decrypt(data []byte, index int, length uint32, flags uint32) error {
	if length < 0x200 || flags&0x202 != 0x202 {
		return nil
	}
	count := int((length & 0x7E) | 1)
	if err := need(data, index, count); err != nil {
		return err
	}
	required := count
	if required > 0x40 {
		required = 0x40
	}
	if len(n.key) < required {
		return fmt.Errorf("%w: key shorter than the bytes it is for", ErrCorrupt)
	}
	for i := 0; i < count; i++ {
		data[index+i] ^= n.key[i%0x40]
	}
	return xorDword(data, index+n.lengthAt, length)
}

// NewExtraCrypt builds the transform named by ExtraCryptParameters.Type. The
// names are the final components of Formats.Json's "$type"; an unknown name is
// reported as ErrUnsupportedExtra, matching OpenShiina's InvalidDataError.
func NewExtraCrypt(p ExtraCryptParameters) (DecryptExtra, error) {
	switch p.Type {
	case "YuruPlusCrypt":
		table, err := p.table()
		if err != nil {
			return nil, err
		}
		return newYuruPlusCrypt(p.Seed, table), nil
	case "MakiFesCrypt":
		table, err := p.table()
		if err != nil {
			return nil, err
		}
		return newMakiFesCrypt(p.Seed, table), nil
	case "KeyAdlerCrypt":
		return newKeyAdlerCrypt(p.Seed), nil
	case "ShojoMamaCrypt":
		table, err := p.table()
		if err != nil {
			return nil, err
		}
		return newShojoMamaCrypt(p.Seed, table), nil
	case "TestamentCrypt":
		table, err := p.table()
		if err != nil {
			return nil, err
		}
		return newTestamentCrypt(p.Seed, table), nil
	case "NyaruCrypt":
		return nyaruCrypt{}, nil
	case "MajimeCrypt":
		return majimeCrypt{}, nil
	case "JokersCrypt":
		return jokersCrypt{}, nil
	case "AlcotCrypt":
		return alcotCrypt{}, nil
	case "DodakureCrypt":
		return dodakureCrypt{}, nil
	case "PostAdlerCrypt":
		return postAdlerCrypt{}, nil
	case "PreAdlerCrypt":
		return preAdlerCrypt{}, nil
	case "BinboCrypt":
		return binboCrypt{}, nil
	case "CountCrypt":
		return &countCrypt{minLength: 0x200}, nil
	case "AltCountCrypt":
		return &countCrypt{minLength: 0x400, swapped: true}, nil
	case "UshimitsuCrypt":
		return &ushimitsuCrypt{key: p.Key}, nil
	case "Nukitashi2Crypt":
		key, err := p.keyBytes()
		if err != nil {
			return nil, err
		}
		return &nukitashi2Crypt{key: key, lengthAt: 0x100}, nil
	case "SaiminCrypt":
		key, err := p.keyBytes()
		if err != nil {
			return nil, err
		}
		return &nukitashi2Crypt{key: key, lengthAt: 0x104}, nil
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnsupportedExtra, p.Type)
	}
}
