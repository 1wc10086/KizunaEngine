package session

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/resource"
	"kizuna/enginego/core"
)

var movieExtensions = []string{".wmv", ".mpg", ".avi", ".omv"}
var audioExtensions = []string{".wav", ".nwa", ".ogg", ".owp", ".ovk"}

func (s *Session) movieFile(name string) (string, error) {
	dest, _, err := s.movieFileSrc(name)
	return dest, err
}

// movieFileSrc 返回可播路径与剥离前源路径（.omv 时用于 PicH/时长探测）。
func (s *Session) movieFileSrc(name string) (string, string, error) {
	path := resource.Find(s.root, s.assetRoots, "mov", name, movieExtensions)
	if path == "" {
		return "", "", fmt.Errorf("movie %q not found", name)
	}
	if !strings.EqualFold(filepath.Ext(path), ".omv") {
		return path, path, nil
	}
	dest, err := s.materializeOMV(path)
	return dest, path, err
}

// materializeOMV 把 .omv 剥离成内嵌 Ogg 流的 .ogv（宿主平台解码器直读）。
func (s *Session) materializeOMV(path string) (string, error) {
	return s.materializeMedia(path, ".ogv", func(dst io.Writer, src *os.File, size int64) error {
		omv, err := format.OMVOpen(src, size)
		if err != nil {
			return err
		}
		_, err = io.Copy(dst, io.NewSectionReader(src, omv.OggDataOffset, size-omv.OggDataOffset))
		return err
	})
}

func isOMVPath(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".omv")
}

func (s *Session) audioFile(subdir, name string) (string, error) {
	return s.audioFileIdx(subdir, name, -1)
}

// audioFileIdx 按 OVK 条目号/下标取音频（BGM 表下标、SE 号等由调用方给，-1=首条）。
func (s *Session) audioFileIdx(subdir, name string, ovkIdx int64) (string, error) {
	path := resource.Find(s.root, s.assetRoots, subdir, name, audioExtensions)
	if path == "" {
		return "", fmt.Errorf("%s audio %q not found", subdir, name)
	}
	return s.prepareAudioFileIdx(path, ovkIdx)
}

// audioFileIdxTry 依次在多个子目录里按 OVK 条目号/下标取音频。
// SE 表的文件在 Siglus 里属于 Kind::Wav（"wav" 子目录，见 Rust
// SfxEngine::new(..., "wav", TrackKind::Se, ...)），但个别作品/旧引擎把
// SE 放在 "se"；PCMCH 的 SE 分支已经按 wav→se→pcm 试，这里让普通
// SE.PLAY 走同一口径，避免 KMMC 这类只有 wav/ 目录的作品整批 SE 静音。
func (s *Session) audioFileIdxTry(subdirs []string, name string, ovkIdx int64) (string, error) {
	var lastErr error
	for _, subdir := range subdirs {
		path, err := s.audioFileIdx(subdir, name, ovkIdx)
		if err == nil {
			return path, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("audio %q not found", name)
	}
	return "", lastErr
}

// prepareAudioFileIdx 在 prepareAudioFile 口径上补 .ovk 按条目选取。
func (s *Session) prepareAudioFileIdx(path string, ovkIdx int64) (string, error) {
	if strings.EqualFold(filepath.Ext(path), ".ovk") {
		return s.materializeOVK(path, ovkIdx)
	}
	return s.prepareAudioFile(path)
}

func (s *Session) materializeOVK(path string, ovkIdx int64) (string, error) {
	ext := ".ogg"
	if ovkIdx >= 0 {
		ext = fmt.Sprintf("-%d.ogg", ovkIdx)
	}
	return s.materializeMedia(path, ext, func(dst io.Writer, src *os.File, size int64) error {
		pack, err := format.OVKOpen(src, size)
		if err != nil {
			return err
		}
		var entry *format.OVKEntry
		if ovkIdx >= 0 {
			if e, ok := pack.FindByNo(uint32(ovkIdx)); ok {
				entry = e
			} else if int(ovkIdx) < len(pack.Entries()) {
				e := pack.Entries()[ovkIdx]
				entry = &e
			}
		}
		if entry == nil {
			for _, e := range pack.Entries() {
				if e.Size > 0 {
					ee := e
					entry = &ee
					break
				}
			}
		}
		if entry == nil || entry.Size == 0 {
			return fmt.Errorf("OVK entry %d not found in %s", ovkIdx, path)
		}
		var header [4]byte
		if _, err := src.ReadAt(header[:], int64(entry.Offset)); err != nil {
			return err
		}
		if !format.LooksLikeOgg(header[:]) {
			return format.ErrOggMagic
		}
		_, err = io.Copy(dst, io.NewSectionReader(src, int64(entry.Offset), int64(entry.Size)))
		return err
	})
}

func (s *Session) prepareAudioFile(path string) (string, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".nwa":
		return s.materializeMedia(path, ".wav", func(dst io.Writer, src *os.File, _ int64) error {
			nwa, err := format.NWAOpen(src, 0)
			if err != nil {
				return err
			}
			return nwa.WriteWAV(dst)
		})
	case ".owp":
		return s.materializeMedia(path, ".ogg", func(dst io.Writer, src *os.File, _ int64) error {
			var buf [32 << 10]byte
			var started bool
			for {
				n, err := io.ReadFull(src, buf[:])
				if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
					return err
				}
				if n == 0 {
					if !started {
						return io.ErrUnexpectedEOF
					}
					return nil
				}
				for i := range buf[:n] {
					buf[i] ^= format.OWPDefaultXORKey
				}
				if !started && !format.LooksLikeOgg(buf[:n]) {
					return format.ErrOggMagic
				}
				started = true
				if _, writeErr := dst.Write(buf[:n]); writeErr != nil {
					return writeErr
				}
			}
		})
	case ".ovk":
		return s.materializeOVK(path, -1)
	default:
		return path, nil
	}
}

