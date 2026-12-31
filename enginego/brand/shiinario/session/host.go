package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	runtime "kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/game"
	"kizuna/enginego/brand/shiinario/textops"
	"kizuna/enginego/core"
	"kizuna/enginego/core/textcodec"
)

// ReadFile resolves a script path through the mounted WARC index before loose
// files, matching GameData::Read's archive-first behavior.
func (s *Session) ReadFile(name string) ([]byte, bool) {
	return s.readGameFile(decodeScriptPath(name))
}

// MountArchive handles SCN 00DD/00DF. GameData preserves the script-selected
// order, so a mounted duplicate stem wins exactly as it does in OpenShiina.
func (s *Session) MountArchive(name string, mount bool) bool {
	if s.data == nil {
		return false
	}
	if !s.data.Mount(decodeScriptPath(name), mount) {
		return false
	}
	if s.media != nil {
		clear(s.media.paths)
		clear(s.media.failures)
	}
	return true
}

// ArchiveFileSize answers from the WARC directory index without reading or
// decompressing an archive member. fileops uses this for 010E/0158 and read-ahead
// probes; translated .TXT lengths still take the script-specific read path.
func (s *Session) ArchiveFileSize(name string) (int64, bool) {
	if s.data == nil {
		return 0, false
	}
	return s.data.Size(decodeScriptPath(name))
}

// ArchiveFileSizeIn reads the selected WAR's index for opcode 0113, preserving
// the archive-specific query after a script has changed mount state.
func (s *Session) ArchiveFileSizeIn(archiveName, name string) (int64, bool) {
	if s.data == nil {
		return 0, false
	}
	return s.data.SizeInArchive(decodeScriptPath(archiveName), decodeScriptPath(name))
}

// ReadLooseFile keeps paths such as RIO.INI and external movies out of archives.
func (s *Session) ReadLooseFile(name string) ([]byte, bool) {
	if s.data == nil {
		return nil, false
	}
	virtual := decodeScriptPath(name)
	path, ok := s.data.LooseFile(virtual)
	if !ok {
		return s.data.ReadEVB(virtual)
	}
	data, err := os.ReadFile(path)
	return data, err == nil
}

func (s *Session) LooseFileSize(name string) (int64, bool) {
	if s.data == nil {
		return 0, false
	}
	virtual := decodeScriptPath(name)
	path, ok := s.data.LooseFile(virtual)
	if !ok {
		return s.data.SizeEVB(virtual)
	}
	info, err := os.Stat(path)
	if err != nil {
		return 0, false
	}
	return info.Size(), true
}

func (s *Session) SaveFolder() string {
	encoded, err := textcodec.EncodeCP932(s.setup.SaveFolder)
	if err != nil {
		return s.setup.SaveFolder
	}
	return string(encoded)
}

func (s *Session) ReadSaveFile(name string) ([]byte, bool) {
	path, ok := s.savePath(name)
	if !ok {
		return nil, false
	}
	data, err := os.ReadFile(path)
	return data, err == nil
}

func (s *Session) WriteSaveFile(name string, data []byte) error {
	return s.writeSaveFile(name, func(file *os.File) error {
		_, err := file.Write(data)
		return err
	})
}

