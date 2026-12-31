package classic

import (
	"fmt"
	"os"

	"kizuna/enginego/core"
)

// 授業チェック版的 +0x4c 是内存对象偏移。磁盘中前两个姓名为
// NUL 结尾的 CP932 字节串，后续字段的位置必须从字符串末尾计算。
func quickCursor(b []byte) (int, int, error) {
	return kateCursor(b, false)
}

const (
	kateChoiceOffset = 180
	kateQuickBase    = 30
	kateAutoBase     = 40
)

func kateCursor(b []byte, auto bool) (int, int, error) {
	if len(b) != 1108 {
		return 0, 0, bad
	}
	off := linkOptions(len(b)).wait + 4
	for range 2 {
		for off < len(b) && b[off] != 0 {
			off++
		}
		off++
	}
	if off != 110 {
		return 0, 0, bad
	}
	// sub_40f940 将对象 +0x48 的 32 字节块写在磁盘偏移 146。
	// +0x4c 是 qsave，+0x5c 是 asave，+0x58 才是自动存档开关。
	if auto {
		off += 56
	} else {
		off += 40
	}
	index := int(int32(le.Uint32(b[off:])))
	if index < -1 || index >= 10 {
		return 0, 0, bad
	}
	return off, index, nil
}

func (s *Session) quick(save bool) error {
	if s.parent != nil || s.step != core.StepAwaitInput && s.rpgNative == nil {
		return noSave
	}
	if s.rpgNative != nil {
		if s.expedition != nil && s.expedition.fight != nil {
			return noSave
		}
		return s.quickRPG(save)
	}
	if err := s.flushProgress(); err != nil {
		return err
	}
	if s.linkSave.ver3() {
		return s.quickVer3(save)
	}
	if s.linkSave == linkStream {
		if s.env == "" || s.length != 1108 {
			return noSave
		}
		if save && s.blankEnv != nil {
			if err := s.createEnvironment(s.blankEnv); err != nil {
				return err
			}
		}
		if s.blankEnv != nil {
			return nil
		}
		b, err := os.ReadFile(s.env)
		if err != nil {
			return err
		}
		pos, i, err := quickCursor(b)
		if err != nil {
			return err
		}
		if save {
			i = (i + 1) % 10
			le.PutUint32(b[pos:], uint32(i))
		} else if i < 0 {
			return nil
		}
		path := s.nativePath(fmt.Sprintf("qsave%04d.dat", i+1))
		if save {
			return s.saveLink(path, b)
		}
		if !core.FileExists(path) {
			return nil
		}
		_, err = s.loadLink(path)
		return err
	}
	// 该 ADV 版的快速槽独立于 SAVE%04d.DAT，不占用普通存档编号。
	if !s.wflSlots && (s.book == nil || s.book.cg != 0x4a43b8 || s.layout.size == 0) {
		return noSave
	}
	path := s.nativePath("QSAVE.DAT")
	if save {
		if s.resume < 12 || len(s.stack) != 0 && !s.layout.hasCallTable() {
			return noSave
		}
		if err := s.saveADV(path); err != nil {
			return err
		}
		s.queue(1, "qsave.wav")
	} else if core.FileExists(path) {
		if _, err := s.loadADV(path); err != nil {
			return err
		}
		s.queue(1, "qload.wav")
	}
	return nil
}

// sub_44c173 在展示选择前保存选择指令本身。使用本次的 PC 和公共头，
// 避免回到上一句并重复执行中间的加分、时间推进或脚本跳转。
func (s *Session) autoSaveChoice(pc int) error {
	if !s.autoSave || s.linkSave != linkStream || s.parent != nil || len(s.stack) != 0 {
		return nil
	}
	if pc < 14 || pc > len(s.code)-20 || word(s.code[pc:]) != 8 {
		return bad
	}
	if err := s.flushProgress(); err != nil {
		return err
	}
	if s.blankEnv != nil {
		if err := s.createEnvironment(s.blankEnv); err != nil {
			return err
		}
	}
	b, err := os.ReadFile(s.env)
	if err != nil {
		return err
	}
	pos, index, err := kateCursor(b, true)
	if err != nil {
		return err
	}
	index = (index + 1) % 10
	le.PutUint32(b[pos:], uint32(index))
	path := s.nativePath(fmt.Sprintf("asave%04d.dat", index+1))
	return s.writeLinkSnapshot(path, b, s.file, s.code, pc)
}

// Ver3 的快速槽与普通槽共用文件结构，但在独立的十个 QSAVE 文件中轮转。
// 由文件时间恢复最新位置，避免改动不同版本的 ENV.INI。
func (s *Session) quickVer3(save bool) error {
	var newest, free int
	free = -1
	var stamp int64
	for i := 0; i < 10; i++ {
		path := s.nativePath(fmt.Sprintf("qsave%04d.dat", i+1))
		info, err := os.Stat(path)
		if os.IsNotExist(err) {
			if free < 0 {
				free = i
			}
			continue
		}
		if err != nil {
			return err
		}
		if t := info.ModTime().UnixNano(); t > stamp {
			newest, stamp = i, t
		}
	}
	if save {
		if free < 0 {
			free = (newest + 1) % 10
		}
		return s.saveLink(s.nativePath(fmt.Sprintf("qsave%04d.dat", free+1)), nil)
	}
	if stamp == 0 {
		return nil
	}
	_, err := s.loadLink(s.nativePath(fmt.Sprintf("qsave%04d.dat", newest+1)))
	return err
}
