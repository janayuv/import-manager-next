package tally

import (
	"context"
	"strings"
)

// TallyAIRunner abstracts task-routed LLM completions and model signature retrieval (satisfied by *ai.Service).
type TallyAIRunner interface {
	CompleteTextForTask(ctx context.Context, actorUserID, featureTag, taskTag, systemPrompt, userPrompt string, maxTokens int) (string, string, error)
	GetActiveModelSignature(taskTag string) (provider string, model string)
}

// SetAIRunner attaches an optional task-routed AI service for Auto-Mapping, Check 6 Compliance Firewall,
// and the Tally Rejection & Incident Doctor. Internal wiring only (not exposed via ControlService).
func (s *Service) SetAIRunner(r TallyAIRunner) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.aiRunner = r
}

func (s *Service) getAIRunner() TallyAIRunner {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.aiRunner
}

// extractTallyJSONPayload strips optional markdown fences and extracts the first JSON object or array.
func extractTallyJSONPayload(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "```") {
		lines := strings.Split(trimmed, "\n")
		if len(lines) >= 3 {
			lines = lines[1:]
			if strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") {
				lines = lines[:len(lines)-1]
			}
			trimmed = strings.TrimSpace(strings.Join(lines, "\n"))
		}
	}
	startObj := strings.IndexByte(trimmed, '{')
	startArr := strings.IndexByte(trimmed, '[')
	start := -1
	endChar := byte('}')
	if startObj >= 0 && (startArr < 0 || startObj < startArr) {
		start = startObj
		endChar = '}'
	} else if startArr >= 0 {
		start = startArr
		endChar = ']'
	}
	if start < 0 {
		return trimmed
	}
	end := strings.LastIndexByte(trimmed, endChar)
	if end <= start {
		return trimmed[start:]
	}
	return trimmed[start : end+1]
}
