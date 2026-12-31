package session

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The script stores the annotation before its base glyph (<reading>字).
// Progress, history search and accessibility all operate on body glyphs;
// only the presentation keeps the ruby spans.
func bodyText(text string) string {
	if !strings.ContainsRune(text,'<') {return text}
	var b strings.Builder
	for text!="" {
		at:=strings.IndexByte(text,'<')
		if at<0 {b.WriteString(text);break}
		b.WriteString(text[:at])
		text=text[at:]
		end:=strings.IndexByte(text,'>')
		if end<=1 {b.WriteByte('<');text=text[1:];continue}
		text=text[end+1:]
	}
	return b.String()
}

func glyphCount(text string) int {
	return displayGlyphCount(displayText(text))
}

func displayGlyphCount(body string) int {
	return utf8.RuneCountInString(body)-strings.Count(body,"\n")
}

// inlineWait returns the native text-timer delay at a body-glyph boundary.
// Skip controls when counting, including ruby markup and CP932 line splits.
func inlineWait(text string, glyph int) time.Duration {
	if !strings.Contains(text,"[wait ") {return 0}
	for {
		i:=strings.Index(text,"[wait ")
		if i<0 {return 0}
		before:=glyphCount(text[:i])
		end:=strings.IndexByte(text[i:],']')
		if end<0 || before>glyph {return 0}
		if before==glyph {
			ms,_:=strconv.Atoi(text[i+6:i+end])
			return time.Duration(min(200,max(0,ms)))*30*time.Millisecond
		}
		text=text[i+end+1:]
		glyph-=before
	}
}

type glyphDirective struct {
	at int
	graphic string
}

// A graphic directive lives between body glyphs. Track its visible position
// once; counting UTF-8 bytes here would jump past the cue in Japanese text.
func graphicCues(text string) []glyphDirective {
	var out []glyphDirective
	for i := 0; i < len(text); {
		start := strings.Index(text[i:], "[gra ")
		if start < 0 {
			break
		}
		start += i
		end := strings.IndexByte(text[start+5:], ']')
		if end < 0 {
			break
		}
		end += start+5
		out = append(out, glyphDirective{glyphCount(text[:start]), strings.TrimSpace(text[start+5:end])})
		i = end+1
	}
	return out
}

func displayText(text string) string {
	if !strings.Contains(text,"[wait ") && !strings.Contains(text, "[gra ") {return bodyText(text)}
	var b strings.Builder
	for {
		i:=strings.Index(text,"[wait ")
		if g := strings.Index(text,"[gra "); g >= 0 && (i < 0 || g < i) {
			i = g
		}
		if i<0 {b.WriteString(text);break}
		end:=strings.IndexByte(text[i:],']')
		if end<0 {b.WriteString(text);break}
		b.WriteString(text[:i]);text=text[i+end+1:]
	}
	return bodyText(b.String())
}
