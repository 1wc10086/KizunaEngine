// DT00 native functions 0x10007240..0x10009E90, ported from siglus_rs
// (MPL-2.0) crates/reallive/src/dt00/code/f07240.rs.
//
// The DLL is plain integer C++ over one flat image, so every function here
// keeps the exact width and sign of the original values and goes through the
// DTRuntime memory helpers. The decompiled bodies are state machines (the
// Rust port keeps the original basic blocks in a `bb` switch); the Go port
// keeps that shape where the control flow is tangled and structures it into
// plain if/switch where the blocks form a simple dispatch.
//
// Helpers that live in another dt00 code file are reached through the
// DTNativeMethods registry via DTInvoke; helpers in this file are called
// directly. Every function registers its DLL entry address in init().
package vm

// dt07240Call invokes a helper ported in another dt00 code file through the
// registry. DTContext carries `this` plus the integer arguments a2..a9; this
// range never passes more than a6, but the helper fills every slot so a
// variadic argument is never silently dropped.
func dt07240Call(d *DTRuntime, address, this uint32, args ...int32) {
	var c DTContext
	c.This = this
	if len(args) > 0 {
		c.A2 = args[0]
	}
	if len(args) > 1 {
		c.A3 = args[1]
	}
	if len(args) > 2 {
		c.A4 = args[2]
	}
	if len(args) > 3 {
		c.A5 = args[3]
	}
	if len(args) > 4 {
		c.A6 = args[4]
	}
	if len(args) > 5 {
		c.A7 = args[5]
	}
	if len(args) > 6 {
		c.A8 = args[6]
	}
	if len(args) > 7 {
		c.A9 = args[7]
	}
	d.DTInvoke(address, c)
}

// dt07240ItemType is the body shared by sub_10007240..sub_10007420: it looks
// up the a2-th hold slot of the object and sets a3/a4 when the two item ids
// stored there have the type id want. Each of those functions is the same
// code with a different constant.
func dt07240ItemType(d *DTRuntime, this uint32, a2 int32, a3, a4 uint32, want int32) int32 {
	v4 := int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 16)))
	d.DTWrite8(a3, 0)
	v5 := v4 + 32*a2
	if v6 := int32(d.DTRead32(uint32(v5 + 7624))); v6 != -1 && int32(d.DTRead32(uint32(v4+4*v6+1600))) == want {
		d.DTWrite8(a3, 1)
	}
	d.DTWrite8(a4, 0)
	if v7 := int32(d.DTRead32(uint32(v5 + 7628))); v7 != -1 && int32(d.DTRead32(uint32(v4+4*v7+1600))) == want {
		d.DTWrite8(a4, 1)
	}
	return 0
}

// DT07240_F10007240 ports sub_10007240: item type 1718.
func (d *DTRuntime) DT07240_F10007240(this uint32, a2 int32, a3, a4 uint32) int32 {
	return dt07240ItemType(d, this, a2, a3, a4, 1718)
}

// DT07240_F100072a0 ports sub_100072A0: item type 1719.
func (d *DTRuntime) DT07240_F100072a0(this uint32, a2 int32, a3, a4 uint32) int32 {
	return dt07240ItemType(d, this, a2, a3, a4, 1719)
}

// DT07240_F10007300 ports sub_10007300: item type 1720.
func (d *DTRuntime) DT07240_F10007300(this uint32, a2 int32, a3, a4 uint32) int32 {
	return dt07240ItemType(d, this, a2, a3, a4, 1720)
}

// DT07240_F10007360 ports sub_10007360: item type 1721.
func (d *DTRuntime) DT07240_F10007360(this uint32, a2 int32, a3, a4 uint32) int32 {
	return dt07240ItemType(d, this, a2, a3, a4, 1721)
}

// DT07240_F100073c0 ports sub_100073C0: item type 1722.
func (d *DTRuntime) DT07240_F100073c0(this uint32, a2 int32, a3, a4 uint32) int32 {
	return dt07240ItemType(d, this, a2, a3, a4, 1722)
}

// DT07240_F10007420 ports sub_10007420: item type 1723.
func (d *DTRuntime) DT07240_F10007420(this uint32, a2 int32, a3, a4 uint32) int32 {
	return dt07240ItemType(d, this, a2, a3, a4, 1723)
}

// DT07240_F10007480 ports sub_10007480: plays the sounds attached to the two
// selected hold slots when a3/a4 say they were selected.
func (d *DTRuntime) DT07240_F10007480(this uint32, a2 int32, a3, a4 int8) int32 {
	v5 := int32(d.DTRead32(d.DTRead32(d.DTRead32(this)) + 16))
	if a3 == 1 {
		slot := uint32(32*a2 + v5 + 7624)
		if int32(d.DTRead32(slot)) != -1 {
			dt07240Call(d, 0x10004aa0, d.DTRead32(this+8), int32(d.DTRead32(slot)), 0, 0, 0)
		}
	}
	if a4 == 1 {
		v6 := int32(d.DTRead32(uint32(32*a2 + v5 + 7628)))
		if v6 != -1 {
			dt07240Call(d, 0x10004aa0, d.DTRead32(this+8), v6, 0, 0, 0)
		}
	}
	return 0
}

// DT07240_F100074e0 ports sub_100074E0: resets one of two counters of the
// a2-th character (the two arrays at +272 and +312 are selected by a3 > 3).
func (d *DTRuntime) DT07240_F100074e0(this uint32, a2, a3, a4 int32) int32 {
	v4 := int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this)))+12))) + 716*a2
	if a3 > 3 {
		d.DTWrite32(uint32(v4+4*a4+312), 3)
	} else {
		d.DTWrite32(uint32(v4+4*a4+272), 3)
	}
	return 0
}

// DT07240_F10007530 ports sub_10007530: marks one status counter of the
// a2-th character as present. The original is a jump table over a3; the
// groups below are the jump-table entries that land on the same store.
func (d *DTRuntime) DT07240_F10007530(this uint32, a2, a3 int32) int32 {
	v3 := uint32(int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this)))+12))) + 716*a2)
	switch a3 {
	case 1, 5, 7, 10:
		d.DTWrite32(v3+272, 3)
	case 2, 36, 42, 52:
		d.DTWrite32(v3+280, 3)
	case 3, 11, 23, 38:
		d.DTWrite32(v3+296, 3)
	case 4, 12, 60, 63:
		d.DTWrite32(v3+304, 3)
	case 6, 9, 13, 57:
		d.DTWrite32(v3+308, 3)
	case 8, 33, 48, 50:
		d.DTWrite32(v3+300, 3)
	case 14, 17, 25, 47, 53, 69:
		d.DTWrite32(v3+316, 3)
	case 15, 16, 19, 46, 49, 67:
		d.DTWrite32(v3+312, 3)
	case 18, 21, 31, 32, 64, 65, 66, 72, 74:
		d.DTWrite32(v3+328, 3)
	case 20, 29, 30, 34, 68, 70:
		d.DTWrite32(v3+324, 3)
	case 22, 24, 26, 27, 28, 45, 71, 73:
		d.DTWrite32(v3+320, 3)
	case 35, 37, 39, 54:
		d.DTWrite32(v3+292, 3)
	case 40, 41, 56, 62:
		d.DTWrite32(v3+284, 3)
	case 43, 51, 55, 58, 61:
		d.DTWrite32(v3+276, 3)
	case 44, 59:
		d.DTWrite32(v3+288, 3)
	default:
		// Not a status id: it is a character index, and characters past
		// the first four use the second array.
		if a2 > 3 {
			d.DTWrite32(v3+uint32(a2+78)*4, 3)
		} else {
			d.DTWrite32(v3+uint32(a2+68)*4, 3)
		}
	}
	return 0
}

// DT07240_F100077a0 ports sub_100077A0: fills the attack grid for one
// character from its hit-area flags.
func (d *DTRuntime) DT07240_F100077a0(this uint32, a2, a3 int32) int32 {
	fp := d.DTEnter(64)
	defer d.DTLeave(64)
	return d.dt07240F100077a0Body(fp, this, a2, a3)
}

func (d *DTRuntime) dt07240F100077a0Body(fp uint32, this uint32, a2, a3 int32) int32 {
	v4 := int32(d.DTRead32(d.DTRead32(this)))
	v5 := int32(d.DTRead32(uint32(v4 + 12)))
	d.DTWrite32(fp+4, d.DTRead32(uint32(v4+20)))
	var v6, v7, v8, v10, v11 int32
	if a2 != 0 {
		if a2 == 1 {
			v6 = 1
			v7 = a3
			v8 = int32(d.DTRead32(uint32(v5 + 156*a3 + 3732)))
			v10 = int32(d.DTRead32(uint32(v5 + 156*a3 + 3728)))
			v11 = int32(d.DTRead32(uint32(v5 + 156*a3 + 3724)))
			a2 = v11 + 20*v10
		} else {
			v6 = a3
			v7 = a3
			v11 = a3
			v10 = a3
			v8 = a3
		}
	} else {
		v6 = 0
		v7 = a3
		v8 = int32(d.DTRead32(uint32(v5 + 716*a3 + 388)))
		v9 := v5 + 716*a3
		v10 = int32(d.DTRead32(uint32(v9 + 384)))
		v11 = int32(d.DTRead32(uint32(v9 + 380)))
		a2 = v11 + 20*v10
	}
	dt07240Call(d, 0x100064e0, this, int32(fp+36), int32(fp+24), v6, v7, 0)
	d.DTWrite32(fp+20, d.DTRead32(fp+52))
	dt07240Call(d, 0x10006940, this, int32(fp+8),
		int32(d.DTRead32(fp+36+4)), int32(d.DTRead32(fp+36+8)), int32(d.DTRead32(fp+36+12)), int32(d.DTRead32(fp+52)))
	v12 := int32(d.DTRead32(d.DTRead32(fp + 8)))
	v13 := int32(d.DTRead32(d.DTRead32(fp+8) + 4))
	d.DTWrite32(fp+12, d.DTRead32(d.DTRead32(fp+8)+8))
	v14 := int32(d.DTRead32(d.DTRead32(fp+8) + 12))
	switch v8 {
	case 0:
		a3 = 16
	case 1:
		a3 = 32
	case 2:
		a3 = 64
	case 3:
		a3 = 128
	}
	v15 := int32(d.DTRead32(fp + 4))
	d.DTWrite32(fp, d.DTRead32(fp+8)+16)
	v16 := v13 + v10
	d.DTWrite32(fp+16, uint32(v12+v11))
	v17 := int32(d.DTRead32(fp+12)) + v12 + v11
	d.DTWrite32(uint32(v15+7400), 0)
	v18 := v13 + v10 + v14
	if v13+v10 < v18 {
		v19 := uint32(20 * v16)
		d.DTWrite32(fp+4, uint32(v18-v16))
		for {
			i := d.DTRead32(fp + 16)
			for int32(i) < v17 {
				if int32(d.DTRead32(d.DTRead32(fp))) != 0 {
					if v19 < 400 && i < 20 {
						v21 := i + v19
						if v21 != uint32(a2) {
							d.DTWrite32(uint32(v15+4*int32(d.DTRead32(uint32(v15+7400)))+6800), v21)
							if int32(d.DTRead32(fp+20)) == 1 && (a3&int32(d.DTRead32(d.DTRead32(fp)))) != 0 {
								d.DTWrite32(uint32(v15+4*int32(d.DTRead32(uint32(v15+7400)))+6800), v21+400)
							}
							d.DTWrite32(uint32(v15+7400), d.DTRead32(uint32(v15+7400))+1)
						}
					}
				}
				i++
				d.DTWrite32(fp, d.DTRead32(fp)+4)
			}
			v19 += 20
			d.DTWrite32(fp+4, d.DTRead32(fp+4)-1)
			if int32(d.DTRead32(fp+4)) == 0 {
				break
			}
		}
	}
	return 0
}

