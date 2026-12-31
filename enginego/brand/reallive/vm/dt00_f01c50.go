// Port of siglus_rs crates/reallive/src/dt00/code/f01c50.rs: the native
// functions at 0x10001C50..=0x100048F0 of dt00.dll (save/load state blocks,
// the menu's entity list, and the sprite/entity bookkeeping of the RPG).
//
// Every function is a method on *DTRuntime installed by entry address in
// init(); dt00.go holds the runtime, the flat memory and DTRegisterMethod.
// Integer semantics follow the Rust port exactly: int32 arithmetic wraps and
// every access goes through DTRead32/DTWrite32, which drop unmapped addresses.

package vm

// dt01c50Shl reproduces x86/Rust wrapping_shl: the hardware masks the shift
// count to five bits, while a Go shift by 32 or more yields zero.
func dt01c50Shl(value int32, count uint32) int32 {
	return int32(uint32(value) << (count & 31))
}

// dt01c50Bool32 widens a C comparison to int: true is 1, false is 0.
func dt01c50Bool32(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

func init() {
	DTRegisterMethod(0x10001c50, func(d *DTRuntime, c DTContext) { d.DT01c50_f10001c50(c.This) })
	DTRegisterMethod(0x10001c60, func(d *DTRuntime, c DTContext) { d.DT01c50_f10001c60() })
	DTRegisterMethod(0x10001c70, func(d *DTRuntime, c DTContext) { d.DT01c50_f10001c70(c.This, c.A2) })
	DTRegisterMethod(0x10001c80, func(d *DTRuntime, c DTContext) { d.DT01c50_f10001c80(c.This) })
	DTRegisterMethod(0x10001d00, func(d *DTRuntime, c DTContext) { d.DT01c50_f10001d00(c.This) })
	DTRegisterMethod(0x10001d80, func(d *DTRuntime, c DTContext) { d.DT01c50_f10001d80(c.This) })
	DTRegisterMethod(0x10001dc0, func(d *DTRuntime, c DTContext) { d.DT01c50_f10001dc0(c.This, c.A2) })
	DTRegisterMethod(0x10001e10, func(d *DTRuntime, c DTContext) { d.DT01c50_f10001e10(c.This, c.A2) })
	DTRegisterMethod(0x10001e80, func(d *DTRuntime, c DTContext) { d.DT01c50_f10001e80(c.This) })
	DTRegisterMethod(0x10001ea0, func(d *DTRuntime, c DTContext) { d.DT01c50_f10001ea0(c.This) })
	DTRegisterMethod(0x10001eb0, func(d *DTRuntime, c DTContext) { d.DT01c50_f10001eb0(c.This) })
	DTRegisterMethod(0x10001f00, func(d *DTRuntime, c DTContext) { d.DT01c50_f10001f00(c.This) })
	DTRegisterMethod(0x10002060, func(d *DTRuntime, c DTContext) { d.DT01c50_f10002060(c.This) })
	DTRegisterMethod(0x10002120, func(d *DTRuntime, c DTContext) { d.DT01c50_f10002120(c.This) })
	DTRegisterMethod(0x100021c0, func(d *DTRuntime, c DTContext) { d.DT01c50_f100021c0(c.This) })
	DTRegisterMethod(0x10002210, func(d *DTRuntime, c DTContext) { d.DT01c50_f10002210(c.This) })
	DTRegisterMethod(0x10002330, func(d *DTRuntime, c DTContext) { d.DT01c50_f10002330(c.This) })
	DTRegisterMethod(0x10002350, func(d *DTRuntime, c DTContext) { d.DT01c50_f10002350(c.This, c.A2) })
	DTRegisterMethod(0x10002360, func(d *DTRuntime, c DTContext) { d.DT01c50_f10002360(c.This) })
	DTRegisterMethod(0x10002380, func(d *DTRuntime, c DTContext) { d.DT01c50_f10002380(c.This, c.A2, c.A3) })
	DTRegisterMethod(0x100027d0, func(d *DTRuntime, c DTContext) { d.DT01c50_f100027d0(c.This, c.A2, c.A3) })
	DTRegisterMethod(0x10002970, func(d *DTRuntime, c DTContext) { d.DT01c50_f10002970(c.This, c.A2, c.A3, c.A4, c.A5) })
	DTRegisterMethod(0x10002b10, func(d *DTRuntime, c DTContext) { d.DT01c50_f10002b10(c.This, c.A2, c.A3) })
	DTRegisterMethod(0x10002cc0, func(d *DTRuntime, c DTContext) { d.DT01c50_f10002cc0(c.This) })
	DTRegisterMethod(0x10002d20, func(d *DTRuntime, c DTContext) { d.DT01c50_f10002d20(c.This, c.A2, c.A3) })
	DTRegisterMethod(0x10003180, func(d *DTRuntime, c DTContext) { d.DT01c50_f10003180(c.This, c.A2, c.A3) })
	DTRegisterMethod(0x10003340, func(d *DTRuntime, c DTContext) { d.DT01c50_f10003340(c.This, c.A2, c.A3) })
	DTRegisterMethod(0x100035a0, func(d *DTRuntime, c DTContext) { d.DT01c50_f100035a0(c.This) })
	DTRegisterMethod(0x100035f0, func(d *DTRuntime, c DTContext) { d.DT01c50_f100035f0(c.This, c.A2, c.A3) })
	DTRegisterMethod(0x10003720, func(d *DTRuntime, c DTContext) { d.DT01c50_f10003720(c.This, c.A2, c.A3) })
	DTRegisterMethod(0x10003aa0, func(d *DTRuntime, c DTContext) { d.DT01c50_f10003aa0(c.This, c.A2, c.A3, c.A4) })
	DTRegisterMethod(0x10003b60, func(d *DTRuntime, c DTContext) { d.DT01c50_f10003b60(c.This, c.A2) })
	DTRegisterMethod(0x10003c50, func(d *DTRuntime, c DTContext) { d.DT01c50_f10003c50(c.This, c.A2) })
	DTRegisterMethod(0x10003ca0, func(d *DTRuntime, c DTContext) { d.DT01c50_f10003ca0(c.This, c.A2) })
	DTRegisterMethod(0x10003cf0, func(d *DTRuntime, c DTContext) { d.DT01c50_f10003cf0(c.This, c.A2, c.A3, c.A4) })
	DTRegisterMethod(0x10003f60, func(d *DTRuntime, c DTContext) { d.DT01c50_f10003f60(c.This) })
	DTRegisterMethod(0x100048b0, func(d *DTRuntime, c DTContext) { d.DT01c50_f100048b0(c.This) })
	DTRegisterMethod(0x100048d0, func(d *DTRuntime, c DTContext) { d.DT01c50_unknownLibname21(c.This) })
	DTRegisterMethod(0x100048e0, func(d *DTRuntime, c DTContext) { d.DT01c50_f100048e0(c.This, c.A2) })
	DTRegisterMethod(0x100048f0, func(d *DTRuntime, c DTContext) { d.DT01c50_f100048f0(c.This, c.A2) })
}

// ---- 0x10001C50..0x10001EB0: save/load slot blocks -------------------------

// 0x10001C50: clear the object's first word.
func (d *DTRuntime) DT01c50_f10001c50(this uint32) int32 {
	d.DTWrite32(this, 0)
	return 0
}

// 0x10001C60: no-op.
func (d *DTRuntime) DT01c50_f10001c60() int32 {
	return 0
}

// 0x10001C70: store an integer argument in the object's first word.
func (d *DTRuntime) DT01c50_f10001c70(this uint32, a2 int32) int32 {
	d.DTWrite32(this, uint32(a2))
	return 0
}

// 0x10001C80: reset five 64-byte save slots and the slot bookkeeping at
// +680..+1048.
func (d *DTRuntime) DT01c50_f10001c80(this uint32) int32 {
	v2 := d.DTRead32(d.DTRead32(d.DTRead32(this)) + 28)
	v3 := v2 + 360
	for v1 := int32(5); v1 != 0; v1-- {
		v4 := v3
		v5 := v3 + 60
		d.DTMemset(v4, 0, 60)
		d.DTWrite32(v5, 1)
		v3 = v5 + 4
	}
	d.DTMemset(v2+680, 0, 320)
	for off := uint32(1000); off <= 1048; off += 4 {
		d.DTWrite32(v2+off, 0)
	}
	return 0
}

// 0x10001D00: like 0x10001C80, but the slots are 64 bytes apart with only
// their first 60 bytes cleared.
func (d *DTRuntime) DT01c50_f10001d00(this uint32) int32 {
	v2 := d.DTRead32(d.DTRead32(d.DTRead32(this)) + 28)
	v3 := v2 + 360
	for v1 := int32(5); v1 != 0; v1-- {
		v4 := v3
		v3 += 64
		d.DTMemset(v4, 0, 60)
	}
	d.DTMemset(v2+680, 0, 320)
	for off := uint32(1000); off <= 1048; off += 4 {
		d.DTWrite32(v2+off, 0)
	}
	return 0
}

// 0x10001D80: a slot word is forced to 0 when its +20 flag is set, else 15.
func (d *DTRuntime) DT01c50_f10001d80(this uint32) int32 {
	v2 := int32(d.DTRead32(d.DTRead32(d.DTRead32(this))+28)) + 1000
	for v1 := int32(5); v1 != 0; v1-- {
		v3 := int32(0)
		if d.DTRead32(uint32(v2+20)) != 0 {
			v3 = -1
		}
		v2 += 4
		d.DTWrite32(uint32(v2-4), (uint32(v3)&0xFFFFFFF1)+15)
	}
	return 0
}

// 0x10001DC0: advance a save-slot cursor while it is below its limit.
func (d *DTRuntime) DT01c50_f10001dc0(this uint32, a2 int32) int32 {
	v2 := int32(d.DTRead32(d.DTRead32(d.DTRead32(this)) + 28))
	if int32(d.DTRead32(uint32(v2+1048))) == 1 {
		base := uint32(v2 + 4*a2)
		v3 := int32(d.DTRead32(base + 1000))
		if v3 < int32(d.DTRead32(base+1020))-1 {
			d.DTWrite32(base+1000, uint32(v3+1))
			return 0
		}
		d.DTWrite32(base+1000, 15)
	}
	return 0
}

// 0x10001E10: reload the current slot's cursor and limit from the tables.
func (d *DTRuntime) DT01c50_f10001e10(this uint32, a2 int32) int32 {
	v2 := d.DTRead32(d.DTRead32(d.DTRead32(this)) + 28)
	sel := int32(d.DTRead32(v2 + uint32(a2+250)*4))
	d.DTWrite32(v2+1040, d.DTRead32(v2+uint32(16*a2+90+sel)*4))
	v3 := d.DTRead32(v2 + uint32(16*a2+170+sel)*4)
	d.DTWrite32(v2+1048, 0)
	d.DTWrite32(v2+1044, v3)
	return 0
}

// 0x10001E80: constructor chain.
func (d *DTRuntime) DT01c50_f10001e80(this uint32) int32 {
	d.DT01c50_f10001c60()
	d.DT01c50_f10001ea0(this)
	return 0
}

// 0x10001EA0: clear two words.
func (d *DTRuntime) DT01c50_f10001ea0(this uint32) int32 {
	d.DTWrite32(this, 0)
	d.DTWrite32(this+4, 0)
	return 0
}

// 0x10001EB0: clear the three 100-byte name buffers and their counters.
func (d *DTRuntime) DT01c50_f10001eb0(this uint32) int32 {
	v2 := d.DTRead32(d.DTRead32(d.DTRead32(this)) + 28)
	d.DTMemset(v2+1080, 0, 100)
	d.DTMemset(v2+1180, 0, 100)
	d.DTMemset(v2+1280, 0, 100)
	d.DTWrite32(v2+1380, 0)
	d.DTWrite32(v2+1384, 0)
	d.DTWrite32(v2+1388, 0)
	return 0
}

// 0x10001F00: advance the enemy and party animation clocks and queue the
// entities whose animation wrapped past 1000 into the +1280 list.
func (d *DTRuntime) DT01c50_f10001f00(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	return d.dt01c50F10001f00Body(fp, this)
}

func (d *DTRuntime) dt01c50F10001f00Body(fp, this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v3 := d.DTRead32(uint32(v1 + 28))
	d.DTWrite32(fp, d.DTRead32(uint32(v1+12)))
	v4 := uint32(int32(d.DTRead32(fp)) + 3600)
	d.DTWrite32(v3+1380, 0)
	v5 := v3 + 1200
	for v2 := int32(0); v2 < 20; v2++ {
		if int32(d.DTRead32(v4)) == 1 && int32(d.DTRead32(v4+116)) != 99 {
			d.DTWrite32(v5-100, d.DTRead32(v4+136))
			v6 := int32(d.DTRead32(v4+108)) + 10 + int32(d.DTRead32(v4+136))
			d.DTWrite32(v4+136, uint32(v6))
			d.DTWrite32(v5, uint32(v6))
			v7 := int32(d.DTRead32(v4 + 136))
			if v7 > 1000 {
				d.DTWrite32(v4+136, uint32(v7-1000))
				t1 := int32(d.DTRead32(v3 + 1380))
				d.DTWrite32(v3+1380, uint32(t1+1))
				d.DTWrite32(v3+uint32(t1+320)*4, uint32(v2+5))
			}
		}
		v4 += 156
		v5 += 4
	}
	v9 := v3 + 1180
	v10 := uint32(int32(d.DTRead32(fp)) + 392)
	for v8 := int32(0); v8 < 5; v8++ {
		if int32(d.DTRead32(v10-392)) == 1 && int32(d.DTRead32(v10-20)) != 99 {
			d.DTWrite32(v9-100, d.DTRead32(v10))
			d.DTWrite32(v10, uint32(int32(d.DTRead32(v10))+(int32(d.DTRead32(v10-28))+10)))
			// f_100084b0 lives in another dt00 code file; dispatch it
			// through the registry like reallive_dll_func_call would.
			d.DTInvoke(0x100084b0, DTContext{This: d.DTRead32(this + 4), A2: 0, A3: v8, A4: int32(fp + 8)})
			v11 := int32(d.DTRead32(fp+8)) + int32(d.DTRead32(v10))
			d.DTWrite32(v10, uint32(v11))
			d.DTWrite32(v9, uint32(v11))
			if int32(d.DTRead32(v10)) > 1000 {
				d.DTWrite32(v10, uint32(int32(d.DTRead32(v10))-1000))
				t2 := int32(d.DTRead32(v3 + 1380))
				d.DTWrite32(v3+1380, uint32(t2+1))
				d.DTWrite32(v3+uint32(t2+320)*4, uint32(v8))
			}
		}
		v10 += 716
		v9 += 4
	}
	return 0
}

// 0x10002060: one bubble-sort pass group over the +1280 entity list,
// ordering by the +392/+2956 field of each entity.
func (d *DTRuntime) DT01c50_f10002060(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := int32(d.DTRead32(uint32(v1 + 12)))
	v3 := int32(d.DTRead32(uint32(v1 + 28)))
	v4 := int32(d.DTRead32(uint32(v3+1380))) - 1
	v12 := uint32(v3 + 1280)
	if v4 <= 0 {
		return 0
	}
	for {
		v5 := v12
		for v11 := v4; v11 != 0; v11-- {
			v6 := int32(d.DTRead32(v5))
			v7 := int32(d.DTRead32(v5 + 4))
			var v8, v9 int32
			if int32(d.DTRead32(v5)) >= 5 {
				v8 = int32(d.DTRead32(uint32(v2 + 156*int32(d.DTRead32(v5)) + 2956)))
			} else {
				v8 = int32(d.DTRead32(uint32(v2 + 716*int32(d.DTRead32(v5)) + 392)))
			}
			if v7 >= 5 {
				v9 = int32(d.DTRead32(uint32(v2 + 156*v7 + 2956)))
			} else {
				v9 = int32(d.DTRead32(uint32(v2 + 716*v7 + 392)))
			}
			if v9 < v8 {
				d.DTWrite32(v5, uint32(v7))
				d.DTWrite32(v5+4, uint32(v6))
			}
			v5 += 4
		}
		v4--
		if v4 <= 0 {
			break
		}
	}
	return 0
}

// 0x10002120: drop the entity at the cursor from the +1280 list and compact
// the tail down by one, then move to the next entry.
func (d *DTRuntime) DT01c50_f10002120(this uint32) int32 {
	v1 := int32(d.DTRead32(d.DTRead32(this)))
	v2 := int32(0)
	v3 := int32(d.DTRead32(uint32(v1 + 28)))
	v4 := int32(d.DTRead32(uint32(v1 + 12)))
	v5 := int32(d.DTRead32(uint32(v3+1380))) - 1
	v6 := int32(d.DTRead32(uint32(v3+1380))) == 1
	d.DTWrite32(uint32(v3+1380), uint32(v5))
	if !(v5 >= 0 && !v6) {
		return 0
	}
	i := uint32(v3 + 1280)
	for {
		var state uint32
		if int32(d.DTRead32(i)) >= 5 {
			state = uint32(v4 + 156*int32(d.DTRead32(i)) + 2936)
		} else {
			state = uint32(v4 + 716*int32(d.DTRead32(i)) + 372)
		}
		if int32(d.DTRead32(state)) == 99 {
			v8 := v2
			if v2 < v5-1 {
				v9 := i
				for v8 < int32(d.DTRead32(uint32(v3+1380)))-1 {
					v8++
					d.DTWrite32(v9, d.DTRead32(v9+4))
					v9 += 4
				}
			}
			v10 := int32(d.DTRead32(uint32(v3+1380))) - 1
			d.DTWrite32(uint32(v3+1380), uint32(v10))
			v5 = v10
		}
		v2++
		if v2 >= v5 {
			return 0
		}
		i += 4
	}
}

// 0x100021C0: split the current cursor into a page flag (+1384) and an
// in-page index (+1388).
func (d *DTRuntime) DT01c50_f100021c0(this uint32) int32 {
	v1 := d.DTRead32(d.DTRead32(d.DTRead32(this)) + 28)
	v2 := int32(d.DTRead32(v1 + (d.DTRead32(v1+1380)+319)*4))
	if v2 >= 5 {
		v2 -= 5
		d.DTWrite32(v1+1384, 1)
	} else {
		d.DTWrite32(v1+1384, 0)
	}
	d.DTWrite32(v1+1388, uint32(v2))
	return 0
}

// 0x10002210: collect the live party and enemy entities, sort them by their
// action value and scale the action gauges across the screen.
func (d *DTRuntime) DT01c50_f10002210(this uint32) int32 {
	fp := d.DTEnter(208)
	defer d.DTLeave(208)
	return d.dt01c50F10002210Body(fp, this)
}

func (d *DTRuntime) dt01c50F10002210Body(fp, this uint32) int32 {
	v1 := int32(0)
	v2 := int32(d.DTRead32(d.DTRead32(d.DTRead32(this)) + 12))
	d.DTWrite32(fp, uint32(v2))
	v4 := uint32(v2 + 364)
	for v3 := int32(0); v3 < 5; v3++ {
		if int32(d.DTRead32(v4-364)) == 1 && int32(d.DTRead32(v4+8)) != 99 {
			v5 := int32(d.DTRead32(v4))
			d.DTWrite32(fp+4+uint32(v1)*4, uint32(v3))
			t1 := v1
			v1 = t1 + 1
			d.DTWrite32(fp+4+uint32(t1+25)*4, uint32(v5))
		}
		v4 += 716
	}
	v6 := uint32(v2 + 3600)
	for i := int32(0); i < 20; i++ {
		if int32(d.DTRead32(v6)) == 1 && int32(d.DTRead32(v6+116)) != 99 {
			d.DTWrite32(fp+4+uint32(v1)*4, uint32(i+5))
			t2 := v1
			v1 = t2 + 1
			d.DTWrite32(fp+4+uint32(t2+25)*4, d.DTRead32(v6+108))
		}
		v6 += 156
	}
	// Bubble sort the (entity, key) pairs by key.
	for j := v1 - 1; j > 0; j-- {
		for k := int32(0); k < j; k++ {
			v10 := int32(d.DTRead32(fp + 4 + uint32(k+25)*4))
			v11 := int32(d.DTRead32(fp + 4 + uint32(k+26)*4))
			if v10 < v11 {
				v12 := int32(d.DTRead32(fp + 4 + uint32(k)*4))
				d.DTWrite32(fp+4+uint32(k)*4, d.DTRead32(fp+4+uint32(k+1)*4))
				v2 = int32(d.DTRead32(fp))
				d.DTWrite32(fp+4+uint32(k+25)*4, uint32(v11))
				d.DTWrite32(fp+4+uint32(k+1)*4, uint32(v12))
				d.DTWrite32(fp+4+uint32(k+26)*4, uint32(v10))
			}
		}
	}
	var v13 int32
	if v1 <= 0 {
		v13 = int32(d.DTRead32(fp))
	} else {
		v13 = DTCdivI32(850, v1)
	}
	if v1 > 0 {
		v14 := fp + 4
		v15 := int32(950)
		for {
			if int32(d.DTRead32(v14)) >= 5 {
				d.DTWrite32(uint32(v2+3600+156*int32(d.DTRead32(v14))-644), uint32(v15))
			} else {
				d.DTWrite32(uint32(v2+716*int32(d.DTRead32(v14))+392), uint32(v15))
			}
			v14 += 4
			v15 -= v13
			v1--
			if v1 == 0 {
				break
			}
		}
	}
	return 0
}

// ---- 0x10002330..0x10002CC0: script object construction ---------------------

// 0x10002330: constructor chain.
func (d *DTRuntime) DT01c50_f10002330(this uint32) int32 {
	d.DT01c50_f10001c60()
	d.DT01c50_f10001c50(this)
	return 0
}

// 0x10002350: store the owner and install the vtable pointers.
func (d *DTRuntime) DT01c50_f10002350(this uint32, a2 int32) int32 {
	d.DTWrite32(this, uint32(a2))
	d.DT01c50_f10002360(this)
	return 0
}

// 0x10002360: write the three native entry points the object dispatches to.
func (d *DTRuntime) DT01c50_f10002360(this uint32) int32 {
	d.DTWrite32(this+4, 0x10028050)
	d.DTWrite32(this+8, 0x10028370)
	d.DTWrite32(this+12, 0x100284D8)
	return 0
}

// 0x10002380: initialize one party member (a2==0) or enemy (a2==1) entity.
func (d *DTRuntime) DT01c50_f10002380(this uint32, a2, a3 int32) int32 {
	v3 := int32(d.DTRead32(d.DTRead32(d.DTRead32(this)) + 12))
	v22 := v3
	if a2 != 0 {
		if a2 == 1 {
			v21 := uint32(v3 + 156*a3 + 3600)
			d.DTWrite32(v21, 0)
			d.DTWrite32(v21+4, 0xFFFFFFFF)
			d.DTWrite32(v21+8, 1)
			d.DTMemset(v21+12, 0, 120) // +12..+128
			d.DTWrite32(v21+132, 0xFFFFFFFF)
			d.DTMemset(v21+136, 0, 20) // +136..+152
		}
		d.DTWrite32(uint32(v3+6800), 0)
		return 0
	}
	v4 := uint32(v3 + 716*a3)
	d.DTWrite32(v4, 0)
	d.DTWrite32(v4+4, 0)
	d.DTWrite32(v4+8, 1)
	d.DTWrite32(v4+12, 0xFFFFFFFF)
	d.DTMemset(v4+16, 0, 40)
	d.DTWrite32(v4+56, 1)
	switch a3 {
	case 0, 1, 2:
		d.DTWrite32(v4+12, 0)
		d.DTWrite32(v4+16, 1)
	case 3:
		d.DTWrite32(v4+12, 7)
		d.DTWrite32(v4+44, 1)
	case 4:
		d.DTWrite32(v4+12, 0xFFFFFFFF)
	}
	d.DTWrite32(v4+60, d.DTRead32(d.DTRead32(this+4)+uint32(8*int32(d.DTRead32(v4+8))+4)))
	d.DTWrite32(v4+64, 0)
	d.DTWrite32(v4+68, 0)
	d.DTMemset(v4+72, 255, 60)
	d.DTWrite32(v4+132, 0)
	d.DTMemset(v4+136, 0, 136) // +136..+268
	d.DTMemset(v4+272, 0, 60)
	d.DTMemset(v4+332, 0, 48) // +332..+376
	switch a3 {
	case 0:
		d.DTWrite32(v4+380, 4)
		d.DTWrite32(v4+384, 6)
	case 1:
		d.DTWrite32(v4+380, 4)
		d.DTWrite32(v4+384, 8)
	case 2:
		d.DTWrite32(v4+380, 4)
		d.DTWrite32(v4+384, 11)
	case 3:
		d.DTWrite32(v4+380, 4)
		d.DTWrite32(v4+384, 13)
	case 4:
		d.DTWrite32(v4+380, 4)
		d.DTWrite32(v4+384, 10)
	}
	d.DTWrite32(v4+396, d.DTRead32(v4+380))
	v5 := int32(d.DTRead32(v4 + 384))
	d.DTWrite32(v4+388, 1)
	d.DTWrite32(v4+400, uint32(v5))
	d.DTWrite32(v4+404, 1)
	d.DTWrite32(v4+392, 0)
	v6 := v4 + 468
	for v7 := int32(15); v7 != 0; v7-- {
		d.DTWrite32(v6-60, 0)
		addr := v6
		v6 += 4
		d.DTWrite32(addr, 0)
	}
	v8 := v4 + 536
	for v9 := int32(2); v9 != 0; v9-- {
		d.DTWrite32(v8-8, 0)
		addr := v8
		v8 += 4
		d.DTWrite32(addr, 0)
	}
	d.DTWrite32(v4+544, 0)
	d.DTWrite32(v4+548, 0)
	d.DTWrite32(v4+552, 0)
	d.DTWrite32(v4+556, 0)
	d.DTWrite32(v4+560, 0)
	d.DTWrite32(v4+564, 0)
	v10 := v4 + 576
	for v11 := int32(2); v11 != 0; v11-- {
		d.DTWrite32(v10-8, 0)
		d.DTWrite32(v10, 0)
		d.DTWrite32(v10+8, 0)
		v10 += 4
	}
	v12 := v4 + 604
	for v13 := int32(3); v13 != 0; v13-- {
		d.DTWrite32(v12-12, 0)
		d.DTWrite32(v12, 0)
		d.DTWrite32(v12+12, 0)
		v12 += 4
	}
	v14 := v4 + 636
	for v15 := int32(2); v15 != 0; v15-- {
		d.DTWrite32(v14-8, 0)
		addr := v14
		v14 += 4
		d.DTWrite32(addr, 0)
	}
	v16 := v4 + 656
	for v17 := int32(3); v17 != 0; v17-- {
		d.DTWrite32(v16-12, 0)
		addr := v16
		v16 += 4
		d.DTWrite32(addr, 0)
	}
	v18 := v4 + 676
	for v19 := int32(2); v19 != 0; v19-- {
		d.DTWrite32(v18-8, 0)
		addr := v18
		v18 += 4
		d.DTWrite32(addr, 0)
	}
	d.DTWrite32(v4+684, 0)
	d.DTWrite32(v4+688, 0)
	d.DTWrite32(v4+696, 0)
	d.DTWrite32(v4+700, 0)
	d.DTWrite32(v4+704, 0)
	d.DTWrite32(v4+708, 0)
	d.DTWrite32(v4+712, 0)
	d.DTWrite32(uint32(v22+6800), 0)
	return 0
}

// 0x100027D0: recompute one entity's derived stats (defense, gauges, totals).
func (d *DTRuntime) DT01c50_f100027d0(this uint32, a2, a3 int32) int32 {
	v3 := int32(d.DTRead32(d.DTRead32(this)))
	v4 := int32(d.DTRead32(uint32(v3 + 12)))
	v5 := int32(d.DTRead32(uint32(v3 + 16)))
	if a2 == 0 {
		v6 := uint32(v4 + 716*a3)
		v7 := int32(d.DTRead32(v6 + 132))
		d.DTWrite32(v6+220, uint32(int32(d.DTRead32(v6+68))+int32(d.DTRead32(v6+172))))
		v8 := int32(d.DTRead32(v6 + 180))
		d.DTWrite32(v6+224, 0)
		v9 := v7 + v8
		v10 := int32(d.DTRead32(v6 + 136))
		d.DTWrite32(v6+228, uint32(v9))
		v11 := v10 + int32(d.DTRead32(v6+184))
		v12 := int32(d.DTRead32(v6 + 140))
		d.DTWrite32(v6+232, uint32(v11))
		v13 := v12 + int32(d.DTRead32(v6+188))
		v14 := int32(d.DTRead32(v6 + 144))
		d.DTWrite32(v6+236, uint32(v13))
		v15 := v14 + int32(d.DTRead32(v6+192))
		v16 := int32(d.DTRead32(v6 + 148))
		d.DTWrite32(v6+240, uint32(v15))
		v17 := v16 + int32(d.DTRead32(v6+196))
		v18 := int32(d.DTRead32(v6 + 152))
		d.DTWrite32(v6+244, uint32(v17))
		v19 := v18 + int32(d.DTRead32(v6+200))
		v20 := int32(d.DTRead32(v6 + 156))
		d.DTWrite32(v6+248, uint32(v19))
		v21 := v20 + int32(d.DTRead32(v6+204))
		v22 := int32(d.DTRead32(v6 + 160))
		d.DTWrite32(v6+252, uint32(v21))
		v23 := v22 + int32(d.DTRead32(v6+208))
		v24 := int32(d.DTRead32(v6 + 164))
		d.DTWrite32(v6+256, uint32(v23))
		v25 := v24 + int32(d.DTRead32(v6+212))
		v26 := int32(d.DTRead32(v6+168)) + int32(d.DTRead32(v6+216))
		d.DTWrite32(v6+260, uint32(v25))
		d.DTWrite32(v6+264, uint32(v26))
		// Signed division by 10 as the compiler emits it: a 64-bit magic
		// multiply, then the sign fixup.
		x := int64(int32(d.DTRead32(uint32(v5 + 4*a3 + 7816))))
		prod := uint64(x * 0x66666667)
		v27 := uint32(int32(uint32(prod>>32)) >> 2)
		d.DTWrite32(v6+260, uint32(v25)-((v27>>31)+v27))
	}
	d.DTWrite32(uint32(v4+6800), 0)
	v28 := uint32(v4 + 256)
	var v30 int32
	for v29 := int32(5); v29 != 0; v29-- {
		v30 = int32(d.DTRead32(v28)) + int32(d.DTRead32(uint32(v4+6800)))
		v28 += 716
		d.DTWrite32(uint32(v4+6800), uint32(v30))
	}
	v31 := DTCdivI32(200*v30, 100)
	d.DTWrite32(uint32(v4+6800), uint32(v31))
	if v31 > 999 {
		d.DTWrite32(uint32(v4+6800), 999)
	}
	return 0
}

// 0x10002970: advance the animation/hit cursor of one entity, shifting the
// queued hit list at +272..+328 down and the derived gauge block +228..+264
// into +332..+368.
func (d *DTRuntime) DT01c50_f10002970(this uint32, a2, a3, a4, a5 int32) int32 {
	v5 := int32(d.DTRead32(d.DTRead32(d.DTRead32(this)) + 12))
	if a2 == 0 {
		v6 := uint32(v5 + 716*a3)
		if a4 != 0 {
			if a4 == 1 {
				if int32(d.DTRead32(v6+268)) == 0 {
					d.DTWrite32(v6+268, 1)
				}
			} else if a4 == 2 {
				d.DTWrite32(v6+268, d.DTRead32(v6+220))
			}
		}
		v7 := int32(d.DTRead32(v6 + 220))
		if v7 < int32(d.DTRead32(v6+268)) {
			d.DTWrite32(v6+268, uint32(v7))
		}
		v8 := v6 + 272
		for v9 := int32(15); v9 != 0; v9-- {
			if int32(d.DTRead32(v8-200)) == -1 {
				d.DTWrite32(v8, 0)
			} else {
				switch {
				case a5 == 0:
					if d.DTRead32(v8) != 0 {
						d.DTWrite32(v8, 1)
					}
				case a5 == 1:
					if d.DTRead32(v8) != 3 {
						d.DTWrite32(v8, 1)
					}
				case a5 == 2:
					d.DTWrite32(v8, 1)
				}
			}
			v8 += 4
		}
		// +228..+264 is a shift register feeding +332..+368: every word
		// keeps its destination's old value except +332, which is replaced.
		v10 := int32(d.DTRead32(v6 + 232))
		d.DTWrite32(v6+332, d.DTRead32(v6+228))
		v11 := int32(d.DTRead32(v6 + 236))
		d.DTWrite32(v6+336, uint32(v10))
		v12 := int32(d.DTRead32(v6 + 240))
		d.DTWrite32(v6+340, uint32(v11))
		v13 := int32(d.DTRead32(v6 + 244))
		d.DTWrite32(v6+344, uint32(v12))
		v14 := int32(d.DTRead32(v6 + 248))
		d.DTWrite32(v6+348, uint32(v13))
		v15 := int32(d.DTRead32(v6 + 252))
		d.DTWrite32(v6+352, uint32(v14))
		v16 := int32(d.DTRead32(v6 + 256))
		d.DTWrite32(v6+356, uint32(v15))
		v17 := int32(d.DTRead32(v6 + 260))
		d.DTWrite32(v6+360, uint32(v16))
		v18 := int32(d.DTRead32(v6 + 264))
		d.DTWrite32(v6+364, uint32(v17))
		d.DTWrite32(v6+368, uint32(v18))
		return 0
	}
	if a2 != 1 {
		return 0
	}
	b := uint32(v5 + 156*a3)
	v20 := b + 3600
	v21 := int32(d.DTRead32(b + 3624))
	d.DTWrite32(v20+68, d.DTRead32(b+3620))
	v22 := int32(d.DTRead32(b + 3628))
	d.DTWrite32(v20+72, uint32(v21))
	v23 := int32(d.DTRead32(v20 + 32))
	d.DTWrite32(v20+76, uint32(v22))
	v24 := int32(d.DTRead32(v20 + 36))
	d.DTWrite32(v20+80, uint32(v23))
	v25 := int32(d.DTRead32(v20 + 40))
	d.DTWrite32(v20+84, uint32(v24))
	v26 := int32(d.DTRead32(v20 + 44))
	d.DTWrite32(v20+88, uint32(v25))
	v27 := int32(d.DTRead32(v20 + 48))
	d.DTWrite32(v20+92, uint32(v26))
	v28 := int32(d.DTRead32(v20 + 52))
	d.DTWrite32(v20+96, uint32(v27))
	v29 := int32(d.DTRead32(v20 + 56))
	d.DTWrite32(v20+100, uint32(v28))
	v30 := int32(d.DTRead32(v20 + 60))
	d.DTWrite32(v20+104, uint32(v29))
	v31 := int32(d.DTRead32(v20 + 64))
	d.DTWrite32(v20+108, uint32(v30))
	d.DTWrite32(v20+112, uint32(v31))
	return 0
}

// 0x10002B10: reset one entity's battle block (a2==0) or enemy block
// (a2==1).
func (d *DTRuntime) DT01c50_f10002b10(this uint32, a2, a3 int32) int32 {
	v3 := int32(d.DTRead32(d.DTRead32(d.DTRead32(this)) + 12))
	if a2 != 0 {
		if a2 == 1 {
			v21 := uint32(v3 + 156*a3 + 3600)
			d.DTWrite32(v21+116, 0)
			d.DTWrite32(v21+120, 0)
			d.DTWrite32(v21+124, 0)
			d.DTWrite32(v21+128, 0)
			d.DTWrite32(v21+132, 0xFFFFFFFF)
			d.DTWrite32(v21+136, 0)
			d.DTWrite32(v21+140, 0)
			d.DTWrite32(v21+144, 0)
			d.DTWrite32(v21+148, 0)
			d.DTWrite32(v21+152, 0)
		}
		return 0
	}
	v4 := uint32(v3 + 716*a3)
	v6 := int32(d.DTRead32(v4 + 396))
	d.DTWrite32(v4+372, 0)
	d.DTWrite32(v4+380, uint32(v6))
	d.DTWrite32(v4+384, d.DTRead32(v4+400))
	d.DTWrite32(v4+388, d.DTRead32(v4+404))
	d.DTWrite32(v4+376, 0)
	d.DTWrite32(v4+392, 0)
	v7 := v4 + 468
	for v5 := int32(15); v5 != 0; v5-- {
		d.DTWrite32(v7-60, 0)
		addr := v7
		v7 += 4
		d.DTWrite32(addr, 0)
	}
	v8 := v4 + 536
	for v9 := int32(2); v9 != 0; v9-- {
		d.DTWrite32(v8-8, 0)
		addr := v8
		v8 += 4
		d.DTWrite32(addr, 0)
	}
	d.DTWrite32(v4+544, 0)
	d.DTWrite32(v4+548, 0)
	d.DTWrite32(v4+552, 0)
	d.DTWrite32(v4+556, 0)
	d.DTWrite32(v4+560, 0)
	d.DTWrite32(v4+564, 0)
	v10 := v4 + 576
	for v11 := int32(2); v11 != 0; v11-- {
		d.DTWrite32(v10-8, 0)
		d.DTWrite32(v10, 0)
		d.DTWrite32(v10+8, 0)
		v10 += 4
	}
	v12 := v4 + 604
	for v13 := int32(3); v13 != 0; v13-- {
		d.DTWrite32(v12-12, 0)
		d.DTWrite32(v12, 0)
		d.DTWrite32(v12+12, 0)
		v12 += 4
	}
	v14 := v4 + 636
	for v15 := int32(2); v15 != 0; v15-- {
		d.DTWrite32(v14-8, 0)
		addr := v14
		v14 += 4
		d.DTWrite32(addr, 0)
	}
	v16 := v4 + 656
	for v17 := int32(3); v17 != 0; v17-- {
		d.DTWrite32(v16-12, 0)
		addr := v16
		v16 += 4
		d.DTWrite32(addr, 0)
	}
	v18 := v4 + 676
	for v19 := int32(2); v19 != 0; v19-- {
		d.DTWrite32(v18-8, 0)
		addr := v18
		v18 += 4
		d.DTWrite32(addr, 0)
	}
	d.DTWrite32(v4+684, 0)
	d.DTWrite32(v4+688, 0)
	d.DTWrite32(v4+696, 0)
	d.DTWrite32(v4+700, 0)
	d.DTWrite32(v4+704, 0)
	d.DTWrite32(v4+708, 0)
	d.DTWrite32(v4+712, 0)
	return 0
}

// 0x10002CC0: clear four 80-byte blocks at +6000.
func (d *DTRuntime) DT01c50_f10002cc0(this uint32) int32 {
	v2 := uint32(int32(d.DTRead32(d.DTRead32(d.DTRead32(this))+28)) + 6000)
	for v1 := int32(4); v1 != 0; v1-- {
		for off := uint32(0); off <= 76; off += 4 {
			d.DTWrite32(v2+off, 0)
		}
		v2 += 80
	}
	return 0
}

// dt01c50Clamp99 applies the original's signed clamp of a sprite component
// to 0..99.
func (d *DTRuntime) dt01c50Clamp99(address uint32) {
	v := int32(d.DTRead32(address))
	if v < 0 {
		d.DTWrite32(address, 0)
	} else if v > 99 {
		d.DTWrite32(address, 99)
	}
}

// 0x10002D20: advance one battle entity by a3 ticks: update its action
// clock, animation frame and sprite position, then clamp the sprite.
func (d *DTRuntime) DT01c50_f10002d20(this uint32, a2, a3 int32) int32 {
	v3 := int32(d.DTRead32(d.DTRead32(this)))
	v4 := d.DTRead32(this + 4)
	v5 := int32(d.DTRead32(uint32(v3 + 28)))
	v6 := uint32(int32(d.DTRead32(uint32(v3+12))) + 716*a2)
	v7 := d.DTRead32(this + 8)
	v8 := uint32(v5 + 16*(5*a2+375))
	if int32(d.DTRead32(v6+60))-a3 > 0 {
		d.DTWrite32(uint32(v5+6320), 0)
		d.DTWrite32(v6+60, uint32(int32(d.DTRead32(v6+60))-a3))
		return 0
	}
	d.DTWrite32(uint32(v5+6320), uint32(a3-int32(d.DTRead32(v6+60))))
	v9 := int32(d.DTRead32(v6 + 8))
	v43 := int32(0)
	if v9 >= 99 {
		v43 = 1
	} else {
		d.DTWrite32(v6+8, uint32(v9+1))
		d.DTWrite32(v8, 1)
	}
	if v10 := int32(d.DTRead32(v6 + 56)); v10 < 99 {
		d.DTWrite32(v6+56, uint32(v10+1))
	}
	v11 := int32(d.DTRead32(v6 + 8))
	d.DTWrite32(v6+60, d.DTRead32(v4+uint32(2*v11+1)*4))
	v12 := int32(d.DTRead32(v4 + uint32(2*v11)*4))
	if v12 != -1 {
		d.DTWrite32(v8, 1)
		d.DTWrite32(v8+8, uint32(int32(d.DTRead32(v8+8))|dt01c50Shl(1, uint32(v12))))
	}
	// The frame at +12 selects a jump-table row; the table only ever picks
	// a field from +56, so each row is folded into the switch below.
	v13 := int32(-1)
	v12 = int32(d.DTRead32(v6 + 12))
	switch {
	case v12 == 0 || v12 == 4 || v12 == 7:
		switch int32(d.DTRead32(v6 + 56)) {
		case 2:
			v13 = 10
		case 5:
			v13 = 11
		case 8:
			v13 = 12
		case 11:
			v13 = 13
		case 14:
			v13 = 14
		}
	case v12 == 1 || v12 == 5 || v12 == 8:
		switch int32(d.DTRead32(v6 + 56)) {
		case 2:
			v13 = 10
		case 5:
			v13 = 11
		case 7:
			v13 = 12
		case 10:
			v13 = 13
		case 12:
			v13 = 14
		}
	case v12 == 2 || v12 == 3 || v12 == 6:
		switch int32(d.DTRead32(v6 + 56)) {
		case 2:
			v13 = 10
		case 4:
			v13 = 11
		case 6:
			v13 = 12
		case 8:
			v13 = 13
		case 10:
			v13 = 14
		}
	case v12 == 9:
		switch int32(d.DTRead32(v6 + 56)) {
		case 2:
			v13 = 10
		case 3:
			v13 = 11
		case 5:
			v13 = 12
		case 7:
			v13 = 13
		case 10:
			v13 = 14
		}
	}
	if v13 != -1 && int32(d.DTRead32(v6+uint32(v13+18)*4)) == -1 {
		d.DTWrite32(v8, 1)
		d.DTWrite32(v8+8, uint32(int32(d.DTRead32(v8+8))|dt01c50Shl(1, uint32(v13))))
	}
	hit := func(v int32) bool {
		return v == 5 || v == 10 || v == 15 || v == 20 || v == 25 || v == 30 || v == 35 || v == 40
	}
	if v43 != 1 {
		v14 := int32(d.DTRead32(v6 + 8))
		switch {
		case v14 <= 10:
			d.DTWrite32(v8+12, uint32(int32(d.DTRead32(v8+12))+6))
			for off := uint32(16); off <= 32; off += 4 {
				d.DTWrite32(v8+off, uint32(int32(d.DTRead32(v8+off))+2))
			}
		case v14 <= 40:
			idx := 9 * int32(d.DTRead32(v6+12))
			d.DTWrite32(v8+12, uint32(int32(d.DTRead32(v8+12))+int32(d.DTRead32(v7+uint32(idx)*4))))
			for i := uint32(1); i <= 7; i++ {
				d.DTWrite32(v8+12+4*i, uint32(int32(d.DTRead32(v8+12+4*i))+int32(d.DTRead32(v7+uint32(idx+int32(i))*4))))
			}
		default:
			d.DTWrite32(v8+12, uint32(int32(d.DTRead32(v8+12))+1))
			for off := uint32(16); off <= 32; off += 4 {
				d.DTWrite32(v8+off, uint32(int32(d.DTRead32(v8+off))+1))
			}
		}
		if hit(v14) {
			d.DTWrite32(v8+36, uint32(int32(d.DTRead32(v8+36))+1))
		}
	} else if hit(int32(d.DTRead32(v6 + 8))) {
		d.DTWrite32(v8+36, uint32(int32(d.DTRead32(v8+36))+1))
	}
	v32 := int32(d.DTRead32(v6 + 8))
	if v32 > 10 {
		if v32 <= 40 {
			d.DTWrite32(v8+76, uint32(int32(d.DTRead32(v8+76))+int32(d.DTRead32(v7+uint32(9*int32(d.DTRead32(v6+12))+8)*4))))
		}
	} else {
		d.DTWrite32(v8+76, uint32(int32(d.DTRead32(v8+76))+3))
	}
	for off := uint32(12); off <= 40; off += 4 {
		d.dt01c50Clamp99(v8 + off)
	}
	d.dt01c50Clamp99(v8 + 76)
	return 0
}

// 0x10003180: mark which of the ten hitboxes of entity a2 the current
// attack overlaps. a3 selects the attack stage (0 or 1).
func (d *DTRuntime) DT01c50_f10003180(this uint32, a2, a3 int32) int32 {
	v3 := int32(d.DTRead32(d.DTRead32(this)))
	v4 := int32(d.DTRead32(uint32(v3 + 12)))
	v5 := int32(d.DTRead32(uint32(v3 + 28)))
	v6 := d.DTRead32(this + 12)
	v7 := a3
	v8 := uint32(v5 + 16*(5*a2+375))
	v9 := uint32(v4 + 716*a2)
	if a3 != 0 {
		if a3 == 1 {
			d.DTWrite32(v8+4, 0)
			v12 := int32(0)
			v13 := v9 + 16
			for i := int32(0); i < 10; i++ {
				if int32(d.DTRead32(v6)) <= int32(d.DTRead32(v9+68))+int32(d.DTRead32(v8+12))+int32(d.DTRead32(v8+44)) &&
					int32(d.DTRead32(v6+4)) <= int32(d.DTRead32(v8+16))+int32(d.DTRead32(v8+48))+int32(d.DTRead32(v9+132)) &&
					int32(d.DTRead32(v6+8)) <= int32(d.DTRead32(v8+20))+int32(d.DTRead32(v8+52))+int32(d.DTRead32(v9+140)) &&
					int32(d.DTRead32(v6+12)) <= int32(d.DTRead32(v8+24))+int32(d.DTRead32(v8+56))+int32(d.DTRead32(v9+144)) &&
					int32(d.DTRead32(v6+16)) <= int32(d.DTRead32(v8+28))+int32(d.DTRead32(v8+60))+int32(d.DTRead32(v9+152)) &&
					int32(d.DTRead32(v6+20)) <= int32(d.DTRead32(v8+32))+int32(d.DTRead32(v8+64))+int32(d.DTRead32(v9+160)) &&
					int32(d.DTRead32(v6+24)) <= int32(d.DTRead32(v8+36))+int32(d.DTRead32(v8+68))+int32(d.DTRead32(v9+164)) &&
					int32(d.DTRead32(v6+28)) <= int32(d.DTRead32(v8+40))+int32(d.DTRead32(v8+72))+int32(d.DTRead32(v9+168)) &&
					int32(d.DTRead32(v13)) == 0 {
					d.DTWrite32(v13, 1)
					d.DTWrite32(v8, 1)
					d.DTWrite32(v8+4, uint32(int32(d.DTRead32(v8+4))|dt01c50Shl(1, uint32(v12))))
				}
				v6 += 32
				v12++
				v13 += 4
			}
		}
		return 0
	}
	d.DTWrite32(v8+4, 0)
	v10 := v9 + 16
	for i := int32(0); i < 10; i++ {
		if int32(d.DTRead32(v6)) <= int32(d.DTRead32(v9+68))+int32(d.DTRead32(v8+12)) &&
			int32(d.DTRead32(v6+4)) <= int32(d.DTRead32(v8+16))+int32(d.DTRead32(v9+132)) &&
			int32(d.DTRead32(v6+8)) <= int32(d.DTRead32(v8+20))+int32(d.DTRead32(v9+140)) &&
			int32(d.DTRead32(v6+12)) <= int32(d.DTRead32(v8+24))+int32(d.DTRead32(v9+144)) &&
			int32(d.DTRead32(v6+16)) <= int32(d.DTRead32(v8+28))+int32(d.DTRead32(v9+152)) &&
			int32(d.DTRead32(v6+20)) <= int32(d.DTRead32(v8+32))+int32(d.DTRead32(v9+160)) &&
			int32(d.DTRead32(v6+24)) <= int32(d.DTRead32(v8+36))+int32(d.DTRead32(v9+164)) &&
			int32(d.DTRead32(v6+28)) <= int32(d.DTRead32(v8+40))+int32(d.DTRead32(v9+168)) &&
			int32(d.DTRead32(v10)) == 0 {
			d.DTWrite32(v10, 1)
			d.DTWrite32(v8, 1)
			d.DTWrite32(v8+4, uint32(int32(d.DTRead32(v8+4))|dt01c50Shl(1, uint32(v7))))
		}
		v6 += 32
		v7++
		v10 += 4
	}
	return 0
}

// 0x10003340: apply one entity's sprite offsets to the shared position
// block and refresh the derived stats.
func (d *DTRuntime) DT01c50_f10003340(this uint32, a2, a3 int32) int32 {
	v4 := int32(d.DTRead32(d.DTRead32(this)))
	v5 := int32(d.DTRead32(uint32(v4 + 12)))
	v6 := int32(d.DTRead32(uint32(v4 + 28)))
	v7 := a3
	v8 := uint32(v5 + 716*a2)
	v9 := uint32(v6 + 16*(5*a2+375))
	if a3 != 0 {
		if a3 == 1 {
			d.DTWrite32(v8+68, uint32(int32(d.DTRead32(v8+68))+(int32(d.DTRead32(v9+44))+int32(d.DTRead32(v9+12)))))
			v15 := int32(d.DTRead32(v9+16)) + int32(d.DTRead32(v9+48)) + int32(d.DTRead32(v8+132))
			d.DTWrite32(v8+132, uint32(v15))
			v16 := int32(d.DTRead32(v8 + 140))
			d.DTWrite32(v8+136, uint32(v15))
			d.DTWrite32(v8+140, uint32(int32(d.DTRead32(v9+20))+int32(d.DTRead32(v9+52))+v16))
			d.DTWrite32(v8+144, uint32(int32(d.DTRead32(v8+144))+(int32(d.DTRead32(v9+24))+int32(d.DTRead32(v9+56)))))
			d.DTWrite32(v8+152, uint32(int32(d.DTRead32(v8+152))+(int32(d.DTRead32(v9+28))+int32(d.DTRead32(v9+60)))))
			d.DTWrite32(v8+160, uint32(int32(d.DTRead32(v8+160))+(int32(d.DTRead32(v9+32))+int32(d.DTRead32(v9+64)))))
			d.DTWrite32(v8+164, uint32(int32(d.DTRead32(v8+164))+(int32(d.DTRead32(v9+36))+int32(d.DTRead32(v9+68)))))
			d.DTWrite32(v8+168, uint32(int32(d.DTRead32(v8+168))+(int32(d.DTRead32(v9+40))+int32(d.DTRead32(v9+72)))))
			d.DTWrite32(v8+268, uint32(int32(d.DTRead32(v8+268))+(int32(d.DTRead32(v9+44))+int32(d.DTRead32(v9+12)))))
			d.DT01c50_f100027d0(this, 0, a2)
			d.DT01c50_f10002970(this, 0, a2, 0, 0)
		}
		return 0
	}
	v10 := a2
	v11 := v8 + 72
	for ; v7 < 10; v7++ {
		if int32(d.DTRead32(v9+8))&dt01c50Shl(1, uint32(v7)) != 0 {
			switch a2 {
			case 0:
				v10 = 0
			case 1:
				v10 = 10
			case 2:
				v10 = 20
			case 3:
				v10 = 30
			}
			d.DTWrite32(v11, uint32(v10+v7))
		}
		v11 += 4
	}
	v12 := int32(10)
	v13 := v8 + 112
	for ; v12 < 15; v12++ {
		if int32(d.DTRead32(v9+8))&dt01c50Shl(1, uint32(v12)) != 0 {
			switch int32(d.DTRead32(v8 + 12)) {
			case 0:
				v10 = 50
			case 1:
				v10 = 55
			case 2:
				v10 = 60
			case 3:
				v10 = 65
			case 4:
				v10 = 70
			case 5:
				v10 = 75
			case 6:
				v10 = 80
			case 7:
				v10 = 85
			case 8:
				v10 = 90
			case 9:
				v10 = 95
			}
			d.DTWrite32(v13, uint32(v10+v12-10))
		}
		v13 += 4
	}
	d.DT01c50_f10002970(this, 0, a2, 0, 0)
	return 0
}

// ---- 0x100035A0..0x10003F60: the graphics object ----------------------------

// 0x100035A0: clear the sprite table and the shared position block.
func (d *DTRuntime) DT01c50_f100035a0(this uint32) int32 {
	v1 := d.DTRead32(d.DTRead32(d.DTRead32(this)) + 16)
	d.DTMemset(v1+7600, 255, 192)
	d.DTMemset(v1+7792, 0, 24)
	d.DTMemset(v1+7816, 0, 24)
	d.DTMemset(v1+7840, 0, 48)
	d.DTWrite32(v1+7888, 0)
	d.DTWrite32(v1+7892, 0)
	return 0
}

// 0x100035F0: test whether the a2-th input bit of the a3-th player is held.
func (d *DTRuntime) DT01c50_f100035f0(this uint32, a2, a3 int32) int32 {
	v3 := int32(d.DTRead32(d.DTRead32(this)))
	v4 := int32(d.DTRead32(uint32(v3 + 12)))
	v5 := int32(d.DTRead32(uint32(v3 + 16)))
	var v6 int32
	switch a2 {
	case 0:
		v6 = 1
	case 1:
		v6 = 2
	case 2:
		v6 = 4
	case 3:
		v6 = 8
	case 4:
		v6 = 16
	default:
		v6 = a2
	}
	var v7 int32
	switch int32(d.DTRead32(uint32(v4 + 716*a2 + 12))) {
	case 0:
		v7 = 1
	case 1:
		v7 = 2
	case 2:
		v7 = 4
	case 3:
		v7 = 8
	case 4:
		v7 = 16
	case 5:
		v7 = 32
	case 6:
		v7 = 64
	case 7:
		v7 = 128
	case 8:
		v7 = 256
	case 9:
		v7 = 512
	default:
		v7 = a2
	}
	v8 := int32(d.DTRead32(d.DTRead32(this+8)+12)) + 140*a3
	if v6&int32(d.DTRead32(uint32(v8+16))) != 0 && v7&int32(d.DTRead32(uint32(v8+20))) != 0 {
		d.DTWrite32(uint32(v5+7888), 1)
	} else {
		d.DTWrite32(uint32(v5+7888), 0)
	}
	return 0
}

// 0x10003720: resolve the command a2 pressed for player a3 into the shared
// +7888/+7892 (result, kind) pair. a3==-1 is the "no player" error path.
func (d *DTRuntime) DT01c50_f10003720(this uint32, a2, a3 int32) int32 {
	v3 := int32(d.DTRead32(d.DTRead32(this)))
	v4 := int32(d.DTRead32(uint32(v3 + 16)))
	if a3 == -1 {
		d.DTMessageBox(d.DTRead32(d.DTRead32(uint32(v3+4))), 0x10028618, 0x10028634, 48)
		return 1
	}
	slot := uint32(v4 + 4*a3)
	t1 := int32(d.DTRead32(uint32(int32(d.DTRead32(d.DTRead32(d.DTRead32(this+8))+12)) + 140*int32(d.DTRead32(slot+1600)))))
	switch t1 {
	case 5:
		v6 := int32(d.DTRead32(slot + 4400))
		if v6 == 8*a2 {
			v7 := int32(0)
			d.DTWrite32(uint32(v4+7888), uint32(v7))
			d.DTWrite32(uint32(v4+7892), uint32(v7))
			return 0
		}
		if v6 == 8*a2+1 {
			d.DTWrite32(uint32(v4+7888), 0)
			d.DTWrite32(uint32(v4+7892), 1)
			return 0
		}
		if int32(d.DTRead32(uint32(32*a2+v4+7600))) == -1 || int32(d.DTRead32(uint32(32*a2+v4+7604))) != -1 {
			d.DTWrite32(uint32(v4+7888), 1)
			d.DTWrite32(uint32(v4+7892), 0)
			return 0
		}
		// The original reads the word at (r32(v3+12) + 716*a2 + 12): the
		// address arithmetic wraps as i32 and is then reinterpreted as u32.
		if d.DTRead32(uint32(int32(d.DTRead32(uint32(v3+12)))+716*a2+12)) > 9 {
			return 0
		}
		d.DTWrite32(uint32(v4+7888), 1)
		d.DTWrite32(uint32(v4+7892), 1)
		return 0
	case 7:
		v7 := int32(1)
		if int32(d.DTRead32(slot+4400)) == 8*a2+1 {
			d.DTWrite32(uint32(v4+7888), 0)
			d.DTWrite32(uint32(v4+7892), 1)
			return 0
		}
		d.DTWrite32(uint32(v4+7888), uint32(v7))
		d.DTWrite32(uint32(v4+7892), uint32(v7))
		return 0
	case 8, 9, 10, 11:
		n := t1 - 6
		d.DTWrite32(uint32(v4+7888), dt01c50Bool32(int32(d.DTRead32(slot+4400)) != 8*a2+n))
		d.DTWrite32(uint32(v4+7892), uint32(n))
		return 0
	case 12:
		v8 := int32(d.DTRead32(slot + 4400))
		if v8 == 8*a2+6 {
			d.DTWrite32(uint32(v4+7888), 0)
			d.DTWrite32(uint32(v4+7892), 6)
			return 0
		}
		if v8 == 8*a2+7 {
			d.DTWrite32(uint32(v4+7888), 0)
			d.DTWrite32(uint32(v4+7892), 7)
			return 0
		}
		if int32(d.DTRead32(uint32(32*a2+v4+7624))) == -1 || int32(d.DTRead32(uint32(32*a2+v4+7628))) != -1 {
			d.DTWrite32(uint32(v4+7888), 1)
			d.DTWrite32(uint32(v4+7892), 6)
			return 0
		}
		d.DTWrite32(uint32(v4+7888), 1)
		d.DTWrite32(uint32(v4+7892), 7)
		return 0
	}
	return 0
}

// 0x10003AA0: rebuild the sprite index at +7600/+4400 after removing entity
// a2's slot a3 and the slot a4 points at.
func (d *DTRuntime) DT01c50_f10003aa0(this uint32, a2, a3, a4 int32) int32 {
	v4 := a3 + 8*a2
	v5 := int32(d.DTRead32(d.DTRead32(d.DTRead32(this)) + 16))
	v6 := int32(d.DTRead32(uint32(v5 + 4*v4 + 7600)))
	v7 := uint32(v5 + 4*v4 + 7600)
	if v6 != -1 {
		d.DTWrite32(uint32(v5+4*v6+4400), 0xFFFFFFFF)
		d.DTWrite32(v7, 0xFFFFFFFF)
	}
	if a4 != -1 {
		v8 := int32(d.DTRead32(uint32(v5 + 4*a4 + 4400)))
		if v8 != -1 {
			d.DTWrite32(uint32(v5+4*v8+7600), 0xFFFFFFFF)
			d.DTWrite32(uint32(v5+4*a4+4400), 0xFFFFFFFF)
		}
	}
	d.DT01c50_f10003c50(this, a2)
	d.DT01c50_f10003cf0(this, a2, a3, a4)
	d.DT01c50_f10003ca0(this, a2)
	d.DTMemset(uint32(v5+4400), 255, 1400)
	v9 := uint32(v5 + 7600)
	for i := int32(0); i < 40; i++ {
		if int32(d.DTRead32(v9)) != -1 {
			d.DTWrite32(uint32(v5+4400+4*int32(d.DTRead32(v9))), uint32(i))
		}
		v9 += 4
	}
	for j := int32(0); j < 5; j++ {
		d.DT01c50_f10003b60(this, j)
	}
	return 0
}

// 0x10003B60: refresh one entity's position fields from the shared block.
func (d *DTRuntime) DT01c50_f10003b60(this uint32, a2 int32) int32 {
	v3 := d.DTRead32(d.DTRead32(this))
	v4 := int32(d.DTRead32(v3 + 12))
	v5 := d.DTRead32(v3 + 16)
	d.DT01c50_f10003c50(this, a2)
	d.DT01c50_f10003f60(this)
	d.DT01c50_f10003ca0(this, a2)
	v6 := uint32(v4 + 716*a2)
	for i := uint32(0); i < 12; i++ {
		d.DTWrite32(v6+172+4*i, d.DTRead32(v5+7840+4*i))
	}
	d.DT01c50_f100027d0(d.DTRead32(this+4), 0, a2)
	d.DT01c50_f10002970(d.DTRead32(this+4), 0, a2, 0, 0)
	return 0
}

// 0x10003C50: save entity a2's sprite entry into the scratch block at +7760.
func (d *DTRuntime) DT01c50_f10003c50(this uint32, a2 int32) int32 {
	v2 := d.DTRead32(d.DTRead32(d.DTRead32(this)) + 16)
	d.DTMemcpy(v2+7760, v2+uint32(8*a2+1900)*4, 32)
	d.DTWrite32(v2+7812, d.DTRead32(v2+uint32(a2+1948)*4))
	d.DTWrite32(v2+7836, d.DTRead32(v2+uint32(a2+1954)*4))
	return 0
}

// 0x10003CA0: restore entity a2's sprite entry from the scratch block.
func (d *DTRuntime) DT01c50_f10003ca0(this uint32, a2 int32) int32 {
	v2 := d.DTRead32(d.DTRead32(d.DTRead32(this)) + 16)
	d.DTMemcpy(v2+uint32(8*a2+1900)*4, v2+7760, 32)
	v3 := a2
	d.DTWrite32(v2+uint32(v3+1948)*4, d.DTRead32(v2+7812))
	d.DTWrite32(v2+uint32(v3+1954)*4, d.DTRead32(v2+7836))
	return 0
}

// 0x10003CF0: update the two "active sprite" slots (+7760/+7764) when the
// player's sprite a2 changes. a3 is the incoming slot (0 = none), a4 the
// command.
func (d *DTRuntime) DT01c50_f10003cf0(this uint32, a2, a3, a4 int32) int32 {
	v4 := int32(d.DTRead32(d.DTRead32(this)))
	v5 := int32(d.DTRead32(uint32(v4 + 16)))
	switch int32(d.DTRead32(uint32(int32(d.DTRead32(uint32(v4+12))) + 716*a2 + 12))) {
	case 0, 1, 2, 3, 4, 5, 6:
		a2 = int32(uint32(a2)&0xFFFFFF00 | 1)
	case 7, 8, 9:
		a2 = int32(uint32(a2) & 0xFFFFFF00)
	}
	v8 := int32(0)
	v9 := int32(d.DTRead32(d.DTRead32(this+8) + 12))
	v18 := int32(0)
	if a4 != -1 {
		v10 := int32(d.DTRead32(uint32(v5 + 4*a4 + 1600)))
		v8 = int32(d.DTRead32(uint32(v9 + 140*v10)))
		v18 = int32(d.DTRead32(uint32(v9 + 140*v10 + 8)))
	}
	v19 := int32(0)
	v20 := int32(0)
	if v11 := int32(d.DTRead32(uint32(v5 + 7760))); v11 != -1 {
		v12 := int32(d.DTRead32(uint32(v5 + 4*v11 + 1600)))
		v19 = int32(d.DTRead32(uint32(v9 + 140*v12)))
		v20 = int32(d.DTRead32(uint32(v9 + 140*v12 + 8)))
	}
	v7 := int32(0)
	v14 := int32(0)
	if v13 := int32(d.DTRead32(uint32(v5 + 7764))); v13 != -1 {
		v15 := int32(d.DTRead32(uint32(v5 + 4*v13 + 1600)))
		v7 = int32(d.DTRead32(uint32(v9 + 140*v15)))
		v14 = int32(d.DTRead32(uint32(v9 + 140*v15 + 8)))
	}
	if a3 == 0 {
		switch v8 {
		case 0:
			d.DTWrite32(uint32(v5+7760), 0xFFFFFFFF)
			return 0
		case 5:
			d.DTWrite32(uint32(v5+7760), uint32(a4))
			matched := false
			if v18 == 1 {
				if v14 == 3 {
					d.DTWrite32(uint32(v5+7764), 0xFFFFFFFF)
				}
				if byte(a2) != 0 {
					return 0
				}
				matched = v7 == 5
			} else {
				matched = v18 == 3
			}
			if matched {
				d.DTWrite32(uint32(v5+7764), 0xFFFFFFFF)
			}
			return 0
		case 7:
			d.DTWrite32(uint32(v5+7760), uint32(a4))
			if v14 == 3 {
				d.DTWrite32(uint32(v5+7764), 0xFFFFFFFF)
			}
			return 0
		default:
			return 0
		}
	}
	if a3 == 1 {
		if v8 == 0 {
			d.DTWrite32(uint32(v5+7764), 0xFFFFFFFF)
			return 0
		}
		if v8 != 5 {
			if v8 == 7 {
				d.DTWrite32(uint32(v5+7764), uint32(a4))
				if v20 == 3 {
					d.DTWrite32(uint32(v5+7760), 0xFFFFFFFF)
				}
			}
			return 0
		}
		d.DTWrite32(uint32(v5+7764), uint32(a4))
		if v18 == 1 {
			if v20 == 3 {
				d.DTWrite32(uint32(v5+7760), 0xFFFFFFFF)
			}
			if byte(a2) != 0 {
				return 0
			}
			if v19 == 5 {
				d.DTWrite32(uint32(v5+7760), 0xFFFFFFFF)
			}
		} else {
			if v18 != 3 {
				return 0
			}
			d.DTWrite32(uint32(v5+7760), 0xFFFFFFFF)
			if byte(a2) != 0 {
				return 0
			}
		}
		d.DTWrite32(uint32(v5+7760), d.DTRead32(uint32(v5+7764)))
		d.DTWrite32(uint32(v5+7764), 0xFFFFFFFF)
		return 0
	}
	if v8 == 0 {
		d.DTWrite32(uint32(v5+4*a3+7760), 0xFFFFFFFF)
		return 0
	}
	d.DTWrite32(uint32(v5+4*a3+7760), uint32(a4))
	return 0
}

// dt01c50Accumulate folds the sprite offsets of the slot stored at v1+base
// into the accumulator at v1+7840..+7884. Every destination keeps its old
// value except +7852, which the original overwrites.
func (d *DTRuntime) dt01c50Accumulate(v1 uint32, v2 int32, base uint32) {
	slot := int32(d.DTRead32(v1 + base))
	if slot == -1 {
		return
	}
	p := uint32(v2 + 140*int32(d.DTRead32(v1+uint32(slot+400)*4)))
	old := func(off uint32) int32 { return int32(d.DTRead32(v1 + off)) }
	src := func(off uint32) int32 { return int32(d.DTRead32(p + off)) }
	d.DTWrite32(v1+7840, uint32(old(7840)+src(36)))
	d.DTWrite32(v1+7844, uint32(src(40)+old(7844)))
	d.DTWrite32(v1+7848, uint32(src(44)+old(7848)))
	d.DTWrite32(v1+7852, uint32(src(44)))
	d.DTWrite32(v1+7856, uint32(src(48)+old(7856)))
	d.DTWrite32(v1+7860, uint32(src(52)+old(7860)))
	d.DTWrite32(v1+7864, uint32(src(56)+old(7864)))
	d.DTWrite32(v1+7868, uint32(src(60)+old(7868)))
	d.DTWrite32(v1+7872, uint32(src(64)+old(7872)))
	d.DTWrite32(v1+7876, uint32(src(68)+old(7876)))
	d.DTWrite32(v1+7880, uint32(src(72)+old(7880)))
	d.DTWrite32(v1+7884, uint32(src(76)+old(7884)))
}

// 0x10003F60: fold every active sprite slot of the player into the shared
// accumulator block at +7840..+7884 and derive the facing/screen flags.
func (d *DTRuntime) DT01c50_f10003f60(this uint32) int32 {
	v1 := d.DTRead32(d.DTRead32(d.DTRead32(this)) + 16)
	v2 := int32(d.DTRead32(d.DTRead32(this+8) + 12))
	d.DTWrite32(v1+7812, 0)
	if v3 := int32(d.DTRead32(v1 + 7760)); v3 != -1 {
		v4 := 35 * int32(d.DTRead32(v1+uint32(v3+400)*4))
		v5 := int32(d.DTRead32(uint32(v2 + 4*v4)))
		v6 := v2 + 4*v4
		if v5 == 5 {
			v7 := int32(d.DTRead32(uint32(v6 + 8)))
			if v7 == 1 {
				d.DTWrite32(v1+7812, 1)
			} else if v7 == 3 {
				d.DTWrite32(v1+7812, 3)
			}
		}
	}
	if v8 := int32(d.DTRead32(v1 + 7764)); v8 != -1 {
		v9 := 35 * int32(d.DTRead32(v1+uint32(v8+400)*4))
		v10 := int32(d.DTRead32(uint32(v2 + 4*v9)))
		v11 := v2 + 4*v9
		if v10 == 5 {
			v12 := int32(d.DTRead32(uint32(v11 + 8)))
			if v12 == 1 {
				flag := int32(2)
				if int32(d.DTRead32(v1+7812)) == 1 {
					flag = 4
				}
				d.DTWrite32(v1+7812, uint32(flag))
			} else if v12 == 3 {
				d.DTWrite32(v1+7812, 3)
			}
		}
	}
	d.DTWrite32(v1+7836, 0)
	for base := uint32(7760); base <= 7788; base += 4 {
		if v := int32(d.DTRead32(v1 + base)); v != -1 {
			d.DTWrite32(v1+7836, uint32(int32(d.DTRead32(v1+7836))+int32(d.DTRead32(uint32(v2+140*int32(d.DTRead32(v1+uint32(v+400)*4))+28)))))
		}
	}
	d.DTMemset(v1+7840, 0, 48)
	// The first slot seeds the accumulator; the others add their offsets.
	if v := int32(d.DTRead32(v1 + 7760)); v != -1 {
		p := uint32(v2 + 140*int32(d.DTRead32(v1+uint32(v+400)*4)))
		d.DTWrite32(v1+7840, d.DTRead32(p+36))
		d.DTWrite32(v1+7844, d.DTRead32(p+40))
		d.DTWrite32(v1+7848, d.DTRead32(p+44))
		d.DTWrite32(v1+7852, 0)
		d.DTWrite32(v1+7856, d.DTRead32(p+48))
		d.DTWrite32(v1+7860, d.DTRead32(p+52))
		d.DTWrite32(v1+7864, d.DTRead32(p+56))
		d.DTWrite32(v1+7868, d.DTRead32(p+60))
		d.DTWrite32(v1+7872, d.DTRead32(p+64))
		d.DTWrite32(v1+7876, d.DTRead32(p+68))
		d.DTWrite32(v1+7880, d.DTRead32(p+72))
		d.DTWrite32(v1+7884, d.DTRead32(p+76))
	}
	for _, base := range []uint32{7764, 7768, 7772, 7776, 7780, 7784} {
		d.dt01c50Accumulate(v1, v2, base)
	}
	// The last slot differs in one word: +7852 also keeps its old value.
	if v := int32(d.DTRead32(v1 + 7788)); v != -1 {
		old7852 := int32(d.DTRead32(v1 + 7852))
		d.dt01c50Accumulate(v1, v2, 7788)
		p := uint32(v2 + 140*int32(d.DTRead32(v1+uint32(v+400)*4)))
		d.DTWrite32(v1+7852, uint32(int32(d.DTRead32(p+44))+old7852))
	}
	return 0
}

// ---- 0x100048B0..0x100048F0: small object helpers ---------------------------

// 0x100048B0: constructor chain.
func (d *DTRuntime) DT01c50_f100048b0(this uint32) int32 {
	d.DT01c50_f10001c60()
	d.DT01c50_unknownLibname21(this)
	return 0
}

// unknown_libname_21: clear three words.
func (d *DTRuntime) DT01c50_unknownLibname21(this uint32) int32 {
	d.DTWrite32(this, 0)
	d.DTWrite32(this+4, 0)
	d.DTWrite32(this+8, 0)
	return 0
}

// 0x100048E0: store the owner and call 0x10004900 (another code file).
func (d *DTRuntime) DT01c50_f100048e0(this uint32, a2 int32) int32 {
	d.DTWrite32(this, uint32(a2))
	d.DTInvoke(0x10004900, DTContext{This: this})
	return 0
}

// 0x100048F0: store a word at +8.
func (d *DTRuntime) DT01c50_f100048f0(this uint32, a2 int32) int32 {
	d.DTWrite32(this+8, uint32(a2))
	return 0
}
