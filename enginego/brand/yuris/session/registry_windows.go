//go:build windows

package session

// REGINFO 的桌面宿主能力：官方 `0x44bd30` 用 `RegOpenKeyExA` +
// `RegQueryValueExA`（固定 1024 字节缓冲）。只读、不写、不删。
//
// 语义边界（对齐参考 yu-platform/host-desktop/src/registry.rs）：
//   - 子键/值名按官方 A 版 API 的**原始字节**传入（脚本 CP932/GBK 字节），
//     不转 UTF-16、不重新做脚本解码；
//   - 成功 = 字符串（C 串截断）或 DWORD；键/值不存在、缓冲不足 ⇒ 失败，
//     VM 走官方失败默认值（0 / 0.0 / 空串）；
//   - 七个公开根全部可达；
//   - 与参考的**唯一差异**是访问权限：参考用 `KEY_ALL_ACCESS`，这里用
//     `KEY_QUERY_VALUE`（最小权限，只读）。两者都只调用读取 API，本适配器
//     不引入任何写/删导出的符号。
//
// 注意：x/sys/windows 只导出 W 版注册表 API；为了保持参考的 A 版原始字节
// 语义，这里通过 LazySystemDLL 直接调用 advapi32 的 A 版导出。DLL/导出
// 定位失败时返回失败（VM 使用官方默认值），不会 panic。

import (
	"encoding/binary"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"kizuna/enginego/brand/yuris/rt"
)

// registryAdapter 是只读注册表读取器。无状态，可被单个 VM 复用。
type registryAdapter struct{}

var _ rt.RegistryHost = registryAdapter{}

// newRegistryHost 返回 Windows 桌面注册表适配器。
//
// 会话在 Open 期（脚本执行前）调用 `vm.SetRegistryHost(newRegistryHost())`；
// 非 Windows 目标的同签名实现返回 nil，VM 保持官方失败默认值（Android 不变）。
func newRegistryHost() rt.RegistryHost { return registryAdapter{} }

var (
	// registryOnce 只做一次导出解析；失败后每次 REGINFO 都直接走失败分支，
	// 不重复加载 DLL。
	registryOnce sync.Once
	registryErr  error

	advapi32DLL          = windows.NewLazySystemDLL("advapi32.dll")
	procRegOpenKeyExA    = advapi32DLL.NewProc("RegOpenKeyExA")
	procRegQueryValueExA = advapi32DLL.NewProc("RegQueryValueExA")
	procRegCloseKey      = advapi32DLL.NewProc("RegCloseKey")
)

// registryBufferSize 是官方 `RegQueryValueExA` 的固定读取缓冲长度。
const registryBufferSize = 1024

func ensureRegistryProcs() error {
	registryOnce.Do(func() {
		for _, proc := range [...]*windows.LazyProc{procRegOpenKeyExA, procRegQueryValueExA, procRegCloseKey} {
			if err := proc.Find(); err != nil {
				registryErr = err
				return
			}
		}
	})
	return registryErr
}

// registryRoot 把预定义根的原始 32 位值转成进程位宽的 HKEY 值。
//
// Windows 头文件把根定义为 `(HKEY)(ULONG_PTR)(LONG)0x8000000x`：64 位进程
// 上按 int32 符号扩展成 `0xFFFFFFFF8000000x`。Go 的 `syscall.HKEY_*` 与
// x/sys 里是无类型常量，直接转换只会零扩展；参考实现（windows-sys）与 C
// 头文件一致做符号扩展。这里对齐参考：`uintptr(int64(int32(raw)))` 在 64 位
// 得符号扩展值，在 32 位按 Go 转换规则截断回 `0x8000000x`。
func registryRoot(raw uint32) uintptr {
	return uintptr(int64(int32(raw)))
}

// registryHiveHandle 把 opReginfo 归一化后的 `HKEY_*` 名映射为根句柄。
func registryHiveHandle(hive string) (uintptr, bool) {
	switch hive {
	case "HKEY_CLASSES_ROOT":
		return registryRoot(uint32(windows.HKEY_CLASSES_ROOT)), true
	case "HKEY_CURRENT_USER":
		return registryRoot(uint32(windows.HKEY_CURRENT_USER)), true
	case "HKEY_LOCAL_MACHINE":
		return registryRoot(uint32(windows.HKEY_LOCAL_MACHINE)), true
	case "HKEY_USERS":
		return registryRoot(uint32(windows.HKEY_USERS)), true
	case "HKEY_PERFORMANCE_DATA":
		return registryRoot(uint32(windows.HKEY_PERFORMANCE_DATA)), true
	case "HKEY_CURRENT_CONFIG":
		return registryRoot(uint32(windows.HKEY_CURRENT_CONFIG)), true
	case "HKEY_DYN_DATA":
		return registryRoot(uint32(windows.HKEY_DYN_DATA)), true
	default:
		return 0, false
	}
}

