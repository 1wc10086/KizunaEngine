package classic

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
)

// Ver3 仍用行号选择场景，但把资源字典移入 params.dat。首版直接从签名后
// 读取字典，v01 在字典前存放屏幕数据。字典的长度不包括后面的合成表。
func (a *assets) readVer3(root string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(root, "params.dat"))
	if err != nil {
		return nil, err
	}
	if len(b) < 17 || string(b[:12]) != "[SCR-PARAMS]" {
		return nil, bad
	}
	var key []byte
	b = b[12:]
	if string(b[:3]) == "v01" {
		if len(b) < 11 || num(b[3:]) != 800 || num(b[7:]) != 600 {
			return nil, bad
		}
		var size [4]byte
		const screen = 800 * 600 * 4
		le.PutUint32(size[:], screen)
		p := bytes.Index(b[:min(len(b), 65536)], size[:])
		if p < 0 || len(b)-p < 4+screen+5 {
			return nil, bad
		}
		key, b = b[p+4:p+4+screen], b[p+4+screen:]
	}
	n := num(b[1:])
	if n < 4 || n > len(b)-5 {
		return nil, bad
	}
	mask, data := b[0], b[5:5+n]
	for j := range data {
		data[j] ^= mask
	}
	count := num(data)
	data = data[4:]
	if count < 1 || count > len(data) || count > 65536 {
		return nil, bad
	}
	for range count {
		before, after, ok := bytes.Cut(data, []byte{0})
		if !ok {
			return nil, bad
		}
		a.names = append(a.names, strings.ToLower(plain(before)))
		data = after
	}
	m, err := os.ReadFile(filepath.Join(root, "message.dat"))
	if err != nil {
		return nil, err
	}
	a.records, err = format.ParseMessage(m)
	return key, err
}
