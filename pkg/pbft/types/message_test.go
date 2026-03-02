package types

import (
	"bytes"
	"testing"
)

func TestMarshalUnmarshalRequestRoundTrip(t *testing.T) {
	in := Request{
		ClientID:  "client-1",
		RequestID: "req-1",
		Operation: []byte("set:x=1"),
		Timestamp: 1700000000,
	}
	if err := in.ValidateBasic(); err != nil {
		t.Fatalf("unexpected validation failure: %v", err)
	}

	data, err := MarshalMessage(in)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}

	var out Request
	if err := UnmarshalMessage(data, &out); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if out.ClientID != in.ClientID || out.RequestID != in.RequestID || out.Timestamp != in.Timestamp || !bytes.Equal(out.Operation, in.Operation) {
		t.Fatalf("round-trip mismatch: got %+v want %+v", out, in)
	}
}

func TestMarshalUnmarshalPrePrepareRoundTrip(t *testing.T) {
	in := PrePrepare{Request: Request{ClientID: "c", RequestID: "r", Operation: []byte("op"), Timestamp: 1700000001}}
	data, err := MarshalMessage(in)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var out PrePrepare
	if err := UnmarshalMessage(data, &out); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if out.Request.ClientID != in.Request.ClientID || out.Request.RequestID != in.Request.RequestID || !bytes.Equal(out.Request.Operation, in.Request.Operation) {
		t.Fatalf("round-trip mismatch: got %+v want %+v", out, in)
	}
}

func TestMarshalUnmarshalPrepareRoundTrip(t *testing.T) {
	in := Prepare{}
	data, err := MarshalMessage(in)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var out Prepare
	if err := UnmarshalMessage(data, &out); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
}

func TestMarshalUnmarshalCommitRoundTrip(t *testing.T) {
	in := Commit{}
	data, err := MarshalMessage(in)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var out Commit
	if err := UnmarshalMessage(data, &out); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
}

func TestMarshalUnmarshalReplyRoundTrip(t *testing.T) {
	in := Reply{ClientID: "client-1", Result: []byte("ok")}
	data, err := MarshalMessage(in)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var out Reply
	if err := UnmarshalMessage(data, &out); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if out.ClientID != in.ClientID || !bytes.Equal(out.Result, in.Result) {
		t.Fatalf("round-trip mismatch: got %+v want %+v", out, in)
	}
}

func TestEnvelopeValidateBasicRejectsMissingRequiredFields(t *testing.T) {
	base := Envelope{
		Type:      MessageTypePrePrepare,
		View:      0,
		Seq:       1,
		Digest:    []byte("digest"),
		ReplicaID: 1,
		Timestamp: 1700000002,
		Payload:   []byte("payload"),
	}
	if err := base.ValidateBasic(); err != nil {
		t.Fatalf("expected valid envelope, got: %v", err)
	}

	cases := []Envelope{
		{Type: MessageTypeUnknown, Seq: 1, Digest: []byte("d"), Timestamp: 1, Payload: []byte("p")},
		{Type: MessageTypePrePrepare, Seq: 0, Digest: []byte("d"), Timestamp: 1, Payload: []byte("p")},
		{Type: MessageTypePrePrepare, Seq: 1, Digest: nil, Timestamp: 1, Payload: []byte("p")},
		{Type: MessageTypePrePrepare, Seq: 1, Digest: []byte("d"), Timestamp: 0, Payload: []byte("p")},
		{Type: MessageTypePrePrepare, Seq: 1, Digest: []byte("d"), Timestamp: 1, Payload: nil},
	}
	for i, tc := range cases {
		if err := tc.ValidateBasic(); err == nil {
			t.Fatalf("case %d: expected validation failure", i)
		}
	}
}

func TestCanonicalBytesIgnoresSignature(t *testing.T) {
	envA := Envelope{
		Type:      MessageTypePrepare,
		View:      2,
		Seq:       10,
		Digest:    []byte("digest"),
		ReplicaID: 3,
		Timestamp: 1700000003,
		Payload:   []byte("payload"),
		Signature: []byte("sig-a"),
	}
	envB := envA
	envB.Signature = []byte("sig-b")

	a, err := CanonicalBytes(envA)
	if err != nil {
		t.Fatalf("canonical bytes A failed: %v", err)
	}
	b, err := CanonicalBytes(envB)
	if err != nil {
		t.Fatalf("canonical bytes B failed: %v", err)
	}
	if !bytes.Equal(a, b) {
		t.Fatalf("canonical bytes should ignore signature")
	}
}
