// DT00 native functions 0x1000F8C0..0x100122B0 of Tomoyo After's dt00.dll,
// ported from siglus_rs (MPL-2.0) crates/reallive/src/dt00/code/f0f8c0.rs.
//
// These are the command handlers of the dungeon RPG. `this` points at a
// context whose first word is the game object; the game object holds the
// five-slot party table (716-byte slots) at +12 and the command object at +28.
// A handler fills the two four-word command records at +1448 and +1464 of the
// command object and, when the addressed party slot is present, appends an
// entry to that slot's small command queues.
//
// A party slot is present when its +0 flag is 1 and its +372 character id is
// not 99 (99 marks an empty slot). Queue entries are appended at the first
// zero word of a small array, which is why the decompiled code scans for it.
//
// This file is part of the incremental port: functions from other dt00 files
// are reached through the native registry (DTInvoke), never by direct call, so
// the file builds while the other files are still being ported.
package vm

// Entry addresses of the dt00 functions this file calls. The Rust source
// calls f_xxxxxxxx directly; the Go port keeps the files independent and goes
// through the registry instead.
const (
	dt0f8c0F10006B10 uint32 = 0x10006b10
	dt0f8c0F10006B80 uint32 = 0x10006b80
	dt0f8c0F10006BF0 uint32 = 0x10006bf0
	dt0f8c0F10006C80 uint32 = 0x10006c80
	dt0f8c0F10006D10 uint32 = 0x10006d10
	dt0f8c0F10006E30 uint32 = 0x10006e30
	dt0f8c0F10006EC0 uint32 = 0x10006ec0
	dt0f8c0F100074E0 uint32 = 0x100074e0
	dt0f8c0F10013C90 uint32 = 0x10013c90
	dt0f8c0F10016940 uint32 = 0x10016940
	dt0f8c0F10016AB0 uint32 = 0x10016ab0
)

// dt0f8c0Objects resolves the two objects the handlers work on: `this` points
// at a context whose first word is the game object, which in turn holds the
// party table at +12 and the command object at +28.
func (d *DTRuntime) dt0f8c0Objects(this uint32) (party, command uint32) {
	game := d.DTRead32(d.DTRead32(this))
	return d.DTRead32(game + 12), d.DTRead32(game + 28)
}

// dt0f8c0Invoke calls a function from another dt00 code file through the
// native registry, passing `this` plus up to three integer arguments. Targets
// that are not ported yet are logged and skipped by DTInvoke.
func (d *DTRuntime) dt0f8c0Invoke(address, this uint32, args ...int32) {
	c := DTContext{This: this}
	if len(args) > 0 {
		c.A2 = args[0]
	}
	if len(args) > 1 {
		c.A3 = args[1]
	}
	if len(args) > 2 {
		c.A4 = args[2]
	}
	d.DTInvoke(address, c)
}

// dt0f8c0SlotActive reports whether a party slot is usable: +0 is the active
// flag and +372 the character id, where 99 means the slot is empty.
func (d *DTRuntime) dt0f8c0SlotActive(slot uint32) bool {
	return d.DTReadI32(slot) == 1 && d.DTReadI32(slot+372) != 99
}

// dt0f8c0SlotScan is the DLL's "first free entry" loop over count words at
// base: it returns the index of the first zero word, or count when all are
// occupied (the decompiled loop increments, then tests against count).
func (d *DTRuntime) dt0f8c0SlotScan(base uint32, count int32) int32 {
	index := int32(0)
	at := base
	for d.DTRead32(at) != 0 {
		index++
		at += 4
		if index >= count {
			break
		}
	}
	return index
}

// dt0f8c0SetCommand writes the two identical four-word command records the
// handlers build at command+1448 and command+1464: (1, character, mode, id).
func (d *DTRuntime) dt0f8c0SetCommand(command, character, mode, id uint32) {
	for _, at := range [...]uint32{command + 1448, command + 1464} {
		d.DTWrite32(at+0, 1)
		d.DTWrite32(at+4, character)
		d.DTWrite32(at+8, mode)
		d.DTWrite32(at+12, id)
	}
}

// dt0f8c0SetPresence fills the five per-slot presence words at command+1480
// (one per party slot) with 0 or 1.
func (d *DTRuntime) dt0f8c0SetPresence(command, party uint32) {
	for i := uint32(0); i < 5; i++ {
		present := uint32(0)
		if d.dt0f8c0SlotActive(party + 716*i) {
			present = 1
		}
		d.DTWrite32(command+1480+4*i, present)
	}
}

// DT0F8C0_F1000F8C0 ports sub_1000F8C0.
func (d *DTRuntime) DT0F8C0_F1000F8C0(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 2, 2)
	d.dt0f8c0SetPresence(command, party)
	if d.DTRead32(command+1492) == 1 {
		// The presence word checked here is the fourth one, but the queue it
		// guards belongs to the third slot; keep the DLL's exact pairing.
		if d.dt0f8c0SlotActive(party + 1432) {
			slot := d.dt0f8c0SlotScan(party+2060, 2)
			d.DTWrite32(party+uint32(slot+515)*4, 42)
			d.DTWrite32(party+uint32(slot+517)*4, 0xffff_ffff) // -1
		}
		d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
			int32(d.DTRead32(command+1452)),
			int32(d.DTRead32(command+1456)),
			int32(d.DTRead32(command+1460)))
	}
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F1000FA20 ports sub_1000FA20.
func (d *DTRuntime) DT0F8C0_F1000FA20(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 2, 3)
	if d.dt0f8c0SlotActive(party + 1432) {
		d.DTWrite32(party+2140, 62)
		d.DTWrite32(party+2144, 1)
	}
	d.dt0f8c0Invoke(dt0f8c0F10013C90, this)
	return 0
}

