-- Bishop SCS codec (Lua port of kernel/brand/bishop/scs).
--
-- Two physical layouts share one document shape:
--   * encrypted: 'P' 'E' signature, then u16-length records whose bytes are
--     XORed with a 69069 LCG seeded from the record's start offset;
--   * plain: newline separated records (CRLF tolerated), EOLs preserved.
-- Each record is one unit; the source encoding is detected per record so mixed
-- encoding files round-trip instead of being flattened.
local text = require('codec.text')

local M = {}

local FEATURE_ID = 'bishop.scs'
local FEATURE_NAME = 'Bishop-Scs'
local FORMAT_NAME = 'scs'
local DOC_VERSION = '1'
local SIG_FIRST = 0x50
local SIG_SECOND = 0x45
local KEY_STEP = 69069
local DEFAULT_ENCODING = 'cp932'

local function byte_at(s, i)
  if i < 0 or i >= #s then
    return nil
  end
  return s:byte(i + 1)
end

local function slice(s, a, b)
  if b <= a then
    return ''
  end
  return s:sub(a + 1, b)
end

-- seed = (seedOffset | 1), then per-byte seed = seed * 69069 (mod 2^32).
local function crypt(input, seed_offset)
  local out = {}
  local seed = (seed_offset | 1) & 0xFFFFFFFF
  for i = 1, #input do
    seed = (seed * KEY_STEP) & 0xFFFFFFFF
    out[i] = string.char(input:byte(i) ~ (seed & 0xFF))
  end
  return table.concat(out)
end

local function dominant_eol(eols)
  local counts = {}
  for _, eol in ipairs(eols) do
    counts[eol] = (counts[eol] or 0) + 1
  end
  local best = 'lf'
  local best_count = -1
  for _, eol in ipairs({ 'crlf', 'lf', 'none' }) do
    local count = counts[eol] or 0
    if count > best_count then
      best_count = count
      best = eol
    end
  end
  return best
end

local function doc_feature_matches(bytes)
  local host = rawget(_G, 'host')
  if host and type(host.json_decode) == 'function' then
    local ok, decoded = pcall(host.json_decode, bytes)
    if ok and type(decoded) == 'table' then
      return decoded.feature == FEATURE_ID
    end
    return false
  end
  return bytes:find('"' .. FEATURE_ID .. '"', 1, true) ~= nil
end

local function probe(path, bytes)
  local lower = tostring(path or ''):lower()
  if lower:sub(-9) == '.scs.json' then
    if doc_feature_matches(bytes or '') then
      return FORMAT_NAME
    end
    return nil
  end
  if lower:sub(-4) == '.scs' then
    return FORMAT_NAME
  end
  return nil
end

