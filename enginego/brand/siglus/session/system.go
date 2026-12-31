// SPDX-License-Identifier: MPL-2.0

package session

// SYSTEM 表单（chain[0]=ELM_GLOBAL_SYSTEM=92，chain[1]=ELM_SYSTEM_* 操作码），
// 对应 Rust runtime/forms/system.rs。
//
// MESSAGEBOX 家族是模态等待：命令时刻不压栈（beginPrompt 进入 waitModal，
// VM 挂起 DelayedRetForm），waiter.onDone 在 finishPrompt 时压入按钮结果。
// 按钮结果编码与 Rust 一致（0 起）：OK=0；OK,Cancel=0,1；YES,NO=0,1；
// YES,NO,Cancel=0,1,2。

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/siglus/resource"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

// systemMessageboxRecord 是 SYSTEM 消息框的历史记录（诊断用，存 extra）。
type systemMessageboxRecord struct {
	kind      int
	text      string
	debugOnly bool
}

func (h *hostBridge) systemCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if h == nil || h.forms == nil || len(chain) < 2 {
		return false
	}
	op := chain[1]

	switch op {
	case vm.ELM_SYSTEM_GET_CALENDAR:
		t := time.Now()
		vals := []int64{
			int64(t.Year()), int64(t.Month()), int64(t.Day()), int64(t.Weekday()),
			int64(t.Hour()), int64(t.Minute()), int64(t.Second()), int64(t.Nanosecond() / 1e6),
		}
		for i, a := range args {
			if i >= len(vals) {
				break
			}
			if elm, ok := a.AsElement(); ok {
				h.assignToChain(elm, vm.IntValue(vals[i]))
			}
		}
		return true
	case vm.ELM_SYSTEM_GET_UNIX_TIME:
		h.StackPush(vm.IntValue(time.Now().Unix()))
		return true
	case vm.ELM_SYSTEM_CHECK_ACTIVE:
		h.StackPush(vm.IntValue(boolInt64(h.forms.systemActive)))
		return true
	case vm.ELM_SYSTEM_CHECK_DEBUG_FLAG:
		h.StackPush(vm.IntValue(boolInt64(h.forms.systemDebug)))
		return true
	case vm.ELM_SYSTEM_GET_LANGUAGE:
		h.StackPush(vm.StrValue(h.forms.systemLanguage))
		return true
	case vm.ELM_SYSTEM_SHELL_OPEN_FILE:
		if path := h.gameFileToOpen(stringArg(args, 0)); path != "" {
			h.requestHost("file:" + path)
		}
		return true
	case vm.ELM_SYSTEM_SHELL_OPEN_WEB:
		url := stringArg(args, 0)
		core.Logf("siglus: SYSTEM.SHELL_OPEN_WEB %s", url)
		h.appendSystemDebugLog("shell_open_web:" + url)
		// url: 前缀由宿主打开系统浏览器（player_screen 的 hostRequest 分派同口径）。
		if url != "" {
			h.requestHost("url:" + url)
		}
		return true
	case vm.ELM_SYSTEM_CHECK_FILE_EXIST:
		base := ""
		if h.s != nil {
			base = h.s.root
		}
		h.StackPush(vm.IntValue(boolInt64(fileExistsUnder(base, stringArg(args, 0)))))
		return true
	case vm.ELM_SYSTEM_CHECK_FILE_EXIST_SAVE_DIR:
		base := ""
		if h.s != nil && h.s.root != "" {
			base = h.s.saveDir()
		}
		h.StackPush(vm.IntValue(boolInt64(fileExistsUnder(base, stringArg(args, 0)))))
		return true
	case vm.ELM_SYSTEM_CHECK_DUMMY_FILE_ONCE:
		if h.forms.dummyChecks == nil {
			h.forms.dummyChecks = make(map[string]bool, 4)
		}
		sig := fmt.Sprintf("%s:%d:%s", stringArg(args, 0), intArg(args, 1), stringArg(args, 2))
		h.forms.dummyChecks[sig] = true
		return true
	case vm.ELM_SYSTEM_CLEAR_DUMMY_FILE:
		clear(h.forms.dummyChecks)
		return true
	case vm.ELM_SYSTEM_MESSAGEBOX_OK, vm.ELM_SYSTEM_MESSAGEBOX_OKCANCEL,
		vm.ELM_SYSTEM_MESSAGEBOX_YESNO, vm.ELM_SYSTEM_MESSAGEBOX_YESNOCANCEL:
		return h.systemMessageBox(op, args, meta, false)
	case vm.ELM_SYSTEM_DEBUG_MESSAGEBOX_OK, vm.ELM_SYSTEM_DEBUG_MESSAGEBOX_OKCANCEL,
		vm.ELM_SYSTEM_DEBUG_MESSAGEBOX_YESNO, vm.ELM_SYSTEM_DEBUG_MESSAGEBOX_YESNOCANCEL:
		if !h.forms.systemDebug {
			h.StackPush(vm.IntValue(0))
			return true
		}
		return h.systemMessageBox(op, args, meta, true)
	case vm.ELM_SYSTEM_DEBUG_WRITE_LOG:
		if h.forms.systemDebug {
			text := ""
			if len(args) > 0 {
				if n, ok := args[0].AsI64(); ok {
					text = strconv.FormatInt(n, 10)
				} else {
					text = stringArg(args, 0)
				}
			}
			core.Logf("siglus: SYSTEM.DEBUG_WRITE_LOG: %s", text)
			h.appendSystemDebugLog(text)
		}
		return true
	case vm.ELM_SYSTEM_GET_SPEC_INFO_FOR_CHIHAYA_BENCH:
		h.StackPush(vm.StrValue(chihayaSpecInfo()))
		return true
	case vm.ELM_SYSTEM_OPEN_DIALOG_FOR_CHIHAYA_BENCH:
		// Rust 这是模态对话框（无返回值）；Go 复用 OK 模态占位，文本只做宿主展示。
		text := stringArg(args, 0)
		h.appendSystemDebugLog("chihaya_bench_dialog:" + text)
		h.beginPrompt(
			promptState{
				kind:    promptOK,
				title:   h.syscomTitle(),
				text:    text,
				buttons: []promptButton{{Label: "OK", Value: 0}},
			},
			promptWaiter{kind: promptOK, returns: false},
		)
		return true
	}

	// 其余 SYSTEM 操作走通用属性存储兜底（92 号表单）。
	h.storeOrPushProp(uint32(vm.ELM_GLOBAL_SYSTEM), op, meta, args)
	return true
}

