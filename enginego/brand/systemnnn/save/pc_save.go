package save

// PC story-save container, ported from platform/scene/src/pc_save.{hpp,cpp}.
//
// A PC save is a sequence of blocks, each starting with a 32-byte header:
//
//	+0  uint32 total block size (including the header)
//	+4  uint32 block code (0 = FILE, 1 = INFO, 2 = GAMESTATUS, ...)
//	+8  uint32 unused
//	+12 uint32 unused
//	+16 16-byte NUL-padded ASCII name
//
// Block 0 must be the file header (code 0, size 32, name "SAVEDATA" by
// default). All integers are little-endian. Strings keep their original
// (usually CP932) bytes; no encoding conversion happens here.

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"strings"

	"kizuna/enginego/brand/systemnnn/script"
)

const (
	// PCMaxSaveBytes is the hard cap on a PC save file (16 MiB).
	PCMaxSaveBytes = 16 * 1024 * 1024
	// PCHeaderSize is the common block header size.
	PCHeaderSize = 32
	// PCMaxExtensionPayload is the largest EXT payload a block can carry.
	PCMaxExtensionPayload = PCMaxSaveBytes - PCHeaderSize
	// PCEffectSize is the per-layer EFFECT record size.
	PCEffectSize = 1024
	// PCFilenameSize is the per-layer EFFECTFILENAME record size.
	PCFilenameSize = 256
	// PCClassicLayerCount is the original 16-layer save layout.
	PCClassicLayerCount = 16
	// PCLayerCount is the expanded 32-layer save layout.
	PCLayerCount = 32
	// PCLegacyVMCount is the VM slot count of a 5024-byte GAMESTATUS.
	PCLegacyVMCount = 3
	// PCVMCount is the VM slot count of larger GAMESTATUS blocks.
	PCVMCount = 4
	// PCMessageLimit is the number of MESSAGE rows.
	PCMessageLimit = 64
	// PCLegacyMessageWidth is the narrowest MESSAGE row.
	PCLegacyMessageWidth = 128
	// PCClassicMessageWidth is the original MESSAGE row width.
	PCClassicMessageWidth = 256
	// PCExpandedMessageWidth is the current MESSAGE row width.
	PCExpandedMessageWidth = 1024
	// PCLogLimit is the backlog ring size.
	PCLogLimit = 256
	// PCMinLegacyExtensionCode is the lowest block code EXT may occupy.
	PCMinLegacyExtensionCode = 8
	// PCLegacyExtensionCode is the historical EXT1 code.
	PCLegacyExtensionCode = 9
	// PCFirstExtensionCode is the current EXT1 code.
	PCFirstExtensionCode = 100
	// PCMaxExtensions caps EXT blocks per file.
	PCMaxExtensions = 256
	// PCStatus byte extents seen across game generations.
	PCLegacyStatusBytes  = 5024
	PCClassicStatusBytes = 7088
	PCPreviewStatusBytes = 8112
	// PCOkikaeCount/PCOkikaeWidth describe the OKIKAE replacement table.
	PCOkikaeCount = 100
	PCOkikaeWidth = 64
	// PCOmakeParentCount/PCOmakeSlots describe the OMAKECLASS word array.
	PCOmakeParentCount = 100
	PCOmakeSlots       = 32
)

const (
	pcPrintMode  = 10
	pcSelectMode = 9
	pcMaxBlocks  = 8 + 3 + PCMaxExtensions + 32
	// The PC thumbnail is a raw 32-bit screen dump, capped at 4 Mi pixels.
	pcMaxThumbnailPixels = 4 * 1024 * 1024
)

// Byte is a raw game byte. Word and Value come from the shared script word
// types; they are aliases, so values interchange freely.
type (
	Byte  = uint8
	Word  = script.Word
	Value = script.Value
)

// CutinWords is the CUTIN payload: message_limit * 4 signed words.
type CutinWords [PCMessageLimit * 4]int32

// OmakeWords is the OMAKECLASS payload: 100 parents * 32 slots.
type OmakeWords [PCOmakeParentCount * PCOmakeSlots]int32

// PCHeader is one block header.
type PCHeader struct {
	Size, Code, Dummy1, Dummy2 uint32
	Name                       string
}

// PCInfo is the INFO block payload.
type PCInfo struct {
	DataCount, Version, ExtensionCount int
	HasOmake, HasCutin, HasLog         bool
}

// PCDateTime is the wall clock recorded in GAMESTATUS.
type PCDateTime struct {
	Year, Month, Day, Weekday         int
	Hour, Minute, Second, Millisecond int
}

// PCVMSlot is one script VM position. CallStack positions 253 and 254 carry
// the SCRIPT and COMMAND call-table indices.
type PCVMSlot struct {
	ScriptNumber, PC, StackPointer int
	CallStack                      [255]int32
}

// PCStatus is the GAMESTATUS payload (a standalone block inside chart node
// files, or block 2 inside a story save).
type PCStatus struct {
	SavedAt                                     PCDateTime
	GameMonth, GameDay, GameHour, GameWeekday   int
	GameMode, SaveCount, AdjustVersion, RunMode int
	VM                                          [PCVMCount]PCVMSlot
	LastMessageID, MessageCount                 int
	MessageSubMode, MessageSerial               int
	LastSelectID, SelectCount                   int
	SelectAddCount, SelectSerial                int
	SelectTimeLimit, AutoSelect                 int
	SelectTimeCount, SpecialFlag                int
	BGMNumber, BGMPlays, BGMVolume              int // PC BGM number is zero-based.
	BGMParams                                   [4]int32
	VoiceExistCount                             [4]uint8
	WindowNumber, CursorNumber                  int
	MouseNumber, FontType                       int
	WindowVisible                               bool
	FrameMS, Remaining                          int
	LastHeroine, RenameLayer                    int
	LayerOff                                    uint32
	// The legacy 16-layer layout uses signed shorts. In a 32-layer game the
	// low and high signed bytes address layers 0..15 and 16..31.
	LayerVariables                       [16]uint16
	ConfigMask, SkipFilm                 int
	AutoMessage, CannotClick, CannotSkip int
	LoopSound                            [8][16]int32
	LoopVoice                            [8][16]int32
	LoopVoiceNames                       [8]string
	MiniComment, Surname, GivenName      string
	ScriptFilename                       string
	GUID                                 [16]uint8
	LargeCommentFlag                     int
	LargeComments                        [4]string
	LogMessages                          [4]string
}

// PCRect is the original Windows RECT storage. Effects normally treat
// right/bottom as size.
type PCRect struct {
	Left, Top, Right, Bottom int
}

