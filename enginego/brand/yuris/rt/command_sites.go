package rt

const recentCommandLimit = 32

// CommandSite is an instruction address without arguments or game dialogue.
type CommandSite struct {
	ScriptID uint32
	PC       uint32
	Opcode   byte
}

func (v *Vm) rememberCommand(scriptID uint32, cmd *Cmd) {
	v.recentCommands[v.commandsSeen%recentCommandLimit] = CommandSite{scriptID, cmd.PC, cmd.Opcode}
	v.commandsSeen++
}

// RecentCommandSites copies the newest instruction addresses in execution
// order. It does not enable the full trace or retain any command arguments.
func (v *Vm) RecentCommandSites(dst []CommandSite) int {
	n := int(min(v.commandsSeen, recentCommandLimit))
	n = min(n, len(dst))
	start := v.commandsSeen - uint64(n)
	for i := range n {
		dst[i] = v.recentCommands[(start+uint64(i))%recentCommandLimit]
	}
	return n
}
