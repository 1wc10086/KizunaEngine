// Package resource reads the DxLib (Delphi/C++ DirectX) resource archives
// used by the Rune / Team Bitters titles PURE_GODDESS ("純潔★女神さまっ！")
// and SORETUMA ("それでも妻を愛してる"): md_scr.med (MDE0 scripts), the
// md_gra*.med graphic packs (MDE1 YB/PRS images), md_bgm.med music
// (MDE6/MDN6 WADY), and md_se.med, md_cv.med, md_cv2.med sound and voice
// archives (DxLib DXA containers whose members are Ogg Vorbis).
//
// The archives are opened read-only, indexed from their table sections only
// (ReaderAt plus small bounded reads), and every member is resolved by name.
// Large media is streamed through io.SectionReader instead of being buffered.
//
// Index layouts and the YB/PRS decoder are ports of GARbro's
// ArcFormats/DxLib/ArcMED.cs, ArcFormats/DxLib/ArcDX.cs,
// ArcFormats/DxLib/DxKey.cs and ArcFormats/Marble/ImagePRS.cs:
//
//	Copyright (C) 2015-2019 by morkt, MIT license (see NOTICE).
//
// Title-specific facts (the MDE0/MDE1/MDE6/MDN6 magic, the CP932 name fields,
// the empty-password DXA key used by both titles, the MDE0 script record
// envelope, and the _CONFIG.MED game identifier at 0xa0) were confirmed
// against the shipped data, not copied from GARbro.
//
// The package does not execute game code, does not read executable images,
// and ships no game data. Script record bodies are returned exactly as stored;
// upper layers own script decoding. WADY audio decoding lives in
// core/wady so there is one implementation; this package only identifies and
// streams WADY payloads.
package resource

import "errors"

// Exported sentinel errors.
var (
	// ErrUnknownFormat is returned when a file is neither an indexed MED
	// archive nor a recognised DXA container.
	ErrUnknownFormat = errors.New("dxlib: unknown archive format")
	// ErrUnsupported is returned for a valid-looking format variant this
	// package has not verified against real data (for example a packed DXA
	// member or a DXA version newer than 4).
	ErrUnsupported = errors.New("dxlib: unsupported archive variant")
	// ErrEmptyArchive is returned for zero-length archives and count-zero
	// MED indexes.
	ErrEmptyArchive = errors.New("dxlib: empty archive")
	// ErrMissingRequired is returned when a game directory lacks the MDE0
	// script archive or the MDE1 graphic archive.
	ErrMissingRequired = errors.New("dxlib: missing required script or graphic archive")
	// ErrTooLarge is returned when a member exceeds the single-call Read
	// budget; use Stream for large media.
	ErrTooLarge = errors.New("dxlib: member exceeds read budget")
)

// Limits applied to untrusted input. They are package constants so tests and
// callers see a stable contract.
const (
	maxMEDWidth          = 0x1000 // fixed record width including 8-byte size/offset
	maxMEDEntries        = 1 << 16
	maxMEDIndexBytes     = 64 << 20
	maxDXAIndexBytes     = 64 << 20
	maxDXAEntries        = 1 << 20
	maxDXADirectoryDepth = 8
	maxEntryName         = 512
	maxImageDim          = 16384
	maxImagePixels       = 1 << 26
	maxImageBytes        = 256 << 20
	// maxArchiveRead caps a single Read call. Graphics and music entries in
	// the shipped installs are below 16 MiB; larger members use Stream.
	maxArchiveRead = 64 << 20
)
