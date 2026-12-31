package format

// Scene.pck 容器（crates/siglus_assets/src/scene_pck.rs 的 Go 版）。
//
// Scene.pck 是 Siglus 的剧本包：一个 header + 若干名字表 + 每个场景一块
// （可选压缩）的 SCN 数据。SCN 数据内部是 VM 字节码（见 scenestream.go）。
//
// 本文件只负责"容器层"：解析头部、解密/解压各场景块、重建内存布局、维护
// 场景名 → 序号映射与增量命令（inc_cmd）表。字节码的解释在 scenestream 包。
//
// 两种打开模式，与 Rust 版一致：
//
//	Rebuild  —— 所有场景一次性解密解压，重建为"偏移连续"的完整缓冲。
//	            打开慢、常驻内存大（RewriteHF 约 43MB），但运行期零拷贝。
//	Lazy     —— 只解密（保持 LZSS 压缩），场景在第一次被引用时解压并缓存。
//	            打开快、常驻约 1/4（约 11MB），代价是首次进入场景多一次解压。
//
// Android 上默认走 Lazy：手机进程预算里 40MB 常驻差距足以决定系统会不会
// 在切换应用后把整个进程杀掉（LMK）。

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"sync"
	"unicode/utf16"
)

var (
	ErrPckShort        = errors.New("scene_pck: file too short")
	ErrPckHeader       = errors.New("scene_pck: header out of bounds")
	ErrPckSignature    = errors.New("scene_pck: bad signature")
	ErrPckDataOfs      = errors.New("scene_pck: scn_data_list_ofs out of bounds")
	ErrPckIndexOOB     = errors.New("scene_pck: scn_data_index_list out of bounds")
	ErrPckChunkOOB     = errors.New("scene_pck: scn chunk out of bounds")
	ErrPckSceneRange   = errors.New("scene_pck: scn_no out of range")
	ErrPckStringOOB    = errors.New("scene_pck: scene string data out of bounds")
	ErrPckStringIndex  = errors.New("scene_pck: negative scene string index")
)

// PackScnHeader 是 23 个 i32 的包头（新版本在 92 字节之后还有扩展字段，忽略）。
type PackScnHeader struct {
	HeaderSize                int32
	IncPropListOfs            int32
	IncPropCnt                int32
	IncPropNameIndexListOfs   int32
	IncPropNameIndexCnt       int32
	IncPropNameListOfs        int32
	IncPropNameCnt            int32
	IncCmdListOfs             int32
	IncCmdCnt                 int32
	IncCmdNameIndexListOfs    int32
	IncCmdNameIndexCnt        int32
	IncCmdNameListOfs         int32
	IncCmdNameCnt             int32
	ScnNameIndexListOfs       int32
	ScnNameIndexCnt           int32
	ScnNameListOfs            int32
	ScnNameCnt                int32
	ScnDataIndexListOfs       int32
	ScnDataIndexCnt           int32
	ScnDataListOfs            int32
	ScnDataCnt                int32
	ScnDataExeAngouMod        int32
	OriginalSourceHeaderSize  int32
	HasSignature              bool
}

// packScnHeaderFields 是 23 个字段的顺序表，读取时按序推进。
const packScnHeaderFields = 23

func readPackScnHeader(buf []byte) (*PackScnHeader, error) {
	hasSig := len(buf) >= 8 && bytes.Equal(buf[:8], []byte("pack_scn"))
	off := 0
	if hasSig {
		off = 8
	}
	if off+packScnHeaderFields*4 > len(buf) {
		return nil, ErrPckHeader
	}
	var words [packScnHeaderFields]int32
	for i := range words {
		words[i] = int32(binary.LittleEndian.Uint32(buf[off+i*4 : off+i*4+4]))
	}
	h := &PackScnHeader{
		HeaderSize:               words[0],
		IncPropListOfs:           words[1],
		IncPropCnt:               words[2],
		IncPropNameIndexListOfs:  words[3],
		IncPropNameIndexCnt:      words[4],
		IncPropNameListOfs:       words[5],
		IncPropNameCnt:           words[6],
		IncCmdListOfs:            words[7],
		IncCmdCnt:                words[8],
		IncCmdNameIndexListOfs:   words[9],
		IncCmdNameIndexCnt:       words[10],
		IncCmdNameListOfs:        words[11],
		IncCmdNameCnt:            words[12],
		ScnNameIndexListOfs:      words[13],
		ScnNameIndexCnt:          words[14],
		ScnNameListOfs:           words[15],
		ScnNameCnt:               words[16],
		ScnDataIndexListOfs:      words[17],
		ScnDataIndexCnt:          words[18],
		ScnDataListOfs:           words[19],
		ScnDataCnt:               words[20],
		ScnDataExeAngouMod:       words[21],
		OriginalSourceHeaderSize: words[22],
		HasSignature:             hasSig,
	}
	// 新版本在 92 字节后追加扩展字段；我们不使用它们，但读取越界检查
	// 仍然要在：header_size 是"头总字节数"，比实际文件还大说明文件损坏。
	if h.HeaderSize > 0 && int(h.HeaderSize) > len(buf) {
		return nil, ErrPckHeader
	}
	return h, nil
}

