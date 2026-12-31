package session

import (
	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
	"kizuna/enginego/brand/yuris/glyph"
	"kizuna/enginego/brand/yuris/rt"
	"kizuna/enginego/core"
)

func (s *Session) installTextPainter(root string, display format.DisplayConfig, font *rt.PatchFont, family string) error {
	painter, err := rt.NewGameTextPainter(root)
	if err != nil {
		if font == nil {
			core.Logf("yuris: font catalog unavailable: %v", err)
			return nil
		}
		return err
	}
	painter.SetDisplayConfig(display)
	if family != "" && !painter.SetDefaultFontFamily(family) {
		core.Logf("yuris: default font family %q not installed; keeping engine fallback", family)
	}
	if font != nil {
		// This is a remapped font, not a missing-family fallback. Explicit
		// script FONT selections must also draw using the supplied carrier face.
		raw, d := font.Load()
		if d.Code != "" {
			return d
		}
		source, err := glyph.NewSource([][]byte{raw})
		if err == nil {
			err = painter.SetForcedFont(source)
		}
		if err != nil {
			return diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryPlatform),
				"无法使用补丁字体: %v", err)
		}
	}
	s.gfx.SetLayerTextPainter(painter)
	return nil
}
