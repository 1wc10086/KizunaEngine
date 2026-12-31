package resource

import (
	"bytes"
	"container/list"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	fscript "kizuna/enginego/brand/fvp/script"
	"kizuna/enginego/core"
	"kizuna/enginego/core/textcodec"
)

// decodeNLS resolves archive names with the same encoding as script paths.
func decodeNLS(nls fscript.NLS, b []byte) string {
	switch nls {
	case fscript.NlsGBK:
		return textcodec.DecodeGBK(b)
	case fscript.NlsUTF8:
		return textcodec.DecodeUTF8(b)
	default:
		return textcodec.DecodeCP932(b)
	}
}

// DecodeTextNLS 是导出的三编码解码入口 (text_codec.rs decode 的 Go 版)。
func DecodeTextNLS(nls fscript.NLS, b []byte) string { return decodeNLS(nls, b) }

// EncodeTextNLS 是导出的三编码编码入口 (text_codec.rs encode 的 Go 版，不可编码字符报错)。
func EncodeTextNLS(nls fscript.NLS, s string) ([]byte, error) {
	switch nls {
	case fscript.NlsGBK:
		return textcodec.EncodeGBK(s)
	case fscript.NlsUTF8:
		return []byte(s), nil
	default:
		return textcodec.EncodeCP932(s)
	}
}

// VFS 是游戏目录的虚拟文件系统：.bin 包 (按需 ReadAt) + loose 文件。
//
// .bin 包格式 (vfs.rs parse_source，全部小端)：
//
//	[0:4] u32 file_count；[4:8] u32 filename_table_size
//	[8 : 8+12*count] 条目表：每条 12 字节 = u32 name_off, u32 data_off, u32 data_size
//	  其中 name_off 是文件名表内的字节偏移
//	[8+12*count : +filename_table_size] 文件名表：NUL 分隔的编码名串，
//	  每个串的起始偏移即其 key
//	数据区在表后，各条目按 data_off/data_size 自包含 (data_off 为包内绝对偏移)。
//
// 查找优先级照 vfs.rs open_stream_with_len：先内存 loose_files (AddLooseFile)，
// 再 loose 目录文件 (set_loose_dir："loose wins over the same name in a pack")，
// 最后才是 .bin 包。全部大小写不敏感 (ASCII 折叠，照 Rust to_ascii_lowercase)。
type VFS struct {
	Dir        string
	NLS        fscript.NLS
	packs      map[string]*packFile
	listings   map[string]map[string]os.DirEntry
	graphCache map[string]*list.Element
	graphLRU   list.List
	graphBytes int
	looseFiles map[string][]byte
	closed     bool
}

type packFile struct {
	folder  string
	entries map[string]vfsEntry // 原样名 -> 条目
	lower   map[string]string   // 小写名 -> 原样名
	file    *os.File            // 磁盘包句柄；内存包为 nil
	data    []byte              // 内存包 (AddPackBytes)
}

type vfsEntry struct {
	offset uint64
	size   uint64
}

// OpenVFS 扫描 dir 根下所有 *.bin (不区分大小写，跳过 "._" AppleDouble 侧车，
// 照 vfs.rs from_dir) 建包索引，解析失败的包按 Rust 的 warn 跳过；
// 同时递归索引散盘文件。
func OpenVFS(dir string, nls fscript.NLS) (*VFS, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("resource: list game directory %q: %w", dir, err)
	}
	v := &VFS{
		Dir:        dir,
		NLS:        nls,
		packs:      make(map[string]*packFile),
		listings:   make(map[string]map[string]os.DirEntry),
		graphCache: make(map[string]*list.Element),
		looseFiles: make(map[string][]byte),
	}
	for _, e := range ents {
		name := e.Name()
		if strings.HasPrefix(name, "._") {
			continue
		}
		// 必须先验 ASCII 后缀再切 stem，避免多字节名切片 (照 vfs.rs)。
		if len(name) <= 4 || !strings.EqualFold(name[len(name)-4:], ".bin") || e.IsDir() {
			continue
		}
		folder := name[:len(name)-4]
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			continue // Rust warn 后跳过
		}
		info, err := f.Stat()
		if err != nil {
			_ = f.Close()
			continue
		}
		pf, err := parsePack(f, info.Size(), folder, nls)
		if err != nil {
			_ = f.Close()
			core.Logf("fvp: skipping %s: %v", name, err)
			continue
		}
		pf.file = f
		key := lowerASCII(folder)
		if previous := v.packs[key]; previous != nil {
			_ = previous.file.Close()
		}
		v.packs[key] = pf
	}
	v.indexDirectory(dir, ents)
	return v, nil
}

