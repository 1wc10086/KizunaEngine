package format

import "time"

// ANM v1 stores the timeline in authoring order and the pictures in
// filename order. The final DWORD of a cue links these two tables.
type GameSysAnimation struct {
	cues []gameSysCue
	images [][]byte
	duration time.Duration
	loop bool
}

type gameSysCue struct {
	index, x, y int
	end time.Duration
}

func ParseGameSysAnimation(data []byte) (*GameSysAnimation, error) {
	if len(data) < 12 || string(data[:4]) != "\x03ANM" || imgI32(data, 4) != 1 {
		return nil, imgErrHeader
	}
	a := &GameSysAnimation{}
	count := imgI32(data, 8)
	if count < 1 || count > 4096 {
		return nil, imgErrHeader
	}
	data = data[12:]
	for range count {
		if len(data) < 37 || len(data) < 37+int(data[4]) {
			return nil, imgErrShort
		}
		meta := data[5+int(data[4]):]
		data = meta[32:]
		ticks := imgI32(meta, 16)
		if ticks < 0 {
			a.loop = ticks == -1 || ticks == -2
			continue
		}
		if ticks > 60000 {
			return nil, imgErrHeader
		}
		a.duration += time.Duration(max(1,ticks))*10*time.Millisecond
		a.cues = append(a.cues, gameSysCue{imgI32(meta, 28), imgI32(meta, 20)-imgI32(meta, 0), imgI32(meta, 24)-imgI32(meta, 4), a.duration})
	}
	if len(data) < 4 || len(a.cues) == 0 {
		return nil, imgErrShort
	}
	total := imgI32(data, 0)
	if total < 1 || total > 4096 {
		return nil, imgErrHeader
	}
	data = data[4:]
	for range total {
		if len(data) < 17 || len(data) < 17+int(data[0]) {
			return nil, imgErrShort
		}
		header := data[1+int(data[0]):]
		size := imgI32(header, 12)
		if size < 10 || size > len(header)-16 {
			return nil, imgErrShort
		}
		block := header[16:16+size]
		if imgI16(block, 0) != 1 || imgI32(block, 2) != size-10 || imgI32(block, 6) <= 0 || imgI32(block, 6) > gameSysMaxEntry {
			return nil, imgErrHeader
		}
		a.images = append(a.images, block)
		data = header[16+size:]
	}
	for _, c := range a.cues {
		if c.index < 0 || c.index >= total {
			return nil, imgErrHeader
		}
	}
	return a, nil
}

func (a *GameSysAnimation) Cue(elapsed time.Duration) (int, time.Duration) {
	if a.loop {
		elapsed %= a.duration
	}
	for i, c := range a.cues {
		if elapsed < c.end {
			return i, c.end-elapsed
		}
	}
	return len(a.cues)-1, 0
}

func (a *GameSysAnimation) Picture(index int) (*Image, error) {
	if index < 0 || index >= len(a.cues) {
		return nil, imgErrHeader
	}
	c := a.cues[index]
	img, err := decodeAPSData(a.images[c.index], 0, true)
	if err != nil {
		return nil, err
	}
	img.OffsetX, img.OffsetY = c.x, c.y
	return img, nil
}
