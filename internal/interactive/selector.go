package interactive

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/camem2442/keycli/internal/resolve"
)

var ErrCanceled = errors.New("canceled by user")

// MatchItem checks if item matches query (case-insensitive substring on Name, Aliases, Note).
func MatchItem(item resolve.ListItem, query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	if strings.Contains(strings.ToLower(item.Name), q) {
		return true
	}
	for _, alias := range item.Aliases {
		if strings.Contains(strings.ToLower(alias), q) {
			return true
		}
	}
	if strings.Contains(strings.ToLower(item.Note), q) {
		return true
	}
	return false
}

// FilterItems returns items matching query.
func FilterItems(items []resolve.ListItem, query string) []resolve.ListItem {
	if query == "" {
		return items
	}
	var res []resolve.ListItem
	for _, it := range items {
		if MatchItem(it, query) {
			res = append(res, it)
		}
	}
	return res
}

// PickSecret opens an interactive fuzzy search & selection prompt.
func PickSecret(ctx context.Context, items []resolve.ListItem, promptTitle string) (*resolve.ListItem, error) {
	if len(items) == 0 {
		return nil, fmt.Errorf("등록된 시크릿이 없습니다")
	}
	c := newTTYConsole(os.Stdin, os.Stderr)
	return pickSecret(items, promptTitle, c)
}

// pickSecret holds the loop so tests can supply a scripted console.
func pickSecret(items []resolve.ListItem, promptTitle string, c console) (*resolve.ListItem, error) {
	if !c.IsTerminal() {
		return nil, fmt.Errorf("대화형 선택은 터미널에서만 지원됩니다")
	}
	restore, err := c.MakeRaw()
	if err != nil {
		return nil, err
	}
	defer restore()
	defer c.Write(ShowCursor)

	c.Write(HideCursor)

	st := pickerState{}
	maxDisplay := 8

	renderLines := 0

	clearRender := func() {
		if renderLines > 0 {
			// Move cursor up renderLines and clear down
			c.Write(fmt.Sprintf("\033[%dA\r\033[J", renderLines))
			renderLines = 0
		}
	}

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

		clearRender()

		start, end := managerWindow(st.Cursor, len(filtered), maxDisplay)

		var lines []string

		title := promptTitle
		if title == "" {
			title = "시크릿 선택"
		}
		lines = append(lines, fmt.Sprintf("%s%s%s (총 %d개)", Bold, title, Reset, len(filtered)))
		lines = append(lines, fmt.Sprintf("%s검색:%s %s%s%s", Cyan, Reset, Yellow, st.Query, Reset))

		if len(filtered) == 0 {
			lines = append(lines, fmt.Sprintf("  %s일치하는 시크릿이 없습니다%s", Gray, Reset))
		} else {
			for i := start; i < end; i++ {
				it := filtered[i]
				isSelected := (i == st.Cursor)
				prefix := "  "
				nameStyle := ""
				resetStyle := ""

				if isSelected {
					prefix = fmt.Sprintf("%s❯%s ", Cyan, Reset)
					nameStyle = fmt.Sprintf("%s%s", Bold, Cyan)
					resetStyle = Reset
				}

				extra := ""
				if it.Backend != "" {
					extra += fmt.Sprintf(" %s[%s]%s", Gray, it.Backend, Reset)
				}
				if it.Note != "" {
					extra += fmt.Sprintf(" %s(%s)%s", Dim, TruncateString(it.Note, 25), Reset)
				}
				if it.PolicyDenied {
					extra += fmt.Sprintf(" %s[policy]%s", Red, Reset)
				}

				line := fmt.Sprintf("%s%s%s%s%s", prefix, nameStyle, it.Name, resetStyle, extra)
				lines = append(lines, line)
			}
		}

		lines = append(lines, fmt.Sprintf("%s[↑/↓/j/k] 이동  [Enter] 선택  [Esc/Ctrl+C] 취소%s", Gray, Reset))

		for _, l := range lines {
			c.Write(l + "\r\n")
		}
		renderLines = len(lines)

		kp, err := c.ReadKey()
		if err != nil {
			clearRender()
			return nil, err
		}

		// Assign into the loop-carried state: a := here would shadow it and
		// discard every transition before the next render.
		var action pickerAction
		st, action = handlePickerKey(st, kp, len(filtered), maxDisplay)
		switch action {
		case pickerCancel:
			clearRender()
			return nil, ErrCanceled
		case pickerSelect:
			clearRender()
			if len(filtered) > 0 && st.Cursor < len(filtered) {
				selected := filtered[st.Cursor]
				return &selected, nil
			}
			return nil, ErrCanceled
		}
	}
}
