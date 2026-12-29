package store

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/nilslee/homelab-deploy-demo-app/internal/db"
)

func TestNormalizeTitle(t *testing.T) {
	cases := []struct {
		in, want string
		err      bool
	}{
		{in: "  buy   milk \n", want: "buy milk"},
		{in: "ünïcødé ✓", want: "ünïcødé ✓"},
		{in: "   ", err: true},
		{in: "", err: true},
		{in: strings.Repeat("a", MaxTitleLength), want: strings.Repeat("a", MaxTitleLength)},
		{in: strings.Repeat("é", MaxTitleLength+1), err: true},
	}
	for _, c := range cases {
		got, err := NormalizeTitle(c.in)
		if c.err {
			if !errors.Is(err, ErrInvalidTitle) {
				t.Errorf("NormalizeTitle(%q) error = %v, want ErrInvalidTitle", c.in, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("NormalizeTitle(%q) = %q, %v, want %q", c.in, got, err, c.want)
		}
	}
}

// TestTasksIntegration runs only when TEST_DATABASE_URL points at a disposable database.
func TestTasksIntegration(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	pool, err := db.Connect(ctx, url, log)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := db.Migrate(ctx, pool, log); err != nil {
		t.Fatal(err)
	}
	s := NewTasks(pool)

	created, err := s.Create(ctx, "integration test task")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Delete(context.Background(), created.ID) })

	toggled, err := s.Toggle(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !toggled.Done || toggled.CompletedAt == nil {
		t.Errorf("after toggle: done=%v completed_at=%v", toggled.Done, toggled.CompletedAt)
	}

	reopened, err := s.SetDone(ctx, created.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.Done || reopened.CompletedAt != nil {
		t.Errorf("after reopen: done=%v completed_at=%v", reopened.Done, reopened.CompletedAt)
	}

	list, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, task := range list {
		found = found || task.ID == created.ID
	}
	if !found {
		t.Error("created task is not in List")
	}

	if err := s.Delete(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, created.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete: %v, want ErrNotFound", err)
	}
	if _, err := s.Toggle(ctx, created.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("toggle deleted: %v, want ErrNotFound", err)
	}
}
