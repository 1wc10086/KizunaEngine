package format

// AniFrame 是 ANI 动画里的一帧：标签、尺寸、标志、位置与 RGBA 像素。
type AniFrame struct {
	Label string
	W     uint16
	H     uint16
	Flags uint16
	X     uint16
	Y     uint16
	RGBA  []byte
}

// Ani 是一份 ANI 动画（若干帧顺序排列）。
type Ani struct {
	Frames []AniFrame
}

// AniError 是 ANI 解析/编码错误；Error() 固定带 "ani: " 前缀。
type AniError struct {
	Reason string
}

func (e *AniError) Error() string { return "ani: " + e.Reason }

func aniError(reason string) error { return &AniError{Reason: reason} }

// ParseAni 解析 ANI 字节流。
//
// 文件头为 00 01 <u16le 帧数> 00 00 00 00；每帧是 NUL 结尾的 CP932 标签、
// 5 个 u16（宽、高、标志、x、y）和 BGRA 像素。像素在这里就换成 RGBA，
// 与 Rust 原实现一致；任何越界都返回错误而不是 panic。
func ParseAni(data []byte) (*Ani, error) {
	if len(data) < 8 || data[0] != 0 || data[1] != 1 ||
		data[4] != 0 || data[5] != 0 || data[6] != 0 || data[7] != 0 {
		return nil, aniError("bad header")
	}
	count := int(uint16LE(data[2:]))
	frames := make([]AniFrame, 0, count)
	p := 8
	for i := 0; i < count; i++ {
		nul := -1
		for j := p; j < len(data); j++ {
			if data[j] == 0 {
				nul = j - p
				break
			}
		}
		if nul < 0 {
			return nil, aniError("unterminated label")
		}
		label := CP932ToString(data[p : p+nul])
		p += nul + 1
		if p+10 > len(data) {
			return nil, aniError("truncated frame header")
		}
		var f [5]uint16
		for k := range f {
			f[k] = uint16LE(data[p+2*k:])
		}
		p += 10
		w, h := int(f[0]), int(f[1])
		pxLen := w * h * 4
		// 与 Rust 的 checked_mul 对应：int 溢出时 w*h*4 会变成负数或回绕。
		if w != 0 && h != 0 && (pxLen/4/w != h || pxLen < 0) {
			return nil, aniError("size overflow")
		}
		if p+pxLen > len(data) || pxLen < 0 {
			return nil, aniError("truncated pixels")
		}
		rgba := append([]byte(nil), data[p:p+pxLen]...)
		for px := 0; px+4 <= len(rgba); px += 4 {
			rgba[px], rgba[px+2] = rgba[px+2], rgba[px]
		}
		p += pxLen
		frames = append(frames, AniFrame{Label: label, W: f[0], H: f[1], Flags: f[2], X: f[3], Y: f[4], RGBA: rgba})
	}
	if p != len(data) {
		return nil, aniError("trailing bytes")
	}
	return &Ani{Frames: frames}, nil
}

// IsAni 只凭文件头判断是否为 ANI：00 01、偶数帧数、后四字节为零。
func IsAni(data []byte) bool {
	return len(data) >= 8 && data[0] == 0 && data[1] == 1 && data[2]%2 == 0 &&
		data[4] == 0 && data[5] == 0 && data[6] == 0 && data[7] == 0
}

// Encode 把动画写回 ANI 字节流。
//
// 标签必须是 CP932 可表示且不含 NUL 的字符串；像素长度必须恰好等于
// 宽×高×4。输出时 RGBA 再换回 BGRA，与解析互逆。
func (a *Ani) Encode() ([]byte, error) {
	if len(a.Frames) > 0xffff {
		return nil, aniError("too many frames")
	}
	out := []byte{0x00, 0x01, byte(len(a.Frames)), byte(len(a.Frames) >> 8), 0, 0, 0, 0}
	for _, frame := range a.Frames {
		if containsNUL(frame.Label) {
			return nil, aniError("label contains NUL")
		}
		label, ok := StringToCP932Strict(frame.Label)
		if !ok {
			return nil, aniError("label is not representable in cp932")
		}
		expected := int(frame.W) * int(frame.H) * 4
		// checked_mul：宽高都是 u16，乘积最大 0xFFFE0001，乘 4 会超出 32 位但在
		// 64 位 int 上不会溢出；为保持原语义仍检查回绕。
		if frame.W != 0 && frame.H != 0 && (expected/4/int(frame.W) != int(frame.H) || expected < 0) {
			return nil, aniError("size overflow")
		}
		if len(frame.RGBA) != expected {
			return nil, aniError("rgba length does not match dimensions")
		}
		out = append(out, label...)
		out = append(out, 0)
		for _, value := range []uint16{frame.W, frame.H, frame.Flags, frame.X, frame.Y} {
			out = append(out, byte(value), byte(value>>8))
		}
		for px := 0; px+4 <= len(frame.RGBA); px += 4 {
			out = append(out, frame.RGBA[px+2], frame.RGBA[px+1], frame.RGBA[px], frame.RGBA[px+3])
		}
	}
	return out, nil
}

// containsNUL 报告字符串是否含 NUL；Go 字符串允许任意字节，而 Rust 的 char 也允许 U+0000。
func containsNUL(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == 0 {
			return true
		}
	}
	return false
}
