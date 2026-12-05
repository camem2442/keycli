// Package cliutil holds small types shared by the command groups without
// making every group import the root cli package.
package cliutil

// ExitCodeError carries a subprocess exit code through RunE.
type ExitCodeError struct {
	Code int
}

func (e ExitCodeError) Error() string {
	return "exit status"
}
