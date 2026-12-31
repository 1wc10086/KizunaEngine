-- Shared Bishop SCF container internals.
--
-- SCF is a little-endian executable-ish container: a 10 byte header
-- (entries, poolSize, jumpCount, codeLen, transfers), an entry table, a pool of
-- choice strings, a bytecode area, and a transfer table. The Go reference
-- implementation lives in kernel/brand/bishop/scf. Both bishop_scf and
-- bishop_dsk build on this module so a DSK can decode N independent SCF
-- entries without flattening them into one document.
--
-- Everything here operates on raw Lua strings (byte arrays). Only `codec.text`
-- is consulted to turn encodings into UTF-8 and back; no I/O, no host calls.
local text = require('codec.text')

local M = {}

local OP_BANG = 0x21
local OP_HASH = 0x23
local OP_LABEL = 0x3B
local OP_WRITE = 0x5B
local OP_LATCH = 0x28

local MODE_SERAPH = 0
local MODE_BYTE = 1
local MODE_WORD = 2

local MAX_MESSAGE_BIT = 112294

local SEC_HEADER = 'scf.header'
local SEC_ENTRIES = 'scf.entries'
local SEC_POOL_OFFSETS = 'scf.poolOffsets'
local SEC_TRANSFER = 'scf.transfer'
local SEC_JUMP = 'scf.jump'
local SEC_POOL = 'scf.pool'
local SEC_CODE = 'scf.code'

-- ───────────────────────── byte helpers ─────────────────────────

local function byte_at(s, i)
  if i < 0 or i >= #s then
    return nil
  end
  return s:byte(i + 1)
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

-- 0-based half-open slice: [a, b).
local function slice(s, a, b)
  if b <= a then
    return ''
  end
  return s:sub(a + 1, b)
end

