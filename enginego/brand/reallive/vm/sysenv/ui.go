package sysenv

// This file ports the data-only part of ui.rs: the requests the engine opens
// and the state the renderer draws. The dialog long operations are not here:
//
// TODO(port): navigate, SlotMenu, NameEntry, SyscomMenu and MessageBox are
// long operations that need the full VM Machine (input, memory, save slots
// and syscom dispatch). The VM package provides simplified equivalents;
// port them here once that Machine API is stable.

// RequestKind tags a Request.
type RequestKind int

const (
	RequestSyscomMenu RequestKind = iota
	// RequestSettingsDialog opens a settings dialog for a system command.
	RequestSettingsDialog
	// RequestOpenFile asks the host to open a file of the game (its manual).
	RequestOpenFile
)

// Request is something the engine should open at the next opportunity.
type Request struct {
	Kind    RequestKind
	Command int32  // SettingsDialog: the system command number
	Path    string // OpenFile: the file to open
}

func NewSyscomMenuRequest() Request { return Request{Kind: RequestSyscomMenu} }

func NewSettingsDialogRequest(command int32) Request {
	return Request{Kind: RequestSettingsDialog, Command: command}
}

func NewOpenFileRequest(path string) Request {
	return Request{Kind: RequestOpenFile, Path: path}
}

// InputBox is a text box created with CreateInput.
type InputBox struct {
	Rect       [4]int32
	FontSize   int32
	Background [3]int32
	Foreground [3]int32
	Text       string
}

// Row is one row of a dialog.
type Row struct {
	Text    string
	Enabled bool
}

// HitRect is the screen rectangle the renderer laid out for a row.
type HitRect struct {
	Row        int
	X, Y, W, H int32
}

// Overlay is what the renderer should draw for the active dialog.
type Overlay struct {
	Title    string
	Rows     []Row
	Selected int
	// Scroll is the first visible row (for scrolling lists).
	Scroll int
	// HitRects are the rows the renderer laid out.
	HitRects []HitRect
	// Editing is the text being edited, with a caret.
	Editing *string
}

// Ui is the engine's UI state: requests, the active overlay and the text
// boxes created by scripts.
type Ui struct {
	Requests     []Request
	Overlay      *Overlay
	Inputs       map[int32]InputBox
	FocusedInput *int32
}

// NewUi returns an empty UI state.
func NewUi() Ui {
	return Ui{Inputs: make(map[int32]InputBox)}
}

// Request queues a request unless it is already pending.
func (u *Ui) Request(request Request) {
	for _, pending := range u.Requests {
		if pending == request {
			return
		}
	}
	u.Requests = append(u.Requests, request)
}

// CreateInput inserts the text box a CreateInput opcode describes.
func (u *Ui) CreateInput(index int32, values []int32) {
	get := func(i int) int32 {
		if i < len(values) {
			return values[i]
		}
		return 0
	}
	if u.Inputs == nil {
		u.Inputs = make(map[int32]InputBox)
	}
	u.Inputs[index] = InputBox{
		Rect:       [4]int32{get(0), get(1), get(2), get(3)},
		FontSize:   get(4),
		Background: [3]int32{get(5), get(6), get(7)},
		Foreground: [3]int32{get(8), get(9), get(10)},
	}
}
