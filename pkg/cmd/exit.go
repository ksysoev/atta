package cmd

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"
)

// Process exit codes. Agent instructions can branch on them, so they are part of the CLI contract.
const (
	// ExitOK means the command succeeded.
	ExitOK = 0
	// ExitError means the command failed.
	ExitError = 1
	// ExitUsage means the command was called with invalid flags or arguments.
	ExitUsage = 2
)

// UsageError reports that a command was called incorrectly, e.g. with an unknown flag.
type UsageError struct {
	err error
}

// NewUsageError wraps err as a UsageError.
func NewUsageError(err error) *UsageError {
	return &UsageError{err: err}
}

// Error returns the message of the wrapped error.
func (e *UsageError) Error() string {
	return e.err.Error()
}

// Unwrap returns the wrapped error.
func (e *UsageError) Unwrap() error {
	return e.err
}

// ExitCode maps an error returned by a command to the process exit code.
func ExitCode(err error) int {
	if err == nil {
		return ExitOK
	}

	if _, ok := errors.AsType[*UsageError](err); ok {
		return ExitUsage
	}

	return ExitError
}

// Execute runs the command with ctx, prints any error to the command's stderr and returns the
// process exit code. Usage errors are followed by a hint to run --help.
func Execute(ctx context.Context, cmd *cobra.Command) int {
	failed, err := cmd.ExecuteContextC(ctx)
	if err == nil {
		return ExitOK
	}

	stderr := cmd.ErrOrStderr()
	_, _ = fmt.Fprintf(stderr, "Error: %v\n", err)

	code := ExitCode(err)
	if code == ExitUsage {
		_, _ = fmt.Fprintf(stderr, "Run '%s --help' for usage.\n", failed.CommandPath())
	}

	return code
}
