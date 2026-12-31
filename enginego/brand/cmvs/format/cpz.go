package format

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
)

// Entry 是归档内一条资源的位置信息。Name 为原始字节（通常 SJIS），不做任何解码。
// CPZ 资源在盘上不压缩（仅加密），故 Size==Packed；两者都保留是为了与上层
// “声明大小 vs 盘上大小”的校验习惯对齐。
type Entry struct {
	Name   []byte
	Offset uint64
	Size   uint64
	Packed uint64
}

// Archive 保存一份 CPZ 索引。播放会话按条目读取文件，归档编辑器还需要原始字节。
type Archive struct {
	Version int // 1,2,3,5,6,7
	Path    string
	Entries []Entry

	data       []byte
	fileSize   uint64
	infos      []entryInfo
	exact      map[string]int // 精确名 -> 索引，-1 表示精确重名（视为找不到）
	folded     map[string]int // 原生查找键 -> 归档中第一个匹配的索引
	keys       cpzKeys        // CPZ5/6/7
	cipher     *resourceCipher
	encMode    uint32
	dirCount   uint32
	cpz5Mode   Cpz5Mode
	cpz7Params Cpz7Params
}

type entryInfo struct {
	entry    Entry
	checksum uint32 // 盘上（加密后）字节的校验和；CPZ1 无（忽略）
	cryptKey uint32 // CPZ2/3 每资源密钥（已解掩码）
	dirKey   uint32 // CPZ5/6/7
	fileKey  uint32 // CPZ5/6/7
}

// Cpz7Params 对应 Rust Cpz7Parameters，字段顺序也按 Rust 的 [u32;4] 顺序排列
// （位置字面量与 Rust From<[u32;4]> 一致）。全部为 0 是默认参数（AOITORI 即用默认）。
type Cpz7Params struct {
	DirectoryKey uint32 // Rust directory_step_xor：与 0x10fb562a 异或得目录块种子步长
	FileKey      uint32 // Rust file_step_xor：与 0x0139fa9b 异或得文件块种子步长
	IndexSeed    uint32 // Rust seed_add：加到头派生 seed 上
	ResourceKey  uint32 // Rust resource_seed_xor：参与每资源种子的派生
}

func (p Cpz7Params) isZero() bool { return p == Cpz7Params{} }

// Cpz5Mode 对应 Rust Cpz5Mode（打包模式 5..9）。OpenArchive 默认按 Rust 顺序
// 9,8,7,6,5 逐一试解、第一个结构自洽者胜出；已知模式时可用 OpenArchiveWithCpz5Mode。
type Cpz5Mode int

const (
	Cpz5Mode5 Cpz5Mode = 5
	Cpz5Mode6 Cpz5Mode = 6
	Cpz5Mode7 Cpz5Mode = 7
	Cpz5Mode8 Cpz5Mode = 8
	Cpz5Mode9 Cpz5Mode = 9 // Rust 的 #[default]，亦为自动探测的第一个候选
)

// DetectArchive 按前四字节魔数返回版本号，未知/截断返回 0。
func DetectArchive(data []byte) int {
	if len(data) < 4 {
		return 0
	}
	switch string(data[:4]) {
	case "CPZ1":
		return 1
	case "CPZ2":
		return 2
	case "CPZ3":
		return 3
	case "CPZ5":
		return 5
	case "CPZ6":
		return 6
	case "CPZ7":
		return 7
	}
	return 0
}

// OpenArchive 读入整份文件并解析索引（CPZ5 时自动探测打包模式，CPZ7 用默认参数）。
func OpenArchive(path string) (*Archive, error) {
	return openArchive(path, Cpz7Params{}, nil)
}

// OpenArchiveWithParams 同 OpenArchive，但为 CPZ7 归档提供非默认参数；
// 对非 CPZ7 归档传入非零参数直接报错（与 Rust read_with_cpz7_parameters 一致）。
func OpenArchiveWithParams(path string, p Cpz7Params) (*Archive, error) {
	return openArchive(path, p, nil)
}

// OpenArchiveWithCpz5Mode 用已知打包模式打开 CPZ5（非 CPZ5 归档报错）。
func OpenArchiveWithCpz5Mode(path string, mode Cpz5Mode) (*Archive, error) {
	if mode < Cpz5Mode5 || mode > Cpz5Mode9 {
		return nil, errors.New("unsupported CPZ5 packing mode")
	}
	return openArchive(path, Cpz7Params{}, &mode)
}

// OpenIndexedArchive 用于播放。只在打开时读取索引，按需读取资源，以免大型图像包占满设备内存。
func OpenIndexedArchive(path string, params Cpz7Params, mode Cpz5Mode) (*Archive, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	var header [72]byte
	n, err := file.ReadAt(header[:], 0)
	if err != nil && err != io.EOF {
		return nil, err
	}
	var override *Cpz5Mode
	if DetectArchive(header[:n]) == 5 && mode >= Cpz5Mode5 && mode <= Cpz5Mode9 {
		override = &mode
	}
	a := &Archive{Path: path, fileSize: uint64(info.Size())}
	if err := a.parseArchive(file, header[:n], params, override); err != nil {
		return nil, err
	}
	return a, nil
}

