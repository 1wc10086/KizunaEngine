package archive

import (
	"encoding/binary"
	"math"
	"math/bits"
)

// Decoder implements the Grand†CROSS / ShiinaRio content decryption and index
// scrambling from OpenShiina's Decoder.
//
// The PRNG (a 32-bit LCG) and the running index `x` are stateful: successive
// byte positions depend on the previous decryption. A Decoder therefore belongs
// to one Archive and must not be used concurrently; Archive serializes entry
// reads with its mutex.
type Decoder struct {
	scheme         *EncryptionScheme
	warcVersion    int
	maxIndexLength uint32
	rand           uint32
}

// NewDecoder validates the scheme and precomputes the largest index buffer the
// version can have. The C++ code trusts the JSON's EntryNameSize; this port
// rejects values that would make the index allocation unreasonable.
func NewDecoder(version int, scheme *EncryptionScheme) (*Decoder, error) {
	if scheme == nil {
		return nil, ErrNoScheme
	}
	if version < 100 || version > 170 {
		return nil, ErrUnsupportedVersion
	}
	if scheme.EntryNameSize <= 0 || scheme.EntryNameSize > 0x10000 {
		return nil, ErrCorrupt
	}
	maxEntries := 8192
	if version >= 150 && scheme.Version >= 2310 {
		maxEntries = 16384
	}
	maxIndex := int64(scheme.EntryNameSize+0x18) * int64(maxEntries)
	if maxIndex <= 0 || maxIndex > maxIndexBuffer {
		return nil, ErrCorrupt
	}
	return &Decoder{
		scheme:         scheme,
		warcVersion:    version,
		maxIndexLength: uint32(maxIndex),
	}, nil
}

func (d *Decoder) SchemeVersion() int { return d.scheme.Version }
func (d *Decoder) WarcVersion() int   { return d.warcVersion }
func (d *Decoder) Scheme() *EncryptionScheme {
	return d.scheme
}
func (d *Decoder) MaxIndexLength() uint32 { return d.maxIndexLength }
func (d *Decoder) EntryNameSize() int { return d.scheme.EntryNameSize }
func (d *Decoder) ExtraCrypt() DecryptExtra { return d.scheme.ExtraCrypt }

// DecryptIndex first runs the content cipher over the whole index buffer, then
// applies the per-version dword XOR / 1.7 byte pad.
func (d *Decoder) DecryptIndex(indexOffset uint32, index []byte) error {
	if err := d.Decrypt(index, 0, uint32(len(index))); err != nil {
		return err
	}
	return d.xorIndex(indexOffset, index)
}

// Decrypt decrypts the first min(dataLength, 1024) bytes at index. The two
// header bytes at index/index+1 are used to derive the starting key index; they
// are left unchanged. Entries shorter than 3 bytes and archives older than 1.2
// need no content decryption.
func (d *Decoder) Decrypt(data []byte, index int, dataLength uint32) error {
	if dataLength < 3 || d.warcVersion < 120 || d.scheme.CryptKey == nil {
		return nil
	}
	key := d.scheme.CryptKey
	if len(key) == 0 {
		return ErrCorrupt
	}
	if err := need(data, index, 2); err != nil {
		return err
	}

	effectiveLength := dataLength
	if effectiveLength > 1024 {
		effectiveLength = 1024
	}

	var a, b int
	var fac uint32
	d.rand = dataLength
	if d.warcVersion > 120 {
		a = int(int8(data[index]) ^ int8(dataLength))
		b = int(int8(data[index+1]) ^ int8(uint32(dataLength/2)))
		if dataLength != d.maxIndexLength && (d.warcVersion > 130 || d.scheme.Version > 2150) {
			image := d.scheme.ShiinaImage
			if image != nil && image.Len() > 0 {
				idx := int(saturateToInt32(float64(d.nextRand()) * (float64(image.Len()) / 4294967296.0)))
				if idx < 0 || idx >= image.Len() {
					return ErrCorrupt
				}
				if d.warcVersion >= 160 {
					fac = d.rand + uint32(image.At(idx))
					fac = helper3(fac) & 0xFFFFFFF
					if effectiveLength > 0x80 && d.scheme.Version > 2350 && d.scheme.HelperKey != nil {
						if err := d.helper4(data, index+4, d.scheme.HelperKey); err != nil {
							return err
						}
						index += 0x80
						effectiveLength -= 0x80
					}
				} else if d.warcVersion == 150 {
					fac = d.rand + uint32(image.At(idx))
					fac ^= (fac & 0xFFF) * (fac & 0xFFF)
					var v uint32
					for i := 0; i < 32; i++ {
						bit := fac & 1
						fac >>= 1
						if bit != 0 {
							v += fac
						}
					}
					fac = v
				} else if d.warcVersion == 140 {
					fac = uint32(image.At(idx))
				} else if d.warcVersion == 130 {
					fac = uint32(image.At(idx & 0xFF))
				}
			}
		}
	} else {
		a = int(data[index])
		b = int(data[index+1])
	}

	// DecryptHelper1 is negative for negative a; the cast through int64 keeps
	// the two's-complement wrap the C++ code relies on.
	d.rand ^= uint32(saturateToInt64(helper1(float64(a)) * 100000000.0))

	var token float64
	if a|b != 0 {
		token = math.Acos(float64(a) / math.Sqrt(float64(a*a+b*b)))
		token = token / math.Pi * 180.0
	}
	if b < 0 {
		token = 360.0 - token
	}

	x := int((fac + uint32(uint8(d.helper2(token)))) % uint32(len(key)))
	return d.decryptContent(x, data, index, effectiveLength)
}

