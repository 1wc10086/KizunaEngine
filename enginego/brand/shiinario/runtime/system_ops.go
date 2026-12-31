package runtime

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"kizuna/enginego/brand/shiinario/vm"
	"kizuna/enginego/core/textcodec"
)

// exeChecksums are OpenShiina's op_03C2 answers for unchanged executables,
// copied from ScnVm.System.cpp. START compares this value (XORed with
// 306723180) against its own program revision; an unknown game uses Azu Plus's
// value, exactly as OpenShiina does.
var exeChecksums = map[string]int32{
	"Azu Plus":                                              2043076842,
	"Chuuchuu Nurse":                                        -163800019,
	"Can Fes! ~Itazura Majo to Naisho no Gakuensai~":         -1717747972,
	"Hana to Otome ni Shukufuku o Royal Bouquet":             2112496104,
	"Saimin Seikatsu":                                       -926454511,
	"Doushite Daite Kurenai no!?":                           -1190139525,
	"Nakadashi Trilogy":                                     534120987,
	"Imouto Smile":                                          730681606,
	"Yokorenbo ~Immoral Mother~":                            -1097905142,
	"Hana to Otome ni Shukufuku o":                          527874126,
	"Engage Links":                                          1521919351,
	"Chikan Densha Otoko 2":                                 1048065430,
	"Chikan Densha Otoko Gaiden":                            -1370023324,
	"Tsuyoimo x Yowaimo":                                    -1067469418,
	"Mahou Shoujo no Taisetsu na Koto":                      -1314253214,
	"Shokuinshitsu":                                         -893044736,
	"Vestige -Yaiba ni Nokoru wa Kimi no Omokage-":          1213086079,
	"You~Gaku":                                              1980003334,
	"Manin Chijo Densha 2":                                  1573838440,
	"Niizuma to Yuukaihan":                                  -326748510,
	"Stellula Eques Codex":                                  -849488635,
	"Stellula Eques ~Shokuzai no Himekishi~":                691835789,
	"Gakuen Pets 2 ~Pool Side no Shiiku Katsudou~":          -235040720,
	"Mikoko":                                                -1875564910,
	"Idol Koukai Chijoku Sex":                               -1454232665,
	"Zansho Omimai Moushiagemasu":                           869604734,
	"Cruise☆Cruise ~Shoujo no 10nen to Chiisana Yakusoku~":  1080380685,
}

