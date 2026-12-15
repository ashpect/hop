package auth

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The count of one key: refused after max tries, free again a window after the
// last of them. A try handed back does not count, and Clear forgets them all.
// Other keys are not touched.
func TestAttemptsRefuseAfterMaxAndOpenAfterTheWindow(t *testing.T) {
	a := NewAttempts(3, time.Minute)
	clock := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return clock }

	if !a.Take("dana") {
		t.Fatal("first try refused")
	}
	a.Give("dana") // it did not fail
	for i := 0; i < 3; i++ {
		if !a.Take("dana") {
			t.Fatalf("try %d refused, want 3 allowed", i+1)
		}
	}
	if a.Take("dana") {
		t.Fatal("a fourth try allowed")
	}
	if !a.Take("sam") {
		t.Fatal("another key is refused too")
	}

	clock = clock.Add(59 * time.Second)
	if a.Take("dana") {
		t.Fatal("allowed again before the window ended")
	}
	clock = clock.Add(time.Second)
	if !a.Take("dana") { // a new window starts with this try
		t.Fatal("still refused when the window ended")
	}

	a.Take("dana")
	a.Take("dana")
	a.Clear("dana")
	if !a.Take("dana") {
		t.Fatal("refused after Clear")
	}
}

// Wherever the tries fall against the clock, no span of one window holds more
// than max of them, and the try that makes max shuts the key for a whole
// window. A try a window old no longer counts. A count that started again a
// window after its first try let 19 wrong passwords through in one second:
// one try, nine a second before that window ended and ten just after.
func TestAttemptsHoldInAnySpanOfAWindow(t *testing.T) {
	const max, window = PasswordTries, PasswordWindow
	start := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	for first := 1; first < max; first++ {
		for late := 0; first+late <= max; late++ {
			a := NewAttempts(max, window)
			clock := start
			a.now = func() time.Time { return clock }
			var passed []time.Time
			take := func(at time.Duration, n int) (got int) {
				clock = start.Add(at)
				for i := 0; i < n; i++ {
					if a.Take("dana") {
						passed = append(passed, clock)
						got++
					}
				}
				return got
			}
			take(0, first)
			take(window-time.Second, late)
			want := max - late // the first tries are a window old: only the late ones count
			if first+late == max {
				want = 0 // shut by the late ones
			}
			if got := take(window, 2*max); got != want {
				t.Fatalf("%d tries, then %d a second before the window's end: %d passed at its end, want %d", first, late, got, want)
			}
			take(window+time.Second, 2*max)
			take(2*window, 2*max)
			for i, at := range passed {
				in := 0 // the tries that passed in the window that ends with this one
				for _, b := range passed[:i+1] {
					if at.Sub(b) < window {
						in++
					}
				}
				if in > max {
					t.Fatalf("%d tries, then %d a second before the window's end: %d passed within one window", first, late, in)
				}
				if in == max && i+1 < len(passed) && passed[i+1].Sub(at) < window {
					t.Fatalf("%d tries, then %d a second before the window's end: one passed %s after the %dth", first, late, passed[i+1].Sub(at), max)
				}
			}
		}
	}
}

// A key none of whose tries counts any more is forgotten within a window, so
// a count keyed by client address does not grow without end. A key still shut
// is kept, and stays shut.
func TestAttemptsForgetKeysThatNoLongerCount(t *testing.T) {
	a := NewAttempts(3, time.Minute)
	clock := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return clock }
	for i := 0; i < 100; i++ {
		a.Take(fmt.Sprint("dana 198.51.100.", i))
	}
	a.Take("sam")
	a.Give("sam") // an empty count
	clock = clock.Add(30 * time.Second)
	for i := 0; i < 3; i++ {
		a.Take("eve") // shut until 12:01:30
	}
	clock = clock.Add(30 * time.Second)
	a.Take("dana 198.51.100.7")
	if len(a.tries) != 2 {
		t.Fatalf("%d keys kept, want eve's and the new try's", len(a.tries))
	}
	if a.Take("eve") {
		t.Fatal("a shut key opened when the others were forgotten")
	}
}

// Tries sent at the same moment cannot pass the limit: each is counted when it
// starts, before the slow work runs.
func TestAttemptsHoldUnderTriesAtOnce(t *testing.T) {
	a := NewAttempts(10, time.Minute)
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if a.Take("dana") {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := allowed.Load(); got != 10 {
		t.Fatalf("%d of 200 tries at once were allowed, want 10", got)
	}
}
