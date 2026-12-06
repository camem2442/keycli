package interactive

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/clip"
	"github.com/camem2442/keycli/internal/kcerrors"
	"github.com/camem2442/keycli/internal/resolve"
)

// ClipboardCopyFunc is a function signature for copying secrets with auto-clear.
type ClipboardCopyFunc func(a *app.App, text string, osc52 bool) error

// RunManager launches the full interactive secrets manager TUI.
func RunManager(ctx context.Context, a *app.App, copyFunc ClipboardCopyFunc) error {
	c := newTTYConsole(os.Stdin, os.Stderr)
	return runManager(ctx, a, copyFunc, c)
}

// runManager holds the loop so tests can supply a scripted console.
func runManager(ctx context.Context, a *app.App, copyFunc ClipboardCopyFunc, c console) error {
	if !c.IsTerminal() {
		return fmt.Errorf("대화형 모드는 터미널에서만 지원됩니다")
	}

	// Fetch initial secrets
	items, err := loadItems(ctx, a)
	if err != nil {
		return err
	}

	st := managerState{}

	for {
		filtered := FilterItems(items, st.Query)
		if st.Cursor >= len(filtered) {
			if len(filtered) > 0 {
				st.Cursor = len(filtered) - 1
			} else {
				st.Cursor = 0
			}
		}
		if st.Cursor < 0 {
			st.Cursor = 0
		}

		// Draw Screen in raw mode
		restore, err := c.MakeRaw()
		if err != nil {
			return err
		}
		c.Write(HideCursor)

		// Get terminal height if possible
		_, height, err := c.Size()
		if err != nil || height <= 0 {
			height = 24
		}

		maxDisplay := height - 12
		if maxDisplay < 4 {
			maxDisplay = 4
		}

		start, end := managerWindow(st.Cursor, len(filtered), maxDisplay)
		c.Write(renderManager(items, filtered, st.Cursor, start, end, st.Query, st.Status, st.StatusIsError))

		// Read key
		kp, err := c.ReadKey()

		// Restore terminal before performing any sub-action
		restore()
		c.Write(ShowCursor)

		if err != nil {
			return err
		}

		// Assign into the loop-carried state. A short declaration here would
		// shadow it and discard every transition before the next render.
		var action managerAction
		st, action = handleManagerKey(st, kp, len(filtered), maxDisplay)
		switch action {
		case managerExit:
			c.Write("\n")
			return nil
		case managerCopy:
			if len(filtered) > 0 && st.Cursor < len(filtered) {
				st.Status, st.StatusIsError = copySecret(ctx, a, filtered[st.Cursor].Name, copyFunc)
			}
		case managerView:
			if len(filtered) > 0 && st.Cursor < len(filtered) {
				viewSecretDetails(ctx, a, filtered[st.Cursor].Name)
			}
		case managerAdd:
			newName, err := RunSetWizard(ctx, a, "")
			if err == nil && newName != "" {
				st.Status = fmt.Sprintf("✓ 시크릿 '%s'이(가) 추가되었습니다.", newName)
				items, _ = loadItems(ctx, a)
			} else if err != nil && err != ErrCanceled {
				st.Status = fmt.Sprintf("오류: %v", err)
				st.StatusIsError = true
			}
		case managerDelete:
			if len(filtered) > 0 && st.Cursor < len(filtered) {
				it := filtered[st.Cursor]
				ok, err := PromptConfirm(fmt.Sprintf("정말로 시크릿 '%s'을(를) 삭제하시겠습니까?", it.Name), false)
				if err == nil && ok {
					if err := a.Resolver.Delete(ctx, it.Name); err != nil {
						st.Status = fmt.Sprintf("삭제 실패: %v", err)
						st.StatusIsError = true
					} else {
						st.Status = fmt.Sprintf("✓ 시크릿 '%s'이(가) 삭제되었습니다.", it.Name)
						items, _ = loadItems(ctx, a)
					}
				}
			}
		case managerRefresh:
			items, err = loadItems(ctx, a)
			if err != nil {
				st.Status = fmt.Sprintf("새로고침 실패: %v", err)
				st.StatusIsError = true
			} else {
				st.Status = "목록을 새로고침했습니다."
			}
		}
	}
}

