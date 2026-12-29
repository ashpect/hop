package auth

import (
	"errors"
	"sync"
	"time"
)

// Wrong passwords: after PasswordTries for one account from one client address
// within PasswordWindow, /login and the link of a Google account refuse that
// account's password from that address for a whole PasswordWindow from the
// last of them, and after AccountPasswordTries from all the addresses that
// have not signed in to the account since the server started, from every such
// address. Both share the counts.
const (
	PasswordTries        = 10
	AccountPasswordTries = 100
	PasswordWindow       = 15 * time.Minute
)

// TooManyPasswords is what a person sees when their password sign-in is
// refused for too many wrong passwords.
const TooManyPasswords = "Too many wrong passwords. Try again in 15 minutes."

// TooManyTries is what an address is told after too many calls, within
// PasswordWindow, of a public route that keeps a row for anyone.
const TooManyTries = "Too many tries from this address. Try again in 15 minutes."

// GoogleOnly is what a person sees who types a password for an account made
// with Google, which has none.
const GoogleOnly = "This account signs in with Google."

// The outcomes of a password check that are not a server fault.
var (
	ErrUnknownUser      = errors.New("user not found")
	ErrWrongPassword    = errors.New("invalid password")
	ErrTooManyPasswords = errors.New(TooManyPasswords)
	ErrGoogleOnly       = errors.New(GoogleOnly)
)

// Attempts counts tries per key, in memory: at most max within any span of
// window, and the try that makes max shuts the key for a whole window from it,
// so "Try again in 15 minutes." is true when it is said. A try is counted when
// it starts (Take), so tries sent at the same moment cannot pass the limit;
// one that did not fail is handed back (Give). Once a window it forgets the
// keys whose tries no longer count, so a count keyed by client address holds
// only the keys tried in the last two windows.
// ponytail: one count per server process, like the other in-memory state; a
// second server container would keep its own.
type Attempts struct {
	max    int
	window time.Duration
	now    func() time.Time

	mu    sync.Mutex
	tries map[string][]time.Time // the counted tries of each key, oldest first
	swept time.Time              // when the keys that no longer count were last forgotten
}

// NewAttempts allows max tries per key within window.
func NewAttempts(max int, window time.Duration) *Attempts {
	return &Attempts{max: max, window: window, now: time.Now, tries: map[string][]time.Time{}}
}

// Take counts one try for key and reports true, or reports false and counts
// nothing while key is shut: it has max tries, the last less than a window ago.
func (a *Attempts) Take(key string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if now.Sub(a.swept) >= a.window {
		for k, t := range a.tries {
			if len(t) == 0 || now.Sub(t[len(t)-1]) >= a.window { // open, and none of its tries counts
				delete(a.tries, k)
			}
		}
		a.swept = now
	}
	t := a.tries[key]
	if len(t) >= a.max {
		if now.Sub(t[len(t)-1]) < a.window {
			return false
		}
		t = nil
	}
	for len(t) > 0 && now.Sub(t[0]) >= a.window {
		t = t[1:] // a window old: it no longer counts
	}
	a.tries[key] = append(t, now)
	return true
}

// Give hands back the newest try of key: a try did not fail.
func (a *Attempts) Give(key string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t := a.tries[key]; len(t) > 0 {
		a.tries[key] = t[:len(t)-1]
	}
}

// Clear forgets every try of key.
func (a *Attempts) Clear(key string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.tries, key)
}
