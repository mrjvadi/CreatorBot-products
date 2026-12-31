package natsbus

import (
	"encoding/json"
	"testing"
	"time"
)

func TestEnvelopeSignVerifyExpiry(t *testing.T) {
	now := time.Now()
	e := Envelope{
		EventID: "e1", InstanceID: "inst-a", Subject: SubjectAIRequest,
		IssuedAt: now, Payload: json.RawMessage(`{"tier":"chat_light"}`),
	}
	if err := Sign("", &e); err == nil {
		t.Fatal("empty secret must fail closed")
	}
	if err := Sign("s3cret", &e); err != nil {
		t.Fatal(err)
	}
	if err := Verify("s3cret", e, now); err != nil {
		t.Fatalf("valid envelope refused: %v", err)
	}
	if err := Verify("wrong", e, now); err == nil {
		t.Fatal("wrong secret must be refused")
	}
	if err := Verify("s3cret", e, now.Add(MaxEnvelopeAge+time.Minute)); err == nil {
		t.Fatal("expired envelope must be refused (replay bound)")
	}
	tampered := e
	tampered.InstanceID = "inst-b"
	if err := Verify("s3cret", tampered, now); err == nil {
		t.Fatal("tampered instance must be refused")
	}
}