// CIndex 是 8 字节的 (offset, size) 对；名字表里 size/offset 都以 UTF-16
// **码元**计而不是字节。
type CIndex struct {
	Offset int32
	Size   int32
}

func readCIndex(buf []byte, off int) (CIndex, error) {
	if off < 0 || off+8 > len(buf) {
		return CIndex{}, ErrPckIndexOOB
	}
	return CIndex{
		Offset: int32(binary.LittleEndian.Uint32(buf[off : off+4])),
		Size:   int32(binary.LittleEndian.Uint32(buf[off+4 : off+8])),
	}, nil
}

// SceneStringCodec 是剧本字符串表的编码方式。
//
// 名为 "Xor" 的更常见：字符串单元与 `28807 * strID` 的低 16 位异或。
type SceneStringCodec uint8

const (
	SceneStringsPlain SceneStringCodec = iota
	SceneStringsXor
)

// SceneStringXorKey 计算某个字符串编号的异或键。
//
// 28807 是原引擎硬编码的乘数；它等价于"每个字符串一条独立的密钥流"，
// 防止简单替换改写剧本。用 uint32 乘后取低 16 位，与 Rust 的 wrapping_mul
// 一致（Go 的无符号乘法天然回绕）。
func SceneStringXorKey(strID uint32) uint16 {
	return uint16(28807 * strID)
}

// PackIncCmd 是"增量命令"表项：某场景某偏移处的用户命令被 include 覆盖。
type PackIncCmd struct {
	ScnNo  int32
	Offset int32
}

// PackIncProp 是增量属性表项（声明 form 与 size）。
type PackIncProp struct {
	Form int32
	Size int32
}

// ScenePckOptions 决定解密与字符串编码。
type ScenePckOptions struct {
	// ExeAngou 是 16 字节的 exe 密钥（来自 key.toml 的 key/key_hex）。
	ExeAngou []byte
	// EasyAngou 通常是内置 SceneCode（256 字节）。
	EasyAngou []byte
	// Strings 决定字符串表解码方式（Plain / Xor / Mdl 检测）。
	Strings StringEncryptionOverride
}

// Override 枚举对应 key.toml 的 string_encryption 设置。
type StringEncryptionOverride uint8

const (
	StringsOverrideXor StringEncryptionOverride = iota
	StringsOverrideNone
	StringsOverrideMdl
)

// ScenePck 是打开后的剧本包。
type ScenePck struct {
	Header *PackScnHeader

	// buf 在 Rebuild 模式下是"已重建"的完整缓冲；Lazy 模式下是"已解密但仍
	// 压缩"的原始缓冲。两者都由 sceneSlice 统一对外提供（惰性解压）。
	buf []byte

	ScnName     []string
	scnNameIndex map[string]int

	IncPropNames map[uint32]string
	IncCmdNames  map[uint32]string
	IncProps     []PackIncProp
	IncCmds      []PackIncCmd

	Codec       SceneStringCodec

	// lazy 模式下每个场景的密文区间；rebuild 模式下直接指向 buf 的连续区间。
	ranges   []sceneRange
	compressed bool

	mode PckMode

	// lazyCache 缓存已解压的场景。带引用计数 + LRU 上限：手机内存里不能
	// 让"玩过一段剧情"的所有场景都常驻。
	cacheMu   sync.Mutex
	cache     map[int]*lazyScene
	lru       []int // 近似 LRU：按最近使用重排，队首最新
	cacheBytes int
	cacheCap  int
}

type PckMode uint8

const (
	PckRebuilt PckMode = iota
	PckLazy
)

type sceneRange struct {
	start, end int
}

type lazyScene struct {
	data []byte
}

// lazySceneCacheBudget 是懒解压缓存上限（字节）。12MB 能容纳 8~12 个
// 典型场景；超过后按 LRU 淘汰，重新进入旧场景会再解压一次（毫秒级）。
const lazySceneCacheBudget = 12 << 20

