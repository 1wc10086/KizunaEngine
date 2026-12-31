package classic

import (
	"bytes"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/text/encoding/japanese"
	"kizuna/enginego/core"
)

// DC1 与 DC2 的普通 RPG 存档都不是 ADV 结构。两作共用 33 字节签名与
// 「签名 + 4 字节 key（仅低字节参与 XOR）+ 定长 payload + 变长尾部」外层容器，
// 但 payload 尺寸、变量/脚本/成员/物品偏移及调用帧位置完全不同，分开处理。
type rpgNativeSpec struct {
	dc2        bool
	size       int
	script     int
	vars       int
	contScript int
	contPC     int
	slots      int
}

const (
	dc1RPGPayloadSize = 0xf7638
	dc2RPGPayloadSize = 0x302070
	rpgVarCount       = 2000
	dc2FrameSize      = 0x108
)

var dc1InitGear0 = [5]int{21, 21, 65, 82, 92}
var dc1InitGear3 = [5]int{167, 167, 205, 168, 213}

func (s *Session) initRPGNative(root string) bool {
	scr, dan := s.arcs["scr"], s.arcs["dan"]
	if scr == nil || dan == nil {
		return false
	}
	switch {
	case scr.Has("cha16_d16_006a.scr") && scr.Has("cha16_d16_005.scr") && dan.Has("c16_2_00.dan") && dan.Has("c01r_00.dan"):
		s.rpgNative = &rpgNativeSpec{
			dc2: false, size: dc1RPGPayloadSize,
			script: 0xec, vars: 0xd94, contScript: 0x2ec, contPC: 0x308,
			slots: 100,
		}
		s.layout = advLayout{}
		s.wflSlots = false
		s.dir = root
		return true
	case scr.Has("04_05_02b.scr") && scr.Has("04_05_03.scr") && scr.Has("value.scr") && dan.Has("map_main_21_01.dan") && dan.Has("map_extra.dan"):
		s.rpgNative = &rpgNativeSpec{
			dc2: true, size: dc2RPGPayloadSize,
			script: 0x1d0, vars: 0xda4, contScript: 0x38, contPC: 0x13c,
			slots: 50,
		}
		s.layout = advLayout{}
		s.wflSlots = false
		s.dir = filepath.Join(root, "SAVE")
		return true
	}
	return false
}

func (s *Session) hasNativeSlots() bool {
	return s.layout.size > 0 || s.linkSave != 0 || s.rpgNative != nil
}

func normalizeRPGScript(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	if name != "" && !strings.HasSuffix(name, ".scr") {
		name += ".scr"
	}
	return name
}

func (r *rpgNativeSpec) decode(b []byte) (p, frames, log []byte, err error) {
	if r == nil {
		return nil, nil, nil, bad
	}
	minLen := 37 + r.size
	if r.dc2 {
		minLen += 4
	}
	if r.size <= 0 || len(b) < minLen || string(b[:33]) != advSignature {
		return nil, nil, nil, bad
	}
	if len(b)-(37+r.size) > historyLimit+4+256*dc2FrameSize {
		return nil, nil, nil, bad
	}
	p = make([]byte, r.size)
	key := b[33]
	for i := range p {
		p[i] = b[37+i] ^ key
	}
	tail := b[37+r.size:]
	if r.dc2 {
		m1 := int(num(tail[0:4]))
		if m1 < 0 || m1 > 256 {
			return nil, nil, nil, bad
		}
		fEnd := 4 + m1*dc2FrameSize
		if fEnd > len(tail) {
			return nil, nil, nil, bad
		}
		frames = bytes.Clone(tail[4:fEnd])
		tail = tail[fEnd:]
	}
	if len(tail)%28 != 0 || len(tail) > historyLimit {
		return nil, nil, nil, bad
	}
	n := uint32(num(p[0:4]))
	recs := uint32(len(tail) / 28)
	// 原版写入端记录 [容器计数]-1、读取端按字段值读取；接受精确条数或
	// 差一条的原生形态，拒绝与尾部明显不符的损坏计数。
	if n != recs && !(recs > 0 && n+1 == recs) {
		return nil, nil, nil, bad
	}
	log = bytes.Clone(tail)
	return p, frames, log, nil
}

