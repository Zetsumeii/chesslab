package uci

import (
	"strconv"
	"strings"
)

// Bound tells whether a score is exact or only a bound.
type Bound string

const (
	BoundExact Bound = ""
	BoundLower Bound = "lower"
	BoundUpper Bound = "upper"
)

// Score is an engine evaluation. Exactly one of CP or Mate is meaningful:
// Mate != 0 means mate in Mate moves (negative: getting mated), otherwise
// CP is in centipawns. UCI scores are from the side to move's point of view.
type Score struct {
	CP    int
	Mate  int
	Bound Bound
}

// IsMate reports whether the score is a mate score.
func (s Score) IsMate() bool { return s.Mate != 0 }

// Negate returns the score from the other side's point of view.
func (s Score) Negate() Score {
	n := Score{CP: -s.CP, Mate: -s.Mate}
	switch s.Bound {
	case BoundLower:
		n.Bound = BoundUpper
	case BoundUpper:
		n.Bound = BoundLower
	}
	return n
}

// Info is a parsed "info" line. Fields absent from the line keep their
// zero value; HasScore and WDL tell whether those were present.
type Info struct {
	Depth    int
	SelDepth int
	MultiPV  int // 1 when the line doesn't say
	HasScore bool
	Score    Score
	WDL      *[3]int // win/draw/loss per mille, side to move's point of view
	Nodes    int64
	NPS      int64
	TimeMS   int64
	PV       []string
	// Text is the free text of an "info string" line (other fields empty).
	Text string
}

// ParseInfo parses a UCI "info" line. For "info string" lines only Text
// is set. It returns false for lines that aren't info lines. Unknown fields
// are skipped.
func ParseInfo(line string) (Info, bool) {
	f := strings.Fields(line)
	if len(f) < 2 || f[0] != "info" {
		return Info{}, false
	}
	if f[1] == "string" {
		_, text, _ := strings.Cut(line, "string")
		return Info{MultiPV: 1, Text: strings.TrimSpace(text)}, true
	}
	info := Info{MultiPV: 1}
	for i := 1; i < len(f); i++ {
		switch f[i] {
		case "depth":
			info.Depth = atoi(f, &i)
		case "seldepth":
			info.SelDepth = atoi(f, &i)
		case "multipv":
			info.MultiPV = max(1, atoi(f, &i))
		case "nodes":
			info.Nodes = atoi64(f, &i)
		case "nps":
			info.NPS = atoi64(f, &i)
		case "time":
			info.TimeMS = atoi64(f, &i)
		case "score":
			i = parseScore(f, i, &info)
		case "wdl":
			if i+3 < len(f) {
				var w [3]int
				ok := true
				for k := range w {
					n, err := strconv.Atoi(f[i+1+k])
					w[k], ok = n, ok && err == nil
				}
				if ok {
					info.WDL = &w
				}
				i += 3
			}
		case "pv":
			info.PV = append([]string(nil), f[i+1:]...)
			i = len(f)
		case "string":
			// "info string" ends the line.
			i = len(f)
		}
	}
	return info, true
}

// parseScore reads "score cp|mate N [lowerbound|upperbound]" starting at
// f[i] == "score" and returns the index of the last token consumed.
func parseScore(f []string, i int, info *Info) int {
	if i+2 >= len(f) {
		return i
	}
	n, err := strconv.Atoi(f[i+2])
	if err != nil {
		return i
	}
	switch f[i+1] {
	case "cp":
		info.Score = Score{CP: n}
	case "mate":
		if n == 0 {
			// "mate 0": the side to move is checkmated.
			n = -1
		}
		info.Score = Score{Mate: n}
	default:
		return i
	}
	info.HasScore = true
	i += 2
	if i+1 < len(f) {
		switch f[i+1] {
		case "lowerbound":
			info.Score.Bound = BoundLower
			i++
		case "upperbound":
			info.Score.Bound = BoundUpper
			i++
		}
	}
	return i
}

func atoi(f []string, i *int) int {
	return int(atoi64(f, i))
}

func atoi64(f []string, i *int) int64 {
	if *i+1 >= len(f) {
		return 0
	}
	n, err := strconv.ParseInt(f[*i+1], 10, 64)
	if err != nil {
		return 0
	}
	*i++
	return n
}

// BestMove is a parsed "bestmove" line. Move is "(none)" when the
// position has no legal move.
type BestMove struct {
	Move   string
	Ponder string
}

// ParseBestMove parses a "bestmove" line.
func ParseBestMove(line string) (BestMove, bool) {
	f := strings.Fields(line)
	if len(f) < 2 || f[0] != "bestmove" {
		return BestMove{}, false
	}
	bm := BestMove{Move: f[1]}
	if len(f) >= 4 && f[2] == "ponder" {
		bm.Ponder = f[3]
	}
	return bm, true
}

// OptionType is the type of a UCI option.
type OptionType string

const (
	TypeCheck  OptionType = "check"
	TypeSpin   OptionType = "spin"
	TypeCombo  OptionType = "combo"
	TypeButton OptionType = "button"
	TypeString OptionType = "string"
)

// Option is an option announced by the engine during the handshake.
type Option struct {
	Name    string     `json:"name"`
	Type    OptionType `json:"type"`
	Default string     `json:"default"`
	Min     *int       `json:"min,omitempty"`
	Max     *int       `json:"max,omitempty"`
	Vars    []string   `json:"vars,omitempty"`
}

// ParseOption parses "option name <name> type <type> [default <x>]
// [min <x>] [max <x>] [var <x>]...". Names and values may contain spaces.
func ParseOption(line string) (Option, bool) {
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "option" || f[1] != "name" {
		return Option{}, false
	}
	var (
		opt   Option
		key   string
		value []string
	)
	flush := func() {
		v := strings.Join(value, " ")
		switch key {
		case "name":
			opt.Name = v
		case "type":
			opt.Type = OptionType(v)
		case "default":
			if v == "<empty>" {
				v = ""
			}
			opt.Default = v
		case "min", "max":
			if n, err := strconv.Atoi(v); err == nil {
				if key == "min" {
					opt.Min = &n
				} else {
					opt.Max = &n
				}
			}
		case "var":
			opt.Vars = append(opt.Vars, v)
		}
		value = value[:0]
	}
	for _, tok := range f[1:] {
		switch {
		case tok == "type" && key == "name",
			// The name may itself contain keywords, but everything after
			// "type" is keyword-delimited.
			key != "name" && key != "" && isOptionKeyword(tok),
			key == "":
			flush()
			key = tok
		default:
			value = append(value, tok)
		}
	}
	flush()
	if opt.Name == "" || opt.Type == "" {
		return Option{}, false
	}
	return opt, true
}

func isOptionKeyword(s string) bool {
	switch s {
	case "type", "default", "min", "max", "var":
		return true
	}
	return false
}
