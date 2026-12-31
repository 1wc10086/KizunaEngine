package vm

// The DT00 battle dispatcher uses these movement and targeting routines
// through addresses recorded in the script. Keep its frame offsets and
// branch labels in sync with f20450.rs so the surrounding DLL emulation
// sees the same integer state after each native call.

func init() {
	DTRegisterMethod(0x10020450, func(d *DTRuntime, call DTContext) {
		d.dt10020450(call.This, uint32(call.A2))
	})
	DTRegisterMethod(0x100208f0, func(d *DTRuntime, call DTContext) {
		d.dt100208f0(call.This, uint32(call.A2))
	})
	DTRegisterMethod(0x10020920, func(d *DTRuntime, call DTContext) {
		d.dt10020920(call.This, uint32(call.A2))
	})
	DTRegisterMethod(0x10020950, func(d *DTRuntime, call DTContext) {
		d.dt10020950(call.This, uint32(call.A2))
	})
	DTRegisterMethod(0x10020980, func(d *DTRuntime, call DTContext) {
		d.dt10020980(call.This, uint32(call.A2))
	})
	DTRegisterMethod(0x10020da0, func(d *DTRuntime, call DTContext) {
		d.dt10020da0(call.This, uint32(call.A2))
	})
	DTRegisterMethod(0x10021240, func(d *DTRuntime, call DTContext) {
		d.dt10021240(call.This, uint32(call.A2))
	})
	DTRegisterMethod(0x10021270, func(d *DTRuntime, call DTContext) {
		d.dt10021270(call.This, uint32(call.A2))
	})
}

func (d *DTRuntime) dt10020450(this uint32, a2 uint32) int32 {
	fp := d.DTEnter(1680)
	defer d.DTLeave(1680)
	return d.dt10020450_body(fp, this, a2)
}