func (m *Machine) registerSystem() {
	// 03C0 v, w: engine version and engine global 0x487F24.
	m.handlers.registerBase(0x03C0, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if err := m.argStore(task, instruction, 0, int32(m.version)); err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 1, m.EngineGlobal(0x487F24)))
	})
	// 03C2 v: the executable checksum START compares.
	m.handlers.registerBase(0x03C2, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		var checksum int32
		if m.cfg.ExeChecksum != nil {
			checksum = *m.cfg.ExeChecksum
		} else if value, ok := exeChecksums[m.cfg.Game]; ok {
			checksum = value
		} else {
			checksum = exeChecksums["Azu Plus"]
		}
		return statusFromError(m.argStore(task, instruction, 0, checksum))
	})
	// 09F6 w, h: the screen size.
	m.handlers.registerBase(0x09F6, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if err := m.argStore(task, instruction, 0, int32(m.cfg.ScreenWidth)); err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 1, int32(m.cfg.ScreenHeight)))
	})
	// 09E2 hdc, index, v: GetDeviceCaps of a true-colour screen.
	m.handlers.registerBase(0x09E2, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if _, err := m.argValue(task, instruction, 0); err != nil {
			return StatusScriptError, err
		}
		index, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		var value int32
		switch index {
		case 8:
			value = 1920
		case 10:
			value = 1080
		case 12:
			// Native answers a true-colour screen (32) regardless of the
			// 24-bit page format; scripts branch on <16 for High Color.
			value = 32
		case 14:
			value = 1
		case 88, 90:
			value = 96
		case 116:
			value = 60
		}
		return statusFromError(m.argStore(task, instruction, 2, value))
	})
	// 06C2 / 06A4: DirectDraw / DirectSound started.
	m.handlers.registerBase(0x06C2, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.argStore(task, instruction, 0, 1))
	})
	m.handlers.registerBase(0x06A4, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.argStore(task, instruction, 0, 1))
	})
	// 06BA / 06BB: DirectSound flags (engine global 0x13B52F0).
	m.handlers.registerBase(0x06BA, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.setEngineGlobalOp(task, instruction, 0x13B52F0))
	})
	m.handlers.registerBase(0x06BB, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.argStore(task, instruction, 0, m.EngineGlobal(0x13B52F0)))
	})
	// 049D / 049C: engine flag 0xD0AD3C.
	m.handlers.registerBase(0x049D, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.setEngineGlobalOp(task, instruction, 0xD0AD3C))
	})
	m.handlers.registerBase(0x049C, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.argStore(task, instruction, 0, m.EngineGlobal(0xD0AD3C)))
	})
	// 07E8 v: RIO.INI's Background.
	m.handlers.registerBase(0x07E8, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value := int32(0)
		if m.background {
			value = 1
		}
		return statusFromError(m.argStore(task, instruction, 0, value))
	})
	// 073F v: the movie COM objects were created.
	m.handlers.registerBase(0x073F, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.argStore(task, instruction, 0, 1))
	})
	// 0780 text, caption, type, v: MessageBox. It is non-blocking by contract:
	// a DialogSink gets a request and the task waits; otherwise Host returns an
	// immediate default and the script continues in the same frame.
	m.handlers.registerBase(0x0780, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if len(instruction.Args) < 4 {
			return StatusScriptError, fmt.Errorf("runtime: 0780 lacks arguments")
		}
		textAddress, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		captionAddress, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		kind, err := m.argValue(task, instruction, 2)
		if err != nil {
			return StatusScriptError, err
		}
		text, err := m.ReadString(uint32(textAddress))
		if err != nil {
			return StatusScriptError, err
		}
		caption, err := m.ReadString(uint32(captionAddress))
		if err != nil {
			return StatusScriptError, err
		}
		if answer, answered := m.pendingDialog(task); answered {
			return statusFromError(m.argStore(task, instruction, 3, int32(answer)))
		}
		if sink, ok := m.host.(DialogSink); ok {
			key := dialogKey{Slot: task.Slot, Address: task.Current}
			id, exists := m.pendingDialogs[key]
			if !exists {
				m.dialogSeq++
				id = m.dialogSeq
				m.pendingDialogs[key] = id
				m.dialogSent[id] = true
				sink.SubmitDialog(DialogRequest{
					ID:          id,
					Slot:        task.Slot,
					Text:        text,
					Caption:     caption,
					UTF8Text:    textcodec.DecodeCP932([]byte(text)),
					UTF8Caption: textcodec.DecodeCP932([]byte(caption)),
					Kind:        int(kind),
				})
				// Native MessageBox is synchronous: a host that answers
				// during SubmitDialog lets the script continue in this same
				// execution, exactly as the blocking call would. Only a
				// host that parks the request for the user waits.
				if answer, answered := m.pendingDialog(task); answered {
					return statusFromError(m.argStore(task, instruction, 3, int32(answer)))
				}
			}
			m.SetWaitReason(WaitDialog)
			return StatusWait, nil
		}
		answer := m.host.MessageBox(text, caption, int(kind))
		return statusFromError(m.argStore(task, instruction, 3, int32(answer)))
	})
	// 02BC n, v: GlobalAlloc; 02BD p: GlobalFree.
	m.handlers.registerBase(0x02BC, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		size, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		block, err := m.Allocate(size)
		if err != nil {
			return StatusScriptError, err
		}
		m.fileSizes[block] = uint32(size)
		return statusFromError(m.argStore(task, instruction, 1, int32(block)))
	})
	m.handlers.registerBase(0x02BD, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		block, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		m.Free(uint32(block))
		return StatusOK, nil
	})
	// 00FA root, key: open the emulated registry key.
	m.handlers.registerBase(0x00FA, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		root, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		m.engineGlobals[0x4880CC] = root
		keyAddress, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		key, err := m.ReadString(uint32(keyAddress))
		if err != nil {
			return StatusScriptError, err
		}
		m.registryKey = key
		return StatusOK, nil
	})
	// 00FF name, v: whether the registry value exists.
	m.handlers.registerBase(0x00FF, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		name, err := m.registryName(task, instruction)
		if err != nil {
			return StatusScriptError, err
		}
		exists := int32(0)
		if _, ok := m.registryString(name); ok {
			exists = 1
		} else if _, ok := m.registryNumber(name); ok {
			exists = 1
		}
		return statusFromError(m.argStore(task, instruction, 1, exists))
	})
	// 00FE name, buffer: a string registry value.
	m.handlers.registerBase(0x00FE, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		name, err := m.registryName(task, instruction)
		if err != nil {
			return StatusScriptError, err
		}
		value, ok := m.registryString(name)
		if !ok {
			return StatusScriptError, fmt.Errorf("runtime: registry value %q is missing", name)
		}
		buffer, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.WriteString(uint32(buffer), []byte(value)))
	})
	// 00FD name, v: a numeric registry value.
	m.handlers.registerBase(0x00FD, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		name, err := m.registryName(task, instruction)
		if err != nil {
			return StatusScriptError, err
		}
		value, ok := m.registryNumber(name)
		if !ok {
			return StatusScriptError, fmt.Errorf("runtime: registry value %q is missing", name)
		}
		return statusFromError(m.argStore(task, instruction, 1, value))
	})
}

