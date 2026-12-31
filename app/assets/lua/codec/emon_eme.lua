-- EmonEngine `.eme` archive codec (Lua 5.4 port of kernel/brand/emonengine/eme).
--
-- Layout (all offsets are absolute file byte offsets):
--   "RREDATA " magic (8)
--   entry data region
--   40-byte stream key
--   count * 0x60 encrypted directory records
--   u32 count (little endian)
--
-- Directory records are encrypted with the same 40-byte key (eight passes
-- selected by key[1..8]). SubType 3 entries are scripts: a 12-byte encrypted
-- header (packed/part2) followed by an optional split LZSS body. Everything
-- else is preserved byte-for-byte through the data-gap spans, so a translation
-- that only touches script text re-emits the original archive exactly when no
-- unit changed.

local text = require('codec.text')

local M = {}

local MAGIC = 'RREDATA '
local MAGIC_SIZE = 8
local RECORD_SIZE = 0x60
local NAME_SIZE = 0x40
local KEY_SIZE = 40
local PASS_COUNT = 8
local SCRIPT_SUBTYPE = 3

local BOM = string.char(239, 187, 191)

local function u16(s, off)
  return (string.unpack('<I2', s, off + 1))
end

local function u32(s, off)
  return (string.unpack('<I4', s, off + 1))
end

local function i32(s, off)
  return (string.unpack('<i4', s, off + 1))
end

local function p16(value)
  return string.pack('<I2', value & 0xFFFF)
end

local function p32(value)
  return string.pack('<I4', value & 0xFFFFFFFF)
end

-- ───────────────────────────── cipher ─────────────────────────────

local function check_key(key)
  if type(key) ~= 'string' or #key ~= KEY_SIZE then
    error('eme: key must be exactly 40 bytes')
  end
  return key
end

