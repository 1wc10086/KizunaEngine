package format

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// 本文件对应 Rust format/save.rs：SaveHeader（玩法存档头）+ Csv2Layout/Csv2Save（CSV2/CSP 容器）。
// 容器的压缩算法与 PB 图像写入共用原版 2048 字节 LZSS 字典。

// SaveFamily 取值（Rust SaveFamily）。
const (
	SaveFamilyCMVS = 0 // CMVS CSV2..CSV9；槽位 N = saveNNN.dat
	SaveFamilyCVNS = 1 // CVNS CSP1..CSP9；槽位 N = save(N+1).dat（save000.dat 是 CSS0 系统档）
)

const saveHeaderSize = 600
const saveHeaderReadLimit = 512

// saveMaxPayload 对应 Rust cmvs_core::MAX_PAYLOAD（64 MiB）。
const saveMaxPayload = 64 * 1024 * 1024

var (
	saveCMVSKey = []byte("DAME_SAVE_IMAGE")
	saveCVNSKey = []byte("SAVE_IMAGE_ARC")
)

func saveLe16(b []byte, at int) uint16 { return uint16(b[at]) | uint16(b[at+1])<<8 }
func saveLe32(b []byte, at int) uint32 {
	return uint32(b[at]) | uint32(b[at+1])<<8 | uint32(b[at+2])<<16 | uint32(b[at+3])<<24
}

func saveKeyFor(family int) []byte {
	if family == SaveFamilyCVNS {
		return saveCVNSKey
	}
	return saveCMVSKey
}

// saveHeaderMatches 对应 Rust save.rs 的 header_matches（容器级签名，比 SaveHeader 更严）：
// CMVS 容器必须是 CSV2，CVNS 容器是 CSP1..CSP9。
func saveHeaderMatches(data []byte, family int) bool {
	if len(data) < 4 {
		return false
	}
	if family == SaveFamilyCVNS {
		return string(data[:3]) == "CSP" && data[3] >= '1' && data[3] <= '9'
	}
	return string(data[:4]) == "CSV2"
}

// SaveSlotFileNumber 对应 Rust SaveFamily::file：CVNS 的槽位 N 存放在 save(N+1).dat。
func SaveSlotFileNumber(family int, slot uint16) uint16 {
	if family == SaveFamilyCVNS {
		return slot + 1
	}
	return slot
}

// SlotInfo 为玩法存档槽位头信息（Rust format/save.rs 的 SaveHeader 可得字段）。
// Label 原文为 offset 16 起 NUL 结尾字节，前 19 字符固定为 YYYY-MM-DD HH:MM:SS，
// 其后余下部分即原引擎的标题/摘要文本（Title 与 Summary 同源，Summary 为去空白版）。
type SlotInfo struct {
	Index       uint32
	Exists      bool
	Title       string // 日期之后余下文本（原样）
	SavedAt     string // YYYY-MM-DD HH:MM:SS
	Summary     string // Title 的 TrimSpace 版
	Label       string // 完整 label 原文
	File        string // 绝对/相对路径（ParseSaveHeader 途径为空）
	Version     byte   // 魔法第四字符：CMVS '2'..'9'，CVNS '1'..'9'
	OrderingKey uint32 // Rust SaveHeader::ordering_key（仅年份后两位与偶数秒）
	Family      int    // 0=CMVS(CSV)，1=CVNS(CSP)
}

// ParseSaveHeader 按 Rust SaveHeader::parse_family 解析：
// CMVS 接受 CSV2..CSV9，CVNS 接受 CSP1..CSP9；label 须在 512 字节内 NUL 结尾且含日期前缀。
// Index 不从文件内容得出（置 0），由 ListSaveSlots 按文件名补齐。
func ParseSaveHeader(data []byte) (SlotInfo, error) {
	return parseSaveHeaderFamily(data, -1)
}

