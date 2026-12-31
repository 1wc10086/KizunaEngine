package fileops

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"kizuna/enginego/brand/shiinario/game"
	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

const (
	flagFileCryptGlobal = 0x4880D0
	loadedSizeGlobal    = 0x4C4514
	// maxScriptWrite guards op_00D2 against a runaway instruction count: the
	// engine would try a 4 GiB copy, which cannot be held in a temporary slice.
	maxScriptWrite = 1 << 30
)

// iniKey is the folded (file, section, key) tuple of 0105's in-memory
// overrides, read back by 0107 and 0108.
type iniKey struct {
	file    string
	section string
	key     string
}

// openFile is one 0154 handle. The engine reads the whole file at open time
// and only 0156 advances the position.
type openFile struct {
	data []byte
	pos  int
}

// fileState is the per-Machine state the handlers share. machineFileState
// owns one instance per *Machine so Register and the integration hooks
// (HandleCreateDirectory) always see the same state.
type fileState struct {
	iniFile    string
	iniWritten map[iniKey]string
	files      map[int]*openFile
	nextHandle int
	madeFolders []string

	discSet  bool
	discRoot string

	loaded      uint32
	keySeed     uint32
	closed      bool

	// ahead is the learned/read-ahead cache state (readahead.go).
	ahead readaheadState

	// translations lazily loads translation/*.tsv (native ScnVm::Tables).
	translations *game.TranslationStore
	gaijiEpoch uint64

	moduleFile   string
	moduleCopy   []byte
	moduleLooked bool
	moduleFound  bool
}

var (
	fileStatesMu sync.Mutex
	fileStates   = make(map[*runtime.Machine]*fileState)
)

// machineFileState returns the one state shared by Register and the public
// HandleCreateDirectory hook for m, creating it on first use. Register creates
// the state at session setup; HandleCreateDirectory only reads an existing one
// so a call after Close cannot recreate it.
func machineFileState(m *runtime.Machine) *fileState {
	fileStatesMu.Lock()
	defer fileStatesMu.Unlock()
	fs := fileStates[m]
	if fs == nil {
		fs = &fileState{
			iniWritten: make(map[iniKey]string),
			files:      make(map[int]*openFile),
			nextHandle: 0x100,
			keySeed:    1,
		}
		fs.ahead.init()
		fileStates[m] = fs
	}
	return fs
}

// lookupFileState returns the live state for m, or false when the machine was
// never registered or Close already removed its state.
func lookupFileState(m *runtime.Machine) (*fileState, bool) {
	fileStatesMu.Lock()
	defer fileStatesMu.Unlock()
	fs, ok := fileStates[m]
	if !ok || fs.closed {
		return nil, false
	}
	return fs, true
}

// MarkModuleFile records the filename returned by GetModuleFileNameA. START
// scripts can compare that file with an original stored in a WARC archive.
func MarkModuleFile(m *runtime.Machine, name string) {
	if fs, ok := lookupFileState(m); ok {
		fs.moduleFile = name
	}
}

// Close releases the state m accumulated and removes the map entry: open-file
// byte buffers, created-folder names, the INI override map, loaded/disc
// bookkeeping and the read-ahead file cache are dropped so the Machine itself
// can be collected. It is idempotent and safe to call before or after
// Machine.Close.
func Close(m *runtime.Machine) {
	if m == nil {
		return
	}
	fileStatesMu.Lock()
	defer fileStatesMu.Unlock()
	fs := fileStates[m]
	if fs == nil {
		return
	}
	fs.closed = true
	clear(fs.files)
	clear(fs.iniWritten)
	clear(fs.madeFolders)
	fs.madeFolders = nil
	fs.iniFile = ""
	fs.nextHandle = 0x100
	fs.loaded = 0
	fs.discSet = false
	fs.discRoot = ""
	fs.keySeed = 0
	fs.ahead.reset()
	m.SetScriptFileReader(nil)
	delete(fileStates, m)
}

