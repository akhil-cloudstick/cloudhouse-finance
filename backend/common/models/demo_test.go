package models

import (
	"regexp"
	"testing"
	"time"
)

func TestGenerateDemoCode(t *testing.T) {
	re := regexp.MustCompile(`^demo-[a-z0-9]{6}$`)
	seen := map[string]bool{}
	for i := 0; i < 500; i++ {
		c, err := GenerateDemoCode(nil)
		if err != nil {
			t.Fatal(err)
		}
		if !re.MatchString(c) || !regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`).MatchString(c) {
			t.Fatalf("bad code %q", c)
		}
		seen[c] = true
	}
	if len(seen) < 495 {
		t.Fatalf("codes not unique enough: %d distinct of 500", len(seen))
	}
}

func TestExtendDemoExpiry(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	future := now.Add(48 * time.Hour)
	past := now.Add(-48 * time.Hour)
	if got := ExtendDemoExpiry(&future, now, 7); !got.Equal(future.AddDate(0, 0, 7)) {
		t.Fatalf("future: %v", got)
	}
	if got := ExtendDemoExpiry(&past, now, 7); !got.Equal(now.AddDate(0, 0, 7)) {
		t.Fatalf("past: %v", got)
	}
	if got := ExtendDemoExpiry(nil, now, 3); !got.Equal(now.AddDate(0, 0, 3)) {
		t.Fatalf("nil: %v", got)
	}
}

func TestEndOfDay(t *testing.T) {
	ist := time.FixedZone("IST", 5*3600+1800)
	got := EndOfDay(time.Date(2026, 12, 5, 3, 4, 5, 0, ist))
	if !got.Equal(time.Date(2026, 12, 5, 23, 59, 59, 0, ist)) {
		t.Fatalf("got %v", got)
	}
}

func TestDemoBlocked(t *testing.T) {
	now := time.Now()
	past, future := now.Add(-time.Minute), now.Add(time.Minute)
	cases := []struct {
		mode string
		exp  *time.Time
		want bool
	}{
		{AccessModeDemo, &past, true},
		{AccessModeDemo, &future, false},
		{AccessModeDemo, nil, false},
		{AccessModeProduction, &past, false},
		{AccessModeProduction, nil, false},
	}
	for i, c := range cases {
		if got := DemoBlocked(c.mode, c.exp, now); got != c.want {
			t.Errorf("case %d: got %v want %v", i, got, c.want)
		}
	}
}

func TestValidDemoDays(t *testing.T) {
	for d, want := range map[int]bool{0: false, 1: true, 365: true, 366: false, -1: false} {
		if ValidDemoDays(d) != want {
			t.Errorf("days %d", d)
		}
	}
}
