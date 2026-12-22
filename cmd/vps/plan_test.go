package vps

import (
	"encoding/json"
	"testing"
)

func TestVPSPlanRowPrices(t *testing.T) {
	var discounted, plain vpsPlanRow
	if err := json.Unmarshal([]byte(`{"plan_name":"gp.nano","price_per_hour":"0.07639","effective_price_per_hour":0.03819,"discount_percent":12.5,"discount_label":"x"}`), &discounted); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"plan_name":"gp.nano","price_per_hour":"0.07639","effective_price_per_hour":null,"discount_percent":null}`), &plain); err != nil {
		t.Fatal(err)
	}
	text, hourly, disc := discounted.prices()
	if text != "0.03819" || hourly != 0.03819 || disc != "-12.5%" {
		t.Fatalf("discounted: %s %v %s", text, hourly, disc)
	}
	text, hourly, disc = plain.prices()
	if text != "0.07639" || hourly != 0.07639 || disc != "" {
		t.Fatalf("plain: %s %v %s", text, hourly, disc)
	}
}

func TestPlanRowPricesWholePercent(t *testing.T) {
	var p vpsPlanRow
	if err := json.Unmarshal([]byte(`{"plan_name":"gp.nano","price_per_hour":0.07639,"effective_price_per_hour":0.03819,"discount_percent":50.0}`), &p); err != nil {
		t.Fatal(err)
	}
	if _, _, disc := p.prices(); disc != "-50%" {
		t.Fatalf("discount = %q, want -50%%", disc)
	}
}

func TestSpotMark(t *testing.T) {
	var p vpsPlanRow
	if err := json.Unmarshal([]byte(`{"plan_name":"gp.small.spot","price_per_hour":0.01,"spot":true}`), &p); err != nil {
		t.Fatal(err)
	}
	if !p.Spot || spotMark(p.Spot) != "yes" || spotMark(false) != "-" {
		t.Fatalf("spot plan not marked: %+v", p)
	}
}

func TestVPSPlanRowPeriodOnly(t *testing.T) {
	var p, hourly vpsPlanRow
	if err := json.Unmarshal([]byte(`{"plan_name":"p.only","price_per_hour":null,"effective_price_per_hour":null,"discount_percent":null,"discount_label":null}`), &p); err != nil {
		t.Fatal(err)
	}
	if !p.periodOnly() {
		t.Fatalf("null price_per_hour must be period only: %+v", p)
	}
	if text, hour, disc := p.prices(); text != "" || hour != 0 || disc != "" {
		t.Fatalf("prices() = %q %v %q", text, hour, disc)
	}
	if err := json.Unmarshal([]byte(`{"plan_name":"gp.nano","price_per_hour":"0.07639"}`), &hourly); err != nil {
		t.Fatal(err)
	}
	if hourly.periodOnly() {
		t.Fatal("a plan with a price is not period only")
	}
}