func (d *DTRuntime) dt10020450_body(fp uint32, this uint32, a2 uint32) int32 {
	var v2 uint32
	var v3 int32
	var v4 uint32
	var v5 int32
	var v6 uint32
	var v7 int32
	var v8 int32
	var v9 uint32
	var v10 uint32
	var v11 bool
	var v12 int32
	var v13 uint32
	var v14 uint32
	var v15 int32
	var v16 int32
	var v17 int32
	var v18 int32
	var v19 int32
	var v20 int32
	var v21 int32
	var v22 int32
	var v23 uint32
	var v24 uint32
	var v25 int32
	var v26 int32
	var v27 int32
	var v28 int32
	var v29 int32
	var v30 int32
	var v31 uint32
	var v32 int32
	var v33 int32
	var nextBlock uint32
	for {
		switch nextBlock {
		case 0:
			v2 = d.DTRead32(d.DTRead32(this))
			d.DTWrite32(fp + 8, 20)
			v3 = int32(d.DTRead32(v2 + 12))
			d.DTWrite32(fp + 24, d.DTRead32(v2 + 20))
			d.DTWrite32(fp + 52, d.DTRead32(v2 + 28))
			d.DTWrite32(fp + 40, d.DTRead32(d.DTRead32(fp + 52) + 1388))
			d.DTWrite32(fp + 28, d.DTRead32(uint32(v3 + 716 * int32(d.DTRead32(fp + 40)) + 384)))
			d.DTWrite32(fp + 20, d.DTRead32(uint32(v3 + 716 * int32(d.DTRead32(fp + 40)) + 380)))
			d.DTWrite32(fp + 44, d.DTRead32(uint32(v3 + 716 * int32(d.DTRead32(fp + 40)) + 388)))
			d.DTWrite32(fp + 36, d.DTRead32(this + 228))
			d.DTWrite32(fp + 12, d.DTRead32(d.DTRead32(fp + 36)))
			d.DTWrite32(fp + 56, d.DTRead32(d.DTRead32(fp + 36) + 4))
			d.DTWrite32(fp + 48, d.DTRead32(d.DTRead32(fp + 36) + 8))
			d.DTWrite32(fp + 64, d.DTRead32(d.DTRead32(fp + 36) + 12))
			d.DTWrite32(fp + 16, d.DTRead32(fp + 36) + 16)
			d.DTWrite32(fp + 60, uint32(int32(d.DTRead32(fp + 20)) + 20 * int32(d.DTRead32(fp + 28))))
			d.DTMemset(fp + 68, 0, 1600)
			v4 = uint32(v3 + 3600)
			d.DTWrite32(fp + 4, uint32(v3 + 3600))
			nextBlock = 1
		case 1:
			if int32(d.DTRead32(v4)) == 1 && int32(d.DTRead32(v4 + 116)) != 99 {
				nextBlock = 4
			} else {
				nextBlock = 5
			}
		case 2:
			if !v11 {
				nextBlock = 1
			} else {
				nextBlock = 3
			}
		case 3:
			v12 = 0
			d.DTWrite32(fp + 16, 1)
			d.DTWrite32(fp + 4, 9999)
			d.DTWrite32(fp + 8, 9999)
			d.DTWrite32(fp + 12, 0)
			d.DTWrite32(fp + 0, fp + 68)
			nextBlock = 18
		case 4:
			v5 = int32(d.DTRead32(fp + 12)) + int32(d.DTRead32(v4 + 124))
			v6 = d.DTRead32(fp + 16)
			v7 = int32(d.DTRead32(fp + 56)) + int32(d.DTRead32(v4 + 128))
			v8 = int32(d.DTRead32(fp + 48)) + v5
			if v7 < v7 + int32(d.DTRead32(fp + 64)) {
				nextBlock = 6
			} else {
				nextBlock = 7
			}
		case 5:
			v4 = v4 + 156
			v11 = int32(d.DTRead32(fp + 8)) == 1
			d.DTWrite32(fp + 4, v4)
			d.DTWrite32(fp + 8, uint32(int32(d.DTRead32(fp + 8)) - 1))
			nextBlock = 2
		case 6:
			v9 = uint32(20 * v7)
			d.DTWrite32(fp + 0, d.DTRead32(fp + 64))
			nextBlock = 8
		case 7:
			nextBlock = 5
		case 8:
			v10 = uint32(v5)
			if v5 < v8 {
				nextBlock = 11
			} else {
				nextBlock = 12
			}
		case 9:
			if int32(d.DTRead32(fp + 0)) != 0 {
				nextBlock = 8
			} else {
				nextBlock = 10
			}
		case 10:
			nextBlock = 7
		case 11:
			nextBlock = 13
		case 12:
			v9 = v9 + 20
			d.DTWrite32(fp + 0, uint32(int32(d.DTRead32(fp + 0)) - 1))
			nextBlock = 9
		case 13:
			if int32(d.DTRead32(v6)) != 0 && v9 < 400 && v10 < 20 {
				nextBlock = 16
			} else {
				nextBlock = 17
			}
		case 14:
			if int32(v10) < v8 {
				nextBlock = 13
			} else {
				nextBlock = 15
			}
		case 15:
			v4 = d.DTRead32(fp + 4)
			nextBlock = 12
		case 16:
			d.DTWrite32(fp + 68 + (v9 + v10) * 4, uint32(int32(d.DTRead32(fp + 68 + (v9 + v10) * 4)) + int32(d.DTRead32(v6))))
			nextBlock = 17
		case 17:
			v6 = v6 + 4
			v10 = v10 + 1
			nextBlock = 14
		case 18:
			v13 = uint32(dt123c0Abs(v12 % 20 - int32(d.DTRead32(fp + 20))))
			v14 = uint32(dt123c0Abs(v12 / 20 - int32(d.DTRead32(fp + 28))))
			v15 = int32(v14 + v13)
			v16 = dt123c0Abs(int32(v13 - v14))
			if int32(d.DTRead32(fp + 16)) < int32(d.DTRead32(d.DTRead32(fp + 0))) {
				nextBlock = 21
			} else {
				nextBlock = 22
			}
		case 19:
			if v12 < 400 {
				nextBlock = 18
			} else {
				nextBlock = 20
			}
		case 20:
			d.DTWrite32(fp + 8, uint32(int32(d.DTRead32(fp + 12)) % 20))
			d.DTWrite32(fp + 4, uint32(int32(d.DTRead32(fp + 12)) / 20))
			d.DT04900_F10006940(this, fp + 36, 0, 0, 2, 1)
			v17 = int32(d.DTRead32(fp + 24))
			v18 = int32(d.DTRead32(d.DTRead32(fp + 36) + 12))
			v19 = int32(d.DTRead32(d.DTRead32(fp + 36))) + int32(d.DTRead32(fp + 12)) % 20
			d.DTWrite32(fp + 0, d.DTRead32(fp + 36) + 16)
			v20 = int32(d.DTRead32(d.DTRead32(fp + 36) + 4)) + int32(d.DTRead32(fp + 12)) / 20
			v21 = int32(d.DTRead32(d.DTRead32(fp + 36) + 8)) + v19
			d.DTWrite32(uint32(int32(d.DTRead32(fp + 24)) + 7400), 0)
			d.DTWrite32(fp + 24, uint32(v21))
			v22 = v20 + v18
			if v20 < v20 + v18 {
				nextBlock = 35
			} else {
				nextBlock = 36
			}
		case 21:
			d.DTWrite32(fp + 16, d.DTRead32(d.DTRead32(fp + 0)))
			d.DTWrite32(fp + 4, v14 + v13)
			nextBlock = 23
		case 22:
			if int32(d.DTRead32(fp + 16)) != int32(d.DTRead32(d.DTRead32(fp + 0))) {
				nextBlock = 26
			} else {
				nextBlock = 27
			}
		case 23:
			d.DTWrite32(fp + 8, uint32(v16))
			d.DTWrite32(fp + 12, uint32(v12))
			nextBlock = 24
		case 24:
			v12 = v12 + 1
			d.DTWrite32(fp + 0, d.DTRead32(fp + 0) + 4)
			nextBlock = 19
		case 25:
			nextBlock = 22
		case 26:
			nextBlock = 24
		case 27:
			if v15 < int32(d.DTRead32(fp + 4)) {
				nextBlock = 29
			} else {
				nextBlock = 30
			}
		case 28:
			nextBlock = 27
		case 29:
			d.DTWrite32(fp + 4, v14 + v13)
			nextBlock = 23
		case 30:
			if v15 == int32(d.DTRead32(fp + 4)) && v16 < int32(d.DTRead32(fp + 8)) {
				nextBlock = 32
			} else {
				nextBlock = 33
			}
		case 31:
			nextBlock = 30
		case 32:
			nextBlock = 23
		case 33:
			nextBlock = 24
		case 34:
			nextBlock = 33
		case 35:
			v23 = uint32(20 * v20)
			d.DTWrite32(fp + 16, uint32(v22 - v20))
			nextBlock = 37
		case 36:
			v26 = int32(d.DTRead32(fp + 4)) - int32(d.DTRead32(fp + 28))
			v27 = int32(d.DTRead32(fp + 8)) - int32(d.DTRead32(fp + 20))
			v28 = int32(d.DTRead32(fp + 44))
			v29 = dt123c0Abs(int32(d.DTRead32(fp + 4)) - int32(d.DTRead32(fp + 28)))
			v30 = dt123c0Abs(int32(d.DTRead32(fp + 8)) - int32(d.DTRead32(fp + 20)))
			if v30 == v29 {
				nextBlock = 51
			} else {
				nextBlock = 53
			}
		case 37:
			v24 = uint32(v19)
			if v19 < v21 {
				nextBlock = 40
			} else {
				nextBlock = 41
			}
		case 38:
			if int32(d.DTRead32(fp + 16)) != 0 {
				nextBlock = 37
			} else {
				nextBlock = 39
			}
		case 39:
			nextBlock = 36
		case 40:
			nextBlock = 42
		case 41:
			v23 = v23 + 20
			d.DTWrite32(fp + 16, uint32(int32(d.DTRead32(fp + 16)) - 1))
			nextBlock = 38
		case 42:
			if int32(d.DTRead32(d.DTRead32(fp + 0))) != 0 {
				nextBlock = 45
			} else {
				nextBlock = 46
			}
		case 43:
			if int32(v24) < int32(d.DTRead32(fp + 24)) {
				nextBlock = 42
			} else {
				nextBlock = 44
			}
		case 44:
			nextBlock = 41
		case 45:
			if v23 < 400 && v24 < 20 {
				nextBlock = 47
			} else {
				nextBlock = 48
			}
		case 46:
			v24 = v24 + 1
			d.DTWrite32(fp + 0, d.DTRead32(fp + 0) + 4)
			v21 = int32(d.DTRead32(fp + 24))
			nextBlock = 43
		case 47:
			{
				countAddress := uint32(v17 + 7400)
				count := int32(d.DTRead32(countAddress))
				d.DTWrite32(countAddress, uint32(count+1))
				a0 := uint32(v17 + 4*count + 6800)
				var a1 uint32
				a1 = v23 + v24 + 400
				d.DTWrite32(a0, a1)
			}
			v25 = int32(d.DTRead32(uint32(v17) + 4 * (v23 + v24) + 3200))
			if v25 > 4 {
				nextBlock = 49
			} else {
				nextBlock = 50
			}
		case 48:
			nextBlock = 46
		case 49:
			d.DT0A0A0_f_1000a0a0(this, int32(d.DTRead32(fp + 40)), v25 - 5, 67)
			nextBlock = 50
		case 50:
			nextBlock = 48
		case 51:
			if int32(d.DTRead32(fp + 44)) != 0 {
				nextBlock = 54
			} else {
				nextBlock = 56
			}
		case 52:
			v31 = d.DTRead32(fp + 52)
			d.DTWrite32(d.DTRead32(fp + 52) + 1544, d.DTRead32(fp + 20))
			d.DTWrite32(v31 + 1548, d.DTRead32(fp + 28))
			v32 = int32(d.DTRead32(fp + 60))
			d.DTWrite32(v31 + 1540, 1)
			d.DTWrite32(v31 + 1552, uint32(v32))
			d.DTWrite32(v31 + 1464, 1)
			v33 = int32(d.DTRead32(fp + 40))
			d.DTWrite32(v31 + 2324, d.DTRead32(fp + 8))
			d.DTWrite32(v31 + 1468, uint32(v33))
			d.DTWrite32(v31 + 1556, uint32(v28))
			d.DTWrite32(v31 + 1472, 12)
			d.DTWrite32(v31 + 1476, 0)
			d.DTWrite32(v31 + 2328, d.DTRead32(fp + 4))
			d.DTWrite32(v31 + 2332, d.DTRead32(fp + 12))
			d.DTWrite8(a2, 1)
			return 0
		case 53:
			if v30 >= v29 {
				nextBlock = 80
			} else {
				nextBlock = 82
			}
		case 54:
			var t2 int32
			t2 = int32(d.DTRead32(fp + 44))
			switch t2 {
			case 1:
				nextBlock = 58
			case 2:
				nextBlock = 59
			case 3:
				nextBlock = 60
			default:
				nextBlock = 61
			}
		case 55:
			nextBlock = 52
		case 56:
			if v26 <= 0 {
				nextBlock = 77
			} else {
				nextBlock = 78
			}
		case 57:
			nextBlock = 55
		case 58:
			if v27 >= 0 {
				nextBlock = 62
			} else {
				nextBlock = 63
			}
		case 59:
			if v26 >= 0 {
				nextBlock = 67
			} else {
				nextBlock = 68
			}
		case 60:
			if v27 <= 0 {
				nextBlock = 71
			} else {
				nextBlock = 72
			}
		case 61:
			nextBlock = 75
		case 62:
			nextBlock = 64
		case 63:
			if v26 >= 0 {
				v28 = 2
			} else {
				v28 = 0
			}
			nextBlock = 57
		case 64:
			if v28 == int32(d.DTRead32(fp + 44)) {
				nextBlock = 83
			} else {
				nextBlock = 84
			}
		case 65:
			nextBlock = 63
		case 66:
			nextBlock = 59
		case 67:
			nextBlock = 64
		case 68:
			if v27 >= 0 {
				v28 = 1
			} else {
				v28 = int32(d.DTRead32(fp + 44)) + 1
			}
			nextBlock = 57
		case 69:
			nextBlock = 68
		case 70:
			nextBlock = 60
		case 71:
			nextBlock = 64
		case 72:
			if v26 >= 0 {
				v28 = 2
			} else {
				v28 = 0
			}
			nextBlock = 57
		case 73:
			nextBlock = 72
		case 74:
			nextBlock = 61
		case 75:
			v28 = -1
			nextBlock = 84
		case 76:
			nextBlock = 57
		case 77:
			nextBlock = 64
		case 78:
			if v27 >= 0 {
				v28 = 1
			} else {
				v28 = 3
			}
			nextBlock = 55
		case 79:
			nextBlock = 78
		case 80:
			if v27 >= 0 {
				v28 = 1
			} else {
				v28 = 3
			}
			nextBlock = 81
		case 81:
			nextBlock = 64
		case 82:
			if v26 >= 0 {
				v28 = 2
			} else {
				v28 = 0
			}
			nextBlock = 81
		case 83:
			nextBlock = 75
		case 84:
			nextBlock = 52
		case 85:
			return 0
		default:
			panic("dt00: invalid control-flow state")
		}
	}
}

