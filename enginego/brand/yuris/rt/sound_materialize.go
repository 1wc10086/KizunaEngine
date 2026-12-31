package rt

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
)

// 声音资产的**宿主物化**：把封包/散盘里的音频字节落成宿主可直接打开的真实文件。
//
// 为什么必须有这一层（这是 yuris 之前完全没有声音的根因）：
// 语音/SE/BGM 都住在 `Sounds.ypf` 里，`SOUND[FILE=]` 的参数是**包内名**
// （`bgm/t01`、`voice/0012`）。内核把命中名原样塞进 `AudioEvent.Path` 交给宿主，
// 但 Flutter 端（`flutter_soloud` / `fvp`）只能打开**真实文件系统路径**——
// `GameAudio._open` 第一步就是 `File(path).existsSync()`，不成立直接返回 null，
// 于是每个事件都被静默丢弃：游戏有画面、有文字、无声音。
//
// 参考实现里没有这一步，因为它的 `yu-sound` 自己在进程内解码（`SoundStream`
// 直接把 `Vec<u8>` 喂给 `lewton`/`hound`）。我们的音频输出在 Flutter 侧，
// 所以必须由内核负责把字节落到磁盘。
//
// 与 Bishop 的 `audio.Materialize` 同一思路，但有两点不同：
//  1. **按内容哈希命名**，不按文件名。不同游戏的同名 BGM（`bgm01`）共用缓存
//     目录时不会互相顶掉；同一份字节重复出现也只落一次。
//  2. **原子写入**：先写 `.tmp` 再 `rename`。多个事件并发物化同名资产时，
//     读取方永远看不到半写文件（SoLoud 打开半截 WAV 会静默失败）。
//
// 物化结果为**稳定路径**：同一资产在同一缓存目录内永远得到同一个文件名，
// 这样宿主侧的 `_rejected` 缓存与解码缓存都能跨事件命中。

// soundMaterializer 把包内音频名落成真实文件路径。
//
// 零值不可用；由 SetMaterializer 注入。缺失时 Materialize 返回空串，
// 上层据此退回原名字（保持"没有缓存目录也能出画面"的降级行为）。
type soundMaterializer struct {
	loader SoundLoaderFunc
	dir    string
	// probeOpus selects the 0.500/0.555 commercial extension table. It must
	// mirror SoundState.probeOpus: otherwise the engine can load one candidate
	// while the host receives another (SOUNDINFO[TOTALTIME] would then describe
	// a different file than the one the device plays).
	probeOpus bool
	// resolved 缓存"包内名 → 已落盘路径"。同一条 SOUND 会被脚本反复下发
	// （菜单帧、循环 SE），每次重算候选名 + 哈希 + stat 是纯浪费。
	resolved map[string]string
	// failed 记录已经确认物化失败的包内名（候选全不存在 / 缓存目录不可写）。
	// 病态脚本可能反复播放不存在的文件名，不缓存会每次都走完整探测。
	failed map[string]bool
}

const soundMaterializeCacheCap = 4096

// SetSoundMaterializer 注入物化器（会话在 Boot 后调用）。
//
// `dir` 为空表示不物化：此时 Materialize 恒返回空串，宿主拿到的仍是包内名，
// 行为与未接线的旧实现一致（无声音，但不会错误地把包内名当文件路径）
func (v *Vm) SetSoundMaterializer(dir string) {
	if v == nil || v.sound == nil {
		return
	}
	if dir == "" {
		v.sound.SetMaterializer(nil)
		return
	}
	// 目录建不出来就直接不物化：缓存目录不可写时仍要能出画面，
	// 只是没有声音（与旧行为一致），不能让 Open 失败。
	if err := os.MkdirAll(dir, 0o755); err == nil {
		v.sound.SetMaterializer(newSoundMaterializer(v.sound.Loader(), dir))
	}
}

func newSoundMaterializer(loader SoundLoaderFunc, dir string) *soundMaterializer {
	return &soundMaterializer{
		loader:   loader,
		dir:      dir,
		resolved: map[string]string{},
		failed:   map[string]bool{},
	}
}

// SetProbeOpus is defined on SoundState (sound_state.go); the materializer
// must follow the same table, so the setter also resets materializer caches.
// This helper keeps that invariant in one place and is intentionally NOT
// exported as a second entry point.
func syncMaterializerProbeOpus(s *SoundState, on bool) {
	if s == nil || s.materializer == nil {
		return
	}
	if s.materializer.probeOpus == on {
		return
	}
	s.materializer.probeOpus = on
	s.materializer.resolved = map[string]string{}
	s.materializer.failed = map[string]bool{}
}

// SetMaterializer 注入/清除物化器（nil = 关闭）。
//
// 新注入的物化器继承当前候选表开关：物化发生在 SetMaterializer 之后、
// SetProbeOpus 可能有先后（会话先建物化器、VM 已按版本设过开关），不继承
// 就会出现"内核对、宿主另一个文件"的分歧。
func (s *SoundState) SetMaterializer(m *soundMaterializer) {
	s.materializer = m
	if m != nil {
		m.probeOpus = s.probeOpus
	}
}

