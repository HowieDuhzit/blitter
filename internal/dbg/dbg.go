// Package dbg is a tiny append-only debug logger shared by all components,
// enabled by the BLIT_DEBUG env var. Single handle + mutex so concurrent
// writers never clobber each other's output.
package dbg

import (
	"fmt"
	"os"
	"sync"
)

var (
	mu sync.Mutex
	f  *os.File
)

// Init opens (or reuses) the debug sink. Safe to call multiple times.
func Init(path string) {
	if path == "" {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	if f != nil {
		return
	}
	f, _ = os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
}

// Log appends a formatted line when debugging is enabled.
func Log(format string, args ...any) {
	mu.Lock()
	defer mu.Unlock()
	if f == nil {
		return
	}
	fmt.Fprintf(f, format+"\n", args...)
}