// ScenePckFromBytes 打开并重建整包（全量解压）。
func ScenePckFromBytes(raw []byte, opt ScenePckOptions) (*ScenePck, error) {
	if len(raw) < 4 {
		return nil, ErrPckShort
	}
	header, err := readPackScnHeader(raw)
	if err != nil {
		return nil, err
	}
	scnDataListOfs := int(header.ScnDataListOfs)
	if scnDataListOfs < 0 || scnDataListOfs > len(raw) {
		return nil, ErrPckDataOfs
	}

	// 重建过程写入新缓冲：前缀（头 + 名字表）原样保留，场景数据逐块追加。
	scnCnt := pckSceneCount(header)
	idxOfs := int(header.ScnDataIndexListOfs)
	if idxOfs < 0 || idxOfs+scnCnt*8 > len(raw) {
		return nil, ErrPckIndexOOB
	}
	idxList := make([]CIndex, scnCnt)
	for i := range idxList {
		idx, err := readCIndex(raw, idxOfs+i*8)
		if err != nil {
			return nil, err
		}
		idxList[i] = idx
	}

	// 预分配：先扫一遍算出重建后总长。压缩场景的原始大小写在 LZSS 头里，
	// 但头本身也被异或过，要把前 8 字节先解出来。一次分配比反复 grow 省下
	// 几十 MiB 的临时分配（Rebuild 的主要分配来源）。
	estimated := int64(0)
	for _, e := range idxList {
		if e.Size <= 0 {
			continue
		}
		size := int64(e.Size)
		if header.OriginalSourceHeaderSize > 0 {
			// entry.offset 来自文件：负值按 Rust 的 max(0) 截断，绝不拿去切片。
			start := scnDataListOfs + pckEntryOffset(e)
			if start < 0 || start+8 > len(raw) {
				return nil, ErrPckChunkOOB
			}
			var hdr [8]byte
			for i := 0; i < 8; i++ {
				hdr[i] = raw[start+i] ^ pckStepKey(opt, header, i)
			}
			size = int64(binary.LittleEndian.Uint32(hdr[4:8]))
		}
		estimated += size
		if estimated > 1<<30 {
			estimated = 1 << 30 // 估算只作预分配起点：封顶，下面的增长逻辑兜底
		}
	}
	firstOffset := 0
	if len(idxList) > 0 && idxList[0].Offset > 0 {
		firstOffset = int(idxList[0].Offset)
	}
	prefix := scnDataListOfs + firstOffset
	if prefix > len(raw) {
		return nil, ErrPckChunkOOB
	}
	out := make([]byte, prefix, prefix+int(estimated))
	copy(out, raw[:prefix])

	var dec Decoder
	offset := firstOffset
	for scnNo := 0; scnNo < scnCnt; scnNo++ {
		e := idxList[scnNo]
		newSize := 0
		if e.Size > 0 {
			spOff := scnDataListOfs + pckEntryOffset(e)
			spEnd := spOff + int(e.Size)
			if spOff < 0 || spEnd < spOff || spEnd > len(raw) {
				return nil, fmt.Errorf("%w (scn_no=%d)", ErrPckChunkOOB, scnNo)
			}
			chunk := raw[spOff:spEnd]
			var outChunk []byte
			if header.OriginalSourceHeaderSize > 0 {
				// 解密不能改 raw（Lazy 模式还要用同一份原始字节），所以先拷。
				plain := make([]byte, len(chunk))
				copy(plain, chunk)
				pckXorWithKeys(plain, opt, header)
				unpacked, err := dec.UnpackLenient(plain)
				if err != nil {
					return nil, fmt.Errorf("scene_pck: lzss unpack scn_no=%d: %w", scnNo, err)
				}
				outChunk = unpacked
			} else {
				outChunk = chunk
			}
			newSize = len(outChunk)
			need := scnDataListOfs + offset + newSize
			if len(out) < need {
				// 估算只是起点：个别块的头部声明与真实输出不一致时按实际增长。
				// 不能直接 out[:need]——need 超过 cap 时那是 panic。
				grown := make([]byte, need, max(need, 2*cap(out)))
				copy(grown, out)
				out = grown
			}
			copy(out[scnDataListOfs+offset:], outChunk)
		}
		// 修补重建缓冲里的索引表，让后续按 (offset,size) 直接切。
		entryOfs := idxOfs + scnNo*8
		if entryOfs+8 > len(out) {
			return nil, ErrPckIndexOOB
		}
		binary.LittleEndian.PutUint32(out[entryOfs:entryOfs+4], uint32(offset))
		binary.LittleEndian.PutUint32(out[entryOfs+4:entryOfs+8], uint32(newSize))
		offset += newSize
	}

	pack := &ScenePck{Header: header, buf: out, mode: PckRebuilt}
	if err := pack.loadTables(out); err != nil {
		return nil, err
	}
	// ranges 必须先建：MDL 检测靠 sceneData 按 ranges 切块，空 ranges 时
	// 检测看到的全是空场景、恒判 Xor（Rebuild+MDL 恒 Xor 的根因）。
	pack.buildRangesRebuilt(idxList)
	pack.Codec, err = pack.resolveStringCodec(opt)
	if err != nil {
		return nil, err
	}
	return pack, nil
}

