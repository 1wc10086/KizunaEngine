package archive

import "fmt"

// NsaReader 读取 arc.nsa / arc<N>.nsa 与 <N>.ns2 归档（ONScripter 的 NsaReader）。
//
// 查找顺序与原版一致：松散文件 → NS2 → 主 NSA → 附加 NSA → SAR。
// 原版 NsaReader 继承 SarReader，自己的 arc.nsa 目录与 SarReader 的归档链
// 是两套结构；这里保留同样的划分。
type NsaReader struct {
	*SarReader
	NsaOffset   int
	ArchiveType int
	// Main 是 arc.nsa 的目录。
	Main *ArchiveInfo
	// Extra 是 arc1.nsa..arc9.nsa。
	Extra []*ArchiveInfo
	// Ns2 是 00.ns2..99.ns2。
	Ns2 []*ArchiveInfo

	NsaArchiveExt string
	Ns2ArchiveExt string
}

// NewNsaReader 创建读者。archiveType 是 ArchiveTypeNsa/ArchiveTypeNs2 的位组合。
func NewNsaReader(nsaOffset int, path string, archiveType int, keyTable []byte) *NsaReader {
	ext := "nsa"
	if keyTable != nil {
		ext = "___"
	}
	return &NsaReader{
		SarReader:     NewSarReader(path, keyTable),
		NsaOffset:     nsaOffset,
		ArchiveType:   archiveType,
		NsaArchiveExt: ext,
		Ns2ArchiveExt: "ns2",
	}
}

// SetArchiveRoot 设置 nsa_path（原版由 nsadir 命令设置，带尾部分隔符）。
func (n *NsaReader) SetArchiveRoot(path string) {
	n.ArchivePath = path
}

// Open 按原版顺序尝试 arc.sar、NS2、NSA。
func (n *NsaReader) Open(nsaPath string) error {
	found := false
	if err := n.SarReader.Open("arc.sar"); err == nil {
		found = true
	}

	if n.ArchiveType&ArchiveTypeNs2 != 0 {
		for i := 0; i < 100; i++ {
			name := fmt.Sprintf("%s%02d.%s", nsaPath, i, n.Ns2ArchiveExt)
			fp, err := n.OpenRaw(name)
			if err != nil {
				break
			}
			ai := &ArchiveInfo{File: fp, FileName: name}
			if err := n.readArchive(ai, ArchiveTypeNs2, int64(n.NsaOffset)); err != nil {
				fp.Close()
				break
			}
			n.Ns2 = append(n.Ns2, ai)
			found = true
		}
	}

	if len(n.Ns2) == 0 && n.ArchiveType&ArchiveTypeNsa != 0 {
		for i := -1; i < 9; i++ {
			var name string
			if i == -1 {
				name = fmt.Sprintf("%sarc.%s", nsaPath, n.NsaArchiveExt)
			} else {
				name = fmt.Sprintf("%sarc%d.%s", nsaPath, i+1, n.NsaArchiveExt)
			}
			fp, err := n.OpenRaw(name)
			if err != nil {
				break
			}
			ai := &ArchiveInfo{File: fp, FileName: name}
			if err := n.readArchive(ai, ArchiveTypeNsa, int64(n.NsaOffset)); err != nil {
				fp.Close()
				break
			}
			if i == -1 {
				n.Main = ai
			} else {
				n.Extra = append(n.Extra, ai)
			}
			found = true
		}
	}

	if !found {
		return fmt.Errorf("archive: no archive found under %q", nsaPath)
	}
	return nil
}

// Close 关闭所有归档。
func (n *NsaReader) Close() error {
	first := n.SarReader.Close()
	for _, ai := range n.Ns2 {
		if err := ai.Close(); err != nil && first == nil {
			first = err
		}
	}
	n.Ns2 = nil
	for _, ai := range n.Extra {
		if err := ai.Close(); err != nil && first == nil {
			first = err
		}
	}
	n.Extra = nil
	if err := n.Main.Close(); err != nil && first == nil {
		first = err
	}
	n.Main = nil
	return first
}

func (n *NsaReader) ArchiveName() string { return "nsa" }

func (n *NsaReader) NumFiles() int {
	total := 0
	if n.Main != nil {
		total += len(n.Main.Files)
	}
	for _, ai := range n.Extra {
		total += len(ai.Files)
	}
	for _, ai := range n.Ns2 {
		total += len(ai.Files)
	}
	return total + n.SarReader.NumFiles()
}

func (n *NsaReader) fileLengthSub(ai *ArchiveInfo, name string) int64 {
	return n.SarReader.fileLengthSub(ai, name)
}

// FileLength 顺序与原版一致。
func (n *NsaReader) FileLength(name string) int64 {
	if length := n.DirectReader.FileLength(name); length != 0 {
		return length
	}
	for _, ai := range n.Ns2 {
		if length := n.fileLengthSub(ai, name); length != 0 {
			return length
		}
	}
	if n.Main != nil {
		if length := n.fileLengthSub(n.Main, name); length != 0 {
			return length
		}
	}
	for _, ai := range n.Extra {
		if length := n.fileLengthSub(ai, name); length != 0 {
			return length
		}
	}
	return n.sarLength(name)
}

// ReadFile 顺序与原版一致。
func (n *NsaReader) ReadFile(name string) []byte {
	if data := n.DirectReader.ReadFile(name); data != nil {
		return data
	}
	for _, ai := range n.Ns2 {
		if data := n.readFileLocked(ai, name); data != nil {
			return data
		}
	}
	if n.Main != nil {
		if data := n.readFileLocked(n.Main, name); data != nil {
			return data
		}
	}
	for _, ai := range n.Extra {
		if data := n.readFileLocked(ai, name); data != nil {
			return data
		}
	}
	return n.readSar(name)
}

// FileByIndex 按原版顺序（NS2 → 主 NSA → 附加 NSA）枚举。
func (n *NsaReader) FileByIndex(index int) (FileInfo, bool) {
	for _, ai := range n.Ns2 {
		if index < len(ai.Files) {
			return ai.Files[index], true
		}
		index -= len(ai.Files)
	}
	if n.Main != nil {
		if index < len(n.Main.Files) {
			return n.Main.Files[index], true
		}
		index -= len(n.Main.Files)
	}
	for _, ai := range n.Extra {
		if index < len(ai.Files) {
			return ai.Files[index], true
		}
		index -= len(ai.Files)
	}
	return FileInfo{}, false
}
