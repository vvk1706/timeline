// Package bus is the Kafka contract between the containers (spec: event-driven
// design). It holds the message envelope, the topic names, the payload types of
// every message and thin wrappers over the Kafka client.
package bus

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"
)

// Envelope is the one wrapper used on every topic (event-driven design, 3).
// Consumers ignore unknown fields; changes are additive only.
type Envelope struct {
	MessageID     string          `json:"message_id"`               // uuid, idempotency key
	CorrelationID string          `json:"correlation_id,omitempty"` // ties a reply to its request
	CausationID   string          `json:"causation_id,omitempty"`   // the message that caused this one
	Type          string          `json:"type"`                     // e.g. cohort.upsert.v1
	SchemaVersion int             `json:"schema_version"`
	CreatedAt     time.Time       `json:"created_at"`
	Producer      string          `json:"producer"`
	JobID         string          `json:"job_id,omitempty"`
	ReplyTo       string          `json:"reply_to,omitempty"` // topic of the reply, empty = no reply wanted
	Payload       json.RawMessage `json:"payload"`
}

// NewEnvelope wraps a payload. The correlation id defaults to the message id,
// so a reply can always be matched.
func NewEnvelope(producer, typ string, payload any) (Envelope, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return Envelope{}, fmt.Errorf("marshal %s: %w", typ, err)
	}
	id := NewUUID()
	return Envelope{
		MessageID: id, CorrelationID: id, Type: typ, SchemaVersion: 1,
		CreatedAt: time.Now().UTC(), Producer: producer, Payload: raw,
	}, nil
}

// Reply builds the envelope that answers env: same correlation id, causation
// is the request.
func (e Envelope) Reply(producer, typ string, payload any) (Envelope, error) {
	r, err := NewEnvelope(producer, typ, payload)
	if err != nil {
		return Envelope{}, err
	}
	r.CorrelationID = e.CorrelationID
	if r.CorrelationID == "" {
		r.CorrelationID = e.MessageID
	}
	r.CausationID = e.MessageID
	r.JobID = e.JobID
	return r, nil
}

func marshalEnvelope(e Envelope) ([]byte, error) {
	if e.MessageID == "" || e.Type == "" {
		return nil, fmt.Errorf("envelope: message_id and type are required")
	}
	return json.Marshal(e)
}

// Decode parses the payload into v.
func (e Envelope) Decode(v any) error {
	if err := json.Unmarshal(e.Payload, v); err != nil {
		return fmt.Errorf("decode %s payload: %w", e.Type, err)
	}
	return nil
}

// ParseEnvelope reads an envelope from a Kafka record value and checks the
// fields every consumer relies on.
func ParseEnvelope(b []byte) (Envelope, error) {
	var e Envelope
	if err := json.Unmarshal(b, &e); err != nil {
		return Envelope{}, fmt.Errorf("envelope: %w", err)
	}
	if e.Type == "" {
		return Envelope{}, fmt.Errorf("envelope: missing type")
	}
	if !ValidUUID(e.MessageID) {
		return Envelope{}, fmt.Errorf("envelope: message_id %q is not a uuid", e.MessageID)
	}
	return e, nil
}

// NewUUID returns a random (version 4) uuid.
func NewUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err) // the system random source failing is not recoverable
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// DeriveUUID returns a uuid that is a pure function of seed. A producer that
// must not repeat a message after a crash (an agent's reply to a given user
// message) derives the message id from the message it answers, so the store
// sees the same id twice and keeps one row.
func DeriveUUID(seed string) string {
	h := sha256.Sum256([]byte(seed))
	b := h[:16]
	b[6] = b[6]&0x0f | 0x50
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// ValidUUID reports whether s has the 8-4-4-4-12 hex form.
func ValidUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		switch {
		case i == 8 || i == 13 || i == 18 || i == 23:
			if r != '-' {
				return false
			}
		case (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F'):
		default:
			return false
		}
	}
	return true
}