// ScenePckLazyFromBytes 打开但不重建（只解密）。
func ScenePckLazyFromBytes(raw []byte, opt ScenePckOptions) (*ScenePck, error) {
	if len(raw) < 4 {
		return nil, ErrPckShort
	}
	header, err := readPackScnHeader(raw)
	if err != nil {
		return nil, err
	}
	scnDataListOfs := int(header.ScnDataListOfs)
	if scnDataListOfs < 0 || scnDataListOfs > len(raw) {
		return nil, ErrPckDataOfs
	}
	scnCnt := pckSceneCount(header)
	idxOfs := int(header.ScnDataIndexListOfs)
	if idxOfs < 0 || idxOfs+scnCnt*8 > len(raw) {
		return nil, ErrPckIndexOOB
	}
	compressed := header.OriginalSourceHeaderSize > 0
	ranges := make([]sceneRange, scnCnt)
	for scnNo := 0; scnNo < scnCnt; scnNo++ {
		e, err := readCIndex(raw, idxOfs+scnNo*8)
		if err != nil {
			return nil, err
		}
		if e.Size <= 0 {
			continue
		}
		start := scnDataListOfs + pckEntryOffset(e)
		end := start + int(e.Size)
		if start < 0 || end < start || end > len(raw) {
			return nil, fmt.Errorf("%w (scn_no=%d)", ErrPckChunkOOB, scnNo)
		}
		if compressed {
			// 只解密、保持压缩；与 Rebuild 用同一份密钥步骤。
			pckXorWithKeys(raw[start:end], opt, header)
		}
		ranges[scnNo] = sceneRange{start, end}
	}
	pack := &ScenePck{
		Header: header, buf: raw, mode: PckLazy, compressed: compressed,
		ranges: ranges, cache: make(map[int]*lazyScene), cacheCap: lazySceneCacheBudget,
	}
	if err := pack.loadTables(raw); err != nil {
		return nil, err
	}
	codec, err := pack.resolveStringCodecLazy(opt, scnCnt)
	if err != nil {
		return nil, err
	}
	pack.Codec = codec
	return pack, nil
}

// pckEntryOffset 是条目偏移的非负形式（Rust 的 offset.max(0)）：
// 损坏文件里 offset 可为负，截断到 0 后再做任何切片运算。
func pckEntryOffset(e CIndex) int {
	if e.Offset < 0 {
		return 0
	}
	return int(e.Offset)
}

// pckSceneCount 取场景数：优先 scn_data_cnt，退回索引数。
//
// 两个字段不一致是发行版的常见现象（scn_data_cnt 被写成 0 但索引表完整），
// 取较大的一方保证不丢场景。
func pckSceneCount(header *PackScnHeader) int {
	cnt := int(header.ScnDataCnt)
	if cnt <= 0 {
		cnt = int(header.ScnDataIndexCnt)
	}
	if cnt < 0 {
		return 0
	}
	return cnt
}

// pckStepKey 返回第 i 字节的解密键（exe 层 + easy 层叠加）。
func pckStepKey(opt ScenePckOptions, header *PackScnHeader, i int) byte {
	var k byte
	if header.ScnDataExeAngouMod != 0 && len(opt.ExeAngou) > 0 {
		k ^= opt.ExeAngou[i%len(opt.ExeAngou)]
	}
	if len(opt.EasyAngou) > 0 {
		k ^= opt.EasyAngou[i%len(opt.EasyAngou)]
	}
	return k
}

// pckXorWithKeys 对场景块应用两层异或（原地）。
//
// 两层分开调用而不是逐字节叠一次：ExeAngou 只有 16 字节，EasyAngou 是 256
// 字节，分开走各自的整轮循环比每字节两次取模快。
func pckXorWithKeys(chunk []byte, opt ScenePckOptions, header *PackScnHeader) {
	if header.ScnDataExeAngouMod != 0 && len(opt.ExeAngou) > 0 {
		XORCycleInPlace(chunk, opt.ExeAngou)
	}
	if len(opt.EasyAngou) > 0 {
		XORCycleInPlace(chunk, opt.EasyAngou)
	}
}

// loadTables 读取名字表与增量表（两种模式共用，都在场景数据之前）。
func (p *ScenePck) loadTables(buf []byte) error {
	h := p.Header
	p.ScnName = nil
	p.scnNameIndex = make(map[string]int, 256)
	nameCnt := int(h.ScnNameCnt)
	nameIdxOfs := int(h.ScnNameIndexListOfs)
	nameListOfs := int(h.ScnNameListOfs)
	if nameCnt > 0 && nameIdxOfs >= 0 && nameListOfs >= 0 && nameIdxOfs+nameCnt*8 <= len(buf) && nameListOfs <= len(buf) {
		p.ScnName = make([]string, nameCnt)
		for i := 0; i < nameCnt; i++ {
			idx, err := readCIndex(buf, nameIdxOfs+i*8)
			if err != nil {
				return err
			}
			name, ok := pckReadUTF16Units(buf, int64(nameListOfs)+int64(idx.Offset)*2, int(idx.Size))
			if !ok {
				// 名字表损坏就跳过该条目，而不是整包打不开：缺一个名字只影响
				// 该场景无法按名寻址，其余场景照常可玩。
				continue
			}
			p.ScnName[i] = name
			if name != "" {
				// Rust read_scene_name_map 用 map.insert：重复场景名后者胜。
				p.scnNameIndex[name] = i
			}
		}
	}

	var err error
	p.IncPropNames, err = pckReadIndexedUTF16NameMap(buf, int(h.IncPropNameIndexListOfs), int(h.IncPropNameCnt), int(h.IncPropNameListOfs))
	if err != nil {
		return err
	}
	p.IncCmdNames, err = pckReadIndexedUTF16NameMap(buf, int(h.IncCmdNameIndexListOfs), int(h.IncCmdNameCnt), int(h.IncCmdNameListOfs))
	if err != nil {
		return err
	}
	p.IncProps, err = pckReadIncProps(buf, int(h.IncPropListOfs), int(h.IncPropCnt))
	if err != nil {
		return err
	}
	p.IncCmds, err = pckReadIncCmds(buf, int(h.IncCmdListOfs), int(h.IncCmdCnt))
	if err != nil {
		return err
	}
	return nil
}

