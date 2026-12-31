package game

// ArchiveEntry 是归档索引里的一个文件。
//
// 只暴露运行时真正需要的两个属性：脚本按名字找文件时用 Name 的“词干”和扩展名，
// 寻找 exe 副本/预读时用 UnpackedSize。具体实现可以是指针、值或别名，本包不关心。
type ArchiveEntry interface {
	// Name 是归档里记录的文件名（UTF-8，可能带 Windows 风格子目录）。
	Name() string
	// UnpackedSize 是解压后的字节数；未知时实现方应返回 -1，调用方会当作“不适合 exe 候选”。
	UnpackedSize() int64
}

// Archive 是一个已打开的 .WAR 归档。
//
// 读文件可能涉及解密/解压，因此 ReadEntry 返回 error 而不是 panic：
// 密钥错误时 SchemeDetector 依赖这个 error 判断“这个文件没解出来”。
type Archive interface {
	// FileName 是归档自身的路径或文件名；Mount 只用它的最后一段做大小写不敏感匹配。
	FileName() string
	// Entries 按归档索引顺序返回条目。
	Entries() []ArchiveEntry
	// ReadEntry 解出条目的完整内容。
	ReadEntry(entry ArchiveEntry) ([]byte, error)
}

// ArchiveOpener 打开一个 .WAR。scheme 是解密方案名（例如 GameMap 里的方案或
// SchemeDetector 的候选名），空字符串表示不需要/未指定方案。
//
// 这个接口是整个包与归档实现之间唯一的耦合点：WARC 适配器实现它即可，本包不 import
// 任何 WARC/FormatManager 类型。
type ArchiveOpener interface {
	OpenArchive(path, scheme string) (Archive, error)
}

// ArchiveCloser 是 Archive 的可选扩展：实现了它的归档会在 GameData.Close 时被关闭，
// 释放 WAR 文件句柄/mmap。没有实现 Close 的归档会被安静地跳过（例如内存归档）。
type ArchiveCloser interface {
	Close() error
}
