#version 460 core
#include <flutter/runtime_effect.glsl>

uniform vec2 uSize;
uniform vec2 uOrigin;
uniform float uFade;
uniform float uTA;
uniform float uAlpha;
uniform float uMaskTransform;
uniform vec2 uSrcSize;
uniform vec2 uMaskSize;
// Fx families (uFxMode == 0 keeps the legacy mask-reveal path below untouched).
// uSrc is the new scene ("current"), uMask sampler slot carries the old scene
// ("next") for fx modes. Uniform declaration order must match the painter's
// setFloat indices: fxMode, fxParams0..3 (options 0..15), screen size.
uniform float uFxMode;
uniform vec4 uFxParams0;
uniform vec4 uFxParams1;
uniform vec4 uFxParams2;
uniform vec4 uFxParams3;
uniform vec2 uScreenSize;
uniform sampler2D uSrc;
uniform sampler2D uMask;

out vec4 fragColor;

float byteValue(float value) {
  return floor(value * 255.0 + 0.5);
}

float opt(int i) {
  if (i == 0) return uFxParams0.x;
  if (i == 1) return uFxParams0.y;
  if (i == 2) return uFxParams0.z;
  if (i == 3) return uFxParams0.w;
  if (i == 4) return uFxParams1.x;
  if (i == 5) return uFxParams1.y;
  if (i == 6) return uFxParams1.z;
  if (i == 7) return uFxParams1.w;
  if (i == 8) return uFxParams2.x;
  if (i == 9) return uFxParams2.y;
  if (i == 10) return uFxParams2.z;
  if (i == 11) return uFxParams2.w;
  if (i == 12) return uFxParams3.x;
  if (i == 13) return uFxParams3.y;
  if (i == 14) return uFxParams3.z;
  return uFxParams3.w;
}

// Nearest texel at a uv, using the same pixel-centre rule as the legacy path.
// Macros instead of sampler-taking helpers: the SkSL backend (Impeller's
// Skia test target) rejects functions with shader/sampler parameters, while
// macro expansion keeps the concrete sampler at each call site.
#define SAMPLE_POINT(tex, uv, texSize) texture(tex, (clamp(floor(clamp((uv), vec2(0.0), vec2(1.0)) * (texSize)), vec2(0.0), (texSize) - vec2(1.0)) + vec2(0.5)) / (texSize))
#define SAMPLE_ZERO(tex, uv, texSize) (((uv).x < 0.0 || (uv).y < 0.0 || (uv).x > 1.0 || (uv).y > 1.0) ? vec4(0.0) : SAMPLE_POINT(tex, uv, texSize))

// Flutter samplers return premultiplied colour; the Rust reference composites
// in straight alpha, so unpremultiply on the way in (opaque scenes unaffected).
vec4 straight(vec4 c) {
  if (c.a <= 0.0001) {
    return vec4(0.0);
  }
  return vec4(c.rgb / c.a, c.a);
}

vec4 alphaOver(vec4 dst, vec4 src) {
  float outA = src.a + dst.a * (1.0 - src.a);
  if (outA <= 0.000001) {
    return vec4(0.0);
  }
  vec3 rgb = (src.rgb * src.a + dst.rgb * dst.a * (1.0 - src.a)) / outA;
  return vec4(rgb, outA);
}

float fxMaskFade(float mode) {
  int m = int(mode + 0.5);
  if (m == 0) return 0.0;
  if (m == 1) return 0.5;
  if (m == 2) return 0.75;
  if (m == 3) return 0.875;
  if (m == 4) return 0.9375;
  if (m == 5) return 0.96875;
  if (m == 6) return 0.984375;
  if (m == 7) return 0.9921875;
  return 1.0;
}

float triangularParameter(float kindF, bool reverse, float p) {
  int kind = int(kindF + 0.5);
  float value;
  if (kind == 0) {
    value = 1.0 - p;
  } else if (kind == 10) {
    value = p;
  } else {
    float threshold = clamp(float(kind) / 10.0, 0.000001, 0.999999);
    value = p < threshold ? p / threshold : (1.0 - p) / (1.0 - threshold);
  }
  value = clamp(value, 0.0, 1.0);
  return reverse ? 1.0 - value : value;
}


