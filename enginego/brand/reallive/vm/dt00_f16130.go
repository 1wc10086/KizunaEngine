// Port of siglus_rs crates/reallive/src/dt00/code/f16130.rs:
// dt00.dll native functions 0x10016130..0x1001FA00.
//
// The control flow is kept as the decompiler produced it (the bb
// state machines are its gotos), so each function can be compared
// with the Rust port line by line.
package vm

// dt16130_abs is wrapping_abs: the one negative value without a
// positive counterpart stays itself.
func dt16130_abs(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// dt16130_bool is Rust's `bool as integer` cast.
func dt16130_bool(v bool) int32 {
	if v {
		return 1
	}
	return 0
}

func (d *DTRuntime) DT16130_f_10016130(this uint32) int32 {

	var v2 int32 = 0
	var v3 int32 = 0
	v2 = (int32(d.DTRead32((uint32(((int32(d.DTRead32(d.DTRead32(this)))) + 28))))))
	d.DTInvoke(0x10006420, DTContext{This: uint32(this)})
	v3 = (int32(d.DTRead32((uint32((v2 + 1404))))))
	if v3 != 0 {
		if v3 == 1 {
			d.DTWrite32((uint32((v2 + 1404))), 99)
		}
		return 0
	} else {
		d.DT16130_f_10016180(this)
		d.DTWrite32((uint32((v2 + 1404))), 1)
		return 0
	}

}

func (d *DTRuntime) DT16130_f_10016180(this uint32) int32 {
	fp := d.DTEnter(1648)
	r := d.DT16130_f_10016180_body(fp, this)
	d.DTLeave(1648)
	return r
}

func (d *DTRuntime) DT16130_f_10016180_body(fp uint32, this uint32) int32 {

	var v1 uint32 = 0
	var v2 uint32 = 0
	var v3 int32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 int32 = 0
	var v7 int32 = 0
	var v8 int32 = 0
	var v9 int32 = 0
	var v10 int32 = 0
	var v11 int32 = 0
	var v12 int32 = 0
	var v13 int32 = 0
	var v14 uint32 = 0
	var v15 uint32 = 0
	var v16 int32 = 0
	var v17 bool = false
	var v18 int32 = 0
	var result int32 = 0
	v1 = (uint32((int32(d.DTRead32(d.DTRead32(this))))))
	v2 = (uint32((int32(d.DTRead32((v1 + 28))))))
	v3 = (int32(d.DTRead32((v1 + 20))))
	v4 = (int32(d.DTRead32((v1 + 12))))
	d.DTWrite32((fp + 40), v2)
	v5 = (int32(d.DTRead32(
		(uint32(((v4 + (156 * (int32(d.DTRead32((v2 + 1388)))))) + 3724))))))
	d.DTWrite32((fp + 44), (uint32(v5)))
	v6 = (int32(d.DTRead32(
		(uint32(((v4 + (156 * (int32(d.DTRead32((v2 + 1388)))))) + 3728))))))
	d.DTWrite32((fp + 36), (uint32(v6)))
	if v5 > 9 {
		v7 = (19 - v5)
	} else {
		v7 = v5
	}
	if v6 > 9 {
		v8 = (19 - v6)
	} else {
		v8 = v5
	}
	if v7 > v8 {
		if v6 > 9 {
			d.DTWrite32((fp + 4), 2)
			d.DTWrite32((fp + 8), 0)
			d.DTWrite32((fp + 0), 19)
		} else {
			d.DTWrite32((fp + 4), 0)
			d.DTWrite32((fp + 8), 0)
			d.DTWrite32((fp + 0), 0)
		}
	} else {
		if v5 > 9 {
			d.DTWrite32((fp + 4), 1)
			d.DTWrite32((fp + 8), 19)
		} else {
			d.DTWrite32((fp + 4), 3)
			d.DTWrite32((fp + 8), 0)
		}
		d.DTWrite32((fp + 0), 0)
	}
	v9 = (int32(d.DTRead32((uint32((v3 + 6440))))))
	d.DTWrite32((fp + 16), 0)
	if v9 > 0 {
		d.DTMemcpy(
			(fp + 48),
			(uint32((v3 + 4840))),
			(uint32((4 * v9))))
		d.DTWrite32((fp + 16), (uint32(v9)))
	}
	d.DTWrite32((fp + 32), 9999)
	d.DTWrite32((fp + 20), 0)
	d.DTWrite32((fp + 28), 0)
	d.DTWrite32((fp + 12), 0)
	if (int32(d.DTRead32((fp + 16)))) > 0 {
		d.DTWrite32((fp + 24), (fp + 48))
	l1:
		for {
			v10 = DTCremI32((int32(d.DTRead32(d.DTRead32((fp + 24))))), 20)
			v11 = DTCdivI32((int32(d.DTRead32(d.DTRead32((fp + 24))))), 20)
			v12 = DTCdivI32(
				(int32(d.DTRead32(d.DTRead32((fp + 24))))),
				(-(20)))
			v13 = (dt16130_abs((v12 + (int32(d.DTRead32((fp + 36)))))) + dt16130_abs(((int32(d.DTRead32((fp + 44)))) - v10)))
			v14 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 8)))) - v10))))
			v15 = (uint32(dt16130_abs((v12 + (int32(d.DTRead32((fp + 0))))))))
			if ((int32(d.DTRead32((fp + 4)))) == 3) ||
				((int32(d.DTRead32((fp + 4)))) == 1) {
				v15 = 0
			} else {
				v14 = 0
			}
			v16 = dt16130_abs((int32((v14 - v15))))
			if (((v10 != 0) && (v10 != 19)) && (v11 != 0)) && (v11 != 19) {
				v13 = (int32(((uint32(v13)) + (6 * (v15 + v14)))))
			}
			if v13 >= (int32(d.DTRead32((fp + 32)))) {
				if (v13 == (int32(d.DTRead32((fp + 32))))) &&
					(v16 < (int32(d.DTRead32((fp + 20))))) {
					d.DTWrite32((fp + 20), (uint32(v16)))
					d.DTWrite32(
						(fp + 28),
						(uint32((int32(d.DTRead32((fp + 12)))))))
				}
			} else {
				d.DTWrite32((fp + 20), (uint32(v16)))
				d.DTWrite32((fp + 32), (uint32(v13)))
				d.DTWrite32(
					(fp + 28),
					(uint32((int32(d.DTRead32((fp + 12)))))))
			}
			v17 = (func() int32 {

				t1 := ((int32(d.DTRead32((fp + 12)))) + 1)
				d.DTWrite32((fp + 12), (uint32(t1)))
				return int32(t1)
			}() < (int32(d.DTRead32((fp + 16)))))
			d.DTWrite32(
				(fp + 24),
				(d.DTRead32((fp + 24)) + 4))
			if !v17 {
				break l1
			}
		}
		v2 = d.DTRead32((fp + 40))
	}
	d.DTWrite32((v2 + 1540), 2)
	v18 = (int32(d.DTRead32(
		((fp + 48) + ((uint32((int32(d.DTRead32((fp + 28)))))) * 4)))))
	d.DTWrite32((v2 + 1556), (uint32(4294967295)))
	d.DTWrite32((v2 + 1552), (uint32(v18)))
	d.DTWrite32((v2 + 1544), (uint32(DTCremI32(v18, 20))))
	result = 0
	d.DTWrite32((v2 + 1548), (uint32(DTCdivI32(v18, 20))))
	return result

}

func (d *DTRuntime) DT16130_f_100163e0(this uint32) int32 {

	var v1 int32 = 0
	v1 = (int32(d.DTRead32((uint32(((int32(d.DTRead32(d.DTRead32(this)))) + 28))))))
	d.DTInvoke(0x10006420, DTContext{This: uint32(this)})
	d.DTWrite32((uint32((v1 + 1404))), 99)
	return 0

}

func (d *DTRuntime) DT16130_f_10016400(this uint32) int32 {

	var v2 int32 = 0
	var v3 int32 = 0
	v2 = (int32(d.DTRead32((uint32(((int32(d.DTRead32(d.DTRead32(this)))) + 28))))))
	d.DTInvoke(0x10006420, DTContext{This: uint32(this)})
	v3 = (int32(d.DTRead32((uint32((v2 + 1404))))))
	if v3 != 0 {
		if v3 == 1 {
			d.DTWrite32((uint32((v2 + 1404))), 99)
		}
		return 0
	} else {
		d.DT16130_f_10016450(this)
		d.DTWrite32((uint32((v2 + 1404))), 1)
		return 0
	}

}

func (d *DTRuntime) DT16130_f_10016450(this uint32) int32 {
	fp := d.DTEnter(16)
	r := d.DT16130_f_10016450_body(fp, this)
	d.DTLeave(16)
	return r
}

func (d *DTRuntime) DT16130_f_10016450_body(fp uint32, this uint32) int32 {

s1:
	for {

	b1_2:
		for {

		b1_1:
			for {

			b1_0:
				for {

					switch int32(d.DTRead32(
						(uint32((((int32(d.DTRead32(
							(uint32(((int32(d.DTRead32(d.DTRead32(this)))) + 12)))))) + (156 * (int32(d.DTRead32(
							(uint32(((int32(d.DTRead32(
								(uint32(((int32(d.DTRead32(d.DTRead32(this)))) + 28)))))) + 1388)))))))) + 3740))))) {
					case 51:
						break b1_0
					case 52:
						break b1_1
					case 53:
						break b1_2
					default:
						break s1
					}

					break b1_0
				}
				d.DT16130_f_10018380(this, (fp + 0))
				break s1

				break b1_1
			}
			d.DT16130_f_100183c0(this, (fp + 0))
			return 0

			break b1_2
		}
		d.DT16130_f_10018400(this, (fp + 0))
		return 0

		break s1
	}
	return 0

}

func (d *DTRuntime) DT16130_f_100164b0(this uint32) int32 {
	fp := d.DTEnter(16)
	r := d.DT16130_f_100164b0_body(fp, this)
	d.DTLeave(16)
	return r
}

func (d *DTRuntime) DT16130_f_100164b0_body(fp uint32, this uint32) int32 {

	var v1 int32 = 0
	v1 = (int32(d.DTRead32((uint32(((int32(d.DTRead32(d.DTRead32(this)))) + 28))))))
	d.DTInvoke(0x10006420, DTContext{This: uint32(this)})
	if ((int32(d.DTRead32((uint32((v1 + 1404)))))) != 0) || func() bool {

		(func() int32 {

			var t1 int32 = 1
			d.DTWrite32((uint32((v1 + 1404))), (uint32(t1)))
			return int32(t1)
		}())
		d.DT16130_f_10016510(this, (fp + 0))
		return ((int32((int8(d.DTRead8((fp + 0)))))) != 1)
	}() {
		if (int32(d.DTRead32((uint32((v1 + 1404)))))) == 1 {
			d.DTWrite32((uint32((v1 + 1404))), 99)
		}
	}
	return 0

}

func (d *DTRuntime) DT16130_f_10016510(this uint32, a2 uint32) int32 {

	var v2 int32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 int32 = 0
	var v7 int32 = 0
	var v8 int32 = 0
	var result int32 = 0
	v2 = (int32(d.DTRead32(d.DTRead32(this))))
	v3 = d.DTRead32((uint32((v2 + 28))))
	v4 = (int32(d.DTRead32((v3 + 1388))))
	v5 = (((int32(d.DTRead32((uint32((v2 + 12)))))) + (156 * v4)) + 3600)
	if (int32(d.DTRead32((uint32((v5 + 140)))))) != 0 {
		v6 = (int32(d.DTRead32((uint32((v5 + 144))))))
		if v6 == (-(1)) {
			d.DTWrite8(a2, 0)
			return 0
		} else {
			v7 = (v6 - 1)
			d.DTWrite32((uint32((v5 + 144))), (uint32(v7)))
			if v7 > 0 {
				result = 0
				d.DTWrite8(a2, 0)
			} else {
				v8 = (int32(d.DTRead32((v3 + 2280))))
				d.DTWrite32((v3 + 2188), 1)
				d.DTWrite32((v3 + 2192), 0)
				d.DTWrite32((v3 + 2196), (uint32((v4 + 5))))
				d.DTWrite32(
					(v3 + ((uint32((v8 + 550))) * 4)),
					(uint32((int32(d.DTRead32((uint32((v5 + 140)))))))))
				d.DTWrite32(
					(v3 + 2280),
					(uint32(((int32(d.DTRead32((v3 + 2280)))) + 1))))
				d.DTWrite32((uint32((v5 + 140))), 0)
				d.DTWrite8(a2, 1)
				return 0
			}
		}
	} else {
		result = 0
		d.DTWrite8(a2, 0)
	}
	return result

}

func (d *DTRuntime) DT16130_f_100165d0(this uint32) int32 {
	fp := d.DTEnter(576)
	r := d.DT16130_f_100165d0_body(fp, this)
	d.DTLeave(576)
	return r
}

func (d *DTRuntime) DT16130_f_100165d0_body(fp uint32, this uint32) int32 {

	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 uint32 = 0
	var v6 int32 = 0
	var v7 uint32 = 0
	var v8 int32 = 0
	var v9 int32 = 0
	var v10 int32 = 0
	var v11 uint32 = 0
	var v12 uint32 = 0
	var v13 int32 = 0
	var v14 int32 = 0
	var v15 int32 = 0
	var v16 int32 = 0
	var v17 int32 = 0
	var v18 int32 = 0
	var v19 int32 = 0
	var v20 uint32 = 0
	v2 = d.DTRead32(d.DTRead32(this))
	v3 = (uint32((int32(d.DTRead32((v2 + 12))))))
	d.DTWrite32(
		(fp + 2),
		(uint32((int32(d.DTRead32((v2 + 28)))))))
	if ((int32(d.DTRead32((v3 + 2864)))) == 1) &&
		((int32(d.DTRead32((v3 + 3236)))) != 99) {
		return 0
	}
	d.DTInvoke(0x10002380, DTContext{This: uint32(d.DTRead32((this + 4))), A2: int32(0), A3: int32(4)})
	d.DTWrite32((v3 + 2864), 1)
	d.DTWrite32(
		(v3 + 2872),
		(uint32((int32(d.DTRead32((v3 + 8)))))))
	d.DTWrite32(
		(v3 + 2932),
		(uint32((int32(d.DTRead32((v3 + 68)))))))
	d.DTMemset((v3 + 2936), uint8(255), 60)
	d.DTWrite32(
		(v3 + 2996),
		(uint32(DTCdivI32(
			(130 * (int32(d.DTRead32((v3 + 132))))),
			100))))
	d.DTWrite32(
		(v3 + 3000),
		(uint32(DTCdivI32(
			(130 * (int32(d.DTRead32((v3 + 136))))),
			100))))
	d.DTWrite32(
		(v3 + 3004),
		(uint32(DTCdivI32(
			(125 * (int32(d.DTRead32((v3 + 140))))),
			100))))
	d.DTWrite32(
		(v3 + 3008),
		(uint32((int32(d.DTRead32((v3 + 144)))))))
	d.DTWrite32(
		(v3 + 3012),
		(uint32((int32(d.DTRead32((v3 + 148)))))))
	d.DTWrite32(
		(v3 + 3016),
		(uint32((int32(d.DTRead32((v3 + 152)))))))
	d.DTWrite32(
		(v3 + 3020),
		(uint32((int32(d.DTRead32((v3 + 156)))))))
	d.DTWrite32((v3 + 3024), 0)
	v4 = (int32(d.DTRead32((v3 + 164))))
	d.DTWrite32((v3 + 3032), 4)
	d.DTWrite32(
		(v3 + 3028),
		(uint32(DTCdivI32((120 * v4), 100))))
	d.DTInvoke(0x10007360, DTContext{This: uint32(this), A2: int32(0), A3: int32((fp + 0)), A4: int32((fp + 1))})
	if ((int32((int8(d.DTRead8((fp + 0)))))) == 1) ||
		((int32((int8(d.DTRead8((fp + 1)))))) == 1) {
		d.DTWrite32(
			(v3 + 2996),
			(uint32(DTCdivI32(
				(140 * (int32(d.DTRead32((v3 + 132))))),
				100))))
		d.DTWrite32(
			(v3 + 3000),
			(uint32(DTCdivI32(
				(140 * (int32(d.DTRead32((v3 + 136))))),
				100))))
	}
	d.DTInvoke(0x100027d0, DTContext{This: uint32(d.DTRead32((this + 4))), A2: int32(0), A3: int32(4)})
	d.DTInvoke(0x10002970, DTContext{This: uint32(d.DTRead32((this + 4))), A2: int32(0), A3: int32(4), A4: int32(2), A5: int32(2)})
	d.DTInvoke(0x10002b10, DTContext{This: uint32(d.DTRead32((this + 4))), A2: int32(0), A3: int32(4)})
	d.DTWrite32((v3 + 3256), 500)
	d.DTMemset((fp + 174), uint8(0), 400)
	v5 = (v3 + 384)
	v6 = 5
l1:
	for {
		if ((int32(d.DTRead32((v5 - 384)))) == 1) &&
			((int32(d.DTRead32((v5 - 12)))) != 99) {
			d.DTWrite8(
				((fp + 174) + (uint32(((20 * (int32(d.DTRead32(v5)))) + (int32(d.DTRead32((v5 - 4)))))))),
				1)
		}
		v5 = (v5 + 716)
		v6 = (v6 - 1)
		if !(v6 != 0) {
			break l1
		}
	}
	v7 = (v3 + 3600)
	v8 = 20
l2:
	for {
		if ((int32(d.DTRead32(v7))) == 1) &&
			((int32(d.DTRead32((v7 + 116)))) != 99) {
			d.DTWrite8(
				((fp + 174) + (uint32(((20 * (int32(d.DTRead32((v7 + 128))))) + (int32(d.DTRead32((v7 + 124)))))))),
				1)
		}
		v7 = (v7 + 156)
		v8 = (v8 - 1)
		if !(v8 != 0) {
			break l2
		}
	}
	v9 = 0
	v10 = 0
	v11 = (fp + 14)
	v12 = 0x1007F39C
l3:
	for {
		if !(d.DTRead8(((fp + 174) + (uint32((int32(d.DTRead32(v12))))))) !=
			0) {
			d.DTWrite32(v11, (uint32(v10)))
			v9 = (v9 + 1)
			v11 = (v11 + 4)
		}
		v12 = (v12 + 4)
		v10 = (v10 + 1)
		if !((int32(v12)) < 0x1007F43C) {
			break l3
		}
	}
	v13 = (int32(func() uint32 {

		a0 := ((fp + 14) + ((uint32(DTCremI32(d.DTRand(), v9))) * 4))
		return uint32(d.DTRead32(a0))
	}()))
	v14 = (int32(d.DTRead32((0x1007F39C + ((uint32(v13)) * 4)))))
	v15 = (int32(d.DTRead32((0x1007F43C + ((uint32(v13)) * 4)))))
	v16 = v14
	v17 = v14
	d.DTWrite32((fp + 10), (uint32(DTCremI32(v14, 20))))
	v18 = 0
	d.DTWrite32((fp + 6), (uint32(DTCdivI32(v14, 20))))
	v19 = v14
l4:
	for {
	s5:
		for {

		b5_4:
			for {

			b5_3:
				for {

				b5_2:
					for {

					b5_1:
						for {

						b5_0:
							for {

								switch v15 {
								case 0:
									break b5_0
								case 1:
									break b5_1
								case 2:
									break b5_2
								case 3:
									break b5_3
								default:
									break b5_4
								}

								break b5_0
							}
							v13 = v17
							break s5

							break b5_1
						}
						v13 = (v14 + v18)
						break s5

						break b5_2
					}
					v13 = v16
					break s5

					break b5_3
				}
				v13 = v19
				break s5

				break b5_4
			}
			break s5

			break s5
		}
		if (int32(d.DTRead8(((fp + 174) + (uint32(v13)))))) == 1 {
			break l4
		}
		v18 = (v18 + 1)
		v17 = (v17 - 20)
		v16 = (v16 + 20)
		v19 = (v19 - 1)
		if !(v18 < 6) {
			break l4
		}
	}
	v20 = d.DTRead32((fp + 2))
	d.DTWrite32(
		(d.DTRead32((fp + 2)) + 2284),
		(uint32((int32(d.DTRead32((fp + 10)))))))
	d.DTWrite32(
		(v20 + 2288),
		(uint32((int32(d.DTRead32((fp + 6)))))))
	d.DTWrite32((v20 + 2296), (uint32(v15)))
	d.DTWrite32((v20 + 2300), (uint32((v18 - 1))))
	d.DTWrite32((v20 + 2292), (uint32(v14)))
	return 0

}

func (d *DTRuntime) DT16130_f_10016930(this uint32) int32 {

	d.DT16130_f_100165d0(this)
	return 0

}

func (d *DTRuntime) DT16130_f_10016940(this uint32) int32 {
	fp := d.DTEnter(128)
	r := d.DT16130_f_10016940_body(fp, this)
	d.DTLeave(128)
	return r
}

func (d *DTRuntime) DT16130_f_10016940_body(fp uint32, this uint32) int32 {

	var v1 int32 = 0
	var v2 int32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 uint32 = 0
	var v6 uint32 = 0
	var v7 int32 = 0
	var v8 uint32 = 0
	var v9 int32 = 0
	var v10 uint32 = 0
	var v11 int32 = 0
	var v12 uint32 = 0
	var v13 int32 = 0
	var v14 int32 = 0
	var v15 int32 = 0
	var i int32 = 0
	var v17 uint32 = 0
	var j int32 = 0
	var v19 int32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v1 = (int32(d.DTRead32(d.DTRead32(this))))
				v2 = 0
				v3 = (fp + 40)
				v4 = (int32(d.DTRead32((uint32((v1 + 12))))))
				v5 = d.DTRead32((uint32((v1 + 28))))
				d.DTWrite32((fp + 16), v5)
				v6 = (uint32((v4 + 3600)))
				v7 = 0
				v8 = v6
				bb = 1
			}
		case 1:
			{
				if ((int32(d.DTRead32(v8))) == 1) &&
					((int32(d.DTRead32((v8 + 116)))) != 99) {
					bb = 4
				} else {
					bb = 5
				}
			}
		case 2:
			{
				if v7 < 20 {
					bb = 1
				} else {
					bb = 3
				}
			}
		case 3:
			{
				if !(v2 != 0) {
					bb = 8
				} else {
					bb = 9
				}
			}
		case 4:
			{
				v9 = (int32(d.DTRead32((v8 + 4))))
				if (v9 != 5) && (v9 != 6) {
					bb = 6
				} else {
					bb = 7
				}
			}
		case 5:
			{
				v8 = (v8 + 156)
				v7 = (v7 + 1)
				bb = 2
			}
		case 6:
			{
				d.DTWrite32(v3, (uint32(v7)))
				v2 = (v2 + 1)
				v3 = (v3 + 4)
				bb = 7
			}
		case 7:
			{
				bb = 5
			}
		case 8:
			{
				v10 = v6
				v11 = 0
				bb = 10
			}
		case 9:
			{
				bb = 15
			}
		case 10:
			{
				if ((int32(d.DTRead32(v10))) != 1) ||
					((int32(d.DTRead32((v10 + 116)))) == 99) {
					bb = 11
				} else {
					bb = 12
				}
			}
		case 11:
			{
				v10 = (v10 + 156)
				if func() int32 {

					t1 := (v11 + 1)
					v11 = t1
					return int32(t1)
				}() >= 20 {
					bb = 13
				} else {
					bb = 14
				}
			}
		case 12:
			{
				d.DTWrite32((fp + 40), (uint32(v11)))
				v2 = 1
				bb = 9
			}
		case 13:
			{
				bb = 15
			}
		case 14:
			{
				bb = 10
			}
		case 15:
			{
				d.DTMemset((fp + 20), uint8(0), 20)
				{
					a0 := ((fp + 20) + (uint32((int32(func() uint32 {

						a0 := ((fp + 40) + ((uint32(DTCremI32(d.DTRand(), v2))) * 4))
						return uint32(d.DTRead32(a0))
					}())))))
					a1 := uint8(1)
					d.DTWrite8(a0, a1)
				}
				if v2 > 0 {
					bb = 17
				} else {
					bb = 18
				}
			}
		case 16:
			{
				bb = 14
			}
		case 17:
			{
				v12 = (fp + 40)
				v13 = v2
				bb = 19
			}
		case 18:
			{
				v14 = DTCdivI32(v2, 2)
				if !(DTCdivI32(v2, 2) != 0) {
					bb = 24
				} else {
					bb = 25
				}
			}
		case 19:
			{
				if DTCremI32(d.DTRand(), 100) < 30 {
					bb = 22
				} else {
					bb = 23
				}
			}
		case 20:
			{
				if v13 != 0 {
					bb = 19
				} else {
					bb = 21
				}
			}
		case 21:
			{
				v5 = d.DTRead32((fp + 16))
				bb = 18
			}
		case 22:
			{
				d.DTWrite8(
					((fp + 20) + (uint32((int32(d.DTRead32(v12)))))),
					1)
				bb = 23
			}
		case 23:
			{
				v12 = (v12 + 4)
				v13 = (v13 - 1)
				bb = 20
			}
		case 24:
			{
				v14 = 1
				bb = 25
			}
		case 25:
			{
				v15 = 0
				i = 0
				bb = 26
			}
		case 26:
			{
				if i < 20 {
					bb = 27
				} else {
					bb = 29
				}
			}
		case 27:
			{
				if (int32(d.DTRead8(((fp + 20) + (uint32(i)))))) ==
					1 {
					bb = 30
				} else {
					bb = 31
				}
			}
		case 28:
			{
				i = (i + 1)
				bb = 26
			}
		case 29:
			{
				if ((int32(d.DTRead32((v5 + 1472)))) == 13) &&
					((int32(d.DTRead32((v5 + 1476)))) == 3) {
					bb = 34
				} else {
					bb = 35
				}
			}
		case 30:
			{
				v15 = (v15 + 1)
				bb = 31
			}
		case 31:
			{
				if v14 < v15 {
					bb = 32
				} else {
					bb = 33
				}
			}
		case 32:
			{
				d.DTWrite8(((fp + 20) + (uint32(i))), 0)
				bb = 33
			}
		case 33:
			{
				bb = 28
			}
		case 34:
			{
				v17 = v6
				j = 0
				bb = 36
			}
		case 35:
			{
				v19 = 5
				bb = 42
			}
		case 36:
			{
				if j < 20 {
					bb = 37
				} else {
					bb = 39
				}
			}
		case 37:
			{
				if ((int32(d.DTRead32(v17))) == 1) &&
					((int32(d.DTRead32((v17 + 116)))) != 99) {
					bb = 40
				} else {
					bb = 41
				}
			}
		case 38:
			{
				j = (j + 1)
				bb = 36
			}
		case 39:
			{
				bb = 35
			}
		case 40:
			{
				d.DTWrite8(((fp + 20) + (uint32(j))), 1)
				bb = 41
			}
		case 41:
			{
				v17 = (v17 + 156)
				bb = 38
			}
		case 42:
			{
				if (int32(d.DTRead8((((fp + 0) + (uint32(v19))) + 15)))) ==
					1 {
					bb = 45
				} else {
					bb = 46
				}
			}
		case 43:
			{
				if (v19 - 5) < 20 {
					bb = 42
				} else {
					bb = 44
				}
			}
		case 44:
			{
				return 0
			}
		case 45:
			{
				{
					a0 := (v5 + ((uint32((func() int32 {

						t2 := (int32(d.DTRead32((v5 + 2072))))
						d.DTWrite32((v5 + 2072), (uint32((t2 + 1))))
						return int32(t2)
					}() + 393))) * 4))
					a1 := (uint32(v19))
					d.DTWrite32(a0, a1)
				}
				bb = 46
			}
		case 46:
			{
				v19 = (v19 + 1)
				bb = 43
			}
		case 47:
			{
				return 0
			}
		default:
			panic("unreachable")
		}
	}

}

func (d *DTRuntime) DT16130_f_10016ab0(this uint32) int32 {
	fp := d.DTEnter(3264)
	r := d.DT16130_f_10016ab0_body(fp, this)
	d.DTLeave(3264)
	return r
}

func (d *DTRuntime) DT16130_f_10016ab0_body(fp uint32, this uint32) int32 {

	var v1 uint32 = 0
	var v2 int32 = 0
	var v3 int32 = 0
	var v4 uint32 = 0
	var v5 uint32 = 0
	var v6 int32 = 0
	var v7 uint32 = 0
	var v8 int32 = 0
	var v9 int32 = 0
	var v10 int32 = 0
	var v11 uint32 = 0
	var v12 uint32 = 0
	var v13 bool = false
	var v14 int32 = 0
	var v15 int32 = 0
	var v16 uint32 = 0
	var v17 uint32 = 0
	var v18 uint32 = 0
	var v19 int32 = 0
	var v20 uint32 = 0
	var v21 int32 = 0
	var v22 int32 = 0
	var v23 uint32 = 0
	var v24 int32 = 0
	var result int32 = 0
	v1 = d.DTRead32((uint32((int32(d.DTRead32(this))))))
	d.DTWrite32((fp + 8), 20)
	v2 = (int32(d.DTRead32((v1 + 12))))
	d.DTWrite32(
		(fp + 28),
		(uint32((int32(d.DTRead32((v1 + 28)))))))
	v3 = ((int32(d.DTRead32((v1 + 20)))) + 3200)
	d.DTWrite32((fp + 16), (uint32(v3)))
	v4 = (uint32((v2 + 3600)))
	d.DTWrite32(
		(fp + 20),
		(uint32(((int32(d.DTRead32(
			(uint32(((v2 + (716 * (int32(d.DTRead32(
				(uint32(((int32(d.DTRead32((fp + 28)))) + 1388)))))))) + 380)))))) + (20 * (int32(d.DTRead32(
			(uint32(((v2 + (716 * (int32(d.DTRead32(
				(uint32(((int32(d.DTRead32((fp + 28)))) + 1388)))))))) + 384)))))))))))
	v5 = (uint32((int32(d.DTRead32((this + 236))))))
	d.DTWrite32((fp + 0), (uint32((v2 + 3600))))
	v6 = (int32(d.DTRead32(v5)))
	v5 = (v5 + 16)
	d.DTWrite32(
		(fp + 24),
		(uint32((int32(d.DTRead32((v5 - 12)))))))
	d.DTWrite32(
		(fp + 12),
		(uint32((int32(d.DTRead32((v5 - 8)))))))
	d.DTWrite32(
		(fp + 32),
		(uint32((int32(d.DTRead32((v5 - 4)))))))
	d.DTWrite32((fp + 36), v5)
	d.DTMemset((fp + 64), uint8(0), 1600)
l1:
	for {
		if ((int32(d.DTRead32(v4))) == 1) &&
			((int32(d.DTRead32((v4 + 116)))) != 99) {
			v7 = d.DTRead32((fp + 36))
			v8 = (v6 + (int32(d.DTRead32((v4 + 124)))))
			v9 = ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((v4 + 128)))))
			v10 = (v8 + (int32(d.DTRead32((fp + 12)))))
			if v9 < (v9 + (int32(d.DTRead32((fp + 32))))) {
				v11 = (uint32((20 * v9)))
				d.DTWrite32(
					(fp + 4),
					(uint32((int32(d.DTRead32((fp + 32)))))))
			l2:
				for {
					v12 = (uint32(v8))
					if v8 < v10 {
					l3:
						for {
							if (((int32(d.DTRead32(v7))) != 0) && (v11 < 400)) &&
								(v12 < 20) {
								d.DTWrite32(
									((fp + 64) + ((uint32((int32((v11 + v12))))) * 4)),
									(uint32(((int32(d.DTRead32(((fp + 64) + ((uint32((int32((v11 + v12))))) * 4))))) + (int32(d.DTRead32(v7)))))))
							}
							v7 = (v7 + 4)
							v12 = (v12 + 1)
							if !((int32(v12)) < v10) {
								break l3
							}
						}
						v4 = d.DTRead32((fp + 0))
					}
					v11 = (v11 + 20)
					d.DTWrite32(
						(fp + 4),
						(uint32(((int32(d.DTRead32((fp + 4)))) - 1))))
					if !((int32(d.DTRead32((fp + 4)))) != 0) {
						break l2
					}
				}
			}
			v3 = (int32(d.DTRead32((fp + 16))))
		}
		v4 = (v4 + 156)
		v13 = ((int32(d.DTRead32((fp + 8)))) == 1)
		d.DTWrite32((fp + 0), v4)
		d.DTWrite32(
			(fp + 8),
			(uint32(((int32(d.DTRead32((fp + 8)))) - 1))))
		if !(!v13) {
			break l1
		}
	}
	v14 = 0
	v15 = 0
	v16 = (fp + 1664)
	v17 = (fp + 64)
l4:
	for {
		v18 = (uint32((int32(d.DTRead32(
			((v17 + (uint32(v3))) - (uint32((int32((fp + 64)))))))))))
		if (((v18 == (uint32(4294967295))) || (v18 <= 2)) || (v18 == 4)) &&
			((int32(d.DTRead32(v17))) >= 3) {
			d.DTWrite32(v16, (uint32(v15)))
			v14 = (v14 + 1)
			v16 = (v16 + 4)
		}
		v15 = (v15 + 1)
		v17 = (v17 + 4)
		if !(v15 < 400) {
			break l4
		}
	}
	v19 = 0
	v20 = ((fp + 64) + ((uint32((v14 + 399))) * 4))
l5:
	for {
		if v19 == 3 {
			d.DTWrite32(
				((fp + 44) + 12),
				(uint32((int32(d.DTRead32((fp + 20)))))))
		} else {
			v21 = DTCremI32(d.DTRand(), v14)
			v22 = (int32(d.DTRead32(v20)))
			v14 = (v14 - 1)
			v20 = (v20 - 4)
			v23 = ((fp + 1664) + ((uint32(v21)) * 4))
			v24 = (int32(d.DTRead32(v23)))
			d.DTWrite32(v23, (uint32(v22)))
			d.DTWrite32(
				((fp + 44) + ((uint32(v19)) * 4)),
				(uint32(v24)))
		}
		v19 = (v19 + 1)
		if !(v19 < 5) {
			break l5
		}
	}
	result = 0
	d.DTMemcpy(
		(uint32(((int32(d.DTRead32((fp + 28)))) + 2304))),
		(fp + 44),
		20)
	return result

}

func (d *DTRuntime) DT16130_f_10016ca0(this uint32) int32 {

	d.DT16130_f_10016940(this)
	return 0

}

func (d *DTRuntime) DT16130_f_10016cb0(this uint32, a2 uint32) int32 {

	var v2 uint32 = 0
	var v3 int32 = 0
	v2 = d.DTRead32((uint32(((int32(d.DTRead32(d.DTRead32(this)))) + 28))))
	d.DTWrite8(a2, 1)
	v3 = (int32(d.DTRead32((v2 + 1388))))
	d.DTWrite32((v2 + 1504), 1)
	d.DTWrite32((v2 + 1508), (uint32(v3)))
	d.DTWrite32((v2 + 1512), 35)
	return 0

}

func (d *DTRuntime) DT16130_f_10016cf0(this uint32, a2 uint32) int32 {

	var v2 int32 = 0
	var v3 uint32 = 0
	var v4 uint32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	var v7 int32 = 0
	var i uint32 = 0
	var v10 int32 = 0
	v2 = (int32(d.DTRead32(d.DTRead32(this))))
	v3 = d.DTRead32((uint32((v2 + 12))))
	v4 = d.DTRead32((uint32((v2 + 28))))
	v5 = (int32(d.DTRead32((v4 + 1388))))
	v6 = (v3 + ((uint32((179 * v5))) * 4))
	d.DTWrite8(a2, 0)
	if ((int32(d.DTRead32(v6))) == 1) && ((int32(d.DTRead32((v6 + 372)))) != 99) {
		v7 = 0
		i = (v6 + 592)
	l1:
		for {
			if !((int32(d.DTRead32(i))) != 36) {
				break l1
			}
			if func() int32 {

				t1 := (v7 + 1)
				v7 = t1
				return int32(t1)
			}() >= 3 {
				return 0
			}
			i = (i + 4)
		}
		d.DTWrite32((v4 + 1516), 0)
		if ((int32(d.DTRead32(v3))) == 1) &&
			((int32(d.DTRead32((v3 + 372)))) != 99) {
			d.DTWrite32((v4 + 1516), 1)
		}
		d.DTWrite32((v4 + 1520), 0)
		if ((int32(d.DTRead32((v3 + 716)))) == 1) &&
			((int32(d.DTRead32((v3 + 1088)))) != 99) {
			d.DTWrite32((v4 + 1520), 1)
		}
		d.DTWrite32((v4 + 1524), 0)
		if ((int32(d.DTRead32((v3 + 1432)))) == 1) &&
			((int32(d.DTRead32((v3 + 1804)))) != 99) {
			d.DTWrite32((v4 + 1524), 1)
		}
		d.DTWrite32((v4 + 1528), 0)
		if ((int32(d.DTRead32((v3 + 2148)))) == 1) &&
			((int32(d.DTRead32((v3 + 2520)))) != 99) {
			d.DTWrite32((v4 + 1528), 1)
		}
		d.DTWrite32((v4 + 1532), 0)
		if ((int32(d.DTRead32((v3 + 2864)))) == 1) &&
			((int32(d.DTRead32((v3 + 3236)))) != 99) {
			d.DTWrite32((v4 + 1532), 1)
		}
		if (int32(d.DTRead32((v4 + 1516)))) == 1 {
			v10 = (int32(d.DTRead32((v4 + 2072))))
			d.DTWrite32((v4 + 1504), 1)
			d.DTWrite32((v4 + 1508), (uint32(v5)))
			d.DTWrite32((v4 + 1512), 36)
			d.DTWrite32(
				(v4 + ((uint32((v10 + 393))) * 4)),
				0)
			d.DTWrite32(
				(v4 + ((uint32(((int32(d.DTRead32((v4 + 2072)))) + 418))) * 4)),
				1)
			d.DTWrite32(
				(v4 + ((uint32(((int32(d.DTRead32((v4 + 2072)))) + 443))) * 4)),
				6)
			d.DTWrite32(
				(v4 + ((uint32(((int32(d.DTRead32((v4 + 2072)))) + 468))) * 4)),
				(uint32((2 * (int32(d.DTRead32((v6 + 8))))))))
			{
				a0 := (v4 + ((uint32((func() int32 {

					t2 := (int32(d.DTRead32((v4 + 2072))))
					d.DTWrite32((v4 + 2072), (uint32((t2 + 1))))
					return int32(t2)
				}() + 493))) * 4))
				a1 := uint32(0)
				d.DTWrite32(a0, a1)
			}
			d.DTWrite8(a2, 1)
		}
	}
	return 0

}

func (d *DTRuntime) DT16130_f_10016e70(this uint32, a2 uint32) int32 {

	var v2 int32 = 0
	var v3 uint32 = 0
	var v4 uint32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	var v7 int32 = 0
	var i uint32 = 0
	var v10 int32 = 0
	v2 = (int32(d.DTRead32(d.DTRead32(this))))
	v3 = d.DTRead32((uint32((v2 + 12))))
	v4 = d.DTRead32((uint32((v2 + 28))))
	v5 = (int32(d.DTRead32((v4 + 1388))))
	v6 = (v3 + ((uint32((179 * v5))) * 4))
	d.DTWrite8(a2, 0)
	if ((int32(d.DTRead32(v6))) == 1) && ((int32(d.DTRead32((v6 + 372)))) != 99) {
		v7 = 0
		i = (v6 + 592)
	l1:
		for {
			if !((int32(d.DTRead32(i))) != 37) {
				break l1
			}
			if func() int32 {

				t1 := (v7 + 1)
				v7 = t1
				return int32(t1)
			}() >= 3 {
				return 0
			}
			i = (i + 4)
		}
		d.DTWrite32((v4 + 1516), 0)
		if ((int32(d.DTRead32(v3))) == 1) &&
			((int32(d.DTRead32((v3 + 372)))) != 99) {
			d.DTWrite32((v4 + 1516), 1)
		}
		d.DTWrite32((v4 + 1520), 0)
		if ((int32(d.DTRead32((v3 + 716)))) == 1) &&
			((int32(d.DTRead32((v3 + 1088)))) != 99) {
			d.DTWrite32((v4 + 1520), 1)
		}
		d.DTWrite32((v4 + 1524), 0)
		if ((int32(d.DTRead32((v3 + 1432)))) == 1) &&
			((int32(d.DTRead32((v3 + 1804)))) != 99) {
			d.DTWrite32((v4 + 1524), 1)
		}
		d.DTWrite32((v4 + 1528), 0)
		if ((int32(d.DTRead32((v3 + 2148)))) == 1) &&
			((int32(d.DTRead32((v3 + 2520)))) != 99) {
			d.DTWrite32((v4 + 1528), 1)
		}
		d.DTWrite32((v4 + 1532), 0)
		if ((int32(d.DTRead32((v3 + 2864)))) == 1) &&
			((int32(d.DTRead32((v3 + 3236)))) != 99) {
			d.DTWrite32((v4 + 1532), 1)
		}
		if (int32(d.DTRead32((v4 + 1516)))) == 1 {
			v10 = (int32(d.DTRead32((v4 + 2072))))
			d.DTWrite32((v4 + 1504), 1)
			d.DTWrite32((v4 + 1508), (uint32(v5)))
			d.DTWrite32((v4 + 1512), 37)
			d.DTWrite32(
				(v4 + ((uint32((v10 + 393))) * 4)),
				0)
			d.DTWrite32(
				(v4 + ((uint32(((int32(d.DTRead32((v4 + 2072)))) + 418))) * 4)),
				1)
			d.DTWrite32(
				(v4 + ((uint32(((int32(d.DTRead32((v4 + 2072)))) + 443))) * 4)),
				6)
			d.DTWrite32(
				(v4 + ((uint32(((int32(d.DTRead32((v4 + 2072)))) + 468))) * 4)),
				(uint32((2 * (int32(d.DTRead32((v6 + 8))))))))
			{
				a0 := (v4 + ((uint32((func() int32 {

					t2 := (int32(d.DTRead32((v4 + 2072))))
					d.DTWrite32((v4 + 2072), (uint32((t2 + 1))))
					return int32(t2)
				}() + 493))) * 4))
				a1 := uint32(0)
				d.DTWrite32(a0, a1)
			}
			d.DTWrite8(a2, 1)
		}
	}
	return 0

}

func (d *DTRuntime) DT16130_f_10016ff0(this uint32, a2 uint32) int32 {

	var v2 int32 = 0
	var v3 uint32 = 0
	var v4 uint32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	var v7 int32 = 0
	var i uint32 = 0
	var v10 int32 = 0
	var v11 int32 = 0
	var v12 uint32 = 0
	var v13 int32 = 0
	var v14 int32 = 0
	var v15 int32 = 0
	var v16 int32 = 0
	v2 = (int32(d.DTRead32(d.DTRead32(this))))
	v3 = d.DTRead32((uint32((v2 + 28))))
	v4 = d.DTRead32((uint32((v2 + 12))))
	v5 = (int32(d.DTRead32((v3 + 1388))))
	d.DTWrite8(a2, 0)
	v6 = (v4 + ((uint32((179 * v5))) * 4))
	if ((int32(d.DTRead32(v6))) == 1) && ((int32(d.DTRead32((v6 + 372)))) != 99) {
		v7 = 0
		i = (v6 + 644)
	l1:
		for {
			if !((int32(d.DTRead32(i))) != 44) {
				break l1
			}
			if func() int32 {

				t1 := (v7 + 1)
				v7 = t1
				return int32(t1)
			}() >= 3 {
				return 0
			}
			i = (i + 4)
		}
		d.DTWrite32((v3 + 1516), 0)
		if (((int32(d.DTRead32(v4))) == 1) &&
			((int32(d.DTRead32((v4 + 372)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 268))))),
				(int32(d.DTRead32((v4 + 220))))) < 30) {
			d.DTWrite32((v3 + 1516), 1)
		}
		d.DTWrite32((v3 + 1520), 0)
		if (((int32(d.DTRead32((v4 + 716)))) == 1) &&
			((int32(d.DTRead32((v4 + 1088)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 984))))),
				(int32(d.DTRead32((v4 + 936))))) < 30) {
			d.DTWrite32((v3 + 1520), 1)
		}
		d.DTWrite32((v3 + 1524), 0)
		if (((int32(d.DTRead32((v4 + 1432)))) == 1) &&
			((int32(d.DTRead32((v4 + 1804)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 1700))))),
				(int32(d.DTRead32((v4 + 1652))))) < 30) {
			d.DTWrite32((v3 + 1524), 1)
		}
		d.DTWrite32((v3 + 1528), 0)
		if (((int32(d.DTRead32((v4 + 2148)))) == 1) &&
			((int32(d.DTRead32((v4 + 2520)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 2416))))),
				(int32(d.DTRead32((v4 + 2368))))) < 30) {
			d.DTWrite32((v3 + 1528), 1)
		}
		d.DTWrite32((v3 + 1532), 0)
		if (((int32(d.DTRead32((v4 + 2864)))) == 1) &&
			((int32(d.DTRead32((v4 + 3236)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 3132))))),
				(int32(d.DTRead32((v4 + 3084))))) < 30) {
			d.DTWrite32((v3 + 1532), 1)
		}
		if (int32(d.DTRead32((v3 + 1524)))) == 1 {
			v10 = (int32(d.DTRead32((v3 + 2072))))
			d.DTWrite32((v3 + 1504), 1)
			d.DTWrite32((v3 + 1508), (uint32(v5)))
			d.DTWrite32((v3 + 1512), 44)
			d.DTWrite32(
				(v3 + ((uint32((v10 + 393))) * 4)),
				(uint32(v5)))
			d.DTWrite32(
				(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 418))) * 4)),
				1)
			d.DTWrite32(
				(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 443))) * 4)),
				6)
			d.DTWrite32(
				(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 468))) * 4)),
				(uint32((int32(d.DTRead32((v6 + 220)))))))
			d.DTWrite32(
				(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 493))) * 4)),
				0)
			v16 = (int32(d.DTRead32((v3 + 1512))))
			v15 = (int32(d.DTRead32((v3 + 1508))))
			d.DTWrite32(
				(v3 + 2072),
				(uint32(((int32(d.DTRead32((v3 + 2072)))) + 1))))
			d.DTInvoke(0x10007530, DTContext{This: uint32(this), A2: int32(v15), A3: int32(v16)})
			if ((int32(d.DTRead32(v6))) == 1) &&
				((int32(d.DTRead32((v6 + 372)))) != 99) {
				v11 = 0
				v12 = (v6 + 644)
			l2:
				for {
					if (int32(d.DTRead32(v12))) == 44 {
						break l2
					}
					v11 = (v11 + 1)
					v12 = (v12 + 4)
					if !(v11 < 3) {
						break l2
					}
				}
				v13 = ((int32(d.DTRead32((v6 + ((uint32((v11 + 164))) * 4))))) - 1)
				d.DTWrite32(
					(v6 + ((uint32((v11 + 164))) * 4)),
					(uint32(v13)))
				if v13 <= 0 {
					d.DTWrite32(
						(v6 + ((uint32((v11 + 161))) * 4)),
						0)
					v14 = (int32(d.DTRead32((v3 + 2280))))
					d.DTWrite32((v3 + 2188), 1)
					d.DTWrite32((v3 + 2192), 0)
					d.DTWrite32((v3 + 2196), (uint32(v5)))
					d.DTWrite32(
						(v3 + ((uint32((v14 + 550))) * 4)),
						44)
					d.DTWrite32(
						(v3 + 2280),
						(uint32(((int32(d.DTRead32((v3 + 2280)))) + 1))))
				}
			}
			d.DTWrite8(a2, 1)
		}
	}
	return 0

}

func (d *DTRuntime) DT16130_f_100172b0(this uint32, a2 uint32) int32 {

	var v2 int32 = 0
	var v3 uint32 = 0
	var v4 uint32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	var v7 int32 = 0
	var i uint32 = 0
	var v10 int32 = 0
	var v11 uint32 = 0
	var v12 int32 = 0
	var v13 int32 = 0
	var v15 uint32 = 0
	var v16 int32 = 0
	v2 = (int32(d.DTRead32(d.DTRead32(this))))
	v3 = d.DTRead32((uint32((v2 + 28))))
	v4 = d.DTRead32((uint32((v2 + 12))))
	v5 = (int32(d.DTRead32((v3 + 1388))))
	d.DTWrite8(a2, 0)
	v16 = v5
	v6 = (v4 + ((uint32((179 * v5))) * 4))
	v15 = v6
	if ((int32(d.DTRead32(v6))) == 1) && ((int32(d.DTRead32((v6 + 372)))) != 99) {
		v7 = 0
		i = (v6 + 644)
	l1:
		for {
			if !((int32(d.DTRead32(i))) != 45) {
				break l1
			}
			if func() int32 {

				t1 := (v7 + 1)
				v7 = t1
				return int32(t1)
			}() >= 3 {
				return 0
			}
			i = (i + 4)
		}
		d.DTWrite32((v3 + 1516), 0)
		if (((int32(d.DTRead32(v4))) == 1) &&
			((int32(d.DTRead32((v4 + 372)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 268))))),
				(int32(d.DTRead32((v4 + 220))))) < 30) {
			d.DTWrite32((v3 + 1516), 1)
		}
		d.DTWrite32((v3 + 1520), 0)
		if (((int32(d.DTRead32((v4 + 716)))) == 1) &&
			((int32(d.DTRead32((v4 + 1088)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 984))))),
				(int32(d.DTRead32((v4 + 936))))) < 30) {
			d.DTWrite32((v3 + 1520), 1)
		}
		d.DTWrite32((v3 + 1524), 0)
		if (((int32(d.DTRead32((v4 + 1432)))) == 1) &&
			((int32(d.DTRead32((v4 + 1804)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 1700))))),
				(int32(d.DTRead32((v4 + 1652))))) < 30) {
			d.DTWrite32((v3 + 1524), 1)
		}
		d.DTWrite32((v3 + 1528), 0)
		if (((int32(d.DTRead32((v4 + 2148)))) == 1) &&
			((int32(d.DTRead32((v4 + 2520)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 2416))))),
				(int32(d.DTRead32((v4 + 2368))))) < 30) {
			d.DTWrite32((v3 + 1528), 1)
		}
		d.DTWrite32((v3 + 1532), 0)
		if (((int32(d.DTRead32((v4 + 2864)))) == 1) &&
			((int32(d.DTRead32((v4 + 3236)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 3132))))),
				(int32(d.DTRead32((v4 + 3084))))) < 30) {
			d.DTWrite32((v3 + 1532), 1)
		}
		if (((((int32(d.DTRead32((v3 + 1516)))) == 1) ||
			((int32(d.DTRead32((v3 + 1520)))) == 1)) ||
			((int32(d.DTRead32((v3 + 1524)))) == 1)) ||
			((int32(d.DTRead32((v3 + 1528)))) == 1)) ||
			((int32(d.DTRead32((v3 + 1532)))) == 1) {
			d.DTWrite32((v3 + 1504), 1)
			d.DTWrite32((v3 + 1508), (uint32(v5)))
			d.DTWrite32((v3 + 1512), 45)
			d.DTWrite32((v3 + 1516), 0)
			if ((int32(d.DTRead32(v4))) == 1) &&
				((int32(d.DTRead32((v4 + 372)))) != 99) {
				d.DTWrite32((v3 + 1516), 1)
			}
			d.DTWrite32((v3 + 1520), 0)
			if ((int32(d.DTRead32((v4 + 716)))) == 1) &&
				((int32(d.DTRead32((v4 + 1088)))) != 99) {
				d.DTWrite32((v3 + 1520), 1)
			}
			d.DTWrite32((v3 + 1524), 0)
			if ((int32(d.DTRead32((v4 + 1432)))) == 1) &&
				((int32(d.DTRead32((v4 + 1804)))) != 99) {
				d.DTWrite32((v3 + 1524), 1)
			}
			d.DTWrite32((v3 + 1528), 0)
			if ((int32(d.DTRead32((v4 + 2148)))) == 1) &&
				((int32(d.DTRead32((v4 + 2520)))) != 99) {
				d.DTWrite32((v3 + 1528), 1)
			}
			d.DTWrite32((v3 + 1532), 0)
			if ((int32(d.DTRead32((v4 + 2864)))) == 1) &&
				((int32(d.DTRead32((v4 + 3236)))) != 99) {
				d.DTWrite32((v3 + 1532), 1)
			}
			if (int32(d.DTRead32((v3 + 1516)))) == 1 {
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 393))) * 4)),
					0)
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 418))) * 4)),
					1)
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 443))) * 4)),
					6)
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 468))) * 4)),
					100)
				{
					a0 := (v3 + ((uint32((func() int32 {

						t2 := (int32(d.DTRead32((v3 + 2072))))
						d.DTWrite32((v3 + 2072), (uint32((t2 + 1))))
						return int32(t2)
					}() + 493))) * 4))
					a1 := uint32(0)
					d.DTWrite32(a0, a1)
				}
			}
			if (int32(d.DTRead32((v3 + 1520)))) == 1 {
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 393))) * 4)),
					1)
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 418))) * 4)),
					1)
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 443))) * 4)),
					6)
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 468))) * 4)),
					100)
				{
					a0 := (v3 + ((uint32((func() int32 {

						t3 := (int32(d.DTRead32((v3 + 2072))))
						d.DTWrite32((v3 + 2072), (uint32((t3 + 1))))
						return int32(t3)
					}() + 493))) * 4))
					a1 := uint32(0)
					d.DTWrite32(a0, a1)
				}
			}
			if (int32(d.DTRead32((v3 + 1524)))) == 1 {
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 393))) * 4)),
					2)
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 418))) * 4)),
					1)
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 443))) * 4)),
					6)
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 468))) * 4)),
					100)
				{
					a0 := (v3 + ((uint32((func() int32 {

						t4 := (int32(d.DTRead32((v3 + 2072))))
						d.DTWrite32((v3 + 2072), (uint32((t4 + 1))))
						return int32(t4)
					}() + 493))) * 4))
					a1 := uint32(0)
					d.DTWrite32(a0, a1)
				}
			}
			if (int32(d.DTRead32((v3 + 1528)))) == 1 {
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 393))) * 4)),
					3)
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 418))) * 4)),
					1)
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 443))) * 4)),
					6)
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 468))) * 4)),
					100)
				{
					a0 := (v3 + ((uint32((func() int32 {

						t5 := (int32(d.DTRead32((v3 + 2072))))
						d.DTWrite32((v3 + 2072), (uint32((t5 + 1))))
						return int32(t5)
					}() + 493))) * 4))
					a1 := uint32(0)
					d.DTWrite32(a0, a1)
				}
			}
			if (int32(d.DTRead32((v3 + 1532)))) == 1 {
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 393))) * 4)),
					4)
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 418))) * 4)),
					1)
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 443))) * 4)),
					6)
				d.DTWrite32(
					(v3 + ((uint32(((int32(d.DTRead32((v3 + 2072)))) + 468))) * 4)),
					100)
				{
					a0 := (v3 + ((uint32((func() int32 {

						t6 := (int32(d.DTRead32((v3 + 2072))))
						d.DTWrite32((v3 + 2072), (uint32((t6 + 1))))
						return int32(t6)
					}() + 493))) * 4))
					a1 := uint32(0)
					d.DTWrite32(a0, a1)
				}
			}
			d.DTInvoke(0x10007530, DTContext{This: uint32(this), A2: int32((int32(d.DTRead32((v3 + 1508))))), A3: int32((int32(d.DTRead32((v3 + 1512)))))})
			if ((int32(d.DTRead32(v15))) == 1) &&
				((int32(d.DTRead32((v15 + 372)))) != 99) {
				v10 = 0
				v11 = (v15 + 644)
			l2:
				for {
					if (int32(d.DTRead32(v11))) == 45 {
						break l2
					}
					v10 = (v10 + 1)
					v11 = (v11 + 4)
					if !(v10 < 3) {
						break l2
					}
				}
				v12 = ((int32(d.DTRead32((v15 + ((uint32((v10 + 164))) * 4))))) - 1)
				d.DTWrite32(
					(v15 + ((uint32((v10 + 164))) * 4)),
					(uint32(v12)))
				if v12 <= 0 {
					d.DTWrite32(
						(v15 + ((uint32((v10 + 161))) * 4)),
						0)
					v13 = (int32(d.DTRead32((v3 + 2280))))
					d.DTWrite32((v3 + 2188), 1)
					d.DTWrite32((v3 + 2192), 0)
					d.DTWrite32((v3 + 2196), (uint32(v16)))
					d.DTWrite32(
						(v3 + ((uint32((v13 + 550))) * 4)),
						45)
					d.DTWrite32(
						(v3 + 2280),
						(uint32(((int32(d.DTRead32((v3 + 2280)))) + 1))))
				}
			}
			d.DTWrite8(a2, 1)
		}
	}
	return 0

}

func (d *DTRuntime) DT16130_f_10017790(this uint32, a2 uint32) int32 {

	var v2 int32 = 0
	var v3 uint32 = 0
	var v4 uint32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	var v7 int32 = 0
	var i uint32 = 0
	var v10 int32 = 0
	var v11 int32 = 0
	var v12 int32 = 0
	var v13 int32 = 0
	var v14 uint32 = 0
	var v15 int32 = 0
	var v16 int32 = 0
	var v18 uint32 = 0
	v2 = (int32(d.DTRead32(d.DTRead32(this))))
	v3 = d.DTRead32((uint32((v2 + 28))))
	v4 = d.DTRead32((uint32((v2 + 12))))
	v5 = (int32(d.DTRead32((v3 + 1388))))
	d.DTWrite8(a2, 0)
	v6 = (v4 + ((uint32((179 * v5))) * 4))
	v18 = v6
	if ((int32(d.DTRead32(v6))) == 1) && ((int32(d.DTRead32((v6 + 372)))) != 99) {
		v7 = 0
		i = (v6 + 644)
	l1:
		for {
			if !((int32(d.DTRead32(i))) != 46) {
				break l1
			}
			if func() int32 {

				t1 := (v7 + 1)
				v7 = t1
				return int32(t1)
			}() >= 3 {
				return 0
			}
			i = (i + 4)
		}
		d.DTWrite32((v3 + 1516), 0)
		if (((int32(d.DTRead32(v4))) == 1) &&
			((int32(d.DTRead32((v4 + 372)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 268))))),
				(int32(d.DTRead32((v4 + 220))))) < 30) {
			d.DTWrite32((v3 + 1516), 1)
		}
		d.DTWrite32((v3 + 1520), 0)
		if (((int32(d.DTRead32((v4 + 716)))) == 1) &&
			((int32(d.DTRead32((v4 + 1088)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 984))))),
				(int32(d.DTRead32((v4 + 936))))) < 30) {
			d.DTWrite32((v3 + 1520), 1)
		}
		d.DTWrite32((v3 + 1524), 0)
		if (((int32(d.DTRead32((v4 + 1432)))) == 1) &&
			((int32(d.DTRead32((v4 + 1804)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 1700))))),
				(int32(d.DTRead32((v4 + 1652))))) < 30) {
			d.DTWrite32((v3 + 1524), 1)
		}
		d.DTWrite32((v3 + 1528), 0)
		if (((int32(d.DTRead32((v4 + 2148)))) == 1) &&
			((int32(d.DTRead32((v4 + 2520)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 2416))))),
				(int32(d.DTRead32((v4 + 2368))))) < 30) {
			d.DTWrite32((v3 + 1528), 1)
		}
		d.DTWrite32((v3 + 1532), 0)
		if (((int32(d.DTRead32((v4 + 2864)))) == 1) &&
			((int32(d.DTRead32((v4 + 3236)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 3132))))),
				(int32(d.DTRead32((v4 + 3084))))) < 30) {
			d.DTWrite32((v3 + 1532), 1)
		}
		v10 = (int32(d.DTRead32((v3 + 1516))))
		if ((((v10 == 1) || ((int32(d.DTRead32((v3 + 1520)))) == 1)) ||
			((int32(d.DTRead32((v3 + 1524)))) == 1)) ||
			((int32(d.DTRead32((v3 + 1528)))) == 1)) ||
			((int32(d.DTRead32((v3 + 1532)))) == 1) {
			d.DTWrite32((v3 + 1504), 1)
			d.DTWrite32((v3 + 1508), (uint32(v5)))
			d.DTWrite32((v3 + 1512), 46)
			v11 = 100
			if (v10 == 1) &&
				(DTCdivI32(
					(100*(int32(d.DTRead32((v4 + 268))))),
					(int32(d.DTRead32((v4 + 220))))) < 100) {
				v11 = DTCdivI32(
					(100 * (int32(d.DTRead32((v4 + 268))))),
					(int32(d.DTRead32((v4 + 220)))))
				v12 = 0
			} else {
				v12 = (int32(a2))
			}
			if ((int32(d.DTRead32((v3 + 1520)))) == 1) &&
				(DTCdivI32(
					(100*(int32(d.DTRead32((v4 + 984))))),
					(int32(d.DTRead32((v4 + 936))))) < v11) {
				v11 = DTCdivI32(
					(100 * (int32(d.DTRead32((v4 + 984))))),
					(int32(d.DTRead32((v4 + 936)))))
				v12 = 1
			}
			if ((int32(d.DTRead32((v3 + 1524)))) == 1) &&
				(DTCdivI32(
					(100*(int32(d.DTRead32((v4 + 1700))))),
					(int32(d.DTRead32((v4 + 1652))))) < v11) {
				v11 = DTCdivI32(
					(100 * (int32(d.DTRead32((v4 + 1700))))),
					(int32(d.DTRead32((v4 + 1652)))))
				v12 = 2
			}
			if ((int32(d.DTRead32((v3 + 1528)))) == 1) &&
				(DTCdivI32(
					(100*(int32(d.DTRead32((v4 + 2416))))),
					(int32(d.DTRead32((v4 + 2368))))) < v11) {
				v11 = DTCdivI32(
					(100 * (int32(d.DTRead32((v4 + 2416))))),
					(int32(d.DTRead32((v4 + 2368)))))
				v12 = 3
			}
			if ((int32(d.DTRead32((v3 + 1532)))) == 1) &&
				(DTCdivI32(
					(100*(int32(d.DTRead32((v4 + 3132))))),
					(int32(d.DTRead32((v4 + 3084))))) < v11) {
				v12 = 4
			}
			d.DTWrite32((v3 + 1516), 0)
			d.DTWrite32((v3 + 1520), 0)
			d.DTWrite32((v3 + 1524), 0)
			d.DTWrite32((v3 + 1528), 0)
			d.DTWrite32((v3 + 1532), 0)
		s2:
			for {

			b2_5:
				for {

				b2_4:
					for {

					b2_3:
						for {

						b2_2:
							for {

							b2_1:
								for {

								b2_0:
									for {

										switch v12 {
										case 0:
											break b2_0
										case 1:
											break b2_1
										case 2:
											break b2_2
										case 3:
											break b2_3
										case 4:
											break b2_4
										default:
											break b2_5
										}

										break b2_0
									}
									d.DTWrite32((v3 + 1516), 1)
									break s2

									break b2_1
								}
								d.DTWrite32((v3 + 1520), 1)
								break s2

								break b2_2
							}
							d.DTWrite32((v3 + 1524), 1)
							break s2

							break b2_3
						}
						d.DTWrite32((v3 + 1528), 1)
						break s2

						break b2_4
					}
					d.DTWrite32((v3 + 1532), 1)
					break s2

					break b2_5
				}
				break s2

				break s2
			}
			if (int32(d.DTRead32((v3 + 1516)))) == 1 {
				d.DTInvoke(0x1000a260, DTContext{This: uint32(this), A2: int32(v5), A3: int32(0), A4: int32(46)})
			} else {
				if (int32(d.DTRead32((v3 + 1520)))) == 1 {
					d.DTInvoke(0x1000a260, DTContext{This: uint32(this), A2: int32(v5), A3: int32(1), A4: int32(46)})
				} else {
					if (int32(d.DTRead32((v3 + 1524)))) == 1 {
						d.DTInvoke(0x1000a260, DTContext{This: uint32(this), A2: int32(v5), A3: int32(2), A4: int32(46)})
					} else {
						if (int32(d.DTRead32((v3 + 1528)))) == 1 {
							d.DTInvoke(0x1000a260, DTContext{This: uint32(this), A2: int32(v5), A3: int32(3), A4: int32(46)})
						} else {
							if (int32(d.DTRead32((v3 + 1532)))) == 1 {
								d.DTInvoke(0x1000a260, DTContext{This: uint32(this), A2: int32(v5), A3: int32(4), A4: int32(46)})
							}
						}
					}
				}
			}
			d.DTInvoke(0x10007530, DTContext{This: uint32(this), A2: int32((int32(d.DTRead32((v3 + 1508))))), A3: int32((int32(d.DTRead32((v3 + 1512)))))})
			if ((int32(d.DTRead32(v18))) == 1) &&
				((int32(d.DTRead32((v18 + 372)))) != 99) {
				v13 = 0
				v14 = (v18 + 644)
			l3:
				for {
					if (int32(d.DTRead32(v14))) == 46 {
						break l3
					}
					v13 = (v13 + 1)
					v14 = (v14 + 4)
					if !(v13 < 3) {
						break l3
					}
				}
				v15 = ((int32(d.DTRead32((v18 + ((uint32((v13 + 164))) * 4))))) - 1)
				d.DTWrite32(
					(v18 + ((uint32((v13 + 164))) * 4)),
					(uint32(v15)))
				if v15 <= 0 {
					d.DTWrite32(
						(v18 + ((uint32((v13 + 161))) * 4)),
						0)
					v16 = (int32(d.DTRead32((v3 + 2280))))
					d.DTWrite32((v3 + 2188), 1)
					d.DTWrite32((v3 + 2192), 0)
					d.DTWrite32((v3 + 2196), (uint32(v5)))
					d.DTWrite32(
						(v3 + ((uint32((v16 + 550))) * 4)),
						46)
					d.DTWrite32(
						(v3 + 2280),
						(uint32(((int32(d.DTRead32((v3 + 2280)))) + 1))))
				}
			}
			d.DTWrite8(a2, 1)
		}
	}
	return 0

}

func (d *DTRuntime) DT16130_f_10017ba0(this uint32, a2 uint32) int32 {

	var v2 int32 = 0
	var v3 uint32 = 0
	var v4 uint32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	var v7 int32 = 0
	var i uint32 = 0
	var v10 int32 = 0
	var v11 int32 = 0
	var v12 int32 = 0
	var v13 int32 = 0
	var v14 uint32 = 0
	var v15 int32 = 0
	var v16 int32 = 0
	var v18 uint32 = 0
	v2 = (int32(d.DTRead32(d.DTRead32(this))))
	v3 = d.DTRead32((uint32((v2 + 28))))
	v4 = d.DTRead32((uint32((v2 + 12))))
	v5 = (int32(d.DTRead32((v3 + 1388))))
	d.DTWrite8(a2, 0)
	v6 = (v4 + ((uint32((179 * v5))) * 4))
	v18 = v6
	if ((int32(d.DTRead32(v6))) == 1) && ((int32(d.DTRead32((v6 + 372)))) != 99) {
		v7 = 0
		i = (v6 + 644)
	l1:
		for {
			if !((int32(d.DTRead32(i))) != 47) {
				break l1
			}
			if func() int32 {

				t1 := (v7 + 1)
				v7 = t1
				return int32(t1)
			}() >= 3 {
				return 0
			}
			i = (i + 4)
		}
		d.DTWrite32((v3 + 1516), 0)
		if (((int32(d.DTRead32(v4))) == 1) &&
			((int32(d.DTRead32((v4 + 372)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 268))))),
				(int32(d.DTRead32((v4 + 220))))) < 30) {
			d.DTWrite32((v3 + 1516), 1)
		}
		d.DTWrite32((v3 + 1520), 0)
		if (((int32(d.DTRead32((v4 + 716)))) == 1) &&
			((int32(d.DTRead32((v4 + 1088)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 984))))),
				(int32(d.DTRead32((v4 + 936))))) < 30) {
			d.DTWrite32((v3 + 1520), 1)
		}
		d.DTWrite32((v3 + 1524), 0)
		if (((int32(d.DTRead32((v4 + 1432)))) == 1) &&
			((int32(d.DTRead32((v4 + 1804)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 1700))))),
				(int32(d.DTRead32((v4 + 1652))))) < 30) {
			d.DTWrite32((v3 + 1524), 1)
		}
		d.DTWrite32((v3 + 1528), 0)
		if (((int32(d.DTRead32((v4 + 2148)))) == 1) &&
			((int32(d.DTRead32((v4 + 2520)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 2416))))),
				(int32(d.DTRead32((v4 + 2368))))) < 30) {
			d.DTWrite32((v3 + 1528), 1)
		}
		d.DTWrite32((v3 + 1532), 0)
		if (((int32(d.DTRead32((v4 + 2864)))) == 1) &&
			((int32(d.DTRead32((v4 + 3236)))) != 99)) &&
			(DTCdivI32(
				(100*(int32(d.DTRead32((v4 + 3132))))),
				(int32(d.DTRead32((v4 + 3084))))) < 30) {
			d.DTWrite32((v3 + 1532), 1)
		}
		v10 = (int32(d.DTRead32((v3 + 1516))))
		if ((((v10 == 1) || ((int32(d.DTRead32((v3 + 1520)))) == 1)) ||
			((int32(d.DTRead32((v3 + 1524)))) == 1)) ||
			((int32(d.DTRead32((v3 + 1528)))) == 1)) ||
			((int32(d.DTRead32((v3 + 1532)))) == 1) {
			d.DTWrite32((v3 + 1504), 1)
			d.DTWrite32((v3 + 1508), (uint32(v5)))
			d.DTWrite32((v3 + 1512), 47)
			v11 = 100
			if (v10 == 1) &&
				(DTCdivI32(
					(100*(int32(d.DTRead32((v4 + 268))))),
					(int32(d.DTRead32((v4 + 220))))) < 100) {
				v11 = DTCdivI32(
					(100 * (int32(d.DTRead32((v4 + 268))))),
					(int32(d.DTRead32((v4 + 220)))))
				v12 = 0
			} else {
				v12 = (int32(a2))
			}
			if ((int32(d.DTRead32((v3 + 1520)))) == 1) &&
				(DTCdivI32(
					(100*(int32(d.DTRead32((v4 + 984))))),
					(int32(d.DTRead32((v4 + 936))))) < v11) {
				v11 = DTCdivI32(
					(100 * (int32(d.DTRead32((v4 + 984))))),
					(int32(d.DTRead32((v4 + 936)))))
				v12 = 1
			}
			if ((int32(d.DTRead32((v3 + 1524)))) == 1) &&
				(DTCdivI32(
					(100*(int32(d.DTRead32((v4 + 1700))))),
					(int32(d.DTRead32((v4 + 1652))))) < v11) {
				v11 = DTCdivI32(
					(100 * (int32(d.DTRead32((v4 + 1700))))),
					(int32(d.DTRead32((v4 + 1652)))))
				v12 = 2
			}
			if ((int32(d.DTRead32((v3 + 1528)))) == 1) &&
				(DTCdivI32(
					(100*(int32(d.DTRead32((v4 + 2416))))),
					(int32(d.DTRead32((v4 + 2368))))) < v11) {
				v11 = DTCdivI32(
					(100 * (int32(d.DTRead32((v4 + 2416))))),
					(int32(d.DTRead32((v4 + 2368)))))
				v12 = 3
			}
			if ((int32(d.DTRead32((v3 + 1532)))) == 1) &&
				(DTCdivI32(
					(100*(int32(d.DTRead32((v4 + 3132))))),
					(int32(d.DTRead32((v4 + 3084))))) < v11) {
				v12 = 4
			}
			d.DTWrite32((v3 + 1516), 0)
			d.DTWrite32((v3 + 1520), 0)
			d.DTWrite32((v3 + 1524), 0)
			d.DTWrite32((v3 + 1528), 0)
			d.DTWrite32((v3 + 1532), 0)
		s2:
			for {

			b2_5:
				for {

				b2_4:
					for {

					b2_3:
						for {

						b2_2:
							for {

							b2_1:
								for {

								b2_0:
									for {

										switch v12 {
										case 0:
											break b2_0
										case 1:
											break b2_1
										case 2:
											break b2_2
										case 3:
											break b2_3
										case 4:
											break b2_4
										default:
											break b2_5
										}

										break b2_0
									}
									d.DTWrite32((v3 + 1516), 1)
									break s2

									break b2_1
								}
								d.DTWrite32((v3 + 1520), 1)
								break s2

								break b2_2
							}
							d.DTWrite32((v3 + 1524), 1)
							break s2

							break b2_3
						}
						d.DTWrite32((v3 + 1528), 1)
						break s2

						break b2_4
					}
					d.DTWrite32((v3 + 1532), 1)
					break s2

					break b2_5
				}
				break s2

				break s2
			}
			if (int32(d.DTRead32((v3 + 1516)))) == 1 {
				d.DTInvoke(0x1000a260, DTContext{This: uint32(this), A2: int32(v5), A3: int32(0), A4: int32(47)})
			} else {
				if (int32(d.DTRead32((v3 + 1520)))) == 1 {
					d.DTInvoke(0x1000a260, DTContext{This: uint32(this), A2: int32(v5), A3: int32(1), A4: int32(47)})
				} else {
					if (int32(d.DTRead32((v3 + 1524)))) == 1 {
						d.DTInvoke(0x1000a260, DTContext{This: uint32(this), A2: int32(v5), A3: int32(2), A4: int32(47)})
					} else {
						if (int32(d.DTRead32((v3 + 1528)))) == 1 {
							d.DTInvoke(0x1000a260, DTContext{This: uint32(this), A2: int32(v5), A3: int32(3), A4: int32(47)})
						} else {
							if (int32(d.DTRead32((v3 + 1532)))) == 1 {
								d.DTInvoke(0x1000a260, DTContext{This: uint32(this), A2: int32(v5), A3: int32(4), A4: int32(47)})
							}
						}
					}
				}
			}
			d.DTInvoke(0x10007530, DTContext{This: uint32(this), A2: int32((int32(d.DTRead32((v3 + 1508))))), A3: int32((int32(d.DTRead32((v3 + 1512)))))})
			if ((int32(d.DTRead32(v18))) == 1) &&
				((int32(d.DTRead32((v18 + 372)))) != 99) {
				v13 = 0
				v14 = (v18 + 644)
			l3:
				for {
					if (int32(d.DTRead32(v14))) == 47 {
						break l3
					}
					v13 = (v13 + 1)
					v14 = (v14 + 4)
					if !(v13 < 3) {
						break l3
					}
				}
				v15 = ((int32(d.DTRead32((v18 + ((uint32((v13 + 164))) * 4))))) - 1)
				d.DTWrite32(
					(v18 + ((uint32((v13 + 164))) * 4)),
					(uint32(v15)))
				if v15 <= 0 {
					d.DTWrite32(
						(v18 + ((uint32((v13 + 161))) * 4)),
						0)
					v16 = (int32(d.DTRead32((v3 + 2280))))
					d.DTWrite32((v3 + 2188), 1)
					d.DTWrite32((v3 + 2192), 0)
					d.DTWrite32((v3 + 2196), (uint32(v5)))
					d.DTWrite32(
						(v3 + ((uint32((v16 + 550))) * 4)),
						47)
					d.DTWrite32(
						(v3 + 2280),
						(uint32(((int32(d.DTRead32((v3 + 2280)))) + 1))))
				}
			}
			d.DTWrite8(a2, 1)
		}
	}
	return 0

}

func (d *DTRuntime) DT16130_f_10017fb0(this uint32, a2 uint32) int32 {
	fp := d.DTEnter(16)
	r := d.DT16130_f_10017fb0_body(fp, this, a2)
	d.DTLeave(16)
	return r
}

func (d *DTRuntime) DT16130_f_10017fb0_body(fp uint32, this uint32, a2 uint32) int32 {

	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 uint32 = 0
	var v5 int32 = 0
	var v7 uint32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v2 = d.DTRead32(d.DTRead32(this))
				d.DTWrite32((fp + 2), this)
				v3 = (uint32((int32(d.DTRead32((v2 + 28))))))
				v4 = (uint32((int32(d.DTRead32((v2 + 12))))))
				v5 = (int32(d.DTRead32((v3 + 1388))))
				d.DTWrite8(a2, 0)
				d.DTInvoke(0x10007420, DTContext{This: uint32(this), A2: int32(v5), A3: int32((fp + 1)), A4: int32((fp + 0))})
				if ((int32((int8(d.DTRead8((fp + 1)))))) == 1) ||
					((int32((int8(d.DTRead8((fp + 0)))))) == 1) {
					bb = 1
				} else {
					bb = 2
				}
			}
		case 1:
			{
				d.DTWrite32((v3 + 1516), 0)
				if (((int32(d.DTRead32(v4))) == 1) &&
					((int32(d.DTRead32((v4 + 372)))) != 99)) &&
					(DTCdivI32(
						(100*(int32(d.DTRead32((v4 + 268))))),
						(int32(d.DTRead32((v4 + 220))))) < 30) {
					bb = 3
				} else {
					bb = 4
				}
			}
		case 2:
			{
				return 0
			}
		case 3:
			{
				d.DTWrite32((v3 + 1516), 1)
				bb = 4
			}
		case 4:
			{
				d.DTWrite32((v3 + 1520), 0)
				if (((int32(d.DTRead32((v4 + 716)))) == 1) &&
					((int32(d.DTRead32((v4 + 1088)))) != 99)) &&
					(DTCdivI32(
						(100*(int32(d.DTRead32((v4 + 984))))),
						(int32(d.DTRead32((v4 + 936))))) < 30) {
					bb = 5
				} else {
					bb = 6
				}
			}
		case 5:
			{
				d.DTWrite32((v3 + 1520), 1)
				bb = 6
			}
		case 6:
			{
				d.DTWrite32((v3 + 1524), 0)
				if (((int32(d.DTRead32((v4 + 1432)))) == 1) &&
					((int32(d.DTRead32((v4 + 1804)))) != 99)) &&
					(DTCdivI32(
						(100*(int32(d.DTRead32((v4 + 1700))))),
						(int32(d.DTRead32((v4 + 1652))))) < 30) {
					bb = 7
				} else {
					bb = 8
				}
			}
		case 7:
			{
				d.DTWrite32((v3 + 1524), 1)
				bb = 8
			}
		case 8:
			{
				d.DTWrite32((v3 + 1528), 0)
				if (((int32(d.DTRead32((v4 + 2148)))) == 1) &&
					((int32(d.DTRead32((v4 + 2520)))) != 99)) &&
					(DTCdivI32(
						(100*(int32(d.DTRead32((v4 + 2416))))),
						(int32(d.DTRead32((v4 + 2368))))) < 30) {
					bb = 9
				} else {
					bb = 10
				}
			}
		case 9:
			{
				d.DTWrite32((v3 + 1528), 1)
				bb = 10
			}
		case 10:
			{
				d.DTWrite32((v3 + 1532), 0)
				if (((int32(d.DTRead32((v4 + 2864)))) == 1) &&
					((int32(d.DTRead32((v4 + 3236)))) != 99)) &&
					(DTCdivI32(
						(100*(int32(d.DTRead32((v4 + 3132))))),
						(int32(d.DTRead32((v4 + 3084))))) < 30) {
					bb = 11
				} else {
					bb = 12
				}
			}
		case 11:
			{
				d.DTWrite32((v3 + 1532), 1)
				bb = 12
			}
		case 12:
			{
				t1 := v5
				switch t1 {
				case 0:
					bb = 14
				case 1:
					bb = 15
				case 2:
					bb = 16
				case 3:
					bb = 17
				default:
					bb = 13
				}
			}
		case 13:
			{
				if (v5 == 4) && ((int32(d.DTRead32((v3 + 1532)))) == 1) {
					bb = 35
				} else {
					bb = 36
				}
			}
		case 14:
			{
				if (int32(d.DTRead32((v3 + 1516)))) != 1 {
					bb = 18
				} else {
					bb = 19
				}
			}
		case 15:
			{
				if (int32(d.DTRead32((v3 + 1520)))) != 1 {
					bb = 23
				} else {
					bb = 24
				}
			}
		case 16:
			{
				if (int32(d.DTRead32((v3 + 1524)))) != 1 {
					bb = 27
				} else {
					bb = 28
				}
			}
		case 17:
			{
				if (int32(d.DTRead32((v3 + 1528)))) != 1 {
					bb = 31
				} else {
					bb = 32
				}
			}
		case 18:
			{
				return 0
			}
		case 19:
			{
				bb = 21
			}
		case 20:
			{
				bb = 19
			}
		case 21:
			{
				d.DTWrite32((v3 + 1516), 0)
				d.DTWrite32((v3 + 1520), 0)
				d.DTWrite32((v3 + 1524), 0)
				d.DTWrite32((v3 + 1528), 0)
				d.DTWrite32((v3 + 1532), 0)
				t2 := v5
				switch t2 {
				case 0:
					bb = 38
				case 1:
					bb = 39
				case 2:
					bb = 40
				case 3:
					bb = 41
				case 4:
					bb = 42
				default:
					bb = 43
				}
			}
		case 22:
			{
				bb = 15
			}
		case 23:
			{
				return 0
			}
		case 24:
			{
				bb = 21
			}
		case 25:
			{
				bb = 24
			}
		case 26:
			{
				bb = 16
			}
		case 27:
			{
				return 0
			}
		case 28:
			{
				bb = 21
			}
		case 29:
			{
				bb = 28
			}
		case 30:
			{
				bb = 17
			}
		case 31:
			{
				return 0
			}
		case 32:
			{
				bb = 21
			}
		case 33:
			{
				bb = 32
			}
		case 34:
			{
				bb = 13
			}
		case 35:
			{
				bb = 21
			}
		case 36:
			{
				bb = 2
			}
		case 37:
			{
				d.DTWrite32((v3 + 1504), 1)
				d.DTWrite32((v3 + 1508), (uint32(v5)))
				d.DTWrite32((v3 + 1512), 46)
				v7 = d.DTRead32((fp + 2))
				d.DTInvoke(0x1000a260, DTContext{This: uint32(d.DTRead32((fp + 2))), A2: int32(v5), A3: int32(v5), A4: int32(46)})
				if (int32((int8(d.DTRead8((fp + 0)))))) == 1 {
					bb = 50
				} else {
					bb = 52
				}
			}
		case 38:
			{
				d.DTWrite32((v3 + 1516), 1)
				bb = 37
			}
		case 39:
			{
				d.DTWrite32((v3 + 1520), 1)
				bb = 37
			}
		case 40:
			{
				d.DTWrite32((v3 + 1524), 1)
				bb = 37
			}
		case 41:
			{
				d.DTWrite32((v3 + 1528), 1)
				bb = 37
			}
		case 42:
			{
				d.DTWrite32((v3 + 1532), 1)
				bb = 37
			}
		case 43:
			{
				bb = 37
			}
		case 44:
			{
				bb = 39
			}
		case 45:
			{
				bb = 40
			}
		case 46:
			{
				bb = 41
			}
		case 47:
			{
				bb = 42
			}
		case 48:
			{
				bb = 43
			}
		case 49:
			{
				bb = 37
			}
		case 50:
			{
				d.DTInvoke(0x10007480, DTContext{This: uint32(v7), A2: int32(v5), A3: int32(0), A4: int32(1)})
				bb = 51
			}
		case 51:
			{
				d.DTWrite8(a2, 1)
				bb = 36
			}
		case 52:
			{
				if (int32((int8(d.DTRead8((fp + 1)))))) == 1 {
					bb = 53
				} else {
					bb = 54
				}
			}
		case 53:
			{
				d.DTInvoke(0x10007480, DTContext{This: uint32(v7), A2: int32(v5), A3: int32(1), A4: int32(0)})
				bb = 54
			}
		case 54:
			{
				bb = 51
			}
		case 55:
			{
				return 0
			}
		default:
			panic("unreachable")
		}
	}

}

func (d *DTRuntime) DT16130_f_10018250(this uint32, a2 uint32) int32 {

	var v2 uint32 = 0
	var v3 int32 = 0
	v2 = d.DTRead32((uint32(((int32(d.DTRead32(d.DTRead32(this)))) + 28))))
	d.DTWrite8(a2, 1)
	v3 = (int32(d.DTRead32((v2 + 1388))))
	d.DTWrite32((v2 + 1504), 1)
	d.DTWrite32((v2 + 1508), (uint32(v3)))
	d.DTWrite32((v2 + 1512), 48)
	d.DTWrite32((v2 + 1516), 1)
	return 0

}

func (d *DTRuntime) DT16130_f_10018290(this uint32, a2 int32, a3 uint32) int32 {
	fp := d.DTEnter(32)
	r := d.DT16130_f_10018290_body(fp, this, a2, a3)
	d.DTLeave(32)
	return r
}

func (d *DTRuntime) DT16130_f_10018290_body(fp uint32, this uint32, a2 int32, a3 uint32) int32 {

	var v4 uint32 = 0
	v4 = d.DTRead32((uint32(((int32(d.DTRead32(d.DTRead32(this)))) + 28))))
	d.DTWrite8(a3, 1)
	d.DTInvoke(0x100064e0, DTContext{This: uint32(this), A2: int32((fp + 12)), A3: int32((int32((fp + 0)))), A4: int32(0), A5: int32(a2), A6: 0})
	d.DTInvoke(0x10009340, DTContext{This: uint32(this), A2: int32(a2), A3: int32((int32(d.DTRead32((v4 + 2360))))), A4: int32((fp + 12)), A5: int32((int32((fp + 0))))})
	d.DTWrite32((v4 + 1416), 0)
	d.DTWrite32((v4 + 1420), (uint32(a2)))
	d.DTWrite32((v4 + 1504), 1)
	d.DTWrite32((v4 + 1508), (uint32(a2)))
	d.DTWrite32((v4 + 1512), 48)
	d.DTWrite32((v4 + 1516), 0)
	return 0

}

func (d *DTRuntime) DT16130_f_10018320(this uint32, a2 int32, a3 uint32) int32 {

	var v4 uint32 = 0
	v4 = d.DTRead32((uint32(((int32(d.DTRead32(d.DTRead32(this)))) + 28))))
	if DTCremI32(d.DTRand(), 100) >= 30 {
		d.DTWrite8(a3, 0)
	} else {
		d.DT16130_f_10018290(this, a2, a3)
		d.DTWrite32((v4 + 1508), (uint32(a2)))
		d.DTWrite32((v4 + 1504), 1)
		d.DTWrite32((v4 + 1512), 49)
	}
	return 0

}

func (d *DTRuntime) DT16130_f_10018380(this uint32, a2 uint32) int32 {

	var v2 uint32 = 0
	var v3 int32 = 0
	v2 = d.DTRead32((uint32(((int32(d.DTRead32(d.DTRead32(this)))) + 28))))
	v3 = (int32(d.DTRead32((v2 + 1388))))
	d.DTWrite8(a2, 1)
	d.DTWrite32((v2 + 1504), 1)
	d.DTWrite32((v2 + 1508), (uint32((v3 + 5))))
	d.DTWrite32((v2 + 1512), 51)
	return 0

}

func (d *DTRuntime) DT16130_f_100183c0(this uint32, a2 uint32) int32 {

	var v2 uint32 = 0
	var v3 int32 = 0
	v2 = d.DTRead32((uint32(((int32(d.DTRead32(d.DTRead32(this)))) + 28))))
	v3 = (int32(d.DTRead32((v2 + 1388))))
	d.DTWrite8(a2, 1)
	d.DTWrite32((v2 + 1504), 1)
	d.DTWrite32((v2 + 1508), (uint32((v3 + 5))))
	d.DTWrite32((v2 + 1512), 52)
	return 0

}

func (d *DTRuntime) DT16130_f_10018400(this uint32, a2 uint32) int32 {

	var v2 uint32 = 0
	var v3 int32 = 0
	v2 = d.DTRead32((uint32(((int32(d.DTRead32(d.DTRead32(this)))) + 28))))
	v3 = (int32(d.DTRead32((v2 + 1388))))
	d.DTWrite8(a2, 1)
	d.DTWrite32((v2 + 1504), 1)
	d.DTWrite32((v2 + 1508), (uint32((v3 + 5))))
	d.DTWrite32((v2 + 1512), 53)
	d.DT16130_f_10018440(this)
	return 0

}

func (d *DTRuntime) DT16130_f_10018440(this uint32) int32 {
	fp := d.DTEnter(1952)
	r := d.DT16130_f_10018440_body(fp, this)
	d.DTLeave(1952)
	return r
}

func (d *DTRuntime) DT16130_f_10018440_body(fp uint32, this uint32) int32 {

	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 int32 = 0
	var v7 int32 = 0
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
	var v25 int32 = 0
	var v26 int32 = 0
	var v27 int32 = 0
	var v28 uint32 = 0
	var v29 uint32 = 0
	var v30 uint32 = 0
	var v31 int32 = 0
	var v32 uint32 = 0
	var v33 int32 = 0
	var v34 int32 = 0
	var v35 uint32 = 0
	var v36 uint32 = 0
	var v37 int32 = 0
	var v38 int32 = 0
	var v39 uint32 = 0
	var v40 int32 = 0
	var v41 uint32 = 0
	var v42 int32 = 0
	var v43 int32 = 0
	var v44 bool = false
	var v45 int32 = 0
	var v46 int32 = 0
	var v47 int32 = 0
	var v48 uint32 = 0
	var v49 uint32 = 0
	var v50 int32 = 0
	var v51 bool = false
	var v52 uint32 = 0
	var v53 uint32 = 0
	var v54 uint32 = 0
	var v55 int32 = 0
	var v56 int32 = 0
	var v57 int32 = 0
	var v58 uint32 = 0
	var v59 int32 = 0
	var v60 int32 = 0
	var v61 int32 = 0
	var v62 uint32 = 0
	var v63 int32 = 0
	var v64 uint32 = 0
	var i uint32 = 0
	var v66 int32 = 0
	var v67 int32 = 0
	var v68 int32 = 0
	var v69 int32 = 0
	var v70 uint32 = 0
	var v71 uint32 = 0
	var v72 int32 = 0
	var v73 int8 = 0
	var v74 int32 = 0
	var v75 int32 = 0
	var v76 int32 = 0
	var v77 int32 = 0
	var v78 int32 = 0
	var v79 int32 = 0
	var v80 int32 = 0
	var v81 uint32 = 0
	var v83 uint32 = 0
	var v84 int32 = 0
	var v85 int32 = 0
	var v86 uint32 = 0
	var v87 int32 = 0
	var v88 int32 = 0
	var v89 uint32 = 0
	var v90 int64 = 0
	var v91 int32 = 0
	var v92 int32 = 0
	var v93 int32 = 0
	var v94 int32 = 0
	var v95 int32 = 0
	var v96 uint32 = 0
	var v97 int32 = 0
	var v98 uint32 = 0
	var v99 int32 = 0
	var v100 int32 = 0
	var v101 uint32 = 0
	var v102 int32 = 0
	var v103 int32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v2 = d.DTRead32(this)
				d.DTWrite32((fp + 96), this)
				v3 = (uint32((int32(d.DTRead32(v2)))))
				v4 = (int32(d.DTRead32((v3 + 20))))
				v5 = (int32(d.DTRead32((v3 + 12))))
				d.DTWrite32(
					(fp + 104),
					(uint32((int32(d.DTRead32((v3 + 28)))))))
				d.DTWrite32((fp + 28), (uint32(v5)))
				d.DTWrite32((fp + 0), (uint32((v4 + 4840))))
				d.DTWrite32(
					(fp + 84),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 104)) + 1388)))))))
				v103 = (int32(d.DTRead32((d.DTRead32((fp + 104)) + 1384))))
				d.DTWrite32(
					(fp + 44),
					(uint32((int32(d.DTRead32(
						(uint32(((v5 + (156 * (int32(d.DTRead32((fp + 84)))))) + 3724)))))))))
				v6 = (int32(d.DTRead32(
					(uint32(((v5 + (156 * (int32(d.DTRead32((fp + 84)))))) + 3728))))))
				d.DTWrite32(
					(fp + 112),
					(uint32((int32(d.DTRead32(
						(uint32(((v5 + (156 * (int32(d.DTRead32((fp + 84)))))) + 3732)))))))))
				d.DTWrite32((fp + 88), (uint32(v4)))
				d.DTWrite32((fp + 12), (uint32(v6)))
				d.DTInvoke(0x100064e0, DTContext{This: uint32(this), A2: int32((fp + 120)), A3: int32((int32((fp + 140)))), A4: int32(v103), A5: int32((int32(d.DTRead32((fp + 84))))), A6: 0})
				d.DTWrite32((fp + 108), d.DTRead32((fp + 128)))
				d.DTWrite32(
					(fp + 80),
					(uint32((int32(d.DTRead32((fp + 124)))))))
				d.DTWrite32(
					(fp + 68),
					(uint32((int32(d.DTRead32((fp + 132)))))))
				d.DTWrite32(
					(fp + 116),
					(uint32((int32(d.DTRead32((fp + 136)))))))
				d.DTInvoke(0x10006940, DTContext{This: uint32(this), A2: int32((fp + 92)), A3: int32((int32(d.DTRead32((fp + 124))))), A4: int32((int32(d.DTRead32((fp + 128))))), A5: int32((int32(d.DTRead32((fp + 132))))), A6: int32((int32(d.DTRead32((fp + 136)))))})
				d.DTWrite32(
					(fp + 56),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 92)) + 4)))))))
				d.DTWrite32(
					(fp + 76),
					(uint32((int32(d.DTRead32(d.DTRead32((fp + 92))))))))
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 92)) + 12)))))))
				d.DTWrite32(
					(fp + 36),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 92)) + 8)))))))
				d.DTWrite32(
					(fp + 60),
					(d.DTRead32((fp + 92)) + 16))
				d.DTWrite32((fp + 48), (fp + 252))
				v7 = 0
				v8 = (uint32((v5 + 3600)))
				d.DTWrite32((fp + 16), 0)
				d.DTWrite32((fp + 100), (uint32((v5 + 3600))))
				d.DTWrite32((fp + 4), (uint32((v5 + 3600))))
				d.DTWrite32((fp + 8), 0)
				d.DTWrite32((fp + 72), (fp + 152))
				bb = 1
			}
		case 1:
			{
				if ((int32(d.DTRead32(v8))) == 1) &&
					((int32(d.DTRead32((v8 + 116)))) != 99) {
					bb = 4
				} else {
					bb = 5
				}
			}
		case 2:
			{
				if v7 < 20 {
					bb = 1
				} else {
					bb = 3
				}
			}
		case 3:
			{
				if (int32(d.DTRead32((fp + 16)))) <= 0 {
					bb = 33
				} else {
					bb = 34
				}
			}
		case 4:
			{
				v9 = ((int32(d.DTRead32((fp + 76)))) + (int32(d.DTRead32((v8 + 124)))))
				v10 = ((int32(d.DTRead32((fp + 56)))) + (int32(d.DTRead32((v8 + 128)))))
				v11 = (v9 + (int32(d.DTRead32((fp + 36)))))
				d.DTWrite32(
					(fp + 64),
					(uint32((v10 + (int32(d.DTRead32((fp + 40))))))))
				v12 = d.DTRead32((fp + 60))
				d.DTWrite8((fp + 54), 0)
				d.DTWrite8((fp + 55), 0)
				d.DTWrite32((fp + 32), (uint32(v10)))
				if v10 >= (v10 + (int32(d.DTRead32((fp + 40))))) {
					bb = 6
				} else {
					bb = 8
				}
			}
		case 5:
			{
				v8 = (v8 + 156)
				v7 = (v7 + 1)
				d.DTWrite32((fp + 4), v8)
				d.DTWrite32((fp + 8), (uint32(v7)))
				bb = 2
			}
		case 6:
			{
				v7 = (int32(d.DTRead32((fp + 8))))
				bb = 7
			}
		case 7:
			{
				if v7 != (int32(d.DTRead32((fp + 84)))) {
					bb = 27
				} else {
					bb = 28
				}
			}
		case 8:
			{
				v13 = (uint32((20 * v10)))
				bb = 9
			}
		case 9:
			{
				v14 = (uint32(v9))
				if v9 < v11 {
					bb = 12
				} else {
					bb = 13
				}
			}
		case 10:
			{
				if (int32(d.DTRead32((fp + 32)))) <
					(int32(d.DTRead32((fp + 64)))) {
					bb = 9
				} else {
					bb = 11
				}
			}
		case 11:
			{
				v7 = (int32(d.DTRead32((fp + 8))))
				v8 = d.DTRead32((fp + 4))
				bb = 7
			}
		case 12:
			{
				bb = 14
			}
		case 13:
			{
				v13 = (v13 + 20)
				d.DTWrite32(
					(fp + 32),
					(uint32(((int32(d.DTRead32((fp + 32)))) + 1))))
				bb = 10
			}
		case 14:
			{
				if (int32(d.DTRead32(v12))) != 0 {
					bb = 17
				} else {
					bb = 18
				}
			}
		case 15:
			{
				if (int32(v14)) < (v9 + (int32(d.DTRead32((fp + 36))))) {
					bb = 14
				} else {
					bb = 16
				}
			}
		case 16:
			{
				bb = 13
			}
		case 17:
			{
				if (v13 < 400) && (v14 < 20) {
					bb = 19
				} else {
					bb = 20
				}
			}
		case 18:
			{
				v12 = (v12 + 4)
				v14 = (v14 + 1)
				v11 = (v9 + (int32(d.DTRead32((fp + 36)))))
				bb = 15
			}
		case 19:
			{
				v15 = (int32((4 * (v13 + v14))))
				if (int32(d.DTRead32((uint32((v15 + v4)))))) !=
					(-(1)) {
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
				v16 = (int32(d.DTRead32((uint32(((v15 + v4) + 3200))))))
				if (v16 == (-(1))) ||
					(v16 == ((int32(d.DTRead32((fp + 84)))) + 5)) {
					bb = 23
				} else {
					bb = 24
				}
			}
		case 22:
			{
				bb = 20
			}
		case 23:
			{
				d.DTWrite8((fp + 54), 1)
				if (v14 == (uint32((int32(d.DTRead32((fp + 44))))))) &&
					((int32(d.DTRead32((fp + 32)))) ==
						(int32(d.DTRead32((fp + 12))))) {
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
				d.DTWrite8((fp + 55), 1)
				bb = 26
			}
		case 26:
			{
				bb = 24
			}
		case 27:
			{
				if (int32((int8(d.DTRead8((fp + 54)))))) == 1 {
					bb = 29
				} else {
					bb = 30
				}
			}
		case 28:
			{
				bb = 5
			}
		case 29:
			{
				d.DTWrite32(d.DTRead32((fp + 72)), (uint32(v7)))
				d.DTWrite32(
					(fp + 16),
					(uint32(((int32(d.DTRead32((fp + 16)))) + 1))))
				d.DTWrite32(
					(fp + 72),
					(d.DTRead32((fp + 72)) + 4))
				bb = 30
			}
		case 30:
			{
				if (int32((int8(d.DTRead8((fp + 55)))))) == 1 {
					bb = 31
				} else {
					bb = 32
				}
			}
		case 31:
			{
				{
					a0 := (func() uint32 {

						t1 := d.DTRead32((fp + 48))
						d.DTWrite32((fp + 48), (t1 + 4))
						return uint32(t1)
					}())
					a1 := (uint32(v7))
					d.DTWrite32(a0, a1)
				}
				bb = 32
			}
		case 32:
			{
				bb = 28
			}
		case 33:
			{
				v83 = d.DTRead32((fp + 100))
				v84 = 0
				v85 = 0
				v86 = (fp + 152)
				bb = 35
			}
		case 34:
			{
				v17 = 0
				v18 = 9999
				d.DTWrite32((fp + 32), 0)
				v19 = (fp + 152)
				bb = 61
			}
		case 35:
			{
				if (((int32(d.DTRead32(v83))) == 1) &&
					((int32(d.DTRead32((v83 + 116)))) != 99)) &&
					(v85 != (int32(d.DTRead32((fp + 84))))) {
					bb = 38
				} else {
					bb = 39
				}
			}
		case 36:
			{
				if v85 < 20 {
					bb = 35
				} else {
					bb = 37
				}
			}
		case 37:
			{
				d.DTWrite32((fp + 16), (uint32(v84)))
				if v84 <= 0 {
					bb = 40
				} else {
					bb = 42
				}
			}
		case 38:
			{
				d.DTWrite32(v86, (uint32(v85)))
				v84 = (v84 + 1)
				v86 = (v86 + 4)
				bb = 39
			}
		case 39:
			{
				v83 = (v83 + 156)
				v85 = (v85 + 1)
				bb = 36
			}
		case 40:
			{
				{
					a0 := (fp + 48)
					a1 := (uint32(DTCremI32(d.DTRand(), 20)))
					d.DTWrite32(a0, a1)
				}
				v93 = DTCremI32(d.DTRand(), 20)
				bb = 41
			}
		case 41:
			{
				v94 = 0
				v95 = (int32(d.DTRead32((uint32(((int32(d.DTRead32((fp + 88)))) + 6440))))))
				d.DTWrite32((fp + 4), 0)
				if v95 > 0 {
					bb = 48
				} else {
					bb = 49
				}
			}
		case 42:
			{
				v87 = 0
				v88 = 9999
				d.DTWrite32((fp + 32), 0)
				v89 = (fp + 152)
				bb = 43
			}
		case 43:
			{
				v90 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 28)))) + (156 * (int32(d.DTRead32(v89))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v91 = (int32(((((int64((uint32(((uint64(v90)) >> 32))))) ^ v90) - (int64((uint32(((uint64(v90)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 28)))) + (156 * (int32(d.DTRead32(v89))))) + 3728)))))) - (int32(d.DTRead32((fp + 12)))))))))))
				if v91 < v88 {
					bb = 46
				} else {
					bb = 47
				}
			}
		case 44:
			{
				if v87 < (int32(d.DTRead32((fp + 16)))) {
					bb = 43
				} else {
					bb = 45
				}
			}
		case 45:
			{
				v92 = (int32(d.DTRead32(((fp + 152) + ((uint32((int32(d.DTRead32((fp + 32)))))) * 4)))))
				v93 = (int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 28)))) + (156 * v92)) + 3728))))))
				d.DTWrite32(
					(fp + 48),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 28)))) + (156 * v92)) + 3724)))))))))
				bb = 41
			}
		case 46:
			{
				v88 = v91
				d.DTWrite32((fp + 32), (uint32(v87)))
				bb = 47
			}
		case 47:
			{
				v87 = (v87 + 1)
				v89 = (v89 + 4)
				bb = 44
			}
		case 48:
			{
				d.DTMemcpy(
					(fp + 352),
					d.DTRead32((fp + 0)),
					(uint32((4 * v95))))
				v94 = v95
				d.DTWrite32((fp + 4), (uint32(v95)))
				bb = 49
			}
		case 49:
			{
				d.DTWrite32((fp + 20), 9999)
				d.DTWrite32((fp + 24), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 8), 0)
				if v94 > 0 {
					bb = 50
				} else {
					bb = 51
				}
			}
		case 50:
			{
				d.DTWrite32((fp + 56), (fp + 352))
				bb = 52
			}
		case 51:
			{
				v101 = d.DTRead32((fp + 104))
				v102 = (int32(d.DTRead32(((fp + 352) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4)))))
				d.DTWrite32(
					(d.DTRead32((fp + 104)) + 1552),
					(uint32(v102)))
				d.DTWrite32((v101 + 1540), 2)
				d.DTWrite32((v101 + 1556), (uint32(4294967295)))
				d.DTWrite32((v101 + 1544), (uint32(DTCremI32(v102, 20))))
				d.DTWrite32((v101 + 1548), (uint32(DTCdivI32(v102, 20))))
				return 0
			}
		case 52:
			{
				v96 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 48)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 56))))),
					20)))))
				v97 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 56))))),
					(-(20)))
				v98 = (uint32(dt16130_abs((v93 + v97))))
				v99 = dt16130_abs((int32((v96 - v98))))
				v100 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 12)))) + v97)) + dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 56))))),
					20)))))) + (6 * (v98 + v96)))))
				if v100 >= (int32(d.DTRead32((fp + 20)))) {
					bb = 55
				} else {
					bb = 57
				}
			}
		case 53:
			{
				if v44 {
					bb = 52
				} else {
					bb = 54
				}
			}
		case 54:
			{
				bb = 51
			}
		case 55:
			{
				if (v100 == (int32(d.DTRead32((fp + 20))))) &&
					(v99 < (int32(d.DTRead32((fp + 24))))) {
					bb = 58
				} else {
					bb = 59
				}
			}
		case 56:
			{
				v44 = (func() int32 {

					t2 := ((int32(d.DTRead32((fp + 8)))) + 1)
					d.DTWrite32((fp + 8), (uint32(t2)))
					return int32(t2)
				}() < (int32(d.DTRead32((fp + 4)))))
				d.DTWrite32(
					(fp + 56),
					(d.DTRead32((fp + 56)) + 4))
				bb = 53
			}
		case 57:
			{
				d.DTWrite32((fp + 20), (uint32(v100)))
				d.DTWrite32((fp + 24), (uint32(v99)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 8)))))))
				bb = 56
			}
		case 58:
			{
				d.DTWrite32((fp + 24), (uint32(v99)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 8)))))))
				bb = 59
			}
		case 59:
			{
				bb = 56
			}
		case 60:
			{
				bb = 34
			}
		case 61:
			{
				v20 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 28)))) + (156 * (int32(d.DTRead32(v19))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v21 = (int32(((((int64((uint32(((uint64(v20)) >> 32))))) ^ v20) - (int64((uint32(((uint64(v20)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 28)))) + (156 * (int32(d.DTRead32(v19))))) + 3728)))))) - (int32(d.DTRead32((fp + 12)))))))))))
				if v21 < v18 {
					bb = 64
				} else {
					bb = 65
				}
			}
		case 62:
			{
				if v17 < (int32(d.DTRead32((fp + 16)))) {
					bb = 61
				} else {
					bb = 63
				}
			}
		case 63:
			{
				v22 = d.DTRead32((fp + 60))
				v23 = 0
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32(
					(fp + 100),
					(uint32((int32(d.DTRead32(((fp + 152) + ((uint32((int32(d.DTRead32((fp + 32)))))) * 4))))))))
				d.DTWrite32(
					(fp + 48),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 28)))) + (156 * (int32(d.DTRead32((fp + 100)))))) + 3724)))))))))
				v24 = ((int32(d.DTRead32((fp + 48)))) + (int32(d.DTRead32((fp + 76)))))
				d.DTWrite32(
					(fp + 16),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 28)))) + (156 * (int32(d.DTRead32((fp + 100)))))) + 3728)))))))))
				v25 = ((int32(d.DTRead32((fp + 56)))) + (int32(d.DTRead32((fp + 16)))))
				v26 = (((int32(d.DTRead32((fp + 48)))) + (int32(d.DTRead32((fp + 76))))) + (int32(d.DTRead32((fp + 36)))))
				v27 = (((int32(d.DTRead32((fp + 56)))) + (int32(d.DTRead32((fp + 16))))) + (int32(d.DTRead32((fp + 40)))))
				if ((int32(d.DTRead32((fp + 56)))) + (int32(d.DTRead32((fp + 16))))) <
					v27 {
					bb = 66
				} else {
					bb = 67
				}
			}
		case 64:
			{
				v18 = v21
				d.DTWrite32((fp + 32), (uint32(v17)))
				bb = 65
			}
		case 65:
			{
				v17 = (v17 + 1)
				v19 = (v19 + 4)
				bb = 62
			}
		case 66:
			{
				v28 = (uint32((20 * v25)))
				d.DTWrite32((fp + 28), (uint32((v27 - v25))))
				bb = 68
			}
		case 67:
			{
				if (((((d.DTRead32((fp + 108)) < 4) ||
					(d.DTRead32((fp + 108)) == 5)) ||
					(d.DTRead32((fp + 108)) == 6)) ||
					(d.DTRead32((fp + 108)) == 7)) ||
					(d.DTRead32((fp + 108)) == 8)) ||
					(d.DTRead32((fp + 108)) == 9) {
					bb = 84
				} else {
					bb = 86
				}
			}
		case 68:
			{
				if v24 < v26 {
					bb = 71
				} else {
					bb = 72
				}
			}
		case 69:
			{
				if (int32(d.DTRead32((fp + 28)))) != 0 {
					bb = 68
				} else {
					bb = 70
				}
			}
		case 70:
			{
				bb = 67
			}
		case 71:
			{
				v29 = ((fp + 352) + ((uint32(v23)) * 4))
				bb = 73
			}
		case 72:
			{
				v28 = (v28 + 20)
				d.DTWrite32(
					(fp + 28),
					(uint32(((int32(d.DTRead32((fp + 28)))) - 1))))
				bb = 69
			}
		case 73:
			{
				if (int32(d.DTRead32(v22))) != 0 {
					bb = 76
				} else {
					bb = 77
				}
			}
		case 74:
			{
				if v24 < v26 {
					bb = 73
				} else {
					bb = 75
				}
			}
		case 75:
			{
				v23 = (int32(d.DTRead32((fp + 4))))
				v24 = ((int32(d.DTRead32((fp + 48)))) + (int32(d.DTRead32((fp + 76)))))
				bb = 72
			}
		case 76:
			{
				if (v28 < 400) && ((uint32(v24)) < 20) {
					bb = 78
				} else {
					bb = 79
				}
			}
		case 77:
			{
				v26 = (((int32(d.DTRead32((fp + 48)))) + (int32(d.DTRead32((fp + 76))))) + (int32(d.DTRead32((fp + 36)))))
				v22 = (v22 + 4)
				v24 = (v24 + 1)
				bb = 74
			}
		case 78:
			{
				v30 = (v28 + (uint32(v24)))
				if (int32(d.DTRead32(
					((uint32((int32(d.DTRead32((fp + 88)))))) + (4 * (v28 + (uint32(v24)))))))) !=
					(-(1)) {
					bb = 80
				} else {
					bb = 81
				}
			}
		case 79:
			{
				bb = 77
			}
		case 80:
			{
				v31 = (int32(d.DTRead32(
					(((uint32((int32(d.DTRead32((fp + 88)))))) + (4 * v30)) + 3200))))
				if (v31 == (-(1))) ||
					(v31 == ((int32(d.DTRead32((fp + 84)))) + 5)) {
					bb = 82
				} else {
					bb = 83
				}
			}
		case 81:
			{
				bb = 79
			}
		case 82:
			{
				d.DTWrite32(
					func() uint32 {

						t3 := v29
						v29 = (t3 + 4)
						return uint32(t3)
					}(),
					v30)
				d.DTWrite32(
					(fp + 4),
					(uint32(((int32(d.DTRead32((fp + 4)))) + 1))))
				bb = 83
			}
		case 83:
			{
				bb = 81
			}
		case 84:
			{
				d.DTWrite32((fp + 20), 9999)
				d.DTWrite32((fp + 24), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 8), 0)
				if v23 > 0 {
					bb = 87
				} else {
					bb = 88
				}
			}
		case 85:
			{
				d.DTWrite32((fp + 32), (uint32(v38)))
				bb = 99
			}
		case 86:
			{
				if d.DTRead32((fp + 108)) != 4 {
					bb = 97
				} else {
					bb = 98
				}
			}
		case 87:
			{
				d.DTWrite32((fp + 28), (fp + 352))
				bb = 89
			}
		case 88:
			{
				d.DTWrite32(
					(fp + 28),
					(uint32((int32(d.DTRead32(((fp + 352) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				d.DTWrite32(
					(fp + 44),
					(uint32(DTCremI32((int32(d.DTRead32((fp + 28)))), 20))))
				v38 = DTCdivI32((int32(d.DTRead32((fp + 28)))), 20)
				bb = 85
			}
		case 89:
			{
				v39 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 48)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 28))))),
					20)))))
				v40 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 28))))),
					(-(20)))
				v41 = (uint32(dt16130_abs((v40 + (int32(d.DTRead32((fp + 16))))))))
				v42 = dt16130_abs((int32((v39 - v41))))
				v43 = (int32(((uint32((dt16130_abs((v40 + (int32(d.DTRead32((fp + 12)))))) + dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 28))))),
					20)))))) + (6 * (v41 + v39)))))
				if v43 >= (int32(d.DTRead32((fp + 20)))) {
					bb = 92
				} else {
					bb = 94
				}
			}
		case 90:
			{
				if v44 {
					bb = 89
				} else {
					bb = 91
				}
			}
		case 91:
			{
				bb = 88
			}
		case 92:
			{
				if (v43 == (int32(d.DTRead32((fp + 20))))) &&
					(v42 < (int32(d.DTRead32((fp + 24))))) {
					bb = 95
				} else {
					bb = 96
				}
			}
		case 93:
			{
				v44 = (func() int32 {

					t4 := ((int32(d.DTRead32((fp + 8)))) + 1)
					d.DTWrite32((fp + 8), (uint32(t4)))
					return int32(t4)
				}() < (int32(d.DTRead32((fp + 4)))))
				d.DTWrite32(
					(fp + 28),
					(d.DTRead32((fp + 28)) + 4))
				bb = 90
			}
		case 94:
			{
				d.DTWrite32((fp + 20), (uint32(v43)))
				d.DTWrite32((fp + 24), (uint32(v42)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 8)))))))
				bb = 93
			}
		case 95:
			{
				d.DTWrite32((fp + 24), (uint32(v42)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 8)))))))
				bb = 96
			}
		case 96:
			{
				bb = 93
			}
		case 97:
			{
				bb = 99
			}
		case 98:
			{
				d.DTWrite32((fp + 20), 9999)
				d.DTWrite32((fp + 24), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 8), 0)
				if v23 > 0 {
					bb = 101
				} else {
					bb = 102
				}
			}
		case 99:
			{
				if (int32(d.DTRead32((fp + 80)))) <= 0 {
					bb = 113
				} else {
					bb = 114
				}
			}
		case 100:
			{
				bb = 98
			}
		case 101:
			{
				v32 = (fp + 352)
				bb = 103
			}
		case 102:
			{
				d.DTWrite32(
					(fp + 28),
					(uint32((int32(d.DTRead32(((fp + 352) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				d.DTWrite32(
					(fp + 44),
					(uint32(DTCremI32((int32(d.DTRead32((fp + 28)))), 20))))
				v38 = DTCdivI32((int32(d.DTRead32((fp + 28)))), 20)
				bb = 85
			}
		case 103:
			{
				v33 = DTCdivI32((int32(d.DTRead32(v32))), (-(20)))
				v34 = (dt16130_abs((v33 + (int32(d.DTRead32((fp + 12)))))) + dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32((int32(d.DTRead32(v32))), 20))))
				v35 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 48)))) - DTCremI32((int32(d.DTRead32(v32))), 20)))))
				v36 = (uint32(dt16130_abs((v33 + (int32(d.DTRead32((fp + 16))))))))
				v37 = dt16130_abs((int32((v35 - v36))))
				if (v36 + v35) != 2 {
					bb = 106
				} else {
					bb = 107
				}
			}
		case 104:
			{
				if (int32(d.DTRead32((fp + 8)))) <
					(int32(d.DTRead32((fp + 4)))) {
					bb = 103
				} else {
					bb = 105
				}
			}
		case 105:
			{
				bb = 102
			}
		case 106:
			{
				v34 = (int32(((uint32(v34)) + (6 * (v36 + v35)))))
				bb = 107
			}
		case 107:
			{
				if v34 >= (int32(d.DTRead32((fp + 20)))) {
					bb = 108
				} else {
					bb = 110
				}
			}
		case 108:
			{
				if (v34 == (int32(d.DTRead32((fp + 20))))) &&
					(v37 < (int32(d.DTRead32((fp + 24))))) {
					bb = 111
				} else {
					bb = 112
				}
			}
		case 109:
			{
				v32 = (v32 + 4)
				d.DTWrite32(
					(fp + 8),
					(uint32(((int32(d.DTRead32((fp + 8)))) + 1))))
				bb = 104
			}
		case 110:
			{
				d.DTWrite32((fp + 20), (uint32(v34)))
				d.DTWrite32((fp + 24), (uint32(v37)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 8)))))))
				bb = 109
			}
		case 111:
			{
				d.DTWrite32((fp + 24), (uint32(v37)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 8)))))))
				bb = 112
			}
		case 112:
			{
				bb = 109
			}
		case 113:
			{
				v56 = (int32(d.DTRead32((fp + 44))))
				v57 = (int32(d.DTRead32((fp + 32))))
				v61 = (int32(d.DTRead32((fp + 88))))
				v59 = (int32(d.DTRead32((fp + 76))))
				v60 = (int32(d.DTRead32((fp + 56))))
				bb = 115
			}
		case 114:
			{
				d.DTWrite32((fp + 36), 9999)
				d.DTWrite32(
					(fp + 92),
					d.DTRead32(
						(d.DTRead32((fp + 96)) + ((uint32(((int32(d.DTRead32((fp + 80)))) + 3))) * 4))))
				d.DTWrite32(
					(fp + 4),
					(d.DTRead32((fp + 92)) + 16))
				v45 = ((int32(d.DTRead32((fp + 32)))) + (int32(d.DTRead32((d.DTRead32((fp + 92)) + 4)))))
				d.DTWrite32(
					(fp + 72),
					(uint32(((int32(d.DTRead32((fp + 44)))) + (int32(d.DTRead32(d.DTRead32((fp + 92)))))))))
				d.DTWrite32(
					(fp + 0),
					(uint32(((int32(d.DTRead32((fp + 72)))) + (int32(d.DTRead32((d.DTRead32((fp + 92)) + 8))))))))
				v46 = (v45 + (int32(d.DTRead32((d.DTRead32((fp + 92)) + 12)))))
				d.DTWrite32((fp + 64), (uint32(v46)))
				d.DTWrite32((fp + 20), 0)
				d.DTWrite32((fp + 24), 0)
				if d.DTRead32((fp + 108)) != 0 {
					bb = 117
				} else {
					bb = 118
				}
			}
		case 115:
			{
				d.DTWrite32((fp + 56), (uint32((v56 + v59))))
				v62 = d.DTRead32((fp + 60))
				d.DTWrite32(
					(fp + 0),
					(uint32((((int32(d.DTRead32((fp + 36)))) + v56) + v59))))
				v63 = (v60 + v57)
				if v63 < (v63 + (int32(d.DTRead32((fp + 40))))) {
					bb = 181
				} else {
					bb = 182
				}
			}
		case 116:
			{
				bb = 114
			}
		case 117:
			{
				if d.DTRead32((fp + 108)) != 2 {
					bb = 119
				} else {
					bb = 120
				}
			}
		case 118:
			{
				if v45 >= v46 {
					bb = 152
				} else {
					bb = 153
				}
			}
		case 119:
			{
				bb = 121
			}
		case 120:
			{
				d.DTWrite32(
					(fp + 8),
					(uint32(((int32(d.DTRead32((fp + 32)))) + (int32(d.DTRead32((d.DTRead32((fp + 92)) + 4))))))))
				if v45 >= v46 {
					bb = 123
				} else {
					bb = 124
				}
			}
		case 121:
			{
				v56 = DTCremI32((int32(d.DTRead32((fp + 24)))), 20)
				v57 = DTCdivI32((int32(d.DTRead32((fp + 24)))), 20)
				if d.DTRead32((fp + 108)) != 0 {
					bb = 175
				} else {
					bb = 177
				}
			}
		case 122:
			{
				bb = 120
			}
		case 123:
			{
				bb = 121
			}
		case 124:
			{
				d.DTWrite32((fp + 12), (uint32((20 * v45))))
				d.DTWrite32(
					(fp + 60),
					(uint32(((int32(d.DTRead32((fp + 16)))) - v45))))
				bb = 126
			}
		case 125:
			{
				bb = 124
			}
		case 126:
			{
				if 1 != 0 {
					bb = 127
				} else {
					bb = 128
				}
			}
		case 127:
			{
				v52 = (uint32(((int32(d.DTRead32((fp + 44)))) + (int32(d.DTRead32(d.DTRead32((fp + 92))))))))
				if (int32(d.DTRead32((fp + 72)))) <
					(int32(d.DTRead32((fp + 0)))) {
					bb = 129
				} else {
					bb = 130
				}
			}
		case 128:
			{
				d.DTWrite32(
					(fp + 40),
					(uint32(((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 72))))))))
				bb = 136
			}
		case 129:
			{
				bb = 128
			}
		case 130:
			{
				bb = 132
			}
		case 131:
			{
				bb = 130
			}
		case 132:
			{
				v44 = (func() int32 {

					t5 := ((int32(d.DTRead32((fp + 8)))) + 1)
					d.DTWrite32((fp + 8), (uint32(t5)))
					return int32(t5)
				}() < (int32(d.DTRead32((fp + 64)))))
				d.DTWrite32(
					(fp + 12),
					(d.DTRead32((fp + 12)) + 20))
				d.DTWrite32(
					(fp + 60),
					(uint32(((int32(d.DTRead32((fp + 60)))) - 1))))
				if !v44 {
					bb = 133
				} else {
					bb = 134
				}
			}
		case 133:
			{
				bb = 121
			}
		case 134:
			{
				bb = 126
			}
		case 135:
			{
				bb = 134
			}
		case 136:
			{
				if 1 != 0 {
					bb = 137
				} else {
					bb = 138
				}
			}
		case 137:
			{
				if (((!((int32(d.DTRead32(d.DTRead32((fp + 4))))) != 0)) ||
					(d.DTRead32((fp + 12)) >= 400)) ||
					(v52 >= 20)) ||
					(((int32(d.DTRead32((fp + 8)))) !=
						(int32(d.DTRead32((fp + 16))))) &&
						(v52 != (uint32((int32(d.DTRead32((fp + 48)))))))) {
					bb = 139
				} else {
					bb = 140
				}
			}
		case 138:
			{
				bb = 118
			}
		case 139:
			{
				bb = 141
			}
		case 140:
			{
				v53 = (uint32(dt16130_abs((int32(d.DTRead32((fp + 40)))))))
				v54 = (uint32(dt16130_abs((int32(d.DTRead32((fp + 60)))))))
				v55 = dt16130_abs((int32((v53 - v54))))
				if (int32((v54 + v53))) >=
					(int32(d.DTRead32((fp + 36)))) {
					bb = 143
				} else {
					bb = 145
				}
			}
		case 141:
			{
				v52 = (v52 + 1)
				d.DTWrite32(
					(fp + 4),
					(d.DTRead32((fp + 4)) + 4))
				d.DTWrite32(
					(fp + 40),
					(uint32(((int32(d.DTRead32((fp + 40)))) - 1))))
				if (int32(v52)) >= (int32(d.DTRead32((fp + 0)))) {
					bb = 149
				} else {
					bb = 150
				}
			}
		case 142:
			{
				bb = 140
			}
		case 143:
			{
				if ((v54 + v53) !=
					(uint32((int32(d.DTRead32((fp + 36))))))) ||
					(v55 >= (int32(d.DTRead32((fp + 20))))) {
					bb = 146
				} else {
					bb = 147
				}
			}
		case 144:
			{
				d.DTWrite32((fp + 20), (uint32(v55)))
				d.DTWrite32(
					(fp + 24),
					(uint32((int32((d.DTRead32((fp + 12)) + v52))))))
				bb = 141
			}
		case 145:
			{
				d.DTWrite32((fp + 36), (uint32((int32((v54 + v53))))))
				bb = 144
			}
		case 146:
			{
				bb = 141
			}
		case 147:
			{
				bb = 144
			}
		case 148:
			{
				bb = 147
			}
		case 149:
			{
				bb = 132
			}
		case 150:
			{
				bb = 136
			}
		case 151:
			{
				bb = 150
			}
		case 152:
			{
				bb = 121
			}
		case 153:
			{
				v47 = ((int32(d.DTRead32((fp + 44)))) + (int32(d.DTRead32(d.DTRead32((fp + 92))))))
				d.DTWrite32((fp + 12), (uint32((20 * v45))))
				d.DTWrite32(
					(fp + 40),
					(uint32(((int32(d.DTRead32((fp + 16)))) - v45))))
				d.DTWrite32(
					(fp + 80),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 92)) + 12)))))))
				bb = 155
			}
		case 154:
			{
				bb = 153
			}
		case 155:
			{
				if v47 >= (int32(d.DTRead32((fp + 0)))) {
					bb = 158
				} else {
					bb = 159
				}
			}
		case 156:
			{
				if !v51 {
					bb = 155
				} else {
					bb = 157
				}
			}
		case 157:
			{
				bb = 121
			}
		case 158:
			{
				bb = 160
			}
		case 159:
			{
				d.DTWrite32(
					(fp + 64),
					(uint32(((int32(d.DTRead32((fp + 48)))) - v47))))
				bb = 162
			}
		case 160:
			{
				v51 = ((int32(d.DTRead32((fp + 80)))) == 1)
				d.DTWrite32(
					(fp + 12),
					(d.DTRead32((fp + 12)) + 20))
				d.DTWrite32(
					(fp + 40),
					(uint32(((int32(d.DTRead32((fp + 40)))) - 1))))
				d.DTWrite32(
					(fp + 80),
					(uint32(((int32(d.DTRead32((fp + 80)))) - 1))))
				bb = 156
			}
		case 161:
			{
				bb = 159
			}
		case 162:
			{
				if (((int32(d.DTRead32(d.DTRead32((fp + 4))))) != 0) &&
					(d.DTRead32((fp + 12)) < 400)) &&
					((uint32(v47)) < 20) {
					bb = 165
				} else {
					bb = 166
				}
			}
		case 163:
			{
				if v47 < (int32(d.DTRead32((fp + 0)))) {
					bb = 162
				} else {
					bb = 164
				}
			}
		case 164:
			{
				v47 = ((int32(d.DTRead32((fp + 44)))) + (int32(d.DTRead32(d.DTRead32((fp + 92))))))
				bb = 160
			}
		case 165:
			{
				v48 = (uint32(dt16130_abs((int32(d.DTRead32((fp + 64)))))))
				v49 = (uint32(dt16130_abs((int32(d.DTRead32((fp + 40)))))))
				v50 = dt16130_abs((int32((v48 - v49))))
				if (int32((v49 + v48))) <
					(int32(d.DTRead32((fp + 36)))) {
					bb = 167
				} else {
					bb = 168
				}
			}
		case 166:
			{
				bb = 170
			}
		case 167:
			{
				d.DTWrite32((fp + 36), (uint32((int32((v49 + v48))))))
				bb = 169
			}
		case 168:
			{
				if ((v49 + v48) ==
					(uint32((int32(d.DTRead32((fp + 36))))))) &&
					(v50 < (int32(d.DTRead32((fp + 20))))) {
					bb = 172
				} else {
					bb = 173
				}
			}
		case 169:
			{
				d.DTWrite32((fp + 20), (uint32(v50)))
				d.DTWrite32(
					(fp + 24),
					(uint32((int32((d.DTRead32((fp + 12)) + (uint32(v47))))))))
				bb = 170
			}
		case 170:
			{
				v47 = (v47 + 1)
				d.DTWrite32(
					(fp + 4),
					(d.DTRead32((fp + 4)) + 4))
				d.DTWrite32(
					(fp + 64),
					(uint32(((int32(d.DTRead32((fp + 64)))) - 1))))
				bb = 163
			}
		case 171:
			{
				bb = 168
			}
		case 172:
			{
				bb = 169
			}
		case 173:
			{
				bb = 166
			}
		case 174:
			{
				bb = 173
			}
		case 175:
			{
				if d.DTRead32((fp + 108)) == 2 {
					bb = 178
				} else {
					bb = 180
				}
			}
		case 176:
			{
				v59 = (int32(d.DTRead32(v58)))
				v60 = (int32(d.DTRead32((v58 + 4))))
				v61 = (int32(d.DTRead32((fp + 88))))
				d.DTWrite32(
					(fp + 36),
					(uint32((int32(d.DTRead32((v58 + 8)))))))
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32((v58 + 12)))))))
				d.DTWrite32((fp + 60), (v58 + 16))
				bb = 115
			}
		case 177:
			{
				v58 = d.DTRead32(
					(d.DTRead32((fp + 96)) + ((uint32(((int32(d.DTRead32((fp + 68)))) + 3))) * 4)))
				d.DTWrite32((fp + 92), v58)
				bb = 176
			}
		case 178:
			{
				v58 = d.DTRead32(
					(d.DTRead32((fp + 96)) + ((uint32(((int32(d.DTRead32((fp + 68)))) + 18))) * 4)))
				d.DTWrite32((fp + 92), v58)
				bb = 179
			}
		case 179:
			{
				bb = 176
			}
		case 180:
			{
				v58 = d.DTRead32((fp + 92))
				bb = 179
			}
		case 181:
			{
				v64 = (uint32((20 * v63)))
				d.DTWrite32(
					(fp + 68),
					(uint32((int32(d.DTRead32((fp + 40)))))))
				bb = 183
			}
		case 182:
			{
				v67 = (int32(d.DTRead32((fp + 56))))
				v68 = ((int32(d.DTRead32((fp + 76)))) & 15)
				v69 = (int32((d.DTRead32((fp + 56)) + (uint32((int32(d.DTRead32((fp + 36)))))))))
				d.DTWrite32((fp + 80), (uint32((16 * v68))))
				d.DTWrite32((fp + 4), d.DTRead32((fp + 60)))
				d.DTWrite32((fp + 76), (uint32(v68)))
				d.DTWrite32((uint32((v61 + 7400))), 0)
				if v63 < (v63 + (int32(d.DTRead32((fp + 40))))) {
					bb = 196
				} else {
					bb = 197
				}
			}
		case 183:
			{
				i = d.DTRead32((fp + 56))
				bb = 186
			}
		case 184:
			{
				if (int32(d.DTRead32((fp + 68)))) != 0 {
					bb = 183
				} else {
					bb = 185
				}
			}
		case 185:
			{
				bb = 182
			}
		case 186:
			{
				if (int32(i)) < (int32(d.DTRead32((fp + 0)))) {
					bb = 187
				} else {
					bb = 189
				}
			}
		case 187:
			{
				if (int32(d.DTRead32(v62))) != 0 {
					bb = 190
				} else {
					bb = 191
				}
			}
		case 188:
			{
				i = (i + 1)
				bb = 186
			}
		case 189:
			{
				v64 = (v64 + 20)
				d.DTWrite32(
					(fp + 68),
					(uint32(((int32(d.DTRead32((fp + 68)))) - 1))))
				bb = 184
			}
		case 190:
			{
				if (v64 < 400) && (i < 20) {
					bb = 192
				} else {
					bb = 193
				}
			}
		case 191:
			{
				v62 = (v62 + 4)
				bb = 188
			}
		case 192:
			{
				v66 = (int32(d.DTRead32(
					(((uint32(v61)) + (4 * (v64 + i))) + 3200))))
				if (v66 != (-(1))) &&
					((uint32((v66 - 5))) == d.DTRead32((fp + 100))) {
					bb = 194
				} else {
					bb = 195
				}
			}
		case 193:
			{
				bb = 191
			}
		case 194:
			{
				d.DTWrite32((fp + 76), (uint32((int32(d.DTRead32(v62))))))
				bb = 195
			}
		case 195:
			{
				bb = 193
			}
		case 196:
			{
				v70 = (uint32((20 * v63)))
				d.DTWrite32(
					(fp + 68),
					(uint32((int32(d.DTRead32((fp + 40)))))))
				bb = 198
			}
		case 197:
			{
				if v68 != 15 {
					bb = 239
				} else {
					bb = 240
				}
			}
		case 198:
			{
				if 1 != 0 {
					bb = 199
				} else {
					bb = 200
				}
			}
		case 199:
			{
				if v67 >= v69 {
					bb = 201
				} else {
					bb = 202
				}
			}
		case 200:
			{
				bb = 197
			}
		case 201:
			{
				bb = 203
			}
		case 202:
			{
				bb = 205
			}
		case 203:
			{
				v70 = (v70 + 20)
				if !(func() int32 {

					t6 := ((int32(d.DTRead32((fp + 68)))) - 1)
					d.DTWrite32((fp + 68), (uint32(t6)))
					return int32(t6)
				}() != 0) {
					bb = 236
				} else {
					bb = 237
				}
			}
		case 204:
			{
				bb = 202
			}
		case 205:
			{
				if ((int32(d.DTRead32((fp + 80)))) &
					(int32(d.DTRead32(d.DTRead32((fp + 4)))))) ==
					0 {
					bb = 208
				} else {
					bb = 209
				}
			}
		case 206:
			{
				if v67 <
					(int32((d.DTRead32((fp + 56)) + (uint32((int32(d.DTRead32((fp + 36))))))))) {
					bb = 205
				} else {
					bb = 207
				}
			}
		case 207:
			{
				v67 = (int32(d.DTRead32((fp + 56))))
				bb = 203
			}
		case 208:
			{
				bb = 210
			}
		case 209:
			{
				if v70 >= 400 {
					bb = 212
				} else {
					bb = 213
				}
			}
		case 210:
			{
				v69 = (int32((d.DTRead32((fp + 56)) + (uint32((int32(d.DTRead32((fp + 36)))))))))
				v67 = (v67 + 1)
				d.DTWrite32(
					(fp + 4),
					(d.DTRead32((fp + 4)) + 4))
				bb = 206
			}
		case 211:
			{
				bb = 209
			}
		case 212:
			{
				bb = 210
			}
		case 213:
			{
				if (uint32(v67)) >= 20 {
					bb = 215
				} else {
					bb = 216
				}
			}
		case 214:
			{
				bb = 213
			}
		case 215:
			{
				bb = 210
			}
		case 216:
			{
				v71 = (v70 + (uint32(v67)))
				if (v70 + (uint32(v67))) ==
					(uint32((int32(d.DTRead32((fp + 28)))))) {
					bb = 218
				} else {
					bb = 219
				}
			}
		case 217:
			{
				bb = 216
			}
		case 218:
			{
				bb = 210
			}
		case 219:
			{
				v72 = (int32(d.DTRead32(
					(((uint32(v61)) + (4 * v71)) + 3200))))
				v73 = 0
				if (int32(d.DTRead32((fp + 116)))) != 0 {
					bb = 221
				} else {
					bb = 223
				}
			}
		case 220:
			{
				bb = 219
			}
		case 221:
			{
				if (int32(d.DTRead32((fp + 116)))) == 1 {
					bb = 224
				} else {
					bb = 225
				}
			}
		case 222:
			{
				d.DTWrite32(
					(uint32((v61 + 7400))),
					(uint32(((int32(d.DTRead32((uint32((v61 + 7400)))))) + 1))))
				if (int32(v73)) == 1 {
					bb = 232
				} else {
					bb = 233
				}
			}
		case 223:
			{
				d.DTWrite32(
					(uint32(((v61 + (4 * (int32(d.DTRead32((uint32((v61 + 7400)))))))) + 6800))),
					(uint32((int32(v71)))))
				if (v72 != (-(1))) &&
					((uint32((v72 - 5))) == d.DTRead32((fp + 100))) {
					bb = 230
				} else {
					bb = 231
				}
			}
		case 224:
			{
				d.DTWrite32(
					(uint32(((v61 + (4 * (int32(d.DTRead32((uint32((v61 + 7400)))))))) + 6800))),
					(uint32((int32((v71 + 400))))))
				if v72 > 4 {
					bb = 226
				} else {
					bb = 227
				}
			}
		case 225:
			{
				bb = 222
			}
		case 226:
			{
				bb = 228
			}
		case 227:
			{
				bb = 225
			}
		case 228:
			{
				v73 = 1
				bb = 231
			}
		case 229:
			{
				bb = 227
			}
		case 230:
			{
				d.DTWrite32(
					(uint32(((v61 + (4 * (int32(d.DTRead32((uint32((v61 + 7400)))))))) + 6800))),
					(uint32((int32((v71 + 400))))))
				bb = 228
			}
		case 231:
			{
				bb = 222
			}
		case 232:
			{
				v74 = (v72 - 5)
				if v74 != (int32(d.DTRead32((fp + 84)))) {
					bb = 234
				} else {
					bb = 235
				}
			}
		case 233:
			{
				bb = 210
			}
		case 234:
			{
				d.DTInvoke(0x10009a40, DTContext{This: uint32(d.DTRead32((fp + 96))), A2: int32((int32(d.DTRead32((fp + 84))))), A3: int32(v74), A4: int32((fp + 120)), A5: int32((int32((fp + 140))))})
				bb = 235
			}
		case 235:
			{
				bb = 233
			}
		case 236:
			{
				v68 = (int32(d.DTRead32((fp + 76))))
				bb = 200
			}
		case 237:
			{
				bb = 198
			}
		case 238:
			{
				bb = 237
			}
		case 239:
			{
				t7 := v68
				switch t7 {
				case 1:
					bb = 242
				case 2:
					bb = 243
				case 4:
					bb = 244
				case 8:
					bb = 245
				default:
					bb = 246
				}
			}
		case 240:
			{
				v75 = (int32(d.DTRead32(
					(uint32(((v61 + (4 * (int32(d.DTRead32((fp + 28)))))) + 1600))))))
				if v75 == (-(1)) {
					bb = 254
				} else {
					bb = 255
				}
			}
		case 241:
			{
				bb = 252
			}
		case 242:
			{
				v75 = 0
				bb = 241
			}
		case 243:
			{
				v75 = 1
				bb = 241
			}
		case 244:
			{
				v75 = 2
				bb = 241
			}
		case 245:
			{
				v75 = 3
				bb = 241
			}
		case 246:
			{
				v75 = (int32(d.DTRead32((fp + 116))))
				bb = 241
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
				bb = 246
			}
		case 251:
			{
				bb = 241
			}
		case 252:
			{
				v80 = (int32(d.DTRead32(
					(uint32(((v61 + (4 * (int32(d.DTRead32((fp + 28)))))) + 1600))))))
				if v80 == (-(1)) {
					bb = 281
				} else {
					bb = 282
				}
			}
		case 253:
			{
				bb = 240
			}
		case 254:
			{
				v75 = (int32(d.DTRead32((fp + 112))))
				bb = 255
			}
		case 255:
			{
				v76 = ((int32(d.DTRead32((fp + 16)))) - (int32(d.DTRead32((fp + 32)))))
				v77 = ((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44)))))
				v78 = dt16130_abs(((int32(d.DTRead32((fp + 16)))) - (int32(d.DTRead32((fp + 32))))))
				v79 = dt16130_abs(((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44))))))
				if v79 != v78 {
					bb = 256
				} else {
					bb = 257
				}
			}
		case 256:
			{
				if v79 < v78 {
					bb = 258
				} else {
					bb = 259
				}
			}
		case 257:
			{
				if v75 != 0 {
					bb = 263
				} else {
					bb = 265
				}
			}
		case 258:
			{
				if v76 >= 0 {
					v75 = 2
				} else {
					v75 = 0
				}
				bb = 252
			}
		case 259:
			{
				bb = 261
			}
		case 260:
			{
				bb = 259
			}
		case 261:
			{
				if v77 >= 0 {
					v75 = 1
				} else {
					v75 = 3
				}
				bb = 252
			}
		case 262:
			{
				bb = 257
			}
		case 263:
			{
				if v75 == 1 {
					bb = 266
				} else {
					bb = 268
				}
			}
		case 264:
			{
				bb = 252
			}
		case 265:
			{
				if v76 > 0 {
					bb = 279
				} else {
					bb = 280
				}
			}
		case 266:
			{
				if v77 < 0 {
					bb = 269
				} else {
					bb = 270
				}
			}
		case 267:
			{
				bb = 264
			}
		case 268:
			{
				if v75 == 2 {
					bb = 271
				} else {
					bb = 272
				}
			}
		case 269:
			{
				if v76 >= 0 {
					v75 = 2
				} else {
					v75 = 0
				}
				bb = 270
			}
		case 270:
			{
				bb = 267
			}
		case 271:
			{
				if v76 >= 0 {
					bb = 273
				} else {
					bb = 274
				}
			}
		case 272:
			{
				if (v75 == 3) && (v77 > 0) {
					bb = 277
				} else {
					bb = 278
				}
			}
		case 273:
			{
				bb = 252
			}
		case 274:
			{
				bb = 261
			}
		case 275:
			{
				bb = 274
			}
		case 276:
			{
				bb = 272
			}
		case 277:
			{
				if v76 >= 0 {
					v75 = 2
				} else {
					v75 = 0
				}
				bb = 278
			}
		case 278:
			{
				bb = 267
			}
		case 279:
			{
				if v77 >= 0 {
					v75 = 1
				} else {
					v75 = 3
				}
				bb = 280
			}
		case 280:
			{
				bb = 264
			}
		case 281:
			{
				v80 = (int32(d.DTRead32((fp + 112))))
				bb = 282
			}
		case 282:
			{
				if v75 == v80 {
					bb = 283
				} else {
					bb = 284
				}
			}
		case 283:
			{
				v75 = (-(1))
				bb = 284
			}
		case 284:
			{
				v81 = d.DTRead32((fp + 104))
				d.DTWrite32(
					(d.DTRead32((fp + 104)) + 1544),
					(uint32((int32(d.DTRead32((fp + 44)))))))
				d.DTWrite32(
					(v81 + 1548),
					(uint32((int32(d.DTRead32((fp + 32)))))))
				d.DTWrite32((v81 + 1540), 2)
				d.DTWrite32(
					(v81 + 1552),
					(uint32((int32(d.DTRead32((fp + 28)))))))
				d.DTWrite32((v81 + 1556), (uint32(v75)))
				return 0
			}
		case 285:
			{
				return 0
			}
		default:
			panic("unreachable")
		}
	}

}

func (d *DTRuntime) DT16130_f_10019340(this uint32, a2 uint32) int32 {
	fp := d.DTEnter(1936)
	r := d.DT16130_f_10019340_body(fp, this, a2)
	d.DTLeave(1936)
	return r
}

func (d *DTRuntime) DT16130_f_10019340_body(fp uint32, this uint32, a2 uint32) int32 {

	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	var v7 uint32 = 0
	var v8 int32 = 0
	var v9 int32 = 0
	var v10 int32 = 0
	var v11 uint32 = 0
	var v12 uint32 = 0
	var v13 int32 = 0
	var v14 int32 = 0
	var v15 int32 = 0
	var v16 int32 = 0
	var v17 uint32 = 0
	var v18 int64 = 0
	var v19 int32 = 0
	var v20 uint32 = 0
	var v21 int32 = 0
	var v22 int32 = 0
	var v23 int32 = 0
	var v24 int32 = 0
	var v25 int32 = 0
	var v26 uint32 = 0
	var v27 uint32 = 0
	var v28 uint32 = 0
	var v29 int32 = 0
	var v30 int32 = 0
	var v31 uint32 = 0
	var v32 uint32 = 0
	var v33 int32 = 0
	var v34 int32 = 0
	var v35 bool = false
	var v36 int32 = 0
	var v37 uint32 = 0
	var v38 int32 = 0
	var v39 int32 = 0
	var v40 int32 = 0
	var v41 uint32 = 0
	var v42 uint32 = 0
	var v43 int32 = 0
	var v44 int32 = 0
	var v45 int32 = 0
	var v46 uint32 = 0
	var v47 uint32 = 0
	var v48 uint32 = 0
	var v49 int32 = 0
	var v50 bool = false
	var v51 int32 = 0
	var v52 int32 = 0
	var v53 int32 = 0
	var v54 int32 = 0
	var v55 int32 = 0
	var v56 int32 = 0
	var v57 uint32 = 0
	var v58 uint32 = 0
	var v59 int32 = 0
	var v60 int32 = 0
	var v61 uint32 = 0
	var v62 int32 = 0
	var v63 int32 = 0
	var v64 uint32 = 0
	var v65 int64 = 0
	var v66 int32 = 0
	var v67 int32 = 0
	var v68 int32 = 0
	var v69 int32 = 0
	var v70 uint32 = 0
	var v71 int32 = 0
	var v72 uint32 = 0
	var v73 int32 = 0
	var v74 int32 = 0
	var v75 int32 = 0
	var v76 int32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v3 = (uint32((int32(d.DTRead32(d.DTRead32(this))))))
				v4 = (int32(d.DTRead32((v3 + 20))))
				d.DTWrite32(
					(fp + 72),
					(uint32((int32(d.DTRead32((v3 + 28)))))))
				v5 = (int32(d.DTRead32((d.DTRead32((fp + 72)) + 1388))))
				d.DTWrite32((fp + 92), (uint32((v4 + 4840))))
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32((v3 + 12)))))))
				d.DTWrite32((fp + 52), (uint32(v4)))
				d.DTWrite32((fp + 84), (uint32(v5)))
				v6 = (uint32(((int32(d.DTRead32((fp + 40)))) + (716 * v5))))
				d.DTWrite32(
					(fp + 44),
					(uint32((int32(d.DTRead32((v6 + 380)))))))
				d.DTWrite32(
					(fp + 60),
					(uint32((int32(d.DTRead32((v6 + 384)))))))
				d.DTWrite32(
					(fp + 88),
					(uint32((int32(d.DTRead32((v6 + 388)))))))
				d.DTInvoke(0x100064e0, DTContext{This: uint32(this), A2: int32((fp + 216)), A3: int32((int32((fp + 104)))), A4: int32((int32(d.DTRead32((d.DTRead32((fp + 72)) + 1384))))), A5: int32(v5), A6: 0})
				d.DTInvoke(0x10006940, DTContext{This: uint32(this), A2: int32((fp + 100)), A3: int32(0), A4: int32(0), A5: int32(3), A6: 1})
				d.DTWrite32(
					(fp + 56),
					(uint32((int32(d.DTRead32(d.DTRead32((fp + 100))))))))
				d.DTWrite32(
					(fp + 24),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 4)))))))
				d.DTWrite32(
					(fp + 68),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 8)))))))
				d.DTWrite32(
					(fp + 76),
					(d.DTRead32((fp + 100)) + 16))
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 12), 0)
				d.DTWrite32(
					(fp + 80),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 12)))))))
				d.DTWrite32(
					(fp + 16),
					(uint32(((int32(d.DTRead32((fp + 40)))) + 3600))))
				d.DTWrite32((fp + 32), (fp + 236))
				d.DTWrite32((fp + 0), (fp + 116))
				v7 = (uint32(((int32(d.DTRead32((fp + 40)))) + 3600)))
				bb = 1
			}
		case 1:
			{
				if ((int32(d.DTRead32(v7))) == 1) &&
					((int32(d.DTRead32((v7 + 116)))) != 99) {
					bb = 4
				} else {
					bb = 5
				}
			}
		case 2:
			{
				if (int32(d.DTRead32((fp + 12)))) < 20 {
					bb = 1
				} else {
					bb = 3
				}
			}
		case 3:
			{
				if (int32(d.DTRead32((fp + 4)))) > 0 {
					bb = 30
				} else {
					bb = 31
				}
			}
		case 4:
			{
				v8 = ((int32(d.DTRead32((fp + 56)))) + (int32(d.DTRead32((v7 + 124)))))
				v9 = ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((v7 + 128)))))
				d.DTWrite8((fp + 39), 0)
				v10 = (v8 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite8((fp + 31), 0)
				d.DTWrite32(
					(fp + 20),
					(uint32((v9 + (int32(d.DTRead32((fp + 80))))))))
				d.DTWrite32((fp + 8), d.DTRead32((fp + 76)))
				d.DTWrite32((fp + 48), (uint32(v9)))
				if v9 < (v9 + (int32(d.DTRead32((fp + 80))))) {
					bb = 6
				} else {
					bb = 7
				}
			}
		case 5:
			{
				v7 = (v7 + 156)
				d.DTWrite32((fp + 16), v7)
				d.DTWrite32(
					(fp + 12),
					(uint32(((int32(d.DTRead32((fp + 12)))) + 1))))
				bb = 2
			}
		case 6:
			{
				v11 = (uint32((20 * v9)))
				bb = 8
			}
		case 7:
			{
				bb = 5
			}
		case 8:
			{
				v12 = (uint32(v8))
				if v8 < v10 {
					bb = 11
				} else {
					bb = 12
				}
			}
		case 9:
			{
				if (int32(d.DTRead32((fp + 48)))) <
					(int32(d.DTRead32((fp + 20)))) {
					bb = 8
				} else {
					bb = 10
				}
			}
		case 10:
			{
				if (int32((int8(d.DTRead8((fp + 39)))))) == 1 {
					bb = 26
				} else {
					bb = 27
				}
			}
		case 11:
			{
				bb = 13
			}
		case 12:
			{
				v11 = (v11 + 20)
				d.DTWrite32(
					(fp + 48),
					(uint32(((int32(d.DTRead32((fp + 48)))) + 1))))
				bb = 9
			}
		case 13:
			{
				if (int32(d.DTRead32(d.DTRead32((fp + 8))))) != 0 {
					bb = 16
				} else {
					bb = 17
				}
			}
		case 14:
			{
				if (int32(v12)) < (v8 + (int32(d.DTRead32((fp + 68))))) {
					bb = 13
				} else {
					bb = 15
				}
			}
		case 15:
			{
				bb = 12
			}
		case 16:
			{
				if (v11 < 400) && (v12 < 20) {
					bb = 18
				} else {
					bb = 19
				}
			}
		case 17:
			{
				v12 = (v12 + 1)
				d.DTWrite32(
					(fp + 8),
					(d.DTRead32((fp + 8)) + 4))
				v10 = (v8 + (int32(d.DTRead32((fp + 68)))))
				bb = 14
			}
		case 18:
			{
				v13 = (int32((4 * (v11 + v12))))
				if (int32(d.DTRead32((uint32((v13 + v4)))))) !=
					(-(1)) {
					bb = 20
				} else {
					bb = 21
				}
			}
		case 19:
			{
				bb = 17
			}
		case 20:
			{
				v14 = (int32(d.DTRead32((uint32(((v13 + v4) + 3200))))))
				if (v14 == (-(1))) || (v14 == v5) {
					bb = 22
				} else {
					bb = 23
				}
			}
		case 21:
			{
				bb = 19
			}
		case 22:
			{
				d.DTWrite8((fp + 39), 1)
				if (v12 == (uint32((int32(d.DTRead32((fp + 44))))))) &&
					((int32(d.DTRead32((fp + 48)))) ==
						(int32(d.DTRead32((fp + 60))))) {
					bb = 24
				} else {
					bb = 25
				}
			}
		case 23:
			{
				bb = 21
			}
		case 24:
			{
				d.DTWrite8((fp + 31), 1)
				bb = 25
			}
		case 25:
			{
				bb = 23
			}
		case 26:
			{
				d.DTWrite32(
					d.DTRead32((fp + 0)),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				d.DTWrite32(
					(fp + 4),
					(uint32(((int32(d.DTRead32((fp + 4)))) + 1))))
				d.DTWrite32(
					(fp + 0),
					(d.DTRead32((fp + 0)) + 4))
				bb = 27
			}
		case 27:
			{
				if (int32((int8(d.DTRead8((fp + 31)))))) == 1 {
					bb = 28
				} else {
					bb = 29
				}
			}
		case 28:
			{
				{
					a0 := (func() uint32 {

						t1 := d.DTRead32((fp + 32))
						d.DTWrite32((fp + 32), (t1 + 4))
						return uint32(t1)
					}())
					a1 := (uint32((int32(d.DTRead32((fp + 12))))))
					d.DTWrite32(a0, a1)
				}
				bb = 29
			}
		case 29:
			{
				v7 = d.DTRead32((fp + 16))
				bb = 7
			}
		case 30:
			{
				v15 = 0
				v16 = 9999
				d.DTWrite32((fp + 0), 0)
				v17 = (fp + 116)
				bb = 32
			}
		case 31:
			{
				v58 = (uint32(((int32(d.DTRead32((fp + 40)))) + 3600)))
				v59 = 0
				v60 = 0
				v61 = (fp + 116)
				bb = 151
			}
		case 32:
			{
				v18 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v17))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v19 = (int32(((((int64((uint32(((uint64(v18)) >> 32))))) ^ v18) - (int64((uint32(((uint64(v18)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v17))))) + 3728)))))) - (int32(d.DTRead32((fp + 60)))))))))))
				if v19 < v16 {
					bb = 35
				} else {
					bb = 36
				}
			}
		case 33:
			{
				if v15 < (int32(d.DTRead32((fp + 4)))) {
					bb = 32
				} else {
					bb = 34
				}
			}
		case 34:
			{
				v20 = d.DTRead32((fp + 76))
				v21 = 0
				d.DTWrite32((fp + 16), 0)
				d.DTWrite32(
					(fp + 64),
					(uint32((int32(d.DTRead32(((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				v22 = (((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32((fp + 64)))))) + 3600)
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32((fp + 64)))))) + 3724)))))))))
				v23 = ((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56)))))
				d.DTWrite32(
					(fp + 48),
					(uint32((int32(d.DTRead32((uint32((v22 + 128)))))))))
				v24 = ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56))))) + (int32(d.DTRead32((fp + 68))))))))
				v25 = (((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48))))) + (int32(d.DTRead32((fp + 80)))))
				if ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48))))) <
					v25 {
					bb = 37
				} else {
					bb = 38
				}
			}
		case 35:
			{
				v16 = v19
				d.DTWrite32((fp + 0), (uint32(v15)))
				bb = 36
			}
		case 36:
			{
				v15 = (v15 + 1)
				v17 = (v17 + 4)
				bb = 33
			}
		case 37:
			{
				v26 = (uint32((20 * v24)))
				d.DTWrite32((fp + 32), (uint32((v25 - v24))))
				bb = 39
			}
		case 38:
			{
				d.DTWrite32((fp + 8), 9999)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 12), 0)
				if v21 > 0 {
					bb = 58
				} else {
					bb = 59
				}
			}
		case 39:
			{
				if 1 != 0 {
					bb = 40
				} else {
					bb = 41
				}
			}
		case 40:
			{
				if v23 < (int32(d.DTRead32((fp + 0)))) {
					bb = 42
				} else {
					bb = 43
				}
			}
		case 41:
			{
				d.DTWrite32((fp + 16), (uint32(v21)))
				bb = 38
			}
		case 42:
			{
				v27 = ((fp + 336) + ((uint32(v21)) * 4))
				bb = 44
			}
		case 43:
			{
				v26 = (v26 + 20)
				if !(func() int32 {

					t2 := ((int32(d.DTRead32((fp + 32)))) - 1)
					d.DTWrite32((fp + 32), (uint32(t2)))
					return int32(t2)
				}() != 0) {
					bb = 55
				} else {
					bb = 56
				}
			}
		case 44:
			{
				if (int32(d.DTRead32(v20))) != 0 {
					bb = 47
				} else {
					bb = 48
				}
			}
		case 45:
			{
				if v23 < (int32(d.DTRead32((fp + 0)))) {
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
				if (v26 < 400) && ((uint32(v23)) < 20) {
					bb = 49
				} else {
					bb = 50
				}
			}
		case 48:
			{
				v20 = (v20 + 4)
				v23 = (v23 + 1)
				bb = 45
			}
		case 49:
			{
				v28 = ((uint32(v23)) + v26)
				if (int32(d.DTRead32(
					((uint32((int32(d.DTRead32((fp + 52)))))) + (4 * ((uint32(v23)) + v26)))))) !=
					(-(1)) {
					bb = 51
				} else {
					bb = 52
				}
			}
		case 50:
			{
				bb = 48
			}
		case 51:
			{
				v29 = (int32(d.DTRead32(
					(((uint32((int32(d.DTRead32((fp + 52)))))) + (4 * v28)) + 3200))))
				if (v29 == (-(1))) ||
					(v29 == (int32(d.DTRead32((fp + 84))))) {
					bb = 53
				} else {
					bb = 54
				}
			}
		case 52:
			{
				bb = 50
			}
		case 53:
			{
				d.DTWrite32(v27, v28)
				v21 = (v21 + 1)
				v27 = (v27 + 4)
				bb = 54
			}
		case 54:
			{
				bb = 52
			}
		case 55:
			{
				bb = 41
			}
		case 56:
			{
				v23 = ((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56)))))
				bb = 39
			}
		case 57:
			{
				bb = 56
			}
		case 58:
			{
				d.DTWrite32((fp + 20), (fp + 336))
				bb = 60
			}
		case 59:
			{
				v36 = (int32(d.DTRead32((fp + 52))))
				v37 = d.DTRead32((fp + 76))
				d.DTWrite32(
					(fp + 20),
					(uint32((int32(d.DTRead32(((fp + 336) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				d.DTWrite32(
					(fp + 44),
					(uint32(DTCdivI32((int32(d.DTRead32((fp + 20)))), 20))))
				v38 = ((int32(d.DTRead32((fp + 24)))) + DTCdivI32((int32(d.DTRead32((fp + 20)))), 20))
				v39 = (DTCremI32((int32(d.DTRead32((fp + 20)))), 20) + (int32(d.DTRead32((fp + 56)))))
				d.DTWrite32(
					(fp + 16),
					(uint32(DTCremI32((int32(d.DTRead32((fp + 20)))), 20))))
				d.DTWrite32((fp + 56), (uint32(v39)))
				v40 = (v39 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((v39 + (int32(d.DTRead32((fp + 68))))))))
				if v38 < (v38 + (int32(d.DTRead32((fp + 80))))) {
					bb = 68
				} else {
					bb = 69
				}
			}
		case 60:
			{
				v30 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					(-(20)))
				v31 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 40)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					20)))))
				v32 = (uint32(dt16130_abs((v30 + (int32(d.DTRead32((fp + 48))))))))
				v33 = dt16130_abs((int32((v31 - v32))))
				v34 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					20))) + dt16130_abs(((int32(d.DTRead32((fp + 60)))) + v30))))) + (6 * (v32 + v31)))))
				if v34 >= (int32(d.DTRead32((fp + 8)))) {
					bb = 63
				} else {
					bb = 65
				}
			}
		case 61:
			{
				if v35 {
					bb = 60
				} else {
					bb = 62
				}
			}
		case 62:
			{
				bb = 59
			}
		case 63:
			{
				if (v34 == (int32(d.DTRead32((fp + 8))))) &&
					(v33 < (int32(d.DTRead32((fp + 4))))) {
					bb = 66
				} else {
					bb = 67
				}
			}
		case 64:
			{
				v35 = (func() int32 {

					t3 := ((int32(d.DTRead32((fp + 12)))) + 1)
					d.DTWrite32((fp + 12), (uint32(t3)))
					return int32(t3)
				}() < (int32(d.DTRead32((fp + 16)))))
				d.DTWrite32(
					(fp + 20),
					(d.DTRead32((fp + 20)) + 4))
				bb = 61
			}
		case 65:
			{
				d.DTWrite32((fp + 8), (uint32(v34)))
				d.DTWrite32((fp + 4), (uint32(v33)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 64
			}
		case 66:
			{
				d.DTWrite32((fp + 4), (uint32(v33)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 67
			}
		case 67:
			{
				bb = 64
			}
		case 68:
			{
				v41 = (uint32((20 * v38)))
				d.DTWrite32(
					(fp + 32),
					(uint32((int32(d.DTRead32((fp + 80)))))))
				bb = 70
			}
		case 69:
			{
				d.DTWrite32((uint32((v36 + 7400))), 0)
				v44 = ((int32(d.DTRead32((fp + 24)))) & 15)
				d.DTWrite32((fp + 24), (uint32(v44)))
				d.DTWrite32((fp + 64), (uint32((16 * v44))))
				d.DTWrite32((fp + 8), d.DTRead32((fp + 76)))
				v45 = (v39 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((v39 + (int32(d.DTRead32((fp + 68))))))))
				if v38 < (v38 + (int32(d.DTRead32((fp + 80))))) {
					bb = 86
				} else {
					bb = 87
				}
			}
		case 70:
			{
				v42 = (uint32(v39))
				if v39 < v40 {
					bb = 73
				} else {
					bb = 74
				}
			}
		case 71:
			{
				if (int32(d.DTRead32((fp + 32)))) != 0 {
					bb = 70
				} else {
					bb = 72
				}
			}
		case 72:
			{
				bb = 69
			}
		case 73:
			{
				bb = 75
			}
		case 74:
			{
				v41 = (v41 + 20)
				d.DTWrite32(
					(fp + 32),
					(uint32(((int32(d.DTRead32((fp + 32)))) - 1))))
				bb = 71
			}
		case 75:
			{
				if (int32(d.DTRead32(v37))) != 0 {
					bb = 78
				} else {
					bb = 79
				}
			}
		case 76:
			{
				if (int32(v42)) < (int32(d.DTRead32((fp + 0)))) {
					bb = 75
				} else {
					bb = 77
				}
			}
		case 77:
			{
				v39 = (int32(d.DTRead32((fp + 56))))
				bb = 74
			}
		case 78:
			{
				if (v41 < 400) && (v42 < 20) {
					bb = 80
				} else {
					bb = 81
				}
			}
		case 79:
			{
				v40 = (int32(d.DTRead32((fp + 0))))
				v37 = (v37 + 4)
				v42 = (v42 + 1)
				bb = 76
			}
		case 80:
			{
				v43 = (int32(d.DTRead32(
					(((uint32(v36)) + (4 * (v41 + v42))) + 3200))))
				if v43 != (-(1)) {
					bb = 82
				} else {
					bb = 83
				}
			}
		case 81:
			{
				bb = 79
			}
		case 82:
			{
				if (v43 - 5) == (int32(d.DTRead32((fp + 64)))) {
					bb = 84
				} else {
					bb = 85
				}
			}
		case 83:
			{
				bb = 81
			}
		case 84:
			{
				d.DTWrite32((fp + 24), (uint32((int32(d.DTRead32(v37))))))
				bb = 85
			}
		case 85:
			{
				v36 = (int32(d.DTRead32((fp + 52))))
				bb = 83
			}
		case 86:
			{
				v46 = (uint32((20 * v38)))
				d.DTWrite32(
					(fp + 32),
					(uint32((int32(d.DTRead32((fp + 80)))))))
				bb = 88
			}
		case 87:
			{
				if v44 != 15 {
					bb = 104
				} else {
					bb = 105
				}
			}
		case 88:
			{
				v47 = (uint32(v39))
				if v39 < v45 {
					bb = 91
				} else {
					bb = 92
				}
			}
		case 89:
			{
				if (int32(d.DTRead32((fp + 32)))) != 0 {
					bb = 88
				} else {
					bb = 90
				}
			}
		case 90:
			{
				v44 = (int32(d.DTRead32((fp + 24))))
				bb = 87
			}
		case 91:
			{
				bb = 93
			}
		case 92:
			{
				v46 = (v46 + 20)
				d.DTWrite32(
					(fp + 32),
					(uint32(((int32(d.DTRead32((fp + 32)))) - 1))))
				bb = 89
			}
		case 93:
			{
				if ((((int32(d.DTRead32((fp + 64)))) &
					(int32(d.DTRead32(d.DTRead32((fp + 8)))))) !=
					0) &&
					(v46 < 400)) &&
					(v47 < 20) {
					bb = 96
				} else {
					bb = 97
				}
			}
		case 94:
			{
				if (int32(v47)) < (int32(d.DTRead32((fp + 0)))) {
					bb = 93
				} else {
					bb = 95
				}
			}
		case 95:
			{
				v39 = (int32(d.DTRead32((fp + 56))))
				bb = 92
			}
		case 96:
			{
				v48 = (v46 + v47)
				if (v46 + v47) !=
					(uint32((int32(d.DTRead32((fp + 20)))))) {
					bb = 98
				} else {
					bb = 99
				}
			}
		case 97:
			{
				v45 = (int32(d.DTRead32((fp + 0))))
				v47 = (v47 + 1)
				d.DTWrite32(
					(fp + 8),
					(d.DTRead32((fp + 8)) + 4))
				bb = 94
			}
		case 98:
			{
				v49 = (int32(d.DTRead32(
					(((uint32(v36)) + (4 * v48)) + 3200))))
				v50 = (0 != 0)
				d.DTWrite32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((uint32((v36 + 7400)))))))) + 6800))),
					(uint32((int32((v48 + 400))))))
				if v49 != (-(1)) {
					bb = 100
				} else {
					bb = 101
				}
			}
		case 99:
			{
				bb = 97
			}
		case 100:
			{
				v50 = (v49 >= 5)
				bb = 101
			}
		case 101:
			{
				d.DTWrite32(
					(uint32((v36 + 7400))),
					(uint32(((int32(d.DTRead32((uint32((v36 + 7400)))))) + 1))))
				if v50 {
					bb = 102
				} else {
					bb = 103
				}
			}
		case 102:
			{
				d.DTInvoke(0x10009c80, DTContext{This: uint32(this), A2: int32((int32(d.DTRead32((fp + 84))))), A3: int32((v49 - 5)), A4: int32(55)})
				bb = 103
			}
		case 103:
			{
				bb = 99
			}
		case 104:
			{
				t4 := v44
				switch t4 {
				case 1:
					bb = 107
				case 2:
					bb = 108
				case 4:
					bb = 109
				case 8:
					bb = 110
				default:
					bb = 111
				}
			}
		case 105:
			{
				v51 = (int32(d.DTRead32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((fp + 20)))))) + 1600))))))
				if v51 == (-(1)) {
					bb = 119
				} else {
					bb = 120
				}
			}
		case 106:
			{
				bb = 117
			}
		case 107:
			{
				v51 = 0
				bb = 106
			}
		case 108:
			{
				v51 = 1
				bb = 106
			}
		case 109:
			{
				v51 = 2
				bb = 106
			}
		case 110:
			{
				v51 = 3
				bb = 106
			}
		case 111:
			{
				v51 = (int32(d.DTRead32((fp + 92))))
				bb = 106
			}
		case 112:
			{
				bb = 108
			}
		case 113:
			{
				bb = 109
			}
		case 114:
			{
				bb = 110
			}
		case 115:
			{
				bb = 111
			}
		case 116:
			{
				bb = 106
			}
		case 117:
			{
				v56 = (int32(d.DTRead32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((fp + 20)))))) + 1600))))))
				if v56 == (-(1)) {
					bb = 141
				} else {
					bb = 142
				}
			}
		case 118:
			{
				bb = 105
			}
		case 119:
			{
				v51 = (int32(d.DTRead32((fp + 88))))
				bb = 120
			}
		case 120:
			{
				v52 = ((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44)))))
				v53 = ((int32(d.DTRead32((fp + 40)))) - (int32(d.DTRead32((fp + 16)))))
				v54 = dt16130_abs(((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44))))))
				v55 = dt16130_abs(((int32(d.DTRead32((fp + 40)))) - (int32(d.DTRead32((fp + 16))))))
				if v55 == v54 {
					bb = 121
				} else {
					bb = 123
				}
			}
		case 121:
			{
				if !(v51 != 0) {
					bb = 124
				} else {
					bb = 125
				}
			}
		case 122:
			{
				if v53 >= 0 {
					v51 = 1
				} else {
					v51 = 3
				}
				bb = 117
			}
		case 123:
			{
				if v55 < v54 {
					bb = 147
				} else {
					bb = 148
				}
			}
		case 124:
			{
				if v52 > 0 {
					bb = 126
				} else {
					bb = 127
				}
			}
		case 125:
			{
				if v51 == 1 {
					bb = 129
				} else {
					bb = 130
				}
			}
		case 126:
			{
				if v53 >= 0 {
					v51 = 1
				} else {
					v51 = 3
				}
				bb = 127
			}
		case 127:
			{
				bb = 117
			}
		case 128:
			{
				bb = 125
			}
		case 129:
			{
				if v53 < 0 {
					bb = 131
				} else {
					bb = 132
				}
			}
		case 130:
			{
				if v51 != 2 {
					bb = 134
				} else {
					bb = 135
				}
			}
		case 131:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 132
			}
		case 132:
			{
				bb = 117
			}
		case 133:
			{
				bb = 130
			}
		case 134:
			{
				if (v51 == 3) && (v53 > 0) {
					bb = 136
				} else {
					bb = 137
				}
			}
		case 135:
			{
				if v52 >= 0 {
					bb = 139
				} else {
					bb = 140
				}
			}
		case 136:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 137
			}
		case 137:
			{
				bb = 117
			}
		case 138:
			{
				bb = 135
			}
		case 139:
			{
				bb = 117
			}
		case 140:
			{
				bb = 122
			}
		case 141:
			{
				v56 = (int32(d.DTRead32((fp + 88))))
				bb = 142
			}
		case 142:
			{
				if v51 == v56 {
					bb = 143
				} else {
					bb = 144
				}
			}
		case 143:
			{
				v51 = (-(1))
				bb = 144
			}
		case 144:
			{
				v57 = d.DTRead32((fp + 72))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1544),
					(uint32((int32(d.DTRead32((fp + 16)))))))
				d.DTWrite32((d.DTRead32((fp + 72)) + 1540), 2)
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1548),
					(uint32((int32(d.DTRead32((fp + 44)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1552),
					(uint32((int32(d.DTRead32((fp + 20)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1556),
					(uint32(v51)))
				bb = 145
			}
		case 145:
			{
				d.DTWrite32(
					(v57 + 1468),
					(uint32((int32(d.DTRead32((fp + 84)))))))
				v76 = (int32(d.DTRead32((v57 + 2072))))
				d.DTWrite32((v57 + 1464), 1)
				d.DTWrite32((v57 + 1472), 0)
				d.DTWrite32((v57 + 1476), 1)
				d.DTWrite32((v57 + 1500), (uint32((dt16130_bool(v76 > 0)))))
				d.DTWrite8(a2, uint8(dt16130_bool(v76 > 0)))
				return 0
			}
		case 146:
			{
				bb = 140
			}
		case 147:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 117
			}
		case 148:
			{
				bb = 122
			}
		case 149:
			{
				bb = 148
			}
		case 150:
			{
				bb = 31
			}
		case 151:
			{
				if ((int32(d.DTRead32(v58))) == 1) &&
					((int32(d.DTRead32((v58 + 116)))) != 99) {
					bb = 154
				} else {
					bb = 155
				}
			}
		case 152:
			{
				if v60 < 20 {
					bb = 151
				} else {
					bb = 153
				}
			}
		case 153:
			{
				d.DTWrite32((fp + 4), (uint32(v59)))
				v62 = 0
				v63 = 9999
				d.DTWrite32((fp + 0), 0)
				if (int32(d.DTRead32((fp + 4)))) > 0 {
					bb = 156
				} else {
					bb = 157
				}
			}
		case 154:
			{
				d.DTWrite32(v61, (uint32(v60)))
				v59 = (v59 + 1)
				v61 = (v61 + 4)
				bb = 155
			}
		case 155:
			{
				v58 = (v58 + 156)
				v60 = (v60 + 1)
				bb = 152
			}
		case 156:
			{
				v64 = (fp + 116)
				bb = 158
			}
		case 157:
			{
				v67 = (int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))) + 3728))))))
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(
							((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))) + 3724)))))))))
				v68 = 0
				v69 = (int32(d.DTRead32((uint32(((int32(d.DTRead32((fp + 52)))) + 6440))))))
				d.DTWrite32((fp + 16), 0)
				if v69 > 0 {
					bb = 163
				} else {
					bb = 164
				}
			}
		case 158:
			{
				v65 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v64))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v66 = (int32(((((int64((uint32(((uint64(v65)) >> 32))))) ^ v65) - (int64((uint32(((uint64(v65)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v64))))) + 3728)))))) - (int32(d.DTRead32((fp + 60)))))))))))
				if v66 < v63 {
					bb = 161
				} else {
					bb = 162
				}
			}
		case 159:
			{
				if v62 < (int32(d.DTRead32((fp + 4)))) {
					bb = 158
				} else {
					bb = 160
				}
			}
		case 160:
			{
				bb = 157
			}
		case 161:
			{
				v63 = v66
				d.DTWrite32((fp + 0), (uint32(v62)))
				bb = 162
			}
		case 162:
			{
				v62 = (v62 + 1)
				v64 = (v64 + 4)
				bb = 159
			}
		case 163:
			{
				d.DTMemcpy(
					(fp + 336),
					d.DTRead32((fp + 92)),
					(uint32((4 * v69))))
				v68 = v69
				d.DTWrite32((fp + 16), (uint32(v69)))
				bb = 164
			}
		case 164:
			{
				d.DTWrite32((fp + 8), 9999)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 12), 0)
				if v68 > 0 {
					bb = 165
				} else {
					bb = 166
				}
			}
		case 165:
			{
				d.DTWrite32((fp + 24), (fp + 336))
				bb = 167
			}
		case 166:
			{
				v75 = (int32(d.DTRead32(((fp + 336) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4)))))
				d.DTWrite32((d.DTRead32((fp + 72)) + 1540), 2)
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1552),
					(uint32(v75)))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1556),
					(uint32(4294967295)))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1544),
					(uint32(DTCremI32(v75, 20))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1548),
					(uint32(DTCdivI32(v75, 20))))
				v57 = d.DTRead32((fp + 72))
				bb = 145
			}
		case 167:
			{
				v70 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 40)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					20)))))
				v71 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					(-(20)))
				v72 = (uint32(dt16130_abs((v71 + v67))))
				v73 = dt16130_abs((int32((v70 - v72))))
				v74 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					20))) + dt16130_abs((v71 + (int32(d.DTRead32((fp + 60))))))))) + (6 * (v72 + v70)))))
				if v74 >= (int32(d.DTRead32((fp + 8)))) {
					bb = 170
				} else {
					bb = 172
				}
			}
		case 168:
			{
				if v35 {
					bb = 167
				} else {
					bb = 169
				}
			}
		case 169:
			{
				bb = 166
			}
		case 170:
			{
				if (v74 == (int32(d.DTRead32((fp + 8))))) &&
					(v73 < (int32(d.DTRead32((fp + 4))))) {
					bb = 173
				} else {
					bb = 174
				}
			}
		case 171:
			{
				v35 = (func() int32 {

					t5 := ((int32(d.DTRead32((fp + 12)))) + 1)
					d.DTWrite32((fp + 12), (uint32(t5)))
					return int32(t5)
				}() < (int32(d.DTRead32((fp + 16)))))
				d.DTWrite32(
					(fp + 24),
					(d.DTRead32((fp + 24)) + 4))
				bb = 168
			}
		case 172:
			{
				d.DTWrite32((fp + 8), (uint32(v74)))
				d.DTWrite32((fp + 4), (uint32(v73)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 171
			}
		case 173:
			{
				d.DTWrite32((fp + 4), (uint32(v73)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 174
			}
		case 174:
			{
				bb = 171
			}
		case 175:
			{
				return 0
			}
		default:
			panic("unreachable")
		}
	}

}

func (d *DTRuntime) DT16130_f_10019d80(this uint32, a2 uint32) int32 {
	fp := d.DTEnter(1936)
	r := d.DT16130_f_10019d80_body(fp, this, a2)
	d.DTLeave(1936)
	return r
}

func (d *DTRuntime) DT16130_f_10019d80_body(fp uint32, this uint32, a2 uint32) int32 {

	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	var v7 uint32 = 0
	var v8 int32 = 0
	var v9 int32 = 0
	var v10 int32 = 0
	var v11 uint32 = 0
	var v12 uint32 = 0
	var v13 int32 = 0
	var v14 int32 = 0
	var v15 int32 = 0
	var v16 int32 = 0
	var v17 uint32 = 0
	var v18 int64 = 0
	var v19 int32 = 0
	var v20 uint32 = 0
	var v21 int32 = 0
	var v22 int32 = 0
	var v23 int32 = 0
	var v24 int32 = 0
	var v25 int32 = 0
	var v26 uint32 = 0
	var v27 uint32 = 0
	var v28 uint32 = 0
	var v29 int32 = 0
	var v30 int32 = 0
	var v31 uint32 = 0
	var v32 uint32 = 0
	var v33 int32 = 0
	var v34 int32 = 0
	var v35 bool = false
	var v36 int32 = 0
	var v37 uint32 = 0
	var v38 int32 = 0
	var v39 int32 = 0
	var v40 int32 = 0
	var v41 uint32 = 0
	var v42 uint32 = 0
	var v43 int32 = 0
	var v44 int32 = 0
	var v45 int32 = 0
	var v46 uint32 = 0
	var v47 uint32 = 0
	var v48 uint32 = 0
	var v49 int32 = 0
	var v50 bool = false
	var v51 int32 = 0
	var v52 int32 = 0
	var v53 int32 = 0
	var v54 int32 = 0
	var v55 int32 = 0
	var v56 int32 = 0
	var v57 uint32 = 0
	var v58 uint32 = 0
	var v59 int32 = 0
	var v60 int32 = 0
	var v61 uint32 = 0
	var v62 int32 = 0
	var v63 int32 = 0
	var v64 uint32 = 0
	var v65 int64 = 0
	var v66 int32 = 0
	var v67 int32 = 0
	var v68 int32 = 0
	var v69 int32 = 0
	var v70 uint32 = 0
	var v71 int32 = 0
	var v72 uint32 = 0
	var v73 int32 = 0
	var v74 int32 = 0
	var v75 int32 = 0
	var v76 int32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v3 = (uint32((int32(d.DTRead32(d.DTRead32(this))))))
				v4 = (int32(d.DTRead32((v3 + 20))))
				d.DTWrite32(
					(fp + 72),
					(uint32((int32(d.DTRead32((v3 + 28)))))))
				v5 = (int32(d.DTRead32((d.DTRead32((fp + 72)) + 1388))))
				d.DTWrite32((fp + 92), (uint32((v4 + 4840))))
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32((v3 + 12)))))))
				d.DTWrite32((fp + 52), (uint32(v4)))
				d.DTWrite32((fp + 84), (uint32(v5)))
				v6 = (uint32(((int32(d.DTRead32((fp + 40)))) + (716 * v5))))
				d.DTWrite32(
					(fp + 44),
					(uint32((int32(d.DTRead32((v6 + 380)))))))
				d.DTWrite32(
					(fp + 60),
					(uint32((int32(d.DTRead32((v6 + 384)))))))
				d.DTWrite32(
					(fp + 88),
					(uint32((int32(d.DTRead32((v6 + 388)))))))
				d.DTInvoke(0x100064e0, DTContext{This: uint32(this), A2: int32((fp + 216)), A3: int32((int32((fp + 104)))), A4: int32((int32(d.DTRead32((d.DTRead32((fp + 72)) + 1384))))), A5: int32(v5), A6: 0})
				d.DTInvoke(0x10006940, DTContext{This: uint32(this), A2: int32((fp + 100)), A3: int32(0), A4: int32(0), A5: int32(4), A6: 1})
				d.DTWrite32(
					(fp + 56),
					(uint32((int32(d.DTRead32(d.DTRead32((fp + 100))))))))
				d.DTWrite32(
					(fp + 24),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 4)))))))
				d.DTWrite32(
					(fp + 68),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 8)))))))
				d.DTWrite32(
					(fp + 76),
					(d.DTRead32((fp + 100)) + 16))
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 12), 0)
				d.DTWrite32(
					(fp + 80),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 12)))))))
				d.DTWrite32(
					(fp + 16),
					(uint32(((int32(d.DTRead32((fp + 40)))) + 3600))))
				d.DTWrite32((fp + 32), (fp + 236))
				d.DTWrite32((fp + 0), (fp + 116))
				v7 = (uint32(((int32(d.DTRead32((fp + 40)))) + 3600)))
				bb = 1
			}
		case 1:
			{
				if ((int32(d.DTRead32(v7))) == 1) &&
					((int32(d.DTRead32((v7 + 116)))) != 99) {
					bb = 4
				} else {
					bb = 5
				}
			}
		case 2:
			{
				if (int32(d.DTRead32((fp + 12)))) < 20 {
					bb = 1
				} else {
					bb = 3
				}
			}
		case 3:
			{
				if (int32(d.DTRead32((fp + 4)))) > 0 {
					bb = 30
				} else {
					bb = 31
				}
			}
		case 4:
			{
				v8 = ((int32(d.DTRead32((fp + 56)))) + (int32(d.DTRead32((v7 + 124)))))
				v9 = ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((v7 + 128)))))
				d.DTWrite8((fp + 39), 0)
				v10 = (v8 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite8((fp + 31), 0)
				d.DTWrite32(
					(fp + 20),
					(uint32((v9 + (int32(d.DTRead32((fp + 80))))))))
				d.DTWrite32((fp + 8), d.DTRead32((fp + 76)))
				d.DTWrite32((fp + 48), (uint32(v9)))
				if v9 < (v9 + (int32(d.DTRead32((fp + 80))))) {
					bb = 6
				} else {
					bb = 7
				}
			}
		case 5:
			{
				v7 = (v7 + 156)
				d.DTWrite32((fp + 16), v7)
				d.DTWrite32(
					(fp + 12),
					(uint32(((int32(d.DTRead32((fp + 12)))) + 1))))
				bb = 2
			}
		case 6:
			{
				v11 = (uint32((20 * v9)))
				bb = 8
			}
		case 7:
			{
				bb = 5
			}
		case 8:
			{
				v12 = (uint32(v8))
				if v8 < v10 {
					bb = 11
				} else {
					bb = 12
				}
			}
		case 9:
			{
				if (int32(d.DTRead32((fp + 48)))) <
					(int32(d.DTRead32((fp + 20)))) {
					bb = 8
				} else {
					bb = 10
				}
			}
		case 10:
			{
				if (int32((int8(d.DTRead8((fp + 39)))))) == 1 {
					bb = 26
				} else {
					bb = 27
				}
			}
		case 11:
			{
				bb = 13
			}
		case 12:
			{
				v11 = (v11 + 20)
				d.DTWrite32(
					(fp + 48),
					(uint32(((int32(d.DTRead32((fp + 48)))) + 1))))
				bb = 9
			}
		case 13:
			{
				if (int32(d.DTRead32(d.DTRead32((fp + 8))))) != 0 {
					bb = 16
				} else {
					bb = 17
				}
			}
		case 14:
			{
				if (int32(v12)) < (v8 + (int32(d.DTRead32((fp + 68))))) {
					bb = 13
				} else {
					bb = 15
				}
			}
		case 15:
			{
				bb = 12
			}
		case 16:
			{
				if (v11 < 400) && (v12 < 20) {
					bb = 18
				} else {
					bb = 19
				}
			}
		case 17:
			{
				v12 = (v12 + 1)
				d.DTWrite32(
					(fp + 8),
					(d.DTRead32((fp + 8)) + 4))
				v10 = (v8 + (int32(d.DTRead32((fp + 68)))))
				bb = 14
			}
		case 18:
			{
				v13 = (int32((4 * (v11 + v12))))
				if (int32(d.DTRead32((uint32((v13 + v4)))))) !=
					(-(1)) {
					bb = 20
				} else {
					bb = 21
				}
			}
		case 19:
			{
				bb = 17
			}
		case 20:
			{
				v14 = (int32(d.DTRead32((uint32(((v13 + v4) + 3200))))))
				if (v14 == (-(1))) || (v14 == v5) {
					bb = 22
				} else {
					bb = 23
				}
			}
		case 21:
			{
				bb = 19
			}
		case 22:
			{
				d.DTWrite8((fp + 39), 1)
				if (v12 == (uint32((int32(d.DTRead32((fp + 44))))))) &&
					((int32(d.DTRead32((fp + 48)))) ==
						(int32(d.DTRead32((fp + 60))))) {
					bb = 24
				} else {
					bb = 25
				}
			}
		case 23:
			{
				bb = 21
			}
		case 24:
			{
				d.DTWrite8((fp + 31), 1)
				bb = 25
			}
		case 25:
			{
				bb = 23
			}
		case 26:
			{
				d.DTWrite32(
					d.DTRead32((fp + 0)),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				d.DTWrite32(
					(fp + 4),
					(uint32(((int32(d.DTRead32((fp + 4)))) + 1))))
				d.DTWrite32(
					(fp + 0),
					(d.DTRead32((fp + 0)) + 4))
				bb = 27
			}
		case 27:
			{
				if (int32((int8(d.DTRead8((fp + 31)))))) == 1 {
					bb = 28
				} else {
					bb = 29
				}
			}
		case 28:
			{
				{
					a0 := (func() uint32 {

						t1 := d.DTRead32((fp + 32))
						d.DTWrite32((fp + 32), (t1 + 4))
						return uint32(t1)
					}())
					a1 := (uint32((int32(d.DTRead32((fp + 12))))))
					d.DTWrite32(a0, a1)
				}
				bb = 29
			}
		case 29:
			{
				v7 = d.DTRead32((fp + 16))
				bb = 7
			}
		case 30:
			{
				v15 = 0
				v16 = 9999
				d.DTWrite32((fp + 0), 0)
				v17 = (fp + 116)
				bb = 32
			}
		case 31:
			{
				v58 = (uint32(((int32(d.DTRead32((fp + 40)))) + 3600)))
				v59 = 0
				v60 = 0
				v61 = (fp + 116)
				bb = 151
			}
		case 32:
			{
				v18 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v17))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v19 = (int32(((((int64((uint32(((uint64(v18)) >> 32))))) ^ v18) - (int64((uint32(((uint64(v18)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v17))))) + 3728)))))) - (int32(d.DTRead32((fp + 60)))))))))))
				if v19 < v16 {
					bb = 35
				} else {
					bb = 36
				}
			}
		case 33:
			{
				if v15 < (int32(d.DTRead32((fp + 4)))) {
					bb = 32
				} else {
					bb = 34
				}
			}
		case 34:
			{
				v20 = d.DTRead32((fp + 76))
				v21 = 0
				d.DTWrite32((fp + 16), 0)
				d.DTWrite32(
					(fp + 64),
					(uint32((int32(d.DTRead32(((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				v22 = (((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32((fp + 64)))))) + 3600)
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32((fp + 64)))))) + 3724)))))))))
				v23 = ((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56)))))
				d.DTWrite32(
					(fp + 48),
					(uint32((int32(d.DTRead32((uint32((v22 + 128)))))))))
				v24 = ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56))))) + (int32(d.DTRead32((fp + 68))))))))
				v25 = (((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48))))) + (int32(d.DTRead32((fp + 80)))))
				if ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48))))) <
					v25 {
					bb = 37
				} else {
					bb = 38
				}
			}
		case 35:
			{
				v16 = v19
				d.DTWrite32((fp + 0), (uint32(v15)))
				bb = 36
			}
		case 36:
			{
				v15 = (v15 + 1)
				v17 = (v17 + 4)
				bb = 33
			}
		case 37:
			{
				v26 = (uint32((20 * v24)))
				d.DTWrite32((fp + 32), (uint32((v25 - v24))))
				bb = 39
			}
		case 38:
			{
				d.DTWrite32((fp + 8), 9999)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 12), 0)
				if v21 > 0 {
					bb = 58
				} else {
					bb = 59
				}
			}
		case 39:
			{
				if 1 != 0 {
					bb = 40
				} else {
					bb = 41
				}
			}
		case 40:
			{
				if v23 < (int32(d.DTRead32((fp + 0)))) {
					bb = 42
				} else {
					bb = 43
				}
			}
		case 41:
			{
				d.DTWrite32((fp + 16), (uint32(v21)))
				bb = 38
			}
		case 42:
			{
				v27 = ((fp + 336) + ((uint32(v21)) * 4))
				bb = 44
			}
		case 43:
			{
				v26 = (v26 + 20)
				if !(func() int32 {

					t2 := ((int32(d.DTRead32((fp + 32)))) - 1)
					d.DTWrite32((fp + 32), (uint32(t2)))
					return int32(t2)
				}() != 0) {
					bb = 55
				} else {
					bb = 56
				}
			}
		case 44:
			{
				if (int32(d.DTRead32(v20))) != 0 {
					bb = 47
				} else {
					bb = 48
				}
			}
		case 45:
			{
				if v23 < (int32(d.DTRead32((fp + 0)))) {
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
				if (v26 < 400) && ((uint32(v23)) < 20) {
					bb = 49
				} else {
					bb = 50
				}
			}
		case 48:
			{
				v20 = (v20 + 4)
				v23 = (v23 + 1)
				bb = 45
			}
		case 49:
			{
				v28 = ((uint32(v23)) + v26)
				if (int32(d.DTRead32(
					((uint32((int32(d.DTRead32((fp + 52)))))) + (4 * ((uint32(v23)) + v26)))))) !=
					(-(1)) {
					bb = 51
				} else {
					bb = 52
				}
			}
		case 50:
			{
				bb = 48
			}
		case 51:
			{
				v29 = (int32(d.DTRead32(
					(((uint32((int32(d.DTRead32((fp + 52)))))) + (4 * v28)) + 3200))))
				if (v29 == (-(1))) ||
					(v29 == (int32(d.DTRead32((fp + 84))))) {
					bb = 53
				} else {
					bb = 54
				}
			}
		case 52:
			{
				bb = 50
			}
		case 53:
			{
				d.DTWrite32(v27, v28)
				v21 = (v21 + 1)
				v27 = (v27 + 4)
				bb = 54
			}
		case 54:
			{
				bb = 52
			}
		case 55:
			{
				bb = 41
			}
		case 56:
			{
				v23 = ((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56)))))
				bb = 39
			}
		case 57:
			{
				bb = 56
			}
		case 58:
			{
				d.DTWrite32((fp + 20), (fp + 336))
				bb = 60
			}
		case 59:
			{
				v36 = (int32(d.DTRead32((fp + 52))))
				v37 = d.DTRead32((fp + 76))
				d.DTWrite32(
					(fp + 20),
					(uint32((int32(d.DTRead32(((fp + 336) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				d.DTWrite32(
					(fp + 44),
					(uint32(DTCdivI32((int32(d.DTRead32((fp + 20)))), 20))))
				v38 = ((int32(d.DTRead32((fp + 24)))) + DTCdivI32((int32(d.DTRead32((fp + 20)))), 20))
				v39 = (DTCremI32((int32(d.DTRead32((fp + 20)))), 20) + (int32(d.DTRead32((fp + 56)))))
				d.DTWrite32(
					(fp + 16),
					(uint32(DTCremI32((int32(d.DTRead32((fp + 20)))), 20))))
				d.DTWrite32((fp + 56), (uint32(v39)))
				v40 = (v39 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((v39 + (int32(d.DTRead32((fp + 68))))))))
				if v38 < (v38 + (int32(d.DTRead32((fp + 80))))) {
					bb = 68
				} else {
					bb = 69
				}
			}
		case 60:
			{
				v30 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					(-(20)))
				v31 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 40)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					20)))))
				v32 = (uint32(dt16130_abs((v30 + (int32(d.DTRead32((fp + 48))))))))
				v33 = dt16130_abs((int32((v31 - v32))))
				v34 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					20))) + dt16130_abs(((int32(d.DTRead32((fp + 60)))) + v30))))) + (6 * (v32 + v31)))))
				if v34 >= (int32(d.DTRead32((fp + 8)))) {
					bb = 63
				} else {
					bb = 65
				}
			}
		case 61:
			{
				if v35 {
					bb = 60
				} else {
					bb = 62
				}
			}
		case 62:
			{
				bb = 59
			}
		case 63:
			{
				if (v34 == (int32(d.DTRead32((fp + 8))))) &&
					(v33 < (int32(d.DTRead32((fp + 4))))) {
					bb = 66
				} else {
					bb = 67
				}
			}
		case 64:
			{
				v35 = (func() int32 {

					t3 := ((int32(d.DTRead32((fp + 12)))) + 1)
					d.DTWrite32((fp + 12), (uint32(t3)))
					return int32(t3)
				}() < (int32(d.DTRead32((fp + 16)))))
				d.DTWrite32(
					(fp + 20),
					(d.DTRead32((fp + 20)) + 4))
				bb = 61
			}
		case 65:
			{
				d.DTWrite32((fp + 8), (uint32(v34)))
				d.DTWrite32((fp + 4), (uint32(v33)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 64
			}
		case 66:
			{
				d.DTWrite32((fp + 4), (uint32(v33)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 67
			}
		case 67:
			{
				bb = 64
			}
		case 68:
			{
				v41 = (uint32((20 * v38)))
				d.DTWrite32(
					(fp + 32),
					(uint32((int32(d.DTRead32((fp + 80)))))))
				bb = 70
			}
		case 69:
			{
				d.DTWrite32((uint32((v36 + 7400))), 0)
				v44 = ((int32(d.DTRead32((fp + 24)))) & 15)
				d.DTWrite32((fp + 24), (uint32(v44)))
				d.DTWrite32((fp + 64), (uint32((16 * v44))))
				d.DTWrite32((fp + 8), d.DTRead32((fp + 76)))
				v45 = (v39 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((v39 + (int32(d.DTRead32((fp + 68))))))))
				if v38 < (v38 + (int32(d.DTRead32((fp + 80))))) {
					bb = 86
				} else {
					bb = 87
				}
			}
		case 70:
			{
				v42 = (uint32(v39))
				if v39 < v40 {
					bb = 73
				} else {
					bb = 74
				}
			}
		case 71:
			{
				if (int32(d.DTRead32((fp + 32)))) != 0 {
					bb = 70
				} else {
					bb = 72
				}
			}
		case 72:
			{
				bb = 69
			}
		case 73:
			{
				bb = 75
			}
		case 74:
			{
				v41 = (v41 + 20)
				d.DTWrite32(
					(fp + 32),
					(uint32(((int32(d.DTRead32((fp + 32)))) - 1))))
				bb = 71
			}
		case 75:
			{
				if (int32(d.DTRead32(v37))) != 0 {
					bb = 78
				} else {
					bb = 79
				}
			}
		case 76:
			{
				if (int32(v42)) < (int32(d.DTRead32((fp + 0)))) {
					bb = 75
				} else {
					bb = 77
				}
			}
		case 77:
			{
				v39 = (int32(d.DTRead32((fp + 56))))
				bb = 74
			}
		case 78:
			{
				if (v41 < 400) && (v42 < 20) {
					bb = 80
				} else {
					bb = 81
				}
			}
		case 79:
			{
				v40 = (int32(d.DTRead32((fp + 0))))
				v37 = (v37 + 4)
				v42 = (v42 + 1)
				bb = 76
			}
		case 80:
			{
				v43 = (int32(d.DTRead32(
					(((uint32(v36)) + (4 * (v41 + v42))) + 3200))))
				if v43 != (-(1)) {
					bb = 82
				} else {
					bb = 83
				}
			}
		case 81:
			{
				bb = 79
			}
		case 82:
			{
				if (v43 - 5) == (int32(d.DTRead32((fp + 64)))) {
					bb = 84
				} else {
					bb = 85
				}
			}
		case 83:
			{
				bb = 81
			}
		case 84:
			{
				d.DTWrite32((fp + 24), (uint32((int32(d.DTRead32(v37))))))
				bb = 85
			}
		case 85:
			{
				v36 = (int32(d.DTRead32((fp + 52))))
				bb = 83
			}
		case 86:
			{
				v46 = (uint32((20 * v38)))
				d.DTWrite32(
					(fp + 32),
					(uint32((int32(d.DTRead32((fp + 80)))))))
				bb = 88
			}
		case 87:
			{
				if v44 != 15 {
					bb = 104
				} else {
					bb = 105
				}
			}
		case 88:
			{
				v47 = (uint32(v39))
				if v39 < v45 {
					bb = 91
				} else {
					bb = 92
				}
			}
		case 89:
			{
				if (int32(d.DTRead32((fp + 32)))) != 0 {
					bb = 88
				} else {
					bb = 90
				}
			}
		case 90:
			{
				v44 = (int32(d.DTRead32((fp + 24))))
				bb = 87
			}
		case 91:
			{
				bb = 93
			}
		case 92:
			{
				v46 = (v46 + 20)
				d.DTWrite32(
					(fp + 32),
					(uint32(((int32(d.DTRead32((fp + 32)))) - 1))))
				bb = 89
			}
		case 93:
			{
				if ((((int32(d.DTRead32((fp + 64)))) &
					(int32(d.DTRead32(d.DTRead32((fp + 8)))))) !=
					0) &&
					(v46 < 400)) &&
					(v47 < 20) {
					bb = 96
				} else {
					bb = 97
				}
			}
		case 94:
			{
				if (int32(v47)) < (int32(d.DTRead32((fp + 0)))) {
					bb = 93
				} else {
					bb = 95
				}
			}
		case 95:
			{
				v39 = (int32(d.DTRead32((fp + 56))))
				bb = 92
			}
		case 96:
			{
				v48 = (v46 + v47)
				if (v46 + v47) !=
					(uint32((int32(d.DTRead32((fp + 20)))))) {
					bb = 98
				} else {
					bb = 99
				}
			}
		case 97:
			{
				v45 = (int32(d.DTRead32((fp + 0))))
				v47 = (v47 + 1)
				d.DTWrite32(
					(fp + 8),
					(d.DTRead32((fp + 8)) + 4))
				bb = 94
			}
		case 98:
			{
				v49 = (int32(d.DTRead32(
					(((uint32(v36)) + (4 * v48)) + 3200))))
				v50 = (0 != 0)
				d.DTWrite32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((uint32((v36 + 7400)))))))) + 6800))),
					(uint32((int32((v48 + 400))))))
				if v49 != (-(1)) {
					bb = 100
				} else {
					bb = 101
				}
			}
		case 99:
			{
				bb = 97
			}
		case 100:
			{
				v50 = (v49 >= 5)
				bb = 101
			}
		case 101:
			{
				d.DTWrite32(
					(uint32((v36 + 7400))),
					(uint32(((int32(d.DTRead32((uint32((v36 + 7400)))))) + 1))))
				if v50 {
					bb = 102
				} else {
					bb = 103
				}
			}
		case 102:
			{
				d.DTInvoke(0x10009c80, DTContext{This: uint32(this), A2: int32((int32(d.DTRead32((fp + 84))))), A3: int32((v49 - 5)), A4: int32(56)})
				bb = 103
			}
		case 103:
			{
				bb = 99
			}
		case 104:
			{
				t4 := v44
				switch t4 {
				case 1:
					bb = 107
				case 2:
					bb = 108
				case 4:
					bb = 109
				case 8:
					bb = 110
				default:
					bb = 111
				}
			}
		case 105:
			{
				v51 = (int32(d.DTRead32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((fp + 20)))))) + 1600))))))
				if v51 == (-(1)) {
					bb = 119
				} else {
					bb = 120
				}
			}
		case 106:
			{
				bb = 117
			}
		case 107:
			{
				v51 = 0
				bb = 106
			}
		case 108:
			{
				v51 = 1
				bb = 106
			}
		case 109:
			{
				v51 = 2
				bb = 106
			}
		case 110:
			{
				v51 = 3
				bb = 106
			}
		case 111:
			{
				v51 = (int32(d.DTRead32((fp + 92))))
				bb = 106
			}
		case 112:
			{
				bb = 108
			}
		case 113:
			{
				bb = 109
			}
		case 114:
			{
				bb = 110
			}
		case 115:
			{
				bb = 111
			}
		case 116:
			{
				bb = 106
			}
		case 117:
			{
				v56 = (int32(d.DTRead32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((fp + 20)))))) + 1600))))))
				if v56 == (-(1)) {
					bb = 141
				} else {
					bb = 142
				}
			}
		case 118:
			{
				bb = 105
			}
		case 119:
			{
				v51 = (int32(d.DTRead32((fp + 88))))
				bb = 120
			}
		case 120:
			{
				v52 = ((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44)))))
				v53 = ((int32(d.DTRead32((fp + 40)))) - (int32(d.DTRead32((fp + 16)))))
				v54 = dt16130_abs(((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44))))))
				v55 = dt16130_abs(((int32(d.DTRead32((fp + 40)))) - (int32(d.DTRead32((fp + 16))))))
				if v55 == v54 {
					bb = 121
				} else {
					bb = 123
				}
			}
		case 121:
			{
				if !(v51 != 0) {
					bb = 124
				} else {
					bb = 125
				}
			}
		case 122:
			{
				if v53 >= 0 {
					v51 = 1
				} else {
					v51 = 3
				}
				bb = 117
			}
		case 123:
			{
				if v55 < v54 {
					bb = 147
				} else {
					bb = 148
				}
			}
		case 124:
			{
				if v52 > 0 {
					bb = 126
				} else {
					bb = 127
				}
			}
		case 125:
			{
				if v51 == 1 {
					bb = 129
				} else {
					bb = 130
				}
			}
		case 126:
			{
				if v53 >= 0 {
					v51 = 1
				} else {
					v51 = 3
				}
				bb = 127
			}
		case 127:
			{
				bb = 117
			}
		case 128:
			{
				bb = 125
			}
		case 129:
			{
				if v53 < 0 {
					bb = 131
				} else {
					bb = 132
				}
			}
		case 130:
			{
				if v51 != 2 {
					bb = 134
				} else {
					bb = 135
				}
			}
		case 131:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 132
			}
		case 132:
			{
				bb = 117
			}
		case 133:
			{
				bb = 130
			}
		case 134:
			{
				if (v51 == 3) && (v53 > 0) {
					bb = 136
				} else {
					bb = 137
				}
			}
		case 135:
			{
				if v52 >= 0 {
					bb = 139
				} else {
					bb = 140
				}
			}
		case 136:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 137
			}
		case 137:
			{
				bb = 117
			}
		case 138:
			{
				bb = 135
			}
		case 139:
			{
				bb = 117
			}
		case 140:
			{
				bb = 122
			}
		case 141:
			{
				v56 = (int32(d.DTRead32((fp + 88))))
				bb = 142
			}
		case 142:
			{
				if v51 == v56 {
					bb = 143
				} else {
					bb = 144
				}
			}
		case 143:
			{
				v51 = (-(1))
				bb = 144
			}
		case 144:
			{
				v57 = d.DTRead32((fp + 72))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1544),
					(uint32((int32(d.DTRead32((fp + 16)))))))
				d.DTWrite32((d.DTRead32((fp + 72)) + 1540), 2)
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1548),
					(uint32((int32(d.DTRead32((fp + 44)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1552),
					(uint32((int32(d.DTRead32((fp + 20)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1556),
					(uint32(v51)))
				bb = 145
			}
		case 145:
			{
				d.DTWrite32(
					(v57 + 1468),
					(uint32((int32(d.DTRead32((fp + 84)))))))
				v76 = (int32(d.DTRead32((v57 + 2072))))
				d.DTWrite32((v57 + 1464), 1)
				d.DTWrite32((v57 + 1472), 0)
				d.DTWrite32((v57 + 1476), 3)
				d.DTWrite32((v57 + 1500), (uint32((dt16130_bool(v76 > 0)))))
				d.DTWrite8(a2, uint8(dt16130_bool(v76 > 0)))
				return 0
			}
		case 146:
			{
				bb = 140
			}
		case 147:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 117
			}
		case 148:
			{
				bb = 122
			}
		case 149:
			{
				bb = 148
			}
		case 150:
			{
				bb = 31
			}
		case 151:
			{
				if ((int32(d.DTRead32(v58))) == 1) &&
					((int32(d.DTRead32((v58 + 116)))) != 99) {
					bb = 154
				} else {
					bb = 155
				}
			}
		case 152:
			{
				if v60 < 20 {
					bb = 151
				} else {
					bb = 153
				}
			}
		case 153:
			{
				d.DTWrite32((fp + 4), (uint32(v59)))
				v62 = 0
				v63 = 9999
				d.DTWrite32((fp + 0), 0)
				if (int32(d.DTRead32((fp + 4)))) > 0 {
					bb = 156
				} else {
					bb = 157
				}
			}
		case 154:
			{
				d.DTWrite32(v61, (uint32(v60)))
				v59 = (v59 + 1)
				v61 = (v61 + 4)
				bb = 155
			}
		case 155:
			{
				v58 = (v58 + 156)
				v60 = (v60 + 1)
				bb = 152
			}
		case 156:
			{
				v64 = (fp + 116)
				bb = 158
			}
		case 157:
			{
				v67 = (int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))) + 3728))))))
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(
							((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))) + 3724)))))))))
				v68 = 0
				v69 = (int32(d.DTRead32((uint32(((int32(d.DTRead32((fp + 52)))) + 6440))))))
				d.DTWrite32((fp + 16), 0)
				if v69 > 0 {
					bb = 163
				} else {
					bb = 164
				}
			}
		case 158:
			{
				v65 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v64))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v66 = (int32(((((int64((uint32(((uint64(v65)) >> 32))))) ^ v65) - (int64((uint32(((uint64(v65)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v64))))) + 3728)))))) - (int32(d.DTRead32((fp + 60)))))))))))
				if v66 < v63 {
					bb = 161
				} else {
					bb = 162
				}
			}
		case 159:
			{
				if v62 < (int32(d.DTRead32((fp + 4)))) {
					bb = 158
				} else {
					bb = 160
				}
			}
		case 160:
			{
				bb = 157
			}
		case 161:
			{
				v63 = v66
				d.DTWrite32((fp + 0), (uint32(v62)))
				bb = 162
			}
		case 162:
			{
				v62 = (v62 + 1)
				v64 = (v64 + 4)
				bb = 159
			}
		case 163:
			{
				d.DTMemcpy(
					(fp + 336),
					d.DTRead32((fp + 92)),
					(uint32((4 * v69))))
				v68 = v69
				d.DTWrite32((fp + 16), (uint32(v69)))
				bb = 164
			}
		case 164:
			{
				d.DTWrite32((fp + 8), 9999)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 12), 0)
				if v68 > 0 {
					bb = 165
				} else {
					bb = 166
				}
			}
		case 165:
			{
				d.DTWrite32((fp + 24), (fp + 336))
				bb = 167
			}
		case 166:
			{
				v75 = (int32(d.DTRead32(((fp + 336) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4)))))
				d.DTWrite32((d.DTRead32((fp + 72)) + 1540), 2)
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1552),
					(uint32(v75)))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1556),
					(uint32(4294967295)))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1544),
					(uint32(DTCremI32(v75, 20))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1548),
					(uint32(DTCdivI32(v75, 20))))
				v57 = d.DTRead32((fp + 72))
				bb = 145
			}
		case 167:
			{
				v70 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 40)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					20)))))
				v71 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					(-(20)))
				v72 = (uint32(dt16130_abs((v71 + v67))))
				v73 = dt16130_abs((int32((v70 - v72))))
				v74 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					20))) + dt16130_abs((v71 + (int32(d.DTRead32((fp + 60))))))))) + (6 * (v72 + v70)))))
				if v74 >= (int32(d.DTRead32((fp + 8)))) {
					bb = 170
				} else {
					bb = 172
				}
			}
		case 168:
			{
				if v35 {
					bb = 167
				} else {
					bb = 169
				}
			}
		case 169:
			{
				bb = 166
			}
		case 170:
			{
				if (v74 == (int32(d.DTRead32((fp + 8))))) &&
					(v73 < (int32(d.DTRead32((fp + 4))))) {
					bb = 173
				} else {
					bb = 174
				}
			}
		case 171:
			{
				v35 = (func() int32 {

					t5 := ((int32(d.DTRead32((fp + 12)))) + 1)
					d.DTWrite32((fp + 12), (uint32(t5)))
					return int32(t5)
				}() < (int32(d.DTRead32((fp + 16)))))
				d.DTWrite32(
					(fp + 24),
					(d.DTRead32((fp + 24)) + 4))
				bb = 168
			}
		case 172:
			{
				d.DTWrite32((fp + 8), (uint32(v74)))
				d.DTWrite32((fp + 4), (uint32(v73)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 171
			}
		case 173:
			{
				d.DTWrite32((fp + 4), (uint32(v73)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 174
			}
		case 174:
			{
				bb = 171
			}
		case 175:
			{
				return 0
			}
		default:
			panic("unreachable")
		}
	}

}

func (d *DTRuntime) DT16130_f_1001a7c0(this uint32, a2 uint32) int32 {
	fp := d.DTEnter(1936)
	r := d.DT16130_f_1001a7c0_body(fp, this, a2)
	d.DTLeave(1936)
	return r
}

func (d *DTRuntime) DT16130_f_1001a7c0_body(fp uint32, this uint32, a2 uint32) int32 {

	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	var v7 uint32 = 0
	var v8 int32 = 0
	var v9 int32 = 0
	var v10 int32 = 0
	var v11 uint32 = 0
	var v12 uint32 = 0
	var v13 int32 = 0
	var v14 int32 = 0
	var v15 int32 = 0
	var v16 int32 = 0
	var v17 uint32 = 0
	var v18 int64 = 0
	var v19 int32 = 0
	var v20 uint32 = 0
	var v21 int32 = 0
	var v22 int32 = 0
	var v23 int32 = 0
	var v24 int32 = 0
	var v25 int32 = 0
	var v26 uint32 = 0
	var v27 uint32 = 0
	var v28 uint32 = 0
	var v29 int32 = 0
	var v30 int32 = 0
	var v31 uint32 = 0
	var v32 uint32 = 0
	var v33 int32 = 0
	var v34 int32 = 0
	var v35 bool = false
	var v36 int32 = 0
	var v37 uint32 = 0
	var v38 int32 = 0
	var v39 int32 = 0
	var v40 int32 = 0
	var v41 uint32 = 0
	var v42 uint32 = 0
	var v43 int32 = 0
	var v44 int32 = 0
	var v45 int32 = 0
	var v46 uint32 = 0
	var v47 uint32 = 0
	var v48 uint32 = 0
	var v49 int32 = 0
	var v50 bool = false
	var v51 int32 = 0
	var v52 int32 = 0
	var v53 int32 = 0
	var v54 int32 = 0
	var v55 int32 = 0
	var v56 int32 = 0
	var v57 uint32 = 0
	var v58 uint32 = 0
	var v59 int32 = 0
	var v60 int32 = 0
	var v61 uint32 = 0
	var v62 int32 = 0
	var v63 int32 = 0
	var v64 uint32 = 0
	var v65 int64 = 0
	var v66 int32 = 0
	var v67 int32 = 0
	var v68 int32 = 0
	var v69 int32 = 0
	var v70 uint32 = 0
	var v71 int32 = 0
	var v72 uint32 = 0
	var v73 int32 = 0
	var v74 int32 = 0
	var v75 int32 = 0
	var v76 int32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v3 = (uint32((int32(d.DTRead32(d.DTRead32(this))))))
				v4 = (int32(d.DTRead32((v3 + 20))))
				d.DTWrite32(
					(fp + 72),
					(uint32((int32(d.DTRead32((v3 + 28)))))))
				v5 = (int32(d.DTRead32((d.DTRead32((fp + 72)) + 1388))))
				d.DTWrite32((fp + 92), (uint32((v4 + 4840))))
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32((v3 + 12)))))))
				d.DTWrite32((fp + 52), (uint32(v4)))
				d.DTWrite32((fp + 84), (uint32(v5)))
				v6 = (uint32(((int32(d.DTRead32((fp + 40)))) + (716 * v5))))
				d.DTWrite32(
					(fp + 44),
					(uint32((int32(d.DTRead32((v6 + 380)))))))
				d.DTWrite32(
					(fp + 60),
					(uint32((int32(d.DTRead32((v6 + 384)))))))
				d.DTWrite32(
					(fp + 88),
					(uint32((int32(d.DTRead32((v6 + 388)))))))
				d.DTInvoke(0x100064e0, DTContext{This: uint32(this), A2: int32((fp + 216)), A3: int32((int32((fp + 104)))), A4: int32((int32(d.DTRead32((d.DTRead32((fp + 72)) + 1384))))), A5: int32(v5), A6: 0})
				d.DTInvoke(0x10006940, DTContext{This: uint32(this), A2: int32((fp + 100)), A3: int32(0), A4: int32(0), A5: int32(8), A6: 1})
				d.DTWrite32(
					(fp + 56),
					(uint32((int32(d.DTRead32(d.DTRead32((fp + 100))))))))
				d.DTWrite32(
					(fp + 24),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 4)))))))
				d.DTWrite32(
					(fp + 68),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 8)))))))
				d.DTWrite32(
					(fp + 76),
					(d.DTRead32((fp + 100)) + 16))
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 12), 0)
				d.DTWrite32(
					(fp + 80),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 12)))))))
				d.DTWrite32(
					(fp + 16),
					(uint32(((int32(d.DTRead32((fp + 40)))) + 3600))))
				d.DTWrite32((fp + 32), (fp + 236))
				d.DTWrite32((fp + 0), (fp + 116))
				v7 = (uint32(((int32(d.DTRead32((fp + 40)))) + 3600)))
				bb = 1
			}
		case 1:
			{
				if ((int32(d.DTRead32(v7))) == 1) &&
					((int32(d.DTRead32((v7 + 116)))) != 99) {
					bb = 4
				} else {
					bb = 5
				}
			}
		case 2:
			{
				if (int32(d.DTRead32((fp + 12)))) < 20 {
					bb = 1
				} else {
					bb = 3
				}
			}
		case 3:
			{
				if (int32(d.DTRead32((fp + 4)))) > 0 {
					bb = 30
				} else {
					bb = 31
				}
			}
		case 4:
			{
				v8 = ((int32(d.DTRead32((fp + 56)))) + (int32(d.DTRead32((v7 + 124)))))
				v9 = ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((v7 + 128)))))
				d.DTWrite8((fp + 39), 0)
				v10 = (v8 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite8((fp + 31), 0)
				d.DTWrite32(
					(fp + 20),
					(uint32((v9 + (int32(d.DTRead32((fp + 80))))))))
				d.DTWrite32((fp + 8), d.DTRead32((fp + 76)))
				d.DTWrite32((fp + 48), (uint32(v9)))
				if v9 < (v9 + (int32(d.DTRead32((fp + 80))))) {
					bb = 6
				} else {
					bb = 7
				}
			}
		case 5:
			{
				v7 = (v7 + 156)
				d.DTWrite32((fp + 16), v7)
				d.DTWrite32(
					(fp + 12),
					(uint32(((int32(d.DTRead32((fp + 12)))) + 1))))
				bb = 2
			}
		case 6:
			{
				v11 = (uint32((20 * v9)))
				bb = 8
			}
		case 7:
			{
				bb = 5
			}
		case 8:
			{
				v12 = (uint32(v8))
				if v8 < v10 {
					bb = 11
				} else {
					bb = 12
				}
			}
		case 9:
			{
				if (int32(d.DTRead32((fp + 48)))) <
					(int32(d.DTRead32((fp + 20)))) {
					bb = 8
				} else {
					bb = 10
				}
			}
		case 10:
			{
				if (int32((int8(d.DTRead8((fp + 39)))))) == 1 {
					bb = 26
				} else {
					bb = 27
				}
			}
		case 11:
			{
				bb = 13
			}
		case 12:
			{
				v11 = (v11 + 20)
				d.DTWrite32(
					(fp + 48),
					(uint32(((int32(d.DTRead32((fp + 48)))) + 1))))
				bb = 9
			}
		case 13:
			{
				if (int32(d.DTRead32(d.DTRead32((fp + 8))))) != 0 {
					bb = 16
				} else {
					bb = 17
				}
			}
		case 14:
			{
				if (int32(v12)) < (v8 + (int32(d.DTRead32((fp + 68))))) {
					bb = 13
				} else {
					bb = 15
				}
			}
		case 15:
			{
				bb = 12
			}
		case 16:
			{
				if (v11 < 400) && (v12 < 20) {
					bb = 18
				} else {
					bb = 19
				}
			}
		case 17:
			{
				v12 = (v12 + 1)
				d.DTWrite32(
					(fp + 8),
					(d.DTRead32((fp + 8)) + 4))
				v10 = (v8 + (int32(d.DTRead32((fp + 68)))))
				bb = 14
			}
		case 18:
			{
				v13 = (int32((4 * (v11 + v12))))
				if (int32(d.DTRead32((uint32((v13 + v4)))))) !=
					(-(1)) {
					bb = 20
				} else {
					bb = 21
				}
			}
		case 19:
			{
				bb = 17
			}
		case 20:
			{
				v14 = (int32(d.DTRead32((uint32(((v13 + v4) + 3200))))))
				if (v14 == (-(1))) || (v14 == v5) {
					bb = 22
				} else {
					bb = 23
				}
			}
		case 21:
			{
				bb = 19
			}
		case 22:
			{
				d.DTWrite8((fp + 39), 1)
				if (v12 == (uint32((int32(d.DTRead32((fp + 44))))))) &&
					((int32(d.DTRead32((fp + 48)))) ==
						(int32(d.DTRead32((fp + 60))))) {
					bb = 24
				} else {
					bb = 25
				}
			}
		case 23:
			{
				bb = 21
			}
		case 24:
			{
				d.DTWrite8((fp + 31), 1)
				bb = 25
			}
		case 25:
			{
				bb = 23
			}
		case 26:
			{
				d.DTWrite32(
					d.DTRead32((fp + 0)),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				d.DTWrite32(
					(fp + 4),
					(uint32(((int32(d.DTRead32((fp + 4)))) + 1))))
				d.DTWrite32(
					(fp + 0),
					(d.DTRead32((fp + 0)) + 4))
				bb = 27
			}
		case 27:
			{
				if (int32((int8(d.DTRead8((fp + 31)))))) == 1 {
					bb = 28
				} else {
					bb = 29
				}
			}
		case 28:
			{
				{
					a0 := (func() uint32 {

						t1 := d.DTRead32((fp + 32))
						d.DTWrite32((fp + 32), (t1 + 4))
						return uint32(t1)
					}())
					a1 := (uint32((int32(d.DTRead32((fp + 12))))))
					d.DTWrite32(a0, a1)
				}
				bb = 29
			}
		case 29:
			{
				v7 = d.DTRead32((fp + 16))
				bb = 7
			}
		case 30:
			{
				v15 = 0
				v16 = 9999
				d.DTWrite32((fp + 0), 0)
				v17 = (fp + 116)
				bb = 32
			}
		case 31:
			{
				v58 = (uint32(((int32(d.DTRead32((fp + 40)))) + 3600)))
				v59 = 0
				v60 = 0
				v61 = (fp + 116)
				bb = 151
			}
		case 32:
			{
				v18 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v17))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v19 = (int32(((((int64((uint32(((uint64(v18)) >> 32))))) ^ v18) - (int64((uint32(((uint64(v18)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v17))))) + 3728)))))) - (int32(d.DTRead32((fp + 60)))))))))))
				if v19 < v16 {
					bb = 35
				} else {
					bb = 36
				}
			}
		case 33:
			{
				if v15 < (int32(d.DTRead32((fp + 4)))) {
					bb = 32
				} else {
					bb = 34
				}
			}
		case 34:
			{
				v20 = d.DTRead32((fp + 76))
				v21 = 0
				d.DTWrite32((fp + 16), 0)
				d.DTWrite32(
					(fp + 64),
					(uint32((int32(d.DTRead32(((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				v22 = (((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32((fp + 64)))))) + 3600)
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32((fp + 64)))))) + 3724)))))))))
				v23 = ((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56)))))
				d.DTWrite32(
					(fp + 48),
					(uint32((int32(d.DTRead32((uint32((v22 + 128)))))))))
				v24 = ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56))))) + (int32(d.DTRead32((fp + 68))))))))
				v25 = (((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48))))) + (int32(d.DTRead32((fp + 80)))))
				if ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48))))) <
					v25 {
					bb = 37
				} else {
					bb = 38
				}
			}
		case 35:
			{
				v16 = v19
				d.DTWrite32((fp + 0), (uint32(v15)))
				bb = 36
			}
		case 36:
			{
				v15 = (v15 + 1)
				v17 = (v17 + 4)
				bb = 33
			}
		case 37:
			{
				v26 = (uint32((20 * v24)))
				d.DTWrite32((fp + 32), (uint32((v25 - v24))))
				bb = 39
			}
		case 38:
			{
				d.DTWrite32((fp + 8), 9999)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 12), 0)
				if v21 > 0 {
					bb = 58
				} else {
					bb = 59
				}
			}
		case 39:
			{
				if 1 != 0 {
					bb = 40
				} else {
					bb = 41
				}
			}
		case 40:
			{
				if v23 < (int32(d.DTRead32((fp + 0)))) {
					bb = 42
				} else {
					bb = 43
				}
			}
		case 41:
			{
				d.DTWrite32((fp + 16), (uint32(v21)))
				bb = 38
			}
		case 42:
			{
				v27 = ((fp + 336) + ((uint32(v21)) * 4))
				bb = 44
			}
		case 43:
			{
				v26 = (v26 + 20)
				if !(func() int32 {

					t2 := ((int32(d.DTRead32((fp + 32)))) - 1)
					d.DTWrite32((fp + 32), (uint32(t2)))
					return int32(t2)
				}() != 0) {
					bb = 55
				} else {
					bb = 56
				}
			}
		case 44:
			{
				if (int32(d.DTRead32(v20))) != 0 {
					bb = 47
				} else {
					bb = 48
				}
			}
		case 45:
			{
				if v23 < (int32(d.DTRead32((fp + 0)))) {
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
				if (v26 < 400) && ((uint32(v23)) < 20) {
					bb = 49
				} else {
					bb = 50
				}
			}
		case 48:
			{
				v20 = (v20 + 4)
				v23 = (v23 + 1)
				bb = 45
			}
		case 49:
			{
				v28 = ((uint32(v23)) + v26)
				if (int32(d.DTRead32(
					((uint32((int32(d.DTRead32((fp + 52)))))) + (4 * ((uint32(v23)) + v26)))))) !=
					(-(1)) {
					bb = 51
				} else {
					bb = 52
				}
			}
		case 50:
			{
				bb = 48
			}
		case 51:
			{
				v29 = (int32(d.DTRead32(
					(((uint32((int32(d.DTRead32((fp + 52)))))) + (4 * v28)) + 3200))))
				if (v29 == (-(1))) ||
					(v29 == (int32(d.DTRead32((fp + 84))))) {
					bb = 53
				} else {
					bb = 54
				}
			}
		case 52:
			{
				bb = 50
			}
		case 53:
			{
				d.DTWrite32(v27, v28)
				v21 = (v21 + 1)
				v27 = (v27 + 4)
				bb = 54
			}
		case 54:
			{
				bb = 52
			}
		case 55:
			{
				bb = 41
			}
		case 56:
			{
				v23 = ((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56)))))
				bb = 39
			}
		case 57:
			{
				bb = 56
			}
		case 58:
			{
				d.DTWrite32((fp + 20), (fp + 336))
				bb = 60
			}
		case 59:
			{
				v36 = (int32(d.DTRead32((fp + 52))))
				v37 = d.DTRead32((fp + 76))
				d.DTWrite32(
					(fp + 20),
					(uint32((int32(d.DTRead32(((fp + 336) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				d.DTWrite32(
					(fp + 44),
					(uint32(DTCdivI32((int32(d.DTRead32((fp + 20)))), 20))))
				v38 = ((int32(d.DTRead32((fp + 24)))) + DTCdivI32((int32(d.DTRead32((fp + 20)))), 20))
				v39 = (DTCremI32((int32(d.DTRead32((fp + 20)))), 20) + (int32(d.DTRead32((fp + 56)))))
				d.DTWrite32(
					(fp + 16),
					(uint32(DTCremI32((int32(d.DTRead32((fp + 20)))), 20))))
				d.DTWrite32((fp + 56), (uint32(v39)))
				v40 = (v39 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((v39 + (int32(d.DTRead32((fp + 68))))))))
				if v38 < (v38 + (int32(d.DTRead32((fp + 80))))) {
					bb = 68
				} else {
					bb = 69
				}
			}
		case 60:
			{
				v30 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					(-(20)))
				v31 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 40)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					20)))))
				v32 = (uint32(dt16130_abs((v30 + (int32(d.DTRead32((fp + 48))))))))
				v33 = dt16130_abs((int32((v31 - v32))))
				v34 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					20))) + dt16130_abs(((int32(d.DTRead32((fp + 60)))) + v30))))) + (6 * (v32 + v31)))))
				if v34 >= (int32(d.DTRead32((fp + 8)))) {
					bb = 63
				} else {
					bb = 65
				}
			}
		case 61:
			{
				if v35 {
					bb = 60
				} else {
					bb = 62
				}
			}
		case 62:
			{
				bb = 59
			}
		case 63:
			{
				if (v34 == (int32(d.DTRead32((fp + 8))))) &&
					(v33 < (int32(d.DTRead32((fp + 4))))) {
					bb = 66
				} else {
					bb = 67
				}
			}
		case 64:
			{
				v35 = (func() int32 {

					t3 := ((int32(d.DTRead32((fp + 12)))) + 1)
					d.DTWrite32((fp + 12), (uint32(t3)))
					return int32(t3)
				}() < (int32(d.DTRead32((fp + 16)))))
				d.DTWrite32(
					(fp + 20),
					(d.DTRead32((fp + 20)) + 4))
				bb = 61
			}
		case 65:
			{
				d.DTWrite32((fp + 8), (uint32(v34)))
				d.DTWrite32((fp + 4), (uint32(v33)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 64
			}
		case 66:
			{
				d.DTWrite32((fp + 4), (uint32(v33)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 67
			}
		case 67:
			{
				bb = 64
			}
		case 68:
			{
				v41 = (uint32((20 * v38)))
				d.DTWrite32(
					(fp + 32),
					(uint32((int32(d.DTRead32((fp + 80)))))))
				bb = 70
			}
		case 69:
			{
				d.DTWrite32((uint32((v36 + 7400))), 0)
				v44 = ((int32(d.DTRead32((fp + 24)))) & 15)
				d.DTWrite32((fp + 24), (uint32(v44)))
				d.DTWrite32((fp + 64), (uint32((16 * v44))))
				d.DTWrite32((fp + 8), d.DTRead32((fp + 76)))
				v45 = (v39 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((v39 + (int32(d.DTRead32((fp + 68))))))))
				if v38 < (v38 + (int32(d.DTRead32((fp + 80))))) {
					bb = 86
				} else {
					bb = 87
				}
			}
		case 70:
			{
				v42 = (uint32(v39))
				if v39 < v40 {
					bb = 73
				} else {
					bb = 74
				}
			}
		case 71:
			{
				if (int32(d.DTRead32((fp + 32)))) != 0 {
					bb = 70
				} else {
					bb = 72
				}
			}
		case 72:
			{
				bb = 69
			}
		case 73:
			{
				bb = 75
			}
		case 74:
			{
				v41 = (v41 + 20)
				d.DTWrite32(
					(fp + 32),
					(uint32(((int32(d.DTRead32((fp + 32)))) - 1))))
				bb = 71
			}
		case 75:
			{
				if (int32(d.DTRead32(v37))) != 0 {
					bb = 78
				} else {
					bb = 79
				}
			}
		case 76:
			{
				if (int32(v42)) < (int32(d.DTRead32((fp + 0)))) {
					bb = 75
				} else {
					bb = 77
				}
			}
		case 77:
			{
				v39 = (int32(d.DTRead32((fp + 56))))
				bb = 74
			}
		case 78:
			{
				if (v41 < 400) && (v42 < 20) {
					bb = 80
				} else {
					bb = 81
				}
			}
		case 79:
			{
				v40 = (int32(d.DTRead32((fp + 0))))
				v37 = (v37 + 4)
				v42 = (v42 + 1)
				bb = 76
			}
		case 80:
			{
				v43 = (int32(d.DTRead32(
					(((uint32(v36)) + (4 * (v41 + v42))) + 3200))))
				if v43 != (-(1)) {
					bb = 82
				} else {
					bb = 83
				}
			}
		case 81:
			{
				bb = 79
			}
		case 82:
			{
				if (v43 - 5) == (int32(d.DTRead32((fp + 64)))) {
					bb = 84
				} else {
					bb = 85
				}
			}
		case 83:
			{
				bb = 81
			}
		case 84:
			{
				d.DTWrite32((fp + 24), (uint32((int32(d.DTRead32(v37))))))
				bb = 85
			}
		case 85:
			{
				v36 = (int32(d.DTRead32((fp + 52))))
				bb = 83
			}
		case 86:
			{
				v46 = (uint32((20 * v38)))
				d.DTWrite32(
					(fp + 32),
					(uint32((int32(d.DTRead32((fp + 80)))))))
				bb = 88
			}
		case 87:
			{
				if v44 != 15 {
					bb = 104
				} else {
					bb = 105
				}
			}
		case 88:
			{
				v47 = (uint32(v39))
				if v39 < v45 {
					bb = 91
				} else {
					bb = 92
				}
			}
		case 89:
			{
				if (int32(d.DTRead32((fp + 32)))) != 0 {
					bb = 88
				} else {
					bb = 90
				}
			}
		case 90:
			{
				v44 = (int32(d.DTRead32((fp + 24))))
				bb = 87
			}
		case 91:
			{
				bb = 93
			}
		case 92:
			{
				v46 = (v46 + 20)
				d.DTWrite32(
					(fp + 32),
					(uint32(((int32(d.DTRead32((fp + 32)))) - 1))))
				bb = 89
			}
		case 93:
			{
				if ((((int32(d.DTRead32((fp + 64)))) &
					(int32(d.DTRead32(d.DTRead32((fp + 8)))))) !=
					0) &&
					(v46 < 400)) &&
					(v47 < 20) {
					bb = 96
				} else {
					bb = 97
				}
			}
		case 94:
			{
				if (int32(v47)) < (int32(d.DTRead32((fp + 0)))) {
					bb = 93
				} else {
					bb = 95
				}
			}
		case 95:
			{
				v39 = (int32(d.DTRead32((fp + 56))))
				bb = 92
			}
		case 96:
			{
				v48 = (v46 + v47)
				if (v46 + v47) !=
					(uint32((int32(d.DTRead32((fp + 20)))))) {
					bb = 98
				} else {
					bb = 99
				}
			}
		case 97:
			{
				v45 = (int32(d.DTRead32((fp + 0))))
				v47 = (v47 + 1)
				d.DTWrite32(
					(fp + 8),
					(d.DTRead32((fp + 8)) + 4))
				bb = 94
			}
		case 98:
			{
				v49 = (int32(d.DTRead32(
					(((uint32(v36)) + (4 * v48)) + 3200))))
				v50 = (0 != 0)
				d.DTWrite32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((uint32((v36 + 7400)))))))) + 6800))),
					(uint32((int32((v48 + 400))))))
				if v49 != (-(1)) {
					bb = 100
				} else {
					bb = 101
				}
			}
		case 99:
			{
				bb = 97
			}
		case 100:
			{
				v50 = (v49 >= 5)
				bb = 101
			}
		case 101:
			{
				d.DTWrite32(
					(uint32((v36 + 7400))),
					(uint32(((int32(d.DTRead32((uint32((v36 + 7400)))))) + 1))))
				if v50 {
					bb = 102
				} else {
					bb = 103
				}
			}
		case 102:
			{
				d.DTInvoke(0x10009c80, DTContext{This: uint32(this), A2: int32((int32(d.DTRead32((fp + 84))))), A3: int32((v49 - 5)), A4: int32(57)})
				bb = 103
			}
		case 103:
			{
				bb = 99
			}
		case 104:
			{
				t4 := v44
				switch t4 {
				case 1:
					bb = 107
				case 2:
					bb = 108
				case 4:
					bb = 109
				case 8:
					bb = 110
				default:
					bb = 111
				}
			}
		case 105:
			{
				v51 = (int32(d.DTRead32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((fp + 20)))))) + 1600))))))
				if v51 == (-(1)) {
					bb = 119
				} else {
					bb = 120
				}
			}
		case 106:
			{
				bb = 117
			}
		case 107:
			{
				v51 = 0
				bb = 106
			}
		case 108:
			{
				v51 = 1
				bb = 106
			}
		case 109:
			{
				v51 = 2
				bb = 106
			}
		case 110:
			{
				v51 = 3
				bb = 106
			}
		case 111:
			{
				v51 = (int32(d.DTRead32((fp + 92))))
				bb = 106
			}
		case 112:
			{
				bb = 108
			}
		case 113:
			{
				bb = 109
			}
		case 114:
			{
				bb = 110
			}
		case 115:
			{
				bb = 111
			}
		case 116:
			{
				bb = 106
			}
		case 117:
			{
				v56 = (int32(d.DTRead32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((fp + 20)))))) + 1600))))))
				if v56 == (-(1)) {
					bb = 141
				} else {
					bb = 142
				}
			}
		case 118:
			{
				bb = 105
			}
		case 119:
			{
				v51 = (int32(d.DTRead32((fp + 88))))
				bb = 120
			}
		case 120:
			{
				v52 = ((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44)))))
				v53 = ((int32(d.DTRead32((fp + 40)))) - (int32(d.DTRead32((fp + 16)))))
				v54 = dt16130_abs(((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44))))))
				v55 = dt16130_abs(((int32(d.DTRead32((fp + 40)))) - (int32(d.DTRead32((fp + 16))))))
				if v55 == v54 {
					bb = 121
				} else {
					bb = 123
				}
			}
		case 121:
			{
				if !(v51 != 0) {
					bb = 124
				} else {
					bb = 125
				}
			}
		case 122:
			{
				if v53 >= 0 {
					v51 = 1
				} else {
					v51 = 3
				}
				bb = 117
			}
		case 123:
			{
				if v55 < v54 {
					bb = 147
				} else {
					bb = 148
				}
			}
		case 124:
			{
				if v52 > 0 {
					bb = 126
				} else {
					bb = 127
				}
			}
		case 125:
			{
				if v51 == 1 {
					bb = 129
				} else {
					bb = 130
				}
			}
		case 126:
			{
				if v53 >= 0 {
					v51 = 1
				} else {
					v51 = 3
				}
				bb = 127
			}
		case 127:
			{
				bb = 117
			}
		case 128:
			{
				bb = 125
			}
		case 129:
			{
				if v53 < 0 {
					bb = 131
				} else {
					bb = 132
				}
			}
		case 130:
			{
				if v51 != 2 {
					bb = 134
				} else {
					bb = 135
				}
			}
		case 131:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 132
			}
		case 132:
			{
				bb = 117
			}
		case 133:
			{
				bb = 130
			}
		case 134:
			{
				if (v51 == 3) && (v53 > 0) {
					bb = 136
				} else {
					bb = 137
				}
			}
		case 135:
			{
				if v52 >= 0 {
					bb = 139
				} else {
					bb = 140
				}
			}
		case 136:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 137
			}
		case 137:
			{
				bb = 117
			}
		case 138:
			{
				bb = 135
			}
		case 139:
			{
				bb = 117
			}
		case 140:
			{
				bb = 122
			}
		case 141:
			{
				v56 = (int32(d.DTRead32((fp + 88))))
				bb = 142
			}
		case 142:
			{
				if v51 == v56 {
					bb = 143
				} else {
					bb = 144
				}
			}
		case 143:
			{
				v51 = (-(1))
				bb = 144
			}
		case 144:
			{
				v57 = d.DTRead32((fp + 72))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1544),
					(uint32((int32(d.DTRead32((fp + 16)))))))
				d.DTWrite32((d.DTRead32((fp + 72)) + 1540), 2)
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1548),
					(uint32((int32(d.DTRead32((fp + 44)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1552),
					(uint32((int32(d.DTRead32((fp + 20)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1556),
					(uint32(v51)))
				bb = 145
			}
		case 145:
			{
				d.DTWrite32(
					(v57 + 1468),
					(uint32((int32(d.DTRead32((fp + 84)))))))
				v76 = (int32(d.DTRead32((v57 + 2072))))
				d.DTWrite32((v57 + 1464), 1)
				d.DTWrite32((v57 + 1472), 0)
				d.DTWrite32((v57 + 1476), 9)
				d.DTWrite32((v57 + 1500), (uint32((dt16130_bool(v76 > 0)))))
				d.DTWrite8(a2, uint8(dt16130_bool(v76 > 0)))
				return 0
			}
		case 146:
			{
				bb = 140
			}
		case 147:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 117
			}
		case 148:
			{
				bb = 122
			}
		case 149:
			{
				bb = 148
			}
		case 150:
			{
				bb = 31
			}
		case 151:
			{
				if ((int32(d.DTRead32(v58))) == 1) &&
					((int32(d.DTRead32((v58 + 116)))) != 99) {
					bb = 154
				} else {
					bb = 155
				}
			}
		case 152:
			{
				if v60 < 20 {
					bb = 151
				} else {
					bb = 153
				}
			}
		case 153:
			{
				d.DTWrite32((fp + 4), (uint32(v59)))
				v62 = 0
				v63 = 9999
				d.DTWrite32((fp + 0), 0)
				if (int32(d.DTRead32((fp + 4)))) > 0 {
					bb = 156
				} else {
					bb = 157
				}
			}
		case 154:
			{
				d.DTWrite32(v61, (uint32(v60)))
				v59 = (v59 + 1)
				v61 = (v61 + 4)
				bb = 155
			}
		case 155:
			{
				v58 = (v58 + 156)
				v60 = (v60 + 1)
				bb = 152
			}
		case 156:
			{
				v64 = (fp + 116)
				bb = 158
			}
		case 157:
			{
				v67 = (int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))) + 3728))))))
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(
							((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))) + 3724)))))))))
				v68 = 0
				v69 = (int32(d.DTRead32((uint32(((int32(d.DTRead32((fp + 52)))) + 6440))))))
				d.DTWrite32((fp + 16), 0)
				if v69 > 0 {
					bb = 163
				} else {
					bb = 164
				}
			}
		case 158:
			{
				v65 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v64))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v66 = (int32(((((int64((uint32(((uint64(v65)) >> 32))))) ^ v65) - (int64((uint32(((uint64(v65)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v64))))) + 3728)))))) - (int32(d.DTRead32((fp + 60)))))))))))
				if v66 < v63 {
					bb = 161
				} else {
					bb = 162
				}
			}
		case 159:
			{
				if v62 < (int32(d.DTRead32((fp + 4)))) {
					bb = 158
				} else {
					bb = 160
				}
			}
		case 160:
			{
				bb = 157
			}
		case 161:
			{
				v63 = v66
				d.DTWrite32((fp + 0), (uint32(v62)))
				bb = 162
			}
		case 162:
			{
				v62 = (v62 + 1)
				v64 = (v64 + 4)
				bb = 159
			}
		case 163:
			{
				d.DTMemcpy(
					(fp + 336),
					d.DTRead32((fp + 92)),
					(uint32((4 * v69))))
				v68 = v69
				d.DTWrite32((fp + 16), (uint32(v69)))
				bb = 164
			}
		case 164:
			{
				d.DTWrite32((fp + 8), 9999)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 12), 0)
				if v68 > 0 {
					bb = 165
				} else {
					bb = 166
				}
			}
		case 165:
			{
				d.DTWrite32((fp + 24), (fp + 336))
				bb = 167
			}
		case 166:
			{
				v75 = (int32(d.DTRead32(((fp + 336) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4)))))
				d.DTWrite32((d.DTRead32((fp + 72)) + 1540), 2)
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1552),
					(uint32(v75)))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1556),
					(uint32(4294967295)))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1544),
					(uint32(DTCremI32(v75, 20))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1548),
					(uint32(DTCdivI32(v75, 20))))
				v57 = d.DTRead32((fp + 72))
				bb = 145
			}
		case 167:
			{
				v70 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 40)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					20)))))
				v71 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					(-(20)))
				v72 = (uint32(dt16130_abs((v71 + v67))))
				v73 = dt16130_abs((int32((v70 - v72))))
				v74 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					20))) + dt16130_abs((v71 + (int32(d.DTRead32((fp + 60))))))))) + (6 * (v72 + v70)))))
				if v74 >= (int32(d.DTRead32((fp + 8)))) {
					bb = 170
				} else {
					bb = 172
				}
			}
		case 168:
			{
				if v35 {
					bb = 167
				} else {
					bb = 169
				}
			}
		case 169:
			{
				bb = 166
			}
		case 170:
			{
				if (v74 == (int32(d.DTRead32((fp + 8))))) &&
					(v73 < (int32(d.DTRead32((fp + 4))))) {
					bb = 173
				} else {
					bb = 174
				}
			}
		case 171:
			{
				v35 = (func() int32 {

					t5 := ((int32(d.DTRead32((fp + 12)))) + 1)
					d.DTWrite32((fp + 12), (uint32(t5)))
					return int32(t5)
				}() < (int32(d.DTRead32((fp + 16)))))
				d.DTWrite32(
					(fp + 24),
					(d.DTRead32((fp + 24)) + 4))
				bb = 168
			}
		case 172:
			{
				d.DTWrite32((fp + 8), (uint32(v74)))
				d.DTWrite32((fp + 4), (uint32(v73)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 171
			}
		case 173:
			{
				d.DTWrite32((fp + 4), (uint32(v73)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 174
			}
		case 174:
			{
				bb = 171
			}
		case 175:
			{
				return 0
			}
		default:
			panic("unreachable")
		}
	}

}

func (d *DTRuntime) DT16130_f_1001b200(this uint32, a2 uint32) int32 {
	fp := d.DTEnter(1952)
	r := d.DT16130_f_1001b200_body(fp, this, a2)
	d.DTLeave(1952)
	return r
}

func (d *DTRuntime) DT16130_f_1001b200_body(fp uint32, this uint32, a2 uint32) int32 {

	var v3 uint32 = 0
	var v4 uint32 = 0
	var v5 int32 = 0
	var v6 int32 = 0
	var v7 int32 = 0
	var v8 int32 = 0
	var v9 uint32 = 0
	var v10 int32 = 0
	var v11 int32 = 0
	var v12 int32 = 0
	var v13 int32 = 0
	var v14 uint32 = 0
	var v15 uint32 = 0
	var v16 uint32 = 0
	var v17 uint32 = 0
	var v18 int32 = 0
	var v19 int32 = 0
	var v20 uint32 = 0
	var v21 bool = false
	var v22 int32 = 0
	var v23 int32 = 0
	var v24 uint32 = 0
	var v25 int32 = 0
	var v26 int32 = 0
	var v27 int32 = 0
	var v28 uint32 = 0
	var v29 int32 = 0
	var v30 int32 = 0
	var v31 int32 = 0
	var v32 int32 = 0
	var v33 int32 = 0
	var v34 uint32 = 0
	var v35 uint32 = 0
	var v36 uint32 = 0
	var v37 int32 = 0
	var v38 int32 = 0
	var v39 uint32 = 0
	var v40 uint32 = 0
	var v41 int32 = 0
	var v42 int32 = 0
	var v43 int32 = 0
	var v44 uint32 = 0
	var v45 uint32 = 0
	var v46 int32 = 0
	var v47 uint32 = 0
	var v48 uint32 = 0
	var v49 uint32 = 0
	var v50 int32 = 0
	var v51 int8 = 0
	var v52 int32 = 0
	var v53 uint32 = 0
	var v54 uint32 = 0
	var v55 uint32 = 0
	var v56 uint32 = 0
	var v57 int32 = 0
	var v58 bool = false
	var v59 int32 = 0
	var v60 int32 = 0
	var v61 int32 = 0
	var v62 int32 = 0
	var v63 int32 = 0
	var v64 int32 = 0
	var v65 uint32 = 0
	var v66 uint32 = 0
	var v67 int32 = 0
	var v68 int32 = 0
	var v69 uint32 = 0
	var v70 int32 = 0
	var v71 int32 = 0
	var v72 uint32 = 0
	var v73 int32 = 0
	var v74 int32 = 0
	var v75 int32 = 0
	var v76 int32 = 0
	var v77 uint32 = 0
	var v78 int32 = 0
	var v79 uint32 = 0
	var v80 int32 = 0
	var v81 int32 = 0
	var v82 uint32 = 0
	var v83 int32 = 0
	var v84 int32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v3 = d.DTRead32(this)
				d.DTWrite32((fp + 104), this)
				v4 = (uint32((int32(d.DTRead32(v3)))))
				v5 = (int32(d.DTRead32((v4 + 12))))
				v6 = (int32(d.DTRead32((v4 + 20))))
				d.DTWrite32(
					(fp + 80),
					(uint32((int32(d.DTRead32((v4 + 28)))))))
				v7 = (int32(d.DTRead32((d.DTRead32((fp + 80)) + 1388))))
				v8 = (int32(d.DTRead32((d.DTRead32((fp + 80)) + 1384))))
				d.DTWrite32((fp + 108), (uint32((v6 + 4840))))
				d.DTWrite32((fp + 12), (uint32(v5)))
				d.DTWrite32((fp + 56), (uint32(v6)))
				d.DTWrite32((fp + 92), (uint32(v7)))
				v9 = (uint32((v5 + (716 * v7))))
				d.DTWrite32(
					(fp + 44),
					(uint32((int32(d.DTRead32((v9 + 380)))))))
				v10 = (int32(d.DTRead32((v9 + 384))))
				v11 = (int32(d.DTRead32((v9 + 388))))
				d.DTWrite32((fp + 64), (uint32(v10)))
				d.DTWrite32((fp + 100), (uint32(v11)))
				d.DTInvoke(0x100064e0, DTContext{This: uint32(d.DTRead32((fp + 104))), A2: int32((fp + 232)), A3: int32((int32((fp + 120)))), A4: int32(v8), A5: int32(v7), A6: 0})
				d.DTInvoke(0x10006940, DTContext{This: uint32(this), A2: int32((fp + 116)), A3: int32(0), A4: int32(3), A5: int32(1), A6: 1})
				v12 = (int32(d.DTRead32((d.DTRead32((fp + 116)) + 4))))
				d.DTWrite32(
					(fp + 60),
					(uint32((int32(d.DTRead32(d.DTRead32((fp + 116))))))))
				d.DTWrite32((fp + 28), (uint32(v12)))
				v13 = (int32(d.DTRead32((d.DTRead32((fp + 116)) + 12))))
				d.DTWrite32(
					(fp + 76),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 116)) + 8)))))))
				d.DTWrite32(
					(fp + 72),
					(d.DTRead32((fp + 116)) + 16))
				d.DTWrite32((fp + 40), 0)
				d.DTWrite32((fp + 8), 0)
				d.DTWrite32((fp + 84), (uint32(v13)))
				d.DTWrite32((fp + 112), (uint32((v5 + 3600))))
				d.DTWrite32((fp + 0), (uint32((v5 + 3600))))
				d.DTWrite32((fp + 36), (fp + 252))
				d.DTWrite32((fp + 68), (fp + 132))
				bb = 1
			}
		case 1:
			{
				if ((int32(d.DTRead32(d.DTRead32((fp + 0))))) == 1) &&
					((int32(d.DTRead32((d.DTRead32((fp + 0)) + 116)))) !=
						99) {
					bb = 4
				} else {
					bb = 5
				}
			}
		case 2:
			{
				if v21 {
					bb = 1
				} else {
					bb = 3
				}
			}
		case 3:
			{
				if (int32(d.DTRead32((fp + 40)))) > 0 {
					bb = 33
				} else {
					bb = 34
				}
			}
		case 4:
			{
				d.DTWrite32(
					(fp + 48),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 0)) + 124)))))))
				v14 = (uint32(((int32(d.DTRead32((fp + 48)))) + (int32(d.DTRead32((fp + 60)))))))
				d.DTWrite32(
					(fp + 52),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 0)) + 128)))))))
				v15 = d.DTRead32((fp + 72))
				d.DTWrite8((fp + 35), 0)
				d.DTWrite32(
					(fp + 4),
					(uint32((((int32(d.DTRead32((fp + 48)))) + (int32(d.DTRead32((fp + 60))))) + (int32(d.DTRead32((fp + 76))))))))
				d.DTWrite32(
					(fp + 96),
					(uint32((((int32(d.DTRead32((fp + 52)))) + (int32(d.DTRead32((fp + 28))))) + (int32(d.DTRead32((fp + 84))))))))
				d.DTWrite8((fp + 27), 0)
				d.DTWrite32(
					(fp + 20),
					(uint32(((int32(d.DTRead32((fp + 52)))) + (int32(d.DTRead32((fp + 28))))))))
				if ((int32(d.DTRead32((fp + 52)))) + (int32(d.DTRead32((fp + 28))))) <
					(int32(d.DTRead32((fp + 96)))) {
					bb = 6
				} else {
					bb = 7
				}
			}
		case 5:
			{
				v21 = (((int32(d.DTRead32((fp + 8)))) + 1) < 20)
				d.DTWrite32(
					(fp + 0),
					(d.DTRead32((fp + 0)) + 156))
				d.DTWrite32(
					(fp + 8),
					(uint32(((int32(d.DTRead32((fp + 8)))) + 1))))
				bb = 2
			}
		case 6:
			{
				v16 = (uint32((20 * ((int32(d.DTRead32((fp + 52)))) + (int32(d.DTRead32((fp + 28))))))))
				bb = 8
			}
		case 7:
			{
				bb = 5
			}
		case 8:
			{
				if 1 != 0 {
					bb = 9
				} else {
					bb = 10
				}
			}
		case 9:
			{
				v17 = v14
				if ((int32(d.DTRead32((fp + 48)))) + (int32(d.DTRead32((fp + 60))))) <
					(int32(d.DTRead32((fp + 4)))) {
					bb = 11
				} else {
					bb = 12
				}
			}
		case 10:
			{
				if (int32((int8(d.DTRead8((fp + 35)))))) == 1 {
					bb = 29
				} else {
					bb = 30
				}
			}
		case 11:
			{
				bb = 13
			}
		case 12:
			{
				v16 = (v16 + 20)
				if func() int32 {

					t1 := ((int32(d.DTRead32((fp + 20)))) + 1)
					d.DTWrite32((fp + 20), (uint32(t1)))
					return int32(t1)
				}() >= (int32(d.DTRead32((fp + 96)))) {
					bb = 26
				} else {
					bb = 27
				}
			}
		case 13:
			{
				if (int32(d.DTRead32(v15))) != 0 {
					bb = 16
				} else {
					bb = 17
				}
			}
		case 14:
			{
				if (int32(v17)) < (int32(d.DTRead32((fp + 4)))) {
					bb = 13
				} else {
					bb = 15
				}
			}
		case 15:
			{
				bb = 12
			}
		case 16:
			{
				if (v16 < 400) && (v17 < 20) {
					bb = 18
				} else {
					bb = 19
				}
			}
		case 17:
			{
				v15 = (v15 + 4)
				v17 = (v17 + 1)
				bb = 14
			}
		case 18:
			{
				v18 = (int32((4 * (v16 + v17))))
				if (int32(d.DTRead32((uint32((v18 + v6)))))) !=
					(-(1)) {
					bb = 20
				} else {
					bb = 21
				}
			}
		case 19:
			{
				bb = 17
			}
		case 20:
			{
				v19 = (int32(d.DTRead32((uint32(((v18 + v6) + 3200))))))
				if (v19 == (-(1))) || (v19 == v7) {
					bb = 22
				} else {
					bb = 23
				}
			}
		case 21:
			{
				bb = 19
			}
		case 22:
			{
				d.DTWrite8((fp + 35), 1)
				if (v17 == (uint32((int32(d.DTRead32((fp + 44))))))) &&
					((int32(d.DTRead32((fp + 20)))) ==
						(int32(d.DTRead32((fp + 64))))) {
					bb = 24
				} else {
					bb = 25
				}
			}
		case 23:
			{
				bb = 21
			}
		case 24:
			{
				d.DTWrite8((fp + 27), 1)
				bb = 25
			}
		case 25:
			{
				bb = 23
			}
		case 26:
			{
				bb = 10
			}
		case 27:
			{
				v14 = (uint32(((int32(d.DTRead32((fp + 48)))) + (int32(d.DTRead32((fp + 60)))))))
				bb = 8
			}
		case 28:
			{
				bb = 27
			}
		case 29:
			{
				v20 = d.DTRead32((fp + 68))
				d.DTWrite32(
					d.DTRead32((fp + 68)),
					(uint32((int32(d.DTRead32((fp + 8)))))))
				d.DTWrite32(
					(fp + 40),
					(uint32(((int32(d.DTRead32((fp + 40)))) + 1))))
				d.DTWrite32((fp + 68), (v20 + 4))
				bb = 30
			}
		case 30:
			{
				if (int32((int8(d.DTRead8((fp + 27)))))) == 1 {
					bb = 31
				} else {
					bb = 32
				}
			}
		case 31:
			{
				d.DTWrite32(
					d.DTRead32((fp + 36)),
					(uint32((int32(d.DTRead32((fp + 8)))))))
				d.DTWrite32(
					(fp + 36),
					(d.DTRead32((fp + 36)) + 4))
				bb = 32
			}
		case 32:
			{
				bb = 7
			}
		case 33:
			{
				v22 = 0
				v23 = 9999
				d.DTWrite32((fp + 0), 0)
				v24 = (fp + 132)
				bb = 35
			}
		case 34:
			{
				v66 = d.DTRead32((fp + 112))
				v67 = 0
				v68 = 0
				v69 = (fp + 132)
				bb = 154
			}
		case 35:
			{
				v25 = (((int32(d.DTRead32((fp + 12)))) + (156 * (int32(d.DTRead32(v24))))) + 3600)
				d.DTWrite32(
					(fp + 48),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 12)))) + (156 * (int32(d.DTRead32(v24))))) + 3724)))))))))
				d.DTWrite32(
					(fp + 52),
					(uint32((int32(d.DTRead32((uint32((v25 + 128)))))))))
				v26 = (dt16130_abs(((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44)))))) + dt16130_abs(((int32(d.DTRead32((fp + 52)))) - (int32(d.DTRead32((fp + 64)))))))
				if v26 < v23 {
					bb = 38
				} else {
					bb = 39
				}
			}
		case 36:
			{
				if v22 < (int32(d.DTRead32((fp + 40)))) {
					bb = 35
				} else {
					bb = 37
				}
			}
		case 37:
			{
				v27 = (int32(d.DTRead32((fp + 12))))
				v28 = d.DTRead32((fp + 72))
				v29 = 0
				d.DTWrite32(
					(fp + 88),
					(uint32((int32(d.DTRead32(((fp + 132) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				d.DTWrite32((fp + 12), 0)
				v30 = ((v27 + (156 * (int32(d.DTRead32((fp + 88)))))) + 3600)
				d.DTWrite32(
					(fp + 48),
					(uint32((int32(d.DTRead32(
						(uint32(((v27 + (156 * (int32(d.DTRead32((fp + 88)))))) + 3724)))))))))
				v31 = ((int32(d.DTRead32((fp + 48)))) + (int32(d.DTRead32((fp + 60)))))
				d.DTWrite32(
					(fp + 52),
					(uint32((int32(d.DTRead32((uint32((v30 + 128)))))))))
				v32 = ((int32(d.DTRead32((fp + 28)))) + (int32(d.DTRead32((fp + 52)))))
				d.DTWrite32(
					(fp + 16),
					(uint32(((int32(d.DTRead32((fp + 48)))) + (int32(d.DTRead32((fp + 60))))))))
				d.DTWrite32(
					(fp + 4),
					(uint32((((int32(d.DTRead32((fp + 48)))) + (int32(d.DTRead32((fp + 60))))) + (int32(d.DTRead32((fp + 76))))))))
				v33 = (((int32(d.DTRead32((fp + 28)))) + (int32(d.DTRead32((fp + 52))))) + (int32(d.DTRead32((fp + 84)))))
				if ((int32(d.DTRead32((fp + 28)))) + (int32(d.DTRead32((fp + 52))))) <
					v33 {
					bb = 40
				} else {
					bb = 41
				}
			}
		case 38:
			{
				v23 = v26
				d.DTWrite32((fp + 0), (uint32(v22)))
				bb = 39
			}
		case 39:
			{
				v22 = (v22 + 1)
				v24 = (v24 + 4)
				bb = 36
			}
		case 40:
			{
				v34 = (uint32((20 * v32)))
				d.DTWrite32((fp + 36), (uint32((v33 - v32))))
				bb = 42
			}
		case 41:
			{
				d.DTWrite32((fp + 4), 9999)
				d.DTWrite32((fp + 16), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 8), 0)
				if v29 > 0 {
					bb = 61
				} else {
					bb = 62
				}
			}
		case 42:
			{
				if 1 != 0 {
					bb = 43
				} else {
					bb = 44
				}
			}
		case 43:
			{
				if v31 < (int32(d.DTRead32((fp + 4)))) {
					bb = 45
				} else {
					bb = 46
				}
			}
		case 44:
			{
				d.DTWrite32((fp + 12), (uint32(v29)))
				bb = 41
			}
		case 45:
			{
				v35 = ((fp + 352) + ((uint32(v29)) * 4))
				bb = 47
			}
		case 46:
			{
				v34 = (v34 + 20)
				if !(func() int32 {

					t2 := ((int32(d.DTRead32((fp + 36)))) - 1)
					d.DTWrite32((fp + 36), (uint32(t2)))
					return int32(t2)
				}() != 0) {
					bb = 58
				} else {
					bb = 59
				}
			}
		case 47:
			{
				if (int32(d.DTRead32(v28))) != 0 {
					bb = 50
				} else {
					bb = 51
				}
			}
		case 48:
			{
				if v31 < (int32(d.DTRead32((fp + 4)))) {
					bb = 47
				} else {
					bb = 49
				}
			}
		case 49:
			{
				bb = 46
			}
		case 50:
			{
				if (v34 < 400) && ((uint32(v31)) < 20) {
					bb = 52
				} else {
					bb = 53
				}
			}
		case 51:
			{
				v28 = (v28 + 4)
				v31 = (v31 + 1)
				bb = 48
			}
		case 52:
			{
				v36 = (v34 + (uint32(v31)))
				if (int32(d.DTRead32(
					((uint32((int32(d.DTRead32((fp + 56)))))) + (4 * (v34 + (uint32(v31)))))))) !=
					(-(1)) {
					bb = 54
				} else {
					bb = 55
				}
			}
		case 53:
			{
				bb = 51
			}
		case 54:
			{
				v37 = (int32(d.DTRead32(
					(((uint32((int32(d.DTRead32((fp + 56)))))) + (4 * v36)) + 3200))))
				if (v37 == (-(1))) ||
					(v37 == (int32(d.DTRead32((fp + 92))))) {
					bb = 56
				} else {
					bb = 57
				}
			}
		case 55:
			{
				bb = 53
			}
		case 56:
			{
				d.DTWrite32(v35, v36)
				v29 = (v29 + 1)
				v35 = (v35 + 4)
				bb = 57
			}
		case 57:
			{
				bb = 55
			}
		case 58:
			{
				bb = 44
			}
		case 59:
			{
				v31 = (int32(d.DTRead32((fp + 16))))
				bb = 42
			}
		case 60:
			{
				bb = 59
			}
		case 61:
			{
				d.DTWrite32((fp + 20), (fp + 352))
				bb = 63
			}
		case 62:
			{
				v43 = (int32(d.DTRead32((fp + 56))))
				d.DTWrite32(
					(fp + 20),
					(uint32((int32(d.DTRead32(((fp + 352) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				d.DTWrite32(
					(fp + 12),
					(uint32(DTCremI32((int32(d.DTRead32((fp + 20)))), 20))))
				d.DTWrite32(
					(fp + 44),
					(uint32(DTCdivI32((int32(d.DTRead32((fp + 20)))), 20))))
				d.DT16130_f_1001bca0(this, (int32((fp + 132))), (int32(d.DTRead32((fp + 40)))), (uint32(DTCremI32((int32(d.DTRead32((fp + 20)))), 20))), (uint32(DTCdivI32((int32(d.DTRead32((fp + 20)))), 20))), (int32(d.DTRead32((fp + 20)))), (fp + 88), (fp + 48), (fp + 52))
				v44 = (uint32((DTCremI32((int32(d.DTRead32((fp + 20)))), 20) + (int32(d.DTRead32((fp + 60)))))))
				v45 = d.DTRead32((fp + 72))
				v46 = (DTCdivI32((int32(d.DTRead32((fp + 20)))), 20) + (int32(d.DTRead32((fp + 28)))))
				d.DTWrite32((fp + 68), v44)
				v47 = (v44 + (uint32((int32(d.DTRead32((fp + 76)))))))
				d.DTWrite32(
					(fp + 4),
					(uint32(((int32(v44)) + (int32(d.DTRead32((fp + 76))))))))
				if v46 < (v46 + (int32(d.DTRead32((fp + 84))))) {
					bb = 71
				} else {
					bb = 72
				}
			}
		case 63:
			{
				v38 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					(-(20)))
				v39 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 48)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					20)))))
				v40 = (uint32(dt16130_abs((v38 + (int32(d.DTRead32((fp + 52))))))))
				v41 = dt16130_abs((int32((v39 - v40))))
				v42 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					20))) + dt16130_abs(((int32(d.DTRead32((fp + 64)))) + v38))))) + (6 * (v40 + v39)))))
				if v42 >= (int32(d.DTRead32((fp + 4)))) {
					bb = 66
				} else {
					bb = 68
				}
			}
		case 64:
			{
				if v21 {
					bb = 63
				} else {
					bb = 65
				}
			}
		case 65:
			{
				bb = 62
			}
		case 66:
			{
				if (v42 == (int32(d.DTRead32((fp + 4))))) &&
					(v41 < (int32(d.DTRead32((fp + 16))))) {
					bb = 69
				} else {
					bb = 70
				}
			}
		case 67:
			{
				v21 = (func() int32 {

					t3 := ((int32(d.DTRead32((fp + 8)))) + 1)
					d.DTWrite32((fp + 8), (uint32(t3)))
					return int32(t3)
				}() < (int32(d.DTRead32((fp + 12)))))
				d.DTWrite32(
					(fp + 20),
					(d.DTRead32((fp + 20)) + 4))
				bb = 64
			}
		case 68:
			{
				d.DTWrite32((fp + 4), (uint32(v42)))
				d.DTWrite32((fp + 16), (uint32(v41)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 8)))))))
				bb = 67
			}
		case 69:
			{
				d.DTWrite32((fp + 16), (uint32(v41)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 8)))))))
				bb = 70
			}
		case 70:
			{
				bb = 67
			}
		case 71:
			{
				v48 = (uint32((20 * v46)))
				d.DTWrite32(
					(fp + 36),
					(uint32((int32(d.DTRead32((fp + 84)))))))
				bb = 73
			}
		case 72:
			{
				v51 = (int8((int32(d.DTRead32((fp + 60))))))
				d.DTWrite32((uint32((v43 + 7400))), 0)
				v52 = ((int32(v51)) & 15)
				d.DTWrite32((fp + 60), (uint32(v52)))
				d.DTWrite32((fp + 96), (uint32((16 * v52))))
				d.DTWrite32((fp + 28), d.DTRead32((fp + 72)))
				v53 = (v44 + (uint32((int32(d.DTRead32((fp + 76)))))))
				d.DTWrite32(
					(fp + 4),
					(uint32(((int32(v44)) + (int32(d.DTRead32((fp + 76))))))))
				if v46 < (v46 + (int32(d.DTRead32((fp + 84))))) {
					bb = 89
				} else {
					bb = 90
				}
			}
		case 73:
			{
				v49 = v44
				if (int32(v44)) < (int32(v47)) {
					bb = 76
				} else {
					bb = 77
				}
			}
		case 74:
			{
				if (int32(d.DTRead32((fp + 36)))) != 0 {
					bb = 73
				} else {
					bb = 75
				}
			}
		case 75:
			{
				bb = 72
			}
		case 76:
			{
				bb = 78
			}
		case 77:
			{
				v48 = (v48 + 20)
				d.DTWrite32(
					(fp + 36),
					(uint32(((int32(d.DTRead32((fp + 36)))) - 1))))
				bb = 74
			}
		case 78:
			{
				if (int32(d.DTRead32(v45))) != 0 {
					bb = 81
				} else {
					bb = 82
				}
			}
		case 79:
			{
				if (int32(v49)) < (int32(d.DTRead32((fp + 4)))) {
					bb = 78
				} else {
					bb = 80
				}
			}
		case 80:
			{
				v44 = d.DTRead32((fp + 68))
				bb = 77
			}
		case 81:
			{
				if (v48 < 400) && (v49 < 20) {
					bb = 83
				} else {
					bb = 84
				}
			}
		case 82:
			{
				v47 = (uint32((int32(d.DTRead32((fp + 4))))))
				v45 = (v45 + 4)
				v49 = (v49 + 1)
				bb = 79
			}
		case 83:
			{
				v50 = (int32(d.DTRead32(
					(((uint32(v43)) + (4 * (v48 + v49))) + 3200))))
				if v50 != (-(1)) {
					bb = 85
				} else {
					bb = 86
				}
			}
		case 84:
			{
				bb = 82
			}
		case 85:
			{
				if (v50 - 5) == (int32(d.DTRead32((fp + 88)))) {
					bb = 87
				} else {
					bb = 88
				}
			}
		case 86:
			{
				bb = 84
			}
		case 87:
			{
				d.DTWrite32((fp + 60), (uint32((int32(d.DTRead32(v45))))))
				bb = 88
			}
		case 88:
			{
				v43 = (int32(d.DTRead32((fp + 56))))
				bb = 86
			}
		case 89:
			{
				v54 = (uint32((20 * v46)))
				d.DTWrite32(
					(fp + 36),
					(uint32((int32(d.DTRead32((fp + 84)))))))
				bb = 91
			}
		case 90:
			{
				if v52 != 15 {
					bb = 107
				} else {
					bb = 108
				}
			}
		case 91:
			{
				v55 = v44
				if (int32(v44)) < (int32(v53)) {
					bb = 94
				} else {
					bb = 95
				}
			}
		case 92:
			{
				if (int32(d.DTRead32((fp + 36)))) != 0 {
					bb = 91
				} else {
					bb = 93
				}
			}
		case 93:
			{
				v52 = (int32(d.DTRead32((fp + 60))))
				bb = 90
			}
		case 94:
			{
				bb = 96
			}
		case 95:
			{
				v54 = (v54 + 20)
				d.DTWrite32(
					(fp + 36),
					(uint32(((int32(d.DTRead32((fp + 36)))) - 1))))
				bb = 92
			}
		case 96:
			{
				if ((((int32(d.DTRead32((fp + 96)))) &
					(int32(d.DTRead32(d.DTRead32((fp + 28)))))) !=
					0) &&
					(v54 < 400)) &&
					(v55 < 20) {
					bb = 99
				} else {
					bb = 100
				}
			}
		case 97:
			{
				if (int32(v55)) < (int32(d.DTRead32((fp + 4)))) {
					bb = 96
				} else {
					bb = 98
				}
			}
		case 98:
			{
				v44 = d.DTRead32((fp + 68))
				bb = 95
			}
		case 99:
			{
				v56 = (v54 + v55)
				if (v54 + v55) !=
					(uint32((int32(d.DTRead32((fp + 20)))))) {
					bb = 101
				} else {
					bb = 102
				}
			}
		case 100:
			{
				v53 = (uint32((int32(d.DTRead32((fp + 4))))))
				v55 = (v55 + 1)
				d.DTWrite32(
					(fp + 28),
					(d.DTRead32((fp + 28)) + 4))
				bb = 97
			}
		case 101:
			{
				v57 = (int32(d.DTRead32(
					(((uint32(v43)) + (4 * v56)) + 3200))))
				v58 = (0 != 0)
				d.DTWrite32(
					(uint32(((v43 + (4 * (int32(d.DTRead32((uint32((v43 + 7400)))))))) + 6800))),
					(uint32((int32((v56 + 400))))))
				if v57 != (-(1)) {
					bb = 103
				} else {
					bb = 104
				}
			}
		case 102:
			{
				bb = 100
			}
		case 103:
			{
				v58 = (v57 >= 5)
				bb = 104
			}
		case 104:
			{
				d.DTWrite32(
					(uint32((v43 + 7400))),
					(uint32(((int32(d.DTRead32((uint32((v43 + 7400)))))) + 1))))
				if v58 {
					bb = 105
				} else {
					bb = 106
				}
			}
		case 105:
			{
				d.DTInvoke(0x10009c80, DTContext{This: uint32(d.DTRead32((fp + 104))), A2: int32((int32(d.DTRead32((fp + 92))))), A3: int32((v57 - 5)), A4: int32(58)})
				bb = 106
			}
		case 106:
			{
				bb = 102
			}
		case 107:
			{
				t4 := v52
				switch t4 {
				case 1:
					bb = 110
				case 2:
					bb = 111
				case 4:
					bb = 112
				case 8:
					bb = 113
				default:
					bb = 114
				}
			}
		case 108:
			{
				v59 = (int32(d.DTRead32(
					(uint32(((v43 + (4 * (int32(d.DTRead32((fp + 20)))))) + 1600))))))
				if v59 == (-(1)) {
					bb = 122
				} else {
					bb = 123
				}
			}
		case 109:
			{
				bb = 120
			}
		case 110:
			{
				v59 = 0
				bb = 109
			}
		case 111:
			{
				v59 = 1
				bb = 109
			}
		case 112:
			{
				v59 = 2
				bb = 109
			}
		case 113:
			{
				v59 = 3
				bb = 109
			}
		case 114:
			{
				v59 = (int32(d.DTRead32((fp + 108))))
				bb = 109
			}
		case 115:
			{
				bb = 111
			}
		case 116:
			{
				bb = 112
			}
		case 117:
			{
				bb = 113
			}
		case 118:
			{
				bb = 114
			}
		case 119:
			{
				bb = 109
			}
		case 120:
			{
				v64 = (int32(d.DTRead32(
					(uint32(((v43 + (4 * (int32(d.DTRead32((fp + 20)))))) + 1600))))))
				if v64 == (-(1)) {
					bb = 144
				} else {
					bb = 145
				}
			}
		case 121:
			{
				bb = 108
			}
		case 122:
			{
				v59 = (int32(d.DTRead32((fp + 100))))
				bb = 123
			}
		case 123:
			{
				v60 = ((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 12)))))
				v61 = ((int32(d.DTRead32((fp + 52)))) - (int32(d.DTRead32((fp + 44)))))
				v62 = dt16130_abs(((int32(d.DTRead32((fp + 52)))) - (int32(d.DTRead32((fp + 44))))))
				v63 = dt16130_abs(((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 12))))))
				if v63 == v62 {
					bb = 124
				} else {
					bb = 126
				}
			}
		case 124:
			{
				if !(v59 != 0) {
					bb = 127
				} else {
					bb = 128
				}
			}
		case 125:
			{
				if v60 >= 0 {
					v59 = 1
				} else {
					v59 = 3
				}
				bb = 120
			}
		case 126:
			{
				if v63 < v62 {
					bb = 150
				} else {
					bb = 151
				}
			}
		case 127:
			{
				if v61 > 0 {
					bb = 129
				} else {
					bb = 130
				}
			}
		case 128:
			{
				if v59 == 1 {
					bb = 132
				} else {
					bb = 133
				}
			}
		case 129:
			{
				if v60 >= 0 {
					v59 = 1
				} else {
					v59 = 3
				}
				bb = 130
			}
		case 130:
			{
				bb = 120
			}
		case 131:
			{
				bb = 128
			}
		case 132:
			{
				if v60 < 0 {
					bb = 134
				} else {
					bb = 135
				}
			}
		case 133:
			{
				if v59 != 2 {
					bb = 137
				} else {
					bb = 138
				}
			}
		case 134:
			{
				if v61 >= 0 {
					v59 = 2
				} else {
					v59 = 0
				}
				bb = 135
			}
		case 135:
			{
				bb = 120
			}
		case 136:
			{
				bb = 133
			}
		case 137:
			{
				if (v59 == 3) && (v60 > 0) {
					bb = 139
				} else {
					bb = 140
				}
			}
		case 138:
			{
				if v61 >= 0 {
					bb = 142
				} else {
					bb = 143
				}
			}
		case 139:
			{
				if v61 >= 0 {
					v59 = 2
				} else {
					v59 = 0
				}
				bb = 140
			}
		case 140:
			{
				bb = 120
			}
		case 141:
			{
				bb = 138
			}
		case 142:
			{
				bb = 120
			}
		case 143:
			{
				bb = 125
			}
		case 144:
			{
				v64 = (int32(d.DTRead32((fp + 100))))
				bb = 145
			}
		case 145:
			{
				if v59 == v64 {
					bb = 146
				} else {
					bb = 147
				}
			}
		case 146:
			{
				v59 = (-(1))
				bb = 147
			}
		case 147:
			{
				v65 = d.DTRead32((fp + 80))
				d.DTWrite32(
					(d.DTRead32((fp + 80)) + 1544),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				d.DTWrite32((v65 + 1540), 2)
				d.DTWrite32(
					(v65 + 1548),
					(uint32((int32(d.DTRead32((fp + 44)))))))
				d.DTWrite32(
					(v65 + 1552),
					(uint32((int32(d.DTRead32((fp + 20)))))))
				d.DTWrite32((v65 + 1556), (uint32(v59)))
				bb = 148
			}
		case 148:
			{
				d.DTWrite32(
					(v65 + 1468),
					(uint32((int32(d.DTRead32((fp + 92)))))))
				v84 = (int32(d.DTRead32((v65 + 2072))))
				d.DTWrite32((v65 + 1464), 1)
				d.DTWrite32((v65 + 1472), 1)
				d.DTWrite32((v65 + 1476), 1)
				d.DTWrite32((v65 + 1500), (uint32((dt16130_bool(v84 > 0)))))
				d.DTWrite8(a2, uint8(dt16130_bool(v84 > 0)))
				return 0
			}
		case 149:
			{
				bb = 143
			}
		case 150:
			{
				if v61 >= 0 {
					v59 = 2
				} else {
					v59 = 0
				}
				bb = 120
			}
		case 151:
			{
				bb = 125
			}
		case 152:
			{
				bb = 151
			}
		case 153:
			{
				bb = 34
			}
		case 154:
			{
				if ((int32(d.DTRead32(v66))) == 1) &&
					((int32(d.DTRead32((v66 + 116)))) != 99) {
					bb = 157
				} else {
					bb = 158
				}
			}
		case 155:
			{
				if v68 < 20 {
					bb = 154
				} else {
					bb = 156
				}
			}
		case 156:
			{
				v70 = 0
				d.DTWrite32((fp + 40), (uint32(v67)))
				v71 = 9999
				d.DTWrite32((fp + 0), 0)
				if v67 > 0 {
					bb = 159
				} else {
					bb = 160
				}
			}
		case 157:
			{
				d.DTWrite32(v69, (uint32(v68)))
				v67 = (v67 + 1)
				v69 = (v69 + 4)
				bb = 158
			}
		case 158:
			{
				v66 = (v66 + 156)
				v68 = (v68 + 1)
				bb = 155
			}
		case 159:
			{
				v72 = (fp + 132)
				bb = 161
			}
		case 160:
			{
				d.DTWrite32(
					(fp + 88),
					(uint32((int32(d.DTRead32(((fp + 132) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				d.DTWrite32(
					(fp + 48),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 12)))) + (156 * (int32(d.DTRead32((fp + 88)))))) + 3724)))))))))
				d.DTWrite32(
					(fp + 52),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 12)))) + (156 * (int32(d.DTRead32((fp + 88)))))) + 3728)))))))))
				v75 = 0
				v76 = (int32(d.DTRead32((uint32(((int32(d.DTRead32((fp + 56)))) + 6440))))))
				d.DTWrite32((fp + 12), 0)
				if v76 > 0 {
					bb = 166
				} else {
					bb = 167
				}
			}
		case 161:
			{
				v73 = (((int32(d.DTRead32((fp + 12)))) + (156 * (int32(d.DTRead32(v72))))) + 3600)
				d.DTWrite32(
					(fp + 48),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 12)))) + (156 * (int32(d.DTRead32(v72))))) + 3724)))))))))
				d.DTWrite32(
					(fp + 52),
					(uint32((int32(d.DTRead32((uint32((v73 + 128)))))))))
				v74 = (dt16130_abs(((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44)))))) + dt16130_abs(((int32(d.DTRead32((fp + 52)))) - (int32(d.DTRead32((fp + 64)))))))
				if v74 < v71 {
					bb = 164
				} else {
					bb = 165
				}
			}
		case 162:
			{
				if v70 < (int32(d.DTRead32((fp + 40)))) {
					bb = 161
				} else {
					bb = 163
				}
			}
		case 163:
			{
				bb = 160
			}
		case 164:
			{
				v71 = v74
				d.DTWrite32((fp + 0), (uint32(v70)))
				bb = 165
			}
		case 165:
			{
				v70 = (v70 + 1)
				v72 = (v72 + 4)
				bb = 162
			}
		case 166:
			{
				d.DTMemcpy(
					(fp + 352),
					d.DTRead32((fp + 108)),
					(uint32((4 * v76))))
				v75 = v76
				d.DTWrite32((fp + 12), (uint32(v76)))
				bb = 167
			}
		case 167:
			{
				d.DTWrite32((fp + 4), 9999)
				d.DTWrite32((fp + 16), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 8), 0)
				if v75 > 0 {
					bb = 168
				} else {
					bb = 169
				}
			}
		case 168:
			{
				d.DTWrite32((fp + 28), (fp + 352))
				bb = 170
			}
		case 169:
			{
				v82 = d.DTRead32((fp + 80))
				v83 = (int32(d.DTRead32(((fp + 352) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4)))))
				d.DTWrite32((d.DTRead32((fp + 80)) + 1540), 2)
				d.DTWrite32((v82 + 1552), (uint32(v83)))
				d.DTWrite32((v82 + 1556), (uint32(4294967295)))
				d.DTWrite32((v82 + 1544), (uint32(DTCremI32(v83, 20))))
				d.DTWrite32((v82 + 1548), (uint32(DTCdivI32(v83, 20))))
				v65 = v82
				bb = 148
			}
		case 170:
			{
				v77 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 48)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 28))))),
					20)))))
				v78 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 28))))),
					(-(20)))
				v79 = (uint32(dt16130_abs((v78 + (int32(d.DTRead32((fp + 52))))))))
				v80 = dt16130_abs((int32((v77 - v79))))
				v81 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 28))))),
					20))) + dt16130_abs((v78 + (int32(d.DTRead32((fp + 64))))))))) + (6 * (v79 + v77)))))
				if v81 >= (int32(d.DTRead32((fp + 4)))) {
					bb = 173
				} else {
					bb = 175
				}
			}
		case 171:
			{
				if v21 {
					bb = 170
				} else {
					bb = 172
				}
			}
		case 172:
			{
				bb = 169
			}
		case 173:
			{
				if (v81 == (int32(d.DTRead32((fp + 4))))) &&
					(v80 < (int32(d.DTRead32((fp + 16))))) {
					bb = 176
				} else {
					bb = 177
				}
			}
		case 174:
			{
				v21 = (func() int32 {

					t5 := ((int32(d.DTRead32((fp + 8)))) + 1)
					d.DTWrite32((fp + 8), (uint32(t5)))
					return int32(t5)
				}() < (int32(d.DTRead32((fp + 12)))))
				d.DTWrite32(
					(fp + 28),
					(d.DTRead32((fp + 28)) + 4))
				bb = 171
			}
		case 175:
			{
				d.DTWrite32((fp + 4), (uint32(v81)))
				d.DTWrite32((fp + 16), (uint32(v80)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 8)))))))
				bb = 174
			}
		case 176:
			{
				d.DTWrite32((fp + 16), (uint32(v80)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 8)))))))
				bb = 177
			}
		case 177:
			{
				bb = 174
			}
		case 178:
			{
				return 0
			}
		default:
			panic("unreachable")
		}
	}

}

func (d *DTRuntime) DT16130_f_1001bca0(this uint32, a2 int32, a3 int32, a4 uint32, a5 uint32, a6 int32, a7 uint32, a8 uint32, a9 uint32) int32 {
	fp := d.DTEnter(64)
	r := d.DT16130_f_1001bca0_body(fp, this, a2, a3, a4, a5, a6, a7, a8, a9)
	d.DTLeave(64)
	return r
}

func (d *DTRuntime) DT16130_f_1001bca0_body(fp uint32, this uint32, a2 int32, a3 int32, a4 uint32, a5 uint32, a6 int32, a7 uint32, a8 uint32, a9 uint32) int32 {

	var v9 uint32 = 0
	var v10 int32 = 0
	var v11 uint32 = 0
	var v12 int32 = 0
	var v13 int32 = 0
	var v14 uint32 = 0
	var v15 int32 = 0
	var v16 uint32 = 0
	var v17 int32 = 0
	var v18 uint32 = 0
	var i int32 = 0
	var v20 int8 = 0
	var v21 int32 = 0
	var v22 bool = false
	var v23 int32 = 0
	var v24 int32 = 0
	var v25 uint32 = 0
	var v27 uint32 = 0
	var v28 uint32 = 0
	var v29 uint32 = 0
	d.DTWrite32((fp + 52), a5)
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v9 = d.DTRead32((fp + 52))
				v10 = (int32(d.DTRead32(d.DTRead32(this))))
				v11 = a4
				v12 =
					((int32(d.DTRead32((uint32((v10 + 20)))))) + 3200)
				v13 = 0
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32(
						(uint32(((int32(d.DTRead32((uint32((v10 + 28)))))) + 1388)))))))))
				v14 = a4
				bb = 1
			}
		case 1:
			{
				d.DTWrite8(((fp + 52) + (uint32(v13))), 0)
				d.DTWrite32(
					((fp + 20) + ((uint32((v13 + 4))) * 4)),
					0)
				t1 := v13
				switch t1 {
				case 0:
					bb = 5
				case 1:
					bb = 6
				case 2:
					bb = 7
				case 3:
					bb = 8
				default:
					bb = 9
				}
			}
		case 2:
			{
				if v13 < 4 {
					bb = 1
				} else {
					bb = 3
				}
			}
		case 3:
			{
				v18 = a7
				i = 0
				bb = 42
			}
		case 4:
			{
				if (v11 < 20) && (v14 < 20) {
					bb = 16
				} else {
					bb = 17
				}
			}
		case 5:
			{
				v11 = a4
				v14 = (v9 - 1)
				bb = 4
			}
		case 6:
			{
				v11 = (a4 + 1)
				bb = 11
			}
		case 7:
			{
				v11 = a4
				v14 = (v9 + 1)
				bb = 4
			}
		case 8:
			{
				v11 = (a4 - 1)
				bb = 11
			}
		case 9:
			{
				bb = 4
			}
		case 10:
			{
				bb = 6
			}
		case 11:
			{
				v14 = v9
				bb = 4
			}
		case 12:
			{
				bb = 7
			}
		case 13:
			{
				bb = 8
			}
		case 14:
			{
				bb = 9
			}
		case 15:
			{
				bb = 4
			}
		case 16:
			{
				v15 = (int32(d.DTRead32(((uint32(v12)) + (4 * (v11 + (20 * v14)))))))
				if v15 > 4 {
					bb = 18
				} else {
					bb = 19
				}
			}
		case 17:
			{
				d.DTWrite32(
					((fp + 20) + ((uint32(v13)) * 4)),
					0)
				v16 = (20 * v14)
				bb = 20
			}
		case 18:
			{
				d.DTWrite8(((fp + 52) + (uint32(v13))), 1)
				d.DTWrite32(
					((fp + 20) + ((uint32((v13 + 4))) * 4)),
					(uint32((v15 - 5))))
				bb = 19
			}
		case 19:
			{
				bb = 17
			}
		case 20:
			{
				if (v11 < 20) && (v16 < 400) {
					bb = 21
				} else {
					bb = 22
				}
			}
		case 21:
			{
				v17 = (int32(d.DTRead32(((uint32(v12)) + (4 * (v16 + v11))))))
				if v17 != (-(1)) {
					bb = 23
				} else {
					bb = 24
				}
			}
		case 22:
			{
				v13 = (v13 + 1)
				bb = 2
			}
		case 23:
			{
				if v17 >= 5 {
					bb = 25
				} else {
					bb = 27
				}
			}
		case 24:
			{
				t2 := v13
				switch t2 {
				case 0:
					bb = 32
				case 1:
					bb = 33
				case 2:
					bb = 34
				case 3:
					bb = 35
				default:
					bb = 36
				}
			}
		case 25:
			{
				d.DTWrite32(
					((fp + 20) + ((uint32(v13)) * 4)),
					(uint32(((int32(d.DTRead32(
						((fp + 20) + ((uint32(v13)) * 4))))) + 1))))
				bb = 26
			}
		case 26:
			{
				bb = 24
			}
		case 27:
			{
				if v17 != (int32(d.DTRead32((fp + 0)))) {
					bb = 28
				} else {
					bb = 29
				}
			}
		case 28:
			{
				bb = 22
			}
		case 29:
			{
				bb = 26
			}
		case 30:
			{
				bb = 29
			}
		case 31:
			{
				bb = 20
			}
		case 32:
			{
				v14 = (v14 - 1)
				v16 = (v16 - 20)
				bb = 31
			}
		case 33:
			{
				v11 = (v11 + 1)
				bb = 31
			}
		case 34:
			{
				v14 = (v14 + 1)
				v16 = (v16 + 20)
				bb = 31
			}
		case 35:
			{
				v11 = (v11 - 1)
				bb = 31
			}
		case 36:
			{
				bb = 20
			}
		case 37:
			{
				bb = 33
			}
		case 38:
			{
				bb = 34
			}
		case 39:
			{
				bb = 35
			}
		case 40:
			{
				bb = 36
			}
		case 41:
			{
				bb = 31
			}
		case 42:
			{
				if i < 4 {
					bb = 43
				} else {
					bb = 45
				}
			}
		case 43:
			{
				v20 = (int8(d.DTRead8(((fp + 52) + (uint32(i))))))
				d.DTWrite32(
					((fp + 4) + ((uint32(i)) * 4)),
					0)
				if (int32(v20)) == 1 {
					bb = 46
				} else {
					bb = 47
				}
			}
		case 44:
			{
				i = (i + 1)
				bb = 42
			}
		case 45:
			{
				v23 = (int32(d.DTRead32((fp + 4))))
				v24 = 0
				if (int32(d.DTRead32((fp + 4)))) <
					(int32(d.DTRead32((fp + 8)))) {
					bb = 50
				} else {
					bb = 51
				}
			}
		case 46:
			{
				v21 = (10 * (int32(d.DTRead32(((fp + 20) + ((uint32(i)) * 4))))))
				v22 = ((int32(d.DTRead32(
					((fp + 20) + ((uint32((i + 4))) * 4))))) ==
					(int32(d.DTRead32(v18))))
				d.DTWrite32(
					((fp + 4) + ((uint32(i)) * 4)),
					(uint32(v21)))
				if v22 {
					bb = 48
				} else {
					bb = 49
				}
			}
		case 47:
			{
				bb = 44
			}
		case 48:
			{
				d.DTWrite32(
					((fp + 4) + ((uint32(i)) * 4)),
					(uint32((v21 + 1))))
				bb = 49
			}
		case 49:
			{
				bb = 47
			}
		case 50:
			{
				v24 = 1
				v23 = (int32(d.DTRead32((fp + 8))))
				bb = 51
			}
		case 51:
			{
				if v23 < (int32(d.DTRead32((fp + 12)))) {
					bb = 52
				} else {
					bb = 53
				}
			}
		case 52:
			{
				v24 = 2
				v23 = (int32(d.DTRead32((fp + 12))))
				bb = 53
			}
		case 53:
			{
				if v23 < (int32(d.DTRead32((fp + 16)))) {
					bb = 54
				} else {
					bb = 55
				}
			}
		case 54:
			{
				v24 = 3
				bb = 55
			}
		case 55:
			{
				d.DTWrite32(
					v18,
					(uint32((int32(d.DTRead32(
						((fp + 20) + ((uint32((v24 + 4))) * 4))))))))
				t3 := v24
				switch t3 {
				case 0:
					bb = 57
				case 1:
					bb = 58
				case 2:
					bb = 59
				case 3:
					bb = 60
				default:
					bb = 61
				}
			}
		case 56:
			{
				return 0
			}
		case 57:
			{
				v25 = a9
				d.DTWrite32(a8, a4)
				d.DTWrite32(v25, (uint32((int32((v9 - 1))))))
				return 0
			}
		case 58:
			{
				v27 = (a4 + 1)
				bb = 63
			}
		case 59:
			{
				v28 = a9
				d.DTWrite32(a8, a4)
				d.DTWrite32(v28, (uint32((int32((v9 + 1))))))
				return 0
			}
		case 60:
			{
				v27 = (a4 - 1)
				bb = 63
			}
		case 61:
			{
				return 0
			}
		case 62:
			{
				bb = 58
			}
		case 63:
			{
				v29 = a9
				d.DTWrite32(a8, v27)
				d.DTWrite32(v29, v9)
				return 0
			}
		case 64:
			{
				bb = 59
			}
		case 65:
			{
				bb = 60
			}
		case 66:
			{
				bb = 61
			}
		case 67:
			{
				bb = 56
			}
		default:
			panic("unreachable")
		}
	}

}

func (d *DTRuntime) DT16130_f_1001beb0(this uint32, a2 uint32) int32 {
	fp := d.DTEnter(64)
	r := d.DT16130_f_1001beb0_body(fp, this, a2)
	d.DTLeave(64)
	return r
}

func (d *DTRuntime) DT16130_f_1001beb0_body(fp uint32, this uint32, a2 uint32) int32 {

	var v3 uint32 = 0
	var v4 uint32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	var v7 int32 = 0
	var v8 int32 = 0
	var v9 int32 = 0
	var v10 int32 = 0
	var v11 int32 = 0
	var v12 int32 = 0
	var v13 uint32 = 0
	var v14 int32 = 0
	var v15 int32 = 0
	var v16 int32 = 0
	var v17 int32 = 0
	var v18 int32 = 0
	var v19 uint32 = 0
	var v20 int32 = 0
	var v21 int32 = 0
	var v22 int32 = 0
	var v23 uint32 = 0
	var v24 uint32 = 0
	var v25 int32 = 0
	var v26 int32 = 0
	var v27 int32 = 0
	var v28 int32 = 0
	var v29 int32 = 0
	var v30 int32 = 0
	var v31 int32 = 0
	var v32 int32 = 0
	var v33 int32 = 0
	var v34 int32 = 0
	var v35 int32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				d.DTWrite32((fp + 40), this)
				v3 = (uint32((int32(d.DTRead32(d.DTRead32(this))))))
				v4 = (uint32((int32(d.DTRead32((v3 + 28))))))
				v5 = (int32(d.DTRead32((v3 + 20))))
				d.DTWrite32(
					(fp + 28),
					(uint32((int32(d.DTRead32((v4 + 1388)))))))
				v6 = (uint32(((int32(d.DTRead32((v3 + 12)))) + (716 * (int32(d.DTRead32((fp + 28))))))))
				v7 = (int32(d.DTRead32((v6 + 384))))
				v8 = (int32(d.DTRead32((v6 + 380))))
				d.DTWrite32((fp + 20), (uint32(v8)))
				d.DTWrite32((fp + 24), (uint32(v7)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((v6 + 388)))))))
				v9 = (v8 + (20 * v7))
				d.DTWrite32((fp + 48), (uint32(v9)))
				if v8 >= 10 {
					bb = 1
				} else {
					bb = 3
				}
			}
		case 1:
			{
				v11 = ((dt16130_bool(v7 >= 10)) + 1)
				bb = 2
			}
		case 2:
			{
				v12 = 0
				v13 = (0x1007F4DC + (uint32((96 * v11))))
				bb = 4
			}
		case 3:
			{
				v10 = ((dt16130_bool(v7 >= 10)) - 1)
				v10 = (int32((int32((((uint32(v10)) & 0xFFFFFF00) |
					((uint32((uint8((uint8((v10 & 253))))))) << 0))))))
				v11 = (v10 + 3)
				bb = 2
			}
		case 4:
			{
				v14 = (int32(d.DTRead32(v13)))
				if (int32(d.DTRead32(
					(uint32(((v5 + (4 * (int32(d.DTRead32(v13))))) + 3200)))))) ==
					(-(1)) {
					bb = 7
				} else {
					bb = 8
				}
			}
		case 5:
			{
				if v12 < 24 {
					bb = 4
				} else {
					bb = 6
				}
			}
		case 6:
			{
				if v12 == 24 {
					bb = 10
				} else {
					bb = 11
				}
			}
		case 7:
			{
				bb = 6
			}
		case 8:
			{
				v12 = (v12 + 1)
				v13 = (v13 + 4)
				bb = 5
			}
		case 9:
			{
				bb = 8
			}
		case 10:
			{
				v14 = v9
				bb = 11
			}
		case 11:
			{
				d.DTWrite32((fp + 52), (uint32(v14)))
				d.DTWrite32((fp + 8), (uint32(DTCremI32(v14, 20))))
				d.DTWrite32((fp + 12), (uint32(DTCdivI32(v14, 20))))
				d.DTInvoke(0x10006940, DTContext{This: uint32(this), A2: int32((fp + 32)), A3: int32(0), A4: int32(0), A5: int32(6), A6: 1})
				v15 = (int32(d.DTRead32(d.DTRead32((fp + 32)))))
				v16 = (int32(d.DTRead32((d.DTRead32((fp + 32)) + 4))))
				v17 = (int32(d.DTRead32((d.DTRead32((fp + 32)) + 8))))
				v18 = (int32(d.DTRead32((d.DTRead32((fp + 32)) + 12))))
				v19 = (d.DTRead32((fp + 32)) + 16)
				d.DTWrite32((uint32((v5 + 7400))), 0)
				d.DTWrite32((fp + 4), v19)
				v20 = (v16 + (int32(d.DTRead32((fp + 12)))))
				d.DTWrite32(
					(fp + 36),
					(uint32(((int32(d.DTRead32((fp + 8)))) + v15))))
				v21 = (((int32(d.DTRead32((fp + 8)))) + v15) + v17)
				v22 = (v20 + v18)
				d.DTWrite32((fp + 44), (uint32(v21)))
				if v20 < (v20 + v18) {
					bb = 12
				} else {
					bb = 13
				}
			}
		case 12:
			{
				v23 = (uint32((20 * v20)))
				d.DTWrite32((fp + 16), (uint32((v22 - v20))))
				bb = 14
			}
		case 13:
			{
				v26 = ((int32(d.DTRead32((fp + 12)))) - (int32(d.DTRead32((fp + 24)))))
				v27 = ((int32(d.DTRead32((fp + 8)))) - (int32(d.DTRead32((fp + 20)))))
				v28 = (int32(d.DTRead32((fp + 0))))
				v29 = dt16130_abs(((int32(d.DTRead32((fp + 12)))) - (int32(d.DTRead32((fp + 24))))))
				v30 = dt16130_abs(((int32(d.DTRead32((fp + 8)))) - (int32(d.DTRead32((fp + 20))))))
				if v30 != v29 {
					bb = 28
				} else {
					bb = 29
				}
			}
		case 14:
			{
				v24 = (uint32((int32(d.DTRead32((fp + 36))))))
				if (int32(d.DTRead32((fp + 36)))) < v21 {
					bb = 17
				} else {
					bb = 18
				}
			}
		case 15:
			{
				if (int32(d.DTRead32((fp + 16)))) != 0 {
					bb = 14
				} else {
					bb = 16
				}
			}
		case 16:
			{
				bb = 13
			}
		case 17:
			{
				bb = 19
			}
		case 18:
			{
				v23 = (v23 + 20)
				d.DTWrite32(
					(fp + 16),
					(uint32(((int32(d.DTRead32((fp + 16)))) - 1))))
				bb = 15
			}
		case 19:
			{
				if (int32(d.DTRead32(d.DTRead32((fp + 4))))) != 0 {
					bb = 22
				} else {
					bb = 23
				}
			}
		case 20:
			{
				if (int32(v24)) < (int32(d.DTRead32((fp + 44)))) {
					bb = 19
				} else {
					bb = 21
				}
			}
		case 21:
			{
				bb = 18
			}
		case 22:
			{
				if (v23 < 400) && (v24 < 20) {
					bb = 24
				} else {
					bb = 25
				}
			}
		case 23:
			{
				v24 = (v24 + 1)
				d.DTWrite32(
					(fp + 4),
					(d.DTRead32((fp + 4)) + 4))
				v21 = (int32(d.DTRead32((fp + 44))))
				bb = 20
			}
		case 24:
			{
				{
					a0 := (uint32(((v5 + (4 * func() int32 {

						t1 := (int32(d.DTRead32((uint32((v5 + 7400))))))
						d.DTWrite32(
							(uint32((v5 + 7400))),
							(uint32((t1 + 1))))
						return int32(t1)
					}())) + 6800)))
					a1 := (uint32((int32(((v24 + v23) + 400)))))
					d.DTWrite32(a0, a1)
				}
				v25 = (int32(d.DTRead32(
					(((uint32(v5)) + (4 * (v24 + v23))) + 3200))))
				if v25 > 4 {
					bb = 26
				} else {
					bb = 27
				}
			}
		case 25:
			{
				bb = 23
			}
		case 26:
			{
				d.DTInvoke(0x10009c80, DTContext{This: uint32(d.DTRead32((fp + 40))), A2: int32((int32(d.DTRead32((fp + 28))))), A3: int32((v25 - 5)), A4: int32(59)})
				bb = 27
			}
		case 27:
			{
				bb = 25
			}
		case 28:
			{
				if v30 >= v29 {
					bb = 30
				} else {
					bb = 32
				}
			}
		case 29:
			{
				v32 = (int32(d.DTRead32((fp + 0))))
				if (int32(d.DTRead32((fp + 0)))) != 0 {
					bb = 35
				} else {
					bb = 37
				}
			}
		case 30:
			{
				if v27 >= 0 {
					v28 = 1
				} else {
					v28 = 3
				}
				bb = 31
			}
		case 31:
			{
				v32 = (int32(d.DTRead32((fp + 0))))
				bb = 33
			}
		case 32:
			{
				v31 = ((dt16130_bool(v26 >= 0)) - 1)
				v31 = (int32((int32((((uint32(v31)) & 0xFFFFFF00) |
					((uint32((uint8((uint8((v31 & 254))))))) << 0))))))
				v28 = (v31 + 2)
				bb = 31
			}
		case 33:
			{
				if v28 != v32 {
					bb = 53
				} else {
					bb = 54
				}
			}
		case 34:
			{
				bb = 29
			}
		case 35:
			{
				t2 := (int32(d.DTRead32((fp + 0))))
				switch t2 {
				case 1:
					bb = 39
				case 2:
					bb = 40
				case 3:
					bb = 41
				default:
					bb = 42
				}
			}
		case 36:
			{
				d.DTWrite32(
					(v4 + 1544),
					(uint32((int32(d.DTRead32((fp + 20)))))))
				d.DTWrite32(
					(v4 + 1552),
					(uint32((int32(d.DTRead32((fp + 48)))))))
				v33 = (int32(d.DTRead32((v4 + 2072))))
				d.DTWrite32(
					(v4 + 1548),
					(uint32((int32(d.DTRead32((fp + 24)))))))
				d.DTWrite32((v4 + 1556), (uint32(v28)))
				d.DTWrite32((v4 + 1540), 1)
				d.DTWrite32((v4 + 1464), 1)
				d.DTWrite32(
					(v4 + 1468),
					(uint32((int32(d.DTRead32((fp + 28)))))))
				d.DTWrite32((v4 + 1472), 1)
				d.DTWrite32((v4 + 1476), 4)
				d.DTWrite32((v4 + 1500), (uint32((dt16130_bool(v33 > 0)))))
				v35 = (int32(d.DTRead32((fp + 52))))
				d.DTWrite32(
					(v4 + 2324),
					(uint32((int32(d.DTRead32((fp + 8)))))))
				d.DTWrite32(
					(v4 + 2328),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				d.DTWrite32((v4 + 2332), (uint32(v35)))
				d.DTWrite8(a2, 1)
				return 0
			}
		case 37:
			{
				if v26 <= 0 {
					bb = 60
				} else {
					bb = 61
				}
			}
		case 38:
			{
				bb = 36
			}
		case 39:
			{
				if v27 >= 0 {
					bb = 43
				} else {
					bb = 44
				}
			}
		case 40:
			{
				if v26 >= 0 {
					bb = 47
				} else {
					bb = 48
				}
			}
		case 41:
			{
				if v27 <= 0 {
					bb = 51
				} else {
					bb = 52
				}
			}
		case 42:
			{
				bb = 56
			}
		case 43:
			{
				bb = 33
			}
		case 44:
			{
				v34 = ((dt16130_bool(v26 >= 0)) - 1)
				v34 = (int32((int32((((uint32(v34)) & 0xFFFFFF00) |
					((uint32((uint8((uint8((v34 & 254))))))) << 0))))))
				v28 = (v34 + 2)
				bb = 38
			}
		case 45:
			{
				bb = 44
			}
		case 46:
			{
				bb = 40
			}
		case 47:
			{
				bb = 33
			}
		case 48:
			{
				if v27 >= 0 {
					v28 = 1
				} else {
					v28 = 3
				}
				bb = 38
			}
		case 49:
			{
				bb = 48
			}
		case 50:
			{
				bb = 41
			}
		case 51:
			{
				bb = 33
			}
		case 52:
			{
				if v26 >= 0 {
					v28 = 2
				} else {
					v28 = 0
				}
				bb = 38
			}
		case 53:
			{
				bb = 38
			}
		case 54:
			{
				bb = 56
			}
		case 55:
			{
				bb = 54
			}
		case 56:
			{
				v28 = (-(1))
				bb = 38
			}
		case 57:
			{
				bb = 52
			}
		case 58:
			{
				bb = 42
			}
		case 59:
			{
				bb = 38
			}
		case 60:
			{
				bb = 33
			}
		case 61:
			{
				if v27 >= 0 {
					v28 = 1
				} else {
					v28 = 3
				}
				bb = 36
			}
		case 62:
			{
				bb = 61
			}
		case 63:
			{
				return 0
			}
		default:
			panic("unreachable")
		}
	}

}

func (d *DTRuntime) DT16130_f_1001c200(this uint32, a2 uint32) int32 {
	fp := d.DTEnter(1936)
	r := d.DT16130_f_1001c200_body(fp, this, a2)
	d.DTLeave(1936)
	return r
}

func (d *DTRuntime) DT16130_f_1001c200_body(fp uint32, this uint32, a2 uint32) int32 {

	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	var v7 uint32 = 0
	var v8 int32 = 0
	var v9 int32 = 0
	var v10 int32 = 0
	var v11 uint32 = 0
	var v12 uint32 = 0
	var v13 int32 = 0
	var v14 int32 = 0
	var v15 int32 = 0
	var v16 int32 = 0
	var v17 uint32 = 0
	var v18 int64 = 0
	var v19 int32 = 0
	var v20 uint32 = 0
	var v21 int32 = 0
	var v22 int32 = 0
	var v23 int32 = 0
	var v24 int32 = 0
	var v25 int32 = 0
	var v26 uint32 = 0
	var v27 uint32 = 0
	var v28 uint32 = 0
	var v29 int32 = 0
	var v30 int32 = 0
	var v31 uint32 = 0
	var v32 uint32 = 0
	var v33 int32 = 0
	var v34 int32 = 0
	var v35 bool = false
	var v36 int32 = 0
	var v37 uint32 = 0
	var v38 int32 = 0
	var v39 int32 = 0
	var v40 int32 = 0
	var v41 uint32 = 0
	var v42 uint32 = 0
	var v43 int32 = 0
	var v44 int32 = 0
	var v45 int32 = 0
	var v46 uint32 = 0
	var v47 uint32 = 0
	var v48 uint32 = 0
	var v49 int32 = 0
	var v50 bool = false
	var v51 int32 = 0
	var v52 int32 = 0
	var v53 int32 = 0
	var v54 int32 = 0
	var v55 int32 = 0
	var v56 int32 = 0
	var v57 uint32 = 0
	var v58 uint32 = 0
	var v59 int32 = 0
	var v60 int32 = 0
	var v61 uint32 = 0
	var v62 int32 = 0
	var v63 int32 = 0
	var v64 uint32 = 0
	var v65 int64 = 0
	var v66 int32 = 0
	var v67 int32 = 0
	var v68 int32 = 0
	var v69 int32 = 0
	var v70 uint32 = 0
	var v71 int32 = 0
	var v72 uint32 = 0
	var v73 int32 = 0
	var v74 int32 = 0
	var v75 int32 = 0
	var v76 int32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v3 = (uint32((int32(d.DTRead32(d.DTRead32(this))))))
				v4 = (int32(d.DTRead32((v3 + 20))))
				d.DTWrite32(
					(fp + 72),
					(uint32((int32(d.DTRead32((v3 + 28)))))))
				v5 = (int32(d.DTRead32((d.DTRead32((fp + 72)) + 1388))))
				d.DTWrite32((fp + 92), (uint32((v4 + 4840))))
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32((v3 + 12)))))))
				d.DTWrite32((fp + 52), (uint32(v4)))
				d.DTWrite32((fp + 84), (uint32(v5)))
				v6 = (uint32(((int32(d.DTRead32((fp + 40)))) + (716 * v5))))
				d.DTWrite32(
					(fp + 44),
					(uint32((int32(d.DTRead32((v6 + 380)))))))
				d.DTWrite32(
					(fp + 60),
					(uint32((int32(d.DTRead32((v6 + 384)))))))
				d.DTWrite32(
					(fp + 88),
					(uint32((int32(d.DTRead32((v6 + 388)))))))
				d.DTInvoke(0x100064e0, DTContext{This: uint32(this), A2: int32((fp + 216)), A3: int32((int32((fp + 104)))), A4: int32((int32(d.DTRead32((d.DTRead32((fp + 72)) + 1384))))), A5: int32(v5), A6: 0})
				d.DTInvoke(0x10006940, DTContext{This: uint32(this), A2: int32((fp + 100)), A3: int32(0), A4: int32(0), A5: int32(3), A6: 1})
				d.DTWrite32(
					(fp + 56),
					(uint32((int32(d.DTRead32(d.DTRead32((fp + 100))))))))
				d.DTWrite32(
					(fp + 24),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 4)))))))
				d.DTWrite32(
					(fp + 68),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 8)))))))
				d.DTWrite32(
					(fp + 76),
					(d.DTRead32((fp + 100)) + 16))
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 12), 0)
				d.DTWrite32(
					(fp + 80),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 12)))))))
				d.DTWrite32(
					(fp + 16),
					(uint32(((int32(d.DTRead32((fp + 40)))) + 3600))))
				d.DTWrite32((fp + 32), (fp + 236))
				d.DTWrite32((fp + 0), (fp + 116))
				v7 = (uint32(((int32(d.DTRead32((fp + 40)))) + 3600)))
				bb = 1
			}
		case 1:
			{
				if ((int32(d.DTRead32(v7))) == 1) &&
					((int32(d.DTRead32((v7 + 116)))) != 99) {
					bb = 4
				} else {
					bb = 5
				}
			}
		case 2:
			{
				if (int32(d.DTRead32((fp + 12)))) < 20 {
					bb = 1
				} else {
					bb = 3
				}
			}
		case 3:
			{
				if (int32(d.DTRead32((fp + 4)))) > 0 {
					bb = 30
				} else {
					bb = 31
				}
			}
		case 4:
			{
				v8 = ((int32(d.DTRead32((fp + 56)))) + (int32(d.DTRead32((v7 + 124)))))
				v9 = ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((v7 + 128)))))
				d.DTWrite8((fp + 39), 0)
				v10 = (v8 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite8((fp + 31), 0)
				d.DTWrite32(
					(fp + 20),
					(uint32((v9 + (int32(d.DTRead32((fp + 80))))))))
				d.DTWrite32((fp + 8), d.DTRead32((fp + 76)))
				d.DTWrite32((fp + 48), (uint32(v9)))
				if v9 < (v9 + (int32(d.DTRead32((fp + 80))))) {
					bb = 6
				} else {
					bb = 7
				}
			}
		case 5:
			{
				v7 = (v7 + 156)
				d.DTWrite32((fp + 16), v7)
				d.DTWrite32(
					(fp + 12),
					(uint32(((int32(d.DTRead32((fp + 12)))) + 1))))
				bb = 2
			}
		case 6:
			{
				v11 = (uint32((20 * v9)))
				bb = 8
			}
		case 7:
			{
				bb = 5
			}
		case 8:
			{
				v12 = (uint32(v8))
				if v8 < v10 {
					bb = 11
				} else {
					bb = 12
				}
			}
		case 9:
			{
				if (int32(d.DTRead32((fp + 48)))) <
					(int32(d.DTRead32((fp + 20)))) {
					bb = 8
				} else {
					bb = 10
				}
			}
		case 10:
			{
				if (int32((int8(d.DTRead8((fp + 39)))))) == 1 {
					bb = 26
				} else {
					bb = 27
				}
			}
		case 11:
			{
				bb = 13
			}
		case 12:
			{
				v11 = (v11 + 20)
				d.DTWrite32(
					(fp + 48),
					(uint32(((int32(d.DTRead32((fp + 48)))) + 1))))
				bb = 9
			}
		case 13:
			{
				if (int32(d.DTRead32(d.DTRead32((fp + 8))))) != 0 {
					bb = 16
				} else {
					bb = 17
				}
			}
		case 14:
			{
				if (int32(v12)) < (v8 + (int32(d.DTRead32((fp + 68))))) {
					bb = 13
				} else {
					bb = 15
				}
			}
		case 15:
			{
				bb = 12
			}
		case 16:
			{
				if (v11 < 400) && (v12 < 20) {
					bb = 18
				} else {
					bb = 19
				}
			}
		case 17:
			{
				v12 = (v12 + 1)
				d.DTWrite32(
					(fp + 8),
					(d.DTRead32((fp + 8)) + 4))
				v10 = (v8 + (int32(d.DTRead32((fp + 68)))))
				bb = 14
			}
		case 18:
			{
				v13 = (int32((4 * (v11 + v12))))
				if (int32(d.DTRead32((uint32((v13 + v4)))))) !=
					(-(1)) {
					bb = 20
				} else {
					bb = 21
				}
			}
		case 19:
			{
				bb = 17
			}
		case 20:
			{
				v14 = (int32(d.DTRead32((uint32(((v13 + v4) + 3200))))))
				if (v14 == (-(1))) || (v14 == v5) {
					bb = 22
				} else {
					bb = 23
				}
			}
		case 21:
			{
				bb = 19
			}
		case 22:
			{
				d.DTWrite8((fp + 39), 1)
				if (v12 == (uint32((int32(d.DTRead32((fp + 44))))))) &&
					((int32(d.DTRead32((fp + 48)))) ==
						(int32(d.DTRead32((fp + 60))))) {
					bb = 24
				} else {
					bb = 25
				}
			}
		case 23:
			{
				bb = 21
			}
		case 24:
			{
				d.DTWrite8((fp + 31), 1)
				bb = 25
			}
		case 25:
			{
				bb = 23
			}
		case 26:
			{
				d.DTWrite32(
					d.DTRead32((fp + 0)),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				d.DTWrite32(
					(fp + 4),
					(uint32(((int32(d.DTRead32((fp + 4)))) + 1))))
				d.DTWrite32(
					(fp + 0),
					(d.DTRead32((fp + 0)) + 4))
				bb = 27
			}
		case 27:
			{
				if (int32((int8(d.DTRead8((fp + 31)))))) == 1 {
					bb = 28
				} else {
					bb = 29
				}
			}
		case 28:
			{
				{
					a0 := (func() uint32 {

						t1 := d.DTRead32((fp + 32))
						d.DTWrite32((fp + 32), (t1 + 4))
						return uint32(t1)
					}())
					a1 := (uint32((int32(d.DTRead32((fp + 12))))))
					d.DTWrite32(a0, a1)
				}
				bb = 29
			}
		case 29:
			{
				v7 = d.DTRead32((fp + 16))
				bb = 7
			}
		case 30:
			{
				v15 = 0
				v16 = 9999
				d.DTWrite32((fp + 0), 0)
				v17 = (fp + 116)
				bb = 32
			}
		case 31:
			{
				v58 = (uint32(((int32(d.DTRead32((fp + 40)))) + 3600)))
				v59 = 0
				v60 = 0
				v61 = (fp + 116)
				bb = 151
			}
		case 32:
			{
				v18 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v17))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v19 = (int32(((((int64((uint32(((uint64(v18)) >> 32))))) ^ v18) - (int64((uint32(((uint64(v18)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v17))))) + 3728)))))) - (int32(d.DTRead32((fp + 60)))))))))))
				if v19 < v16 {
					bb = 35
				} else {
					bb = 36
				}
			}
		case 33:
			{
				if v15 < (int32(d.DTRead32((fp + 4)))) {
					bb = 32
				} else {
					bb = 34
				}
			}
		case 34:
			{
				v20 = d.DTRead32((fp + 76))
				v21 = 0
				d.DTWrite32((fp + 16), 0)
				d.DTWrite32(
					(fp + 64),
					(uint32((int32(d.DTRead32(((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				v22 = (((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32((fp + 64)))))) + 3600)
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32((fp + 64)))))) + 3724)))))))))
				v23 = ((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56)))))
				d.DTWrite32(
					(fp + 48),
					(uint32((int32(d.DTRead32((uint32((v22 + 128)))))))))
				v24 = ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56))))) + (int32(d.DTRead32((fp + 68))))))))
				v25 = (((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48))))) + (int32(d.DTRead32((fp + 80)))))
				if ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48))))) <
					v25 {
					bb = 37
				} else {
					bb = 38
				}
			}
		case 35:
			{
				v16 = v19
				d.DTWrite32((fp + 0), (uint32(v15)))
				bb = 36
			}
		case 36:
			{
				v15 = (v15 + 1)
				v17 = (v17 + 4)
				bb = 33
			}
		case 37:
			{
				v26 = (uint32((20 * v24)))
				d.DTWrite32((fp + 32), (uint32((v25 - v24))))
				bb = 39
			}
		case 38:
			{
				d.DTWrite32((fp + 8), 9999)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 12), 0)
				if v21 > 0 {
					bb = 58
				} else {
					bb = 59
				}
			}
		case 39:
			{
				if 1 != 0 {
					bb = 40
				} else {
					bb = 41
				}
			}
		case 40:
			{
				if v23 < (int32(d.DTRead32((fp + 0)))) {
					bb = 42
				} else {
					bb = 43
				}
			}
		case 41:
			{
				d.DTWrite32((fp + 16), (uint32(v21)))
				bb = 38
			}
		case 42:
			{
				v27 = ((fp + 336) + ((uint32(v21)) * 4))
				bb = 44
			}
		case 43:
			{
				v26 = (v26 + 20)
				if !(func() int32 {

					t2 := ((int32(d.DTRead32((fp + 32)))) - 1)
					d.DTWrite32((fp + 32), (uint32(t2)))
					return int32(t2)
				}() != 0) {
					bb = 55
				} else {
					bb = 56
				}
			}
		case 44:
			{
				if (int32(d.DTRead32(v20))) != 0 {
					bb = 47
				} else {
					bb = 48
				}
			}
		case 45:
			{
				if v23 < (int32(d.DTRead32((fp + 0)))) {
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
				if (v26 < 400) && ((uint32(v23)) < 20) {
					bb = 49
				} else {
					bb = 50
				}
			}
		case 48:
			{
				v20 = (v20 + 4)
				v23 = (v23 + 1)
				bb = 45
			}
		case 49:
			{
				v28 = ((uint32(v23)) + v26)
				if (int32(d.DTRead32(
					((uint32((int32(d.DTRead32((fp + 52)))))) + (4 * ((uint32(v23)) + v26)))))) !=
					(-(1)) {
					bb = 51
				} else {
					bb = 52
				}
			}
		case 50:
			{
				bb = 48
			}
		case 51:
			{
				v29 = (int32(d.DTRead32(
					(((uint32((int32(d.DTRead32((fp + 52)))))) + (4 * v28)) + 3200))))
				if (v29 == (-(1))) ||
					(v29 == (int32(d.DTRead32((fp + 84))))) {
					bb = 53
				} else {
					bb = 54
				}
			}
		case 52:
			{
				bb = 50
			}
		case 53:
			{
				d.DTWrite32(v27, v28)
				v21 = (v21 + 1)
				v27 = (v27 + 4)
				bb = 54
			}
		case 54:
			{
				bb = 52
			}
		case 55:
			{
				bb = 41
			}
		case 56:
			{
				v23 = ((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56)))))
				bb = 39
			}
		case 57:
			{
				bb = 56
			}
		case 58:
			{
				d.DTWrite32((fp + 20), (fp + 336))
				bb = 60
			}
		case 59:
			{
				v36 = (int32(d.DTRead32((fp + 52))))
				v37 = d.DTRead32((fp + 76))
				d.DTWrite32(
					(fp + 20),
					(uint32((int32(d.DTRead32(((fp + 336) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				d.DTWrite32(
					(fp + 44),
					(uint32(DTCdivI32((int32(d.DTRead32((fp + 20)))), 20))))
				v38 = ((int32(d.DTRead32((fp + 24)))) + DTCdivI32((int32(d.DTRead32((fp + 20)))), 20))
				v39 = (DTCremI32((int32(d.DTRead32((fp + 20)))), 20) + (int32(d.DTRead32((fp + 56)))))
				d.DTWrite32(
					(fp + 16),
					(uint32(DTCremI32((int32(d.DTRead32((fp + 20)))), 20))))
				d.DTWrite32((fp + 56), (uint32(v39)))
				v40 = (v39 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((v39 + (int32(d.DTRead32((fp + 68))))))))
				if v38 < (v38 + (int32(d.DTRead32((fp + 80))))) {
					bb = 68
				} else {
					bb = 69
				}
			}
		case 60:
			{
				v30 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					(-(20)))
				v31 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 40)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					20)))))
				v32 = (uint32(dt16130_abs((v30 + (int32(d.DTRead32((fp + 48))))))))
				v33 = dt16130_abs((int32((v31 - v32))))
				v34 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					20))) + dt16130_abs(((int32(d.DTRead32((fp + 60)))) + v30))))) + (6 * (v32 + v31)))))
				if v34 >= (int32(d.DTRead32((fp + 8)))) {
					bb = 63
				} else {
					bb = 65
				}
			}
		case 61:
			{
				if v35 {
					bb = 60
				} else {
					bb = 62
				}
			}
		case 62:
			{
				bb = 59
			}
		case 63:
			{
				if (v34 == (int32(d.DTRead32((fp + 8))))) &&
					(v33 < (int32(d.DTRead32((fp + 4))))) {
					bb = 66
				} else {
					bb = 67
				}
			}
		case 64:
			{
				v35 = (func() int32 {

					t3 := ((int32(d.DTRead32((fp + 12)))) + 1)
					d.DTWrite32((fp + 12), (uint32(t3)))
					return int32(t3)
				}() < (int32(d.DTRead32((fp + 16)))))
				d.DTWrite32(
					(fp + 20),
					(d.DTRead32((fp + 20)) + 4))
				bb = 61
			}
		case 65:
			{
				d.DTWrite32((fp + 8), (uint32(v34)))
				d.DTWrite32((fp + 4), (uint32(v33)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 64
			}
		case 66:
			{
				d.DTWrite32((fp + 4), (uint32(v33)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 67
			}
		case 67:
			{
				bb = 64
			}
		case 68:
			{
				v41 = (uint32((20 * v38)))
				d.DTWrite32(
					(fp + 32),
					(uint32((int32(d.DTRead32((fp + 80)))))))
				bb = 70
			}
		case 69:
			{
				d.DTWrite32((uint32((v36 + 7400))), 0)
				v44 = ((int32(d.DTRead32((fp + 24)))) & 15)
				d.DTWrite32((fp + 24), (uint32(v44)))
				d.DTWrite32((fp + 64), (uint32((16 * v44))))
				d.DTWrite32((fp + 8), d.DTRead32((fp + 76)))
				v45 = (v39 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((v39 + (int32(d.DTRead32((fp + 68))))))))
				if v38 < (v38 + (int32(d.DTRead32((fp + 80))))) {
					bb = 86
				} else {
					bb = 87
				}
			}
		case 70:
			{
				v42 = (uint32(v39))
				if v39 < v40 {
					bb = 73
				} else {
					bb = 74
				}
			}
		case 71:
			{
				if (int32(d.DTRead32((fp + 32)))) != 0 {
					bb = 70
				} else {
					bb = 72
				}
			}
		case 72:
			{
				bb = 69
			}
		case 73:
			{
				bb = 75
			}
		case 74:
			{
				v41 = (v41 + 20)
				d.DTWrite32(
					(fp + 32),
					(uint32(((int32(d.DTRead32((fp + 32)))) - 1))))
				bb = 71
			}
		case 75:
			{
				if (int32(d.DTRead32(v37))) != 0 {
					bb = 78
				} else {
					bb = 79
				}
			}
		case 76:
			{
				if (int32(v42)) < (int32(d.DTRead32((fp + 0)))) {
					bb = 75
				} else {
					bb = 77
				}
			}
		case 77:
			{
				v39 = (int32(d.DTRead32((fp + 56))))
				bb = 74
			}
		case 78:
			{
				if (v41 < 400) && (v42 < 20) {
					bb = 80
				} else {
					bb = 81
				}
			}
		case 79:
			{
				v40 = (int32(d.DTRead32((fp + 0))))
				v37 = (v37 + 4)
				v42 = (v42 + 1)
				bb = 76
			}
		case 80:
			{
				v43 = (int32(d.DTRead32(
					(((uint32(v36)) + (4 * (v41 + v42))) + 3200))))
				if v43 != (-(1)) {
					bb = 82
				} else {
					bb = 83
				}
			}
		case 81:
			{
				bb = 79
			}
		case 82:
			{
				if (v43 - 5) == (int32(d.DTRead32((fp + 64)))) {
					bb = 84
				} else {
					bb = 85
				}
			}
		case 83:
			{
				bb = 81
			}
		case 84:
			{
				d.DTWrite32((fp + 24), (uint32((int32(d.DTRead32(v37))))))
				bb = 85
			}
		case 85:
			{
				v36 = (int32(d.DTRead32((fp + 52))))
				bb = 83
			}
		case 86:
			{
				v46 = (uint32((20 * v38)))
				d.DTWrite32(
					(fp + 32),
					(uint32((int32(d.DTRead32((fp + 80)))))))
				bb = 88
			}
		case 87:
			{
				if v44 != 15 {
					bb = 104
				} else {
					bb = 105
				}
			}
		case 88:
			{
				v47 = (uint32(v39))
				if v39 < v45 {
					bb = 91
				} else {
					bb = 92
				}
			}
		case 89:
			{
				if (int32(d.DTRead32((fp + 32)))) != 0 {
					bb = 88
				} else {
					bb = 90
				}
			}
		case 90:
			{
				v44 = (int32(d.DTRead32((fp + 24))))
				bb = 87
			}
		case 91:
			{
				bb = 93
			}
		case 92:
			{
				v46 = (v46 + 20)
				d.DTWrite32(
					(fp + 32),
					(uint32(((int32(d.DTRead32((fp + 32)))) - 1))))
				bb = 89
			}
		case 93:
			{
				if ((((int32(d.DTRead32((fp + 64)))) &
					(int32(d.DTRead32(d.DTRead32((fp + 8)))))) !=
					0) &&
					(v46 < 400)) &&
					(v47 < 20) {
					bb = 96
				} else {
					bb = 97
				}
			}
		case 94:
			{
				if (int32(v47)) < (int32(d.DTRead32((fp + 0)))) {
					bb = 93
				} else {
					bb = 95
				}
			}
		case 95:
			{
				v39 = (int32(d.DTRead32((fp + 56))))
				bb = 92
			}
		case 96:
			{
				v48 = (v46 + v47)
				if (v46 + v47) !=
					(uint32((int32(d.DTRead32((fp + 20)))))) {
					bb = 98
				} else {
					bb = 99
				}
			}
		case 97:
			{
				v45 = (int32(d.DTRead32((fp + 0))))
				v47 = (v47 + 1)
				d.DTWrite32(
					(fp + 8),
					(d.DTRead32((fp + 8)) + 4))
				bb = 94
			}
		case 98:
			{
				v49 = (int32(d.DTRead32(
					(((uint32(v36)) + (4 * v48)) + 3200))))
				v50 = (0 != 0)
				d.DTWrite32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((uint32((v36 + 7400)))))))) + 6800))),
					(uint32((int32((v48 + 400))))))
				if v49 != (-(1)) {
					bb = 100
				} else {
					bb = 101
				}
			}
		case 99:
			{
				bb = 97
			}
		case 100:
			{
				v50 = (v49 >= 5)
				bb = 101
			}
		case 101:
			{
				d.DTWrite32(
					(uint32((v36 + 7400))),
					(uint32(((int32(d.DTRead32((uint32((v36 + 7400)))))) + 1))))
				if v50 {
					bb = 102
				} else {
					bb = 103
				}
			}
		case 102:
			{
				d.DTInvoke(0x10009c80, DTContext{This: uint32(this), A2: int32((int32(d.DTRead32((fp + 84))))), A3: int32((v49 - 5)), A4: int32(60)})
				bb = 103
			}
		case 103:
			{
				bb = 99
			}
		case 104:
			{
				t4 := v44
				switch t4 {
				case 1:
					bb = 107
				case 2:
					bb = 108
				case 4:
					bb = 109
				case 8:
					bb = 110
				default:
					bb = 111
				}
			}
		case 105:
			{
				v51 = (int32(d.DTRead32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((fp + 20)))))) + 1600))))))
				if v51 == (-(1)) {
					bb = 119
				} else {
					bb = 120
				}
			}
		case 106:
			{
				bb = 117
			}
		case 107:
			{
				v51 = 0
				bb = 106
			}
		case 108:
			{
				v51 = 1
				bb = 106
			}
		case 109:
			{
				v51 = 2
				bb = 106
			}
		case 110:
			{
				v51 = 3
				bb = 106
			}
		case 111:
			{
				v51 = (int32(d.DTRead32((fp + 92))))
				bb = 106
			}
		case 112:
			{
				bb = 108
			}
		case 113:
			{
				bb = 109
			}
		case 114:
			{
				bb = 110
			}
		case 115:
			{
				bb = 111
			}
		case 116:
			{
				bb = 106
			}
		case 117:
			{
				v56 = (int32(d.DTRead32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((fp + 20)))))) + 1600))))))
				if v56 == (-(1)) {
					bb = 141
				} else {
					bb = 142
				}
			}
		case 118:
			{
				bb = 105
			}
		case 119:
			{
				v51 = (int32(d.DTRead32((fp + 88))))
				bb = 120
			}
		case 120:
			{
				v52 = ((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44)))))
				v53 = ((int32(d.DTRead32((fp + 40)))) - (int32(d.DTRead32((fp + 16)))))
				v54 = dt16130_abs(((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44))))))
				v55 = dt16130_abs(((int32(d.DTRead32((fp + 40)))) - (int32(d.DTRead32((fp + 16))))))
				if v55 == v54 {
					bb = 121
				} else {
					bb = 123
				}
			}
		case 121:
			{
				if !(v51 != 0) {
					bb = 124
				} else {
					bb = 125
				}
			}
		case 122:
			{
				if v53 >= 0 {
					v51 = 1
				} else {
					v51 = 3
				}
				bb = 117
			}
		case 123:
			{
				if v55 < v54 {
					bb = 147
				} else {
					bb = 148
				}
			}
		case 124:
			{
				if v52 > 0 {
					bb = 126
				} else {
					bb = 127
				}
			}
		case 125:
			{
				if v51 == 1 {
					bb = 129
				} else {
					bb = 130
				}
			}
		case 126:
			{
				if v53 >= 0 {
					v51 = 1
				} else {
					v51 = 3
				}
				bb = 127
			}
		case 127:
			{
				bb = 117
			}
		case 128:
			{
				bb = 125
			}
		case 129:
			{
				if v53 < 0 {
					bb = 131
				} else {
					bb = 132
				}
			}
		case 130:
			{
				if v51 != 2 {
					bb = 134
				} else {
					bb = 135
				}
			}
		case 131:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 132
			}
		case 132:
			{
				bb = 117
			}
		case 133:
			{
				bb = 130
			}
		case 134:
			{
				if (v51 == 3) && (v53 > 0) {
					bb = 136
				} else {
					bb = 137
				}
			}
		case 135:
			{
				if v52 >= 0 {
					bb = 139
				} else {
					bb = 140
				}
			}
		case 136:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 137
			}
		case 137:
			{
				bb = 117
			}
		case 138:
			{
				bb = 135
			}
		case 139:
			{
				bb = 117
			}
		case 140:
			{
				bb = 122
			}
		case 141:
			{
				v56 = (int32(d.DTRead32((fp + 88))))
				bb = 142
			}
		case 142:
			{
				if v51 == v56 {
					bb = 143
				} else {
					bb = 144
				}
			}
		case 143:
			{
				v51 = (-(1))
				bb = 144
			}
		case 144:
			{
				v57 = d.DTRead32((fp + 72))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1544),
					(uint32((int32(d.DTRead32((fp + 16)))))))
				d.DTWrite32((d.DTRead32((fp + 72)) + 1540), 2)
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1548),
					(uint32((int32(d.DTRead32((fp + 44)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1552),
					(uint32((int32(d.DTRead32((fp + 20)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1556),
					(uint32(v51)))
				bb = 145
			}
		case 145:
			{
				d.DTWrite32(
					(v57 + 1468),
					(uint32((int32(d.DTRead32((fp + 84)))))))
				v76 = (int32(d.DTRead32((v57 + 2072))))
				d.DTWrite32((v57 + 1464), 1)
				d.DTWrite32((v57 + 1472), 1)
				d.DTWrite32((v57 + 1476), 8)
				d.DTWrite32((v57 + 1500), (uint32((dt16130_bool(v76 > 0)))))
				d.DTWrite8(a2, uint8(dt16130_bool(v76 > 0)))
				return 0
			}
		case 146:
			{
				bb = 140
			}
		case 147:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 117
			}
		case 148:
			{
				bb = 122
			}
		case 149:
			{
				bb = 148
			}
		case 150:
			{
				bb = 31
			}
		case 151:
			{
				if ((int32(d.DTRead32(v58))) == 1) &&
					((int32(d.DTRead32((v58 + 116)))) != 99) {
					bb = 154
				} else {
					bb = 155
				}
			}
		case 152:
			{
				if v60 < 20 {
					bb = 151
				} else {
					bb = 153
				}
			}
		case 153:
			{
				d.DTWrite32((fp + 4), (uint32(v59)))
				v62 = 0
				v63 = 9999
				d.DTWrite32((fp + 0), 0)
				if (int32(d.DTRead32((fp + 4)))) > 0 {
					bb = 156
				} else {
					bb = 157
				}
			}
		case 154:
			{
				d.DTWrite32(v61, (uint32(v60)))
				v59 = (v59 + 1)
				v61 = (v61 + 4)
				bb = 155
			}
		case 155:
			{
				v58 = (v58 + 156)
				v60 = (v60 + 1)
				bb = 152
			}
		case 156:
			{
				v64 = (fp + 116)
				bb = 158
			}
		case 157:
			{
				v67 = (int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))) + 3728))))))
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(
							((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))) + 3724)))))))))
				v68 = 0
				v69 = (int32(d.DTRead32((uint32(((int32(d.DTRead32((fp + 52)))) + 6440))))))
				d.DTWrite32((fp + 16), 0)
				if v69 > 0 {
					bb = 163
				} else {
					bb = 164
				}
			}
		case 158:
			{
				v65 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v64))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v66 = (int32(((((int64((uint32(((uint64(v65)) >> 32))))) ^ v65) - (int64((uint32(((uint64(v65)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v64))))) + 3728)))))) - (int32(d.DTRead32((fp + 60)))))))))))
				if v66 < v63 {
					bb = 161
				} else {
					bb = 162
				}
			}
		case 159:
			{
				if v62 < (int32(d.DTRead32((fp + 4)))) {
					bb = 158
				} else {
					bb = 160
				}
			}
		case 160:
			{
				bb = 157
			}
		case 161:
			{
				v63 = v66
				d.DTWrite32((fp + 0), (uint32(v62)))
				bb = 162
			}
		case 162:
			{
				v62 = (v62 + 1)
				v64 = (v64 + 4)
				bb = 159
			}
		case 163:
			{
				d.DTMemcpy(
					(fp + 336),
					d.DTRead32((fp + 92)),
					(uint32((4 * v69))))
				v68 = v69
				d.DTWrite32((fp + 16), (uint32(v69)))
				bb = 164
			}
		case 164:
			{
				d.DTWrite32((fp + 8), 9999)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 12), 0)
				if v68 > 0 {
					bb = 165
				} else {
					bb = 166
				}
			}
		case 165:
			{
				d.DTWrite32((fp + 24), (fp + 336))
				bb = 167
			}
		case 166:
			{
				v75 = (int32(d.DTRead32(((fp + 336) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4)))))
				d.DTWrite32((d.DTRead32((fp + 72)) + 1540), 2)
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1552),
					(uint32(v75)))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1556),
					(uint32(4294967295)))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1544),
					(uint32(DTCremI32(v75, 20))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1548),
					(uint32(DTCdivI32(v75, 20))))
				v57 = d.DTRead32((fp + 72))
				bb = 145
			}
		case 167:
			{
				v70 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 40)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					20)))))
				v71 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					(-(20)))
				v72 = (uint32(dt16130_abs((v71 + v67))))
				v73 = dt16130_abs((int32((v70 - v72))))
				v74 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					20))) + dt16130_abs((v71 + (int32(d.DTRead32((fp + 60))))))))) + (6 * (v72 + v70)))))
				if v74 >= (int32(d.DTRead32((fp + 8)))) {
					bb = 170
				} else {
					bb = 172
				}
			}
		case 168:
			{
				if v35 {
					bb = 167
				} else {
					bb = 169
				}
			}
		case 169:
			{
				bb = 166
			}
		case 170:
			{
				if (v74 == (int32(d.DTRead32((fp + 8))))) &&
					(v73 < (int32(d.DTRead32((fp + 4))))) {
					bb = 173
				} else {
					bb = 174
				}
			}
		case 171:
			{
				v35 = (func() int32 {

					t5 := ((int32(d.DTRead32((fp + 12)))) + 1)
					d.DTWrite32((fp + 12), (uint32(t5)))
					return int32(t5)
				}() < (int32(d.DTRead32((fp + 16)))))
				d.DTWrite32(
					(fp + 24),
					(d.DTRead32((fp + 24)) + 4))
				bb = 168
			}
		case 172:
			{
				d.DTWrite32((fp + 8), (uint32(v74)))
				d.DTWrite32((fp + 4), (uint32(v73)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 171
			}
		case 173:
			{
				d.DTWrite32((fp + 4), (uint32(v73)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 174
			}
		case 174:
			{
				bb = 171
			}
		case 175:
			{
				return 0
			}
		default:
			panic("unreachable")
		}
	}

}

func (d *DTRuntime) DT16130_f_1001cc40(this uint32, a2 uint32) int32 {
	fp := d.DTEnter(1904)
	r := d.DT16130_f_1001cc40_body(fp, this, a2)
	d.DTLeave(1904)
	return r
}

func (d *DTRuntime) DT16130_f_1001cc40_body(fp uint32, this uint32, a2 uint32) int32 {

	var v2 uint32 = 0
	var v3 int32 = 0
	var v4 int32 = 0
	var v5 uint32 = 0
	var v6 int32 = 0
	var v7 int32 = 0
	var v8 uint32 = 0
	var v9 uint32 = 0
	var v10 uint32 = 0
	var v11 int32 = 0
	var v12 int32 = 0
	var v13 bool = false
	var v14 int32 = 0
	var v15 int32 = 0
	var v16 uint32 = 0
	var v17 int64 = 0
	var v18 int32 = 0
	var v19 uint32 = 0
	var v20 int32 = 0
	var v21 int32 = 0
	var v22 int32 = 0
	var v23 uint32 = 0
	var v24 uint32 = 0
	var v25 uint32 = 0
	var v26 int32 = 0
	var v27 int32 = 0
	var v28 uint32 = 0
	var v29 uint32 = 0
	var v30 int32 = 0
	var v31 int32 = 0
	var v32 uint32 = 0
	var v33 uint32 = 0
	var v34 int32 = 0
	var v35 int32 = 0
	var v36 uint32 = 0
	var v37 uint32 = 0
	var v38 int32 = 0
	var v39 int32 = 0
	var v40 int32 = 0
	var v41 uint32 = 0
	var v42 uint32 = 0
	var v43 uint32 = 0
	var v44 bool = false
	var v45 int32 = 0
	var v46 int32 = 0
	var v47 int32 = 0
	var v48 int32 = 0
	var v49 int32 = 0
	var v50 int32 = 0
	var v51 int32 = 0
	var v52 uint32 = 0
	var v53 int32 = 0
	var v54 int32 = 0
	var v55 uint32 = 0
	var v56 int32 = 0
	var v57 int32 = 0
	var v58 uint32 = 0
	var v59 int64 = 0
	var v60 int32 = 0
	var v61 int32 = 0
	var v62 int32 = 0
	var v63 uint32 = 0
	var v64 int32 = 0
	var v65 uint32 = 0
	var v66 int32 = 0
	var v67 int32 = 0
	var v68 int32 = 0
	var v69 int32 = 0
	var v70 int32 = 0
	var v71 bool = false
	var v72 bool = false
	var v73 uint32 = 0
	var v74 uint32 = 0
	var v75 int32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v2 = d.DTRead32((uint32((int32(d.DTRead32(this))))))
				v3 = (int32(d.DTRead32((v2 + 20))))
				d.DTWrite32(
					(fp + 28),
					(uint32((int32(d.DTRead32((v2 + 28)))))))
				v4 = (int32(d.DTRead32((d.DTRead32((fp + 28)) + 1388))))
				d.DTWrite32(
					(fp + 72),
					(uint32((int32(d.DTRead32((v2 + 12)))))))
				d.DTWrite32((fp + 40), (uint32(v3)))
				d.DTWrite32((fp + 84), (uint32(v4)))
				v5 = (uint32(((int32(d.DTRead32((fp + 72)))) + (716 * v4))))
				d.DTWrite32(
					(fp + 44),
					(uint32((int32(d.DTRead32((v5 + 380)))))))
				d.DTWrite32(
					(fp + 36),
					(uint32((int32(d.DTRead32((v5 + 384)))))))
				d.DTWrite32(
					(fp + 80),
					(uint32((int32(d.DTRead32((v5 + 388)))))))
				d.DTInvoke(0x10006940, DTContext{This: uint32(this), A2: int32((fp + 88)), A3: int32(0), A4: int32(5), A5: int32(2), A6: 1})
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 12), 0)
				d.DTWrite32(
					(fp + 56),
					(uint32((int32(d.DTRead32(d.DTRead32((fp + 88))))))))
				d.DTWrite32(
					(fp + 8),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 88)) + 4)))))))
				d.DTWrite32(
					(fp + 68),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 88)) + 8)))))))
				d.DTWrite32(
					(fp + 76),
					(d.DTRead32((fp + 88)) + 16))
				d.DTWrite32(
					(fp + 52),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 88)) + 12)))))))
				d.DTWrite32(
					(fp + 4),
					(uint32(((int32(d.DTRead32((fp + 72)))) + 3600))))
				d.DTWrite32((fp + 48), (fp + 192))
				d.DTWrite32((fp + 16), (fp + 92))
				bb = 1
			}
		case 1:
			{
				if ((int32(d.DTRead32(d.DTRead32((fp + 4))))) == 1) &&
					((int32(d.DTRead32((d.DTRead32((fp + 4)) + 116)))) !=
						99) {
					bb = 4
				} else {
					bb = 5
				}
			}
		case 2:
			{
				if v13 {
					bb = 1
				} else {
					bb = 3
				}
			}
		case 3:
			{
				if (int32(d.DTRead32((fp + 0)))) > 0 {
					bb = 30
				} else {
					bb = 31
				}
			}
		case 4:
			{
				v6 = ((int32(d.DTRead32((fp + 56)))) + (int32(d.DTRead32((d.DTRead32((fp + 4)) + 124)))))
				v7 = ((int32(d.DTRead32((fp + 8)))) + (int32(d.DTRead32((d.DTRead32((fp + 4)) + 128)))))
				v8 = d.DTRead32((fp + 76))
				d.DTWrite8((fp + 27), 0)
				d.DTWrite32(
					(fp + 60),
					(uint32((v7 + (int32(d.DTRead32((fp + 52))))))))
				d.DTWrite8((fp + 26), 0)
				d.DTWrite32((fp + 20), (uint32(v7)))
				if v7 < (v7 + (int32(d.DTRead32((fp + 52))))) {
					bb = 6
				} else {
					bb = 7
				}
			}
		case 5:
			{
				v13 = (((int32(d.DTRead32((fp + 12)))) + 1) < 20)
				d.DTWrite32(
					(fp + 4),
					(d.DTRead32((fp + 4)) + 156))
				d.DTWrite32(
					(fp + 12),
					(uint32(((int32(d.DTRead32((fp + 12)))) + 1))))
				bb = 2
			}
		case 6:
			{
				v9 = (uint32((20 * v7)))
				bb = 8
			}
		case 7:
			{
				bb = 5
			}
		case 8:
			{
				v10 = (uint32(((int32(d.DTRead32((fp + 56)))) + (int32(d.DTRead32((d.DTRead32((fp + 4)) + 124)))))))
				if v6 < (v6 + (int32(d.DTRead32((fp + 68))))) {
					bb = 11
				} else {
					bb = 12
				}
			}
		case 9:
			{
				if (int32(d.DTRead32((fp + 20)))) <
					(int32(d.DTRead32((fp + 60)))) {
					bb = 8
				} else {
					bb = 10
				}
			}
		case 10:
			{
				if (int32((int8(d.DTRead8((fp + 27)))))) == 1 {
					bb = 26
				} else {
					bb = 27
				}
			}
		case 11:
			{
				bb = 13
			}
		case 12:
			{
				v9 = (v9 + 20)
				d.DTWrite32(
					(fp + 20),
					(uint32(((int32(d.DTRead32((fp + 20)))) + 1))))
				bb = 9
			}
		case 13:
			{
				if (int32(d.DTRead32(v8))) != 0 {
					bb = 16
				} else {
					bb = 17
				}
			}
		case 14:
			{
				if (int32(v10)) < (v6 + (int32(d.DTRead32((fp + 68))))) {
					bb = 13
				} else {
					bb = 15
				}
			}
		case 15:
			{
				bb = 12
			}
		case 16:
			{
				if (v9 < 400) && (v10 < 20) {
					bb = 18
				} else {
					bb = 19
				}
			}
		case 17:
			{
				v8 = (v8 + 4)
				v10 = (v10 + 1)
				bb = 14
			}
		case 18:
			{
				v11 = (int32((4 * (v9 + v10))))
				if (int32(d.DTRead32((uint32((v11 + v3)))))) !=
					(-(1)) {
					bb = 20
				} else {
					bb = 21
				}
			}
		case 19:
			{
				bb = 17
			}
		case 20:
			{
				v12 = (int32(d.DTRead32((uint32(((v11 + v3) + 3200))))))
				if (v12 == (-(1))) || (v12 == v4) {
					bb = 22
				} else {
					bb = 23
				}
			}
		case 21:
			{
				bb = 19
			}
		case 22:
			{
				d.DTWrite8((fp + 27), 1)
				if (v10 == (uint32((int32(d.DTRead32((fp + 44))))))) &&
					((int32(d.DTRead32((fp + 20)))) ==
						(int32(d.DTRead32((fp + 36))))) {
					bb = 24
				} else {
					bb = 25
				}
			}
		case 23:
			{
				bb = 21
			}
		case 24:
			{
				d.DTWrite8((fp + 26), 1)
				bb = 25
			}
		case 25:
			{
				bb = 23
			}
		case 26:
			{
				d.DTWrite32(
					d.DTRead32((fp + 16)),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				d.DTWrite32(
					(fp + 0),
					(uint32(((int32(d.DTRead32((fp + 0)))) + 1))))
				d.DTWrite32(
					(fp + 16),
					(d.DTRead32((fp + 16)) + 4))
				bb = 27
			}
		case 27:
			{
				if (int32((int8(d.DTRead8((fp + 26)))))) == 1 {
					bb = 28
				} else {
					bb = 29
				}
			}
		case 28:
			{
				d.DTWrite32(
					d.DTRead32((fp + 48)),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				d.DTWrite32(
					(fp + 48),
					(d.DTRead32((fp + 48)) + 4))
				bb = 29
			}
		case 29:
			{
				bb = 7
			}
		case 30:
			{
				v14 = 0
				v15 = 9999
				d.DTWrite32((fp + 4), 0)
				v16 = (fp + 92)
				bb = 32
			}
		case 31:
			{
				v52 = (uint32(((int32(d.DTRead32((fp + 72)))) + 3600)))
				v53 = 0
				v54 = 0
				v55 = (fp + 92)
				bb = 147
			}
		case 32:
			{
				v17 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 72)))) + (156 * (int32(d.DTRead32(v16))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v18 = (int32(((((int64((uint32(((uint64(v17)) >> 32))))) ^ v17) - (int64((uint32(((uint64(v17)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 72)))) + (156 * (int32(d.DTRead32(v16))))) + 3728)))))) - (int32(d.DTRead32((fp + 36)))))))))))
				if v18 < v15 {
					bb = 35
				} else {
					bb = 36
				}
			}
		case 33:
			{
				if v14 < (int32(d.DTRead32((fp + 0)))) {
					bb = 32
				} else {
					bb = 34
				}
			}
		case 34:
			{
				v19 = d.DTRead32((fp + 76))
				v20 = 0
				d.DTWrite32(
					(fp + 64),
					(uint32((int32(d.DTRead32(((fp + 92) + ((uint32((int32(d.DTRead32((fp + 4)))))) * 4))))))))
				d.DTWrite32((fp + 20), 0)
				d.DTWrite32(
					(fp + 60),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 72)))) + (156 * (int32(d.DTRead32((fp + 64)))))) + 3724)))))))))
				v21 = ((int32(d.DTRead32((fp + 60)))) + (int32(d.DTRead32((fp + 56)))))
				d.DTWrite32(
					(fp + 48),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 72)))) + (156 * (int32(d.DTRead32((fp + 64)))))) + 3728)))))))))
				v22 = ((int32(d.DTRead32((fp + 8)))) + (int32(d.DTRead32((fp + 48)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((((int32(d.DTRead32((fp + 60)))) + (int32(d.DTRead32((fp + 56))))) + (int32(d.DTRead32((fp + 68))))))))
				if v22 < (v22 + (int32(d.DTRead32((fp + 52))))) {
					bb = 37
				} else {
					bb = 38
				}
			}
		case 35:
			{
				v15 = v18
				d.DTWrite32((fp + 4), (uint32(v14)))
				bb = 36
			}
		case 36:
			{
				v14 = (v14 + 1)
				v16 = (v16 + 4)
				bb = 33
			}
		case 37:
			{
				v23 = (uint32((20 * v22)))
				d.DTWrite32(
					(fp + 16),
					(uint32((int32(d.DTRead32((fp + 52)))))))
				bb = 39
			}
		case 38:
			{
				d.DTWrite32((fp + 0), 9999)
				d.DTWrite32((fp + 32), 0)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 12), 0)
				if v20 > 0 {
					bb = 58
				} else {
					bb = 59
				}
			}
		case 39:
			{
				if 1 != 0 {
					bb = 40
				} else {
					bb = 41
				}
			}
		case 40:
			{
				if v21 < (int32(d.DTRead32((fp + 0)))) {
					bb = 42
				} else {
					bb = 43
				}
			}
		case 41:
			{
				d.DTWrite32((fp + 20), (uint32(v20)))
				bb = 38
			}
		case 42:
			{
				v24 = ((fp + 292) + ((uint32(v20)) * 4))
				bb = 44
			}
		case 43:
			{
				v23 = (v23 + 20)
				if !(func() int32 {

					t1 := ((int32(d.DTRead32((fp + 16)))) - 1)
					d.DTWrite32((fp + 16), (uint32(t1)))
					return int32(t1)
				}() != 0) {
					bb = 55
				} else {
					bb = 56
				}
			}
		case 44:
			{
				if (int32(d.DTRead32(v19))) != 0 {
					bb = 47
				} else {
					bb = 48
				}
			}
		case 45:
			{
				if v21 < (int32(d.DTRead32((fp + 0)))) {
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
				if (v23 < 400) && ((uint32(v21)) < 20) {
					bb = 49
				} else {
					bb = 50
				}
			}
		case 48:
			{
				v19 = (v19 + 4)
				v21 = (v21 + 1)
				bb = 45
			}
		case 49:
			{
				v25 = ((uint32(v21)) + v23)
				if (int32(d.DTRead32(
					((uint32((int32(d.DTRead32((fp + 40)))))) + (4 * ((uint32(v21)) + v23)))))) !=
					(-(1)) {
					bb = 51
				} else {
					bb = 52
				}
			}
		case 50:
			{
				bb = 48
			}
		case 51:
			{
				v26 = (int32(d.DTRead32(
					(((uint32((int32(d.DTRead32((fp + 40)))))) + (4 * v25)) + 3200))))
				if (v26 == (-(1))) ||
					(v26 == (int32(d.DTRead32((fp + 84))))) {
					bb = 53
				} else {
					bb = 54
				}
			}
		case 52:
			{
				bb = 50
			}
		case 53:
			{
				d.DTWrite32(v24, v25)
				v20 = (v20 + 1)
				v24 = (v24 + 4)
				bb = 54
			}
		case 54:
			{
				bb = 52
			}
		case 55:
			{
				bb = 41
			}
		case 56:
			{
				v21 = ((int32(d.DTRead32((fp + 60)))) + (int32(d.DTRead32((fp + 56)))))
				bb = 39
			}
		case 57:
			{
				bb = 56
			}
		case 58:
			{
				d.DTWrite32((fp + 16), (fp + 292))
				bb = 60
			}
		case 59:
			{
				v32 = d.DTRead32((fp + 28))
				v33 = d.DTRead32((fp + 76))
				d.DTWrite32(
					(fp + 16),
					(uint32((int32(d.DTRead32(((fp + 292) + ((uint32((int32(d.DTRead32((fp + 4)))))) * 4))))))))
				d.DTWrite32(
					(fp + 36),
					(uint32(DTCdivI32((int32(d.DTRead32((fp + 16)))), 20))))
				v34 = ((int32(d.DTRead32((fp + 8)))) + DTCdivI32((int32(d.DTRead32((fp + 16)))), 20))
				v35 = (DTCremI32((int32(d.DTRead32((fp + 16)))), 20) + (int32(d.DTRead32((fp + 56)))))
				d.DTWrite32(
					(fp + 44),
					(uint32(DTCremI32((int32(d.DTRead32((fp + 16)))), 20))))
				d.DTWrite32(
					(fp + 0),
					(uint32((v35 + (int32(d.DTRead32((fp + 68))))))))
				d.DTWrite32((fp + 20), (uint32(v35)))
				if v34 < (v34 + (int32(d.DTRead32((fp + 52))))) {
					bb = 68
				} else {
					bb = 69
				}
			}
		case 60:
			{
				v27 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 16))))),
					(-(20)))
				v28 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 60)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 16))))),
					20)))))
				v29 = (uint32(dt16130_abs((v27 + (int32(d.DTRead32((fp + 48))))))))
				v30 = dt16130_abs((int32((v28 - v29))))
				v31 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 16))))),
					20))) + dt16130_abs(((int32(d.DTRead32((fp + 36)))) + v27))))) + (6 * (v29 + v28)))))
				if v31 >= (int32(d.DTRead32((fp + 0)))) {
					bb = 63
				} else {
					bb = 65
				}
			}
		case 61:
			{
				if v13 {
					bb = 60
				} else {
					bb = 62
				}
			}
		case 62:
			{
				bb = 59
			}
		case 63:
			{
				if (v31 == (int32(d.DTRead32((fp + 0))))) &&
					(v30 < (int32(d.DTRead32((fp + 32))))) {
					bb = 66
				} else {
					bb = 67
				}
			}
		case 64:
			{
				v13 = (func() int32 {

					t2 := ((int32(d.DTRead32((fp + 12)))) + 1)
					d.DTWrite32((fp + 12), (uint32(t2)))
					return int32(t2)
				}() < (int32(d.DTRead32((fp + 20)))))
				d.DTWrite32(
					(fp + 16),
					(d.DTRead32((fp + 16)) + 4))
				bb = 61
			}
		case 65:
			{
				d.DTWrite32((fp + 0), (uint32(v31)))
				d.DTWrite32((fp + 32), (uint32(v30)))
				d.DTWrite32(
					(fp + 4),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 64
			}
		case 66:
			{
				d.DTWrite32((fp + 32), (uint32(v30)))
				d.DTWrite32(
					(fp + 4),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 67
			}
		case 67:
			{
				bb = 64
			}
		case 68:
			{
				v36 = (uint32((20 * v34)))
				d.DTWrite32(
					(fp + 8),
					(uint32((int32(d.DTRead32((fp + 52)))))))
				bb = 70
			}
		case 69:
			{
				v39 = ((int32(d.DTRead32((fp + 56)))) & 15)
				d.DTWrite32((fp + 56), (uint32(v39)))
				d.DTWrite32((fp + 64), (uint32((16 * v39))))
				d.DTWrite32(
					(uint32(((int32(d.DTRead32((fp + 40)))) + 7400))),
					0)
				d.DTWrite32((fp + 8), d.DTRead32((fp + 76)))
				v40 = (v35 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((v35 + (int32(d.DTRead32((fp + 68))))))))
				if v34 < (v34 + (int32(d.DTRead32((fp + 52))))) {
					bb = 82
				} else {
					bb = 83
				}
			}
		case 70:
			{
				v37 = (uint32(v35))
				if v35 < (int32(d.DTRead32((fp + 0)))) {
					bb = 73
				} else {
					bb = 74
				}
			}
		case 71:
			{
				if (int32(d.DTRead32((fp + 8)))) != 0 {
					bb = 70
				} else {
					bb = 72
				}
			}
		case 72:
			{
				bb = 69
			}
		case 73:
			{
				bb = 75
			}
		case 74:
			{
				v36 = (v36 + 20)
				d.DTWrite32(
					(fp + 8),
					(uint32(((int32(d.DTRead32((fp + 8)))) - 1))))
				bb = 71
			}
		case 75:
			{
				if (((int32(d.DTRead32(v33))) != 0) && (v36 < 400)) && (v37 < 20) {
					bb = 78
				} else {
					bb = 79
				}
			}
		case 76:
			{
				if (int32(v37)) < (int32(d.DTRead32((fp + 0)))) {
					bb = 75
				} else {
					bb = 77
				}
			}
		case 77:
			{
				v35 = (int32(d.DTRead32((fp + 20))))
				bb = 74
			}
		case 78:
			{
				v38 = (int32(d.DTRead32(
					(((uint32((int32(d.DTRead32((fp + 40)))))) + (4 * (v36 + v37))) + 3200))))
				if (v38 != (-(1))) &&
					((v38 - 5) == (int32(d.DTRead32((fp + 64))))) {
					bb = 80
				} else {
					bb = 81
				}
			}
		case 79:
			{
				v33 = (v33 + 4)
				v37 = (v37 + 1)
				bb = 76
			}
		case 80:
			{
				d.DTWrite32((fp + 56), (uint32((int32(d.DTRead32(v33))))))
				bb = 81
			}
		case 81:
			{
				v32 = d.DTRead32((fp + 28))
				bb = 79
			}
		case 82:
			{
				v41 = (uint32((20 * v34)))
				bb = 84
			}
		case 83:
			{
				if v39 != 15 {
					bb = 100
				} else {
					bb = 101
				}
			}
		case 84:
			{
				v42 = (uint32(v35))
				if v35 < v40 {
					bb = 87
				} else {
					bb = 88
				}
			}
		case 85:
			{
				if (int32(d.DTRead32((fp + 52)))) != 0 {
					bb = 84
				} else {
					bb = 86
				}
			}
		case 86:
			{
				v39 = (int32(d.DTRead32((fp + 56))))
				bb = 83
			}
		case 87:
			{
				bb = 89
			}
		case 88:
			{
				v41 = (v41 + 20)
				d.DTWrite32(
					(fp + 52),
					(uint32(((int32(d.DTRead32((fp + 52)))) - 1))))
				bb = 85
			}
		case 89:
			{
				if ((((int32(d.DTRead32((fp + 64)))) &
					(int32(d.DTRead32(d.DTRead32((fp + 8)))))) !=
					0) &&
					(v41 < 400)) &&
					(v42 < 20) {
					bb = 92
				} else {
					bb = 93
				}
			}
		case 90:
			{
				if (int32(v42)) < (int32(d.DTRead32((fp + 0)))) {
					bb = 89
				} else {
					bb = 91
				}
			}
		case 91:
			{
				v35 = (int32(d.DTRead32((fp + 20))))
				bb = 88
			}
		case 92:
			{
				v43 = (v41 + v42)
				if (v41 + v42) !=
					(uint32((int32(d.DTRead32((fp + 16)))))) {
					bb = 94
				} else {
					bb = 95
				}
			}
		case 93:
			{
				v40 = (int32(d.DTRead32((fp + 0))))
				v42 = (v42 + 1)
				d.DTWrite32(
					(fp + 8),
					(d.DTRead32((fp + 8)) + 4))
				bb = 90
			}
		case 94:
			{
				v44 = (0 != 0)
				v45 = (int32(d.DTRead32(
					(((uint32((int32(d.DTRead32((fp + 40)))))) + (4 * v43)) + 3200))))
				d.DTWrite32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (4 * (int32(d.DTRead32(
						(uint32(((int32(d.DTRead32((fp + 40)))) + 7400)))))))) + 6800))),
					(uint32((int32((v43 + 400))))))
				if v45 != (-(1)) {
					bb = 96
				} else {
					bb = 97
				}
			}
		case 95:
			{
				bb = 93
			}
		case 96:
			{
				v44 = (v45 >= 5)
				bb = 97
			}
		case 97:
			{
				d.DTWrite32(
					(uint32(((int32(d.DTRead32((fp + 40)))) + 7400))),
					(uint32(((int32(d.DTRead32(
						(uint32(((int32(d.DTRead32((fp + 40)))) + 7400)))))) + 1))))
				v32 = d.DTRead32((fp + 28))
				if v44 {
					bb = 98
				} else {
					bb = 99
				}
			}
		case 98:
			{
				{
					a0 := (d.DTRead32((fp + 28)) + ((uint32((func() int32 {

						t3 := (int32(d.DTRead32((d.DTRead32((fp + 28)) + 2072))))
						d.DTWrite32(
							(d.DTRead32((fp + 28)) + 2072),
							(uint32((t3 + 1))))
						return int32(t3)
					}() + 393))) * 4))
					a1 := (uint32(v45))
					d.DTWrite32(a0, a1)
				}
				bb = 99
			}
		case 99:
			{
				bb = 95
			}
		case 100:
			{
				t4 := v39
				switch t4 {
				case 1:
					bb = 103
				case 2:
					bb = 104
				case 4:
					bb = 105
				case 8:
					bb = 106
				default:
					bb = 107
				}
			}
		case 101:
			{
				v46 = (int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (4 * (int32(d.DTRead32((fp + 16)))))) + 1600))))))
				if v46 == (-(1)) {
					bb = 115
				} else {
					bb = 116
				}
			}
		case 102:
			{
				bb = 113
			}
		case 103:
			{
				v46 = 0
				bb = 102
			}
		case 104:
			{
				v46 = 1
				bb = 102
			}
		case 105:
			{
				v46 = 2
				bb = 102
			}
		case 106:
			{
				v46 = 3
				bb = 102
			}
		case 107:
			{
				v46 = (int32(d.DTRead32((fp + 64))))
				bb = 102
			}
		case 108:
			{
				bb = 104
			}
		case 109:
			{
				bb = 105
			}
		case 110:
			{
				bb = 106
			}
		case 111:
			{
				bb = 107
			}
		case 112:
			{
				bb = 102
			}
		case 113:
			{
				v51 = (int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (4 * (int32(d.DTRead32((fp + 16)))))) + 1600))))))
				if v51 == (-(1)) {
					bb = 137
				} else {
					bb = 138
				}
			}
		case 114:
			{
				bb = 101
			}
		case 115:
			{
				v46 = (int32(d.DTRead32((fp + 80))))
				bb = 116
			}
		case 116:
			{
				v47 = ((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 36)))))
				v48 = ((int32(d.DTRead32((fp + 60)))) - (int32(d.DTRead32((fp + 44)))))
				v49 = dt16130_abs(((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 36))))))
				v50 = dt16130_abs(((int32(d.DTRead32((fp + 60)))) - (int32(d.DTRead32((fp + 44))))))
				if v50 == v49 {
					bb = 117
				} else {
					bb = 119
				}
			}
		case 117:
			{
				if !(v46 != 0) {
					bb = 120
				} else {
					bb = 121
				}
			}
		case 118:
			{
				if v48 >= 0 {
					v46 = 1
				} else {
					v46 = 3
				}
				bb = 113
			}
		case 119:
			{
				if v50 < v49 {
					bb = 143
				} else {
					bb = 144
				}
			}
		case 120:
			{
				if v47 > 0 {
					bb = 122
				} else {
					bb = 123
				}
			}
		case 121:
			{
				if v46 == 1 {
					bb = 125
				} else {
					bb = 126
				}
			}
		case 122:
			{
				if v48 >= 0 {
					v46 = 1
				} else {
					v46 = 3
				}
				bb = 123
			}
		case 123:
			{
				bb = 113
			}
		case 124:
			{
				bb = 121
			}
		case 125:
			{
				if v48 < 0 {
					bb = 127
				} else {
					bb = 128
				}
			}
		case 126:
			{
				if v46 != 2 {
					bb = 130
				} else {
					bb = 131
				}
			}
		case 127:
			{
				if v47 >= 0 {
					v46 = 2
				} else {
					v46 = 0
				}
				bb = 128
			}
		case 128:
			{
				bb = 113
			}
		case 129:
			{
				bb = 126
			}
		case 130:
			{
				if (v46 == 3) && (v48 > 0) {
					bb = 132
				} else {
					bb = 133
				}
			}
		case 131:
			{
				if v47 >= 0 {
					bb = 135
				} else {
					bb = 136
				}
			}
		case 132:
			{
				if v47 >= 0 {
					v46 = 2
				} else {
					v46 = 0
				}
				bb = 133
			}
		case 133:
			{
				bb = 113
			}
		case 134:
			{
				bb = 131
			}
		case 135:
			{
				bb = 113
			}
		case 136:
			{
				bb = 118
			}
		case 137:
			{
				v51 = (int32(d.DTRead32((fp + 80))))
				bb = 138
			}
		case 138:
			{
				if v46 == v51 {
					bb = 139
				} else {
					bb = 140
				}
			}
		case 139:
			{
				v46 = (-(1))
				bb = 140
			}
		case 140:
			{
				d.DTWrite32((v32 + 1540), 2)
				d.DTWrite32(
					(v32 + 1544),
					(uint32((int32(d.DTRead32((fp + 44)))))))
				d.DTWrite32(
					(v32 + 1548),
					(uint32((int32(d.DTRead32((fp + 36)))))))
				d.DTWrite32(
					(v32 + 1552),
					(uint32((int32(d.DTRead32((fp + 16)))))))
				d.DTWrite32((v32 + 1556), (uint32(v46)))
				bb = 141
			}
		case 141:
			{
				v69 = (int32(d.DTRead32((v32 + 2072))))
				v70 = 0
				v71 = (v69 == 0)
				v72 = (v69 < 0)
				d.DTWrite32((v32 + 1464), 1)
				d.DTWrite32(
					(v32 + 1468),
					(uint32((int32(d.DTRead32((fp + 84)))))))
				d.DTWrite32((v32 + 1472), 2)
				d.DTWrite32((v32 + 1476), 1)
				if v69 > 0 {
					bb = 171
				} else {
					bb = 172
				}
			}
		case 142:
			{
				bb = 136
			}
		case 143:
			{
				if v47 >= 0 {
					v46 = 2
				} else {
					v46 = 0
				}
				bb = 113
			}
		case 144:
			{
				bb = 118
			}
		case 145:
			{
				bb = 144
			}
		case 146:
			{
				bb = 31
			}
		case 147:
			{
				if ((int32(d.DTRead32(v52))) == 1) &&
					((int32(d.DTRead32((v52 + 116)))) != 99) {
					bb = 150
				} else {
					bb = 151
				}
			}
		case 148:
			{
				if v54 < 20 {
					bb = 147
				} else {
					bb = 149
				}
			}
		case 149:
			{
				d.DTWrite32((fp + 0), (uint32(v53)))
				v56 = 0
				v57 = 9999
				d.DTWrite32((fp + 4), 0)
				if (int32(d.DTRead32((fp + 0)))) > 0 {
					bb = 152
				} else {
					bb = 153
				}
			}
		case 150:
			{
				d.DTWrite32(v55, (uint32(v54)))
				v53 = (v53 + 1)
				v55 = (v55 + 4)
				bb = 151
			}
		case 151:
			{
				v52 = (v52 + 156)
				v54 = (v54 + 1)
				bb = 148
			}
		case 152:
			{
				v58 = (fp + 92)
				bb = 154
			}
		case 153:
			{
				d.DTWrite32(
					(fp + 60),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 72)))) + (156 * (int32(d.DTRead32(
							((fp + 92) + ((uint32((int32(d.DTRead32((fp + 4)))))) * 4))))))) + 3724)))))))))
				v61 = 0
				d.DTWrite32(
					(fp + 48),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 72)))) + (156 * (int32(d.DTRead32(
							((fp + 92) + ((uint32((int32(d.DTRead32((fp + 4)))))) * 4))))))) + 3728)))))))))
				v62 = (int32(d.DTRead32((uint32((v3 + 6440))))))
				d.DTWrite32((fp + 20), 0)
				if v62 > 0 {
					bb = 159
				} else {
					bb = 160
				}
			}
		case 154:
			{
				v59 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 72)))) + (156 * (int32(d.DTRead32(v58))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v60 = (int32(((((int64((uint32(((uint64(v59)) >> 32))))) ^ v59) - (int64((uint32(((uint64(v59)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 72)))) + (156 * (int32(d.DTRead32(v58))))) + 3728)))))) - (int32(d.DTRead32((fp + 36)))))))))))
				if v60 < v57 {
					bb = 157
				} else {
					bb = 158
				}
			}
		case 155:
			{
				if v56 < (int32(d.DTRead32((fp + 0)))) {
					bb = 154
				} else {
					bb = 156
				}
			}
		case 156:
			{
				bb = 153
			}
		case 157:
			{
				v57 = v60
				d.DTWrite32((fp + 4), (uint32(v56)))
				bb = 158
			}
		case 158:
			{
				v56 = (v56 + 1)
				v58 = (v58 + 4)
				bb = 155
			}
		case 159:
			{
				d.DTMemcpy(
					(fp + 292),
					(uint32((v3 + 4840))),
					(uint32((4 * v62))))
				v61 = v62
				d.DTWrite32((fp + 20), (uint32(v62)))
				bb = 160
			}
		case 160:
			{
				d.DTWrite32((fp + 0), 9999)
				d.DTWrite32((fp + 32), 0)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 12), 0)
				if v61 > 0 {
					bb = 161
				} else {
					bb = 162
				}
			}
		case 161:
			{
				d.DTWrite32((fp + 8), (fp + 292))
				bb = 163
			}
		case 162:
			{
				v68 = (int32(d.DTRead32(((fp + 292) + ((uint32((int32(d.DTRead32((fp + 4)))))) * 4)))))
				v32 = d.DTRead32((fp + 28))
				d.DTWrite32((d.DTRead32((fp + 28)) + 1540), 2)
				d.DTWrite32(
					(d.DTRead32((fp + 28)) + 1552),
					(uint32(v68)))
				d.DTWrite32(
					(d.DTRead32((fp + 28)) + 1556),
					(uint32(4294967295)))
				d.DTWrite32(
					(d.DTRead32((fp + 28)) + 1544),
					(uint32(DTCremI32(v68, 20))))
				d.DTWrite32(
					(d.DTRead32((fp + 28)) + 1548),
					(uint32(DTCdivI32(v68, 20))))
				bb = 141
			}
		case 163:
			{
				v63 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 60)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 8))))),
					20)))))
				v64 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 8))))),
					(-(20)))
				v65 = (uint32(dt16130_abs((v64 + (int32(d.DTRead32((fp + 48))))))))
				v66 = dt16130_abs((int32((v63 - v65))))
				v67 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 8))))),
					20))) + dt16130_abs((v64 + (int32(d.DTRead32((fp + 36))))))))) + (6 * (v65 + v63)))))
				if v67 >= (int32(d.DTRead32((fp + 0)))) {
					bb = 166
				} else {
					bb = 168
				}
			}
		case 164:
			{
				if v13 {
					bb = 163
				} else {
					bb = 165
				}
			}
		case 165:
			{
				bb = 162
			}
		case 166:
			{
				if (v67 == (int32(d.DTRead32((fp + 0))))) &&
					(v66 < (int32(d.DTRead32((fp + 32))))) {
					bb = 169
				} else {
					bb = 170
				}
			}
		case 167:
			{
				v13 = (func() int32 {

					t5 := ((int32(d.DTRead32((fp + 12)))) + 1)
					d.DTWrite32((fp + 12), (uint32(t5)))
					return int32(t5)
				}() < (int32(d.DTRead32((fp + 20)))))
				d.DTWrite32(
					(fp + 8),
					(d.DTRead32((fp + 8)) + 4))
				bb = 164
			}
		case 168:
			{
				d.DTWrite32((fp + 0), (uint32(v67)))
				d.DTWrite32((fp + 32), (uint32(v66)))
				d.DTWrite32(
					(fp + 4),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 167
			}
		case 169:
			{
				d.DTWrite32((fp + 32), (uint32(v66)))
				d.DTWrite32(
					(fp + 4),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 170
			}
		case 170:
			{
				bb = 167
			}
		case 171:
			{
				v73 = (v32 + 1572)
				bb = 173
			}
		case 172:
			{
				d.DTWrite8(a2, uint8(dt16130_bool(((!v72) && (!v71)))))
				return 0
			}
		case 173:
			{
				v74 = (uint32((((int32(d.DTRead32((fp + 72)))) + (156 * (int32(d.DTRead32(v73))))) + 2820)))
				if ((int32(d.DTRead32(v74))) == 1) &&
					((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 72)))) + (156 * (int32(d.DTRead32(v73))))) + 2936)))))) !=
						99) {
					bb = 176
				} else {
					bb = 177
				}
			}
		case 174:
			{
				if v70 < v75 {
					bb = 173
				} else {
					bb = 175
				}
			}
		case 175:
			{
				v71 = (v75 == 0)
				v72 = (v75 < 0)
				bb = 172
			}
		case 176:
			{
				d.DTWrite32(
					(uint32((((int32(d.DTRead32((fp + 72)))) + (156 * (int32(d.DTRead32(v73))))) + 2960))),
					51)
				d.DTWrite32((v74 + 144), 5)
				bb = 177
			}
		case 177:
			{
				v75 = (int32(d.DTRead32((v32 + 2072))))
				v70 = (v70 + 1)
				v73 = (v73 + 4)
				bb = 174
			}
		case 178:
			{
				return 0
			}
		default:
			panic("unreachable")
		}
	}

}

func (d *DTRuntime) DT16130_f_1001d680(this uint32, a2 uint32) int32 {
	fp := d.DTEnter(112)
	r := d.DT16130_f_1001d680_body(fp, this, a2)
	d.DTLeave(112)
	return r
}

func (d *DTRuntime) DT16130_f_1001d680_body(fp uint32, this uint32, a2 uint32) int32 {

	var v2 uint32 = 0
	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 uint32 = 0
	var v6 int32 = 0
	var v7 int32 = 0
	var v8 uint32 = 0
	var v9 uint32 = 0
	var v10 uint32 = 0
	var v11 uint32 = 0
	var i int32 = 0
	var j int32 = 0
	var v14 int32 = 0
	var v15 int32 = 0
	var v16 int32 = 0
	var v17 uint32 = 0
	var v18 uint32 = 0
	var v19 int32 = 0
	var v20 int32 = 0
	var v21 int32 = 0
	var v22 int32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v2 = (uint32((int32(d.DTRead32(d.DTRead32(this))))))
				v3 = a2
				d.DTWrite32(
					(fp + 8),
					(uint32((int32(d.DTRead32((v2 + 20)))))))
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32((v2 + 28)))))))
				v4 = (int32(d.DTRead32((v2 + 12))))
				d.DTWrite32(
					(fp + 28),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 40)) + 1388)))))))
				v5 = (uint32((int32(d.DTRead32(
					(uint32(((v4 + (716 * (int32(d.DTRead32((fp + 28)))))) + 380))))))))
				v6 = 0
				d.DTWrite32((fp + 12), v5)
				v7 = (v4 + (716 * (int32(d.DTRead32((fp + 28))))))
				d.DTWrite32((fp + 4), 0)
				v8 = (uint32((int32(d.DTRead32((uint32((v7 + 384))))))))
				d.DTWrite32((fp + 16), v8)
				d.DTWrite32(
					(fp + 20),
					(uint32((int32(d.DTRead32((uint32((v7 + 388)))))))))
				d.DTWrite32(
					(fp + 24),
					(v5 + (20 * v8)))
				v9 = a2
				bb = 1
			}
		case 1:
			{
				if 1 != 0 {
					bb = 2
				} else {
					bb = 3
				}
			}
		case 2:
			{
				d.DTWrite32(
					((fp + 72) + ((uint32(v6)) * 4)),
					0)
				d.DTWrite32(
					((fp + 72) + ((uint32((v6 + 4))) * 4)),
					(uint32((int32(d.DTRead32((fp + 24)))))))
				v10 = v8
				bb = 4
			}
		case 3:
			{
				j = 0
				bb = 66
			}
		case 4:
			{
				if (v5 < 20) && (v10 < 20) {
					bb = 5
				} else {
					bb = 6
				}
			}
		case 5:
			{
				v11 = (v5 + (20 * v10))
				if (int32(d.DTRead32(
					(((uint32((int32(d.DTRead32((fp + 8)))))) + (4 * v11)) + 3200)))) ==
					(-(1)) {
					bb = 7
				} else {
					bb = 8
				}
			}
		case 6:
			{
				d.DTWrite32(
					(fp + 4),
					(uint32(func() int32 {

						t5 := (v6 + 1)
						v6 = t5
						return int32(t5)
					}())))
				if v6 >= 4 {
					bb = 63
				} else {
					bb = 64
				}
			}
		case 7:
			{
				d.DTWrite32(
					((fp + 72) + ((uint32((v6 + 4))) * 4)),
					(uint32((int32(v11)))))
				bb = 8
			}
		case 8:
			{
				i = 0
				bb = 9
			}
		case 9:
			{
				if i < 3 {
					bb = 10
				} else {
					bb = 12
				}
			}
		case 10:
			{
				t1 := v6
				switch t1 {
				case 0:
					bb = 14
				case 2:
					bb = 15
				case 1:
					bb = 16
				case 3:
					bb = 17
				default:
					bb = 18
				}
			}
		case 11:
			{
				i = (i + 1)
				bb = 9
			}
		case 12:
			{
				t4 := v6
				switch t4 {
				case 0:
					bb = 53
				case 1:
					bb = 54
				case 2:
					bb = 55
				case 3:
					bb = 56
				default:
					bb = 57
				}
			}
		case 13:
			{
				if (v3 < 20) && (v9 < 20) {
					bb = 48
				} else {
					bb = 49
				}
			}
		case 14:
			{
				bb = 15
			}
		case 15:
			{
				t2 := i
				switch t2 {
				case 0:
					bb = 20
				case 1:
					bb = 21
				case 2:
					bb = 22
				default:
					bb = 19
				}
			}
		case 16:
			{
				t3 := i
				switch t3 {
				case 0:
					bb = 30
				case 1:
					bb = 31
				case 2:
					bb = 32
				default:
					bb = 29
				}
			}
		case 17:
			{
				if i != 0 {
					bb = 38
				} else {
					bb = 40
				}
			}
		case 18:
			{
				bb = 13
			}
		case 19:
			{
				bb = 13
			}
		case 20:
			{
				bb = 23
			}
		case 21:
			{
				v3 = (v5 - 1)
				bb = 25
			}
		case 22:
			{
				v3 = (v5 + 1)
				bb = 25
			}
		case 23:
			{
				v3 = v5
				bb = 25
			}
		case 24:
			{
				bb = 21
			}
		case 25:
			{
				v9 = v10
				bb = 39
			}
		case 26:
			{
				bb = 22
			}
		case 27:
			{
				bb = 19
			}
		case 28:
			{
				bb = 16
			}
		case 29:
			{
				bb = 13
			}
		case 30:
			{
				bb = 23
			}
		case 31:
			{
				bb = 34
			}
		case 32:
			{
				v3 = v5
				v9 = (v10 + 1)
				bb = 29
			}
		case 33:
			{
				bb = 31
			}
		case 34:
			{
				v3 = v5
				v9 = (v10 - 1)
				bb = 42
			}
		case 35:
			{
				bb = 32
			}
		case 36:
			{
				bb = 29
			}
		case 37:
			{
				bb = 17
			}
		case 38:
			{
				if i == 1 {
					bb = 41
				} else {
					bb = 43
				}
			}
		case 39:
			{
				bb = 13
			}
		case 40:
			{
				bb = 23
			}
		case 41:
			{
				bb = 34
			}
		case 42:
			{
				bb = 39
			}
		case 43:
			{
				if i == 2 {
					bb = 44
				} else {
					bb = 45
				}
			}
		case 44:
			{
				v3 = v5
				v9 = (v10 + 1)
				bb = 45
			}
		case 45:
			{
				bb = 42
			}
		case 46:
			{
				bb = 18
			}
		case 47:
			{
				bb = 13
			}
		case 48:
			{
				v6 = (int32(d.DTRead32((fp + 4))))
				if (int32(d.DTRead32(
					(((uint32((int32(d.DTRead32((fp + 8)))))) + (4 * (v3 + (20 * v9)))) + 3200)))) >
					4 {
					bb = 50
				} else {
					bb = 51
				}
			}
		case 49:
			{
				bb = 11
			}
		case 50:
			{
				d.DTWrite32(
					((fp + 72) + ((uint32((int32(d.DTRead32((fp + 4)))))) * 4)),
					(uint32(((int32(d.DTRead32(((fp + 72) + ((uint32((int32(d.DTRead32((fp + 4)))))) * 4))))) + 1))))
				bb = 51
			}
		case 51:
			{
				bb = 49
			}
		case 52:
			{
				bb = 4
			}
		case 53:
			{
				v10 = (v10 - 1)
				bb = 52
			}
		case 54:
			{
				v5 = (v5 + 1)
				bb = 52
			}
		case 55:
			{
				v10 = (v10 + 1)
				bb = 52
			}
		case 56:
			{
				v5 = (v5 - 1)
				bb = 52
			}
		case 57:
			{
				bb = 4
			}
		case 58:
			{
				bb = 54
			}
		case 59:
			{
				bb = 55
			}
		case 60:
			{
				bb = 56
			}
		case 61:
			{
				bb = 57
			}
		case 62:
			{
				bb = 52
			}
		case 63:
			{
				bb = 3
			}
		case 64:
			{
				v5 = d.DTRead32((fp + 12))
				v8 = d.DTRead32((fp + 16))
				bb = 1
			}
		case 65:
			{
				bb = 64
			}
		case 66:
			{
				if j < 4 {
					bb = 67
				} else {
					bb = 69
				}
			}
		case 67:
			{
				v14 = (10 * (int32(d.DTRead32(((fp + 72) + ((uint32(j)) * 4))))))
				d.DTWrite32(
					((fp + 56) + ((uint32(j)) * 4)),
					(uint32(v14)))
				if j == (int32(d.DTRead32((fp + 20)))) {
					bb = 70
				} else {
					bb = 71
				}
			}
		case 68:
			{
				j = (j + 1)
				bb = 66
			}
		case 69:
			{
				v15 = (int32(d.DTRead32((fp + 56))))
				v16 = 0
				if (int32(d.DTRead32((fp + 56)))) <
					(int32(d.DTRead32((fp + 60)))) {
					bb = 72
				} else {
					bb = 73
				}
			}
		case 70:
			{
				d.DTWrite32(
					((fp + 56) + ((uint32(j)) * 4)),
					(uint32((v14 + 1))))
				bb = 71
			}
		case 71:
			{
				bb = 68
			}
		case 72:
			{
				v16 = 1
				v15 = (int32(d.DTRead32((fp + 60))))
				bb = 73
			}
		case 73:
			{
				if v15 < (int32(d.DTRead32((fp + 64)))) {
					bb = 74
				} else {
					bb = 75
				}
			}
		case 74:
			{
				v16 = 2
				v15 = (int32(d.DTRead32((fp + 64))))
				bb = 75
			}
		case 75:
			{
				if v15 < (int32(d.DTRead32((fp + 68)))) {
					bb = 76
				} else {
					bb = 77
				}
			}
		case 76:
			{
				v16 = 3
				bb = 77
			}
		case 77:
			{
				t6 := v16
				switch t6 {
				case 0:
					bb = 79
				case 1:
					bb = 80
				case 2:
					bb = 81
				case 3:
					bb = 82
				default:
					bb = 83
				}
			}
		case 78:
			{
				v17 = d.DTRead32((fp + 12))
				d.DTWrite32(
					(fp + 52),
					(uint32((int32(d.DTRead32(
						((fp + 72) + ((uint32(((int32(d.DTRead32((fp + 0)))) + 4))) * 4))))))))
				v18 = d.DTRead32((fp + 16))
				v19 = (int32(d.DTRead32((fp + 8))))
				d.DTWrite32(
					(uint32(((int32(d.DTRead32((fp + 8)))) + 7400))),
					0)
				bb = 89
			}
		case 79:
			{
				d.DTWrite32((fp + 0), 0)
				bb = 78
			}
		case 80:
			{
				d.DTWrite32((fp + 0), 1)
				bb = 78
			}
		case 81:
			{
				d.DTWrite32((fp + 0), 2)
				bb = 78
			}
		case 82:
			{
				d.DTWrite32((fp + 0), 3)
				bb = 78
			}
		case 83:
			{
				bb = 78
			}
		case 84:
			{
				bb = 80
			}
		case 85:
			{
				bb = 81
			}
		case 86:
			{
				bb = 82
			}
		case 87:
			{
				bb = 83
			}
		case 88:
			{
				bb = 78
			}
		case 89:
			{
				if (v17 < 20) && (v18 < 20) {
					bb = 90
				} else {
					bb = 91
				}
			}
		case 90:
			{
				v20 = 0
				d.DTWrite32((fp + 4), 0)
				bb = 92
			}
		case 91:
			{
				if (int32(d.DTRead32((fp + 0)))) ==
					(int32(d.DTRead32((fp + 20)))) {
					bb = 145
				} else {
					bb = 146
				}
			}
		case 92:
			{
				t7 := (int32(d.DTRead32((fp + 0))))
				switch t7 {
				case 0:
					bb = 96
				case 2:
					bb = 97
				case 1:
					bb = 98
				case 3:
					bb = 99
				default:
					bb = 100
				}
			}
		case 93:
			{
				if v20 < 3 {
					bb = 92
				} else {
					bb = 94
				}
			}
		case 94:
			{
				t12 := (int32(d.DTRead32((fp + 0))))
				switch t12 {
				case 0:
					bb = 135
				case 1:
					bb = 136
				case 2:
					bb = 137
				case 3:
					bb = 138
				default:
					bb = 139
				}
			}
		case 95:
			{
				if (v3 < 20) && (v9 < 20) {
					bb = 130
				} else {
					bb = 131
				}
			}
		case 96:
			{
				bb = 97
			}
		case 97:
			{
				t8 := v20
				switch t8 {
				case 0:
					bb = 102
				case 1:
					bb = 103
				case 2:
					bb = 104
				default:
					bb = 101
				}
			}
		case 98:
			{
				t9 := v20
				switch t9 {
				case 0:
					bb = 112
				case 1:
					bb = 113
				case 2:
					bb = 114
				default:
					bb = 111
				}
			}
		case 99:
			{
				if v20 != 0 {
					bb = 120
				} else {
					bb = 122
				}
			}
		case 100:
			{
				bb = 95
			}
		case 101:
			{
				bb = 95
			}
		case 102:
			{
				bb = 105
			}
		case 103:
			{
				v3 = (v17 - 1)
				bb = 107
			}
		case 104:
			{
				v3 = (v17 + 1)
				bb = 107
			}
		case 105:
			{
				v3 = v17
				bb = 107
			}
		case 106:
			{
				bb = 103
			}
		case 107:
			{
				v9 = v18
				bb = 121
			}
		case 108:
			{
				bb = 104
			}
		case 109:
			{
				bb = 101
			}
		case 110:
			{
				bb = 98
			}
		case 111:
			{
				bb = 95
			}
		case 112:
			{
				bb = 105
			}
		case 113:
			{
				bb = 116
			}
		case 114:
			{
				v3 = v17
				v9 = (v18 + 1)
				bb = 111
			}
		case 115:
			{
				bb = 113
			}
		case 116:
			{
				v3 = v17
				v9 = (v18 - 1)
				bb = 124
			}
		case 117:
			{
				bb = 114
			}
		case 118:
			{
				bb = 111
			}
		case 119:
			{
				bb = 99
			}
		case 120:
			{
				if v20 == 1 {
					bb = 123
				} else {
					bb = 125
				}
			}
		case 121:
			{
				bb = 95
			}
		case 122:
			{
				bb = 105
			}
		case 123:
			{
				bb = 116
			}
		case 124:
			{
				bb = 121
			}
		case 125:
			{
				if v20 == 2 {
					bb = 126
				} else {
					bb = 127
				}
			}
		case 126:
			{
				v3 = v17
				v9 = (v18 + 1)
				bb = 127
			}
		case 127:
			{
				bb = 124
			}
		case 128:
			{
				bb = 100
			}
		case 129:
			{
				bb = 95
			}
		case 130:
			{
				d.DTWrite32(
					(fp + 32),
					(v3 + (20 * v9)))
				{
					a0 := (uint32(((v19 + (4 * func() int32 {

						t10 := (int32(d.DTRead32((uint32((v19 + 7400))))))
						d.DTWrite32(
							(uint32((v19 + 7400))),
							(uint32((t10 + 1))))
						return int32(t10)
					}())) + 6800)))
					a1 :=
						(uint32((int32((d.DTRead32((fp + 32)) + 400)))))
					d.DTWrite32(a0, a1)
				}
				v21 = (int32(d.DTRead32(
					(((uint32(v19)) + (4 * d.DTRead32((fp + 32)))) + 3200))))
				if v21 > 4 {
					bb = 132
				} else {
					bb = 133
				}
			}
		case 131:
			{
				d.DTWrite32(
					(fp + 4),
					(uint32(func() int32 {

						t11 := (v20 + 1)
						v20 = t11
						return int32(t11)
					}())))
				bb = 93
			}
		case 132:
			{
				d.DTInvoke(0x10009c80, DTContext{This: uint32(this), A2: int32((int32(d.DTRead32((fp + 28))))), A3: int32((v21 - 5)), A4: int32(62)})
				v19 = (int32(d.DTRead32((fp + 8))))
				bb = 133
			}
		case 133:
			{
				v20 = (int32(d.DTRead32((fp + 4))))
				bb = 131
			}
		case 134:
			{
				bb = 89
			}
		case 135:
			{
				v18 = (v18 - 1)
				bb = 134
			}
		case 136:
			{
				v17 = (v17 + 1)
				bb = 134
			}
		case 137:
			{
				v18 = (v18 + 1)
				bb = 134
			}
		case 138:
			{
				v17 = (v17 - 1)
				bb = 134
			}
		case 139:
			{
				bb = 89
			}
		case 140:
			{
				bb = 136
			}
		case 141:
			{
				bb = 137
			}
		case 142:
			{
				bb = 138
			}
		case 143:
			{
				bb = 139
			}
		case 144:
			{
				bb = 134
			}
		case 145:
			{
				d.DTWrite32((fp + 0), (uint32(4294967295)))
				bb = 146
			}
		case 146:
			{
				d.DTWrite32(
					(d.DTRead32((fp + 40)) + 1544),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 40)) + 1548),
					(uint32((int32(d.DTRead32((fp + 16)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 40)) + 1552),
					(uint32((int32(d.DTRead32((fp + 24)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 40)) + 1556),
					(uint32((int32(d.DTRead32((fp + 0)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 40)) + 1468),
					(uint32((int32(d.DTRead32((fp + 28)))))))
				v22 = (int32(d.DTRead32((d.DTRead32((fp + 40)) + 2072))))
				d.DTWrite32((d.DTRead32((fp + 40)) + 1540), 1)
				d.DTWrite32((d.DTRead32((fp + 40)) + 1464), 1)
				d.DTWrite32((d.DTRead32((fp + 40)) + 1472), 2)
				d.DTWrite32((d.DTRead32((fp + 40)) + 1476), 3)
				d.DTWrite32(
					(d.DTRead32((fp + 40)) + 1500),
					(uint32((dt16130_bool(v22 > 0)))))
				d.DTWrite32(
					(d.DTRead32((fp + 40)) + 2324),
					(uint32(DTCremI32((int32(d.DTRead32((fp + 52)))), 20))))
				d.DTWrite32(
					(d.DTRead32((fp + 40)) + 2328),
					(uint32(DTCdivI32((int32(d.DTRead32((fp + 52)))), 20))))
				d.DTWrite32(
					(d.DTRead32((fp + 40)) + 2332),
					(uint32((int32(d.DTRead32((fp + 52)))))))
				d.DTWrite8(a2, 1)
				return 0
			}
		case 147:
			{
				return 0
			}
		default:
			panic("unreachable")
		}
	}

}

func (d *DTRuntime) DT16130_f_1001db20(this uint32, a2 uint32) int32 {
	fp := d.DTEnter(1936)
	r := d.DT16130_f_1001db20_body(fp, this, a2)
	d.DTLeave(1936)
	return r
}

func (d *DTRuntime) DT16130_f_1001db20_body(fp uint32, this uint32, a2 uint32) int32 {

	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	var v7 uint32 = 0
	var v8 int32 = 0
	var v9 int32 = 0
	var v10 int32 = 0
	var v11 uint32 = 0
	var v12 uint32 = 0
	var v13 int32 = 0
	var v14 int32 = 0
	var v15 int32 = 0
	var v16 int32 = 0
	var v17 uint32 = 0
	var v18 int64 = 0
	var v19 int32 = 0
	var v20 uint32 = 0
	var v21 int32 = 0
	var v22 int32 = 0
	var v23 int32 = 0
	var v24 int32 = 0
	var v25 int32 = 0
	var v26 uint32 = 0
	var v27 uint32 = 0
	var v28 uint32 = 0
	var v29 int32 = 0
	var v30 int32 = 0
	var v31 uint32 = 0
	var v32 uint32 = 0
	var v33 int32 = 0
	var v34 int32 = 0
	var v35 bool = false
	var v36 int32 = 0
	var v37 uint32 = 0
	var v38 int32 = 0
	var v39 int32 = 0
	var v40 int32 = 0
	var v41 uint32 = 0
	var v42 uint32 = 0
	var v43 int32 = 0
	var v44 int32 = 0
	var v45 int32 = 0
	var v46 uint32 = 0
	var v47 uint32 = 0
	var v48 uint32 = 0
	var v49 int32 = 0
	var v50 bool = false
	var v51 int32 = 0
	var v52 int32 = 0
	var v53 int32 = 0
	var v54 int32 = 0
	var v55 int32 = 0
	var v56 int32 = 0
	var v57 uint32 = 0
	var v58 uint32 = 0
	var v59 int32 = 0
	var v60 int32 = 0
	var v61 uint32 = 0
	var v62 int32 = 0
	var v63 int32 = 0
	var v64 uint32 = 0
	var v65 int64 = 0
	var v66 int32 = 0
	var v67 int32 = 0
	var v68 int32 = 0
	var v69 int32 = 0
	var v70 uint32 = 0
	var v71 int32 = 0
	var v72 uint32 = 0
	var v73 int32 = 0
	var v74 int32 = 0
	var v75 int32 = 0
	var v76 int32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v3 = (uint32((int32(d.DTRead32(d.DTRead32(this))))))
				v4 = (int32(d.DTRead32((v3 + 20))))
				d.DTWrite32(
					(fp + 68),
					(uint32((int32(d.DTRead32((v3 + 28)))))))
				v5 = (int32(d.DTRead32((d.DTRead32((fp + 68)) + 1388))))
				d.DTWrite32((fp + 88), (uint32((v4 + 4840))))
				d.DTWrite32(
					(fp + 36),
					(uint32((int32(d.DTRead32((v3 + 12)))))))
				d.DTWrite32((fp + 40), (uint32(v4)))
				d.DTWrite32((fp + 80), (uint32(v5)))
				v6 = (uint32(((int32(d.DTRead32((fp + 36)))) + (716 * v5))))
				d.DTWrite32(
					(fp + 44),
					(uint32((int32(d.DTRead32((v6 + 380)))))))
				d.DTWrite32(
					(fp + 56),
					(uint32((int32(d.DTRead32((v6 + 384)))))))
				d.DTWrite32(
					(fp + 84),
					(uint32((int32(d.DTRead32((v6 + 388)))))))
				d.DTInvoke(0x100064e0, DTContext{This: uint32(this), A2: int32((fp + 212)), A3: int32((int32((fp + 100)))), A4: int32((int32(d.DTRead32((d.DTRead32((fp + 68)) + 1384))))), A5: int32(v5), A6: 0})
				d.DTInvoke(0x10006940, DTContext{This: uint32(this), A2: int32((fp + 96)), A3: int32(0), A4: int32(0), A5: int32(6), A6: 1})
				d.DTWrite32(
					(fp + 52),
					(uint32((int32(d.DTRead32(d.DTRead32((fp + 96))))))))
				d.DTWrite32(
					(fp + 28),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 96)) + 4)))))))
				d.DTWrite32(
					(fp + 64),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 96)) + 8)))))))
				d.DTWrite32(
					(fp + 72),
					(d.DTRead32((fp + 96)) + 16))
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 12), 0)
				d.DTWrite32(
					(fp + 76),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 96)) + 12)))))))
				d.DTWrite32(
					(fp + 16),
					(uint32(((int32(d.DTRead32((fp + 36)))) + 3600))))
				d.DTWrite32((fp + 24), (fp + 232))
				d.DTWrite32((fp + 0), (fp + 112))
				v7 = (uint32(((int32(d.DTRead32((fp + 36)))) + 3600)))
				bb = 1
			}
		case 1:
			{
				if ((int32(d.DTRead32(v7))) == 1) &&
					((int32(d.DTRead32((v7 + 116)))) != 99) {
					bb = 4
				} else {
					bb = 5
				}
			}
		case 2:
			{
				if (int32(d.DTRead32((fp + 12)))) < 20 {
					bb = 1
				} else {
					bb = 3
				}
			}
		case 3:
			{
				if (int32(d.DTRead32((fp + 4)))) > 0 {
					bb = 30
				} else {
					bb = 31
				}
			}
		case 4:
			{
				v8 = ((int32(d.DTRead32((fp + 52)))) + (int32(d.DTRead32((v7 + 124)))))
				v9 = ((int32(d.DTRead32((fp + 28)))) + (int32(d.DTRead32((v7 + 128)))))
				d.DTWrite8((fp + 35), 0)
				v10 = (v8 + (int32(d.DTRead32((fp + 64)))))
				d.DTWrite8((fp + 34), 0)
				d.DTWrite32(
					(fp + 20),
					(uint32((v9 + (int32(d.DTRead32((fp + 76))))))))
				d.DTWrite32((fp + 8), d.DTRead32((fp + 72)))
				d.DTWrite32((fp + 48), (uint32(v9)))
				if v9 < (v9 + (int32(d.DTRead32((fp + 76))))) {
					bb = 6
				} else {
					bb = 7
				}
			}
		case 5:
			{
				v7 = (v7 + 156)
				d.DTWrite32((fp + 16), v7)
				d.DTWrite32(
					(fp + 12),
					(uint32(((int32(d.DTRead32((fp + 12)))) + 1))))
				bb = 2
			}
		case 6:
			{
				v11 = (uint32((20 * v9)))
				bb = 8
			}
		case 7:
			{
				bb = 5
			}
		case 8:
			{
				v12 = (uint32(v8))
				if v8 < v10 {
					bb = 11
				} else {
					bb = 12
				}
			}
		case 9:
			{
				if (int32(d.DTRead32((fp + 48)))) <
					(int32(d.DTRead32((fp + 20)))) {
					bb = 8
				} else {
					bb = 10
				}
			}
		case 10:
			{
				if (int32((int8(d.DTRead8((fp + 35)))))) == 1 {
					bb = 26
				} else {
					bb = 27
				}
			}
		case 11:
			{
				bb = 13
			}
		case 12:
			{
				v11 = (v11 + 20)
				d.DTWrite32(
					(fp + 48),
					(uint32(((int32(d.DTRead32((fp + 48)))) + 1))))
				bb = 9
			}
		case 13:
			{
				if (int32(d.DTRead32(d.DTRead32((fp + 8))))) != 0 {
					bb = 16
				} else {
					bb = 17
				}
			}
		case 14:
			{
				if (int32(v12)) < (v8 + (int32(d.DTRead32((fp + 64))))) {
					bb = 13
				} else {
					bb = 15
				}
			}
		case 15:
			{
				bb = 12
			}
		case 16:
			{
				if (v11 < 400) && (v12 < 20) {
					bb = 18
				} else {
					bb = 19
				}
			}
		case 17:
			{
				v12 = (v12 + 1)
				d.DTWrite32(
					(fp + 8),
					(d.DTRead32((fp + 8)) + 4))
				v10 = (v8 + (int32(d.DTRead32((fp + 64)))))
				bb = 14
			}
		case 18:
			{
				v13 = (int32((4 * (v11 + v12))))
				if (int32(d.DTRead32((uint32((v13 + v4)))))) !=
					(-(1)) {
					bb = 20
				} else {
					bb = 21
				}
			}
		case 19:
			{
				bb = 17
			}
		case 20:
			{
				v14 = (int32(d.DTRead32((uint32(((v13 + v4) + 3200))))))
				if (v14 == (-(1))) || (v14 == v5) {
					bb = 22
				} else {
					bb = 23
				}
			}
		case 21:
			{
				bb = 19
			}
		case 22:
			{
				d.DTWrite8((fp + 35), 1)
				if (v12 == (uint32((int32(d.DTRead32((fp + 44))))))) &&
					((int32(d.DTRead32((fp + 48)))) ==
						(int32(d.DTRead32((fp + 56))))) {
					bb = 24
				} else {
					bb = 25
				}
			}
		case 23:
			{
				bb = 21
			}
		case 24:
			{
				d.DTWrite8((fp + 34), 1)
				bb = 25
			}
		case 25:
			{
				bb = 23
			}
		case 26:
			{
				d.DTWrite32(
					d.DTRead32((fp + 0)),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				d.DTWrite32(
					(fp + 4),
					(uint32(((int32(d.DTRead32((fp + 4)))) + 1))))
				d.DTWrite32(
					(fp + 0),
					(d.DTRead32((fp + 0)) + 4))
				bb = 27
			}
		case 27:
			{
				if (int32((int8(d.DTRead8((fp + 34)))))) == 1 {
					bb = 28
				} else {
					bb = 29
				}
			}
		case 28:
			{
				{
					a0 := (func() uint32 {

						t1 := d.DTRead32((fp + 24))
						d.DTWrite32((fp + 24), (t1 + 4))
						return uint32(t1)
					}())
					a1 := (uint32((int32(d.DTRead32((fp + 12))))))
					d.DTWrite32(a0, a1)
				}
				bb = 29
			}
		case 29:
			{
				v7 = d.DTRead32((fp + 16))
				bb = 7
			}
		case 30:
			{
				v15 = 0
				v16 = 9999
				d.DTWrite32((fp + 0), 0)
				v17 = (fp + 112)
				bb = 32
			}
		case 31:
			{
				v58 = (uint32(((int32(d.DTRead32((fp + 36)))) + 3600)))
				v59 = 0
				v60 = 0
				v61 = (fp + 112)
				bb = 149
			}
		case 32:
			{
				v18 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 36)))) + (156 * (int32(d.DTRead32(v17))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v19 = (int32(((((int64((uint32(((uint64(v18)) >> 32))))) ^ v18) - (int64((uint32(((uint64(v18)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 36)))) + (156 * (int32(d.DTRead32(v17))))) + 3728)))))) - (int32(d.DTRead32((fp + 56)))))))))))
				if v19 < v16 {
					bb = 35
				} else {
					bb = 36
				}
			}
		case 33:
			{
				if v15 < (int32(d.DTRead32((fp + 4)))) {
					bb = 32
				} else {
					bb = 34
				}
			}
		case 34:
			{
				v20 = d.DTRead32((fp + 72))
				v21 = 0
				d.DTWrite32((fp + 16), 0)
				d.DTWrite32(
					(fp + 60),
					(uint32((int32(d.DTRead32(((fp + 112) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				v22 = (((int32(d.DTRead32((fp + 36)))) + (156 * (int32(d.DTRead32((fp + 60)))))) + 3600)
				d.DTWrite32(
					(fp + 36),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 36)))) + (156 * (int32(d.DTRead32((fp + 60)))))) + 3724)))))))))
				v23 = ((int32(d.DTRead32((fp + 36)))) + (int32(d.DTRead32((fp + 52)))))
				d.DTWrite32(
					(fp + 48),
					(uint32((int32(d.DTRead32((uint32((v22 + 128)))))))))
				v24 = ((int32(d.DTRead32((fp + 28)))) + (int32(d.DTRead32((fp + 48)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((((int32(d.DTRead32((fp + 36)))) + (int32(d.DTRead32((fp + 52))))) + (int32(d.DTRead32((fp + 64))))))))
				v25 = (((int32(d.DTRead32((fp + 28)))) + (int32(d.DTRead32((fp + 48))))) + (int32(d.DTRead32((fp + 76)))))
				if ((int32(d.DTRead32((fp + 28)))) + (int32(d.DTRead32((fp + 48))))) <
					v25 {
					bb = 37
				} else {
					bb = 38
				}
			}
		case 35:
			{
				v16 = v19
				d.DTWrite32((fp + 0), (uint32(v15)))
				bb = 36
			}
		case 36:
			{
				v15 = (v15 + 1)
				v17 = (v17 + 4)
				bb = 33
			}
		case 37:
			{
				v26 = (uint32((20 * v24)))
				d.DTWrite32((fp + 24), (uint32((v25 - v24))))
				bb = 39
			}
		case 38:
			{
				d.DTWrite32((fp + 8), 9999)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 12), 0)
				if v21 > 0 {
					bb = 58
				} else {
					bb = 59
				}
			}
		case 39:
			{
				if 1 != 0 {
					bb = 40
				} else {
					bb = 41
				}
			}
		case 40:
			{
				if v23 < (int32(d.DTRead32((fp + 0)))) {
					bb = 42
				} else {
					bb = 43
				}
			}
		case 41:
			{
				d.DTWrite32((fp + 16), (uint32(v21)))
				bb = 38
			}
		case 42:
			{
				v27 = ((fp + 332) + ((uint32(v21)) * 4))
				bb = 44
			}
		case 43:
			{
				v26 = (v26 + 20)
				if !(func() int32 {

					t2 := ((int32(d.DTRead32((fp + 24)))) - 1)
					d.DTWrite32((fp + 24), (uint32(t2)))
					return int32(t2)
				}() != 0) {
					bb = 55
				} else {
					bb = 56
				}
			}
		case 44:
			{
				if (int32(d.DTRead32(v20))) != 0 {
					bb = 47
				} else {
					bb = 48
				}
			}
		case 45:
			{
				if v23 < (int32(d.DTRead32((fp + 0)))) {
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
				if (v26 < 400) && ((uint32(v23)) < 20) {
					bb = 49
				} else {
					bb = 50
				}
			}
		case 48:
			{
				v20 = (v20 + 4)
				v23 = (v23 + 1)
				bb = 45
			}
		case 49:
			{
				v28 = ((uint32(v23)) + v26)
				if (int32(d.DTRead32(
					((uint32((int32(d.DTRead32((fp + 40)))))) + (4 * ((uint32(v23)) + v26)))))) !=
					(-(1)) {
					bb = 51
				} else {
					bb = 52
				}
			}
		case 50:
			{
				bb = 48
			}
		case 51:
			{
				v29 = (int32(d.DTRead32(
					(((uint32((int32(d.DTRead32((fp + 40)))))) + (4 * v28)) + 3200))))
				if (v29 == (-(1))) ||
					(v29 == (int32(d.DTRead32((fp + 80))))) {
					bb = 53
				} else {
					bb = 54
				}
			}
		case 52:
			{
				bb = 50
			}
		case 53:
			{
				d.DTWrite32(v27, v28)
				v21 = (v21 + 1)
				v27 = (v27 + 4)
				bb = 54
			}
		case 54:
			{
				bb = 52
			}
		case 55:
			{
				bb = 41
			}
		case 56:
			{
				v23 = ((int32(d.DTRead32((fp + 36)))) + (int32(d.DTRead32((fp + 52)))))
				bb = 39
			}
		case 57:
			{
				bb = 56
			}
		case 58:
			{
				d.DTWrite32((fp + 20), (fp + 332))
				bb = 60
			}
		case 59:
			{
				v36 = (int32(d.DTRead32((fp + 40))))
				v37 = d.DTRead32((fp + 72))
				d.DTWrite32(
					(fp + 20),
					(uint32((int32(d.DTRead32(((fp + 332) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				d.DTWrite32(
					(fp + 16),
					(uint32(DTCremI32((int32(d.DTRead32((fp + 20)))), 20))))
				v38 = ((int32(d.DTRead32((fp + 52)))) + DTCremI32((int32(d.DTRead32((fp + 20)))), 20))
				d.DTWrite32(
					(fp + 44),
					(uint32(DTCdivI32((int32(d.DTRead32((fp + 20)))), 20))))
				v39 = ((int32(d.DTRead32((fp + 28)))) + DTCdivI32((int32(d.DTRead32((fp + 20)))), 20))
				d.DTWrite32((fp + 52), (uint32(v38)))
				v40 = (v38 + (int32(d.DTRead32((fp + 64)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((v38 + (int32(d.DTRead32((fp + 64))))))))
				if v39 < (v39 + (int32(d.DTRead32((fp + 76))))) {
					bb = 68
				} else {
					bb = 69
				}
			}
		case 60:
			{
				v30 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					(-(20)))
				v31 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 36)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					20)))))
				v32 = (uint32(dt16130_abs((v30 + (int32(d.DTRead32((fp + 48))))))))
				v33 = dt16130_abs((int32((v31 - v32))))
				v34 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					20))) + dt16130_abs(((int32(d.DTRead32((fp + 56)))) + v30))))) + (6 * (v32 + v31)))))
				if v34 >= (int32(d.DTRead32((fp + 8)))) {
					bb = 63
				} else {
					bb = 65
				}
			}
		case 61:
			{
				if v35 {
					bb = 60
				} else {
					bb = 62
				}
			}
		case 62:
			{
				bb = 59
			}
		case 63:
			{
				if (v34 == (int32(d.DTRead32((fp + 8))))) &&
					(v33 < (int32(d.DTRead32((fp + 4))))) {
					bb = 66
				} else {
					bb = 67
				}
			}
		case 64:
			{
				v35 = (func() int32 {

					t3 := ((int32(d.DTRead32((fp + 12)))) + 1)
					d.DTWrite32((fp + 12), (uint32(t3)))
					return int32(t3)
				}() < (int32(d.DTRead32((fp + 16)))))
				d.DTWrite32(
					(fp + 20),
					(d.DTRead32((fp + 20)) + 4))
				bb = 61
			}
		case 65:
			{
				d.DTWrite32((fp + 8), (uint32(v34)))
				d.DTWrite32((fp + 4), (uint32(v33)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 64
			}
		case 66:
			{
				d.DTWrite32((fp + 4), (uint32(v33)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 67
			}
		case 67:
			{
				bb = 64
			}
		case 68:
			{
				v41 = (uint32((20 * v39)))
				d.DTWrite32(
					(fp + 24),
					(uint32((int32(d.DTRead32((fp + 76)))))))
				bb = 70
			}
		case 69:
			{
				d.DTWrite32((uint32((v36 + 7400))), 0)
				v44 = ((int32(d.DTRead32((fp + 28)))) & 15)
				d.DTWrite32((fp + 28), (uint32(v44)))
				d.DTWrite32((fp + 60), (uint32((16 * v44))))
				d.DTWrite32((fp + 8), d.DTRead32((fp + 72)))
				v45 = (v38 + (int32(d.DTRead32((fp + 64)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((v38 + (int32(d.DTRead32((fp + 64))))))))
				if v39 < (v39 + (int32(d.DTRead32((fp + 76))))) {
					bb = 84
				} else {
					bb = 85
				}
			}
		case 70:
			{
				v42 = (uint32(v38))
				if v38 < v40 {
					bb = 73
				} else {
					bb = 74
				}
			}
		case 71:
			{
				if (int32(d.DTRead32((fp + 24)))) != 0 {
					bb = 70
				} else {
					bb = 72
				}
			}
		case 72:
			{
				bb = 69
			}
		case 73:
			{
				bb = 75
			}
		case 74:
			{
				v41 = (v41 + 20)
				d.DTWrite32(
					(fp + 24),
					(uint32(((int32(d.DTRead32((fp + 24)))) - 1))))
				bb = 71
			}
		case 75:
			{
				if (int32(d.DTRead32(v37))) != 0 {
					bb = 78
				} else {
					bb = 79
				}
			}
		case 76:
			{
				if (int32(v42)) < (int32(d.DTRead32((fp + 0)))) {
					bb = 75
				} else {
					bb = 77
				}
			}
		case 77:
			{
				v36 = (int32(d.DTRead32((fp + 40))))
				v38 = (int32(d.DTRead32((fp + 52))))
				bb = 74
			}
		case 78:
			{
				if (v41 < 400) && (v42 < 20) {
					bb = 80
				} else {
					bb = 81
				}
			}
		case 79:
			{
				v40 = (int32(d.DTRead32((fp + 0))))
				v37 = (v37 + 4)
				v42 = (v42 + 1)
				bb = 76
			}
		case 80:
			{
				v43 = (int32(d.DTRead32(
					(((uint32((int32(d.DTRead32((fp + 40)))))) + (4 * (v41 + v42))) + 3200))))
				if (v43 != (-(1))) &&
					((v43 - 5) == (int32(d.DTRead32((fp + 60))))) {
					bb = 82
				} else {
					bb = 83
				}
			}
		case 81:
			{
				bb = 79
			}
		case 82:
			{
				d.DTWrite32((fp + 28), (uint32((int32(d.DTRead32(v37))))))
				bb = 83
			}
		case 83:
			{
				bb = 81
			}
		case 84:
			{
				v46 = (uint32((20 * v39)))
				d.DTWrite32(
					(fp + 24),
					(uint32((int32(d.DTRead32((fp + 76)))))))
				bb = 86
			}
		case 85:
			{
				if v44 != 15 {
					bb = 102
				} else {
					bb = 103
				}
			}
		case 86:
			{
				v47 = (uint32(v38))
				if v38 < v45 {
					bb = 89
				} else {
					bb = 90
				}
			}
		case 87:
			{
				if (int32(d.DTRead32((fp + 24)))) != 0 {
					bb = 86
				} else {
					bb = 88
				}
			}
		case 88:
			{
				v44 = (int32(d.DTRead32((fp + 28))))
				bb = 85
			}
		case 89:
			{
				bb = 91
			}
		case 90:
			{
				v46 = (v46 + 20)
				d.DTWrite32(
					(fp + 24),
					(uint32(((int32(d.DTRead32((fp + 24)))) - 1))))
				bb = 87
			}
		case 91:
			{
				if ((((int32(d.DTRead32((fp + 60)))) &
					(int32(d.DTRead32(d.DTRead32((fp + 8)))))) !=
					0) &&
					(v46 < 400)) &&
					(v47 < 20) {
					bb = 94
				} else {
					bb = 95
				}
			}
		case 92:
			{
				if (int32(v47)) < (int32(d.DTRead32((fp + 0)))) {
					bb = 91
				} else {
					bb = 93
				}
			}
		case 93:
			{
				v38 = (int32(d.DTRead32((fp + 52))))
				bb = 90
			}
		case 94:
			{
				v48 = (v46 + v47)
				if (v46 + v47) !=
					(uint32((int32(d.DTRead32((fp + 20)))))) {
					bb = 96
				} else {
					bb = 97
				}
			}
		case 95:
			{
				v45 = (int32(d.DTRead32((fp + 0))))
				v47 = (v47 + 1)
				d.DTWrite32(
					(fp + 8),
					(d.DTRead32((fp + 8)) + 4))
				bb = 92
			}
		case 96:
			{
				v49 = (int32(d.DTRead32(
					(((uint32(v36)) + (4 * v48)) + 3200))))
				v50 = (0 != 0)
				d.DTWrite32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((uint32((v36 + 7400)))))))) + 6800))),
					(uint32((int32((v48 + 400))))))
				if v49 != (-(1)) {
					bb = 98
				} else {
					bb = 99
				}
			}
		case 97:
			{
				bb = 95
			}
		case 98:
			{
				v50 = (v49 >= 5)
				bb = 99
			}
		case 99:
			{
				d.DTWrite32(
					(uint32((v36 + 7400))),
					(uint32(((int32(d.DTRead32((uint32((v36 + 7400)))))) + 1))))
				if v50 {
					bb = 100
				} else {
					bb = 101
				}
			}
		case 100:
			{
				d.DTInvoke(0x10009c80, DTContext{This: uint32(this), A2: int32((int32(d.DTRead32((fp + 80))))), A3: int32((v49 - 5)), A4: int32(63)})
				bb = 101
			}
		case 101:
			{
				bb = 97
			}
		case 102:
			{
				t4 := v44
				switch t4 {
				case 1:
					bb = 105
				case 2:
					bb = 106
				case 4:
					bb = 107
				case 8:
					bb = 108
				default:
					bb = 109
				}
			}
		case 103:
			{
				v51 = (int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (4 * (int32(d.DTRead32((fp + 20)))))) + 1600))))))
				if v51 == (-(1)) {
					bb = 117
				} else {
					bb = 118
				}
			}
		case 104:
			{
				bb = 115
			}
		case 105:
			{
				v51 = 0
				bb = 104
			}
		case 106:
			{
				v51 = 1
				bb = 104
			}
		case 107:
			{
				v51 = 2
				bb = 104
			}
		case 108:
			{
				v51 = 3
				bb = 104
			}
		case 109:
			{
				v51 = (int32(d.DTRead32((fp + 88))))
				bb = 104
			}
		case 110:
			{
				bb = 106
			}
		case 111:
			{
				bb = 107
			}
		case 112:
			{
				bb = 108
			}
		case 113:
			{
				bb = 109
			}
		case 114:
			{
				bb = 104
			}
		case 115:
			{
				v56 = (int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (4 * (int32(d.DTRead32((fp + 20)))))) + 1600))))))
				if v56 == (-(1)) {
					bb = 139
				} else {
					bb = 140
				}
			}
		case 116:
			{
				bb = 103
			}
		case 117:
			{
				v51 = (int32(d.DTRead32((fp + 84))))
				bb = 118
			}
		case 118:
			{
				v52 = ((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44)))))
				v53 = ((int32(d.DTRead32((fp + 36)))) - (int32(d.DTRead32((fp + 16)))))
				v54 = dt16130_abs(((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44))))))
				v55 = dt16130_abs(((int32(d.DTRead32((fp + 36)))) - (int32(d.DTRead32((fp + 16))))))
				if v55 == v54 {
					bb = 119
				} else {
					bb = 121
				}
			}
		case 119:
			{
				if !(v51 != 0) {
					bb = 122
				} else {
					bb = 123
				}
			}
		case 120:
			{
				if v53 >= 0 {
					v51 = 1
				} else {
					v51 = 3
				}
				bb = 115
			}
		case 121:
			{
				if v55 < v54 {
					bb = 145
				} else {
					bb = 146
				}
			}
		case 122:
			{
				if v52 > 0 {
					bb = 124
				} else {
					bb = 125
				}
			}
		case 123:
			{
				if v51 == 1 {
					bb = 127
				} else {
					bb = 128
				}
			}
		case 124:
			{
				v51 = (int32((int32((((uint32(v51)) & 0xFFFFFF00) |
					((uint32((uint8((uint8(dt16130_bool(v53 >= 0))))))) << 0))))))
				v51 = (((v51 - 1) & 2) + 1)
				bb = 125
			}
		case 125:
			{
				bb = 115
			}
		case 126:
			{
				bb = 123
			}
		case 127:
			{
				if v53 < 0 {
					bb = 129
				} else {
					bb = 130
				}
			}
		case 128:
			{
				if v51 != 2 {
					bb = 132
				} else {
					bb = 133
				}
			}
		case 129:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 130
			}
		case 130:
			{
				bb = 115
			}
		case 131:
			{
				bb = 128
			}
		case 132:
			{
				if (v51 == 3) && (v53 > 0) {
					bb = 134
				} else {
					bb = 135
				}
			}
		case 133:
			{
				if v52 >= 0 {
					bb = 137
				} else {
					bb = 138
				}
			}
		case 134:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 135
			}
		case 135:
			{
				bb = 115
			}
		case 136:
			{
				bb = 133
			}
		case 137:
			{
				bb = 115
			}
		case 138:
			{
				bb = 120
			}
		case 139:
			{
				v56 = (int32(d.DTRead32((fp + 84))))
				bb = 140
			}
		case 140:
			{
				if v51 == v56 {
					bb = 141
				} else {
					bb = 142
				}
			}
		case 141:
			{
				v51 = (-(1))
				bb = 142
			}
		case 142:
			{
				v57 = d.DTRead32((fp + 68))
				d.DTWrite32(
					(d.DTRead32((fp + 68)) + 1544),
					(uint32((int32(d.DTRead32((fp + 16)))))))
				d.DTWrite32((d.DTRead32((fp + 68)) + 1540), 2)
				d.DTWrite32(
					(d.DTRead32((fp + 68)) + 1548),
					(uint32((int32(d.DTRead32((fp + 44)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 68)) + 1552),
					(uint32((int32(d.DTRead32((fp + 20)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 68)) + 1556),
					(uint32(v51)))
				bb = 143
			}
		case 143:
			{
				d.DTWrite32(
					(v57 + 1468),
					(uint32((int32(d.DTRead32((fp + 80)))))))
				v76 = (int32(d.DTRead32((v57 + 2072))))
				d.DTWrite32((v57 + 1472), 2)
				d.DTWrite32((v57 + 1464), 1)
				d.DTWrite32((v57 + 1476), 8)
				d.DTWrite32((v57 + 1500), (uint32((dt16130_bool(v76 > 0)))))
				d.DTWrite8(a2, uint8(dt16130_bool(v76 > 0)))
				return 0
			}
		case 144:
			{
				bb = 138
			}
		case 145:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 115
			}
		case 146:
			{
				bb = 120
			}
		case 147:
			{
				bb = 146
			}
		case 148:
			{
				bb = 31
			}
		case 149:
			{
				if ((int32(d.DTRead32(v58))) == 1) &&
					((int32(d.DTRead32((v58 + 116)))) != 99) {
					bb = 152
				} else {
					bb = 153
				}
			}
		case 150:
			{
				if v60 < 20 {
					bb = 149
				} else {
					bb = 151
				}
			}
		case 151:
			{
				d.DTWrite32((fp + 4), (uint32(v59)))
				v62 = 0
				v63 = 9999
				d.DTWrite32((fp + 0), 0)
				if (int32(d.DTRead32((fp + 4)))) > 0 {
					bb = 154
				} else {
					bb = 155
				}
			}
		case 152:
			{
				d.DTWrite32(v61, (uint32(v60)))
				v59 = (v59 + 1)
				v61 = (v61 + 4)
				bb = 153
			}
		case 153:
			{
				v58 = (v58 + 156)
				v60 = (v60 + 1)
				bb = 150
			}
		case 154:
			{
				v64 = (fp + 112)
				bb = 156
			}
		case 155:
			{
				v67 = (int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 36)))) + (156 * (int32(d.DTRead32(((fp + 112) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))) + 3728))))))
				d.DTWrite32(
					(fp + 36),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 36)))) + (156 * (int32(d.DTRead32(
							((fp + 112) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))) + 3724)))))))))
				v68 = 0
				v69 = (int32(d.DTRead32((uint32(((int32(d.DTRead32((fp + 40)))) + 6440))))))
				d.DTWrite32((fp + 16), 0)
				if v69 > 0 {
					bb = 161
				} else {
					bb = 162
				}
			}
		case 156:
			{
				v65 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 36)))) + (156 * (int32(d.DTRead32(v64))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v66 = (int32(((((int64((uint32(((uint64(v65)) >> 32))))) ^ v65) - (int64((uint32(((uint64(v65)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 36)))) + (156 * (int32(d.DTRead32(v64))))) + 3728)))))) - (int32(d.DTRead32((fp + 56)))))))))))
				if v66 < v63 {
					bb = 159
				} else {
					bb = 160
				}
			}
		case 157:
			{
				if v62 < (int32(d.DTRead32((fp + 4)))) {
					bb = 156
				} else {
					bb = 158
				}
			}
		case 158:
			{
				bb = 155
			}
		case 159:
			{
				v63 = v66
				d.DTWrite32((fp + 0), (uint32(v62)))
				bb = 160
			}
		case 160:
			{
				v62 = (v62 + 1)
				v64 = (v64 + 4)
				bb = 157
			}
		case 161:
			{
				d.DTMemcpy(
					(fp + 332),
					d.DTRead32((fp + 88)),
					(uint32((4 * v69))))
				v68 = v69
				d.DTWrite32((fp + 16), (uint32(v69)))
				bb = 162
			}
		case 162:
			{
				d.DTWrite32((fp + 8), 9999)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 12), 0)
				if v68 > 0 {
					bb = 163
				} else {
					bb = 164
				}
			}
		case 163:
			{
				d.DTWrite32((fp + 28), (fp + 332))
				bb = 165
			}
		case 164:
			{
				v75 = (int32(d.DTRead32(((fp + 332) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4)))))
				d.DTWrite32((d.DTRead32((fp + 68)) + 1540), 2)
				d.DTWrite32(
					(d.DTRead32((fp + 68)) + 1552),
					(uint32(v75)))
				d.DTWrite32(
					(d.DTRead32((fp + 68)) + 1556),
					(uint32(4294967295)))
				d.DTWrite32(
					(d.DTRead32((fp + 68)) + 1544),
					(uint32(DTCremI32(v75, 20))))
				d.DTWrite32(
					(d.DTRead32((fp + 68)) + 1548),
					(uint32(DTCdivI32(v75, 20))))
				v57 = d.DTRead32((fp + 68))
				bb = 143
			}
		case 165:
			{
				v70 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 36)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 28))))),
					20)))))
				v71 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 28))))),
					(-(20)))
				v72 = (uint32(dt16130_abs((v71 + v67))))
				v73 = dt16130_abs((int32((v70 - v72))))
				v74 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 28))))),
					20))) + dt16130_abs((v71 + (int32(d.DTRead32((fp + 56))))))))) + (6 * (v72 + v70)))))
				if v74 >= (int32(d.DTRead32((fp + 8)))) {
					bb = 168
				} else {
					bb = 170
				}
			}
		case 166:
			{
				if v35 {
					bb = 165
				} else {
					bb = 167
				}
			}
		case 167:
			{
				bb = 164
			}
		case 168:
			{
				if (v74 == (int32(d.DTRead32((fp + 8))))) &&
					(v73 < (int32(d.DTRead32((fp + 4))))) {
					bb = 171
				} else {
					bb = 172
				}
			}
		case 169:
			{
				v35 = (func() int32 {

					t5 := ((int32(d.DTRead32((fp + 12)))) + 1)
					d.DTWrite32((fp + 12), (uint32(t5)))
					return int32(t5)
				}() < (int32(d.DTRead32((fp + 16)))))
				d.DTWrite32(
					(fp + 28),
					(d.DTRead32((fp + 28)) + 4))
				bb = 166
			}
		case 170:
			{
				d.DTWrite32((fp + 8), (uint32(v74)))
				d.DTWrite32((fp + 4), (uint32(v73)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 169
			}
		case 171:
			{
				d.DTWrite32((fp + 4), (uint32(v73)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 172
			}
		case 172:
			{
				bb = 169
			}
		case 173:
			{
				return 0
			}
		default:
			panic("unreachable")
		}
	}

}

func (d *DTRuntime) DT16130_f_1001e560(this uint32, a2 uint32) int32 {
	fp := d.DTEnter(1936)
	r := d.DT16130_f_1001e560_body(fp, this, a2)
	d.DTLeave(1936)
	return r
}

func (d *DTRuntime) DT16130_f_1001e560_body(fp uint32, this uint32, a2 uint32) int32 {

	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	var v7 uint32 = 0
	var v8 int32 = 0
	var v9 int32 = 0
	var v10 int32 = 0
	var v11 uint32 = 0
	var v12 uint32 = 0
	var v13 int32 = 0
	var v14 int32 = 0
	var v15 int32 = 0
	var v16 int32 = 0
	var v17 uint32 = 0
	var v18 int64 = 0
	var v19 int32 = 0
	var v20 uint32 = 0
	var v21 int32 = 0
	var v22 int32 = 0
	var v23 int32 = 0
	var v24 int32 = 0
	var v25 int32 = 0
	var v26 uint32 = 0
	var v27 uint32 = 0
	var v28 uint32 = 0
	var v29 int32 = 0
	var v30 int32 = 0
	var v31 uint32 = 0
	var v32 uint32 = 0
	var v33 int32 = 0
	var v34 int32 = 0
	var v35 bool = false
	var v36 int32 = 0
	var v37 uint32 = 0
	var v38 int32 = 0
	var v39 int32 = 0
	var v40 int32 = 0
	var v41 uint32 = 0
	var v42 uint32 = 0
	var v43 int32 = 0
	var v44 int32 = 0
	var v45 int32 = 0
	var v46 uint32 = 0
	var v47 uint32 = 0
	var v48 uint32 = 0
	var v49 int32 = 0
	var v50 bool = false
	var v51 int32 = 0
	var v52 int32 = 0
	var v53 int32 = 0
	var v54 int32 = 0
	var v55 int32 = 0
	var v56 int32 = 0
	var v57 uint32 = 0
	var v58 uint32 = 0
	var v59 int32 = 0
	var v60 int32 = 0
	var v61 uint32 = 0
	var v62 int32 = 0
	var v63 int32 = 0
	var v64 uint32 = 0
	var v65 int64 = 0
	var v66 int32 = 0
	var v67 int32 = 0
	var v68 int32 = 0
	var v69 int32 = 0
	var v70 uint32 = 0
	var v71 int32 = 0
	var v72 uint32 = 0
	var v73 int32 = 0
	var v74 int32 = 0
	var v75 int32 = 0
	var v76 int32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v3 = (uint32((int32(d.DTRead32(d.DTRead32(this))))))
				v4 = (int32(d.DTRead32((v3 + 20))))
				d.DTWrite32(
					(fp + 72),
					(uint32((int32(d.DTRead32((v3 + 28)))))))
				v5 = (int32(d.DTRead32((d.DTRead32((fp + 72)) + 1388))))
				d.DTWrite32((fp + 92), (uint32((v4 + 4840))))
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32((v3 + 12)))))))
				d.DTWrite32((fp + 52), (uint32(v4)))
				d.DTWrite32((fp + 84), (uint32(v5)))
				v6 = (uint32(((int32(d.DTRead32((fp + 40)))) + (716 * v5))))
				d.DTWrite32(
					(fp + 44),
					(uint32((int32(d.DTRead32((v6 + 380)))))))
				d.DTWrite32(
					(fp + 60),
					(uint32((int32(d.DTRead32((v6 + 384)))))))
				d.DTWrite32(
					(fp + 88),
					(uint32((int32(d.DTRead32((v6 + 388)))))))
				d.DTInvoke(0x100064e0, DTContext{This: uint32(this), A2: int32((fp + 216)), A3: int32((int32((fp + 104)))), A4: int32((int32(d.DTRead32((d.DTRead32((fp + 72)) + 1384))))), A5: int32(v5), A6: 0})
				d.DTInvoke(0x10006940, DTContext{This: uint32(this), A2: int32((fp + 100)), A3: int32(0), A4: int32(0), A5: int32(3), A6: 1})
				d.DTWrite32(
					(fp + 56),
					(uint32((int32(d.DTRead32(d.DTRead32((fp + 100))))))))
				d.DTWrite32(
					(fp + 24),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 4)))))))
				d.DTWrite32(
					(fp + 68),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 8)))))))
				d.DTWrite32(
					(fp + 76),
					(d.DTRead32((fp + 100)) + 16))
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 12), 0)
				d.DTWrite32(
					(fp + 80),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 12)))))))
				d.DTWrite32(
					(fp + 16),
					(uint32(((int32(d.DTRead32((fp + 40)))) + 3600))))
				d.DTWrite32((fp + 32), (fp + 236))
				d.DTWrite32((fp + 0), (fp + 116))
				v7 = (uint32(((int32(d.DTRead32((fp + 40)))) + 3600)))
				bb = 1
			}
		case 1:
			{
				if ((int32(d.DTRead32(v7))) == 1) &&
					((int32(d.DTRead32((v7 + 116)))) != 99) {
					bb = 4
				} else {
					bb = 5
				}
			}
		case 2:
			{
				if (int32(d.DTRead32((fp + 12)))) < 20 {
					bb = 1
				} else {
					bb = 3
				}
			}
		case 3:
			{
				if (int32(d.DTRead32((fp + 4)))) > 0 {
					bb = 30
				} else {
					bb = 31
				}
			}
		case 4:
			{
				v8 = ((int32(d.DTRead32((fp + 56)))) + (int32(d.DTRead32((v7 + 124)))))
				v9 = ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((v7 + 128)))))
				d.DTWrite8((fp + 39), 0)
				v10 = (v8 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite8((fp + 31), 0)
				d.DTWrite32(
					(fp + 20),
					(uint32((v9 + (int32(d.DTRead32((fp + 80))))))))
				d.DTWrite32((fp + 8), d.DTRead32((fp + 76)))
				d.DTWrite32((fp + 48), (uint32(v9)))
				if v9 < (v9 + (int32(d.DTRead32((fp + 80))))) {
					bb = 6
				} else {
					bb = 7
				}
			}
		case 5:
			{
				v7 = (v7 + 156)
				d.DTWrite32((fp + 16), v7)
				d.DTWrite32(
					(fp + 12),
					(uint32(((int32(d.DTRead32((fp + 12)))) + 1))))
				bb = 2
			}
		case 6:
			{
				v11 = (uint32((20 * v9)))
				bb = 8
			}
		case 7:
			{
				bb = 5
			}
		case 8:
			{
				v12 = (uint32(v8))
				if v8 < v10 {
					bb = 11
				} else {
					bb = 12
				}
			}
		case 9:
			{
				if (int32(d.DTRead32((fp + 48)))) <
					(int32(d.DTRead32((fp + 20)))) {
					bb = 8
				} else {
					bb = 10
				}
			}
		case 10:
			{
				if (int32((int8(d.DTRead8((fp + 39)))))) == 1 {
					bb = 26
				} else {
					bb = 27
				}
			}
		case 11:
			{
				bb = 13
			}
		case 12:
			{
				v11 = (v11 + 20)
				d.DTWrite32(
					(fp + 48),
					(uint32(((int32(d.DTRead32((fp + 48)))) + 1))))
				bb = 9
			}
		case 13:
			{
				if (int32(d.DTRead32(d.DTRead32((fp + 8))))) != 0 {
					bb = 16
				} else {
					bb = 17
				}
			}
		case 14:
			{
				if (int32(v12)) < (v8 + (int32(d.DTRead32((fp + 68))))) {
					bb = 13
				} else {
					bb = 15
				}
			}
		case 15:
			{
				bb = 12
			}
		case 16:
			{
				if (v11 < 400) && (v12 < 20) {
					bb = 18
				} else {
					bb = 19
				}
			}
		case 17:
			{
				v12 = (v12 + 1)
				d.DTWrite32(
					(fp + 8),
					(d.DTRead32((fp + 8)) + 4))
				v10 = (v8 + (int32(d.DTRead32((fp + 68)))))
				bb = 14
			}
		case 18:
			{
				v13 = (int32((4 * (v11 + v12))))
				if (int32(d.DTRead32((uint32((v13 + v4)))))) !=
					(-(1)) {
					bb = 20
				} else {
					bb = 21
				}
			}
		case 19:
			{
				bb = 17
			}
		case 20:
			{
				v14 = (int32(d.DTRead32((uint32(((v13 + v4) + 3200))))))
				if (v14 == (-(1))) || (v14 == v5) {
					bb = 22
				} else {
					bb = 23
				}
			}
		case 21:
			{
				bb = 19
			}
		case 22:
			{
				d.DTWrite8((fp + 39), 1)
				if (v12 == (uint32((int32(d.DTRead32((fp + 44))))))) &&
					((int32(d.DTRead32((fp + 48)))) ==
						(int32(d.DTRead32((fp + 60))))) {
					bb = 24
				} else {
					bb = 25
				}
			}
		case 23:
			{
				bb = 21
			}
		case 24:
			{
				d.DTWrite8((fp + 31), 1)
				bb = 25
			}
		case 25:
			{
				bb = 23
			}
		case 26:
			{
				d.DTWrite32(
					d.DTRead32((fp + 0)),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				d.DTWrite32(
					(fp + 4),
					(uint32(((int32(d.DTRead32((fp + 4)))) + 1))))
				d.DTWrite32(
					(fp + 0),
					(d.DTRead32((fp + 0)) + 4))
				bb = 27
			}
		case 27:
			{
				if (int32((int8(d.DTRead8((fp + 31)))))) == 1 {
					bb = 28
				} else {
					bb = 29
				}
			}
		case 28:
			{
				{
					a0 := (func() uint32 {

						t1 := d.DTRead32((fp + 32))
						d.DTWrite32((fp + 32), (t1 + 4))
						return uint32(t1)
					}())
					a1 := (uint32((int32(d.DTRead32((fp + 12))))))
					d.DTWrite32(a0, a1)
				}
				bb = 29
			}
		case 29:
			{
				v7 = d.DTRead32((fp + 16))
				bb = 7
			}
		case 30:
			{
				v15 = 0
				v16 = 9999
				d.DTWrite32((fp + 0), 0)
				v17 = (fp + 116)
				bb = 32
			}
		case 31:
			{
				v58 = (uint32(((int32(d.DTRead32((fp + 40)))) + 3600)))
				v59 = 0
				v60 = 0
				v61 = (fp + 116)
				bb = 151
			}
		case 32:
			{
				v18 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v17))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v19 = (int32(((((int64((uint32(((uint64(v18)) >> 32))))) ^ v18) - (int64((uint32(((uint64(v18)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v17))))) + 3728)))))) - (int32(d.DTRead32((fp + 60)))))))))))
				if v19 < v16 {
					bb = 35
				} else {
					bb = 36
				}
			}
		case 33:
			{
				if v15 < (int32(d.DTRead32((fp + 4)))) {
					bb = 32
				} else {
					bb = 34
				}
			}
		case 34:
			{
				v20 = d.DTRead32((fp + 76))
				v21 = 0
				d.DTWrite32((fp + 16), 0)
				d.DTWrite32(
					(fp + 64),
					(uint32((int32(d.DTRead32(((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				v22 = (((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32((fp + 64)))))) + 3600)
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32((fp + 64)))))) + 3724)))))))))
				v23 = ((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56)))))
				d.DTWrite32(
					(fp + 48),
					(uint32((int32(d.DTRead32((uint32((v22 + 128)))))))))
				v24 = ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56))))) + (int32(d.DTRead32((fp + 68))))))))
				v25 = (((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48))))) + (int32(d.DTRead32((fp + 80)))))
				if ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48))))) <
					v25 {
					bb = 37
				} else {
					bb = 38
				}
			}
		case 35:
			{
				v16 = v19
				d.DTWrite32((fp + 0), (uint32(v15)))
				bb = 36
			}
		case 36:
			{
				v15 = (v15 + 1)
				v17 = (v17 + 4)
				bb = 33
			}
		case 37:
			{
				v26 = (uint32((20 * v24)))
				d.DTWrite32((fp + 32), (uint32((v25 - v24))))
				bb = 39
			}
		case 38:
			{
				d.DTWrite32((fp + 8), 9999)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 12), 0)
				if v21 > 0 {
					bb = 58
				} else {
					bb = 59
				}
			}
		case 39:
			{
				if 1 != 0 {
					bb = 40
				} else {
					bb = 41
				}
			}
		case 40:
			{
				if v23 < (int32(d.DTRead32((fp + 0)))) {
					bb = 42
				} else {
					bb = 43
				}
			}
		case 41:
			{
				d.DTWrite32((fp + 16), (uint32(v21)))
				bb = 38
			}
		case 42:
			{
				v27 = ((fp + 336) + ((uint32(v21)) * 4))
				bb = 44
			}
		case 43:
			{
				v26 = (v26 + 20)
				if !(func() int32 {

					t2 := ((int32(d.DTRead32((fp + 32)))) - 1)
					d.DTWrite32((fp + 32), (uint32(t2)))
					return int32(t2)
				}() != 0) {
					bb = 55
				} else {
					bb = 56
				}
			}
		case 44:
			{
				if (int32(d.DTRead32(v20))) != 0 {
					bb = 47
				} else {
					bb = 48
				}
			}
		case 45:
			{
				if v23 < (int32(d.DTRead32((fp + 0)))) {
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
				if (v26 < 400) && ((uint32(v23)) < 20) {
					bb = 49
				} else {
					bb = 50
				}
			}
		case 48:
			{
				v20 = (v20 + 4)
				v23 = (v23 + 1)
				bb = 45
			}
		case 49:
			{
				v28 = ((uint32(v23)) + v26)
				if (int32(d.DTRead32(
					((uint32((int32(d.DTRead32((fp + 52)))))) + (4 * ((uint32(v23)) + v26)))))) !=
					(-(1)) {
					bb = 51
				} else {
					bb = 52
				}
			}
		case 50:
			{
				bb = 48
			}
		case 51:
			{
				v29 = (int32(d.DTRead32(
					(((uint32((int32(d.DTRead32((fp + 52)))))) + (4 * v28)) + 3200))))
				if (v29 == (-(1))) ||
					(v29 == (int32(d.DTRead32((fp + 84))))) {
					bb = 53
				} else {
					bb = 54
				}
			}
		case 52:
			{
				bb = 50
			}
		case 53:
			{
				d.DTWrite32(v27, v28)
				v21 = (v21 + 1)
				v27 = (v27 + 4)
				bb = 54
			}
		case 54:
			{
				bb = 52
			}
		case 55:
			{
				bb = 41
			}
		case 56:
			{
				v23 = ((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56)))))
				bb = 39
			}
		case 57:
			{
				bb = 56
			}
		case 58:
			{
				d.DTWrite32((fp + 20), (fp + 336))
				bb = 60
			}
		case 59:
			{
				v36 = (int32(d.DTRead32((fp + 52))))
				v37 = d.DTRead32((fp + 76))
				d.DTWrite32(
					(fp + 20),
					(uint32((int32(d.DTRead32(((fp + 336) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				d.DTWrite32(
					(fp + 44),
					(uint32(DTCdivI32((int32(d.DTRead32((fp + 20)))), 20))))
				v38 = ((int32(d.DTRead32((fp + 24)))) + DTCdivI32((int32(d.DTRead32((fp + 20)))), 20))
				v39 = (DTCremI32((int32(d.DTRead32((fp + 20)))), 20) + (int32(d.DTRead32((fp + 56)))))
				d.DTWrite32(
					(fp + 16),
					(uint32(DTCremI32((int32(d.DTRead32((fp + 20)))), 20))))
				d.DTWrite32((fp + 56), (uint32(v39)))
				v40 = (v39 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((v39 + (int32(d.DTRead32((fp + 68))))))))
				if v38 < (v38 + (int32(d.DTRead32((fp + 80))))) {
					bb = 68
				} else {
					bb = 69
				}
			}
		case 60:
			{
				v30 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					(-(20)))
				v31 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 40)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					20)))))
				v32 = (uint32(dt16130_abs((v30 + (int32(d.DTRead32((fp + 48))))))))
				v33 = dt16130_abs((int32((v31 - v32))))
				v34 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					20))) + dt16130_abs(((int32(d.DTRead32((fp + 60)))) + v30))))) + (6 * (v32 + v31)))))
				if v34 >= (int32(d.DTRead32((fp + 8)))) {
					bb = 63
				} else {
					bb = 65
				}
			}
		case 61:
			{
				if v35 {
					bb = 60
				} else {
					bb = 62
				}
			}
		case 62:
			{
				bb = 59
			}
		case 63:
			{
				if (v34 == (int32(d.DTRead32((fp + 8))))) &&
					(v33 < (int32(d.DTRead32((fp + 4))))) {
					bb = 66
				} else {
					bb = 67
				}
			}
		case 64:
			{
				v35 = (func() int32 {

					t3 := ((int32(d.DTRead32((fp + 12)))) + 1)
					d.DTWrite32((fp + 12), (uint32(t3)))
					return int32(t3)
				}() < (int32(d.DTRead32((fp + 16)))))
				d.DTWrite32(
					(fp + 20),
					(d.DTRead32((fp + 20)) + 4))
				bb = 61
			}
		case 65:
			{
				d.DTWrite32((fp + 8), (uint32(v34)))
				d.DTWrite32((fp + 4), (uint32(v33)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 64
			}
		case 66:
			{
				d.DTWrite32((fp + 4), (uint32(v33)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 67
			}
		case 67:
			{
				bb = 64
			}
		case 68:
			{
				v41 = (uint32((20 * v38)))
				d.DTWrite32(
					(fp + 32),
					(uint32((int32(d.DTRead32((fp + 80)))))))
				bb = 70
			}
		case 69:
			{
				d.DTWrite32((uint32((v36 + 7400))), 0)
				v44 = ((int32(d.DTRead32((fp + 24)))) & 15)
				d.DTWrite32((fp + 24), (uint32(v44)))
				d.DTWrite32((fp + 64), (uint32((16 * v44))))
				d.DTWrite32((fp + 8), d.DTRead32((fp + 76)))
				v45 = (v39 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((v39 + (int32(d.DTRead32((fp + 68))))))))
				if v38 < (v38 + (int32(d.DTRead32((fp + 80))))) {
					bb = 86
				} else {
					bb = 87
				}
			}
		case 70:
			{
				v42 = (uint32(v39))
				if v39 < v40 {
					bb = 73
				} else {
					bb = 74
				}
			}
		case 71:
			{
				if (int32(d.DTRead32((fp + 32)))) != 0 {
					bb = 70
				} else {
					bb = 72
				}
			}
		case 72:
			{
				bb = 69
			}
		case 73:
			{
				bb = 75
			}
		case 74:
			{
				v41 = (v41 + 20)
				d.DTWrite32(
					(fp + 32),
					(uint32(((int32(d.DTRead32((fp + 32)))) - 1))))
				bb = 71
			}
		case 75:
			{
				if (int32(d.DTRead32(v37))) != 0 {
					bb = 78
				} else {
					bb = 79
				}
			}
		case 76:
			{
				if (int32(v42)) < (int32(d.DTRead32((fp + 0)))) {
					bb = 75
				} else {
					bb = 77
				}
			}
		case 77:
			{
				v39 = (int32(d.DTRead32((fp + 56))))
				bb = 74
			}
		case 78:
			{
				if (v41 < 400) && (v42 < 20) {
					bb = 80
				} else {
					bb = 81
				}
			}
		case 79:
			{
				v40 = (int32(d.DTRead32((fp + 0))))
				v37 = (v37 + 4)
				v42 = (v42 + 1)
				bb = 76
			}
		case 80:
			{
				v43 = (int32(d.DTRead32(
					(((uint32(v36)) + (4 * (v41 + v42))) + 3200))))
				if v43 != (-(1)) {
					bb = 82
				} else {
					bb = 83
				}
			}
		case 81:
			{
				bb = 79
			}
		case 82:
			{
				if (v43 - 5) == (int32(d.DTRead32((fp + 64)))) {
					bb = 84
				} else {
					bb = 85
				}
			}
		case 83:
			{
				bb = 81
			}
		case 84:
			{
				d.DTWrite32((fp + 24), (uint32((int32(d.DTRead32(v37))))))
				bb = 85
			}
		case 85:
			{
				v36 = (int32(d.DTRead32((fp + 52))))
				bb = 83
			}
		case 86:
			{
				v46 = (uint32((20 * v38)))
				d.DTWrite32(
					(fp + 32),
					(uint32((int32(d.DTRead32((fp + 80)))))))
				bb = 88
			}
		case 87:
			{
				if v44 != 15 {
					bb = 104
				} else {
					bb = 105
				}
			}
		case 88:
			{
				v47 = (uint32(v39))
				if v39 < v45 {
					bb = 91
				} else {
					bb = 92
				}
			}
		case 89:
			{
				if (int32(d.DTRead32((fp + 32)))) != 0 {
					bb = 88
				} else {
					bb = 90
				}
			}
		case 90:
			{
				v44 = (int32(d.DTRead32((fp + 24))))
				bb = 87
			}
		case 91:
			{
				bb = 93
			}
		case 92:
			{
				v46 = (v46 + 20)
				d.DTWrite32(
					(fp + 32),
					(uint32(((int32(d.DTRead32((fp + 32)))) - 1))))
				bb = 89
			}
		case 93:
			{
				if ((((int32(d.DTRead32((fp + 64)))) &
					(int32(d.DTRead32(d.DTRead32((fp + 8)))))) !=
					0) &&
					(v46 < 400)) &&
					(v47 < 20) {
					bb = 96
				} else {
					bb = 97
				}
			}
		case 94:
			{
				if (int32(v47)) < (int32(d.DTRead32((fp + 0)))) {
					bb = 93
				} else {
					bb = 95
				}
			}
		case 95:
			{
				v39 = (int32(d.DTRead32((fp + 56))))
				bb = 92
			}
		case 96:
			{
				v48 = (v46 + v47)
				if (v46 + v47) !=
					(uint32((int32(d.DTRead32((fp + 20)))))) {
					bb = 98
				} else {
					bb = 99
				}
			}
		case 97:
			{
				v45 = (int32(d.DTRead32((fp + 0))))
				v47 = (v47 + 1)
				d.DTWrite32(
					(fp + 8),
					(d.DTRead32((fp + 8)) + 4))
				bb = 94
			}
		case 98:
			{
				v49 = (int32(d.DTRead32(
					(((uint32(v36)) + (4 * v48)) + 3200))))
				v50 = (0 != 0)
				d.DTWrite32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((uint32((v36 + 7400)))))))) + 6800))),
					(uint32((int32((v48 + 400))))))
				if v49 != (-(1)) {
					bb = 100
				} else {
					bb = 101
				}
			}
		case 99:
			{
				bb = 97
			}
		case 100:
			{
				v50 = (v49 >= 5)
				bb = 101
			}
		case 101:
			{
				d.DTWrite32(
					(uint32((v36 + 7400))),
					(uint32(((int32(d.DTRead32((uint32((v36 + 7400)))))) + 1))))
				if v50 {
					bb = 102
				} else {
					bb = 103
				}
			}
		case 102:
			{
				d.DTInvoke(0x10009e90, DTContext{This: uint32(this), A2: int32((int32(d.DTRead32((fp + 84))))), A3: int32((v49 - 5)), A4: int32(64)})
				bb = 103
			}
		case 103:
			{
				bb = 99
			}
		case 104:
			{
				t4 := v44
				switch t4 {
				case 1:
					bb = 107
				case 2:
					bb = 108
				case 4:
					bb = 109
				case 8:
					bb = 110
				default:
					bb = 111
				}
			}
		case 105:
			{
				v51 = (int32(d.DTRead32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((fp + 20)))))) + 1600))))))
				if v51 == (-(1)) {
					bb = 119
				} else {
					bb = 120
				}
			}
		case 106:
			{
				bb = 117
			}
		case 107:
			{
				v51 = 0
				bb = 106
			}
		case 108:
			{
				v51 = 1
				bb = 106
			}
		case 109:
			{
				v51 = 2
				bb = 106
			}
		case 110:
			{
				v51 = 3
				bb = 106
			}
		case 111:
			{
				v51 = (int32(d.DTRead32((fp + 92))))
				bb = 106
			}
		case 112:
			{
				bb = 108
			}
		case 113:
			{
				bb = 109
			}
		case 114:
			{
				bb = 110
			}
		case 115:
			{
				bb = 111
			}
		case 116:
			{
				bb = 106
			}
		case 117:
			{
				v56 = (int32(d.DTRead32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((fp + 20)))))) + 1600))))))
				if v56 == (-(1)) {
					bb = 141
				} else {
					bb = 142
				}
			}
		case 118:
			{
				bb = 105
			}
		case 119:
			{
				v51 = (int32(d.DTRead32((fp + 88))))
				bb = 120
			}
		case 120:
			{
				v52 = ((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44)))))
				v53 = ((int32(d.DTRead32((fp + 40)))) - (int32(d.DTRead32((fp + 16)))))
				v54 = dt16130_abs(((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44))))))
				v55 = dt16130_abs(((int32(d.DTRead32((fp + 40)))) - (int32(d.DTRead32((fp + 16))))))
				if v55 == v54 {
					bb = 121
				} else {
					bb = 123
				}
			}
		case 121:
			{
				if !(v51 != 0) {
					bb = 124
				} else {
					bb = 125
				}
			}
		case 122:
			{
				if v53 >= 0 {
					v51 = 1
				} else {
					v51 = 3
				}
				bb = 117
			}
		case 123:
			{
				if v55 < v54 {
					bb = 147
				} else {
					bb = 148
				}
			}
		case 124:
			{
				if v52 > 0 {
					bb = 126
				} else {
					bb = 127
				}
			}
		case 125:
			{
				if v51 == 1 {
					bb = 129
				} else {
					bb = 130
				}
			}
		case 126:
			{
				if v53 >= 0 {
					v51 = 1
				} else {
					v51 = 3
				}
				bb = 127
			}
		case 127:
			{
				bb = 117
			}
		case 128:
			{
				bb = 125
			}
		case 129:
			{
				if v53 < 0 {
					bb = 131
				} else {
					bb = 132
				}
			}
		case 130:
			{
				if v51 != 2 {
					bb = 134
				} else {
					bb = 135
				}
			}
		case 131:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 132
			}
		case 132:
			{
				bb = 117
			}
		case 133:
			{
				bb = 130
			}
		case 134:
			{
				if (v51 == 3) && (v53 > 0) {
					bb = 136
				} else {
					bb = 137
				}
			}
		case 135:
			{
				if v52 >= 0 {
					bb = 139
				} else {
					bb = 140
				}
			}
		case 136:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 137
			}
		case 137:
			{
				bb = 117
			}
		case 138:
			{
				bb = 135
			}
		case 139:
			{
				bb = 117
			}
		case 140:
			{
				bb = 122
			}
		case 141:
			{
				v56 = (int32(d.DTRead32((fp + 88))))
				bb = 142
			}
		case 142:
			{
				if v51 == v56 {
					bb = 143
				} else {
					bb = 144
				}
			}
		case 143:
			{
				v51 = (-(1))
				bb = 144
			}
		case 144:
			{
				v57 = d.DTRead32((fp + 72))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1544),
					(uint32((int32(d.DTRead32((fp + 16)))))))
				d.DTWrite32((d.DTRead32((fp + 72)) + 1540), 2)
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1548),
					(uint32((int32(d.DTRead32((fp + 44)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1552),
					(uint32((int32(d.DTRead32((fp + 20)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1556),
					(uint32(v51)))
				bb = 145
			}
		case 145:
			{
				d.DTWrite32(
					(v57 + 1468),
					(uint32((int32(d.DTRead32((fp + 84)))))))
				v76 = (int32(d.DTRead32((v57 + 2072))))
				d.DTWrite32((v57 + 1464), 1)
				d.DTWrite32((v57 + 1472), 5)
				d.DTWrite32((v57 + 1476), 4)
				d.DTWrite32((v57 + 1500), (uint32((dt16130_bool(v76 > 0)))))
				d.DTWrite8(a2, uint8(dt16130_bool(v76 > 0)))
				return 0
			}
		case 146:
			{
				bb = 140
			}
		case 147:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 117
			}
		case 148:
			{
				bb = 122
			}
		case 149:
			{
				bb = 148
			}
		case 150:
			{
				bb = 31
			}
		case 151:
			{
				if ((int32(d.DTRead32(v58))) == 1) &&
					((int32(d.DTRead32((v58 + 116)))) != 99) {
					bb = 154
				} else {
					bb = 155
				}
			}
		case 152:
			{
				if v60 < 20 {
					bb = 151
				} else {
					bb = 153
				}
			}
		case 153:
			{
				d.DTWrite32((fp + 4), (uint32(v59)))
				v62 = 0
				v63 = 9999
				d.DTWrite32((fp + 0), 0)
				if (int32(d.DTRead32((fp + 4)))) > 0 {
					bb = 156
				} else {
					bb = 157
				}
			}
		case 154:
			{
				d.DTWrite32(v61, (uint32(v60)))
				v59 = (v59 + 1)
				v61 = (v61 + 4)
				bb = 155
			}
		case 155:
			{
				v58 = (v58 + 156)
				v60 = (v60 + 1)
				bb = 152
			}
		case 156:
			{
				v64 = (fp + 116)
				bb = 158
			}
		case 157:
			{
				v67 = (int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))) + 3728))))))
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(
							((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))) + 3724)))))))))
				v68 = 0
				v69 = (int32(d.DTRead32((uint32(((int32(d.DTRead32((fp + 52)))) + 6440))))))
				d.DTWrite32((fp + 16), 0)
				if v69 > 0 {
					bb = 163
				} else {
					bb = 164
				}
			}
		case 158:
			{
				v65 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v64))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v66 = (int32(((((int64((uint32(((uint64(v65)) >> 32))))) ^ v65) - (int64((uint32(((uint64(v65)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v64))))) + 3728)))))) - (int32(d.DTRead32((fp + 60)))))))))))
				if v66 < v63 {
					bb = 161
				} else {
					bb = 162
				}
			}
		case 159:
			{
				if v62 < (int32(d.DTRead32((fp + 4)))) {
					bb = 158
				} else {
					bb = 160
				}
			}
		case 160:
			{
				bb = 157
			}
		case 161:
			{
				v63 = v66
				d.DTWrite32((fp + 0), (uint32(v62)))
				bb = 162
			}
		case 162:
			{
				v62 = (v62 + 1)
				v64 = (v64 + 4)
				bb = 159
			}
		case 163:
			{
				d.DTMemcpy(
					(fp + 336),
					d.DTRead32((fp + 92)),
					(uint32((4 * v69))))
				v68 = v69
				d.DTWrite32((fp + 16), (uint32(v69)))
				bb = 164
			}
		case 164:
			{
				d.DTWrite32((fp + 8), 9999)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 12), 0)
				if v68 > 0 {
					bb = 165
				} else {
					bb = 166
				}
			}
		case 165:
			{
				d.DTWrite32((fp + 24), (fp + 336))
				bb = 167
			}
		case 166:
			{
				v75 = (int32(d.DTRead32(((fp + 336) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4)))))
				d.DTWrite32((d.DTRead32((fp + 72)) + 1540), 2)
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1552),
					(uint32(v75)))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1556),
					(uint32(4294967295)))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1544),
					(uint32(DTCremI32(v75, 20))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1548),
					(uint32(DTCdivI32(v75, 20))))
				v57 = d.DTRead32((fp + 72))
				bb = 145
			}
		case 167:
			{
				v70 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 40)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					20)))))
				v71 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					(-(20)))
				v72 = (uint32(dt16130_abs((v71 + v67))))
				v73 = dt16130_abs((int32((v70 - v72))))
				v74 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					20))) + dt16130_abs((v71 + (int32(d.DTRead32((fp + 60))))))))) + (6 * (v72 + v70)))))
				if v74 >= (int32(d.DTRead32((fp + 8)))) {
					bb = 170
				} else {
					bb = 172
				}
			}
		case 168:
			{
				if v35 {
					bb = 167
				} else {
					bb = 169
				}
			}
		case 169:
			{
				bb = 166
			}
		case 170:
			{
				if (v74 == (int32(d.DTRead32((fp + 8))))) &&
					(v73 < (int32(d.DTRead32((fp + 4))))) {
					bb = 173
				} else {
					bb = 174
				}
			}
		case 171:
			{
				v35 = (func() int32 {

					t5 := ((int32(d.DTRead32((fp + 12)))) + 1)
					d.DTWrite32((fp + 12), (uint32(t5)))
					return int32(t5)
				}() < (int32(d.DTRead32((fp + 16)))))
				d.DTWrite32(
					(fp + 24),
					(d.DTRead32((fp + 24)) + 4))
				bb = 168
			}
		case 172:
			{
				d.DTWrite32((fp + 8), (uint32(v74)))
				d.DTWrite32((fp + 4), (uint32(v73)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 171
			}
		case 173:
			{
				d.DTWrite32((fp + 4), (uint32(v73)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 174
			}
		case 174:
			{
				bb = 171
			}
		case 175:
			{
				return 0
			}
		default:
			panic("unreachable")
		}
	}

}

func (d *DTRuntime) DT16130_f_1001efb0(this uint32, a2 uint32) int32 {
	fp := d.DTEnter(1936)
	r := d.DT16130_f_1001efb0_body(fp, this, a2)
	d.DTLeave(1936)
	return r
}

func (d *DTRuntime) DT16130_f_1001efb0_body(fp uint32, this uint32, a2 uint32) int32 {

	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	var v7 uint32 = 0
	var v8 int32 = 0
	var v9 int32 = 0
	var v10 int32 = 0
	var v11 uint32 = 0
	var v12 uint32 = 0
	var v13 int32 = 0
	var v14 int32 = 0
	var v15 int32 = 0
	var v16 int32 = 0
	var v17 uint32 = 0
	var v18 int64 = 0
	var v19 int32 = 0
	var v20 uint32 = 0
	var v21 int32 = 0
	var v22 int32 = 0
	var v23 int32 = 0
	var v24 int32 = 0
	var v25 int32 = 0
	var v26 uint32 = 0
	var v27 uint32 = 0
	var v28 uint32 = 0
	var v29 int32 = 0
	var v30 int32 = 0
	var v31 uint32 = 0
	var v32 uint32 = 0
	var v33 int32 = 0
	var v34 int32 = 0
	var v35 bool = false
	var v36 int32 = 0
	var v37 uint32 = 0
	var v38 int32 = 0
	var v39 int32 = 0
	var v40 int32 = 0
	var v41 uint32 = 0
	var v42 uint32 = 0
	var v43 int32 = 0
	var v44 int32 = 0
	var v45 int32 = 0
	var v46 uint32 = 0
	var v47 uint32 = 0
	var v48 uint32 = 0
	var v49 int32 = 0
	var v50 bool = false
	var v51 int32 = 0
	var v52 int32 = 0
	var v53 int32 = 0
	var v54 int32 = 0
	var v55 int32 = 0
	var v56 int32 = 0
	var v57 uint32 = 0
	var v58 uint32 = 0
	var v59 int32 = 0
	var v60 int32 = 0
	var v61 uint32 = 0
	var v62 int32 = 0
	var v63 int32 = 0
	var v64 uint32 = 0
	var v65 int64 = 0
	var v66 int32 = 0
	var v67 int32 = 0
	var v68 int32 = 0
	var v69 int32 = 0
	var v70 uint32 = 0
	var v71 int32 = 0
	var v72 uint32 = 0
	var v73 int32 = 0
	var v74 int32 = 0
	var v75 int32 = 0
	var v76 int32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v3 = (uint32((int32(d.DTRead32(d.DTRead32(this))))))
				v4 = (int32(d.DTRead32((v3 + 20))))
				d.DTWrite32(
					(fp + 72),
					(uint32((int32(d.DTRead32((v3 + 28)))))))
				v5 = (int32(d.DTRead32((d.DTRead32((fp + 72)) + 1388))))
				d.DTWrite32((fp + 92), (uint32((v4 + 4840))))
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32((v3 + 12)))))))
				d.DTWrite32((fp + 52), (uint32(v4)))
				d.DTWrite32((fp + 84), (uint32(v5)))
				v6 = (uint32(((int32(d.DTRead32((fp + 40)))) + (716 * v5))))
				d.DTWrite32(
					(fp + 44),
					(uint32((int32(d.DTRead32((v6 + 380)))))))
				d.DTWrite32(
					(fp + 60),
					(uint32((int32(d.DTRead32((v6 + 384)))))))
				d.DTWrite32(
					(fp + 88),
					(uint32((int32(d.DTRead32((v6 + 388)))))))
				d.DTInvoke(0x100064e0, DTContext{This: uint32(this), A2: int32((fp + 216)), A3: int32((int32((fp + 104)))), A4: int32((int32(d.DTRead32((d.DTRead32((fp + 72)) + 1384))))), A5: int32(v5), A6: 0})
				d.DTInvoke(0x10006940, DTContext{This: uint32(this), A2: int32((fp + 100)), A3: int32(0), A4: int32(0), A5: int32(5), A6: 1})
				d.DTWrite32(
					(fp + 56),
					(uint32((int32(d.DTRead32(d.DTRead32((fp + 100))))))))
				d.DTWrite32(
					(fp + 24),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 4)))))))
				d.DTWrite32(
					(fp + 68),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 8)))))))
				d.DTWrite32(
					(fp + 76),
					(d.DTRead32((fp + 100)) + 16))
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 12), 0)
				d.DTWrite32(
					(fp + 80),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 12)))))))
				d.DTWrite32(
					(fp + 16),
					(uint32(((int32(d.DTRead32((fp + 40)))) + 3600))))
				d.DTWrite32((fp + 32), (fp + 236))
				d.DTWrite32((fp + 0), (fp + 116))
				v7 = (uint32(((int32(d.DTRead32((fp + 40)))) + 3600)))
				bb = 1
			}
		case 1:
			{
				if ((int32(d.DTRead32(v7))) == 1) &&
					((int32(d.DTRead32((v7 + 116)))) != 99) {
					bb = 4
				} else {
					bb = 5
				}
			}
		case 2:
			{
				if (int32(d.DTRead32((fp + 12)))) < 20 {
					bb = 1
				} else {
					bb = 3
				}
			}
		case 3:
			{
				if (int32(d.DTRead32((fp + 4)))) > 0 {
					bb = 30
				} else {
					bb = 31
				}
			}
		case 4:
			{
				v8 = ((int32(d.DTRead32((fp + 56)))) + (int32(d.DTRead32((v7 + 124)))))
				v9 = ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((v7 + 128)))))
				d.DTWrite8((fp + 39), 0)
				v10 = (v8 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite8((fp + 31), 0)
				d.DTWrite32(
					(fp + 20),
					(uint32((v9 + (int32(d.DTRead32((fp + 80))))))))
				d.DTWrite32((fp + 8), d.DTRead32((fp + 76)))
				d.DTWrite32((fp + 48), (uint32(v9)))
				if v9 < (v9 + (int32(d.DTRead32((fp + 80))))) {
					bb = 6
				} else {
					bb = 7
				}
			}
		case 5:
			{
				v7 = (v7 + 156)
				d.DTWrite32((fp + 16), v7)
				d.DTWrite32(
					(fp + 12),
					(uint32(((int32(d.DTRead32((fp + 12)))) + 1))))
				bb = 2
			}
		case 6:
			{
				v11 = (uint32((20 * v9)))
				bb = 8
			}
		case 7:
			{
				bb = 5
			}
		case 8:
			{
				v12 = (uint32(v8))
				if v8 < v10 {
					bb = 11
				} else {
					bb = 12
				}
			}
		case 9:
			{
				if (int32(d.DTRead32((fp + 48)))) <
					(int32(d.DTRead32((fp + 20)))) {
					bb = 8
				} else {
					bb = 10
				}
			}
		case 10:
			{
				if (int32((int8(d.DTRead8((fp + 39)))))) == 1 {
					bb = 26
				} else {
					bb = 27
				}
			}
		case 11:
			{
				bb = 13
			}
		case 12:
			{
				v11 = (v11 + 20)
				d.DTWrite32(
					(fp + 48),
					(uint32(((int32(d.DTRead32((fp + 48)))) + 1))))
				bb = 9
			}
		case 13:
			{
				if (int32(d.DTRead32(d.DTRead32((fp + 8))))) != 0 {
					bb = 16
				} else {
					bb = 17
				}
			}
		case 14:
			{
				if (int32(v12)) < (v8 + (int32(d.DTRead32((fp + 68))))) {
					bb = 13
				} else {
					bb = 15
				}
			}
		case 15:
			{
				bb = 12
			}
		case 16:
			{
				if (v11 < 400) && (v12 < 20) {
					bb = 18
				} else {
					bb = 19
				}
			}
		case 17:
			{
				v12 = (v12 + 1)
				d.DTWrite32(
					(fp + 8),
					(d.DTRead32((fp + 8)) + 4))
				v10 = (v8 + (int32(d.DTRead32((fp + 68)))))
				bb = 14
			}
		case 18:
			{
				v13 = (int32((4 * (v11 + v12))))
				if (int32(d.DTRead32((uint32((v13 + v4)))))) !=
					(-(1)) {
					bb = 20
				} else {
					bb = 21
				}
			}
		case 19:
			{
				bb = 17
			}
		case 20:
			{
				v14 = (int32(d.DTRead32((uint32(((v13 + v4) + 3200))))))
				if (v14 == (-(1))) || (v14 == v5) {
					bb = 22
				} else {
					bb = 23
				}
			}
		case 21:
			{
				bb = 19
			}
		case 22:
			{
				d.DTWrite8((fp + 39), 1)
				if (v12 == (uint32((int32(d.DTRead32((fp + 44))))))) &&
					((int32(d.DTRead32((fp + 48)))) ==
						(int32(d.DTRead32((fp + 60))))) {
					bb = 24
				} else {
					bb = 25
				}
			}
		case 23:
			{
				bb = 21
			}
		case 24:
			{
				d.DTWrite8((fp + 31), 1)
				bb = 25
			}
		case 25:
			{
				bb = 23
			}
		case 26:
			{
				d.DTWrite32(
					d.DTRead32((fp + 0)),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				d.DTWrite32(
					(fp + 4),
					(uint32(((int32(d.DTRead32((fp + 4)))) + 1))))
				d.DTWrite32(
					(fp + 0),
					(d.DTRead32((fp + 0)) + 4))
				bb = 27
			}
		case 27:
			{
				if (int32((int8(d.DTRead8((fp + 31)))))) == 1 {
					bb = 28
				} else {
					bb = 29
				}
			}
		case 28:
			{
				{
					a0 := (func() uint32 {

						t1 := d.DTRead32((fp + 32))
						d.DTWrite32((fp + 32), (t1 + 4))
						return uint32(t1)
					}())
					a1 := (uint32((int32(d.DTRead32((fp + 12))))))
					d.DTWrite32(a0, a1)
				}
				bb = 29
			}
		case 29:
			{
				v7 = d.DTRead32((fp + 16))
				bb = 7
			}
		case 30:
			{
				v15 = 0
				v16 = 9999
				d.DTWrite32((fp + 0), 0)
				v17 = (fp + 116)
				bb = 32
			}
		case 31:
			{
				v58 = (uint32(((int32(d.DTRead32((fp + 40)))) + 3600)))
				v59 = 0
				v60 = 0
				v61 = (fp + 116)
				bb = 151
			}
		case 32:
			{
				v18 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v17))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v19 = (int32(((((int64((uint32(((uint64(v18)) >> 32))))) ^ v18) - (int64((uint32(((uint64(v18)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v17))))) + 3728)))))) - (int32(d.DTRead32((fp + 60)))))))))))
				if v19 < v16 {
					bb = 35
				} else {
					bb = 36
				}
			}
		case 33:
			{
				if v15 < (int32(d.DTRead32((fp + 4)))) {
					bb = 32
				} else {
					bb = 34
				}
			}
		case 34:
			{
				v20 = d.DTRead32((fp + 76))
				v21 = 0
				d.DTWrite32((fp + 16), 0)
				d.DTWrite32(
					(fp + 64),
					(uint32((int32(d.DTRead32(((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				v22 = (((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32((fp + 64)))))) + 3600)
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32((fp + 64)))))) + 3724)))))))))
				v23 = ((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56)))))
				d.DTWrite32(
					(fp + 48),
					(uint32((int32(d.DTRead32((uint32((v22 + 128)))))))))
				v24 = ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56))))) + (int32(d.DTRead32((fp + 68))))))))
				v25 = (((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48))))) + (int32(d.DTRead32((fp + 80)))))
				if ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48))))) <
					v25 {
					bb = 37
				} else {
					bb = 38
				}
			}
		case 35:
			{
				v16 = v19
				d.DTWrite32((fp + 0), (uint32(v15)))
				bb = 36
			}
		case 36:
			{
				v15 = (v15 + 1)
				v17 = (v17 + 4)
				bb = 33
			}
		case 37:
			{
				v26 = (uint32((20 * v24)))
				d.DTWrite32((fp + 32), (uint32((v25 - v24))))
				bb = 39
			}
		case 38:
			{
				d.DTWrite32((fp + 8), 9999)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 12), 0)
				if v21 > 0 {
					bb = 58
				} else {
					bb = 59
				}
			}
		case 39:
			{
				if 1 != 0 {
					bb = 40
				} else {
					bb = 41
				}
			}
		case 40:
			{
				if v23 < (int32(d.DTRead32((fp + 0)))) {
					bb = 42
				} else {
					bb = 43
				}
			}
		case 41:
			{
				d.DTWrite32((fp + 16), (uint32(v21)))
				bb = 38
			}
		case 42:
			{
				v27 = ((fp + 336) + ((uint32(v21)) * 4))
				bb = 44
			}
		case 43:
			{
				v26 = (v26 + 20)
				if !(func() int32 {

					t2 := ((int32(d.DTRead32((fp + 32)))) - 1)
					d.DTWrite32((fp + 32), (uint32(t2)))
					return int32(t2)
				}() != 0) {
					bb = 55
				} else {
					bb = 56
				}
			}
		case 44:
			{
				if (int32(d.DTRead32(v20))) != 0 {
					bb = 47
				} else {
					bb = 48
				}
			}
		case 45:
			{
				if v23 < (int32(d.DTRead32((fp + 0)))) {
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
				if (v26 < 400) && ((uint32(v23)) < 20) {
					bb = 49
				} else {
					bb = 50
				}
			}
		case 48:
			{
				v20 = (v20 + 4)
				v23 = (v23 + 1)
				bb = 45
			}
		case 49:
			{
				v28 = ((uint32(v23)) + v26)
				if (int32(d.DTRead32(
					((uint32((int32(d.DTRead32((fp + 52)))))) + (4 * ((uint32(v23)) + v26)))))) !=
					(-(1)) {
					bb = 51
				} else {
					bb = 52
				}
			}
		case 50:
			{
				bb = 48
			}
		case 51:
			{
				v29 = (int32(d.DTRead32(
					(((uint32((int32(d.DTRead32((fp + 52)))))) + (4 * v28)) + 3200))))
				if (v29 == (-(1))) ||
					(v29 == (int32(d.DTRead32((fp + 84))))) {
					bb = 53
				} else {
					bb = 54
				}
			}
		case 52:
			{
				bb = 50
			}
		case 53:
			{
				d.DTWrite32(v27, v28)
				v21 = (v21 + 1)
				v27 = (v27 + 4)
				bb = 54
			}
		case 54:
			{
				bb = 52
			}
		case 55:
			{
				bb = 41
			}
		case 56:
			{
				v23 = ((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56)))))
				bb = 39
			}
		case 57:
			{
				bb = 56
			}
		case 58:
			{
				d.DTWrite32((fp + 20), (fp + 336))
				bb = 60
			}
		case 59:
			{
				v36 = (int32(d.DTRead32((fp + 52))))
				v37 = d.DTRead32((fp + 76))
				d.DTWrite32(
					(fp + 20),
					(uint32((int32(d.DTRead32(((fp + 336) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				d.DTWrite32(
					(fp + 44),
					(uint32(DTCdivI32((int32(d.DTRead32((fp + 20)))), 20))))
				v38 = ((int32(d.DTRead32((fp + 24)))) + DTCdivI32((int32(d.DTRead32((fp + 20)))), 20))
				v39 = (DTCremI32((int32(d.DTRead32((fp + 20)))), 20) + (int32(d.DTRead32((fp + 56)))))
				d.DTWrite32(
					(fp + 16),
					(uint32(DTCremI32((int32(d.DTRead32((fp + 20)))), 20))))
				d.DTWrite32((fp + 56), (uint32(v39)))
				v40 = (v39 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((v39 + (int32(d.DTRead32((fp + 68))))))))
				if v38 < (v38 + (int32(d.DTRead32((fp + 80))))) {
					bb = 68
				} else {
					bb = 69
				}
			}
		case 60:
			{
				v30 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					(-(20)))
				v31 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 40)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					20)))))
				v32 = (uint32(dt16130_abs((v30 + (int32(d.DTRead32((fp + 48))))))))
				v33 = dt16130_abs((int32((v31 - v32))))
				v34 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					20))) + dt16130_abs(((int32(d.DTRead32((fp + 60)))) + v30))))) + (6 * (v32 + v31)))))
				if v34 >= (int32(d.DTRead32((fp + 8)))) {
					bb = 63
				} else {
					bb = 65
				}
			}
		case 61:
			{
				if v35 {
					bb = 60
				} else {
					bb = 62
				}
			}
		case 62:
			{
				bb = 59
			}
		case 63:
			{
				if (v34 == (int32(d.DTRead32((fp + 8))))) &&
					(v33 < (int32(d.DTRead32((fp + 4))))) {
					bb = 66
				} else {
					bb = 67
				}
			}
		case 64:
			{
				v35 = (func() int32 {

					t3 := ((int32(d.DTRead32((fp + 12)))) + 1)
					d.DTWrite32((fp + 12), (uint32(t3)))
					return int32(t3)
				}() < (int32(d.DTRead32((fp + 16)))))
				d.DTWrite32(
					(fp + 20),
					(d.DTRead32((fp + 20)) + 4))
				bb = 61
			}
		case 65:
			{
				d.DTWrite32((fp + 8), (uint32(v34)))
				d.DTWrite32((fp + 4), (uint32(v33)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 64
			}
		case 66:
			{
				d.DTWrite32((fp + 4), (uint32(v33)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 67
			}
		case 67:
			{
				bb = 64
			}
		case 68:
			{
				v41 = (uint32((20 * v38)))
				d.DTWrite32(
					(fp + 32),
					(uint32((int32(d.DTRead32((fp + 80)))))))
				bb = 70
			}
		case 69:
			{
				d.DTWrite32((uint32((v36 + 7400))), 0)
				v44 = ((int32(d.DTRead32((fp + 24)))) & 15)
				d.DTWrite32((fp + 24), (uint32(v44)))
				d.DTWrite32((fp + 64), (uint32((16 * v44))))
				d.DTWrite32((fp + 8), d.DTRead32((fp + 76)))
				v45 = (v39 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((v39 + (int32(d.DTRead32((fp + 68))))))))
				if v38 < (v38 + (int32(d.DTRead32((fp + 80))))) {
					bb = 86
				} else {
					bb = 87
				}
			}
		case 70:
			{
				v42 = (uint32(v39))
				if v39 < v40 {
					bb = 73
				} else {
					bb = 74
				}
			}
		case 71:
			{
				if (int32(d.DTRead32((fp + 32)))) != 0 {
					bb = 70
				} else {
					bb = 72
				}
			}
		case 72:
			{
				bb = 69
			}
		case 73:
			{
				bb = 75
			}
		case 74:
			{
				v41 = (v41 + 20)
				d.DTWrite32(
					(fp + 32),
					(uint32(((int32(d.DTRead32((fp + 32)))) - 1))))
				bb = 71
			}
		case 75:
			{
				if (int32(d.DTRead32(v37))) != 0 {
					bb = 78
				} else {
					bb = 79
				}
			}
		case 76:
			{
				if (int32(v42)) < (int32(d.DTRead32((fp + 0)))) {
					bb = 75
				} else {
					bb = 77
				}
			}
		case 77:
			{
				v39 = (int32(d.DTRead32((fp + 56))))
				bb = 74
			}
		case 78:
			{
				if (v41 < 400) && (v42 < 20) {
					bb = 80
				} else {
					bb = 81
				}
			}
		case 79:
			{
				v40 = (int32(d.DTRead32((fp + 0))))
				v37 = (v37 + 4)
				v42 = (v42 + 1)
				bb = 76
			}
		case 80:
			{
				v43 = (int32(d.DTRead32(
					(((uint32(v36)) + (4 * (v41 + v42))) + 3200))))
				if v43 != (-(1)) {
					bb = 82
				} else {
					bb = 83
				}
			}
		case 81:
			{
				bb = 79
			}
		case 82:
			{
				if (v43 - 5) == (int32(d.DTRead32((fp + 64)))) {
					bb = 84
				} else {
					bb = 85
				}
			}
		case 83:
			{
				bb = 81
			}
		case 84:
			{
				d.DTWrite32((fp + 24), (uint32((int32(d.DTRead32(v37))))))
				bb = 85
			}
		case 85:
			{
				v36 = (int32(d.DTRead32((fp + 52))))
				bb = 83
			}
		case 86:
			{
				v46 = (uint32((20 * v38)))
				d.DTWrite32(
					(fp + 32),
					(uint32((int32(d.DTRead32((fp + 80)))))))
				bb = 88
			}
		case 87:
			{
				if v44 != 15 {
					bb = 104
				} else {
					bb = 105
				}
			}
		case 88:
			{
				v47 = (uint32(v39))
				if v39 < v45 {
					bb = 91
				} else {
					bb = 92
				}
			}
		case 89:
			{
				if (int32(d.DTRead32((fp + 32)))) != 0 {
					bb = 88
				} else {
					bb = 90
				}
			}
		case 90:
			{
				v44 = (int32(d.DTRead32((fp + 24))))
				bb = 87
			}
		case 91:
			{
				bb = 93
			}
		case 92:
			{
				v46 = (v46 + 20)
				d.DTWrite32(
					(fp + 32),
					(uint32(((int32(d.DTRead32((fp + 32)))) - 1))))
				bb = 89
			}
		case 93:
			{
				if ((((int32(d.DTRead32((fp + 64)))) &
					(int32(d.DTRead32(d.DTRead32((fp + 8)))))) !=
					0) &&
					(v46 < 400)) &&
					(v47 < 20) {
					bb = 96
				} else {
					bb = 97
				}
			}
		case 94:
			{
				if (int32(v47)) < (int32(d.DTRead32((fp + 0)))) {
					bb = 93
				} else {
					bb = 95
				}
			}
		case 95:
			{
				v39 = (int32(d.DTRead32((fp + 56))))
				bb = 92
			}
		case 96:
			{
				v48 = (v46 + v47)
				if (v46 + v47) !=
					(uint32((int32(d.DTRead32((fp + 20)))))) {
					bb = 98
				} else {
					bb = 99
				}
			}
		case 97:
			{
				v45 = (int32(d.DTRead32((fp + 0))))
				v47 = (v47 + 1)
				d.DTWrite32(
					(fp + 8),
					(d.DTRead32((fp + 8)) + 4))
				bb = 94
			}
		case 98:
			{
				v49 = (int32(d.DTRead32(
					(((uint32(v36)) + (4 * v48)) + 3200))))
				v50 = (0 != 0)
				d.DTWrite32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((uint32((v36 + 7400)))))))) + 6800))),
					(uint32((int32((v48 + 400))))))
				if v49 != (-(1)) {
					bb = 100
				} else {
					bb = 101
				}
			}
		case 99:
			{
				bb = 97
			}
		case 100:
			{
				v50 = (v49 >= 5)
				bb = 101
			}
		case 101:
			{
				d.DTWrite32(
					(uint32((v36 + 7400))),
					(uint32(((int32(d.DTRead32((uint32((v36 + 7400)))))) + 1))))
				if v50 {
					bb = 102
				} else {
					bb = 103
				}
			}
		case 102:
			{
				d.DTInvoke(0x10009e90, DTContext{This: uint32(this), A2: int32((int32(d.DTRead32((fp + 84))))), A3: int32((v49 - 5)), A4: int32(65)})
				bb = 103
			}
		case 103:
			{
				bb = 99
			}
		case 104:
			{
				t4 := v44
				switch t4 {
				case 1:
					bb = 107
				case 2:
					bb = 108
				case 4:
					bb = 109
				case 8:
					bb = 110
				default:
					bb = 111
				}
			}
		case 105:
			{
				v51 = (int32(d.DTRead32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((fp + 20)))))) + 1600))))))
				if v51 == (-(1)) {
					bb = 119
				} else {
					bb = 120
				}
			}
		case 106:
			{
				bb = 117
			}
		case 107:
			{
				v51 = 0
				bb = 106
			}
		case 108:
			{
				v51 = 1
				bb = 106
			}
		case 109:
			{
				v51 = 2
				bb = 106
			}
		case 110:
			{
				v51 = 3
				bb = 106
			}
		case 111:
			{
				v51 = (int32(d.DTRead32((fp + 92))))
				bb = 106
			}
		case 112:
			{
				bb = 108
			}
		case 113:
			{
				bb = 109
			}
		case 114:
			{
				bb = 110
			}
		case 115:
			{
				bb = 111
			}
		case 116:
			{
				bb = 106
			}
		case 117:
			{
				v56 = (int32(d.DTRead32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((fp + 20)))))) + 1600))))))
				if v56 == (-(1)) {
					bb = 141
				} else {
					bb = 142
				}
			}
		case 118:
			{
				bb = 105
			}
		case 119:
			{
				v51 = (int32(d.DTRead32((fp + 88))))
				bb = 120
			}
		case 120:
			{
				v52 = ((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44)))))
				v53 = ((int32(d.DTRead32((fp + 40)))) - (int32(d.DTRead32((fp + 16)))))
				v54 = dt16130_abs(((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44))))))
				v55 = dt16130_abs(((int32(d.DTRead32((fp + 40)))) - (int32(d.DTRead32((fp + 16))))))
				if v55 == v54 {
					bb = 121
				} else {
					bb = 123
				}
			}
		case 121:
			{
				if !(v51 != 0) {
					bb = 124
				} else {
					bb = 125
				}
			}
		case 122:
			{
				if v53 >= 0 {
					v51 = 1
				} else {
					v51 = 3
				}
				bb = 117
			}
		case 123:
			{
				if v55 < v54 {
					bb = 147
				} else {
					bb = 148
				}
			}
		case 124:
			{
				if v52 > 0 {
					bb = 126
				} else {
					bb = 127
				}
			}
		case 125:
			{
				if v51 == 1 {
					bb = 129
				} else {
					bb = 130
				}
			}
		case 126:
			{
				if v53 >= 0 {
					v51 = 1
				} else {
					v51 = 3
				}
				bb = 127
			}
		case 127:
			{
				bb = 117
			}
		case 128:
			{
				bb = 125
			}
		case 129:
			{
				if v53 < 0 {
					bb = 131
				} else {
					bb = 132
				}
			}
		case 130:
			{
				if v51 != 2 {
					bb = 134
				} else {
					bb = 135
				}
			}
		case 131:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 132
			}
		case 132:
			{
				bb = 117
			}
		case 133:
			{
				bb = 130
			}
		case 134:
			{
				if (v51 == 3) && (v53 > 0) {
					bb = 136
				} else {
					bb = 137
				}
			}
		case 135:
			{
				if v52 >= 0 {
					bb = 139
				} else {
					bb = 140
				}
			}
		case 136:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 137
			}
		case 137:
			{
				bb = 117
			}
		case 138:
			{
				bb = 135
			}
		case 139:
			{
				bb = 117
			}
		case 140:
			{
				bb = 122
			}
		case 141:
			{
				v56 = (int32(d.DTRead32((fp + 88))))
				bb = 142
			}
		case 142:
			{
				if v51 == v56 {
					bb = 143
				} else {
					bb = 144
				}
			}
		case 143:
			{
				v51 = (-(1))
				bb = 144
			}
		case 144:
			{
				v57 = d.DTRead32((fp + 72))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1544),
					(uint32((int32(d.DTRead32((fp + 16)))))))
				d.DTWrite32((d.DTRead32((fp + 72)) + 1540), 2)
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1548),
					(uint32((int32(d.DTRead32((fp + 44)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1552),
					(uint32((int32(d.DTRead32((fp + 20)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1556),
					(uint32(v51)))
				bb = 145
			}
		case 145:
			{
				d.DTWrite32(
					(v57 + 1468),
					(uint32((int32(d.DTRead32((fp + 84)))))))
				v76 = (int32(d.DTRead32((v57 + 2072))))
				d.DTWrite32((v57 + 1464), 1)
				d.DTWrite32((v57 + 1472), 6)
				d.DTWrite32((v57 + 1476), 4)
				d.DTWrite32((v57 + 1500), (uint32((dt16130_bool(v76 > 0)))))
				d.DTWrite8(a2, uint8(dt16130_bool(v76 > 0)))
				return 0
			}
		case 146:
			{
				bb = 140
			}
		case 147:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 117
			}
		case 148:
			{
				bb = 122
			}
		case 149:
			{
				bb = 148
			}
		case 150:
			{
				bb = 31
			}
		case 151:
			{
				if ((int32(d.DTRead32(v58))) == 1) &&
					((int32(d.DTRead32((v58 + 116)))) != 99) {
					bb = 154
				} else {
					bb = 155
				}
			}
		case 152:
			{
				if v60 < 20 {
					bb = 151
				} else {
					bb = 153
				}
			}
		case 153:
			{
				d.DTWrite32((fp + 4), (uint32(v59)))
				v62 = 0
				v63 = 9999
				d.DTWrite32((fp + 0), 0)
				if (int32(d.DTRead32((fp + 4)))) > 0 {
					bb = 156
				} else {
					bb = 157
				}
			}
		case 154:
			{
				d.DTWrite32(v61, (uint32(v60)))
				v59 = (v59 + 1)
				v61 = (v61 + 4)
				bb = 155
			}
		case 155:
			{
				v58 = (v58 + 156)
				v60 = (v60 + 1)
				bb = 152
			}
		case 156:
			{
				v64 = (fp + 116)
				bb = 158
			}
		case 157:
			{
				v67 = (int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))) + 3728))))))
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(
							((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))) + 3724)))))))))
				v68 = 0
				v69 = (int32(d.DTRead32((uint32(((int32(d.DTRead32((fp + 52)))) + 6440))))))
				d.DTWrite32((fp + 16), 0)
				if v69 > 0 {
					bb = 163
				} else {
					bb = 164
				}
			}
		case 158:
			{
				v65 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v64))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v66 = (int32(((((int64((uint32(((uint64(v65)) >> 32))))) ^ v65) - (int64((uint32(((uint64(v65)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v64))))) + 3728)))))) - (int32(d.DTRead32((fp + 60)))))))))))
				if v66 < v63 {
					bb = 161
				} else {
					bb = 162
				}
			}
		case 159:
			{
				if v62 < (int32(d.DTRead32((fp + 4)))) {
					bb = 158
				} else {
					bb = 160
				}
			}
		case 160:
			{
				bb = 157
			}
		case 161:
			{
				v63 = v66
				d.DTWrite32((fp + 0), (uint32(v62)))
				bb = 162
			}
		case 162:
			{
				v62 = (v62 + 1)
				v64 = (v64 + 4)
				bb = 159
			}
		case 163:
			{
				d.DTMemcpy(
					(fp + 336),
					d.DTRead32((fp + 92)),
					(uint32((4 * v69))))
				v68 = v69
				d.DTWrite32((fp + 16), (uint32(v69)))
				bb = 164
			}
		case 164:
			{
				d.DTWrite32((fp + 8), 9999)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 12), 0)
				if v68 > 0 {
					bb = 165
				} else {
					bb = 166
				}
			}
		case 165:
			{
				d.DTWrite32((fp + 24), (fp + 336))
				bb = 167
			}
		case 166:
			{
				v75 = (int32(d.DTRead32(((fp + 336) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4)))))
				d.DTWrite32((d.DTRead32((fp + 72)) + 1540), 2)
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1552),
					(uint32(v75)))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1556),
					(uint32(4294967295)))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1544),
					(uint32(DTCremI32(v75, 20))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1548),
					(uint32(DTCdivI32(v75, 20))))
				v57 = d.DTRead32((fp + 72))
				bb = 145
			}
		case 167:
			{
				v70 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 40)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					20)))))
				v71 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					(-(20)))
				v72 = (uint32(dt16130_abs((v71 + v67))))
				v73 = dt16130_abs((int32((v70 - v72))))
				v74 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					20))) + dt16130_abs((v71 + (int32(d.DTRead32((fp + 60))))))))) + (6 * (v72 + v70)))))
				if v74 >= (int32(d.DTRead32((fp + 8)))) {
					bb = 170
				} else {
					bb = 172
				}
			}
		case 168:
			{
				if v35 {
					bb = 167
				} else {
					bb = 169
				}
			}
		case 169:
			{
				bb = 166
			}
		case 170:
			{
				if (v74 == (int32(d.DTRead32((fp + 8))))) &&
					(v73 < (int32(d.DTRead32((fp + 4))))) {
					bb = 173
				} else {
					bb = 174
				}
			}
		case 171:
			{
				v35 = (func() int32 {

					t5 := ((int32(d.DTRead32((fp + 12)))) + 1)
					d.DTWrite32((fp + 12), (uint32(t5)))
					return int32(t5)
				}() < (int32(d.DTRead32((fp + 16)))))
				d.DTWrite32(
					(fp + 24),
					(d.DTRead32((fp + 24)) + 4))
				bb = 168
			}
		case 172:
			{
				d.DTWrite32((fp + 8), (uint32(v74)))
				d.DTWrite32((fp + 4), (uint32(v73)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 171
			}
		case 173:
			{
				d.DTWrite32((fp + 4), (uint32(v73)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 174
			}
		case 174:
			{
				bb = 171
			}
		case 175:
			{
				return 0
			}
		default:
			panic("unreachable")
		}
	}

}

func (d *DTRuntime) DT16130_f_1001fa00(this uint32, a2 uint32) int32 {
	fp := d.DTEnter(1936)
	r := d.DT16130_f_1001fa00_body(fp, this, a2)
	d.DTLeave(1936)
	return r
}

func (d *DTRuntime) DT16130_f_1001fa00_body(fp uint32, this uint32, a2 uint32) int32 {

	var v3 uint32 = 0
	var v4 int32 = 0
	var v5 int32 = 0
	var v6 uint32 = 0
	var v7 uint32 = 0
	var v8 int32 = 0
	var v9 int32 = 0
	var v10 int32 = 0
	var v11 uint32 = 0
	var v12 uint32 = 0
	var v13 int32 = 0
	var v14 int32 = 0
	var v15 int32 = 0
	var v16 int32 = 0
	var v17 uint32 = 0
	var v18 int64 = 0
	var v19 int32 = 0
	var v20 uint32 = 0
	var v21 int32 = 0
	var v22 int32 = 0
	var v23 int32 = 0
	var v24 int32 = 0
	var v25 int32 = 0
	var v26 uint32 = 0
	var v27 uint32 = 0
	var v28 uint32 = 0
	var v29 int32 = 0
	var v30 int32 = 0
	var v31 uint32 = 0
	var v32 uint32 = 0
	var v33 int32 = 0
	var v34 int32 = 0
	var v35 bool = false
	var v36 int32 = 0
	var v37 uint32 = 0
	var v38 int32 = 0
	var v39 int32 = 0
	var v40 int32 = 0
	var v41 uint32 = 0
	var v42 uint32 = 0
	var v43 int32 = 0
	var v44 int32 = 0
	var v45 int32 = 0
	var v46 uint32 = 0
	var v47 uint32 = 0
	var v48 uint32 = 0
	var v49 int32 = 0
	var v50 bool = false
	var v51 int32 = 0
	var v52 int32 = 0
	var v53 int32 = 0
	var v54 int32 = 0
	var v55 int32 = 0
	var v56 int32 = 0
	var v57 uint32 = 0
	var v58 uint32 = 0
	var v59 int32 = 0
	var v60 int32 = 0
	var v61 uint32 = 0
	var v62 int32 = 0
	var v63 int32 = 0
	var v64 uint32 = 0
	var v65 int64 = 0
	var v66 int32 = 0
	var v67 int32 = 0
	var v68 int32 = 0
	var v69 int32 = 0
	var v70 uint32 = 0
	var v71 int32 = 0
	var v72 uint32 = 0
	var v73 int32 = 0
	var v74 int32 = 0
	var v75 int32 = 0
	var v76 int32 = 0
	var bb uint32 = 0
	for {
		switch bb {
		case 0:
			{
				v3 = (uint32((int32(d.DTRead32(d.DTRead32(this))))))
				v4 = (int32(d.DTRead32((v3 + 20))))
				d.DTWrite32(
					(fp + 72),
					(uint32((int32(d.DTRead32((v3 + 28)))))))
				v5 = (int32(d.DTRead32((d.DTRead32((fp + 72)) + 1388))))
				d.DTWrite32((fp + 92), (uint32((v4 + 4840))))
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32((v3 + 12)))))))
				d.DTWrite32((fp + 52), (uint32(v4)))
				d.DTWrite32((fp + 84), (uint32(v5)))
				v6 = (uint32(((int32(d.DTRead32((fp + 40)))) + (716 * v5))))
				d.DTWrite32(
					(fp + 44),
					(uint32((int32(d.DTRead32((v6 + 380)))))))
				d.DTWrite32(
					(fp + 60),
					(uint32((int32(d.DTRead32((v6 + 384)))))))
				d.DTWrite32(
					(fp + 88),
					(uint32((int32(d.DTRead32((v6 + 388)))))))
				d.DTInvoke(0x100064e0, DTContext{This: uint32(this), A2: int32((fp + 216)), A3: int32((int32((fp + 104)))), A4: int32((int32(d.DTRead32((d.DTRead32((fp + 72)) + 1384))))), A5: int32(v5), A6: 0})
				d.DTInvoke(0x10006940, DTContext{This: uint32(this), A2: int32((fp + 100)), A3: int32(0), A4: int32(7), A5: int32(0), A6: 1})
				d.DTWrite32(
					(fp + 56),
					(uint32((int32(d.DTRead32(d.DTRead32((fp + 100))))))))
				d.DTWrite32(
					(fp + 24),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 4)))))))
				d.DTWrite32(
					(fp + 68),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 8)))))))
				d.DTWrite32(
					(fp + 76),
					(d.DTRead32((fp + 100)) + 16))
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 12), 0)
				d.DTWrite32(
					(fp + 80),
					(uint32((int32(d.DTRead32((d.DTRead32((fp + 100)) + 12)))))))
				d.DTWrite32(
					(fp + 16),
					(uint32(((int32(d.DTRead32((fp + 40)))) + 3600))))
				d.DTWrite32((fp + 32), (fp + 236))
				d.DTWrite32((fp + 0), (fp + 116))
				v7 = (uint32(((int32(d.DTRead32((fp + 40)))) + 3600)))
				bb = 1
			}
		case 1:
			{
				if ((int32(d.DTRead32(v7))) == 1) &&
					((int32(d.DTRead32((v7 + 116)))) != 99) {
					bb = 4
				} else {
					bb = 5
				}
			}
		case 2:
			{
				if (int32(d.DTRead32((fp + 12)))) < 20 {
					bb = 1
				} else {
					bb = 3
				}
			}
		case 3:
			{
				if (int32(d.DTRead32((fp + 4)))) > 0 {
					bb = 30
				} else {
					bb = 31
				}
			}
		case 4:
			{
				v8 = ((int32(d.DTRead32((fp + 56)))) + (int32(d.DTRead32((v7 + 124)))))
				v9 = ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((v7 + 128)))))
				d.DTWrite8((fp + 39), 0)
				v10 = (v8 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite8((fp + 31), 0)
				d.DTWrite32(
					(fp + 20),
					(uint32((v9 + (int32(d.DTRead32((fp + 80))))))))
				d.DTWrite32((fp + 8), d.DTRead32((fp + 76)))
				d.DTWrite32((fp + 48), (uint32(v9)))
				if v9 < (v9 + (int32(d.DTRead32((fp + 80))))) {
					bb = 6
				} else {
					bb = 7
				}
			}
		case 5:
			{
				v7 = (v7 + 156)
				d.DTWrite32((fp + 16), v7)
				d.DTWrite32(
					(fp + 12),
					(uint32(((int32(d.DTRead32((fp + 12)))) + 1))))
				bb = 2
			}
		case 6:
			{
				v11 = (uint32((20 * v9)))
				bb = 8
			}
		case 7:
			{
				bb = 5
			}
		case 8:
			{
				v12 = (uint32(v8))
				if v8 < v10 {
					bb = 11
				} else {
					bb = 12
				}
			}
		case 9:
			{
				if (int32(d.DTRead32((fp + 48)))) <
					(int32(d.DTRead32((fp + 20)))) {
					bb = 8
				} else {
					bb = 10
				}
			}
		case 10:
			{
				if (int32((int8(d.DTRead8((fp + 39)))))) == 1 {
					bb = 26
				} else {
					bb = 27
				}
			}
		case 11:
			{
				bb = 13
			}
		case 12:
			{
				v11 = (v11 + 20)
				d.DTWrite32(
					(fp + 48),
					(uint32(((int32(d.DTRead32((fp + 48)))) + 1))))
				bb = 9
			}
		case 13:
			{
				if (int32(d.DTRead32(d.DTRead32((fp + 8))))) != 0 {
					bb = 16
				} else {
					bb = 17
				}
			}
		case 14:
			{
				if (int32(v12)) < (v8 + (int32(d.DTRead32((fp + 68))))) {
					bb = 13
				} else {
					bb = 15
				}
			}
		case 15:
			{
				bb = 12
			}
		case 16:
			{
				if (v11 < 400) && (v12 < 20) {
					bb = 18
				} else {
					bb = 19
				}
			}
		case 17:
			{
				v12 = (v12 + 1)
				d.DTWrite32(
					(fp + 8),
					(d.DTRead32((fp + 8)) + 4))
				v10 = (v8 + (int32(d.DTRead32((fp + 68)))))
				bb = 14
			}
		case 18:
			{
				v13 = (int32((4 * (v11 + v12))))
				if (int32(d.DTRead32((uint32((v13 + v4)))))) !=
					(-(1)) {
					bb = 20
				} else {
					bb = 21
				}
			}
		case 19:
			{
				bb = 17
			}
		case 20:
			{
				v14 = (int32(d.DTRead32((uint32(((v13 + v4) + 3200))))))
				if (v14 == (-(1))) || (v14 == v5) {
					bb = 22
				} else {
					bb = 23
				}
			}
		case 21:
			{
				bb = 19
			}
		case 22:
			{
				d.DTWrite8((fp + 39), 1)
				if (v12 == (uint32((int32(d.DTRead32((fp + 44))))))) &&
					((int32(d.DTRead32((fp + 48)))) ==
						(int32(d.DTRead32((fp + 60))))) {
					bb = 24
				} else {
					bb = 25
				}
			}
		case 23:
			{
				bb = 21
			}
		case 24:
			{
				d.DTWrite8((fp + 31), 1)
				bb = 25
			}
		case 25:
			{
				bb = 23
			}
		case 26:
			{
				d.DTWrite32(
					d.DTRead32((fp + 0)),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				d.DTWrite32(
					(fp + 4),
					(uint32(((int32(d.DTRead32((fp + 4)))) + 1))))
				d.DTWrite32(
					(fp + 0),
					(d.DTRead32((fp + 0)) + 4))
				bb = 27
			}
		case 27:
			{
				if (int32((int8(d.DTRead8((fp + 31)))))) == 1 {
					bb = 28
				} else {
					bb = 29
				}
			}
		case 28:
			{
				{
					a0 := (func() uint32 {

						t1 := d.DTRead32((fp + 32))
						d.DTWrite32((fp + 32), (t1 + 4))
						return uint32(t1)
					}())
					a1 := (uint32((int32(d.DTRead32((fp + 12))))))
					d.DTWrite32(a0, a1)
				}
				bb = 29
			}
		case 29:
			{
				v7 = d.DTRead32((fp + 16))
				bb = 7
			}
		case 30:
			{
				v15 = 0
				v16 = 9999
				d.DTWrite32((fp + 0), 0)
				v17 = (fp + 116)
				bb = 32
			}
		case 31:
			{
				v58 = (uint32(((int32(d.DTRead32((fp + 40)))) + 3600)))
				v59 = 0
				v60 = 0
				v61 = (fp + 116)
				bb = 151
			}
		case 32:
			{
				v18 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v17))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v19 = (int32(((((int64((uint32(((uint64(v18)) >> 32))))) ^ v18) - (int64((uint32(((uint64(v18)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v17))))) + 3728)))))) - (int32(d.DTRead32((fp + 60)))))))))))
				if v19 < v16 {
					bb = 35
				} else {
					bb = 36
				}
			}
		case 33:
			{
				if v15 < (int32(d.DTRead32((fp + 4)))) {
					bb = 32
				} else {
					bb = 34
				}
			}
		case 34:
			{
				v20 = d.DTRead32((fp + 76))
				v21 = 0
				d.DTWrite32((fp + 16), 0)
				d.DTWrite32(
					(fp + 64),
					(uint32((int32(d.DTRead32(((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				v22 = (((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32((fp + 64)))))) + 3600)
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32((fp + 64)))))) + 3724)))))))))
				v23 = ((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56)))))
				d.DTWrite32(
					(fp + 48),
					(uint32((int32(d.DTRead32((uint32((v22 + 128)))))))))
				v24 = ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56))))) + (int32(d.DTRead32((fp + 68))))))))
				v25 = (((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48))))) + (int32(d.DTRead32((fp + 80)))))
				if ((int32(d.DTRead32((fp + 24)))) + (int32(d.DTRead32((fp + 48))))) <
					v25 {
					bb = 37
				} else {
					bb = 38
				}
			}
		case 35:
			{
				v16 = v19
				d.DTWrite32((fp + 0), (uint32(v15)))
				bb = 36
			}
		case 36:
			{
				v15 = (v15 + 1)
				v17 = (v17 + 4)
				bb = 33
			}
		case 37:
			{
				v26 = (uint32((20 * v24)))
				d.DTWrite32((fp + 32), (uint32((v25 - v24))))
				bb = 39
			}
		case 38:
			{
				d.DTWrite32((fp + 8), 9999)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 12), 0)
				if v21 > 0 {
					bb = 58
				} else {
					bb = 59
				}
			}
		case 39:
			{
				if 1 != 0 {
					bb = 40
				} else {
					bb = 41
				}
			}
		case 40:
			{
				if v23 < (int32(d.DTRead32((fp + 0)))) {
					bb = 42
				} else {
					bb = 43
				}
			}
		case 41:
			{
				d.DTWrite32((fp + 16), (uint32(v21)))
				bb = 38
			}
		case 42:
			{
				v27 = ((fp + 336) + ((uint32(v21)) * 4))
				bb = 44
			}
		case 43:
			{
				v26 = (v26 + 20)
				if !(func() int32 {

					t2 := ((int32(d.DTRead32((fp + 32)))) - 1)
					d.DTWrite32((fp + 32), (uint32(t2)))
					return int32(t2)
				}() != 0) {
					bb = 55
				} else {
					bb = 56
				}
			}
		case 44:
			{
				if (int32(d.DTRead32(v20))) != 0 {
					bb = 47
				} else {
					bb = 48
				}
			}
		case 45:
			{
				if v23 < (int32(d.DTRead32((fp + 0)))) {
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
				if (v26 < 400) && ((uint32(v23)) < 20) {
					bb = 49
				} else {
					bb = 50
				}
			}
		case 48:
			{
				v20 = (v20 + 4)
				v23 = (v23 + 1)
				bb = 45
			}
		case 49:
			{
				v28 = ((uint32(v23)) + v26)
				if (int32(d.DTRead32(
					((uint32((int32(d.DTRead32((fp + 52)))))) + (4 * ((uint32(v23)) + v26)))))) !=
					(-(1)) {
					bb = 51
				} else {
					bb = 52
				}
			}
		case 50:
			{
				bb = 48
			}
		case 51:
			{
				v29 = (int32(d.DTRead32(
					(((uint32((int32(d.DTRead32((fp + 52)))))) + (4 * v28)) + 3200))))
				if (v29 == (-(1))) ||
					(v29 == (int32(d.DTRead32((fp + 84))))) {
					bb = 53
				} else {
					bb = 54
				}
			}
		case 52:
			{
				bb = 50
			}
		case 53:
			{
				d.DTWrite32(v27, v28)
				v21 = (v21 + 1)
				v27 = (v27 + 4)
				bb = 54
			}
		case 54:
			{
				bb = 52
			}
		case 55:
			{
				bb = 41
			}
		case 56:
			{
				v23 = ((int32(d.DTRead32((fp + 40)))) + (int32(d.DTRead32((fp + 56)))))
				bb = 39
			}
		case 57:
			{
				bb = 56
			}
		case 58:
			{
				d.DTWrite32((fp + 20), (fp + 336))
				bb = 60
			}
		case 59:
			{
				v36 = (int32(d.DTRead32((fp + 52))))
				v37 = d.DTRead32((fp + 76))
				d.DTWrite32(
					(fp + 20),
					(uint32((int32(d.DTRead32(((fp + 336) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))))
				d.DTWrite32(
					(fp + 44),
					(uint32(DTCdivI32((int32(d.DTRead32((fp + 20)))), 20))))
				v38 = ((int32(d.DTRead32((fp + 24)))) + DTCdivI32((int32(d.DTRead32((fp + 20)))), 20))
				v39 = (DTCremI32((int32(d.DTRead32((fp + 20)))), 20) + (int32(d.DTRead32((fp + 56)))))
				d.DTWrite32(
					(fp + 16),
					(uint32(DTCremI32((int32(d.DTRead32((fp + 20)))), 20))))
				d.DTWrite32((fp + 56), (uint32(v39)))
				v40 = (v39 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((v39 + (int32(d.DTRead32((fp + 68))))))))
				if v38 < (v38 + (int32(d.DTRead32((fp + 80))))) {
					bb = 68
				} else {
					bb = 69
				}
			}
		case 60:
			{
				v30 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					(-(20)))
				v31 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 40)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					20)))))
				v32 = (uint32(dt16130_abs((v30 + (int32(d.DTRead32((fp + 48))))))))
				v33 = dt16130_abs((int32((v31 - v32))))
				v34 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 20))))),
					20))) + dt16130_abs(((int32(d.DTRead32((fp + 60)))) + v30))))) + (6 * (v32 + v31)))))
				if v34 >= (int32(d.DTRead32((fp + 8)))) {
					bb = 63
				} else {
					bb = 65
				}
			}
		case 61:
			{
				if v35 {
					bb = 60
				} else {
					bb = 62
				}
			}
		case 62:
			{
				bb = 59
			}
		case 63:
			{
				if (v34 == (int32(d.DTRead32((fp + 8))))) &&
					(v33 < (int32(d.DTRead32((fp + 4))))) {
					bb = 66
				} else {
					bb = 67
				}
			}
		case 64:
			{
				v35 = (func() int32 {

					t3 := ((int32(d.DTRead32((fp + 12)))) + 1)
					d.DTWrite32((fp + 12), (uint32(t3)))
					return int32(t3)
				}() < (int32(d.DTRead32((fp + 16)))))
				d.DTWrite32(
					(fp + 20),
					(d.DTRead32((fp + 20)) + 4))
				bb = 61
			}
		case 65:
			{
				d.DTWrite32((fp + 8), (uint32(v34)))
				d.DTWrite32((fp + 4), (uint32(v33)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 64
			}
		case 66:
			{
				d.DTWrite32((fp + 4), (uint32(v33)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 67
			}
		case 67:
			{
				bb = 64
			}
		case 68:
			{
				v41 = (uint32((20 * v38)))
				d.DTWrite32(
					(fp + 32),
					(uint32((int32(d.DTRead32((fp + 80)))))))
				bb = 70
			}
		case 69:
			{
				d.DTWrite32((uint32((v36 + 7400))), 0)
				v44 = ((int32(d.DTRead32((fp + 24)))) & 15)
				d.DTWrite32((fp + 24), (uint32(v44)))
				d.DTWrite32((fp + 64), (uint32((16 * v44))))
				d.DTWrite32((fp + 8), d.DTRead32((fp + 76)))
				v45 = (v39 + (int32(d.DTRead32((fp + 68)))))
				d.DTWrite32(
					(fp + 0),
					(uint32((v39 + (int32(d.DTRead32((fp + 68))))))))
				if v38 < (v38 + (int32(d.DTRead32((fp + 80))))) {
					bb = 86
				} else {
					bb = 87
				}
			}
		case 70:
			{
				v42 = (uint32(v39))
				if v39 < v40 {
					bb = 73
				} else {
					bb = 74
				}
			}
		case 71:
			{
				if (int32(d.DTRead32((fp + 32)))) != 0 {
					bb = 70
				} else {
					bb = 72
				}
			}
		case 72:
			{
				bb = 69
			}
		case 73:
			{
				bb = 75
			}
		case 74:
			{
				v41 = (v41 + 20)
				d.DTWrite32(
					(fp + 32),
					(uint32(((int32(d.DTRead32((fp + 32)))) - 1))))
				bb = 71
			}
		case 75:
			{
				if (int32(d.DTRead32(v37))) != 0 {
					bb = 78
				} else {
					bb = 79
				}
			}
		case 76:
			{
				if (int32(v42)) < (int32(d.DTRead32((fp + 0)))) {
					bb = 75
				} else {
					bb = 77
				}
			}
		case 77:
			{
				v39 = (int32(d.DTRead32((fp + 56))))
				bb = 74
			}
		case 78:
			{
				if (v41 < 400) && (v42 < 20) {
					bb = 80
				} else {
					bb = 81
				}
			}
		case 79:
			{
				v40 = (int32(d.DTRead32((fp + 0))))
				v37 = (v37 + 4)
				v42 = (v42 + 1)
				bb = 76
			}
		case 80:
			{
				v43 = (int32(d.DTRead32(
					(((uint32(v36)) + (4 * (v41 + v42))) + 3200))))
				if v43 != (-(1)) {
					bb = 82
				} else {
					bb = 83
				}
			}
		case 81:
			{
				bb = 79
			}
		case 82:
			{
				if (v43 - 5) == (int32(d.DTRead32((fp + 64)))) {
					bb = 84
				} else {
					bb = 85
				}
			}
		case 83:
			{
				bb = 81
			}
		case 84:
			{
				d.DTWrite32((fp + 24), (uint32((int32(d.DTRead32(v37))))))
				bb = 85
			}
		case 85:
			{
				v36 = (int32(d.DTRead32((fp + 52))))
				bb = 83
			}
		case 86:
			{
				v46 = (uint32((20 * v38)))
				d.DTWrite32(
					(fp + 32),
					(uint32((int32(d.DTRead32((fp + 80)))))))
				bb = 88
			}
		case 87:
			{
				if v44 != 15 {
					bb = 104
				} else {
					bb = 105
				}
			}
		case 88:
			{
				v47 = (uint32(v39))
				if v39 < v45 {
					bb = 91
				} else {
					bb = 92
				}
			}
		case 89:
			{
				if (int32(d.DTRead32((fp + 32)))) != 0 {
					bb = 88
				} else {
					bb = 90
				}
			}
		case 90:
			{
				v44 = (int32(d.DTRead32((fp + 24))))
				bb = 87
			}
		case 91:
			{
				bb = 93
			}
		case 92:
			{
				v46 = (v46 + 20)
				d.DTWrite32(
					(fp + 32),
					(uint32(((int32(d.DTRead32((fp + 32)))) - 1))))
				bb = 89
			}
		case 93:
			{
				if ((((int32(d.DTRead32((fp + 64)))) &
					(int32(d.DTRead32(d.DTRead32((fp + 8)))))) !=
					0) &&
					(v46 < 400)) &&
					(v47 < 20) {
					bb = 96
				} else {
					bb = 97
				}
			}
		case 94:
			{
				if (int32(v47)) < (int32(d.DTRead32((fp + 0)))) {
					bb = 93
				} else {
					bb = 95
				}
			}
		case 95:
			{
				v39 = (int32(d.DTRead32((fp + 56))))
				bb = 92
			}
		case 96:
			{
				v48 = (v46 + v47)
				if (v46 + v47) !=
					(uint32((int32(d.DTRead32((fp + 20)))))) {
					bb = 98
				} else {
					bb = 99
				}
			}
		case 97:
			{
				v45 = (int32(d.DTRead32((fp + 0))))
				v47 = (v47 + 1)
				d.DTWrite32(
					(fp + 8),
					(d.DTRead32((fp + 8)) + 4))
				bb = 94
			}
		case 98:
			{
				v49 = (int32(d.DTRead32(
					(((uint32(v36)) + (4 * v48)) + 3200))))
				v50 = (0 != 0)
				d.DTWrite32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((uint32((v36 + 7400)))))))) + 6800))),
					(uint32((int32((v48 + 400))))))
				if v49 != (-(1)) {
					bb = 100
				} else {
					bb = 101
				}
			}
		case 99:
			{
				bb = 97
			}
		case 100:
			{
				v50 = (v49 >= 5)
				bb = 101
			}
		case 101:
			{
				d.DTWrite32(
					(uint32((v36 + 7400))),
					(uint32(((int32(d.DTRead32((uint32((v36 + 7400)))))) + 1))))
				if v50 {
					bb = 102
				} else {
					bb = 103
				}
			}
		case 102:
			{
				d.DTInvoke(0x10009e90, DTContext{This: uint32(this), A2: int32((int32(d.DTRead32((fp + 84))))), A3: int32((v49 - 5)), A4: int32(66)})
				bb = 103
			}
		case 103:
			{
				bb = 99
			}
		case 104:
			{
				t4 := v44
				switch t4 {
				case 1:
					bb = 107
				case 2:
					bb = 108
				case 4:
					bb = 109
				case 8:
					bb = 110
				default:
					bb = 111
				}
			}
		case 105:
			{
				v51 = (int32(d.DTRead32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((fp + 20)))))) + 1600))))))
				if v51 == (-(1)) {
					bb = 119
				} else {
					bb = 120
				}
			}
		case 106:
			{
				bb = 117
			}
		case 107:
			{
				v51 = 0
				bb = 106
			}
		case 108:
			{
				v51 = 1
				bb = 106
			}
		case 109:
			{
				v51 = 2
				bb = 106
			}
		case 110:
			{
				v51 = 3
				bb = 106
			}
		case 111:
			{
				v51 = (int32(d.DTRead32((fp + 92))))
				bb = 106
			}
		case 112:
			{
				bb = 108
			}
		case 113:
			{
				bb = 109
			}
		case 114:
			{
				bb = 110
			}
		case 115:
			{
				bb = 111
			}
		case 116:
			{
				bb = 106
			}
		case 117:
			{
				v56 = (int32(d.DTRead32(
					(uint32(((v36 + (4 * (int32(d.DTRead32((fp + 20)))))) + 1600))))))
				if v56 == (-(1)) {
					bb = 141
				} else {
					bb = 142
				}
			}
		case 118:
			{
				bb = 105
			}
		case 119:
			{
				v51 = (int32(d.DTRead32((fp + 88))))
				bb = 120
			}
		case 120:
			{
				v52 = ((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44)))))
				v53 = ((int32(d.DTRead32((fp + 40)))) - (int32(d.DTRead32((fp + 16)))))
				v54 = dt16130_abs(((int32(d.DTRead32((fp + 48)))) - (int32(d.DTRead32((fp + 44))))))
				v55 = dt16130_abs(((int32(d.DTRead32((fp + 40)))) - (int32(d.DTRead32((fp + 16))))))
				if v55 == v54 {
					bb = 121
				} else {
					bb = 123
				}
			}
		case 121:
			{
				if !(v51 != 0) {
					bb = 124
				} else {
					bb = 125
				}
			}
		case 122:
			{
				if v53 >= 0 {
					v51 = 1
				} else {
					v51 = 3
				}
				bb = 117
			}
		case 123:
			{
				if v55 < v54 {
					bb = 147
				} else {
					bb = 148
				}
			}
		case 124:
			{
				if v52 > 0 {
					bb = 126
				} else {
					bb = 127
				}
			}
		case 125:
			{
				if v51 == 1 {
					bb = 129
				} else {
					bb = 130
				}
			}
		case 126:
			{
				if v53 >= 0 {
					v51 = 1
				} else {
					v51 = 3
				}
				bb = 127
			}
		case 127:
			{
				bb = 117
			}
		case 128:
			{
				bb = 125
			}
		case 129:
			{
				if v53 < 0 {
					bb = 131
				} else {
					bb = 132
				}
			}
		case 130:
			{
				if v51 != 2 {
					bb = 134
				} else {
					bb = 135
				}
			}
		case 131:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 132
			}
		case 132:
			{
				bb = 117
			}
		case 133:
			{
				bb = 130
			}
		case 134:
			{
				if (v51 == 3) && (v53 > 0) {
					bb = 136
				} else {
					bb = 137
				}
			}
		case 135:
			{
				if v52 >= 0 {
					bb = 139
				} else {
					bb = 140
				}
			}
		case 136:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 137
			}
		case 137:
			{
				bb = 117
			}
		case 138:
			{
				bb = 135
			}
		case 139:
			{
				bb = 117
			}
		case 140:
			{
				bb = 122
			}
		case 141:
			{
				v56 = (int32(d.DTRead32((fp + 88))))
				bb = 142
			}
		case 142:
			{
				if v51 == v56 {
					bb = 143
				} else {
					bb = 144
				}
			}
		case 143:
			{
				v51 = (-(1))
				bb = 144
			}
		case 144:
			{
				v57 = d.DTRead32((fp + 72))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1544),
					(uint32((int32(d.DTRead32((fp + 16)))))))
				d.DTWrite32((d.DTRead32((fp + 72)) + 1540), 2)
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1548),
					(uint32((int32(d.DTRead32((fp + 44)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1552),
					(uint32((int32(d.DTRead32((fp + 20)))))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1556),
					(uint32(v51)))
				bb = 145
			}
		case 145:
			{
				d.DTWrite32(
					(v57 + 1468),
					(uint32((int32(d.DTRead32((fp + 84)))))))
				v76 = (int32(d.DTRead32((v57 + 2072))))
				d.DTWrite32((v57 + 1464), 1)
				d.DTWrite32((v57 + 1472), 7)
				d.DTWrite32((v57 + 1476), 4)
				d.DTWrite32((v57 + 1500), (uint32((dt16130_bool(v76 > 0)))))
				d.DTWrite8(a2, uint8(dt16130_bool(v76 > 0)))
				return 0
			}
		case 146:
			{
				bb = 140
			}
		case 147:
			{
				if v52 >= 0 {
					v51 = 2
				} else {
					v51 = 0
				}
				bb = 117
			}
		case 148:
			{
				bb = 122
			}
		case 149:
			{
				bb = 148
			}
		case 150:
			{
				bb = 31
			}
		case 151:
			{
				if ((int32(d.DTRead32(v58))) == 1) &&
					((int32(d.DTRead32((v58 + 116)))) != 99) {
					bb = 154
				} else {
					bb = 155
				}
			}
		case 152:
			{
				if v60 < 20 {
					bb = 151
				} else {
					bb = 153
				}
			}
		case 153:
			{
				d.DTWrite32((fp + 4), (uint32(v59)))
				v62 = 0
				v63 = 9999
				d.DTWrite32((fp + 0), 0)
				if (int32(d.DTRead32((fp + 4)))) > 0 {
					bb = 156
				} else {
					bb = 157
				}
			}
		case 154:
			{
				d.DTWrite32(v61, (uint32(v60)))
				v59 = (v59 + 1)
				v61 = (v61 + 4)
				bb = 155
			}
		case 155:
			{
				v58 = (v58 + 156)
				v60 = (v60 + 1)
				bb = 152
			}
		case 156:
			{
				v64 = (fp + 116)
				bb = 158
			}
		case 157:
			{
				v67 = (int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))) + 3728))))))
				d.DTWrite32(
					(fp + 40),
					(uint32((int32(d.DTRead32(
						(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(
							((fp + 116) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4))))))) + 3724)))))))))
				v68 = 0
				v69 = (int32(d.DTRead32((uint32(((int32(d.DTRead32((fp + 52)))) + 6440))))))
				d.DTWrite32((fp + 16), 0)
				if v69 > 0 {
					bb = 163
				} else {
					bb = 164
				}
			}
		case 158:
			{
				v65 = (int64(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v64))))) + 3724)))))) - (int32(d.DTRead32((fp + 44)))))))
				v66 = (int32(((((int64((uint32(((uint64(v65)) >> 32))))) ^ v65) - (int64((uint32(((uint64(v65)) >> 32)))))) + (int64(dt16130_abs(((int32(d.DTRead32(
					(uint32((((int32(d.DTRead32((fp + 40)))) + (156 * (int32(d.DTRead32(v64))))) + 3728)))))) - (int32(d.DTRead32((fp + 60)))))))))))
				if v66 < v63 {
					bb = 161
				} else {
					bb = 162
				}
			}
		case 159:
			{
				if v62 < (int32(d.DTRead32((fp + 4)))) {
					bb = 158
				} else {
					bb = 160
				}
			}
		case 160:
			{
				bb = 157
			}
		case 161:
			{
				v63 = v66
				d.DTWrite32((fp + 0), (uint32(v62)))
				bb = 162
			}
		case 162:
			{
				v62 = (v62 + 1)
				v64 = (v64 + 4)
				bb = 159
			}
		case 163:
			{
				d.DTMemcpy(
					(fp + 336),
					d.DTRead32((fp + 92)),
					(uint32((4 * v69))))
				v68 = v69
				d.DTWrite32((fp + 16), (uint32(v69)))
				bb = 164
			}
		case 164:
			{
				d.DTWrite32((fp + 8), 9999)
				d.DTWrite32((fp + 4), 0)
				d.DTWrite32((fp + 0), 0)
				d.DTWrite32((fp + 12), 0)
				if v68 > 0 {
					bb = 165
				} else {
					bb = 166
				}
			}
		case 165:
			{
				d.DTWrite32((fp + 24), (fp + 336))
				bb = 167
			}
		case 166:
			{
				v75 = (int32(d.DTRead32(((fp + 336) + ((uint32((int32(d.DTRead32((fp + 0)))))) * 4)))))
				d.DTWrite32((d.DTRead32((fp + 72)) + 1540), 2)
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1552),
					(uint32(v75)))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1556),
					(uint32(4294967295)))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1544),
					(uint32(DTCremI32(v75, 20))))
				d.DTWrite32(
					(d.DTRead32((fp + 72)) + 1548),
					(uint32(DTCdivI32(v75, 20))))
				v57 = d.DTRead32((fp + 72))
				bb = 145
			}
		case 167:
			{
				v70 = (uint32(dt16130_abs(((int32(d.DTRead32((fp + 40)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					20)))))
				v71 = DTCdivI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					(-(20)))
				v72 = (uint32(dt16130_abs((v71 + v67))))
				v73 = dt16130_abs((int32((v70 - v72))))
				v74 = (int32(((uint32((dt16130_abs(((int32(d.DTRead32((fp + 44)))) - DTCremI32(
					(int32(d.DTRead32(d.DTRead32((fp + 24))))),
					20))) + dt16130_abs((v71 + (int32(d.DTRead32((fp + 60))))))))) + (6 * (v72 + v70)))))
				if v74 >= (int32(d.DTRead32((fp + 8)))) {
					bb = 170
				} else {
					bb = 172
				}
			}
		case 168:
			{
				if v35 {
					bb = 167
				} else {
					bb = 169
				}
			}
		case 169:
			{
				bb = 166
			}
		case 170:
			{
				if (v74 == (int32(d.DTRead32((fp + 8))))) &&
					(v73 < (int32(d.DTRead32((fp + 4))))) {
					bb = 173
				} else {
					bb = 174
				}
			}
		case 171:
			{
				v35 = (func() int32 {

					t5 := ((int32(d.DTRead32((fp + 12)))) + 1)
					d.DTWrite32((fp + 12), (uint32(t5)))
					return int32(t5)
				}() < (int32(d.DTRead32((fp + 16)))))
				d.DTWrite32(
					(fp + 24),
					(d.DTRead32((fp + 24)) + 4))
				bb = 168
			}
		case 172:
			{
				d.DTWrite32((fp + 8), (uint32(v74)))
				d.DTWrite32((fp + 4), (uint32(v73)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 171
			}
		case 173:
			{
				d.DTWrite32((fp + 4), (uint32(v73)))
				d.DTWrite32(
					(fp + 0),
					(uint32((int32(d.DTRead32((fp + 12)))))))
				bb = 174
			}
		case 174:
			{
				bb = 171
			}
		case 175:
			{
				return 0
			}
		default:
			panic("unreachable")
		}
	}

}

func init() {
	DTRegisterMethod(0x10016130, func(d *DTRuntime, c DTContext) { d.DT16130_f_10016130(c.This) })
	DTRegisterMethod(0x10016180, func(d *DTRuntime, c DTContext) { d.DT16130_f_10016180(c.This) })
	DTRegisterMethod(0x100163e0, func(d *DTRuntime, c DTContext) { d.DT16130_f_100163e0(c.This) })
	DTRegisterMethod(0x10016400, func(d *DTRuntime, c DTContext) { d.DT16130_f_10016400(c.This) })
	DTRegisterMethod(0x10016450, func(d *DTRuntime, c DTContext) { d.DT16130_f_10016450(c.This) })
	DTRegisterMethod(0x100164b0, func(d *DTRuntime, c DTContext) { d.DT16130_f_100164b0(c.This) })
	DTRegisterMethod(0x10016510, func(d *DTRuntime, c DTContext) { d.DT16130_f_10016510(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x100165d0, func(d *DTRuntime, c DTContext) { d.DT16130_f_100165d0(c.This) })
	DTRegisterMethod(0x10016930, func(d *DTRuntime, c DTContext) { d.DT16130_f_10016930(c.This) })
	DTRegisterMethod(0x10016940, func(d *DTRuntime, c DTContext) { d.DT16130_f_10016940(c.This) })
	DTRegisterMethod(0x10016ab0, func(d *DTRuntime, c DTContext) { d.DT16130_f_10016ab0(c.This) })
	DTRegisterMethod(0x10016ca0, func(d *DTRuntime, c DTContext) { d.DT16130_f_10016ca0(c.This) })
	DTRegisterMethod(0x10016cb0, func(d *DTRuntime, c DTContext) { d.DT16130_f_10016cb0(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x10016cf0, func(d *DTRuntime, c DTContext) { d.DT16130_f_10016cf0(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x10016e70, func(d *DTRuntime, c DTContext) { d.DT16130_f_10016e70(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x10016ff0, func(d *DTRuntime, c DTContext) { d.DT16130_f_10016ff0(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x100172b0, func(d *DTRuntime, c DTContext) { d.DT16130_f_100172b0(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x10017790, func(d *DTRuntime, c DTContext) { d.DT16130_f_10017790(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x10017ba0, func(d *DTRuntime, c DTContext) { d.DT16130_f_10017ba0(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x10017fb0, func(d *DTRuntime, c DTContext) { d.DT16130_f_10017fb0(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x10018250, func(d *DTRuntime, c DTContext) { d.DT16130_f_10018250(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x10018290, func(d *DTRuntime, c DTContext) { d.DT16130_f_10018290(c.This, c.A2, uint32(c.A3)) })
	DTRegisterMethod(0x10018320, func(d *DTRuntime, c DTContext) { d.DT16130_f_10018320(c.This, c.A2, uint32(c.A3)) })
	DTRegisterMethod(0x10018380, func(d *DTRuntime, c DTContext) { d.DT16130_f_10018380(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x100183c0, func(d *DTRuntime, c DTContext) { d.DT16130_f_100183c0(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x10018400, func(d *DTRuntime, c DTContext) { d.DT16130_f_10018400(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x10018440, func(d *DTRuntime, c DTContext) { d.DT16130_f_10018440(c.This) })
	DTRegisterMethod(0x10019340, func(d *DTRuntime, c DTContext) { d.DT16130_f_10019340(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x10019d80, func(d *DTRuntime, c DTContext) { d.DT16130_f_10019d80(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x1001a7c0, func(d *DTRuntime, c DTContext) { d.DT16130_f_1001a7c0(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x1001b200, func(d *DTRuntime, c DTContext) { d.DT16130_f_1001b200(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x1001bca0, func(d *DTRuntime, c DTContext) {
		d.DT16130_f_1001bca0(c.This, c.A2, c.A3, uint32(c.A4), uint32(c.A5), c.A6, uint32(c.A7), uint32(c.A8), uint32(c.A9))
	})
	DTRegisterMethod(0x1001beb0, func(d *DTRuntime, c DTContext) { d.DT16130_f_1001beb0(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x1001c200, func(d *DTRuntime, c DTContext) { d.DT16130_f_1001c200(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x1001cc40, func(d *DTRuntime, c DTContext) { d.DT16130_f_1001cc40(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x1001d680, func(d *DTRuntime, c DTContext) { d.DT16130_f_1001d680(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x1001db20, func(d *DTRuntime, c DTContext) { d.DT16130_f_1001db20(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x1001e560, func(d *DTRuntime, c DTContext) { d.DT16130_f_1001e560(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x1001efb0, func(d *DTRuntime, c DTContext) { d.DT16130_f_1001efb0(c.This, uint32(c.A2)) })
	DTRegisterMethod(0x1001fa00, func(d *DTRuntime, c DTContext) { d.DT16130_f_1001fa00(c.This, uint32(c.A2)) })
}
