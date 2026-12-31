-- Shared text codec for the Lua translation pipeline.
--
-- Mirrors kernel/core/textcodec (CP932 / GBK / UTF-16LE / UTF-8):
--   * decode(bytes, enc) -> UTF-8 text. The result is always valid UTF-8.
--   * encode(text, enc)  -> bytes, or nil, error when a rune has no mapping.
--   * detect(bytes)      -> 'utf16le' | 'utf8' | 'cp932' | 'gbk'
--   * legacy(bytes)      -> the same detection without the UTF-16LE probe
--   * canonical(enc)     -> normalized name or ''
--
-- Invalid / unmapped input bytes are not silently replaced. They become
-- *codec private originals* with one reserved escape shape:
--
--     U+FDD0 + 'b' + 2 lowercase hex digits   (one raw byte)
--     U+FDD0 + 'u' + 4 lowercase hex digits   (one raw UTF-16LE code unit)
--
-- U+FDD0 is a Unicode noncharacter reserved for internal use. It is not an
-- assigned character, so genuine script text does not contain it; unlike a
-- Private Use Area range it cannot collide with legitimate PUA (U+E000..F8FF),
-- Supplementary PUA-A (U+F0000..), emoji or any other non-BMP codepoint, all
-- of which decode() copies through literally. The 4 digits carry the exact
-- raw byte (00xx) or raw UTF-16LE code unit, so decode -> encode is byte
-- stable even for corrupt records.
--
-- encode() rejects:
--   * a literal U+0000 (format terminator) invented by translated text,
--   * a bare U+FDD0 / malformed escape, so a model cannot fabricate raw bytes,
--   * any escape payload that does not fit the target encoding.
--
-- Standard Lua 5.4 byte strings and bitwise operators only. No platform
-- dependency, no pattern tricks that would fail under another Lua host.

local M = {}

local tables = require('codec.text_tables')

local ESCAPE_CP = 0xFDD0

-- ───────────────────────── UTF-8 primitives ─────────────────────────

local function utf8_encode(cp)
  if cp < 0x80 then
    return string.char(cp)
  elseif cp < 0x800 then
    return string.char(0xC0 | (cp >> 6), 0x80 | (cp & 0x3F))
  elseif cp < 0x10000 then
    return string.char(0xE0 | (cp >> 12), 0x80 | ((cp >> 6) & 0x3F), 0x80 | (cp & 0x3F))
  else
    return string.char(
      0xF0 | (cp >> 18),
      0x80 | ((cp >> 12) & 0x3F),
      0x80 | ((cp >> 6) & 0x3F),
      0x80 | (cp & 0x3F))
  end
end

local ESCAPE_TEXT = utf8_encode(ESCAPE_CP)

local function escape_byte(value)
  return ESCAPE_TEXT .. 'b' .. string.format('%02x', value)
end

local function escape_unit(value)
  return ESCAPE_TEXT .. 'u' .. string.format('%04x', value)
end

local function is_hex_digit(c)
  return (c >= 48 and c <= 57) or (c >= 97 and c <= 102)
end

local function hex_value(c)
  if c >= 48 and c <= 57 then
    return c - 48
  end
  return c - 87
end

local function is_cont(b)
  return b >= 0x80 and b <= 0xBF
end

