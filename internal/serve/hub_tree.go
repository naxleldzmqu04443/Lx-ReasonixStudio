package serve

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"reasonix/internal/agent"
	"reasonix/internal/config"
	"reasonix/internal/store"
	"reasonix/internal/worktree"
)

// treeSessionsPerWorkspace bounds one workspace's branch of the tree. A long
// history is paged by opening the workspace, not by shipping all of it to a
// sidebar that shows a dozen rows.
const treeSessionsPerWorkspace = 50

// maxRecoveryLineageWalk bounds the parent walk that groups recovery copies.
// The chain is short by construction; the bound is there so damaged metadata
// cannot spin the sidebar.
const maxRecoveryLineageWalk = 16

// treeWorkspace is one folder in the sidebar: what it is called, whether a pane
// is driving it, and the conversations saved under it.
type treeWorkspace struct {
	Root string `json:"root"`
	Name string `json:"name"`
	// Isolated marks a delivery worktree. Its folder name is the project's, so
	// without this the sidebar shows two rows with one name.
	Isolated bool `json:"isolated,omitempty"`
	Missing  bool `json:"missing,omitempty"`
	Open     bool `json:"open,omitempty"`
	// Remembered marks a folder the user chose. A window always has a root — the
	// one it happened to launch in — and a client that cannot tell the two apart
	// shows "never picked a project" as if it were a project.
	Remembered bool          `json:"remembered,omitempty"`
	Sessions   []treeSession `json:"sessions"`
}

// treeSession is one conversation. RuntimeID is set when a pane already has it
// open, which is what lets the sidebar focus that pane instead of opening a
// second writer for the same transcript.
type treeSession struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Title     string `json:"title,omitempty"`
	Turns     int    `json:"turns,omitempty"`
	UpdatedAt int64  `json:"updatedAt,omitempty"`
	RuntimeID string `json:"runtimeId,omitempty"`
	// Copies are this conversation's conflict-recovery copies. A save that
	// keeps conflicting writes one file per turn, all under the one title, and
	// unfolded that is a sidebar of rows the user never made.
	Copies []treeSession `json:"copies,omitempty"`
}

func (h *Hub) registerTreeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /tree", h.tree)
	mux.HandleFunc("GET /tree/sessions/detail", h.sessionDetail)
	mux.HandleFunc("GET /tree/sessions/search", h.searchSessions)
	mux.HandleFunc("GET /tree/sessions/search/stream", h.searchSessionsStream)
	mux.HandleFunc("POST /tree/workspaces", h.addWorkspace)
	mux.HandleFunc("POST /tree/workspaces/remove", h.removeWorkspace)
	mux.HandleFunc("POST /tree/sessions/remove", h.removeSession)
	mux.HandleFunc("POST /tree/sessions/rename", h.renameSession)
}

// searchSessions searches every indexed conversation, not only the newest
// rows shipped by GET /tree. The response intentionally has the same workspace
// shape as the normal tree so filtering never flattens away project context.
func (h *Hub) searchSessions(w http.ResponseWriter, r *http.Request) {
	query, caseSensitive, searchContent, ok := sessionSearchRequest(w, r)
	if !ok {
		return
	}
	out, _ := h.searchSessionTree(r.Context(), query, caseSensitive, searchContent, nil)
	writeJSON(w, out)
}

type sessionSearchProgress struct {
	Phase   string `json:"phase"`
	Scanned int    `json:"scanned"`
	Total   int    `json:"total"`
	Matches int    `json:"matches"`
}

type sessionSearchUpdate struct {
	sessionSearchProgress
	Results []treeWorkspace `json:"results,omitempty"`
}

