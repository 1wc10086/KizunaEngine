// DT00 native functions 0x1000A0A0..0x1000F840 of Tomoyo After's dt00.dll,
// ported from siglus_rs (MPL-2.0) crates/reallive/src/dt00/code/f0a0a0.rs.
//
// The Rust source is a structured translation of the decompilation: each
// function is a `bb` state machine over a flat, byte-addressed memory image.
// The port keeps that shape -- wrapping integer arithmetic, the same signed
// and unsigned widths and the same basic-block numbering -- so every Go
// function can be compared with the Rust original line by line.
//
// Functions of other dt00 code files are reached through the native registry
// (DTInvoke) so this file builds while those files are still being ported;
// functions of this file call each other directly.
package vm

// dt0a0a0WrappingAbs is Rust's wrapping_abs for the signed types used by the
// decompilation: the most negative value has no positive counterpart and
// stays itself.
func dt0a0a0WrappingAbs[T ~int32 | ~int64](x T) T {
	if x < 0 {
		return -x
	}
	return x
}

// dt0a0a0BoolInt is Rust's `bool as integer` cast: false is 0, true is 1.
func dt0a0a0BoolInt[T ~int8 | ~uint8 | ~int16 | ~uint16 | ~int32 | ~uint32 | ~int64 | ~uint64](b bool) T {
	if b {
		return 1
	}
	return 0
}

// `sub_1000A0A0` (407 bytes).
func (d *DTRuntime) DT0A0A0_f_1000a0a0(this uint32, a2 int32, a3 int32, a4 int32) int32 {
	var fp uint32 = d.DTEnter(80)
	var r int32 = d.DT0A0A0_f_1000a0a0_body(fp, this, a2, a3, a4)
	d.DTLeave(80)
	return r
}

func (d *DTRuntime) DT0A0A0_f_1000a0a0_body(fp uint32, this uint32, a2 int32, a3 int32, a4 int32) int32 {
	var v5 int32 = 0
	var v6 int32 = 0
	var v7 int32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v5 = int32(d.DTRead32(uint32((int32(d.DTRead32(d.DTRead32(this))) + 28))))
				d.DTInvoke(0x100079b0, DTContext{This: this, A2: 0, A3: a2, A4: 0, A5: int32((fp + 32))})
				d.DTInvoke(0x100079b0, DTContext{This: this, A2: 1, A3: a3, A4: 0, A5: int32((fp + 56))})
				d.DTInvoke(0x10007b30, DTContext{This: uint32(int32((fp + 32))), A2: int32((fp + 56)), A3: int32((fp + 0))})
				d.DTInvoke(0x10007e50, DTContext{This: this, A2: 0, A3: a2, A4: int32((fp + 32)), A5: int32((fp + 56)), A6: int32((fp + 0))})
				d.DTInvoke(0x10008dc0, DTContext{This: this, A2: 0, A3: a2, A4: int32((fp + 32)), A5: int32((fp + 56)), A6: int32((fp + 0))})
				var t1 int32 = a4
				switch t1 {
				case 67:
					bb = 2
				case 71:
					bb = 3
				case 72:
					bb = 4
				case 74:
					bb = 5
				default:
					bb = 6
				}
			}
		case 1:
			{
				d.DTInvoke(0x10007d50, DTContext{This: uint32(int32((fp + 32))), A2: int32((fp + 56)), A3: int32((fp + 0)), A4: int32((fp + 16))})
				d.DTInvoke(0x10007df0, DTContext{This: (fp + 16)})
				d.DTWrite32(uint32(((v5 + (4 * int32(d.DTRead32(uint32((v5 + 2072)))))) + 1572)), uint32((a3 + 5)))
				d.DTWrite32(uint32(((v5 + (4 * int32(d.DTRead32(uint32((v5 + 2072)))))) + 1672)), 1)
				d.DTWrite32(uint32(((v5 + (4 * int32(d.DTRead32(uint32((v5 + 2072)))))) + 1772)), 5)
				d.DTWrite32(uint32(((v5 + (4 * int32(d.DTRead32(uint32((v5 + 2072)))))) + 1872)), uint32(int32(d.DTRead32(((fp + 16) + 8)))))
				{
					var a0 uint32 = uint32(((v5 + (4 * func() int32 {
						var t2 int32 = int32(d.DTRead32(uint32((v5 + 2072))))
						d.DTWrite32(uint32((v5 + 2072)), uint32((t2 + 1)))
						return t2
					}())) + 1972))
					var a1 uint32 = 0
					d.DTWrite32(a0, a1)
				}
				return 0
			}
		case 2:
			{
				v6 = DTCdivI32((30 * int32(d.DTRead32((fp + 44)))), 100)
				bb = 7
			}
		case 3:
			{
				v7 = (5 * int32(d.DTRead32((fp + 44))))
				bb = 9
			}
		case 4:
			{
				v6 = DTCdivI32((50 * int32(d.DTRead32((fp + 44)))), 100)
				bb = 7
			}
		case 5:
			{
				v7 = (7 * int32(d.DTRead32((fp + 44))))
				bb = 9
			}
		case 6:
			{
				bb = 1
			}
		case 7:
			{
				d.DTWrite32((fp + 44), uint32(v6))
				bb = 1
			}
		case 8:
			{
				bb = 3
			}
		case 9:
			{
				v6 = DTCdivI32((10 * v7), 100)
				bb = 7
			}
		case 10:
			{
				bb = 4
			}
		case 11:
			{
				bb = 5
			}
		case 12:
			{
				bb = 6
			}
		case 13:
			{
				bb = 1
			}
		case 14:
			{
				return 0
			}
		default:
			{
				panic("unreachable")
			}
		}
	}
}

// `sub_1000A260` (351 bytes).
func (d *DTRuntime) DT0A0A0_f_1000a260(this uint32, a2 int32, a3 int32, a4 int32) int32 {
	var fp uint32 = d.DTEnter(80)
	var r int32 = d.DT0A0A0_f_1000a260_body(fp, this, a2, a3, a4)
	d.DTLeave(80)
	return r
}

func (d *DTRuntime) DT0A0A0_f_1000a260_body(fp uint32, this uint32, a2 int32, a3 int32, a4 int32) int32 {
	var v5 int32 = 0
	var v6 int32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v5 = int32(d.DTRead32(uint32((int32(d.DTRead32(d.DTRead32(this))) + 28))))
				d.DTInvoke(0x100079b0, DTContext{This: this, A2: 0, A3: a2, A4: 0, A5: int32((fp + 32))})
				d.DTInvoke(0x100079b0, DTContext{This: this, A2: 0, A3: a2, A4: 0, A5: int32((fp + 56))})
				d.DTInvoke(0x10007b30, DTContext{This: uint32(int32((fp + 32))), A2: int32((fp + 56)), A3: int32((fp + 0))})
				d.DTInvoke(0x10007e50, DTContext{This: this, A2: 0, A3: a2, A4: int32((fp + 32)), A5: int32((fp + 56)), A6: int32((fp + 0))})
				d.DTInvoke(0x10008dc0, DTContext{This: this, A2: 0, A3: a2, A4: int32((fp + 32)), A5: int32((fp + 56)), A6: int32((fp + 0))})
				if a4 == 46 {
					bb = 1
				} else {
					bb = 2
				}
			}
		case 1:
			{
				v6 = DTCdivI32((200 * int32(d.DTRead32((fp + 44)))), 100)
				bb = 3
			}
		case 2:
			{
				if a4 == 47 {
					bb = 5
				} else {
					bb = 6
				}
			}
		case 3:
			{
				d.DTWrite32((fp + 44), uint32(v6))
				bb = 6
			}
		case 4:
			{
				bb = 2
			}
		case 5:
			{
				v6 = DTCdivI32((200 * int32(d.DTRead32((fp + 44)))), 100)
				bb = 3
			}
		case 6:
			{
				d.DTInvoke(0x10007d50, DTContext{This: uint32(int32((fp + 32))), A2: int32((fp + 56)), A3: int32((fp + 0)), A4: int32((fp + 16))})
				d.DTInvoke(0x10007df0, DTContext{This: (fp + 16)})
				d.DTWrite32(uint32(((v5 + (4 * int32(d.DTRead32(uint32((v5 + 2072)))))) + 1572)), uint32(a3))
				d.DTWrite32(uint32(((v5 + (4 * int32(d.DTRead32(uint32((v5 + 2072)))))) + 1672)), 1)
				d.DTWrite32(uint32(((v5 + (4 * int32(d.DTRead32(uint32((v5 + 2072)))))) + 1772)), 6)
				d.DTWrite32(uint32(((v5 + (4 * int32(d.DTRead32(uint32((v5 + 2072)))))) + 1872)), uint32(int32(d.DTRead32(((fp + 16) + 12)))))
				{
					var a0 uint32 = uint32(((v5 + (4 * func() int32 {
						var t1 int32 = int32(d.DTRead32(uint32((v5 + 2072))))
						d.DTWrite32(uint32((v5 + 2072)), uint32((t1 + 1)))
						return t1
					}())) + 1972))
					var a1 uint32 = 0
					d.DTWrite32(a0, a1)
				}
				return 0
			}
		case 7:
			{
				return 0
			}
		default:
			{
				panic("unreachable")
			}
		}
	}
}

// `sub_1000A3C0` (135 bytes).
func (d *DTRuntime) DT0A0A0_f_1000a3c0(this uint32, a2 int32) int32 {
	var fp uint32 = d.DTEnter(16)
	var r int32 = d.DT0A0A0_f_1000a3c0_body(fp, this, a2)
	d.DTLeave(16)
	return r
}

func (d *DTRuntime) DT0A0A0_f_1000a3c0_body(fp uint32, this uint32, a2 int32) int32 {
	var v2 int32 = 0
	var v3 int32 = 0
	var v4 uint32 = 0
	var v5 int32 = 0
	d.DTWrite32((fp + 0), uint32(a2))
	v2 = int32(d.DTRead32(d.DTRead32(this)))
	v3 = int32(d.DTRead32((fp + 0)))
	v4 = d.DTRead32(uint32((v2 + 28)))
lbl1:
	for {
	lbl2:
		for {
		lbl3:
			for {
			lbl4:
				for {
					switch int32(d.DTRead32(uint32(((int32(d.DTRead32(uint32((v2 + 12)))) + (716 * int32(d.DTRead32((fp + 0))))) + 12)))) {
					case -1, 0, 1, 2, 3, 5, 6, 7, 8, 9:
						{
							break lbl4
						}
					case 4:
						{
							break lbl3
						}
					default:
						{
							break lbl2
						}
					}
					break
				}
				d.DTWrite32((fp + 0), 20)
				break lbl1
			}
			d.DTWrite32((fp + 0), 40)
			break lbl1
		}
		break lbl1
	}
	d.DTInvoke(0x10008590, DTContext{This: this, A2: 0, A3: v3, A4: int32((fp + 0))})
	v5 = dt0a0a0BoolInt[int32]((DTCremI32(d.DTRand(), 100) < int32(d.DTRead32((fp + 0)))))
	if int32(d.DTRead32((v4 + 324))) >= 10 {
		v5 = 0
	}
	d.DTWrite32((v4 + 2180), 1)
	d.DTWrite32((v4 + 2184), uint32(v5))
	return 0
}

// `sub_1000A480` (332 bytes).
func (d *DTRuntime) DT0A0A0_f_1000a480(this uint32) int32 {
	var v1 int32 = 0
	var v2 int32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 uint32 = 0
	var v6 int32 = 0
	var v7 uint32 = 0
	var v8 int32 = 0
	var v9 uint32 = 0
	var v10 int32 = 0
	var v11 uint32 = 0
	var result int32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v1 = int32(d.DTRead32(d.DTRead32(this)))
				v2 = int32(d.DTRead32(uint32((v1 + 12))))
				v3 = d.DTRead32(uint32((v1 + 28)))
				d.DTInvoke(0x10006320, DTContext{This: this})
				v4 = int32(d.DTRead32((v3 + 1388)))
				d.DTWrite32((v3 + 1400), 2)
				v5 = uint32((v2 + (716 * v4)))
				if (int32(d.DTRead32(v5)) == 1) && (int32(d.DTRead32((v5 + 372))) != 99) {
					bb = 1
				} else {
					bb = 2
				}
			}
		case 1:
			{
				v6 = 0
				v7 = (v5 + 592)
				bb = 3
			}
		case 2:
			{
				bb = 8
			}
		case 3:
			{
				if int32(d.DTRead32(v7)) != 35 {
					bb = 4
				} else {
					bb = 5
				}
			}
		case 4:
			{
				v6 = (v6 + 1)
				v7 = (v7 + 4)
				if v6 >= 3 {
					bb = 6
				} else {
					bb = 7
				}
			}
		case 5:
			{
				d.DTWrite32((v3 + 1400), 9)
				bb = 2
			}
		case 6:
			{
				bb = 8
			}
		case 7:
			{
				bb = 3
			}
		case 8:
			{
				if int32(d.DTRead32((v3 + 1400))) == 2 {
					bb = 10
				} else {
					bb = 11
				}
			}
		case 9:
			{
				bb = 7
			}
		case 10:
			{
				if (int32(d.DTRead32(v5)) == 1) && (int32(d.DTRead32((v5 + 372))) != 99) {
					bb = 12
				} else {
					bb = 13
				}
			}
		case 11:
			{
				bb = 28
			}
		case 12:
			{
				v8 = 0
				v9 = (v5 + 668)
				bb = 14
			}
		case 13:
			{
				bb = 19
			}
		case 14:
			{
				if int32(d.DTRead32(v9)) != 48 {
					bb = 15
				} else {
					bb = 16
				}
			}
		case 15:
			{
				v8 = (v8 + 1)
				v9 = (v9 + 4)
				if v8 >= 2 {
					bb = 17
				} else {
					bb = 18
				}
			}
		case 16:
			{
				d.DTWrite32((v3 + 1400), 9)
				bb = 13
			}
		case 17:
			{
				bb = 19
			}
		case 18:
			{
				bb = 14
			}
		case 19:
			{
				if ((int32(d.DTRead32((v3 + 1400))) == 2) && (int32(d.DTRead32(v5)) == 1)) && (int32(d.DTRead32((v5 + 372))) != 99) {
					bb = 21
				} else {
					bb = 22
				}
			}
		case 20:
			{
				bb = 18
			}
		case 21:
			{
				v10 = 0
				v11 = (v5 + 708)
				bb = 23
			}
		case 22:
			{
				bb = 11
			}
		case 23:
			{
				if !(int32(d.DTRead32(v11)) != 0) {
					bb = 24
				} else {
					bb = 25
				}
			}
		case 24:
			{
				v10 = (v10 + 1)
				v11 = (v11 + 4)
				if v10 >= 1 {
					bb = 26
				} else {
					bb = 27
				}
			}
		case 25:
			{
				d.DTWrite32((v3 + 1400), 9)
				bb = 22
			}
		case 26:
			{
				bb = 28
			}
		case 27:
			{
				bb = 23
			}
		case 28:
			{
				if int32(d.DTRead32((v3 + 1400))) != 2 {
					bb = 30
				} else {
					bb = 31
				}
			}
		case 29:
			{
				bb = 27
			}
		case 30:
			{
				return 0
			}
		case 31:
			{
				var t1 int32 = int32(d.DTRead32((v3 + 1040)))
				switch t1 {
				case 1:
					bb = 34
				case 2:
					bb = 35
				case 3:
					bb = 36
				case 4:
					bb = 37
				case 5:
					bb = 38
				case 6:
					bb = 39
				case 7:
					bb = 40
				default:
					bb = 41
				}
			}
		case 32:
			{
				bb = 31
			}
		case 33:
			{
				return result
			}
		case 34:
			{
				d.DTWrite32((v3 + 1400), 3)
				result = 0
				bb = 33
			}
		case 35:
			{
				d.DTWrite32((v3 + 1400), 4)
				result = 0
				bb = 33
			}
		case 36:
			{
				d.DTWrite32((v3 + 1400), 5)
				result = 0
				bb = 33
			}
		case 37:
			{
				d.DTWrite32((v3 + 1400), 6)
				result = 0
				bb = 33
			}
		case 38:
			{
				d.DTWrite32((v3 + 1400), 7)
				result = 0
				bb = 33
			}
		case 39:
			{
				bb = 40
			}
		case 40:
			{
				d.DTWrite32((v3 + 1400), 8)
				return 0
			}
		case 41:
			{
				return 0
			}
		case 42:
			{
				bb = 35
			}
		case 43:
			{
				bb = 36
			}
		case 44:
			{
				bb = 37
			}
		case 45:
			{
				bb = 38
			}
		case 46:
			{
				bb = 39
			}
		case 47:
			{
				bb = 41
			}
		case 48:
			{
				bb = 33
			}
		case 49:
			{
				return 0
			}
		default:
			{
				panic("unreachable")
			}
		}
	}
}

// `sub_1000A5F0` (111 bytes).
func (d *DTRuntime) DT0A0A0_f_1000a5f0(this uint32) int32 {
	var v2 int32 = 0
	var v3 int32 = 0
	v2 = int32(d.DTRead32(uint32((int32(d.DTRead32(d.DTRead32(this))) + 28))))
	d.DTInvoke(0x10006420, DTContext{This: this})
	v3 = int32(d.DTRead32(uint32((v2 + 1404))))
	if v3 != 0 {
		if v3 == 1 {
			d.DT0A0A0_f_1000c630(this, 0, 0)
			d.DTWrite32(uint32((v2 + 1404)), 2)
			return 0
		} else {
			if v3 == 2 {
				d.DTWrite32(uint32((v2 + 1048)), 1)
				d.DTWrite32(uint32((v2 + 1404)), 99)
			}
			return 0
		}
	} else {
		d.DT0A0A0_f_1000a660(this)
		d.DTWrite32(uint32((v2 + 1404)), 1)
		return 0
	}
	return 0
}

// `sub_1000A660` (130 bytes).
func (d *DTRuntime) DT0A0A0_f_1000a660(this uint32) int32 {
	var v1 int32 = 0
	var v2 int32 = 0
	var v3 int32 = 0
	var v4 uint32 = 0
	var v5 uint32 = 0
	var v6 int32 = 0
	v1 = 0
	v2 = int32(d.DTRead32(d.DTRead32(this)))
	v3 = int32(d.DTRead32(uint32((v2 + 12))))
	v4 = uint32((v3 + (716 * int32(d.DTRead32(uint32((int32(d.DTRead32(uint32((v2 + 28)))) + 1388)))))))
	if (int32(d.DTRead32(v4)) == 1) && (int32(d.DTRead32((v4 + 372))) != 99) {
		v5 = (v4 + 628)
		v6 = 2
	lbl1:
		for {
			if int32(d.DTRead32(v5)) != 0 {
				v1 = int32(d.DTRead32(v5))
			}
			v5 = (v5 + 4)
			v6 = (v6 - 1)
			if !(v6 != 0) {
				break lbl1
			}
		}
	}
	if (int32(d.DTRead32(uint32((v3 + 2148)))) == 1) && (int32(d.DTRead32(uint32((v3 + 2520)))) != 99) {
		if v1 != 0 {
			d.DT0A0A0_f_1000b5e0(this)
		} else {
			d.DT0A0A0_f_1000a6f0(this)
		}
		return 0
	} else {
		d.DT0A0A0_f_1000a6f0(this)
		return 0
	}
	return 0
}

// `sub_1000A6F0` (3789 bytes).
func (d *DTRuntime) DT0A0A0_f_1000a6f0(this uint32) int32 {
	var fp uint32 = d.DTEnter(1952)
	var r int32 = d.DT0A0A0_f_1000a6f0_body(fp, this)
	d.DTLeave(1952)
	return r
}

