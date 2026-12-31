package session

// blitPALNormal handles the engine's dominant path: whole-pixel unrotated
// sprites with 1:1 sampling, white modulation, and source-over blending.
func blitPALNormal(dst []byte, width, height int, rgba []byte, textureWidth int,
	x, y, left, top, srcW, srcH, opacity int, solid uint32) {
	x0, x1 := max(0, x), min(width, x+srcW)
	y0, y1 := max(0, y), min(height, y+srcH)
	if x0 >= x1 || y0 >= y1 || opacity == 0 {
		return
	}
	if rgba == nil {
		coverage := int(solid>>24)*opacity
		if coverage == 0 {
			return
		}
		r, g, b := byte(solid>>16), byte(solid>>8), byte(solid)
		for dy := y0; dy < y1; dy++ {
			row := dst[(dy*width+x0)*4:(dy*width+x1)*4]
			for i := 0; i < len(row); i += 4 {
				row[i], row[i+1], row[i+2] = palOver(row[i], r, coverage), palOver(row[i+1], g, coverage), palOver(row[i+2], b, coverage)
			}
		}
		return
	}
	length := (x1-x0)*4
	srcX := left+x0-x
	for dy := y0; dy < y1; dy++ {
		offset := ((top+dy-y)*textureWidth+srcX)*4
		src := rgba[offset:offset+length]
		row := dst[(dy*width+x0)*4:(dy*width+x1)*4]
		for i := 0; i < length; i += 4 {
			switch a := int(src[i+3])*opacity; a {
			case 0:
			case 65025:
				// The presentation buffer keeps an opaque alpha channel.
				copy(row[i:i+4], src[i:i+4])
			default:
				row[i], row[i+1], row[i+2] = palOver(row[i], src[i], a), palOver(row[i+1], src[i+1], a), palOver(row[i+2], src[i+2], a)
			}
		}
	}
}

func palOver(dst, src byte, coverage int) byte {
	// 65025 = 255*255. Its odd denominator has no exact half-way result,
	// so this round-to-nearest agrees with the generic floating-point path.
	return byte((int(src)*coverage + int(dst)*(65025-coverage) + 32512) / 65025)
}

// A crossfade's temporary buffers begin transparent. Store the weighted
// RGB contribution and its separately quantized alpha directly in each
// pixel, matching the generic linear-alpha target without per-pixel geometry.
func blitPALFadeLayer(dst []byte, width, height int, rgba []byte, textureWidth int,
	x, y, left, top, srcW, srcH, opacity int) {
	x0, x1 := max(0, x), min(width, x+srcW)
	y0, y1 := max(0, y), min(height, y+srcH)
	if x0 >= x1 || y0 >= y1 || opacity == 0 {
		return
	}
	length := (x1-x0)*4
	srcX := left+x0-x
	for dy := y0; dy < y1; dy++ {
		offset := ((top+dy-y)*textureWidth+srcX)*4
		src := rgba[offset:offset+length]
		row := dst[(dy*width+x0)*4:(dy*width+x1)*4]
		for i := 0; i < length; i += 4 {
			coverage := int(src[i+3])*opacity
			switch coverage {
			case 0:
			case 65025:
				copy(row[i:i+4], src[i:i+4])
			default:
				row[i] = palOver(0, src[i], coverage)
				row[i+1] = palOver(0, src[i+1], coverage)
				row[i+2] = palOver(0, src[i+2], coverage)
				row[i+3] = byte((coverage+127)/255)
			}
		}
	}
}
