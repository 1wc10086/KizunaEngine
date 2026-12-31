// MES 解释器：sub_19640 与 seg003 的操作数/表达式/条件解码器。
// 操作数按原版可执行文件的方式即时解码成远指针，因此脚本能看到的每个
// 变量就是数据段里真正的引擎变量。
package engine

import (
	"fmt"
	"os"
)

// MES_CODE_OFFSET 是 MES 程序代码在资源里的起始偏移。
const MES_CODE_OFFSET uint16 = 0x17

const (
	RECORD_SIZE      = 0x1F8
	RECORD_COUNT     = 0x1A4
	LOCAL_TABLE_SIZE = 0x44
)

// STATUS_RETURN_ZERO 是哨兵值：处理器要求块直接返回状态 0（L4 取了分支）。
const STATUS_RETURN_ZERO uint16 = 0xfff0

// ---- 字节流 ----

// fetch 是 sub_1ED9A。
func (e *Engine) fetch() (byte, error) {
	pc := e.W(MES_PC)
	if pc > e.W(MES_LEN) {
		return 0, e.Fatal(0x0d)
	}
	var value byte
	if n := len(e.programs); n > 0 {
		bytes := e.programs[n-1].Bytes
		if int(pc) < len(bytes) {
			value = bytes[pc]
		}
	}
	e.SetW(MES_PC, pc+1)
	return value, nil
}

// fetchU16 读一个小端字。
func (e *Engine) fetchU16() (uint16, error) {
	lo, err := e.fetch()
	if err != nil {
		return 0, err
	}
	hi, err := e.fetch()
	if err != nil {
		return 0, err
	}
	return uint16(lo) + uint16(hi)<<8, nil
}

// ---- 操作数 ----

// operand 是 sub_14FFA：把一个直接操作数解码成远指针。
func (e *Engine) operand() (FarPtr, error) {
	encoded, err := e.fetch()
	if err != nil {
		return 0, err
	}
	class := encoded >> 5
	index := uint16(encoded & 0x1f)
	var ptr FarPtr
	switch class {
	case 0:
		if index < 0x1f {
			ptr = dsPtr(SYSTEM_WORDS + index*2)
		} else {
			value, err := e.fetchU16()
			if err != nil {
				return 0, err
			}
			e.SetW(IMM_SCRATCH, value)
			ptr = dsPtr(IMM_SCRATCH)
		}
		e.SetW(OPERAND_KIND, 0)
		e.SetW(OPERAND_WORD, 1)
	case 2:
		table := e.Mem.D(LOCAL_TABLE)
		e.SetW(OPERAND_KIND, 0)
		e.SetW(OPERAND_WORD, 1)
		ptr = ptrAdd(table, int32(index)*2)
	case 1:
		e.SetW(OPERAND_KIND, 1)
		ptr = dsPtr(FIXED_STRINGS + index*0x3e)
	case 6:
		e.SetW(OPERAND_KIND, 2)
		ptr = dsPtr(LARGE_STRINGS + index*0x7d2)
	case 5:
		switch index {
		case 0:
			e.SetW(OPERAND_KIND, 0)
			e.SetW(OPERAND_WORD, 0)
		case 1:
			e.SetW(OPERAND_KIND, 0)
			e.SetW(OPERAND_WORD, 1)
		case 2:
			e.SetW(OPERAND_KIND, 1)
		}
		slot, err := e.fetch()
		if err != nil {
			return 0, err
		}
		ptr = e.Mem.D(INDIRECT_TABLE + uint16(slot)*4)
	case 4:
		result, err := e.expression()
		if err != nil {
			return 0, err
		}
		value := int16(e.Mem.Rw(result))
		e.SetW(OPERAND_KIND, 0)
		e.SetW(OPERAND_WORD, 0)
		if value > 0x100 {
			return 0, e.Fatal(0x17)
		}
		switch index {
		case 5:
			ptr = dsPtr(INDEXED_5 + uint16(value))
		case 8:
			ptr = dsPtr(INDEXED_8 + uint16(value))
		default:
			ptr = 0
		}
	case 3:
		si := uint16(0)
		for {
			b, err := e.fetch()
			if err != nil {
				return 0, err
			}
			switch b {
			case 5, 6:
				slot, err := e.fetch()
				if err != nil {
					return 0, err
				}
				slotIndex := uint16(slot) - 1
				var src FarPtr
				if b == 5 {
					src = ptrAdd(e.Mem.D(MES_RECORD), int32(slotIndex)*0x15)
				} else {
					src = dsPtr(GLOBAL_SLOTS + slotIndex*0x15)
				}
				e.Mem.Strcpy(dsPtr(INLINE_BUF+si), src)
				length := uint16(e.Mem.Strlen(src))
				si = si + length - 1
			default:
				e.SetB(INLINE_BUF+si, b)
			}
			if int16(si) >= 0x7d1 {
				return 0, e.Fatal(0x1b)
			}
			si++
			if b == 0 {
				break
			}
		}
		e.SetW(OPERAND_KIND, 1)
		ptr = dsPtr(INLINE_BUF)
	default:
		ptr = 0
	}
	return ptr, nil
}

