// Package result contains application outcomes; HTTP contracts are mapped by API.
package result

import (
	"time"
)

type AICodeJob struct {
	ID           string
	Prompt       string
	ContextMode  string
	Status       string
	Summary      string
	Diff         string
	Checks       string
	Branch       string
	URL          string
	TestsPassed  bool
	ReviewDigest string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

type AIWorkerJob struct {
	AdminID      uint64
	ID           string
	Prompt       string
	Context      string
	ContextMode  string
	Status       string
	Lease        string
	Branch       string
	BaseRevision string
	Diff         string
}

type AIWorkspace struct {
	Enabled    bool
	DailyLimit int
	Jobs       []AICodeJob
}
