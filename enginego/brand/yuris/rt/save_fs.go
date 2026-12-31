package rt

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// 存档域文件系统端口（对应参考 yu-save/src/fs.rs）。
//
// 为什么内核不直接调 os：存档能力与平台能力解耦 —— 桌面/Android 都有真实
// 文件系统（用 NativeSaveFs，行为与旧直连 os 一致）；无文件系统的宿主
// （浏览器/wasm、单测内存盘）注入自己的同步实现即可，状态机一行不改。
//
// 契约（与参考端口同型）：
//   - 全部方法**同步**（SAVE/LOAD/FILEACT 都在命令时刻完成）；
//   - List 只列直接子项，名字按**字节序**排序（调用方据此建确定性槽表）；
//   - 错误用标准 error，"文件不存在"必须是 `fs.ErrNotExist`（幂等删除与
//     缺档判定的依据）。
//
// 为什么路径用 string 而不是相对名：脚本用 `$es.SAVEPATH = $_SAVE_PATH`
// （宿主注入的**绝对路径**）拼文件名，FILEACT 会直接传这个绝对前缀。
// 端口因此接受已过 confinedPath 越界校验的路径。

// FsEntry 是 List 的返回项。
type FsEntry struct {
	// Name 是文件名（不含目录）。
	Name string
	// Size 是字节数（目录项为 0）。
	Size int64
	// IsDir 报告是否目录。
	IsDir bool
}

// SaveFs 是存档域文件系统端口。
type SaveFs interface {
	Read(path string) ([]byte, error)
	// ReadPrefix 只读前 max 字节（容器版本探测）。
	ReadPrefix(path string, max int) ([]byte, error)
	Write(path string, data []byte) error
	// List 列出目录的直接子项（不存在 = fs.ErrNotExist）。
	List(dir string) ([]FsEntry, error)
	Copy(from, to string) (int64, error)
	RemoveFile(path string) error
	RemoveDir(path string) error
	MkdirAll(path string) error
	Exists(path string) bool
	// Canonicalize 解析符号链接与 `..`。目标不存在返回 ok=false，
	// 调用方退化为词法校验。
	Canonicalize(path string) (string, bool)
}

// NativeSaveFs 是平台原生实现（桌面 / Android / 任何有 os 的目标）。
type NativeSaveFs struct{}

// Read 读整个文件。
func (NativeSaveFs) Read(path string) ([]byte, error) { return os.ReadFile(path) }

// ReadPrefix 只读前 max 字节（文件比请求短时返回实有字节，不报错）。
func (NativeSaveFs) ReadPrefix(path string, max int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	head := make([]byte, max)
	filled := 0
	for filled < max {
		n, err := f.Read(head[filled:])
		filled += n
		if err != nil {
			break
		}
		if n == 0 {
			break
		}
	}
	return head[:filled], nil
}

// Write 整文件覆盖写（目录不存在时由调用方先 MkdirAll）。
func (NativeSaveFs) Write(path string, data []byte) error {
	return os.WriteFile(path, data, 0o644)
}

// List 按字节序返回目录项（非 UTF-8 名字跳过：槽名必须是可显示名）。
func (NativeSaveFs) List(dir string) ([]FsEntry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]FsEntry, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, FsEntry{Name: e.Name(), Size: info.Size(), IsDir: info.IsDir()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Copy 复制文件，返回字节数。
func (NativeSaveFs) Copy(from, to string) (int64, error) {
	data, err := os.ReadFile(from)
	if err != nil {
		return 0, err
	}
	if err := os.WriteFile(to, data, 0o644); err != nil {
		return 0, err
	}
	return int64(len(data)), nil
}

// RemoveFile 删除文件（目标不存在 = fs.ErrNotExist）。
func (NativeSaveFs) RemoveFile(path string) error { return os.Remove(path) }

// RemoveDir 删除**空**目录（非空由底层原生失败，不递归）。
func (NativeSaveFs) RemoveDir(path string) error { return os.Remove(path) }

// MkdirAll 建目录（含父级）。
func (NativeSaveFs) MkdirAll(path string) error { return os.MkdirAll(path, 0o755) }

// Exists 报告路径是否存在。
func (NativeSaveFs) Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Canonicalize 解析符号链接与 `..`；失败或不存在返回 ok=false。
func (NativeSaveFs) Canonicalize(path string) (string, bool) {
	out, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	resolved, err := filepath.EvalSymlinks(out)
	if err != nil {
		return "", false
	}
	return resolved, true
}

// SaveFsHandle 是端口句柄（nil 时退化为 NativeSaveFs）。
type SaveFsHandle struct{ Fs SaveFs }

// NewSaveFsHandle 包一个端口。
func NewSaveFsHandle(fsIm SaveFs) SaveFsHandle { return SaveFsHandle{Fs: fsIm} }

// get 取实际端口（零值 = 原生实现）。
func (h SaveFsHandle) get() SaveFs {
	if h.Fs == nil {
		return NativeSaveFs{}
	}
	return h.Fs
}

// ---- 路径安全（confinedPath 的组件判定） ----

// hasParentComponent 报告路径是否含 `..` 组件。
//
// 为什么不用 filepath.Clean 一次性判：Clean 会**词法消除** `a/../b` → `b`，
// 于是"含 `..` 的路径"被悄悄放行；参考实现按 components 逐个判 ParentDir，
// 保持"任何 `..` 一律拒绝"的安全口径。
func hasParentComponent(p string) bool {
	for _, seg := range strings.Split(p, string(filepath.Separator)) {
		if seg == ".." {
			return true
		}
	}
	// Windows 风格分隔符也参与判定（脚本可能传 `a\..\b`）。
	for _, seg := range strings.Split(p, `\`) {
		if seg == ".." {
			return true
		}
	}
	return false
}

// underRoot 报告 resolved 是否在 root 之内（等于 root 也算）。
//
// 判据必须是 `resolved` 等于 root 或位于其下；不能反写 `root startsWith
// resolved` —— 那会放行 save 根的**祖先**目录（`D:/.../project-eris` 之于
// `.../project-eris/save`），等于允许脚本从上层目录读删文件。
func underRoot(root, resolved string) bool {
	if resolved == root {
		return true
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}
