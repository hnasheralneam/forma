package registry

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// InstallDependencies parses import statements from the backend script and runs package managers to install them.
func InstallDependencies(toolDir string, backendFileName string, backendCode string) error {
	if backendFileName == "" || backendCode == "" {
		return nil
	}

	ext := filepath.Ext(backendFileName)
	switch ext {
	case ".py":
		return installPythonDependencies(toolDir, backendCode)
	case ".js", ".ts":
		return installNodeDependencies(toolDir, backendCode)
	case ".go":
		return installGoDependencies(toolDir)
	}

	return nil
}

func installPythonDependencies(toolDir string, code string) error {
	// Find all imports
	re1 := regexp.MustCompile(`(?m)^\s*import\s+([a-zA-Z0-9_,\s]+)`)
	re2 := regexp.MustCompile(`(?m)^\s*from\s+([a-zA-Z0-9_]+)\s+import`)

	packages := make(map[string]bool)

	// Standard python libraries to ignore
	stdLib := map[string]bool{
		"sys": true, "os": true, "json": true, "base64": true, "time": true,
		"hashlib": true, "math": true, "random": true, "datetime": true,
		"subprocess": true, "urllib": true, "collections": true, "shutil": true,
		"re": true, "tempfile": true, "io": true, "socket": true, "threading": true,
		"csv": true, "ast": true, "argparse": true, "logging": true, "xml": true,
		"html": true, "struct": true, "ctypes": true, "traceback": true, "copy": true,
		"fnmatch": true, "glob": true, "pathlib": true, "uuid": true, "enum": true,
		"typing": true, "contextlib": true, "functools": true, "itertools": true,
		"abc": true, "inspect": true, "unittest": true, "pickle": true, "zlib": true,
		"gzip": true, "tarfile": true, "zipfile": true, "select": true, "signal": true,
	}

	// Package mappings (import name -> pip package name)
	pipMappings := map[string]string{
		"Crypto":      "pycryptodome",
		"Cryptodome":  "pycryptodome",
		"yaml":        "PyYAML",
		"bs4":         "beautifulsoup4",
		"PIL":         "Pillow",
		"numpy":       "numpy",
		"pandas":      "pandas",
		"requests":    "requests",
		"jinja2":      "Jinja2",
		"sqlalchemy":  "SQLAlchemy",
		"redis":       "redis",
		"pg":          "psycopg2",
		"psycopg2":    "psycopg2",
		"mysql":       "mysql-connector-python",
		"dotenv":      "python-dotenv",
		"flask":       "Flask",
		"fastapi":     "fastapi",
		"uvicorn":     "uvicorn",
		"pydantic":    "pydantic",
	}

	// Check re1
	matches1 := re1.FindAllStringSubmatch(code, -1)
	for _, m := range matches1 {
		if len(m) > 1 {
			parts := strings.Split(m[1], ",")
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if p != "" {
					packages[p] = true
				}
			}
		}
	}

	// Check re2
	matches2 := re2.FindAllStringSubmatch(code, -1)
	for _, m := range matches2 {
		if len(m) > 1 {
			p := strings.TrimSpace(m[1])
			if p != "" {
				packages[p] = true
			}
		}
	}

	// Also look for an existing requirements.txt
	reqPath := filepath.Join(toolDir, "requirements.txt")
	if _, err := os.Stat(reqPath); err == nil {
		log.Printf("requirements.txt found, installing via pip")
		return runCommand("pip3", "install", "--break-system-packages", "-r", reqPath)
	}

	var toInstall []string
	for p := range packages {
		if stdLib[p] {
			continue
		}
		pipName := p
		if mapped, ok := pipMappings[p]; ok {
			pipName = mapped
		}
		toInstall = append(toInstall, pipName)
	}

	if len(toInstall) == 0 {
		return nil
	}

	log.Printf("Installing python dependencies for tool: %v", toInstall)
	for _, pkg := range toInstall {
		// Try pip3 install with --break-system-packages first (Debian/Ubuntu PEP 668)
		err := runCommand("pip3", "install", "--break-system-packages", pkg)
		if err != nil {
			// Try without --break-system-packages
			err = runCommand("pip3", "install", pkg)
			if err != nil {
				// Try with pip
				_ = runCommand("pip", "install", pkg)
			}
		}
	}

	return nil
}

func installNodeDependencies(toolDir string, code string) error {
	packageJsonPath := filepath.Join(toolDir, "package.json")
	if _, err := os.Stat(packageJsonPath); err == nil {
		log.Printf("package.json found, running npm install")
		return runCommandInDir(toolDir, "npm", "install")
	}

	// Parse imports / require statements
	re1 := regexp.MustCompile(`(?m)require\(['"]([^'"]+)['"]\)`)
	re2 := regexp.MustCompile(`(?m)import\s+.*\s+from\s+['"]([^'"]+)['"]`)

	packages := make(map[string]bool)

	matches1 := re1.FindAllStringSubmatch(code, -1)
	for _, m := range matches1 {
		if len(m) > 1 {
			p := m[1]
			if !strings.HasPrefix(p, ".") && !strings.HasPrefix(p, "/") {
				packages[p] = true
			}
		}
	}

	matches2 := re2.FindAllStringSubmatch(code, -1)
	for _, m := range matches2 {
		if len(m) > 1 {
			p := m[1]
			if !strings.HasPrefix(p, ".") && !strings.HasPrefix(p, "/") {
				packages[p] = true
			}
		}
	}

	// Filter node builtins
	builtins := map[string]bool{
		"fs": true, "path": true, "crypto": true, "http": true, "https": true,
		"os": true, "events": true, "util": true, "stream": true, "child_process": true,
	}

	var toInstall []string
	for p := range packages {
		if builtins[p] {
			continue
		}
		toInstall = append(toInstall, p)
	}

	if len(toInstall) == 0 {
		return nil
	}

	if _, err := os.Stat(packageJsonPath); os.IsNotExist(err) {
		dummyJSON := fmt.Sprintf(`{
  "name": "%s",
  "version": "1.0.0",
  "description": "Auto-generated dependencies",
  "private": true
}`, filepath.Base(toolDir))
		_ = os.WriteFile(packageJsonPath, []byte(dummyJSON), 0644)
	}

	log.Printf("Installing npm dependencies for tool: %v", toInstall)
	args := append([]string{"install"}, toInstall...)
	return runCommandInDir(toolDir, "npm", args...)
}

func installGoDependencies(toolDir string) error {
	goModPath := filepath.Join(toolDir, "go.mod")
	if _, err := os.Stat(goModPath); err == nil {
		log.Printf("go.mod found, running go mod tidy")
		return runCommandInDir(toolDir, "go", "mod", "tidy")
	}
	return nil
}

func runCommand(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("command failed: %v, output: %s", err, string(out))
	}
	return nil
}

func runCommandInDir(dir, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("command failed in dir %s: %v, output: %s", dir, err, string(out))
	}
	return nil
}