func (e *Engine) acc() int32 {
	return int32(uint32(e.W(ACC_LO)) | uint32(e.W(ACC_HI))<<16)
}

func (e *Engine) setAcc(value int32) {
	e.SetW(ACC_LO, uint16(value))
	e.SetW(ACC_HI, uint16(uint32(value)>>16))
}

// expression 是 sub_15222：求一个表达式。返回值指向数值累加器、堆字符串，
// 或列表结束符（空指针）。
func (e *Engine) expression() (FarPtr, error) {
	var result FarPtr
	any := false
	for {
		control, err := e.fetch()
		if err != nil {
			return 0, err
		}
		last := control&0x80 != 0
		op := control & 0x7f
		if op == 0 {
			break
		}
		any = true
		saved := e.acc()
		e.setAcc(0)
		operand, err := e.operand()
		if err != nil {
			return 0, err
		}
		e.setAcc(saved)
		var value uint16
		if e.W(OPERAND_WORD) == 0 {
			value = uint16(e.Mem.Rb(operand))
		} else {
			value = e.Mem.Rw(operand)
		}
		isString := e.W(OPERAND_KIND) != 0
		switch op {
		case 7:
			if !isString {
				result = dsPtr(ACC_LO)
				e.setAcc(int32(value))
			} else {
				length := e.Mem.Strlen(operand)
				result = e.Mem.Realloc(resultHeap(result), length+1)
				e.Mem.Strcpy(result, operand)
			}
		case 1:
			if !isString {
				e.setAcc(e.acc() + int32(value))
			} else {
				length := e.Mem.Strlen(result) + e.Mem.Strlen(operand)
				head := e.Mem.Cstr(result)
				tail := e.Mem.Cstr(operand)
				result = e.Mem.Realloc(resultHeap(result), length+1)
				joined := append(append([]byte{}, head...), tail...)
				e.Mem.StrcpyBytes(result, joined)
			}
		case 2:
			e.setAcc(e.acc() - int32(value))
		case 3:
			e.setAcc(e.acc() * int32(value))
		case 4, 5:
			if value == 0 {
				return 0, fmt.Errorf("uk2: divide error")
			}
			acc := e.acc()
			divisor := int32(value)
			if op == 4 {
				e.setAcc(acc / divisor)
			} else {
				e.setAcc(acc % divisor)
			}
		default:
			return 0, e.Fatal(5)
		}
		if last {
			break
		}
	}
	if e.W(OPERAND_KIND) == 0 {
		acc := e.acc()
		if acc < 0 {
			acc = 0
		}
		if e.W(OPERAND_WORD) != 0 {
			if acc > 0xffff {
				acc = 0xffff
			}
		} else if acc > 0xff {
			acc = 0xff
		}
		e.setAcc(acc)
		if result == 0 && any {
			result = dsPtr(ACC_LO)
		}
	}
	return result, nil
}

