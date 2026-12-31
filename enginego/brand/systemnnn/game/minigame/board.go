// Package minigame ports the numbered SystemNNN CAllMiniGame boards.
// Positions and animation boundaries are kept separate from the panel renderer.
package minigame

import (
	"math/rand"
	"slices"
)

const (
	Puzzle = iota + 1
	Change
	Paint
	Cross
	Slide
	Monte
	Pyramid
	Golf
	Nikaku
	Kushi
)
const (
	None             = -1
	Waste            = -2
	RemovedTile      = -3
	TravelFrames     = 15
	TurnFrames       = 10
	ConnectionFrames = 10
	HintFrames       = 29
)

type Phase uint8

const (
	Idle Phase = iota
	Deal
	Compact
	Refill
	RemoveCards
	CollectCard
	TurnCard
	Recycle
	RevealTiles
	ConnectTiles
	EraseTiles
	FallTiles
	ShiftTiles
	ReturnTiles
)

type Board struct {
	Type, Columns, Rows                     int
	Cells, DealOrder                        []int
	Stock, WastePile                        []int
	Selected, Held, Hints, HintRemaining    int
	Hint                                    []bool
	Cleared, GameOver                       bool
	Phase                                   Phase
	Frame, Limit, FirstDealt, TurningCard   int
	MovingTo, Erasing, Connection, Incoming []int
	Sound                                   string
	tileWidth, tileHeight, redeals          int
	orphans                                 []int
	random                                  *rand.Rand
}

