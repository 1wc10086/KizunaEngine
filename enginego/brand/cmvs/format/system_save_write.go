// 本文件对应 Rust format/system_save/write.rs 与 format/system_save/pack.rs。
//
// 实现范围：
//   - CrtRandom（Rust host/random.rs 的 MSVCRT LCG；本包无 host 层，故随写档一并移植）
//   - Css1Parameters::draw 与 Css1Save 的编码路径（encode_state / encode_initial_state）
//   - 字符串序列化 add_string
//   - pack.rs 的 compress：1024 字节字典、48 字节前瞻、二叉树 LZSS 编码器
//     （Rust format/lzss.rs 的 Dictionary / tokens / encode_tree）
//   - SystemSaveSink、NewSystemSave 导出策略、SystemSaveHost::write_now / handle_write
//
// 注意事项：
//   - 本包 lzss.go 只移植了解码；编码器是 system_save 的写方向所必需，故完整放在这里，
//     函数名加 save 前缀避免与将来 lzss.go 的编码器重名。
//   - 编码器逐字节照抄 Rust 的二叉树插入/删除，包括 sentinel=window、匹配必须严格更长才替换、
//     不足最小匹配时退化为单个字面量。
//   - 随机数只在 sink 接收成功后才提交（Rust candidate = random.clone() 语义）。
package format

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io/fs"
	"math/bits"
	"os"
	"path/filepath"
)

// ---------- CrtRandom ----------

// CrtRandom 对应 Rust host/random.rs 的 CrtRandom：
// MSVC CRT rand() 的 LCG（214013/2531011）与 15 位输出。
type CrtRandom struct {
	state uint32
}

// NewCrtRandom 对应 Rust CrtRandom::new。
func NewCrtRandom(seed uint32) *CrtRandom { return &CrtRandom{state: seed} }

// NextValue 对应 Rust CrtRandom::next_value。
func (r *CrtRandom) NextValue() uint32 {
	r.state = r.state*214013 + 2531011
	return (r.state >> 16) & 0x7fff
}

// State 返回当前种子（Rust 字段私有，Go 侧供 session 保存/恢复随机流）。
func (r *CrtRandom) State() uint32 { return r.state }

// SetState 恢复种子。
func (r *CrtRandom) SetState(state uint32) { r.state = state }

// ---------- Css1Parameters ----------

// Css1Parameters 对应 Rust Css1Parameters（write.rs:17-21）：
// 原写入器的四次 CRT 抽取，含 16 位回绕乘积。
type Css1Parameters struct {
	ByteAdd      uint8
	KeyAdd       uint8
	RotationWord uint16
}

// DrawCss1Parameters 对应 Rust Css1Parameters::draw：抽取顺序与截断必须一致。
func DrawCss1Parameters(random *CrtRandom) Css1Parameters {
	byteAdd := uint8(random.NextValue())
	keyAdd := uint8(random.NextValue()&127) + 128
	product := uint16(random.NextValue()) * uint16(random.NextValue())
	return Css1Parameters{
		ByteAdd:      byteAdd,
		KeyAdd:       keyAdd,
		RotationWord: product - 26797,
	}
}

// ---------- 字符串序列化 ----------

// addSaveString 对应 Rust write.rs:35-52 的 add_string（CSS0 也调用它）。
// bounded 时有界槽必须 <1024 且不含 NUL；总和受原版 1 MiB 暂存缓冲限制。
func addSaveString(payload *[]byte, value []byte, bounded bool) error {
	if bytes.IndexByte(value, 0) >= 0 || (bounded && len(value) >= 1024) {
		return errors.New("CSS1 output string contains NUL or exceeds capacity")
	}
	if uint64(len(*payload))+uint64(len(value))+1 > 1024*1024 {
		return errors.New("CSS1 output exceeds original scratch capacity")
	}
	*payload = append(*payload, value...)
	*payload = append(*payload, 0)
	return nil
}

// ---------- CSS1 编码 ----------

// EncodeState 对应 Rust Css1Save::encode_state（write.rs:57-65）：
// 只复用源文件的 marker，输出 flags/额外区为零。
func (s *Css1Save) EncodeState(state SaveStateRead, gameID uint32, parameters Css1Parameters, lists [2][][]byte) ([]byte, error) {
	return encodeCss1WithMarker(s.marker[:], state, gameID, parameters, lists)
}

// EncodeInitialCss1State 对应 Rust Css1Save::encode_initial_state：
// 无模板时把注释字段标成 "cmvs-rs"。
func EncodeInitialCss1State(state SaveStateRead, gameID uint32, parameters Css1Parameters, lists [2][][]byte) ([]byte, error) {
	var marker [60]byte
	copy(marker[:], "cmvs-rs")
	return encodeCss1WithMarker(marker[:], state, gameID, parameters, lists)
}

