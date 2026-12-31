package rt

import (
	"path/filepath"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// SaveStore 是**按 DNO 直接读写整槽**的便捷门面（对应旧内核的 SaveStore）。
//
// 为什么保留：宿主协议层与既有会话字段仍引用这个类型；它现在是
// SaveState + 容器层的薄封装 —— 不再自己维护块缓存，也不再走
// "data%05d.sd" 命名（官方槽名是 save%05d.sd，由 format.SaveFileName 产生）。
//
// 与 SaveState 的分工：SaveState 是**脚本命令的预约状态机**（跨命令累积 +
// 版本/压缩层学习）；SaveStore 是"读一个槽、写一个槽"的一次性门面，
// 用于协议层/工具路径，不参与脚本 SAVE/LOAD 的预约表。
type SaveStore struct {
	root  string
	codec format.Codec
}

// NewSaveStore 建存档门面。root 是存档目录（绝对路径）。
func NewSaveStore(root string, codec format.Codec) *SaveStore {
	return &SaveStore{root: root, codec: codec}
}

// Root 返回存档目录。
func (s *SaveStore) Root() string { return s.root }

// SavePath 返回 .sd 文件的绝对路径（官方命名：save%05d.sd，DNO 即槽号）。
func (s *SaveStore) SavePath(dno uint32) string {
	return filepath.Join(s.root, format.SaveFileName(dno))
}

// Exists 报告存档是否存在。
func (s *SaveStore) Exists(dno uint32) bool {
	return NewSaveState(s.root, false).Fs().get().Exists(s.SavePath(dno))
}

// Load 读取并解析一个 .sd（容器层解析，不解释块内语义）。
func (s *SaveStore) Load(dno uint32) (*format.YssdSave, diag.Diag) {
	data, err := NewSaveState(s.root, false).Fs().get().Read(s.SavePath(dno))
	if err != nil {
		return nil, diag.WithDetail(diag.AtData(diag.Fatal(diag.CodeSaveIO, diag.BoundaryDomain),
			s.SavePath(dno), 0), "%v", err)
	}
	save, d := format.ParseYssd(data, s.SavePath(dno))
	if d.Code != "" {
		return nil, d
	}
	return &save, diag.Diag{}
}

// SaveSlot 把一个变量值写成整槽（块类型 0，DNO = dno）。
//
// 版本按容器自身（不存在则按压缩层默认）；写盘档案的 var_id 策略仍由
// ProfileFor 决定（0.479 会写 0），与脚本路径一致。
func (s *SaveStore) SaveSlot(dno uint32, varID uint16, value format.YssdValue) diag.Diag {
	state := NewSaveState(s.root, true)
	var version uint32
	if head, err := state.Fs().get().ReadPrefix(s.SavePath(dno), 8); err == nil {
		if v, ok := ContainerVersionOf(head); ok {
			version = v
		}
	}
	if version == 0 {
		// 旧实现的"按工程 codec 推版本"是错的（文本编码与块压缩层无关）；
		// 这里按块压缩层的现代默认值兜底（0.495 SDK = 0x1E0）。
		version = defaultCodecVersion(BlockCodecOf(s.codec))
	}
	block := SaveBlock{Dno: dno, BType: SaveBlockTypeVar, VarID: varID}
	// 值已经是官方 YssdValue 形态：直接按其 ty/dims/data 还原成快照再编码，
	// 避免"官方值 → 快照 → 官方值"的类型歧义。
	block.Snap = snapshotOfYssdValue(value)
	body, skipped, d := blockBodyFor(block, version, BlockCodecOf(s.codec))
	if skipped {
		return d
	}
	if d2 := state.Fs().get().MkdirAll(s.root); d2 != nil {
		return diag.WithDetail(diag.Recoverable(diag.CodeSaveIO, diag.BoundaryPlatform), "%v", d2)
	}
	w := format.NewYssdWriter(version)
	w.SetBlock(dno, body)
	if err := state.Fs().get().Write(s.SavePath(dno), w.Build()); err != nil {
		return diag.WithDetail(diag.Recoverable(diag.CodeSaveIO, diag.BoundaryPlatform), "%v", err)
	}
	return diag.Diag{}
}

// LoadSlot 读一个变量块（块类型 0）的值。
func (s *SaveStore) LoadSlot(dno uint32) (format.YssdValue, diag.Diag) {
	save, d := s.Load(dno)
	if d.Code != "" {
		return format.YssdValue{}, d
	}
	entry := save.Entry(dno)
	if entry == nil {
		return format.YssdValue{}, diag.WithDetail(diag.AtData(
			diag.Fatal(diag.CodeSaveCorrupt, diag.BoundaryDomain), s.SavePath(dno), 0),
			"DNO %d 不在存档里", dno)
	}
	raw, d := entry.Decompress(s.SavePath(dno))
	if d.Code != "" {
		return format.YssdValue{}, d
	}
	return format.ParseYssdValue(raw, s.SavePath(dno), dno)
}

// Slots 列出存档槽位（官方 280 槽）。
func (s *SaveStore) Slots() []SaveSlotInfo {
	out := make([]SaveSlotInfo, 0, 16)
	for dno := uint32(1); dno <= 280; dno++ {
		if !s.Exists(dno) {
			continue
		}
		info := SaveSlotInfo{Index: dno, Exists: true}
		if save, d := s.Load(dno); d.Code == "" && len(save.Entries) > 0 {
			info.VarCount = len(save.Entries)
		}
		out = append(out, info)
	}
	return out
}

// SaveSlotInfo 是一个槽位的可观测信息。
type SaveSlotInfo struct {
	Index    uint32
	Exists   bool
	VarCount int
}

// BlockCodecOf 把工程文本 codec 映射成块压缩层。
//
// 为什么需要：`format.Codec` 是文本编码（CP932/GBK/…），与块压缩层无关；
// 旧实现的 NewSaveStore 签名带着 codec，本移植保留签名但压缩层统一走
// zlib（0.495 SDK 形态），Snappy 由宿主 SetBlockCodec 显式指定。
func BlockCodecOf(format.Codec) format.BlockCodec { return format.BlockCodecZlib }

// defaultCodecVersion 是压缩层对应的容器版本兜底（0x1E0/0x1E1）。
func defaultCodecVersion(codec format.BlockCodec) uint32 { return codec.DefaultContainerVersion() }

// snapshotOfYssdValue 把官方值载荷还原成快照（类型由 ty 决定）。
func snapshotOfYssdValue(v format.YssdValue) VarSnapshot {
	ty := yssdElemOf(v.Ty.Code())
	dims := make([]int, len(v.Dims))
	for i, d := range v.Dims {
		dims[i] = int(d)
	}
	snap, _, d := decodeValuePayload(v.Bytes())
	if d.Code != "" {
		return VarSnapshot{Ty: ty, Dims: dims}
	}
	return snap
}
