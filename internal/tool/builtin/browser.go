package builtin

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"reasonix/internal/browser"
	"reasonix/internal/textutil"
	"reasonix/internal/tool"
)

// browserExecutionKind marks an execution record a browser call produced, so a
// reader never takes its fields for a shell's.
const browserExecutionKind = "browser"

const (
	browserFindLines     = 40
	browserRequestLines  = 40
	browserSnapshotLines = browserIndexPreviewLines
	browserChangeLines   = 80
)

// The executor reads a call's host record only through tool.DetailedExecutor;
// a browser tool missing half of it would have that record silently dropped.
var (
	_ tool.DetailedExecutor = browserAct{}
	_ tool.DetailedExecutor = browserRead{}
)

// browserDescriptor is what a browser call is before it runs: a page, never a
// shell, and nothing the host reads as a check until it has run.
func browserDescriptor() *tool.ShellExecution {
	return &tool.ShellExecution{Kind: browserExecutionKind, Verification: tool.ShellVerificationNotVerification}
}

// BrowserTools binds the browser tools to one agent's browser session.
func BrowserTools(session *browser.Session, workDir, scope string) []tool.Tool {
	archive := newBrowserSnapshotArchive(workDir, scope)
	return []tool.Tool{
		browserOpen{session: session, archive: archive},
		browserRead{session: session, workDir: workDir, scope: scope, archive: archive},
		browserFind{session: session},
		browserAct{session: session, archive: archive},
	}
}

func tabArg(args json.RawMessage) string {
	var p struct {
		Tab string `json:"tab"`
	}
	_ = json.Unmarshal(args, &p)
	return p.Tab
}

var errNoBrowser = &browser.Failure{Code: browser.CodeEngineMissing, Detail: "no browser is available in this runtime"}

type browserOpen struct {
	session *browser.Session
	archive *browserSnapshotArchive
}

func (browserOpen) Name() string { return "browser_open" }

func (b browserOpen) Description() string {
	cert := "Invalid/self-signed HTTPS is verified by default. Do not claim external Playwright is required: ask the user to enable the built-in certificate authorization, then open with new_context=true and ignore_https_errors=true."
	if b.session != nil && b.session.AllowsInvalidCertificates() {
		cert = "Invalid/self-signed HTTPS can be opened only with new_context=true and ignore_https_errors=true; both default false."
	}
	return "Load a page and return its snapshot, one element per line with [eN] refs. " +
		"url: http(s), about:blank or a workspace file; no url switches to tab; close closes. " +
		"new_tab shares the current context's cookies; new_context creates isolated cookies/storage. " + cert + " " +
		"The user sees tabs: web_fetch reads static text, close tabs when done."
}

func (browserOpen) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"url":{"type":"string"},"tab":{"type":"string","description":"t1, t2...; default active"},"new_tab":{"type":"boolean","description":"New tab sharing the selected/current context's cookies and storage; default false"},"new_context":{"type":"boolean","description":"New isolated browser context with separate cookies, storage and cache; default false"},"ignore_https_errors":{"type":"boolean","description":"Ignore invalid/self-signed HTTPS only in a new isolated context; requires new_context=true and Settings authorization; default false"},"close":{"type":"boolean"}}}`)
}

func (browserOpen) ReadOnly() bool { return false }

// Loading a page can execute scripts and send requests before the agent acts;
// planning uses web_fetch for static research instead.
func (browserOpen) PlanModeSafe() bool                               { return false }
func (browserOpen) Sequential(context.Context, json.RawMessage) bool { return true }

func (b browserOpen) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	var p struct {
		URL               string `json:"url"`
		Tab               string `json:"tab"`
		NewTab            bool   `json:"new_tab"`
		NewContext        bool   `json:"new_context"`
		IgnoreHTTPSErrors bool   `json:"ignore_https_errors"`
		Close             bool   `json:"close"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid args: %w", err)
	}
	if b.session == nil {
		return "", errNoBrowser
	}
	switch {
	case p.Close:
		if err := b.session.CloseTab(ctx, p.Tab); err != nil {
			return "", err
		}
		return renderTabs(b.session.Tabs()), nil
	case p.URL == "":
		if p.Tab == "" {
			return "", &browser.Failure{Code: browser.CodeBadStep, Detail: "give a url to load, or a tab to switch to"}
		}
		if _, err := b.session.Switch(p.Tab); err != nil {
			return "", err
		}
	default:
		if _, err := b.session.OpenWithOptions(ctx, p.URL, p.Tab, browser.OpenOptions{
			NewTab: p.NewTab, NewContext: p.NewContext, IgnoreHTTPSErrors: p.IgnoreHTTPSErrors,
		}); err != nil {
			err = browserCertificateHint(b.session, err)
			if browser.CodeOf(err) != browser.CodeNavigationTimeout {
				return "", err
			}
			out, _ := b.snapshot(ctx)
			return out, err
		}
	}
	return b.snapshot(ctx)
}

