package gallery

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// CgSeenFileName 是 CG 解锁集在存档目录里的文件名。
const CgSeenFileName = "cgseen.tsv"

// CgSeen 对应参考实现的 CgSeen 解锁集：写入与查询统一按 ASCII 小写比较。
// 零值可用，Seen 为 nil 时等价于空集。
type CgSeen struct {
	Seen map[string]struct{}
}

// NewCgSeen 创建空解锁集。
func NewCgSeen() *CgSeen {
	return &CgSeen{Seen: map[string]struct{}{}}
}

// CgSeenFromBytes 解析以换行分隔的名字表，空行与首尾空白忽略。
// 与参考实现一致，这里保留原始大小写；只有 Insert/Contains 才折叠小写。
func CgSeenFromBytes(data []byte) *CgSeen {
	seen := &CgSeen{Seen: map[string]struct{}{}}
	text := strings.ToValidUTF8(string(data), "\uFFFD")
	for _, line := range strings.Split(text, "\n") {
		name := strings.TrimSpace(line)
		if name != "" {
			seen.Seen[name] = struct{}{}
		}
	}
	return seen
}

// ToBytes 按字典序输出名字，每行一个并带结尾换行，保证写盘结果稳定。
func (c *CgSeen) ToBytes() []byte {
	if c == nil {
		return nil
	}
	names := make([]string, 0, len(c.Seen))
	for name := range c.Seen {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]byte, 0, len(names)*8)
	for _, name := range names {
		out = append(out, name...)
		out = append(out, '\n')
	}
	return out
}

// Contains 查询名字，先折叠为 ASCII 小写。
func (c *CgSeen) Contains(name string) bool {
	if c == nil {
		return false
	}
	_, ok := c.Seen[asciiLower(name)]
	return ok
}

// Insert 记录名字，保存为 ASCII 小写。
func (c *CgSeen) Insert(name string) {
	if c.Seen == nil {
		c.Seen = map[string]struct{}{}
	}
	c.Seen[asciiLower(name)] = struct{}{}
}

// ApplyPairs 展开 CG_UNLOCK_PAIRS：看过前者就解锁后者。
func (c *CgSeen) ApplyPairs() {
	for _, pair := range CgUnlockPairs {
		if c.Contains(pair[0]) && !c.Contains(pair[1]) {
			c.Insert(pair[1])
		}
	}
}

// Len 返回已解锁条目数。
func (c *CgSeen) Len() int {
	if c == nil {
		return 0
	}
	return len(c.Seen)
}

// CgSeenPath 是存档目录下的 cgseen.tsv 路径。
func CgSeenPath(saveDir string) string {
	return filepath.Join(saveDir, CgSeenFileName)
}

// LoadCgSeen 读取解锁集；文件不存在或读取失败时返回空集，与参考实现一致。
func LoadCgSeen(path string) *CgSeen {
	data, err := os.ReadFile(path)
	if err != nil {
		return &CgSeen{}
	}
	return CgSeenFromBytes(data)
}

// PersistCgSeen 写入解锁集并创建父目录；错误交给宿主的持久化层记录。
func PersistCgSeen(path string, seen *CgSeen) error {
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, seen.ToBytes(), 0o644)
}