func parseSaveHeaderFamily(data []byte, wantFamily int) (SlotInfo, error) {
	if len(data) > saveHeaderReadLimit {
		data = data[:saveHeaderReadLimit]
	}
	if len(data) < 4 {
		return SlotInfo{}, fmt.Errorf("unsupported gameplay-save signature")
	}
	family := -1
	var first byte
	switch string(data[:3]) {
	case "CSV":
		family, first = SaveFamilyCMVS, '2'
	case "CSP":
		family, first = SaveFamilyCVNS, '1'
	}
	if family < 0 || data[3] < first || data[3] > '9' {
		return SlotInfo{}, fmt.Errorf("unsupported gameplay-save signature")
	}
	if wantFamily >= 0 && family != wantFamily {
		return SlotInfo{}, fmt.Errorf("unsupported gameplay-save signature")
	}
	if len(data) <= 16 {
		return SlotInfo{}, fmt.Errorf("save label is truncated or not NUL terminated")
	}
	end := bytes.IndexByte(data[16:], 0)
	if end < 0 {
		return SlotInfo{}, fmt.Errorf("save label is truncated or not NUL terminated")
	}
	label := data[16 : 16+end]
	if len(label) < 19 || label[4] != '-' || label[7] != '-' || label[10] != ' ' ||
		label[13] != ':' || label[16] != ':' {
		return SlotInfo{}, fmt.Errorf("save label lacks YYYY-MM-DD HH:MM:SS prefix")
	}
	for i := 0; i < 19; i++ {
		if i == 4 || i == 7 || i == 10 || i == 13 || i == 16 {
			continue
		}
		if label[i] < '0' || label[i] > '9' {
			return SlotInfo{}, fmt.Errorf("save label lacks YYYY-MM-DD HH:MM:SS prefix")
		}
	}
	pair := func(i int) uint32 { return uint32(label[i]-'0')*10 + uint32(label[i+1]-'0') }
	ordering := pair(2)<<25 | ((pair(5) & 15) << 21) | ((pair(8) & 31) << 16) |
		((pair(11) & 31) << 11) | ((pair(14) & 63) << 5) | ((pair(17) / 2) & 31)
	s := string(label)
	title := ""
	if len(s) > 19 {
		title = s[19:]
	}
	return SlotInfo{
		Exists: true, Title: title, SavedAt: s[:19], Summary: strings.TrimSpace(title),
		Label: s, Version: data[3], OrderingKey: ordering, Family: family,
	}, nil
}

// SaveRange 为容器内一段压缩数据的 [Start, End)（Rust std::ops::Range<usize>）。
type SaveRange struct {
	Start int
	End   int
}

// SaveContainerLayout 对应 Rust Csv2Layout：600 字节头 + 三段（snapshot/aux/script）的
// 压缩区间与解压后长度，以及尾部 16bit 校验和偏移。
type SaveContainerLayout struct {
	Header         SlotInfo
	Sections       [3]SaveRange
	DecodedSizes   [3]int
	ChecksumOffset int
}

// ParseSaveContainer 对应 Rust Csv2Layout::parse_family：
// 先校验固定头字段与三段的长度关系，再解析 SaveHeader。fileSize 是文件真实长度，
// data 可以只有头部前缀；两段长度必须一致到 checksum offset，且解压总长不超过 MAX_PAYLOAD。
func ParseSaveContainer(data []byte, fileSize uint64, family int) (*SaveContainerLayout, error) {
	if len(data) < saveHeaderSize {
		return nil, fmt.Errorf("truncated save container header")
	}
	if !saveHeaderMatches(data, family) || saveLe32(data, 4) != saveHeaderSize {
		return nil, fmt.Errorf("unsupported save container signature")
	}
	if saveLe16(data, 546) != 1 {
		return nil, fmt.Errorf("unsupported snapshot encoding mode")
	}
	if fileSize > saveMaxPayload {
		return nil, fmt.Errorf("save file exceeds research allocation limit")
	}
	end := uint64(saveLe32(data, 540))
	if end+2 != fileSize {
		return nil, fmt.Errorf("save file length differs from checksum offset")
	}
	cursor := uint64(saveHeaderSize)
	var ranges [3]SaveRange
	var decodedSizes [3]int
	var totalDecoded uint64
	for i := 0; i < 3; i++ {
		packed := uint64(saveLe32(data, 560+i*4))
		decoded := uint64(saveLe32(data, 580+i*4))
		if (packed == 0) != (decoded == 0) {
			return nil, fmt.Errorf("save section has inconsistent empty lengths")
		}
		next := cursor + packed
		totalDecoded += decoded
		if next > end || totalDecoded > saveMaxPayload {
			return nil, fmt.Errorf("save section lengths exceed bounds")
		}
		ranges[i] = SaveRange{Start: int(cursor), End: int(next)}
		decodedSizes[i] = int(decoded)
		cursor = next
	}
	if cursor != end {
		return nil, fmt.Errorf("save sections do not fill declared payload")
	}
	header, err := parseSaveHeaderFamily(data[:saveHeaderSize], family)
	if err != nil {
		return nil, err
	}
	return &SaveContainerLayout{
		Header: header, Sections: ranges, DecodedSizes: decodedSizes,
		ChecksumOffset: int(end),
	}, nil
}

