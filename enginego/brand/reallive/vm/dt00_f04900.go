// DT00 native functions 0x10004900..=0x100071E0, ported from siglus_rs
// (MPL-2.0) crates/reallive/src/dt00/code/f04900.rs.
//
// The Rust port was produced from the dt00.dll decompilation and keeps the
// original control flow as numbered basic blocks (bb = 0, 1, 2 ...). The Go
// port keeps the same block numbers so the two can be compared side by side.
// Memory is the flat DT00 image: every access goes through DTRuntime's DT*
// helpers, which is what preserves the DLL's lenient out-of-range behaviour.
//
// Calls between native functions are dispatched like the DLL's call
// instructions: functions owned by this file are called directly, functions
// owned by another dt00 code file go through the DTNativeMethods registry
// (d.DTInvoke with the target address and a DTContext).

package vm

func init() {
	DTRegisterMethod(0x10004900, func(d *DTRuntime, c DTContext) { d.DT04900_F10004900(c.This) })
	DTRegisterMethod(0x10004960, func(d *DTRuntime, c DTContext) { d.DT04900_F10004960(c.This) })
	DTRegisterMethod(0x100049d0, func(d *DTRuntime, c DTContext) { d.DT04900_F100049d0(c.This, c.A2) })
	DTRegisterMethod(0x10004a10, func(d *DTRuntime, c DTContext) { d.DT04900_F10004a10(c.This, c.A2) })
	DTRegisterMethod(0x10004aa0, func(d *DTRuntime, c DTContext) { d.DT04900_F10004aa0(c.This, c.A2) })
	DTRegisterMethod(0x10004b50, func(d *DTRuntime, c DTContext) { d.DT04900_F10004b50(c.This, c.A2, c.A3) })
	DTRegisterMethod(0x100053d0, func(d *DTRuntime, c DTContext) { d.DT04900_F100053d0(c.This, c.A2, c.A3, c.A4) })
	DTRegisterMethod(0x100055a0, func(d *DTRuntime, c DTContext) { d.DT04900_F100055a0(c.This) })
	DTRegisterMethod(0x100055f0, func(d *DTRuntime, c DTContext) { d.DT04900_F100055f0(c.This) })
	DTRegisterMethod(0x10005650, func(d *DTRuntime, c DTContext) { d.DT04900_F10005650(c.This) })
	DTRegisterMethod(0x10005690, func(d *DTRuntime, c DTContext) { d.DT04900_F10005690(c.This, c.A2, c.A3) })
	DTRegisterMethod(0x100057e0, func(d *DTRuntime, c DTContext) { d.DT04900_F100057e0(c.This, c.A2, c.A3) })
	DTRegisterMethod(0x100059d0, func(d *DTRuntime, c DTContext) { d.DT04900_F100059d0(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x10005b10, func(d *DTRuntime, c DTContext) { d.DT04900_F10005b10(c.This) })
	DTRegisterMethod(0x10005b80, func(d *DTRuntime, c DTContext) { d.DT04900_F10005b80(c.This, c.A2) })
	DTRegisterMethod(0x10005b90, func(d *DTRuntime, c DTContext) { d.DT04900_F10005b90(c.This) })
	DTRegisterMethod(0x10005bb0, func(d *DTRuntime, c DTContext) { d.DT04900_F10005bb0(c.This, c.A2) })
	DTRegisterMethod(0x10005da0, func(d *DTRuntime, c DTContext) { d.DT04900_F10005da0(c.This) })
	DTRegisterMethod(0x10005f40, func(d *DTRuntime, c DTContext) {
		d.DT04900_F10005f40(c.This, uint32(c.A2), uint32(c.A3), c.A4, c.A5)
	})
	DTRegisterMethod(0x10006080, func(d *DTRuntime, c DTContext) { d.DT04900_F10006080(c.This, c.A2, c.A3) })
	DTRegisterMethod(0x10006110, func(d *DTRuntime, c DTContext) { d.DT04900_F10006110(c.This, c.A2) })
	DTRegisterMethod(0x10006120, func(d *DTRuntime, c DTContext) { d.DT04900_F10006120(c.This, c.A2) })
	DTRegisterMethod(0x10006130, func(d *DTRuntime, c DTContext) { d.DT04900_F10006130(c.This) })
	DTRegisterMethod(0x10006320, func(d *DTRuntime, c DTContext) { d.DT04900_F10006320(c.This) })
	DTRegisterMethod(0x10006420, func(d *DTRuntime, c DTContext) { d.DT04900_F10006420(c.This) })
	// Both entry points take a sixth stack argument (a6) beyond the four
	// reallive_dll_func_call supplies; DTContext carries it so internal
	// callers reach them with the full argument list.
	DTRegisterMethod(0x100064e0, func(d *DTRuntime, c DTContext) {
		d.DT04900_F100064e0(c.This, uint32(c.A2), c.A3, c.A4, c.A5, c.A6)
	})
	DTRegisterMethod(0x10006940, func(d *DTRuntime, c DTContext) {
		d.DT04900_F10006940(c.This, uint32(c.A2), c.A3, c.A4, c.A5, c.A6)
	})
	DTRegisterMethod(0x10006b10, func(d *DTRuntime, c DTContext) { d.DT04900_F10006b10(c.This, c.A2, uint32(c.A3)) })
	DTRegisterMethod(0x10006b80, func(d *DTRuntime, c DTContext) { d.DT04900_F10006b80(c.This, c.A2, uint32(c.A3)) })
	DTRegisterMethod(0x10006bf0, func(d *DTRuntime, c DTContext) {
		d.DT04900_F10006bf0(c.This, c.A2, uint32(c.A3), uint32(c.A4))
	})
	DTRegisterMethod(0x10006c80, func(d *DTRuntime, c DTContext) {
		d.DT04900_F10006c80(c.This, c.A2, uint32(c.A3), uint32(c.A4))
	})
	DTRegisterMethod(0x10006d10, func(d *DTRuntime, c DTContext) {
		d.DT04900_F10006d10(c.This, c.A2, uint32(c.A3), uint32(c.A4))
	})
	DTRegisterMethod(0x10006e30, func(d *DTRuntime, c DTContext) {
		d.DT04900_F10006e30(c.This, c.A2, uint32(c.A3), uint32(c.A4))
	})
	DTRegisterMethod(0x10006ec0, func(d *DTRuntime, c DTContext) {
		d.DT04900_F10006ec0(c.This, c.A2, uint32(c.A3), uint32(c.A4))
	})
	DTRegisterMethod(0x10006f50, func(d *DTRuntime, c DTContext) {
		d.DT04900_F10006f50(c.This, c.A2, uint32(c.A3), uint32(c.A4))
	})
	DTRegisterMethod(0x10007070, func(d *DTRuntime, c DTContext) { d.DT04900_F10007070(c.This, c.A2, uint32(c.A3)) })
	DTRegisterMethod(0x100070c0, func(d *DTRuntime, c DTContext) {
		d.DT04900_F100070c0(c.This, c.A2, uint32(c.A3), uint32(c.A4))
	})
	DTRegisterMethod(0x10007120, func(d *DTRuntime, c DTContext) {
		d.DT04900_F10007120(c.This, c.A2, uint32(c.A3), uint32(c.A4))
	})
	DTRegisterMethod(0x10007180, func(d *DTRuntime, c DTContext) {
		d.DT04900_F10007180(c.This, c.A2, uint32(c.A3), uint32(c.A4))
	})
	DTRegisterMethod(0x100071e0, func(d *DTRuntime, c DTContext) {
		d.DT04900_F100071e0(c.This, c.A2, uint32(c.A3), uint32(c.A4))
	})
}

// dt04900BoolToInt is C's `(int)bool`, which the decompiled code relies on.
func dt04900BoolToInt(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

// dt04900FieldKind resolves one map cell to the type id of the object it
// references, or -1 when the cell is empty. The DLL walks object+16 -> cell
// -> entity id -> 140-byte entity record -> field 4, and every map accessor
// in this file repeats that chain; keeping it in one place makes sure all of
// them read the same words.
func (d *DTRuntime) dt04900FieldKind(this uint32, a2 int32, field uint32) int32 {
	data := int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 16)))
	index := int32(d.DTRead32(uint32(data + 32*a2 + int32(field))))
	if index == -1 {
		return -1
	}
	record := int32(d.DTRead32(d.DTRead32(this+8) + 12))
	return int32(d.DTRead32(uint32(record + 140*int32(d.DTRead32(uint32(data+4*index+1600))) + 4)))
}

// DT04900_F10004900 is sub_10004900 (85 bytes).
//
// It stores the base of the 1800 140-byte records at this+12 and folds each
// record's 11 words at offsets 4..44 into its first word.
func (d *DTRuntime) DT04900_F10004900(this uint32) int32 {
	d.DTWrite32(this+12, 0x10028648)

	v1 := uint32(0x10028690)
	for v2 := int32(1800); v2 != 0; v2-- {
		sum := int32(d.DTRead32(v1)) +
			int32(d.DTRead32(v1+4)) +
			int32(d.DTRead32(v1-4)) +
			int32(d.DTRead32(v1-8)) +
			int32(d.DTRead32(v1-12)) +
			int32(d.DTRead32(v1-16)) +
			int32(d.DTRead32(v1-20)) +
			int32(d.DTRead32(v1-24)) +
			int32(d.DTRead32(v1-28)) +
			int32(d.DTRead32(v1-32)) +
			int32(d.DTRead32(v1-36))
		d.DTWrite32(v1-40, uint32(sum))
		v1 += 140
	}
	return 0
}

// DT04900_F10004960 is sub_10004960 (100 bytes).
//
// Resets the sound object: four 350-word arrays (ids, volumes, pan, ...) and
// its counters.
func (d *DTRuntime) DT04900_F10004960(this uint32) int32 {
	v1 := d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 16))
	d.DTMemset(v1+1600, 0, 1400)
	d.DTMemset(v1+3000, 0, 1400)
	d.DTMemset(v1+4400, 255, 1400)
	d.DTMemset(v1+5800, 0, 1400)
	d.DTWrite32(v1+7200, 0)
	d.DTWrite32(v1+7204, 0)
	d.DTMemset(v1+7208, 0, 140)
	d.DTWrite32(v1+7348, 0)
	return 0
}

// DT04900_F100049d0 is sub_100049d0 (52 bytes).
//
// Copies the 35-word record a2 of the table into the sound object's current
// record buffer.
func (d *DTRuntime) DT04900_F100049d0(this uint32, a2 int32) int32 {
	base := d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 16))
	d.DTMemcpy(base+7208, 0x10028648+uint32(35*a2)*4, 140)
	return 0
}

// DT04900_F10004a10 is sub_10004a10 (144 bytes).
//
// Appends record a2 to the first free slot, or reports a full table through
// the DLL's message box (returning 1).
func (d *DTRuntime) DT04900_F10004a10(this uint32, a2 int32) int32 {
	v2 := int32(d.DTRead32(d.DTRead32(this)))
	v3 := int32(0)
	v4 := int32(d.DTRead32(uint32(v2 + 16)))
	v5 := uint32(v4 + 1600)
	for {
		if int32(d.DTRead32(v5)) == 0 {
			break
		}
		v5 += 4
		v3++
		if v3 >= 350 {
			break
		}
	}
	if v3 == 350 {
		d.DTMessageBox(d.DTRead32(d.DTRead32(uint32(v2+4))), 0x10065EB8, 0x10065ED8, 48)
		return 1
	}
	d.DTWrite32(uint32(v4+4*v3+1600), uint32(a2))
	d.DTWrite32(uint32(v4+4*v3+3000), 0)
	d.DTWrite32(uint32(v4+4*v3+4400), 0xFFFFFFFF)
	d.DTWrite32(uint32(v4+7204), uint32(int32(d.DTRead32(uint32(v4+7204)))+int32(d.DTRead32(0x10028664+uint32(35*a2)*4))))
	return 0
}

// DT04900_F10004aa0 is sub_10004aa0 (165 bytes).
//
// Removes slot a2 by shifting the tail of the three 350-word arrays down one
// entry, then recomputes the derived sound state.
func (d *DTRuntime) DT04900_F10004aa0(this uint32, a2 int32) int32 {
	v3 := int32(d.DTRead32(d.DTRead32(this)))
	v4 := int32(d.DTRead32(uint32(v3 + 16)))
	if uint32(a2) > 349 {
		d.DTMessageBox(d.DTRead32(d.DTRead32(uint32(v3+4))), 0x10065EE8, 0x10065F04, 48)
		return 1
	}
	v5 := uint32(v4 + 4*a2 + 1600)
	v6 := uint32(v4 + 4*a2 + 3000)
	v7 := uint32(v4 + 4*a2 + 4400)
	if a2 < 349 {
		for v8 := 349 - a2; v8 != 0; v8-- {
			v6 += 4
			d.DTWrite32(v5, d.DTRead32(v5+4))
			d.DTWrite32(v6-4, d.DTRead32(v6))
			d.DTWrite32(v7, d.DTRead32(v7+4))
			v5 += 4
			v7 += 4
		}
	}
	d.DTWrite32(v5, 0)
	d.DTWrite32(v6, 0)
	d.DTWrite32(v7, 0xFFFFFFFF)
	d.DT04900_F100055a0(this)
	d.DT04900_F100055f0(this)
	return 0
}

// DT04900_F10004b50 is sub_10004b50 (2163 bytes).
//
// The frame is needed because the DLL takes addresses of its locals: it
// sorts index lists in place.
func (d *DTRuntime) DT04900_F10004b50(this uint32, a2, a3 int32) int32 {
	fp := d.DTEnter(1424)
	r := d.dt04900F10004b50Body(fp, this, a2, a3)
	d.DTLeave(1424)
	return r
}

