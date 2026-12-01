package builtin

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"reasonix/internal/browser"
)

const (
	browserIndexPreviewLines = 80
	browserIndexMaxLines     = 300
	browserIndexMaxBytes     = 32 * 1024
)

type browserSnapshotArchive struct {
	mu      sync.Mutex
	next    uint64
	workDir string
	scope   string
}

type browserSnapshotArtifact struct {
	SnapshotID    string `json:"snapshot_id"`
	Tab           string `json:"tab"`
	Context       string `json:"context"`
	Title         string `json:"title"`
	URL           string `json:"url"`
	FullPath      string `json:"full_path"`
	IndexPath     string `json:"index_path"`
	FullLines     int    `json:"full_lines"`
	FullBytes     int    `json:"full_bytes"`
	IndexLines    int    `json:"index_lines"`
	PreviewLines  int    `json:"preview_lines"`
	IndexComplete bool   `json:"index_complete"`
}

func newBrowserSnapshotArchive(workDir, scope string) *browserSnapshotArchive {
	return &browserSnapshotArchive{workDir: workDir, scope: scope}
}

func (a *browserSnapshotArchive) render(snap browser.Snapshot) (string, error) {
	if a == nil {
		return renderSnapshot(snap, 0, browserIndexPreviewLines), nil
	}
	a.mu.Lock()
	a.next++
	id := fmt.Sprintf("s%d", a.next)
	a.mu.Unlock()

	fullLines := numberedSnapshotLines(snap.Lines)
	full := []byte(strings.Join(fullLines, "\n") + "\n")
	indexLines := buildSnapshotIndex(snap.Lines)
	index := []byte(strings.Join(indexLines, "\n") + "\n")

	scopeSum := sha256.Sum256([]byte(a.scope))
	contentSum := sha256.Sum256(full)
	base := fmt.Sprintf("browser-snapshot-%x-%s-%x", scopeSum[:6], id, contentSum[:8])
	fullPath, err := archiveBrowserText(a.workDir, base+".full.txt", full)
	if err != nil {
		return "", err
	}
	indexPath, err := archiveBrowserText(a.workDir, base+".index.txt", index)
	if err != nil {
		return "", err
	}
	previewCount := min(len(indexLines), browserIndexPreviewLines)
	meta := browserSnapshotArtifact{
		SnapshotID: id, Tab: snap.Tab.ID, Context: snap.Tab.Context, Title: snap.Tab.Title, URL: snap.Tab.URL,
		FullPath: fullPath, IndexPath: indexPath, FullLines: len(snap.Lines), FullBytes: len(full),
		IndexLines: len(indexLines), PreviewLines: previewCount, IndexComplete: len(indexLines) == len(snap.Lines),
	}
	rawMeta, err := json.Marshal(meta)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	out.Write(rawMeta)
	out.WriteString("\n--- INDEX PREVIEW ---\n")
	if previewCount == 0 {
		out.WriteString("The page shows nothing.\n")
	} else {
		out.WriteString(strings.Join(indexLines[:previewCount], "\n"))
		out.WriteByte('\n')
	}
	if len(indexLines) > previewCount {
		fmt.Fprintf(&out, "... %d more index line(s) in %s; complete snapshot in %s\n", len(indexLines)-previewCount, indexPath, fullPath)
	}
	return out.String(), nil
}

func numberedSnapshotLines(lines []string) []string {
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		out = append(out, fmt.Sprintf("%d: %s", i+1, strings.TrimRight(line, " ")))
	}
	return out
}

func buildSnapshotIndex(lines []string) []string {
	if len(lines) == 0 {
		return nil
	}
	wanted := make(map[int]bool, min(len(lines), browserIndexMaxLines))
	add := func(i int) {
		if i >= 0 && i < len(lines) {
			wanted[i] = true
		}
	}
	for i := 0; i < min(24, len(lines)); i++ {
		add(i)
	}
	for i := max(0, len(lines)-12); i < len(lines); i++ {
		add(i)
	}
	for i, line := range lines {
		lower := strings.ToLower(line)
		if strings.Contains(line, "[e") || strings.Contains(lower, "heading") || strings.Contains(lower, "alert") || strings.Contains(lower, "dialog") || strings.Contains(lower, "button") || strings.Contains(lower, "link") || strings.Contains(lower, "textbox") || strings.Contains(lower, "checkbox") || strings.Contains(lower, "combobox") {
			add(i)
		}
	}
	// Evenly sample whatever remains, so long pages retain representative text
	// instead of an index made only from controls near the top.
	remaining := browserIndexMaxLines - len(wanted)
	if remaining > 0 && len(wanted) < len(lines) {
		step := float64(len(lines)) / float64(remaining)
		for cursor := 0.0; len(wanted) < browserIndexMaxLines && int(cursor) < len(lines); cursor += step {
			add(int(cursor))
		}
	}
	positions := make([]int, 0, len(wanted))
	for i := range wanted {
		positions = append(positions, i)
	}
	sort.Ints(positions)
	if len(positions) > browserIndexMaxLines {
		positions = positions[:browserIndexMaxLines]
	}
	out := make([]string, 0, len(positions))
	used := 0
	for _, i := range positions {
		line := fmt.Sprintf("%d: %s", i+1, strings.TrimRight(lines[i], " "))
		if len(out) > 0 && used+len(line)+1 > browserIndexMaxBytes {
			break
		}
		out = append(out, line)
		used += len(line) + 1
	}
	return out
}

func archiveBrowserText(workDir, name string, data []byte) (string, error) {
	root, err := filepath.Abs(workDir)
	if err != nil {
		return "", err
	}
	attachments := filepath.Join(root, ".reasonix", "attachments")
	for _, dir := range []string{filepath.Join(root, ".reasonix"), attachments} {
		info, statErr := os.Lstat(dir)
		if os.IsNotExist(statErr) {
			if err := os.Mkdir(dir, 0o755); err != nil && !os.IsExist(err) {
				return "", err
			}
			info, statErr = os.Lstat(dir)
		}
		if statErr != nil {
			return "", statErr
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return "", fmt.Errorf("%s is not a real directory", dir)
		}
	}
	abs := filepath.Join(attachments, name)
	f, err := os.OpenFile(abs, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if os.IsExist(err) {
		info, statErr := os.Lstat(abs)
		if statErr != nil || !info.Mode().IsRegular() {
			return "", fmt.Errorf("existing browser artifact is not a regular file")
		}
		held, readErr := os.ReadFile(abs)
		if readErr != nil || !bytes.Equal(held, data) {
			return "", fmt.Errorf("existing browser artifact does not match captured page")
		}
		return filepath.Join(".reasonix", "attachments", name), nil
	}
	if err != nil {
		return "", err
	}
	written := false
	defer func() {
		_ = f.Close()
		if !written {
			_ = os.Remove(abs)
		}
	}()
	if _, err := f.Write(data); err != nil {
		return "", err
	}
	if err := f.Sync(); err != nil {
		return "", err
	}
	written = true
	return filepath.Join(".reasonix", "attachments", name), nil
}
