package convert

import (
	"blog-server/api/dto"
	"blog-server/app/result"
)

func AICodeJobResultToDTO(value result.AICodeJob) dto.AICodeJob {
	output := dto.AICodeJob{ID: value.ID, Prompt: value.Prompt, ContextMode: value.ContextMode, Status: value.Status, Summary: value.Summary, Diff: value.Diff, Checks: value.Checks, Branch: value.Branch, URL: value.URL, TestsPassed: value.TestsPassed, ReviewDigest: value.ReviewDigest, CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}

	return output
}

func AIWorkerJobResultToDTO(value result.AIWorkerJob) dto.AIWorkerJob {
	output := dto.AIWorkerJob{AdminID: value.AdminID, ID: value.ID, Prompt: value.Prompt, Context: value.Context, ContextMode: value.ContextMode, Status: value.Status, Lease: value.Lease, Branch: value.Branch, BaseRevision: value.BaseRevision, Diff: value.Diff}

	return output
}

func AIWorkspaceResultToDTO(value result.AIWorkspace) dto.AIWorkspace {
	output := dto.AIWorkspace{Enabled: value.Enabled, DailyLimit: value.DailyLimit}
	if value.Jobs != nil {
		output.Jobs = make([]dto.AICodeJob, len(value.Jobs))
		for i, item := range value.Jobs {
			output.Jobs[i] = AICodeJobResultToDTO(item)
		}
	}
	return output
}

func aiWorkspaceResult(input any) (any, bool) {
	switch value := input.(type) {
	case result.AICodeJob:
		return AICodeJobResultToDTO(value), true
	case *result.AICodeJob:
		if value == nil {
			return (*dto.AICodeJob)(nil), true
		}
		output := AICodeJobResultToDTO(*value)
		return &output, true
	case []result.AICodeJob:
		if value == nil {
			return []dto.AICodeJob(nil), true
		}
		output := make([]dto.AICodeJob, len(value))
		for i, item := range value {
			output[i] = AICodeJobResultToDTO(item)
		}
		return output, true
	case result.AIWorkerJob:
		return AIWorkerJobResultToDTO(value), true
	case *result.AIWorkerJob:
		if value == nil {
			return (*dto.AIWorkerJob)(nil), true
		}
		output := AIWorkerJobResultToDTO(*value)
		return &output, true
	case []result.AIWorkerJob:
		if value == nil {
			return []dto.AIWorkerJob(nil), true
		}
		output := make([]dto.AIWorkerJob, len(value))
		for i, item := range value {
			output[i] = AIWorkerJobResultToDTO(item)
		}
		return output, true
	case result.AIWorkspace:
		return AIWorkspaceResultToDTO(value), true
	case *result.AIWorkspace:
		if value == nil {
			return (*dto.AIWorkspace)(nil), true
		}
		output := AIWorkspaceResultToDTO(*value)
		return &output, true
	case []result.AIWorkspace:
		if value == nil {
			return []dto.AIWorkspace(nil), true
		}
		output := make([]dto.AIWorkspace, len(value))
		for i, item := range value {
			output[i] = AIWorkspaceResultToDTO(item)
		}
		return output, true
	}
	return nil, false
}
