package vfs

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/brand/minori/format"
)

// fileNameOf 复刻 Rust Path::file_name 在 Unix 上的语义。
//
// 空串、"/"、"." 与 ".." 没有文件名；结尾斜杠被忽略。
// 反斜杠在 Unix 上不是分隔符，保持原样。
func fileNameOf(name string) (string, bool) {
	if name == "" {
		return "", false
	}
	trimmed := strings.TrimRight(name, "/")
	if trimmed == "" {
		return "", false
	}
	base := trimmed
	if slash := strings.LastIndexByte(trimmed, '/'); slash >= 0 {
		base = trimmed[slash+1:]
	}
	if base == "." || base == ".." {
		return "", false
	}
	return base, true
}

// fileStemOf 复刻 Rust Path::file_stem。
func fileStemOf(name string) (string, bool) {
	base, ok := fileNameOf(name)
	if !ok {
		return "", false
	}
	if dot := strings.LastIndexByte(base, '.'); dot > 0 {
		return base[:dot], true
	}
	return base, true
}

// extensionOf 复刻 Rust Path::extension。
//
// 第二个返回值对应 Option：".foo" 与前导点隐藏文件没有扩展名，
// 而 "foo." 的扩展名是空串。
func extensionOf(name string) (string, bool) {
	base, ok := fileNameOf(name)
	if !ok {
		return "", false
	}
	dot := strings.LastIndexByte(base, '.')
	if dot <= 0 {
		return "", false
	}
	return base[dot+1:], true
}

// MovieSourceKind 是影片来源的类别。
type MovieSourceKind uint8

const (
	// MovieSourceFile 是直接可读的文件（override 或游戏目录）。
	MovieSourceFile MovieSourceKind = iota
	// MovieSourceArchive 是 PAZ 里的影片条目，必须物化后才能播放。
	MovieSourceArchive
	// MovieSourceUnavailable 表示平台不支持该来源。
	MovieSourceUnavailable
)

// MovieSource 是影片的逻辑来源。
//
// 平台播放器只接受文件路径，所以封包来源要通过 Materialize 解包到缓存目录；
// 本包不做视频解码。
type MovieSource struct {
	Kind   MovieSourceKind
	Path   string
	Name   string
	XorKey byte
	Reason string
}

// Materialize 返回可直接播放的文件路径。
//
// 封包来源写到调用方给出的 cacheDir（通常是 core.GameCacheDir）下的 movies 目录，
// 文件名为“基名-封包长度-修改时间.扩展名”。同一封包版本第二次调用直接命中缓存。
// 临时文件写完后原子改名，避免播放器读到半截影片。
func (m MovieSource) Materialize(cacheDir string) (string, error) {
	switch m.Kind {
	case MovieSourceFile:
		return m.Path, nil
	case MovieSourceUnavailable:
		return "", fmt.Errorf("movie source unavailable on this platform: %s", m.Reason)
	case MovieSourceArchive:
	default:
		return "", fmt.Errorf("movie source unavailable on this platform: %s", m.Reason)
	}
	info, err := os.Stat(m.Path)
	if err != nil {
		return "", fmt.Errorf("stat %s: %v", m.Path, err)
	}
	modified := uint64(0)
	if stamp := info.ModTime().UnixNano(); stamp > 0 {
		modified = uint64(stamp)
	}
	if cacheDir == "" {
		return "", fmt.Errorf("物化影片需要 cacheDir")
	}
	cacheRoot := filepath.Join(cacheDir, "movies")
	if err := os.MkdirAll(cacheRoot, 0o755); err != nil {
		return "", fmt.Errorf("create %s: %v", cacheRoot, err)
	}
	safeName, ok := fileNameOf(m.Name)
	if !ok {
		return "", fmt.Errorf("invalid movie name %q", m.Name)
	}
	stem, ok := fileStemOf(safeName)
	if !ok || stem == "" {
		stem = "movie"
	}
	extension, ok := extensionOf(safeName)
	if !ok {
		extension = "avi"
	}
	output := filepath.Join(cacheRoot,
		fmt.Sprintf("%s-%x-%x.%s", stem, uint64(info.Size()), modified, extension))
	if info, err := os.Stat(output); err == nil && !info.IsDir() {
		return output, nil
	}
	archive, err := format.OpenAuto(m.Path, 9, true)
	if err != nil {
		return "", fmt.Errorf("open movie archive: %v", err)
	}
	defer archive.Close()
	bytes, err := archive.Read(safeName)
	if err != nil {
		return "", fmt.Errorf("read movie %s: %v", safeName, err)
	}
	temporary, err := os.CreateTemp(cacheRoot, filepath.Base(output)+".tmp-")
	if err != nil {
		return "", fmt.Errorf("write %s: %v", output, err)
	}
	temporaryPath := temporary.Name()
	cleanup := func() {
		temporary.Close()
		os.Remove(temporaryPath)
	}
	if _, err := temporary.Write(bytes); err != nil {
		cleanup()
		return "", fmt.Errorf("write %s: %v", temporaryPath, err)
	}
	if err := temporary.Close(); err != nil {
		os.Remove(temporaryPath)
		return "", fmt.Errorf("write %s: %v", temporaryPath, err)
	}
	if err := os.Rename(temporaryPath, output); err != nil {
		if info, statErr := os.Stat(output); statErr == nil && !info.IsDir() {
			os.Remove(temporaryPath)
			return output, nil
		}
		os.Remove(temporaryPath)
		return "", fmt.Errorf("publish %s: %v", output, err)
	}
	return output, nil
}

