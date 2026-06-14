#!/usr/bin/env bash

# ====================================================================
# Forma Setup & Installation Script
# ====================================================================
# This script initializes the Forma local workspace directories, verifies
# standard system dependencies (Go, Node, npm), compiles the Go daemon,
# and prepares the Vite React web shell.
# ====================================================================

set -euo pipefail

# Visual Banner
echo -e "\033[1;36m"
echo "===================================================="
echo "    _/_/_/_/    _/_/    _/_/_/    _/_/      _/_/    "
echo "   _/        _/    _/  _/    _/  _/  _/  _/    _/   "
echo "  _/_/_/    _/    _/  _/_/_/    _/  _/  _/_/_/_/    "
echo " _/        _/    _/  _/    _/  _/  _/  _/    _/     "
echo "_/          _/_/    _/    _/  _/  _/  _/    _/      "
echo "===================================================="
echo "        FORMA JUST-IN-TIME ENGINEERING SYSTEM        "
echo "===================================================="
echo -e "\033[0m"

# 1. Verify standard dependencies
echo -e "\033[1;33m[+] Checking local dependencies...\033[0m"

if ! command -v go &> /dev/null; then
    echo -e "\033[1;31m[-] Error: Go is not installed. Please install Go (v1.22+) and try again.\033[0m"
    exit 1
fi
echo "  -> Go version: $(go version)"

if ! command -v node &> /dev/null; then
    echo -e "\033[1;31m[-] Error: Node.js is not installed. Please install Node.js (v18+) and try again.\033[0m"
    exit 1
fi
echo "  -> Node version: $(node --version)"

if ! command -v npm &> /dev/null; then
    echo -e "\033[1;31m[-] Error: npm is not installed. Please install npm and try again.\033[0m"
    exit 1
fi
echo "  -> npm version: $(npm --version)"

# 2. Setup Unix file path directories
echo -e "\033[1;33m[+] Initializing ~/.forma directory structures...\033[0m"
mkdir -p "$HOME/.forma/config"
mkdir -p "$HOME/.forma/sessions"
mkdir -p "$HOME/.forma/docs"
mkdir -p "$HOME/.forma/tools"
mkdir -p "$HOME/.forma/cache"
echo "  -> Directories verified at $HOME/.forma/"

# 3. Compile Go Daemon
echo -e "\033[1;33m[+] Compiling Go Daemon...\033[0m"
mkdir -p dist
go build -o dist/forma ./cmd/forma/main.go
echo -e "\033[1;32m  -> Go daemon compiled successfully at ./dist/forma\033[0m"

# 4. Install & Build Web Frontend
echo -e "\033[1;33m[+] Preparing React web shell frontend...\033[0m"
if [ -d "web" ]; then
    cd web
    echo "  -> Installing frontend node packages..."
    npm install
    echo "  -> Compiling Vite frontend..."
    npm run build
    cd ..
    echo -e "\033[1;32m  -> React shell compiled successfully at ./web/dist\033[0m"
else
    echo -e "\033[1;31m[-] Error: web folder not found. Skipping frontend build.\033[0m"
fi

# Summary instructions
echo -e "\033[1;32m"
echo "===================================================="
echo "            SETUP COMPLETED SUCCESSFULLY            "
echo "===================================================="
echo -e "\033[0m"
echo "To start the engineering system:"
echo "  1. Export your LLM API Key:"
echo -e "     \033[1;36mexport OPENAI_API_KEY=\"your-key-here\"\033[0m"
echo "     (or set OPENAI_API_BASE to point to local Ollama / local LLM)"
echo ""
echo "  2. Start the backend daemon in a terminal pane:"
echo -e "     \033[1;36m./dist/forma\033[0m"
echo ""
echo "  3. Start the Vite React shell in another terminal pane:"
echo -e "     \033[1;36mcd web && npm run dev\033[0m"
echo ""
echo "===================================================="