func (d *DTRuntime) dt04900F10004b50Body(fp uint32, this uint32, a2, a3 int32) int32 {
	var (
		v3, v4, v5, v6, v7, v8, v10, v11, v12, v13, v14, v15 int32
		v17, v18, v19, v20, v21, v22, v23, v25, v26, v27     int32
		v28, v29, v31, v33, v34, v35, v36, v37, v38, v40     int32
		v41, v42, v43, v44, v45, v47, v48, v49, v50, v51     int32
		v52, v54, v55, v56, v57, v58, v59, v61, v62, v63     int32
		v64, v65, v66, v68, v69, v70, v71, v72, v73, v75     int32
		v76, v77, v78, v79                                   int32
		v9, v16, v24, v32, v39, v46, v53, v60, v67, v74      uint32
		v30                                                  bool
	)
	bb := uint32(0)
	for {
		switch bb {
		case 0:
			v3 = int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 16)))
			v4 = 0
			v5 = 0
			v6 = v3 + 1600
			d.DTWrite32(fp, fp+20)
			d.DTWrite32(fp+8, uint32(v3+1600))
			bb = 1
		case 1:
			if int32(d.DTRead32(d.DTRead32(fp+8))) != 0 {
				bb = 2
			} else {
				bb = 3
			}
		case 2:
			v7 = int32(d.DTRead32(0x10028648 + uint32(35*int32(d.DTRead32(d.DTRead32(fp+8))))*4))
			if a2 != 0 {
				bb = 4
			} else {
				bb = 5
			}
		case 3:
			if a3 != 0 {
				bb = 36
			} else {
				bb = 38
			}
		case 4:
			switch a2 {
			case 1:
				bb = 7
			case 4:
				bb = 8
			case 6:
				bb = 9
			case 13:
				bb = 10
			default:
				bb = 11
			}
		case 5:
			bb = 14
		case 6:
			v4++
			t2 := d.DTRead32(fp)
			d.DTWrite32(fp, t2+4)
			d.DTWrite32(t2, uint32(v5))
			bb = 5
		case 7:
			if v7 != 2 && v7 != 3 {
				bb = 12
			} else {
				bb = 13
			}
		case 8:
			if v7 != 5 && v7 != 7 && v7 != 8 && v7 != 9 && v7 != 10 && v7 != 11 && v7 != 12 {
				bb = 17
			} else {
				bb = 18
			}
		case 9:
			if v7 != 7 && v7 != 8 && v7 != 9 && v7 != 10 && v7 != 11 {
				bb = 21
			} else {
				bb = 22
			}
		case 10:
			if v7 != 5 && v7 != 7 {
				bb = 25
			} else {
				bb = 26
			}
		case 11:
			if a2 != 14 && a2 != v7 {
				bb = 29
			} else {
				bb = 30
			}
		case 12:
			bb = 14
		case 13:
			bb = 6
		case 14:
			v5++
			d.DTWrite32(fp+8, d.DTRead32(fp+8)+4)
			if v5 >= 350 {
				bb = 33
			} else {
				bb = 34
			}
		case 15:
			bb = 13
		case 16:
			bb = 8
		case 17:
			bb = 14
		case 18:
			bb = 6
		case 19:
			bb = 18
		case 20:
			bb = 9
		case 21:
			bb = 14
		case 22:
			bb = 6
		case 23:
			bb = 22
		case 24:
			bb = 10
		case 25:
			bb = 14
		case 26:
			bb = 6
		case 27:
			bb = 26
		case 28:
			bb = 11
		case 29:
			bb = 14
		case 30:
			bb = 6
		case 31:
			bb = 30
		case 32:
			bb = 6
		case 33:
			bb = 3
		case 34:
			bb = 1
		case 35:
			bb = 34
		case 36:
			switch a3 {
			case 1:
				bb = 40
			case 2:
				bb = 41
			case 3:
				bb = 42
			case 4:
				bb = 43
			case 5:
				bb = 44
			case 6:
				bb = 45
			case 7:
				bb = 46
			case 8:
				bb = 47
			case 9:
				bb = 48
			default:
				bb = 39
			}
		case 37:
			d.DT04900_F100055f0(this)
			return 0
		case 38:
			v8 = v4 - 1
			d.DTWrite32(fp, uint32(v4-1))
			bb = 139
		case 39:
			bb = 37
		case 40:
			d.DTWrite32(fp, uint32(v4-1))
			bb = 49
		case 41:
			v23 = v4 - 1
			d.DTWrite32(fp, uint32(v4-1))
			bb = 59
		case 42:
			v31 = v4 - 1
			d.DTWrite32(fp, uint32(v4-1))
			bb = 69
		case 43:
			v38 = v4 - 1
			d.DTWrite32(fp, uint32(v4-1))
			bb = 79
		case 44:
			v45 = v4 - 1
			d.DTWrite32(fp, uint32(v4-1))
			bb = 89
		case 45:
			v52 = v4 - 1
			d.DTWrite32(fp, uint32(v4-1))
			bb = 99
		case 46:
			v59 = v4 - 1
			d.DTWrite32(fp, uint32(v4-1))
			bb = 109
		case 47:
			v66 = v4 - 1
			d.DTWrite32(fp, uint32(v66))
			bb = 119
		case 48:
			v73 = v4 - 1
			d.DTWrite32(fp, uint32(v73))
			bb = 129
		case 49:
			if int32(d.DTRead32(fp)) > 0 {
				bb = 50
			} else {
				bb = 52
			}
		case 50:
			v16 = fp + 24
			d.DTWrite32(fp+8, d.DTRead32(fp))
			bb = 53
		case 51:
			d.DTWrite32(fp, uint32(int32(d.DTRead32(fp))-1))
			bb = 49
		case 52:
			bb = 39
		case 53:
			v17 = 4 * int32(d.DTRead32(v16))
			v18 = 4 * int32(d.DTRead32(v16-4))
			v19 = int32(d.DTRead32(uint32(v17 + v6)))
			v20 = int32(d.DTRead32(uint32(v18 + v6)))
			if v20 <= v19 {
				bb = 56
			} else {
				bb = 57
			}
		case 54:
			if int32(d.DTRead32(fp+8)) != 0 {
				bb = 53
			} else {
				bb = 55
			}
		case 55:
			bb = 51
		case 56:
			d.DTWrite32(uint32(v18+v6), uint32(v19))
			d.DTWrite32(uint32(v17+v6), uint32(v20))
			v21 = int32(d.DTRead32(uint32(v18 + v3 + 3000)))
			d.DTWrite32(uint32(v18+v3+3000), d.DTRead32(uint32(v17+v3+3000)))
			d.DTWrite32(uint32(v17+v3+3000), uint32(v21))
			v22 = int32(d.DTRead32(uint32(v18 + v3 + 4400)))
			d.DTWrite32(uint32(v18+v3+4400), d.DTRead32(uint32(v17+v3+4400)))
			d.DTWrite32(uint32(v17+v3+4400), uint32(v22))
			bb = 57
		case 57:
			v16 += 4
			d.DTWrite32(fp+8, uint32(int32(d.DTRead32(fp+8))-1))
			bb = 54
		case 58:
			bb = 41
		case 59:
			if int32(d.DTRead32(fp)) > 0 {
				bb = 60
			} else {
				bb = 62
			}
		case 60:
			v24 = fp + 24
			d.DTWrite32(fp+4, uint32(v23))
			d.DTWrite32(fp+12, fp+24)
			bb = 63
		case 61:
			d.DTWrite32(fp, uint32(int32(d.DTRead32(fp))-1))
			bb = 59
		case 62:
			bb = 39
		case 63:
			v25 = 4 * int32(d.DTRead32(v24-4))
			v26 = 4 * int32(d.DTRead32(v24))
			v27 = int32(d.DTRead32(uint32(v26 + v6)))
			d.DTWrite32(fp+8, d.DTRead32(uint32(v25+v6)))
			if int32(d.DTRead32(0x10028660+uint32(35*v27)*4)) <= int32(d.DTRead32(0x10028660+uint32(35*int32(d.DTRead32(fp+8)))*4)) {
				bb = 66
			} else {
				bb = 67
			}
		case 64:
			if !v30 {
				bb = 63
			} else {
				bb = 65
			}
		case 65:
			v23 = int32(d.DTRead32(fp)) - 1
			bb = 61
		case 66:
			d.DTWrite32(uint32(v25+v6), uint32(v27))
			d.DTWrite32(uint32(v26+v6), d.DTRead32(fp+8))
			v28 = int32(d.DTRead32(uint32(v25 + v3 + 3000)))
			d.DTWrite32(uint32(v25+v3+3000), d.DTRead32(uint32(v26+v3+3000)))
			d.DTWrite32(uint32(v26+v3+3000), uint32(v28))
			v29 = int32(d.DTRead32(uint32(v25 + v3 + 4400)))
			d.DTWrite32(uint32(v25+v3+4400), d.DTRead32(uint32(v26+v3+4400)))
			d.DTWrite32(uint32(v26+v3+4400), uint32(v29))
			bb = 67
		case 67:
			v24 = d.DTRead32(fp+12) + 4
			v30 = int32(d.DTRead32(fp+4)) == 1
			d.DTWrite32(fp+12, d.DTRead32(fp+12)+4)
			d.DTWrite32(fp+4, uint32(int32(d.DTRead32(fp+4))-1))
			bb = 64
		case 68:
			bb = 42
		case 69:
			if int32(d.DTRead32(fp)) > 0 {
				bb = 70
			} else {
				bb = 72
			}
		case 70:
			v32 = fp + 24
			d.DTWrite32(fp+12, uint32(v31))
			d.DTWrite32(fp+4, fp+24)
			bb = 73
		case 71:
			d.DTWrite32(fp, uint32(int32(d.DTRead32(fp))-1))
			bb = 69
		case 72:
			bb = 39
		case 73:
			v33 = 4 * int32(d.DTRead32(v32-4))
			v34 = 4 * int32(d.DTRead32(v32))
			v35 = int32(d.DTRead32(uint32(v34 + v6)))
			d.DTWrite32(fp+8, d.DTRead32(uint32(v33+v6)))
			if int32(d.DTRead32(0x10028660+uint32(35*int32(d.DTRead32(fp+8)))*4)) <= int32(d.DTRead32(0x10028660+uint32(35*v35)*4)) {
				bb = 76
			} else {
				bb = 77
			}
		case 74:
			if !v30 {
				bb = 73
			} else {
				bb = 75
			}
		case 75:
			v31 = int32(d.DTRead32(fp)) - 1
			bb = 71
		case 76:
			d.DTWrite32(uint32(v33+v6), uint32(v35))
			d.DTWrite32(uint32(v34+v6), d.DTRead32(fp+8))
			v36 = int32(d.DTRead32(uint32(v33 + v3 + 3000)))
			d.DTWrite32(uint32(v33+v3+3000), d.DTRead32(uint32(v34+v3+3000)))
			d.DTWrite32(uint32(v34+v3+3000), uint32(v36))
			v37 = int32(d.DTRead32(uint32(v33 + v3 + 4400)))
			d.DTWrite32(uint32(v33+v3+4400), d.DTRead32(uint32(v34+v3+4400)))
			d.DTWrite32(uint32(v34+v3+4400), uint32(v37))
			bb = 77
		case 77:
			v32 = d.DTRead32(fp+4) + 4
			v30 = int32(d.DTRead32(fp+12)) == 1
			d.DTWrite32(fp+4, d.DTRead32(fp+4)+4)
			d.DTWrite32(fp+12, uint32(int32(d.DTRead32(fp+12))-1))
			bb = 74
		case 78:
			bb = 43
		case 79:
			if int32(d.DTRead32(fp)) > 0 {
				bb = 80
			} else {
				bb = 82
			}
		case 80:
			v39 = fp + 24
			d.DTWrite32(fp+12, uint32(v38))
			d.DTWrite32(fp+4, fp+24)
			bb = 83
		case 81:
			d.DTWrite32(fp, uint32(int32(d.DTRead32(fp))-1))
			bb = 79
		case 82:
			bb = 39
		case 83:
			v40 = 4 * int32(d.DTRead32(v39-4))
			v41 = 4 * int32(d.DTRead32(v39))
			v42 = int32(d.DTRead32(uint32(v41 + v6)))
			d.DTWrite32(fp+8, d.DTRead32(uint32(v40+v6)))
			if int32(d.DTRead32(0x10028664+uint32(35*v42)*4)) <= int32(d.DTRead32(0x10028664+uint32(35*int32(d.DTRead32(fp+8)))*4)) {
				bb = 86
			} else {
				bb = 87
			}
		case 84:
			if !v30 {
				bb = 83
			} else {
				bb = 85
			}
		case 85:
			v38 = int32(d.DTRead32(fp)) - 1
			bb = 81
		case 86:
			d.DTWrite32(uint32(v40+v6), uint32(v42))
			d.DTWrite32(uint32(v41+v6), d.DTRead32(fp+8))
			v43 = int32(d.DTRead32(uint32(v40 + v3 + 3000)))
			d.DTWrite32(uint32(v40+v3+3000), d.DTRead32(uint32(v41+v3+3000)))
			d.DTWrite32(uint32(v41+v3+3000), uint32(v43))
			v44 = int32(d.DTRead32(uint32(v40 + v3 + 4400)))
			d.DTWrite32(uint32(v40+v3+4400), d.DTRead32(uint32(v41+v3+4400)))
			d.DTWrite32(uint32(v41+v3+4400), uint32(v44))
			bb = 87
		case 87:
			v39 = d.DTRead32(fp+4) + 4
			v30 = int32(d.DTRead32(fp+12)) == 1
			d.DTWrite32(fp+4, d.DTRead32(fp+4)+4)
			d.DTWrite32(fp+12, uint32(int32(d.DTRead32(fp+12))-1))
			bb = 84
		case 88:
			bb = 44
		case 89:
			if int32(d.DTRead32(fp)) > 0 {
				bb = 90
			} else {
				bb = 92
			}
		case 90:
			v46 = fp + 24
			d.DTWrite32(fp+12, uint32(v45))
			d.DTWrite32(fp+4, fp+24)
			bb = 93
		case 91:
			d.DTWrite32(fp, uint32(int32(d.DTRead32(fp))-1))
			bb = 89
		case 92:
			bb = 39
		case 93:
			v47 = 4 * int32(d.DTRead32(v46-4))
			v48 = 4 * int32(d.DTRead32(v46))
			v49 = int32(d.DTRead32(uint32(v48 + v6)))
			d.DTWrite32(fp+8, d.DTRead32(uint32(v47+v6)))
			if int32(d.DTRead32(0x10028664+uint32(35*int32(d.DTRead32(fp+8)))*4)) <= int32(d.DTRead32(0x10028664+uint32(35*v49)*4)) {
				bb = 96
			} else {
				bb = 97
			}
		case 94:
			if !v30 {
				bb = 93
			} else {
				bb = 95
			}
		case 95:
			v45 = int32(d.DTRead32(fp)) - 1
			bb = 91
		case 96:
			d.DTWrite32(uint32(v47+v6), uint32(v49))
			d.DTWrite32(uint32(v48+v6), d.DTRead32(fp+8))
			v50 = int32(d.DTRead32(uint32(v47 + v3 + 3000)))
			d.DTWrite32(uint32(v47+v3+3000), d.DTRead32(uint32(v48+v3+3000)))
			d.DTWrite32(uint32(v48+v3+3000), uint32(v50))
			v51 = int32(d.DTRead32(uint32(v47 + v3 + 4400)))
			d.DTWrite32(uint32(v47+v3+4400), d.DTRead32(uint32(v48+v3+4400)))
			d.DTWrite32(uint32(v48+v3+4400), uint32(v51))
			bb = 97
		case 97:
			v46 = d.DTRead32(fp+4) + 4
			v30 = int32(d.DTRead32(fp+12)) == 1
			d.DTWrite32(fp+4, d.DTRead32(fp+4)+4)
			d.DTWrite32(fp+12, uint32(int32(d.DTRead32(fp+12))-1))
			bb = 94
		case 98:
			bb = 45
		case 99:
			if int32(d.DTRead32(fp)) > 0 {
				bb = 100
			} else {
				bb = 102
			}
		case 100:
			v53 = fp + 24
			d.DTWrite32(fp+12, uint32(v52))
			d.DTWrite32(fp+4, fp+24)
			bb = 103
		case 101:
			d.DTWrite32(fp, uint32(int32(d.DTRead32(fp))-1))
			bb = 99
		case 102:
			bb = 39
		case 103:
			v54 = 4 * int32(d.DTRead32(v53-4))
			v55 = 4 * int32(d.DTRead32(v53))
			v56 = int32(d.DTRead32(uint32(v55 + v6)))
			d.DTWrite32(fp+8, d.DTRead32(uint32(v54+v6)))
			if int32(d.DTRead32(0x10028668+uint32(35*v56)*4)) <= int32(d.DTRead32(0x10028668+uint32(35*int32(d.DTRead32(fp+8)))*4)) {
				bb = 106
			} else {
				bb = 107
			}
		case 104:
			if !v30 {
				bb = 103
			} else {
				bb = 105
			}
		case 105:
			v52 = int32(d.DTRead32(fp)) - 1
			bb = 101
		case 106:
			d.DTWrite32(uint32(v54+v6), uint32(v56))
			d.DTWrite32(uint32(v55+v6), d.DTRead32(fp+8))
			v57 = int32(d.DTRead32(uint32(v54 + v3 + 3000)))
			d.DTWrite32(uint32(v54+v3+3000), d.DTRead32(uint32(v55+v3+3000)))
			d.DTWrite32(uint32(v55+v3+3000), uint32(v57))
			v58 = int32(d.DTRead32(uint32(v54 + v3 + 4400)))
			d.DTWrite32(uint32(v54+v3+4400), d.DTRead32(uint32(v55+v3+4400)))
			d.DTWrite32(uint32(v55+v3+4400), uint32(v58))
			bb = 107
		case 107:
			v53 = d.DTRead32(fp+4) + 4
			v30 = int32(d.DTRead32(fp+12)) == 1
			d.DTWrite32(fp+4, d.DTRead32(fp+4)+4)
			d.DTWrite32(fp+12, uint32(int32(d.DTRead32(fp+12))-1))
			bb = 104
		case 108:
			bb = 46
		case 109:
			if int32(d.DTRead32(fp)) > 0 {
				bb = 110
			} else {
				bb = 112
			}
		case 110:
			v60 = fp + 24
			d.DTWrite32(fp+12, uint32(v59))
			d.DTWrite32(fp+4, fp+24)
			bb = 113
		case 111:
			d.DTWrite32(fp, uint32(int32(d.DTRead32(fp))-1))
			bb = 109
		case 112:
			bb = 39
		case 113:
			v61 = 4 * int32(d.DTRead32(v60-4))
			v62 = 4 * int32(d.DTRead32(v60))
			v63 = int32(d.DTRead32(uint32(v62 + v6)))
			d.DTWrite32(fp+8, d.DTRead32(uint32(v61+v6)))
			if int32(d.DTRead32(0x10028668+uint32(35*int32(d.DTRead32(fp+8)))*4)) <= int32(d.DTRead32(0x10028668+uint32(35*v63)*4)) {
				bb = 116
			} else {
				bb = 117
			}
		case 114:
			if !v30 {
				bb = 113
			} else {
				bb = 115
			}
		case 115:
			v59 = int32(d.DTRead32(fp)) - 1
			bb = 111
		case 116:
			d.DTWrite32(uint32(v61+v6), uint32(v63))
			d.DTWrite32(uint32(v62+v6), d.DTRead32(fp+8))
			v64 = int32(d.DTRead32(uint32(v61 + v3 + 3000)))
			d.DTWrite32(uint32(v61+v3+3000), d.DTRead32(uint32(v62+v3+3000)))
			d.DTWrite32(uint32(v62+v3+3000), uint32(v64))
			v65 = int32(d.DTRead32(uint32(v61 + v3 + 4400)))
			d.DTWrite32(uint32(v61+v3+4400), d.DTRead32(uint32(v62+v3+4400)))
			d.DTWrite32(uint32(v62+v3+4400), uint32(v65))
			bb = 117
		case 117:
			v60 = d.DTRead32(fp+4) + 4
			v30 = int32(d.DTRead32(fp+12)) == 1
			d.DTWrite32(fp+4, d.DTRead32(fp+4)+4)
			d.DTWrite32(fp+12, uint32(int32(d.DTRead32(fp+12))-1))
			bb = 114
		case 118:
			bb = 47
		case 119:
			if v66 > 0 {
				bb = 120
			} else {
				bb = 122
			}
		case 120:
			v67 = fp + 24
			d.DTWrite32(fp+4, uint32(v66))
			bb = 123
		case 121:
			d.DTWrite32(fp, uint32(v66))
			bb = 119
		case 122:
			bb = 39
		case 123:
			v68 = 4 * int32(d.DTRead32(v67))
			v69 = 4 * int32(d.DTRead32(v67-4))
			if int32(d.DTRead32(uint32(v68+v3+3000))) <= int32(d.DTRead32(uint32(v69+v3+3000))) {
				bb = 126
			} else {
				bb = 127
			}
		case 124:
			if int32(d.DTRead32(fp+4)) != 0 {
				bb = 123
			} else {
				bb = 125
			}
		case 125:
			v66--
			bb = 121
		case 126:
			v70 = int32(d.DTRead32(uint32(v69 + v6)))
			d.DTWrite32(uint32(v69+v6), d.DTRead32(uint32(v68+v6)))
			d.DTWrite32(uint32(v68+v6), uint32(v70))
			v71 = int32(d.DTRead32(uint32(v69 + v3 + 3000)))
			d.DTWrite32(uint32(v69+v3+3000), d.DTRead32(uint32(v68+v3+3000)))
			d.DTWrite32(uint32(v68+v3+3000), uint32(v71))
			v72 = int32(d.DTRead32(uint32(v69 + v3 + 4400)))
			d.DTWrite32(uint32(v69+v3+4400), d.DTRead32(uint32(v68+v3+4400)))
			d.DTWrite32(uint32(v68+v3+4400), uint32(v72))
			v66 = int32(d.DTRead32(fp))
			bb = 127
		case 127:
			v67 += 4
			d.DTWrite32(fp+4, uint32(int32(d.DTRead32(fp+4))-1))
			bb = 124
		case 128:
			bb = 48
		case 129:
			if v73 > 0 {
				bb = 130
			} else {
				bb = 132
			}
		case 130:
			v74 = fp + 24
			d.DTWrite32(fp+4, uint32(v73))
			bb = 133
		case 131:
			d.DTWrite32(fp, uint32(v73))
			bb = 129
		case 132:
			bb = 39
		case 133:
			v75 = 4 * int32(d.DTRead32(v74-4))
			v76 = 4 * int32(d.DTRead32(v74))
			if int32(d.DTRead32(uint32(v75+v3+3000))) <= int32(d.DTRead32(uint32(v76+v3+3000))) {
				bb = 136
			} else {
				bb = 137
			}
		case 134:
			if int32(d.DTRead32(fp+4)) != 0 {
				bb = 133
			} else {
				bb = 135
			}
		case 135:
			v73--
			bb = 131
		case 136:
			v77 = int32(d.DTRead32(uint32(v75 + v6)))
			d.DTWrite32(uint32(v75+v6), d.DTRead32(uint32(v76+v6)))
			d.DTWrite32(uint32(v76+v6), uint32(v77))
			v78 = int32(d.DTRead32(uint32(v75 + v3 + 3000)))
			d.DTWrite32(uint32(v75+v3+3000), d.DTRead32(uint32(v76+v3+3000)))
			d.DTWrite32(uint32(v76+v3+3000), uint32(v78))
			v79 = int32(d.DTRead32(uint32(v75 + v3 + 4400)))
			d.DTWrite32(uint32(v75+v3+4400), d.DTRead32(uint32(v76+v3+4400)))
			d.DTWrite32(uint32(v76+v3+4400), uint32(v79))
			v73 = int32(d.DTRead32(fp))
			bb = 137
		case 137:
			v74 += 4
			d.DTWrite32(fp+4, uint32(int32(d.DTRead32(fp+4))-1))
			bb = 134
		case 138:
			bb = 39
		case 139:
			if int32(d.DTRead32(fp)) > 0 {
				bb = 140
			} else {
				bb = 142
			}
		case 140:
			v9 = fp + 24
			d.DTWrite32(fp+8, uint32(v8))
			bb = 143
		case 141:
			d.DTWrite32(fp, uint32(int32(d.DTRead32(fp))-1))
			bb = 139
		case 142:
			bb = 37
		case 143:
			v10 = 4 * int32(d.DTRead32(v9))
			v11 = 4 * int32(d.DTRead32(v9-4))
			v12 = int32(d.DTRead32(uint32(v10 + v6)))
			v13 = int32(d.DTRead32(uint32(v11 + v6)))
			if v12 <= v13 {
				bb = 146
			} else {
				bb = 147
			}
		case 144:
			if int32(d.DTRead32(fp+8)) != 0 {
				bb = 143
			} else {
				bb = 145
			}
		case 145:
			v8 = int32(d.DTRead32(fp)) - 1
			bb = 141
		case 146:
			d.DTWrite32(uint32(v11+v6), uint32(v12))
			d.DTWrite32(uint32(v10+v6), uint32(v13))
			v14 = int32(d.DTRead32(uint32(v11 + v3 + 3000)))
			d.DTWrite32(uint32(v11+v3+3000), d.DTRead32(uint32(v10+v3+3000)))
			d.DTWrite32(uint32(v10+v3+3000), uint32(v14))
			v15 = int32(d.DTRead32(uint32(v11 + v3 + 4400)))
			d.DTWrite32(uint32(v11+v3+4400), d.DTRead32(uint32(v10+v3+4400)))
			d.DTWrite32(uint32(v10+v3+4400), uint32(v15))
			bb = 147
		case 147:
			v9 += 4
			d.DTWrite32(fp+8, uint32(int32(d.DTRead32(fp+8))-1))
			bb = 144
		case 148:
			return 0
		default:
			panic("dt00: unreachable basic block")
		}
	}
}

