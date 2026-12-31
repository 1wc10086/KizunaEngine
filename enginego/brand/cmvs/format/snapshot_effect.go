// 对应 Rust: crates/cmvs-core/src/format/snapshot/effect.rs
//
// 实现范围：0x800 配置记录里的 SavedEffect（粒子效果的创建参数，不含实时模拟）：
// 八个变体的解码/编码、32 字节名字段、边界校验。原生写入器只存创建参数；
// 名字字段的填充字节为无损往返保留，只有 NUL 之前的字节才是资源名。
//
// 映射：Rust 是带字段的枚举；Go 用 Kind + 公共字段（Words 最多 6 个、Name 固定
// 32 字节）表示，各变体实际词数由 effectWordCount 决定。
package format

import (
	"fmt"
	"math"
)

// SavedEffectKind 对应 Rust SavedEffect 的变体。
type SavedEffectKind int

const (
	SavedEffectLegacyFlakes SavedEffectKind = iota
	SavedEffectLegacyRain
	SavedEffectRain
	SavedEffectFalling
	SavedEffectParticles
	SavedEffectCollision
	// SavedEffectFadingParticles：类型 7 淡出粒子，与类型 6 共用参数布局。
	SavedEffectFadingParticles
	// SavedEffectFragments：类型 8 无体写入，原生读取器丢弃它。
	SavedEffectFragments
)

// SavedEffect 对应 Rust SavedEffect 枚举。
type SavedEffect struct {
	Kind  SavedEffectKind
	Words [6]uint32
	Name  [32]byte
}

// effectWordCount 返回该变体实际使用的 words 数（Rust 变体里的 [u32; N]）。
func effectWordCount(kind SavedEffectKind) int {
	switch kind {
	case SavedEffectLegacyRain, SavedEffectFalling, SavedEffectRain, SavedEffectParticles:
		return 6
	case SavedEffectLegacyFlakes, SavedEffectCollision, SavedEffectFadingParticles:
		return 4
	}
	return 0
}

// SavedEffectNameField 对应 Rust SavedEffect::name_field：取 NUL 前的名字，
// 填满 32 字节字段；名字本身 >=32 字节报错。
func SavedEffectNameField(name []byte) ([32]byte, error) {
	var field [32]byte
	end := len(name)
	for i, b := range name {
		if b == 0 {
			end = i
			break
		}
	}
	if end >= 32 {
		return field, fmt.Errorf("saved particle image name exceeds its 32-byte field")
	}
	copy(field[:], name[:end])
	return field, nil
}

// ImageName 对应 Rust image_name：NUL 之前的资源名；Fragments 为空。
func (e *SavedEffect) ImageName() []byte {
	if e.Kind == SavedEffectFragments {
		return nil
	}
	end := len(e.Name)
	for i, b := range e.Name {
		if b == 0 {
			end = i
			break
		}
	}
	return e.Name[:end]
}

// validate 对应 Rust SavedEffect::validate。
func (e *SavedEffect) validate() error {
	var parameters []uint32
	count := uint32(0)
	switch e.Kind {
	case SavedEffectLegacyFlakes:
		parameters = e.Words[1:3]
		count = e.Words[3]
	case SavedEffectLegacyRain:
		if e.Words[5] == 0 {
			return fmt.Errorf("legacy rain interval must be positive")
		}
		parameters = e.Words[1:5]
	case SavedEffectRain:
		if e.Words[5] == 0 ||
			(e.Words[0]>>8)&0xf > 6 ||
			!matchesRainMode(e.Words[0]&0xf0) {
			return fmt.Errorf("unsupported rain mode or emission interval")
		}
		parameters = e.Words[1:5]
	case SavedEffectFalling:
		parameters = e.Words[:4]
		count = e.Words[4]
	case SavedEffectParticles:
		parameters = e.Words[1:5]
		count = e.Words[5]
	case SavedEffectCollision, SavedEffectFadingParticles:
		parameters = e.Words[1:3]
		count = e.Words[3]
	case SavedEffectFragments:
		return nil
	default:
		return fmt.Errorf("unsupported saved particle effect type")
	}
	hasNUL := false
	for _, b := range e.Name {
		hasNUL = hasNUL || b == 0
	}
	if count > 16_384 || !hasNUL {
		return fmt.Errorf("saved particle count or image name exceeds its supported bound")
	}
	values := make([]float32, len(parameters))
	for i, v := range parameters {
		values[i] = math.Float32frombits(v)
		if math.IsNaN(float64(values[i])) || math.IsInf(float64(values[i]), 0) {
			return fmt.Errorf("saved particle parameters must be finite")
		}
	}
	valid := false
	if e.Kind == SavedEffectFalling {
		valid = values[0] > 0 && values[1] > 0 && values[2] > 0 && values[3] >= 0
	} else {
		valid = values[len(values)-1] > 0
	}
	if !valid {
		return fmt.Errorf("saved particle dimensions or speed are invalid")
	}
	return nil
}