// DT0F8C0_F1000FAB0 ports sub_1000FAB0.
func (d *DTRuntime) DT0F8C0_F1000FAB0(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 2, 4)
	if !d.dt0f8c0SlotActive(party + 1432) {
		d.DTWrite32(command+1048, 1)
		return 0
	}
	slot := d.dt0f8c0SlotScan(party+2076, 3)
	d.DTWrite32(party+uint32(slot+519)*4, 44)
	d.DTWrite32(party+uint32(slot+522)*4, 1)
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F1000FB60 ports sub_1000FB60.
func (d *DTRuntime) DT0F8C0_F1000FB60(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 2, 5)
	if d.dt0f8c0SlotActive(party + 1432) {
		slot := d.dt0f8c0SlotScan(party+2024, 3)
		d.DTWrite32(party+uint32(slot+506)*4, 39)
		d.DTWrite32(party+uint32(slot+509)*4, 4)
		d.DTWrite32(party+uint32(slot+512)*4, d.DTRead32(command+180))
	}
	d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
		int32(d.DTRead32(command+1452)),
		int32(d.DTRead32(command+1456)),
		int32(d.DTRead32(command+1460)))
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F1000FC30 ports sub_1000FC30.
func (d *DTRuntime) DT0F8C0_F1000FC30(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 2, 6)
	d.dt0f8c0Invoke(dt0f8c0F10006D10, this, int32(character), int32(fp), int32(fp+1))
	if d.DTRead8(fp) == 1 || d.DTRead8(fp+1) == 1 {
		d.DTWrite32(command+1480, 1)
		if d.dt0f8c0SlotActive(party + 1432) {
			slot := d.dt0f8c0SlotScan(party+1960, 2)
			d.DTWrite32(party+uint32(slot+490)*4, 23)
			d.DTWrite32(party+uint32(slot+492)*4, 4)
		}
		d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
			int32(d.DTRead32(command+1452)),
			int32(d.DTRead32(command+1456)),
			int32(d.DTRead32(command+1460)))
		d.DTWrite32(command+1048, 1)
		return 0
	}
	d.DTWrite32(command+1480, 0)
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F1000FD30 ports sub_1000FD30.
func (d *DTRuntime) DT0F8C0_F1000FD30(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 2, 7)
	if d.dt0f8c0SlotActive(party + 1432) {
		slot := d.dt0f8c0SlotScan(party+1840, 15)
		d.DTWrite32(party+uint32(slot+460)*4, 8)
		d.DTWrite32(party+uint32(slot+475)*4, 6)
	}
	d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
		int32(d.DTRead32(command+1452)),
		int32(d.DTRead32(command+1456)),
		int32(d.DTRead32(command+1460)))
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F1000FDF0 ports sub_1000FDF0.
func (d *DTRuntime) DT0F8C0_F1000FDF0(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 2, 8)
	if d.dt0f8c0SlotActive(party + 1432) {
		d.DTWrite32(party+2140, 63)
		d.DTWrite32(party+2144, 1)
	}
	d.dt0f8c0Invoke(dt0f8c0F10013C90, this)
	return 0
}