func openArchive(path string, params Cpz7Params, cpz5Mode *Cpz5Mode) (*Archive, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	a := &Archive{Path: path, data: data, fileSize: uint64(len(data))}
	if err := a.parseArchive(bytes.NewReader(data), data, params, cpz5Mode); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *Archive) parseArchive(source io.ReaderAt, header []byte, params Cpz7Params, mode *Cpz5Mode) error {
	version := DetectArchive(header)
	if version == 0 {
		if len(header) >= 4 {
			return fmt.Errorf("unknown CPZ signature: %q", string(header[:4]))
		}
		return errors.New("truncated CPZ signature")
	}
	if version != 7 && !params.isZero() {
		return errors.New("CPZ7 parameters cannot be used with a non-CPZ7 archive")
	}
	if mode != nil && version != 5 {
		return errors.New("CPZ5 packing mode requires a CPZ5 archive")
	}
	a.Version = version
	var err error
	switch version {
	case 1:
		err = a.parseCpz1(source, header)
	case 2:
		err = a.parseCpz2(source, header)
	case 3:
		err = a.parseCpz3(source, header)
	case 5:
		err = a.parseCpz5(source, header, mode)
	case 6:
		err = a.parseCpz6(source, header)
	case 7:
		err = a.parseCpz7(source, header, params)
	}
	if err != nil {
		return err
	}
	a.finalize()
	return nil
}

func cpzReadRange(source io.ReaderAt, offset, size uint64) ([]byte, error) {
	out := make([]byte, int(size))
	if size == 0 {
		return out, nil
	}
	if _, err := source.ReadAt(out, int64(offset)); err != nil {
		return nil, err
	}
	return out, nil
}

func (a *Archive) finalize() {
	a.Entries = make([]Entry, len(a.infos))
	a.exact = make(map[string]int, len(a.infos))
	a.folded = make(map[string]int, len(a.infos))
	for i, info := range a.infos {
		a.Entries[i] = info.entry
		key := string(info.entry.Name)
		if _, dup := a.exact[key]; dup {
			a.exact[key] = -1
		} else {
			a.exact[key] = i
		}
		fk := key
		if a.Version <= 2 {
			fk = string(foldSJISName(info.entry.Name))
		}
		if _, ok := a.folded[fk]; !ok {
			a.folded[fk] = i
		}
	}
}

// foldSJISName 只折叠 ASCII A-Z；遇 SJIS 首字节(0x81-0x9f/0xe0-0xfc)跳过其尾字节——
// 尾字节即便等于 ASCII 字母也不折叠，否则会把双字节字符误判成别的名。
func foldSJISName(name []byte) []byte {
	out := append([]byte(nil), name...)
	i := 0
	for i < len(out) {
		b := out[i]
		if (b >= 0x81 && b <= 0x9f) || (b >= 0xe0 && b <= 0xfc) {
			i += 2
			continue
		}
		if b >= 'A' && b <= 'Z' {
			out[i] = b + ('a' - 'A')
		}
		i++
	}
	return out
}

// Lookup 按任务约定的统一规则查找：精确匹配优先（唯一精确名直接命中）；
// 精确名重复出现视为找不到（不回退折叠）；否则用 SJIS 感知 ASCII 折叠取第一个匹配。
// 注：这有意比 Rust 各版本 lookup 的细微差别（CPZ1/2 双边折叠、CPZ3/5/6/7 只折查询侧
// 且带 64 字节名长限）更宽容，引擎按文件名大小写不敏感地找资源时更省事。
func (a *Archive) Lookup(name []byte) (Entry, bool) {
	if a == nil {
		return Entry{}, false
	}
	if a.exact != nil {
		if idx, ok := a.exact[string(name)]; ok {
			if idx < 0 {
				return Entry{}, false
			}
			return a.Entries[idx], true
		}
		folded := foldSJISName(name)
		for _, entry := range a.Entries {
			if bytes.Equal(foldSJISName(entry.Name), folded) {
				return entry, true
			}
		}
		return Entry{}, false
	}
	// 手工构造的 Archive（无索引表）回退为线性扫描 a.Entries。
	exactCount, exactIdx := 0, -1
	for i, e := range a.Entries {
		if bytes.Equal(e.Name, name) {
			exactCount++
			exactIdx = i
		}
	}
	if exactCount == 1 {
		return a.Entries[exactIdx], true
	}
	if exactCount > 1 {
		return Entry{}, false
	}
	folded := foldSJISName(name)
	for _, e := range a.Entries {
		if bytes.Equal(foldSJISName(e.Name), folded) {
			return e, true
		}
	}
	return Entry{}, false
}

// ReadRuntime follows archive order even when multiple directories contain the
// same basename. The index already selects the original entry, so a second
// linear search by offset would only add work to each cache miss.
func (a *Archive) ReadRuntime(name []byte) ([]byte, bool, error) {
	if (a.Version == 3 || a.Version == 5 || a.Version == 6) && len(name) >= 64 ||
		a.Version == 7 && len(name) > 4096 || bytes.IndexByte(name, 0) >= 0 {
		return nil, false, fmt.Errorf("invalid CPZ%d runtime resource name", a.Version)
	}
	index, found := a.folded[string(foldSJISName(name))]
	if !found {
		return nil, false, nil
	}
	data, err := a.readEntryIndex(index)
	return data, true, err
}

// Read 按名读取并解密一条资源；找不到即报错。
func (a *Archive) Read(name []byte) ([]byte, error) {
	e, ok := a.Lookup(name)
	if !ok {
		return nil, fmt.Errorf("cpz entry not found: %q", string(name))
	}
	return a.ReadEntry(e)
}

