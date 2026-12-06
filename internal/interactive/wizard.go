package interactive

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/backend"
	"github.com/camem2442/keycli/internal/clip"
	"github.com/camem2442/keycli/internal/secretmeta"
)

// wizardIO is the terminal and clipboard surface the wizard needs. It is an
// explicit parameter so the flow can run against a pipe in tests.
type wizardIO struct {
	session        *promptSession
	out            io.Writer
	readClipboard  func() (string, error)
	clearClipboard func() error
	readPassword   func(string) ([]byte, error)
}

// RunSetWizard guides the user through setting a new or updated secret.
func RunSetWizard(ctx context.Context, a *app.App, initialName string) (string, error) {
	cp := clip.Provider{Config: a.Config}
	return runSetWizard(ctx, a, initialName, wizardIO{
		session:        newPromptSession(os.Stdin, os.Stderr),
		out:            os.Stderr,
		readClipboard:  cp.Read,
		clearClipboard: cp.Clear,
		readPassword:   PromptPassword,
	})
}

func runSetWizard(ctx context.Context, a *app.App, initialName string, wio wizardIO) (string, error) {
	fmt.Fprintf(wio.out, "\n%s%s🔑 keycli 시크릿 저장 마법사%s\n", Bold, Cyan, Reset)
	fmt.Fprintf(wio.out, "%s────────────────────────────%s\n", Gray, Reset)

	name := strings.TrimSpace(initialName)
	for name == "" {
		val, err := wio.session.Line("시크릿 이름 (예: OPENAI_API_KEY, clerk_secret_key)", "")
		if err != nil {
			return "", err
		}
		if wio.session.AtEOF() {
			return "", ErrCanceled
		}
		name = strings.TrimSpace(val)
		if name == "" {
			fmt.Fprintf(wio.out, "%s이름을 입력해주세요.%s\n", Yellow, Reset)
		}
	}

	// Check clipboard availability
	clipText, clipErr := wio.readClipboard()
	hasClipboard := clipErr == nil && len(strings.TrimSpace(clipText)) > 0

	var options []string
	if hasClipboard {
		options = append(options, fmt.Sprintf("클립보드에서 붙여넣기 (%d 글자)", len(strings.TrimSpace(clipText))))
	} else {
		options = append(options, "클립보드에서 붙여넣기 (비어있음)")
	}
	options = append(options, "보안 입력 (화면에 노출되지 않음)")
	options = append(options, "일반 텍스트 입력")

	choice, err := wio.session.Choice("시크릿 값을 입력할 방식을 선택하세요:", options, 0)
	if err != nil {
		return "", err
	}

	var secretValue []byte
	fromClip := false

	switch choice {
	case 0: // Clipboard
		if !hasClipboard {
			// re-read or prompt
			t, err := wio.readClipboard()
			if err != nil || len(strings.TrimSpace(t)) == 0 {
				return "", fmt.Errorf("클립보드에 읽을 수 있는 내용이 없습니다")
			}
			clipText = t
		}
		secretValue = []byte(strings.TrimRight(clipText, "\r\n"))
		fromClip = true
		fmt.Fprintf(wio.out, "%s✓ 클립보드에서 %d 바이트를 읽었습니다.%s\n", Green, len(secretValue), Reset)

	case 1: // Hidden password
		val, err := wio.readPassword("비밀 값 입력")
		if err != nil {
			return "", err
		}
		if len(val) == 0 {
			return "", fmt.Errorf("시크릿 값이 비어 있습니다")
		}
		secretValue = val

	case 2: // Plain text
		val, err := wio.session.Line("시크릿 값 입력", "")
		if err != nil {
			return "", err
		}
		if len(val) == 0 {
			return "", fmt.Errorf("시크릿 값이 비어 있습니다")
		}
		secretValue = []byte(val)
	}

	// Optional Note
	note, err := wio.session.Line("설명/메모 (선택사항, Enter로 건너뛰기)", "")
	if err != nil {
		return "", err
	}

	// Optional Expiry
	var exp *time.Time
	for {
		expStr, err := wio.session.Line("만료일 (YYYY-MM-DD, 선택사항, Enter로 건너뛰기)", "")
		if err != nil {
			return "", err
		}
		expStr = strings.TrimSpace(expStr)
		if expStr == "" {
			break
		}
		t, err := time.Parse("2006-01-02", expStr)
		if err != nil {
			fmt.Fprintf(wio.out, "%s올바른 날짜 형식(YYYY-MM-DD)을 입력하세요.%s\n", Yellow, Reset)
			continue
		}
		exp = &t
		break
	}

	// Save to resolver. The wizard collects no classification, so keep any
	// that the entry already had.
	meta := backend.Meta{Note: note, Expires: exp}
	prev, ok, err := secretmeta.Stored(ctx, a.Resolver, name)
	if err != nil {
		return "", err
	}
	meta = secretmeta.Preserve(prev, ok, meta)
	if err := a.Resolver.Set(ctx, name, secretValue, meta); err != nil {
		return "", err
	}

	// Clear clipboard if fromClip
	if fromClip {
		_ = wio.clearClipboard()
	}

	fmt.Fprintf(wio.out, "%s✓ 시크릿 '%s'이(가) 안전하게 저장되었습니다.%s\n\n", Green, name, Reset)
	return name, nil
}
