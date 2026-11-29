package repertoire

import (
	"slices"
	"strings"
	"testing"

	"github.com/Zetsumeii/chesslab/internal/store"
)

// mv builds a move between abstract positions; Branch only looks at keys.
func mv(from, uci, to string) store.RepMove {
	return store.RepMove{FromKey: from, UCI: uci, ToKey: to}
}

func names(ms []store.RepMove) string {
	var out []string
	for _, m := range ms {
		out = append(out, m.UCI)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func TestBranch(t *testing.T) {
	// root --a--> A --b--> B --c--> C
	//   \                    ^
	//    --x--> X --y--------+     (transposition into B)
	//            \--z--> Z
	graph := []store.RepMove{
		mv("root", "a", "A"), mv("A", "b", "B"), mv("B", "c", "C"),
		mv("root", "x", "X"), mv("X", "y", "B"), mv("X", "z", "Z"), mv("Z", "w", "W"),
	}
	tests := []struct {
		name  string
		moves []store.RepMove
		from  string
		uci   string
		want  string
	}{
		{"leaf", graph, "B", "c", "c"},
		{"subtree, transposition kept", graph, "root", "a", "a b"},
		{"subtree with only path", graph, "X", "z", "w z"},
		{"root move deletes what only it reaches", graph, "root", "x", "w x y z"},
		{"missing move", graph, "root", "q", ""},
		{
			// The standard start is always a root, even when a line comes back to it.
			"cycle through the initial position",
			[]store.RepMove{mv(InitialKey, "g1f3", "N"), mv("N", "g8f6", "NN"), mv("NN", "f3g1", "NNb"), mv("NNb", "f6g8", InitialKey), mv(InitialKey, "e2e4", "E")},
			"N", "g8f6", "f3g1 f6g8 g8f6",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := names(Branch(tt.moves, tt.from, tt.uci)); got != tt.want {
				t.Errorf("Branch = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPrepare(t *testing.T) {
	afterE4 := "rnbqkbnr/pppppppp/8/8/4P3/8/PPPP1PPP/RNBQKBNR b KQkq -"
	afterE5 := "rnbqkbnr/pppp1ppp/8/4p3/4P3/8/PPPP1PPP/RNBQKBNR w KQkq -"
	ok := []store.RepMove{
		{FromKey: InitialKey, UCI: "e2e4", SAN: "e4", ToKey: afterE4},
		{FromKey: afterE4, UCI: "e7e5", SAN: "e5", ToKey: afterE5, Comment: "solid", NAGs: []int{6, 14}},
	}
	got, err := Prepare("white", ok)
	if err != nil {
		t.Fatal(err)
	}
	if !got[0].IsUserMove || got[1].IsUserMove || got[1].Comment != "solid" || len(got[1].NAGs) != 2 {
		t.Errorf("white repertoire: %+v", got)
	}
	got, _ = Prepare("black", ok)
	if got[0].IsUserMove || !got[1].IsUserMove {
		t.Errorf("black repertoire: %+v", got)
	}

	bad := []struct {
		name string
		m    store.RepMove
	}{
		{"key with counters", store.RepMove{FromKey: InitialKey + " 0 1", UCI: "e2e4", SAN: "e4", ToKey: afterE4}},
		{"bad to key", store.RepMove{FromKey: InitialKey, UCI: "e2e4", SAN: "e4", ToKey: "x"}},
		{"bad uci", store.RepMove{FromKey: InitialKey, UCI: "e2e9", SAN: "e4", ToKey: afterE4}},
		{"bad san", store.RepMove{FromKey: InitialKey, UCI: "e2e4", SAN: "<b>", ToKey: afterE4}},
		{"newline in key", store.RepMove{FromKey: InitialKey + "\n", UCI: "e2e4", SAN: "e4", ToKey: afterE4}},
		{"bad NAG", store.RepMove{FromKey: InitialKey, UCI: "e2e4", SAN: "e4", ToKey: afterE4, NAGs: []int{0}}},
		{"long comment", store.RepMove{FromKey: InitialKey, UCI: "e2e4", SAN: "e4", ToKey: afterE4, Comment: strings.Repeat("x", 2001)}},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Prepare("white", []store.RepMove{tt.m}); err == nil {
				t.Error("accepted")
			}
		})
	}
	if _, err := Prepare("white", nil); err == nil {
		t.Error("accepted an empty batch")
	}
	for _, san := range []string{"O-O", "O-O-O", "exd8=Q+", "Nbd7", "Qxh7#", "e4"} {
		if !sanPattern.MatchString(san) {
			t.Errorf("SAN %q rejected", san)
		}
	}
}

func TestValidBook(t *testing.T) {
	afterE4 := "rnbqkbnr/pppppppp/8/8/4P3/8/PPPP1PPP/RNBQKBNR b KQkq -"
	ok := store.PlayerBook{Source: "lichess", Username: "alice", Color: "white", Games: 3, MaxPlies: 20}
	move := store.BookMove{FromKey: InitialKey, UCI: "e2e4", SAN: "e4", ToKey: afterE4, Games: 3, Wins: 2, Draws: 1}
	if err := ValidBook(ok, []store.BookMove{move}); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		b    func(*store.PlayerBook)
		m    func(*store.BookMove)
	}{
		{"source", func(b *store.PlayerBook) { b.Source = "fics" }, nil},
		{"username", func(b *store.PlayerBook) { b.Username = "../x" }, nil},
		{"color", func(b *store.PlayerBook) { b.Color = "red" }, nil},
		{"no games", func(b *store.PlayerBook) { b.Games = 0 }, nil},
		{"depth", func(b *store.PlayerBook) { b.MaxPlies = MaxBookPlies + 1 }, nil},
		{"bad key", nil, func(m *store.BookMove) { m.ToKey = "x" }},
		{"bad uci", nil, func(m *store.BookMove) { m.UCI = "e2e9" }},
		{"counts", nil, func(m *store.BookMove) { m.Wins = 5 }},
		{"zero games", nil, func(m *store.BookMove) { m.Games, m.Wins, m.Draws = 0, 0, 0 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, m := ok, move
			if tt.b != nil {
				tt.b(&b)
			}
			if tt.m != nil {
				tt.m(&m)
			}
			if err := ValidBook(b, []store.BookMove{m}); err == nil {
				t.Error("accepted")
			}
		})
	}
}

func TestValidNAGs(t *testing.T) {
	tests := []struct {
		name string
		nags []int
		ok   bool
	}{
		{"none", nil, true},
		{"move and position", []int{1, 14}, true},
		{"max", []int{1, 14, 146, 36, 40, 132, 22, 255}, true},
		{"zero", []int{0}, false},
		{"too big", []int{256}, false},
		{"duplicate", []int{1, 1}, false},
		{"too many", []int{1, 2, 3, 4, 5, 6, 7, 10, 13}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := ValidNAGs(tt.nags); (err == nil) != tt.ok {
				t.Errorf("ValidNAGs(%v) = %v, want ok=%v", tt.nags, err, tt.ok)
			}
		})
	}
}
