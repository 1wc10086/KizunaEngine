package session

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"

	"kizuna/enginego/brand/kaguya/format"
)

// 早期 LINK 的槽位格式与鉴赏标志各自演进。即使同为 v02，也有
// 内嵌和独立两种表。用完整目录尺寸约束新文件的创建范围。
func earlyProgressFile(p *format.Params) string {
	if p == nil || p.Version != "[SCR-PARAMS]v02" && p.Version != "[SCR-PARAMS]v03" {
		return ""
	}
	n := 0
	for _, g := range p.CgGroups {
		n += len(g.Items)
	}
	id := [3]int{len(p.CgGroups), n, len(p.SceneEntries)}
	if p.Version == "[SCR-PARAMS]v02" {
		switch id {
		case [3]int{104, 995, 41}:
			return "env.ini"
		case [3]int{80, 683, 51}, [3]int{81, 879, 53}:
			return "secret.ini"
		}
	} else if id == [3]int{81, 1775, 49} || id == [3]int{80, 1346, 47} {
		return "secret.ini"
	}
	return ""
}

func embeddedProgress(data []byte) ([]byte, []byte, error) {
	if len(data) != 1298 || binary.LittleEndian.Uint32(data[254:]) != 995 ||
		binary.LittleEndian.Uint32(data[1253:]) != 41 {
		return nil, nil, fmt.Errorf("kaguya: unexpected v02 env.ini gallery size")
	}
	cg, scenes := data[258:1253], data[1257:]
	for _, flags := range [][]byte{cg, scenes} {
		for _, b := range flags {
			if b > 1 {
				return nil, nil, fmt.Errorf("kaguya: invalid v02 gallery flag")
			}
		}
	}
	return cg, scenes, nil
}

func (s *Session) mergeEmbeddedProgress(cg, scenes []bool) error {
	path := filepath.Join(s.root, "Save", "env.ini")
	data, err := readSlotBytes(path, 1<<20)
	if os.IsNotExist(err) {
		// 未知的偏好字段不能靠填零创建。
		return nil
	}
	if err != nil {
		return err
	}
	images, replay, err := embeddedProgress(data)
	if err != nil {
		return err
	}
	// 在最新文件上只追加已解锁位，保留设置和其他进程解锁的条目。
	for i, seen := range cg {
		if seen {
			images[i] = 1
		}
	}
	for i, seen := range scenes {
		if seen {
			replay[i] = 1
		}
	}
	return writeSaveAtomically(path, data)
}
