-- The document stays in Lua for the life of the task. Dart only sees requests,
-- progress and encoded output; binary sections never cross a JSON boundary.
local registry = require('codec.registry')
local engine = require('translation_engine')
local M = {}
local document

function M.verify()
  if #registry.features() ~= 9 then
    error('Translation codecs failed to load: ' .. table.concat(registry.load_errors, '; '), 0)
  end
end

function M.detect(path, bytes)
  return registry.detect(path, bytes)
end

function M.sidecar(feature)
  return registry.sidecar_suffix(feature)
end

function M.start(config, bytes, sidecar)
  document = registry.open(config.feature, config.source, bytes, sidecar)
  config.units = document.units
  return engine.init(config)
end

function M.step(results)
  return engine.step(results)
end

function M.apply(items)
  assert(document, 'No open document')
  local applied, missing = registry.apply(document, items)
  if applied ~= #items then
    local invalid = document._invalid_apply
    local reason = invalid and invalid[1] and invalid[1].error
    return { ok = false, error = reason or 'Translated units do not match the document' }
  end
  return { ok = true, applied = applied, missing = missing }
end

function M.encode(encoding)
  assert(document, 'No open document')
  return registry.encode(document, encoding)
end

return M