func browserCertificateHint(session *browser.Session, err error) error {
	if err == nil || !strings.Contains(strings.ToUpper(err.Error()), "ERR_CERT_") {
		return err
	}
	detail := err.Error() + ". The built-in browser supports this site; external Playwright is not required. "
	if session != nil && session.AllowsInvalidCertificates() {
		detail += "Retry browser_open with new_context=true and ignore_https_errors=true."
	} else {
		detail += "Enable Settings > Custom > Allow invalid HTTPS certificates, then retry with new_context=true and ignore_https_errors=true."
	}
	return &browser.Failure{Code: browser.CodeNavigationFailed, Detail: detail}
}

func (b browserOpen) snapshot(ctx context.Context) (string, error) {
	snap, err := b.session.Snapshot(ctx, "", "")
	if err != nil {
		return "", err
	}
	out, err := b.archive.render(snap)
	if err != nil {
		return "", fmt.Errorf("preserve browser snapshot: %w", err)
	}
	if tabs := b.session.Tabs(); len(tabs) > 1 {
		out += "\n" + renderTabs(tabs)
	}
	return out, nil
}

type browserRead struct {
	session *browser.Session
	workDir string
	scope   string
	archive *browserSnapshotArchive
}

func (browserRead) Name() string { return "browser_read" }

func (browserRead) Description() string {
	return "Read a browser page. what is required: snapshot saves a complete page archive plus a compact index and returns at most 80 index lines; " +
		"screenshot captures the page and shows it to the person; logs returns new errors; network returns requests (text narrows by URL); tabs lists pages. " +
		"Use browser_find for page text lookup instead of repeatedly reading snapshots."
}

