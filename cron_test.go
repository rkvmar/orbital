package main

import (
	"testing"
	"time"
)

func TestNextCron(t *testing.T) {
	from := time.Date(2026, 11, 28, 10, 29, 40, 0, time.UTC)
	got, err := nextCron("30 10 * * *", from)
	if err != nil || !got.Equal(time.Date(2026, 11, 28, 10, 30, 0, 0, time.UTC)) {
		t.Fatalf("nextCron = %v, %v", got, err)
	}
	from = time.Date(2026, 11, 28, 10, 31, 0, 0, time.UTC)
	got, err = nextCron("30 10 * * *", from)
	if err != nil || !got.Equal(time.Date(2026, 11, 29, 10, 30, 0, 0, time.UTC)) {
		t.Fatalf("nextCron rolled over = %v, %v", got, err)
	}
	got, err = nextCron("*/15 9-17 * * 1-5", time.Date(2026, 11, 30, 9, 1, 0, 0, time.UTC))
	if err != nil || !got.Equal(time.Date(2026, 11, 30, 9, 15, 0, 0, time.UTC)) {
		t.Fatalf("nextCron with steps/ranges = %v, %v", got, err)
	}
}

func TestInvalidCron(t *testing.T) {
	for _, expr := range []string{"", "30 10 * *", "99 10 * * *", "30 10 * * junk", "*/0 10 * * *"} {
		if _, err := nextCron(expr, time.Now()); err == nil {
			t.Errorf("nextCron accepted %q", expr)
		}
	}
}