// exprWord 求值表达式并按字读取（mov ax, es:[bx]）。
func (e *Engine) exprWord() (uint16, error) {
	ptr, err := e.expression()
	if err != nil {
		return 0, err
	}
	return e.Mem.Rw(ptr), nil
}

// exprByte 求值表达式并按字节读取。
func (e *Engine) exprByte() (byte, error) {
	ptr, err := e.expression()
	if err != nil {
		return 0, err
	}
	return e.Mem.Rb(ptr), nil
}

// freeExpr 释放字符串表达式的结果（sub_2302B）。
func (e *Engine) freeExpr(ptr FarPtr) {
	if ptr != dsPtr(ACC_LO) {
		e.Mem.Free(ptr)
	}
}

// exprList 是 sub_19598(n, buf)：最多读取 max 个以 NUL 结尾的列表值。
func (e *Engine) exprList(max int) ([]uint16, error) {
	var values []uint16
	for len(values) < max {
		ptr, err := e.expression()
		if err != nil {
			return nil, err
		}
		if ptr == 0 {
			break
		}
		values = append(values, e.Mem.Rw(ptr))
	}
	return values, nil
}

// exprArray 对应 expr_array::<N>：Rust 的常量泛型在 Go 里用运行期长度表示，
// 缺失的项保持 0。
func (e *Engine) exprArray(n int) ([]uint16, error) {
	values, err := e.exprList(n)
	if err != nil {
		return nil, err
	}
	out := make([]uint16, n)
	copy(out, values)
	return out, nil
}

// readName 是 sub_195D1：操作数（mode 0）或表达式（mode 1）用
// `%-13.13s` 格式化成 14 字节的名字。
func (e *Engine) readName(expression bool) ([]byte, error) {
	var ptr FarPtr
	var err error
	if expression {
		ptr, err = e.expression()
	} else {
		ptr, err = e.operand()
	}
	if err != nil {
		return nil, err
	}
	name := e.Mem.Cstr(ptr)
	if len(name) > 13 {
		name = name[:13]
	}
	for len(name) < 13 {
		name = append(name, ' ')
	}
	if expression {
		e.freeExpr(ptr)
	}
	return name, nil
}

// ---- 条件 ----

// condition 是 sub_1542C。
func (e *Engine) condition() (bool, error) {
	e.SetW(COND_FLAG, 0)
	join := byte(2)
	for {
		left, err := e.expression()
		if err != nil {
			return false, err
		}
		var leftValue uint16
		if e.W(OPERAND_KIND) == 0 {
			if e.W(OPERAND_WORD) == 0 {
				leftValue = uint16(e.Mem.Rb(left))
			} else {
				leftValue = e.Mem.Rw(left)
			}
		}
		compare, err := e.fetch()
		if err != nil {
			return false, err
		}
		right, err := e.expression()
		if err != nil {
			return false, err
		}
		var rightValue uint16
		isString := e.W(OPERAND_KIND) != 0
		if !isString {
			if e.W(OPERAND_WORD) == 0 {
				rightValue = uint16(e.Mem.Rb(right))
			} else {
				rightValue = e.Mem.Rw(right)
			}
		}
		var outcome bool
		if isString {
			a := e.Mem.Cstr(left)
			b := e.Mem.Cstr(right)
			ordering := interpStrcmp(a, b)
			switch compare {
			case 1:
				outcome = ordering < 0
			case 2:
				outcome = ordering > 0
			case 3:
				outcome = ordering == 0
			case 4:
				outcome = ordering != 0
			}
		} else {
			switch compare {
			case 1:
				outcome = leftValue < rightValue
			case 2:
				outcome = leftValue > rightValue
			case 3:
				outcome = leftValue == rightValue
			case 4:
				outcome = leftValue != rightValue
			}
		}
		var outcomeWord uint16
		if outcome {
			outcomeWord = 1
		}
		flag := e.W(COND_FLAG)
		switch join {
		case 1:
			e.SetW(COND_FLAG, flag&outcomeWord)
		case 2:
			e.SetW(COND_FLAG, flag|outcomeWord)
		}
		if isString {
			e.freeExpr(left)
			e.freeExpr(right)
		}
		join, err = e.fetch()
		if err != nil {
			return false, err
		}
		if join == 0 {
			break
		}
	}
	return e.W(COND_FLAG) != 0, nil
}

