-- Over-Dose Moon `.asb` script codec (Lua 5.4 port of kernel/brand/overdose/asb).
--
-- Container: 16-byte header (magic "ASB\0", packed length, unpacked length,
-- instruction count) followed by a zlib stream whose first `packed/4` dwords
-- carry a dword-additive mask keyed by the *unpacked* length:
--
--   plain dword = (stored dword - (unpacked_size ~ 0x9E370001)) mod 2^32
--
-- Unpacked content is an instruction stream of 12-byte headers, each with
-- `argc` little-endian argument nodes. Text lives in type-7 nodes (zero
-- terminated CP932 initially, UTF-8 after translation).
--
-- Every string edit changes instruction sizes, so all branch instructions
-- (op 0x04..0x07) store an absolute byte offset into the unpacked stream and
-- must be remapped. Nodes we do not recognize are copied byte-for-byte and
-- carried in the document's raw stream, never silently dropped.

local text = require('codec.text')

local M = {}

local MAGIC = 'ASB\0'
local HEADER_SIZE = 16
local INSTR_MIN = 12
local INIT_KEY = 0x9E370001
local TEXT_NODE = 7
local MAX_NODE_BYTES = 253 -- 1-byte size field: 2 header + payload + NUL <= 255

local BOM = string.char(239, 187, 191)

local function u16(s, off)
  return (string.unpack('<I2', s, off + 1))
end

local function u32(s, off)
  return (string.unpack('<I4', s, off + 1))
end

local function p16(value)
  return string.pack('<I2', value & 0xFFFF)
end

local function p32(value)
  return string.pack('<I4', value & 0xFFFFFFFF)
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

local function strip_zero(value)
  local stop = value:find('\0', 1, true)
  if stop ~= nil then
    return value:sub(1, stop - 1)
  end
  return value
end

-- Original data is CP932; translated data is UTF-8. Pure ASCII decodes the
-- same either way; a high-byte payload that is valid UTF-8 is treated as UTF-8,
-- otherwise it is interpreted as CP932. The BOM is stripped when present.
local function decode_text(payload)
  if #payload >= 3 and payload:sub(1, 3) == BOM then
    payload = payload:sub(4)
  end
  if has_high_byte(payload) and utf8.len(payload) ~= nil then
    return payload
  end
  return text.decode(payload, 'cp932')
end

local function encode_text(value, encoding)
  value = value:gsub('\0', '')
  if text.canonical(encoding) == 'cp932' then
    local raw, err = text.encode(value, 'cp932')
    if raw == nil then
      error('asb: cp932 encode failed: ' .. tostring(err))
    end
    return raw
  end
  return value
end

local function inflate(zlib_bytes)
  if type(host) ~= 'table' or type(host.inflate) ~= 'function' then
    error('asb: host.inflate is unavailable')
  end
  local out, err = host.inflate(zlib_bytes)
  if out == nil then
    error('asb: zlib inflate failed: ' .. tostring(err))
  end
  return out
end

local function deflate(plain)
  if type(host) ~= 'table' or type(host.deflate) ~= 'function' then
    error('asb: host.deflate is unavailable')
  end
  local out, err = host.deflate(plain)
  if out == nil then
    error('asb: zlib deflate failed: ' .. tostring(err))
  end
  return out
end

-- ───────────────────────────── container ─────────────────────────────

