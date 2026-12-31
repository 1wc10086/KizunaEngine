-- KizunaEngine 翻译流水线（Lua 侧，原生标准 Lua 5.4）。
--
-- ABI（与 Dart 宿主约定，保留旧形状）：
--   M.init(cfg)      -> 动作表
--   M.step(results)  -> 动作表
--
-- cfg 键：
--   source, target, feature, targetEncoding, speed,
--   preset = { apiKind, baseUrl, model, apiKey, timeoutSeconds, maxRetries },
--   params = { targetLanguage, temperature, glossary, contextLines },  -- 仅这些可选参数生效
--             （旧 concurrency/chunkSize/japaneseRetryLimit 会被忽略并记日志）
--   units  = { { id, kind, speaker, text }, ... }                      -- 宿主已解码为 UTF-8
--
-- 动作表形状（宿主按 op 分派）：
--   { op="batch", calls={ {op="http",...}, ... }, parallel=bool }
--       -- calls 全为 http 时 parallel=true：宿主可并发执行；
--       -- 结果数组必须严格按 calls 下标回灌（Lua 依赖稳定顺序）。
--   { op="batch", calls={ {op="applyDoc", items={ {id,text}, ... }} } }
--   { op="batch", calls={ {op="writeDoc", target=..., targetEncoding=... } } }
--   { op="done", ok, code, error, translated, skipped, ... }
--       -- code 机器码：ok / no_translatable（ok=true）/ cancelled /
--       --   all_failed / auth_failed / endpoint_not_found / invalid_config /
--       --   translate_failed（其他致命请求错误）/ apply_failed / write_failed /
--       --   not_initialized / internal
--       -- 取消单独用 code="cancelled" + cancelled=true，绝不混入 error 分类。
--
-- 关键边界：
--  * Lua 只做决策：分块、提示词、协议、解析、重试、通检、术语表。
--  * 并发数/每块条数/日文重试次数由档位（speed）固定，旧参数
--    concurrency/chunkSize/japaneseRetryLimit 一律忽略，不能覆盖档位。
--  * 本文件按 Lua 5.4 的“字符串 = 字节串”语义编写：# 取字节长度，
--    string.byte 取字节值；UTF-8 解码只在需要判定假名/全角字符时显式做。
--    不再保留 lua_dardo_plus 时代的码点/模式怪异写法。
--
-- 为什么是分步状态机：宿主在每一步之外 await I/O，Lua 只返回动作表。
-- 每个 init/step 都是独立顶层调用，中间状态保存在本脚本的 ENGINE 表里。

local M = {}

-- 提前声明：错误清洗需要读取当前预设里的 API Key；状态机函数互相引用。
local ENGINE = nil
local run_queue
local resolve_batch
local advance
local start_translate
local enter_review
local finish_apply

-- ───────────────────────── 通用小工具 ─────────────────────────

-- 把任意值转成“可读且不泄露类型内部信息”的字符串。
local function safe_tostring(v)
  local t = type(v)
  if t == "string" then return v end
  if v == nil then return "" end
  if t == "number" or t == "boolean" then return tostring(v) end
  return "<" .. t .. ">"
end

-- 表 → ipairs 计数；字符串 → 字节长度。数组都按 1..n 连续键构造。
local function count(t)
  if type(t) == "string" then return #t end
  if type(t) ~= "table" then return 0 end
  local n = 0
  for _ in ipairs(t) do n = n + 1 end
  return n
end

local function clamp_int(v, lo, hi, fallback)
  v = tonumber(v)
  if v == nil then v = fallback end
  if v == nil then return lo end
  v = math.floor(v)
  if v < lo then return lo end
  if v > hi then return hi end
  return v
end

