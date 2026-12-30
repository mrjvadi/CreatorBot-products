// Package bulk is the rules of the bulk tools: which actions exist and the
// phrase an admin must type to confirm each. Pure; the store does the work.
//
// The phrase carries the number of rows the action will touch, so a
// confirmation typed for "12 codes" is refused if a code was added meanwhile:
// the admin always confirms the thing they were shown.
package bulk

import (
	"fmt"
	"strings"
)

// Action is one bulk tool.
type Action string

// The tools.
const (
	Protect       Action = "protect"         // forward lock on every code
	AutoDelete    Action = "autodelete"      // auto-delete on every code
	DeleteAll     Action = "delete_all"      // delete every code
	ResetDownload Action = "reset_downloads" // everybody's downloads back to zero
)

// Valid reports whether a is a known tool.
func (a Action) Valid() bool {
	switch a {
	case Protect, AutoDelete, DeleteAll, ResetDownload:
		return true
	}
	return false
}

// Phrase is what must be typed to confirm a over n rows.
func Phrase(a Action, n int) string {
	var w string
	switch a {
	case Protect:
		w = "PROTECT"
	case AutoDelete:
		w = "AUTODELETE"
	case DeleteAll:
		w = "DELETE"
	case ResetDownload:
		w = "RESET"
	default:
		return ""
	}
	return fmt.Sprintf("%s %d", w, n)
}

// Confirmed reports whether typed matches the phrase. Case and surrounding
// space do not matter; the number does.
func Confirmed(a Action, n int, typed string) bool {
	want := Phrase(a, n)
	return want != "" && strings.EqualFold(strings.Join(strings.Fields(typed), " "), want)
}