// DT07240_F100079b0 ports sub_100079B0: reads the attack/defense record of
// the a3-th character into a5. a2 selects the character or the enemy side,
// a4 the normal or the alternate record.
func (d *DTRuntime) DT07240_F100079b0(this uint32, a2, a3, a4 int32, a5 uint32) int32 {
	v5 := int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 12)))
	if a2 == 0 {
		v6 := uint32(v5 + 716*a3)
		d.DTWrite32(a5, 0)
		if a4 == 0 {
			d.DTWrite32(a5+4, d.DTRead32(v6+332))
		} else if a4 == 1 {
			d.DTWrite32(a5+4, d.DTRead32(v6+336))
		}
		d.DTWrite32(a5+8, d.DTRead32(v6+340))
		d.DTWrite32(a5+12, d.DTRead32(v6+344))
		d.DTWrite32(a5+16, d.DTRead32(v6+348))
		d.DTWrite32(a5+20, d.DTRead32(v6+352))
		return 0
	}
	if a2 == 1 {
		v9 := uint32(v5 + 156*a3 + 3600)
		d.DTWrite32(a5, 1)
		if a4 == 0 {
			d.DTWrite32(a5+4, d.DTRead32(uint32(v5+156*a3+3676)))
		} else if a4 == 1 {
			d.DTWrite32(a5+4, d.DTRead32(uint32(v5+156*a3+3680)))
		}
		d.DTWrite32(a5+8, d.DTRead32(v9+84))
		d.DTWrite32(a5+12, d.DTRead32(v9+88))
		d.DTWrite32(a5+16, d.DTRead32(v9+92))
		d.DTWrite32(a5+20, d.DTRead32(v9+96))
		return 0
	}
	return 0
}

// DT07240_F10007a80 ports sub_10007A80: reads the record of the a3-th
// character (a2 selects character/enemy) into a4.
func (d *DTRuntime) DT07240_F10007a80(this uint32, a2, a3 int32, a4 uint32) int32 {
	v4 := int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 12)))
	if a2 != 0 {
		if a2 == 1 {
			d.DTWrite32(a4, 1)
			d.DTWrite32(a4+4, d.DTRead32(uint32(v4+156*a3+3676)))
			d.DTWrite32(a4+8, d.DTRead32(uint32(v4+156*a3+3684)))
			d.DTWrite32(a4+12, d.DTRead32(uint32(v4+156*a3+3688)))
			d.DTWrite32(a4+16, d.DTRead32(uint32(v4+156*a3+3692)))
			d.DTWrite32(a4+20, d.DTRead32(uint32(v4+156*a3+3696)))
		}
		return 0
	}
	v5 := uint32(v4 + 716*a3)
	d.DTWrite32(a4, 0)
	d.DTWrite32(a4+4, d.DTRead32(v5+132))
	d.DTWrite32(a4+8, d.DTRead32(v5+340))
	d.DTWrite32(a4+12, d.DTRead32(v5+344))
	d.DTWrite32(a4+16, d.DTRead32(v5+348))
	d.DTWrite32(a4+20, d.DTRead32(v5+352))
	return 0
}

// DT07240_F10007b30 ports sub_10007B30: combines the attacker's record a1
// with the defender's record a2 into the damage/accuracy record a3.
func (d *DTRuntime) DT07240_F10007b30(a1, a2 int32, a3 uint32) int32 {
	v3 := uint32(a1)
	v4 := int32(d.DTRead32(uint32(a1 + 20)))
	if v4 < int32(d.DTRead32(uint32(a2+20))) {
		v4 = int32(d.DTRead32(uint32(a2 + 20)))
	}
	var v5 int32
	if v4 >= 30 {
		if v4 >= 60 {
			if v4 >= 100 {
				if v4 >= 150 {
					v5 = 50
				} else {
					v5 = 40
				}
			} else {
				v5 = 30
			}
		} else {
			v5 = 20
		}
	} else {
		v5 = 10
	}
	// a1 now becomes the base damage: a plain attack uses the whole
	// level-derived value, a normal attack 40% of it.
	if int32(d.DTRead32(uint32(a1))) != 0 {
		if int32(d.DTRead32(uint32(a1))) == 1 {
			a1 = DTCdivI32(40*v5, 100)
		}
	} else {
		a1 = v5
	}
	v6 := DTCdivI32(10*int32(d.DTRead32(v3+4)), 100)
	d.DTWrite32(a3, uint32(v6))
	if v6 < 2 {
		d.DTWrite32(a3, 2)
	}
	v7 := DTCdivI32(10*int32(d.DTRead32(v3+12)), 100)
	d.DTWrite32(a3+4, uint32(v7))
	if v7 < 2 {
		d.DTWrite32(a3+4, 2)
	}
	// v8 is the hit chance scaled by 0x51EB851F/2^37, i.e. the C compiler's
	// strength-reduced division by 100 followed by an arithmetic shift.
	v8 := uint32(int32(uint64(int64(0x51EB851F)*int64(v5)*int64(DTCdivI32(
		100*(int32(d.DTRead32(v3+20))-int32(d.DTRead32(uint32(a2+20)))),
		int32(d.DTRead32(v3+20)),
	)))>>32) >> 5)
	d.DTWrite32(a3+8, uint32(DTCdivI32(
		v5*DTCdivI32(
			100*(int32(d.DTRead32(v3+20))-int32(d.DTRead32(uint32(a2+20)))),
			int32(d.DTRead32(v3+20)),
		),
		100,
	)+90))
	if int32(v8+(v8>>31)+90) < 0 {
		d.DTWrite32(a3+8, 0)
	}
	if int32(d.DTRead32(a3+8)) > 100 {
		d.DTWrite32(a3+8, 100)
	}
	v9 := DTCdivI32(
		a1*DTCdivI32(
			100*(int32(d.DTRead32(v3+20))-int32(d.DTRead32(uint32(a2+20)))),
			int32(d.DTRead32(v3+20)),
		),
		100,
	) + 5
	v10 := DTCdivI32(
		a1*DTCdivI32(
			100*(int32(d.DTRead32(v3+20))-int32(d.DTRead32(uint32(a2+20)))),
			int32(d.DTRead32(v3+20)),
		),
		100,
	) < 0
	d.DTWrite32(a3+12, uint32(v9))
	// The original compares the sign of the unshifted value with the
	// borrow of v9-5: if v9 wrapped while adding 5 the two disagree and
	// the value is clamped to 5.
	neg := int32(0)
	if v10 {
		neg = 1
	}
	borrow := int32(0)
	if v9 < -2147483648+5 { // i32::MIN+5: v9-5 overflows below it
		borrow = 1
	}
	if neg != borrow {
		d.DTWrite32(a3+12, 5)
	}
	if int32(d.DTRead32(a3+12)) > 100 {
		d.DTWrite32(a3+12, 100)
	}
	return 0
}

// DT07240_F10007ca0 ports sub_10007CA0: rolls one attack of the attacker a1
// against the defender a2 using the record a3 and stores the result in a4
// (hit flag, crit flag, damage, raw damage).
func (d *DTRuntime) DT07240_F10007ca0(a1, a2 int32, a3 uint32, a4 int32) int32 {
	if DTCremI32(d.DTRand(), 100) >= int32(d.DTRead32(a3+8)) {
		d.DTWrite8(uint32(a4), 0)
		d.DTWrite8(uint32(a4+1), 0)
		d.DTWrite32(uint32(a4+4), 0)
	} else {
		d.DTWrite8(uint32(a4), 1)
		v4 := DTCremI32(d.DTRand(), int32(d.DTRead32(a3)))
		if v4 <= 0 {
			v4 = 1
		}
		v5 := v4 + int32(d.DTRead32(uint32(a1+4))) - int32(d.DTRead32(uint32(a2+8)))
		d.DTWrite32(uint32(a4+4), uint32(v5))
		if v5 <= 0 {
			d.DTWrite32(uint32(a4+4), uint32(v4))
		}
		if DTCremI32(d.DTRand(), 100) >= int32(d.DTRead32(a3+12)) {
			d.DTWrite8(uint32(a4+1), 0)
		} else {
			v6 := int32(d.DTRead32(uint32(a4 + 4)))
			d.DTWrite8(uint32(a4+1), 1)
			d.DTWrite32(uint32(a4+4), uint32(2*v6))
		}
	}
	v7 := DTCremI32(d.DTRand(), int32(d.DTRead32(a3+4)))
	d.DTWrite32(uint32(a4+8),
		uint32(v7+int32(d.DTRead32(uint32(a1+12)))-int32(d.DTRead32(uint32(a2+16)))))
	d.DTWrite32(uint32(a4+12), uint32(v7+int32(d.DTRead32(uint32(a1+12)))))
	return 0
}

