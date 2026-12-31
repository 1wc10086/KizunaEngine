package session

// Older releases stored global data in a sidecar. Import it before running the first scene.

import (
	"bytes"
	"encoding/gob"
	"os"
	"path/filepath"

	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

const globalStateFile = "kizuna-global.kzs"

type globalState struct {
	Magic     string
	Version   uint32
	IntG      []int32
	IntZ      []int32
	StrM      []string
	StrNamaeG []string
	ReadFlags []readFlagEntry
	CgFlags   []int32
	BgmFlags  []bool
}

func (s *Session) globalStatePath() string {
	return filepath.Join(s.root, "savedata", globalStateFile)
}

// loadGlobalStateLocked 在首次泵脚本前恢复全局状态（调用方持 s.mu）。
func (s *Session) loadGlobalStateLocked() {
	if s.host == nil || s.host.forms == nil || s.root == "" {
		return
	}
	path := s.globalStatePath()
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return // 首次游玩或目录不可读：从零开始，与原版无 global.sav 时一致
	}
	var gs globalState
	if err := gob.NewDecoder(bytes.NewReader(raw)).Decode(&gs); err != nil {
		core.Logf("siglus: global state decode failed (%v); starting fresh", err)
		return
	}
	if stat := s.nativeSave.globalStat; !s.nativeSave.globalBlocked && (stat == nil || info.ModTime().After(stat.ModTime())) {
		f := s.host.forms
		f.ensureInit()
		// G/Z/M 与 native_global 同口径补齐定长（只补不截：文件里更长时保留，
		// 定长访问不会因截断丢数据；更短时补零与 flagCountInfo 缺省一致）。
		globalN, _ := s.host.flagCountInfo(true)
		if gs.IntG != nil {
			f.intLists[uint32(vm.ELM_GLOBAL_G)] = padInt32ListMin(gs.IntG, globalN)
		}
		if gs.IntZ != nil {
			f.intLists[uint32(vm.ELM_GLOBAL_Z)] = padInt32ListMin(gs.IntZ, globalN)
		}
		if gs.StrM != nil {
			f.strLists[uint32(vm.ELM_GLOBAL_M)] = padStringListMin(gs.StrM, globalN)
		}
		if gs.StrNamaeG != nil {
			f.strLists[uint32(vm.ELM_GLOBAL_NAMAE_GLOBAL)] = gs.StrNamaeG
		}
		if gs.CgFlags != nil {
			f.cgFlags = gs.CgFlags
		}
		if gs.BgmFlags != nil {
			f.bgmFlags = gs.BgmFlags
		}
	}
	if stat := s.nativeSave.readStat; s.nativeSave.readBlocked || stat != nil && !info.ModTime().After(stat.ModTime()) {
		return
	}
	// Convert the legacy numeric scene IDs to named native rows. Check the
	// actual flag count so a changed script never receives a mismatched row.
	if s.sceneSrc == nil {
		return
	}
	counts := make(map[int]int)
	for _, entry := range gs.ReadFlags {
		no := int(entry.Number)
		if no < 0 || entry.Scene < 0 || entry.Scene >= s.sceneSrc.SceneCount() {
			continue
		}
		count, known := counts[entry.Scene]
		if !known {
			stream, err := vm.NewSceneStream(s.sceneSrc.SceneData(entry.Scene), s.sceneSrc.StringCodec())
			if err == nil {
				count = int(stream.Header.ReadFlagCnt)
			}
			counts[entry.Scene] = count
		}
		row := s.nativeSave.readRow(s.sceneSrc.SceneNameByNo(entry.Scene), count)
		if no < len(row) && row[no] == 0 {
			row[no] = 1
			s.nativeSave.readDirty = true
		}
	}
}

// pad*ListMin 至少补齐到 n，长于 n 时原样（拷贝一份，避免别名到解码缓冲）。
func padInt32ListMin(in []int32, n int) []int32 {
	if len(in) >= n {
		return append([]int32(nil), in...)
	}
	out := make([]int32, n)
	copy(out, in)
	return out
}

func padStringListMin(in []string, n int) []string {
	if len(in) >= n {
		return append([]string(nil), in...)
	}
	out := make([]string, n)
	copy(out, in)
	return out
}

func (f *formState) ensureInit() {
	if f.intLists == nil {
		f.intLists = make(map[uint32][]int32, 8)
	}
	if f.strLists == nil {
		f.strLists = make(map[uint32][]string, 8)
	}
}