// encodeCss1WithMarker 对应 Rust encode_with_marker（write.rs:82-161，
// 原写入器 0x1400179e0）。载荷布局：位 2048..262144（32512 字节）、
// 整数 2048..4096、浮点 1024..2048、字符串 64..128、两组列表。
func encodeCss1WithMarker(marker []byte, state SaveStateRead, gameID uint32, parameters Css1Parameters, lists [2][][]byte) ([]byte, error) {
	if len(lists[0]) > 4096 || len(lists[1]) > 4096 {
		return nil, errors.New("CSS1 output list exceeds research bound")
	}
	payload := make([]byte, 0, 44864)
	for base := uint32(2048); base < 262144; base += 8 {
		var b byte
		for bit := uint32(0); bit < 8; bit++ {
			set, ok := state.Bit(base + bit)
			if !ok {
				return nil, errors.New("unknown persistent CSS1 bit")
			}
			if set {
				b |= 1 << bit
			}
		}
		payload = append(payload, b)
	}
	for index := uint32(2048); index < 4096; index++ {
		value, ok := state.Integer(index)
		if !ok {
			return nil, errors.New("unknown persistent CSS1 integer")
		}
		var word [4]byte
		binary.LittleEndian.PutUint32(word[:], uint32(value))
		payload = append(payload, word[:]...)
	}
	for index := uint32(1024); index < 2048; index++ {
		value, ok := state.FloatBits(index)
		if !ok {
			return nil, errors.New("unknown persistent CSS1 float")
		}
		var word [4]byte
		binary.LittleEndian.PutUint32(word[:], value)
		payload = append(payload, word[:]...)
	}
	for index := uint32(64); index < 128; index++ {
		value, ok := state.String(index)
		if !ok {
			return nil, errors.New("unknown persistent CSS1 string")
		}
		if err := addSaveString(&payload, value, true); err != nil {
			return nil, err
		}
	}
	for _, list := range lists {
		for _, name := range list {
			if err := addSaveString(&payload, name, false); err != nil {
				return nil, err
			}
		}
	}
	packed := saveLZSSEncodeCSS(payload)
	raw := make([]byte, PayloadOffset)
	copy(raw[:4], "CSS1")
	copy(raw[8:68], marker)
	binary.LittleEndian.PutUint32(raw[4:], 104)
	binary.LittleEndian.PutUint32(raw[68:], gameID)
	binary.LittleEndian.PutUint32(raw[84:], uint32(len(lists[1])))
	binary.LittleEndian.PutUint32(raw[88:], uint32(len(lists[0])))
	binary.LittleEndian.PutUint32(raw[92:], uint32(len(payload)))
	binary.LittleEndian.PutUint32(raw[96:], uint32(len(packed)))
	binary.LittleEndian.PutUint32(raw[100:], uint32(PayloadOffset+len(packed)))
	binary.LittleEndian.PutUint16(raw[76:], 1)
	binary.LittleEndian.PutUint16(raw[78:], uint16(parameters.ByteAdd))
	binary.LittleEndian.PutUint16(raw[80:], uint16(parameters.KeyAdd))
	binary.LittleEndian.PutUint16(raw[82:], parameters.RotationWord)
	shift := int((parameters.RotationWord>>((parameters.ByteAdd>>1)&7))&3) + 2
	var sum uint16
	for i, b := range packed {
		coded := (b + 64) ^ (parameters.KeyAdd + css1Key[i%len(css1Key)])
		coded += parameters.ByteAdd
		coded = bits.RotateLeft8(coded, shift) // Rust rotate_left
		sum += uint16(coded)
		raw = append(raw, coded)
	}
	var tail [2]byte
	binary.LittleEndian.PutUint16(tail[:], sum)
	raw = append(raw, tail[:]...)
	return raw, nil
}

// ---------- LZSS 编码器（pack.rs / lzss.rs） ----------

// saveLZSSDictionary 对应 Rust lzss.rs:63-72 的 Dictionary：
// 环形窗口上的二叉搜索树，window 同时是空链 sentinel。
type saveLZSSDictionary struct {
	window    int
	lookahead int
	bytes     []byte
	left      []int
	right     []int
	parent    []int
	matched   int
	position  int
}

func newSaveLZSSDictionary(window, lookahead int) *saveLZSSDictionary {
	d := &saveLZSSDictionary{
		window:    window,
		lookahead: lookahead,
		bytes:     make([]byte, window+lookahead-1),
		left:      make([]int, window+1),
		right:     make([]int, window+257),
		parent:    make([]int, window+1),
	}
	for i := range d.left {
		d.left[i] = window
	}
	for i := range d.right {
		d.right[i] = window
	}
	for i := range d.parent {
		d.parent[i] = window
	}
	return d
}

