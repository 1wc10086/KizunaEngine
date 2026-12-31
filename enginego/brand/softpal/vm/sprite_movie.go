package vm

const (
	SpriteMoviePlaying int32 = 1
	SpriteMovieStopped int32 = 2
	SpriteMovieFinished int32 = 4
)

// SpriteMovie is the script-visible transport. Decoder handles and recent
// frames belong to the session and are replaced whenever a slot is reused.
type SpriteMovie struct {
	State int32
	LoopMode int32
	LoopStart, LoopEnd uint32
	ActiveEnd uint32
	Position uint32
	Restart uint32
	Volume int32
	Locked bool
	InitialX, InitialY int32
	ExtendedPlacement bool
}

func (m *Machine) spriteMovieExt(index uint16, a *Assets) (Outcome, bool) {
	count := 1
	if index == 1 {
		count = 8
	} else if index == 6 {
		count = 2
	}
	args := m.popArgs(count)
	if len(args) != count {
		return blockOutcome(), true
	}
	slot := args[0]
	if index == 1 {
		slot = args[1]
		played := int32(0)
		if slot >= 0 && slot < 128 {
			m.spriteSet(args[:5], a)
			if movie := m.spriteMovie(slot); movie != nil {
				movie.LoopMode = args[5]
				movie.LoopStart, movie.LoopEnd = uint32(max(0, args[6])), uint32(max(0, args[7]))
				movie.State = SpriteMoviePlaying
				played = 1
			}
		}
		if a.Registered {
			if m.SkipState != 0 {
				played = 1
			}
			return valueOutcome(played), true
		}
		return continueOutcome(), true
	}
	if index == 2 {
		m.Stack = append(m.Stack, slot)
		m.spriteExt(5, a)
		return continueOutcome(), true
	}
	if movie := m.spriteMovie(slot); movie != nil {
		switch index {
		case 3:
			movie.LoopMode = 0
			if !m.SpriteMovieWaitReady(slot) {
				return waitOutcome(1, Wait{Kind: WaitSpriteMovie, N: slot}), true
			}
		case 4, 5:
			movie.Locked = index == 4
		case 6:
			movie.LoopMode, movie.State = args[1], SpriteMoviePlaying
		case 7:
			if movie.State == SpriteMoviePlaying {
				movie.State = SpriteMovieStopped
			}
		}
	}
	return continueOutcome(), true
}

func (m *Machine) spriteMovie(slot int32) *SpriteMovie {
	if sp := m.spriteAt(slot); sp != nil {
		return sp.Movie
	}
	return nil
}

func (m *Machine) SpriteMovieWaitReady(slot int32) bool {
	movie := m.spriteMovie(slot)
	return movie == nil || movie.State&SpriteMovieFinished != 0 || m.SkipState != 0
}

// SetSpriteMovieSize resolves placement using the decoder's unscaled size.
// Preserve any offsets applied by script before the first frame arrived.
func (m *Machine) SetSpriteMovieSize(sp *Sprite, width, height, stageWidth, stageHeight int32) {
	if sp.Width == 0 && sp.Height == 0 {
		movie := sp.Movie
		layout := ImageLayout{Width: width, Height: height, CellWidth: width, CellHeight: height}
		x, y := spritePosition(movie.InitialX, movie.InitialY, movie.ExtendedPlacement, layout, stageWidth, stageHeight)
		sp.X, sp.Y = sp.X+x-movie.InitialX, sp.Y+y-movie.InitialY
	}
	sp.Width, sp.Height, sp.CellWidth, sp.CellHeight = width, height, width, height
}