func (r *rpgNativeSpec) encode(p, frames, log []byte) []byte {
	tail := make([]byte, 0, 4+len(frames)+len(log))
	if r.dc2 {
		n := uint32(len(frames) / dc2FrameSize)
		tail = append(tail, byte(n), byte(n>>8), byte(n>>16), byte(n>>24))
	}
	tail = append(tail, frames...)
	tail = append(tail, log...)
	out := make([]byte, 37+r.size+len(tail))
	copy(out, advSignature)
	randUint := rand.Uint32() & 0x7fff
	le.PutUint32(out[33:], randUint)
	key := out[33]
	for i, v := range p {
		out[37+i] = v ^ key
	}
	copy(out[37+r.size:], tail)
	return out
}

func (s *Session) readRPG(path string) (p, frames, log []byte, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, nil, err
	}
	defer f.Close()
	maxSize := 37 + s.rpgNative.size + 4 + 256*dc2FrameSize + historyLimit
	b, err := io.ReadAll(io.LimitReader(f, int64(maxSize)+1))
	if err != nil {
		return nil, nil, nil, err
	}
	if len(b) > maxSize {
		return nil, nil, nil, bad
	}
	p, frames, log, err = s.rpgNative.decode(b)
	if err != nil {
		return nil, nil, nil, err
	}
	name := normalizeRPGScript(plain(p[s.rpgNative.script : s.rpgNative.script+260]))
	if name == ".scr" || s.arcs["scr"] != nil && !s.arcs["scr"].Has(name) {
		return nil, nil, nil, bad
	}
	return p, frames, log, nil
}

// restoreRPGFrames 按 DC2 原生存档的栈顶→栈底文件顺序恢复调用栈：
// 从文件末尾（栈底）向前 enter 并依次压入 s.stack，保持 Go 的栈底在前顺序。
func (s *Session) restoreRPGFrames(b []byte) error {
	if len(b)%dc2FrameSize != 0 || len(b)/dc2FrameSize > 64 {
		return bad
	}
	for len(b) != 0 {
		frame := b[len(b)-dc2FrameSize:]
		b = b[:len(b)-dc2FrameSize]
		name := normalizeRPGScript(plain(frame[:260]))
		pc := num(frame[260:])
		if name == ".scr" || pc < 0 || len(s.stack) >= 64 {
			return bad
		}
		if err := s.enter(name, false); err != nil {
			return err
		}
		if 12+pc > len(s.code)-4 || s.advBoundary(12+pc) != nil {
			return bad
		}
		s.pc = 12 + pc
		s.stack = append(s.stack, s.scenario)
	}
	return nil
}

func (s *Session) saveRPGFrames() ([]byte, error) {
	if !s.rpgNative.dc2 {
		return nil, nil
	}
	if len(s.stack) > 64 {
		return nil, bad
	}
	b := make([]byte, len(s.stack)*dc2FrameSize)
	for i, frame := range s.stack {
		if frame.pc < 12 || frame.pc > len(frame.code)-4 {
			return nil, bad
		}
		dst := b[(len(s.stack)-1-i)*dc2FrameSize:]
		if err := putName(dst[:260], frame.file); err != nil {
			return nil, err
		}
		le.PutUint32(dst[260:], uint32(frame.pc-12))
	}
	return b, nil
}

func clampByteInt(v int) int {
	if v < 0 {
		return 0
	}
	if v > 99 {
		return 99
	}
	return v
}