func (h *Hub) searchSessionsStream(w http.ResponseWriter, r *http.Request) {
	query, caseSensitive, searchContent, ok := sessionSearchRequest(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	enc := json.NewEncoder(w)
	flush, _ := w.(http.Flusher)
	send := func(update sessionSearchUpdate) {
		if err := enc.Encode(update); err == nil && flush != nil {
			flush.Flush()
		}
	}
	send(sessionSearchUpdate{sessionSearchProgress: sessionSearchProgress{Phase: "indexing"}})
	out, progress := h.searchSessionTree(r.Context(), query, caseSensitive, searchContent, func(progress sessionSearchProgress) {
		send(sessionSearchUpdate{sessionSearchProgress: progress})
	})
	if r.Context().Err() != nil {
		return
	}
	progress.Phase = "done"
	send(sessionSearchUpdate{sessionSearchProgress: progress, Results: out})
}

func sessionSearchRequest(w http.ResponseWriter, r *http.Request) (string, bool, bool, bool) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		return "", false, false, true
	}
	if utf8.RuneCountInString(query) > 256 {
		refuse(w, http.StatusBadRequest, "session.search_query_too_long", "the search query is longer than 256 characters", nil)
		return "", false, false, false
	}
	return query, r.URL.Query().Get("case_sensitive") == "true", r.URL.Query().Get("content") == "true", true
}

type sessionSearchCandidate struct {
	workspace int
	session   treeSession
	matched   bool
}

func (h *Hub) searchSessionTree(ctx context.Context, query string, caseSensitive, searchContent bool, report func(sessionSearchProgress)) ([]treeWorkspace, sessionSearchProgress) {
	if query == "" {
		return []treeWorkspace{}, sessionSearchProgress{Phase: "done"}
	}
	open := h.openSessions()
	roots := h.roots()
	groups := make([]treeWorkspace, 0, len(roots))
	candidates := make([]sessionSearchCandidate, 0)
	for _, ref := range roots {
		if ctx.Err() != nil {
			return nil, sessionSearchProgress{}
		}
		sessions := h.workspaceSessionsLimit(ref.dir, open, 0)
		node := treeWorkspace{
			Root: ref.dir, Name: filepath.Base(ref.dir), Open: h.rootPanes(ref.dir) > 0,
			Isolated: worktree.IsManagedPath(ref.dir, config.DeliveryWorktreeDir()), Remembered: ref.remembered,
			Sessions: []treeSession{},
		}
		if st, err := os.Stat(ref.dir); err != nil || !st.IsDir() {
			node.Missing = true
		}
		group := len(groups)
		groups = append(groups, node)
		for _, session := range sessions {
			candidates = append(candidates, sessionSearchCandidate{workspace: group, session: session})
		}
	}

	matcher := newSessionTextMatcher(query, caseSensitive)
	progress := sessionSearchProgress{Phase: "searching", Total: len(candidates)}
	pending := make([]int, 0, len(candidates))
	for i := range candidates {
		title := candidates[i].session.Title
		if title == "" {
			title = candidates[i].session.Name
		}
		if matcher.contains(title) {
			candidates[i].matched = true
			progress.Matches++
			progress.Scanned++
		} else if searchContent {
			pending = append(pending, i)
		} else {
			progress.Scanned++
		}
	}
	if report != nil {
		report(progress)
	}
	if len(pending) > 0 {
		progress = scanSessionContent(ctx, candidates, pending, matcher, progress, report)
	}
	if ctx.Err() != nil {
		return nil, progress
	}
	for _, candidate := range candidates {
		if candidate.matched {
			groups[candidate.workspace].Sessions = append(groups[candidate.workspace].Sessions, candidate.session)
		}
	}
	out := make([]treeWorkspace, 0, len(groups))
	for i := range groups {
		if len(groups[i].Sessions) > 0 {
			out = append(out, groups[i])
		}
	}
	return out, progress
}

func containsSessionText(text, query string, caseSensitive bool) bool {
	return newSessionTextMatcher(query, caseSensitive).contains(text)
}

type sessionTextMatcher struct {
	query         string
	segments      []string
	caseSensitive bool
}