func (d *DTRuntime) DT0A0A0_f_1000a6f0_body(fp uint32, this uint32) int32 {
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 uint32 = 0
	var v6 int32 = 0
	var v7 uint32 = 0
	var v8 uint32 = 0
	var v9 int32 = 0
	var v10 int32 = 0
	var v11 int32 = 0
	var v12 uint32 = 0
	var v13 uint32 = 0
	var v14 uint32 = 0
	var v15 int32 = 0
	var v16 int32 = 0
	var v17 int32 = 0
	var v18 int32 = 0
	var v19 uint32 = 0
	var v20 int64 = 0
	var v21 int32 = 0
	var v22 uint32 = 0
	var v23 int32 = 0
	var v24 int32 = 0
	var v25 uint32 = 0
	var v26 uint32 = 0
	var v27 uint32 = 0
	var v28 uint32 = 0
	var v29 int32 = 0
	var v30 uint32 = 0
	var v31 int32 = 0
	var v32 int32 = 0
	var v33 uint32 = 0
	var v34 uint32 = 0
	var v35 int32 = 0
	var v36 int32 = 0
	var v37 uint32 = 0
	var v38 int32 = 0
	var v39 uint32 = 0
	var v40 int32 = 0
	var v41 int32 = 0
	var v42 bool = false
	var v43 int32 = 0
	var v44 int32 = 0
	var v45 int32 = 0
	var v46 uint32 = 0
	var v47 uint32 = 0
	var v48 int32 = 0
	var v49 bool = false
	var v50 uint32 = 0
	var v51 uint32 = 0
	var v52 uint32 = 0
	var v53 int32 = 0
	var v54 int32 = 0
	var v55 int32 = 0
	var v56 uint32 = 0
	var v57 int32 = 0
	var v58 int32 = 0
	var v59 int32 = 0
	var v60 uint32 = 0
	var v61 int32 = 0
	var v62 uint32 = 0
	var i uint32 = 0
	var v64 int32 = 0
	var v65 int32 = 0
	var v66 int32 = 0
	var v67 int32 = 0
	var v68 uint32 = 0
	var v69 uint32 = 0
	var v70 int32 = 0
	var v71 int8 = 0
	var v72 int32 = 0
	var v73 int32 = 0
	var v74 int32 = 0
	var v75 int32 = 0
	var v76 int32 = 0
	var v77 int32 = 0
	var v78 uint32 = 0
	var v80 uint32 = 0
	var v81 int32 = 0
	var v82 int32 = 0
	var v83 uint32 = 0
	var v84 int32 = 0
	var v85 int32 = 0
	var v86 uint32 = 0
	var v87 int64 = 0
	var v88 int32 = 0
	var v89 int32 = 0
	var v90 int32 = 0
	var v91 uint32 = 0
	var v92 int32 = 0
	var v93 uint32 = 0
	var v94 int32 = 0
	var v95 int32 = 0
	var v96 uint32 = 0
	var v97 int32 = 0
	var v98 int32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v2 = d.DTRead32(this)
				d.DTWrite32((fp + 96), this)
				v3 = uint32(int32(d.DTRead32(v2)))
				v4 = int32(d.DTRead32((v3 + 20)))
				v5 = uint32(int32(d.DTRead32((v3 + 28))))
				v6 = int32(d.DTRead32((v3 + 12)))
				d.DTWrite32((fp + 88), uint32(v4))
				d.DTWrite32((fp + 24), uint32(v6))
				d.DTWrite32((fp + 12), uint32((v4 + 4840)))
				d.DTWrite32((fp + 84), uint32(int32(d.DTRead32((v5 + 1388)))))
				d.DTWrite32((fp + 104), v5)
				v98 = int32(d.DTRead32((v5 + 1384)))
				v7 = uint32((v6 + (716 * int32(d.DTRead32((fp + 84))))))
				d.DTWrite32((fp + 40), uint32(int32(d.DTRead32((v7 + 380)))))
				d.DTWrite32((fp + 16), uint32(int32(d.DTRead32((v7 + 384)))))
				d.DTWrite32((fp + 108), uint32(int32(d.DTRead32((v7 + 388)))))
				d.DTInvoke(0x100064e0, DTContext{This: this, A2: int32((fp + 116)), A3: int32((fp + 136)), A4: v98, A5: int32(d.DTRead32((fp + 84))), A6: 0})
				if (int32(d.DTRead32((fp + 116))) == 17) || (int32(d.DTRead32((fp + 116))) == 18) {
					bb = 1
				} else {
					bb = 2
				}
			}
		case 1:
			{
				d.DT0A0A0_f_1000c630(this, 1, 1)
				if int32(d.DTRead32((v5 + 2072))) > 0 {
					bb = 3
				} else {
					bb = 4
				}
			}
		case 2:
			{
				d.DTWrite32((fp + 72), d.DTRead32((fp + 124)))
				d.DTWrite32((fp + 68), uint32(int32(d.DTRead32((fp + 120)))))
				d.DTWrite32((fp + 64), uint32(int32(d.DTRead32((fp + 128)))))
				d.DTWrite32((fp + 112), uint32(int32(d.DTRead32((fp + 132)))))
				d.DTInvoke(0x10006940, DTContext{This: this, A2: int32((fp + 92)), A3: int32(d.DTRead32((fp + 120))), A4: int32(d.DTRead32((fp + 124))), A5: int32(d.DTRead32((fp + 128))), A6: int32(d.DTRead32((fp + 132)))})
				d.DTWrite32((fp + 80), uint32(int32(d.DTRead32(d.DTRead32((fp + 92))))))
				d.DTWrite32((fp + 76), uint32(int32(d.DTRead32((d.DTRead32((fp + 92)) + 4)))))
				d.DTWrite32((fp + 32), uint32(int32(d.DTRead32((d.DTRead32((fp + 92)) + 8)))))
				d.DTWrite32((fp + 56), (d.DTRead32((fp + 92)) + 16))
				d.DTWrite32((fp + 36), uint32(int32(d.DTRead32((d.DTRead32((fp + 92)) + 12)))))
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 8), 0)
				v8 = uint32((v6 + 3600))
				d.DTWrite32((fp + 100), uint32((v6 + 3600)))
				d.DTWrite32((fp + 44), uint32((v6 + 3600)))
				d.DTWrite32((fp + 4), (fp + 248))
				d.DTWrite32((fp + 48), (fp + 148))
				bb = 6
			}
		case 3:
			{
				return 0
			}
		case 4:
			{
				d.DTInvoke(0x10006420, DTContext{This: this})
				bb = 2
			}
		case 5:
			{
				bb = 4
			}
		case 6:
			{
				if (int32(d.DTRead32(v8)) == 1) && (int32(d.DTRead32((v8 + 116))) != 99) {
					bb = 9
				} else {
					bb = 10
				}
			}
		case 7:
			{
				if int32(d.DTRead32((fp + 8))) < 20 {
					bb = 6
				} else {
					bb = 8
				}
			}
		case 8:
			{
				if int32(d.DTRead32((fp + 0))) <= 0 {
					bb = 35
				} else {
					bb = 36
				}
			}
		case 9:
			{
				v9 = (int32(d.DTRead32((fp + 80))) + int32(d.DTRead32((v8 + 124))))
				v10 = (int32(d.DTRead32((fp + 76))) + int32(d.DTRead32((v8 + 128))))
				v11 = (v9 + int32(d.DTRead32((fp + 32))))
				d.DTWrite32((fp + 60), uint32((v10 + int32(d.DTRead32((fp + 36))))))
				v12 = d.DTRead32((fp + 56))
				d.DTWrite8((fp + 54), 0)
				d.DTWrite8((fp + 55), 0)
				d.DTWrite32((fp + 28), uint32(v10))
				if v10 < (v10 + int32(d.DTRead32((fp + 36)))) {
					bb = 11
				} else {
					bb = 12
				}
			}
		case 10:
			{
				v8 = (v8 + 156)
				d.DTWrite32((fp + 44), v8)
				d.DTWrite32((fp + 8), uint32((int32(d.DTRead32((fp + 8))) + 1)))
				bb = 7
			}
		case 11:
			{
				v13 = uint32((20 * v10))
				bb = 13
			}
		case 12:
			{
				bb = 10
			}
		case 13:
			{
				v14 = uint32(v9)
				if v9 < v11 {
					bb = 16
				} else {
					bb = 17
				}
			}
		case 14:
			{
				if int32(d.DTRead32((fp + 28))) < int32(d.DTRead32((fp + 60))) {
					bb = 13
				} else {
					bb = 15
				}
			}
		case 15:
			{
				if int32(int8(d.DTRead8((fp + 54)))) == 1 {
					bb = 31
				} else {
					bb = 32
				}
			}
		case 16:
			{
				bb = 18
			}
		case 17:
			{
				v13 = (v13 + 20)
				d.DTWrite32((fp + 28), uint32((int32(d.DTRead32((fp + 28))) + 1)))
				bb = 14
			}
		case 18:
			{
				if int32(d.DTRead32(v12)) != 0 {
					bb = 21
				} else {
					bb = 22
				}
			}
		case 19:
			{
				if int32(v14) < (v9 + int32(d.DTRead32((fp + 32)))) {
					bb = 18
				} else {
					bb = 20
				}
			}
		case 20:
			{
				bb = 17
			}
		case 21:
			{
				if (v13 < 400) && (v14 < 20) {
					bb = 23
				} else {
					bb = 24
				}
			}
		case 22:
			{
				v12 = (v12 + 4)
				v14 = (v14 + 1)
				v11 = (v9 + int32(d.DTRead32((fp + 32))))
				bb = 19
			}
		case 23:
			{
				v15 = int32((4 * (v13 + v14)))
				if int32(d.DTRead32(uint32((v15 + v4)))) != (-1) {
					bb = 25
				} else {
					bb = 26
				}
			}
		case 24:
			{
				bb = 22
			}
		case 25:
			{
				v16 = int32(d.DTRead32(uint32(((v15 + v4) + 3200))))
				if (v16 == (-1)) || (v16 == int32(d.DTRead32((fp + 84)))) {
					bb = 27
				} else {
					bb = 28
				}
			}
		case 26:
			{
				bb = 24
			}
		case 27:
			{
				d.DTWrite8((fp + 54), 1)
				if (v14 == uint32(int32(d.DTRead32((fp + 40))))) && (int32(d.DTRead32((fp + 28))) == int32(d.DTRead32((fp + 16)))) {
					bb = 29
				} else {
					bb = 30
				}
			}
		case 28:
			{
				bb = 26
			}
		case 29:
			{
				d.DTWrite8((fp + 55), 1)
				bb = 30
			}
		case 30:
			{
				bb = 28
			}
		case 31:
			{
				d.DTWrite32(d.DTRead32((fp + 48)), uint32(int32(d.DTRead32((fp + 8)))))
				d.DTWrite32((fp + 0), uint32((int32(d.DTRead32((fp + 0))) + 1)))
				d.DTWrite32((fp + 48), (d.DTRead32((fp + 48)) + 4))
				bb = 32
			}
		case 32:
			{
				if int32(int8(d.DTRead8((fp + 55)))) == 1 {
					bb = 33
				} else {
					bb = 34
				}
			}
		case 33:
			{
				{
					a0 := func() uint32 {
						var t1 uint32 = d.DTRead32((fp + 4))
						d.DTWrite32((fp + 4), (t1 + 4))
						return t1
					}()
					var a1 uint32 = uint32(int32(d.DTRead32((fp + 8))))
					d.DTWrite32(a0, a1)
				}
				bb = 34
			}
		case 34:
			{
				v8 = d.DTRead32((fp + 44))
				bb = 12
			}
		case 35:
			{
				v80 = d.DTRead32((fp + 100))
				v81 = 0
				v82 = 0
				v83 = (fp + 148)
				bb = 37
			}
		case 36:
			{
				v17 = 0
				v18 = 9999
				d.DTWrite32((fp + 28), 0)
				v19 = (fp + 148)
				bb = 62
			}
		case 37:
			{
				if (int32(d.DTRead32(v80)) == 1) && (int32(d.DTRead32((v80 + 116))) != 99) {
					bb = 40
				} else {
					bb = 41
				}
			}
		case 38:
			{
				if v82 < 20 {
					bb = 37
				} else {
					bb = 39
				}
			}
		case 39:
			{
				d.DTWrite32((fp + 0), uint32(v81))
				v84 = 0
				v85 = 9999
				d.DTWrite32((fp + 28), 0)
				if int32(d.DTRead32((fp + 0))) > 0 {
					bb = 42
				} else {
					bb = 43
				}
			}
		case 40:
			{
				d.DTWrite32(v83, uint32(v82))
				v81 = (v81 + 1)
				v83 = (v83 + 4)
				bb = 41
			}
		case 41:
			{
				v80 = (v80 + 156)
				v82 = (v82 + 1)
				bb = 38
			}
		case 42:
			{
				v86 = (fp + 148)
				bb = 44
			}
		case 43:
			{
				d.DTWrite32((fp + 48), uint32(int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 24))) + (156 * int32(d.DTRead32(((fp + 148) + (uint32(int32(d.DTRead32((fp + 28)))) * 4)))))) + 3724))))))
				v89 = 0
				d.DTWrite32((fp + 44), uint32(int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 24))) + (156 * int32(d.DTRead32(((fp + 148) + (uint32(int32(d.DTRead32((fp + 28)))) * 4)))))) + 3728))))))
				d.DTWrite32((fp + 0), 0)
				v90 = int32(d.DTRead32(uint32((int32(d.DTRead32((fp + 88))) + 6440))))
				if v90 > 0 {
					bb = 49
				} else {
					bb = 50
				}
			}
		case 44:
			{
				v87 = int64((int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 24))) + (156 * int32(d.DTRead32(v86)))) + 3724)))) - int32(d.DTRead32((fp + 40)))))
				v88 = int32((((int64(uint32((uint64(v87) >> 32))) ^ v87) - int64(uint32((uint64(v87) >> 32)))) + int64(dt0a0a0WrappingAbs(int32((int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 24))) + (156 * int32(d.DTRead32(v86)))) + 3728)))) - int32(d.DTRead32((fp + 16)))))))))
				if v88 < v85 {
					bb = 47
				} else {
					bb = 48
				}
			}
		case 45:
			{
				if v84 < int32(d.DTRead32((fp + 0))) {
					bb = 44
				} else {
					bb = 46
				}
			}
		case 46:
			{
				bb = 43
			}
		case 47:
			{
				v85 = v88
				d.DTWrite32((fp + 28), uint32(v84))
				bb = 48
			}
		case 48:
			{
				v84 = (v84 + 1)
				v86 = (v86 + 4)
				bb = 45
			}
		case 49:
			{
				d.DTMemcpy((fp + 348), d.DTRead32((fp + 12)), uint32((4 * v90)))
				v89 = v90
				d.DTWrite32((fp + 0), uint32(v90))
				bb = 50
			}
		case 50:
			{
				d.DTWrite32((fp + 20), 9999)
				d.DTWrite32((fp + 12), 0)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 8), 0)
				if v89 > 0 {
					bb = 51
				} else {
					bb = 52
				}
			}
		case 51:
			{
				d.DTWrite32((fp + 84), (fp + 348))
				bb = 53
			}
		case 52:
			{
				v96 = d.DTRead32((fp + 104))
				v97 = int32(d.DTRead32(((fp + 348) + (uint32(int32(d.DTRead32((fp + 4)))) * 4))))
				d.DTWrite32((d.DTRead32((fp + 104)) + 1540), 2)
				d.DTWrite32((v96 + 1552), uint32(v97))
				d.DTWrite32((v96 + 1556), uint32(4294967295))
				d.DTWrite32((v96 + 1544), uint32(DTCremI32(v97, 20)))
				d.DTWrite32((v96 + 1548), uint32(DTCdivI32(v97, 20)))
				return 0
			}
		case 53:
			{
				v91 = uint32(dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 48))) - DTCremI32(int32(d.DTRead32(d.DTRead32((fp+84)))), 20)))))
				v92 = DTCdivI32(int32(d.DTRead32(d.DTRead32((fp + 84)))), (-20))
				v93 = uint32(dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 44))) + v92))))
				v94 = dt0a0a0WrappingAbs(int32(int32((v91 - v93))))
				v95 = int32((uint32((dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 16))) + v92))) + dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 40))) - DTCremI32(int32(d.DTRead32(d.DTRead32((fp+84)))), 20)))))) + (6 * (v93 + v91))))
				if v95 >= int32(d.DTRead32((fp + 20))) {
					bb = 56
				} else {
					bb = 58
				}
			}
		case 54:
			{
				if v42 {
					bb = 53
				} else {
					bb = 55
				}
			}
		case 55:
			{
				bb = 52
			}
		case 56:
			{
				if (v95 == int32(d.DTRead32((fp + 20)))) && (v94 < int32(d.DTRead32((fp + 12)))) {
					bb = 59
				} else {
					bb = 60
				}
			}
		case 57:
			{
				v42 = (func() int32 {
					var t2 int32 = (int32(d.DTRead32((fp + 8))) + 1)
					d.DTWrite32((fp + 8), uint32(t2))
					return t2
				}() < int32(d.DTRead32((fp + 0))))
				d.DTWrite32((fp + 84), (d.DTRead32((fp + 84)) + 4))
				bb = 54
			}
		case 58:
			{
				d.DTWrite32((fp + 20), uint32(v95))
				d.DTWrite32((fp + 12), uint32(v94))
				d.DTWrite32((fp + 4), uint32(int32(d.DTRead32((fp + 8)))))
				bb = 57
			}
		case 59:
			{
				d.DTWrite32((fp + 12), uint32(v94))
				d.DTWrite32((fp + 4), uint32(int32(d.DTRead32((fp + 8)))))
				bb = 60
			}
		case 60:
			{
				bb = 57
			}
		case 61:
			{
				bb = 36
			}
		case 62:
			{
				v20 = int64((int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 24))) + (156 * int32(d.DTRead32(v19)))) + 3724)))) - int32(d.DTRead32((fp + 40)))))
				v21 = int32((((int64(uint32((uint64(v20) >> 32))) ^ v20) - int64(uint32((uint64(v20) >> 32)))) + int64(dt0a0a0WrappingAbs(int32((int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 24))) + (156 * int32(d.DTRead32(v19)))) + 3728)))) - int32(d.DTRead32((fp + 16)))))))))
				if v21 < v18 {
					bb = 65
				} else {
					bb = 66
				}
			}
		case 63:
			{
				if v17 < int32(d.DTRead32((fp + 0))) {
					bb = 62
				} else {
					bb = 64
				}
			}
		case 64:
			{
				v22 = d.DTRead32((fp + 56))
				d.DTWrite32((fp + 100), uint32(int32(d.DTRead32(((fp + 148) + (uint32(int32(d.DTRead32((fp + 28)))) * 4))))))
				d.DTWrite32((fp + 48), uint32(int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 24))) + (156 * int32(d.DTRead32((fp + 100))))) + 3724))))))
				d.DTWrite32((fp + 44), uint32(int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 24))) + (156 * int32(d.DTRead32((fp + 100))))) + 3728))))))
				v23 = (int32(d.DTRead32((fp + 76))) + int32(d.DTRead32((fp + 44))))
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 4), uint32(((int32(d.DTRead32((fp + 48))) + int32(d.DTRead32((fp + 80)))) + int32(d.DTRead32((fp + 32))))))
				v24 = ((int32(d.DTRead32((fp + 76))) + int32(d.DTRead32((fp + 44)))) + int32(d.DTRead32((fp + 36))))
				if (int32(d.DTRead32((fp + 76))) + int32(d.DTRead32((fp + 44)))) < v24 {
					bb = 67
				} else {
					bb = 68
				}
			}
		case 65:
			{
				v18 = v21
				d.DTWrite32((fp + 28), uint32(v17))
				bb = 66
			}
		case 66:
			{
				v17 = (v17 + 1)
				v19 = (v19 + 4)
				bb = 63
			}
		case 67:
			{
				v25 = uint32((20 * v23))
				d.DTWrite32((fp + 24), uint32((v24 - v23)))
				bb = 69
			}
		case 68:
			{
				if (((((d.DTRead32((fp + 72)) < 4) || (d.DTRead32((fp + 72)) == 5)) || (d.DTRead32((fp + 72)) == 6)) || (d.DTRead32((fp + 72)) == 7)) || (d.DTRead32((fp + 72)) == 8)) || (d.DTRead32((fp + 72)) == 9) {
					bb = 85
				} else {
					bb = 87
				}
			}
		case 69:
			{
				v26 = uint32((int32(d.DTRead32((fp + 48))) + int32(d.DTRead32((fp + 80)))))
				if (int32(d.DTRead32((fp + 48))) + int32(d.DTRead32((fp + 80)))) < int32(d.DTRead32((fp + 4))) {
					bb = 72
				} else {
					bb = 73
				}
			}
		case 70:
			{
				if int32(d.DTRead32((fp + 24))) != 0 {
					bb = 69
				} else {
					bb = 71
				}
			}
		case 71:
			{
				bb = 68
			}
		case 72:
			{
				v27 = ((fp + 348) + (uint32(int32(d.DTRead32((fp + 0)))) * 4))
				bb = 74
			}
		case 73:
			{
				v25 = (v25 + 20)
				d.DTWrite32((fp + 24), uint32((int32(d.DTRead32((fp + 24))) - 1)))
				bb = 70
			}
		case 74:
			{
				if int32(d.DTRead32(v22)) != 0 {
					bb = 77
				} else {
					bb = 78
				}
			}
		case 75:
			{
				if int32(v26) < int32(d.DTRead32((fp + 4))) {
					bb = 74
				} else {
					bb = 76
				}
			}
		case 76:
			{
				bb = 73
			}
		case 77:
			{
				if (v25 < 400) && (v26 < 20) {
					bb = 79
				} else {
					bb = 80
				}
			}
		case 78:
			{
				v22 = (v22 + 4)
				v26 = (v26 + 1)
				bb = 75
			}
		case 79:
			{
				v28 = (v25 + v26)
				if int32(d.DTRead32((uint32(int32(d.DTRead32((fp + 88)))) + (4 * (v25 + v26))))) != (-1) {
					bb = 81
				} else {
					bb = 82
				}
			}
		case 80:
			{
				bb = 78
			}
		case 81:
			{
				v29 = int32(d.DTRead32(((uint32(int32(d.DTRead32((fp + 88)))) + (4 * v28)) + 3200)))
				if (v29 == (-1)) || (v29 == int32(d.DTRead32((fp + 84)))) {
					bb = 83
				} else {
					bb = 84
				}
			}
		case 82:
			{
				bb = 80
			}
		case 83:
			{
				d.DTWrite32(func() uint32 {
					var t3 uint32 = v27
					v27 = (t3 + 4)
					return t3
				}(), v28)
				d.DTWrite32((fp + 0), uint32((int32(d.DTRead32((fp + 0))) + 1)))
				bb = 84
			}
		case 84:
			{
				bb = 82
			}
		case 85:
			{
				d.DTWrite32((fp + 20), 9999)
				d.DTWrite32((fp + 12), 0)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 8), 0)
				if int32(d.DTRead32((fp + 0))) > 0 {
					bb = 88
				} else {
					bb = 89
				}
			}
		case 86:
			{
				d.DTWrite32((fp + 28), uint32(v36))
				bb = 100
			}
		case 87:
			{
				if d.DTRead32((fp + 72)) != 4 {
					bb = 98
				} else {
					bb = 99
				}
			}
		case 88:
			{
				d.DTWrite32((fp + 24), (fp + 348))
				bb = 90
			}
		case 89:
			{
				d.DTWrite32((fp + 24), uint32(int32(d.DTRead32(((fp + 348) + (uint32(int32(d.DTRead32((fp + 4)))) * 4))))))
				d.DTWrite32((fp + 40), uint32(DTCremI32(int32(d.DTRead32((fp+24))), 20)))
				v36 = DTCdivI32(int32(d.DTRead32((fp + 24))), 20)
				bb = 86
			}
		case 90:
			{
				v37 = uint32(dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 48))) - DTCremI32(int32(d.DTRead32(d.DTRead32((fp+24)))), 20)))))
				v38 = DTCdivI32(int32(d.DTRead32(d.DTRead32((fp + 24)))), (-20))
				v39 = uint32(dt0a0a0WrappingAbs(int32((v38 + int32(d.DTRead32((fp + 44)))))))
				v40 = dt0a0a0WrappingAbs(int32(int32((v37 - v39))))
				v41 = int32((uint32((dt0a0a0WrappingAbs(int32((v38 + int32(d.DTRead32((fp + 16)))))) + dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 40))) - DTCremI32(int32(d.DTRead32(d.DTRead32((fp+24)))), 20)))))) + (6 * (v39 + v37))))
				if v41 >= int32(d.DTRead32((fp + 20))) {
					bb = 93
				} else {
					bb = 95
				}
			}
		case 91:
			{
				if v42 {
					bb = 90
				} else {
					bb = 92
				}
			}
		case 92:
			{
				bb = 89
			}
		case 93:
			{
				if (v41 == int32(d.DTRead32((fp + 20)))) && (v40 < int32(d.DTRead32((fp + 12)))) {
					bb = 96
				} else {
					bb = 97
				}
			}
		case 94:
			{
				v42 = (func() int32 {
					var t4 int32 = (int32(d.DTRead32((fp + 8))) + 1)
					d.DTWrite32((fp + 8), uint32(t4))
					return t4
				}() < int32(d.DTRead32((fp + 0))))
				d.DTWrite32((fp + 24), (d.DTRead32((fp + 24)) + 4))
				bb = 91
			}
		case 95:
			{
				d.DTWrite32((fp + 20), uint32(v41))
				d.DTWrite32((fp + 12), uint32(v40))
				d.DTWrite32((fp + 4), uint32(int32(d.DTRead32((fp + 8)))))
				bb = 94
			}
		case 96:
			{
				d.DTWrite32((fp + 12), uint32(v40))
				d.DTWrite32((fp + 4), uint32(int32(d.DTRead32((fp + 8)))))
				bb = 97
			}
		case 97:
			{
				bb = 94
			}
		case 98:
			{
				bb = 100
			}
		case 99:
			{
				d.DTWrite32((fp + 20), 9999)
				d.DTWrite32((fp + 12), 0)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 8), 0)
				if int32(d.DTRead32((fp + 0))) > 0 {
					bb = 102
				} else {
					bb = 103
				}
			}
		case 100:
			{
				if int32(d.DTRead32((fp + 68))) <= 0 {
					bb = 114
				} else {
					bb = 115
				}
			}
		case 101:
			{
				bb = 99
			}
		case 102:
			{
				v30 = (fp + 348)
				bb = 104
			}
		case 103:
			{
				d.DTWrite32((fp + 24), uint32(int32(d.DTRead32(((fp + 348) + (uint32(int32(d.DTRead32((fp + 4)))) * 4))))))
				d.DTWrite32((fp + 40), uint32(DTCremI32(int32(d.DTRead32((fp+24))), 20)))
				v36 = DTCdivI32(int32(d.DTRead32((fp + 24))), 20)
				bb = 86
			}
		case 104:
			{
				v31 = DTCdivI32(int32(d.DTRead32(v30)), (-20))
				v32 = (dt0a0a0WrappingAbs(int32((v31 + int32(d.DTRead32((fp + 16)))))) + dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 40))) - DTCremI32(int32(d.DTRead32(v30)), 20)))))
				v33 = uint32(dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 48))) - DTCremI32(int32(d.DTRead32(v30)), 20)))))
				v34 = uint32(dt0a0a0WrappingAbs(int32((v31 + int32(d.DTRead32((fp + 44)))))))
				v35 = dt0a0a0WrappingAbs(int32(int32((v33 - v34))))
				if (v34 + v33) != 2 {
					bb = 107
				} else {
					bb = 108
				}
			}
		case 105:
			{
				if int32(d.DTRead32((fp + 8))) < int32(d.DTRead32((fp + 0))) {
					bb = 104
				} else {
					bb = 106
				}
			}
		case 106:
			{
				bb = 103
			}
		case 107:
			{
				v32 = int32((uint32(v32) + (6 * (v34 + v33))))
				bb = 108
			}
		case 108:
			{
				if v32 >= int32(d.DTRead32((fp + 20))) {
					bb = 109
				} else {
					bb = 111
				}
			}
		case 109:
			{
				if (v32 == int32(d.DTRead32((fp + 20)))) && (v35 < int32(d.DTRead32((fp + 12)))) {
					bb = 112
				} else {
					bb = 113
				}
			}
		case 110:
			{
				v30 = (v30 + 4)
				d.DTWrite32((fp + 8), uint32((int32(d.DTRead32((fp + 8))) + 1)))
				bb = 105
			}
		case 111:
			{
				d.DTWrite32((fp + 20), uint32(v32))
				d.DTWrite32((fp + 12), uint32(v35))
				d.DTWrite32((fp + 4), uint32(int32(d.DTRead32((fp + 8)))))
				bb = 110
			}
		case 112:
			{
				d.DTWrite32((fp + 12), uint32(v35))
				d.DTWrite32((fp + 4), uint32(int32(d.DTRead32((fp + 8)))))
				bb = 113
			}
		case 113:
			{
				bb = 110
			}
		case 114:
			{
				v54 = int32(d.DTRead32((fp + 40)))
				v55 = int32(d.DTRead32((fp + 28)))
				v59 = int32(d.DTRead32((fp + 88)))
				v57 = int32(d.DTRead32((fp + 80)))
				v58 = int32(d.DTRead32((fp + 76)))
				bb = 116
			}
		case 115:
			{
				d.DTWrite32((fp + 32), 9999)
				d.DTWrite32((fp + 92), d.DTRead32((d.DTRead32((fp + 96)) + (uint32((int32(d.DTRead32((fp + 68))) + 3)) * 4))))
				v43 = (int32(d.DTRead32((fp + 28))) + int32(d.DTRead32((d.DTRead32((fp + 92)) + 4))))
				d.DTWrite32((fp + 0), (d.DTRead32((fp + 92)) + 16))
				v44 = (v43 + int32(d.DTRead32((d.DTRead32((fp + 92)) + 12))))
				d.DTWrite32((fp + 56), uint32((int32(d.DTRead32(d.DTRead32((fp + 92)))) + int32(d.DTRead32((fp + 40))))))
				d.DTWrite32((fp + 4), uint32((int32(d.DTRead32((fp + 56))) + int32(d.DTRead32((d.DTRead32((fp + 92)) + 8))))))
				d.DTWrite32((fp + 60), uint32(v44))
				d.DTWrite32((fp + 20), 0)
				d.DTWrite32((fp + 12), 0)
				if d.DTRead32((fp + 72)) != 0 {
					bb = 118
				} else {
					bb = 119
				}
			}
		case 116:
			{
				d.DTWrite32((fp + 76), uint32((v54 + v57)))
				v60 = d.DTRead32((fp + 56))
				d.DTWrite32((fp + 4), uint32(((int32(d.DTRead32((fp + 32))) + v54) + v57)))
				v61 = (v58 + v55)
				if v61 < (v61 + int32(d.DTRead32((fp + 36)))) {
					bb = 182
				} else {
					bb = 183
				}
			}
		case 117:
			{
				bb = 115
			}
		case 118:
			{
				if d.DTRead32((fp + 72)) != 2 {
					bb = 120
				} else {
					bb = 121
				}
			}
		case 119:
			{
				if v43 >= v44 {
					bb = 153
				} else {
					bb = 154
				}
			}
		case 120:
			{
				bb = 122
			}
		case 121:
			{
				d.DTWrite32((fp + 8), uint32((int32(d.DTRead32((fp + 28))) + int32(d.DTRead32((d.DTRead32((fp + 92)) + 4))))))
				if v43 >= v44 {
					bb = 124
				} else {
					bb = 125
				}
			}
		case 122:
			{
				v54 = DTCremI32(int32(d.DTRead32((fp + 12))), 20)
				v55 = DTCdivI32(int32(d.DTRead32((fp + 12))), 20)
				if d.DTRead32((fp + 72)) != 0 {
					bb = 176
				} else {
					bb = 178
				}
			}
		case 123:
			{
				bb = 121
			}
		case 124:
			{
				bb = 122
			}
		case 125:
			{
				d.DTWrite32((fp + 16), uint32((20 * v43)))
				d.DTWrite32((fp + 80), uint32((int32(d.DTRead32((fp + 44))) - v43)))
				bb = 127
			}
		case 126:
			{
				bb = 125
			}
		case 127:
			{
				if 1 != 0 {
					bb = 128
				} else {
					bb = 129
				}
			}
		case 128:
			{
				v50 = uint32((int32(d.DTRead32(d.DTRead32((fp + 92)))) + int32(d.DTRead32((fp + 40)))))
				if int32(d.DTRead32((fp + 56))) < int32(d.DTRead32((fp + 4))) {
					bb = 130
				} else {
					bb = 131
				}
			}
		case 129:
			{
				d.DTWrite32((fp + 36), uint32((int32(d.DTRead32((fp + 48))) - int32(d.DTRead32((fp + 56))))))
				bb = 137
			}
		case 130:
			{
				bb = 129
			}
		case 131:
			{
				bb = 133
			}
		case 132:
			{
				bb = 131
			}
		case 133:
			{
				v42 = (func() int32 {
					var t5 int32 = (int32(d.DTRead32((fp + 8))) + 1)
					d.DTWrite32((fp + 8), uint32(t5))
					return t5
				}() < int32(d.DTRead32((fp + 60))))
				d.DTWrite32((fp + 16), (d.DTRead32((fp + 16)) + 20))
				d.DTWrite32((fp + 80), uint32((int32(d.DTRead32((fp + 80))) - 1)))
				if !v42 {
					bb = 134
				} else {
					bb = 135
				}
			}
		case 134:
			{
				bb = 122
			}
		case 135:
			{
				bb = 127
			}
		case 136:
			{
				bb = 135
			}
		case 137:
			{
				if 1 != 0 {
					bb = 138
				} else {
					bb = 139
				}
			}
		case 138:
			{
				if (((!(int32(d.DTRead32(d.DTRead32((fp + 0)))) != 0)) || (d.DTRead32((fp + 16)) >= 400)) || (v50 >= 20)) || ((int32(d.DTRead32((fp + 8))) != int32(d.DTRead32((fp + 44)))) && (v50 != uint32(int32(d.DTRead32((fp + 48)))))) {
					bb = 140
				} else {
					bb = 141
				}
			}
		case 139:
			{
				bb = 119
			}
		case 140:
			{
				bb = 142
			}
		case 141:
			{
				v51 = uint32(dt0a0a0WrappingAbs(int32(int32(d.DTRead32((fp + 36))))))
				v52 = uint32(dt0a0a0WrappingAbs(int32(int32(d.DTRead32((fp + 80))))))
				v53 = dt0a0a0WrappingAbs(int32(int32((v51 - v52))))
				if int32((v52 + v51)) >= int32(d.DTRead32((fp + 32))) {
					bb = 144
				} else {
					bb = 146
				}
			}
		case 142:
			{
				v50 = (v50 + 1)
				d.DTWrite32((fp + 0), (d.DTRead32((fp + 0)) + 4))
				d.DTWrite32((fp + 36), uint32((int32(d.DTRead32((fp + 36))) - 1)))
				if int32(v50) >= int32(d.DTRead32((fp + 4))) {
					bb = 150
				} else {
					bb = 151
				}
			}
		case 143:
			{
				bb = 141
			}
		case 144:
			{
				if ((v52 + v51) != uint32(int32(d.DTRead32((fp + 32))))) || (v53 >= int32(d.DTRead32((fp + 20)))) {
					bb = 147
				} else {
					bb = 148
				}
			}
		case 145:
			{
				d.DTWrite32((fp + 20), uint32(v53))
				d.DTWrite32((fp + 12), uint32(int32((d.DTRead32((fp + 16)) + v50))))
				bb = 142
			}
		case 146:
			{
				d.DTWrite32((fp + 32), uint32(int32((v52 + v51))))
				bb = 145
			}
		case 147:
			{
				bb = 142
			}
		case 148:
			{
				bb = 145
			}
		case 149:
			{
				bb = 148
			}
		case 150:
			{
				bb = 133
			}
		case 151:
			{
				bb = 137
			}
		case 152:
			{
				bb = 151
			}
		case 153:
			{
				bb = 122
			}
		case 154:
			{
				v45 = (int32(d.DTRead32(d.DTRead32((fp + 92)))) + int32(d.DTRead32((fp + 40))))
				d.DTWrite32((fp + 16), uint32((20 * v43)))
				d.DTWrite32((fp + 36), uint32((int32(d.DTRead32((fp + 44))) - v43)))
				d.DTWrite32((fp + 68), uint32(int32(d.DTRead32((d.DTRead32((fp + 92)) + 12)))))
				bb = 156
			}
		case 155:
			{
				bb = 154
			}
		case 156:
			{
				if v45 >= int32(d.DTRead32((fp + 4))) {
					bb = 159
				} else {
					bb = 160
				}
			}
		case 157:
			{
				if !v49 {
					bb = 156
				} else {
					bb = 158
				}
			}
		case 158:
			{
				bb = 122
			}
		case 159:
			{
				bb = 161
			}
		case 160:
			{
				d.DTWrite32((fp + 60), uint32((int32(d.DTRead32((fp + 48))) - v45)))
				bb = 163
			}
		case 161:
			{
				v49 = (int32(d.DTRead32((fp + 68))) == 1)
				d.DTWrite32((fp + 16), (d.DTRead32((fp + 16)) + 20))
				d.DTWrite32((fp + 36), uint32((int32(d.DTRead32((fp + 36))) - 1)))
				d.DTWrite32((fp + 68), uint32((int32(d.DTRead32((fp + 68))) - 1)))
				bb = 157
			}
		case 162:
			{
				bb = 160
			}
		case 163:
			{
				if ((int32(d.DTRead32(d.DTRead32((fp + 0)))) != 0) && (d.DTRead32((fp + 16)) < 400)) && (uint32(v45) < 20) {
					bb = 166
				} else {
					bb = 167
				}
			}
		case 164:
			{
				if v45 < int32(d.DTRead32((fp + 4))) {
					bb = 163
				} else {
					bb = 165
				}
			}
		case 165:
			{
				v45 = (int32(d.DTRead32(d.DTRead32((fp + 92)))) + int32(d.DTRead32((fp + 40))))
				bb = 161
			}
		case 166:
			{
				v46 = uint32(dt0a0a0WrappingAbs(int32(int32(d.DTRead32((fp + 60))))))
				v47 = uint32(dt0a0a0WrappingAbs(int32(int32(d.DTRead32((fp + 36))))))
				v48 = dt0a0a0WrappingAbs(int32(int32((v46 - v47))))
				if int32((v47 + v46)) < int32(d.DTRead32((fp + 32))) {
					bb = 168
				} else {
					bb = 169
				}
			}
		case 167:
			{
				bb = 171
			}
		case 168:
			{
				d.DTWrite32((fp + 32), uint32(int32((v47 + v46))))
				bb = 170
			}
		case 169:
			{
				if ((v47 + v46) == uint32(int32(d.DTRead32((fp + 32))))) && (v48 < int32(d.DTRead32((fp + 20)))) {
					bb = 173
				} else {
					bb = 174
				}
			}
		case 170:
			{
				d.DTWrite32((fp + 20), uint32(v48))
				d.DTWrite32((fp + 12), uint32(int32((d.DTRead32((fp + 16)) + uint32(v45)))))
				bb = 171
			}
		case 171:
			{
				v45 = (v45 + 1)
				d.DTWrite32((fp + 0), (d.DTRead32((fp + 0)) + 4))
				d.DTWrite32((fp + 60), uint32((int32(d.DTRead32((fp + 60))) - 1)))
				bb = 164
			}
		case 172:
			{
				bb = 169
			}
		case 173:
			{
				bb = 170
			}
		case 174:
			{
				bb = 167
			}
		case 175:
			{
				bb = 174
			}
		case 176:
			{
				if d.DTRead32((fp + 72)) == 2 {
					bb = 179
				} else {
					bb = 181
				}
			}
		case 177:
			{
				v57 = int32(d.DTRead32(v56))
				v58 = int32(d.DTRead32((v56 + 4)))
				v59 = int32(d.DTRead32((fp + 88)))
				d.DTWrite32((fp + 32), uint32(int32(d.DTRead32((v56 + 8)))))
				d.DTWrite32((fp + 36), uint32(int32(d.DTRead32((v56 + 12)))))
				d.DTWrite32((fp + 56), (v56 + 16))
				bb = 116
			}
		case 178:
			{
				v56 = d.DTRead32((d.DTRead32((fp + 96)) + (uint32((int32(d.DTRead32((fp + 64))) + 3)) * 4)))
				d.DTWrite32((fp + 92), v56)
				bb = 177
			}
		case 179:
			{
				v56 = d.DTRead32((d.DTRead32((fp + 96)) + (uint32((int32(d.DTRead32((fp + 64))) + 18)) * 4)))
				d.DTWrite32((fp + 92), v56)
				bb = 180
			}
		case 180:
			{
				bb = 177
			}
		case 181:
			{
				v56 = d.DTRead32((fp + 92))
				bb = 180
			}
		case 182:
			{
				v62 = uint32((20 * v61))
				d.DTWrite32((fp + 64), uint32(int32(d.DTRead32((fp + 36)))))
				bb = 184
			}
		case 183:
			{
				v65 = int32(d.DTRead32((fp + 76)))
				v66 = int32((d.DTRead32((fp + 72)) & 15))
				v67 = int32((d.DTRead32((fp + 76)) + uint32(int32(d.DTRead32((fp + 32))))))
				d.DTWrite32((fp + 68), uint32((16 * v66)))
				d.DTWrite32((fp + 0), d.DTRead32((fp + 56)))
				d.DTWrite32((fp + 72), uint32(v66))
				d.DTWrite32(uint32((v59 + 7400)), 0)
				if v61 < (v61 + int32(d.DTRead32((fp + 36)))) {
					bb = 197
				} else {
					bb = 198
				}
			}
		case 184:
			{
				i = d.DTRead32((fp + 76))
				bb = 187
			}
		case 185:
			{
				if int32(d.DTRead32((fp + 64))) != 0 {
					bb = 184
				} else {
					bb = 186
				}
			}
		case 186:
			{
				bb = 183
			}
		case 187:
			{
				if int32(i) < int32(d.DTRead32((fp + 4))) {
					bb = 188
				} else {
					bb = 190
				}
			}
		case 188:
			{
				if d.DTRead32(v60) != 0 {
					bb = 191
				} else {
					bb = 192
				}
			}
		case 189:
			{
				i = (i + 1)
				bb = 187
			}
		case 190:
			{
				v62 = (v62 + 20)
				d.DTWrite32((fp + 64), uint32((int32(d.DTRead32((fp + 64))) - 1)))
				bb = 185
			}
		case 191:
			{
				if (v62 < 400) && (i < 20) {
					bb = 193
				} else {
					bb = 194
				}
			}
		case 192:
			{
				v60 = (v60 + 4)
				bb = 189
			}
		case 193:
			{
				v64 = int32(d.DTRead32(((uint32(v59) + (4 * (v62 + i))) + 3200)))
				if (v64 != (-1)) && (uint32((v64 - 5)) == d.DTRead32((fp + 100))) {
					bb = 195
				} else {
					bb = 196
				}
			}
		case 194:
			{
				bb = 192
			}
		case 195:
			{
				d.DTWrite32((fp + 72), d.DTRead32(v60))
				bb = 196
			}
		case 196:
			{
				bb = 194
			}
		case 197:
			{
				v68 = uint32((20 * v61))
				d.DTWrite32((fp + 64), uint32(int32(d.DTRead32((fp + 36)))))
				bb = 199
			}
		case 198:
			{
				if v66 != 15 {
					bb = 238
				} else {
					bb = 239
				}
			}
		case 199:
			{
				if 1 != 0 {
					bb = 200
				} else {
					bb = 201
				}
			}
		case 200:
			{
				if v65 >= v67 {
					bb = 202
				} else {
					bb = 203
				}
			}
		case 201:
			{
				bb = 198
			}
		case 202:
			{
				bb = 204
			}
		case 203:
			{
				bb = 206
			}
		case 204:
			{
				v68 = (v68 + 20)
				if !(func() int32 {
					var t6 int32 = (int32(d.DTRead32((fp + 64))) - 1)
					d.DTWrite32((fp + 64), uint32(t6))
					return t6
				}() != 0) {
					bb = 235
				} else {
					bb = 236
				}
			}
		case 205:
			{
				bb = 203
			}
		case 206:
			{
				if (int32(d.DTRead32((fp + 68))) & int32(d.DTRead32(d.DTRead32((fp + 0))))) == 0 {
					bb = 209
				} else {
					bb = 210
				}
			}
		case 207:
			{
				if v65 < int32((d.DTRead32((fp + 76)) + uint32(int32(d.DTRead32((fp + 32)))))) {
					bb = 206
				} else {
					bb = 208
				}
			}
		case 208:
			{
				v65 = int32(d.DTRead32((fp + 76)))
				bb = 204
			}
		case 209:
			{
				bb = 211
			}
		case 210:
			{
				if v68 >= 400 {
					bb = 213
				} else {
					bb = 214
				}
			}
		case 211:
			{
				v67 = int32((d.DTRead32((fp + 76)) + uint32(int32(d.DTRead32((fp + 32))))))
				v65 = (v65 + 1)
				d.DTWrite32((fp + 0), (d.DTRead32((fp + 0)) + 4))
				bb = 207
			}
		case 212:
			{
				bb = 210
			}
		case 213:
			{
				bb = 211
			}
		case 214:
			{
				if uint32(v65) >= 20 {
					bb = 216
				} else {
					bb = 217
				}
			}
		case 215:
			{
				bb = 214
			}
		case 216:
			{
				bb = 211
			}
		case 217:
			{
				v69 = (v68 + uint32(v65))
				if (v68 + uint32(v65)) == uint32(int32(d.DTRead32((fp + 24)))) {
					bb = 219
				} else {
					bb = 220
				}
			}
		case 218:
			{
				bb = 217
			}
		case 219:
			{
				bb = 211
			}
		case 220:
			{
				v70 = int32(d.DTRead32(((uint32(v59) + (4 * v69)) + 3200)))
				v71 = 0
				if int32(d.DTRead32((fp + 112))) != 0 {
					bb = 222
				} else {
					bb = 224
				}
			}
		case 221:
			{
				bb = 220
			}
		case 222:
			{
				if int32(d.DTRead32((fp + 112))) == 1 {
					bb = 225
				} else {
					bb = 226
				}
			}
		case 223:
			{
				d.DTWrite32(uint32((v59 + 7400)), uint32((int32(d.DTRead32(uint32((v59 + 7400)))) + 1)))
				if int32(v71) == 1 {
					bb = 233
				} else {
					bb = 234
				}
			}
		case 224:
			{
				d.DTWrite32(uint32(((v59 + (4 * int32(d.DTRead32(uint32((v59 + 7400)))))) + 6800)), uint32(int32(v69)))
				if (v70 != (-1)) && (uint32((v70 - 5)) == d.DTRead32((fp + 100))) {
					bb = 231
				} else {
					bb = 232
				}
			}
		case 225:
			{
				d.DTWrite32(uint32(((v59 + (4 * int32(d.DTRead32(uint32((v59 + 7400)))))) + 6800)), uint32(int32((v69 + 400))))
				if v70 > 4 {
					bb = 227
				} else {
					bb = 228
				}
			}
		case 226:
			{
				bb = 223
			}
		case 227:
			{
				bb = 229
			}
		case 228:
			{
				bb = 226
			}
		case 229:
			{
				v71 = 1
				bb = 232
			}
		case 230:
			{
				bb = 228
			}
		case 231:
			{
				d.DTWrite32(uint32(((v59 + (4 * int32(d.DTRead32(uint32((v59 + 7400)))))) + 6800)), uint32(int32((v69 + 400))))
				bb = 229
			}
		case 232:
			{
				bb = 223
			}
		case 233:
			{
				d.DTInvoke(0x10008fc0, DTContext{This: d.DTRead32((fp + 96)), A2: int32(d.DTRead32((fp + 84))), A3: (v70 - 5), A4: int32((fp + 116)), A5: int32((fp + 136))})
				bb = 234
			}
		case 234:
			{
				bb = 211
			}
		case 235:
			{
				v66 = int32(d.DTRead32((fp + 72)))
				bb = 201
			}
		case 236:
			{
				bb = 199
			}
		case 237:
			{
				bb = 236
			}
		case 238:
			{
				var t7 int32 = v66
				switch t7 {
				case 1:
					bb = 241
				case 2:
					bb = 242
				case 4:
					bb = 243
				case 8:
					bb = 244
				default:
					bb = 245
				}
			}
		case 239:
			{
				v72 = int32(d.DTRead32(uint32(((v59 + (4 * int32(d.DTRead32((fp + 24))))) + 1600))))
				if v72 == (-1) {
					bb = 253
				} else {
					bb = 254
				}
			}
		case 240:
			{
				bb = 251
			}
		case 241:
			{
				v72 = 0
				bb = 240
			}
		case 242:
			{
				v72 = 1
				bb = 240
			}
		case 243:
			{
				v72 = 2
				bb = 240
			}
		case 244:
			{
				v72 = 3
				bb = 240
			}
		case 245:
			{
				v72 = int32(d.DTRead32((fp + 112)))
				bb = 240
			}
		case 246:
			{
				bb = 242
			}
		case 247:
			{
				bb = 243
			}
		case 248:
			{
				bb = 244
			}
		case 249:
			{
				bb = 245
			}
		case 250:
			{
				bb = 240
			}
		case 251:
			{
				v77 = int32(d.DTRead32(uint32(((v59 + (4 * int32(d.DTRead32((fp + 24))))) + 1600))))
				if v77 == (-1) {
					bb = 280
				} else {
					bb = 281
				}
			}
		case 252:
			{
				bb = 239
			}
		case 253:
			{
				v72 = int32(d.DTRead32((fp + 108)))
				bb = 254
			}
		case 254:
			{
				v73 = (int32(d.DTRead32((fp + 44))) - int32(d.DTRead32((fp + 28))))
				v74 = (int32(d.DTRead32((fp + 48))) - int32(d.DTRead32((fp + 40))))
				v75 = dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 44))) - int32(d.DTRead32((fp + 28))))))
				v76 = dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 48))) - int32(d.DTRead32((fp + 40))))))
				if v76 != v75 {
					bb = 255
				} else {
					bb = 256
				}
			}
		case 255:
			{
				if v76 < v75 {
					bb = 257
				} else {
					bb = 258
				}
			}
		case 256:
			{
				if v72 != 0 {
					bb = 262
				} else {
					bb = 264
				}
			}
		case 257:
			{
				if v73 >= 0 {
					v72 = 2
				} else {
					v72 = 0
				}
				bb = 251
			}
		case 258:
			{
				bb = 260
			}
		case 259:
			{
				bb = 258
			}
		case 260:
			{
				if v74 >= 0 {
					v72 = 1
				} else {
					v72 = 3
				}
				bb = 251
			}
		case 261:
			{
				bb = 256
			}
		case 262:
			{
				if v72 == 1 {
					bb = 265
				} else {
					bb = 267
				}
			}
		case 263:
			{
				bb = 251
			}
		case 264:
			{
				if v73 > 0 {
					bb = 278
				} else {
					bb = 279
				}
			}
		case 265:
			{
				if v74 < 0 {
					bb = 268
				} else {
					bb = 269
				}
			}
		case 266:
			{
				bb = 263
			}
		case 267:
			{
				if v72 == 2 {
					bb = 270
				} else {
					bb = 271
				}
			}
		case 268:
			{
				if v73 >= 0 {
					v72 = 2
				} else {
					v72 = 0
				}
				bb = 269
			}
		case 269:
			{
				bb = 266
			}
		case 270:
			{
				if v73 >= 0 {
					bb = 272
				} else {
					bb = 273
				}
			}
		case 271:
			{
				if (v72 == 3) && (v74 > 0) {
					bb = 276
				} else {
					bb = 277
				}
			}
		case 272:
			{
				bb = 251
			}
		case 273:
			{
				bb = 260
			}
		case 274:
			{
				bb = 273
			}
		case 275:
			{
				bb = 271
			}
		case 276:
			{
				if v73 >= 0 {
					v72 = 2
				} else {
					v72 = 0
				}
				bb = 277
			}
		case 277:
			{
				bb = 266
			}
		case 278:
			{
				if v74 >= 0 {
					v72 = 1
				} else {
					v72 = 3
				}
				bb = 279
			}
		case 279:
			{
				bb = 263
			}
		case 280:
			{
				v77 = int32(d.DTRead32((fp + 108)))
				bb = 281
			}
		case 281:
			{
				if v72 == v77 {
					bb = 282
				} else {
					bb = 283
				}
			}
		case 282:
			{
				v72 = (-1)
				bb = 283
			}
		case 283:
			{
				v78 = d.DTRead32((fp + 104))
				d.DTWrite32((d.DTRead32((fp + 104)) + 1544), uint32(int32(d.DTRead32((fp + 40)))))
				d.DTWrite32((v78 + 1548), uint32(int32(d.DTRead32((fp + 28)))))
				d.DTWrite32((v78 + 1540), 2)
				d.DTWrite32((v78 + 1552), uint32(int32(d.DTRead32((fp + 24)))))
				d.DTWrite32((v78 + 1556), uint32(v72))
				return 0
			}
		case 284:
			{
				return 0
			}
		default:
			{
				panic("unreachable")
			}
		}
	}
}

// `sub_1000B5E0` (3000 bytes).
func (d *DTRuntime) DT0A0A0_f_1000b5e0(this uint32) int32 {
	var fp uint32 = d.DTEnter(1952)
	var r int32 = d.DT0A0A0_f_1000b5e0_body(fp, this)
	d.DTLeave(1952)
	return r
}

