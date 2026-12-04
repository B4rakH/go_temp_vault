package validation

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestIsValidID(t *testing.T) {
	valid := uuid.NewString()

	tests := []struct {
		id   string
		want bool
	}{
		{valid, true},
		{"", false},
		{"not-a-uuid", false},
		{"../victim", false},
		{"../../etc/passwd", false},
		{valid + ".enc", false},
		{valid + "/..", false},
		{"{" + valid + "}", false},
		{"urn:uuid:" + valid, false},
		{strings.ReplaceAll(valid, "-", ""), false},
		{strings.ToUpper(valid), false},
		{" " + valid, false},
	}

	for _, tt := range tests {
		if got := IsValidID(tt.id); got != tt.want {
			t.Errorf("IsValidID(%q) = %v, want %v", tt.id, got, tt.want)
		}
	}
}