func pckReadUTF16Units(buf []byte, byteOff int64, units int) (string, bool) {
	if byteOff < 0 || units < 0 {
		return "", false
	}
	byteEnd := byteOff + int64(units)*2
	if byteEnd > int64(len(buf)) {
		return "", false
	}
	start := int(byteOff)
	words := make([]uint16, 0, units)
	for i := 0; i < units; i++ {
		w := uint16(buf[start+i*2]) | uint16(buf[start+i*2+1])<<8
		if w == 0 {
			break
		}
		words = append(words, w)
	}
	return string(utf16.Decode(words)), true
}

func pckReadIndexedUTF16NameMap(buf []byte, indexListOfs, count, listOfs int) (map[uint32]string, error) {
	out := make(map[uint32]string, count)
	if count <= 0 || indexListOfs < 0 || listOfs < 0 || listOfs > len(buf) ||
		indexListOfs+count*8 > len(buf) {
		return out, nil
	}
	for i := 0; i < count; i++ {
		idx, err := readCIndex(buf, indexListOfs+i*8)
		if err != nil {
			return nil, err
		}
		name, ok := pckReadUTF16Units(buf, int64(listOfs)+int64(idx.Offset)*2, int(idx.Size))
		if ok && name != "" {
			out[uint32(i)] = name
		}
	}
	return out, nil
}

func pckReadIncProps(buf []byte, listOfs, count int) ([]PackIncProp, error) {
	if count <= 0 {
		return nil, nil
	}
	if listOfs < 0 || listOfs+count*8 > len(buf) {
		return nil, ErrPckHeader
	}
	out := make([]PackIncProp, count)
	for i := 0; i < count; i++ {
		at := listOfs + i*8
		out[i] = PackIncProp{
			Form: int32(binary.LittleEndian.Uint32(buf[at : at+4])),
			Size: int32(binary.LittleEndian.Uint32(buf[at+4 : at+8])),
		}
	}
	return out, nil
}

func pckReadIncCmds(buf []byte, listOfs, count int) ([]PackIncCmd, error) {
	if count <= 0 {
		return nil, nil
	}
	if listOfs < 0 || listOfs+count*8 > len(buf) {
		return nil, ErrPckHeader
	}
	out := make([]PackIncCmd, count)
	for i := 0; i < count; i++ {
		at := listOfs + i*8
		out[i] = PackIncCmd{
			ScnNo:  int32(binary.LittleEndian.Uint32(buf[at : at+4])),
			Offset: int32(binary.LittleEndian.Uint32(buf[at+4 : at+8])),
		}
	}
	return out, nil
}

func (p *ScenePck) buildRangesRebuilt(idxList []CIndex) {
	idxOfs := int(p.Header.ScnDataIndexListOfs)
	p.ranges = make([]sceneRange, len(idxList))
	for i := range idxList {
		// 重建后索引表已改成"连续偏移 + 新大小"，直接读回即可。
		e, err := readCIndex(p.buf, idxOfs+i*8)
		if err != nil {
			continue
		}
		if e.Size <= 0 || e.Offset < 0 {
			continue
		}
		start := int(p.Header.ScnDataListOfs) + int(e.Offset)
		if start < 0 || start > len(p.buf) {
			continue
		}
		end := start + int(e.Size)
		if end > len(p.buf) {
			end = len(p.buf)
		}
		p.ranges[i] = sceneRange{start, end}
	}
}

