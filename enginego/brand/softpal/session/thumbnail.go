package session

import (
	"encoding/binary"
	"io"
	"os"

	"kizuna/enginego/brand/softpal/format"
	"kizuna/enginego/brand/softpal/vm"
)

const thumbnailTag = "KZTH"
const thumbnailLimit = 512

func (s *Session) captureThumbnailLocked() vm.Thumbnail {
	width, height := s.info.Width, s.info.Height
	if s.listDisplayed {
		w, h, block := s.thumbnailGeometry()
		if pixels := s.sampleRetainedListLocked(w, h, block); pixels != nil {
			return vm.Thumbnail{Width: int32(w), Height: int32(h), RGBA: pixels}
		}
	}
	return s.makeThumbnailLocked(s.previousPixelsLocked(), width, height)
}

func (s *Session) makeThumbnailLocked(srcPixels []byte, width, height int) vm.Thumbnail {
	if width <= 0 || height <= 0 || int64(width)*int64(height)*4 != int64(len(srcPixels)) {
		return vm.Thumbnail{}
	}
	w, h, block := s.thumbnailGeometry()
	pixels := make([]byte,w*h*4)
	for y:=0; y<h; y++ {
		sy:=(y/block*block)*height/h
		for x:=0; x<w; x++ {
			sx:=(x/block*block)*width/w
			src,dst := (sy*width+sx)*4,(y*w+x)*4
			copy(pixels[dst:dst+4], srcPixels[src:src+4])
		}
	}
	return vm.Thumbnail{Width:int32(w),Height:int32(h),RGBA:pixels}
}

func (s *Session) thumbnailGeometry() (w, h, block int) {
	size := s.machine.Save.ThumbnailSize
	w, h = int(size[0]), int(size[1])
	if w <= 0 || h <= 0 {
		w, h = 128, 72
	}
	w, h = min(w, thumbnailLimit), min(h, thumbnailLimit)
	block = 1
	if s.machine.Save.MosaicEnabled {
		block = 6
	}
	return
}

func appendThumbnail(data []byte, image vm.Thumbnail) []byte {
	if len(image.RGBA)==0 { return data }
	data=append(data,thumbnailTag...)
	data=binary.LittleEndian.AppendUint32(data,uint32(image.Width))
	data=binary.LittleEndian.AppendUint32(data,uint32(image.Height))
	return append(data,image.RGBA...)
}

func (s *Session) loadThumbnailLocked(slot int32) vm.Thumbnail {
	if slot < -1 || slot >= saveSlotCount {
		return vm.Thumbnail{}
	}
	path,err:=s.findSlotFile(slot)
	if err!=nil { return vm.Thumbnail{} }
	file,err:=os.Open(path)
	if err!=nil { return vm.Thumbnail{} }
	defer file.Close()
	header:=make([]byte,format.NativeSaveHeaderSize)
	n,_:=io.ReadFull(file,header)
	if n<saveHeaderLen { return vm.Thumbnail{} }
	if string(header[:4])==saveMagic {
		offset := int64(saveHeaderLen)+int64(binary.LittleEndian.Uint32(header[8:]))+int64(binary.LittleEndian.Uint32(header[20:]))
		var info [12]byte
		if _,err:=file.ReadAt(info[:],offset);err!=nil || string(info[:4])!=thumbnailTag {
			return vm.Thumbnail{}
		}
		w,h := binary.LittleEndian.Uint32(info[4:]),binary.LittleEndian.Uint32(info[8:])
		return readThumbnail(file,offset+12,int(w),int(h))
	}
	if s.nativeKoikake || isReferenceSlot(file) {
		if info,ok:=format.ParseNativeSaveHeader(header[:n],s.nls);ok && info.PixelBytes!=0 {
			return readThumbnail(file,format.NativeSaveHeaderSize,info.Width,info.Height)
		}
		if preview, ok := readReferenceSlotPreview(file); ok && preview.width > 0 && preview.height > 0 {
			return readThumbnail(file, preview.pixelsAt, preview.width, preview.height)
		}
	}
	return vm.Thumbnail{}
}

func readThumbnail(file *os.File, offset int64, width,height int) vm.Thumbnail {
	if width<=0 || height<=0 || width>thumbnailLimit || height>thumbnailLimit {
		return vm.Thumbnail{}
	}
	pixels:=make([]byte,width*height*4)
	if _,err:=file.ReadAt(pixels,offset);err!=nil {
		return vm.Thumbnail{}
	}
	return vm.Thumbnail{Width:int32(width),Height:int32(height),RGBA:pixels}
}
