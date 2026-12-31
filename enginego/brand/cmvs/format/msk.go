package format

import "fmt"

// Mask 为 MSK0 单通道 8 位强度（行主序、无行填充）。Rust decode_bytes 同语义，
// decode() 才扩为 [v,v,v,255] 灰度 RGBA；此处 Alpha 直接存原始强度供调用方作 alpha 用。
type Mask struct {
	W, H  int
	Alpha []byte
}

// DecodeMask 照抄 Rust msk：小端头 data_offset@4/width@8/height@12，像素自 offset 起连续。
func DecodeMask(data []byte) (*Mask, error) {
	if len(data) > cmvsMaxPayload || len(data) < 4 || string(data[:4]) != "MSK0" {
		return nil, fmt.Errorf("MSK0 不合规")
	}
	offV, err := cmvsU32At(data, 4)
	if err != nil {
		return nil, err
	}
	wV, err := cmvsU32At(data, 8)
	if err != nil {
		return nil, err
	}
	hV, err := cmvsU32At(data, 12)
	if err != nil {
		return nil, err
	}
	w, h := int(wV), int(hV)
	if err := cmvsCheckSize(w, h); err != nil {
		return nil, err
	}
	count := int64(wV) * int64(hV)
	if count == 0 || count > cmvsMaxPayload/4 {
		return nil, fmt.Errorf("MSK0 尺寸超上限")
	}
	offset := int(offV)
	if offset < 16 || int64(offset)+count > int64(len(data)) {
		return nil, fmt.Errorf("MSK0 像素区越界")
	}
	alpha := make([]byte, int(count))
	copy(alpha, data[offset:offset+int(count)])
	return &Mask{W: w, H: h, Alpha: alpha}, nil
}
