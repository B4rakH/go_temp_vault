package service

import (
	"errors"
	"math"
	"testing"
	"time"

	"go_temp_vault/internal/model"
)

func TestCalculateTTL(t *testing.T) {
	tests := []struct {
		name     string
		count    int
		unit     model.DurationType
		want     time.Duration
		wantFail bool
	}{
		{name: "minimum one minute", count: 1, unit: model.Minute, want: time.Minute},
		{name: "minutes", count: 90, unit: model.Minute, want: 90 * time.Minute},
		{name: "hours", count: 5, unit: model.Hour, want: 5 * time.Hour},
		{name: "maximum 24 hours", count: 24, unit: model.Hour, want: 24 * time.Hour},
		{name: "one day is the maximum", count: 1, unit: model.Day, want: 24 * time.Hour},
		{name: "1440 minutes is the maximum", count: 1440, unit: model.Minute, want: 24 * time.Hour},
		{name: "25 hours exceeds the maximum", count: 25, unit: model.Hour, wantFail: true},
		{name: "1441 minutes exceeds the maximum", count: 1441, unit: model.Minute, wantFail: true},
		{name: "2 days exceeds the maximum", count: 2, unit: model.Day, wantFail: true},
		// 5124096 hours overflows int64 nanoseconds and wraps to ~25 minutes.
		{name: "overflowing count must not wrap into a valid TTL", count: 5124096, unit: model.Hour, wantFail: true},
		{name: "max int", count: math.MaxInt, unit: model.Day, wantFail: true},
		{name: "zero", count: 0, unit: model.Hour, wantFail: true},
		{name: "negative", count: -5, unit: model.Minute, wantFail: true},
		{name: "seconds are not supported", count: 30, unit: "second", wantFail: true},
		{name: "unknown unit", count: 1, unit: "week", wantFail: true},
		{name: "empty unit", count: 1, unit: "", wantFail: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := calculateTTL(tt.count, tt.unit)
			if tt.wantFail {
				var valErr *ValidationError
				if !errors.As(err, &valErr) {
					t.Fatalf("calculateTTL(%d, %q) error = %v, want a *ValidationError", tt.count, tt.unit, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("calculateTTL(%d, %q) unexpected error: %v", tt.count, tt.unit, err)
			}
			if got != tt.want {
				t.Errorf("calculateTTL(%d, %q) = %v, want %v", tt.count, tt.unit, got, tt.want)
			}
		})
	}
}