// resolveStringCodec 在 Rebuild 模式下决定字符串解码方式。
func (p *ScenePck) resolveStringCodec(opt ScenePckOptions) (SceneStringCodec, error) {
	switch opt.Strings {
	case StringsOverrideNone:
		return SceneStringsPlain, nil
	case StringsOverrideXor:
		return SceneStringsXor, nil
	}
	// MDL：把每个场景的字符串表按两种方式各自喂给 deflate，谁压得更小谁赢。
	var plainBuf, xorBuf bytes.Buffer
	totalUnits := 0
	for scnNo := 0; scnNo < len(p.ranges); scnNo++ {
		chunk := p.sceneData(scnNo)
		if len(chunk) == 0 {
			continue
		}
		// 头损坏的个别场景跳过（先写临时缓冲，失败整段丢弃不污染检测流），
		// 而不是让一个坏场景把整包检测打回 Xor。Rust MdlDetector 对坏头同理。
		var tmpPlain, tmpXor bytes.Buffer
		units, err := p.writeMdlCandidates(&tmpPlain, &tmpXor, scnNo, chunk)
		if err != nil {
			continue
		}
		plainBuf.Write(tmpPlain.Bytes())
		xorBuf.Write(tmpXor.Bytes())
		totalUnits += units
	}
	return pckChooseMdl(plainBuf, xorBuf, totalUnits)
}

// resolveStringCodecLazy 在 Lazy 模式下逐场景解压后再做 MDL 检测。
func (p *ScenePck) resolveStringCodecLazy(opt ScenePckOptions, scnCnt int) (SceneStringCodec, error) {
	switch opt.Strings {
	case StringsOverrideNone:
		return SceneStringsPlain, nil
	case StringsOverrideXor:
		return SceneStringsXor, nil
	}
	var plainBuf, xorBuf bytes.Buffer
	totalUnits := 0
	for scnNo := 0; scnNo < scnCnt; scnNo++ {
		chunk := p.sceneData(scnNo)
		if len(chunk) == 0 {
			continue
		}
		// 同 Rebuild 路径：坏头场景跳过，不断整包检测。
		var tmpPlain, tmpXor bytes.Buffer
		units, err := p.writeMdlCandidates(&tmpPlain, &tmpXor, scnNo, chunk)
		if err != nil {
			continue
		}
		plainBuf.Write(tmpPlain.Bytes())
		xorBuf.Write(tmpXor.Bytes())
		totalUnits += units
	}
	return pckChooseMdl(plainBuf, xorBuf, totalUnits)
}

func pckChooseMdl(plainBuf, xorBuf bytes.Buffer, totalUnits int) (SceneStringCodec, error) {
	// 用 raw deflate 压缩后的长度做比较（等价于原版 flate2 DeflateEncoder
	// level9 的输出长度）：只读式检测，不需要还原具体字节，只要一个稳定的
	// 相对指标。注意必须用 raw deflate（不是 zlib/gzip）：原版就是裸流，
	// 包了头尾会让"哪个更短"的判断整体偏移。
	if totalUnits == 0 {
		return SceneStringsXor, nil
	}
	plainLen, err := pckDeflateLen(plainBuf.Bytes())
	if err != nil {
		return SceneStringsXor, err
	}
	xorLen, err := pckDeflateLen(xorBuf.Bytes())
	if err != nil {
		return SceneStringsXor, err
	}
	// 平手或差异不显著时保持历史的 Xor 行为：原版注释明确说 MDL 必须
	// 严格偏好 Plain 才关闭异或，否则老作品会被误判成明文。
	if plainLen < xorLen {
		return SceneStringsPlain, nil
	}
	return SceneStringsXor, nil
}

// writeMdlCandidates 把一个场景的字符串表按 Plain/Xor 两种解码写入候选流。
func (p *ScenePck) writeMdlCandidates(plain, xor *bytes.Buffer, scnNo int, chunk []byte) (int, error) {
	_, strCnt, strListOfs, strIndexOfs, err := pckReadSceneStringHeader(chunk)
	if err != nil {
		return 0, err
	}
	if strIndexOfs+strCnt*8 > len(chunk) || strListOfs > len(chunk) {
		return 0, nil
	}
	plain.Write(pckU32Bytes(scnNo))
	xor.Write(pckU32Bytes(scnNo))
	total := 0
	for strID := 0; strID < strCnt; strID++ {
		idx, err := readCIndex(chunk, strIndexOfs+strID*8)
		if err != nil {
			return total, err
		}
		plain.Write(pckU32Bytes(strID))
		xor.Write(pckU32Bytes(strID))
		units, ok := pckWriteStringCandidate(plain, chunk, strListOfs, idx, strID, SceneStringsPlain)
		if !ok {
			return total, ErrPckStringOOB
		}
		if _, ok := pckWriteStringCandidate(xor, chunk, strListOfs, idx, strID, SceneStringsXor); !ok {
			return total, ErrPckStringOOB
		}
		total += units
	}
	return total, nil
}

// pckDeflateLen 返回 raw deflate 压缩后的字节数（不计头尾）。
func pckDeflateLen(data []byte) (int, error) {
	if len(data) == 0 {
		return 0, nil
	}
	var buf bytes.Buffer
	w, err := flate.NewWriter(&buf, flate.BestCompression)
	if err != nil {
		return 0, err
	}
	if _, err := w.Write(data); err != nil {
		return 0, err
	}
	if err := w.Close(); err != nil {
		return 0, err
	}
	return buf.Len(), nil
}

func pckU32Bytes(v int) []byte {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], uint32(v))
	return b[:]
}