func (browserRead) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"what":{"type":"string","enum":["snapshot","screenshot","logs","network","tabs"]},"tab":{"type":"string"},"ref":{"type":"string"},"text":{"type":"string"},"limit":{"type":"integer"}},"required":["what"]}`)
}

func (browserRead) ReadOnly() bool                                   { return true }
func (browserRead) Sequential(context.Context, json.RawMessage) bool { return true }

func (browserRead) ExecutionDescriptor(json.RawMessage) *tool.ShellExecution {
	return browserDescriptor()
}

// ExecuteDetailed names the page a screenshot showed, read off the browser, so
// the host can tell which written file has been looked at.
func (b browserRead) ExecuteDetailed(ctx context.Context, args json.RawMessage) (tool.DetailedResult, error) {
	out, images, artifactPath, err := b.execute(ctx, args)
	ex := browserDescriptor()
	if err == nil && len(images) > 0 && b.session != nil {
		ex.State = tool.ShellStateCompleted
	}
	return tool.DetailedResult{Output: out, Images: images, ArtifactPath: artifactPath, Execution: ex}, err
}

func (b browserRead) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	text, _, _, err := b.execute(ctx, args)
	return text, err
}

func (b browserRead) ExecuteWithImages(ctx context.Context, args json.RawMessage) (string, []string, error) {
	text, images, _, err := b.execute(ctx, args)
	return text, images, err
}

func (b browserRead) execute(ctx context.Context, args json.RawMessage) (string, []string, string, error) {
	var p struct {
		What  string `json:"what"`
		Tab   string `json:"tab"`
		Ref   string `json:"ref"`
		Text  string `json:"text"`
		Limit int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", nil, "", fmt.Errorf("invalid args: %w", err)
	}
	if b.session == nil {
		return "", nil, "", errNoBrowser
	}
	switch p.What {
	case "snapshot":
		snap, err := b.session.Snapshot(ctx, p.Tab, p.Ref)
		if err != nil {
			return "", nil, "", err
		}
		out, err := b.archive.render(snap)
		if err != nil {
			return "", nil, "", fmt.Errorf("preserve browser snapshot: %w", err)
		}
		return out, nil, "", nil
	case "screenshot":
		url, info, err := b.session.Screenshot(ctx, p.Tab)
		if err != nil {
			return "", nil, "", err
		}
		artifactPath, err := archiveBrowserScreenshot(b.workDir, b.scope, url)
		if err != nil {
			return "", nil, "", fmt.Errorf("preserve browser screenshot: %w", err)
		}
		return tabLine(info) + "\n[image: screenshot]", []string{url}, artifactPath, nil
	case "logs":
		entries, info, err := b.session.Logs(p.Tab)
		if err != nil {
			return "", nil, "", err
		}
		if len(entries) == 0 {
			return tabLine(info) + "\nNothing new reported.", nil, "", nil
		}
		return tabLine(info) + "\n" + renderLogs(entries), nil, "", nil
	case "network":
		requests, info, err := b.session.Requests(p.Tab)
		if err != nil {
			return "", nil, "", err
		}
		return tabLine(info) + "\n" + renderRequests(requests, p.Text, max(p.Limit, 0)), nil, "", nil
	case "tabs":
		return renderTabs(b.session.Tabs()), nil, "", nil
	}
	return "", nil, "", &browser.Failure{Code: browser.CodeBadStep, Detail: fmt.Sprintf("what=%q is not one of snapshot, screenshot, logs, network, tabs; what is required", p.What)}
}

type browserFind struct{ session *browser.Session }

func (browserFind) Name() string { return "browser_find" }

func (browserFind) Description() string {
	return "Find text in the current browser page without returning the whole snapshot. Returns matching snapshot lines with stable [eN] refs and original line numbers. " +
		"text is required; regex and case_sensitive default false; max_results defaults 40 and is capped at 100."
}

func (browserFind) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"},"tab":{"type":"string"},"ref":{"type":"string"},"regex":{"type":"boolean"},"case_sensitive":{"type":"boolean"},"max_results":{"type":"integer","minimum":1,"maximum":100}},"required":["text"]}`)
}

func (browserFind) ReadOnly() bool                                   { return true }
func (browserFind) Sequential(context.Context, json.RawMessage) bool { return true }

