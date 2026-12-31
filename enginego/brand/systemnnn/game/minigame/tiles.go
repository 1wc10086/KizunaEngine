package minigame

func (b *Board) moveTiles(horizontal bool) {
	b.MovingTo = make([]int, len(b.Cells))
	distance := 0
	if horizontal {
		for y := 0; y < b.Rows; y++ {
			to := 0
			for x := 0; x < b.Columns; x++ {
				i := y*b.Columns + x
				if b.Cells[i] >= 0 {
					b.MovingTo[i] = y*b.Columns + to
					distance = max(distance, (x-to)*b.tileWidth)
					to++
				}
			}
		}
		b.begin(ShiftTiles, acceleratedFrames(distance))
		return
	}
	for x := 0; x < b.Columns; x++ {
		to := b.Rows - 1
		for y := b.Rows - 1; y >= 0; y-- {
			i := y*b.Columns + x
			if b.Cells[i] >= 0 {
				b.MovingTo[i] = to*b.Columns + x
				distance = max(distance, (to-y)*b.tileHeight)
				to--
			}
		}
	}
	b.begin(FallTiles, acceleratedFrames(distance))
}
func (b *Board) hasBottomGap() bool {
	for i := len(b.Cells) - b.Columns; i+1 < len(b.Cells); i++ {
		if b.Cells[i] < 0 && b.Cells[i+1] >= 0 {
			return true
		}
	}
	return false
}
func (b *Board) commitMoves() {
	result := make([]int, len(b.Cells))
	fill(result, None)
	for i, c := range b.Cells {
		if c >= 0 {
			result[b.MovingTo[i]] = c
		}
	}
	b.Cells = result
}
func (b *Board) eraseSkewer() {
	removed := make([]int, 0, len(b.Erasing)-1)
	for i, at := range b.Erasing {
		if i+1 < len(b.Erasing) {
			removed = append(removed, b.Cells[at])
		}
		b.remove(at)
	}
	var remaining [36]int
	for _, v := range b.Cells {
		if v >= 0 {
			remaining[v/4]++
		}
	}
	for group, count := range remaining {
		if count != 1 {
			continue
		}
		for _, v := range removed {
			if v >= 0 && v/4 == group {
				b.orphans = append(b.orphans, v)
				break
			}
		}
	}
}
func (b *Board) startReturn() bool {
	if len(b.orphans) == 0 {
		return false
	}
	b.Incoming = make([]int, b.Columns)
	fill(b.Incoming, None)
	distance := 0
	for len(b.orphans) > 0 {
		start := b.random.Intn(b.Columns)
		chosen := -1
		for i := 0; i < b.Columns; i++ {
			col := (start + i) % b.Columns
			if b.Cells[col] == None && b.Incoming[col] == None {
				chosen = col
				break
			}
		}
		if chosen < 0 {
			break
		}
		b.Incoming[chosen], b.orphans = b.orphans[0], b.orphans[1:]
		distance = max(distance, b.EmptyTopRows(chosen)*b.tileHeight)
	}
	if distance == 0 {
		b.orphans = nil
		return false
	}
	b.begin(ReturnTiles, acceleratedFrames(distance))
	return true
}
func (b *Board) EmptyTopRows(col int) int {
	row := 0
	for row < b.Rows && b.Cells[row*b.Columns+col] == None {
		row++
	}
	return row
}
func Distance(frames int) int { return frames * (frames + 1) / 2 }
func acceleratedFrames(distance int) int {
	frames := 1
	for Distance(frames) < distance {
		frames++
	}
	return frames
}
func (b *Board) findPair() bool {
	for i := range b.Cells {
		if b.Exposed(i) {
			for j := i + 1; j < len(b.Cells); j++ {
				if b.Exposed(j) && b.matches(i, j) {
					return true
				}
			}
		}
	}
	return false
}
func (b *Board) empty() bool {
	for _, v := range b.Cells {
		if v >= 0 {
			return false
		}
	}
	return true
}
func (b *Board) canCompact() bool {
	gap := false
	for _, v := range b.Cells {
		if v == None {
			gap = true
		} else if gap {
			return true
		}
	}
	return false
}
func (b *Board) checkEnd() {
	b.Cleared = b.empty() && (b.Type != Monte || len(b.Stock) == 0)
	if b.Cleared {
		return
	}
	if b.Type == Golf {
		if len(b.Stock) > 0 {
			return
		}
		for i, v := range b.Cells {
			if b.Exposed(i) && b.golfMatches(v) {
				return
			}
		}
	} else {
		if b.Type == Monte && (b.canCompact() || b.Cells[len(b.Cells)-1] == None && len(b.Stock) > 0) {
			return
		}
		if b.Type == Pyramid {
			waste := b.WasteCard(false)
			if len(b.Stock) > 0 || b.redeals > 0 && waste >= 0 || waste >= 0 && waste%13 == 12 {
				return
			}
			for i, v := range b.Cells {
				if b.Exposed(i) && (v%13 == 12 || waste >= 0 && b.matches(i, Waste)) {
					return
				}
			}
		}
		if b.findPair() {
			return
		}
	}
	b.GameOver = true
}
