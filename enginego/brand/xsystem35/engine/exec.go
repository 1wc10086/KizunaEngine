// 命令分派：cmd_check.c 的忠实移植。
//
// System3.x 的字节码是“首字节决定命令族，后续字节是操作数或子命令”的
// 变长编码。这里保留上游完全相同的 switch 结构与读取顺序：剧本游标
// 的推进量是存档兼容的一部分，多读或少读一个字节都会让后续命令错位。
package engine

import "kizuna/enginego/core/textcodec"

// breakpointOpcode 对应 debugger.h 的 BREAKPOINT。
// 调试器不在本移植范围内（宿主用 Flutter 侧工具），遇到断点字节时
// 只记录一条日志并继续，行为与未启用调试器的上游一致。
const breakpointOpcode = 0x0f

// execCommand 对应上游 exec_command：执行一条命令。
func (e *Engine) execCommand() {
	c0 := e.slGetc()

	if c0 == breakpointOpcode {
		e.logInfo("breakpoint at %03d:%05x (ignored: no debugger)", e.slGetPage(), e.slGetIndex()-1)
		c0 = e.slGetc()
	}

	if c0 == 0x20 || c0 >= 0x80 {
		e.message(c0)
		return
	}

	switch c0 {
	case 0:
		// 上游注释：消息的垃圾字节，直接忽略。
	case '!', 0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17:
		e.letVar(c0)
	case '#':
		e.getDataTableAdr()
	case '$':
		if e.Sel.InSetting {
			e.selFixElement()
			e.Sel.InSetting = false
		} else {
			e.selAddRetValue(e.slGetaddr())
			e.Sel.InSetting = true
		}
	case '%':
		page := e.getCaliValue()
		if page == 0 {
			e.slRetFar()
		} else {
			e.slCallFar(page)
		}
	case '&':
		_ = e.slJmpFar(e.getCaliValue())
	case '@':
		e.slJmpNear(e.slGetaddr())
	case '<':
		e.loopStart()
	case '>':
		e.slJmpNear(e.slGetaddr())
	case '/':
		e.execSmallCommand()
	case 'A':
		e.hitAnyKey()
		e.msgNextPage(true)
	case 'B':
		switch e.slGetc() {
		case 0:
			e.commandB0()
		case 1:
			e.commandB1()
		case 2:
			e.commandB2()
		case 3:
			e.commandB3()
		case 4:
			e.commandB4()
		case 10:
			e.commandB10()
		case 11:
			e.commandB11()
		case 12:
			e.commandB12()
		case 13:
			e.commandB13()
		case 14:
			e.commandB14()
		case 21:
			e.commandB21()
		case 22:
			e.commandB22()
		case 23:
			e.commandB23()
		case 24:
			e.commandB24()
		case 31:
			e.commandB31()
		case 32:
			e.commandB32()
		case 33:
			e.commandB33()
		case 34:
			e.commandB34()
		default:
			e.undefinedCommand()
		}
	case 'C':
		switch e.slGetc() {
		case 'B':
			e.commandCB()
		case 'C':
			e.commandCC()
		case 'D':
			e.commandCD()
		case 'E':
			e.commandCE()
		case 'F':
			e.commandCF()
		case 'K':
			e.commandCK()
		case 'L':
			e.commandCL()
		case 'M':
			e.commandCM()
		case 'P':
			e.commandCP()
		case 'S':
			e.commandCS()
		case 'T':
			e.commandCT()
		case 'U':
			e.commandCU()
		case 'V':
			e.commandCV()
		case 'X':
			e.commandCX()
		case 'Y':
			e.commandCY()
		case 'Z':
			e.commandCZ()
		default:
			e.undefinedCommand()
		}
	case 'D':
		switch e.slGetc() {
		case 'C':
			e.commandDC()
		case 'I':
			e.commandDI()
		case 'S':
			e.commandDS()
		case 'R':
			e.commandDR()
		case 'F':
			e.commandDF()
		default:
			e.undefinedCommand()
		}
	case 'E':
		switch e.slGetc() {
		case 'S':
			e.commandES()
		case 'C':
			e.commandEC()
		case 'G':
			e.commandEG()
		case 'M':
			e.commandEM()
		case 'N':
			e.commandEN()
		default:
			e.undefinedCommand()
		}
	case 'F':
		e.commandF()
	case 'G':
		switch e.slGetc() {
		case 0:
			e.commandG0()
		case 1:
			e.commandG1()
		case 'S':
			e.commandGS()
		case 'X':
			e.commandGX()
		default:
			e.undefinedCommand()
		}
	case 'H':
		e.commandH()
	case 'I':
		switch e.slGetc() {
		case 'K':
			e.commandIK()
		case 'M':
			e.commandIM()
		case 'C':
			e.commandIC()
		case 'Z':
			e.commandIZ()
		case 'X':
			e.commandIX()
		case 'Y':
			e.commandIY()
		case 'G':
			e.commandIG()
		case 'E':
			e.commandIE()
		default:
			e.undefinedCommand()
		}
	case 'J':
		switch e.slGetc() {
		case 0:
			e.commandJ0()
		case 1:
			e.commandJ1()
		case 2:
			e.commandJ2()
		case 3:
			e.commandJ3()
		case 4:
			e.commandJ4()
		default:
			e.undefinedCommand()
		}
	case 'K':
		switch e.slGetc() {
		case 'I':
			e.commandKI()
		case 'K':
			e.commandKK()
		case 'N':
			e.commandKN()
		case 'P':
			e.commandKP()
		case 'Q':
			e.commandKQ()
		case 'R':
			e.commandKR()
		case 'W':
			e.commandKW()
		default:
			e.undefinedCommand()
		}
	case 'L':
		switch e.slGetc() {
		case 'C':
			e.commandLC(':')
		case 'D':
			e.commandLD()
		case 'P':
			e.commandLP()
		case 'T':
			e.commandLT()
		case 'E':
			e.commandLE(':')
		case 'L':
			e.commandLL()
		case 'H':
			switch e.slGetc() {
			case 'D':
				e.commandLHD()
			case 'G':
				e.commandLHG()
			case 'M':
				e.commandLHM()
			case 'S':
				e.commandLHS()
			case 'W':
				e.commandLHW()
			default:
				e.undefinedCommand()
			}
		case 'X':
			switch e.slGetc() {
			case 'G':
				e.commandLXG(':')
			case 'O':
				e.commandLXO()
			case 'C':
				e.commandLXC()
			case 'L':
				e.commandLXL()
			case 'S':
				e.commandLXS()
			case 'P':
				e.commandLXP()
			case 'R':
				e.commandLXR()
			case 'W':
				e.commandLXW()
			case 'X':
				e.commandLXX()
			default:
				e.undefinedCommand()
			}
		default:
			e.undefinedCommand()
		}
	case 'M':
		switch e.slGetc() {
		case 'A':
			e.commandMA()
		case 'C':
			e.commandMC()
		case 'D':
			e.commandMD()
		case 'E':
			e.commandME()
		case 'F':
			e.commandMF()
		case 'G':
			e.commandMG()
		case 'H':
			e.commandMH()
		case 'I':
			e.commandMI(':')
		case 'J':
			e.commandMJ()
		case 'L':
			e.commandML()
		case 'M':
			e.commandMM()
		case 'N':
			e.commandMN()
		case 'P':
			e.commandMP()
		case 'S':
			e.commandMS(':')
		case 'T':
			e.commandMT(':')
		case 'V':
			e.commandMV()
		case 'Z':
			switch e.slGetc() {
			case 0:
				e.commandMZ0()
			default:
				e.undefinedCommand()
			}
		default:
			e.undefinedCommand()
		}
	case 'N':
		switch e.slGetc() {
		case '+':
			e.commandN_ADD()
		case '-':
			e.commandN_SUB()
		case '*':
			e.commandN_MUL()
		case '/':
			e.commandN_DIV()
		case '>':
			e.commandN_GT()
		case '<':
			e.commandN_LT()
		case '=':
			e.commandN_EQ()
		case '\\':
			e.commandN_NE()
		case '&':
			e.commandN_AND()
		case '|':
			e.commandN_OR()
		case '^':
			e.commandN_XOR()
		case '~':
			e.commandN_NOT()
		case 'B':
			e.commandNB()
		case 'C':
			e.commandNC()
		case 'I':
			e.commandNI()
		case 'P':
			e.commandNP()
		case 'R':
			e.commandNR()
		case 'O':
			e.commandNO()
		case 'T':
			e.commandNT(':')
		case 'D':
			switch e.slGetc() {
			case 'C':
				e.commandNDC()
			case 'D':
				e.commandNDD()
			case 'M':
				e.commandNDM()
			case 'A':
				e.commandNDA()
			case 'H':
				e.commandNDH()
			case '+':
				e.commandND_ADD()
			case '-':
				e.commandND_SUB()
			case '*':
				e.commandND_MUL()
			case '/':
				e.commandND_DIV()
			default:
				e.undefinedCommand()
			}
		default:
			e.undefinedCommand()
		}
	case 'O':
		e.commandO()
	case 'P':
		switch e.slGetc() {
		case 'C':
			e.commandPC()
		case 'D':
			e.commandPD()
		case 'F':
			e.commandPF()
		case 'G':
			e.commandPG()
		case 'N':
			e.commandPN()
		case 'P':
			e.commandPP()
		case 'S':
			e.commandPS()
		case 'W':
			e.commandPW()
		case 'T':
			switch e.slGetc() {
			case 0:
				e.commandPT0()
			case 1:
				e.commandPT1()
			case 2:
				e.commandPT2()
			default:
				e.undefinedCommand()
			}
		default:
			e.undefinedCommand()
		}
	case 'Q':
		switch e.slGetc() {
		case 'C':
			e.commandQC()
		case 'D':
			e.commandQD()
		case 'E':
			e.commandQE(':')
		case 'P':
			e.commandQP()
		default:
			e.undefinedCommand()
		}
	case 'R':
		e.msgNextLine()
	case 'S':
		switch e.slGetc() {
		case 'C':
			e.commandSC()
		case 'G':
			e.commandSG()
		case 'L':
			e.commandSL()
		case 'M':
			e.commandSM()
		case 'O':
			e.commandSO()
		case 'P':
			e.commandSP()
		case 'Q':
			e.commandSQ()
		case 'R':
			e.commandSR()
		case 'S':
			e.commandSS()
		case 'T':
			e.commandST()
		case 'U':
			e.commandSU()
		case 'V':
			e.commandSV()
		case 'W':
			e.commandSW()
		case 'X':
			e.commandSX()
		case 'I':
			e.commandSI()
		default:
			e.undefinedCommand()
		}
	case 'T':
		e.commandT()
	case 'U':
		switch e.slGetc() {
		case 'C':
			e.commandUC()
		case 'D':
			e.commandUD()
		case 'R':
			e.commandUR()
		case 'S':
			e.commandUS()
		case 'G':
			e.commandUG()
		case 'P':
			switch e.slGetc() {
			case 0:
				e.commandUP0()
			case 1:
				e.commandUP1()
			case 2, 3:
				e.commandUP3()
			default:
				e.undefinedCommand()
			}
		default:
			e.undefinedCommand()
		}
	case 'V':
		switch e.slGetc() {
		case 'C':
			e.commandVC()
		case 'P':
			e.commandVP()
		case 'S':
			e.commandVS()
		case 'G':
			e.commandVG()
		case 'H':
			e.commandVH()
		case 'F':
			e.commandVF()
		case 'V':
			e.commandVV()
		case 'R':
			e.commandVR()
		case 'W':
			e.commandVW()
		case 'E':
			e.commandVE()
		case 'Z':
			e.commandVZ()
		case 'X':
			e.commandVX()
		case 'T':
			e.commandVT()
		case 'B':
			e.commandVB()
		case 'I':
			switch e.slGetc() {
			case 'C':
				e.commandVIC()
			case 'P':
				e.commandVIP()
			default:
				e.undefinedCommand()
			}
		case 'A':
			e.commandVA()
		case 'J':
			e.commandVJ()
		default:
			e.undefinedCommand()
		}
	case 'W':
		switch e.slGetc() {
		case 'W':
			e.commandWW()
		case 'V':
			e.commandWV()
		case 'X':
			e.commandWX()
		case 'Z':
			e.commandWZ()
		default:
			e.undefinedCommand()
		}
	case 'X':
		num := e.getCaliValue()
		e.sysAddMsg(e.svarGet(num))
	case 'Y':
		e.commandY()
	case 'Z':
		switch e.slGetc() {
		case 'C':
			e.commandZC()
		case 'M':
			e.commandZM()
		case 'S':
			e.commandZS()
		case 'B':
			e.commandZB()
		case 'H':
			e.commandZH()
		case 'W':
			e.commandZW()
		case 'L':
			e.commandZL()
		case 'E':
			e.commandZE()
		case 'F':
			e.commandZF()
		case 'D':
			e.commandZD()
		case 'T':
			switch e.slGetc() {
			case 0:
				e.commandZT0()
			case 1:
				e.commandZT1()
			case 2:
				e.commandZT2()
			case 3:
				e.commandZT3()
			case 4:
				e.commandZT4()
			case 5:
				e.commandZT5()
			case 10:
				e.commandZT10()
			case 11:
				e.commandZT11()
			case 20:
				e.commandZT20()
			case 21:
				e.commandZT21()
			default:
				e.undefinedCommand()
			}
		case 'U':
			e.commandZU()
		case 'Z':
			switch e.slGetc() {
			case 0:
				e.commandZZ0()
			case 1:
				e.commandZZ1()
			case 2:
				e.commandZZ2()
			case 3:
				e.commandZZ3()
			case 4:
				e.commandZZ4()
			case 5:
				e.commandZZ5()
			case 7:
				e.commandZZ7()
			case 8:
				e.commandZZ8()
			case 9:
				e.commandZZ9()
			case 10:
				e.commandZZ10()
			case 13:
				e.commandZZ13()
			case 14:
				e.commandZZ14()
			default:
				e.undefinedCommand()
			}
		case 'G':
			e.commandZG()
		case 'I':
			e.commandZI()
		case 'A':
			e.commandZA()
		case 'K':
			e.commandZK()
		case 'R':
			e.commandZR()
		default:
			e.undefinedCommand()
		}
	case '\\':
		index := e.slGetaddr()
		if index == 0 {
			e.slRetNear()
		} else {
			e.slCallNear(index)
		}
	case ']':
		e.selSelect()
	case '{':
		cond := e.getCaliValue()
		index := e.slGetaddr()
		if cond == 0 {
			e.slJmpNear(index)
		}
	case '~':
		page := e.slGetw()
		switch page {
		case 0x0000:
			e.FncReturnValue = e.getCaliValue()
			e.slRetFar()
		case 0xffff:
			if v := e.getCaliVariable(); v != nil {
				*v = VMVar(e.FncReturnValue)
			}
		default:
			e.slCallFar2(page-1, e.slGetaddr())
		}
	default:
		e.undefinedCommand()
	}
}

