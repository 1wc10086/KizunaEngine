package vm

// RealLiveMax additions to module 1:4 (the system functions), ported from
// siglus_rs-main/crates/reallive/src/modules/sys_max.rs.
//
// This is the 1:4 half of that file (dispatch); its 0:4 additions
// (event_loop) belong to dispatchSysEventLoop and are wired separately.
//
// Many of these functions only change the original's own UI (hint icons,
// window menus, MMX use, ...). They are kept in Sys.Remembered so a script
// that sets a switch and reads it back sees what it wrote, even though the
// Kizuna host draws the UI.

import (
	"fmt"
	"math/bits"
	"sort"
	"strings"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/gfx"
	"kizuna/enginego/brand/reallive/vm/sysenv"
	"kizuna/enginego/brand/reallive/vm/text"
)

// sysMaxExbtnMod is where SET_WINDOW_EXBTN_MOD values live, by button
// (the reference's EXBTN_MOD).
const sysMaxExbtnMod uint16 = 4580

// sysMaxRememberedEntry is a remembered switch: the setter opcode, the
// getter opcode and the value a getter reports before anything is set.
type sysMaxRememberedEntry struct {
	setter   uint16
	getter   uint16
	fallback int32
}

// sysMaxRemembered is the reference's REMEMBERED table: (setter, getter,
// default) pairs. An ON/OFF pair is written as setters n (1) and n+1 (0).
var sysMaxRemembered = []sysMaxRememberedEntry{
	// SET/GET_OWNER_AUTOMODE_MOJIWAIT, _MINWAIT
	{191, 196, 0},
	{192, 197, 0},
	// SET/GET_SELCOM_* modes
	{240, 241, 0},
	{242, 243, 0},
	{244, 245, 0},
	{246, 247, 0},
	{248, 249, 0},
	{229, 228, 0},
	// GET/SET_MOUSEMOVE_USE, _MOUSECURSOR_DISP
	{251, 250, 1},
	{253, 252, 1},
	// SET/GET_RETURNWAIT
	{341, 340, 0},
	// SET_RETURNCURSOR_DISP / GET_RETURNCURSOR_DISP
	{367, 360, 1},
	// SET/GET_HINT_AUTOMODE_DISP, _READJUMP_DISP
	{375, 374, 1},
	{377, 376, 1},
	// SET/GET_MMX_USE
	{380, 381, 0},
	// system flags (22xx setters, 23xx getters) with no counterpart here
	{2239, 2339, 255},
	{2280, 2380, 0},
	{2281, 2381, 0},
	{2282, 2382, 0},
	{2283, 2383, 0},
	{2284, 2384, 100},
}

// sysMaxSwitchPairs are ON/OFF setter pairs remembered under the ON opcode.
var sysMaxSwitchPairs = [][2]uint16{
	{170, 171},   // SET_ALTKEYMENU_ON / OFF
	{220, 221},   // SET_SELCOM_FLUSH_ON / OFF
	{222, 223},   // SET_SELCOM_WAIT_ON / OFF
	{224, 225},   // SET_SELCOM_MOUSESET_ON / OFF
	{226, 227},   // SET_SELCOM_WINDOWCLOSE_ON / OFF
	{230, 231},   // SET_SELCOM_WINDOWCLEAR_ON / OFF
	{343, 344},   // SET_RETURNWAITMOD_ON / OFF
	{361, 362},   // SET_RETURNCURSOR_ON / OFF
	{370, 371},   // SET_HINT_AUTOMODE_ON / OFF
	{372, 373},   // SET_HINT_READJUMP_ON / OFF
	{1250, 1251}, // SET_WINDOWMENU_FILE_ON / OFF
	{1252, 1253}, // SET_WINDOWMENU_SYSTEM_ON / OFF
	{1602, 1603}, // CURSORAREA_ON / OFF
	{2400, 2500}, // ENABLE / DISENABLE_SYSTEMMENU_OBJECT1
	{2401, 2501}, // ... _OBJECT2
	{2403, 2503}, // ... _WAIPKEYJUMP
	{2404, 2504}, // ... _SYSBTNHIDE
}

// sysMaxBool converts a Go condition to the 0/1 a script expects.
func sysMaxBool(value bool) int32 {
	if value {
		return 1
	}
	return 0
}

// sysMaxRememberedValue is the last value a setter stored, or its default.
func sysMaxRememberedValue(m *Machine, key uint16, fallback int32) int32 {
	if value, ok := m.Sys.Remembered[key]; ok {
		return value
	}
	return fallback
}

// sysMaxWriteStr writes value to parameter index when the command has one
// (the reference's write_str).
func sysMaxWriteStr(m *Machine, command *format.Command, index int, value string) error {
	if index >= len(command.Params) {
		return nil
	}
	target, err := m.StrTargetParam(command, index)
	if err != nil {
		return err
	}
	return m.WriteString(target, value)
}

// sysMaxFlagRef is the global intZ reference a CG flag number names.
func sysMaxFlagRef(flag int32) IntRef {
	return IntRef{Bank: BankZ, Index: flag}
}

// sysMaxFlagValue reads a CG flag, treating out-of-range numbers as unset
// instead of letting the raw bank read panic.
func sysMaxFlagValue(m *Machine, flag int32) int32 {
	if flag < 0 || flag >= BankSize {
		return 0
	}
	value, err := m.ReadInt(sysMaxFlagRef(flag))
	if err != nil {
		return 0
	}
	return value
}

