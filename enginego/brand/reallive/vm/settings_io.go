package vm

import (
	"sort"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/sysenv"
)

// SettingsIOWrite serializes the player settings and the #SYSCOM states into
// the global save. It is the Go port of settings_io::write (siglus_rs-main).
//
// The field order is part of the save format: it must stay identical to the
// reference so saves written by one engine load in the other.
func SettingsIOWrite(w *format.Writer, sys *Sys) {
	s := &sys.Settings
	w.I32(s.MessageSpeed)
	w.Bool(s.MessageNoWait)
	w.I32(s.KoeMode)
	w.Bool(s.BgmKoeFade)
	w.I32(s.BgmKoeFadeVol)
	w.I32s(s.Volume[:])
	for _, enabled := range s.Enabled {
		w.Bool(enabled)
	}
	w.Bool(s.AutoMode)
	w.I32(s.AutoCharTime)
	w.I32(s.AutoBaseTime)
	w.I32(s.FontQuality)
	w.I32(s.FontWeight)
	w.I32(s.FontShadow)
	a := s.WindowAttr
	w.I32s([]int32{a.R, a.G, a.B, a.Alpha, a.Filter})
	w.Bool(s.ShowObject[0])
	w.Bool(s.ShowObject[1])
	w.Bool(s.ShowWeather)
	w.Bool(s.ClassifyText)
	w.I32s(s.Generic[:])
	w.I32(s.ScreenMode)
	w.Bool(s.CursorMono)
	w.Bool(s.SkipAnimations)
	w.Bool(s.LowPriority)
	w.Bool(s.ConfirmSaveLoad)
	w.Bool(s.ReduceDistortion)
	w.I32(s.SoundQuality)
	w.Len(len(s.UseKoe))
	// The reference stores use_koe in a BTreeMap, so entries are ordered by
	// character id. Go map iteration is randomized: sort the keys to keep the
	// saved file deterministic and byte-identical to the reference.
	characters := make([]int32, 0, len(s.UseKoe))
	for character := range s.UseKoe {
		characters = append(characters, character)
	}
	sort.Slice(characters, func(i, j int) bool { return characters[i] < characters[j] })
	for _, character := range characters {
		w.I32(character)
		w.Bool(s.UseKoe[character])
	}
	w.I32(s.WakuAll)
	w.I32s(sys.Syscom.States[:])
}

// SettingsIORead restores the player settings and #SYSCOM states from the
// global save. It is the Go port of settings_io::read (siglus_rs-main).
//
// Values not present in older saves keep their current (default) values:
// format.Fill only overwrites the slots it has data for, and a malformed
// window attribute is ignored. That is what makes old saves stay loadable.
func SettingsIORead(r *format.Reader, sys *Sys) error {
	s := sys.Settings
	var err error
	if s.MessageSpeed, err = r.I32(); err != nil {
		return err
	}
	if s.MessageNoWait, err = r.Bool(); err != nil {
		return err
	}
	if s.KoeMode, err = r.I32(); err != nil {
		return err
	}
	if s.BgmKoeFade, err = r.Bool(); err != nil {
		return err
	}
	if s.BgmKoeFadeVol, err = r.I32(); err != nil {
		return err
	}
	var values []int32
	if values, err = r.I32s(); err != nil {
		return err
	}
	format.Fill(s.Volume[:], values)
	for i := range s.Enabled {
		if s.Enabled[i], err = r.Bool(); err != nil {
			return err
		}
	}
	if s.AutoMode, err = r.Bool(); err != nil {
		return err
	}
	if s.AutoCharTime, err = r.I32(); err != nil {
		return err
	}
	if s.AutoBaseTime, err = r.I32(); err != nil {
		return err
	}
	if s.FontQuality, err = r.I32(); err != nil {
		return err
	}
	if s.FontWeight, err = r.I32(); err != nil {
		return err
	}
	if s.FontShadow, err = r.I32(); err != nil {
		return err
	}
	if values, err = r.I32s(); err != nil {
		return err
	}
	// from_slice supplies the default filter (alpha blend) for 4-value saves;
	// anything malformed leaves the current attribute untouched.
	if attr, ok := sysenv.WindowAttrFromSlice(values); ok {
		s.WindowAttr = attr
	}
	if s.ShowObject[0], err = r.Bool(); err != nil {
		return err
	}
	if s.ShowObject[1], err = r.Bool(); err != nil {
		return err
	}
	if s.ShowWeather, err = r.Bool(); err != nil {
		return err
	}
	if s.ClassifyText, err = r.Bool(); err != nil {
		return err
	}
	if values, err = r.I32s(); err != nil {
		return err
	}
	format.Fill(s.Generic[:], values)
	if s.ScreenMode, err = r.I32(); err != nil {
		return err
	}
	if s.CursorMono, err = r.Bool(); err != nil {
		return err
	}
	if s.SkipAnimations, err = r.Bool(); err != nil {
		return err
	}
	if s.LowPriority, err = r.Bool(); err != nil {
		return err
	}
	if s.ConfirmSaveLoad, err = r.Bool(); err != nil {
		return err
	}
	if s.ReduceDistortion, err = r.Bool(); err != nil {
		return err
	}
	if s.SoundQuality, err = r.I32(); err != nil {
		return err
	}
	count, err := r.Len()
	if err != nil {
		return err
	}
	// Stage the map as well as the value fields. A truncated file must leave
	// the current settings available while the caller tries an older save.
	s.UseKoe = make(map[int32]bool, count)
	for i := 0; i < count; i++ {
		character, err := r.I32()
		if err != nil {
			return err
		}
		flag, err := r.Bool()
		if err != nil {
			return err
		}
		s.UseKoe[character] = flag
	}
	if s.WakuAll, err = r.I32(); err != nil {
		return err
	}
	states, err := r.I32s()
	if err != nil {
		return err
	}
	sys.Settings = s
	format.Fill(sys.Syscom.States[:], states)
	// The mixer caches channel volumes; tell it to re-read them now that the
	// settings were replaced.
	sys.VolumesChanged = true
	return nil
}