func (d *DTRuntime) dt100208f0(this uint32, a2 uint32) int32 {
	var v2 int32
	v2 = int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 28)))
	d.dt10020450(this, a2)
	d.DTWrite32(uint32(v2 + 1472), 12)
	d.DTWrite32(uint32(v2 + 1476), 3)
	return 0
}

func (d *DTRuntime) dt10020920(this uint32, a2 uint32) int32 {
	var v2 int32
	v2 = int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 28)))
	d.dt10020450(this, a2)
	d.DTWrite32(uint32(v2 + 1472), 14)
	d.DTWrite32(uint32(v2 + 1476), 1)
	return 0
}

func (d *DTRuntime) dt10020950(this uint32, a2 uint32) int32 {
	var v2 int32
	v2 = int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 28)))
	d.dt10020450(this, a2)
	d.DTWrite32(uint32(v2 + 1472), 14)
	d.DTWrite32(uint32(v2 + 1476), 3)
	return 0
}

func (d *DTRuntime) dt10020980(this uint32, a2 uint32) int32 {
	fp := d.DTEnter(1664)
	defer d.DTLeave(1664)
	return d.dt10020980_body(fp, this, a2)
}

func (d *DTRuntime) dt10020980_body(fp uint32, this uint32, a2 uint32) int32 {
	var v2 uint32
	var v3 int32
	var v4 uint32
	var v5 int32
	var v6 uint32
	var v7 uint32
	var v8 int32
	var v9 int32
	var v10 int32
	var v11 uint32
	var v12 uint32
	var v13 bool
	var v14 int32
	var v15 int32
	var v16 int32
	var v17 uint32
	var v18 int32
	var v19 int32
	var v20 int32
	var v21 int32
	var v22 int32
	var v23 int32
	var v24 int32
	var v25 uint32
	var v26 int32
	var v27 int32
	var v28 int32
	var v29 int32
	var v30 uint32
	var v31 int32
	var i int32
	var v33 int32
	var v34 int32
	var v35 int32
	var v36 int32
	var v37 int32
	var v38 int32
	var v40 int32
	var nextBlock uint32
	for {
		switch nextBlock {
		case 0:
			v2 = d.DTRead32(d.DTRead32(this))
			d.DTWrite32(fp + 20, 20)
			v3 = int32(d.DTRead32(v2 + 12))
			d.DTWrite32(fp + 60, d.DTRead32(v2 + 20))
			d.DTWrite32(fp + 48, d.DTRead32(v2 + 28))
			d.DTWrite32(fp + 24, d.DTRead32(d.DTRead32(fp + 48) + 1388))
			d.DTWrite32(fp + 12, d.DTRead32(uint32(v3 + 716 * int32(d.DTRead32(fp + 24)) + 380)))
			d.DTWrite32(fp + 8, d.DTRead32(uint32(v3 + 716 * int32(d.DTRead32(fp + 24)) + 384)))
			d.DTWrite32(fp + 40, d.DTRead32(uint32(v3 + 716 * int32(d.DTRead32(fp + 24)) + 388)))
			v4 = d.DTRead32(this + 224)
			v5 = int32(d.DTRead32(v4))
			v4 = v4 + 16
			d.DTWrite32(fp + 28, d.DTRead32(v4 - 12))
			d.DTWrite32(fp + 52, d.DTRead32(v4 - 8))
			d.DTWrite32(fp + 16, d.DTRead32(v4 - 4))
			d.DTWrite32(fp + 36, v4)
			v6 = uint32(v3 + 3600)
			d.DTMemset(fp + 64, 0, 1600)
			d.DTWrite32(fp + 4, uint32(v3 + 3600))
			nextBlock = 1
		case 1:
			if int32(d.DTRead32(v6)) == 1 && int32(d.DTRead32(v6 + 116)) != 99 {
				nextBlock = 4
			} else {
				nextBlock = 5
			}
		case 2:
			if !v13 {
				nextBlock = 1
			} else {
				nextBlock = 3
			}
		case 3:
			v14 = 0
			v15 = 0
			d.DTWrite32(fp + 0, 9999)
			v16 = 0
			v17 = fp + 64
			nextBlock = 18
		case 4:
			v7 = d.DTRead32(fp + 36)
			v8 = v5 + int32(d.DTRead32(v6 + 124))
			v9 = int32(d.DTRead32(fp + 28)) + int32(d.DTRead32(v6 + 128))
			v10 = v8 + int32(d.DTRead32(fp + 52))
			if v9 < v9 + int32(d.DTRead32(fp + 16)) {
				nextBlock = 6
			} else {
				nextBlock = 7
			}
		case 5:
			v6 = v6 + 156
			v13 = int32(d.DTRead32(fp + 20)) == 1
			d.DTWrite32(fp + 4, v6)
			d.DTWrite32(fp + 20, uint32(int32(d.DTRead32(fp + 20)) - 1))
			nextBlock = 2
		case 6:
			v11 = uint32(20 * v9)
			d.DTWrite32(fp + 0, d.DTRead32(fp + 16))
			nextBlock = 8
		case 7:
			nextBlock = 5
		case 8:
			v12 = uint32(v8)
			if v8 < v10 {
				nextBlock = 11
			} else {
				nextBlock = 12
			}
		case 9:
			if int32(d.DTRead32(fp + 0)) != 0 {
				nextBlock = 8
			} else {
				nextBlock = 10
			}
		case 10:
			nextBlock = 7
		case 11:
			nextBlock = 13
		case 12:
			v11 = v11 + 20
			d.DTWrite32(fp + 0, uint32(int32(d.DTRead32(fp + 0)) - 1))
			nextBlock = 9
		case 13:
			if int32(d.DTRead32(v7)) != 0 && v11 < 400 && v12 < 20 {
				nextBlock = 16
			} else {
				nextBlock = 17
			}
		case 14:
			if int32(v12) < v10 {
				nextBlock = 13
			} else {
				nextBlock = 15
			}
		case 15:
			v6 = d.DTRead32(fp + 4)
			nextBlock = 12
		case 16:
			d.DTWrite32(fp + 64 + (v11 + v12) * 4, uint32(int32(d.DTRead32(fp + 64 + (v11 + v12) * 4)) + int32(d.DTRead32(v7))))
			nextBlock = 17
		case 17:
			v7 = v7 + 4
			v12 = v12 + 1
			nextBlock = 14
		case 18:
			v18 = 0
			v19 = 20
			nextBlock = 21
		case 19:
			if v16 < 20 {
				nextBlock = 18
			} else {
				nextBlock = 20
			}
		case 20:
			d.DTWrite32(fp + 4, uint32(v15))
			if v15 >= 1 {
				nextBlock = 32
			} else {
				nextBlock = 34
			}
		case 21:
			position := v17
			v17 += 4
			v20 = int32(d.DTRead32(position))
			v18 = v18 + v20
			v19 = v19 - 1
			nextBlock = 22
		case 22:
			if v19 != 0 {
				nextBlock = 21
			} else {
				nextBlock = 23
			}
		case 23:
			v21 = dt123c0Abs(v16 - int32(d.DTRead32(fp + 8)))
			if v14 < v18 {
				nextBlock = 24
			} else {
				nextBlock = 25
			}
		case 24:
			v14 = v18
			nextBlock = 26
		case 25:
			if v14 == v18 && v21 < int32(d.DTRead32(fp + 0)) {
				nextBlock = 29
			} else {
				nextBlock = 30
			}
		case 26:
			d.DTWrite32(fp + 0, uint32(v21))
			v15 = v16
			nextBlock = 27
		case 27:
			v16 = v16 + 1
			nextBlock = 19
		case 28:
			nextBlock = 25
		case 29:
			nextBlock = 26
		case 30:
			nextBlock = 27
		case 31:
			nextBlock = 30
		case 32:
			if v15 > 18 {
				nextBlock = 35
			} else {
				nextBlock = 36
			}
		case 33:
			v22 = 0
			v23 = 0
			v24 = 9999
			d.DTWrite32(fp + 0, 0)
			v25 = fp + 64 + uint32(20 * int32(d.DTRead32(fp + 4))) * 4
			nextBlock = 37
		case 34:
			d.DTWrite32(fp + 4, 1)
			nextBlock = 33
		case 35:
			d.DTWrite32(fp + 4, 18)
			nextBlock = 36
		case 36:
			nextBlock = 33
		case 37:
			if 2 != 0 {
				nextBlock = 38
			} else {
				nextBlock = 39
			}
		case 38:
			v26 = dt123c0Abs(v23 - int32(d.DTRead32(fp + 12)))
			if v22 < int32(d.DTRead32(v25)) {
				nextBlock = 40
			} else {
				nextBlock = 41
			}
		case 39:
			v27 = int32(d.DTRead32(fp + 4))
			d.DTWrite32(uint32(int32(d.DTRead32(fp + 60)) + 7400), 0)
			v28 = int32(d.DTRead32(fp + 4)) - 1
			v29 = int32(d.DTRead32(fp + 4)) - 1 + 3
			if int32(d.DTRead32(fp + 4)) - 1 < v29 {
				nextBlock = 50
			} else {
				nextBlock = 51
			}
		case 40:
			v22 = int32(d.DTRead32(v25))
			nextBlock = 42
		case 41:
			if v22 == int32(d.DTRead32(v25)) && v26 < v24 {
				nextBlock = 44
			} else {
				nextBlock = 45
			}
		case 42:
			v24 = v26
			d.DTWrite32(fp + 0, uint32(v23))
			nextBlock = 45
		case 43:
			nextBlock = 41
		case 44:
			nextBlock = 42
		case 45:
			v23 = v23 + 1
			v25 = v25 + 4
			if v23 < 20 {
				nextBlock = 46
			} else {
				nextBlock = 47
			}
		case 46:
			nextBlock = 37
		case 47:
			nextBlock = 39
		case 48:
			nextBlock = 47
		case 49:
			nextBlock = 37
		case 50:
			v30 = uint32(20 * v28)
			v31 = v29 - v28
			nextBlock = 52
		case 51:
			v34 = v27 - int32(d.DTRead32(fp + 8))
			v35 = int32(d.DTRead32(fp + 0)) - int32(d.DTRead32(fp + 12))
			v36 = dt123c0Abs(v34)
			v37 = int32(d.DTRead32(fp + 40))
			v38 = dt123c0Abs(int32(d.DTRead32(fp + 0)) - int32(d.DTRead32(fp + 12)))
			if v38 == v36 {
				nextBlock = 63
			} else {
				nextBlock = 65
			}
		case 52:
			i = 0
			nextBlock = 55
		case 53:
			if v31 != 0 {
				nextBlock = 52
			} else {
				nextBlock = 54
			}
		case 54:
			v27 = int32(d.DTRead32(fp + 4))
			nextBlock = 51
		case 55:
			if i < 20 {
				nextBlock = 56
			} else {
				nextBlock = 58
			}
		case 56:
			if v30 < 400 && i >= 0 {
				nextBlock = 59
			} else {
				nextBlock = 60
			}
		case 57:
			i = i + 1
			nextBlock = 55
		case 58:
			v30 = v30 + 20
			v31 = v31 - 1
			nextBlock = 53
		case 59:
			{
				queue := int32(d.DTRead32(fp + 60))
				countAddress := uint32(queue + 7400)
				count := int32(d.DTRead32(countAddress))
				d.DTWrite32(countAddress, uint32(count+1))
				a0 := uint32(queue + 4*count + 6800)
				var a1 uint32
				a1 = v30 + uint32(i) + 400
				d.DTWrite32(a0, a1)
			}
			v33 = int32(d.DTRead32(d.DTRead32(fp + 60) + 4 * (v30 + uint32(i)) + 3200))
			if v33 > 4 {
				nextBlock = 61
			} else {
				nextBlock = 62
			}
		case 60:
			nextBlock = 57
		case 61:
			d.DT0A0A0_f_1000a0a0(this, int32(d.DTRead32(fp + 24)), v33 - 5, 71)
			nextBlock = 62
		case 62:
			nextBlock = 60
		case 63:
			if int32(d.DTRead32(fp + 40)) != 0 {
				nextBlock = 66
			} else {
				nextBlock = 68
			}
		case 64:
			d.DTWrite32(d.DTRead32(fp + 48) + 1544, d.DTRead32(fp + 12))
			d.DTWrite32(d.DTRead32(fp + 48) + 1548, d.DTRead32(fp + 8))
			d.DTWrite32(d.DTRead32(fp + 48) + 1540, 1)
			d.DTWrite32(d.DTRead32(fp + 48) + 1552, uint32(int32(d.DTRead32(fp + 12)) + 20 * int32(d.DTRead32(fp + 8))))
			d.DTWrite32(d.DTRead32(fp + 48) + 1464, 1)
			d.DTWrite32(d.DTRead32(fp + 48) + 2324, d.DTRead32(fp + 0))
			d.DTWrite32(d.DTRead32(fp + 48) + 1468, d.DTRead32(fp + 24))
			d.DTWrite32(d.DTRead32(fp + 48) + 1556, uint32(v37))
			d.DTWrite32(d.DTRead32(fp + 48) + 1472, 12)
			d.DTWrite32(d.DTRead32(fp + 48) + 1476, 2)
			d.DTWrite32(d.DTRead32(fp + 48) + 2328, d.DTRead32(fp + 4))
			d.DTWrite32(d.DTRead32(fp + 48) + 2332, uint32(int32(d.DTRead32(fp + 0)) + 20 * int32(d.DTRead32(fp + 4))))
			d.DTWrite8(a2, 1)
			return 0
		case 65:
			if v38 >= v36 {
				nextBlock = 92
			} else {
				nextBlock = 94
			}
		case 66:
			var t3 int32
			t3 = int32(d.DTRead32(fp + 40))
			switch t3 {
			case 1:
				nextBlock = 70
			case 2:
				nextBlock = 71
			case 3:
				nextBlock = 72
			default:
				nextBlock = 73
			}
		case 67:
			nextBlock = 64
		case 68:
			if v34 <= 0 {
				nextBlock = 89
			} else {
				nextBlock = 90
			}
		case 69:
			nextBlock = 67
		case 70:
			if v35 >= 0 {
				nextBlock = 74
			} else {
				nextBlock = 75
			}
		case 71:
			if v34 >= 0 {
				nextBlock = 79
			} else {
				nextBlock = 80
			}
		case 72:
			if v35 <= 0 {
				nextBlock = 83
			} else {
				nextBlock = 84
			}
		case 73:
			nextBlock = 87
		case 74:
			nextBlock = 76
		case 75:
			if v34 >= 0 {
				v37 = 2
			} else {
				v37 = 0
			}
			nextBlock = 69
		case 76:
			if v37 == int32(d.DTRead32(fp + 40)) {
				nextBlock = 95
			} else {
				nextBlock = 96
			}
		case 77:
			nextBlock = 75
		case 78:
			nextBlock = 71
		case 79:
			nextBlock = 76
		case 80:
			if v35 >= 0 {
				v37 = 1
			} else {
				v37 = 3
			}
			nextBlock = 69
		case 81:
			nextBlock = 80
		case 82:
			nextBlock = 72
		case 83:
			nextBlock = 76
		case 84:
			v40 = sysMaxBool(v34 >= 0) - 1
			v40 = int32(uint32(v40) & 4294967040 | uint32(uint8(v40 & 254)) << 0)
			v37 = v40 + 2
			nextBlock = 69
		case 85:
			nextBlock = 84
		case 86:
			nextBlock = 73
		case 87:
			v37 = -1
			nextBlock = 96
		case 88:
			nextBlock = 69
		case 89:
			nextBlock = 76
		case 90:
			if v35 >= 0 {
				v37 = 1
			} else {
				v37 = 3
			}
			nextBlock = 67
		case 91:
			nextBlock = 90
		case 92:
			if v35 >= 0 {
				v37 = 1
			} else {
				v37 = 3
			}
			nextBlock = 93
		case 93:
			nextBlock = 76
		case 94:
			if v34 >= 0 {
				v37 = 2
			} else {
				v37 = 0
			}
			nextBlock = 93
		case 95:
			nextBlock = 87
		case 96:
			nextBlock = 64
		case 97:
			return 0
		default:
			panic("dt00: invalid control-flow state")
		}
	}
}

