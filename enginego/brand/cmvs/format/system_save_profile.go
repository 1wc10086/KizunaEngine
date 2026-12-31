// 本文件对应 Rust format/system_save/profile.rs：显式用户目录存储策略，
// 独立于原版 CMVS 的“覆盖游戏内文件”做法。
//
// 实现范围：
//   - external_directory / game_directory 的路径校验（必须真实目录、不得解析进只读游戏根）
//   - .cmvs-system.lock 目录锁、临时文件 staging 与原子 rename 提交
//   - ProfileSystemSave：主文件/备份/配置文件的读写策略（SystemSaveSink）
//
// 注意事项：
//   - 使用平台文件锁，进程退出时内核释放锁，空锁文件本身可以保留。
//   - Rust 的 Drop 负责清理未提交的临时文件；Go 没有析构，调用方必须 defer Discard()。
//   - Rust 的 Configuration 类型不在本模块移植范围，读写配置改为原始字节。
package format

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// profileTempID 对应 Rust profile.rs:13 的 TEMP_ID。
var profileTempID uint64

// profileRegularFile 对应 Rust regular_file：
// 必须是普通文件；符号链接/目录报错；不存在返回 false。
func profileRegularFile(path string) (bool, error) {
	meta, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if meta.Mode().IsRegular() {
		return true, nil
	}
	return false, errors.New("profile entries must be regular files, not links or directories")
}