func (d *DTRuntime) DT0A0A0_f_1000b5e0_body(fp uint32, this uint32) int32 {
	var v1 uint32 = 0
	var v2 uint32 = 0
	var v3 int32 = 0
	var v4 uint32 = 0
	var v5 uint32 = 0
	var v6 int32 = 0
	var v7 int32 = 0
	var v8 uint32 = 0
	var v9 uint32 = 0
	var v10 int32 = 0
	var v11 uint32 = 0
	var v12 int32 = 0
	var v13 int32 = 0
	var v14 bool = false
	var v15 int32 = 0
	var v16 int32 = 0
	var v17 uint32 = 0
	var v18 int32 = 0
	var v19 uint32 = 0
	var v20 int32 = 0
	var v21 int32 = 0
	var v22 int32 = 0
	var v23 uint32 = 0
	var v24 int32 = 0
	var v25 int32 = 0
	var v26 uint32 = 0
	var v27 int32 = 0
	var v28 uint32 = 0
	var v29 uint32 = 0
	var v30 int32 = 0
	var v31 int32 = 0
	var v32 uint32 = 0
	var v33 int64 = 0
	var v34 int32 = 0
	var v35 int32 = 0
	var v36 int32 = 0
	var v37 int32 = 0
	var v38 int32 = 0
	var v39 int32 = 0
	var v40 uint32 = 0
	var v41 uint32 = 0
	var v42 int32 = 0
	var v43 bool = false
	var v44 uint32 = 0
	var v45 uint32 = 0
	var v46 uint32 = 0
	var v47 int32 = 0
	var v48 int32 = 0
	var v49 int32 = 0
	var v50 uint32 = 0
	var v51 int32 = 0
	var v52 int32 = 0
	var v53 int32 = 0
	var v54 uint32 = 0
	var v55 int32 = 0
	var v56 uint32 = 0
	var i uint32 = 0
	var v58 int32 = 0
	var v59 int32 = 0
	var v60 int32 = 0
	var v61 int32 = 0
	var v62 uint32 = 0
	var v63 uint32 = 0
	var v64 int32 = 0
	var v65 int8 = 0
	var v66 int32 = 0
	var v67 int32 = 0
	var v68 int32 = 0
	var v69 int32 = 0
	var v70 int32 = 0
	var v71 int32 = 0
	var v72 uint32 = 0
	var v74 uint32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v1 = d.DTRead32(this)
				d.DTWrite32((fp + 76), this)
				v2 = uint32(int32(d.DTRead32(v1)))
				d.DTWrite32((fp + 8), 9999)
				v3 = int32(d.DTRead32((v2 + 20)))
				v4 = uint32(int32(d.DTRead32((v2 + 12))))
				v5 = uint32(int32(d.DTRead32((v2 + 28))))
				d.DTWrite32((fp + 84), uint32(v3))
				d.DTWrite32((fp + 92), v5)
				d.DTWrite32((fp + 80), uint32((v3 + 4840)))
				d.DTWrite32((fp + 104), uint32(int32(d.DTRead32((v5 + 1388)))))
				v6 = int32(d.DTRead32((v4 + 2528)))
				v7 = int32(d.DTRead32((v4 + 2532)))
				d.DTWrite32((fp + 24), uint32(int32(v4)))
				d.DTWrite32((fp + 28), uint32(int32(d.DTRead32((v4 + (uint32(((179 * int32(d.DTRead32((fp + 104)))) + 95)) * 4))))))
				d.DTWrite32((fp + 16), uint32(int32(d.DTRead32((v4 + (uint32(((179 * int32(d.DTRead32((fp + 104)))) + 96)) * 4))))))
				d.DTWrite32((fp + 12), 0)
				d.DTWrite32((fp + 108), uint32(int32(d.DTRead32((v4 + (uint32(((179 * int32(d.DTRead32((fp + 104)))) + 97)) * 4))))))
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 32), (v4 + 3600))
				d.DTWrite32((fp + 0), 0)
				bb = 1
			}
		case 1:
			{
				if (int32(d.DTRead32(d.DTRead32((fp + 32)))) == 1) && (int32(d.DTRead32((d.DTRead32((fp + 32)) + 116))) != 99) {
					bb = 4
				} else {
					bb = 5
				}
			}
		case 2:
			{
				if v14 {
					bb = 1
				} else {
					bb = 3
				}
			}
		case 3:
			{
				d.DTWrite32((fp + 52), uint32(int32(d.DTRead32((v4 + (uint32(((39 * int32(d.DTRead32((fp + 4)))) + 931)) * 4))))))
				v15 = 0
				d.DTWrite32((fp + 48), uint32(int32(d.DTRead32((v4 + (uint32(((39 * int32(d.DTRead32((fp + 4)))) + 932)) * 4))))))
				v16 = int32(d.DTRead32(uint32((int32(d.DTRead32((fp + 84))) + 6440))))
				d.DTWrite32((fp + 20), 0)
				if v16 > 0 {
					bb = 14
				} else {
					bb = 15
				}
			}
		case 4:
			{
				if (dt0a0a0WrappingAbs(int32((v6 - int32(d.DTRead32((fp + 28)))))) + dt0a0a0WrappingAbs(int32((v7 - int32(d.DTRead32((fp + 16))))))) > 3 {
					bb = 6
				} else {
					bb = 8
				}
			}
		case 5:
			{
				v14 = ((int32(d.DTRead32((fp + 0))) + 1) < 20)
				d.DTWrite32((fp + 32), (d.DTRead32((fp + 32)) + 156))
				d.DTWrite32((fp + 0), uint32((int32(d.DTRead32((fp + 0))) + 1)))
				bb = 2
			}
		case 6:
			{
				v8 = uint32((dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 16))) - int32(d.DTRead32((d.DTRead32((fp + 32)) + 128)))))) + dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 28))) - int32(d.DTRead32((d.DTRead32((fp + 32)) + 124))))))))
				v10 = (v7 - int32(d.DTRead32((d.DTRead32((fp + 32)) + 128))))
				v9 = uint32(dt0a0a0WrappingAbs(int32((v6 - int32(d.DTRead32((d.DTRead32((fp + 32)) + 124)))))))
				bb = 7
			}
		case 7:
			{
				v11 = uint32(dt0a0a0WrappingAbs(int32(v10)))
				v12 = dt0a0a0WrappingAbs(int32(int32((v9 - v11))))
				v13 = int32((v8 + (6 * (v11 + v9))))
				if v13 >= int32(d.DTRead32((fp + 8))) {
					bb = 9
				} else {
					bb = 11
				}
			}
		case 8:
			{
				v8 = uint32((dt0a0a0WrappingAbs(int32((v7 - int32(d.DTRead32((d.DTRead32((fp + 32)) + 128)))))) + dt0a0a0WrappingAbs(int32((v6 - int32(d.DTRead32((d.DTRead32((fp + 32)) + 124))))))))
				v9 = uint32(dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 28))) - int32(d.DTRead32((d.DTRead32((fp + 32)) + 124)))))))
				v10 = (int32(d.DTRead32((fp + 16))) - int32(d.DTRead32((d.DTRead32((fp + 32)) + 128))))
				bb = 7
			}
		case 9:
			{
				if (v13 == int32(d.DTRead32((fp + 8)))) && (v12 < int32(d.DTRead32((fp + 12)))) {
					bb = 12
				} else {
					bb = 13
				}
			}
		case 10:
			{
				bb = 5
			}
		case 11:
			{
				d.DTWrite32((fp + 12), uint32(v12))
				d.DTWrite32((fp + 8), uint32(v13))
				d.DTWrite32((fp + 4), uint32(int32(d.DTRead32((fp + 0)))))
				bb = 10
			}
		case 12:
			{
				d.DTWrite32((fp + 12), uint32(v12))
				d.DTWrite32((fp + 4), uint32(int32(d.DTRead32((fp + 0)))))
				bb = 13
			}
		case 13:
			{
				bb = 10
			}
		case 14:
			{
				d.DTMemcpy((fp + 344), d.DTRead32((fp + 80)), uint32((4 * v16)))
				v15 = v16
				d.DTWrite32((fp + 20), uint32(v16))
				bb = 15
			}
		case 15:
			{
				d.DTWrite32((fp + 8), 9999)
				d.DTWrite32((fp + 12), 0)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 0), 0)
				if v15 > 0 {
					bb = 16
				} else {
					bb = 17
				}
			}
		case 16:
			{
				d.DTWrite32((fp + 56), (fp + 344))
				bb = 18
			}
		case 17:
			{
				d.DTWrite32((fp + 56), uint32(int32(d.DTRead32(((fp + 344) + (uint32(int32(d.DTRead32((fp + 4)))) * 4))))))
				d.DTWrite32((fp + 64), uint32(DTCremI32(int32(d.DTRead32((fp+56))), 20)))
				d.DTWrite32((fp + 32), uint32(DTCdivI32(int32(d.DTRead32((fp+56))), 20)))
				d.DTInvoke(0x100064e0, DTContext{This: d.DTRead32((fp + 76)), A2: int32((fp + 112)), A3: int32((fp + 132)), A4: int32(d.DTRead32((d.DTRead32((fp + 92)) + 1384))), A5: int32(d.DTRead32((fp + 104))), A6: 0})
				d.DTWrite32((fp + 88), uint32(int32(d.DTRead32((fp + 116)))))
				d.DTWrite32((fp + 100), uint32(int32(d.DTRead32((fp + 120)))))
				d.DTWrite32((fp + 60), uint32(int32(d.DTRead32((fp + 124)))))
				d.DTWrite32((fp + 96), uint32(int32(d.DTRead32((fp + 128)))))
				d.DTInvoke(0x10006940, DTContext{This: d.DTRead32((fp + 76)), A2: int32((fp + 68)), A3: int32(d.DTRead32((fp + 116))), A4: int32(d.DTRead32((fp + 120))), A5: int32(d.DTRead32((fp + 124))), A6: int32(d.DTRead32((fp + 128)))})
				d.DTWrite32((fp + 44), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 4), uint32(int32(d.DTRead32(d.DTRead32((fp + 68))))))
				v22 = int32(d.DTRead32((d.DTRead32((fp + 68)) + 8)))
				d.DTWrite32((fp + 72), uint32(int32(d.DTRead32((d.DTRead32((fp + 68)) + 4)))))
				d.DTWrite32((fp + 8), uint32(v22))
				d.DTWrite32((fp + 12), (d.DTRead32((fp + 68)) + 16))
				d.DTWrite32((fp + 20), uint32(int32(d.DTRead32((d.DTRead32((fp + 68)) + 12)))))
				v23 = uint32((int32(d.DTRead32((fp + 24))) + 3600))
				d.DTWrite32((fp + 52), (fp + 244))
				d.DTWrite32((fp + 48), (fp + 144))
				bb = 26
			}
		case 18:
			{
				v17 = uint32(dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 52))) - DTCremI32(int32(d.DTRead32(d.DTRead32((fp+56)))), 20)))))
				v18 = DTCdivI32(int32(d.DTRead32(d.DTRead32((fp + 56)))), (-20))
				v19 = uint32(dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 48))) + v18))))
				v20 = dt0a0a0WrappingAbs(int32(int32((v17 - v19))))
				v21 = int32((uint32((dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 28))) - DTCremI32(int32(d.DTRead32(d.DTRead32((fp+56)))), 20)))) + dt0a0a0WrappingAbs(int32((v18 + int32(d.DTRead32((fp + 16)))))))) + (6 * (v19 + v17))))
				if v21 >= int32(d.DTRead32((fp + 8))) {
					bb = 21
				} else {
					bb = 23
				}
			}
		case 19:
			{
				if v14 {
					bb = 18
				} else {
					bb = 20
				}
			}
		case 20:
			{
				bb = 17
			}
		case 21:
			{
				if (v21 == int32(d.DTRead32((fp + 8)))) && (v20 < int32(d.DTRead32((fp + 12)))) {
					bb = 24
				} else {
					bb = 25
				}
			}
		case 22:
			{
				v14 = (func() int32 {
					var t1 int32 = (int32(d.DTRead32((fp + 0))) + 1)
					d.DTWrite32((fp + 0), uint32(t1))
					return t1
				}() < int32(d.DTRead32((fp + 20))))
				d.DTWrite32((fp + 56), (d.DTRead32((fp + 56)) + 4))
				bb = 19
			}
		case 23:
			{
				d.DTWrite32((fp + 8), uint32(v21))
				d.DTWrite32((fp + 12), uint32(v20))
				d.DTWrite32((fp + 4), uint32(int32(d.DTRead32((fp + 0)))))
				bb = 22
			}
		case 24:
			{
				d.DTWrite32((fp + 12), uint32(v20))
				d.DTWrite32((fp + 4), uint32(int32(d.DTRead32((fp + 0)))))
				bb = 25
			}
		case 25:
			{
				bb = 22
			}
		case 26:
			{
				if (int32(d.DTRead32(v23)) == 1) && (int32(d.DTRead32((v23 + 116))) != 99) {
					bb = 29
				} else {
					bb = 30
				}
			}
		case 27:
			{
				if int32(d.DTRead32((fp + 0))) < 20 {
					bb = 26
				} else {
					bb = 28
				}
			}
		case 28:
			{
				if int32(d.DTRead32((fp + 44))) <= 0 {
					bb = 51
				} else {
					bb = 52
				}
			}
		case 29:
			{
				v24 = (int32(d.DTRead32((fp + 4))) + int32(d.DTRead32((v23 + 124))))
				v25 = (int32(d.DTRead32((fp + 72))) + int32(d.DTRead32((v23 + 128))))
				v26 = d.DTRead32((fp + 12))
				v27 = (v24 + int32(d.DTRead32((fp + 8))))
				d.DTWrite8((fp + 42), 0)
				d.DTWrite8((fp + 43), 0)
				v28 = uint32(v25)
				if v25 < (v25 + int32(d.DTRead32((fp + 20)))) {
					bb = 31
				} else {
					bb = 32
				}
			}
		case 30:
			{
				v23 = (v23 + 156)
				d.DTWrite32((fp + 0), uint32((int32(d.DTRead32((fp + 0))) + 1)))
				bb = 27
			}
		case 31:
			{
				bb = 33
			}
		case 32:
			{
				bb = 30
			}
		case 33:
			{
				v29 = uint32((int32(d.DTRead32((fp + 4))) + int32(d.DTRead32((v23 + 124)))))
				if v24 < v27 {
					bb = 36
				} else {
					bb = 37
				}
			}
		case 34:
			{
				if int32(v28) < (v25 + int32(d.DTRead32((fp + 20)))) {
					bb = 33
				} else {
					bb = 35
				}
			}
		case 35:
			{
				if int32(int8(d.DTRead8((fp + 42)))) == 1 {
					bb = 47
				} else {
					bb = 48
				}
			}
		case 36:
			{
				bb = 38
			}
		case 37:
			{
				v28 = (v28 + 1)
				bb = 34
			}
		case 38:
			{
				if int32(d.DTRead32(v26)) != 0 {
					bb = 41
				} else {
					bb = 42
				}
			}
		case 39:
			{
				if int32(v29) < v27 {
					bb = 38
				} else {
					bb = 40
				}
			}
		case 40:
			{
				bb = 37
			}
		case 41:
			{
				if (((v28 < 20) && (v29 < 20)) && (v29 == uint32(int32(d.DTRead32((fp + 64)))))) && (v28 == uint32(int32(d.DTRead32((fp + 32))))) {
					bb = 43
				} else {
					bb = 44
				}
			}
		case 42:
			{
				v26 = (v26 + 4)
				v29 = (v29 + 1)
				bb = 39
			}
		case 43:
			{
				d.DTWrite8((fp + 42), 1)
				if (v29 == uint32(int32(d.DTRead32((fp + 28))))) && (v28 == uint32(int32(d.DTRead32((fp + 16))))) {
					bb = 45
				} else {
					bb = 46
				}
			}
		case 44:
			{
				bb = 42
			}
		case 45:
			{
				d.DTWrite8((fp + 43), 1)
				bb = 46
			}
		case 46:
			{
				bb = 44
			}
		case 47:
			{
				d.DTWrite32(d.DTRead32((fp + 48)), uint32(int32(d.DTRead32((fp + 0)))))
				d.DTWrite32((fp + 44), uint32((int32(d.DTRead32((fp + 44))) + 1)))
				d.DTWrite32((fp + 48), (d.DTRead32((fp + 48)) + 4))
				bb = 48
			}
		case 48:
			{
				if int32(int8(d.DTRead8((fp + 43)))) == 1 {
					bb = 49
				} else {
					bb = 50
				}
			}
		case 49:
			{
				{
					a0 := func() uint32 {
						var t2 uint32 = d.DTRead32((fp + 52))
						d.DTWrite32((fp + 52), (t2 + 4))
						return t2
					}()
					var a1 uint32 = uint32(int32(d.DTRead32((fp + 0))))
					d.DTWrite32(a0, a1)
				}
				bb = 50
			}
		case 50:
			{
				bb = 32
			}
		case 51:
			{
				v74 = d.DTRead32((fp + 92))
				d.DTWrite32((d.DTRead32((fp + 92)) + 1544), uint32(int32(d.DTRead32((fp + 64)))))
				d.DTWrite32((v74 + 1540), 2)
				d.DTWrite32((v74 + 1548), uint32(int32(d.DTRead32((fp + 32)))))
				d.DTWrite32((v74 + 1552), uint32(int32(d.DTRead32((fp + 56)))))
				d.DTWrite32((v74 + 1556), uint32(4294967295))
				return 0
			}
		case 52:
			{
				v30 = 0
				v31 = 9999
				d.DTWrite32((fp + 48), 0)
				v32 = (fp + 144)
				bb = 54
			}
		case 53:
			{
				bb = 52
			}
		case 54:
			{
				v33 = int64((int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 24))) + (156 * int32(d.DTRead32(v32)))) + 3724)))) - int32(d.DTRead32((fp + 28)))))
				v34 = int32((((int64(uint32((uint64(v33) >> 32))) ^ v33) - int64(uint32((uint64(v33) >> 32)))) + int64(dt0a0a0WrappingAbs(int32((int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 24))) + (156 * int32(d.DTRead32(v32)))) + 3728)))) - int32(d.DTRead32((fp + 16)))))))))
				if v34 < v31 {
					bb = 57
				} else {
					bb = 58
				}
			}
		case 55:
			{
				if v30 < int32(d.DTRead32((fp + 44))) {
					bb = 54
				} else {
					bb = 56
				}
			}
		case 56:
			{
				d.DTWrite32((fp + 80), uint32(int32(d.DTRead32(((fp + 144) + (uint32(int32(d.DTRead32((fp + 48)))) * 4))))))
				v35 = int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 24))) + (156 * int32(d.DTRead32((fp + 80))))) + 3728))))
				d.DTWrite32((fp + 52), uint32(int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 24))) + (156 * int32(d.DTRead32((fp + 80))))) + 3724))))))
				d.DTWrite32((fp + 48), uint32(v35))
				if int32(d.DTRead32((fp + 88))) <= 0 {
					bb = 59
				} else {
					bb = 60
				}
			}
		case 57:
			{
				v31 = v34
				d.DTWrite32((fp + 48), uint32(v30))
				bb = 58
			}
		case 58:
			{
				v30 = (v30 + 1)
				v32 = (v32 + 4)
				bb = 55
			}
		case 59:
			{
				v48 = DTCremI32(int32(d.DTRead32((fp + 56))), 20)
				v49 = DTCdivI32(int32(d.DTRead32((fp + 56))), 20)
				v53 = int32(d.DTRead32((fp + 84)))
				v52 = int32(d.DTRead32((fp + 72)))
				v51 = int32(d.DTRead32((fp + 4)))
				bb = 61
			}
		case 60:
			{
				d.DTWrite32((fp + 28), 9999)
				d.DTWrite32((fp + 8), 0)
				d.DTWrite32((fp + 68), d.DTRead32((d.DTRead32((fp + 76)) + (uint32((int32(d.DTRead32((fp + 88))) + 3)) * 4))))
				d.DTWrite32((fp + 12), 0)
				d.DTWrite32((fp + 16), (d.DTRead32((fp + 68)) + 16))
				v36 = (int32(d.DTRead32((fp + 32))) + int32(d.DTRead32((d.DTRead32((fp + 68)) + 4))))
				v37 = (int32(d.DTRead32((fp + 64))) + int32(d.DTRead32(d.DTRead32((fp + 68)))))
				v38 = (v37 + int32(d.DTRead32((d.DTRead32((fp + 68)) + 8))))
				v39 = (v36 + int32(d.DTRead32((d.DTRead32((fp + 68)) + 12))))
				d.DTWrite32((fp + 72), uint32(v37))
				d.DTWrite32((fp + 4), uint32(v38))
				d.DTWrite32((fp + 36), uint32(v39))
				if int32(d.DTRead32((fp + 100))) != 0 {
					bb = 63
				} else {
					bb = 64
				}
			}
		case 61:
			{
				d.DTWrite32((fp + 36), uint32((v48 + v51)))
				v54 = d.DTRead32((fp + 12))
				d.DTWrite32((fp + 4), uint32(((int32(d.DTRead32((fp + 8))) + v48) + v51)))
				v55 = (v52 + v49)
				if v55 < (v55 + int32(d.DTRead32((fp + 20)))) {
					bb = 127
				} else {
					bb = 128
				}
			}
		case 62:
			{
				bb = 60
			}
		case 63:
			{
				if int32(d.DTRead32((fp + 100))) != 2 {
					bb = 65
				} else {
					bb = 66
				}
			}
		case 64:
			{
				if v36 >= v39 {
					bb = 98
				} else {
					bb = 99
				}
			}
		case 65:
			{
				bb = 67
			}
		case 66:
			{
				d.DTWrite32((fp + 0), uint32(v36))
				if v36 >= v39 {
					bb = 69
				} else {
					bb = 70
				}
			}
		case 67:
			{
				v48 = DTCremI32(int32(d.DTRead32((fp + 12))), 20)
				v49 = DTCdivI32(int32(d.DTRead32((fp + 12))), 20)
				if int32(d.DTRead32((fp + 100))) != 0 {
					bb = 121
				} else {
					bb = 123
				}
			}
		case 68:
			{
				bb = 66
			}
		case 69:
			{
				bb = 67
			}
		case 70:
			{
				d.DTWrite32((fp + 44), uint32((20 * v36)))
				d.DTWrite32((fp + 24), uint32((v35 - v36)))
				bb = 72
			}
		case 71:
			{
				bb = 70
			}
		case 72:
			{
				if 1 != 0 {
					bb = 73
				} else {
					bb = 74
				}
			}
		case 73:
			{
				v44 = uint32(int32(d.DTRead32((fp + 72))))
				if int32(d.DTRead32((fp + 72))) < v38 {
					bb = 75
				} else {
					bb = 76
				}
			}
		case 74:
			{
				d.DTWrite32((fp + 20), uint32((int32(d.DTRead32((fp + 52))) - int32(d.DTRead32((fp + 72))))))
				bb = 82
			}
		case 75:
			{
				bb = 74
			}
		case 76:
			{
				bb = 78
			}
		case 77:
			{
				bb = 76
			}
		case 78:
			{
				v14 = (func() int32 {
					var t3 int32 = (int32(d.DTRead32((fp + 0))) + 1)
					d.DTWrite32((fp + 0), uint32(t3))
					return t3
				}() < int32(d.DTRead32((fp + 36))))
				d.DTWrite32((fp + 44), (d.DTRead32((fp + 44)) + 20))
				d.DTWrite32((fp + 24), uint32((int32(d.DTRead32((fp + 24))) - 1)))
				if !v14 {
					bb = 79
				} else {
					bb = 80
				}
			}
		case 79:
			{
				bb = 67
			}
		case 80:
			{
				bb = 72
			}
		case 81:
			{
				bb = 80
			}
		case 82:
			{
				if 1 != 0 {
					bb = 83
				} else {
					bb = 84
				}
			}
		case 83:
			{
				if (((!(int32(d.DTRead32(d.DTRead32((fp + 16)))) != 0)) || (d.DTRead32((fp + 44)) >= 400)) || (v44 >= 20)) || ((int32(d.DTRead32((fp + 0))) != v35) && (v44 != uint32(int32(d.DTRead32((fp + 52)))))) {
					bb = 85
				} else {
					bb = 86
				}
			}
		case 84:
			{
				bb = 64
			}
		case 85:
			{
				bb = 87
			}
		case 86:
			{
				v45 = uint32(dt0a0a0WrappingAbs(int32(int32(d.DTRead32((fp + 20))))))
				v46 = uint32(dt0a0a0WrappingAbs(int32(int32(d.DTRead32((fp + 24))))))
				v47 = dt0a0a0WrappingAbs(int32(int32((v45 - v46))))
				if int32((v46 + v45)) >= int32(d.DTRead32((fp + 28))) {
					bb = 89
				} else {
					bb = 91
				}
			}
		case 87:
			{
				v44 = (v44 + 1)
				d.DTWrite32((fp + 16), (d.DTRead32((fp + 16)) + 4))
				d.DTWrite32((fp + 20), uint32((int32(d.DTRead32((fp + 20))) - 1)))
				if int32(v44) >= v38 {
					bb = 95
				} else {
					bb = 96
				}
			}
		case 88:
			{
				bb = 86
			}
		case 89:
			{
				if ((v46 + v45) != uint32(int32(d.DTRead32((fp + 28))))) || (v47 >= int32(d.DTRead32((fp + 8)))) {
					bb = 92
				} else {
					bb = 93
				}
			}
		case 90:
			{
				d.DTWrite32((fp + 8), uint32(v47))
				d.DTWrite32((fp + 12), uint32(int32((d.DTRead32((fp + 44)) + v44))))
				bb = 87
			}
		case 91:
			{
				d.DTWrite32((fp + 28), uint32(int32((v46 + v45))))
				bb = 90
			}
		case 92:
			{
				bb = 87
			}
		case 93:
			{
				bb = 90
			}
		case 94:
			{
				bb = 93
			}
		case 95:
			{
				bb = 78
			}
		case 96:
			{
				bb = 82
			}
		case 97:
			{
				bb = 96
			}
		case 98:
			{
				bb = 67
			}
		case 99:
			{
				d.DTWrite32((fp + 0), uint32((20 * v36)))
				d.DTWrite32((fp + 36), uint32((v35 - v36)))
				d.DTWrite32((fp + 24), uint32((v39 - v36)))
				bb = 101
			}
		case 100:
			{
				bb = 99
			}
		case 101:
			{
				if v37 >= v38 {
					bb = 104
				} else {
					bb = 105
				}
			}
		case 102:
			{
				if !v43 {
					bb = 101
				} else {
					bb = 103
				}
			}
		case 103:
			{
				bb = 67
			}
		case 104:
			{
				bb = 106
			}
		case 105:
			{
				d.DTWrite32((fp + 20), uint32((int32(d.DTRead32((fp + 52))) - v37)))
				bb = 108
			}
		case 106:
			{
				v43 = (int32(d.DTRead32((fp + 24))) == 1)
				d.DTWrite32((fp + 0), (d.DTRead32((fp + 0)) + 20))
				d.DTWrite32((fp + 36), uint32((int32(d.DTRead32((fp + 36))) - 1)))
				d.DTWrite32((fp + 24), uint32((int32(d.DTRead32((fp + 24))) - 1)))
				bb = 102
			}
		case 107:
			{
				bb = 105
			}
		case 108:
			{
				if ((int32(d.DTRead32(d.DTRead32((fp + 16)))) != 0) && (d.DTRead32((fp + 0)) < 400)) && (uint32(v37) < 20) {
					bb = 111
				} else {
					bb = 112
				}
			}
		case 109:
			{
				if v37 < int32(d.DTRead32((fp + 4))) {
					bb = 108
				} else {
					bb = 110
				}
			}
		case 110:
			{
				v37 = int32(d.DTRead32((fp + 72)))
				v38 = int32(d.DTRead32((fp + 4)))
				bb = 106
			}
		case 111:
			{
				v40 = uint32(dt0a0a0WrappingAbs(int32(int32(d.DTRead32((fp + 20))))))
				v41 = uint32(dt0a0a0WrappingAbs(int32(int32(d.DTRead32((fp + 36))))))
				v42 = dt0a0a0WrappingAbs(int32(int32((v40 - v41))))
				if int32((v41 + v40)) < int32(d.DTRead32((fp + 28))) {
					bb = 113
				} else {
					bb = 114
				}
			}
		case 112:
			{
				bb = 116
			}
		case 113:
			{
				d.DTWrite32((fp + 28), uint32(int32((v41 + v40))))
				bb = 115
			}
		case 114:
			{
				if ((v41 + v40) == uint32(int32(d.DTRead32((fp + 28))))) && (v42 < int32(d.DTRead32((fp + 8)))) {
					bb = 118
				} else {
					bb = 119
				}
			}
		case 115:
			{
				d.DTWrite32((fp + 8), uint32(v42))
				d.DTWrite32((fp + 12), uint32(int32((d.DTRead32((fp + 0)) + uint32(v37)))))
				bb = 116
			}
		case 116:
			{
				v37 = (v37 + 1)
				d.DTWrite32((fp + 16), (d.DTRead32((fp + 16)) + 4))
				d.DTWrite32((fp + 20), uint32((int32(d.DTRead32((fp + 20))) - 1)))
				bb = 109
			}
		case 117:
			{
				bb = 114
			}
		case 118:
			{
				bb = 115
			}
		case 119:
			{
				bb = 112
			}
		case 120:
			{
				bb = 119
			}
		case 121:
			{
				if int32(d.DTRead32((fp + 100))) == 2 {
					bb = 124
				} else {
					bb = 126
				}
			}
		case 122:
			{
				v51 = int32(d.DTRead32(v50))
				v52 = int32(d.DTRead32((v50 + 4)))
				d.DTWrite32((fp + 8), uint32(int32(d.DTRead32((v50 + 8)))))
				d.DTWrite32((fp + 20), uint32(int32(d.DTRead32((v50 + 12)))))
				v53 = int32(d.DTRead32((fp + 84)))
				d.DTWrite32((fp + 12), (v50 + 16))
				bb = 61
			}
		case 123:
			{
				v50 = d.DTRead32((d.DTRead32((fp + 76)) + (uint32((int32(d.DTRead32((fp + 60))) + 3)) * 4)))
				d.DTWrite32((fp + 68), v50)
				bb = 122
			}
		case 124:
			{
				v50 = d.DTRead32((d.DTRead32((fp + 76)) + (uint32((int32(d.DTRead32((fp + 60))) + 18)) * 4)))
				d.DTWrite32((fp + 68), v50)
				bb = 125
			}
		case 125:
			{
				bb = 122
			}
		case 126:
			{
				v50 = d.DTRead32((fp + 68))
				bb = 125
			}
		case 127:
			{
				v56 = uint32((20 * v55))
				d.DTWrite32((fp + 60), uint32(int32(d.DTRead32((fp + 20)))))
				bb = 129
			}
		case 128:
			{
				v59 = int32(d.DTRead32((fp + 36)))
				v60 = (int32(d.DTRead32((fp + 24))) & 15)
				v61 = int32((d.DTRead32((fp + 36)) + uint32(int32(d.DTRead32((fp + 8))))))
				d.DTWrite32((fp + 88), uint32((16 * v60)))
				d.DTWrite32((fp + 16), d.DTRead32((fp + 12)))
				d.DTWrite32((fp + 24), uint32(v60))
				d.DTWrite32(uint32((v53 + 7400)), 0)
				if v55 < (v55 + int32(d.DTRead32((fp + 20)))) {
					bb = 142
				} else {
					bb = 143
				}
			}
		case 129:
			{
				i = d.DTRead32((fp + 36))
				bb = 132
			}
		case 130:
			{
				if int32(d.DTRead32((fp + 60))) != 0 {
					bb = 129
				} else {
					bb = 131
				}
			}
		case 131:
			{
				bb = 128
			}
		case 132:
			{
				if int32(i) < int32(d.DTRead32((fp + 4))) {
					bb = 133
				} else {
					bb = 135
				}
			}
		case 133:
			{
				if int32(d.DTRead32(v54)) != 0 {
					bb = 136
				} else {
					bb = 137
				}
			}
		case 134:
			{
				i = (i + 1)
				bb = 132
			}
		case 135:
			{
				v56 = (v56 + 20)
				d.DTWrite32((fp + 60), uint32((int32(d.DTRead32((fp + 60))) - 1)))
				bb = 130
			}
		case 136:
			{
				if (v56 < 400) && (i < 20) {
					bb = 138
				} else {
					bb = 139
				}
			}
		case 137:
			{
				v54 = (v54 + 4)
				bb = 134
			}
		case 138:
			{
				v58 = int32(d.DTRead32(((uint32(v53) + (4 * (i + v56))) + 3200)))
				if (v58 != (-1)) && (uint32((v58 - 5)) == d.DTRead32((fp + 80))) {
					bb = 140
				} else {
					bb = 141
				}
			}
		case 139:
			{
				bb = 137
			}
		case 140:
			{
				d.DTWrite32((fp + 24), uint32(int32(d.DTRead32(v54))))
				bb = 141
			}
		case 141:
			{
				bb = 139
			}
		case 142:
			{
				v62 = uint32((20 * v55))
				d.DTWrite32((fp + 60), uint32(int32(d.DTRead32((fp + 20)))))
				bb = 144
			}
		case 143:
			{
				if v60 != 15 {
					bb = 183
				} else {
					bb = 184
				}
			}
		case 144:
			{
				if 1 != 0 {
					bb = 145
				} else {
					bb = 146
				}
			}
		case 145:
			{
				if v59 >= v61 {
					bb = 147
				} else {
					bb = 148
				}
			}
		case 146:
			{
				bb = 143
			}
		case 147:
			{
				bb = 149
			}
		case 148:
			{
				bb = 151
			}
		case 149:
			{
				v62 = (v62 + 20)
				if !(func() int32 {
					var t4 int32 = (int32(d.DTRead32((fp + 60))) - 1)
					d.DTWrite32((fp + 60), uint32(t4))
					return t4
				}() != 0) {
					bb = 180
				} else {
					bb = 181
				}
			}
		case 150:
			{
				bb = 148
			}
		case 151:
			{
				if (int32(d.DTRead32((fp + 88))) & int32(d.DTRead32(d.DTRead32((fp + 16))))) == 0 {
					bb = 154
				} else {
					bb = 155
				}
			}
		case 152:
			{
				if v59 < int32((d.DTRead32((fp + 36)) + uint32(int32(d.DTRead32((fp + 8)))))) {
					bb = 151
				} else {
					bb = 153
				}
			}
		case 153:
			{
				v59 = int32(d.DTRead32((fp + 36)))
				bb = 149
			}
		case 154:
			{
				bb = 156
			}
		case 155:
			{
				if v62 >= 400 {
					bb = 158
				} else {
					bb = 159
				}
			}
		case 156:
			{
				v61 = int32((d.DTRead32((fp + 36)) + uint32(int32(d.DTRead32((fp + 8))))))
				v59 = (v59 + 1)
				d.DTWrite32((fp + 16), (d.DTRead32((fp + 16)) + 4))
				bb = 152
			}
		case 157:
			{
				bb = 155
			}
		case 158:
			{
				bb = 156
			}
		case 159:
			{
				if uint32(v59) >= 20 {
					bb = 161
				} else {
					bb = 162
				}
			}
		case 160:
			{
				bb = 159
			}
		case 161:
			{
				bb = 156
			}
		case 162:
			{
				v63 = (v62 + uint32(v59))
				if (v62 + uint32(v59)) == uint32(int32(d.DTRead32((fp + 56)))) {
					bb = 164
				} else {
					bb = 165
				}
			}
		case 163:
			{
				bb = 162
			}
		case 164:
			{
				bb = 156
			}
		case 165:
			{
				v64 = int32(d.DTRead32(((uint32(v53) + (4 * v63)) + 3200)))
				v65 = 0
				if int32(d.DTRead32((fp + 96))) != 0 {
					bb = 167
				} else {
					bb = 169
				}
			}
		case 166:
			{
				bb = 165
			}
		case 167:
			{
				if int32(d.DTRead32((fp + 96))) == 1 {
					bb = 170
				} else {
					bb = 171
				}
			}
		case 168:
			{
				d.DTWrite32(uint32((v53 + 7400)), uint32((int32(d.DTRead32(uint32((v53 + 7400)))) + 1)))
				if int32(v65) == 1 {
					bb = 178
				} else {
					bb = 179
				}
			}
		case 169:
			{
				d.DTWrite32(uint32(((v53 + (4 * int32(d.DTRead32(uint32((v53 + 7400)))))) + 6800)), uint32(int32(v63)))
				if (v64 != (-1)) && (uint32((v64 - 5)) == d.DTRead32((fp + 80))) {
					bb = 176
				} else {
					bb = 177
				}
			}
		case 170:
			{
				d.DTWrite32(uint32(((v53 + (4 * int32(d.DTRead32(uint32((v53 + 7400)))))) + 6800)), uint32(int32((v63 + 400))))
				if v64 > 4 {
					bb = 172
				} else {
					bb = 173
				}
			}
		case 171:
			{
				bb = 168
			}
		case 172:
			{
				bb = 174
			}
		case 173:
			{
				bb = 171
			}
		case 174:
			{
				v65 = 1
				bb = 177
			}
		case 175:
			{
				bb = 173
			}
		case 176:
			{
				d.DTWrite32(uint32(((v53 + (4 * int32(d.DTRead32(uint32((v53 + 7400)))))) + 6800)), uint32(int32((v63 + 400))))
				bb = 174
			}
		case 177:
			{
				bb = 168
			}
		case 178:
			{
				d.DTInvoke(0x10008fc0, DTContext{This: d.DTRead32((fp + 76)), A2: int32(d.DTRead32((fp + 104))), A3: (v64 - 5), A4: int32((fp + 112)), A5: int32((fp + 132))})
				bb = 179
			}
		case 179:
			{
				bb = 156
			}
		case 180:
			{
				v60 = int32(d.DTRead32((fp + 24)))
				bb = 146
			}
		case 181:
			{
				bb = 144
			}
		case 182:
			{
				bb = 181
			}
		case 183:
			{
				var t5 int32 = v60
				switch t5 {
				case 1:
					bb = 186
				case 2:
					bb = 187
				case 4:
					bb = 188
				case 8:
					bb = 189
				default:
					bb = 190
				}
			}
		case 184:
			{
				v66 = int32(d.DTRead32(uint32(((v53 + (4 * int32(d.DTRead32((fp + 56))))) + 1600))))
				if v66 == (-1) {
					bb = 198
				} else {
					bb = 199
				}
			}
		case 185:
			{
				bb = 196
			}
		case 186:
			{
				v66 = 0
				bb = 185
			}
		case 187:
			{
				v66 = 1
				bb = 185
			}
		case 188:
			{
				v66 = 2
				bb = 185
			}
		case 189:
			{
				v66 = 3
				bb = 185
			}
		case 190:
			{
				v66 = int32(d.DTRead32((fp + 96)))
				bb = 185
			}
		case 191:
			{
				bb = 187
			}
		case 192:
			{
				bb = 188
			}
		case 193:
			{
				bb = 189
			}
		case 194:
			{
				bb = 190
			}
		case 195:
			{
				bb = 185
			}
		case 196:
			{
				v71 = int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 84))) + (4 * int32(d.DTRead32((fp + 56))))) + 1600))))
				if v71 == (-1) {
					bb = 225
				} else {
					bb = 226
				}
			}
		case 197:
			{
				bb = 184
			}
		case 198:
			{
				v66 = int32(d.DTRead32((fp + 108)))
				bb = 199
			}
		case 199:
			{
				v67 = (int32(d.DTRead32((fp + 48))) - int32(d.DTRead32((fp + 32))))
				v68 = (int32(d.DTRead32((fp + 52))) - int32(d.DTRead32((fp + 64))))
				v69 = dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 48))) - int32(d.DTRead32((fp + 32))))))
				v70 = dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 52))) - int32(d.DTRead32((fp + 64))))))
				if v70 != v69 {
					bb = 200
				} else {
					bb = 201
				}
			}
		case 200:
			{
				if v70 < v69 {
					bb = 202
				} else {
					bb = 203
				}
			}
		case 201:
			{
				if v66 != 0 {
					bb = 207
				} else {
					bb = 209
				}
			}
		case 202:
			{
				if v67 >= 0 {
					v66 = 2
				} else {
					v66 = 0
				}
				bb = 196
			}
		case 203:
			{
				bb = 205
			}
		case 204:
			{
				bb = 203
			}
		case 205:
			{
				if v68 >= 0 {
					v66 = 1
				} else {
					v66 = 3
				}
				bb = 196
			}
		case 206:
			{
				bb = 201
			}
		case 207:
			{
				if v66 == 1 {
					bb = 210
				} else {
					bb = 212
				}
			}
		case 208:
			{
				bb = 196
			}
		case 209:
			{
				if v67 > 0 {
					bb = 223
				} else {
					bb = 224
				}
			}
		case 210:
			{
				if v68 < 0 {
					bb = 213
				} else {
					bb = 214
				}
			}
		case 211:
			{
				bb = 208
			}
		case 212:
			{
				if v66 == 2 {
					bb = 215
				} else {
					bb = 216
				}
			}
		case 213:
			{
				if v67 >= 0 {
					v66 = 2
				} else {
					v66 = 0
				}
				bb = 214
			}
		case 214:
			{
				bb = 211
			}
		case 215:
			{
				if v67 >= 0 {
					bb = 217
				} else {
					bb = 218
				}
			}
		case 216:
			{
				if (v66 == 3) && (v68 > 0) {
					bb = 221
				} else {
					bb = 222
				}
			}
		case 217:
			{
				bb = 196
			}
		case 218:
			{
				bb = 205
			}
		case 219:
			{
				bb = 218
			}
		case 220:
			{
				bb = 216
			}
		case 221:
			{
				if v67 >= 0 {
					v66 = 2
				} else {
					v66 = 0
				}
				bb = 222
			}
		case 222:
			{
				bb = 211
			}
		case 223:
			{
				if v68 >= 0 {
					v66 = 1
				} else {
					v66 = 3
				}
				bb = 224
			}
		case 224:
			{
				bb = 208
			}
		case 225:
			{
				v71 = int32(d.DTRead32((fp + 108)))
				bb = 226
			}
		case 226:
			{
				if v66 == v71 {
					bb = 227
				} else {
					bb = 228
				}
			}
		case 227:
			{
				v66 = (-1)
				bb = 228
			}
		case 228:
			{
				v72 = d.DTRead32((fp + 92))
				d.DTWrite32((d.DTRead32((fp + 92)) + 1544), uint32(int32(d.DTRead32((fp + 64)))))
				d.DTWrite32((v72 + 1548), uint32(int32(d.DTRead32((fp + 32)))))
				d.DTWrite32((v72 + 1540), 2)
				d.DTWrite32((v72 + 1552), uint32(int32(d.DTRead32((fp + 56)))))
				d.DTWrite32((v72 + 1556), uint32(v66))
				return 0
			}
		case 229:
			{
				return 0
			}
		default:
			{
				panic("unreachable")
			}
		}
	}
}

