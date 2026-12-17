package board

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestStorePersistAndReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board.jsonl")
	s, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	m1, err := s.Post("alice", "", "hello")
	if err != nil {
		t.Fatal(err)
	}
	if m1.ID != 1 || m1.Channel != "general" {
		t.Fatalf("first message = %+v", m1)
	}
	m2, err := s.Post("bob", "dev", "hi there")
	if err != nil {
		t.Fatal(err)
	}
	if m2.ID != 2 {
		t.Fatalf("second id = %d, want 2", m2.ID)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s2, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	info := s2.Info("test")
	if info.Count != 2 || info.LastID != 2 || info.Name != "test" {
		t.Fatalf("info after reload = %+v", info)
	}
	msgs := s2.List(0, "", 0)
	if len(msgs) != 2 || msgs[0].Text != "hello" || msgs[1].Text != "hi there" {
		t.Fatalf("messages after reload = %+v", msgs)
	}
	m3, err := s2.Post("carol", "", "third")
	if err != nil {
		t.Fatal(err)
	}
	if m3.ID != 3 {
		t.Fatalf("id after reload = %d, want 3", m3.ID)
	}
}

func TestStoreFilteringAndLimit(t *testing.T) {
	s, err := NewStore("")
	if err != nil {
		t.Fatal(err)
	}
	for i, tc := range []struct{ from, channel string }{
		{"a", ""}, {"b", "dev"}, {"c", ""}, {"d", "dev"}, {"e", ""},
	} {
		_ = i
		if _, err := s.Post(tc.from, tc.channel, "msg"); err != nil {
			t.Fatal(err)
		}
	}

	msgs := s.List(2, "", 0)
	if len(msgs) != 3 || msgs[0].ID != 3 || msgs[2].ID != 5 {
		t.Fatalf("since=2 = %+v", msgs)
	}
	dev := s.List(0, "dev", 0)
	if len(dev) != 2 || dev[0].ID != 2 || dev[1].ID != 4 {
		t.Fatalf("channel dev = %+v", dev)
	}
	devSince := s.List(2, "dev", 0)
	if len(devSince) != 1 || devSince[0].ID != 4 {
		t.Fatalf("channel dev since=2 = %+v", devSince)
	}
	newest := s.List(0, "", 2)
	if len(newest) != 2 || newest[0].ID != 4 || newest[1].ID != 5 {
		t.Fatalf("newest 2 = %+v", newest)
	}
}

func TestStoreValidation(t *testing.T) {
	s, _ := NewStore("")
	if _, err := s.Post("", "", "x"); err == nil {
		t.Error("empty from accepted")
	}
	if _, err := s.Post("a", "", ""); err == nil {
		t.Error("empty text accepted")
	}
	big := make([]byte, MaxTextBytes+1)
	for i := range big {
		big[i] = 'x'
	}
	if _, err := s.Post("a", "", string(big)); err != ErrTextTooLarge {
		t.Errorf("too large text error = %v, want ErrTextTooLarge", err)
	}
	if _, err := s.Post("a", "", string(big[:MaxTextBytes])); err != nil {
		t.Errorf("max size text rejected: %v", err)
	}
}

func TestStoreWaitTimesOutEmpty(t *testing.T) {
	s, _ := NewStore("")
	msgs := s.Wait(context.Background(), 0, "", 30*time.Millisecond)
	if msgs == nil || len(msgs) != 0 {
		t.Fatalf("wait = %#v, want non-nil empty", msgs)
	}
}
