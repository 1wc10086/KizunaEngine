package session

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// mediaMaterializer 把归档里的音频/影片写进缓存目录，
// 因为宿主（Flutter/SoLoud/MediaCodec）只能打开真实文件路径。
//
// 缓存键是内容哈希，查找键是剧本里的虚拟名：不同归档里的同名文件
// 不会互相覆盖，同一文件重复播放也只写一次。
type mediaMaterializer struct {
	dir   string
	mu    sync.Mutex
	paths map[string]string
}

// newMediaMaterializer 创建物化器。cacheDir 为空时退回临时目录。
func newMediaMaterializer(cacheDir, gameDir string) *mediaMaterializer {
	dir := filepath.Join(cacheDir, "onscripter-media")
	if strings.TrimSpace(cacheDir) == "" {
		dir = filepath.Join(os.TempDir(), "kizuna-onscripter-media")
	}
	return &mediaMaterializer{dir: dir, paths: make(map[string]string)}
}

// Materialize 原子写入一个媒体文件并返回稳定路径。
func (m *mediaMaterializer) Materialize(name string, data []byte) (string, error) {
	if m == nil || len(data) == 0 {
		return "", os.ErrInvalid
	}

	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	dst := filepath.Join(m.dir, hex.EncodeToString(sum[:16])+mediaExtension(name, data))
	if info, err := os.Stat(dst); err == nil && info.Size() == int64(len(data)) {
		m.remember(name, dst)
		return dst, nil
	}
	tmp, err := os.CreateTemp(m.dir, ".ons-*.tmp")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return "", err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return "", err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		if info, statErr := os.Stat(dst); statErr != nil || info.Size() != int64(len(data)) {
			os.Remove(tmpName)
			return "", err
		}
		os.Remove(tmpName)
	}
	m.remember(name, dst)
	return dst, nil
}

// cachedPath lets repeated playback snapshots reuse the same materialized
// file without reading the entire video from the archive again.
func (m *mediaMaterializer) cachedPath(name string) string {
	m.mu.Lock()
	path := m.paths[name]
	m.mu.Unlock()
	if path != "" {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

func (m *mediaMaterializer) remember(name, path string) {
	m.mu.Lock()
	if len(m.paths) > 512 {
		clear(m.paths)
	}
	m.paths[name] = path
	m.mu.Unlock()
}

// mediaExtension 从虚拟名取扩展名；没有合法扩展名时按内容嗅探。
func mediaExtension(name string, data []byte) string {
	ext := strings.ToLower(filepath.Ext(strings.ReplaceAll(name, "\\", "/")))
	switch ext {
	case ".mp3", ".ogg", ".wav", ".m4a", ".flac", ".opus", ".mid", ".midi",
		".mpg", ".mpeg", ".mp4", ".avi", ".webm", ".mkv", ".wmv":
		return ext
	}
	// Some scripts use numeric extensions for MPEG-1 program streams.
	if bytes.HasPrefix(data, []byte{0x00, 0x00, 0x01, 0xba}) {
		return ".mpg"
	}
	return ".bin"
}