// DT07240_F10007d50 ports sub_10007D50: like sub_10007CA0 but always hits.
func (d *DTRuntime) DT07240_F10007d50(a1, a2 int32, a3 uint32, a4 int32) int32 {
	d.DTWrite8(uint32(a4), 1)
	d.DTWrite8(uint32(a4+1), 0)
	d.DTWrite32(uint32(a4+4), uint32(DTCremI32(d.DTRand(), int32(d.DTRead32(a3)))+
		int32(d.DTRead32(uint32(a1+4)))-int32(d.DTRead32(uint32(a2+8)))))
	v4 := DTCremI32(d.DTRand(), int32(d.DTRead32(a3+4)))
	d.DTWrite32(uint32(a4+8), uint32(int32(d.DTRead32(uint32(a1+12)))+v4-
		int32(d.DTRead32(uint32(a2+16)))))
	d.DTWrite32(uint32(a4+12), uint32(int32(d.DTRead32(uint32(a1+12)))+v4))
	return 0
}

// DT07240_F10007db0 ports sub_10007DB0: halves a4's damage when a1 says the
// attack was a critical hit.
func (d *DTRuntime) DT07240_F10007db0(a1, a2 int32) int32 {
	if int32(d.DTRead32(uint32(a1+4))) == 1 {
		d.DTWrite32(uint32(a2+4), uint32(DTCdivI32(int32(d.DTRead32(uint32(a2+4))), 2)))
	}
	return 0
}

// DT07240_F10007dd0 ports sub_10007DD0: halves the damage field of a1.
func (d *DTRuntime) DT07240_F10007dd0(a1 int32) int32 {
	d.DTWrite32(uint32(a1+4), uint32(DTCdivI32(int32(d.DTRead32(uint32(a1+4))), 2)))
	return 0
}

// DT07240_F10007df0 ports sub_10007DF0: clamps the three counters of a1 to
// 0..999.
func (d *DTRuntime) DT07240_F10007df0(a1 uint32) int32 {
	if v1 := int32(d.DTRead32(a1 + 4)); v1 >= 0 {
		if v1 > 999 {
			d.DTWrite32(a1+4, 999)
		}
	} else {
		d.DTWrite32(a1+4, 0)
	}
	if v2 := int32(d.DTRead32(a1 + 8)); v2 >= 0 {
		if v2 > 999 {
			d.DTWrite32(a1+8, 999)
		}
	} else {
		d.DTWrite32(a1+8, 0)
	}
	if v3 := int32(d.DTRead32(a1 + 12)); v3 >= 0 {
		if v3 > 999 {
			d.DTWrite32(a1+12, 999)
		}
	} else {
		d.DTWrite32(a1+12, 0)
	}
	return 0
}

// DT07240_F10007e50 ports sub_10007E50: applies the equipment/status
// modifiers of the a3-th character to the records a4 (character), a5
// (enemy) and a6 (the running totals).
func (d *DTRuntime) DT07240_F10007e50(this uint32, a2, a3, a4, a5, a6 int32) int32 {
	v6 := uint32(int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this)))+12))) + 716*a3)
	if a2 == 0 {
		v7 := v6 + 408
		for v14 := int32(15); v14 != 0; v14-- {
			switch int32(d.DTRead32(v7)) {
			case 6:
				d.DTWrite32(uint32(a5+8), d.DTRead32(uint32(a5+8))+
					uint32(DTCdivI32(40*int32(d.DTRead32(v6+140)), 100)))
			case 13:
				d.DTWrite32(uint32(a5+8), d.DTRead32(uint32(a5+8))+
					uint32(DTCdivI32(4*(5*int32(d.DTRead32(v6+140))), 100)))
			case 11, 16:
				d.DTWrite32(uint32(a5+8), d.DTRead32(uint32(a5+8))+
					uint32(DTCdivI32(4*(int32(-5)*int32(d.DTRead32(v6+140))), 100)))
			}
			v7 += 4
		}
		return 0
	}
	if a2 == 1 {
		v10 := v6 + 408
		for v11 := int32(15); v11 != 0; v11-- {
			switch int32(d.DTRead32(v10)) {
			case 1, 2, 3, 10, 16:
				d.DTWrite32(uint32(a4+4), d.DTRead32(uint32(a4+4))+
					uint32(DTCdivI32(20*int32(d.DTRead32(v6+132)), 100)))
			case 5:
				d.DTWrite32(uint32(a4+4), d.DTRead32(uint32(a4+4))+
					uint32(DTCdivI32(30*int32(d.DTRead32(v6+132)), 100)))
			case 6, 13:
				d.DTWrite32(uint32(a4+4), d.DTRead32(uint32(a4+4))+
					uint32(DTCdivI32(40*int32(d.DTRead32(v6+132)), 100)))
				d.DTWrite32(uint32(a4+12), d.DTRead32(uint32(a4+12))+
					uint32(DTCdivI32(40*int32(d.DTRead32(v6+144)), 100)))
			case 7, 21:
				v8 := int32(d.DTRead32(uint32(a6+12))) + 50
				d.DTWrite32(uint32(a6+8), d.DTRead32(uint32(a6+8))+100)
				d.DTWrite32(uint32(a6+12), uint32(v8))
			case 8:
				v8 := int32(d.DTRead32(uint32(a6+12))) + 100
				d.DTWrite32(uint32(a6+8), d.DTRead32(uint32(a6+8))+100)
				d.DTWrite32(uint32(a6+12), uint32(v8))
			}
			v10 += 4
		}
	}
	return 0
}

// DT07240_F10008070 ports sub_10008070: the per-round combat routine for
// the player side (a2=0) or the enemy side (a2=1). a3 is the character
// index; a4/a5/a6 are the character, enemy and total records.
func (d *DTRuntime) DT07240_F10008070(this uint32, a2, a3, a4, a5, a6, a7 int32) int32 {
	fp := d.DTEnter(32)
	defer d.DTLeave(32)
	return d.dt07240F10008070Body(fp, this, a2, a3, a4, a5, a6, a7)
}

func (d *DTRuntime) dt07240F10008070Body(fp uint32, this uint32, a2, a3, a4, a5, a6, a7 int32) int32 {
	d.DTWrite32(fp+16, uint32(a2))
	d.DTWrite32(fp+20, uint32(a4))
	d.DTWrite32(fp+24, uint32(a5))
	d.DTWrite32(fp+28, uint32(a6))
	v7 := a3
	v8 := int32(d.DTRead32(d.DTRead32(this)))
	v9 := int32(d.DTRead32(uint32(v8 + 16)))
	v10 := int32(d.DTRead32(uint32(v8+12))) + 716*a3
	d.DTWrite32(fp+4, uint32(v10))
	if int32(d.DTRead32(fp+16)) == 0 {
		v11 := int32(d.DTRead32(fp + 24))
		v12 := a3
		v13 := int32(d.DTRead32(fp + 20))
		d.DTWrite32(fp+12, 15)
		d.DTWrite32(fp, uint32(v10+408))
		ptr := uint32(v10 + 408)
		for count := int32(15); count != 0; count-- {
			added := false
			var add int32
			switch int32(d.DTRead32(ptr)) {
			case 4:
				add = DTCdivI32(200*int32(d.DTRead32(uint32(v10+132))), 100)
				added = true
			case 9:
				add = DTCdivI32(300*int32(d.DTRead32(uint32(v10+132))), 100)
				added = true
			case 14:
				dt07240Call(d, 0x10006c80, this, v7, int32(fp+16), int32(fp+24))
				if v13 != 0 {
					if v13 == 1 && uint8(d.DTRead32(fp+24)) == 1 {
						v15 := int32(d.DTRead32(uint32(32*a3 + v9 + 7604)))
						if v15 != -1 {
							v12 = int32(d.DTRead32(uint32(int32(d.DTRead32(uint32(int32(d.DTRead32(this+8))+12))) + 140*int32(d.DTRead32(uint32(v9+4*v15+1600))) + 44)))
						}
						v16 := 25 * v12
						add = 2 * v16
						added = true
					}
				} else if uint8(d.DTRead32(fp+16)) == 1 {
					v15 := int32(d.DTRead32(uint32(32*a3 + v9 + 7600)))
					if v15 != -1 {
						v12 = int32(d.DTRead32(uint32(int32(d.DTRead32(uint32(int32(d.DTRead32(this+8))+12))) + 140*int32(d.DTRead32(uint32(v9+4*v15+1600))) + 44)))
					}
					v16 := 25 * v12
					add = 2 * v16
					added = true
				}
			case 15:
				dt07240Call(d, 0x10006d10, this, v7, int32(fp+16), int32(fp+24))
				if v13 != 0 {
					if v13 == 1 && uint8(d.DTRead32(fp+24)) == 1 {
						v17 := int32(d.DTRead32(uint32(32*a3 + v9 + 7604)))
						if v17 != -1 {
							v12 = int32(d.DTRead32(uint32(int32(d.DTRead32(uint32(int32(d.DTRead32(this+8))+12))) + 140*int32(d.DTRead32(uint32(v9+4*v17+1600))) + 44)))
						}
						add = 75 * v12
						added = true
					}
				} else if uint8(d.DTRead32(fp+16)) == 1 {
					v17 := int32(d.DTRead32(uint32(32*a3 + v9 + 7600)))
					if v17 != -1 {
						v12 = int32(d.DTRead32(uint32(int32(d.DTRead32(uint32(int32(d.DTRead32(this+8))+12))) + 140*int32(d.DTRead32(uint32(v9+4*v17+1600))) + 44)))
					}
					add = 75 * v12
					added = true
				}
			case 17:
				if v13 != 0 {
					if v13 == 1 {
						d.DTWrite32(fp+8, d.DTRead32(uint32(32*v7+v9+7604)))
					}
				} else {
					d.DTWrite32(fp+8, d.DTRead32(uint32(32*v7+v9+7600)))
				}
				v17 := int32(d.DTRead32(fp + 8))
				if v17 != -1 {
					v12 = int32(d.DTRead32(uint32(int32(d.DTRead32(uint32(int32(d.DTRead32(this+8))+12))) + 140*int32(d.DTRead32(uint32(v9+4*v17+1600))) + 44)))
				}
				add = 75 * v12
				added = true
			case 18:
				dt07240Call(d, 0x10006e30, this, v7, int32(fp+20), int32(fp+28))
				if v13 != 0 {
					if v13 == 1 && uint8(d.DTRead32(fp+28)) == 1 {
						v18 := int32(d.DTRead32(uint32(32*a3 + v9 + 7604)))
						if v18 != -1 {
							v12 = int32(d.DTRead32(uint32(int32(d.DTRead32(uint32(int32(d.DTRead32(this+8))+12))) + 140*int32(d.DTRead32(uint32(v9+4*v18+1600))) + 44)))
						}
						v16 := 45 * v12
						add = 2 * v16
						added = true
					}
				} else if uint8(d.DTRead32(fp+20)) == 1 {
					v18 := int32(d.DTRead32(uint32(32*a3 + v9 + 7600)))
					if v18 != -1 {
						v12 = int32(d.DTRead32(uint32(int32(d.DTRead32(uint32(int32(d.DTRead32(this+8))+12))) + 140*int32(d.DTRead32(uint32(v9+4*v18+1600))) + 44)))
					}
					v16 := 45 * v12
					add = 2 * v16
					added = true
				}
			}
			if added {
				d.DTWrite32(uint32(v11+4), d.DTRead32(uint32(v11+4))+uint32(add))
			}
			ptr += 4
		}
		return 0
	}
	if int32(d.DTRead32(fp+16)) == 1 {
		v21 := int32(d.DTRead32(fp + 28))
		v22 := a3
		ptr := uint32(v10 + 408)
		for count := int32(15); count != 0; count-- {
			if int32(d.DTRead32(ptr)) == 22 {
				v24 := int32(d.DTRead32(uint32(32*v7 + v9 + 7604)))
				if v24 != -1 {
					v22 = int32(d.DTRead32(uint32(int32(d.DTRead32(uint32(int32(d.DTRead32(this+8))+12))) + 140*int32(d.DTRead32(uint32(v9+4*v24+1600))) + 48)))
				}
				d.DTWrite32(uint32(v21+8), d.DTRead32(uint32(v21+8))+uint32(DTCdivI32(150*v22, 100)))
			}
			ptr += 4
			v7 = a3
		}
		return 0
	}
	return 0
}

