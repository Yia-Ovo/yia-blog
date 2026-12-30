package convert

import (
	"blog-server/api/dto"
	"blog-server/domain/do"
)

func AICodeJobToDTO(j do.AICodeJob) dto.AICodeJob {
	return dto.AICodeJob{ID: j.ID, Prompt: j.Prompt, ContextMode: j.ContextMode, Status: j.Status, Summary: j.Summary, Diff: j.Diff, Checks: j.Checks, Branch: j.Branch, URL: j.URL, TestsPassed: j.TestsPassed, ReviewDigest: j.ReviewDigest, CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt}
}
