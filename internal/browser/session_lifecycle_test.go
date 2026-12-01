package browser

import "testing"

func TestSessionLeaseSurvivesRuntimeReplacement(t *testing.T) {
	cfg := Config{Roots: []string{"/workspace"}, Scope: "pane-1"}
	session := NewSession(cfg)
	if session.owners != 1 {
		t.Fatalf("new session owners = %d, want 1", session.owners)
	}
	if !session.RetainIfCompatible(cfg) {
		t.Fatal("compatible replacement did not retain the session")
	}
	session.Release()
	if session.closed {
		t.Fatal("outgoing runtime closed the replacement's browser lease")
	}
	session.Release()
	if !session.closed {
		t.Fatal("final runtime release did not close the browser session")
	}
}

func TestSessionLeaseRejectsSecurityPolicyChange(t *testing.T) {
	cfg := Config{Roots: []string{"/workspace"}, Scope: "pane-1"}
	session := NewSession(cfg)
	changed := cfg
	changed.AllowInvalidCertificates = true
	if session.RetainIfCompatible(changed) {
		t.Fatal("certificate-policy change reused the old browser session")
	}
	if session.owners != 1 {
		t.Fatalf("rejected replacement changed owners to %d", session.owners)
	}
	session.Release()
}
