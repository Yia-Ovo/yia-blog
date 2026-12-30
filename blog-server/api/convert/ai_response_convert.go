package convert

// AIResultToDTO projects application results at the HTTP boundary; existing domain/DTO payloads pass through.
func AIResultToDTO(value any) any {
	for _, project := range []func(any) (any, bool){aiBridgeResult, aiResult, aiForkResult, aiWorkspaceResult} {
		if output, ok := project(value); ok {
			return output
		}
	}
	return value
}