// execSmallCommand 对应 cmd_check.c 的 '/' 分支（小写命令族）。
func (e *Engine) execSmallCommand() {
	switch e.slGetc() {
	case 0x00:
		e.commandTOC()
	case 0x01:
		e.commandTOS()
	case 0x02:
		e.commandTPC()
	case 0x03:
		e.commandTPS()
	case 0x04:
		e.commandTOP()
	case 0x05:
		e.commandTPP()
	case 0x06:
		e.commandsINC()
	case 0x07:
		e.commandsDEC()
	case 0x08:
		e.commandTAA()
	case 0x09:
		e.commandTAB()
	case 0x0a:
		e.commands2F0A()
	case 0x0b:
		e.commands2F0B()
	case 0x0c:
		e.commands2F0C()
	case 0x0d:
		e.commands2F0D()
	case 0x0e:
		e.commands2F0E()
	case 0x0f:
		e.commands2F0F()
	case 0x10:
		e.commands2F10()
	case 0x11:
		e.commands2F11()
	case 0x12:
		e.commands2F12()
	case 0x13:
		e.commands2F13()
	case 0x14:
		e.commands2F14()
	case 0x15:
		e.commands2F15()
	case 0x16:
		e.commands2F16()
	case 0x17:
		e.commands2F17()
	case 0x18:
		e.commands2F18()
	case 0x19:
		e.commands2F19()
	case 0x1a:
		e.commands2F1A()
	case 0x1b:
		e.commands2F1B()
	case 0x1c:
		e.commands2F1C()
	case 0x1d:
		e.commands2F1D()
	case 0x1e:
		e.commands2F1E()
	case 0x1f:
		e.commands2F1F()
	case 0x20:
		e.commands2F20()
	case 0x21:
		e.commands2F21()
	case 0x22:
		e.commandHH()
	case 0x23:
		e.commandLC(0)
	case 0x24:
		e.commandLE(0)
	case 0x25:
		e.commandLXG(0)
	case 0x26:
		e.commandMI(0)
	case 0x27:
		e.commandMS(0)
	case 0x28:
		e.commandMT(0)
	case 0x29:
		e.commandNT(0)
	case 0x2a:
		e.commandQE(0)
	case 0x2b:
		e.commandUP()
	case 0x2c:
		e.commandF()
	case 0x2d:
		e.commands2F2D()
	case 0x2e:
		e.commands2F2E()
	case 0x2f:
		e.commands2F2F()
	case 0x30:
		e.commands2F30()
	case 0x31:
		e.commands2F31()
	case 0x32:
		e.commands2F32()
	case 0x33:
		e.commands2F33()
	case 0x34:
		e.commands2F34()
	case 0x35:
		e.commands2F35()
	case 0x36:
		e.commands2F36()
	case 0x37:
		e.commands2F37()
	case 0x38:
		e.commands2F38()
	case 0x39:
		e.commands2F39()
	case 0x3a:
		e.commands2F3A()
	case 0x3b:
		e.commands2F3B()
	case 0x3c:
		e.commands2F3C()
	case 0x3d:
		e.commands2F3D()
	case 0x3e:
		e.commands2F3E()
	case 0x3f:
		e.commands2F3F()
	case 0x40:
		e.commands2F40()
	case 0x41:
		e.commands2F41()
	case 0x42:
		e.commands2F42()
	case 0x43:
		e.commands2F43()
	case 0x44:
		e.commandMHH()
	case 0x45:
		e.commands2F45()
	case 0x46:
		e.commands2F46()
	case 0x47:
		e.commands2F47()
	case 0x48:
		e.commands2F48()
	case 0x49:
		e.commands2F49()
	case 0x4a:
		e.commands2F4A()
	case 0x4b:
		e.commands2F4B()
	case 0x4c:
		e.commands2F4C()
	case 0x4d:
		e.commandLXWT()
	case 0x4e:
		e.commandLXWS()
	case 0x4f:
		e.commandLXWE()
	case 0x50:
		e.commandLXWH()
	case 0x51:
		e.commandLXWHH()
	case 0x52:
		e.commands2F52()
	case 0x53:
		e.commands2F53()
	case 0x54:
		e.commands2F54()
	case 0x55:
		e.commands2F55()
	case 0x56:
		e.commandLXF()
	case 0x57:
		e.commands2F57()
	case 0x58:
		e.commands2F58()
	case 0x59:
		e.commands2F59()
	case 0x5a:
		e.commands2F5A()
	case 0x5b:
		e.commands2F5B()
	case 0x5c:
		e.commands2F5C()
	case 0x5d:
		e.commands2F5D()
	case 0x5e:
		e.commands2F5E()
	case 0x5f:
		e.commands2F5F()
	case 0x60:
		e.commands2F60()
	case 0x61:
		e.commands2F61()
	case 0x62:
		e.commands2F62()
	case 0x63:
		e.commands2F63()
	case 0x64:
		e.commands2F64()
	case 0x65:
		e.commands2F65()
	case 0x66:
		e.commands2F66()
	case 0x67:
		e.commands2F67()
	case 0x68:
		e.commands2F68()
	case 0x69:
		e.commands2F69()
	case 0x6a:
		e.commands2F6A()
	case 0x6b:
		e.commands2F6B()
	case 0x6c:
		e.commands2F6C()
	case 0x6d:
		e.commands2F6D()
	case 0x6e:
		e.commands2F6E()
	case 0x6f:
		e.commands2F6F()
	case 0x70:
		e.commands2F70()
	case 0x71:
		e.commands2F71()
	case 0x72:
		e.commands2F72()
	case 0x73:
		e.commands2F73()
	case 0x74:
		e.commands2F74()
	case 0x75:
		e.commands2F75()
	case 0x76:
		e.commands2F76()
	case 0x77:
		e.commands2F77()
	case 0x78:
		e.commands2F78()
	case 0x79:
		e.commands2F79()
	case 0x7A:
		e.commands2F7A()
	case 0x7B:
		e.commands2F7B()
	case 0x7C:
		e.commands2F7C()
	case 0x7D:
		e.commands2F7D()
	case 0x7E:
		e.commands2F7E()
	case 0x7F:
		e.commands2F7F()
	case 0x80:
		e.commands2F80()
	case 0x81:
		e.commands2F81()
	case 0x82:
		e.commands2F82()
	case 0x83:
		e.commands2F83()
	case 0x84:
		e.commands2F84()
	case 0x85:
		e.commands2F85()
	case 0x86:
		e.commands2F86()
	case 0x87:
		e.commands2F87()
	case 0x88:
		e.commands2F88()
	case 0x89:
		e.commands2F89()
	case 0x8A:
		e.commands2F8A()
	case 0x8B:
		e.commands2F8B()
	case 0x8C:
		e.commands2F8C()
	default:
		e.undefinedCommand()
	}
}