// DT07240_F100083f0 ports sub_100083F0: rolls the a3-th character's status
// effects against a5 and reports in a6 whether one triggered.
func (d *DTRuntime) DT07240_F100083f0(this uint32, a2, a3, a4, a5 int32, a6 uint32) int32 {
	v6 := int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 12)))
	d.DTWrite8(a6, 0)
	v7 := v6 + 156*a4 + 3600
	if a2 != 0 {
		return 0
	}
	v8 := uint32(v6 + 716*a3 + 408)
	for v11 := int32(15); v11 != 0; v11-- {
		v9 := int32(d.DTRead32(v8))
		if v9 != 0 {
			hit := false
			if v9 == 4 {
				hit = DTCremI32(d.DTRand(), 100) < 15
			} else if v9 == 9 && DTCremI32(d.DTRand(), 100) < 30 {
				hit = true
			}
			if hit {
				d.DTWrite8(a6, 1)
				d.DTWrite8(uint32(a5), 1)
				d.DTWrite32(uint32(a5+4), d.DTRead32(uint32(v7+20)))
			}
		}
		v8 += 4
	}
	return 0
}

// DT07240_F100084b0 ports sub_100084B0: accumulates the defense modifiers
// of the a3-th character's status effects into a4.
func (d *DTRuntime) DT07240_F100084b0(this uint32, a2, a3 int32, a4 uint32) int32 {
	v4 := int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this)))+12))) + 716*a3
	d.DTWrite32(a4, 0)
	if a2 != 0 {
		return 0
	}
	v5 := uint32(v4 + 408)
	for v6 := int32(15); v6 != 0; v6-- {
		switch int32(d.DTRead32(v5)) {
		case 6:
			d.DTWrite32(a4, d.DTRead32(a4)+uint32(DTCdivI32(200*int32(d.DTRead32(uint32(v4+260))), 100)))
		case 12, 20:
			d.DTWrite32(a4, d.DTRead32(a4)+uint32(DTCdivI32(100*int32(d.DTRead32(uint32(v4+260))), 100)))
		case 13:
			d.DTWrite32(a4, d.DTRead32(a4)+uint32(DTCdivI32(150*int32(d.DTRead32(uint32(v4+260))), 100)))
		}
		v5 += 4
	}
	return 0
}

// DT07240_F10008590 ports sub_10008590: adds 75 to a4 when the a3-th
// character carries status effect 19.
func (d *DTRuntime) DT07240_F10008590(this uint32, a2, a3 int32, a4 uint32) int32 {
	if a2 != 0 {
		return 0
	}
	v4 := uint32(int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this)))+12))) + 716*a3 + 408)
	for v5 := int32(15); v5 != 0; v5-- {
		if int32(d.DTRead32(v4)) == 19 {
			d.DTWrite32(a4, 75)
		}
		v4 += 4
	}
	return 0
}

// DT07240_F100085f0 ports sub_100085F0: walks two status slots of the a3-th
// character and counts the entries that apply to a4 in a5.
func (d *DTRuntime) DT07240_F100085f0(this uint32, a2, a3, a4 int32, a5 uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	d.DTWrite32(fp+4, uint32(a2))
	d.DTWrite32(fp+8, uint32(a3))
	v6 := int32(d.DTRead32(fp + 8))
	v7 := int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 12)))
	v8 := 180 * int32(d.DTRead32(fp+8))
	d.DTWrite32(a5, 1)
	v9 := v7 + 4*(v8-v6)
	if int32(d.DTRead32(fp+4)) != 0 {
		return 0
	}
	v10 := a4
	v11 := uint32(v9 + 528)
	d.DTWrite32(fp, 2)
	for count := int32(2); count != 0; count-- {
		switch int32(d.DTRead32(v11)) {
		case 23, 24:
			dt07240Call(d, 0x10006d10, this, v6, int32(fp+8), int32(fp+4))
			if v10 != 0 {
				if v10 == 1 && uint8(d.DTRead32(fp+4)) == 1 {
					d.DTWrite32(a5, d.DTRead32(a5)+1)
				}
			} else if uint8(d.DTRead32(fp+8)) == 1 {
				d.DTWrite32(a5, d.DTRead32(a5)+1)
			}
		case 25:
			dt07240Call(d, 0x10006bf0, this, v6, int32(fp+8), int32(fp+4))
			if v10 != 0 {
				if v10 == 1 && uint8(d.DTRead32(fp+4)) == 1 {
					d.DTWrite32(a5, d.DTRead32(a5)+1)
				}
			} else if uint8(d.DTRead32(fp+8)) == 1 {
				d.DTWrite32(a5, d.DTRead32(a5)+1)
			}
		}
		v11 += 4
	}
	return 0
}

// DT07240_F100086f0 ports sub_100086F0: dispatches on the a3-th character's
// status slot and stores the resulting event id (19/20/21) in a5.
func (d *DTRuntime) DT07240_F100086f0(this uint32, a2, a3, a4 int32, a5 uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	d.DTWrite32(fp, uint32(a2))
	d.DTWrite32(fp+4, uint32(a3))
	if int32(d.DTRead32(fp)) != 0 {
		return 0
	}
	v5 := int32(d.DTRead32(uint32(int32(d.DTRead32(uint32(int32(d.DTRead32(this))+12))) + 716*int32(d.DTRead32(fp+4)) + 544)))
	value := int32(0)
	switch v5 {
	case 26:
		dt07240Call(d, 0x10006ec0, this, int32(d.DTRead32(fp+4)), int32(fp+4), int32(fp))
		value = 19
	case 27:
		dt07240Call(d, 0x10006d10, this, int32(d.DTRead32(fp+4)), int32(fp+4), int32(fp))
		value = 20
	case 28:
		dt07240Call(d, 0x10006f50, this, int32(d.DTRead32(fp+4)), int32(fp+4), int32(fp))
		value = 21
	default:
		return 0
	}
	if a4 == 0 {
		if uint8(d.DTRead32(fp+4)) == 1 {
			d.DTWrite32(a5, uint32(value))
		}
	} else if a4 == 1 && uint8(d.DTRead32(fp)) == 1 {
		d.DTWrite32(a5, uint32(value))
	}
	return 0
}

// DT07240_F10008800 ports sub_10008800: consumes one charge of effect 29
// from the a3-th character and queues it on the global effect list.
func (d *DTRuntime) DT07240_F10008800(this uint32, a2, a3 int32, a4 int32) int32 {
	v4 := int32(d.DTRead32(d.DTRead32(this)))
	v5 := int32(d.DTRead32(uint32(v4 + 12)))
	v6 := d.DTRead32(uint32(v4 + 28))
	v7 := uint32(v5 + 716*a3)
	if a2 == 1 && int32(d.DTRead32(v7+552)) == 29 {
		d.DTWrite32(uint32(a4+8), 0)
		d.DTWrite32(uint32(a4+12), 0)
		if int32(d.DTRead32(v7)) == 1 && int32(d.DTRead32(v7+372)) != 99 {
			v8 := int32(0)
			v9 := v7 + 552
			for {
				if int32(d.DTRead32(v9)) == 29 {
					break
				}
				v8++
				v9 += 4
				if v8 >= 1 {
					break
				}
			}
			v10 := int32(d.DTRead32(v7+uint32(v8+139)*4)) - 1
			d.DTWrite32(v7+uint32(v8+139)*4, uint32(v10))
			if v10 <= 0 {
				d.DTWrite32(v7+uint32(v8+138)*4, 0)
				v11 := int32(d.DTRead32(v6 + 2280))
				d.DTWrite32(v6+2188, 1)
				d.DTWrite32(v6+2192, 0)
				d.DTWrite32(v6+2196, uint32(a3))
				d.DTWrite32(v6+uint32(v11+550)*4, 29)
				d.DTWrite32(v6+2280, d.DTRead32(v6+2280)+1)
			}
		}
	}
	return 0
}

