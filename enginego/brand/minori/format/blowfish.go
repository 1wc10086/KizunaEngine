package format

// Blowfish 是 Minori 各处（PAZ 索引/数据、system.dat）使用的分组密码。
//
// 只用标准库表达：18 个 P 子密钥与 4×256 的 S 盒。Rust 原实现按小端 32 位字
// 处理，加解密都只处理完整的 8 字节块，尾部不足一块的字节原样保留。
type Blowfish struct {
	p [18]uint32
	s [4][256]uint32
}

// f 是 Blowfish 的轮函数，保持原实现的运算顺序（加法/异或不可交换）。
func (b *Blowfish) f(x uint32) uint32 {
	return b.s[3][x&0xff] + (b.s[2][(x>>8)&0xff] ^ (b.s[0][x>>24] + b.s[1][(x>>16)&0xff]))
}

// NewBlowfish 用给定密钥扩展 P/S 表。
//
// 空密钥在 Rust 里会因取模零而 panic；这里保持同样的前置条件，调用方必须传入
// 非空密钥（本包内部的密钥都是 6 或 32 字节）。
func NewBlowfish(key []byte) *Blowfish {
	if len(key) == 0 {
		panic("format: Blowfish 密钥不能为空")
	}
	b := &Blowfish{p: PInit, s: [4][256]uint32{S0Init, S1Init, S2Init, S3Init}}
	keyIndex := 0
	for i := 0; i < 18; i++ {
		var v uint32
		for j := 0; j < 4; j++ {
			v = v<<8 | uint32(key[keyIndex%len(key)])
			keyIndex++
		}
		b.p[i] ^= v
	}
	var l, r uint32
	for i := 0; i < 9; i++ {
		l, r = b.enc(l, r)
		b.p[2*i] = l
		b.p[2*i+1] = r
	}
	for box := 0; box < 4; box++ {
		for i := 0; i < 128; i++ {
			l, r = b.enc(l, r)
			b.s[box][2*i] = l
			b.s[box][2*i+1] = r
		}
	}
	return b
}

// enc 是单块加密，返回 (左, 右)。
func (b *Blowfish) enc(l, r uint32) (uint32, uint32) {
	a := l ^ b.p[0]
	c := r ^ b.f(a) ^ b.p[1]
	for k := 2; k < 16; k++ {
		cur := b.p[k] ^ b.f(c) ^ a
		a = c
		c = cur
	}
	v19, v18 := c, a
	return v19 ^ b.p[17], b.f(v19) ^ v18 ^ b.p[16]
}

// Dec 是单块解密，返回 (左, 右)；与 Rust 原实现一样保存中间值。
func (b *Blowfish) Dec(l, r uint32) (uint32, uint32) {
	var v [16]uint32
	v[0] = b.p[17] ^ l
	v[1] = b.p[16] ^ (r ^ b.f(v[0]))
	idx := 2
	for k := 15; k >= 2; k-- {
		v[idx] = b.p[k] ^ b.f(v[idx-1]) ^ v[idx-2]
		idx++
	}
	v24 := v[idx-1]
	v18 := b.f(v24) ^ v[idx-2]
	return v24 ^ b.p[0], v18 ^ b.p[1]
}

// Encrypt 原地加密 buf 的所有完整 8 字节块。
func (b *Blowfish) Encrypt(buf []byte) {
	n := len(buf) - len(buf)%8
	for i := 0; i < n; i += 8 {
		l := uint32(buf[i]) | uint32(buf[i+1])<<8 | uint32(buf[i+2])<<16 | uint32(buf[i+3])<<24
		r := uint32(buf[i+4]) | uint32(buf[i+5])<<8 | uint32(buf[i+6])<<16 | uint32(buf[i+7])<<24
		el, er := b.enc(l, r)
		putUint32LE(buf[i:], el)
		putUint32LE(buf[i+4:], er)
	}
}

// Decrypt 原地解密 buf 的所有完整 8 字节块。
func (b *Blowfish) Decrypt(buf []byte) {
	n := len(buf) - len(buf)%8
	for i := 0; i < n; i += 8 {
		l := uint32(buf[i]) | uint32(buf[i+1])<<8 | uint32(buf[i+2])<<16 | uint32(buf[i+3])<<24
		r := uint32(buf[i+4]) | uint32(buf[i+5])<<8 | uint32(buf[i+6])<<16 | uint32(buf[i+7])<<24
		dl, dr := b.Dec(l, r)
		putUint32LE(buf[i:], dl)
		putUint32LE(buf[i+4:], dr)
	}
}

// NegateKey 逐字节取模 256 的相反数；Minori 可执行文件里存的密钥是取反后的。
func NegateKey(key [32]byte) [32]byte {
	var out [32]byte
	for i, b := range key {
		out[i] = -b
	}
	return out
}

// putUint32LE 写入小端 32 位整数。
func putUint32LE(dst []byte, v uint32) {
	dst[0] = byte(v)
	dst[1] = byte(v >> 8)
	dst[2] = byte(v >> 16)
	dst[3] = byte(v >> 24)
}

// uint32LE 读取小端 32 位整数。
func uint32LE(src []byte) uint32 {
	return uint32(src[0]) | uint32(src[1])<<8 | uint32(src[2])<<16 | uint32(src[3])<<24
}

// uint16LE 读取小端 16 位整数。
func uint16LE(src []byte) uint16 {
	return uint16(src[0]) | uint16(src[1])<<8
}
