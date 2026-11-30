package cmd

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/ksysoev/atta/pkg/cmd/output"
)

// queueInitResult is the output of the init command.
type queueInitResult struct {
	Queue   string `json:"queue"`
	Path    string `json:"path"`
	Created bool   `json:"created"`
}

// WriteText writes whether the queue was created or already existed, and where it is stored.
func (r queueInitResult) WriteText(w io.Writer) error {
	format := "Created queue %q at %s\n"
	if !r.Created {
		format = "Queue %q already exists at %s\n"
	}

	if _, err := fmt.Fprintf(w, format, r.Queue, r.Path); err != nil {
		return fmt.Errorf("failed to write text: %w", err)
	}

	return nil
}

// newQueueInitCmd returns the init command, which creates the selected queue. Running it on an
// existing queue succeeds and leaves the queue's data unchanged.
func newQueueInitCmd(sess *session) *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Create the queue selected by --queue if it does not exist",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			created, location, err := initQueue(cmd.Context(), sess.cfg)
			if err != nil {
				return err
			}

			return printResult(cmd, queueInitResult{Queue: sess.cfg.QueueName, Path: location, Created: created})
		},
	}
}

// printResult prints result to the command's stdout, as JSON when --json is set.
func printResult(cmd *cobra.Command, result output.Texter) error {
	asJSON, err := cmd.Flags().GetBool("json")
	if err != nil {
		return fmt.Errorf("failed to read --json flag: %w", err)
	}

	return output.New(cmd.OutOrStdout(), asJSON).Print(result)
}
