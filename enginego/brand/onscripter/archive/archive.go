// Package archive ports ONScripter's asset readers (BaseReader / DirectReader /
// SarReader / NsaReader). It is the only place that knows how a NScripter game
// stores its files: loose files, arc.sar, arc.nsa / arc<N>.nsa and
// <N>.ns2 archives, with NBZ / SPB / LZSS compression on top.
//
// 为什么单独成包：剧本解释器只需要"给我某个名字的文件字节"，不关心它来自
// 松散文件还是第几个归档。把查找顺序与解压都收在这里，运行时（runtime）与
// 宿主适配层（session）就不必重复实现，也不会因为某个品牌的归档格式变化
// 而改动解释器。
package archive

import (
	"compress/bzip2"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// 压缩类型，数值与原版 BaseReader.h 一致（文件头里直接存这些位）。
const (
	NoCompression   = 0
	SPBCompression  = 1
	LZSSCompression = 2
	NBZCompression  = 4
)

// 归档类型，数值与原版一致（SarReader::readArchive 按位判断）。
const (
	ArchiveTypeNone = 0
	ArchiveTypeSar  = 1
	ArchiveTypeNsa  = 2
	ArchiveTypeNs2  = 4 // NScr2.91 之后的新格式，扩展名 .ns2
)

// FileInfo 是归档目录里的一项。
type FileInfo struct {
	Name            string
	CompressionType int
	Offset          int64
	Length          int64
	OriginalLength  int64
}

// ArchiveInfo 是一个已打开的归档文件及其目录。
//
// 与原版的区别只是把 FILE* 换成 *os.File：Go 的文件句柄同时支持顺序读和
// ReadAt，解压时不再需要 fseek/fread 来回切换，也不会因为共享文件指针
// 而在并发读时互相踩踏（mu 串行化同一归档上的读取）。
type ArchiveInfo struct {
	mu         sync.Mutex
	File       *os.File
	FileName   string
	Files      []FileInfo
	BaseOffset int64
	fileIndex  map[string]int
}

// Close 释放归档句柄。
func (a *ArchiveInfo) Close() error {
	if a == nil || a.File == nil {
		return nil
	}
	err := a.File.Close()
	a.File = nil
	return err
}

// FindFile 在目录里按大小写不敏感的名字查找，返回下标或 -1。
func (a *ArchiveInfo) FindFile(name string) int {
	key := canonicalName(name)
	if a.fileIndex != nil {
		if i, ok := a.fileIndex[key]; ok {
			return i
		}
		return -1
	}
	for i := range a.Files {
		if a.Files[i].Name == key {
			return i
		}
	}
	return -1
}

func (a *ArchiveInfo) indexFiles() {
	a.fileIndex = make(map[string]int, len(a.Files))
	for i, file := range a.Files {
		key := canonicalName(file.Name)
		if _, exists := a.fileIndex[key]; !exists {
			// Original archive lookup uses the first entry on duplicate names.
			a.fileIndex[key] = i
		}
	}
}

// Reader 是原版 BaseReader 的接口。
type Reader interface {
	Open(name string) error
	Close() error
	ArchiveName() string
	NumFiles() int
	RegisterCompressionType(ext string, typ int)
	FileLength(name string) int64
	ReadFile(name string) []byte
}

// FileByIndexer 对应原版的 getFileByIndex；只有归档读者实现。
type FileByIndexer interface {
	FileByIndex(index int) (FileInfo, bool)
}

type compressionType struct {
	ext  string
	typ  int
	next *compressionType
}

// DirectReader 读取松散文件，也是 SarReader/NsaReader 的基类。
type DirectReader struct {
	// ArchivePath 是游戏目录，末尾不带分隔符。
	ArchivePath  string
	KeyTable     [256]byte
	KeyTableFlag bool

	rootCompression compressionType // 哨兵节点，与原版的 root_registered_compression_type 对应
	lastCompression *compressionType
}

// NewDirectReader 打开目录 path。keyTable 为 nil 时按恒等映射处理。
func NewDirectReader(path string, keyTable []byte) *DirectReader {
	d := &DirectReader{ArchivePath: path}
	if keyTable != nil {
		d.KeyTableFlag = true
		copy(d.KeyTable[:], keyTable)
	} else {
		for i := 0; i < 256; i++ {
			d.KeyTable[i] = byte(i)
		}
	}
	d.lastCompression = &d.rootCompression
	d.RegisterCompressionType("NBZ", NBZCompression)
	d.RegisterCompressionType("SPB", SPBCompression)
	d.RegisterCompressionType("JPG", NoCompression)
	d.RegisterCompressionType("GIF", NoCompression)
	return d
}

func (d *DirectReader) Open(string) error   { return nil }
func (d *DirectReader) Close() error        { return nil }
func (d *DirectReader) ArchiveName() string { return "direct" }
func (d *DirectReader) NumFiles() int       { return 0 }

// RegisterCompressionType 登记"扩展名 → 压缩类型"，顺序与原版一样按链表追加。
func (d *DirectReader) RegisterCompressionType(ext string, typ int) {
	d.lastCompression.next = &compressionType{ext: strings.ToUpper(ext), typ: typ}
	d.lastCompression = d.lastCompression.next
}

// registeredCompressionType 返回扩展名对应的压缩类型，未登记时是 NoCompression。
func (d *DirectReader) registeredCompressionType(name string) int {
	ext := ""
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		ext = strings.ToUpper(name[i+1:])
	}
	for c := d.rootCompression.next; c != nil; c = c.next {
		if c.ext == ext {
			return c.typ
		}
	}
	return NoCompression
}

