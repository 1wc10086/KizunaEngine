// 表达式求值：cali.c 的忠实移植。
//
// “cali”是 System3.x 的紧凑表达式编码：变量引用与立即数共用一条字节流，
// 运算符是 0x74..0x7f 的后缀式记号。所有中间值都是 16 位（上游 vmvar_t 栈），
// 加减乘在特定位置会饱和到 0xffff 或 0，不能换成普通 int 运算。
package engine

// 运算符编码（与上游 cali.c 的 #define 一致）。
const (
	opAnd    = 0x74
	opOr     = 0x75
	opXor    = 0x76
	opMul    = 0x77
	opDiv    = 0x78
	opAdd    = 0x79
	opSub    = 0x7a
	opEqual  = 0x7b
	opLT     = 0x7c
	opGT     = 0x7d
	opNEqual = 0x7e
	opEnd    = 0x7f

	opC0Index = 1
	opC0Mod   = 2
	opC0LE    = 3
	opC0GE    = 4
)

// caliDepthMax 是表达式栈上限，与上游一致。
const caliDepthMax = 256

// getVar 对应上游 static getVar：解析一个变量引用。
func (e *Engine) getVar(c0 byte, ref *VarRef) *VMVar {
	addr := e.slGetIndex()
	var v int
	if c0&0x40 == 0 {
		v = int(c0 & 0x3f)
	} else {
		c1 := e.slGetc()
		if c0 != 0xc0 {
			v = int(c0&0x3f)*256 + int(c1)
		} else if c1 == 1 {
			c0 = e.slGetc()
			c1 = e.slGetc()
			v = int(c0)<<8 | int(c1)
			index := e.getCaliValue()
			store := e.vRefIndexed(v, index, ref)
			if store == nil {
				e.logWarning("cali: %03d:%05x: Out of bounds index access: %s[%d]",
					e.slGetPage(), addr, e.vName(v), index)
			}
			return store
		} else if c1 >= 0x40 {
			v = int(c1)
		} else {
			e.fatal("Invalid variable reference")
			return nil
		}
	}
	store := e.vRef(v, ref)
	if store == nil {
		e.logWarning("cali: %03d:%05x: Out of bounds array access: %s", e.slGetPage(), addr, e.vName(v))
	}
	return store
}

// getCaliVariable 对应 getCaliVariable：读一个变量引用并消费结尾的 OP_END。
func (e *Engine) getCaliVariable() *VMVar {
	v := e.getVar(e.slGetc(), nil)
	if e.slGetc() != opEnd {
		e.fatal("Invalid variable expression")
	}
	return v
}

// getCaliArray 对应 getCaliArray：读变量引用并返回完整 VarRef。
func (e *Engine) getCaliArray(ref *VarRef) bool {
	ok := e.getVar(e.slGetc(), ref) != nil
	if e.slGetc() != opEnd {
		e.fatal("Invalid variable expression")
	}
	return ok
}

// getVariable 对应 getVariable：命令的参数是“变量位置”，不读 OP_END。
func (e *Engine) getVariable() *VMVar {
	return e.getVar(e.slGetc(), nil)
}

// getCaliValue 对应 getCaliValue：后缀表达式求值。
func (e *Engine) getCaliValue() int {
	var stack [caliDepthMax]uint16
	sp := 0
	pop := func() int {
		sp--
		return int(stack[sp])
	}
	push := func(v int) {
		stack[sp] = uint16(v) // 上游栈元素是 uint16_t，赋值即截断
		sp++
	}

	for {
		c0 := e.slGetc()
		if c0 == opEnd {
			break
		}
		if c0&0x80 != 0 { // 变量
			c1 := byte(e.slGetcAt(e.slGetIndex()))
			readVar := false
			if c0 == 0xc0 {
				if c1 == opC0Index || c1 >= 0x34 {
					readVar = true
				} else {
					c1 = e.slGetc()
					switch c1 {
					case opC0Mod:
						rhs, lhs := pop(), pop()
						if rhs != 0 {
							push(lhs % rhs)
						} else {
							push(0)
						}
						continue
					case opC0LE:
						rhs, lhs := pop(), pop()
						if lhs <= rhs {
							push(1)
						} else {
							push(0)
						}
						continue
					case opC0GE:
						rhs, lhs := pop(), pop()
						if lhs >= rhs {
							push(1)
						} else {
							push(0)
						}
						continue
					default:
						if c1 < 0x34 {
							e.fatal("Unknown operator")
						}
						readVar = true
					}
				}
			} else {
				readVar = true
			}
			if readVar {
				t := e.getVar(c0, nil)
				if t != nil {
					push(int(*t))
				} else {
					push(0)
				}
			}
			continue
		}
		switch c0 {
		case opNEqual:
			rhs, lhs := pop(), pop()
			if lhs != rhs {
				push(1)
			} else {
				push(0)
			}
		case opGT:
			rhs, lhs := pop(), pop()
			if lhs > rhs {
				push(1)
			} else {
				push(0)
			}
		case opLT:
			rhs, lhs := pop(), pop()
			if lhs < rhs {
				push(1)
			} else {
				push(0)
			}
		case opEqual:
			rhs, lhs := pop(), pop()
			if lhs == rhs {
				push(1)
			} else {
				push(0)
			}
		case opSub:
			rhs, lhs := pop(), pop()
			result := lhs - rhs
			if result < 0 {
				push(0)
			} else {
				push(result)
			}
		case opAdd:
			rhs, lhs := pop(), pop()
			result := lhs + rhs
			if result > 0xffff {
				push(0xffff)
			} else {
				push(result)
			}
		case opDiv:
			rhs, lhs := pop(), pop()
			if rhs != 0 {
				push(lhs / rhs)
			} else {
				push(0)
			}
		case opMul:
			rhs, lhs := pop(), pop()
			result := lhs * rhs
			if result > 0xffff {
				push(0xffff)
			} else {
				push(result)
			}
		case opXor:
			rhs, lhs := pop(), pop()
			push(lhs ^ rhs)
		case opOr:
			rhs, lhs := pop(), pop()
			push(lhs | rhs)
		case opAnd:
			rhs, lhs := pop(), pop()
			push(lhs & rhs)
		default: // 立即数
			if c0&0x40 != 0 {
				push(int(c0 & 0x3f))
			} else {
				c1 := e.slGetc()
				if c0 == 0 && c1 <= 0x33 {
					e.fatal("Invalid cali")
				}
				push(int(c0&0x3f)<<8 | int(c1))
			}
		}
	}
	if sp != 1 {
		e.logWarning("cali: Unexpected end of expression at %03d:%05x", e.slGetPage(), e.slGetIndex())
		return 0
	}
	sp--
	return int(stack[sp])
}