func (v *VFS) indexDirectory(path string, entries []os.DirEntry) map[string]os.DirEntry {
	listing := make(map[string]os.DirEntry, len(entries))
	for _, entry := range entries {
		listing[lowerASCII(entry.Name())] = entry
	}
	v.listings[path] = listing
	return listing
}

// Like rfvp LooseDir, walk and cache only directories touched by a request.
// On Android a game can have thousands of loose voice files in unused folders.
func (v *VFS) findLoose(key string) (string, bool) {
	dir := v.Dir
	for {
		name, next, nested := strings.Cut(key, "/")
		if name == "" || name == "." || name == ".." {
			return "", false
		}
		listing, known := v.listings[dir]
		if !known {
			entries, err := os.ReadDir(dir)
			if err != nil {
				v.listings[dir] = nil
				return "", false
			}
			listing = v.indexDirectory(dir, entries)
		}
		entry := listing[name]
		if entry == nil {
			return "", false
		}
		path := filepath.Join(dir, entry.Name())
		if !nested {
			return path, entry.Type().IsRegular()
		}
		if !entry.IsDir() {
			return "", false
		}
		dir, key = path, next
	}
}

// parsePack 读包头/条目表/名表 (parse_source 布局见 VFS 文档)。src 只用 ReadAt。
func parsePack(src io.ReaderAt, size int64, folder string, nls fscript.NLS) (*packFile, error) {
	var header [8]byte
	if _, err := src.ReadAt(header[:], 0); err != nil {
		return nil, fmt.Errorf("pack %q: read header: %w", folder, err)
	}
	count := uint64(binary.LittleEndian.Uint32(header[0:4]))
	namesLen := uint64(binary.LittleEndian.Uint32(header[4:8]))
	entriesOff := uint64(8)
	entriesLen := count * 12
	namesOff := entriesOff + entriesLen
	dataStart := namesOff + namesLen
	// A save or unrelated .bin can appear beside the archives. Validate
	// against the file size before interpreting its header as allocation sizes.
	if size < 0 || dataStart > uint64(size) || dataStart > uint64(int(^uint(0)>>1)) {
		return nil, fmt.Errorf("pack %q: index exceeds archive size", folder)
	}
	namesBuf := make([]byte, namesLen)
	if namesLen > 0 {
		if _, err := src.ReadAt(namesBuf, int64(namesOff)); err != nil {
			return nil, fmt.Errorf("pack %q: read filename table: %w", folder, err)
		}
	}
	nameTable := make(map[uint64]string)
	start := 0
	for i := 0; i < len(namesBuf); i++ {
		if namesBuf[i] == 0 {
			nameTable[uint64(start)] = decodeNLS(nls, namesBuf[start:i])
			start = i + 1
		}
	}
	tableBuf := make([]byte, entriesLen)
	if entriesLen > 0 {
		if _, err := src.ReadAt(tableBuf, int64(entriesOff)); err != nil {
			return nil, fmt.Errorf("pack %q: read entry table: %w", folder, err)
		}
	}
	pf := &packFile{
		folder:  lowerASCII(folder),
		entries: make(map[string]vfsEntry),
		lower:   make(map[string]string),
	}
	for i := uint64(0); i < count; i++ {
		chunk := tableBuf[i*12 : i*12+12]
		nameOff := uint64(binary.LittleEndian.Uint32(chunk[0:4]))
		dataOff := uint64(binary.LittleEndian.Uint32(chunk[4:8]))
		dataSize := uint64(binary.LittleEndian.Uint32(chunk[8:12]))
		name, ok := nameTable[nameOff]
		if !ok || dataOff < dataStart || dataOff+dataSize > uint64(size) {
			continue
		}
		pf.entries[name] = vfsEntry{offset: dataOff, size: dataSize}
		pf.lower[lowerASCII(name)] = name
	}
	return pf, nil
}

