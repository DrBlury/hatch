// Package commands exposes Hatch's original command constructors.
package commands

import (
	"github.com/drblury/hatch/internal/commands"
	"github.com/spf13/cobra"
)

func NewInitCmd() *cobra.Command { return commands.NewInitCmd() }