// Materializer 返回当前物化器（诊断/测试用）。
func (s *SoundState) Materializer() *soundMaterializer { return s.materializer }

// materialize 把一个包内音频名落成宿主可打开的绝对路径。
//
// 返回空串 = 无法物化（资产不存在 / 无缓存目录 / 写盘失败），调用方应保留
// 原始名字并把这条事件当作"宿主不可播"处理，而不是伪造一个假路径。
//
// 关键语义：**只有真正读到的字节才会落盘**。探测继续复用 loadFile 的那套
// 候选序（无扩展名 → .ogg → .wav），保证"引擎认为存在的声音"与"宿主能打开的
// 文件"是同一份字节——否则 SOUNDINFO[TOTALTIME] 与播放内容会来自两个文件。
func (s *SoundState) materialize(name []byte) string {
	if s == nil || s.materializer == nil || len(name) == 0 {
		return ""
	}
	return s.materializer.materialize(name)
}

func (m *soundMaterializer) materialize(name []byte) string {
	raw := string(name)
	if path, ok := m.resolved[raw]; ok {
		return path
	}
	if m.failed[raw] {
		return ""
	}
	if m.loader == nil {
		m.failed[raw] = true
		return ""
	}
	// 与 SOUND 装载完全相同的候选序：已带 .ogg/.wav/.opus 原样，否则按
	// 版本档补扩展名（0.500/0.555 商业族是 .wav → .ogg → .opus）。顺序不能改：
	// 同一 base 同时存在多份时，先命中的那份才是引擎实际装载的。
	var data []byte
	var hit []byte
	for _, candidate := range SoundLoadCandidatesFor(name, m.probeOpus) {
		if bytes, ok := m.loader(candidate); ok && len(bytes) > 0 {
			data, hit = bytes, candidate
			break
		}
	}
	if len(data) == 0 {
		if len(m.failed) >= soundMaterializeCacheCap {
			m.failed = map[string]bool{}
		}
		m.failed[raw] = true
		return ""
	}
	path, ok := m.writeBytes(data, hit)
	if !ok {
		m.failed[raw] = true
		return ""
	}
	if len(m.resolved) >= soundMaterializeCacheCap {
		m.resolved = map[string]string{}
	}
	m.resolved[raw] = path
	return path
}

// writeBytes 把字节原子落盘，返回稳定路径。
//
// 文件名取**内容哈希 + 命中候选名的扩展名**：
//   - 内容哈希保证不同游戏的同名资产不会互相顶掉，同一份字节只落一次；
//   - 扩展名必须保留，因为 SoLoud/fvp 都按扩展名（或容器头）选解码器，
//     一个 `.wav` 名字里装 OGG 字节时部分解码器会拒绝。候选名的扩展名正是
//     "引擎实际读到的那个文件"的扩展名，所以它和内容一致。
func (m *soundMaterializer) writeBytes(data []byte, hitName []byte) (string, bool) {
	sum := sha256.Sum256(data)
	ext := filepath.Ext(string(hitName))
	if ext == "" {
		// 候选名没带扩展名（引擎按内容识别的情况）：按容器头补一个，
		// 否则 SoLoud/fvp 会按"无扩展名"猜测解码器而拒绝。
		ext = soundWarnUnsignedExt(data)
	}
	base := hex.EncodeToString(sum[:12]) + ext // 96 bit 足够，碰撞可忽略
	dst := filepath.Join(m.dir, base)
	// 已存在就直接复用（内容哈希 ⇒ 同名必同内容）。
	if info, err := os.Stat(dst); err == nil && info.Size() == int64(len(data)) {
		return dst, true
	}
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", false
	}
	// rename 在同一目录内是原子的：读取方要么看到旧文件、要么看到完整新文件。
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return "", false
	}
	return dst, true
}

// soundWarnUnsignedExt 是给诊断用的扩展名兜底：候选名没有扩展名时按容器头
// 决定后缀，避免宿主按无扩展名猜测解码器失败。
func soundWarnUnsignedExt(data []byte) string {
	if len(data) >= 4 && string(data[:4]) == "OggS" {
		// Opus 也是 Ogg 容器：宿主按扩展名选解码器时 `.opus` 比 `.ogg` 更
		// 可能被正确路由（部分平台的 Ogg 解码器不认 Opus 流）。
		if oggIsOpus(data) {
			return ".opus"
		}
		return ".ogg"
	}
	if len(data) >= 12 && string(data[:4]) == "RIFF" &&
		binary.LittleEndian.Uint32(data[8:12]) == 0x45564157 { // "WAVE"
		return ".wav"
	}
	return ""
}

// SoundMaterializeDiagnostic 渲染一条物化失败的可读原因（供 snd.* 诊断）。
func SoundMaterializeDiagnostic(name []byte, reason string) string {
	return fmt.Sprintf("声音物化失败: %s(%s)", DisplaySoundBytes(name), reason)
}
