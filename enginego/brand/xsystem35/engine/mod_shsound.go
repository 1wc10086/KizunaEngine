// ShSound 模块：modules/ShSound/ShSound.c 的忠实移植。
//
// 上游是「大悪司」等 System3.x 游戏使用的音乐扩展 DLL。它把 WAVE 资源装进
// 0–127 号 PCM 通道，并提供一组“内存 WAV”预处理命令：wavLoadMemory 读入，
// wavFadeVolumeMemory / wavReversePanMemory 改写样本，wavSendMemory 再送进
// 指定通道。播放、循环、淡出与通道状态由 Engine.Music（MusicEngine）负责。
//
// 与其它文件的边界：
//   - 通道状态机与宿主事件在 sound 包，本文件只保留模块私有状态 memwav；
//   - SDL_LoadWAV/SDL_AudioSpec 换成下面的 RIFF 解析：最终播放由宿主完成，
//     但淡出/反转必须直接改写 PCM 字节，所以这里仍需解析出 S16LE 立体声数据；
//   - 不涉及图形、文字、剧本变量。
//
// 跳过的上游函数：无。wavPause 在上游本身就是 TRACE_UNIMPLEMENTED，这里
// 保留为“按顺序读参数 + 日志”，不改变任何状态。
package engine

import (
	"kizuna/enginego/brand/xsystem35/ald"
)

// shsoundMemWavState 对应上游 static struct memwav 中本移植需要的字段。
//
// 上游还保存完整 SDL_AudioSpec；但 wavSendMemory 重建的头部固定是
// PCM/立体声/16 位，wavFadeVolumeMemory 只用采样率，所以只保留 freq。
// data 是解码后的 PCM（不是完整 WAV 文件），长度即上游的 len。
type shsoundMemWavState struct {
	freq int
	data []byte
}

// shsoundMemWav 对应 memwav。模块级 static 状态，Reset 时清空。
var shsoundMemWav shsoundMemWavState

// shsoundInit 对应 Init：参数只用于 TRACE，模块本身没有状态。
func shsoundInit(e *Engine) {
	p1 := e.getCaliValue() // ISys3x
	e.logInfo("ShSound.Init %d", p1)
}

// shsoundWavLoad 对应 wavLoad：把 WAVE 资源装进通道。
func shsoundWavLoad(e *Engine) {
	slot := e.getCaliValue()
	no := e.getCaliValue()
	e.Music.WavLoad(slot, no)
	e.logInfo("ShSound.wavLoad %d,%d", slot, no)
}

// shsoundWavUnload 对应 wavUnload：卸载指定通道。
func shsoundWavUnload(e *Engine) {
	slot := e.getCaliValue()
	e.Music.WavUnload(slot)
	e.logInfo("ShSound.wavUnload %d", slot)
}

// shsoundWavUnloadRange 对应 wavUnloadRange：卸载 [slot, slot+range) 的通道。
func shsoundWavUnloadRange(e *Engine) {
	slot := e.getCaliValue()
	rng := e.getCaliValue()
	for i := slot; i < slot+rng; i++ {
		e.Music.WavUnload(i)
	}
	e.logInfo("ShSound.wavUnloadRange %d,%d", slot, rng)
}

// shsoundWavUnloadAll 对应 wavUnloadAll：0–127 号通道全部卸载。
func shsoundWavUnloadAll(e *Engine) {
	for i := 0; i < 128; i++ {
		e.Music.WavUnload(i)
	}
	e.logInfo("ShSound.wavUnloadAll")
}

