package session

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const mediaPathLimit = 256

// mediaMaterializer makes archive-backed media visible to Flutter decoders.
// The cache key is the file content, while the lookup key is the script's virtual
// path, so same-named files from different archives cannot overwrite one another.
type mediaMaterializer struct {
	dir      string
	paths    map[string]string
	failures map[string]struct{}
}

func newMediaMaterializer(dir string) *mediaMaterializer {
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "kizuna-shiinario-media")
	}
	if absolute, err := filepath.Abs(dir); err == nil {
		dir = absolute
	}
	return &mediaMaterializer{
		dir:      dir,
		paths:    make(map[string]string),
		failures: make(map[string]struct{}),
	}
}

// Materialize atomically writes a virtual media asset and returns its stable path.
// The input buffer remains owned by the caller and is not retained after writing.
func (m *mediaMaterializer) Materialize(name string, data []byte) (string, error) {
	if m == nil || name == "" || len(data) == 0 {
		return "", errors.New("shiinario: empty media asset")
	}
	if _, failed := m.failures[name]; failed {
		return "", errors.New("shiinario: media materialization previously failed")
	}
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		m.rememberFailure(name)
		return "", err
	}
	sum := sha256.Sum256(data)
	dst := filepath.Join(m.dir, hex.EncodeToString(sum[:16])+mediaExtension(name, data))
	if info, err := os.Stat(dst); err == nil && info.Size() == int64(len(data)) {
		m.remember(name, dst)
		return dst, nil
	}

	file, err := os.CreateTemp(m.dir, ".shiinario-*.tmp")
	if err != nil {
		m.rememberFailure(name)
		return "", err
	}
	tmp := file.Name()
	ok := false
	defer func() {
		_ = file.Close()
		if !ok {
			_ = os.Remove(tmp)
		}
	}()
	if _, err = file.Write(data); err != nil {
		m.rememberFailure(name)
		return "", err
	}
	if err = file.Close(); err != nil {
		m.rememberFailure(name)
		return "", err
	}
	if err = os.Rename(tmp, dst); err != nil {
		// A concurrent session may have materialized the same content first.
		if info, statErr := os.Stat(dst); statErr != nil || info.Size() != int64(len(data)) {
			m.rememberFailure(name)
			return "", err
		}
		_ = os.Remove(tmp)
	}
	ok = true
	m.remember(name, dst)
	return dst, nil
}

func (m *mediaMaterializer) remember(name, path string) {
	if len(m.paths) >= mediaPathLimit {
		clear(m.paths)
	}
	m.paths[name] = path
	delete(m.failures, name)
}

func (m *mediaMaterializer) rememberFailure(name string) {
	if len(m.failures) >= mediaPathLimit {
		clear(m.failures)
	}
	m.failures[name] = struct{}{}
}

func mediaExtension(name string, data []byte) string {
	if len(data) >= 4 && string(data[:4]) == "OggS" {
		return ".ogg"
	}
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE" {
		return ".wav"
	}
	name = strings.ReplaceAll(name, "\\", "/")
	ext := strings.ToLower(filepath.Ext(name))
	if safeMediaExtension(ext) && ext != ".war" {
		return ext
	}
	if len(data) >= 16 && string(data[:16]) == "\x30\x26\xb2\x75\x8e\x66\xcf\x11\xa6\xd9\x00\xaa\x00\x62\xce\x6c" {
		return ".asf"
	}
	if len(data) >= 4 && (string(data[:4]) == "\x00\x00\x01\xba" || string(data[:4]) == "\x00\x00\x01\xb3") {
		return ".mpg"
	}
	return ".bin"
}

// movieHeaderLimit bounds the header-only probe behind MovieSize. An ASF
// header and the pack/system headers before an MPEG-1 sequence header sit
// well inside it; reading a whole movie (easily 100+ MiB) to answer 05BF/05D3
// would not be acceptable.
const movieHeaderLimit = 256 << 10

// MovieSize returns a movie's dimensions from its container header only, for
// mediaops 05BF/05D3. It probes a materialised file (already on disk after a
// Play/Open) or a loose game-folder file; archive members are deliberately
// not read whole here, so they report unknown and the caller keeps the
// historical 0,0. Like mediaPath it takes no lock: its only caller runs
// inside RunFrame, which already holds the session lock.
//
// This is a header probe, not a codec: MPEG-1 sequence headers and the ASF
// video stream's bitmap header are read, everything else reports unknown.
func (s *Session) MovieSize(name string) (int, int, bool) {
	if s == nil || name == "" {
		return 0, 0, false
	}
	if sibling := mpegMovieSibling(name); sibling != "" {
		if w, h, ok := s.looseMovieSize(sibling); ok {
			return w, h, ok
		}
	}
	return s.looseMovieSize(name)
}

func (s *Session) looseMovieSize(name string) (int, int, bool) {
	virtual := decodeScriptPath(name)
	path := ""
	if s.media != nil {
		path = s.media.paths[virtual]
	}
	if path == "" && s.data != nil {
		if loose, ok := s.data.LooseFile(virtual); ok {
			path = loose
		}
	}
	if path == "" {
		return 0, 0, false
	}
	return movieFileSize(path)
}