func (p *packFile) entry(name string) (vfsEntry, bool) {
	if ent, ok := p.entries[name]; ok {
		return ent, true
	}
	actual, ok := p.lower[lowerASCII(name)]
	if !ok {
		return vfsEntry{}, false
	}
	return p.entries[actual], true
}

// normalizeVFSKey 照 vfs.rs normalize_vfs_key：去首 "./"、'\'→'/'、去首 '/'、ASCII 小写。
func normalizeVFSKey(path string) string {
	s := strings.ReplaceAll(path, "\\", "/")
	for strings.HasPrefix(s, "./") {
		s = s[2:]
	}
	s = strings.TrimLeft(s, "/")
	for strings.HasPrefix(s, "./") {
		s = s[2:]
	}
	return lowerASCII(s)
}

func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

// LoosePath returns the on-disk path of a loose resource. In-memory
// overrides still take precedence, so callers must open those via the VFS.
func (v *VFS) LoosePath(path string) (string, bool) {
	if v == nil || v.closed {
		return "", false
	}
	key := normalizeVFSKey(path)
	if _, ok := v.looseFiles[key]; ok {
		return "", false
	}
	return v.findLoose(key)
}

// OpenStream opens one resource using the same precedence as rfvp. Section
// readers share the pack file handle and cannot read into adjacent entries.
func (v *VFS) OpenStream(path string) (io.ReadCloser, int64, error) {
	if v == nil || v.closed {
		return nil, 0, fmt.Errorf("resource: vfs closed: %s", path)
	}
	key := normalizeVFSKey(path)
	if b, ok := v.looseFiles[key]; ok {
		return io.NopCloser(bytes.NewReader(b)), int64(len(b)), nil
	}
	if real, ok := v.findLoose(key); ok {
		f, err := os.Open(real)
		if err != nil {
			return nil, 0, err
		}
		info, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return nil, 0, err
		}
		return f, info.Size(), nil
	}
	folder, inner, found := strings.Cut(key, "/")
	if found {
		if pack := v.packs[folder]; pack != nil {
			if entry, ok := pack.entry(inner); ok {
				var source io.ReaderAt = pack.file
				if pack.file == nil {
					source = bytes.NewReader(pack.data)
				}
				size := int64(entry.size)
				return io.NopCloser(io.NewSectionReader(source, int64(entry.offset), size)), size, nil
			}
		}
	}
	return nil, 0, fmt.Errorf("resource: file not found: %s", path)
}

// ReadFile reads a complete resource for decoders that need a byte slice.
func (v *VFS) ReadFile(path string) ([]byte, error) {
	reader, size, err := v.OpenStream(path)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	if size < 0 || uint64(size) > uint64(int(^uint(0)>>1)) {
		return nil, fmt.Errorf("resource: %q exceeds addressable size", path)
	}
	data := make([]byte, int(size))
	if _, err := io.ReadFull(reader, data); err != nil {
		return nil, fmt.Errorf("resource: read %q: %w", path, err)
	}
	return data, nil
}