vec4 moveRect(int direction, int mode, float p, bool incoming) {
  if (mode == 0) {
    return vec4(0.0, 0.0, 1.0, 1.0);
  }
  if (mode == 1) {
    vec2 start = vec2(0.0);
    vec2 end = vec2(0.0);
    if (incoming) {
      if (direction == 0) start.y = -1.0;
      else if (direction == 1) start.y = 1.0;
      else if (direction == 2) start.x = -1.0;
      else start.x = 1.0;
    } else {
      if (direction == 0) end.y = 1.0;
      else if (direction == 1) end.y = -1.0;
      else if (direction == 2) end.x = 1.0;
      else end.x = -1.0;
    }
    return vec4(mix(start, end, p), 1.0, 1.0);
  }
  float scale = max(incoming ? p : 1.0 - p, 0.000001);
  vec4 rect = vec4(0.0, 0.0, 1.0, 1.0);
  if (direction <= 1) {
    rect.w = scale;
    if (direction == 1) rect.y = 1.0 - scale;
  } else {
    rect.z = scale;
    if (direction == 3) rect.x = 1.0 - scale;
  }
  return rect;
}

vec4 scaleRect(int mode, float scaleValue) {
  float s = max(scaleValue, 0.000001);
  vec2 anchor = vec2(0.5);
  vec2 scale = vec2(s);
  if (mode == 1) anchor = vec2(0.0, 0.0);
  else if (mode == 2) anchor = vec2(1.0, 0.0);
  else if (mode == 3) anchor = vec2(0.0, 1.0);
  else if (mode == 4) anchor = vec2(1.0, 1.0);
  else if (mode == 5) scale.x = 1.0;
  else if (mode == 6) scale.y = 1.0;
  else if (mode == 7) { anchor = vec2(0.0, 0.0); scale.x = 1.0; }
  else if (mode == 8) { anchor = vec2(0.0, 1.0); scale.x = 1.0; }
  else if (mode == 9) { anchor = vec2(0.0, 0.0); scale.y = 1.0; }
  else if (mode == 10) { anchor = vec2(1.0, 0.0); scale.y = 1.0; }
  else if (mode == 11) {
    anchor = vec2(opt(2) / max(uScreenSize.x, 1.0),
                  opt(3) / max(uScreenSize.y, 1.0));
  }
  return vec4(anchor * (vec2(1.0) - scale), scale);
}

vec4 scaleUv(int mode, float rateIn) {
  float rate = rateIn;
  float vrate = rateIn;
  if (mode == 0) return vec4(0.5 - 0.5 * rate, 0.5 - 0.5 * vrate, rate, vrate);
  if (mode == 1) return vec4(0.0, 0.0, rate, vrate);
  if (mode == 2) return vec4(1.0 - rate, 0.0, rate, vrate);
  if (mode == 3) return vec4(0.0, 1.0 - vrate, rate, vrate);
  if (mode == 4) return vec4(1.0 - rate, 1.0 - vrate, rate, vrate);
  if (mode == 5) {
    vrate = mix(0.49, 1.0, clamp(vrate, 0.0, 1.0));
    return vec4(0.0, 1.0 - vrate, 1.0, 2.0 * vrate - 1.0);
  }
  if (mode == 6) {
    rate = mix(0.49, 1.0, clamp(rate, 0.0, 1.0));
    return vec4(1.0 - rate, 0.0, 2.0 * rate - 1.0, 1.0);
  }
  if (mode == 7) return vec4(0.0, 0.0, 1.0, vrate);
  if (mode == 8) return vec4(0.0, 1.0 - vrate, 1.0, vrate);
  if (mode == 9) return vec4(0.0, 0.0, rate, 1.0);
  if (mode == 10) return vec4(1.0 - rate, 0.0, rate, 1.0);
  if (mode == 11) {
    float x = opt(2) / max(uScreenSize.x, 1.0);
    float y = opt(3) / max(uScreenSize.y, 1.0);
    return vec4(x - x * rate, y - y * vrate, rate, vrate);
  }
  return vec4(0.0, 0.0, 1.0, 1.0);
}

vec4 applyAlpha(vec4 c, float a) {
  return vec4(c.rgb, c.a * a);
}

vec2 mosaicUv(vec2 uv, vec2 texSize, float size) {
  vec2 cell = max(vec2(1.0), vec2(size));
  vec2 px = floor(uv * texSize / cell) * cell + 0.5 * cell;
  return px / texSize;
}

