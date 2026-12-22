package cli

import (
	"strings"
	"testing"
)

func TestChangelogPlain(t *testing.T) {
	r := run(t, runOpts{}, "changelog")
	if r.code != 0 || r.stderr != "" {
		t.Fatalf("code=%d stderr=%q", r.code, r.stderr)
	}
	assertNoANSI(t, r.stdout)
	if !strings.Contains(r.stdout, "# Changelog") || !strings.Contains(r.stdout, "## [0.1.0]") {
		t.Fatalf("output:\n%s", r.stdout)
	}
}

func TestChangelogStyled(t *testing.T) {
	r := run(t, runOpts{tty: true}, "changelog")
	if r.code != 0 {
		t.Fatalf("code=%d stderr=%q", r.code, r.stderr)
	}
	if !strings.Contains(r.stdout, "\x1b[") {
		t.Fatalf("styled output expected:\n%s", r.stdout)
	}
	if !strings.Contains(r.stdout, "Changelog") {
		t.Fatalf("output missing heading:\n%s", r.stdout)
	}
}