// Register installs the missing file/folder/size/archive/script-load opcodes
// on m. Existing handlers, including the runtime's core, system, input, text
// and graphics families, are left untouched.
func Register(m *runtime.Machine) {
	if m == nil {
		return
	}
	fs := machineFileState(m)
	m.SetScriptFileReader(func(name string) ([]byte, bool) {
		return fs.readScriptFile(m, name)
	})
	add := func(op uint16, handler runtime.Handler) {
		if m.HasHandler(op) {
			return
		}
		m.Register(op, handler)
	}

	// 010E file, v: whether the file exists - for a save folder or a file of
	// the archives from their index too.
	add(0x010E, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		path, err := textArg(m, task, ins, 0)
		if err != nil {
			return fail(err)
		}
		exists := int32(0)
		if _, ok := fs.scriptFileSize(m, path); ok {
			exists = 1
		} else if fs.isSaveFolder(m, path) {
			exists = 1
		}
		if err := storeArg(m, task, ins, 1, exists); err != nil {
			return fail(err)
		}
		return runtime.StatusOK, nil
	})

	// 0158 file, size, packed size: from the archive's index, as the engine
	// does; a file on the emulated disc 0A30 found answers the number the
	// script is about to compare it with.
	add(0x0158, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		path, err := textArg(m, task, ins, 0)
		if err != nil {
			return fail(err)
		}
		var size int64
		var ok bool
		if virtual, present := fs.virtualDiscSize(m, task, ins, path); present {
			size, ok = int64(virtual), true
		} else {
			size, ok = fs.scriptFileSize(m, path)
		}
		if !ok {
			return fail(fmt.Errorf("fileops: opcode 0158: %q is not found", normalized(path)))
		}
		if err := storeArg(m, task, ins, 1, int32(size)); err != nil {
			return fail(err)
		}
		if err := storeArg(m, task, ins, 2, int32(size)); err != nil {
			return fail(err)
		}
		return runtime.StatusOK, nil
	})

	// 0154 file, access, offset, size, packed size, handle: open for reading.
	// The access mode and offset are ignored, exactly as the engine's own
	// whole-file reader does.
	add(0x0154, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		path, err := textArg(m, task, ins, 0)
		if err != nil {
			return fail(err)
		}
		if _, err := valueArg(m, task, ins, 1); err != nil {
			return fail(err)
		}
		data, ok := fs.readScriptFile(m, path)
		if !ok {
			return fail(fmt.Errorf("fileops: opcode 0154: cannot open %q", normalized(path)))
		}
		handle := fs.nextHandle
		fs.nextHandle++
		fs.files[handle] = &openFile{data: data}
		size := int32(len(data))
		for index, value := range []int32{0, size, size, int32(handle)} {
			if err := storeArg(m, task, ins, 2+index, value); err != nil {
				return fail(err)
			}
		}
		return runtime.StatusOK, nil
	})

	// 0156 handle, buffer, n, v: ReadFile; v = the bytes read, clamped to the
	// bytes left so the copy never runs past the file.
	add(0x0156, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		handle, err := valueArg(m, task, ins, 0)
		if err != nil {
			return fail(err)
		}
		buffer, err := valueArg(m, task, ins, 1)
		if err != nil {
			return fail(err)
		}
		n, err := valueArg(m, task, ins, 2)
		if err != nil {
			return fail(err)
		}
		file, ok := fs.files[int(handle)]
		if !ok {
			return fail(fmt.Errorf("fileops: opcode 0156: handle %d is not open", handle))
		}
		if n < 0 {
			n = 0
		}
		remaining := len(file.data) - file.pos
		if remaining < 0 {
			remaining = 0
		}
		count := int(n)
		if count > remaining {
			count = remaining
		}
		if count > 0 {
			if err := m.WriteBytes(uint32(buffer), file.data[file.pos:file.pos+count]); err != nil {
				return fail(err)
			}
		}
		file.pos += count
		if err := storeArg(m, task, ins, 3, int32(count)); err != nil {
			return fail(err)
		}
		return runtime.StatusOK, nil
	})

	// 0155 handle: CloseHandle.
	add(0x0155, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		handle, err := valueArg(m, task, ins, 0)
		if err != nil {
			return fail(err)
		}
		delete(fs.files, int(handle))
		return runtime.StatusOK, nil
	})

	// 0123 folder, file: DeleteFile (a damaged save file).
	add(0x0123, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		folder, err := textArg(m, task, ins, 0)
		if err != nil {
			return fail(err)
		}
		file, err := textArg(m, task, ins, 1)
		if err != nil {
			return fail(err)
		}
		if save, name, ok := fs.resolvePath(m, folder+file); ok && save && fs.writesEnabled(m) {
			_ = m.Host().DeleteSaveFile(name)
		}
		return runtime.StatusOK, nil
	})

	// 00D2 buffer, n, file: write a file. A bare name goes to the save folder
	// and a resolved save path by its base name; writes switched off are a
	// silent success.
	add(0x00D2, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		buffer, err := valueArg(m, task, ins, 0)
		if err != nil {
			return fail(err)
		}
		n, err := valueArg(m, task, ins, 1)
		if err != nil {
			return fail(err)
		}
		path, err := textArg(m, task, ins, 2)
		if err != nil {
			return fail(err)
		}
		if n < 0 {
			n = 0
		}
		if int64(n) > int64(maxScriptWrite) {
			return fail(fmt.Errorf("fileops: opcode 00D2: write of %d bytes is too large", n))
		}
		data, err := m.ReadBytes(uint32(buffer), n)
		if err != nil {
			return fail(err)
		}
		if !fs.writeScriptFile(m, path, data) {
			return fail(fmt.Errorf("fileops: opcode 00D2: cannot write %q", normalized(path)))
		}
		return runtime.StatusOK, nil
	})

	// 0104 file: the settings file for 0107.
	add(0x0104, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		file, err := textArg(m, task, ins, 0)
		if err != nil {
			return fail(err)
		}
		fs.iniFile = file
		return runtime.StatusOK, nil
	})

	// 0107 section, key, v: v = the number in the settings file, v's own value
	// when missing.
	add(0x0107, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		section, err := textArg(m, task, ins, 0)
		if err != nil {
			return fail(err)
		}
		key, err := textArg(m, task, ins, 1)
		if err != nil {
			return fail(err)
		}
		fallback, err := valueArg(m, task, ins, 2)
		if err != nil {
			return fail(err)
		}
		// Raillore's Japanese release makes its picture arena 540 MB when
		// RIO.INI lacks Opt_RealMemorySize_Free; its later build plays through
		// at 550 MB, the size the Japanese one gets here.
		if m.Config().Game == "Raillore no Ryakudatsusha" && equalFoldText(key, "Opt_RealMemorySize_Free") {
			if _, found := fs.iniString(m, fs.iniFile, section, key); !found {
				if err := storeArg(m, task, ins, 2, 550); err != nil {
					return fail(err)
				}
				return runtime.StatusOK, nil
			}
		}
		value := fs.iniInt(m, fs.iniFile, section, key, fallback)
		if err := storeArg(m, task, ins, 2, value); err != nil {
			return fail(err)
		}
		return runtime.StatusOK, nil
	})

	// 0105 section, key, v: v written as a number into the settings file;
	// 0107 reads it back from this in-memory override.
	add(0x0105, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		section, err := textArg(m, task, ins, 0)
		if err != nil {
			return fail(err)
		}
		key, err := textArg(m, task, ins, 1)
		if err != nil {
			return fail(err)
		}
		value, err := valueArg(m, task, ins, 2)
		if err != nil {
			return fail(err)
		}
		fs.iniWritten[iniKey{fold(fs.iniFile), fold(section), fold(key)}] = strconv.Itoa(int(value))
		return runtime.StatusOK, nil
	})

	// 0108 section, key, buffer, size: the text in the settings file, up to
	// size - 1 bytes and a 0, empty when missing (GetPrivateProfileStringA).
	add(0x0108, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		section, err := textArg(m, task, ins, 0)
		if err != nil {
			return fail(err)
		}
		key, err := textArg(m, task, ins, 1)
		if err != nil {
			return fail(err)
		}
		buffer, err := valueArg(m, task, ins, 2)
		if err != nil {
			return fail(err)
		}
		size, err := valueArg(m, task, ins, 3)
		if err != nil {
			return fail(err)
		}
		if buffer == 0 || size <= 0 {
			return runtime.StatusOK, nil
		}
		text, _ := fs.iniString(m, fs.iniFile, section, key)
		n := len(text)
		if limit := int(size) - 1; n > limit {
			n = limit
		}
		if n > 0 {
			if err := m.WriteBytes(uint32(buffer), []byte(text[:n])); err != nil {
				return fail(err)
			}
		}
		// Native always terminates (bytes + NUL when buffer/size allow),
		// including for an empty value; leaving the buffer stale made
		// scripts read the previous string as this key's value.
		if err := m.WriteByte(vm.Add32(uint32(buffer), uint32(n)), 0); err != nil {
			return fail(err)
		}
		return runtime.StatusOK, nil
	})

	// 0BB8 name, mode, v: fopen, only for the engine's debug output. Nothing
	// is written into the game's folder: v = 0, as a file that does not open;
	// 0BB9 fclose, 0BC0 fputs and 0BC4 fwrite (v = 0 items) do nothing with it.
	add(0x0BB8, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		if _, err := valueArg(m, task, ins, 0); err != nil {
			return fail(err)
		}
		if _, err := valueArg(m, task, ins, 1); err != nil {
			return fail(err)
		}
		if err := storeArg(m, task, ins, 2, 0); err != nil {
			return fail(err)
		}
		return runtime.StatusOK, nil
	})
	add(0x0BB9, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		if _, err := valueArg(m, task, ins, 0); err != nil {
			return fail(err)
		}
		return runtime.StatusOK, nil
	})
	add(0x0BC0, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		if _, err := valueArg(m, task, ins, 0); err != nil {
			return fail(err)
		}
		if _, err := valueArg(m, task, ins, 1); err != nil {
			return fail(err)
		}
		return runtime.StatusOK, nil
	})
	add(0x0BC4, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		for index := 0; index < 4; index++ {
			if _, err := valueArg(m, task, ins, index); err != nil {
				return fail(err)
			}
		}
		if err := storeArg(m, task, ins, 4, 0); err != nil {
			return fail(err)
		}
		return runtime.StatusOK, nil
	})

	// 00DD archive / 00DF archive: mount/unmount. These replace the runtime
	// stub handlers deliberately: native MountArchive drops the kept files
	// and the read-ahead marks when the host reports a shared stem changed
	// archives, because a kept name may now resolve to another archive's
	// copy. The runtime stub discards that verdict, so forwarding it here is
	// the only place the cache can stay correct across a mount change.
	mountArchive := func(mount bool) runtime.Handler {
		return func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
			archive, err := textArg(m, task, ins, 0)
			if err != nil {
				return fail(err)
			}
			changed := false
			if mounter, ok := m.Host().(runtime.ArchiveMounter); ok {
				changed = mounter.MountArchive(archive, mount)
			}
			if changed {
				fs.forgetKept()
				clear(fs.ahead.ahead)
			}
			return runtime.StatusOK, nil
		}
	}
	m.Register(0x00DD, mountArchive(true))
	m.Register(0x00DF, mountArchive(false))

	// 00CE file: load a file; 00CF v: still loading (0 when done); 00D0 v:
	// the data; 00D1: wait for the loader. Native reads on a reader thread
	// with LoadInBackground and START polls 00CF meanwhile; here the load
	// completes inside 00CE through readScriptFile (cache, read-ahead-after
	// and scenario learning included), so 00CF always answers done, 00D0
	// hands over the loaded block and 00D1 has nothing to wait for. A
	// repeated 00CE simply replaces the loaded block, as FinishLoading
	// completing the previous load did.
	add(0x00CE, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		file, err := textArg(m, task, ins, 0)
		if err != nil {
			return fail(err)
		}
		data, ok := fs.readScriptFile(m, file)
		if !ok {
			return fail(fmt.Errorf("fileops: opcode 00CE: cannot read %q", normalized(file)))
		}
		block, err := m.AllocateCopy(data)
		if err != nil {
			return fail(err)
		}
		fs.loaded = block
		m.SetEngineGlobal(loadedSizeGlobal, int32(len(data)))
		return runtime.StatusOK, nil
	})
	add(0x00CF, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		if err := storeArg(m, task, ins, 0, 0); err != nil {
			return fail(err)
		}
		return runtime.StatusOK, nil
	})
	add(0x00D0, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		if err := storeArg(m, task, ins, 0, int32(fs.loaded)); err != nil {
			return fail(err)
		}
		return runtime.StatusOK, nil
	})
	add(0x00D1, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		return runtime.StatusOK, nil
	})

	// 0113 archive, file, v: v = 1 when the file opens for reading from that
	// archive (archive 0: anywhere 0154 looks), else 0.
	add(0x0113, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		archive, err := valueArg(m, task, ins, 0)
		if err != nil {
			return fail(err)
		}
		path, err := textArg(m, task, ins, 1)
		if err != nil {
			return fail(err)
		}
		found := false
		if archive == 0 {
			_, found = fs.scriptFileSize(m, path)
		} else {
			archiveName, err := m.ReadString(uint32(archive))
			if err != nil {
				return fail(err)
			}
			found = fs.archiveMemberExists(m, archiveName, path)
		}
		value := int32(0)
		if found {
			value = 1
		}
		if err := storeArg(m, task, ins, 2, value); err != nil {
			return fail(err)
		}
		return runtime.StatusOK, nil
	})

	// 0119 folder, name: the file name (of the archives) copied to
	// folder\name. Only a save folder is written to; elsewhere the copy is left
	// out.
	add(0x0119, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		folder, err := textArg(m, task, ins, 0)
		if err != nil {
			return fail(err)
		}
		name, err := textArg(m, task, ins, 1)
		if err != nil {
			return fail(err)
		}
		data, ok := fs.readScriptFile(m, name)
		if !ok {
			return fail(fmt.Errorf("fileops: opcode 0119: cannot read %q", normalized(name)))
		}
		if folder == "" && name == "" {
			return fail(fmt.Errorf("fileops: opcode 0119: empty folder and name"))
		}
		path := name
		if folder != "" && folder[len(folder)-1] != '\\' && folder[len(folder)-1] != '/' {
			path = folder + "\\" + name
		} else if folder != "" {
			path = folder + name
		}
		if save, _, ok := fs.resolvePath(m, path); ok && save {
			if !fs.writeScriptFile(m, path, data) {
				return fail(fmt.Errorf("fileops: opcode 0119: cannot write %q", normalized(path)))
			}
		}
		return runtime.StatusOK, nil
	})

	// 012D folder, a, b: MoveFileA(folder\a, folder\b) (a save file renamed;
	// nothing happens when a is missing or b is there).
	add(0x012D, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		folder, err := textArg(m, task, ins, 0)
		if err != nil {
			return fail(err)
		}
		a, err := textArg(m, task, ins, 1)
		if err != nil {
			return fail(err)
		}
		b, err := textArg(m, task, ins, 2)
		if err != nil {
			return fail(err)
		}
		if !fs.writesEnabled(m) {
			return runtime.StatusOK, nil
		}
		separated := folder == "" || endsWithFold(folder, "\\") || endsWithFold(folder, "/")
		join := func(name string) string {
			if separated {
				return folder + name
			}
			return folder + "\\" + name
		}
		fromSave, fromName, fromOK := fs.resolvePath(m, join(a))
		toSave, toName, toOK := fs.resolvePath(m, join(b))
		if fromOK && fromSave && toOK && toSave {
			_ = m.Host().MoveSaveFile(fromName, toName)
		}
		return runtime.StatusOK, nil
	})

	// 01A4 -, dll, function, arguments..., v: the engine's DLL call. A
	// dispatcher family normally owns 01A4 and delegates only
	// kernel32!CreateDirectoryA to HandleCreateDirectory; this handler is the
	// fallback when no dispatcher registered one and reports all other calls
	// as unsupported.
	add(0x01A4, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		if len(ins.Args) < 4 {
			return fail(fmt.Errorf("fileops: opcode 01A4 lacks arguments"))
		}
		if _, err := valueArg(m, task, ins, 0); err != nil {
			return fail(err)
		}
		if status, err, handled := HandleCreateDirectory(m, task, ins); handled {
			return status, err
		}
		dll, err := textArg(m, task, ins, 1)
		if err != nil {
			return fail(err)
		}
		function, err := textArg(m, task, ins, 2)
		if err != nil {
			return fail(err)
		}
		for index := 3; index < len(ins.Args)-1; index++ {
			if _, err := valueArg(m, task, ins, index); err != nil {
				return fail(err)
			}
		}
		return fail(fmt.Errorf("fileops: opcode 01A4: %s!%s is not supported",
			normalized(dll), normalized(function)))
	})

	fs.registerFlags(m, add)
	fs.registerVirtualDisc(m, add)
}

