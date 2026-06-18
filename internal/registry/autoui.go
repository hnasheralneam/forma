package registry

import (
	"fmt"
	"sort"
	"strings"
)

// GenerateAutoUI automatically generates ui.html and ui.js content from the tool manifest's input schema.
// Output uses CSS variables (--gs-*) injected by the host iframe to stay consistent with the active theme.
// Required fields are listed first, remaining fields are alphabetical, for stable output across runs.
func GenerateAutoUI(manifest ToolManifest) (string, string) {
	var html strings.Builder
	var js strings.Builder

	html.WriteString(fmt.Sprintf(`<div style="padding:24px;font-family:inherit;max-width:540px;margin:0 auto;background:var(--gs-panel);border:1px solid var(--gs-border)">
  <h2 style="font-size:18px;font-weight:bold;text-transform:uppercase;letter-spacing:0.1em;color:var(--gs-blueprint);margin:0 0 4px">%s</h2>
  <p style="font-size:11px;color:var(--gs-ink);opacity:0.55;margin:0 0 24px;text-transform:uppercase;letter-spacing:0.05em">%s</p>
  <div style="display:flex;flex-direction:column;gap:16px">`, manifest.Name, manifest.Description))

	properties, _ := manifest.InputSchema["properties"].(map[string]any)
	required, _ := manifest.InputSchema["required"].([]any)

	requiredSet := make(map[string]bool)
	for _, req := range required {
		if str, ok := req.(string); ok {
			requiredSet[str] = true
		}
	}

	// Stable ordering: required fields first (in required-list order), then optional alphabetically.
	var orderedFields []string
	seenRequired := make(map[string]bool)
	for _, req := range required {
		if str, ok := req.(string); ok {
			if _, exists := properties[str]; exists {
				orderedFields = append(orderedFields, str)
				seenRequired[str] = true
			}
		}
	}
	var optionals []string
	for name := range properties {
		if !seenRequired[name] {
			optionals = append(optionals, name)
		}
	}
	sort.Strings(optionals)
	orderedFields = append(orderedFields, optionals...)

	for _, name := range orderedFields {
		propVal, ok := properties[name]
		if !ok {
			continue
		}
		prop, ok := propVal.(map[string]any)
		if !ok {
			continue
		}

		label := name
		if requiredSet[name] {
			label = label + " *"
		}

		desc, _ := prop["description"].(string)
		propType, _ := prop["type"].(string)
		enumList, _ := prop["enum"].([]any)

		html.WriteString(fmt.Sprintf(`
    <div>
      <label style="display:block;font-size:10px;text-transform:uppercase;letter-spacing:0.1em;color:var(--gs-blueprint);font-weight:bold;margin-bottom:4px">%s</label>`, label))

		if len(enumList) > 0 {
			html.WriteString(fmt.Sprintf(`
      <select id="input_%s" style="width:100%%;background:var(--gs-bg);border:1px solid var(--gs-border);color:var(--gs-ink);padding:8px 12px;font-family:inherit;font-size:12px;outline:none">`, name))
			for _, val := range enumList {
				html.WriteString(fmt.Sprintf(`
        <option value="%v">%v</option>`, val, val))
			}
			html.WriteString(`
      </select>`)
		} else if propType == "boolean" {
			html.WriteString(fmt.Sprintf(`
      <input type="checkbox" id="input_%s" style="margin-right:8px;accent-color:var(--gs-blueprint)">`, name))
		} else if name == "data" || name == "text" || name == "content" || name == "plaintext" || name == "ciphertext" || strings.Contains(strings.ToLower(desc), "long") {
			html.WriteString(fmt.Sprintf(`
      <textarea id="input_%s" rows="4" style="width:100%%;background:var(--gs-bg);border:1px solid var(--gs-border);color:var(--gs-ink);padding:8px 12px;font-family:inherit;font-size:12px;outline:none;resize:vertical" placeholder="%s"></textarea>`, name, desc))
		} else {
			inputType := "text"
			if propType == "integer" || propType == "number" {
				inputType = "number"
			}
			html.WriteString(fmt.Sprintf(`
      <input type="%s" id="input_%s" style="width:100%%;background:var(--gs-bg);border:1px solid var(--gs-border);color:var(--gs-ink);padding:8px 12px;font-family:inherit;font-size:12px;outline:none" placeholder="%s">`, inputType, name, desc))
		}

		if desc != "" && !(name == "data" || name == "text" || name == "content" || name == "plaintext" || name == "ciphertext" || strings.Contains(strings.ToLower(desc), "long")) {
			html.WriteString(fmt.Sprintf(`
      <p style="font-size:10px;color:var(--gs-ink);opacity:0.45;margin:4px 0 0">%s</p>`, desc))
		}

		html.WriteString(`
    </div>`)
	}

	html.WriteString(fmt.Sprintf(`
    <button onclick="runAutoTool()" style="width:100%%;margin-top:24px;background:var(--gs-blueprint);color:#ffffff;border:none;padding:10px 16px;font-family:inherit;font-size:11px;font-weight:bold;text-transform:uppercase;letter-spacing:0.1em;cursor:pointer">
      EXECUTE CAPABILITY
    </button>

    <div style="margin-top:24px;padding-top:16px;border-top:1px solid var(--gs-border)">
      <label style="display:block;font-size:10px;text-transform:uppercase;letter-spacing:0.1em;color:var(--gs-blueprint);font-weight:bold;margin-bottom:4px">STDOUT / RESULT</label>
      <textarea id="auto_output" rows="5" style="width:100%%;background:var(--gs-bg);border:1px solid var(--gs-border);color:#22c55e;padding:8px 12px;font-family:monospace;font-size:12px;outline:none;resize:none" readonly placeholder="Result output will display here..."></textarea>
    </div>
  </div>
</div>`))

	// JS: gather inputs in the same stable order
	js.WriteString(`async function runAutoTool() {
  document.getElementById('auto_output').value = "Executing command...";
  const inputs = {};
`)

	for _, name := range orderedFields {
		propType := ""
		if prop, ok := properties[name].(map[string]any); ok {
			propType, _ = prop["type"].(string)
		}

		if propType == "boolean" {
			js.WriteString(fmt.Sprintf(`  inputs['%s'] = document.getElementById('input_%s').checked;
`, name, name))
		} else {
			js.WriteString(fmt.Sprintf(`  inputs['%s'] = document.getElementById('input_%s').value;
`, name, name))
		}
	}

	js.WriteString(fmt.Sprintf(`
  try {
    const result = await window.executeTool('%s', inputs);
    try {
      const parsed = JSON.parse(result);
      if (parsed.error) {
        document.getElementById('auto_output').value = "ERROR: " + parsed.error;
      } else if (parsed.result) {
        document.getElementById('auto_output').value = parsed.result;
      } else {
        document.getElementById('auto_output').value = JSON.stringify(parsed, null, 2);
      }
    } catch {
      document.getElementById('auto_output').value = result;
    }
  } catch (e) {
    document.getElementById('auto_output').value = "EXECUTION FAILURE: " + e.message;
  }
}`, manifest.Name))

	return html.String(), js.String()
}