// `sub_1000C1C0` (76 bytes).
func (d *DTRuntime) DT0A0A0_f_1000c1c0(this uint32) int32 {
	var v2 int32 = 0
	var v3 int32 = 0
	v2 = int32(d.DTRead32(uint32((int32(d.DTRead32(d.DTRead32(this))) + 28))))
	d.DTInvoke(0x10006420, DTContext{This: this})
	v3 = int32(d.DTRead32(uint32((v2 + 1404))))
	if v3 != 0 {
		if v3 == 1 {
			d.DTWrite32(uint32((v2 + 1048)), 1)
			d.DTWrite32(uint32((v2 + 1404)), 99)
		}
		return 0
	} else {
		d.DT0A0A0_f_1000c210(this)
		d.DTWrite32(uint32((v2 + 1404)), 1)
		return 0
	}
	return 0
}

// `sub_1000C210` (791 bytes).
func (d *DTRuntime) DT0A0A0_f_1000c210(this uint32) int32 {
	var fp uint32 = d.DTEnter(1856)
	var r int32 = d.DT0A0A0_f_1000c210_body(fp, this)
	d.DTLeave(1856)
	return r
}

func (d *DTRuntime) DT0A0A0_f_1000c210_body(fp uint32, this uint32) int32 {
	var v1 uint32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 int32 = 0
	var v7 int32 = 0
	var v8 uint32 = 0
	var i int32 = 0
	var v10 int32 = 0
	var v11 int64 = 0
	var v12 int32 = 0
	var k int32 = 0
	var v14 int32 = 0
	var v15 int32 = 0
	var v16 int32 = 0
	var v17 int32 = 0
	var v18 int32 = 0
	var v19 int32 = 0
	var v20 int32 = 0
	var v21 uint32 = 0
	var v22 int32 = 0
	var v23 uint32 = 0
	var v24 int32 = 0
	var v25 uint32 = 0
	var v26 uint32 = 0
	var v27 int32 = 0
	v1 = uint32(int32(d.DTRead32(d.DTRead32(this))))
	v2 = (fp + 152)
	v3 = uint32(int32(d.DTRead32((v1 + 28))))
	v4 = int32(d.DTRead32((v1 + 12)))
	d.DTWrite32((fp + 16), uint32(int32(d.DTRead32((v1 + 20)))))
	v5 = int32(d.DTRead32((v3 + 1388)))
	d.DTWrite32((fp + 48), uint32(v4))
	d.DTWrite32((fp + 40), v3)
	v6 = int32(d.DTRead32(uint32(((v4 + (716 * v5)) + 384))))
	d.DTWrite32((fp + 36), uint32(v6))
	d.DTWrite32((fp + 24), uint32(int32(d.DTRead32(uint32(((v4 + (716 * v5)) + 380))))))
	v7 = 0
	v8 = uint32((v4 + 3600))
	i = 0
lbl1:
	for {
		if !(i < 20) {
			break lbl1
		}
		if (int32(d.DTRead32(v8)) == 1) && (int32(d.DTRead32((v8 + 116))) != 99) {
			d.DTWrite32(v2, uint32(i))
			v7 = (v7 + 1)
			v2 = (v2 + 4)
		}
		v8 = (v8 + 156)
		i = (i + 1)
	}
	v10 = 0
	d.DTWrite32((fp + 4), uint32(v7))
	if v7 > 0 {
	lbl2:
		for {
			v11 = int64((int32(d.DTRead32(uint32(((v4 + (156 * int32(d.DTRead32(((fp + 152) + (uint32(v10) * 4)))))) + 3728)))) - v6))
			d.DTWrite32(((fp + 52) + (uint32(v10) * 4)), uint32(int32(((int64(dt0a0a0WrappingAbs(int32((int32(d.DTRead32(uint32(((v4 + (156 * int32(d.DTRead32(((fp + 152) + (uint32(v10) * 4)))))) + 3724)))) - int32(d.DTRead32((fp + 24))))))) + (int64(uint32((uint64(v11) >> 32))) ^ v11)) - int64(uint32((uint64(v11) >> 32)))))))
			v10 = (v10 + 1)
			if !(v10 < int32(d.DTRead32((fp + 4)))) {
				break lbl2
			}
		}
		v7 = int32(d.DTRead32((fp + 4)))
	}
	v12 = (v7 - 1)
	d.DTWrite32((fp + 0), uint32((v7 - 1)))
lbl3:
	for {
		if !(v12 > 0) {
			break lbl3
		}
		k = 0
	lbl4:
		for {
			if !(k < v12) {
				break lbl4
			}
			v14 = int32(d.DTRead32(((fp + 52) + (uint32((k + 1)) * 4))))
			v15 = int32(d.DTRead32(((fp + 52) + (uint32(k) * 4))))
			if v14 < v15 {
				v16 = int32(d.DTRead32(((fp + 152) + (uint32(k) * 4))))
				d.DTWrite32(((fp + 152) + (uint32(k) * 4)), uint32(int32(d.DTRead32(((fp + 152) + (uint32((k + 1)) * 4))))))
				v12 = int32(d.DTRead32((fp + 0)))
				d.DTWrite32(((fp + 52) + (uint32(k) * 4)), uint32(v14))
				d.DTWrite32(((fp + 152) + (uint32((k + 1)) * 4)), uint32(v16))
				d.DTWrite32(((fp + 52) + (uint32((k + 1)) * 4)), uint32(v15))
			}
			k = (k + 1)
		}
		v12 = (v12 - 1)
		d.DTWrite32((fp + 0), uint32(v12))
	}
	if int32(d.DTRead32((fp + 52))) < 8 {
		d.DTWrite32((fp + 32), 0)
		v18 = int32(d.DTRead32(uint32((int32(d.DTRead32((fp + 16))) + 6440))))
		if v18 > 0 {
			d.DTWrite32((fp + 32), uint32(int32(d.DTRead32(uint32((int32(d.DTRead32((fp + 16))) + 6440))))))
			d.DTMemcpy((fp + 252), uint32((int32(d.DTRead32((fp + 16))) + 4840)), uint32((4 * v18)))
		}
		v19 = 0
		d.DTWrite32((fp + 12), uint32(4294967295))
		d.DTWrite32((fp + 20), 0)
		d.DTWrite32((fp + 0), 0)
		if int32(d.DTRead32((fp + 32))) > 0 {
			d.DTWrite32((fp + 8), (fp + 252))
		lbl5:
			for 1 != 0 {
				v20 = DTCremI32(int32(d.DTRead32(d.DTRead32((fp + 8)))), 20)
				d.DTWrite32((fp + 44), uint32(DTCdivI32(int32(d.DTRead32(d.DTRead32((fp+8)))), 20)))
				v21 = uint32(dt0a0a0WrappingAbs(int32((v6 - int32(d.DTRead32((fp + 44)))))))
				v22 = 0
				d.DTWrite32((fp + 16), 0)
				v23 = (uint32(dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 24))) - v20)))) + v21)
				v24 = 0
				d.DTWrite32((fp + 28), 0)
				if int32(d.DTRead32((fp + 4))) > 0 {
				lbl6:
					for {
						if (!(v22 != 0)) || (int32(d.DTRead32(((fp + 52) + (uint32(v22) * 4)))) < 12) {
							v25 = uint32(dt0a0a0WrappingAbs(int32((int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 48))) + (156 * int32(d.DTRead32(((fp + 152) + (uint32(v22) * 4)))))) + 3724)))) - v20))))
							v26 = uint32(dt0a0a0WrappingAbs(int32((int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 48))) + (156 * int32(d.DTRead32(((fp + 152) + (uint32(v22) * 4)))))) + 3728)))) - int32(d.DTRead32((fp + 44)))))))
							d.DTWrite32((fp + 28), uint32(int32((uint32(int32(d.DTRead32((fp + 28)))) + (v26 + v25)))))
							d.DTWrite32((fp + 16), uint32((int32(d.DTRead32((fp + 16))) + dt0a0a0WrappingAbs(int32(int32((v25 - v26)))))))
						}
						v22 = (v22 + 1)
						if !(v22 < int32(d.DTRead32((fp + 4)))) {
							break lbl6
						}
					}
					v24 = int32(d.DTRead32((fp + 28)))
					v19 = int32(d.DTRead32((fp + 0)))
				}
				v27 = int32((v23 + uint32((6 * v24))))
				if int32(d.DTRead32((fp + 12))) < v27 {
					d.DTWrite32((fp + 12), uint32(v27))
					d.DTWrite32((fp + 20), uint32(v19))
				}
				d.DTWrite32((fp + 0), uint32(func() int32 {
					var t1 int32 = (v19 + 1)
					v19 = t1
					return t1
				}()))
				d.DTWrite32((fp + 8), (d.DTRead32((fp + 8)) + 4))
				if v19 >= int32(d.DTRead32((fp + 32))) {
					break lbl5
				}
				v6 = int32(d.DTRead32((fp + 36)))
			}
			v3 = d.DTRead32((fp + 40))
		}
		d.DTWrite32((v3 + 1540), 2)
		v17 = int32(d.DTRead32(((fp + 252) + (uint32(int32(d.DTRead32((fp + 20)))) * 4))))
		d.DTWrite32((v3 + 1544), uint32(DTCremI32(v17, 20)))
		d.DTWrite32((v3 + 1548), uint32(DTCdivI32(v17, 20)))
	} else {
		v17 = (int32(d.DTRead32((fp + 24))) + (20 * v6))
		d.DTWrite32((v3 + 1540), 2)
		d.DTWrite32((v3 + 1544), uint32(int32(d.DTRead32((fp + 24)))))
		d.DTWrite32((v3 + 1548), uint32(v6))
	}
	d.DTWrite32((v3 + 1552), uint32(v17))
	d.DTWrite32((v3 + 1556), uint32(4294967295))
	return 0
}

// `sub_1000C530` (76 bytes).
func (d *DTRuntime) DT0A0A0_f_1000c530(this uint32) int32 {
	var v2 int32 = 0
	var v3 int32 = 0
	v2 = int32(d.DTRead32(uint32((int32(d.DTRead32(d.DTRead32(this))) + 28))))
	d.DTInvoke(0x10006420, DTContext{This: this})
	v3 = int32(d.DTRead32(uint32((v2 + 1404))))
	if v3 != 0 {
		if v3 == 1 {
			d.DTWrite32(uint32((v2 + 1048)), 1)
			d.DTWrite32(uint32((v2 + 1404)), 99)
		}
		return 0
	} else {
		d.DT0A0A0_f_1000c580(this)
		d.DTWrite32(uint32((v2 + 1404)), 1)
		return 0
	}
	return 0
}

// `sub_1000C580` (37 bytes).
func (d *DTRuntime) DT0A0A0_f_1000c580(this uint32) int32 {
	var v2 int32 = 0
	v2 = int32(d.DTRead32(uint32((int32(d.DTRead32(d.DTRead32(this))) + 28))))
	d.DT0A0A0_f_1000c210(this)
	d.DT0A0A0_f_1000a3c0(this, int32(d.DTRead32(uint32((v2 + 1388)))))
	return 0
}

// `sub_1000C5B0` (125 bytes).
func (d *DTRuntime) DT0A0A0_f_1000c5b0(this uint32) int32 {
	var v1 uint32 = 0
	var v2 int32 = 0
	v1 = d.DTRead32(uint32((int32(d.DTRead32(d.DTRead32(this))) + 28)))
	d.DTInvoke(0x10006420, DTContext{This: this})
	v2 = int32(d.DTRead32((v1 + 1404)))
	if v2 != 0 {
		if v2 == 1 {
			d.DT0A0A0_f_1000c630(this, 0, 0)
			d.DTWrite32((v1 + 1404), 2)
			return 0
		} else {
			if v2 == 2 {
				d.DTWrite32((v1 + 1048), 1)
				d.DTWrite32((v1 + 1404), 99)
			}
			return 0
		}
	} else {
		d.DTWrite32((v1 + 1436), 1)
		d.DT0A0A0_f_1000c630(this, 1, 1)
		d.DTWrite32((v1 + 1404), 1)
		return 0
	}
	return 0
}

// `sub_1000C630` (2349 bytes).
func (d *DTRuntime) DT0A0A0_f_1000c630(this uint32, a2 int8, a3 int8) int32 {
	var fp uint32 = d.DTEnter(256)
	var r int32 = d.DT0A0A0_f_1000c630_body(fp, this, a2, a3)
	d.DTLeave(256)
	return r
}

func (d *DTRuntime) DT0A0A0_f_1000c630_body(fp uint32, this uint32, a2 int8, a3 int8) int32 {
	var v4 uint32 = 0
	var v5 int32 = 0
	var v6 int32 = 0
	var v7 int32 = 0
	var v8 uint32 = 0
	var v9 int32 = 0
	var v10 uint32 = 0
	var v11 int32 = 0
	var v12 uint32 = 0
	var v13 int32 = 0
	var v14 int32 = 0
	var v15 uint32 = 0
	var v16 uint32 = 0
	var v17 int32 = 0
	var v18 int32 = 0
	var v19 uint32 = 0
	var v20 int64 = 0
	var v21 int32 = 0
	var v22 int32 = 0
	var v23 int32 = 0
	var v24 int32 = 0
	var v25 int32 = 0
	var v26 int32 = 0
	var v27 uint32 = 0
	var v28 uint32 = 0
	var v29 int32 = 0
	var v30 bool = false
	var v31 uint32 = 0
	var v32 uint32 = 0
	var v33 uint32 = 0
	var v34 int32 = 0
	var v35 bool = false
	var v36 int32 = 0
	var v37 int32 = 0
	var v38 uint32 = 0
	var v39 int32 = 0
	var v40 int32 = 0
	var v41 int32 = 0
	var v42 uint32 = 0
	var v43 int32 = 0
	var v44 uint32 = 0
	var i uint32 = 0
	var v46 int32 = 0
	var v47 int32 = 0
	var v48 int32 = 0
	var v49 int32 = 0
	var v50 uint32 = 0
	var v51 uint32 = 0
	var v52 int32 = 0
	var v53 int8 = 0
	var v54 int32 = 0
	var v55 int32 = 0
	var v56 int32 = 0
	var v57 int32 = 0
	var v58 int32 = 0
	var v59 int32 = 0
	var v60 int32 = 0
	var v61 int32 = 0
	var v62 uint32 = 0
	var v63 int32 = 0
	var v64 uint32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				d.DTWrite32((fp + 76), this)
				v4 = uint32(int32(d.DTRead32(d.DTRead32(this))))
				v5 = int32(d.DTRead32((v4 + 12)))
				d.DTWrite32((fp + 48), uint32(int32(d.DTRead32((v4 + 20)))))
				d.DTWrite32((fp + 84), uint32(int32(d.DTRead32((v4 + 28)))))
				d.DTWrite32((fp + 60), uint32(v5))
				v6 = int32(d.DTRead32((d.DTRead32((fp + 84)) + 1388)))
				v7 = int32(d.DTRead32((d.DTRead32((fp + 84)) + 1384)))
				d.DTWrite32((fp + 92), uint32(v6))
				v8 = uint32((v5 + (716 * v6)))
				d.DTWrite32((fp + 56), uint32(int32(d.DTRead32((v8 + 380)))))
				d.DTWrite32((fp + 52), uint32(int32(d.DTRead32((v8 + 384)))))
				d.DTWrite32((fp + 100), uint32(int32(d.DTRead32((v8 + 388)))))
				d.DTWrite32((fp + 80), uint32((int32(d.DTRead32((fp + 56))) + (20 * int32(d.DTRead32((fp + 52)))))))
				if int32(a2) == 1 {
					bb = 1
				} else {
					bb = 3
				}
			}
		case 1:
			{
				d.DTInvoke(0x100064e0, DTContext{This: this, A2: int32((fp + 112)), A3: int32((fp + 132)), A4: v7, A5: v6, A6: 0})
				bb = 2
			}
		case 2:
			{
				if !(d.DTRead8((fp + 132)) != 0) {
					bb = 6
				} else {
					bb = 7
				}
			}
		case 3:
			{
				if !(a2 != 0) {
					bb = 4
				} else {
					bb = 5
				}
			}
		case 4:
			{
				d.DTInvoke(0x100064e0, DTContext{This: this, A2: int32((fp + 112)), A3: int32((fp + 132)), A4: v7, A5: v6, A6: 1})
				bb = 5
			}
		case 5:
			{
				bb = 2
			}
		case 6:
			{
				return 0
			}
		case 7:
			{
				d.DTWrite32((fp + 72), uint32(int32(d.DTRead32((fp + 124)))))
				d.DTWrite32((fp + 88), uint32(int32(d.DTRead32((fp + 120)))))
				d.DTWrite32((fp + 16), uint32(int32(d.DTRead32((fp + 116)))))
				d.DTWrite32((fp + 108), uint32(int32(d.DTRead32((fp + 128)))))
				d.DTInvoke(0x10006940, DTContext{This: this, A2: int32((fp + 64)), A3: int32(d.DTRead32((fp + 116))), A4: int32(d.DTRead32((fp + 120))), A5: int32(d.DTRead32((fp + 124))), A6: int32(d.DTRead32((fp + 128)))})
				d.DTWrite32((fp + 12), uint32(int32(d.DTRead32(d.DTRead32((fp + 64))))))
				v9 = int32(d.DTRead32((d.DTRead32((fp + 64)) + 8)))
				d.DTWrite32((fp + 68), uint32(int32(d.DTRead32((d.DTRead32((fp + 64)) + 4)))))
				d.DTWrite32((fp + 28), uint32(v9))
				d.DTWrite32((fp + 8), (d.DTRead32((fp + 64)) + 16))
				d.DTWrite32((fp + 40), 0)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 20), uint32(int32(d.DTRead32((d.DTRead32((fp + 64)) + 12)))))
				v10 = uint32((v5 + 3600))
				d.DTWrite32((fp + 36), uint32(int32((fp + 244))))
				d.DTWrite32((fp + 0), (fp + 144))
				bb = 9
			}
		case 8:
			{
				bb = 7
			}
		case 9:
			{
				if (int32(d.DTRead32(v10)) == 1) && (int32(d.DTRead32((v10 + 116))) != 99) {
					bb = 12
				} else {
					bb = 13
				}
			}
		case 10:
			{
				if int32(d.DTRead32((fp + 4))) < 20 {
					bb = 9
				} else {
					bb = 11
				}
			}
		case 11:
			{
				if int32(d.DTRead32((fp + 40))) <= 0 {
					bb = 30
				} else {
					bb = 31
				}
			}
		case 12:
			{
				v11 = (int32(d.DTRead32((fp + 12))) + int32(d.DTRead32((v10 + 124))))
				v12 = d.DTRead32((fp + 8))
				v13 = (int32(d.DTRead32((fp + 68))) + int32(d.DTRead32((v10 + 128))))
				v14 = (v11 + int32(d.DTRead32((fp + 28))))
				d.DTWrite8((fp + 35), 0)
				d.DTWrite32((fp + 44), uint32((v13 + int32(d.DTRead32((fp + 20))))))
				d.DTWrite8((fp + 27), 0)
				v15 = uint32(v13)
				if v13 < (v13 + int32(d.DTRead32((fp + 20)))) {
					bb = 14
				} else {
					bb = 15
				}
			}
		case 13:
			{
				v10 = (v10 + 156)
				d.DTWrite32((fp + 4), uint32((int32(d.DTRead32((fp + 4))) + 1)))
				bb = 10
			}
		case 14:
			{
				bb = 16
			}
		case 15:
			{
				bb = 13
			}
		case 16:
			{
				v16 = uint32((int32(d.DTRead32((fp + 12))) + int32(d.DTRead32((v10 + 124)))))
				if v11 < v14 {
					bb = 19
				} else {
					bb = 20
				}
			}
		case 17:
			{
				if int32(v15) < int32(d.DTRead32((fp + 44))) {
					bb = 16
				} else {
					bb = 18
				}
			}
		case 18:
			{
				if int32(int8(d.DTRead8((fp + 35)))) == 1 {
					bb = 26
				} else {
					bb = 27
				}
			}
		case 19:
			{
				bb = 21
			}
		case 20:
			{
				v15 = (v15 + 1)
				bb = 17
			}
		case 21:
			{
				if ((((int32(d.DTRead32(v12)) != 0) && (v15 < 20)) && (v16 < 20)) && (v16 == uint32(int32(d.DTRead32((fp + 56)))))) && (v15 == uint32(int32(d.DTRead32((fp + 52))))) {
					bb = 24
				} else {
					bb = 25
				}
			}
		case 22:
			{
				if int32(v16) < v14 {
					bb = 21
				} else {
					bb = 23
				}
			}
		case 23:
			{
				bb = 20
			}
		case 24:
			{
				d.DTWrite8((fp + 35), 1)
				d.DTWrite8((fp + 27), 1)
				bb = 25
			}
		case 25:
			{
				v12 = (v12 + 4)
				v16 = (v16 + 1)
				bb = 22
			}
		case 26:
			{
				d.DTWrite32(d.DTRead32((fp + 0)), uint32(int32(d.DTRead32((fp + 4)))))
				d.DTWrite32((fp + 40), uint32((int32(d.DTRead32((fp + 40))) + 1)))
				d.DTWrite32((fp + 0), (d.DTRead32((fp + 0)) + 4))
				bb = 27
			}
		case 27:
			{
				if int32(int8(d.DTRead8((fp + 27)))) == 1 {
					bb = 28
				} else {
					bb = 29
				}
			}
		case 28:
			{
				d.DTWrite32(uint32(int32(d.DTRead32((fp + 36)))), uint32(int32(d.DTRead32((fp + 4)))))
				d.DTWrite32((fp + 36), uint32((int32(d.DTRead32((fp + 36))) + 4)))
				bb = 29
			}
		case 29:
			{
				bb = 15
			}
		case 30:
			{
				v64 = d.DTRead32((fp + 84))
				d.DTWrite32((d.DTRead32((fp + 84)) + 1544), uint32(int32(d.DTRead32((fp + 56)))))
				d.DTWrite32((v64 + 1552), uint32(int32(d.DTRead32((fp + 80)))))
				d.DTWrite32((v64 + 1540), 1)
				d.DTWrite32((v64 + 1548), uint32(int32(d.DTRead32((fp + 52)))))
				d.DTWrite32((v64 + 1556), uint32(4294967295))
				v62 = v64
				bb = 32
			}
		case 31:
			{
				v17 = 0
				v18 = 9999
				d.DTWrite32((fp + 0), 0)
				v19 = (fp + 144)
				bb = 34
			}
		case 32:
			{
				if int32(a3) == 1 {
					bb = 208
				} else {
					bb = 209
				}
			}
		case 33:
			{
				bb = 31
			}
		case 34:
			{
				v20 = int64((int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 60))) + (156 * int32(d.DTRead32(v19)))) + 3724)))) - int32(d.DTRead32((fp + 56)))))
				v21 = int32((((int64(uint32((uint64(v20) >> 32))) ^ v20) - int64(uint32((uint64(v20) >> 32)))) + int64(dt0a0a0WrappingAbs(int32((int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 60))) + (156 * int32(d.DTRead32(v19)))) + 3728)))) - int32(d.DTRead32((fp + 52)))))))))
				if v21 < v18 {
					bb = 37
				} else {
					bb = 38
				}
			}
		case 35:
			{
				if v17 < int32(d.DTRead32((fp + 40))) {
					bb = 34
				} else {
					bb = 36
				}
			}
		case 36:
			{
				d.DTWrite32((fp + 96), uint32(int32(d.DTRead32(((fp + 144) + (uint32(int32(d.DTRead32((fp + 0)))) * 4))))))
				v22 = int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 60))) + (156 * int32(d.DTRead32((fp + 96))))) + 3728))))
				d.DTWrite32((fp + 104), uint32(v22))
				d.DTWrite32((fp + 60), uint32(int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 60))) + (156 * int32(d.DTRead32((fp + 96))))) + 3724))))))
				if int32(d.DTRead32((fp + 16))) <= 0 {
					bb = 39
				} else {
					bb = 40
				}
			}
		case 37:
			{
				v18 = v21
				d.DTWrite32((fp + 0), uint32(v17))
				bb = 38
			}
		case 38:
			{
				v17 = (v17 + 1)
				v19 = (v19 + 4)
				bb = 35
			}
		case 39:
			{
				v36 = int32(d.DTRead32((fp + 56)))
				v37 = int32(d.DTRead32((fp + 52)))
				v40 = int32(d.DTRead32((fp + 68)))
				v39 = int32(d.DTRead32((fp + 12)))
				bb = 41
			}
		case 40:
			{
				d.DTWrite32((fp + 20), 9999)
				d.DTWrite32((fp + 28), 0)
				d.DTWrite32((fp + 64), d.DTRead32((d.DTRead32((fp + 76)) + (uint32((int32(d.DTRead32((fp + 16))) + 3)) * 4))))
				d.DTWrite32((fp + 40), 0)
				d.DTWrite32((fp + 16), (d.DTRead32((fp + 64)) + 16))
				v23 = (int32(d.DTRead32((fp + 52))) + int32(d.DTRead32((d.DTRead32((fp + 64)) + 4))))
				v24 = (int32(d.DTRead32((fp + 56))) + int32(d.DTRead32(d.DTRead32((fp + 64)))))
				v25 = (v24 + int32(d.DTRead32((d.DTRead32((fp + 64)) + 8))))
				v26 = (v23 + int32(d.DTRead32((d.DTRead32((fp + 64)) + 12))))
				d.DTWrite32((fp + 68), uint32(v24))
				d.DTWrite32((fp + 12), uint32(v25))
				d.DTWrite32((fp + 44), uint32(v26))
				if int32(d.DTRead32((fp + 88))) != 0 {
					bb = 43
				} else {
					bb = 44
				}
			}
		case 41:
			{
				d.DTWrite32((fp + 0), uint32((v36 + v39)))
				v41 = int32(d.DTRead32((fp + 48)))
				v42 = d.DTRead32((fp + 8))
				d.DTWrite32((fp + 12), uint32(((int32(d.DTRead32((fp + 28))) + v36) + v39)))
				v43 = (v40 + v37)
				if v43 < (v43 + int32(d.DTRead32((fp + 20)))) {
					bb = 107
				} else {
					bb = 108
				}
			}
		case 42:
			{
				bb = 40
			}
		case 43:
			{
				if int32(d.DTRead32((fp + 88))) != 2 {
					bb = 45
				} else {
					bb = 46
				}
			}
		case 44:
			{
				if v23 >= v26 {
					bb = 78
				} else {
					bb = 79
				}
			}
		case 45:
			{
				bb = 47
			}
		case 46:
			{
				d.DTWrite32((fp + 4), uint32(v23))
				if v23 >= v26 {
					bb = 49
				} else {
					bb = 50
				}
			}
		case 47:
			{
				v36 = DTCremI32(int32(d.DTRead32((fp + 40))), 20)
				v37 = DTCdivI32(int32(d.DTRead32((fp + 40))), 20)
				if int32(d.DTRead32((fp + 88))) != 0 {
					bb = 101
				} else {
					bb = 103
				}
			}
		case 48:
			{
				bb = 46
			}
		case 49:
			{
				bb = 47
			}
		case 50:
			{
				d.DTWrite32((fp + 8), uint32((20 * v23)))
				d.DTWrite32((fp + 0), uint32((v22 - v23)))
				bb = 52
			}
		case 51:
			{
				bb = 50
			}
		case 52:
			{
				if 1 != 0 {
					bb = 53
				} else {
					bb = 54
				}
			}
		case 53:
			{
				v31 = uint32(int32(d.DTRead32((fp + 68))))
				if int32(d.DTRead32((fp + 68))) < v25 {
					bb = 55
				} else {
					bb = 56
				}
			}
		case 54:
			{
				d.DTWrite32((fp + 36), uint32((int32(d.DTRead32((fp + 60))) - int32(d.DTRead32((fp + 68))))))
				bb = 62
			}
		case 55:
			{
				bb = 54
			}
		case 56:
			{
				bb = 58
			}
		case 57:
			{
				bb = 56
			}
		case 58:
			{
				v35 = (func() int32 {
					var t1 int32 = (int32(d.DTRead32((fp + 4))) + 1)
					d.DTWrite32((fp + 4), uint32(t1))
					return t1
				}() < int32(d.DTRead32((fp + 44))))
				d.DTWrite32((fp + 8), (d.DTRead32((fp + 8)) + 20))
				d.DTWrite32((fp + 0), uint32((int32(d.DTRead32((fp + 0))) - 1)))
				if !v35 {
					bb = 59
				} else {
					bb = 60
				}
			}
		case 59:
			{
				bb = 47
			}
		case 60:
			{
				bb = 52
			}
		case 61:
			{
				bb = 60
			}
		case 62:
			{
				if 1 != 0 {
					bb = 63
				} else {
					bb = 64
				}
			}
		case 63:
			{
				if (((!(int32(d.DTRead32(d.DTRead32((fp + 16)))) != 0)) || (d.DTRead32((fp + 8)) >= 400)) || (v31 >= 20)) || ((int32(d.DTRead32((fp + 4))) != int32(d.DTRead32((fp + 104)))) && (v31 != uint32(int32(d.DTRead32((fp + 60)))))) {
					bb = 65
				} else {
					bb = 66
				}
			}
		case 64:
			{
				bb = 44
			}
		case 65:
			{
				bb = 67
			}
		case 66:
			{
				v32 = uint32(dt0a0a0WrappingAbs(int32(int32(d.DTRead32((fp + 36))))))
				v33 = uint32(dt0a0a0WrappingAbs(int32(int32(d.DTRead32((fp + 0))))))
				v34 = dt0a0a0WrappingAbs(int32(int32((v32 - v33))))
				if int32((v33 + v32)) >= int32(d.DTRead32((fp + 20))) {
					bb = 69
				} else {
					bb = 71
				}
			}
		case 67:
			{
				v31 = (v31 + 1)
				d.DTWrite32((fp + 16), (d.DTRead32((fp + 16)) + 4))
				d.DTWrite32((fp + 36), uint32((int32(d.DTRead32((fp + 36))) - 1)))
				if int32(v31) >= v25 {
					bb = 75
				} else {
					bb = 76
				}
			}
		case 68:
			{
				bb = 66
			}
		case 69:
			{
				if ((v33 + v32) != uint32(int32(d.DTRead32((fp + 20))))) || (v34 >= int32(d.DTRead32((fp + 28)))) {
					bb = 72
				} else {
					bb = 73
				}
			}
		case 70:
			{
				d.DTWrite32((fp + 28), uint32(v34))
				d.DTWrite32((fp + 40), uint32(int32((d.DTRead32((fp + 8)) + v31))))
				bb = 67
			}
		case 71:
			{
				d.DTWrite32((fp + 20), uint32(int32((v33 + v32))))
				bb = 70
			}
		case 72:
			{
				bb = 67
			}
		case 73:
			{
				bb = 70
			}
		case 74:
			{
				bb = 73
			}
		case 75:
			{
				bb = 58
			}
		case 76:
			{
				bb = 62
			}
		case 77:
			{
				bb = 76
			}
		case 78:
			{
				bb = 47
			}
		case 79:
			{
				d.DTWrite32((fp + 4), uint32((20 * v23)))
				d.DTWrite32((fp + 8), uint32((v22 - v23)))
				d.DTWrite32((fp + 0), uint32((v26 - v23)))
				bb = 81
			}
		case 80:
			{
				bb = 79
			}
		case 81:
			{
				if v24 >= v25 {
					bb = 84
				} else {
					bb = 85
				}
			}
		case 82:
			{
				if !v30 {
					bb = 81
				} else {
					bb = 83
				}
			}
		case 83:
			{
				bb = 47
			}
		case 84:
			{
				bb = 86
			}
		case 85:
			{
				d.DTWrite32((fp + 44), uint32((int32(d.DTRead32((fp + 60))) - v24)))
				bb = 88
			}
		case 86:
			{
				v30 = (int32(d.DTRead32((fp + 0))) == 1)
				d.DTWrite32((fp + 4), (d.DTRead32((fp + 4)) + 20))
				d.DTWrite32((fp + 8), uint32((int32(d.DTRead32((fp + 8))) - 1)))
				d.DTWrite32((fp + 0), uint32((int32(d.DTRead32((fp + 0))) - 1)))
				bb = 82
			}
		case 87:
			{
				bb = 85
			}
		case 88:
			{
				if ((int32(d.DTRead32(d.DTRead32((fp + 16)))) != 0) && (d.DTRead32((fp + 4)) < 400)) && (uint32(v24) < 20) {
					bb = 91
				} else {
					bb = 92
				}
			}
		case 89:
			{
				if v24 < int32(d.DTRead32((fp + 12))) {
					bb = 88
				} else {
					bb = 90
				}
			}
		case 90:
			{
				v24 = int32(d.DTRead32((fp + 68)))
				v25 = int32(d.DTRead32((fp + 12)))
				bb = 86
			}
		case 91:
			{
				v27 = uint32(dt0a0a0WrappingAbs(int32(int32(d.DTRead32((fp + 44))))))
				v28 = uint32(dt0a0a0WrappingAbs(int32(int32(d.DTRead32((fp + 8))))))
				v29 = dt0a0a0WrappingAbs(int32(int32((v27 - v28))))
				if int32((v28 + v27)) < int32(d.DTRead32((fp + 20))) {
					bb = 93
				} else {
					bb = 94
				}
			}
		case 92:
			{
				bb = 96
			}
		case 93:
			{
				d.DTWrite32((fp + 20), uint32(int32((v28 + v27))))
				bb = 95
			}
		case 94:
			{
				if ((v28 + v27) == uint32(int32(d.DTRead32((fp + 20))))) && (v29 < int32(d.DTRead32((fp + 28)))) {
					bb = 98
				} else {
					bb = 99
				}
			}
		case 95:
			{
				d.DTWrite32((fp + 28), uint32(v29))
				d.DTWrite32((fp + 40), uint32(int32((d.DTRead32((fp + 4)) + uint32(v24)))))
				bb = 96
			}
		case 96:
			{
				v24 = (v24 + 1)
				d.DTWrite32((fp + 16), (d.DTRead32((fp + 16)) + 4))
				d.DTWrite32((fp + 44), uint32((int32(d.DTRead32((fp + 44))) - 1)))
				bb = 89
			}
		case 97:
			{
				bb = 94
			}
		case 98:
			{
				bb = 95
			}
		case 99:
			{
				bb = 92
			}
		case 100:
			{
				bb = 99
			}
		case 101:
			{
				if int32(d.DTRead32((fp + 88))) == 2 {
					bb = 104
				} else {
					bb = 106
				}
			}
		case 102:
			{
				v39 = int32(d.DTRead32(v38))
				v40 = int32(d.DTRead32((v38 + 4)))
				d.DTWrite32((fp + 28), uint32(int32(d.DTRead32((v38 + 8)))))
				d.DTWrite32((fp + 20), uint32(int32(d.DTRead32((v38 + 12)))))
				d.DTWrite32((fp + 8), (v38 + 16))
				bb = 41
			}
		case 103:
			{
				v38 = d.DTRead32((d.DTRead32((fp + 76)) + (uint32((int32(d.DTRead32((fp + 72))) + 3)) * 4)))
				d.DTWrite32((fp + 64), v38)
				bb = 102
			}
		case 104:
			{
				v38 = d.DTRead32((d.DTRead32((fp + 76)) + (uint32((int32(d.DTRead32((fp + 72))) + 18)) * 4)))
				d.DTWrite32((fp + 64), v38)
				bb = 105
			}
		case 105:
			{
				bb = 102
			}
		case 106:
			{
				v38 = d.DTRead32((fp + 64))
				bb = 105
			}
		case 107:
			{
				v44 = uint32((20 * v43))
				d.DTWrite32((fp + 48), uint32(int32(d.DTRead32((fp + 20)))))
				bb = 109
			}
		case 108:
			{
				v47 = int32(d.DTRead32((fp + 0)))
				v48 = (int32(d.DTRead32((fp + 36))) & 15)
				v49 = int32((d.DTRead32((fp + 0)) + uint32(int32(d.DTRead32((fp + 28))))))
				d.DTWrite32((fp + 72), uint32((16 * v48)))
				d.DTWrite32((fp + 16), d.DTRead32((fp + 8)))
				d.DTWrite32((fp + 36), uint32(v48))
				d.DTWrite32(uint32((v41 + 7400)), 0)
				if v43 < (v43 + int32(d.DTRead32((fp + 20)))) {
					bb = 122
				} else {
					bb = 123
				}
			}
		case 109:
			{
				i = d.DTRead32((fp + 0))
				bb = 112
			}
		case 110:
			{
				if int32(d.DTRead32((fp + 48))) != 0 {
					bb = 109
				} else {
					bb = 111
				}
			}
		case 111:
			{
				bb = 108
			}
		case 112:
			{
				if int32(i) < int32(d.DTRead32((fp + 12))) {
					bb = 113
				} else {
					bb = 115
				}
			}
		case 113:
			{
				if int32(d.DTRead32(v42)) != 0 {
					bb = 116
				} else {
					bb = 117
				}
			}
		case 114:
			{
				i = (i + 1)
				bb = 112
			}
		case 115:
			{
				v44 = (v44 + 20)
				d.DTWrite32((fp + 48), uint32((int32(d.DTRead32((fp + 48))) - 1)))
				bb = 110
			}
		case 116:
			{
				if (v44 < 400) && (i < 20) {
					bb = 118
				} else {
					bb = 119
				}
			}
		case 117:
			{
				v42 = (v42 + 4)
				bb = 114
			}
		case 118:
			{
				v46 = int32(d.DTRead32(((uint32(v41) + (4 * (i + v44))) + 3200)))
				if (v46 != (-1)) && ((v46 - 5) == int32(d.DTRead32((fp + 96)))) {
					bb = 120
				} else {
					bb = 121
				}
			}
		case 119:
			{
				bb = 117
			}
		case 120:
			{
				d.DTWrite32((fp + 36), uint32(int32(d.DTRead32(v42))))
				bb = 121
			}
		case 121:
			{
				bb = 119
			}
		case 122:
			{
				v50 = uint32((20 * v43))
				d.DTWrite32((fp + 48), uint32(int32(d.DTRead32((fp + 20)))))
				bb = 124
			}
		case 123:
			{
				if v48 == 15 {
					bb = 163
				} else {
					bb = 165
				}
			}
		case 124:
			{
				if 1 != 0 {
					bb = 125
				} else {
					bb = 126
				}
			}
		case 125:
			{
				if v47 >= v49 {
					bb = 127
				} else {
					bb = 128
				}
			}
		case 126:
			{
				bb = 123
			}
		case 127:
			{
				bb = 129
			}
		case 128:
			{
				bb = 131
			}
		case 129:
			{
				v50 = (v50 + 20)
				if !(func() int32 {
					var t2 int32 = (int32(d.DTRead32((fp + 48))) - 1)
					d.DTWrite32((fp + 48), uint32(t2))
					return t2
				}() != 0) {
					bb = 160
				} else {
					bb = 161
				}
			}
		case 130:
			{
				bb = 128
			}
		case 131:
			{
				if (int32(d.DTRead32((fp + 72))) & int32(d.DTRead32(d.DTRead32((fp + 16))))) == 0 {
					bb = 134
				} else {
					bb = 135
				}
			}
		case 132:
			{
				if v47 < int32((d.DTRead32((fp + 0)) + uint32(int32(d.DTRead32((fp + 28)))))) {
					bb = 131
				} else {
					bb = 133
				}
			}
		case 133:
			{
				v47 = int32(d.DTRead32((fp + 0)))
				bb = 129
			}
		case 134:
			{
				bb = 136
			}
		case 135:
			{
				if v50 >= 400 {
					bb = 138
				} else {
					bb = 139
				}
			}
		case 136:
			{
				v49 = int32((d.DTRead32((fp + 0)) + uint32(int32(d.DTRead32((fp + 28))))))
				v47 = (v47 + 1)
				d.DTWrite32((fp + 16), (d.DTRead32((fp + 16)) + 4))
				bb = 132
			}
		case 137:
			{
				bb = 135
			}
		case 138:
			{
				bb = 136
			}
		case 139:
			{
				if uint32(v47) >= 20 {
					bb = 141
				} else {
					bb = 142
				}
			}
		case 140:
			{
				bb = 139
			}
		case 141:
			{
				bb = 136
			}
		case 142:
			{
				v51 = (v50 + uint32(v47))
				if (v50 + uint32(v47)) == uint32(int32(d.DTRead32((fp + 80)))) {
					bb = 144
				} else {
					bb = 145
				}
			}
		case 143:
			{
				bb = 142
			}
		case 144:
			{
				bb = 136
			}
		case 145:
			{
				v52 = int32(d.DTRead32(((uint32(v41) + (4 * v51)) + 3200)))
				v53 = 0
				if int32(d.DTRead32((fp + 108))) != 0 {
					bb = 147
				} else {
					bb = 149
				}
			}
		case 146:
			{
				bb = 145
			}
		case 147:
			{
				if int32(d.DTRead32((fp + 108))) == 1 {
					bb = 150
				} else {
					bb = 151
				}
			}
		case 148:
			{
				d.DTWrite32(uint32((v41 + 7400)), uint32((int32(d.DTRead32(uint32((v41 + 7400)))) + 1)))
				if int32(v53) == 1 {
					bb = 158
				} else {
					bb = 159
				}
			}
		case 149:
			{
				d.DTWrite32(uint32(((v41 + (4 * int32(d.DTRead32(uint32((v41 + 7400)))))) + 6800)), uint32(int32(v51)))
				if (v52 != (-1)) && ((v52 - 5) == int32(d.DTRead32((fp + 96)))) {
					bb = 156
				} else {
					bb = 157
				}
			}
		case 150:
			{
				d.DTWrite32(uint32(((v41 + (4 * int32(d.DTRead32(uint32((v41 + 7400)))))) + 6800)), uint32(int32((v51 + 400))))
				if v52 > 4 {
					bb = 152
				} else {
					bb = 153
				}
			}
		case 151:
			{
				bb = 148
			}
		case 152:
			{
				bb = 154
			}
		case 153:
			{
				bb = 151
			}
		case 154:
			{
				v53 = 1
				bb = 157
			}
		case 155:
			{
				bb = 153
			}
		case 156:
			{
				d.DTWrite32(uint32(((v41 + (4 * int32(d.DTRead32(uint32((v41 + 7400)))))) + 6800)), uint32(int32((v51 + 400))))
				bb = 154
			}
		case 157:
			{
				bb = 148
			}
		case 158:
			{
				d.DTInvoke(0x10008fc0, DTContext{This: d.DTRead32((fp + 76)), A2: int32(d.DTRead32((fp + 92))), A3: (v52 - 5), A4: int32((fp + 112)), A5: int32((fp + 132))})
				bb = 159
			}
		case 159:
			{
				bb = 136
			}
		case 160:
			{
				v48 = int32(d.DTRead32((fp + 36)))
				bb = 126
			}
		case 161:
			{
				bb = 124
			}
		case 162:
			{
				bb = 161
			}
		case 163:
			{
				v55 = (int32(d.DTRead32((fp + 104))) - int32(d.DTRead32((fp + 52))))
				v56 = (int32(d.DTRead32((fp + 60))) - int32(d.DTRead32((fp + 56))))
				v57 = dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 104))) - int32(d.DTRead32((fp + 52))))))
				v58 = dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 60))) - int32(d.DTRead32((fp + 56))))))
				if v58 != v57 {
					bb = 166
				} else {
					bb = 167
				}
			}
		case 164:
			{
				v62 = d.DTRead32((fp + 84))
				d.DTWrite32((d.DTRead32((fp + 84)) + 1544), uint32(int32(d.DTRead32((fp + 56)))))
				d.DTWrite32((v62 + 1548), uint32(int32(d.DTRead32((fp + 52)))))
				v63 = int32(d.DTRead32((fp + 80)))
				d.DTWrite32((v62 + 1540), 1)
				d.DTWrite32((v62 + 1552), uint32(v63))
				d.DTWrite32((v62 + 1556), uint32(v54))
				bb = 32
			}
		case 165:
			{
				var t3 int32 = v48
				switch t3 {
				case 1:
					bb = 196
				case 2:
					bb = 197
				case 4:
					bb = 198
				case 8:
					bb = 199
				default:
					bb = 200
				}
			}
		case 166:
			{
				if v58 >= v57 {
					bb = 168
				} else {
					bb = 170
				}
			}
		case 167:
			{
				if int32(d.DTRead32((fp + 100))) != 0 {
					bb = 173
				} else {
					bb = 175
				}
			}
		case 168:
			{
				if v56 >= 0 {
					v54 = 1
				} else {
					v54 = 3
				}
				bb = 169
			}
		case 169:
			{
				bb = 171
			}
		case 170:
			{
				v59 = (dt0a0a0BoolInt[int32]((v55 >= 0)) - 1)
				v59 = int32(int32(((uint32(v59) & 4294967040) | (uint32(uint8(uint8((v59 & 254)))) << 0))))
				v54 = (v59 + 2)
				bb = 169
			}
		case 171:
			{
				if v54 == int32(d.DTRead32((fp + 100))) {
					bb = 206
				} else {
					bb = 207
				}
			}
		case 172:
			{
				bb = 167
			}
		case 173:
			{
				if int32(d.DTRead32((fp + 100))) == 1 {
					bb = 176
				} else {
					bb = 178
				}
			}
		case 174:
			{
				bb = 164
			}
		case 175:
			{
				if v55 <= 0 {
					bb = 192
				} else {
					bb = 193
				}
			}
		case 176:
			{
				if v56 >= 0 {
					bb = 179
				} else {
					bb = 180
				}
			}
		case 177:
			{
				bb = 174
			}
		case 178:
			{
				if int32(d.DTRead32((fp + 100))) == 2 {
					bb = 183
				} else {
					bb = 185
				}
			}
		case 179:
			{
				bb = 181
			}
		case 180:
			{
				v60 = (dt0a0a0BoolInt[int32]((v55 >= 0)) - 1)
				v60 = int32(int32(((uint32(v60) & 4294967040) | (uint32(uint8(uint8((v60 & 254)))) << 0))))
				v54 = (v60 + 2)
				bb = 177
			}
		case 181:
			{
				v54 = (-1)
				bb = 207
			}
		case 182:
			{
				bb = 180
			}
		case 183:
			{
				if v55 >= 0 {
					bb = 186
				} else {
					bb = 187
				}
			}
		case 184:
			{
				bb = 177
			}
		case 185:
			{
				if (int32(d.DTRead32((fp + 100))) != 3) || (v56 <= 0) {
					bb = 189
				} else {
					bb = 190
				}
			}
		case 186:
			{
				bb = 181
			}
		case 187:
			{
				if v56 >= 0 {
					v54 = 1
				} else {
					v54 = 3
				}
				bb = 184
			}
		case 188:
			{
				bb = 187
			}
		case 189:
			{
				bb = 181
			}
		case 190:
			{
				v61 = (dt0a0a0BoolInt[int32]((v55 >= 0)) - 1)
				v61 = int32(int32(((uint32(v61) & 4294967040) | (uint32(uint8(uint8((v61 & 254)))) << 0))))
				v54 = (v61 + 2)
				bb = 184
			}
		case 191:
			{
				bb = 190
			}
		case 192:
			{
				bb = 181
			}
		case 193:
			{
				if v56 >= 0 {
					v54 = 1
				} else {
					v54 = 3
				}
				bb = 174
			}
		case 194:
			{
				bb = 193
			}
		case 195:
			{
				bb = 171
			}
		case 196:
			{
				v54 = 0
				bb = 195
			}
		case 197:
			{
				v54 = 1
				bb = 195
			}
		case 198:
			{
				v54 = 2
				bb = 195
			}
		case 199:
			{
				v54 = 3
				bb = 195
			}
		case 200:
			{
				v54 = int32(d.DTRead32((fp + 92)))
				bb = 195
			}
		case 201:
			{
				bb = 197
			}
		case 202:
			{
				bb = 198
			}
		case 203:
			{
				bb = 199
			}
		case 204:
			{
				bb = 200
			}
		case 205:
			{
				bb = 195
			}
		case 206:
			{
				bb = 181
			}
		case 207:
			{
				bb = 164
			}
		case 208:
			{
				d.DTWrite32((v62 + 1540), 2)
				return 0
			}
		case 209:
			{
				if !(a3 != 0) {
					bb = 211
				} else {
					bb = 212
				}
			}
		case 210:
			{
				bb = 209
			}
		case 211:
			{
				d.DTWrite32((v62 + 1540), 1)
				bb = 212
			}
		case 212:
			{
				return 0
			}
		case 213:
			{
				return 0
			}
		default:
			{
				panic("unreachable")
			}
		}
	}
}