// HandleCreateDirectory recognizes kernel32!CreateDirectoryA in an op_01A4
// instruction and records the folder for the machine's path resolver. It is
// the delegation entry for a package that owns the 01A4 DLL dispatcher: that
// package keeps its own DLL functions and calls this for the kernel32 file
// call. handled is false when the instruction is not CreateDirectoryA, so the
// caller can continue with its own dispatch.
//
// The state is the same per-Machine fileState Register uses, so a folder
// recorded here is a save folder for 010E/0119/012D/00D2 and the flag-file ops
// even when Register installed no 01A4 handler of its own. After Close the
// state is gone and a recognized call becomes a no-op success.
func HandleCreateDirectory(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error, bool) {
	if m == nil || instruction == nil || instruction.Op != 0x01A4 || len(instruction.Args) < 4 {
		return runtime.StatusOK, nil, false
	}
	dll, err := textArg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusOK, nil, false
	}
	function, err := textArg(m, task, instruction, 2)
	if err != nil {
		return runtime.StatusOK, nil, false
	}
	if !strings.EqualFold(dll, "kernel32") || !strings.EqualFold(function, "CreateDirectoryA") {
		return runtime.StatusOK, nil, false
	}
	fs, live := lookupFileState(m)
	if !live {
		// Close removed the state: nothing to record, but the call is ours.
		return runtime.StatusOK, nil, true
	}
	if len(instruction.Args) < 5 {
		status, failErr := fail(fmt.Errorf("fileops: opcode 01A4: CreateDirectoryA lacks its path"))
		return status, failErr, true
	}
	address, err := valueArg(m, task, instruction, 3)
	if err != nil {
		status, failErr := fail(err)
		return status, failErr, true
	}
	path, err := m.ReadString(uint32(address))
	if err != nil {
		status, failErr := fail(err)
		return status, failErr, true
	}
	fs.folderMade(path)
	if err := storeArg(m, task, instruction, len(instruction.Args)-1, 1); err != nil {
		status, failErr := fail(err)
		return status, failErr, true
	}
	return runtime.StatusOK, nil, true
}

