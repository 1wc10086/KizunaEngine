// 对应 Rust profile/gate.rs：在任何宿主执行系统命令之前，先按选中的 profile 检查。
// 与 Rust 的差异仅一处：Rust 从 vm.current_name() 取脚本名，Go 的 vm.Machine 不持有
// 脚本名，所以 Resolve/Check 多一个 scriptName 参数（Session 的 machineName 槽）。
package session

import (
	"fmt"
	"sort"
	"strings"

	"kizuna/enginego/brand/cmvs/vm"
)

// GateErrorKind 是命令门错误类别。
type GateErrorKind int

const (
	// GateAbsent：构建的 switch 没有这个 case。
	GateAbsent GateErrorKind = iota
	// GateNoOp：构建在这里只返回 0x4000；该行为未实现。
	GateNoOp
	// GateUnreviewed：命令存在，但该构建的语义尚未确认。
	GateUnreviewed
	// GateUnmapped：CVNS 命令没有已审查的翻译；绝不在 CMVS 编号下运行。
	GateUnmapped
	// GatePresumed：旧式形状证据不完整且当前策略拦截。
	GatePresumed
	// GateGameIdMismatch：0x201d 声明的游戏与命中的记录不同。
	GateGameIdMismatch
)

// GateError 对应 Rust GateError。
type GateError struct {
	Profile string
	Base    *string
	Script  string
	PC      int
	// Command 是脚本编码的命令号（CVNS 是翻译前）。
	Command uint16
	Kind    GateErrorKind
	// GameIdMismatch 专用。
	Expected uint32
	Found    uint32
}

// Error 对应 Rust 的 fmt::Display 实现，文本逐字一致。
func (e *GateError) Error() string {
	site := fmt.Sprintf("system command 0x%04x at %s / 0x%x", 0x2000+uint32(e.Command), e.Script, e.PC)
	switch e.Kind {
	case GateAbsent:
		return fmt.Sprintf("%s does not exist in engine profile %s", site, e.Profile)
	case GateNoOp:
		return fmt.Sprintf("%s is a no-op stub in engine profile %s (returns 0x4000 without effects); not implemented", site, e.Profile)
	case GateUnreviewed:
		base := "-"
		if e.Base != nil {
			base = *e.Base
		}
		return fmt.Sprintf("%s is unreviewed for engine profile %s (base %s); unreviewed command blocked by policy", site, e.Profile, base)
	case GateUnmapped:
		return fmt.Sprintf("%s is a CVNS command with no reviewed mapping in engine profile %s; not implemented", site, e.Profile)
	case GatePresumed:
		return fmt.Sprintf("%s has only legacy presumed evidence for engine profile %s; presumed command blocked by policy", site, e.Profile)
	case GateGameIdMismatch:
		return fmt.Sprintf("%s declares game ID 0x%08x, but profile %s recorded 0x%08x", site, e.Found, e.Profile, e.Expected)
	}
	return site
}

const (
	maxFastTable = 4096

	recordedContracted uint8 = 1 << 0
	recordedPresumed   uint8 = 1 << 1
	recordedAllowed    uint8 = 1 << 2
)

// fastGateEntry 是快速表的单元。
type fastGateEntry struct {
	status    CommandStatus
	semantics Semantics
	// recordedMask 是 RECORDED_* 位掩码，表示 command 是否已插入
	// contracted/presumed/allowed，避免重复插入集合。
	recordedMask uint8
}

// GateCounts 是按语义来源统计的成功检查次数。等待重试会重复计数：
// 这些是分派尝试，不是完成的命令或地址/分支覆盖。
type GateCounts struct {
	Base               uint64
	Inherited          uint64
	Reviewed           uint64
	ContractEquivalent uint64
	Presumed           uint64
	Unreviewed         uint64
}

// CommandGate 对应 Rust CommandGate。
type CommandGate struct {
	profile  *EngineProfile
	record   *GameRecord
	basis    SelectionBasis
	evidence []string

	blockUnreviewed bool
	blockPresumed   bool
	isCvns          bool

	fastTable  []fastGateEntry
	allowed    map[uint16]struct{}
	presumed   map[uint16]struct{}
	contracted map[uint16]struct{}
	counts     GateCounts
}