local function replace_plain(s, needle, repl)
  if needle == nil or needle == "" then return s end
  local out = {}
  local start = 1
  while true do
    local idx = string.find(s, needle, start, true)
    if idx == nil then
      out[#out + 1] = s:sub(start)
      break
    end
    out[#out + 1] = s:sub(start, idx - 1)
    out[#out + 1] = repl
    start = idx + #needle
  end
  return table.concat(out)
end

-- ───────────────────────── UTF-8 解码 ─────────────────────────

-- 解码 s 中从 i 开始的一个 UTF-8 码点。
-- 成功返回 cp, nextIndex；非法/截断返回 nil, i+1（调用方按单字节跳过）。
local function decode_utf8(s, i)
  local n = #s
  local b1 = s:byte(i)
  if b1 == nil then return nil, i end
  if b1 < 0x80 then return b1, i + 1 end
  if b1 >= 0xC2 and b1 <= 0xDF and i + 1 <= n then
    local b2 = s:byte(i + 1)
    if b2 ~= nil and b2 >= 0x80 and b2 <= 0xBF then
      return (b1 - 0xC0) * 64 + (b2 - 0x80), i + 2
    end
    return nil, i + 1
  end
  if b1 >= 0xE0 and b1 <= 0xEF and i + 2 <= n then
    local b2, b3 = s:byte(i + 1), s:byte(i + 2)
    if b2 ~= nil and b3 ~= nil and b2 >= 0x80 and b2 <= 0xBF
        and b3 >= 0x80 and b3 <= 0xBF then
      local cp = (b1 - 0xE0) * 4096 + (b2 - 0x80) * 64 + (b3 - 0x80)
      if cp >= 0x800 and not (cp >= 0xD800 and cp <= 0xDFFF) then
        return cp, i + 3
      end
    end
    return nil, i + 1
  end
  if b1 >= 0xF0 and b1 <= 0xF4 and i + 3 <= n then
    local b2, b3, b4 = s:byte(i + 1), s:byte(i + 2), s:byte(i + 3)
    if b2 ~= nil and b3 ~= nil and b4 ~= nil
        and b2 >= 0x80 and b2 <= 0xBF
        and b3 >= 0x80 and b3 <= 0xBF
        and b4 >= 0x80 and b4 <= 0xBF then
      local cp = (b1 - 0xF0) * 262144 + (b2 - 0x80) * 4096
        + (b3 - 0x80) * 64 + (b4 - 0x80)
      if cp >= 0x10000 and cp <= 0x10FFFF then
        return cp, i + 4
      end
    end
    return nil, i + 1
  end
  return nil, i + 1
end

-- 逐个码点映射：fn(cp) 返回替换字符串；返回 nil 表示保留原字节片段。
local function map_utf8(s, fn)
  s = tostring(s or "")
  local out = {}
  local i, n = 1, #s
  while i <= n do
    local cp, j = decode_utf8(s, i)
    if cp == nil then
      out[#out + 1] = s:sub(i, j - 1)
    else
      local rep = fn(cp)
      if rep ~= nil then
        out[#out + 1] = rep
      else
        out[#out + 1] = s:sub(i, j - 1)
      end
    end
    i = j
  end
  return table.concat(out)
end

-- 假名判定（按码点，不按字节）。
-- 平假名 U+3041–U+3096 / 迭字符 U+309D–U+309F；
-- 片假名 U+30A1–U+30FA / 迭字符 U+30FD–U+30FF / 长音符 U+30FC；
-- 片假名音标扩展 U+31F0–U+31FF；
-- 半角片假名 U+FF66–U+FF9D，半角浊音/半浊音 U+FF9E–U+FF9F。
-- 故意排除 U+30A0（双连字符）与 U+30FB（中点），避免把中文里的间隔号误报成日文。
local function is_kana_cp(cp)
  return (cp >= 0x3041 and cp <= 0x3096)
    or (cp >= 0x309D and cp <= 0x309F)
    or (cp >= 0x30A1 and cp <= 0x30FA)
    or cp == 0x30FC
    or (cp >= 0x30FD and cp <= 0x30FF)
    or (cp >= 0x31F0 and cp <= 0x31FF)
    or (cp >= 0xFF66 and cp <= 0xFF9F)
end

local function has_kana(s)
  s = tostring(s or "")
  local i, n = 1, #s
  while i <= n do
    local cp, j = decode_utf8(s, i)
    if cp == nil then
      i = j
    else
      if is_kana_cp(cp) then return true end
      i = j
    end
  end
  return false
end

local BOM = string.char(0xEF, 0xBB, 0xBF)

local function strip_bom(s)
  s = tostring(s or "")
  if s:sub(1, 3) == BOM then return s:sub(4) end
  return s
end

-- 截断到 limit 字节，并尽量不切坏 UTF-8 序列。
local function snippet(s, limit)
  s = safe_tostring(s)
  limit = limit or 240
  if #s <= limit then return s end
  local i, cut = 1, 0
  local n = #s
  while i <= n do
    local cp, j = decode_utf8(s, i)
    local stop = (cp ~= nil) and j or (i + 1)
    if stop - 1 > limit then break end
    cut = stop - 1
    i = stop
  end
  if cut <= 0 then return "…" end
  return s:sub(1, cut) .. "…"
end

-- 去掉 API Key / Bearer / key= 查询参数，避免日志与错误消息泄露凭据。
local function scrub_sensitive(s)
  s = safe_tostring(s)
  if ENGINE ~= nil and type(ENGINE.preset) == "table" then
    local key = ENGINE.preset.apiKey
    -- 只清洗长度足够的 key：本地免鉴权端点常用单字符占位 key，
    -- 盲目替换会把正常的英文单词（如 blockReason）切碎。
    if type(key) == "string" and #key >= 8 then
      s = replace_plain(s, key, "[redacted]")
    end
  end
  s = string.gsub(s, "([?&]key=)[^&%s]*", "%1[redacted]")
  s = string.gsub(s, "(Bearer%s+)[%w%-%._~+/=]+", "%1[redacted]")
  s = string.gsub(s, "(x%-api%-key[:=]%s*)[^%s,;]+", "%1[redacted]")
  -- 常见的显式 key 形态（sk-xxx 等）：没有精确 key 可匹配时的兜底。
  s = string.gsub(s, "(sk%-[%w%-_]+)", "[redacted]")
  return s
end

-- ───────────────────────── 空白 / 行 / 查找 ─────────────────────────

local function is_space_byte(b)
  return b == 32 or (b >= 9 and b <= 13)
end

local function is_ideographic_space_at(s, i)
  return i + 2 <= #s
    and s:byte(i) == 0xE3 and s:byte(i + 1) == 0x80 and s:byte(i + 2) == 0x80
end

local function str_trim(s)
  s = tostring(s or "")
  local n = #s
  local first = 1
  while first <= n do
    local b = s:byte(first)
    if is_space_byte(b) then
      first = first + 1
    elseif is_ideographic_space_at(s, first) then
      first = first + 3
    else
      break
    end
  end
  local last = n
  while last >= first do
    local b = s:byte(last)
    if is_space_byte(b) then
      last = last - 1
    elseif last >= first + 2 and is_ideographic_space_at(s, last - 2) then
      last = last - 3
    else
      break
    end
  end
  if last < first then return "" end
  return s:sub(first, last)
end

local function contains(s, sub)
  s = safe_tostring(s)
  sub = safe_tostring(sub)
  if sub == "" then return true end
  return string.find(s, sub, 1, true) ~= nil
end

-- 同时接受 LF、CRLF、CR；不产生末尾空行。
local function split_lines(s)
  local out = {}
  s = tostring(s or "")
  local n = #s
  local startIdx = 1
  local i = 1
  while i <= n do
    local b = s:byte(i)
    if b == 10 or b == 13 then
      out[#out + 1] = s:sub(startIdx, i - 1)
      if b == 13 and i < n and s:byte(i + 1) == 10 then
        i = i + 1
      end
      startIdx = i + 1
    end
    i = i + 1
  end
  if startIdx <= n then
    out[#out + 1] = s:sub(startIdx, n)
  end
  return out
end

-- ───────────────────────── 行号 / Markdown 前缀 ─────────────────────────

local function is_fence(line)
  return #line >= 3 and (line:sub(1, 3) == "```" or line:sub(1, 3) == "~~~")
end

local function normalize_digits(s)
  return map_utf8(s, function(cp)
    if cp >= 0xFF10 and cp <= 0xFF19 then
      return string.char(cp - 0xFF10 + 48)
    end
    return nil
  end)
end

local function to_halfwidth_brackets(s)
  return map_utf8(s, function(cp)
    if cp == 0xFF3B then return "[" end  -- ［
    if cp == 0xFF3D then return "]" end  -- ］
    return nil
  end)
end

local function strip_markdown_prefix(line)
  local t = str_trim(strip_bom(line or ""))
  local n = #t
  local i = 1
  while i <= n do
    local b = t:byte(i)
    if b == 45 or b == 42 or b == 62 or b == 96 or is_space_byte(b) then
      i = i + 1
    else
      local cp, j = decode_utf8(t, i)
      if cp == 0x2191 or cp == 0x3000 then
        i = j
      else
        break
      end
    end
  end
  t = t:sub(i)
  local tl = #t
  while tl >= 2 and t:byte(1) == 96 and t:byte(tl) == 96 do
    t = t:sub(2, tl - 1)
    tl = #t
  end
  return t
end

-- 去掉译文前的冒号/顿号/空格、全角逗号，以及包裹整段的反引号。
local function strip_leading_punct(s)
  s = tostring(s or "")
  local n = #s
  local i = 1
  while i <= n do
    local b = s:byte(i)
    if b == 58 or is_space_byte(b) then
      i = i + 1
    else
      local cp, j = decode_utf8(s, i)
      if cp == 0xFF1A or cp == 0x3001 or cp == 0xFF0C or cp == 0x3000 then
        i = j
      else
        break
      end
    end
  end
  s = s:sub(i)
  local ln = #s
  while ln >= 2 and s:byte(1) == 96 and s:byte(ln) == 96 do
    s = s:sub(2, ln - 1)
    ln = #s
  end
  return s
end

local function parse_numbered_line(line)
  local t = to_halfwidth_brackets(normalize_digits(strip_markdown_prefix(line)))
  if t:sub(1, 1) ~= "[" then return nil end
  local close = t:find("]", 1, true)
  if close == nil or close <= 2 then return nil end
  local num = tonumber(str_trim(t:sub(2, close - 1)))
  if num == nil or num <= 0 then return nil end
  local body = strip_leading_punct(str_trim(t:sub(close + 1)))
  return math.floor(num), body
end

local function first_line(s)
  for _, line in ipairs(split_lines(s)) do
    local t = str_trim(strip_bom(line))
    if t ~= "" and not is_fence(t) then return t end
  end
  return ""
end

-- ───────────────────────── 术语表 ─────────────────────────

local function split_once(line, sep)
  local idx = string.find(line, sep, 1, true)
  if idx == nil then return nil, nil end
  return line:sub(1, idx - 1), line:sub(idx + #sep)
end

local function parse_glossary(text)
  local out = {}
  for _, rawLine in ipairs(split_lines(text)) do
    local line = str_trim(strip_bom(rawLine))
    local src, dst = split_once(line, "=")
    if src == nil then src, dst = split_once(line, "＝") end
    if src ~= nil and dst ~= nil then
      src, dst = str_trim(src), str_trim(dst)
      if src ~= "" and dst ~= "" then
        out[#out + 1] = { src = src, dst = dst }
      end
    end
  end
  return out
end

local function match_glossary(entries, texts)
  local out = {}
  local seen = {}
  for _, e in ipairs(entries) do
    if not seen[e.src] then
      for _, t in ipairs(texts) do
        if contains(t, e.src) then
          out[#out + 1] = e
          seen[e.src] = true
          break
        end
      end
    end
  end
  return out
end

local function format_glossary(entries)
  local lines = {}
  for _, e in ipairs(entries) do
    lines[#lines + 1] = e.src .. "＝" .. e.dst
  end
  return table.concat(lines, "\n")
end

-- ───────────────────────── 提示词 ─────────────────────────

local function system_prompt(target_lang)
  return "你是一位资深的日文→" .. target_lang ..
    "游戏剧本译者，译文要能直接放进游戏发布：忠实、通顺、有文学味，杜绝机翻腔。\n\n" ..
    "【输出协议（最高优先级，必须严格遵守）】\n" ..
    "1. 输入是若干条日文，每条以 [i] 开头（i 为行号）。你必须对每个行号各输出一行，格式为 [i] 译文，行号的数量、数字与顺序必须和输入完全一致：不合并、不拆分、不遗漏、不新增。\n" ..
    "2. 每条译文必须写在同一行内（行内不得出现换行符）；一行就是一条，条与条之间只用一个换行分隔。\n" ..
    "3. 只输出译文行：不要解释、不要备注、不要罗马字注音、不要 Markdown 代码块、不要前言后语。\n" ..
    "4. 输入行首的 [i] 标记必须原样保留；原文中除行首标记外的其它标记（如 <0>、<1>、{name}、%s 这类占位符）必须原样保留在译文对应位置，不得改动、不得删除、不得新增。\n" ..
    "4.1 原文里形如 #命令(参数) 的内联脚本标记（如 #Page、#Hit、#NULL、#IfNumber(...)、#文章表示(0,0)）必须逐字原样保留在它原来的位置，不能翻译、不能删除、不能添加空格或换行。\n" ..
    "5. 每条的台词引号、命令前缀由系统另行处理，你只翻译纯日文句子本身，不要自行添加引号或前缀。\n\n" ..
    "【翻译要求】\n" ..
    "6. 逐条翻译，忠实完整：不漏译、不增译、不概括；原文很短时译文也要同样短促。\n" ..
    "7. 人名、地名、组织、招式等专有名词按通行中文写法统一，有术语表时必须采用术语表译法。\n" ..
    "8. 贴合角色语气与口癖：第一人称、敬语、粗话、孩童腔、书面腔各归其位；人物之间的称呼前后一致。\n" ..
    "9. 拟声拟态词、笑声、惊叫按中文游戏习惯译出，译文里不应残留任何假名。\n" ..
    "10. 句式按中文语序自然重组，用" .. target_lang .. "，避免翻译腔。\n\n" ..
    "【译文纯净度（务必执行）】\n" ..
    "11. 严禁残留日语句末语气与口癖（ね、よ、な、さ、ぞ、ぜ、わ、かな、ってば等）：必须按中文语感吸收或删掉，不得音译成「呢哦呀啊」之类硬凑；反例「そうだね」不要译成「是啊呢」，要译成「是啊」或「没错」。\n" ..
    "12. 严禁残留日语人称与称谓的日式说法（僕、俺、私、君、お前、さん、くん、ちゃん、様、先辈等）：一律转成中文习惯（我、老子、你、小X、阿X、前辈等），不要保留「桑、酱、君」。\n" ..
    "13. 严禁把日文感叹词照搬（ええ→嗯，えっ→咦，はあ→唉，あら→哎呀，ふふ→呵呵，うん→嗯）；严禁逐字直译日语惯用表达（〜てしまった、〜ので、〜わけではない等按中文叙述习惯自然落地）。\n\n" ..
    "【成人与暴力内容】\n" ..
    "14. 原作含性、情色、暴力的露骨描写时照译不误：不删减、不淡化、不跳过、不用省略号含糊带过；粗话、辱骂照原强度译出，不要净化。\n"
end

local function chunk_user_prompt(items, terms, target_lang)
  local parts = {}
  parts[#parts + 1] = string.format("【待翻译条数：%d，请翻译成%s】\n", count(items), target_lang)
  if count(terms) > 0 then
    parts[#parts + 1] = "【术语表（必须严格采用下列译法）】\n" .. format_glossary(terms) .. "\n"
  end
  for i, text in ipairs(items) do
    parts[#parts + 1] = string.format("[%d] %s\n", i, text)
  end
  local nums = {}
  for i = 1, count(items) do nums[#nums + 1] = tostring(i) end
  parts[#parts + 1] = "【最后提醒】只输出 " .. count(items) ..
    " 行，每行以 [行号] 开头，行号依次是" .. table.concat(nums, "、") ..
    "。除此之外不得有任何字符。"
  return table.concat(parts)
end

local function single_user_prompt(text, terms, target_lang)
  local parts = {}
  parts[#parts + 1] = string.format("【只翻译下面这一条，翻译成%s】\n", target_lang)
  if count(terms) > 0 then
    parts[#parts + 1] = "【术语表（必须严格采用下列译法）】\n" .. format_glossary(terms) .. "\n"
  end
  parts[#parts + 1] = "[1] " .. text .. "\n"
  parts[#parts + 1] = "【最后提醒】只输出 1 行，以 [1] 开头。除此之外不得有任何字符。"
  return table.concat(parts)
end

local function review_user_prompt(orig, current, prev, nxt, target_lang)
  local parts = {}
  parts[#parts + 1] = string.format("【最终复核：下面这条%s译文可能残留了日文，请复核】\n", target_lang)
  parts[#parts + 1] = "原始日文：\n" .. orig .. "\n"
  parts[#parts + 1] = "当前译文：\n" .. current .. "\n"
  if count(prev) > 0 then
    parts[#parts + 1] = "上文（仅供理解语境，不要翻译）：\n" .. table.concat(prev, "\n") .. "\n"
  end
  if count(nxt) > 0 then
    parts[#parts + 1] = "下文（仅供理解语境，不要翻译）：\n" .. table.concat(nxt, "\n") .. "\n"
  end
  parts[#parts + 1] = "【要求】只输出最终译文一行（不要行号、不要解释、不要残留任何假名）；如果当前译文已经没有问题，原样输出它；如果确实无需改动，输出 KEEP。"
  return table.concat(parts)
end

-- ───────────────────────── 响应 → 文本 ─────────────────────────

-- 解析 "[i] 译文" 行。返回 got[i] 与缺失行号列表。
-- 非编号行在行号尚未收齐时视为上一行的换行续写；行号收齐后出现的说明文字忽略。
local function parse_chunk_response(text, n)
  local got = {}
  local gotCount = 0
  local last = 0
  for _, line in ipairs(split_lines(text)) do
    local raw = strip_bom(line)
    local trimmed = str_trim(raw)
    if trimmed ~= "" and not is_fence(trimmed) then
      local idx, body = parse_numbered_line(raw)
      if idx == nil then
        if last > 0 and last <= n and gotCount < n then
          got[last] = (got[last] or "") .. trimmed
        end
      elseif idx >= 1 and idx <= n then
        if got[idx] == nil then gotCount = gotCount + 1 end
        got[idx] = (got[idx] or "") .. (body or "")
        last = idx
      end
    end
  end
  local clean = {}
  local missing = {}
  for i = 1, n do
    if got[i] ~= nil and str_trim(got[i]) ~= "" then
      clean[i] = str_trim(got[i])
    else
      missing[#missing + 1] = i
    end
  end
  return clean, missing
end

local function strip_single_fallback(text)
  for _, line in ipairs(split_lines(text)) do
    local t = str_trim(strip_bom(line))
    if t ~= "" and not is_fence(t) then
      for _, prefix in ipairs({ "译文：", "译文:", "翻译：", "翻译:", "输出：", "输出:" }) do
        if t:sub(1, #prefix) == prefix then
          t = str_trim(t:sub(#prefix + 1))
        end
      end
      local _, body = parse_numbered_line(t)
      if body ~= nil and str_trim(body) ~= "" then return str_trim(body) end
      if body == nil then return t end
    end
  end
  return ""
end

local function as_table(v)
  if type(v) == "table" then return v end
  return {}
end

local function num_or_zero(v)
  local n = tonumber(v)
  if n == nil then return 0 end
  return n
end

local function text_of(v)
  if v == nil then return "" end
  if type(v) == "string" then return v end
  if type(v) == "number" or type(v) == "boolean" then return tostring(v) end
  if type(v) == "table" then return "" end
  return tostring(v)
end

local function extract_openai_chat(resp)
  if type(resp) ~= "table" then
    return "", "", 0, 0, "OpenAI Chat 响应不是 JSON 对象"
  end
  local usage = as_table(resp.usage)
  local pt = num_or_zero(usage.prompt_tokens)
  local ct = num_or_zero(usage.completion_tokens)
  local choices = resp.choices
  if type(choices) ~= "table" then
    return "", "", pt, ct, "OpenAI Chat 响应缺少 choices 数组"
  end
  local choice = choices[1]
  if type(choice) ~= "table" then
    return "", "", pt, ct, "OpenAI Chat 响应 choices 为空"
  end
  local finish = text_of(choice.finish_reason)
  local msg = choice.message
  local content
  if type(msg) == "table" then content = msg.content end
  if content == nil then content = choice.text end
  local text = ""
  if type(content) == "string" then
    text = content
  elseif type(content) == "table" then
    local parts = {}
    for _, item in ipairs(content) do
      if type(item) == "string" then
        parts[#parts + 1] = item
      elseif type(item) == "table" and item.text ~= nil then
        parts[#parts + 1] = text_of(item.text)
      end
    end
    text = table.concat(parts)
  elseif content ~= nil then
    text = text_of(content)
  end
  return text, finish, pt, ct, nil
end

local function extract_openai_responses(resp)
  if type(resp) ~= "table" then
    return "", "", 0, 0, "OpenAI Responses 响应不是 JSON 对象"
  end
  local usage = as_table(resp.usage)
  local pt = num_or_zero(usage.input_tokens)
  local ct = num_or_zero(usage.output_tokens)
  local parts = {}
  local sawOutput = false
  local output = resp.output
  if type(output) == "table" then
    sawOutput = true
    for _, item in ipairs(output) do
      if type(item) == "table" and item.type == "message" then
        local content = item.content
        if type(content) == "table" then
          for _, c in ipairs(content) do
            if type(c) == "table" and c.type == "output_text" and c.text ~= nil then
              parts[#parts + 1] = text_of(c.text)
            end
          end
        end
      elseif type(item) == "table" and item.text ~= nil then
        -- 兼容部分兼容层直接把 message 压平的情况。
        parts[#parts + 1] = text_of(item.text)
      end
    end
  end
  local text = table.concat(parts)
  if text == "" and type(resp.output_text) == "string" then
    text = resp.output_text
    sawOutput = true
  end
  if not sawOutput then
    return "", "", pt, ct, "OpenAI Responses 响应缺少 output / output_text"
  end
  local finish = text_of(resp.status)
  local incomplete = resp.incomplete_details
  if type(incomplete) == "table" then
    if incomplete.reason ~= nil then finish = text_of(incomplete.reason) end
  elseif type(incomplete) == "string" and incomplete ~= "" then
    finish = incomplete
  end
  return text, finish, pt, ct, nil
end

local function extract_anthropic(resp)
  if type(resp) ~= "table" then
    return "", "", 0, 0, "Anthropic 响应不是 JSON 对象"
  end
  local usage = as_table(resp.usage)
  local pt = num_or_zero(usage.input_tokens)
  local ct = num_or_zero(usage.output_tokens)
  local content = resp.content
  local parts = {}
  local seen = false
  if type(content) == "string" then
    parts[#parts + 1] = content
    seen = true
  elseif type(content) == "table" then
    seen = true
    for _, c in ipairs(content) do
      if type(c) == "table" then
        if (c.type == nil or c.type == "text") and c.text ~= nil then
          parts[#parts + 1] = text_of(c.text)
        end
      elseif type(c) == "string" then
        parts[#parts + 1] = c
      end
    end
  end
  if not seen then
    return "", "", pt, ct, "Anthropic 响应缺少 content"
  end
  return table.concat(parts), text_of(resp.stop_reason), pt, ct, nil
end

local function extract_gemini(resp)
  if type(resp) ~= "table" then
    return "", "", 0, 0, "Gemini 响应不是 JSON 对象"
  end
  local usage = as_table(resp.usageMetadata)
  local pt = num_or_zero(usage.promptTokenCount)
  local ct = num_or_zero(usage.candidatesTokenCount)
  local candidates = resp.candidates
  if type(candidates) ~= "table" then
    local block = ""
    if type(resp.promptFeedback) == "table" and resp.promptFeedback.blockReason ~= nil then
      block = "（blockReason=" .. safe_tostring(resp.promptFeedback.blockReason) .. "）"
    end
    return "", "", pt, ct, "Gemini 响应缺少 candidates" .. block .. "（可能被安全策略拦截或模型不可用）"
  end
  local cand = candidates[1]
  if type(cand) ~= "table" then
    return "", "", pt, ct, "Gemini 响应 candidates 为空（可能被安全策略拦截）"
  end
  local finish = text_of(cand.finishReason)
  local parts = {}
  local content = cand.content
  if type(content) == "table" and type(content.parts) == "table" then
    for _, p in ipairs(content.parts) do
      if type(p) == "table" and p.text ~= nil then
        parts[#parts + 1] = text_of(p.text)
      end
    end
  end
  return table.concat(parts), finish, pt, ct, nil
end

local EXTRACTORS = {
  openai_chat = extract_openai_chat,
  openai_responses = extract_openai_responses,
  anthropic_messages = extract_anthropic,
  gemini = extract_gemini,
}

local KNOWN_KINDS = {
  openai_chat = true,
  openai_responses = true,
  anthropic_messages = true,
  gemini = true,
}

-- 结束原因是否表示“输出被预算截断”。不同协议字段不同：
-- OpenAI length / Anthropic max_tokens / Gemini MAX_TOKENS / Responses incomplete。
local function is_truncated_finish(finish)
  local f = tostring(finish or ""):lower()
  if f == "" then return false end
  return contains(f, "length")
    or contains(f, "max_tokens")
    or contains(f, "max_output")
    or contains(f, "token_limit")
    or contains(f, "incomplete")
end

-- ───────────────────────── 请求构造 ─────────────────────────

local function is_reasoning_model(model)
  local m = tostring(model or ""):lower()
  return contains(m, "reflection") or contains(m, "reasoning")
    or m:sub(1, 2) == "o1" or m:sub(1, 2) == "o3" or m:sub(1, 2) == "o4"
end

local function trim_slash(s)
  s = tostring(s or "")
  local n = #s
  while n > 0 and s:byte(n) == 47 do
    n = n - 1
  end
  return s:sub(1, n)
end

-- 兼容用户直接填入完整端点（.../chat/completions、.../responses）：
-- 已是端点就原样使用，绝不在端点后再拼 /v1；否则仅在缺少版本段时补 /v1。
local function ends_with(s, suffix)
  return #s >= #suffix and s:sub(#s - #suffix + 1) == suffix
end

-- 只在真正存在 /v1 段时视为已带版本，避免把主机名里的 "v1" 误判。
local function has_version_segment(s)
  return ends_with(s, "/v1") or contains(s, "/v1/") or contains(s, "/v1beta/")
    or ends_with(s, "/v1beta")
end

local function openai_endpoint(base_url, endpoint)
  local b = trim_slash(base_url)
  if ends_with(b, endpoint) then return b end
  if not has_version_segment(b) then b = b .. "/v1" end
  return b .. endpoint
end

local function is_url_safe(b)
  return (b >= 65 and b <= 90) or (b >= 97 and b <= 122) or (b >= 48 and b <= 57)
    or b == 45 or b == 46 or b == 95 or b == 126
end

local function url_encode(s)
  s = tostring(s or "")
  local out = {}
  local n = #s
  for i = 1, n do
    local b = s:byte(i)
    if is_url_safe(b) then
      out[#out + 1] = s:sub(i, i)
    else
      out[#out + 1] = string.format("%%%02X", b)
    end
  end
  return table.concat(out)
end

local function build_request(preset, system, user, temperature, max_tokens)
  local kind = tostring(preset.apiKind or "openai_chat")
  local out = {
    op = "http",
    method = "POST",
    kind = kind,
    timeout = preset.timeoutSeconds or 120,
  }
  -- 不下发 maxRetries：重试语义完全归 Lua（由档位预算驱动），
  -- 宿主每次调用只发一次请求，避免两层重试叠加放大配额消耗。
  if kind == "openai_chat" then
    local url = openai_endpoint(preset.baseUrl, "/chat/completions")
    out.url = url
    out.headers = {
      ["Content-Type"] = "application/json",
      ["Authorization"] = "Bearer " .. tostring(preset.apiKey or ""),
    }
    local body = {
      model = preset.model,
      messages = {
        { role = "system", content = system },
        { role = "user", content = user },
      },
      temperature = temperature,
      max_tokens = max_tokens,
    }
    if is_reasoning_model(preset.model) then body.reasoning_effort = "low" end
    out.body = body
  elseif kind == "openai_responses" then
    local url = openai_endpoint(preset.baseUrl, "/responses")
    out.url = url
    out.headers = {
      ["Content-Type"] = "application/json",
      ["Authorization"] = "Bearer " .. tostring(preset.apiKey or ""),
    }
    local body = {
      model = preset.model,
      input = {
        { role = "system", content = system },
        { role = "user", content = user },
      },
      temperature = temperature,
      max_output_tokens = max_tokens,
    }
    if is_reasoning_model(preset.model) then body.reasoning = { effort = "low" } end
    out.body = body
  elseif kind == "anthropic_messages" then
    local b = trim_slash(preset.baseUrl)
    if ends_with(b, "/messages") then
      -- 用户填的就是完整端点，原样使用。
    else
      if not has_version_segment(b) then b = b .. "/v1" end
      b = b .. "/messages"
    end
    out.url = b
    out.headers = {
      ["Content-Type"] = "application/json",
      ["x-api-key"] = tostring(preset.apiKey or ""),
      ["anthropic-version"] = "2023-06-01",
    }
    out.body = {
      model = preset.model,
      max_tokens = max_tokens,
      temperature = temperature,
      system = system,
      messages = { { role = "user", content = user } },
    }
  elseif kind == "gemini" then
    local b = trim_slash(preset.baseUrl)
    local endpoint
    if contains(b, ":generateContent") then
      -- 完整端点（含 :generateContent）原样使用，仅补 key。
      endpoint = b
      if not contains(endpoint, "key=") then
        endpoint = endpoint .. (contains(endpoint, "?") and "&key=" or "?key=")
          .. url_encode(preset.apiKey or "")
      end
    else
      if not has_version_segment(b) then b = b .. "/v1beta" end
      endpoint = b .. "/models/" .. url_encode(preset.model) ..
        ":generateContent?key=" .. url_encode(preset.apiKey or "")
    end
    out.url = endpoint
    out.headers = { ["Content-Type"] = "application/json" }
    out.body = {
      systemInstruction = { parts = { { text = system } } },
      contents = { { role = "user", parts = { { text = user } } } },
      generationConfig = {
        temperature = temperature,
        maxOutputTokens = max_tokens,
      },
    }
  else
    error("unknown api kind: " .. kind)
  end
  return out
end

-- ───────────────────────── 档位（唯一权威） ─────────────────────────
-- normal 4 / 20 / 2；fast 8 / 30 / 1；turbo 12 / 40 / 0。
-- singleTokens 沿用旧实现的 8192 / 4096 / 2048；reviewTokens 固定 4096。
local SPEED = {
  normal = { concurrency = 4, chunkSize = 20, retryLimit = 2, review = true, singleTokens = 8192 },
  fast = { concurrency = 8, chunkSize = 30, retryLimit = 1, review = true, singleTokens = 4096 },
  turbo = { concurrency = 12, chunkSize = 40, retryLimit = 0, review = false, singleTokens = 2048 },
}

for k, v in pairs(SPEED) do
  if type(v) ~= "table" or type(v.concurrency) ~= "number"
      or type(v.chunkSize) ~= "number" or type(v.retryLimit) ~= "number" then
    error("bad SPEED profile: " .. tostring(k))
  end
end

local MAX_SPLIT_DEPTH = 2
local REVIEW_TOKENS = 4096

-- ───────────────────────── 宿主原语与统计 ─────────────────────────

local function host_log(level, message)
  if type(host) == "table" and type(host.log) == "function" then
    pcall(host.log, tostring(level), tostring(message))
  end
end

local function host_now_ms()
  if type(host) == "table" and type(host.now_ms) == "function" then
    local ok, value = pcall(host.now_ms)
    if ok then return tonumber(value) or 0 end
  end
  return 0
end

local function host_progress(current, total)
  if type(host) == "table" and type(host.progress) == "function" then
    pcall(host.progress, current, total)
  end
end

local function host_stat(payload)
  if type(host) == "table" and type(host.stat) == "function" then
    pcall(host.stat, payload)
  end
end

local function emit_stat()
  local st = ENGINE.stats
  local elapsedMs = host_now_ms() - ENGINE.startedAt
  local ups = 0
  if elapsedMs > 0 then
    ups = ENGINE.doneUnits / (elapsedMs / 1000)
  end
  host_stat({
    promptTokens = st.promptTokens,
    completionTokens = st.completionTokens,
    requests = st.requests,
    failed = st.failed,
    elapsedMs = elapsedMs,
    unitsPerSecond = ups,
  })
end

local function count_done()
  local n = 0
  for _, job in ipairs(ENGINE.jobs or {}) do
    if job.result ~= nil and not job.skipped then n = n + 1 end
  end
  return n
end

local function report_progress()
  ENGINE.doneUnits = count_done()
  host_progress(ENGINE.doneUnits, ENGINE.total)
end

local function record_request(chat)
  ENGINE.stats.requests = ENGINE.stats.requests + 1
  ENGINE.stats.promptTokens = ENGINE.stats.promptTokens + num_or_zero(chat.promptTokens)
  ENGINE.stats.completionTokens = ENGINE.stats.completionTokens + num_or_zero(chat.completionTokens)
end

-- 认证/端点类错误视为致命：继续重试只会浪费配额，直接中止并给出可操作提示。
local function request_failed(err, kind)
  if kind == "cancel" then return end
  ENGINE.stats.requests = ENGINE.stats.requests + 1
  ENGINE.stats.failed = ENGINE.stats.failed + 1
  local msg = scrub_sensitive(safe_tostring(err))
  if msg == "" then msg = "请求失败（宿主未提供错误详情）" end
  ENGINE.lastError = msg
  ENGINE.lastErrorKind = kind
  if ENGINE.fatalError == nil then
    host_log("error", "请求失败：" .. msg)
    if kind == "auth" or kind == "endpoint" then
      ENGINE.fatalError = msg
      ENGINE.fatalCode = (kind == "auth") and "auth_failed" or "endpoint_not_found"
      host_log("error", "翻译已中止：" .. msg)
    end
  end
end

local function is_cancel_result(resp)
  if type(resp) ~= "table" then return false end
  if resp.cancelled == true or resp.canceled == true then return true end
  local e = resp.error
  if type(e) == "string" then
    local l = e:lower()
    return l == "cancelled" or l == "canceled" or l == "已取消"
      or contains(l, "cancelled") or contains(l, "canceled")
  end
  return false
end

local function classify_error(status, body, msg)
  local text = (safe_tostring(body) .. " " .. safe_tostring(msg)):lower()
  if status == 401 or status == 403 then return "auth" end
  if contains(text, "unauthorized") or contains(text, "invalid api key")
      or contains(text, "incorrect api key") or contains(text, "invalid key")
      or contains(text, "api_key") or contains(text, "authentication")
      or contains(text, "permission denied") or contains(text, "forbidden")
      or contains(text, "令牌") or contains(text, "密钥") then
    return "auth"
  end
  if status == 404 or contains(text, "not found") then return "endpoint" end
  if status == 429 or contains(text, "rate limit") or contains(text, "too many requests") then
    return "rate"
  end
  if status >= 500 then return "server" end
  if contains(text, "timeout") or contains(text, "timed out")
      or contains(text, "connection") or contains(text, "network")
      or contains(text, "socket") then
    return "transport"
  end
  return "http"
end

local function status_error(status, body)
  local detail = snippet(scrub_sensitive(safe_tostring(body)))
  local kind = classify_error(status, body, "")
  local prefix
  if status == 401 or status == 403 or kind == "auth" then
    prefix = "认证失败（HTTP " .. status .. "）：请检查 API Key、Base URL 与模型权限"
  elseif status == 404 or kind == "endpoint" then
    prefix = "接口不存在（HTTP " .. status .. "）：请检查 Base URL 与模型名"
  elseif status == 429 then
    prefix = "请求被限流（HTTP 429）：请稍后重试或降低并发"
  elseif status >= 500 then
    prefix = "服务端错误（HTTP " .. status .. "）"
  else
    prefix = "HTTP " .. status .. " 请求失败"
  end
  if detail ~= "" then prefix = prefix .. "：" .. detail end
  return prefix, kind
end

-- 执行一次“响应 → 文本”。成功返回 {text,finish,...}, nil；失败返回 nil, err, kind。
-- kind = cancel / auth / endpoint / rate / server / transport / invalid / host / config / http。
local function do_chat(call, resp)
  if type(resp) ~= "table" then
    return nil, "宿主未返回本次调用的结果", "host"
  end
  if is_cancel_result(resp) then
    return nil, nil, "cancel"
  end
  local status = tonumber(resp.status) or 0
  if resp.error ~= nil and safe_tostring(resp.error) ~= "" then
    local msg = scrub_sensitive(safe_tostring(resp.error))
    local kind = classify_error(status, resp.body, msg)
    if kind == "auth" then
      msg = "认证失败：请检查 API Key、Base URL 与模型权限（" .. snippet(msg, 200) .. "）"
    end
    return nil, msg, kind
  end
  if status ~= 0 and (status < 200 or status >= 300) then
    local msg, kind = status_error(status, resp.body)
    return nil, msg, kind
  end
  if resp.ok == false then
    return nil, "请求失败（宿主未提供错误详情）", "transport"
  end
  local body = strip_bom(safe_tostring(resp.body))
  if str_trim(body) == "" then
    return nil, string.format("响应体为空（HTTP %d）", status), "invalid"
  end
  if type(host) ~= "table" or type(host.json_decode) ~= "function" then
    return nil, "宿主未注册 host.json_decode，无法解析响应", "host"
  end
  local okJson, decoded = pcall(host.json_decode, body)
  if not okJson then
    return nil, "JSON 解析失败：" .. snippet(scrub_sensitive(safe_tostring(decoded))), "invalid"
  end
  if decoded == nil then
    return nil, "响应 JSON 为 null（服务端未返回内容）", "invalid"
  end
  if type(decoded) ~= "table" then
    return nil, "响应不是 JSON 对象：" .. snippet(scrub_sensitive(body)), "invalid"
  end
  local extractor = EXTRACTORS[call.kind]
  if extractor == nil then
    return nil, "未知 API 协议：" .. tostring(call.kind), "config"
  end
  local okExtract, a, b, c, d, xerr = pcall(extractor, decoded)
  if not okExtract then
    return nil, "响应解析异常：" .. snippet(scrub_sensitive(safe_tostring(a))), "invalid"
  end
  if xerr ~= nil then
    return nil, scrub_sensitive(safe_tostring(xerr)), "invalid"
  end
  return {
    text = a or "",
    finish = b or "",
    promptTokens = c or 0,
    completionTokens = d or 0,
  }, nil
end

-- ───────────────────────── 任务 / 分块 ─────────────────────────

local function make_chunks(jobs, size)
  local chunks = {}
  size = clamp_int(size, 1, 1000, 20)
  local total = #jobs
  local i = 1
  while i <= total do
    local chunk = {}
    local stop = math.min(total, i + size - 1)
    for j = i, stop do
      chunk[#chunk + 1] = j
    end
    chunks[#chunks + 1] = chunk
    i = stop + 1
  end
  return chunks
end

local function build_jobs(units)
  local jobs = {}
  local seen = {}
  for _, u in ipairs(units or {}) do
    if type(u) ~= "table" then
      host_log("warn", "跳过非表条目（units 里含 " .. type(u) .. "）")
    elseif u.kind == "raw" then
      -- raw 数据原样保留，不翻译。
    else
      local id = u.id
      if id == nil or tostring(id) == "" then
        host_log("warn", "跳过缺少 id 的条目")
      else
        id = tostring(id)
        local text = u.text
        if type(text) ~= "string" then
          text = (text == nil) and "" or tostring(text)
        end
        if has_kana(text) then
          if seen[id] then
            host_log("warn", "跳过重复 unit id（" .. id .. "），避免写回歧义")
          else
            seen[id] = true
            jobs[#jobs + 1] = {
              id = id,
              kind = safe_tostring(u.kind),
              speaker = safe_tostring(u.speaker),
              orig = text,
              result = nil,
              skipped = false,
              attempts = 0,
            }
          end
        end
      end
    end
  end
  return jobs
end

local function build_call_for_item(item)
  if item.kind == "chunk" then
    local texts = {}
    for _, ji in ipairs(item.chunk) do
      texts[#texts + 1] = ENGINE.jobs[ji].orig
    end
    item.terms = match_glossary(ENGINE.glossary, texts)
    local user = chunk_user_prompt(texts, item.terms, ENGINE.targetLang)
    return build_request(ENGINE.preset, ENGINE.system, user, ENGINE.temperature, ENGINE.chunkTokens)
  elseif item.kind == "single" then
    local job = ENGINE.jobs[item.jobIndex]
    item.job = job
    item.terms = match_glossary(ENGINE.glossary, { job.orig })
    local user = single_user_prompt(job.orig, item.terms, ENGINE.targetLang)
    return build_request(ENGINE.preset, ENGINE.system, user, ENGINE.temperature, ENGINE.singleTokens)
  elseif item.kind == "review" then
    local job = ENGINE.jobs[item.jobIndex]
    item.job = job
    local prev, nxt = {}, {}
    for k = item.jobIndex - 1, 1, -1 do
      if #prev >= ENGINE.dataPoints then break end
      table.insert(prev, 1, ENGINE.jobs[k].orig)
    end
    for k = item.jobIndex + 1, #ENGINE.jobs do
      if #nxt >= ENGINE.dataPoints then break end
      nxt[#nxt + 1] = ENGINE.jobs[k].orig
    end
    local user = review_user_prompt(job.orig, job.result or "", prev, nxt, ENGINE.targetLang)
    return build_request(ENGINE.preset, ENGINE.system, user, ENGINE.temperature, ENGINE.reviewTokens)
  end
  error("bad work item kind: " .. tostring(item.kind))
end

-- 取队列前 N 个（N = 档位并发上限），组成一次全 HTTP batch。
-- 宿主可并发执行 calls；results 必须按 calls 下标回灌（Lua 依赖稳定顺序）。
run_queue = function()
  if #ENGINE.queue == 0 then return nil end
  local picked = {}
  local calls = {}
  local limit = math.max(1, ENGINE.concurrency)
  while #ENGINE.queue > 0 and #picked < limit do
    local item = table.remove(ENGINE.queue, 1)
    local okBuild, err = pcall(function()
      item.call = build_call_for_item(item)
    end)
    if not okBuild then
      host_log("error", "构造请求失败：" .. scrub_sensitive(safe_tostring(err)))
      ENGINE.fatalError = "构造请求失败：" .. scrub_sensitive(safe_tostring(err))
      ENGINE.fatalCode = "internal"
      return nil
    end
    picked[#picked + 1] = item
    calls[#calls + 1] = item.call
  end
  ENGINE.active = picked
  -- 本批 calls 全是 http：宿主可并发执行，但必须按 calls 下标回灌结果。
  local allHttp = true
  for _, c in ipairs(calls) do
    if c.op ~= "http" then allHttp = false break end
  end
  return { op = "batch", calls = calls, parallel = allHttp }
end

-- ───────────────────────── 结果处理 ─────────────────────────

-- 防止同一 job 被多个路径（缺失行号 / 残留假名）重复入队。
local function enqueue_single(jobIndex)
  if ENGINE.retryPending[jobIndex] then return false end
  ENGINE.retryPending[jobIndex] = true
  ENGINE.retryQueue[#ENGINE.retryQueue + 1] = { kind = "single", jobIndex = jobIndex }
  return true
end

local function process_chunk(item, resp)
  local chat, err, kind = do_chat(item.call, resp)
  if kind == "cancel" then
    ENGINE.cancelled = true
    return
  end
  if chat == nil then
    request_failed(err, kind)
    if ENGINE.fatalError ~= nil then
      for _, ji in ipairs(item.chunk) do ENGINE.jobs[ji].skipped = true end
      return
    end
    for _, ji in ipairs(item.chunk) do
      local job = ENGINE.jobs[ji]
      job.attempts = job.attempts + 1
      if job.attempts <= ENGINE.retryLimit then
        enqueue_single(ji)
      else
        job.skipped = true
        host_log("warn", string.format("整块失败且重试达上限，保留原文（unit=%s）", job.id))
      end
    end
    return
  end
  record_request(chat)
  local text = chat.text or ""
  local total = #item.chunk
  local got, missing = parse_chunk_response(text, total)
  -- 单条块允许模型直接给出裸译文（不带 [1]）：先按 [1] 解析，
  -- 失败再取首行正文，避免为这种常见输出白耗一次重试预算。
  if total == 1 and (got[1] == nil or str_trim(got[1]) == "") then
    local bare = strip_single_fallback(text)
    if str_trim(bare) ~= "" then
      got[1] = str_trim(bare)
      missing = {}
    end
  end
  local empty = str_trim(text) == ""
  local truncated = is_truncated_finish(chat.finish)
  if empty then
    host_log("warn", string.format("响应为空（协议=%s，finish=%s，%d 条）",
      tostring(item.call.kind), tostring(chat.finish), total))
  elseif truncated then
    host_log("warn", string.format("响应疑似被截断（协议=%s，finish=%s，缺 %d/%d 条）",
      tostring(item.call.kind), tostring(chat.finish), #missing, total))
  end
  local shouldSplit = total > 1 and (empty or (truncated and #missing > total / 2))
  if shouldSplit then
    local depth = item.depth or 0
    if depth < MAX_SPLIT_DEPTH then
      local middle = math.floor(total / 2)
      if middle >= 1 and middle < total then
        local left, right = {}, {}
        for i = 1, middle do left[#left + 1] = item.chunk[i] end
        for i = middle + 1, total do right[#right + 1] = item.chunk[i] end
        host_log("warn", string.format("块输出为空或截断（finish=%s），拆成 %d+%d 条重试",
          tostring(chat.finish), middle, total - middle))
        table.insert(ENGINE.queue, 1, { kind = "chunk", chunk = right, depth = depth + 1 })
        table.insert(ENGINE.queue, 1, { kind = "chunk", chunk = left, depth = depth + 1 })
        return
      end
    end
    -- 深度到上限仍空/截断：退回逐条重试，每条的预算独立。
    host_log("warn", "拆块已达上限，改为逐条重试")
    for _, ji in ipairs(item.chunk) do
      local job = ENGINE.jobs[ji]
      job.attempts = job.attempts + 1
      if job.attempts <= ENGINE.retryLimit then
        enqueue_single(ji)
      else
        job.skipped = true
        host_log("warn", string.format("拆块后仍失败，保留原文（unit=%s）", job.id))
      end
    end
    return
  end
  for pos, ji in ipairs(item.chunk) do
    local t = got[pos]
    if t ~= nil and t ~= "" then ENGINE.jobs[ji].result = t end
  end
  for _, m in ipairs(missing) do
    local ji = item.chunk[m]
    local job = ENGINE.jobs[ji]
    job.attempts = job.attempts + 1
    if job.attempts <= ENGINE.retryLimit then
      enqueue_single(ji)
    else
      job.skipped = true
      host_log("warn", string.format("行号 %d 缺失且重试达上限，保留原文（unit=%s）", m, job.id))
    end
  end
  for _, ji in ipairs(item.chunk) do
    local job = ENGINE.jobs[ji]
    if job.result ~= nil and not job.skipped and has_kana(job.result) then
      job.attempts = job.attempts + 1
      if job.attempts <= ENGINE.retryLimit then
        enqueue_single(ji)
      end
    end
  end
  report_progress()
end

local function process_single(item, resp)
  local job = item.job or ENGINE.jobs[item.jobIndex]
  if job == nil then return end
  local chat, err, kind = do_chat(item.call, resp)
  if kind == "cancel" then
    ENGINE.cancelled = true
    return
  end
  if chat == nil then
    request_failed(err, kind)
    if ENGINE.fatalError ~= nil then
      job.skipped = true
      return
    end
    job.attempts = job.attempts + 1
    if job.attempts <= ENGINE.retryLimit then
      enqueue_single(item.jobIndex)
    else
      job.skipped = true
      host_log("warn", string.format("单条重试失败，保留原文（unit=%s）", job.id))
    end
    report_progress()
    return
  end
  record_request(chat)
  local text = chat.text or ""
  local got = parse_chunk_response(text, 1)
  local t = got[1]
  if t == nil or str_trim(t) == "" then t = strip_single_fallback(text) end
  local trimmed = str_trim(t)
  if trimmed ~= "" then
    job.result = trimmed
    if has_kana(trimmed) then
      job.attempts = job.attempts + 1
      if job.attempts <= ENGINE.retryLimit then
        enqueue_single(item.jobIndex)
        host_log("warn", string.format("译文仍含假名，继续重试（unit=%s）", job.id))
      else
        host_log("warn", string.format("译文仍含假名且重试达上限，保留译文（unit=%s）", job.id))
      end
    end
  else
    job.attempts = job.attempts + 1
    if job.attempts <= ENGINE.retryLimit then
      enqueue_single(item.jobIndex)
      host_log("warn", string.format("单条译文为空（finish=%s），重试（unit=%s）",
        tostring(chat.finish), job.id))
    else
      job.skipped = true
      host_log("warn", string.format("单条译文为空且重试达上限，保留原文（unit=%s）", job.id))
    end
  end
  report_progress()
end

local function process_review(item, resp)
  local job = item.job or ENGINE.jobs[item.jobIndex]
  if job == nil then return end
  local chat, err, kind = do_chat(item.call, resp)
  if kind == "cancel" then
    ENGINE.cancelled = true
    return
  end
  if chat == nil then
    request_failed(err, kind)
    host_log("warn", string.format("最终通检失败（unit=%s），保留当前译文", job.id))
    return
  end
  record_request(chat)
  local out = first_line(chat.text or "")
  if out == "" or out == "KEEP" then return end
  if contains(out, "最终复核") then return end
  local _, body = parse_numbered_line(out)
  local final = body ~= nil and str_trim(body) or str_trim(out)
  if final ~= "" and final ~= "KEEP" then
    job.result = final
  end
end

-- ───────────────────────── 状态机 ─────────────────────────

local function done_action(action)
  ENGINE.phase = "done"
  if action.code == nil then action.code = "internal" end
  ENGINE.finalAction = action
  emit_stat()
  return action
end

local function total_unit_count()
  return count(ENGINE.cfg and ENGINE.cfg.units or {})
end

local function terminal_action()
  if ENGINE.cancelled then
    host_log("info", "任务已取消")
    -- 取消不写回目标文件，因此 translated 计 0（进度事件里仍有已完成数）。
    return done_action({
      op = "done", ok = false, cancelled = true, code = "cancelled", error = "已取消",
      translated = 0, skipped = total_unit_count(),
    })
  end
  if ENGINE.fatalError ~= nil then
    -- 致命错误未写回目标文件：translated 计 0，避免宿主误报“部分成功”。
    return done_action({
      op = "done", ok = false, code = ENGINE.fatalCode or "translate_failed",
      error = ENGINE.fatalError,
      translated = 0, skipped = total_unit_count(),
      failedRequests = ENGINE.stats.failed,
    })
  end
  return nil
end

-- Lua 负责分块/重试/通检；这里只按 results 下标对齐 active。
resolve_batch = function(results)
  local active = ENGINE.active or {}
  if type(results) ~= "table" then results = {} end
  for i, item in ipairs(active) do
    if ENGINE.fatalError ~= nil or ENGINE.cancelled then break end
    local resp = results[i]
    if resp == nil then
      resp = { ok = false, error = string.format("宿主未返回第 %d 个调用的结果", i) }
    end
    if item.kind == "chunk" then
      process_chunk(item, resp)
    elseif item.kind == "single" then
      ENGINE.retryPending[item.jobIndex] = nil
      process_single(item, resp)
    elseif item.kind == "review" then
      process_review(item, resp)
    end
  end
  ENGINE.active = nil
  local terminal = terminal_action()
  if terminal ~= nil then return terminal end
  -- 单条补漏排到队头（接近完成态的先做），保持原先的入队顺序。
  for k = #ENGINE.retryQueue, 1, -1 do
    table.insert(ENGINE.queue, 1, table.remove(ENGINE.retryQueue, k))
  end
  report_progress()
  emit_stat()
  return advance()
end

advance = function()
  local terminal = terminal_action()
  if terminal ~= nil then return terminal end
  if #ENGINE.queue > 0 then
    local action = run_queue()
    if action == nil then
      return terminal_action() or done_action({
        op = "done", ok = false, code = "internal",
        error = "内部错误：无法构造请求", translated = 0, skipped = total_unit_count(),
      })
    end
    return action
  end
  if ENGINE.phase == "translate" then
    if enter_review() then
      ENGINE.phase = "review"
      local rv = run_queue()
      if rv ~= nil then return rv end
    end
    return finish_apply()
  end
  if ENGINE.phase == "review" then
    local still = 0
    for _, job in ipairs(ENGINE.jobs or {}) do
      if job.result ~= nil and not job.skipped and has_kana(job.result) then
        still = still + 1
      end
    end
    if still > 0 then
      host_log("warn", string.format("通检后仍残留日文 %d 条，保留译文", still))
    end
    return finish_apply()
  end
  return done_action({
    op = "done", ok = false, code = "internal",
    error = "内部状态错误：phase=" .. tostring(ENGINE.phase),
    translated = 0, skipped = total_unit_count(),
  })
end

local function validate_preset(preset)
  if type(preset) ~= "table" then
    return "模型预设缺失（preset）"
  end
  local kind = str_trim(safe_tostring(preset.apiKind))
  if kind == "" then kind = "openai_chat" end
  if not KNOWN_KINDS[kind] then
    return "未知 API 协议：" .. kind ..
      "（支持 openai_chat / openai_responses / anthropic_messages / gemini）"
  end
  if str_trim(safe_tostring(preset.baseUrl)) == "" then
    return "模型预设缺少 baseUrl"
  end
  if str_trim(safe_tostring(preset.model)) == "" then
    return "模型预设缺少 model"
  end
  return nil
end

start_translate = function()
  local cfg = ENGINE.cfg or {}
  local preset = ENGINE.preset
  if str_trim(safe_tostring(cfg.target)) == "" then
    ENGINE.fatalError = "未提供目标输出路径（cfg.target）"
    ENGINE.fatalCode = "invalid_config"
    return terminal_action()
  end

  local params = cfg.params
  if type(params) ~= "table" then params = {} end

  -- 档位是唯一权威；旧并发/分块/日文重试参数不参与计算。
  local speedName = str_trim(safe_tostring(cfg.speed))
  if speedName == "" then speedName = "normal" end
  speedName = speedName:lower()
  local profile = SPEED[speedName]
  if profile == nil then
    host_log("warn", "未知档位 " .. speedName .. "，回退到 normal")
    speedName = "normal"
    profile = SPEED.normal
  end
  ENGINE.speed = speedName
  ENGINE.concurrency = profile.concurrency
  ENGINE.chunkSize = profile.chunkSize
  ENGINE.retryLimit = profile.retryLimit
  ENGINE.singleTokens = profile.singleTokens
  ENGINE.reviewTokens = REVIEW_TOKENS
  ENGINE.reviewEnabled = profile.review
  ENGINE.chunkTokens = clamp_int(profile.chunkSize * 160 + 4096, 4096, 16384, 4096)

  local ignored = {}
  if params.concurrency ~= nil then ignored[#ignored + 1] = "concurrency" end
  if params.chunkSize ~= nil then ignored[#ignored + 1] = "chunkSize" end
  if params.japaneseRetryLimit ~= nil then ignored[#ignored + 1] = "japaneseRetryLimit" end
  if #ignored > 0 then
    host_log("info", "已忽略旧参数（" .. table.concat(ignored, "、") .. "）；档位 " ..
      speedName .. " 固定使用并发 " .. tostring(ENGINE.concurrency) ..
      "、每块 " .. tostring(ENGINE.chunkSize) .. " 条、日文重试 " ..
      tostring(ENGINE.retryLimit))
  end

  local targetLang = str_trim(safe_tostring(params.targetLanguage))
  ENGINE.targetLang = (targetLang ~= "") and targetLang or "简体中文"
  local temperature = tonumber(params.temperature)
  if temperature == nil then temperature = 0.7 end
  if temperature < 0 then temperature = 0 end
  if temperature > 2 then temperature = 2 end
  ENGINE.temperature = temperature
  ENGINE.dataPoints = clamp_int(params.contextLines, 0, 10, 4)
  ENGINE.glossary = parse_glossary(safe_tostring(params.glossary))
  ENGINE.system = system_prompt(ENGINE.targetLang)

  ENGINE.jobs = build_jobs(cfg.units)
  ENGINE.total = #ENGINE.jobs
  ENGINE.doneUnits = 0
  ENGINE.phase = "translate"

  -- 无可翻译条目：不需要模型预设，也不发任何请求；按目标编码重新输出即可。
  if ENGINE.total == 0 then
    ENGINE.noTranslatable = true
    host_log("info", "无可翻译条目：按目标编码重新输出，不请求模型")
    return finish_apply()
  end

  -- 只有确实要翻译时才要求预设有效（API Key 允许为空，兼容本地免鉴权端点）。
  if type(preset) ~= "table" then preset = {} end
  local verr = validate_preset(preset)
  if verr ~= nil then
    ENGINE.fatalError = verr
    ENGINE.fatalCode = "invalid_config"
    return terminal_action()
  end

  -- 预设归一化（范围裁剪在 Lua 侧做，宿主只传原始值）。
  local kind = str_trim(safe_tostring(preset.apiKind))
  if kind == "" then kind = "openai_chat" end
  preset.apiKind = kind
  preset.baseUrl = str_trim(safe_tostring(preset.baseUrl))
  preset.model = str_trim(safe_tostring(preset.model))
  preset.apiKey = tostring(preset.apiKey or "")
  local timeout = tonumber(preset.timeoutSeconds)
  if timeout == nil or timeout <= 0 then timeout = 120 end
  if timeout > 600 then timeout = 600 end
  preset.timeoutSeconds = timeout
  local maxRetries = tonumber(preset.maxRetries)
  if maxRetries == nil then maxRetries = 3 end
  local clampedRetries = clamp_int(maxRetries, 0, 10, 3)
  if clampedRetries ~= maxRetries then
    host_log("warn", string.format("预设 maxRetries=%s 超出范围，已裁剪为 %d",
      tostring(maxRetries), clampedRetries))
  end
  preset.maxRetries = clampedRetries
  if preset.apiKey == "" then
    host_log("warn", "API Key 为空：除本地免鉴权端点外，请求很可能因认证失败被拒绝")
  end

  host_log("info", string.format(
    "可翻译条目 %d 条，%d 条/块，并发 %d，日文重试 %d（档位 %s）",
    ENGINE.total, ENGINE.chunkSize, ENGINE.concurrency, ENGINE.retryLimit, speedName))
  local chunks = make_chunks(ENGINE.jobs, ENGINE.chunkSize)
  for _, chunk in ipairs(chunks) do
    ENGINE.queue[#ENGINE.queue + 1] = { kind = "chunk", chunk = chunk, depth = 0 }
  end
  local action = run_queue()
  if action == nil then
    return terminal_action() or done_action({
      op = "done", ok = false, code = "internal",
      error = "内部错误：无法构造首批请求", translated = 0, skipped = total_unit_count(),
    })
  end
  return action
end

enter_review = function()
  if not ENGINE.reviewEnabled then return false end
  local residual = {}
  for i, job in ipairs(ENGINE.jobs or {}) do
    if job.result ~= nil and not job.skipped and has_kana(job.result) then
      residual[#residual + 1] = i
    end
  end
  if #residual == 0 then return false end
  host_log("info", string.format("残留日文 %d 条，进入最终通检", #residual))
  for _, i in ipairs(residual) do
    ENGINE.queue[#ENGINE.queue + 1] = { kind = "review", jobIndex = i }
  end
  return true
end

finish_apply = function()
  local terminal = terminal_action()
  if terminal ~= nil then return terminal end
  ENGINE.phase = "apply"
  local items = {}
  local translated = 0
  for _, job in ipairs(ENGINE.jobs or {}) do
    if job.result ~= nil and not job.skipped then
      local text = str_trim(job.result)
      if text ~= "" then
        items[#items + 1] = { id = job.id, text = text }
        translated = translated + 1
      end
    end
  end
  local allCount = total_unit_count()
  local rawCount = allCount - ENGINE.total
  if rawCount < 0 then rawCount = 0 end
  ENGINE.rawCount = rawCount
  ENGINE.counts = {
    translated = translated,
    skipped = rawCount + (ENGINE.total - translated),
  }

  -- 无可翻译条目仍然走 apply(空)/write，以便按目标编码重新输出；
  -- 这是成功终态（ok=true + noTranslatable=true），与真正的失败区分开。
  if ENGINE.total == 0 then
    return {
      op = "batch",
      calls = { { op = "applyDoc", items = items } },
    }
  end

  -- 有可翻译条目但一条都没产出：明确失败，不覆盖目标文件。
  if translated == 0 then
    local detail = ENGINE.lastError
    local msg = "翻译失败：全部 " .. tostring(ENGINE.total) .. " 条可翻译条目均未产出译文"
    if detail ~= nil and detail ~= "" then
      msg = msg .. "（最近一次错误：" .. snippet(scrub_sensitive(detail), 180) .. "）"
    end
    return done_action({
      op = "done", ok = false, code = "all_failed",
      error = msg,
      translated = 0,
      skipped = ENGINE.counts.skipped,
      failedRequests = ENGINE.stats.failed,
    })
  end

  if ENGINE.counts.skipped > rawCount then
    host_log("warn", string.format("有 %d 条未产出译文，写回时保留原文",
      ENGINE.counts.skipped - rawCount))
  end
  return {
    op = "batch",
    calls = { { op = "applyDoc", items = items } },
  }
end

-- ───────────────────────── 对外接口 ─────────────────────────

function M.init(cfg)
  if ENGINE ~= nil and ENGINE.phase ~= "done" then
    host_log("warn", "重复调用 init，重置引擎状态")
  end
  if type(cfg) ~= "table" then
    ENGINE = {
      cfg = {},
      preset = {},
      stats = { promptTokens = 0, completionTokens = 0, requests = 0, failed = 0 },
      startedAt = host_now_ms(),
      total = 0,
      doneUnits = 0,
      phase = "done",
      finalAction = nil,
    }
    return done_action({
      op = "done", ok = false, code = "invalid_config",
      error = "init(cfg) 需要表参数",
      translated = 0, skipped = 0,
    })
  end

  ENGINE = {
    cfg = cfg,
    preset = {},
    speed = str_trim(safe_tostring(cfg.speed)),
    phase = "translate",
    queue = {},
    retryQueue = {},
    retryPending = {},
    active = nil,
    stats = { promptTokens = 0, completionTokens = 0, requests = 0, failed = 0 },
    startedAt = host_now_ms(),
    total = 0,
    doneUnits = 0,
    fatalError = nil,
    fatalCode = nil,
    lastError = nil,
    lastErrorKind = nil,
    cancelled = false,
    noTranslatable = false,
    partial = false,
    rawCount = 0,
    counts = nil,
    finalAction = nil,
  }
  ENGINE.preset = (type(cfg.preset) == "table") and cfg.preset or {}
  if type(cfg.units) ~= "table" then
    host_log("warn", "cfg.units 不是数组，按空列表处理")
  end
  return start_translate()
end

function M.step(results)
  if ENGINE == nil then
    return {
      op = "done", ok = false, code = "not_initialized",
      error = "引擎未初始化（请先调用 init(cfg)）",
      translated = 0, skipped = 0,
    }
  end
  if ENGINE.phase == "done" then
    return ENGINE.finalAction or {
      op = "done", ok = true, translated = 0, skipped = 0,
    }
  end
  if ENGINE.phase == "apply" then
    local res = (type(results) == "table" and results[1]) or {}
    if type(res) ~= "table" then res = {} end
    if is_cancel_result(res) then
      ENGINE.cancelled = true
      return terminal_action()
    end
    if res.ok ~= true then
      local counts = ENGINE.counts or { translated = 0, skipped = 0 }
      return done_action({
        op = "done", ok = false, code = "apply_failed",
        error = "应用译文失败：" .. scrub_sensitive(safe_tostring(res.error or "宿主未返回详情")),
        translated = 0,
        skipped = counts.skipped,
      })
    end
    ENGINE.phase = "write"
    local targetEncoding = str_trim(safe_tostring(ENGINE.cfg.targetEncoding))
    if targetEncoding == "" then targetEncoding = "auto" end
    return {
      op = "batch",
      calls = { {
        op = "writeDoc",
        target = ENGINE.cfg.target,
        targetEncoding = targetEncoding,
      } },
    }
  end
  if ENGINE.phase == "write" then
    local res = (type(results) == "table" and results[1]) or {}
    if type(res) ~= "table" then res = {} end
    local counts = ENGINE.counts or { translated = 0, skipped = 0 }
    if is_cancel_result(res) then
      ENGINE.cancelled = true
      return terminal_action()
    end
    if res.ok ~= true then
      return done_action({
        op = "done", ok = false, code = "write_failed",
        error = "写回文件失败：" .. scrub_sensitive(safe_tostring(res.error or "宿主未返回详情")),
        translated = 0,
        skipped = counts.skipped,
      })
    end
    local action = {
      op = "done",
      ok = true,
      code = ENGINE.noTranslatable and "no_translatable" or "ok",
      translated = counts.translated,
      skipped = counts.skipped,
      outputPath = res.outputPath,
      bytes = res.bytes,
    }
    if ENGINE.noTranslatable then
      action.noTranslatable = true
      -- 成功但不含译文：保留旧版 "no translated units" 文案做兼容提示，
      -- 宿主看到 ok=true 时不会把它当失败处理。
      action.error = "no translated units（无可翻译条目，已按目标编码重新输出）"
    end
    if ENGINE.rawCount ~= nil and counts.skipped > ENGINE.rawCount then
      action.partial = true
    end
    if res.encoding ~= nil then action.encoding = res.encoding end
    return done_action(action)
  end
  if ENGINE.phase == "translate" or ENGINE.phase == "review" then
    return resolve_batch(results)
  end
  return done_action({
    op = "done", ok = false, code = "internal",
    error = "内部状态错误：phase=" .. tostring(ENGINE.phase),
    translated = 0, skipped = total_unit_count(),
  })
end

M.version = "kizuna-translation-engine/2"

return M
