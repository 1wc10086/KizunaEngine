// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/resource"
	"kizuna/enginego/core"
)

// loadToneCurve 按 Rust find_tonecurve_path 定位表文件：Gameexe 的
// TONECURVE_FILE 先相对游戏根、再相对根下 dat/ 子目录（解析时做大小写
// 折叠）。找不到或解析失败返回 nil，之后所有 no 都按无曲线处理——
// 原版对缺表是静默不着色，不把缺文件升级成启动失败。
func loadToneCurve(gameDir string, config *format.GameexeConfig) *format.ToneCurve {
	if config == nil {
		return nil
	}
	rel, ok := config.GetUnquoted("TONECURVE_FILE")
	if !ok {
		return nil
	}
	rel = strings.TrimSpace(strings.ReplaceAll(rel, "\\", "/"))
	if rel == "" {
		return nil
	}
	var file string
	if path.IsAbs(rel) {
		file = rel
	} else {
		file = resource.CaseFile(gameDir, rel)
		if file == "" {
			file = resource.CaseFile(gameDir, path.Join("dat", rel))
		}
	}
	if file == "" {
		return nil
	}
	raw, err := readToneFile(file)
	if err != nil {
		core.Logf("siglus: TONECURVE_FILE %q: %v", rel, err)
		return nil
	}
	table, err := format.ParseToneCurve(raw)
	if err != nil {
		core.Logf("siglus: TONECURVE_FILE %q: %v", rel, err)
		return nil
	}
	return table
}

var errToneFileSize = errors.New("siglus: tonecurve file has unsupported size")

func readToneFile(name string) ([]byte, error) {
	f, err := os.Open(filepath.Clean(name))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	// 整表上限：256 行 × (64+768) + 头 ≈ 220KB，再宽松十倍留给未来发行版。
	if info.Size() <= 0 || info.Size() > 4<<20 {
		return nil, errToneFileSize
	}
	data := make([]byte, info.Size())
	if _, err := f.ReadAt(data, 0); err != nil {
		return nil, err
	}
	return data, nil
}

// splitToneSuffix 复刻 Rust split_create_pct_file_name_like_cpp：文件名第一个
// '?' 把资源名与曲线号切开（资源名永远只取 '?' 前段），后缀按 C str_to_int
// 语义解析（可选符号 + 连续数字前缀，尾随字符不作废），解析出 >0 才算曲线号。
func splitToneSuffix(name string) (string, int32) {
	base, suffix, found := strings.Cut(name, "?")
	if !found {
		return name, -1
	}
	no := parseToneSuffix(suffix)
	if no <= 0 {
		return base, -1
	}
	return base, int32(no)
}

func parseToneSuffix(s string) int64 {
	i := 0
	sign := int64(1)
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		if s[i] == '-' {
			sign = -1
		}
		i++
	}
	if i >= len(s) || s[i] < '0' || s[i] > '9' {
		return 0
	}
	var n int64
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		if n > (1<<62)/10 {
			n = 1 << 62
			break
		}
		n = n*10 + int64(s[i]-'0')
		i++
	}
	return n * sign
}

// 派生图的缓存与烘焙在 bake.go（色调曲线与逐像素效果共用一次烘焙，
// 保证 mono_y 在曲线之前算出——见 bakePixels）。
