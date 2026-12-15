package ui

import (
	"fmt"
	"strings"

	"github.com/drblury/hatch/internal/scaffold"
)

// Plain output stays suitable for scripts. Only a terminal receives styles.
func Created(p scaffold.Project, fileCount int) string {
	if !AutoLaunch() {
		return "Created " + p.Module
	}
	var parts []string
	db := p.DB()
	if db == "optional" {
		db = "memory (MongoDB optional)"
	}
	parts = append(parts, projectTitle(p), p.Transport, db)
	if p.HasKV() {
		parts = append(parts, p.KV)
	}
	return "\n  " + mint.Render("✓ ") + strong.Render("Created "+p.Module) + muted.Render(fmt.Sprintf("   ·   %d files", fileCount)) +
		"\n    " + muted.Render(strings.Join(parts, "  ·  ")) + "\n\n  " + accent.Render("Run locally")
}

func Heading(s string) string {
	if !AutoLaunch() {
		return s
	}
	return "  " + accent.Render(plain(s))
}
