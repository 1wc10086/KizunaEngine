-- CD raw sectors and ISO9660 directory records, based on mdf_unpack.py.
-- The host exposes only binary I/O; all layout detection and decoding live here.
local M = {}
local layouts = {{2048,0},{2352,16},{2448,16},{2336,8},{2324,0},{2064,12},{2418,0},{2352,24},{2448,24}}
local function u16(s,p) return string.unpack("<I2",s,p) end
local function u32(s,p) return string.unpack("<I4",s,p) end
local function clean(s)
  s = s:gsub(";%d+$",""):gsub('[\\/:*?"<>|%c]','_'):gsub("%.$","")
  s = s:gsub("^%s+",""):gsub("%s+$","")
  if s == "" or s == "." or s == ".." then return "_" end
  return s
end
-- ISO9660 names are ASCII or Latin-1 unless Rock Ridge/Joliet supplies Unicode.
local function latin1(s)
  return (s:gsub("[\128-\255]", function(c) return utf8.char(c:byte()) end))
end
local function read(id, offset, length)
  assert(offset >= 0 and length >= 0, "Invalid extent")
  local data = assert(host.read(id, offset, length))
  assert(#data == length, "Truncated image")
  return data
end
local function resolve(path, format)
  local ext = path:match("%.([^./\\]+)$")
  ext = ext and ext:lower() or ""
  local base = path:gsub("%.[^./\\]+$","")
  if format == "RAW" then assert(ext == "raw", "Expected RAW image") end
  if format == "ISO" then assert(ext == "iso", "Expected ISO image") end
  if format == "MDF/MDS" then assert(ext == "mdf" or ext == "mds", "Expected MDF/MDS image") end
  if format == "BIN/CUE" then assert(ext == "bin" or ext == "cue", "Expected BIN/CUE image") end
  if format == "IMG/CCD" then assert(ext == "img" or ext == "ccd", "Expected IMG/CCD image") end
  if ext == "mds" then return assert(host.resolve(base .. ".mdf")) end
  if ext == "ccd" then return assert(host.resolve(base .. ".img")) end
  if ext == "cue" then
    local id,n = host.open(path); assert(id,n)
    local cue = read(id,0,n); assert(host.close(id))
    local file = cue:match('[Ff][Ii][Ll][Ee]%s+"([^"]+)"') or cue:match('[Ff][Ii][Ll][Ee]%s+(%S+)')
    assert(file, "CUE has no data file")
    return assert(host.resolve((path:match("^(.*[/\\])") or "") .. file))
  end
  return path
end

local function huffman(rep)
  local counts, symbols, offsets, lengths = {}, {}, {}, {}
  for i=0,13 do counts[i]=0 end
  for _,b in ipairs(rep) do
    for _=1,(b>>4)+1 do lengths[#lengths+1]=b&15; counts[b&15]=counts[b&15]+1 end
  end
  offsets[1]=0
  for i=1,13 do offsets[i+1]=offsets[i]+counts[i] end
  for i,len in ipairs(lengths) do
    if len>0 then symbols[offsets[len]]=i-1; offsets[len]=offsets[len]+1 end
  end
  return {counts=counts,symbols=symbols}
end
local lit = huffman({11,124,8,7,28,7,188,13,76,4,10,8,12,10,12,10,8,23,8,9,7,6,7,8,7,6,55,8,23,24,12,11,7,9,11,12,6,7,22,5,7,24,6,11,9,6,7,22,7,11,38,7,9,8,25,11,8,11,9,12,8,12,5,38,5,38,5,11,7,5,6,21,6,10,53,8,7,24,10,27,44,253,253,253,252,252,252,13,12,45,12,45,12,61,12,45,44,173})
local len = huffman({2,35,36,53,38,23})
local dist = huffman({2,20,53,230,247,151,248})
local bases={3,2,4,5,6,7,8,9,10,12,16,24,40,72,136,264}
local extras={0,0,0,0,0,0,0,0,1,2,3,4,5,6,7,8}

-- PKWARE DCL uses an inverted canonical code and an LSB-first bitstream.
-- Keep a 4096-byte circular dictionary rather than one Lua table entry per byte.
local function explode(data, expected, out)
  local pos,buf,count=1,0,0
  local function bits(n)
    while count<n do
      local b=assert(data:byte(pos), "Truncated PKWARE stream")
      pos=pos+1; buf=buf|(b<<count); count=count+8
    end
    local v=buf&((1<<n)-1); buf=buf>>n; count=count-n; return v
  end
  local function decode(h)
    local code,first,index=0,0,0
    for i=1,13 do
      code=code|(bits(1)~1)
      local c=h.counts[i]
      if code<first+c then return h.symbols[index+code-first] end
      index=index+c; first=(first+c)<<1; code=code<<1
    end
    error("Invalid PKWARE Huffman code")
  end
  local coded,dict=bits(8),bits(8)
  assert(coded<=1 and dict>=4 and dict<=6,"Invalid PKWARE header")
  local ring,chunk,total={}, {}, 0
  local function emit(b)
    assert(total<expected,"PKWARE output exceeds declared size")
    ring[total%4096]=b; total=total+1; chunk[#chunk+1]=string.char(b)
    if #chunk>=8192 then assert(host.write(out,table.concat(chunk))); chunk={} end
  end
  while true do
    if bits(1)==1 then
      local sym=decode(len)+1
      local n=bases[sym]+bits(extras[sym])
      if n==519 then break end
      local d=n==2 and 2 or dict
      local back=(decode(dist)<<d)+bits(d)+1
      assert(back<=total,"Invalid PKWARE back-reference")
      for _=1,n do emit(ring[(total-back)%4096]) end
    else emit(coded==1 and decode(lit) or bits(8)) end
  end
  assert(total==expected,"PKWARE size mismatch")
  if #chunk>0 then assert(host.write(out,table.concat(chunk))) end
end

local function safe_relative(name)
  local parts={}
  for part in name:gmatch("[^/\\]+") do
    if part~="." and part~=".." then parts[#parts+1]=clean(part) end
  end
  return table.concat(parts,"/")
end

local cp1252 = {0x20ac,0x81,0x201a,0x192,0x201e,0x2026,0x2020,0x2021,0x2c6,0x2030,0x160,0x2039,0x152,0x8d,0x17d,0x8f,0x90,0x2018,0x2019,0x201c,0x201d,0x2022,0x2013,0x2014,0x2dc,0x2122,0x161,0x203a,0x153,0x9d,0x17e,0x178}
local function decode1252(s)
  return (s:gsub("[\128-\255]",function(c)
    local b=c:byte()
    return utf8.char(cp1252[b-127] or b)
  end))
end

local function unpack_is3(path, relative, queue)
  local id,size=host.open(path); assert(id,size)
  if size<5 or read(id,0,4)~="\19\93\101\140" then assert(host.close(id)); return end
  local h=read(id,0,63)
  assert(h:byte(5)==58,"Invalid IS3 header")
  local _,_,_,password,flags,_,_,_,_,_,parts,_,_,_,_,dirs_off,dirs_size,_,files_off,files_size =
    string.unpack("<BBI2BI2I2I4I4I4I4BBBI4I4I4I4I2I4I4",h,6)
  assert(password==0,"Password-protected IS3 archive")
  local dirs,offset={},dirs_off
  while offset<dirs_off+dirs_size do
    local rec=read(id,offset,6)
    local _,step,n=string.unpack("<I2I2I2",rec)
    assert(step>=6+n and offset+step<=dirs_off+dirs_size,"Invalid IS3 directory")
    dirs[#dirs+1]=decode1252(read(id,offset+6,n)); offset=offset+step
  end
  offset=files_off
  while offset+30<=files_off+files_size do
    local rec=read(id,offset,30)
    local _,dir,original,packed,data_off,_,attr,step,_,_,_,n =
      string.unpack("<BI2I4I4I4I4I4I2I2BBB",rec)
    local name=decode1252(read(id,offset+30,n))
    local rel=safe_relative((dirs[dir+1] or "").."/"..name)
    assert(rel~="" and data_off+packed<=size,"Invalid IS3 file")
    local archive=clean(relative:match("[^/]+$") or relative)
    local out,target=host.create("installshield/"..archive.."/"..rel); assert(out,target)
    local blob=read(id,data_off,packed)
    if attr&16~=0 then assert(host.write(out,blob)) else explode(blob,original,out) end
    assert(host.close(out))
    queue[#queue+1]={target,rel}
    offset=offset+(step>0 and step or 43+n)
  end
  assert(host.close(id))
end

function M.run(input, format)
  local id,size=host.open(resolve(input,format)); assert(id,size)
  local extension = input:match("%.([^./\\]+)$")
  extension = extension and extension:upper() or ""
  local fat_format = format == "auto" and extension or format
  if fat_format == "HDI" or fat_format == "HDM" then
    require('fat_image').run(id, size, fat_format)
    assert(host.close(id))
    return true
  end
  local stride,user,descriptor
  -- An ISO primary descriptor proves the layout; do not guess from extension.
  for _,layout in ipairs(layouts) do
    local offset=16*layout[1]+layout[2]
    if offset+2048<=size then
      local vd=read(id,offset,2048)
      if vd:sub(2,6)=="CD001" and vd:byte(1)==1 and u16(vd,129)==2048 then
        stride,user,descriptor=layout[1],layout[2],vd; break
      end
    end
  end
  assert(stride,"No ISO9660 primary volume descriptor found")
  local function sector(lba) return read(id,lba*stride+user,2048) end
  local joliet=false
  for lba=17,31 do
    if lba*stride+user+2048>size then break end
    local vd=sector(lba)
    if vd:sub(2,6)~="CD001" or vd:byte(1)==255 then break end
    if vd:byte(1)==2 and vd:sub(89,90)=="%/" then descriptor=vd; joliet=true; break end
  end
  local function name_of(rec)
    local n=rec:byte(33); local raw=rec:sub(34,33+n)
    if raw=="\0" or raw=="\1" then return nil end
    if joliet then
      local chars={}
      for i=1,#raw-1,2 do
        local c=string.unpack(">I2",raw,i)
        if c>=0xd800 and c<=0xdfff then c=0xfffd end
        chars[#chars+1]=utf8.char(c)
      end
      return clean(table.concat(chars))
    end
    local p=34+n+(n%2==0 and 1 or 0); local nm={}
    while p+3<=#rec do
      local count=rec:byte(p+2)
      if count<4 or p+count-1>#rec then break end
      if rec:sub(p,p+1)=="NM" and count>=5 then nm[#nm+1]=rec:sub(p+5,p+count-1) end
      p=p+count
    end
    return clean(#nm>0 and table.concat(nm) or latin1(raw))
  end
  local queue,visiting={},{}
  local function walk(lba,length,prefix,depth)
    assert(depth<128 and not visiting[lba],"ISO directory cycle")
    visiting[lba]=true
    for i=0,(length+2047)//2048-1 do
      local block=sector(lba+i); local pos=1
      while pos<=math.min(2048,length-i*2048) do
        local n=block:byte(pos)
        if n==0 then break end
        assert(n>=34 and pos+n-1<=2048,"Invalid ISO record")
        local rec=block:sub(pos,pos+n-1); pos=pos+n
        local name=name_of(rec)
        if name then
          local start,bytes,flags=u32(rec,3),u32(rec,11),rec:byte(26)
          local rel=prefix..name
          if flags&2~=0 then walk(start,bytes,rel.."/",depth+1)
          else
            local out,target=host.create("iso/"..rel); assert(out,target)
            -- 批量跨扇区读取，避免每 2048 字节就穿越一次 Dart/Lua FFI。
            local remaining, block = bytes, start
            while remaining>0 do
              local sectors=math.min(128,(remaining+2047)//2048)
              local packed=read(id,block*stride+user,(sectors-1)*stride+2048)
              local chunks={}
              for j=0,sectors-1 do
                local count=math.min(remaining,2048)
                chunks[#chunks+1]=packed:sub(j*stride+1,j*stride+count)
                remaining=remaining-count
              end
              assert(host.write(out,table.concat(chunks)))
              block=block+sectors
            end
            assert(host.close(out)); queue[#queue+1]={target,rel}
          end
        end
      end
    end
    visiting[lba]=nil
  end
  local root=descriptor:sub(157,190)
  walk(u32(root,3),u32(root,11),"",0)
  -- RAW mixed-mode discs keep PCM after the data track. Cooked ISO has no PCM.
  if stride>=2352 and user>0 then
    local sync="\0"..string.rep("\255",10).."\0"
    local last=size//stride-1
    if last>0 and read(id,0,12)==sync and read(id,last*stride,12)~=sync then
      local lo,hi=0,last
      while lo<hi do
        local mid=(lo+hi+1)//2
        if read(id,mid*stride,12)==sync then lo=mid else hi=mid-1 end
      end
      local start=lo+1; local bytes=(last-start+1)*2352
      assert(bytes<0xffffffff-36,"Audio track too large for WAV")
      local out=assert(host.create("audio/audio_track_LBA"..start..".wav"))
      assert(host.write(out,string.pack("<c4I4c4c4I4I2I2I4I4I2I2c4I4","RIFF",bytes+36,"WAVE","fmt ",16,1,2,44100,176400,4,16,"data",bytes)))
      for lba=start,last do assert(host.write(out,read(id,lba*stride,2352))) end
      assert(host.close(out))
    end
  end
  assert(host.close(id))
  local index=1
  while index<=#queue do
    local entry=queue[index]; index=index+1
    unpack_is3(entry[1],entry[2],queue)
  end
  return true
end
return M
