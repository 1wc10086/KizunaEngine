package rt

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"kizuna/enginego/brand/yuris/format"
)

// 存档写盘常量的**宿主层探测**（对应参考 yu-engine/src/engine.rs 的
// detect_save_container_version / detect_block_codec）。
//
// 为什么在 rt 而不是 format：format 只做字节级容器；这里要读工程根的 exe/dll，
// 属于"官方构建的取证"，与 SaveState 的版本注入是同一条链（引擎代号 → 写盘档案）。
// 仍然**只读扫描、绝不执行**任何被扫描文件。
//
// 真值层级：
//   - 0.495 SDK `yu-ris.exe` LOAD 校验常量 0x1E0（exe 文件偏移 0x4672c/0x4c3ac）；
//   - 0.481 商业包 0x1E1（随包 YSSnp.dll）；0.479 0x138；0.466 0x0C0；
//   - 容器版本是**写盘器常量**，与 yscfg/引擎版本无换算关系（DIV-RT-058）。
//
// 官方 LOAD 在读完 `YSSD` 魔数后立刻 `CMP reg, imm32` 精确校验容器版本。这个
// 立即数就是该构建**写盘必须使用**的容器版本。探测只取「候选唯一」的 exe：
// 单 exe 内多个候选互相冲突即跳过（安装器/设置器可能带旧代常量）。

const (
	// saveProbeMagicCmp 是 `CMP EDX, 'YSSD'` 的机器码形态（81 FA 59 53 53 44）。
	saveProbeMagicCmp = "\x81\xfaYSSD"
	// saveProbeWindow 是紧跟 `CMP EDX,'YSSD'` 之后扫描版本比较指令的窗口。
	saveProbeWindow = 96
	// MaxSaveProbeExeBytes 是单个参与探测的 exe 大小上限（与参考一致）。
	MaxSaveProbeExeBytes int64 = 64 << 20
	// minSaveContainerVersion/maxSaveContainerVersion 是容器版本的合理区间
	// （实测 0x0C0/0x138/0x1E0/0x1E1；魔数自身与 0 都不算版本）。
	minSaveContainerVersion uint32 = 0x10
	maxSaveContainerVersion uint32 = 0xFFFF
)

// DetectBlockCodecFromRoot 按引擎根目录是否存在 `YSSnp.dll` 选块压缩层。
//
// YSSnp.dll 是引擎自带的压缩层实现（导出 YSSnp_Compress/YSSnp_Uncompress/
// YSSnp_CompressedLength/YSSnp_UncompressedLength），它的存在就是「这一代写
// Google Snappy」的直接信号（DIV-RT-056/058 实机存档逐块解出即 Snappy；
// 0.495 SDK 语料块首为 78 01 = zlib level 1）。
func DetectBlockCodecFromRoot(root string) format.BlockCodec {
	if root == "" {
		return format.BlockCodecZlib
	}
	info, err := os.Stat(filepath.Join(root, "YSSnp.dll"))
	if err != nil || info.IsDir() {
		return format.BlockCodecZlib
	}
	return format.BlockCodecSnappy
}

// DetectSaveContainerVersion 扫描工程根 `*.exe`，取官方 LOAD 的容器版本常量。
//
// 只读文件字节，绝不执行；候选冲突/无候选都返回 ok=false（由盘上 .sd 学习值
// 或压缩层默认值兜底，不猜）。顺序按体积降序（游戏本体通常远大于安装器），
// 同体积按路径升序保证确定性。
func DetectSaveContainerVersion(root string) (version uint32, path string, ok bool) {
	if root == "" {
		return 0, "", false
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0, "", false
	}
	type candidate struct {
		size int64
		path string
	}
	var exes []candidate
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".exe") {
			continue
		}
		if isHelperExeName(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		size := info.Size()
		if size == 0 || size > MaxSaveProbeExeBytes {
			continue
		}
		exes = append(exes, candidate{size: size, path: filepath.Join(root, e.Name())})
	}
	sort.Slice(exes, func(i, j int) bool {
		if exes[i].size != exes[j].size {
			return exes[i].size > exes[j].size
		}
		return exes[i].path < exes[j].path
	})
	for _, exe := range exes {
		raw, err := os.ReadFile(exe.path)
		if err != nil || len(raw) < 0x40 || raw[0] != 'M' || raw[1] != 'Z' {
			continue
		}
		candidates := saveContainerVersionCandidates(raw)
		if len(candidates) == 0 {
			continue
		}
		first := candidates[0]
		agree := true
		for _, v := range candidates[1:] {
			if v != first {
				agree = false
				break
			}
		}
		if agree {
			return first, exe.path, true
		}
	}
	return 0, "", false
}

// saveContainerVersionCandidates 在 exe 字节里找全部 `CMP r32,'YSSD'` 之后的
// 版本比较立即数（窗口内第一条 `CMP r32, imm32`）。返回值的顺序 = 出现顺序。
func saveContainerVersionCandidates(raw []byte) []uint32 {
	var out []uint32
	at := 0
	for {
		rel := bytes.Index(raw[at:], []byte(saveProbeMagicCmp))
		if rel < 0 {
			break
		}
		idx := at + rel
		start := idx + len(saveProbeMagicCmp)
		end := start + saveProbeWindow
		if end > len(raw) {
			end = len(raw)
		}
		if v, ok := firstVersionCmp(raw[start:end]); ok {
			out = append(out, v)
		}
		at = start
	}
	return out
}

// firstVersionCmp 在窗口内找第一条「寄存器/EAX 与 16 位以内立即数比较」的
// 指令立即数（与参考实现 first_version_cmp 同口径）。
func firstVersionCmp(window []byte) (uint32, bool) {
	readU32 := func(at int) uint32 {
		return uint32(window[at]) | uint32(window[at+1])<<8 |
			uint32(window[at+2])<<16 | uint32(window[at+3])<<24
	}
	for at := 0; at < len(window); at++ {
		var imm uint32
		switch window[at] {
		case 0x81: // CMP r32, imm32（常见 EDX/ECX/ESI/EDI/EBX）
			if at+6 > len(window) {
				continue
			}
			switch window[at+1] {
			case 0xFA, 0xF9, 0xFE, 0xFF, 0xFB, 0xFD:
				imm = readU32(at + 2)
			default:
				continue
			}
		case 0x3D: // CMP EAX, imm32
			if at+5 > len(window) {
				continue
			}
			imm = readU32(at + 1)
		default:
			continue
		}
		if imm >= minSaveContainerVersion && imm <= maxSaveContainerVersion {
			return imm, true
		}
	}
	return 0, false
}

// isHelperExeName 报告是否非游戏本体的辅助 exe（安装器/设置器/本仓库宿主）。
//
// 它们可能也带 YSSD 校验但常量是旧代的（实测 inst.exe 带 0x0C0），若参与探测
// 会把存档写成旧代版本（参考 detect_save_container_version::is_helper_exe）。
func isHelperExeName(name string) bool {
	stem := strings.ToLower(strings.TrimSuffix(filepath.Base(name), filepath.Ext(name)))
	switch stem {
	case "inst", "install", "setup", "uninst", "uninstall",
		"ysicon", "yu-cli", "yu-serve", "yu-engine",
		"エンジン設定", "セーブファイル設定":
		return true
	}
	return false
}
