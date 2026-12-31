// Package origsave 读取 TMR-Hiro 原版存档（save/savedata.NNN）。
//
// 原版存档有两套布局：
//   - 旧世代（MAIMIKO）：全局槽 0 固定 0xFB279 字节，普通槽固定 0xD48
//     （3400）字节；缩略图是独立的 save/savedataNNN.bmp（96×72、24bpp）。
//   - 新世代（受胎島/リベンジルーム/褐色巨乳の女戦士）：全局槽是
//     “从内存 save+0x2F8 起的一段转储”，文件大小 0xFD0B6 或 0xFDC6E。
//
// 这里只做**读取与导入**：原版普通槽里没有变量名表，数字库只能按
// bank[index] 还原（旧世代正文变量写作 $GLO008，正好对应 glo[8]）。
// 写回原版文件需要精确的舞台浮点结构，风险高于收益，暂不提供。
package origsave

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/core/textcodec"
)

const (
	// 旧世代（MAIMIKO）全局槽。
	OldGlobalSize = 0xFB279
	// 旧世代普通槽。
	OldSlotSize = 0xD48

	// 新世代全局槽：受胎島 1,036,470；リベンジルーム/褐色 1,039,470。
	NewGlobalJSize  = 0xFD0B6
	NewGlobalRFSize = 0xFDC6E

	newBitmapLen = 0xFA000
	newTailLen   = 0x1F16
)

// Variant 是原版世代。
type Variant uint8

const (
	VariantUnknown Variant = iota
	VariantMaimiko
	VariantJutaijima
	VariantRevengeRoom
	VariantFemaleWarrior
)

// Global 是解析后的全局槽。
type Global struct {
	Variant Variant
	Raw     []byte

	SYS []byte // 0x100
	STA []byte // 0x100
	HSC []byte // 0x800（旧）/ 0x7D0（新）
	CGV []byte

	ReadMarks []byte // 0xFA000 已读位图
	// OldTailRaw 是旧世代尾部（0x79 字节），用于音量/名字。
	OldTailRaw []byte
	// Tail 是新世代尾部（0x1F16）。
	Tail []byte
}

// ReadGlobal 读 <game>/save/savedata.000。
func ReadGlobal(gameDir string) (*Global, error) {
	path := filepath.Join(gameDir, "save", "savedata.000")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseGlobal(raw, filepath.Base(gameDir))
}

// ParseGlobal 按大小/字符串指纹识别世代并解析。
func ParseGlobal(raw []byte, gameSlug string) (*Global, error) {
	switch len(raw) {
	case OldGlobalSize:
		return parseOldGlobal(raw)
	case NewGlobalJSize:
		return parseNewGlobal(raw, VariantJutaijima)
	case NewGlobalRFSize:
		// 两种新世代的 tail 都含有各自的 BGM 名；按内容区分，
		// 不能只看大小（两者完全相同）。
		tail := raw[NewGlobalRFSize-newTailLen:]
		if strings.Contains(string(tail), "BGM02") {
			return parseNewGlobal(raw, VariantFemaleWarrior)
		}
		if strings.Contains(string(tail), "BGM11") {
			return parseNewGlobal(raw, VariantRevengeRoom)
		}
		slug := strings.ToLower(gameSlug)
		if strings.Contains(slug, "female") {
			return parseNewGlobal(raw, VariantFemaleWarrior)
		}
		return parseNewGlobal(raw, VariantRevengeRoom)
	default:
		return nil, fmt.Errorf("origsave: 未知全局存档大小 %d", len(raw))
	}
}

func parseOldGlobal(raw []byte) (*Global, error) {
	if len(raw) != OldGlobalSize {
		return nil, fmt.Errorf("origsave: MAIMIKO 全局槽大小非法")
	}
	g := &Global{Variant: VariantMaimiko, Raw: raw}
	// 旧世代文件顺序是 sys, sta, hsc, cgv（见 sub_4155C0 的 fwrite 顺序）。
	g.SYS = raw[0x000 : 0x100]
	g.STA = raw[0x100 : 0x200]
	g.HSC = raw[0x200 : 0xA00]
	g.CGV = raw[0xA00 : 0x1200]
	g.ReadMarks = raw[0x1200:0xFB200]
	g.OldTailRaw = raw[0xFB200:0xFB279]
	return g, nil
}

func parseNewGlobal(raw []byte, v Variant) (*Global, error) {
	core := NewGlobalJSize - newBitmapLen - newTailLen
	if v != VariantJutaijima {
		core = NewGlobalRFSize - newBitmapLen - newTailLen
	}
	if len(raw) != core+newBitmapLen+newTailLen {
		return nil, fmt.Errorf("origsave: 新世代全局槽大小非法")
	}
	g := &Global{Variant: v, Raw: raw}
	// 新世代文件顺序是 sta, sys, hsc(0x7D0), cgv(0x7D0)，之后才是位图。
	g.STA = raw[0x000 : 0x100]
	g.SYS = raw[0x100 : 0x200]
	g.HSC = raw[0x200 : 0x9D0]
	g.CGV = raw[0x9D0 : 0x11A0]
	g.ReadMarks = raw[core : core+newBitmapLen]
	g.Tail = raw[core+newBitmapLen:]
	return g, nil
}

// Read 报告 (script,line) 是否已读。索引与原版一致：script*512 + line/8。
func (g *Global) Read(script, line int) bool {
	if g == nil || script < 0 || script >= 2000 || line < 0 || line >= 4096 {
		return false
	}
	off := script*512 + line/8
	if off >= len(g.ReadMarks) {
		return false
	}
	return g.ReadMarks[off]&(1<<uint(line&7)) != 0
}

