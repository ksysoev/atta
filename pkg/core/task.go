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
// The IDs in Blocks are trimmed with empty and duplicate IDs dropped, and the task is recorded
// as blocking each of them; an ErrNotFound error is returned, and nothing is created, if one of
// them does not exist. in is not modified.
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
	t.Blocks = normaliseIDs(t.Blocks)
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

// AddDependency records that blocker must be done before blocked is ready. Both IDs are trimmed
// and must not be empty. It returns an ErrInvalid error for an empty ID, an ErrNotFound error
// if either task does not exist, and an ErrConflict error if the dependency would create a cycle
// (see NewDependencyCycleError), including a task blocking itself or one of its descendants.
// Adding an existing dependency again is not an error. It returns the dependency with the
// trimmed IDs.
func (s *Service) AddDependency(ctx context.Context, blocker, blocked ID) (Dependency, error) {
	blocker = ID(strings.TrimSpace(string(blocker)))
	if blocker == "" {
		return Dependency{}, NewValidationError("blocker", "must not be empty")
	}

	blocked = ID(strings.TrimSpace(string(blocked)))
	if blocked == "" {
		return Dependency{}, NewValidationError("blocked", "must not be empty")
	}

	if err := s.tasks.AddDependency(ctx, blocker, blocked); err != nil {
		return Dependency{}, fmt.Errorf("failed to add dependency: %w", err)
	}

	return Dependency{Blocker: blocker, Blocked: blocked}, nil
}

// ReadyTasks returns the tasks that can be claimed now: open tasks whose blockers and children
// are all done, matching f (the label is trimmed). They are ordered by priority, most urgent
// first, then oldest first.
func (s *Service) ReadyTasks(ctx context.Context, f ReadyFilter) ([]Task, error) {
	f.Label = strings.TrimSpace(f.Label)

	tasks, err := s.tasks.ReadyTasks(ctx, f)
	if err != nil {
		return nil, fmt.Errorf("failed to list ready tasks: %w", err)
	}

	if tasks == nil {
		tasks = []Task{}
	}

	return tasks, nil
}

// Tree returns the task hierarchy with display statuses: an open task with a blocker that is not
// done is shown as StatusBlocked. root is trimmed; when empty, Tree returns every root task with
// its descendants; otherwise it returns the one subtree under root, or an ErrNotFound error if
// root does not exist. Tasks are in creation order. The result is never nil.
//
// Tasks and dependencies are read separately, so the tree is not a snapshot: a change made
// between the reads may be partly shown, and dependencies on tasks missing from the task read
// are ignored.
func (s *Service) Tree(ctx context.Context, root ID) ([]TreeNode, error) {
	root = ID(strings.TrimSpace(string(root)))
	if root != "" {
		if _, err := s.tasks.GetTask(ctx, root); err != nil {
			return nil, fmt.Errorf("failed to get task: %w", err)
		}
	}

	tasks, err := s.tasks.ListTasks(ctx, Filter{})
	if err != nil {
		return nil, fmt.Errorf("failed to list tasks: %w", err)
	}

	deps, err := s.tasks.ListDependencies(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list dependencies: %w", err)
	}

	status := make(map[ID]Status, len(tasks))
	children := make(map[ID][]*Task, len(tasks))

	for i := range tasks {
		status[tasks[i].ID] = tasks[i].Status
		children[tasks[i].ParentID] = append(children[tasks[i].ParentID], &tasks[i])
	}

	blockedBy := make(map[ID][]ID, len(deps))

	for _, dep := range deps {
		blockerStatus, ok := status[dep.Blocker]
		if !ok {
			continue // created after ListTasks; see the doc comment
		}

		if _, ok := status[dep.Blocked]; !ok {
			continue
		}

		if blockerStatus != StatusDone {
			blockedBy[dep.Blocked] = append(blockedBy[dep.Blocked], dep.Blocker)
		}
	}

	b := treeBuilder{children: children, blockedBy: blockedBy}

	if root == "" {
		return b.nodes(""), nil
	}

	for i := range tasks {
		if tasks[i].ID == root {
			return []TreeNode{b.node(&tasks[i])}, nil
		}
	}

	// The task was deleted between GetTask and ListTasks; tasks are never deleted today.
	return nil, NewTaskNotFoundError(root)
}

// treeBuilder turns tasks indexed by parent into TreeNodes.
type treeBuilder struct {
	children  map[ID][]*Task
	blockedBy map[ID][]ID
}

// nodes returns the nodes of the direct children of parent ("" for root tasks); never nil.
func (b *treeBuilder) nodes(parent ID) []TreeNode {
	nodes := make([]TreeNode, 0, len(b.children[parent]))
	for _, task := range b.children[parent] {
		nodes = append(nodes, b.node(task))
	}

	return nodes
}

// node returns the node of task with its descendants.
func (b *treeBuilder) node(task *Task) TreeNode {
	blockedBy := append([]ID{}, b.blockedBy[task.ID]...)

	status := task.Status
	if status == StatusOpen && len(blockedBy) > 0 {
		status = StatusBlocked
	}

	return TreeNode{
		ID:        task.ID,
		Title:     task.Title,
		Status:    status,
		Priority:  task.Priority,
		Labels:    append([]string{}, task.Labels...),
		BlockedBy: blockedBy,
		Children:  b.nodes(task.ID),
	}
}

// normaliseIDs trims ids and drops empty and duplicate ones, keeping the first occurrence.
// It returns nil when no ID is left.
func normaliseIDs(ids []ID) []ID {
	seen := make(map[ID]struct{}, len(ids))

	var out []ID

	for _, id := range ids {
		id = ID(strings.TrimSpace(string(id)))
		if id == "" {
			continue
		}

		if _, ok := seen[id]; ok {
			continue
		}

		seen[id] = struct{}{}
		out = append(out, id)
	}

	return out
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