func newSessionTextMatcher(query string, caseSensitive bool) sessionTextMatcher {
	if !caseSensitive {
		query = strings.ToLower(query)
	}
	matcher := sessionTextMatcher{query: query, caseSensitive: caseSensitive}
	if strings.Contains(query, "*") {
		matcher.segments = strings.Split(query, "*")
	}
	return matcher
}

func (m sessionTextMatcher) contains(text string) bool {
	if !m.caseSensitive {
		text = strings.ToLower(text)
	}
	if m.segments != nil {
		for _, segment := range m.segments {
			if segment == "" {
				continue
			}
			at := strings.Index(text, segment)
			if at < 0 {
				return false
			}
			text = text[at+len(segment):]
		}
		return true
	}
	return strings.Contains(text, m.query)
}

func sessionFileContains(ctx context.Context, path string, matcher sessionTextMatcher) bool {
	if ctx.Err() != nil {
		return false
	}
	session, err := agent.LoadSession(path)
	if err != nil {
		return false
	}
	for _, message := range session.Snapshot() {
		if ctx.Err() != nil {
			return false
		}
		if message.Role == "system" {
			continue
		}
		for _, text := range []string{message.Content, message.RawContent, message.Original} {
			if matcher.contains(text) {
				return true
			}
		}
	}
	return false
}