// OpenRaw 按游戏目录解析大小写不敏感路径并打开文件。
func (d *DirectReader) OpenRaw(name string) (*os.File, error) {
	path := loosePath(d.ArchivePath, name)
	file, err := os.Open(path)
	if err != nil && errors.Is(err, os.ErrNotExist) {
		if folded := foldLoosePath(d.ArchivePath, name); folded != "" && folded != path {
			return os.Open(folded)
		}
	}
	return file, err
}

// ResolvePath 暴露大小写不敏感的路径解析（保存目录也可以复用）。
func (d *DirectReader) ResolvePath(name string) string {
	path := loosePath(d.ArchivePath, name)
	if _, err := os.Stat(path); err == nil {
		return path
	}
	if folded := foldLoosePath(d.ArchivePath, name); folded != "" {
		return folded
	}
	return path
}

func loosePath(root, name string) string {
	return filepath.Join(root, filepath.FromSlash(strings.ReplaceAll(name, "\\", "/")))
}

// Match one directory component at a time. Windows games often spell paths
// differently from the loose files on a case-sensitive device.
func foldLoosePath(root, name string) string {
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '/' || r == '\\' })
	cur := root
	for _, part := range parts {
		if part == "." {
			continue
		}
		entries, err := os.ReadDir(cur)
		if err != nil {
			return ""
		}
		match := ""
		for _, ent := range entries {
			if strings.EqualFold(ent.Name(), part) {
				match = ent.Name()
				break
			}
		}
		if match == "" {
			return ""
		}
		cur = filepath.Join(cur, match)
	}
	return cur
}

func (d *DirectReader) readChar(r io.Reader) (byte, error) {
	var b [1]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return 0, err
	}
	return d.KeyTable[b[0]], nil
}

func (d *DirectReader) readShort(r io.Reader) (uint16, error) {
	var b [2]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return 0, err
	}
	return uint16(d.KeyTable[b[0]])<<8 | uint16(d.KeyTable[b[1]]), nil
}

func (d *DirectReader) readLong(r io.Reader) (uint32, error) {
	var b [4]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return 0, err
	}
	return uint32(d.KeyTable[b[0]])<<24 | uint32(d.KeyTable[b[1]])<<16 |
		uint32(d.KeyTable[b[2]])<<8 | uint32(d.KeyTable[b[3]]), nil
}

// getFileHandle 解析文件、按扩展名决定压缩类型并给出解压后的长度。
func (d *DirectReader) getFileHandle(name string) (fp *os.File, compressionType int, length int64, err error) {
	fp, err = d.OpenRaw(name)
	if err != nil {
		return nil, NoCompression, 0, err
	}
	compressionType = d.registeredCompressionType(name)
	switch compressionType {
	case NBZCompression:
		var hdr [4]byte
		if _, rerr := io.ReadFull(fp, hdr[:]); rerr == nil {
			length = int64(binary.BigEndian.Uint32(hdr[:]))
		}
	case SPBCompression:
		if w, _ := d.readShort(fp); true {
			h, _ := d.readShort(fp)
			width := int64(w)
			height := int64(h)
			pad := (4 - width*3%4) % 4
			length = (width*3+pad)*height + 54
		}
	default:
		if st, serr := fp.Stat(); serr == nil {
			length = st.Size()
		}
	}
	// Raw reads have not moved the file position. NBZ and SPB decoders
	// seek to their own header before decoding.
	return fp, compressionType, length, nil
}