// sysMaxSetFlag writes a CG flag, ignoring out-of-range numbers.
func sysMaxSetFlag(m *Machine, flag, value int32) error {
	if flag < 0 || flag >= BankSize {
		return nil
	}
	return m.WriteInt(sysMaxFlagRef(flag), value)
}

// ---- save slots ---------------------------------------------------------
//
// Slots are files under SaveNativeSaveDir when persistence is on and kept in
// Machine.SavedInMemory otherwise; SaveNativeSlotBytes reads both. DATASAVE,
// DATALOAD, the reserved quick slot and the copy/swap/delete opcodes all go
// through that layer, so a save written by a script survives the session.

// sysMaxSlotCount is the number of numbered slots the built-in menus offer:
// #SAVE_CNT, then #SAVEFILE_CNT, 100 by default (the reference's
// ui::slot_count).
func sysMaxSlotCount(m *Machine) int32 {
	return clamp(m.Gameexe.IntOr("SAVE_CNT", m.Gameexe.IntOr("SAVEFILE_CNT", 100)), 1, 1000)
}

// sysMaxQuickSlot is the quick-save slot: the one after the numbered slots
// (save.rs's quick_slot).
func sysMaxQuickSlot(m *Machine) int32 { return sysMaxSlotCount(m) }

// sysMaxSlotData is the saved bytes of a slot, from memory or disk.
func sysMaxSlotData(m *Machine, slot int32) ([]byte, bool) {
	return SaveNativeSlotBytes(m, slot)
}

// sysMaxSlotExists reports whether a slot has a save.
func sysMaxSlotExists(m *Machine, slot int32) bool {
	_, ok := sysMaxSlotData(m, slot)
	return ok
}

// sysMaxSlotHeader reads the header of a slot (the save menu shows it without
// restoring the game).
func sysMaxSlotHeader(m *Machine, slot int32) (SaveNativeHeader, bool) {
	data, ok := sysMaxSlotData(m, slot)
	if !ok {
		return SaveNativeHeader{}, false
	}
	header, err := SaveNativeReadHeader(data)
	if err != nil {
		return SaveNativeHeader{}, false
	}
	return header, true
}

// sysMaxSlotExtra reads the RealLiveMax extra block of a slot. Like the
// reference's slot_extra, a slot without the section has an empty extra; only
// a missing slot reports false.
func sysMaxSlotExtra(m *Machine, slot int32) (SaveNativeExtra, bool) {
	data, ok := sysMaxSlotData(m, slot)
	if !ok {
		return SaveNativeExtra{}, false
	}
	sections, err := SaveNativeSections(data, SaveNativeSlotMagic)
	if err != nil {
		return SaveNativeExtra{}, false
	}
	for _, section := range sections {
		if section.Name != "extra" {
			continue
		}
		extra, err := SaveNativeReadExtra(format.NewReader(section.Body))
		if err != nil {
			return SaveNativeExtra{}, false
		}
		return extra, true
	}
	return SaveNativeExtra{}, true
}

// sysMaxSetSlotExtra replaces the extra block of a slot, keeping every other
// section as it was (the reference drops all old extra sections and appends
// one), and writes the result back through the slot store.
func sysMaxSetSlotExtra(m *Machine, slot int32, extra SaveNativeExtra) error {
	data, ok := sysMaxSlotData(m, slot)
	if !ok {
		return nil
	}
	sections, err := SaveNativeSections(data, SaveNativeSlotMagic)
	if err != nil {
		return err
	}
	w := format.NewWriter()
	w.Data = append(w.Data, SaveNativeSlotMagic...)
	for _, section := range sections {
		if section.Name == "extra" {
			continue
		}
		w.Str(section.Name)
		w.Bytes(section.Body)
	}
	w.Section("extra", func(w *format.Writer) { SaveNativeWriteExtra(w, &extra) })
	return SaveNativeStoreSlot(m, slot, w.Data)
}

// sysMaxSaveThumbnail uses the retained capture when the script made one.
// Otherwise a slot gets a thumbnail from the current frame.
func sysMaxSaveThumbnail(m *Machine) *gfx.Surface {
	if m.Sys != nil && m.Sys.SaveThumbnail != nil {
		return m.Sys.SaveThumbnail
	}
	return SaveNativeCapture(m)
}

// sysMaxSaveSlot writes the current savepoint to a slot with the VM's native
// serializer, stores it (file when persistence is on) and updates the global
// save, like the reference's save_slot.
func sysMaxSaveSlot(m *Machine, slot int32) error {
	return m.SaveNamedSlot(slot, sysMaxSaveThumbnail(m), "")
}

// sysMaxLoadSlot restores a slot, optionally keeping the last selection like
// the _SELKEEP forms. A missing slot stores 0 and does not jump.
func sysMaxLoadSlot(m *Machine, slot int32, keepSelection bool) (bool, error) {
	data, ok := sysMaxSlotData(m, slot)
	if !ok {
		m.Store = 0
		return false, nil
	}
	selection := m.PreviousSelection
	if err := m.LoadNativeSlot(data); err != nil {
		return false, err
	}
	if keepSelection {
		m.PreviousSelection = selection
	}
	return true, nil
}