func movieFileSize(path string) (int, int, bool) {
	file, err := os.Open(path)
	if err != nil {
		return 0, 0, false
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || info.Size() <= 0 {
		return 0, 0, false
	}
	size := info.Size()
	if size > movieHeaderLimit {
		size = movieHeaderLimit
	}
	buf := make([]byte, size)
	n, _ := io.ReadFull(file, buf)
	if n == 0 {
		return 0, 0, false
	}
	return movieSizeFromHeader(buf[:n])
}

// movieSizeFromHeader dispatches on the container magic the native
// OpenMovie accepts: ASF (Windows Media) or MPEG-1 (program stream or a
// bare video stream starting at its sequence header).
func movieSizeFromHeader(data []byte) (int, int, bool) {
	if len(data) >= 16 && bytes.Equal(data[:16], asfHeaderGUID[:]) {
		return asfMovieSize(data)
	}
	return mpegMovieSize(data)
}

// mpegMovieSize finds the first MPEG-1 sequence header (00 00 01 B3) in the
// header chunk — after any pack/system headers of a program stream — and
// reads its 12-bit width/height. A first hit with an implausible frame-rate
// code (1-8) or size is likely header bytes, not a sequence header, and is
// reported unknown rather than scanning into picture data.
func mpegMovieSize(data []byte) (int, int, bool) {
	for i := 0; i+8 <= len(data); i++ {
		if data[i] != 0 || data[i+1] != 0 || data[i+2] != 1 || data[i+3] != 0xB3 {
			continue
		}
		p := data[i+4:]
		width := int(p[0])<<4 | int(p[1]>>4)
		height := int(p[1]&0x0F)<<8 | int(p[2])
		frameRateCode := p[3] >> 4
		if width > 0 && height > 0 && width <= 4096 && height <= 4096 && frameRateCode >= 1 && frameRateCode <= 8 {
			return width, height, true
		}
		return 0, 0, false
	}
	return 0, 0, false
}

// asfGUID lays out a GUID as the native MakeGuid does (.NET memory order:
// first three groups little-endian, last eight bytes big-endian).
func asfGUID(a uint32, b, c uint16, d uint64) [16]byte {
	var g [16]byte
	binary.LittleEndian.PutUint32(g[0:4], a)
	binary.LittleEndian.PutUint16(g[4:6], b)
	binary.LittleEndian.PutUint16(g[6:8], c)
	for i := 0; i < 8; i++ {
		g[8+i] = byte(d >> uint(8*(7-i)))
	}
	return g
}

var (
	asfHeaderGUID           = asfGUID(0x75B22630, 0x668E, 0x11CF, 0xA6D900AA0062CE6C)
	asfStreamPropertiesGUID = asfGUID(0xB7DC0791, 0xA9B7, 0x11CF, 0x8EE600C00C205365)
	asfVideoMediaGUID       = asfGUID(0xBC19EFC0, 0x5B4D, 0x11CF, 0xA8FD00805F5C442B)
)

// asfMovieSize walks the top-level ASF header objects (bounded by the header
// size and the probed chunk) looking for a video stream-properties object.
func asfMovieSize(data []byte) (int, int, bool) {
	if len(data) < 30 {
		return 0, 0, false
	}
	headerSize := int64(binary.LittleEndian.Uint64(data[16:24]))
	count := binary.LittleEndian.Uint32(data[24:28])
	limit := min(headerSize, int64(len(data)))
	for pos := int64(30); count > 0 && pos+24 <= limit; count-- {
		size := int64(binary.LittleEndian.Uint64(data[pos+16 : pos+24]))
		if size < 24 || pos+size > int64(len(data)) {
			break
		}
		body := pos + 24
		if bytes.Equal(data[pos:pos+16], asfStreamPropertiesGUID[:]) {
			if w, h, ok := asfVideoStreamSize(data, body, pos+size); ok {
				return w, h, true
			}
		}
		pos += size
	}
	return 0, 0, false
}

// asfVideoStreamSize reads width/height from a Stream Properties body using
// the same offsets as formats/AsfFile's ReadStreamProperties: stream-type
// GUID at body, type-specific length at body+40, type data at body+54, and
// the bitmap header (size, width, height) at data+11.
func asfVideoStreamSize(data []byte, body, end int64) (int, int, bool) {
	if body+54 > end || !bytes.Equal(data[body:body+16], asfVideoMediaGUID[:]) {
		return 0, 0, false
	}
	specific := int64(int32(binary.LittleEndian.Uint32(data[body+40 : body+44])))
	header := body + 54 + 11
	if specific < 51 || header+12 > end {
		return 0, 0, false
	}
	width := int(int32(binary.LittleEndian.Uint32(data[header+4 : header+8])))
	height := int(int32(binary.LittleEndian.Uint32(data[header+8 : header+12])))
	if width <= 0 || height <= 0 || width > 4096 || height > 4096 {
		return 0, 0, false
	}
	return width, height, true
}

func safeMediaExtension(ext string) bool {
	if len(ext) < 2 || len(ext) > 8 || ext[0] != '.' {
		return false
	}
	for i := 1; i < len(ext); i++ {
		c := ext[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}