// DT0F8C0_F1000FE80 ports sub_1000FE80.
func (d *DTRuntime) DT0F8C0_F1000FE80(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 2, 9)
	d.dt0f8c0Invoke(dt0f8c0F10006B10, this, int32(character), int32(fp))
	if d.DTRead8(fp) == 1 {
		d.DTWrite32(command+1480, 1)
		if d.dt0f8c0SlotActive(party + 1432) {
			slot := d.dt0f8c0SlotScan(party+1840, 15)
			d.DTWrite32(party+uint32(slot+460)*4, 9)
			d.DTWrite32(party+uint32(slot+475)*4, 11)
		}
		d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
			int32(d.DTRead32(command+1452)),
			int32(d.DTRead32(command+1456)),
			int32(d.DTRead32(command+1460)))
		d.DTWrite32(command+1048, 1)
		return 0
	}
	if d.DTRead8(fp) == 0 {
		d.DTWrite32(command+1480, 0)
	}
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F1000FF80 ports sub_1000FF80.
func (d *DTRuntime) DT0F8C0_F1000FF80(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 3, 0)
	d.dt0f8c0SetPresence(command, party)
	if d.dt0f8c0SlotActive(party) {
		slot := d.dt0f8c0SlotScan(party+408, 15)
		d.DTWrite32(party+uint32(slot+102)*4, 10)
		d.DTWrite32(party+uint32(slot+117)*4, 5)
	}
	if d.dt0f8c0SlotActive(party + 716) {
		slot := d.dt0f8c0SlotScan(party+1124, 15)
		d.DTWrite32(party+uint32(slot+281)*4, 10)
		d.DTWrite32(party+uint32(slot+296)*4, 5)
	}
	if d.dt0f8c0SlotActive(party + 1432) {
		slot := d.dt0f8c0SlotScan(party+1840, 15)
		d.DTWrite32(party+uint32(slot+460)*4, 10)
		d.DTWrite32(party+uint32(slot+475)*4, 5)
	}
	if d.dt0f8c0SlotActive(party + 2148) {
		slot := d.dt0f8c0SlotScan(party+2556, 15)
		d.DTWrite32(party+uint32(slot+639)*4, 10)
		d.DTWrite32(party+uint32(slot+654)*4, 6)
	}
	if d.dt0f8c0SlotActive(party + 2864) {
		slot := d.dt0f8c0SlotScan(party+3272, 15)
		d.DTWrite32(party+uint32(slot+818)*4, 10)
		d.DTWrite32(party+uint32(slot+833)*4, 5)
	}
	d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
		int32(d.DTRead32(command+1452)),
		int32(d.DTRead32(command+1456)),
		int32(d.DTRead32(command+1460)))
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F100101D0 ports sub_100101D0.
func (d *DTRuntime) DT0F8C0_F100101D0(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 3, 1)
	d.dt0f8c0SetPresence(command, party)
	if d.dt0f8c0SlotActive(party) {
		slot := d.dt0f8c0SlotScan(party+628, 2)
		d.DTWrite32(party+uint32(slot+157)*4, 43)
		d.DTWrite32(party+uint32(slot+159)*4, 0xffff_ffff) // -1
	}
	if d.dt0f8c0SlotActive(party + 716) {
		slot := d.dt0f8c0SlotScan(party+1344, 2)
		d.DTWrite32(party+uint32(slot+336)*4, 43)
		d.DTWrite32(party+uint32(slot+338)*4, 0xffff_ffff) // -1
	}
	if d.dt0f8c0SlotActive(party + 1432) {
		slot := d.dt0f8c0SlotScan(party+2060, 2)
		d.DTWrite32(party+uint32(slot+515)*4, 43)
		d.DTWrite32(party+uint32(slot+517)*4, 0xffff_ffff) // -1
	}
	if d.dt0f8c0SlotActive(party + 2864) {
		slot := d.dt0f8c0SlotScan(party+3492, 2)
		d.DTWrite32(party+uint32(slot+873)*4, 43)
		d.DTWrite32(party+uint32(slot+875)*4, 0xffff_ffff) // -1
	}
	if d.DTRead32(command+1480) == 1 || d.DTRead32(command+1484) == 1 ||
		d.DTRead32(command+1488) == 1 || d.DTRead32(command+1496) == 1 {
		d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
			int32(d.DTRead32(command+1452)),
			int32(d.DTRead32(command+1456)),
			int32(d.DTRead32(command+1460)))
	}
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10010400 ports sub_10010400.
func (d *DTRuntime) DT0F8C0_F10010400(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 3, 2)
	d.dt0f8c0Invoke(dt0f8c0F10016940, this)
	if d.DTReadI32(command+2072) > 0 {
		// Walk the pending-entry list: each word selects a character table
		// (index minus five) and a random 1..5 parameter is attached to the
		// queued command of a present character. rand() is consumed for every
		// entry, present or not, to keep the DLL's sequence.
		at := command + 1572
		index := int32(0)
		for {
			entry := d.DTReadI32(at) - 5
			value := DTCremI32(d.DTRand(), 5) + 1
			base := uint32(int32(party) + 156*entry)
			if d.DTReadI32(base+3600) == 1 && d.DTReadI32(base+3716) != 99 {
				d.DTWrite32(base+3740, 52)
				d.DTWrite32(base+3744, uint32(value))
			}
			at += 4
			index++
			if !(index < d.DTReadI32(command+2072)) {
				break
			}
		}
	}
	d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
		int32(d.DTRead32(command+1452)),
		int32(d.DTRead32(command+1456)),
		int32(d.DTRead32(command+1460)))
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10010510 ports sub_10010510.
func (d *DTRuntime) DT0F8C0_F10010510(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 3, 3)
	if d.dt0f8c0SlotActive(party + 2148) {
		slot := d.dt0f8c0SlotScan(party+2740, 3)
		d.DTWrite32(party+uint32(slot+685)*4, 40)
		d.DTWrite32(party+uint32(slot+688)*4, 3)
		d.DTWrite32(party+uint32(slot+691)*4, d.DTRead32(command+180))
	}
	d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
		int32(d.DTRead32(command+1452)),
		int32(d.DTRead32(command+1456)),
		int32(d.DTRead32(command+1460)))
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F100105D0 ports sub_100105D0.
func (d *DTRuntime) DT0F8C0_F100105D0(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 3, 4)
	d.dt0f8c0SetPresence(command, party)
	if d.DTRead32(command+1480) == 1 || d.DTRead32(command+1484) == 1 ||
		d.DTRead32(command+1488) == 1 || d.DTRead32(command+1496) == 1 {
		d.dt0f8c0Invoke(dt0f8c0F10016AB0, this)
		d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
			int32(d.DTRead32(command+1452)),
			int32(d.DTRead32(command+1456)),
			int32(d.DTRead32(command+1460)))
	}
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10010720 ports sub_10010720.
func (d *DTRuntime) DT0F8C0_F10010720(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 3, 5)
	if d.dt0f8c0SlotActive(party + 2148) {
		slot := d.dt0f8c0SlotScan(party+2844, 1)
		d.DTWrite32(party+uint32(slot+711)*4, 54)
		d.DTWrite32(party+uint32(slot+712)*4, 1)
		d.DTWrite32(party+uint32(slot+713)*4, d.DTRead32(command+180))
	}
	d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
		int32(d.DTRead32(command+1452)),
		int32(d.DTRead32(command+1456)),
		int32(d.DTRead32(command+1460)))
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F100107F0 ports sub_100107F0.
func (d *DTRuntime) DT0F8C0_F100107F0(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 3, 6)
	d.dt0f8c0SetPresence(command, party)
	if d.dt0f8c0SlotActive(party) {
		slot := d.dt0f8c0SlotScan(party+408, 15)
		d.DTWrite32(party+uint32(slot+102)*4, 11)
		d.DTWrite32(party+uint32(slot+117)*4, 5)
	}
	if d.dt0f8c0SlotActive(party + 716) {
		slot := d.dt0f8c0SlotScan(party+1124, 15)
		d.DTWrite32(party+uint32(slot+281)*4, 11)
		d.DTWrite32(party+uint32(slot+296)*4, 5)
	}
	if d.dt0f8c0SlotActive(party + 1432) {
		slot := d.dt0f8c0SlotScan(party+1840, 15)
		d.DTWrite32(party+uint32(slot+460)*4, 11)
		d.DTWrite32(party+uint32(slot+475)*4, 5)
	}
	if d.dt0f8c0SlotActive(party + 2148) {
		slot := d.dt0f8c0SlotScan(party+2556, 15)
		d.DTWrite32(party+uint32(slot+639)*4, 11)
		d.DTWrite32(party+uint32(slot+654)*4, 6)
	}
	if d.dt0f8c0SlotActive(party + 2864) {
		slot := d.dt0f8c0SlotScan(party+3272, 15)
		d.DTWrite32(party+uint32(slot+818)*4, 11)
		d.DTWrite32(party+uint32(slot+833)*4, 5)
	}
	d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
		int32(d.DTRead32(command+1452)),
		int32(d.DTRead32(command+1456)),
		int32(d.DTRead32(command+1460)))
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10010A40 ports sub_10010A40.
func (d *DTRuntime) DT0F8C0_F10010A40(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 3, 7)
	if d.dt0f8c0SlotActive(party + 2148) {
		slot := d.dt0f8c0SlotScan(party+2716, 2)
		d.DTWrite32(party+uint32(slot+679)*4, 33)
		d.DTWrite32(party+uint32(slot+681)*4, 6)
		d.DTWrite32(party+uint32(slot+683)*4, d.DTRead32(command+180))
	}
	d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
		int32(d.DTRead32(command+1452)),
		int32(d.DTRead32(command+1456)),
		int32(d.DTRead32(command+1460)))
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10010B10 ports sub_10010B10.
func (d *DTRuntime) DT0F8C0_F10010B10(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 3, 8)
	d.dt0f8c0SetPresence(command, party)
	if d.dt0f8c0SlotActive(party) {
		slot := d.dt0f8c0SlotScan(party+408, 15)
		d.DTWrite32(party+uint32(slot+102)*4, 12)
		d.DTWrite32(party+uint32(slot+117)*4, 5)
	}
	if d.dt0f8c0SlotActive(party + 716) {
		slot := d.dt0f8c0SlotScan(party+1124, 15)
		d.DTWrite32(party+uint32(slot+281)*4, 12)
		d.DTWrite32(party+uint32(slot+296)*4, 5)
	}
	if d.dt0f8c0SlotActive(party + 1432) {
		slot := d.dt0f8c0SlotScan(party+1840, 15)
		d.DTWrite32(party+uint32(slot+460)*4, 12)
		d.DTWrite32(party+uint32(slot+475)*4, 5)
	}
	if d.dt0f8c0SlotActive(party + 2148) {
		slot := d.dt0f8c0SlotScan(party+2556, 15)
		d.DTWrite32(party+uint32(slot+639)*4, 12)
		d.DTWrite32(party+uint32(slot+654)*4, 6)
	}
	if d.dt0f8c0SlotActive(party + 2864) {
		slot := d.dt0f8c0SlotScan(party+3272, 15)
		d.DTWrite32(party+uint32(slot+818)*4, 12)
		d.DTWrite32(party+uint32(slot+833)*4, 5)
	}
	d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
		int32(d.DTRead32(command+1452)),
		int32(d.DTRead32(command+1456)),
		int32(d.DTRead32(command+1460)))
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10010D60 ports sub_10010D60.
func (d *DTRuntime) DT0F8C0_F10010D60(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 3, 9)
	if d.dt0f8c0SlotActive(party + 2148) {
		slot := d.dt0f8c0SlotScan(party+2556, 15)
		d.DTWrite32(party+uint32(slot+639)*4, 13)
		d.DTWrite32(party+uint32(slot+654)*4, 6)
	}
	d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
		int32(d.DTRead32(command+1452)),
		int32(d.DTRead32(command+1456)),
		int32(d.DTRead32(command+1460)))
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10010E20 ports sub_10010E20.
func (d *DTRuntime) DT0F8C0_F10010E20(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 5, 0)
	slot := party + 716*character
	if d.dt0f8c0SlotActive(slot) {
		index := d.dt0f8c0SlotScan(slot+668, 2)
		d.DTWrite32(slot+uint32(index+167)*4, 49)
		d.DTWrite32(slot+uint32(index+169)*4, 0xffff_ffff) // -1
	}
	d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
		int32(d.DTRead32(command+1452)),
		int32(d.DTRead32(command+1456)),
		int32(d.DTRead32(command+1460)))
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10010EF0 ports sub_10010EF0.
func (d *DTRuntime) DT0F8C0_F10010EF0(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 5, 1)
	d.DTWrite32(fp+2, this)
	d.dt0f8c0Invoke(dt0f8c0F10006C80, this, int32(character), int32(fp), int32(fp+1))
	if d.DTRead8(fp) == 1 || d.DTRead8(fp+1) == 1 {
		d.DTWrite32(command+1480, 1)
		slot := party + 716*character
		if d.dt0f8c0SlotActive(slot) {
			index := d.dt0f8c0SlotScan(slot+408, 15)
			d.DTWrite32(slot+uint32(index+102)*4, 14)
			d.DTWrite32(slot+uint32(index+117)*4, 0xffff_ffff) // -1
		}
		d.dt0f8c0Invoke(dt0f8c0F100074E0, d.DTRead32(fp+2),
			int32(d.DTRead32(command+1452)),
			int32(d.DTRead32(command+1456)),
			int32(d.DTRead32(command+1460)))
		d.DTWrite32(command+1048, 1)
		return 0
	}
	d.DTWrite32(command+1480, 0)
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10011000 ports sub_10011000.
func (d *DTRuntime) DT0F8C0_F10011000(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 5, 2)
	d.dt0f8c0Invoke(dt0f8c0F10006D10, this, int32(character), int32(fp), int32(fp+1))
	if d.DTRead8(fp) == 1 && d.DTRead8(fp+1) == 1 {
		d.DTWrite32(command+1480, 1)
		slot := party + 716*character
		if d.dt0f8c0SlotActive(slot) {
			index := d.dt0f8c0SlotScan(slot+528, 2)
			d.DTWrite32(slot+uint32(index+132)*4, 24)
			d.DTWrite32(slot+uint32(index+134)*4, 0xffff_ffff) // -1
		}
		d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
			int32(d.DTRead32(command+1452)),
			int32(d.DTRead32(command+1456)),
			int32(d.DTRead32(command+1460)))
		d.DTWrite32(command+1048, 1)
		return 0
	}
	d.DTWrite32(command+1480, 0)
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10011120 ports sub_10011120.
func (d *DTRuntime) DT0F8C0_F10011120(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 5, 3)
	d.dt0f8c0Invoke(dt0f8c0F10006D10, this, int32(character), int32(fp), int32(fp+1))
	if d.DTRead8(fp) == 1 || d.DTRead8(fp+1) == 1 {
		d.DTWrite32(command+1480, 1)
		slot := party + 716*character
		if d.dt0f8c0SlotActive(slot) {
			index := d.dt0f8c0SlotScan(slot+552, 1)
			d.DTWrite32(slot+uint32(index+138)*4, 29)
			d.DTWrite32(slot+uint32(index+139)*4, 2)
		}
		d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
			int32(d.DTRead32(command+1452)),
			int32(d.DTRead32(command+1456)),
			int32(d.DTRead32(command+1460)))
		d.DTWrite32(command+1048, 1)
		return 0
	}
	d.DTWrite32(command+1480, 0)
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10011240 ports sub_10011240.
func (d *DTRuntime) DT0F8C0_F10011240(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.DTWrite32(fp+2, party)
	d.dt0f8c0SetCommand(command, character, 5, 4)
	d.dt0f8c0Invoke(dt0f8c0F10006D10, this, int32(character), int32(fp), int32(fp+1))
	if d.DTRead8(fp) == 1 || d.DTRead8(fp+1) == 1 {
		slot := uint32(int32(d.DTRead32(fp+2)) + 716*int32(character))
		d.DTWrite32(command+1480, 1)
		if d.dt0f8c0SlotActive(slot) {
			d.DTWrite32(slot+708, 64)
			d.DTWrite32(slot+712, 1)
		}
		// The DLL lets f_10013c90 finish the command (including +1048).
		d.dt0f8c0Invoke(dt0f8c0F10013C90, this)
		return 0
	}
	d.DTWrite32(command+1480, 0)
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10011320 ports sub_10011320.
func (d *DTRuntime) DT0F8C0_F10011320(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 6, 0)
	d.dt0f8c0Invoke(dt0f8c0F10006C80, this, int32(character), int32(fp), int32(fp+1))
	if d.DTRead8(fp) == 1 || d.DTRead8(fp+1) == 1 {
		d.DTWrite32(command+1480, 1)
		slot := party + 716*character
		if d.dt0f8c0SlotActive(slot) {
			index := d.dt0f8c0SlotScan(slot+408, 15)
			d.DTWrite32(slot+uint32(index+102)*4, 14)
			d.DTWrite32(slot+uint32(index+117)*4, 0xffff_ffff) // -1
		}
		d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
			int32(d.DTRead32(command+1452)),
			int32(d.DTRead32(command+1456)),
			int32(d.DTRead32(command+1460)))
		d.DTWrite32(command+1048, 1)
		return 0
	}
	d.DTWrite32(command+1480, 0)
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10011440 ports sub_10011440.
func (d *DTRuntime) DT0F8C0_F10011440(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.DTWrite32(fp+2, this)
	d.dt0f8c0SetCommand(command, character, 6, 1)
	d.dt0f8c0Invoke(dt0f8c0F10006D10, this, int32(character), int32(fp), int32(fp+1))
	if d.DTRead8(fp) == 1 && d.DTRead8(fp+1) == 1 {
		d.DTWrite32(command+1480, 1)
		slot := party + 716*character
		if d.dt0f8c0SlotActive(slot) {
			index := d.dt0f8c0SlotScan(slot+528, 2)
			d.DTWrite32(slot+uint32(index+132)*4, 24)
			d.DTWrite32(slot+uint32(index+134)*4, 0xffff_ffff) // -1
		}
		d.dt0f8c0Invoke(dt0f8c0F100074E0, d.DTRead32(fp+2),
			int32(d.DTRead32(command+1452)),
			int32(d.DTRead32(command+1456)),
			int32(d.DTRead32(command+1460)))
		d.DTWrite32(command+1048, 1)
		return 0
	}
	d.DTWrite32(command+1480, 0)
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10011560 ports sub_10011560.
func (d *DTRuntime) DT0F8C0_F10011560(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 6, 2)
	d.dt0f8c0Invoke(dt0f8c0F10006EC0, this, int32(character), int32(fp), int32(fp+1))
	if d.DTRead8(fp) == 1 || d.DTRead8(fp+1) == 1 {
		d.DTWrite32(command+1480, 1)
		slot := party + 716*character
		if d.dt0f8c0SlotActive(slot) {
			index := d.dt0f8c0SlotScan(slot+544, 1)
			d.DTWrite32(slot+uint32(index+136)*4, 26)
			d.DTWrite32(slot+uint32(index+137)*4, 0xffff_ffff) // -1
		}
		d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
			int32(d.DTRead32(command+1452)),
			int32(d.DTRead32(command+1456)),
			int32(d.DTRead32(command+1460)))
		d.DTWrite32(command+1048, 1)
		return 0
	}
	d.DTWrite32(command+1480, 0)
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10011680 ports sub_10011680.
func (d *DTRuntime) DT0F8C0_F10011680(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 6, 3)
	d.dt0f8c0Invoke(dt0f8c0F10006D10, this, int32(character), int32(fp), int32(fp+1))
	if d.DTRead8(fp) == 1 || d.DTRead8(fp+1) == 1 {
		d.DTWrite32(command+1480, 1)
		slot := party + 716*character
		if d.dt0f8c0SlotActive(slot) {
			index := d.dt0f8c0SlotScan(slot+552, 1)
			d.DTWrite32(slot+uint32(index+138)*4, 29)
			d.DTWrite32(slot+uint32(index+139)*4, 3)
		}
		d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
			int32(d.DTRead32(command+1452)),
			int32(d.DTRead32(command+1456)),
			int32(d.DTRead32(command+1460)))
		d.DTWrite32(command+1048, 1)
		return 0
	}
	d.DTWrite32(command+1480, 0)
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F100117A0 ports sub_100117A0.
func (d *DTRuntime) DT0F8C0_F100117A0(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.DTWrite32(fp+2, party)
	d.dt0f8c0SetCommand(command, character, 6, 4)
	d.dt0f8c0Invoke(dt0f8c0F10006EC0, this, int32(character), int32(fp), int32(fp+1))
	if d.DTRead8(fp) == 1 || d.DTRead8(fp+1) == 1 {
		slot := uint32(int32(d.DTRead32(fp+2)) + 716*int32(character))
		d.DTWrite32(command+1480, 1)
		if d.dt0f8c0SlotActive(slot) {
			d.DTWrite32(slot+708, 65)
			d.DTWrite32(slot+712, 1)
		}
		d.dt0f8c0Invoke(dt0f8c0F10013C90, this)
		return 0
	}
	d.DTWrite32(command+1480, 0)
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10011880 ports sub_10011880.
func (d *DTRuntime) DT0F8C0_F10011880(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 7, 0)
	d.dt0f8c0Invoke(dt0f8c0F10006D10, this, int32(character), int32(fp), int32(fp+1))
	if d.DTRead8(fp) == 1 || d.DTRead8(fp+1) == 1 {
		d.DTWrite32(command+1480, 1)
		slot := party + 716*character
		if d.dt0f8c0SlotActive(slot) {
			index := d.dt0f8c0SlotScan(slot+408, 15)
			d.DTWrite32(slot+uint32(index+102)*4, 15)
			d.DTWrite32(slot+uint32(index+117)*4, 0xffff_ffff) // -1
		}
		d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
			int32(d.DTRead32(command+1452)),
			int32(d.DTRead32(command+1456)),
			int32(d.DTRead32(command+1460)))
		d.DTWrite32(command+1048, 1)
		return 0
	}
	d.DTWrite32(command+1480, 0)
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F100119A0 ports sub_100119A0.
func (d *DTRuntime) DT0F8C0_F100119A0(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 7, 1)
	slot := party + 716*character
	if !d.dt0f8c0SlotActive(slot) {
		d.DTWrite32(command+1048, 1)
		return 0
	}
	index := d.dt0f8c0SlotScan(slot+644, 3)
	d.DTWrite32(slot+uint32(index+161)*4, 47)
	d.DTWrite32(slot+uint32(index+164)*4, 3)
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10011A50 ports sub_10011A50.
func (d *DTRuntime) DT0F8C0_F10011A50(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 7, 2)
	d.dt0f8c0Invoke(dt0f8c0F10006D10, this, int32(character), int32(fp), int32(fp+1))
	if d.DTRead8(fp) == 1 || d.DTRead8(fp+1) == 1 {
		d.DTWrite32(command+1480, 1)
		slot := party + 716*character
		if d.dt0f8c0SlotActive(slot) {
			index := d.dt0f8c0SlotScan(slot+544, 1)
			d.DTWrite32(slot+uint32(index+136)*4, 27)
			d.DTWrite32(slot+uint32(index+137)*4, 0xffff_ffff) // -1
		}
		d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
			int32(d.DTRead32(command+1452)),
			int32(d.DTRead32(command+1456)),
			int32(d.DTRead32(command+1460)))
		d.DTWrite32(command+1048, 1)
		return 0
	}
	d.DTWrite32(command+1480, 0)
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10011B70 ports sub_10011B70.
func (d *DTRuntime) DT0F8C0_F10011B70(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 7, 3)
	d.dt0f8c0Invoke(dt0f8c0F10006D10, this, int32(character), int32(fp), int32(fp+1))
	if d.DTRead8(fp) == 1 || d.DTRead8(fp+1) == 1 {
		d.DTWrite32(command+1480, 1)
		slot := party + 716*character
		if d.dt0f8c0SlotActive(slot) {
			index := d.dt0f8c0SlotScan(slot+552, 1)
			d.DTWrite32(slot+uint32(index+138)*4, 29)
			d.DTWrite32(slot+uint32(index+139)*4, 4)
		}
		d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
			int32(d.DTRead32(command+1452)),
			int32(d.DTRead32(command+1456)),
			int32(d.DTRead32(command+1460)))
		d.DTWrite32(command+1048, 1)
		return 0
	}
	d.DTWrite32(command+1480, 0)
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10011C90 ports sub_10011C90.
func (d *DTRuntime) DT0F8C0_F10011C90(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.DTWrite32(fp+2, party)
	d.dt0f8c0SetCommand(command, character, 7, 4)
	d.dt0f8c0Invoke(dt0f8c0F10006D10, this, int32(character), int32(fp), int32(fp+1))
	if d.DTRead8(fp) == 1 || d.DTRead8(fp+1) == 1 {
		slot := uint32(int32(d.DTRead32(fp+2)) + 716*int32(character))
		d.DTWrite32(command+1480, 1)
		if d.dt0f8c0SlotActive(slot) {
			d.DTWrite32(slot+708, 66)
			d.DTWrite32(slot+712, 1)
		}
		d.dt0f8c0Invoke(dt0f8c0F10013C90, this)
		return 0
	}
	d.DTWrite32(command+1480, 0)
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10011D70 ports sub_10011D70.
func (d *DTRuntime) DT0F8C0_F10011D70(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 8, 0)
	slot := party + 716*character
	if d.dt0f8c0SlotActive(slot) {
		index := d.dt0f8c0SlotScan(slot+408, 15)
		d.DTWrite32(slot+uint32(index+102)*4, 16)
		d.DTWrite32(slot+uint32(index+117)*4, 0xffff_ffff) // -1
	}
	d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
		int32(d.DTRead32(command+1452)),
		int32(d.DTRead32(command+1456)),
		int32(d.DTRead32(command+1460)))
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10011E40 ports sub_10011E40.
func (d *DTRuntime) DT0F8C0_F10011E40(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 8, 1)
	d.dt0f8c0Invoke(dt0f8c0F10006B80, this, int32(character), int32(fp))
	if d.DTRead8(fp) == 1 {
		d.DTWrite32(command+1480, 1)
		slot := party + 716*character
		if d.dt0f8c0SlotActive(slot) {
			index := d.dt0f8c0SlotScan(slot+408, 15)
			d.DTWrite32(slot+uint32(index+102)*4, 17)
			d.DTWrite32(slot+uint32(index+117)*4, 0xffff_ffff) // -1
		}
		d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
			int32(d.DTRead32(command+1452)),
			int32(d.DTRead32(command+1456)),
			int32(d.DTRead32(command+1460)))
		d.DTWrite32(command+1048, 1)
		return 0
	}
	if d.DTRead8(fp) == 0 {
		d.DTWrite32(command+1480, 0)
	}
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10011F50 ports sub_10011F50.
func (d *DTRuntime) DT0F8C0_F10011F50(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 8, 2)
	slot := party + 716*character
	if !d.dt0f8c0SlotActive(slot) {
		d.DTWrite32(command+1048, 1)
		return 0
	}
	index := d.dt0f8c0SlotScan(slot+644, 3)
	d.DTWrite32(slot+uint32(index+161)*4, 45)
	d.DTWrite32(slot+uint32(index+164)*4, 1)
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F10012000 ports sub_10012000.
func (d *DTRuntime) DT0F8C0_F10012000(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 8, 3)
	slot := party + 716*character
	if d.dt0f8c0SlotActive(slot) {
		index := d.dt0f8c0SlotScan(slot+552, 1)
		d.DTWrite32(slot+uint32(index+138)*4, 30)
		d.DTWrite32(slot+uint32(index+139)*4, 1)
	}
	d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
		int32(d.DTRead32(command+1452)),
		int32(d.DTRead32(command+1456)),
		int32(d.DTRead32(command+1460)))
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F100120C0 ports sub_100120C0.
func (d *DTRuntime) DT0F8C0_F100120C0(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 8, 4)
	d.dt0f8c0Invoke(dt0f8c0F10006E30, this, int32(character), int32(fp), int32(fp+1))
	if d.DTRead8(fp) == 1 || d.DTRead8(fp+1) == 1 {
		d.DTWrite32(command+1480, 1)
		slot := party + 716*character
		if d.dt0f8c0SlotActive(slot) {
			index := d.dt0f8c0SlotScan(slot+408, 15)
			d.DTWrite32(slot+uint32(index+102)*4, 18)
			d.DTWrite32(slot+uint32(index+117)*4, 0xffff_ffff) // -1
		}
		d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
			int32(d.DTRead32(command+1452)),
			int32(d.DTRead32(command+1456)),
			int32(d.DTRead32(command+1460)))
		d.DTWrite32(command+1048, 1)
		return 0
	}
	d.DTWrite32(command+1480, 0)
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F100121E0 ports sub_100121E0.
func (d *DTRuntime) DT0F8C0_F100121E0(this uint32) int32 {
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.dt0f8c0SetCommand(command, character, 9, 0)
	slot := party + 716*character
	if d.dt0f8c0SlotActive(slot) {
		index := d.dt0f8c0SlotScan(slot+408, 15)
		d.DTWrite32(slot+uint32(index+102)*4, 19)
		d.DTWrite32(slot+uint32(index+117)*4, 0xffff_ffff) // -1
	}
	d.dt0f8c0Invoke(dt0f8c0F100074E0, this,
		int32(d.DTRead32(command+1452)),
		int32(d.DTRead32(command+1456)),
		int32(d.DTRead32(command+1460)))
	d.DTWrite32(command+1048, 1)
	return 0
}

