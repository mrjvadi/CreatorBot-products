package grouping

import (
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

// BatchState is where a batch of files is.
type BatchState string

// A batch collects, is proposed to the admin, is built into codes, and ends.
const (
	Collecting BatchState = "collecting"
	Proposed   BatchState = "proposed"
	Building   BatchState = "building"
	Built      BatchState = "done"
	Dropped    BatchState = "cancelled"
)

// Choice is what the admin picked for a proposed batch.
type Choice string

// The choices.
const (
	AsProposed Choice = "proposed"
	AllInOne   Choice = "one"
	OneEach    Choice = "each"
)

// Valid reports a known choice.
func (c Choice) Valid() bool { return c == AsProposed || c == AllInOne || c == OneEach }

// Groups applies the choice to the files.
func (c Choice) Groups(files []File) []Group {
	switch c {
	case AllInOne:
		return All(files)
	case OneEach:
		return Units(files)
	}
	return Propose(files)
}

// Batch is the files one admin sent close together.
type Batch struct {
	ID       int64
	UserID   int64 // also their private chat
	State    BatchState
	Choice   Choice
	DueAt    time.Time
	MenuMsg  int64
	Messages []tg.Message // by message id
}
