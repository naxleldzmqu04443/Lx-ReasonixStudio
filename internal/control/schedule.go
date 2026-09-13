package control

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"reasonix/internal/fileutil"
	"reasonix/internal/store"
	"reasonix/internal/tool"
)

const (
	scheduleSchemaVersion = 1
	maxSchedules          = 64
	maxSchedulePrompt     = 4000
	minRecurringSeconds   = 300
	scheduleRetryDelay    = 5 * time.Second
)

type scheduleFile struct {
	SchemaVersion      int                  `json:"schemaVersion"`
	Items              []tool.ScheduleEntry `json:"items"`
	IdleWorkDurationMs int64                `json:"idleWorkDurationMs,omitempty"`
}

type scheduleActivity struct {
	foreground         bool
	idleWorkDurationMs int64
	idleWorkSince      time.Time
}

type scheduleLifecycle struct {
	enabled bool
	closed  bool
	firing  bool
}

type scheduleManager struct {
	mu        sync.Mutex
	lifecycle scheduleLifecycle
	path      string
	items     []tool.ScheduleEntry
	timer     *time.Timer
	activity  scheduleActivity
	lastErr   string
	deliver   func(string, tool.ScheduleEntry, time.Time) error
}

func newScheduleManager(enabled bool, deliver func(string, tool.ScheduleEntry, time.Time) error) *scheduleManager {
	return &scheduleManager{lifecycle: scheduleLifecycle{enabled: enabled}, deliver: deliver}
}

func (m *scheduleManager) rebind(sessionPath string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopTimerLocked()
	// Settle the old conversation before changing paths. Timer waiting is part
	// of that conversation's runtime, and must not leak into the one we load.
	m.stopIdleWorkLocked(time.Now())
	if m.path != "" && m.hasRuntimeStateLocked() {
		_ = m.saveLocked()
	}
	m.path = store.SessionScheduleState(sessionPath)
	m.items = nil
	m.activity.idleWorkDurationMs = 0
	m.activity.idleWorkSince = time.Time{}
	m.lastErr = ""
	if m.path != "" {
		if err := m.loadLocked(); err != nil {
			m.lastErr = err.Error()
		}
	}
	m.reconcileIdleWorkLocked(time.Now())
	m.armLocked(0)
}

func (m *scheduleManager) close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lifecycle.closed = true
	m.reconcileIdleWorkLocked(time.Now())
	if m.path != "" && m.hasRuntimeStateLocked() {
		_ = m.saveLocked()
	}
	m.stopTimerLocked()
}