// systemMessageBoxKindButtons 把普通/调试两组码归一到 prompt 种类与 Rust 按钮表。
func systemMessageBoxKindButtons(op int32) (int, []promptButton) {
	switch op {
	case vm.ELM_SYSTEM_MESSAGEBOX_OK, vm.ELM_SYSTEM_DEBUG_MESSAGEBOX_OK:
		return promptOK, []promptButton{{Label: "OK", Value: 0}}
	case vm.ELM_SYSTEM_MESSAGEBOX_OKCANCEL, vm.ELM_SYSTEM_DEBUG_MESSAGEBOX_OKCANCEL:
		return promptOKCancel, []promptButton{{Label: "OK", Value: 0}, {Label: "CANCEL", Value: 1}}
	case vm.ELM_SYSTEM_MESSAGEBOX_YESNO, vm.ELM_SYSTEM_DEBUG_MESSAGEBOX_YESNO:
		return promptYesNo, []promptButton{{Label: "YES", Value: 0}, {Label: "NO", Value: 1}}
	case vm.ELM_SYSTEM_MESSAGEBOX_YESNOCANCEL, vm.ELM_SYSTEM_DEBUG_MESSAGEBOX_YESNOCANCEL:
		return promptYesNoCancel, []promptButton{{Label: "YES", Value: 0}, {Label: "NO", Value: 1}, {Label: "CANCEL", Value: 2}}
	}
	return promptOK, []promptButton{{Label: "OK", Value: 0}}
}

