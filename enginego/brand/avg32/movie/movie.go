// Package movie 解复用 AVG32 的 AVI 过场动画（对应 Rust crates/avg32/src/movie.rs）。
//
// AVG32 的过场是 Video-for-Windows AVI：Cinepak 视频，可选未压缩 PCM 音频。
// 这里只做 RIFF/AVI 解复用——遍历 hdrl/movi、按 strl 流类型区分视频与音频，
// 由同包 CinepakDecoder 解码视频帧，并由运行时安排呈现和 PCM 播放。
package movie

import (
	"encoding/binary"
	"errors"
	"time"
)

// fallbackMicrosPerFrame 是 AVI 头里没有 avih 时的兜底帧间隔（约 15fps）。
const fallbackMicrosPerFrame uint32 = 66_667

// Audio 是一条 PCM 音轨：参数来自 strf，PCM 是按 movi 顺序拼好的小端样本。
type Audio struct {
	SampleRate    uint32
	Channels      uint16
	BitsPerSample uint16
	PCM           []byte
}

// Movie 是解复用后的 AVI：每帧仍是未解码的 Cinepak 数据，音频已按交织顺序拼接。
type Movie struct {
	FrameInterval time.Duration
	VideoCodec    string
	ExternalAudio bool
	VideoFrames   [][]byte
	Audio         *Audio
}

// streamKind 是 strl 声明的流类型。
type streamKind uint8

const (
	streamOther streamKind = iota
	streamVideo
	streamAudio
)

// audioFormat 是识别出的 PCM 参数。
type audioFormat struct {
	sampleRate    uint32
	channels      uint16
	bitsPerSample uint16
}

// streamInfo 是一个 strl 的类型；音频流还带有可用的 PCM 格式。
type streamInfo struct {
	kind   streamKind
	format *audioFormat
	codec  string
}

// Parse 解复用一个 AVI 文件。
func Parse(bytes []byte) (*Movie, error) {
	// 只要 RIFF 容器且类型为 AVI；不足 12 字节时连类型字段都没有。
	if len(bytes) < 12 || string(bytes[0:4]) != "RIFF" || string(bytes[8:12]) != "AVI " {
		return nil, errors.New("avg32: not a RIFF/AVI file")
	}

	microsPerFrame := fallbackMicrosPerFrame
	var streams []streamInfo
	var videoFrames [][]byte
	var audioPCM []byte

	// 跳过 RIFF 头（id + size + "AVI "），从第一个子块开始遍历。
	for pos := 12; ; {
		id, body, end, ok := nextChunk(bytes, pos)
		if !ok {
			break
		}
		if string(id) == "LIST" && chunkTypeIs(bytes, body, end, "hdrl") {
			microsPerFrame, streams = parseHdrl(bytes[body+4 : end])
		} else if string(id) == "LIST" && chunkTypeIs(bytes, body, end, "movi") {
			parseMovi(bytes[body+4:end], streams, &videoFrames, &audioPCM)
		}
		// RIFF 块按偶数字节对齐，奇数长度的块后面有一个填充字节。
		pos = end + (end-body)%2
	}

	var audio *Audio
	var codec string
	var externalAudio bool
	for _, stream := range streams {
		if stream.kind == streamVideo {
			codec = stream.codec
		}
		if stream.kind != streamAudio {
			continue
		}
		if stream.format == nil {
			externalAudio = true
			continue
		}
		// 只有真正收到音频数据才暴露音轨；压缩音频（非 PCM）在 strl 里就没有格式。
		if len(audioPCM) > 0 {
			audio = &Audio{
				SampleRate:    stream.format.sampleRate,
				Channels:      stream.format.channels,
				BitsPerSample: stream.format.bitsPerSample,
				PCM:           audioPCM,
			}
		}
	}

	interval := microsPerFrame
	if interval < 1 {
		interval = 1
	}
	return &Movie{
		FrameInterval: time.Duration(interval) * time.Microsecond,
		VideoCodec:    codec,
		ExternalAudio: externalAudio,
		VideoFrames:   videoFrames,
		Audio:         audio,
	}, nil
}

// nextChunk 读取 pos 处的一个 RIFF 块头，返回 (id, 数据起点, 数据终点)。
// 数据长度按文件实际大小截断，损坏的 AVI 也不会越界。
func nextChunk(bytes []byte, pos int) (id []byte, body, end int, ok bool) {
	if pos < 0 || pos+8 > len(bytes) {
		return nil, 0, 0, false
	}
	id = bytes[pos : pos+4]
	size := int(binary.LittleEndian.Uint32(bytes[pos+4 : pos+8]))
	body = pos + 8
	end = body + size
	if end > len(bytes) || end < body {
		end = len(bytes)
	}
	return id, body, end, true
}

