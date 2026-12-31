package vm

import "fmt"

func errReadOutOfBounds(pc uint32, length int) error {
	return fmt.Errorf("read out of bounds at pc=0x%08X (script length %d)", pc, length)
}

func errDivideByZero() error { return fmt.Errorf("division by zero") }

func errUnsupportedInternalOpcode(opcode uint16) error {
	return fmt.Errorf("unsupported internal opcode %d", opcode)
}

func errStackOverflow(pc uint32, limit int) error {
	return fmt.Errorf("stack overflow at pc=0x%08X (limit %d)", pc, limit)
}

func errStackUnderflow(pc uint32) error {
	return fmt.Errorf("stack underflow at pc=0x%08X", pc)
}

func errArgumentStackUnderflow(pc uint32) error {
	return fmt.Errorf("argument stack underflow at pc=0x%08X", pc)
}

func errNegativeCount(pc uint32, count int32) error {
	return fmt.Errorf("negative argument count %d at pc=0x%08X", count, pc)
}
