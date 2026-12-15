package commands

import (
	"github.com/drblury/hatch/internal/commands"
	"github.com/spf13/cobra"
)

func NewHandlerCmd() *cobra.Command { return commands.NewHandlerCmd() }
