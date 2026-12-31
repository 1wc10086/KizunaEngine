package format

import (
	"encoding/binary"
	"io"
	"math/bits"
)

// 本文件对应 Rust format/digest.rs：零依赖 SHA-256（FIPS 180-4）增量实现，
// 供 exe/start 文件的 profile 指纹使用。Rust 的 aarch64 SHA2 指令快路径是平台优化，
// 这里保留与 compress_scalar 完全一致的标量算法（常量、查表、位运算逐项照搬），
// 因此任何输入下的结果都与 Rust 标量路径相同。

// digestRound 对应 Rust digest.rs 的 ROUND[64]（FIPS 180-4 轮常量）。
var digestRound = [64]uint32{
	0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
	0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
	0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
	0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
	0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
	0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
	0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
	0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
}

// digestInitial 对应 Rust digest.rs 的 INITIAL[8]。
var digestInitial = [8]uint32{
	0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19,
}

// SHA256 是增量 SHA-256（Rust digest::Sha256）。
type SHA256 struct {
	state    [8]uint32
	block    [64]byte
	buffered int
	length   uint64
}

// NewSHA256 对应 Rust Sha256::new/default。
func NewSHA256() *SHA256 {
	return &SHA256{state: digestInitial}
}

// Write 实现 io.Writer（Rust impl io::Write for Sha256）。
func (h *SHA256) Write(p []byte) (int, error) {
	h.Update(p)
	return len(p), nil
}

// Update 追加数据；length 用 uint64 自然回绕，与 Rust wrapping_add 一致。
func (h *SHA256) Update(data []byte) {
	h.length += uint64(len(data))
	if h.buffered != 0 {
		take := 64 - h.buffered
		if take > len(data) {
			take = len(data)
		}
		copy(h.block[h.buffered:], data[:take])
		h.buffered += take
		data = data[take:]
		if h.buffered == 64 {
			digestCompressBlock(&h.state, h.block[:])
			h.buffered = 0
		}
	}
	for len(data) >= 64 {
		digestCompressBlock(&h.state, data[:64])
		data = data[64:]
	}
	if len(data) != 0 {
		copy(h.block[:], data)
		h.buffered = len(data)
	}
}

// Finish 完成填充并返回 32 字节摘要。值接收者对应 Rust finish(mut self) 的消费语义：
// 调用后原 hasher 不被修改，也不能继续使用。
func (h SHA256) Finish() [32]byte {
	bits := h.length * 8
	h.Update([]byte{0x80})
	for h.buffered != 56 {
		h.Update([]byte{0})
	}
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], bits)
	h.Update(length[:])
	var out [32]byte
	for i, word := range h.state {
		binary.BigEndian.PutUint32(out[i*4:], word)
	}
	return out
}

// digestCompressBlock 是 Rust compress_scalar 的逐行移植（w[64] 消息扩展 + 64 轮）。
func digestCompressBlock(state *[8]uint32, block []byte) {
	var w [64]uint32
	for i := 0; i < 16; i++ {
		w[i] = binary.BigEndian.Uint32(block[i*4:])
	}
	for i := 16; i < 64; i++ {
		s0 := bits.RotateLeft32(w[i-15], -7) ^ bits.RotateLeft32(w[i-15], -18) ^ (w[i-15] >> 3)
		s1 := bits.RotateLeft32(w[i-2], -17) ^ bits.RotateLeft32(w[i-2], -19) ^ (w[i-2] >> 10)
		w[i] = w[i-16] + s0 + w[i-7] + s1
	}
	a, b, c, d, e, f, g, h := state[0], state[1], state[2], state[3], state[4], state[5], state[6], state[7]
	for i := 0; i < 64; i++ {
		s1 := bits.RotateLeft32(e, -6) ^ bits.RotateLeft32(e, -11) ^ bits.RotateLeft32(e, -25)
		choose := (e & f) ^ (^e & g)
		t1 := h + s1 + choose + digestRound[i] + w[i]
		s0 := bits.RotateLeft32(a, -2) ^ bits.RotateLeft32(a, -13) ^ bits.RotateLeft32(a, -22)
		majority := (a & b) ^ (a & c) ^ (b & c)
		t2 := s0 + majority
		h = g
		g = f
		f = e
		e = d + t1
		d = c
		c = b
		b = a
		a = t1 + t2
	}
	state[0] += a
	state[1] += b
	state[2] += c
	state[3] += d
	state[4] += e
	state[5] += f
	state[6] += g
	state[7] += h
}

// SHA256Sum 对应 Rust digest::sha256（一次性摘要）。
func SHA256Sum(data []byte) [32]byte {
	h := NewSHA256()
	h.Update(data)
	return h.Finish()
}

// SHA256Reader 对应 Rust digest::sha256_reader：按 64 KiB 块流式计算，不缓存整个输入。
// Rust 以 Ok(0) 作为结束（不区分 EOF），其它读错误原样返回；Go 的 io.Reader 同样是
// n==0 且 err==nil 视为无更多数据，因此这里与 Rust 的错误语义保持一致。
func SHA256Reader(r io.Reader) ([32]byte, error) {
	h := NewSHA256()
	chunk := make([]byte, 64*1024)
	for {
		n, err := r.Read(chunk)
		if n > 0 {
			h.Update(chunk[:n])
		}
		switch {
		case err == io.EOF:
			return h.Finish(), nil
		case err != nil:
			return [32]byte{}, err
		case n == 0:
			return h.Finish(), nil
		}
	}
}

// DigestToHex 对应 Rust digest::to_hex：32 字节摘要转 64 位小写十六进制。
func DigestToHex(digest [32]byte) string {
	const hexDigits = "0123456789abcdef"
	out := make([]byte, 64)
	for i, b := range digest {
		out[i*2] = hexDigits[b>>4]
		out[i*2+1] = hexDigits[b&15]
	}
	return string(out)
}

func digestHexNibble(b byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	}
	return 0, false
}

// ParseDigestHex 对应 Rust digest::parse_hex：恰好 64 位十六进制（大小写均可）。
func ParseDigestHex(text string) ([32]byte, bool) {
	var out [32]byte
	if len(text) != 64 {
		return out, false
	}
	for i := 0; i < 32; i++ {
		hi, ok := digestHexNibble(text[i*2])
		if !ok {
			return out, false
		}
		lo, ok := digestHexNibble(text[i*2+1])
		if !ok {
			return out, false
		}
		out[i] = hi<<4 | lo
	}
	return out, true
}