// fail marks a handler result as a recoverable script error. The scheduler
// reports or passes it over exactly as ScnVm's status 2.
func fail(err error) (runtime.Status, error) {
	return runtime.StatusScriptError, err
}

func valueArg(m *runtime.Machine, task *vm.Task, ins *vm.Instruction, index int) (int32, error) {
	if ins == nil {
		return 0, fmt.Errorf("fileops: missing instruction")
	}
	if index < 0 || index >= len(ins.Args) {
		return 0, fmt.Errorf("fileops: opcode %04X lacks argument %d", ins.Op, index)
	}
	return m.Value(task, ins.Args[index])
}

func storeArg(m *runtime.Machine, task *vm.Task, ins *vm.Instruction, index int, value int32) error {
	if ins == nil {
		return fmt.Errorf("fileops: missing instruction")
	}
	if index < 0 || index >= len(ins.Args) {
		return fmt.Errorf("fileops: opcode %04X lacks argument %d", ins.Op, index)
	}
	return m.Store(task, ins.Args[index], value)
}

func textArg(m *runtime.Machine, task *vm.Task, ins *vm.Instruction, index int) (string, error) {
	address, err := valueArg(m, task, ins, index)
	if err != nil {
		return "", err
	}
	return m.ReadString(uint32(address))
}