// DT04900_F100053d0 is sub_100053d0 (451 bytes).
//
// Collects the indices whose record matches the sound-selection masks a3/a4
// into a frame array, insertion-sorts them by table value, and copies the
// sorted list into the sound object.
func (d *DTRuntime) DT04900_F100053d0(this uint32, a2, a3, a4 int32) int32 {
	fp := d.DTEnter(1424)
	r := d.dt04900F100053d0Body(fp, this, a2, a3, a4)
	d.DTLeave(1424)
	return r
}

func (d *DTRuntime) dt04900F100053d0Body(fp uint32, this uint32, a2, a3, a4 int32) int32 {
	var (
		v4, v6, v7, i, v10, result int32
		v5, v9                     uint32
	)
	bb := uint32(0)
	for {
		switch bb {
		case 0:
			v4 = 0
			v5 = d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 16))
			d.DTWrite32(fp+4, fp+16)
			d.DTWrite32(fp+8, v5)
			d.DTWrite32(fp, v5+1600)
			v6 = 0
			bb = 1
		case 1:
			if int32(d.DTRead32(d.DTRead32(fp))) != 0 {
				bb = 2
			} else {
				bb = 3
			}
		case 2:
			v7 = int32(d.DTRead32(0x10028648 + uint32(35*int32(d.DTRead32(d.DTRead32(fp))))*4))
			if a2 != 0 {
				bb = 4
			} else {
				bb = 5
			}
		case 3:
			d.DTWrite32(fp+4, uint32(v4))
			if a2 == 13 {
				bb = 37
			} else {
				bb = 38
			}
		case 4:
			switch a2 {
			case 1:
				bb = 7
			case 4:
				bb = 8
			case 6:
				bb = 9
			case 13:
				bb = 10
			default:
				bb = 11
			}
		case 5:
			v6++
			d.DTWrite32(fp, d.DTRead32(fp)+4)
			if v6 >= 350 {
				bb = 34
			} else {
				bb = 35
			}
		case 6:
			bb = 5
		case 7:
			if v7 == 2 || v7 == 3 {
				bb = 12
			} else {
				bb = 13
			}
		case 8:
			if v7 == 5 || v7 == 7 || v7 == 8 || v7 == 9 || v7 == 10 || v7 == 11 || v7 == 12 {
				bb = 17
			} else {
				bb = 18
			}
		case 9:
			if v7 == 7 || v7 == 8 || v7 == 9 || v7 == 10 || v7 == 11 {
				bb = 21
			} else {
				bb = 22
			}
		case 10:
			if v7 == 5 || v7 == 7 {
				bb = 25
			} else {
				bb = 26
			}
		case 11:
			if a2 == 14 || a2 == v7 {
				bb = 29
			} else {
				bb = 30
			}
		case 12:
			bb = 14
		case 13:
			bb = 6
		case 14:
			maskA := int32(d.DTRead32(0x10028658 + uint32(35*int32(d.DTRead32(d.DTRead32(fp))))*4))
			maskB := int32(d.DTRead32(0x1002865C + uint32(35*int32(d.DTRead32(d.DTRead32(fp))))*4))
			if (maskA&a3) != 0 && (maskB&a4) != 0 {
				bb = 31
			} else {
				bb = 32
			}
		case 15:
			bb = 13
		case 16:
			bb = 8
		case 17:
			bb = 14
		case 18:
			bb = 6
		case 19:
			bb = 18
		case 20:
			bb = 9
		case 21:
			bb = 14
		case 22:
			bb = 6
		case 23:
			bb = 22
		case 24:
			bb = 10
		case 25:
			bb = 14
		case 26:
			bb = 6
		case 27:
			bb = 26
		case 28:
			bb = 11
		case 29:
			bb = 14
		case 30:
			bb = 6
		case 31:
			v4++
			t2 := d.DTRead32(fp + 4)
			d.DTWrite32(fp+4, t2+4)
			d.DTWrite32(t2, uint32(v6))
			bb = 32
		case 32:
			bb = 30
		case 33:
			bb = 6
		case 34:
			bb = 3
		case 35:
			bb = 1
		case 36:
			bb = 35
		case 37:
			i = v4 - 1
			bb = 39
		case 38:
			result = 0
			d.DTMemcpy(v5+5800, fp+16, 1400)
			d.DTWrite32(v5+7200, uint32(int32(d.DTRead32(fp+4))))
			return result
		case 39:
			if i > 0 {
				bb = 40
			} else {
				bb = 42
			}
		case 40:
			v9 = fp + 16 + 4
			d.DTWrite32(fp, uint32(i))
			bb = 43
		case 41:
			i--
			bb = 39
		case 42:
			bb = 38
		case 43:
			v10 = int32(d.DTRead32(v9 - 4))
			left := int32(d.DTRead32(0x10028648 + uint32(35*int32(d.DTRead32(v5+uint32(int32(d.DTRead32(v9))+400)*4)))*4))
			right := int32(d.DTRead32(0x10028648 + uint32(35*int32(d.DTRead32(v5+uint32(v10+400)*4)))*4))
			if left < right {
				bb = 46
			} else {
				bb = 47
			}
		case 44:
			if int32(d.DTRead32(fp)) != 0 {
				bb = 43
			} else {
				bb = 45
			}
		case 45:
			bb = 41
		case 46:
			d.DTWrite32(v9-4, d.DTRead32(v9))
			d.DTWrite32(v9, uint32(v10))
			bb = 47
		case 47:
			v5 = d.DTRead32(fp + 8)
			v9 += 4
			d.DTWrite32(fp, uint32(int32(d.DTRead32(fp))-1))
			bb = 44
		case 48:
			return 0
		default:
			panic("dt00: unreachable basic block")
		}
	}
}