// PCEffect is one EFFECT record.
type PCEffect struct {
	Flag, Picture, Command     int
	Src, Dst, SrcFrom, DstFrom PCRect
	SrcTo, DstTo               PCRect
	Count, CountMax            int
	Parameters                 [224]int32
	NotTransparent             bool
	PreviousEffect, Padding    int
}

// PCThumbnail is the MINICG payload: raw PC 32-bit screen colors.
type PCThumbnail struct {
	Width, Height int
	Pixels        []uint32
}

// PCLogEntry is one backlog row. Voices beyond the file's voice count stay
// empty.
type PCLogEntry struct {
	Text   string
	Color  uint32
	Voices [8]string
}

// PCLogLayout selects the old single-voice backlog or the multi-voice one.
type PCLogLayout int

const (
	PCLogLayoutLegacy PCLogLayout = iota
	PCLogLayoutMultiVoice
)

// PCLog is the LOG block.
type PCLog struct {
	Layout                        PCLogLayout
	Next, Count, VoiceCount, Tail int
	Entries                       []PCLogEntry // Chronological, excluding unused ring slots.
}

// PCUnsupportedBlock keeps an unknown block opaque so a save can be inspected
// without silently losing data. Payload excludes the common header.
type PCUnsupportedBlock struct {
	Header  PCHeader
	Payload []byte
}

// PCSave is a fully parsed PC story save.
type PCSave struct {
	Header            PCHeader
	Info              PCInfo
	Status            PCStatus
	Thumbnail         PCThumbnail
	Vars              []int32
	LayerRecords      int
	MessageWidth      int
	StatusBytes       int
	ExtensionCodeBase uint32
	Effects           [PCLayerCount]PCEffect
	Filenames         [PCLayerCount]string
	Messages          [PCMessageLimit]string
	Log               *PCLog
	Cutin             *CutinWords
	Omake             *OmakeWords
	Extensions        [][]byte
	UnsupportedBlocks []PCUnsupportedBlock
}

// SupportedPCStatusSize reports whether size is a known GAMESTATUS extent.
func SupportedPCStatusSize(size int) bool {
	return size == PCLegacyStatusBytes || size == PCClassicStatusBytes || size == PCPreviewStatusBytes
}

// MessageWidthFromBlockSize maps a complete MESSAGE block size to its row
// width, or ok=false for an unknown layout.
func MessageWidthFromBlockSize(size int) (width int, ok bool) {
	switch size {
	case PCHeaderSize + PCMessageLimit*PCLegacyMessageWidth:
		return PCLegacyMessageWidth, true
	case PCHeaderSize + PCMessageLimit*PCClassicMessageWidth:
		return PCClassicMessageWidth, true
	case PCHeaderSize + PCMessageLimit*PCExpandedMessageWidth:
		return PCExpandedMessageWidth, true
	default:
		return 0, false
	}
}

// pcInvalid builds the reference-style error. Every failure is returned, never
// panicked, and callers must discard the partial result.
func pcInvalid(reason string) error {
	return fmt.Errorf("PC save: %s", reason)
}

// pcView is a bounded read cursor over one block. It mirrors the reference
// View: every accessor is bounds-checked and the first failure is sticky, so
// the rest of a linear parser can run without panicking.
type pcView struct {
	data []byte
	err  error
}

func newPCView(data []byte) *pcView { return &pcView{data: data} }

func (v *pcView) fail(reason string) {
	if v.err == nil {
		v.err = pcInvalid(reason)
	}
}

// Err reports the first bounds or validation failure.
func (v *pcView) Err() error { return v.err }

// Size is the view's byte length.
func (v *pcView) Size() int { return len(v.data) }

func (v *pcView) at(offset, length int) []byte {
	if v.err != nil {
		return nil
	}
	if offset < 0 || length < 0 || offset > len(v.data) || length > len(v.data)-offset {
		v.fail("field exceeds block")
		return nil
	}
	return v.data[offset : offset+length]
}

func (v *pcView) u32(offset int) uint32 {
	field := v.at(offset, 4)
	if len(field) < 4 {
		return 0
	}
	return binary.LittleEndian.Uint32(field)
}

func (v *pcView) i32(offset int) int32 {
	word := v.u32(offset)
	// The reference avoids signed overflow with -1-int32(~word); Go's
	// uint32 -> int32 conversion is the same two's-complement reinterpretation.
	return int32(word)
}

func (v *pcView) u16(offset int) uint16 {
	field := v.at(offset, 2)
	if len(field) < 2 {
		return 0
	}
	return binary.LittleEndian.Uint16(field)
}

func (v *pcView) words(offset int, result []int32) {
	for i := range result {
		result[i] = v.i32(offset)
		offset += 4
	}
}

// text reads a fixed-width string. A missing terminator is an error only when
// required; optional rows (inactive messages, preview fields) yield "".
func (v *pcView) text(offset, width int, required bool) string {
	field := v.at(offset, width)
	if field == nil {
		return ""
	}
	if end := bytes.IndexByte(field, 0); end >= 0 {
		return string(field[:end])
	}
	if required {
		v.fail("unterminated fixed-width string")
	}
	return ""
}

// pcOutput is an append-only block writer with the same sticky error model.
type pcOutput struct {
	bytes []byte
	err   error
}

func (o *pcOutput) fail(reason string) {
	if o.err == nil {
		o.err = pcInvalid(reason)
	}
}

// block reserves length zero-filled bytes, writes the common header and
// returns a bounded writer for the payload.
func (o *pcOutput) block(length int, code uint32, name string) *pcOutputBlock {
	offset := len(o.bytes)
	if o.err == nil && (length < PCHeaderSize || length > PCMaxSaveBytes-offset) {
		o.fail("output block exceeds capacity")
	}
	if o.err != nil {
		return &pcOutputBlock{out: o}
	}
	// The reference resizes with value-initialization; appending zeros keeps
	// the same effect even when the backing array is reused.
	o.bytes = append(o.bytes, make([]byte, length)...)
	block := &pcOutputBlock{out: o, offset: offset, length: length}
	block.u32(0, uint32(length))
	block.u32(4, code)
	block.text(16, 16, name)
	return block
}

type pcOutputBlock struct {
	out            *pcOutput
	offset, length int
}

func (b *pcOutputBlock) field(at, length int) []byte {
	if b.out.err != nil {
		return nil
	}
	if at < 0 || length < 0 || at > b.length || length > b.length-at {
		b.out.fail("output field exceeds block")
		return nil
	}
	return b.out.bytes[b.offset+at : b.offset+at+length]
}

