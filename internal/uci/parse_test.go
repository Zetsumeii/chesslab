package uci

import (
	"reflect"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func TestParseInfo(t *testing.T) {
	tests := []struct {
		name string
		line string
		want Info
		ok   bool
	}{
		{
			name: "stockfish full line",
			line: "info depth 24 seldepth 33 multipv 2 score cp -35 wdl 30 900 70 nodes 1234567 nps 987654 hashfull 120 tbhits 0 time 1250 pv e7e5 g1f3 b8c6",
			want: Info{Depth: 24, SelDepth: 33, MultiPV: 2, HasScore: true, Score: Score{CP: -35},
				WDL: &[3]int{30, 900, 70}, Nodes: 1234567, NPS: 987654, TimeMS: 1250, PV: []string{"e7e5", "g1f3", "b8c6"}},
			ok: true,
		},
		{
			name: "mate and lowerbound",
			line: "info depth 10 score mate 3 lowerbound nodes 10 pv h5f7",
			want: Info{Depth: 10, MultiPV: 1, HasScore: true, Score: Score{Mate: 3, Bound: BoundLower}, Nodes: 10, PV: []string{"h5f7"}},
			ok:   true,
		},
		{
			name: "upperbound cp",
			line: "info depth 5 score cp 12 upperbound",
			want: Info{Depth: 5, MultiPV: 1, HasScore: true, Score: Score{CP: 12, Bound: BoundUpper}},
			ok:   true,
		},
		{
			name: "mated",
			line: "info depth 0 score mate 0",
			want: Info{MultiPV: 1, HasScore: true, Score: Score{Mate: -1}},
			ok:   true,
		},
		{
			name: "currmove line without score",
			line: "info depth 20 currmove e2e4 currmovenumber 1",
			want: Info{Depth: 20, MultiPV: 1},
			ok:   true,
		},
		{
			name: "unknown fields are skipped",
			line: "info depth 3 foo bar score cp 5 sbhits 7 pv a2a3",
			want: Info{Depth: 3, MultiPV: 1, HasScore: true, Score: Score{CP: 5}, PV: []string{"a2a3"}},
			ok:   true,
		},
		{
			name: "garbage numbers",
			line: "info depth x nodes 12 score cp y",
			want: Info{MultiPV: 1, Nodes: 12},
			ok:   true,
		},
		{name: "info string", line: "info string NNUE evaluation enabled", want: Info{MultiPV: 1, Text: "NNUE evaluation enabled"}, ok: true},
		{name: "not info", line: "bestmove e2e4", ok: false},
		{name: "empty", line: "", ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ParseInfo(tt.line)
			if ok != tt.ok {
				t.Fatalf("ok = %v, want %v", ok, tt.ok)
			}
			if ok && !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestScoreNegate(t *testing.T) {
	tests := []struct{ in, want Score }{
		{Score{CP: 35}, Score{CP: -35}},
		{Score{Mate: 2}, Score{Mate: -2}},
		{Score{CP: 10, Bound: BoundLower}, Score{CP: -10, Bound: BoundUpper}},
		{Score{CP: 10, Bound: BoundUpper}, Score{CP: -10, Bound: BoundLower}},
	}
	for _, tt := range tests {
		if got := tt.in.Negate(); got != tt.want {
			t.Errorf("%+v.Negate() = %+v, want %+v", tt.in, got, tt.want)
		}
	}
}

func TestParseBestMove(t *testing.T) {
	tests := []struct {
		line string
		want BestMove
		ok   bool
	}{
		{"bestmove e2e4 ponder e7e5", BestMove{"e2e4", "e7e5"}, true},
		{"bestmove e7e8q", BestMove{Move: "e7e8q"}, true},
		{"bestmove (none)", BestMove{Move: "(none)"}, true},
		{"bestmove", BestMove{}, false},
		{"info depth 1", BestMove{}, false},
	}
	for _, tt := range tests {
		got, ok := ParseBestMove(tt.line)
		if ok != tt.ok || got != tt.want {
			t.Errorf("ParseBestMove(%q) = %+v, %v", tt.line, got, ok)
		}
	}
}

func TestParseOption(t *testing.T) {
	tests := []struct {
		line string
		want Option
		ok   bool
	}{
		{
			"option name Threads type spin default 1 min 1 max 1024",
			Option{Name: "Threads", Type: TypeSpin, Default: "1", Min: ptr(1), Max: ptr(1024)}, true,
		},
		{
			"option name Clear Hash type button",
			Option{Name: "Clear Hash", Type: TypeButton}, true,
		},
		{
			"option name UCI_ShowWDL type check default false",
			Option{Name: "UCI_ShowWDL", Type: TypeCheck, Default: "false"}, true,
		},
		{
			"option name WeightsFile type string default <empty>",
			Option{Name: "WeightsFile", Type: TypeString}, true,
		},
		{
			"option name SyzygyPath type string default C:\\my tables",
			Option{Name: "SyzygyPath", Type: TypeString, Default: "C:\\my tables"}, true,
		},
		{
			"option name Backend type combo default cuda-auto var cuda-auto var opencl var eigen",
			Option{Name: "Backend", Type: TypeCombo, Default: "cuda-auto", Vars: []string{"cuda-auto", "opencl", "eigen"}}, true,
		},
		{
			"option name Analysis Contempt type combo default Both var Off var White var Black var Both",
			Option{Name: "Analysis Contempt", Type: TypeCombo, Default: "Both", Vars: []string{"Off", "White", "Black", "Both"}}, true,
		},
		{"option name Foo", Option{}, false},
		{"id name Stockfish", Option{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			got, ok := ParseOption(tt.line)
			if ok != tt.ok {
				t.Fatalf("ok = %v, want %v", ok, tt.ok)
			}
			if ok && !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}