func (s *Session) voiceFile(no int64) (string, error) {
	if no < 0 || no > int64(^uint32(0)) {
		return "", fmt.Errorf("invalid KOE number %d", no)
	}
	sceneNo := no / 100000
	entryNo := uint32(no % 100000)
	// 独立单测/旧调用方可能没设 assetRoots：至少保留项目根，和旧实现一样。
	roots := s.assetRoots
	if len(roots) == 0 {
		roots = []string{s.root}
	}
	// Rust VoiceArchive::voice_pcm：先按声音扩展名顺序（wav/nwa/ogg/owp/ovk）
	// 找 koe/zNNNN 封包；找不到再回落散文件。封包内部再按内容/扩展名选
	// KOEPAC/NWK/OVK（见 voiceArchiveEntry）。
	if archive := resource.Find(s.root, roots, "koe", fmt.Sprintf("z%04d", sceneNo), audioExtensions); archive != "" {
		if path, err := s.voiceArchiveEntry(archive, entryNo); err == nil {
			return path, nil
		} else {
			core.Logf("siglus: KOE archive %s entry %d: %v", archive, entryNo, err)
		}
	}
	base := []string{fmt.Sprintf("%04d", sceneNo), fmt.Sprintf("%d", sceneNo)}
	for _, dir := range base {
		for _, stem := range []string{fmt.Sprintf("z%09d", no), fmt.Sprintf("z%d", no)} {
			for _, ext := range []string{".wav", ".nwa", ".ogg"} {
				relative := "koe/" + dir + "/" + stem + ext
				if file := resource.CaseFile(s.root, relative); file != "" {
					return s.prepareAudioFile(file)
				}
			}
		}
	}
	// Rust 还会找 koe/zNNNNNNNN.ext（不在场景子目录里的散文件）。
	for _, stem := range []string{fmt.Sprintf("z%09d", no), fmt.Sprintf("z%d", no)} {
		if file := resource.Find(s.root, roots, "koe", stem, audioExtensions); file != "" {
			return s.prepareAudioFile(file)
		}
	}
	return "", fmt.Errorf("KOE resource %d not found", no)
}

