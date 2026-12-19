package wameta

import (
	"math"
	"testing"
)

func TestMonthFreeFirstOnShared(t *testing.T) {
	rows := []usageRow{
		{Mode: ModeShared, Sent: 120, Billable: 100, Cost: 11.5},
		{Mode: ModeOwn, Sent: 60, Billable: 50},
	}
	u := month(rows, pricing{free: 30, price: 0.20, fee: 0.05})
	if u.Sent != 180 || u.Billable != 150 || u.Free != 30 || u.ToInvoice != 120 || u.Mode != "mixed" {
		t.Fatalf("counts: %+v", u)
	}
	// 70 shared at 0.20 + 50 own at 0.05
	if math.Abs(u.Amount-16.5) > 1e-9 || math.Abs(u.MetaCost-11.5) > 1e-9 {
		t.Fatalf("money: %+v", u)
	}
	// Free larger than the shared count spills over onto own-number messages.
	u = month(rows, pricing{free: 120, price: 0.20, fee: 0.05})
	if u.Free != 120 || u.ToInvoice != 30 || math.Abs(u.Amount-1.5) > 1e-9 {
		t.Fatalf("spill: %+v", u)
	}
}

func TestPeriodBounds(t *testing.T) {
	from, to := Period{Year: 2026, Month: 12}.Bounds()
	if from.Month() != 12 || to.Year() != 2027 || to.Month() != 1 {
		t.Fatalf("month: %v %v", from, to)
	}
	from, to = Period{Year: 2026}.Bounds()
	if from.Month() != 1 || to.Year() != 2027 {
		t.Fatalf("year: %v %v", from, to)
	}
}
