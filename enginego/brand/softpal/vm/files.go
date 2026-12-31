package vm

import "strings"

// ParsedFileTable is the CSV view of an opened file, mirroring the reference
// ParsedFileTable: numeric tokens become table words and quoted tokens become
// 0x80000000|offset entries whose text lives in Strings.
type ParsedFileTable struct {
	Entries []int32
	Strings map[int32]string
}

// RuntimeFile is one open script file handle (category 18 file extcalls).
type RuntimeFile struct {
	Name   string
	Bytes  []byte
	Cursor int
	// TableCursor is the byte position inside the parsed table view used by
	// read_file and set_file_pointer when Table is present.
	TableCursor int
	// Table is the CSV view produced at open time.
	Table *ParsedFileTable
}

// FileSystem owns the handle table and the category-18 side state.
type FileSystem struct {
	handles []*RuntimeFile

	// AccessUpdates is the access-flag table behind update_access and
	// access_clear. Native mutates packed bits in PAL task data instead.
	AccessUpdates map[string]int32
	// WorkProcessAttached mirrors the native work-process latch set by
	// attach_work_process / work_process_value and cleared by detach.
	WorkProcessAttached bool
	// SystemINI stores the settings changed by this script session.
	SystemINI map[string]map[string]string
	// CheckpointID is the last process_checkpoint_set id.
	CheckpointID int32
	// LastProcess is the point id stored by set_last_process.
	LastProcess int32
	// AppExecTarget is the last path app_exec asked the host to launch. The
	// VM never launches host programs itself.
	AppExecTarget string
}

func newFileSystem() FileSystem {
	return FileSystem{
		AccessUpdates: make(map[string]int32),
		SystemINI:     make(map[string]map[string]string),
	}
}

// insert stores file in the first free slot and returns its 1-based handle,
// matching insert_file_handle.
func (f *FileSystem) insert(file *RuntimeFile) int32 {
	for i, slot := range f.handles {
		if slot == nil {
			f.handles[i] = file
			return int32(i + 1)
		}
	}
	f.handles = append(f.handles, file)
	return int32(len(f.handles))
}

// get returns the file behind a 1-based handle, or nil.
func (f *FileSystem) get(handle int32) *RuntimeFile {
	if handle <= 0 || int(handle) > len(f.handles) {
		return nil
	}
	return f.handles[handle-1]
}

// close releases a handle slot.
func (f *FileSystem) close(handle int32) {
	if handle > 0 && int(handle) <= len(f.handles) {
		f.handles[handle-1] = nil
	}
}

// iniGet reads the SYSTEM.INI shadow (section/key are case-insensitive).
func (f *FileSystem) iniGet(section, key string) (string, bool) {
	values, ok := f.SystemINI[strings.ToLower(section)]
	if !ok {
		return "", false
	}
	value, ok := values[strings.ToLower(key)]
	return value, ok
}

// iniSet writes the SYSTEM.INI shadow.
func (f *FileSystem) iniSet(section, key, value string) {
	section = strings.ToLower(section)
	if f.SystemINI[section] == nil {
		f.SystemINI[section] = make(map[string]string)
	}
	f.SystemINI[section][strings.ToLower(key)] = value
}

// dispatchFileExt handles category 18. Implemented in file_ext.go.
func (m *Machine) dispatchFileExt(index uint16, a *Assets) (Outcome, bool) {
	return m.fileExt(index, a)
}
