package secretcmd

import (
	"context"

	"github.com/camem2442/keycli/internal/cli/cliutil"
	"github.com/spf13/cobra"
)

func readCtx(cmd *cobra.Command, command string) context.Context {
	return cliutil.ReadCtx(cmd, command)
}
