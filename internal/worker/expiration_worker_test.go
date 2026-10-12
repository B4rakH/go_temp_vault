package worker

import "testing"

func TestExpiredEventChannel(t *testing.T) {
	tests := []struct {
		db   int
		want string
	}{
		{0, "__keyevent@0__:expired"},
		{3, "__keyevent@3__:expired"},
		{15, "__keyevent@15__:expired"},
	}

	for _, tt := range tests {
		if got := expiredEventChannel(tt.db); got != tt.want {
			t.Errorf("expiredEventChannel(%d) = %q, want %q", tt.db, got, tt.want)
		}
	}
}
