package cmd

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/ksysoev/atta/pkg/core"
)

// addResult is the output of the add command: the created task.
type addResult struct {
	core.Task
}

// WriteText writes the ID of the created task.
func (r *addResult) WriteText(w io.Writer) error {
	if _, err := fmt.Fprintln(w, r.ID); err != nil {
		return fmt.Errorf("failed to write text: %w", err)
	}

	return nil
}

// showResult is the output of the show command: a task and the IDs of its children.
type showResult struct {
	core.TaskDetails
}

// WriteText writes the task's fields, one per line, followed by its body.
func (r *showResult) WriteText(w io.Writer) error {
	var b strings.Builder

	field := func(name, value string) {
		fmt.Fprintf(&b, "%-12s %s\n", name+":", value)
	}

	field("ID", string(r.ID))
	field("Title", r.Title)
	field("Status", string(r.Status))
	field("Priority", fmt.Sprint(r.Priority))
	field("Parent", orDash(string(r.ParentID)))
	field("Labels", orDash(strings.Join(r.Labels, ", ")))
	field("Created by", orDash(r.CreatedBy))
	field("Created at", r.CreatedAt.Format(time.RFC3339))
	field("Updated at", r.UpdatedAt.Format(time.RFC3339))

	children := make([]string, 0, len(r.Children))
	for _, id := range r.Children {
		children = append(children, string(id))
	}

	field("Children", orDash(strings.Join(children, ", ")))

	for _, section := range []struct{ name, text string }{
		{"Goal", r.Goal},
		{"Constraints", r.Constraints},
		{"Decisions", r.Decisions},
		{"Summary", r.Summary},
		{"Body", r.Body},
	} {
		if section.text != "" {
			fmt.Fprintf(&b, "\n%s:\n%s\n", section.name, strings.TrimRight(section.text, "\n"))
		}
	}

	if _, err := io.WriteString(w, b.String()); err != nil {
		return fmt.Errorf("failed to write text: %w", err)
	}

	return nil
}

// orDash returns s, or "-" when s is empty.
func orDash(s string) string {
	if s == "" {
		return "-"
	}

	return s
}

// withService opens the core service for the configured queue, runs fn with it and closes it.
func withService(cmd *cobra.Command, sess *session, fn func(svc *core.Service) error) (err error) {
	svc, closeFn, err := openService(cmd.Context(), sess.cfg)
	if err != nil {
		return err
	}

	defer func() {
		if closeErr := closeFn(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("failed to close queue: %w", closeErr))
		}
	}()

	return fn(svc)
}

// newAddCmd returns the add command, which creates a task and prints its ID.
func newAddCmd(sess *session) *cobra.Command {
	var (
		parent   string
		in       core.NewTask
		priority int
	)

	cmd := &cobra.Command{
		Use:   "add TITLE",
		Short: "Add a task, optionally under a parent task",
		Args:  usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			in.Title = args[0]
			in.ParentID = core.ID(parent)

			in.Priority = nil
			if cmd.Flags().Changed("priority") {
				in.Priority = &priority
			}

			return withService(cmd, sess, func(svc *core.Service) error {
				task, err := svc.AddTask(cmd.Context(), &in)
				if err != nil {
					return fmt.Errorf("failed to add task: %w", err)
				}

				return printResult(cmd, &addResult{Task: task})
			})
		},
	}

	flags := cmd.Flags()
	flags.StringVar(&parent, "parent", "", "ID of the parent task")
	flags.StringVar(&in.Body, "body", "", "task description (Markdown)")
	flags.StringVar(&in.Goal, "goal", "", "goal passed down to subtasks as context")
	flags.StringVar(&in.Constraints, "constraints", "", "constraints passed down to subtasks as context")
	flags.StringVar(&in.Decisions, "decisions", "", "decisions passed down to subtasks as context")
	flags.IntVar(&priority, "priority", core.DefaultPriority, "priority, lower is more urgent (>= 0)")
	flags.StringArrayVar(&in.Labels, "label", nil, "label to attach; repeat for several")

	return cmd
}

// newShowCmd returns the show command, which prints a task and the IDs of its children.
func newShowCmd(sess *session) *cobra.Command {
	return &cobra.Command{
		Use:   "show ID",
		Short: "Show a task and its children",
		Args:  usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withService(cmd, sess, func(svc *core.Service) error {
				details, err := svc.ShowTask(cmd.Context(), core.ID(args[0]))
				if err != nil {
					return fmt.Errorf("failed to show task: %w", err)
				}

				return printResult(cmd, &showResult{TaskDetails: details})
			})
		},
	}
}
