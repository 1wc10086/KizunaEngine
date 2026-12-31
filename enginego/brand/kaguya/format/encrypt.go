package format

import "bytes"

// decryptEntry 还原 LINK 条目的加密正文。
//
// 静态图保留格式头，动画按帧边界处理。仅 VFS 标记为加密的条目进入这里。
// key 为空表示该游戏不加密，也原样返回。
func decryptEntry(data, key []byte) []byte {
	if len(key) == 0 {
		return data
	}
	// 顺序要紧："AP" 是 "AP-2"/"AP-3" 的前缀，必须先匹配长的。
	var headerLen int
	switch {
	case bytes.HasPrefix(data, []byte("BM")):
		headerLen = 0x36
	case bytes.HasPrefix(data, []byte("AP-2")):
		headerLen = 0x18
	case bytes.HasPrefix(data, []byte("AP-3")):
		headerLen = 0x18
	case bytes.HasPrefix(data, []byte("AP")):
		headerLen = 0xC
	case IsANM(data):
		decodeLINKAnimation(data, key)
		return data
	default:
		return data
	}
	if headerLen > len(data) {
		headerLen = len(data)
	}
	applyLINKKey(data[headerLen:], key)
	return data
}

func applyLINKKey(body, key []byte) {
	// Restart at the start of each image, not at its archive offset.
	for len(body) != 0 {
		part := body[:min(len(body), len(key))]
		for i := range part {
			part[i] ^= key[i]
		}
		body = body[len(part):]
	}
}

// LINK stores plain command tables, frame headers and delta packets.
// AN21/PL10 contain just one raw image. Transforming the RLE packets
// would damage every subsequent frame even with a correct first frame.
func decodeLINKAnimation(data, key []byte) {
	r := &anmReader{data: data}
	sig := string(data[:4])
	var count, fixed int
	var err error
	switch sig {
	case "AN00", "AN10":
		if _, _, _, err = anmHeader(r); err != nil {
			return
		}
		count, err = r.u16()
		if sig == "AN00" {
			fixed = 4
		}
	case "AN20", "AN21":
		if anmReadTable(r, nil) != nil {
			return
		}
		if sig == "AN21" {
			tag, e := r.bytes(7)
			if e != nil || string(tag) != "[PIC]10" {
				return
			}
			count, err = r.i16()
		} else {
			count, err = r.an20Count()
		}
	case "PL00", "PL10":
		r.pos = 4
		count, err = r.u16()
	default:
		return
	}
	if err != nil || !anmSaneCount(count) {
		return
	}
	if sig != "AN00" && sig != "AN10" && r.skip(16) != nil {
		return
	}
	if sig == "AN21" || sig == "PL10" {
		count = 1
	}
	var total int64
	for range count {
		p, err := r.readPixels(fixed, &total)
		if err != nil {
			return
		}
		applyLINKKey(p.raw, key)
	}
}