// FileLength 返回解压后的文件长度。
func (d *DirectReader) FileLength(name string) int64 {
	fp, _, length, err := d.getFileHandle(name)
	if err != nil {
		return 0
	}
	fp.Close()
	return length
}

// ReadFile 返回完整文件内容（解压后）。
func (d *DirectReader) ReadFile(name string) []byte {
	fp, compressionType, _, err := d.getFileHandle(name)
	if err != nil {
		return nil
	}
	defer fp.Close()
	return d.readFromHandle(fp, compressionType, name, nil)
}

// readFromHandle 按压缩类型读取；buf 非 nil 时尽量写进去（用于归档路径）。
func (d *DirectReader) readFromHandle(fp *os.File, compressionType int, name string, buf []byte) []byte {
	switch compressionType {
	case NBZCompression:
		return d.decodeNBZ(fp, 0)
	case SPBCompression:
		return d.decodeSPB(fp, 0)
	}
	if buf == nil {
		if st, err := fp.Stat(); err == nil {
			buf = make([]byte, st.Size())
		}
	}
	n, _ := io.ReadFull(fp, buf)
	buf = buf[:n]
	if d.KeyTableFlag {
		for i := range buf {
			buf[i] = d.KeyTable[buf[i]]
		}
	}
	return buf
}

// getbit 按位读取，状态存在 bitState 里（原版是 DirectReader 的成员；这里显式
// 传状态，解压函数之间不会互相污染）。
type bitState struct {
	bits  int
	word  uint32
	raw   [4096]byte
	len   int
	count int
}

func (d *DirectReader) getbit(fp *os.File, st *bitState, n int) int {
	// SPB and LZSS request at most eight bits. Read complete bytes into a
	// reservoir, then consume the requested prefix in one operation.
	for st.bits < n {
		if st.len == st.count {
			st.len, _ = fp.Read(st.raw[:])
			st.count = 0
			if st.len == 0 {
				return -1
			}
		}
		st.word = st.word<<8 | uint32(d.KeyTable[st.raw[st.count]])
		st.count++
		st.bits += 8
	}
	st.bits -= n
	return int(st.word>>st.bits) & ((1 << n) - 1)
}

// decodeNBZ 解 BZip2：前 4 字节是原始长度，后面是标准 bz2 流。
func (d *DirectReader) decodeNBZ(fp *os.File, offset int64) []byte {
	if d.KeyTableFlag {
		return nil
	}
	if _, err := fp.Seek(offset, io.SeekStart); err != nil {
		return nil
	}
	var hdr [4]byte
	if _, err := io.ReadFull(fp, hdr[:]); err != nil {
		return nil
	}
	original := binary.BigEndian.Uint32(hdr[:])
	zr := bzip2.NewReader(fp)
	out := make([]byte, 0, original)
	buf := make([]byte, 64<<10)
	for uint32(len(out)) < original {
		want := int(original) - len(out)
		if want > len(buf) {
			want = len(buf)
		}
		n, err := zr.Read(buf[:want])
		out = append(out, buf[:n]...)
		if err != nil {
			break
		}
	}
	return out
}

