package ui

import (
	"bytes"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/drblury/hatch/examples"
)

func TestExamplesReachReviewUnchanged(t *testing.T) {
	for _, entry := range examples.List() {
		t.Run(entry.ID, func(t *testing.T) {
			want, err := examples.Project(entry.ID)
			if err != nil {
				t.Fatal(err)
			}
			recipe, err := want.Encode()
			if err != nil {
				t.Fatal(err)
			}
			m := launcher(t, nil)
			typeText(m, "/examples")
			key(m, tea.KeyEnter)
			if m.current() != recipes {
				t.Fatal(m.View())
			}
			chooseRow(t, m, entry.ID)
			if m.current() != name || m.project.ProjectName != want.ProjectName {
				t.Fatal(m.View())
			}
			key(m, tea.KeyEnter)
			got, err := m.project.Encode()
			if err != nil || !bytes.Equal(recipe, got) || m.operation != "" || m.current() != review || m.confirmed || m.planError != nil {
				t.Fatalf("recipe changed before review: %v %v\n%s\n%s", err, m.planError, recipe, got)
			}
		})
	}
}
