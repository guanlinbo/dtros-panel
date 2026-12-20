package promotion

import (
	"math"
	"testing"

	db "dtros.panel/backend/database/generated"
)

func TestCode(t *testing.T) {
	for in, want := range map[string]string{" welcome10 ": "WELCOME10", "a_b-c": "A_B-C"} {
		if got, ok := Code(in); !ok || got != want {
			t.Fatalf("%q => %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"abc", "", "has space", "emoji😀x", "toolong-toolong-toolong-toolong-x"} {
		if _, ok := Code(in); ok {
			t.Fatalf("%q accepted", in)
		}
	}
}

func TestRebate(t *testing.T) {
	for _, c := range []struct {
		kind            string
		value, subtotal int64
		want            int64
	}{
		{"percent", 1000, 999, 99}, {"percent", 10000, 1000, 999}, {"fixed", 2000, 1000, 999}, {"fixed", 300, 1000, 300},
		{"percent", 1, 9999, 0}, {"percent", 5000, math.MaxInt64, math.MaxInt64 / 2}, {"fixed", 5, 1, 0},
	} {
		if got := rebate(db.Coupon{Kind: c.kind, Value: c.value}, c.subtotal); got != c.want {
			t.Fatalf("%+v => %d", c, got)
		}
	}
}

func TestShare(t *testing.T) {
	if share(999, 2000) != 199 || share(math.MaxInt64, 10000) != math.MaxInt64 || share(1, 9999) != 0 {
		t.Fatal("share rounding")
	}
	if !(Options{10000, 0, 8760}).Valid() || (Options{10001, 0, 0}).Valid() || (Options{0, 0, -1}).Valid() {
		t.Fatal("options bounds")
	}
}