func (s *Session) putDC1Member(dst []byte, idx int, m *dungeonMember) {
	if idx < 0 || idx >= 5 {
		return
	}
	// 原生成员 6 个装备槽（0 武器、1 盾/副手、2 头、3 身、4/5 饰品），未装备为 -1；
	// Go 内部 gear 用 0 表示空槽，写原生记录时转回 -1。
	for k := 0; k < 6; k++ {
		v := dc1InitGear[idx][k]
		if m != nil {
			v = m.gear[k]
			if v <= 0 {
				v = -1
			}
		}
		le.PutUint32(dst[0x80+4*k:], uint32(v))
	}
	if m == nil {
		return
	}
	if name, err := japanese.ShiftJIS.NewEncoder().Bytes([]byte(m.name)); err == nil && len(name) < 20 {
		copy(dst[0:20], name)
	}
	le.PutUint32(dst[0x14:], uint32(max(1, m.level)))
	le.PutUint32(dst[0x18:], uint32(max(0, m.xp)))
	le.PutUint32(dst[0x20:], uint32(max(1, m.maxHP)))
	le.PutUint32(dst[0x24:], uint32(max(0, m.maxMP)))
	le.PutUint32(dst[0x28:], uint32(max(0, min(m.hp, m.maxHP))))
	le.PutUint32(dst[0x2c:], uint32(max(0, min(m.mp, m.maxMP))))
	le.PutUint32(dst[0x30:], uint32(max(0, m.attack)))
	le.PutUint32(dst[0x34:], uint32(max(0, m.defense)))
}

func (s *Session) getDC1Member(src []byte, memberID int) dungeonMember {
	m := dungeonMember{
		memberID: memberID,
		name:     plain(src[0:20]),
		level:    int(num(src[0x14:])),
		xp:       int(num(src[0x18:])),
		maxHP:    int(num(src[0x20:])),
		maxMP:    int(num(src[0x24:])),
		hp:       int(num(src[0x28:])),
		mp:       int(num(src[0x2c:])),
		attack:   int(num(src[0x30:])),
		defense:  int(num(src[0x34:])),
	}
	if m.level < 1 || m.level > 99 || m.maxHP < 1 {
		// 非法成员记录不污染队伍数值；保留索引位置但回退到安全下限。
		m.level = max(1, min(99, m.level))
		m.maxHP = max(1, m.maxHP)
		m.maxMP = max(0, m.maxMP)
		m.hp = max(0, min(m.hp, m.maxHP))
		m.mp = max(0, min(m.mp, m.maxMP))
	}
	for k := 0; k < 6; k++ {
		v := int(int32(num(src[0x80+4*k:])))
		if v > 0 && v < 265 {
			m.gear[k] = v
		}
	}
	return m
}

func (s *Session) putDC2Member(dst []byte, m *dungeonMember) {
	if m == nil {
		return
	}
	if name, err := japanese.ShiftJIS.NewEncoder().Bytes([]byte(m.name)); err == nil && len(name) < 100 {
		// 名称位于记录 +0x04 的 100 字节内联缓冲，+0x00 保留原样。
		copy(dst[4:104], name)
	}
	flags := num(dst[0x68:])
	if m.hp > 0 {
		flags |= 1
	} else {
		flags &^= 1
	}
	le.PutUint32(dst[0x68:], uint32(flags))
	le.PutUint32(dst[0x6c:], uint32(max(1, m.level)))
	hp,mp:=accessoryVitals(m.gear[4])
	le.PutUint32(dst[0x70:], uint32(max(1, m.maxHP-hp)))
	le.PutUint32(dst[0x74:], uint32(max(0, m.maxMP-mp)))
	le.PutUint32(dst[0x80:], uint32(m.attack))
	le.PutUint32(dst[0x84:], uint32(m.defense))
	gear:=m.gear[4]
	if gear==0 { gear=-1 }
	le.PutUint32(dst[0xcc:],uint32(gear))
	le.PutUint32(dst[0x78:], uint32(max(0, min(m.hp, m.maxHP))))
	le.PutUint32(dst[0x7c:], uint32(max(0, min(m.mp, m.maxMP))))
	le.PutUint32(dst[0xa30:], uint32(max(0, m.xp)))
	le.PutUint32(dst[0xa34:], 3)
}