// Csv2Save 对应 Rust Csv2Save：布局 + 三段解压结果。
type Csv2Save struct {
	Layout      *SaveContainerLayout
	Snapshot    []byte
	Auxiliary   []byte
	ScriptImage []byte // 已解压的 PS2A/PS3 脚本镜像
}

// DecodeCsv2Save 对应 Rust Csv2Save::decode_family：
// 校验 section0 校验和，按 key 反混淆后再 LZSS 解压三段。
func DecodeCsv2Save(data []byte, family int) (*Csv2Save, error) {
	layout, err := ParseSaveContainer(data, uint64(len(data)), family)
	if err != nil {
		return nil, err
	}
	first := data[layout.Sections[0].Start:layout.Sections[0].End]
	var checksum uint16
	for _, b := range first {
		checksum += uint16(b)
	}
	if layout.ChecksumOffset+2 > len(data) || checksum != saveLe16(data, layout.ChecksumOffset) {
		return nil, fmt.Errorf("save snapshot checksum mismatch")
	}
	key := saveKeyFor(family)
	decodedFirst := make([]byte, len(first))
	for i, b := range first {
		decodedFirst[i] = (b ^ key[i%len(key)]) + 128
	}
	snapshot, err := LZSSDecode(decodedFirst, layout.DecodedSizes[0])
	if err != nil {
		return nil, err
	}
	auxiliary, err := LZSSDecode(data[layout.Sections[1].Start:layout.Sections[1].End], layout.DecodedSizes[1])
	if err != nil {
		return nil, err
	}
	scriptImage, err := LZSSDecode(data[layout.Sections[2].Start:layout.Sections[2].End], layout.DecodedSizes[2])
	if err != nil {
		return nil, err
	}
	return &Csv2Save{Layout: layout, Snapshot: snapshot, Auxiliary: auxiliary, ScriptImage: scriptImage}, nil
}

// DecodeCsv2SaveAny 对应 Rust Csv2Save::decode_any：以 CSP 前缀判定 CVNS，其余按 CMVS。
func DecodeCsv2SaveAny(data []byte) (*Csv2Save, error) {
	family := SaveFamilyCMVS
	if len(data) >= 3 && string(data[:3]) == "CSP" {
		family = SaveFamilyCVNS
	}
	return DecodeCsv2Save(data, family)
}

// DecodeSaveAuxiliary 对应 Rust Csv2Save::decode_auxiliary：
// 只解析 600 字节头和 section 1（BMP 缩略图）；缩略图未启用时返回空数据。
func DecodeSaveAuxiliary(data []byte, family int) (SlotInfo, []byte, error) {
	if len(data) < saveHeaderSize {
		return SlotInfo{}, nil, fmt.Errorf("truncated save container header")
	}
	if !saveHeaderMatches(data, family) || saveLe32(data, 4) != saveHeaderSize {
		return SlotInfo{}, nil, fmt.Errorf("unsupported save container signature")
	}
	header, err := parseSaveHeaderFamily(data[:saveHeaderSize], family)
	if err != nil {
		return SlotInfo{}, nil, err
	}
	thumbEnabled := saveLe16(data, 548) != 0
	sec0Packed := uint64(saveLe32(data, 560))
	sec1Packed := uint64(saveLe32(data, 564))
	sec1Decoded := uint64(saveLe32(data, 584))
	if !thumbEnabled || sec1Packed == 0 || sec1Decoded == 0 {
		return header, nil, nil
	}
	if sec1Decoded > saveMaxPayload {
		return SlotInfo{}, nil, fmt.Errorf("save thumbnail exceeds research allocation limit")
	}
	start := uint64(saveHeaderSize) + sec0Packed
	end := start + sec1Packed
	if end > uint64(len(data)) {
		return SlotInfo{}, nil, fmt.Errorf("truncated save thumbnail section")
	}
	auxiliary, err := LZSSDecode(data[start:end], int(sec1Decoded))
	if err != nil {
		return SlotInfo{}, nil, err
	}
	return header, auxiliary, nil
}

