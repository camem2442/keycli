package interactive

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// PromptLine prompts the user for a text string with an optional default value.
func PromptLine(label string, defaultVal string) (string, error) {
	return promptLine(os.Stdin, os.Stderr, label, defaultVal)
}

func promptLine(in io.Reader, out io.Writer, label string, defaultVal string) (string, error) {
	return newPromptSession(in, out).Line(label, defaultVal)
}

// promptSession keeps one buffered reader for a sequence of prompts. Creating
// a reader per prompt lets it read ahead and drop the lines a piped caller
// already supplied for the next answer.
type promptSession struct {
	reader *bufio.Reader
	out    io.Writer
	eof    bool
}

func newPromptSession(in io.Reader, out io.Writer) *promptSession {
	return &promptSession{reader: bufio.NewReader(in), out: out}
}

func (s *promptSession) Line(label, defaultVal string) (string, error) {
	line, atEOF, err := readLineStatus(s.reader, s.out, label, defaultVal)
	s.eof = atEOF
	return line, err
}

// AtEOF reports whether the last Line hit end-of-input with no data. A
// required prompt uses it to stop instead of retrying an empty answer forever.
func (s *promptSession) AtEOF() bool { return s.eof }

func (s *promptSession) Confirm(question string, defaultYes bool) (bool, error) {
	return readConfirm(s.reader, s.out, question, defaultYes)
}

func (s *promptSession) Choice(title string, options []string, defaultIdx int) (int, error) {
	return readChoice(s.reader, s.out, title, options, defaultIdx)
}

// readLine reads one line from an existing buffered reader. PromptChoice reuses
// one reader so a piped multi-line answer is not lost to read-ahead buffering.
func readLine(reader *bufio.Reader, out io.Writer, label string, defaultVal string) (string, error) {
	line, _, err := readLineStatus(reader, out, label, defaultVal)
	return line, err
}

// readLineStatus is readLine plus whether the input ended before any answer.
// EOF with a partial line counts as data, not as end-of-input.
func readLineStatus(reader *bufio.Reader, out io.Writer, label string, defaultVal string) (string, bool, error) {
	promptText := label
	if defaultVal != "" {
		promptText += fmt.Sprintf(" %s[%s]%s", Gray, defaultVal, Reset)
	}
	promptText += ": "

	fmt.Fprint(out, promptText)
	line, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return "", false, err
	}
	res := strings.TrimSpace(line)
	atEOF := err == io.EOF && res == ""
	if res == "" && defaultVal != "" {
		return defaultVal, atEOF, nil
	}
	return res, atEOF, nil
}

// PromptPassword prompts for a hidden secret string.
func PromptPassword(label string) ([]byte, error) {
	return promptPassword(int(os.Stdin.Fd()), os.Stderr, label, term.ReadPassword)
}

// promptPassword takes the terminal reader as a function so the label, the
// newline and the error path can be tested without a TTY.
func promptPassword(fd int, out io.Writer, label string, read func(int) ([]byte, error)) ([]byte, error) {
	fmt.Fprintf(out, "%s: ", label)
	b, err := read(fd)
	fmt.Fprintln(out)
	if err != nil {
		return nil, err
	}
	return b, nil
}

// PromptConfirm prompts the user with a yes/no question.
func PromptConfirm(question string, defaultYes bool) (bool, error) {
	return promptConfirm(os.Stdin, os.Stderr, question, defaultYes)
}

func promptConfirm(in io.Reader, out io.Writer, question string, defaultYes bool) (bool, error) {
	return newPromptSession(in, out).Confirm(question, defaultYes)
}

func readConfirm(reader *bufio.Reader, out io.Writer, question string, defaultYes bool) (bool, error) {
	hint := "y/N"
	if defaultYes {
		hint = "Y/n"
	}
	fmt.Fprintf(out, "%s [%s]: ", question, hint)
	line, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return false, err
	}
	ans := strings.ToLower(strings.TrimSpace(line))
	if ans == "" {
		return defaultYes, nil
	}
	if ans == "y" || ans == "yes" {
		return true, nil
	}
	return false, nil
}

// PromptChoice presents a list of numbered choices to the user.
func PromptChoice(title string, options []string, defaultIdx int) (int, error) {
	return promptChoice(os.Stdin, os.Stderr, title, options, defaultIdx)
}

func promptChoice(in io.Reader, out io.Writer, title string, options []string, defaultIdx int) (int, error) {
	return newPromptSession(in, out).Choice(title, options, defaultIdx)
}

func readChoice(reader *bufio.Reader, out io.Writer, title string, options []string, defaultIdx int) (int, error) {
	fmt.Fprintf(out, "%s%s%s\n", Bold, title, Reset)
	for i, opt := range options {
		prefix := " "
		if i == defaultIdx {
			prefix = "*"
		}
		fmt.Fprintf(out, " %s%s%d)%s %s\n", prefix, Cyan, i+1, Reset, opt)
	}
	defaultPrompt := fmt.Sprintf("%d", defaultIdx+1)
	for {
		ans, err := readLine(reader, out, "선택 (번호)", defaultPrompt)
		if err != nil {
			return 0, err
		}
		var idx int
		n, _ := fmt.Sscanf(ans, "%d", &idx)
		if n == 1 && idx >= 1 && idx <= len(options) {
			return idx - 1, nil
		}
		fmt.Fprintf(out, "%s올바른 번호를 입력하세요 (1-%d)%s\n", Yellow, len(options), Reset)
	}
}