func (h *hostBridge) systemMessageBoxText(args []vm.Value) string {
	if len(args) == 0 {
		if h.s != nil && h.s.vm != nil {
			return fmt.Sprintf("%s:%d", h.s.vm.SceneName(), h.s.vm.LineNo())
		}
		return ""
	}
	if n, ok := args[0].AsI64(); ok {
		return strconv.FormatInt(n, 10)
	}
	if s, ok := args[0].AsStr(); ok {
		return s
	}
	return stringArg(args, 0)
}

func (h *hostBridge) recordSystemMessagebox(kind int, text string, debugOnly bool) {
	if h.forms.extra == nil {
		h.forms.extra = make(map[string]any, 4)
	}
	var hist []systemMessageboxRecord
	if v, ok := h.forms.extra["systemMessageboxHistory"]; ok {
		if hh, ok := v.([]systemMessageboxRecord); ok {
			hist = hh
		}
	}
	hist = append(hist, systemMessageboxRecord{kind: kind, text: text, debugOnly: debugOnly})
	if len(hist) > 256 {
		hist = hist[len(hist)-256:]
	}
	h.forms.extra["systemMessageboxHistory"] = hist
}

func (h *hostBridge) appendSystemDebugLog(entry string) {
	if h.forms == nil {
		return
	}
	if h.forms.extra == nil {
		h.forms.extra = make(map[string]any, 4)
	}
	var logs []string
	if v, ok := h.forms.extra["systemDebugLog"]; ok {
		if ll, ok := v.([]string); ok {
			logs = ll
		}
	}
	logs = append(logs, entry)
	if len(logs) > 512 {
		logs = logs[len(logs)-512:]
	}
	h.forms.extra["systemDebugLog"] = logs
}

// systemMessageBox 发起 SYSTEM 消息框模态。启动时不压栈，结果由 waiter 压入。
func (h *hostBridge) systemMessageBox(op int32, args []vm.Value, meta vm.CallMeta, debugOnly bool) bool {
	kind, buttons := systemMessageBoxKindButtons(op)
	text := h.systemMessageBoxText(args)
	h.recordSystemMessagebox(kind, text, debugOnly)
	returns := meta.RetForm != int64(vm.FM_VOID)
	p := promptState{
		kind:    kind,
		title:   h.syscomTitle(),
		text:    text,
		buttons: buttons,
		returns: returns,
	}
	w := promptWaiter{
		kind:    kind,
		returns: returns,
		onDone: func(result int64) {
			if returns {
				h.StackPush(vm.IntValue(result))
			}
		},
	}
	h.beginPrompt(p, w)
	return true
}

// Resolve symlinks before giving the platform permission to expose the file.
func (h *hostBridge) gameFileToOpen(raw string) string {
	if h.s == nil || h.s.root == "" || raw == "" {
		return ""
	}
	root, err := filepath.EvalSymlinks(h.s.root)
	if err != nil {
		return ""
	}
	path := filepath.FromSlash(strings.ReplaceAll(raw, "\\", "/"))
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return ""
	}
	path = resource.CaseFile(root, filepath.ToSlash(relative))
	if path == "" {
		return ""
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return ""
	}
	relative, err = filepath.Rel(root, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return ""
	}
	return path
}

// fileExistsUnder 按 Rust 的 join_game_path 规则拼路径后判断存在性。
// 空基目录直接返回 false（避免相对当前进程目录的误判）。
func fileExistsUnder(base, raw string) bool {
	if base == "" {
		return false
	}
	norm := strings.ReplaceAll(raw, "\\", "/")
	if filepath.IsAbs(norm) {
		return resource.PathExists(norm)
	}
	return resource.PathExists(filepath.Join(base, norm))
}

// chihayaSpecInfo 是 Rust chihaya_spec_info 的 Android 简化版（OS + CPU）。
func chihayaSpecInfo() string {
	cpu := runtime.GOARCH
	if data, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			k = strings.TrimSpace(k)
			if k == "model name" || k == "Hardware" || k == "Processor" {
				if joined := strings.Join(strings.Fields(v), " "); joined != "" {
					cpu = joined
				}
				break
			}
		}
	}
	return fmt.Sprintf("OS = Android %s\nCPU = %s", runtime.GOARCH, cpu)
}
