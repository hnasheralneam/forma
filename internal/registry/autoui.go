package registry

import (
	"fmt"
	"strings"
)

// GenerateAutoUI automatically generates ui.html and ui.js content from the tool manifest's input schema
func GenerateAutoUI(manifest ToolManifest) (string, string) {
	var html strings.Builder
	var js strings.Builder

	// Setup UI HTML
	html.WriteString(fmt.Sprintf(`<div class="p-6 font-mono text-slate-100 max-w-xl mx-auto bg-slate-900 border border-cyan-500/20 shadow-lg shadow-cyan-500/5 relative">
  <h2 class="text-xl font-bold uppercase tracking-wider text-cyan-400 mb-1">%s</h2>
  <p class="text-xs text-slate-400 mb-6 uppercase">%s</p>
  
  <div class="space-y-4">`, manifest.Name, manifest.Description))

	properties, _ := manifest.InputSchema["properties"].(map[string]any)
	required, _ := manifest.InputSchema["required"].([]any)
	isRequired := func(name string) bool {
		for _, req := range required {
			if str, ok := req.(string); ok && str == name {
				return true
			}
		}
		return false
	}

	var fields []string

	for name, propVal := range properties {
		prop, ok := propVal.(map[string]any)
		if !ok {
			continue
		}

		fields = append(fields, name)

		label := name
		if isRequired(name) {
			label = label + " *"
		}

		desc, _ := prop["description"].(string)
		propType, _ := prop["type"].(string)
		enumList, _ := prop["enum"].([]any)

		html.WriteString(fmt.Sprintf(`
    <div>
      <label class="block text-xs uppercase tracking-wider text-cyan-300 font-bold mb-1">%s</label>`, label))

		if len(enumList) > 0 {
			html.WriteString(fmt.Sprintf(`
      <select id="input_%s" class="w-full bg-slate-950 border border-cyan-500/20 text-slate-100 px-3 py-2 text-xs focus:border-cyan-400 focus:outline-none">`, name))
			for _, val := range enumList {
				html.WriteString(fmt.Sprintf(`
        <option value="%v">%v</option>`, val, val))
			}
			html.WriteString(`
      </select>`)
		} else if propType == "boolean" {
			html.WriteString(fmt.Sprintf(`
      <input type="checkbox" id="input_%s" class="mr-2 bg-slate-950 border border-cyan-500/20 text-cyan-500 focus:ring-0">`, name))
		} else if name == "data" || name == "text" || name == "content" || name == "plaintext" || name == "ciphertext" || strings.Contains(strings.ToLower(desc), "long") {
			html.WriteString(fmt.Sprintf(`
      <textarea id="input_%s" rows="4" class="w-full bg-slate-950 border border-cyan-500/20 text-slate-100 px-3 py-2 text-xs focus:border-cyan-400 focus:outline-none resize-none" placeholder="%s"></textarea>`, name, desc))
		} else {
			inputType := "text"
			if propType == "integer" || propType == "number" {
				inputType = "number"
			}
			html.WriteString(fmt.Sprintf(`
      <input type="%s" id="input_%s" class="w-full bg-slate-950 border border-cyan-500/20 text-slate-100 px-3 py-2 text-xs focus:border-cyan-400 focus:outline-none" placeholder="%s">`, inputType, name, desc))
		}

		if desc != "" && !(name == "data" || name == "text" || name == "content" || name == "plaintext" || name == "ciphertext" || strings.Contains(strings.ToLower(desc), "long")) {
			html.WriteString(fmt.Sprintf(`
      <p class="text-[10px] text-slate-500 mt-0.5">%s</p>`, desc))
		}

		html.WriteString(`
    </div>`)
	}

	// Add execution button and output textarea
	html.WriteString(fmt.Sprintf(`
    <button onclick="runAutoTool()" class="w-full mt-6 bg-cyan-950 hover:bg-cyan-900 border border-cyan-400 text-cyan-400 py-2.5 text-xs font-bold uppercase tracking-widest transition-all">
      EXECUTE CAPABILITY
    </button>
    
    <div class="mt-6 pt-4 border-t border-cyan-500/10">
      <label class="block text-xs uppercase tracking-wider text-cyan-300 font-bold mb-1">STDOUT / RESULT</label>
      <textarea id="auto_output" rows="5" class="w-full bg-slate-950 border border-cyan-500/20 text-green-400 px-3 py-2 text-xs font-mono focus:outline-none" readonly placeholder="Result output will display here..."></textarea>
    </div>
  </div>
</div>`))

	// Setup JS
	js.WriteString(`async function runAutoTool() {
  document.getElementById('auto_output').value = "Executing command...";
  const inputs = {};
`)

	for _, name := range fields {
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