func (b *pcOutputBlock) u32(at int, value uint32) {
	field := b.field(at, 4)
	if len(field) < 4 {
		return
	}
	binary.LittleEndian.PutUint32(field, value)
}

func (b *pcOutputBlock) i32(at int, value int32) { b.u32(at, uint32(value)) }

func (b *pcOutputBlock) u16(at int, value uint16) {
	field := b.field(at, 2)
	if len(field) < 2 {
		return
	}
	binary.LittleEndian.PutUint16(field, value)
}

func (b *pcOutputBlock) text(at, width int, value string) {
	if len(value) >= width || strings.IndexByte(value, 0) >= 0 {
		b.out.fail("output string does not fit")
		return
	}
	if value == "" {
		return
	}
	copy(b.field(at, width), value)
}

func (b *pcOutputBlock) raw(at int, value []byte) {
	copy(b.field(at, len(value)), value)
}

func (b *pcOutputBlock) words(at int, values []int32) {
	for _, value := range values {
		b.i32(at, value)
		at += 4
	}
}

func (b *pcOutputBlock) rect(at int, value PCRect) {
	b.words(at, []int32{int32(value.Left), int32(value.Top), int32(value.Right), int32(value.Bottom)})
}

func readPCHeader(v *pcView) PCHeader {
	return PCHeader{
		Size: v.u32(0), Code: v.u32(4), Dummy1: v.u32(8), Dummy2: v.u32(12),
		Name: v.text(16, 16, true),
	}
}

// sjisLead reports a CP932 lead byte. Trail bytes can equal '/', '\' or other
// ASCII separators, so path checks must walk pairs.
func sjisLead(c byte) bool {
	return (c >= 0x81 && c <= 0x9f) || (c >= 0xe0 && c <= 0xfc)
}

func safeComponent(part string) bool {
	return part != "" && part[len(part)-1] != '.' && part[len(part)-1] != ' '
}

// safeResource validates a relative CP932 resource path. A backslash can be
// part of a two-byte character, so separators are recognized only outside
// those pairs.
func safeResource(name string) bool {
	start := 0
	for i := 0; i < len(name); i++ {
		c := name[i]
		if sjisLead(c) {
			i++
			if i >= len(name) {
				return false
			}
			trail := name[i]
			if trail < 0x40 || trail == 0x7f || trail > 0xfc {
				return false
			}
		} else if c == '/' || c == '\\' {
			if !safeComponent(name[start:i]) {
				return false
			}
			start = i + 1
		} else if c < 0x20 || c == 0x7f || c == ':' || c == '*' || c == '?' ||
			c == '"' || c == '<' || c == '>' || c == '|' {
			return false
		}
	}
	return safeComponent(name[start:])
}

func pcResource(v *pcView, offset, width int, active bool) string {
	name := v.text(offset, width, active)
	if name != "" && !safeResource(name) {
		if active {
			v.fail("invalid active resource name")
		}
		name = ""
	}
	return name
}

func readPCInfo(v *pcView) PCInfo {
	var info PCInfo
	if v.Size() != 64 {
		v.fail("unsupported INFO layout")
		return info
	}
	info.DataCount = int(v.i32(32))
	info.Version = int(v.i32(36))
	info.ExtensionCount = int(v.i32(40))
	omake := v.u32(44)
	cutin := v.u32(48)
	log := v.u32(52)
	if info.DataCount < 8 || info.DataCount > pcMaxBlocks ||
		info.Version < 0 || info.Version > 0xffffff ||
		info.ExtensionCount < 0 || info.ExtensionCount > PCMaxExtensions ||
		omake > 1 || cutin > 1 || log > 1 {
		v.fail("invalid INFO values")
		return info
	}
	info.HasOmake = omake != 0
	info.HasCutin = cutin != 0
	info.HasLog = log != 0
	return info
}

func readPCVMSlots(v *pcView, status *PCStatus) {
	slotCount := PCVMCount
	if v.Size() == PCLegacyStatusBytes {
		slotCount = PCLegacyVMCount
	}
	scriptFields := [PCVMCount]int{100, 104, 108, 124}
	for i := 0; i < slotCount; i++ {
		slot := &status.VM[i]
		slot.ScriptNumber = int(v.i32(scriptFields[i]))
		slot.PC = int(v.i32(1888 + i*4))
		stack := 1952 + i*1024
		slot.StackPointer = int(v.i32(stack))
		v.words(stack+4, slot.CallStack[:])
		if i > status.RunMode {
			continue
		}
		if slot.PC < 0 || (i != 0 && slot.ScriptNumber < 0) ||
			slot.StackPointer < 0 || slot.StackPointer >= 250 {
			v.fail("invalid active VM slot")
			return
		}
		for _, entry := range slot.CallStack[:slot.StackPointer] {
			if entry < 0 {
				v.fail("invalid active return stack")
				return
			}
		}
		if status.AdjustVersion == 1 && i < status.RunMode && slot.CallStack[253] < 0 {
			v.fail("invalid parent script call index")
			return
		}
	}
}

