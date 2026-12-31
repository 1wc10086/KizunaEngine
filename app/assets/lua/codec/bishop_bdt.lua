-- Bishop BDT script codec (Lua port of kernel/brand/bishop/bdt).
--
-- A .bdt file is a whole-file XOR 0xFF negation around CP932/UTF-8 line text.
-- Lines are classified as dialogue/face/tab-quoted and the quote or command
-- surface is kept as private affixes so only the inner text is ever handed to
-- the translator. Encoding recomputes the same affixes and the original EOLs.
local text = require('codec.text')

local M = {}

local FEATURE_ID = 'bishop.bdt'
local FEATURE_NAME = 'Bishop-Bdt'
local FORMAT_NAME = 'bdt'
local DOC_VERSION = '1'
local DEFAULT_ENCODING = 'cp932'

-- XOR every byte with 0xFF. A 256-entry cache plus 1 KiB chunks keeps the
-- intermediate allocation flat even for the 256 MB script cap (one element per
-- byte would be prohibitive).
local NEGATED_BYTE = {}
for b = 0, 255 do
  NEGATED_BYTE[b] = string.char(b ~ 0xFF)
end

local function negated(data)
  local parts = {}
  local n = #data
  local i = 1
  while i <= n do
    local last = math.min(n, i + 1023)
    local chunk = {}
    local k = 1
    for j = i, last do
      chunk[k] = NEGATED_BYTE[data:byte(j)]
      k = k + 1
    end
    parts[#parts + 1] = table.concat(chunk)
    i = last + 1
  end
  return table.concat(parts)
end

-- 0-based helpers.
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

-- Split the negated body into { body, eol } parts. The Go reference scans
-- bytes, which mangles UTF-16LE lines because 0x0A is only half a newline.
-- When the detected encoding is UTF-16LE we scan whole 2-byte units instead,
-- matching 0A 00 and 0D 00 0A 00 and keeping the body slices pair-aligned.
local function split_lines(raw, width)
  width = width or 1
  local lines = {}
  local start = 0
  local n = #raw
  if width == 2 then
    local i = 0
    while i + 1 < n do
      if byte_at(raw, i) == 0x0A and byte_at(raw, i + 1) == 0x00 then
        local stop = i
        local eol = 'lf'
        if stop >= start + 2 and byte_at(raw, stop - 2) == 0x0D
            and byte_at(raw, stop - 1) == 0x00 then
          stop = stop - 2
          eol = 'crlf'
        end
        lines[#lines + 1] = { body = slice(raw, start, stop), eol = eol }
        start = i + 2
        i = i + 2
      else
        i = i + 2
      end
    end
    if start < n or n == 0 then
      lines[#lines + 1] = { body = slice(raw, start, n), eol = '' }
    end
    return lines
  end
  local i = 0
  while i < n do
    if byte_at(raw, i) == 0x0A then
      local stop = i
      local eol = 'lf'
      if stop > start and byte_at(raw, stop - 1) == 0x0D then
        stop = stop - 1
        eol = 'crlf'
      end
      lines[#lines + 1] = { body = slice(raw, start, stop), eol = eol }
      start = i + 1
    end
    i = i + 1
  end
  if start < n or n == 0 then
    lines[#lines + 1] = { body = slice(raw, start, n), eol = '' }
  end
  return lines
end

local function summarize_eol(eols)
  local crlf, lf = false, false
  for _, eol in ipairs(eols) do
    if eol == 'crlf' then
      crlf = true
    elseif eol == 'lf' then
      lf = true
    end
  end
  if crlf and lf then
    return 'mixed'
  end
  if lf then
    return 'lf'
  end
  return 'crlf'
end

-- ───────────────────────── line classification ─────────────────────────

local function is_voice_token(token)
  if #token < 2 or token:sub(1, 1) ~= 'V' then
    return false
  end
  for i = 2, #token do
    local c = token:byte(i)
    if c < 0x30 or c > 0x39 then
      return false
    end
  end
  return true
end

-- Scan the prefix tokens of a line. Returns ok, parsed-parts, and the 0-based
-- position of the body lead byte when found.
local function scan_prefix(line, body_lead, start_pos)
  local pos = start_pos
  local parts = { '', '', '' }
  while true do
    while pos < #line and (byte_at(line, pos) == 0x20 or byte_at(line, pos) == 0x09) do
      pos = pos + 1
    end
    if pos >= #line then
      return false, parts, nil
    end
    if byte_at(line, pos) == body_lead then
      return true, parts, pos
    end
    local finish = pos
    while finish < #line
        and byte_at(line, finish) ~= 0x20
        and byte_at(line, finish) ~= 0x09 do
      finish = finish + 1
    end
    local token = slice(line, pos, finish)
    pos = finish
    if is_voice_token(token) then
      parts[3] = token:sub(2)
    elseif #token > 2 and token:sub(1, 1) == 'F' and token:sub(2, 2) == 'D' then
      parts[1] = token:sub(3)
    elseif #token > 0 and token:sub(1, 1) == '!' then
      parts[2] = token:sub(2)
    else
      return false, parts, nil
    end
  end
end

local function is_dialogue(line)
  local ok, _, pos = scan_prefix(line, 0x22, 0) -- '"'
  if not ok then
    return false
  end
  local body = line:sub(pos + 2)
  if #body > 0 and body:sub(-1) == '"' and body:find('"', 1, true) == #body then
    body = body:sub(1, -2)
  end
  return #body > 0
end

local function is_face_only(line)
  local ok, parts, pos = scan_prefix(line, 0x40, 0) -- '@'
  if not ok then
    return false
  end
  if parts[1] == '' and parts[2] == '' and parts[3] == '' then
    return false
  end
  return #line > pos + 1
end

local function is_translatable(value)
  if #value == 0 then
    return false
  end
  local first = value:byte(1)
  if first == 0x23 then -- '#'
    return false
  end
  if first == 0x24 then -- '$'
    return false
  end
  if first == 0x22 or first == 0x40 then -- '"' '@'
    return true
  end
  if is_dialogue(value) or is_face_only(value) then
    return true
  end
  return value:find('\t"', 1, true) ~= nil
end

local function strip_trailing_quote(body)
  if #body > 0 and body:sub(-1) == '"' and body:find('"', 1, true) == #body then
    return body:sub(1, -2), '"'
  end
  return body, ''
end

local function split_affixes(value)
  if #value == 0 then
    return '', '', ''
  end
  local first = value:byte(1)
  if first == 0x22 or first == 0x40 then
    local body = value:sub(2)
    if first == 0x22 then
      local inner, suffix = strip_trailing_quote(body)
      return value:sub(1, 1), inner, suffix
    end
    return value:sub(1, 1), body, ''
  end
  for _, lead in ipairs({ 0x22, 0x40 }) do
    local ok, _, pos = scan_prefix(value, lead, 0)
    if ok then
      if lead == 0x40 then
        return value:sub(1, pos + 1), value:sub(pos + 2), ''
      end
      local inner, suffix = strip_trailing_quote(value:sub(pos + 2))
      return value:sub(1, pos + 1), inner, suffix
    end
  end
  local idx = value:find('\t"', 1, true)
  if idx ~= nil then
    local body = value:sub(idx + 2)
    local inner, suffix = strip_trailing_quote(body)
    return value:sub(1, idx + 1), inner, suffix
  end
  return '', value, ''
end

local function join_affixes(unit, value)
  local prefix = unit._prefix or ''
  local suffix = unit._suffix or ''
  if prefix == '' and suffix == '' then
    return value
  end
  if #value >= #prefix + #suffix
      and value:sub(1, #prefix) == prefix
      and value:sub(#value - #suffix + 1) == suffix then
    return value
  end
  return prefix .. value .. suffix
end

local function normalize_target(name)
  local s = tostring(name or ''):lower()
  s = s:gsub('%-', ''):gsub('_', ''):gsub(' ', '')
  return s
end

local function is_utf8_target(name)
  local n = normalize_target(name)
  return n == '' or n == 'utf8'
end

local function doc_feature_matches(bytes, feature)
  local host = rawget(_G, 'host')
  if host and type(host.json_decode) == 'function' then
    local ok, decoded = pcall(host.json_decode, bytes)
    if ok and type(decoded) == 'table' then
      return decoded.feature == feature
    end
    return false
  end
  return bytes:find('"' .. feature .. '"', 1, true) ~= nil
end

-- ───────────────────────── codec ─────────────────────────

local function probe(path, bytes)
  local lower = tostring(path or ''):lower()
  if lower:sub(-8) == '.bdt.json' then
    if doc_feature_matches(bytes or '', FEATURE_ID) then
      return FORMAT_NAME
    end
    return nil
  end
  if lower:sub(-4) == '.bdt' then return FORMAT_NAME end
  return nil
end

-- Resolve a caller-supplied target. nil / '' / 'auto' mean "keep the file's
-- own encoding"; anything else is an explicit re-encode request.
local function resolve_target(target, doc, section)
  local raw = tostring(target or ''):lower()
  if raw == '' or raw == 'auto' then
    return ''
  end
  local want = text.canonical(raw)
  if want == '' then
    return raw
  end
  return want
end

local function effective_encoding(target, doc, section)
  if target ~= '' then
    return target
  end
  local enc = text.canonical(tostring(doc.encoding or ''))
  if enc ~= '' then
    return enc
  end
  enc = text.canonical(tostring(section and section.encoding or ''))
  if enc ~= '' then
    return enc
  end
  return DEFAULT_ENCODING
end

local function is_utf16(enc)
  return text.canonical(enc) == 'utf16le'
end

local function eol_bytes(eol, enc)
  if is_utf16(enc) then
    if eol == 'crlf' then
      return string.char(13, 0, 10, 0)
    elseif eol == 'lf' then
      return string.char(10, 0)
    end
    return ''
  end
  if eol == 'crlf' then
    return '\r\n'
  elseif eol == 'lf' then
    return '\n'
  end
  return ''
end

local function decode(bytes, path, context)
  context = context or {}
  local raw = negated(bytes)
  local enc = text.detect(raw)
  local lines = split_lines(raw, is_utf16(enc) and 2 or 1)
  local units = {}
  local ids = {}
  local eols = {}
  for i, line in ipairs(lines) do
    local value = text.decode(line.body, enc)
    local kind = 'raw'
    local prefix, inner, suffix = '', value, ''
    if is_translatable(value) then
      kind = 'text'
      prefix, inner, suffix = split_affixes(value)
    end
    local id = string.format('line/%d', i - 1)
    units[#units + 1] = {
      id = id,
      kind = kind,
      text = inner,
      _orig = inner,
      _prefix = prefix,
      _suffix = suffix,
    }
    ids[#ids + 1] = id
    eols[#eols + 1] = line.eol
  end
  local section = {
    kind = 'lines',
    name = 'lines',
    offset = 0,
    size = #raw,
    encoding = enc,
    ids = ids,
    eol = summarize_eol(eols),
    trailing = eols[#eols] or '',
  }
  return {
    id = FEATURE_ID,
    feature = FEATURE_ID,
    format = FORMAT_NAME,
    version = DOC_VERSION,
    encoding = enc,
    units = units,
    sections = { section },
    _bytes = bytes,
    meta = {
      values = { source = tostring(context.source or path or '') },
      lists = { eol = eols },
    },
  }
end

local function encode_lines(target, full)
  local bodies = {}
  local err
  for i, value in ipairs(full) do
    local body, e = text.encode(value, target)
    if body == nil then
      err = e or 'encode failed'
      return nil, err
    end
    bodies[i] = body
  end
  return bodies
end

-- True when every unit still holds the text decode produced. Combined with an
-- "auto" target this lets encode hand back the untouched source bytes, which
-- protects malformed/untranslatable files from an avoidable re-encode.
local function is_unchanged(units, by_id)
  for _, u in ipairs(units or {}) do
    if u._orig ~= nil and by_id[u.id] ~= u._orig then
      return false
    end
  end
  return true
end

local function encode(doc, target_encoding)
  if type(doc) ~= 'table' then
    return nil, 'bdt: nil document'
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
  if section == nil then
    return nil, 'bdt: missing lines section'
  end

  local by_id = {}
  local by_unit = {}
  for _, u in ipairs(doc.units or {}) do
    if by_id[u.id] == nil then
      by_id[u.id] = u.text
      by_unit[u.id] = u
    end
  end

  local eols = (doc.meta and doc.meta.lists and doc.meta.lists.eol) or {}
  local explicit = resolve_target(target_encoding, doc, section)
  local target = effective_encoding(explicit, doc, section)

  -- Auto target plus untouched text: byte-identical passthrough.
  if explicit == '' and doc._bytes ~= nil and is_unchanged(doc.units, by_id) then
    return doc._bytes
  end

  local full = {}
  for i, id in ipairs(section.ids or {}) do
    local value = by_id[id]
    if value == nil then
      return nil, 'bdt: missing unit ' .. tostring(id)
    end
    full[i] = join_affixes(by_unit[id], value)
  end

  local bodies, err = encode_lines(target, full)
  if not bodies then
    if is_utf8_target(target) then
      return nil, err
    end
    bodies, err = encode_lines('utf8', full)
    if not bodies then
      return nil, err
    end
    if doc.meta == nil then
      doc.meta = {}
    end
    if doc.meta.values == nil then
      doc.meta.values = {}
    end
    doc.meta.values['encoding.fallback'] = target .. '->utf8'
    doc.encoding = 'utf8'
    section.encoding = 'utf8'
    target = 'utf8'
  end

  local raw = {}
  local ids_n = #(section.ids or {})
  for i = 1, ids_n do
    raw[#raw + 1] = bodies[i]
    local eol
    if #eols == ids_n then
      eol = eols[i]
    elseif i < ids_n then
      eol = section.eol or 'lf'
    else
      eol = section.trailing or ''
    end
    if eol == '' then
      -- no terminator
    elseif eol == 'crlf' or eol == 'lf' then
      raw[#raw + 1] = eol_bytes(eol, target)
    else
      return nil, 'bdt: unknown eol ' .. tostring(eol)
    end
  end
  return negated(table.concat(raw))
end

M.id = FEATURE_ID
M.name = FEATURE_NAME
M.suffix = '.bdt'
M.probe = probe
M.decode = decode
M.encode = encode

return M
