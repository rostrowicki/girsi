// Package chatlog appends chat lines to per-window log files.
package chatlog

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Logger writes <dir>/<net>/<window>.log. Files are opened lazily and kept open.
type Logger struct {
	dir   string
	mu    sync.Mutex
	files map[string]*os.File
}

func New(dir string) *Logger { return &Logger{dir: dir, files: map[string]*os.File{}} }

// Write appends one timestamped line.
func (l *Logger) Write(net, window string, t time.Time, text string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := safe(net) + string(filepath.Separator) + safe(window)
	f, ok := l.files[key]
	if !ok {
		p := filepath.Join(l.dir, safe(net), safe(window)+".log")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		var err error
		if f, err = os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err != nil {
			return err
		}
		l.files[key] = f
	}
	_, err := fmt.Fprintf(f, "%s %s\n", t.Format("2006-01-02 15:04:05"), strings.ReplaceAll(text, "\n", " "))
	return err
}

func (l *Logger) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, f := range l.files {
		f.Close()
		delete(l.files, k)
	}
}

// safe maps a name to a file-name-safe form (no path separators or reserved characters).
func safe(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`\/:*?"<>|`, r) || r < 32 {
			return '_'
		}
		return r
	}, s)
	s = strings.Trim(s, ". ")
	if s == "" {
		return "_"
	}
	return s
}
