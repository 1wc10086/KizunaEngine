-- Bishop BSXScript codec entry (modern scriptbin layout).
--
-- Returns an ARRAY of codec entries for the Lua registry.

local codec = require('codec.scriptbin_codec')

return {
  codec.make_entry({
    feature = 'bishop.bsxscript',
    name = 'Bishop-BSXScript',
    magic = 'BSXScript',
    reject_magic = nil,
    default_encoding = 'utf16le',
    suffix = '.dat',
  }),
}
