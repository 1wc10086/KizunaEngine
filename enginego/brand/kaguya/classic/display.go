package classic

import (
	"encoding/json"
	"os"
	"path/filepath"

	"kizuna/enginego/core"
)

// 旧版程序以固定字号绘字，窗口遮罩来自图集或固定混合系数。用户的
// 阅读偏好属于播放器，与剧情、解锁和原作 env.ini 的版本无关。
type displayOptions struct {
	Font    int `json:"fontPercent"`
	Opacity int `json:"windowPercent"`
}

func (s *Session) loadDisplay(cache string) {
	// 只接受 app_paths.dart 约定的私有目录层级。独立调用者传来的任意
	// 临时目录不代表其父目录也属于应用，不能向上遍历后直接写文件。
	root := filepath.Clean(cache)
	if !filepath.IsAbs(root) || filepath.Base(root) != "kizuna" || filepath.Base(filepath.Dir(root)) != "cache" {
		return
	}
	dir := filepath.Dir(filepath.Dir(root))
	if filepath.Base(dir) != "kizuna" {
		return
	}
	s.displayFile = filepath.Join(dir, "kaguya-display.json")
	st, err := os.Lstat(s.displayFile)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 1024 {
		return
	}
	b, err := os.ReadFile(s.displayFile)
	var v displayOptions
	if err == nil && json.Unmarshal(b, &v) == nil && v.Font >= 70 && v.Font <= 140 && v.Opacity >= 0 && v.Opacity <= 100 {
		s.font, s.transparency = v.Font, 100-v.Opacity
	}
}
func (s *Session) storeDisplay(p playback) error {
	if s.displayFile == "" || p.font == s.font && p.transparency == s.transparency {
		return nil
	}
	b, err := json.Marshal(displayOptions{p.font, 100 - p.transparency})
	if err != nil {
		return err
	}
	return core.AtomicWrite(s.displayFile, b)
}
