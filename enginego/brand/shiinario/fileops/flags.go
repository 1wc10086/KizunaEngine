package fileops

import (
	"encoding/binary"
	"fmt"

	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

// memPart is one variable range copied to or from a flag file.
type memPart struct {
	address uint32
	size    int
}

// registerFlags installs the old-engine flag-file opcodes. 0136 turns on the
// light encryption, 0138/0139 read and write the game-state file
// (s[0..999] and a[0..999]) and 013A/013B the system-state file (b[0..999]).
// The flag files are plain bytes for 0138/0139 and dwords for 013A/013B, as
// the engine's fixed 1000/4000-byte ranges describe.
func (fs *fileState) registerFlags(m *runtime.Machine, add func(uint16, runtime.Handler)) {
	// 0136 v: the flag files encrypted when v is non-zero (engine global
	// 0x4880D0), as ScnVm.Window.cpp registers it.
	add(0x0136, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		value, err := valueArg(m, task, ins, 0)
		if err != nil {
			return fail(err)
		}
		m.SetEngineGlobal(flagFileCryptGlobal, value)
		return runtime.StatusOK, nil
	})

	read := func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction, parts func(*runtime.Machine, *vm.Task) ([]memPart, error)) (runtime.Status, error) {
		path, err := textArg(m, task, ins, 0)
		if err != nil {
			return fail(err)
		}
		ranges, err := parts(m, task)
		if err != nil {
			return fail(err)
		}
		if !fs.readFlagFile(m, path, ranges) {
			return fail(fmt.Errorf("fileops: opcode %04X: %q is not a flag file", ins.Op, normalized(path)))
		}
		return runtime.StatusOK, nil
	}
	write := func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction, parts func(*runtime.Machine, *vm.Task) ([]memPart, error)) (runtime.Status, error) {
		path, err := textArg(m, task, ins, 0)
		if err != nil {
			return fail(err)
		}
		ranges, err := parts(m, task)
		if err != nil {
			return fail(err)
		}
		if !fs.writeFlagFile(m, path, ranges) {
			return fail(fmt.Errorf("fileops: opcode %04X: cannot write %q", ins.Op, normalized(path)))
		}
		return runtime.StatusOK, nil
	}

	add(0x0138, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		return read(m, task, ins, flagParts)
	})
	add(0x0139, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		return write(m, task, ins, flagParts)
	})
	add(0x013A, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		return read(m, task, ins, systemParts)
	})
	add(0x013B, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		return write(m, task, ins, systemParts)
	})
}

// flagParts is the game-state file: s[0..999] (1000 bytes) and a[0..999]
// (1000 dwords, 4000 bytes).
func flagParts(m *runtime.Machine, task *vm.Task) ([]memPart, error) {
	s, err := m.AddressOf(task, vm.Operand{Kind: vm.OperandKindS})
	if err != nil {
		return nil, err
	}
	a, err := m.AddressOf(task, vm.Operand{Kind: vm.OperandKindA})
	if err != nil {
		return nil, err
	}
	return []memPart{{address: s, size: 1000}, {address: a, size: 4000}}, nil
}

// systemParts is the system-state file: b[0..999] (1000 dwords, 4000 bytes).
func systemParts(m *runtime.Machine, task *vm.Task) ([]memPart, error) {
	b, err := m.AddressOf(task, vm.Operand{Kind: vm.OperandKindB})
	if err != nil {
		return nil, err
	}
	return []memPart{{address: b, size: 4000}}, nil
}

// writeFlagFile is ScnVm::WriteFlagFile: the bytes of each range, then 8 bytes
// (a key and a check when encryption is on).
func (fs *fileState) writeFlagFile(m *runtime.Machine, path string, parts []memPart) bool {
	length := 0
	for _, part := range parts {
		length += part.size
	}
	data := make([]byte, length+8)
	at := 0
	for _, part := range parts {
		bytes, err := m.ReadBytes(part.address, int32(part.size))
		if err != nil {
			return false
		}
		copy(data[at:at+part.size], bytes)
		at += part.size
	}
	if m.EngineGlobal(flagFileCryptGlobal) != 0 {
		key := fs.nextKey()
		var sum uint32
		for index := 0; index < length; index++ {
			sum += uint32(data[index] ^ 0xD3)
			data[index] ^= key ^ 0xF4
		}
		data[length] = key ^ 0xB1
		check := sum ^ 0x4BC57D21
		binary.LittleEndian.PutUint32(data[length+4:length+8], check)
	}
	return fs.writeScriptFile(m, path, data)
}

// readFlagFile is ScnVm::ReadFlagFile: only a file of the length the engine
// writes is accepted; with encryption on it is decrypted (the checksum is not
// looked at) and its ranges copied into the variables.
func (fs *fileState) readFlagFile(m *runtime.Machine, path string, parts []memPart) bool {
	length := 0
	for _, part := range parts {
		length += part.size
	}
	data, ok := fs.readScriptFile(m, path)
	if !ok || len(data) != length+8 {
		return false
	}
	// Decryption edits the bytes; copy so a Host that caches file data is not
	// modified behind the session's back.
	data = append([]byte(nil), data...)
	if m.EngineGlobal(flagFileCryptGlobal) != 0 {
		key := data[length] ^ 0xB1
		for index := 0; index < length; index++ {
			data[index] ^= key ^ 0xF4
		}
	}
	at := 0
	for _, part := range parts {
		if err := m.WriteBytes(part.address, data[at:at+part.size]); err != nil {
			return false
		}
		at += part.size
	}
	return true
}

// nextKey produces the byte 0136's encryption stores in the file. OpenShiina
// takes it from the engine's rand(); the runtime keeps that generator private,
// so this local LCG produces a fresh byte instead. A reader takes the key from
// the file itself, so decryption is unaffected.
func (fs *fileState) nextKey() byte {
	fs.keySeed = fs.keySeed*214013 + 2531011
	return byte((fs.keySeed >> 16) & 0xFF)
}
