package classic

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"os"
	"strconv"
)

// 原生 DAT 的入口编号不足以定位楼层。独立保存探索状态，既不占用
// 剧情变量，也不改写未确认的原版字段。地图路径只能来自注册表。
type walkCheckpoint struct {
	Version, Number, Level, X, Y, Dir, Steps int
	Town bool
	Stage *dungeonStage `json:",omitempty"`
	StoryFlags map[string]bool `json:",omitempty"`
	Floors map[string][]byte
}

// 每格两位。开关和门可能相隔多层，不能只存当前画面的可见格。
func packFloor(m floorMemory) []byte {
	b := make([]byte, 225)
	for j := range m.visited {
		shift := 2*(j%4)
		if m.visited[j] { b[j/4] |= 1 << shift }
		if m.fired[j] { b[j/4] |= 2 << shift }
	}
	return b
}

func unpackFloor(b []byte) (floorMemory, bool) {
	var m floorMemory
	if len(b) != 225 { return m, false }
	for j := range m.visited {
		flags := b[j/4] >> (2*(j%4))
		m.visited[j], m.fired[j] = flags&1 != 0, flags&2 != 0
	}
	return m, true
}

// 绑定完整存档内容。用户用原版覆盖或单独复制 DAT 后，不能套用旧坐标。
func walkDigest(p, frames, log, state []byte) []byte {
	h := sha256.New()
	for _, b := range [][]byte{p,frames,log,state} {
		var size [4]byte
		le.PutUint32(size[:],uint32(len(b)))
		h.Write(size[:])
		h.Write(b)
	}
	return h.Sum(nil)
}

func (s *Session) walkData(p, frames, log []byte) ([]byte,error) {
	e,d := s.expedition,s.dungeon
	c := walkCheckpoint{Version:1}
	if e != nil { c.StoryFlags=e.storyFlags }
	if s.rpgNative != nil && d == nil {
		c.Stage = &dungeonStage{Color:s.stageColor}
		for i := range c.Stage.Names { c.Stage.Names[i] = s.layers[i].name }
	}
	if e != nil && d != nil && (e.page == "walk" || e.page == "town") {
		c.Number,c.Level,c.X,c.Y,c.Dir = e.number,d.level,d.x,d.y,d.dir
		c.Steps,c.Town = e.steps,e.page=="town"
		c.Floors = make(map[string][]byte,len(e.levels)+1)
		for key,m := range e.levels { c.Floors[key] = packFloor(m) }
		c.Floors[e.floorKey(d.level)] = packFloor(floorMemory{d.visited,d.fired})
	} else if len(c.StoryFlags)==0 && c.Stage==nil {
		return nil,nil
	}
	b,err := json.Marshal(c)
	if err != nil { return nil,err }
	return append(walkDigest(p,frames,log,b),b...),nil
}

func readWalk(path string, p,frames,log []byte) *walkCheckpoint {
	f,err := os.Open(companion(path,".KZMAP"))
	if err != nil { return nil }
	defer f.Close()
	b,err := io.ReadAll(io.LimitReader(f,1<<20))
	if err != nil || len(b)<=sha256.Size || len(b)>=1<<20 { return nil }
	state := b[sha256.Size:]
	if !bytes.Equal(b[:sha256.Size],walkDigest(p,frames,log,state)) { return nil }
	var c walkCheckpoint
	if json.Unmarshal(state,&c)!=nil || c.Version!=1 || len(c.Floors)>1024 { return nil }
	return &c
}

func (s *Session) resumeWalk(c *walkCheckpoint) bool {
	e := s.expedition
	if c==nil || e==nil || c.Dir<0 || c.Dir>3 || c.Level<0 || c.Level>1024 || c.Steps<0 { return false }
	base := dungeonEntryFile(e.sequel,c.Number)
	if base=="" { return false }
	file := base
	if !e.sequel {
		files := dc1DungeonDefs[c.Number].files
		if c.Level>=len(files) { return false }
		file = files[c.Level]
	}
	levels := make(map[string]floorMemory,len(c.Floors))
	for key,b := range c.Floors {
		m,ok := unpackFloor(b)
		if !ok { return false }
		levels[key] = m
	}
	m,ok := levels[base+"#"+strconv.Itoa(c.Level)]
	if !ok { return false }
	data,err := s.read("dan",file)
	if err!=nil { return false }
	d,err := parseDungeonFloor(data,e.sequel,c.Level)
	if err!=nil { return false }
	d.visited,d.fired = m.visited,m.fired
	if d.blocked(c.X,c.Y) || s.equipDungeonView(d,c.Number)!=nil { return false }
	d.x,d.y,d.dir = c.X,c.Y,c.Dir
	e.file,e.number,e.chapter,e.steps,e.levels = base,c.Number,c.Number,c.Steps,levels
	s.dungeon = d
	if c.Town {
		s.sceneMode=0x14
		if e.sequel { s.sceneMode=0x1c }
		return s.showTown()==nil
	}
	if e.sequel { s.sceneMode=0x1a }
	return s.showDungeon()==nil
}