func (d *Decoder) decryptContent(x int, data []byte, index int, length uint32) error {
	key := d.scheme.CryptKey
	if len(key) == 0 {
		return nil
	}
	if err := need(data, index, int(length)); err != nil {
		return err
	}
	n := 0
	for i := uint32(2); i < length; i++ {
		v := data[index+int(i)]
		if d.warcVersion > 120 {
			// The native float division by 2^24 and truncation extracts
			// the top byte of the 32-bit PRNG, exactly.
			v ^= byte(d.nextRand() >> 24)
		}
		v = rotByteR(v, 1)
		v ^= key[n] ^ key[x]
		data[index+int(i)] = v
		x = int(v) % len(key)
		n++
		if n >= len(key) {
			n = 0
		}
	}
	return nil
}

func (d *Decoder) xorIndex(indexOffset uint32, index []byte) error {
	var key byte
	if d.warcVersion >= 170 {
		key = byte(^d.warcVersion)
	}
	wordKey := indexOffset ^ uint32(key)*0x01010101
	for len(index) >= 4 {
		value := binary.LittleEndian.Uint32(index) ^ wordKey
		binary.LittleEndian.PutUint32(index, value)
		index = index[4:]
	}
	for i := range index {
		index[i] ^= key
	}
	return nil
}

// Decrypt2 applies the optional DecodeBin substitution. It is run on entries
// with flags 0x20000000 (before unpacking) or 0x40000000 (after unpacking).
//
// The first 0x100 bytes feed a non-reflected CRC-32; that checksum drives keys
// for 0x100 bytes that are XORed into the region starting at +0x100. The
// DecodeBin indices are masked to 0x1FFC, so DecodeBin must contain at least
// 0x2000 bytes.
func (d *Decoder) Decrypt2(data []byte, index int, length uint32) error {
	if length < 0x400 || d.scheme.DecodeBin == nil {
		return nil
	}
	bin := d.scheme.DecodeBin
	if err := need(data, index, 0x300); err != nil {
		return err
	}
	crc := crc32NormalUpdate(0xFFFFFFFF, data[index:index+0x100])
	index += 0x100
	for i := 0; i < 0x40; i++ {
		if err := need(data, index, 4); err != nil {
			return err
		}
		src := leU32At(data, index) & 0x1FFC
		if err := need(bin, int(src), 4); err != nil {
			return ErrCorrupt
		}
		key := leU32At(bin, int(src)) ^ crc
		if err := need(data, index+0x100, 4); err != nil {
			return err
		}
		data[index+0x100] ^= byte(key)
		data[index+0x101] ^= byte(key >> 8)
		data[index+0x102] ^= byte(key >> 16)
		data[index+0x103] ^= byte(key >> 24)
		index += 4
	}
	return nil
}

// helper1 computes the logarithmic series function used by Decrypt with the
// same branch points as the C#/C++ player.
func helper1(a float64) float64 {
	if a < 0 {
		return -helper1(-a)
	}
	if a < 18.0 {
		v0 := a
		v1 := a
		v2 := -(a * a)
		for j := 3; j < 1000; j += 2 {
			v1 *= v2 / float64(j*(j-1))
			v0 += v1 / float64(j)
			if v0 == v2 {
				break
			}
		}
		return v0
	}

	flags := 0
	div := 1 / a
	v1 := 0.0
	v1High := 2.0
	v0High := 2.0
	v0Low := 0.0
	v1Low := 0.0
	v0 := 0.0
	i := 0
	for flags != 0xF {
		v0 += div
		i++
		div *= float64(i) / a
		if v0 < v0High {
			v0High = v0
		} else {
			flags |= 1
		}

		v1 += div
		i++
		div *= float64(i) / a
		if v1 < v1High {
			v1High = v1
		} else {
			flags |= 2
		}

		v0 -= div
		i++
		div *= float64(i) / a
		if v0 > v0Low {
			v0Low = v0
		} else {
			flags |= 4
		}

		v1 -= div
		i++
		div *= float64(i) / a
		if v1 > v1Low {
			v1Low = v1
		} else {
			flags |= 8
		}
	}
	return ((math.Pi - math.Cos(a)*(v0Low+v0High)) - (math.Sin(a)*(v1Low+v1High))) / 2.0
}

