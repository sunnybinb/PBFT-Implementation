package core

import (
	"errors"
	"fmt"
	"time"

	"github.com/ben/pbft/pkg/pbft/crypto"
	"github.com/ben/pbft/pkg/pbft/logstore"
	"github.com/ben/pbft/pkg/pbft/types"
)

// Config controls core state machine behavior.
type Config struct {
	ReplicaID   uint64
	PrimaryID   uint64
	F           int
	InitialView uint64
	Clock       func() int64
}

// Core implements PBFT phase-C state transitions.
type Core struct {
	replicaID uint64
	primaryID uint64
	view      uint64
	nextSeq   uint64
	now       func() int64

	store *logstore.LogStore

	commitBroadcasted map[logstore.EntryKey]bool
	executed          map[logstore.EntryKey]bool
}

// New creates a PBFT core with a bound logstore.
func New(cfg Config) (*Core, error) {
	if cfg.F < 1 {
		return nil, errors.New("f must be >= 1")
	}
	store, err := logstore.New(cfg.F)
	if err != nil {
		return nil, err
	}
	now := cfg.Clock
	if now == nil {
		now = func() int64 { return time.Now().UnixMilli() }
	}
	return &Core{
		replicaID:         cfg.ReplicaID,
		primaryID:         cfg.PrimaryID,
		view:              cfg.InitialView,
		nextSeq:           1,
		now:               now,
		store:             store,
		commitBroadcasted: make(map[logstore.EntryKey]bool),
		executed:          make(map[logstore.EntryKey]bool),
	}, nil
}

// View returns current view number.
func (c *Core) View() uint64 {
	return c.view
}

// HandleClientRequest creates pre-prepare on the primary node.
func (c *Core) HandleClientRequest(operation []byte) (types.Envelope, error) {
	if c.replicaID != c.primaryID {
		return types.Envelope{}, errors.New("only primary can handle client request")
	}
	if len(operation) == 0 {
		return types.Envelope{}, errors.New("operation is required")
	}

	req := types.Request{
		ClientID:  "client-local",
		RequestID: fmt.Sprintf("req-%d", c.now()),
		Operation: append([]byte(nil), operation...),
		Timestamp: c.now(),
	}
	if err := req.ValidateBasic(); err != nil {
		return types.Envelope{}, err
	}

	prePrepare := types.PrePrepare{Request: req}
	payload, err := types.MarshalMessage(prePrepare)
	if err != nil {
		return types.Envelope{}, err
	}
	digest := crypto.Hash(payload)

	env := types.Envelope{
		Type:      types.MessageTypePrePrepare,
		View:      c.view,
		Seq:       c.nextSeq,
		Digest:    digest[:],
		ReplicaID: c.replicaID,
		Timestamp: c.now(),
		Payload:   payload,
	}
	if _, _, err := c.store.Add(env); err != nil {
		return types.Envelope{}, err
	}
	c.nextSeq++

	return env, nil
}

// HandleConsensusMessage dispatches consensus envelopes.
// It may return an outbound commit message and commit status for the same key.
func (c *Core) HandleConsensusMessage(env types.Envelope) (outbound *types.Envelope, committed bool, key logstore.EntryKey, err error) {
	switch env.Type {
	case types.MessageTypePrePrepare:
		outbound, key, err = c.OnPrePrepare(env)
		return outbound, false, key, err
	case types.MessageTypePrepare:
		outbound, key, err = c.OnPrepare(env)
		return outbound, false, key, err
	case types.MessageTypeCommit:
		committed, key, err = c.OnCommit(env)
		return nil, committed, key, err
	default:
		return nil, false, logstore.EntryKey{}, fmt.Errorf("unsupported consensus type: %d", env.Type)
	}
}

// OnPrePrepare handles primary proposal and emits local prepare.
func (c *Core) OnPrePrepare(env types.Envelope) (*types.Envelope, logstore.EntryKey, error) {
	if env.Type != types.MessageTypePrePrepare {
		return nil, logstore.EntryKey{}, errors.New("message type must be pre-prepare")
	}
	if env.ReplicaID != c.primaryID {
		return nil, logstore.EntryKey{}, errors.New("pre-prepare must come from primary")
	}
	if env.View != c.view {
		return nil, logstore.EntryKey{}, errors.New("view mismatch")
	}
	if c.store.HasDigestConflict(env.View, env.Seq, env.Digest) {
		return nil, logstore.EntryKey{}, errors.New("digest conflict for same view/seq")
	}
	key, _, err := c.store.Add(env)
	if err != nil {
		return nil, logstore.EntryKey{}, err
	}

	prepare := types.Envelope{
		Type:      types.MessageTypePrepare,
		View:      env.View,
		Seq:       env.Seq,
		Digest:    append([]byte(nil), env.Digest...),
		ReplicaID: c.replicaID,
		Timestamp: c.now(),
	}
	if _, _, err := c.store.Add(prepare); err != nil {
		return nil, key, err
	}
	return &prepare, key, nil
}

// OnPrepare records prepare votes and may emit one local commit.
func (c *Core) OnPrepare(env types.Envelope) (*types.Envelope, logstore.EntryKey, error) {
	if env.Type != types.MessageTypePrepare {
		return nil, logstore.EntryKey{}, errors.New("message type must be prepare")
	}
	if env.View != c.view {
		return nil, logstore.EntryKey{}, errors.New("view mismatch")
	}
	key, _, err := c.store.Add(env)
	if err != nil {
		return nil, logstore.EntryKey{}, err
	}

	if !c.store.Prepared(key) {
		return nil, key, nil
	}
	if c.commitBroadcasted[key] {
		return nil, key, nil
	}

	commit := types.Envelope{
		Type:      types.MessageTypeCommit,
		View:      env.View,
		Seq:       env.Seq,
		Digest:    append([]byte(nil), env.Digest...),
		ReplicaID: c.replicaID,
		Timestamp: c.now(),
	}
	if _, _, err := c.store.Add(commit); err != nil {
		return nil, key, err
	}
	c.commitBroadcasted[key] = true
	return &commit, key, nil
}

// OnCommit records commit votes and returns true once local commit finalizes.
func (c *Core) OnCommit(env types.Envelope) (bool, logstore.EntryKey, error) {
	if env.Type != types.MessageTypeCommit {
		return false, logstore.EntryKey{}, errors.New("message type must be commit")
	}
	if env.View != c.view {
		return false, logstore.EntryKey{}, errors.New("view mismatch")
	}
	key, _, err := c.store.Add(env)
	if err != nil {
		return false, logstore.EntryKey{}, err
	}
	if c.executed[key] {
		return true, key, nil
	}
	if !c.store.CommittedLocal(key) {
		return false, key, nil
	}
	c.executed[key] = true
	return true, key, nil
}

// IsCommitted reports whether a key has reached local commit execution.
func (c *Core) IsCommitted(key logstore.EntryKey) bool {
	return c.executed[key]
}