// setEngineGlobalOp stores argument 0 into an engine global.
func (m *Machine) setEngineGlobalOp(task *vm.Task, instruction *vm.Instruction, address int32) error {
	value, err := m.argValue(task, instruction, 0)
	if err != nil {
		return err
	}
	m.engineGlobals[address] = value
	return nil
}

// registryName reads argument 0 as a registry value name.
func (m *Machine) registryName(task *vm.Task, instruction *vm.Instruction) (string, error) {
	address, err := m.argValue(task, instruction, 0)
	if err != nil {
		return "", err
	}
	return m.ReadString(uint32(address))
}

// registryString emulates the two string values START asks for. The registry
// is the host's save folder and the game folder, never the real Windows one.
func (m *Machine) registryString(name string) (string, bool) {
	switch strings.ToLower(name) {
	case "datapath":
		return m.DataPath(), true
	case "instpath":
		return ".\\", true
	default:
		return "", false
	}
}

// registryNumber emulates InstMode (ScnVm::RegistryNumber): the install
// choice SETUP.INI's last fully-present InstallFilesN names, computed lazily
// from the loose SETUP.INI the way FindInstallMode does. A full install
// (E/V wars and movies present) reports 1, a minimal one 0 — START scripts
// branch on it to decide which archives to mount.
func (m *Machine) registryNumber(name string) (int32, bool) {
	if strings.ToLower(name) == "instmode" {
		return m.installModeValue(), true
	}
	return 0, false
}

var installFilesLine = regexp.MustCompile(`(?i)(?:^|\n)InstallFiles(\d+)=([^\n]*)`)

func (m *Machine) installModeValue() int32 {
	if m.installModeSet {
		return m.installMode
	}
	m.installModeSet = true
	m.installMode = 0
	raw, ok := m.host.ReadLooseFile("SETUP.INI")
	if !ok {
		return 0
	}
	text := textcodec.DecodeCP932(raw)
	choices := map[int][]string{}
	for _, match := range installFilesLine.FindAllStringSubmatch(text, -1) {
		choice, err := strconv.Atoi(match[1])
		if err != nil {
			continue
		}
		value := strings.TrimSuffix(match[2], "\r")
		var files []string
		for _, file := range strings.Split(value, ",") {
			file = strings.Trim(file, " \t\r")
			if file != "" {
				files = append(files, file)
			}
		}
		choices[choice] = files
	}
	ordered := make([]int, 0, len(choices))
	for choice := range choices {
		ordered = append(ordered, choice)
	}
	sort.Ints(ordered)
	var before []string
	seen := func(file string) bool {
		for _, old := range before {
			if strings.EqualFold(old, file) {
				return true
			}
		}
		return false
	}
	best := 0
	for _, choice := range ordered {
		files := choices[choice]
		added := 0
		all := true
		for _, file := range files {
			if seen(file) {
				continue
			}
			added++
			encoded, err := textcodec.EncodeCP932(file)
			probe := file
			if err == nil {
				probe = string(encoded)
			}
			if _, loose := m.host.LooseFileSize(probe); !loose {
				all = false
			}
		}
		if choice > best && added > 0 && all {
			best = choice
		}
		before = append(before, files...)
	}
	m.installMode = int32(best)
	return m.installMode
}
