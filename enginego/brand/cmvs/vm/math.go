// 对应 Rust vm/math.rs：极坐标/笛卡尔坐标换算与 abs/min/max 系统命令。
//
// Rust 处理器经 dispatch::Call 读参数并用返回词完成命令；本包没有 Call 类型
// （系统命令分派在 session 层），所以用内部 mathCall 复刻它的参数记账：
// argument 记录已读参数位，complete 先校验命名参数与弹栈字节数一致，再完成
// 挂起的系统命令。纯数值部分独立成函数，session 层可直接复用。
package vm

import "math"

// mathCall 对齐 Rust dispatch Call 的参数记账与完成校验。
type mathCall struct {
	m         *Machine
	command   uint16
	opcode    uint16
	arguments uint64
}

func newMathCall(m *Machine, command uint16) *mathCall {
	source := command
	if s, ok := m.PendingSourceCmd(); ok {
		source = s
	}
	return &mathCall{m: m, command: command, opcode: 0x2000 + source}
}

func (c *mathCall) err(reason string) error {
	// Rust Call::error 用调用点 pc 与 0x2000+source_command 作 opcode。
	return evalErr(int(c.m.PC), c.opcode, reason)
}

// argument 对应 Call::argument：distance 从 4 起、为 4 的倍数、最大 256。
func (c *mathCall) argument(distance int, name string) (uint32, error) {
	if distance == 0 || distance%4 != 0 || distance > 256 {
		return 0, c.err("invalid named argument distance")
	}
	v, err := c.m.Argument(distance)
	if err != nil {
		return 0, c.err(name)
	}
	c.arguments |= uint64(1) << (uint(distance/4) - 1)
	return v, nil
}

// requireArguments 对应 Call::require_arguments：已读参数位必须与返回词的
// cleanup 字节数完全一致（每参数 4 字节，最多 64 个）。
func (c *mathCall) requireArguments(bytes int) error {
	if bytes > 256 || bytes%4 != 0 {
		return c.err("invalid command argument byte count")
	}
	words := uint(bytes / 4)
	expected := ^uint64(0)
	if words < 64 {
		expected = (uint64(1) << words) - 1
	}
	if c.arguments != expected {
		return c.err("named arguments disagree with command stack cleanup")
	}
	return nil
}

// complete 对应 Call::complete：校验参数后完成系统命令（弹栈、前进 PC）。
func (c *mathCall) complete(flags uint16) error {
	if err := c.requireArguments(CleanupBytes(flags)); err != nil {
		return err
	}
	_, err := c.m.CompleteSystemStep(flags)
	return err
}

// TruncateF64ToInt32 对应 math.rs trunc_f64_i32（x87 ftol）：
// 先截断再判界，越界（含 ±inf）给整数不定值 i32::MIN。
// Rust 的 `v as i32` 对 NaN 饱和转换为 0，这里显式照抄，避免 Go 平台相关的 NaN 转换。
func TruncateF64ToInt32(v float64) int32 {
	if math.IsNaN(v) {
		return 0
	}
	t := math.Trunc(v)
	if t < -2147483648.0 || t > 2147483647.0 {
		return -2147483648
	}
	return int32(v)
}

// PolarPointXY 是 handle_polar_point_with 的数值部分：
// degrees 时角度先 wrapping_mul(100)，弧度 = angle/18000*pi，再乘半径取整。
func PolarPointXY(angleRaw uint32, radiusRaw uint32, degrees bool, pi float64) (int32, int32) {
	angle := int32(angleRaw)
	if degrees {
		angle = int32(uint32(angle) * 100) // wrapping_mul(100)
	}
	radius := float64(int32(radiusRaw))
	radians := float64(angle) / 18000.0 * pi
	return TruncateF64ToInt32(math.Cos(radians) * radius),
		TruncateF64ToInt32(math.Sin(radians) * radius)
}

// HandlePolarPoint 对应 math.rs handle_polar_point（命令 0xd8/0xd9/0x4e7/0x4ec）。
// 0x4e7/0x4ec 用 f64 的 PI，其余用 f32 PI 提升到 f64（与原版常量精度一致）。
func HandlePolarPoint(m *Machine, command uint16) error {
	c := newMathCall(m, command)
	angle, err := c.argument(4, "angle")
	if err != nil {
		return err
	}
	radius, err := c.argument(8, "radius")
	if err != nil {
		return err
	}
	degrees := command != 0xd9 && command != 0x4ec
	pi := float64(float32(math.Pi))
	if command == 0x4e7 || command == 0x4ec {
		pi = math.Pi
	}
	x, y := PolarPointXY(angle, radius, degrees, pi)
	if err := c.complete(0x4008); err != nil {
		return err
	}
	if err := m.State.SetSystemInteger(1, uint32(x)); err != nil {
		return err
	}
	return m.State.SetSystemInteger(2, uint32(y))
}

