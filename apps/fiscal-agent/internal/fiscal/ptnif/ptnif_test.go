package ptnif

import "testing"

func TestValidMod11(t *testing.T) {
	if !Valid("123456789") {
		t.Fatal("123456789 should pass Mod-11")
	}
	if !Valid("517535009") {
		t.Fatal("517535009 should pass Mod-11")
	}
	if !Valid(FinalConsumer) {
		t.Fatal("final consumer must pass")
	}
	if Valid("111111111") {
		t.Fatal("111111111 must fail Mod-11")
	}
	if Valid("023456789") {
		t.Fatal("leading zero must fail")
	}
}

func TestNormalizeBuyer(t *testing.T) {
	got, err := NormalizeBuyer("123 456 789")
	if err != nil || got != "123456789" {
		t.Fatalf("got %q %v", got, err)
	}
	if got, err := NormalizeBuyer("517.535-009\u00a0"); err != nil || got != "517535009" {
		t.Fatalf("separators: %q %v", got, err)
	}
	// The digits left after cutting the last ones pass Mod-11: only refusing them is safe.
	for _, raw := range []string{"111111111", "DE123456789", "123456789X", "1234567890", "5175350091234", "PT517535009", "１２３456789", "12345678", "-"} {
		if got, err := NormalizeBuyer(raw); err == nil {
			t.Fatalf("%q accepted as %q", raw, got)
		}
	}
}
