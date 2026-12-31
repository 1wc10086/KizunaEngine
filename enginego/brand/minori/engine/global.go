package engine

import (
	"errors"
	"os"
	"path/filepath"

	"kizuna/enginego/brand/minori/gallery"
	"kizuna/enginego/brand/minori/state"
)

// GlobalState 是一个游戏账号的跨周目状态：设置、已读表、CG 解锁集和进度。
//
// 这些数据不属于任何槽位，读档不应该覆盖它们；单独成类后，session 的
// Save/Load 只处理槽位快照，关闭或检查点时再统一落盘。
type GlobalState struct {
	SaveDir string

	Settings state.Settings
	Read     *state.ReadHistory
	Cg       *gallery.CgSeen
	Progress *ProgressStore
}

// LoadGlobalState 从存档目录恢复全部全局状态。
//
// 读取失败按原程序语义回退默认值并继续启动：缺一个已读表不应该让游戏打不开。
// 真正的写盘错误在 Save 时返回给调用方记录。
func LoadGlobalState(saveDir string) *GlobalState {
	if saveDir != "" {
		_ = os.MkdirAll(saveDir, 0o755)
	}
	settings := state.DefaultSettings()
	if saveDir != "" {
		settings = state.Load(filepath.Join(saveDir, "settings.tsv"))
	}
	var read *state.ReadHistory
	if saveDir != "" {
		read = state.LoadReadHistory(filepath.Join(saveDir, "readflags.bin"))
	} else {
		read = state.NewReadHistory()
	}
	var cg *gallery.CgSeen
	if saveDir != "" {
		cg = gallery.LoadCgSeen(gallery.CgSeenPath(saveDir))
	} else {
		cg = gallery.NewCgSeen()
	}
	cg.ApplyPairs()
	progress := NewProgressStore(state.NewFileStorage(saveDir), "system.dat")
	if err := progress.Load(); err != nil {
		// 损坏的 system.dat 不能拖垮启动；保留空表并让后续写盘重建它。
		progress = NewProgressStore(state.NewFileStorage(saveDir), "system.dat")
	}
	return &GlobalState{SaveDir: saveDir, Settings: settings, Read: read, Cg: cg, Progress: progress}
}

// SettingsPath 返回设置文件。
func (g *GlobalState) SettingsPath() string {
	return filepath.Join(g.SaveDir, "settings.tsv")
}

// ReadHistoryPath 返回已读表。
func (g *GlobalState) ReadHistoryPath() string {
	return filepath.Join(g.SaveDir, "readflags.bin")
}

// CgSeenPath 返回 CG 解锁集。
func (g *GlobalState) CgSeenPath() string { return gallery.CgSeenPath(g.SaveDir) }

// Seed 返回启动 VM 时要灌入的全局变量。
func (g *GlobalState) Seed() map[string]string { return g.Progress.Values() }

// Snapshot 抓一份读档/回滚用的全局快照。
func (g *GlobalState) Snapshot() (map[string]string, []byte, []byte) {
	return g.Progress.Values(), g.Read.ToBytes(), g.Cg.ToBytes()
}

// Restore 在读档时回滚进度、已读与解锁集合。
func (g *GlobalState) Restore(progress map[string]string, read, cg []byte) {
	g.Progress.Restore(progress)
	if read != nil {
		g.Read = state.NewReadHistoryFromBytes(read)
	}
	if cg != nil {
		g.Cg = gallery.CgSeenFromBytes(cg)
	}
}

// Save 落盘全部全局状态。
//
// force=false 时进度表仍受 5 秒节流；设置/已读/CG 只在确有改动时写，
// 但本类型不追踪每个字段的脏位，所以按调用方给的检查点频率整体写，
// 这是原版退出/存档检查点的粒度，不是每帧。
func (g *GlobalState) Save(force bool) error {
	if g == nil || g.SaveDir == "" {
		return nil
	}
	var errs []error
	g.Settings.Persist(g.SettingsPath())
	if err := os.WriteFile(g.ReadHistoryPath(), g.Read.ToBytes(), 0o644); err != nil {
		errs = append(errs, err)
	}
	if err := gallery.PersistCgSeen(g.CgSeenPath(), g.Cg); err != nil {
		errs = append(errs, err)
	}
	if err := g.Progress.Save(force); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