// CartesianToPolarValues 是 handle_cartesian_to_polar 的数值部分：
// 0x4e8 输出整数角度与距离，其余输出百分之一度。角度规整到 [0, full)。
func CartesianToPolarValues(command uint16, x1, y1, x2, y2 int32) (int32, int32) {
	scale := 1.0
	full := int32(360)
	if command != 0x4e8 {
		scale = 100.0
		full = 36000
	}
	// wrapping_sub 后转 f64；Go int32 减法同样回绕。
	dx := float64(x2 - x1)
	dy := float64(y2 - y1)
	theta := math.Atan2(dy, dx)
	angle := TruncateF64ToInt32((180.0 / math.Pi) * theta * -scale)
	if angle < 0 {
		angle = int32(uint32(angle) + uint32(full)) // wrapping_add(full)
	}
	angle = int32(uint32(full) - uint32(angle)) // full.wrapping_sub(angle)
	if angle == full {
		angle = 0
	}
	var dist int32
	if x2 == x1 {
		d := y2 - y1
		if d < 0 {
			d = -d // wrapping_abs：MIN 取负仍是 MIN
		}
		dist = d
	} else {
		dist = TruncateF64ToInt32(dx / math.Cos(theta))
	}
	return angle, dist
}

// HandleCartesianToPolar 对应 math.rs handle_cartesian_to_polar（命令 0x4e8/0x4ed）：
// 角度写 system_integer(4)，距离写 system_integer(5)。
func HandleCartesianToPolar(m *Machine, command uint16) error {
	c := newMathCall(m, command)
	x1, err := c.argument(4, "x1")
	if err != nil {
		return err
	}
	y1, err := c.argument(8, "y1")
	if err != nil {
		return err
	}
	x2, err := c.argument(12, "x2")
	if err != nil {
		return err
	}
	y2, err := c.argument(16, "y2")
	if err != nil {
		return err
	}
	angle, dist := CartesianToPolarValues(command, int32(x1), int32(y1), int32(x2), int32(y2))
	if err := c.complete(0x4010); err != nil {
		return err
	}
	if err := m.State.SetSystemInteger(4, uint32(angle)); err != nil {
		return err
	}
	return m.State.SetSystemInteger(5, uint32(dist))
}

// MathResult 对应 math.rs handle 的数值部分：
// 0xd0 wrapping_abs / 0xd1 clamp(b..c) / 0xd2 max / 0xd3 min。
func MathResult(command uint16, a, b, c int32) int32 {
	switch command {
	case 0xd0:
		if a < 0 {
			return -a // wrapping_abs：i32::MIN 取负仍是 MIN
		}
		return a
	case 0xd1:
		v := a
		if b > v {
			v = b
		}
		if c < v {
			v = c
		}
		return v
	case 0xd2:
		if b > a {
			return b
		}
		return a
	default:
		if b < a {
			return b
		}
		return a
	}
}

// HandleMath 对应 math.rs handle（命令 0xd0..0xd3，结果写 system_integer(0)）。
// 0xd0 读 1 个参数，0xd1 读 3 个，其余 2 个；完成时按 4*count 字节弹栈。
func HandleMath(m *Machine, command uint16) error {
	c := newMathCall(m, command)
	count := 2
	switch command {
	case 0xd0:
		count = 1
	case 0xd1:
		count = 3
	}
	names := [3]string{"value", "second value", "upper bound"}
	if command == 0xd1 {
		names = [3]string{"value", "lower bound", "upper bound"}
	}
	var args [3]int32
	for i := 0; i < count; i++ {
		v, err := c.argument(4*(i+1), names[i])
		if err != nil {
			return err
		}
		args[i] = int32(v)
	}
	value := MathResult(command, args[0], args[1], args[2])
	if err := c.complete(0x4000 | uint16(4*count)); err != nil {
		return err
	}
	return m.State.SetSystemInteger(0, uint32(value))
}
