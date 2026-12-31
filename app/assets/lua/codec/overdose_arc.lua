-- Over-Dose Moon `script.arc` archive codec (Lua 5.4 port of
-- kernel/brand/overdose/arc).
--
-- Container:
--   0x00 48-byte header (encrypted; stream seed = total file size)
--   0x30 compressed index (encrypted; stream seed = file size, start index 0x30)
--   entry data region (offsets are relative to the data region)
--
-- Three layers of encryption each keyed by a size:
--   * header + index use GenKeyTable(file_size)
--   * each entry body uses GenKeyTable(entry_size)
--   * ASB sub-containers inside bodies use the ASB dword mask
--
-- The 256-dword key table is the AZSystem ISAAC-64 keystream. It uses the
-- stream cipher
--
--   byte ^= rol32(table[global_index & 0xff] ~ 0x1000193,
--                 (global_index >> 8) & 31) & 0xff
--
-- Non-ASB entries are kept as their stored (already encrypted) bytes so the
-- encoder copies them verbatim. The index is rebuilt only in its offset/size
-- fields; checksums and names are preserved as-is.

local text = require('codec.text')
local asb = require('codec.overdose_asb')

local M = {}

local HEADER_SIZE = 0x30
local INDEX_ENTRY = 48
local NAME_SIZE = 0x20
local MAGIC = 'ARC\0'
local INIT_KEY = 0x9E370001
local KEY_STREAM_MAGIC = 0x1000193
local MAX_ENTRIES = 1 << 20
local MAX_INFLATE = 512 * 1024 * 1024

local function u32(s, off)
  return (string.unpack('<I4', s, off + 1))
end

local function p32(value)
  return string.pack('<I4', value & 0xFFFFFFFF)
end

local function rol32(value, bits)
  bits = bits & 31
  if bits == 0 then
    return value & 0xFFFFFFFF
  end
  return ((value << bits) | (value >> (32 - bits))) & 0xFFFFFFFF
end

-- ───────────────────────────── ISAAC-64 key stream ─────────────────────────────
--
-- This reproduces the AZSystem Isaac64Cipher exactly: 32-bit entropy words
-- seeded with `size ^ 0x9E370001`, the standard ISAAC mix rounds, then a
-- descending read of 256 output qwords. Only the low^high dword of each output
-- becomes a table entry, matching the original 0x40BE4B expansion consumer.

local function mask32(value)
  return value & 0xFFFFFFFF
end

local function mix(st)
  local a, b, c, d, e, f, g, h = st.a, st.b, st.c, st.d, st.e, st.f, st.g, st.h
  a = a - e
  f = f ~ (h >> 9)
  h = h + a
  b = b - f
  g = g ~ (a << 9)
  a = a + b
  c = c - g
  h = h ~ (b >> 23)
  b = b + c
  d = d - h
  a = a ~ (c << 15)
  c = c + d
  e = e - a
  b = b ~ (d >> 14)
  d = d + e
  f = f - b
  c = c ~ (e << 20)
  e = e + f
  g = g - c
  d = d ~ (f >> 17)
  f = f + g
  h = h - d
  e = e ~ (g << 14)
  g = g + h
  st.a, st.b, st.c, st.d, st.e, st.f, st.g, st.h = a, b, c, d, e, f, g, h
end

local function rng_step(ctx, mix_value, m, m2, r)
  local x = ctx.state[m]
  ctx.st.aa = mix_value + ctx.state[m2]
  local y = ctx.state[(x >> 3) & 0xFF] + ctx.st.aa + ctx.st.bb
  ctx.state[m] = y
  ctx.st.bb = ctx.state[(y >> 11) & 0xFF] + x
  ctx.entropy[r] = ctx.st.bb
  return m + 1, m2 + 1, r + 1
end

local function shuffle(ctx)
  local m1 = 0
  local r = 0
  ctx.st.cc = ctx.st.cc + 1
  ctx.st.bb = ctx.st.bb + ctx.st.cc
  local mend = 128
  local m2 = 128
  while m1 < mend do
    local aa = ctx.st.aa
    m1, m2, r = rng_step(ctx, ~(aa ~ (aa << 21)), m1, m2, r)
    aa = ctx.st.aa
    m1, m2, r = rng_step(ctx, aa ~ (aa >> 5), m1, m2, r)
    aa = ctx.st.aa
    m1, m2, r = rng_step(ctx, aa ~ (aa << 12), m1, m2, r)
    aa = ctx.st.aa
    m1, m2, r = rng_step(ctx, aa ~ (aa >> 33), m1, m2, r)
  end
  m2 = 0
  while m2 < mend do
    local aa = ctx.st.aa
    m1, m2, r = rng_step(ctx, ~(aa ~ (aa << 21)), m1, m2, r)
    aa = ctx.st.aa
    m1, m2, r = rng_step(ctx, aa ~ (aa >> 5), m1, m2, r)
    aa = ctx.st.aa
    m1, m2, r = rng_step(ctx, aa ~ (aa << 12), m1, m2, r)
    aa = ctx.st.aa
    m1, m2, r = rng_step(ctx, aa ~ (aa >> 33), m1, m2, r)
  end