// `sub_1000CF80` (137 bytes).
func (d *DTRuntime) DT0A0A0_f_1000cf80(this uint32) int32 {
	var fp uint32 = d.DTEnter(16)
	var r int32 = d.DT0A0A0_f_1000cf80_body(fp, this)
	d.DTLeave(16)
	return r
}

func (d *DTRuntime) DT0A0A0_f_1000cf80_body(fp uint32, this uint32) int32 {
	var v2 uint32 = 0
	var v3 int32 = 0
	v2 = d.DTRead32(uint32((int32(d.DTRead32(d.DTRead32(this))) + 28)))
	d.DTInvoke(0x10006420, DTContext{This: this})
	v3 = int32(d.DTRead32((v2 + 1404)))
	if v3 != 0 {
		if v3 == 1 {
			d.DT0A0A0_f_1000c630(this, 0, 0)
			d.DTWrite32((v2 + 1404), 2)
			return 0
		} else {
			if v3 == 2 {
				d.DTWrite32((v2 + 1404), 99)
			}
			return 0
		}
	} else {
		d.DTWrite32((v2 + 1440), 1)
		d.DT0A0A0_f_1000d010(this, (fp + 0))
		if int32(int8(d.DTRead8((fp + 0)))) == 1 {
			d.DTWrite32((v2 + 1444), 1)
			d.DTWrite32((v2 + 1048), 1)
		}
		d.DTWrite32((v2 + 1404), 1)
		return 0
	}
	return 0
}

// `sub_1000D010` (3741 bytes).
func (d *DTRuntime) DT0A0A0_f_1000d010(this uint32, a2 uint32) int32 {
	var fp uint32 = d.DTEnter(1952)
	var r int32 = d.DT0A0A0_f_1000d010_body(fp, this, a2)
	d.DTLeave(1952)
	return r
}