// shsoundDecodeWav 对应 SDL_LoadWAV_IO 加上随后对 spec 的检查。
//
// 返回值：
//   - ok=false：不是可解析的 RIFF/WAVE（上游打印 "cannot load WAVE"）；
//   - fmtOK=false：能解析但不是 16 位立体声 PCM（上游 "unexpected audio
//     format" 并释放缓冲）。
//
// 数据块复制一份：ALD 句柄 Release 之后原始缓冲可能失效（非 mmap 且未缓存），
// 上游 SDL_LoadWAV 也是复制到新分配的 memwav.buf。
func shsoundDecodeWav(b []byte) (freq int, pcm []byte, fmtOK, ok bool) {
	if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return 0, nil, false, false
	}
	format, channels, bits := -1, 0, 0
	var data []byte
	for p := 12; p+8 <= len(b); {
		id := string(b[p : p+4])
		size := int(le32(b, p+4))
		body := p + 8
		if size < 0 || body+size > len(b) {
			size = len(b) - body // 损坏的块长度：截断到文件末尾，避免越界
		}
		switch id {
		case "fmt ":
			if size >= 16 {
				format = int(le16(b, body))
				channels = int(le16(b, body+2))
				freq = int(le32(b, body+4))
				bits = int(le16(b, body+14))
			}
		case "data":
			data = b[body : body+size]
		}
		p = body + size
		if size&1 != 0 {
			p++ // RIFF 块按偶数字节对齐
		}
	}
	if format < 0 || data == nil {
		return 0, nil, false, false
	}
	if format != 1 || channels != 2 || bits != 16 || freq <= 0 {
		return 0, nil, false, true
	}
	return freq, append([]byte(nil), data...), true, true
}

// shsoundWavLoadMemory 对应 wavLoadMemory：把 WAVE 资源读进内存并解码。
func shsoundWavLoadMemory(e *Engine) {
	no := e.getCaliValue()

	// 上游先释放上一次读入的内存 WAV。
	shsoundMemWav = shsoundMemWavState{}

	if e.DRI == nil {
		e.logWarning("cannot open WAVE %d", no-1)
		return
	}
	dfile, err := e.DRI.Get(ald.DRIFileWAVE, no-1)
	if err != nil || dfile == nil {
		e.logWarning("cannot open WAVE %d", no-1)
		return
	}
	defer dfile.Release()

	freq, pcm, fmtOK, ok := shsoundDecodeWav(dfile.Bytes)
	if !ok {
		e.logWarning("cannot load WAVE %d", no-1)
		return
	}
	if !fmtOK {
		e.logWarning("unexpected audio format")
		return
	}
	shsoundMemWav.freq = freq
	shsoundMemWav.data = pcm
	e.logInfo("ShSound.wavLoadMemory %d", no)
}

// shsoundBuildWav 对应 wavSendMemory 里的 wave_header 与各字段填充：
// 固定 44 字节 PCM 头（立体声/16 位/block=4），后面接 memwav 的样本。
func shsoundBuildWav(freq int, pcm []byte) []byte {
	out := make([]byte, 44+len(pcm))
	copy(out, []byte{
		'R', 'I', 'F', 'F', 0, 0, 0, 0, 'W', 'A', 'V', 'E',
		'f', 'm', 't', ' ', 16, 0, 0, 0,
		1, 0, 2, 0, // PCM / 立体声
		0, 0, 0, 0, // 采样率（下面填）
		0, 0, 0, 0, // 字节/秒（下面填）
		4, 0, 16, 0, // block align / bits per sample
		'd', 'a', 't', 'a', 0, 0, 0, 0,
	})
	copy(out[44:], pcm)
	shsoundPutLE32(out, 4, uint32(len(out)-8))
	shsoundPutLE32(out, 24, uint32(freq))
	shsoundPutLE32(out, 28, uint32(freq*4))
	shsoundPutLE32(out, 40, uint32(len(pcm)))
	return out
}

// shsoundWavSendMemory 对应 wavSendMemory：把内存 WAV 送进通道并清空。
func shsoundWavSendMemory(e *Engine) {
	slot := e.getCaliValue()

	if shsoundMemWav.data == nil {
		e.logWarning("wave not loaded")
		return
	}
	wav := shsoundBuildWav(shsoundMemWav.freq, shsoundMemWav.data)
	e.Music.WavLoadData(slot, wav)
	shsoundMemWav = shsoundMemWavState{}
	e.logInfo("ShSound.wavSendMemory %d", slot)
}