end

local function new_isaac(seed)
  seed = seed & 0xFFFFFFFF
  local word = {}
  word[0] = seed ~ INIT_KEY
  for i = 1, 511 do
    local prev = word[i - 1]
    local mixed = prev ~ (prev >> 30)
    word[i] = mask32(i - mask32(mixed * 0x61C88647))
  end

  local entropy = {}
  for i = 0, 255 do
    entropy[i] = word[2 * i] | (word[2 * i + 1] << 32)
  end
  local state = {}
  for i = 0, 255 do
    state[i] = 0
  end

  -- Initial mix state is the AZSystem constant 0x9E3779B97F4A7C13
  -- (kernel/brand/overdose/arc/key.go:165-166). Using the more common
  -- 0x...15 golden-ratio constant yields a key table that matches none of
  -- the reference vectors, so it must not be "corrected".
  local INIT_STATE = 0x9E3779B97F4A7C13
  local st = {
    aa = 0,
    bb = 0,
    cc = 0,
    a = INIT_STATE,
    b = INIT_STATE,
    c = INIT_STATE,
    d = INIT_STATE,
    e = INIT_STATE,
    f = INIT_STATE,
    g = INIT_STATE,
    h = INIT_STATE,
  }

  for _ = 1, 4 do
    mix(st)
  end

  for i = 0, 255, 8 do
    st.a = st.a + entropy[i]
    st.b = st.b + entropy[i + 1]
    st.c = st.c + entropy[i + 2]
    st.d = st.d + entropy[i + 3]
    st.e = st.e + entropy[i + 4]
    st.f = st.f + entropy[i + 5]
    st.g = st.g + entropy[i + 6]
    st.h = st.h + entropy[i + 7]
    mix(st)
    state[i] = st.a
    state[i + 1] = st.b
    state[i + 2] = st.c
    state[i + 3] = st.d
    state[i + 4] = st.e
    state[i + 5] = st.f
    state[i + 6] = st.g
    state[i + 7] = st.h
  end

  for i = 0, 255, 8 do
    st.a = st.a + state[i]
    st.b = st.b + state[i + 1]
    st.c = st.c + state[i + 2]
    st.d = st.d + state[i + 3]
    st.e = st.e + state[i + 4]
    st.f = st.f + state[i + 5]
    st.g = st.g + state[i + 6]
    st.h = st.h + state[i + 7]
    mix(st)
    state[i] = st.a
    state[i + 1] = st.b
    state[i + 2] = st.c
    state[i + 3] = st.d
    state[i + 4] = st.e
    state[i + 5] = st.f
    state[i + 6] = st.g
    state[i + 7] = st.h
  end

  local ctx = { entropy = entropy, state = state, st = st, count = 0x100 }
  shuffle(ctx)
  ctx.count = 0x100
  return ctx
end

local function rand32(ctx)
  local current = ctx.count
  ctx.count = current - 1
  if current == 0 then
    shuffle(ctx)
    ctx.count = 0xFF
  end
  local value = ctx.entropy[ctx.count]
  return ((value >> 32) ~ (value & 0xFFFFFFFF)) & 0xFFFFFFFF
end

local function key_table(seed)
  local ctx = new_isaac(seed)
  local table_out = {}
  for i = 1, 256 do
    table_out[i] = rand32(ctx)
  end
  return table_out
end

local function decrypt(data, table_in, start)
  local parts = {}
  local n = #data
  for i = 1, n do
    local index = start + i - 1
    local k = table_in[(index & 0xFF) + 1] ~ KEY_STREAM_MAGIC
    k = rol32(k, (index >> 8) & 31)
    parts[i] = string.char(data:byte(i) ~ (k & 0xFF))
  end
  return table.concat(parts)
end

-- The stream cipher is a symmetric XOR, so encrypt == decrypt.
local encrypt = decrypt

-- ───────────────────────────── inflate / deflate ─────────────────────────────

local function inflate(zlib_bytes)
  if type(host) ~= 'table' or type(host.inflate) ~= 'function' then
    error('arc: host.inflate is unavailable')
  end
  local out, err = host.inflate(zlib_bytes)
  if out == nil then
    error('arc: zlib inflate failed: ' .. tostring(err))
  end
  if #out > MAX_INFLATE then
    error('arc: inflated index exceeds the size limit')
  end
  return out
end