local function decompress(raw)
  if type(raw) ~= 'string' or #raw < HEADER_SIZE or raw:sub(1, 4) ~= MAGIC then
    error('asb: missing ASB magic')
  end
  local enc_size = u32(raw, 4)
  local uncomp_size = u32(raw, 8)
  if enc_size ~= #raw - HEADER_SIZE then
    error(string.format('asb: encrypted length %d != actual %d', enc_size, #raw - HEADER_SIZE))
  end
  local key = (uncomp_size ~ INIT_KEY) & 0xFFFFFFFF
  local body = raw:sub(HEADER_SIZE + 1)
  local n = #body // 4
  local parts = {}
  for i = 0, n - 1 do
    parts[i + 1] = p32((u32(body, i * 4) - key) & 0xFFFFFFFF)
  end
  local tail = body:sub(n * 4 + 1)
  local plain_body = table.concat(parts) .. tail
  local out = inflate(plain_body)
  if uncomp_size ~= 0 and #out ~= uncomp_size then
    error(string.format('asb: inflated length %d != header %d', #out, uncomp_size))
  end
  return out
end

local function compress(plain, instr_count)
  local compressed = deflate(plain)
  local key = (#plain ~ INIT_KEY) & 0xFFFFFFFF
  local n = #compressed // 4
  local parts = {}
  for i = 0, n - 1 do
    parts[i + 1] = p32((u32(compressed, i * 4) + key) & 0xFFFFFFFF)
  end
  local tail = compressed:sub(n * 4 + 1)
  local body = table.concat(parts) .. tail
  return MAGIC
    .. p32(#body)
    .. p32(#plain)
    .. p32(instr_count)
    .. body
end

-- ───────────────────────────── instruction stream ─────────────────────────────

local function parse_stream(plain)
  local instructions = {}
  local pc = 0
  while pc < #plain do
    if pc + INSTR_MIN > #plain then
      error(string.format('asb: offset %#x: %d bytes left cannot hold an instruction',
        pc, #plain - pc))
    end
    local size = u16(plain, pc)
    if size < INSTR_MIN or pc + size > #plain then
      error(string.format('asb: offset %#x: instruction size %d out of range', pc, size))
    end
    local instruction = {
      offset = pc,
      size = size,
      op = u16(plain, pc + 2),
      field = u32(plain, pc + 4),
      argc = u16(plain, pc + 8),
      line = u16(plain, pc + 10),
      args = {},
    }
    local pos = pc + INSTR_MIN
    local stop = pc + size
    while pos < stop do
      if pos + 2 > stop then
        error(string.format('asb: offset %#x: argument header out of range', pos))
      end
      local nsz = plain:byte(pos + 1)
      if nsz < 2 or pos + nsz > stop then
        error(string.format('asb: offset %#x: argument node size %d out of range', pos, nsz))
      end
      instruction.args[#instruction.args + 1] = {
        typ = plain:byte(pos + 2),
        start = pos,
        size = nsz,
        payload_start = pos + 2,
        payload_stop = pos + nsz,
      }
      pos = pos + nsz
    end
    if #instruction.args ~= instruction.argc then
      error(string.format('asb: offset %#x: argc %d != %d argument nodes',
        pc, instruction.argc, #instruction.args))
    end
    instructions[#instructions + 1] = instruction
    pc = pc + size
  end
  return instructions
end

-- ───────────────────────────── decode ─────────────────────────────

function M.decode(bytes, path, context)
  local plain = decompress(bytes)
  local instructions = parse_stream(plain)

  local units = {}
  local original_by_id = {}

  local function emit(ii, ai, kind, speaker)
    local node = instructions[ii].args[ai]
    if node.typ ~= TEXT_NODE then
      return
    end
    local value = decode_text(strip_zero(plain:sub(node.payload_start + 1, node.payload_stop)))
    if value == '' then
      return
    end
    local id = string.format('asb:%d:%d', ii - 1, ai - 1)
    units[#units + 1] = { id = id, kind = kind, speaker = speaker, text = value }
    original_by_id[id] = value
  end

  for ii = 1, #instructions do
    local instruction = instructions[ii]
    if instruction.op == 0x1f then
      -- One displayed line: STR(0) speaker, STR(1) body; later args may hold
      -- extra strings. The speaker becomes its own "name" unit and the body
      -- carries the speaker for translation context.
      local speaker = ''
      if #instruction.args > 0 and instruction.args[1].typ == TEXT_NODE then
        speaker = decode_text(strip_zero(
          plain:sub(instruction.args[1].payload_start + 1, instruction.args[1].payload_stop)))
      end
      for ai = 1, #instruction.args do
        local kind = 'dialogue'
        local sp = speaker
        if ai == 1 then
          kind = 'name'
          sp = ''
        end
        emit(ii, ai, kind, sp)
      end
    elseif instruction.op == 0x1c then
      -- Simple choice: INT(0) index, STR(1) label, BOOL(2) enabled.
      if #instruction.args > 1 then
        emit(ii, 2, 'choice', '')
      end
    elseif instruction.op == 0x1d then
      -- Rich choice: INT(0) index, STR(1) internal name, INT(2/3) coords,
      -- STR(4) text.
      if #instruction.args > 4 then
        emit(ii, 5, 'choice', '')
      end
    end
  end

  return {
    units = units,
    encoding = 'utf-8',
    _source = bytes,
    _plain = plain,
    _instructions = instructions,
    _original_by_id = original_by_id,
  }
end

-- ───────────────────────────── encode ─────────────────────────────

function M.encode(doc, target_encoding)
  if type(doc) ~= 'table' then
    error('asb: document must be a table')
  end
  local plain = doc._plain
  local instructions = doc._instructions
  if type(plain) ~= 'string' or type(instructions) ~= 'table' then
    error('asb: missing raw instruction stream')
  end

  local encoding = target_encoding or doc.encoding or 'utf-8'
  local replacement = {}
  for _, unit in ipairs(doc.units or {}) do
    if type(unit) == 'table' and unit.id ~= nil then
      replacement[unit.id] = unit.text
    end
  end

  -- Only nodes whose text actually changed are rewritten; every other node and
  -- instruction keeps its exact source bytes. If nothing changed, the original
  -- container is returned untouched, so an untouched file is byte-identical.
  local original_by_id = doc._original_by_id or {}
  local changed_ids = {}
  local any_changed = false
  for id, value in pairs(replacement) do
    local original = original_by_id[id]
    if original ~= nil and original ~= value then
      changed_ids[id] = value
      any_changed = true
    end
  end
  if not any_changed and type(doc._source) == 'string' then
    return doc._source
  end

  local out = {}
  local out_length = 0
  local old_to_new = {}
  local headers = {}

  local function append(value)
    out[#out + 1] = value
    out_length = out_length + #value
    return #out
  end

  for ii = 1, #instructions do
    local instruction = instructions[ii]
    local start = out_length
    old_to_new[instruction.offset] = start
    local header_slot = append(string.rep('\0', INSTR_MIN))

    for ai = 1, #instruction.args do
      local node = instruction.args[ai]
      local replaced = false
      if node.typ == TEXT_NODE then
        local id = string.format('asb:%d:%d', ii - 1, ai - 1)
        local value = changed_ids[id]
        if value ~= nil then
          local payload = encode_text(value, encoding)
          if #payload + 3 > 255 then
            error(string.format('asb: unit %d:%d: %d text bytes exceed the 253-byte node limit',
              ii - 1, ai - 1, #payload))
          end
          append(string.char(#payload + 3))
          append(string.char(TEXT_NODE))
          append(payload)
          append('\0')
          replaced = true
        end
      end
      if not replaced then
        append(plain:sub(node.start + 1, node.start + node.size))
      end
    end

    local size = out_length - start
    if size > 0xFFFF then
      error(string.format('asb: offset %#x: rewritten instruction too large (%d)',
        instruction.offset, size))
    end
    headers[header_slot] = {
      size = size,
      op = instruction.op,
      field = instruction.field,
      argc = instruction.argc,
      line = instruction.line,
      start = start,
    }
  end
  old_to_new[#plain] = out_length

  -- Branch instructions (0x04..0x07) hold an absolute byte offset into the
  -- unpacked stream. Rebase them against the old->new instruction map before
  -- writing each header back to its reserved slot (O(1) per instruction).
  for slot, header in pairs(headers) do
    local field = header.field
    if header.op == 0x04 or header.op == 0x05
        or header.op == 0x06 or header.op == 0x07 then
      local mapped = old_to_new[field]
      if mapped ~= nil then
        field = mapped
      end
    end
    out[slot] = p16(header.size)
      .. p16(header.op)
      .. p32(field)
      .. p16(header.argc)
      .. p16(header.line)
  end

  local rebuilt = table.concat(out)
  return compress(rebuilt, #instructions)
end

function M.probe(path, bytes)
  if type(bytes) ~= 'string' or #bytes < 4 then
    return nil
  end
  local lower = type(path) == 'string' and path:lower() or ''
  if lower ~= '' and lower:sub(-4) ~= '.asb' then
    return nil
  end
  if bytes:sub(1, 4) == MAGIC then
    return 'ASB'
  end
  return nil
end

M.id = 'overdose.asb'
M.name = 'Over-Dose ASB'
M.suffix = '.asb'

return M