local function decode(bytes, path, context)
  context = context or {}
  local data = bytes
  local encrypted = #data >= 2 and byte_at(data, 0) == SIG_FIRST
    and byte_at(data, 1) == SIG_SECOND

  local plains = {}
  local encs = {}
  local eols = {}

  if encrypted then
    local pos = 2
    while pos < #data do
      if pos + 2 > #data then
        return nil, 'scs: truncated length field at offset ' .. tostring(pos)
      end
      local start = pos
      local length = byte_at(data, pos) | (byte_at(data, pos + 1) << 8)
      pos = pos + 2
      if pos + length > #data then
        return nil, 'scs: truncated record at offset ' .. tostring(start)
      end
      plains[#plains + 1] = crypt(slice(data, pos, pos + length), start)
      encs[#encs + 1] = text.detect(plains[#plains])
      pos = pos + length
    end
  else
    local pos = 0
    while pos < #data do
      local finish = pos
      while finish < #data and byte_at(data, finish) ~= 0x0A do
        finish = finish + 1
      end
      local length = finish - pos
      local eol = 'none'
      if finish < #data then
        eol = 'lf'
        if length > 0 and byte_at(data, finish - 1) == 0x0D then
          length = length - 1
          eol = 'crlf'
        end
      elseif length > 0 and byte_at(data, finish - 1) == 0x0D then
        length = length - 1
      end
      plains[#plains + 1] = slice(data, pos, pos + length)
      encs[#encs + 1] = text.detect(plains[#plains])
      eols[#eols + 1] = eol
      if finish < #data then
        pos = finish + 1
      else
        pos = finish
      end
    end
  end

  local doc_enc = DEFAULT_ENCODING
  for i, plain in ipairs(plains) do
    if #plain > 0 then
      doc_enc = encs[i]
      break
    end
  end

  local units = {}
  local ids = {}
  for i, plain in ipairs(plains) do
    local id = string.format('line/%d', i - 1)
    local value = text.decode(plain, encs[i])
    units[#units + 1] = { id = id, kind = 'line', text = value, _orig = value }
    ids[#ids + 1] = id
  end

  local offset = encrypted and 2 or 0
  local section = {
    kind = 'lines',
    name = 'records',
    offset = offset,
    size = #data - offset,
    encoding = doc_enc,
    ids = ids,
  }
  if not encrypted then
    section.eol = dominant_eol(eols)
  end

  local values = { encrypted = encrypted and 'true' or 'false' }
  local lists = {}
  local mixed = false
  for _, enc in ipairs(encs) do
    if enc ~= doc_enc then
      mixed = true
      break
    end
  end
  if mixed then
    lists.encoding = encs
  end
  if not encrypted then
    lists.eol = eols
  end

  return {
    id = FEATURE_ID,
    feature = FEATURE_ID,
    format = FORMAT_NAME,
    version = DOC_VERSION,
    encoding = doc_enc,
    units = units,
    sections = { section },
    _bytes = data,
    meta = { values = values, lists = lists },
  }
end

local function encode_record(value, enc)
  local plain, err = text.encode(value, enc)
  if plain == nil and text.canonical(enc) ~= 'utf8' then
    local back = text.encode(value, 'utf8')
    if back ~= nil then
      return back, 'utf8'
    end
  end
  return plain, enc, err
end

local function resolve_base(doc, section, target_encoding)
  local explicit = tostring(target_encoding or ''):lower()
  if explicit ~= '' and explicit ~= 'auto' then
    local canon = text.canonical(explicit)
    return canon ~= '' and canon or explicit
  end
  local base = text.canonical(tostring(doc.encoding or ''))
  if base == '' and section then
    base = text.canonical(tostring(section.encoding or ''))
  end
  if base == '' then
    base = DEFAULT_ENCODING
  end
  return base
end

local function is_unchanged(units, text_by_id)
  for _, u in ipairs(units or {}) do
    if u._orig ~= nil and text_by_id[u.id] ~= u._orig then
      return false
    end
  end
  return true
end

local function encode(doc, target_encoding)
  if type(doc) ~= 'table' then
    return nil, 'scs: nil document'
  end
  if doc.id ~= nil and doc.id ~= FEATURE_ID and doc.feature ~= FEATURE_ID then
    return nil, 'not mine'
  end

  local section
  for _, sec in ipairs(doc.sections or {}) do
    if sec.kind == 'lines' then
      section = sec
      break
    end
  end

  local encrypted = true
  if doc.meta and doc.meta.values and doc.meta.values.encrypted ~= nil then
    local v = doc.meta.values.encrypted
    if v == 'false' or v == '0' then
      encrypted = false
    end
  end

  local text_by_id = {}
  local order = {}
  if section and section.ids and #section.ids > 0 then
    for _, id in ipairs(section.ids) do
      order[#order + 1] = id
    end
  else
    for _, u in ipairs(doc.units or {}) do
      order[#order + 1] = u.id
    end
  end
  for _, u in ipairs(doc.units or {}) do
    if text_by_id[u.id] == nil then
      text_by_id[u.id] = u.text
    end
  end

  local explicit_auto = tostring(target_encoding or '')
  local explicit = explicit_auto ~= '' and explicit_auto:lower() ~= 'auto'
  local base = resolve_base(doc, section, target_encoding)

  -- Auto target plus untouched text: hand back the source bytes verbatim.
  if not explicit and doc._bytes ~= nil and is_unchanged(doc.units, text_by_id) then
    return doc._bytes
  end

  local lists = (doc.meta and doc.meta.lists) or {}
  local per = lists.encoding or {}
  local use_per = #per == #order
  local eols = lists.eol or {}
  local default_eol = 'lf'
  if section and section.eol and section.eol ~= '' then
    default_eol = section.eol
  end

  local out = {}
  local out_len = 0
  if encrypted then
    out[#out + 1] = string.char(SIG_FIRST, SIG_SECOND)
    out_len = 2
    for i, id in ipairs(order) do
      local value = text_by_id[id]
      if value == nil then
        return nil, 'scs: missing unit ' .. tostring(id)
      end
      local enc = base
      if use_per then
        enc = per[i]
      end
      local plain, used, err = encode_record(value, enc)
      if plain == nil then
        return nil, err or 'scs: encode failed'
      end
      if use_per and used ~= enc then
        per[i] = used
      end
      if #plain > 0xFFFF then
        return nil, 'scs: record ' .. tostring(id) .. ' too long (' ..
          tostring(#plain) .. ' bytes)'
      end
      -- The LCG seed is the record's start offset, i.e. the position of its
      -- own length field (the Go writer uses len(out) before appending it).
      local start = out_len
      out[#out + 1] = string.char(#plain & 0xFF, (#plain >> 8) & 0xFF)
      out[#out + 1] = crypt(plain, start)
      out_len = out_len + 2 + #plain
    end
    return table.concat(out)
  end

  for i, id in ipairs(order) do
    local value = text_by_id[id]
    if value == nil then
      return nil, 'scs: missing unit ' .. tostring(id)
    end
    local enc = base
    if use_per then
      enc = per[i]
    end
    local plain, used, err = encode_record(value, enc)
    if plain == nil then
      return nil, err or 'scs: encode failed'
    end
    if use_per and used ~= enc then
      per[i] = used
    end
    out[#out + 1] = plain
    local eol = default_eol
    if i <= #eols then
      eol = eols[i]
    end
    if eol == 'crlf' then
      out[#out + 1] = '\r\n'
    elseif eol == 'lf' then
      out[#out + 1] = '\n'
    end
  end
  return table.concat(out)
end

M.id = FEATURE_ID
M.name = FEATURE_NAME
M.suffix = '.scs'
M.probe = probe
M.decode = decode
M.encode = encode

return M
