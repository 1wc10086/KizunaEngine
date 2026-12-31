package archive

import (
	"bufio"
	"io"
	"os"
)

// SarReader 读取 .sar 归档（ONScripter 的 SarReader）。
//
// 多个归档可以叠加打开，查找按打开顺序进行；松散文件永远优先于归档，
// 这样汉化/补丁可以直接把文件丢进游戏目录而不必重打包。
type SarReader struct {
	*DirectReader
	Archives []*ArchiveInfo
}

// NewSarReader 创建读者；path 是游戏目录。
func NewSarReader(path string, keyTable []byte) *SarReader {
	return &SarReader{DirectReader: NewDirectReader(path, keyTable)}
}

// Open 打开一个 .sar 归档并追加到查找链。
func (s *SarReader) Open(name string) error {
	fp, err := s.OpenRaw(name)
	if err != nil {
		return err
	}
	ai := &ArchiveInfo{File: fp, FileName: name}
	if err := s.readArchive(ai, ArchiveTypeSar, 0); err != nil {
		fp.Close()
		return err
	}
	s.Archives = append(s.Archives, ai)
	return nil
}

// readArchive 解析归档头。
//
// offset 是 ns2/ns3 命令需要的头部偏移（原版用 "for commands ns2 and ns3"）。
func (s *SarReader) readArchive(ai *ArchiveInfo, archiveType int, offset int64) error {
	if offset > 0 {
		if _, err := ai.File.Seek(offset, io.SeekStart); err != nil {
			return err
		}
	}
	// The header is parsed byte by byte, so buffer it to avoid thousands
	// of file reads on Android shared storage.
	header := bufio.NewReaderSize(ai.File, 32<<10)
	if archiveType == ArchiveTypeNs2 {
		// NS2：头部先是 base_offset（字节序与文件相反），随后是
		// "文件名" + 4 字节长度，不记录文件数量，必须读到不是引号为止。
		base, err := s.readLong(header)
		if err != nil {
			return err
		}
		ai.BaseOffset = int64(swapLong(base)) + offset
		cur := ai.BaseOffset
		for {
			ch, err := s.readChar(header)
			if err != nil || ch != '"' {
				break
			}
			var name []byte
			for {
				ch, err = s.readChar(header)
				if err != nil || ch == '"' {
					break
				}
				if ch >= 'a' && ch <= 'z' {
					ch -= 'a' - 'A'
				}
				name = append(name, ch)
			}
			if err != nil {
				break
			}
			length, err := s.readLong(header)
			if err != nil {
				break
			}
			length = swapLong(length)
			ai.Files = append(ai.Files, FileInfo{
				Name:            string(name),
				CompressionType: s.registeredCompressionType(string(name)),
				Offset:          cur,
				Length:          int64(length),
				OriginalLength:  int64(length),
			})
			cur += int64(length)
		}
		ai.indexFiles()
		return nil
	}

	// 旧式 NSA/SAR：文件数、数据区起点，然后每个文件
	// 文件名(0 结尾) + 压缩类型(仅 NSA) + 偏移 + 长度 + 原始长度(仅 NSA)。
	numFiles, err := s.readShort(header)
	if err != nil {
		return err
	}
	base, err := s.readLong(header)
	if err != nil {
		return err
	}
	ai.BaseOffset = int64(base) + offset
	ai.Files = make([]FileInfo, int(numFiles))
	for i := 0; i < int(numFiles); i++ {
		var name []byte
		for {
			ch, err := s.readChar(header)
			if err != nil {
				return err
			}
			if ch == 0 {
				break
			}
			if ch >= 'a' && ch <= 'z' {
				ch -= 'a' - 'A'
			}
			name = append(name, ch)
		}
		compression := NoCompression
		if archiveType == ArchiveTypeNsa {
			ch, err := s.readChar(header)
			if err != nil {
				return err
			}
			compression = int(ch)
		}
		fileOffset, err := s.readLong(header)
		if err != nil {
			return err
		}
		length, err := s.readLong(header)
		if err != nil {
			return err
		}
		original := int64(length)
		if archiveType == ArchiveTypeNsa {
			orig, err := s.readLong(header)
			if err != nil {
				return err
			}
			original = int64(orig)
		}
		fi := FileInfo{
			Name:            string(name),
			CompressionType: compression,
			Offset:          int64(fileOffset) + ai.BaseOffset,
			Length:          int64(length),
			OriginalLength:  original,
		}
		if fi.CompressionType == NoCompression {
			fi.CompressionType = s.registeredCompressionType(fi.Name)
		}
		// NBZ/SPB 的真实长度要读文件头才能知道；在启动阶段对成千上万个
		// 条目做随机读会非常慢，所以与原版一样推迟到第一次使用时再算。
		if fi.CompressionType == NBZCompression || fi.CompressionType == SPBCompression {
			fi.OriginalLength = 0
		}
		ai.Files[i] = fi
	}
	ai.indexFiles()
	return nil
}

