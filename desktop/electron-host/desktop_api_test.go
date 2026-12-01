package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDesktopShutdownRequiresBearer(t *testing.T) {
	called := make(chan struct{}, 1)
	h := &desktopHandler{
		token: "secret",
		shutdown: func() {
			called <- struct{}{}
		},
	}

	unauthorized := httptest.NewRequest(http.MethodPost, "/desktop/shutdown", nil)
	unauthorizedResult := httptest.NewRecorder()
	h.serveDesktop(unauthorizedResult, unauthorized)
	if unauthorizedResult.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized shutdown status = %d, want %d", unauthorizedResult.Code, http.StatusUnauthorized)
	}
	select {
	case <-called:
		t.Fatal("unauthorized request triggered shutdown")
	default:
	}

	authorized := httptest.NewRequest(http.MethodPost, "/desktop/shutdown", nil)
	authorized.Header.Set("Authorization", "Bearer secret")
	authorizedResult := httptest.NewRecorder()
	h.serveDesktop(authorizedResult, authorized)
	if authorizedResult.Code != http.StatusAccepted {
		t.Fatalf("authorized shutdown status = %d, want %d", authorizedResult.Code, http.StatusAccepted)
	}
	select {
	case <-called:
	case <-time.After(time.Second):
		t.Fatal("authorized request did not trigger shutdown")
	}
}
