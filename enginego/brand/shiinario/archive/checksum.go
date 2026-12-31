package archive

// Checksum variants used by the scheme data. These are intentionally not the
// standard library hash implementations:
//
//   - crc32Normal is the MSB-first CRC-32 with polynomial 0x04C11DB7 that
//     GARbro uses for DecodeBin / Decrypt2. It is NOT zip/PNG CRC-32.
//   - adler32's byte loop is identical to the usual Adler-32.
//   - crc16 is the reflected CCITT variant starting at 0xFFFF.
//   - customCRCTable is the non-reflected rotating table OpenShiina's Region
//     checksum builds (poly 0x6DB88320 after a right rotation).
var (
	crc32NormalTable = func() (table [256]uint32) {
		const polynomial = 0x04C11DB7
		for n := uint32(0); n < 256; n++ {
			c := n << 24
			for k := 0; k < 8; k++ {
				if c&0x80000000 != 0 {
					c = polynomial ^ (c << 1)
				} else {
					c <<= 1
				}
			}
			table[n] = c
		}
		return
	}()

	crc16Table = func() (table [256]uint16) {
		for i := 0; i < 256; i++ {
			crc := uint16(i)
			for j := 0; j < 8; j++ {
				if crc&1 != 0 {
					crc = (crc >> 1) ^ 0x8408
				} else {
					crc >>= 1
				}
			}
			table[i] = crc
		}
		return
	}()

	customCRC32Table = func() (table [256]uint32) {
		for i := uint32(0); i < 256; i++ {
			poly := i
			for j := 0; j < 8; j++ {
				bit := poly & 1
				poly = rotr32(poly, 1)
				if bit == 0 {
					poly ^= 0x6DB88320
				}
			}
			table[i] = poly
		}
		return
	}()
)

func crc32NormalUpdate(crc uint32, data []byte) uint32 {
	for _, b := range data {
		crc = crc32NormalTable[(crc>>24)^uint32(b)] ^ (crc << 8)
	}
	return crc
}

func adler32(data []byte) uint32 {
	a, b := uint32(1), uint32(0)
	for _, v := range data {
		a = (a + uint32(v)) % 65521
		b = (b + a) % 65521
	}
	return b<<16 | a
}

func crc16Value(data []byte) uint16 {
	crc := uint16(0xFFFF)
	for _, b := range data {
		crc = (crc >> 8) ^ crc16Table[(crc^uint16(b))&0xFF]
	}
	return crc
}
