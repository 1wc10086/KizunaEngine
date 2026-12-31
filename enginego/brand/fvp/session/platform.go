// 宿主媒体物化：音频/影片在 .bin 包内时，宿主播放器只能播真实文件，故解包到
// cacheDir/fvp-audio|fvp-movie/<md5(rel)>/ 后给绝对路径（仿 reallive 的 PrepareAudio 思路）。
// 松散文件优先直接用游戏目录下的绝对路径，不进缓存。
package session

import (
	"crypto/md5"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// materialize 把 VFS 相对路径解析为宿主可播的绝对文件路径；无缓存目录且包内时返回错误。
func (s *Session) materialize(rel, sub string) (string, error) {
	if s.world == nil || s.world.VFS == nil {
		return "", errors.New("fvp: vfs unavailable")
	}
	if cached, ok := s.matCache[rel]; ok {
		return cached, nil
	}
	vfs := s.world.VFS
	if local, ok := vfs.LoosePath(rel); ok {
		abs, err := filepath.Abs(local)
		if err != nil {
			return "", err
		}
		s.matCache[rel] = abs
		return abs, nil
	}
	if s.gameCache == "" {
		return "", errors.New("fvp: media is packed and no cache dir configured")
	}
	sum := md5.Sum([]byte(rel))
	key := hex.EncodeToString(sum[:])
	dir := filepath.Join(s.gameCache, sub, key)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dest := filepath.Join(dir, safeBase(rel))
	if st, err := os.Stat(dest); err != nil || st.IsDir() || st.Size() == 0 {
		if err := s.writeMediaCache(rel, dest); err != nil {
			return "", err
		}
	}
	s.matCache[rel] = dest
	return dest, nil
}

// Stream directly from the archive. Using a unique temporary file prevents
// two sessions from treating a partially extracted movie as a cache hit.
func (s *Session) writeMediaCache(rel, dest string) error {
	reader, _, err := s.world.VFS.OpenStream(rel)
	if err != nil {
		return err
	}
	defer reader.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".media-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, copyErr := io.Copy(tmp, reader)
	closeErr := tmp.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), dest)
}

// safeBase 取文件名并剥掉路径分隔符与非法字符（rel 可能是包内逻辑名）。
func safeBase(rel string) string {
	base := rel
	if i := strings.LastIndexAny(base, "/\\"); i >= 0 {
		base = base[i+1:]
	}
	base = strings.ReplaceAll(base, "..", "_")
	if base == "" {
		base = "file"
	}
	return base
}
