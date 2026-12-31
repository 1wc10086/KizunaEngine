package rt

import "kizuna/enginego/brand/yuris/vfs"

func (v *Vm) assetKey(path []byte) (vfs.LookupKey, bool) {
	if len(path) == 0 || v.src == nil {
		return vfs.LookupKey{}, false
	}
	key, d := vfs.NewLookupKey(path, v.NameCodec())
	return key, d.Code == ""
}

func (v *Vm) openAssetBytes(path []byte) ([]byte, bool) {
	key, ok := v.assetKey(path)
	if !ok {
		return nil, false
	}
	data, d := v.src.Open(key)
	return data, d.Code == ""
}

// Image header probes do not need full loose assets. Mount.OpenPrefix still
// verifies full payloads for archives where a partial read would skip hashing.
func (v *Vm) openAssetPrefix(path []byte, n int) ([]byte, bool) {
	key, ok := v.assetKey(path)
	if !ok {
		return nil, false
	}
	data, d := v.src.OpenPrefix(key, n)
	return data, d.Code == ""
}
