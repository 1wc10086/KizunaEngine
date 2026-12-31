package format

import (
	"bytes"
	"crypto/md5"
	"errors"
	"hash/crc32"
	"strings"
)

// 本文件只做静态元数据恢复，从不执行可执行文件里的任何字节。
//
// 格式参考：ShinkiEMU 94f5a10 的 common/molebox.luau（MIT）。
// 所有定位都靠结构推导，不写死某部作品的偏移或密钥。

// moleboxLimit 是元数据来源（包装后的 PE）允许的最大长度。
const moleboxLimit = 16 * 1024 * 1024

// PackageKey 是从包装器恢复出的 STELPACK 密钥材料。
type PackageKey struct {
	Seed         [16]byte
	Substitution [256]byte
}

// moleboxRange 返回 bytes[offset:offset+length]，越界或溢出报错。
func moleboxRange(bytes []byte, offset, length int) ([]byte, error) {
	if offset < 0 || length < 0 || offset > int(^uint(0)>>1)-length {
		return nil, errors.New("MoleBox range overflow")
	}
	if offset > len(bytes)-length {
		return nil, errors.New("MoleBox range outside input")
	}
	return bytes[offset : offset+length], nil
}

// moleboxWord 读取小端 u32。
func moleboxWord(bytes []byte, offset int) (int, error) {
	raw, err := moleboxRange(bytes, offset, 4)
	if err != nil {
		return 0, err
	}
	return int(uint32LE(raw)), nil
}

// moleboxCString 读取 offset 处、最多 limit 字节内的 NUL 结尾字符串。
func moleboxCString(bytes []byte, offset, limit int) ([]byte, error) {
	if offset < 0 || offset > len(bytes) {
		return nil, errors.New("MoleBox string outside input")
	}
	rest := bytes[offset:]
	scan := len(rest)
	if limit < scan {
		scan = limit
	}
	for i := 0; i < scan; i++ {
		if rest[i] == 0 {
			return rest[:i], nil
		}
	}
	return nil, errors.New("MoleBox unterminated string")
}