// NewCommandGate 对应 CommandGate::new。
func NewCommandGate(selection ProfileSelection) *CommandGate {
	profile := selection.Profile
	isCvns := profile.Family == FamilyCvns
	maxVariant := 0
	for _, v := range profile.Variants() {
		if n := int(v.Command) + 1; n > maxVariant {
			maxVariant = n
		}
	}
	length := len(profile.Statuses())
	if maxVariant > length {
		length = maxVariant
	}
	if length > maxFastTable {
		length = maxFastTable
	}
	fastTable := make([]fastGateEntry, length)
	for cmd := 0; cmd < length; cmd++ {
		fastTable[cmd] = fastGateEntry{
			status:    profile.Status(uint16(cmd)),
			semantics: RootSemantics(),
		}
	}
	for _, v := range profile.Variants() {
		if int(v.Command) < len(fastTable) {
			fastTable[v.Command].semantics = VariantSemantics(v.Variant)
		}
	}
	return &CommandGate{
		profile:    profile,
		record:     selection.Record,
		basis:      selection.Basis,
		evidence:   selection.Evidence,
		isCvns:     isCvns,
		fastTable:  fastTable,
		allowed:    make(map[uint16]struct{}),
		presumed:   make(map[uint16]struct{}),
		contracted: make(map[uint16]struct{}),
	}
}

// SetBlockUnreviewed 对应 CommandGate::set_block_unreviewed。
func (g *CommandGate) SetBlockUnreviewed(block bool) { g.blockUnreviewed = block }

// SetBlockPresumed 对应 CommandGate::set_block_presumed。
func (g *CommandGate) SetBlockPresumed(block bool) { g.blockPresumed = block }

// Profile 对应 CommandGate::profile。
func (g *CommandGate) Profile() *EngineProfile { return g.profile }

// Record 对应 CommandGate::record。
func (g *CommandGate) Record() *GameRecord { return g.record }

// Basis 对应 CommandGate::basis。
func (g *CommandGate) Basis() SelectionBasis { return g.basis }

// Evidence 对应 CommandGate::evidence。
func (g *CommandGate) Evidence() []string { return g.evidence }

// Selection 对应 CommandGate::selection：重建选择并复制证据。
func (g *CommandGate) Selection() ProfileSelection {
	return ProfileSelection{
		Profile:  g.profile,
		Record:   g.record,
		Basis:    g.basis,
		Evidence: append([]string(nil), g.evidence...),
	}
}

// Allowed 对应 CommandGate::allowed：至今放行的未审阅命令。
func (g *CommandGate) Allowed() map[uint16]struct{} { return g.allowed }

// Presumed 对应 CommandGate::presumed：至今运行过的 presumed 命令，出问题先查它们。
func (g *CommandGate) Presumed() map[uint16]struct{} { return g.presumed }

// Contracted 对应 CommandGate::contracted。
func (g *CommandGate) Contracted() map[uint16]struct{} { return g.contracted }

// Counts 对应 CommandGate::counts。
func (g *CommandGate) Counts() GateCounts { return g.counts }

// SummaryLine 对应 CommandGate::summary_line。
func (g *CommandGate) SummaryLine() string {
	return fmt.Sprintf(
		"# profile gate accepted attempts: base=%d inherited=%d reviewed=%d contract-equivalent=%d presumed=%d unreviewed=%d (includes wait retries; not completion/coverage)",
		g.counts.Base, g.counts.Inherited, g.counts.Reviewed,
		g.counts.ContractEquivalent, g.counts.Presumed, g.counts.Unreviewed,
	)
}

