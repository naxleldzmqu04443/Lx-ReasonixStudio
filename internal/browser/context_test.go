package browser

import (
	"context"
	"testing"
)

func TestBrowserContextDefaultsAndIsolation(t *testing.T) {
	s := NewSession(Config{AllowInvalidCertificates: true})
	hosted := &engine{createTarget: func(context.Context, HostedTargetSpec) (string, error) { return "target", nil }}

	shared, created, err := s.contextForOpen(context.Background(), hosted, "", false, false)
	if err != nil || created || shared == nil || shared.ID != "c1" || shared.Isolated {
		t.Fatalf("default context = %#v, created=%v, err=%v", shared, created, err)
	}

	isolated, created, err := s.contextForOpen(context.Background(), hosted, "", true, true)
	if err != nil || !created || isolated == nil || isolated.ID != "c2" || isolated.StorageKey == "" || isolated.StorageKey == isolated.ID || !isolated.Isolated || !isolated.IgnoreHTTPSErrors {
		t.Fatalf("isolated context = %#v, created=%v, err=%v", isolated, created, err)
	}
	otherSession := NewSession(Config{AllowInvalidCertificates: true})
	other, _, err := otherSession.contextForOpen(context.Background(), hosted, "", true, true)
	if err != nil || other.StorageKey == isolated.StorageKey {
		t.Fatalf("new session reused isolated storage key: first=%q second=%q err=%v", isolated.StorageKey, other.StorageKey, err)
	}

	tab := &tab{id: "t1", browserContext: isolated}
	s.mu.Lock()
	s.tabs = append(s.tabs, tab)
	s.active = tab
	s.mu.Unlock()
	inherited, created, err := s.contextForOpen(context.Background(), hosted, "", false, false)
	if err != nil || created || inherited != isolated {
		t.Fatalf("new tab did not inherit active context: got=%#v created=%v err=%v", inherited, created, err)
	}
}

func TestHTTPSBypassRequiresIsolatedAuthorizedContext(t *testing.T) {
	ctx := context.Background()
	s := NewSession(Config{})
	_, err := s.OpenWithOptions(ctx, "https://example.com", "", OpenOptions{IgnoreHTTPSErrors: true})
	if CodeOf(err) != CodeBadStep {
		t.Fatalf("non-isolated bypass error = %v", err)
	}
	_, err = s.OpenWithOptions(ctx, "https://example.com", "", OpenOptions{NewContext: true, IgnoreHTTPSErrors: true})
	if CodeOf(err) != CodeBadStep {
		t.Fatalf("unauthorized bypass error = %v", err)
	}
}