func matchesRainMode(mode uint32) bool {
	switch mode {
	case 0, 0x10, 0x20, 0x30, 0x40, 0x50, 0x60, 0x70, 0x80, 0xa0:
		return true
	}
	return false
}

// DecodeSavedEffect 对应 Rust SavedEffect::decode。
func DecodeSavedEffect(bytes []byte) (SavedEffect, error) {
	if len(bytes) < 4 || bytes[0] != 1 || bytes[1] != 0 {
		return SavedEffect{}, fmt.Errorf("unsupported saved particle record version")
	}
	kind := uint16(bytes[2]) | uint16(bytes[3])<<8
	words := 0
	switch kind {
	case 1, 2, 4, 5:
		words = 6
	case 3, 6, 7:
		words = 4
	case 8:
		if len(bytes) == 4 {
			return SavedEffect{Kind: SavedEffectFragments}, nil
		}
		return SavedEffect{}, fmt.Errorf("unsupported saved particle effect type")
	default:
		return SavedEffect{}, fmt.Errorf("unsupported saved particle effect type")
	}
	if len(bytes) != 4+words*4+32 {
		return SavedEffect{}, fmt.Errorf("saved particle record has an unexpected length")
	}
	var effect SavedEffect
	switch kind {
	case 3:
		effect.Kind = SavedEffectLegacyFlakes
	case 1:
		effect.Kind = SavedEffectLegacyRain
	case 2:
		effect.Kind = SavedEffectFalling
	case 4:
		effect.Kind = SavedEffectRain
	case 5:
		effect.Kind = SavedEffectParticles
	case 6:
		effect.Kind = SavedEffectCollision
	case 7:
		effect.Kind = SavedEffectFadingParticles
	}
	for i := 0; i < words; i++ {
		effect.Words[i] = wordLE(bytes[4+i*4:])
	}
	copy(effect.Name[:], bytes[4+words*4:])
	if err := effect.validate(); err != nil {
		return SavedEffect{}, err
	}
	return effect, nil
}

// Encode 对应 Rust SavedEffect::encode。
func (e SavedEffect) Encode() ([]byte, error) {
	if err := e.validate(); err != nil {
		return nil, err
	}
	var kind uint16
	words := effectWordCount(e.Kind)
	switch e.Kind {
	case SavedEffectLegacyFlakes:
		kind = 3
	case SavedEffectLegacyRain:
		kind = 1
	case SavedEffectRain:
		kind = 4
	case SavedEffectFalling:
		kind = 2
	case SavedEffectParticles:
		kind = 5
	case SavedEffectCollision:
		kind = 6
	case SavedEffectFadingParticles:
		kind = 7
	case SavedEffectFragments:
		kind = 8
	default:
		return nil, fmt.Errorf("unsupported saved particle effect type")
	}
	out := []byte{1, 0, byte(kind), byte(kind >> 8)}
	for i := 0; i < words; i++ {
		v := e.Words[i]
		out = append(out, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
	}
	if e.Kind != SavedEffectFragments {
		out = append(out, e.Name[:]...)
	}
	return out, nil
}