// message 对应 cmd_check.c 的 static message：读取一段 SJIS 文本。
//
// 编码规则与上游一致：0x20 与 >=0x80 的字节属于文本；SJIS 双字节字符
// 按首字节判断要再吞一个字节。
func (e *Engine) message(c0 byte) {
	buf := make([]byte, 0, 128)
	for c0 == 0x20 || c0 >= 0x80 {
		if e.Encoding == GBK {
			buf = append(buf, c0)
			// GBK 的后续字节可小于 0x80，必须在查找下一个命令前消费。
			if textcodec.IsGBKLead(c0) && textcodec.IsGBKTrail(byte(e.slGetcAt(e.Index))) {
				buf = append(buf, e.slGetc())
			}
		} else if e.Encoding == UTF8 || c0 == 0x20 {
			buf = append(buf, c0)
		} else if c0 >= 0xe0 {
			buf = append(buf, c0, e.slGetc())
		} else if c0 >= 0xa0 {
			buf = append(buf, c0)
		} else {
			buf = append(buf, c0, e.slGetc())
		}
		c0 = e.slGetc()
	}
	e.slUngetc()
	if len(buf) > 0 {
		e.sysAddMsg(string(buf))
	}
}

// letVar 对应 cmd_check.c 的 static letVar：变量赋值/复合赋值。
//
// 注意饱和语义：+= 与 *= 溢出时钉在 0xffff，-= 不会低于 0。这些是原版
// System3.x 的行为，脚本依赖它。
func (e *Engine) letVar(typ byte) {
	varno := e.getVariable()
	if varno == nil {
		e.logWarning("letVar: varno is NULL")
		return
	}
	val := e.getCaliValue()
	switch typ {
	case '!':
		*varno = VMVar(val)
	case 0x10: // +=
		result := uint32(*varno) + uint32(val)
		if result > 0xffff {
			*varno = 0xffff
		} else {
			*varno = VMVar(result)
		}
	case 0x11: // -=
		if *varno < VMVar(val) {
			*varno = 0
		} else {
			*varno -= VMVar(val)
		}
	case 0x12: // *=
		result := uint32(*varno) * uint32(val)
		if result > 0xffff {
			*varno = 0xffff
		} else {
			*varno = VMVar(result)
		}
	case 0x13: // /=
		if val == 0 {
			*varno = 0
		} else {
			*varno /= VMVar(val)
		}
	case 0x14: // %=
		if val == 0 {
			*varno = 0
		} else {
			*varno %= VMVar(val)
		}
	case 0x15: // &=
		*varno &= VMVar(val)
	case 0x16: // |=
		*varno |= VMVar(val)
	case 0x17: // ^=
		*varno ^= VMVar(val)
	}
}

