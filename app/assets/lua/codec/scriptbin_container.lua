-- Shared Bishop BSScript/BSXScript container implementation.
--
-- Mirrors kernel/brand/bishop/scriptbin/scriptbin.go:
--   * three header word counts (modern 42 / classic 37 / ancient 36)
--   * little-endian i32 header fields and 16-byte signatures
--   * optional whole-file XOR 0xFF obfuscation
--   * six parallel (list, block) string tables; labels use 8-byte entries
--   * per-string encoding escapes (a single-byte pool may hold UTF-8 bytes)
--
-- Lua 5.4 only: binary strings, string.pack/unpack and bitwise operators.
-- Every decoded pool is rebuilt and compared byte-for-byte with the original,
-- so a malformed container raises an error instead of producing a lossy
-- document that would later be written back.
--
-- All text conversion and encoding detection is delegated to `codec.text`,
-- which is the single source of truth for canonical names, unit sizes,
-- `legacy` detection and byte-stable decode/encode.

local text = require('codec.text')

local M = {}

local TABLE_NAMES = { 'labels', 'names', 'variables', 'properties', 'characters', 'messages' }
local TABLE_KINDS = { 'label', 'name', 'variable', 'property', 'character', 'message' }

local MIN_HEADER = 0x94
local SIGNATURE_SIZE = 16

local CLASSIC_PREFIX = 'BSScript Rev.'
local MODERN_PREFIX = 'BSXScript'
local ANCIENT_NAME = 'BSScript'

local LAYOUTS = {
  modern = {
    kind = 'modern',
    code_field = 0x2C,
    groups = { 0x38, 0x48, 0x58, 0x68, 0x88, 0x98 },
    header_end = 0xA8,
    words = 42,
  },
  classic = {
    kind = 'classic',
    code_field = 0x28,
    groups = { 0x34, 0x44, 0x54, 0x64, 0x74, 0x84 },
    header_end = 0x94,
    words = 37,
  },
  ancient = {
    kind = 'ancient',
    code_field = 0x24,
    groups = { 0x30, 0x40, 0x50, 0x60, 0x70, 0x80 },
    header_end = 0x90,
    words = 36,
  },
}

-- ───────────────────────── encoding helpers ─────────────────────────

local function canonical(enc)
  return text.canonical(enc) or ''
end

local function unit_size(enc)
  return text.unit_size(enc)
end

local function has_high_byte(value)
  local n = #value
  for i = 1, n do
    if value:byte(i) >= 0x80 then
      return true
    end
  end
  return false
end

-- text.encode is documented as returning nil,error; both that and a thrown
-- error are tolerated. Callers only care about a byte string or nil.
local function safe_encode(value, enc)
  local ok, raw = pcall(text.encode, value, enc)
  if not ok or raw == nil then
    return nil
  end
  return raw
end

local function safe_decode(raw, enc)
  return text.decode(raw, enc)
end

-- Go textcodec.DetectLegacy. `codec.text.legacy` returns 'utf8' exactly when
-- Go's IsUTF8Block would (at least one high-byte run, all runs valid UTF-8),
-- so the shared detector is used both for table encodings and for modern
-- blocks that are not UTF-16LE.
local function detect_legacy(block)
  return canonical(text.legacy(block))
end

local function is_utf8_block(block)
  return detect_legacy(block) == 'utf8'
end

-- ───────────────────────── little-endian words ─────────────────────────

local function read_i32(data, off)
  if type(data) ~= 'string' or off < 0 or off + 4 > #data then
    return 0
  end
  return (string.unpack('<i4', data, off + 1))
end

local function pack_i32(value)
  if type(value) ~= 'number' or value ~= value then
    value = 0
  else
    value = math.floor(value)
  end
  return string.pack('<I4', value & 0xFFFFFFFF)
end

local function align16(n)
  return (n + 15) & ~15
end

local function has_prefix(value, prefix)
  return #value >= #prefix and value:sub(1, #prefix) == prefix
end

-- ───────────────────────── XOR obfuscation ─────────────────────────

-- XOR every byte with 0xFF (Go core.NegateBytes). A 256-entry cache keeps the
-- inner loop to one table lookup; multi-megabyte scripts are common.
local NEGATED_BYTE = {}
for b = 0, 255 do
  NEGATED_BYTE[b] = string.char(b ~ 0xFF)