func New(kind int, random *rand.Rand, tileWidth, tileHeight int) *Board {
	b := &Board{Type: kind, Columns: 4, Selected: None, Held: None, Hints: 6, redeals: 1, random: random, tileWidth: tileWidth, tileHeight: tileHeight}
	switch kind {
	case Puzzle:
		b.Columns = 3
	case Cross:
		b.Columns = 8
	case Monte:
		b.Columns = 6
	case Pyramid, Golf:
		b.Columns = 7
	case Nikaku, Kushi:
		b.Columns = 18
	}
	b.Rows = b.Columns
	switch kind {
	case Cross, Nikaku, Kushi:
		b.Rows = 8
	case Monte:
		b.Rows = 4
	case Golf:
		b.Rows = 5
	}
	size := b.Columns * b.Rows
	if kind == Puzzle {
		size = 27
	}
	if kind == Paint {
		size = 0
	}
	b.Cells = make([]int, size)
	fill(b.Cells, None)
	switch kind {
	case Puzzle:
		copy(b.Cells[9:], random.Perm(18))
	case Change:
		copy(b.Cells, random.Perm(16))
	case Cross:
		fill(b.Cells, 0)
		for range 12 {
			b.reverseCross(random.Intn(size))
		}
	case Slide:
		for i := range b.Cells {
			b.Cells[i] = i
		}
		edges := [...]int{1, 2, 13, 14, 4, 8, 7, 11}
		for range 12 {
			b.slide(edges[random.Intn(len(edges))])
		}
	case Monte, Pyramid, Golf:
		b.makeDealOrder()
		deck := b.shuffle(52+2*truth(kind == Golf), true)
		take := func() int { n := len(deck) - 1; v := deck[n]; deck = deck[:n]; return v }
		if kind == Golf {
			b.WastePile = append(b.WastePile, take())
		}
		for _, slot := range b.DealOrder {
			b.Cells[slot] = take()
		}
		for len(deck) > 0 {
			b.Stock = append(b.Stock, take())
		}
		b.begin(Deal, len(b.DealOrder)+TravelFrames)
	case Nikaku, Kushi:
		copy(b.Cells, b.shuffle(size, false))
		if !b.findPair() {
			neighbor := 1
			if kind == Kushi {
				neighbor = b.Columns - 1
			}
			for i := 1; i < size; i++ {
				if b.Cells[i]/4 == b.Cells[0]/4 {
					b.Cells[neighbor], b.Cells[i] = b.Cells[i], b.Cells[neighbor]
					break
				}
			}
		}
		b.begin(RevealTiles, size+1)
	}
	return b
}
func truth(b bool) int {
	if b {
		return 1
	}
	return 0
}
func fill(list []int, v int) {
	for i := range list {
		list[i] = v
	}
}
func (b *Board) makeDealOrder() {
	if b.Type == Golf {
		for x := 0; x < b.Columns; x++ {
			for y := 0; y < b.Rows; y++ {
				b.DealOrder = append(b.DealOrder, y*b.Columns+x)
			}
		}
		return
	}
	for y := 0; y < b.Rows; y++ {
		width := b.Columns
		if b.Type == Pyramid {
			width = y + 1
		}
		for x := 0; x < width; x++ {
			b.DealOrder = append(b.DealOrder, y*b.Columns+x)
		}
	}
}
func (b *Board) shuffle(size int, cards bool) []int {
	deck := make([]int, size)
	for i := range deck {
		deck[i] = i
	}
	for i := range deck {
		other := 0
		if cards {
			other = (i + b.random.Intn(size-1)) % size
		} else {
			other = b.random.Intn(size)
		}
		deck[i], deck[other] = deck[other], deck[i]
	}
	return deck
}
func (b *Board) Choose(index int) bool {
	if b.AnimationRunning() || b.Cleared || b.GameOver {
		return false
	}
	if index == Waste {
		return b.Type == Pyramid && len(b.WastePile) > 0 && b.pair(index)
	}
	if index < 0 || index >= len(b.Cells) {
		return false
	}
	switch b.Type {
	case Puzzle, Change:
		if b.Cells[index] == None && b.Held == None {
			return false
		}
		b.Cells[index], b.Held = b.Held, b.Cells[index]
		count := len(b.Cells)
		if b.Type == Puzzle {
			count = 9
		}
		b.Cleared = b.inOrder(count)
	case Cross:
		b.reverseCross(index)
		b.Cleared = true
		for _, v := range b.Cells {
			if v != b.Cells[0] {
				b.Cleared = false
				break
			}
		}
	case Slide:
		if !b.slide(index) {
			return false
		}
		b.Cleared = b.inOrder(len(b.Cells))
	case Golf:
		if !b.Exposed(index) || !b.golfMatches(b.Cells[index]) {
			return false
		}
		b.Erasing = []int{index}
		b.begin(CollectCard, 20)
		return true
	case Monte, Pyramid, Nikaku, Kushi:
		return b.Exposed(index) && b.pair(index)
	default:
		return false
	}
	b.Sound = "Click"
	return true
}
func (b *Board) DrawStock() bool {
	if b.AnimationRunning() || b.Cleared || b.GameOver {
		return false
	}
	switch b.Type {
	case Monte:
		if b.canCompact() {
			b.MovingTo = make([]int, len(b.Cells))
			to := 0
			for i, c := range b.Cells {
				if c >= 0 {
					b.MovingTo[i] = to
					to++
				}
			}
			b.begin(Compact, TravelFrames)
		} else if !b.refill() {
			return false
		}
	case Pyramid, Golf:
		if b.Selected != None {
			return false
		}
		if len(b.Stock) == 0 {
			if b.Type != Pyramid || b.redeals == 0 || len(b.WastePile) == 0 {
				return false
			}
			b.begin(Recycle, len(b.WastePile)+TurnFrames)
		} else {
			b.TurningCard, b.Stock = b.Stock[0], b.Stock[1:]
			b.begin(TurnCard, TurnFrames)
		}
	default:
		return false
	}
	b.Selected = None
	b.Sound = "Click"
	return true
}
func (b *Board) ShowHint() bool {
	if b.Type < Nikaku || b.Hints == 0 || b.AnimationRunning() || b.Cleared || b.GameOver {
		return false
	}
	b.Hint = make([]bool, len(b.Cells))
	for i := range b.Cells {
		if !b.Exposed(i) {
			continue
		}
		for j := i + 1; j < len(b.Cells); j++ {
			if b.Exposed(j) && b.matches(i, j) {
				b.Hint[i], b.Hint[j] = true, true
			}
		}
	}
	b.HintRemaining = HintFrames
	b.Hints--
	b.Selected = None
	return true
}
func (b *Board) DismissHint() bool {
	if b.Hint == nil {
		return false
	}
	b.Hint = nil
	b.HintRemaining = 0
	return true
}
func (b *Board) AnimationRunning() bool { return b.Phase != Idle || b.HintRemaining > 0 }
func (b *Board) PressAnimation() bool {
	switch b.Phase {
	case Idle:
		return false
	case FallTiles, ShiftTiles, ReturnTiles:
		return true
	case RevealTiles, ConnectTiles, EraseTiles:
		b.finish()
	default:
		if b.Frame > 0 {
			b.finish()
		}
	}
	return true
}
func (b *Board) Tick() {
	if b.HintRemaining > 0 {
		b.HintRemaining--
		if b.HintRemaining == 0 {
			b.Hint = nil
		}
		return
	}
	if b.Phase != Idle {
		b.Frame++
		if b.Frame >= b.Limit {
			b.finish()
		}
	}
}
func (b *Board) begin(phase Phase, frames int) {
	b.Phase = phase
	b.Frame = 0
	b.Limit = max(1, frames)
}
func (b *Board) refill() bool {
	if len(b.Stock) == 0 {
		return false
	}
	slot := 0
	for slot < len(b.Cells) && b.Cells[slot] >= 0 {
		slot++
	}
	b.FirstDealt = slot
	for slot < len(b.Cells) && len(b.Stock) > 0 {
		b.Cells[slot], b.Stock = b.Stock[0], b.Stock[1:]
		slot++
	}
	if slot == b.FirstDealt {
		return false
	}
	b.begin(Refill, slot-b.FirstDealt+TravelFrames)
	return true
}
func (b *Board) finish() {
	phase := b.Phase
	b.Phase = Idle
	switch phase {
	case Compact:
		b.commitMoves()
		if b.refill() {
			b.Frame = 1
			return
		}
	case RemoveCards:
		for _, i := range b.Erasing {
			b.remove(i)
		}
	case CollectCard:
		b.WastePile = append(b.WastePile[:0], b.Cells[b.Erasing[0]])
		b.remove(b.Erasing[0])
	case TurnCard:
		if b.Type == Golf {
			b.WastePile = b.WastePile[:0]
		}
		b.WastePile = append(b.WastePile, b.TurningCard)
	case Recycle:
		b.Stock = append(b.Stock, b.WastePile...)
		b.WastePile = b.WastePile[:0]
		b.redeals--
		return
	case ConnectTiles:
		flowers := b.Cells[b.Erasing[0]]/4 >= 34
		for _, i := range b.Erasing {
			b.Cells[i] = RemovedTile
		}
		if flowers && !b.empty() {
			b.begin(EraseTiles, 25)
			return
		}
	case EraseTiles:
		if b.Type == Kushi {
			b.eraseSkewer()
		}
		if !b.empty() {
			b.moveTiles(false)
			return
		}
	case FallTiles:
		b.commitMoves()
		if b.Type == Kushi {
			if b.hasBottomGap() {
				b.moveTiles(true)
				return
			}
			if b.startReturn() {
				return
			}
		}
	case ShiftTiles:
		b.commitMoves()
		if b.startReturn() {
			return
		}
	case ReturnTiles:
		for x, v := range b.Incoming {
			if v >= 0 {
				b.Cells[(b.EmptyTopRows(x)-1)*b.Columns+x] = v
			}
		}
		if b.startReturn() {
			return
		}
	case Refill:
	default:
		return
	}
	b.checkEnd()
}
func (b *Board) Marked(index int) bool { return slices.Contains(b.Erasing, index) }
func (b *Board) WasteCard(beneath bool) int {
	i := len(b.WastePile) - 1 - truth(beneath)
	if i < 0 {
		return None
	}
	return b.WastePile[i]
}
func (b *Board) inOrder(count int) bool {
	for i := 0; i < count; i++ {
		if b.Cells[i] != i {
			return false
		}
	}
	return true
}
func (b *Board) reverseCross(i int) {
	b.Cells[i] ^= 1
	x, y := i%b.Columns, i/b.Columns
	if x > 0 {
		b.Cells[i-1] ^= 1
	}
	if x+1 < b.Columns {
		b.Cells[i+1] ^= 1
	}
	if y > 0 {
		b.Cells[i-b.Columns] ^= 1
	}
	if y+1 < b.Rows {
		b.Cells[i+b.Columns] ^= 1
	}
}
func (b *Board) slide(i int) bool {
	x, y := i%4, i/4
	var delta int
	if x == 1 || x == 2 {
		if y != 0 && y != 3 {
			return false
		}
		delta = 4
		if y != 0 {
			delta = -4
		}
	} else {
		if y == 0 || y == 3 {
			return false
		}
		delta = 1
		if x != 0 {
			delta = -1
		}
	}
	last := b.Cells[i+3*delta]
	for j := 3; j > 0; j-- {
		b.Cells[i+j*delta] = b.Cells[i+(j-1)*delta]
	}
	b.Cells[i] = last
	return true
}
func (b *Board) Exposed(i int) bool {
	if i < 0 || i >= len(b.Cells) || b.Cells[i] < 0 {
		return false
	}
	next := i + b.Columns
	switch b.Type {
	case Pyramid:
		return next >= len(b.Cells) || i%b.Columns < b.Columns-1 && b.Cells[next] == None && b.Cells[next+1] == None
	case Golf:
		return next >= len(b.Cells) || b.Cells[next] == None
	default:
		return true
	}
}
func (b *Board) golfMatches(v int) bool {
	current := b.WasteCard(false)
	diff := (v%13 - current%13 + 13) % 13
	return v >= 52 || current >= 52 || diff == 1 || diff == 12
}
func (b *Board) pair(index int) bool {
	value := b.valueAt(index)
	switch {
	case b.Type == Pyramid && value%13 == 12 && b.Selected == None:
		b.Erasing = []int{index}
		b.begin(RemoveCards, 20)
		b.Sound = "Good"
		return true
	case b.Selected == index:
		b.Selected = None
		if b.Type < Nikaku {
			b.Sound = "Click"
		}
		return true
	case b.Selected == None:
		b.Selected = index
		b.Sound = "Click"
		return true
	case !b.matches(b.Selected, index):
		if b.Type < Nikaku {
			b.Sound = "Bad"
		}
		return false
	}
	b.Erasing = []int{b.Selected, index}
	switch b.Type {
	case Kushi:
		delta := sign(index%b.Columns-b.Selected%b.Columns) + b.Columns*sign(index/b.Columns-b.Selected/b.Columns)
		b.Erasing = make([]int, (index-b.Selected)/delta+1)
		for i := range b.Erasing {
			b.Erasing[i] = b.Selected + i*delta
		}
		b.begin(EraseTiles, 25)
	case Nikaku:
		b.Connection = b.connectionPath(b.Selected, index)
		b.begin(ConnectTiles, (len(b.Connection)/2-1)*(ConnectionFrames+1))
	default:
		b.begin(RemoveCards, 20)
	}
	b.Selected = None
	b.Sound = "Good"
	return true
}
func sign(n int) int {
	if n < 0 {
		return -1
	}
	return truth(n > 0)
}
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
func (b *Board) remove(i int) {
	if i == Waste {
		b.WastePile = b.WastePile[:len(b.WastePile)-1]
	} else {
		b.Cells[i] = None
	}
}
func (b *Board) valueAt(i int) int {
	if i == Waste {
		return b.WasteCard(false)
	}
	return b.Cells[i]
}
func (b *Board) matches(first, second int) bool {
	a, c := b.valueAt(first), b.valueAt(second)
	if b.Type == Pyramid {
		return a%13+c%13 == 11
	}
	dx, dy := abs(first%b.Columns-second%b.Columns), abs(first/b.Columns-second/b.Columns)
	if b.Type == Monte {
		return a%13 == c%13 && dx <= 1 && dy <= 1
	}
	if a/4 != c/4 {
		return false
	}
	if b.Type == Nikaku {
		return b.connectionPath(first, second) != nil
	}
	if dx > 0 && dy > 0 {
		return dx == 1 && dy == 1
	}
	delta := 1
	if dx == 0 {
		delta = b.Columns
	}
	for i := min(first, second) + delta; i < max(first, second); i += delta {
		if b.Cells[i] == None {
			return false
		}
	}
	return true
}
func (b *Board) connectionPath(a, c int) []int {
	x, y, u, v := a%b.Columns, a/b.Columns, c%b.Columns, c/b.Columns
	line := func(x, y, u, v int) bool {
		dx, dy := sign(u-x), sign(v-y)
		for {
			if x >= 0 && x < b.Columns && y >= 0 && y < b.Rows {
				index := y*b.Columns + x
				if index != a && index != c && b.Cells[index] >= 0 {
					return false
				}
			}
			if x == u && y == v {
				return true
			}
			x, y = x+dx, y+dy
		}
	}
	if (x == u || y == v) && line(x, y, u, v) {
		return []int{x, y, u, v}
	}
	if x != u && y != v {
		if line(x, y, x, v) && line(x, v, u, v) {
			return []int{x, y, x, v, u, v}
		}
		if line(x, y, u, y) && line(u, y, u, v) {
			return []int{x, y, u, y, u, v}
		}
	}
	for col := -1; col <= b.Columns; col++ {
		if col != x && col != u && line(x, y, col, y) && line(col, y, col, v) && line(col, v, u, v) {
			return []int{x, y, col, y, col, v, u, v}
		}
	}
	for row := -1; row <= b.Rows; row++ {
		if row != y && row != v && line(x, y, x, row) && line(x, row, u, row) && line(u, row, u, v) {
			return []int{x, y, x, row, u, row, u, v}
		}
	}
	return nil
}