// getDataTableAdr 对应 static getDataTableAdr（# 命令）。
func (e *Engine) getDataTableAdr() {
	index := e.slGetaddr()
	offset := e.getCaliValue()
	if offset != 0 {
		index = e.slGetdAt(index + 4*(offset-1))
	}
	addr := e.slSetDataTable(e.slGetPage(), index)
	if addr == nil {
		e.logWarning("data table address set failed")
	}
	e.DataTableAddr = addr
}

// loopStart 对应 static loopStart（< 命令）。
func (e *Engine) loopStart() {
	p1 := e.slGetc()
	if p1 == 0 {
		e.slGetc()
		e.slGetc()
	} else if p1 != 1 {
		e.undefinedCommand()
	}
	exitadr := e.slGetaddr()
	v := e.getCaliVariable()
	limit := e.getCaliValue()
	direction := e.getCaliValue()
	step := e.getCaliValue()
	value := int(*v)
	if direction == 0 { // dec
		if p1 == 1 {
			value -= step
		}
		if value < limit {
			if p1 == 0 {
				value -= step
			}
			e.slJmpNear(exitadr)
			if value < 0 {
				*v = 0
			} else {
				*v = VMVar(value)
			}
			return
		}
	} else if direction == 1 { // inc
		if p1 == 1 {
			value += step
		}
		if value > limit {
			e.slJmpNear(exitadr)
			*v = VMVar(value)
			return
		}
	} else {
		e.undefinedCommand()
	}
	*v = VMVar(value)
}

// undefinedCommand 对应 static undeferr。
func (e *Engine) undefinedCommand() {
	e.fatal("Undefined Command:@ %03d,%05x", e.slGetPage(), e.slGetIndex())
}

// commandsINC/DEC 对应 cmd_check.c 的 static commandsINC/DEC。
func (e *Engine) commandsINC() {
	v := e.getCaliVariable()
	if v != nil && *v < 65535 {
		*v = *v + 1
	}
}

func (e *Engine) commandsDEC() {
	v := e.getCaliVariable()
	if v != nil && *v > 0 {
		*v = *v - 1
	}
}