// ansiCString 复制原始字节并补齐单个 NUL（官方 A 版 API 的 C 串形态）。
// 不改变任何字节值：CP932/GBK 字节原样交给系统，按当前 ANSI 代码页解释。
func ansiCString(b []byte) []byte {
	out := append([]byte(nil), b...)
	if len(out) == 0 || out[len(out)-1] != 0 {
		out = append(out, 0)
	}
	return out
}

// cStringValue 按官方“C 串截断”规则取第一个 NUL 之前的字节。
func cStringValue(data []byte) string {
	for i, b := range data {
		if b == 0 {
			return string(data[:i])
		}
	}
	return string(data)
}

// ReadValue 实现 rt.RegistryHost：只读一个注册表值。
//
// name == nil 时读取子键的默认值（官方 `lpValueName = NULL`）；这与参考的
// `Option<&[u8]>` 一致。
func (registryAdapter) ReadValue(hive, subkey string, name []byte) (any, bool) {
	root, ok := registryHiveHandle(hive)
	if !ok {
		return nil, false
	}
	if err := ensureRegistryProcs(); err != nil {
		return nil, false
	}

	subkeyBuf := ansiCString([]byte(subkey))
	// 指针先以 unsafe.Pointer 保存，Call 参数处再内联转 uintptr：
	// 这样 GC 始终能看到 nameBuf/subkeyBuf 仍被引用（见下方 KeepAlive）。
	var namePtr unsafe.Pointer
	var nameBuf []byte
	if name != nil {
		nameBuf = ansiCString(name)
		namePtr = unsafe.Pointer(&nameBuf[0])
	}

	var key uintptr
	status, _, _ := procRegOpenKeyExA.Call(
		root,
		uintptr(unsafe.Pointer(&subkeyBuf[0])),
		0,
		uintptr(windows.KEY_QUERY_VALUE),
		uintptr(unsafe.Pointer(&key)),
	)
	runtime.KeepAlive(subkeyBuf)
	if status != 0 {
		return nil, false
	}

	buf := make([]byte, registryBufferSize)
	var valueType uint32
	dataLen := uint32(len(buf))
	// uintptr(namePtr) 保持内联在 Call 实参里：windows.LazyProc.Call 带
	// `//go:uintptrescapes`，GC 会在调用期间把 uintptr 实参当指针扫描，
	// 配合下方 KeepAlive(namePtr/nameBuf)，缓冲不会被提前回收。
	status, _, _ = procRegQueryValueExA.Call(
		key,
		uintptr(namePtr),
		0,
		uintptr(unsafe.Pointer(&valueType)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&dataLen)),
	)
	runtime.KeepAlive(buf)
	runtime.KeepAlive(nameBuf)
	runtime.KeepAlive(namePtr)
	_, _, _ = procRegCloseKey.Call(key)
	if status != 0 {
		return nil, false
	}

	// 先用 uint32 限幅再转 int：32 位进程上 dataLen 可能被系统报成超过
	// 实际缓冲的极大值，直接 int 转换会溢出成负下标。
	n := dataLen
	if n > uint32(len(buf)) {
		n = uint32(len(buf))
	}
	data := buf[:int(n)]
	switch valueType {
	case windows.REG_SZ, windows.REG_EXPAND_SZ:
		return cStringValue(data), true
	case windows.REG_DWORD:
		// 官方把 4 字节原始值写进同一缓冲；VM 对字符串目标按 C 串截断，
		// 对 INT/FLT 目标不写。这里给出 DWORD 的 32 位原始值。
		var word [4]byte
		copy(word[:], data)
		return int64(binary.LittleEndian.Uint32(word[:])), true
	default:
		// REG_BINARY/REG_MULTI_SZ 等：官方把原始字节当 C 串交给字符串目标。
		return cStringValue(data), true
	}
}