func (d *DTRuntime) dt10020da0(this uint32, a2 uint32) int32 {
	fp := d.DTEnter(1680)
	defer d.DTLeave(1680)
	return d.dt10020da0_body(fp, this, a2)
}

func (d *DTRuntime) dt10020da0_body(fp uint32, this uint32, a2 uint32) int32 {
	var v2 uint32
	var v3 int32
	var v4 uint32
	var v5 int32
	var v6 uint32
	var v7 int32
	var v8 int32
	var v9 uint32
	var v10 uint32
	var v11 bool
	var v12 int32
	var v13 uint32
	var v14 uint32
	var v15 int32
	var v16 int32
	var v17 int32
	var v18 int32
	var v19 int32
	var v20 int32
	var v21 int32
	var v22 int32
	var v23 uint32
	var v24 uint32
	var v25 int32
	var v26 int32
	var v27 int32
	var v28 int32
	var v29 int32
	var v30 int32
	var v31 uint32
	var v32 int32
	var v33 int32
	var nextBlock uint32
	for {
		switch nextBlock {
		case 0:
			v2 = d.DTRead32(d.DTRead32(this))
			d.DTWrite32(fp + 8, 20)
			v3 = int32(d.DTRead32(v2 + 12))
			d.DTWrite32(fp + 24, d.DTRead32(v2 + 20))
			d.DTWrite32(fp + 52, d.DTRead32(v2 + 28))
			d.DTWrite32(fp + 40, d.DTRead32(d.DTRead32(fp + 52) + 1388))
			d.DTWrite32(fp + 28, d.DTRead32(uint32(v3 + 716 * int32(d.DTRead32(fp + 40)) + 384)))
			d.DTWrite32(fp + 20, d.DTRead32(uint32(v3 + 716 * int32(d.DTRead32(fp + 40)) + 380)))
			d.DTWrite32(fp + 44, d.DTRead32(uint32(v3 + 716 * int32(d.DTRead32(fp + 40)) + 388)))
			d.DTWrite32(fp + 36, d.DTRead32(this + 236))
			d.DTWrite32(fp + 12, d.DTRead32(d.DTRead32(fp + 36)))
			d.DTWrite32(fp + 56, d.DTRead32(d.DTRead32(fp + 36) + 4))
			d.DTWrite32(fp + 48, d.DTRead32(d.DTRead32(fp + 36) + 8))
			d.DTWrite32(fp + 64, d.DTRead32(d.DTRead32(fp + 36) + 12))
			d.DTWrite32(fp + 16, d.DTRead32(fp + 36) + 16)
			d.DTWrite32(fp + 60, uint32(int32(d.DTRead32(fp + 20)) + 20 * int32(d.DTRead32(fp + 28))))
			d.DTMemset(fp + 68, 0, 1600)
			v4 = uint32(v3 + 3600)
			d.DTWrite32(fp + 4, uint32(v3 + 3600))
			nextBlock = 1
		case 1:
			if int32(d.DTRead32(v4)) == 1 && int32(d.DTRead32(v4 + 116)) != 99 {
				nextBlock = 4
			} else {
				nextBlock = 5
			}
		case 2:
			if !v11 {
				nextBlock = 1
			} else {
				nextBlock = 3
			}
		case 3:
			v12 = 0
			d.DTWrite32(fp + 16, 1)
			d.DTWrite32(fp + 4, 9999)
			d.DTWrite32(fp + 8, 9999)
			d.DTWrite32(fp + 12, 0)
			d.DTWrite32(fp + 0, fp + 68)
			nextBlock = 18
		case 4:
			v5 = int32(d.DTRead32(fp + 12)) + int32(d.DTRead32(v4 + 124))
			v6 = d.DTRead32(fp + 16)
			v7 = int32(d.DTRead32(fp + 56)) + int32(d.DTRead32(v4 + 128))
			v8 = int32(d.DTRead32(fp + 48)) + v5
			if v7 < v7 + int32(d.DTRead32(fp + 64)) {
				nextBlock = 6
			} else {
				nextBlock = 7
			}
		case 5:
			v4 = v4 + 156
			v11 = int32(d.DTRead32(fp + 8)) == 1
			d.DTWrite32(fp + 4, v4)
			d.DTWrite32(fp + 8, uint32(int32(d.DTRead32(fp + 8)) - 1))
			nextBlock = 2
		case 6:
			v9 = uint32(20 * v7)
			d.DTWrite32(fp + 0, d.DTRead32(fp + 64))
			nextBlock = 8
		case 7:
			nextBlock = 5
		case 8:
			v10 = uint32(v5)
			if v5 < v8 {
				nextBlock = 11
			} else {
				nextBlock = 12
			}
		case 9:
			if int32(d.DTRead32(fp + 0)) != 0 {
				nextBlock = 8
			} else {
				nextBlock = 10
			}
		case 10:
			nextBlock = 7
		case 11:
			nextBlock = 13
		case 12:
			v9 = v9 + 20
			d.DTWrite32(fp + 0, uint32(int32(d.DTRead32(fp + 0)) - 1))
			nextBlock = 9
		case 13:
			if int32(d.DTRead32(v6)) != 0 && v9 < 400 && v10 < 20 {
				nextBlock = 16
			} else {
				nextBlock = 17
			}
		case 14:
			if int32(v10) < v8 {
				nextBlock = 13
			} else {
				nextBlock = 15
			}
		case 15:
			v4 = d.DTRead32(fp + 4)
			nextBlock = 12
		case 16:
			d.DTWrite32(fp + 68 + (v9 + v10) * 4, uint32(int32(d.DTRead32(fp + 68 + (v9 + v10) * 4)) + int32(d.DTRead32(v6))))
			nextBlock = 17
		case 17:
			v6 = v6 + 4
			v10 = v10 + 1
			nextBlock = 14
		case 18:
			v13 = uint32(dt123c0Abs(v12 % 20 - int32(d.DTRead32(fp + 20))))
			v14 = uint32(dt123c0Abs(v12 / 20 - int32(d.DTRead32(fp + 28))))
			v15 = int32(v14 + v13)
			v16 = dt123c0Abs(int32(v13 - v14))
			if int32(d.DTRead32(fp + 16)) < int32(d.DTRead32(d.DTRead32(fp + 0))) {
				nextBlock = 21
			} else {
				nextBlock = 22
			}
		case 19:
			if v12 < 400 {
				nextBlock = 18
			} else {
				nextBlock = 20
			}
		case 20:
			d.DTWrite32(fp + 8, uint32(int32(d.DTRead32(fp + 12)) % 20))
			d.DTWrite32(fp + 4, uint32(int32(d.DTRead32(fp + 12)) / 20))
			d.DT04900_F10006940(this, fp + 36, 0, 0, 4, 1)
			v17 = int32(d.DTRead32(fp + 24))
			v18 = int32(d.DTRead32(d.DTRead32(fp + 36) + 12))
			v19 = int32(d.DTRead32(d.DTRead32(fp + 36))) + int32(d.DTRead32(fp + 12)) % 20
			d.DTWrite32(fp + 0, d.DTRead32(fp + 36) + 16)
			v20 = int32(d.DTRead32(d.DTRead32(fp + 36) + 4)) + int32(d.DTRead32(fp + 12)) / 20
			v21 = int32(d.DTRead32(d.DTRead32(fp + 36) + 8)) + v19
			d.DTWrite32(uint32(int32(d.DTRead32(fp + 24)) + 7400), 0)
			d.DTWrite32(fp + 24, uint32(v21))
			v22 = v20 + v18
			if v20 < v20 + v18 {
				nextBlock = 35
			} else {
				nextBlock = 36
			}
		case 21:
			d.DTWrite32(fp + 16, d.DTRead32(d.DTRead32(fp + 0)))
			d.DTWrite32(fp + 4, v14 + v13)
			nextBlock = 23
		case 22:
			if int32(d.DTRead32(fp + 16)) != int32(d.DTRead32(d.DTRead32(fp + 0))) {
				nextBlock = 26
			} else {
				nextBlock = 27
			}
		case 23:
			d.DTWrite32(fp + 8, uint32(v16))
			d.DTWrite32(fp + 12, uint32(v12))
			nextBlock = 24
		case 24:
			v12 = v12 + 1
			d.DTWrite32(fp + 0, d.DTRead32(fp + 0) + 4)
			nextBlock = 19
		case 25:
			nextBlock = 22
		case 26:
			nextBlock = 24
		case 27:
			if v15 < int32(d.DTRead32(fp + 4)) {
				nextBlock = 29
			} else {
				nextBlock = 30
			}
		case 28:
			nextBlock = 27
		case 29:
			d.DTWrite32(fp + 4, v14 + v13)
			nextBlock = 23
		case 30:
			if v15 == int32(d.DTRead32(fp + 4)) && v16 < int32(d.DTRead32(fp + 8)) {
				nextBlock = 32
			} else {
				nextBlock = 33
			}
		case 31:
			nextBlock = 30
		case 32:
			nextBlock = 23
		case 33:
			nextBlock = 24
		case 34:
			nextBlock = 33
		case 35:
			v23 = uint32(20 * v20)
			d.DTWrite32(fp + 16, uint32(v22 - v20))
			nextBlock = 37
		case 36:
			v26 = int32(d.DTRead32(fp + 4)) - int32(d.DTRead32(fp + 28))
			v27 = int32(d.DTRead32(fp + 8)) - int32(d.DTRead32(fp + 20))
			v28 = int32(d.DTRead32(fp + 44))
			v29 = dt123c0Abs(int32(d.DTRead32(fp + 4)) - int32(d.DTRead32(fp + 28)))
			v30 = dt123c0Abs(int32(d.DTRead32(fp + 8)) - int32(d.DTRead32(fp + 20)))
			if v30 == v29 {
				nextBlock = 51
			} else {
				nextBlock = 53
			}
		case 37:
			v24 = uint32(v19)
			if v19 < v21 {
				nextBlock = 40
			} else {
				nextBlock = 41
			}
		case 38:
			if int32(d.DTRead32(fp + 16)) != 0 {
				nextBlock = 37
			} else {
				nextBlock = 39
			}
		case 39:
			nextBlock = 36
		case 40:
			nextBlock = 42
		case 41:
			v23 = v23 + 20
			d.DTWrite32(fp + 16, uint32(int32(d.DTRead32(fp + 16)) - 1))
			nextBlock = 38
		case 42:
			if int32(d.DTRead32(d.DTRead32(fp + 0))) != 0 {
				nextBlock = 45
			} else {
				nextBlock = 46
			}
		case 43:
			if int32(v24) < int32(d.DTRead32(fp + 24)) {
				nextBlock = 42
			} else {
				nextBlock = 44
			}
		case 44:
			nextBlock = 41
		case 45:
			if v23 < 400 && v24 < 20 {
				nextBlock = 47
			} else {
				nextBlock = 48
			}
		case 46:
			v24 = v24 + 1
			d.DTWrite32(fp + 0, d.DTRead32(fp + 0) + 4)
			v21 = int32(d.DTRead32(fp + 24))
			nextBlock = 43
		case 47:
			{
				countAddress := uint32(v17 + 7400)
				count := int32(d.DTRead32(countAddress))
				d.DTWrite32(countAddress, uint32(count+1))
				a0 := uint32(v17 + 4*count + 6800)
				var a1 uint32
				a1 = v23 + v24 + 400
				d.DTWrite32(a0, a1)
			}
			v25 = int32(d.DTRead32(uint32(v17) + 4 * (v23 + v24) + 3200))
			if v25 > 4 {
				nextBlock = 49
			} else {
				nextBlock = 50
			}
		case 48:
			nextBlock = 46
		case 49:
			d.DT0A0A0_f_1000a0a0(this, int32(d.DTRead32(fp + 40)), v25 - 5, 72)
			nextBlock = 50
		case 50:
			nextBlock = 48
		case 51:
			if int32(d.DTRead32(fp + 44)) != 0 {
				nextBlock = 54
			} else {
				nextBlock = 56
			}
		case 52:
			v31 = d.DTRead32(fp + 52)
			d.DTWrite32(d.DTRead32(fp + 52) + 1544, d.DTRead32(fp + 20))
			d.DTWrite32(v31 + 1548, d.DTRead32(fp + 28))
			v32 = int32(d.DTRead32(fp + 60))
			d.DTWrite32(v31 + 1540, 1)
			d.DTWrite32(v31 + 1552, uint32(v32))
			d.DTWrite32(v31 + 1464, 1)
			v33 = int32(d.DTRead32(fp + 40))
			d.DTWrite32(v31 + 2324, d.DTRead32(fp + 8))
			d.DTWrite32(v31 + 1468, uint32(v33))
			d.DTWrite32(v31 + 1556, uint32(v28))
			d.DTWrite32(v31 + 1472, 12)
			d.DTWrite32(v31 + 1476, 4)
			d.DTWrite32(v31 + 2328, d.DTRead32(fp + 4))
			d.DTWrite32(v31 + 2332, d.DTRead32(fp + 12))
			d.DTWrite8(a2, 1)
			return 0
		case 53:
			if v30 >= v29 {
				nextBlock = 80
			} else {
				nextBlock = 82
			}
		case 54:
			var t2 int32
			t2 = int32(d.DTRead32(fp + 44))
			switch t2 {
			case 1:
				nextBlock = 58
			case 2:
				nextBlock = 59
			case 3:
				nextBlock = 60
			default:
				nextBlock = 61
			}
		case 55:
			nextBlock = 52
		case 56:
			if v26 <= 0 {
				nextBlock = 77
			} else {
				nextBlock = 78
			}
		case 57:
			nextBlock = 55
		case 58:
			if v27 >= 0 {
				nextBlock = 62
			} else {
				nextBlock = 63
			}
		case 59:
			if v26 >= 0 {
				nextBlock = 67
			} else {
				nextBlock = 68
			}
		case 60:
			if v27 <= 0 {
				nextBlock = 71
			} else {
				nextBlock = 72
			}
		case 61:
			nextBlock = 75
		case 62:
			nextBlock = 64
		case 63:
			if v26 >= 0 {
				v28 = 2
			} else {
				v28 = 0
			}
			nextBlock = 57
		case 64:
			if v28 == int32(d.DTRead32(fp + 44)) {
				nextBlock = 83
			} else {
				nextBlock = 84
			}
		case 65:
			nextBlock = 63
		case 66:
			nextBlock = 59
		case 67:
			nextBlock = 64
		case 68:
			if v27 >= 0 {
				v28 = 1
			} else {
				v28 = int32(d.DTRead32(fp + 44)) + 1
			}
			nextBlock = 57
		case 69:
			nextBlock = 68
		case 70:
			nextBlock = 60
		case 71:
			nextBlock = 64
		case 72:
			if v26 >= 0 {
				v28 = 2
			} else {
				v28 = 0
			}
			nextBlock = 57
		case 73:
			nextBlock = 72
		case 74:
			nextBlock = 61
		case 75:
			v28 = -1
			nextBlock = 84
		case 76:
			nextBlock = 57
		case 77:
			nextBlock = 64
		case 78:
			if v27 >= 0 {
				v28 = 1
			} else {
				v28 = 3
			}
			nextBlock = 55
		case 79:
			nextBlock = 78
		case 80:
			if v27 >= 0 {
				v28 = 1
			} else {
				v28 = 3
			}
			nextBlock = 81
		case 81:
			nextBlock = 64
		case 82:
			if v26 >= 0 {
				v28 = 2
			} else {
				v28 = 0
			}
			nextBlock = 81
		case 83:
			nextBlock = 75
		case 84:
			nextBlock = 52
		case 85:
			return 0
		default:
			panic("dt00: invalid control-flow state")
		}
	}
}