// chunkTypeIs 判断 LIST 块体开头的类型标识。要求类型字段完整落在块内：
// 畸形文件里块长度可能小于 4，Rust 版在那里会 panic，Go 版选择不崩溃。
func chunkTypeIs(bytes []byte, body, end int, kind string) bool {
	return body >= 0 && body+4 <= end && end <= len(bytes) && string(bytes[body:body+4]) == kind
}

// parseHdrl 读取 avih 的帧间隔和全部 strl 流描述。
func parseHdrl(data []byte) (uint32, []streamInfo) {
	microsPerFrame := fallbackMicrosPerFrame
	var streams []streamInfo
	for pos := 0; ; {
		id, body, end, ok := nextChunk(data, pos)
		if !ok {
			break
		}
		if string(id) == "avih" && end-body >= 4 {
			microsPerFrame = binary.LittleEndian.Uint32(data[body : body+4])
		} else if string(id) == "LIST" && chunkTypeIs(data, body, end, "strl") {
			streams = append(streams, parseStrl(data[body+4:end]))
		}
		pos = end + (end-body)%2
	}
	return microsPerFrame, streams
}

// parseStrl 读取一条流的类型（strh）和音频格式（strf）。
func parseStrl(data []byte) streamInfo {
	info := streamInfo{kind: streamOther}
	for pos := 0; ; {
		id, body, end, ok := nextChunk(data, pos)
		if !ok {
			break
		}
		switch string(id) {
		case "strh":
			if end-body >= 4 {
				switch string(data[body : body+4]) {
				case "vids":
					info.kind = streamVideo
					if end-body >= 8 {
						info.codec = string(data[body+4 : body+8])
					}
				case "auds":
					info.kind = streamAudio
				default:
					info.kind = streamOther
				}
			}
		case "strf":
			if info.kind == streamVideo && end-body >= 20 && (info.codec == "" || info.codec == "\x00\x00\x00\x00") {
				info.codec = string(data[body+16 : body+20])
			}
			// strf 必须跟在 strh 之后，用当前已知的流类型判断它是不是音频格式。
			if info.kind == streamAudio && end-body >= 16 {
				formatTag := binary.LittleEndian.Uint16(data[body : body+2])
				channels := binary.LittleEndian.Uint16(data[body+2 : body+4])
				sampleRate := binary.LittleEndian.Uint32(data[body+4 : body+8])
				bitsPerSample := binary.LittleEndian.Uint16(data[body+14 : body+16])
				// 只认 WAVE_FORMAT_PCM；压缩音轨宁可静音也不错误解码。
				if formatTag == 1 {
					info.format = &audioFormat{
						sampleRate:    sampleRate,
						channels:      channels,
						bitsPerSample: bitsPerSample,
					}
				}
			}
		}
		pos = end + (end-body)%2
	}
	return info
}

// parseMovi 展平 rec 交织块，按流号收集视频帧和音频。
func parseMovi(data []byte, streams []streamInfo, videoFrames *[][]byte, audioPCM *[]byte) {
	for pos := 0; ; {
		id, body, end, ok := nextChunk(data, pos)
		if !ok {
			break
		}
		if string(id) == "LIST" && chunkTypeIs(data, body, end, "rec ") {
			parseMovi(data[body+4:end], streams, videoFrames, audioPCM)
		} else if index, ok := streamIndex(id); ok {
			var stream streamInfo
			if index < len(streams) {
				stream = streams[index]
			}
			switch string(id[2:4]) {
			case "dc", "db":
				if stream.kind == streamVideo {
					// 复制一份：Movie 不应拖着整个 AVI 缓冲区不放。
					*videoFrames = append(*videoFrames, append([]byte(nil), data[body:end]...))
				}
			case "wb":
				if stream.kind == streamAudio {
					*audioPCM = append(*audioPCM, data[body:end]...)
				}
			}
		}
		pos = end + (end-body)%2
	}
}

// streamIndex 解析数据块 ID 的前两位十进制数字（strl 下标），如 "01wb" -> 1。
func streamIndex(id []byte) (int, bool) {
	if len(id) < 2 {
		return 0, false
	}
	tens := int(id[0]) - '0'
	if tens < 0 || tens > 9 {
		return 0, false
	}
	ones := int(id[1]) - '0'
	if ones < 0 || ones > 9 {
		return 0, false
	}
	return tens*10 + ones, true
}