// pckWriteStringCandidate 写一条字符串候选（u32 单元数 + UTF-16 单元）。
func pckWriteStringCandidate(out *bytes.Buffer, chunk []byte, strListOfs int, idx CIndex, strID int, codec SceneStringCodec) (int, bool) {
	if idx.Offset < 0 || idx.Size < 0 {
		return 0, false
	}
	units := int(idx.Size)
	byteOff := strListOfs + int(idx.Offset)*2
	byteEnd := byteOff + units*2
	if byteEnd > len(chunk) {
		return 0, false
	}
	out.Write(pckU32Bytes(units))
	key := SceneStringXorKey(uint32(strID))
	for u := 0; u < units; u++ {
		raw := uint16(chunk[byteOff+u*2]) | uint16(chunk[byteOff+u*2+1])<<8
		if codec == SceneStringsXor {
			raw ^= key
		}
		var b [2]byte
		binary.LittleEndian.PutUint16(b[:], raw)
		out.Write(b[:])
	}
	return units, true
}

// pckReadSceneStringHeader 从场景块前 28 字节取字符串表三要素。
func pckReadSceneStringHeader(chunk []byte) (headerSize, strCnt, strListOfs, strIndexOfs int, err error) {
	if len(chunk) < 28 {
		return 0, 0, 0, 0, ErrPckHeader
	}
	headerSize = int(int32(binary.LittleEndian.Uint32(chunk[0:4])))
	strIndexOfs = int(int32(binary.LittleEndian.Uint32(chunk[12:16])))
	strCnt = int(int32(binary.LittleEndian.Uint32(chunk[16:20])))
	strListOfs = int(int32(binary.LittleEndian.Uint32(chunk[20:24])))
	if strIndexOfs < 0 || strCnt < 0 || strListOfs < 0 {
		return 0, 0, 0, 0, ErrPckHeader
	}
	return headerSize, strCnt, strListOfs, strIndexOfs, nil
}

// sceneData 返回第 scnNo 个场景的**已解压**字节。
//
// Rebuild 模式下是 buf 的零拷贝切片；Lazy 模式下按需解压并进 LRU 缓存。
// 调用方绝不能修改返回值（多数情况下它与整包共享底层数组）。
func (p *ScenePck) sceneData(scnNo int) []byte {
	if scnNo < 0 || scnNo >= len(p.ranges) {
		return nil
	}
	r := p.ranges[scnNo]
	if r.start >= r.end {
		return nil
	}
	if p.mode == PckRebuilt || !p.compressed {
		if r.end > len(p.buf) {
			return nil
		}
		return p.buf[r.start:r.end]
	}
	p.cacheMu.Lock()
	if e, ok := p.cache[scnNo]; ok {
		// 命中：提到 LRU 队首。
		p.touchLRU(scnNo)
		data := e.data
		p.cacheMu.Unlock()
		return data
	}
	p.cacheMu.Unlock()

	// 解压在锁外做：它可能耗时几十毫秒，持锁会阻塞同帧的其它场景访问。
	var dec Decoder
	data, err := dec.UnpackLenient(p.buf[r.start:r.end])
	if err != nil {
		return nil
	}

	p.cacheMu.Lock()
	p.cache[scnNo] = &lazyScene{data: data}
	p.touchLRU(scnNo)
	p.cacheBytes += len(data)
	p.evictLRU()
	p.cacheMu.Unlock()
	return data
}

func (p *ScenePck) touchLRU(scnNo int) {
	for i, v := range p.lru {
		if v == scnNo {
			copy(p.lru[1:i+1], p.lru[:i])
			p.lru[0] = scnNo
			return
		}
	}
	p.lru = append(p.lru, 0)
	copy(p.lru[1:], p.lru[:len(p.lru)-1])
	p.lru[0] = scnNo
}

func (p *ScenePck) evictLRU() {
	for p.cacheBytes > p.cacheCap && len(p.lru) > 0 {
		victim := p.lru[len(p.lru)-1]
		p.lru = p.lru[:len(p.lru)-1]
		if e, ok := p.cache[victim]; ok {
			p.cacheBytes -= len(e.data)
			delete(p.cache, victim)
		}
	}
}

// SceneCount 返回场景数量。
func (p *ScenePck) SceneCount() int { return len(p.ranges) }

