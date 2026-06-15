package registry

import (
	"fmt"
	"regexp"
)

// browserStorageAPIs lists JS identifiers that are unavailable inside the tool UI
// iframe, which is sandboxed with "allow-scripts" but not "allow-same-origin".
var browserStorageAPIs = []string{
	"localStorage",
	"sessionStorage",
	"indexedDB",
	"document.cookie",
}

// LintUIJS performs a static safety scan of a tool's ui.js source, returning a
// human-readable violation message for each detected issue. An empty slice means
// no issues were found.
//
// It catches two failure modes observed in practice:
//   - References to browser storage APIs that don't work in the sandboxed iframe
//     (no "allow-same-origin"), so reads/writes silently fail.
//   - References to a hallucinated "window.<tool_name>" bridge object. The only
//     real bridge into the backend is window.executeTool('<tool_name>', inputs).
func LintUIJS(toolName, uiJS string) []string {
	var violations []string

	for _, api := range browserStorageAPIs {
		if regexp.MustCompile(`\b` + regexp.QuoteMeta(api) + `\b`).MatchString(uiJS) {
			violations = append(violations, fmt.Sprintf(
				"ui.js references '%s', which is unavailable in the sandboxed tool UI (no allow-same-origin). Persist data via the backend instead, using window.executeTool('%s', inputs).",
				api, toolName,
			))
		}
	}

	if toolName != "" {
		// Matches window.<tool_name> and any hallucinated variant built on top of it,
		// e.g. window.quick_notes_tool, window.quick_notesApi.
		windowToolPattern := regexp.MustCompile(`\bwindow\.` + regexp.QuoteMeta(toolName) + `\w*`)
		if m := windowToolPattern.FindString(uiJS); m != "" {
			violations = append(violations, fmt.Sprintf(
				"ui.js references '%s', which does not exist. The only bridge to the backend is window.executeTool('%s', inputs).",
				m, toolName,
			))
		}
	}

	return violations
}
