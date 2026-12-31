// 消息跳过：msgskip.c 的移植。
//
// 原版用一张位图记录“哪些消息已经读过”：.ain 带消息表时按消息号索引，
// 否则用 Bloom 过滤器按剧本位置散列。位图保存在游戏目录的 .msgskip 文件里，
// 因此跨存档、跨周目都能记住。
package engine

import "os"

// Bloom 过滤器参数：让 Kichikuou Rance（122,915 条不同消息）的误判率 < 0.5%。
const (
	msgSkipBloomFilterSize = 1355477
	msgSkipBloomHashes     = 8
)

// 跳过选项位（msgskip.h）。
const (
	msgskipSkipUnseen   = 1
	msgskipStopOnUnseen = 2
	msgskipStopOnMenu   = 4
	msgskipStopOnClick  = 8
)

// MsgSkip 对应 msgskip.c 的 static struct。
type MsgSkip struct {
	Path string
	// Data 是文件内容：前 4 字节小端 size，之后是 seen 位图。
	Data          []byte
	Flags         uint
	ForAinMessage bool
	Dirty         bool
	Enabled       bool
	Activated     bool
	Paused        bool
}

// msgSkipInit 对应 msgskip_init。
func (e *Engine) msgSkipInit(file string) {
	m := &e.MsgSkip
	if file == "" {
		return
	}
	if m.Data != nil {
		return // MsgSkip.Start 重复初始化时保持第一份
	}
	if m.Flags == 0 {
		m.Flags = msgskipStopOnUnseen | msgskipStopOnMenu | msgskipStopOnClick
	}
	m.Enabled = true

	var size int
	if len(e.AIN.Msgs) > 0 {
		m.ForAinMessage = true
		size = len(e.AIN.Msgs)
	} else {
		m.ForAinMessage = false
		size = msgSkipBloomFilterSize
	}
	length := ((size + 7) >> 3) + 4
	m.Path = file
	data, err := os.ReadFile(file)
	if err != nil || len(data) < length {
		data = make([]byte, length)
	}
	m.Data = data[:length]
	stored := int(le32(m.Data, 0))
	if stored != size {
		m.Data[0], m.Data[1], m.Data[2], m.Data[3] = byte(size), byte(size>>8), byte(size>>16), byte(size>>24)
		for i := 4; i < len(m.Data); i++ {
			m.Data[i] = 0
		}
	}
}

// msgSkipSync 把位图写回磁盘（对应上游 mmap + msync + syncfs）。
func (e *Engine) msgSkipSync() {
	m := &e.MsgSkip
	if m.Data == nil || !m.Dirty || m.Path == "" {
		return
	}
	if err := os.WriteFile(m.Path, m.Data, 0o644); err == nil {
		m.Dirty = false
	}
}

// msgSkipIsSkipping 对应 msgskip_isSkipping。
func (e *Engine) msgSkipIsSkipping() bool {
	return e.MsgSkip.Enabled && e.MsgSkip.Activated
}

// msgSkipIsActivated 对应 msgskip_isActivated。
func (e *Engine) msgSkipIsActivated() bool { return e.MsgSkip.Activated }

// msgSkipEnableMenu 对应 msgskip_enableMenu。
func (e *Engine) msgSkipEnableMenu(enable bool) {
	if enable == e.MsgSkip.Enabled {
		return
	}
	e.MsgSkip.Enabled = enable
	e.menuSetSkipState(e.MsgSkip.Enabled, e.MsgSkip.Activated)
}

// msgSkipActivate 对应 msgskip_activate。
func (e *Engine) msgSkipActivate(activate bool) {
	if e.MsgSkip.Activated == activate {
		return
	}
	e.MsgSkip.Activated = activate
	e.menuSetSkipState(e.MsgSkip.Enabled, e.MsgSkip.Activated)
}

// msgSkipHash 是 Knuth 乘法哈希。
func msgSkipHash(x uint32, s int) uint32 {
	return uint32(uint64(x) * 2654435761 >> s)
}

// msgSkipAction 对应 msgskip_action。
func (e *Engine) msgSkipAction(unseen bool) {
	m := &e.MsgSkip
	if unseen && m.Flags&msgskipSkipUnseen == 0 {
		if m.Flags&msgskipStopOnUnseen != 0 {
			e.msgSkipActivate(false)
		}
		e.msgSkipEnableMenu(false)
	} else {
		e.msgSkipEnableMenu(true)
	}
}

// msgSkipOnMessage 对应 msgskip_onMessage。
func (e *Engine) msgSkipOnMessage() {
	m := &e.MsgSkip
	if m.Data == nil || m.ForAinMessage {
		return
	}
	h1 := msgSkipHash(uint32(e.slGetPage()), 7)
	h2 := msgSkipHash(uint32(e.slGetIndex()), 15)
	var unseen uint8
	for i := 0; i < msgSkipBloomHashes; i++ {
		h := (h1 + uint32(i)*h2) % msgSkipBloomFilterSize
		bit := uint8(1 << (h & 7))
		idx := 4 + int(h>>3)
		unseen |= (m.Data[idx] & bit) ^ bit
		m.Data[idx] |= bit
	}
	if unseen != 0 {
		m.Dirty = true
	}
	e.msgSkipAction(unseen != 0)
}

// msgSkipOnAinMessage 对应 msgskip_onAinMessage。
func (e *Engine) msgSkipOnAinMessage(msgid int) {
	m := &e.MsgSkip
	if m.Paused || m.Data == nil || !m.ForAinMessage || msgid < 0 || uint32(msgid) >= le32(m.Data, 0) {
		return
	}
	bit := uint8(1 << (msgid & 7))
	idx := 4 + msgid>>3
	unseen := m.Data[idx]&bit == 0
	m.Data[idx] |= bit
	if unseen {
		m.Dirty = true
	}
	e.msgSkipAction(unseen)
}

// msgSkipPause 对应 msgskip_pause。
func (e *Engine) msgSkipPause(pause bool) { e.MsgSkip.Paused = pause }

// msgSkipGetFlags 对应 msgskip_getFlags。
func (e *Engine) msgSkipGetFlags() uint { return e.MsgSkip.Flags }

// msgSkipSetFlags 对应 msgskip_setFlags。
func (e *Engine) msgSkipSetFlags(flags, mask uint) {
	e.MsgSkip.Flags = e.MsgSkip.Flags&^mask | flags&mask
}