// DT0F8C0_F100122B0 ports sub_100122B0.
func (d *DTRuntime) DT0F8C0_F100122B0(this uint32) int32 {
	fp := d.DTEnter(16)
	defer d.DTLeave(16)
	party, command := d.dt0f8c0Objects(this)
	character := d.DTRead32(command + 1388)
	d.DTWrite32(fp+2, this)
	d.dt0f8c0SetCommand(command, character, 9, 1)
	d.dt0f8c0Invoke(dt0f8c0F10006BF0, this, int32(character), int32(fp), int32(fp+1))
	if d.DTRead8(fp) == 1 || d.DTRead8(fp+1) == 1 {
		d.DTWrite32(command+1480, 1)
		slot := party + 716*character
		if d.dt0f8c0SlotActive(slot) {
			index := d.dt0f8c0SlotScan(slot+528, 2)
			d.DTWrite32(slot+uint32(index+132)*4, 25)
			d.DTWrite32(slot+uint32(index+134)*4, 0xffff_ffff) // -1
		}
		d.dt0f8c0Invoke(dt0f8c0F100074E0, d.DTRead32(fp+2),
			int32(d.DTRead32(command+1452)),
			int32(d.DTRead32(command+1456)),
			int32(d.DTRead32(command+1460)))
		d.DTWrite32(command+1048, 1)
		return 0
	}
	d.DTWrite32(command+1480, 0)
	d.DTWrite32(command+1048, 1)
	return 0
}