// insert 对应 Rust Dictionary::insert（lzss.rs:88-136）。
func (d *saveLZSSDictionary) insert(node int) {
	nilLink := d.window
	d.left[node] = nilLink
	d.right[node] = nilLink
	d.matched = 0
	at := nilLink + 1 + int(d.bytes[node])
	order := int32(1)
	for {
		var child *int
		if order >= 0 {
			child = &d.right[at]
		} else {
			child = &d.left[at]
		}
		if *child == nilLink {
			*child = node
			d.parent[node] = at
			return
		}
		at = *child
		length := 1
		for length < d.lookahead {
			order = int32(d.bytes[node+length]) - int32(d.bytes[at+length])
			if order != 0 {
				break
			}
			length++
		}
		// 只有严格更长的匹配才替换结果；满匹配直接替换该节点。
		if length > d.matched {
			d.matched = length
			d.position = at
			if length == d.lookahead {
				break
			}
		}
	}
	d.parent[node] = d.parent[at]
	d.left[node] = d.left[at]
	d.right[node] = d.right[at]
	d.parent[d.left[at]] = node
	d.parent[d.right[at]] = node
	parent := d.parent[at]
	if d.right[parent] == at {
		d.right[parent] = node
	} else {
		d.left[parent] = node
	}
	d.parent[at] = nilLink
}

// remove 对应 Rust Dictionary::remove（lzss.rs:137-169）。
func (d *saveLZSSDictionary) remove(node int) {
	nilLink := d.window
	if d.parent[node] == nilLink {
		return
	}
	var replacement int
	if d.right[node] == nilLink {
		replacement = d.left[node]
	} else if d.left[node] == nilLink {
		replacement = d.right[node]
	} else {
		replacement = d.left[node]
		if d.right[replacement] != nilLink {
			for d.right[replacement] != nilLink {
				replacement = d.right[replacement]
			}
			d.right[d.parent[replacement]] = d.left[replacement]
			d.parent[d.left[replacement]] = d.parent[replacement]
			d.left[replacement] = d.left[node]
			d.parent[d.left[node]] = replacement
		}
		d.right[replacement] = d.right[node]
		d.parent[d.right[node]] = replacement
	}
	d.parent[replacement] = d.parent[node]
	parent := d.parent[node]
	if d.right[parent] == node {
		d.right[parent] = replacement
	} else {
		d.left[parent] = replacement
	}
	d.parent[node] = nilLink
}

// saveLZSSTokens 对应 Rust lzss.rs:174-215 的 tokens：
// emit(count, position, literal)，count==1 表示字面量。
func saveLZSSTokens(input []byte, window, lookahead, minMatch int, emit func(count, position int, literal byte)) {
	tree := newSaveLZSSDictionary(window, lookahead)
	start, read := 0, window-lookahead
	remaining := len(input)
	if remaining > lookahead {
		remaining = lookahead
	}
	copy(tree.bytes[read:read+remaining], input[:remaining])
	if remaining == 0 {
		return
	}
	cursor := remaining
	for i := 1; i <= lookahead; i++ {
		tree.insert(read - i)
	}
	tree.insert(read)
	for remaining > 0 {
		matched := tree.matched
		if matched > remaining {
			matched = remaining
		}
		count := 1
		if matched >= minMatch {
			count = matched
		}
		emit(count, tree.position, tree.bytes[read])
		for k := 0; k < count; k++ {
			tree.remove(start)
			if cursor < len(input) {
				b := input[cursor]
				cursor++
				tree.bytes[start] = b
				if start < lookahead-1 {
					tree.bytes[start+window] = b
				}
			} else {
				remaining--
			}
			start = (start + 1) & (window - 1)
			read = (read + 1) & (window - 1)
			if remaining > 0 {
				tree.insert(read)
			}
		}
	}
}

// saveLZSSEncodeTree 对应 Rust lzss.rs:218-247 的 encode_tree：
// 低位优先的标志字节与字面量/引用交错，high 负责把位置高位并进长度字节。
func saveLZSSEncodeTree(input []byte, window, lookahead int, high func(int) byte) []byte {
	var output []byte
	group := []byte{0}
	mask := byte(1)
	saveLZSSTokens(input, window, lookahead, 2, func(count, position int, literal byte) {
		if count == 1 {
			group[0] |= mask
			group = append(group, literal)
		} else {
			group = append(group, byte(position))
			group = append(group, high(position)|byte(count-2))
		}
		mask *= 2 // u8 回绕
		if mask == 0 {
			output = append(output, group...)
			group = group[:0]
			group = append(group, 0)
			mask = 1
		}
	})
	if len(group) > 1 {
		output = append(output, group...)
	}
	return output
}

