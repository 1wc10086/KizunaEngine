package classic

import (
	"kizuna/enginego/core"
	"math"
	"os"
	"path/filepath"
)

type mixer struct {
	disabled [3]bool
	db       [3]int
}

func (m mixer) gain(kind uint32) float64 {
	if m.disabled[kind] || m.db[kind] <= -10000 {
		return 0
	}
	// DirectSound 保存的是百分之一分贝，宿主播放器接收线性振幅。
	return math.Pow(10, float64(m.db[kind])/2000)
}

type profile struct {
	linkAlbum *link3Album
	partyData *dungeonStats
	recordsOfPlay []partsRecord
	finishedScenes map[string]bool
	displayFile   string
	blankEnv      []byte
	nativeOptions optionLayout
	clinicTables  *[10]clinicTable
	schedule      *clinicSchedule
	voices        voiceList
	playback
	readLines map[position]bool
	book      *catalog
	wflBook   *catalog
	wflSpec   *wflEdition
	mixer
	env    string
	length int
	allCG  bool
	viewed map[string]bool
}

func (s *Session) readProfile(root string) {
	s.viewed = make(map[string]bool)
	s.finishedScenes = make(map[string]bool)
	s.playback = defaults()
	s.readLines = map[position]bool{}
	s.loadGlobalVarsFromEnv(root)
	if s.vfs == nil {
		s.readADVGallery(root)
		return
	}
	dir := core.FindChildDirectory(root, "Save")
	if dir == "" {
		return
	}
	path := filepath.Join(dir, "env.ini")
	st, err := os.Stat(path)
	if err != nil || st.Size() > 65536 || !st.Mode().IsRegular() {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	// 不读取附带的“全CG存档”目录。只对已确认长度和资源版本的活动环境文件进行增量修改。
	var flags []byte
	switch {
	case len(b) == 1108 && s.vfs.HasEntry("scr.arc", "授業チェック.scr"):
		flags = b[242:1051]
	case len(b) == 418 && s.vfs.HasEntry("scr.arc", "map_jump.scr"):
		flags = b[226:402]
	case len(b) == 807 && s.vfs.HasEntry("scr.arc", "診察イベント.scr"):
		flags = b[238:778]
	case len(b) == 829 && s.vfs.HasEntry("vrm.arc", "cg000玲子s.bmp"):
		flags = b[124:781]
	case len(b) == 722 && s.vfs.HasEntry("scr.arc", "date.scr"):
		flags = b[196:664]
	case (len(b) == 2330 || len(b) == 1208) && s.vfs.HasEntry("scr.arc", "朝イベント.scr"):
		flags = b[202:1160]
	default:
		return
	}
	s.env = path
	s.length = len(b)
	// 缺少匹配的原程序时，差分索引不等于压缩包顺序。只有整段均已解锁时
	// 才能无歧义地读取全开状态，部分进度仅展示实际到达过的事件。
	s.allCG = true
	for _, v := range flags {
		if v != 1 {
			s.allCG = false
			break
		}
	}
}

func (s *Session) applyMixer(m mixer) {
	old := s.mixer
	s.mixer = m
	if s.bgm != "" && (old.db[0] != m.db[0] || old.disabled[0] != m.disabled[0]) {
		music := s.bgm
		s.queue(3, "")
		s.queue(0, music)
	}
	if m.disabled[2] {
		s.queue(4, "")
	}
}

// ADV 的 CG 表按 DWORD 保存。部分版本在表前放了选项、名字和
// 角色开关，所以不能靠扫描连续的 01 自动判定存档格式。
func (s *Session) readADVGallery(root string) {
	if s.layout.size == 0 {
		return
	}
	path := filepath.Join(root, "env.ini")
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 65536 {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var start, count int
	switch {
	case s.layout.size == 0x474 && len(b) == 728:
		start, count = 9, 85
	case s.layout.size == 0x2ca8 && len(b) == 5024:
		start, count = 26, 380
	case s.layout.size == 0x2124 && len(b) == 3080:
		start, count = 44, 459
	case s.layout.size == 0x2ca8 && len(b) == 4992:
		start, count = 28, 1087
	case s.layout.size == 0x2cd4 && len(b) == 5008:
		start, count = 85, 732
	case s.layout.size == 0x2de0 && len(b) == 5020:
		start, count = 88, 469
	default:
		return
	}
	if a := s.arcs["cg_"]; a == nil || len(a.Names()) != count && len(a.Names()) != count*2 {
		return
	}
	for j := start; j < start+count; j++ {
		if num(b[j*4:]) != 1 {
			return
		}
	}
	s.allCG = true
}