// voiceArchiveEntry 按 Rust VoiceArchive::open 的选路解一条语音封包：
// 内容以 "KOEPAC" 开头即 KOEPAC；扩展名 .ovk 即 OVK；其余按 NWK 容器。
// 封包解析失败不抛出到脚本（调用方记日志后回落散文件）。
func (s *Session) voiceArchiveEntry(archive string, no uint32) (string, error) {
	src, err := os.Open(archive)
	if err != nil {
		return "", err
	}
	defer src.Close()
	st, err := src.Stat()
	if err != nil {
		return "", err
	}
	var magic [6]byte
	n, _ := src.Read(magic[:])
	ext := strings.ToLower(filepath.Ext(archive))
	switch {
	case n >= 6 && format.IsKoepacMagic(magic[:]):
		return s.materializeMedia(archive, fmt.Sprintf("-%d.wav", no), func(dst io.Writer, f *os.File, size int64) error {
			arc, err := format.KoepacOpen(f, size)
			if err != nil {
				return err
			}
			wav, err := arc.KoepacEntryWAV(f, size, no)
			if err != nil {
				return err
			}
			_, err = dst.Write(wav)
			return err
		})
	case ext == ".ovk":
		return s.materializeOVK(archive, int64(no))
	default:
		arc, err := format.NwkOpen(src, st.Size())
		if err != nil {
			return "", err
		}
		data, err := arc.ReadEntry(src, st.Size(), no)
		if err != nil {
			return "", err
		}
		payload, entryExt, err := prepareVoiceEntryBytes(data)
		if err != nil {
			return "", err
		}
		return s.materializeMedia(archive, fmt.Sprintf("-%d%s", no, entryExt), func(dst io.Writer, _ *os.File, _ int64) error {
			_, err := dst.Write(payload)
			return err
		})
	}
}

// prepareVoiceEntryBytes 把 NWK 条目转成宿主能播的字节并给出扩展名：
// RIFF WAVE / Ogg 原样透传，OWP 先异或还原，NWA 解码成 PCM16 WAV。
func prepareVoiceEntryBytes(data []byte) ([]byte, string, error) {
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE" {
		return data, ".wav", nil
	}
	if format.LooksLikeOgg(data) {
		return data, ".ogg", nil
	}
	if len(data) >= 4 && data[0]^format.OWPDefaultXORKey == 'O' &&
		data[1]^format.OWPDefaultXORKey == 'g' &&
		data[2]^format.OWPDefaultXORKey == 'g' &&
		data[3]^format.OWPDefaultXORKey == 'S' {
		out := append([]byte(nil), data...)
		for i := range out {
			out[i] ^= format.OWPDefaultXORKey
		}
		return out, ".ogg", nil
	}
	if looksLikeNWA(data) {
		nwa, err := format.NWAOpen(bytes.NewReader(data), 0)
		if err != nil {
			return nil, "", err
		}
		var buf bytes.Buffer
		if err := nwa.WriteWAV(&buf); err != nil {
			return nil, "", err
		}
		return buf.Bytes(), ".wav", nil
	}
	return nil, "", fmt.Errorf("unsupported voice entry")
}

// looksLikeNWA 用 NWA 头的声道/位深/采样率做弱校验，避免把随机字节喂给
// NWAOpen（它只读 44 字节、不校验魔数）。
func looksLikeNWA(data []byte) bool {
	if len(data) < 44 {
		return false
	}
	ch := binary.LittleEndian.Uint16(data[0:2])
	bits := binary.LittleEndian.Uint16(data[2:4])
	rate := binary.LittleEndian.Uint32(data[4:8])
	return (ch == 1 || ch == 2) && (bits == 8 || bits == 16) && rate > 0
}

