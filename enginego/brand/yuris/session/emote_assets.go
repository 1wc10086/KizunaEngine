package session

import (
	"bytes"
	"strings"

	"kizuna/enginego/brand/yuris/rt"
	"kizuna/enginego/brand/yuris/vfs"
)

// readEmoteAsset follows the same archive and extension order as CG. Probe
// sizes first so trying an animated asset doesn't reread an ordinary bitmap
// or skip an earlier matching .png/.bmp. Passing an explicit .psb is allowed
// even when the game's image extension table doesn't include it.
func (s *Session) readEmoteAsset(path []byte) ([]byte, bool) {
	if s.assets == nil {
		return nil, false
	}
	key := string(path)
	if strings.EqualFold(key[max(0, len(key)-4):], ".psb") {
		data, d := s.assets.Read(key)
		return data, d.Code == ""
	}
	if suffix := key[strings.LastIndexAny(key, `/\`)+1:]; strings.Contains(suffix, ".") {
		return nil, false
	}
	order := rt.AppendWebpFallback(rt.ProbeOrderForVersion(s.vm.Tables().Boot.Config.ImageExtOrder,
		s.vm.Tables().Boot.Yscm.Version), false)
	if !containsModelExtension(order) {
		return nil, false
	}
	if exact, d := vfs.NewLookupKey(path, s.vm.NameCodec()); d.Code == "" && s.src.Exists(exact) {
		head, d := s.src.OpenPrefix(exact, 4)
		if d.Code == "" && (bytes.Equal(head, []byte("PSB\x00")) || bytes.HasPrefix(head, []byte("mdf"))) {
			data, d := s.assets.Read(key)
			return data, d.Code == ""
		}
		return nil, false
	}
	for _, f := range order {
		ext, ok := f.Extension()
		if !ok {
			continue
		}
		candidate := key + ext
		lookup, d := vfs.NewLookupKey([]byte(candidate), s.vm.NameCodec())
		if d.Code != "" || !s.src.Exists(lookup) {
			continue
		}
		if f == rt.ImageFormatPsb {
			data, d := s.assets.Read(candidate)
			return data, d.Code == ""
		}
		return nil, false
	}
	return nil, false
}

func containsModelExtension(order []rt.ImageFormat) bool {
	for _, f := range order {
		if f == rt.ImageFormatPsb {
			return true
		}
	}
	return false
}
