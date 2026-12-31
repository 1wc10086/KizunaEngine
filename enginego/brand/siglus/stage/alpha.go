// SPDX-License-Identifier: MPL-2.0

package stage

// applyAlphaRenderState resolves OBJECT.ALPHA_TEST / OBJECT.ALPHA_BLEND into
// the effective render state of one sprite, mirroring Rust
// configure_sprite_3d + render_plan:
//
//   - alpha_test discards fragments whose final alpha is below 1/255
//     (sprite.wgsl fs_common_2d);
//   - alpha_blend=false only disables blending when the sprite is otherwise
//     fully opaque. The planner keeps alpha composition when
//     requires_alpha_composition is true (alpha/tr < 255, or a mask /
//     tonecurve / wipe source is present), so a transparent sprite still
//     blends.
//
// When blending is really off the Rust pipeline uses BlendState::NONE: the
// fragment RGB overwrites the target and the object BLEND mode is ignored.
// Both the DrawList and the bitmap fallback compose onto an opaque canvas,
// so this is baked as "alpha := 255" (alpha_test keeps 0 for discarded
// texels) on a derived picture; colors and draw order are unchanged. opts
// receives the matching bakeAlphaMode. The Kizuna port has no per-sprite
// wipe_fx_mode, so that term of requires_alpha_composition does not apply.
func (r *Runtime) applyAlphaRenderState(o *object, spriteAlpha int32, tone, effMask int32, opts *bakeOpts) (alphaTest, opaque bool) {
	alphaTest = o.alphaTest != 0
	if o.alphaBlend != 0 {
		return alphaTest, false
	}
	hasMask := false
	if effMask >= 0 {
		if b, bound := r.maskBindings[effMask]; bound && b.pic != nil && len(b.pic.Pixels) > 0 {
			hasMask = true
		}
	}
	hasTone := tone >= 0 && r.toneCurve != nil && r.toneCurve.Row(tone) != nil
	if spriteAlpha < 255 || hasMask || hasTone {
		return alphaTest, false
	}
	opts.alphaMode = bakeAlphaOpaque
	if alphaTest {
		opts.alphaMode = bakeAlphaTest
	}
	return alphaTest, true
}

// effectChannel applies the sprite color-effect chain of one channel
// (sprite.wgsl fs_common_2d order: reverse → mono/bright/dark →
// color_rate/color_add). Shared by the blended and the opaque-write paths
// of blendAt so both stay byte-identical. luminance is the original RGB
// luminance and is only read when effects is true.
func (s *sprite) effectChannel(src []byte, c int, luminance int32, effects bool) int32 {
	channel := int32(src[c])
	if !effects {
		return channel
	}
	channel = mixByte(channel, 255-channel, s.reverse)
	channel = mixByte(channel, luminance, s.mono) + s.bright - s.dark
	return clampByte(mixByte(channel, clampByte(s.color[2-c]), s.colorRate) + clampByte(s.colorAdd[2-c]))
}

// writeOpaque performs the no-blend (BlendState::NONE) write: the shader RGB
// replaces the destination. The destination alpha is left untouched because
// Kizuna's canvas and group targets are opaque by contract.
func (s *sprite) writeOpaque(dst, src []byte, effects bool) {
	var luminance int32
	if effects {
		luminance = (int32(src[2])*2989 + int32(src[1])*5886 + int32(src[0])*1145) / 10000
	}
	for c := 0; c < 3; c++ {
		dst[c] = byte(s.effectChannel(src, c, luminance, effects))
	}
}
