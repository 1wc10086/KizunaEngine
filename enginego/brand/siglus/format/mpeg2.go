package format

import (
	"io"
	"os"
)

// MPEG-1/2 序列头探测（crates/siglus_assets/src/mpeg2.rs）。
//
// Siglus 作品除了 OMV 还会附带 MPEG-PS 影片（.mpg）。Flutter 侧的 fvp
// 能解这类流，Go 只需要给出宽高与帧率，供宿主选择视频 surface 尺寸与
// 播放节拍。不做整帧解码：那是平台解码器的工作，用 Go 解只会更慢。

type MPEGSeqHeader struct {
	Width              uint16
	Height             uint16
	AspectRatioCode    uint8
	FrameRateCode      uint8
	BitRate            uint32
	VBVBufferSize      uint16
	ConstrainedParams  bool
}

// MPEGFPSFromCode 把 frame_rate_code 换成名义帧率（ISO/IEC 11172-2 表 6-4）。
func MPEGFPSFromCode(code uint8) (float32, bool) {
	switch code {
	case 1:
		return 24000.0 / 1001.0, true
	case 2:
		return 24.0, true
	case 3:
		return 25.0, true
	case 4:
		return 30000.0 / 1001.0, true
	case 5:
		return 30.0, true
	case 6:
		return 50.0, true
	case 7:
		return 60000.0 / 1001.0, true
	case 8:
		return 60.0, true
	}
	return 0, false
}

// MPEGFindSequenceHeader 在前缀数据里找 00 00 01 B3 并解析。
//
// 边界条件照抄原实现：`i+4 < len` 才比较（末尾 4 字节不会被当作起始码），
// `i+12 <= len` 才解析（起始码后至少 8 字节）。这两条不对称检查是原作者
// 为了让"恰好截断在起始码中"的缓冲安全失败而定的，别改成统一条件。
func MPEGFindSequenceHeader(data []byte) (MPEGSeqHeader, bool) {
	i := 0
	for i+4 < len(data) {
		if data[i] == 0 && data[i+1] == 0 && data[i+2] == 1 && data[i+3] == 0xB3 {
			if i+12 <= len(data) {
				return mpegParseSequenceHeader(data[i+4:])
			}
			return MPEGSeqHeader{}, false
		}
		i++
	}
	return MPEGSeqHeader{}, false
}

func mpegParseSequenceHeader(p []byte) (MPEGSeqHeader, bool) {
	// width:12 | height:12 | aspect:4 | frame_rate:4 | bit_rate:18 | marker:1 |
	// vbv:10 | constrained:1
	if len(p) < 8 {
		return MPEGSeqHeader{}, false
	}
	width := uint16(p[0])<<4 | uint16(p[1])>>4
	height := uint16(p[1]&0x0F)<<8 | uint16(p[2])
	aspect := (p[3] >> 4) & 0xF
	frameRate := p[3] & 0xF
	bitRate := uint32(p[4])<<10 | uint32(p[5])<<2 | uint32(p[6])>>6
	marker := (p[6] >> 5) & 1
	// marker 位必须是 1：为 0 说明这不是真正的序列头（例如 0xB3 出现在
	// 压缩数据内部），继续猜只会给出错误的宽高。
	if marker != 1 {
		return MPEGSeqHeader{}, false
	}
	vbv := uint16(p[6]&0x1F)<<5 | uint16(p[7])>>3
	constrained := (p[7]>>2)&1 != 0
	return MPEGSeqHeader{
		Width: width, Height: height,
		AspectRatioCode: aspect, FrameRateCode: frameRate,
		BitRate: bitRate, VBVBufferSize: vbv,
		ConstrainedParams: constrained,
	}, true
}

// MPEGProbeFile 读文件前 min(maxScan, size) 字节后探测。
//
// 只读前缀而不是整文件：影片动辄几十 MB，包体分析需要的信息只在最前面。
func MPEGProbeFile(path string, maxScan int) (MPEGSeqHeader, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return MPEGSeqHeader{}, false, err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return MPEGSeqHeader{}, false, err
	}
	n := int64(maxScan)
	if n > stat.Size() {
		n = stat.Size()
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(f, buf); err != nil {
		return MPEGSeqHeader{}, false, err
	}
	h, ok := MPEGFindSequenceHeader(buf)
	return h, ok, nil
}
