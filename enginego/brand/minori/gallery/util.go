package gallery

// Rect 是 [x0, y0, x1, y1] 逻辑坐标矩形，对应参考实现的 [f32; 4]。
type Rect [4]float32

// InRect 使用半开区间：右/下边界不算命中，与参考实现一致。
func InRect(x, y float32, r Rect) bool {
	return x >= r[0] && x < r[2] && y >= r[1] && y < r[3]
}

// asciiLower 只折叠 ASCII 大写字母，对应 Rust 的 to_ascii_lowercase：
// 素材名里的日文/全角字符保持原样，才能与封包条目逐字匹配。
func asciiLower(s string) string {
	b := []byte(s)
	changed := false
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
			changed = true
		}
	}
	if !changed {
		return s
	}
	return string(b)
}

// asciiUpper 只折叠 ASCII 小写字母，对应 Rust 的 to_ascii_uppercase。
func asciiUpper(s string) string {
	b := []byte(s)
	changed := false
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - ('a' - 'A')
			changed = true
		}
	}
	if !changed {
		return s
	}
	return string(b)
}

func saturatingAdd8(v, add uint8) uint8 {
	if int(v)+int(add) > 255 {
		return 255
	}
	return v + add
}

func saturatingSub8(v, sub uint8) uint8 {
	if v < sub {
		return 0
	}
	return v - sub
}

// remEuclid 对应 Rust 的 rem_euclid，b 必须为正。
func remEuclid(a, b int64) int64 {
	r := a % b
	if r < 0 {
		r += b
	}
	return r
}