-- Reads one strict UTF-8 sequence at i. Returns cp, next_index, valid. A
-- strict decoder: overlong forms, surrogates and > U+10FFFF are invalid.
local function utf8_next(s, i)
  local n = #s
  local b = s:byte(i)
  if b == nil then
    return nil, i, false
  end
  if b < 0x80 then
    return b, i + 1, true
  end
  if b >= 0xC2 and b <= 0xDF then
    if i + 1 > n then return nil, i + 1, false end
    local b1 = s:byte(i + 1)
    if not is_cont(b1) then return nil, i + 1, false end
    return ((b & 0x1F) << 6) | (b1 & 0x3F), i + 2, true
  end
  if b >= 0xE0 and b <= 0xEF then
    if i + 2 > n then return nil, i + 1, false end
    local b1 = s:byte(i + 1)
    local b2 = s:byte(i + 2)
    if not is_cont(b2) then return nil, i + 1, false end
    if b == 0xE0 then
      if b1 < 0xA0 or b1 > 0xBF then return nil, i + 1, false end
    elseif b == 0xED then
      if b1 < 0x80 or b1 > 0x9F then return nil, i + 1, false end
    elseif not is_cont(b1) then
      return nil, i + 1, false
    end
    return ((b & 0x0F) << 12) | ((b1 & 0x3F) << 6) | (b2 & 0x3F), i + 3, true
  end
  if b >= 0xF0 and b <= 0xF4 then
    if i + 3 > n then return nil, i + 1, false end
    local b1 = s:byte(i + 1)
    local b2 = s:byte(i + 2)
    local b3 = s:byte(i + 3)
    if not is_cont(b2) or not is_cont(b3) then return nil, i + 1, false end
    if b == 0xF0 then
      if b1 < 0x90 or b1 > 0xBF then return nil, i + 1, false end
    elseif b == 0xF4 then
      if b1 < 0x80 or b1 > 0x8F then return nil, i + 1, false end
    elseif not is_cont(b1) then
      return nil, i + 1, false
    end
    return ((b & 0x07) << 18) | ((b1 & 0x3F) << 12) | ((b2 & 0x3F) << 6) | (b3 & 0x3F),
      i + 4, true
  end
  return nil, i + 1, false
end

local function is_valid_utf8(s)
  local i = 1
  local n = #s
  while i <= n do
    local _, ni, ok = utf8_next(s, i)
    if not ok then
      return false
    end
    i = ni
  end
  return true
end

local function has_high_byte(s)
  for i = 1, #s do
    if s:byte(i) >= 0x80 then
      return true
    end
  end
  return false
end