// helper2 draws from the PRNG into the starting key index. It is the C# player's
// rejection sampler; the loops terminate because the underlying LCG is finite
// and the acceptance regions are non-empty.
func (d *Decoder) helper2(a float64) uint32 {
	var v3 float64
	if a > 1.0 {
		root := math.Sqrt(a*2 - 1)
		for {
			v1 := 1 - float64(d.nextRand())/4294967296.0
			v2 := 2.0*float64(d.nextRand())/4294967296.0 - 1.0
			if v1*v1+v2*v2 > 1.0 {
				continue
			}

			v2 /= v1
			v3 = v2*root + a - 1.0
			if v3 <= 0 {
				continue
			}
			v1 = (a-1.0)*math.Log(v3/(a-1.0)) - v2*root
			if v1 < -50.0 {
				continue
			}
			if float64(d.nextRand())/4294967296.0 <= math.Exp(v1)*(v2*v2+1.0) {
				break
			}
		}
	} else {
		limit := math.E / (a + math.E)
		for {
			v1 := float64(d.nextRand()) / 4294967296.0
			v2 := float64(d.nextRand()) / 4294967296.0
			if v1 < limit {
				v3 = math.Pow(v2, 1.0/a)
				v1 = math.Exp(-v3)
			} else {
				v3 = 1.0 - math.Log(v2)
				v1 = math.Pow(v3, a-1.0)
			}
			if float64(d.nextRand())/4294967296.0 < v1 {
				break
			}
		}
	}
	if d.warcVersion > 120 {
		return saturateToUInt32(v3 * 256.0)
	}
	return uint32(saturateToByte(float64(d.nextRand()) / 4294967296.0))
}

// helper3 mixes four bytes of a key into a 28-bit value. It reproduces
// OpenShiina's float bit-cast sequence exactly; the 1.5*b+0.1 float rounding is
// part of the key schedule, not an accident.
func helper3(key uint32) uint32 {
	floatOf := func(b byte) float32 { return float32(1.5*float64(b) + 0.1) }
	v0 := bits.ReverseBytes32(math.Float32bits(floatOf(byte(key))))
	v1 := saturateToUInt32(float64(floatOf(byte(key >> 8))))
	v2 := uint32(-int32(math.Float32bits(floatOf(byte(key >> 16)))))
	v3 := ^math.Float32bits(floatOf(byte(key >> 24)))
	return (v0 + v1) | (v2 - v3)
}

type systemTime struct {
	year, month, dayOfWeek, day       uint16
	hour, minute, second, millisecond uint16
}

// fileTimeToSystemTime converts a FILETIME (100 ns ticks since 1601-01-01) to
// the fields the key schedule needs. FILETIME values with the high bit set are
// treated as invalid, as FileTimeToSystemTime on Windows does.
func fileTimeToSystemTime(low, high uint32) systemTime {
	var t systemTime
	ticks := uint64(high)<<32 | uint64(low)
	if ticks >= 0x8000000000000000 {
		return t
	}
	ms := ticks / 10000
	t.millisecond = uint16(ms % 1000)
	seconds := ms / 1000
	t.second = uint16(seconds % 60)
	t.minute = uint16(seconds / 60 % 60)
	t.hour = uint16(seconds / 3600 % 24)
	days := int64(seconds / 86400)
	t.dayOfWeek = uint16((days + 1) % 7) // 1601-01-01 was a Monday
	// Howard Hinnant's civil_from_days, with 1601-01-01 = day 584694
	z := days + 584694
	era := z / 146097
	doe := z - era*146097
	yoe := (doe - doe/1460 + doe/36524 - doe/146096) / 365
	doy := doe - (365*yoe + yoe/4 - yoe/100)
	mp := (5*doy + 2) / 153
	t.day = uint16(doy - (153*mp+2)/5 + 1)
	m := mp + 3
	if mp >= 10 {
		m = mp - 9
	}
	y := yoe + era*400
	if m <= 2 {
		y++
	}
	t.year = uint16(y)
	t.month = uint16(m)
	return t
}