func readPCStatus(v *pcView) PCStatus {
	var status PCStatus
	if !SupportedPCStatusSize(v.Size()) {
		v.fail("unsupported GAMESTATUS layout")
		return status
	}
	slotCount := PCVMCount
	if v.Size() == PCLegacyStatusBytes {
		slotCount = PCLegacyVMCount
	}
	status.SavedAt = PCDateTime{
		Year: int(v.i32(32)), Month: int(v.i32(36)), Day: int(v.i32(40)), Weekday: int(v.i32(44)),
		Hour: int(v.i32(48)), Minute: int(v.i32(52)), Second: int(v.i32(56)), Millisecond: int(v.i32(60)),
	}
	status.GameMonth = int(v.i32(64))
	status.GameDay = int(v.i32(68))
	status.GameHour = int(v.i32(72))
	status.GameWeekday = int(v.i32(76))
	status.GameMode = int(v.i32(80))
	status.SaveCount = int(v.i32(84))
	status.AdjustVersion = int(v.i32(88))
	status.RunMode = int(v.i32(96))
	if status.GameMode < 0 || status.GameMode > 255 || status.AdjustVersion < 0 || status.AdjustVersion > 1 ||
		status.RunMode < 0 || status.RunMode >= slotCount {
		v.fail("unsupported PC save mode or script layout")
		return status
	}
	readPCVMSlots(v, &status)
	status.LastMessageID = int(v.i32(112))
	status.MessageCount = int(v.i32(116))
	status.MessageSubMode = int(v.i32(120))
	status.MessageSerial = int(v.i32(204))
	status.LastSelectID = int(v.i32(128))
	status.SelectCount = int(v.i32(132))
	status.SelectAddCount = int(v.i32(136))
	status.SelectSerial = int(v.i32(140))
	if status.GameMode == pcPrintMode &&
		(status.MessageCount < 0 || status.MessageCount > PCMessageLimit) {
		v.fail("invalid message count")
		return status
	}
	if status.GameMode == pcSelectMode &&
		(status.SelectCount < 0 || status.SelectCount > PCMessageLimit ||
			status.SelectAddCount < 0 || status.SelectAddCount > status.SelectCount) {
		v.fail("invalid selection message count")
		return status
	}
	status.BGMNumber = int(v.i32(144))
	status.BGMPlays = int(v.i32(148))
	status.BGMVolume = int(v.i32(152))
	if status.BGMNumber < -1 {
		v.fail("invalid BGM number")
		return status
	}
	if counts := v.at(156, len(status.VoiceExistCount)); counts != nil {
		copy(status.VoiceExistCount[:], counts)
	}
	v.words(160, status.BGMParams[:])
	status.WindowVisible = v.i32(176) != 0
	status.FrameMS = int(v.i32(180))
	status.Remaining = int(v.i32(184))
	status.LastHeroine = int(v.i32(188))
	status.LayerOff = v.u32(192)
	status.FontType = int(v.i32(196))
	status.RenameLayer = int(v.i32(200))
	for i := range status.LoopSound {
		sound := &status.LoopSound[i]
		v.words(208+i*64, sound[:])
		if sound[0] != 0 && sound[1] < 0 {
			v.fail("invalid active looping sound number")
			return status
		}
	}
	status.WindowNumber = int(v.i32(720))
	status.CursorNumber = int(v.i32(724))
	status.MouseNumber = int(v.i32(728))
	for i := range status.LoopVoice {
		voice := &status.LoopVoice[i]
		v.words(736+i*64, voice[:])
		active := i < len(status.VoiceExistCount) && (voice[0] != 0 || status.VoiceExistCount[i] != 0)
		// The PC records failed VOICE requests too, including an explicitly
		// empty name.
		status.LoopVoiceNames[i] = pcResource(v, 1248+i*64, 64, active)
	}
	status.MiniComment = v.text(1760, 32, true)
	status.Surname = v.text(1792, 16, true)
	status.GivenName = v.text(1808, 16, true)
	status.ScriptFilename = v.text(1824, 16, false)
	if guid := v.at(1840, len(status.GUID)); guid != nil {
		copy(status.GUID[:], guid)
	}
	for i := range status.LayerVariables {
		status.LayerVariables[i] = v.u16(1856 + i*2)
	}
	status.ConfigMask = int(v.i32(1904))
	status.SkipFilm = int(v.i32(1908))
	status.SelectTimeLimit = int(v.i32(1920))
	status.AutoSelect = int(v.i32(1924))
	status.SelectTimeCount = int(v.i32(1928))
	status.SpecialFlag = int(v.i32(1932))
	status.AutoMessage = int(v.i32(1936))
	status.CannotClick = int(v.i32(1940))
	status.CannotSkip = int(v.i32(1944))
	if v.Size() >= PCClassicStatusBytes {
		status.LargeCommentFlag = int(v.i32(6048))
		for i := range status.LargeComments {
			status.LargeComments[i] = v.text(6064+i*256, 256, status.LargeCommentFlag != 0)
		}
	}
	if v.Size() == PCPreviewStatusBytes {
		// Old saves predate this preview text. The current PC writer copies
		// its active rows without explicitly writing a terminator.
		for i := range status.LogMessages {
			status.LogMessages[i] = v.text(PCClassicStatusBytes+i*256, 256, false)
		}
	}
	return status
}

func appendPCStatus(out *pcOutput, status *PCStatus, statusBytes int) {
	if !SupportedPCStatusSize(statusBytes) {
		out.fail("unsupported GAMESTATUS layout")
		return
	}
	slotCount := PCVMCount
	if statusBytes == PCLegacyStatusBytes {
		slotCount = PCLegacyVMCount
		if status.RunMode < 0 || status.RunMode >= PCLegacyVMCount {
			out.fail("active VM slot exceeds legacy GAMESTATUS layout")
			return
		}
		fourth := status.VM[PCLegacyVMCount]
		if fourth.ScriptNumber != 0 || fourth.PC != 0 || fourth.StackPointer != 0 {
			out.fail("fourth VM slot exceeds legacy GAMESTATUS layout")
			return
		}
	}
	state := out.block(statusBytes, 2, "GAMESTATUS")
	time := status.SavedAt
	state.words(32, []int32{int32(time.Year), int32(time.Month), int32(time.Day), int32(time.Weekday),
		int32(time.Hour), int32(time.Minute), int32(time.Second), int32(time.Millisecond)})
	state.words(64, []int32{int32(status.GameMonth), int32(status.GameDay), int32(status.GameHour),
		int32(status.GameWeekday), int32(status.GameMode), int32(status.SaveCount), int32(status.AdjustVersion), 0,
		int32(status.RunMode)})
	state.words(112, []int32{int32(status.LastMessageID), int32(status.MessageCount), int32(status.MessageSubMode)})
	state.words(128, []int32{int32(status.LastSelectID), int32(status.SelectCount), int32(status.SelectAddCount),
		int32(status.SelectSerial), int32(status.BGMNumber), int32(status.BGMPlays), int32(status.BGMVolume)})
	var voice uint32
	for i := range status.VoiceExistCount {
		voice |= uint32(status.VoiceExistCount[i]) << (8 * uint(i))
	}
	state.u32(156, voice)
	state.words(160, status.BGMParams[:])
	visible := int32(0)
	if status.WindowVisible {
		visible = 1
	}
	state.words(176, []int32{visible, int32(status.FrameMS), int32(status.Remaining), int32(status.LastHeroine)})
	state.u32(192, status.LayerOff)
	state.words(196, []int32{int32(status.FontType), int32(status.RenameLayer), int32(status.MessageSerial)})
	for i := range status.LoopSound {
		state.words(208+i*64, status.LoopSound[i][:])
	}
	state.words(720, []int32{int32(status.WindowNumber), int32(status.CursorNumber), int32(status.MouseNumber)})
	for i := range status.LoopVoice {
		state.words(736+i*64, status.LoopVoice[i][:])
		state.text(1248+i*64, 64, status.LoopVoiceNames[i])
	}
	state.text(1760, 32, status.MiniComment)
	state.text(1792, 16, status.Surname)
	state.text(1808, 16, status.GivenName)
	state.text(1824, 16, status.ScriptFilename)
	for i := range status.LayerVariables {
		state.u16(1856+i*2, status.LayerVariables[i])
	}
	state.words(1904, []int32{int32(status.ConfigMask), int32(status.SkipFilm), 0, 0,
		int32(status.SelectTimeLimit), int32(status.AutoSelect), int32(status.SelectTimeCount),
		int32(status.SpecialFlag), int32(status.AutoMessage), int32(status.CannotClick), int32(status.CannotSkip)})
	scriptFields := [PCVMCount]int{100, 104, 108, 124}
	for i := 0; i < slotCount; i++ {
		slot := &status.VM[i]
		state.i32(scriptFields[i], int32(slot.ScriptNumber))
		state.i32(1888+i*4, int32(slot.PC))
		state.i32(1952+i*1024, int32(slot.StackPointer))
		state.words(1956+i*1024, slot.CallStack[:])
	}
	if statusBytes >= PCClassicStatusBytes {
		state.i32(6048, int32(status.LargeCommentFlag))
		for i := range status.LargeComments {
			state.text(6064+i*256, 256, status.LargeComments[i])
		}
	}
	if statusBytes == PCPreviewStatusBytes {
		state.raw(1840, status.GUID[:])
		for i := range status.LogMessages {
			state.text(PCClassicStatusBytes+i*256, 256, status.LogMessages[i])
		}
	}
}

