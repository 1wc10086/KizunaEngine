package format

import (
	"bytes"
	"encoding/binary"
)

func readPlaces(r *kaguyaReader, p *Params) {
	p.C8 = readStringList(r)
	n := r.count(6)
	for i := 0; i < n && r.err == nil; i++ {
		p.Places = append(p.Places, Place{Name: r.u16String(), Field4: r.i32()})
	}
}

// 旧版配置树的节点数量因作品而异。用紧跟在树后的全屏 BGRA 块定位
// Pattern，限制搜索范围，避免损坏的配置把后面的资源表当成屏幕数据。
func readLegacyScreen(r *kaguyaReader, p *Params) {
	if r.err != nil {
		return
	}
	n := int64(p.Width) * int64(p.Height)
	if p.Width <= 0 || p.Height <= 0 || n > 32<<20 {
		r.fail("异常的旧版画面尺寸 %dx%d", p.Width, p.Height)
		return
	}
	var sig [4]byte
	binary.LittleEndian.PutUint32(sig[:], uint32(n*4))
	off := bytes.Index(r.data[r.pos:r.pos+min(r.remaining(), 65536)], sig[:])
	if off < 0 || r.remaining()-off-4 < int(n*4) {
		r.fail("旧版配置缺少完整的屏幕数据")
		return
	}
	r.take(off + 4)
	p.BmpKey = r.take(int(n * 4))
	p.EncryptionKey = p.BmpKey
}

func readByteSystem(r *kaguyaReader, p *Params) {
	r.byteNames = true
	p.Title = r.patternName()
	p.SubTitle = r.patternName()
	p.Maker = r.patternName()
	if p.Version == "[SCR-PARAMS]v02" {
		r.patternName() // 版权声明，v03 起删除此字段。
	}
	p.Field2C = r.u8()
	p.FirstName = r.patternName()
	p.LastName = r.patternName()
	n := int(r.u8())
	for i := 0; i < n && r.err == nil; i++ {
		p.Install = append(p.Install, Mount{Name: r.patternName(), Source: r.patternName()})
	}
	readLegacyScreen(r, p)
}

func (r *kaguyaReader) patternName() string {
	if !r.byteNames {
		return r.u16String()
	}
	return decodeCP932Plain(xorCopy(r.take(int(r.u8())), r.patternKey))
}

func readByteSceneLabels(r *kaguyaReader, p *Params) {
	r.patternKey = r.u8()
	n := r.count(9)
	for i := 0; i < n && r.err == nil; i++ {
		e := SceneEntry{Name: r.patternName(), Field4: r.i32(), Field8: r.i32()}
		p.SceneEntries = append(p.SceneEntries, e)
		p.SceneLabels = append(p.SceneLabels, e.Name)
	}
}

// 部分 5.2 文件省去了登记表。文件字典的第零项是空名、类型 0，
// 第一项必须容得下一个非空 UTF-16 文件名及类型字节。
func hasPatternDictionary(r *kaguyaReader) bool {
	if r.err != nil || r.remaining() < 12 {
		return false
	}
	b := r.data[r.pos:]
	n := int(binary.LittleEndian.Uint32(b))
	size := int(binary.LittleEndian.Uint16(b[7:]))
	return n > 1 && n <= (len(b)-4)/3 && b[4]|b[5]|b[6] == 0 &&
		size > 0 && size%2 == 0 && size <= len(b)-10 && b[9+size] <= 3
}