// saveLZSSEncodeCSS 对应 Rust pack.rs 的 compress：
// 1024 字节字典、48 字节前瞻、10 位位置 / 6 位长度。
func saveLZSSEncodeCSS(input []byte) []byte {
	return saveLZSSEncodeTree(input, 1024, 48, func(position int) byte {
		return byte((position >> 2) & 0xc0)
	})
}

// ---------- 输出目标 ----------

// SystemSaveSink 对应 Rust SystemSaveSink：成功即代表输出已经完整写完。
type SystemSaveSink interface {
	Write(raw []byte) error
}

// NewSystemSave 对应 Rust NewSystemSave（write.rs:169-220）：
// 显式选择的新文件，必须位于只读游戏根之外，且绝不覆盖已有文件、不创建游戏内备份。
type NewSystemSave struct {
	path string
}

// NewSystemSave 对应 Rust NewSystemSave::with_fs（Go 侧不抽象 HostFs，直接用 os）。
func OpenNewSystemSave(path, gameRoot string) (*NewSystemSave, error) {
	name := filepath.Base(path)
	parent := filepath.Dir(path)
	if parent == "" {
		parent = "."
	}
	resolvedParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return nil, err
	}
	resolvedRoot, err := filepath.EvalSymlinks(gameRoot)
	if err != nil {
		return nil, err
	}
	if profilePathStartsWith(resolvedParent, resolvedRoot) {
		return nil, errors.New("CSS1 output must be outside the read-only game root")
	}
	target := filepath.Join(resolvedParent, name)
	if _, err := os.Lstat(target); err == nil {
		return nil, &os.PathError{Op: "open", Path: target, Err: fs.ErrExist}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return &NewSystemSave{path: target}, nil
}

// Path 对应 Rust NewSystemSave::path。
func (n *NewSystemSave) Path() string { return n.path }

// Write 对应 Rust impl SystemSaveSink for NewSystemSave：
// 失败会留下半截文件，重试不会静默覆盖它。
func (n *NewSystemSave) Write(raw []byte) error {
	file, err := os.OpenFile(n.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := file.Write(raw); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

// ---------- SystemSaveHost 写档 ----------

// HandleWrite 对应 Rust handle_write（write.rs:238-251）去掉 Call 的部分：
// command==0x5c1 且尚未选择 CSS0 时用默认 starts；随后编码并写 sink。
func (h *SystemSaveHost) HandleWrite(command uint16, state SaveStateRead, sink SystemSaveSink, random *CrtRandom, gameID *uint32) error {
	if command == 0x5c1 && h.CSS0Starts == nil {
		starts := DefaultPersistentStarts()
		h.CSS0Starts = &starts
	}
	return h.WriteNow(state, sink, random, gameID)
}

// WriteNow 对应 Rust SystemSaveHost::write_now（write.rs:257-291，
// 原写入器 CSS1 0x1400179e0、CSS0 0x420460）：
// 随机数先在副本上抽取，只有 sink 写成功后才提交。
func (h *SystemSaveHost) WriteNow(state SaveStateRead, sink SystemSaveSink, random *CrtRandom, gameID *uint32) error {
	if starts := h.CSS0Starts; starts != nil {
		candidate := *random
		parameters := DrawCss0Parameters(&candidate)
		lists := [2][][]byte{h.Lists[0], h.Lists[1]}
		raw, err := EncodeCss0State(state, *starts, nil, parameters, lists)
		if err != nil {
			return err
		}
		if err := sink.Write(raw); err != nil {
			return err
		}
		*random = candidate
		return nil
	}
	if gameID == nil {
		return errors.New("CSS1 write requires a known game identifier")
	}
	if h.Loaded != nil && h.Loaded.layout.GameID != 0 && h.Loaded.layout.GameID != *gameID {
		return errors.New("CSS1 write game identifier mismatch")
	}
	candidate := *random
	parameters := DrawCss1Parameters(&candidate)
	var empty [2][][]byte
	var (
		raw []byte
		err error
	)
	if h.Loaded != nil {
		raw, err = h.Loaded.EncodeState(state, *gameID, parameters, empty)
	} else {
		raw, err = EncodeInitialCss1State(state, *gameID, parameters, empty)
	}
	if err != nil {
		return err
	}
	if err := sink.Write(raw); err != nil {
		return err
	}
	*random = candidate
	return nil
}