// ParsePCStatusBlock reads a standalone GAMESTATUS block (used by chart node
// checkpoints). Both original widths and the current 8112-byte layout are
// accepted.
func ParsePCStatusBlock(data []byte) (*PCStatus, error) {
	if !SupportedPCStatusSize(len(data)) {
		return nil, pcInvalid("unsupported GAMESTATUS layout")
	}
	v := newPCView(data)
	header := readPCHeader(v)
	if v.Err() != nil {
		return nil, v.Err()
	}
	if int(header.Size) != len(data) || header.Code != 2 || header.Name != "GAMESTATUS" {
		return nil, pcInvalid("invalid standalone GAMESTATUS header")
	}
	status := readPCStatus(v)
	if v.Err() != nil {
		return nil, v.Err()
	}
	return &status, nil
}

// WritePCStatusBlock serializes status at the requested width (default in
// callers is the current 8112-byte preview layout). The result is re-read
// before being returned so an inconsistent status can never escape.
func WritePCStatusBlock(status *PCStatus, statusBytes int) ([]byte, error) {
	if status == nil {
		return nil, pcInvalid("nil GAMESTATUS")
	}
	if !SupportedPCStatusSize(statusBytes) {
		return nil, pcInvalid("unsupported GAMESTATUS layout")
	}
	var out pcOutput
	appendPCStatus(&out, status, statusBytes)
	if out.err != nil {
		return nil, out.err
	}
	v := newPCView(out.bytes)
	_ = readPCStatus(v)
	if v.Err() != nil {
		return nil, v.Err()
	}
	return out.bytes, nil
}

func readPCThumbnail(v *pcView) PCThumbnail {
	const pixelsOffset = 48
	var image PCThumbnail
	image.Width = int(v.i32(32))
	image.Height = int(v.i32(36))
	if image.Width < 1 || image.Width > 4096 || image.Height < 1 || image.Height > 4096 ||
		uint64(image.Width)*uint64(image.Height) > pcMaxThumbnailPixels {
		v.fail("invalid thumbnail dimensions")
		return image
	}
	count := image.Width * image.Height
	if v.Size() != pixelsOffset+count*4 {
		v.fail("thumbnail extent does not match dimensions")
		return image
	}
	image.Pixels = make([]uint32, count)
	for i := range image.Pixels {
		image.Pixels[i] = v.u32(pixelsOffset + i*4)
	}
	return image
}

func readPCRect(v *pcView, offset int) PCRect {
	return PCRect{Left: int(v.i32(offset)), Top: int(v.i32(offset + 4)),
		Right: int(v.i32(offset + 8)), Bottom: int(v.i32(offset + 12))}
}

func readPCEffects(effects, filenames *pcView, save *PCSave) {
	count := PCLayerCount
	if effects.Size() == PCHeaderSize+PCClassicLayerCount*PCEffectSize {
		count = PCClassicLayerCount
	}
	if effects.Size() != PCHeaderSize+count*PCEffectSize ||
		filenames.Size() != PCHeaderSize+count*PCFilenameSize {
		effects.fail("unsupported effect or filename layout")
		return
	}
	save.LayerRecords = count
	for i := 0; i < count; i++ {
		base := PCHeaderSize + i*PCEffectSize
		effect := &save.Effects[i]
		effect.Flag = int(effects.i32(base))
		effect.Picture = int(effects.i32(base + 4))
		effect.Command = int(effects.i32(base + 8))
		effect.Src = readPCRect(effects, base+12)
		effect.Dst = readPCRect(effects, base+28)
		effect.SrcFrom = readPCRect(effects, base+44)
		effect.DstFrom = readPCRect(effects, base+60)
		effect.SrcTo = readPCRect(effects, base+76)
		effect.DstTo = readPCRect(effects, base+92)
		effect.Count = int(effects.i32(base + 108))
		effect.CountMax = int(effects.i32(base + 112))
		effects.words(base+116, effect.Parameters[:])
		effect.NotTransparent = effects.i32(base+1012) != 0
		effect.PreviousEffect = int(effects.i32(base + 1016))
		effect.Padding = int(effects.i32(base + 1020))
		save.Filenames[i] = pcResource(filenames, PCHeaderSize+i*PCFilenameSize, PCFilenameSize, effect.Flag != 0)
	}
}

