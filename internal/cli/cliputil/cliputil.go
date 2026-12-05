// Package cliputil shares clipboard copy-and-clear behavior between the root
// package and command groups.
package cliputil

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/clip"
)

// CopyWithAutoClear writes text and schedules a clear after the
// auto-clear delay. Unlike clip.Provider.CopyWithAutoClear, the wait happens in
// a detached child process so it survives the kc process exiting (export).
func CopyWithAutoClear(a *app.App, text string, osc52 bool) error {
	delay := clip.AutoClearDelay()
	cp := clip.Provider{Config: a.Config, OSC52Enabled: osc52}
	sum := clip.Checksum(text)
	if err := cp.Write(text); err != nil {
		return err
	}
	if os.Getenv("KC_CP_WAIT_CLEAR") == "1" {
		time.Sleep(delay + 50*time.Millisecond)
		cur, err := cp.Read()
		if err == nil && clip.Checksum(cur) == sum {
			_ = cp.Clear()
		}
		return nil
	}
	// Pass the checksum over a pipe instead of argv: the checksum of a secret
	// is sensitive (it allows offline guesses and equality checks).
	pr, pw, err := os.Pipe()
	if err != nil {
		fmt.Fprintf(os.Stderr, "kc: 경고: 클립보드 자동 삭제 예약 실패: %v\n", err)
		return nil
	}
	clearCmd := exec.Command(os.Args[0], "_clip-wait-clear")
	clearCmd.Env = os.Environ()
	clearCmd.Stdin = pr
	clearCmd.Stdout = nil
	clearCmd.Stderr = nil
	if err := clearCmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		fmt.Fprintf(os.Stderr, "kc: 경고: 클립보드 자동 삭제 예약 실패: %v\n", err)
		return nil
	}
	_, writeErr := io.WriteString(pw, sum+"\n")
	_ = pw.Close()
	_ = pr.Close()
	if writeErr != nil {
		fmt.Fprintf(os.Stderr, "kc: 경고: 클립보드 자동 삭제 예약 실패: %v\n", writeErr)
	}
	return nil
}
