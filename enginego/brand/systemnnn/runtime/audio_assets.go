package runtime

import (
	"os"
	"strconv"
	"strings"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	"kizuna/enginego/brand/systemnnn/script"
)

const audioMaxContainer = 64 * 1024 * 1024

// AudioMember is one VTB member interval inside a VPK pack.
type AudioMember struct {
	Begin, End uint32
}

// AudioPack is one indexed voice package.
type AudioPack struct {
	File    string
	Members map[string]AudioMember
}

// AudioAssets is the directory and name metadata of the original audio asset
// set. PCM decoding, mixing and playback are deliberately not ported.
type AudioAssets struct {
	Root                string
	Limit               int
	SystemVoiceCount    uint
	Bgms                []string
	Sounds              []string
	DefaultSystemSounds []string
	SystemSounds        []string
	ButtonVoices        []string
	ConfigSounds        []string
	Characters          []string
	SpeechFiles         map[string]string
	Tables              map[string]string
	Packs               map[string]string
	Se                  map[string]string
	Sys                 map[string]string
	Wgq                 map[string]string
	Mml                 map[string]string
	ThemedConfigSounds  []string
	SystemVoice         uint

	indexes            map[string]*AudioPack
	failedVoiceIndexes map[string]struct{}
}

// NewAudioAssets scans the game audio directories and name tables.
func NewAudioAssets(root string, limit int, encode FilenameEncoder) (*AudioAssets, error) {
	assets := &AudioAssets{
		Root:               root,
		Limit:              limit,
		SystemVoiceCount:   1,
		SpeechFiles:        make(map[string]string),
		Tables:             make(map[string]string),
		Packs:              make(map[string]string),
		Se:                 make(map[string]string),
		Sys:                make(map[string]string),
		Wgq:                make(map[string]string),
		Mml:                make(map[string]string),
		indexes:            make(map[string]*AudioPack),
		failedVoiceIndexes: make(map[string]struct{}),
	}
	game, err := Read(root, "init", "game.xtx", encode)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(game, "\n") {
		rest := strings.TrimLeft(line, " \t\r\n\v\f")
		if rest == "" {
			continue
		}
		at := 0
		for at < len(rest) && !isSpace(rest[at]) {
			at++
		}
		key := rest[:at]
		value, ok := intPrefix(rest[at:])
		if ok && AsciiLower(key) == "usesystemvoice" {
			if value < 0 || value > 255 {
				return nil, audioError("System voice theme count outside limit")
			}
			assets.SystemVoiceCount = uint(value) + 1
			break
		}
	}
	if assets.Bgms, err = audioNameList(root, "spt", "bgmlist.xtx", nil); err != nil {
		return nil, err
	}
	if assets.Sounds, err = audioNameList(root, "spt", "selist.xtx", nil); err != nil {
		return nil, err
	}
	if assets.DefaultSystemSounds, err = audioNameList(root, "nya", "systemse.xtx", nil); err != nil {
		return nil, err
	}
	assets.SystemSounds = append([]string(nil), assets.DefaultSystemSounds...)
	if assets.ButtonVoices, err = audioNameList(root, "nya", "buttonVoice0.xtx", nil); err != nil {
		return nil, err
	}
	if assets.ConfigSounds, err = audioNameList(root, "nya", "configse.xtx", nil); err != nil {
		return nil, err
	}
	if assets.Characters, err = audioNameList(root, "spt", "charaname.xtx", nil); err != nil {
		return nil, err
	}

	if directory := resource.FindDirectory(root, "cdvaw", encode); directory != "" {
		entries, err := os.ReadDir(directory)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			info, err := entry.Info()
			if err != nil {
				continue
			}
			path := joinPath(directory, entry.Name())
			ext := AsciiLower(extension(entry.Name()))
			if info.IsDir() {
				key, ok := audioFilenameKey(entry.Name(), encode)
				if !ok {
					continue
				}
				members, err := os.ReadDir(path)
				if err != nil {
					continue
				}
				for _, member := range members {
					memberInfo, err := member.Info()
					if err != nil || !memberInfo.Mode().IsRegular() ||
						AsciiLower(extension(member.Name())) != ".vaw" {
						continue
					}
					if name, ok := audioFilenameKey(stemOf(member.Name()), encode); ok {
						assets.SpeechFiles[key+"/"+name] = joinPath(path, member.Name())
					}
				}
			} else if (ext == ".vtb" || ext == ".vpk") && info.Mode().IsRegular() {
				if key, ok := audioFilenameKey(stemOf(entry.Name()), encode); ok {
					if ext == ".vtb" {
						assets.Tables[key] = path
					} else {
						assets.Packs[key] = path
					}
				}
			}
		}
	}

	scanLoose := func(directory string, destination map[string]string) error {
		if directory == "" {
			return nil
		}
		entries, err := os.ReadDir(directory)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			info, err := entry.Info()
			if err != nil || !info.Mode().IsRegular() || AsciiLower(extension(entry.Name())) != ".vaw" {
				continue
			}
			if key, ok := audioFilenameKey(stemOf(entry.Name()), encode); ok {
				destination[key] = joinPath(directory, entry.Name())
			}
		}
		return nil
	}
	vaw := resource.FindDirectory(root, "vaw", encode)
	if err := scanLoose(resource.FindDirectory(vaw, "se", encode), assets.Se); err != nil {
		return nil, err
	}
	if err := scanLoose(resource.FindDirectory(vaw, "sys", encode), assets.Sys); err != nil {
		return nil, err
	}

	if directory := resource.FindDirectory(root, "wgq", encode); directory != "" {
		entries, err := os.ReadDir(directory)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			info, err := entry.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			ext := AsciiLower(extension(entry.Name()))
			if ext != ".wgq" && ext != ".mml" {
				continue
			}
			if key, ok := audioFilenameKey(stemOf(entry.Name()), encode); ok {
				if ext == ".wgq" {
					assets.Wgq[key] = joinPath(directory, entry.Name())
				} else {
					assets.Mml[key] = joinPath(directory, entry.Name())
				}
			}
		}
	}
	return assets, nil
}