// FindSceneNo 按名字或十进制序号解析场景号。
//
// 顺序与原引擎一致：先尝试整数（+ 前缀也接受），再精确名，最后 ASCII
// 大小写不敏感回退。返回 -1 表示找不到。
func (p *ScenePck) FindSceneNo(name string) int {
	if name == "" {
		return -1
	}
	s := name
	if s[0] == '+' {
		s = s[1:]
	}
	if s != "" && allDigits(s) {
		v := 0
		for i := 0; i < len(s); i++ {
			v = v*10 + int(s[i]-'0')
			if v > 1<<30 {
				break
			}
		}
		return v
	}
	if no, ok := p.scnNameIndex[name]; ok {
		return no
	}
	up := asciiUpper(name)
	for k, no := range p.scnNameIndex {
		if asciiUpper(k) == up {
			return no
		}
	}
	return -1
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// SceneName 返回场景号对应的名字。
func (p *ScenePck) SceneName(no int) string {
	if no < 0 || no >= len(p.ScnName) {
		return ""
	}
	return p.ScnName[no]
}

// FindIncCmdNo 按名字找增量命令编号（ASCII 大小写不敏感）。
func (p *ScenePck) FindIncCmdNo(name string) (uint32, bool) {
	up := asciiUpper(name)
	for no, n := range p.IncCmdNames {
		if asciiUpper(n) == up {
			return no, true
		}
	}
	return 0, false
}

// SortedSceneNames 给出按序号排列的非空场景名（调试/日志用）。
func (p *ScenePck) SortedSceneNames() []string {
	out := make([]string, 0, len(p.ScnName))
	for _, n := range p.ScnName {
		if n != "" {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// ---- 场景字符串解码（VM 侧用）--------------------------------------------

// SceneString 解码第 scnNo 个场景的第 strID 条字符串。
//
// 返回 (字符串, 成功)。SCN 的字符串表就是剧本文字的来源；解码后的内容
// 会以 TextRun 交给 Flutter，不做任何字形处理。
func (p *ScenePck) SceneString(scnNo, strID int) (string, bool) {
	chunk := p.sceneData(scnNo)
	if len(chunk) == 0 {
		return "", false
	}
	_, strCnt, strListOfs, strIndexOfs, err := pckReadSceneStringHeader(chunk)
	if err != nil || strID < 0 || strID >= strCnt {
		return "", false
	}
	idx, err := readCIndex(chunk, strIndexOfs+strID*8)
	if err != nil || idx.Offset < 0 || idx.Size < 0 {
		return "", false
	}
	units := int(idx.Size)
	byteOff := strListOfs + int(idx.Offset)*2
	byteEnd := byteOff + units*2
	if byteEnd > len(chunk) {
		return "", false
	}
	key := SceneStringXorKey(uint32(strID))
	words := make([]uint16, units)
	for u := 0; u < units; u++ {
		w := uint16(chunk[byteOff+u*2]) | uint16(chunk[byteOff+u*2+1])<<8
		if p.Codec == SceneStringsXor {
			w ^= key
		}
		words[u] = w
	}
	return string(utf16.Decode(words)), true
}

// SceneStringCount 返回第 scnNo 个场景的字符串条数。
func (p *ScenePck) SceneStringCount(scnNo int) int {
	chunk := p.sceneData(scnNo)
	if len(chunk) == 0 {
		return 0
	}
	_, strCnt, _, _, err := pckReadSceneStringHeader(chunk)
	if err != nil {
		return 0
	}
	return strCnt
}

// IncCmdAt 查询某场景某偏移的增量命令（SCN 解释器解析命令时用到）。
func (p *ScenePck) IncCmdAt(scnNo, offset int) (uint32, bool) {
	// 增量表很小（一般 <100 条），线性扫描足够；建索引反而要在每次加载
	// 后维护一张可能过期的表。
	for i := range p.IncCmds {
		c := &p.IncCmds[i]
		if int(c.ScnNo) == scnNo && int(c.Offset) == offset {
			return uint32(i), true
		}
	}
	return 0, false
}

// IncPropAt 查询某场景的属性声明（按序号，序号即表索引）。
func (p *ScenePck) IncPropAt(no int) (PackIncProp, bool) {
	if no < 0 || no >= len(p.IncProps) {
		return PackIncProp{}, false
	}
	return p.IncProps[no], true
}


// IncCmd 返回第 index 条增量命令（session 的 SceneSource 用）。
func (p *ScenePck) IncCmd(index uint32) (int32, int32, bool) {
	if int(index) >= len(p.IncCmds) {
		return 0, 0, false
	}
	c := p.IncCmds[index]
	return c.ScnNo, c.Offset, true
}

// IncCmdCount 返回增量命令条数。
func (p *ScenePck) IncCmdCount() int { return len(p.IncCmds) }

// IncPropCount 返回包级属性声明条数。
func (p *ScenePck) IncPropCount() int { return len(p.IncProps) }

// IncCmdName 返回第 index 条增量命令的名字。
func (p *ScenePck) IncCmdName(index uint32) string {
	if n, ok := p.IncCmdNames[index]; ok {
		return n
	}
	return ""
}

// SceneNameByNo 按编号取场景名（VM 跨场景调用时反查）。
func (p *ScenePck) SceneNameByNo(no int) string { return p.SceneName(no) }

// SceneData 对外暴露第 scnNo 个场景的已解压字节（session/VM 适配层用）。
// 返回值与内部缓冲共享存储，调用方不得修改。
func (p *ScenePck) SceneData(scnNo int) []byte { return p.sceneData(scnNo) }
