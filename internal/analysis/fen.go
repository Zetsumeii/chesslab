package analysis

import (
	"errors"
	"strings"
)

// SideToMove checks that fen is structurally valid (it is sent to engine
// processes as-is) and returns its side to move, 'w' or 'b'. Legality is
// the frontend's job (chessops); this only guards the engine input.
func SideToMove(fen string) (byte, error) {
	f := strings.Split(fen, " ")
	if len(f) != 4 && len(f) != 6 {
		return 0, errors.New("fen: want 4 or 6 space-separated fields")
	}
	ranks := strings.Split(f[0], "/")
	if len(ranks) != 8 {
		return 0, errors.New("fen: want 8 ranks")
	}
	for _, r := range ranks {
		n := 0
		for i := 0; i < len(r); i++ {
			switch ch := r[i]; {
			case ch >= '1' && ch <= '8':
				n += int(ch - '0')
			case strings.IndexByte("pnbrqkPNBRQK", ch) >= 0:
				n++
			default:
				return 0, errors.New("fen: invalid piece placement")
			}
		}
		if n != 8 {
			return 0, errors.New("fen: rank does not have 8 squares")
		}
	}
	if f[1] != "w" && f[1] != "b" {
		return 0, errors.New("fen: invalid side to move")
	}
	if f[2] != "-" && (len(f[2]) > 4 || strings.Trim(f[2], "KQkqABCDEFGHabcdefgh") != "") {
		return 0, errors.New("fen: invalid castling rights")
	}
	if ep := f[3]; ep != "-" && (len(ep) != 2 || ep[0] < 'a' || ep[0] > 'h' || (ep[1] != '3' && ep[1] != '6')) {
		return 0, errors.New("fen: invalid en passant square")
	}
	if len(f) == 6 {
		for _, s := range f[4:] {
			if s == "" || len(s) > 5 || strings.Trim(s, "0123456789") != "" {
				return 0, errors.New("fen: invalid move counters")
			}
		}
	}
	return f[1][0], nil
}