// Exists 判断 path 是否可读（不实际读字节）照 ReadFile 同一优先级。
func (v *VFS) Exists(path string) bool {
	if v == nil || v.closed {
		return false
	}
	key := normalizeVFSKey(path)
	if _, ok := v.looseFiles[key]; ok {
		return true
	}
	if _, ok := v.findLoose(key); ok {
		return true
	}
	folder, inner, found := strings.Cut(key, "/")
	if !found {
		return false
	}
	pack := v.packs[folder]
	if pack == nil {
		return false
	}
	_, ok := pack.entry(inner)
	return ok
}

// PackNames 返回排序后的包名 (小写 folder)，供 session 决定脚本同目录 .bin。
func (v *VFS) PackNames() []string {
	if v == nil {
		return nil
	}
	names := make([]string, 0, len(v.packs))
	for name := range v.packs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// AddPackBytes 把内存包加入索引 (vfs.rs add_pack_bytes 的对应物，folder 去 ".bin" 后缀并小写)。
func (v *VFS) AddPackBytes(folder string, data []byte) error {
	stem := folder
	if len(stem) > 4 && strings.EqualFold(stem[len(stem)-4:], ".bin") {
		stem = stem[:len(stem)-4]
	}
	pf, err := parsePack(bytes.NewReader(data), int64(len(data)), stem, v.NLS)
	if err != nil {
		return err
	}
	pf.data = append([]byte(nil), data...)
	key := lowerASCII(stem)
	if previous := v.packs[key]; previous != nil && previous.file != nil {
		_ = previous.file.Close()
	}
	v.packs[key] = pf
	for path := range v.graphCache {
		if strings.HasPrefix(path, key+"/") {
			v.removeCachedGraph(path)
		}
	}
	return nil
}

// AddLooseFile 加入内存 loose 文件 (最高优先级，照 vfs.rs loose_files)。
func (v *VFS) AddLooseFile(path string, data []byte) {
	key := normalizeVFSKey(path)
	v.looseFiles[key] = append([]byte(nil), data...)
	v.removeCachedGraph(key)
}

type cachedGraph struct {
	key   string
	graph GraphBuff
	size  int
}

const graphCacheBudget = 24 << 20

func (v *VFS) loadGraph(path string) (GraphBuff, error) {
	key := normalizeVFSKey(path)
	if v == nil || v.closed {
		return GraphBuff{}, fmt.Errorf("resource: vfs closed: %s", path)
	}
	if entry := v.graphCache[key]; entry != nil {
		v.graphLRU.MoveToFront(entry)
		return entry.Value.(cachedGraph).graph, nil
	}
	data, err := v.ReadFile(path)
	if err != nil {
		return GraphBuff{}, err
	}
	var result GraphBuff
	if err := result.LoadFromBytes(path, data); err != nil {
		return GraphBuff{}, err
	}
	size := len(result.Image.RGBA)
	if size <= graphCacheBudget {
		for v.graphBytes+size > graphCacheBudget || len(v.graphCache) >= 128 {
			v.removeCachedGraph(v.graphLRU.Back().Value.(cachedGraph).key)
		}
		result.sharedImage = true
		v.graphBytes += size
		v.graphCache[key] = v.graphLRU.PushFront(cachedGraph{key: key, graph: result, size: size})
	}
	return result, nil
}

func (v *VFS) removeCachedGraph(key string) {
	if entry := v.graphCache[key]; entry != nil {
		v.graphBytes -= entry.Value.(cachedGraph).size
		v.graphLRU.Remove(entry)
		delete(v.graphCache, key)
	}
}

// Close 释放所有包文件句柄；重复调用无副作用。
func (v *VFS) Close() error {
	if v == nil || v.closed {
		return nil
	}
	v.closed = true
	clear(v.graphCache)
	v.graphLRU.Init()
	var firstErr error
	for _, pf := range v.packs {
		if pf.file != nil {
			if err := pf.file.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
			pf.file = nil
		}
	}
	return firstErr
}
