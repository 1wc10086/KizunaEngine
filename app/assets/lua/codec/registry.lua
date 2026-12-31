-- Translation codec registry.
--
-- Owns format detection and document lifecycle so translation_host.lua only
-- forwards four operations. Codec modules are ordinary Lua modules:
--
--   codec.bishop_scriptbin   -> ARRAY of two entries (BSScript, BSXScript)
--   codec.bishop_bdt / bishop_scs / bishop_scf / bishop_dsk
--   codec.emon_eme / overdose_asb / overdose_arc
--                            -> a single entry table each
--
-- Entry shape:
--   { id, name, suffix, sidecarSuffix?, probe(path, bytes),
--     decode(bytes, path, context), encode(doc, targetEncoding) }
--
-- Document is whatever the codec returned, with these registry guarantees:
--   * doc.feature / doc.id address the owning feature
--   * doc.units is an array of { id, kind, text, speaker?, prefix?, suffix? }
--     plus any private fields the codec stored; registry never rewrites them
--   * doc._featureId, doc._entry, doc._path and the original bytes live in
--     private fields so encode() can dispatch without a JSON hop
--
-- Legacy `.json` documents (`.dat.json`, `.scf.json`, ...) are handled here as
-- native JSON translation: the JSON object is parsed with host.json_decode,
-- its `units` array is exposed for translation, and encode() serializes the
-- same object (metadata preserved) with host.json_encode. A JSON file without
-- a `feature` string and a `units` array is not treated as a document; binary
-- probing is never applied to a `.json` path, so a corrupt/unknown JSON file
-- yields an empty detection result instead of a corrupt binary rewrite.

local text = require('codec.text')

local M = {}

local MODULE_NAMES = {
  'codec.bishop_scriptbin',
  'codec.bishop_bdt',
  'codec.bishop_scs',
  'codec.bishop_scf',
  'codec.bishop_dsk',
  'codec.emon_eme',
  'codec.overdose_asb',
  'codec.overdose_arc',
}

local ENTRIES = {}
local BY_ID = {}
local LOAD_ERRORS = {}

local function is_entry(value)
  return type(value) == 'table'
    and type(value.id) == 'string'
    and type(value.name) == 'string'
    and type(value.probe) == 'function'
    and type(value.decode) == 'function'
    and type(value.encode) == 'function'
end

