package engine

import "testing"

func validDef() Def {
	return Def{
		ID:         "sf",
		Path:       "stockfish",
		ArrowColor: "#15781b",
		LimitType:  LimitDepth,
		LimitValue: 20,
		MultiPV:    1,
	}
}

func TestDefValidate(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*Def)
		wantErr bool
	}{
		{"valid", func(*Def) {}, false},
		{"infinite without value", func(d *Def) { d.LimitType, d.LimitValue = LimitInfinite, 0 }, false},
		{"empty id", func(d *Def) { d.ID = "" }, true},
		{"uppercase id", func(d *Def) { d.ID = "SF" }, true},
		{"missing path", func(d *Def) { d.Path = "" }, true},
		{"bad color", func(d *Def) { d.ArrowColor = "green" }, true},
		{"bad limit type", func(d *Def) { d.LimitType = "mate" }, true},
		{"zero depth", func(d *Def) { d.LimitValue = 0 }, true},
		{"multipv too high", func(d *Def) { d.MultiPV = MaxMultiPV + 1 }, true},
		{"negative threads", func(d *Def) { d.Threads = -1 }, true},
		{"negative hash", func(d *Def) { d.HashMB = -1 }, true},
		{"extra option", func(d *Def) { d.ExtraOptions = map[string]string{"SyzygyPath": "/tb"} }, false},
		{"extra option newline", func(d *Def) { d.ExtraOptions = map[string]string{"A": "1\nquit"} }, true},
		{"extra option empty name", func(d *Def) { d.ExtraOptions = map[string]string{" ": "1"} }, true},
		{"extra option shadows core", func(d *Def) { d.ExtraOptions = map[string]string{"threads": "4"} }, true},
		{"name with newline", func(d *Def) { d.Name = "a\nb" }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := validDef()
			tt.mutate(&d)
			if err := d.Validate(); (err != nil) != tt.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestDefNormalize(t *testing.T) {
	d := Def{ID: "sf", LimitType: LimitInfinite, LimitValue: 5}
	d.Normalize()
	if d.Name != "sf" || d.MultiPV != 1 || d.LimitValue != 0 {
		t.Fatalf("Normalize() = %+v", d)
	}
}
