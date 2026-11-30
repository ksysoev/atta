package cmd

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ksysoev/atta/pkg/core"
)

// readyResult is the output of the ready command: the ready tasks in claim order, as a JSON array.
type readyResult []core.Task

// WriteText writes one line per task, e.g. "T-0001  P1  Title"; nothing when no task is ready.
func (r readyResult) WriteText(w io.Writer) error {
	var b strings.Builder

	for i := range r {
		fmt.Fprintf(&b, "%s  P%d  %s\n", r[i].ID, r[i].Priority, r[i].Title)
	}

	if _, err := io.WriteString(w, b.String()); err != nil {
		return fmt.Errorf("failed to write text: %w", err)
	}

	return nil
}

// newReadyCmd returns the ready command, which lists the tasks that can be claimed now.
func newReadyCmd(sess *session) *cobra.Command {
	var filter core.ReadyFilter

	cmd := &cobra.Command{
		Use:   "ready",
		Short: "List tasks that can be claimed now, most urgent first",
		Long: "List open tasks whose blockers and children are all done, ordered by priority " +
			"(lower is more urgent), then oldest first.",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withService(cmd, sess, func(svc *core.Service) error {
				tasks, err := svc.ReadyTasks(cmd.Context(), filter)
				if err != nil {
					return fmt.Errorf("failed to list ready tasks: %w", err)
				}

				return printResult(cmd, readyResult(tasks))
			})
		},
	}

	cmd.Flags().StringVar(&filter.Label, "label", "", "list only tasks with this label")

	return cmd
}
