// SPDX-License-Identifier: MPL-2.0

package session

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

type nativeGlobalState struct {
	global        format.OriginalGlobalSave
	rows          map[string][]byte
	globalStat    os.FileInfo
	readStat      os.FileInfo
	globalBlocked bool
	readBlocked   bool
	readDirty     bool
	// chrkoeLook 是已揭示的角色名掩码状态（name->visible），种子来自 global.sav。
	chrkoeLook map[string]bool
	// lastWrittenConfig 是最近一次成功写入 config.sav 的配置全量副本，
	// 供 persistNativeConfigIfChanged 做脏检查（DeepEqual，小结构）。
	lastWrittenConfig   format.OriginalConfig
	lastWrittenConfigOK bool
}

// effectivePlayTime 返回当前总游玩时长（秒，含本会话增量）。
func (s *Session) effectivePlayTime() int64 {
	if s.playStarted.IsZero() {
		return s.playBase
	}
	return s.playBase + int64(time.Since(s.playStarted).Seconds())
}

// setPlayTime 设定总时长（脚本 SET_TOTAL_PLAY_TIME）：以当前增量为锚回推基数。
func (s *Session) setPlayTime(v int64) {
	elapsed := int64(0)
	if !s.playStarted.IsZero() {
		elapsed = int64(time.Since(s.playStarted).Seconds())
	}
	s.playBase = v - elapsed
}

func (n *nativeGlobalState) readRow(scene string, count int) []byte {
	if scene == "" || count <= 0 || count > 1<<20 {
		return nil
	}
	if row, exists := n.rows[scene]; exists {
		if len(row) == count {
			return row
		}
		// The original skips read flags whose scene was rebuilt with a
		// different number of entries.
	}
	if n.rows == nil {
		n.rows = make(map[string][]byte)
	}
	row := make([]byte, count)
	n.rows[scene] = row
	return row
}

