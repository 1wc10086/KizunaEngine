package textops

import (
	"strings"

	"kizuna/enginego/brand/shiinario/gaiji"
	"kizuna/enginego/brand/shiinario/game"
	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/core/textcodec"
)

const translationPrefix = "translation\\"

type translatedStrings struct {
	loaded  bool
	gaijiEpoch uint64
	entries map[string]translatedString
}

type translatedString struct {
	contents string
	address  uint32
}

func (t *translatedStrings) load(m *runtime.Machine) {
	t.loaded = true
	t.gaijiEpoch = m.Gaiji().Epoch()
	t.entries = make(map[string]translatedString)
	if data, ok := m.Host().ReadLooseFile(translationPrefix + "strings.txt"); ok {
		text := textcodec.DecodeLooseUtf8(data)
		text = strings.TrimPrefix(text, "\ufeff")
		for line := range strings.SplitSeq(text, "\n") {
			if line == "" || line[0] == '#' {
				continue
			}
			if original, value, ok := strings.Cut(strings.TrimRight(line, "\r"), "\t"); ok && original != "" {
				t.add(m, original, value, true)
			}
		}
	}
	tables := game.ReadTranslation(func(file string) ([]byte, bool) {
		// Scenario text can be large. Only names/strings affect this lookup.
		if file == "text.tsv" {
			return nil, false
		}
		return m.Host().ReadLooseFile(translationPrefix + file)
	})
	for _, pair := range tables.TranslatedStrings() {
		t.add(m, pair.Original, pair.Translation, true)
	}
	for _, pair := range tables.TranslatedNames() {
		// Some games store "visible name/internal voice name" together but
		// pass only the visible part to the drawing opcode.
		if shown, _, ok := strings.Cut(pair.Original, "/"); ok && shown != "" {
			value := pair.Translation
			if visible, _, ok := strings.Cut(value, "/"); ok && visible != "" {
				value = visible
			}
			t.add(m, shown, value, false)
		}
	}
}

func (t *translatedStrings) add(m *runtime.Machine, original, value string, overwrite bool) {
	keyBytes, err := gaiji.EncodeCP932(original)
	if err != nil {
		return
	}
	key := string(keyBytes)
	if _, exists := t.entries[key]; exists && !overwrite {
		return
	}
	t.entries[key] = translatedString{contents: m.Gaiji().Text(value)}
}

// address mirrors ScnVm::Translated. VM addresses let the normal record
// scheduler retain the translated text across waits and redraws. The
// encoded bytes are stable across reads of the same string.
func (t *translatedStrings) address(m *runtime.Machine, original uint32) uint32 {
	if !t.loaded || t.gaijiEpoch != m.Gaiji().Epoch() {
		t.load(m)
	}
	if original == 0 || len(t.entries) == 0 {
		return original
	}
	key, err := m.ReadString(original)
	if err != nil || len(key) == 0 || len(key) > 4096 {
		return original
	}
	entry, ok := t.entries[key]
	if !ok && len(key) > 4 && strings.HasPrefix(key, "\x81\x79") && strings.HasSuffix(key, "\x81\x7a") {
		if name, found := t.entries[key[2:len(key)-2]]; found {
			end := len(name.contents) - 2
			entry = translatedString{contents: "\x81\x79" + name.contents[:end] + "\x81\x7a" + name.contents[end:]}
			ok = true
		}
	}
	if !ok {
		return original
	}
	if entry.address != 0 {
		// A restored snapshot can roll back allocations made since it was saved.
		if existing, err := m.ReadString(entry.address); err == nil && existing == entry.contents {
			return entry.address
		}
	}
	data := append([]byte(entry.contents), 0)
	address, err := m.AllocateCopy(data)
	if err != nil {
		return original
	}
	entry.address = address
	t.entries[key] = entry
	return address
}
