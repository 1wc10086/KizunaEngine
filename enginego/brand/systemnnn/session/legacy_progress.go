package session

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"io"
	"os"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/script"
)

type legacyProgress struct {
	read  []script.Word
	vars  *nnnruntime.SystemVariables
	score *nnnruntime.ScriptProgress
}

func legacyFile(dir, name string, limit int64) []byte {
	path := resource.FindFile(dir, name, nil)
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil
	}
	return data
}

func decodeProgress(data []byte) (legacyProgress, bool) {
	state := legacyProgress{}
	if len(data) < 8 || string(data[:3]) != "NNR" || data[3] < '2' || data[3] > '4' {
		return state, false
	}
	in := bytes.NewReader(data[4:])
	var read uint32
	if binary.Read(in, binary.BigEndian, &read) != nil || read > nnnruntime.MaxReadMessages ||
		uint64(read)*4 > uint64(in.Len()) {
		return state, false
	}
	state.read = make([]script.Word, read)
	if binary.Read(in, binary.BigEndian, state.read) != nil {
		return state, false
	}
	if data[3] >= '3' {
		state.vars = new(nnnruntime.SystemVariables)
		if binary.Read(in, binary.BigEndian, state.vars) != nil {
			return state, false
		}
	}
	if data[3] >= '4' {
		state.score = new(nnnruntime.ScriptProgress)
		if binary.Read(in, binary.BigEndian, state.score) != nil {
			return state, false
		}
	}
	var legacyCount uint32
	if binary.Read(in, binary.BigEndian, &legacyCount) != nil || legacyCount > nnnruntime.MaxReadMessages {
		return state, false
	}
	// NNR2+ stores script identities before optional modified-UTF migration
	// strings. Skip those strings without interpreting them as script paths.
	for i := uint32(0); i < legacyCount; i++ {
		var size uint16
		if binary.Read(in, binary.BigEndian, &size) != nil || int(size) > in.Len() {
			return state, false
		}
		_, _ = in.Seek(int64(size), io.SeekCurrent)
	}
	return state, in.Len() == 0
}

type legacyExtension struct {
	text     nnnruntime.TextState
	optional nnnruntime.OptionalProgress
	chart    nnnruntime.ChartProgress
}

func decodeExtension(data []byte, fingerprint [sha256.Size]byte) (*legacyExtension, bool) {
	if len(data) < 5 || string(data[:3]) != "NNE" || data[3] < '1' || data[3] > '3' || data[4] < 1 || data[4] > 2 {
		return nil, false
	}
	in := bytes.NewReader(data[5:])
	var selected *legacyExtension
	for i := byte(0); i < data[4]; i++ {
		var key [sha256.Size]byte
		if _, err := io.ReadFull(in, key[:]); err != nil {
			return nil, false
		}
		entry := new(legacyExtension)
		fields := []*string{&entry.text.Surname, &entry.text.GivenName}
		for index := range entry.text.SystemReplacements {
			fields = append(fields, &entry.text.SystemReplacements[index])
		}
		for index, field := range fields {
			limit := nnnruntime.RuntimeReplacementBytes
			if index < 2 {
				limit = nnnruntime.RuntimeNameBytes
			}
			length, err := in.ReadByte()
			if err != nil || int(length) > limit {
				return nil, false
			}
			text := make([]byte, int(length))
			if _, err := io.ReadFull(in, text); err != nil || bytes.IndexByte(text, 0) >= 0 {
				return nil, false
			}
			*field = string(text)
		}
		if !readOptionalWords(in, &entry.optional, data[3] == '3') {
			return nil, false
		}
		if data[3] != '1' {
			var length uint32
			maximum := 8 + 2*nnnruntime.MaxProgressSlots
			if binary.Read(in, binary.BigEndian, &length) != nil || length > uint32(maximum) || uint64(length) > uint64(in.Len()) {
				return nil, false
			}
			if length != 0 {
				chart := make([]byte, length)
				_, _ = io.ReadFull(in, chart)
				if len(chart) < 8 {
					return nil, false
				}
				seen := binary.LittleEndian.Uint32(chart)
				traversed := binary.LittleEndian.Uint32(chart[4:])
				if traversed == 0 || uint64(seen)+uint64(traversed)+8 != uint64(length) {
					return nil, false
				}
				entry.chart = nnnruntime.ChartProgress{Seen: chart[8:8+seen], Traversed: chart[8+seen:]}
			}
		}
		if key == fingerprint {
			if selected != nil {
				return nil, false
			}
			selected = entry
		}
	}
	return selected, in.Len() == 0
}

func readOptionalWords(in *bytes.Reader, optional *nnnruntime.OptionalProgress, roles bool) bool {
	var count uint16
	roleStart := nnnruntime.TermCount + nnnruntime.VoiceWordCount
	limit := roleStart
	if roles {
		limit += nnnruntime.VoiceRoleWordCount
	}
	if binary.Read(in, binary.BigEndian, &count) != nil || int(count) > limit {
		return false
	}
	previous := -1
	for i := 0; i < int(count); i++ {
		var slot uint16
		var value script.Word
		if binary.Read(in, binary.BigEndian, &slot) != nil ||
			binary.Read(in, binary.BigEndian, &value) != nil || value == 0 ||
			int(slot) <= previous || int(slot) >= limit {
			return false
		}
		index := int(slot)
		switch {
		case index < nnnruntime.TermCount:
			optional.Terms[index] = value
		case index < roleStart:
			optional.VoiceWords[index-nnnruntime.TermCount] = value
		default:
			optional.VoiceRoleWords[index-roleStart] = value
		}
		previous = index
	}
	return true
}

// Import the reference player's per-game progress without rewriting its files.
// A matching extension can add text and chart state, but a stale extension
// never replaces fields from a different committed base.
func (s *Session) restoreEmberfallProgress() {
	dir := s.pcSlotDirectory()
	if dir == "" {
		return
	}
	context := s.engine.Runtime()
	for _, name := range []string{"emberfall.read", "emberfall.read.bak"} {
		data := legacyFile(dir, name, 32<<20)
		progress, ok := decodeProgress(data)
		if !ok {
			continue
		}
		context.RestoreRead(progress.read)
		if progress.vars != nil {
			context.SetSystemVariables(*progress.vars)
		}
		if progress.score != nil {
			context.SetScriptProgress(*progress.score)
		}
		fingerprint := sha256.Sum256(data)
		for _, ext := range []string{"emberfall.read.ext", "emberfall.read.ext.bak"} {
			entry, ok := decodeExtension(legacyFile(dir, ext, 2<<20), fingerprint)
			if ok && entry != nil {
				s.engine.RestorePlayerText(entry.text)
				context.RestoreOptionalProgress(&entry.optional)
				if len(entry.chart.Traversed) != 0 {
					s.engine.RestoreChartProgress(entry.chart)
				}
				break
			}
		}
		break
	}
	const galleryLimit = 180224
	for _, name := range []string{"emberfall.gallery", "emberfall.gallery.bak"} {
		data := legacyFile(dir, name, 8+galleryLimit*4)
		if len(data) < 8 || string(data[:4]) != "NNG1" {
			continue
		}
		count := binary.BigEndian.Uint32(data[4:])
		if count > galleryLimit || uint64(count)*4 != uint64(len(data)-8) {
			continue
		}
		keys := make([]script.Word, count)
		for i := range keys {
			keys[i] = binary.BigEndian.Uint32(data[8+i*4:])
		}
		if context.ReplaceGallery(keys) {
			break
		}
	}
}
