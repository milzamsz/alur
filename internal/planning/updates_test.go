package planning

import "testing"

func TestProgressShownOnlyWhenItMovedMoreThanTwoPoints(t *testing.T) {
	five := func(n int) *int { return &n }
	for _, c := range []struct {
		before *int
		now    int
		want   bool
	}{
		{nil, 0, true}, // the first update always shows it
		{five(50), 50, false},
		{five(50), 52, false}, // exactly 2 up: not more than 2
		{five(50), 48, false}, // exactly 2 down
		{five(50), 53, true},
		{five(50), 47, true},
		{five(0), 100, true},
		{five(100), 98, false},
		{five(100), 97, true},
	} {
		if got := progressShown(c.before, c.now); got != c.want {
			t.Errorf("before %v now %d: shown = %v, want %v", c.before != nil, c.now, got, c.want)
		}
	}
}