local function deflate(plain)
  if type(host) ~= 'table' or type(host.deflate) ~= 'function' then
    error('arc: host.deflate is unavailable')
  end
  local out, err = host.deflate(plain)
  if out == nil then
    error('arc: zlib deflate failed: ' .. tostring(err))
  end
  return out
end

-- ───────────────────────────── index ─────────────────────────────

local function parse_header(raw)
  if type(raw) ~= 'string' or #raw < HEADER_SIZE + 4 then
    error('arc: file too short')
  end
  local size = #raw & 0xFFFFFFFF
  local table_in = key_table(size)
  local header = decrypt(raw:sub(1, HEADER_SIZE), table_in, 0)
  if header:sub(1, 4) ~= MAGIC then
    error('arc: missing ARC magic')
  end
  local count = u32(header, 8)
  local index_size = u32(header, 12)
  if count > MAX_ENTRIES then
    error(string.format('arc: entry count %d too large', count))
  end
  if HEADER_SIZE + index_size > #raw then
    error('arc: index out of range')
  end
  return {
    header = header,
    count = count,
    index_size = index_size,
    table = table_in,
  }
end

local function parse_index(header_info, raw)
  local index_size = header_info.index_size
  local plain_index = decrypt(raw:sub(HEADER_SIZE + 1, HEADER_SIZE + index_size),
    header_info.table, HEADER_SIZE)
  local index = inflate(plain_index)
  local count = header_info.count
  if #index ~= count * INDEX_ENTRY then
    error(string.format('arc: index length %d does not match %d entries', #index, count))
  end
  local entries = {}
  for i = 0, count - 1 do
    local base = i * INDEX_ENTRY
    local name_bytes = index:sub(base + 16 + 1, base + 16 + NAME_SIZE)
    local stop = name_bytes:find('\0', 1, true)
    if stop ~= nil then
      name_bytes = name_bytes:sub(1, stop - 1)
    end
    entries[i + 1] = {
      offset = u32(index, base),
      size = u32(index, base + 4),
      h1 = u32(index, base + 8),
      h2 = u32(index, base + 12),
      name = text.decode(name_bytes, 'cp932'),
      name_bytes = name_bytes,
      record = base,
    }
  end
  return { index = index, entries = entries, count = count }
end

local function data_start(info)
  return HEADER_SIZE + info.index_size
end

local function parse_archive(raw)
  local header_info = parse_header(raw)
  local parsed = parse_index(header_info, raw)
  return {
    header = header_info.header,
    count = parsed.count,
    index = parsed.index,
    entries = parsed.entries,
    data = raw,
    data_start = data_start(header_info),
  }
end

-- ───────────────────────────── entry payload ─────────────────────────────

local function stored_bytes(archive, entry_index)
  local entry = archive.entries[entry_index]
  local start = archive.data_start + entry.offset
  local stop = start + entry.size
  if start < archive.data_start or stop > #archive.data or stop < start then
    error(string.format('arc: entry %q offset out of range', entry.name))
  end
  return archive.data:sub(start + 1, stop)
end

local function entry_payload(archive, entry_index)
  local entry = archive.entries[entry_index]
  local stored = stored_bytes(archive, entry_index)
  local plain = decrypt(stored, key_table(entry.size & 0xFFFFFFFF), 0)
  local inflate_fn = type(host) == 'table' and type(host.inflate) == 'function'
    and host.inflate or nil
  -- Only 0x78-leading bodies are *attempted* as zlib: many stored binaries also
  -- start with 0x78, and a failed inflate must fall back to the plain bytes.
  if #plain > 0 and plain:byte(1) == 0x78 and inflate_fn ~= nil then
    local ok, inflated = pcall(inflate_fn, plain)
    if ok and inflated ~= nil then
      return { plain = inflated, stored = stored, compressed = true }
    end
  end
  return { plain = plain, stored = stored, compressed = false }
end

-- ───────────────────────────── decode ─────────────────────────────

local function ends_with(name, suffix)
  return #name >= #suffix and name:sub(#name - #suffix + 1) == suffix
end

function M.decode(bytes, path, context)
  local archive = parse_archive(bytes)

  local units = {}
  local sections = {}

  for i = 1, archive.count do
    local entry = archive.entries[i]
    local section = {
      name = entry.name,
      name_bytes = entry.name_bytes,
      record = entry.record,
      offset = entry.offset,
      size = entry.size,
      encoding = 'raw',
      stored = stored_bytes(archive, i),
      sub = nil,
    }

    if ends_with(entry.name:lower(), '.asb') then
      local payload = entry_payload(archive, i)
      if #payload.plain >= 4 and payload.plain:sub(1, 4) == 'ASB\0' then
        local ok, sub = pcall(asb.decode, payload.plain, entry.name, context)
        if not ok then
          error(string.format('arc: %s: %s', entry.name, tostring(sub)))
        end
        section.encoding = 'asb'
        section.plain = payload.plain
        section.stored = payload.stored
        section.compressed = payload.compressed
        section.sub = sub
        local prefix = entry.name .. '#'
        for _, unit in ipairs(sub.units) do
          units[#units + 1] = {
            id = prefix .. unit.id,
            kind = unit.kind,
            speaker = unit.speaker,
            text = unit.text,
          }
        end
      end
    end
    sections[i] = section
  end

  return {
    units = units,
    encoding = 'utf-8',
    _source = bytes,
    _header = archive.header,
    _index = archive.index,
    _entries = archive.entries,
    _sections = sections,
    _count = archive.count,
  }
end

-- ───────────────────────────── encode ─────────────────────────────

local function units_for_entry(doc, entry_name)
  local prefix = entry_name .. '#'
  local out = {}
  for _, unit in ipairs(doc.units or {}) do
    if type(unit) == 'table' and type(unit.id) == 'string'
        and unit.id:sub(1, #prefix) == prefix then
      out[#out + 1] = {
        id = unit.id:sub(#prefix + 1),
        kind = unit.kind,
        speaker = unit.speaker,
        text = unit.text,
      }
    end
  end
  return out
end

local function sub_changed(section, units)
  if section.sub == nil then
    return false
  end
  for _, unit in ipairs(units) do
    local original = section.sub._original_by_id[unit.id]
    if original ~= nil and original ~= unit.text then
      return true
    end
  end
  return false
end

function M.encode(doc, target_encoding)
  if type(doc) ~= 'table' then
    error('arc: document must be a table')
  end
  local source = doc._source
  local header = doc._header
  local index = doc._index
  local sections = doc._sections
  if type(source) ~= 'string' or type(header) ~= 'string' or #header ~= HEADER_SIZE
      or type(index) ~= 'string' or type(sections) ~= 'table' then
    error('arc: missing archive state')
  end
  if #index % INDEX_ENTRY ~= 0 or #sections ~= #index // INDEX_ENTRY then
    error('arc: section count does not match the index')
  end

  local encoding = target_encoding or doc.encoding or 'utf-8'

  -- A no-op translation must reproduce the original file byte-for-byte. This
  -- also avoids recompressing the index when nothing changed.
  local changed = false
  for _, section in ipairs(sections) do
    if section.encoding == 'asb' then
      local units = units_for_entry(doc, section.name)
      if sub_changed(section, units) then
        changed = true
        break
      end
    end
  end
  if not changed then
    return source
  end

  local data_parts = {}
  local data_length = 0
  local index_parts = {}
  for i, section in ipairs(sections) do
    local stored
    if section.encoding == 'asb' then
      local units = units_for_entry(doc, section.name)
      if sub_changed(section, units) then
        -- Only the translated units change; ASB still needs the original
        -- text map and every private field to decide which nodes to rebuild.
        local sub = { units = units }
        for key, value in pairs(section.sub) do
          if key ~= 'units' then sub[key] = value end
        end
        local container = asb.encode(sub, encoding)
        local payload = section.compressed and deflate(container) or container
        stored = decrypt(payload, key_table(#payload & 0xFFFFFFFF), 0)
      else
        stored = section.stored
      end
    else
      stored = section.stored
    end

    local base = (i - 1) * INDEX_ENTRY
    index_parts[i] = p32(data_length) .. p32(#stored) .. index:sub(base + 9, base + INDEX_ENTRY)
    data_parts[#data_parts + 1] = stored
    data_length = data_length + #stored
  end

  local compressed_index = deflate(table.concat(index_parts))
  local index_size = #compressed_index
  local final_size = HEADER_SIZE + index_size + data_length
  local table_out = key_table(final_size & 0xFFFFFFFF)

  local new_header = header:sub(1, 8)
    .. p32(#sections)
    .. p32(index_size)
    .. header:sub(17)

  return decrypt(new_header, table_out, 0)
    .. decrypt(compressed_index, table_out, HEADER_SIZE)
    .. table.concat(data_parts)
end

function M.probe(path, bytes)
  local lower = type(path) == 'string' and path:lower() or ''
  if lower == '' or lower:sub(-4) ~= '.arc' then
    return nil
  end
  if type(bytes) ~= 'string' or #bytes < HEADER_SIZE + 4 then
    return nil
  end
  local ok, info = pcall(parse_header, bytes)
  if not ok then
    return nil
  end
  local index_ok, parsed = pcall(parse_index, info, bytes)
  if not index_ok then
    return nil
  end
  for _, entry in ipairs(parsed.entries) do
    if ends_with(entry.name:lower(), '.asb') then
      return 'ARC'
    end
  end
  return nil
end

M.id = 'overdose.arc'
M.name = 'Over-Dose Script ARC'
M.suffix = '.arc'
M._internals = {
  key_table = key_table,
  decrypt = decrypt,
}

return M