func scanSessionContent(ctx context.Context, candidates []sessionSearchCandidate, pending []int, matcher sessionTextMatcher, progress sessionSearchProgress, report func(sessionSearchProgress)) sessionSearchProgress {
	type result struct {
		index int
		found bool
	}
	workers := min(8, len(pending))
	jobs := make(chan int)
	results := make(chan result, len(pending))
	for range workers {
		go func() {
			for index := range jobs {
				found := sessionFileContains(ctx, candidates[index].session.Path, matcher)
				results <- result{index: index, found: found}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for _, index := range pending {
			select {
			case jobs <- index:
			case <-ctx.Done():
				return
			}
		}
	}()
	step := max(1, progress.Total/25)
	lastReport := progress.Scanned
	for range pending {
		select {
		case <-ctx.Done():
			return progress
		case result := <-results:
			progress.Scanned++
			if result.found {
				candidates[result.index].matched = true
				progress.Matches++
			}
			if report != nil && (progress.Scanned == progress.Total || progress.Scanned-lastReport >= step) {
				report(progress)
				lastReport = progress.Scanned
			}
		}
	}
	return progress
}

// sessionDetail reads the first user-authored message only when its tooltip is
// opened. Keeping it out of GET /tree preserves the sidecar-only fast path for
// large histories while the detail itself remains lossless instead of showing
// the sidebar's deliberately shortened fallback title.
func (h *Hub) sessionDetail(w http.ResponseWriter, r *http.Request) {
	path, err := filepath.Abs(strings.TrimSpace(r.URL.Query().Get("path")))
	if err != nil || !store.IsSessionTranscriptName(filepath.Base(path)) {
		refuse(w, http.StatusBadRequest, codeSessionBadPath, "the session path could not be resolved", nil)
		return
	}
	if !h.ownsSessionDir(filepath.Dir(path)) {
		refuse(w, http.StatusForbidden, "session.outside_workspace", "path outside a known workspace", nil)
		return
	}
	users, err := agent.LoadSessionUserMessages(path)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	detail := ""
	for _, user := range users {
		if text := titleSource(user.Text); text != "" {
			detail = text
			break
		}
	}
	writeJSON(w, map[string]string{"detail": detail})
}

// tree answers the whole sidebar in one request: every remembered workspace
// with the sessions saved under it. Titles come from each project's cache and
// are never generated here — the pane that opens a session does that.
func (h *Hub) tree(w http.ResponseWriter, _ *http.Request) {
	open := h.openSessions()
	roots := h.roots()
	out := make([]treeWorkspace, 0, len(roots))
	for _, ref := range roots {
		// Open means a pane is driving this folder — true from the moment one is
		// opened, before its first turn has written a transcript to list.
		node := treeWorkspace{
			Root: ref.dir, Name: filepath.Base(ref.dir), Open: h.rootPanes(ref.dir) > 0,
			Isolated:   worktree.IsManagedPath(ref.dir, config.DeliveryWorktreeDir()),
			Remembered: ref.remembered,
			Sessions:   []treeSession{},
		}
		if st, err := os.Stat(ref.dir); err != nil || !st.IsDir() {
			node.Missing = true
		}
		node.Sessions = append(node.Sessions, h.workspaceSessions(ref.dir, open)...)
		out = append(out, node)
	}
	writeJSON(w, out)
}

// workspaceSessions lists one folder's conversations, hiding what the pickers
// hide: subagent traces and redundant recovery copies. A copy that a pane has
// open stays, because something is driving it.
func (h *Hub) workspaceSessions(root string, open map[string]string) []treeSession {
	return h.workspaceSessionsLimit(root, open, treeSessionsPerWorkspace)
}

// limit <= 0 means all sessions. Search uses that form so an old conversation
// remains discoverable even though the normal sidebar only ships recent rows.
func (h *Hub) workspaceSessionsLimit(root string, open map[string]string, limit int) []treeSession {
	dir := SessionDirFor(root)
	listed, err := agent.ListSessions(dir)
	if err != nil {
		return nil
	}
	titles := h.titleCacheFor(dir)
	byID := make(map[string]agent.SessionInfo, len(listed))
	for _, si := range listed {
		byID[agent.BranchID(si.Path)] = si
	}
	out := make([]treeSession, 0, len(listed))
	// Lineage root -> the row that copies of it fold into. The list is
	// newest-first, so the first copy to arrive is the one still being written.
	lead := map[string]int{}
	for _, si := range listed {
		if limit > 0 && len(out) >= limit {
			break
		}
		base := filepath.Base(si.Path)
		if store.IsSubagentTranscriptName(base) {
			continue
		}
		// 计数未就绪（sidecar 索引还没跑到）的会话不带标题也不带轮数，落进
		// 侧栏只会以 "History is being indexed — <file>" 的占位名出现，还
		// 挂着重命名/删除按钮。索引完成、计数就绪后自然上树 —— byID 保留
		// 全量，recovery 血缘的查找不受影响。
		if !si.CountsKnown {
			continue
		}
		runtimeID := open[agent.CanonicalSessionPath(si.Path)]
		if runtimeID == "" && hiddenRecoveryCopy(si, "") {
			continue
		}
		name := strings.TrimSuffix(base, ".jsonl")
		// A pane driving a copy keeps its own row: folding it away would hide
		// the conversation someone is looking at.
		folds := si.Recovered && runtimeID == ""
		if folds {
			if at, ok := lead[recoveryLineageRoot(si, byID)]; ok {
				out[at].Copies = append(out[at].Copies, treeSession{
					Path: si.Path, Name: name, Turns: si.Turns,
					UpdatedAt: agent.SessionContentModTime(si.Path).UnixMilli(),
				})
				continue
			}
		}
		// A name the user typed outranks the generated one; without this a
		// rename would be written to the sidecar and never show up.
		title := strings.TrimSpace(si.CustomTitle)
		if title == "" {
			title, _ = titles.get(name+".jsonl", titleSource(si.Preview), agent.SessionContentModTime(si.Path).UnixNano())
		}
		if title == "" {
			title = previewTitle(si.Preview)
		}
		if folds {
			lead[recoveryLineageRoot(si, byID)] = len(out)
		}
		out = append(out, treeSession{
			Path: si.Path, Name: name, Title: title, Turns: si.Turns,
			UpdatedAt: agent.SessionContentModTime(si.Path).UnixMilli(), RuntimeID: runtimeID,
		})
	}
	return out
}

// recoveryLineageRoot names the conversation a copy belongs to. The stamped
// root is authoritative: walking parents instead splits one chain into a row
// per reclaimed middle link, which is precisely what GC leaves behind.
func recoveryLineageRoot(si agent.SessionInfo, byID map[string]agent.SessionInfo) string {
	if root := strings.TrimSpace(si.RecoveryRootID); root != "" {
		return root
	}
	id := agent.BranchID(si.Path)
	for range maxRecoveryLineageWalk {
		info, ok := byID[id]
		if !ok || !info.Recovered {
			return id
		}
		parent := strings.TrimSpace(info.ParentID)
		if parent == "" || parent == id {
			return id
		}
		id = parent
	}
	return id
}

// addWorkspace remembers a folder without opening it. Adding and opening are
// separate acts: the sidebar lists what you work on, panes are what you drive.
func (h *Hub) addWorkspace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		badBody(w)
		return
	}
	dir, err := resolveWorkspaceDir(strings.TrimSpace(body.Path))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	rememberWorkspace(dir)
	writeJSON(w, treeWorkspace{Root: dir, Name: filepath.Base(dir), Sessions: []treeSession{}})
}

