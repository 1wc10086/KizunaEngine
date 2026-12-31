package vfs

import (
	"archive/zip"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"kizuna/enginego/brand/minori/format"
)

// maxLocalizationContainer 是静态元数据容器的上限（16 MiB）。
const maxLocalizationContainer = 16 * 1024 * 1024

// LocalizationMount 是只读的 MYS 汉化数据挂载。
//
// MYS 是数据；可选的 PE 包装器只提供静态目录元数据，
// 不加载补丁里的任何可执行代码。
type LocalizationMount struct {
	archive *format.MysArchive
}

// DiscoverLocalization 在游戏目录里发现并验证 MYS 汉化包。
//
// 搜索规则与参考实现一致：根目录的 .mys 是数据包，根目录及一层子目录里的
// .exe/.zip 是可能携带 MoleBox 目录元数据的包装器。找到多个 MYS 时无法自动
// 选择，直接报错而不是猜。
//
// 返回 (nil, nil) 表示没有发现 MYS。
func DiscoverLocalization(root string, scripts []string) (*LocalizationMount, error) {
	type pendingDir struct {
		path  string
		depth int
	}
	dirs := []pendingDir{{path: root}}
	var packages, containers, zips []string
	seen := 0
	for len(dirs) > 0 {
		dir := dirs[len(dirs)-1]
		dirs = dirs[:len(dirs)-1]
		items, err := os.ReadDir(dir.path)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			seen++
			if seen > 4096 {
				return nil, fmt.Errorf("汉化元数据目录搜索超过 4096 项")
			}
			if item.Type()&os.ModeSymlink != 0 {
				continue
			}
			info, err := item.Info()
			if err != nil {
				return nil, err
			}
			if item.IsDir() && dir.depth < 1 {
				dirs = append(dirs, pendingDir{path: filepath.Join(dir.path, item.Name()), depth: dir.depth + 1})
			}
			if item.IsDir() {
				continue
			}
			path := filepath.Join(dir.path, item.Name())
			switch asciiLower(filepath.Ext(path)) {
			case ".mys":
				if dir.depth == 0 {
					packages = append(packages, path)
				}
			case ".exe":
				if info.Size() <= maxLocalizationContainer {
					containers = append(containers, path)
				}
			case ".zip":
				zips = append(zips, path)
			}
		}
	}
	if len(packages) == 0 {
		return nil, nil
	}
	if len(packages) != 1 {
		return nil, fmt.Errorf("发现多个 MYS 汉化包，无法自动选择")
	}
	packagePath := packages[0]
	name := filepath.Base(packagePath)
	if !utf8.ValidString(name) {
		return nil, fmt.Errorf("MYS 文件名无法表示为 UTF-8")
	}
	tryOpen := func(container []byte) (*LocalizationMount, error) {
		key, err := format.RecoverPackageKey(container, name)
		if err != nil {
			return nil, err
		}
		archive, err := format.OpenMys(packagePath, key.Seed, key.Substitution)
		if err != nil {
			return nil, err
		}
		success := false
		defer func() {
			if !success {
				archive.Close()
			}
		}()
		belongs := false
		for _, script := range scripts {
			if archive.Contains(script) {
				belongs = true
				break
			}
		}
		if !belongs {
			return nil, fmt.Errorf("MYS 不包含当前 PAZ 中的脚本")
		}
		// 立即验证全部汉化脚本：损坏的补丁块必须在 auto/zh-CN 静默回退日文之前暴露。
		for _, script := range scripts {
			if _, _, err := archive.Read(script); err != nil {
				return nil, err
			}
		}
		success = true
		return &LocalizationMount{archive: archive}, nil
	}
	lastError := "未发现对应的静态补丁元数据容器"
	sort.Strings(containers)
	for _, path := range containers {
		bytes, err := os.ReadFile(path)
		if err != nil {
			lastError = err.Error()
			continue
		}
		mount, err := tryOpen(bytes)
		if err == nil {
			return mount, nil
		}
		lastError = err.Error()
	}
	sort.Strings(zips)
	for _, path := range zips {
		mount, err := localizationFromZip(path, tryOpen)
		if err != nil {
			lastError = err.Error()
			continue
		}
		if mount != nil {
			return mount, nil
		}
	}
	return nil, fmt.Errorf("发现 MYS 汉化包但无法验证，已停止而未回退日文：%s", lastError)
}

