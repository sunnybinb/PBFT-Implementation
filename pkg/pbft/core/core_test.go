package core

import (
	"bytes"
	"testing"

	"github.com/ben/pbft/pkg/pbft/crypto"
	"github.com/ben/pbft/pkg/pbft/logstore"
	"github.com/ben/pbft/pkg/pbft/types"
)

func testClock() func() int64 {
	ts := int64(1700000000)
	return func() int64 {
		ts++
		return ts
	}
}

func newCoreForTest(t *testing.T, replicaID, primaryID uint64) *Core {
	t.Helper()
	c, err := New(Config{ReplicaID: replicaID, PrimaryID: primaryID, F: 1, InitialView: 0, Clock: testClock()})
	if err != nil {
		t.Fatalf("new core failed: %v", err)
	}
	return c
}

func mustMarshalPrePrepare(t *testing.T, req types.Request) []byte {
	t.Helper()
	b, err := types.MarshalMessage(types.PrePrepare{Request: req})
	if err != nil {
		t.Fatalf("marshal pre-prepare payload failed: %v", err)
	}
	return b
}

func TestHandleClientRequestPrimaryCreatesPrePrepare(t *testing.T) {
	c := newCoreForTest(t, 0, 0)
	env, err := c.HandleClientRequest([]byte("set:x=1"))
	if err != nil {
		t.Fatalf("handle client request failed: %v", err)
	}
	if env.Type != types.MessageTypePrePrepare || env.Seq != 1 || env.View != 0 {
		t.Fatalf("unexpected pre-prepare envelope: %+v", env)
	}
	if len(env.Digest) == 0 || len(env.Payload) == 0 {
		t.Fatalf("digest and payload must be non-empty")
	}
}

func TestHandleClientRequestNonPrimaryRejected(t *testing.T) {
	c := newCoreForTest(t, 1, 0)
	if _, err := c.HandleClientRequest([]byte("op")); err == nil {
		t.Fatalf("non-primary should reject client request")
	}
}

func TestOnPrePrepareEmitsLocalPrepare(t *testing.T) {
	c := newCoreForTest(t, 1, 0)
	req := types.Request{ClientID: "c1", RequestID: "r1", Operation: []byte("op"), Timestamp: 1700000010}
	payload := mustMarshalPrePrepare(t, req)
	d := crypto.Hash(payload)
	pp := types.Envelope{Type: types.MessageTypePrePrepare, View: 0, Seq: 7, Digest: d[:], ReplicaID: 0, Timestamp: 1700000011, Payload: payload}

	prepare, key, err := c.OnPrePrepare(pp)
	if err != nil {
		t.Fatalf("on pre-prepare failed: %v", err)
	}
	if prepare == nil || prepare.Type != types.MessageTypePrepare {
		t.Fatalf("expected local prepare broadcast")
	}
	if key.Seq != 7 || key.View != 0 {
		t.Fatalf("unexpected key: %+v", key)
	}
}

func TestOnPrePrepareRejectsNonPrimary(t *testing.T) {
	c := newCoreForTest(t, 1, 0)
	pp := types.Envelope{Type: types.MessageTypePrePrepare, View: 0, Seq: 1, Digest: []byte("d"), ReplicaID: 2, Timestamp: 1, Payload: []byte("p")}
	if _, _, err := c.OnPrePrepare(pp); err == nil {
		t.Fatalf("non-primary pre-prepare must be rejected")
	}
}

func TestOnPrepareEmitsCommitOnceWhenPrepared(t *testing.T) {
	c := newCoreForTest(t, 1, 0)
	req := types.Request{ClientID: "c1", RequestID: "r1", Operation: []byte("op"), Timestamp: 1700000020}
	payload := mustMarshalPrePrepare(t, req)
	d := crypto.Hash(payload)
	pp := types.Envelope{Type: types.MessageTypePrePrepare, View: 0, Seq: 8, Digest: d[:], ReplicaID: 0, Timestamp: 1700000021, Payload: payload}
	if _, _, err := c.OnPrePrepare(pp); err != nil {
		t.Fatalf("on pre-prepare failed: %v", err)
	}

	remotePrepare := types.Envelope{Type: types.MessageTypePrepare, View: 0, Seq: 8, Digest: d[:], ReplicaID: 2, Timestamp: 1700000022}
	commit, key, err := c.OnPrepare(remotePrepare)
	if err != nil {
		t.Fatalf("on prepare failed: %v", err)
	}
	if commit == nil || commit.Type != types.MessageTypeCommit {
		t.Fatalf("expected commit after prepared")
	}

	dupCommit, _, err := c.OnPrepare(remotePrepare)
	if err != nil {
		t.Fatalf("on duplicate prepare failed: %v", err)
	}
	if dupCommit != nil {
		t.Fatalf("commit should not be emitted twice for same key")
	}
	if key != logstore.KeyFromEnvelope(*commit) {
		t.Fatalf("key mismatch")
	}
}

