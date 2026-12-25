package vatpercent

import "testing"

func TestToDecimal(t *testing.T) {
	for in, want := range map[string]string{"23": "0.23", "13.00": "0.13", "6.0": "0.06", "0": "0.00"} {
		if got, err := ToDecimal(in); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
	// 6.5% has no two-decimal rate; it used to be issued as 7%.
	for _, bad := range []string{"6.50", "0.23", "", "abc", "101"} {
		if got, err := ToDecimal(bad); err == nil {
			t.Errorf("%q accepted as %q", bad, got)
		}
	}
}