#define RECT_SAMPLE(tex, texSize, uv, rect, alpha) applyAlpha(straight(SAMPLE_ZERO(tex, ((uv) - (rect).xy) / max((rect).zw, vec2(0.000001)), texSize)), (alpha))
#define BOX_SAMPLE(tex, texSize, uv, box, alpha) applyAlpha(straight(SAMPLE_POINT(tex, (box).xy + (uv) * (box).zw, texSize)), (alpha))
#define MOSAIC_SAMPLE(tex, texSize, uv, size) straight(SAMPLE_POINT(tex, mosaicUv(uv, texSize, size), texSize))
#define EXPLOSION_SAMPLE(tex, texSize, uv, center, power, outVar) { vec4 sumExp = vec4(0.0); vec2 deltaExp = ((center) - (uv)) * (power) / 16.0; for (int iExp = 0; iExp < 16; iExp++) { sumExp += straight(SAMPLE_POINT(tex, (uv) + deltaExp * float(iExp), texSize)); } outVar = sumExp / 16.0; }

vec2 rasterOffset(vec2 uv, bool vertical, float fraction, float wave, float power, float p) {
  float axis = vertical ? uv.y : uv.x;
  float phase = axis * max(fraction, 1.0) * 6.28318530718 + p * wave * 6.28318530718;
  float amp = sin(phase) * power;
  return vertical ? vec2(0.0, amp) : vec2(amp, 0.0);
}

vec4 shimiSource(vec4 colorIn, float fade, float p, bool reverse) {
  vec4 color = colorIn;
  float brightness = dot(vec3(0.299, 0.587, 0.114), color.rgb);
  bool hide = reverse ? brightness < 1.0 - p : brightness > p;
  if (hide) {
    color.a = color.a * max(fade * p, 0.0);
  }
  return color;
}

float pageRangeAngle(float start, float end, float rangeType, float p) {
  float midVal = (start + end) * 0.5;
  int t = int(rangeType + 0.5);
  if (t == 1) return midVal + (end - midVal) * p;
  if (t == 2) return start + (midVal - start) * p;
  return start + (end - start) * p;
}

// One rotating page quad (Rust build_page_*_draw): inverse-project the pixel
// onto the plane rotated by theta around the vertical centre axis, report the
// view depth so overlapping quads pick the front-most. Back-facing (cos<=0)
// mirrors the Rust pipeline's back-face culling.
vec2 pageQuadUv(float theta, float xMin, float xMax,
                vec2 uv, float tanHalf, out float viewZ, out bool valid) {
  valid = false;
  viewZ = 1e9;
  float cs = cos(theta);
  if (cs <= 0.0001) {
    return vec2(0.0);
  }
  float w = max(uScreenSize.x, 1.0);
  float h = max(uScreenSize.y, 1.0);
  float sn = sin(theta);
  float focal = h * 0.5 / tanHalf;
  float xScale = (1.0 / tanHalf) / (w / h);
  float nx = uv.x * 2.0 - 1.0;
  float planeX = nx * focal / (cs * xScale + nx * sn);
  if (planeX < xMin || planeX > xMax) {
    return vec2(0.0);
  }
  float vz = focal - planeX * sn;
  if (vz <= 0.0001) {
    return vec2(0.0);
  }
  float planeY = (1.0 - uv.y * 2.0) * vz * tanHalf;
  float pu = planeX / w + 0.5;
  float pv = 0.5 - planeY / h;
  if (pu < 0.0 || pu > 1.0 || pv < 0.0 || pv > 1.0) {
    return vec2(0.0);
  }
  valid = true;
  viewZ = vz;
  return vec2(pu, pv);
}