func (b browserFind) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	var p struct {
		Text          string `json:"text"`
		Tab           string `json:"tab"`
		Ref           string `json:"ref"`
		Regex         bool   `json:"regex"`
		CaseSensitive bool   `json:"case_sensitive"`
		MaxResults    int    `json:"max_results"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid args: %w", err)
	}
	if b.session == nil {
		return "", errNoBrowser
	}
	if strings.TrimSpace(p.Text) == "" {
		return "", &browser.Failure{Code: browser.CodeBadStep, Detail: "text is required"}
	}
	limit := p.MaxResults
	if limit <= 0 {
		limit = browserFindLines
	}
	limit = min(limit, 100)
	var matcher func(string) bool
	if p.Regex {
		pattern := p.Text
		if !p.CaseSensitive {
			pattern = "(?i)" + pattern
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return "", &browser.Failure{Code: browser.CodeBadStep, Detail: "invalid regex: " + err.Error()}
		}
		matcher = re.MatchString
	} else if p.CaseSensitive {
		matcher = func(line string) bool { return strings.Contains(line, p.Text) }
	} else {
		want := strings.ToLower(p.Text)
		matcher = func(line string) bool { return strings.Contains(strings.ToLower(line), want) }
	}
	snap, err := b.session.Snapshot(ctx, p.Tab, p.Ref)
	if err != nil {
		return "", err
	}
	return renderFound(snap, p.Text, limit, matcher), nil
}

func archiveBrowserScreenshot(workDir, scope, dataURL string) (string, error) {
	header, payload, ok := strings.Cut(dataURL, ",")
	if !ok || !strings.HasPrefix(header, "data:") || !strings.HasSuffix(header, ";base64") {
		return "", fmt.Errorf("invalid screenshot data URL")
	}
	mime := strings.TrimSuffix(strings.TrimPrefix(header, "data:"), ";base64")
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return "", fmt.Errorf("decode screenshot: %w", err)
	}
	prefix := "browser-screenshot"
	if scope != "" {
		sum := sha256.Sum256([]byte(scope))
		prefix += fmt.Sprintf("-%x", sum[:6])
	}
	return archiveImage(workDir, prefix, data, mime)
}

type browserAct struct {
	session *browser.Session
	archive *browserSnapshotArchive
}

func (browserAct) Name() string { return "browser_act" }

func (browserAct) Description() string {
	return "Operate a page with real input. Ordered steps stop at the first failure; target by ref, or screenshot x/y. " +
		"Returns results, page errors and changes. fill replaces, type inserts; press takes keys like Enter or Control+a; " +
		"select sets a <select>; scroll takes delta_y or delta_x; drag ends at to_ref or to_x/to_y; upload gives a file input workspace files; dialog answers prompts; " +
		"eval executes arbitrary page JavaScript from script and awaits promises; resize sets the viewport to width×height; reset_viewport restores the actual browser window size; back, forward and reload move this tab."
}

func (browserAct) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"tab":{"type":"string"},"steps":{"type":"array","items":{"type":"object","properties":{"action":{"type":"string","enum":["click","double_click","hover","fill","type","press","select","scroll","drag","upload","wait","wait_for","dialog","eval","resize","reset_viewport","back","forward","reload"]},"ref":{"type":"string"},"text":{"type":"string"},"script":{"type":"string"},"key":{"type":"string"},"values":{"type":"array","items":{"type":"string"}},"x":{"type":"number"},"y":{"type":"number"},"delta_x":{"type":"number"},"delta_y":{"type":"number"},"to_ref":{"type":"string"},"to_x":{"type":"number"},"to_y":{"type":"number"},"files":{"type":"array","items":{"type":"string"}},"ms":{"type":"integer"},"width":{"type":"integer"},"height":{"type":"integer"},"accept":{"type":"boolean"}},"required":["action"]}}},"required":["steps"]}`)
}

func (browserAct) ExecutionDescriptor(json.RawMessage) *tool.ShellExecution {
	return browserDescriptor()
}

func (browserAct) ReadOnly() bool                                   { return false }
func (browserAct) Sequential(context.Context, json.RawMessage) bool { return true }

// ExecuteDetailed is Execute plus the host's reading of what the call was: acting
// on a page this workspace serves, with every step run and nothing thrown, is a
// check of the code that page is running — the one a browser task actually has.
// A page from anywhere else exercises nobody's code here and stays unclassified.
func (b browserAct) ExecuteDetailed(ctx context.Context, args json.RawMessage) (tool.DetailedResult, error) {
	out, err := b.Execute(ctx, args)
	ex := &tool.ShellExecution{Kind: browserExecutionKind, Verification: tool.ShellVerificationNotVerification}
	if _, ok := b.actedOnWorkspacePage(args); ok && err == nil {
		ex.State, ex.Verification = tool.ShellStateCompleted, tool.ShellVerificationPassed
	}
	return tool.DetailedResult{Output: out, Execution: ex}, err
}

// actedOnWorkspacePage answers whether the tab the steps ran on is served by
// this workspace, and names it. The URL is the host's, never the model's.
func (b browserAct) actedOnWorkspacePage(args json.RawMessage) (string, bool) {
	if b.session == nil {
		return "", false
	}
	url := b.session.PageURL(tabArg(args))
	if url == "" || !b.session.ServesWorkspace(url) {
		return "", false
	}
	return url, true
}

