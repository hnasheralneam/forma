package registry

import "testing"

func TestLintUIJS(t *testing.T) {
	tests := []struct {
		name       string
		toolName   string
		uiJS       string
		wantIssues int
	}{
		{
			name:       "hallucinated window tool API",
			toolName:   "quick_notes",
			uiJS:       `const notes = await window.quick_notes_tool.list();`,
			wantIssues: 1,
		},
		{
			name:       "localStorage usage",
			toolName:   "quick_notes",
			uiJS:       `localStorage.setItem("notes", JSON.stringify(notes));`,
			wantIssues: 1,
		},
		{
			name:       "both localStorage and hallucinated window API",
			toolName:   "quick_notes",
			uiJS:       `localStorage.getItem("notes"); await window.quick_notes_tool.add({title});`,
			wantIssues: 2,
		},
		{
			name:       "clean executeTool-based JS",
			toolName:   "quick_notes",
			uiJS:       `const result = await window.executeTool('quick_notes', {action: 'list'});`,
			wantIssues: 0,
		},
		{
			name:       "sessionStorage and document.cookie",
			toolName:   "my_tool",
			uiJS:       `sessionStorage.getItem("x"); document.cookie = "y=1";`,
			wantIssues: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := LintUIJS(tt.toolName, tt.uiJS)
			if len(got) != tt.wantIssues {
				t.Errorf("LintUIJS(%q, %q) = %v, want %d issues", tt.toolName, tt.uiJS, got, tt.wantIssues)
			}
		})
	}
}
