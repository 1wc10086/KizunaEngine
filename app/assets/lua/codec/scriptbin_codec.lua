-- Builds the registry entry for a Bishop scriptbin feature (BSScript/BSXScript).
--
-- Entry shape required by the Lua codec registry:
--   { id, name, suffix, probe(path, bytes), decode(bytes, path, context), encode(doc, targetEncoding) }
--
-- Decoding keeps the original container and per-unit texts inside the document's
-- private fields. Encoding compares every unit against that snapshot:
--   * unchanged document + no retarget -> the original file bytes are returned
--     (including XOR obfuscation, padding, sys params, code and trailing bytes)
--   * changed document -> the container is rebuilt with the stored header,
--     label values, shared offsets and version signature.

local container = require('codec.scriptbin_container')

local M = {}

local function starts_with(value, prefix)
  return #value >= #prefix and value:sub(1, #prefix) == prefix
end

local function version_of(signature, magic)
  if signature == magic then
    return ''
  end
  local head = magic .. ' '
  if starts_with(signature, head) then
    return signature:sub(#head + 1)
  end
  return ''
end

local function current_encoding(doc)
  local explicit = container.canonical(doc.encoding)
  if explicit ~= '' then
    return explicit
  end
  local c = doc._scriptbin
  if c then
    local messages = c.tables[6]
    if messages and messages.present then
      local value = container.canonical(messages.encoding)
      if value ~= '' then
        return value
      end
    end
    for i = 1, 6 do
      local t = c.tables[i]
      if t and t.present then
        local value = container.canonical(t.encoding)
        if value ~= '' then
          return value
        end
      end
    end
  end
  return ''
end

local function text_of(unit, originals, id)
  if type(unit.text) == 'string' then
    return unit.text
  end
  local original = originals[id]
  if type(original) == 'string' then
    return original
  end
  return ''
end

function M.make_entry(options)
  local feature = assert(options.feature, 'feature id is required')
  local name = assert(options.name, 'feature name is required')
  local magic = assert(options.magic, 'feature magic is required')
  local reject_magic = options.reject_magic
  local default_encoding = options.default_encoding or 'cp932'
  local suffix = options.suffix or '.dat'

  local function signature_of(bytes)
    local signature, negated = container.detect_signature_any(bytes)
    if signature == nil then
      return nil, false
    end
    return signature, negated
  end

  local function accepted(signature)
    if not starts_with(signature, magic) then
      return false
    end
    if reject_magic and starts_with(signature, reject_magic) then
      return false
    end
    return true
  end

  local entry = {
    id = feature,
    name = name,
    suffix = suffix,
  }

  -- A decoded JSON sidecar also names its feature. The registry probes with
  -- (path, bytes); matching on the serialized ``"feature"`` string keeps this
  -- dependency-free, mirroring the sibling Bishop codecs.
  local function doc_feature_matches(bytes)
    return type(bytes) == 'string' and bytes:find('"' .. feature .. '"', 1, true) ~= nil
  end

  function entry.probe(path, bytes)
    if type(bytes) ~= 'string' then
      return nil
    end
    local lower = type(path) == 'string' and path:lower() or ''
    if lower:sub(-9) == '.dat.json' then
      if doc_feature_matches(bytes) then
        return feature
      end
      return nil
    end
    local signature = signature_of(bytes)
    if signature ~= nil and accepted(signature) then
      return signature
    end
    return nil
  end

  function entry.decode(bytes, path, context)
    local signature = signature_of(bytes)
    if signature == nil then
      error(feature .. ': missing script signature')
    end
    if not accepted(signature) then
      error(string.format('%s: bad signature %q', feature, signature))
    end
    local parsed = container.decode(bytes)
    if not accepted(parsed.signature) then
      error(string.format('%s: bad signature %q', feature, parsed.signature))
    end
    local doc = container.to_document(parsed, {
      feature = feature,
      version = version_of(parsed.signature, magic),
    })
    doc.source = type(path) == 'string' and path or ''
    if type(context) == 'table' and type(context.name) == 'string' then
      doc.source = context.name
    end
    doc._scriptbin = parsed
    return doc
  end

  local function collect_units(doc, parsed, originals)
    local by_id = {}
    for _, unit in ipairs(doc.units or {}) do
      if type(unit) ~= 'table' or type(unit.id) ~= 'string' then
        error(feature .. ': unit without a string id')
      end
      if by_id[unit.id] == nil then
        by_id[unit.id] = unit
      end
    end
    local texts = {}
    local changed = false
    for i = 1, 6 do
      local t = parsed.tables[i]
      if t and t.present then
        local table_texts = {}
        for j = 1, t.count do
          local id = t.ids[j]
          local unit = by_id[id]
          if unit == nil then
            error(string.format('%s: missing unit %q', feature, id))
          end
          local value = text_of(unit, originals, id)
          table_texts[j] = value
          local original = originals[id]
          if original == nil and t.texts[j] ~= nil then
            original = t.texts[j]
          end
          if unit.original ~= nil and originals[id] == nil and type(unit.original) == 'string' then
            original = unit.original
          end
          if value ~= original then
            changed = true
          end
        end
        texts[i] = table_texts
      end
    end
    return texts, changed
  end

  local function has_non_ascii(value)
    -- Non-ASCII UTF-8 always contains a high byte, so a byte scan is enough and
    -- cannot trip over malformed text the way utf8.codes would.
    local n = #value
    for i = 1, n do
      if value:byte(i) >= 0x80 then
        return true
      end
    end
    return false
  end

  -- Go retargetedToUtf8: doc.Encoding is UTF-8 while the messages table still
  -- records a legacy encoding. Single-byte tables then write non-ASCII strings
  -- as UTF-8 escapes. This only triggers when a caller explicitly rewrites
  -- doc.encoding, so ordinary translations keep the source encoding.
  local function retargeted_to_utf8(doc, parsed)
    if container.canonical(doc.encoding) ~= 'utf8' then
      return false
    end
    local messages = parsed.tables[6]
    if messages and messages.present and container.canonical(messages.encoding) == 'utf8' then
      return false
    end
    return true
  end

  local function retarget(doc, parsed, texts, target)
    local copies = {}
    local retarget_utf8 = target == nil and retargeted_to_utf8(doc, parsed)
    for i = 1, 6 do
      local t = parsed.tables[i]
      copies[i] = {
        present = t.present,
        encoding = t.encoding,
        count = t.count,
        texts = texts[i] or t.texts,
        utf8_override = {},
        label_code = t.label_code,
        name = t.name,
        kind = t.kind,
      }
      for j = 1, t.count do
        local override = t.utf8_override[j] and true or false
        if retarget_utf8 and container.unit_size(t.encoding) == 1
          and has_non_ascii(copies[i].texts[j]) then
          override = true
        end
        copies[i].utf8_override[j] = override
      end
    end
    if target ~= nil then
      -- One global retarget: the whole container is re-encoded. For a
      -- single-byte target every per-string UTF-8 escape is cleared so the
      -- bytes are written in the requested code page.
      for i = 1, 6 do
        local t = copies[i]
        if t.present then
          t.encoding = target
          for j = 1, t.count do
            t.utf8_override[j] = false
          end
        end
      end
    end
    return {
      layout = parsed.layout,
      header = parsed.header,
      sys_data = parsed.sys_data,
      code = parsed.code,
      tables = copies,
      negated = parsed.negated,
      trailing = parsed.trailing,
      signature = parsed.signature,
    }
  end

  function entry.encode(doc, target_encoding)
    if type(doc) ~= 'table' then
      error(feature .. ': document must be a table')
    end
    if doc.feature ~= nil and doc.feature ~= '' and doc.feature ~= feature then
      error(string.format('%s: not mine (feature=%q)', feature, tostring(doc.feature)))
    end
    local parsed = doc._scriptbin
    if type(parsed) ~= 'table' or type(parsed.tables) ~= 'table' then
      error(feature .. ': document is missing its scriptbin container')
    end
    if type(parsed.raw) ~= 'string' then
      error(feature .. ': document container has no original bytes')
    end

    local originals = doc._original_by_id or doc._originals or {}
    local texts, changed = collect_units(doc, parsed, originals)

    -- A caller that rewrote doc.encoding is asking for a re-encode even when no
    -- unit text changed (Go's retargetedToUtf8 path). Compare against what the
    -- messages table recorded so an unmodified document stays byte-identical.
    local doc_enc = container.canonical(doc.encoding)
    if doc_enc ~= '' then
      local recorded = ''
      local messages = parsed.tables[6]
      if messages and messages.present then
        recorded = container.canonical(messages.encoding)
      end
      if doc_enc ~= recorded then
        changed = true
      end
    end

    local target = nil
    if type(target_encoding) == 'string' and target_encoding ~= ''
      and target_encoding:lower() ~= 'auto' then
      target = container.canonical(target_encoding)
      if target == '' then
        error(string.format('%s: unsupported target encoding %q', feature, target_encoding))
      end
      if target == current_encoding(doc) then
        target = nil
      end
    end

    if not changed and target == nil then
      return parsed.raw
    end

    local out = retarget(doc, parsed, texts, target)
    for i = 1, 6 do
      local t = out.tables[i]
      if t.present and (t.encoding == nil or t.encoding == '') then
        t.encoding = default_encoding
      end
    end
    return container.encode(out)
  end

  return entry
end

return M