// DT04900_F100055a0 is sub_100055a0 (71 bytes).
//
// Recomputes the sound object's accumulated weight from the live slots.
func (d *DTRuntime) DT04900_F100055a0(this uint32) int32 {
	v1 := int32(0)
	v2 := int32(0)
	v3 := int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 16)))
	v4 := uint32(v3 + 1600)
	for {
		v5 := int32(d.DTRead32(v4))
		if int32(d.DTRead32(v4)) == 0 {
			break
		}
		v4 += 4
		v1 += int32(d.DTRead32(0x10028664 + uint32(35*v5)*4))
		v2++
		if v2 >= 350 {
			break
		}
	}
	d.DTWrite32(uint32(v3+7204), uint32(v1))
	return 0
}

// DT04900_F100055f0 is sub_100055f0 (82 bytes).
//
// Rebuilds the reverse index (slot -> record) and refreshes the five map
// layers through f_10003b60, which lives in another dt00 code file.
func (d *DTRuntime) DT04900_F100055f0(this uint32) int32 {
	v2 := d.DTRead32(d.DTRead32(d.DTRead32(this)) + 16)
	v3 := v2 + 7600
	v4 := v2 + 4400
	d.DTMemset(v3, 255, 192)
	for i := int32(0); i < 350; i++ {
		if int32(d.DTRead32(v4)) != -1 {
			d.DTWrite32(v3+d.DTRead32(v4)*4, uint32(i))
		}
		v4 += 4
	}
	for j := int32(0); j < 5; j++ {
		d.DTInvoke(0x10003b60, DTContext{This: d.DTRead32(this + 8), A2: j})
	}
	return 0
}

// DT04900_F10005650 is sub_10005650 (64 bytes).
//
// Ages the live slots' timers, clamping each at 10000.
func (d *DTRuntime) DT04900_F10005650(this uint32) int32 {
	v1 := int32(0)
	v2 := int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 16)))
	v3 := v2 + 1600
	v4 := uint32(v2 + 3000)
	v5 := v3 - int32(v4)
	for {
		if int32(d.DTRead32(v4+uint32(v5))) == 0 {
			break
		}
		v6 := int32(d.DTRead32(v4)) + 1
		v7 := int32(d.DTRead32(v4))-9999 < 0
		d.DTWrite32(v4, uint32(v6))
		// The original clamps to 10000 only when the increment neither
		// overflowed nor landed exactly on 10000.
		overflow := int32(0)
		if int64(v6)-10000 < -2147483648 || int64(v6)-10000 > 2147483647 {
			overflow = 1
		}
		eq := int32(0)
		if v6 == 10000 {
			eq = 1
		}
		if ((dt04900BoolToInt(v7) ^ overflow) | eq) == 0 {
			d.DTWrite32(v4, 10000)
		}
		v4 += 4
		v1++
		if v1 >= 350 {
			break
		}
	}
	return 0
}

// DT04900_F10005690 is sub_10005690 (328 bytes).
//
// Decides whether a map object is blocked by an active neighbour.
func (d *DTRuntime) DT04900_F10005690(this uint32, a2, a3 int32) int32 {
	var (
		v3, v4 int32
		v5, v6 uint32
		v8     bool
	)
	bb := uint32(0)
	for {
		switch bb {
		case 0:
			v3 = int32(d.DTRead32(d.DTRead32(this)))
			v4 = int32(d.DTRead32(uint32(v3 + 16)))
			v5 = uint32(int32(d.DTRead32(uint32(v3+12))) + 716*a2)
			v6 = 0x10028648 + uint32(35*a3)*4
			if int32(d.DTRead32(v6)) == 2 {
				bb = 1
			} else {
				bb = 2
			}
		case 1:
			if int32(d.DTRead32(v5+220)) > int32(d.DTRead32(v5+268)) {
				bb = 3
			} else {
				bb = 4
			}
		case 2:
			if int32(d.DTRead32(v6)) != 3 {
				bb = 8
			} else {
				bb = 9
			}
		case 3:
			d.DTWrite32(uint32(v4+7348), 1)
			return 0
		case 4:
			bb = 6
		case 5:
			bb = 4
		case 6:
			d.DTWrite32(uint32(v4+7348), 0)
			return 0
		case 7:
			bb = 2
		case 8:
			bb = 6
		case 9:
			v8 = false
			if int32(d.DTRead32(v6+36)) > 0 {
				bb = 11
			} else {
				bb = 12
			}
		case 10:
			bb = 9
		case 11:
			v8 = int32(d.DTRead32(v5+68)) < 500
			bb = 12
		case 12:
			if int32(d.DTRead32(v6+44)) > 0 && int32(d.DTRead32(v5+132)) < 500 {
				bb = 13
			} else {
				bb = 14
			}
		case 13:
			v8 = true
			bb = 14
		case 14:
			if int32(d.DTRead32(v6+48)) > 0 && int32(d.DTRead32(v5+140)) < 500 {
				bb = 15
			} else {
				bb = 16
			}
		case 15:
			v8 = true
			bb = 16
		case 16:
			if int32(d.DTRead32(v6+52)) > 0 && int32(d.DTRead32(v5+144)) < 500 {
				bb = 17
			} else {
				bb = 18
			}
		case 17:
			v8 = true
			bb = 18
		case 18:
			if int32(d.DTRead32(v6+56)) > 0 && int32(d.DTRead32(v5+148)) < 500 {
				bb = 19
			} else {
				bb = 20
			}
		case 19:
			v8 = true
			bb = 20
		case 20:
			if int32(d.DTRead32(v6+60)) > 0 && int32(d.DTRead32(v5+152)) < 500 {
				bb = 21
			} else {
				bb = 22
			}
		case 21:
			v8 = true
			bb = 22
		case 22:
			if int32(d.DTRead32(v6+64)) > 0 && int32(d.DTRead32(v5+156)) < 500 {
				bb = 23
			} else {
				bb = 24
			}
		case 23:
			v8 = true
			bb = 24
		case 24:
			if int32(d.DTRead32(v6+68)) > 0 && int32(d.DTRead32(v5+160)) < 500 {
				bb = 25
			} else {
				bb = 26
			}
		case 25:
			v8 = true
			bb = 26
		case 26:
			if int32(d.DTRead32(v6+72)) > 0 && int32(d.DTRead32(v5+164)) < 100 {
				bb = 27
			} else {
				bb = 28
			}
		case 27:
			v8 = true
			bb = 28
		case 28:
			if (int32(d.DTRead32(v6+76)) > 0 && int32(d.DTRead32(v5+168)) < 10) || v8 {
				bb = 29
			} else {
				bb = 30
			}
		case 29:
			d.DTWrite32(uint32(v4+7348), 1)
			return 0
		case 30:
			if !v8 {
				bb = 32
			} else {
				bb = 33
			}
		case 31:
			bb = 30
		case 32:
			bb = 6
		case 33:
			return 0
		case 34:
			bb = 33
		case 35:
			return 0
		default:
			panic("dt00: unreachable basic block")
		}
	}
}

