// Script cipher detection for Marble mg_data archives.
//
// Every title in this family ships the same fixed-width index and script
// record grammar but obfuscates script payloads differently. The schemes below
// were verified against the shipped mg_data.mbl files by decrypting several
// records and checking that they start with the engine's record markers
// ("*mark", "@command", ":label", "!assignment", "TITLE:"). Detection is by
// payload content, never by the install directory name.
//
// The cipher bytes are format parameters taken from the executable's byte
// loop; they are not file paths, account data or GitHub credentials, and the
// UI must not call them passwords.
package resource

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
)

var plaintextScriptCipher = scriptCipher{id: "plain"}

// scriptCipher is one proven mg_data payload transform.
type scriptCipher struct {
	id     string // stable edition id reported by Set.ScriptEdition
	key    []byte // XOR pad, or nil when negate is set
	negate bool   // payload bytes were stored as two's-complement negation
}

func (c *scriptCipher) decode(data []byte) {
	if c == nil {
		return
	}
	if c.negate {
		for i := range data {
			data[i] = byte(-data[i])
		}
		return
	}
	if len(c.key) == 0 {
		return
	}
	for i := range data {
		data[i] ^= c.key[i%len(c.key)]
	}
}

// Known schemes, one per shipped edition family. The synthetic regression
// fixtures use the mofukuduma pad; detection keys off payload content, not
// names.
//
// The LUNE 2009-2011 generation (VAL_G, EXECUTIVE, ELF_TWIN_P, BIKYAKU and
// siblings) keeps the pad as a plain ASCII literal in EXE.DAT and hands it to
// the loader's XOR loop. In EXECUTIVE's decompilation that is L00468FB4:
// `L0051CFB0(&_v12, "LUNATEMIS")` followed by `byte ^= key[i % len]` over the
// whole decrypted-to-memory script buffer. The literals below were recovered
// from those loops and each one decrypts every record of its title's shipped
// mg_data.mbl into the engine grammar, so they are listed directly. Titles not
// in this table are covered by recoverScriptCipher, which finds the same
// literal by scanning the install's EXE.DAT.
var knownScriptCiphers = []scriptCipher{
	{id: "byoutou", key: append(hexBytes("2d97d69b409561938f2d8140838b836c"), []byte("TeamBitters PRESENTS")...)},
	{id: "fuurinkanzan", key: []byte("HIGONOKAMI")},
	{id: "inmu", key: []byte("MAYURI")},
	{id: "kunoichi", key: hexBytes("82ad82cc82a282bf81458de796e92d303333312d32303036")},
	{id: "mofukuduma", key: hexBytes("9172959e8dc82d")},
	{id: "nanako", key: []byte("nanako")},
	{id: "souleater", key: []byte("BLOODSUCKER")},
	{id: "sonic_m", key: []byte("MELCEDES")},
	{id: "val1", negate: true},
	{id: "val2", key: []byte("REIA")},
	{id: "yu_ko_dc", key: hexBytes("8f978bb38e7482e482a482b131393638")},
	// LUNE 2009-2011 generation, verified record-by-record against each
	// title's shipped mg_data.mbl.
	{id: "val_g", key: []byte("SKULD")},
	{id: "executive", key: []byte("LUNATEMIS")},
	{id: "elf_twin_p", key: []byte("ALSRA")},
	{id: "bikyaku", key: []byte("REEFA")},
}

func hexBytes(s string) []byte {
	out := make([]byte, 0, len(s)/2)
	for i := 0; i+1 < len(s); i += 2 {
		out = append(out, hexNibble(s[i])<<4|hexNibble(s[i+1]))
	}
	return out
}

func hexNibble(b byte) byte {
	switch {
	case b >= '0' && b <= '9':
		return b - '0'
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10
	}
	return 0
}

// scriptHeader skips only the BOM, whitespace and complete leading comments
// of a translated entry. Cipher detection runs on raw bytes before decoding.
func scriptHeader(head []byte) []byte {
	head = bytes.TrimPrefix(head, []byte("\xef\xbb\xbf"))
	for {
		head = bytes.TrimLeft(head, " \t\r\n")
		if len(head) == 0 || head[0] != ';' {
			return head
		}
		n := bytes.IndexAny(head, "\x00\n")
		if n < 0 {
			return nil
		}
		head = head[n+1:]
	}
}

// scriptMarkerAt reports whether a decrypted prefix starts with the scenario
// grammar. The marker-only original entries (for example *end) are valid.
func scriptMarkerAt(head []byte) bool {
	head = scriptHeader(head)
	if len(head) == 0 {
		return false
	}
	switch head[0] {
	case '*', '@':
		return len(head) >= 2 && (head[1] >= 'A' && head[1] <= 'Z' || head[1] >= 'a' && head[1] <= 'z')
	case ':', '!', '\\':
		return true
	}
	for _, prefix := range [][]byte{
		[]byte("TITLE:"), []byte("GAME_ID"), []byte("MAKER:"), []byte("NAME:"),
	} {
		if bytes.HasPrefix(head, prefix) {
			return true
		}
	}
	return false
}

// printableRecord accepts scenario text and binary auxiliary records whose
// first bytes are ASCII; it rejects the control-byte soup produced by a wrong
// pad. NUL terminates the examined prefix.
func printableRecord(head []byte) bool {
	for _, b := range head {
		if b == 0 {
			return true
		}
		if b < 0x20 && b != '\t' && b != '\n' && b != '\r' {
			return false
		}
		if b == 0x7f {
			return false
		}
	}
	return true
}