func (s *Session) getDC2Member(src []byte, memberID int) dungeonMember {
	m := dungeonMember{
		memberID: memberID,
		name:     plain(src[4:104]),
		level:    int(num(src[0x6c:])),
		maxHP:    int(num(src[0x70:])),
		maxMP:    int(num(src[0x74:])),
		hp:       int(num(src[0x78:])),
		mp:       int(num(src[0x7c:])),
		xp:       int(num(src[0xa30:])),
	}
	m.attack,m.defense=num(src[0x80:]),num(src[0x84:])
	// 旧移植版未写入这两个字段。按角色成长曲线重建，避免读档后只打出 1 点伤害。
	if t:=s.partyData; t!=nil && memberID>=0 && memberID<len(t.members) && memberID<len(t.curves) {
		level:=max(1,min(99,m.level))
		base,g:=t.members[memberID],t.curves[memberID]
		if m.attack<=0 { m.attack=base.attack+max(0,level-base.level)*g.stats[2] }
		if m.defense<=0 { m.defense=base.defense+max(0,level-base.level)*g.stats[3] }
	}
	if id:=num(src[0xcc:]); id>=127 && id<=204 { m.changeAccessory(id) }
	m.level = max(1, min(99, m.level))
	m.maxHP = max(1, m.maxHP)
	m.maxMP = max(0, m.maxMP)
	m.hp = max(0, min(m.hp, m.maxHP))
	m.mp = max(0, min(m.mp, m.maxMP))
	return m
}

// freshRPGPayload 为从未读入过原生存档的新建存档填充已核实的成员/物品/金钱
// 初始区。其余未建模的大块字节保持 0，绝不填自定义标记或额外段。
func (s *Session) freshRPGPayload() []byte {
	r := s.rpgNative
	p := make([]byte, r.size)
	now := time.Now()
	le.PutUint16(p[4:], uint16(now.Year()))
	le.PutUint32(p[0xc:], uint32(3))
	if !r.dc2 {
		// DC1 非 3 模式走 sub_451e50(ui, name, 2) 的脚本恢复分支。
		le.PutUint32(p[0xc:], 2)
		for i := 0; i < 5; i++ {
			var m *dungeonMember
			if s.partyData != nil && i < len(s.partyData.members) {
				m = &s.partyData.members[i]
			}
			base := 0x2e64 + i*0x39c
			s.putDC1Member(p[base:base+0x39c], i, m)
		}
		le.PutUint32(p[0x4cdc:], 0)
	} else {
		// DC2 原生初始化：9 个成员 ID 初始为 -1，成员记录装备槽 -1，金钱 1000。
		for i := 0; i < 9; i++ {
			le.PutUint32(p[0x3650+4*i:], ^uint32(0))
			base := 0x3674 + i*0xa54
			le.PutUint32(p[base+0xa4c:], ^uint32(0))
			le.PutUint32(p[base+0xa50:], ^uint32(0))
			if s.partyData != nil && i < len(s.partyData.members) {
				s.putDC2Member(p[base:base+0xa54], &s.partyData.members[i])
			}
		}
		le.PutUint32(p[0xa468:], 1000)
	}
	return p
}

