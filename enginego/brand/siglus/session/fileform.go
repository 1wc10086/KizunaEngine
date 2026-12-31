// SPDX-License-Identifier: MPL-2.0

package session

// GLOBAL.FILE 表单（对应 Rust runtime/forms/file.rs）。
//
// LOAD_TXT 把文本文件按行读进某个 STRLIST（目标由第 2 个参数的元素引用
// 或非负整数键指出），成功推 1、失败推 0；PRELOAD_OMV 读取影片开头，
// 预热宿主文件缓存，恒推 0。

import (
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/japanese"

	"kizuna/enginego/brand/siglus/resource"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

// findLooseFile 在游戏根与各 append 根下按大小写不敏感解析相对路径。
// rel 用正斜杠；命中返回实际盘上路径，找不到返回空串。
func (s *Session) findLooseFile(rel string) string {
	if s == nil {
		return ""
	}
	rel = strings.ReplaceAll(rel, "\\", "/")
	if filepath.IsAbs(rel) {
		if info, err := os.Stat(rel); err == nil && info.Mode().IsRegular() {
			return rel
		}
		return ""
	}
	roots := make([]string, 0, len(s.assetRoots)+1)
	if s.root != "" {
		roots = append(roots, s.root)
	}
	roots = append(roots, s.assetRoots...)
	for _, root := range roots {
		if root == "" {
			continue
		}
		if found := resource.CaseFile(root, rel); found != "" {
			return found
		}
	}
	return ""
}

// Resolve each base with and without .txt before moving on to the next. Text
// lookup uses the active append only, unlike sprite and audio lookup.
func (s *Session) resolveTextFilePath(raw string) string {
	rel := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	if rel == "" {
		return ""
	}
	hasExt := path.Ext(rel) != ""
	if filepath.IsAbs(rel) {
		if found := s.findLooseFile(rel); found != "" || hasExt {
			return found
		}
		return s.findLooseFile(rel + ".txt")
	}
	for _, cand := range []string{rel, "dat/" + rel, "save/" + rel, "savedata/" + rel, s.appendDir + "/" + rel} {
		if found := resource.CaseFile(s.root, cand); found != "" {
			return found
		}
		if !hasExt {
			if found := resource.CaseFile(s.root, cand+".txt"); found != "" {
				return found
			}
		}
	}
	return ""
}

// decodeLooseText 复刻 Rust decode_text：UTF-8/UTF-16 BOM、合法 UTF-8，
// 其余按 Shift-JIS。
func decodeLooseText(raw []byte) string {
	switch {
	case len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF:
		return string(raw[3:])
	case len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE:
		return decodeUTF16LE(raw[2:])
	case len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF:
		return decodeUTF16BE(raw[2:])
	case utf8.Valid(raw):
		return string(raw)
	default:
		decoded, err := japanese.ShiftJIS.NewDecoder().Bytes(raw)
		if err != nil {
			return string(raw)
		}
		return string(decoded)
	}
}

func decodeUTF16LE(raw []byte) string {
	units := make([]uint16, 0, len(raw)/2)
	for i := 0; i+1 < len(raw); i += 2 {
		units = append(units, uint16(raw[i])|uint16(raw[i+1])<<8)
	}
	return string(utf16.Decode(units))
}

func decodeUTF16BE(raw []byte) string {
	units := make([]uint16, 0, len(raw)/2)
	for i := 0; i+1 < len(raw); i += 2 {
		units = append(units, uint16(raw[i])<<8|uint16(raw[i+1]))
	}
	return string(utf16.Decode(units))
}

func splitLooseLines(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return strings.Split(text, "\n")
}

// strListKeyFromValue 从 LOAD_TXT 的目标参数取 STRLIST 键：元素引用取
// 链头，非负整数直接作键（与 Rust strlist_key_from_value 一致）。
func strListKeyFromValue(v vm.Value) (uint32, bool) {
	u := v.Unwrap()
	if u.Kind == vm.VInt && u.N >= 0 {
		return uint32(u.N), true
	}
	if u.Kind == vm.VElement && len(u.Elm) > 0 {
		return uint32(normalizeChainHead(u.Elm)), true
	}
	return 0, false
}

func (h *hostBridge) handleLoadTxt(args []vm.Value) {
	fileName := stringArg(args, 0)
	if len(args) < 2 {
		h.StackPush(vm.IntValue(0))
		return
	}
	targetKey, ok := strListKeyFromValue(args[1])
	if !ok || fileName == "" {
		h.StackPush(vm.IntValue(0))
		return
	}
	filePath := h.s.resolveTextFilePath(fileName)
	if filePath == "" {
		core.Logf("siglus: FILE.LOAD_TXT missing file %q", fileName)
		h.StackPush(vm.IntValue(0))
		return
	}
	raw, err := os.ReadFile(filePath)
	if err != nil {
		core.Logf("siglus: FILE.LOAD_TXT read %s: %v", filePath, err)
		h.StackPush(vm.IntValue(0))
		return
	}
	lines := splitLooseLines(decodeLooseText(raw))
	if h.forms.strLists == nil {
		h.forms.strLists = make(map[uint32][]string, 4)
	}
	h.forms.strLists[targetKey] = lines
	h.StackPush(vm.IntValue(1))
}

func (h *hostBridge) preloadOmv(name string) {
	if name == "" || h.s == nil {
		return
	}
	rel := strings.ReplaceAll(name, "\\", "/")
	ext := path.Ext(rel)
	if ext != "" && !strings.EqualFold(ext, ".omv") {
		return
	}
	var filePath string
	if filepath.IsAbs(rel) {
		if ext != "" {
			filePath = h.s.findLooseFile(rel)
		}
	} else {
		if ext != "" && strings.Contains(rel, "/") {
			filePath = resource.CaseFile(h.s.root, rel)
		}
		if ext == "" {
			rel += ".omv"
		}
		if filePath == "" {
			for _, root := range h.s.assetRoots {
				if filePath = resource.CaseFile(root, path.Join("mov", rel)); filePath != "" {
					break
				}
			}
		}
	}
	if filePath == "" {
		core.Logf("siglus: FILE.PRELOAD_OMV missing file %q", name)
		return
	}
	file, err := os.Open(filePath)
	if err != nil {
		core.Logf("siglus: FILE.PRELOAD_OMV open %q: %v", filePath, err)
		return
	}
	defer file.Close()
	if _, err := io.CopyN(io.Discard, file, 1<<20); err != nil && err != io.EOF {
		core.Logf("siglus: FILE.PRELOAD_OMV read %q: %v", filePath, err)
	}
}

// fileCommand 处理 GLOBAL.FILE（chain[0]=ELM_GLOBAL_FILE）。
func (h *hostBridge) fileCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if !h.ensureForms() {
		return false
	}
	chain = stripFMGlobalChain(chain)
	if len(chain) < 2 {
		return false
	}
	switch chain[1] {
	case vm.ELM_FILE_LOAD_TXT:
		h.handleLoadTxt(args)
	case vm.ELM_FILE_PRELOAD_OMV:
		h.preloadOmv(stringArg(args, 0))
		h.StackPush(vm.IntValue(0))
	default:
		return false
	}
	return true
}