// DT04900_F100057e0 is sub_100057e0 (496 bytes).
//
// Applies the record's per-frame deltas to one map object, then asks the
// script object (f_100027d0/f_10002970, another dt00 file) to refresh.
func (d *DTRuntime) DT04900_F100057e0(this uint32, a2, a3 int32) int32 {
	v4 := uint32(int32(d.DTRead32(d.DTRead32(d.DTRead32(this))+12)) + 716*a2)
	v5 := int32(d.DTRead32(0x10028648 + uint32(35*a3)*4))
	v6 := 0x10028648 + uint32(35*a3)*4
	if v5 == 2 {
		v7 := int32(d.DTRead32(v6 + 36))
		v8 := int32(d.DTRead32(v4 + 220))
		v9 := v7 + int32(d.DTRead32(v4+268))
		d.DTWrite32(v4+268, uint32(v9))
		if v8 < v9 {
			d.DTWrite32(v4+268, uint32(v8))
		}
		return 0
	}
	if v5 != 3 {
		return 0
	}
	v11 := int32(d.DTRead32(v6 + 36))
	if v11 > 0 {
		v12 := v11 + int32(d.DTRead32(v4+68))
		d.DTWrite32(v4+68, uint32(v12))
		if v12 > 500 {
			d.DTWrite32(v4+68, 500)
		}
	}
	v13 := int32(d.DTRead32(v6 + 44))
	if v13 > 0 {
		v14 := v13 + int32(d.DTRead32(v4+132))
		d.DTWrite32(v4+132, uint32(v14))
		if v14 > 500 {
			d.DTWrite32(v4+132, 500)
		}
		d.DTWrite32(v4+136, d.DTRead32(v4+132))
	}
	v15 := int32(d.DTRead32(v6 + 48))
	if v15 > 0 {
		v16 := v15 + int32(d.DTRead32(v4+140))
		d.DTWrite32(v4+140, uint32(v16))
		if v16 > 500 {
			d.DTWrite32(v4+140, 500)
		}
	}
	v17 := int32(d.DTRead32(v6 + 52))
	if v17 > 0 {
		v18 := v17 + int32(d.DTRead32(v4+144))
		d.DTWrite32(v4+144, uint32(v18))
		if v18 > 500 {
			d.DTWrite32(v4+144, 500)
		}
	}
	v19 := int32(d.DTRead32(v6 + 56))
	if v19 > 0 {
		v20 := v19 + int32(d.DTRead32(v4+148))
		d.DTWrite32(v4+148, uint32(v20))
		if v20 > 500 {
			d.DTWrite32(v4+148, 500)
		}
	}
	v21 := int32(d.DTRead32(v6 + 60))
	if v21 > 0 {
		v22 := v21 + int32(d.DTRead32(v4+152))
		d.DTWrite32(v4+152, uint32(v22))
		if v22 > 500 {
			d.DTWrite32(v4+152, 500)
		}
	}
	v23 := int32(d.DTRead32(v6 + 64))
	if v23 > 0 {
		v24 := v23 + int32(d.DTRead32(v4+156))
		d.DTWrite32(v4+156, uint32(v24))
		if v24 > 500 {
			d.DTWrite32(v4+156, 500)
		}
	}
	v25 := int32(d.DTRead32(v6 + 68))
	if v25 > 0 {
		v26 := v25 + int32(d.DTRead32(v4+160))
		d.DTWrite32(v4+160, uint32(v26))
		if v26 > 500 {
			d.DTWrite32(v4+160, 500)
		}
	}
	v27 := int32(d.DTRead32(v6 + 72))
	if v27 > 0 {
		v28 := v27 + int32(d.DTRead32(v4+164))
		d.DTWrite32(v4+164, uint32(v28))
		if v28 > 100 {
			d.DTWrite32(v4+164, 100)
		}
	}
	v29 := int32(d.DTRead32(v6 + 76))
	if v29 > 0 {
		v30 := v29 + int32(d.DTRead32(v4+168))
		d.DTWrite32(v4+168, uint32(v30))
		if v30 > 10 {
			d.DTWrite32(v4+168, 10)
		}
	}
	d.DTInvoke(0x100027d0, DTContext{This: d.DTRead32(this + 4), A2: 0, A3: a2})
	d.DTInvoke(0x10002970, DTContext{This: d.DTRead32(this + 4), A2: 0, A3: a2, A4: 0, A5: 0})
	return 0
}

// DT04900_F100059d0 is sub_100059d0 (222 bytes).
//
// Rebuilds the weighted pick list of records that the selection command a2
// finds acceptable; too-large a2 is reported through the message box.
func (d *DTRuntime) DT04900_F100059d0(this uint32, a2 uint32) int32 {
	var (
		v3, v4     uint32
		v5, v6, v7 int32
	)
	bb := uint32(0)
	for {
		switch bb {
		case 0:
			v3 = 0x10028648
			v4 = this + 16
			if a2 > 45 {
				bb = 1
			} else {
				bb = 3
			}
		case 1:
			bb = 4
		case 2:
			v6 = 0
			d.DTWrite32(this+14416, 0)
			d.DTWrite32(this+14420, 0)
			bb = 28
		case 3:
			switch int32(int8(d.DTRead8(0x10005ADC + a2))) {
			case 0:
				bb = 6
			case 1:
				bb = 7
			case 2:
				bb = 8
			case 3:
				bb = 9
			case 4:
				bb = 10
			case 5:
				bb = 11
			case 6:
				bb = 12
			case 7:
				bb = 13
			case 8:
				bb = 14
			case 9:
				bb = 15
			case 10:
				bb = 16
			default:
				bb = 5
			}
		case 4:
			d.DTMessageBox(d.DTRead32(d.DTRead32(d.DTRead32(this)+4)), 0x10065F14, 0x10065F2C, 48)
			v5 = int32(a2)
			bb = 2
		case 5:
			bb = 2
		case 6:
			v5 = 0
			bb = 5
		case 7:
			v5 = 1
			bb = 5
		case 8:
			v5 = 2
			bb = 5
		case 9:
			v5 = 3
			bb = 5
		case 10:
			v5 = 4
			bb = 5
		case 11:
			v5 = 5
			bb = 5
		case 12:
			v5 = 6
			bb = 5
		case 13:
			v5 = 7
			bb = 5
		case 14:
			v5 = 8
			bb = 5
		case 15:
			v5 = 9
			bb = 5
		case 16:
			bb = 4
		case 17:
			bb = 7
		case 18:
			bb = 8
		case 19:
			bb = 9
		case 20:
			bb = 10
		case 21:
			bb = 11
		case 22:
			bb = 12
		case 23:
			bb = 13
		case 24:
			bb = 14
		case 25:
			bb = 15
		case 26:
			bb = 16
		case 27:
			bb = 5
		case 28:
			if int32(d.DTRead32(v3)) != 0 {
				bb = 31
			} else {
				bb = 32
			}
		case 29:
			if v6 < 1800 {
				bb = 28
			} else {
				bb = 30
			}
		case 30:
			return 0
		case 31:
			v7 = int32(d.DTRead32(v3 + uint32(v5+25)*4))
			if v7 > 0 {
				bb = 33
			} else {
				bb = 34
			}
		case 32:
			v3 += 140
			v6++
			bb = 29
		case 33:
			d.DTWrite32(this+14416, uint32(int32(d.DTRead32(this+14416))+v7))
			d.DTWrite32(v4, uint32(v6))
			d.DTWrite32(v4+4, uint32(int32(d.DTRead32(this+14416))))
			v4 += 8
			d.DTWrite32(this+14420, uint32(int32(d.DTRead32(this+14420))+1))
			bb = 34
		case 34:
			bb = 32
		case 35:
			return 0
		default:
			panic("dt00: unreachable basic block")
		}
	}
}

// DT04900_F10005b10 is sub_10005b10 (66 bytes).
//
// Weighted pick: rand() % total walks the cumulative list built by
// f_100059d0 and stores the chosen record index.
func (d *DTRuntime) DT04900_F10005b10(this uint32) int32 {
	v2 := this + 16
	v3 := int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 16)))
	v4 := DTCremI32(d.DTRand(), int32(d.DTRead32(this+14416)))
	v5 := int32(d.DTRead32(this + 14420))
	for i := int32(0); i < v5; i++ {
		if v4 <= int32(d.DTRead32(v2+4)) {
			break
		}
		v2 += 8
	}
	d.DTWrite32(uint32(v3+7352), d.DTRead32(v2))
	return 0
}

// DT04900_F10005b80 is sub_10005b80 (16 bytes).
func (d *DTRuntime) DT04900_F10005b80(this uint32, a2 int32) int32 {
	d.DTWrite32(this, uint32(a2))
	d.DT04900_F10005b90(this)
	return 0
}

// DT04900_F10005b90 is sub_10005b90 (17 bytes).
func (d *DTRuntime) DT04900_F10005b90(this uint32) int32 {
	d.DTWrite32(this+4, 0x10065F38)
	d.DTWrite32(this+8, 0x10066668)
	return 0
}

// DT04900_F10005bb0 is sub_10005bb0 (487 bytes).
//
// Fills one map object's 156-byte display record from the 20-entry layer
// table and copies the per-layer data into the 20 records at v6+3600.
func (d *DTRuntime) DT04900_F10005bb0(this uint32, a2 int32) int32 {
	v2 := int32(d.DTRead32(d.DTRead32(this)))
	v3 := d.DTRead32(uint32(v2 + 28))
	v4 := d.DTRead32(this+4) + uint32(9*a2)*4
	v5 := d.DTRead32(this+8) + uint32(400*a2)*4
	v6 := int32(d.DTRead32(uint32(v2 + 12)))
	d.DTWrite32(v3+40, d.DTRead32(v4))
	d.DTWrite32(v3+44, d.DTRead32(v4+4))
	d.DTWrite32(v3+48, d.DTRead32(v4+8))
	d.DTWrite32(v3+52, d.DTRead32(v4+12))
	d.DTWrite32(v3+56, d.DTRead32(v4+16))
	d.DTWrite32(v3+60, d.DTRead32(v4+20))
	d.DTWrite32(v3+64, d.DTRead32(v4+24))
	d.DTWrite32(v3+68, d.DTRead32(v4+28))
	d.DTWrite32(v3+72, d.DTRead32(v4+32))
	v7 := uint32(v6 + 3600)
	d.DTMemset(v3+76, 255, 80)
	v8 := v5
	d.DTWrite32(v3+156, 0)
	for v9 := int32(20); v9 != 0; v9-- {
		if int32(d.DTRead32(v8)) == 1 {
			d.DTWrite32(v3+156, uint32(int32(d.DTRead32(v3+156))+1))
		}
		v8 += 80
	}
	v10 := int32(d.DTRead32(v3 + 156))
	d.DTWrite32(v3+164, 0)
	d.DTWrite32(v3+160, uint32(v10))
	d.DTWrite32(v3+168, 0)
	d.DTWrite32(v3+172, 0)
	d.DTWrite32(v3+176, 0)
	d.DTWrite32(v3+180, 0)
	d.DTWrite32(v3+184, 0)
	d.DTWrite32(v3+188, 0)
	d.DTWrite32(v3+192, 15)
	d.DTWrite32(v3+324, 0)
	d.DTWrite32(v3+328, 0)
	d.DTWrite32(v3+332, 0)
	for v11 := int32(20); v11 != 0; v11-- {
		v12 := int32(d.DTRead32(v5))
		v5 += 80
		d.DTWrite32(v7, uint32(v12))
		d.DTWrite32(v7+4, d.DTRead32(v5-76))
		d.DTWrite32(v7+8, d.DTRead32(v5-72))
		d.DTWrite32(v7+12, d.DTRead32(v5-68))
		d.DTWrite32(v7+16, d.DTRead32(v5-64))
		d.DTWrite32(v7+20, d.DTRead32(v5-60))
		d.DTWrite32(v7+24, d.DTRead32(v5-56))
		d.DTWrite32(v7+28, d.DTRead32(v5-52))
		d.DTWrite32(v7+32, d.DTRead32(v5-48))
		d.DTWrite32(v7+36, d.DTRead32(v5-44))
		d.DTWrite32(v7+40, d.DTRead32(v5-40))
		d.DTWrite32(v7+44, d.DTRead32(v5-36))
		d.DTWrite32(v7+48, d.DTRead32(v5-32))
		d.DTWrite32(v7+52, d.DTRead32(v5-28))
		d.DTWrite32(v7+56, d.DTRead32(v5-24))
		d.DTWrite32(v7+60, d.DTRead32(v5-20))
		d.DTWrite32(v7+64, d.DTRead32(v5-16))
		d.DTWrite32(v7+68, d.DTRead32(v5-60))
		d.DTWrite32(v7+72, d.DTRead32(v5-56))
		d.DTWrite32(v7+76, d.DTRead32(v5-52))
		d.DTWrite32(v7+80, d.DTRead32(v5-48))
		d.DTWrite32(v7+84, d.DTRead32(v5-44))
		d.DTWrite32(v7+88, d.DTRead32(v5-40))
		d.DTWrite32(v7+92, d.DTRead32(v5-36))
		d.DTWrite32(v7+96, d.DTRead32(v5-32))
		d.DTWrite32(v7+100, d.DTRead32(v5-28))
		d.DTWrite32(v7+104, d.DTRead32(v5-24))
		d.DTWrite32(v7+108, d.DTRead32(v5-20))
		d.DTWrite32(v7+112, d.DTRead32(v5-16))
		d.DTWrite32(v7+116, 0)
		d.DTWrite32(v7+120, 0)
		d.DTWrite32(v7+124, d.DTRead32(v5-12))
		d.DTWrite32(v7+128, d.DTRead32(v5-8))
		d.DTWrite32(v7+132, d.DTRead32(v5-4))
		d.DTWrite32(v7+136, 0)
		d.DTWrite32(v7+140, 0)
		d.DTWrite32(v7+144, 0)
		d.DTWrite32(v7+148, 0)
		d.DTWrite32(v7+152, 0)
		v7 += 156
	}
	return 0
}