func (s *Session) snapshotRPGPayload() ([]byte, []byte, error) {
	r := s.rpgNative
	if r == nil {
		return nil, nil, noSave
	}
	p := s.freshRPGPayload()
	if len(s.rpgOriginal) == r.size {
		copy(p, s.rpgOriginal)
	}
	// 挂起在探索/城镇界面时主快照仍保存当前挂起脚本与位置（恢复时重新显示地图/选择），
	// 待恢复续点单独写入 contScript/contPC，读档后离开探索仍能接续原脚本。
	snapshotPC := s.resume
	scriptName := strings.ToLower(s.file)
	if snapshotPC < 12 || snapshotPC > len(s.code)-4 || s.advBoundary(snapshotPC) != nil || s.code[snapshotPC] != 0x13 {
		snapshotPC = s.pc
		if snapshotPC < 12 || snapshotPC > len(s.code)-4 || s.advBoundary(snapshotPC) != nil {
			return nil, nil, noSave
		}
	}
	// 从城镇菜单手动进迷宫不会产生新续点。城镇存档的主 PC
	// 指向打开城镇的指令，探索存档保留指令之后的 PC。两者的
	// contPC 都是退出后继续的位置，不借用变量或原生保留字段。
	if s.rpgContPending && s.rpgContFile == scriptName && s.expedition != nil &&
		s.expedition.page == "town" && s.townContinuation() {
		snapshotPC = 12 + s.rpgContPC - 4
	}
	// 城镇选项本身不执行对白。重放 0x40 才能用已读位重建剩余选项。
	if !r.dc2 && s.expedition!=nil && s.expedition.page=="interlude" && s.pc>=16 && s.pc<=len(s.code) && s.code[s.pc-4]==0x40 {
		snapshotPC=s.pc-4
	}
	if r.contScript > 0 && (!s.rpgContPending || s.rpgContFile == "") {
		// 没有待恢复续点时清掉旧 payload 继承的 contScript，避免读档后误恢复陈旧续点。
		p[r.contScript] = 0
	}
	now := time.Now()
	le.PutUint16(p[4:], uint16(now.Year()))
	p[6], p[7], p[8], p[9] = byte(now.Month()), byte(now.Day()), byte(now.Hour()), byte(now.Minute())
	// 原生 mode=2/3 走 sub_451e50 从 script+PC 恢复；模式 0 仅按 script 从头部启动。
	mode := uint32(2)
	if r.dc2 {
		mode = 2
	}
	le.PutUint32(p[0xc:], mode)
	le.PutUint32(p[0x10:], uint32(snapshotPC-12))
	le.PutUint32(p[0x14:], 0)
	le.PutUint32(p[0x18:], uint32(snapshotPC-12))
	if err := putName(p[r.script:r.script+260], scriptName); err != nil {
		return nil, nil, err
	}
	if s.vars != nil {
		for j := 0; j < rpgVarCount; j++ {
			le.PutUint32(p[r.vars+4*j:], uint32(s.vars[j]))
		}
	}
	e := s.expedition
	if !r.dc2 {
		if e != nil {
			// 0x5e9724 紧跟普通变量区。只更新已核实的城镇事件，
			// 其余位置留给原程序的其他任务。
			for j:=78;j<=80;j++ {
				value:=uint32(0)
				if e.interludes[j] { value=1 }
				le.PutUint32(p[r.vars+4*(rpgVarCount+j):],value)
			}
			for _,events:=range firstTownEvents {
				for _,v:=range events {
					value:=uint32(0)
					if e.interludes[v.flag] { value=1 }
					le.PutUint32(p[r.vars+4*(rpgVarCount+v.flag):],value)
				}
			}
			for i := 0; i < 5 && i < len(e.party); i++ {
				m := e.party[i]
				base := 0x2e64 + i*0x39c
				s.putDC1Member(p[base:base+0x39c], i, &m)
			}
			for i := 0; i < 265; i++ {
				off := 0x4070 + i*12
				cnt := clampByteInt(e.inventory[i])
				if cnt > 0 {
					le.PutUint32(p[off:], 1)
				} else {
					le.PutUint32(p[off:], 0)
				}
				le.PutUint32(p[off+4:], uint32(cnt))
			}
			le.PutUint32(p[0x4cdc:], uint32(max(0, e.purse)))
		}
	} else {
		if e != nil {
			e.questData(p,true)
			// 9 条成员记录按 memberID 落位，活动 5 人组不会覆盖其余成员槽。
			byID := make(map[int]dungeonMember)
			for _, m := range e.allMembers {
				if m.memberID >= 0 && m.memberID < 9 {
					byID[m.memberID] = m
				}
			}
			// 读档按变量 39..43 选活动成员，不能把当前队伍和脚本上次
			// 写入的另一组编号混在一起，否则后期装备会随读档移到候补区。
			for i:=0;i<5;i++ {
				id:=int32(-1)
				if i<len(e.party) { id=int32(e.party[i].memberID) }
				le.PutUint32(p[r.vars+4*(39+i):],uint32(id))
			}
			for _, m := range e.party {
				byID[m.memberID] = m
			}
			for i := 0; i < 9; i++ {
				if m, ok := byID[i]; ok {
					base := 0x3674 + i*0xa54
					s.putDC2Member(p[base:base+0xa54], &m)
				}
			}
			for i := 0; i < 272; i++ {
				off := 0x9368 + i*16
				cnt := clampByteInt(e.inventory[i])
				if cnt > 0 {
					le.PutUint32(p[off:], 1)
				} else {
					le.PutUint32(p[off:], 0)
				}
				le.PutUint32(p[off+4:], uint32(cnt))
			}
			le.PutUint32(p[0xa468:], uint32(max(0, e.purse)))
			le.PutUint32(p[r.vars+95*4:], uint32(max(0, e.purse)))
		}
	}
	if s.rpgContPending && s.rpgContFile != "" {
		s.persistRPGContinuationToPayload(p)
	}
	frames, err := s.saveRPGFrames()
	if err != nil {
		return nil, nil, err
	}
	// 写入原生历史计数字段为实际尾部记录数，使原生读端精确读完整个尾部。
	log := s.history
	if len(log)%28 != 0 {
		return nil, nil, bad
	}
	le.PutUint32(p[0:], uint32(len(log)/28))
	return p, frames, nil
}