// RealLiveMax's quick commands use the same reserved slot as the menu.
func sysMaxQuickSave(m *Machine) error {
	return sysMaxSaveSlot(m, sysMaxQuickSlot(m))
}

func sysMaxQuickLoad(m *Machine, keepSelection bool) (bool, error) {
	return sysMaxLoadSlot(m, sysMaxQuickSlot(m), keepSelection)
}

// sysMaxDateLess orders save dates (year, month, ...) oldest first.
func sysMaxDateLess(a, b [8]int32) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// sysMaxIndexSeries is the reference's index_series: the value of a
// TIMETABLE-style animation at index, offset from the start, given its initial
// value and tagged segments. With lengths (TIMETABLELEN), segment times are
// durations counted from the previous segment's end.
func sysMaxIndexSeries(m *Machine, command *format.Command, lengths bool) (int32, error) {
	index, err := m.IntParam(command, 0)
	if err != nil {
		return 0, err
	}
	offset, err := m.IntParam(command, 1)
	if err != nil {
		return 0, err
	}
	init, err := m.IntParam(command, 2)
	if err != nil {
		return 0, err
	}
	value := init
	previousFinished := false
	elapsed := int32(0)
	for position := 3; position < len(command.Params); position++ {
		expression := &command.Params[position].Value
		if expression.Kind != format.ExprSpecial {
			continue
		}
		values := make([]int32, 0, len(expression.Pieces))
		for i := range expression.Pieces {
			piece, err := m.EvalInt(&expression.Pieces[i])
			if err != nil {
				return 0, err
			}
			values = append(values, piece)
		}
		arg := func(i int) int32 {
			if i < len(values) {
				return values[i]
			}
			return 0
		}
		switch expression.Tag {
		// _SET(value): after a finished segment it restarts the base value.
		case 0:
			if len(values) > 0 && previousFinished {
				value = values[0]
				init = values[0]
			}
		// _MOVE / _MOVE without a wait: (start, end, endValue[, mode]).
		case 1, 2:
			if len(values) < 3 {
				continue
			}
			start, end := values[0], values[1]
			if lengths {
				start = elapsed + start
				elapsed = start + end
				end = elapsed
			}
			start += offset
			end += offset
			if index > start && index < end {
				value += interpolate(start, index, end, values[2]-init, arg(3))
				previousFinished = false
			} else if index >= end {
				value = values[2]
				init = values[2]
				previousFinished = true
			}
		}
	}
	return value, nil
}