func readPCLog(v *pcView) PCLog {
	const (
		rowWidth      = 1024
		voiceWidth    = 16
		legacyPrefix  = PCHeaderSize + 32
		currentPrefix = PCHeaderSize + 40
	)
	textBytes := PCLogLimit * rowWidth
	colorBytes := PCLogLimit * 4
	voiceBytes := PCLogLimit * voiceWidth
	var prefix, maxVoices int
	if v.Size() == legacyPrefix+colorBytes+textBytes+voiceBytes {
		prefix, maxVoices = legacyPrefix, 1
	} else if v.Size() == currentPrefix+colorBytes+textBytes+voiceBytes*8 {
		prefix, maxVoices = currentPrefix, 8
	} else {
		v.fail("unsupported LOG layout")
		return PCLog{}
	}
	log := PCLog{Layout: PCLogLayoutMultiVoice}
	if maxVoices == 1 {
		log.Layout = PCLogLayoutLegacy
	}
	log.Next = int(v.i32(32))
	log.Count = int(v.i32(36))
	log.VoiceCount = int(v.i32(40))
	log.Tail = int(v.i32(44))
	if log.Next < 0 || log.Next >= PCLogLimit ||
		log.Count < 0 || log.Count > PCLogLimit ||
		log.VoiceCount < 0 || log.VoiceCount > maxVoices {
		v.fail("invalid backlog ring position or voice count")
		return log
	}
	if log.VoiceCount < 1 {
		log.VoiceCount = 1
	}
	log.Entries = make([]PCLogEntry, 0, log.Count)
	first := (log.Next + PCLogLimit - log.Count) % PCLogLimit
	textOffset := prefix + colorBytes
	voiceOffset := textOffset + textBytes
	for i := 0; i < log.Count; i++ {
		slot := (first + i) % PCLogLimit
		entry := PCLogEntry{Color: v.u32(prefix + slot*4)}
		entry.Text = v.text(textOffset+slot*rowWidth, rowWidth, true)
		for channel := 0; channel < log.VoiceCount; channel++ {
			entry.Voices[channel] = pcResource(v, voiceOffset+(slot*log.VoiceCount+channel)*voiceWidth, voiceWidth, true)
		}
		log.Entries = append(log.Entries, entry)
	}
	return log
}

// ParsePCSave parses a story save. expectedHeader is matched against the
// 16-byte block-0 name (truncated to 15 bytes like the reference). All block
// extents, counts and payload sizes are checked before use; a malformed file
// returns an error and no partial PCSave.
func ParsePCSave(data []byte, expectedHeader string) (*PCSave, error) {
	if len(data) < PCHeaderSize || len(data) > PCMaxSaveBytes {
		return nil, pcInvalid("invalid file size")
	}
	blocks := make(map[uint32]*pcBlock)
	var codes []uint32
	for offset := 0; offset < len(data); {
		remaining := data[offset:]
		view := newPCView(remaining)
		header := readPCHeader(view)
		if view.Err() != nil {
			return nil, view.Err()
		}
		if header.Size < PCHeaderSize || int(header.Size) > len(remaining) {
			return nil, pcInvalid("invalid block extent")
		}
		if offset == 0 {
			expected := expectedHeader
			if len(expected) > 15 {
				expected = expected[:15]
			}
			if header.Code != 0 || header.Size != PCHeaderSize || expectedHeader == "" || header.Name != expected {
				return nil, pcInvalid("wrong save header")
			}
		}
		if len(blocks) >= pcMaxBlocks {
			return nil, pcInvalid("too many blocks")
		}
		size := int(header.Size)
		code := header.Code
		if _, exists := blocks[code]; exists {
			return nil, pcInvalid("duplicate block")
		}
		blocks[code] = &pcBlock{header: header, data: remaining[:size]}
		codes = append(codes, code)
		offset += size
	}
	// The reference stores blocks in std::map, so every later scan sees
	// ascending block codes. Go map order is random; keep an explicit order.
	sortCodes(codes)

	required := func(code uint32, name string) ([]byte, error) {
		block, ok := blocks[code]
		if !ok || block.header.Name != name {
			return nil, pcInvalid("missing or mislabeled " + name + " block")
		}
		return block.data, nil
	}

	save := &PCSave{}
	save.Header = blocks[0].header

	infoBytes, err := required(1, "INFO")
	if err != nil {
		return nil, err
	}
	infoView := newPCView(infoBytes)
	save.Info = readPCInfo(infoView)
	if infoView.Err() != nil {
		return nil, infoView.Err()
	}

	statusBytes, err := required(2, "GAMESTATUS")
	if err != nil {
		return nil, err
	}
	statusView := newPCView(statusBytes)
	save.Status = readPCStatus(statusView)
	if statusView.Err() != nil {
		return nil, statusView.Err()
	}
	save.StatusBytes = len(statusBytes)

	thumbnailBytes, err := required(3, "MINICG")
	if err != nil {
		return nil, err
	}
	thumbnailView := newPCView(thumbnailBytes)
	save.Thumbnail = readPCThumbnail(thumbnailView)
	if thumbnailView.Err() != nil {
		return nil, thumbnailView.Err()
	}

	varsBytes, err := required(4, "GAMEVAR")
	if err != nil {
		return nil, err
	}
	if len(varsBytes) != PCHeaderSize+1024*4 && len(varsBytes) != PCHeaderSize+2224*4 {
		return nil, pcInvalid("unsupported GAMEVAR layout")
	}
	varsView := newPCView(varsBytes)
	save.Vars = make([]int32, (len(varsBytes)-PCHeaderSize)/4)
	varsView.words(PCHeaderSize, save.Vars)
	if varsView.Err() != nil {
		return nil, varsView.Err()
	}

	effectsBytes, err := required(5, "EFFECT")
	if err != nil {
		return nil, err
	}
	filenamesBytes, err := required(6, "EFFECTFILENAME")
	if err != nil {
		return nil, err
	}
	effectsView := newPCView(effectsBytes)
	filenamesView := newPCView(filenamesBytes)
	readPCEffects(effectsView, filenamesView, save)
	if effectsView.Err() != nil {
		return nil, effectsView.Err()
	}
	if filenamesView.Err() != nil {
		return nil, filenamesView.Err()
	}

	messagesBytes, err := required(7, "MESSAGE")
	if err != nil {
		return nil, err
	}
	messageWidth, ok := MessageWidthFromBlockSize(len(messagesBytes))
	if !ok {
		return nil, pcInvalid("unsupported MESSAGE layout")
	}
	save.MessageWidth = messageWidth
	activeMessages := 0
	if save.Status.GameMode == pcPrintMode {
		activeMessages = save.Status.MessageCount
	} else if save.Status.GameMode == pcSelectMode {
		activeMessages = save.Status.SelectCount
	}
	messagesView := newPCView(messagesBytes)
	for i := range save.Messages {
		save.Messages[i] = messagesView.text(PCHeaderSize+i*save.MessageWidth, save.MessageWidth, i < activeMessages)
	}
	if messagesView.Err() != nil {
		return nil, messagesView.Err()
	}

	info := save.Info
	extBase := uint32(PCFirstExtensionCode)
	if info.ExtensionCount > 0 {
		found := false
		for _, code := range codes {
			block := blocks[code]
			if block.header.Name != "EXT1" {
				continue
			}
			if found || code < PCMinLegacyExtensionCode || code > math.MaxUint32-PCMaxExtensions {
				return nil, pcInvalid("ambiguous or invalid EXT1 block")
			}
			extBase = code
			found = true
		}
		if !found {
			return nil, pcInvalid("missing or mislabeled EXT1 block")
		}
	}
	save.ExtensionCodeBase = extBase
	expectedExtEnd := extBase + uint32(info.ExtensionCount)
	isDeclaredExt := func(code uint32) bool {
		return info.ExtensionCount > 0 && code >= extBase && code < expectedExtEnd
	}
	_, has8 := blocks[8]
	_, has9 := blocks[9]
	_, has10 := blocks[10]
	if (!isDeclaredExt(8) && has8 != info.HasOmake) ||
		(!isDeclaredExt(9) && has9 != info.HasCutin) ||
		(!isDeclaredExt(10) && has10 != info.HasLog) {
		return nil, pcInvalid("optional blocks disagree with INFO")
	}

	if info.HasOmake {
		blockBytes, err := required(8, "OMAKECLASS")
		if err != nil {
			return nil, err
		}
		words := &OmakeWords{}
		if len(blockBytes) != PCHeaderSize+len(words)*4 {
			return nil, pcInvalid("unsupported OMAKECLASS layout")
		}
		blockView := newPCView(blockBytes)
		blockView.words(PCHeaderSize, words[:])
		if blockView.Err() != nil {
			return nil, blockView.Err()
		}
		save.Omake = words
	}
	if info.HasCutin {
		blockBytes, err := required(9, "CUTIN")
		if err != nil {
			return nil, err
		}
		words := &CutinWords{}
		if len(blockBytes) != PCHeaderSize+len(words)*4 {
			return nil, pcInvalid("unsupported CUTIN layout")
		}
		blockView := newPCView(blockBytes)
		blockView.words(PCHeaderSize, words[:])
		if blockView.Err() != nil {
			return nil, blockView.Err()
		}
		save.Cutin = words
	}
	if info.HasLog {
		logBytes, err := required(10, "LOG")
		if err != nil {
			return nil, err
		}
		logView := newPCView(logBytes)
		log := readPCLog(logView)
		if logView.Err() != nil {
			return nil, logView.Err()
		}
		save.Log = &log
	}

	save.Extensions = make([][]byte, 0, info.ExtensionCount)
	for code := extBase; code < expectedExtEnd; code++ {
		blockBytes, err := required(code, "EXT"+formatInt(int(code-extBase)+1))
		if err != nil {
			return nil, err
		}
		payload := blockBytes[PCHeaderSize:]
		save.Extensions = append(save.Extensions, append([]byte(nil), payload...))
	}

	// The PC writer excludes LOG from INFO.dataKosuu. Unknown blocks are kept
	// opaque, so let them contribute to the count without assuming a schema.
	declaredMin := 8 + info.ExtensionCount + boolToInt(info.HasOmake) + boolToInt(info.HasCutin)
	if info.DataCount < declaredMin || info.DataCount > len(blocks) {
		return nil, pcInvalid("block count disagrees with INFO")
	}
	for _, code := range codes {
		block := blocks[code]
		if isDeclaredExt(code) || code <= 10 {
			continue
		}
		if code >= PCFirstExtensionCode && code <= PCFirstExtensionCode+PCMaxExtensions-1 {
			return nil, pcInvalid("undeclared extension block")
		}
		if strings.HasPrefix(block.header.Name, "EXT") {
			return nil, pcInvalid("undeclared extension block")
		}
		size := len(block.data) - PCHeaderSize
		payload := block.data[PCHeaderSize : PCHeaderSize+size]
		save.UnsupportedBlocks = append(save.UnsupportedBlocks, PCUnsupportedBlock{
			Header: block.header, Payload: append([]byte(nil), payload...),
		})
	}
	return save, nil
}

