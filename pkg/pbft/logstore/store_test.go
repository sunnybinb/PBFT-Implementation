package logstore

import (
	"testing"

	"github.com/ben/pbft/pkg/pbft/types"
)

func mkEnv(t types.MessageType, replicaID uint64, view uint64, seq uint64, digest string) types.Envelope {
	payload := []byte("payload")
	if t == types.MessageTypePrepare || t == types.MessageTypeCommit {
		payload = nil
	}
	return types.Envelope{
		Type:      t,
		View:      view,
		Seq:       seq,
		Digest:    []byte(digest),
		ReplicaID: replicaID,
		Timestamp: 1700000000,
		Payload:   payload,
	}
}

func mustNewStore(t *testing.T) *LogStore {
	t.Helper()
	s, err := New(1)
	if err != nil {
		t.Fatalf("new store failed: %v", err)
	}
	return s
}

func TestNewRejectsInvalidF(t *testing.T) {
	if _, err := New(0); err == nil {
		t.Fatalf("expected error for invalid f")
	}
}

func TestPreparedRequiresPrePrepareAndTwoFPrepares(t *testing.T) {
	s := mustNewStore(t)
	prePrepare := mkEnv(types.MessageTypePrePrepare, 0, 1, 10, "d1")
	key := KeyFromEnvelope(prePrepare)

	if s.Prepared(key) {
		t.Fatalf("prepared should be false before any message")
	}

	if _, added, err := s.Add(prePrepare); err != nil || !added {
		t.Fatalf("add pre-prepare failed: added=%v err=%v", added, err)
	}
	if s.Prepared(key) {
		t.Fatalf("prepared should require 2f prepares")
	}

	if _, added, err := s.Add(mkEnv(types.MessageTypePrepare, 1, 1, 10, "d1")); err != nil || !added {
		t.Fatalf("add prepare #1 failed: added=%v err=%v", added, err)
	}
	if s.Prepared(key) {
		t.Fatalf("prepared should still be false with one prepare")
	}

	if _, added, err := s.Add(mkEnv(types.MessageTypePrepare, 2, 1, 10, "d1")); err != nil || !added {
		t.Fatalf("add prepare #2 failed: added=%v err=%v", added, err)
	}
	if !s.Prepared(key) {
		t.Fatalf("prepared should be true after 2f prepares")
	}
}

func TestDuplicateReplicaMessagesAreIgnored(t *testing.T) {
	s := mustNewStore(t)
	_, _, _ = s.Add(mkEnv(types.MessageTypePrePrepare, 0, 1, 10, "d1"))
	key := EntryKey{View: 1, Seq: 10, Digest: "d1"}

	if _, added, err := s.Add(mkEnv(types.MessageTypePrepare, 1, 1, 10, "d1")); err != nil || !added {
		t.Fatalf("first prepare add failed: %v", err)
	}
	if _, added, err := s.Add(mkEnv(types.MessageTypePrepare, 1, 1, 10, "d1")); err != nil || added {
		t.Fatalf("duplicate prepare should be ignored: added=%v err=%v", added, err)
	}

	hasPP, prepares, commits := s.Stats(key)
	if !hasPP || prepares != 1 || commits != 0 {
		t.Fatalf("unexpected stats: hasPP=%v prepares=%d commits=%d", hasPP, prepares, commits)
	}
}

func TestCommittedLocalRequiresPreparedAndTwoFPlusOneCommits(t *testing.T) {
	s := mustNewStore(t)
	pp := mkEnv(types.MessageTypePrePrepare, 0, 2, 8, "d2")
	key := KeyFromEnvelope(pp)
	_, _, _ = s.Add(pp)
	_, _, _ = s.Add(mkEnv(types.MessageTypePrepare, 1, 2, 8, "d2"))
	_, _, _ = s.Add(mkEnv(types.MessageTypePrepare, 2, 2, 8, "d2"))

	if s.CommittedLocal(key) {
		t.Fatalf("committed_local should need 2f+1 commits")
	}

	_, _, _ = s.Add(mkEnv(types.MessageTypeCommit, 0, 2, 8, "d2"))
	_, _, _ = s.Add(mkEnv(types.MessageTypeCommit, 1, 2, 8, "d2"))
	if s.CommittedLocal(key) {
		t.Fatalf("committed_local should still be false with 2 commits")
	}

	_, _, _ = s.Add(mkEnv(types.MessageTypeCommit, 2, 2, 8, "d2"))
	if !s.CommittedLocal(key) {
		t.Fatalf("committed_local should be true with prepared + 3 commits")
	}
	if !s.Committed(key) {
		t.Fatalf("phase-B committed should alias committed_local")
	}
}

func TestCommittedLocalFalseWithoutPrePrepare(t *testing.T) {
	s := mustNewStore(t)
	key := EntryKey{View: 3, Seq: 9, Digest: "d3"}

	_, _, _ = s.Add(mkEnv(types.MessageTypePrepare, 1, 3, 9, "d3"))
	_, _, _ = s.Add(mkEnv(types.MessageTypePrepare, 2, 3, 9, "d3"))
	_, _, _ = s.Add(mkEnv(types.MessageTypeCommit, 0, 3, 9, "d3"))
	_, _, _ = s.Add(mkEnv(types.MessageTypeCommit, 1, 3, 9, "d3"))
	_, _, _ = s.Add(mkEnv(types.MessageTypeCommit, 2, 3, 9, "d3"))

	if s.Prepared(key) {
		t.Fatalf("prepared must be false without pre-prepare")
	}
	if s.CommittedLocal(key) {
		t.Fatalf("committed_local must be false without pre-prepare")
	}
}

func TestHasDigestConflict(t *testing.T) {
	s := mustNewStore(t)
	_, _, _ = s.Add(mkEnv(types.MessageTypePrePrepare, 0, 1, 11, "digest-a"))

	if s.HasDigestConflict(1, 11, []byte("digest-a")) {
		t.Fatalf("same digest should not conflict")
	}
	if !s.HasDigestConflict(1, 11, []byte("digest-b")) {
		t.Fatalf("different digest on same view/seq should conflict")
	}
}

func TestAddRejectsUnsupportedType(t *testing.T) {
	s := mustNewStore(t)
	_, _, err := s.Add(types.Envelope{
		Type:      types.MessageTypeRequest,
		Timestamp: 1,
		Payload:   []byte("request"),
	})
	if err == nil {
		t.Fatalf("expected unsupported message type error")
	}
}