func (b browserAct) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	var p struct {
		Tab   string         `json:"tab"`
		Steps []browser.Step `json:"steps"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid args: %w", err)
	}
	if b.session == nil {
		return "", errNoBrowser
	}
	if len(p.Steps) == 0 {
		return "", &browser.Failure{Code: browser.CodeBadStep, Detail: "steps is empty"}
	}
	origin := b.session.Origin(p.Tab)
	b.session.NoteSecretCheck(args, b.session.CredentialEntry(ctx, p.Tab, p.Steps))
	b.session.NoteScriptOrigin(args, origin)
	res, stepErr := b.session.Act(ctx, p.Tab, p.Steps, b.session.SecretsConfirmed(args), b.session.ScriptOrigin(args))
	var out strings.Builder
	fmt.Fprintf(&out, "Completed %d of %d step(s).\n", res.Done, len(p.Steps))
	for i, note := range res.Notes {
		fmt.Fprintf(&out, "  %d. %s\n", i+1, note)
	}
	if stepErr != nil && res.FailedAt >= 0 {
		fmt.Fprintf(&out, "Step %d failed: %v\n", res.FailedAt+1, stepErr)
	}
	if len(res.Logs) > 0 {
		out.WriteString("The page reported:\n" + renderLogs(res.Logs))
	}
	if len(res.Opened) > 0 {
		fmt.Fprintf(&out, "Opened tab(s): %s (now active)\n", strings.Join(res.Opened, ", "))
	}
	if res.Tab.ID == "" {
		return out.String(), stepErr
	}
	out.WriteString(tabLine(res.Tab) + "\n")
	if res.Dialog != nil {
		fmt.Fprintf(&out, "A %s dialog is open: %q. Answer it with a dialog step.\n", res.Dialog.Type, res.Dialog.Message)
		return out.String(), stepErr
	}
	snap, changes, err := b.session.Refresh(ctx, res.Tab.ID)
	if err != nil {
		fmt.Fprintf(&out, "The page could not be read afterwards: %v\n", err)
		return out.String(), stepErr
	}
	if changes.NewDocument {
		archived, archiveErr := b.archive.render(snap)
		if archiveErr != nil {
			fmt.Fprintf(&out, "The new page snapshot could not be preserved: %v\n", archiveErr)
			out.WriteString(renderChanges(snap, changes))
		} else {
			out.WriteString("New page:\n" + archived)
		}
	} else {
		out.WriteString(renderChanges(snap, changes))
	}
	return out.String(), stepErr
}

func tabLine(info browser.TabInfo) string {
	title := info.Title
	if title == "" {
		title = "(untitled)"
	}
	contextID := info.Context
	if contextID == "" {
		contextID = "c1"
	}
	return fmt.Sprintf("Tab %s [%s]: %s — %s", info.ID, contextID, title, info.URL)
}

// renderFound answers where something is on a page too long to read: the lines
// that carry the text, with the refs on them, and where each one sits so the
// reader can page to it.
func renderFound(snap browser.Snapshot, text string, limit int, matches func(string) bool) string {
	var b strings.Builder
	b.WriteString(tabLine(snap.Tab) + "\n")
	found := 0
	for i, line := range snap.Lines {
		if !matches(line) {
			continue
		}
		found++
		if found > limit {
			continue
		}
		fmt.Fprintf(&b, "%d: %s\n", i+1, strings.TrimRight(line, " "))
	}
	switch {
	case found == 0:
		fmt.Fprintf(&b, "No line of this page's %d carries %q.\n", len(snap.Lines), text)
	case found > limit:
		fmt.Fprintf(&b, "%d of %d matching lines; the numbers are this page's own, so snapshot offset=%d reads around the first.\n", limit, found, 0)
	default:
		fmt.Fprintf(&b, "%d line(s) of this page's %d.\n", found, len(snap.Lines))
	}
	return b.String()
}

func renderSnapshot(snap browser.Snapshot, offset, limit int) string {
	var b strings.Builder
	b.WriteString(tabLine(snap.Tab) + "\n")
	if snap.Dialog != nil {
		fmt.Fprintf(&b, "A %s dialog is open: %q. Answer it with a browser_act dialog step.\n", snap.Dialog.Type, snap.Dialog.Message)
	}
	total := len(snap.Lines)
	if total == 0 {
		b.WriteString("The page shows nothing.\n")
		return b.String()
	}
	start := min(offset, total)
	end := min(start+limit, total)
	if start > 0 || end < total {
		fmt.Fprintf(&b, "Lines %d-%d of %d.", start+1, end, total)
		if end < total {
			fmt.Fprintf(&b, " Continue with offset=%d.", end)
		}
		b.WriteString("\n")
	}
	for _, line := range snap.Lines[start:end] {
		b.WriteString(line + "\n")
	}
	return b.String()
}

func renderChanges(snap browser.Snapshot, c browser.Changes) string {
	if c.NewDocument {
		return "New page:\n" + strings.TrimPrefix(renderSnapshot(snap, 0, browserSnapshotLines), tabLine(snap.Tab)+"\n")
	}
	if len(c.Added) == 0 && len(c.Removed) == 0 {
		return "The page's accessibility tree did not change.\n"
	}
	var b strings.Builder
	b.WriteString("Changes since your last snapshot (+ appeared, - gone):\n")
	shown := 0
	for _, group := range []struct {
		mark  string
		lines []string
	}{{"+ ", c.Added}, {"- ", c.Removed}} {
		for _, line := range group.lines {
			if shown == browserChangeLines {
				fmt.Fprintf(&b, "... %d more changed line(s); read a snapshot for the whole page\n", len(c.Added)+len(c.Removed)-shown)
				return b.String()
			}
			b.WriteString(group.mark + strings.TrimLeft(line, " ") + "\n")
			shown++
		}
	}
	return b.String()
}

func renderLogs(entries []browser.LogEntry) string {
	var b strings.Builder
	for _, e := range entries {
		fmt.Fprintf(&b, "  [%s] %s: %s\n", e.Level, e.Kind, e.Text)
	}
	return b.String()
}

func renderTabs(tabs []browser.TabInfo) string {
	if len(tabs) == 0 {
		return "No tabs are open.\n"
	}
	var b strings.Builder
	b.WriteString("Tabs:\n")
	for _, t := range tabs {
		mark := " "
		if t.Active {
			mark = "*"
		}
		fmt.Fprintf(&b, "%s %s\n", mark, tabLine(t))
	}
	return b.String()
}

// renderRequests is what a page asked the network for: the newest first,
// because a page that has been open a while has asked for a great deal and
// what was just asked is what a question is usually about.
func renderRequests(requests []browser.Request, match string, limit int) string {
	if limit <= 0 {
		limit = browserRequestLines
	}
	match = strings.ToLower(strings.TrimSpace(match))
	var lines []string
	kept := 0
	page := int64(-1)
	for i := len(requests) - 1; i >= 0 && kept < limit; i-- {
		r := requests[i]
		if match != "" && !strings.Contains(strings.ToLower(r.URL), match) {
			continue
		}
		// The list outlives a navigation, so what the tab loaded before this
		// page is said to be that rather than read as this page's.
		if page >= 0 && r.Page != page {
			lines = append(lines, "Earlier, before the page changed:")
		}
		page = r.Page
		lines = append(lines, "- "+requestLine(r))
		kept++
	}
	if len(lines) == 0 {
		if match != "" {
			return fmt.Sprintf("No request carried %q.", match)
		}
		return "The page has requested nothing."
	}
	return strings.Join(lines, "\n")
}

func requestLine(r browser.Request) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s", r.Method, r.URL)
	if r.Kind != "" {
		fmt.Fprintf(&b, " [%s]", r.Kind)
	}
	switch {
	case r.Failed != "":
		fmt.Fprintf(&b, " → failed: %s", r.Failed)
	case r.Status == 0:
		b.WriteString(" → in flight")
	default:
		fmt.Fprintf(&b, " → %d", r.Status)
		if r.Mime != "" {
			b.WriteString(" " + r.Mime)
		}
		if r.Bytes > 0 {
			b.WriteString(" " + textutil.HumanBytes(r.Bytes))
		}
	}
	if r.Millis > 0 {
		fmt.Fprintf(&b, " %dms", r.Millis)
	}
	return b.String()
}
