package cli

import (
	"io"
	"os"
	"strings"
	"time"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/clip"
	"github.com/spf13/cobra"
)

func newClipWaitClearCmd(a *app.App) *cobra.Command {
	cmd := &cobra.Command{
		Use:    "_clip-wait-clear",
		Hidden: true,
		Short:  "Wait and clear clipboard if unchanged (internal)",
		RunE: func(cmd *cobra.Command, args []string) error {
			// The checksum travels over stdin so it never appears in argv.
			raw, err := io.ReadAll(io.LimitReader(os.Stdin, 256))
			if err != nil {
				return nil
			}
			checksum := strings.TrimSpace(string(raw))
			if checksum == "" {
				return nil
			}
			time.Sleep(clip.AutoClearDelay())
			cp := clip.Provider{Config: a.Config, OSC52Enabled: os.Getenv("KC_CLIP_OSC52") == "1"}
			cur, err := cp.Read()
			if err != nil {
				return nil
			}
			if clip.Checksum(cur) == checksum {
				_ = cp.Clear()
			}
			return nil
		},
	}
	return cmd
}
