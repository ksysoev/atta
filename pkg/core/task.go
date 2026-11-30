package core

import (
	"context"
	"fmt"
	"strings"
)

// AddTask validates and normalises t, then creates it as an open task created by the agent
// identity in ctx. The title is trimmed and must not be empty, a nil priority becomes
// DefaultPriority and the priority must not be negative, and labels are trimmed with empty and duplicate labels dropped. It returns an
// ErrInvalid error for invalid input and an ErrNotFound error if the parent does not exist.
// in is not modified.
func (s *Service) AddTask(ctx context.Context, in *NewTask) (Task, error) {
	t := *in

	t.Title = strings.TrimSpace(t.Title)
	if t.Title == "" {
		return Task{}, NewValidationError("title", "must not be empty")
	}

	priority := t.PriorityOrDefault()
	if priority < 0 {
		return Task{}, NewValidationError("priority", fmt.Sprintf("must not be negative, got %d", priority))
	}

	t.Priority = &priority

	t.Labels = normaliseLabels(t.Labels)
	t.Actor = AgentID(ctx)

	if t.ParentID != "" {
		if _, err := s.tasks.GetTask(ctx, t.ParentID); err != nil {
			return Task{}, fmt.Errorf("failed to get parent task: %w", err)
		}
	}

	task, err := s.tasks.CreateTask(ctx, &t)
	if err != nil {
		return Task{}, fmt.Errorf("failed to create task: %w", err)
	}

	return task, nil
}

// ShowTask returns the task with the given ID and the IDs of its direct children.
// It returns an ErrNotFound error if the task does not exist.
func (s *Service) ShowTask(ctx context.Context, id ID) (TaskDetails, error) {
	task, err := s.tasks.GetTask(ctx, id)
	if err != nil {
		return TaskDetails{}, fmt.Errorf("failed to get task: %w", err)
	}

	children, err := s.tasks.Children(ctx, id)
	if err != nil {
		return TaskDetails{}, fmt.Errorf("failed to get children of task %s: %w", id, err)
	}

	ids := make([]ID, 0, len(children))
	for i := range children {
		ids = append(ids, children[i].ID)
	}

	return TaskDetails{Task: task, Children: ids}, nil
}

// normaliseLabels trims labels and drops empty and duplicate ones, keeping the first occurrence.
// It never returns nil.
func normaliseLabels(labels []string) []string {
	seen := make(map[string]struct{}, len(labels))
	out := make([]string, 0, len(labels))

	for _, label := range labels {
		label = strings.TrimSpace(label)
		if label == "" {
			continue
		}

		if _, ok := seen[label]; ok {
			continue
		}

		seen[label] = struct{}{}
		out = append(out, label)
	}

	return out
}
