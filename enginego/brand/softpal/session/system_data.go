package session

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"kizuna/enginego/brand/softpal/vm"
)

const systemDataLimit = 16*1024*1024

type systemData struct {
	Version uint32
	Master, BGM, BGMAuto, SE, Voice, BGV vm.Volume
	BGMAutoSet bool
	SkipEnabled, AutoEnabled bool
	TextSpeed, AutoSpeed, SkipGate int32
	VoiceUnitVolumes map[int32]int32
	VoiceUnitEnabled map[int32]bool
	SystemMemory []int32
	ReadLines []uint32
	Locks map[int32]int32
}

func (s *Session) Checkpoint() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return nil
	}
	return s.writeSystemDataLocked(s.machine)
}

func (s *Session) writeSystemDataLocked(m *vm.Machine) error {
	words := m.SystemMem
	for len(words) > 0 && words[len(words)-1] == 0 {
		words = words[:len(words)-1]
	}
	ids := make([]uint32, 0, len(m.ReadTextIDs))
	for id, read := range m.ReadTextIDs {
		if read {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	data := systemData{
		Version: 1,
		Master: m.Audio.Master, BGM: m.Audio.BGM, BGMAuto: m.Audio.BGMAutoVolume, BGMAutoSet: m.Audio.BGMAutoSet,
		SE: m.Audio.SE, Voice: m.Audio.Voice, BGV: m.Audio.BGV,
		SkipEnabled: m.SkipEnabled, AutoEnabled: m.AutoMode,
		TextSpeed: m.Text.SpeedPercent, AutoSpeed: m.System.AutoSpeedPercent, SkipGate: m.System.SkipGate,
		VoiceUnitVolumes: m.Audio.VoiceUnitsVolume, VoiceUnitEnabled: m.Audio.VoiceUnitsEnabled,
		SystemMemory: words, ReadLines: ids, Locks: m.Save.Locks,
	}
	body, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(s.saveDir, "kizuna_system.json"), body)
}

func (s *Session) loadSystemDataLocked(m *vm.Machine) {
	body, err := readBoundedFile(filepath.Join(s.saveDir, "kizuna_system.json"), systemDataLimit)
	if os.IsNotExist(err) {
		s.importReferenceSettingsLocked(m)
		return
	}
	var data systemData
	if err != nil || json.Unmarshal(body, &data) != nil || data.Version != 1 {
		return
	}
	m.Audio.Master, m.Audio.BGM, m.Audio.SE, m.Audio.Voice, m.Audio.BGV = data.Master, data.BGM, data.SE, data.Voice, data.BGV
	m.Audio.BGMAutoVolume, m.Audio.BGMAutoSet = data.BGMAuto, data.BGMAutoSet
	m.Text.VoiceVolume = m.Audio.Voice.Percent
	m.SkipEnabled, m.AutoMode = data.SkipEnabled, data.AutoEnabled
	m.Audio.VoiceUnitsVolume, m.Audio.VoiceUnitsEnabled = data.VoiceUnitVolumes, data.VoiceUnitEnabled
	m.Text.SpeedPercent, m.System.AutoSpeedPercent, m.System.SkipGate = data.TextSpeed, data.AutoSpeed, data.SkipGate
	copy(m.SystemMem, data.SystemMemory)
	for _, id := range data.ReadLines {
		m.ReadTextIDs[id] = true
	}
	for slot, lock := range data.Locks {
		if slot >= -1 && slot < saveSlotCount {
			m.Save.SetLock(slot, lock)
		}
	}
}

// Older installations can start with the reference player's persisted settings.
// Its memory and read-lines files are independent, so either may be absent.
func (s *Session) importReferenceSettingsLocked(m *vm.Machine) {
	dir := filepath.Join(s.saveDir, "sena_rs")
	settings, err := readBoundedFile(filepath.Join(dir, "system.ini"), 64*1024)
	if err == nil {
		lines := bufio.NewScanner(strings.NewReader(string(settings)))
		for lines.Scan() {
			key, raw, found := strings.Cut(lines.Text(), "=")
			value, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 32)
			if !found || err != nil {
				continue
			}
			v := int32(value)
			percent := min(100, max(0, v))
			key = strings.TrimSpace(key)
			switch key {
			case "master_volume_percent":
				m.Audio.Master.Percent = percent
			case "master_muted":
				m.Audio.Master.Muted = v != 0
			case "bgm_volume_percent":
				m.Audio.BGM.Percent = percent
			case "bgm_muted":
				m.Audio.BGM.Muted = v != 0
			case "voice_volume_percent":
				m.Audio.Voice.Percent, m.Text.VoiceVolume = percent, percent
			case "voice_muted":
				m.Audio.Voice.Muted = v != 0
			case "text_skip_enabled":
				m.SkipEnabled = v != 0
			case "text_auto_enabled":
				m.AutoMode = v != 0
			case "text_speed_percent":
				m.Text.SpeedPercent = percent
			case "auto_speed_percent":
				m.System.AutoSpeedPercent = percent
			case "skip_gate":
				m.System.SkipGate = v
			default:
				if index, ok := parseVoiceSettingKey(key, "voice_ex_volume_percent_"); ok {
					if m.Audio.VoiceUnitsVolume == nil {
						m.Audio.VoiceUnitsVolume = make(map[int32]int32)
					}
					m.Audio.VoiceUnitsVolume[index] = percent
				} else if index, ok := parseVoiceSettingKey(key, "voice_ex_enabled_"); ok {
					if m.Audio.VoiceUnitsEnabled == nil {
						m.Audio.VoiceUnitsEnabled = make(map[int32]bool)
					}
					m.Audio.VoiceUnitsEnabled[index] = v != 0
				}
			}
		}
	}
	for i, word := range referenceSystemWords(filepath.Join(dir, "system_mem.bin"), "SENARMEM", len(m.SystemMem)*4+16) {
		m.SystemMem[i] = int32(word)
	}
	for _, id := range referenceSystemWords(filepath.Join(dir, "read_lines.bin"), "SENARLIN", systemDataLimit) {
		m.ReadTextIDs[id] = true
	}
}

func referenceSystemWords(path, magic string, limit int) []uint32 {
	data, err := readBoundedFile(path, limit)
	if err != nil || len(data) < 16 || string(data[:8]) != magic || binary.LittleEndian.Uint32(data[8:]) != 1 {
		return nil
	}
	n := binary.LittleEndian.Uint32(data[12:])
	if uint64(n)*4 > uint64(len(data)-16) {
		return nil
	}
	words := make([]uint32, n)
	for i := range words {
		words[i] = binary.LittleEndian.Uint32(data[16+i*4:])
	}
	return words
}

func readBoundedFile(path string, limit int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if len(data) > limit {
		return nil, io.ErrShortBuffer
	}
	return data, err
}

// Publish complete files with a rename in the destination directory. Both
// menu checkpoints and settings remain valid if the process exits mid-write.
func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".kizuna-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}

func parseVoiceSettingKey(key, prefix string) (int32, bool) {
	id, ok := strings.CutPrefix(key, prefix)
	if !ok {
		return 0, false
	}
	index, err := strconv.ParseInt(id, 10, 32)
	return int32(index), err == nil && index >= 0
}