// Close 关闭所有归档。
func (s *SarReader) Close() error {
	var first error
	for _, ai := range s.Archives {
		if err := ai.Close(); err != nil && first == nil {
			first = err
		}
	}
	s.Archives = nil
	return first
}

func (s *SarReader) ArchiveName() string { return "sar" }

func (s *SarReader) NumFiles() int {
	total := 0
	for _, ai := range s.Archives {
		total += len(ai.Files)
	}
	return total
}

// getIndexFromFile 在归档目录里查找；大小写不敏感且把 '/' 当作 '\\'。
func (s *SarReader) getIndexFromFile(ai *ArchiveInfo, name string) int {
	return ai.FindFile(name)
}

func (s *SarReader) decompressedFileLength(typ int, fp *os.File, offset int64) int64 {
	if _, err := fp.Seek(offset, io.SeekStart); err != nil {
		return 0
	}
	switch typ {
	case NBZCompression:
		v, err := s.readLong(fp)
		if err != nil {
			return 0
		}
		return int64(v)
	case SPBCompression:
		w, err := s.readShort(fp)
		if err != nil {
			return 0
		}
		h, err := s.readShort(fp)
		if err != nil {
			return 0
		}
		width, height := int64(w), int64(h)
		pad := (4 - width*3%4) % 4
		return (width*3+pad)*height + 54
	}
	return 0
}

func (s *SarReader) fileLengthSub(ai *ArchiveInfo, name string) int64 {
	ai.mu.Lock()
	defer ai.mu.Unlock()
	idx := s.getIndexFromFile(ai, name)
	if idx < 0 {
		return 0
	}
	fi := &ai.Files[idx]
	if fi.OriginalLength != 0 {
		return fi.OriginalLength
	}
	typ := fi.CompressionType
	if typ == NoCompression {
		typ = s.registeredCompressionType(name)
	}
	if typ == NBZCompression || typ == SPBCompression {
		fi.OriginalLength = s.decompressedFileLength(typ, ai.File, fi.Offset)
	}
	return fi.OriginalLength
}

// FileLength 先查松散文件，再按归档顺序查。
func (s *SarReader) FileLength(name string) int64 {
	if length := s.DirectReader.FileLength(name); length != 0 {
		return length
	}
	return s.sarLength(name)
}

func (s *SarReader) sarLength(name string) int64 {
	for _, ai := range s.Archives {
		if length := s.fileLengthSub(ai, name); length != 0 {
			return length
		}
	}
	return 0
}

// readFileSub 从单个归档读取（调用方已持有 ai.mu）。
func (s *SarReader) readFileSub(ai *ArchiveInfo, name string) []byte {
	idx := s.getIndexFromFile(ai, name)
	if idx < 0 {
		return nil
	}
	fi := ai.Files[idx]
	typ := fi.CompressionType
	if typ == NoCompression {
		typ = s.registeredCompressionType(name)
	}
	switch typ {
	case NBZCompression:
		return s.decodeNBZ(ai.File, fi.Offset)
	case LZSSCompression:
		buf := make([]byte, fi.OriginalLength)
		n := s.decodeLZSS(ai, idx, buf)
		return buf[:n]
	case SPBCompression:
		return s.decodeSPB(ai.File, fi.Offset)
	}
	buf := make([]byte, fi.Length)
	n, _ := ai.File.ReadAt(buf, fi.Offset)
	buf = buf[:n]
	if s.KeyTableFlag {
		for i := range buf {
			buf[i] = s.KeyTable[buf[i]]
		}
	}
	return buf
}

func (s *SarReader) readFileLocked(ai *ArchiveInfo, name string) []byte {
	ai.mu.Lock()
	defer ai.mu.Unlock()
	return s.readFileSub(ai, name)
}

// ReadFile 先查松散文件，再按归档顺序查。
func (s *SarReader) ReadFile(name string) []byte {
	if data := s.DirectReader.ReadFile(name); data != nil {
		return data
	}
	return s.readSar(name)
}

func (s *SarReader) readSar(name string) []byte {
	for _, ai := range s.Archives {
		if data := s.readFileLocked(ai, name); data != nil {
			return data
		}
	}
	return nil
}

// FileByIndex 按全局序号返回文件信息（画廊/调试用）。
func (s *SarReader) FileByIndex(index int) (FileInfo, bool) {
	for _, ai := range s.Archives {
		if index < len(ai.Files) {
			return ai.Files[index], true
		}
		index -= len(ai.Files)
	}
	return FileInfo{}, false
}

// swapLong 32 位字节序反转。
func swapLong(v uint32) uint32 {
	return v>>24 | (v>>8)&0xff00 | (v<<8)&0xff0000 | v<<24
}

// swapShort 16 位字节序反转。
func swapShort(v uint16) uint16 {
	return v>>8 | v<<8
}
