package types

import "encoding/json"

// MarshalMessage marshals a PBFT message using JSON for phase A.
func MarshalMessage(v any) ([]byte, error) {
	return json.Marshal(v)
}

// UnmarshalMessage unmarshals a PBFT message using JSON for phase A.
func UnmarshalMessage(data []byte, out any) error {
	return json.Unmarshal(data, out)
}

type canonicalEnvelope struct {
	Type      MessageType `json:"type"`
	View      uint64      `json:"view"`
	Seq       uint64      `json:"seq"`
	Digest    []byte      `json:"digest"`
	ReplicaID uint64      `json:"replica_id"`
	Timestamp int64       `json:"timestamp"`
	Payload   []byte      `json:"payload"`
}

// CanonicalBytes returns deterministic bytes for envelope signing.
func CanonicalBytes(env Envelope) ([]byte, error) {
	canon := canonicalEnvelope{
		Type:      env.Type,
		View:      env.View,
		Seq:       env.Seq,
		Digest:    append([]byte(nil), env.Digest...),
		ReplicaID: env.ReplicaID,
		Timestamp: env.Timestamp,
		Payload:   append([]byte(nil), env.Payload...),
	}
	return json.Marshal(canon)
}
