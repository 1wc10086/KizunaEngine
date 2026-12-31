package vm

// CVNS（2004-2009 前身引擎）命令号翻译层：源命令号 -> 运行时命令号。
// 未映射命令保持原号，由上层（dispatch 门）拦截。
// CMVS 命令在 992(0x3e0) 截止、VM 系统 opcode 到 0x27ff，故 0x400 起不会与 CMVS 冲突。

const CVNS_ONLY uint16 = 0x400
const CvnsOnly = CVNS_ONLY

// 最高运行时命令（VM 系统 opcode 0x2000..=0x27ff 剥掉 0x2000 后）。
const LAST_COMMAND uint16 = 0x7ff
const LastCommand = LAST_COMMAND

// CVNS-only 运行时命令（CVNS_ONLY + 源号），供共享子系统引用。
const (
	CmdFrameInterval      uint16 = 0x402
	CmdSaveDirectory      uint16 = 0x426
	CmdCaptureScreen      uint16 = 0x45a
	CmdPersistentBitStart uint16 = 0x50b
	CmdPersistentIntStart uint16 = 0x50c
	CmdPersistentStrStart uint16 = 0x50d
	CmdTextMessageLog     uint16 = 0x512
	CmdTextMessageWait    uint16 = 0x520
	CmdHistoryAppend2     uint16 = 0x52c
	CmdHistoryQuery2      uint16 = 0x52d
	CmdHistoryQuery       uint16 = 0x536
	CmdHistoryAppend      uint16 = 0x537
	CmdMaskCapture        uint16 = 0x589
	CmdMenuScan           uint16 = 0x5a1
	CmdSlotInfo           uint16 = 0x5ac
	CmdMoviePlay          uint16 = 0x4c0
	CmdSystemSaveRead     uint16 = 0x5c0
	CmdSystemSaveWrite    uint16 = 0x5c1
	CmdGetConfig          uint16 = 0x5ec
	CmdSetConfig          uint16 = 0x5ed
)

// cmd 风格别名（与 Rust cvns::cmd::* 同名）。
const (
	FRAME_INTERVAL       = CmdFrameInterval
	SAVE_DIRECTORY       = CmdSaveDirectory
	CAPTURE_SCREEN       = CmdCaptureScreen
	PERSISTENT_BIT_START = CmdPersistentBitStart
	PERSISTENT_INT_START = CmdPersistentIntStart
	PERSISTENT_STR_START = CmdPersistentStrStart
	TEXT_MESSAGE_LOG     = CmdTextMessageLog
	TEXT_MESSAGE_WAIT    = CmdTextMessageWait
	HISTORY_APPEND_2     = CmdHistoryAppend2
	HISTORY_QUERY_2      = CmdHistoryQuery2
	HISTORY_QUERY        = CmdHistoryQuery
	HISTORY_APPEND       = CmdHistoryAppend
	MASK_CAPTURE         = CmdMaskCapture
	MENU_SCAN            = CmdMenuScan
	SLOT_INFO            = CmdSlotInfo
	MOVIE_PLAY           = CmdMoviePlay
	SYSTEM_SAVE_READ     = CmdSystemSaveRead
	SYSTEM_SAVE_WRITE    = CmdSystemSaveWrite
	GET_CONFIG           = CmdGetConfig
	SET_CONFIG           = CmdSetConfig
)

// CommandMap：源命令 -> 运行时命令稀疏表。
type CommandMap struct {
	targets []uint16
	mapped  []bool
}

// NewCommandMap 按 Rust CommandMap::new(pairs) 语义：后写的同一源覆盖先写。
func NewCommandMap(pairs [][2]uint16) *CommandMap {
	m := &CommandMap{}
	for _, p := range pairs {
		m.Set(p[0], p[1])
	}
	return m
}

func (m *CommandMap) Set(source uint16, target uint16) {
	at := int(source)
	for len(m.targets) <= at {
		m.targets = append(m.targets, 0)
		m.mapped = append(m.mapped, false)
	}
	m.targets[at] = target
	m.mapped[at] = true
}

func (m *CommandMap) Get(source uint16) (uint16, bool) {
	if m == nil || int(source) >= len(m.mapped) || !m.mapped[source] {
		return 0, false
	}
	return m.targets[source], true
}

func (m *CommandMap) Runtime(source uint16) uint16 {
	if v, ok := m.Get(source); ok {
		return v
	}
	return source
}

func (m *CommandMap) Len() int {
	if m == nil {
		return 0
	}
	n := 0
	for _, b := range m.mapped {
		if b {
			n++
		}
	}
	return n
}

func (m *CommandMap) IsEmpty() bool { return m.Len() == 0 }