// VoiceIndex returns the cached VTB/VPK member index for a two-byte prefix.
func (a *AudioAssets) VoiceIndex(prefix string) (*AudioPack, error) {
	if existing, ok := a.indexes[prefix]; ok {
		return existing, nil
	}
	table, tableOK := a.Tables[prefix]
	packFile, packOK := a.Packs[prefix]
	if !tableOK || !packOK {
		return nil, audioError("Missing voice package " + prefix)
	}
	bytes, err := readAudioFile(table, 4*1024*1024)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(packFile)
	if err != nil {
		return nil, err
	}
	size := info.Size()
	if len(bytes) < 12 || len(bytes)%12 != 0 {
		return nil, audioError("Invalid VTB sentinel or VPK length: " + prefix)
	}
	for _, value := range bytes[len(bytes)-12 : len(bytes)-4] {
		if value != 0 {
			return nil, audioError("Invalid VTB sentinel or VPK length: " + prefix)
		}
	}
	if int64(audioLE32(bytes, len(bytes)-4)) != size {
		return nil, audioError("Invalid VTB sentinel or VPK length: " + prefix)
	}
	pack := &AudioPack{File: packFile, Members: make(map[string]AudioMember)}
	for i := 0; i+12 < len(bytes); i += 12 {
		field := bytes[i : i+8]
		nul := -1
		for j, value := range field {
			if value == 0 {
				nul = j
				break
			}
		}
		if nul == 0 {
			return nil, audioError("Invalid VTB name")
		}
		nameEnd := nul
		if nameEnd < 0 {
			nameEnd = len(field)
		}
		for _, value := range field[nameEnd:] {
			if value != 0 {
				return nil, audioError("Invalid VTB name")
			}
		}
		name := resource.FoldCP932(string(field[:nameEnd]))
		begin := audioLE32(bytes, i+8)
		end := audioLE32(bytes, i+20)
		if begin >= end || int64(end) > size {
			return nil, audioError("Invalid VTB member: " + name)
		}
		if _, exists := pack.Members[name]; exists {
			return nil, audioError("Invalid VTB member: " + name)
		}
		pack.Members[name] = AudioMember{Begin: uint32(begin), End: uint32(end)}
	}
	a.indexes[prefix] = pack
	return pack, nil
}

