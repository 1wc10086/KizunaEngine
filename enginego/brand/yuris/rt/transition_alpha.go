package rt

// pscLayerAlpha8 quantizes A/256, not the fixed pipeline's min(A,255)/255.
// Both the soft renderer and the draw-list shader use this value before
// multiplying by coverage and source alpha (DIV-GFX-065).
func pscLayerAlpha8(a int32) int32 {
	return (min(max(a, 0), 256)*255 + 128) / 256
}
