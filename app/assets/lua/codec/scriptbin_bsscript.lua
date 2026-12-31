-- Bishop BSScript codec entry (classic / ancient scriptbin layouts).
--
-- Returns an ARRAY of codec entries for the Lua registry.

local codec = require('codec.scriptbin_codec')

return {
  codec.make_entry({
    feature = 'bishop.bsscript',
    name = 'Bishop-BSScript',
    magic = 'BSScript',
    reject_magic = 'BSXScript',
    default_encoding = 'cp932',
    suffix = '.dat',
  }),
}