vec4 pageWipe(int kind, float p, vec2 uv) {
  const float PI = 3.14159265359;
  bool reverse = opt(0) > 0.5;
  float fovDeg = opt(1) > 0.0 ? clamp(opt(1) / 10.0, 1.0, 179.0) : 45.0;
  float tanHalf = tan(radians(fovDeg) * 0.5);
  float rangeType = opt(2);
  float w = max(uScreenSize.x, 1.0);
  vec4 best = vec4(0.0);
  float bestZ = 1e9;
  bool any = false;
  float z;
  bool ok;
  vec2 puv;
  if (kind == 300) {
    float front = pageRangeAngle(reverse ? PI : PI, reverse ? 0.0 : PI * 2.0, rangeType, p);
    float back = pageRangeAngle(0.0, reverse ? -PI : PI, rangeType, p);
    // Front page = new scene (current/uSrc), back page = old scene (next/uMask).
    puv = pageQuadUv(front, -w * 0.5, w * 0.5, uv, tanHalf, z, ok);
    if (ok && z < bestZ) { best = straight(SAMPLE_POINT(uSrc, puv, uSrcSize)); bestZ = z; any = true; }
    puv = pageQuadUv(back, -w * 0.5, w * 0.5, uv, tanHalf, z, ok);
    if (ok && z < bestZ) { best = straight(SAMPLE_POINT(uMask, puv, uMaskSize)); bestZ = z; any = true; }
  } else {
    // 301: left/right half pages, angle table from build_page_301_draws_for_stage.
    float aFL = pageRangeAngle(reverse ? 0.0 : PI, reverse ? 0.0 : PI * 2.0, rangeType, p);
    float aBL = pageRangeAngle(reverse ? PI * 2.0 : 0.0, reverse ? PI : 0.0, rangeType, p);
    float aFR = pageRangeAngle(reverse ? PI : 0.0, reverse ? 0.0 : 0.0, rangeType, p);
    float aBR = pageRangeAngle(0.0, reverse ? 0.0 : PI, rangeType, p);
    puv = pageQuadUv(aFL, -w * 0.5, 0.0, uv, tanHalf, z, ok);
    if (ok && z < bestZ) { best = straight(SAMPLE_POINT(uSrc, puv, uSrcSize)); bestZ = z; any = true; }
    puv = pageQuadUv(aFR, 0.0, w * 0.5, uv, tanHalf, z, ok);
    if (ok && z < bestZ) { best = straight(SAMPLE_POINT(uSrc, puv, uSrcSize)); bestZ = z; any = true; }
    puv = pageQuadUv(aBL, -w * 0.5, 0.0, uv, tanHalf, z, ok);
    if (ok && z < bestZ) { best = straight(SAMPLE_POINT(uMask, puv, uMaskSize)); bestZ = z; any = true; }
    puv = pageQuadUv(aBR, 0.0, w * 0.5, uv, tanHalf, z, ok);
    if (ok && z < bestZ) { best = straight(SAMPLE_POINT(uMask, puv, uMaskSize)); bestZ = z; any = true; }
  }
  if (!any) {
    return mix(straight(SAMPLE_POINT(uMask, uv, uMaskSize)),
               straight(SAMPLE_POINT(uSrc, uv, uSrcSize)), p);
  }
  return best;
}