func (s *Session) writeSaveFile(name string, write func(*os.File) error) error {
	path, ok := s.savePath(name)
	if !ok {
		return errors.New("shiinario: invalid save path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".scn-save-*.tmp")
	if err != nil {
		return err
	}
	tmp := file.Name()
	committed := false
	defer func() {
		_ = file.Close()
		if !committed {
			_ = os.Remove(tmp)
		}
	}()
	if err := write(file); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		// Windows rename refuses to replace an existing file. Move the previous
		// save aside and restore it if installing the complete temp file fails.
		backup := path + ".old"
		_ = os.Remove(backup)
		if moveErr := os.Rename(path, backup); moveErr != nil {
			return err
		}
		if moveErr := os.Rename(tmp, path); moveErr != nil {
			_ = os.Rename(backup, path)
			return moveErr
		}
		_ = os.Remove(backup)
	}
	committed = true
	return nil
}

func (s *Session) DeleteSaveFile(name string) error {
	path, ok := s.savePath(name)
	if !ok {
		return errors.New("shiinario: invalid save path")
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *Session) MoveSaveFile(from, to string) bool {
	source, ok := s.savePath(from)
	if !ok {
		return false
	}
	target, ok := s.savePath(to)
	if !ok {
		return false
	}
	if _, err := os.Stat(target); err == nil || !os.IsNotExist(err) {
		return false
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return false
	}
	return os.Rename(source, target) == nil
}

func (s *Session) savePath(name string) (string, bool) {
	root := s.setup.SaveFolder
	if root == "" || name == "" || strings.ContainsRune(name, ':') {
		return "", false
	}
	name = decodeScriptPath(name)
	name = strings.ReplaceAll(name, "\\", string(filepath.Separator))
	if filepath.IsAbs(name) || filepath.VolumeName(name) != "" {
		return "", false
	}
	clean := filepath.Clean(name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.Join(root, clean), true
}

func (s *Session) MessageBox(text, caption string, kind int) int {
	// OpenShiina's player contract answers yes/OK when no message-box callback is
	// installed. DialogSink also sends the request to Flutter; a later answer
	// resumes the suspended task without blocking this C API call.
	switch kind & 0xF {
	case 3, 4: // MB_YESNOCANCEL / MB_YESNO
		return 6
	case 5: // MB_RETRYCANCEL
		return 4
	default:
		return 1
	}
}

func (s *Session) Milliseconds() uint32 {
	if s.startTime.IsZero() {
		return 0
	}
	return uint32(time.Since(s.startTime) / time.Millisecond)
}

func (s *Session) Active() bool { return s.active }

func (s *Session) MouseButtons() int { return s.buttons }

func (s *Session) MousePosition() (int, int) { return s.mouseX, s.mouseY }

func (s *Session) SetMousePosition(x, y int) {
	s.mouseX, s.mouseY = x, y
}

func (s *Session) ShowPointer(show bool) { _ = show }

func (s *Session) KeyDown(vk int) bool { return s.keys[vk] }

func (s *Session) Joystick() (runtime.Joystick, bool) { return runtime.Joystick{}, false }

func (s *Session) SetTitle(title string) { s.title = title }

func (s *Session) SetFullScreen(fullScreen bool) { s.fullScreen = fullScreen }

// ExeFileName is ScnVm::ExeFileName (ScnVm.System.cpp): the first GameMap
// executable of the opened scheme that exists loose in the game folder, else
// the first GameMap name. Scripts probe it at boot (FindResourceA reads the
// icon out of this exe, GetModuleFileNameA names it); returning false here
// made every such boot probe fail and ShiinaRio START scripts ended their
// task at the "program start error" dialog before drawing anything. The
// returned string holds CP932 bytes, like every other host string: the
// callers pass it back into ReadLooseFile/LooseFileSize, which decode CP932
// at the filesystem boundary.
func (s *Session) ExeFileName() (string, bool) {
	if s.manager == nil || s.schemeName == "" {
		return "", false
	}
	var first string
	foundFirst := false
	for _, entry := range s.manager.GameMap() {
		if entry.Title != s.schemeName || len(entry.Exe) <= 4 {
			continue
		}
		if !strings.EqualFold(entry.Exe[len(entry.Exe)-4:], ".exe") {
			continue
		}
		encoded, err := textcodec.EncodeCP932(entry.Exe)
		name := entry.Exe
		if err == nil {
			name = string(encoded)
		}
		if !foundFirst {
			first, foundFirst = name, true
		}
		if _, loose := s.LooseFileSize(name); loose {
			return name, true
		}
	}
	return first, foundFirst
}

// ExecutableCopy is the host's ExecutableCopy (GameData::ExecutableCopy): the
// copy of the game exe kept inside its archives, located by size likeness to
// the loose exe. graphicsops falls back to it when the loose read fails, and
// the file opcodes use it when a script reads its own exe back for compare.
func (s *Session) ExecutableCopy(name string) ([]byte, bool) {
	if s.data == nil {
		return nil, false
	}
	var size *int64
	if looseSize, ok := s.LooseFileSize(name); ok {
		size = &looseSize
	}
	return s.data.ExecutableCopy(size)
}

// Present retains the machine's reusable frame buffer until the next frame.
// The session lock serializes presentation and Compose through the existing C API.
func (s *Session) Present(frame runtime.Frame) { s.frame = frame }

func (s *Session) onText(runs []runtime.TextRun) {
	if len(runs) < len(s.textRuns) {
		clear(s.textRuns[len(runs):])
	}
	s.textRuns = append(s.textRuns[:0], runs...)
	if s.textLogs < 3 && len(runs) > 0 && runs[0].Text != "" {
		s.textLogs++
		text := runs[0].Text
		if len(text) > 60 {
			text = text[:60]
		}
		core.Logf("shiinario: text emitted: %q", text)
	}
}

func (s *Session) SubmitDialog(request runtime.DialogRequest) {
	core.Logf("shiinario: dialog kind=%d caption=%q text=%q", request.Kind,
		request.UTF8Caption, request.UTF8Text)
	copy := request
	if copy.UTF8Text == "" {
		copy.UTF8Text = game.DecodeCP932([]byte(copy.Text))
	}
	if copy.UTF8Caption == "" {
		copy.UTF8Caption = game.DecodeCP932([]byte(copy.Caption))
	}
	s.pendingDialog = &copy
}

// hostAdapter gives runtime callbacks their own method namespace. Session also
// implements core.Engine, whose Audio() and Text() accessors have different
// signatures; explicit forwarding avoids pretending Go supports overloading.
type hostAdapter struct{ *Session }

func (s *Session) TextFonts() *textops.Fonts { return s.fonts }

// Android's dual-width Japanese fallback may not be marked fixed-pitch.
// OpenShiina always exposes the MS Gothic alias so 006F scans terminate.
func (s *Session) FixedPitchJapaneseFaces() []string {
	name, _ := textcodec.EncodeCP932("ＭＳ ゴシック")
	return []string{string(name)}
}

func (s *Session) AddMemoryFonts(data []byte) int {
	if s.fonts == nil {
		return 0
	}
	return s.fonts.AddMemoryFonts(data)
}

func (h hostAdapter) Audio(command runtime.AudioCommand) { h.Session.onAudioCommand(command) }
func (h hostAdapter) Text(runs []runtime.TextRun)        { h.Session.onText(runs) }

var (
	_ runtime.Host       = hostAdapter{}
	_ runtime.FrameSink  = hostAdapter{}
	_ runtime.AudioSink  = hostAdapter{}
	_ runtime.VideoSink  = hostAdapter{}
	_ runtime.TextSink   = hostAdapter{}
	_ runtime.DialogSink     = hostAdapter{}
	_ runtime.ArchiveMounter = hostAdapter{}
	_ core.PromptTextSetter  = (*Session)(nil)
)