-- Decode raw UTF-8 while keeping invalid bytes and NUL terminators reversible.
-- Valid sequences (including PUA, emoji and other non-BMP characters) are
-- copied verbatim, so their byte form never changes.
local function decode_utf8(raw)
  local n = #raw
  local out = {}
  local i = 1
  while i <= n do
    local b = raw:byte(i)
    if b == 0 then
      out[#out + 1] = escape_byte(0)
      i = i + 1
    elseif b < 0x80 then
      out[#out + 1] = string.char(b)
      i = i + 1
    else
      local cp, ni, ok = utf8_next(raw, i)
      if ok then
        out[#out + 1] = raw:sub(i, ni - 1)
        i = ni
      else
        -- One raw byte escaped; the next byte is re-examined on its own.
        out[#out + 1] = escape_byte(b)
        i = i + 1
      end
    end
  end
  return table.concat(out)
end

local function append_ascii(out, b)
  if b == 0 then
    out[#out + 1] = escape_byte(0)
  else
    out[#out + 1] = string.char(b)
  end
end

-- ───────────────────────── CP932 / GBK tables ─────────────────────────

local cp932_table = tables.cp932
local gbk_table = tables.gbk

local decode_cache = {}
local encode_cache = {}

-- Reverse maps mirror the Go buildEncodeMap: single-byte pass first, then
-- double-byte leads ascending / trails ascending; the first mapping wins.
local function encoder_for(enc)
  local cached = encode_cache[enc]
  if cached ~= nil then
    return cached
  end
  local t = tables.for_encoding(enc)
  if t == nil then
    return nil
  end
  local reverse = {}
  for b = 0x80, 0xFF do
    local r = t.singles[b]
    if r ~= nil and reverse[r] == nil then
      reverse[r] = string.char(b)
    end
  end
  local arr = t.table()
  for lead = 0x80, 0xFF do
    for trail = 0x40, 0xFF do
      local r = t.lookup(arr, lead, trail)
      if r ~= nil and reverse[r] == nil then
        reverse[r] = string.char(lead, trail)
      end
    end
  end
  encode_cache[enc] = reverse
  return reverse
end

local function cp932_decode(raw)
  local t = cp932_table
  local n = #raw
  local out = {}
  local i = 1
  while i <= n do
    local b = raw:byte(i)
    if b < 0x80 then
      append_ascii(out, b)
      i = i + 1
    else
      local single = t.singles[b]
      if single ~= nil then
        out[#out + 1] = utf8_encode(single)
        i = i + 1
      elseif (b >= 0x81 and b <= 0x9F) or (b >= 0xE0 and b <= 0xFC) then
        if i + 1 <= n then
          local trail = raw:byte(i + 1)
          local r = t.lookup(t.table(), b, trail)
          if r ~= nil then
            out[#out + 1] = utf8_encode(r)
          else
            out[#out + 1] = escape_byte(b)
            out[#out + 1] = escape_byte(trail)
          end
          i = i + 2
        else
          out[#out + 1] = escape_byte(b)
          i = i + 1
        end
      else
        out[#out + 1] = escape_byte(b)
        i = i + 1
      end
    end
  end
  return table.concat(out)
end

local function gbk_decode(raw)
  local t = gbk_table
  local n = #raw
  local out = {}
  local i = 1
  while i <= n do
    local b = raw:byte(i)
    if b < 0x80 then
      append_ascii(out, b)
      i = i + 1
    elseif b >= 0x81 and b <= 0xFE then
      if i + 1 <= n then
        local trail = raw:byte(i + 1)
        local r = t.lookup(t.table(), b, trail)
        if r ~= nil then
          out[#out + 1] = utf8_encode(r)
        else
          out[#out + 1] = escape_byte(b)
          out[#out + 1] = escape_byte(trail)
        end
        i = i + 2
      else
        out[#out + 1] = escape_byte(b)
        i = i + 1
      end
    else
      out[#out + 1] = escape_byte(b)
      i = i + 1
    end
  end
  return table.concat(out)
end

local function decoder_for(enc)
  local cached = decode_cache[enc]
  if cached ~= nil then
    return cached
  end
  if enc == 'cp932' then
    cached = cp932_decode
  elseif enc == 'gbk' then
    cached = gbk_decode
  else
    return nil
  end
  decode_cache[enc] = cached
  return cached
end

-- ───────────────────────── UTF-16LE ─────────────────────────

local function decode_utf16le(raw)
  local n = #raw
  local out = {}
  local i = 1
  while i + 1 <= n do
    local unit = raw:byte(i) | (raw:byte(i + 1) << 8)
    if unit == 0 then
      out[#out + 1] = escape_byte(0)
      i = i + 2
    elseif unit >= 0xD800 and unit <= 0xDBFF then
      if i + 3 <= n then
        local low = raw:byte(i + 2) | (raw:byte(i + 3) << 8)
        if low >= 0xDC00 and low <= 0xDFFF then
          out[#out + 1] = utf8_encode(0x10000 + ((unit - 0xD800) << 10) + (low - 0xDC00))
          i = i + 4
        else
          out[#out + 1] = escape_unit(unit)
          i = i + 2
        end
      else
        out[#out + 1] = escape_unit(unit)
        i = i + 2
      end
    elseif unit >= 0xDC00 and unit <= 0xDFFF then
      out[#out + 1] = escape_unit(unit)
      i = i + 2
    else
      out[#out + 1] = utf8_encode(unit)
      i = i + 2
    end
  end
  if i <= n then
    -- Dangling byte in an odd-length buffer; keep it reversible.
    out[#out + 1] = escape_byte(raw:byte(i))
  end
  return table.concat(out)
end

-- ───────────────────────── detection ─────────────────────────

local function utf16_plausible(v)
  if v >= 0x2010 and v <= 0x202F then return true end
  if v >= 0x2460 and v <= 0x24FF then return true end
  if v >= 0x3000 and v <= 0x303F then return true end
  if v >= 0x3040 and v <= 0x30FF then return true end
  if v >= 0x4E00 and v <= 0x9FFF then return true end
  if v >= 0xFF00 and v <= 0xFFEF then return true end
  return false
end

local function all_kana_pairs(rest)
  if #rest < 4 then
    return false
  end
  local i = 1
  while i + 1 <= #rest do
    local v = rest:byte(i) | (rest:byte(i + 1) << 8)
    if v < 0x3040 or v > 0x30FF then
      return false
    end
    i = i + 2
  end
  return true
end

local function looks_utf16le(b)
  local n = #b
  if n < 4 or (n % 2) ~= 0 then
    return false
  end
  local rest = b
  if b:byte(1) == 0xFF and b:byte(2) == 0xFE then
    rest = b:sub(3)
    if #rest == 0 or (#rest % 2) ~= 0 then
      return false
    end
  end
  local found = false
  local i = 1
  local m = #rest
  while i + 1 <= m do
    local lo = rest:byte(i)
    local hi = rest:byte(i + 1)
    local v = lo | (hi << 8)
    if v == 0 then
      found = true
      i = i + 2
    elseif hi == 0 then
      if lo < 0x20 then
        if lo ~= 0x09 and lo ~= 0x0A and lo ~= 0x0D then
          return false
        end
      elseif lo >= 0x7F then
        return false
      end
      found = true
      i = i + 2
    elseif v >= 0xD800 and v <= 0xDBFF then
      if i + 3 > m then
        return false
      end
      local w = rest:byte(i + 2) | (rest:byte(i + 3) << 8)
      if w < 0xDC00 or w > 0xDFFF then
        return false
      end
      i = i + 4
    elseif utf16_plausible(v) then
      i = i + 2
    else
      return false
    end
  end
  return found or all_kana_pairs(rest)
end

-- IsUTF8Block: ASCII-only blocks do not count; every NUL-separated segment
-- that carries high bytes must be valid UTF-8. Ported 1:1 from Go.
local function is_utf8_block(block)
  local n = #block
  local pos = 1
  local multi = false
  while pos <= n + 1 do
    local start = pos
    local stop = pos
    while stop <= n and block:byte(stop) ~= 0 do
      stop = stop + 1
    end
    local text = block:sub(start, stop - 1)
    if #text > 1 and has_high_byte(text) then
      if not is_valid_utf8(text) then
        return false
      end
      multi = true
    end
    pos = stop + 1
  end
  return multi
end

local function is_cp932_trail(c)
  return (c >= 0x40 and c <= 0x7E) or (c >= 0x80 and c <= 0xFC)
end

local function is_gbk_trail(c)
  return (c >= 0x40 and c <= 0x7E) or (c >= 0x80 and c <= 0xFE)
end

local function score_cp932(block)
  local score = 0
  local i = 1
  local n = #block
  while i <= n do
    local lead = block:byte(i)
    if lead < 0x80 then
      i = i + 1
    elseif lead >= 0xA1 and lead <= 0xDF then
      score = score - 3
      i = i + 1
    elseif ((lead >= 0x81 and lead <= 0x9F) or (lead >= 0xE0 and lead <= 0xFC))
        and i + 1 <= n and is_cp932_trail(block:byte(i + 1)) then
      if lead == 0x82 or lead == 0x83 then
        score = score + 6
      else
        score = score + 2
      end
      i = i + 2
    else
      score = score - 2
      i = i + 1
    end
  end
  return score
end

local function score_gbk(block)
  local score = 0
  local i = 1
  local n = #block
  while i <= n do
    local lead = block:byte(i)
    if lead < 0x80 then
      i = i + 1
    elseif lead <= 0xFE and i + 1 <= n and is_gbk_trail(block:byte(i + 1)) then
      if lead >= 0xB0 and lead <= 0xF7 then
        score = score + 3
      else
        score = score + 1
      end
      i = i + 2
    else
      score = score - 2
      i = i + 1
    end
  end
  return score
end

local function detect_legacy(bytes)
  if is_utf8_block(bytes) then
    return 'utf8'
  end
  if score_cp932(bytes) >= score_gbk(bytes) then
    return 'cp932'
  end
  return 'gbk'
end

-- ───────────────────────── public API ─────────────────────────

local function normalize(enc)
  if type(enc) ~= 'string' then
    return ''
  end
  local s = enc:lower()
  s = s:gsub('%-', ''):gsub('_', ''):gsub(' ', '')
  return s
end

function M.canonical(enc)
  local s = normalize(enc)
  if s == 'utf8' then
    return 'utf8'
  elseif s == 'utf16' or s == 'utf16le' then
    return 'utf16le'
  elseif s == 'gbk' or s == 'gb2312' or s == 'gb18030' then
    return 'gbk'
  elseif s == 'cp932' or s == 'shiftjis' or s == 'sjis' or s == 'ms932' or s == 'windows31j' then
    return 'cp932'
  end
  return ''
end

function M.unit_size(enc)
  if M.canonical(enc) == 'utf16le' then
    return 2
  end
  return 1
end

function M.detect(bytes)
  if type(bytes) ~= 'string' then
    error('codec.text: detect expected a string', 0)
  end
  if looks_utf16le(bytes) then
    return 'utf16le'
  end
  return detect_legacy(bytes)
end

function M.legacy(bytes)
  if type(bytes) ~= 'string' then
    error('codec.text: legacy expected a string', 0)
  end
  return detect_legacy(bytes)
end

function M.decode(bytes, enc)
  if type(bytes) ~= 'string' then
    error('codec.text: decode expected a string', 0)
  end
  local name = M.canonical(enc)
  if name == 'utf16le' then
    return decode_utf16le(bytes)
  end
  local d = decoder_for(name)
  if d ~= nil then
    return d(bytes)
  end
  -- Empty/unknown encoding behaves like UTF-8, same as the Go kernel.
  return decode_utf8(bytes)
end

-- Reads an escape payload at i (first byte of ESCAPE_TEXT). Fixed width: the
-- 4 digits are the raw byte (00xx) or raw UTF-16LE code unit.
-- Reads a typed escape payload at i (first byte of ESCAPE_TEXT). Returns
-- kind ('b' or 'u'), value, next_index; nil when malformed.
local function read_escape(text, i)
  local p = i + #ESCAPE_TEXT
  local kind = text:sub(p, p)
  if kind == 'b' then
    if p + 2 > #text then
      return nil, nil, i
    end
    local v = 0
    for k = 1, 2 do
      local c = text:byte(p + k)
      if not is_hex_digit(c) then
        return nil, nil, i
      end
      v = (v << 4) | hex_value(c)
    end
    return 'b', v, p + 3
  elseif kind == 'u' then
    if p + 4 > #text then
      return nil, nil, i
    end
    local v = 0
    for k = 1, 4 do
      local c = text:byte(p + k)
      if not is_hex_digit(c) then
        return nil, nil, i
      end
      v = (v << 4) | hex_value(c)
    end
    return 'u', v, p + 5
  end
  return nil, nil, i
end

local function at_escape(text, i)
  return text:sub(i, i + #ESCAPE_TEXT - 1) == ESCAPE_TEXT
end

local function encode_utf16le(text)
  local n = #text
  local out = {}
  local i = 1
  while i <= n do
    if at_escape(text, i) then
      local kind, value, ni = read_escape(text, i)
      if kind == nil then
        return nil, string.format('codec.text: malformed private escape at byte %d', i)
      end
      if kind == 'b' then
        out[#out + 1] = string.char(value)
      else
        out[#out + 1] = string.char(value & 0xFF, (value >> 8) & 0xFF)
      end
      i = ni
    else
      local cp, ni, ok = utf8_next(text, i)
      if not ok then
        return nil, string.format('codec.text: invalid UTF-8 in text at byte %d', i)
      end
      if cp == 0 then
        return nil, string.format('codec.text: NUL at byte %d cannot be encoded', i)
      elseif cp <= 0xFFFF then
        if cp >= 0xD800 and cp <= 0xDFFF then
          return nil, string.format('codec.text: surrogate U+%04X cannot be encoded', cp)
        end
        out[#out + 1] = string.char(cp & 0xFF, (cp >> 8) & 0xFF)
      elseif cp <= 0x10FFFF then
        local v = cp - 0x10000
        local hi = 0xD800 | (v >> 10)
        local lo = 0xDC00 | (v & 0x3FF)
        out[#out + 1] = string.char(hi & 0xFF, (hi >> 8) & 0xFF, lo & 0xFF, (lo >> 8) & 0xFF)
      else
        return nil, string.format('codec.text: codepoint U+%X out of range', cp)
      end
      i = ni
    end
  end
  return table.concat(out)
end

local function encode_utf8(text)
  local n = #text
  local out = {}
  local i = 1
  while i <= n do
    if at_escape(text, i) then
      local kind, value, ni = read_escape(text, i)
      if kind ~= 'b' then
        return nil, string.format('codec.text: private escape at byte %d does not fit this encoding', i)
      end
      out[#out + 1] = string.char(value)
      i = ni
    else
      local cp, ni, ok = utf8_next(text, i)
      if not ok then
        return nil, string.format('codec.text: invalid UTF-8 in text at byte %d', i)
      end
      if cp == 0 then
        return nil, string.format('codec.text: NUL at byte %d cannot be encoded', i)
      end
      out[#out + 1] = text:sub(i, ni - 1)
      i = ni
    end
  end
  return table.concat(out)
end

local function encode_legacy(text, enc)
  local reverse = encoder_for(enc)
  if reverse == nil then
    return nil, string.format('codec.text: unknown encoding %q', enc)
  end
  local n = #text
  local out = {}
  local i = 1
  while i <= n do
    if at_escape(text, i) then
      local kind, value, ni = read_escape(text, i)
      if kind ~= 'b' then
        return nil, string.format('codec.text: private escape at byte %d does not fit this encoding', i)
      end
      out[#out + 1] = string.char(value)
      i = ni
    else
      local cp, ni, ok = utf8_next(text, i)
      if not ok then
        return nil, string.format('codec.text: invalid UTF-8 in text at byte %d', i)
      end
      if cp == 0 then
        return nil, string.format('codec.text: NUL at byte %d cannot be encoded', i)
      elseif cp < 0x80 then
        out[#out + 1] = string.char(cp)
      else
        local mapped = reverse[cp]
        if mapped == nil then
          return nil, string.format('codec.text: %s cannot encode U+%04X at byte %d', enc, cp, i)
        end
        out[#out + 1] = mapped
      end
      i = ni
    end
  end
  return table.concat(out)
end

function M.encode(text, enc)
  if type(text) ~= 'string' then
    return nil, 'codec.text: encode expected a string'
  end
  local name = M.canonical(enc)
  if name == '' then
    if type(enc) == 'string' and normalize(enc) ~= '' then
      return nil, string.format('codec.text: unknown encoding %q', enc)
    end
    name = 'utf8'
  end
  if name == 'utf16le' then
    return encode_utf16le(text)
  end
  if name == 'utf8' then
    return encode_utf8(text)
  end
  return encode_legacy(text, name)
end

-- Escape helpers exposed for diagnostics and fixtures.
function M.escape_codepoint()
  return ESCAPE_CP
end

function M.escape_text(value)
  if type(value) ~= 'number' or value < 0 or value > 0xFF then
    return nil
  end
  return escape_byte(value)
end

function M.escape_unit(value)
  if type(value) ~= 'number' or value < 0 or value > 0xFFFF then
    return nil
  end
  return escape_unit(value)
end

-- The literal UTF-8 marker for U+FDD0, used by the model-output guard.
function M.escape_marker()
  return ESCAPE_TEXT
end

function M.is_escape_codepoint(cp)
  return cp == ESCAPE_CP
end

function M.is_valid_utf8(text)
  return is_valid_utf8(text)
end

return M
