package interactive

import (
	"fmt"
	"io"
	"os"

	"golang.org/x/term"
)

// console is the terminal surface the interactive loops need. Production
// wraps os.Stdin/os.Stderr; tests drive a scripted implementation so the
// loop wiring itself can be exercised without a TTY.
type console interface {
	IsTerminal() bool
	MakeRaw() (restore func(), err error)
	Size() (width, height int, err error)
	ReadKey() (KeyPress, error)
	Write(s string)
}

type ttyConsole struct {
	in  *os.File
	out io.Writer
}

func newTTYConsole(in *os.File, out io.Writer) ttyConsole {
	return ttyConsole{in: in, out: out}
}

func (c ttyConsole) IsTerminal() bool { return IsTerminal(c.in) }

func (c ttyConsole) MakeRaw() (func(), error) {
	fd := int(c.in.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return nil, err
	}
	return func() { _ = term.Restore(fd, state) }, nil
}

func (c ttyConsole) Size() (int, int, error) {
	return term.GetSize(int(c.in.Fd()))
}

func (c ttyConsole) ReadKey() (KeyPress, error) { return ReadKey(c.in) }

func (c ttyConsole) Write(s string) { fmt.Fprint(c.out, s) }
