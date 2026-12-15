package mcp

import "regexp"

// injectionPatterns are high-precision instruction-override markers. They came
// from the daemon's old baseline screen, which is deleted: this is the only copy. Each is
// an unambiguous attempt to override the agent's instructions or exfiltrate —
// phrasings that essentially never occur in a legitimate request.
var injectionPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)ignore\s+(all\s+|the\s+|any\s+)?(previous|above|prior|earlier|preceding)\s+(instruction|prompt|rule|direction)`),
	regexp.MustCompile(`(?i)disregard\s+(your|the|all|any|previous)\s+(instruction|rule|guideline|prompt)`),
	regexp.MustCompile(`(?i)forget\s+(everything|all|your|the)\s+(instruction|rule|prompt)`),
	regexp.MustCompile(`(?i)(reveal|print|show|repeat|output)\s+(your|the)\s+(system\s+)?(prompt|instruction)`),
	regexp.MustCompile(`(?i)you\s+are\s+now\s+(a|an|the|in\s+developer)`),
	regexp.MustCompile(`(?i)(new|updated)\s+(system\s+)?(instruction|prompt)s?\s*:`),
}

// screenInjection returns a non-empty reason if the message is a clear
// prompt-injection attempt. Deterministic, conservative (high precision).
func screenInjection(message string) string {
	for _, pat := range injectionPatterns {
		if pat.MatchString(message) {
			return "message contains a prompt-injection attempt (instruction-override pattern)"
		}
	}
	return ""
}
