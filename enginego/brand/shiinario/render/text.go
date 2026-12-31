package render

// DrawText appends a semantic text record. No glyph is rasterised: the
// Flutter host draws every record after compositing the pixels. Records
// outside the surface or the clip are dropped; a missing scale means 1.
func (s *Surface) DrawText(record TextRecord) {
	if record.Text == "" {
		return
	}
	if record.X >= s.Width || record.Y >= s.Height {
		return
	}
	if record.Clip != nil {
		c := (*record.Clip).Clip(s.Width, s.Height)
		if !c.Contains(record.X, record.Y) {
			return
		}
		record.Clip = &c
	}
	if record.Scale <= 0 {
		record.Scale = 1
	}
	s.Text = append(s.Text, record)
}

// TextRecords returns the semantic records without clearing them. The slice
// is owned by the surface.
func (s *Surface) TextRecords() []TextRecord { return s.Text }

// CloneText returns a copy of the records suitable for handing to the Flutter
// side while the surface keeps being reused.
func (s *Surface) CloneText() []TextRecord {
	if len(s.Text) == 0 {
		return nil
	}
	out := make([]TextRecord, len(s.Text))
	copy(out, s.Text)
	return out
}