// archiveMemberExists answers 0113's per-archive question. The Host contract
// has no archive-member index, so an extending Host is used when available and
// a plain archive/loose existence check is the best remaining approximation.
func (fs *fileState) archiveMemberExists(m *runtime.Machine, archive, name string) bool {
	if sizer, ok := m.Host().(archiveMemberSizeHost); ok {
		_, found := sizer.ArchiveFileSizeIn(archive, name)
		return found
	}
	_, found := fs.scriptFileSize(m, name)
	return found
}

// iniString is ScnVm::IniString: an in-memory 0105 override first, then the
// loose settings file through the Host, parsed by section and key.
func (fs *fileState) iniString(m *runtime.Machine, file, section, key string) (string, bool) {
	if written, ok := fs.iniWritten[iniKey{fold(file), fold(section), fold(key)}]; ok {
		return written, true
	}
	raw, ok := m.Host().ReadLooseFile(file)
	if !ok {
		return "", false
	}
	text := string(raw)
	current := ""
	haveSection := false
	for start := 0; start <= len(text); {
		end := sjisFind(text, '\n', start)
		line := text[start:]
		next := len(text) + 1
		if end >= 0 {
			line = text[start:end]
			next = end + 1
		}
		start = next
		line = sjisTrim(line)
		if line != "" && line[0] == '[' && line[len(line)-1] == ']' {
			current = line[1 : len(line)-1]
			haveSection = true
			continue
		}
		equals := sjisFind(line, '=', 0)
		if equals > 0 && haveSection && equalFoldText(current, section) &&
			equalFoldText(sjisTrim(line[:equals]), key) {
			return line[equals+1:], true
		}
	}
	return "", false
}

// iniInt is ScnVm::IniInt: a sign and decimal digits after trimming, falling
// back when the key is missing.
func (fs *fileState) iniInt(m *runtime.Machine, file, section, key string, fallback int32) int32 {
	value, ok := fs.iniString(m, file, section, key)
	if !ok {
		return fallback
	}
	text := sjisTrim(value)
	at := 0
	negative := false
	if at < len(text) && (text[at] == '-' || text[at] == '+') {
		negative = text[at] == '-'
		at++
	}
	var number int64
	for at < len(text) && text[at] >= '0' && text[at] <= '9' {
		number = number*10 + int64(text[at]-'0')
		at++
	}
	if negative {
		number = -number
	}
	return int32(number)
}