func (m *scheduleManager) create(req tool.ScheduleCreateRequest) (tool.ScheduleEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.lifecycle.enabled {
		return tool.ScheduleEntry{}, tool.ErrScheduleDisabled
	}
	if m.path == "" {
		return tool.ScheduleEntry{}, errors.New("timer cannot be created before the conversation has a session path")
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" || len(prompt) > maxSchedulePrompt {
		return tool.ScheduleEntry{}, fmt.Errorf("timer prompt must contain 1-%d bytes", maxSchedulePrompt)
	}
	ways := 0
	if req.AfterSeconds != nil {
		ways++
	}
	if req.At != "" {
		ways++
	}
	if req.EverySeconds != nil {
		ways++
	}
	if ways != 1 {
		return tool.ScheduleEntry{}, errors.New("choose exactly one of after_seconds, at, or every_seconds")
	}
	if len(m.items) >= maxSchedules {
		return tool.ScheduleEntry{}, fmt.Errorf("timer limit reached (%d)", maxSchedules)
	}
	now := time.Now()
	entry := tool.ScheduleEntry{ID: newScheduleID(), Prompt: prompt, CreatedAt: now.UTC().Format(time.RFC3339Nano)}
	switch {
	case req.AfterSeconds != nil:
		if *req.AfterSeconds < 1 {
			return tool.ScheduleEntry{}, errors.New("after_seconds must be positive")
		}
		entry.Kind, entry.AfterSeconds = "after", *req.AfterSeconds
		entry.NextAt = now.Add(time.Duration(*req.AfterSeconds) * time.Second).UTC().Format(time.RFC3339Nano)
	case req.At != "":
		at, err := time.Parse(time.RFC3339, req.At)
		if err != nil || !at.After(now) {
			return tool.ScheduleEntry{}, errors.New("at must be a future RFC3339 time including timezone")
		}
		entry.Kind, entry.NextAt = "at", at.UTC().Format(time.RFC3339Nano)
	case req.EverySeconds != nil:
		if *req.EverySeconds < minRecurringSeconds {
			return tool.ScheduleEntry{}, fmt.Errorf("every_seconds must be at least %d", minRecurringSeconds)
		}
		entry.Kind, entry.EverySeconds = "every", *req.EverySeconds
		entry.NextAt = now.Add(time.Duration(*req.EverySeconds) * time.Second).UTC().Format(time.RFC3339Nano)
	}
	m.items = append(m.items, entry)
	m.reconcileIdleWorkLocked(now)
	if err := m.saveLocked(); err != nil {
		m.items = m.items[:len(m.items)-1]
		m.reconcileIdleWorkLocked(time.Now())
		return tool.ScheduleEntry{}, err
	}
	m.armLocked(0)
	return entry, nil
}

func (m *scheduleManager) snapshot() tool.ScheduleSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	items := append([]tool.ScheduleEntry{}, m.items...)
	sort.Slice(items, func(i, j int) bool { return items[i].NextAt < items[j].NextAt })
	return tool.ScheduleSnapshot{Enabled: m.lifecycle.enabled, Items: items, Error: m.lastErr}
}

func (m *scheduleManager) delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.items {
		if m.items[i].ID != id {
			continue
		}
		old := m.items[i]
		m.items = append(m.items[:i], m.items[i+1:]...)
		m.reconcileIdleWorkLocked(time.Now())
		if err := m.saveLocked(); err != nil {
			m.items = append(m.items, tool.ScheduleEntry{})
			copy(m.items[i+1:], m.items[i:])
			m.items[i] = old
			m.reconcileIdleWorkLocked(time.Now())
			return err
		}
		m.armLocked(0)
		return nil
	}
	return tool.ErrScheduleNotFound
}

func (m *scheduleManager) deleteAll() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old := m.items
	m.items = nil
	m.reconcileIdleWorkLocked(time.Now())
	if err := m.saveLocked(); err != nil {
		m.items = old
		m.reconcileIdleWorkLocked(time.Now())
		return err
	}
	m.stopTimerLocked()
	return nil
}

func (m *scheduleManager) loadLocked() error {
	body, err := os.ReadFile(m.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read timers: %w", err)
	}
	var state scheduleFile
	if err := json.Unmarshal(body, &state); err != nil {
		return fmt.Errorf("decode timers: %w", err)
	}
	if state.SchemaVersion != scheduleSchemaVersion {
		return fmt.Errorf("unsupported timer state version %d", state.SchemaVersion)
	}
	if len(state.Items) > maxSchedules {
		return fmt.Errorf("timer state exceeds limit %d", maxSchedules)
	}
	m.items = state.Items
	m.activity.idleWorkDurationMs = max(state.IdleWorkDurationMs, 0)
	return nil
}

