package main

import (
	"log"
	"path/filepath"
	"strings"

	"github.com/fsnotify/fsnotify"
	"forma/internal/registry"
)

// WatchToolsDir starts a filesystem watcher on the tools directory and its subdirectories.
// When a file is modified, created, or deleted, it triggers a registry reload.
func WatchToolsDir(toolsDir string, reg *registry.Registry) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		log.Printf("Warning: failed to create fsnotify watcher: %v", err)
		return
	}

	go func() {
		defer watcher.Close()
		for {
			select {
			case event, ok := <-watcher.Events:
				if !ok {
					return
				}
				// Ignore hidden files and tmp files
				base := filepath.Base(event.Name)
				if strings.HasPrefix(base, ".") || strings.HasSuffix(base, "~") {
					continue
				}

				// Only react to Write, Create, or Remove events
				if event.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Remove) != 0 {
					log.Printf("Tool directory changed (%s). Hot-reloading registry...", event.Name)
					if err := reg.Discover(); err != nil {
						log.Printf("Error reloading registry: %v", err)
					}
					
					// If a new directory was created, we should watch it too
					if event.Op&fsnotify.Create != 0 {
						// Simple heuristic: just re-add the whole tools dir and subdirs
						// In a more robust implementation, we'd check if it's a dir and add it.
					}
				}
			case err, ok := <-watcher.Errors:
				if !ok {
					return
				}
				log.Printf("Watcher error: %v", err)
			}
		}
	}()

	// Add toolsDir itself
	err = watcher.Add(toolsDir)
	if err != nil {
		log.Printf("Warning: failed to watch tools directory: %v", err)
	}

	// Read all subdirectories and add them to the watcher
	entries, err := filepath.Glob(filepath.Join(toolsDir, "*"))
	if err == nil {
		for _, entry := range entries {
			watcher.Add(entry) // ignore errors if it's not a dir
		}
	}
}
