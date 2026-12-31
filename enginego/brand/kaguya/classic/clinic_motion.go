package classic

// 原程序的静态初始化函数在启动后才填入坐标，磁盘中的坐标栏全为零。
// 坐标使用原画布像素，窗口缩放由宿主在发送指针事件前处理。
var clinicOrigins = [10][3][2]int{
	{{229, 219}, {307, 219}, {304, 365}}, {{303, 296}, {242, 311}, {213, 370}},
	{{81, 186}, {95, 170}, {230, 299}}, {{304, 364}, {297, 194}, {301, 249}},
	{{164, 291}, {171, 281}, {316, 262}}, {{263, 0}, {417, 4}, {337, 25}},
	{{183, 155}, {304, 357}, {391, 162}}, {{335, 55}, {328, 43}, {81, 201}},
	{{77, 184}, {143, 252}, {64, 305}}, {{391, 105}, {326, 165}, {366, 188}},
}
var clinicModes = [10][3]int{{4, 5, 3}, {20, 21, 22}, {6, 7, 3}, {23, 24, 25}, {8, 9, 3}, {10, 11, 12}, {13, 3, 14}, {10, 15, 16}, {1, 2, 3}, {17, 18, 19}}

type motionStep struct{ delay, slot, frame int }
type clinicTable struct {
	names  [3][]string
	paths  [10][]motionStep
	face   [15]string
	fx, fy int
	voice  [22]string

	// 原程序 sub_4483b0/sub_448720 的布局表（VA 0x51d6b0/0x51d6d8/
	// 0x51d778/0x51d7b8/0x51d8e8）：
	// tier 决定左右/上下象限；xs 是 6 个满/空刻度线 X 坐标，barY 是
	// 三条槽的 Y；trackAt/markAt 分别为槽底图与标记图资源坐标；
	// clicks 为三个槽的悬停/按下音效 ID（F-NAME 下标）。
	tier               int
	xs                 [6]int
	barY               [3]int
	trackAt, markAt    [4]int
	clicks             [3][2]int
}

// 每两个场景共享一张动作表。负延迟结束该序列，后面的数据属于其他序列。
// 只保存已验证的索引和资源名，避免在会话内持有原程序的整个数据段。
func (p program) clinicTables() *[10]clinicTable {
	tables := new([10]clinicTable)
	for i := range tables {
		t := &tables[i]
		row := p.at(0x521238 + uint32(i)*52)
		face := p.at(0x51ec08 + uint32(i)*8)
		if len(row) < 52 || len(face) < 8 {
			return nil
		}
		// 盘面 -> 象限 tier：0x51d6b0 起 10 个 int32。
		tierBytes := p.at(0x51d6b0 + uint32(i)*4)
		if len(tierBytes) < 4 {
			return nil
		}
		t.tier = num(tierBytes)
		if t.tier < 0 || t.tier > 3 {
			return nil
		}
		// 0x51d6d8 起 4 个 tier，每个 stride 0x24（9 个 int32）：
		// 前 6 项是 base+k*36 的刻度/判定 X，后 3 项是条槽 Y。
		geo := p.at(0x51d6d8 + uint32(t.tier)*36)
		if len(geo) < 36 {
			return nil
		}
		for j := range t.xs {
			t.xs[j] = num(geo[j*4:])
		}
		for j := range t.barY {
			t.barY[j] = num(geo[24+j*4:])
		}
		// 0x51d778/0x51d7b8 各 4 个 tier，每行 4 个 int32：
		// [X, 槽0Y, 槽1Y, 槽2Y]。前者是 g_w/g_w_f 轨道底图，
		// 后者是 g_h1/g_h2 标记图。
		track := p.at(0x51d778 + uint32(t.tier)*16)
		mark := p.at(0x51d7b8 + uint32(t.tier)*16)
		if len(track) < 16 || len(mark) < 16 {
			return nil
		}
		for j := range t.trackAt {
			t.trackAt[j] = num(track[j*4:])
			t.markAt[j] = num(mark[j*4:])
		}
		// 0x51d8e8 起 10 盘面 × 3 槽 × 2 个 F-NAME 下标（悬停/按下音效）。
		snd := p.at(0x51d8e8 + uint32(i)*24)
		if len(snd) < 24 {
			return nil
		}
		for j := range t.clicks {
			t.clicks[j][0] = num(snd[j*8:])
			t.clicks[j][1] = num(snd[j*8+4:])
		}
		t.fx, t.fy = num(face), num(face[4:])
		for j := range t.face {
			t.face[j] = p.name(0x51e9b0 + uint32(i*15+j)*4)
		}
		for j := range t.voice {
			t.voice[j] = p.name(0x51ec58 + uint32(i*22+j)*4)
		}
		for j := range 3 {
			if num(row[36+j*4:]) != clinicModes[i][j] {
				return nil
			}
			addr := le.Uint32(row[j*4:])
			for n := range 32 {
				name := p.name(addr + uint32(n*4))
				if name == "" {
					break
				}
				t.names[j] = append(t.names[j], name)
			}
		}
		ptr := le.Uint32(row[48:])
		for n := range [...]int{9, 7, 8, 9, 10}[i/2] {
			b := p.at(ptr + uint32(n*4))
			if len(b) < 4 {
				continue
			}
			seq := p.at(le.Uint32(b))
			var steps []motionStep
			for len(seq) >= 8 && len(steps) < 128 {
				d, j := num(seq), num(seq[4:])
				if d < 0 {
					t.paths[n] = steps
					break
				}
				if d > 600 || j < 0 || j >= 3 || len(seq) < 12 {
					break
				}
				k := num(seq[8:])
				if k < 0 || k >= len(t.names[j]) {
					break
				}
				steps = append(steps, motionStep{d, j, k})
				seq = seq[12:]
			}
		}
	}
	return tables
}