// removeWorkspace drops a folder from the sidebar. Nothing on disk is touched —
// the sessions stay where they are and the folder can be added back.
func (h *Hub) removeWorkspace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		badBody(w)
		return
	}
	dir := strings.TrimSpace(body.Path)
	if dir == "" {
		missingField(w, "path")
		return
	}
	if n := h.rootPanes(dir); n > 0 {
		busy(w, "workspace.has_open_panes", "close this workspace's panes first", map[string]any{"n": n})
		return
	}
	forgetWorkspace(dir)
	w.WriteHeader(http.StatusNoContent)
}

// removeSession deletes a conversation the sidebar lists. A session a pane is
// driving is refused rather than pulled out from under it: the pane owns the
// teardown of its own jobs, so closing it first is what makes this safe.
func (h *Hub) removeSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		badBody(w)
		return
	}
	path, err := filepath.Abs(strings.TrimSpace(body.Path))
	if err != nil || !store.IsSessionTranscriptName(filepath.Base(path)) {
		refuse(w, http.StatusBadRequest, codeSessionBadPath, "the session path could not be resolved", nil)
		return
	}
	if h.openSessions()[agent.CanonicalSessionPath(path)] != "" {
		busy(w, "session.has_open_pane", "close this session's pane first", nil)
		return
	}
	dir := filepath.Dir(path)
	root, owned := h.sessionRoot(dir)
	if !owned {
		refuse(w, http.StatusForbidden, "session.outside_workspace", "path outside a known workspace", nil)
		return
	}
	artifacts := browserArtifactsForSession(path)
	// A pane's current path is narrower than "anyone writing this file": a
	// recovery branch or a mid-rotation session is held without being one.
	// Taking the guard beats probing it, which leaves a window for a writer.
	guard, err := agent.TryAcquireSessionRemovalGuard(path)
	if err != nil {
		var held *agent.SessionLeaseError
		if errors.As(err, &held) {
			busy(w, "session.in_use", "this conversation is still being written to", nil)
			return
		}
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if err := removeSessionFiles(dir, path); err != nil {
		guard.Release()
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if err := guard.RemoveSidecarsAndRelease(); err != nil {
		// The conversation is already gone; a surviving lock file is stale
		// bookkeeping, not a failed delete.
		slog.Warn("serve: session removed, lock files survived", "path", path, "err", err)
	}
	removeBrowserArtifacts(root, artifacts)
	w.WriteHeader(http.StatusNoContent)
}

// renameSession sets the name a session shows under. Unlike removal this is
// safe on an open one — the title lives in the sidecar, not the transcript — so
// a tab can be renamed without closing the pane behind it.
func (h *Hub) renameSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path  string `json:"path"`
		Title string `json:"title"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		badBody(w)
		return
	}
	path, err := filepath.Abs(strings.TrimSpace(body.Path))
	if err != nil || !store.IsSessionTranscriptName(filepath.Base(path)) {
		refuse(w, http.StatusBadRequest, codeSessionBadPath, "the session path could not be resolved", nil)
		return
	}
	if !h.ownsSessionDir(filepath.Dir(path)) {
		refuse(w, http.StatusForbidden, "session.outside_workspace", "path outside a known workspace", nil)
		return
	}
	if err := agent.RenameSession(path, body.Title); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ownsSessionDir reports whether dir is the session directory of a workspace
// this hub lists, which is the boundary a delete may not reach past.
func (h *Hub) ownsSessionDir(dir string) bool {
	_, ok := h.sessionRoot(dir)
	return ok
}

func (h *Hub) sessionRoot(dir string) (string, bool) {
	for _, ref := range h.roots() {
		if known, err := filepath.Abs(SessionDirFor(ref.dir)); err == nil && known == dir {
			return ref.dir, true
		}
	}
	return "", false
}

func browserArtifactsForSession(path string) []string {
	session, err := agent.LoadSession(path)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, message := range session.Snapshot() {
		artifact := filepath.Clean(strings.TrimSpace(message.ImageArtifactPath))
		if artifact == "." || seen[artifact] || !strings.HasPrefix(filepath.Base(artifact), "browser-screenshot-") {
			continue
		}
		seen[artifact] = true
		out = append(out, artifact)
	}
	return out
}

func removeBrowserArtifacts(root string, artifacts []string) {
	attachments := filepath.Join(root, ".reasonix", "attachments")
	for _, artifact := range artifacts {
		path := artifact
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		rel, err := filepath.Rel(attachments, path)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			slog.Warn("serve: browser screenshot survived session removal", "path", path, "err", err)
		}
	}
}

// rootRef is one sidebar folder and whether the user ever chose it.
type rootRef struct {
	dir        string
	remembered bool
}

// roots returns the sidebar's folders: everything remembered, plus whatever a
// pane is driving, so an open workspace can never be missing from the tree.
func (h *Hub) roots() []rootRef {
	saved := map[string]bool{}
	for _, dir := range Workspaces() {
		if dir = strings.TrimSpace(dir); dir != "" {
			saved[dir] = true
		}
	}
	seen := map[string]bool{}
	var out []rootRef
	add := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" || seen[dir] {
			return
		}
		seen[dir] = true
		out = append(out, rootRef{dir: dir, remembered: saved[dir]})
	}
	for _, dir := range Workspaces() {
		add(dir)
	}
	// A runtime can exist for the launch directory before the user has chosen
	// to remember it. Append those only after the persisted recent-first list;
	// otherwise runtime creation order resets the sidebar on every launch.
	for _, rt := range h.Runtimes() {
		add(rt.Server.Controller().WorkspaceRoot())
	}
	return out
}

// openSessions maps canonical session paths to the runtime driving them.
func (h *Hub) openSessions() map[string]string {
	out := map[string]string{}
	for _, rt := range h.Runtimes() {
		if path := agent.CanonicalSessionPath(rt.Server.Controller().SessionPath()); path != "" {
			out[path] = rt.ID
		}
	}
	return out
}

func (h *Hub) rootPanes(root string) int {
	n := 0
	for _, rt := range h.Runtimes() {
		if rt.Server.Controller().WorkspaceRoot() == root {
			n++
		}
	}
	return n
}

// titleCacheFor keeps one reader per project directory. Titles are file-name
// keyed and unique only within a project, so the caches must not be shared.
func (h *Hub) titleCacheFor(dir string) *titleCache {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.titles == nil {
		h.titles = map[string]*titleCache{}
	}
	if c := h.titles[dir]; c != nil {
		return c
	}
	c := newTitleCache(dir)
	h.titles[dir] = c
	return c
}

// workspaceRootForSession recovers which folder a transcript belongs to from
// its own sidecar, for an open request that names a session but no root.
func workspaceRootForSession(path string) string {
	meta, ok, err := agent.LoadBranchMeta(strings.TrimSpace(path))
	if err != nil || !ok {
		return ""
	}
	return strings.TrimSpace(meta.WorkspaceRoot)
}