// profilePathStartsWith 对应 Rust Path::starts_with 的组件级比较。
func profilePathStartsWith(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// profileExternalDirectory 对应 Rust external_directory：
// 找到最近的已存在祖先、规范化、拼回缺失段，最后确保解析结果不在只读游戏根内。
func profileExternalDirectory(path, gameRoot string) (string, error) {
	root, err := filepath.EvalSymlinks(gameRoot)
	if err != nil {
		return "", err
	}
	ancestor := path
	var missing []string
	for {
		if _, err := os.Stat(ancestor); err == nil {
			break
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		name := filepath.Base(ancestor)
		if name == "." || name == string(filepath.Separator) || name == ancestor {
			return "", errors.New("profile path needs an existing ancestor")
		}
		missing = append(missing, name)
		parent := filepath.Dir(ancestor)
		if parent == "" {
			parent = "."
		}
		ancestor = parent
	}
	resolved, err := filepath.EvalSymlinks(ancestor)
	if err != nil {
		return "", err
	}
	for i := len(missing) - 1; i >= 0; i-- {
		resolved = filepath.Join(resolved, missing[i])
	}
	if profilePathStartsWith(resolved, root) {
		return "", errors.New("user data directory must be outside the read-only game root")
	}
	if err := os.MkdirAll(resolved, 0o755); err != nil {
		return "", err
	}
	resolved, err = filepath.EvalSymlinks(resolved)
	if err != nil {
		return "", err
	}
	if profilePathStartsWith(resolved, root) {
		return "", errors.New("user data directory resolves inside the read-only game root")
	}
	return resolved, nil
}

// ProfileLock 是 .cmvs-system.lock 的独占持有。
//
// ProfileLock 持有用户目录的独占锁，防止两个会话同时更新配置与存档。
type ProfileLock struct {
	file *os.File
}

func profileLockDirectory(directory string) (*ProfileLock, error) {
	lockPath := filepath.Join(directory, ".cmvs-system.lock")
	if exists, err := profileRegularFile(lockPath); err != nil {
		return nil, err
	} else if exists {
		if info, err := os.Stat(lockPath); err == nil && info.Size() != 0 {
			return nil, errors.New("profile lock file must be empty")
		}
	}
	file, err := acquireProfileLock(lockPath)
	if err != nil {
		return nil, fmt.Errorf("cannot lock user data directory: %w", err)
	}
	return &ProfileLock{file: file}, nil
}

func (l *ProfileLock) Release() {
	if l == nil || l.file == nil {
		return
	}
	releaseProfileLock(l.file)
	l.file = nil
}

// StagedFile 对应 Rust StagedFile：临时文件在 Commit 前可被 Discard 删除。
type StagedFile struct {
	path      string
	committed bool
}

// Path 返回临时文件路径。
func (s *StagedFile) Path() string { return s.path }

// Commit 对应 Rust StagedFile::commit：rename 到目标即视为已提交。
func (s *StagedFile) Commit(target string) error {
	if err := os.Rename(s.path, target); err != nil {
		return err
	}
	s.committed = true
	return nil
}

// Discard 对应 Rust Drop：未提交时删除临时文件（调用方用 defer 调用）。
func (s *StagedFile) Discard() {
	if s != nil && !s.committed {
		_ = os.Remove(s.path)
	}
}

// ProfileSystemSave 对应 Rust ProfileSystemSave（profile.rs:84-89）：
// 一个会话独占目录锁；directory 已规范化。
type ProfileSystemSave struct {
	directory string
	css0      *PersistentStarts
	lock      *ProfileLock
}

// OpenProfileSystemSave 对应 Rust ProfileSystemSave::open_with_fs。
func OpenProfileSystemSave(directory, gameRoot string) (*ProfileSystemSave, error) {
	dir, err := profileExternalDirectory(directory, gameRoot)
	if err != nil {
		return nil, err
	}
	return profileOpenDirectory(dir, false)
}

// OpenProfileSystemSaveGameSavedata 对应 Rust open_game_savedata_with_fs：
// 显式选择游戏自己的 savedata 目录；其它游戏文件仍只读，符号链接不得重定向写入资源。
func OpenProfileSystemSaveGameSavedata(gameRoot string) (*ProfileSystemSave, error) {
	return profileGameDirectory(gameRoot, false)
}

// OpenProfileForRestore 对应 Rust ProfileSystemSave::open_for_restore：
// local=true 先尝试游戏内 savedata，遇到权限/只读错误再回退到外部目录。
func OpenProfileForRestore(directory, gameRoot string, local bool) (*ProfileSystemSave, error) {
	if local {
		profile, err := profileGameDirectory(gameRoot, true)
		if err == nil {
			return profile, nil
		}
		if !errors.Is(err, fs.ErrPermission) &&
			!strings.Contains(strings.ToLower(err.Error()), "read-only") {
			return nil, err
		}
	}
	dir, err := profileExternalDirectory(directory, gameRoot)
	if err != nil {
		return nil, err
	}
	return profileOpenDirectory(dir, true)
}

func profileGameDirectory(gameRoot string, repair bool) (*ProfileSystemSave, error) {
	root, err := filepath.EvalSymlinks(gameRoot)
	if err != nil {
		return nil, err
	}
	directory := filepath.Join(root, "savedata")
	if err := os.MkdirAll(directory, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	meta, err := os.Lstat(directory)
	if err != nil {
		return nil, err
	}
	if !meta.IsDir() || meta.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("savedata must be a real directory")
	}
	directory, err = filepath.EvalSymlinks(directory)
	if err != nil {
		return nil, err
	}
	if filepath.Dir(directory) != root {
		return nil, errors.New("savedata resolves outside the game directory")
	}
	profile, err := profileOpenDirectory(directory, repair)
	if err != nil {
		return nil, err
	}
	// 仅打开已有锁不足以证明该目录能创建/原子替换存档：真正 stage 一次空文件。
	staged, err := profile.Stage(nil)
	if err != nil {
		profile.Close()
		return nil, err
	}
	staged.Discard()
	return profile, nil
}

// LockProfileForExport 对应 Rust lock_for_export_with_fs：
// 校验是目录后加锁，不解析存档内容。
func LockProfileForExport(directory string) (*ProfileLock, error) {
	meta, err := os.Lstat(directory)
	if err != nil {
		return nil, err
	}
	if !meta.IsDir() {
		return nil, errors.New("expected a save directory")
	}
	return profileLockDirectory(directory)
}

func profileOpenDirectory(directory string, repair bool) (*ProfileSystemSave, error) {
	lock, err := profileLockDirectory(directory)
	if err != nil {
		return nil, err
	}
	profile := &ProfileSystemSave{directory: directory, lock: lock}
	primary, err := profileRegularFile(profile.Path())
	if err != nil {
		profile.Close()
		return nil, err
	}
	backup, err := profileRegularFile(profile.BackupPath())
	if err != nil {
		profile.Close()
		return nil, err
	}
	if !repair && !primary && backup {
		profile.Close()
		return nil, errors.New("profile system.dat is missing but system.bak exists; restore the backup explicitly")
	}
	return profile, nil
}

// Close 对应 Rust 的 Drop：释放目录锁。
func (p *ProfileSystemSave) Close() {
	if p == nil {
		return
	}
	p.lock.Release()
	p.lock = nil
}

// Directory 对应 Rust ProfileSystemSave::directory。
func (p *ProfileSystemSave) Directory() string { return p.directory }

// IsCSS0 对应 Rust ProfileSystemSave::is_css0。
func (p *ProfileSystemSave) IsCSS0() bool { return p.css0 != nil }

// SetCSS0 对应 Rust ProfileSystemSave::set_css0：
// 首次启用 CSS0 时校验 save000.dat/save000.bak（bak 存在而主档缺失时报错）。
func (p *ProfileSystemSave) SetCSS0(starts *PersistentStarts) error {
	first := p.css0 == nil && starts != nil
	p.css0 = starts
	if first {
		primary, err := profileRegularFile(p.Path())
		if err != nil {
			return err
		}
		backup, err := profileRegularFile(p.BackupPath())
		if err != nil {
			return err
		}
		if !primary && backup {
			return errors.New("profile save000.dat is missing but save000.bak exists; restore the backup explicitly")
		}
	}
	return nil
}

// Path 对应 Rust ProfileSystemSave::path。
func (p *ProfileSystemSave) Path() string {
	if p.css0 != nil {
		return filepath.Join(p.directory, "save000.dat")
	}
	return filepath.Join(p.directory, "system.dat")
}

// BackupPath 对应 Rust ProfileSystemSave::backup_path。
func (p *ProfileSystemSave) BackupPath() string {
	if p.css0 != nil {
		return filepath.Join(p.directory, "save000.bak")
	}
	return filepath.Join(p.directory, "system.bak")
}

func (p *ProfileSystemSave) configNames() (string, string) {
	if p.css0 != nil {
		return "cvns.cfg", "cvns.cfg.bak"
	}
	return "cmvs.cfg", "cmvs.cfg.bak"
}

// ReadConfiguration 对应 Rust read_configuration：主档缺失但备份存在时报错；
// 返回 (bytes, found, err)。Rust 返回 Configuration，这里因未移植该类型而返回原始字节。
func (p *ProfileSystemSave) ReadConfiguration() ([]byte, bool, error) {
	name, bak := p.configNames()
	path := filepath.Join(p.directory, name)
	primary, err := profileRegularFile(path)
	if err != nil {
		return nil, false, err
	}
	backup, err := profileRegularFile(filepath.Join(p.directory, bak))
	if err != nil {
		return nil, false, err
	}
	if !primary && backup {
		return nil, false, fmt.Errorf("profile %s is missing but its backup exists; restore explicitly", name)
	}
	if !primary {
		return nil, false, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false, err
	}
	return raw, true, nil
}

// WriteConfiguration 对应 Rust write_configuration：
// 先把旧配置提交为 .bak，再原子提交新配置。
func (p *ProfileSystemSave) WriteConfiguration(raw []byte) error {
	name, bak := p.configNames()
	path := filepath.Join(p.directory, name)
	backup := filepath.Join(p.directory, bak)
	if _, err := profileRegularFile(backup); err != nil {
		return err
	}
	previous, hasPrevious, err := p.ReadConfiguration()
	if err != nil {
		return err
	}
	staged, err := p.Stage(raw)
	if err != nil {
		return err
	}
	if hasPrevious {
		prevStaged, err := p.Stage(previous)
		if err != nil {
			staged.Discard()
			return err
		}
		if err := prevStaged.Commit(backup); err != nil {
			staged.Discard()
			return err
		}
	}
	return staged.Commit(path)
}

// Stage 对应 Rust ProfileSystemSave::stage：在目录内独占创建临时文件并 sync。
func (p *ProfileSystemSave) Stage(raw []byte) (*StagedFile, error) {
	for attempt := 0; attempt < 100; attempt++ {
		id := atomic.AddUint64(&profileTempID, 1) - 1
		path := filepath.Join(p.directory, fmt.Sprintf(".cmvs-system-%d-%d.tmp", os.Getpid(), id))
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			if errors.Is(err, fs.ErrExist) {
				continue
			}
			return nil, err
		}
		staged := &StagedFile{path: path}
		_, writeErr := file.Write(raw)
		syncErr := file.Sync()
		closeErr := file.Close()
		if writeErr != nil {
			staged.Discard()
			return nil, writeErr
		}
		if syncErr != nil {
			staged.Discard()
			return nil, syncErr
		}
		if closeErr != nil {
			staged.Discard()
			return nil, closeErr
		}
		return staged, nil
	}
	return nil, errors.New("cannot allocate a new profile staging file")
}

// Write 对应 Rust impl SystemSaveSink for ProfileSystemSave（profile.rs:319-359）：
// 先完整校验新旧存档，再备份旧档、原子替换主档。
func (p *ProfileSystemSave) Write(raw []byte) error {
	primary := p.Path()
	backup := p.BackupPath()
	var previous []byte
	hasPrevious := false
	if p.css0 != nil {
		if _, err := DecodeCss0Save(raw, *p.css0); err != nil {
			return err
		}
		if exists, err := profileRegularFile(primary); err != nil {
			return err
		} else if exists {
			prev, ok, err := NewFileSystemSaveCSS0(primary).Read()
			if err != nil {
				return err
			}
			if !ok {
				return errors.New("profile save000.dat disappeared")
			}
			if _, err := DecodeCss0Save(prev, *p.css0); err != nil {
				return err
			}
			previous, hasPrevious = prev, true
		}
	} else {
		incoming, err := DecodeCss1Save(raw)
		if err != nil {
			return err
		}
		if exists, err := profileRegularFile(primary); err != nil {
			return err
		} else if exists {
			prev, ok, err := NewFileSystemSave(primary).Read()
			if err != nil {
				return err
			}
			if !ok {
				return errors.New("profile system.dat disappeared")
			}
			prevSave, err := DecodeCss1Save(prev)
			if err != nil {
				return err
			}
			if prevSave.layout.GameID != 0 && prevSave.layout.GameID != incoming.layout.GameID {
				return errors.New("profile CSS1 game identifier mismatch")
			}
			previous, hasPrevious = prev, true
		}
	}
	if _, err := profileRegularFile(backup); err != nil {
		return err
	}
	staged, err := p.Stage(raw)
	if err != nil {
		return err
	}
	if hasPrevious {
		prevStaged, err := p.Stage(previous)
		if err != nil {
			staged.Discard()
			return err
		}
		if err := prevStaged.Commit(backup); err != nil {
			staged.Discard()
			return err
		}
	}
	// 备份之后唯一可能失败的步骤是主档 rename；成功即提交新状态。
	return staged.Commit(primary)
}