// 判定相对按下点的位移，不能逐次累加相邻事件的差。各轴边界为严格大于，
// 例如停在 x=25 时仍处于中心。方向序号从正上方逆时针排列。
func clinicFrame(mode, x, y int) int {
	left, right, up, down := 25, 25, 30, 30
	switch mode {
	case 1:
		if x < 0 && y < 0 {
			return 2
		}
		if x > 0 && y >= 20 {
			return 4
		}
		if x > 0 && y >= 0 {
			return 3
		}
		return 1
	case 5:
		up = 25
	case 7:
		if y <= -46 {
			return 2
		}
		return 1
	case 8:
		left, right, up, down = 30, 45, 40, 40
	case 9:
		if x <= -41 {
			return 3
		}
		if x <= -26 {
			return 2
		}
		if y <= -61 {
			return 3
		}
		if y <= -41 {
			return 2
		}
		return 1
	case 11:
		if y <= -26 {
			return 1
		}
		if y >= 51 {
			return 4
		}
		if y >= 26 {
			return 3
		}
		return 2
	case 15:
		if x >= 36 && y <= 0 {
			return 3
		}
		if x <= -31 && y >= 0 {
			return 2
		}
		return 1
	case 17:
		if x >= 61 {
			return 4
		}
		if x >= 31 {
			return 2
		}
		if x <= -31 {
			return 3
		}
		return 1
	case 18:
		if y >= 91 {
			return 1
		}
		if y >= 61 {
			return 2
		}
		if y >= 31 {
			return 3
		}
		if y <= -51 {
			return 5
		}
		if x >= 51 {
			return 7
		}
		if x <= -51 {
			return 6
		}
		return 4
	case 19:
		left, right, up, down = 70, 70, 70, 70
	case 20:
		if y <= -31 {
			return 2
		}
		if y >= 31 {
			return 3
		}
		return 1
	case 21:
		if x >= 9 {
			return 2
		}
		if x <= -25 {
			return 4
		}
		if x <= -13 {
			return 3
		}
		return 1
	case 22, 25:
		left, right, up, down = 45, 45, 45, 45
	case 23:
		left, right, up, down = 55, 55, 35, 35
	case 24:
		left, right, up, down = 15, 15, 17, 17
	}
	col, row := 1, 1
	if x < -left {
		col = 0
	} else if x > right {
		col = 2
	}
	if y < -up {
		row = 0
	} else if y > down {
		row = 2
	}
	dir := [3][3]int{{2, 1, 8}, {3, 0, 7}, {4, 5, 6}}[row][col]
	if mode == 2 {
		if dir == 0 {
			return 13
		}
		return dir
	}
	return [...]int{1, 2, 9, 8, 7, 6, 5, 4, 3}[dir]
}

func clinicReturn(mode, k int) int {
	switch mode {
	case 1:
		if k == 2 {
			return 2
		}
		if k == 4 {
			return 3
		}
		return 1
	case 2:
		if k >= 4 && k <= 6 {
			return 5
		}
		return 4
	case 4:
		if k == 2 || k == 8 || k == 9 {
			return 1
		}
		if k == 1 || k == 3 || k == 7 {
			return 2
		}
		return 3
	case 5:
		if k == 2 || k == 8 || k == 9 {
			return 4
		}
		return 5
	case 6:
		if k >= 5 && k <= 7 {
			return 2
		}
		return 1
	case 7:
		return 3
	case 8, 13:
		if k == 2 || k == 3 || k == 9 {
			return 1
		}
		if k == 1 || k == 4 || k == 8 {
			return 2
		}
		return 3
	case 9, 23:
		return 4
	case 11, 21:
		return 7
	case 15, 20, 25:
		return 6
	case 16:
		if k >= 5 && k <= 7 {
			return 8
		}
		return 7
	case 17:
		if k == 1 || k == 3 {
			return 6
		}
		return 7
	case 18, 22:
		return 8
	case 19:
		return 9
	case 24:
		return 5
	}
	return 0
}
