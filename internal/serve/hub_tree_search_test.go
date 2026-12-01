package serve

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"reasonix/internal/agent"
	"reasonix/internal/provider"
)

func TestContainsSessionTextCaseModes(t *testing.T) {
	if !containsSessionText("Fix Browser Screenshot", "browser", false) {
		t.Fatal("case-insensitive search missed a title")
	}
	if containsSessionText("Fix Browser Screenshot", "browser", true) {
		t.Fatal("case-sensitive search ignored letter case")
	}
	if !containsSessionText("Fix Browser Screenshot", "Browser", true) {
		t.Fatal("case-sensitive search missed an exact match")
	}
}

func TestContainsSessionTextWildcard(t *testing.T) {
	for _, query := range []string{"power*xml", "powerprofile*", "*profile.xml"} {
		if !containsSessionText("Open powerprofile.xml safely", query, false) {
			t.Fatalf("wildcard search %q missed powerprofile.xml", query)
		}
	}
	if containsSessionText("Open powerprofile.json safely", "power*xml", false) {
		t.Fatal("wildcard search matched segments in the wrong suffix")
	}
	if containsSessionText("Open PowerProfile.xml safely", "power*xml", true) {
		t.Fatal("case-sensitive wildcard ignored letter case")
	}
}

func TestSessionSearchKeepsWorkspaceGroupsAndOnlyReadsContentWhenAsked(t *testing.T) {
	t.Setenv("REASONIX_HOME", t.TempDir())
	root := t.TempDir()
	h := NewHub(HubOptions{})
	hubRuntime(t, h, root)
	dir := SessionDirFor(root)
	bodyMatch := filepath.Join(dir, "body.jsonl")
	titleMatch := filepath.Join(dir, "title.jsonl")
	for path, text := range map[string]string{bodyMatch: "needle only appears in the conversation", titleMatch: "ordinary body"} {
		session := agent.NewSession("system")
		session.Add(provider.Message{Role: provider.RoleUser, Content: text})
		session.Add(provider.Message{Role: provider.RoleAssistant, Content: "answer"})
		if err := session.Save(path); err != nil {
			t.Fatal(err)
		}
	}
	if err := agent.RenameSession(titleMatch, "Needle in title"); err != nil {
		t.Fatal(err)
	}
	if err := agent.RenameSession(bodyMatch, "Other title"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h.Handler())
	defer srv.Close()

	titleOnly := hubGet[[]treeWorkspace](t, srv, "/tree/sessions/search?q=needle&case_sensitive=false&content=false")
	if len(titleOnly) != 1 || titleOnly[0].Root != root || len(titleOnly[0].Sessions) != 1 || titleOnly[0].Sessions[0].Path != titleMatch {
		t.Fatalf("title-only search = %+v, want one workspace containing the title match", titleOnly)
	}
	withContent := hubGet[[]treeWorkspace](t, srv, "/tree/sessions/search?q=needle&case_sensitive=false&content=true")
	if len(withContent) != 1 || len(withContent[0].Sessions) != 2 {
		t.Fatalf("content search = %+v, want both matches under one workspace", withContent)
	}
	caseSensitive := hubGet[[]treeWorkspace](t, srv, "/tree/sessions/search?q=needle&case_sensitive=true&content=false")
	if len(caseSensitive) != 0 {
		t.Fatalf("case-sensitive title search = %+v, want no lowercase title match", caseSensitive)
	}
	var updates []sessionSearchProgress
	streamed, final := h.searchSessionTree(context.Background(), "needle", false, true, func(progress sessionSearchProgress) {
		updates = append(updates, progress)
	})
	if len(streamed) != 1 || len(streamed[0].Sessions) != 2 {
		t.Fatalf("streamed content search = %+v, want both matches", streamed)
	}
	if len(updates) < 2 || final.Total != 2 || final.Scanned != 2 || final.Matches != 2 {
		t.Fatalf("progress = %+v, final = %+v", updates, final)
	}
	for i := 1; i < len(updates); i++ {
		if updates[i].Scanned < updates[i-1].Scanned {
			t.Fatalf("progress moved backwards: %+v", updates)
		}
	}
}