func (d *DTRuntime) dt10021240(this uint32, a2 uint32) int32 {
	var v2 int32
	v2 = int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(this))) + 28)))
	d.dt10020da0(this, a2)
	d.DTWrite32(uint32(v2 + 1472), 14)
	d.DTWrite32(uint32(v2 + 1476), 2)
	return 0
}

func (d *DTRuntime) dt10021270(this uint32, a2 uint32) int32 {
	fp := d.DTEnter(1680)
	defer d.DTLeave(1680)
	return d.dt10021270_body(fp, this, a2)
}

func (d *DTRuntime) dt10021270_body(fp uint32, this uint32, a2 uint32) int32 {
	var v2 uint32
	var v3 int32
	var v4 uint32
	var v5 int32
	var v6 uint32
	var v7 int32
	var v8 int32
	var v9 uint32
	var v10 uint32
	var v11 bool
	var v12 int32
	var v13 uint32
	var v14 uint32
	var v15 int32
	var v16 int32
	var v17 int32
	var v18 int32
	var v19 int32
	var v20 int32
	var v21 int32
	var v22 int32
	var v23 uint32
	var v24 uint32
	var v25 int32
	var v26 int32
	var v27 int32
	var v28 int32
	var v29 int32
	var v30 int32
	var v31 uint32
	var v32 int32
	var v33 int32
	var nextBlock uint32
	for {
		switch nextBlock {
		case 0:
			v2 = d.DTRead32(d.DTRead32(this))
			d.DTWrite32(fp + 8, 20)
			v3 = int32(d.DTRead32(v2 + 12))
			d.DTWrite32(fp + 24, d.DTRead32(v2 + 20))
			d.DTWrite32(fp + 52, d.DTRead32(v2 + 28))
			d.DTWrite32(fp + 40, d.DTRead32(d.DTRead32(fp + 52) + 1388))
			d.DTWrite32(fp + 28, d.DTRead32(uint32(v3 + 716 * int32(d.DTRead32(fp + 40)) + 384)))
			d.DTWrite32(fp + 20, d.DTRead32(uint32(v3 + 716 * int32(d.DTRead32(fp + 40)) + 380)))
			d.DTWrite32(fp + 44, d.DTRead32(uint32(v3 + 716 * int32(d.DTRead32(fp + 40)) + 388)))
			d.DTWrite32(fp + 36, d.DTRead32(this + 236))
			d.DTWrite32(fp + 12, d.DTRead32(d.DTRead32(fp + 36)))
			d.DTWrite32(fp + 56, d.DTRead32(d.DTRead32(fp + 36) + 4))
			d.DTWrite32(fp + 48, d.DTRead32(d.DTRead32(fp + 36) + 8))
			d.DTWrite32(fp + 64, d.DTRead32(d.DTRead32(fp + 36) + 12))
			d.DTWrite32(fp + 16, d.DTRead32(fp + 36) + 16)
			d.DTWrite32(fp + 60, uint32(int32(d.DTRead32(fp + 20)) + 20 * int32(d.DTRead32(fp + 28))))
			d.DTMemset(fp + 68, 0, 1600)
			v4 = uint32(v3 + 3600)
			d.DTWrite32(fp + 4, uint32(v3 + 3600))
			nextBlock = 1
		case 1:
			if int32(d.DTRead32(v4)) == 1 && int32(d.DTRead32(v4 + 116)) != 99 {
				nextBlock = 4
			} else {
				nextBlock = 5
			}
		case 2:
			if !v11 {
				nextBlock = 1
			} else {
				nextBlock = 3
			}
		case 3:
			v12 = 0
			d.DTWrite32(fp + 16, 1)
			d.DTWrite32(fp + 4, 9999)
			d.DTWrite32(fp + 8, 9999)
			d.DTWrite32(fp + 12, 0)
			d.DTWrite32(fp + 0, fp + 68)
			nextBlock = 18
		case 4:
			v5 = int32(d.DTRead32(fp + 12)) + int32(d.DTRead32(v4 + 124))
			v6 = d.DTRead32(fp + 16)
			v7 = int32(d.DTRead32(fp + 56)) + int32(d.DTRead32(v4 + 128))
			v8 = int32(d.DTRead32(fp + 48)) + v5
			if v7 < v7 + int32(d.DTRead32(fp + 64)) {
				nextBlock = 6
			} else {
				nextBlock = 7
			}
		case 5:
			v4 = v4 + 156
			v11 = int32(d.DTRead32(fp + 8)) == 1
			d.DTWrite32(fp + 4, v4)
			d.DTWrite32(fp + 8, uint32(int32(d.DTRead32(fp + 8)) - 1))
			nextBlock = 2
		case 6:
			v9 = uint32(20 * v7)
			d.DTWrite32(fp + 0, d.DTRead32(fp + 64))
			nextBlock = 8
		case 7:
			nextBlock = 5
		case 8:
			v10 = uint32(v5)
			if v5 < v8 {
				nextBlock = 11
			} else {
				nextBlock = 12
			}
		case 9:
			if int32(d.DTRead32(fp + 0)) != 0 {
				nextBlock = 8
			} else {
				nextBlock = 10
			}
		case 10:
			nextBlock = 7
		case 11:
			nextBlock = 13
		case 12:
			v9 = v9 + 20
			d.DTWrite32(fp + 0, uint32(int32(d.DTRead32(fp + 0)) - 1))
			nextBlock = 9
		case 13:
			if int32(d.DTRead32(v6)) != 0 && v9 < 400 && v10 < 20 {
				nextBlock = 16
			} else {
				nextBlock = 17
			}
		case 14:
			if int32(v10) < v8 {
				nextBlock = 13
			} else {
				nextBlock = 15
			}
		case 15:
			v4 = d.DTRead32(fp + 4)
			nextBlock = 12
		case 16:
			d.DTWrite32(fp + 68 + (v9 + v10) * 4, uint32(int32(d.DTRead32(fp + 68 + (v9 + v10) * 4)) + int32(d.DTRead32(v6))))
			nextBlock = 17
		case 17:
			v6 = v6 + 4
			v10 = v10 + 1
			nextBlock = 14
		case 18:
			v13 = uint32(dt123c0Abs(v12 % 20 - int32(d.DTRead32(fp + 20))))
			v14 = uint32(dt123c0Abs(v12 / 20 - int32(d.DTRead32(fp + 28))))
			v15 = int32(v14 + v13)
			v16 = dt123c0Abs(int32(v13 - v14))
			if int32(d.DTRead32(fp + 16)) < int32(d.DTRead32(d.DTRead32(fp + 0))) {
				nextBlock = 21
			} else {
				nextBlock = 22
			}
		case 19:
			if v12 < 400 {
				nextBlock = 18
			} else {
				nextBlock = 20
			}
		case 20:
			d.DTWrite32(fp + 8, uint32(int32(d.DTRead32(fp + 12)) % 20))
			d.DTWrite32(fp + 4, uint32(int32(d.DTRead32(fp + 12)) / 20))
			d.DT04900_F10006940(this, fp + 36, 0, 0, 8, 1)
			v17 = int32(d.DTRead32(fp + 24))
			v18 = int32(d.DTRead32(d.DTRead32(fp + 36) + 12))
			v19 = int32(d.DTRead32(d.DTRead32(fp + 36))) + int32(d.DTRead32(fp + 12)) % 20
			d.DTWrite32(fp + 0, d.DTRead32(fp + 36) + 16)
			v20 = int32(d.DTRead32(d.DTRead32(fp + 36) + 4)) + int32(d.DTRead32(fp + 12)) / 20
			v21 = int32(d.DTRead32(d.DTRead32(fp + 36) + 8)) + v19
			d.DTWrite32(uint32(int32(d.DTRead32(fp + 24)) + 7400), 0)
			d.DTWrite32(fp + 24, uint32(v21))
			v22 = v20 + v18
			if v20 < v20 + v18 {
				nextBlock = 35
			} else {
				nextBlock = 36
			}
		case 21:
			d.DTWrite32(fp + 16, d.DTRead32(d.DTRead32(fp + 0)))
			d.DTWrite32(fp + 4, v14 + v13)
			nextBlock = 23
		case 22:
			if int32(d.DTRead32(fp + 16)) != int32(d.DTRead32(d.DTRead32(fp + 0))) {
				nextBlock = 26
			} else {
				nextBlock = 27
			}
		case 23:
			d.DTWrite32(fp + 8, uint32(v16))
			d.DTWrite32(fp + 12, uint32(v12))
			nextBlock = 24
		case 24:
			v12 = v12 + 1
			d.DTWrite32(fp + 0, d.DTRead32(fp + 0) + 4)
			nextBlock = 19
		case 25:
			nextBlock = 22
		case 26:
			nextBlock = 24
		case 27:
			if v15 < int32(d.DTRead32(fp + 4)) {
				nextBlock = 29
			} else {
				nextBlock = 30
			}
		case 28:
			nextBlock = 27
		case 29:
			d.DTWrite32(fp + 4, v14 + v13)
			nextBlock = 23
		case 30:
			if v15 == int32(d.DTRead32(fp + 4)) && v16 < int32(d.DTRead32(fp + 8)) {
				nextBlock = 32
			} else {
				nextBlock = 33
			}
		case 31:
			nextBlock = 30
		case 32:
			nextBlock = 23
		case 33:
			nextBlock = 24
		case 34:
			nextBlock = 33
		case 35:
			v23 = uint32(20 * v20)
			d.DTWrite32(fp + 16, uint32(v22 - v20))
			nextBlock = 37
		case 36:
			v26 = int32(d.DTRead32(fp + 4)) - int32(d.DTRead32(fp + 28))
			v27 = int32(d.DTRead32(fp + 8)) - int32(d.DTRead32(fp + 20))
			v28 = int32(d.DTRead32(fp + 44))
			v29 = dt123c0Abs(int32(d.DTRead32(fp + 4)) - int32(d.DTRead32(fp + 28)))
			v30 = dt123c0Abs(int32(d.DTRead32(fp + 8)) - int32(d.DTRead32(fp + 20)))
			if v30 == v29 {
				nextBlock = 51
			} else {
				nextBlock = 53
			}
		case 37:
			v24 = uint32(v19)
			if v19 < v21 {
				nextBlock = 40
			} else {
				nextBlock = 41
			}
		case 38:
			if int32(d.DTRead32(fp + 16)) != 0 {
				nextBlock = 37
			} else {
				nextBlock = 39
			}
		case 39:
			nextBlock = 36
		case 40:
			nextBlock = 42
		case 41:
			v23 = v23 + 20
			d.DTWrite32(fp + 16, uint32(int32(d.DTRead32(fp + 16)) - 1))
			nextBlock = 38
		case 42:
			if int32(d.DTRead32(d.DTRead32(fp + 0))) != 0 {
				nextBlock = 45
			} else {
				nextBlock = 46
			}
		case 43:
			if int32(v24) < int32(d.DTRead32(fp + 24)) {
				nextBlock = 42
			} else {
				nextBlock = 44
			}
		case 44:
			nextBlock = 41
		case 45:
			if v23 < 400 && v24 < 20 {
				nextBlock = 47
			} else {
				nextBlock = 48
			}
		case 46:
			v24 = v24 + 1
			d.DTWrite32(fp + 0, d.DTRead32(fp + 0) + 4)
			v21 = int32(d.DTRead32(fp + 24))
			nextBlock = 43
		case 47:
			{
				countAddress := uint32(v17 + 7400)
				count := int32(d.DTRead32(countAddress))
				d.DTWrite32(countAddress, uint32(count+1))
				a0 := uint32(v17 + 4*count + 6800)
				var a1 uint32
				a1 = v23 + v24 + 400
				d.DTWrite32(a0, a1)
			}
			v25 = int32(d.DTRead32(uint32(v17) + 4 * (v23 + v24) + 3200))
			if v25 > 4 {
				nextBlock = 49
			} else {
				nextBlock = 50
			}
		case 48:
			nextBlock = 46
		case 49:
			d.DT0A0A0_f_1000a0a0(this, int32(d.DTRead32(fp + 40)), v25 - 5, 74)
			nextBlock = 50
		case 50:
			nextBlock = 48
		case 51:
			if int32(d.DTRead32(fp + 44)) != 0 {
				nextBlock = 54
			} else {
				nextBlock = 56
			}
		case 52:
			v31 = d.DTRead32(fp + 52)
			d.DTWrite32(d.DTRead32(fp + 52) + 1544, d.DTRead32(fp + 20))
			d.DTWrite32(v31 + 1548, d.DTRead32(fp + 28))
			v32 = int32(d.DTRead32(fp + 60))
			d.DTWrite32(v31 + 1540, 1)
			d.DTWrite32(v31 + 1552, uint32(v32))
			d.DTWrite32(v31 + 1464, 1)
			v33 = int32(d.DTRead32(fp + 40))
			d.DTWrite32(v31 + 2324, d.DTRead32(fp + 8))
			d.DTWrite32(v31 + 1468, uint32(v33))
			d.DTWrite32(v31 + 1556, uint32(v28))
			d.DTWrite32(v31 + 1472, 14)
			d.DTWrite32(v31 + 1476, 4)
			d.DTWrite32(v31 + 2328, d.DTRead32(fp + 4))
			d.DTWrite32(v31 + 2332, d.DTRead32(fp + 12))
			d.DTWrite8(a2, 1)
			return 0
		case 53:
			if v30 >= v29 {
				nextBlock = 80
			} else {
				nextBlock = 82
			}
		case 54:
			var t2 int32
			t2 = int32(d.DTRead32(fp + 44))
			switch t2 {
			case 1:
				nextBlock = 58
			case 2:
				nextBlock = 59
			case 3:
				nextBlock = 60
			default:
				nextBlock = 61
			}
		case 55:
			nextBlock = 52
		case 56:
			if v26 <= 0 {
				nextBlock = 77
			} else {
				nextBlock = 78
			}
		case 57:
			nextBlock = 55
		case 58:
			if v27 >= 0 {
				nextBlock = 62
			} else {
				nextBlock = 63
			}
		case 59:
			if v26 >= 0 {
				nextBlock = 67
			} else {
				nextBlock = 68
			}
		case 60:
			if v27 <= 0 {
				nextBlock = 71
			} else {
				nextBlock = 72
			}
		case 61:
			nextBlock = 75
		case 62:
			nextBlock = 64
		case 63:
			if v26 >= 0 {
				v28 = 2
			} else {
				v28 = 0
			}
			nextBlock = 57
		case 64:
			if v28 == int32(d.DTRead32(fp + 44)) {
				nextBlock = 83
			} else {
				nextBlock = 84
			}
		case 65:
			nextBlock = 63
		case 66:
			nextBlock = 59
		case 67:
			nextBlock = 64
		case 68:
			if v27 >= 0 {
				v28 = 1
			} else {
				v28 = int32(d.DTRead32(fp + 44)) + 1
			}
			nextBlock = 57
		case 69:
			nextBlock = 68
		case 70:
			nextBlock = 60
		case 71:
			nextBlock = 64
		case 72:
			if v26 >= 0 {
				v28 = 2
			} else {
				v28 = 0
			}
			nextBlock = 57
		case 73:
			nextBlock = 72
		case 74:
			nextBlock = 61
		case 75:
			v28 = -1
			nextBlock = 84
		case 76:
			nextBlock = 57
		case 77:
			nextBlock = 64
		case 78:
			if v27 >= 0 {
				v28 = 1
			} else {
				v28 = 3
			}
			nextBlock = 55
		case 79:
			nextBlock = 78
		case 80:
			if v27 >= 0 {
				v28 = 1
			} else {
				v28 = 3
			}
			nextBlock = 81
		case 81:
			nextBlock = 64
		case 82:
			if v26 >= 0 {
				v28 = 2
			} else {
				v28 = 0
			}
			nextBlock = 81
		case 83:
			nextBlock = 75
		case 84:
			nextBlock = 52
		case 85:
			return 0
		default:
			panic("dt00: invalid control-flow state")
		}
	}
}