vec4 fxColor(int kind, float p, vec2 uv, vec4 cur, vec4 nxt) {
  // Rust endpoint rule: mask/raster/shimi families run old -> new, the other
  // families report current at p=0 and next at p=1 (before their formula).
  bool oldToNew = (kind >= 5 && kind < 200) || kind == 900 || kind == 901 ||
      kind == 220 || kind == 221;
  if (oldToNew) {
    if (p <= 0.0) return nxt;
    if (p >= 1.0) return cur;
  } else {
    if (p <= 0.0) return cur;
    if (p >= 1.0) return nxt;
  }

  if (kind == 50) {
    vec4 processed = shimiSource(cur, fxMaskFade(opt(0)), p, opt(1) > 0.5);
    return alphaOver(nxt, processed);
  }
  if (kind == 200) {
    int direction = int(mod(opt(0), 4.0));
    int cmode = int(opt(1) + 0.5);
    int nmode = int(opt(2) + 0.5);
    vec4 c = RECT_SAMPLE(uSrc, uSrcSize, uv, moveRect(direction, cmode, p, false), 1.0);
    vec4 n = RECT_SAMPLE(uMask, uMaskSize, uv, moveRect(direction, nmode, p, true), 1.0);
    return cmode == 0 ? alphaOver(n, c) : alphaOver(c, n);
  }
  if (kind == 210 || kind == 211) {
    bool incoming = kind == 210;
    vec4 base = incoming ? nxt : cur;
    vec4 rect = scaleRect(int(opt(0) + 0.5), incoming ? p : 1.0 - p);
    // Rust nested selects: incoming ? (opt1==1 ? p : 1) : (opt1==1 ? 1-p : 1).
    float alpha = opt(1) > 0.5 && opt(1) < 1.5
        ? (incoming ? p : 1.0 - p)
        : 1.0;
    vec4 moving = incoming
        ? RECT_SAMPLE(uSrc, uSrcSize, uv, rect, alpha)
        : RECT_SAMPLE(uMask, uMaskSize, uv, rect, alpha);
    return alphaOver(base, moving);
  }
  if (kind == 212) {
    if (p < 0.5) {
      return BOX_SAMPLE(uSrc, uSrcSize, uv,
          scaleUv(int(opt(0) + 0.5), mix(1.0, 0.001, p * 2.0)), 1.0);
    }
    return BOX_SAMPLE(uMask, uMaskSize, uv,
        scaleUv(int(opt(0) + 0.5), mix(0.001, 1.0, (p - 0.5) * 2.0)), 1.0);
  }
  if (kind == 213) {
    vec4 n = BOX_SAMPLE(uMask, uMaskSize, uv,
        scaleUv(int(opt(0) + 0.5), mix(0.333, 1.0, p)), p);
    return alphaOver(cur, n);
  }
  if (kind == 214) {
    vec4 c = BOX_SAMPLE(uSrc, uSrcSize, uv,
        scaleUv(int(opt(0) + 0.5), mix(1.0, 0.333, p)), 1.0 - p);
    return alphaOver(nxt, c);
  }
  if (kind == 215) {
    float sx = clamp(opt(2) / max(uScreenSize.x, 1.0), 0.0, 1.0);
    float sy = clamp(opt(3) / max(uScreenSize.y, 1.0), 0.0, 1.0);
    float ex = clamp(opt(4) / max(uScreenSize.x, 1.0), 0.0, 1.0);
    float ey = clamp(opt(5) / max(uScreenSize.y, 1.0), 0.0, 1.0);
    vec4 specified = vec4(min(sx, ex), min(sy, ey),
        max(abs(ex - sx), 1.0 / max(uScreenSize.x, 1.0)),
        max(abs(ey - sy), 1.0 / max(uScreenSize.y, 1.0)));
    int alphaMode = int(opt(0) + 0.5);
    float alpha = alphaMode == 1 ? p : (alphaMode == 2 ? 1.0 - p : 1.0);
    if (int(opt(1) + 0.5) == 0) {
      vec4 rect = mix(specified, vec4(0.0, 0.0, 1.0, 1.0), p);
      return alphaOver(cur, RECT_SAMPLE(uMask, uMaskSize, uv, rect, alpha));
    }
    vec4 rect = mix(vec4(0.0, 0.0, 1.0, 1.0), specified, p);
    return alphaOver(nxt, RECT_SAMPLE(uSrc, uSrcSize, uv, rect, alpha));
  }
  if (kind == 220 || kind == 221) {
    bool vertical = opt(0) < 0.5;
    float dim = vertical ? uScreenSize.y : uScreenSize.x;
    float fraction = dim / max(opt(1), 1.0);
    if (kind == 220) {
      vec2 offset = rasterOffset(uv, vertical, fraction, opt(2), opt(3) / max(dim, 1.0), p);
      vec4 oldScene = straight(SAMPLE_ZERO(uMask, uv - offset * p, uMaskSize));
      vec4 newScene = straight(SAMPLE_ZERO(uSrc, uv + offset * (1.0 - p), uSrcSize));
      return mix(oldScene, newScene, p);
    }
    bool reverse = opt(4) > 0.5;
    float t = reverse ? 1.0 - p : p;
    vec2 offset = rasterOffset(uv, vertical, fraction, opt(2), opt(3) / max(dim, 1.0), t);
    if (!reverse) {
      vec4 warped = straight(SAMPLE_ZERO(uSrc, uv + offset * (1.0 - t), uSrcSize));
      return alphaOver(nxt, vec4(warped.rgb, warped.a * t));
    }
    vec4 warped = straight(SAMPLE_ZERO(uMask, uv + offset * (1.0 - t), uMaskSize));
    return alphaOver(cur, vec4(warped.rgb, warped.a * t));
  }
  if (kind == 230 || kind == 231) {
    if (kind == 230) {
      bool first = p < 0.5;
      float local = first ? p * 2.0 : (p - 0.5) * 2.0;
      float sizeAmt = mix(1.0, max(opt(0), 1.0), first ? 1.0 - local : local);
      return first
          ? MOSAIC_SAMPLE(uMask, uMaskSize, uv, sizeAmt)
          : MOSAIC_SAMPLE(uSrc, uSrcSize, uv, sizeAmt);
    }
    bool useNext = opt(1) > 0.5;
    float sizeAmt = mix(max(opt(0), 1.0), 1.0, p);
    vec4 src = useNext
        ? MOSAIC_SAMPLE(uMask, uMaskSize, uv, sizeAmt)
        : MOSAIC_SAMPLE(uSrc, uSrcSize, uv, sizeAmt);
    return vec4(src.rgb, src.a * (useNext ? 1.0 - p : p));
  }
  if (kind >= 240 && kind <= 243) {
    bool low = kind <= 241;
    bool baseIsCurrent = false;
    if (kind == 241) baseIsCurrent = opt(7) < 0.5;
    if (kind == 243) baseIsCurrent = opt(5) < 0.5;
    vec4 base = baseIsCurrent ? cur : nxt;
    vec4 processed = baseIsCurrent ? nxt : cur;
    float alphaType = low ? opt(0) : opt(2);
    bool alphaReverse = (low ? opt(1) : opt(3)) > 0.5;
    float visibleAlpha = 1.0 - triangularParameter(alphaType, alphaReverse, p);
    float powerType = low ? opt(2) : opt(4);
    bool powerReverse = (low ? opt(3) : opt(5)) > 0.5;
    float power = triangularParameter(powerType, powerReverse, p);
    float coefficient = max(low ? opt(4) : opt(6), 0.0);
    vec2 center;
    if (low) {
      center = vec2(opt(0) / max(uScreenSize.x, 1.0),
                    opt(1) / max(uScreenSize.y, 1.0));
    } else {
      float seed = opt(15);
      center = fract(vec2(sin(seed * 12.9898), sin(seed * 78.233)) * 43758.5453);
    }
    vec4 blurred;
    if (baseIsCurrent) {
      EXPLOSION_SAMPLE(uMask, uMaskSize, uv, center, power * coefficient, blurred)
    } else {
      EXPLOSION_SAMPLE(uSrc, uSrcSize, uv, center, power * coefficient, blurred)
    }
    return alphaOver(base, vec4(blurred.rgb, processed.a * visibleAlpha));
  }
  if (kind == 300 || kind == 301) {
    return pageWipe(kind, p, uv);
  }
  return mix(cur, nxt, p);
}