local function add_entry(entry)
  if not is_entry(entry) then
    return
  end
  if BY_ID[entry.id] ~= nil then
    return
  end
  ENTRIES[#ENTRIES + 1] = entry
  BY_ID[entry.id] = entry
end

for _, module_name in ipairs(MODULE_NAMES) do
  local ok, loaded = pcall(require, module_name)
  if ok and loaded ~= nil then
    if loaded[1] ~= nil then
      -- ARRAY of entries (Bishop scriptbin).
      for _, entry in ipairs(loaded) do
        add_entry(entry)
      end
    else
      add_entry(loaded)
    end
  elseif not ok then
    LOAD_ERRORS[#LOAD_ERRORS + 1] = module_name .. ': ' .. tostring(loaded)
  end
end

M.load_errors = LOAD_ERRORS

-- Fail fast: a translation run must never silently lose a format because one
-- module failed to preload. CI preloads every assets/lua module, so reaching
-- here with errors means packaging or a require name is wrong.
do
  local expected = {
    'bishop.bsscript', 'bishop.bsxscript', 'bishop.bdt', 'bishop.scs',
    'bishop.scf', 'bishop.dsk', 'emonengine.eme', 'overdose.asb', 'overdose.arc',
  }
  local problems = {}
  for _, message in ipairs(LOAD_ERRORS) do
    problems[#problems + 1] = message
  end
  for _, id in ipairs(expected) do
    if BY_ID[id] == nil then
      problems[#problems + 1] = 'missing codec entry: ' .. id
    end
  end
  if #problems > 0 then
    error('codec.registry: incomplete codec set:\n' .. table.concat(problems, '\n'), 0)
  end
end

local function lower(value)
  return type(value) == 'string' and value:lower() or ''
end

local function ends_with(value, suffix)
  return #value >= #suffix and value:sub(#value - #suffix + 1) == suffix
end

local function basename(path)
  local value = tostring(path or '')
  local slash = value:match('[^/\\]*$')
  return slash or value
end

-- ───────────────────────── detection ─────────────────────────

local function host_json_decode(bytes)
  local host = rawget(_G, 'host')
  if host == nil or type(host.json_decode) ~= 'function' then
    return nil
  end
  local ok, decoded = pcall(host.json_decode, bytes)
  if not ok or decoded == nil then
    return nil
  end
  if type(decoded) ~= 'table' then
    return nil
  end
  return decoded
end

local function is_json_document(decoded)
  if type(decoded) ~= 'table' then
    return false
  end
  if type(decoded.feature) ~= 'string' or decoded.feature == '' then
    return false
  end
  if type(decoded.units) ~= 'table' then
    return false
  end
  -- Require at least one array element with a string id (empty docs still pass
  -- when the array is empty, but a random object map of units does not).
  for key in pairs(decoded.units) do
    if type(key) ~= 'number' then
      return false
    end
  end
  return true
end

local function detect_json(path, bytes)
  if not ends_with(lower(path), '.json') then
    return nil
  end
  if type(bytes) ~= 'string' then
    return nil
  end
  local decoded = host_json_decode(bytes)
  if not is_json_document(decoded) then
    return nil
  end
  local feature_id = decoded.feature
  local entry = BY_ID[feature_id]
  local format = decoded.format
  if type(format) ~= 'string' or format == '' then
    format = 'json'
  end
  local name = entry ~= nil and entry.name or feature_id
  return {
    { featureId = feature_id, format = format, name = name, json = true },
  }
end

function M.detect(path, bytes)
  if type(bytes) ~= 'string' then
    return {}
  end
  local json = detect_json(path, bytes)
  if json ~= nil then
    return json
  end
  -- A `.json` path is never probed as a binary container: only a valid
  -- translation document (or nothing) can come out of it.
  if ends_with(lower(path), '.json') then
    return {}
  end
  local lower_path = lower(path)
  -- Candidate filtering mirrors core.detectFile: an entry is only asked to
  -- probe when the path carries its declared suffix. Without this, codecs
  -- whose probe has no magic to inspect (BDT returns its format for any
  -- non-JSON path) would claim unrelated files.
  local candidates = {}
  for _, entry in ipairs(ENTRIES) do
    local suffix = lower(entry.suffix)
    if suffix ~= '' and ends_with(lower_path, suffix) then
      candidates[#candidates + 1] = entry
    end
  end
  -- Longest suffix first, matching core.detect's suffix-length ordering.
  table.sort(candidates, function(a, b)
    local la, lb = #lower(a.suffix), #lower(b.suffix)
    if la ~= lb then
      return la > lb
    end
    return a.id < b.id
  end)

  local out = {}
  local seen = {}
  for _, entry in ipairs(candidates) do
    local ok, format = pcall(entry.probe, path, bytes)
    if ok and format ~= nil and format ~= false then
      if format == true then
        format = entry.suffix or 'binary'
      end
      format = tostring(format)
      local key = entry.id .. '\0' .. format
      if not seen[key] then
        seen[key] = true
        out[#out + 1] = {
          featureId = entry.id,
          format = format,
          name = entry.name,
        }
      end
    end
  end
  return out
end

function M.features()
  local out = {}
  for _, entry in ipairs(ENTRIES) do
    out[#out + 1] = {
      featureId = entry.id,
      name = entry.name,
      suffix = entry.suffix,
      sidecarSuffix = entry.sidecarSuffix,
    }
  end
  return out
end

function M.codec(feature_id)
  return BY_ID[feature_id]
end

-- Generic sidecar extension for a feature, consumed by the Dart host's
-- findSidecar helper. nil means the format is single-file.
function M.sidecar_suffix(feature_id)
  local entry = BY_ID[feature_id]
  if entry == nil then
    return nil
  end
  local suffix = entry.sidecarSuffix
  if type(suffix) ~= 'string' or suffix == '' then
    return nil
  end
  return suffix
end

-- ───────────────────────── open ─────────────────────────

local function json_document(feature_id, path, bytes, decoded)
  local units = {}
  for index, source in ipairs(decoded.units) do
    if type(source) == 'table' then
      local unit = source
      if type(unit.id) ~= 'string' then
        error(string.format('%s: units[%d] has no string id', feature_id, index), 0)
      end
      -- Keep the parsed table itself so every extra field survives the
      -- round-trip; only `text` is ever replaced by apply().
      units[#units + 1] = unit
    end
  end
  return {
    id = feature_id,
    feature = feature_id,
    format = type(decoded.format) == 'string' and decoded.format or 'json',
    version = tostring(decoded.version or ''),
    encoding = type(decoded.encoding) == 'string' and decoded.encoding or 'utf8',
    units = units,
    sections = decoded.sections or {},
    meta = decoded.meta or {},
    _featureId = feature_id,
    _json = decoded,
    _path = tostring(path or ''),
  }
end

local function normalize_document(doc, entry, path, bytes)
  if type(doc) ~= 'table' then
    error(entry.id .. ': decode returned no document', 0)
  end
  doc.feature = doc.feature or entry.id
  doc.id = doc.id or entry.id
  if type(doc.units) ~= 'table' then
    doc.units = {}
  end
  doc._featureId = entry.id
  doc._entry = entry
  doc._path = tostring(path or '')
  if doc._bytes == nil and type(bytes) == 'string' then
    doc._bytes = bytes
  end
  return doc
end

function M.open(feature_id, path, bytes, sidecar_bytes)
  if type(feature_id) ~= 'string' or feature_id == '' then
    error('codec.registry: open needs a feature id', 0)
  end
  if type(bytes) ~= 'string' then
    error('codec.registry: open needs the file bytes', 0)
  end
  if sidecar_bytes ~= nil and type(sidecar_bytes) ~= 'string' then
    error('codec.registry: sidecar bytes must be a string or nil', 0)
  end

  -- Legacy JSON documents are format-agnostic here: the JSON schema is the
  -- document, so we only need the decoded object, not a binary codec.
  if ends_with(lower(path), '.json') then
    local decoded = host_json_decode(bytes)
    if not is_json_document(decoded) then
      error(string.format('codec.registry: %s is not a translation document',
        tostring(basename(path))), 0)
    end
    if decoded.feature ~= feature_id then
      error(string.format('codec.registry: %s declares feature %q, not %q',
        tostring(basename(path)), decoded.feature, feature_id), 0)
    end
    return json_document(feature_id, path, bytes, decoded)
  end

  local entry = BY_ID[feature_id]
  if entry == nil then
    error('codec.registry: no codec for ' .. feature_id, 0)
  end

  local context = {
    source = tostring(path or ''),
    name = basename(path),
  }
  if entry.sidecarSuffix ~= nil and sidecar_bytes ~= nil then
    context.sidecar = sidecar_bytes
  end

  local ok, doc, err = pcall(entry.decode, bytes, path, context)
  if not ok then
    error(entry.id .. ': ' .. tostring(doc), 0)
  end
  if doc == nil then
    error(entry.id .. ': ' .. tostring(err), 0)
  end
  return normalize_document(doc, entry, path, bytes)
end

-- ───────────────────────── apply ─────────────────────────

-- Walk one encoded UTF-8 sequence for the model-output guard. Returns the
-- codepoint (or 0 for NUL) and the next index; nil when malformed. Kept local
-- so this module does not depend on codec.text internals.
local function guard_step(s, i)
  local n = #s
  local b = s:byte(i)
  if b == nil then
    return nil, i
  end
  if b < 0x80 then
    return b, i + 1
  end
  local function cont(k)
    local c = s:byte(k)
    return c ~= nil and c >= 0x80 and c <= 0xBF
  end
  if b >= 0xC2 and b <= 0xDF then
    if not cont(i + 1) then return nil, i end
    return 0x80, i + 2
  end
  if b >= 0xE0 and b <= 0xEF then
    if not cont(i + 1) or not cont(i + 2) then return nil, i end
    return 0x800, i + 3
  end
  if b >= 0xF0 and b <= 0xF4 then
    if not cont(i + 1) or not cont(i + 2) or not cont(i + 3) then return nil, i end
    return 0x10000, i + 4
  end
  return nil, i
end

-- Validate one translated unit before it can be applied. This is the single
-- guard shared with translation_host:
--   * must be valid UTF-8, with no NUL and no codec private escape marker
--     (those would fabricate raw bytes / terminate a record),
--   * must not contain CR or LF: the shipped formats store one unit per
--     record/line, so a model-inserted newline would desynchronize the file.
-- Returns true or false, reason.
function M.validate_text(value)
  if type(value) ~= 'string' then
    return false, 'text is not a string'
  end
  if not text.is_valid_utf8(value) then
    return false, 'text is not valid UTF-8'
  end
  local marker = text.escape_marker and text.escape_marker() or nil
  if type(marker) ~= 'string' or marker == '' then
    return false, 'text guard is unavailable'
  end
  local n = #value
  local i = 1
  while i <= n do
    if value:sub(i, i + #marker - 1) == marker then
      return false, 'text contains a codec private escape'
    end
    local cp, ni = guard_step(value, i)
    if cp == nil then
      return false, 'text is not valid UTF-8'
    end
    if cp == 0 then
      return false, 'text contains NUL'
    end
    if cp == 10 or cp == 13 then
      return false, 'text contains a CR/LF record delimiter'
    end
    i = ni
  end
  return true
end

local text_is_model_safe = M.validate_text

local function collect_items(items)
  local list = {}
  if type(items) ~= 'table' then
    return list
  end
  if #items > 0 then
    for _, item in ipairs(items) do
      if type(item) == 'table' and type(item.id) == 'string' then
        list[#list + 1] = { id = item.id, text = item.text }
      end
    end
    return list
  end
  -- Also accept a single map { id = text }.
  for id, value in pairs(items) do
    if type(id) == 'string' and type(value) == 'string' then
      list[#list + 1] = { id = id, text = value }
    end
  end
  return list
end

function M.apply(doc, items)
  if type(doc) ~= 'table' then
    error('codec.registry: apply needs a document', 0)
  end
  local applied = 0
  local missing = {}
  local list = collect_items(items)
  if #list == 0 then
    return 0, missing
  end
  local by_id = {}
  for _, unit in ipairs(doc.units or {}) do
    if type(unit) == 'table' and type(unit.id) == 'string' and by_id[unit.id] == nil then
      by_id[unit.id] = unit
    end
  end
  local invalid = nil
  for _, item in ipairs(list) do
    local unit = by_id[item.id]
    if unit == nil then
      missing[#missing + 1] = item.id
    else
      local ok, why = text_is_model_safe(item.text)
      if not ok then
        missing[#missing + 1] = item.id
        invalid = invalid or {}
        invalid[#invalid + 1] = { id = item.id, error = why }
      else
        unit.text = item.text
        applied = applied + 1
      end
    end
  end
  if invalid ~= nil then
    doc._invalid_apply = invalid
  end
  return applied, missing
end

-- ───────────────────────── encode ─────────────────────────

local function resolve_target(value)
  if type(value) ~= 'string' then
    return nil
  end
  if value == '' or lower(value) == 'auto' then
    return nil
  end
  local canonical = text.canonical(value)
  if canonical ~= '' then
    return canonical
  end
  return lower(value)
end

local function encode_json(doc)
  if type(doc._json) ~= 'table' then
    return nil, 'codec.registry: JSON document is missing its parsed object'
  end
  local host = rawget(_G, 'host')
  if host == nil or type(host.json_encode) ~= 'function' then
    return nil, 'codec.registry: host.json_encode is unavailable'
  end
  local ok, encoded = pcall(host.json_encode, doc._json)
  if not ok or type(encoded) ~= 'string' then
    return nil, 'codec.registry: JSON encode failed: ' .. tostring(encoded)
  end
  return encoded
end

function M.encode(doc, target_encoding)
  if type(doc) ~= 'table' then
    return nil, 'codec.registry: encode needs a document'
  end
  if type(doc._json) == 'table' then
    -- Legacy JSON: the document itself is the output; no binary codec exists.
    return encode_json(doc)
  end

  local feature_id = doc._featureId or doc.feature or doc.id
  local entry = doc._entry
  if entry == nil then
    entry = BY_ID[feature_id]
  end
  if entry == nil then
    return nil, 'codec.registry: no codec for ' .. tostring(feature_id)
  end

  local target = resolve_target(target_encoding)
  local ok, main, second, third = pcall(entry.encode, doc, target)
  if not ok then
    return nil, tostring(main)
  end
  if main == nil then
    return nil, tostring(second)
  end
  if type(main) ~= 'string' then
    return nil, 'codec.registry: codec returned a non-string payload'
  end
  if third ~= nil then
    if type(third) ~= 'string' then
      return nil, 'codec.registry: codec returned an invalid sidecar suffix'
    end
    return main, second, third
  end
  if entry.sidecarSuffix ~= nil and type(second) == 'string' and #second > 0 then
    return main, second, entry.sidecarSuffix
  end
  return main
end

return M