// init installs every function of this file in the native registry.
func init() {
	DTRegisterMethod(0x1000f8c0, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F1000F8C0(c.This) })
	DTRegisterMethod(0x1000fa20, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F1000FA20(c.This) })
	DTRegisterMethod(0x1000fab0, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F1000FAB0(c.This) })
	DTRegisterMethod(0x1000fb60, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F1000FB60(c.This) })
	DTRegisterMethod(0x1000fc30, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F1000FC30(c.This) })
	DTRegisterMethod(0x1000fd30, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F1000FD30(c.This) })
	DTRegisterMethod(0x1000fdf0, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F1000FDF0(c.This) })
	DTRegisterMethod(0x1000fe80, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F1000FE80(c.This) })
	DTRegisterMethod(0x1000ff80, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F1000FF80(c.This) })
	DTRegisterMethod(0x100101d0, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F100101D0(c.This) })
	DTRegisterMethod(0x10010400, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10010400(c.This) })
	DTRegisterMethod(0x10010510, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10010510(c.This) })
	DTRegisterMethod(0x100105d0, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F100105D0(c.This) })
	DTRegisterMethod(0x10010720, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10010720(c.This) })
	DTRegisterMethod(0x100107f0, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F100107F0(c.This) })
	DTRegisterMethod(0x10010a40, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10010A40(c.This) })
	DTRegisterMethod(0x10010b10, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10010B10(c.This) })
	DTRegisterMethod(0x10010d60, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10010D60(c.This) })
	DTRegisterMethod(0x10010e20, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10010E20(c.This) })
	DTRegisterMethod(0x10010ef0, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10010EF0(c.This) })
	DTRegisterMethod(0x10011000, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10011000(c.This) })
	DTRegisterMethod(0x10011120, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10011120(c.This) })
	DTRegisterMethod(0x10011240, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10011240(c.This) })
	DTRegisterMethod(0x10011320, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10011320(c.This) })
	DTRegisterMethod(0x10011440, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10011440(c.This) })
	DTRegisterMethod(0x10011560, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10011560(c.This) })
	DTRegisterMethod(0x10011680, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10011680(c.This) })
	DTRegisterMethod(0x100117a0, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F100117A0(c.This) })
	DTRegisterMethod(0x10011880, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10011880(c.This) })
	DTRegisterMethod(0x100119a0, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F100119A0(c.This) })
	DTRegisterMethod(0x10011a50, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10011A50(c.This) })
	DTRegisterMethod(0x10011b70, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10011B70(c.This) })
	DTRegisterMethod(0x10011c90, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10011C90(c.This) })
	DTRegisterMethod(0x10011d70, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10011D70(c.This) })
	DTRegisterMethod(0x10011e40, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10011E40(c.This) })
	DTRegisterMethod(0x10011f50, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10011F50(c.This) })
	DTRegisterMethod(0x10012000, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F10012000(c.This) })
	DTRegisterMethod(0x100120c0, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F100120C0(c.This) })
	DTRegisterMethod(0x100121e0, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F100121E0(c.This) })
	DTRegisterMethod(0x100122b0, func(d *DTRuntime, c DTContext) { d.DT0F8C0_F100122B0(c.This) })
}