func managerWindow(cursor, total, maxDisplay int) (start, end int) {
	if maxDisplay < 1 {
		maxDisplay = 1
	}
	if cursor >= maxDisplay {
		start = cursor - maxDisplay + 1
	}
	end = start + maxDisplay
	if end > total {
		end = total
	}
	return start, end
}

func renderManager(items, filtered []resolve.ListItem, cursor, start, end int, query, statusMsg string, statusIsError bool) string {
	var b strings.Builder
	// Clear screen and move to top
	b.WriteString("\033[H\033[2J")

	// Header
	b.WriteString(fmt.Sprintf("%s%s🔐 keycli (kc) — 비밀키 및 시크릿 관리자%s\r\n", Bold, Cyan, Reset))
	b.WriteString(fmt.Sprintf("%s────────────────────────────────────────────────────────────%s\r\n", Gray, Reset))
	b.WriteString(fmt.Sprintf("%s검색어:%s %s%s%s%s (등록된 시크릿: %d개 / 검색결과: %d개)\r\n\r\n",
		Bold, Reset, Yellow, query, Reset, Dim, len(items), len(filtered)))

	// List of items
	if len(filtered) == 0 {
		b.WriteString(fmt.Sprintf("  %s일치하는 시크릿이 없습니다. [a] 키를 눌러 새로 추가할 수 있습니다.%s\r\n", Gray, Reset))
	} else {
		for i := start; i < end; i++ {
			it := filtered[i]
			isSelected := (i == cursor)
			prefix := "   "
			nameColor := Reset

			if isSelected {
				prefix = fmt.Sprintf("%s ❯%s ", Cyan, Reset)
				nameColor = fmt.Sprintf("%s%s", Bold, Cyan)
			}

			nameCol := PadRight(it.Name, 24)
			backendCol := ""
			if it.Backend != "" {
				backendCol = fmt.Sprintf("%s[%s]%s", Gray, it.Backend, Reset)
			}
			backendCol = PadRight(backendCol, 12)

			noteCol := ""
			if it.Note != "" {
				noteCol = fmt.Sprintf("%s%s%s", Dim, TruncateString(it.Note, 28), Reset)
			}

			badge := ""
			if it.PolicyDenied {
				badge = fmt.Sprintf(" %s[policy-denied]%s", Red, Reset)
			} else if it.StaleExport {
				badge = fmt.Sprintf(" %s[stale *]%s", Yellow, Reset)
			}

			b.WriteString(fmt.Sprintf("%s%s%s%s %s %s%s\r\n", prefix, nameColor, nameCol, Reset, backendCol, noteCol, badge))
		}
	}

	b.WriteString("\r\n")

	// Selected Item Details Box
	b.WriteString(fmt.Sprintf("%s── 상세 정보 ──────────────────────────────────────────────%s\r\n", Gray, Reset))
	if len(filtered) > 0 && cursor < len(filtered) {
		it := filtered[cursor]
		b.WriteString(fmt.Sprintf("  %s이름:%s %s%s%s", Bold, Reset, Cyan, it.Name, Reset))
		if len(it.Aliases) > 0 {
			b.WriteString(fmt.Sprintf("  %s(별칭: %s)%s", Gray, strings.Join(it.Aliases, ", "), Reset))
		}
		b.WriteString("\r\n")

		backendInfo := it.Backend
		if it.Source != "" {
			backendInfo += fmt.Sprintf(" (%s)", it.Source)
		}
		b.WriteString(fmt.Sprintf("  %s저장소:%s %s\r\n", Bold, Reset, backendInfo))

		if it.Note != "" {
			b.WriteString(fmt.Sprintf("  %s메모:%s %s\r\n", Bold, Reset, it.Note))
		}
		if it.Expires != nil {
			b.WriteString(fmt.Sprintf("  %s만료일:%s %s\r\n", Bold, Reset, *it.Expires))
		}
	} else {
		b.WriteString(fmt.Sprintf("  %s선택된 시크릿이 없습니다.%s\r\n", Gray, Reset))
	}

	b.WriteString(fmt.Sprintf("%s────────────────────────────────────────────────────────────%s\r\n", Gray, Reset))

	// Status / Notification Line
	if statusMsg != "" {
		color := Green
		if statusIsError {
			color = Red
		}
		b.WriteString(fmt.Sprintf("%s%s%s\r\n", color, statusMsg, Reset))
	} else {
		b.WriteString("\r\n")
	}

	// Help / Keybind bar
	b.WriteString(fmt.Sprintf("%s[Enter/c] 복사  [v] 값 보기  [a] 추가  [d] 삭제  [r] 새로고침  [q] 종료%s\r\n", Inverse, Reset))

	return b.String()
}

