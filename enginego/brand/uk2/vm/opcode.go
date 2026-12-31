package vm

// SingleOpcode is a one-byte UK2 instruction opcode.
type SingleOpcode uint8

const (
	SingleOpcodeEnd SingleOpcode = iota
	SingleOpcodeAssign
	SingleOpcodeBlockCall
	SingleOpcodeDecrement
	SingleOpcodeIncrement
	SingleOpcodeReturn
)

// SingleOpcodeFromByte decodes a one-byte opcode, if any.
func SingleOpcodeFromByte(b byte) (SingleOpcode, bool) {
	switch b {
	case 0x00:
		return SingleOpcodeEnd, true
	case 0x01:
		return SingleOpcodeAssign, true
	case 0x02:
		return SingleOpcodeBlockCall, true
	case 0x03:
		return SingleOpcodeDecrement, true
	case 0x04:
		return SingleOpcodeIncrement, true
	case 'R':
		return SingleOpcodeReturn, true
	default:
		return 0, false
	}
}

// TwoOpcode is a two-character UK2 command opcode recovered from word_1A60A
// and jpt_19849.
type TwoOpcode uint8

const (
	TwoOpcodeA0 TwoOpcode = iota
	TwoOpcodeD0
	TwoOpcodeF0
	TwoOpcodeI0
	TwoOpcodeJ0
	TwoOpcodeL0
	TwoOpcodeM0
	TwoOpcodeT0
	TwoOpcodeU0
	TwoOpcodeA1
	TwoOpcodeD1
	TwoOpcodeF1
	TwoOpcodeI1
	TwoOpcodeJ1
	TwoOpcodeL1
	TwoOpcodeM1
	TwoOpcodeT1
	TwoOpcodeU1
	TwoOpcodeW1
	TwoOpcodeA2
	TwoOpcodeI2
	TwoOpcodeJ2
	TwoOpcodeL2
	TwoOpcodeM2
	TwoOpcodeU2
	TwoOpcodeW2
	TwoOpcodeA3
	TwoOpcodeI3
	TwoOpcodeJ3
	TwoOpcodeL3
	TwoOpcodeM3
	TwoOpcodeU3
	TwoOpcodeW3
	TwoOpcodeA4
	TwoOpcodeF4
	TwoOpcodeI4
	TwoOpcodeL4
	TwoOpcodeM4
	TwoOpcodeW4
	TwoOpcodeA5
	TwoOpcodeF5
	TwoOpcodeI5
	TwoOpcodeL5
	TwoOpcodeM5
	TwoOpcodeU5
	TwoOpcodeW5
	TwoOpcodeA6
	TwoOpcodeF6
	TwoOpcodeU6
	TwoOpcodeW6
	TwoOpcodeF7
	TwoOpcodeU7
	TwoOpcodeW7
	TwoOpcodeF8
	TwoOpcodeU8
	TwoOpcodeW8
	TwoOpcodeF9
	TwoOpcodeU9
	TwoOpcodeW9
	TwoOpcodeFA
	TwoOpcodeWA
	TwoOpcodeFB
	TwoOpcodeUB
	TwoOpcodeWB
	TwoOpcodeFC
	TwoOpcodeWC
	TwoOpcodeFD
	TwoOpcodeUD
	TwoOpcodeWD
	TwoOpcodeFE
	TwoOpcodeUE
	TwoOpcodeWE
	TwoOpcodeWF
	TwoOpcodeFG
	TwoOpcodeWG
	TwoOpcodeFH
	TwoOpcodeUH
	TwoOpcodeWH
	TwoOpcodeFI
	TwoOpcodeUI
	TwoOpcodeWI
	TwoOpcodeFJ
	TwoOpcodeUJ
	TwoOpcodeWJ
	TwoOpcodeFK
	TwoOpcodeUK
	TwoOpcodeWK
	TwoOpcodeWL
)

