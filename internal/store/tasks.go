// Package store holds the data access code for tasks.
package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MaxTitleLength is the longest title, in characters. The tasks table checks it too.
const MaxTitleLength = 200

var (
	// ErrNotFound means that no task has the given ID.
	ErrNotFound = errors.New("task not found")
	// ErrInvalidTitle means that a title is empty or too long.
	ErrInvalidTitle = fmt.Errorf("title must be 1 to %d characters", MaxTitleLength)
)

// Task is one item of the task list.
type Task struct {
	ID          int64      `json:"id"`
	Title       string     `json:"title"`
	Done        bool       `json:"done"`
	CreatedAt   time.Time  `json:"created_at"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
}

// NormalizeTitle trims a title and checks its length.
func NormalizeTitle(s string) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if n := utf8.RuneCountInString(s); n == 0 || n > MaxTitleLength {
		return "", ErrInvalidTitle
	}
	return s, nil
}

// Tasks reads and writes the tasks table.
type Tasks struct {
	pool *pgxpool.Pool
}

// NewTasks returns a Tasks store on pool.
func NewTasks(pool *pgxpool.Pool) *Tasks {
	return &Tasks{pool: pool}
}

const taskColumns = "id, title, done, created_at, completed_at"

// List returns the open tasks first, then the done tasks, newest first in each group.
func (s *Tasks) List(ctx context.Context) ([]Task, error) {
	rows, err := s.pool.Query(ctx,
		"SELECT "+taskColumns+" FROM tasks ORDER BY done, created_at DESC, id DESC LIMIT 500")
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	tasks, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Task])
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	return tasks, nil
}

// Create adds a task. The caller must pass a title from NormalizeTitle.
func (s *Tasks) Create(ctx context.Context, title string) (Task, error) {
	return s.one(ctx, "create task",
		"INSERT INTO tasks (title) VALUES ($1) RETURNING "+taskColumns, title)
}

// SetDone marks a task as done or open.
func (s *Tasks) SetDone(ctx context.Context, id int64, done bool) (Task, error) {
	return s.one(ctx, "update task", `
		UPDATE tasks
		   SET done = $2,
		       completed_at = CASE WHEN $2 THEN coalesce(completed_at, now()) END
		 WHERE id = $1
		RETURNING `+taskColumns, id, done)
}

// Toggle flips the done flag of a task.
func (s *Tasks) Toggle(ctx context.Context, id int64) (Task, error) {
	return s.one(ctx, "toggle task", `
		UPDATE tasks
		   SET done = NOT done,
		       completed_at = CASE WHEN NOT done THEN now() END
		 WHERE id = $1
		RETURNING `+taskColumns, id)
}

// Delete removes a task.
func (s *Tasks) Delete(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, "DELETE FROM tasks WHERE id = $1", id)
	if err != nil {
		return fmt.Errorf("delete task: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Tasks) one(ctx context.Context, op, sql string, args ...any) (Task, error) {
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return Task{}, fmt.Errorf("%s: %w", op, err)
	}
	t, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Task])
	if errors.Is(err, pgx.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, fmt.Errorf("%s: %w", op, err)
	}
	return t, nil
}
