package print

import (
	"strings"
	"testing"
)

func TestBuyerAddressOnTheTicket(t *testing.T) {
	for loc, want := range map[string]string{"pt": "Morada: Rua 9, 4700-001 Braga", "en": "Address: Rua 9, 4700-001 Braga"} {
		_, face := faceOf(t, "FT", loc, func(in *BuildInput) { in.CustomerAddress = "Rua 9, 4700-001 Braga" })
		if !strings.Contains(face, want) {
			t.Errorf("%s: no %q in\n%s", loc, want, face)
		}
		if _, face = faceOf(t, "FS", loc, nil); strings.Contains(face, strings.SplitAfter(want, ":")[0]) {
			t.Errorf("%s: address line printed without an address", loc)
		}
	}
}
