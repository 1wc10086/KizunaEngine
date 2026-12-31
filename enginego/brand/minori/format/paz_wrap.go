package format

// 第三方汉化补丁用来包裹整个 PAZ 文件的块 RC4。
//
// 这一层不属于 Minori 引擎：补丁的 loader 挂接文件读取，在引擎解析前解密字节。
// 布局来自补丁自身的运行时（见 docs/paz-compatibility.md）：
//
// - master 是口令的普通 RC4 密钥流；
// - digest 是口令小写十六进制 MD5（32 字节），每两个字节互换，再整体反转；
// - 文件按 4 KiB 分块。第 b 块取 w = master[4b..4b+4]，用
//   `w ‖ digest ‖ le32(le32(w) ^ b` 这 40 字节作 RC4 密钥，丢弃 36 字节加块内
//   偏移，其余与数据异或。
//
// 该方案可随机访问且与文件名无关，因此一个口令能解同一补丁的所有归档。
// 只有解出的头部看起来像 PAZ 头时才接受口令。

import (
	"crypto/md5"
	"fmt"
	"sync"
)

const (
	wrapBlock     = 0x1000
	wrapBlockDrop = 0x24
)

// wrapperPasswords 是已知的包裹口令。识别只看数据，标题只用于日志。
var wrapperPasswords = []struct {
	Title    string
	Password []byte
}{
	{"ef - the latter tale 汉化补丁", []byte("galstars_ef2")},
}

// wrapRc4 是可保存/恢复状态的 RC4。
type wrapRc4 struct {
	s [256]byte
	i byte
	j byte
}

// newWrapRc4 用 key 初始化 RC4 状态；空 key 会 panic（与原实现一致）。
func newWrapRc4(key []byte) *wrapRc4 {
	if len(key) == 0 {
		panic("format: RC4 密钥不能为空")
	}
	r := &wrapRc4{}
	for index := range r.s {
		r.s[index] = byte(index)
	}
	var j byte
	for i := 0; i < 256; i++ {
		j += r.s[i] + key[i%len(key)]
		r.s[i], r.s[j] = r.s[j], r.s[i]
	}
	return r
}

// next 返回下一个密钥流字节并推进状态。
func (r *wrapRc4) next() byte {
	r.i++
	r.j += r.s[r.i]
	r.s[r.i], r.s[r.j] = r.s[r.j], r.s[r.i]
	return r.s[r.s[r.i]+r.s[r.j]]
}

// skip 丢弃 count 个密钥流字节。
func (r *wrapRc4) skip(count int) {
	for i := 0; i < count; i++ {
		r.next()
	}
}

// BlockRc4 是单个被包裹文件的可随机访问解码器。
//
// master 密钥流是顺序生成的，用互斥锁保护，允许多个读取者并发访问。
type BlockRc4 struct {
	title    string
	digest   [32]byte
	mu       sync.Mutex
	stream   *wrapRc4
	produced []byte
}

// NewBlockRc4 用口令构造解码器；title 只用于诊断。
func NewBlockRc4(title string, password []byte) *BlockRc4 {
	sum := md5.Sum(password)
	hex := fmt.Sprintf("%x", sum[:])
	var digest [32]byte
	copy(digest[:], hex)
	for i := 0; i+2 <= len(digest); i += 2 {
		digest[i], digest[i+1] = digest[i+1], digest[i]
	}
	for i, j := 0, len(digest)-1; i < j; i, j = i+1, j-1 {
		digest[i], digest[j] = digest[j], digest[i]
	}
	return &BlockRc4{title: title, digest: digest, stream: newWrapRc4(password)}
}

// Title 返回补丁标题（只用于日志）。
func (b *BlockRc4) Title() string { return b.title }

// blockWord 返回 master 密钥流的第 block 个 4 字节字。
func (b *BlockRc4) blockWord(block uint64) [4]byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	end := (int(block) + 1) * 4
	for len(b.produced) < end {
		b.produced = append(b.produced, b.stream.next())
	}
	start := int(block) * 4
	var word [4]byte
	copy(word[:], b.produced[start:end])
	return word
}

// Apply 原地异或 data；data 从被包裹文件的第 position 字节开始。
//
// 同一份数据的任意切分都应得到相同结果，这是补丁按需读取的前提。
func (b *BlockRc4) Apply(position uint64, data []byte) {
	rest := data
	for len(rest) > 0 {
		block := position / wrapBlock
		offset := int(position % wrapBlock)
		word := b.blockWord(block)
		var key [40]byte
		copy(key[:4], word[:])
		copy(key[4:36], b.digest[:])
		mixed := uint32LE(word[:]) ^ uint32(block)
		key[36] = byte(mixed)
		key[37] = byte(mixed >> 8)
		key[38] = byte(mixed >> 16)
		key[39] = byte(mixed >> 24)
		stream := newWrapRc4(key[:])
		stream.skip(wrapBlockDrop + offset)
		take := len(rest)
		if limit := int(wrapBlock) - offset; take > limit {
			take = limit
		}
		for i := 0; i < take; i++ {
			rest[i] ^= stream.next()
		}
		rest = rest[take:]
		position += uint64(take)
	}
}
