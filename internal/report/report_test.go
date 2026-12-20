package report

import (
	"testing"

	db "dtros.panel/backend/database/generated"
)

func TestCell(t *testing.T) {
	for in, want := range map[string]string{"=SUM(A1)": "'=SUM(A1)", "+1": "'+1", "-2": "'-2", "@x": "'@x", "\tx": "'\tx", "\rx": "'\rx", "Pro": "Pro", "": "", "套餐": "套餐"} {
		if got := cell(in); got != want {
			t.Fatalf("%q => %q", in, got)
		}
	}
}

func TestLimit(t *testing.T) {
	for in, want := range map[int]int32{0: exportLimit, 1: 1, exportLimit: exportLimit} {
		if got, err := (Filter{Limit: in}).limit(); err != nil || got != want {
			t.Fatalf("%d => %d %v", in, got, err)
		}
	}
	for _, in := range []int{-1, exportLimit + 1} {
		if _, err := (Filter{Limit: in}).limit(); err == nil {
			t.Fatalf("%d accepted", in)
		}
	}
}

func TestZonePattern(t *testing.T) {
	for _, ok := range []string{"UTC", "Asia/Shanghai", "America/Argentina/Buenos_Aires", "Etc/GMT+8"} {
		if !zonePattern.MatchString(ok) {
			t.Fatalf("%s rejected", ok)
		}
	}
	for _, bad := range []string{"", "../etc", "UTC';--", "a b", "/UTC", "A/B/C/D"} {
		if zonePattern.MatchString(bad) {
			t.Fatalf("%q accepted", bad)
		}
	}
}

func TestCurrencies(t *testing.T) {
	out := currencies([]db.AccountTotalsRow{
		{Currency: "USD", Kind: "available", Balance: 700},
		{Currency: "USD", Kind: "frozen", Balance: 50},
		{Currency: "USD", Kind: "clearing", System: true, Balance: -1000},
		{Currency: "USD", Kind: "revenue", System: true, Balance: 300},
		{Currency: "USD", Kind: "expense", System: true, Balance: -50},
		{Currency: "EUR", Kind: "available", Balance: 5},
	})
	if len(out) != 2 || out[0].Wallet != 700 || out[0].Frozen != 50 || out[0].Revenue != 300 || out[0].Expense != -50 || out[0].Clearing != -1000 || !out[0].Balanced {
		t.Fatalf("USD %+v", out[0])
	}
	if out[1].Currency != "EUR" || out[1].Balanced {
		t.Fatalf("EUR %+v", out[1])
	}
	if currency("usd") == nil || currency("") != nil || currency("CNY") != nil {
		t.Fatal("currency validation")
	}
}