// shsoundWavFadeVolumeMemory 对应 wavFadeVolumeMemory：
// 从 start（10ms 单位）开始，用 range（10ms 单位）把音量线性降到 0，
// 之后的部分全部静音。
func shsoundWavFadeVolumeMemory(e *Engine) {
	start := e.getCaliValue()
	rng := e.getCaliValue()

	if shsoundMemWav.data == nil {
		return
	}

	// 10ms -> 采样数。上游是 start *= freq / 100：
	// 先整除再乘，不能写成 start * freq / 100（freq 不是 100 的倍数时结果不同）。
	unit := shsoundMemWav.freq / 100
	start *= unit
	rng *= unit

	// 每帧 4 字节（立体声 16 位），数据不够长就什么也不做。
	if len(shsoundMemWav.data)/4 < start+rng {
		return
	}

	p := shsoundMemWav.data[start*4:]
	for i := rng; i > 0; i-- {
		l := int(int16(uint16(p[0]) | uint16(p[1])<<8))
		r := int(int16(uint16(p[2]) | uint16(p[3])<<8))
		// C 里是 int 乘法/除法后赋回 int16_t；Go 的 int16 转换同样截断。
		shsoundPutLE16(p, 0, uint16(int16(l*i/rng)))
		shsoundPutLE16(p, 2, uint16(int16(r*i/rng)))
		p = p[4:]
	}
	clear(p) // 剩余部分静音（上游 memset）

	e.logInfo("ShSound.wavFadeVolumeMemory %d,%d", start, rng)
}

// shsoundWavReversePanMemory 对应 wavReversePanMemory：左右声道互换。
func shsoundWavReversePanMemory(e *Engine) {
	if shsoundMemWav.data == nil {
		return
	}
	// 每 4 字节一帧：交换两个 16 位样本。
	p := shsoundMemWav.data
	for i := len(p) / 4; i > 0; i-- {
		p[0], p[2] = p[2], p[0]
		p[1], p[3] = p[3], p[1]
		p = p[4:]
	}
	e.logInfo("ShSound.wavReversePanMemory")
}

// shsoundWavPlay 对应 wavPlay：播放指定通道。
func shsoundWavPlay(e *Engine) {
	slot := e.getCaliValue()
	loop := e.getCaliValue()

	// 上游：mus_wav_play(slot, loop == 0 ? 1 : -1)。MusicEngine 的约定是
	// 0=无限、1=一遍、n=n 遍，所以 loop==0 时传 1，否则传 0（无限）。
	n := 0
	if loop == 0 {
		n = 1
	}
	e.Music.WavPlay(slot, n)
	e.logInfo("ShSound.wavPlay %d, %d", slot, loop)
}

// shsoundWavPlayRing 对应 wavPlayRing：每次调用依次播放环中下一个通道。
func shsoundWavPlayRing(e *Engine) {
	start := e.getCaliValue()
	cnt := e.getCaliValue()
	cur := e.getCaliVariable()

	if cur == nil || cnt <= 0 {
		// 上游直接解引用指针并对 cnt 取模；Go 里空指针/除零会 panic，
		// 这里按“脚本数据损坏”安全返回（与 commandSC 的处理一致）。
		if cur == nil {
			e.logWarning("ShSound.wavPlayRing: invalid variable")
		}
		return
	}
	idx := int(*cur) % cnt
	e.Music.WavPlay(start+idx, 1)
	*cur = VMVar((idx + 1) % cnt)
	e.logInfo("ShSound.wavPlayRing %d,%d,%d", start, cnt, *cur)
}

