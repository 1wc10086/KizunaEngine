// 对应 Rust runtime/save.rs 的存档缩略图配置、重采样和装载。
package session

import (
	"encoding/binary"
	"fmt"

	"kizuna/enginego/brand/cmvs/format"
)

const maxSaveThumbnailSize = 4096

type saveThumbnailConfig struct {
	width, height int
}

func (s *Session) hasThumbnailConfig() bool {
	config := s.thumbnailConfig
	return config != nil && config.width != 0 && config.height != 0
}

func (s *Session) cmdThumbnailConfig(c *callCtx) (bool, error) {
	args, err := c.args(2)
	if err != nil {
		return false, err
	}
	if args[0] > maxSaveThumbnailSize || args[1] > maxSaveThumbnailSize {
		return false, fmt.Errorf("cmvs: save thumbnail dimensions exceed 4096")
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	s.thumbnailConfig = &saveThumbnailConfig{width: int(args[0]), height: int(args[1])}
	return false, nil
}

func (s *Session) cmdBuildThumbnail(c *callCtx) (bool, error) {
	config := s.thumbnailConfig
	if config == nil {
		return false, fmt.Errorf("cmvs: save thumbnail size was not configured")
	}
	var result *format.Image
	if s.hasThumbnailConfig() {
		frame := s.captureFrameImage()
		result = scaleSaveThumbnail(frame, config.width, config.height)
	}
	if _, err := c.finish(0); err != nil {
		return false, err
	}
	s.saveThumbnail = result
	return false, nil
}

func (s *Session) captureFrameImage() *format.Image {
	w, h := s.screenW, s.screenH
	pixels := make([]byte, w*h*4)
	s.composeFrameLocked(pixels)
	return &format.Image{W: w, H: h, RGBA: pixels}
}

func scaleSaveThumbnail(src *format.Image, width, height int) *format.Image {
	out := &format.Image{W: width, H: height, RGBA: make([]byte, width*height*4)}
	// 原版缩小时按 10 位定点坐标取整数区域平均，放大时取最近像素。
	start := func(index, sourceSize, destinationSize int) int {
		if sourceSize < destinationSize {
			return index * sourceSize / destinationSize
		}
		step := int64(sourceSize) * 1024 / int64(destinationSize)
		return int(int64(index) * step / 1024)
	}
	boxW, boxH := max(1, src.W/width), max(1, src.H/height)
	for y := range height {
		y0 := start(y, src.H, height)
		y1 := min(y0+boxH, src.H)
		for x := range width {
			x0 := start(x, src.W, width)
			x1 := min(x0+boxW, src.W)
			count := uint64((y1 - y0) * (x1 - x0))
			if count == 0 {
				continue
			}
			var r, g, b uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					at := (sy*src.W + sx) * 4
					r += uint64(src.RGBA[at])
					g += uint64(src.RGBA[at+1])
					b += uint64(src.RGBA[at+2])
				}
			}
			at := (y*width + x) * 4
			out.RGBA[at] = byte(r / count)
			out.RGBA[at+1] = byte(g / count)
			out.RGBA[at+2] = byte(b / count)
			out.RGBA[at+3] = 255
		}
	}
	return out
}

func decodeSaveThumbnailBMP(data []byte) (*format.Image, error) {
	if len(data) < 54 || string(data[:2]) != "BM" ||
		binary.LittleEndian.Uint16(data[28:]) != 24 || binary.LittleEndian.Uint32(data[30:]) != 0 {
		return nil, fmt.Errorf("cmvs: save thumbnail is not an uncompressed 24-bit BMP")
	}
	width := binary.LittleEndian.Uint32(data[18:])
	height := binary.LittleEndian.Uint32(data[22:])
	if width == 0 || height == 0 || width > maxSaveThumbnailSize || height > maxSaveThumbnailSize {
		return nil, fmt.Errorf("cmvs: save thumbnail BMP dimensions are out of range")
	}
	stride := int((3*width + 3) &^ 3)
	offset := uint64(binary.LittleEndian.Uint32(data[10:]))
	if offset+uint64(stride)*uint64(height) > uint64(len(data)) {
		return nil, fmt.Errorf("cmvs: truncated save thumbnail BMP")
	}
	pixels := make([]byte, int(width*height)*4)
	for y := range int(height) {
		row := int(offset) + stride*(int(height)-1-y)
		for x := range int(width) {
			src := row + 3*x
			dst := 4 * (y*int(width) + x)
			pixels[dst], pixels[dst+1], pixels[dst+2], pixels[dst+3] = data[src+2], data[src+1], data[src], 255
		}
	}
	image := &format.Image{W: int(width), H: int(height), RGBA: pixels}
	image.SetSourceAlpha(false)
	return image, nil
}

func (s *Session) nativeSaveThumbnail(fileNumber int, header []byte) (*format.Image, error) {
	if binary.LittleEndian.Uint16(header[548:]) == 0 {
		return nil, nil
	}
	packed := binary.LittleEndian.Uint32(header[564:])
	if packed == 0 {
		if s.family == format.SaveFamilyCVNS {
			return nil, nil
		}
		config := s.thumbnailConfig
		if config == nil {
			return nil, fmt.Errorf("cmvs: save thumbnail dimensions are unknown")
		}
		pixels := make([]byte, config.width*config.height*4)
		for i := 3; i < len(pixels); i += 4 {
			pixels[i] = 255
		}
		return &format.Image{W: config.width, H: config.height, RGBA: pixels}, nil
	}
	// 缩略图位于快照之后。只读到第二段结尾，避免加载整个原生存档。
	end := uint64(nativeSlotHeaderSize) + uint64(binary.LittleEndian.Uint32(header[560:])) + uint64(packed)
	if end > 64*1024*1024 {
		return nil, fmt.Errorf("cmvs: save thumbnail container exceeds 64 MiB")
	}
	raw, err := s.readNativeSlotHeader(fileNumber, int(end))
	if err != nil {
		return nil, err
	}
	_, bmp, err := format.DecodeSaveAuxiliary(raw, s.family)
	if err != nil || len(bmp) == 0 {
		return nil, err
	}
	return decodeSaveThumbnailBMP(bmp)
}

func (s *Session) installSaveThumbnail(c *callCtx, args []uint32, image *format.Image) error {
	if c.cmd == 0x5ac {
		return s.cvnsScene().installCapturedImage(args[1], image)
	}
	childrenSlot := int32(args[2])
	objectSlot := uint8(args[1])
	var obj *sceneObject
	if childrenSlot < 0 {
		obj = newSceneObject()
		s.scene.Objects[objectSlot] = obj
	} else if parent := s.scene.Objects[objectSlot]; parent != nil && childrenSlot < s.childSlotLimit() {
		id := uint16(childrenSlot)
		obj = parent.Children[id]
		if obj == nil {
			if parent.Children == nil {
				parent.Children = make(map[uint16]*sceneObject)
			}
			obj = newSceneObject()
			parent.Children[id] = obj
		}
	}
	if obj != nil {
		obj.Image, obj.ImageName, obj.ImageFilter = image, nil, nil
		s.beatDirty()
	}
	return nil
}