func (d *DTRuntime) DT0A0A0_f_1000d010_body(fp uint32, this uint32, a2 uint32) int32 {
	var v2 uint32 = 0
	var v3 int32 = 0
	var v4 uint32 = 0
	var v5 uint32 = 0
	var v6 int32 = 0
	var v7 uint32 = 0
	var i uint32 = 0
	var v9 bool = false
	var v10 int32 = 0
	var v11 uint32 = 0
	var v12 uint32 = 0
	var v13 int32 = 0
	var v14 int32 = 0
	var v15 int32 = 0
	var v16 int32 = 0
	var v17 int32 = 0
	var v18 int32 = 0
	var v19 uint32 = 0
	var v20 int32 = 0
	var v21 uint32 = 0
	var v22 int32 = 0
	var v23 int32 = 0
	var v24 bool = false
	var v25 int32 = 0
	var v26 int32 = 0
	var v27 int32 = 0
	var v28 int32 = 0
	var v29 int32 = 0
	var v30 uint32 = 0
	var v31 uint32 = 0
	var v32 uint32 = 0
	var v33 int32 = 0
	var j int32 = 0
	var v35 int32 = 0
	var v36 uint32 = 0
	var v37 uint32 = 0
	var v38 int32 = 0
	var v39 uint32 = 0
	var v40 int32 = 0
	var v41 int32 = 0
	var v42 uint32 = 0
	var v43 uint32 = 0
	var v44 int32 = 0
	var v45 int32 = 0
	var v46 uint32 = 0
	var v47 int64 = 0
	var v48 int32 = 0
	var v49 int32 = 0
	var v50 int32 = 0
	var v51 int32 = 0
	var v52 int32 = 0
	var v53 int32 = 0
	var v54 uint32 = 0
	var v55 uint32 = 0
	var v56 int32 = 0
	var v57 uint32 = 0
	var v58 uint32 = 0
	var v59 uint32 = 0
	var v60 int32 = 0
	var v61 int32 = 0
	var v62 int32 = 0
	var v63 uint32 = 0
	var v64 int32 = 0
	var v65 int32 = 0
	var v66 int32 = 0
	var v67 int32 = 0
	var v68 int32 = 0
	var v69 uint32 = 0
	var v70 uint32 = 0
	var v71 int32 = 0
	var v72 int32 = 0
	var v73 int32 = 0
	var v74 uint32 = 0
	var v75 uint32 = 0
	var v76 int8 = 0
	var v77 int32 = 0
	var v78 int32 = 0
	var v79 int32 = 0
	var v80 int32 = 0
	var v81 int32 = 0
	var v82 int32 = 0
	var v83 int32 = 0
	var v84 uint32 = 0
	var v86 uint32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v2 = uint32(int32(d.DTRead32(d.DTRead32(this))))
				d.DTWrite32((fp + 85), this)
				v3 = int32(d.DTRead32((v2 + 12)))
				d.DTWrite32((fp + 69), uint32(int32(d.DTRead32((v2 + 20)))))
				d.DTWrite32((fp + 105), uint32(int32(d.DTRead32((v2 + 28)))))
				d.DTWrite32((fp + 89), (d.DTRead32((fp + 69)) + 4840))
				d.DTWrite32((fp + 81), uint32(int32(d.DTRead32((d.DTRead32((fp + 105)) + 1384)))))
				d.DTWrite32((fp + 109), uint32(int32(d.DTRead32((d.DTRead32((fp + 105)) + 1388)))))
				d.DTWrite32((fp + 41), uint32(v3))
				d.DTWrite32((fp + 49), 20)
				d.DTWrite32((fp + 5), uint32(int32(d.DTRead32(uint32(((v3 + (716 * int32(d.DTRead32((fp + 109))))) + 380))))))
				d.DTWrite32((fp + 33), uint32(int32(d.DTRead32(uint32(((v3 + (716 * int32(d.DTRead32((fp + 109))))) + 384))))))
				d.DTWrite32((fp + 61), uint32((v3 + (716 * int32(d.DTRead32((fp + 109)))))))
				d.DTWrite32((fp + 101), uint32(int32(d.DTRead32(uint32((int32(d.DTRead32((fp + 61))) + 388))))))
				d.DTWrite32((fp + 77), d.DTRead32((this + 236)))
				d.DTWrite32((fp + 65), uint32(int32(d.DTRead32(d.DTRead32((fp + 77))))))
				d.DTWrite32((fp + 21), uint32(int32(d.DTRead32((d.DTRead32((fp + 77)) + 4)))))
				d.DTWrite32((fp + 1), uint32(int32(d.DTRead32((d.DTRead32((fp + 77)) + 8)))))
				d.DTWrite32((fp + 25), (d.DTRead32((fp + 77)) + 16))
				d.DTWrite32((fp + 9), uint32(int32(d.DTRead32((d.DTRead32((fp + 77)) + 12)))))
				d.DTMemset((fp + 345), uint8(0), 1600)
				d.DTWrite32((fp + 29), uint32((v3 + 3600)))
				bb = 1
			}
		case 1:
			{
				if (int32(d.DTRead32(d.DTRead32((fp + 29)))) == 1) && (int32(d.DTRead32((d.DTRead32((fp + 29)) + 116))) != 99) {
					bb = 4
				} else {
					bb = 5
				}
			}
		case 2:
			{
				if !v9 {
					bb = 1
				} else {
					bb = 3
				}
			}
		case 3:
			{
				d.DTWrite32((fp + 9), 9999)
				d.DTWrite32((fp + 1), 9999)
				d.DTWrite32((fp + 37), (fp + 345))
				v10 = 0
				d.DTWrite32((fp + 25), 1)
				d.DTWrite32((fp + 13), 0)
				d.DTWrite32((fp + 93), uint32(int32(((d.DTRead32((fp + 69)) + 3200) - (fp + 345)))))
				bb = 17
			}
		case 4:
			{
				v4 = d.DTRead32((fp + 25))
				v5 = uint32((int32(d.DTRead32((fp + 65))) + int32(d.DTRead32((d.DTRead32((fp + 29)) + 124)))))
				d.DTWrite32((fp + 73), v5)
				d.DTWrite32((fp + 97), uint32((int32(d.DTRead32((fp + 21))) + int32(d.DTRead32((d.DTRead32((fp + 29)) + 128))))))
				v6 = int32((v5 + uint32(int32(d.DTRead32((fp + 1))))))
				if int32(d.DTRead32((fp + 97))) < (int32(d.DTRead32((fp + 97))) + int32(d.DTRead32((fp + 9)))) {
					bb = 6
				} else {
					bb = 7
				}
			}
		case 5:
			{
				v9 = (int32(d.DTRead32((fp + 49))) == 1)
				d.DTWrite32((fp + 29), (d.DTRead32((fp + 29)) + 156))
				d.DTWrite32((fp + 49), uint32((int32(d.DTRead32((fp + 49))) - 1)))
				bb = 2
			}
		case 6:
			{
				v7 = uint32((20 * int32(d.DTRead32((fp + 97)))))
				d.DTWrite32((fp + 57), uint32(int32(d.DTRead32((fp + 9)))))
				bb = 8
			}
		case 7:
			{
				bb = 5
			}
		case 8:
			{
				i = v5
				bb = 11
			}
		case 9:
			{
				if int32(d.DTRead32((fp + 57))) != 0 {
					bb = 8
				} else {
					bb = 10
				}
			}
		case 10:
			{
				bb = 7
			}
		case 11:
			{
				if int32(i) < v6 {
					bb = 12
				} else {
					bb = 14
				}
			}
		case 12:
			{
				if ((int32(d.DTRead32(v4)) != 0) && (v7 < 400)) && (i < 20) {
					bb = 15
				} else {
					bb = 16
				}
			}
		case 13:
			{
				i = (i + 1)
				bb = 11
			}
		case 14:
			{
				v7 = (v7 + 20)
				d.DTWrite32((fp + 57), uint32((int32(d.DTRead32((fp + 57))) - 1)))
				bb = 9
			}
		case 15:
			{
				d.DTWrite32(((fp + 345) + (uint32(int32((v7 + i))) * 4)), uint32((int32(d.DTRead32(((fp + 345) + (uint32(int32((v7 + i))) * 4)))) + int32(d.DTRead32(v4)))))
				bb = 16
			}
		case 16:
			{
				v4 = (v4 + 4)
				bb = 13
			}
		case 17:
			{
				if int32(d.DTRead32((d.DTRead32((fp + 37)) + uint32(int32(d.DTRead32((fp + 93))))))) != (-1) {
					bb = 20
				} else {
					bb = 21
				}
			}
		case 18:
			{
				if v10 < 400 {
					bb = 17
				} else {
					bb = 19
				}
			}
		case 19:
			{
				v15 = DTCremI32(int32(d.DTRead32((fp + 13))), 20)
				v16 = 0
				v17 = DTCdivI32(int32(d.DTRead32((fp + 13))), 20)
				v18 = int32(d.DTRead32((d.DTRead32((fp + 69)) + 6440)))
				d.DTWrite32((fp + 29), uint32(DTCremI32(int32(d.DTRead32((fp+13))), 20)))
				d.DTWrite32((fp + 37), uint32(DTCdivI32(int32(d.DTRead32((fp+13))), 20)))
				d.DTWrite32((fp + 21), 0)
				if v18 > 0 {
					bb = 37
				} else {
					bb = 38
				}
			}
		case 20:
			{
				bb = 22
			}
		case 21:
			{
				v11 = uint32(dt0a0a0WrappingAbs(int32((DTCremI32(v10, 20) - int32(d.DTRead32((fp + 5)))))))
				v12 = uint32(dt0a0a0WrappingAbs(int32((DTCdivI32(v10, 20) - int32(d.DTRead32((fp + 33)))))))
				v13 = int32((v12 + v11))
				v14 = dt0a0a0WrappingAbs(int32(int32((v11 - v12))))
				if int32(d.DTRead32((fp + 25))) < int32(d.DTRead32(d.DTRead32((fp + 37)))) {
					bb = 24
				} else {
					bb = 25
				}
			}
		case 22:
			{
				v10 = (v10 + 1)
				d.DTWrite32((fp + 37), (d.DTRead32((fp + 37)) + 4))
				bb = 18
			}
		case 23:
			{
				bb = 21
			}
		case 24:
			{
				d.DTWrite32((fp + 25), uint32(int32(d.DTRead32(d.DTRead32((fp + 37))))))
				d.DTWrite32((fp + 9), uint32(int32((v12 + v11))))
				bb = 26
			}
		case 25:
			{
				if int32(d.DTRead32((fp + 25))) != int32(d.DTRead32(d.DTRead32((fp + 37)))) {
					bb = 28
				} else {
					bb = 29
				}
			}
		case 26:
			{
				d.DTWrite32((fp + 1), uint32(v14))
				d.DTWrite32((fp + 13), uint32(v10))
				bb = 22
			}
		case 27:
			{
				bb = 25
			}
		case 28:
			{
				bb = 22
			}
		case 29:
			{
				if v13 < int32(d.DTRead32((fp + 9))) {
					bb = 31
				} else {
					bb = 32
				}
			}
		case 30:
			{
				bb = 29
			}
		case 31:
			{
				d.DTWrite32((fp + 9), uint32(int32((v12 + v11))))
				bb = 26
			}
		case 32:
			{
				if (v13 == int32(d.DTRead32((fp + 9)))) && (v14 < int32(d.DTRead32((fp + 1)))) {
					bb = 34
				} else {
					bb = 35
				}
			}
		case 33:
			{
				bb = 32
			}
		case 34:
			{
				bb = 26
			}
		case 35:
			{
				bb = 22
			}
		case 36:
			{
				bb = 35
			}
		case 37:
			{
				d.DTMemcpy((fp + 345), d.DTRead32((fp + 89)), uint32((4 * v18)))
				v16 = v18
				d.DTWrite32((fp + 21), uint32(v18))
				bb = 38
			}
		case 38:
			{
				d.DTWrite32((fp + 9), 9999)
				d.DTWrite32((fp + 1), 0)
				d.DTWrite32((fp + 13), 0)
				d.DTWrite32((fp + 17), 0)
				if v16 > 0 {
					bb = 39
				} else {
					bb = 40
				}
			}
		case 39:
			{
				d.DTWrite32((fp + 57), (fp + 345))
				bb = 41
			}
		case 40:
			{
				d.DTWrite8((fp + 0), dt0a0a0BoolInt[uint8]((0 != 0)))
				d.DTWrite32((fp + 57), uint32(int32(d.DTRead32(((fp + 345) + (uint32(int32(d.DTRead32((fp + 13)))) * 4))))))
				d.DTWrite32((fp + 13), uint32(DTCremI32(int32(d.DTRead32((fp+57))), 20)))
				d.DTWrite32((fp + 45), uint32(DTCdivI32(int32(d.DTRead32((fp+57))), 20)))
				if v15 == DTCremI32(int32(d.DTRead32((fp+57))), 20) {
					bb = 49
				} else {
					bb = 50
				}
			}
		case 41:
			{
				v19 = uint32(dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 29))) - DTCremI32(int32(d.DTRead32(d.DTRead32((fp+57)))), 20)))))
				v20 = DTCdivI32(int32(d.DTRead32(d.DTRead32((fp + 57)))), (-20))
				v21 = uint32(dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 37))) + v20))))
				v22 = dt0a0a0WrappingAbs(int32(int32((v19 - v21))))
				v23 = int32((uint32((dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 5))) - DTCremI32(int32(d.DTRead32(d.DTRead32((fp+57)))), 20)))) + dt0a0a0WrappingAbs(int32((v20 + int32(d.DTRead32((fp + 33)))))))) + (6 * (v21 + v19))))
				if v23 >= int32(d.DTRead32((fp + 9))) {
					bb = 44
				} else {
					bb = 46
				}
			}
		case 42:
			{
				if v24 {
					bb = 41
				} else {
					bb = 43
				}
			}
		case 43:
			{
				v17 = int32(d.DTRead32((fp + 37)))
				v15 = int32(d.DTRead32((fp + 29)))
				bb = 40
			}
		case 44:
			{
				if (v23 == int32(d.DTRead32((fp + 9)))) && (v22 < int32(d.DTRead32((fp + 1)))) {
					bb = 47
				} else {
					bb = 48
				}
			}
		case 45:
			{
				v24 = (func() int32 {
					var t1 int32 = (int32(d.DTRead32((fp + 17))) + 1)
					d.DTWrite32((fp + 17), uint32(t1))
					return t1
				}() < int32(d.DTRead32((fp + 21))))
				d.DTWrite32((fp + 57), (d.DTRead32((fp + 57)) + 4))
				bb = 42
			}
		case 46:
			{
				d.DTWrite32((fp + 9), uint32(v23))
				d.DTWrite32((fp + 1), uint32(v22))
				d.DTWrite32((fp + 13), uint32(int32(d.DTRead32((fp + 17)))))
				bb = 45
			}
		case 47:
			{
				d.DTWrite32((fp + 1), uint32(v22))
				d.DTWrite32((fp + 13), uint32(int32(d.DTRead32((fp + 17)))))
				bb = 48
			}
		case 48:
			{
				bb = 45
			}
		case 49:
			{
				d.DTWrite8((fp + 0), dt0a0a0BoolInt[uint8]((v17 == DTCdivI32(int32(d.DTRead32((fp+57))), 20))))
				bb = 50
			}
		case 50:
			{
				v25 = int32(d.DTRead32(uint32((int32(d.DTRead32((fp + 61))) + 368))))
				if (dt0a0a0WrappingAbs(int32((v15 - int32(d.DTRead32((fp + 5)))))) + dt0a0a0WrappingAbs(int32((v17 - int32(d.DTRead32((fp + 33))))))) <= v25 {
					bb = 51
				} else {
					bb = 52
				}
			}
		case 51:
			{
				d.DTWrite8((fp + 0), dt0a0a0BoolInt[uint8]((1 != 0)))
				bb = 52
			}
		case 52:
			{
				if (int32(d.DTRead32((fp + 5))) == DTCremI32(int32(d.DTRead32((fp+57))), 20)) && (uint32(int32(d.DTRead32((fp + 33)))) == d.DTRead32((fp + 45))) {
					bb = 53
				} else {
					bb = 54
				}
			}
		case 53:
			{
				d.DTWrite8((fp + 0), dt0a0a0BoolInt[uint8]((1 != 0)))
				bb = 54
			}
		case 54:
			{
				v26 = int32((uint32(v17) - d.DTRead32((fp + 45))))
				v27 = (v15 - int32(d.DTRead32((fp + 13))))
				if (dt0a0a0WrappingAbs(int32((v15 - int32(d.DTRead32((fp + 13)))))) + dt0a0a0WrappingAbs(int32(int32((uint32(v17) - d.DTRead32((fp + 45))))))) > v25 {
					bb = 55
				} else {
					bb = 57
				}
			}
		case 55:
			{
				v32 = uint32(int32(d.DTRead32((fp + 97))))
				v31 = d.DTRead32((fp + 73))
				bb = 56
			}
		case 56:
			{
				v33 = DTCdivI32(int32(d.DTRead32((fp + 57))), 20)
				j = 0
				bb = 83
			}
		case 57:
			{
				if v27 >= 0 {
					bb = 58
				} else {
					bb = 60
				}
			}
		case 58:
			{
				if v27 <= 0 {
					bb = 61
				} else {
					bb = 63
				}
			}
		case 59:
			{
				if ((v30 < 20) && (d.DTRead32((fp + 45)) < 20)) && (int32(d.DTRead32((d.DTRead32((fp + 69)) + (uint32(int32((((20 * d.DTRead32((fp + 45))) + 800) + v30))) * 4)))) > 4) {
					bb = 73
				} else {
					bb = 74
				}
			}
		case 60:
			{
				if v26 >= 0 {
					bb = 70
				} else {
					bb = 72
				}
			}
		case 61:
			{
				v29 = DTCremI32(int32(d.DTRead32((fp + 57))), 20)
				if v26 >= 0 {
					bb = 64
				} else {
					bb = 66
				}
			}
		case 62:
			{
				bb = 59
			}
		case 63:
			{
				v29 = DTCremI32(int32(d.DTRead32((fp + 57))), 20)
				if v26 >= 0 {
					bb = 67
				} else {
					bb = 69
				}
			}
		case 64:
			{
				v28 = dt0a0a0BoolInt[int32]((v26 > 0))
				bb = 65
			}
		case 65:
			{
				v30 = uint32(DTCremI32(int32(d.DTRead32((fp + 57))), 20))
				bb = 62
			}
		case 66:
			{
				v28 = (-1)
				bb = 65
			}
		case 67:
			{
				v28 = dt0a0a0BoolInt[int32]((v26 > 0))
				bb = 68
			}
		case 68:
			{
				v30 = uint32((int32(d.DTRead32((fp + 13))) + 1))
				bb = 62
			}
		case 69:
			{
				v28 = (-1)
				bb = 68
			}
		case 70:
			{
				v28 = dt0a0a0BoolInt[int32]((v26 > 0))
				bb = 71
			}
		case 71:
			{
				v29 = DTCremI32(int32(d.DTRead32((fp + 57))), 20)
				v30 = uint32((int32(d.DTRead32((fp + 13))) - 1))
				bb = 59
			}
		case 72:
			{
				v28 = (-1)
				bb = 71
			}
		case 73:
			{
				d.DTWrite8((fp + 0), dt0a0a0BoolInt[uint8]((1 != 0)))
				bb = 74
			}
		case 74:
			{
				if v28 == (-1) {
					bb = 75
				} else {
					bb = 77
				}
			}
		case 75:
			{
				v31 = uint32(v29)
				v32 = (d.DTRead32((fp + 45)) - 1)
				bb = 76
			}
		case 76:
			{
				if ((v31 < 20) && (v32 < 20)) && (int32(d.DTRead32((d.DTRead32((fp + 69)) + (uint32(int32((((20 * v32) + 800) + v31))) * 4)))) > 4) {
					bb = 81
				} else {
					bb = 82
				}
			}
		case 77:
			{
				v31 = uint32(v29)
				if v28 != 0 {
					bb = 78
				} else {
					bb = 80
				}
			}
		case 78:
			{
				v32 = (d.DTRead32((fp + 45)) + 1)
				bb = 79
			}
		case 79:
			{
				bb = 76
			}
		case 80:
			{
				v32 = uint32(DTCdivI32(int32(d.DTRead32((fp + 57))), 20))
				bb = 79
			}
		case 81:
			{
				d.DTWrite8((fp + 0), dt0a0a0BoolInt[uint8]((1 != 0)))
				bb = 82
			}
		case 82:
			{
				bb = 56
			}
		case 83:
			{
				if j < 4 {
					bb = 84
				} else {
					bb = 86
				}
			}
		case 84:
			{
				var t2 int32 = j
				switch t2 {
				case 0:
					bb = 88
				case 1:
					bb = 89
				case 2:
					bb = 90
				case 3:
					bb = 91
				default:
					bb = 92
				}
			}
		case 85:
			{
				j = (j + 1)
				bb = 83
			}
		case 86:
			{
				v35 = int32(d.DTRead32((fp + 109)))
				v36 = d.DTRead32((fp + 85))
				d.DTWrite8(a2, dt0a0a0BoolInt[uint8]((d.DTRead8((fp + 0)) != 0)))
				d.DTInvoke(0x100064e0, DTContext{This: v36, A2: int32((fp + 113)), A3: int32((fp + 133)), A4: int32(d.DTRead32((fp + 81))), A5: v35, A6: 0})
				d.DTWrite32((fp + 81), uint32(int32(d.DTRead32((fp + 117)))))
				d.DTWrite32((fp + 97), uint32(int32(d.DTRead32((fp + 121)))))
				d.DTWrite32((fp + 61), uint32(int32(d.DTRead32((fp + 125)))))
				d.DTWrite32((fp + 93), uint32(int32(d.DTRead32((fp + 129)))))
				d.DTInvoke(0x10006940, DTContext{This: v36, A2: int32((fp + 77)), A3: int32(d.DTRead32((fp + 117))), A4: int32(d.DTRead32((fp + 121))), A5: int32(d.DTRead32((fp + 125))), A6: int32(d.DTRead32((fp + 129)))})
				d.DTWrite32((fp + 37), 0)
				d.DTWrite32((fp + 17), 0)
				d.DTWrite32((fp + 65), uint32(int32(d.DTRead32(d.DTRead32((fp + 77))))))
				d.DTWrite32((fp + 21), uint32(int32(d.DTRead32((d.DTRead32((fp + 77)) + 4)))))
				d.DTWrite32((fp + 1), uint32(int32(d.DTRead32((d.DTRead32((fp + 77)) + 8)))))
				d.DTWrite32((fp + 25), (d.DTRead32((fp + 77)) + 16))
				d.DTWrite32((fp + 9), uint32(int32(d.DTRead32((d.DTRead32((fp + 77)) + 12)))))
				v37 = uint32((int32(d.DTRead32((fp + 41))) + 3600))
				d.DTWrite32((fp + 29), (fp + 245))
				d.DTWrite32((fp + 73), (fp + 145))
				bb = 103
			}
		case 87:
			{
				if (v31 < 20) && (v32 < 20) {
					bb = 99
				} else {
					bb = 100
				}
			}
		case 88:
			{
				v31 = uint32(DTCremI32(int32(d.DTRead32((fp + 57))), 20))
				v32 = uint32((v33 - 1))
				bb = 87
			}
		case 89:
			{
				v31 = uint32((int32(d.DTRead32((fp + 13))) + 1))
				bb = 94
			}
		case 90:
			{
				v31 = uint32(DTCremI32(int32(d.DTRead32((fp + 57))), 20))
				v32 = uint32((v33 + 1))
				bb = 87
			}
		case 91:
			{
				v31 = uint32((int32(d.DTRead32((fp + 13))) - 1))
				bb = 94
			}
		case 92:
			{
				bb = 87
			}
		case 93:
			{
				bb = 89
			}
		case 94:
			{
				v32 = uint32(v33)
				bb = 87
			}
		case 95:
			{
				bb = 90
			}
		case 96:
			{
				bb = 91
			}
		case 97:
			{
				bb = 92
			}
		case 98:
			{
				bb = 87
			}
		case 99:
			{
				if int32(d.DTRead32((d.DTRead32((fp + 69)) + (uint32(int32((((20 * v32) + 800) + v31))) * 4)))) > 4 {
					bb = 101
				} else {
					bb = 102
				}
			}
		case 100:
			{
				bb = 85
			}
		case 101:
			{
				d.DTWrite8((fp + 0), dt0a0a0BoolInt[uint8]((1 != 0)))
				bb = 102
			}
		case 102:
			{
				v33 = DTCdivI32(int32(d.DTRead32((fp + 57))), 20)
				bb = 100
			}
		case 103:
			{
				if (int32(d.DTRead32(v37)) == 1) && (int32(d.DTRead32((v37 + 116))) != 99) {
					bb = 106
				} else {
					bb = 107
				}
			}
		case 104:
			{
				if int32(d.DTRead32((fp + 17))) < 20 {
					bb = 103
				} else {
					bb = 105
				}
			}
		case 105:
			{
				if int32(d.DTRead32((fp + 37))) <= 0 {
					bb = 128
				} else {
					bb = 129
				}
			}
		case 106:
			{
				v38 = (int32(d.DTRead32((fp + 65))) + int32(d.DTRead32((v37 + 124))))
				v39 = d.DTRead32((fp + 25))
				v40 = (int32(d.DTRead32((fp + 21))) + int32(d.DTRead32((v37 + 128))))
				v41 = (v38 + int32(d.DTRead32((fp + 1))))
				d.DTWrite8((fp + 0), 0)
				d.DTWrite8((fp + 56), 0)
				v42 = uint32(v40)
				if v40 < (v40 + int32(d.DTRead32((fp + 9)))) {
					bb = 108
				} else {
					bb = 109
				}
			}
		case 107:
			{
				v37 = (v37 + 156)
				d.DTWrite32((fp + 17), uint32((int32(d.DTRead32((fp + 17))) + 1)))
				bb = 104
			}
		case 108:
			{
				bb = 110
			}
		case 109:
			{
				bb = 107
			}
		case 110:
			{
				v43 = uint32((int32(d.DTRead32((fp + 65))) + int32(d.DTRead32((v37 + 124)))))
				if v38 < v41 {
					bb = 113
				} else {
					bb = 114
				}
			}
		case 111:
			{
				if int32(v42) < (v40 + int32(d.DTRead32((fp + 9)))) {
					bb = 110
				} else {
					bb = 112
				}
			}
		case 112:
			{
				if int32(int8(d.DTRead8((fp + 0)))) == 1 {
					bb = 124
				} else {
					bb = 125
				}
			}
		case 113:
			{
				bb = 115
			}
		case 114:
			{
				v42 = (v42 + 1)
				bb = 111
			}
		case 115:
			{
				if int32(d.DTRead32(v39)) != 0 {
					bb = 118
				} else {
					bb = 119
				}
			}
		case 116:
			{
				if int32(v43) < v41 {
					bb = 115
				} else {
					bb = 117
				}
			}
		case 117:
			{
				bb = 114
			}
		case 118:
			{
				if (((v42 < 20) && (v43 < 20)) && (v43 == uint32(int32(d.DTRead32((fp + 13)))))) && (v42 == d.DTRead32((fp + 45))) {
					bb = 120
				} else {
					bb = 121
				}
			}
		case 119:
			{
				v39 = (v39 + 4)
				v43 = (v43 + 1)
				bb = 116
			}
		case 120:
			{
				d.DTWrite8((fp + 0), 1)
				if (v43 == uint32(int32(d.DTRead32((fp + 5))))) && (v42 == uint32(int32(d.DTRead32((fp + 33))))) {
					bb = 122
				} else {
					bb = 123
				}
			}
		case 121:
			{
				bb = 119
			}
		case 122:
			{
				d.DTWrite8((fp + 56), 1)
				bb = 123
			}
		case 123:
			{
				bb = 121
			}
		case 124:
			{
				d.DTWrite32(d.DTRead32((fp + 73)), uint32(int32(d.DTRead32((fp + 17)))))
				d.DTWrite32((fp + 37), uint32((int32(d.DTRead32((fp + 37))) + 1)))
				d.DTWrite32((fp + 73), (d.DTRead32((fp + 73)) + 4))
				bb = 125
			}
		case 125:
			{
				if int32(int8(d.DTRead8((fp + 56)))) == 1 {
					bb = 126
				} else {
					bb = 127
				}
			}
		case 126:
			{
				{
					a0 := func() uint32 {
						var t3 uint32 = d.DTRead32((fp + 29))
						d.DTWrite32((fp + 29), (t3 + 4))
						return t3
					}()
					var a1 uint32 = uint32(int32(d.DTRead32((fp + 17))))
					d.DTWrite32(a0, a1)
				}
				bb = 127
			}
		case 127:
			{
				bb = 109
			}
		case 128:
			{
				v86 = d.DTRead32((fp + 105))
				d.DTWrite32((d.DTRead32((fp + 105)) + 1544), uint32(int32(d.DTRead32((fp + 13)))))
				d.DTWrite32((v86 + 1540), 2)
				d.DTWrite32((v86 + 1548), uint32(int32(d.DTRead32((fp + 45)))))
				d.DTWrite32((v86 + 1552), uint32(int32(d.DTRead32((fp + 57)))))
				d.DTWrite32((v86 + 1556), uint32(4294967295))
				return 0
			}
		case 129:
			{
				v44 = 0
				v45 = 9999
				d.DTWrite32((fp + 49), 0)
				v46 = (fp + 145)
				bb = 131
			}
		case 130:
			{
				bb = 129
			}
		case 131:
			{
				v47 = int64((int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 41))) + (156 * int32(d.DTRead32(v46)))) + 3724)))) - int32(d.DTRead32((fp + 5)))))
				v48 = int32((((int64(uint32((uint64(v47) >> 32))) ^ v47) - int64(uint32((uint64(v47) >> 32)))) + int64(dt0a0a0WrappingAbs(int32((int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 41))) + (156 * int32(d.DTRead32(v46)))) + 3728)))) - int32(d.DTRead32((fp + 33)))))))))
				if v48 < v45 {
					bb = 134
				} else {
					bb = 135
				}
			}
		case 132:
			{
				if v44 < int32(d.DTRead32((fp + 37))) {
					bb = 131
				} else {
					bb = 133
				}
			}
		case 133:
			{
				d.DTWrite32((fp + 89), uint32(int32(d.DTRead32(((fp + 145) + (uint32(int32(d.DTRead32((fp + 49)))) * 4))))))
				v49 = int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 41))) + (156 * int32(d.DTRead32((fp + 89))))) + 3728))))
				d.DTWrite32((fp + 29), uint32(int32(d.DTRead32(uint32(((int32(d.DTRead32((fp + 41))) + (156 * int32(d.DTRead32((fp + 89))))) + 3724))))))
				d.DTWrite32((fp + 37), uint32(v49))
				if int32(d.DTRead32((fp + 81))) <= 0 {
					bb = 136
				} else {
					bb = 137
				}
			}
		case 134:
			{
				v45 = v48
				d.DTWrite32((fp + 49), uint32(v44))
				bb = 135
			}
		case 135:
			{
				v44 = (v44 + 1)
				v46 = (v46 + 4)
				bb = 132
			}
		case 136:
			{
				v61 = DTCremI32(int32(d.DTRead32((fp + 57))), 20)
				v62 = DTCdivI32(int32(d.DTRead32((fp + 57))), 20)
				v64 = int32(d.DTRead32((fp + 65)))
				v65 = int32(d.DTRead32((fp + 21)))
				bb = 138
			}
		case 137:
			{
				d.DTWrite32((fp + 25), 9999)
				d.DTWrite32((fp + 9), 0)
				d.DTWrite32((fp + 77), d.DTRead32((d.DTRead32((fp + 85)) + (uint32((int32(d.DTRead32((fp + 81))) + 3)) * 4))))
				d.DTWrite32((fp + 1), 0)
				d.DTWrite32((fp + 5), (d.DTRead32((fp + 77)) + 16))
				v50 = int32((d.DTRead32((fp + 45)) + uint32(int32(d.DTRead32((d.DTRead32((fp + 77)) + 4))))))
				v51 = (int32(d.DTRead32((fp + 13))) + int32(d.DTRead32(d.DTRead32((fp + 77)))))
				v52 = (v51 + int32(d.DTRead32((d.DTRead32((fp + 77)) + 8))))
				v53 = (v50 + int32(d.DTRead32((d.DTRead32((fp + 77)) + 12))))
				d.DTWrite32((fp + 73), uint32(v51))
				d.DTWrite32((fp + 33), uint32(v52))
				d.DTWrite32((fp + 49), uint32(v53))
				if int32(d.DTRead32((fp + 97))) != 0 {
					bb = 140
				} else {
					bb = 141
				}
			}
		case 138:
			{
				d.DTWrite32((fp + 5), d.DTRead32((fp + 25)))
				v66 = (v64 + v61)
				v67 = (v65 + v62)
				v68 = (v66 + int32(d.DTRead32((fp + 1))))
				d.DTWrite32((fp + 41), uint32(v66))
				d.DTWrite32((fp + 33), uint32((v66 + int32(d.DTRead32((fp + 1))))))
				if v67 < (v67 + int32(d.DTRead32((fp + 9)))) {
					bb = 210
				} else {
					bb = 211
				}
			}
		case 139:
			{
				bb = 137
			}
		case 140:
			{
				if int32(d.DTRead32((fp + 97))) != 2 {
					bb = 142
				} else {
					bb = 143
				}
			}
		case 141:
			{
				if v50 >= v53 {
					bb = 175
				} else {
					bb = 176
				}
			}
		case 142:
			{
				bb = 144
			}
		case 143:
			{
				d.DTWrite32((fp + 17), (d.DTRead32((fp + 45)) + uint32(int32(d.DTRead32((d.DTRead32((fp + 77)) + 4))))))
				if v50 >= v53 {
					bb = 146
				} else {
					bb = 147
				}
			}
		case 144:
			{
				v61 = DTCremI32(int32(d.DTRead32((fp + 1))), 20)
				v62 = DTCdivI32(int32(d.DTRead32((fp + 1))), 20)
				if int32(d.DTRead32((fp + 97))) != 0 {
					bb = 204
				} else {
					bb = 206
				}
			}
		case 145:
			{
				bb = 143
			}
		case 146:
			{
				bb = 144
			}
		case 147:
			{
				d.DTWrite32((fp + 65), uint32((20 * v50)))
				d.DTWrite32((fp + 21), uint32((v49 - v50)))
				bb = 149
			}
		case 148:
			{
				bb = 147
			}
		case 149:
			{
				if 1 != 0 {
					bb = 150
				} else {
					bb = 151
				}
			}
		case 150:
			{
				v57 = uint32((int32(d.DTRead32((fp + 13))) + int32(d.DTRead32(d.DTRead32((fp + 77))))))
				if int32(d.DTRead32((fp + 73))) < v52 {
					bb = 152
				} else {
					bb = 153
				}
			}
		case 151:
			{
				d.DTWrite32((fp + 41), uint32((int32(d.DTRead32((fp + 29))) - int32(d.DTRead32((fp + 73))))))
				bb = 159
			}
		case 152:
			{
				bb = 151
			}
		case 153:
			{
				bb = 155
			}
		case 154:
			{
				bb = 153
			}
		case 155:
			{
				v24 = (int32(func() uint32 {
					var t4 uint32 = (d.DTRead32((fp + 17)) + 1)
					d.DTWrite32((fp + 17), t4)
					return t4
				}()) < int32(d.DTRead32((fp + 49))))
				d.DTWrite32((fp + 65), (d.DTRead32((fp + 65)) + 20))
				d.DTWrite32((fp + 21), uint32((int32(d.DTRead32((fp + 21))) - 1)))
				if !v24 {
					bb = 156
				} else {
					bb = 157
				}
			}
		case 156:
			{
				bb = 144
			}
		case 157:
			{
				bb = 149
			}
		case 158:
			{
				bb = 157
			}
		case 159:
			{
				if 1 != 0 {
					bb = 160
				} else {
					bb = 161
				}
			}
		case 160:
			{
				if (((!(int32(d.DTRead32(d.DTRead32((fp + 5)))) != 0)) || (d.DTRead32((fp + 65)) >= 400)) || (v57 >= 20)) || ((d.DTRead32((fp + 17)) != uint32(v49)) && (v57 != uint32(int32(d.DTRead32((fp + 29)))))) {
					bb = 162
				} else {
					bb = 163
				}
			}
		case 161:
			{
				bb = 141
			}
		case 162:
			{
				bb = 164
			}
		case 163:
			{
				v58 = uint32(dt0a0a0WrappingAbs(int32(int32(d.DTRead32((fp + 41))))))
				v59 = uint32(dt0a0a0WrappingAbs(int32(int32(d.DTRead32((fp + 21))))))
				v60 = dt0a0a0WrappingAbs(int32(int32((v58 - v59))))
				if int32((v59 + v58)) >= int32(d.DTRead32((fp + 25))) {
					bb = 166
				} else {
					bb = 168
				}
			}
		case 164:
			{
				v57 = (v57 + 1)
				d.DTWrite32((fp + 5), (d.DTRead32((fp + 5)) + 4))
				d.DTWrite32((fp + 41), uint32((int32(d.DTRead32((fp + 41))) - 1)))
				if int32(v57) >= v52 {
					bb = 172
				} else {
					bb = 173
				}
			}
		case 165:
			{
				bb = 163
			}
		case 166:
			{
				if ((v59 + v58) != uint32(int32(d.DTRead32((fp + 25))))) || (v60 >= int32(d.DTRead32((fp + 9)))) {
					bb = 169
				} else {
					bb = 170
				}
			}
		case 167:
			{
				d.DTWrite32((fp + 9), uint32(v60))
				d.DTWrite32((fp + 1), uint32(int32((d.DTRead32((fp + 65)) + v57))))
				bb = 164
			}
		case 168:
			{
				d.DTWrite32((fp + 25), uint32(int32((v59 + v58))))
				bb = 167
			}
		case 169:
			{
				bb = 164
			}
		case 170:
			{
				bb = 167
			}
		case 171:
			{
				bb = 170
			}
		case 172:
			{
				bb = 155
			}
		case 173:
			{
				bb = 159
			}
		case 174:
			{
				bb = 173
			}
		case 175:
			{
				bb = 144
			}
		case 176:
			{
				d.DTWrite32((fp + 17), uint32((20 * v50)))
				d.DTWrite32((fp + 21), uint32((v49 - v50)))
				d.DTWrite32((fp + 49), uint32(int32(d.DTRead32((d.DTRead32((fp + 77)) + 12)))))
				bb = 178
			}
		case 177:
			{
				bb = 176
			}
		case 178:
			{
				if 2 != 0 {
					bb = 179
				} else {
					bb = 180
				}
			}
		case 179:
			{
				if v51 >= v52 {
					bb = 181
				} else {
					bb = 182
				}
			}
		case 180:
			{
				bb = 144
			}
		case 181:
			{
				bb = 183
			}
		case 182:
			{
				d.DTWrite32((fp + 41), uint32((int32(d.DTRead32((fp + 29))) - v51)))
				bb = 185
			}
		case 183:
			{
				v9 = (int32(d.DTRead32((fp + 49))) == 1)
				d.DTWrite32((fp + 17), (d.DTRead32((fp + 17)) + 20))
				d.DTWrite32((fp + 21), uint32((int32(d.DTRead32((fp + 21))) - 1)))
				d.DTWrite32((fp + 49), uint32((int32(d.DTRead32((fp + 49))) - 1)))
				if !v9 {
					bb = 200
				} else {
					bb = 201
				}
			}
		case 184:
			{
				bb = 182
			}
		case 185:
			{
				if 2 != 0 {
					bb = 186
				} else {
					bb = 187
				}
			}
		case 186:
			{
				if ((int32(d.DTRead32(d.DTRead32((fp + 5)))) != 0) && (d.DTRead32((fp + 17)) < 400)) && (uint32(v51) < 20) {
					bb = 188
				} else {
					bb = 189
				}
			}
		case 187:
			{
				v51 = (int32(d.DTRead32((fp + 13))) + int32(d.DTRead32(d.DTRead32((fp + 77)))))
				v52 = int32(d.DTRead32((fp + 33)))
				bb = 183
			}
		case 188:
			{
				v54 = uint32(dt0a0a0WrappingAbs(int32(int32(d.DTRead32((fp + 41))))))
				v55 = uint32(dt0a0a0WrappingAbs(int32(int32(d.DTRead32((fp + 21))))))
				v56 = dt0a0a0WrappingAbs(int32(int32((v54 - v55))))
				if int32((v55 + v54)) < int32(d.DTRead32((fp + 25))) {
					bb = 190
				} else {
					bb = 191
				}
			}
		case 189:
			{
				v51 = (v51 + 1)
				d.DTWrite32((fp + 5), (d.DTRead32((fp + 5)) + 4))
				d.DTWrite32((fp + 41), uint32((int32(d.DTRead32((fp + 41))) - 1)))
				if v51 < int32(d.DTRead32((fp + 33))) {
					bb = 196
				} else {
					bb = 197
				}
			}
		case 190:
			{
				d.DTWrite32((fp + 25), uint32(int32((v55 + v54))))
				bb = 192
			}
		case 191:
			{
				if ((v55 + v54) == uint32(int32(d.DTRead32((fp + 25))))) && (v56 < int32(d.DTRead32((fp + 9)))) {
					bb = 194
				} else {
					bb = 195
				}
			}
		case 192:
			{
				d.DTWrite32((fp + 9), uint32(v56))
				d.DTWrite32((fp + 1), uint32(int32((d.DTRead32((fp + 17)) + uint32(v51)))))
				bb = 195
			}
		case 193:
			{
				bb = 191
			}
		case 194:
			{
				bb = 192
			}
		case 195:
			{
				bb = 189
			}
		case 196:
			{
				bb = 185
			}
		case 197:
			{
				bb = 187
			}
		case 198:
			{
				bb = 197
			}
		case 199:
			{
				bb = 185
			}
		case 200:
			{
				bb = 178
			}
		case 201:
			{
				bb = 180
			}
		case 202:
			{
				bb = 201
			}
		case 203:
			{
				bb = 178
			}
		case 204:
			{
				if int32(d.DTRead32((fp + 97))) == 2 {
					bb = 207
				} else {
					bb = 209
				}
			}
		case 205:
			{
				v64 = int32(d.DTRead32(v63))
				v65 = int32(d.DTRead32((v63 + 4)))
				d.DTWrite32((fp + 1), uint32(int32(d.DTRead32((v63 + 8)))))
				d.DTWrite32((fp + 9), uint32(int32(d.DTRead32((v63 + 12)))))
				d.DTWrite32((fp + 25), (v63 + 16))
				bb = 138
			}
		case 206:
			{
				v63 = d.DTRead32((d.DTRead32((fp + 85)) + (uint32((int32(d.DTRead32((fp + 61))) + 3)) * 4)))
				d.DTWrite32((fp + 77), v63)
				bb = 205
			}
		case 207:
			{
				v63 = d.DTRead32((d.DTRead32((fp + 85)) + (uint32((int32(d.DTRead32((fp + 61))) + 18)) * 4)))
				d.DTWrite32((fp + 77), v63)
				bb = 208
			}
		case 208:
			{
				bb = 205
			}
		case 209:
			{
				v63 = d.DTRead32((fp + 77))
				bb = 208
			}
		case 210:
			{
				v69 = uint32((20 * v67))
				d.DTWrite32((fp + 61), uint32(int32(d.DTRead32((fp + 9)))))
				bb = 212
			}
		case 211:
			{
				v72 = (int32(d.DTRead32((fp + 21))) & 15)
				v73 = (v66 + int32(d.DTRead32((fp + 1))))
				d.DTWrite32((fp + 81), uint32((16 * v72)))
				d.DTWrite32((fp + 5), d.DTRead32((fp + 25)))
				d.DTWrite32((d.DTRead32((fp + 69)) + 7400), 0)
				d.DTWrite32((fp + 33), uint32((v66 + int32(d.DTRead32((fp + 1))))))
				if v67 >= (v67 + int32(d.DTRead32((fp + 9)))) {
					bb = 226
				} else {
					bb = 227
				}
			}
		case 212:
			{
				v70 = uint32(v66)
				if v66 < v68 {
					bb = 215
				} else {
					bb = 216
				}
			}
		case 213:
			{
				if int32(d.DTRead32((fp + 61))) != 0 {
					bb = 212
				} else {
					bb = 214
				}
			}
		case 214:
			{
				bb = 211
			}
		case 215:
			{
				bb = 217
			}
		case 216:
			{
				v66 = int32(d.DTRead32((fp + 41)))
				v69 = (v69 + 20)
				d.DTWrite32((fp + 61), uint32((int32(d.DTRead32((fp + 61))) - 1)))
				bb = 213
			}
		case 217:
			{
				if int32(d.DTRead32(d.DTRead32((fp + 5)))) != 0 {
					bb = 220
				} else {
					bb = 221
				}
			}
		case 218:
			{
				if int32(v70) < int32(d.DTRead32((fp + 33))) {
					bb = 217
				} else {
					bb = 219
				}
			}
		case 219:
			{
				bb = 216
			}
		case 220:
			{
				if (v69 < 400) && (v70 < 20) {
					bb = 222
				} else {
					bb = 223
				}
			}
		case 221:
			{
				v70 = (v70 + 1)
				d.DTWrite32((fp + 5), (d.DTRead32((fp + 5)) + 4))
				v68 = int32(d.DTRead32((fp + 33)))
				bb = 218
			}
		case 222:
			{
				v71 = int32(d.DTRead32((d.DTRead32((fp + 69)) + (uint32(int32(((v70 + 800) + v69))) * 4))))
				if (v71 != (-1)) && (uint32((v71 - 5)) == d.DTRead32((fp + 89))) {
					bb = 224
				} else {
					bb = 225
				}
			}
		case 223:
			{
				bb = 221
			}
		case 224:
			{
				d.DTWrite32((fp + 21), uint32(int32(d.DTRead32(d.DTRead32((fp + 5))))))
				bb = 225
			}
		case 225:
			{
				bb = 223
			}
		case 226:
			{
				bb = 228
			}
		case 227:
			{
				v74 = uint32((20 * v67))
				d.DTWrite32((fp + 61), uint32(int32(d.DTRead32((fp + 9)))))
				bb = 230
			}
		case 228:
			{
				if v72 != 15 {
					bb = 265
				} else {
					bb = 266
				}
			}
		case 229:
			{
				bb = 227
			}
		case 230:
			{
				if 2 != 0 {
					bb = 231
				} else {
					bb = 232
				}
			}
		case 231:
			{
				if v66 >= v73 {
					bb = 233
				} else {
					bb = 234
				}
			}
		case 232:
			{
				bb = 228
			}
		case 233:
			{
				bb = 235
			}
		case 234:
			{
				bb = 237
			}
		case 235:
			{
				v74 = (v74 + 20)
				if func() int32 {
					var t5 int32 = (int32(d.DTRead32((fp + 61))) - 1)
					d.DTWrite32((fp + 61), uint32(t5))
					return t5
				}() != 0 {
					bb = 261
				} else {
					bb = 262
				}
			}
		case 236:
			{
				bb = 234
			}
		case 237:
			{
				if 2 != 0 {
					bb = 238
				} else {
					bb = 239
				}
			}
		case 238:
			{
				if (((int32(d.DTRead32((fp + 81))) & int32(d.DTRead32(d.DTRead32((fp + 5))))) != 0) && (v74 < 400)) && (uint32(v66) < 20) {
					bb = 240
				} else {
					bb = 241
				}
			}
		case 239:
			{
				v66 = int32(d.DTRead32((fp + 41)))
				bb = 235
			}
		case 240:
			{
				v75 = (uint32(v66) + v74)
				if (uint32(v66) + v74) != uint32(int32(d.DTRead32((fp + 57)))) {
					bb = 242
				} else {
					bb = 243
				}
			}
		case 241:
			{
				v73 = int32(d.DTRead32((fp + 33)))
				v66 = (v66 + 1)
				d.DTWrite32((fp + 5), (d.DTRead32((fp + 5)) + 4))
				if v66 < int32(d.DTRead32((fp + 33))) {
					bb = 257
				} else {
					bb = 258
				}
			}
		case 242:
			{
				v76 = 0
				v77 = int32(d.DTRead32((d.DTRead32((fp + 69)) + (uint32(int32((v75 + 800))) * 4))))
				if int32(d.DTRead32((fp + 93))) != 0 {
					bb = 244
				} else {
					bb = 246
				}
			}
		case 243:
			{
				bb = 241
			}
		case 244:
			{
				if int32(d.DTRead32((fp + 93))) == 1 {
					bb = 247
				} else {
					bb = 248
				}
			}
		case 245:
			{
				d.DTWrite32((d.DTRead32((fp + 69)) + 7400), uint32((int32(d.DTRead32((d.DTRead32((fp + 69)) + 7400))) + 1)))
				if int32(v76) == 1 {
					bb = 255
				} else {
					bb = 256
				}
			}
		case 246:
			{
				d.DTWrite32((d.DTRead32((fp + 69)) + (uint32((int32(d.DTRead32((d.DTRead32((fp + 69)) + 7400))) + 1700)) * 4)), uint32(int32(v75)))
				if (v77 != (-1)) && (uint32((v77 - 5)) == d.DTRead32((fp + 89))) {
					bb = 252
				} else {
					bb = 253
				}
			}
		case 247:
			{
				d.DTWrite32((d.DTRead32((fp + 69)) + (uint32((int32(d.DTRead32((d.DTRead32((fp + 69)) + 7400))) + 1700)) * 4)), uint32(int32((v75 + 400))))
				if v77 > 4 {
					bb = 249
				} else {
					bb = 250
				}
			}
		case 248:
			{
				bb = 245
			}
		case 249:
			{
				bb = 251
			}
		case 250:
			{
				bb = 248
			}
		case 251:
			{
				v76 = 1
				bb = 250
			}
		case 252:
			{
				d.DTWrite32((d.DTRead32((fp + 69)) + (uint32((int32(d.DTRead32((d.DTRead32((fp + 69)) + 7400))) + 1700)) * 4)), uint32(int32((v75 + 400))))
				bb = 251
			}
		case 253:
			{
				bb = 245
			}
		case 254:
			{
				bb = 253
			}
		case 255:
			{
				d.DTInvoke(0x10008fc0, DTContext{This: d.DTRead32((fp + 85)), A2: int32(d.DTRead32((fp + 109))), A3: (v77 - 5), A4: int32((fp + 113)), A5: int32((fp + 133))})
				bb = 256
			}
		case 256:
			{
				bb = 243
			}
		case 257:
			{
				bb = 237
			}
		case 258:
			{
				bb = 239
			}
		case 259:
			{
				bb = 258
			}
		case 260:
			{
				bb = 237
			}
		case 261:
			{
				bb = 230
			}
		case 262:
			{
				bb = 232
			}
		case 263:
			{
				bb = 262
			}
		case 264:
			{
				bb = 230
			}
		case 265:
			{
				var t6 int32 = v72
				switch t6 {
				case 1:
					bb = 268
				case 2:
					bb = 269
				case 4:
					bb = 270
				case 8:
					bb = 271
				default:
					bb = 272
				}
			}
		case 266:
			{
				v78 = int32(d.DTRead32((d.DTRead32((fp + 69)) + (uint32((int32(d.DTRead32((fp + 57))) + 400)) * 4))))
				if v78 == (-1) {
					bb = 280
				} else {
					bb = 281
				}
			}
		case 267:
			{
				bb = 278
			}
		case 268:
			{
				v78 = 0
				bb = 267
			}
		case 269:
			{
				v78 = 1
				bb = 267
			}
		case 270:
			{
				v78 = 2
				bb = 267
			}
		case 271:
			{
				v78 = 3
				bb = 267
			}
		case 272:
			{
				v78 = int32(d.DTRead32((fp + 81)))
				bb = 267
			}
		case 273:
			{
				bb = 269
			}
		case 274:
			{
				bb = 270
			}
		case 275:
			{
				bb = 271
			}
		case 276:
			{
				bb = 272
			}
		case 277:
			{
				bb = 267
			}
		case 278:
			{
				v83 = int32(d.DTRead32((d.DTRead32((fp + 69)) + (uint32((int32(d.DTRead32((fp + 57))) + 400)) * 4))))
				if v83 == (-1) {
					bb = 307
				} else {
					bb = 308
				}
			}
		case 279:
			{
				bb = 266
			}
		case 280:
			{
				v78 = int32(d.DTRead32((fp + 101)))
				bb = 281
			}
		case 281:
			{
				v79 = int32((uint32(int32(d.DTRead32((fp + 37)))) - d.DTRead32((fp + 45))))
				v80 = (int32(d.DTRead32((fp + 29))) - int32(d.DTRead32((fp + 13))))
				v81 = dt0a0a0WrappingAbs(int32(int32((uint32(int32(d.DTRead32((fp + 37)))) - d.DTRead32((fp + 45))))))
				v82 = dt0a0a0WrappingAbs(int32((int32(d.DTRead32((fp + 29))) - int32(d.DTRead32((fp + 13))))))
				if v82 != v81 {
					bb = 282
				} else {
					bb = 283
				}
			}
		case 282:
			{
				if v82 < v81 {
					bb = 284
				} else {
					bb = 285
				}
			}
		case 283:
			{
				if v78 != 0 {
					bb = 289
				} else {
					bb = 291
				}
			}
		case 284:
			{
				if v79 >= 0 {
					v78 = 2
				} else {
					v78 = 0
				}
				bb = 278
			}
		case 285:
			{
				bb = 287
			}
		case 286:
			{
				bb = 285
			}
		case 287:
			{
				if v80 >= 0 {
					v78 = 1
				} else {
					v78 = 3
				}
				bb = 278
			}
		case 288:
			{
				bb = 283
			}
		case 289:
			{
				if v78 == 1 {
					bb = 292
				} else {
					bb = 294
				}
			}
		case 290:
			{
				bb = 278
			}
		case 291:
			{
				if v79 > 0 {
					bb = 305
				} else {
					bb = 306
				}
			}
		case 292:
			{
				if v80 < 0 {
					bb = 295
				} else {
					bb = 296
				}
			}
		case 293:
			{
				bb = 290
			}
		case 294:
			{
				if v78 == 2 {
					bb = 297
				} else {
					bb = 298
				}
			}
		case 295:
			{
				if v79 >= 0 {
					v78 = 2
				} else {
					v78 = 0
				}
				bb = 296
			}
		case 296:
			{
				bb = 293
			}
		case 297:
			{
				if v79 >= 0 {
					bb = 299
				} else {
					bb = 300
				}
			}
		case 298:
			{
				if (v78 == 3) && (v80 > 0) {
					bb = 303
				} else {
					bb = 304
				}
			}
		case 299:
			{
				bb = 278
			}
		case 300:
			{
				bb = 287
			}
		case 301:
			{
				bb = 300
			}
		case 302:
			{
				bb = 298
			}
		case 303:
			{
				if v79 >= 0 {
					v78 = 2
				} else {
					v78 = 0
				}
				bb = 304
			}
		case 304:
			{
				bb = 293
			}
		case 305:
			{
				if v80 >= 0 {
					v78 = 1
				} else {
					v78 = 3
				}
				bb = 306
			}
		case 306:
			{
				bb = 290
			}
		case 307:
			{
				v83 = int32(d.DTRead32((fp + 101)))
				bb = 308
			}
		case 308:
			{
				if v78 == v83 {
					bb = 309
				} else {
					bb = 310
				}
			}
		case 309:
			{
				v78 = (-1)
				bb = 310
			}
		case 310:
			{
				v84 = d.DTRead32((fp + 105))
				d.DTWrite32((d.DTRead32((fp + 105)) + 1544), uint32(int32(d.DTRead32((fp + 13)))))
				d.DTWrite32((v84 + 1548), uint32(int32(d.DTRead32((fp + 45)))))
				d.DTWrite32((v84 + 1540), 2)
				d.DTWrite32((v84 + 1552), uint32(int32(d.DTRead32((fp + 57)))))
				d.DTWrite32((v84 + 1556), uint32(v78))
				return 0
			}
		case 311:
			{
				return 0
			}
		default:
			{
				panic("unreachable")
			}
		}
	}
}