func loadItems(ctx context.Context, a *app.App) ([]resolve.ListItem, error) {
	items, err := a.Resolver.List(ctx)
	if err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items, nil
}

func copySecret(ctx context.Context, a *app.App, name string, copyFunc ClipboardCopyFunc) (string, bool) {
	if copyFunc == nil {
		// A fallback raw clipboard write would never schedule the auto-clear child.
		return "클립보드 자동 삭제 처리가 없어 복사를 차단했습니다.", true
	}
	val, _, err := a.Resolver.Get(ctx, name)
	if err != nil {
		if kcerrors.Code(err) == kcerrors.ExitDenied {
			return fmt.Sprintf("kc: 정책에 의해 '%s' 읽기가 거부되었습니다.", name), true
		}
		return fmt.Sprintf("복사 실패: %v", err), true
	}
	if err := copyFunc(a, string(val), os.Getenv("KC_CLIP_OSC52") == "1"); err != nil {
		return fmt.Sprintf("클립보드 복사 실패: %v", err), true
	}
	return fmt.Sprintf("✓ '%s' 클립보드에 복사 완료 (%v 후 자동 삭제)", name, clip.AutoClearDelay()), false
}

// secretDetail is the metadata and value the details view renders. It is
// loaded before any prompt so a read error cannot leave the screen half drawn.
type secretDetail struct {
	Name        string
	BackendName string
	Source      string
	Value       []byte
}

func loadSecretDetail(ctx context.Context, a *app.App, name string) (secretDetail, error) {
	val, backendName, src, err := a.Resolver.GetWithSource(ctx, name)
	if err != nil {
		return secretDetail{}, err
	}
	return secretDetail{Name: name, BackendName: backendName, Source: src, Value: val}, nil
}

func renderSecretHeader(d secretDetail) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n%s%s=== 시크릿 상세 정보: %s ===%s\n", Bold, Cyan, d.Name, Reset)
	fmt.Fprintf(&b, "  저장소: %s\n", d.BackendName)
	if d.Source != "" {
		fmt.Fprintf(&b, "  출처:   %s\n", d.Source)
	}
	fmt.Fprintf(&b, "  크기:   %d 바이트\n", len(d.Value))
	return b.String()
}

func renderSecretValue(value []byte, reveal bool) string {
	if reveal {
		return fmt.Sprintf("  %s값:%s    %s\n", Bold, Reset, string(value))
	}
	masked := strings.Repeat("*", len(value))
	if len(value) > 20 {
		masked = strings.Repeat("*", 20) + "..."
	}
	return fmt.Sprintf("  %s값:%s    %s %s(마스킹됨)%s\n", Bold, Reset, masked, Gray, Reset)
}

func viewSecretDetails(ctx context.Context, a *app.App, name string) {
	d, err := loadSecretDetail(ctx, a, name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "\n%s오류: %v%s\n", Red, err, Reset)
		PromptLine("계속하려면 Enter를 누르세요", "")
		return
	}

	fmt.Fprint(os.Stderr, renderSecretHeader(d))
	reveal, _ := PromptConfirm("시크릿 값을 화면에 표시하시겠습니까?", false)
	fmt.Fprint(os.Stderr, renderSecretValue(d.Value, reveal))
	fmt.Fprintln(os.Stderr)
	PromptLine("메뉴로 돌아가려면 Enter를 누르세요", "")
}
