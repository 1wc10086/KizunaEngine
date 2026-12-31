// Package script runs Marble's scenario records. Program counters are byte
// offsets in the decrypted entry (the original save/rewind unit), not
// positions in the text decoded from CP932 or UTF-8.
package script

import (
	"fmt"
	"strings"
)

type Kind uint8

const (
	KindUnknown Kind = iota
	KindText
	KindImage
	KindAudio
	KindVideo
	KindUIFlow
	KindVar
	KindChoice
	KindSystem
)

type Instruction struct {
	File   string
	Offset int
	Line   int
	Name   string
	Args   string
	Kind   Kind
}

type branch struct {
	pc   int
	text string
	cond string
}

type block struct {
	arms  []branch
	after int
}

type program struct {
	name      string
	size      int
	code      []Instruction
	byOffset  map[int]int
	labels    map[string]int
	blocks    map[int]block
	endBranch map[int]int
}

func fileKey(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	return strings.TrimSuffix(name, ".s")
}

func labelKey(name string) string { return strings.ToUpper(strings.TrimSpace(name)) }

func parse(name string, data []byte) (*program, error) {
	if len(data) == 0 || len(data) > 16<<20 {
		return nil, fmt.Errorf("marble: scenario %q with invalid size %d", name, len(data))
	}
	p := &program{name: name, size: len(data), byOffset: make(map[int]int), labels: make(map[string]int),
		blocks: make(map[int]block), endBranch: make(map[int]int)}
	for _, record := range Records(data) {
		row := parseRecord(name, record.Offset, record.Line, record.Text)
		pc := len(p.code)
		p.byOffset[record.Offset] = pc
		p.code = append(p.code, row)
		label := row.Args
		isLabel := row.Name == ":label"
		if row.Name == "{" {
			// L0043C214 scans for ':' before comparing the entire label to
			// the next NUL. VAL1 embeds a target in an arm as `{:SELECT_1`.
			label, isLabel = strings.CutPrefix(label, ":")
		}
		if isLabel {
			key := labelKey(label)
			if _, ok := p.labels[key]; !ok {
				p.labels[key] = pc + 1
			}
		}
	}
	p.byOffset[len(data)] = len(p.code)
	// In this engine braces are separators, not opening delimiters of a
	// balanced tree. Every command searches for the first following '}'. SC05
	// relies on this: two label-entry switches share one closing record.
	closer := len(p.code)
	var arms []int
	for i := len(p.code) - 1; i >= 0; i-- {
		row := p.code[i]
		switch row.Name {
		case "}":
			closer, arms = i, arms[:0]
		case "{":
			arms = append(arms, i)
			p.endBranch[i] = min(closer+1, len(p.code))
		case "*select", "@select", "*switch", "@switch", "*clickmap", "@clickmap", "*cjmp", "@cjmp":
			b := block{after: min(closer+1, len(p.code))}
			for j := len(arms) - 1; j >= 0; j-- {
				a := p.code[arms[j]]
				cond, tail, err := conditionPrefix(a.Args)
				if err != nil {
					return nil, a.errorf("%v", err)
				}
				b.arms = append(b.arms, branch{pc: arms[j] + 1, text: tail, cond: cond})
			}
			p.blocks[i] = b
		}
	}
	return p, nil
}

func (in Instruction) errorf(format string, args ...any) error {
	return fmt.Errorf("marble: %s:%d (byte %d): %s", in.File, in.Line, in.Offset, fmt.Sprintf(format, args...))
}

func parseRecord(file string, off, line int, raw string) Instruction {
	in := Instruction{File: file, Offset: off, Line: line}
	row := strings.Trim(raw, " \t\r\n")
	if row == "" || row[0] == ';' {
		return in
	}
	in.Args = strings.TrimSpace(row[1:])
	switch row[0] {
	case ':':
		in.Name = ":label"
	case '{', '}':
		in.Name = row[:1]
	case '!':
		in.Name, in.Kind = "!", KindVar
	case '>':
		in.Name, in.Kind = "speaker", KindText
	case '\\':
		in.Name, in.Args, in.Kind = "page", row, KindText
	case '*', '@':
		end := strings.IndexAny(row, " \t")
		if end < 0 {
			end = len(row)
		}
		in.Name, in.Args = strings.ToLower(row[:end]), strings.TrimSpace(row[end:])
		in.Kind = commandKind(in.Name[1:])
	default:
		in.Name, in.Args, in.Kind = "text", row, KindText
	}
	return in
}

func commandKind(name string) Kind {
	switch name {
	case "gra", "grb", "bg", "spr", "clrb", "partsload", "bg_anim", "shake", "effect", "fix", "update", "roll", "sroll", "scroll", "anim", "ovr", "wipeset", "efxanim", "obj_load", "obj_fix", "obj_del", "obj_b_make", "obj_b_reset", "obj_b_set", "obj_b_show", "obj_b_end":
		return KindImage
	case "music", "se", "seloop", "seoff", "voice", "cv", "vend", "wait_v_end":
		return KindAudio
	case "movie":
		return KindVideo
	case "go", "if", "call", "end", "chain", "switch", "cjmp", "backto":
		return KindUIFlow
	case "calc", "ptset", "string":
		return KindVar
	case "select", "clickmap", "map", "seltree":
		return KindChoice
	case "mark", "sleep", "gameinit", "gameclr", "setname", "mode", "direct", "special", "save", "load", "break", "win_open", "win_close", "tw_set", "title", "viewer", "rec", "exitgame", "exit", "kaisou", "chgprm", "cgfull", "obj_":
		return KindSystem
	default:
		return KindUnknown
	}
}

func conditionPrefix(s string) (condition, tail string, err error) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "(") {
		return "", s, nil
	}
	depth := 0
	for i, c := range s {
		switch c {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return s[1:i], strings.TrimSpace(s[i+1:]), nil
			}
		}
	}
	return "", "", fmt.Errorf("unfinished condition %q", s)
}
