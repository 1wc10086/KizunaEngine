package archive

import "errors"

// Sentinels returned by the archive layer. A caller can test them with
// errors.Is; wrapped errors keep the sentinel as their target.
var (
	// ErrNotWarc means the file does not carry the ShiinaRio WARC signature.
	ErrNotWarc = errors.New("shiinario: not a WARC archive")
	// ErrUnsupportedVersion means the signature names a version outside 1.0-1.7.
	ErrUnsupportedVersion = errors.New("shiinario: unsupported WARC version")
	// ErrNoScheme means no encryption scheme was selected or could be inferred.
	ErrNoScheme = errors.New("shiinario: no encryption scheme")
	// ErrWrongScheme means the selected scheme could not decrypt/unpack the data.
	ErrWrongScheme = errors.New("shiinario: scheme does not open this archive")
	// ErrCorrupt means a length, offset, index or compressed stream is invalid.
	ErrCorrupt = errors.New("shiinario: corrupt archive data")
	// ErrClosed is returned after Archive.Close.
	ErrClosed = errors.New("shiinario: archive is closed")
	// ErrEntryNotFound means the requested name/index is not in the archive.
	ErrEntryNotFound = errors.New("shiinario: entry not found")
	// ErrOutputTooSmall is returned when a decoder's output buffer cannot hold
	// the stream. Callers normally size the buffer from the format metadata.
	ErrOutputTooSmall = errors.New("shiinario: output buffer too small")
	// ErrRangeScale means the range coder saw an impossible scale (truncated input).
	ErrRangeScale = errors.New("shiinario: range coder scale is zero")
	// ErrUnsupportedExtra means Formats.Json names an ExtraCrypt class this port
	// does not implement.
	ErrUnsupportedExtra = errors.New("shiinario: unsupported ExtraCrypt type")
)