// TwoOpcodeAll lists every defined opcode in the reference order.
var TwoOpcodeAll = [int(TwoOpcodeWL) + 1]TwoOpcode{
	TwoOpcodeA0,
	TwoOpcodeD0,
	TwoOpcodeF0,
	TwoOpcodeI0,
	TwoOpcodeJ0,
	TwoOpcodeL0,
	TwoOpcodeM0,
	TwoOpcodeT0,
	TwoOpcodeU0,
	TwoOpcodeA1,
	TwoOpcodeD1,
	TwoOpcodeF1,
	TwoOpcodeI1,
	TwoOpcodeJ1,
	TwoOpcodeL1,
	TwoOpcodeM1,
	TwoOpcodeT1,
	TwoOpcodeU1,
	TwoOpcodeW1,
	TwoOpcodeA2,
	TwoOpcodeI2,
	TwoOpcodeJ2,
	TwoOpcodeL2,
	TwoOpcodeM2,
	TwoOpcodeU2,
	TwoOpcodeW2,
	TwoOpcodeA3,
	TwoOpcodeI3,
	TwoOpcodeJ3,
	TwoOpcodeL3,
	TwoOpcodeM3,
	TwoOpcodeU3,
	TwoOpcodeW3,
	TwoOpcodeA4,
	TwoOpcodeF4,
	TwoOpcodeI4,
	TwoOpcodeL4,
	TwoOpcodeM4,
	TwoOpcodeW4,
	TwoOpcodeA5,
	TwoOpcodeF5,
	TwoOpcodeI5,
	TwoOpcodeL5,
	TwoOpcodeM5,
	TwoOpcodeU5,
	TwoOpcodeW5,
	TwoOpcodeA6,
	TwoOpcodeF6,
	TwoOpcodeU6,
	TwoOpcodeW6,
	TwoOpcodeF7,
	TwoOpcodeU7,
	TwoOpcodeW7,
	TwoOpcodeF8,
	TwoOpcodeU8,
	TwoOpcodeW8,
	TwoOpcodeF9,
	TwoOpcodeU9,
	TwoOpcodeW9,
	TwoOpcodeFA,
	TwoOpcodeWA,
	TwoOpcodeFB,
	TwoOpcodeUB,
	TwoOpcodeWB,
	TwoOpcodeFC,
	TwoOpcodeWC,
	TwoOpcodeFD,
	TwoOpcodeUD,
	TwoOpcodeWD,
	TwoOpcodeFE,
	TwoOpcodeUE,
	TwoOpcodeWE,
	TwoOpcodeWF,
	TwoOpcodeFG,
	TwoOpcodeWG,
	TwoOpcodeFH,
	TwoOpcodeUH,
	TwoOpcodeWH,
	TwoOpcodeFI,
	TwoOpcodeUI,
	TwoOpcodeWI,
	TwoOpcodeFJ,
	TwoOpcodeUJ,
	TwoOpcodeWJ,
	TwoOpcodeFK,
	TwoOpcodeUK,
	TwoOpcodeWK,
	TwoOpcodeWL,
}

type twoOpcodeInfo struct {
	bytes     [2]byte
	handler   uint32
	signature string
}

func newTwoOpcodeInfo(pair string, handler uint32, signature string) twoOpcodeInfo {
	return twoOpcodeInfo{
		bytes:     [2]byte{pair[0], pair[1]},
		handler:   handler,
		signature: signature,
	}
}