type pcBlock struct {
	header PCHeader
	data   []byte
}

func sortCodes(codes []uint32) {
	// Insertion sort: at most 299 codes, and it keeps the port free of a
	// dependency on the sort package's comparison closures in this file.
	for i := 1; i < len(codes); i++ {
		value := codes[i]
		j := i - 1
		for j >= 0 && codes[j] > value {
			codes[j+1] = codes[j]
			j--
		}
		codes[j+1] = value
	}
}

func formatInt(value int) string {
	if value == 0 {
		return "0"
	}
	var digits [20]byte
	position := len(digits)
	negative := value < 0
	if negative {
		value = -value
	}
	for value > 0 {
		position--
		digits[position] = byte('0' + value%10)
		value /= 10
	}
	if negative {
		position--
		digits[position] = '-'
	}
	return string(digits[position:])
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

// WritePCSave serializes save and re-parses the result before returning it, so
// a layout mistake can never produce a file this package would reject.
func WritePCSave(save *PCSave) ([]byte, error) {
	if save == nil {
		return nil, pcInvalid("nil save")
	}
	if len(save.UnsupportedBlocks) != 0 {
		return nil, pcInvalid("cannot write unresolved PC state")
	}
	occupies := func(code uint32) bool {
		return code >= save.ExtensionCodeBase && code-save.ExtensionCodeBase < uint32(len(save.Extensions))
	}
	validExtBase := save.ExtensionCodeBase >= PCMinLegacyExtensionCode &&
		save.ExtensionCodeBase <= math.MaxUint32-PCMaxExtensions &&
		!(save.Omake != nil && occupies(8)) &&
		!(save.Cutin != nil && occupies(9)) &&
		!(save.Log != nil && occupies(10))
	if save.Header.Name == "" || (len(save.Vars) != 1024 && len(save.Vars) != 2224) ||
		(save.LayerRecords != PCClassicLayerCount && save.LayerRecords != PCLayerCount) ||
		(save.MessageWidth != PCLegacyMessageWidth && save.MessageWidth != PCClassicMessageWidth &&
			save.MessageWidth != PCExpandedMessageWidth) ||
		!SupportedPCStatusSize(save.StatusBytes) || len(save.Extensions) > PCMaxExtensions || !validExtBase {
		return nil, pcInvalid("invalid PC output layout")
	}
	for i := save.LayerRecords; i < PCLayerCount; i++ {
		if save.Effects[i].Flag != 0 || save.Filenames[i] != "" {
			return nil, pcInvalid("active layer exceeds the PC output layout")
		}
	}
	thumb := save.Thumbnail
	if thumb.Width <= 0 || thumb.Height <= 0 || thumb.Width > 4096 || thumb.Height > 4096 ||
		uint64(thumb.Width)*uint64(thumb.Height) != uint64(len(thumb.Pixels)) ||
		len(thumb.Pixels) > pcMaxThumbnailPixels {
		return nil, pcInvalid("invalid output thumbnail")
	}
	extensions := len(save.Extensions)
	out := &pcOutput{bytes: make([]byte, 0, PCMaxSaveBytes/64)}
	out.block(32, 0, save.Header.Name)
	info := out.block(64, 1, "INFO")
	info.words(32, []int32{int32(8 + extensions + boolToInt(save.Omake != nil) + boolToInt(save.Cutin != nil)),
		int32(save.Info.Version), int32(extensions), int32(boolToInt(save.Omake != nil)),
		int32(boolToInt(save.Cutin != nil)), int32(boolToInt(save.Log != nil))})
	appendPCStatus(out, &save.Status, save.StatusBytes)
	image := out.block(48+len(thumb.Pixels)*4, 3, "MINICG")
	image.i32(32, int32(thumb.Width))
	image.i32(36, int32(thumb.Height))
	for i, pixel := range thumb.Pixels {
		image.u32(48+i*4, pixel)
	}
	vars := out.block(PCHeaderSize+len(save.Vars)*4, 4, "GAMEVAR")
	vars.words(PCHeaderSize, save.Vars)
	effects := out.block(PCHeaderSize+save.LayerRecords*PCEffectSize, 5, "EFFECT")
	filenames := out.block(PCHeaderSize+save.LayerRecords*PCFilenameSize, 6, "EFFECTFILENAME")
	for i := 0; i < save.LayerRecords; i++ {
		at := PCHeaderSize + i*PCEffectSize
		effect := &save.Effects[i]
		effects.words(at, []int32{int32(effect.Flag), int32(effect.Picture), int32(effect.Command)})
		effects.rect(at+12, effect.Src)
		effects.rect(at+28, effect.Dst)
		effects.rect(at+44, effect.SrcFrom)
		effects.rect(at+60, effect.DstFrom)
		effects.rect(at+76, effect.SrcTo)
		effects.rect(at+92, effect.DstTo)
		effects.i32(at+108, int32(effect.Count))
		effects.i32(at+112, int32(effect.CountMax))
		effects.words(at+116, effect.Parameters[:])
		effects.i32(at+1012, int32(boolToInt(effect.NotTransparent)))
		effects.i32(at+1016, int32(effect.PreviousEffect))
		effects.i32(at+1020, int32(effect.Padding))
		filenames.text(PCHeaderSize+i*PCFilenameSize, PCFilenameSize, save.Filenames[i])
	}
	messages := out.block(PCHeaderSize+PCMessageLimit*save.MessageWidth, 7, "MESSAGE")
	for i := 0; i < PCMessageLimit; i++ {
		// Reserve one byte for the terminator; the reader requires it.
		messages.text(PCHeaderSize+i*save.MessageWidth, save.MessageWidth-1, save.Messages[i])
	}
	if save.Omake != nil {
		block := out.block(PCHeaderSize+len(save.Omake)*4, 8, "OMAKECLASS")
		block.words(PCHeaderSize, save.Omake[:])
	}
	if save.Cutin != nil {
		block := out.block(PCHeaderSize+len(save.Cutin)*4, 9, "CUTIN")
		block.words(PCHeaderSize, save.Cutin[:])
	}
	if save.Log != nil {
		log := save.Log
		modern := log.Layout == PCLogLayoutMultiVoice
		voiceCapacity := 1
		if modern {
			voiceCapacity = 8
		}
		if len(log.Entries) > PCLogLimit || log.VoiceCount < 1 || log.VoiceCount > voiceCapacity {
			return nil, pcInvalid("invalid output backlog")
		}
		prefix := PCHeaderSize + 32
		if modern {
			prefix = PCHeaderSize + 40
		}
		voiceStride := log.VoiceCount
		colorAt := prefix
		textAt := colorAt + PCLogLimit*4
		voiceAt := textAt + PCLogLimit*1024
		backlog := out.block(voiceAt+PCLogLimit*16*voiceCapacity, 10, "LOG")
		count := len(log.Entries)
		next := count % PCLogLimit
		tail := (next - 1 + PCLogLimit) % PCLogLimit
		backlog.words(32, []int32{int32(next), int32(count), int32(log.VoiceCount), int32(tail)})
		for i, line := range log.Entries {
			backlog.u32(colorAt+i*4, line.Color)
			backlog.text(textAt+i*1024, 1024, line.Text)
			for channel := 0; channel < voiceStride; channel++ {
				backlog.text(voiceAt+(i*voiceStride+channel)*16, 16, line.Voices[channel])
			}
		}
	}
	for i, payload := range save.Extensions {
		if len(payload) > PCMaxSaveBytes-PCHeaderSize {
			return nil, pcInvalid("extension exceeds output capacity")
		}
		block := out.block(PCHeaderSize+len(payload), save.ExtensionCodeBase+uint32(i), "EXT"+formatInt(i+1))
		block.raw(PCHeaderSize, payload)
	}
	if out.err != nil {
		return nil, out.err
	}
	if _, err := ParsePCSave(out.bytes, save.Header.Name); err != nil {
		return nil, err
	}
	return out.bytes, nil
}

// ReadOkikae decodes the 100x64 replacement table.
func ReadOkikae(payload []byte) ([]string, error) {
	if len(payload) != PCOkikaeCount*PCOkikaeWidth {
		return nil, pcInvalid("unsupported okikae layout")
	}
	v := newPCView(payload)
	replacements := make([]string, 0, PCOkikaeCount)
	for i := 0; i < PCOkikaeCount; i++ {
		replacements = append(replacements, v.text(i*PCOkikaeWidth, PCOkikaeWidth, true))
	}
	if v.Err() != nil {
		return nil, v.Err()
	}
	return replacements, nil
}

// WriteOkikae encodes exactly 100 replacement strings.
func WriteOkikae(replacements []string) ([]byte, error) {
	if len(replacements) != PCOkikaeCount {
		return nil, pcInvalid("invalid okikae count")
	}
	bytes := make([]byte, PCOkikaeCount*PCOkikaeWidth)
	for i, text := range replacements {
		if len(text) >= PCOkikaeWidth || strings.IndexByte(text, 0) >= 0 {
			return nil, pcInvalid("invalid okikae text")
		}
		copy(bytes[i*PCOkikaeWidth:], text)
	}
	return bytes, nil
}