// DT04900_F10005da0 is sub_10005da0 (406 bytes).
//
// Runs one frame of the map/input update: rebuilds the occupancy grid, then
// walks the 400 cells collecting the selected and candidate entities.
func (d *DTRuntime) DT04900_F10005da0(this uint32) int32 {
	var (
		v1, v3, v5, i, v9, v10, v11, v12 int32
		v2, v4, v6, v7                   uint32
	)
	bb := uint32(0)
	for {
		switch bb {
		case 0:
			v1 = int32(d.DTRead32(d.DTRead32(this)))
			v2 = d.DTRead32(uint32(v1 + 20))
			v3 = int32(d.DTRead32(uint32(v1 + 12)))
			d.DTMemset(v2, 255, 1600)
			v4 = v2 + 3200
			d.DTMemset(v2+1600, 255, 1600)
			d.DTMemset(v2+3200, 255, 1600)
			v5 = 0
			v6 = uint32(v3 + 384)
			bb = 1
		case 1:
			if int32(d.DTRead32(v6-384)) == 1 && int32(d.DTRead32(v6-12)) != 99 {
				bb = 4
			} else {
				bb = 5
			}
		case 2:
			if v5 < 5 {
				bb = 1
			} else {
				bb = 3
			}
		case 3:
			v7 = uint32(v3 + 3600)
			i = 0
			bb = 6
		case 4:
			d.DTWrite32(v4+uint32(20*int32(d.DTRead32(v6))+int32(d.DTRead32(v6-4)))*4, uint32(v5))
			bb = 5
		case 5:
			v6 += 716
			v5++
			bb = 2
		case 6:
			if i < 20 {
				bb = 7
			} else {
				bb = 9
			}
		case 7:
			if int32(d.DTRead32(v7)) == 1 && int32(d.DTRead32(v7+116)) != 99 {
				bb = 10
			} else {
				bb = 11
			}
		case 8:
			i++
			bb = 6
		case 9:
			d.DT04900_F10005f40(this, d.DTRead32(v2+4804), d.DTRead32(v2+4808), int32(d.DTRead32(v2+4816)), int32(d.DTRead32(v2+4820)))
			v9 = int32(d.DTRead32(v2+4804)) + 20*int32(d.DTRead32(v2+4808))
			v10 = 0
			d.DTWrite32(v2+6440, 0)
			d.DTWrite32(v2+6700, 0)
			bb = 12
		case 10:
			d.DTWrite32(v4+uint32(20*int32(d.DTRead32(v7+128))+int32(d.DTRead32(v7+124)))*4, uint32(i+5))
			bb = 11
		case 11:
			v7 += 156
			bb = 8
		case 12:
			if int32(d.DTRead32(v4-3200)) == -1 {
				bb = 15
			} else {
				bb = 16
			}
		case 13:
			if v10 < 400 {
				bb = 12
			} else {
				bb = 14
			}
		case 14:
			return 0
		case 15:
			bb = 17
		case 16:
			v11 = int32(d.DTRead32(v2 + 4800))
			v12 = int32(d.DTRead32(v4))
			if v11 != 0 {
				bb = 19
			} else {
				bb = 21
			}
		case 17:
			v10++
			v4 += 4
			bb = 13
		case 18:
			bb = 16
		case 19:
			if v11 != 1 {
				bb = 22
			} else {
				bb = 23
			}
		case 20:
			d.DTWrite32(v2+6440, uint32(int32(d.DTRead32(v2+6440))+1))
			bb = 17
		case 21:
			if v12 != -1 && v12 < 5 && v10 != v9 {
				bb = 28
			} else {
				bb = 29
			}
		case 22:
			bb = 17
		case 23:
			if v12 > 4 && v10 != v9 {
				bb = 25
			} else {
				bb = 26
			}
		case 24:
			bb = 23
		case 25:
			t1 := int32(d.DTRead32(v2 + 6700))
			d.DTWrite32(v2+6700, uint32(t1+1))
			d.DTWrite32(v2+uint32(t1+1650)*4, uint32(v10))
			bb = 17
		case 26:
			d.DTWrite32(v2+uint32(int32(d.DTRead32(v2+6440))+1210)*4, uint32(v10))
			bb = 20
		case 27:
			bb = 26
		case 28:
			t2 := int32(d.DTRead32(v2 + 6700))
			d.DTWrite32(v2+6700, uint32(t2+1))
			d.DTWrite32(v2+uint32(t2+1650)*4, uint32(v10))
			bb = 17
		case 29:
			d.DTWrite32(v2+uint32(int32(d.DTRead32(v2+6440))+1210)*4, uint32(v10))
			bb = 20
		case 30:
			bb = 29
		case 31:
			return 0
		default:
			panic("dt00: unreachable basic block")
		}
	}
}

// DT04900_F10005f40 is sub_10005f40 (311 bytes).
//
// Recursive path search: places entity a4 at cell (a2, a3) when the moving
// cost allows it, then tries the four neighbours.
func (d *DTRuntime) DT04900_F10005f40(this uint32, a2, a3 uint32, a4, a5 int32) int32 {
	var (
		v5, v7, v8, v10, v11, v12, v13 int32
		v6                             uint32
	)
	bb := uint32(0)
	for {
		switch bb {
		case 0:
			v5 = int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 20)))
			if a2 < 20 && a3 < 20 {
				bb = 1
			} else {
				bb = 2
			}
		case 1:
			v6 = a2 + 20*a3
			if a4 == -1 {
				bb = 3
			} else {
				bb = 4
			}
		case 2:
			return 0
		case 3:
			bb = 5
		case 4:
			v7 = int32(d.DTRead32(uint32(v5 + 4800)))
			v8 = int32(d.DTRead32(uint32(v5) + 4*v6 + 3200))
			if v7 == 0 {
				bb = 7
			} else {
				bb = 8
			}
		case 5:
			v10 = a5 - dt04900BoolToInt(a4 != -1)
			if v10 >= 0 {
				bb = 15
			} else {
				bb = 16
			}
		case 6:
			bb = 4
		case 7:
			if v8 > 4 {
				bb = 9
			} else {
				bb = 10
			}
		case 8:
			if v7 != 1 || v8 == -1 || v8 >= 5 {
				bb = 13
			} else {
				bb = 14
			}
		case 9:
			return 0
		case 10:
			bb = 5
		case 11:
			bb = 10
		case 12:
			bb = 8
		case 13:
			bb = 5
		case 14:
			bb = 2
		case 15:
			v11 = int32(4 * v6)
			v12 = int32(d.DTRead32(4*v6 + uint32(v5)))
			if v12 == -1 || v12 > int32(d.DTRead32(uint32(v5+4820)))-v10 {
				bb = 17
			} else {
				bb = 18
			}
		case 16:
			bb = 14
		case 17:
			d.DTWrite32(uint32(v11+v5), uint32(int32(d.DTRead32(uint32(v5+4820)))-v10))
			v13 = a4
			d.DTWrite32(uint32(v11+v5+1600), uint32(a4))
			if a4 != 2 {
				bb = 19
			} else {
				bb = 20
			}
		case 18:
			bb = 16
		case 19:
			d.DT04900_F10005f40(this, a2, a3-1, 0, v10)
			v13 = a4
			bb = 20
		case 20:
			if v13 != 3 {
				bb = 21
			} else {
				bb = 22
			}
		case 21:
			d.DT04900_F10005f40(this, a2+1, a3, 1, v10)
			v13 = a4
			bb = 22
		case 22:
			if v13 != 0 {
				bb = 23
			} else {
				bb = 24
			}
		case 23:
			d.DT04900_F10005f40(this, a2, a3+1, 2, v10)
			v13 = a4
			bb = 24
		case 24:
			if v13 != 1 {
				bb = 25
			} else {
				bb = 26
			}
		case 25:
			d.DT04900_F10005f40(this, a2-1, a3, 3, v10)
			bb = 26
		case 26:
			bb = 18
		case 27:
			return 0
		default:
			panic("dt00: unreachable basic block")
		}
	}
}

// DT04900_F10006080 is sub_10006080 (125 bytes).
//
// Records the move order of a map entity and follows its facing into the
// neighbouring cell.
func (d *DTRuntime) DT04900_F10006080(this uint32, a2, a3 int32) int32 {
	v3 := int32(0)
	v4 := int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 20)))
	v5 := a2 + 20*a3
	v6 := int32(d.DTRead32(uint32(v4+4*v5))) + 1
	d.DTWrite32(uint32(v4+7800), uint32(v6))
	v7 := uint32(v4 + 4*v6 + 7596)
	if v6 <= 0 {
		return 0
	}
	v8 := uint32(v4 + 4*v5 + 1600)
	for {
		d.DTWrite32(v7, uint32(v5))
		switch int32(d.DTRead32(v8)) {
		case 0:
			v5 += 20
			v8 += 80
		case 1:
			v5--
			v8 -= 4
		case 2:
			v5 -= 20
			v8 -= 80
		case 3:
			v5++
			v8 += 4
		}
		v7 -= 4
		v3++
		if v3 >= int32(d.DTRead32(uint32(v4+7800))) {
			break
		}
	}
	return 0
}

// DT04900_F10006110 is sub_10006110 (16 bytes).
func (d *DTRuntime) DT04900_F10006110(this uint32, a2 int32) int32 {
	d.DTWrite32(this, uint32(a2))
	d.DT04900_F10006130(this)
	return 0
}

// DT04900_F10006120 is sub_10006120 (12 bytes).
func (d *DTRuntime) DT04900_F10006120(this uint32, a2 int32) int32 {
	d.DTWrite32(this+4, uint32(a2))
	return 0
}

// DT04900_F10006130 is sub_10006130 (486 bytes).
//
// Installs the 57 virtual method pointers of the map object at this+12.
func (d *DTRuntime) DT04900_F10006130(this uint32) int32 {
	d.DTWrite32(this+12, 0x1007A528)
	d.DTWrite32(this+16, 0x1007A53C)
	d.DTWrite32(this+20, 0x1007A570)
	d.DTWrite32(this+24, 0x1007A5E4)
	d.DTWrite32(this+28, 0x1007A6B8)
	d.DTWrite32(this+32, 0x1007A80C)
	d.DTWrite32(this+36, 0x1007AA00)
	d.DTWrite32(this+40, 0x1007ACB4)
	d.DTWrite32(this+44, 0x1007B048)
	d.DTWrite32(this+48, 0x1007B4DC)
	d.DTWrite32(this+52, 0x1007B4F0)
	d.DTWrite32(this+56, 0x1007B524)
	d.DTWrite32(this+60, 0x1007B598)
	d.DTWrite32(this+64, 0x1007B66C)
	d.DTWrite32(this+68, 0x1007B7C0)
	d.DTWrite32(this+72, 0x1007B9B4)
	d.DTWrite32(this+76, 0x1007B9C8)
	d.DTWrite32(this+80, 0x1007B9FC)
	d.DTWrite32(this+84, 0x1007BA70)
	d.DTWrite32(this+88, 0x1007BB44)
	d.DTWrite32(this+92, 0x1007BC98)
	d.DTWrite32(this+96, 0x1007BE8C)
	d.DTWrite32(this+100, 0x1007C140)
	d.DTWrite32(this+104, 0x1007C4D4)
	d.DTWrite32(this+108, 0x1007C968)
	d.DTWrite32(this+112, 0x1007C97C)
	d.DTWrite32(this+116, 0x1007C9B0)
	d.DTWrite32(this+120, 0x1007CA24)
	d.DTWrite32(this+124, 0x1007CAF8)
	d.DTWrite32(this+128, 0x1007CC4C)
	d.DTWrite32(this+132, 0x1007CE40)
	d.DTWrite32(this+136, 0x1007D0F4)
	d.DTWrite32(this+140, 0x1007D488)
	d.DTWrite32(this+144, 0x1007D91C)
	d.DTWrite32(this+148, 0x1007D930)
	d.DTWrite32(this+152, 0x1007D964)
	d.DTWrite32(this+156, 0x1007D9D8)
	d.DTWrite32(this+160, 0x1007DAAC)
	d.DTWrite32(this+164, 0x1007DC00)
	d.DTWrite32(this+168, 0x1007DDF4)
	d.DTWrite32(this+172, 0x1007DE08)
	d.DTWrite32(this+176, 0x1007DE3C)
	d.DTWrite32(this+180, 0x1007DEB0)
	d.DTWrite32(this+184, 0x1007DEE4)
	d.DTWrite32(this+188, 0x1007DF58)
	d.DTWrite32(this+192, 0x1007DFCC)
	d.DTWrite32(this+196, 0x1007E120)
	d.DTWrite32(this+200, 0x1007E314)
	d.DTWrite32(this+204, 0x1007E5C8)
	d.DTWrite32(this+208, 0x1007E87C)
	d.DTWrite32(this+212, 0x1007EC10)
	d.DTWrite32(this+216, 0x1007F0A4)
	d.DTWrite32(this+220, 0x1007F0B8)
	d.DTWrite32(this+224, 0x1007F0CC)
	d.DTWrite32(this+228, 0x1007F100)
	d.DTWrite32(this+232, 0x1007F174)
	d.DTWrite32(this+236, 0x1007F248)
	return 0
}

// DT04900_F10006320 is sub_10006320 (249 bytes).
//
// Full reset of one map object's state (positions, counters, 5x3 work area).
func (d *DTRuntime) DT04900_F10006320(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := d.DTRead32(uint32(v1 + 28))
	d.DTWrite32(uint32(int32(d.DTRead32(uint32(v1+20)))+7400), 0)
	d.DTWrite32(v2+1416, d.DTRead32(v2+1384))
	d.DTWrite32(v2+1420, d.DTRead32(v2+1388))
	d.DTWrite32(v2+1424, 0)
	d.DTWrite32(v2+1428, 0)
	d.DTWrite32(v2+1432, 0)
	d.DTWrite32(v2+1436, 0)
	d.DTWrite32(v2+1440, 0)
	d.DTWrite32(v2+1444, 0)
	d.DTWrite32(v2+1448, 0)
	d.DTWrite32(v2+1464, 0)
	d.DTWrite32(v2+1504, 0)
	d.DTWrite32(v2+1540, 0)
	d.DTWrite32(v2+1544, 0)
	d.DTWrite32(v2+1548, 0)
	d.DTWrite32(v2+1552, 0)
	d.DTWrite32(v2+1556, 0xFFFFFFFF)
	d.DTWrite32(v2+1560, 0)
	d.DTWrite32(v2+1564, 0)
	d.DTWrite32(v2+1568, 0)
	d.DTWrite32(v2+2072, 0)
	d.DTWrite32(v2+2176, 0)
	d.DTWrite32(v2+2180, 0)
	d.DTWrite32(v2+2188, 0)
	d.DTWrite32(v2+2280, 0)
	d.DTWrite32(v2+2336, 0)
	d.DTWrite32(v2+2340, 0)
	d.DTWrite32(v2+2344, 0)
	d.DTWrite32(v2+2348, 0)
	d.DTWrite32(v2+2352, 0)
	d.DTWrite32(v2+2356, 0)
	d.DTWrite32(v2+2360, 0)
	v3 := v2 + 2384
	for v4 := int32(5); v4 != 0; v4-- {
		d.DTWrite32(v3-20, 0)
		d.DTWrite32(v3, 0)
		d.DTWrite32(v3+20, 0)
		v3 += 4
	}
	return 0
}