// dispatchSysMax handles the RealLiveMax system functions. The bool is
// false when the opcode is not one of them, so the caller can fall back to
// Machine.Unimplemented.
func dispatchSysMax(m *Machine, command *format.Command) (Next, bool, error) {
	opcode := command.Op.Opcode

	// Remembered switches come first, as in the reference: setters store
	// their argument, getters report the stored value (or the default).
	for _, entry := range sysMaxRemembered {
		if opcode != entry.setter && opcode != entry.getter {
			continue
		}
		if opcode == entry.setter {
			value, err := m.IntParamOr(command, 0, entry.fallback)
			if err != nil {
				return NextAdvance, true, err
			}
			m.Sys.Remembered[entry.setter] = value
		} else {
			m.Store = sysMaxRememberedValue(m, entry.setter, entry.fallback)
		}
		return NextAdvance, true, nil
	}
	// ON/OFF pairs share one remembered value under the ON opcode.
	for _, pair := range sysMaxSwitchPairs {
		if opcode != pair[0] && opcode != pair[1] {
			continue
		}
		m.Sys.Remembered[pair[0]] = sysMaxBool(opcode == pair[0])
		return NextAdvance, true, nil
	}

	// GET_SYSTEM_FLAG_DEFAULT_*: the default settings, 2622..2671.
	if opcode >= 2622 && opcode <= 2671 {
		m.Store = sysMaxSystemDefault(m, opcode)
		return NextAdvance, true, nil
	}
	// CG table queries by name, list, flag and group (1800..1853; the
	// 1505..1510 forms are in the switch below).
	if opcode >= 1800 && opcode <= 1853 {
		return sysMaxCgTable(m, command)
	}

	switch opcode {
	// SLEEP: give up the rest of the frame.
	case 1:
		m.YieldFrame = true
	// TIMEWAITKEY_NOMOUSECLEAR / DONTJUMP_TIMEWAIT(KEY)(_NOMOUSECLEAR):
	// timed waits a click ends (the KEY forms) and that skip mode does not
	// shorten (the DONTJUMP forms).
	case 102, 103, 104, 105:
		duration, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		wait := ForMS(m, duration)
		if opcode != 103 {
			wait.Cancellable()
		}
		if opcode >= 103 {
			wait.UnskippableWait()
		}
		m.PushLongOp(wait)
	// KEYWAIT_NOMOUSECLEAR
	case 107:
		m.PushLongOp(WaitForEvent(WaitEvent{Kind: WaitNone}).Cancellable())
	// DBLCLKCLEAR / DBLCLKCHECK(_LEFT/_RIGHT)(x, y, clicked)
	case 134:
		m.Sys.Input.DoubleClicks = [2]*sysenv.Point{}
	case 135, 136, 137:
		clicks := m.Sys.Input.DoubleClicks
		m.Sys.Input.DoubleClicks = [2]*sysenv.Point{}
		clicked := func(point *sysenv.Point) []int32 {
			if point == nil {
				return []int32{0, 0, 0}
			}
			return []int32{point.X, point.Y, 1}
		}
		var values []int32
		switch opcode {
		case 135:
			values = append(clicked(clicks[0]), clicked(clicks[1])...)
		case 136:
			values = clicked(clicks[0])
		default:
			values = clicked(clicks[1])
		}
		any := false
		for index := 2; index < len(values); index += 3 {
			if values[index] != 0 {
				any = true
			}
		}
		m.Store = sysMaxBool(any)
		if err := writeTargets(m, command, 0, values); err != nil {
			return NextAdvance, true, err
		}
	// MOUSEWHEELCLEAR / MOUSEWHEELCHECK (-1 up, 1 down) / ..CNT
	case 139:
		m.Sys.Input.Wheel = 0
	case 140:
		switch {
		case m.Sys.Input.Wheel > 0:
			m.Store = 1
		case m.Sys.Input.Wheel < 0:
			m.Store = -1
		default:
			m.Store = 0
		}
	case 141:
		m.Store = m.Sys.Input.Wheel
	// SET_MOUSEAREA / CLR_MOUSEAREA: the pointer is confined there.
	case 160:
		values, err := m.IntParamsFrom(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		if len(values) >= 4 {
			area := [4]int32{values[0], values[1], values[2], values[3]}
			m.Sys.MouseArea = &area
		}
	case 161:
		m.Sys.MouseArea = nil
	// AUTOMODEWAIT...: in auto mode, the pause auto mode gives the page
	// just shown (clicks end it for the KEY forms); otherwise nothing.
	case 180, 181, 182, 183, 184, 185:
		if !m.Sys.Settings.AutoMode {
			m.Store = 0
			break
		}
		chars := m.Sys.Text.ActiveState().CharsSincePause
		settings := &m.Sys.Settings
		duration := settings.AutoBaseTime + settings.AutoCharTime*chars
		wait := ForMS(m, duration)
		if opcode == 181 || opcode == 182 || opcode == 184 || opcode == 185 {
			wait.Cancellable()
		}
		if opcode >= 183 {
			wait.UnskippableWait()
		}
		m.PushLongOp(wait)
	// SET/GET_WAIP_WINDOWCLOSE_MOD, SET/GET_GRPCOM_WINDOWCLOSE_MOD
	case 212:
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		m.Sys.WipeClosesWindows = value != 0
	case 213:
		m.Store = sysMaxBool(m.Sys.WipeClosesWindows)
	case 217:
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		m.Sys.GrpClosesWindows = value != 0
	case 218:
		m.Store = sysMaxBool(m.Sys.GrpClosesWindows)
	// ALLSET_READFLAG / ALLCLR_READFLAG: every line read / unread.
	case 310:
		m.Memory.Global.AllRead = true
	case 311:
		m.Memory.Global.Kidoku = make(map[int32][]uint64)
		m.Memory.Global.AllRead = false
	// GET_JUMPSTATE / SET_JUMP_ENABLE / SET_JUMP_DISENABLE (skip mode)
	case 355:
		m.Store = sysMaxBool(m.Sys.Syscom.SkipMode)
	case 356:
		m.Sys.Syscom.SkipModeAllowed = true
	case 357:
		m.Sys.Syscom.SkipModeAllowed = false
	// GET_R_CURSORNO / GET_P_CURSORNO
	case 363, 365:
		m.Store = m.Sys.KeyCursor
	// SET_WINDOW_WAKUMOD(window, mod) / SET_WINDOW_ATTRMOD(window, mod)
	case 417, 428:
		window, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		value, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, true, err
		}
		if config, ok := m.Sys.Text.WindowMut(window); ok {
			if opcode == 417 {
				config.WakuMod = value
			} else {
				config.AttrMod = value
			}
		}
	// GET/SET_WINDOW_EXBTN_MOD(button[, mod]): extra window buttons.
	case 458:
		button, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		m.Store = sysMaxRememberedValue(m, sysMaxExbtnMod+uint16(clamp(button, 0, 9)), 1)
	case 459:
		var button, value int32
		var err error
		if len(command.Params) >= 2 {
			if button, err = m.IntParam(command, 0); err != nil {
				return NextAdvance, true, err
			}
			value, err = m.IntParam(command, 1)
		} else {
			button = -1
			value, err = m.IntParam(command, 0)
		}
		if err != nil {
			return NextAdvance, true, err
		}
		first, last := int32(0), int32(0)
		if button < 0 {
			last = 9
		} else {
			first = min(button, 9)
			last = first
		}
		for b := first; b <= last; b++ {
			m.Sys.Remembered[sysMaxExbtnMod+uint16(b)] = value
		}
	// INIT_WINDOW_OPEN_ANIME / _CLOSE_ANIME([window]): back to the Gameexe
	// animation; GET/SET_WINDOW_ANIME_MOD(window[, mod]).
	case 470, 471:
		var windows []int32
		if len(command.Params) > 0 {
			window, err := m.IntParam(command, 0)
			if err != nil {
				return NextAdvance, true, err
			}
			windows = []int32{window}
		} else {
			for index := range m.Sys.Text.Windows {
				windows = append(windows, int32(index))
			}
		}
		for _, window := range windows {
			fresh := text.WindowConfigFromGameexe(m.Gameexe, int(max(window, 0)))
			config, ok := m.Sys.Text.WindowMut(window)
			if !ok {
				continue
			}
			if opcode == 470 {
				config.OpenAnmMod = fresh.OpenAnmMod
				config.OpenAnmTime = fresh.OpenAnmTime
			} else {
				config.CloseAnmMod = fresh.CloseAnmMod
				config.CloseAnmTime = fresh.CloseAnmTime
			}
		}
	case 472:
		window, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		if config, ok := m.Sys.Text.Window(window); ok && config.AnmEnabled {
			m.Store = 1
		} else {
			m.Store = 0
		}
	case 473:
		window, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		value, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, true, err
		}
		if config, ok := m.Sys.Text.WindowMut(window); ok {
			config.AnmEnabled = value != 0
		}
	// READJUMP_START_CHECK: skip mode is on.
	case 746:
		m.Store = sysMaxBool(m.Sys.Syscom.SkipMode)
	// MESSAGE_ERASE(_CHECK): hide the windows until a click, as the right
	// button does.
	case 750:
		showBackground(m)
	case 751:
		m.Store = sysMaxBool(m.Sys.Text.HiddenTemporarily)
	// MSGBK_START(_CHECK): open the backlog on its last page.
	case 755:
		if count := len(m.Sys.Text.Backlog); count > 0 {
			index := count - 1
			m.Sys.Text.BacklogView = &index
		}
	case 756:
		m.Store = sysMaxBool(m.Sys.Text.BacklogView != nil)
	// GET/SET_LAST_KOE_COMMAND(koe, ctrl), KOE_REPLAY(_CHECK),
	// GET_KOE_REPLAY(koe, ctrl): the last voice, for replaying.
	case 780, 797:
		koe, ctrl := m.Sys.LastKoe[0], m.Sys.LastKoe[1]
		if err := writeTargets(m, command, 0, []int32{koe, ctrl}); err != nil {
			return NextAdvance, true, err
		}
		m.Store = sysMaxBool(koe >= 0)
	case 781:
		koe, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		ctrl, err := m.IntParamOr(command, 1, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		m.Sys.LastKoe = [2]int32{koe, ctrl}
	case 795:
		if koe := m.Sys.LastKoe[0]; koe >= 0 {
			koePlay(m, koe, nil)
		}
	case 796:
		m.Store = sysMaxBool(m.Sys.Sound.KoePlaying(m.Sys.Now()))
	// TIMETABLELEN: a TIMETABLE animation's value with segment times read as
	// lengths (the same interpolation as TIMETABLE).
	case 801:
		value, err := sysMaxIndexSeries(m, command, true)
		if err != nil {
			return NextAdvance, true, err
		}
		m.Store = value
	// LOG2 / BITSET / BITCLR / BITCHECK(var, bit)
	case 1014:
		n, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		if n > 0 {
			m.Store = int32(31 - bits.LeadingZeros32(uint32(n)))
		} else {
			m.Store = 0
		}
	case 1015, 1016, 1017:
		target, err := m.IntTargetParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		bit, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, true, err
		}
		bit = clamp(bit, 0, 31)
		value, err := m.GetTarget(target)
		if err != nil {
			return NextAdvance, true, err
		}
		mask := int32(1) << uint(bit)
		switch opcode {
		case 1015:
			err = m.SetTarget(target, value|mask)
		case 1016:
			err = m.SetTarget(target, value&^mask)
		}
		if err != nil {
			return NextAdvance, true, err
		}
		m.Store = sysMaxBool(value&mask != 0)
	// GET_LINENO
	case 1121:
		m.Store = m.Line
	// GET_RETURNWAIT (the second number for it)
	case 342:
		m.Store = sysMaxRememberedValue(m, 341, 0)
	// H/I/J_FLAG_ALLOC(count) / _FREE: RealLiveMax's extra variable banks.
	// The bytecode reader here has no bank codes for them, so no script can
	// address them; only their sizes are remembered.
	case 3600, 3610, 3620:
		count, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		m.Sys.Remembered[opcode] = count
	case 3601, 3611, 3621:
		delete(m.Sys.Remembered, opcode-1)
	// SYSTEMMENUSUB: the system command menu.
	case 1217:
		m.Sys.UI.Request(sysenv.NewSyscomMenuRequest())
	// GET_SELPOINTMOD / SELPOINT_CHECK
	case 1220:
		m.Store = sysMaxBool(m.SelpointAuto)
	case 1232:
		m.Store = sysMaxBool(m.PreviousSelection != nil)
	// NAMEGET_DEFAULT / NAMESET_DEFAULT(index) and local forms: the names
	// #NAME / #LOCALNAME give.
	case 1304, 1305, 1314, 1315:
		local := opcode >= 1314
		index, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		index = max(index, 0)
		table := "NAME"
		if local {
			table = "LOCALNAME"
		}
		key := fmt.Sprintf("%s.%03d", table, index)
		fallback := m.Gameexe.StrOr(key, "")
		if opcode%10 == 4 {
			if err := sysMaxWriteStr(m, command, 1, fallback); err != nil {
				return NextAdvance, true, err
			}
		} else {
			m.Memory.SetName(local, int(index), fallback)
		}
	// GET_NAME_MAXLEN
	case 1320:
		m.Store = m.Gameexe.IntOr("NAME_MAXLEN", 10)
	// GET_SAVE_YEAR..GET_SAVE_MILLISECOND(slot) / GET_SAVE_TITLE(slot, str):
	// the header of a slot saved in this session.
	case 1400, 1401, 1402, 1403, 1404, 1405, 1406, 1407, 1408:
		slot, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		header, ok := sysMaxSlotHeader(m, slot)
		switch {
		case !ok:
			m.Store = 0
		case opcode == 1408:
			if err := sysMaxWriteStr(m, command, 1, header.Title); err != nil {
				return NextAdvance, true, err
			}
			m.Store = 1
		default:
			m.Store = header.Date[opcode-1400]
		}
	// GET_SAVE_MAX: how many numbered slots the save menus offer.
	case 1420:
		m.Store = sysMaxSlotCount(m)
	// GET_SAVE_ORDER(dest, count) (+ _WITH_QUICKDATA): the used slots,
	// newest first; the store is how many were written.
	case 1422, 1426:
		count, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, true, err
		}
		target, err := m.IntTargetParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		last := sysMaxSlotCount(m)
		if opcode == 1426 {
			last++ // the quick slot follows the numbered ones
		}
		type sysMaxDatedSlot struct {
			date [8]int32
			slot int32
		}
		var slots []sysMaxDatedSlot
		for slot := int32(0); slot < last; slot++ {
			if header, ok := sysMaxSlotHeader(m, slot); ok {
				slots = append(slots, sysMaxDatedSlot{date: header.Date, slot: slot})
			}
		}
		sort.SliceStable(slots, func(i, j int) bool {
			return sysMaxDateLess(slots[j].date, slots[i].date)
		})
		if limit := int(max(count, 0)); len(slots) > limit {
			slots = slots[:limit]
		}
		m.Store = int32(len(slots))
		if !target.Store {
			for i, entry := range slots {
				reference := target.Mem
				reference.Index += int32(i)
				if err := m.SetTarget(IntTarget{Mem: reference}, entry.slot); err != nil {
					return NextAdvance, true, err
				}
			}
		}
	// GET_SAVE_NODATA_STR(str)
	case 1423:
		if err := sysMaxWriteStr(m, command, 0, m.Gameexe.StrOr("SAVE_NODATA", "")); err != nil {
			return NextAdvance, true, err
		}
	// GET_SAVE_QUICKDATA_NO: the quick slot.
	case 1424:
		m.Store = sysMaxQuickSlot(m)
	// GET_SAVE_NEW_WITH_QUICKDATA: the slot of the latest save.
	case 1425:
		m.Store = m.LatestSave
	// GET/SET/CLR_SAVE_COMMENT(1..3)(slot[, str]): the comments kept with a
	// save.
	case 1450, 1451, 1452, 1453, 1454, 1455, 1456, 1457, 1458:
		slot, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		which := int((opcode - 1450) / 3)
		extra, ok := sysMaxSlotExtra(m, slot)
		switch (opcode - 1450) % 3 {
		case 0:
			m.Store = sysMaxBool(ok && extra.Comments[which] != "")
			if err := sysMaxWriteStr(m, command, 1, extra.Comments[which]); err != nil {
				return NextAdvance, true, err
			}
		case 1:
			comment, err := m.StrParam(command, 1)
			if err != nil {
				return NextAdvance, true, err
			}
			if ok {
				extra.Comments[which] = comment
				if err := sysMaxSetSlotExtra(m, slot, extra); err != nil {
					return NextAdvance, true, err
				}
			}
		default:
			if ok {
				extra.Comments[which] = ""
				if err := sysMaxSetSlotExtra(m, slot, extra); err != nil {
					return NextAdvance, true, err
				}
			}
		}
	// GET_SAVE_MESSAGE(slot, str) / GET_SAVE_MESSAGE_NOW(str)
	case 1459:
		slot, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		extra, ok := sysMaxSlotExtra(m, slot)
		m.Store = sysMaxBool(ok)
		if err := sysMaxWriteStr(m, command, 1, extra.Message); err != nil {
			return NextAdvance, true, err
		}
	case 1462:
		m.Store = 1
		if err := sysMaxWriteStr(m, command, 0, strings.Join(m.Sys.Text.CurrentPage.Lines, "")); err != nil {
			return NextAdvance, true, err
		}
	// GET_SAVE_VALUE(slot, dest, count) / CLR_SAVE_VALUE(slot, count): the
	// values kept with a save.
	case 1470, 1471:
		slot, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		target, err := m.IntTargetParam(command, 1)
		if err != nil {
			return NextAdvance, true, err
		}
		count, err := m.IntParam(command, 2)
		if err != nil {
			return NextAdvance, true, err
		}
		extra, ok := sysMaxSlotExtra(m, slot)
		m.Store = sysMaxBool(ok && len(extra.Values) > 0)
		if !target.Store {
			for i := int32(0); i < max(count, 0); i++ {
				value := int32(0)
				if int(i) < len(extra.Values) {
					value = extra.Values[i]
				}
				reference := target.Mem
				reference.Index += i
				if err := m.SetTarget(IntTarget{Mem: reference}, value); err != nil {
					return NextAdvance, true, err
				}
			}
		}
	case 1472:
		slot, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		if extra, ok := sysMaxSlotExtra(m, slot); ok {
			extra.Values = nil
			if err := sysMaxSetSlotExtra(m, slot, extra); err != nil {
				return NextAdvance, true, err
			}
		}
	// CG table (1505..1510; 1800..1853 is handled above).
	case 1505, 1506, 1507, 1508, 1509, 1510:
		return sysMaxCgTable(m, command)
	// CURSORAREA_*: keyboard navigation areas of the original's UI.
	case 1600, 1601:
	case 1610:
		if err := writeTargets(m, command, 0, []int32{m.Sys.Input.Mouse[0], m.Sys.Input.Mouse[1]}); err != nil {
			return NextAdvance, true, err
		}
		m.Store = -1
	case 1620:
		m.Store = -1
	// EDITBOX_*_GET: key events of text boxes (host UI, none pending).
	case 1712, 1713, 1714, 1715:
		m.Store = 0
	// SET_SYSTEM_FLAG_UNREADJUMP / _SYSBTNHIDE
	case 2060, 2061:
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		m.Sys.Remembered[opcode] = value
	// GET_SYSTEM_FLAG_WAKUMOD
	case 2376:
		m.Store = m.Sys.Settings.WakuAll
	// CHECK_SYSTEM_FLAG_DISPLAYMOD(mode): every mode is possible.
	case 2700:
		m.Store = 1
	// DATASAVE_SAVEPOINT(_SEPLAY)(slot): save now.
	case 3004, 3005, 3104, 3105:
		slot, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		if err := sysMaxSaveSlot(m, slot); err != nil {
			return NextAdvance, true, err
		}
		m.Store = 1
	// DATALOAD(_SEPLAY)_SELKEEP(_NOWARNING)(slot): load and resume, keeping
	// the last selection.
	case 3010, 3011, 3110, 3111:
		slot, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		jumped, err := sysMaxLoadSlot(m, slot, true)
		if err != nil {
			return NextAdvance, true, err
		}
		if jumped {
			return NextJumped, true, nil
		}
	// QUICKSAVE...: the reserved quick slot.
	case 3024, 3025, 3026, 3027, 3124, 3125, 3126:
		if err := sysMaxQuickSave(m); err != nil {
			return NextAdvance, true, err
		}
		m.Store = 1
	// QUICKLOAD...
	case 3028, 3029, 3128, 3129:
		jumped, err := sysMaxQuickLoad(m, false)
		if err != nil {
			return NextAdvance, true, err
		}
		if jumped {
			return NextJumped, true, nil
		}
	// QUICKLOAD_SELKEEP...
	case 3030, 3031, 3130:
		jumped, err := sysMaxQuickLoad(m, true)
		if err != nil {
			return NextAdvance, true, err
		}
		if jumped {
			return NextJumped, true, nil
		}
	// DELETE_SAVEDATA(slot), COPY_SAVEDATA(from, to) / SWAP_SAVEDATA: the
	// slot files, through the same store the saves use.
	case 3220:
		slot, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		if err := SaveNativeDeleteSlot(m, slot); err != nil {
			return NextAdvance, true, err
		}
	case 3221, 3222:
		from, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		to, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, true, err
		}
		if err := SaveNativeCopySlot(m, from, to, opcode == 3222); err != nil {
			return NextAdvance, true, err
		}
	// MAKE_THUMBNAIL / CLEAR_THUMBNAIL / MAKE_THUMBNAIL_FILE: the save
	// thumbnail is the screen captured at save time; CLEAR turns it off.
	case 3200, 3202:
		m.Sys.SaveThumbnail = ScreenComposeLayers(m.Sys, false)
	case 3201:
		m.Sys.SaveThumbnail = nil
	default:
		return NextAdvance, false, nil
	}
	return NextAdvance, true, nil
}

