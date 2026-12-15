//go:build live

package rules

import "time"

// For live_test.go, an outside test package because it imports llm, which
// imports rules.

// FailedText and RefusalText tell a failed turn from a question.
const FailedText, RefusalText = failedText, refusalText

// SetClock fixes the service's clock, so "until 12:30" is always ahead.
func SetClock(c *Conversations, now func() time.Time) { c.now = now }