// ---- 单字节命令与循环 ----

// assign 是 sub_156C0：赋值。
func (e *Engine) assign() error {
	dst, err := e.operand()
	if err != nil {
		return err
	}
	kind := e.W(OPERAND_KIND)
	switch kind {
	case 0:
		if e.W(OPERAND_WORD) != 0 {
			value, err := e.exprWord()
			if err != nil {
				return err
			}
			e.Mem.Ww(dst, value)
		} else {
			value, err := e.exprWord()
			if err != nil {
				return err
			}
			if value > 0xff {
				value = 0xff
			}
			e.Mem.Wb(dst, byte(value))
		}
	case 1, 2:
		src, err := e.expression()
		if err != nil {
			return err
		}
		limit := 0x7d1
		if kind == 1 {
			limit = 0x3d
		}
		if e.Mem.Strlen(src) >= limit {
			return e.Fatal(0x0f)
		}
		e.Mem.Strcpy(dst, src)
		e.freeExpr(src)
	}
	return nil
}

func (e *Engine) jumpTarget() (uint16, error) {
	return e.fetchU16()
}

// opL0 是 sub_1579F：L0 循环。
func (e *Engine) opL0() (uint16, error) {
	status := uint16(0)
	active := true
	start := e.W(MES_PC)
	for {
		ok, err := e.condition()
		if err != nil {
			return 0, err
		}
		if !ok || !active {
			break
		}
		e.SetW(MES_PC, e.W(MES_PC)+2)
		status, err = e.runBlock()
		if err != nil {
			return 0, err
		}
		if status != 0 {
			active = false
		}
		if status == 1 {
			status = 0
		}
		if status == 6 {
			active = true
			status = 0
		}
		e.SetW(MES_PC, start)
	}
	target, err := e.jumpTarget()
	if err != nil {
		return 0, err
	}
	e.SetW(MES_PC, target)
	return status, nil
}

// opL1 是 sub_15836：L1。
func (e *Engine) opL1() (uint16, error) {
	ok, err := e.condition()
	if err != nil {
		return 0, err
	}
	if ok {
		e.SetW(MES_PC, e.W(MES_PC)+2)
		status, err := e.runBlock()
		if err != nil {
			return 0, err
		}
		e.SetW(COND_FLAG, 1)
		return status, nil
	}
	e.SetW(COND_FLAG, 0)
	target, err := e.jumpTarget()
	if err != nil {
		return 0, err
	}
	e.SetW(MES_PC, target)
	return 0, nil
}

// opL2 是 sub_15872：L2。
func (e *Engine) opL2() (uint16, error) {
	if e.W(COND_FLAG) != 0 {
		target, err := e.jumpTarget()
		if err != nil {
			return 0, err
		}
		e.SetW(MES_PC, target)
		return 0, nil
	}
	e.SetW(MES_PC, e.W(MES_PC)+2)
	status, err := e.runBlock()
	if err != nil {
		return 0, err
	}
	e.SetW(COND_FLAG, 0)
	return status, nil
}

// opL3 是 sub_158A7：L3 计数循环。
func (e *Engine) opL3() (uint16, error) {
	dst, err := e.operand()
	if err != nil {
		return 0, err
	}
	start, err := e.exprWord()
	if err != nil {
		return 0, err
	}
	end, err := e.exprWord()
	if err != nil {
		return 0, err
	}
	step, err := e.exprWord()
	if err != nil {
		return 0, err
	}
	exit, err := e.fetchU16()
	if err != nil {
		return 0, err
	}
	status := uint16(0)
	value := start
	for value <= end {
		e.Mem.Ww(dst, value)
		body := e.W(MES_PC)
		status, err = e.runBlock()
		if err != nil {
			return 0, err
		}
		if status == 0 || status == 6 {
			e.SetW(MES_PC, body)
			value += step
			status = 0
			continue
		}
		if status == 1 {
			status = 0
		}
		break
	}
	e.SetW(MES_PC, exit)
	return status, nil
}

