package classic

import (
	"bytes"
	"os"
	"sync/atomic"
	"time"
)

// 只在自动翻页且启用了等待语音时读缓存文件的头尾。无需把完整音频
// 解码为 PCM，也不会在每个绘制帧读取归档。缺失或截断的声音不能卡住脚本。
func voiceLength(path string) time.Duration {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() < 28 {
		return 0
	}
	head := make([]byte, min(st.Size(), int64(4096)))
	if _, err = f.ReadAt(head, 0); err != nil {
		return 0
	}
	var count, rate uint64
	switch string(head[:4]) {
	case "RIFF":
		if string(head[8:12]) != "WAVE" {
			return 0
		}
		for n := 12; n <= len(head)-8; {
			size := int(le.Uint32(head[n+4:]))
			if size < 0 || int64(size) > st.Size()-int64(n+8) {
				return 0
			}
			switch string(head[n : n+4]) {
			case "fmt ":
				if size >= 12 && n+20 <= len(head) {
					rate = uint64(le.Uint32(head[n+16:]))
				}
			case "data":
				count = uint64(size)
			}
			if size > len(head)-n-8 {
				break
			}
			n += 8 + size + (size & 1)
		}
	case "OggS":
		i := bytes.Index(head, []byte("\x01vorbis"))
		if i < 0 || i+16 > len(head) {
			return 0
		}
		rate = uint64(le.Uint32(head[i+12:]))
		tail := make([]byte, min(st.Size(), int64(65536+282)))
		if _, err = f.ReadAt(tail, st.Size()-int64(len(tail))); err != nil {
			return 0
		}
		for len(tail) >= 27 {
			j := bytes.LastIndex(tail, []byte("OggS"))
			if j < 0 {
				break
			}
			if j+27 <= len(tail) && tail[j+4] == 0 && bytes.Equal(head[14:18], tail[j+14:j+18]) {
				count = le.Uint64(tail[j+6:])
				break
			}
			tail = tail[:j]
		}
	}
	if rate == 0 || count > rate*60*60 {
		return 0
	}
	return time.Duration(count/rate)*time.Second + time.Duration(count%rate)*time.Second/time.Duration(rate)
}

// 同一路径可在读档或重听时再次播放。用实例序号隔离上一轮的迟到回执，
// 不能让它提前显示当前语音仍在播放的消息框。
var clipSerial atomic.Uint32

func nextClipSerial() uint32 {
	for {
		if n := clipSerial.Add(1); n != 0 {
			return n
		}
	}
}

func (s *Session) timeVoice(name string) {
	s.voiceEnd = time.Time{}
	s.revealVoiceWindow()
	hide := s.hideDuringVoice && s.panel.page == ""
	if (hide || s.auto && s.waitVoice) && !s.skip && !s.effectOptions.repeatVoice && s.gain(2) > 0 && name != "" {
		if d := voiceLength(s.audioPath(sound{kind: 2, name: name, label: s.voiceLabel})); d > 0 {
			// Flutter 正常会报告播放完成，头部时长仅用于解码失败或回执缺失时恢复。
			s.voiceEnd = time.Now().Add(d)
			s.voiceWindow = hide
			if hide {
				s.pauseText()
				s.dirty = true
			}
		}
	}
}

func (s *Session) revealVoiceWindow() {
	if s.voiceWindow {
		s.voiceWindow = false
		s.pauseText()
		s.dirty = true
	}
}

func (s *Session) NotifyAudioCompleted(file string, voice bool, channel uint32) {
	s.NotifyAudioInstanceCompleted(file, voice, channel, 0)
}
func (s *Session) NotifyAudioInstanceCompleted(file string, voice bool, channel, serial uint32) {
	if !voice || !s.voice || channel != 0x2000 || serial != 0 && serial != s.voiceSerial || file != "" && s.voicePath != "" && file != s.voicePath {
		return
	}
	s.voice = false
	s.voiceEnd = time.Time{}
	s.revealVoiceWindow()
}