// sysMaxSystemDefault is GET_SYSTEM_FLAG_DEFAULT_* (2622..2671).
func sysMaxSystemDefault(m *Machine, opcode uint16) int32 {
	d := &m.Sys.Defaults
	switch opcode {
	case 2622:
		return sysMaxBool(d.ShowObject[0])
	case 2623:
		return sysMaxBool(d.ShowObject[1])
	case 2624:
		return sysMaxBool(d.ShowWeather)
	case 2625:
		return sysMaxBool(d.ClassifyText)
	case 2626:
		return d.ScreenMode
	case 2627:
		return d.WakuAll
	case 2629:
		return d.KoeMode
	case 2630, 2631, 2632, 2633:
		return d.Volume[opcode-2630]
	case 2634, 2635, 2636, 2637:
		return sysMaxBool(d.Enabled[opcode-2634])
	case 2650:
		return d.FontQuality
	case 2651:
		return d.FontWeight
	case 2652:
		return d.FontShadow
	case 2661:
		return sysMaxBool(!d.SkipAnimations)
	case 2663:
		return sysMaxBool(d.ConfirmSaveLoad)
	case 2666:
		return d.SoundQuality
	// character voices on, full volume, normal speed, the rest off
	case 2628, 2660, 2664, 2665:
		return 1
	case 2639:
		return 255
	case 2643:
		return 100
	default:
		return 0
	}
}

