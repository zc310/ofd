package canvas

import "testing"

func TestToSVGPreservesNumberSeparatorsAndArcFlags(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"M1 2 L3 4 L3 5 L6 5 Z", "M1 2L3 4V5H6z"},
		{"M-1.5 .25 Q2 -3 4 5 C6 8 8 9 10 11", "M-1.5.25Q2-3 4 5C6 8 8 9 10 11"},
		{"M0 0 A50 30 0 0 1 10 20", "M0 0A50 30 0 0110 20"},
		{"M0 0 A50 30 0 1 0 -10 -20", "M0 0A50 30 0 10-10-20"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			path := MustParseSVGPath(tt.input)
			if got := path.ToSVG(); got != tt.want {
				t.Fatalf("ToSVG() = %q，期望 %q", got, tt.want)
			}
			const prefix = `<path d="`
			if got := string(path.AppendSVG([]byte(prefix))); got != prefix+tt.want {
				t.Fatalf("AppendSVG() = %q，期望 %q", got, prefix+tt.want)
			}
		})
	}
}
