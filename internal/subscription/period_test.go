package subscription

import (
	"math"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

func utc(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestMonthClampsAndKeepsAnchor(t *testing.T) {
	anchor := utc("2027-01-31T10:20:30.5Z")
	for offset, want := range []string{
		"2027-01-31T10:20:30.5Z", "2027-02-28T10:20:30.5Z", "2027-03-31T10:20:30.5Z",
		"2027-04-30T10:20:30.5Z", "2027-05-31T10:20:30.5Z",
	} {
		if got := month(anchor, offset); !got.Equal(utc(want)) {
			t.Errorf("offset %d: got %s want %s", offset, got, want)
		}
	}
	// 闰年二月取 29 日，年末跨年正常进位。
	if got := month(utc("2028-01-30T00:00:00Z"), 1); !got.Equal(utc("2028-02-29T00:00:00Z")) {
		t.Error(got)
	}
	if got := month(utc("2027-12-31T23:59:59Z"), 2); !got.Equal(utc("2028-02-29T23:59:59Z")) {
		t.Error(got)
	}
	// 非 UTC 输入先换算到 UTC 再锚定。
	if got := month(time.Date(2027, 3, 1, 1, 0, 0, 0, time.FixedZone("east", 8*3600)), 1); !got.Equal(utc("2027-03-28T17:00:00Z")) {
		t.Error(got)
	}
}

func TestDeadline(t *testing.T) {
	start := utc("2027-01-31T00:00:00Z")
	monthly := terms{Period: "month", PeriodCount: 1}
	first := deadline(start, start, monthly)
	if !first.Time.Equal(utc("2027-02-28T00:00:00Z")) {
		t.Fatal(first.Time)
	}
	// 续费从原到期时刻顺延，但仍按原始日锚定，不会永久停在 28 日。
	if got := deadline(start, first.Time, monthly); !got.Time.Equal(utc("2027-03-31T00:00:00Z")) {
		t.Error(got.Time)
	}
	if got := deadline(start, start, terms{Period: "month", PeriodCount: 12}); !got.Time.Equal(utc("2028-01-31T00:00:00Z")) {
		t.Error(got.Time)
	}
	if got := deadline(start, start, terms{Period: "day", PeriodCount: 30}); !got.Time.Equal(utc("2027-03-02T00:00:00Z")) {
		t.Error(got.Time)
	}
	if got := deadline(start, start, terms{Period: "trial", PeriodCount: 1}); !got.Time.Equal(utc("2027-02-01T00:00:00Z")) {
		t.Error(got.Time)
	}
	for _, p := range []string{"unlimited", "pack"} {
		if got := deadline(start, start, terms{Period: p}); got.Valid {
			t.Error(p, got.Time)
		}
	}
}

func TestExpiryInstantIsExclusive(t *testing.T) {
	end := utc("2027-02-28T00:00:00Z")
	s := sub{ExpiresAt: pgtype.Timestamptz{Time: end, Valid: true}}
	if elapsed(s, end.Add(-time.Nanosecond)) || !elapsed(s, end) || !elapsed(s, end.Add(time.Second)) {
		t.Fatal("expiry must be left-closed right-open")
	}
	if elapsed(sub{}, end) {
		t.Fatal("unlimited subscription expired")
	}
}

func TestWindow(t *testing.T) {
	start := utc("2027-01-31T12:00:00Z")
	for _, tc := range []struct {
		rule, now, left, right string
	}{
		{"anniversary", "2027-01-31T12:00:00Z", "2027-01-31T12:00:00Z", "2027-02-28T12:00:00Z"},
		{"anniversary", "2027-02-28T11:59:59Z", "2027-01-31T12:00:00Z", "2027-02-28T12:00:00Z"},
		{"anniversary", "2027-02-28T12:00:00Z", "2027-02-28T12:00:00Z", "2027-03-31T12:00:00Z"},
		// Worker 停机数月后只生成当前窗口。
		{"anniversary", "2027-07-15T00:00:00Z", "2027-06-30T12:00:00Z", "2027-07-31T12:00:00Z"},
		// 自然月首个窗口从订阅开始时刻起算，不回溯到月初。
		{"calendar_month", "2027-01-31T13:00:00Z", "2027-01-31T12:00:00Z", "2027-02-01T00:00:00Z"},
		{"calendar_month", "2027-03-01T00:00:00Z", "2027-03-01T00:00:00Z", "2027-04-01T00:00:00Z"},
	} {
		left, right := window(start, utc(tc.now), tc.rule)
		if !left.Time.Equal(utc(tc.left)) || !right.Time.Equal(utc(tc.right)) {
			t.Errorf("%s %s: got [%s,%s)", tc.rule, tc.now, left.Time, right.Time)
		}
	}
	left, right := window(start, utc("2030-01-01T00:00:00Z"), "none")
	if !left.Time.Equal(start) || right.Valid {
		t.Error("none rule must be open ended")
	}
}

func TestRemaining(t *testing.T) {
	for _, tc := range []struct{ quota, bonus, used, want int64 }{
		{100, 0, 0, 100}, {100, 50, 120, 30}, {100, 0, 150, 0},
		{math.MaxInt64, 1, 0, math.MaxInt64}, {math.MaxInt64 - 1, 5, 10, math.MaxInt64 - 10},
	} {
		if got := remaining(tc.quota, tc.bonus, tc.used); got != tc.want {
			t.Errorf("%+v got %d", tc, got)
		}
	}
}

func TestTransition(t *testing.T) {
	now := utc("2027-01-10T00:00:00Z")
	live := sub{State: "active", StartsAt: at(now.Add(-time.Hour)), ExpiresAt: at(now.Add(time.Hour))}
	renewable := terms{Renewable: true}
	for _, tc := range []struct {
		state, action string
		v             terms
		expires       time.Duration
		ok            bool
	}{
		{"active", "pause", terms{}, time.Hour, true},
		{"paused", "pause", terms{}, time.Hour, false},
		{"paused", "resume", terms{}, time.Hour, true},
		{"active", "resume", terms{}, time.Hour, false},
		{"active", "auto_on", renewable, time.Hour, true},
		{"active", "auto_on", terms{}, time.Hour, false},
		{"paused", "auto_off", renewable, time.Hour, false},
		{"active", "pause", terms{}, 0, false},
		{"active", "revoke", terms{}, 0, true},
		{"revoked", "revoke", terms{}, time.Hour, false},
		{"revoked", "resume", terms{}, time.Hour, false},
		{"active", "delete", terms{}, time.Hour, false},
	} {
		row := live
		row.State = tc.state
		row.ExpiresAt = at(now.Add(tc.expires))
		if err := transition(&row, tc.v, tc.action, now); (err == nil) != tc.ok {
			t.Errorf("%s %s: %v", tc.state, tc.action, err)
		}
	}
}