// dt07240Reward applies the level-scaled bonus of v9 (+132) to the damage
// record a4 and the total record a6. The magic constant is the compiler's
// strength-reduced division by 10 (0x200000001C/2^37).
func (d *DTRuntime) dt07240Reward(v9 uint32, a4, a6 int32) {
	v18 := uint32(int32(uint64(int64(0x200000001C)*int64(int32(d.DTRead32(v9+132))))>>32) >> 5)
	d.DTWrite32(uint32(a4+4), d.DTRead32(uint32(a4+4))+(v18>>31)+v18)
	d.DTWrite32(uint32(a6+8), d.DTRead32(uint32(a6+8))+100)
}

// DT07240_F100088d0 ports sub_100088D0: the effect-30 counterpart of
// sub_10008800.
func (d *DTRuntime) DT07240_F100088d0(this uint32, a2, a3, a4, a5, a6 int32) int32 {
	v6 := int32(d.DTRead32(d.DTRead32(this)))
	v7 := int32(d.DTRead32(uint32(v6 + 12)))
	v8 := d.DTRead32(uint32(v6 + 28))
	v9 := uint32(v7 + 716*a3)
	if a2 != 0 {
		return 0
	}
	if int32(d.DTRead32(v8+2188)) == 1 {
		v11 := int32(d.DTRead32(v8 + 2280))
		found := false
		for v12, v13 := int32(0), v8+2200; v12 < v11; v12, v13 = v12+1, v13+4 {
			if int32(d.DTRead32(v13)) == 30 {
				found = true
				break
			}
		}
		if found {
			d.dt07240Reward(v9, a4, a6)
			return 0
		}
	}
	if int32(d.DTRead32(v9+552)) == 30 {
		if int32(d.DTRead32(v9)) == 1 && int32(d.DTRead32(v9+372)) != 99 {
			v14 := int32(0)
			v15 := v9 + 552
			for {
				if int32(d.DTRead32(v15)) == 30 {
					break
				}
				v14++
				v15 += 4
				if v14 >= 1 {
					break
				}
			}
			v16 := int32(d.DTRead32(v9+uint32(v14+139)*4)) - 1
			d.DTWrite32(v9+uint32(v14+139)*4, uint32(v16))
			if v16 <= 0 {
				d.DTWrite32(v9+uint32(v14+138)*4, 0)
				v17 := int32(d.DTRead32(v8 + 2280))
				d.DTWrite32(v8+2188, 1)
				d.DTWrite32(v8+2192, 0)
				d.DTWrite32(v8+2196, uint32(a3))
				d.DTWrite32(v8+uint32(v17+550)*4, 30)
				d.DTWrite32(v8+2280, d.DTRead32(v8+2280)+1)
			}
		}
		d.dt07240Reward(v9, a4, a6)
	}
	return 0
}

// DT07240_F10008a00 ports sub_10008A00: the effect-31 counterpart of
// sub_10008800; it also fills a5/a6 with the effect's item data.
func (d *DTRuntime) DT07240_F10008a00(this uint32, a2, a3, a4, a5 int32, a6 uint32) int32 {
	v7 := int32(d.DTRead32(d.DTRead32(this)))
	v8 := int32(d.DTRead32(uint32(v7 + 12)))
	v9 := d.DTRead32(uint32(v7 + 28))
	v10 := uint32(v8 + 716*a3)
	v20 := uint32(v8 + 156*a4 + 3600)
	if a2 != 0 {
		return 0
	}
	if int32(d.DTRead32(v9+2188)) == 1 {
		v12 := int32(d.DTRead32(v9 + 2280))
		found := false
		for v13, v14 := int32(0), v9+2200; v13 < v12; v13, v14 = v13+1, v14+4 {
			if int32(d.DTRead32(v14)) == 31 {
				found = true
				break
			}
		}
		if found {
			d.DTWrite8(a6, 1)
			d.DTWrite8(uint32(a5), 1)
			d.DTWrite32(uint32(a5+4), d.DTRead32(v20+20))
			return 0
		}
	}
	if int32(d.DTRead32(v10+552)) == 31 {
		if int32(d.DTRead32(v10)) == 1 && int32(d.DTRead32(v10+372)) != 99 {
			v15 := int32(0)
			v16 := v10 + 552
			for {
				if int32(d.DTRead32(v16)) == 31 {
					break
				}
				v15++
				v16 += 4
				if v15 >= 1 {
					break
				}
			}
			v17 := int32(d.DTRead32(v10+uint32(v15+139)*4)) - 1
			d.DTWrite32(v10+uint32(v15+139)*4, uint32(v17))
			if v17 <= 0 {
				d.DTWrite32(v10+uint32(v15+138)*4, 0)
				v18 := int32(d.DTRead32(v9 + 2280))
				d.DTWrite32(v9+2188, 1)
				d.DTWrite32(v9+2192, 0)
				d.DTWrite32(v9+2196, uint32(a3))
				d.DTWrite32(v9+uint32(v18+550)*4, 31)
				d.DTWrite32(v9+2280, d.DTRead32(v9+2280)+1)
			}
		}
		d.DTWrite8(a6, 1)
		d.DTWrite8(uint32(a5), 1)
		d.DTWrite32(uint32(a5+4), d.DTRead32(v20+20))
	}
	return 0
}

// DT07240_F10008b20 ports sub_10008B20: clears the hit/damage fields of a3
// when the a2-th character carries effect 32 and a1 is set.
func (d *DTRuntime) DT07240_F10008b20(this uint32, a1, a2, a3 int32) int32 {
	if a1 == 1 && int32(d.DTRead32(uint32(int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this)))+12)))+716*a2+560))) == 32 {
		d.DTWrite32(uint32(a3+8), 0)
		d.DTWrite32(uint32(a3+12), 0)
	}
	return 0
}

// DT07240_F10008b70 ports sub_10008B70: sets a3 when the a2-th character
// carries effect 35.
func (d *DTRuntime) DT07240_F10008b70(this uint32, a1, a2 int32, a3 uint32) int32 {
	if a1 != 1 {
		return 0
	}
	v3 := uint32(int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this)))+12))) + 716*a2 + 592)
	for v4 := int32(3); v4 != 0; v4-- {
		if int32(d.DTRead32(v3)) == 35 {
			d.DTWrite32(a3, 1)
		}
		v3 += 4
	}
	return 0
}

// DT07240_F10008bd0 ports sub_10008BD0: adds 100 to a5's damage when the
// a4-th character has a critical-type weapon (51..53).
func (d *DTRuntime) DT07240_F10008bd0(this uint32, a2, a3, a4, a5 int32) int32 {
	if a2 == 0 {
		v5 := int32(d.DTRead32(uint32(int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this)))+12))) + 156*a4 + 3740)))
		if v5 > 50 && v5 <= 53 {
			d.DTWrite32(uint32(a5+8), d.DTRead32(uint32(a5+8))+100)
		}
	}
	return 0
}

// DT07240_F10008c20 ports sub_10008C20: consumes one charge of effect 54,
// like sub_10008800 does for effect 29.
func (d *DTRuntime) DT07240_F10008c20(this uint32, a2, a3 int32, a4 uint32) int32 {
	v4 := int32(d.DTRead32(d.DTRead32(this)))
	v5 := int32(d.DTRead32(uint32(v4 + 12)))
	v6 := d.DTRead32(uint32(v4 + 28))
	v7 := uint32(v5 + 716*a3)
	if a2 == 0 && int32(d.DTRead32(v7+696)) == 54 && int32(d.DTRead8(a4)) == 1 &&
		int32(d.DTRead32(v7)) == 1 && int32(d.DTRead32(v7+372)) != 99 {
		v8 := int32(0)
		v9 := v7 + 696
		for {
			if int32(d.DTRead32(v9)) == 54 {
				break
			}
			v8++
			v9 += 4
			if v8 >= 1 {
				break
			}
		}
		v10 := int32(d.DTRead32(v7+uint32(v8+175)*4)) - 1
		d.DTWrite32(v7+uint32(v8+175)*4, uint32(v10))
		if v10 <= 0 {
			d.DTWrite32(v7+uint32(v8+174)*4, 0)
			v11 := int32(d.DTRead32(v6 + 2280))
			d.DTWrite32(v6+2188, 1)
			d.DTWrite32(v6+2192, 0)
			d.DTWrite32(v6+2196, uint32(a3))
			d.DTWrite32(v6+uint32(v11+550)*4, 54)
			d.DTWrite32(v6+2280, d.DTRead32(v6+2280)+1)
		}
	}
	return 0
}

// DT07240_F10008cf0 ports sub_10008CF0: a successful hit rolls two more
// 20%/25% crit chances for the two sides.
func (d *DTRuntime) DT07240_F10008cf0(this uint32, a2, a3 int32, a4 uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	d.DTWrite32(fp, uint32(a2))
	d.DTWrite32(fp+4, uint32(a3))
	if int32(d.DTRead32(fp)) == 1 {
		v5 := int32(d.DTRead32(fp + 4))
		d.DT07240_F100072a0(this, int32(d.DTRead32(fp+4)), fp, fp+4)
		v6 := a4
		if uint8(d.DTRead32(fp)) == 1 && DTCremI32(d.DTRand(), 100) < 20 {
			d.DTWrite32(v6, 1)
		}
		if uint8(d.DTRead32(fp+4)) == 1 && DTCremI32(d.DTRand(), 100) < 20 {
			d.DTWrite32(v6, 1)
		}
		d.DT07240_F10007300(this, v5, fp, fp+4)
		if uint8(d.DTRead32(fp)) == 1 && DTCremI32(d.DTRand(), 100) < 25 {
			d.DTWrite32(v6, 1)
		}
		if uint8(d.DTRead32(fp+4)) == 1 && DTCremI32(d.DTRand(), 100) < 25 {
			d.DTWrite32(v6, 1)
		}
	}
	return 0
}