func (m *scheduleManager) saveLocked() error {
	if m.path == "" {
		return errors.New("timer state has no session path")
	}
	body, err := json.MarshalIndent(scheduleFile{
		SchemaVersion:      scheduleSchemaVersion,
		Items:              m.items,
		IdleWorkDurationMs: m.idleWorkDurationLocked(time.Now()),
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode timers: %w", err)
	}
	if err := fileutil.AtomicWriteFileStrict(m.path, append(body, '\n'), 0o600); err != nil {
		return fmt.Errorf("save timers: %w", err)
	}
	return nil
}

func (m *scheduleManager) armLocked(retry time.Duration) {
	m.stopTimerLocked()
	if m.lifecycle.closed || !m.lifecycle.enabled || len(m.items) == 0 {
		return
	}
	delay := retry
	if delay <= 0 {
		next, ok := earliestSchedule(m.items)
		if !ok {
			m.lastErr = "timer state contains an invalid next trigger"
			return
		}
		delay = time.Until(next)
		if delay < 0 {
			delay = 0
		}
	}
	m.timer = time.AfterFunc(delay, m.fire)
}

func (m *scheduleManager) stopTimerLocked() {
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
}

func (m *scheduleManager) fire() {
	m.mu.Lock()
	if m.lifecycle.closed || !m.lifecycle.enabled || m.lifecycle.firing {
		m.mu.Unlock()
		return
	}
	m.lifecycle.firing = true
	now, path := time.Now(), m.path
	due := make([]tool.ScheduleEntry, 0)
	for _, entry := range m.items {
		at, err := time.Parse(time.RFC3339Nano, entry.NextAt)
		if err == nil && !at.After(now) {
			due = append(due, entry)
		}
	}
	m.mu.Unlock()

	for _, entry := range due {
		m.mu.Lock()
		current := m.currentLocked(path, entry.ID, entry.NextAt)
		m.mu.Unlock()
		if !current {
			continue
		}
		occurrence, _ := time.Parse(time.RFC3339Nano, entry.NextAt)
		if entry.Kind == "every" && entry.EverySeconds > 0 {
			period := time.Duration(entry.EverySeconds) * time.Second
			if now.After(occurrence) {
				occurrence = occurrence.Add(time.Duration(now.Sub(occurrence)/period) * period)
			}
		}
		if m.deliver == nil || m.deliver(path, entry, occurrence) != nil {
			m.finishFire(scheduleRetryDelay)
			return
		}
		m.mu.Lock()
		if m.path != path {
			m.mu.Unlock()
			continue
		}
		for i := range m.items {
			if m.items[i].ID != entry.ID {
				continue
			}
			if entry.Kind == "every" && entry.EverySeconds > 0 {
				m.items[i].NextAt = occurrence.Add(time.Duration(entry.EverySeconds) * time.Second).UTC().Format(time.RFC3339Nano)
			} else {
				m.items = append(m.items[:i], m.items[i+1:]...)
			}
			break
		}
		m.reconcileIdleWorkLocked(time.Now())
		if err := m.saveLocked(); err != nil {
			m.lastErr = err.Error()
		} else {
			m.lastErr = ""
		}
		m.mu.Unlock()
	}
	m.finishFire(0)
}

// setForegroundActive keeps timer waiting and model work from double counting.
// A timer created during a turn starts contributing only after that turn ends.
func (m *scheduleManager) setForegroundActive(active bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.activity.foreground == active {
		return
	}
	m.activity.foreground = active
	m.reconcileIdleWorkLocked(time.Now())
	if m.path != "" && m.hasRuntimeStateLocked() {
		if err := m.saveLocked(); err != nil {
			m.lastErr = err.Error()
		}
	}
}

func (m *scheduleManager) idleWorkDuration() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.idleWorkDurationLocked(time.Now())
}

func (m *scheduleManager) idleWorkDurationLocked(now time.Time) int64 {
	total := m.activity.idleWorkDurationMs
	if !m.activity.idleWorkSince.IsZero() {
		total += max(now.Sub(m.activity.idleWorkSince).Milliseconds(), 0)
	}
	return total
}

func (m *scheduleManager) reconcileIdleWorkLocked(now time.Time) {
	active := !m.lifecycle.closed && m.lifecycle.enabled && !m.activity.foreground && m.path != "" && len(m.items) > 0
	if active {
		if m.activity.idleWorkSince.IsZero() {
			m.activity.idleWorkSince = now
		}
		return
	}
	m.stopIdleWorkLocked(now)
}