// DT04900_F10006420 is sub_10006420 (181 bytes).
//
// The subset of the reset in f_10006320 that the per-frame update needs.
func (d *DTRuntime) DT04900_F10006420(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := d.DTRead32(uint32(v1 + 28))
	d.DTWrite32(uint32(int32(d.DTRead32(uint32(v1+20)))+7400), 0)
	d.DTWrite32(v2+1416, d.DTRead32(v2+1384))
	d.DTWrite32(v2+1420, d.DTRead32(v2+1388))
	d.DTWrite32(v2+1424, 0)
	d.DTWrite32(v2+1428, 0)
	d.DTWrite32(v2+1432, 0)
	d.DTWrite32(v2+1436, 0)
	d.DTWrite32(v2+1440, 0)
	d.DTWrite32(v2+1444, 0)
	d.DTWrite32(v2+1448, 0)
	d.DTWrite32(v2+1464, 0)
	d.DTWrite32(v2+1504, 0)
	d.DTWrite32(v2+1540, 0)
	d.DTWrite32(v2+1544, 0)
	d.DTWrite32(v2+1548, 0)
	d.DTWrite32(v2+1552, 0)
	d.DTWrite32(v2+1556, 0xFFFFFFFF)
	d.DTWrite32(v2+1560, 0)
	d.DTWrite32(v2+1564, 0)
	d.DTWrite32(v2+1568, 0)
	d.DTWrite32(v2+2072, 0)
	d.DTWrite32(v2+2176, 0)
	d.DTWrite32(v2+2180, 0)
	d.DTWrite32(v2+2188, 0)
	d.DTWrite32(v2+2280, 0)
	return 0
}

// DT04900_F100064e0 is sub_100064e0 (968 bytes).
//
// Resolves the cursor/move command a4 into a map action and fills the reply
// structure a2. Block numbers follow the Rust port.
func (d *DTRuntime) DT04900_F100064e0(this uint32, a2 uint32, a3, a4, a5, a6 int32) int32 {
	var (
		v6, v7, v8, v9, v10, result, v12, v14, v15 int32
		v13                                        uint32
	)
	bb := uint32(0)
	for {
		switch bb {
		case 0:
			v6 = int32(d.DTRead32(d.DTRead32(this)))
			v7 = int32(d.DTRead32(uint32(v6 + 16)))
			v14 = int32(d.DTRead32(uint32(v6 + 12)))
			if a4 != 0 {
				bb = 1
			} else {
				bb = 3
			}
		case 1:
			if a4 == 1 {
				bb = 4
			} else {
				bb = 5
			}
		case 2:
			bb = 42
		case 3:
			if a6 != 0 {
				bb = 28
			} else {
				bb = 30
			}
		case 4:
			if a6 != 0 {
				bb = 6
			} else {
				bb = 8
			}
		case 5:
			bb = 2
		case 6:
			if a6 == 1 {
				bb = 9
			} else {
				bb = 10
			}
		case 7:
			bb = 5
		case 8:
			d.DTWrite8(uint32(a3), 1)
			d.DTWrite32(uint32(a3+4), 0)
			d.DTWrite32(uint32(a3+8), 0)
			switch int32(d.DTRead32(uint32(v14 + 156*a5 + 3604))) {
			case 0:
				bb = 12
			case 1:
				bb = 13
			case 2:
				bb = 14
			case 3:
				bb = 15
			case 4:
				bb = 16
			case 5:
				bb = 17
			case 6:
				bb = 18
			default:
				bb = 19
			}
		case 9:
			d.DTWrite8(uint32(a3), 0)
			bb = 10
		case 10:
			bb = 7
		case 11:
			bb = 7
		case 12:
			d.DTWrite32(a2, 22)
			bb = 11
		case 13:
			d.DTWrite32(a2, 23)
			bb = 11
		case 14:
			d.DTWrite32(a2, 24)
			bb = 11
		case 15:
			d.DTWrite32(a2, 25)
			bb = 11
		case 16:
			d.DTWrite32(a2, 26)
			bb = 11
		case 17:
			d.DTWrite32(a2, 27)
			bb = 11
		case 18:
			d.DTWrite32(a2, 29)
			bb = 11
		case 19:
			bb = 11
		case 20:
			bb = 13
		case 21:
			bb = 14
		case 22:
			bb = 15
		case 23:
			bb = 16
		case 24:
			bb = 17
		case 25:
			bb = 18
		case 26:
			bb = 19
		case 27:
			bb = 11
		case 28:
			if a6 == 1 {
				bb = 31
			} else {
				bb = 32
			}
		case 29:
			bb = 2
		case 30:
			if int32(d.DTRead32(uint32(v7+4*a5+7792))) == 0 {
				bb = 40
			} else {
				bb = 41
			}
		case 31:
			v13 = d.DTRead32(uint32(v7 + 4*a5 + 7792))
			if v13 < 4 {
				bb = 33
			} else {
				bb = 35
			}
		case 32:
			bb = 29
		case 33:
			d.DTWrite8(uint32(a3), 0)
			bb = 34
		case 34:
			bb = 32
		case 35:
			if v13 == 4 {
				bb = 36
			} else {
				bb = 37
			}
		case 36:
			d.DTWrite8(uint32(a3), 1)
			d.DTWrite32(uint32(a3+4), 1)
			bb = 38
		case 37:
			bb = 34
		case 38:
			d.DTWrite32(uint32(a3+8), 1)
			v12 = int32(d.DTRead32(uint32(v7 + 32*a5 + 7604)))
			bb = 49
		case 39:
			bb = 37
		case 40:
			d.DTWrite8(uint32(a3), 1)
			d.DTWrite32(uint32(a3+4), 0)
			d.DTWrite32(uint32(a3+8), 0)
			d.DTWrite32(a2, 1)
			bb = 42
		case 41:
			v8 = int32(d.DTRead32(uint32(v7 + 4*a5 + 7792)))
			switch v8 {
			case 1:
				bb = 45
			case 4:
				bb = 46
			case 3:
				bb = 47
			case 2:
				bb = 48
			default:
				bb = 44
			}
		case 42:
			if int32(d.DTRead8(uint32(a3))) != 1 {
				bb = 57
			} else {
				bb = 58
			}
		case 43:
			bb = 41
		case 44:
			bb = 29
		case 45:
			bb = 46
		case 46:
			d.DTWrite8(uint32(a3), 1)
			d.DTWrite32(uint32(a3+4), 0)
			d.DTWrite32(uint32(a3+8), 0)
			v12 = int32(d.DTRead32(uint32(v7 + 32*a5 + 7600)))
			bb = 49
		case 47:
			d.DTWrite8(uint32(a3), 1)
			d.DTWrite32(uint32(a3+4), 0)
			v15 = v7 + 32*a5
			v9 = int32(d.DTRead32(uint32(v15 + 7600)))
			if v9 == -1 {
				bb = 51
			} else {
				bb = 53
			}
		case 48:
			d.DTWrite8(uint32(a3), 1)
			d.DTWrite32(uint32(a3+4), 0)
			bb = 38
		case 49:
			v10 = 35 * int32(d.DTRead32(uint32(v7+4*v12+1600)))
			bb = 54
		case 50:
			bb = 47
		case 51:
			v9 = int32(d.DTRead32(uint32(v15 + 7604)))
			d.DTWrite32(uint32(a3+8), 1)
			bb = 52
		case 52:
			v10 = 35 * int32(d.DTRead32(uint32(v7+4*v9+1600)))
			bb = 54
		case 53:
			d.DTWrite32(uint32(a3+8), 0)
			bb = 52
		case 54:
			d.DTWrite32(a2, d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this+8)+12))+4*v10+12)))
			bb = 44
		case 55:
			bb = 48
		case 56:
			bb = 44
		case 57:
			return 0
		case 58:
			if a4 == 0 {
				bb = 60
			} else {
				bb = 61
			}
		case 59:
			bb = 58
		case 60:
			d.DTInvoke(0x100086f0, DTContext{This: this, A2: 0, A3: a5, A4: int32(d.DTRead32(uint32(a3 + 8))), A5: int32(a2)})
			bb = 61
		case 61:
			switch int32(d.DTRead32(a2)) {
			case 1:
				bb = 63
			case 2:
				bb = 64
			case 3:
				bb = 65
			case 4:
				bb = 66
			case 6:
				bb = 67
			case 8:
				bb = 68
			case 9:
				bb = 69
			case 22:
				bb = 70
			case 23:
				bb = 71
			case 24:
				bb = 72
			case 25:
				bb = 73
			case 26:
				bb = 74
			case 29:
				bb = 75
			case 30:
				bb = 76
			case 5:
				bb = 77
			case 7:
				bb = 78
			case 13:
				bb = 79
			case 10:
				bb = 80
			case 11:
				bb = 81
			case 12:
				bb = 82
			case 14:
				bb = 83
			case 15:
				bb = 84
			case 16:
				bb = 85
			case 17:
				bb = 86
			case 18:
				bb = 87
			case 19:
				bb = 88
			case 20:
				bb = 89
			case 21:
				bb = 90
			case 27:
				bb = 91
			case 28:
				bb = 92
			default:
				bb = 93
			}
		case 62:
			return result
		case 63:
			bb = 64
		case 64:
			bb = 65
		case 65:
			bb = 66
		case 66:
			bb = 67
		case 67:
			bb = 68
		case 68:
			bb = 69
		case 69:
			bb = 70
		case 70:
			bb = 71
		case 71:
			bb = 72
		case 72:
			bb = 73
		case 73:
			bb = 74
		case 74:
			bb = 75
		case 75:
			bb = 76
		case 76:
			d.DTWrite32(a2+4, 0)
			d.DTWrite32(a2+8, 3)
			d.DTWrite32(a2+12, 1)
			d.DTWrite32(a2+16, 1)
			return 0
		case 77:
			d.DTWrite32(a2+4, 0)
			d.DTWrite32(a2+12, 0)
			d.DTWrite32(a2+8, 6)
			d.DTWrite32(a2+16, 1)
			result = 0
			bb = 62
		case 78:
			bb = 79
		case 79:
			d.DTWrite32(a2+4, 0)
			d.DTWrite32(a2+8, 5)
			d.DTWrite32(a2+12, 1)
			d.DTWrite32(a2+16, 1)
			result = 0
			bb = 62
		case 80:
			d.DTWrite32(a2+4, 0)
			d.DTWrite32(a2+8, 3)
			d.DTWrite32(a2+12, 2)
			d.DTWrite32(a2+16, 1)
			result = 0
			bb = 62
		case 81:
			d.DTWrite32(a2+4, 0)
			d.DTWrite32(a2+8, 3)
			d.DTWrite32(a2+12, 3)
			d.DTWrite32(a2+16, 1)
			result = 0
			bb = 62
		case 82:
			d.DTWrite32(a2+4, 0)
			d.DTWrite32(a2+8, 3)
			d.DTWrite32(a2+12, 5)
			d.DTWrite32(a2+16, 1)
			result = 0
			bb = 62
		case 83:
			d.DTWrite32(a2+4, 0)
			d.DTWrite32(a2+8, 5)
			d.DTWrite32(a2+12, 2)
			d.DTWrite32(a2+16, 1)
			result = 0
			bb = 62
		case 84:
			d.DTWrite32(a2+4, 0)
			d.DTWrite32(a2+12, 0)
			d.DTWrite32(a2+8, 7)
			d.DTWrite32(a2+16, 1)
			result = 0
			bb = 62
		case 85:
			d.DTWrite32(a2+4, 0)
			d.DTWrite32(a2+12, 0)
			d.DTWrite32(a2+8, 8)
			d.DTWrite32(a2+16, 1)
			result = 0
			bb = 62
		case 86:
			d.DTWrite32(a2+4, 0)
			d.DTWrite32(a2+16, 0)
			d.DTWrite32(a2+8, 3)
			d.DTWrite32(a2+12, 8)
			result = 0
			bb = 62
		case 87:
			d.DTWrite32(a2+4, 0)
			d.DTWrite32(a2+8, 0)
			d.DTWrite32(a2+16, 0)
			d.DTWrite32(a2+12, 8)
			result = 0
			bb = 62
		case 88:
			d.DTWrite32(a2+4, 0)
			d.DTWrite32(a2+8, 0)
			d.DTWrite32(a2+12, 3)
			d.DTWrite32(a2+16, 1)
			result = 0
			bb = 62
		case 89:
			d.DTWrite32(a2+4, 0)
			d.DTWrite32(a2+8, 3)
			d.DTWrite32(a2+12, 8)
			d.DTWrite32(a2+16, 1)
			result = 0
			bb = 62
		case 90:
			d.DTWrite32(a2+4, 0)
			d.DTWrite32(a2+8, 0)
			d.DTWrite32(a2+12, 4)
			d.DTWrite32(a2+16, 1)
			result = 0
			bb = 62
		case 91:
			bb = 92
		case 92:
			d.DTWrite32(a2+4, 0)
			d.DTWrite32(a2+8, 1)
			d.DTWrite32(a2+12, 1)
			d.DTWrite32(a2+16, 1)
			result = 0
			bb = 62
		case 93:
			return 0
		case 94:
			bb = 77
		case 95:
			bb = 78
		case 96:
			bb = 80
		case 97:
			bb = 81
		case 98:
			bb = 82
		case 99:
			bb = 83
		case 100:
			bb = 84
		case 101:
			bb = 85
		case 102:
			bb = 86
		case 103:
			bb = 87
		case 104:
			bb = 88
		case 105:
			bb = 89
		case 106:
			bb = 90
		case 107:
			bb = 91
		case 108:
			bb = 93
		case 109:
			bb = 62
		case 110:
			return 0
		default:
			panic("dt00: unreachable basic block")
		}
	}
}

