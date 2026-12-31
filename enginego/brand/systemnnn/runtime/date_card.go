package runtime

import "fmt"

// DateMode is the original date-card panel mode.
const DateMode = 50

// DateValues are the four script variables the date card displays.
type DateValues struct {
	Moon          int
	RemainingDays int
	Easy          int
	Power         int
}

// DateInput is one frame batch of input for the date card clock.
type DateInput struct {
	Frames  uint
	Click   bool
	Confirm bool
}

// Blit is one original 800x600 sprite draw record.
type Blit struct {
	Asset  string
	X, Y   int
	SX, SY int
	W, H   int
	Flip   bool
}

// DateOutput is the rendered date-card draw list.
type DateOutput struct {
	Mode         int
	Finished     bool
	Blits        []Blit
	BlackPercent int
}

// DateState is the serializable date-card clock.
type DateState struct {
	Values    DateValues
	Count     int
	FadeIn    int
	FadeOut   int
	ExitDelay int
	Pulse     int
	Finished  bool
}

// DateReadVariable reads a script variable by original CP932 name.
type DateReadVariable func(name string) (int, bool)

var dateVariableNames = [4]string{
	"\x8c\x8e\x97\xee",                                         // 月齢
	"\x8e\x63\x82\xe8\x93\xfa\x90\x94",                         // 残り日数
	"\x83\x43\x81\x5b\x83\x57\x81\x5b\x83\x82\x81\x5b\x83\x68", // イージーモード
	"\x82\xb5\x82\xb8\x82\xe9\x8e\x78\x94\x7a\x93\x78",         // しずる支配度
}

// DateVariableNames returns the four bloodv7 callback bindings.
func DateVariableNames() [4]string { return dateVariableNames }

// ReadDateValues reads and validates the date variables.
func ReadDateValues(read DateReadVariable) (DateValues, bool) {
	if read == nil {
		return DateValues{}, false
	}
	var values [4]int
	for i, name := range dateVariableNames {
		value, ok := read(name)
		if !ok {
			return DateValues{}, false
		}
		values[i] = value
	}
	result := DateValues{Moon: values[0], RemainingDays: values[1], Easy: values[2], Power: values[3]}
	if !dateValid(result) {
		return DateValues{}, false
	}
	return result, true
}

func dateValid(values DateValues) bool {
	return values.Moon >= 1 && values.Moon <= 10 &&
		(values.Easy != 1 || (values.RemainingDays >= 0 && values.RemainingDays <= 99 && values.Power >= 0))
}

// DateCard is the animation clock and draw list of the date panel.
type DateCard struct {
	state DateState
}

// NewDateCard creates a card for valid values, or false.
func NewDateCard(values DateValues) (*DateCard, bool) {
	if !dateValid(values) {
		return nil, false
	}
	card := &DateCard{state: DateState{Values: values, Count: -1, FadeIn: 10, FadeOut: -1, Pulse: -1}}
	return card, true
}

// RestoreDateCard validates a saved clock, or returns false.
func RestoreDateCard(state DateState) (*DateCard, bool) {
	if !dateValid(state.Values) || state.Count < -1 || state.Count > 40 ||
		state.FadeIn < 0 || state.FadeIn > 10 || state.FadeOut < -1 || state.FadeOut > 10 ||
		state.ExitDelay < 0 || state.ExitDelay > 11 || state.Pulse < -1 || state.Pulse > 15 ||
		(state.FadeOut >= 0 && state.FadeIn != 0) ||
		(state.Finished && (state.FadeOut != 10 || state.ExitDelay != 11)) {
		return nil, false
	}
	return &DateCard{state: state}, true
}

// State returns the clock state.
func (c *DateCard) State() DateState { return c.state }

