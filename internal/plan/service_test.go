package plan

import (
	"testing"

	"dtros.panel/backend/internal/auth"
)

func TestTerms(t *testing.T) {
	base := Publish{Name: "D", Currency: "USD", Price: 1, Quota: 1, Devices: 1, Period: "day", Count: 7, Reset: "none"}
	if !base.valid() {
		t.Fatal("custom day period")
	}
	for _, mutate := range []func(*Publish){
		func(p *Publish) { p.Name = "  " }, func(p *Publish) { p.Expected = 1 }, func(p *Publish) { p.Currency = "usd" },
		func(p *Publish) { p.Reset = "never" }, func(p *Publish) { p.Groups = []auth.ID{{Valid: true}, {Valid: true}} },
		func(p *Publish) { p.Groups = []auth.ID{{}} }, func(p *Publish) { p.Period = "week" },
		func(p *Publish) { p.Count = 3651 }, func(p *Publish) { p.Period = "pack"; p.Count = 0; p.Upgradable = true },
	} {
		p := base
		mutate(&p)
		if p.valid() {
			t.Errorf("invalid terms %+v", p)
		}
	}
}