// DT04900_F10006940 is sub_10006940 (412 bytes).
//
// Reads one of the 49 per-map fields selected by a4/a5/a3 into a2.
func (d *DTRuntime) DT04900_F10006940(this uint32, a2 uint32, a3, a4, a5, a6 int32) int32 {
	result := int32(0)
	bb := uint32(0)
	for {
		switch bb {
		case 0:
			switch a4 {
			case 0:
				bb = 2
			case 1:
				bb = 3
			case 2:
				bb = 4
			case 3:
				bb = 5
			case 4:
				bb = 6
			case 5:
				bb = 7
			case 6:
				bb = 8
			case 7:
				bb = 9
			case 8:
				bb = 10
			case 9:
				bb = 11
			default:
				bb = 12
			}
		case 1:
			return result
		case 2:
			d.DTWrite32(a2, d.DTRead32(this+uint32(a5+3+a3)*4))
			result = 0
			bb = 1
		case 3:
			d.DTWrite32(a2, d.DTRead32(this+uint32(a5+12)*4))
			result = 0
			bb = 1
		case 4:
			result = a3
			d.DTWrite32(a2, d.DTRead32(this+uint32(a3+3+a5)*4))
			if a3 != 0 {
				bb = 15
			} else {
				bb = 17
			}
		case 5:
			result = 0
			d.DTWrite32(a2, d.DTRead32(this+uint32(a5+27)*4))
			bb = 1
		case 6:
			result = 0
			d.DTWrite32(a2, d.DTRead32(this+uint32(a5+36)*4))
			bb = 1
		case 7:
			result = 0
			d.DTWrite32(a2, d.DTRead32(this+uint32(a5+42)*4))
			bb = 1
		case 8:
			d.DTWrite32(a2, d.DTRead32(this+180))
			result = 0
			bb = 1
		case 9:
			d.DTWrite32(a2, d.DTRead32(this+184))
			result = 0
			bb = 1
		case 10:
			result = 0
			d.DTWrite32(a2, d.DTRead32(this+188))
			bb = 1
		case 11:
			d.DTWrite32(a2, d.DTRead32(this+44))
			bb = 20
		case 12:
			bb = 20
		case 13:
			bb = 3
		case 14:
			bb = 4
		case 15:
			if a5-a3 < 2 {
				bb = 18
			} else {
				bb = 19
			}
		case 16:
			bb = 1
		case 17:
			d.DTWrite32(a2, d.DTRead32(this+uint32(a5+18)*4))
			bb = 16
		case 18:
			bb = 20
		case 19:
			switch a5 {
			case 3:
				bb = 23
			case 4:
				bb = 24
			case 5:
				bb = 25
			default:
				bb = 26
			}
		case 20:
			result = 0
			bb = 1
		case 21:
			bb = 19
		case 22:
			bb = 16
		case 23:
			if a3 != 1 {
				bb = 27
			} else {
				bb = 28
			}
		case 24:
			if a3 == 1 {
				bb = 31
			} else {
				bb = 33
			}
		case 25:
			switch a3 {
			case 1:
				bb = 39
			case 2:
				bb = 40
			case 3:
				bb = 41
			default:
				bb = 42
			}
		case 26:
			bb = 20
		case 27:
			bb = 20
		case 28:
			d.DTWrite32(a2, d.DTRead32(this+192))
			result = 0
			bb = 22
		case 29:
			bb = 28
		case 30:
			bb = 24
		case 31:
			d.DTWrite32(a2, d.DTRead32(this+196))
			result = 0
			bb = 32
		case 32:
			bb = 22
		case 33:
			if a3 != 2 {
				bb = 34
			} else {
				bb = 35
			}
		case 34:
			bb = 20
		case 35:
			d.DTWrite32(a2, d.DTRead32(this+200))
			result = 0
			bb = 32
		case 36:
			bb = 35
		case 37:
			bb = 25
		case 38:
			bb = 22
		case 39:
			d.DTWrite32(a2, d.DTRead32(this+204))
			result = 0
			bb = 38
		case 40:
			d.DTWrite32(a2, d.DTRead32(this+208))
			result = 0
			bb = 38
		case 41:
			d.DTWrite32(a2, d.DTRead32(this+212))
			result = 0
			bb = 38
		case 42:
			bb = 20
		case 43:
			bb = 40
		case 44:
			bb = 41
		case 45:
			bb = 42
		case 46:
			bb = 38
		case 47:
			bb = 26
		case 48:
			bb = 22
		case 49:
			bb = 5
		case 50:
			bb = 6
		case 51:
			bb = 7
		case 52:
			bb = 8
		case 53:
			bb = 9
		case 54:
			bb = 10
		case 55:
			bb = 11
		case 56:
			bb = 12
		case 57:
			bb = 1
		case 58:
			return 0
		default:
			panic("dt00: unreachable basic block")
		}
	}
}

// DT04900_F10006b10 is sub_10006b10 (78 bytes).
func (d *DTRuntime) DT04900_F10006b10(this uint32, a2 int32, a3 uint32) int32 {
	result := int32(0)
	bb := uint32(0)
	for {
		switch bb {
		case 0:
			switch int32(d.DTRead32(uint32(int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this)))+16))) + 4*a2 + 7792))) {
			case 0:
				bb = 2
			case 1:
				bb = 3
			case 2:
				bb = 4
			case 4:
				bb = 5
			case 3:
				bb = 6
			default:
				bb = 7
			}
		case 1:
			return result
		case 2:
			result = 0
			d.DTWrite8(a3, 1)
			bb = 1
		case 3:
			d.DTWrite8(a3, 0)
			result = 0
			bb = 1
		case 4:
			bb = 5
		case 5:
			d.DTWrite8(a3, 0)
			bb = 10
		case 6:
			result = 0
			d.DTWrite8(a3, 0)
			bb = 1
		case 7:
			bb = 10
		case 8:
			bb = 3
		case 9:
			bb = 4
		case 10:
			result = 0
			bb = 1
		case 11:
			bb = 6
		case 12:
			bb = 7
		case 13:
			bb = 1
		case 14:
			return 0
		default:
			panic("dt00: unreachable basic block")
		}
	}
}

// DT04900_F10006b80 is sub_10006b80 (78 bytes).
func (d *DTRuntime) DT04900_F10006b80(this uint32, a2 int32, a3 uint32) int32 {
	result := int32(0)
	bb := uint32(0)
	for {
		switch bb {
		case 0:
			switch int32(d.DTRead32(uint32(int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this)))+16))) + 4*a2 + 7792))) {
			case 0:
				bb = 2
			case 3:
				bb = 3
			case 1:
				bb = 4
			case 2:
				bb = 5
			case 4:
				bb = 6
			default:
				bb = 7
			}
		case 1:
			return result
		case 2:
			bb = 3
		case 3:
			result = 0
			d.DTWrite8(a3, 0)
			bb = 1
		case 4:
			d.DTWrite8(a3, 0)
			result = 0
			bb = 1
		case 5:
			result = 0
			d.DTWrite8(a3, 0)
			bb = 1
		case 6:
			d.DTWrite8(a3, 1)
			bb = 11
		case 7:
			bb = 11
		case 8:
			bb = 4
		case 9:
			bb = 5
		case 10:
			bb = 6
		case 11:
			result = 0
			bb = 1
		case 12:
			bb = 7
		case 13:
			bb = 1
		case 14:
			return 0
		default:
			panic("dt00: unreachable basic block")
		}
	}
}

// DT04900_F10006bf0 is sub_10006bf0 (135 bytes).
func (d *DTRuntime) DT04900_F10006bf0(this uint32, a2 int32, a3, a4 uint32) int32 {
	d.DTWrite8(a3, 0)
	if d.dt04900FieldKind(this, a2, 7600) == 6 {
		d.DTWrite8(a3, 1)
	}
	d.DTWrite8(a4, 0)
	if d.dt04900FieldKind(this, a2, 7604) == 6 {
		d.DTWrite8(a4, 1)
	}
	return 0
}

// DT04900_F10006c80 is sub_10006c80 (135 bytes).
func (d *DTRuntime) DT04900_F10006c80(this uint32, a2 int32, a3, a4 uint32) int32 {
	d.DTWrite8(a3, 0)
	if d.dt04900FieldKind(this, a2, 7600) == 8 {
		d.DTWrite8(a3, 1)
	}
	d.DTWrite8(a4, 0)
	if d.dt04900FieldKind(this, a2, 7604) == 8 {
		d.DTWrite8(a4, 1)
	}
	return 0
}

// DT04900_F10006d10 is sub_10006d10 (281 bytes).
func (d *DTRuntime) DT04900_F10006d10(this uint32, a2 int32, a3, a4 uint32) int32 {
	v9 := d.dt04900FieldKind(this, a2, 7600) == 7
	v10 := d.dt04900FieldKind(this, a2, 7604) == 7
	v11 := d.dt04900FieldKind(this, a2, 7600) == 8
	v7 := d.dt04900FieldKind(this, a2, 7604) == 8
	d.DTWrite8(a3, 0)
	d.DTWrite8(a4, 0)
	if v9 || v11 {
		d.DTWrite8(a3, 1)
	}
	if v10 || v7 {
		d.DTWrite8(a4, 1)
	}
	return 0
}

// DT04900_F10006e30 is sub_10006e30 (135 bytes).
func (d *DTRuntime) DT04900_F10006e30(this uint32, a2 int32, a3, a4 uint32) int32 {
	d.DTWrite8(a3, 0)
	if d.dt04900FieldKind(this, a2, 7600) == 9 {
		d.DTWrite8(a3, 1)
	}
	d.DTWrite8(a4, 0)
	if d.dt04900FieldKind(this, a2, 7604) == 9 {
		d.DTWrite8(a4, 1)
	}
	return 0
}

// DT04900_F10006ec0 is sub_10006ec0 (135 bytes).
func (d *DTRuntime) DT04900_F10006ec0(this uint32, a2 int32, a3, a4 uint32) int32 {
	d.DTWrite8(a3, 0)
	if d.dt04900FieldKind(this, a2, 7600) == 11 {
		d.DTWrite8(a3, 1)
	}
	d.DTWrite8(a4, 0)
	if d.dt04900FieldKind(this, a2, 7604) == 11 {
		d.DTWrite8(a4, 1)
	}
	return 0
}

// DT04900_F10006f50 is sub_10006f50 (281 bytes).
func (d *DTRuntime) DT04900_F10006f50(this uint32, a2 int32, a3, a4 uint32) int32 {
	v9 := d.dt04900FieldKind(this, a2, 7600) == 12
	v10 := d.dt04900FieldKind(this, a2, 7604) == 12
	v11 := d.dt04900FieldKind(this, a2, 7600) == 13
	v7 := d.dt04900FieldKind(this, a2, 7604) == 13
	d.DTWrite8(a3, 0)
	d.DTWrite8(a4, 0)
	if v9 || v11 {
		d.DTWrite8(a3, 1)
	}
	if v10 || v7 {
		d.DTWrite8(a4, 1)
	}
	return 0
}

// DT04900_F10007070 is sub_10007070 (75 bytes).
func (d *DTRuntime) DT04900_F10007070(this uint32, a2 int32, a3 uint32) int32 {
	d.DTWrite8(a3, 0)
	if d.dt04900FieldKind(this, a2, 7604) == 14 {
		d.DTWrite8(a3, 1)
	}
	return 0
}

// DT04900_F100070c0 is sub_100070c0 (95 bytes).
func (d *DTRuntime) DT04900_F100070c0(this uint32, a2 int32, a3, a4 uint32) int32 {
	d.DTWrite8(a3, 0)
	if d.dt04900FieldKind(this, a2, 7624) == 1714 {
		d.DTWrite8(a3, 1)
	}
	d.DTWrite8(a4, 0)
	if d.dt04900FieldKind(this, a2, 7628) == 1714 {
		d.DTWrite8(a4, 1)
	}
	return 0
}

// DT04900_F10007120 is sub_10007120 (95 bytes).
func (d *DTRuntime) DT04900_F10007120(this uint32, a2 int32, a3, a4 uint32) int32 {
	d.DTWrite8(a3, 0)
	if d.dt04900FieldKind(this, a2, 7624) == 1715 {
		d.DTWrite8(a3, 1)
	}
	d.DTWrite8(a4, 0)
	if d.dt04900FieldKind(this, a2, 7628) == 1715 {
		d.DTWrite8(a4, 1)
	}
	return 0
}

// DT04900_F10007180 is sub_10007180 (95 bytes).
func (d *DTRuntime) DT04900_F10007180(this uint32, a2 int32, a3, a4 uint32) int32 {
	d.DTWrite8(a3, 0)
	if d.dt04900FieldKind(this, a2, 7624) == 1716 {
		d.DTWrite8(a3, 1)
	}
	d.DTWrite8(a4, 0)
	if d.dt04900FieldKind(this, a2, 7628) == 1716 {
		d.DTWrite8(a4, 1)
	}
	return 0
}

// DT04900_F100071e0 is sub_100071e0 (95 bytes).
func (d *DTRuntime) DT04900_F100071e0(this uint32, a2 int32, a3, a4 uint32) int32 {
	d.DTWrite8(a3, 0)
	if d.dt04900FieldKind(this, a2, 7624) == 1717 {
		d.DTWrite8(a3, 1)
	}
	d.DTWrite8(a4, 0)
	if d.dt04900FieldKind(this, a2, 7628) == 1717 {
		d.DTWrite8(a4, 1)
	}
	return 0
}