func (s *Session) materializeMedia(file, ext string, write func(io.Writer, *os.File, int64) error) (string, error) {
	src, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return "", err
	}
	dir := ""
	if s.cacheDir != "" {
		dir = filepath.Join(s.cacheDir, "siglus-media")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	} else {
		if s.mediaTempDir == "" {
			s.mediaTempDir, err = os.MkdirTemp("", "kizuna-siglus-media-")
			if err != nil {
				return "", err
			}
		}
		dir = s.mediaTempDir
	}
	// Invalidate the WAVs made with the reversed NWA mode table. The
	// source path and timestamp alone cannot distinguish the two decoders.
	version := ""
	if strings.EqualFold(filepath.Ext(file), ".nwa") {
		version = "nwa-mode-v2\x00"
	}
	hash := sha256.Sum256([]byte(fmt.Sprintf("%s%s\x00%d\x00%d", version, file, info.Size(), info.ModTime().UnixNano())))
	path := filepath.Join(dir, fmt.Sprintf("%x%s", hash, ext))
	if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() && st.Size() != 0 {
		return path, nil
	}
	tmp, err := os.CreateTemp(dir, ".decode-")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	writeErr := write(tmp, src, info.Size())
	closeErr := tmp.Close()
	if writeErr != nil {
		return "", writeErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	// Rename only after the file is complete. Another session resolving the
	// same source never sees an incomplete encoded stream or RIFF header.
	if err := os.Rename(tmp.Name(), path); err != nil {
		if st, statErr := os.Stat(path); statErr != nil || st.Size() == 0 {
			return "", err
		}
	}
	return path, nil
}

// audioDurationMS 探测音频时长（毫秒，按路径缓存；失败返回 0）。
// WAV 走 fmt/data 块尺寸；Ogg/Vorbis 走末页 granule 与 id 头采样率。
func (s *Session) audioDurationMS(path string) uint32 {
	if path == "" {
		return 0
	}
	if s.audioDuration != nil {
		if v, ok := s.audioDuration[path]; ok {
			return v
		}
	}
	var ms uint32
	// Ogg/Vorbis 走 format 页扫描（支持单字节 XOR 的 OWP 流）；WAV 走本地
	// 头扫描（只读 fmt/data 块尺寸，大文件不整读）。
	if f, err := os.Open(path); err == nil {
		st, _ := f.Stat()
		if st != nil {
			if v, ok := format.OggVorbisDurationMS(f, st.Size()); ok {
				ms = uint32(v)
			}
		}
		f.Close()
	}
	if ms == 0 {
		if v, err := wavDurationMS(path); err == nil {
			ms = v
		}
	}
	if s.audioDuration == nil {
		s.audioDuration = make(map[string]uint32, 16)
	}
	s.audioDuration[path] = ms
	return ms
}

func wavDurationMS(path string) (uint32, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var head [12]byte
	if _, err := f.ReadAt(head[:], 0); err != nil {
		return 0, err
	}
	if string(head[:4]) != "RIFF" || string(head[8:12]) != "WAVE" {
		return 0, fmt.Errorf("not wav")
	}
	var rate, blockAlign int64
	var dataBytes int64 = -1
	off := int64(12)
	for off+8 <= 1<<62 {
		var ch [8]byte
		if _, err := f.ReadAt(ch[:], off); err != nil {
			break
		}
		size := int64(binary.LittleEndian.Uint32(ch[4:8]))
		if size < 0 {
			break
		}
		switch string(ch[:4]) {
		case "fmt ":
			var fmtBuf [16]byte
			if _, err := f.ReadAt(fmtBuf[:], off+8); err == nil {
				rate = int64(binary.LittleEndian.Uint32(fmtBuf[4:8]))
				blockAlign = int64(binary.LittleEndian.Uint16(fmtBuf[12:14]))
			}
		case "data":
			dataBytes = size
		}
		if string(ch[:4]) == "data" && rate > 0 {
			break
		}
		off += 8 + size
		if size%2 == 1 {
			off++
		}
	}
	if rate <= 0 || dataBytes < 0 {
		return 0, fmt.Errorf("wav header incomplete")
	}
	if blockAlign <= 0 {
		blockAlign = 1
	}
	bytesPerSec := rate * blockAlign
	if bytesPerSec <= 0 {
		return 0, fmt.Errorf("wav rate zero")
	}
	return uint32(dataBytes * 1000 / bytesPerSec), nil
}

// Ogg 时长探测已改由 format.OggVorbisDurationMS 页扫描提供（见
// audioDurationMS），本地实现删除。
