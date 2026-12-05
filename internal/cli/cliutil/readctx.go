package cliutil

import (
	"context"

	"github.com/camem2442/keycli/internal/middleware"
	"github.com/spf13/cobra"
)

// ReadCtx tags the command context with the command name for audit. Command
// groups share it without importing the root cli package.
func ReadCtx(cmd *cobra.Command, command string) context.Context {
	return middleware.WithCommand(cmd.Context(), command)
}
