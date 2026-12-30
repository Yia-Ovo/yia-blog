// Package result contains application outcomes; HTTP contracts are mapped by API.
package result

import (
	"time"
)

type AIForkPlan struct {
	ID              string
	SourceID        string
	Title           string
	ModelKey        string
	Digest          string
	SourceUpdatedAt time.Time
	CreatedAt       time.Time
	TotalMessages   int
	Messages        []AIMessage
}
