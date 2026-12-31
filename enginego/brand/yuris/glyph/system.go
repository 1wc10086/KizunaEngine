package glyph

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// scanSystem 枚举系统字体目录一次（惰性，幂等）。
//
// 只扫系统目录，**不**扫游戏树（游戏字体由 LoadGame 单独加载）。
// 失败不致命：没有系统字体时返回 glyph.system_unavailable，让调用方决定
// 是报错还是继续用 embedded。
func (s *Source) scanSystem() error {
	s.systemOnce.Do(func() {
		var firstErr error
		for _, dir := range systemFontDirs() {
			if err := s.scanDir(dir); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		s.mu.Lock()
		if len(s.faces) == 0 && firstErr == nil {
			firstErr = errf(CodeSystemUnavailable, SeverityFatal, "no system font directory is readable")
		}
		s.systemLoaded = true
		s.systemErr = firstErr
		s.mu.Unlock()
	})
	return s.systemErr
}

// scanDir 递归扫一个字体目录（限深度，避免误入巨型目录树）。
func (s *Source) scanDir(root string) error {
	st, err := os.Stat(root)
	if err != nil || !st.IsDir() {
		return nil
	}
	var files []string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // 单个条目失败不影响整体
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		if isFontExt(d.Name()) {
			files = append(files, path)
		}
		return nil
	})
	sort.Strings(files) // 确定性：目录序不影响 face 顺序
	for _, p := range files {
		if s.maxFaces > 0 {
			s.mu.Lock()
			n := len(s.faces)
			s.mu.Unlock()
			if n >= s.maxFaces {
				break
			}
		}
		if err := s.loadPath(p, OriginSystem); err != nil {
			// 系统目录里坏文件/无权限很常见：跳过，不累积成错误。
			continue
		}
	}
	if len(files) > 0 {
		s.mu.Lock()
		s.rebuildIndexLocked()
		s.mu.Unlock()
	}
	return nil
}
