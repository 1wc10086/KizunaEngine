-- Bishop DSK archive codec with PFT sidecar (Lua port of kernel/brand/bishop/dsk).
--
-- A .dsk is a cluster-addressed blob; the sibling .pft file is the index:
--   u16 headerSize, u16 clusterSize, i32 entryCount, then 16-byte records
--   (8-byte display name, u32 first cluster, u32 byte size).
-- Offsets are cluster * clusterSize. Entries that look like SCF containers are
-- decoded recursively through bishop_scf_parts; anything else stays opaque.
--
-- The Dart host locates the case-insensitive sibling .pft and passes its bytes
-- as context.sidecar. Encoding returns the main bytes plus the rewritten PFT
-- (and declares sidecarSuffix='.pft'); a DSK is never emitted with a PFT that
-- fails re-validation.
local parts = require('codec.bishop_scf_parts')

local M = {}

local FEATURE_ID = 'bishop.dsk'
local FEATURE_NAME = 'Bishop-Dsk'
local FORMAT_NAME = 'DSK'
local DOC_VERSION = '1'
local SEC_GAP = 'dsk.gap'
local SEC_ENTRY = 'dsk.entry'
local META_PFT = 'dsk.pft'
local LIST_ENTRIES = 'dsk.entries'
local LIST_SLOTS = 'dsk.slots'
local MAX_ENTRIES = 1000000
local DEFAULT_ENCODING = 'cp932'

-- ───────────────────────── byte helpers ─────────────────────────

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

local function u16_at(s, i)
  local a = byte_at(s, i)
  local b = byte_at(s, i + 1)
  if a == nil or b == nil then
    return nil
  end
  return a | (b << 8)
end

local function u32_at(s, i)
  local a = byte_at(s, i)
  local b = byte_at(s, i + 1)
  local c = byte_at(s, i + 2)
  local d = byte_at(s, i + 3)
  if a == nil or b == nil or c == nil or d == nil then
    return nil
  end
  return a | (b << 8) | (c << 16) | (d << 24)
end

local function put_u32(s, pos, value)
  local b = { byte_at(s, pos) or 0, byte_at(s, pos + 1) or 0,
    byte_at(s, pos + 2) or 0, byte_at(s, pos + 3) or 0 }
  b[1] = value & 0xFF
  b[2] = (value >> 8) & 0xFF
  b[3] = (value >> 16) & 0xFF
  b[4] = (value >> 24) & 0xFF
  return s:sub(1, pos) .. string.char(b[1], b[2], b[3], b[4]) ..
    s:sub(pos + 5)
end

-- ───────────────────────── base64 (RFC 4648, no urlsafe) ─────────────────────────

