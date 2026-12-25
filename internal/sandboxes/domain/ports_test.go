package domain_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/sandboxes/domain"
)

func TestSecret_NeverPrintsOrMarshals(t *testing.T) {
	t.Parallel()

	const value = "ghp_super_secret_value"

	req := domain.CreateRequest{Credentials: []domain.CredentialValue{{Name: "github-read", Value: domain.NewSecret(value)}}}

	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}

	for _, out := range []string{string(raw), fmt.Sprintf("%v", req), fmt.Sprintf("%+v", req), fmt.Sprintf("%#v", req)} {
		if strings.Contains(out, value) {
			t.Fatalf("secret leaked: %s", out)
		}
	}

	if req.Credentials[0].Value.Reveal() != value {
		t.Fatal("Reveal lost the value")
	}
}

func TestNeedsReconcile(t *testing.T) {
	t.Parallel()

	fresh, _ := created(t)
	readyS, readyOp := ready(t)
	deleting, _ := deletedWith(nil)(t)

	review, _ := created(t)
	review, _ = step(t, review, readyOp, domain.StepCreate)
	review, _ = observe(t, review, readyOp, domain.Observation{Outcome: domain.OutcomeForeign})

	cases := map[string]struct {
		s    domain.Sandbox
		want bool
	}{
		"just created":      {fresh, true},
		"ready and settled": {readyS, false},
		"delete requested":  {deleting, true},
		"waiting on review": {review, false},
	}

	for name, tc := range cases {
		if got := domain.NeedsReconcile(tc.s); got != tc.want {
			t.Errorf("%s: NeedsReconcile = %v, want %v (status %+v)", name, got, tc.want, tc.s.Status)
		}
	}
}
