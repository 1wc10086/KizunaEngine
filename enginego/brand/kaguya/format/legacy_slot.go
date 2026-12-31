package format

import (
	"encoding/binary"
	"errors"
	"io"
)

// Ver4 将会话日志文件原样附加到参数块后。记录末尾写自身长度，供
// 原版从 EOF 反向翻页。Ver5 改为独立的命令号数组，不能共用尾部解析器。
const maxLegacyTrail = 4 << 20

func AppendVer4Line(trail []byte, file, pc, command int32) []byte {
	const size = 14
	if len(trail)+size+4 > maxLegacyTrail {
		trail = nil
	}
	trail = append(trail, 1)
	trail = binary.LittleEndian.AppendUint32(trail, uint32(file))
	trail = binary.LittleEndian.AppendUint32(trail, uint32(pc))
	trail = append(trail, 0) // 此记录未附带状态快照
	trail = binary.LittleEndian.AppendUint32(trail, uint32(command))
	return binary.LittleEndian.AppendUint32(trail, size)
}

func ver4Commands(trail []byte) ([]int32, error) {
	var commands []int32
	for len(trail) != 0 {
		if len(trail) < 4 {
			return nil, io.ErrUnexpectedEOF
		}
		end := len(trail)-4
		n := binary.LittleEndian.Uint32(trail[end:])
		if n < 10 || uint64(n) > uint64(end) {
			return nil, errors.New("kaguya: invalid Ver4 history record")
		}
		row := trail[end-int(n):end]
		if row[0] == 1 || row[0] == 2 {
			if len(row) < 14 {
				return nil, io.ErrUnexpectedEOF
			}
			command := int32(binary.LittleEndian.Uint32(row[10:]))
			if command >= 0 {
				commands = append(commands, command)
			}
		}
		trail = trail[:end-int(n)]
	}
	for l, r := 0, len(commands)-1; l < r; l, r = l+1, r-1 {
		commands[l], commands[r] = commands[r], commands[l]
	}
	return commands, nil
}

func ReadVer4Slot(r io.Reader) (*NativeSlot, error) {
	return readNativeSlot(r, true, false)
}

// 早期 Ver5 在禁用历史且未显示对白时会写一个长度为零的日志块。
func ReadEarlyVer5Slot(r io.Reader) (*NativeSlot, error) {
	return readNativeSlot(r, false, true)
}