// LooseSpeech resolves a loose speech file by key and two-byte prefix.
func (a *AudioAssets) LooseSpeech(key, prefix string) (string, bool) {
	if path, ok := a.SpeechFiles[prefix+"/"+key]; ok {
		return path, true
	}
	if path, ok := a.Sys[key]; ok {
		return path, true
	}
	return "", false
}

// HasSpeech reports whether a voice file exists loosely or in a pack.
func (a *AudioAssets) HasSpeech(raw string) bool {
	key := resource.FoldCP932(raw)
	prefix := substrClamped(key, 0, 2)
	if _, ok := a.LooseSpeech(key, prefix); ok {
		return true
	}
	if _, failed := a.failedVoiceIndexes[prefix]; failed {
		return false
	}
	pack, err := a.VoiceIndex(prefix)
	if err != nil {
		a.failedVoiceIndexes[prefix] = struct{}{}
		return false
	}
	_, ok := pack.Members[key]
	return ok
}

// Speech resolves a voice file location: either a loose path, or a pack file
// with member bounds.
func (a *AudioAssets) Speech(raw string) (path string, begin, end uint32, err error) {
	key := resource.FoldCP932(raw)
	prefix := substrClamped(key, 0, 2)
	if loose, ok := a.LooseSpeech(key, prefix); ok {
		info, err := os.Stat(loose)
		if err != nil {
			return "", 0, 0, err
		}
		return loose, 0, uint32(info.Size()), nil
	}
	pack, err := a.VoiceIndex(prefix)
	if err != nil {
		return "", 0, 0, err
	}
	member, ok := pack.Members[key]
	if !ok {
		return "", 0, 0, audioError("Voice member missing: " + key)
	}
	return pack.File, member.Begin, member.End, nil
}

// SetSystemVoiceSelection switches the system SE/button voice theme.
func (a *AudioAssets) SetSystemVoiceSelection(index uint) error {
	if index >= a.SystemVoiceCount {
		return audioError("System voice theme outside configured range")
	}
	suffix := strconv.FormatUint(uint64(index), 10) + ".xtx"
	var system []string
	var err error
	if index != 0 {
		system, err = audioNameList(a.Root, "nya", "systemvoice"+suffix, nil)
		if err != nil {
			return err
		}
	} else {
		system = append([]string(nil), a.DefaultSystemSounds...)
	}
	buttons, err := audioNameList(a.Root, "nya", "buttonVoice"+suffix, nil)
	if err != nil {
		return err
	}
	if index != 0 && len(system) == 0 {
		return audioError("System voice theme unavailable: " + strconv.FormatUint(uint64(index), 10))
	}
	var config []string
	if index != 0 {
		config, err = audioNameList(a.Root, "nya", "configsevoice"+suffix, nil)
		if err != nil {
			return err
		}
	}
	a.SystemSounds = system
	a.ButtonVoices = buttons
	a.ThemedConfigSounds = config
	a.SystemVoice = index
	return nil
}

// DefaultSystemSoundName returns a default system SE name, or "".
func (a *AudioAssets) DefaultSystemSoundName(number int) string {
	if number < 0 || number >= len(a.DefaultSystemSounds) {
		return ""
	}
	return a.DefaultSystemSounds[number]
}

// ButtonVoiceName returns a button voice name.
func (a *AudioAssets) ButtonVoiceName(number int) (string, error) {
	return audioItem(a.ButtonVoices, number, "Button voice")
}

// ConfigSoundName returns a config SE name; themed selects the system voice
// theme table when one is active.
func (a *AudioAssets) ConfigSoundName(number int, themed bool) string {
	if number < 0 || number >= len(a.ConfigSounds) {
		return ""
	}
	table := a.ConfigSounds
	if themed && a.SystemVoice != 0 {
		table = a.ThemedConfigSounds
	}
	if number >= len(table) {
		return ""
	}
	return table[number]
}

// BgmNumber returns the one-based BGM table number for a name, or 0.
func (a *AudioAssets) BgmNumber(name string) int {
	key := resource.FoldCP932(name)
	for i, candidate := range a.Bgms {
		if candidate == key {
			return i + 1
		}
	}
	return 0
}