// localizationFromZip 从 ZIP 备份里读取有界的 .exe 成员并尝试打开 MYS。
func localizationFromZip(path string, open func([]byte) (*LocalizationMount, error)) (*LocalizationMount, error) {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	if len(reader.File) > 4096 {
		return nil, fmt.Errorf("汉化 ZIP 项目数超过边界")
	}
	var lastError error
	for _, member := range reader.File {
		if !strings.HasSuffix(asciiLower(member.Name), ".exe") ||
			member.UncompressedSize64 > maxLocalizationContainer {
			continue
		}
		stream, err := member.Open()
		if err != nil {
			return nil, err
		}
		bytes, readErr := io.ReadAll(io.LimitReader(stream, maxLocalizationContainer+1))
		stream.Close()
		if readErr != nil {
			return nil, readErr
		}
		if len(bytes) > maxLocalizationContainer {
			return nil, fmt.Errorf("汉化 ZIP 元数据超过边界")
		}
		mount, err := open(bytes)
		if err == nil {
			return mount, nil
		}
		lastError = err
	}
	if lastError != nil {
		return nil, lastError
	}
	return nil, nil
}

// Contains 报告 MYS 里是否有这个成员。
func (m *LocalizationMount) Contains(name string) bool {
	if m == nil || m.archive == nil {
		return false
	}
	return m.archive.Contains(name)
}

// Read 读取一个 MYS 成员。
func (m *LocalizationMount) Read(name string) ([]byte, bool, error) {
	if m == nil || m.archive == nil {
		return nil, false, fmt.Errorf("MYS 未挂载")
	}
	return m.archive.Read(name)
}

// Close 释放 MYS 文件句柄。
func (m *LocalizationMount) Close() error {
	if m == nil || m.archive == nil {
		return nil
	}
	return m.archive.Close()
}

// SpeakerPatch 是中文 PAZ 补丁使用的静态姓名表：
// 键是原版 CP932 token，值是对应的 GBK 译名。
type SpeakerPatch struct {
	names map[string]string
}

// OpenSpeakerPatch 读取 name.acr；文件不存在时返回 (nil, nil)。
func OpenSpeakerPatch(path string) (*SpeakerPatch, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	bytes, err := io.ReadAll(io.LimitReader(file, 1024*1024+1))
	if err != nil {
		return nil, err
	}
	if len(bytes) > 1024*1024 {
		return nil, fmt.Errorf("ACR 姓名表过大")
	}
	patch, err := parseSpeakerPatch(bytes)
	if err != nil {
		return nil, err
	}
	return patch, nil
}

// acrField 读取 ACR 的小端 u32。
func acrField(bytes []byte, at int) uint32 {
	return binary.LittleEndian.Uint32(bytes[at : at+4])
}

// parseSpeakerPatch 解析 name.acr。
//
// 布局：16 字节头（记录数、数据长度两次），随后每条 20 字节记录，
// 记录里两个 (偏移, 长度) 分别指向 CP932 原文与 GBK 译名。
// 所有偏移都在读取前做范围校验，损坏的文件不能触发 panic 或越界读。
func parseSpeakerPatch(bytes []byte) (*SpeakerPatch, error) {
	const header = 16
	const record = 20
	if len(bytes) < header {
		return nil, fmt.Errorf("ACR 姓名表缺少头部")
	}
	count := int(acrField(bytes, 0))
	end := header + min(count, 4096)*record
	if count > 4096 || end > len(bytes) {
		return nil, fmt.Errorf("ACR 姓名表索引越界")
	}
	if int(acrField(bytes, 8)) != len(bytes)-header || int(acrField(bytes, 12)) != len(bytes)-header {
		return nil, fmt.Errorf("ACR 姓名表长度无效")
	}
	stringAt := func(entry []byte, at int) ([]byte, error) {
		start := int(acrField(entry, at))
		size := int(acrField(entry, at+4))
		if start < end || size < 1 || size > 256 || start > len(bytes) || size > len(bytes)-start {
			return nil, fmt.Errorf("ACR 姓名表字符串无效")
		}
		return bytes[start : start+size], nil
	}
	names := make(map[string]string)
	for at := header; at < end; at += record {
		entry := bytes[at : at+record]
		sourceBytes, err := stringAt(entry, 4)
		if err != nil {
			return nil, err
		}
		targetBytes, err := stringAt(entry, 12)
		if err != nil {
			return nil, err
		}
		source, sourceOK := decodeShiftJISStrict(sourceBytes)
		if !sourceOK {
			return nil, fmt.Errorf("ACR 原版姓名编码无效")
		}
		target, targetOK := decodeGBKStrict(targetBytes)
		if !targetOK {
			return nil, fmt.Errorf("ACR 汉化姓名编码无效")
		}
		if acrPrefix(source) != acrPrefix(target) ||
			strings.ContainsFunc(source, unicode.IsControl) ||
			strings.ContainsFunc(target, unicode.IsControl) {
			return nil, fmt.Errorf("ACR 姓名表控制标记无效")
		}
		if previous, ok := names[source]; ok && previous != target {
			return nil, fmt.Errorf("ACR 姓名表存在冲突译名")
		}
		names[source] = target
	}
	return &SpeakerPatch{names: names}, nil
}