// `sub_1000DEE0` (70 bytes).
func (d *DTRuntime) DT0A0A0_f_1000dee0(this uint32) int32 {
	var v2 int32 = 0
	var v3 int32 = 0
	v2 = int32(d.DTRead32(uint32((int32(d.DTRead32(d.DTRead32(this))) + 28))))
	d.DTInvoke(0x10006420, DTContext{This: this})
	v3 = int32(d.DTRead32(uint32((v2 + 1404))))
	if v3 != 0 {
		if v3 == 1 {
			d.DTWrite32(uint32((v2 + 1404)), 99)
		}
		return 0
	} else {
		d.DT0A0A0_f_1000df30(this)
		d.DTWrite32(uint32((v2 + 1404)), 1)
		return 0
	}
	return 0
}

// `sub_1000DF30` (1233 bytes).
func (d *DTRuntime) DT0A0A0_f_1000df30(this uint32) int32 {
	var v1 int32 = 0
	var v2 int32 = 0
	var v3 int32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 int32 = 0
	var v7 int32 = 0
	var result int32 = 0
	var v9 int32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v1 = int32(d.DTRead32(d.DTRead32(this)))
				v2 = int32(d.DTRead32(uint32((v1 + 28))))
				v3 = int32(d.DTRead32(uint32((v2 + 1388))))
				v4 = int32(d.DTRead32(uint32((v2 + 1044))))
				v5 = (int32(d.DTRead32(uint32((v1 + 12)))) + (716 * v3))
				if v4 >= 10 {
					bb = 1
				} else {
					bb = 3
				}
			}
		case 1:
			{
				var t1 int32 = int32(d.DTRead32(uint32((v5 + 12))))
				switch t1 {
				case 0:
					bb = 5
				case 1:
					bb = 6
				case 2:
					bb = 7
				case 3:
					bb = 8
				case 4:
					bb = 9
				case 5:
					bb = 10
				case 6:
					bb = 11
				case 7:
					bb = 12
				case 8:
					bb = 13
				case 9:
					bb = 14
				default:
					bb = 15
				}
			}
		case 2:
			{
				var t3 int32 = v6
				switch t3 {
				case 0:
					bb = 39
				case 1:
					bb = 40
				case 2:
					bb = 41
				case 3:
					bb = 42
				case 5:
					bb = 43
				case 6:
					bb = 44
				case 7:
					bb = 45
				case 8:
					bb = 46
				case 9:
					bb = 47
				case 10:
					bb = 48
				case 11:
					bb = 49
				case 12:
					bb = 50
				case 13:
					bb = 51
				case 14:
					bb = 52
				default:
					bb = 53
				}
			}
		case 3:
			{
				var t2 int32 = v3
				switch t2 {
				case 0:
					bb = 28
				case 1:
					bb = 29
				case 2:
					bb = 30
				case 3:
					bb = 31
				default:
					bb = 32
				}
			}
		case 4:
			{
				v7 = (v4 - 10)
				bb = 2
			}
		case 5:
			{
				v6 = 5
				bb = 4
			}
		case 6:
			{
				v6 = 6
				bb = 4
			}
		case 7:
			{
				v6 = 7
				bb = 4
			}
		case 8:
			{
				v6 = 8
				bb = 4
			}
		case 9:
			{
				v6 = 9
				bb = 4
			}
		case 10:
			{
				v6 = 10
				bb = 4
			}
		case 11:
			{
				v6 = 11
				bb = 4
			}
		case 12:
			{
				v6 = 12
				bb = 4
			}
		case 13:
			{
				v6 = 13
				bb = 4
			}
		case 14:
			{
				v6 = 14
				bb = 4
			}
		case 15:
			{
				v6 = v9
				bb = 4
			}
		case 16:
			{
				bb = 6
			}
		case 17:
			{
				bb = 7
			}
		case 18:
			{
				bb = 8
			}
		case 19:
			{
				bb = 9
			}
		case 20:
			{
				bb = 10
			}
		case 21:
			{
				bb = 11
			}
		case 22:
			{
				bb = 12
			}
		case 23:
			{
				bb = 13
			}
		case 24:
			{
				bb = 14
			}
		case 25:
			{
				bb = 15
			}
		case 26:
			{
				bb = 4
			}
		case 27:
			{
				bb = 2
			}
		case 28:
			{
				v6 = 0
				v7 = v4
				bb = 27
			}
		case 29:
			{
				v6 = 1
				v7 = v4
				bb = 27
			}
		case 30:
			{
				v6 = 2
				v7 = v4
				bb = 27
			}
		case 31:
			{
				v6 = 3
				v7 = v4
				bb = 27
			}
		case 32:
			{
				v6 = v9
				v7 = v4
				bb = 27
			}
		case 33:
			{
				bb = 29
			}
		case 34:
			{
				bb = 30
			}
		case 35:
			{
				bb = 31
			}
		case 36:
			{
				bb = 32
			}
		case 37:
			{
				bb = 27
			}
		case 38:
			{
				return result
			}
		case 39:
			{
				var t4 int32 = v7
				switch t4 {
				case 0:
					bb = 55
				case 1:
					bb = 56
				case 2:
					bb = 57
				case 3:
					bb = 58
				case 4:
					bb = 59
				case 5:
					bb = 60
				case 6:
					bb = 61
				case 7:
					bb = 62
				case 8:
					bb = 63
				case 9:
					bb = 64
				default:
					bb = 65
				}
			}
		case 40:
			{
				var t5 int32 = v7
				switch t5 {
				case 0:
					bb = 80
				case 1:
					bb = 81
				case 2:
					bb = 82
				case 3:
					bb = 83
				case 4:
					bb = 84
				case 5:
					bb = 85
				case 6:
					bb = 86
				case 7:
					bb = 87
				case 8:
					bb = 88
				case 9:
					bb = 89
				default:
					bb = 90
				}
			}
		case 41:
			{
				var t6 int32 = v7
				switch t6 {
				case 0:
					bb = 104
				case 1:
					bb = 105
				case 2:
					bb = 106
				case 3:
					bb = 107
				case 4:
					bb = 108
				case 5:
					bb = 109
				case 6:
					bb = 110
				case 7:
					bb = 111
				case 8:
					bb = 112
				case 9:
					bb = 113
				default:
					bb = 114
				}
			}
		case 42:
			{
				var t7 int32 = v7
				switch t7 {
				case 0:
					bb = 128
				case 1:
					bb = 129
				case 2:
					bb = 130
				case 3:
					bb = 131
				case 4:
					bb = 132
				case 5:
					bb = 133
				case 6:
					bb = 134
				case 7:
					bb = 135
				case 8:
					bb = 136
				case 9:
					bb = 137
				default:
					bb = 138
				}
			}
		case 43:
			{
				var t8 int32 = v7
				switch t8 {
				case 0:
					bb = 152
				case 1:
					bb = 153
				case 2:
					bb = 154
				case 3:
					bb = 155
				case 4:
					bb = 156
				default:
					bb = 157
				}
			}
		case 44:
			{
				var t9 int32 = v7
				switch t9 {
				case 0:
					bb = 166
				case 1:
					bb = 167
				case 2:
					bb = 168
				case 3:
					bb = 169
				case 4:
					bb = 170
				default:
					bb = 171
				}
			}
		case 45:
			{
				var t10 int32 = v7
				switch t10 {
				case 0:
					bb = 180
				case 1:
					bb = 181
				case 2:
					bb = 182
				case 3:
					bb = 183
				case 4:
					bb = 184
				default:
					bb = 185
				}
			}
		case 46:
			{
				var t11 int32 = v7
				switch t11 {
				case 0:
					bb = 194
				case 1:
					bb = 195
				case 2:
					bb = 196
				case 3:
					bb = 197
				case 4:
					bb = 198
				default:
					bb = 199
				}
			}
		case 47:
			{
				var t12 int32 = v7
				switch t12 {
				case 0:
					bb = 208
				case 1:
					bb = 209
				case 2:
					bb = 210
				case 3:
					bb = 211
				case 4:
					bb = 212
				default:
					bb = 213
				}
			}
		case 48:
			{
				var t13 int32 = v7
				switch t13 {
				case 0:
					bb = 222
				case 1:
					bb = 223
				case 2:
					bb = 224
				case 3:
					bb = 225
				case 4:
					bb = 226
				default:
					bb = 227
				}
			}
		case 49:
			{
				var t14 int32 = v7
				switch t14 {
				case 0:
					bb = 236
				case 1:
					bb = 237
				case 2:
					bb = 238
				case 3:
					bb = 239
				case 4:
					bb = 240
				default:
					bb = 241
				}
			}
		case 50:
			{
				var t15 int32 = v7
				switch t15 {
				case 0:
					bb = 250
				case 1:
					bb = 251
				case 2:
					bb = 252
				case 3:
					bb = 253
				case 4:
					bb = 254
				default:
					bb = 255
				}
			}
		case 51:
			{
				var t16 int32 = v7
				switch t16 {
				case 0:
					bb = 264
				case 1:
					bb = 265
				case 2:
					bb = 266
				case 3:
					bb = 267
				case 4:
					bb = 268
				default:
					bb = 269
				}
			}
		case 52:
			{
				var t17 int32 = v7
				switch t17 {
				case 0:
					bb = 278
				case 1:
					bb = 279
				case 2:
					bb = 280
				case 3:
					bb = 281
				case 4:
					bb = 282
				default:
					bb = 283
				}
			}
		case 53:
			{
				bb = 76
			}
		case 54:
			{
				bb = 38
			}
		case 55:
			{
				d.DT0A0A0_f_1000e5e0(this)
				result = 0
				bb = 54
			}
		case 56:
			{
				d.DT0A0A0_f_1000e690(this)
				result = 0
				bb = 54
			}
		case 57:
			{
				d.DT0A0A0_f_1000e710(this)
				result = 0
				bb = 54
			}
		case 58:
			{
				d.DT0A0A0_f_1000e900(this)
				result = 0
				bb = 54
			}
		case 59:
			{
				d.DT0A0A0_f_1000e990(this)
				result = 0
				bb = 54
			}
		case 60:
			{
				d.DT0A0A0_f_1000ead0(this)
				result = 0
				bb = 54
			}
		case 61:
			{
				d.DT0A0A0_f_1000eb90(this)
				result = 0
				bb = 54
			}
		case 62:
			{
				d.DT0A0A0_f_1000ed40(this)
				result = 0
				bb = 54
			}
		case 63:
			{
				d.DT0A0A0_f_1000eea0(this)
				result = 0
				bb = 54
			}
		case 64:
			{
				d.DT0A0A0_f_1000efa0(this)
				result = 0
				bb = 54
			}
		case 65:
			{
				bb = 76
			}
		case 66:
			{
				bb = 56
			}
		case 67:
			{
				bb = 57
			}
		case 68:
			{
				bb = 58
			}
		case 69:
			{
				bb = 59
			}
		case 70:
			{
				bb = 60
			}
		case 71:
			{
				bb = 61
			}
		case 72:
			{
				bb = 62
			}
		case 73:
			{
				bb = 63
			}
		case 74:
			{
				bb = 64
			}
		case 75:
			{
				bb = 65
			}
		case 76:
			{
				result = 0
				bb = 38
			}
		case 77:
			{
				bb = 54
			}
		case 78:
			{
				bb = 40
			}
		case 79:
			{
				bb = 38
			}
		case 80:
			{
				d.DT0A0A0_f_1000f030(this)
				result = 0
				bb = 79
			}
		case 81:
			{
				d.DT0A0A0_f_1000f0f0(this)
				result = 0
				bb = 79
			}
		case 82:
			{
				d.DT0A0A0_f_1000f170(this)
				result = 0
				bb = 79
			}
		case 83:
			{
				d.DT0A0A0_f_1000f240(this)
				result = 0
				bb = 79
			}
		case 84:
			{
				d.DT0A0A0_f_1000f3a0(this)
				result = 0
				bb = 79
			}
		case 85:
			{
				d.DT0A0A0_f_1000f420(this)
				result = 0
				bb = 79
			}
		case 86:
			{
				d.DT0A0A0_f_1000f4e0(this)
				result = 0
				bb = 79
			}
		case 87:
			{
				d.DT0A0A0_f_1000f5a0(this)
				result = 0
				bb = 79
			}
		case 88:
			{
				d.DT0A0A0_f_1000f650(this)
				result = 0
				bb = 79
			}
		case 89:
			{
				d.DT0A0A0_f_1000f6d0(this)
				result = 0
				bb = 79
			}
		case 90:
			{
				bb = 76
			}
		case 91:
			{
				bb = 81
			}
		case 92:
			{
				bb = 82
			}
		case 93:
			{
				bb = 83
			}
		case 94:
			{
				bb = 84
			}
		case 95:
			{
				bb = 85
			}
		case 96:
			{
				bb = 86
			}
		case 97:
			{
				bb = 87
			}
		case 98:
			{
				bb = 88
			}
		case 99:
			{
				bb = 89
			}
		case 100:
			{
				bb = 90
			}
		case 101:
			{
				bb = 79
			}
		case 102:
			{
				bb = 41
			}
		case 103:
			{
				bb = 38
			}
		case 104:
			{
				d.DT0A0A0_f_1000f780(this)
				result = 0
				bb = 103
			}
		case 105:
			{
				d.DT0A0A0_f_1000f840(this)
				result = 0
				bb = 103
			}
		case 106:
			{
				d.DTInvoke(0x1000f8c0, DTContext{This: this})
				result = 0
				bb = 103
			}
		case 107:
			{
				d.DTInvoke(0x1000fa20, DTContext{This: this})
				result = 0
				bb = 103
			}
		case 108:
			{
				d.DTInvoke(0x1000fab0, DTContext{This: this})
				result = 0
				bb = 103
			}
		case 109:
			{
				d.DTInvoke(0x1000fb60, DTContext{This: this})
				result = 0
				bb = 103
			}
		case 110:
			{
				d.DTInvoke(0x1000fc30, DTContext{This: this})
				result = 0
				bb = 103
			}
		case 111:
			{
				d.DTInvoke(0x1000fd30, DTContext{This: this})
				result = 0
				bb = 103
			}
		case 112:
			{
				d.DTInvoke(0x1000fdf0, DTContext{This: this})
				result = 0
				bb = 103
			}
		case 113:
			{
				d.DTInvoke(0x1000fe80, DTContext{This: this})
				result = 0
				bb = 103
			}
		case 114:
			{
				bb = 76
			}
		case 115:
			{
				bb = 105
			}
		case 116:
			{
				bb = 106
			}
		case 117:
			{
				bb = 107
			}
		case 118:
			{
				bb = 108
			}
		case 119:
			{
				bb = 109
			}
		case 120:
			{
				bb = 110
			}
		case 121:
			{
				bb = 111
			}
		case 122:
			{
				bb = 112
			}
		case 123:
			{
				bb = 113
			}
		case 124:
			{
				bb = 114
			}
		case 125:
			{
				bb = 103
			}
		case 126:
			{
				bb = 42
			}
		case 127:
			{
				bb = 38
			}
		case 128:
			{
				d.DTInvoke(0x1000ff80, DTContext{This: this})
				result = 0
				bb = 127
			}
		case 129:
			{
				d.DTInvoke(0x100101d0, DTContext{This: this})
				result = 0
				bb = 127
			}
		case 130:
			{
				d.DTInvoke(0x10010400, DTContext{This: this})
				result = 0
				bb = 127
			}
		case 131:
			{
				d.DTInvoke(0x10010510, DTContext{This: this})
				result = 0
				bb = 127
			}
		case 132:
			{
				d.DTInvoke(0x100105d0, DTContext{This: this})
				result = 0
				bb = 127
			}
		case 133:
			{
				d.DTInvoke(0x10010720, DTContext{This: this})
				result = 0
				bb = 127
			}
		case 134:
			{
				d.DTInvoke(0x100107f0, DTContext{This: this})
				result = 0
				bb = 127
			}
		case 135:
			{
				d.DTInvoke(0x10010a40, DTContext{This: this})
				result = 0
				bb = 127
			}
		case 136:
			{
				d.DTInvoke(0x10010b10, DTContext{This: this})
				result = 0
				bb = 127
			}
		case 137:
			{
				d.DTInvoke(0x10010d60, DTContext{This: this})
				result = 0
				bb = 127
			}
		case 138:
			{
				bb = 76
			}
		case 139:
			{
				bb = 129
			}
		case 140:
			{
				bb = 130
			}
		case 141:
			{
				bb = 131
			}
		case 142:
			{
				bb = 132
			}
		case 143:
			{
				bb = 133
			}
		case 144:
			{
				bb = 134
			}
		case 145:
			{
				bb = 135
			}
		case 146:
			{
				bb = 136
			}
		case 147:
			{
				bb = 137
			}
		case 148:
			{
				bb = 138
			}
		case 149:
			{
				bb = 127
			}
		case 150:
			{
				bb = 43
			}
		case 151:
			{
				bb = 38
			}
		case 152:
			{
				d.DTInvoke(0x10010e20, DTContext{This: this})
				result = 0
				bb = 151
			}
		case 153:
			{
				d.DTInvoke(0x10010ef0, DTContext{This: this})
				result = 0
				bb = 151
			}
		case 154:
			{
				d.DTInvoke(0x10011000, DTContext{This: this})
				result = 0
				bb = 151
			}
		case 155:
			{
				d.DTInvoke(0x10011120, DTContext{This: this})
				result = 0
				bb = 151
			}
		case 156:
			{
				d.DTInvoke(0x10011240, DTContext{This: this})
				result = 0
				bb = 151
			}
		case 157:
			{
				bb = 76
			}
		case 158:
			{
				bb = 153
			}
		case 159:
			{
				bb = 154
			}
		case 160:
			{
				bb = 155
			}
		case 161:
			{
				bb = 156
			}
		case 162:
			{
				bb = 157
			}
		case 163:
			{
				bb = 151
			}
		case 164:
			{
				bb = 44
			}
		case 165:
			{
				bb = 38
			}
		case 166:
			{
				d.DTInvoke(0x10011320, DTContext{This: this})
				result = 0
				bb = 165
			}
		case 167:
			{
				d.DTInvoke(0x10011440, DTContext{This: this})
				result = 0
				bb = 165
			}
		case 168:
			{
				d.DTInvoke(0x10011560, DTContext{This: this})
				result = 0
				bb = 165
			}
		case 169:
			{
				d.DTInvoke(0x10011680, DTContext{This: this})
				result = 0
				bb = 165
			}
		case 170:
			{
				d.DTInvoke(0x100117a0, DTContext{This: this})
				result = 0
				bb = 165
			}
		case 171:
			{
				bb = 76
			}
		case 172:
			{
				bb = 167
			}
		case 173:
			{
				bb = 168
			}
		case 174:
			{
				bb = 169
			}
		case 175:
			{
				bb = 170
			}
		case 176:
			{
				bb = 171
			}
		case 177:
			{
				bb = 165
			}
		case 178:
			{
				bb = 45
			}
		case 179:
			{
				bb = 38
			}
		case 180:
			{
				d.DTInvoke(0x10011880, DTContext{This: this})
				result = 0
				bb = 179
			}
		case 181:
			{
				d.DTInvoke(0x100119a0, DTContext{This: this})
				result = 0
				bb = 179
			}
		case 182:
			{
				d.DTInvoke(0x10011a50, DTContext{This: this})
				result = 0
				bb = 179
			}
		case 183:
			{
				d.DTInvoke(0x10011b70, DTContext{This: this})
				result = 0
				bb = 179
			}
		case 184:
			{
				d.DTInvoke(0x10011c90, DTContext{This: this})
				result = 0
				bb = 179
			}
		case 185:
			{
				bb = 76
			}
		case 186:
			{
				bb = 181
			}
		case 187:
			{
				bb = 182
			}
		case 188:
			{
				bb = 183
			}
		case 189:
			{
				bb = 184
			}
		case 190:
			{
				bb = 185
			}
		case 191:
			{
				bb = 179
			}
		case 192:
			{
				bb = 46
			}
		case 193:
			{
				bb = 38
			}
		case 194:
			{
				d.DTInvoke(0x10011d70, DTContext{This: this})
				result = 0
				bb = 193
			}
		case 195:
			{
				d.DTInvoke(0x10011e40, DTContext{This: this})
				result = 0
				bb = 193
			}
		case 196:
			{
				d.DTInvoke(0x10011f50, DTContext{This: this})
				result = 0
				bb = 193
			}
		case 197:
			{
				d.DTInvoke(0x10012000, DTContext{This: this})
				result = 0
				bb = 193
			}
		case 198:
			{
				d.DTInvoke(0x100120c0, DTContext{This: this})
				result = 0
				bb = 193
			}
		case 199:
			{
				bb = 76
			}
		case 200:
			{
				bb = 195
			}
		case 201:
			{
				bb = 196
			}
		case 202:
			{
				bb = 197
			}
		case 203:
			{
				bb = 198
			}
		case 204:
			{
				bb = 199
			}
		case 205:
			{
				bb = 193
			}
		case 206:
			{
				bb = 47
			}
		case 207:
			{
				bb = 38
			}
		case 208:
			{
				d.DTInvoke(0x100121e0, DTContext{This: this})
				result = 0
				bb = 207
			}
		case 209:
			{
				d.DTInvoke(0x100122b0, DTContext{This: this})
				result = 0
				bb = 207
			}
		case 210:
			{
				d.DTInvoke(0x100123c0, DTContext{This: this})
				result = 0
				bb = 207
			}
		case 211:
			{
				d.DTInvoke(0x100124e0, DTContext{This: this})
				result = 0
				bb = 207
			}
		case 212:
			{
				d.DTInvoke(0x100125b0, DTContext{This: this})
				result = 0
				bb = 207
			}
		case 213:
			{
				bb = 76
			}
		case 214:
			{
				bb = 209
			}
		case 215:
			{
				bb = 210
			}
		case 216:
			{
				bb = 211
			}
		case 217:
			{
				bb = 212
			}
		case 218:
			{
				bb = 213
			}
		case 219:
			{
				bb = 207
			}
		case 220:
			{
				bb = 48
			}
		case 221:
			{
				bb = 38
			}
		case 222:
			{
				d.DTInvoke(0x10012680, DTContext{This: this})
				result = 0
				bb = 221
			}
		case 223:
			{
				d.DTInvoke(0x100127a0, DTContext{This: this})
				result = 0
				bb = 221
			}
		case 224:
			{
				d.DTInvoke(0x100128b0, DTContext{This: this})
				result = 0
				bb = 221
			}
		case 225:
			{
				d.DTInvoke(0x10012980, DTContext{This: this})
				result = 0
				bb = 221
			}
		case 226:
			{
				d.DTInvoke(0x10012a60, DTContext{This: this})
				result = 0
				bb = 221
			}
		case 227:
			{
				bb = 76
			}
		case 228:
			{
				bb = 223
			}
		case 229:
			{
				bb = 224
			}
		case 230:
			{
				bb = 225
			}
		case 231:
			{
				bb = 226
			}
		case 232:
			{
				bb = 227
			}
		case 233:
			{
				bb = 221
			}
		case 234:
			{
				bb = 49
			}
		case 235:
			{
				bb = 38
			}
		case 236:
			{
				d.DTInvoke(0x10012b30, DTContext{This: this})
				result = 0
				bb = 235
			}
		case 237:
			{
				d.DTInvoke(0x10012c50, DTContext{This: this})
				result = 0
				bb = 235
			}
		case 238:
			{
				d.DTInvoke(0x10012d10, DTContext{This: this})
				result = 0
				bb = 235
			}
		case 239:
			{
				d.DTInvoke(0x10012df0, DTContext{This: this})
				result = 0
				bb = 235
			}
		case 240:
			{
				d.DTInvoke(0x10012ec0, DTContext{This: this})
				result = 0
				bb = 235
			}
		case 241:
			{
				bb = 76
			}
		case 242:
			{
				bb = 237
			}
		case 243:
			{
				bb = 238
			}
		case 244:
			{
				bb = 239
			}
		case 245:
			{
				bb = 240
			}
		case 246:
			{
				bb = 241
			}
		case 247:
			{
				bb = 235
			}
		case 248:
			{
				bb = 50
			}
		case 249:
			{
				bb = 38
			}
		case 250:
			{
				d.DTInvoke(0x10012f80, DTContext{This: this})
				result = 0
				bb = 249
			}
		case 251:
			{
				d.DTInvoke(0x10013040, DTContext{This: this})
				result = 0
				bb = 249
			}
		case 252:
			{
				d.DTInvoke(0x10013150, DTContext{This: this})
				result = 0
				bb = 249
			}
		case 253:
			{
				d.DTInvoke(0x100131f0, DTContext{This: this})
				result = 0
				bb = 249
			}
		case 254:
			{
				d.DTInvoke(0x100132b0, DTContext{This: this})
				result = 0
				bb = 249
			}
		case 255:
			{
				bb = 76
			}
		case 256:
			{
				bb = 251
			}
		case 257:
			{
				bb = 252
			}
		case 258:
			{
				bb = 253
			}
		case 259:
			{
				bb = 254
			}
		case 260:
			{
				bb = 255
			}
		case 261:
			{
				bb = 249
			}
		case 262:
			{
				bb = 51
			}
		case 263:
			{
				bb = 38
			}
		case 264:
			{
				d.DTInvoke(0x10013350, DTContext{This: this})
				result = 0
				bb = 263
			}
		case 265:
			{
				d.DTInvoke(0x10013400, DTContext{This: this})
				result = 0
				bb = 263
			}
		case 266:
			{
				d.DTInvoke(0x100134b0, DTContext{This: this})
				result = 0
				bb = 263
			}
		case 267:
			{
				d.DTInvoke(0x100135d0, DTContext{This: this})
				result = 0
				bb = 263
			}
		case 268:
			{
				d.DTInvoke(0x100136b0, DTContext{This: this})
				result = 0
				bb = 263
			}
		case 269:
			{
				bb = 76
			}
		case 270:
			{
				bb = 265
			}
		case 271:
			{
				bb = 266
			}
		case 272:
			{
				bb = 267
			}
		case 273:
			{
				bb = 268
			}
		case 274:
			{
				bb = 269
			}
		case 275:
			{
				bb = 263
			}
		case 276:
			{
				bb = 52
			}
		case 277:
			{
				bb = 38
			}
		case 278:
			{
				d.DTInvoke(0x10013870, DTContext{This: this})
				result = 0
				bb = 277
			}
		case 279:
			{
				d.DTInvoke(0x10013980, DTContext{This: this})
				result = 0
				bb = 277
			}
		case 280:
			{
				d.DTInvoke(0x10013a40, DTContext{This: this})
				result = 0
				bb = 277
			}
		case 281:
			{
				d.DTInvoke(0x10013ae0, DTContext{This: this})
				result = 0
				bb = 277
			}
		case 282:
			{
				d.DTInvoke(0x10013ba0, DTContext{This: this})
				bb = 76
			}
		case 283:
			{
				bb = 76
			}
		case 284:
			{
				bb = 279
			}
		case 285:
			{
				bb = 280
			}
		case 286:
			{
				bb = 281
			}
		case 287:
			{
				bb = 282
			}
		case 288:
			{
				bb = 283
			}
		case 289:
			{
				bb = 277
			}
		case 290:
			{
				bb = 53
			}
		case 291:
			{
				bb = 38
			}
		case 292:
			{
				return 0
			}
		default:
			{
				panic("unreachable")
			}
		}
	}
}

// `sub_1000E5E0` (168 bytes).
func (d *DTRuntime) DT0A0A0_f_1000e5e0(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 28)))
	v3 = d.DTRead32(uint32((v1 + 12)))
	v4 = int32(d.DTRead32((v2 + 1388)))
	d.DTWrite32((v2 + 1448), 1)
	d.DTWrite32((v2 + 1452), uint32(v4))
	d.DTWrite32((v2 + 1456), 0)
	d.DTWrite32((v2 + 1460), 0)
	d.DTWrite32((v2 + 1464), 1)
	d.DTWrite32((v2 + 1468), uint32(v4))
	d.DTWrite32((v2 + 1472), 0)
	d.DTWrite32((v2 + 1476), 0)
	if (int32(d.DTRead32(v3)) == 1) && (int32(d.DTRead32((v3 + 372))) != 99) {
		v5 = 0
		v6 = (v3 + 408)
	lbl1:
		for {
			if !(int32(d.DTRead32(v6)) != 0) {
				break lbl1
			}
			v5 = (v5 + 1)
			v6 = (v6 + 4)
			if !(v5 < 15) {
				break lbl1
			}
		}
		d.DTWrite32((v3 + (uint32((v5 + 102)) * 4)), 1)
		d.DTWrite32((v3 + (uint32((v5 + 117)) * 4)), 6)
	}
	d.DTInvoke(0x100074e0, DTContext{This: this, A2: int32(d.DTRead32((v2 + 1452))), A3: int32(d.DTRead32((v2 + 1456))), A4: int32(d.DTRead32((v2 + 1460)))})
	d.DTWrite32((v2 + 1048), 1)
	return 0
}

// `sub_1000E690` (120 bytes).
func (d *DTRuntime) DT0A0A0_f_1000e690(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 12)))
	v3 = d.DTRead32(uint32((v1 + 28)))
	v4 = int32(d.DTRead32((v3 + 1388)))
	d.DTWrite32((v3 + 1448), 1)
	d.DTWrite32((v3 + 1452), uint32(v4))
	d.DTWrite32((v3 + 1456), 0)
	d.DTWrite32((v3 + 1460), 1)
	d.DTWrite32((v3 + 1464), 1)
	d.DTWrite32((v3 + 1468), uint32(v4))
	d.DTWrite32((v3 + 1472), 0)
	d.DTWrite32((v3 + 1476), 1)
	if (int32(d.DTRead32(v2)) == 1) && (int32(d.DTRead32((v2 + 372))) != 99) {
		d.DTWrite32((v2 + 708), 55)
		d.DTWrite32((v2 + 712), 1)
	}
	d.DTInvoke(0x10013c90, DTContext{This: this})
	return 0
}

// `sub_1000E710` (488 bytes).
func (d *DTRuntime) DT0A0A0_f_1000e710(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	var v7 int32 = 0
	var v8 uint32 = 0
	var v9 int32 = 0
	var v10 uint32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 28)))
	v3 = d.DTRead32(uint32((v1 + 12)))
	v4 = int32(d.DTRead32((v2 + 1388)))
	d.DTWrite32((v2 + 1448), 1)
	d.DTWrite32((v2 + 1452), uint32(v4))
	d.DTWrite32((v2 + 1456), 0)
	d.DTWrite32((v2 + 1460), 2)
	d.DTWrite32((v2 + 1464), 1)
	d.DTWrite32((v2 + 1468), uint32(v4))
	d.DTWrite32((v2 + 1472), 0)
	d.DTWrite32((v2 + 1476), 2)
	d.DTWrite32((v2 + 1480), 0)
	if (int32(d.DTRead32(v3)) == 1) && (int32(d.DTRead32((v3 + 372))) != 99) {
		d.DTWrite32((v2 + 1480), 1)
	}
	d.DTWrite32((v2 + 1484), 0)
	if (int32(d.DTRead32((v3 + 716))) == 1) && (int32(d.DTRead32((v3 + 1088))) != 99) {
		d.DTWrite32((v2 + 1484), 1)
	}
	d.DTWrite32((v2 + 1488), 0)
	if (int32(d.DTRead32((v3 + 1432))) == 1) && (int32(d.DTRead32((v3 + 1804))) != 99) {
		d.DTWrite32((v2 + 1488), 1)
	}
	d.DTWrite32((v2 + 1492), 0)
	if (int32(d.DTRead32((v3 + 2148))) == 1) && (int32(d.DTRead32((v3 + 2520))) != 99) {
		d.DTWrite32((v2 + 1492), 1)
	}
	d.DTWrite32((v2 + 1496), 0)
	if (int32(d.DTRead32((v3 + 2864))) == 1) && (int32(d.DTRead32((v3 + 3236))) != 99) {
		d.DTWrite32((v2 + 1496), 1)
	}
	if (int32(d.DTRead32((v3 + 716))) == 1) && (int32(d.DTRead32((v3 + 1088))) != 99) {
		v5 = 0
		v6 = (v3 + 1124)
	lbl1:
		for {
			if !(int32(d.DTRead32(v6)) != 0) {
				break lbl1
			}
			v5 = (v5 + 1)
			v6 = (v6 + 4)
			if !(v5 < 15) {
				break lbl1
			}
		}
		d.DTWrite32((v3 + (uint32((v5 + 281)) * 4)), 2)
		d.DTWrite32((v3 + (uint32((v5 + 296)) * 4)), 5)
	}
	if (int32(d.DTRead32((v3 + 2148))) == 1) && (int32(d.DTRead32((v3 + 2520))) != 99) {
		v7 = 0
		v8 = (v3 + 2556)
	lbl2:
		for {
			if !(int32(d.DTRead32(v8)) != 0) {
				break lbl2
			}
			v7 = (v7 + 1)
			v8 = (v8 + 4)
			if !(v7 < 15) {
				break lbl2
			}
		}
		d.DTWrite32((v3 + (uint32((v7 + 639)) * 4)), 2)
		d.DTWrite32((v3 + (uint32((v7 + 654)) * 4)), 5)
	}
	if (int32(d.DTRead32((v3 + 2864))) == 1) && (int32(d.DTRead32((v3 + 3236))) != 99) {
		v9 = 0
		v10 = (v3 + 3272)
	lbl3:
		for {
			if !(int32(d.DTRead32(v10)) != 0) {
				break lbl3
			}
			v9 = (v9 + 1)
			v10 = (v10 + 4)
			if !(v9 < 15) {
				break lbl3
			}
		}
		d.DTWrite32((v3 + (uint32((v9 + 818)) * 4)), 2)
		d.DTWrite32((v3 + (uint32((v9 + 833)) * 4)), 5)
	}
	if ((int32(d.DTRead32((v2 + 1484))) == 1) || (int32(d.DTRead32((v2 + 1492))) == 1)) || (int32(d.DTRead32((v2 + 1496))) == 1) {
		d.DTInvoke(0x100074e0, DTContext{This: this, A2: int32(d.DTRead32((v2 + 1452))), A3: int32(d.DTRead32((v2 + 1456))), A4: int32(d.DTRead32((v2 + 1460)))})
	}
	d.DTWrite32((v2 + 1048), 1)
	return 0
}

// `sub_1000E900` (134 bytes).
func (d *DTRuntime) DT0A0A0_f_1000e900(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 12)))
	v3 = d.DTRead32(uint32((v1 + 28)))
	v4 = int32(d.DTRead32((v3 + 1388)))
	d.DTWrite32((v3 + 1448), 1)
	d.DTWrite32((v3 + 1452), uint32(v4))
	d.DTWrite32((v3 + 1456), 0)
	d.DTWrite32((v3 + 1460), 3)
	d.DTWrite32((v3 + 1464), 1)
	d.DTWrite32((v3 + 1468), uint32(v4))
	d.DTWrite32((v3 + 1472), 0)
	d.DTWrite32((v3 + 1476), 3)
	if (int32(d.DTRead32(v2)) == 1) && (int32(d.DTRead32((v2 + 372))) != 99) {
		d.DTWrite32((v2 + 708), 56)
		d.DTWrite32((v2 + 712), 1)
	}
	d.DTInvoke(0x10013c90, DTContext{This: this})
	return 0
}

