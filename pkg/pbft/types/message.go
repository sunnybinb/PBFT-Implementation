package types

import "errors"

// MessageType identifies PBFT message categories.
type MessageType int

const (
	MessageTypeUnknown MessageType = iota
	MessageTypeRequest
	MessageTypePrePrepare
	MessageTypePrepare
	MessageTypeCommit
	MessageTypeReply
)

var errUnknownMessageType = errors.New("unknown message type")

// Request is a client request.
type Request struct {
	ClientID  string `json:"client_id"`
	RequestID string `json:"request_id"`
	Operation []byte `json:"operation"`
	Timestamp int64  `json:"timestamp"`
}

func (r Request) ValidateBasic() error {
	if r.ClientID == "" {
		return errors.New("client_id is required")
	}
	if r.RequestID == "" {
		return errors.New("request_id is required")
	}
	if len(r.Operation) == 0 {
		return errors.New("operation is required")
	}
	if r.Timestamp <= 0 {
		return errors.New("timestamp must be > 0")
	}
	return nil
}

// PrePrepare is proposed by the primary.
type PrePrepare struct {
	Request Request `json:"request"`
}

func (m PrePrepare) ValidateBasic() error {
	return m.Request.ValidateBasic()
}

// Prepare is multicast by replicas after pre-prepare.
type Prepare struct{}

func (m Prepare) ValidateBasic() error {
	return nil
}

// Commit is multicast by replicas after prepare quorum.
type Commit struct{}

func (m Commit) ValidateBasic() error {
	return nil
}

// Reply is sent back to the client after commit.
type Reply struct {
	ClientID string `json:"client_id"`
	Result   []byte `json:"result"`
}

func (r Reply) ValidateBasic() error {
	if r.ClientID == "" {
		return errors.New("client_id is required")
	}
	if len(r.Result) == 0 {
		return errors.New("result is required")
	}
	return nil
}

// Envelope wraps PBFT metadata and payload.
type Envelope struct {
	Type      MessageType `json:"type"`
	View      uint64      `json:"view"`
	Seq       uint64      `json:"seq"`
	Digest    []byte      `json:"digest"`
	ReplicaID uint64      `json:"replica_id"`
	Timestamp int64       `json:"timestamp"`
	Payload   []byte      `json:"payload"`
	Signature []byte      `json:"signature,omitempty"`
}

func (e Envelope) ValidateBasic() error {
	if e.Type <= MessageTypeUnknown || e.Type > MessageTypeReply {
		return errUnknownMessageType
	}
	if e.Timestamp <= 0 {
		return errors.New("timestamp must be > 0")
	}
	if e.Type == MessageTypePrePrepare || e.Type == MessageTypePrepare || e.Type == MessageTypeCommit {
		if e.Seq == 0 {
			return errors.New("seq must be > 0")
		}
		if len(e.Digest) == 0 {
			return errors.New("digest is required")
		}
	}
	if e.Type == MessageTypeRequest || e.Type == MessageTypePrePrepare || e.Type == MessageTypeReply {
		if len(e.Payload) == 0 {
			return errors.New("payload is required")
		}
	}
	return nil
}