// DT07240_F10008dc0 ports sub_10008DC0: applies the a2-th character's
// attack record (a3 selects the entry) to the damage record a4/a5/a6.
func (d *DTRuntime) DT07240_F10008dc0(this uint32, a2, a3, a4, a5, a6 int32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	d.DTWrite32(fp, uint32(a2))
	d.DTWrite32(fp+4, uint32(a3))
	v7 := int32(d.DTRead32(fp + 4))
	v8 := int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this)))+12))) + 716*int32(d.DTRead32(fp+4))
	if int32(d.DTRead32(fp)) != 0 {
		if int32(d.DTRead32(fp)) == 1 {
			d.DT07240_F10007240(this, int32(d.DTRead32(fp+4)), fp+4, fp)
			v16 := a6
			if uint8(d.DTRead32(fp+4)) == 1 {
				v17 := int32(d.DTRead32(uint32(v16 + 8)))
				d.DTWrite32(uint32(v16+8), uint32(v17-15))
				if v17-15 < 0 {
					d.DTWrite32(uint32(v16+8), 0)
				}
			}
			if uint8(d.DTRead32(fp)) == 1 {
				v18 := int32(d.DTRead32(uint32(v16 + 8)))
				d.DTWrite32(uint32(v16+8), uint32(v18-15))
				if v18-15 < 0 {
					d.DTWrite32(uint32(v16+8), 0)
				}
			}
		}
	} else {
		dt07240Call(d, 0x100070c0, this, int32(d.DTRead32(fp+4)), int32(fp+4), int32(fp))
		v9 := a4
		if uint8(d.DTRead32(fp+4)) == 1 {
			d.DTWrite32(uint32(a4+4), d.DTRead32(uint32(a4+4))+
				uint32(DTCdivI32(10*int32(d.DTRead32(uint32(v8+132))), 100)))
		}
		if uint8(d.DTRead32(fp)) == 1 {
			d.DTWrite32(uint32(v9+4), d.DTRead32(uint32(v9+4))+
				uint32(DTCdivI32(10*int32(d.DTRead32(uint32(v8+132))), 100)))
		}
		dt07240Call(d, 0x10007120, this, v7, int32(fp+4), int32(fp))
		if uint8(d.DTRead32(fp+4)) == 1 {
			d.DTWrite32(uint32(v9+12), d.DTRead32(uint32(v9+12))+
				uint32(DTCdivI32(10*int32(d.DTRead32(uint32(v8+144))), 100)))
		}
		if uint8(d.DTRead32(fp)) == 1 {
			d.DTWrite32(uint32(v9+12), d.DTRead32(uint32(v9+12))+
				uint32(DTCdivI32(10*int32(d.DTRead32(uint32(v8+144))), 100)))
		}
		dt07240Call(d, 0x10007180, this, v7, int32(fp+4), int32(fp))
		v10 := a6
		if uint8(d.DTRead32(fp+4)) == 1 {
			v11 := int32(d.DTRead32(uint32(a6+12))) + 10
			d.DTWrite32(uint32(a6+12), uint32(v11))
			if v11 > 100 {
				d.DTWrite32(uint32(v10+12), 100)
			}
		}
		if uint8(d.DTRead32(fp)) == 1 {
			v12 := int32(d.DTRead32(uint32(v10+12))) + 10
			d.DTWrite32(uint32(v10+12), uint32(v12))
			if v12 > 100 {
				d.DTWrite32(uint32(v10+12), 100)
			}
		}
		dt07240Call(d, 0x100071e0, this, v7, int32(fp+4), int32(fp))
		if uint8(d.DTRead32(fp+4)) == 1 {
			v13 := int32(d.DTRead32(uint32(v10+12))) + 15
			d.DTWrite32(uint32(v10+12), uint32(v13))
			if v13 > 100 {
				d.DTWrite32(uint32(v10+12), 100)
			}
		}
		if uint8(d.DTRead32(fp)) == 1 {
			v14 := int32(d.DTRead32(uint32(v10+12))) + 15
			d.DTWrite32(uint32(v10+12), uint32(v14))
			if v14 > 100 {
				d.DTWrite32(uint32(v10+12), 100)
				return 0
			}
		}
	}
	return 0
}

// DT07240_F10008fc0 ports sub_10008FC0: the player-side action resolver.
// It averages the character's and the enemy's records over the number of
// hits and appends the result to the object's action table.
func (d *DTRuntime) DT07240_F10008fc0(this uint32, a2, a3 int32, a4 uint32, a5 int32) int32 {
	fp := d.DTEnter(128)
	defer d.DTLeave(128)
	return d.dt07240F10008fc0Body(fp, this, a2, a3, a4, a5)
}

// DT07240_F10009340 ports sub_10009340, which the DLL ships as the same
// code as sub_10008FC0 (only the entry address differs), so it shares the
// body.
func (d *DTRuntime) DT07240_F10009340(this uint32, a2, a3 int32, a4 uint32, a5 int32) int32 {
	fp := d.DTEnter(128)
	defer d.DTLeave(128)
	return d.dt07240F10008fc0Body(fp, this, a2, a3, a4, a5)
}

func (d *DTRuntime) dt07240F10008fc0Body(fp uint32, this uint32, a2, a3 int32, a4 uint32, a5 int32) int32 {
	v6 := int32(d.DTRead32(d.DTRead32(this)))
	v7 := int32(d.DTRead32(uint32(v6 + 12)))
	v8 := d.DTRead32(uint32(v6 + 28))
	d.DTWrite32(fp+13, 1)
	d.DTWrite32(fp+33, uint32(a3+5))
	v9 := int32(d.DTRead32(uint32(v7 + 156*a3 + 3604)))
	d.DTWrite32(fp+17, 0)
	d.DTWrite32(fp+21, 0)
	d.DTWrite32(fp+25, 0)
	switch v9 {
	case 0, 1, 2, 3, 4, 5, 6:
		d.DTWrite32(fp+1, 0)
	}
	d.DT07240_F10008b70(this, 0, a2, fp+1)
	d.DT07240_F10008cf0(this, 0, a2, fp+1)
	d.DT07240_F100085f0(this, 0, a2, int32(d.DTRead32(uint32(a5+8))), fp+13)
	d.DTWrite32(fp+29, 0)
	for int32(d.DTRead32(fp+29)) < int32(d.DTRead32(fp+13)) {
		d.DT07240_F100079b0(this, 0, a2, int32(d.DTRead32(uint32(a5+8))), fp+93)
		d.DT07240_F100079b0(this, 1, a3, 0, fp+69)
		d.DT07240_F10007b30(int32(fp+93), int32(fp+69), fp+53)
		d.DT07240_F10007e50(this, 0, a2, int32(fp+93), int32(fp+69), int32(fp+53))
		d.DT07240_F10008dc0(this, 0, a2, int32(fp+93), int32(fp+69), int32(fp+53))
		d.DT07240_F10008070(this, 0, a2, int32(d.DTRead32(uint32(a5+8))), int32(fp+93), int32(fp+69), int32(fp+53))
		d.DT07240_F10008800(this, 0, a2, int32(fp+53))
		d.DT07240_F100088d0(this, 0, a2, int32(fp+93), int32(fp+69), int32(fp+53))
		d.DT07240_F10008b20(this, 0, a2, int32(fp+53))
		d.DT07240_F10008bd0(this, 0, a2, a3, int32(fp+53))
		d.DT07240_F10007ca0(int32(fp+93), int32(fp+69), fp+53, int32(fp+37))
		d.DT07240_F10007db0(a5, int32(fp+37))
		if int32(d.DTRead32(fp+1)) == 1 {
			d.DT07240_F10007dd0(int32(fp + 37))
		}
		d.DT07240_F100083f0(this, 0, a2, a3, int32(fp+37), fp)
		d.DT07240_F10008a00(this, 0, a2, a3, int32(fp+37), fp)
		d.DT07240_F10008c20(this, 0, a2, fp+37)
		d.DT07240_F10007df0(fp + 37)
		// The weight of one action: later entries are worth 1000 or
		// 1000000 times the first, so the totals below are weighted sums.
		switch int32(d.DTRead32(fp + 29)) {
		case 0:
			d.DTWrite32(fp+5, 1)
		case 1:
			d.DTWrite32(fp+5, 1000)
		case 2:
			d.DTWrite32(fp+5, 0xF4240)
		}
		b := uint8(d.DTRead32(fp + 37))
		if b == 1 {
			if uint8(d.DTRead32(fp+37)>>8) == 1 {
				d.DTWrite32(fp+9, 2)
			} else if uint8(d.DTRead32(fp+37)>>8) == 0 {
				d.DTWrite32(fp+9, 1)
			}
			if int8(d.DTRead8(fp)) == 1 {
				d.DTWrite32(fp+9, 3)
			}
		} else if b == 0 {
			d.DTWrite32(fp+9, 4)
		}
		d.DTWrite32(fp+17, uint32(int32(d.DTRead32(fp+17))+
			int32(d.DTRead32(fp+5))*int32(d.DTRead32(fp+9))))
		d.DTWrite32(fp+21, uint32(int32(d.DTRead32(fp+21))+
			int32(d.DTRead32(fp+5))*int32(d.DTRead32(fp+37+4))))
		d.DTWrite32(fp+25, uint32(int32(d.DTRead32(fp+25))+
			int32(d.DTRead32(fp+1))*int32(d.DTRead32(fp+5))))
		d.DTWrite32(fp+29, d.DTRead32(fp+29)+1)
	}
	v10 := int32(d.DTRead32(v8 + 2072))
	d.DTWrite32(v8+1560, 1)
	v11 := int32(d.DTRead32(fp + 33))
	d.DTWrite32(v8+1564, d.DTRead32(a4))
	d.DTWrite32(v8+1568, 0)
	d.DTWrite32(v8+uint32(v10+393)*4, uint32(v11))
	d.DTWrite32(v8+uint32(int32(d.DTRead32(v8+2072))+418)*4, d.DTRead32(fp+13))
	d.DTWrite32(v8+uint32(int32(d.DTRead32(v8+2072))+443)*4, d.DTRead32(fp+17))
	d.DTWrite32(v8+uint32(int32(d.DTRead32(v8+2072))+468)*4, d.DTRead32(fp+21))
	t1 := int32(d.DTRead32(v8 + 2072))
	d.DTWrite32(v8+2072, uint32(t1+1))
	d.DTWrite32(v8+uint32(t1+493)*4, d.DTRead32(fp+25))
	return 0
}