// shsoundWavStop 对应 wavStop：停止指定通道。
func shsoundWavStop(e *Engine) {
	slot := e.getCaliValue()
	e.Music.WavStop(slot)
	e.logInfo("ShSound.wavStop %d", slot)
}

// shsoundWavStopAll 对应 wavStopAll：停止 0–127 号全部通道。
func shsoundWavStopAll(e *Engine) {
	for i := 0; i < 128; i++ {
		e.Music.WavStop(i)
	}
	e.logInfo("ShSound.wavStopAll")
}

// shsoundWavPause 对应 wavPause：上游没有实现（只读参数并 TRACE）。
func shsoundWavPause(e *Engine) {
	slot := e.getCaliValue()
	e.logInfo("ShSound.wavPause %d: not implemented by upstream", slot)
}

// shsoundWavIsPlay 对应 wavIsPlay：把通道播放位置写进变量。
func shsoundWavIsPlay(e *Engine) {
	slot := e.getCaliValue()
	result := e.getCaliVariable()

	if result != nil {
		// 上游把 int 毫秒直接赋给 vmvar_t：赋值即截断。
		*result = VMVar(e.Music.WavGetPlayPosition(slot))
	}
	e.logInfo("ShSound.wavIsPlay %d", slot)
}

// shsoundWavIsPlayRange 对应 wavIsPlayRange：累加一段通道的播放位置。
func shsoundWavIsPlayRange(e *Engine) {
	slot := e.getCaliValue()
	rng := e.getCaliValue()
	result := e.getCaliVariable()

	ret := 0
	for i := slot; i < slot+rng; i++ {
		ret += e.Music.WavGetPlayPosition(i)
	}
	if result != nil {
		*result = VMVar(ret)
	}
	e.logInfo("ShSound.wavIsPlayRange %d,%d", slot, rng)
}

// shsoundPutLE16 写一个小端 16 位。
func shsoundPutLE16(b []byte, off int, v uint16) {
	b[off] = byte(v)
	b[off+1] = byte(v >> 8)
}

// shsoundPutLE32 写一个小端 32 位（对应 LittleEndian_putDW）。
func shsoundPutLE32(b []byte, off int, v uint32) {
	b[off] = byte(v)
	b[off+1] = byte(v >> 8)
	b[off+2] = byte(v >> 16)
	b[off+3] = byte(v >> 24)
}

// shsoundReset 清空模块私有状态（Module.Reset 在 DLL 重置时调用）。
func shsoundReset(e *Engine) {
	shsoundMemWav = shsoundMemWavState{}
}

func init() {
	registerModule(Module{
		Name: "ShSound",
		Funcs: []ModuleFunc{
			{Name: "Init", Entry: shsoundInit},
			{Name: "wavFadeVolumeMemory", Entry: shsoundWavFadeVolumeMemory},
			{Name: "wavIsPlay", Entry: shsoundWavIsPlay},
			{Name: "wavIsPlayRange", Entry: shsoundWavIsPlayRange},
			{Name: "wavLoad", Entry: shsoundWavLoad},
			{Name: "wavLoadMemory", Entry: shsoundWavLoadMemory},
			{Name: "wavPause", Entry: shsoundWavPause},
			{Name: "wavPlay", Entry: shsoundWavPlay},
			{Name: "wavPlayRing", Entry: shsoundWavPlayRing},
			{Name: "wavReversePanMemory", Entry: shsoundWavReversePanMemory},
			{Name: "wavSendMemory", Entry: shsoundWavSendMemory},
			{Name: "wavStop", Entry: shsoundWavStop},
			{Name: "wavStopAll", Entry: shsoundWavStopAll},
			{Name: "wavUnload", Entry: shsoundWavUnload},
			{Name: "wavUnloadAll", Entry: shsoundWavUnloadAll},
			{Name: "wavUnloadRange", Entry: shsoundWavUnloadRange},
		},
		Reset: shsoundReset,
	})
}