// UnlockedCG 返回第 index 个 CG 是否解锁（index 是 _var/var 的 [HCG]/[CG] 顺序）。
func (g *Global) UnlockedCG(index int) bool {
	if g == nil || index < 0 || index >= len(g.CGV) {
		return false
	}
	return g.CGV[index] != 0
}

// UnlockedScene 返回第 index 个 H 场景是否解锁。
func (g *Global) UnlockedScene(index int) bool {
	if g == nil || index < 0 || index >= len(g.HSC) {
		return false
	}
	return g.HSC[index] != 0
}

// SlotData 是原版普通槽的可导入字段。
type SlotData struct {
	Raw    []byte
	Title  string
	SavedAt time.Time
	BGM    string
	Script string
	Index  int
	Frames []Frame
	Chars  [12][0x74]byte
	Banks  map[string][]byte
}

// Frame 是一个调用栈帧。
type Frame struct {
	Script string
	Record int
}

// IsOldSlot 判断文件是否是 MAIMIKO 的 3400 字节普通槽。
func IsOldSlot(raw []byte) bool {
	if len(raw) != OldSlotSize {
		return false
	}
	// 标题头固定 "%3d: %2d/%2d %02d:%02d ..."。
	return raw[3] == ':' && raw[7] == '/' && raw[13] == ':' && raw[16] == ' '
}

// ParseOldSlot 解析 MAIMIKO 普通槽。
func ParseOldSlot(raw []byte) (*SlotData, error) {
	if !IsOldSlot(raw) {
		return nil, fmt.Errorf("origsave: 不是 MAIMIKO 普通槽")
	}
	s := &SlotData{Raw: raw, Banks: map[string][]byte{}}
	s.Banks["tmp"] = raw[0x100:0x200]
	s.Banks["glo"] = raw[0x200:0x300]
	s.Banks["map"] = raw[0x300:0x364]
	s.Banks["ssf"] = raw[0x364:0x42C]
	titleEnd := 250
	for i := 17; i < titleEnd; i++ {
		if raw[i] == 0 {
			titleEnd = i
			break
		}
	}
	s.Title = strings.TrimSpace(textcodec.DecodeCP932(raw[17:titleEnd]))
	// 时间只在标题头里，且没有年份。
	month := atoi2(raw[5:7])
	day := atoi2(raw[8:10])
	hour := atoi2(raw[11:13])
	minute := atoi2(raw[14:16])
	s.SavedAt = time.Date(time.Now().Year(), time.Month(maxInt(month, 1)), maxInt(day, 1), hour, minute, 0, 0, time.Local)

	depth := int(binary.LittleEndian.Uint32(raw[0x790:0x794]))
	if depth > 20 {
		return nil, fmt.Errorf("origsave: 调用栈深度 %d 非法", depth)
	}
	for i := 0; i < depth; i++ {
		off := 0x470 + i*40
		nameEnd := off
		for nameEnd < off+32 && raw[nameEnd] != 0 {
			nameEnd++
		}
		name := strings.TrimSpace(string(raw[off:nameEnd]))
		if name == "" {
			continue
		}
		record := int(binary.LittleEndian.Uint16(raw[off+32 : off+34]))
		s.Frames = append(s.Frames, Frame{Script: name, Record: record})
	}
	if len(s.Frames) > 0 {
		last := s.Frames[len(s.Frames)-1]
		s.Script, s.Index = last.Script, last.Record
	}
	bgm := raw[0xD04:0xD24]
	end := 0
	for end < len(bgm) && bgm[end] != 0 {
		end++
	}
	s.BGM = strings.TrimSpace(textcodec.DecodeCP932(bgm[:end]))
	for i := 0; i < 12; i++ {
		off := 0x794 + i*0x74
		copy(s.Chars[i][:], raw[off:off+0x74])
	}
	return s, nil
}

// BanksToTextVars 把旧世代数字库映射成文本 VM 的 $bankNNN 变量。
//
// 正文变量写作 $GLO008 / $sys101：三家字母 + 三位序号，正好对应
// bank[index]；0..255 的字节用 3 位十进制。值是 u8，所以原版变量
// 不会超过 255（文本命令的赋值也按字节写回原版槽）。
func (s *SlotData) BanksToTextVars() map[string]int32 {
	out := make(map[string]int32)
	for name, bank := range s.Banks {
		for i, value := range bank {
			key := fmt.Sprintf("$%s%03d", name, i)
			out[key] = int32(value)
		}
	}
	return out
}

// CharName 取槽内前 32 字节的名字。
func CharName(slot []byte) string {
	if len(slot) < 0x20 {
		return ""
	}
	end := 0
	for end < 0x20 && slot[end] != 0 {
		end++
	}
	return strings.TrimSpace(textcodec.DecodeCP932(slot[:end]))
}

// ScanSlots 枚举 save/savedata.001..100，返回可解析的槽号与数据。
func ScanSlots(gameDir string) (map[uint32]*SlotData, error) {
	out := make(map[uint32]*SlotData)
	for slot := uint32(1); slot <= 100; slot++ {
		path := filepath.Join(gameDir, "save", fmt.Sprintf("savedata.%03d", slot))
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		data, err := ParseOldSlot(raw)
		if err != nil {
			continue
		}
		out[slot] = data
	}
	return out, nil
}

func atoi2(b []byte) int {
	if len(b) != 2 {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return 0
	}
	return n
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
