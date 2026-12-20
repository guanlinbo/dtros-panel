package routing

import (
	"strings"
	"testing"
)

func TestCountries(t *testing.T) {
	if n := len(strings.Fields(isoCodes)); n != 249 || len(countries) != 249 {
		t.Fatalf("%d codes, %d unique", n, len(countries))
	}
	for _, c := range []string{"XX", "ZZ", "EU", "UK", "hk", ""} {
		if Country(c) {
			t.Fatalf("%q accepted", c)
		}
	}
}
