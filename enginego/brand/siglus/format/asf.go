// SPDX-License-Identifier: MPL-2.0

package format

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// ASF (Advanced Systems Format) header 的只读时长探测。
//
// 移植自 `项目参考/siglus_rs-main/crates/na_wmv_player/src/asf.rs` 的
// `AsfFile::open` 的 File Properties 分支：只读 header 对象，不解析 Data 区，
// 不分配与文件大小相关的缓冲。
//
// 用途：KMMC 的 OP（`mov/op.wmv`）是 ASF/WMV，没有 OMV 包表，
// `movieCommand` 的 `probeOMV` 探不到时长；ASF File Properties 的
// play_duration/preroll 给出权威播放时长，供全屏 MOV.PLAY_WAIT 的参考时钟
// 兜底使用（见 brand/siglus/session/movie_wait.go）。实测 op.wmv：
// play_time=960130000×100ns、preroll=3000ms ⇒ 93013ms。
//
// 有界读取：header 对象大小、单对象 payload 都设上限；坏文件不会让调用方
// 读到巨量数据。对象大小 < 24、越界、GUID 不匹配都直接报错。
// 未找到 File Properties 或 play_duration=0 时 PlayDurationMS=0（未知），
// 但 header 结构合法时仍返回 nil error，由调用方决定用宿主回报。

var (
	asfGUIDHeader         = [16]byte{0x30, 0x26, 0xB2, 0x75, 0x8E, 0x66, 0xCF, 0x11, 0xA6, 0xD9, 0x00, 0xAA, 0x00, 0x62, 0xCE, 0x6C}
	asfGUIDData           = [16]byte{0x36, 0x26, 0xB2, 0x75, 0x8E, 0x66, 0xCF, 0x11, 0xA6, 0xD9, 0x00, 0xAA, 0x00, 0x62, 0xCE, 0x6C}
	asfGUIDFileProperties = [16]byte{0xA1, 0xDC, 0xAB, 0x8C, 0x47, 0xA9, 0xCF, 0x11, 0x8E, 0xE4, 0x00, 0xC0, 0x0C, 0x20, 0x53, 0x65}
)

const (
	asfObjectHeaderSize   = 24
	asfFilePropertiesSize = 80 // File Properties 对象 payload 的定长字段
	maxASFHeaderObject    = 64 << 20
	maxASFObjectPayload   = 64 << 20
)

// ASFFileInfo 是 ASF header 的只读探测结果。
type ASFFileInfo struct {
	// PlayDurationMS 是 play_duration/10000 - preroll（饱和到 0）；0 表示未知。
	PlayDurationMS uint64
	// PrerollMS 是 preroll QWORD 的低 32 位（毫秒，原引擎口径）。
	PrerollMS     uint32
	PacketCount   uint64
	MinPacketSize uint32
	MaxPacketSize uint32
}

// ProbeASFHeaderDuration 从 r 的当前位置读取 ASF header，返回 File Properties
// 的播放时长。它只消耗 header（外加 Data 对象头）所需的字节，顺序读取，
// 不需要 Seek。
func ProbeASFHeaderDuration(r io.Reader) (ASFFileInfo, error) {
	var info ASFFileInfo
	var hdr [asfObjectHeaderSize]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return info, fmt.Errorf("asf: header object: %w", err)
	}
	var guid [16]byte
	copy(guid[:], hdr[:16])
	if guid != asfGUIDHeader {
		return info, errors.New("asf: not an ASF header object")
	}
	headerSize := binary.LittleEndian.Uint64(hdr[16:24])
	if headerSize < asfObjectHeaderSize || headerSize > maxASFHeaderObject {
		return info, fmt.Errorf("asf: header object size %d out of range", headerSize)
	}
	headerPayload := headerSize - asfObjectHeaderSize
	// num_headers(u32) + reserved1(u8) + reserved2(u8)
	if headerPayload < 6 {
		return info, errors.New("asf: ASF header payload too small")
	}
	if _, err := io.CopyN(io.Discard, r, 6); err != nil {
		return info, fmt.Errorf("asf: header prefix: %w", err)
	}
	consumed := uint64(6)
	for consumed < headerPayload {
		var oh [asfObjectHeaderSize]byte
		if _, err := io.ReadFull(r, oh[:]); err != nil {
			return info, fmt.Errorf("asf: object header: %w", err)
		}
		consumed += asfObjectHeaderSize
		var og [16]byte
		copy(og[:], oh[:16])
		objSize := binary.LittleEndian.Uint64(oh[16:24])
		if objSize < asfObjectHeaderSize {
			return info, fmt.Errorf("asf: object size %d < %d", objSize, asfObjectHeaderSize)
		}
		payload := objSize - asfObjectHeaderSize
		if payload > maxASFObjectPayload {
			return info, fmt.Errorf("asf: object payload %d exceeds bound", payload)
		}
		if consumed+payload > headerPayload {
			return info, fmt.Errorf("asf: object size %d exceeds header bounds", objSize)
		}
		if og == asfGUIDFileProperties {
			if err := readASFFileProperties(r, payload, &info); err != nil {
				return info, err
			}
		} else if _, err := io.CopyN(io.Discard, r, int64(payload)); err != nil {
			return info, fmt.Errorf("asf: skip object: %w", err)
		}
		consumed += payload
	}
	// header 之后应是 Data 对象（Rust asf.rs 同序校验）。文件在 header 后
	// 即截断时忽略：时长仍然有效，探测本身不受影响。
	var dataHdr [asfObjectHeaderSize]byte
	if n, err := io.ReadFull(r, dataHdr[:]); err == nil && n == asfObjectHeaderSize {
		var dg [16]byte
		copy(dg[:], dataHdr[:16])
		if dg != asfGUIDData {
			return info, errors.New("asf: expected ASF Data object after header")
		}
	}
	return info, nil
}

// readASFFileProperties 读取 File Properties 对象的定长字段并跳过其余部分。
// payload 布局（相对对象头之后，定长 80 字节）：
//
//	file_id[16] file_size[u64] create_time[u64] data_packets_count[u64]
//	play_duration[u64@100ns] send_duration[u64] preroll[u64] flags[u32]
//	min_packet_size[u32] max_packet_size[u32] max_bitrate[u32]
func readASFFileProperties(r io.Reader, payload uint64, info *ASFFileInfo) error {
	if payload < asfFilePropertiesSize {
		return fmt.Errorf("asf: File Properties payload %d < %d", payload, asfFilePropertiesSize)
	}
	var buf [asfFilePropertiesSize]byte
	if _, err := io.ReadFull(r, buf[:]); err != nil {
		return fmt.Errorf("asf: File Properties: %w", err)
	}
	info.PacketCount = binary.LittleEndian.Uint64(buf[32:40])
	playTime100ns := binary.LittleEndian.Uint64(buf[40:48])
	preroll := binary.LittleEndian.Uint64(buf[56:64])
	info.PrerollMS = uint32(preroll & 0xFFFFFFFF)
	info.MinPacketSize = binary.LittleEndian.Uint32(buf[68:72])
	info.MaxPacketSize = binary.LittleEndian.Uint32(buf[72:76])
	if playTime100ns > 0 {
		if ms := playTime100ns / 10000; ms > uint64(info.PrerollMS) {
			info.PlayDurationMS = ms - uint64(info.PrerollMS)
		}
	}
	if rest := payload - asfFilePropertiesSize; rest > 0 {
		if _, err := io.CopyN(io.Discard, r, int64(rest)); err != nil {
			return fmt.Errorf("asf: File Properties tail: %w", err)
		}
	}
	return nil
}
