package billing

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"dtros.panel/backend/internal/auth"
)

func TestFee(t *testing.T) {
	for _, tc := range []struct {
		amount int64
		bps    int32
		want   int64
	}{
		{5000, 250, 125}, {1, 9999, 0}, {9999, 1, 0}, {10000, 1, 1}, {12345, 10000, 12345}, {0, 500, 0},
		// 直接相乘会溢出，拆分后仍精确向下取整。
		{math.MaxInt64, 10000, math.MaxInt64}, {math.MaxInt64, 9999, math.MaxInt64/10000*9999 + math.MaxInt64%10000*9999/10000},
	} {
		if got := fee(tc.amount, tc.bps); got != tc.want {
			t.Errorf("fee(%d,%d)=%d want %d", tc.amount, tc.bps, got, tc.want)
		}
	}
}

func TestParseSecrets(t *testing.T) {
	key := strings.Repeat("ab", 32)
	got, err := ParseSecrets(" mock=" + key + ", mock-2=" + key + key)
	if err != nil || len(got) != 2 || len(got["mock"]) != 32 || len(got["mock-2"]) != 64 {
		t.Fatalf("%v %v", got, err)
	}
	if got, err := ParseSecrets(""); err != nil || len(got) != 0 {
		t.Fatal("empty secrets")
	}
	for _, bad := range []string{"mock", "mock=" + key[:62], "mock=zz" + key[2:], "Mock=" + key, "mock=" + key + ",mock=" + key, "=" + key} {
		if _, err := ParseSecrets(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestVerify(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	s := &Service{now: func() time.Time { return now }}
	secret := []byte(strings.Repeat("k", 32))
	body := []byte(`{"event_id":"e"}`)
	sign := func(at time.Time) (string, string) {
		ts := strconv.FormatInt(at.Unix(), 10)
		return ts, Sign(secret, ts, body)
	}
	for _, offset := range []time.Duration{0, skew, -skew} {
		ts, sig := sign(now.Add(offset))
		if err := s.verify(secret, ts, sig, body); err != nil {
			t.Errorf("offset %s rejected: %v", offset, err)
		}
	}
	ts, sig := sign(now)
	for _, tc := range []struct{ ts, sig string }{
		{ts, strings.ToUpper(sig)}, {ts, sig[:63]}, {"+" + ts, sig}, {"x", sig}, {ts, Sign([]byte("other"), ts, body)},
	} {
		if err := s.verify(secret, tc.ts, tc.sig, body); !errors.Is(err, auth.Denied) {
			t.Errorf("accepted %q %q", tc.ts, tc.sig)
		}
	}
	if err := s.verify(secret, ts, sig, append(body, ' ')); !errors.Is(err, auth.Denied) {
		t.Error("accepted modified body")
	}
	for _, offset := range []time.Duration{skew + time.Second, -skew - time.Second} {
		ts, sig := sign(now.Add(offset))
		if err := s.verify(secret, ts, sig, body); !errors.Is(err, auth.Denied) {
			t.Errorf("offset %s accepted", offset)
		}
	}
}

func TestEventValidation(t *testing.T) {
	ok := Event{EventID: "e1", ExternalID: "mock_x", State: "succeeded", Amount: 1, Currency: "USD"}
	if !ok.valid() {
		t.Fatal("valid event rejected")
	}
	for _, mutate := range []func(*Event){
		func(e *Event) { e.EventID = "" },
		func(e *Event) { e.ExternalID = "has space" },
		func(e *Event) { e.State = "refunded" },
		func(e *Event) { e.Amount = -1 },
		func(e *Event) { e.Currency = "usd" },
		func(e *Event) { e.EventID = strings.Repeat("e", 129) },
	} {
		e := ok
		mutate(&e)
		if e.valid() {
			t.Errorf("accepted %+v", e)
		}
	}
}
