// Package save 管理 Minori 在 Kizuna 宿主侧的槽位文件。
//
// 引擎自己的存档体是 Minori VM 快照，格式由 session 决定；本包只负责
// 槽位目录、元数据、缩略图和原子写入，因此不依赖 VM 或 format。
// 元数据另存 JSON 而不是解析快照：读槽位列表时不应该为了显示一行摘要
// 去解整份 VM 状态，旧快照格式变化也不会让列表整体失效。
package save

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"time"

	"kizuna/enginego/brand/minori/gfx"
)

const (
	// MaxSlots 覆盖子目录界面的 0..9 快存与 19 页各 8 个普通存档。
	MaxSlots = 162
	// ThumbW/ThumbH 是宿主存档卡片的缩略图尺寸。
	ThumbW = 192
	ThumbH = 120
)

// Header 是槽位的可显示元数据。
type Header struct {
	Comment string `json:"comment"`
	SavedAt string `json:"savedAt"`
	Summary string `json:"summary"`
	Speaker string `json:"speaker"`
	Text    string `json:"text"`
	Script  string `json:"script"`
	PC      uint32 `json:"pc"`
	Message uint32 `json:"message"`
	Route   []byte `json:"route,omitempty"`
	ThumbW  int    `json:"thumbW,omitempty"`
	ThumbH  int    `json:"thumbH,omitempty"`
}

// Slot 是槽位列表的一项。
type Slot struct {
	Index    uint32
	Header   Header
	Exists   bool
	HasThumb bool
}

// PayloadExt 是宿主快照的扩展名。
//
// 原版存档固定叫 edenNNNN.sav，UI 与老玩家都按这个文件名找；宿主快照改存
// .kz，两者同目录共存，原生存读档界面才能列出原生 .sav 而不被私有容器挡住。
const PayloadExt = ".kz"

// Store 是一个游戏的槽位目录。
type Store struct {
	root string
}

// New 建槽位存储；root 通常来自 core.GameCacheDir。
func New(root string) *Store { return &Store{root: root} }

// Root 返回槽位目录。
func (s *Store) Root() string { return s.root }

// ValidIndex 报告槽位号是否在支持范围内。
func ValidIndex(index uint32) bool { return index < MaxSlots }

func (s *Store) paths(index uint32) (body, meta, thumb string, err error) {
	if s == nil || s.root == "" {
		return "", "", "", errors.New("minori save: empty store root")
	}
	if !ValidIndex(index) {
		return "", "", "", fmt.Errorf("minori save: slot %d out of range", index)
	}
	stem := filepath.Join(s.root, fmt.Sprintf("eden%04d", index))
	return stem + PayloadExt, stem + ".json", stem + ".png", nil
}

// Read 返回槽位快照与元数据。
func (s *Store) Read(index uint32) ([]byte, Header, bool, error) {
	body, meta, _, err := s.paths(index)
	if err != nil {
		return nil, Header{}, false, err
	}
	payload, err := os.ReadFile(body)
	if errors.Is(err, os.ErrNotExist) {
		return nil, Header{}, false, nil
	}
	if err != nil {
		return nil, Header{}, false, err
	}
	var header Header
	if raw, err := os.ReadFile(meta); err == nil {
		if err := json.Unmarshal(raw, &header); err != nil {
			// 元数据坏了不影响读档本身：正文仍可恢复，只是卡片没有摘要。
			header = Header{}
		}
	}
	return payload, header, true, nil
}