// sysMaxCgTable is the CG-table family: the functions by file name
// (1505..1510, 1800..1806), list number (1810..1816), flag number
// (1820..1826) and group (1830..1853).
func sysMaxCgTable(m *Machine, command *format.Command) (Next, bool, error) {
	opcode := command.Op.Opcode
	table := m.Sys.CgTable
	if table == nil {
		// No CG table loaded: the queries still answer, they just find
		// nothing (the reference's zero-value CgTable does the same).
		table = &format.CgTable{}
	}
	entries := table.Entries()

	// The entries a function addresses, and where its other arguments
	// start.
	var selected []format.CgEntry
	rest := 0
	switch {
	case opcode == 1505 || opcode == 1506 || (opcode >= 1800 && opcode <= 1806):
		name, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		flag, found := table.Flag(name)
		for _, entry := range entries {
			if found && entry.Flag == flag {
				selected = append(selected, entry)
			}
		}
		rest = 1
	case opcode == 1507 || opcode == 1508:
		selected = entries
	case opcode >= 1810 && opcode <= 1816:
		list, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		for _, entry := range entries {
			if entry.List == list {
				selected = append(selected, entry)
			}
		}
		rest = 1
	case opcode >= 1820 && opcode <= 1826:
		flag, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		for _, entry := range entries {
			if entry.Flag == flag {
				selected = append(selected, entry)
			}
		}
		rest = 1
	case opcode >= 1830 && opcode <= 1853:
		var groups [5]int32
		for i := range groups {
			value, err := m.IntParam(command, i)
			if err != nil {
				return NextAdvance, true, err
			}
			groups[i] = value
		}
		for _, entry := range entries {
			match := true
			for i, want := range groups {
				// A negative group number matches anything below it.
				if want >= 0 && want != entry.Group[i] {
					match = false
					break
				}
			}
			if match {
				selected = append(selected, entry)
			}
		}
		rest = 5
	// GET_CGTABLE(count, names, flags)
	case opcode == 1509:
		count, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		names, err := m.StrTargetParam(command, 1)
		if err != nil {
			return NextAdvance, true, err
		}
		flags, err := m.IntTargetParam(command, 2)
		if err != nil {
			return NextAdvance, true, err
		}
		written := 0
		for i, entry := range entries {
			if i >= int(max(count, 0)) {
				break
			}
			if err := m.WriteString(StrTarget{Bank: names.Bank, Index: names.Index + int32(i)}, entry.Name); err != nil {
				return NextAdvance, true, err
			}
			if !flags.Store {
				target := IntTarget{Mem: IntRef{
					Bank:  flags.Mem.Bank,
					Width: flags.Mem.Width,
					Index: flags.Mem.Index + int32(i),
				}}
				if err := m.SetTarget(target, sysMaxFlagValue(m, entry.Flag)); err != nil {
					return NextAdvance, true, err
				}
			}
			written++
		}
		m.Store = int32(written)
		return NextAdvance, true, nil
	// GET_CGTABLE_FILENAME(flag, name)
	default:
		flag, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, true, err
		}
		name := ""
		found := false
		for _, entry := range entries {
			if entry.Flag == flag {
				name, found = entry.Name, true
				break
			}
		}
		m.Store = sysMaxBool(found)
		if err := sysMaxWriteStr(m, command, 1, name); err != nil {
			return NextAdvance, true, err
		}
		return NextAdvance, true, nil
	}

	first := -1
	if len(selected) > 0 {
		first = 0
	}
	m.Store = sysMaxBool(first >= 0)
	switch opcode {
	// set / clear flags
	case 1505, 1507, 1800, 1810, 1820, 1830, 1852:
		for _, entry := range selected {
			if err := sysMaxSetFlag(m, entry.Flag, 1); err != nil {
				return NextAdvance, true, err
			}
		}
	case 1506, 1508, 1801, 1811, 1821, 1831, 1853:
		for _, entry := range selected {
			if err := sysMaxSetFlag(m, entry.Flag, 0); err != nil {
				return NextAdvance, true, err
			}
		}
	// group counts: entries / entries seen
	case 1850:
		m.Store = int32(len(selected))
	case 1851:
		seen := 0
		for _, entry := range selected {
			if sysMaxFlagValue(m, entry.Flag) != 0 {
				seen++
			}
		}
		m.Store = int32(seen)
	default:
		if first < 0 {
			return NextAdvance, true, nil
		}
		entry := selected[0]
		switch opcode % 10 {
		// flag value / flag number
		case 2:
			if err := writeTargets(m, command, rest, []int32{sysMaxFlagValue(m, entry.Flag)}); err != nil {
				return NextAdvance, true, err
			}
		case 4:
			if err := writeTargets(m, command, rest, []int32{entry.Flag}); err != nil {
				return NextAdvance, true, err
			}
		// name
		case 3:
			if err := sysMaxWriteStr(m, command, rest, entry.Name); err != nil {
				return NextAdvance, true, err
			}
		// one code / all codes
		case 5:
			index, err := m.IntParam(command, rest)
			if err != nil {
				return NextAdvance, true, err
			}
			index = clamp(index, 0, 4)
			if err := writeTargets(m, command, rest+1, []int32{entry.Code[index]}); err != nil {
				return NextAdvance, true, err
			}
		default:
			if err := writeTargets(m, command, rest, entry.Code[:]); err != nil {
				return NextAdvance, true, err
			}
		}
	}
	return NextAdvance, true, nil
}
