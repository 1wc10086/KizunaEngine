package format

import (
	"encoding/binary"
	"fmt"
)

// Image 为行主序 RGBA8888、直通 alpha（非预乘），与本仓其它品牌约定一致。
// Rust 内部多为 BGRA 通道序/平面序，解码时逐像素交换 R/B 转为 RGBA，不做预乘/去预乘。
type Image struct {
	W, H                          int
	RGBA                          []byte
	sourceAlpha, sourceAlphaKnown bool
}

const (
	cmvsMaxDim     = 16384
	cmvsMaxBytes   = 512 << 20 // 512MiB
	cmvsMaxPayload = 512 << 20
)

// cmvsCheckSize 防恶意/损坏文件 OOM：任一边 >16384 或像素字节 >512MiB 直接报错。
func cmvsCheckSize(w, h int) error {
	if w <= 0 || h <= 0 || w > cmvsMaxDim || h > cmvsMaxDim {
		return fmt.Errorf("CMVS 图像尺寸越界: %dx%d", w, h)
	}
	if int64(w)*int64(h)*4 > cmvsMaxBytes {
		return fmt.Errorf("CMVS 图像像素字节超上限: %dx%d", w, h)
	}
	return nil
}

func cmvsU16At(b []byte, at int) (uint16, error) {
	if at < 0 || at+2 > len(b) {
		return 0, fmt.Errorf("CMVS 数据截断 u16@%d", at)
	}
	return binary.LittleEndian.Uint16(b[at:]), nil
}

func cmvsU32At(b []byte, at int) (uint32, error) {
	if at < 0 || at+4 > len(b) {
		return 0, fmt.Errorf("CMVS 数据截断 u32@%d", at)
	}
	return binary.LittleEndian.Uint32(b[at:]), nil
}

// cmvsRange 为通道数据在文件中的区间 [start,end)。
type cmvsRange struct{ start, end int }

func cmvsCeilDiv(a, b int) int {
	return (a + b - 1) / b
}

// DecodeImage 按魔数分派 PB3B/PB2A/JBP1/JBPD/JBPE。
func DecodeImage(data []byte) (*Image, error) {
	if len(data) >= 4 {
		switch string(data[:4]) {
		case "PB3B":
			return DecodePB3(data)
		case "PB2A":
			return DecodePB2(data)
		case "JBP1":
			return DecodeJBP1(data)
		case "JBPD", "JBPE":
			return DecodeJBPD(data)
		}
	}
	magic := make([]byte, 4)
	copy(magic, data)
	var hx string
	for _, c := range magic {
		hx += fmt.Sprintf("%02x", c)
	}
	return nil, fmt.Errorf("未知 CMVS 图像魔数 0x%s (%q)", hx, string(magic))
}

// DecodeResourceImage preserves the source channel layout for script queries
// and the blend selector. MSK intensities are luminance, not source alpha.
func DecodeResourceImage(data []byte, base *Image) (*Image, error) {
	if len(data) < 4 {
		return nil, fmt.Errorf("CMVS image is shorter than its magic")
	}
	var img *Image
	var err error
	var alpha bool
	switch string(data[:4]) {
	case "PB3B":
		head, err := pb3ParseHeader(data)
		if err != nil {
			return nil, err
		}
		if head.kind < 1 || head.kind > 8 {
			return nil, nil
		}
		if base != nil {
			img, err = DecodePB3WithBase(data, base)
		} else {
			img, err = DecodePB3(data)
		}
		if err != nil {
			return nil, err
		}
		alpha = head.bpp == 32
	case "PB2A":
		head, err := pb2ParseHeader(data)
		if err != nil {
			return nil, err
		}
		img, err = DecodePB2(data)
		if err != nil {
			return nil, err
		}
		alpha = head.bpp == 32 || head.kind == 5 || head.kind == 6
	case "MSK0":
		mask, err := DecodeMask(data)
		if err != nil {
			return nil, err
		}
		img = &Image{W: mask.W, H: mask.H, RGBA: make([]byte, len(mask.Alpha)*4)}
		for i, value := range mask.Alpha {
			offset := i * 4
			img.RGBA[offset], img.RGBA[offset+1], img.RGBA[offset+2], img.RGBA[offset+3] = value, value, value, 255
		}
	case "JBP1", "JBPD", "JBPE":
		return DecodeImage(data)
	case "\x89PNG":
		return nil, fmt.Errorf("CMVS window image PNG codec is unavailable")
	default:
		if string(data[:2]) == "BM" {
			return nil, fmt.Errorf("CMVS window image BMP codec is unavailable")
		}
		return nil, nil
	}
	img.SetSourceAlpha(alpha)
	return img, err
}

func (i *Image) SetSourceAlpha(alpha bool) {
	i.sourceAlpha, i.sourceAlphaKnown = alpha, true
}

func (i *Image) SourceAlpha() (hasAlpha, known bool) {
	return i.sourceAlpha, i.sourceAlphaKnown
}
