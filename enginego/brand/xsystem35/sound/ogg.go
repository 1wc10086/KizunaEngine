package sound

import "encoding/binary"

// Vorbis 的末页 granule 是解码后的采样帧数。只读页头即可推进脚本时钟，
// 压缩数据仍原样交给宿主播放。
func vorbisTiming(data []byte) (rate, frames int) {
	var serial uint32
	var total uint64
	for len(data) >= 27 && string(data[:4]) == "OggS" && data[4] == 0 {
		header := 27 + int(data[26])
		if header > len(data) {
			break
		}
		size := 0
		for _, lacing := range data[27:header] {
			size += int(lacing)
		}
		end := header + size
		if end > len(data) {
			break
		}
		pageSerial := binary.LittleEndian.Uint32(data[14:])
		if rate == 0 && size >= 16 && string(data[header:header+7]) == "\x01vorbis" {
			rate = int(binary.LittleEndian.Uint32(data[header+12:]))
			serial = pageSerial
		}
		if rate > 0 && pageSerial == serial {
			pos := binary.LittleEndian.Uint64(data[6:])
			if pos != ^uint64(0) {
				total = pos
			}
		}
		data = data[end:]
	}
	if total > uint64(^uint(0)>>1) {
		return rate, 0
	}
	return rate, int(total)
}