local function xor_pass(buf, count, sub)
  local parts = {}
  for j = 0, count - 1 do
    parts[j + 1] = p32(u32(buf, j * 4) ~ sub)
  end
  if #buf > count * 4 then
    parts[#parts + 1] = buf:sub(count * 4 + 1)
  end
  return table.concat(parts)
end

local function chain_decrypt(buf, count, sub)
  local parts = {}
  local chain = sub
  for j = 0, count - 1 do
    local value = u32(buf, j * 4)
    parts[j + 1] = p32(value ~ chain)
    chain = value
  end
  if #buf > count * 4 then
    parts[#parts + 1] = buf:sub(count * 4 + 1)
  end
  return table.concat(parts)
end

local function chain_encrypt(buf, count, sub)
  local parts = {}
  local chain = sub
  for j = 0, count - 1 do
    local current = u32(buf, j * 4)
    local value = current ~ chain
    parts[j + 1] = p32(value)
    chain = value
  end
  if #buf > count * 4 then
    parts[#parts + 1] = buf:sub(count * 4 + 1)
  end
  return table.concat(parts)
end

local function shift_bits(value, sub)
  local shift = 0
  local result = 0
  for bit = 0, 31 do
    shift = (shift + sub) & 0xFFFFFFFF
    if ((value >> bit) & 1) ~= 0 then
      result = result | ((1 << (shift & 31)) & 0xFFFFFFFF)
    end
  end
  return result & 0xFFFFFFFF
end

local function unshift_bits(value, sub)
  local shift = 0
  local result = 0
  for bit = 0, 31 do
    shift = (shift + sub) & 0xFFFFFFFF
    if ((value >> (shift & 31)) & 1) ~= 0 then
      result = result | ((1 << bit) & 0xFFFFFFFF)
    end
  end
  return result & 0xFFFFFFFF
end

local function permute_pass(buf, count, sub)
  local parts = {}
  for j = 0, count - 1 do
    parts[j + 1] = p32(shift_bits(u32(buf, j * 4), sub))
  end
  if #buf > count * 4 then
    parts[#parts + 1] = buf:sub(count * 4 + 1)
  end
  return table.concat(parts)
end

local function unpermute_pass(buf, count, sub)
  local parts = {}
  for j = 0, count - 1 do
    parts[j + 1] = p32(unshift_bits(u32(buf, j * 4), sub))
  end
  if #buf > count * 4 then
    parts[#parts + 1] = buf:sub(count * 4 + 1)
  end
  return table.concat(parts)
end

local function shuffle_decrypt(buf, sub)
  local n = #buf
  if n == 0 then
    return buf
  end
  -- Go allocates a zero-filled table; positions skipped by a non-coprime
  -- stride keep the zero byte rather than becoming holes.
  local table_out = {}
  for i = 1, n do
    table_out[i] = '\0'
  end
  local pos = 0
  for i = 1, n do
    pos = (pos + sub) % n
    table_out[pos + 1] = buf:sub(i, i)
  end
  return table.concat(table_out)
end

local function shuffle_encrypt(buf, sub)
  local n = #buf
  if n == 0 then
    return buf
  end
  local table_out = {}
  for i = 1, n do
    table_out[i] = '\0'
  end
  local pos = 0
  for i = 1, n do
    pos = (pos + sub) % n
    table_out[i] = buf:sub(pos + 1, pos + 1)
  end
  return table.concat(table_out)
end

local function decrypt(buf, key)
  check_key(key)
  local count = #buf // 4
  for i = PASS_COUNT - 1, 0, -1 do
    local sub = u32(key, 8 + i * 4)
    local method = key:byte(i + 1)
    if method == 1 then
      buf = xor_pass(buf, count, sub)
    elseif method == 2 then
      buf = chain_decrypt(buf, count, sub)
    elseif method == 4 then
      buf = permute_pass(buf, count, sub)
    elseif method == 8 then
      buf = shuffle_decrypt(buf, sub)
    end
  end
  return buf
end

local function encrypt(buf, key)
  check_key(key)
  local count = #buf // 4
  for i = 0, PASS_COUNT - 1 do
    local sub = u32(key, 8 + i * 4)
    local method = key:byte(i + 1)
    if method == 1 then
      buf = xor_pass(buf, count, sub)
    elseif method == 2 then
      buf = chain_encrypt(buf, count, sub)
    elseif method == 4 then
      buf = unpermute_pass(buf, count, sub)
    elseif method == 8 then
      buf = shuffle_encrypt(buf, sub)
    end
  end
  return buf
end

-- ───────────────────────────── LZSS ─────────────────────────────

local MIN_MATCH = 3
local MAX_MATCH = 18

local function normalize_position(position, frame_size)
  return ((position % frame_size) + frame_size) % frame_size
end

local function lzss_decompress(input, output_size, frame_size, frame_init_pos)
  if output_size <= 0 or #input == 0 then
    return ''
  end
  if frame_size == 0 then
    local n = output_size
    if n > #input then
      n = #input
    end
    return input:sub(1, n)
  end

  local frame = {}
  for i = 0, frame_size - 1 do
    frame[i] = 0
  end
  local pos = normalize_position(frame_init_pos, frame_size)
  local output = {}
  local produced = 0
  local cursor = 0

  while cursor < #input and produced < output_size do
    local control = input:byte(cursor + 1)
    cursor = cursor + 1
    local bit = 1
    while bit ~= 0x100 and produced < output_size do
      if (control & bit) ~= 0 then
        if cursor >= #input then
          return table.concat(output)
        end
        local literal = input:byte(cursor + 1)
        cursor = cursor + 1
        frame[pos] = literal
        pos = pos + 1
        if pos == frame_size then
          pos = 0
        end
        output[#output + 1] = string.char(literal)
        produced = produced + 1
      else
        if cursor + 1 >= #input then
          return table.concat(output)
        end
        local lo = input:byte(cursor + 1)
        local hi = input:byte(cursor + 2)
        cursor = cursor + 2
        local offset = (lo | ((hi & 0xF0) << 4)) % frame_size
        local count = MIN_MATCH + (hi & 0x0F)
        local k = 0
        while k < count and produced < output_size do
          local value = frame[offset]
          offset = offset + 1
          if offset == frame_size then
            offset = 0
          end
          frame[pos] = value
          pos = pos + 1
          if pos == frame_size then
            pos = 0
          end
          output[#output + 1] = string.char(value)
          produced = produced + 1
          k = k + 1
        end
      end
      bit = bit << 1
    end
  end
  return table.concat(output)
end

local function find_match(frame, frame_size, input, cursor)
  local remaining = #input - cursor + 1
  if remaining < MIN_MATCH then
    return 0, 0
  end
  local first = input:byte(cursor)
  local max_length = remaining
  if max_length > MAX_MATCH then
    max_length = MAX_MATCH
  end
  local best_length = 0
  local best_offset = 0
  for candidate = 0, frame_size - 1 do
    if frame[candidate] == first then
      local match_length = 0
      while match_length < max_length
          and frame[(candidate + match_length) % frame_size] == input:byte(cursor + match_length) do
        match_length = match_length + 1
      end
      if match_length > best_length then
        best_length = match_length
        best_offset = candidate
        if best_length == MAX_MATCH then
          break
        end
      end
    end
  end
  return best_offset, best_length
end

local function lzss_compress(input, frame_size, frame_init_pos)
  if #input == 0 then
    return ''
  end
  if frame_size == 0 then
    return input
  end

  local frame = {}
  for i = 0, frame_size - 1 do
    frame[i] = 0
  end
  local pos = normalize_position(frame_init_pos, frame_size)
  local output = {}
  local cursor = 1

  while cursor <= #input do
    local control_pos = #output + 1
    output[control_pos] = string.char(0)
    local control = 0
    for bit = 0, 7 do
      if cursor > #input then
        break
      end
      local offset, length = find_match(frame, frame_size, input, cursor)
      if length >= MIN_MATCH then
        output[#output + 1] = string.char(offset & 0xFF)
        output[#output + 1] = string.char(((offset >> 4) & 0xF0) | (length - MIN_MATCH))
        local k = 0
        while k < length do
          local value = frame[offset]
          offset = offset + 1
          if offset == frame_size then
            offset = 0
          end
          frame[pos] = value
          pos = pos + 1
          if pos == frame_size then
            pos = 0
          end
          k = k + 1
        end
        cursor = cursor + length
      else
        control = control | (1 << bit)
        local literal = input:byte(cursor)
        output[#output + 1] = string.char(literal)
        frame[pos] = literal
        pos = pos + 1
        if pos == frame_size then
          pos = 0
        end
        cursor = cursor + 1
      end
    end
    output[control_pos] = string.char(control)
  end
  return table.concat(output)
end

-- ───────────────────────────── archive ─────────────────────────────

local function parse_archive(data)
  if type(data) ~= 'string' then
    error('eme: bytes must be a string')
  end
  if #data < MAGIC_SIZE + 4 then
    error('eme: archive too short')
  end
  if data:sub(1, MAGIC_SIZE) ~= MAGIC then
    error('eme: missing RREDATA magic')
  end

  local count = u32(data, #data - 4)
  local index_offset = #data - 4 - count * RECORD_SIZE
  if count <= 0 or index_offset - KEY_SIZE < 0 then
    error(string.format('eme: corrupt index (count=%d, idxOff=%d)', count, index_offset))
  end

  local key = data:sub(index_offset - KEY_SIZE + 1, index_offset)
  local raw_index = data:sub(index_offset + 1, index_offset + count * RECORD_SIZE)

  local entries = {}
  for i = 0, count - 1 do
    local block = decrypt(raw_index:sub(i * RECORD_SIZE + 1, (i + 1) * RECORD_SIZE), key)
    local name_end = block:find('\0', 1, true)
    if name_end == nil then
      name_end = NAME_SIZE + 1
    end
    if name_end == 1 then
      error(string.format('eme: empty entry name at index %d', i))
    end
    local raw_name = block:sub(1, name_end - 1)
    entries[i + 1] = {
      name = text.decode(raw_name, 'cp932'),
      raw_name = raw_name,
      frame_size = u16(block, 0x40),
      raw_pos = u16(block, 0x42),
      flags = u32(block, 0x44),
      subtype = i32(block, 0x48),
      size = u32(block, 0x4C),
      unpacked_size = u32(block, 0x50),
      offset = u32(block, 0x54),
      tail = block:sub(0x58 + 1, 0x60),
    }
  end

  return {
    key = key,
    entries = entries,
    count = count,
    data_end = index_offset - KEY_SIZE,
  }
end

local function frame_init_pos(entry)
  if entry.frame_size == 0 then
    return 0
  end
  return (entry.frame_size - entry.raw_pos) % entry.frame_size
end

local MAX_SCRIPT = 16 * 1024 * 1024

local function decode_script_body(raw, entry, part2, packed)
  if entry.unpacked_size > MAX_SCRIPT then
    error('eme: script exceeds the unpacked size limit')
  end
  if entry.frame_size == 0 then
    local out = raw
    if #out < entry.unpacked_size then
      out = out .. string.rep('\0', entry.unpacked_size - #out)
    elseif #out > entry.unpacked_size then
      out = out:sub(1, entry.unpacked_size)
    end
    return out
  end

  if part2 ~= 0 and part2 < entry.unpacked_size and packed <= #raw then
    local part1 = lzss_decompress(raw:sub(packed + 1), entry.unpacked_size - part2,
      entry.frame_size, frame_init_pos(entry))
    local part2_out = lzss_decompress(raw:sub(1, packed), part2,
      entry.frame_size, frame_init_pos(entry))
    return part1 .. part2_out
  end
  return lzss_decompress(raw, entry.unpacked_size, entry.frame_size, frame_init_pos(entry))
end

local function decode_script_text(script)
  if #script >= 3 and script:sub(1, 3) == BOM then
    return script:sub(4), 'utf8'
  end
  local encoding = text.detect(script)
  if encoding == nil or encoding == '' then
    encoding = 'cp932'
  end
  return script, encoding
end

local function summarize_eol(eols)
  local crlf = false
  local lf = false
  for i = 1, #eols do
    if eols[i] == 'crlf' then
      crlf = true
    elseif eols[i] == 'lf' then
      lf = true
    end
  end
  if crlf and lf then
    return 'mixed'
  elseif lf then
    return 'lf'
  end
  return 'crlf'
end

local function is_translatable(line)
  local i = 1
  local n = #line
  while i <= n and (line:byte(i) == 32 or line:byte(i) == 9) do
    i = i + 1
  end
  if i > n then
    return false
  end
  return line:byte(i) ~= 35 -- '#'
end

local function split_script_lines(value)
  local out = {}
  local n = #value
  local start = 1
  local i = 1
  while i <= n do
    local c = value:byte(i)
    if c == 10 or c == 13 then
      local body = value:sub(start, i - 1)
      local eol = 'lf'
      if c == 13 then
        eol = 'crlf'
        if i + 1 <= n and value:byte(i + 1) == 10 then
          i = i + 1
        end
      end
      out[#out + 1] = { body = body, eol = eol }
      start = i + 1
    end
    i = i + 1
  end
  -- Go appends the final segment whenever start (0-based) <= len(text); that
  -- includes an empty tail after a trailing newline.
  if start <= n + 1 then
    out[#out + 1] = { body = value:sub(start), eol = '' }
  end
  return out
end

local function script_header(data, key, entry)
  if entry.offset < 0 or entry.offset + 12 > #data or entry.size < 0 then
    error(string.format('eme: entry %q header out of range', entry.name))
  end
  local header = decrypt(data:sub(entry.offset + 1, entry.offset + 12), key)
  return u32(header, 0), u32(header, 4)
end

local function script_span(data, key, entry)
  local packed, part2 = script_header(data, key, entry)
  local total = 12 + entry.size
  if part2 ~= 0 and part2 < entry.unpacked_size then
    total = total + packed
  end
  if total < 0 or entry.offset + total > #data then
    return nil
  end
  return { total = total, packed = packed, part2 = part2 }
end

local function stored_script_text(data, key, entry)
  local span = script_span(data, key, entry)
  if span == nil then
    return nil
  end
  local raw = data:sub(entry.offset + 12 + 1, entry.offset + span.total)
  local script = decode_script_body(raw, entry, span.part2, span.packed)
  local payload, encoding = decode_script_text(script)
  return text.decode(payload, encoding)
end

-- ───────────────────────────── decode ─────────────────────────────

function M.decode(data, path, context)
  local parsed = parse_archive(data)
  local units = {}
  local entries = {}
  local original_by_id = {}
  local encoding_used = 'cp932'

  for i = 1, #parsed.entries do
    local entry = parsed.entries[i]
    local record = {
      name = entry.name,
      raw_name = entry.raw_name,
      frame_size = entry.frame_size,
      raw_pos = entry.raw_pos,
      flags = entry.flags,
      subtype = entry.subtype,
      size = entry.size,
      unpacked_size = entry.unpacked_size,
      offset = entry.offset,
      tail = entry.tail,
      script = entry.subtype == SCRIPT_SUBTYPE,
      ids = {},
      eols = {},
      trailing = '',
      eol = 'lf',
      encoding = '',
      original_text = '',
    }

    if record.script then
      if entry.offset + 12 + entry.size > #data then
        error(string.format('eme: script entry %q extends past archive', entry.name))
      end
      local packed, part2 = script_header(data, parsed.key, entry)
      local body_limit = entry.size
      if part2 ~= 0 and part2 < entry.unpacked_size then
        body_limit = entry.size + packed
      end
      if entry.offset + 12 + body_limit > #data then
        error(string.format('eme: script entry %q body extends past archive', entry.name))
      end
      local raw = data:sub(entry.offset + 12 + 1, entry.offset + 12 + body_limit)
      local script = decode_script_body(raw, entry, part2, packed)
      local payload, encoding = decode_script_text(script)
      local decoded = text.decode(payload, encoding)
      record.encoding = encoding
      record.original_text = decoded
      encoding_used = encoding

      local parts = split_script_lines(decoded)
      for index, part in ipairs(parts) do
        local id = entry.name .. '/' .. (index - 1)
        local kind = is_translatable(part.body) and 'text' or 'raw'
        units[#units + 1] = { id = id, kind = kind, text = part.body }
        record.ids[#record.ids + 1] = id
        record.eols[#record.eols + 1] = part.eol
        original_by_id[id] = part.body
      end
      record.trailing = record.eols[#record.eols] or ''
      record.eol = summarize_eol(record.eols)
    end

    entries[#entries + 1] = record
  end

  return {
    units = units,
    -- The EmonEngine archive as a whole is a CP932 format; individual script
    -- entries may carry a UTF-8 BOM, which is tracked per entry.
    encoding = 'cp932',
    _source = data,
    _key = parsed.key,
    _entries = entries,
    _original_by_id = original_by_id,
  }
end

-- ───────────────────────────── encode ─────────────────────────────

local function safe_encode(value, encoding)
  local ok, raw, err = pcall(text.encode, value, encoding)
  if not ok then
    return nil, tostring(raw)
  end
  if raw == nil then
    return nil, tostring(err or 'encode failed')
  end
  return raw, nil
end

local function encode_script_text(value, target)
  local wanted = text.canonical(target) or ''
  if wanted == 'utf8' then
    local raw, err = safe_encode(value, 'utf8')
    if raw == nil then
      error('eme: encode script text as utf8: ' .. err)
    end
    return BOM .. raw
  end
  local raw = safe_encode(value, 'cp932')
  if raw ~= nil then
    return raw
  end
  local fallback, err = safe_encode(value, 'utf8')
  if fallback == nil then
    error('eme: encode script text: ' .. err)
  end
  return BOM .. fallback
end

local function assemble_text(record, unit_text)
  local parts = {}
  local n = #record.ids
  for i = 1, n do
    local id = record.ids[i]
    local value = unit_text[id]
    if value == nil then
      error(string.format('eme: entry %q: missing unit %s', record.name, id))
    end
    parts[#parts + 1] = value
    local eol
    if i <= #record.eols then
      eol = record.eols[i]
    elseif i == n then
      eol = record.trailing
    else
      eol = record.eol or 'lf'
    end
    if eol == 'crlf' then
      parts[#parts + 1] = '\r\n'
    elseif eol == 'lf' then
      parts[#parts + 1] = '\n'
    elseif eol == '' then
      -- no terminator
    else
      error(string.format('eme: unknown eol %q', tostring(eol)))
    end
  end
  return table.concat(parts)
end

local function compute_spans(source, parsed, expected_count)
  local data_end = parsed.data_end
  if data_end < MAGIC_SIZE or data_end > #source then
    error(string.format('eme: corrupt source layout (data end %d)', data_end))
  end

  -- Go builds spans from the unique-name map, then sorts by offset.
  local unique = {}
  for _, entry in ipairs(parsed.entries) do
    if unique[entry.name] == nil then
      unique[entry.name] = entry
    end
  end
  local by_offset = {}
  for _, entry in pairs(unique) do
    by_offset[#by_offset + 1] = entry
  end
  table.sort(by_offset, function(a, b)
    return a.offset < b.offset
  end)

  local spans = {}
  for i, entry in ipairs(by_offset) do
    local finish = data_end
    if by_offset[i + 1] ~= nil then
      finish = by_offset[i + 1].offset
    end
    local span = finish - entry.offset
    if entry.offset < MAGIC_SIZE or span < 0 or entry.offset + span > #source then
      error(string.format('eme: entry %q: offset %d span %d out of range',
        entry.name, entry.offset, span))
    end
    spans[entry.name] = span
  end
  return spans
end

local function build_record(record, offset, key)
  local raw_name = record.raw_name or ''
  if #raw_name > NAME_SIZE then
    raw_name = raw_name:sub(1, NAME_SIZE)
  end
  local padding = string.rep('\0', NAME_SIZE - #raw_name)
  local tail = record.tail or ''
  if #tail > 8 then
    tail = tail:sub(1, 8)
  elseif #tail < 8 then
    tail = tail .. string.rep('\0', 8 - #tail)
  end
  local body = raw_name .. padding
    .. p16(record.frame_size)
    .. p16(record.raw_pos)
    .. p32(record.flags)
    .. p32(record.subtype)
    .. p32(record.size)
    .. p32(record.unpacked_size)
    .. p32(offset)
    .. tail
  return encrypt(body, key)
end

function M.encode(doc, target_encoding)
  if type(doc) ~= 'table' then
    error('eme: document must be a table')
  end
  local source = doc._source
  local key = doc._key
  local records = doc._entries
  if type(source) ~= 'string' then
    error('eme: missing source archive bytes')
  end
  if type(key) ~= 'string' or #key ~= KEY_SIZE then
    error('eme: missing source archive key')
  end
  if type(records) ~= 'table' then
    error('eme: missing entry table')
  end

  local parsed = parse_archive(source)
  if #records ~= parsed.count then
    error(string.format('eme: entry table covers %d of %d records', #records, parsed.count))
  end

  local source_by_name = {}
  for _, entry in ipairs(parsed.entries) do
    if source_by_name[entry.name] == nil then
      source_by_name[entry.name] = entry
    end
  end
  local covered = {}
  for _, record in ipairs(records) do
    covered[record.name] = true
  end
  for name in pairs(source_by_name) do
    if covered[name] == nil then
      error(string.format('eme: entry %q: entry table does not cover source archive', name))
    end
  end

  local unit_text = {}
  for _, unit in ipairs(doc.units or {}) do
    if type(unit) == 'table' and unit.id ~= nil then
      unit_text[unit.id] = unit.text
    end
  end

  local spans = compute_spans(source, parsed, #records)

  local current = {}
  local changed = false
  for _, record in ipairs(records) do
    if record.script then
      local assembled = assemble_text(record, unit_text)
      current[record.name] = assembled
      local stored = stored_script_text(source, key, source_by_name[record.name])
      if stored == nil or stored ~= assembled then
        changed = true
      end
    end
  end
  if not changed then
    return source
  end

  local blobs = {}
  local result_records = {}
  for _, record in ipairs(records) do
    local source_entry = source_by_name[record.name]
    if source_entry == nil then
      error(string.format('eme: entry %q: missing from source archive', record.name))
    end
    local blob
    local out_size = record.size
    local out_unpacked = record.unpacked_size
    if record.script then
      local assembled = current[record.name]
      local span = script_span(source, key, source_entry)
      local stored = span ~= nil and stored_script_text(source, key, source_entry) or nil
      if span ~= nil and stored == assembled then
        blob = source:sub(source_entry.offset + 1, source_entry.offset + span.total)
        out_size = source_entry.size
        out_unpacked = source_entry.unpacked_size
      else
        local raw_bytes = encode_script_text(assembled, target_encoding)
        local body = lzss_compress(raw_bytes, record.frame_size,
          frame_init_pos(record))
        blob = encrypt(string.rep('\0', 12), key) .. body
        out_size = #body
        out_unpacked = #raw_bytes
      end
    else
      local span = spans[record.name]
      if span == nil then
        error(string.format('eme: entry %q: no source span', record.name))
      end
      blob = source:sub(source_entry.offset + 1, source_entry.offset + span)
    end
    blobs[#blobs + 1] = blob
    result_records[#result_records + 1] = {
      raw_name = record.raw_name,
      frame_size = record.frame_size,
      raw_pos = record.raw_pos,
      flags = record.flags,
      subtype = record.subtype,
      size = out_size,
      unpacked_size = out_unpacked,
      tail = record.tail,
    }
  end

  local data_region = {}
  local data_length = 0
  local offsets = {}
  for i, blob in ipairs(blobs) do
    offsets[i] = data_length + MAGIC_SIZE
    data_region[#data_region + 1] = blob
    data_length = data_length + #blob
  end

  local index_parts = {}
  for i, record in ipairs(result_records) do
    index_parts[i] = build_record(record, offsets[i], key)
  end

  return MAGIC
    .. table.concat(data_region)
    .. key
    .. table.concat(index_parts)
    .. p32(#result_records)
end

function M.probe(path, bytes)
  if type(bytes) ~= 'string' or #bytes < MAGIC_SIZE + 4 then
    return nil
  end
  local lower = type(path) == 'string' and path:lower() or ''
  if lower ~= '' and lower:sub(-4) ~= '.eme' then
    return nil
  end
  if #bytes >= MAGIC_SIZE and bytes:sub(1, MAGIC_SIZE) == MAGIC then
    return 'eme'
  end
  return nil
end

M.id = 'emonengine.eme'
M.name = 'EmonEngine-Eme'
M.suffix = '.eme'

return M
