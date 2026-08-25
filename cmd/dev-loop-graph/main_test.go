package main

import (
	"testing"
	"time"
)

func TestLoadConfigIncludesExistingHardStops(t *testing.T) {
	t.Setenv("MAX_ITERS", "7")
	t.Setenv("MAX_MINUTES", "9")
	c := loadConfig(t.TempDir(), nil)
	if c.Iters != 7 || c.Minutes != 9 {
		t.Fatalf("hard stops not loaded: %#v", c)
	}
}

func TestBudgetExceeded(t *testing.T) {
	start := time.Now().Add(-2 * time.Minute)
	if budgetError(config{Iters: 1, Minutes: 1}, 2, start) == nil {
		t.Fatal("expected budget error")
	}
}