func (s *Session) writeRPGFile(path string) error {
	if s.rpgNative == nil {
		return noSave
	}
	// 拒绝用新数据覆盖同位置已存在但格式损坏/异版的 .DAT。
	if existing, err := os.ReadFile(path); err == nil {
		if _, _, _, derr := s.rpgNative.decode(existing); derr != nil {
			return bad
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	p, frames, err := s.snapshotRPGPayload()
	if err != nil {
		return err
	}
	log := s.history
	if len(log)%28 != 0 {
		return bad
	}
	encoded := s.rpgNative.encode(p, frames, log)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	walk,err := s.walkData(p,frames,log)
	if err!=nil { return err }
	// 与 DAT 一起提交或回滚，覆盖为剧情存档时清除旧的探索状态。
	paths := []string{companion(path,".KZMAP")}
	parts := [][]byte{walk}
	if s.rpgNative.dc2 {
		if bmp:=s.thumbnail(); len(bmp)>=54 && string(bmp[:2])=="BM" {
			paths=append(paths,companion(path,".SUM"))
			parts=append(parts,bmp)
		}
	}
	return writeSlotGroup(append(paths,path),append(parts,encoded))
}

func (s *Session) restoreRPGFromPayload(p, frames, log []byte) (core.Step, error) {
	return s.restoreRPGState(p,frames,log,nil)
}

func (s *Session) restoreRPGState(p,frames,log []byte, walk *walkCheckpoint) (core.Step,error) {
	r := s.rpgNative
	t := s.newRestore()
	t.rpgOriginal = bytes.Clone(p)
	t.history = bytes.Clone(log)
	t.movie = ""
	t.step = core.StepContinue
	if r.dc2 {
		if err := t.restoreRPGFrames(frames); err != nil {
			return s.step, err
		}
	}
	name := normalizeRPGScript(plain(p[r.script : r.script+260]))
	if name == ".scr" {
		return s.step, bad
	}
	if err := t.enter(name, false); err != nil {
		return s.step, err
	}
	pcBody := int(int32(num(p[0x10:])))
	if num(p[0x14:]) != 0 {
		pcBody = int(int32(num(p[0x18:])))
	}
	t.pc = pcBody + 12
	if pcBody < 0 || t.pc > len(t.code)-4 || t.advBoundary(t.pc) != nil {
		return s.step, bad
	}
	for j := 0; j < rpgVarCount; j++ {
		t.vars[j] = int32(num(p[r.vars+4*j:]))
	}
	e := t.initExpedition(r.dc2)
	if !r.dc2 {
		for j:=range e.interludes { e.interludes[j]=num(p[r.vars+4*(rpgVarCount+j):])!=0 }
		e.party = e.party[:0]
		for i := 0; i < 5; i++ {
			base := 0x2e64 + i*0x39c
			m := t.getDC1Member(p[base:base+0x39c], i)
			if m.name == "" && t.partyData != nil && i < len(t.partyData.members) {
				m.name = t.partyData.members[i].name
			}
			e.party = append(e.party, m)
		}
		for i := 0; i < 265; i++ {
			off := 0x4070 + i*12
			if num(p[off:]) != 0 {
				e.inventory[i] = clampByteInt(int(num(p[off+4:])))
			} else {
				e.inventory[i] = 0
			}
		}
		e.purse = int(int32(num(p[0x4cdc:])))
	} else {
		e.questData(p,false)
		all := make([]dungeonMember, 9)
		for i := 0; i < 9; i++ {
			base := 0x3674 + i*0xa54
			all[i] = t.getDC2Member(p[base:base+0xa54], i)
			if all[i].name == "" && t.partyData != nil && i < len(t.partyData.members) {
				all[i].name = t.partyData.members[i].name
			}
		}
		e.allMembers = all
		e.party = e.party[:0]
		seen := map[int]bool{}
		for k := 0; k < 5; k++ {
			id := int(t.vars[39+k])
			if id >= 0 && id < 9 && !seen[id] {
				e.party = append(e.party, all[id])
				seen[id] = true
			}
		}
		if len(e.party) == 0 {
			for i := 0; i < 5; i++ {
				e.party = append(e.party, all[i])
			}
		}
		for i := 0; i < 272; i++ {
			off := 0x9368 + i*16
			if num(p[off:]) != 0 {
				e.inventory[i] = clampByteInt(int(num(p[off+4:])))
			} else {
				e.inventory[i] = 0
			}
		}
		e.purse = int(int32(num(p[0xa468:])))
		t.vars[95] = int32(e.purse)
	}
	e.potions=e.inventory[e.potionID()]
	t.loadRPGContinuationFromPayload(p)
	if walk != nil && r.dc2 { e.storyFlags = walk.StoryFlags }
	if t.resumeWalk(walk) {
		t.history=dropReplayedHistory(t.history,log,28)
		t.syncReview()
		*s=t
		return s.step,nil
	}
	if t.rpgContPending {
		// 存档时脚本挂起在地图/探索界面（有挂起续点）：优先直接恢复探索地图界面并保留续点，
		// 不重新执行挂起点后的对白。
		if t.townContinuation() && (t.pc == 12+t.rpgContPC-4 || r.dc2 && t.vars[37] == 0) {
			t.sceneMode=0x14
			if r.dc2 { t.sceneMode=0x1c }
			if err:=t.showTown();err!=nil { return s.step,err }
			t.history=dropReplayedHistory(t.history,log,28)
			t.syncReview()
			*s=t
			return s.step,nil
		}
		dno := 0
		if t.rpgNative.dc2 {
			dno = int(t.vars[37])
			if dno < 1 || dno >= len(dc2MapDefs) || dc2MapDefs[dno].file == "" {
				dno = 0
			}
		} else {
			dno = t.firstDungeonNumber()
			if dno < 1 || dno > 34 {
				dno = 0
				// DC1 的迷宫号来自脚本命名 chaXX_ 或远征状态，而非 vars[4]。
				var chapter int
				if _, err := fmt.Sscanf(t.file, "cha%d_", &chapter); err == nil && chapter >= 1 && chapter <= 34 {
					dno = chapter
				} else if e != nil && e.chapter >= 1 && e.chapter <= 34 {
					dno = e.chapter
				}
			}
		}
		if dno >= 1 {
			if err := t.openDungeon(dno); err == nil && t.world != nil && t.world.dungeon {
				t.history = dropReplayedHistory(t.history, log, 28)
				t.syncReview()
				*s = t
				return s.step, nil
			}
			t.dungeon = nil
		}
	}
	t.restoreDungeonStage(walk)
	// 读取恢复前不污染原实例：t 完成对白重放并到达合法等待点后才整体替换。
	// 若恢复点紧接脚本结束/切图指令导致离开当前脚本，则继续运行至下一个合法等待点或地图界面。
	t.step = core.StepContinue
	st := core.StepContinue
	var err error
	for pass := 0; pass < 32; pass++ {
		st, err = t.Run(2048)
		if err != nil {
			return s.step, err
		}
		if st == core.StepAwaitInput || st == core.StepAwaitChoice {
			break
		}
		if st != core.StepContinue || t.dungeon != nil && t.world != nil && t.world.dungeon {
			break
		}
		t.step = core.StepContinue
	}
	if t.dungeon != nil && t.world != nil && t.world.dungeon {
		st = core.StepAwaitChoice
	}
	if st != core.StepAwaitInput && st != core.StepAwaitChoice {
		return s.step, bad
	}
	t.history = dropReplayedHistory(t.history, log, 28)
	t.syncReview()
	*s = t
	return s.step, nil
}

func (s *Session) loadRPG(path string) (core.Step, error) {
	if s.rpgNative == nil || s.parent != nil {
		return s.step, noSave
	}
	p, frames, log, err := s.readRPG(path)
	if err != nil {
		return s.step, err
	}
	bgm, voice := s.bgm, s.voice
	st, err := s.restoreRPGState(p,frames,log,readWalk(path,p,frames,log))
	if err != nil {
		return s.step, err
	}
	s.voice = voice
	if voice {
		s.queue(4, "")
	}
	if bgm != "" {
		s.bgm = bgm
		s.queue(3, "")
	}
	return st, nil
}

func (s *Session) rpgSlots() []core.Slot {
	r := s.rpgNative
	if r == nil {
		return nil
	}
	var out []core.Slot
	for slot := 1; slot <= r.slots; slot++ {
		path := s.nativePath(fmt.Sprintf("SAVE%04d.DAT", slot))
		p, _, _, err := s.readRPG(path)
		if err != nil {
			continue
		}
		st, err := os.Stat(path)
		if err != nil {
			continue
		}
		year, mon, day := le.Uint16(p[4:]), int(p[6]), int(p[7])
		savedAt := st.ModTime().Format("2006-01-02 15:04")
		if year >= 2000 && year <= 2100 && mon >= 1 && mon <= 12 && day >= 1 && day <= 31 {
			savedAt = time.Date(int(year), time.Month(mon), day, int(p[8]), int(p[9]), 0, 0, time.Local).Format("2006-01-02 15:04")
		}
		title := strings.TrimSuffix(normalizeRPGScript(plain(p[r.script:r.script+260])), ".scr")
		if r.dc2 {
			secs := int(num(p[0xa47c:]))
			if secs > 0 {
				savedAt = fmt.Sprintf("%03d:%02d:%02d", secs/3600, (secs/60)%60, secs%60)
			}
		}
		out = append(out, core.Slot{Index: uint32(slot - 1), Exists: true, Title: title, SavedAt: savedAt})
	}
	return out
}

func (s *Session) quickRPG(save bool) error {
	if s.parent != nil {
		return noSave
	}
	path := s.nativePath("QSAVE.DAT")
	if save {
		if err := s.writeRPGFile(path); err != nil {
			return err
		}
		s.queue(1, "qsave.wav")
		return nil
	}
	if !core.FileExists(path) {
		return nil
	}
	_, err := s.loadRPG(path)
	if err == nil {
		s.queue(1, "qload.wav")
	}
	return err
}

// 选择确认时的“返回上一选择肢”快照（原生 SELSAVE.DAT）。与普通槽、
// QSAVE 及消息历史 back 互不混用；写入失败不打断原本的选择执行。
func (s *Session) writeRPGSelectionSnapshot() {
	if s.rpgNative == nil || s.parent != nil {
		return
	}
	_ = s.writeRPGFile(s.nativePath("SELSAVE.DAT"))
}

func (s *Session) loadRPGSelectionSnapshot() error {
	if s.rpgNative == nil || s.parent != nil {
		return noSave
	}
	path := s.nativePath("SELSAVE.DAT")
	if !core.FileExists(path) {
		return noSave
	}
	_, err := s.loadRPG(path)
	return err
}

func (s *Session) townContinuation() bool {
	if !s.rpgContPending || s.file != s.rpgContFile || s.rpgContPC < 4 || s.rpgContPC > len(s.code)-12 {
		return false
	}
	start := 12+s.rpgContPC-4
	return s.code[start] == 0x54 && s.code[start+1] == 4 && s.code[start+2] == 1 && s.advBoundary(start) == nil
}