// opL4 是 sub_15783：L4。
func (e *Engine) opL4() (uint16, error) {
	status, err := e.opL1()
	if err != nil {
		return 0, err
	}
	if e.W(COND_FLAG) != 0 {
		if status == 0 {
			return 1, nil
		}
		return status, nil
	}
	return 0, nil
}

// opL5 是 sub_15802：L5。
func (e *Engine) opL5() (uint16, error) {
	if e.W(COND_FLAG) == 0 {
		return e.opL1()
	}
	if _, err := e.condition(); err != nil {
		return 0, err
	}
	target, err := e.jumpTarget()
	if err != nil {
		return 0, err
	}
	e.SetW(MES_PC, target)
	e.SetW(COND_FLAG, 1)
	return 0, nil
}

// ---- 外部 MES ----

// callMes 是 sub_15595：用全新的记录和局部表运行另一个 MES。
func (e *Engine) callMes(name []byte) (uint16, error) {
	if len(name) == 0 || name[0] == 0 {
		return 0, nil
	}
	savedRecord := e.Mem.D(MES_RECORD)
	record := e.Mem.Alloc(RECORD_SIZE)
	e.Mem.SetD(MES_RECORD, record)
	savedPC := e.W(MES_PC)
	savedLen := e.W(MES_LEN)
	bytes, err := e.readResource(name)
	if err != nil {
		return 0, err
	}
	if len(bytes) == 0 || len(bytes) > 0xea60 {
		return 0, e.Fatal(2)
	}
	length := uint16(len(bytes))
	if uint32(length)+uint32(e.W(MES_STACK)) > 0x88b8 {
		return 0, e.Fatal(0x11)
	}
	e.SetW(MES_LEN, length)
	e.programs = append(e.programs, Program{Bytes: bytes})
	e.SetW(MES_PC, MES_CODE_OFFSET)
	savedLocals := e.Mem.D(LOCAL_TABLE)
	locals := e.Mem.Alloc(LOCAL_TABLE_SIZE)
	e.Mem.SetD(LOCAL_TABLE, locals)
	savedName := e.Mem.Cstr(dsPtr(CUR_MES_NAME))
	if e.TraceMes {
		fmt.Fprintf(os.Stderr, "[tick %d] mes %s\n", e.W(TICKS), string(trimName(name)))
	}
	e.Mem.StrcpyBytes(dsPtr(CUR_MES_NAME), trimName(name))
	e.SetW(MES_STACK, e.W(MES_STACK)+length)
	status, resultErr := e.runBlock()
	e.SetW(MES_STACK, e.W(MES_STACK)-length)
	e.Mem.StrcpyBytes(dsPtr(CUR_MES_NAME), savedName)
	e.Mem.SetD(LOCAL_TABLE, savedLocals)
	e.Mem.Free(locals)
	e.programs = e.programs[:len(e.programs)-1]
	e.SetW(MES_PC, savedPC)
	e.SetW(MES_LEN, savedLen)
	e.Mem.SetD(MES_RECORD, savedRecord)
	e.Mem.Free(record)
	if resultErr != nil {
		return 0, resultErr
	}
	if !(status >= 3 && status <= 5) && status != 0 {
		return 0, e.Fatal(7)
	}
	return status, nil
}

// ---- 分发器 ----