// Write 原子写入槽位、元数据和缩略图。
//
// 先写临时文件再 rename：Android 可能在玩家点击时被杀进程，半份存档比
// 没有存档更糟。缩略图可选；thumb 的尺寸写进 Header，读列表时无需解码 PNG。
func (s *Store) Write(index uint32, payload []byte, header Header, thumb *gfx.Image) error {
	body, meta, thumbPath, err := s.paths(index)
	if err != nil {
		return err
	}
	if len(payload) == 0 {
		return errors.New("minori save: empty payload")
	}
	if err := os.MkdirAll(filepath.Dir(body), 0o755); err != nil {
		return err
	}
	if header.SavedAt == "" {
		header.SavedAt = time.Now().Format("2006-01-02 15:04")
	}
	if thumb != nil && thumb.Valid() {
		header.ThumbW, header.ThumbH = thumb.W, thumb.H
	} else {
		header.ThumbW, header.ThumbH = 0, 0
	}
	rawMeta, err := json.Marshal(header)
	if err != nil {
		return err
	}
	if err := atomicWrite(body, payload); err != nil {
		return err
	}
	if err := atomicWrite(meta, rawMeta); err != nil {
		return err
	}
	if header.ThumbW > 0 && header.ThumbH > 0 {
		var buf bytes.Buffer
		// gfx.Image 是直通 alpha；NRGBA 与它同约定，RGBA 会被 PNG
		// 编码器当成预乘而把半透明边缘压暗。
		img := &image.NRGBA{
			Pix:    thumb.RGBA,
			Stride: thumb.W * 4,
			Rect:   image.Rect(0, 0, thumb.W, thumb.H),
		}
		if err := png.Encode(&buf, img); err != nil {
			return err
		}
		return atomicWrite(thumbPath, buf.Bytes())
	}
	_ = os.Remove(thumbPath)
	return nil
}

// Delete 删除槽位的三个文件；不存在不算错误。
func (s *Store) Delete(index uint32) error {
	body, meta, thumb, err := s.paths(index)
	if err != nil {
		return err
	}
	for _, path := range []string{body, meta, thumb} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// List 返回所有存在的槽位，按槽位号排序。
func (s *Store) List() []Slot {
	if s == nil || s.root == "" {
		return nil
	}
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return nil
	}
	var slots []Slot
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if len(name) != len("eden0000"+PayloadExt) || name[:4] != "eden" || filepath.Ext(name) != PayloadExt {
			continue
		}
		var index uint32
		if _, err := fmt.Sscanf(name[4:8], "%04d", &index); err != nil || !ValidIndex(index) {
			continue
		}
		_, header, exists, err := s.Read(index)
		if err != nil || !exists {
			continue
		}
		slots = append(slots, Slot{Index: index, Header: header, Exists: true, HasThumb: header.ThumbW > 0 && header.ThumbH > 0})
	}
	sort.Slice(slots, func(i, j int) bool { return slots[i].Index < slots[j].Index })
	return slots
}

// Thumbnail 解出槽位缩略图；没有缩略图时返回 nil。
func (s *Store) Thumbnail(index uint32) (*gfx.Image, bool) {
	_, header, exists, err := s.Read(index)
	if err != nil || !exists || header.ThumbW <= 0 || header.ThumbH <= 0 {
		return nil, false
	}
	_, _, path, err := s.paths(index)
	if err != nil {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	out := gfx.NewImage(width, height)
	if nrgba, ok := img.(*image.NRGBA); ok {
		// 我们自己写的是 NRGBA（直通 alpha）；At().RGBA() 会预乘，
		// 半透明像素的 RGB 就回不来了。按行原样拷贝。
		for y := 0; y < height; y++ {
			src := nrgba.Pix[(bounds.Min.Y+y-nrgba.Rect.Min.Y)*nrgba.Stride+(bounds.Min.X-nrgba.Rect.Min.X)*4:]
			copy(out.RGBA[y*width*4:(y+1)*width*4], src[:width*4])
		}
		return out, true
	}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			r, g, b, a := img.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			o := (y*width + x) * 4
			out.RGBA[o] = byte(r >> 8)
			out.RGBA[o+1] = byte(g >> 8)
			out.RGBA[o+2] = byte(b >> 8)
			out.RGBA[o+3] = byte(a >> 8)
		}
	}
	return out, true
}

func atomicWrite(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