func (m *scheduleManager) stopIdleWorkLocked(now time.Time) {
	if m.activity.idleWorkSince.IsZero() {
		return
	}
	m.activity.idleWorkDurationMs += max(now.Sub(m.activity.idleWorkSince).Milliseconds(), 0)
	m.activity.idleWorkSince = time.Time{}
}

func (m *scheduleManager) hasRuntimeStateLocked() bool {
	return len(m.items) > 0 || m.activity.idleWorkDurationMs > 0 || !m.activity.idleWorkSince.IsZero()
}

func (m *scheduleManager) currentLocked(path, id, nextAt string) bool {
	if m.lifecycle.closed || !m.lifecycle.enabled || m.path != path {
		return false
	}
	for _, item := range m.items {
		if item.ID == id && item.NextAt == nextAt {
			return true
		}
	}
	return false
}

func (m *scheduleManager) finishFire(retry time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lifecycle.firing = false
	m.armLocked(retry)
}

func earliestSchedule(items []tool.ScheduleEntry) (time.Time, bool) {
	var earliest time.Time
	for _, item := range items {
		at, err := time.Parse(time.RFC3339Nano, item.NextAt)
		if err != nil {
			continue
		}
		if earliest.IsZero() || at.Before(earliest) {
			earliest = at
		}
	}
	return earliest, !earliest.IsZero()
}

func newScheduleID() string {
	var raw [6]byte
	if _, err := rand.Read(raw[:]); err == nil {
		return "timer-" + hex.EncodeToString(raw[:])
	}
	return fmt.Sprintf("timer-%d", time.Now().UnixNano())
}

func (c *Controller) CreateSchedule(req tool.ScheduleCreateRequest) (tool.ScheduleEntry, error) {
	if c == nil || c.schedule == nil {
		return tool.ScheduleEntry{}, tool.ErrScheduleDisabled
	}
	c.schedule.setForegroundActive(c.Running())
	return c.schedule.create(req)
}
func (c *Controller) ScheduleSnapshot() tool.ScheduleSnapshot {
	if c == nil || c.schedule == nil {
		return tool.ScheduleSnapshot{Enabled: false, Items: []tool.ScheduleEntry{}}
	}
	return c.schedule.snapshot()
}
func (c *Controller) DeleteSchedule(id string) error {
	if c == nil || c.schedule == nil {
		return tool.ErrScheduleDisabled
	}
	return c.schedule.delete(strings.TrimSpace(id))
}
func (c *Controller) DeleteAllSchedules() error {
	if c == nil || c.schedule == nil {
		return tool.ErrScheduleDisabled
	}
	return c.schedule.deleteAll()
}

func (c *Controller) rebindSchedule(path string) {
	if c.schedule != nil {
		c.schedule.rebind(path)
	}
}

func (c *Controller) deliverSchedule(sidecarPath string, entry tool.ScheduleEntry, occurrence time.Time) error {
	c.snapshotMu.Lock()
	defer c.snapshotMu.Unlock()
	if store.SessionScheduleState(c.SessionPath()) != sidecarPath {
		return errors.New("timer conversation changed before delivery")
	}
	stamp := occurrence.UTC().Format(time.RFC3339Nano)
	display := "⏰ 定时提醒：" + entry.Prompt
	submit := fmt.Sprintf("<scheduled-reminder id=%q scheduled_at=%q>\nA reminder created earlier is due now. Notify the user clearly: %s\n</scheduled-reminder>", entry.ID, stamp, entry.Prompt)
	_, err := c.TryEnqueueFollowup(InboxRequest{Display: display, Raw: submit, Submit: submit, Source: "schedule", Idempotency: "schedule:" + entry.ID + ":" + stamp, Extra: map[string]string{"schedule_id": entry.ID, "scheduled_at": stamp}})
	return err
}