// ListSaveSlots 扫描 dir 下 saveNNN.dat 玩法槽位（不含系统存档）：
// CMVS family=0：文件号即槽位 Index；CVNS family=1：save000.dat 为 CSS0 系统存档，
// 槽位 N 对应 save(N+1).dat，故 Index=文件号-1 且跳过 000。
// 只列存在的文件并按 Index 升序；头解析失败的仍列出（Exists=true，其余字段为空）。
func ListSaveSlots(dir string, family int) []SlotInfo {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []SlotInfo
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		lower := strings.ToLower(name)
		if !strings.HasPrefix(lower, "save") || !strings.HasSuffix(lower, ".dat") {
			continue
		}
		numStr := lower[4 : len(lower)-4]
		n, err := strconv.Atoi(numStr)
		if err != nil || n < 0 {
			continue
		}
		var idx uint32
		if family == SaveFamilyCVNS {
			if n == 0 {
				continue // CVNS save000.dat = CSS0 系统存档，非玩法槽位
			}
			idx = uint32(n - 1)
		} else {
			idx = uint32(n)
		}
		info := SlotInfo{Index: idx, Exists: true, Family: family, File: filepath.Join(dir, name)}
		if head, err := readSaveHead(info.File, saveHeaderSize); err == nil {
			if parsed, err := parseSaveHeaderFamily(head, family); err == nil {
				parsed.Index = idx
				parsed.File = info.File
				info = parsed
			}
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Index < out[j].Index })
	return out
}

func readSaveHead(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, n)
	m, err := f.Read(buf)
	if err != nil && m == 0 {
		return nil, err
	}
	return buf[:m], nil
}

// SystemSaveGameID 读 dir 下系统存档的游戏标识，读不到返回 0：
// CMVS system.dat 为 CSS1，标识在头偏移 68（u32 LE，Rust Css1Layout::game_id）；
// CVNS save000.dat 为 CSS0，头结构不同、无此字段，校验魔数/头长/编码模式通过也返回 0。
// 注：部分 CMVS 版本（20070119 等）CSS1 偏移 68 恒 0，Rust 同样视为常量 0 而非标识。
func SystemSaveGameID(dir string) uint32 {
	for _, name := range []string{"system.dat", "SYSTEM.DAT"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err == nil && len(data) >= 360 && string(data[:4]) == "CSS1" &&
			saveLe32(data, 4) == 104 && saveLe16(data, 76) == 1 {
			return saveLe32(data, 68)
		}
	}
	for _, name := range []string{"save000.dat", "SAVE000.DAT"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		// CSS0 只做最小头校验；无 game_id 字段，仍返回 0（存在但 CVNS 前代无此概念）。
		_ = err
		if err == nil && len(data) >= 602 && string(data[:4]) == "CSS0" &&
			saveLe32(data, 4) == 600 && saveLe16(data, 544) == 1 {
			return 0
		}
	}
	return 0
}

// EncodeCsv2Save 按原版写出 CSV2/CSP 文件，包括加密后的快照段校验和。
func EncodeCsv2Save(family int, header, snapshot, auxiliary, script []byte) ([]byte, error) {
	if len(header) != saveHeaderSize || !saveHeaderMatches(header, family) || saveLe32(header, 4) != saveHeaderSize {
		return nil, fmt.Errorf("unexpected save container header")
	}
	if len(snapshot) == 0 || len(script) == 0 {
		return nil, fmt.Errorf("save snapshot and script image must not be empty")
	}
	sections := [3][]byte{snapshot, auxiliary, script}
	total := 0
	end := saveHeaderSize
	var packed [3][]byte
	for i, section := range sections {
		total += len(section)
		if total > saveMaxPayload {
			return nil, fmt.Errorf("save sections exceed allocation limit")
		}
		packed[i] = pbLZSSEncode(section)
		end += len(packed[i])
	}
	if end+2 > saveMaxPayload {
		return nil, fmt.Errorf("save file exceeds allocation limit")
	}
	out := append([]byte(nil), header...)
	binary.LittleEndian.PutUint32(out[540:], uint32(end))
	binary.LittleEndian.PutUint16(out[546:], 1)
	for i, section := range sections {
		binary.LittleEndian.PutUint32(out[560+4*i:], uint32(len(packed[i])))
		binary.LittleEndian.PutUint32(out[580+4*i:], uint32(len(section)))
	}
	key := saveKeyFor(family)
	var checksum uint16
	for i, b := range packed[0] {
		stored := (b + 128) ^ key[i%len(key)]
		checksum += uint16(stored)
		out = append(out, stored)
	}
	out = append(out, packed[1]...)
	out = append(out, packed[2]...)
	return binary.LittleEndian.AppendUint16(out, checksum), nil
}
