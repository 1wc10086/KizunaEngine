package engine

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"kizuna/enginego/brand/minori/vm"
)

// SnapshotMagic 是宿主槽位存档的容器前缀。
//
// 它不是原版 .sav：原版存档由 format.ReadSaveFile 处理，槽位目录里若同时
// 有原版 edenNNNN.sav，会话会优先导入它。这个容器只保存 Go VM 的完整
// SaveState（含 backlog、globals、system）以及舞台额外键，读档时能冷启动恢复。
const (
	SnapshotMagic   = "KZMINORI1"
	SnapshotVersion = 1
	maxSnapshotSize = 64 << 20
)

// Snapshot 是一个槽位里保存的完整运行时状态。
type Snapshot struct {
	Version int `json:"version"`
	// VM 是脚本指针、变量、等待状态与 backlog。
	VM vm.SaveState `json:"vm"`
	// System 是舞台写回脚本系统的附加键（tr_Mask、host_NamedLayers 等）。
	// 与 VM.System 合并时 System 优先。
	System map[string]string `json:"system,omitempty"`
	// Audio 是循环音频的恢复表（bgm_Filename、se1_Filename...）。
	Audio map[string]string `json:"audio,omitempty"`
	// Progress 是本槽位对应的全局进度快照，便于回滚；正常通关仍以 system.dat 为准。
	Progress map[string]string `json:"progress,omitempty"`
}

// EncodeSnapshot 把快照编码成带魔数的 zlib 流。
func EncodeSnapshot(s Snapshot) ([]byte, error) {
	if s.Version == 0 {
		s.Version = SnapshotVersion
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	var body bytes.Buffer
	zw := zlib.NewWriter(&body)
	if _, err := zw.Write(raw); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(SnapshotMagic)+body.Len())
	out = append(out, SnapshotMagic...)
	out = append(out, body.Bytes()...)
	return out, nil
}

// DecodeSnapshot 解析 EncodeSnapshot 的产物。
func DecodeSnapshot(data []byte) (Snapshot, error) {
	var out Snapshot
	if len(data) < len(SnapshotMagic) || string(data[:len(SnapshotMagic)]) != SnapshotMagic {
		return out, errors.New("minori snapshot: bad magic")
	}
	zr, err := zlib.NewReader(bytes.NewReader(data[len(SnapshotMagic):]))
	if err != nil {
		return out, fmt.Errorf("minori snapshot: zlib: %w", err)
	}
	defer zr.Close()
	raw, err := io.ReadAll(io.LimitReader(zr, maxSnapshotSize+1))
	if err != nil {
		return out, fmt.Errorf("minori snapshot: read: %w", err)
	}
	if len(raw) > maxSnapshotSize {
		return out, errors.New("minori snapshot: too large")
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("minori snapshot: json: %w", err)
	}
	if out.Version != SnapshotVersion {
		return out, fmt.Errorf("minori snapshot: unsupported version %d", out.Version)
	}
	return out, nil
}

// MergeSystem 返回 VM 的 system 表与舞台额外键合并后的结果。
//
// 存读档时舞台键（tr_Mask、host_NamedLayers、host_ActiveChars）必须写进同一张
// 变量表，原版存档就是这样做的；拆成两份会让 Scene::rebuild_from_system
// 读不到。
func (s Snapshot) MergeSystem() map[string]string {
	out := make(map[string]string, len(s.VM.System)+len(s.System))
	for k, v := range s.VM.System {
		out[k] = v
	}
	for k, v := range s.System {
		out[k] = v
	}
	return out
}