// BgmName returns the zero-based BGM table entry for a one-based id.
func (a *AudioAssets) BgmName(id int) (string, error) {
	return audioItem(a.Bgms, id-1, "BGM")
}

// SoundName returns the zero-based SE table entry.
func (a *AudioAssets) SoundName(id int) (string, error) {
	return audioItem(a.Sounds, id, "SE")
}

// SystemSoundName returns the zero-based system SE table entry.
func (a *AudioAssets) SystemSoundName(id int) (string, error) {
	return audioItem(a.SystemSounds, id, "System SE")
}

// SePath returns the loose SE file for a name.
func (a *AudioAssets) SePath(name string) (string, bool) {
	path, ok := a.Se[name]
	return path, ok
}

// SystemPath returns the loose system wave file for a name.
func (a *AudioAssets) SystemPath(name string) (string, bool) {
	path, ok := a.Sys[name]
	return path, ok
}

func audioNameList(root, folder, name string, encode FilenameEncoder) ([]string, error) {
	text, err := Read(root, folder, name, encode)
	if err != nil {
		return nil, err
	}
	return audioNames(text), nil
}

// audioNames parses a line-oriented name table: one name per line, an optional
// comma suffix, surrounding spaces trimmed, CP932 folded. An explicitly empty
// numbered slot is preserved.
func audioNames(text string) []string {
	var out []string
	text = strings.TrimPrefix(text, "\xef\xbb\xbf")
	at := 0
	for at < len(text) {
		end := strings.IndexAny(text[at:], "\r\n")
		var row string
		if end < 0 {
			row = text[at:]
		} else {
			end += at
			row = text[at:end]
		}
		comma := strings.IndexByte(row, ',')
		if comma >= 0 {
			row = row[:comma]
		}
		start := -1
		for i := 0; i < len(row); i++ {
			if row[i] != ' ' && row[i] != '\t' {
				start = i
				break
			}
		}
		if start >= 0 {
			last := len(row) - 1
			for last >= 0 && (row[last] == ' ' || row[last] == '\t') {
				last--
			}
			out = append(out, resource.FoldCP932(row[start:last+1]))
		} else if comma >= 0 {
			out = append(out, "")
		}
		if end < 0 {
			break
		}
		skip := end
		for skip < len(text) && (text[skip] == '\r' || text[skip] == '\n') {
			skip++
		}
		at = skip
		if at >= len(text) {
			break
		}
	}
	return out
}

func audioItem(table []string, id int, kind string) (string, error) {
	if id < 0 || id >= len(table) || table[id] == "" {
		return "", audioError(kind + " ID unavailable: " + strconv.Itoa(id))
	}
	return table[id], nil
}

func audioFilenameKey(component string, encode FilenameEncoder) (string, bool) {
	ascii := true
	for i := 0; i < len(component); i++ {
		if component[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		if !resource.ValidComponent(component) {
			return "", false
		}
		return resource.FoldCP932(component), true
	}
	if encode == nil {
		return "", false
	}
	encoded, ok := encode(component)
	if !ok || !resource.ValidComponent(encoded) {
		return "", false
	}
	return resource.FoldCP932(encoded), true
}

func readAudioFile(path string, maximum int) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > int64(maximum) {
		return nil, audioError("Audio container exceeds limit: " + path)
	}
	bytes, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if int64(len(bytes)) != info.Size() {
		return nil, audioError("Short read: " + path)
	}
	return bytes, nil
}

func audioLE32(bytes []byte, offset int) script.Word {
	return script.Word(bytes[offset]) | script.Word(bytes[offset+1])<<8 |
		script.Word(bytes[offset+2])<<16 | script.Word(bytes[offset+3])<<24
}

func joinPath(directory, name string) string {
	if directory == "" {
		return name
	}
	if strings.HasSuffix(directory, "/") {
		return directory + name
	}
	return directory + "/" + name
}

func stemOf(name string) string {
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 {
		return name
	}
	return name[:dot]
}

type audioError string

func (e audioError) Error() string { return string(e) }