// moleboxSubstitution 在包装器里寻找混淆过的标准 NewDES 替换表。
//
// 这 8 个字节标识的是公开的密码表，不是某个封包的密钥；找到后再反混淆出
// 256 字节，并要求结果确实是双射（每个值恰好出现一次）。
func moleboxSubstitution(exe []byte) ([256]byte, error) {
	prefix := [8]byte{32, 137, 239, 188, 102, 125, 221, 72}
	var encoded [8]byte
	for i, v := range prefix {
		encoded[i] = byte(uint32(0xf563f082)>>uint((i+1)%21)) - v
	}
	var result [256]byte
	for offset := 0; offset+8 <= len(exe); offset++ {
		window := exe[offset : offset+8]
		match := true
		for i := range encoded {
			if window[i] != encoded[i] {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		table, err := moleboxRange(exe, offset, 256)
		if err != nil {
			continue
		}
		var seen [256]bool
		for i := 0; i < 256; i++ {
			result[i] = byte(uint32(0xf563f082)>>uint((i+1)%21)) - table[i]
			seen[result[i]] = true
		}
		all := true
		for _, v := range seen {
			if !v {
				all = false
				break
			}
		}
		if all {
			return result, nil
		}
	}
	return result, errors.New("MoleBox standard cipher table was not found")
}

// moleboxLoader 从静态元数据里恢复解码后的 loader。
func moleboxLoader(exe []byte, table *[256]byte) ([]byte, error) {
	for offset := 0; offset+8 <= len(exe); offset++ {
		pair := exe[offset : offset+8]
		a := uint32LE(pair[:4])
		b := uint32LE(pair[4:])
		if a^b != 520359445 {
			continue
		}
		loader, err := func() ([]byte, error) {
			raw, err := moleboxRange(exe, offset+8, 496)
			if err != nil {
				return nil, err
			}
			var seed [16]byte
			copy(seed[:], raw[368:384])
			header := MoleboxDecode(raw[:368], seed, *table, true)
			header = append(header, seed[:]...)
			header = append(header, MoleboxDecode(raw[384:], seed, *table, true)...)
			start, err := moleboxWord(header, 32)
			if err != nil {
				return nil, err
			}
			length, err := moleboxWord(header, 36)
			if err != nil {
				return nil, err
			}
			if length < 4 || length > moleboxLimit {
				return nil, errors.New("MoleBox loader length exceeds bound")
			}
			coded, err := moleboxRange(exe, start, length)
			if err != nil {
				return nil, err
			}
			coded = MoleboxDecode(coded, seed, *table, true)
			expected, err := moleboxWord(coded, 0)
			if err != nil {
				return nil, err
			}
			loader, err := LoaderLZ(coded[4:], expected)
			if err != nil {
				return nil, err
			}
			if !bytes.HasPrefix(loader, []byte("STEELBOX")) {
				return nil, errors.New("MoleBox loader magic mismatch")
			}
			inner := false
			for i := 0; i+256 <= len(loader); i++ {
				if bytes.Equal(loader[i:i+256], table[:]) {
					inner = true
					break
				}
			}
			if !inner {
				return nil, errors.New("MoleBox inner cipher table differs")
			}
			return loader, nil
		}()
		if err == nil {
			return loader, nil
		}
	}
	return nil, errors.New("MoleBox loader could not be recovered from static metadata")
}

// moleboxCatalogKey 在 loader 里找目录标签，用 CRC 证明标签对应的种子。
//
// 标签必须是解码后 loader 中有界的 NUL 结尾 ASCII；候选只有通过目录 CRC
// 与条目校验后才会被接受。
func moleboxCatalogKey(exe, loader []byte, table *[256]byte, packageName string) ([16]byte, error) {
	var key [16]byte
	if len(exe) < 8 {
		return key, errors.New("short wrapper")
	}
	tail, err := moleboxRange(exe, len(exe)-8, 8)
	if err != nil {
		return key, err
	}
	candidates := 0
	for start := 0; start < len(loader); start++ {
		if start > 0 && loader[start-1] >= 32 && loader[start-1] <= 126 {
			continue
		}
		label, err := moleboxCString(loader, start, 129)
		if err != nil {
			continue
		}
		if len(label) < 8 || len(label) > 128 {
			continue
		}
		ascii := true
		for _, v := range label {
			if v < 32 || v > 126 {
				ascii = false
				break
			}
		}
		if !ascii {
			continue
		}
		candidates++
		if candidates > 8192 {
			return key, errors.New("MoleBox catalog label search exceeds bound")
		}
		candidateKey := md5.Sum(label)
		trailer := MoleboxDecode(tail, candidateKey, *table, false)
		length, err := moleboxWord(trailer, 0)
		if err != nil {
			return key, err
		}
		if length < 16 || length > 65536 || length > len(exe)-8 {
			continue
		}
		raw, err := moleboxRange(exe, len(exe)-8-length, length)
		if err != nil {
			return key, err
		}
		bytes := MoleboxDecode(raw, candidateKey, *table, true)
		expectedCRC, err := moleboxWord(trailer, 4)
		if err != nil {
			return key, err
		}
		if crc32.ChecksumIEEE(bytes) != uint32(expectedCRC) {
			continue
		}
		offset, err := moleboxWord(bytes, 8)
		if err != nil {
			return key, err
		}
		count, err := moleboxWord(bytes, 12)
		if err != nil {
			return key, err
		}
		if count > 1024 {
			return key, errors.New("MoleBox catalog entry count exceeds bound")
		}
		if _, err := moleboxRange(bytes, offset, count*24); err != nil {
			return key, err
		}
		found := false
		var foundKey [16]byte
		for i := 0; i < count; i++ {
			at := offset + i*24
			nameOffset, err := moleboxWord(bytes, at+4)
			if err != nil {
				return key, err
			}
			name, err := moleboxCString(bytes, nameOffset, 4096)
			if err != nil {
				return key, err
			}
			if strings.EqualFold(string(name), packageName) {
				flags, err := moleboxWord(bytes, at)
				if err != nil {
					return key, err
				}
				if flags != 0 {
					return key, errors.New("MoleBox package catalog flags are unsupported")
				}
				if found {
					return key, errors.New("MoleBox catalog repeats its selected package")
				}
				seed, err := moleboxRange(bytes, at+8, 16)
				if err != nil {
					return key, err
				}
				copy(foundKey[:], seed)
				found = true
			}
		}
		if found {
			return foundKey, nil
		}
		return key, errors.New("MoleBox catalog contains no matching package")
	}
	return key, errors.New("MoleBox catalog label/key could not be proven by CRC")
}

// RecoverPackageKey 从包装过的 PE 里静态恢复某个 .mys 封包的密钥材料。
//
// executable 必须是 MZ 开头且不超过 16 MiB 的包装器；packageName 是纯
// ASCII 基名（不含路径分隔符与 NUL）。整个过程只读字节，不执行程序。
func RecoverPackageKey(executable []byte, packageName string) (PackageKey, error) {
	var result PackageKey
	if len(executable) > moleboxLimit || len(executable) < 2 || executable[0] != 'M' || executable[1] != 'Z' {
		return result, errors.New("MoleBox metadata source must be a bounded PE container")
	}
	if !isASCII(packageName) || strings.ContainsAny(packageName, "/\\\x00") {
		return result, errors.New("invalid MoleBox package basename")
	}
	table, err := moleboxSubstitution(executable)
	if err != nil {
		return result, err
	}
	loader, err := moleboxLoader(executable, &table)
	if err != nil {
		return result, err
	}
	seed, err := moleboxCatalogKey(executable, loader, &table, packageName)
	if err != nil {
		return result, err
	}
	return PackageKey{Seed: seed, Substitution: table}, nil
}

// isASCII 报告字符串是否全为 ASCII。
func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}