// runBlock 是 sub_19640：一直执行到某个块返回状态。
func (e *Engine) runBlock() (uint16, error) {
	for {
		if err := e.InstructionTick(); err != nil {
			return 0, err
		}
		if e.W(ABORT) != 0 {
			return 4, nil
		}
		if e.W(SKIP_SERVICE) == 0 {
			service, err := e.interpreterService()
			if err != nil {
				return 0, err
			}
			if !service {
				continue
			}
		}
		op, err := e.fetch()
		if err != nil {
			return 0, err
		}
		status := uint16(0)
		switch op {
		case 0:
			return 0, nil
		case 1:
			if err := e.assign(); err != nil {
				return 0, err
			}
		case 2:
			target, err := e.fetchU16()
			if err != nil {
				return 0, err
			}
			saved := e.W(COND_FLAG)
			status, err = e.runBlock()
			if err != nil {
				return 0, err
			}
			e.SetW(COND_FLAG, saved)
			e.SetW(MES_PC, target)
		case 3, 4:
			dst, err := e.operand()
			if err != nil {
				return 0, err
			}
			up := op == 4
			if e.W(OPERAND_WORD) != 0 {
				v := e.Mem.Rw(dst)
				if up && v < 0xffff {
					e.Mem.Ww(dst, v+1)
				} else if !up && v > 0 {
					e.Mem.Ww(dst, v-1)
				}
			} else {
				v := e.Mem.Rb(dst)
				if up && v < 0xff {
					e.Mem.Wb(dst, v+1)
				} else if !up && v > 0 {
					e.Mem.Wb(dst, v-1)
				}
			}
		case 'R':
			value, err := e.fetch()
			if err != nil {
				return 0, err
			}
			status = uint16(value) - 0x30
			if status == 0 {
				continue
			}
			if status > 7 {
				return 0, e.Fatal(0x1c)
			}
			return status, nil
		default:
			if e.W(OPCODES_ENABLED) == 0 {
				return 0, nil
			}
			second, err := e.fetch()
			if err != nil {
				return 0, err
			}
			if e.Trace {
				name := e.Mem.Cstr(dsPtr(CUR_MES_NAME))
				fmt.Fprintf(os.Stderr, "[%6d] %s %04x %c%c\n",
					e.W(TICKS), string(name), e.W(MES_PC)-2, rune(op), rune(second))
			}
			status, err = e.dispatch(op, second)
			if err != nil {
				return 0, err
			}
			if status == STATUS_RETURN_ZERO {
				return 0, nil
			}
		}
		if status != 0 {
			if status > 7 {
				return 0, e.Fatal(0x1c)
			}
			return status, nil
		}
	}
}

// interpreterService 是 sub_19640 的指令前服务。返回 false 表示解释器
// 直接回头、不执行指令。
func (e *Engine) interpreterService() (bool, error) {
	wait := uint16(e.B(WAIT_OBJECT))
	if wait != 0 && e.ShiftState()&0x10 != 0 {
		raised, err := e.objRaise(wait)
		if err != nil {
			return false, err
		}
		if raised != 0 {
			return false, nil
		}
		e.SetB(WAIT_FLAG, 0)
		e.SetB(WAIT_OBJECT, 0)
		return false, nil
	}
	if e.W(RIGHT_HELD) != 0 {
		handled := false
		wait := uint16(e.B(WAIT_OBJECT))
		if wait != 0 {
			if e.W(WAIT_MODE) == 0 {
				if wait != e.W(TOP_OBJECT) {
					if _, err := e.objRaise(wait); err != nil {
						return false, err
					}
				} else {
					cursor := e.cursorShow(0)
					if _, err := e.textScrollRequest(5); err != nil {
						return false, err
					}
					e.cursorShow(cursor)
				}
			} else {
				raised, err := e.objRaise(wait)
				if err != nil {
					return false, err
				}
				if raised == 0 {
					e.SetB(WAIT_FLAG, 0)
					e.SetB(WAIT_OBJECT, 0)
					e.SetW(WAIT_MODE, 2)
				}
			}
			handled = true
		}
		if handled {
			for e.W(RIGHT_HELD) != 0 {
				if err := e.Idle(); err != nil {
					return false, err
				}
			}
			e.SetW(RIGHT_PRESSES, 0)
			return false, nil
		}
	}
	if e.B(WAIT_FLAG) != 0 && e.W(TEXT_DONE) != 0 {
		e.SetB(WAIT_FLAG, 0)
		e.SetB(WAIT_OBJECT, 0)
	}
	if _, err := e.mouseService(); err != nil {
		return false, err
	}
	if e.B(WAIT_OBJECT) != 0 {
		if err := e.Idle(); err != nil {
			return false, err
		}
		return false, nil
	}
	if e.W(W_28FC4) != 0 {
		// A 系效果序列需要 EMS，这里永远不活跃。
	}
	return true, nil
}

