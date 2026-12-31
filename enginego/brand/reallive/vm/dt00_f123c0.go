// Port of siglus_rs crates/reallive/src/dt00/code/f123c0.rs: the dt00.dll
// native functions 0x100123C0..=0x10015E00, as methods on *DTRuntime.
//
// The decompilation is plain integer C++, so every port keeps C's wrapping
// arithmetic and the 32/8-bit width of each value. Memory goes through the
// DT* flat-image helpers; calls into functions ported in other files go
// through the DTInvoke registry (the map DTCallTable dispatches to), while
// helpers in this file are called directly.

package vm

func init() {
	DTRegisterMethod(0x100123c0, func(d *DTRuntime, c DTContext) { d.DT123C0_F100123C0(c.This) })
	DTRegisterMethod(0x100124e0, func(d *DTRuntime, c DTContext) { d.DT123C0_F100124E0(c.This) })
	DTRegisterMethod(0x100125b0, func(d *DTRuntime, c DTContext) { d.DT123C0_F100125B0(c.This) })
	DTRegisterMethod(0x10012680, func(d *DTRuntime, c DTContext) { d.DT123C0_F10012680(c.This) })
	DTRegisterMethod(0x100127a0, func(d *DTRuntime, c DTContext) { d.DT123C0_F100127A0(c.This) })
	DTRegisterMethod(0x100128b0, func(d *DTRuntime, c DTContext) { d.DT123C0_F100128B0(c.This) })
	DTRegisterMethod(0x10012980, func(d *DTRuntime, c DTContext) { d.DT123C0_F10012980(c.This) })
	DTRegisterMethod(0x10012a60, func(d *DTRuntime, c DTContext) { d.DT123C0_F10012A60(c.This) })
	DTRegisterMethod(0x10012b30, func(d *DTRuntime, c DTContext) { d.DT123C0_F10012B30(c.This) })
	DTRegisterMethod(0x10012c50, func(d *DTRuntime, c DTContext) { d.DT123C0_F10012C50(c.This) })
	DTRegisterMethod(0x10012d10, func(d *DTRuntime, c DTContext) { d.DT123C0_F10012D10(c.This) })
	DTRegisterMethod(0x10012df0, func(d *DTRuntime, c DTContext) { d.DT123C0_F10012DF0(c.This) })
	DTRegisterMethod(0x10012ec0, func(d *DTRuntime, c DTContext) { d.DT123C0_F10012EC0(c.This) })
	DTRegisterMethod(0x10012f80, func(d *DTRuntime, c DTContext) { d.DT123C0_F10012F80(c.This) })
	DTRegisterMethod(0x10013040, func(d *DTRuntime, c DTContext) { d.DT123C0_F10013040(c.This) })
	DTRegisterMethod(0x10013150, func(d *DTRuntime, c DTContext) { d.DT123C0_F10013150(c.This) })
	DTRegisterMethod(0x100131f0, func(d *DTRuntime, c DTContext) { d.DT123C0_F100131F0(c.This) })
	DTRegisterMethod(0x100132b0, func(d *DTRuntime, c DTContext) { d.DT123C0_F100132B0(c.This) })
	DTRegisterMethod(0x10013350, func(d *DTRuntime, c DTContext) { d.DT123C0_F10013350(c.This) })
	DTRegisterMethod(0x10013400, func(d *DTRuntime, c DTContext) { d.DT123C0_F10013400(c.This) })
	DTRegisterMethod(0x100134b0, func(d *DTRuntime, c DTContext) { d.DT123C0_F100134B0(c.This) })
	DTRegisterMethod(0x100135d0, func(d *DTRuntime, c DTContext) { d.DT123C0_F100135D0(c.This) })
	DTRegisterMethod(0x100136b0, func(d *DTRuntime, c DTContext) { d.DT123C0_F100136B0(c.This) })
	DTRegisterMethod(0x10013870, func(d *DTRuntime, c DTContext) { d.DT123C0_F10013870(c.This) })
	DTRegisterMethod(0x10013980, func(d *DTRuntime, c DTContext) { d.DT123C0_F10013980(c.This) })
	DTRegisterMethod(0x10013a40, func(d *DTRuntime, c DTContext) { d.DT123C0_F10013A40(c.This) })
	DTRegisterMethod(0x10013ae0, func(d *DTRuntime, c DTContext) { d.DT123C0_F10013AE0(c.This) })
	DTRegisterMethod(0x10013ba0, func(d *DTRuntime, c DTContext) { d.DT123C0_F10013BA0(c.This) })
	DTRegisterMethod(0x10013c40, func(d *DTRuntime, c DTContext) { d.DT123C0_F10013C40(c.This) })
	DTRegisterMethod(0x10013c90, func(d *DTRuntime, c DTContext) { d.DT123C0_F10013C90(c.This) })
	DTRegisterMethod(0x10013f70, func(d *DTRuntime, c DTContext) { d.DT123C0_F10013F70(c.This) })
	DTRegisterMethod(0x10014170, func(d *DTRuntime, c DTContext) { d.DT123C0_F10014170(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x100145a0, func(d *DTRuntime, c DTContext) { d.DT123C0_F100145A0(c.This) })
	DTRegisterMethod(0x100146c0, func(d *DTRuntime, c DTContext) { d.DT123C0_F100146C0(c.This) })
	DTRegisterMethod(0x100148f0, func(d *DTRuntime, c DTContext) { d.DT123C0_F100148F0(c.This, c.A2, uint32(c.A3)) })
	DTRegisterMethod(0x10014970, func(d *DTRuntime, c DTContext) { d.DT123C0_F10014970(c.This) })
	DTRegisterMethod(0x10014a20, func(d *DTRuntime, c DTContext) { d.DT123C0_F10014A20(c.This) })
	DTRegisterMethod(0x10014a70, func(d *DTRuntime, c DTContext) { d.DT123C0_F10014A70(c.This) })
	DTRegisterMethod(0x10014d00, func(d *DTRuntime, c DTContext) { d.DT123C0_F10014D00(c.This, c.A2, int8(c.A3)) })
	DTRegisterMethod(0x10015e00, func(d *DTRuntime, c DTContext) { d.DT123C0_F10015E00(c.This) })
}

// dt123c0Abs is Rust's i32::wrapping_abs: |x| with INT_MIN mapping to itself.
func dt123c0Abs(x int32) int32 {
	if x < 0 {
		return -x
	}
	return x
}

// DT123C0_F100123C0 ports sub_100123C0 (278 bytes).
func (d *DTRuntime) DT123C0_F100123C0(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	v2 := int32(d.DTRead32(d.DTRead32(this)))
	v3 := d.DTRead32(uint32(v2 + 28))
	v4 := int32(d.DTRead32(uint32(v2 + 12)))
	v5 := int32(d.DTRead32(v3 + 1388))
	d.DTWrite32(v3+1460, 2)
	d.DTWrite32(v3+1476, 2)
	d.DTWrite32(v3+1456, 9)
	d.DTWrite32(v3+1472, 9)
	d.DTWrite32(v3+1448, 1)
	d.DTWrite32(v3+1452, uint32(v5))
	d.DTWrite32(v3+1464, 1)
	d.DTWrite32(v3+1468, uint32(v5))
	d.DTInvoke(0x10006f50, DTContext{This: this, A2: v5, A3: int32(fp), A4: int32(fp + 1)})
	if int32(int8(d.DTRead8(fp))) == 1 || int32(int8(d.DTRead8(fp+1))) == 1 {
		d.DTWrite32(v3+1480, 1)
		v7 := uint32(v4 + 716*v5)
		if int32(d.DTRead32(v7)) == 1 && int32(d.DTRead32(v7+372)) != 99 {
			v8 := int32(0)
			v9 := v7 + 544
			for {
				if int32(d.DTRead32(v9)) == 0 {
					break
				}
				v8++
				v9 += 4
				if v8 >= 1 {
					break
				}
			}
			d.DTWrite32(v7+uint32(v8+136)*4, 28)
			d.DTWrite32(v7+uint32(v8+137)*4, 0xFFFFFFFF)
		}
		d.DTInvoke(0x100074e0, DTContext{
			This: this,
			A2:   int32(d.DTRead32(v3 + 1452)),
			A3:   int32(d.DTRead32(v3 + 1456)),
			A4:   int32(d.DTRead32(v3 + 1460)),
		})
		d.DTWrite32(v3+1048, 1)
		return 0
	}
	d.DTWrite32(v3+1480, 0)
	d.DTWrite32(v3+1048, 1)
	return 0
}

// DT123C0_F100124E0 ports sub_100124E0 (203 bytes).
func (d *DTRuntime) DT123C0_F100124E0(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := d.DTRead32(uint32(v1 + 28))
	v3 := int32(d.DTRead32(uint32(v1 + 12)))
	v4 := int32(d.DTRead32(v2 + 1388))
	d.DTWrite32(v2+1460, 3)
	d.DTWrite32(v2+1476, 3)
	d.DTWrite32(v2+1452, uint32(v4))
	d.DTWrite32(v2+1468, uint32(v4))
	d.DTWrite32(v2+1448, 1)
	d.DTWrite32(v2+1456, 9)
	d.DTWrite32(v2+1464, 1)
	d.DTWrite32(v2+1472, 9)
	v5 := uint32(v3 + 716*v4)
	if int32(d.DTRead32(v5)) == 1 && int32(d.DTRead32(v5+372)) != 99 {
		v6 := int32(0)
		v7 := v5 + 408
		for {
			if int32(d.DTRead32(v7)) == 0 {
				break
			}
			v6++
			v7 += 4
			if v6 >= 15 {
				break
			}
		}
		d.DTWrite32(v5+uint32(v6+102)*4, 20)
		d.DTWrite32(v5+uint32(v6+117)*4, 0xFFFFFFFF)
	}
	d.DTInvoke(0x100074e0, DTContext{
		This: this,
		A2:   int32(d.DTRead32(v2 + 1452)),
		A3:   int32(d.DTRead32(v2 + 1456)),
		A4:   int32(d.DTRead32(v2 + 1460)),
	})
	d.DTWrite32(v2+1048, 1)
	return 0
}

// DT123C0_F100125B0 ports sub_100125B0 (203 bytes).
func (d *DTRuntime) DT123C0_F100125B0(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := d.DTRead32(uint32(v1 + 28))
	v3 := int32(d.DTRead32(uint32(v1 + 12)))
	v4 := int32(d.DTRead32(v2 + 1388))
	d.DTWrite32(v2+1456, 9)
	d.DTWrite32(v2+1472, 9)
	d.DTWrite32(v2+1452, uint32(v4))
	d.DTWrite32(v2+1468, uint32(v4))
	d.DTWrite32(v2+1448, 1)
	d.DTWrite32(v2+1460, 4)
	d.DTWrite32(v2+1464, 1)
	d.DTWrite32(v2+1476, 4)
	v5 := uint32(v3 + 716*v4)
	if int32(d.DTRead32(v5)) == 1 && int32(d.DTRead32(v5+372)) != 99 {
		v6 := int32(0)
		v7 := v5 + 408
		for {
			if int32(d.DTRead32(v7)) == 0 {
				break
			}
			v6++
			v7 += 4
			if v6 >= 15 {
				break
			}
		}
		d.DTWrite32(v5+uint32(v6+102)*4, 21)
		d.DTWrite32(v5+uint32(v6+117)*4, 0xFFFFFFFF)
	}
	d.DTInvoke(0x100074e0, DTContext{
		This: this,
		A2:   int32(d.DTRead32(v2 + 1452)),
		A3:   int32(d.DTRead32(v2 + 1456)),
		A4:   int32(d.DTRead32(v2 + 1460)),
	})
	d.DTWrite32(v2+1048, 1)
	return 0
}

// DT123C0_F10012680 ports sub_10012680 (276 bytes).
func (d *DTRuntime) DT123C0_F10012680(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	v2 := int32(d.DTRead32(d.DTRead32(this)))
	v3 := d.DTRead32(uint32(v2 + 28))
	v4 := int32(d.DTRead32(uint32(v2 + 12)))
	v5 := int32(d.DTRead32(v3 + 1388))
	d.DTWrite32(v3+1448, 1)
	d.DTWrite32(v3+1464, 1)
	d.DTWrite32(v3+1456, 10)
	d.DTWrite32(v3+1472, 10)
	d.DTWrite32(v3+1452, uint32(v5))
	d.DTWrite32(v3+1460, 0)
	d.DTWrite32(v3+1468, uint32(v5))
	d.DTWrite32(v3+1476, 0)
	d.DTInvoke(0x10006bf0, DTContext{This: this, A2: v5, A3: int32(fp), A4: int32(fp + 1)})
	if int32(int8(d.DTRead8(fp))) == 1 || int32(int8(d.DTRead8(fp+1))) == 1 {
		d.DTWrite32(v3+1480, 1)
		v7 := uint32(v4 + 716*v5)
		if int32(d.DTRead32(v7)) == 1 && int32(d.DTRead32(v7+372)) != 99 {
			v8 := int32(0)
			v9 := v7 + 528
			for {
				if int32(d.DTRead32(v9)) == 0 {
					break
				}
				v8++
				v9 += 4
				if v8 >= 2 {
					break
				}
			}
			d.DTWrite32(v7+uint32(v8+132)*4, 25)
			d.DTWrite32(v7+uint32(v8+134)*4, 0xFFFFFFFF)
		}
		d.DTInvoke(0x100074e0, DTContext{
			This: this,
			A2:   int32(d.DTRead32(v3 + 1452)),
			A3:   int32(d.DTRead32(v3 + 1456)),
			A4:   int32(d.DTRead32(v3 + 1460)),
		})
		d.DTWrite32(v3+1048, 1)
		return 0
	}
	d.DTWrite32(v3+1480, 0)
	d.DTWrite32(v3+1048, 1)
	return 0
}

// DT123C0_F100127A0 ports sub_100127A0 (266 bytes).
func (d *DTRuntime) DT123C0_F100127A0(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := int32(d.DTRead32(uint32(v1 + 12)))
	v3 := d.DTRead32(uint32(v1 + 28))
	v4 := int32(d.DTRead32(v3 + 1388))
	d.DTWrite32(v3+1456, 10)
	d.DTWrite32(v3+1472, 10)
	d.DTWrite32(fp+2, this)
	d.DTWrite32(v3+1448, 1)
	d.DTWrite32(v3+1452, uint32(v4))
	d.DTWrite32(v3+1460, 1)
	d.DTWrite32(v3+1464, 1)
	d.DTWrite32(v3+1468, uint32(v4))
	d.DTWrite32(v3+1476, 1)
	d.DTInvoke(0x10006f50, DTContext{This: this, A2: v4, A3: int32(fp), A4: int32(fp + 1)})
	if int32(int8(d.DTRead8(fp))) == 1 || int32(int8(d.DTRead8(fp+1))) == 1 {
		d.DTWrite32(v3+1480, 1)
		v6 := uint32(v2 + 716*v4)
		if int32(d.DTRead32(v6)) == 1 && int32(d.DTRead32(v6+372)) != 99 {
			v7 := int32(0)
			v8 := v6 + 544
			for {
				if int32(d.DTRead32(v8)) == 0 {
					break
				}
				v7++
				v8 += 4
				if v7 >= 1 {
					break
				}
			}
			d.DTWrite32(v6+uint32(v7+136)*4, 28)
			d.DTWrite32(v6+uint32(v7+137)*4, 0xFFFFFFFF)
		}
		d.DTInvoke(0x100074e0, DTContext{
			This: d.DTRead32(fp + 2),
			A2:   int32(d.DTRead32(v3 + 1452)),
			A3:   int32(d.DTRead32(v3 + 1456)),
			A4:   int32(d.DTRead32(v3 + 1460)),
		})
		d.DTWrite32(v3+1048, 1)
		return 0
	}
	d.DTWrite32(v3+1480, 0)
	d.DTWrite32(v3+1048, 1)
	return 0
}

// DT123C0_F100128B0 ports sub_100128B0 (203 bytes).
func (d *DTRuntime) DT123C0_F100128B0(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := d.DTRead32(uint32(v1 + 28))
	v3 := int32(d.DTRead32(uint32(v1 + 12)))
	v4 := int32(d.DTRead32(v2 + 1388))
	d.DTWrite32(v2+1460, 2)
	d.DTWrite32(v2+1476, 2)
	d.DTWrite32(v2+1452, uint32(v4))
	d.DTWrite32(v2+1468, uint32(v4))
	d.DTWrite32(v2+1448, 1)
	d.DTWrite32(v2+1456, 10)
	d.DTWrite32(v2+1464, 1)
	d.DTWrite32(v2+1472, 10)
	v5 := uint32(v3 + 716*v4)
	if int32(d.DTRead32(v5)) == 1 && int32(d.DTRead32(v5+372)) != 99 {
		v6 := int32(0)
		v7 := v5 + 408
		for {
			if int32(d.DTRead32(v7)) == 0 {
				break
			}
			v6++
			v7 += 4
			if v6 >= 15 {
				break
			}
		}
		d.DTWrite32(v5+uint32(v6+102)*4, 20)
		d.DTWrite32(v5+uint32(v6+117)*4, 0xFFFFFFFF)
	}
	d.DTInvoke(0x100074e0, DTContext{
		This: this,
		A2:   int32(d.DTRead32(v2 + 1452)),
		A3:   int32(d.DTRead32(v2 + 1456)),
		A4:   int32(d.DTRead32(v2 + 1460)),
	})
	d.DTWrite32(v2+1048, 1)
	return 0
}

// DT123C0_F10012980 ports sub_10012980 (216 bytes).
func (d *DTRuntime) DT123C0_F10012980(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := d.DTRead32(uint32(v1 + 28))
	v3 := int32(d.DTRead32(uint32(v1 + 12)))
	v4 := int32(d.DTRead32(v2 + 1388))
	d.DTWrite32(v2+1460, 3)
	d.DTWrite32(v2+1476, 3)
	d.DTWrite32(v2+1452, uint32(v4))
	d.DTWrite32(v2+1468, uint32(v4))
	d.DTWrite32(v2+1448, 1)
	d.DTWrite32(v2+1456, 10)
	d.DTWrite32(v2+1464, 1)
	d.DTWrite32(v2+1472, 10)
	v5 := uint32(v3 + 716*v4)
	if int32(d.DTRead32(v5)) == 1 && int32(d.DTRead32(v5+372)) != 99 {
		v6 := int32(0)
		v7 := v5 + 568
		for {
			if int32(d.DTRead32(v7)) == 0 {
				break
			}
			v6++
			v7 += 4
			if v6 >= 2 {
				break
			}
		}
		d.DTWrite32(v5+uint32(v6+142)*4, 34)
		d.DTWrite32(v5+uint32(v6+144)*4, 5)
		d.DTWrite32(v5+uint32(v6+146)*4, uint32(int32(d.DTRead32(v2+180))))
	}
	d.DTInvoke(0x100074e0, DTContext{
		This: this,
		A2:   int32(d.DTRead32(v2 + 1452)),
		A3:   int32(d.DTRead32(v2 + 1456)),
		A4:   int32(d.DTRead32(v2 + 1460)),
	})
	d.DTWrite32(v2+1048, 1)
	return 0
}

// DT123C0_F10012A60 ports sub_10012A60 (203 bytes).
func (d *DTRuntime) DT123C0_F10012A60(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := d.DTRead32(uint32(v1 + 28))
	v3 := int32(d.DTRead32(uint32(v1 + 12)))
	v4 := int32(d.DTRead32(v2 + 1388))
	d.DTWrite32(v2+1456, 10)
	d.DTWrite32(v2+1472, 10)
	d.DTWrite32(v2+1452, uint32(v4))
	d.DTWrite32(v2+1468, uint32(v4))
	d.DTWrite32(v2+1448, 1)
	d.DTWrite32(v2+1460, 4)
	d.DTWrite32(v2+1464, 1)
	d.DTWrite32(v2+1476, 4)
	v5 := uint32(v3 + 716*v4)
	if int32(d.DTRead32(v5)) == 1 && int32(d.DTRead32(v5+372)) != 99 {
		v6 := int32(0)
		v7 := v5 + 408
		for {
			if int32(d.DTRead32(v7)) == 0 {
				break
			}
			v6++
			v7 += 4
			if v6 >= 15 {
				break
			}
		}
		d.DTWrite32(v5+uint32(v6+102)*4, 21)
		d.DTWrite32(v5+uint32(v6+117)*4, 0xFFFFFFFF)
	}
	d.DTInvoke(0x100074e0, DTContext{
		This: this,
		A2:   int32(d.DTRead32(v2 + 1452)),
		A3:   int32(d.DTRead32(v2 + 1456)),
		A4:   int32(d.DTRead32(v2 + 1460)),
	})
	d.DTWrite32(v2+1048, 1)
	return 0
}

// DT123C0_F10012B30 ports sub_10012B30 (276 bytes).
func (d *DTRuntime) DT123C0_F10012B30(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	v2 := int32(d.DTRead32(d.DTRead32(this)))
	v3 := d.DTRead32(uint32(v2 + 28))
	v4 := int32(d.DTRead32(uint32(v2 + 12)))
	v5 := int32(d.DTRead32(v3 + 1388))
	d.DTWrite32(v3+1448, 1)
	d.DTWrite32(v3+1464, 1)
	d.DTWrite32(v3+1456, 11)
	d.DTWrite32(v3+1472, 11)
	d.DTWrite32(v3+1452, uint32(v5))
	d.DTWrite32(v3+1460, 0)
	d.DTWrite32(v3+1468, uint32(v5))
	d.DTWrite32(v3+1476, 0)
	d.DTInvoke(0x10006bf0, DTContext{This: this, A2: v5, A3: int32(fp), A4: int32(fp + 1)})
	if int32(int8(d.DTRead8(fp))) == 1 || int32(int8(d.DTRead8(fp+1))) == 1 {
		d.DTWrite32(v3+1480, 1)
		v7 := uint32(v4 + 716*v5)
		if int32(d.DTRead32(v7)) == 1 && int32(d.DTRead32(v7+372)) != 99 {
			v8 := int32(0)
			v9 := v7 + 528
			for {
				if int32(d.DTRead32(v9)) == 0 {
					break
				}
				v8++
				v9 += 4
				if v8 >= 2 {
					break
				}
			}
			d.DTWrite32(v7+uint32(v8+132)*4, 25)
			d.DTWrite32(v7+uint32(v8+134)*4, 0xFFFFFFFF)
		}
		d.DTInvoke(0x100074e0, DTContext{
			This: this,
			A2:   int32(d.DTRead32(v3 + 1452)),
			A3:   int32(d.DTRead32(v3 + 1456)),
			A4:   int32(d.DTRead32(v3 + 1460)),
		})
		d.DTWrite32(v3+1048, 1)
		return 0
	}
	d.DTWrite32(v3+1480, 0)
	d.DTWrite32(v3+1048, 1)
	return 0
}

// DT123C0_F10012C50 ports sub_10012C50 (189 bytes).
func (d *DTRuntime) DT123C0_F10012C50(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := d.DTRead32(uint32(v1 + 28))
	v3 := int32(d.DTRead32(uint32(v1 + 12)))
	v4 := int32(d.DTRead32(v2 + 1388))
	d.DTWrite32(v2+1456, 11)
	d.DTWrite32(v2+1472, 11)
	d.DTWrite32(v2+1448, 1)
	d.DTWrite32(v2+1452, uint32(v4))
	d.DTWrite32(v2+1460, 1)
	d.DTWrite32(v2+1464, 1)
	d.DTWrite32(v2+1468, uint32(v4))
	d.DTWrite32(v2+1476, 1)
	v5 := uint32(v3 + 716*v4)
	if int32(d.DTRead32(v5)) == 1 && int32(d.DTRead32(v5+372)) != 99 {
		v6 := int32(0)
		v7 := v5 + 408
		for {
			if int32(d.DTRead32(v7)) == 0 {
				break
			}
			v6++
			v7 += 4
			if v6 >= 15 {
				break
			}
		}
		d.DTWrite32(v5+uint32(v6+102)*4, 20)
		d.DTWrite32(v5+uint32(v6+117)*4, 0xFFFFFFFF)
	}
	d.DTInvoke(0x100074e0, DTContext{
		This: this,
		A2:   int32(d.DTRead32(v2 + 1452)),
		A3:   int32(d.DTRead32(v2 + 1456)),
		A4:   int32(d.DTRead32(v2 + 1460)),
	})
	d.DTWrite32(v2+1048, 1)
	return 0
}

// DT123C0_F10012D10 ports sub_10012D10 (216 bytes).
func (d *DTRuntime) DT123C0_F10012D10(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := d.DTRead32(uint32(v1 + 28))
	v3 := int32(d.DTRead32(uint32(v1 + 12)))
	v4 := int32(d.DTRead32(v2 + 1388))
	d.DTWrite32(v2+1456, 11)
	d.DTWrite32(v2+1472, 11)
	d.DTWrite32(v2+1452, uint32(v4))
	d.DTWrite32(v2+1468, uint32(v4))
	d.DTWrite32(v2+1448, 1)
	d.DTWrite32(v2+1460, 2)
	d.DTWrite32(v2+1464, 1)
	d.DTWrite32(v2+1476, 2)
	v5 := uint32(v3 + 716*v4)
	if int32(d.DTRead32(v5)) == 1 && int32(d.DTRead32(v5+372)) != 99 {
		v6 := int32(0)
		v7 := v5 + 568
		for {
			if int32(d.DTRead32(v7)) == 0 {
				break
			}
			v6++
			v7 += 4
			if v6 >= 2 {
				break
			}
		}
		d.DTWrite32(v5+uint32(v6+142)*4, 34)
		d.DTWrite32(v5+uint32(v6+144)*4, 5)
		d.DTWrite32(v5+uint32(v6+146)*4, uint32(int32(d.DTRead32(v2+180))))
	}
	d.DTInvoke(0x100074e0, DTContext{
		This: this,
		A2:   int32(d.DTRead32(v2 + 1452)),
		A3:   int32(d.DTRead32(v2 + 1456)),
		A4:   int32(d.DTRead32(v2 + 1460)),
	})
	d.DTWrite32(v2+1048, 1)
	return 0
}

// DT123C0_F10012DF0 ports sub_10012DF0 (203 bytes).
func (d *DTRuntime) DT123C0_F10012DF0(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := d.DTRead32(uint32(v1 + 28))
	v3 := int32(d.DTRead32(uint32(v1 + 12)))
	v4 := int32(d.DTRead32(v2 + 1388))
	d.DTWrite32(v2+1460, 3)
	d.DTWrite32(v2+1476, 3)
	d.DTWrite32(v2+1452, uint32(v4))
	d.DTWrite32(v2+1468, uint32(v4))
	d.DTWrite32(v2+1448, 1)
	d.DTWrite32(v2+1456, 11)
	d.DTWrite32(v2+1464, 1)
	d.DTWrite32(v2+1472, 11)
	v5 := uint32(v3 + 716*v4)
	if int32(d.DTRead32(v5)) == 1 && int32(d.DTRead32(v5+372)) != 99 {
		v6 := int32(0)
		v7 := v5 + 408
		for {
			if int32(d.DTRead32(v7)) == 0 {
				break
			}
			v6++
			v7 += 4
			if v6 >= 15 {
				break
			}
		}
		d.DTWrite32(v5+uint32(v6+102)*4, 21)
		d.DTWrite32(v5+uint32(v6+117)*4, 0xFFFFFFFF)
	}
	d.DTInvoke(0x100074e0, DTContext{
		This: this,
		A2:   int32(d.DTRead32(v2 + 1452)),
		A3:   int32(d.DTRead32(v2 + 1456)),
		A4:   int32(d.DTRead32(v2 + 1460)),
	})
	d.DTWrite32(v2+1048, 1)
	return 0
}

// DT123C0_F10012EC0 ports sub_10012EC0 (192 bytes).
func (d *DTRuntime) DT123C0_F10012EC0(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := d.DTRead32(uint32(v1 + 28))
	v3 := int32(d.DTRead32(uint32(v1 + 12)))
	v4 := int32(d.DTRead32(v2 + 1388))
	d.DTWrite32(v2+1456, 11)
	d.DTWrite32(v2+1472, 11)
	d.DTWrite32(v2+1452, uint32(v4))
	d.DTWrite32(v2+1468, uint32(v4))
	d.DTWrite32(v2+1448, 1)
	d.DTWrite32(v2+1460, 4)
	d.DTWrite32(v2+1464, 1)
	d.DTWrite32(v2+1476, 4)
	v5 := uint32(v3 + 716*v4)
	if int32(d.DTRead32(v5)) == 1 && int32(d.DTRead32(v5+372)) != 99 {
		v6 := int32(0)
		v7 := v5 + 552
		for {
			if int32(d.DTRead32(v7)) == 0 {
				break
			}
			v6++
			v7 += 4
			if v6 >= 1 {
				break
			}
		}
		d.DTWrite32(v5+uint32(v6+138)*4, 31)
		d.DTWrite32(v5+uint32(v6+139)*4, 1)
	}
	d.DTInvoke(0x100074e0, DTContext{
		This: this,
		A2:   int32(d.DTRead32(v2 + 1452)),
		A3:   int32(d.DTRead32(v2 + 1456)),
		A4:   int32(d.DTRead32(v2 + 1460)),
	})
	d.DTWrite32(v2+1048, 1)
	return 0
}

// DT123C0_F10012F80 ports sub_10012F80 (184 bytes).
func (d *DTRuntime) DT123C0_F10012F80(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	v2 := int32(d.DTRead32(d.DTRead32(this)))
	v3 := int32(d.DTRead32(uint32(v2 + 12)))
	v4 := d.DTRead32(uint32(v2 + 28))
	v5 := int32(d.DTRead32(v4 + 1388))
	d.DTWrite32(v4+1460, 0)
	d.DTWrite32(v4+1476, 0)
	d.DTWrite32(v4+1456, 12)
	d.DTWrite32(v4+1472, 12)
	d.DTWrite32(v4+1448, 1)
	d.DTWrite32(v4+1452, uint32(v5))
	d.DTWrite32(v4+1464, 1)
	d.DTWrite32(v4+1468, uint32(v5))
	d.DTInvoke(0x100073c0, DTContext{This: this, A2: v5, A3: int32(fp), A4: int32(fp + 1)})
	v6 := int32(0)
	if int32(int8(d.DTRead8(fp))) == 1 {
		v6 = 1
	}
	if int32(int8(d.DTRead8(fp+1))) == 1 {
		v6++
	}
	v7 := uint32(v3 + 716*v5)
	if int32(d.DTRead32(v7)) == 1 && int32(d.DTRead32(v7+372)) != 99 {
		d.DTWrite32(v7+708, 67)
		d.DTWrite32(v7+712, uint32(v6+1))
	}
	d.DT123C0_F10013C90(this)
	return 0
}

// DT123C0_F10013040 ports sub_10013040 (261 bytes).
func (d *DTRuntime) DT123C0_F10013040(this uint32) int32 {
	v1 := this
	v2 := int32(d.DTRead32(d.DTRead32(this)))
	v3 := d.DTRead32(uint32(v2 + 28))
	v4 := int32(d.DTRead32(uint32(v2 + 12)))
	v5 := int32(d.DTRead32(v3 + 1388))
	d.DTWrite32(v3+1456, 12)
	d.DTWrite32(v3+1472, 12)
	d.DTWrite32(v3+1448, 1)
	d.DTWrite32(v3+1452, uint32(v5))
	d.DTWrite32(v3+1460, 1)
	d.DTWrite32(v3+1464, 1)
	d.DTWrite32(v3+1468, uint32(v5))
	d.DTWrite32(v3+1476, 1)
	d.DTInvoke(0x10016ca0, DTContext{This: this})
	v10 := int32(0)
	if int32(d.DTRead32(v3+2072)) > 0 {
		v6 := v3 + 1572
		for {
			v7 := int32(d.DTRead32(v6)) - 5
			v8 := DTCremI32(d.DTRand(), 3) + 1
			if int32(d.DTRead32(uint32(v4+156*v7+3600))) == 1 &&
				int32(d.DTRead32(uint32(v4+156*v7+3716))) != 99 {
				d.DTWrite32(uint32(v4+156*v7+3740), 53)
				d.DTWrite32(uint32(v4+156*v7+3744), uint32(v8))
			}
			v6 += 4
			v10++
			if v10 >= int32(d.DTRead32(v3+2072)) {
				break
			}
		}
		v1 = this
	}
	d.DTInvoke(0x100074e0, DTContext{
		This: v1,
		A2:   int32(d.DTRead32(v3 + 1452)),
		A3:   int32(d.DTRead32(v3 + 1456)),
		A4:   int32(d.DTRead32(v3 + 1460)),
	})
	d.DTWrite32(v3+1048, 1)
	return 0
}

// DT123C0_F10013150 ports sub_10013150 (149 bytes).
func (d *DTRuntime) DT123C0_F10013150(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := int32(d.DTRead32(uint32(v1 + 12)))
	v3 := d.DTRead32(uint32(v1 + 28))
	v4 := int32(d.DTRead32(v3 + 1388))
	d.DTWrite32(v3+1448, 1)
	d.DTWrite32(v3+1452, uint32(v4))
	d.DTWrite32(v3+1456, 12)
	d.DTWrite32(v3+1460, 2)
	d.DTWrite32(v3+1464, 1)
	d.DTWrite32(v3+1468, uint32(v4))
	d.DTWrite32(v3+1472, 12)
	d.DTWrite32(v3+1476, 2)
	v5 := uint32(v2 + 716*v4)
	if int32(d.DTRead32(v5)) == 1 && int32(d.DTRead32(v5+372)) != 99 {
		d.DTWrite32(v5+708, 71)
		d.DTWrite32(v5+712, 1)
	}
	d.DT123C0_F10013C90(this)
	return 0
}

// DT123C0_F100131F0 ports sub_100131F0 (189 bytes).
func (d *DTRuntime) DT123C0_F100131F0(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	v2 := int32(d.DTRead32(d.DTRead32(this)))
	v3 := int32(d.DTRead32(uint32(v2 + 12)))
	v4 := d.DTRead32(uint32(v2 + 28))
	v5 := int32(d.DTRead32(v4 + 1388))
	d.DTWrite32(v4+1460, 3)
	d.DTWrite32(v4+1476, 3)
	d.DTWrite32(v4+1456, 12)
	d.DTWrite32(v4+1472, 12)
	d.DTWrite32(v4+1448, 1)
	d.DTWrite32(v4+1452, uint32(v5))
	d.DTWrite32(v4+1464, 1)
	d.DTWrite32(v4+1468, uint32(v5))
	d.DTInvoke(0x100073c0, DTContext{This: this, A2: v5, A3: int32(fp), A4: int32(fp + 1)})
	v6 := int32(0)
	if int32(int8(d.DTRead8(fp))) == 1 {
		v6 = 1
	}
	if int32(int8(d.DTRead8(fp+1))) == 1 {
		v6++
	}
	v7 := uint32(v3 + 716*v5)
	if int32(d.DTRead32(v7)) == 1 && int32(d.DTRead32(v7+372)) != 99 {
		d.DTWrite32(v7+708, 68)
		d.DTWrite32(v7+712, uint32(v6+3))
	}
	d.DT123C0_F10013C90(this)
	return 0
}

// DT123C0_F100132B0 ports sub_100132B0 (149 bytes).
func (d *DTRuntime) DT123C0_F100132B0(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := int32(d.DTRead32(uint32(v1 + 12)))
	v3 := d.DTRead32(uint32(v1 + 28))
	v4 := int32(d.DTRead32(v3 + 1388))
	d.DTWrite32(v3+1448, 1)
	d.DTWrite32(v3+1452, uint32(v4))
	d.DTWrite32(v3+1456, 12)
	d.DTWrite32(v3+1460, 4)
	d.DTWrite32(v3+1464, 1)
	d.DTWrite32(v3+1468, uint32(v4))
	d.DTWrite32(v3+1472, 12)
	d.DTWrite32(v3+1476, 4)
	v5 := uint32(v2 + 716*v4)
	if int32(d.DTRead32(v5)) == 1 && int32(d.DTRead32(v5+372)) != 99 {
		d.DTWrite32(v5+708, 72)
		d.DTWrite32(v5+712, 1)
	}
	d.DT123C0_F10013C90(this)
	return 0
}

// DT123C0_F10013350 ports sub_10013350 (176 bytes).
func (d *DTRuntime) DT123C0_F10013350(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := int32(d.DTRead32(uint32(v1 + 12)))
	v3 := d.DTRead32(uint32(v1 + 28))
	v4 := int32(d.DTRead32(v3 + 1388))
	d.DTWrite32(v3+1456, 13)
	d.DTWrite32(v3+1472, 13)
	d.DTWrite32(v3+1452, uint32(v4))
	d.DTWrite32(v3+1468, uint32(v4))
	d.DTWrite32(v3+1448, 1)
	d.DTWrite32(v3+1460, 0)
	d.DTWrite32(v3+1464, 1)
	d.DTWrite32(v3+1476, 0)
	v5 := uint32(v2 + 716*v4)
	if int32(d.DTRead32(v5)) != 1 || int32(d.DTRead32(v5+372)) == 99 {
		d.DTWrite32(v3+1048, 1)
		return 0
	}
	v6 := int32(0)
	v7 := v5 + 644
	for {
		if int32(d.DTRead32(v7)) == 0 {
			break
		}
		v6++
		v7 += 4
		if v6 >= 3 {
			break
		}
	}
	d.DTWrite32(v5+uint32(v6+161)*4, 46)
	d.DTWrite32(v5+uint32(v6+164)*4, 1)
	d.DTWrite32(v3+1048, 1)
	return 0
}

// DT123C0_F10013400 ports sub_10013400 (172 bytes).
func (d *DTRuntime) DT123C0_F10013400(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := int32(d.DTRead32(uint32(v1 + 12)))
	v3 := d.DTRead32(uint32(v1 + 28))
	v4 := int32(d.DTRead32(v3 + 1388))
	d.DTWrite32(v3+1456, 13)
	d.DTWrite32(v3+1472, 13)
	d.DTWrite32(v3+1448, 1)
	d.DTWrite32(v3+1452, uint32(v4))
	d.DTWrite32(v3+1460, 1)
	d.DTWrite32(v3+1464, 1)
	d.DTWrite32(v3+1468, uint32(v4))
	d.DTWrite32(v3+1476, 1)
	v5 := uint32(v2 + 716*v4)
	if int32(d.DTRead32(v5)) != 1 || int32(d.DTRead32(v5+372)) == 99 {
		d.DTWrite32(v3+1048, 1)
		return 0
	}
	v6 := int32(0)
	v7 := v5 + 644
	for {
		if int32(d.DTRead32(v7)) == 0 {
			break
		}
		v6++
		v7 += 4
		if v6 >= 3 {
			break
		}
	}
	d.DTWrite32(v5+uint32(v6+161)*4, 47)
	d.DTWrite32(v5+uint32(v6+164)*4, 3)
	d.DTWrite32(v3+1048, 1)
	return 0
}

// DT123C0_F100134B0 ports sub_100134B0 (275 bytes).
func (d *DTRuntime) DT123C0_F100134B0(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	v2 := int32(d.DTRead32(d.DTRead32(this)))
	v3 := d.DTRead32(uint32(v2 + 28))
	v4 := int32(d.DTRead32(uint32(v2 + 12)))
	v5 := int32(d.DTRead32(v3 + 1388))
	d.DTWrite32(v3+1460, 2)
	d.DTWrite32(v3+1476, 2)
	d.DTWrite32(v3+1448, 1)
	d.DTWrite32(v3+1452, uint32(v5))
	d.DTWrite32(v3+1456, 13)
	d.DTWrite32(v3+1464, 1)
	d.DTWrite32(v3+1468, uint32(v5))
	d.DTWrite32(v3+1472, 13)
	d.DTInvoke(0x10007070, DTContext{This: this, A2: v5, A3: int32(fp)})
	if int32(int8(d.DTRead8(fp))) == 1 {
		d.DTWrite32(v3+1480, 1)
		v6 := int32(d.DTRead32(uint32(v4 + 716*v5)))
		v7 := v4 + 716*v5
		if v6 == 1 && int32(d.DTRead32(uint32(v7+372))) != 99 {
			v8 := int32(0)
			v9 := uint32(v7 + 408)
			for {
				if int32(d.DTRead32(v9)) == 0 {
					break
				}
				v8++
				v9 += 4
				if v8 >= 15 {
					break
				}
			}
			d.DTWrite32(uint32(v7+4*v8+408), 22)
			d.DTWrite32(uint32(v7+4*v8+468), 0xFFFFFFFF)
		}
		d.DTInvoke(0x100074e0, DTContext{
			This: this,
			A2:   int32(d.DTRead32(v3 + 1452)),
			A3:   int32(d.DTRead32(v3 + 1456)),
			A4:   int32(d.DTRead32(v3 + 1460)),
		})
		d.DTWrite32(v3+1048, 1)
		return 0
	}
	if int32(int8(d.DTRead8(fp))) == 0 {
		d.DTWrite32(v3+1480, 0)
	}
	d.DTWrite32(v3+1048, 1)
	return 0
}

// DT123C0_F100135D0 ports sub_100135D0 (213 bytes).
func (d *DTRuntime) DT123C0_F100135D0(this uint32) int32 {
	v2 := int32(d.DTRead32(d.DTRead32(this)))
	v3 := d.DTRead32(uint32(v2 + 28))
	v4 := int32(d.DTRead32(uint32(v2 + 12)))
	v5 := int32(d.DTRead32(v3 + 1388))
	d.DTWrite32(v3+1460, 3)
	d.DTWrite32(v3+1476, 3)
	d.DTWrite32(v3+1448, 1)
	d.DTWrite32(v3+1452, uint32(v5))
	d.DTWrite32(v3+1456, 13)
	d.DTWrite32(v3+1464, 1)
	d.DTWrite32(v3+1468, uint32(v5))
	d.DTWrite32(v3+1472, 13)
	d.DTInvoke(0x10016ca0, DTContext{This: this})
	v6 := int32(0)
	if int32(d.DTRead32(v3+2072)) > 0 {
		v7 := v3 + 1572
		for {
			v8 := uint32(v4 + 156*int32(d.DTRead32(v7)) + 2820)
			if int32(d.DTRead32(v8)) == 1 &&
				int32(d.DTRead32(uint32(v4+156*int32(d.DTRead32(v7))+2936))) != 99 {
				d.DTWrite32(uint32(v4+156*int32(d.DTRead32(v7))+2960), 53)
				d.DTWrite32(v8+144, 1)
			}
			v6++
			v7 += 4
			if v6 >= int32(d.DTRead32(v3+2072)) {
				break
			}
		}
	}
	d.DTInvoke(0x100074e0, DTContext{
		This: this,
		A2:   int32(d.DTRead32(v3 + 1452)),
		A3:   int32(d.DTRead32(v3 + 1456)),
		A4:   int32(d.DTRead32(v3 + 1460)),
	})
	d.DTWrite32(v3+1048, 1)
	return 0
}

// DT123C0_F100136B0 ports sub_100136B0 (439 bytes). It picks the first free
// action slot of every character and queues the attack/move action there.
func (d *DTRuntime) DT123C0_F100136B0(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := d.DTRead32(uint32(v1 + 28))
	v3 := d.DTRead32(uint32(v1 + 12))
	v4 := int32(d.DTRead32(v2 + 1388))
	d.DTWrite32(v2+1448, 1)
	d.DTWrite32(v2+1452, uint32(v4))
	d.DTWrite32(v2+1468, uint32(v4))
	d.DTWrite32(v2+1456, 13)
	d.DTWrite32(v2+1460, 4)
	d.DTWrite32(v2+1464, 1)
	d.DTWrite32(v2+1472, 13)
	d.DTWrite32(v2+1476, 4)
	d.DTWrite32(v2+1480, 0)
	if int32(d.DTRead32(v3)) == 1 && int32(d.DTRead32(v3+372)) != 99 {
		d.DTWrite32(v2+1480, 1)
	}
	d.DTWrite32(v2+1484, 0)
	if int32(d.DTRead32(v3+716)) == 1 && int32(d.DTRead32(v3+1088)) != 99 {
		d.DTWrite32(v2+1484, 1)
	}
	d.DTWrite32(v2+1488, 0)
	if int32(d.DTRead32(v3+1432)) == 1 && int32(d.DTRead32(v3+1804)) != 99 {
		d.DTWrite32(v2+1488, 1)
	}
	d.DTWrite32(v2+1492, 0)
	if int32(d.DTRead32(v3+2148)) == 1 && int32(d.DTRead32(v3+2520)) != 99 {
		d.DTWrite32(v2+1492, 1)
	}
	d.DTWrite32(v2+1496, 0)
	if int32(d.DTRead32(v3+2864)) == 1 && int32(d.DTRead32(v3+3236)) != 99 {
		d.DTWrite32(v2+1496, 1)
	}
	v5 := int32(0)
	v6 := v3
	for {
		v7 := int32(d.DTRead32(v6))
		if v5 == v4 {
			if v7 == 1 {
				v8 := v6 + 560
				if int32(d.DTRead32(v6+372)) != 99 {
					i := int32(0)
					for i < 1 {
						if int32(d.DTRead32(v8)) == 0 {
							break
						}
						v8 += 4
						i++
					}
					d.DTWrite32(v6+uint32(i+140)*4, 32)
					d.DTWrite32(v6+uint32(i+141)*4, 4)
				}
			}
		} else if v7 == 1 {
			v10 := v6 + 560
			if int32(d.DTRead32(v6+372)) != 99 {
				j := int32(0)
				for j < 1 {
					if int32(d.DTRead32(v10)) == 0 {
						break
					}
					v10 += 4
					j++
				}
				d.DTWrite32(v6+uint32(j+140)*4, 32)
				d.DTWrite32(v6+uint32(j+141)*4, 3)
			}
		}
		v5++
		v6 += 716
		if v5 >= 5 {
			break
		}
	}
	d.DTInvoke(0x100074e0, DTContext{
		This: this,
		A2:   int32(d.DTRead32(v2 + 1452)),
		A3:   int32(d.DTRead32(v2 + 1456)),
		A4:   int32(d.DTRead32(v2 + 1460)),
	})
	d.DTWrite32(v2+1048, 1)
	return 0
}

// DT123C0_F10013870 ports sub_10013870 (272 bytes).
func (d *DTRuntime) DT123C0_F10013870(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	v2 := int32(d.DTRead32(d.DTRead32(this)))
	v3 := d.DTRead32(uint32(v2 + 28))
	v4 := int32(d.DTRead32(uint32(v2 + 12)))
	v5 := int32(d.DTRead32(v3 + 1388))
	d.DTWrite32(v3+1448, 1)
	d.DTWrite32(v3+1464, 1)
	d.DTWrite32(v3+1452, uint32(v5))
	d.DTWrite32(v3+1456, 14)
	d.DTWrite32(v3+1460, 0)
	d.DTWrite32(v3+1468, uint32(v5))
	d.DTWrite32(v3+1472, 14)
	d.DTWrite32(v3+1476, 0)
	d.DTInvoke(0x10007070, DTContext{This: this, A2: v5, A3: int32(fp)})
	if int32(int8(d.DTRead8(fp))) == 1 {
		d.DTWrite32(v3+1480, 1)
		v6 := int32(d.DTRead32(uint32(v4 + 716*v5)))
		v7 := v4 + 716*v5
		if v6 == 1 && int32(d.DTRead32(uint32(v7+372))) != 99 {
			v8 := int32(0)
			v9 := uint32(v7 + 408)
			for {
				if int32(d.DTRead32(v9)) == 0 {
					break
				}
				v8++
				v9 += 4
				if v8 >= 15 {
					break
				}
			}
			d.DTWrite32(uint32(v7+4*v8+408), 22)
			d.DTWrite32(uint32(v7+4*v8+468), 0xFFFFFFFF)
		}
		d.DTInvoke(0x100074e0, DTContext{
			This: this,
			A2:   int32(d.DTRead32(v3 + 1452)),
			A3:   int32(d.DTRead32(v3 + 1456)),
			A4:   int32(d.DTRead32(v3 + 1460)),
		})
		d.DTWrite32(v3+1048, 1)
		return 0
	}
	if int32(int8(d.DTRead8(fp))) == 0 {
		d.DTWrite32(v3+1480, 0)
	}
	d.DTWrite32(v3+1048, 1)
	return 0
}

// DT123C0_F10013980 ports sub_10013980 (184 bytes).
func (d *DTRuntime) DT123C0_F10013980(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	v2 := int32(d.DTRead32(d.DTRead32(this)))
	v3 := int32(d.DTRead32(uint32(v2 + 12)))
	v4 := d.DTRead32(uint32(v2 + 28))
	v5 := int32(d.DTRead32(v4 + 1388))
	d.DTWrite32(v4+1456, 14)
	d.DTWrite32(v4+1472, 14)
	d.DTWrite32(v4+1448, 1)
	d.DTWrite32(v4+1452, uint32(v5))
	d.DTWrite32(v4+1460, 1)
	d.DTWrite32(v4+1464, 1)
	d.DTWrite32(v4+1468, uint32(v5))
	d.DTWrite32(v4+1476, 1)
	d.DTInvoke(0x100073c0, DTContext{This: this, A2: v5, A3: int32(fp), A4: int32(fp + 1)})
	v6 := int32(0)
	if int32(int8(d.DTRead8(fp))) == 1 {
		v6 = 1
	}
	if int32(int8(d.DTRead8(fp+1))) == 1 {
		v6++
	}
	v7 := uint32(v3 + 716*v5)
	if int32(d.DTRead32(v7)) == 1 && int32(d.DTRead32(v7+372)) != 99 {
		d.DTWrite32(v7+708, 69)
		d.DTWrite32(v7+712, uint32(v6+5))
	}
	d.DT123C0_F10013C90(this)
	return 0
}

// DT123C0_F10013A40 ports sub_10013A40 (149 bytes).
func (d *DTRuntime) DT123C0_F10013A40(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := int32(d.DTRead32(uint32(v1 + 12)))
	v3 := d.DTRead32(uint32(v1 + 28))
	v4 := int32(d.DTRead32(v3 + 1388))
	d.DTWrite32(v3+1448, 1)
	d.DTWrite32(v3+1452, uint32(v4))
	d.DTWrite32(v3+1456, 14)
	d.DTWrite32(v3+1460, 2)
	d.DTWrite32(v3+1464, 1)
	d.DTWrite32(v3+1468, uint32(v4))
	d.DTWrite32(v3+1472, 14)
	d.DTWrite32(v3+1476, 2)
	v5 := uint32(v2 + 716*v4)
	if int32(d.DTRead32(v5)) == 1 && int32(d.DTRead32(v5+372)) != 99 {
		d.DTWrite32(v5+708, 73)
		d.DTWrite32(v5+712, 2)
	}
	d.DT123C0_F10013C90(this)
	return 0
}

// DT123C0_F10013AE0 ports sub_10013AE0 (189 bytes).
func (d *DTRuntime) DT123C0_F10013AE0(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	v2 := int32(d.DTRead32(d.DTRead32(this)))
	v3 := int32(d.DTRead32(uint32(v2 + 12)))
	v4 := d.DTRead32(uint32(v2 + 28))
	v5 := int32(d.DTRead32(v4 + 1388))
	d.DTWrite32(v4+1460, 3)
	d.DTWrite32(v4+1476, 3)
	d.DTWrite32(v4+1456, 14)
	d.DTWrite32(v4+1472, 14)
	d.DTWrite32(v4+1448, 1)
	d.DTWrite32(v4+1452, uint32(v5))
	d.DTWrite32(v4+1464, 1)
	d.DTWrite32(v4+1468, uint32(v5))
	d.DTInvoke(0x100073c0, DTContext{This: this, A2: v5, A3: int32(fp), A4: int32(fp + 1)})
	v6 := int32(0)
	if int32(int8(d.DTRead8(fp))) == 1 {
		v6 = 1
	}
	if int32(int8(d.DTRead8(fp+1))) == 1 {
		v6++
	}
	v7 := uint32(v3 + 716*v5)
	if int32(d.DTRead32(v7)) == 1 && int32(d.DTRead32(v7+372)) != 99 {
		d.DTWrite32(v7+708, 70)
		d.DTWrite32(v7+712, uint32(v6+10))
	}
	d.DT123C0_F10013C90(this)
	return 0
}

// DT123C0_F10013BA0 ports sub_10013BA0 (149 bytes).
func (d *DTRuntime) DT123C0_F10013BA0(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := int32(d.DTRead32(uint32(v1 + 12)))
	v3 := d.DTRead32(uint32(v1 + 28))
	v4 := int32(d.DTRead32(v3 + 1388))
	d.DTWrite32(v3+1448, 1)
	d.DTWrite32(v3+1452, uint32(v4))
	d.DTWrite32(v3+1456, 14)
	d.DTWrite32(v3+1460, 4)
	d.DTWrite32(v3+1464, 1)
	d.DTWrite32(v3+1468, uint32(v4))
	d.DTWrite32(v3+1472, 14)
	d.DTWrite32(v3+1476, 4)
	v5 := uint32(v2 + 716*v4)
	if int32(d.DTRead32(v5)) == 1 && int32(d.DTRead32(v5+372)) != 99 {
		d.DTWrite32(v5+708, 74)
		d.DTWrite32(v5+712, 1)
	}
	d.DT123C0_F10013C90(this)
	return 0
}

// DT123C0_F10013C40 ports sub_10013C40 (70 bytes).
func (d *DTRuntime) DT123C0_F10013C40(this uint32) int32 {
	v2 := int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 28)))
	d.DTInvoke(0x10006420, DTContext{This: this})
	v3 := int32(d.DTRead32(uint32(v2 + 1404)))
	if v3 != 0 {
		if v3 == 1 {
			d.DTWrite32(uint32(v2+1404), 99)
		}
		return 0
	}
	d.DT123C0_F10013C90(this)
	d.DTWrite32(uint32(v2+1404), 1)
	return 0
}

