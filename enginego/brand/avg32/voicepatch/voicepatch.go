// Package voicepatch 在运行时应用 vair for win 风格的语音补丁（对应 Rust crates/avg32/src/voicepatch.rs）。
//
// 补丁自带 voicepat.txt，每行一条带语音的消息：
// `GG\IIII <tab> SEENnnn.TXT <tab> offset`，GG 是十进制 AFS 封包号，IIII 是
// 十六进制条目号，offset 是 0xFF 文本操作码之后那个位置字的文件偏移。
// 原工具会改写 SEEN.TXT；这里只在剧本运行时查表，绝不改游戏文件。
package voicepatch

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"kizuna/enginego/brand/avg32/nls"
)

// Line 是 voicepat.txt 的一条记录。
type Line struct {
	Voice  int32  // (AFS 封包号 << 16) | 条目号
	Seen   int32  // 场景号
	Offset uint32 // 文本操作码之后位置字的文件偏移
}

// voiceKey 是查表键：同一场景里的同一偏移只对应一条语音。
type voiceKey struct {
	seen   int32
	offset uint32
}

// Patch 是 (场景, 偏移) 到语音编号的查表。
type Patch struct {
	voices map[voiceKey]int32
}

// Parse 解析 voicepat.txt 的文本，跳过格式不对的行。
func Parse(text string) []Line {
	var lines []Line
	scanner := bufio.NewScanner(strings.NewReader(text))
	// 默认 64 KiB 行上限对极长的注释行不够，放宽一些。
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 3 {
			continue
		}
		offset, err := strconv.ParseUint(fields[2], 10, 32)
		if err != nil {
			continue
		}
		// 分隔符可能是反斜杠，也可能是解码后的日元符号。
		separator := strings.IndexAny(fields[0], "\\¥")
		if separator < 0 {
			continue
		}
		_, width := utf8.DecodeRuneInString(fields[0][separator:])
		group, err := strconv.ParseInt(fields[0][:separator], 10, 32)
		if err != nil {
			continue
		}
		entry, err := strconv.ParseInt(fields[0][separator+width:], 16, 32)
		if err != nil {
			continue
		}
		// 只做 ASCII 大写，与原版的 to_ascii_uppercase 一致。
		scene := asciiUpper(fields[1])
		if !strings.HasPrefix(scene, "SEEN") || !strings.HasSuffix(scene, ".TXT") {
			continue
		}
		seen, err := strconv.ParseInt(scene[len("SEEN"):len(scene)-len(".TXT")], 10, 32)
		if err != nil {
			continue
		}
		lines = append(lines, Line{
			Voice:  int32(group)<<16 | int32(entry),
			Seen:   int32(seen),
			Offset: uint32(offset),
		})
	}
	return lines
}

// Discover 在游戏目录附近找最匹配的 voicepat*.txt 并建立查表。
//
// 查找顺序与 Rust 版一致：root、root/DAT、root/dat、父目录/vair_for_win_mixer、
// 父目录。每个候选文件按采样条目打分（偏移确实落在文本操作码之后），
// 取分数最高且非 0 的那个。readSeen 由调用方提供，用来按场景号取 SEEN 文件。
func Discover(root string, readSeen func(seen int32) ([]byte, error)) *Patch {
	directories := []string{root, filepath.Join(root, "DAT"), filepath.Join(root, "dat")}
	if parent := filepath.Dir(root); parent != "" {
		directories = append(directories, filepath.Join(parent, "vair_for_win_mixer"), parent)
	}

	type cachedScene struct {
		bytes []byte
		ok    bool
	}
	scenes := map[int32]cachedScene{}
	readScene := func(seen int32) []byte {
		if cached, found := scenes[seen]; found {
			if !cached.ok {
				return nil
			}
			return cached.bytes
		}
		bytes, err := readSeen(seen)
		if err != nil {
			scenes[seen] = cachedScene{}
			return nil
		}
		scenes[seen] = cachedScene{bytes: bytes, ok: true}
		return bytes
	}

	var bestLines []Line
	bestScore := -1
	for _, directory := range directories {
		entries, err := os.ReadDir(directory)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := asciiLower(entry.Name())
			if !strings.HasPrefix(name, "voicepat") || !strings.HasSuffix(name, ".txt") {
				continue
			}
			bytes, err := os.ReadFile(filepath.Join(directory, entry.Name()))
			if err != nil {
				continue
			}
			lines := Parse(nls.DecodeFileText(bytes))
			score := score(lines, readScene)
			// 严格大于才替换：同分时保留先找到的文件，与 Rust 版一致。
			if score > bestScore {
				bestScore = score
				bestLines = lines
			}
		}
	}
	if bestScore <= 0 {
		return nil
	}
	voices := make(map[voiceKey]int32, len(bestLines))
	for _, line := range bestLines {
		voices[voiceKey{seen: line.Seen, offset: line.Offset}] = line.Voice
	}
	return &Patch{voices: voices}
}

// score 统计采样条目里有多少真的指向文本操作码（0xFE/0xFF）之后。
func score(lines []Line, readScene func(int32) []byte) int {
	step := len(lines) / 256
	if step < 1 {
		step = 1
	}
	total := 0
	for index := 0; index < len(lines); index += step {
		line := lines[index]
		// offset 0 没有"前一个字节"，直接跳过。
		if line.Offset == 0 {
			continue
		}
		scene := readScene(line.Seen)
		at := int(line.Offset - 1)
		if at < len(scene) && (scene[at] == 0xfe || scene[at] == 0xff) {
			total++
		}
	}
	return total
}

// VoiceAt 查询某场景某文件偏移处的语音编号。
func (p *Patch) VoiceAt(seen int32, fileOffset uint32) (int32, bool) {
	if p == nil {
		return 0, false
	}
	voice, ok := p.voices[voiceKey{seen: seen, offset: fileOffset}]
	return voice, ok
}

// Len 返回查表条目数。
func (p *Patch) Len() int {
	if p == nil {
		return 0
	}
	return len(p.voices)
}

// IsEmpty 报告查表是否为空。
func (p *Patch) IsEmpty() bool { return p.Len() == 0 }

// AFSDirectories 列出某游戏根目录下 AFS 语音封包可能出现的位置。
func AFSDirectories(root string) []string {
	directories := []string{root, filepath.Join(root, "DAT"), filepath.Join(root, "KOE")}
	if parent := filepath.Dir(root); parent != "" {
		directories = append(directories, filepath.Join(parent, "vair_for_win_mixer"), parent)
	}
	return directories
}

// asciiLower 只折叠 ASCII 字母，与 Rust 的 to_ascii_lowercase 一致；
// 非 ASCII 文件名保持原样，避免把不同编码的字节改坏。
func asciiLower(text string) string {
	bytes := []byte(text)
	for index, b := range bytes {
		if b >= 'A' && b <= 'Z' {
			bytes[index] = b + 'a' - 'A'
		}
	}
	return string(bytes)
}

// asciiUpper 只折叠 ASCII 字母。
func asciiUpper(text string) string {
	bytes := []byte(text)
	for index, b := range bytes {
		if b >= 'a' && b <= 'z' {
			bytes[index] = b - 'a' + 'A'
		}
	}
	return string(bytes)
}