end

local function negate_bytes(value)
  local parts = {}
  local n = #value
  local i = 1
  while i <= n do
    local last = math.min(n, i + 1023)
    local chunk = {}
    local k = 1
    for j = i, last do
      chunk[k] = NEGATED_BYTE[value:byte(j)]
      k = k + 1
    end
    parts[#parts + 1] = table.concat(chunk)
    i = last + 1
  end
  return table.concat(parts)
end

-- ───────────────────────── signatures ─────────────────────────

local function version_digits(header, start)
  local parts = {}
  for i = start, SIGNATURE_SIZE - 1 do
    local c = header:byte(i + 1)
    if c == 0 then
      break
    end
    if (c >= 0x30 and c <= 0x39) or c == 0x2E then
      parts[#parts + 1] = string.char(c)
    end
  end
  return table.concat(parts)
end

function M.detect_signature(data)
  if type(data) ~= 'string' or #data < SIGNATURE_SIZE then
    return nil
  end
  local header = data:sub(1, SIGNATURE_SIZE)
  if has_prefix(header, CLASSIC_PREFIX) then
    return CLASSIC_PREFIX .. version_digits(header, #CLASSIC_PREFIX)
  end
  if has_prefix(header, MODERN_PREFIX) then
    return MODERN_PREFIX .. ' ' .. version_digits(header, #MODERN_PREFIX)
  end
  if has_prefix(header, ANCIENT_NAME) then
    return ANCIENT_NAME
  end
  return nil
end

-- Signature in plain or XOR-obfuscated form; second result reports negation.
function M.detect_signature_any(data)
  if type(data) ~= 'string' then
    return nil, false
  end
  local signature = M.detect_signature(data)
  if signature ~= nil then
    return signature, false
  end
  if #data >= SIGNATURE_SIZE then
    local negated = M.detect_signature(negate_bytes(data:sub(1, SIGNATURE_SIZE)))
    if negated ~= nil then
      return negated, true
    end
  end
  return nil, false
end

function M.preferred_kind(signature)
  if has_prefix(signature, ANCIENT_NAME) then
    if has_prefix(signature, CLASSIC_PREFIX) then
      return 'classic'
    end
    return 'ancient'
  end
  if has_prefix(signature, MODERN_PREFIX) then
    if signature:find(' 3.', 1, true) ~= nil then
      return 'modern'
    end
    return 'classic'
  end
  return 'modern'
end

function M.layout_of(kind)
  return LAYOUTS[kind] or LAYOUTS.classic
end

function M.layout_for_words(words)
  for _, kind in ipairs({ 'modern', 'classic', 'ancient' }) do
    if LAYOUTS[kind].words == words then
      return LAYOUTS[kind]
    end
  end
  return nil
end

-- ───────────────────────── layout selection ─────────────────────────

local function table_valid(data, list_off, list_size, block_off, block_size)
  if list_off == 0 and list_size == 0 and block_off == 0 and block_size == 0 then
    return true
  end
  if list_off < MIN_HEADER or list_off >= #data then
    return false
  end
  if block_off < MIN_HEADER or block_off >= #data then
    return false
  end
  if list_size == 0 or block_size == 0 then
    return true
  end
  if list_size < 0 or block_size < 0 then
    return false
  end
  return list_off + list_size <= #data
end

local function try_layout(data, layout)
  if #data < layout.code_field + 8 or #data < MIN_HEADER then
    return false
  end
  local code_off = read_i32(data, layout.code_field)
  local code_size = read_i32(data, layout.code_field + 4)
  if code_off < MIN_HEADER or code_size <= 0 or code_off + code_size > #data then
    return false
  end
  for g = 1, 6 do
    local base = layout.groups[g]
    if base + 16 > #data then
      return false
    end
    if not table_valid(
        data,
        read_i32(data, base),
        read_i32(data, base + 4),
        read_i32(data, base + 8),
        read_i32(data, base + 12)
      ) then
      return false
    end
  end
  return true
end

local function select_layout(data, signature)
  local preferred = M.preferred_kind(signature)
  if try_layout(data, LAYOUTS[preferred]) then
    return LAYOUTS[preferred]
  end
  for _, kind in ipairs({ 'modern', 'classic', 'ancient' }) do
    if kind ~= preferred and try_layout(data, LAYOUTS[kind]) then
      return LAYOUTS[kind]
    end
  end
  return nil
end

local function table_encoding(signature, block)
  if has_prefix(signature, MODERN_PREFIX) then
    if is_utf8_block(block) then
      return 'utf8'
    end
    return 'utf16le'
  end
  return detect_legacy(block)
end

-- ───────────────────────── table decoding ─────────────────────────

local function find_terminator(block, off, unit)
  if unit == 2 then
    local pos = off
    while pos + 1 < #block do
      if block:byte(pos + 1) == 0 and block:byte(pos + 2) == 0 then
        return pos
      end
      pos = pos + 2
    end
    return #block
  end
  local stop = off
  while stop < #block and block:byte(stop + 1) ~= 0 do
    stop = stop + 1
  end
  return stop
end

local function build_pool(texts, override, enc)
  local unit = unit_size(enc)
  local terminator = unit == 2 and '\0\0' or '\0'
  local parts = {}
  local length = 0
  local rels = {}
  for i = 1, #texts do
    local used = enc
    if override and override[i] and unit == 1 then
      used = 'utf8'
    end
    local raw = safe_encode(texts[i], used) or ''
    if unit == 2 then
      rels[i] = length // 2
    else
      rels[i] = length
    end
    parts[#parts + 1] = raw
    length = length + #raw
    parts[#parts + 1] = terminator
    length = length + #terminator
  end
  return table.concat(parts), rels
end

local function decode_single(raw, table_enc)
  if has_high_byte(raw) and text.is_valid_utf8(raw) then
    return safe_decode(raw, 'utf8'), 'utf8'
  end
  local decoded = safe_decode(raw, table_enc)
  local back = safe_encode(decoded, table_enc)
  if back ~= nil and back == raw then
    return decoded, table_enc
  end
  for _, enc in ipairs({ 'cp932', 'gbk' }) do
    if canonical(enc) ~= canonical(table_enc) then
      local candidate = safe_decode(raw, enc)
      local roundtrip = safe_encode(candidate, enc)
      if roundtrip ~= nil and roundtrip == raw then
        return candidate, enc
      end
    end
  end
  if text.is_valid_utf8(raw) then
    return safe_decode(raw, 'utf8'), 'utf8'
  end
  error(string.format('scriptbin: undecodable %d bytes', #raw))
end

local function decode_table(data, list_off, list_size, block_off, block_size, is_label, enc)
  local table_data = {
    present = false,
    encoding = enc or '',
    list_offset = list_off,
    list_size = list_size,
    block_offset = block_off,
    block_size = block_size,
    count = 0,
    texts = {},
    utf8_override = {},
    label_code = nil,
    ids = {},
  }
  if list_off == 0 or block_off == 0 or list_size <= 0 or block_size <= 0 then
    return table_data
  end
  local stride = is_label and 8 or 4
  local count = list_size // stride
  if count <= 0 then
    return table_data
  end
  if block_off < 1 or block_off + block_size > #data then
    error('scriptbin: table block out of range')
  end
  local block = data:sub(block_off + 1, block_off + block_size)
  local unit = unit_size(enc)

  table_data.present = true
  table_data.count = count
  if is_label then
    table_data.label_code = {}
  end

  local rels = {}
  for i = 1, count do
    if is_label then
      table_data.label_code[i] = read_i32(data, list_off + (i - 1) * 8)
      rels[i] = read_i32(data, list_off + (i - 1) * 8 + 4)
    else
      rels[i] = read_i32(data, list_off + (i - 1) * 4)
    end
    if rels[i] < 0 or rels[i] * unit > #block then
      error(string.format('scriptbin: table offset %d out of range', rels[i]))
    end
    local off = rels[i] * unit
    local stop = find_terminator(block, off, unit)
    local raw = block:sub(off + 1, stop)
    if unit == 2 then
      local decoded = safe_decode(raw, 'utf16le')
      local roundtrip = safe_encode(decoded, 'utf16le')
      if roundtrip == nil or roundtrip ~= raw then
        error(string.format('scriptbin: utf16 string %d does not roundtrip', i - 1))
      end
      table_data.texts[i] = decoded
      table_data.utf8_override[i] = false
    else
      local decoded, used = decode_single(raw, enc)
      table_data.texts[i] = decoded
      table_data.utf8_override[i] = canonical(used) ~= canonical(enc)
    end
  end

  local rebuilt, rebuilt_rels = build_pool(table_data.texts, table_data.utf8_override, enc)
  if #rebuilt ~= #block then
    error(string.format('scriptbin: rebuilt pool size %d != %d', #rebuilt, #block))
  end
  if rebuilt ~= block then
    local diff = 1
    while diff <= #block and rebuilt:byte(diff) == block:byte(diff) do
      diff = diff + 1
    end
    error(string.format('scriptbin: rebuilt pool differs at byte %d', diff - 1))
  end
  for i = 1, count do
    if rebuilt_rels[i] ~= rels[i] then
      error(string.format('scriptbin: rebuilt offset %d != %d at index %d', rebuilt_rels[i], rels[i], i - 1))
    end
  end
  return table_data
end

-- ───────────────────────── container decode / encode ─────────────────────────

function M.decode(data)
  if type(data) ~= 'string' then
    error('scriptbin: bytes must be a string')
  end
  if #data < MIN_HEADER then
    error('scriptbin: file too small')
  end

  local raw = data
  local negated = false
  local signature = M.detect_signature(raw)
  if signature == nil then
    raw = negate_bytes(data)
    signature = M.detect_signature(raw)
    if signature == nil then
      error('scriptbin: missing script signature')
    end
    negated = true
  end

  local layout = select_layout(raw, signature)
  if layout == nil then
    error(string.format('scriptbin: unsupported layout for %q', signature))
  end

  local header = {}
  for i = 1, layout.words do
    header[i] = read_i32(raw, (i - 1) * 4)
  end

  local code_off = read_i32(raw, layout.code_field)
  local code_size = read_i32(raw, layout.code_field + 4)
  local code = raw:sub(code_off + 1, code_off + code_size)
  local sys_data = ''
  if code_off > layout.header_end then
    sys_data = raw:sub(layout.header_end + 1, code_off)
  end

  local tables = {}
  local unit_start = 1
  local extent = math.max(layout.header_end, code_off + code_size)
  for i = 1, 6 do
    local base = layout.groups[i]
    local list_off = read_i32(raw, base)
    local list_size = read_i32(raw, base + 4)
    local block_off = read_i32(raw, base + 8)
    local block_size = read_i32(raw, base + 12)
    local enc = ''
    if list_off ~= 0 and block_off ~= 0 and list_size > 0 and block_size > 0 then
      if block_off < 1 or block_off + block_size > #raw then
        error(string.format('scriptbin: %s block out of range', TABLE_NAMES[i]))
      end
      enc = table_encoding(signature, raw:sub(block_off + 1, block_off + block_size))
    end
    local table_data = decode_table(raw, list_off, list_size, block_off, block_size, i == 1, enc)
    table_data.index = i
    table_data.name = TABLE_NAMES[i]
    table_data.kind = TABLE_KINDS[i]
    table_data.unit_start = unit_start
    for j = 1, table_data.count do
      table_data.ids[j] = TABLE_NAMES[i] .. '/' .. (j - 1)
    end
    unit_start = unit_start + table_data.count
    if table_data.present then
      extent = math.max(extent,
        table_data.list_offset + table_data.list_size,
        table_data.block_offset + table_data.block_size)
    end
    tables[i] = table_data
  end

  local trailing = ''
  if extent < #raw then
    trailing = raw:sub(extent + 1)
  end

  return {
    raw = data,
    negated = negated,
    signature = signature,
    kind = layout.kind,
    layout = layout,
    header = header,
    sys_data = sys_data,
    code = code,
    tables = tables,
    trailing = trailing,
  }
end

function M.to_document(container, options)
  options = options or {}
  local doc = {
    feature = options.feature or '',
    format = container.signature,
    version = options.version or '',
    encoding = '',
    units = {},
    _scriptbin = container,
  }
  local original_by_id = {}
  local original_order = {}
  for i = 1, 6 do
    local t = container.tables[i]
    for j = 1, t.count do
      -- Keep units to the public { id, kind, text } shape. The original text
      -- is captured in doc._originals so a later encode can detect changes
      -- without exposing a transport-visible field.
      local unit = { id = t.ids[j], kind = t.kind, text = t.texts[j] }
      doc.units[#doc.units + 1] = unit
      original_by_id[unit.id] = unit.text
      original_order[#original_order + 1] = unit.id
    end
    if i == 6 and t.present then
      doc.encoding = t.encoding
    end
  end
  doc._original_by_id = original_by_id
  doc._original_order = original_order
  doc._originals = original_by_id
  return doc
end

function M.encode(container)
  local layout = container.layout
  if type(layout) ~= 'table' then
    error('scriptbin: container has no layout')
  end
  local header = {}
  for i = 1, #container.header do
    header[i] = container.header[i]
  end
  if #header ~= layout.words then
    error(string.format('scriptbin: bad header length %d', #header))
  end

  local head_parts = {}
  for i = 1, #header do
    head_parts[i] = pack_i32(header[i])
  end
  local head_length = #header * 4

  local body = {}
  local length = head_length
  local function append(value)
    body[#body + 1] = value
    length = length + #value
  end
  local function pad_to(target)
    if length < target then
      body[#body + 1] = string.rep('\0', target - length)
      length = target
    end
  end

  append(container.sys_data or '')
  local code_off = align16(length)
  pad_to(code_off)
  append(container.code or '')
  local code_index = layout.code_field // 4 + 1
  header[code_index] = code_off
  header[code_index + 1] = #(container.code or '')

  for i = 1, 6 do
    local t = container.tables[i]
    if t and t.present then
      local unit = unit_size(t.encoding)
      local terminator = unit == 2 and '\0\0' or '\0'
      local pool = {}
      local pool_length = 0
      local rels = {}
      for j = 1, t.count do
        local used = t.encoding
        if t.utf8_override and t.utf8_override[j] and unit == 1 then
          used = 'utf8'
        end
        local raw = safe_encode(t.texts[j], used)
        if raw == nil and unit == 1 and canonical(used) ~= 'utf8' then
          raw = safe_encode(t.texts[j], 'utf8')
          if raw ~= nil then
            t.utf8_override = t.utf8_override or {}
            t.utf8_override[j] = true
          end
        end
        if raw == nil then
          error(string.format('scriptbin: %s/%d: cannot encode as %s', TABLE_NAMES[i], j - 1, used))
        end
        if unit == 2 then
          rels[j] = pool_length // 2
        else
          rels[j] = pool_length
        end
        pool[#pool + 1] = raw
        pool_length = pool_length + #raw
        pool[#pool + 1] = terminator
        pool_length = pool_length + #terminator
      end

      local stride = i == 1 and 8 or 4
      local list_size = t.count * stride
      local list_off = align16(length)
      pad_to(list_off)
      for j = 1, t.count do
        if i == 1 then
          local code = t.label_code and t.label_code[j] or 0
          append(pack_i32(code) .. pack_i32(rels[j]))
        else
          append(pack_i32(rels[j]))
        end
      end
      local block_off = align16(length)
      pad_to(block_off)
      append(table.concat(pool))

      local base = layout.groups[i] // 4 + 1
      header[base] = list_off
      header[base + 1] = list_size
      header[base + 2] = block_off
      header[base + 3] = pool_length
    end
  end

  -- Go's Encoder ends at the last table pool; unknown trailing bytes are not
  -- re-emitted. An untouched document never reaches this path (to_document
  -- keeps parsed.raw and the entry returns it verbatim), so this only applies
  -- to genuine rebuilds.
  local final_parts = {}
  for i = 1, #header do
    final_parts[i] = pack_i32(header[i])
  end
  local out = table.concat(final_parts) .. table.concat(body)
  if container.negated then
    out = negate_bytes(out)
  end
  return out
end

M.TABLE_NAMES = TABLE_NAMES
M.TABLE_KINDS = TABLE_KINDS
M.MIN_HEADER = MIN_HEADER
M.signature_size = SIGNATURE_SIZE
M.negate = negate_bytes
M.unit_size = unit_size
M.canonical = canonical

return M