// decodeSPB 解原版的 SPB 位图压缩，输出一个 24bpp BMP。
//
// 这里刻意输出 BMP 而不是直接给 Surface：归档层不应该依赖渲染层，
// 图像加载器统一按 BMP 解码，SPB 与松散 .bmp 走同一条路径。
func (d *DirectReader) decodeSPB(fp *os.File, offset int64) []byte {
	if _, err := fp.Seek(offset, io.SeekStart); err != nil {
		return nil
	}
	st := &bitState{}
	width, _ := d.readShort(fp)
	height, _ := d.readShort(fp)
	w, h := int(width), int(height)
	if w <= 0 || h <= 0 || w > 8192 || h > 8192 {
		return nil
	}
	widthPad := (4 - w*3%4) % 4
	total := (w*3+widthPad)*h + 54
	buf := make([]byte, total)
	// BMP 头（与原版逐字段一致）。
	buf[0], buf[1] = 'B', 'M'
	binary.LittleEndian.PutUint32(buf[2:], uint32(total))
	binary.LittleEndian.PutUint32(buf[10:], 54)
	binary.LittleEndian.PutUint32(buf[14:], 40)
	binary.LittleEndian.PutUint32(buf[18:], uint32(w))
	binary.LittleEndian.PutUint32(buf[22:], uint32(h))
	binary.LittleEndian.PutUint16(buf[26:], 1)
	binary.LittleEndian.PutUint16(buf[28:], 24)
	binary.LittleEndian.PutUint32(buf[34:], uint32(total-54))

	body := buf[54:]
	plane := make([]byte, w*h)
	for i := 0; i < 3; i++ {
		count := 0
		c := d.getbit(fp, st, 8)
		if c < 0 {
			return nil
		}
		plane[count] = byte(c)
		count++
		for count < w*h {
			n := d.getbit(fp, st, 3)
			if n < 0 {
				return nil
			}
			if n == 0 {
				for k := 0; k < 4 && count < w*h; k++ {
					plane[count] = byte(c)
					count++
				}
				continue
			}
			m := 0
			if n == 7 {
				tail := d.getbit(fp, st, 1)
				if tail < 0 {
					return nil
				}
				m = tail + 1
			} else {
				m = n + 2
			}
			for j := 0; j < 4; j++ {
				if m == 8 {
					c = d.getbit(fp, st, 8)
					if c < 0 {
						return nil
					}
				} else {
					k := d.getbit(fp, st, m)
					if k < 0 {
						return nil
					}
					if k&1 != 0 {
						c += (k >> 1) + 1
					} else {
						c -= k >> 1
					}
				}
				if count < len(plane) {
					plane[count] = byte(c)
					count++
				}
			}
		}

		pbuf := (h-1)*(w*3+widthPad) + i
		ps := 0
		for j := 0; j < h; j++ {
			if j&1 != 0 {
				for k := 0; k < w; k++ {
					body[pbuf] = plane[ps]
					ps++
					pbuf -= 3
				}
				pbuf -= w*3 + widthPad - 3
			} else {
				for k := 0; k < w; k++ {
					body[pbuf] = plane[ps]
					ps++
					pbuf += 3
				}
				pbuf -= w*3 + widthPad + 3
			}
		}
	}
	return buf
}

// decodeLZSS 解归档内的 LZSS 数据（EI=8, EJ=4, P=1）。
func (d *DirectReader) decodeLZSS(ai *ArchiveInfo, no int, buf []byte) int {
	const (
		EI = 8
		EJ = 4
		P  = 1
		N  = 1 << EI
		F  = (1 << EJ) + P
	)
	fi := ai.Files[no]
	if _, err := ai.File.Seek(fi.Offset, io.SeekStart); err != nil {
		return 0
	}
	st := &bitState{}
	window := make([]byte, N)
	r := N - F
	count := 0
	for int64(count) < fi.OriginalLength {
		if d.getbit(ai.File, st, 1) != 0 {
			c := d.getbit(ai.File, st, 8)
			if c < 0 || count >= len(buf) {
				break
			}
			buf[count] = byte(c)
			count++
			window[r] = byte(c)
			r = (r + 1) & (N - 1)
		} else {
			i := d.getbit(ai.File, st, EI)
			j := d.getbit(ai.File, st, EJ)
			if i < 0 || j < 0 {
				break
			}
			for k := 0; k <= j+1; k++ {
				c := window[(i+k)&(N-1)]
				if count >= len(buf) {
					break
				}
				buf[count] = c
				count++
				window[r] = c
				r = (r + 1) & (N - 1)
			}
		}
	}
	return count
}

// canonicalName 是归档查找用的名字规范：大写并把 '/' 变成 '\\'。
func canonicalName(name string) string {
	b := []byte(name)
	for i := range b {
		if b[i] >= 'a' && b[i] <= 'z' {
			b[i] -= 'a' - 'A'
		} else if b[i] == '/' {
			b[i] = '\\'
		}
	}
	return string(b)
}

var errArchiveNotFound = errors.New("archive: file not found")

// Ensure FileInfo 在错误信息里可读。
func (f FileInfo) String() string {
	return fmt.Sprintf("%s (offset=%d length=%d)", f.Name, f.Offset, f.Length)
}