func (s *Session) loadNativeGlobalState() {
	n := &s.nativeSave
	*n = nativeGlobalState{}
	s.playBase = 0
	s.playStarted = time.Now()
	dir := filepath.Join(s.root, "savedata")
	if data, stat, err := readNativeSidecar(nativeSidecarPath(dir, "global.sav")); err == nil {
		state, parseErr := format.ReadOriginalGlobalSave(data)
		if parseErr != nil {
			n.globalBlocked = true
			core.Logf("siglus: global.sav: %v", parseErr)
		} else {
			n.global, n.globalStat = state, stat
			s.playBase = state.PlayTime
			s.playStarted = time.Now()
			if len(state.VoiceLook) > 0 {
				n.chrkoeLook = make(map[string]bool, len(state.VoiceLook))
				for _, row := range state.VoiceLook {
					n.chrkoeLook[row.Name] = row.Look
				}
			}
			s.applyNativeGlobal(state)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		n.globalBlocked = true
	}

	if data, stat, err := readNativeSidecar(nativeSidecarPath(dir, "read.sav")); err == nil {
		rows, parseErr := format.ReadOriginalReadSave(data)
		if parseErr != nil {
			n.readBlocked = true
			core.Logf("siglus: read.sav: %v", parseErr)
		} else {
			n.readStat = stat
			n.rows = make(map[string][]byte, len(rows))
			for _, row := range rows {
				n.rows[row.Scene] = row.Flags
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		n.readBlocked = true
	}
	s.loadNativeConfig()
}

func (s *Session) applyNativeGlobal(state format.OriginalGlobalSave) {
	f := s.host.forms
	// 只有 Gameexe 显式配了 GLOBAL_FLAG.CNT 才 resize 到该长度；未配置时
	// 保留存档自带长度（Rust load_global_save 同口径）。KMMC 的 global.sav
	// 正是未配置但 G/Z/M=10000 的例子，截到缺省 1000 会丢 9000 项。
	if count, ok := s.host.flagCountInfo(true); ok {
		g, z, m := make([]int32, count), make([]int32, count), make([]string, count)
		copy(g, state.G)
		copy(z, state.Z)
		copy(m, state.M)
		state.G, state.Z, state.M = g, z, m
	}
	names := make([]string, 702)
	copy(names, state.Names)
	f.intLists[uint32(vm.ELM_GLOBAL_G)] = state.G
	f.intLists[uint32(vm.ELM_GLOBAL_Z)] = state.Z
	f.strLists[uint32(vm.ELM_GLOBAL_M)] = state.M
	f.strLists[uint32(vm.ELM_GLOBAL_NAMAE_GLOBAL)] = names
	f.cgFlags = state.CG
	f.bgmFlags = make([]bool, len(state.BGM))
	for i, value := range state.BGM {
		f.bgmFlags[i] = value != 0
	}
}

func (s *Session) writeNativeGlobalState() {
	n := &s.nativeSave
	f := s.host.forms
	dir := filepath.Join(s.root, "savedata")
	if !n.globalBlocked {
		state := n.global
		state.PlayTime = s.effectivePlayTime()
		state.VoiceLook = s.regenerateChrkoeRows()
		// 写回定长（表单表可能被脚本 RESIZE 缩短过）：长度口径见
		// nativeGlobalFlagCount，未配置 GLOBAL_FLAG.CNT 时不能截到缺省 1000。
		gCount := s.nativeGlobalFlagCount(f.intLists[uint32(vm.ELM_GLOBAL_G)], f.intLists[uint32(vm.ELM_GLOBAL_Z)], f.strLists[uint32(vm.ELM_GLOBAL_M)])
		state.G = padInt32ListCopy(f.intLists[uint32(vm.ELM_GLOBAL_G)], gCount)
		state.Z = padInt32ListCopy(f.intLists[uint32(vm.ELM_GLOBAL_Z)], gCount)
		state.M = padStringListCopy(f.strLists[uint32(vm.ELM_GLOBAL_M)], gCount)
		state.Names, state.CG = f.strLists[uint32(vm.ELM_GLOBAL_NAMAE_GLOBAL)], f.cgFlags
		bgmCount := max(32, len(f.bgmFlags))
		if s.gameexe != nil {
			bgmCount = max(min(10000, s.gameexe.GetInt("BGM.CNT", 32)), len(f.bgmFlags))
		}
		state.BGM = make([]int32, bgmCount)
		for i, value := range f.bgmFlags {
			if value {
				state.BGM[i] = 1
			}
		}
		path := nativeSidecarPath(dir, "global.sav")
		if err := writeUnchangedNative(path, n.globalStat, format.EncodeOriginalGlobalSave(state)); err != nil {
			core.Logf("siglus: global.sav: %v", err)
		} else {
			n.globalStat, _ = os.Stat(path)
		}
	}
	if n.readDirty && !n.readBlocked {
		rows := make([]format.OriginalReadRow, 0, len(n.rows))
		for scene, flags := range n.rows {
			rows = append(rows, format.OriginalReadRow{Scene: scene, Flags: flags})
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].Scene < rows[j].Scene })
		path := nativeSidecarPath(dir, "read.sav")
		if err := writeUnchangedNative(path, n.readStat, format.EncodeOriginalReadSave(rows)); err != nil {
			core.Logf("siglus: read.sav: %v", err)
		} else {
			n.readStat, _ = os.Stat(path)
			n.readDirty = false
		}
	}
	// config.sav 与 global.sav 同步写回（Rust write_global_save 内含）。
	s.writeNativeConfig()
}

// regenerateChrkoeRows 按 Gameexe CHRKOE 表再生 global.sav 的角色行
// （Rust write_global_save 同序）：名取 item0，look 取已揭示状态，
// 未揭示时默认 = check_mode 不在 {"0","2"}。无 CHRKOE 配置时原样保留载入行。
func (s *Session) regenerateChrkoeRows() []format.OriginalVoiceLook {
	cfg := s.gameexe
	if cfg == nil {
		return s.nativeSave.global.VoiceLook
	}
	cnt := chrkoeCount(cfg)
	if cnt == 0 {
		return s.nativeSave.global.VoiceLook
	}
	rows := make([]format.OriginalVoiceLook, 0, cnt)
	for i := 0; i < cnt; i++ {
		name, mode := "", ""
		if e, ok := cfg.GetIndexedEntry("CHRKOE", i); ok {
			if len(e.ValueItems) > 0 {
				name = trimQuotes(strings.TrimSpace(e.ValueItems[0]))
			}
			if len(e.ValueItems) > 1 {
				mode = trimQuotes(strings.TrimSpace(e.ValueItems[1]))
			}
		}
		look := mode != "0" && mode != "2"
		if v, recorded := s.nativeSave.chrkoeLook[name]; recorded {
			look = v
		}
		rows = append(rows, format.OriginalVoiceLook{Name: name, Look: look})
	}
	return rows
}

func chrkoeCount(cfg *format.GameexeConfig) int {
	if v, ok := cfg.GetI64("CHRKOE.CNT"); ok && v >= 0 {
		return int(min(v, 10000))
	}
	return cfg.IndexedCount("CHRKOE")
}

// revealChrkoeName 在具名对白出现时揭示 check_mode=2 的角色名（Rust
// reveal_config_voice_name）：spoken 命中 item0 或 item2 时把 item0 记为可见。
func (s *Session) revealChrkoeName(spoken string) {
	if spoken == "" || s.gameexe == nil {
		return
	}
	cnt := chrkoeCount(s.gameexe)
	for i := 0; i < cnt; i++ {
		e, ok := s.gameexe.GetIndexedEntry("CHRKOE", i)
		if !ok || len(e.ValueItems) < 3 {
			continue
		}
		if trimQuotes(strings.TrimSpace(e.ValueItems[1])) != "2" {
			continue
		}
		name := trimQuotes(strings.TrimSpace(e.ValueItems[0]))
		check := trimQuotes(strings.TrimSpace(e.ValueItems[2]))
		if name == spoken || check == spoken {
			if s.nativeSave.chrkoeLook == nil {
				s.nativeSave.chrkoeLook = make(map[string]bool)
			}
			s.nativeSave.chrkoeLook[name] = true
		}
	}
}

// nativeSidecarPath 解析 savedata 下原生 sidecar 的实际盘上路径：
// 精确名优先，其次目录扫描大小写不敏感命中（原版/Windows 侧可能写成
// GLOBAL.SAV 等大写名），都没有时返回规范小写名（写入时新建）。
// 读写共用同一解析结果，保证 writeUnchangedNative 的 SameFile 校验
// 不会因为大小写变体另建一个文件而误判"已被外部改动"。
func nativeSidecarPath(dir, name string) string {
	exact := filepath.Join(dir, name)
	if _, err := os.Stat(exact); err == nil {
		return exact
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return exact
	}
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(e.Name(), name) {
			return filepath.Join(dir, e.Name())
		}
	}
	return exact
}

