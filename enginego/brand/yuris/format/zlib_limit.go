package format

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
)

// ZlibDecompressBounded 解压 zlib（RFC1950）流，且**最多产出 expectedLen+1
// 字节**；长度必须与索引声明相等才成功。
//
// 为什么单独一个入口：参考 `yu-vfs/src/ypf.rs::zlib_payload` 用
// `ZlibDecoder::new(raw).take(u64::from(expected) + 1)` 读取 —— 索引里的
// `usize` 是一道上界，畸形/恶意流解出的巨大输出会在超出声明长度后立刻
// 失败，而不是先整段读进内存再比较。`ZlibDecompress`（yssd 存档路径）保留
// 原有语义；封包负载走本函数，避免为一条"声称 16 字节"的条目分配 GB 级
// 输出（发行版封包来自不可信数据盘）。
//
// expectedLen = 0xFFFF_FFFF 时上界仍是 expectedLen+1（int64 表示），与参考的
// `take` 参数一致；此时可视为"没有更紧的界"，调用方本就不该声明这么大。
func ZlibDecompressBounded(src []byte, expectedLen uint32) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(src))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out, err := io.ReadAll(io.LimitReader(r, int64(expectedLen)+1))
	if err != nil {
		return nil, err
	}
	if uint64(len(out)) != uint64(expectedLen) {
		return nil, fmt.Errorf("解压 %d 字节,索引声明 %d", len(out), expectedLen)
	}
	return out, nil
}