local function put16(out, v)
  out[#out + 1] = string.char(v & 0xFF, (v >> 8) & 0xFF)
end

-- ───────────────────────── small parsers ─────────────────────────

local function read_header(data)
  if #data < 10 then
    return nil, 'scf: too short for header'
  end
  local entries = u16_at(data, 0)
  local pool_size = u16_at(data, 2)
  local jump_count = u16_at(data, 4)
  local code_len = u16_at(data, 6)
  local transfers = u16_at(data, 8)
  return {
    entries = entries,
    poolSize = pool_size,
    jumpCount = jump_count,
    codeLen = code_len,
    transfers = transfers,
  }
end

local function transfer_count_ok(h)
  if h.entries == 0 then
    return h.transfers == 1
  end
  return h.transfers == h.entries - 1 or h.transfers == h.entries + 1
end

local function cstring_len(code, start)
  if start < 0 or start > #code then
    return nil, 'scf: string operand out of range at ' .. tostring(start)
  end
  local i = start
  while i < #code do
    if byte_at(code, i) == 0 then
      return i + 1 - start
    end
    i = i + 1
  end
  return nil, 'scf: unterminated string operand at ' .. tostring(start)
end

local function skip_item(code, idx, lit_w)
  local c = idx + 1
  if c + 4 > #code then
    return nil, 'scf: truncated expression item at ' .. tostring(idx)
  end
  c = c + 2
  c = c + 1
  local op = byte_at(code, c)
  c = c + 1
  while op == 0x2B or op == 0x2D do -- '+' '-'
    if c + 4 > #code then
      return nil, 'scf: truncated expression item at ' .. tostring(idx)
    end
    c = c + 3
    op = byte_at(code, c)
    c = c + 1
  end
  local tail = lit_w
  if op == 0x46 then -- 'F'
    tail = 5
  end
  if c + tail > #code then
    return nil, 'scf: truncated expression item at ' .. tostring(idx)
  end
  return c + tail
end

local function expression_len(code, start, mode, lit_w)
  if mode == MODE_SERAPH then
    local i = start
    while i < #code do
      local ch = byte_at(code, i)
      if ch == OP_WRITE then
        if i + 6 > #code then
          return nil, 'scf: truncated write in expression at ' .. tostring(i)
        end
        i = i + 6
      elseif ch == OP_LABEL then
        return i + 1 - start
      else
        i = i + 1
      end
    end
    return nil, 'scf: unterminated expression at ' .. tostring(start)
  end
  local i = start
  while true do
    if i >= #code then
      return nil, 'scf: unterminated expression at ' .. tostring(start)
    end
    local ch = byte_at(code, i)
    if ch == OP_WRITE then
      local ni, err = skip_item(code, i, lit_w)
      if not ni then
        return nil, err
      end
      i = ni
    elseif ch == OP_LABEL then
      return i + 1 - start
    else
      i = i + 1
    end
  end
end

local function bang_operand(code, pos, mode)
  if byte_at(code, pos + 1) == nil then
    return nil, 'scf: truncated bang opcode at ' .. tostring(pos)
  end
  local letter = byte_at(code, pos + 1)
  if mode == MODE_SERAPH then
    if letter == 0x63 or letter == 0x72 or letter == 0x77 then -- c r w
      return 0, -1
    elseif letter == 0x62 or letter == 0x65 or letter == 0x67
        or letter == 0x6A or letter == 0x6E then -- b e g j n
      if pos + 4 > #code then
        return nil, 'scf: truncated bang operand at ' .. tostring(pos)
      end
      return 2, -1
    elseif letter == 0x78 then -- x
      if pos + 5 > #code then
        return nil, 'scf: truncated bang operand at ' .. tostring(pos)
      end
      return 3, -1
    elseif letter == 0x61 then -- a
      if pos + 6 > #code then
        return nil, 'scf: truncated bang operand at ' .. tostring(pos)
      end
      return 4, -1
    elseif letter == 0x69 or letter == 0x6D or letter == 0x73
        or letter == 0x74 then -- i m s t
      local n, err = cstring_len(code, pos + 2)
      if not n then
        return nil, err
      end
      return n, pos + 2
    elseif letter == 0x70 then -- p
      if pos + 4 > #code then
        return nil, 'scf: truncated bang operand at ' .. tostring(pos)
      end
      local n, err = cstring_len(code, pos + 4)
      if not n then
        return nil, err
      end
      return 2 + n, pos + 4
    end
    return nil, 'scf: unknown bang opcode ' .. string.format('%q', string.char(letter)) ..
      ' at ' .. tostring(pos)
  end

  if letter == 0x63 or letter == 0x72 or letter == 0x77 then -- c r w
    return 0, -1
  elseif letter == 0x62 or letter == 0x67 or letter == 0x6A
      or letter == 0x6E then -- b g j n
    if pos + 4 > #code then
      return nil, 'scf: truncated bang operand at ' .. tostring(pos)
    end
    return 2, -1
  elseif letter == 0x65 or letter == 0x76 or letter == 0x78 then -- e v x
    if pos + 5 > #code then
      return nil, 'scf: truncated bang operand at ' .. tostring(pos)
    end
    return 3, -1
  elseif letter == 0x61 then -- a
    if pos + 6 > #code then
      return nil, 'scf: truncated bang operand at ' .. tostring(pos)
    end
    return 4, -1
  elseif letter == 0x69 or letter == 0x6D or letter == 0x74 then -- i m t
    local n, err = cstring_len(code, pos + 2)
    if not n then
      return nil, err
    end
    return n, pos + 2
  elseif letter == 0x73 then -- s
    if pos + 5 > #code then
      return nil, 'scf: truncated bang operand at ' .. tostring(pos)
    end
    local n, err = cstring_len(code, pos + 5)
    if not n then
      return nil, err
    end
    return 3 + n, pos + 5
  elseif letter == 0x70 then -- p
    if pos + 4 > #code then
      return nil, 'scf: truncated bang operand at ' .. tostring(pos)
    end
    local n, err = cstring_len(code, pos + 4)
    if not n then
      return nil, err
    end
    return 2 + n, pos + 4
  end
  return nil, 'scf: unknown bang opcode ' .. string.format('%q', string.char(letter)) ..
    ' at ' .. tostring(pos)
end

local function hash_fixed(code, start, count)
  if start < 0 or start + count > #code then
    return nil, 'scf: truncated hash operand at ' .. tostring(start)
  end
  return count
end

local function hash_operand(code, pos, mode, lit_w)
  if byte_at(code, pos + 1) == nil then
    return nil, 'scf: truncated hash opcode at ' .. tostring(pos)
  end
  local letter = byte_at(code, pos + 1)
  local function peek(i)
    local b = byte_at(code, i)
    if b == nil then
      return 0
    end
    return b
  end

  if mode == MODE_SERAPH then
    if letter == 0x65 or letter == 0x6C or letter == 0x6E
        or letter == 0x72 or letter == 0x77 then -- e l n r w
      return 0
    elseif letter == 0x67 then -- g
      if pos + 4 > #code then
        return nil, 'scf: truncated hash operand at ' .. tostring(pos)
      end
      return 2
    elseif letter == 0x69 then -- i
      local n, err = expression_len(code, pos + 2, mode, lit_w)
      if not n then
        return nil, err
      end
      return n
    end
    return nil, 'scf: unknown hash opcode ' .. string.format('%q', string.char(letter)) ..
      ' at ' .. tostring(pos)
  end

  if letter == 0x65 or letter == 0x6E then -- e n
    return 0
  elseif letter == 0x57 then -- W
    local n, err = hash_fixed(code, pos + 2, 1)
    if not n then
      return nil, err
    end
    return 1
  elseif letter == 0x67 then -- g
    local n, err = hash_fixed(code, pos + 2, 2)
    if not n then
      return nil, err
    end
    return 2
  elseif letter == 0x69 then -- i
    local n, err = expression_len(code, pos + 2, mode, lit_w)
    if not n then
      return nil, err
    end
    return n
  elseif letter == 0x62 then -- b
    local follow = peek(pos + 2)
    if follow == 0x64 then -- d
      local n, err = hash_fixed(code, pos + 2, 1)
      if not n then
        return nil, err
      end
      return 1
    elseif follow == 0x69 or follow == 0x6F then -- i o
      local n, err = hash_fixed(code, pos + 2, 2)
      if not n then
        return nil, err
      end
      return 2
    end
    local n, err = hash_fixed(code, pos + 2, 1)
    if not n then
      return nil, err
    end
    return 1
  elseif letter == 0x73 then -- s
    local n, err = hash_fixed(code, pos + 2, 1)
    if not n then
      return nil, err
    end
    return 1
  elseif letter == 0x6C then -- l
    if peek(pos + 2) == 0x69 then -- i
      local n, err = expression_len(code, pos + 3, mode, lit_w)
      if not n then
        return nil, err
      end
      return 1 + n
    end
    return 0
  elseif letter == 0x72 then -- r
    if pos + 6 <= #code
        and byte_at(code, pos + 2) == 0x65
        and byte_at(code, pos + 3) == 0x73
        and byte_at(code, pos + 4) == 0x65
        and byte_at(code, pos + 5) == 0x74 then
      return 4
    end
    return 0
  elseif letter == 0x74 then -- t
    local follow = peek(pos + 2)
    if follow == 0x77 then -- w
      local n, err = hash_fixed(code, pos + 3, 2)
      if not n then
        return nil, err
      end
      return 3
    elseif follow == 0x74 then -- t
      local n, err = hash_fixed(code, pos + 3, 1)
      if not n then
        return nil, err
      end
      return 2
    end
    local n, err = hash_fixed(code, pos + 2, 1)
    if not n then
      return nil, err
    end
    return 1
  elseif letter == 0x77 then -- w
    if peek(pos + 2) == 0x62 then -- b
      return 1
    end
    return 0
  elseif letter == 0x78 then -- x
    if peek(pos + 2) == 0x6C then -- l
      local n, err = hash_fixed(code, pos + 3, 2)
      if not n then
        return nil, err
      end
      return 3
    end
    local n, err = hash_fixed(code, pos + 2, 1)
    if not n then
      return nil, err
    end
    return 1
  end
  return nil, 'scf: unknown hash opcode ' .. string.format('%q', string.char(letter)) ..
    ' at ' .. tostring(pos)
end

local function write_length(code, pos, lit_w)
  local vals = {}
  local c = pos + 1
  if c + 4 > #code then
    return nil, nil, 'scf: truncated write at ' .. tostring(pos)
  end
  c = c + 2
  c = c + 1
  c = c + 1
  while true do
    while c < #code and byte_at(code, c) == 0x28 do -- '('
      c = c + 1
    end
    if c >= #code then
      return nil, nil, 'scf: truncated write at ' .. tostring(pos)
    end
    local ch = byte_at(code, c)
    if ch == 0x46 then -- 'F'
      c = c + 3
    elseif ch == 0x56 then -- 'V'
      c = c + 1
      if c + lit_w > #code then
        return nil, nil, 'scf: truncated write at ' .. tostring(pos)
      end
      local val = 0
      for _ = 1, lit_w do
        val = (val << 8) | byte_at(code, c)
        c = c + 1
      end
      vals[#vals + 1] = val
    else
      c = c + 1
    end
    if c >= #code then
      return nil, nil, 'scf: truncated write at ' .. tostring(pos)
    end
    local op = byte_at(code, c)
    c = c + 1
    while c < #code and byte_at(code, c) == 0x29 do -- ')'
      c = c + 1
    end
    if op == 0 then
      return c - pos, vals
    end
    if c >= #code then
      return nil, nil, 'scf: truncated write at ' .. tostring(pos)
    end
  end
end

local function walk_code(code, mode)
  local w = { instrs = {}, strs = {}, prefixes = {}, bigV = false }
  local lit_w = 1
  if mode == MODE_WORD then
    lit_w = 2
  end
  local pos = 0
  while pos < #code do
    local ch = byte_at(code, pos)
    if ch == OP_BANG then
      local n, s_or_err = bang_operand(code, pos, mode)
      if n == nil then
        return nil, s_or_err
      end
      local s = s_or_err
      local idx = -1
      if s and s >= 0 then
        idx = #w.strs + 1
        w.strs[idx] = {
          letter = byte_at(code, pos + 1),
          strOff = s,
          rawLen = n - (s - pos - 2),
        }
        if mode ~= MODE_SERAPH and byte_at(code, pos + 1) == 0x73 then -- 's'
          local a = byte_at(code, s - 3) or 0
          local b = byte_at(code, s - 2) or 0
          local c = byte_at(code, s - 1) or 0
          w.prefixes[#w.prefixes + 1] = a | (b << 8) | (c << 16)
        end
      end
      w.instrs[#w.instrs + 1] = { start = pos, length = 2 + n, strIdx = idx }
      pos = pos + 2 + n
    elseif ch == OP_HASH then
      local n, err = hash_operand(code, pos, mode, lit_w)
      if n == nil then
        return nil, err
      end
      w.instrs[#w.instrs + 1] = { start = pos, length = 2 + n, strIdx = -1 }
      pos = pos + 2 + n
    elseif ch == OP_LABEL then
      w.instrs[#w.instrs + 1] = { start = pos, length = 1, strIdx = -1 }
      pos = pos + 1
    elseif ch == OP_WRITE then
      if mode == MODE_SERAPH then
        if pos + 6 > #code then
          return nil, 'scf: truncated write at ' .. tostring(pos)
        end
        w.instrs[#w.instrs + 1] = { start = pos, length = 6, strIdx = -1 }
        pos = pos + 6
      else
        local n, vals, err = write_length(code, pos, lit_w)
        if not n then
          return nil, err or 'scf: truncated write at ' .. tostring(pos)
        end
        for _, v in ipairs(vals) do
          if v > 0xFF then
            w.bigV = true
          end
        end
        w.instrs[#w.instrs + 1] = { start = pos, length = n, strIdx = -1 }
        pos = pos + n
      end
    elseif ch == OP_LATCH then
      if pos + 3 > #code then
        return nil, 'scf: truncated latch at ' .. tostring(pos)
      end
      w.instrs[#w.instrs + 1] = { start = pos, length = 3, strIdx = -1 }
      pos = pos + 3
    else
      w.instrs[#w.instrs + 1] = { start = pos, length = 1, strIdx = -1 }
      pos = pos + 1
    end
  end
  return w
end

local function valid_prefixes(p)
  if #p == 0 then
    return false
  end
  local seen = {}
  for _, v in ipairs(p) do
    if v < 0 or v > MAX_MESSAGE_BIT or seen[v] then
      return false
    end
    seen[v] = true
  end
  return true
end

local function pick_width(byte_w, word_w)
  if byte_w and word_w then
    if word_w.bigV then
      return byte_w.instrs, byte_w.strs
    end
    return word_w.instrs, word_w.strs
  end
  if byte_w then
    return byte_w.instrs, byte_w.strs
  end
  if word_w then
    return word_w.instrs, word_w.strs
  end
  return nil, nil
end

local function detect_code(code)
  local seraph_w, seraph_err = walk_code(code, MODE_SERAPH)
  local byte_w, byte_err = walk_code(code, MODE_BYTE)
  local word_w, word_err = walk_code(code, MODE_WORD)

  if seraph_w then
    if byte_w and valid_prefixes(byte_w.prefixes) then
      local instrs, strs = pick_width(byte_w, word_w)
      return instrs, strs
    end
    if word_w and valid_prefixes(word_w.prefixes) then
      return word_w.instrs, word_w.strs
    end
    return seraph_w.instrs, seraph_w.strs
  end
  if byte_w or word_w then
    local instrs, strs = pick_width(byte_w, word_w)
    if instrs then
      return instrs, strs
    end
  end
  -- Every walk failed: mirror the Go diagnostic priority (SERAPH first).
  return nil, seraph_err or byte_err or word_err
end

local function split_pool(pool, offsets)
  local n = #offsets
  local items = {}
  local seen = {}
  for i, o in ipairs(offsets) do
    local off = o
    if off < 0 or off >= #pool then
      return nil, 'scf: pool offset ' .. tostring(off) .. ' out of range'
    end
    if seen[off] ~= nil then
      return nil, 'scf: duplicate pool offset ' .. tostring(off)
    end
    seen[off] = i
    if i > 1 and off < offsets[i - 1] then
      return nil, 'scf: pool offsets out of order at entry ' .. tostring(i - 1)
    end
  end
  for i, o in ipairs(offsets) do
    local off = o
    local stop = #pool
    if i + 1 <= n then
      stop = offsets[i + 1]
    end
    local seg = slice(pool, off, stop)
    if #seg < 2 then
      return nil, 'scf: pool entry ' .. tostring(i - 1) .. ' too short'
    end
    local flag = byte_at(seg, 0)
    local rest = seg:sub(2)
    local nul = rest:find('\0', 1, true)
    if nul == nil then
      return nil, 'scf: pool entry ' .. tostring(i - 1) .. ' unterminated'
    end
    nul = nul - 1 -- make 0-based
    local after = rest:sub(nul + 2)
    local expr = nil
    if flag == 0 then
      local k = 0
      local done = false
      while k < #after do
        local ch = byte_at(after, k)
        if ch == OP_WRITE then
          if k + 6 > #after then
            return nil, 'scf: pool entry ' .. tostring(i - 1) .. ' truncated expression'
          end
          k = k + 6
        elseif ch == OP_LABEL then
          expr = after:sub(1, k)
          after = after:sub(k + 2)
          done = true
          break
        else
          k = k + 1
        end
      end
      if not done then
        return nil, 'scf: pool entry ' .. tostring(i - 1) .. ' unterminated expression'
      end
    end
    if #after ~= 0 then
      return nil, 'scf: pool entry ' .. tostring(i - 1) .. ' has trailing bytes'
    end
    items[i] = { flag = flag, text = rest:sub(1, nul), expr = expr }
  end
  return items
end

-- ───────────────────────── text helpers ─────────────────────────

local function valid_utf8(s)
  local i = 0
  local n = #s
  while i < n do
    local c = byte_at(s, i)
    if c < 0x80 then
      i = i + 1
    elseif c >= 0xC2 and c <= 0xDF then
      local c1 = byte_at(s, i + 1)
      if c1 == nil or c1 < 0x80 or c1 > 0xBF then
        return false
      end
      i = i + 2
    elseif c == 0xE0 then
      local c1 = byte_at(s, i + 1)
      local c2 = byte_at(s, i + 2)
      if c1 == nil or c2 == nil or c1 < 0xA0 or c1 > 0xBF
          or c2 < 0x80 or c2 > 0xBF then
        return false
      end
      i = i + 3
    elseif c >= 0xE1 and c <= 0xEC then
      local c1 = byte_at(s, i + 1)
      local c2 = byte_at(s, i + 2)
      if c1 == nil or c2 == nil or c1 < 0x80 or c1 > 0xBF
          or c2 < 0x80 or c2 > 0xBF then
        return false
      end
      i = i + 3
    elseif c == 0xED then
      local c1 = byte_at(s, i + 1)
      local c2 = byte_at(s, i + 2)
      if c1 == nil or c2 == nil or c1 < 0x80 or c1 > 0x9F
          or c2 < 0x80 or c2 > 0xBF then
        return false
      end
      i = i + 3
    elseif c >= 0xEE and c <= 0xEF then
      local c1 = byte_at(s, i + 1)
      local c2 = byte_at(s, i + 2)
      if c1 == nil or c2 == nil or c1 < 0x80 or c1 > 0xBF
          or c2 < 0x80 or c2 > 0xBF then
        return false
      end
      i = i + 3
    elseif c == 0xF0 then
      local c1 = byte_at(s, i + 1)
      local c2 = byte_at(s, i + 2)
      local c3 = byte_at(s, i + 3)
      if c1 == nil or c2 == nil or c3 == nil or c1 < 0x90 or c1 > 0xBF
          or c2 < 0x80 or c2 > 0xBF or c3 < 0x80 or c3 > 0xBF then
        return false
      end
      i = i + 4
    elseif c >= 0xF1 and c <= 0xF3 then
      local c1 = byte_at(s, i + 1)
      local c2 = byte_at(s, i + 2)
      local c3 = byte_at(s, i + 3)
      if c1 == nil or c2 == nil or c3 == nil or c1 < 0x80 or c1 > 0xBF
          or c2 < 0x80 or c2 > 0xBF or c3 < 0x80 or c3 > 0xBF then
        return false
      end
      i = i + 4
    elseif c == 0xF4 then
      local c1 = byte_at(s, i + 1)
      local c2 = byte_at(s, i + 2)
      local c3 = byte_at(s, i + 3)
      if c1 == nil or c2 == nil or c3 == nil or c1 < 0x80 or c1 > 0x8F
          or c2 < 0x80 or c2 > 0xBF or c3 < 0x80 or c3 > 0xBF then
        return false
      end
      i = i + 4
    else
      return false
    end
  end
  return true
end

local function resolve_encoding(raw)
  local cands = {}
  local function add(enc)
    if enc == nil or enc == '' then
      return
    end
    for _, v in ipairs(cands) do
      if v == enc then
        return
      end
    end
    cands[#cands + 1] = enc
  end

  add(text.detect(raw))
  add('cp932')
  add('gbk')
  if valid_utf8(raw) then
    add('utf8')
  end

  for _, enc in ipairs(cands) do
    local decoded = text.decode(raw, enc)
    local back = select(1, text.encode(decoded, enc))
    if back ~= nil and back == raw then
      return decoded, enc
    end
  end
  return nil, 'scf: text has no stable encoding'
end

local function decode_text(raw, code_area)
  if code_area and raw:find('\255', 1, true) then
    return nil, 'scf: text operand contains filler bytes'
  end
  return resolve_encoding(raw)
end

local function encode_text(value, enc)
  local out, err = text.encode(value, enc)
  if out == nil and text.canonical(enc) ~= 'utf8' then
    out, err = text.encode(value, 'utf8')
  end
  if out == nil then
    return nil, 'scf: cannot encode text as ' .. tostring(enc) .. ': ' .. tostring(err)
  end
  if out:find('\255', 1, true) then
    return nil, 'scf: encoded text contains forbidden byte'
  end
  return out
end

local function dominant_encoding(encs)
  if #encs == 0 then
    return 'cp932'
  end
  local counts = {}
  local best = encs[1]
  for _, enc in ipairs(encs) do
    counts[enc] = (counts[enc] or 0) + 1
    if counts[enc] > (counts[best] or 0) then
      best = enc
    end
  end
  return best
end

-- ───────────────────────── parse ─────────────────────────

local function parse(data)
  local h, err = read_header(data)
  if not h then
    return nil, err
  end
  if not transfer_count_ok(h) then
    return nil, 'scf: invalid transfer count ' .. tostring(h.transfers) ..
      ' for ' .. tostring(h.entries) .. ' entries'
  end
  if h.codeLen <= 0 then
    return nil, 'scf: empty code area'
  end
  local total = 10 + 6 * h.entries + 2 * h.entries + 4 * h.transfers
    + 2 * h.jumpCount + h.poolSize + h.codeLen
  if total ~= #data then
    return nil, 'scf: length mismatch, header describes ' .. tostring(total) ..
      ' but data has ' .. tostring(#data)
  end

  local st = { h = h, base = 0, prefix = '' }
  local pos = 10
  st.entryVals = {}
  for i = 1, 3 * h.entries do
    local v = u16_at(data, pos)
    if v == nil then
      return nil, 'scf: truncated entry table'
    end
    st.entryVals[i] = v
    pos = pos + 2
  end
  st.poolOff = {}
  for i = 1, h.entries do
    local v = u16_at(data, pos)
    if v == nil then
      return nil, 'scf: truncated pool offset table'
    end
    st.poolOff[i] = v
    pos = pos + 2
  end
  st.transfer = slice(data, pos, pos + 4 * h.transfers)
  pos = pos + 4 * h.transfers
  st.jump = {}
  for i = 1, h.jumpCount do
    local v = u16_at(data, pos)
    if v == nil then
      return nil, 'scf: truncated jump table'
    end
    if v > h.codeLen then
      return nil, 'scf: jump target ' .. tostring(v) .. ' out of range'
    end
    st.jump[i] = v
    pos = pos + 2
  end
  if h.transfers > 0 and h.jumpCount > 0 then
    for t = 0, h.transfers - 1 do
      local base = u16_at(st.transfer, 4 * t + 2)
      if base == nil then
        return nil, 'scf: truncated transfer table'
      end
      if base >= h.jumpCount then
        return nil, 'scf: transfer base ' .. tostring(base) .. ' out of range'
      end
    end
  end
  st.pool = slice(data, pos, pos + h.poolSize)
  pos = pos + h.poolSize
  st.code = slice(data, pos, pos + h.codeLen)
  if #st.code ~= h.codeLen then
    return nil, 'scf: truncated code area'
  end
  local instrs, strs = detect_code(st.code)
  if not instrs then
    return nil, strs
  end
  st.instrs = instrs
  st.strs = strs
  local items, ierr = split_pool(st.pool, st.poolOff)
  if not items then
    return nil, ierr
  end
  st.items = items
  return st
end

-- ───────────────────────── unit construction ─────────────────────────

local function build_units(st, prefix)
  local units = {}
  local pool_encs = {}
  local code_encs = {}
  st.poolIDs = {}
  st.codeIDs = {}

  for i, item in ipairs(st.items) do
    local decoded, enc = decode_text(item.text, false)
    if not decoded then
      return nil, enc
    end
    pool_encs[i] = enc
    local id = string.format('%spool/%d', prefix, i - 1)
    st.poolIDs[i] = id
    units[#units + 1] = { id = id, kind = 'choice', text = decoded }
  end

  for k, slot in ipairs(st.strs) do
    local raw = slice(st.code, slot.strOff, slot.strOff + slot.rawLen - 1)
    local decoded, enc = decode_text(raw, true)
    if not decoded then
      return nil, enc
    end
    code_encs[k] = enc
    local id = string.format('%scode/%d', prefix, k - 1)
    st.codeIDs[k] = id
    local kind = 'message'
    if slot.letter == 0x70 then -- 'p'
      kind = 'raw'
    end
    units[#units + 1] = { id = id, kind = kind, text = decoded }
  end
  return units, pool_encs, code_encs
end

-- ───────────────────────── sections ─────────────────────────

local function build_sections(st, prefix, base, pool_encs, code_encs)
  local sections = {}
  local rel = base
  local function add(sec)
    sec._scf = st
    sections[#sections + 1] = sec
  end

  add({
    kind = 'values',
    name = SEC_HEADER,
    offset = rel,
    values = {
      st.h.entries, st.h.poolSize, st.h.jumpCount, st.h.codeLen, st.h.transfers,
    },
  })
  rel = rel + 10

  if st.h.entries > 0 then
    local values = {}
    for i = 1, 3 * st.h.entries do
      values[i] = st.entryVals[i]
    end
    add({
      kind = 'values',
      name = SEC_ENTRIES,
      offset = rel,
      size = 6 * st.h.entries,
      values = values,
    })
    rel = rel + 6 * st.h.entries

    local offsets = {}
    for i = 1, st.h.entries do
      offsets[i] = st.poolOff[i]
    end
    add({
      kind = 'values',
      name = SEC_POOL_OFFSETS,
      offset = rel,
      size = 2 * st.h.entries,
      values = offsets,
    })
    rel = rel + 2 * st.h.entries
  end

  add({
    kind = 'bytes',
    name = SEC_TRANSFER,
    offset = rel,
    size = #st.transfer,
    data = st.transfer,
  })
  rel = rel + 4 * st.h.transfers

  if st.h.jumpCount > 0 then
    local values = {}
    for i = 1, st.h.jumpCount do
      values[i] = st.jump[i]
    end
    add({
      kind = 'values',
      name = SEC_JUMP,
      offset = rel,
      size = 2 * st.h.jumpCount,
      values = values,
    })
    rel = rel + 2 * st.h.jumpCount
  end

  if st.h.entries > 0 then
    add({
      kind = 'strings',
      name = SEC_POOL,
      offset = rel,
      size = st.h.poolSize,
      encoding = dominant_encoding(pool_encs),
      unitSize = 1,
      ids = st.poolIDs,
    })
    rel = rel + st.h.poolSize
  end

  add({
    kind = 'code',
    name = SEC_CODE,
    offset = rel,
    size = st.h.codeLen,
    data = st.code,
    encoding = dominant_encoding(code_encs),
    ids = st.codeIDs,
  })
  return sections
end

-- ───────────────────────── public decode/encode ─────────────────────────

function M.decode_at(data, prefix, base)
  prefix = prefix or ''
  local st, err = parse(data)
  if not st then
    return nil, err
  end
  st.prefix = prefix
  st.base = base or 0
  local units, pool_encs, code_encs = build_units(st, prefix)
  if not units then
    return nil, pool_encs
  end
  st.poolEncs = pool_encs
  st.codeEncs = code_encs
  local sections = build_sections(st, prefix, st.base, pool_encs, code_encs)
  local encs = {}
  for _, sec in ipairs(sections) do
    if sec.name == SEC_POOL or sec.name == SEC_CODE then
      if sec.encoding and sec.encoding ~= '' then
        encs[#encs + 1] = sec.encoding
      end
    end
  end
  return units, sections, dominant_encoding(encs)
end

function M.looks_like(data)
  local units = M.decode_at(data, '', 0)
  return units ~= nil
end

function M.encoding_of_sections(sections)
  local encs = {}
  for _, sec in ipairs(sections or {}) do
    if sec.encoding and sec.encoding ~= '' then
      encs[#encs + 1] = sec.encoding
    end
  end
  return dominant_encoding(encs)
end

function M.want_encoding(doc, target)
  local t = tostring(target or '')
  if t ~= '' and t:lower() ~= 'auto' then
    return text.canonical(t)
  end
  return text.canonical(tostring(doc.encoding or ''))
end

-- Standalone SCF encode: only override the per-slot encoding when the target
-- actually differs from the container's dominant encoding.
function M.override_for(doc, target)
  local dom = M.encoding_of_sections(doc.sections)
  local want = M.want_encoding(doc, target)
  if want == '' or want == dom then
    return ''
  end
  return want
end

local function find_state(sections)
  for _, sec in ipairs(sections or {}) do
    if sec._scf then
      return sec._scf
    end
  end
  return nil
end

local function containing_start(instrs, off)
  local start = instrs[1].start
  for _, ins in ipairs(instrs) do
    if ins.start > off then
      break
    end
    start = ins.start
  end
  return start
end

function M.encode_parts(units, sections, override)
  local st = find_state(sections)
  if not st then
    return nil, 'scf: missing container state'
  end
  local hs = st.h
  local h0 = hs.entries
  local h2 = hs.jumpCount
  local h4 = hs.transfers
  if h0 < 0 or h0 > 0xFFFF then
    return nil, 'scf: header value out of range'
  end
  if h2 < 0 or h2 > 0xFFFF or h4 < 0 or h4 > 0xFFFF then
    return nil, 'scf: header value out of range'
  end

  local text_of = {}
  for _, u in ipairs(units) do
    if text_of[u.id] ~= nil then
      return nil, 'scf: duplicate unit ' .. tostring(u.id)
    end
    text_of[u.id] = u.text
  end

  if h0 > 0 then
    if #st.entryVals ~= 3 * h0 then
      return nil, 'scf: bad entries section'
    end
    if #st.poolOff ~= h0 then
      return nil, 'scf: bad pool offsets section'
    end
  end
  if #st.transfer ~= 4 * h4 then
    return nil, 'scf: bad transfer section'
  end
  if #st.jump ~= h2 then
    return nil, 'scf: bad jump section'
  end

  local pool_ids = {}
  local pool_flags = {}
  local pool_exprs = {}
  if h0 > 0 then
    if #st.poolIDs ~= h0 then
      return nil, 'scf: bad pool section'
    end
    for i = 1, h0 do
      local item = st.items[i]
      if not item then
        return nil, 'scf: bad pool section'
      end
      pool_ids[i] = st.poolIDs[i]
      pool_flags[i] = item.flag
      pool_exprs[i] = item.expr
    end
  end

  if #st.strs ~= #st.codeIDs then
    return nil, 'scf: code strings count mismatch'
  end
  for _, id in ipairs(st.codeIDs) do
    if text_of[id] == nil then
      return nil, 'scf: missing unit ' .. tostring(id)
    end
  end

  local pool = {}
  local new_offs = {}
  local pool_len = 0
  for i, id in ipairs(pool_ids) do
    local value = text_of[id]
    if value == nil then
      return nil, 'scf: missing unit ' .. tostring(id)
    end
    local enc = st.poolEncs[i]
    if override ~= '' then
      enc = override
    end
    local raw, err = encode_text(value, enc)
    if not raw then
      return nil, err
    end
    if pool_len + 1 + #raw + 1 > 0xFFFF then
      return nil, 'scf: pool too large'
    end
    new_offs[i] = pool_len
    pool[#pool + 1] = string.char(pool_flags[i])
    pool[#pool + 1] = raw
    pool[#pool + 1] = '\0'
    pool_len = pool_len + 1 + #raw + 1
    if pool_flags[i] == 0 then
      pool[#pool + 1] = pool_exprs[i] or ''
      pool[#pool + 1] = string.char(OP_LABEL)
      pool_len = pool_len + #(pool_exprs[i] or '') + 1
    end
  end

  local slot_text = {}
  for k, id in ipairs(st.codeIDs) do
    local enc = st.codeEncs[k]
    if override ~= '' then
      enc = override
    end
    local raw, err = encode_text(text_of[id], enc)
    if not raw then
      return nil, err
    end
    slot_text[k] = raw
  end

  local new_code = {}
  local new_start = {}
  local code_len = 0
  for _, ins in ipairs(st.instrs) do
    new_start[ins.start] = code_len
    if ins.strIdx < 0 then
      local chunk = slice(st.code, ins.start, ins.start + ins.length)
      new_code[#new_code + 1] = chunk
      code_len = code_len + #chunk
    else
      local slot = st.strs[ins.strIdx]
      local head = slice(st.code, ins.start, slot.strOff)
      new_code[#new_code + 1] = head
      new_code[#new_code + 1] = slot_text[ins.strIdx]
      new_code[#new_code + 1] = '\0'
      code_len = code_len + #head + #slot_text[ins.strIdx] + 1
    end
  end
  local new_code_str = table.concat(new_code)
  if code_len > 0xFFFF then
    return nil, 'scf: code too large'
  end

  local new_jump = {}
  for i, t in ipairs(st.jump) do
    local src = containing_start(st.instrs, t)
    local ns = new_start[src]
    if ns == nil then
      return nil, 'scf: jump target ' .. tostring(t) .. ' unmappable'
    end
    ns = ns + (t - src)
    if ns < 0 or ns > #new_code_str then
      return nil, 'scf: remapped jump ' .. tostring(ns) .. ' out of range'
    end
    new_jump[i] = ns
  end

  local pool_str = table.concat(pool)
  local out = {}
  put16(out, h0)
  put16(out, #pool_str)
  put16(out, h2)
  put16(out, #new_code_str)
  put16(out, h4)
  for i = 1, #st.entryVals do
    put16(out, st.entryVals[i])
  end
  for i = 1, #new_offs do
    put16(out, new_offs[i])
  end
  out[#out + 1] = st.transfer
  for i = 1, #new_jump do
    put16(out, new_jump[i])
  end
  out[#out + 1] = pool_str
  out[#out + 1] = new_code_str
  return table.concat(out)
end

return M