var twoOpcodeInfos = [int(TwoOpcodeWL) + 1]twoOpcodeInfo{
	newTwoOpcodeInfo("A0", 0x1A4BB, "D"),
	newTwoOpcodeInfo("D0", 0x19C4E, "E X<=30"),
	newTwoOpcodeInfo("F0", 0x1A0DF, "D"),
	newTwoOpcodeInfo("I0", 0x1A561, "D X<=8"),
	newTwoOpcodeInfo("J0", 0x1984E, "O16"),
	newTwoOpcodeInfo("L0", 0x198ED, "C O16"),
	newTwoOpcodeInfo("M0", 0x1A470, "D"),
	newTwoOpcodeInfo("T0", 0x1A049, "X*"),
	newTwoOpcodeInfo("U0", 0x19D04, "E"),
	newTwoOpcodeInfo("A1", 0x1A4D3, ""),
	newTwoOpcodeInfo("D1", 0x19C53, "E E"),
	newTwoOpcodeInfo("F1", 0x1A0F7, "E D"),
	newTwoOpcodeInfo("I1", 0x1A594, ""),
	newTwoOpcodeInfo("J1", 0x19866, "O16"),
	newTwoOpcodeInfo("L1", 0x198F4, "C O16"),
	newTwoOpcodeInfo("M1", 0x1A484, "X<=1"),
	newTwoOpcodeInfo("T1", 0x1A0A3, "X*"),
	newTwoOpcodeInfo("U1", 0x19D14, "X<=2"),
	newTwoOpcodeInfo("W1", 0x19927, "X<=7"),
	newTwoOpcodeInfo("A2", 0x1A4DB, "D D D D D D"),
	newTwoOpcodeInfo("I2", 0x1A59B, ""),
	newTwoOpcodeInfo("J2", 0x198A8, "D"),
	newTwoOpcodeInfo("L2", 0x198FB, "O16"),
	newTwoOpcodeInfo("M2", 0x1A49D, ""),
	newTwoOpcodeInfo("U2", 0x19D30, "E X<=30"),
	newTwoOpcodeInfo("W2", 0x19955, ""),
	newTwoOpcodeInfo("A3", 0x1A506, "X<=20"),
	newTwoOpcodeInfo("I3", 0x1A5A5, "D X<=1"),
	newTwoOpcodeInfo("J3", 0x198DD, "D"),
	newTwoOpcodeInfo("L3", 0x19902, "D E E E O16"),
	newTwoOpcodeInfo("M3", 0x1A5F0, ""),
	newTwoOpcodeInfo("U3", 0x19D40, "X<=2 D"),
	newTwoOpcodeInfo("W3", 0x19962, "E"),
	newTwoOpcodeInfo("A4", 0x1A523, "X<=20"),
	newTwoOpcodeInfo("F4", 0x1A119, "D D D E D D"),
	newTwoOpcodeInfo("I4", 0x1A5C9, ""),
	newTwoOpcodeInfo("L4", 0x19909, "C O16"),
	newTwoOpcodeInfo("M4", 0x1A4A5, ""),
	newTwoOpcodeInfo("W4", 0x1997F, "X<=2"),
	newTwoOpcodeInfo("A5", 0x1A544, "D"),
	newTwoOpcodeInfo("F5", 0x1A182, "E"),
	newTwoOpcodeInfo("I5", 0x1A5D0, "D"),
	newTwoOpcodeInfo("L5", 0x1991D, "C O16"),
	newTwoOpcodeInfo("M5", 0x1A4AD, "X<=2"),
	newTwoOpcodeInfo("U5", 0x19DA2, "D E"),
	newTwoOpcodeInfo("W5", 0x199BE, "D E"),
	newTwoOpcodeInfo("A6", 0x1A559, ""),
	newTwoOpcodeInfo("F6", 0x1A1A4, "D"),
	newTwoOpcodeInfo("U6", 0x19DDB, "E E"),
	newTwoOpcodeInfo("W6", 0x199E1, "E D E"),
	newTwoOpcodeInfo("F7", 0x1A1B9, "D"),
	newTwoOpcodeInfo("U7", 0x19E25, "E"),
	newTwoOpcodeInfo("W7", 0x19A17, "E"),
	newTwoOpcodeInfo("F8", 0x1A1CE, "E"),
	newTwoOpcodeInfo("U8", 0x19E5F, "X<=2"),
	newTwoOpcodeInfo("W8", 0x19A29, "D E E E X<=20"),
	newTwoOpcodeInfo("F9", 0x1A1F6, "X<=3"),
	newTwoOpcodeInfo("U9", 0x19E8D, "D"),
	newTwoOpcodeInfo("W9", 0x19A31, "E"),
	newTwoOpcodeInfo("FA", 0x1A244, "X<=5"),
	newTwoOpcodeInfo("WA", 0x19A7A, "E"),
	newTwoOpcodeInfo("FB", 0x1A25F, "X<=5"),
	newTwoOpcodeInfo("UB", 0x19EA4, "D D"),
	newTwoOpcodeInfo("WB", 0x19A94, "X<=2"),
	newTwoOpcodeInfo("FC", 0x1A2A2, "X<=2"),
	newTwoOpcodeInfo("WC", 0x19A55, "E"),
	newTwoOpcodeInfo("FD", 0x1A2A2, "X<=2"),
	newTwoOpcodeInfo("UD", 0x19F1B, "E D"),
	newTwoOpcodeInfo("WD", 0x19ACF, "E"),
	newTwoOpcodeInfo("FE", 0x1A330, "D"),
	newTwoOpcodeInfo("UE", 0x19F4E, "E RESOURCE_LIST"),
	newTwoOpcodeInfo("WE", 0x19B12, "E"),
	newTwoOpcodeInfo("WF", 0x19B22, "E"),
	newTwoOpcodeInfo("FG", 0x1A384, "D"),
	newTwoOpcodeInfo("WG", 0x19B3F, ""),
	newTwoOpcodeInfo("FH", 0x1A3A5, "X<=2 D D D D D"),
	newTwoOpcodeInfo("UH", 0x19FAA, "E"),
	newTwoOpcodeInfo("WH", 0x19B66, "X<=5"),
	newTwoOpcodeInfo("FI", 0x1A40F, "D"),
	newTwoOpcodeInfo("UI", 0x19FD3, "X<=6"),
	newTwoOpcodeInfo("WI", 0x19BB7, "E"),
	newTwoOpcodeInfo("FJ", 0x1A424, "X<=3"),
	newTwoOpcodeInfo("UJ", 0x19FFB, "E D"),
	newTwoOpcodeInfo("WJ", 0x19BCF, "D E D"),
	newTwoOpcodeInfo("FK", 0x1A458, ""),
	newTwoOpcodeInfo("UK", 0x1A034, "E"),
	newTwoOpcodeInfo("WK", 0x19BFF, "X<=6"),
	newTwoOpcodeInfo("WL", 0x19C22, "X<=4"),
}

// TwoOpcodeFromPair decodes the two ASCII bytes of a command opcode.
func TwoOpcodeFromPair(first, second byte) (TwoOpcode, bool) {
	for _, opcode := range TwoOpcodeAll {
		info := twoOpcodeInfos[opcode]
		if info.bytes[0] == first && info.bytes[1] == second {
			return opcode, true
		}
	}
	return 0, false
}

// Bytes returns the two ASCII bytes of the opcode.
func (o TwoOpcode) Bytes() [2]byte {
	return twoOpcodeInfos[o].bytes
}

// ReferenceHandler is the IDA offset of the handler in the Sorcer Kingdom
// reference UK2.EXE.
func (o TwoOpcode) ReferenceHandler() uint32 {
	return twoOpcodeInfos[o].handler
}

// Signature is the compact encoding signature used by the decoder.
// D = direct operand, E = expression, X = null-terminated expression list,
// C = condition, and O16 = raw little-endian file offset.
func (o TwoOpcode) Signature() string {
	return twoOpcodeInfos[o].signature
}

// String implements fmt.Stringer like Rust's Display.
func (o TwoOpcode) String() string {
	bytes := o.Bytes()
	return string(bytes[:])
}
