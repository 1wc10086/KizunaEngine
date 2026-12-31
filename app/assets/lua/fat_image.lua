-- FAT12/16 HDM (raw floppy) and HDI (partitioned PC-98 hard disk).
-- The BPB and packed 12-bit FAT entries follow hdm_extract.py/hdi_extract.py.
local M = {}
local function u16(s, p) return string.unpack("<I2", s, p) end
local function u32(s, p) return string.unpack("<I4", s, p) end

local function read(id, offset, count)
  local data = assert(host.read(id, offset, count))
  assert(#data == count, "Truncated FAT image")
  return data
end

-- Validate the entire volume layout, including cluster count and FAT capacity.
-- A boot signature alone is insufficient because disk files may contain 55AA.
local function probe(id, image_size, offset, boot)
  if #boot < 36 then return nil end
  local bps = u16(boot, 12)
  local spc = boot:byte(14)
  local reserved = u16(boot, 15)
  local copies = boot:byte(17)
  local root_entries = u16(boot, 18)
  local total = u16(boot, 20)
  local media = boot:byte(22)
  local spf = u16(boot, 23)
  if total == 0 then total = u32(boot, 33) end
  if not (bps == 128 or bps == 256 or bps == 512 or bps == 1024
      or bps == 2048 or bps == 4096) then return nil end
  if spc == 0 or spc > 128 or (spc & (spc - 1)) ~= 0
      or reserved == 0 or copies == 0 or copies > 4
      or root_entries == 0 or spf == 0 or media < 0xf0 then return nil end
  local root_sectors = (root_entries * 32 + bps - 1) // bps
  local data_sector = reserved + copies * spf + root_sectors
  if total <= data_sector or offset + total * bps > image_size then return nil end
  local clusters = (total - data_sector) // spc
  if clusters == 0 or clusters >= 65525 then return nil end
  local bits = clusters < 4085 and 12 or 16
  local fat_size = spf * bps
  if (clusters + 2) * bits > fat_size * 8 then return nil end
  local fat_offset = offset + reserved * bps
  local first = read(id, fat_offset, 3)
  if first:byte(1) ~= media or first:byte(2) ~= 0xff or first:byte(3) ~= 0xff then
    return nil
  end
  return {
    fat = read(id, fat_offset, fat_size),
    bits = bits,
    root = offset + (reserved + copies * spf) * bps,
    root_size = root_entries * 32,
    data = offset + data_sector * bps,
    cluster_size = bps * spc,
    clusters = clusters,
  }
end

local function find_volume(id, size, format)
  local tried = {}
  local function try_at(offset)
    if tried[offset] or offset < 0 or offset + 36 > size then return nil end
    tried[offset] = true
    return probe(id, size, offset, read(id, offset, math.min(512, size - offset)))
  end
  if format == "HDM" then
    return try_at(0)
  end
  -- HDI header records the data offset at byte 8. The reference HDD places
  -- its DOS partition at 0x11800, but other disk geometries use other offsets.
  local header = read(id, 0, math.min(32, size))
  if #header >= 12 then
    local offset = u32(header, 9)
    local volume = try_at(offset)
    if volume then return volume end
  end
  local volume = try_at(0x11800) or try_at(0x1000) or try_at(0)
  if volume then return volume end

  -- Search aligned boot sectors in blocks, so a large image does not require
  -- one FFI call per sector or a whole-image allocation.
  local step, block_size = 256, 1024 * 1024
  for base = 0, size - 36, block_size do
    local block = read(id, base, math.min(block_size + 512, size - base))
    for relative = 0, math.min(block_size - 1, #block - 36), step do
      local offset = base + relative
      if not tried[offset] then
        local boot = block:sub(relative + 1, relative + 512)
        -- DOS boot sectors may use 256-byte sectors, so accept either marker
        -- location or a valid x86 jump followed by a self-consistent BPB.
        local jump = boot:byte(1)
        if boot:sub(511, 512) == "\85\170" or jump == 0xeb or jump == 0xe9 then
          local found = probe(id, size, offset, boot)
          if found then return found end
        end
      end
    end
  end
  return nil
end

local function short_name(record)
  local text = require('codec.text')
  local raw = record:sub(1, 11)
  -- 05 is the DOS escape for a real initial E5 character.
  if raw:byte(1) == 5 then raw = "\229" .. raw:sub(2) end
  local base = raw:sub(1, 8):gsub(" +$", "")
  local ext = raw:sub(9, 11):gsub(" +$", "")
  if base == "." or base == ".." then return nil end
  local name = text.decode(base, 'cp932')
  if ext ~= "" then name = name .. "." .. text.decode(ext, 'cp932') end
  name = name:gsub('[\\/:*?"<>|%c]', '_'):gsub("[ .]+$", "")
  if name == "" or name == "." or name == ".." then return "_" end
  return name
end

function M.run(id, size, format)
  local volume = assert(find_volume(id, size, format), "No valid FAT12/16 volume found")
  local end_marker = volume.bits == 12 and 0xff8 or 0xfff8
  local reserved_marker = volume.bits == 12 and 0xff0 or 0xfff0
  local function next_cluster(cluster)
    local index = volume.bits == 12 and (cluster * 3 // 2) or cluster * 2
    local value = u16(volume.fat, index + 1)
    if volume.bits == 16 then return value end
    return cluster & 1 == 1 and (value >> 4) or (value & 0xfff)
  end
  -- A cluster loop, reserved/bad cluster, or an extent beyond the volume
  -- must fail rather than repeatedly reading or silently truncating a file.
  local function chain(start, consume)
    local cluster, seen = start, {}
    while cluster < end_marker do
      assert(cluster >= 2 and cluster < reserved_marker and
        cluster <= volume.clusters + 1, "Invalid FAT cluster")
      assert(not seen[cluster], "FAT cluster loop")
      seen[cluster] = true
      local data = read(id, volume.data + (cluster - 2) * volume.cluster_size, volume.cluster_size)
      if consume(data) == false then return end
      cluster = next_cluster(cluster)
    end
  end

  local visiting = {}
  local parse_directory
  local function extract_file(path, cluster, length)
    local out = assert(host.create(path))
    local remaining = length
    if remaining > 0 then
      chain(cluster, function(data)
        local count = math.min(remaining, #data)
        assert(host.write(out, data:sub(1, count)))
        remaining = remaining - count
        return remaining > 0
      end)
    end
    assert(remaining == 0, "Truncated FAT file")
    assert(host.close(out))
  end
  local function parse_records(data, prefix, depth)
    for pos = 1, #data - 31, 32 do
      local record = data:sub(pos, pos + 31)
      local first, attr = record:byte(1), record:byte(12)
      if first == 0 then return false end
      if first ~= 0xe5 and attr ~= 0x0f and attr & 8 == 0 then
        local name = short_name(record)
        if name then
          local path = prefix .. name
          local cluster, length = u16(record, 27), u32(record, 29)
          if attr & 0x10 ~= 0 then
            assert(host.mkdir(path))
            if cluster >= 2 then parse_directory(cluster, path .. "/", depth + 1) end
          else
            extract_file(path, cluster, length)
          end
        end
      end
    end
    return true
  end
  parse_directory = function(cluster, prefix, depth)
    assert(depth < 128 and not visiting[cluster], "FAT directory cycle")
    visiting[cluster] = true
    chain(cluster, function(data) return parse_records(data, prefix, depth) end)
    visiting[cluster] = nil
  end
  parse_records(read(id, volume.root, volume.root_size), "", 0)
end
return M