// Advance advances original game frames. Rendering may be repeated without
// changing the clock; neither calls the script nor touches game variables.
func (c *DateCard) Advance(input DateInput) {
	// 418f30 calls the common clock before its own hold counter. The ten-frame
	// entrance is included in the hold. Exit completion uses >10, not >=10.
	for frame := uint(0); frame < input.Frames && !c.state.Finished; frame++ {
		c.state.Pulse = (c.state.Pulse + 1) % 16
		if c.state.FadeIn > 0 {
			c.state.FadeIn--
		}
		if c.state.FadeOut >= 0 {
			if c.state.FadeOut+1 < 10 {
				c.state.FadeOut++
			} else {
				c.state.FadeOut = 10
			}
			if c.state.ExitDelay > 10 {
				c.state.Finished = true
			} else {
				c.state.ExitDelay++
			}
			continue
		}
		c.state.Count++
		if c.state.Count >= 40 || (frame == 0 && (input.Click || input.Confirm)) {
			c.state.FadeIn = 0
			c.state.FadeOut = 0
			c.state.ExitDelay = 0
		}
	}
}

func appendBlit(output *[]Blit, assetName string, x, y, sx, sy, w, h int) {
	*output = append(*output, Blit{Asset: assetName, X: x, Y: y, SX: sx, SY: sy, W: w, H: h, Flip: true})
}

// AppendRemainingDays appends the remaining-days digits. 99 is the game's
// infinity symbol, not a pair of numeric digits.
func AppendRemainingDays(output *[]Blit, days int, small bool) {
	if days < 0 || days > 99 {
		return
	}
	if days == 99 {
		if small {
			appendBlit(output, "sys/ta_mugen01", 59, 70, 0, 0, 23, 24)
		} else {
			appendBlit(output, "sys/ta_mugen02", 442, 233, 0, 0, 40, 70)
		}
		return
	}
	tens, ones := days/10, days%10
	x, y, w, h, gap := 432, 231, 32, 62, 28
	name := "sys/ta_font_02"
	if small {
		x, y, w, h, gap = 59, 70, 12, 24, 11
		name = "sys/ta_font_01"
	}
	if tens != 0 {
		appendBlit(output, name, x, y, w*tens, 0, w, h)
	}
	offset := 0
	if tens != 0 {
		offset = gap
	}
	appendBlit(output, name, x+offset, y, w*ones, 0, w, h)
}

// AppendPower appends the blood-power portrait and pulsing bar.
func AppendPower(output *[]Blit, power, pulse int) {
	// Original 800x600 layout records 58..60; eight rows pulse 0..7..0.
	if power < 0 {
		return
	}
	portrait := "01"
	if power >= 71 {
		portrait = "03"
	} else if power >= 36 {
		portrait = "02"
	}
	appendBlit(output, "sys/ta_bloodpowpt"+portrait, 0, 448, 0, 0, 223, 152)
	appendBlit(output, "sys/ta_bloodpower01", 164, 490, 0, 0, 467, 103)
	phase := pulse % 16
	if phase < 0 {
		phase = 0
	}
	row := phase
	if phase >= 8 {
		row = 15 - phase
	}
	bar := power
	if bar > 100 {
		bar = 100
	}
	appendBlit(output, "sys/ta_bloodbar01", 204, 514, 0, row*56, bar*4, 56)
}

// Render builds the draw list without changing the clock.
func (c *DateCard) Render() DateOutput {
	out := DateOutput{Mode: DateMode, Finished: c.state.Finished}
	background := "sys/day_bg01"
	if c.state.Values.Moon == 10 {
		background = "sys/day_bg02"
	}
	out.Blits = append(out.Blits, Blit{Asset: background, W: 800, H: 600})
	moon := fmt.Sprintf("sys/ta_day_moon%02d", c.state.Values.Moon)
	appendBlit(&out.Blits, moon, 250, 120, 0, 0, 300, 300)
	if c.state.Values.Easy == 1 {
		appendBlit(&out.Blits, "sys/ta_day_pt01", 298, 233, 0, 0, 140, 70)
		AppendRemainingDays(&out.Blits, c.state.Values.RemainingDays, false)
		AppendPower(&out.Blits, c.state.Values.Power, c.state.Pulse)
	}
	if c.state.FadeIn > 0 {
		out.BlackPercent = c.state.FadeIn * 10
	} else {
		out.BlackPercent = c.state.FadeOut * 10
		if out.BlackPercent < 0 {
			out.BlackPercent = 0
		}
	}
	return out
}
