package adminportal

import (
	"crypto/rand"
	"crypto/sha256"
	"testing"
	"time"

	"danny.vn/trachuan/apps/server/internal/adminform"
)

func TestFormStateConsumesBoundPayloadOnce(t *testing.T) {
	now := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	state := newFormState(func() time.Time { return now }, rand.Reader)
	binding := adminform.Binding{Issuer: "issuer", Audience: "audience", Subject: "subject", Email: "operator@example.com", Route: "allow", Stage: adminform.StageConfirm}
	token, err := state.issue(binding, formPayload{email: "person@example.com", scope: "*"})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := state.consume(token, binding)
	if err != nil || payload.email != "person@example.com" || payload.scope != "*" {
		t.Fatalf("payload = %+v, %v", payload, err)
	}
	if _, err := state.consume(token, binding); err == nil {
		t.Fatal("accepted replay")
	}
}

func TestFormStateEvictsOldest(t *testing.T) {
	now := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	state := newFormState(func() time.Time { return now }, rand.Reader)
	binding := adminform.Binding{Subject: "one", Stage: adminform.StageForm}
	first, err := state.issue(binding, formPayload{})
	if err != nil {
		t.Fatal(err)
	}
	var last string
	for i := 0; i < 512; i++ {
		last, err = state.issue(binding, formPayload{})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(state.entries) != 512 {
		t.Fatalf("payload entries = %d, want 512", len(state.entries))
	}
	firstDigest := sha256.Sum256([]byte(first))
	for _, entry := range state.entries {
		if entry.digest == firstDigest {
			t.Fatal("evicted payload remains")
		}
	}
	if _, err := state.consume(first, binding); err == nil {
		t.Fatal("accepted evicted token")
	}
	if _, err := state.consume(last, binding); err != nil {
		t.Fatal(err)
	}
}

func TestFormStateRejectsExpiredPayloadWhileAuthorityIsLive(t *testing.T) {
	now := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	state := newFormState(func() time.Time { return now }, rand.Reader)
	binding := adminform.Binding{Subject: "one", Stage: adminform.StageForm}
	token, err := state.issue(binding, formPayload{email: "person@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	state.entries[0].expires = now
	if _, err := state.consume(token, binding); err == nil {
		t.Fatal("accepted expired payload")
	}
}

func TestFormStateRejectsExpiredAndMismatchedIdentity(t *testing.T) {
	now := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	state := newFormState(func() time.Time { return now }, rand.Reader)
	binding := adminform.Binding{Subject: "one", Stage: adminform.StageForm}
	token, err := state.issue(binding, formPayload{})
	if err != nil {
		t.Fatal(err)
	}
	other := binding
	other.Subject = "two"
	if _, err := state.consume(token, other); err == nil {
		t.Fatal("accepted different identity")
	}
	now = now.Add(5 * time.Minute)
	if _, err := state.consume(token, binding); err == nil {
		t.Fatal("accepted expired token")
	}
}
