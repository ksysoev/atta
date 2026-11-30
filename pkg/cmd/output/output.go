// Package output renders command results either as human-readable text or as JSON, so every
// atta command honours the --json flag the same way.
//
// A command builds a result value, then prints it:
//
//	p := output.New(cmd.OutOrStdout(), jsonFlag)
//	return p.Print(result)
package output

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Texter is implemented by command results. WriteText writes the human-readable form of the
// result to w; the JSON form is produced with encoding/json, so results also define their
// JSON field names with struct tags.
type Texter interface {
	WriteText(w io.Writer) error
}

// Printer writes command results to a writer, as JSON or as text.
type Printer struct {
	w      io.Writer
	asJSON bool
}

// New creates a Printer that writes to w. When asJSON is true, results are written as one JSON
// document per line; otherwise their WriteText method is used.
func New(w io.Writer, asJSON bool) *Printer {
	return &Printer{w: w, asJSON: asJSON}
}

// Print writes result in the Printer's format. JSON output does not escape HTML characters.
// It returns an error if result is nil or if encoding or writing fails.
func (p *Printer) Print(result Texter) error {
	if result == nil {
		return errors.New("no result to print")
	}

	if !p.asJSON {
		if err := result.WriteText(p.w); err != nil {
			return fmt.Errorf("failed to write output: %w", err)
		}

		return nil
	}

	enc := json.NewEncoder(p.w)
	enc.SetEscapeHTML(false) // agents read titles and paths verbatim

	if err := enc.Encode(result); err != nil {
		return fmt.Errorf("failed to write JSON output: %w", err)
	}

	return nil
}