// DT07240_F100096c0 ports sub_100096C0: resolves an enemy action for the
// character a2 and appends it to the object's action table.
func (d *DTRuntime) DT07240_F100096c0(this uint32, a2, a3 int32, a4 uint32, a5 int32) int32 {
	fp := d.DTEnter(112)
	defer d.DTLeave(112)
	d.DTWrite32(fp+108, uint32(a3))
	v6 := int32(d.DTRead32(fp + 108))
	v7 := int32(d.DTRead32(d.DTRead32(this)))
	d.DTWrite32(fp+12, 0)
	d.DTWrite32(fp+16, 0)
	v8 := d.DTRead32(uint32(v7 + 28))
	d.DTWrite32(fp+8, 1)
	d.DTWrite32(fp+20, 0)
	x := int32(d.DTRead32(fp + 108))
	addr := v8 + uint32(16*x+90+int32(d.DTRead32(v8+uint32(x+250)*4)))*4
	if int32(d.DTRead32(addr)) == 2 {
		d.DTWrite32(fp+4, 1)
	} else {
		d.DTWrite32(fp+4, 0)
	}
	d.DT07240_F10008b70(this, 1, x, fp+4)
	d.DT07240_F10008cf0(this, 1, v6, fp+4)
	d.DT07240_F100085f0(this, 1, v6, int32(d.DTRead32(uint32(a5+8))), fp+8)
	d.DTWrite32(fp+24, 0)
	if int32(d.DTRead32(fp+8)) > 0 {
		v9 := a2
		for {
			d.DT07240_F100079b0(this, 1, v9, int32(d.DTRead32(uint32(a5+8))), fp+84)
			d.DT07240_F100079b0(this, 0, v6, 0, fp+60)
			d.DT07240_F10007b30(int32(fp+84), int32(fp+60), fp+44)
			d.DT07240_F10007e50(this, 1, v6, int32(fp+84), int32(fp+60), int32(fp+44))
			d.DT07240_F10008dc0(this, 1, v6, int32(fp+84), int32(fp+60), int32(fp+44))
			d.DT07240_F10008070(this, 1, v6, int32(d.DTRead32(uint32(a5+8))), int32(fp+84), int32(fp+60), int32(fp+44))
			d.DT07240_F10008800(this, 1, v6, int32(fp+44))
			d.DT07240_F100088d0(this, 1, v6, int32(fp+84), int32(fp+60), int32(fp+44))
			d.DT07240_F10008b20(this, 1, v6, int32(fp+44))
			d.DT07240_F10008bd0(this, 1, v6, v9, int32(fp+44))
			d.DT07240_F10007ca0(int32(fp+84), int32(fp+60), fp+44, int32(fp+28))
			d.DT07240_F10007db0(a5, int32(fp+28))
			if int32(d.DTRead32(fp+4)) != 0 {
				d.DT07240_F10007dd0(int32(fp + 28))
			}
			d.DT07240_F100083f0(this, 1, v6, v9, int32(fp+28), fp+108)
			d.DT07240_F10008a00(this, 1, v6, v9, int32(fp+28), fp+108)
			d.DT07240_F10008c20(this, 1, v6, fp+28)
			d.DT07240_F10007df0(fp + 28)
			switch int32(d.DTRead32(fp + 24)) {
			case 0:
				a2 = 1
			case 1:
				a2 = 1000
			case 2:
				a2 = 0xF4240
			}
			b := uint8(d.DTRead32(fp + 28))
			if b == 1 {
				if uint8(d.DTRead32(fp+28)>>8) == 1 {
					d.DTWrite32(fp, 2)
				} else if uint8(d.DTRead32(fp+28)>>8) == 0 {
					d.DTWrite32(fp, 1)
				}
				if uint8(d.DTRead32(fp+108)) == 1 {
					d.DTWrite32(fp, 3)
				}
			} else if b == 0 {
				d.DTWrite32(fp, 4)
			}
			d.DTWrite32(fp+12, uint32(int32(d.DTRead32(fp+12))+a2*int32(d.DTRead32(fp))))
			d.DTWrite32(fp+16, uint32(int32(d.DTRead32(fp+16))+a2*int32(d.DTRead32(fp+28+4))))
			d.DTWrite32(fp+20, uint32(int32(d.DTRead32(fp+20))+int32(d.DTRead32(fp+4))*a2))
			d.DTWrite32(fp+24, d.DTRead32(fp+24)+1)
			if !(int32(d.DTRead32(fp+24)) < int32(d.DTRead32(fp+8))) {
				break
			}
		}
	}
	v10 := int32(a4)
	v11 := int32(d.DTRead32(v8 + 2072))
	d.DTWrite32(v8+1560, 1)
	v12 := int32(d.DTRead32(uint32(v10)))
	d.DTWrite32(v8+1568, 0)
	d.DTWrite32(v8+1564, uint32(v12))
	d.DTWrite32(v8+uint32(v11+393)*4, uint32(v6))
	d.DTWrite32(v8+uint32(int32(d.DTRead32(v8+2072))+418)*4, d.DTRead32(fp+8))
	d.DTWrite32(v8+uint32(int32(d.DTRead32(v8+2072))+443)*4, d.DTRead32(fp+12))
	d.DTWrite32(v8+uint32(int32(d.DTRead32(v8+2072))+468)*4, d.DTRead32(fp+16))
	d.DTWrite32(v8+uint32(int32(d.DTRead32(v8+2072))+493)*4, d.DTRead32(fp+20))
	v13 := int32(d.DTRead32(v8 + 2356))
	d.DTWrite32(v8+2072, d.DTRead32(v8+2072)+1)
	d.DTWrite32(v8+uint32(v13+584)*4, uint32(v6))
	d.DTWrite32(v8+2356, d.DTRead32(v8+2356)+1)
	return 0
}

// DT07240_F10009a40 ports sub_10009A40: resolves one hit of the attacker a2
// on the a3-th character and appends the weighted totals to the object's
// action table.
func (d *DTRuntime) DT07240_F10009a40(this uint32, a2, a3 int32, a4 uint32, a5 int32) int32 {
	fp := d.DTEnter(112)
	defer d.DTLeave(112)
	v6 := int32(d.DTRead32(d.DTRead32(this)))
	v7 := d.DTRead32(uint32(v6 + 28))
	d.DTWrite32(fp+4, 0)
	d.DTWrite32(fp+8, 0)
	d.DTWrite32(fp+12, 0)
	v8 := a3
	switch int32(d.DTRead32(uint32(int32(d.DTRead32(uint32(v6+12))) + 156*a3 + 3604))) {
	case 0, 1, 2, 3, 4, 5, 6:
		v8 = 0
	}
	v9 := a3
	d.DTWrite32(fp+16, 0)
	for int32(d.DTRead32(fp+16)) < 1 {
		d.DT07240_F100079b0(this, 1, a2, int32(d.DTRead32(uint32(a5+8))), fp+80)
		d.DT07240_F100079b0(this, 1, a3, 0, fp+56)
		d.DT07240_F10007b30(int32(fp+80), int32(fp+56), fp+40)
		d.DT07240_F10007ca0(int32(fp+80), int32(fp+56), fp+40, int32(fp+24))
		d.DT07240_F10007db0(a5, int32(fp+24))
		if v8 == 1 {
			d.DT07240_F10007dd0(int32(fp + 24))
		}
		d.DT07240_F10007df0(fp + 24)
		if int32(d.DTRead32(fp+16)) == 0 {
			v9 = 1
		}
		b := uint8(d.DTRead32(fp + 24))
		if b == 1 {
			if uint8(d.DTRead32(fp+24)>>8) == 1 {
				d.DTWrite32(fp, 2)
			} else if uint8(d.DTRead32(fp+24)>>8) == 0 {
				d.DTWrite32(fp, 1)
			}
		} else if b == 0 {
			d.DTWrite32(fp, 4)
		}
		d.DTWrite32(fp+4, uint32(int32(d.DTRead32(fp+4))+v9*int32(d.DTRead32(fp))))
		d.DTWrite32(fp+8, uint32(int32(d.DTRead32(fp+8))+v9*int32(d.DTRead32(fp+24+4))))
		d.DTWrite32(fp+12, uint32(int32(d.DTRead32(fp+12))+v8*v9))
		d.DTWrite32(fp+16, d.DTRead32(fp+16)+1)
	}
	d.DTWrite32(v7+1560, 1)
	v10 := int32(d.DTRead32(v7 + 2072))
	d.DTWrite32(v7+1564, d.DTRead32(a4))
	d.DTWrite32(v7+1568, 1)
	d.DTWrite32(v7+uint32(v10+393)*4, uint32(a3+5))
	d.DTWrite32(v7+uint32(int32(d.DTRead32(v7+2072))+418)*4, 1)
	d.DTWrite32(v7+uint32(int32(d.DTRead32(v7+2072))+443)*4, d.DTRead32(fp+4))
	d.DTWrite32(v7+uint32(int32(d.DTRead32(v7+2072))+468)*4, d.DTRead32(fp+8))
	idx := int32(d.DTRead32(v7 + 2072))
	d.DTWrite32(v7+2072, uint32(idx+1))
	d.DTWrite32(v7+uint32(idx+493)*4, d.DTRead32(fp+12))
	return 0
}

// dt07240StoreEntry appends one action to the object's table: the id at
// +1572, flags at +1672/+1772, the damage at +1872 and a zero at +1972, then
// advances the table index at +2072. The order of the stores matters because
// the table and the index overlap once the index passes 25.
func (d *DTRuntime) dt07240StoreEntry(v5 int32, a3 int32, value uint32) {
	idx := int32(d.DTRead32(uint32(v5 + 2072)))
	d.DTWrite32(uint32(v5+4*idx+1572), uint32(a3+5))
	d.DTWrite32(uint32(v5+4*idx+1672), 1)
	d.DTWrite32(uint32(v5+4*idx+1772), 1)
	d.DTWrite32(uint32(v5+4*idx+1872), value)
	d.DTWrite32(uint32(v5+2072), uint32(idx+1))
	d.DTWrite32(uint32(v5+4*idx+1972), 0)
}