// gateSortedCommands 把集合按命令号排序（Rust BTreeSet 的迭代顺序）。
func gateSortedCommands(set map[uint16]struct{}) []uint16 {
	keys := make([]uint16, 0, len(set))
	for c := range set {
		keys = append(keys, c)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

func gateCommandList(set map[uint16]struct{}) string {
	keys := gateSortedCommands(set)
	parts := make([]string, len(keys))
	for i, c := range keys {
		parts[i] = fmt.Sprintf("0x%04x", 0x2000+uint32(c))
	}
	return strings.Join(parts, " ")
}

// PresumedLine 对应 CommandGate::presumed_line（Some/None 用第二个返回值表示）。
func (g *CommandGate) PresumedLine() (string, bool) {
	if len(g.presumed) == 0 {
		return "", false
	}
	return "# legacy presumed commands attempted: " + gateCommandList(g.presumed), true
}

// ContractedLine 对应 CommandGate::contracted_line。
func (g *CommandGate) ContractedLine() (string, bool) {
	if len(g.contracted) == 0 {
		return "", false
	}
	return "# contract-equivalent commands attempted: " + gateCommandList(g.contracted), true
}

// DiagnosticLines 对应 CommandGate::diagnostic_lines：runner、trace 与桌面端共用的停止诊断。
func (g *CommandGate) DiagnosticLines() []string {
	lines := []string{
		g.SummaryLine(),
		fmt.Sprintf("# profile gate research policy: block-presumed=%t block-unreviewed=%t",
			g.blockPresumed, g.blockUnreviewed),
	}
	if l, ok := g.ContractedLine(); ok {
		lines = append(lines, l)
	}
	if l, ok := g.PresumedLine(); ok {
		lines = append(lines, l)
	}
	if len(g.allowed) > 0 {
		lines = append(lines, "# unreviewed commands attempted: "+gateCommandList(g.allowed))
	}
	return lines
}

// gateEscapeASCII 对应 Rust [u8]::escape_ascii（经 ascii::escape_default）。
func gateEscapeASCII(b []byte) string {
	var out strings.Builder
	for _, c := range b {
		switch c {
		case '\t':
			out.WriteString(`\t`)
		case '\r':
			out.WriteString(`\r`)
		case '\n':
			out.WriteString(`\n`)
		case '\\':
			out.WriteString(`\\`)
		case '\'':
			out.WriteString(`\'`)
		case '"':
			out.WriteString(`\"`)
		default:
			if c >= 0x20 && c <= 0x7e {
				out.WriteByte(c)
			} else {
				fmt.Fprintf(&out, `\x%02x`, c)
			}
		}
	}
	return out.String()
}

// Resolve 对应 CommandGate::resolve（错误从 Box 里取出）。
func (g *CommandGate) Resolve(m *vm.Machine, scriptName []byte, pc int, command uint16) (ResolvedCommand, *GateError) {
	return g.resolveFast(m, scriptName, pc, command)
}

// resolveFast 对应 CommandGate::resolve_fast：O(1) 快路径，冷错误只在慢路径构造。
func (g *CommandGate) resolveFast(m *vm.Machine, scriptName []byte, pc int, command uint16) (ResolvedCommand, *GateError) {
	if !g.isCvns && command != 0x1d && int(command) < len(g.fastTable) {
		entry := &g.fastTable[command]
		switch entry.status {
		case StatusBase:
			g.counts.Base++
			return ResolvedCommand{Semantics: entry.semantics}, nil
		case StatusInherited:
			g.counts.Inherited++
			return ResolvedCommand{Semantics: entry.semantics}, nil
		case StatusReviewed:
			g.counts.Reviewed++
			return ResolvedCommand{Semantics: entry.semantics}, nil
		case StatusContractEquivalent:
			g.counts.ContractEquivalent++
			if entry.recordedMask&recordedContracted == 0 {
				entry.recordedMask |= recordedContracted
				g.contracted[command] = struct{}{}
			}
			return ResolvedCommand{Semantics: entry.semantics}, nil
		case StatusPresumed:
			if !g.blockPresumed {
				g.counts.Presumed++
				if entry.recordedMask&recordedPresumed == 0 {
					entry.recordedMask |= recordedPresumed
					g.presumed[command] = struct{}{}
				}
				return ResolvedCommand{Semantics: entry.semantics}, nil
			}
		case StatusUnreviewed:
			if !g.blockUnreviewed {
				g.counts.Unreviewed++
				var first *uint16
				if entry.recordedMask&recordedAllowed == 0 {
					entry.recordedMask |= recordedAllowed
					if _, exists := g.allowed[command]; !exists {
						g.allowed[command] = struct{}{}
						c := command
						first = &c
					}
				}
				return ResolvedCommand{Semantics: entry.semantics, FirstUnreviewed: first}, nil
			}
		}
	}
	return g.resolveSlow(m, scriptName, pc, command)
}

// resolveSlow 对应 CommandGate::resolve_slow（Rust 的 #[cold] 路径）。
func (g *CommandGate) resolveSlow(m *vm.Machine, scriptName []byte, pc int, command uint16) (ResolvedCommand, *GateError) {
	first, err := g.Check(m, scriptName, pc, command)
	if err != nil {
		return ResolvedCommand{}, err
	}
	var semantics Semantics
	if int(command) < len(g.fastTable) {
		semantics = g.fastTable[command].semantics
	} else {
		semantics = g.profile.Semantics(command)
	}
	return ResolvedCommand{Semantics: semantics, FirstUnreviewed: first}, nil
}

// Check 对应 CommandGate::check：检查待处理命令；未审阅命令第一次通过时返回它。
// 等待恢复时会再次检查，重复检查无害。
func (g *CommandGate) Check(m *vm.Machine, scriptName []byte, pc int, command uint16) (*uint16, *GateError) {
	profile := g.profile
	cvns := profile.Family == FamilyCvns
	// CVNS 的状态属于脚本编码的命令，而不是翻译后的命令。
	source := command
	if cvns {
		pending, hasPending := m.PendingSourceCmd()
		mapped := false
		if hasPending && m.CommandMap != nil {
			mapped = m.CommandMap.Runtime(pending) == command
		}
		if !hasPending || !mapped {
			return nil, &GateError{
				Profile: profile.ID,
				Base:    profile.Base,
				Script:  gateEscapeASCII(scriptName),
				PC:      pc,
				Command: command,
				Kind:    GateUnmapped,
			}
		}
		source = pending
	}
	gateErr := func(kind GateErrorKind) *GateError {
		return &GateError{
			Profile: profile.ID,
			Base:    profile.Base,
			Script:  gateEscapeASCII(scriptName),
			PC:      pc,
			Command: source,
			Kind:    kind,
		}
	}
	// 0x201d/0x201e/0x201f 读栈顶词；0x201d 携带游戏 ID。
	if command == 0x1d && g.record != nil {
		if found, err := m.Stack.PeekU32(4); err == nil && found != g.record.GameID {
			e := gateErr(GateGameIdMismatch)
			e.Expected = g.record.GameID
			e.Found = found
			return nil, e
		}
	}
	switch status := profile.Status(source); status {
	case StatusBase:
		g.counts.Base++
		return nil, nil
	case StatusInherited:
		g.counts.Inherited++
		return nil, nil
	case StatusReviewed:
		g.counts.Reviewed++
		return nil, nil
	case StatusContractEquivalent:
		g.counts.ContractEquivalent++
		if int(command) < len(g.fastTable) {
			entry := &g.fastTable[command]
			if entry.recordedMask&recordedContracted == 0 {
				entry.recordedMask |= recordedContracted
				g.contracted[command] = struct{}{}
			}
		} else {
			g.contracted[command] = struct{}{}
		}
		return nil, nil
	case StatusPresumed:
		if g.blockPresumed {
			return nil, gateErr(GatePresumed)
		}
		g.counts.Presumed++
		if int(command) < len(g.fastTable) {
			entry := &g.fastTable[command]
			if entry.recordedMask&recordedPresumed == 0 {
				entry.recordedMask |= recordedPresumed
				g.presumed[command] = struct{}{}
			}
		} else {
			g.presumed[command] = struct{}{}
		}
		return nil, nil
	case StatusAbsent:
		return nil, gateErr(GateAbsent)
	case StatusNoOp:
		return nil, gateErr(GateNoOp)
	case StatusUnreviewed:
		if cvns {
			return nil, gateErr(GateUnmapped)
		}
		if !g.blockUnreviewed {
			g.counts.Unreviewed++
			if int(command) < len(g.fastTable) {
				entry := &g.fastTable[command]
				if entry.recordedMask&recordedAllowed == 0 {
					entry.recordedMask |= recordedAllowed
					if _, exists := g.allowed[command]; !exists {
						g.allowed[command] = struct{}{}
						c := command
						return &c, nil
					}
					return nil, nil
				}
				return nil, nil
			}
			if _, exists := g.allowed[command]; !exists {
				g.allowed[command] = struct{}{}
				c := command
				return &c, nil
			}
			return nil, nil
		}
		return nil, gateErr(GateUnreviewed)
	}
	return nil, gateErr(GateAbsent)
}
