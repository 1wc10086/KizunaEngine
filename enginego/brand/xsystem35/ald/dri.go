// dri.go 对应上游 src/dri.c 与 src/dri.h：ALD 归档索引的读取和数据项定位。
//
// ALD 布局（全部小端）：
//
//	0x00  uint8[3]  偏移表长度（单位 256 字节，使用时左移 8 位）
//	0x03  uint8[3]  偏移表 + link 表的总长度（同样以 256 字节为单位）
//	      ...       偏移表：每项 3 字节，值是“数据项在文件中的偏移 >> 8”
//	ofssize  link 表：每项 3 字节 = 卷号（1 基）+ uint16 偏移表下标
//
// 数据项从 offset[no] 开始：前 8 字节是 uint32 ptr 和 uint32 size，
// 真实数据是 [ptr, ptr+size)。上游还把 data+16 当作 name 字段，但它从未被使用，
// 这里不保留。
//
// 只有第一个卷（*A.ALD）的 link 表会被读取（System 3.9 行为）；后续卷共享
// 同一张 link 表，各自提供偏移表。System 3.8 及更早版本依赖每卷独立的 link
// 表，Child Assassin（Alice CD 2.50）就是例子，上游为了兼容 3.9 放弃了它们。
package ald

import (
	"encoding/binary"
	"fmt"
	"os"
	"strings"
	"sync"

	"kizuna/enginego/core"
)

// drifiles 对应上游 struct _drifiles（dri.h）。
type drifiles struct {
	mmapped bool
	mmap    [DRIFileMAX]*mappedFile
	fnames  [DRIFileMAX]string
	nrFiles int      // link 表项数，即可被引用的最大文件数
	maxno   int      // 已见过的最大资源编号（0 基）
	link    []byte   // link 表
	offset  []uint32 // 每个资源在对应卷文件中的偏移
}

// get3B 对应 LittleEndian_get3B：读 3 字节小端整数。
//
// 上游对损坏的偏移表会越界读堆内存（未定义行为）；Go 里越界会 panic，
// 所以越界按 0 处理。0 偏移在 ALD 里等于“不存在”，与坏归档的实际效果一致。
func get3B(b []byte, off int) int {
	if off < 0 || off+3 > len(b) {
		return 0
	}
	return int(b[off]) | int(b[off+1])<<8 | int(b[off+2])<<16
}

// getW 对应 LittleEndian_getW：读 2 字节小端整数。
func getW(b []byte, off int) int {
	if off < 0 || off+2 > len(b) {
		return 0
	}
	return int(b[off]) | int(b[off+1])<<8
}

// getDW 对应 LittleEndian_getDW：读 4 字节小端整数。
func getDW(b []byte, off int) int {
	if off < 0 || off+4 > len(b) {
		return 0
	}
	return int(binary.LittleEndian.Uint32(b[off:]))
}

// readIndex 对应 dri.c 的 read_index：从第 volume 卷（1 基）读入索引。
//
// link 表只在第一次调用时读取；偏移表每卷都读，并且只更新属于本卷的条目。
// 因此多卷归档里 offset[no] 最终指向真正存放该资源的那个文件。
func readIndex(volume int, d *drifiles, fp *os.File) bool {
	st, err := fp.Stat()
	if err != nil {
		return false
	}
	filesize := st.Size()

	// 头 6 字节给出偏移表和 link 表的大小（单位 256 字节）。
	var hdr [6]byte
	if _, err := fp.ReadAt(hdr[:], 0); err != nil {
		return false
	}
	ofssize := get3B(hdr[:], 0) << 8
	linksize := (get3B(hdr[:], 3) << 8) - ofssize
	if ofssize <= 0 || linksize <= 0 || int64(ofssize)+int64(linksize) > filesize {
		return false
	}

	if d.link == nil {
		d.nrFiles = linksize / 3
		d.link = make([]byte, linksize)
		d.offset = make([]uint32, d.nrFiles)
		if _, err := fp.ReadAt(d.link, int64(ofssize)); err != nil {
			return false
		}
	}

	otbl := make([]byte, ofssize)
	if _, err := fp.ReadAt(otbl, 0); err != nil {
		return false
	}
	for i := 0; i < d.nrFiles; i++ {
		if int(d.link[i*3]) != volume {
			continue
		}
		if d.maxno < i {
			d.maxno = i
		}
		offsetIndex := getW(d.link, i*3+1)
		offset := uint32(get3B(otbl, offsetIndex*3)) << 8
		if int64(offset) >= int64(ofssize)+int64(linksize) {
			d.offset[i] = offset
		}
	}
	return true
}

