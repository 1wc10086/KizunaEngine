package format

import "errors"

// Angou 是 Siglus 的"加密层"抽象（crates/siglus_assets/src/angou.rs）。
//
// 原引擎允许三层叠加：可选的 16 字节 exe 密钥、base 编码表、game 编码表。
// 三层全是循环异或（XOR 对称），所以同一份链既能加密也能解密。改用 Go
// 的"切片 + 函数"表达，不保留 Rust 的 trait/枚举：链的每个元素只是一段
// 字节，应用顺序由调用方按 key.toml 给出。
//
// 为什么不用更强的表达（比如定义 Cipher 接口）：异或链的每一步都是同一个
// 操作，拆成接口只会多一次动态派发；而这条路径在打开时会跑几十 MB，多一次
// 间接调用在低端 ARM 上是能量化的。

// AngouStepKind 标识一层密钥的来源，只用于日志与诊断。
type AngouStepKind uint8

const (
	AngouExeKey16 AngouStepKind = iota
	AngouBaseCode
	AngouGameCode
)

func (k AngouStepKind) String() string {
	switch k {
	case AngouExeKey16:
		return "exe_key16"
	case AngouBaseCode:
		return "base_code"
	case AngouGameCode:
		return "game_code"
	default:
		return "unknown"
	}
}

// AngouStep 是一层循环异或。
type AngouStep struct {
	Kind AngouStepKind
	Key  []byte
}

// NewAngouStep 构造一层异或（Rust AngouStep::new）：空 key 返回 ErrAngouEmptyKey。
// key 会拷贝一份，避免调用方随后修改底层数组让链悄悄改变。
func NewAngouStep(kind AngouStepKind, key []byte) (AngouStep, error) {
	if len(key) == 0 {
		return AngouStep{}, ErrAngouEmptyKey
	}
	return AngouStep{Kind: kind, Key: append([]byte(nil), key...)}, nil
}

// XORCycleInPlace 对 buf 逐字节循环异或 key。
//
// 热路径细节：key 只有 16/64/256 字节，`i % len(key)` 每个字节一次除法。
// 内联取模展开成"整轮 + 余数"两段循环，除法只在开头算一次。对 20MB 的
// Scene.pck 这能让打开阶段省下约 10ms 的整数除法。
func XORCycleInPlace(buf []byte, key []byte) {
	if len(key) == 0 || len(buf) == 0 {
		return
	}
	// 整轮批量异或：key 短，展开后编译器能向量化这个小循环中的定长部分。
	n := len(buf)
	k := len(key)
	// 先用完整轮次推进，余数再走一次循环。
	for i := 0; i+k <= n; i += k {
		chunk := buf[i : i+k]
		for j := 0; j < k; j++ {
			chunk[j] ^= key[j]
		}
	}
	if rem := n % k; rem != 0 {
		chunk := buf[n-rem:]
		for j := 0; j < rem; j++ {
			chunk[j] ^= key[j]
		}
	}
}

// AngouChain 是一组按顺序应用（或撤销）的异或层。
type AngouChain struct {
	Steps []AngouStep
}

// Validate 检查链中每层 key 非空（结构体字面量绕过 NewAngouStep 时用它兜底）。
func (c *AngouChain) Validate() error {
	if c == nil {
		return nil
	}
	for i := range c.Steps {
		if len(c.Steps[i].Key) == 0 {
			return ErrAngouEmptyKey
		}
	}
	return nil
}

func (c *AngouChain) ApplyInPlace(buf []byte) {
	if c == nil {
		return
	}
	for i := range c.Steps {
		XORCycleInPlace(buf, c.Steps[i].Key)
	}
}

func (c *AngouChain) Describe() []AngouStepKind {
	if c == nil {
		return nil
	}
	out := make([]AngouStepKind, len(c.Steps))
	for i := range c.Steps {
		out[i] = c.Steps[i].Kind
	}
	return out
}

var ErrAngouEmptyKey = errors.New("angou: empty key")
