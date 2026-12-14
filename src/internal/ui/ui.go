// Package ui holds the console output helpers shared by every command:
// serialized writers (workers print concurrently) and the error type that
// carries a process exit status.
package ui

import (
	"fmt"
	"io"
	"os"
	"sync"
)

var (
	mu sync.Mutex
	// Stdout and Stderr can be replaced in tests.
	Stdout io.Writer = os.Stdout
	Stderr io.Writer = os.Stderr
)

// Printf writes to standard output.
func Printf(format string, args ...any) {
	mu.Lock()
	defer mu.Unlock()
	fmt.Fprintf(Stdout, format, args...)
}

// Errf writes to standard error without a prefix.
func Errf(format string, args ...any) {
	mu.Lock()
	defer mu.Unlock()
	fmt.Fprintf(Stderr, format, args...)
}

// Warnf prints "warning: ..." to standard error.
func Warnf(format string, args ...any) {
	Errf("warning: "+format+"\n", args...)
}

// ExitError ends the program with Code. A non-empty Msg is printed as
// "error: Msg" first; usage errors use Code 2 and print their own text.
type ExitError struct {
	Code int
	Msg  string
}

func (e *ExitError) Error() string { return e.Msg }

// Errorf returns an ExitError with status 1.
func Errorf(format string, args ...any) error {
	return &ExitError{Code: 1, Msg: fmt.Sprintf(format, args...)}
}

// Status returns an ExitError that only sets the exit status.
func Status(code int) error { return &ExitError{Code: code} }