// ReadEntry 按打开时的版本路径解包一条资源：先对盘上字节验校验和（CPZ1 无校验和可验），
// 再解密。entry 必须来自本归档的 Entries/Lookup（按 内容+偏移+尺寸 反查内部密钥）。
// 超过 512MiB、越界或校验不符一律报错。注意 CPZ 资源本身不再做 LZSS/DEFLATE——
// Rust 的 cpzN 路径只有解密，内层压缩（若有）由更上层按资源类型处理。
func (a *Archive) ReadEntry(e Entry) ([]byte, error) {
	if a == nil {
		return nil, errors.New("nil archive")
	}
	idx := -1
	for i, info := range a.infos {
		ie := info.entry
		if ie.Offset == e.Offset && ie.Size == e.Size && ie.Packed == e.Packed && bytes.Equal(ie.Name, e.Name) {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, errors.New("entry not found in archive")
	}
	return a.readEntryIndex(idx)
}

func (a *Archive) readEntryIndex(idx int) ([]byte, error) {
	info := &a.infos[idx]
	e := info.entry
	if e.Size > maxPayload {
		return nil, errors.New("CPZ resource exceeds allocation limit")
	}
	if e.Offset > a.fileSize || e.Size > a.fileSize-e.Offset {
		return nil, errors.New("CPZ resource exceeds archive length")
	}
	var source io.ReaderAt
	if a.data != nil {
		source = bytes.NewReader(a.data)
	} else {
		file, err := os.Open(a.Path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		source = file
	}
	raw, err := cpzReadRange(source, e.Offset, e.Size)
	if err != nil {
		return nil, err
	}
	switch a.Version {
	case 1:
		cpz1Crypt(raw)
	case 2:
		if cpz3Checksum(raw) != info.checksum {
			return nil, errors.New("CPZ2 resource checksum mismatch")
		}
		cpz2CryptDecrypt(raw, info.cryptKey)
	case 3:
		if cpz3Checksum(raw) != info.checksum {
			return nil, errors.New("CPZ3 resource checksum mismatch")
		}
		cpz3CryptDecrypt(raw, info.cryptKey)
	case 5, 6, 7:
		// 校验和覆盖的是盘上（加密后）字节，故必须在解密前算/比。
		if dataChecksum(raw) != info.checksum {
			return nil, fmt.Errorf("CPZ%d resource checksum mismatch", a.Version)
		}
		if a.encMode == 1 {
			if a.cipher == nil {
				return nil, errors.New("CPZ resource cipher not initialized")
			}
			a.cipher.decrypt(raw, a.resourceSeed(info))
		}
	default:
		return nil, fmt.Errorf("unsupported CPZ version: %d", a.Version)
	}
	return raw, nil
}

func (a *Archive) resourceSeed(info *entryInfo) uint32 {
	sum := info.dirKey + info.fileKey
	switch a.Version {
	case 5:
		return (a.keys.key ^ sum) + a.dirCount + 0xa3d61785
	case 6:
		return a.keys.seed ^ ((a.keys.key ^ sum) + a.dirCount + 0xa3d61785)
	case 7:
		// 此处常量是 0xa3c61785（与 CPZ5/6 的 0xa3d61785 差一个 nibble，别抄混）。
		return a.keys.seed ^ ((((a.keys.key ^ sum) + a.dirCount) ^ a.cpz7Params.ResourceKey) + 0xa3c61785)
	}
	return 0
}

// ---------- 通用小工具 ----------

func safeWord(b []byte, off int) (uint32, error) {
	if off < 0 || off+4 > len(b) {
		return 0, errors.New("truncated CPZ field")
	}
	return wordLE(b[off:]), nil
}

func flatDataOffset(headerSize int, fileCount, indexBytes uint32, fileBytes uint64) (uint64, error) {
	dataOffset := uint64(headerSize) + uint64(indexBytes)
	if dataOffset > fileBytes {
		return 0, errors.New("CPZ index exceeds archive length")
	}
	if uint64(fileCount)*25 > uint64(indexBytes) {
		return 0, errors.New("CPZ file records cannot fit in declared index")
	}
	return dataOffset, nil
}

// parseFlatRecords 解析 CPZ1/2/3 共用的可变长扁平记录：
// [len][size][offsetLow][..][checksum][key][name\0...]。只用低 32 位偏移（高位字忽略）。
// maxName>=0 时额外要求名称非空且不超过 maxName（CPZ3 的 4096 规则）。
func parseFlatRecords(idx []byte, fileCount uint32, dataOffset, fileBytes uint64, maxName int) ([]entryInfo, []uint32, error) {
	var infos []entryInfo
	var rawKeys []uint32
	off := 0
	for n := uint32(0); n < fileCount; n++ {
		remaining := idx[off:]
		if len(remaining) < 25 {
			return nil, nil, errors.New("truncated CPZ file record")
		}
		length := int(wordLE(remaining))
		if length < 25 || length > len(remaining) {
			return nil, nil, errors.New("CPZ record exceeds index or is too short")
		}
		rec := remaining[:length]
		nameBytes := rec[24:]
		end := bytes.IndexByte(nameBytes, 0)
		if end < 0 {
			return nil, nil, errors.New("unterminated CPZ filename")
		}
		if end == 0 || (maxName >= 0 && end > maxName) {
			return nil, nil, errors.New("invalid CPZ filename length")
		}
		size := uint64(wordLE(rec[4:]))
		abs := dataOffset + uint64(wordLE(rec[8:]))
		if abs+size > fileBytes {
			return nil, nil, errors.New("CPZ resource exceeds archive length")
		}
		name := append([]byte(nil), nameBytes[:end]...)
		infos = append(infos, entryInfo{
			entry:    Entry{Name: name, Offset: abs, Size: size, Packed: size},
			checksum: wordLE(rec[16:]),
		})
		rawKeys = append(rawKeys, wordLE(rec[20:]))
		off += length
	}
	return infos, rawKeys, nil
}

func recordSlice(block []byte, off, minimum int) ([]byte, error) {
	lengthWord, err := safeWord(block, off)
	if err != nil {
		return nil, err
	}
	length := int(lengthWord)
	if length < minimum {
		return nil, errors.New("CPZ record is too short")
	}
	if off+length < off || off+length > len(block) {
		return nil, errors.New("CPZ record exceeds its index block")
	}
	return block[off : off+length], nil
}

func nameFromRecord(rec []byte, nameOff int) ([]byte, error) {
	rest := rec[nameOff:]
	end := bytes.IndexByte(rest, 0)
	if end < 0 {
		return nil, errors.New("unterminated CPZ filename")
	}
	if end > 4096 {
		return nil, errors.New("CPZ filename exceeds research limit")
	}
	return append([]byte(nil), rest[:end]...), nil
}

type cpzDir struct {
	name   []byte
	count  uint32
	offset int
	key    uint32
}

// parseDirRecords 解析 CPZ5/6/7 的目录记录：[len][count][offset][key][name\0...]，
// 并要求记录总长恰好铺满整个目录块、首目录偏移为 0（无未分配前缀）。
func parseDirRecords(dirs []byte, dirCount uint32, filesLen int) ([]cpzDir, error) {
	var out []cpzDir
	off := 0
	for n := uint32(0); n < dirCount; n++ {
		rec, err := recordSlice(dirs, off, 17)
		if err != nil {
			return nil, err
		}
		name, err := nameFromRecord(rec, 16)
		if err != nil {
			return nil, err
		}
		out = append(out, cpzDir{
			name:   name,
			count:  wordLE(rec[4:]),
			offset: int(wordLE(rec[8:])),
			key:    wordLE(rec[12:]),
		})
		off += len(rec)
	}
	if off != len(dirs) {
		return nil, errors.New("CPZ directory count/length mismatch")
	}
	if (len(out) > 0 && out[0].offset != 0) || (len(out) == 0 && filesLen != 0) {
		return nil, errors.New("CPZ file index has an unassigned prefix")
	}
	return out, nil
}

// dirBlock 返回第 i 个目录的文件块切片（以下一目录偏移或文件块尾为界）。
func dirBlock(files []byte, dirs []cpzDir, i int) ([]byte, error) {
	start := dirs[i].offset
	end := len(files)
	if i+1 < len(dirs) {
		end = dirs[i+1].offset
	}
	if start < 0 || start > end || end > len(files) {
		return nil, errors.New("invalid CPZ directory file-index offsets")
	}
	return files[start:end], nil
}

// ---------- CPZ1 ----------

func (a *Archive) parseCpz1(source io.ReaderAt, data []byte) error {
	if len(data) < 16 || string(data[:4]) != "CPZ1" {
		return errors.New("expected 16-byte CPZ1 header")
	}
	fileCount := wordLE(data[4:])
	indexBytes := wordLE(data[8:])
	dataOffset, err := flatDataOffset(16, fileCount, indexBytes, a.fileSize)
	if err != nil {
		return err
	}
	if uint64(indexBytes) > maxPayload || fileCount > 1_000_000 {
		return errors.New("CPZ1 index exceeds allocation limit")
	}
	idx, err := cpzReadRange(source, 16, uint64(indexBytes))
	if err != nil {
		return err
	}
	cpz1Crypt(idx)
	infos, _, err := parseFlatRecords(idx, fileCount, dataOffset, a.fileSize, -1)
	if err != nil {
		return err
	}
	a.infos = infos
	return nil
}

// ---------- CPZ2 ----------

const (
	cpz2IndexKeyMask uint32 = 0x77777777 ^ 0x37a9f45b
	cpz2FileKeyMask  uint32 = 0x796c3afd
)

func (a *Archive) parseCpz2(source io.ReaderAt, data []byte) error {
	if len(data) < 20 || string(data[:4]) != "CPZ2" {
		return errors.New("expected 20-byte CPZ2 header")
	}
	fileCount := wordLE(data[4:]) ^ 0xe47c59f3
	indexBytes := wordLE(data[8:]) ^ 0x3f71de2a
	dataOffset, err := flatDataOffset(20, fileCount, indexBytes, a.fileSize)
	if err != nil {
		return err
	}
	if uint64(indexBytes) > maxPayload || fileCount > 1_000_000 {
		return errors.New("CPZ2 index exceeds allocation limit")
	}
	idx, err := cpzReadRange(source, 20, uint64(indexBytes))
	if err != nil {
		return err
	}
	if cpz3Checksum(idx) != wordLE(data[12:]) {
		return errors.New("CPZ2 index checksum mismatch")
	}
	cpz2CryptDecrypt(idx, wordLE(data[16:])^cpz2IndexKeyMask)
	infos, rawKeys, err := parseFlatRecords(idx, fileCount, dataOffset, a.fileSize, -1)
	if err != nil {
		return err
	}
	for i := range infos {
		infos[i].cryptKey = rawKeys[i] ^ cpz2FileKeyMask
	}
	a.infos = infos
	return nil
}

// ---------- CPZ3 ----------

const (
	cpz3IndexKeyMask uint32 = 0xdddddddd ^ 0x7bf4a539
	cpz3FileKeyMask  uint32 = 0xc7f5da63
)

func (a *Archive) parseCpz3(source io.ReaderAt, data []byte) error {
	if len(data) < 20 || string(data[:4]) != "CPZ3" {
		return errors.New("expected 20-byte CPZ3 header")
	}
	fileCount := wordLE(data[4:]) ^ 0x5e9c4f37
	indexBytes := wordLE(data[8:]) ^ 0xf32aed17
	if uint64(fileCount)*25 > uint64(indexBytes) {
		return errors.New("CPZ3 file records cannot fit in declared index")
	}
	dataOffset := uint64(20) + uint64(indexBytes)
	if dataOffset > a.fileSize {
		return errors.New("CPZ3 index exceeds archive length")
	}
	if uint64(indexBytes) > maxPayload || fileCount > 1_000_000 {
		return errors.New("CPZ3 index exceeds allocation limit")
	}
	idx, err := cpzReadRange(source, 20, uint64(indexBytes))
	if err != nil {
		return err
	}
	if cpz3Checksum(idx) != wordLE(data[12:]) {
		return errors.New("CPZ3 index checksum mismatch")
	}
	cpz3CryptDecrypt(idx, wordLE(data[16:])^cpz3IndexKeyMask)
	infos, rawKeys, err := parseFlatRecords(idx, fileCount, dataOffset, a.fileSize, 4096)
	if err != nil {
		return err
	}
	for i := range infos {
		infos[i].cryptKey = rawKeys[i] ^ cpz3FileKeyMask
	}
	a.infos = infos
	return nil
}

// ---------- CPZ5 ----------

var cpz5LateTable = [96]byte{
	0x89, 0xf0, 0x90, 0xcd, 0x82, 0xb7, 0x82, 0xe9, 0x88, 0xab, 0x82, 0xa2, 0x8e, 0x71, 0x82, 0xcd,
	0x83, 0x8a, 0x83, 0x52, 0x82, 0xaa, 0x82, 0xa8, 0x8e, 0x64, 0x92, 0x75, 0x82, 0xab, 0x82, 0xb5,
	0x82, 0xbf, 0x82, 0xe1, 0x82, 0xa2, 0x82, 0xdc, 0x82, 0xb7, 0x81, 0x42, 0x83, 0x81, 0x83, 0x62,
	0x81, 0x49, 0x82, 0xa9, 0x82, 0xed, 0x82, 0xa2, 0x82, 0xa2, 0x82, 0xc6, 0x82, 0xa9, 0x8c, 0xbe,
	0x82, 0xc1, 0x82, 0xc4, 0x82, 0xe0, 0x8b, 0x96, 0x82, 0xb5, 0x82, 0xc4, 0x82, 0xa0, 0x82, 0xb0,
	0x82, 0xc8, 0x82, 0xa2, 0x82, 0xf1, 0x82, 0xbe, 0x82, 0xa9, 0x82, 0xe7, 0x82, 0x9f, 0x81, 0x49,
}

type dirFileLayout struct {
	dirCount     uint32
	dirIdxBytes  uint32
	fileIdxBytes uint32
	encMode      uint32
	dataOffset   uint64
}

func cpz5TableBytes(mode Cpz5Mode) []byte {
	if mode < 8 {
		return cpzTableBytes[:]
	}
	return cpz5LateTable[:]
}

func cpz5Multiplier(mode Cpz5Mode) uint32 {
	if mode == Cpz5Mode9 {
		return 0x1a740235
	}
	return 0x1a743125
}

func cpz5KeysForMode(mode Cpz5Mode, header []byte) cpzKeys {
	masks := [4]uint32{0x43de7c19, 0xcc65f415, 0xd016a93c, 0x97a3ba9a}
	var input [4]uint32
	for i := 0; i < 4; i++ {
		input[i] = wordLE(header[32+4*i:]) ^ masks[i]
	}
	var initial [4]uint32
	switch mode {
	case Cpz5Mode5:
		initial = [4]uint32{0xc74a2b01, 0xe7c8ab8f, 0xd8bedc4e, 0x7302a4c5}
	case Cpz5Mode6:
		initial = [4]uint32{0xa79463f9, 0xb6e755c5, 0xc696af21, 0x6983e978}
	case Cpz5Mode7:
		initial = [4]uint32{0x63fe9a7c, 0xc2b93e98, 0xef91ba5c, 0x72c9a82e}
	case Cpz5Mode8:
		initial = [4]uint32{0x64fe9a8c, 0xc2f93ea8, 0xef81ba5d, 0x92c8a72f}
	case Cpz5Mode9:
		initial = [4]uint32{0x53fe9b2c, 0xf2c93ea8, 0xee81ba59, 0xa2c8973e}
	}
	s := customDigest(input, initial)
	var digest [4]uint32
	switch mode {
	case Cpz5Mode5:
		digest = [4]uint32{s[3], s[1], s[2], s[0]}
	case Cpz5Mode6:
		digest = [4]uint32{s[1], s[2], s[3], s[0]}
	case Cpz5Mode7:
		digest = [4]uint32{s[1] + 0x45876329, s[2] ^ 0x54f36d6c, s[3] + 0x4387a749, s[0] ^ 0xe3f9a742}
	case Cpz5Mode8:
		digest = [4]uint32{s[1] ^ 0x49876325, s[2] + 0x54f46d7c, s[3] ^ 0xac7958b7, s[0] + 0x1c0638bd}
	case Cpz5Mode9:
		digest = [4]uint32{s[1] ^ 0x49875325, s[2] + 0x54f46d7d, s[3] ^ 0xad7948b7, s[0] + 0x1d0638ad}
	}
	return cpzKeys{key: wordLE(header[48:]) ^ 0xae7d39bf, seed: 0, digest: digest}
}

func cpz5OuterIndex(b []byte, mode Cpz5Mode, key uint32) {
	// 与通用 outerIndexCrypt 的差别：加法常量、尾字节移位（用尾内下标倒数）与减数都不同。
	key ^= 0x3795b39a
	tb := cpz5TableBytes(mode)
	var table [24]uint32
	for i := 0; i < 24; i++ {
		table[i] = wordLE(tb[4*i:]) - key
	}
	shift := int(((key ^ (key >> 8) ^ (key >> 16) ^ (key >> 24) ^ 0xfffffffb) & 15) + 7)
	flag := 5
	nWords := len(b) / 4
	for w := 0; w < nWords; w++ {
		off := w * 4
		value := rotateRight32((wordLE(b[off:])^table[flag])+0x784c5962, shift) + 0x01010101
		putWordLE(b[off:], value)
		flag = (flag + 1) % 24
	}
	sub := byte(0x79)
	if mode == Cpz5Mode9 {
		sub = 0x73
	}
	tailLen := len(b) - nWords*4
	for i := 0; i < tailLen; i++ {
		pos := nWords*4 + i
		b[pos] = (b[pos] ^ byte(table[flag]>>(4*(tailLen-i)))) - sub
		flag = (flag + 1) % 24
	}
}

func rotateRight32(v uint32, shift int) uint32 {
	return (v >> shift) | (v << (32 - shift))
}

type cpz5Decoded struct {
	infos  []entryInfo
	keys   cpzKeys
	cipher resourceCipher
}

func decodeCpz5(work []byte, header []byte, layout dirFileLayout, fileBytes uint64, mode Cpz5Mode) (cpz5Decoded, error) {
	keys := cpz5KeysForMode(mode, header)
	cpz5OuterIndex(work, mode, keys.key)
	dirsBytes := work[:layout.dirIdxBytes]
	filesBytes := work[layout.dirIdxBytes:]
	subDir := substitutionTable(keys.key, keys.digest[1], cpz5Multiplier(mode))
	directoryIndexCore(dirsBytes, subDir, keys.directoryKey(), 0x10fb562a)
	dirs, err := parseDirRecords(dirsBytes, layout.dirCount, len(filesBytes))
	if err != nil {
		return cpz5Decoded{}, err
	}
	var infos []entryInfo
	for i, dir := range dirs {
		block, err := dirBlock(filesBytes, dirs, i)
		if err != nil {
			return cpz5Decoded{}, err
		}
		if uint64(dir.count)*25 > uint64(len(block)) || uint64(len(infos))+uint64(dir.count) > 1_000_000 {
			return cpz5Decoded{}, errors.New("CPZ5 file count exceeds index or research limit")
		}
		fk := [4]uint32{
			dir.key ^ keys.digest[0],
			(dir.key + 0x00112233) ^ keys.digest[1],
			dir.key ^ keys.digest[2],
			(dir.key + 0x34258765) ^ keys.digest[3],
		}
		subFile := substitutionTable(keys.key, keys.digest[2], cpz5Multiplier(mode))
		// CPZ5 的种子初值是 0x2a65cb4e（Rust cpz5.rs file_index），与 CPZ6/7 的
		// 0x2a65cb4f 不同；尾字节 +5 也是 CPZ5 独有。
		fileIndexCoreSeed(block, subFile, fk, 0x0139fa9b, 5, 0x2a65cb4e)
		off := 0
		for n := uint32(0); n < dir.count; n++ {
			rec, err := recordSlice(block, off, 25)
			if err != nil {
				return cpz5Decoded{}, err
			}
			name, err := nameFromRecord(rec, 24)
			if err != nil {
				return cpz5Decoded{}, err
			}
			if len(name) == 0 {
				return cpz5Decoded{}, errors.New("empty CPZ5 filename")
			}
			size := uint64(wordLE(rec[12:]))
			abs := layout.dataOffset + uint64(wordLE(rec[4:])) // CPZ5 只用低字相对偏移，+8 字不用
			if abs+size > fileBytes {
				return cpz5Decoded{}, errors.New("CPZ5 resource exceeds archive length")
			}
			infos = append(infos, entryInfo{
				entry:    Entry{Name: name, Offset: abs, Size: size, Packed: size},
				checksum: wordLE(rec[16:]),
				dirKey:   dir.key,
				fileKey:  wordLE(rec[20:]),
			})
			off += len(rec)
		}
		if off != len(block) {
			return cpz5Decoded{}, errors.New("CPZ5 file count/length mismatch")
		}
	}
	table := substitutionTable(keys.digest[3], keys.key, cpz5Multiplier(mode))
	initialKey := uint32(0x2547a39e)
	tailXor := byte(0xbc)
	if mode == Cpz5Mode9 {
		initialKey = 0x2547b39e
		tailXor = 0xcb
	}
	cipher := newResourceCipher(table, cpz5TableBytes(mode), keys, initialKey, 9, tailXor)
	return cpz5Decoded{infos: infos, keys: keys, cipher: cipher}, nil
}

func (a *Archive) parseCpz5(source io.ReaderAt, data []byte, modeOverride *Cpz5Mode) error {
	if len(data) < 64 || string(data[:4]) != "CPZ5" {
		return errors.New("expected 64-byte CPZ5 header")
	}
	header := data[:64]
	checksum := dataChecksum(header[:60]) - 0x5a902b7c - 0x6dc5a9b4
	if checksum != wordLE(header[60:]) {
		return errors.New("CPZ5 header checksum mismatch")
	}
	layout := dirFileLayout{
		dirCount:     wordLE(header[4:]) ^ 0xfe3a53d9,
		dirIdxBytes:  wordLE(header[8:]) ^ 0x37f298e7,
		fileIdxBytes: wordLE(header[12:]) ^ 0x7a6f3a2c,
		encMode:      wordLE(header[52:]) ^ 0xfb73a955,
	}
	layout.dataOffset = uint64(64) + uint64(layout.dirIdxBytes) + uint64(layout.fileIdxBytes)
	if layout.dataOffset > a.fileSize {
		return errors.New("CPZ5 indexes exceed archive length")
	}
	if uint64(layout.dirCount)*17 > uint64(layout.dirIdxBytes) {
		return errors.New("CPZ5 directory records cannot fit in declared index")
	}
	if layout.encMode > 1 {
		return errors.New("unsupported CPZ5 encryption mode")
	}
	indexLen := layout.dataOffset - 64
	if indexLen > maxPayload {
		return errors.New("CPZ5 index exceeds allocation limit")
	}
	encrypted, err := cpzReadRange(source, 64, indexLen)
	if err != nil {
		return err
	}
	digest := md5Bytes(encrypted)
	var expect [16]byte
	copy(expect[:], header[16:32])
	if digest != expect {
		return errors.New("CPZ5 encrypted index digest mismatch")
	}

	candidates := []Cpz5Mode{Cpz5Mode9, Cpz5Mode8, Cpz5Mode7, Cpz5Mode6, Cpz5Mode5}
	if modeOverride != nil {
		candidates = []Cpz5Mode{*modeOverride}
	}
	var firstErr error
	for _, mode := range candidates {
		work := append([]byte(nil), encrypted...)
		decoded, err := decodeCpz5(work, header, layout, a.fileSize, mode)
		if err == nil {
			a.infos = decoded.infos
			a.keys = decoded.keys
			a.cpz5Mode = mode
			a.encMode = layout.encMode
			a.dirCount = layout.dirCount
			c := decoded.cipher
			a.cipher = &c
			return nil
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// ---------- CPZ6 ----------

func (a *Archive) parseCpz6(source io.ReaderAt, data []byte) error {
	if len(data) < 64 || string(data[:4]) != "CPZ6" {
		return errors.New("expected 64-byte CPZ6 header")
	}
	header := data[:64]
	layout := dirFileLayout{
		dirCount:     wordLE(header[4:]) ^ 0xfe3a53da,
		dirIdxBytes:  wordLE(header[8:]) ^ 0x37f298e8,
		fileIdxBytes: wordLE(header[12:]) ^ 0x7a6f3a2d,
		encMode:      wordLE(header[52:]) ^ 0xfb73a956,
	}
	layout.dataOffset = uint64(64) + uint64(layout.dirIdxBytes) + uint64(layout.fileIdxBytes)
	if layout.dataOffset > a.fileSize {
		return errors.New("CPZ6 indexes exceed archive length")
	}
	if uint64(layout.dirCount)*17 > uint64(layout.dirIdxBytes) {
		return errors.New("CPZ6 directory records cannot fit in declared index")
	}
	if layout.encMode != 1 {
		return errors.New("unsupported CPZ6 encryption mode")
	}
	indexLen := layout.dataOffset - 64
	if indexLen > maxPayload {
		return errors.New("CPZ6 index exceeds allocation limit")
	}
	work, err := cpzReadRange(source, 64, indexLen)
	if err != nil {
		return err
	}
	keys := keysFromHeader(header)
	outerIndexCrypt(work, keys.key, false)
	dirsBytes := work[:layout.dirIdxBytes]
	filesBytes := work[layout.dirIdxBytes:]
	subDir := substitutionTable(keys.key, keys.digest[1], 0x1a74f195)
	directoryIndexCore(dirsBytes, subDir, keys.directoryKey(), 0x10fb562a)
	dirs, err := parseDirRecords(dirsBytes, layout.dirCount, len(filesBytes))
	if err != nil {
		return err
	}
	var infos []entryInfo
	for i, dir := range dirs {
		block, err := dirBlock(filesBytes, dirs, i)
		if err != nil {
			return err
		}
		if uint64(dir.count)*25 > uint64(len(block)) || uint64(len(infos))+uint64(dir.count) > 1_000_000 {
			return errors.New("CPZ6 file count exceeds index or research limit")
		}
		subFile := substitutionTable(keys.key, keys.digest[2], 0x1a74f195)
		fileIndexCore(block, subFile, keys.fileKey(dir.key), 0x0139fa9b, 3)
		off := 0
		for n := uint32(0); n < dir.count; n++ {
			rec, err := recordSlice(block, off, 25)
			if err != nil {
				return err
			}
			name, err := nameFromRecord(rec, 24)
			if err != nil {
				return err
			}
			if len(name) == 0 {
				return errors.New("empty CPZ6 filename")
			}
			relative := uint64(wordLE(rec[4:])) | uint64(wordLE(rec[8:]))<<32
			size := uint64(wordLE(rec[12:]))
			abs := layout.dataOffset + relative
			if abs+size > a.fileSize {
				return errors.New("CPZ6 resource exceeds archive length")
			}
			infos = append(infos, entryInfo{
				entry:    Entry{Name: name, Offset: abs, Size: size, Packed: size},
				checksum: wordLE(rec[16:]),
				dirKey:   dir.key,
				fileKey:  wordLE(rec[20:]),
			})
			off += len(rec)
		}
		if off != len(block) {
			return errors.New("CPZ6 file count/length mismatch")
		}
	}
	a.infos = infos
	a.keys = keys
	a.encMode = layout.encMode
	a.dirCount = layout.dirCount
	c := forCpz67Cipher(keys)
	a.cipher = &c
	return nil
}

// ---------- CPZ7 ----------

type huffmanBits struct {
	b   []byte
	bit int
	xor [4]byte
}

func (h *huffmanBits) get(count int) (uint16, error) {
	var value uint16
	for i := 0; i < count; i++ {
		at := h.bit / 8
		if at >= len(h.b) {
			return 0, errors.New("truncated CPZ7 Huffman stream")
		}
		bit := (h.b[at] ^ h.xor[at&3]) >> (h.bit & 7) & 1
		value = (value << 1) | uint16(bit)
		h.bit++
	}
	return value, nil
}

func huffmanTree(bits *huffmanBits, nodes *[][2]uint16) (uint16, error) {
	flag, err := bits.get(1)
	if err != nil {
		return 0, err
	}
	if flag == 0 {
		return bits.get(8)
	}
	if len(*nodes) >= 255 {
		return 0, errors.New("CPZ7 Huffman tree exceeds 255 internal nodes")
	}
	at := len(*nodes)
	*nodes = append(*nodes, [2]uint16{})
	left, err := huffmanTree(bits, nodes)
	if err != nil {
		return 0, err
	}
	right, err := huffmanTree(bits, nodes)
	if err != nil {
		return 0, err
	}
	(*nodes)[at] = [2]uint16{left, right}
	return uint16(at + 256), nil
}

// unpackIndexKey 解开 CPZ7 索引密钥块（24 字节块头 + XOR 掩码的 Huffman 流）。
// 解出长度必须在 [1023, 64KiB]；后续索引异或固定按 1023 循环（与 Rust 一致）。
func unpackIndexKey(block []byte) ([]byte, error) {
	if len(block) < 24 {
		return nil, errors.New("truncated CPZ7 key block")
	}
	length := int(wordLE(block[16:]))
	if length < 0x3ff || length > 64*1024 {
		return nil, errors.New("CPZ7 unpacked key length outside research bounds")
	}
	bits := &huffmanBits{b: block[24:]}
	copy(bits.xor[:], block[20:24])
	var nodes [][2]uint16
	root, err := huffmanTree(bits, &nodes)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, length)
	for len(out) < length {
		symbol := root
		for symbol >= 256 {
			bit, err := bits.get(1)
			if err != nil {
				return nil, err
			}
			symbol = nodes[symbol-256][bit]
		}
		out = append(out, byte(symbol))
	}
	return out, nil
}

func (a *Archive) parseCpz7(source io.ReaderAt, data []byte, params Cpz7Params) error {
	if len(data) < 72 || string(data[:4]) != "CPZ7" {
		return errors.New("expected 72-byte CPZ7 header")
	}
	header := data[:72]
	field := func(at int) uint32 { return wordLE(header[at:]) }
	initial := field(64) - 0x6dc5a9b4
	checksum := dataChecksum(header[:64]) - 0x5a902b7c + initial
	if checksum != field(68) {
		return errors.New("CPZ7 header checksum mismatch")
	}
	indexKeyBytes := field(64) ^ 0x65ef99f3
	if indexKeyBytes < 24 {
		return errors.New("CPZ7 index-key block is too short")
	}
	layout := dirFileLayout{
		dirCount:     field(4) ^ 0xfe3a53da,
		dirIdxBytes:  field(8) ^ 0x37f298e8,
		fileIdxBytes: field(12) ^ 0x7a6f3a2d,
		encMode:      field(52) ^ 0xfb73a956,
	}
	layout.dataOffset = uint64(72) + uint64(layout.dirIdxBytes) + uint64(layout.fileIdxBytes) + uint64(indexKeyBytes)
	if layout.dataOffset > a.fileSize {
		return errors.New("CPZ7 indexes exceed archive length")
	}
	if uint64(layout.dirCount)*17 > uint64(layout.dirIdxBytes) {
		return errors.New("CPZ7 directory records cannot fit in declared index")
	}
	if layout.encMode > 1 {
		return errors.New("unsupported CPZ7 encryption mode")
	}
	indexLen := layout.dataOffset - 72
	if indexLen > maxPayload {
		return errors.New("CPZ7 index exceeds allocation limit")
	}
	work, err := cpzReadRange(source, 72, indexLen)
	if err != nil {
		return err
	}
	indexBytesTotal := int(layout.dirIdxBytes) + int(layout.fileIdxBytes)
	digest := md5Bytes(work)
	var expect [16]byte
	copy(expect[:], header[16:32])
	if digest != expect {
		return errors.New("CPZ7 encrypted index digest mismatch")
	}
	keyBlock := work[indexBytesTotal:]
	keyDigest := md5Bytes(keyBlock[16:])
	var keyExpect [16]byte
	copy(keyExpect[:], keyBlock[:16])
	if keyDigest != keyExpect {
		return errors.New("CPZ7 index-key digest mismatch")
	}
	indexKey, err := unpackIndexKey(keyBlock)
	if err != nil {
		return err
	}
	work = work[:indexBytesTotal]
	for i := range work {
		work[i] ^= indexKey[(i+3)%0x3ff]
	}
	keys := keysFromHeaderV7(header)
	keys.seed += params.IndexSeed
	outerIndexCrypt(work, keys.key, true)
	dirsBytes := work[:layout.dirIdxBytes]
	filesBytes := work[layout.dirIdxBytes:]
	subDir := substitutionTable(keys.key, keys.digest[1], 0x1a74f195)
	directoryIndexCore(dirsBytes, subDir, keys.directoryKey(), params.DirectoryKey^0x10fb562a)
	dirs, err := parseDirRecords(dirsBytes, layout.dirCount, len(filesBytes))
	if err != nil {
		return err
	}
	var infos []entryInfo
	for i, dir := range dirs {
		block, err := dirBlock(filesBytes, dirs, i)
		if err != nil {
			return err
		}
		if uint64(dir.count)*29 > uint64(len(block)) || uint64(len(infos))+uint64(dir.count) > 1_000_000 {
			return errors.New("CPZ7 file count exceeds index or research limit")
		}
		subFile := substitutionTable(keys.key, keys.digest[2], 0x1a74f195)
		fileIndexCore(block, subFile, keys.fileKey(dir.key), params.FileKey^0x0139fa9b, 3)
		off := 0
		for n := uint32(0); n < dir.count; n++ {
			rec, err := recordSlice(block, off, 29)
			if err != nil {
				return err
			}
			name, err := nameFromRecord(rec, 28)
			if err != nil {
				return err
			}
			if len(name) == 0 {
				return errors.New("empty CPZ7 filename")
			}
			relative := uint64(wordLE(rec[4:])) | uint64(wordLE(rec[8:]))<<32
			size := uint64(wordLE(rec[12:]))
			if wordLE(rec[16:]) != 0 {
				return errors.New("CPZ7 resource exceeds supported size")
			}
			abs := layout.dataOffset + relative
			if abs+size > a.fileSize {
				return errors.New("CPZ7 resource exceeds archive length")
			}
			infos = append(infos, entryInfo{
				entry:    Entry{Name: name, Offset: abs, Size: size, Packed: size},
				checksum: wordLE(rec[20:]),
				dirKey:   dir.key,
				fileKey:  wordLE(rec[24:]),
			})
			off += len(rec)
		}
		if off != len(block) {
			return errors.New("CPZ7 file count/length mismatch")
		}
	}
	a.infos = infos
	a.keys = keys
	a.encMode = layout.encMode
	a.dirCount = layout.dirCount
	a.cpz7Params = params
	c := forCpz67Cipher(keys)
	a.cipher = &c
	return nil
}
