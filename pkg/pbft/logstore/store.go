package logstore

import (
	"bytes"
	"errors"
	"fmt"
	"sync"

	"github.com/ben/pbft/pkg/pbft/types"
)

// EntryKey uniquely identifies a consensus instance.
type EntryKey struct {
	View   uint64
	Seq    uint64
	Digest string
}

// LogStore collects PBFT messages and evaluates certificates.
type LogStore struct {
	mu sync.RWMutex

	f int

	entries map[EntryKey]*entry
}

type entry struct {
	prePrepare *types.Envelope
	prepares   map[uint64]types.Envelope
	commits    map[uint64]types.Envelope
}

// New creates a log store for a PBFT deployment tolerating f Byzantine replicas.
func New(f int) (*LogStore, error) {
	if f < 1 {
		return nil, errors.New("f must be >= 1")
	}
	return &LogStore{
		f:       f,
		entries: make(map[EntryKey]*entry),
	}, nil
}

// N returns the expected cluster size (3f + 1).
func (s *LogStore) N() int {
	return 3*s.f + 1
}

// PrepareQuorum returns the number of prepare messages needed for prepared().
func (s *LogStore) PrepareQuorum() int {
	return 2 * s.f
}

// CommitQuorum returns the number of commit messages needed for committed_local().
func (s *LogStore) CommitQuorum() int {
	return 2*s.f + 1
}

// Add inserts a consensus message into log store.
// It accepts only PrePrepare/Prepare/Commit messages.
func (s *LogStore) Add(env types.Envelope) (EntryKey, bool, error) {
	if err := env.ValidateBasic(); err != nil {
		return EntryKey{}, false, err
	}
	if env.Type != types.MessageTypePrePrepare && env.Type != types.MessageTypePrepare && env.Type != types.MessageTypeCommit {
		return EntryKey{}, false, fmt.Errorf("unsupported message type: %d", env.Type)
	}

	key := KeyFromEnvelope(env)

	s.mu.Lock()
	defer s.mu.Unlock()

	e := s.entries[key]
	if e == nil {
		e = &entry{
			prepares: make(map[uint64]types.Envelope),
			commits:  make(map[uint64]types.Envelope),
		}
		s.entries[key] = e
	}

	switch env.Type {
	case types.MessageTypePrePrepare:
		if e.prePrepare != nil {
			return key, false, nil
		}
		copyEnv := env
		e.prePrepare = &copyEnv
		return key, true, nil
	case types.MessageTypePrepare:
		if _, exists := e.prepares[env.ReplicaID]; exists {
			return key, false, nil
		}
		e.prepares[env.ReplicaID] = env
		return key, true, nil
	case types.MessageTypeCommit:
		if _, exists := e.commits[env.ReplicaID]; exists {
			return key, false, nil
		}
		e.commits[env.ReplicaID] = env
		return key, true, nil
	default:
		return key, false, fmt.Errorf("unsupported message type: %d", env.Type)
	}
}

// KeyFromEnvelope builds an EntryKey from consensus metadata.
func KeyFromEnvelope(env types.Envelope) EntryKey {
	return EntryKey{View: env.View, Seq: env.Seq, Digest: string(env.Digest)}
}

// Prepared returns true when there is one matching pre-prepare and 2f prepares.
func (s *LogStore) Prepared(key EntryKey) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	e := s.entries[key]
	if e == nil || e.prePrepare == nil {
		return false
	}
	return len(e.prepares) >= s.PrepareQuorum()
}

// CommittedLocal returns true when prepared() and at least 2f+1 commits hold.
func (s *LogStore) CommittedLocal(key EntryKey) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	e := s.entries[key]
	if e == nil || e.prePrepare == nil {
		return false
	}
	if len(e.prepares) < s.PrepareQuorum() {
		return false
	}
	return len(e.commits) >= s.CommitQuorum()
}

// Committed is the phase-B local approximation of PBFT committed().
// Full committed() across replicas will be implemented with view-change/checkpoint later.
func (s *LogStore) Committed(key EntryKey) bool {
	return s.CommittedLocal(key)
}

// Stats returns message counters for a key.
func (s *LogStore) Stats(key EntryKey) (hasPrePrepare bool, prepares int, commits int) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	e := s.entries[key]
	if e == nil {
		return false, 0, 0
	}
	return e.prePrepare != nil, len(e.prepares), len(e.commits)
}

// HasDigestConflict checks if same (view,seq) already exists with a different digest.
func (s *LogStore) HasDigestConflict(view uint64, seq uint64, digest []byte) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for key := range s.entries {
		if key.View == view && key.Seq == seq && !bytes.Equal([]byte(key.Digest), digest) {
			return true
		}
	}
	return false
}