local B64 = {}
do
  local chars = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/'
  local index = {}
  for i = 1, #chars do
    index[chars:sub(i, i)] = i - 1
  end

  function B64.encode(raw)
    local out = {}
    local n = #raw
    local i = 0
    while i < n do
      local b1 = byte_at(raw, i) or 0
      local b2 = byte_at(raw, i + 1) or 0
      local b3 = byte_at(raw, i + 2) or 0
      local remaining = n - i
      local v = (b1 << 16) | (b2 << 8) | b3
      local c1 = ((v >> 18) & 0x3F) + 1
      local c2 = ((v >> 12) & 0x3F) + 1
      local c3 = ((v >> 6) & 0x3F) + 1
      local c4 = (v & 0x3F) + 1
      out[#out + 1] = chars:sub(c1, c1)
      out[#out + 1] = chars:sub(c2, c2)
      if remaining >= 3 then
        out[#out + 1] = chars:sub(c3, c3)
        out[#out + 1] = chars:sub(c4, c4)
      elseif remaining == 2 then
        out[#out + 1] = chars:sub(c3, c3)
        out[#out + 1] = '='
      else
        out[#out + 1] = '=='
      end
      i = i + 3
    end
    return table.concat(out)
  end

  function B64.decode(value)
    if type(value) ~= 'string' or #value % 4 ~= 0 then
      return nil, 'dsk: bad base64 length'
    end
    local out = {}
    local i = 1
    while i <= #value do
      local c1 = index[value:sub(i, i)] or 0
      local c2 = index[value:sub(i + 1, i + 1)] or 0
      local c3 = value:sub(i + 2, i + 2)
      local c4 = value:sub(i + 3, i + 3)
      local d3 = index[c3] or 0
      local d4 = index[c4] or 0
      local v = (c1 << 18) | (c2 << 12) | (d3 << 6) | d4
      out[#out + 1] = string.char((v >> 16) & 0xFF)
      if c3 ~= '=' then
        out[#out + 1] = string.char((v >> 8) & 0xFF)
      end
      if c4 ~= '=' then
        out[#out + 1] = string.char(v & 0xFF)
      end
      i = i + 4
    end
    return table.concat(out)
  end
end

-- ───────────────────────── PFT ─────────────────────────

local function display_name(raw)
  local nul = raw:find('\0', 1, true)
  if nul ~= nil then
    raw = raw:sub(1, nul - 1)
  end
  -- Trim only space and tab, matching strings.TrimRight(raw, " \t").
  local stop = #raw
  while stop > 0 do
    local c = raw:byte(stop)
    if c ~= 0x20 and c ~= 0x09 then
      break
    end
    stop = stop - 1
  end
  return raw:sub(1, stop)
end

local function parse_pft(data)
  if #data < 8 then
    return nil, 'dsk: pft too short (' .. tostring(#data) .. ' bytes)'
  end
  local hs = u16_at(data, 0)
  local cs = u16_at(data, 2)
  local count = u32_at(data, 4)
  if hs == nil or cs == nil or count == nil then
    return nil, 'dsk: truncated pft header'
  end
  -- The Go reader treats count as int32; reject impossible values.
  if count >= 0x80000000 then
    count = count - 0x100000000
  end
  if hs < 6 or hs > #data then
    return nil, 'dsk: bad pft header size ' .. tostring(hs)
  end
  if cs == 0 then
    return nil, 'dsk: pft cluster size is zero'
  end
  if count < 0 or count > MAX_ENTRIES then
    return nil, 'dsk: bad pft entry count ' .. tostring(count)
  end
  if hs + count * 16 > #data then
    return nil, 'dsk: pft truncated for ' .. tostring(count) .. ' entries'
  end
  local names, clusters, sizes = {}, {}, {}
  for i = 1, count do
    local off = hs + (i - 1) * 16
    names[i] = display_name(slice(data, off, off + 8))
    clusters[i] = u32_at(data, off + 8)
    sizes[i] = u32_at(data, off + 12)
  end
  return {
    headerSize = hs,
    clusterSize = cs,
    count = count,
    names = names,
    clusters = clusters,
    sizes = sizes,
  }
end

-- Sort table entries by (offset, pftIndex). Stable insertion counting keeps
-- the same tie-break as the Go sort.Slice comparator.
local function layout_order(tab)
  local order = {}
  for i = 1, #tab do
    order[i] = i
  end
  table.sort(order, function(a, b)
    if tab[a].offset ~= tab[b].offset then
      return tab[a].offset < tab[b].offset
    end
    return tab[a].pftIndex < tab[b].pftIndex
  end)
  return order
end

local function dominant_encoding(sections)
  local counts = {}
  local best = ''
  for _, sec in ipairs(sections or {}) do
    local enc = sec.encoding
    if enc and enc ~= '' then
      counts[enc] = (counts[enc] or 0) + 1
      if best == '' or counts[enc] > counts[best] then
        best = enc
      end
    end
  end
  if best == '' then
    return DEFAULT_ENCODING
  end
  return best
end

local function gap_section(data, offset)
  return {
    kind = 'bytes',
    name = SEC_GAP,
    offset = offset,
    size = #data,
    data = data,
  }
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
  if lower:sub(-9) == '.dsk.json' then
    if doc_feature_matches(bytes or '') then
      return FORMAT_NAME
    end
    return nil
  end
  if lower:sub(-4) == '.dsk' then
    return FORMAT_NAME
  end
  return nil
end

-- ───────────────────────── decode ─────────────────────────

local function decode_with_pft(dsk_data, pft_data, name)
  local pft, err = parse_pft(pft_data)
  if not pft then
    return nil, err
  end
  local tab = {}
  for i = 1, pft.count do
    local entry_name = pft.names[i]
    if entry_name ~= '' then
      local off = pft.clusters[i] * pft.clusterSize
      if off < 0 or off + pft.sizes[i] > #dsk_data then
        return nil, 'dsk: PFT entry ' .. tostring(entry_name) .. ' is outside the archive'
      else
        tab[#tab + 1] = {
          pftIndex = i - 1,
          name = entry_name,
          cluster = pft.clusters[i],
          size = pft.sizes[i],
          offset = off,
          scf = false,
          nsec = 1,
        }
      end
    end
  end
  if #tab == 0 then
    return nil, 'dsk: no usable entries in ' .. tostring(name)
  end

  local order = layout_order(tab)
  local layout_of = {}
  for pos, k in ipairs(order) do
    layout_of[k] = pos - 1
  end

  local units = {}
  local sections = {}
  local slots = {}
  local cursor = 0
  for _, k in ipairs(order) do
    local e = tab[k]
    if e.offset < cursor then
      return nil, 'dsk: entry ' .. tostring(e.name) .. ' overlaps previous entry'
    end
    if e.offset > cursor then
      sections[#sections + 1] = gap_section(slice(dsk_data, cursor, e.offset), cursor)
      slots[#slots + 1] = 'g'
      cursor = e.offset
    end
    local raw = slice(dsk_data, cursor, cursor + e.size)
    local prefix = 'e' .. tostring(layout_of[k]) .. '/'
    local u, s = parts.decode_at(raw, prefix, cursor)
    if u then
      e.scf = true
      e.nsec = #s
      for _, unit in ipairs(u) do
        units[#units + 1] = unit
      end
      for _, sec in ipairs(s) do
        sections[#sections + 1] = sec
      end
    else
      e.scf = false
      e.nsec = 1
      sections[#sections + 1] = {
        kind = 'bytes',
        name = SEC_ENTRY,
        offset = cursor,
        size = #raw,
        data = raw,
      }
    end
    slots[#slots + 1] = 'e' .. tostring(k - 1)
    cursor = cursor + e.size
  end
  if cursor < #dsk_data then
    sections[#sections + 1] = gap_section(slice(dsk_data, cursor, #dsk_data), cursor)
    slots[#slots + 1] = 'g'
  end

  local entries = {}
  for _, e in ipairs(tab) do
    entries[#entries + 1] = table.concat({
      tostring(e.pftIndex),
      e.name,
      tostring(e.cluster),
      tostring(e.size),
      e.scf and '1' or '0',
      tostring(e.nsec),
    }, '\t')
  end

  return {
    id = FEATURE_ID,
    feature = FEATURE_ID,
    format = FORMAT_NAME,
    version = DOC_VERSION,
    encoding = dominant_encoding(sections),
    units = units,
    sections = sections,
    meta = {
      values = { [META_PFT] = B64.encode(pft_data) },
      lists = { [LIST_ENTRIES] = entries, [LIST_SLOTS] = slots },
    },
  }
end

-- A real .dsk is only meaningful with its sibling PFT index: without it the
-- archive cannot be addressed, so a document would produce an unplayable
-- output. The Dart host locates the case-insensitive sibling and passes its
-- bytes as context.sidecar; absent bytes are a hard error, not an opaque doc.
-- Legacy `.json` documents never reach this codec (registry handles them).
local function decode(bytes, path, context)
  context = context or {}
  local sidecar = context.sidecar
  if type(sidecar) ~= 'string' or #sidecar == 0 then
    return nil, 'dsk: missing sibling .pft index for ' ..
      tostring(context.source or path or '')
  end
  local doc, err = decode_with_pft(bytes, sidecar, tostring(context.source or path or ''))
  if not doc then
    return nil, err
  end
  if doc.meta.values == nil then
    doc.meta.values = {}
  end
  doc.meta.values.source = tostring(context.source or path or '')
  return doc
end

-- ───────────────────────── encode ─────────────────────────

-- strings.Split(line, "\t") semantics: every separator starts a new field, so
-- consecutive or trailing separators yield empty fields.
local function split_tabs(line)
  local out = {}
  local start = 1
  local n = #line
  while true do
    local pos = line:find('\t', start, true)
    if pos == nil then
      out[#out + 1] = line:sub(start)
      break
    end
    out[#out + 1] = line:sub(start, pos - 1)
    start = pos + 1
  end
  return out
end

local function parse_table(lines, cs)
  local tab = {}
  for _, line in ipairs(lines or {}) do
    local parts_list = split_tabs(line)
    if #parts_list < 6 then
      return nil, 'dsk: bad entry record ' .. string.format('%q', line)
    end
    local count = #parts_list
    local pft_index = tonumber(parts_list[1])
    local cluster = tonumber(parts_list[count - 3])
    local size = tonumber(parts_list[count - 2])
    local scf_flag = parts_list[count - 1]
    local nsec = tonumber(parts_list[count])
    if pft_index == nil or pft_index < 0 then
      return nil, 'dsk: bad entry record ' .. string.format('%q', line)
    end
    if cluster == nil or size == nil then
      return nil, 'dsk: bad entry record ' .. string.format('%q', line)
    end
    if scf_flag ~= '0' and scf_flag ~= '1' then
      return nil, 'dsk: bad entry record ' .. string.format('%q', line)
    end
    if nsec == nil or nsec < 0 then
      return nil, 'dsk: bad entry record ' .. string.format('%q', line)
    end
    local name_parts = {}
    for i = 2, count - 4 do
      name_parts[#name_parts + 1] = parts_list[i]
    end
    tab[#tab + 1] = {
      pftIndex = pft_index,
      name = table.concat(name_parts, '\t'),
      cluster = cluster,
      size = size,
      offset = cluster * cs,
      scf = scf_flag == '1',
      nsec = nsec,
    }
  end
  return tab
end

local function parse_slots(lines)
  local slots = {}
  for _, line in ipairs(lines or {}) do
    if line == 'g' then
      slots[#slots + 1] = { gap = true }
    elseif line:sub(1, 1) == 'e' then
      local idx = tonumber(line:sub(2))
      if idx == nil or idx < 0 then
        return nil, 'dsk: bad slot ' .. string.format('%q', line)
      end
      slots[#slots + 1] = { idx = idx }
    else
      return nil, 'dsk: bad slot ' .. string.format('%q', line)
    end
  end
  return slots
end

local function section_payload(sec)
  if sec.data ~= nil then
    return sec.data
  end
  return B64.decode(sec.base64)
end

local function rebuild_entries(doc, tab, slots, override)
  local secs = doc.sections or {}
  local si = 1
  local entry_data = {}
  local gaps = {}
  for _, sl in ipairs(slots) do
    if sl.gap then
      if si > #secs then
        return nil, nil, 'dsk: section stream truncated at gap'
      end
      local sec = secs[si]
      si = si + 1
      if sec.kind ~= 'bytes' or sec.name ~= SEC_GAP then
        return nil, nil, 'dsk: expected gap section'
      end
      local raw, err = section_payload(sec)
      if raw == nil then
        return nil, nil, err or 'dsk: bad gap encoding'
      end
      gaps[#gaps + 1] = raw
    else
      if sl.idx < 0 or sl.idx >= #tab then
        return nil, nil, 'dsk: slot references missing entry ' .. tostring(sl.idx)
      end
      local e = tab[sl.idx + 1]
      if si + e.nsec - 1 > #secs then
        return nil, nil, 'dsk: section stream truncated at entry ' .. tostring(e.name)
      end
      local run = {}
      for k = 0, e.nsec - 1 do
        run[k + 1] = secs[si + k]
      end
      si = si + e.nsec
      if e.scf then
        if e.nsec == 0 then
          return nil, nil, 'dsk: entry ' .. tostring(e.name) .. ' has no sections'
        end
        local out, err = parts.encode_parts(doc.units or {}, run, override)
        if not out then
          return nil, nil, 'dsk: entry ' .. tostring(e.name) .. ': ' .. tostring(err)
        end
        entry_data[sl.idx + 1] = out
      else
        if e.nsec ~= 1 then
          return nil, nil, 'dsk: entry ' .. tostring(e.name) .. ' has ' ..
            tostring(e.nsec) .. ' sections, want 1'
        end
        if run[1].kind ~= 'bytes' or run[1].name ~= SEC_ENTRY then
          return nil, nil, 'dsk: expected entry section'
        end
        local raw, err = section_payload(run[1])
        if raw == nil then
          return nil, nil, 'dsk: entry ' .. tostring(e.name) .. ': ' .. tostring(err)
        end
        entry_data[sl.idx + 1] = raw
      end
    end
  end
  if si - 1 ~= #secs then
    return nil, nil, 'dsk: ' .. tostring(#secs - (si - 1)) .. ' trailing sections'
  end
  return entry_data, gaps
end

local function concat_sections(sections)
  local out = {}
  for _, sec in ipairs(sections or {}) do
    if sec.kind == 'bytes' or sec.kind == 'code' then
      local raw, err = section_payload(sec)
      if raw == nil then
        return nil, err or 'dsk: bad section encoding'
      end
      out[#out + 1] = raw
    else
      return nil, 'dsk: cannot rebuild section kind ' .. string.format('%q', tostring(sec.kind))
    end
  end
  return table.concat(out)
end

local function encode_with_pft(doc, target_encoding)
  if type(doc) ~= 'table' then
    return nil, nil, 'dsk: nil document'
  end
  if doc.id ~= nil and doc.id ~= FEATURE_ID and doc.feature ~= FEATURE_ID then
    return nil, nil, 'not mine'
  end

  local stored = doc.meta and doc.meta.values and doc.meta.values[META_PFT]
  if stored == nil then
    local out, err = concat_sections(doc.sections)
    if not out then
      return nil, nil, err
    end
    return out, nil, nil
  end

  local pft_image, err = B64.decode(stored)
  if pft_image == nil then
    return nil, nil, 'dsk: bad stored pft: ' .. tostring(err)
  end
  local pft = parse_pft(pft_image)
  if not pft then
    return nil, nil, err
  end
  local hs, cs = pft.headerSize, pft.clusterSize

  -- DSK re-encodes every SCF entry with the document-level encoding, matching
  -- scf.EncodeParts: the override is canonical(doc.encoding) after any explicit
  -- target has already landed in doc.encoding. Unknown names canonicalize to ''
  -- and therefore leave per-slot encodings untouched, exactly like the reference.
  local override = parts.want_encoding(doc, target_encoding)

  local tab, terr = parse_table(doc.meta.lists and doc.meta.lists[LIST_ENTRIES], cs)
  if not tab then
    return nil, nil, terr
  end
  local slots, serr = parse_slots(doc.meta.lists and doc.meta.lists[LIST_SLOTS])
  if not slots then
    return nil, nil, serr
  end

  local entry_data, gaps, berr = rebuild_entries(doc, tab, slots, override)
  if not entry_data then
    return nil, nil, berr
  end

  local identity = true
  for k = 1, #tab do
    if #(entry_data[k] or '') ~= tab[k].size then
      identity = false
      break
    end
  end

  if identity then
    local out = {}
    local cursor = 0
    local gi = 1
    for _, sl in ipairs(slots) do
      if sl.gap then
        out[#out + 1] = gaps[gi]
        cursor = cursor + #gaps[gi]
        gi = gi + 1
      else
        local e = tab[sl.idx + 1]
        if cursor ~= e.offset then
          return nil, nil, 'dsk: layout drift at entry ' .. tostring(e.name)
        end
        out[#out + 1] = entry_data[sl.idx + 1]
        cursor = cursor + #entry_data[sl.idx + 1]
      end
    end
    local pft_out, perr = parse_pft(pft_image)
    if not pft_out then
      return nil, nil, 'dsk: invalid pft: ' .. tostring(perr)
    end
    return table.concat(out), pft_image, '.pft'
  end

  local order = layout_order(tab)
  local first = 0
  if hs > 0 then
    first = (hs + cs - 1) // cs
  end
  local clusters = {}
  local cursor = first
  for _, k in ipairs(order) do
    if cursor > 0xFFFFFFFF // cs then
      return nil, nil, 'dsk: archive too large'
    end
    clusters[k] = cursor
    local size = #entry_data[k]
    if size > 0 then
      cursor = cursor + (size + cs - 1) // cs
    end
  end

  -- Cluster cursors strictly increase in layout order, so the blob can be
  -- assembled sequentially instead of splicing each entry into a copy.
  local pieces = {}
  local pos = 0
  for _, k in ipairs(order) do
    local off = clusters[k] * cs
    if off > pos then
      pieces[#pieces + 1] = string.rep('\0', off - pos)
      pos = off
    end
    pieces[#pieces + 1] = entry_data[k]
    pos = pos + #entry_data[k]
  end
  local total = cursor * cs
  if pos < total then
    pieces[#pieces + 1] = string.rep('\0', total - pos)
  end
  local out = table.concat(pieces)

  local new_pft = pft_image
  for k = 1, #tab do
    local pos = hs + tab[k].pftIndex * 16
    if pos + 16 > #new_pft then
      return nil, nil, 'dsk: pft image too short for entry ' .. tostring(tab[k].name)
    end
    new_pft = put_u32(new_pft, pos + 8, clusters[k])
    new_pft = put_u32(new_pft, pos + 12, #entry_data[k])
  end

  -- Guard: never publish a PFT that fails to parse or lost its entry count.
  local check, cerr = parse_pft(new_pft)
  if not check then
    return nil, nil, 'dsk: rewritten pft is invalid: ' .. tostring(cerr)
  end
  if check.count ~= pft.count then
    return nil, nil, 'dsk: rewritten pft count mismatch'
  end

  return out, new_pft, '.pft'
end

local function encode(doc, target_encoding)
  local main, sidecar, suffix = encode_with_pft(doc, target_encoding)
  if main == nil then
    -- encode_with_pft reports failures as (nil, nil, error) so a valid PFT
    -- companion is never confused with an error message.
    return nil, suffix or sidecar
  end
  if sidecar ~= nil then
    return main, sidecar, suffix
  end
  return main
end

M.id = FEATURE_ID
M.name = FEATURE_NAME
M.suffix = '.dsk'
M.sidecarSuffix = '.pft'
M.probe = probe
M.decode = decode
M.encode = encode

return M