// DT07240_F10009c80 ports sub_10009C80: resolves one hit of the attacker a2
// on the a3-th character with the action a4.
func (d *DTRuntime) DT07240_F10009c80(this uint32, a2, a3, a4 int32) int32 {
	fp := d.DTEnter(80)
	defer d.DTLeave(80)
	v5 := int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 28)))
	d.DT07240_F10007a80(this, 0, a2, fp+32)
	d.DT07240_F100079b0(this, 1, a3, 0, fp+56)
	d.DT07240_F10007b30(int32(fp+32), int32(fp+56), fp)
	d.DT07240_F10007e50(this, 0, a2, int32(fp+32), int32(fp+56), int32(fp))
	d.DT07240_F10008dc0(this, 0, a2, int32(fp+32), int32(fp+56), int32(fp))
	x := int32(d.DTRead32(fp + 36))
	switch a4 {
	case 55:
		d.DTWrite32(fp+36, uint32(DTCdivI32(4*(35*x), 100)))
	case 56:
		d.DTWrite32(fp+36, uint32(DTCdivI32(150*x, 100)))
	case 57:
		d.DTWrite32(fp+36, uint32(DTCdivI32(160*x, 100)))
	case 58:
		d.DTWrite32(fp+36, uint32(DTCdivI32(140*x, 100)))
	case 59:
		d.DTWrite32(fp+36, uint32(DTCdivI32(140*x, 100)))
	case 60:
		d.DTWrite32(fp+36, uint32(DTCdivI32(130*x, 100)))
	case 62:
		d.DTWrite32(fp+36, uint32(DTCdivI32(4*(45*x), 100)))
	case 63:
		d.DTWrite32(fp+36, uint32(DTCdivI32(200*x, 100)))
	}
	d.DT07240_F10007d50(int32(fp+32), int32(fp+56), fp, int32(fp+16))
	d.DT07240_F10007df0(fp + 16)
	d.dt07240StoreEntry(v5, a3, d.DTRead32(fp+20))
	return 0
}

// DT07240_F10009e90 ports sub_10009E90: resolves the action a4 of the
// a3-th character against a2 and appends the result to the action table.
func (d *DTRuntime) DT07240_F10009e90(this uint32, a2, a3, a4 int32) int32 {
	fp := d.DTEnter(96)
	defer d.DTLeave(96)
	d.DTWrite32(fp+81, uint32(a2))
	v5 := int32(d.DTRead32(fp + 81))
	v6 := int32(d.DTRead32(uint32(int32(d.DTRead32(this)) + 28)))
	v7 := a4
	switch a4 {
	case 64:
		dt07240Call(d, 0x10006d10, this, int32(d.DTRead32(fp+81)), int32(fp+81), int32(fp))
	case 65:
		dt07240Call(d, 0x10006ec0, this, int32(d.DTRead32(fp+81)), int32(fp+81), int32(fp))
	case 66:
		dt07240Call(d, 0x10006d10, this, int32(d.DTRead32(fp+81)), int32(fp+81), int32(fp))
	}
	if a4 == 64 || a4 == 65 || a4 == 66 {
		if uint8(d.DTRead32(fp+81)) == 1 {
			v7 = 0
		} else if int8(d.DTRead8(fp)) == 1 {
			v7 = 1
		}
	}
	d.DT07240_F100079b0(this, 0, v5, v7, fp+33)
	d.DT07240_F100079b0(this, 1, a3, 0, fp+57)
	d.DT07240_F10007b30(int32(fp+33), int32(fp+57), fp+1)
	d.DT07240_F10007e50(this, 0, v5, int32(fp+33), int32(fp+57), int32(fp+1))
	d.DT07240_F10008dc0(this, 0, v5, int32(fp+33), int32(fp+57), int32(fp+1))
	d.DT07240_F10008070(this, 0, v5, v7, int32(fp+33), int32(fp+57), int32(fp+1))
	switch a4 {
	case 64, 65, 66:
		d.DTWrite32(fp+37, uint32(DTCdivI32(100*int32(d.DTRead32(fp+37)), 100)))
	}
	d.DT07240_F10007d50(int32(fp+33), int32(fp+57), fp+1, int32(fp+17))
	d.DT07240_F10007df0(fp + 17)
	d.dt07240StoreEntry(v6, a3, d.DTRead32(fp+21))
	return 0
}

// init installs every port in this file. DTContext maps This to the DLL's
// `this` object and A2..A9 to its integer arguments; functions that take no
// `this` map their first argument to A2. sub_10007E50, sub_10008070 and the
// other multi-argument helpers receive their full argument list from the
// registry; reallive_dll_func_call itself only supplies a2..a5, so the
// arguments past A5 stay zero when the bytecode reaches one of them.
func init() {
	DTRegisterMethod(0x10007240, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10007240(c.This, c.A2, uint32(c.A3), uint32(c.A4))
	})
	DTRegisterMethod(0x100072a0, func(d *DTRuntime, c DTContext) {
		d.DT07240_F100072a0(c.This, c.A2, uint32(c.A3), uint32(c.A4))
	})
	DTRegisterMethod(0x10007300, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10007300(c.This, c.A2, uint32(c.A3), uint32(c.A4))
	})
	DTRegisterMethod(0x10007360, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10007360(c.This, c.A2, uint32(c.A3), uint32(c.A4))
	})
	DTRegisterMethod(0x100073c0, func(d *DTRuntime, c DTContext) {
		d.DT07240_F100073c0(c.This, c.A2, uint32(c.A3), uint32(c.A4))
	})
	DTRegisterMethod(0x10007420, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10007420(c.This, c.A2, uint32(c.A3), uint32(c.A4))
	})
	DTRegisterMethod(0x10007480, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10007480(c.This, c.A2, int8(c.A3), int8(c.A4))
	})
	DTRegisterMethod(0x100074e0, func(d *DTRuntime, c DTContext) {
		d.DT07240_F100074e0(c.This, c.A2, c.A3, c.A4)
	})
	DTRegisterMethod(0x10007530, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10007530(c.This, c.A2, c.A3)
	})
	DTRegisterMethod(0x100077a0, func(d *DTRuntime, c DTContext) {
		d.DT07240_F100077a0(c.This, c.A2, c.A3)
	})
	DTRegisterMethod(0x100079b0, func(d *DTRuntime, c DTContext) {
		d.DT07240_F100079b0(c.This, c.A2, c.A3, c.A4, uint32(c.A5))
	})
	DTRegisterMethod(0x10007a80, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10007a80(c.This, c.A2, c.A3, uint32(c.A4))
	})
	DTRegisterMethod(0x10007b30, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10007b30(c.A2, c.A3, uint32(c.A4))
	})
	DTRegisterMethod(0x10007ca0, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10007ca0(c.A2, c.A3, uint32(c.A4), c.A5)
	})
	DTRegisterMethod(0x10007d50, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10007d50(c.A2, c.A3, uint32(c.A4), c.A5)
	})
	DTRegisterMethod(0x10007db0, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10007db0(c.A2, c.A3)
	})
	DTRegisterMethod(0x10007dd0, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10007dd0(c.A2)
	})
	DTRegisterMethod(0x10007df0, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10007df0(uint32(c.A2))
	})
	DTRegisterMethod(0x10007e50, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10007e50(c.This, c.A2, c.A3, c.A4, c.A5, c.A6)
	})
	DTRegisterMethod(0x10008070, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10008070(c.This, c.A2, c.A3, c.A4, c.A5, c.A6, c.A7)
	})
	DTRegisterMethod(0x100083f0, func(d *DTRuntime, c DTContext) {
		d.DT07240_F100083f0(c.This, c.A2, c.A3, c.A4, c.A5, uint32(c.A6))
	})
	DTRegisterMethod(0x100084b0, func(d *DTRuntime, c DTContext) {
		d.DT07240_F100084b0(c.This, c.A2, c.A3, uint32(c.A4))
	})
	DTRegisterMethod(0x10008590, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10008590(c.This, c.A2, c.A3, uint32(c.A4))
	})
	DTRegisterMethod(0x100085f0, func(d *DTRuntime, c DTContext) {
		d.DT07240_F100085f0(c.This, c.A2, c.A3, c.A4, uint32(c.A5))
	})
	DTRegisterMethod(0x100086f0, func(d *DTRuntime, c DTContext) {
		d.DT07240_F100086f0(c.This, c.A2, c.A3, c.A4, uint32(c.A5))
	})
	DTRegisterMethod(0x10008800, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10008800(c.This, c.A2, c.A3, c.A4)
	})
	DTRegisterMethod(0x100088d0, func(d *DTRuntime, c DTContext) {
		d.DT07240_F100088d0(c.This, c.A2, c.A3, c.A4, c.A5, c.A6)
	})
	DTRegisterMethod(0x10008a00, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10008a00(c.This, c.A2, c.A3, c.A4, c.A5, uint32(c.A6))
	})
	DTRegisterMethod(0x10008b20, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10008b20(c.This, c.A2, c.A3, c.A4)
	})
	DTRegisterMethod(0x10008b70, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10008b70(c.This, c.A2, c.A3, uint32(c.A4))
	})
	DTRegisterMethod(0x10008bd0, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10008bd0(c.This, c.A2, c.A3, c.A4, c.A5)
	})
	DTRegisterMethod(0x10008c20, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10008c20(c.This, c.A2, c.A3, uint32(c.A4))
	})
	DTRegisterMethod(0x10008cf0, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10008cf0(c.This, c.A2, c.A3, uint32(c.A4))
	})
	DTRegisterMethod(0x10008dc0, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10008dc0(c.This, c.A2, c.A3, c.A4, c.A5, c.A6)
	})
	DTRegisterMethod(0x10008fc0, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10008fc0(c.This, c.A2, c.A3, uint32(c.A4), c.A5)
	})
	DTRegisterMethod(0x10009340, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10009340(c.This, c.A2, c.A3, uint32(c.A4), c.A5)
	})
	DTRegisterMethod(0x100096c0, func(d *DTRuntime, c DTContext) {
		d.DT07240_F100096c0(c.This, c.A2, c.A3, uint32(c.A4), c.A5)
	})
	DTRegisterMethod(0x10009a40, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10009a40(c.This, c.A2, c.A3, uint32(c.A4), c.A5)
	})
	DTRegisterMethod(0x10009c80, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10009c80(c.This, c.A2, c.A3, c.A4)
	})
	DTRegisterMethod(0x10009e90, func(d *DTRuntime, c DTContext) {
		d.DT07240_F10009e90(c.This, c.A2, c.A3, c.A4)
	})
}
