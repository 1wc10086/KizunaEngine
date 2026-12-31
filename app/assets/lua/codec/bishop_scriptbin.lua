-- Bishop scriptbin codecs: BSScript + BSXScript in one registry array.
--
-- Layouts and table parsing are shared through codec.scriptbin_container; the
-- two feature entries only differ in signature matching, version trimming and
-- the default encoding used when a table has none recorded.

local bsscript = require('codec.scriptbin_bsscript')
local bsxscript = require('codec.scriptbin_bsxscript')

return {
  bsscript[1],
  bsxscript[1],
}