// `sub_1000E990` (310 bytes).
func (d *DTRuntime) DT0A0A0_f_1000e990(this uint32) int32 {
	var v2 int32 = 0
	var v3 uint32 = 0
	var v4 uint32 = 0
	var v5 int32 = 0
	v2 = int32(d.DTRead32(d.DTRead32(this)))
	v3 = d.DTRead32(uint32((v2 + 28)))
	v4 = d.DTRead32(uint32((v2 + 12)))
	v5 = int32(d.DTRead32((v3 + 1388)))
	d.DTWrite32((v3 + 1448), 1)
	d.DTWrite32((v3 + 1452), uint32(v5))
	d.DTWrite32((v3 + 1456), 0)
	d.DTWrite32((v3 + 1460), 4)
	d.DTWrite32((v3 + 1464), 1)
	d.DTWrite32((v3 + 1468), uint32(v5))
	d.DTWrite32((v3 + 1472), 0)
	d.DTWrite32((v3 + 1476), 4)
	d.DTWrite32((v3 + 1480), 0)
	if (int32(d.DTRead32(v4)) == 1) && (int32(d.DTRead32((v4 + 372))) != 99) {
		d.DTWrite32((v3 + 1480), 1)
	}
	d.DTWrite32((v3 + 1484), 0)
	if (int32(d.DTRead32((v4 + 716))) == 1) && (int32(d.DTRead32((v4 + 1088))) != 99) {
		d.DTWrite32((v3 + 1484), 1)
	}
	d.DTWrite32((v3 + 1488), 0)
	if (int32(d.DTRead32((v4 + 1432))) == 1) && (int32(d.DTRead32((v4 + 1804))) != 99) {
		d.DTWrite32((v3 + 1488), 1)
	}
	d.DTWrite32((v3 + 1492), 0)
	if (int32(d.DTRead32((v4 + 2148))) == 1) && (int32(d.DTRead32((v4 + 2520))) != 99) {
		d.DTWrite32((v3 + 1492), 1)
	}
	d.DTWrite32((v3 + 1496), 0)
	if (int32(d.DTRead32((v4 + 2864))) == 1) && (int32(d.DTRead32((v4 + 3236))) != 99) {
		d.DTWrite32((v3 + 1496), 1)
	}
	if !(int32(d.DTRead32((v3 + 1496))) != 0) {
		d.DTWrite32((v4 + 3548), 0)
		d.DTWrite32((v4 + 3552), 0)
		d.DTWrite32((v4 + 3556), 0)
		d.DTInvoke(0x100165d0, DTContext{This: this})
		d.DTInvoke(0x100074e0, DTContext{This: this, A2: int32(d.DTRead32((v3 + 1452))), A3: int32(d.DTRead32((v3 + 1456))), A4: int32(d.DTRead32((v3 + 1460)))})
	}
	d.DTWrite32((v3 + 1048), 1)
	return 0
}

// `sub_1000EAD0` (191 bytes).
func (d *DTRuntime) DT0A0A0_f_1000ead0(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 12)))
	v3 = d.DTRead32(uint32((v1 + 28)))
	v4 = int32(d.DTRead32((v3 + 1388)))
	d.DTWrite32((v3 + 1448), 1)
	d.DTWrite32((v3 + 1452), uint32(v4))
	d.DTWrite32((v3 + 1456), 0)
	d.DTWrite32((v3 + 1460), 5)
	d.DTWrite32((v3 + 1464), 1)
	d.DTWrite32((v3 + 1468), uint32(v4))
	d.DTWrite32((v3 + 1472), 0)
	d.DTWrite32((v3 + 1476), 5)
	if (int32(d.DTRead32(v2)) == 1) && (int32(d.DTRead32((v2 + 372))) != 99) {
		v5 = 0
		v6 = (v2 + 592)
	lbl1:
		for {
			if !(int32(d.DTRead32(v6)) != 0) {
				break lbl1
			}
			v5 = (v5 + 1)
			v6 = (v6 + 4)
			if !(v5 < 3) {
				break lbl1
			}
		}
		d.DTWrite32((v2 + (uint32((v5 + 148)) * 4)), 35)
		d.DTWrite32((v2 + (uint32((v5 + 151)) * 4)), 2)
		d.DTWrite32((v2 + (uint32((v5 + 154)) * 4)), uint32(int32(d.DTRead32((v3 + 180)))))
	}
	d.DTInvoke(0x100074e0, DTContext{This: this, A2: int32(d.DTRead32((v3 + 1452))), A3: int32(d.DTRead32((v3 + 1456))), A4: int32(d.DTRead32((v3 + 1460)))})
	return 0
}

// `sub_1000EB90` (423 bytes).
func (d *DTRuntime) DT0A0A0_f_1000eb90(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	var v7 int32 = 0
	var v8 uint32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 28)))
	v3 = d.DTRead32(uint32((v1 + 12)))
	v4 = int32(d.DTRead32((v2 + 1388)))
	d.DTWrite32((v2 + 1448), 1)
	d.DTWrite32((v2 + 1452), uint32(v4))
	d.DTWrite32((v2 + 1456), 0)
	d.DTWrite32((v2 + 1460), 6)
	d.DTWrite32((v2 + 1464), 1)
	d.DTWrite32((v2 + 1468), uint32(v4))
	d.DTWrite32((v2 + 1472), 0)
	d.DTWrite32((v2 + 1476), 6)
	d.DTWrite32((v2 + 1480), 0)
	if (int32(d.DTRead32(v3)) == 1) && (int32(d.DTRead32((v3 + 372))) != 99) {
		d.DTWrite32((v2 + 1480), 1)
	}
	d.DTWrite32((v2 + 1484), 0)
	if (int32(d.DTRead32((v3 + 716))) == 1) && (int32(d.DTRead32((v3 + 1088))) != 99) {
		d.DTWrite32((v2 + 1484), 1)
	}
	d.DTWrite32((v2 + 1488), 0)
	if (int32(d.DTRead32((v3 + 1432))) == 1) && (int32(d.DTRead32((v3 + 1804))) != 99) {
		d.DTWrite32((v2 + 1488), 1)
	}
	d.DTWrite32((v2 + 1492), 0)
	if (int32(d.DTRead32((v3 + 2148))) == 1) && (int32(d.DTRead32((v3 + 2520))) != 99) {
		d.DTWrite32((v2 + 1492), 1)
	}
	d.DTWrite32((v2 + 1496), 0)
	if (int32(d.DTRead32((v3 + 2864))) == 1) && (int32(d.DTRead32((v3 + 3236))) != 99) {
		d.DTWrite32((v2 + 1496), 1)
	}
	if int32(d.DTRead32((v2 + 1484))) == 1 {
		if (int32(d.DTRead32(v3)) == 1) && (int32(d.DTRead32((v3 + 372))) != 99) {
			v5 = 0
			v6 = (v3 + 408)
		lbl1:
			for {
				if !(int32(d.DTRead32(v6)) != 0) {
					break lbl1
				}
				v5 = (v5 + 1)
				v6 = (v6 + 4)
				if !(v5 < 15) {
					break lbl1
				}
			}
			d.DTWrite32((v3 + (uint32((v5 + 102)) * 4)), 3)
			d.DTWrite32((v3 + (uint32((v5 + 117)) * 4)), 6)
		}
		if (int32(d.DTRead32((v3 + 716))) == 1) && (int32(d.DTRead32((v3 + 1088))) != 99) {
			v7 = 0
			v8 = (v3 + 1124)
		lbl2:
			for {
				if !(int32(d.DTRead32(v8)) != 0) {
					break lbl2
				}
				v7 = (v7 + 1)
				v8 = (v8 + 4)
				if !(v7 < 15) {
					break lbl2
				}
			}
			d.DTWrite32((v3 + (uint32((v7 + 281)) * 4)), 3)
			d.DTWrite32((v3 + (uint32((v7 + 296)) * 4)), 5)
		}
		d.DTInvoke(0x100074e0, DTContext{This: this, A2: int32(d.DTRead32((v2 + 1452))), A3: int32(d.DTRead32((v2 + 1456))), A4: int32(d.DTRead32((v2 + 1460)))})
		d.DTWrite32((v2 + 1048), 1)
		return 0
	} else {
		d.DTWrite32((v2 + 1048), 1)
		return 0
	}
	return 0
}

// `sub_1000ED40` (352 bytes).
func (d *DTRuntime) DT0A0A0_f_1000ed40(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 28)))
	v3 = d.DTRead32(uint32((v1 + 12)))
	v4 = int32(d.DTRead32((v2 + 1388)))
	d.DTWrite32((v2 + 1448), 1)
	d.DTWrite32((v2 + 1452), uint32(v4))
	d.DTWrite32((v2 + 1456), 0)
	d.DTWrite32((v2 + 1460), 7)
	d.DTWrite32((v2 + 1464), 1)
	d.DTWrite32((v2 + 1468), uint32(v4))
	d.DTWrite32((v2 + 1472), 0)
	d.DTWrite32((v2 + 1476), 7)
	d.DTWrite32((v2 + 1480), 0)
	if (int32(d.DTRead32(v3)) == 1) && (int32(d.DTRead32((v3 + 372))) != 99) {
		d.DTWrite32((v2 + 1480), 1)
	}
	d.DTWrite32((v2 + 1484), 0)
	if (int32(d.DTRead32((v3 + 716))) == 1) && (int32(d.DTRead32((v3 + 1088))) != 99) {
		d.DTWrite32((v2 + 1484), 1)
	}
	d.DTWrite32((v2 + 1488), 0)
	if (int32(d.DTRead32((v3 + 1432))) == 1) && (int32(d.DTRead32((v3 + 1804))) != 99) {
		d.DTWrite32((v2 + 1488), 1)
	}
	d.DTWrite32((v2 + 1492), 0)
	if (int32(d.DTRead32((v3 + 2148))) == 1) && (int32(d.DTRead32((v3 + 2520))) != 99) {
		d.DTWrite32((v2 + 1492), 1)
	}
	d.DTWrite32((v2 + 1496), 0)
	if (int32(d.DTRead32((v3 + 2864))) == 1) && (int32(d.DTRead32((v3 + 3236))) != 99) {
		d.DTWrite32((v2 + 1496), 1)
	}
	if !(int32(d.DTRead32((v2 + 1496))) != 0) {
		d.DTInvoke(0x10016930, DTContext{This: this})
		v5 = 0
		v6 = (v3 + 3548)
	lbl1:
		for {
			if !(int32(d.DTRead32(v6)) != 0) {
				break lbl1
			}
			v5 = (v5 + 1)
			v6 = (v6 + 4)
			if !(v5 < 1) {
				break lbl1
			}
		}
		d.DTWrite32((v3 + (uint32((v5 + 887)) * 4)), 50)
		d.DTWrite32((v3 + (uint32((v5 + 888)) * 4)), uint32(4294967295))
		d.DTWrite32((v3 + (uint32((v5 + 889)) * 4)), uint32(int32(d.DTRead32((v2 + 180)))))
		d.DTInvoke(0x100074e0, DTContext{This: this, A2: int32(d.DTRead32((v2 + 1452))), A3: int32(d.DTRead32((v2 + 1456))), A4: int32(d.DTRead32((v2 + 1460)))})
	}
	d.DTWrite32((v2 + 1048), 1)
	return 0
}

// `sub_1000EEA0` (256 bytes).
func (d *DTRuntime) DT0A0A0_f_1000eea0(this uint32) int32 {
	var fp uint32 = d.DTEnter(16)
	var r int32 = d.DT0A0A0_f_1000eea0_body(fp, this)
	d.DTLeave(16)
	return r
}

func (d *DTRuntime) DT0A0A0_f_1000eea0_body(fp uint32, this uint32) int32 {
	var v2 int32 = 0
	var v3 uint32 = 0
	var v4 uint32 = 0
	var v5 int32 = 0
	var v6 int32 = 0
	var v7 uint32 = 0
	v2 = int32(d.DTRead32(d.DTRead32(this)))
	v3 = d.DTRead32(uint32((v2 + 28)))
	v4 = d.DTRead32(uint32((v2 + 12)))
	v5 = int32(d.DTRead32((v3 + 1388)))
	d.DTWrite32((v3 + 1460), 8)
	d.DTWrite32((v3 + 1476), 8)
	d.DTWrite32((v3 + 1448), 1)
	d.DTWrite32((v3 + 1452), uint32(v5))
	d.DTWrite32((v3 + 1456), 0)
	d.DTWrite32((v3 + 1464), 1)
	d.DTWrite32((v3 + 1468), uint32(v5))
	d.DTWrite32((v3 + 1472), 0)
	d.DTInvoke(0x10006b10, DTContext{This: this, A2: v5, A3: int32((fp + 0))})
	if int32(int8(d.DTRead8((fp + 0)))) == 1 {
		d.DTWrite32((v3 + 1480), 1)
		if (int32(d.DTRead32(v4)) == 1) && (int32(d.DTRead32((v4 + 372))) != 99) {
			v6 = 0
			v7 = (v4 + 408)
		lbl1:
			for {
				if !(int32(d.DTRead32(v7)) != 0) {
					break lbl1
				}
				v6 = (v6 + 1)
				v7 = (v7 + 4)
				if !(v6 < 15) {
					break lbl1
				}
			}
			d.DTWrite32((v4 + (uint32((v6 + 102)) * 4)), 4)
			d.DTWrite32((v4 + (uint32((v6 + 117)) * 4)), 11)
		}
		d.DTInvoke(0x100074e0, DTContext{This: this, A2: int32(d.DTRead32((v3 + 1452))), A3: int32(d.DTRead32((v3 + 1456))), A4: int32(d.DTRead32((v3 + 1460)))})
		d.DTWrite32((v3 + 1048), 1)
		return 0
	} else {
		if !(int8(d.DTRead8((fp + 0))) != 0) {
			d.DTWrite32((v3 + 1480), 0)
		}
		d.DTWrite32((v3 + 1048), 1)
		return 0
	}
	return 0
}

// `sub_1000EFA0` (134 bytes).
func (d *DTRuntime) DT0A0A0_f_1000efa0(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 12)))
	v3 = d.DTRead32(uint32((v1 + 28)))
	v4 = int32(d.DTRead32((v3 + 1388)))
	d.DTWrite32((v3 + 1448), 1)
	d.DTWrite32((v3 + 1452), uint32(v4))
	d.DTWrite32((v3 + 1456), 0)
	d.DTWrite32((v3 + 1460), 9)
	d.DTWrite32((v3 + 1464), 1)
	d.DTWrite32((v3 + 1468), uint32(v4))
	d.DTWrite32((v3 + 1472), 0)
	d.DTWrite32((v3 + 1476), 9)
	if (int32(d.DTRead32(v2)) == 1) && (int32(d.DTRead32((v2 + 372))) != 99) {
		d.DTWrite32((v2 + 708), 57)
		d.DTWrite32((v2 + 712), 1)
	}
	d.DTInvoke(0x10013c90, DTContext{This: this})
	return 0
}

// `sub_1000F030` (181 bytes).
func (d *DTRuntime) DT0A0A0_f_1000f030(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 28)))
	v3 = d.DTRead32(uint32((v1 + 12)))
	v4 = int32(d.DTRead32((v2 + 1388)))
	d.DTWrite32((v2 + 1448), 1)
	d.DTWrite32((v2 + 1452), uint32(v4))
	d.DTWrite32((v2 + 1456), 1)
	d.DTWrite32((v2 + 1460), 0)
	d.DTWrite32((v2 + 1464), 1)
	d.DTWrite32((v2 + 1468), uint32(v4))
	d.DTWrite32((v2 + 1472), 1)
	d.DTWrite32((v2 + 1476), 0)
	if (int32(d.DTRead32((v3 + 716))) == 1) && (int32(d.DTRead32((v3 + 1088))) != 99) {
		v5 = 0
		v6 = (v3 + 1124)
	lbl1:
		for {
			if !(int32(d.DTRead32(v6)) != 0) {
				break lbl1
			}
			v5 = (v5 + 1)
			v6 = (v6 + 4)
			if !(v5 < 15) {
				break lbl1
			}
		}
		d.DTWrite32((v3 + (uint32((v5 + 281)) * 4)), 5)
		d.DTWrite32((v3 + (uint32((v5 + 296)) * 4)), 6)
	}
	d.DTInvoke(0x100074e0, DTContext{This: this, A2: int32(d.DTRead32((v2 + 1452))), A3: int32(d.DTRead32((v2 + 1456))), A4: int32(d.DTRead32((v2 + 1460)))})
	d.DTWrite32((v2 + 1048), 1)
	return 0
}

// `sub_1000F0F0` (116 bytes).
func (d *DTRuntime) DT0A0A0_f_1000f0f0(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 12)))
	v3 = d.DTRead32(uint32((v1 + 28)))
	v4 = int32(d.DTRead32((v3 + 1388)))
	d.DTWrite32((v3 + 1448), 1)
	d.DTWrite32((v3 + 1452), uint32(v4))
	d.DTWrite32((v3 + 1456), 1)
	d.DTWrite32((v3 + 1460), 1)
	d.DTWrite32((v3 + 1464), 1)
	d.DTWrite32((v3 + 1468), uint32(v4))
	d.DTWrite32((v3 + 1472), 1)
	d.DTWrite32((v3 + 1476), 1)
	if (int32(d.DTRead32((v2 + 716))) == 1) && (int32(d.DTRead32((v2 + 1088))) != 99) {
		d.DTWrite32((v2 + 1424), 58)
		d.DTWrite32((v2 + 1428), 1)
	}
	d.DTInvoke(0x10013c90, DTContext{This: this})
	return 0
}

// `sub_1000F170` (194 bytes).
func (d *DTRuntime) DT0A0A0_f_1000f170(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 28)))
	v3 = d.DTRead32(uint32((v1 + 12)))
	v4 = int32(d.DTRead32((v2 + 1388)))
	d.DTWrite32((v2 + 1448), 1)
	d.DTWrite32((v2 + 1452), uint32(v4))
	d.DTWrite32((v2 + 1456), 1)
	d.DTWrite32((v2 + 1460), 2)
	d.DTWrite32((v2 + 1464), 1)
	d.DTWrite32((v2 + 1468), uint32(v4))
	d.DTWrite32((v2 + 1472), 1)
	d.DTWrite32((v2 + 1476), 2)
	if (int32(d.DTRead32((v3 + 716))) == 1) && (int32(d.DTRead32((v3 + 1088))) != 99) {
		v5 = 0
		v6 = (v3 + 1308)
	lbl1:
		for {
			if !(int32(d.DTRead32(v6)) != 0) {
				break lbl1
			}
			v5 = (v5 + 1)
			v6 = (v6 + 4)
			if !(v5 < 3) {
				break lbl1
			}
		}
		d.DTWrite32((v3 + (uint32((v5 + 327)) * 4)), 36)
		d.DTWrite32((v3 + (uint32((v5 + 330)) * 4)), 2)
		d.DTWrite32((v3 + (uint32((v5 + 333)) * 4)), uint32(int32(d.DTRead32((v2 + 180)))))
	}
	d.DTInvoke(0x100074e0, DTContext{This: this, A2: int32(d.DTRead32((v2 + 1452))), A3: int32(d.DTRead32((v2 + 1456))), A4: int32(d.DTRead32((v2 + 1460)))})
	d.DTWrite32((v2 + 1048), 1)
	return 0
}

// `sub_1000F240` (337 bytes).
func (d *DTRuntime) DT0A0A0_f_1000f240(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 28)))
	v3 = d.DTRead32(uint32((v1 + 12)))
	v4 = int32(d.DTRead32((v2 + 1388)))
	d.DTWrite32((v2 + 1448), 1)
	d.DTWrite32((v2 + 1452), uint32(v4))
	d.DTWrite32((v2 + 1456), 1)
	d.DTWrite32((v2 + 1460), 3)
	d.DTWrite32((v2 + 1464), 1)
	d.DTWrite32((v2 + 1468), uint32(v4))
	d.DTWrite32((v2 + 1472), 1)
	d.DTWrite32((v2 + 1476), 3)
	d.DTWrite32((v2 + 1480), 0)
	if (int32(d.DTRead32(v3)) == 1) && (int32(d.DTRead32((v3 + 372))) != 99) {
		d.DTWrite32((v2 + 1480), 1)
	}
	d.DTWrite32((v2 + 1484), 0)
	if (int32(d.DTRead32((v3 + 716))) == 1) && (int32(d.DTRead32((v3 + 1088))) != 99) {
		d.DTWrite32((v2 + 1484), 1)
	}
	d.DTWrite32((v2 + 1488), 0)
	if (int32(d.DTRead32((v3 + 1432))) == 1) && (int32(d.DTRead32((v3 + 1804))) != 99) {
		d.DTWrite32((v2 + 1488), 1)
	}
	d.DTWrite32((v2 + 1492), 0)
	if (int32(d.DTRead32((v3 + 2148))) == 1) && (int32(d.DTRead32((v3 + 2520))) != 99) {
		d.DTWrite32((v2 + 1492), 1)
	}
	d.DTWrite32((v2 + 1496), 0)
	if (int32(d.DTRead32((v3 + 2864))) == 1) && (int32(d.DTRead32((v3 + 3236))) != 99) {
		d.DTWrite32((v2 + 1496), 1)
	}
	if int32(d.DTRead32((v2 + 1492))) == 1 {
		if (int32(d.DTRead32((v3 + 716))) == 1) && (int32(d.DTRead32((v3 + 1088))) != 99) {
			v5 = 0
			v6 = (v3 + 1344)
		lbl1:
			for {
				if !(int32(d.DTRead32(v6)) != 0) {
					break lbl1
				}
				v5 = (v5 + 1)
				v6 = (v6 + 4)
				if !(v5 < 2) {
					break lbl1
				}
			}
			d.DTWrite32((v3 + (uint32((v5 + 336)) * 4)), 41)
			d.DTWrite32((v3 + (uint32((v5 + 338)) * 4)), uint32(4294967295))
		}
		d.DTInvoke(0x100074e0, DTContext{This: this, A2: int32(d.DTRead32((v2 + 1452))), A3: int32(d.DTRead32((v2 + 1456))), A4: int32(d.DTRead32((v2 + 1460)))})
	}
	d.DTWrite32((v2 + 1048), 1)
	return 0
}

// `sub_1000F3A0` (124 bytes).
func (d *DTRuntime) DT0A0A0_f_1000f3a0(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 12)))
	v3 = d.DTRead32(uint32((v1 + 28)))
	v4 = int32(d.DTRead32((v3 + 1388)))
	d.DTWrite32((v3 + 1448), 1)
	d.DTWrite32((v3 + 1452), uint32(v4))
	d.DTWrite32((v3 + 1456), 1)
	d.DTWrite32((v3 + 1460), 4)
	d.DTWrite32((v3 + 1464), 1)
	d.DTWrite32((v3 + 1468), uint32(v4))
	d.DTWrite32((v3 + 1472), 1)
	d.DTWrite32((v3 + 1476), 4)
	if (int32(d.DTRead32((v2 + 716))) == 1) && (int32(d.DTRead32((v2 + 1088))) != 99) {
		d.DTWrite32((v2 + 1424), 59)
		d.DTWrite32((v2 + 1428), 1)
	}
	d.DTInvoke(0x10013c90, DTContext{This: this})
	return 0
}

// `sub_1000F420` (191 bytes).
func (d *DTRuntime) DT0A0A0_f_1000f420(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 28)))
	v3 = d.DTRead32(uint32((v1 + 12)))
	v4 = int32(d.DTRead32((v2 + 1388)))
	d.DTWrite32((v2 + 1448), 1)
	d.DTWrite32((v2 + 1452), uint32(v4))
	d.DTWrite32((v2 + 1456), 1)
	d.DTWrite32((v2 + 1460), 5)
	d.DTWrite32((v2 + 1464), 1)
	d.DTWrite32((v2 + 1468), uint32(v4))
	d.DTWrite32((v2 + 1472), 1)
	d.DTWrite32((v2 + 1476), 5)
	if (int32(d.DTRead32((v3 + 716))) == 1) && (int32(d.DTRead32((v3 + 1088))) != 99) {
		v5 = 0
		v6 = (v3 + 1308)
	lbl1:
		for {
			if !(int32(d.DTRead32(v6)) != 0) {
				break lbl1
			}
			v5 = (v5 + 1)
			v6 = (v6 + 4)
			if !(v5 < 3) {
				break lbl1
			}
		}
		d.DTWrite32((v3 + (uint32((v5 + 327)) * 4)), 37)
		d.DTWrite32((v3 + (uint32((v5 + 330)) * 4)), 3)
		d.DTWrite32((v3 + (uint32((v5 + 333)) * 4)), uint32(int32(d.DTRead32((v2 + 180)))))
	}
	d.DTInvoke(0x100074e0, DTContext{This: this, A2: int32(d.DTRead32((v2 + 1452))), A3: int32(d.DTRead32((v2 + 1456))), A4: int32(d.DTRead32((v2 + 1460)))})
	d.DTWrite32((v2 + 1048), 1)
	return 0
}

// `sub_1000F4E0` (191 bytes).
func (d *DTRuntime) DT0A0A0_f_1000f4e0(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 28)))
	v3 = d.DTRead32(uint32((v1 + 12)))
	v4 = int32(d.DTRead32((v2 + 1388)))
	d.DTWrite32((v2 + 1448), 1)
	d.DTWrite32((v2 + 1452), uint32(v4))
	d.DTWrite32((v2 + 1456), 1)
	d.DTWrite32((v2 + 1460), 6)
	d.DTWrite32((v2 + 1464), 1)
	d.DTWrite32((v2 + 1468), uint32(v4))
	d.DTWrite32((v2 + 1472), 1)
	d.DTWrite32((v2 + 1476), 6)
	if (int32(d.DTRead32((v3 + 716))) == 1) && (int32(d.DTRead32((v3 + 1088))) != 99) {
		v5 = 0
		v6 = (v3 + 1308)
	lbl1:
		for {
			if !(int32(d.DTRead32(v6)) != 0) {
				break lbl1
			}
			v5 = (v5 + 1)
			v6 = (v6 + 4)
			if !(v5 < 3) {
				break lbl1
			}
		}
		d.DTWrite32((v3 + (uint32((v5 + 327)) * 4)), 38)
		d.DTWrite32((v3 + (uint32((v5 + 330)) * 4)), 3)
		d.DTWrite32((v3 + (uint32((v5 + 333)) * 4)), uint32(int32(d.DTRead32((v2 + 180)))))
	}
	d.DTInvoke(0x100074e0, DTContext{This: this, A2: int32(d.DTRead32((v2 + 1452))), A3: int32(d.DTRead32((v2 + 1456))), A4: int32(d.DTRead32((v2 + 1460)))})
	d.DTWrite32((v2 + 1048), 1)
	return 0
}

// `sub_1000F5A0` (173 bytes).
func (d *DTRuntime) DT0A0A0_f_1000f5a0(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 12)))
	v3 = d.DTRead32(uint32((v1 + 28)))
	v4 = int32(d.DTRead32((v3 + 1388)))
	d.DTWrite32((v3 + 1448), 1)
	d.DTWrite32((v3 + 1452), uint32(v4))
	d.DTWrite32((v3 + 1456), 1)
	d.DTWrite32((v3 + 1460), 7)
	d.DTWrite32((v3 + 1464), 1)
	d.DTWrite32((v3 + 1468), uint32(v4))
	d.DTWrite32((v3 + 1472), 1)
	d.DTWrite32((v3 + 1476), 7)
	if (int32(d.DTRead32((v2 + 716))) == 1) && (int32(d.DTRead32((v2 + 1088))) != 99) {
		v5 = 0
		v6 = (v2 + 1384)
	lbl1:
		for {
			if !(int32(d.DTRead32(v6)) != 0) {
				break lbl1
			}
			v5 = (v5 + 1)
			v6 = (v6 + 4)
			if !(v5 < 2) {
				break lbl1
			}
		}
		d.DTWrite32((v2 + (uint32((v5 + 346)) * 4)), 48)
		d.DTWrite32((v2 + (uint32((v5 + 348)) * 4)), 3)
	}
	d.DTInvoke(0x100074e0, DTContext{This: this, A2: int32(d.DTRead32((v3 + 1452))), A3: int32(d.DTRead32((v3 + 1456))), A4: int32(d.DTRead32((v3 + 1460)))})
	return 0
}

// `sub_1000F650` (124 bytes).
func (d *DTRuntime) DT0A0A0_f_1000f650(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 12)))
	v3 = d.DTRead32(uint32((v1 + 28)))
	v4 = int32(d.DTRead32((v3 + 1388)))
	d.DTWrite32((v3 + 1448), 1)
	d.DTWrite32((v3 + 1452), uint32(v4))
	d.DTWrite32((v3 + 1456), 1)
	d.DTWrite32((v3 + 1460), 8)
	d.DTWrite32((v3 + 1464), 1)
	d.DTWrite32((v3 + 1468), uint32(v4))
	d.DTWrite32((v3 + 1472), 1)
	d.DTWrite32((v3 + 1476), 8)
	if (int32(d.DTRead32((v2 + 716))) == 1) && (int32(d.DTRead32((v2 + 1088))) != 99) {
		d.DTWrite32((v2 + 1424), 60)
		d.DTWrite32((v2 + 1428), 1)
	}
	d.DTInvoke(0x10013c90, DTContext{This: this})
	return 0
}

// `sub_1000F6D0` (175 bytes).
func (d *DTRuntime) DT0A0A0_f_1000f6d0(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 28)))
	v3 = d.DTRead32(uint32((v1 + 12)))
	v4 = int32(d.DTRead32((v2 + 1388)))
	d.DTWrite32((v2 + 1448), 1)
	d.DTWrite32((v2 + 1452), uint32(v4))
	d.DTWrite32((v2 + 1456), 1)
	d.DTWrite32((v2 + 1460), 9)
	d.DTWrite32((v2 + 1464), 1)
	d.DTWrite32((v2 + 1468), uint32(v4))
	d.DTWrite32((v2 + 1472), 1)
	d.DTWrite32((v2 + 1476), 9)
	if (int32(d.DTRead32((v3 + 716))) == 1) && (int32(d.DTRead32((v3 + 1088))) != 99) {
		v5 = 0
		v6 = (v3 + 1124)
	lbl1:
		for {
			if !(int32(d.DTRead32(v6)) != 0) {
				break lbl1
			}
			v5 = (v5 + 1)
			v6 = (v6 + 4)
			if !(v5 < 15) {
				break lbl1
			}
		}
		d.DTWrite32((v3 + (uint32((v5 + 281)) * 4)), 6)
		d.DTWrite32((v3 + (uint32((v5 + 296)) * 4)), 6)
	}
	d.DTInvoke(0x100074e0, DTContext{This: this, A2: int32(d.DTRead32((v2 + 1452))), A3: int32(d.DTRead32((v2 + 1456))), A4: int32(d.DTRead32((v2 + 1460)))})
	d.DTWrite32((v2 + 1048), 1)
	return 0
}

// `sub_1000F780` (186 bytes).
func (d *DTRuntime) DT0A0A0_f_1000f780(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 28)))
	v3 = d.DTRead32(uint32((v1 + 12)))
	v4 = int32(d.DTRead32((v2 + 1388)))
	d.DTWrite32((v2 + 1448), 1)
	d.DTWrite32((v2 + 1452), uint32(v4))
	d.DTWrite32((v2 + 1456), 2)
	d.DTWrite32((v2 + 1460), 0)
	d.DTWrite32((v2 + 1464), 1)
	d.DTWrite32((v2 + 1468), uint32(v4))
	d.DTWrite32((v2 + 1472), 2)
	d.DTWrite32((v2 + 1476), 0)
	if (int32(d.DTRead32((v3 + 1432))) == 1) && (int32(d.DTRead32((v3 + 1804))) != 99) {
		v5 = 0
		v6 = (v3 + 1840)
	lbl1:
		for {
			if !(int32(d.DTRead32(v6)) != 0) {
				break lbl1
			}
			v5 = (v5 + 1)
			v6 = (v6 + 4)
			if !(v5 < 15) {
				break lbl1
			}
		}
		d.DTWrite32((v3 + (uint32((v5 + 460)) * 4)), 7)
		d.DTWrite32((v3 + (uint32((v5 + 475)) * 4)), 6)
	}
	d.DTInvoke(0x100074e0, DTContext{This: this, A2: int32(d.DTRead32((v2 + 1452))), A3: int32(d.DTRead32((v2 + 1456))), A4: int32(d.DTRead32((v2 + 1460)))})
	d.DTWrite32((v2 + 1048), 1)
	return 0
}

// `sub_1000F840` (124 bytes).
func (d *DTRuntime) DT0A0A0_f_1000f840(this uint32) int32 {
	var v1 int32 = 0
	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	v1 = int32(d.DTRead32(d.DTRead32(this)))
	v2 = d.DTRead32(uint32((v1 + 12)))
	v3 = d.DTRead32(uint32((v1 + 28)))
	v4 = int32(d.DTRead32((v3 + 1388)))
	d.DTWrite32((v3 + 1448), 1)
	d.DTWrite32((v3 + 1452), uint32(v4))
	d.DTWrite32((v3 + 1456), 2)
	d.DTWrite32((v3 + 1460), 1)
	d.DTWrite32((v3 + 1464), 1)
	d.DTWrite32((v3 + 1468), uint32(v4))
	d.DTWrite32((v3 + 1472), 2)
	d.DTWrite32((v3 + 1476), 1)
	if (int32(d.DTRead32((v2 + 1432))) == 1) && (int32(d.DTRead32((v2 + 1804))) != 99) {
		d.DTWrite32((v2 + 2140), 61)
		d.DTWrite32((v2 + 2144), 1)
	}
	d.DTInvoke(0x10013c90, DTContext{This: this})
	return 0
}

// init registers every entry point of this file under its dt00.dll
// address; the dispatcher (DTCall) and other files reach them there.
func init() {
	DTRegisterMethod(0x1000a0a0, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000a0a0(c.This, c.A2, c.A3, c.A4)
	})
	DTRegisterMethod(0x1000a260, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000a260(c.This, c.A2, c.A3, c.A4)
	})
	DTRegisterMethod(0x1000a3c0, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000a3c0(c.This, c.A2)
	})
	DTRegisterMethod(0x1000a480, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000a480(c.This)
	})
	DTRegisterMethod(0x1000a5f0, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000a5f0(c.This)
	})
	DTRegisterMethod(0x1000a660, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000a660(c.This)
	})
	DTRegisterMethod(0x1000a6f0, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000a6f0(c.This)
	})
	DTRegisterMethod(0x1000b5e0, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000b5e0(c.This)
	})
	DTRegisterMethod(0x1000c1c0, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000c1c0(c.This)
	})
	DTRegisterMethod(0x1000c210, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000c210(c.This)
	})
	DTRegisterMethod(0x1000c530, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000c530(c.This)
	})
	DTRegisterMethod(0x1000c580, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000c580(c.This)
	})
	DTRegisterMethod(0x1000c5b0, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000c5b0(c.This)
	})
	DTRegisterMethod(0x1000c630, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000c630(c.This, int8(c.A2), int8(c.A3))
	})
	DTRegisterMethod(0x1000cf80, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000cf80(c.This)
	})
	DTRegisterMethod(0x1000d010, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000d010(c.This, uint32(c.A2))
	})
	DTRegisterMethod(0x1000dee0, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000dee0(c.This)
	})
	DTRegisterMethod(0x1000df30, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000df30(c.This)
	})
	DTRegisterMethod(0x1000e5e0, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000e5e0(c.This)
	})
	DTRegisterMethod(0x1000e690, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000e690(c.This)
	})
	DTRegisterMethod(0x1000e710, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000e710(c.This)
	})
	DTRegisterMethod(0x1000e900, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000e900(c.This)
	})
	DTRegisterMethod(0x1000e990, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000e990(c.This)
	})
	DTRegisterMethod(0x1000ead0, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000ead0(c.This)
	})
	DTRegisterMethod(0x1000eb90, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000eb90(c.This)
	})
	DTRegisterMethod(0x1000ed40, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000ed40(c.This)
	})
	DTRegisterMethod(0x1000eea0, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000eea0(c.This)
	})
	DTRegisterMethod(0x1000efa0, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000efa0(c.This)
	})
	DTRegisterMethod(0x1000f030, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000f030(c.This)
	})
	DTRegisterMethod(0x1000f0f0, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000f0f0(c.This)
	})
	DTRegisterMethod(0x1000f170, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000f170(c.This)
	})
	DTRegisterMethod(0x1000f240, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000f240(c.This)
	})
	DTRegisterMethod(0x1000f3a0, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000f3a0(c.This)
	})
	DTRegisterMethod(0x1000f420, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000f420(c.This)
	})
	DTRegisterMethod(0x1000f4e0, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000f4e0(c.This)
	})
	DTRegisterMethod(0x1000f5a0, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000f5a0(c.This)
	})
	DTRegisterMethod(0x1000f650, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000f650(c.This)
	})
	DTRegisterMethod(0x1000f6d0, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000f6d0(c.This)
	})
	DTRegisterMethod(0x1000f780, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000f780(c.This)
	})
	DTRegisterMethod(0x1000f840, func(d *DTRuntime, c DTContext) {
		d.DT0A0A0_f_1000f840(c.This)
	})
}
