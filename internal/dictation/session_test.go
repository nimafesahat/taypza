package dictation

import "testing"

func TestPreviewAndCommitAreAppendOnly(t *testing.T) {
	s := New()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	if err := s.Preview("hello wor"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Commit(1, "Hello world."); err != nil {
		t.Fatal(err)
	}
	if err := s.Preview("next sentence"); err != nil {
		t.Fatal(err)
	}
	got := s.Snapshot()
	if got.Committed != "Hello world." || got.Preview != "next sentence" {
		t.Fatalf("unexpected snapshot: %+v", got)
	}
}
func TestDuplicateCommitIgnoredAndLifecycle(t *testing.T) {
	s := New()
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Commit(7, "one"); err != nil {
		t.Fatal(err)
	}
	inserted, err := s.Commit(7, "one")
	if err != nil || inserted {
		t.Fatalf("duplicate commit: %v %v", inserted, err)
	}
	out, err := s.Stop()
	if err != nil {
		t.Fatal(err)
	}
	if out.Committed != "one" || out.State != Idle {
		t.Fatalf("unexpected stop: %+v", out)
	}
	if _, err := s.Stop(); err != ErrNotRecording {
		t.Fatalf("got %v", err)
	}
}
func TestStartWhileRecording(t *testing.T) {
	s := New()
	_ = s.Start()
	if err := s.Start(); err != ErrAlreadyRecording {
		t.Fatalf("got %v", err)
	}
}
