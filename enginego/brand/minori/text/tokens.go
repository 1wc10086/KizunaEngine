package text

import (
	"strings"
	"unicode/utf8"
)

// BaseToken 是正文中的一个基元字符，可带注音。
type BaseToken struct {
	C    rune
	Ruby string
}

// BodyTokens 把正文切成段落，每段是若干基元。
//
// `\n`、`\N`（以及 `￥n`、`￥N`）分段；`\v`、`\a`、`\p`、`\w`、`\x` 等控制符被
// 丢弃；`{...}` 给前一个基元加上注音，重复的注音只保留第一个。
func BodyTokens(body string) [][]BaseToken {
	out := [][]BaseToken{{}}
	chars := []rune(body)
	for i := 0; i < len(chars); i++ {
		c := chars[i]
		if c == '\\' || c == '￥' {
			if i+1 < len(chars) {
				switch chars[i+1] {
				case 'n', 'N':
					i++
					out = append(out, []BaseToken{})
					continue
				case 'v', 'a', 'p', 'w', 'x':
					i++
					continue
				}
			}
		}
		if c == '{' {
			var ruby []rune
			for i++; i < len(chars); i++ {
				if chars[i] == '}' {
					break
				}
				ruby = append(ruby, chars[i])
			}
			if seg := out[len(out)-1]; len(seg) > 0 && seg[len(seg)-1].Ruby == "" {
				seg[len(seg)-1].Ruby = string(ruby)
			}
			continue
		}
		out[len(out)-1] = append(out[len(out)-1], BaseToken{C: c})
	}
	return out
}

// VisibleChars 返回去掉控制符和注音后的可见字数。
func VisibleChars(text string) int {
	n := 0
	for _, seg := range BodyTokens(text) {
		n += len(seg)
	}
	return n
}

// PlainText 返回去掉控制符和注音后的正文，换行折成空格。
func PlainText(text string) string {
	segments := BodyTokens(text)
	parts := make([]string, len(segments))
	for i, seg := range segments {
		var b strings.Builder
		for _, t := range seg {
			b.WriteRune(t.C)
		}
		parts[i] = b.String()
	}
	return strings.Join(parts, " ")
}

// PausePoints 返回正文里 `\p`（点击后接着显示）前面的可见字数，按出现顺序。
func PausePoints(text string) []int {
	var out []int
	var prev rune
	hasPrev := false
	for i, c := range text {
		if c == 'p' && hasPrev && (prev == '\\' || prev == '￥') {
			start := i - utf8.RuneLen(prev)
			out = append(out, VisibleChars(text[:start]))
			hasPrev = false
			continue
		}
		if hasPrev && (prev == '\\' || prev == '￥') {
			hasPrev = false
		} else {
			prev = c
			hasPrev = true
		}
	}
	return out
}