// driInit 对应 dri_init：打开所有卷并建立索引。
//
// 与上游一样，卷号是 files 切片下标 + 1（空字符串代表该卷不存在，但仍占号）。
// 与上游不同的是出错不再直接退出进程，而是返回 error 交给调用方。
func driInit(files []string, useMMap bool) (_ *drifiles, err error) {
	d := &drifiles{}
	defer func() {
		if err != nil {
			d.unmapAll()
		}
	}()
	for i := 0; i < len(files); i++ {
		if i >= DRIFileMAX {
			// 上游 fnames[DRIFILEMAX] 定长，更多卷会越界写；这里直接截断。
			core.Logf("dri: too many ALD volumes, ignoring %q and later files", files[i])
			break
		}
		if files[i] == "" {
			continue
		}

		fp, err := os.Open(files[i])
		if err != nil {
			// 上游对任何一卷打开失败都 SYSERROR（退出）；Go 里交给调用方处理。
			return nil, fmt.Errorf("dri: open %s: %w", files[i], err)
		}
		ok := readIndex(i+1, d, fp)
		fp.Close()
		if !ok {
			// 只有 *A.ALD 的索引错误是致命的：有些游戏的 *[B-Z].ALD 是无效占位文件。
			if i == 0 {
				return nil, fmt.Errorf("dri: %s: not an ALD file", files[i])
			}
			core.Logf("%s: not an ALD file", files[i])
			continue
		}
		d.fnames[i] = files[i]

		if useMMap {
			m, merr := mapFile(files[i])
			if merr != nil {
				// 上游：use_mmap = d->mmapped = false; i = 0; “重试”。
				// 由于 for 的 i++，实际从下一卷继续，且先前已映射的卷不会被解映射
				//（上游在这条路径上泄漏映射）。Go 里把已映射的卷解映射，后续全部
				// 走文件 I/O，行为等价且不泄漏。
				core.Logf("dri: mmap %s failed: %v; falling back to file I/O", files[i], merr)
				useMMap = false
				d.mmapped = false
				d.unmapAll()
				continue
			}
			d.mmap[i] = m
			d.mmapped = true
		}
	}
	return d, nil
}

// unmapAll 解映射所有卷。上游没有对应函数（进程退出时由内核回收），
// 但 Go 的 syscall.Mmap 内存不受 GC 管理，必须显式解映射。
func (d *drifiles) unmapAll() {
	for i, m := range d.mmap {
		if m == nil {
			continue
		}
		unmapFile(m)
		d.mmap[i] = nil
	}
}

// driIsLinked 对应 dri_is_linked：资源编号存在且 link 表指向某个卷。
func driIsLinked(d *drifiles, no int) bool {
	return no >= 0 && no < d.nrFiles && d.link[no*3] != 0
}

// driExists 对应 dri_exists：资源已链接且偏移有效（偏移 0 表示无效）。
func driExists(d *drifiles, no int) bool {
	return driIsLinked(d, no) && d.offset[no] != 0
}

// warnMissingALD 对应 warn_missing_ald：缺失卷只警告一次。
// 上游弹 message box；这里写日志（宿主没有模态对话框的语义）。
var warnMissingALDOnce sync.Once

func warnMissingALD(d *drifiles, no int) {
	warnMissingALDOnce.Do(func() {
		vol := int(d.link[no*3])
		var msg string
		switch {
		case vol >= 1 && vol <= len(d.fnames) && d.fnames[vol-1] != "":
			msg = fmt.Sprintf("Cannot read resource #%d from %s.", no, d.fnames[vol-1])
		case d.fnames[0] != "":
			fname := d.fnames[0]
			// 用第一个卷的文件名推出缺失的卷名：把扩展名前的卷字母换掉。
			if p := strings.LastIndexByte(fname, '.'); p > 0 {
				b := []byte(fname)
				b[p-1] = byte('A' + vol - 1)
				fname = string(b)
			}
			msg = fmt.Sprintf("%s is not found.\nPlease make sure you have all .ALD files copied from the CD-ROM.", fname)
		default:
			msg = fmt.Sprintf("Cannot read resource #%d.", no)
		}
		core.Logf("%s", msg)
	})
}

// driGetdata 对应 dri_getdata：定位资源并返回 Data。
//
// mmap 模式下 Bytes 直接指向映射内存（零拷贝）；否则把整个数据项读进堆内存。
// 上游不检查数据项的 ptr/size 是否越界（坏归档会段错误），Go 里必须验证，
// 否则切片会 panic。
func driGetdata(d *drifiles, no int) *Data {
	if !driExists(d, no) {
		if driIsLinked(d, no) {
			warnMissingALD(d, no)
		}
		return nil
	}
	volume := int(d.link[no*3])

	if d.mmapped {
		m := d.mmap[volume-1]
		if m == nil {
			return nil
		}
		mapped := m.bytes()
		off := int(d.offset[no])
		if off < 0 || off >= len(mapped) {
			return nil
		}
		entry := mapped[off:]
		if len(entry) < 8 {
			return nil
		}
		ptr := getDW(entry, 0)
		size := getDW(entry, 4)
		if ptr < 0 || size < 0 || ptr > len(entry) || size > len(entry)-ptr {
			return nil
		}
		return &Data{Size: size, Bytes: entry[ptr : ptr+size], a: d}
	}

	fname := d.fnames[volume-1]
	if fname == "" {
		return nil
	}
	fp, err := os.Open(fname)
	if err != nil {
		return nil
	}
	defer fp.Close()

	off := int64(d.offset[no])
	var entryHeader [8]byte
	if _, err := fp.ReadAt(entryHeader[:], off); err != nil {
		return nil
	}
	ptr := getDW(entryHeader[:], 0)
	size := getDW(entryHeader[:], 4)
	// 上游 malloc(ptr+size) 后 fread(ptr+size-8)：
	// ptr+size < 8 会下溢成巨大长度而失败，== 8 时 fread(size=0) 也返回 0，
	// 两种情况都返回 NULL，所以这里统一拒绝 <= 8。
	st, err := fp.Stat()
	if err != nil || ptr < 8 || size <= 0 || ptr > int(^uint(0)>>1)-size ||
		int64(ptr+size) > st.Size()-off {
		return nil
	}
	buf := make([]byte, ptr+size)
	copy(buf, entryHeader[:])
	if _, err := fp.ReadAt(buf[8:], off+8); err != nil {
		return nil
	}
	return &Data{Size: size, Bytes: buf[ptr : ptr+size], raw: buf, a: d}
}