// dispatch 是双字符操作码处理器（jpt_19849）。
func (e *Engine) dispatch(a, b byte) (uint16, error) {
	switch a {
	case 'J':
		switch b {
		case '0':
			target, err := e.fetchU16()
			if err != nil {
				return 0, err
			}
			e.SetW(MES_PC, target)
			return 0, nil
		case '1':
			saved := e.W(MES_PC)
			target, err := e.fetchU16()
			if err != nil {
				return 0, err
			}
			e.SetW(MES_PC, target)
			status, err := e.runBlock()
			if err != nil {
				return 0, err
			}
			e.SetW(MES_PC, saved+2)
			if status < 2 {
				return 0, e.Fatal(8)
			}
			if status == 2 {
				return 0, nil
			}
			return status, nil
		case '2':
			name, err := e.readName(false)
			if err != nil {
				return 0, err
			}
			status, err := e.callMes(name)
			if err != nil {
				return 0, err
			}
			if status < 3 {
				return 0, e.Fatal(9)
			}
			if status == 3 {
				return 0, nil
			}
			return status, nil
		case '3':
			name, err := e.readName(false)
			if err != nil {
				return 0, err
			}
			e.Mem.WriteBytes(dsPtr(NEXT_MES_NAME), name)
			e.SetB(NEXT_MES_NAME+13, 0)
			return 5, nil
		}
	case 'L':
		switch b {
		case '0':
			return e.opL0()
		case '1':
			return e.opL1()
		case '2':
			return e.opL2()
		case '3':
			return e.opL3()
		case '4':
			status, err := e.opL4()
			if err != nil {
				return 0, err
			}
			if status == 1 {
				return STATUS_RETURN_ZERO, nil
			}
			return status, nil
		case '5':
			return e.opL5()
		}
	case 'T':
		switch b {
		case '0':
			record := e.Mem.D(MES_RECORD)
			e.Mem.Ww(ptrAdd(record, RECORD_COUNT), 0)
			for {
				ptr, err := e.expression()
				if err != nil {
					return 0, err
				}
				if ptr == 0 {
					break
				}
				count := e.Mem.Rw(ptrAdd(record, RECORD_COUNT))
				e.Mem.Strcpy(ptrAdd(record, int32(count)*0x15), ptr)
				e.Mem.Ww(ptrAdd(record, RECORD_COUNT), count+1)
				e.freeExpr(ptr)
			}
			return 0, nil
		case '1':
			index := uint16(0)
			for {
				ptr, err := e.expression()
				if err != nil {
					return 0, err
				}
				if ptr == 0 {
					break
				}
				e.Mem.Strcpy(dsPtr(GLOBAL_SLOTS+index*0x15), ptr)
				index++
				e.freeExpr(ptr)
			}
			return 0, nil
		}
	}
	return e.dispatchService(a, b)
}

// resultHeap 把数据段指针换成“无堆结果”，供 realloc 使用。
func resultHeap(ptr FarPtr) FarPtr {
	if segOf(ptr) == dsSeg {
		return 0
	}
	return ptr
}

// interpStrcmp 是 Borland strcmp 的符号。
func interpStrcmp(a, b []byte) int32 {
	for i := 0; ; i++ {
		var x, y byte
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return int32(x) - int32(y)
		}
		if x == 0 {
			return 0
		}
	}
}

// trimName 去掉引擎资源名的 `%-13.13s` 填充。
func trimName(name []byte) []byte {
	end := len(name)
	for i, b := range name {
		if b == 0 {
			end = i
			break
		}
	}
	out := append([]byte{}, name[:end]...)
	for len(out) > 0 && out[len(out)-1] == ' ' {
		out = out[:len(out)-1]
	}
	return out
}

// _far 在参考实现里只是 far 的别名（标记为 dead_code）。
func _far(seg, off uint16) FarPtr {
	return far(seg, off)
}