// MovieSource 解析影片名对应的来源。
//
// 优先级：override 里的转码 mp4 → override 原文件 → 游戏目录的 movie/ 与根目录
// → 编号/汉化影片补丁包（高优先级优先）→ 基础 mov.paz。
func (v *Vfs) MovieSource(name string) MovieSource {
	safeName := name
	if base, ok := fileNameOf(name); ok {
		safeName = base
	}
	mp4Name := ""
	if stem, ok := fileStemOf(safeName); ok && !strings.EqualFold(safeName, "mp4") {
		mp4Name = stem + ".mp4"
	}
	if mp4Name != "" {
		if path, ok := v.overridePath("mov", mp4Name); ok {
			return MovieSource{Kind: MovieSourceFile, Path: path}
		}
	}
	if path, ok := v.overridePath("mov", safeName); ok {
		return MovieSource{Kind: MovieSourceFile, Path: path}
	}
	candidates := make([]string, 0, 4)
	if mp4Name != "" {
		candidates = append(candidates, filepath.Join(v.root, "movie", mp4Name), filepath.Join(v.root, mp4Name))
	}
	candidates = append(candidates, filepath.Join(v.root, "movie", safeName), filepath.Join(v.root, safeName))
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return MovieSource{Kind: MovieSourceFile, Path: candidate}
		}
	}
	for i := len(v.movieLayers) - 1; i >= 0; i-- {
		layer := v.movieLayers[i]
		archive, err := format.OpenAuto(layer, 9, true)
		if err != nil {
			continue
		}
		if archive.Find(safeName) != nil {
			xorKey := archive.XorKey
			archive.Close()
			return MovieSource{Kind: MovieSourceArchive, Path: layer, Name: asciiLower(safeName), XorKey: xorKey}
		}
		archive.Close()
	}
	return MovieSource{
		Kind:   MovieSourceArchive,
		Path:   filepath.Join(v.root, "mov.paz"),
		Name:   asciiLower(safeName),
		XorKey: v.xorKey,
	}
}

// MovieSubtitle 读取影片字幕。
//
// 中文时优先 zh-CN.ass，其次 ass；顺序是 override → 游戏目录 →
// MYS 汉化包 → sys/scr 汉化 PAZ。日文时只找 ja.ass。
// 单个字幕文件限制 4 MiB，避免损坏文件占满内存。
func (v *Vfs) MovieSubtitle(movieName string) ([]byte, bool) {
	const maxSubtitleBytes = 4 * 1024 * 1024
	safeName := movieName
	if base, ok := fileNameOf(movieName); ok {
		safeName = base
	}
	stem, ok := fileStemOf(safeName)
	if !ok {
		return nil, false
	}
	readBounded := func(path string) ([]byte, bool) {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxSubtitleBytes {
			return nil, false
		}
		bytes, err := os.ReadFile(path)
		if err != nil {
			return nil, false
		}
		return bytes, true
	}
	assName := stem + ".ass"
	if v.chinese {
		zhName := stem + ".zh-CN.ass"
		if bytes, ok := v.readOverride("mov", zhName); ok {
			return bytes, true
		}
		if bytes, ok := v.readOverride("mov", assName); ok {
			return bytes, true
		}
		for _, candidate := range []string{
			filepath.Join(v.root, "movie", zhName),
			filepath.Join(v.root, zhName),
			filepath.Join(v.root, "movie", assName),
			filepath.Join(v.root, assName),
		} {
			if bytes, ok := readBounded(candidate); ok {
				return bytes, true
			}
		}
		if v.localization != nil && v.localization.Contains(assName) {
			bytes, found, err := v.localization.Read(assName)
			if err == nil && found && len(bytes) <= maxSubtitleBytes {
				return bytes, true
			}
		}
		for _, group := range []string{"sys", "scr"} {
			if archive := v.translationFor(group, assName); archive != nil {
				if entry := archive.Find(assName); entry != nil {
					if bytes, err := archive.Read(entry.Name); err == nil {
						return bytes, true
					}
				}
			}
		}
	} else {
		jaName := stem + ".ja.ass"
		if bytes, ok := v.readOverride("mov", jaName); ok {
			return bytes, true
		}
		for _, candidate := range []string{
			filepath.Join(v.root, "movie", jaName),
			filepath.Join(v.root, jaName),
		} {
			if bytes, ok := readBounded(candidate); ok {
				return bytes, true
			}
		}
	}
	return nil, false
}
