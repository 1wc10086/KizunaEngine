package format

// system.dat：Blowfish("minori" 取反) 加密的 zlib 压缩 TSV 变量表。

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"sort"
	"unicode/utf8"
)

// systemDatKey 是原始密钥；实际使用的密钥每字节取反。
var systemDatKey = []byte("minori")

// systemDatCipher 构造 system.dat 的 Blowfish 实例。
func systemDatCipher() *Blowfish {
	key := make([]byte, len(systemDatKey))
	for i, b := range systemDatKey {
		key[i] = -b
	}
	return NewBlowfish(key)
}

// DecodeSystemDat 解密并解压 system.dat，返回变量表。
//
// 明文必须是 NUL 结尾的 UTF-8 TSV（每行 `键\t值`）；重复键后者覆盖前者，
// 与原实现的 BTreeMap 行为一致。
func DecodeSystemDat(data []byte) (map[string]string, error) {
	if len(data) < 8 || len(data)%8 != 0 {
		return nil, errors.New("system.dat length is not an encrypted block stream")
	}
	encrypted := append([]byte(nil), data...)
	systemDatCipher().Decrypt(encrypted)
	plainLen := uint32LE(encrypted[:4])
	if plainLen == 0 || plainLen > 64*1024*1024 {
		return nil, fmt.Errorf("invalid system.dat uncompressed length: %d", plainLen)
	}
	zr, err := zlib.NewReader(bytes.NewReader(encrypted[4:]))
	if err != nil {
		return nil, err
	}
	plain, err := io.ReadAll(zr)
	if err != nil {
		return nil, err
	}
	if len(plain) != int(plainLen) {
		return nil, fmt.Errorf("system.dat length mismatch: header=%d, decoded=%d", plainLen, len(plain))
	}
	if len(plain) == 0 || plain[len(plain)-1] != 0 {
		return nil, errors.New("system.dat TSV is not NUL terminated")
	}
	text := plain[:len(plain)-1]
	if !utf8.Valid(text) {
		return nil, errors.New("system.dat TSV is not valid UTF-8")
	}
	vars := make(map[string]string)
	for _, line := range bytes.Split(text, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		tab := bytes.IndexByte(line, '\t')
		if tab < 0 {
			return nil, fmt.Errorf("malformed system.dat TSV line: %q", string(line))
		}
		vars[string(line[:tab])] = string(line[tab+1:])
	}
	return vars, nil
}

// EncodeSystemDat 把变量表写成 system.dat。
//
// 键按字节序排序（对应 BTreeMap 的迭代顺序）；键/值里出现记录分隔符时
// 返回错误而不是写出无法解析的文件。
func EncodeSystemDat(vars map[string]string) ([]byte, error) {
	keys := make([]string, 0, len(vars))
	for key := range vars {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var tsv []byte
	for _, key := range keys {
		value := vars[key]
		if containsAny(key, "\x00\n\r\t") || containsAny(value, "\x00\n\r") {
			return nil, errors.New("system.dat key/value contains a record delimiter")
		}
		tsv = append(tsv, key...)
		tsv = append(tsv, '\t')
		tsv = append(tsv, value...)
		tsv = append(tsv, '\n')
	}
	tsv = append(tsv, 0)
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	if _, err := zw.Write(tsv); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	total := 4 + compressed.Len()
	padded := (total + 7) &^ 7
	out := make([]byte, padded)
	putUint32LE(out[:4], uint32(len(tsv)))
	copy(out[4:], compressed.Bytes())
	systemDatCipher().Encrypt(out)
	return out, nil
}

// containsAny 报告 s 是否包含 chars 中任一字符。
func containsAny(s, chars string) bool {
	for i := 0; i < len(s); i++ {
		for j := 0; j < len(chars); j++ {
			if s[i] == chars[j] {
				return true
			}
		}
	}
	return false
}
