package rt

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"kizuna/enginego/brand/yuris/format"
	"kizuna/enginego/brand/yuris/vfs"
)

// ProbeScriptCodec is used only after the mounted patch routes are exhausted.
// Decide the execution codec before Boot evaluates YSV initializers, without
// changing the name codec that was used to mount the game data.
func ProbeScriptCodec(root string, src vfs.DataSource, table *format.CommandTable, key [4]byte) (format.Codec, string, bool) {
	var candidates []format.Codec
	if table.Version == 555 {
		candidates = staticScriptCodecs(root)
		if len(candidates) == 1 {
			return candidates[0], "v555 executable lead table", true
		}
	}
	return probeScriptLiterals(src, table, key, candidates)
}

// staticScriptCodecs reads only file bytes. An ambiguous executable is not
// evidence, and launcher/setup executables must not vote for the game codec.
func staticScriptCodecs(root string) []format.Codec {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	const maxExeBytes = 16 << 20
	budget := int64(32 << 20)
	var codecs []format.Codec
	for _, e := range entries {
		name := e.Name()
		ext := filepath.Ext(name)
		if e.IsDir() || e.Type()&os.ModeSymlink != 0 || !strings.EqualFold(ext, ".exe") ||
			isCodecProbeHelper(strings.ToLower(strings.TrimSuffix(name, ext))) {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > min(budget, maxExeBytes) {
			continue
		}
		budget -= info.Size()
		data, d := readPatchDisk(filepath.Join(root, name), info.Size(), false)
		if d.Code != "" {
			continue
		}
		codec, ok := executableScriptCodec(data)
		if !ok {
			continue
		}
		if !containsCodec(codecs, codec) {
			codecs = append(codecs, codec)
		}
	}
	return codecs
}

func isCodecProbeHelper(stem string) bool {
	switch stem {
	case "inst", "install", "setup", "uninst", "uninstall", "settings", "setting", "ysicon",
		"yu-cli", "yu-serve", "yu-engine", "游戏设置", "エンジン設定", "セーブファイル設定":
		return true
	}
	return false
}

func containsCodec(codecs []format.Codec, codec format.Codec) bool {
	for _, c := range codecs {
		if c == codec {
			return true
		}
	}
	return false
}

func executableScriptCodec(data []byte) (format.Codec, bool) {
	if len(data) < 256 || !bytes.HasPrefix(data, []byte("MZ")) {
		return 0, false
	}
	var codec format.Codec
	found := false
	for _, candidate := range [...]format.Codec{format.CodecCp932, format.CodecGbk, format.CodecBig5} {
		table := executableLeadTable(candidate)
		// Search using the high-byte run, then verify all 256 bytes. The
		// Big5 executable table differs from the display decoder's byte range.
		const signatureOffset = 0xa0
		for at := signatureOffset; at < len(data); {
			n := bytes.Index(data[at:], table[signatureOffset:])
			if n < 0 {
				break
			}
			at += n
			start := at - signatureOffset
			if bytes.Equal(data[start:start+len(table)], table[:]) {
				if found {
					return 0, false
				}
				codec, found = candidate, true
				break
			}
			at++
		}
	}
	return codec, found
}

func executableLeadTable(codec format.Codec) [256]byte {
	var table [256]byte
	for i := range table {
		lead := codec.IsLead(byte(i))
		if codec == format.CodecBig5 {
			lead = i >= 0x81 && i <= 0xfe && i != 0xa0
		}
		if lead {
			table[i] = 1
		}
	}
	return table
}

func probeScriptLiterals(src vfs.DataSource, table *format.CommandTable, key [4]byte, candidates []format.Codec) (format.Codec, string, bool) {
	const (
		maxScriptBytes = 8 << 20
		maxTotalBytes  = 32 << 20
		maxScripts     = 512
		maxLiterals    = 8192
		perScript      = 64
	)
	dir, _ := vfs.NewLookupKey([]byte("ysbin"), format.CodecCp932)
	entries, d := src.List(dir)
	if d.Code != "" {
		return 0, "", false
	}
	names := make([]vfs.Entry, 0, min(len(entries), maxScripts))
	for _, entry := range entries {
		if entry.Kind == vfs.EntryFile && entry.Size > 0 && entry.Size <= maxScriptBytes && isProbeScript(entry.Name) {
			names = append(names, entry)
		}
	}
	sort.Slice(names, func(i, j int) bool {
		if names[i].Size != names[j].Size {
			return names[i].Size < names[j].Size
		}
		return names[i].Name < names[j].Name
	})
	utf8OK := true
	var literals, nonASCII int
	scores := make([]int, len(candidates))
	budget := int64(maxTotalBytes)
	for _, entry := range names[:min(len(names), maxScripts)] {
		if entry.Size > budget {
			break
		}
		budget -= entry.Size
		label := "ysbin/" + entry.Name
		path, d := vfs.NewLookupKey([]byte(label), format.CodecCp932)
		if d.Code != "" {
			continue
		}
		data, d := src.OpenPrefix(path, int(entry.Size)+1)
		if d.Code != "" || int64(len(data)) != entry.Size {
			continue
		}
		seg, d := format.DecryptSegmentsWithTable(data, &key, table, label)
		if d.Code != "" {
			continue
		}
		visitScriptLiterals(seg, min(perScript, maxLiterals-literals), func(payload []byte) bool {
			literals++
			content := payload[1 : len(payload)-1]
			for _, b := range content {
				if b >= utf8.RuneSelf {
					nonASCII++
				}
			}
			utf8OK = utf8OK && utf8.Valid(content)
			for i, candidate := range candidates {
				end, _ := scanStringLiteral(payload, candidate, nil)
				if end != len(payload) {
					scores[i] += 8
				} else if !literalByteShape(content, candidate) {
					scores[i] += 4
				}
			}
			return utf8OK || len(candidates) > 1
		})
		if !utf8OK && len(candidates) == 0 || literals == maxLiterals {
			break
		}
	}
	if literals < 8 || nonASCII < 64 {
		return 0, "", false
	}
	best := -1
	for i := range candidates {
		if best == -1 || scores[i] < scores[best] {
			best = i
		}
	}
	if best >= 0 {
		clearWinner := true
		for i, score := range scores {
			if i != best && score-scores[best] < 8 {
				clearWinner = false
			}
		}
		if clearWinner {
			return candidates[best], "script literals resolve conflicting v555 lead tables", true
		}
	}
	if utf8OK {
		return format.CodecUTF8, "valid UTF-8 script literals", true
	}
	return 0, "", false
}

func isProbeScript(name string) bool {
	if len(name) != len("yst00000.ybn") || !strings.HasPrefix(name, "yst") || !strings.HasSuffix(name, ".ybn") {
		return false
	}
	for i := 3; i < 8; i++ {
		if name[i] < '0' || name[i] > '9' {
			return false
		}
	}
	return true
}

func visitScriptLiterals(seg format.Segments, remaining int, visit func([]byte) bool) {
	for w := 0; w+12 <= len(seg.ArgsIndex) && remaining > 0; w += 12 {
		// Type zero is also used for jump targets and WORD payloads. A
		// raw-text window or jump PC must never vote for an execution codec.
		if format.U16At(seg.ArgsIndex, w+2) == 0 {
			continue
		}
		length := uint64(format.U32At(seg.ArgsIndex, w+4))
		offset := uint64(format.U32At(seg.ArgsIndex, w+8))
		if offset+length > uint64(len(seg.ArgsData)) {
			continue
		}
		window := seg.ArgsData[offset : offset+length]
		for i := 0; len(window)-i >= 3; {
			op := window[i]
			length := int(format.U16At(window, i+1))
			i += 3
			if length > len(window)-i {
				break // A stale/truncated record is not encoding evidence.
			}
			payload := window[i : i+length]
			i += length
			if op == 0x4d && len(payload) >= 2 && payload[0] == payload[len(payload)-1] &&
				(payload[0] == '"' || payload[0] == '\'' || payload[0] == '`') {
				remaining--
				if !visit(payload) || remaining == 0 {
					return
				}
			}
		}
	}
}

func literalByteShape(content []byte, codec format.Codec) bool {
	for i := 0; i < len(content); i++ {
		if codec.IsLead(content[i]) {
			if i+1 == len(content) || !codec.IsTrail(content[i+1]) {
				return false
			}
			i++
		} else if content[i] >= 0x80 && !(codec == format.CodecCp932 && content[i] >= 0xa1 && content[i] <= 0xdf) &&
			!(codec == format.CodecGbk && content[i] == 0x80) {
			return false
		}
	}
	return true
}
