// Package screen is the free-text screen's port (00-overview.md, decisions 1
// and 23): the question of an ask, or the instruction of a write, is checked
// for a prompt-injection attempt before anything else is decided. Package llm
// implements it with Claude, and package fakemodel from a script.
package screen

import "context"

// Screener checks one piece of free text a stranger sent. attempt is true
// for a clear attempt to make the owner's agent do something other than
// answer or carry out the request. An error means the screen could not
// answer.
type Screener interface {
	Screen(ctx context.Context, text string) (attempt bool, err error)
}
