package classic

import (
	"io"
	"os"
	"strconv"
	"strings"
)

// ADV03 的数据轨之后是 CD-DA。此版的提取工具将所有音轨连成了一个
// 146405 扇区的 WAV，没有 CUE。分隔位置取自该版相邻曲目的静音区，
// 只对匹配的 PCM 布局使用，不能用于不同长度或不同采样率的转录。
var adv03Sectors = [...]int64{0, 6905, 13807, 20746, 27648, 34549, 41078, 47980, 54873, 61771, 68671, 75579, 82477, 89377, 96273, 103176, 110116, 119165, 128165, 137326, 146405}

func (s *Session) discTrack(name, prefix string) string {
	n, err := strconv.Atoi(strings.TrimPrefix(name, "bgm"))
	if err != nil || n < 1 || n >= len(adv03Sectors) {
		return ""
	}
	src, err := os.Open(s.discPath)
	if err != nil {
		return ""
	}
	defer src.Close()
	st, err := src.Stat()
	if err != nil || st.Size() != 44+adv03Sectors[len(adv03Sectors)-1]*2352 {
		return ""
	}
	var header [44]byte
	h := header[:]
	if _, err = io.ReadFull(src, h); err != nil || string(h[:4]) != "RIFF" || string(h[8:16]) != "WAVEfmt " || num(h[16:]) != 16 || word(h[20:]) != 1 || word(h[22:]) != 2 || num(h[24:]) != 44100 || num(h[28:]) != 176400 || word(h[32:]) != 4 || word(h[34:]) != 16 || string(h[36:40]) != "data" || int64(num(h[40:])) != st.Size()-44 {
		return ""
	}
	off, size := adv03Sectors[n-1]*2352, (adv03Sectors[n]-adv03Sectors[n-1])*2352
	le.PutUint32(h[4:], uint32(size+36))
	le.PutUint32(h[40:], uint32(size))
	dst, err := os.CreateTemp(s.cache, ".classic-cd-*")
	if err != nil {
		return ""
	}
	defer os.Remove(dst.Name())
	if _, err = dst.Write(h); err == nil {
		// 只按需复制当前一轨。不能把整张光盘读入堆，也不在游戏目录创建副本。
		_, err = io.CopyN(dst, io.NewSectionReader(src, 44+off, size), size)
	}
	closeErr := dst.Close()
	path := prefix + ".wav"
	if err != nil || closeErr != nil || os.Rename(dst.Name(), path) != nil {
		return ""
	}
	return path
}