// nativeGlobalFlagCount 是 global.sav 里 G/Z/M 的定长（Rust
// write_global_save 的 fixed_flag_cnt）：Gameexe 配了 GLOBAL_FLAG.CNT 就用
// 它；未配置时取三者最长并至少 1000，钳到 10000。未配置绝不能落回缺省
// 1000，否则 KMMC 这类 10000 项的存档会被截断。
func (s *Session) nativeGlobalFlagCount(g, z []int32, m []string) int {
	if s != nil && s.host != nil {
		if n, ok := s.host.flagCountInfo(true); ok {
			return n
		}
	}
	n := max(len(g), max(len(z), len(m)))
	if n < 1000 {
		n = 1000
	}
	if n > 10000 {
		n = 10000
	}
	return n
}

func padInt32ListCopy(in []int32, n int) []int32 {
	out := make([]int32, n)
	copy(out, in)
	return out
}

func padStringListCopy(in []string, n int) []string {
	out := make([]string, n)
	copy(out, in)
	return out
}

func readNativeSidecar(path string) ([]byte, os.FileInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	const limit = 64 << 20
	if stat.Size() > limit {
		return nil, nil, errors.New("native save exceeds size limit")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && len(data) > limit {
		err = errors.New("native save exceeds size limit")
	}
	return data, stat, err
}

// A game opened in another player may have changed a shared save since Open.
// Require the original file to still match before replacing the entire stream.
func writeUnchangedNative(path string, previous os.FileInfo, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".siglus-save-")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.Write(data)
	closeErr := temp.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	current, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist) && previous == nil:
	case err != nil:
		return err
	case previous == nil || !os.SameFile(current, previous) ||
		current.Size() != previous.Size() || current.ModTime() != previous.ModTime():
		return errors.New("native save changed after game opened")
	}
	return os.Rename(temp.Name(), path)
}
