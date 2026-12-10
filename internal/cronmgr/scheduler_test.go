package cronmgr

import (
	"testing"
	"time"
)

func TestCronValidateAndMatches(t *testing.T) {
	if err := Validate("0 3 * * *"); err != nil {
		t.Fatalf("valid expr rejected: %v", err)
	}
	if err := Validate("*/15 8-18 * * 1-5"); err != nil {
		t.Fatalf("valid range/step expr rejected: %v", err)
	}
	for _, bad := range []string{"", "* * *", "60 * * * *", "0 25 * * *", "*/0 * * * *"} {
		if err := Validate(bad); err == nil {
			t.Errorf("expected invalid expr %q to fail", bad)
		}
	}

	tm := time.Date(2026, 12, 10, 3, 0, 0, 0, time.UTC) // Thursday (4)
	if !Matches("0 3 * * *", tm) {
		t.Error("expected 0 3 * * * to match 03:00")
	}
	if Matches("0 4 * * *", tm) {
		t.Error("expected 0 4 * * * NOT to match 03:00")
	}
	if !Matches("*/15 0-6 10 12 4", tm) {
		t.Error("expected compound cron expr to match")
	}
}