vec2 palAtlasCorner(float encoded) {
  return vec2(mod(encoded, 4096.0), floor(encoded / 4096.0));
}

bool palAtlasContains(vec2 p, float lo, float hi) {
  return all(greaterThanEqual(p, palAtlasCorner(lo))) &&
         all(lessThan(p, palAtlasCorner(hi) + 1.0));
}

void main() {
  // Match the Go point sampler at engine-pixel centers, even when the viewport
  // scales the result. Each sampler maps the same UV to its own dimensions.
  vec2 size = abs(uSize);
  vec2 pixel = clamp(floor(FlutterFragCoord().xy - uOrigin), vec2(0.0), size - 1.0);
  if (uSize.x < 0.0) pixel.x = size.x - 1.0 - pixel.x;
  if (uSize.y < 0.0) pixel.y = size.y - 1.0 - pixel.y;

  if (uFxMode == 3000.0) {
    // PAL consumes the mask in packed byte order, with a 31-level ramp.
    vec2 uv = (pixel + vec2(0.5)) / size;
    float index = pixel.y * size.x + pixel.x;
    float threshold = opt(0);
    float level = byteValue(SAMPLE_POINT(uMask, uv, uMaskSize).r);
    float coverage = (index >= opt(1) || level < threshold)
        ? 255.0 : max(0.0, min(255.0, threshold + 31.0) - level) * 8.0;
    fragColor = SAMPLE_POINT(uSrc, uv, uSrcSize) * (coverage / 255.0);
    return;
  }

  if (uFxMode == 3001.0) {
    // The source and destination sprites have independent transforms.
    // Quantize each weighted alpha before combining both contributions.
    vec2 p = pixel + vec2(0.5);
    vec2 nextPixel = vec2(opt(0)*p.x + opt(2)*p.y + opt(4),
                         opt(1)*p.x + opt(3)*p.y + opt(5));
    vec2 oldPixel = vec2(opt(6)*p.x + opt(8)*p.y + opt(10),
                        opt(7)*p.x + opt(9)*p.y + opt(11));
    vec4 nextColor = vec4(0.0);
    vec4 oldColor = vec4(0.0);
    if (palAtlasContains(nextPixel, opt(12), opt(13))) {
      nextColor = SAMPLE_POINT(uSrc, nextPixel/uSrcSize, uSrcSize);
    }
    if (palAtlasContains(oldPixel, opt(14), opt(15))) {
      oldColor = SAMPLE_POINT(uMask, oldPixel/uMaskSize, uMaskSize);
    }
    vec4 nextPart = floor(nextColor * clamp(uAlpha,0.0,1.0)*255.0 + 0.5)/255.0;
    vec4 oldPart = floor(oldColor * clamp(uFade,0.0,1.0)*255.0 + 0.5)/255.0;
    fragColor = min(vec4(1.0), nextPart+oldPart);
    return;
  }

  if (uFxMode > 0.5) {
    // Fx families: uSrc = new scene, uMask slot = old scene (next).
    vec2 uv = (pixel + vec2(0.5)) / size;
    float p = clamp(uFade, 0.0, 1.0);
    vec4 cur = straight(SAMPLE_POINT(uSrc, uv, uSrcSize));
    vec4 nxt = straight(SAMPLE_POINT(uMask, uv, uMaskSize));
    vec4 res = fxColor(int(uFxMode + 0.5), p, uv, cur, nxt);
    float a = clamp(res.a * clamp(uAlpha, 0.0, 1.0), 0.0, 1.0);
    fragColor = vec4(res.rgb * a, a);
    return;
  }

  vec2 srcIndex = floor((pixel + 0.5) * uSrcSize / size);
  vec4 src = texture(uSrc, (srcIndex + 0.5) / uSrcSize);
  // Go uploads an opaque mask containing the original red channel. Float
  // bit tests keep the shader portable across Impeller and Skia runtime effects.
  vec2 maskPixel = pixel;
  if (mod(floor(uMaskTransform / 2.0), 2.0) == 1.0) maskPixel.x = size.x - 1.0 - maskPixel.x;
  if (mod(floor(uMaskTransform / 4.0), 2.0) == 1.0) maskPixel.y = size.y - 1.0 - maskPixel.y;
  vec2 maskIndex = floor((maskPixel + 0.5) * uMaskSize / size);
  vec2 maskCenter = (maskIndex + 0.5) / uMaskSize;
  float red = byteValue(texture(uMask, maskCenter).r);
  if (mod(uMaskTransform, 2.0) == 1.0) red = 255.0 - red;
  float coverage;
  if (uMaskTransform >= 8.0) {
    // Siglus mask transitions reveal FRONT over the already drawn NEXT
    // stage. The TA field carries the edge width in units of 1/256.
    float threshold = 1.0 - red / 255.0;
    float edge = uTA / 256.0;
    if (uFade <= 0.0) {
      coverage = 0.0;
    } else if (uFade >= 1.0) {
      coverage = 1.0;
    } else if (edge == 0.0) {
      coverage = step(threshold, uFade);
    } else {
      coverage = clamp((uFade - threshold * (1.0 - edge)) / edge, 0.0, 1.0);
    }
  } else {
    float mask = (red + 1.0) / 256.0;
    coverage = clamp((uFade - 0.5 * mask) * uTA, 0.0, 1.0);
  }
  float coverage8 = byteValue(coverage);
  float layer8 = byteValue(uAlpha);
  float alpha8 = floor(layer8 * coverage8 / 255.0 + 0.5);
  float src8 = byteValue(src.a);
  float out8 = floor(src8 * alpha8 / 255.0 + 0.5);

  // Flutter samplers and shader outputs are premultiplied. Scale the already
  // premultiplied RGB by the ratio of the two alphas bytes, not by out8/255.
  fragColor = vec4(src.rgb * (out8 / max(src8, 1.0)), out8 / 255.0);
}