func TestOnCommitFinalizesAfterQuorum(t *testing.T) {
	c := newCoreForTest(t, 1, 0)
	req := types.Request{ClientID: "c1", RequestID: "r1", Operation: []byte("op"), Timestamp: 1700000030}
	payload := mustMarshalPrePrepare(t, req)
	d := crypto.Hash(payload)
	pp := types.Envelope{Type: types.MessageTypePrePrepare, View: 0, Seq: 9, Digest: d[:], ReplicaID: 0, Timestamp: 1700000031, Payload: payload}
	if _, _, err := c.OnPrePrepare(pp); err != nil {
		t.Fatalf("on pre-prepare failed: %v", err)
	}
	if _, _, err := c.OnPrepare(types.Envelope{Type: types.MessageTypePrepare, View: 0, Seq: 9, Digest: d[:], ReplicaID: 2, Timestamp: 1700000032}); err != nil {
		t.Fatalf("on prepare failed: %v", err)
	}

	ok, key, err := c.OnCommit(types.Envelope{Type: types.MessageTypeCommit, View: 0, Seq: 9, Digest: d[:], ReplicaID: 0, Timestamp: 1700000033})
	if err != nil {
		t.Fatalf("on commit #1 failed: %v", err)
	}
	if ok {
		t.Fatalf("should not commit before quorum")
	}

	ok, _, err = c.OnCommit(types.Envelope{Type: types.MessageTypeCommit, View: 0, Seq: 9, Digest: d[:], ReplicaID: 2, Timestamp: 1700000034})
	if err != nil {
		t.Fatalf("on commit #2 failed: %v", err)
	}
	if !ok {
		t.Fatalf("should commit at quorum")
	}
	if !c.IsCommitted(key) {
		t.Fatalf("key should be marked committed")
	}
}

func TestHandleConsensusMessageDispatch(t *testing.T) {
	c := newCoreForTest(t, 1, 0)
	req := types.Request{ClientID: "c1", RequestID: "r1", Operation: []byte("op"), Timestamp: 1700000040}
	payload := mustMarshalPrePrepare(t, req)
	d := crypto.Hash(payload)

	prepareOut, committed, key, err := c.HandleConsensusMessage(types.Envelope{Type: types.MessageTypePrePrepare, View: 0, Seq: 5, Digest: d[:], ReplicaID: 0, Timestamp: 1700000041, Payload: payload})
	if err != nil {
		t.Fatalf("dispatch pre-prepare failed: %v", err)
	}
	if committed {
		t.Fatalf("pre-prepare should not directly commit")
	}
	if prepareOut == nil || prepareOut.Type != types.MessageTypePrepare {
		t.Fatalf("pre-prepare should emit prepare")
	}

	commitOut, committed, _, err := c.HandleConsensusMessage(types.Envelope{Type: types.MessageTypePrepare, View: 0, Seq: 5, Digest: d[:], ReplicaID: 2, Timestamp: 1700000042})
	if err != nil {
		t.Fatalf("dispatch prepare failed: %v", err)
	}
	if committed {
		t.Fatalf("prepare should not commit directly")
	}
	if commitOut == nil || commitOut.Type != types.MessageTypeCommit {
		t.Fatalf("prepare should emit commit when prepared")
	}

	_, committed, gotKey, err := c.HandleConsensusMessage(types.Envelope{Type: types.MessageTypeCommit, View: 0, Seq: 5, Digest: d[:], ReplicaID: 0, Timestamp: 1700000043})
	if err != nil {
		t.Fatalf("dispatch commit #1 failed: %v", err)
	}
	if committed {
		t.Fatalf("should not commit before 2f+1 commits")
	}

	_, committed, gotKey, err = c.HandleConsensusMessage(types.Envelope{Type: types.MessageTypeCommit, View: 0, Seq: 5, Digest: d[:], ReplicaID: 2, Timestamp: 1700000044})
	if err != nil {
		t.Fatalf("dispatch commit #2 failed: %v", err)
	}
	if !committed {
		t.Fatalf("commit should finalize after quorum with local commit in store")
	}
	if gotKey != key {
		t.Fatalf("key mismatch")
	}
}

func TestRejectDigestConflictOnPrePrepare(t *testing.T) {
	c := newCoreForTest(t, 1, 0)
	p1 := []byte("payload-1")
	d1 := crypto.Hash(p1)
	if _, _, err := c.OnPrePrepare(types.Envelope{Type: types.MessageTypePrePrepare, View: 0, Seq: 1, Digest: d1[:], ReplicaID: 0, Timestamp: 10, Payload: p1}); err != nil {
		t.Fatalf("first pre-prepare failed: %v", err)
	}

	p2 := []byte("payload-2")
	d2 := crypto.Hash(p2)
	if bytes.Equal(d1[:], d2[:]) {
		t.Fatalf("test setup requires different digests")
	}
	if _, _, err := c.OnPrePrepare(types.Envelope{Type: types.MessageTypePrePrepare, View: 0, Seq: 1, Digest: d2[:], ReplicaID: 0, Timestamp: 11, Payload: p2}); err == nil {
		t.Fatalf("expected digest conflict rejection")
	}
}
