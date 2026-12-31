// 对应 cmvs-core/runtime/save_menu.rs 的扫描、签名和槽位顺序。
// 原版存档按文件号寻址，CVNS 菜单索引从 0 开始但文件从 save001.dat 开始。
package session

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"

	"kizuna/enginego/brand/cmvs/format"
)

type saveMenuRow struct {
	recognized bool
	order      uint32
}

type saveMenuState struct {
	rows   []saveMenuRow
	latest int
}

const nativeSlotHeaderSize = 600

func (s *Session) readNativeSlotHeader(fileNumber, limit int) ([]byte, error) {
	path := s.nativeSlotPath(fileNumber)
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, int64(limit)))
}

func nativeSaveSignature(data []byte, family int) bool {
	if len(data) < 4 || data[3] > '9' {
		return false
	}
	if family == format.SaveFamilyCVNS {
		return string(data[:3]) == "CSP" && data[3] >= '1'
	}
	return string(data[:3]) == "CSV" && data[3] >= '2'
}

// VM 命令直接传文件号。宿主列表使用从零开始的索引。
func (s *Session) localIndex(fileNumber int) int {
	if s.family == format.SaveFamilyCVNS {
		return fileNumber - 1
	}
	return fileNumber
}

func (s *Session) saveMenuRow(fileNumber int) (saveMenuRow, error) {
	head, err := s.readNativeSlotHeader(fileNumber, 512)
	if err != nil || !nativeSaveSignature(head, s.family) {
		return saveMenuRow{}, err
	}
	info, err := format.ParseSaveHeader(head)
	if err != nil {
		return saveMenuRow{}, nil
	}
	return saveMenuRow{recognized: true, order: info.OrderingKey}, nil
}

func (s *Session) scanSaveMenu(count int) (*saveMenuState, error) {
	menu := &saveMenuState{rows: make([]saveMenuRow, count), latest: -1}
	var best uint32
	for index := range menu.rows {
		fileNumber := int(format.SaveSlotFileNumber(s.family, uint16(index)))
		row, err := s.saveMenuRow(fileNumber)
		if err != nil {
			return nil, err
		}
		menu.rows[index] = row
		if row.recognized && row.order > best {
			best, menu.latest = row.order, index
		}
	}
	return menu, nil
}

func (s *Session) refreshSaveMenu() error {
	if s.saveMenu == nil {
		return nil
	}
	menu, err := s.scanSaveMenu(len(s.saveMenu.rows))
	if err == nil {
		s.saveMenu = menu
	}
	return err
}

func (s *Session) cmdSaveMenu(c *callCtx) (bool, error) {
	arg, err := c.arg(1)
	if err != nil {
		return false, err
	}
	switch c.cmd {
	case 0x2b3, 0x5a1:
		count := int(min(arg, 256))
		if c.cmd == 0x2b3 && int32(arg) < 0 {
			count = 10
		}
		menu, err := s.scanSaveMenu(count)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		// 扫描刷新菜单状态，脚本此前的结果寄存器仍可继续使用。
		s.saveMenu = menu
		return false, nil
	case 0x2b4:
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		s.secondSaveGroup = arg != 0
		return false, nil
	case 0x2bb:
		found := false
		if arg <= 999 && (s.family != format.SaveFamilyCVNS || arg != 0) {
			// 签名查询只检查魔数，日期缺失的原版文件也可能通过。
			head, err := s.readNativeSlotHeader(int(arg), 64)
			if err != nil {
				return false, err
			}
			found = nativeSaveSignature(head, s.family)
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0b(found)
		return false, nil
	}
	return false, fmt.Errorf("cmvs: unhandled save-menu command 0x%x", c.cmd)
}

func (s *Session) latestSlot(start, count int32) (int32, error) {
	end := start + count
	if start < 0 || count <= 0 || end <= start || end > 999 {
		return -1, nil
	}
	if s.family == format.SaveFamilyCVNS && (start == 0 || end > 257) {
		return -1, nil
	}
	latest := int32(-1)
	var best uint32
	for slot := start; slot < end; slot++ {
		row, err := s.saveMenuRow(int(slot))
		if err != nil {
			return -1, err
		}
		if row.recognized && row.order > best {
			best, latest = row.order, slot
		}
	}
	return latest, nil
}

type scriptSaveInfo struct {
	label, text []byte
	order       uint32
	words       [3]uint32
	thumbnail   *format.Image
}

func (s *Session) scriptSlotInfo(fileNumber int) (scriptSaveInfo, bool, error) {
	head, err := s.readNativeSlotHeader(fileNumber, nativeSlotHeaderSize)
	if err != nil || len(head) < nativeSlotHeaderSize || !nativeSaveSignature(head, s.family) {
		return scriptSaveInfo{}, false, err
	}
	parsed, err := format.ParseSaveHeader(head)
	if err != nil {
		return scriptSaveInfo{}, false, err
	}
	thumbnail, err := s.nativeSaveThumbnail(fileNumber, head)
	if err != nil {
		return scriptSaveInfo{}, false, err
	}
	info := scriptSaveInfo{order: parsed.OrderingKey, thumbnail: thumbnail}
	// VM 字符串槽保留原游戏字节，包括中文补丁的编码。
	info.label, _, _ = bytes.Cut(head[16:272], []byte{0})
	info.text, _, _ = bytes.Cut(head[272:528], []byte{0})
	for i := range info.words {
		info.words[i] = binary.LittleEndian.Uint32(head[528+4*i:])
	}
	return info, true, nil
}

func (s *Session) cmdSlotInfo(c *callCtx) (bool, error) {
	count, targetLimit, firstSlot := 5, uint32(256), int32(0)
	if c.cmd == 0x5ac {
		count, targetLimit, firstSlot = 4, cvnsSceneImages, 1
	}
	args, err := c.args(count)
	if err != nil {
		return false, err
	}
	labelSlot := bankSlotOf(c.m, args[count-2])
	textSlot := bankSlotOf(c.m, args[count-1])
	if labelSlot < 0 || textSlot < 0 {
		return false, fmt.Errorf("cmvs: save info destination is outside the string bank")
	}
	slot := int32(args[0])
	var info scriptSaveInfo
	var found bool
	if slot >= firstSlot && slot <= 999 && args[1] < targetLimit {
		info, found, err = s.scriptSlotInfo(int(slot))
		if err != nil {
			return false, err
		}
	}
	if len(info.label) >= 1024 || len(info.text) >= 1024 {
		return false, fmt.Errorf("cmvs: save info exceeds the string slot capacity")
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	c.set0b(found)
	if found {
		if info.thumbnail != nil {
			if err := s.installSaveThumbnail(c, args, info.thumbnail); err != nil {
				return false, err
			}
		}
		if err := c.m.State.SetString(uint32(labelSlot), info.label); err != nil {
			return false, err
		}
		if err := c.m.State.SetString(uint32(textSlot), info.text); err != nil {
			return false, err
		}
		c.setResult(1, info.order)
		for i, word := range info.words {
			c.setResult(4+i, word)
		}
	}
	return false, nil
}
