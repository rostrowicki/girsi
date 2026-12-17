package chatlog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWriteAndSafeNames(t *testing.T) {
	dir := t.TempDir()
	l := New(dir)
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := l.Write("twitch", "#chan", ts, "<a> hi\nthere"); err != nil {
		t.Fatal(err)
	}
	if err := l.Write("tw/../x", `#a:b`, ts, "x"); err != nil {
		t.Fatal(err)
	}
	l.Close()

	b, err := os.ReadFile(filepath.Join(dir, "twitch", "#chan.log"))
	if err != nil || string(b) != "2026-01-02 03:04:05 <a> hi there\n" {
		t.Fatalf("%q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "tw_.._x", "#a_b.log")); err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(safe("../.."), `/\`) {
		t.Fatal("unsafe")
	}
}