// DT123C0_F10013C90 ports sub_10013C90 (652 bytes). It is the character
// action dispatcher: it inspects the action slot at the current character and
// runs the handler selected by the slot id, one step per call (the state
// lives in the slot's timer at +712).
func (d *DTRuntime) DT123C0_F10013C90(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	var (
		v2, v4, v6, v8, v11, v12 int32
		v3, v5, v7, v9           uint32
	)
	bb := uint32(0)
	for {
		switch bb {
		case 0:
			v2 = int32(d.DTRead32(d.DTRead32(this)))
			v3 = d.DTRead32(uint32(v2 + 28))
			v4 = int32(d.DTRead32(v3 + 1388))
			v5 = uint32(int32(d.DTRead32(uint32(v2+12))) + 716*v4)
			if int32(d.DTRead32(v5)) != 1 {
				bb = 1
			} else {
				bb = 2
			}
		case 1:
			bb = 3
		case 2:
			if int32(d.DTRead32(v5+372)) == 99 {
				bb = 5
			} else {
				bb = 6
			}
		case 3:
			d.DTWrite32(fp+1, uint32(int32(d.DTRead32(v5+708))))
			switch int32(d.DTRead32(fp + 1)) {
			case 55:
				bb = 18
			case 56:
				bb = 19
			case 57:
				bb = 20
			case 58:
				bb = 21
			case 59:
				bb = 22
			case 60:
				bb = 23
			case 61:
				bb = 24
			case 62:
				bb = 25
			case 63:
				bb = 26
			case 64:
				bb = 27
			case 65:
				bb = 28
			case 66:
				bb = 29
			case 67:
				bb = 30
			case 68:
				bb = 31
			case 69:
				bb = 32
			case 70:
				bb = 33
			case 71:
				bb = 34
			case 72:
				bb = 35
			case 73:
				bb = 36
			case 74:
				bb = 37
			default:
				bb = 38
			}
		case 4:
			bb = 2
		case 5:
			bb = 7
		case 6:
			v6 = 0
			v7 = v5 + 592
			bb = 68
		case 7:
			if int32(d.DTRead32(v5)) == 1 && int32(d.DTRead32(v5+372)) != 99 {
				bb = 8
			} else {
				bb = 9
			}
		case 8:
			v8 = 0
			v9 = v5 + 668
			bb = 10
		case 9:
			bb = 3
		case 10:
			if int32(d.DTRead32(v9)) != 48 {
				bb = 11
			} else {
				bb = 12
			}
		case 11:
			v8++
			v9 += 4
			if v8 >= 2 {
				bb = 13
			} else {
				bb = 14
			}
		case 12:
			d.DTInvoke(0x10018250, DTContext{This: this, A2: int32(fp)})
			return 0
		case 13:
			bb = 3
		case 14:
			bb = 10
		case 15:
			bb = 14
		case 16:
			bb = 9
		case 17:
			if int32(int8(d.DTRead8(fp))) == 1 {
				bb = 60
			} else {
				bb = 61
			}
		case 18:
			d.DTInvoke(0x10019340, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 19:
			d.DTInvoke(0x10019d80, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 20:
			d.DTInvoke(0x1001a7c0, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 21:
			d.DTInvoke(0x1001b200, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 22:
			d.DTInvoke(0x1001beb0, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 23:
			d.DTInvoke(0x1001c200, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 24:
			d.DTInvoke(0x1001cc40, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 25:
			d.DTInvoke(0x1001d680, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 26:
			d.DTInvoke(0x1001db20, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 27:
			d.DTInvoke(0x1001e560, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 28:
			d.DTInvoke(0x1001efb0, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 29:
			d.DTInvoke(0x1001fa00, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 30:
			d.DTInvoke(0x10020450, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 31:
			d.DTInvoke(0x100208f0, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 32:
			d.DTInvoke(0x10020920, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 33:
			d.DTInvoke(0x10020950, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 34:
			d.DTInvoke(0x10020980, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 35:
			d.DTInvoke(0x10020da0, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 36:
			d.DTInvoke(0x10021240, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 37:
			d.DTInvoke(0x10021270, DTContext{This: this, A2: int32(fp)})
			bb = 17
		case 38:
			bb = 17
		case 39:
			bb = 19
		case 40:
			bb = 20
		case 41:
			bb = 21
		case 42:
			bb = 22
		case 43:
			bb = 23
		case 44:
			bb = 24
		case 45:
			bb = 25
		case 46:
			bb = 26
		case 47:
			bb = 27
		case 48:
			bb = 28
		case 49:
			bb = 29
		case 50:
			bb = 30
		case 51:
			bb = 31
		case 52:
			bb = 32
		case 53:
			bb = 33
		case 54:
			bb = 34
		case 55:
			bb = 35
		case 56:
			bb = 36
		case 57:
			bb = 37
		case 58:
			bb = 38
		case 59:
			bb = 17
		case 60:
			t2 := int32(d.DTRead32(v5+712)) - 1
			d.DTWrite32(v5+712, uint32(t2))
			if t2 <= 0 {
				bb = 62
			} else {
				bb = 63
			}
		case 61:
			return 0
		case 62:
			v11 = int32(d.DTRead32(fp + 1))
			d.DTWrite32(v5+708, 0)
			if v11 != 61 {
				bb = 64
			} else {
				bb = 65
			}
		case 63:
			d.DTInvoke(0x10007530, DTContext{This: this, A2: v4, A3: int32(d.DTRead32(fp + 1))})
			bb = 61
		case 64:
			d.DTWrite32(v3+2192, 0)
			v12 = int32(d.DTRead32(v3 + 2280))
			d.DTWrite32(v3+2188, 1)
			d.DTWrite32(v3+2196, uint32(v4))
			d.DTWrite32(v3+uint32(v12+550)*4, uint32(v11))
			d.DTWrite32(v3+2280, uint32(int32(d.DTRead32(v3+2280))+1))
			bb = 65
		case 65:
			d.DTWrite32(v3+1048, 1)
			d.DTInvoke(0x10007530, DTContext{This: this, A2: v4, A3: v11})
			return 0
		case 66:
			bb = 63
		case 67:
			bb = 6
		case 68:
			if int32(d.DTRead32(v7)) != 35 {
				bb = 69
			} else {
				bb = 70
			}
		case 69:
			v6++
			v7 += 4
			if v6 >= 3 {
				bb = 71
			} else {
				bb = 72
			}
		case 70:
			d.DTInvoke(0x10016cb0, DTContext{This: this, A2: int32(fp)})
			return 0
		case 71:
			bb = 7
		case 72:
			bb = 68
		case 73:
			bb = 72
		case 74:
			return 0
		default:
			panic("dt123c0: unreachable basic block")
		}
	}
}

// DT123C0_F10013F70 ports sub_10013F70 (498 bytes).
func (d *DTRuntime) DT123C0_F10013F70(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	v1 := int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 28)))
	d.DTInvoke(0x10006420, DTContext{This: this})
	// step mirrors the decompiled state machine: if the state at +1404 is
	// `state`, advance it and run the handler; the enclosing if is taken
	// when the handler did not report success.
	step := func(state int32, call func()) bool {
		if int32(d.DTRead32(uint32(v1+1404))) != state {
			return false
		}
		d.DTWrite32(uint32(v1+1404), uint32(state+1))
		call()
		return int32(int8(d.DTRead8(fp))) == 1
	}
	if !step(0, func() { d.DTInvoke(0x10016cf0, DTContext{This: this, A2: int32(fp)}) }) {
		if !step(1, func() { d.DTInvoke(0x10016e70, DTContext{This: this, A2: int32(fp)}) }) {
			if !step(2, func() { d.DTInvoke(0x10016ff0, DTContext{This: this, A2: int32(fp)}) }) {
				if !step(3, func() { d.DTInvoke(0x100172b0, DTContext{This: this, A2: int32(fp)}) }) {
					if !step(4, func() { d.DTInvoke(0x10017790, DTContext{This: this, A2: int32(fp)}) }) {
						if !step(5, func() { d.DTInvoke(0x10017ba0, DTContext{This: this, A2: int32(fp)}) }) {
							if !step(6, func() { d.DTInvoke(0x10017ba0, DTContext{This: this, A2: int32(fp)}) }) {
								if !step(7, func() { d.DTInvoke(0x10017ba0, DTContext{This: this, A2: int32(fp)}) }) {
									if !step(8, func() { d.DTInvoke(0x10017fb0, DTContext{This: this, A2: int32(fp)}) }) {
										if !step(9, func() { d.DTInvoke(0x10017fb0, DTContext{This: this, A2: int32(fp)}) }) {
											if !step(10, func() { d.DT123C0_F10014170(this, fp) }) {
												if int32(d.DTRead32(uint32(v1+1404))) == 11 {
													d.DTWrite32(uint32(v1+1404), 99)
												}
											}
										}
									}
								}
							}
						}
					}
				}
			}
		}
	}
	return 0
}

// DT123C0_F10014170 ports sub_10014170 (1060 bytes): it expires the timers
// of the current character's action slots and queues every expired slot as a
// pending event on the game object.
func (d *DTRuntime) DT123C0_F10014170(this, a2 uint32) int32 {
	v2 := int32(d.DTRead32(d.DTRead32(this)))
	v3 := int32(15)
	v4 := d.DTRead32(uint32(v2 + 28))
	v5 := int32(d.DTRead32(v4 + 1388))
	v43 := int8(0)
	v6 := uint32(int32(d.DTRead32(uint32(v2+12))) + 716*v5)
	v44 := v6
	v7 := v6 + 408
	for {
		if int32(d.DTRead32(v7)) != 0 {
			v8 := int32(d.DTRead32(v7 + 60))
			if v8 != -1 {
				v9 := v8 - 1
				d.DTWrite32(v7+60, uint32(v9))
				if v9 <= 0 {
					v10 := int32(d.DTRead32(v4 + 2280))
					d.DTWrite32(v4+2188, 1)
					d.DTWrite32(v4+2192, 0)
					d.DTWrite32(v4+2196, uint32(v5))
					v43 = 1
					d.DTWrite32(uint32(v4+uint32(v10+550)*4), uint32(int32(d.DTRead32(v7))))
					v6 = v44
					d.DTWrite32(v4+2280, uint32(int32(d.DTRead32(v4+2280))+1))
					d.DTWrite32(v7, 0)
				}
			}
		}
		v7 += 4
		v3--
		if v3 == 0 {
			break
		}
	}
	v11 := v6 + 528
	v45 := int32(2)
	for {
		if int32(d.DTRead32(v11)) != 0 {
			v12 := int32(d.DTRead32(v11 + 8))
			if v12 != -1 {
				v13 := v12 - 1
				d.DTWrite32(v11+8, uint32(v13))
				if v13 <= 0 {
					v14 := int32(d.DTRead32(v4 + 2280))
					d.DTWrite32(v4+2188, 1)
					d.DTWrite32(v4+2192, 0)
					d.DTWrite32(v4+2196, uint32(v5))
					v43 = 1
					d.DTWrite32(uint32(v4+uint32(v14+550)*4), uint32(int32(d.DTRead32(v11))))
					d.DTWrite32(v4+2280, uint32(int32(d.DTRead32(v4+2280))+1))
					d.DTWrite32(v11, 0)
				}
			}
		}
		v11 += 4
		v45--
		if v45 == 0 {
			break
		}
	}
	if int32(d.DTRead32(v6+544)) != 0 {
		v15 := int32(d.DTRead32(v6 + 548))
		if v15 != -1 {
			v16 := v15 - 1
			d.DTWrite32(v6+548, uint32(v16))
			if v16 <= 0 {
				v17 := int32(d.DTRead32(v4 + 2280))
				d.DTWrite32(v4+2188, 1)
				d.DTWrite32(v4+2192, 0)
				d.DTWrite32(v4+2196, uint32(v5))
				v43 = 1
				d.DTWrite32(uint32(v4+uint32(v17+550)*4), uint32(int32(d.DTRead32(v6+544))))
				d.DTWrite32(v4+2280, uint32(int32(d.DTRead32(v4+2280))+1))
				d.DTWrite32(v6+544, 0)
			}
		}
	}
	if int32(d.DTRead32(v6+560)) != 0 {
		v18 := int32(d.DTRead32(v6 + 564))
		if v18 != -1 {
			v19 := v18 - 1
			d.DTWrite32(v6+564, uint32(v19))
			if v19 <= 0 {
				v20 := int32(d.DTRead32(v4 + 2280))
				d.DTWrite32(v4+2188, 1)
				d.DTWrite32(v4+2192, 0)
				d.DTWrite32(v4+2196, uint32(v5))
				v43 = 1
				d.DTWrite32(uint32(v4+uint32(v20+550)*4), uint32(int32(d.DTRead32(v6+560))))
				d.DTWrite32(v4+2280, uint32(int32(d.DTRead32(v4+2280))+1))
				d.DTWrite32(v6+560, 0)
			}
		}
	}
	v21 := v6 + 568
	v22 := int32(2)
	for {
		if int32(d.DTRead32(v21)) != 0 {
			v23 := int32(d.DTRead32(v21 + 8))
			if v23 != -1 {
				v24 := v23 - 1
				d.DTWrite32(v21+8, uint32(v24))
				if v24 <= 0 {
					v25 := int32(d.DTRead32(v4 + 2280))
					d.DTWrite32(v4+2188, 1)
					d.DTWrite32(v4+2192, 0)
					d.DTWrite32(v4+2196, uint32(v5))
					v43 = 1
					d.DTWrite32(uint32(v4+uint32(v25+550)*4), uint32(int32(d.DTRead32(v21))))
					v6 = v44
					d.DTWrite32(v4+2280, uint32(int32(d.DTRead32(v4+2280))+1))
					d.DTWrite32(v21, 0)
				}
			}
		}
		v21 += 4
		v22--
		if v22 == 0 {
			break
		}
	}
	v26 := v6 + 592
	v46 := int32(3)
	for {
		if int32(d.DTRead32(v26)) != 0 {
			v27 := int32(d.DTRead32(v26 + 12))
			if v27 != -1 {
				v28 := v27 - 1
				d.DTWrite32(v26+12, uint32(v28))
				if v28 <= 0 {
					v29 := int32(d.DTRead32(v4 + 2280))
					d.DTWrite32(v4+2188, 1)
					d.DTWrite32(v4+2192, 0)
					d.DTWrite32(v4+2196, uint32(v5))
					d.DTWrite32(uint32(v4+uint32(v29+550)*4), uint32(int32(d.DTRead32(v26))))
					d.DTWrite32(v4+2280, uint32(int32(d.DTRead32(v4+2280))+1))
					if int32(d.DTRead32(v26)) == 35 {
						d.DTWrite32(v4+1048, 1)
					}
					d.DTWrite32(v26, 0)
					v43 = 1
				}
			}
		}
		v26 += 4
		v46--
		if v46 == 0 {
			break
		}
	}
	v30 := v6 + 628
	v31 := int32(2)
	for {
		if int32(d.DTRead32(v30)) != 0 {
			v32 := int32(d.DTRead32(v30 + 8))
			if v32 != -1 {
				v33 := v32 - 1
				d.DTWrite32(v30+8, uint32(v33))
				if v33 <= 0 {
					v34 := int32(d.DTRead32(v4 + 2280))
					d.DTWrite32(v4+2188, 1)
					d.DTWrite32(v4+2192, 0)
					d.DTWrite32(v4+2196, uint32(v5))
					v43 = 1
					d.DTWrite32(uint32(v4+uint32(v34+550)*4), uint32(int32(d.DTRead32(v30))))
					v6 = v44
					d.DTWrite32(v4+2280, uint32(int32(d.DTRead32(v4+2280))+1))
					d.DTWrite32(v30, 0)
				}
			}
		}
		v30 += 4
		v31--
		if v31 == 0 {
			break
		}
	}
	v35 := v6 + 668
	v47 := int32(2)
	for {
		if int32(d.DTRead32(v35)) != 0 {
			v36 := int32(d.DTRead32(v35 + 8))
			if v36 != -1 {
				v37 := v36 - 1
				d.DTWrite32(v35+8, uint32(v37))
				if v37 <= 0 {
					v38 := int32(d.DTRead32(v4 + 2280))
					d.DTWrite32(v4+2188, 1)
					d.DTWrite32(v4+2192, 0)
					d.DTWrite32(v4+2196, uint32(v5))
					d.DTWrite32(uint32(v4+uint32(v38+550)*4), uint32(int32(d.DTRead32(v35))))
					d.DTWrite32(v4+2280, uint32(int32(d.DTRead32(v4+2280))+1))
					if int32(d.DTRead32(v35)) == 48 {
						d.DTWrite32(v4+1048, 1)
					}
					d.DTWrite32(v35, 0)
					v43 = 1
				}
			}
		}
		v35 += 4
		v47--
		if v47 == 0 {
			break
		}
	}
	if int32(d.DTRead32(v6+684)) != 0 {
		v39 := int32(d.DTRead32(v6 + 688))
		if v39 == -1 {
			d.DTWrite8(a2, uint8(v43))
			return 0
		}
		v40 := v39 - 1
		d.DTWrite32(v6+688, uint32(v40))
		if v40 > 0 {
			d.DTWrite8(a2, uint8(v43))
		} else {
			v41 := int32(d.DTRead32(v4 + 2280))
			d.DTWrite32(v4+2188, 1)
			d.DTWrite32(v4+2192, 0)
			d.DTWrite32(v4+2196, uint32(v5))
			d.DTWrite32(uint32(v4+uint32(v41+550)*4), uint32(int32(d.DTRead32(v6+684))))
			d.DTWrite32(v4+2280, uint32(int32(d.DTRead32(v4+2280))+1))
			d.DTWrite32(v6+684, 0)
			d.DTWrite8(a2, 1)
		}
		return 0
	}
	d.DTWrite8(a2, uint8(v43))
	return 0
}

// DT123C0_F100145A0 ports sub_100145A0 (275 bytes).
func (d *DTRuntime) DT123C0_F100145A0(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	v2 := int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 28)))
	d.DTInvoke(0x10006420, DTContext{This: this})
	if int32(d.DTRead32(uint32(v2+1404))) == 0 {
		d.DTWrite32(uint32(v2+1404), 1)
		d.DT123C0_F100146C0(this)
	}
	// step mirrors the decompiled chain: if the state at +1404 is `state`,
	// advance it and run the handler; the enclosing if is taken when the
	// handler did not report success.
	step := func(state int32, a2 int32) bool {
		if int32(d.DTRead32(uint32(v2+1404))) != state {
			return false
		}
		d.DTWrite32(uint32(v2+1404), uint32(state+1))
		d.DT123C0_F100148F0(this, a2, fp)
		return int32(int8(d.DTRead8(fp))) == 1
	}
	if !step(1, 0) {
		if !step(2, 1) {
			if !step(3, 2) {
				if !step(4, 3) {
					if !step(5, 4) {
						if int32(d.DTRead32(uint32(v2+1404))) == 6 {
							d.DTWrite32(uint32(v2+1404), 99)
						}
					}
				}
			}
		}
	}
	return 0
}

// DT123C0_F100146C0 ports sub_100146C0 (553 bytes): it collects the queued
// events of the current character and records the ones that belong to the
// cursor tile.
func (d *DTRuntime) DT123C0_F100146C0(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := d.DTRead32(uint32(v1 + 28))
	v3 := d.DTRead32(uint32(v1 + 12))
	v31 := v3
	v29 := v2
	if int32(d.DTRead32(v2+2356)) <= 0 {
		return 0
	}
	v4 := int32(d.DTRead32(v2 + 1388))
	d.DTWrite32(v2+2360, uint32(v4))
	v27 := int32(0)
	v5 := v2 + 2336
	v32 := int32(uint32(v3 + uint32(39*v4+900)*4))
	for {
		v6 := int32(d.DTRead32(v5))
		v7 := v3 + uint32(179*int32(d.DTRead32(v5)))*4
		if int32(d.DTRead32(v7)) == 1 && int32(d.DTRead32(v7+372)) != 99 {
			v8 := v7 + 668
			v9 := int32(2)
			for {
				if int32(d.DTRead32(v8)) == 49 {
					d.DTWrite32(v2+uint32(v6+591)*4, 49)
				}
				v8 += 4
				v9--
				if v9 == 0 {
					break
				}
			}
			if int32(d.DTRead32(v2+uint32(v6+591)*4)) == 49 {
				v10 := int32(d.DTRead32(v7 + 380))
				v11 := int32(d.DTRead32(v7 + 384))
				v12 := int32(d.DTRead32(uint32(v32 + 124)))
				v13 := int32(d.DTRead32(uint32(v32 + 128)))
				if (v10 == v12 && v11-1 == v13) || (v10+1 == v12 && v11 == v13) ||
					(v10 == v12 && v11+1 == v13) || (v10-1 == v12 && v11 == v13) {
					v2 = v29
					d.DTWrite32(v29+uint32(v6+596)*4, 1)
					d.DTWrite32(v29+uint32(v6+601)*4, 1)
				} else {
					v2 = v29
				}
			}
		}
		v5 += 4
		v27++
		if v27 >= int32(d.DTRead32(v2+2356)) {
			break
		}
		v3 = v31
	}
	v14 := v31
	v15 := int32(0)
	v16 := v2 + 2364
	v28 := int32(0)
	v30 := v2 + 2364
	for {
		if int32(d.DTRead32(v14)) == 1 {
			v17 := v14 + 668
			if int32(d.DTRead32(v14+372)) != 99 {
				v18 := int32(2)
				for {
					if int32(d.DTRead32(v17)) == 48 {
						d.DTWrite32(v16, 48)
					}
					v17 += 4
					v18--
					if v18 == 0 {
						break
					}
				}
				if int32(d.DTRead32(v16)) == 48 {
					v19 := int32(d.DTRead32(v2 + 2356))
					v20 := int8(0)
					if v19 > 0 {
						v21 := v2 + 2336
						for {
							if int32(d.DTRead32(v21)) != v15 {
								v20 = 1
							}
							v21 += 4
							v19--
							if v19 == 0 {
								break
							}
						}
						if int32(v20) == 1 {
							v22 := int32(d.DTRead32(v14 + 380))
							v23 := int32(d.DTRead32(v14 + 384))
							v24 := int32(d.DTRead32(uint32(v32 + 124)))
							v25 := int32(d.DTRead32(uint32(v32 + 128)))
							if (v22 == v24 && v23-1 == v25) || (v22+1 == v24 && v23 == v25) ||
								(v22 == v24 && v23+1 == v25) || (v22-1 == v24 && v23 == v25) {
								v16 = v30
								d.DTWrite32(v30+20, 1)
							} else {
								v16 = v30
							}
							v15 = v28
							d.DTWrite32(v16+40, 1)
						}
					}
				}
			}
		}
		v15++
		v14 += 716
		v16 += 4
		v28 = v15
		v30 = v16
		if v15 >= 5 {
			break
		}
	}
	return 0
}

// DT123C0_F100148F0 ports sub_100148F0 (115 bytes).
func (d *DTRuntime) DT123C0_F100148F0(this uint32, a2 int32, a3 uint32) int32 {
	v3 := int32(d.DTRead32(d.DTRead32(this)))
	v4 := int32(d.DTRead32(uint32(v3 + 12)))
	v5 := int32(d.DTRead32(uint32(v3 + 28)))
	d.DTWrite8(a3, 0)
	if int32(d.DTRead32(uint32(v5+4*a2+2404))) == 1 &&
		int32(d.DTRead32(uint32(v4+156*int32(d.DTRead32(uint32(v5+2360)))+3600))) == 1 &&
		int32(d.DTRead32(uint32(v4+156*int32(d.DTRead32(uint32(v5+2360)))+3716))) != 99 {
		v6 := int32(d.DTRead32(uint32(v5 + 4*a2 + 2364)))
		if v6 == 48 {
			d.DTInvoke(0x10018290, DTContext{This: this, A2: a2, A3: int32(a3)})
			return 0
		}
		if v6 == 49 {
			d.DTInvoke(0x10018320, DTContext{This: this, A2: a2, A3: int32(a3)})
		}
	}
	return 0
}

// DT123C0_F10014970 ports sub_10014970 (141 bytes).
func (d *DTRuntime) DT123C0_F10014970(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := int32(d.DTRead32(uint32(v1 + 12)))
	v3 := d.DTRead32(uint32(v1 + 28))
	d.DTInvoke(0x10006320, DTContext{This: this})
	v4 := int32(d.DTRead32(v3 + 1388))
	d.DTWrite32(v3+1400, 2)
	v5 := 39 * v4
	v6 := v2 + 156*v4 + 3600
	if int32(d.DTRead32(uint32(v2+4*v5+3740))) != 0 {
		d.DTWrite32(v3+1400, 9)
	}
	if int32(d.DTRead32(v3+1400)) == 2 {
		if int32(d.DTRead32(v3+164)) == 1 {
			d.DTWrite32(v3+1400, 4)
		}
		if int32(d.DTRead32(v3+1400)) == 2 {
			switch int32(d.DTRead32(uint32(v6 + 4))) {
			case 0, 1, 2, 3, 4, 5, 6:
				d.DTWrite32(v3+1400, 3)
			default:
				return 0
			}
		}
	}
	return 0
}

// DT123C0_F10014A20 ports sub_10014A20 (70 bytes).
func (d *DTRuntime) DT123C0_F10014A20(this uint32) int32 {
	v2 := int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 28)))
	d.DTInvoke(0x10006420, DTContext{This: this})
	v3 := int32(d.DTRead32(uint32(v2 + 1404)))
	if v3 != 0 {
		if v3 == 1 {
			d.DTWrite32(uint32(v2+1404), 99)
		}
		return 0
	}
	d.DT123C0_F10014A70(this)
	d.DTWrite32(uint32(v2+1404), 1)
	return 0
}

// DT123C0_F10014A70 ports sub_10014A70 (561 bytes): it resolves the target
// of the current action from the character and cursor positions.
func (d *DTRuntime) DT123C0_F10014A70(this uint32) int32 {
	fp := d.DTEnter(64)
	defer d.DTLeave(64)
	var (
		v1, i, v4, v6, v7, v8, v9, v10, v11, v12, v15, v18, v20 int32
		v2, v5, v13, v14, v17, v19                              uint32
	)
	bb := uint32(0)
	for {
		switch bb {
		case 0:
			v1 = int32(d.DTRead32(this))
			d.DTWrite32(fp+12, this)
			d.DTWrite32(fp+4, d.DTRead32(uint32(int32(d.DTRead32(uint32(v1)))+12)))
			v2 = d.DTRead32(fp+4) + 704
			i = 0
			bb = 1
		case 1:
			if i < 5 {
				bb = 2
			} else {
				bb = 4
			}
		case 2:
			v4 = int32(d.DTRead32(v2 - 704))
			d.DTWrite32(fp+36+uint32(i)*4, 0)
			d.DTWrite32(fp+16+uint32(i)*4, 0xFFFFFFFF)
			if v4 == 1 && int32(d.DTRead32(v2-332)) != 99 {
				bb = 5
			} else {
				bb = 6
			}
		case 3:
			i++
			bb = 1
		case 4:
			v11 = 0
			v12 = -1
			d.DTWrite32(fp, 5)
			v13 = d.DTRead32(fp+4) + 692
			bb = 18
		case 5:
			v5 = v2 - 120
			v6 = 2
			bb = 7
		case 6:
			v2 += 716
			bb = 3
		case 7:
			v7 = int32(d.DTRead32(v5 - 16))
			if v7 != 0 {
				bb = 10
			} else {
				bb = 11
			}
		case 8:
			if v6 != 0 {
				bb = 7
			} else {
				bb = 9
			}
		case 9:
			v9 = int32(d.DTRead32(v2 - 8))
			if v9 != 0 {
				bb = 14
			} else {
				bb = 15
			}
		case 10:
			v8 = int32(d.DTRead32(v5))
			if int32(d.DTRead32(fp+16+uint32(i)*4)) < int32(d.DTRead32(v5)) {
				bb = 12
			} else {
				bb = 13
			}
		case 11:
			v5 += 4
			v6--
			bb = 8
		case 12:
			d.DTWrite32(fp+36+uint32(i)*4, uint32(v7))
			d.DTWrite32(fp+16+uint32(i)*4, uint32(v8))
			bb = 13
		case 13:
			bb = 11
		case 14:
			v10 = int32(d.DTRead32(v2))
			if int32(d.DTRead32(fp+16+uint32(i)*4)) < int32(d.DTRead32(v2)) {
				bb = 16
			} else {
				bb = 17
			}
		case 15:
			bb = 6
		case 16:
			d.DTWrite32(fp+36+uint32(i)*4, uint32(v9))
			d.DTWrite32(fp+16+uint32(i)*4, uint32(v10))
			bb = 17
		case 17:
			bb = 15
		case 18:
			if int32(d.DTRead32(v13-692)) == 1 && int32(d.DTRead32(v13-320)) != 99 {
				bb = 21
			} else {
				bb = 22
			}
		case 19:
			if int32(d.DTRead32(fp)) != 0 {
				bb = 18
			} else {
				bb = 20
			}
		case 20:
			if v11 != 0 {
				bb = 30
			} else {
				bb = 32
			}
		case 21:
			v14 = v13 - 76
			v15 = 3
			bb = 23
		case 22:
			v13 += 716
			d.DTWrite32(fp, uint32(int32(d.DTRead32(fp))-1))
			bb = 19
		case 23:
			if int32(d.DTRead32(v14-24)) != 0 && v12 < int32(d.DTRead32(v14)) {
				bb = 26
			} else {
				bb = 27
			}
		case 24:
			if v15 != 0 {
				bb = 23
			} else {
				bb = 25
			}
		case 25:
			if int32(d.DTRead32(v13-8)) != 0 && v12 < int32(d.DTRead32(v13)) {
				bb = 28
			} else {
				bb = 29
			}
		case 26:
			v11 = int32(d.DTRead32(v14 - 24))
			v12 = int32(d.DTRead32(v14))
			bb = 27
		case 27:
			v14 += 4
			v15--
			bb = 24
		case 28:
			v11 = int32(d.DTRead32(v13 - 8))
			v12 = int32(d.DTRead32(v13))
			bb = 29
		case 29:
			bb = 22
		case 30:
			if v11 == 38 {
				bb = 33
			} else {
				bb = 34
			}
		case 31:
			d.DT123C0_F10014D00(this, int32(fp+4), int8(d.DTRead8(fp)))
			return 0
		case 32:
			bb = 46
		case 33:
			d.DT123C0_F10015E00(d.DTRead32(fp + 12))
			return 0
		case 34:
			d.DTWrite8(fp, 1)
			switch v11 {
			case 35:
				bb = 37
			case 36:
				bb = 38
			case 37:
				bb = 39
			case 39:
				bb = 40
			case 40:
				bb = 41
			case 50:
				bb = 42
			default:
				bb = 43
			}
		case 35:
			bb = 34
		case 36:
			d.DTWrite32(fp+4, 0)
			d.DTWrite8(fp+8, 0)
			switch v11 {
			case 35:
				bb = 67
			case 36:
				bb = 68
			case 37:
				bb = 69
			case 39:
				bb = 70
			case 40:
				bb = 71
			case 50:
				bb = 72
			default:
				bb = 73
			}
		case 37:
			if int32(d.DTRead32(fp+36)) != 0 && v12 < int32(d.DTRead32(fp+16)) {
				bb = 44
			} else {
				bb = 45
			}
		case 38:
			bb = 39
		case 39:
			if int32(d.DTRead32(fp+36+4)) != 0 && v12 < int32(d.DTRead32(fp+16+4)) {
				bb = 49
			} else {
				bb = 50
			}
		case 40:
			if int32(d.DTRead32(fp+36+8)) != 0 && v12 < int32(d.DTRead32(fp+16+8)) {
				bb = 53
			} else {
				bb = 54
			}
		case 41:
			if int32(d.DTRead32(fp+36+12)) != 0 && v12 < int32(d.DTRead32(fp+16+12)) {
				bb = 57
			} else {
				bb = 58
			}
		case 42:
			if int32(d.DTRead32(fp+36+16)) != 0 && v12 < int32(d.DTRead32(fp+16+16)) {
				bb = 61
			} else {
				bb = 62
			}
		case 43:
			bb = 36
		case 44:
			bb = 46
		case 45:
			bb = 36
		case 46:
			v17 = d.DTRead32(fp + 4)
			d.DTWrite8(fp, 0)
			v18 = 0
			v19 = fp + 36
			bb = 80
		case 47:
			bb = 45
		case 48:
			bb = 38
		case 49:
			bb = 46
		case 50:
			bb = 36
		case 51:
			bb = 50
		case 52:
			bb = 40
		case 53:
			bb = 46
		case 54:
			bb = 36
		case 55:
			bb = 54
		case 56:
			bb = 41
		case 57:
			bb = 46
		case 58:
			bb = 36
		case 59:
			bb = 58
		case 60:
			bb = 42
		case 61:
			bb = 46
		case 62:
			bb = 36
		case 63:
			bb = 62
		case 64:
			bb = 43
		case 65:
			bb = 36
		case 66:
			bb = 31
		case 67:
			d.DTWrite32(fp+4, (d.DTRead32(fp+4)&0xFFFFFF00)|(uint32(uint8(1))<<0))
			bb = 66
		case 68:
			bb = 69
		case 69:
			d.DTWrite32(fp+4, (d.DTRead32(fp+4)&0xFFFF00FF)|(uint32(uint8(1))<<8))
			bb = 66
		case 70:
			d.DTWrite32(fp+4, (d.DTRead32(fp+4)&0xFF00FFFF)|(uint32(uint8(1))<<16))
			bb = 66
		case 71:
			d.DTWrite32(fp+4, (d.DTRead32(fp+4)&0xFFFFFF)|(uint32(uint8(1))<<24))
			bb = 66
		case 72:
			d.DTWrite8(fp+8, 1)
			bb = 66
		case 73:
			bb = 66
		case 74:
			bb = 68
		case 75:
			bb = 70
		case 76:
			bb = 71
		case 77:
			bb = 72
		case 78:
			bb = 73
		case 79:
			bb = 66
		case 80:
			d.DTWrite8(fp+4+uint32(v18), 0)
			if int32(d.DTRead32(v17)) == 1 && int32(d.DTRead32(v17+372)) != 99 {
				bb = 83
			} else {
				bb = 84
			}
		case 81:
			if v18 < 5 {
				bb = 80
			} else {
				bb = 82
			}
		case 82:
			bb = 31
		case 83:
			v20 = int32(d.DTRead32(v19))
			d.DTWrite8(fp+4+uint32(v18), 1)
			if v20 != 0 {
				bb = 85
			} else {
				bb = 86
			}
		case 84:
			v17 += 716
			v18++
			v19 += 4
			bb = 81
		case 85:
			d.DTWrite8(fp+4+uint32(v18), 0)
			bb = 86
		case 86:
			bb = 84
		case 87:
			return 0
		default:
			panic("dt123c0: unreachable basic block")
		}
	}
}

// DT123C0_F10014D00 ports sub_10014D00 (4314 bytes): the action/target
// selection for the current character. The Rust port keeps the
// decompilation's numbered basic blocks, so the Go port keeps the same
// block numbers and can be compared side by side.
func (d *DTRuntime) DT123C0_F10014D00(this uint32, a2 int32, a3 int8) int32 {
	fp := d.DTEnter(1968)
	defer d.DTLeave(1968)
	var (
		v4, v8, v14, v15, v22, v24, v26, v31, v33, v38, v39, v40, v42, v45, v46, v49, v51, v58, v59, v62, v63, v64, v68, v72, v74, v80, v81, v91, v94, v98, v101, v103, v106, v108                                                                                                                                                                             uint32
		v5, v6, v7, v9, v10, v11, v12, v13, v16, v17, v18, v19, v20, v21, v23, v25, v27, v29, v30, v32, v34, v35, v36, v37, v41, v43, v44, v47, v48, v50, v52, v53, v55, v56, v57, v60, v65, v66, v67, v69, v70, v71, v73, v76, v77, v78, v79, v82, v84, v85, v86, v87, v88, v89, v92, v93, v95, v96, v97, v99, v100, v102, v104, v105, v107, v109, v110, v111 int32
		v28, v83                                                                                                                                                                                                                                                                                                                                               int8
		v54, v61                                                                                                                                                                                                                                                                                                                                               bool
		i                                                                                                                                                                                                                                                                                                                                                      uint32
	)
	bb := uint32(0)
	for {
		switch bb {
		case 0:
			d.DTWrite32(fp+104, this)
			v4 = uint32(int32(d.DTRead32(d.DTRead32(this))))
			v5 = int32(d.DTRead32(v4 + 20))
			d.DTWrite32(fp+0, uint32(int32(d.DTRead32(v4+12))))
			d.DTWrite32(fp+88, uint32(int32(d.DTRead32(v4+28))))
			v6 = int32(d.DTRead32(d.DTRead32(fp+88) + 1388))
			d.DTWrite32(fp+120, uint32(v5+4840))
			d.DTWrite32(fp+100, uint32(v5))
			d.DTWrite32(fp+116, uint32(v6))
			v7 = int32(d.DTRead32(d.DTRead32(fp+0) + uint32(39*v6+931)*4))
			d.DTWrite32(fp+96, uint32(int32(d.DTRead32(fp+0)+uint32(39*v6+900)*4)))
			d.DTWrite32(fp+40, uint32(v7))
			d.DTWrite32(fp+36, uint32(int32(d.DTRead32(d.DTRead32(fp+0)+uint32(39*v6+932)*4))))
			d.DTWrite32(fp+112, uint32(int32(d.DTRead32(d.DTRead32(fp+0)+uint32(39*v6+933)*4))))
			d.DTWrite32(fp+16, uint32(v7+20*int32(d.DTRead32(fp+36))))
			d.DTInvoke(0x100064e0, DTContext{
				This: this,
				A2:   int32(fp + 128),
				A3:   int32(fp + 148),
				A4:   int32(d.DTRead32(d.DTRead32(fp+88) + 1384)),
				A5:   v6,
				A6:   0,
			})
			d.DTWrite32(fp+76, uint32(int32(d.DTRead32(fp+140))))
			d.DTWrite32(fp+108, d.DTRead32(fp+136))
			d.DTWrite32(fp+84, uint32(int32(d.DTRead32(fp+132))))
			d.DTWrite32(fp+124, uint32(int32(d.DTRead32(fp+144))))
			d.DTInvoke(0x10006940, DTContext{
				This: this,
				A2:   int32(fp + 92),
				A3:   int32(d.DTRead32(fp + 132)),
				A4:   int32(d.DTRead32(fp + 136)),
				A5:   int32(d.DTRead32(fp + 140)),
				A6:   int32(d.DTRead32(fp + 144)),
			})
			d.DTWrite32(fp+80, uint32(int32(d.DTRead32(d.DTRead32(fp+92)))))
			d.DTWrite32(fp+60, uint32(int32(d.DTRead32(d.DTRead32(fp+92)+4))))
			d.DTWrite32(fp+20, uint32(int32(d.DTRead32(d.DTRead32(fp+92)+8))))
			d.DTWrite32(fp+44, d.DTRead32(fp+92)+16)
			d.DTWrite32(fp+4, 0)
			d.DTWrite32(fp+32, 0)
			d.DTWrite32(fp+12, 0)
			d.DTWrite32(fp+48, uint32(int32(d.DTRead32(d.DTRead32(fp+92)+12))))
			v8 = d.DTRead32(fp+0) + 380
			d.DTWrite32(fp+64, fp+260)
			v9 = 0
			d.DTWrite32(fp+24, d.DTRead32(fp+0)+380)
			d.DTWrite32(fp+72, fp+160)
			bb = 1
		case 1:
			if int32(d.DTRead32(v8-380)) == 1 && int32(d.DTRead32(v8-8)) != 99 {
				bb = 4
			} else {
				bb = 5
			}
		case 2:
			if v9 < 5 {
				bb = 1
			} else {
				bb = 3
			}
		case 3:
			v18 = int32(d.DTRead32(uint32(int32(d.DTRead32(fp+96)) + 4)))
			if v18 == 2 && a3 == 0 {
				bb = 33
			} else {
				bb = 34
			}
		case 4:
			v10 = int32(d.DTRead32(v8)) + int32(d.DTRead32(fp+80))
			v11 = int32(d.DTRead32(fp+60)) + int32(d.DTRead32(v8+4))
			d.DTWrite8(fp+59, 0)
			d.DTWrite8(fp+31, 0)
			v12 = v10 + int32(d.DTRead32(fp+20))
			v13 = v11 + int32(d.DTRead32(fp+48))
			d.DTWrite32(fp+68, uint32(v11+int32(d.DTRead32(fp+48))))
			d.DTWrite32(fp+8, d.DTRead32(fp+44))
			d.DTWrite32(fp+52, uint32(v11))
			if v11 >= v11+int32(d.DTRead32(fp+48)) {
				bb = 6
			} else {
				bb = 8
			}
		case 5:
			v8 += 716
			v9++
			d.DTWrite32(fp+24, v8)
			d.DTWrite32(fp+12, uint32(v9))
			bb = 2
		case 6:
			v9 = int32(d.DTRead32(fp + 12))
			v8 = d.DTRead32(fp + 24)
			bb = 7
		case 7:
			if int32(int8(d.DTRead8(uint32(v9+a2)))) == 1 {
				bb = 27
			} else {
				bb = 28
			}
		case 8:
			v14 = uint32(20 * v11)
			bb = 9
		case 9:
			v15 = uint32(v10)
			if v10 < v12 {
				bb = 12
			} else {
				bb = 13
			}
		case 10:
			if int32(d.DTRead32(fp+52)) < v13 {
				bb = 9
			} else {
				bb = 11
			}
		case 11:
			v8 = d.DTRead32(fp + 24)
			v9 = int32(d.DTRead32(fp + 12))
			bb = 7
		case 12:
			bb = 14
		case 13:
			v14 += 20
			d.DTWrite32(fp+52, uint32(int32(d.DTRead32(fp+52))+1))
			bb = 10
		case 14:
			if int32(d.DTRead32(d.DTRead32(fp+8))) != 0 {
				bb = 17
			} else {
				bb = 18
			}
		case 15:
			if int32(v15) < v10+int32(d.DTRead32(fp+20)) {
				bb = 14
			} else {
				bb = 16
			}
		case 16:
			v13 = int32(d.DTRead32(fp + 68))
			bb = 13
		case 17:
			if v14 < 400 && v15 < 20 {
				bb = 19
			} else {
				bb = 20
			}
		case 18:
			v15++
			d.DTWrite32(fp+8, d.DTRead32(fp+8)+4)
			v12 = v10 + int32(d.DTRead32(fp+20))
			bb = 15
		case 19:
			v16 = int32(4 * (v14 + v15))
			if int32(d.DTRead32(uint32(v16+v5))) != -1 {
				bb = 21
			} else {
				bb = 22
			}
		case 20:
			bb = 18
		case 21:
			v17 = int32(d.DTRead32(uint32(v16 + v5 + 3200)))
			if v17 == -1 || v17 == v6+5 {
				bb = 23
			} else {
				bb = 24
			}
		case 22:
			bb = 20
		case 23:
			d.DTWrite8(fp+59, 1)
			if v15 == uint32(int32(d.DTRead32(fp+40))) && int32(d.DTRead32(fp+52)) == int32(d.DTRead32(fp+36)) {
				bb = 25
			} else {
				bb = 26
			}
		case 24:
			bb = 22
		case 25:
			d.DTWrite8(fp+31, 1)
			bb = 26
		case 26:
			bb = 24
		case 27:
			if int32(int8(d.DTRead8(fp+59))) == 1 {
				bb = 29
			} else {
				bb = 30
			}
		case 28:
			bb = 5
		case 29:
			d.DTWrite32(d.DTRead32(fp+72), uint32(v9))
			d.DTWrite32(fp+4, uint32(int32(d.DTRead32(fp+4))+1))
			d.DTWrite32(fp+72, d.DTRead32(fp+72)+4)
			bb = 30
		case 30:
			if int32(int8(d.DTRead8(fp+31))) == 1 {
				bb = 31
			} else {
				bb = 32
			}
		case 31:
			d.DTWrite32(d.DTRead32(fp+64), uint32(v9))
			d.DTWrite32(fp+32, uint32(int32(d.DTRead32(fp+32))+1))
			d.DTWrite32(fp+64, d.DTRead32(fp+64)+4)
			bb = 32
		case 32:
			bb = 28
		case 33:
			v19 = 0
			v20 = 9999
			v21 = 0
			v22 = d.DTRead32(fp+0) + 236
			bb = 35
		case 34:
			if v18 != 6 || a3 != 0 {
				bb = 53
			} else {
				bb = 55
			}
		case 35:
			if int32(d.DTRead32(v22-236)) == 1 && int32(d.DTRead32(v22+136)) != 99 && int32(d.DTRead32(v22)) <= v20 {
				bb = 38
			} else {
				bb = 39
			}
		case 36:
			if v21 < 5 {
				bb = 35
			} else {
				bb = 37
			}
		case 37:
			d.DTWrite32(fp+68, uint32(v19))
			if int32(int8(d.DTRead8(uint32(v19+a2)))) == 1 {
				bb = 40
			} else {
				bb = 41
			}
		case 38:
			v20 = int32(d.DTRead32(v22))
			v19 = v21
			bb = 39
		case 39:
			v22 += 716
			v21++
			bb = 36
		case 40:
			v23 = 0
			if int32(d.DTRead32(fp+4)) > 0 {
				bb = 42
			} else {
				bb = 43
			}
		case 41:
			bb = 34
		case 42:
			v24 = fp + 160
			bb = 44
		case 43:
			if v23 == int32(d.DTRead32(fp+4)) {
				bb = 50
			} else {
				bb = 52
			}
		case 44:
			if int32(d.DTRead32(v24)) == v19 {
				bb = 47
			} else {
				bb = 48
			}
		case 45:
			if v23 < int32(d.DTRead32(fp+4)) {
				bb = 44
			} else {
				bb = 46
			}
		case 46:
			bb = 43
		case 47:
			bb = 46
		case 48:
			v23++
			v24 += 4
			bb = 45
		case 49:
			bb = 48
		case 50:
			d.DTWrite32(fp+160, 0)
			d.DTWrite32(fp+4, 0)
			bb = 51
		case 51:
			d.DTWrite32(fp+260, 0)
			d.DTWrite32(fp+32, 0)
			bb = 41
		case 52:
			d.DTWrite32(fp+160, uint32(v19))
			d.DTWrite32(fp+4, 1)
			bb = 51
		case 53:
			v28 = int8(d.DTRead8(fp + 31))
			bb = 54
		case 54:
			if int32(d.DTRead32(fp+4)) <= 0 {
				bb = 67
			} else {
				bb = 68
			}
		case 55:
			v25 = 0
			v26 = d.DTRead32(fp+0) + 3600
			v27 = 20
			bb = 56
		case 56:
			if int32(d.DTRead32(v26)) == 1 && int32(d.DTRead32(v26+116)) != 99 {
				bb = 59
			} else {
				bb = 60
			}
		case 57:
			if v27 != 0 {
				bb = 56
			} else {
				bb = 58
			}
		case 58:
			v28 = 0
			if v25 >= 15 {
				bb = 61
			} else {
				bb = 62
			}
		case 59:
			v25++
			bb = 60
		case 60:
			v26 += 156
			v27--
			bb = 57
		case 61:
			v28 = 1
			d.DTWrite32(d.DTRead32(fp+88)+1436, 1)
			if int32(d.DTRead32(fp+32)) <= 0 {
				bb = 63
			} else {
				bb = 64
			}
		case 62:
			bb = 54
		case 63:
			bb = 65
		case 64:
			d.DTWrite32(fp+4, uint32(int32(d.DTRead32(fp+32))))
			d.DTMemcpy(fp+160, fp+260, uint32(4*int32(d.DTRead32(fp+32))))
			bb = 62
		case 65:
			v91 = d.DTRead32(fp + 0)
			v92 = 0
			v93 = 0
			v94 = fp + 160
			bb = 69
		case 66:
			bb = 64
		case 67:
			bb = 65
		case 68:
			v29 = 0
			v30 = 9999
			d.DTWrite32(fp+24, 0)
			v31 = fp + 160
			bb = 111
		case 69:
			if int32(d.DTRead32(v91)) == 1 && int32(d.DTRead32(v91+372)) != 99 && int32(int8(d.DTRead8(uint32(v93+a2)))) == 1 {
				bb = 72
			} else {
				bb = 73
			}
		case 70:
			if v93 < 5 {
				bb = 69
			} else {
				bb = 71
			}
		case 71:
			d.DTWrite32(fp+4, uint32(v92))
			v95 = int32(d.DTRead32(uint32(int32(d.DTRead32(fp+96)) + 4)))
			if v95 == 2 && a3 == 0 {
				bb = 74
			} else {
				bb = 75
			}
		case 72:
			d.DTWrite32(v94, uint32(v93))
			v92++
			v94 += 4
			bb = 73
		case 73:
			v91 += 716
			v93++
			bb = 70
		case 74:
			v96 = 0
			if v92 <= 0 {
				bb = 76
			} else {
				bb = 78
			}
		case 75:
			if ((v95 != 6 || a3 != 0) || int32(v28) != 1) && v92 != 0 {
				bb = 87
			} else {
				bb = 89
			}
		case 76:
			v97 = int32(d.DTRead32(fp + 68))
			bb = 77
		case 77:
			if v96 != v92 {
				bb = 85
			} else {
				bb = 86
			}
		case 78:
			v97 = int32(d.DTRead32(fp + 68))
			v98 = fp + 160
			bb = 79
		case 79:
			if int32(d.DTRead32(v98)) == int32(d.DTRead32(fp+68)) {
				bb = 82
			} else {
				bb = 83
			}
		case 80:
			if v96 < v92 {
				bb = 79
			} else {
				bb = 81
			}
		case 81:
			bb = 77
		case 82:
			bb = 81
		case 83:
			v96++
			v98 += 4
			bb = 80
		case 84:
			bb = 83
		case 85:
			v92 = 1
			d.DTWrite32(fp+160, uint32(v97))
			d.DTWrite32(fp+4, 1)
			bb = 86
		case 86:
			bb = 75
		case 87:
			v99 = 0
			v100 = 9999
			d.DTWrite32(fp+24, 0)
			if v92 > 0 {
				bb = 90
			} else {
				bb = 91
			}
		case 88:
			bb = 68
		case 89:
			d.DTWrite32(d.DTRead32(fp+88)+1544, uint32(int32(d.DTRead32(fp+40))))
			d.DTWrite32(d.DTRead32(fp+88)+1540, 2)
			d.DTWrite32(d.DTRead32(fp+88)+1548, uint32(int32(d.DTRead32(fp+36))))
			d.DTWrite32(d.DTRead32(fp+88)+1552, uint32(int32(d.DTRead32(fp+16))))
			d.DTWrite32(d.DTRead32(fp+88)+1556, 0xFFFFFFFF)
			return 0
		case 90:
			v101 = fp + 160
			bb = 92
		case 91:
			v103 = d.DTRead32(fp+0) + uint32(179*int32(d.DTRead32(fp+160+uint32(int32(d.DTRead32(fp+24)))*4)))*4
			d.DTWrite32(fp+32, uint32(int32(d.DTRead32(v103+384))))
			d.DTWrite32(fp+64, uint32(int32(d.DTRead32(v103+380))))
			v104 = 0
			v105 = int32(d.DTRead32(uint32(int32(d.DTRead32(fp+100)) + 6440)))
			d.DTWrite32(fp+8, 0)
			if v105 > 0 {
				bb = 97
			} else {
				bb = 98
			}
		case 92:
			v102 = dt123c0Abs(
				int32(d.DTRead32(d.DTRead32(fp+0)+uint32(179*int32(d.DTRead32(v101))+95)*4))-int32(d.DTRead32(fp+40)),
			) + dt123c0Abs(
				int32(d.DTRead32(d.DTRead32(fp+0)+uint32(179*int32(d.DTRead32(v101))+96)*4))-int32(d.DTRead32(fp+36)),
			)
			if v102 < v100 {
				bb = 95
			} else {
				bb = 96
			}
		case 93:
			if v99 < int32(d.DTRead32(fp+4)) {
				bb = 92
			} else {
				bb = 94
			}
		case 94:
			bb = 91
		case 95:
			v100 = v102
			d.DTWrite32(fp+24, uint32(v99))
			bb = 96
		case 96:
			v99++
			v101 += 4
			bb = 93
		case 97:
			d.DTMemcpy(fp+360, d.DTRead32(fp+120), uint32(4*v105))
			v104 = v105
			d.DTWrite32(fp+8, uint32(v105))
			bb = 98
		case 98:
			d.DTWrite32(fp+16, 9999)
			d.DTWrite32(fp+4, 0)
			d.DTWrite32(fp+0, 0)
			d.DTWrite32(fp+12, 0)
			if v104 > 0 {
				bb = 99
			} else {
				bb = 100
			}
		case 99:
			d.DTWrite32(fp+60, fp+360)
			bb = 101
		case 100:
			v111 = int32(d.DTRead32(fp + 360 + uint32(int32(d.DTRead32(fp)))*4))
			d.DTWrite32(d.DTRead32(fp+88)+1552, uint32(v111))
			d.DTWrite32(d.DTRead32(fp+88)+1540, 2)
			d.DTWrite32(d.DTRead32(fp+88)+1556, 0xFFFFFFFF)
			d.DTWrite32(d.DTRead32(fp+88)+1544, uint32(DTCremI32(v111, 20)))
			d.DTWrite32(d.DTRead32(fp+88)+1548, uint32(DTCdivI32(v111, 20)))
			return 0
		case 101:
			v106 = uint32(dt123c0Abs(int32(d.DTRead32(fp+64)) - DTCremI32(int32(d.DTRead32(d.DTRead32(fp+60))), 20)))
			v107 = DTCdivI32(int32(d.DTRead32(d.DTRead32(fp+60))), -20)
			v108 = uint32(dt123c0Abs(int32(d.DTRead32(fp+32)) + v107))
			v109 = dt123c0Abs(int32(v106) - int32(v108))
			v110 = int32(uint32(dt123c0Abs(int32(d.DTRead32(fp+36))+v107)+dt123c0Abs(int32(d.DTRead32(fp+40))-DTCremI32(int32(d.DTRead32(d.DTRead32(fp+60))), 20))) + uint32(6*(v108+v106)))
			if v110 >= int32(d.DTRead32(fp+16)) {
				bb = 104
			} else {
				bb = 106
			}
		case 102:
			if v54 {
				bb = 101
			} else {
				bb = 103
			}
		case 103:
			bb = 100
		case 104:
			if v110 == int32(d.DTRead32(fp+16)) && v109 < int32(d.DTRead32(fp+4)) {
				bb = 107
			} else {
				bb = 108
			}
		case 105:
			t1 := int32(d.DTRead32(fp+12)) + 1
			d.DTWrite32(fp+12, uint32(t1))
			v54 = t1 < int32(d.DTRead32(fp+8))
			d.DTWrite32(fp+60, d.DTRead32(fp+60)+4)
			bb = 102
		case 106:
			d.DTWrite32(fp+16, uint32(v110))
			d.DTWrite32(fp+4, uint32(v109))
			d.DTWrite32(fp+0, uint32(int32(d.DTRead32(fp+12))))
			bb = 105
		case 107:
			d.DTWrite32(fp+4, uint32(v109))
			d.DTWrite32(fp+0, uint32(int32(d.DTRead32(fp+12))))
			bb = 108
		case 108:
			bb = 105
		case 109:
			bb = 88
		case 110:
			bb = 88
		case 111:
			v32 = dt123c0Abs(
				int32(d.DTRead32(d.DTRead32(fp)+uint32(179*int32(d.DTRead32(v31))+95)*4))-int32(d.DTRead32(fp+40)),
			) + dt123c0Abs(
				int32(d.DTRead32(d.DTRead32(fp)+uint32(179*int32(d.DTRead32(v31))+96)*4))-int32(d.DTRead32(fp+36)),
			)
			if v32 < v30 {
				bb = 114
			} else {
				bb = 115
			}
		case 112:
			if v29 < int32(d.DTRead32(fp+4)) {
				bb = 111
			} else {
				bb = 113
			}
		case 113:
			v33 = d.DTRead32(fp + 44)
			v34 = 0
			d.DTWrite32(fp+8, 0)
			d.DTWrite32(fp+96, uint32(int32(d.DTRead32(fp+160+uint32(int32(d.DTRead32(fp+24)))*4))))
			d.DTWrite32(fp+64, uint32(int32(d.DTRead32(d.DTRead32(fp)+uint32(179*int32(d.DTRead32(fp+96))+95)*4))))
			v35 = int32(d.DTRead32(fp+64)) + int32(d.DTRead32(fp+80))
			d.DTWrite32(fp+32, uint32(int32(d.DTRead32(d.DTRead32(fp)+uint32(179*int32(d.DTRead32(fp+96))+96)*4))))
			v36 = int32(d.DTRead32(fp+60)) + int32(d.DTRead32(fp+32))
			v37 = int32(d.DTRead32(fp+64)) + int32(d.DTRead32(fp+80)) + int32(d.DTRead32(fp+20))
			if v36 < v36+int32(d.DTRead32(fp+48)) {
				bb = 116
			} else {
				bb = 117
			}
		case 114:
			v30 = v32
			d.DTWrite32(fp+24, uint32(v29))
			bb = 115
		case 115:
			v29++
			v31 += 4
			bb = 112
		case 116:
			v38 = uint32(20 * v36)
			d.DTWrite32(fp+68, uint32(int32(d.DTRead32(fp+48))))
			bb = 118
		case 117:
			if d.DTRead32(fp+108) < 4 || d.DTRead32(fp+108) == 5 || d.DTRead32(fp+108) == 6 ||
				d.DTRead32(fp+108) == 7 || d.DTRead32(fp+108) == 8 || d.DTRead32(fp+108) == 9 {
				bb = 134
			} else {
				bb = 136
			}
		case 118:
			if v35 < v37 {
				bb = 121
			} else {
				bb = 122
			}
		case 119:
			if int32(d.DTRead32(fp+68)) != 0 {
				bb = 118
			} else {
				bb = 120
			}
		case 120:
			bb = 117
		case 121:
			v39 = fp + 360 + uint32(v34)*4
			bb = 123
		case 122:
			v38 += 20
			d.DTWrite32(fp+68, uint32(int32(d.DTRead32(fp+68))-1))
			bb = 119
		case 123:
			if int32(d.DTRead32(v33)) != 0 {
				bb = 126
			} else {
				bb = 127
			}
		case 124:
			if v35 < v37 {
				bb = 123
			} else {
				bb = 125
			}
		case 125:
			v35 = int32(d.DTRead32(fp+64)) + int32(d.DTRead32(fp+80))
			v34 = int32(d.DTRead32(fp + 8))
			bb = 122
		case 126:
			if v38 < 400 && uint32(v35) < 20 {
				bb = 128
			} else {
				bb = 129
			}
		case 127:
			v37 = int32(d.DTRead32(fp+64)) + int32(d.DTRead32(fp+80)) + int32(d.DTRead32(fp+20))
			v33 += 4
			v35++
			bb = 124
		case 128:
			v40 = v38 + uint32(v35)
			if int32(d.DTRead32(uint32(int32(d.DTRead32(fp+100)))+4*(v38+uint32(v35)))) != -1 {
				bb = 130
			} else {
				bb = 131
			}
		case 129:
			bb = 127
		case 130:
			v41 = int32(d.DTRead32(uint32(int32(d.DTRead32(fp+100))) + 4*v40 + 3200))
			if v41 == -1 || v41 == int32(d.DTRead32(fp+116))+5 {
				bb = 132
			} else {
				bb = 133
			}
		case 131:
			bb = 129
		case 132:
			t2 := v39
			v39 = t2 + 4
			d.DTWrite32(t2, v40)
			d.DTWrite32(fp+8, uint32(int32(d.DTRead32(fp+8))+1))
			bb = 133
		case 133:
			bb = 131
		case 134:
			d.DTWrite32(fp+16, 9999)
			d.DTWrite32(fp+4, 0)
			d.DTWrite32(fp+0, 0)
			d.DTWrite32(fp+12, 0)
			if v34 > 0 {
				bb = 137
			} else {
				bb = 138
			}
		case 135:
			d.DTWrite32(fp+24, uint32(v48))
			bb = 149
		case 136:
			if d.DTRead32(fp+108) != 4 {
				bb = 147
			} else {
				bb = 148
			}
		case 137:
			d.DTWrite32(fp+52, fp+360)
			bb = 139
		case 138:
			d.DTWrite32(fp+52, uint32(int32(d.DTRead32(fp+360+uint32(int32(d.DTRead32(fp)))*4))))
			d.DTWrite32(fp+40, uint32(DTCremI32(int32(d.DTRead32(fp+52)), 20)))
			v48 = DTCdivI32(int32(d.DTRead32(fp+52)), 20)
			bb = 135
		case 139:
			v49 = uint32(dt123c0Abs(int32(d.DTRead32(fp+64)) - DTCremI32(int32(d.DTRead32(d.DTRead32(fp+52))), 20)))
			v50 = DTCdivI32(int32(d.DTRead32(d.DTRead32(fp+52))), -20)
			v51 = uint32(dt123c0Abs(v50 + int32(d.DTRead32(fp+32))))
			v52 = dt123c0Abs(int32(v49) - int32(v51))
			v53 = int32(uint32(dt123c0Abs(v50+int32(d.DTRead32(fp+36)))+dt123c0Abs(int32(d.DTRead32(fp+40))-DTCremI32(int32(d.DTRead32(d.DTRead32(fp+52))), 20))) + uint32(6*(v51+v49)))
			if v53 >= int32(d.DTRead32(fp+16)) {
				bb = 142
			} else {
				bb = 144
			}
		case 140:
			if v54 {
				bb = 139
			} else {
				bb = 141
			}
		case 141:
			bb = 138
		case 142:
			if v53 == int32(d.DTRead32(fp+16)) && v52 < int32(d.DTRead32(fp+4)) {
				bb = 145
			} else {
				bb = 146
			}
		case 143:
			t3 := int32(d.DTRead32(fp+12)) + 1
			d.DTWrite32(fp+12, uint32(t3))
			v54 = t3 < int32(d.DTRead32(fp+8))
			d.DTWrite32(fp+52, d.DTRead32(fp+52)+4)
			bb = 140
		case 144:
			d.DTWrite32(fp+16, uint32(v53))
			d.DTWrite32(fp+4, uint32(v52))
			d.DTWrite32(fp+0, uint32(int32(d.DTRead32(fp+12))))
			bb = 143
		case 145:
			d.DTWrite32(fp+4, uint32(v52))
			d.DTWrite32(fp+0, uint32(int32(d.DTRead32(fp+12))))
			bb = 146
		case 146:
			bb = 143
		case 147:
			bb = 149
		case 148:
			d.DTWrite32(fp+16, 9999)
			d.DTWrite32(fp+4, 0)
			d.DTWrite32(fp+0, 0)
			d.DTWrite32(fp+12, 0)
			if v34 > 0 {
				bb = 151
			} else {
				bb = 152
			}
		case 149:
			if int32(d.DTRead32(fp+84)) <= 0 {
				bb = 163
			} else {
				bb = 164
			}
		case 150:
			bb = 148
		case 151:
			v42 = fp + 360
			bb = 153
		case 152:
			d.DTWrite32(fp+52, uint32(int32(d.DTRead32(fp+360+uint32(int32(d.DTRead32(fp)))*4))))
			d.DTWrite32(fp+40, uint32(DTCremI32(int32(d.DTRead32(fp+52)), 20)))
			v48 = DTCdivI32(int32(d.DTRead32(fp+52)), 20)
			bb = 135
		case 153:
			v43 = DTCdivI32(int32(d.DTRead32(v42)), -20)
			v44 = dt123c0Abs(v43+int32(d.DTRead32(fp+36))) +
				dt123c0Abs(int32(d.DTRead32(fp+40))-DTCremI32(int32(d.DTRead32(v42)), 20))
			v45 = uint32(dt123c0Abs(int32(d.DTRead32(fp+64)) - DTCremI32(int32(d.DTRead32(v42)), 20)))
			v46 = uint32(dt123c0Abs(v43 + int32(d.DTRead32(fp+32))))
			v47 = dt123c0Abs(int32(v45) - int32(v46))
			if v46+v45 != 2 {
				bb = 156
			} else {
				bb = 157
			}
		case 154:
			if int32(d.DTRead32(fp+12)) < int32(d.DTRead32(fp+8)) {
				bb = 153
			} else {
				bb = 155
			}
		case 155:
			bb = 152
		case 156:
			v44 = int32(uint32(v44) + 6*(v46+v45))
			bb = 157
		case 157:
			if v44 >= int32(d.DTRead32(fp+16)) {
				bb = 158
			} else {
				bb = 160
			}
		case 158:
			if v44 == int32(d.DTRead32(fp+16)) && v47 < int32(d.DTRead32(fp+4)) {
				bb = 161
			} else {
				bb = 162
			}
		case 159:
			v42 += 4
			d.DTWrite32(fp+12, uint32(int32(d.DTRead32(fp+12))+1))
			bb = 154
		case 160:
			d.DTWrite32(fp+16, uint32(v44))
			d.DTWrite32(fp+4, uint32(v47))
			d.DTWrite32(fp+0, uint32(int32(d.DTRead32(fp+12))))
			bb = 159
		case 161:
			d.DTWrite32(fp+4, uint32(v47))
			d.DTWrite32(fp+0, uint32(int32(d.DTRead32(fp+12))))
			bb = 162
		case 162:
			bb = 159
		case 163:
			v66 = int32(d.DTRead32(fp + 40))
			v67 = int32(d.DTRead32(fp + 24))
			v69 = int32(d.DTRead32(fp + 80))
			v71 = int32(d.DTRead32(fp + 100))
			v70 = int32(d.DTRead32(fp + 60))
			bb = 165
		case 164:
			d.DTWrite32(fp+36, 9999)
			d.DTWrite32(fp+92, d.DTRead32(d.DTRead32(fp+104)+uint32(int32(d.DTRead32(fp+84))+3)*4))
			d.DTWrite32(fp+8, d.DTRead32(fp+92)+16)
			v55 = int32(d.DTRead32(fp+24)) + int32(d.DTRead32(d.DTRead32(fp+92)+4))
			d.DTWrite32(fp+72, uint32(int32(d.DTRead32(fp+40))+int32(d.DTRead32(d.DTRead32(fp+92)))))
			d.DTWrite32(fp+0, uint32(int32(d.DTRead32(fp+72))+int32(d.DTRead32(d.DTRead32(fp+92)+8))))
			v56 = v55 + int32(d.DTRead32(d.DTRead32(fp+92)+12))
			d.DTWrite32(fp+68, uint32(v56))
			d.DTWrite32(fp+16, 0)
			d.DTWrite32(fp+4, 0)
			if d.DTRead32(fp+108) != 0 {
				bb = 167
			} else {
				bb = 168
			}
		case 165:
			d.DTWrite32(fp+60, uint32(v66+v69))
			v72 = d.DTRead32(fp + 44)
			d.DTWrite32(fp+0, uint32(int32(d.DTRead32(fp+20))+v66+v69))
			v73 = v70 + v67
			if v73 < v73+int32(d.DTRead32(fp+48)) {
				bb = 231
			} else {
				bb = 232
			}
		case 166:
			bb = 164
		case 167:
			if d.DTRead32(fp+108) != 2 {
				bb = 169
			} else {
				bb = 170
			}
		case 168:
			if v55 >= v56 {
				bb = 202
			} else {
				bb = 203
			}
		case 169:
			bb = 171
		case 170:
			d.DTWrite32(fp+12, uint32(int32(d.DTRead32(fp+24))+int32(d.DTRead32(d.DTRead32(fp+92)+4))))
			if v55 >= v56 {
				bb = 173
			} else {
				bb = 174
			}
		case 171:
			v66 = DTCremI32(int32(d.DTRead32(fp+4)), 20)
			v67 = DTCdivI32(int32(d.DTRead32(fp+4)), 20)
			if d.DTRead32(fp+108) != 0 {
				bb = 225
			} else {
				bb = 227
			}
		case 172:
			bb = 170
		case 173:
			bb = 171
		case 174:
			d.DTWrite32(fp+20, uint32(20*v55))
			d.DTWrite32(fp+44, uint32(int32(d.DTRead32(fp+32))-v55))
			bb = 176
		case 175:
			bb = 174
		case 176:
			bb = 177 // 1 != 0 is always true
		case 177:
			v62 = uint32(int32(d.DTRead32(fp+40)) + int32(d.DTRead32(d.DTRead32(fp+92))))
			if int32(d.DTRead32(fp+72)) < int32(d.DTRead32(fp+0)) {
				bb = 179
			} else {
				bb = 180
			}
		case 178:
			d.DTWrite32(fp+48, uint32(int32(d.DTRead32(fp+64))-int32(d.DTRead32(fp+72))))
			bb = 186
		case 179:
			bb = 178
		case 180:
			bb = 182
		case 181:
			bb = 180
		case 182:
			t4 := int32(d.DTRead32(fp+12)) + 1
			d.DTWrite32(fp+12, uint32(t4))
			v54 = t4 < int32(d.DTRead32(fp+68))
			d.DTWrite32(fp+20, d.DTRead32(fp+20)+20)
			d.DTWrite32(fp+44, uint32(int32(d.DTRead32(fp+44))-1))
			if !v54 {
				bb = 183
			} else {
				bb = 184
			}
		case 183:
			bb = 171
		case 184:
			bb = 176
		case 185:
			bb = 184
		case 186:
			bb = 187 // 1 != 0 is always true
		case 187:
			if int32(d.DTRead32(d.DTRead32(fp+8))) == 0 || d.DTRead32(fp+20) >= 400 || v62 >= 20 ||
				(int32(d.DTRead32(fp+12)) != int32(d.DTRead32(fp+32)) && v62 != uint32(int32(d.DTRead32(fp+64)))) {
				bb = 189
			} else {
				bb = 190
			}
		case 188:
			bb = 168
		case 189:
			bb = 191
		case 190:
			v63 = uint32(dt123c0Abs(int32(d.DTRead32(fp + 48))))
			v64 = uint32(dt123c0Abs(int32(d.DTRead32(fp + 44))))
			v65 = dt123c0Abs(int32(v63) - int32(v64))
			if int32(v64+v63) >= int32(d.DTRead32(fp+36)) {
				bb = 193
			} else {
				bb = 195
			}
		case 191:
			v62++
			d.DTWrite32(fp+8, d.DTRead32(fp+8)+4)
			d.DTWrite32(fp+48, uint32(int32(d.DTRead32(fp+48))-1))
			if int32(v62) >= int32(d.DTRead32(fp)) {
				bb = 199
			} else {
				bb = 200
			}
		case 192:
			bb = 190
		case 193:
			if uint32(v64+v63) != uint32(int32(d.DTRead32(fp+36))) || v65 >= int32(d.DTRead32(fp+16)) {
				bb = 196
			} else {
				bb = 197
			}
		case 194:
			d.DTWrite32(fp+16, uint32(v65))
			d.DTWrite32(fp+4, uint32(int32(d.DTRead32(fp+20)+v62)))
			bb = 191
		case 195:
			d.DTWrite32(fp+36, uint32(int32(v64+v63)))
			bb = 194
		case 196:
			bb = 191
		case 197:
			bb = 194
		case 198:
			bb = 197
		case 199:
			bb = 182
		case 200:
			bb = 186
		case 201:
			bb = 200
		case 202:
			bb = 171
		case 203:
			v57 = int32(d.DTRead32(fp+40)) + int32(d.DTRead32(d.DTRead32(fp+92)))
			d.DTWrite32(fp+20, uint32(20*v55))
			d.DTWrite32(fp+44, uint32(int32(d.DTRead32(fp+32))-v55))
			d.DTWrite32(fp+84, uint32(int32(d.DTRead32(d.DTRead32(fp+92)+12))))
			bb = 205
		case 204:
			bb = 203
		case 205:
			if v57 >= int32(d.DTRead32(fp)) {
				bb = 208
			} else {
				bb = 209
			}
		case 206:
			if !v61 {
				bb = 205
			} else {
				bb = 207
			}
		case 207:
			bb = 171
		case 208:
			bb = 210
		case 209:
			d.DTWrite32(fp+48, uint32(int32(d.DTRead32(fp+64))-v57))
			bb = 212
		case 210:
			v61 = int32(d.DTRead32(fp+84)) == 1
			d.DTWrite32(fp+20, d.DTRead32(fp+20)+20)
			d.DTWrite32(fp+44, uint32(int32(d.DTRead32(fp+44))-1))
			d.DTWrite32(fp+84, uint32(int32(d.DTRead32(fp+84))-1))
			bb = 206
		case 211:
			bb = 209
		case 212:
			if int32(d.DTRead32(d.DTRead32(fp+8))) != 0 && d.DTRead32(fp+20) < 400 && uint32(v57) < 20 {
				bb = 215
			} else {
				bb = 216
			}
		case 213:
			if v57 < int32(d.DTRead32(fp)) {
				bb = 212
			} else {
				bb = 214
			}
		case 214:
			v57 = int32(d.DTRead32(fp+40)) + int32(d.DTRead32(d.DTRead32(fp+92)))
			bb = 210
		case 215:
			v58 = uint32(dt123c0Abs(int32(d.DTRead32(fp + 48))))
			v59 = uint32(dt123c0Abs(int32(d.DTRead32(fp + 44))))
			v60 = dt123c0Abs(int32(v58) - int32(v59))
			if int32(v59+v58) < int32(d.DTRead32(fp+36)) {
				bb = 217
			} else {
				bb = 218
			}
		case 216:
			bb = 220
		case 217:
			d.DTWrite32(fp+36, uint32(int32(v59+v58)))
			bb = 219
		case 218:
			if uint32(v59+v58) == uint32(int32(d.DTRead32(fp+36))) && v60 < int32(d.DTRead32(fp+16)) {
				bb = 222
			} else {
				bb = 223
			}
		case 219:
			d.DTWrite32(fp+16, uint32(v60))
			d.DTWrite32(fp+4, uint32(int32(d.DTRead32(fp+20)+uint32(v57))))
			bb = 220
		case 220:
			v57++
			d.DTWrite32(fp+8, d.DTRead32(fp+8)+4)
			d.DTWrite32(fp+48, uint32(int32(d.DTRead32(fp+48))-1))
			bb = 213
		case 221:
			bb = 218
		case 222:
			bb = 219
		case 223:
			bb = 216
		case 224:
			bb = 223
		case 225:
			if d.DTRead32(fp+108) == 2 {
				bb = 228
			} else {
				bb = 230
			}
		case 226:
			v69 = int32(d.DTRead32(v68))
			v70 = int32(d.DTRead32(v68 + 4))
			v71 = int32(d.DTRead32(fp + 100))
			d.DTWrite32(fp+20, uint32(int32(d.DTRead32(v68+8))))
			d.DTWrite32(fp+48, uint32(int32(d.DTRead32(v68+12))))
			d.DTWrite32(fp+44, v68+16)
			bb = 165
		case 227:
			v68 = d.DTRead32(d.DTRead32(fp+104) + uint32(int32(d.DTRead32(fp+76))+3)*4)
			d.DTWrite32(fp+92, v68)
			bb = 226
		case 228:
			v68 = d.DTRead32(d.DTRead32(fp+104) + uint32(int32(d.DTRead32(fp+76))+18)*4)
			d.DTWrite32(fp+92, v68)
			bb = 229
		case 229:
			bb = 226
		case 230:
			v68 = d.DTRead32(fp + 92)
			bb = 229
		case 231:
			v74 = uint32(20 * v73)
			d.DTWrite32(fp+76, uint32(int32(d.DTRead32(fp+48))))
			bb = 233
		case 232:
			v77 = int32(d.DTRead32(fp + 60))
			v78 = int32(d.DTRead32(fp+80)) & 15
			v79 = int32(d.DTRead32(fp+60) + uint32(int32(d.DTRead32(fp+20))))
			d.DTWrite32(fp+84, uint32(16*v78))
			d.DTWrite32(fp+8, d.DTRead32(fp+44))
			d.DTWrite32(fp+80, uint32(v78))
			d.DTWrite32(uint32(v71+7400), 0)
			if v73 < v73+int32(d.DTRead32(fp+48)) {
				bb = 246
			} else {
				bb = 247
			}
		case 233:
			i = d.DTRead32(fp + 60)
			bb = 236
		case 234:
			if int32(d.DTRead32(fp+76)) != 0 {
				bb = 233
			} else {
				bb = 235
			}
		case 235:
			bb = 232
		case 236:
			if int32(i) < int32(d.DTRead32(fp)) {
				bb = 237
			} else {
				bb = 239
			}
		case 237:
			if int32(d.DTRead32(v72)) != 0 {
				bb = 240
			} else {
				bb = 241
			}
		case 238:
			i++
			bb = 236
		case 239:
			v74 += 20
			d.DTWrite32(fp+76, uint32(int32(d.DTRead32(fp+76))-1))
			bb = 234
		case 240:
			if v74 < 400 && i < 20 {
				bb = 242
			} else {
				bb = 243
			}
		case 241:
			v72 += 4
			bb = 238
		case 242:
			v76 = int32(d.DTRead32(uint32(v71) + 4*(v74+i) + 3200))
			if v76 != -1 && v76 == int32(d.DTRead32(fp+96)) {
				bb = 244
			} else {
				bb = 245
			}
		case 243:
			bb = 241
		case 244:
			d.DTWrite32(fp+80, uint32(int32(d.DTRead32(v72))))
			bb = 245
		case 245:
			bb = 243
		case 246:
			v80 = uint32(20 * v73)
			d.DTWrite32(fp+76, uint32(int32(d.DTRead32(fp+48))))
			bb = 248
		case 247:
			if v78 != 15 {
				bb = 287
			} else {
				bb = 288
			}
		case 248:
			bb = 249 // 1 != 0 is always true
		case 249:
			if v77 >= v79 {
				bb = 251
			} else {
				bb = 252
			}
		case 250:
			bb = 247
		case 251:
			bb = 253
		case 252:
			bb = 255
		case 253:
			v80 += 20
			t5 := int32(d.DTRead32(fp+76)) - 1
			d.DTWrite32(fp+76, uint32(t5))
			if t5 != 0 {
				bb = 285
			} else {
				bb = 284
			}
		case 254:
			bb = 252
		case 255:
			if (int32(d.DTRead32(fp+84)) & int32(d.DTRead32(d.DTRead32(fp+8)))) == 0 {
				bb = 258
			} else {
				bb = 259
			}
		case 256:
			if v77 < int32(d.DTRead32(fp+60)+uint32(int32(d.DTRead32(fp+20)))) {
				bb = 255
			} else {
				bb = 257
			}
		case 257:
			v77 = int32(d.DTRead32(fp + 60))
			bb = 253
		case 258:
			bb = 260
		case 259:
			if v80 >= 400 {
				bb = 262
			} else {
				bb = 263
			}
		case 260:
			v79 = int32(d.DTRead32(fp+60) + uint32(int32(d.DTRead32(fp+20))))
			v77++
			d.DTWrite32(fp+8, d.DTRead32(fp+8)+4)
			bb = 256
		case 261:
			bb = 259
		case 262:
			bb = 260
		case 263:
			if uint32(v77) >= 20 {
				bb = 265
			} else {
				bb = 266
			}
		case 264:
			bb = 263
		case 265:
			bb = 260
		case 266:
			v81 = v80 + uint32(v77)
			if v80+uint32(v77) == uint32(int32(d.DTRead32(fp+52))) {
				bb = 268
			} else {
				bb = 269
			}
		case 267:
			bb = 266
		case 268:
			bb = 260
		case 269:
			v82 = int32(d.DTRead32(uint32(v71) + 4*v81 + 3200))
			v83 = 0
			if int32(d.DTRead32(fp+124)) != 0 {
				bb = 271
			} else {
				bb = 273
			}
		case 270:
			bb = 269
		case 271:
			if int32(d.DTRead32(fp+124)) == 1 {
				bb = 274
			} else {
				bb = 275
			}
		case 272:
			d.DTWrite32(uint32(v71+7400), uint32(int32(d.DTRead32(uint32(v71+7400)))+1))
			if int32(v83) == 1 {
				bb = 282
			} else {
				bb = 283
			}
		case 273:
			d.DTWrite32(uint32(v71+4*int32(d.DTRead32(uint32(v71+7400)))+6800), uint32(int32(v81)))
			if v82 != -1 && v82 == int32(d.DTRead32(fp+96)) {
				bb = 280
			} else {
				bb = 281
			}
		case 274:
			d.DTWrite32(uint32(v71+4*int32(d.DTRead32(uint32(v71+7400)))+6800), uint32(int32(v81+400)))
			if v82 != -1 && v82 < 5 {
				bb = 276
			} else {
				bb = 277
			}
		case 275:
			bb = 272
		case 276:
			bb = 278
		case 277:
			bb = 275
		case 278:
			v83 = 1
			bb = 281
		case 279:
			bb = 277
		case 280:
			d.DTWrite32(uint32(v71+4*int32(d.DTRead32(uint32(v71+7400)))+6800), uint32(int32(v81+400)))
			bb = 278
		case 281:
			bb = 272
		case 282:
			d.DTInvoke(0x100096c0, DTContext{
				This: d.DTRead32(fp + 104),
				A2:   int32(d.DTRead32(fp + 116)),
				A3:   v82,
				A4:   int32(fp + 128),
				A5:   int32(fp + 148),
			})
			bb = 283
		case 283:
			bb = 260
		case 284:
			v78 = int32(d.DTRead32(fp + 80))
			bb = 250
		case 285:
			bb = 248
		case 286:
			bb = 285
		case 287:
			switch v78 {
			case 1:
				bb = 290
			case 2:
				bb = 291
			case 4:
				bb = 292
			case 8:
				bb = 293
			default:
				bb = 294
			}
		case 288:
			v84 = int32(d.DTRead32(uint32(v71) + 4*uint32(int32(d.DTRead32(fp+52))) + 1600))
			if v84 == -1 {
				bb = 302
			} else {
				bb = 303
			}
		case 289:
			bb = 300
		case 290:
			v84 = 0
			bb = 289
		case 291:
			v84 = 1
			bb = 289
		case 292:
			v84 = 2
			bb = 289
		case 293:
			v84 = 3
			bb = 289
		case 294:
			v84 = int32(d.DTRead32(fp + 120))
			bb = 289
		case 295:
			bb = 291
		case 296:
			bb = 292
		case 297:
			bb = 293
		case 298:
			bb = 294
		case 299:
			bb = 289
		case 300:
			v89 = int32(d.DTRead32(uint32(v71) + 4*uint32(int32(d.DTRead32(fp+52))) + 1600))
			if v89 == -1 {
				bb = 329
			} else {
				bb = 330
			}
		case 301:
			bb = 288
		case 302:
			v84 = int32(d.DTRead32(fp + 112))
			bb = 303
		case 303:
			v85 = int32(d.DTRead32(fp+32)) - int32(d.DTRead32(fp+24))
			v86 = int32(d.DTRead32(fp+64)) - int32(d.DTRead32(fp+40))
			v87 = dt123c0Abs(int32(d.DTRead32(fp+32)) - int32(d.DTRead32(fp+24)))
			v88 = dt123c0Abs(int32(d.DTRead32(fp+64)) - int32(d.DTRead32(fp+40)))
			if v88 != v87 {
				bb = 304
			} else {
				bb = 305
			}
		case 304:
			if v88 < v87 {
				bb = 306
			} else {
				bb = 307
			}
		case 305:
			if v84 != 0 {
				bb = 311
			} else {
				bb = 313
			}
		case 306:
			if v85 >= 0 {
				v84 = 2
			} else {
				v84 = 0
			}
			bb = 300
		case 307:
			bb = 309
		case 308:
			bb = 307
		case 309:
			if v86 >= 0 {
				v84 = 1
			} else {
				v84 = 3
			}
			bb = 300
		case 310:
			bb = 305
		case 311:
			if v84 == 1 {
				bb = 314
			} else {
				bb = 316
			}
		case 312:
			bb = 300
		case 313:
			if v85 > 0 {
				bb = 327
			} else {
				bb = 328
			}
		case 314:
			if v86 < 0 {
				bb = 317
			} else {
				bb = 318
			}
		case 315:
			bb = 312
		case 316:
			if v84 == 2 {
				bb = 319
			} else {
				bb = 320
			}
		case 317:
			if v85 >= 0 {
				v84 = 2
			} else {
				v84 = 0
			}
			bb = 318
		case 318:
			bb = 315
		case 319:
			if v85 >= 0 {
				bb = 321
			} else {
				bb = 322
			}
		case 320:
			if v84 == 3 && v86 > 0 {
				bb = 325
			} else {
				bb = 326
			}
		case 321:
			bb = 300
		case 322:
			bb = 309
		case 323:
			bb = 322
		case 324:
			bb = 320
		case 325:
			if v85 >= 0 {
				v84 = 2
			} else {
				v84 = 0
			}
			bb = 326
		case 326:
			bb = 315
		case 327:
			if v86 >= 0 {
				v84 = 1
			} else {
				v84 = 3
			}
			bb = 328
		case 328:
			bb = 312
		case 329:
			v89 = int32(d.DTRead32(fp + 112))
			bb = 330
		case 330:
			if v84 == v89 {
				bb = 331
			} else {
				bb = 332
			}
		case 331:
			v84 = -1
			bb = 332
		case 332:
			d.DTWrite32(d.DTRead32(fp+88)+1544, uint32(int32(d.DTRead32(fp+40))))
			d.DTWrite32(d.DTRead32(fp+88)+1548, uint32(int32(d.DTRead32(fp+24))))
			d.DTWrite32(d.DTRead32(fp+88)+1540, 2)
			d.DTWrite32(d.DTRead32(fp+88)+1552, uint32(int32(d.DTRead32(fp+52))))
			d.DTWrite32(d.DTRead32(fp+88)+1556, uint32(v84))
			return 0
		case 333:
			return 0
		default:
			panic("dt123c0: unreachable basic block")
		}
	}
}

// DT123C0_F10015E00 ports sub_10015E00 (805 bytes): it sorts the visible
// characters by distance and picks the cursor target among them.
func (d *DTRuntime) DT123C0_F10015E00(this uint32) int32 {
	fp := d.DTEnter(1856)
	defer d.DTLeave(1856)
	v1 := uint32(int32(d.DTRead32(d.DTRead32(this))))
	v2 := int32(0)
	v3 := fp + 152
	v4 := uint32(int32(d.DTRead32(v1 + 28)))
	v5 := uint32(int32(d.DTRead32(v1 + 12)))
	d.DTWrite32(fp, uint32(int32(d.DTRead32(v1+20))))
	v6 := int32(d.DTRead32(v4 + 1388))
	d.DTWrite32(fp+44, v5)
	d.DTWrite32(fp+16, v4)
	v7 := int32(d.DTRead32(v5 + uint32(39*v6+932)*4))
	d.DTWrite32(fp+40, uint32(v7))
	d.DTWrite32(fp+20, uint32(int32(d.DTRead32(v5+uint32(39*v6+931)*4))))
	v8 := int32(0)
	v9 := v5
	for {
		if int32(d.DTRead32(v9)) == 1 && int32(d.DTRead32(v9+372)) != 99 {
			d.DTWrite32(v3, uint32(v8))
			v2++
			v3 += 4
		}
		v9 += 716
		v8++
		if v8 >= 5 {
			break
		}
	}
	v10 := int32(0)
	d.DTWrite32(fp+28, uint32(v2))
	if v2 > 0 {
		for {
			// The distance is computed in 64 bits because the decompiled code
			// keeps the sign-extended difference and folds its high half in.
			v11 := int64(int32(d.DTRead32(v5+uint32(179*int32(d.DTRead32(fp+152+uint32(v10)*4))+96)*4)) - v7)
			high := int64(uint32(uint64(v11) >> 32))
			value := int64(dt123c0Abs(int32(d.DTRead32(v5+uint32(179*int32(d.DTRead32(fp+152+uint32(v10)*4))+95)*4)))-int32(d.DTRead32(fp+20))) + (high ^ v11) - high
			d.DTWrite32(fp+52+uint32(v10)*4, uint32(int32(value)))
			v10++
			if v10 >= v2 {
				break
			}
		}
		v4 = d.DTRead32(fp + 16)
	}
	i := v2 - 1
	for i > 0 {
		j := int32(0)
		for j < i {
			v14 := int32(d.DTRead32(fp + 52 + uint32(j+1)*4))
			v15 := int32(d.DTRead32(fp + 52 + uint32(j)*4))
			if v14 < v15 {
				v16 := int32(d.DTRead32(fp + 152 + uint32(j)*4))
				d.DTWrite32(fp+152+uint32(j)*4, d.DTRead32(fp+152+uint32(j+1)*4))
				d.DTWrite32(fp+52+uint32(j)*4, uint32(v14))
				d.DTWrite32(fp+152+uint32(j+1)*4, uint32(v16))
				d.DTWrite32(fp+52+uint32(j+1)*4, uint32(v15))
			}
			j++
		}
		v4 = d.DTRead32(fp + 16)
		i--
	}
	if int32(d.DTRead32(fp+52)) < 8 {
		d.DTWrite32(fp+36, 0)
		v18 := int32(d.DTRead32(uint32(int32(d.DTRead32(fp)) + 6440)))
		if v18 > 0 {
			d.DTWrite32(fp+36, uint32(int32(d.DTRead32(uint32(int32(d.DTRead32(fp))+6440)))))
			d.DTMemcpy(fp+252, uint32(int32(d.DTRead32(fp)))+4840, uint32(4*v18))
		}
		v19 := int32(0)
		d.DTWrite32(fp, 0xFFFFFFFF)
		d.DTWrite32(fp+12, 0)
		d.DTWrite32(fp+4, 0)
		if int32(d.DTRead32(fp+36)) > 0 {
			d.DTWrite32(fp+24, fp+252)
			for {
				v20 := DTCremI32(int32(d.DTRead32(d.DTRead32(fp+24))), 20)
				d.DTWrite32(fp+48, uint32(DTCdivI32(int32(d.DTRead32(d.DTRead32(fp+24))), 20)))
				v21 := uint32(dt123c0Abs(v7 - int32(d.DTRead32(fp+48))))
				v22 := int32(0)
				d.DTWrite32(fp+8, 0)
				v23 := uint32(dt123c0Abs(int32(d.DTRead32(fp+20))-v20)) + v21
				v24 := int32(0)
				d.DTWrite32(fp+32, 0)
				if int32(d.DTRead32(fp+28)) > 0 {
					for {
						if v22 == 0 || int32(d.DTRead32(fp+52+uint32(v22)*4)) < 12 {
							v25 := uint32(dt123c0Abs(int32(d.DTRead32(d.DTRead32(fp+44)+uint32(179*int32(d.DTRead32(fp+152+uint32(v22)*4))+95)*4)) - v20))
							v26 := uint32(dt123c0Abs(int32(d.DTRead32(d.DTRead32(fp+44)+uint32(179*int32(d.DTRead32(fp+152+uint32(v22)*4))+96)*4)) - int32(d.DTRead32(fp+48))))
							d.DTWrite32(fp+32, uint32(int32(d.DTRead32(fp+32))+int32(v26+v25)))
							d.DTWrite32(fp+8, uint32(int32(d.DTRead32(fp+8))+dt123c0Abs(int32(v25)-int32(v26))))
						}
						v22++
						if v22 >= int32(d.DTRead32(fp+28)) {
							break
						}
					}
					v24 = int32(d.DTRead32(fp + 32))
					v19 = int32(d.DTRead32(fp + 4))
				}
				v27 := int32(v23 + uint32(6*v24))
				if int32(d.DTRead32(fp)) < v27 {
					d.DTWrite32(fp, uint32(v27))
					d.DTWrite32(fp+12, uint32(v19))
				}
				t1 := v19 + 1
				v19 = t1
				d.DTWrite32(fp+4, uint32(t1))
				d.DTWrite32(fp+24, d.DTRead32(fp+24)+4)
				if v19 >= int32(d.DTRead32(fp+36)) {
					break
				}
				v7 = int32(d.DTRead32(fp + 40))
			}
			v4 = d.DTRead32(fp + 16)
		}
		d.DTWrite32(v4+1540, 2)
		v28 := int32(d.DTRead32(fp + 252 + uint32(int32(d.DTRead32(fp+12)))*4))
		d.DTWrite32(d.DTRead32(fp+16)+1552, uint32(v28))
		d.DTWrite32(d.DTRead32(fp+16)+1556, 0xFFFFFFFF)
		d.DTWrite32(d.DTRead32(fp+16)+1544, uint32(DTCremI32(v28, 20)))
		d.DTWrite32(d.DTRead32(fp+16)+1548, uint32(DTCdivI32(v28, 20)))
		return 0
	}
	d.DTWrite32(v4+1544, uint32(int32(d.DTRead32(fp+20))))
	d.DTWrite32(v4+1548, uint32(v7))
	d.DTWrite32(v4+1540, 2)
	d.DTWrite32(v4+1552, uint32(int32(d.DTRead32(fp+20))+20*v7))
	d.DTWrite32(v4+1556, 0xFFFFFFFF)
	return 0
}