func (d *Decoder) helper4(data []byte, index int, keySrc []uint32) error {
	if d.scheme.Region == nil {
		return nil
	}
	if err := need(data, index, 40+64); err != nil {
		return err
	}

	var buf [0x50]uint32
	for i := 0; i < 0x10; i++ {
		buf[i] = beU32At(data, index+40+4*i)
	}
	for i := 0x10; i < 0x50; i++ {
		buf[i] = rotl32(buf[i-16]^buf[i-14]^buf[i-8]^buf[i-3], 1)
	}

	var key [10]uint32
	for k := 0; k < len(keySrc) && k < 5; k++ {
		key[k] = keySrc[k]
	}
	k0, k1, k2, k3, k4 := key[0], key[1], key[2], key[3], key[4]
	for bufIdx := 0; bufIdx < 0x50; bufIdx++ {
		var f, c uint32
		switch {
		case bufIdx < 0x10:
			f = k1 ^ k2 ^ k3
			c = 0
		case bufIdx < 0x20:
			f = (k1 & k2) | (k3 &^ k1)
			c = 0x5A827999
		case bufIdx < 0x30:
			f = k3 ^ (k1 | ^k2)
			c = 0x6ED9EBA1
		case bufIdx < 0x40:
			f = (k1 & k3) | (k2 &^ k3)
			c = 0x8F1BBCDC
		default:
			f = k1 ^ (k2 | ^k3)
			c = 0xA953FD4E
		}
		newK0 := buf[bufIdx] + k4 + f + c + rotl32(k0, 5)
		newK2 := rotr32(k1, 2)
		k1 = k0
		k4 = k3
		k3 = k2
		k2 = newK2
		k0 = newK0
	}
	key[0] += k0
	key[1] += k1
	key[2] += k2
	key[3] += k3
	key[4] += k4

	sys := fileTimeToSystemTime(key[1], key[0]&0x7FFFFFFF)
	key[5] = uint32(sys.year) | uint32(sys.month)<<16
	key[7] = uint32(sys.hour) | uint32(sys.minute)<<16
	key[8] = uint32(sys.second) | uint32(sys.millisecond)<<16

	flags := leU32At(data, index+40) | 0x80000000
	rgb := buf[1] >> 8
	if flags&0x78000000 == 0 {
		flags |= 0x98000000
	}
	region, err := regionCRC32(d.scheme.Region, flags, rgb)
	if err != nil {
		return err
	}
	key[6] = region
	key[9] = uint32((int64(int32(key[2])) * int64(int32(key[3]))) >> 8)
	if d.scheme.Version >= 2390 {
		key[6] += key[9]
	}

	for i := 0; i < 10; i++ {
		if err := xorDword(data, index+4*i, key[i]); err != nil {
			return err
		}
	}
	return nil
}

// regionCRC32 walks the 48x48 BGRA region with the traversal flags and blends
// it with rgb/dstAlpha/srcAlpha. The 48x48 bound is a format invariant: a
// shorter Region in Formats.Json cannot produce a correct key and is rejected.
func regionCRC32(src []byte, flags, rgb uint32) (uint32, error) {
	srcAlpha := int(flags) & 0x1FF
	dstAlpha := int(flags>>12) & 0x1FF
	flags >>= 24
	if flags&0x10 == 0 {
		dstAlpha = 0
	}
	if flags&0x8 == 0 {
		srcAlpha = 0x100
	}
	yStep := 0
	xStep := 4
	const width = 48
	pos := 0
	if flags&0x40 != 0 {
		yStep += width
		pos += (width - 1) * 4
		xStep = -xStep
	}
	if flags&0x20 != 0 {
		yStep -= width
		pos += width * 0x2F * 4
	}
	yStep <<= 3

	var checksum uint32
	for y := 0; y < 48; y++ {
		for x := 0; x < 48; x++ {
			if pos < 0 || pos+4 > len(src) {
				return 0, ErrCorrupt
			}
			alpha := int(src[pos+3]) * srcAlpha
			alpha >>= 8
			color := rgb
			for k := 0; k < 3; k++ {
				v := int(src[pos+k])
				c := int(color & 0xFF)
				c -= v
				c = (c * dstAlpha) >> 8
				c = (c + v) & 0xFF
				c = (c * alpha) >> 8
				checksum = (checksum >> 8) ^ customCRC32Table[(uint32(c)^checksum)&0xFF]
				color >>= 8
			}
			pos += xStep
		}
		pos += yStep
	}
	return checksum, nil
}

func (d *Decoder) nextRand() uint32 {
	d.rand = 1566083941*d.rand + 1
	return d.rand
}
