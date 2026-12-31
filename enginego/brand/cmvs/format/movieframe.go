// CMV 像素帧复用 JBP1/JBPD 解码器。CMV9 静态块只解码一次。
package format

import (
	"fmt"
	"io"
)

type CmvFrameReader struct {
	Info *MovieInfo
	base *Image
	mask []byte
	mgv  *mgvFrameReader
}

func (m *CmvFrameReader) Decode(src io.ReaderAt, frame uint32) (*Image, error) {
	info := m.Info
	var image *Image
	var err error
	switch info.Kind {
	case "MGV1":
		if m.mgv == nil {
			m.mgv = &mgvFrameReader{}
		}
		return m.mgv.decode(src, info, frame)
	case "CMV3", "CMV4", "CMV6", "CMV8":
		entry, e := info.CheckCMVFrame(frame)
		if e != nil {
			return nil, e
		}
		data, e := cpzReadRange(src, entry.FileOffset(info), uint64(entry.StoredSize))
		if e != nil {
			return nil, e
		}
		if info.JBP1 {
			image, err = DecodeJBP1(data)
		} else {
			image, err = cmvsDecodeJbpdInner(data, info.Alpha)
		}
	case "CMV9":
		entry, ok := info.VideoEntry(frame)
		if !ok || entry.StoredSize > movieMaxPayload {
			return nil, fmt.Errorf("CMV9 frame index is not a bounded video entry")
		}
		if m.base == nil {
			if err := m.readBase(src); err != nil {
				return nil, err
			}
		}
		data, e := cpzReadRange(src, entry.FileOffset(info), uint64(entry.StoredSize))
		if e != nil {
			return nil, e
		}
		mask := &cmvsJbpdMask{mask: m.mask, baseW: info.Width, baseH: info.Height, hasBase: true}
		image, err = cmvsDecodeJbpdMasked(data, false, mask, m.base)
	default:
		return nil, fmt.Errorf("unsupported CMV frame kind %s", info.Kind)
	}
	if err != nil {
		return nil, err
	}
	if image.W != info.Width || image.H != info.Height {
		return nil, fmt.Errorf("decoded frame dimensions differ from CMV index")
	}
	return image, nil
}

func (m *CmvFrameReader) readBase(src io.ReaderAt) error {
	info := m.Info
	if info.BaseSize < 8 || info.BaseSize > movieMaxPayload {
		return fmt.Errorf("invalid CMV9 static block size")
	}
	raw, err := cpzReadRange(src, uint64(info.BaseOffset), uint64(info.BaseSize))
	if err != nil {
		return err
	}
	cols, rows := (info.Width+15)/16, (info.Height+15)/16
	grid := movieLe32(raw, 4)
	end := 8 + (cols*rows+7)/8
	if int(grid&0xffff) != cols || int(grid>>16) != rows || end > len(raw) {
		return fmt.Errorf("CMV9 static grid differs from the frame dimensions")
	}
	mask := &cmvsJbpdMask{mask: raw[8:end], staticBlocks: true}
	image, err := cmvsDecodeJbpdMasked(raw[end:], false, mask, nil)
	if err != nil {
		return err
	}
	if image.W != info.Width || image.H != info.Height {
		return fmt.Errorf("CMV9 static image dimensions differ from the index")
	}
	m.base, m.mask = image, append([]byte(nil), mask.mask...)
	return nil
}

// Finish 检查 MGV 是否有超出名义帧表的包，并完成最后的参考帧解码。
func (m *CmvFrameReader) Finish(src io.ReaderAt) error {
	if m.Info.Kind != "MGV1" {
		return nil
	}
	if _, err := m.Decode(src, m.Info.Frames-1); err != nil {
		return err
	}
	if _, err := m.mgv.ogg.packet(src, m.Info); err != io.EOF {
		if err != nil {
			return err
		}
		return fmt.Errorf("MGV video has packets beyond the frame table")
	}
	return nil
}