// acrPrefix 返回首个 @/# 控制标记；没有时返回 0。
func acrPrefix(text string) rune {
	for _, r := range text {
		if r == '@' || r == '#' {
			return r
		}
		return 0
	}
	return 0
}

// Apply 把姓名表应用到脚本的消息说话人。
func (p *SpeakerPatch) Apply(ir *format.ScriptIR) {
	if p == nil || ir == nil {
		return
	}
	for i := range ir.Nodes {
		node := &ir.Nodes[i]
		if node.Kind.Tag != format.NodeKindMessage || node.Kind.Message == nil {
			continue
		}
		message := node.Kind.Message
		if message.Speaker == nil {
			continue
		}
		name, ok := p.names[message.Speaker.Token()]
		if !ok {
			continue
		}
		start := 0
		if message.Speaker.Sep != nil {
			start = 1
		}
		if start <= len(name) {
			message.Speaker.Text = name[start:]
		}
	}
}

// panelHide 是原程序隐藏对话框的原生命令。
const panelHide = ".panel 0"

// attachedPanelHide 找到粘在消息正文末尾的 ".panel 0"。
func attachedPanelHide(node *format.Node) (text *string, no uint32, ok bool) {
	if node.Kind.Tag != format.NodeKindMessage || node.Kind.Message == nil {
		return nil, 0, false
	}
	message := node.Kind.Message
	if len(message.Body) == 0 {
		return nil, 0, false
	}
	last := &message.Body[len(message.Body)-1]
	if last.Tag != format.BodyText || !strings.HasSuffix(last.Text, panelHide) {
		return nil, 0, false
	}
	return &last.Text, message.No, true
}

// isPanelHide 判断节点是否是 `.panel 0`。
func isPanelHide(node *format.Node) bool {
	if node.Kind.Tag != format.NodeKindPanel || node.Kind.Panel == nil {
		return false
	}
	args := node.Kind.Panel.Args
	return len(args) == 1 && args[0].Tag == format.ArgInt && args[0].Int == 0
}

// RestorePanelLines 修复汉化脚本丢失的换行。
//
// 译文可能把原版单独一行的 `.panel 0` 粘到台词末尾。只有未修改的原脚本
// 在同一条消息号后确实有该命令、而汉化脚本没有单独的命令行时才拆开，
// 避免把本来就在正文里的 ".panel 0" 误当成命令。
func RestorePanelLines(ir *format.ScriptIR, original func() *format.ScriptIR) {
	if ir == nil {
		return
	}
	found := false
	for i := range ir.Nodes {
		if _, _, ok := attachedPanelHide(&ir.Nodes[i]); ok {
			found = true
			break
		}
	}
	if !found {
		return
	}
	reference := original()
	if reference == nil {
		return
	}
	originalHides := make(map[uint32]struct{})
	for i := 0; i+1 < len(reference.Nodes); i++ {
		if reference.Nodes[i].Kind.Tag != format.NodeKindMessage {
			continue
		}
		message := reference.Nodes[i].Kind.Message
		if message != nil && isPanelHide(&reference.Nodes[i+1]) {
			originalHides[message.No] = struct{}{}
		}
	}
	nodes := ir.Nodes
	output := make([]format.Node, 0, len(nodes)+4)
	for i := 0; i < len(nodes); i++ {
		node := nodes[i]
		restored := false
		if text, no, ok := attachedPanelHide(&node); ok {
			if _, hit := originalHides[no]; hit {
				nextIsHide := i+1 < len(nodes) && isPanelHide(&nodes[i+1])
				if !nextIsHide {
					*text = (*text)[:len(*text)-len(panelHide)]
					restored = true
				}
			}
		}
		node.Line = uint32(len(output) + 1)
		output = append(output, node)
		if restored {
			line := uint32(len(output) + 1)
			output = append(output, format.Node{
				Line: line,
				Kind: format.NodeKind{
					Tag:   format.NodeKindPanel,
					Panel: &format.Panel{Args: []format.Arg{{Tag: format.ArgInt, Int: 0}}},
				},
			})
		}
	}
	ir.Nodes = output
}