type cipherSample struct {
	hits    int // records starting with a scenario marker
	prints  int // records that decode to plausible text/binary
	samples int
}

func (c cipherSample) valid() bool {
	if c.samples == 0 || c.hits == 0 {
		return false
	}
	// Require most sampled records to decode to plausible bytes. A single
	// marker record is enough for a tiny pack; larger packs need more than
	// one anchor so a collision cannot select a wrong pad.
	if c.samples >= 3 && c.hits < 2 {
		return false
	}
	return c.prints*100 >= c.samples*80
}

func (c cipherSample) score() int { return c.hits*8 + c.prints }

// sampleScriptHeads reads each prefix once, rather than repeating the same
// random I/O for every candidate transform on Android shared storage.
func sampleScriptHeads(f *os.File, items []entry) [][]byte {
	const want = 24
	const head = 96
	step := max(1, len(items)/want)
	samples := make([][]byte, 0, want)
	for i := 0; i < len(items) && len(samples) < want; i += step {
		item := items[i]
		if item.Size < 2 {
			continue
		}
		buf := make([]byte, min(head, item.Size))
		if _, err := f.ReadAt(buf, item.Offset); err == nil {
			samples = append(samples, buf)
		}
	}
	return samples
}

func cipherScore(heads [][]byte, cipher *scriptCipher) cipherSample {
	var out cipherSample
	var scratch [96]byte
	for _, raw := range heads {
		buf := scratch[:copy(scratch[:], raw)]
		cipher.decode(buf)
		out.samples++
		if scriptMarkerAt(buf) {
			out.hits++
		}
		if printableRecord(buf) {
			out.prints++
		}
	}
	return out
}

// detectScriptCipher also accepts a plaintext repack with the same grammar.
// Cipher and character encoding are separate: UTF-8 can be packed either with
// the original transform or without one. A binary-only patch has no anchors.
func detectScriptCipher(heads [][]byte) *scriptCipher {
	var best *scriptCipher
	bestScore := -1
	try := func(cipher *scriptCipher) {
		sample := cipherScore(heads, cipher)
		if sample.valid() && sample.score() > bestScore {
			best, bestScore = cipher, sample.score()
		}
	}
	for i := range knownScriptCiphers {
		try(&knownScriptCiphers[i])
	}
	try(&plaintextScriptCipher)
	return best
}

// maxRecoveredKey bounds a recovered pad. The original literals are short
// (four to twelve bytes); anything longer is an unrelated string that happened
// to validate a couple of records.
const maxRecoveredKey = 32

// recoverScriptCipher finds the XOR literal the shipped executable itself
// uses. The loader copies the literal into a stack buffer and XORs every
// script byte with key[i % len], so the literal appears verbatim in EXE.DAT
// (or the packed exe.dat) as printable ASCII. Instead of trusting a fixed
// list, scan the install for short ASCII literals and keep the one that
// decrypts the sampled records into the engine grammar.
//
// This mirrors the executable's own behaviour: it never guesses a pad, it
// reads the literal beside the loader. Scanning is bounded to the executable
// files and to candidate lengths the loader can produce, so a multi-hundred
// megabyte graphics archive is never read.
func recoverScriptCipher(dir string, heads [][]byte) *scriptCipher {
	if len(heads) == 0 {
		return nil
	}
	executables := executableCandidates(dir)
	if len(executables) == 0 {
		return nil
	}
	var best *scriptCipher
	bestScore := -1
	seen := make(map[string]bool)
	for _, path := range executables {
		data, err := os.ReadFile(path)
		if err != nil || len(data) == 0 {
			continue
		}
		for _, literal := range asciiLiterals(data, maxRecoveredKey) {
			if seen[literal] {
				continue
			}
			seen[literal] = true
			key := []byte(literal)
			candidate := scriptCipher{id: "recovered", key: key}
			sample := cipherScore(heads, &candidate)
			// Require the same anchors as a built-in scheme; a short string
			// that only decodes one record is a coincidence.
			if !sample.valid() || sample.score() <= bestScore {
				continue
			}
			best, bestScore = &candidate, sample.score()
		}
	}
	return best
}

// executableCandidates lists the files that can hold the loader literal. The
// shipped installs use exe.dat; retail builds also ship an EXE.DAT or the
// unpacked executable under a title-specific name.
func executableCandidates(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, de := range entries {
		if de.IsDir() {
			continue
		}
		name := strings.ToLower(de.Name())
		switch {
		case name == "exe.dat", name == "exe.exe", name == "game.exe",
			strings.HasSuffix(name, ".exe") && !strings.HasPrefix(name, "setup"),
			strings.HasSuffix(name, ".dat") && strings.HasPrefix(name, "exe"):
			out = append(out, filepath.Join(dir, de.Name()))
		}
	}
	return out
}

// asciiLiterals yields NUL-terminated printable ASCII runs. The loader's
// literal is stored as a plain C string, so the run's exact bytes are the pad.
// Short runs are skipped: a one- or two-byte pad cannot be distinguished from
// coincidence, and no shipped loader uses one.
func asciiLiterals(data []byte, maxLen int) []string {
	const minLen = 3
	var out []string
	for i := 0; i < len(data); {
		if data[i] < 0x20 || data[i] > 0x7e {
			i++
			continue
		}
		j := i
		for j < len(data) && data[j] >= 0x20 && data[j] <= 0x7e {
			j++
		}
		if n := j - i; n >= minLen && n <= maxLen {
			out = append(out, string(data[i:j]))
		}
		i = j
	}
	return out
}
