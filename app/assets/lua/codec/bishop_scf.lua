-- Bishop SCF container codec (Lua port of kernel/brand/bishop/scf).
--
-- SCF holds two independent text stores in one file: a pool of choice strings
-- (one unit per entry) and a bytecode area whose bang operands are in-place
-- message strings. Bytecode is walked with three possible dialects (SERAPH,
-- byte-wide and word-wide literals); the first dialect that validates wins, so
-- rewriting the strings preserves every other instruction byte verbatim.
--
-- The container parse/walk/encode machinery lives in bishop_scf_parts so the
-- DSK codec can decode many SCF entries without re-entering this module.
local text = require('codec.text')
local parts = require('codec.bishop_scf_parts')

local M = {}

local FEATURE_ID = 'bishop.scf'
local FEATURE_NAME = 'Bishop-Scf'
local FORMAT_NAME = 'SCF'
local DOC_VERSION = '1'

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
  if lower:sub(-9) == '.scf.json' then
    if doc_feature_matches(bytes or '') then
      return FORMAT_NAME
    end
    return nil
  end
  if lower:sub(-4) == '.scf' then
    if parts.looks_like(bytes or '') then
      return FORMAT_NAME
    end
  end
  return nil
end

-- Decode an SCF buffer into a document table, or return a Lua error string.
local function decode(bytes, path, context)
  context = context or {}
  local units, sections = parts.decode_at(bytes, '', 0)
  if not units then
    return nil, tostring(sections)
  end
  return {
    id = FEATURE_ID,
    feature = FEATURE_ID,
    format = FORMAT_NAME,
    version = DOC_VERSION,
    encoding = parts.encoding_of_sections(sections),
    units = units,
    sections = sections,
    meta = {
      values = { source = tostring(context.source or path or '') },
    },
  }
end

local function encode(doc, target_encoding)
  if type(doc) ~= 'table' then
    return nil, 'scf: nil document'
  end
  if doc.id ~= nil and doc.id ~= FEATURE_ID and doc.feature ~= FEATURE_ID then
    return nil, 'not mine'
  end
  local override = parts.override_for(doc, target_encoding)
  return parts.encode_parts(doc.units or {}, doc.sections or {}, override)
end

M.id = FEATURE_ID
M.name = FEATURE_NAME
M.suffix = '.scf'
M.probe = probe
M.decode = decode
M.encode = encode

return M
