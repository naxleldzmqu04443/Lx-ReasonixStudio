package control

import (
	"context"

	"reasonix/internal/agent"
	"reasonix/internal/billing"
	"reasonix/internal/checkpoint"
	"reasonix/internal/command"
	"reasonix/internal/config"
	"reasonix/internal/event"
	"reasonix/internal/evidence"
	"reasonix/internal/hook"
	"reasonix/internal/jobs"
	"reasonix/internal/memory"
	"reasonix/internal/plugin"
	"reasonix/internal/provider"
	"reasonix/internal/skill"
	"reasonix/internal/tool"
)

// This file defines the driving port: the typed, segregated interface surface
// that frontends (cli, bot, acp, serve) consume instead of coupling to the
// concrete *Controller and its whole method surface. Each depends on the
// sub-ports it actually drives, so the bot never sees checkpoint or memory
// methods; port_segregation_test keeps that true.
//
// The sub-ports are also the intended decomposition boundary for Controller
// itself: the port comes first and gives the later collaborator splits a spec to
// follow. *Controller implements every sub-port (asserted below). The full
// SessionAPI composition will accrete here as the remaining frontends migrate.

// Lifecycle covers a session's identity and lifecycle: minting, resuming,
// clearing, and locating the active session.
type Lifecycle interface {
	NewSession() error
	ClearSession() error
	Resume(s *agent.Session, path string) error
	SetSessionPath(p string)
	SessionPath() string
	SessionDir() string
	Label() string
	ModelRef() string
	WorkspaceRoot() string
	Close()
}

// TurnControl covers driving a model turn and observing its run state: the
// various submit/run entry points, cancellation, steering, and status reads.
type TurnControl interface {
	// One way in per shape of turn: the dropped-argument variants stay on
	// *Controller for tests. All of them now take display before input — they
	// are pairs of strings, and the odd one out was a swap no compiler catches.
	SubmitDisplay(display, input string)
	SubmitDeliveryRecovery(display, input string)
	SubmitInvocationDisplay(display, input string, invocations []InvocationRequest)
	SubmitHTTPFormat(input, format string)
	Send(input string)
	SendWithRaw(input, raw string)
	Run(ctx context.Context, input string) error
	RunTurn(ctx context.Context, input string) error
	RunShell(command string)
	Cancel()
	ContinueResponse() error
	Steer(text string)
	SteerConsumed() bool
	Running() bool
	CancelRequested() bool
	RuntimeStatus() RuntimeStatus
	Turn() int
	History() []provider.Message
	SessionWorkDurationMs() int64
	ToolResult(toolID string) *ToolResultData
}

// Approvals covers tool-approval and ask prompts plus the runtime approval
// posture (ask/auto/yolo). It mirrors the approvalManager surface.
type Approvals interface {
	Approve(id string, allow, session, persist bool)
	ResolvePlanDecision(id string, action PlanDecisionAction) error
	// ResolveRecovery answers an Auto Guard card: continue|continue_task|revise. Revise
	// refuses the mutation and steers feedback.
	ResolveRecovery(id string, action agent.RecoveryAction, feedback string) error
	AnswerQuestion(id string, answers []event.AskAnswer)
	Ask(ctx context.Context, questions []event.AskQuestion) ([]event.AskAnswer, error)
	ReplayPendingPrompts()
	ReplayPendingPromptsWith(sinkFactory func() event.Sink)
	PendingPrompt() bool
	EnableInteractiveApproval()
	ToolApprovalMode() string
	SetToolApprovalMode(mode string)
	AutoApproveTools() bool
	SetAutoApproveTools(on bool)
	Bypass() bool
	SetBypass(on bool)
	SetMode(plan, autoApproveTools bool)
}

// Goals covers the active-goal FSM and plan mode.
type Goals interface {
	Goal() string
	GoalStatus() string
	SetGoal(goal string)
	// SetGoalWithResearchMode is retained for deprecated CLI budget flags. The
	// mode is translated at the boundary and is not stored in the Goal runtime.
	SetGoalWithResearchMode(goal string, researchMode GoalResearchMode)
	ResumeGoal() bool
	PauseGoal() bool
	GoalRuntime() GoalRuntimeView
	GoalStrict(strict bool)
	ClearGoal()
	ResetPlannerSession()
	PlanMode() bool
	SetPlanMode(v bool)
	// ClearPlanTodos empties the session's task list, so a plan the user is done
	// with stops coming back from the model's own bookkeeping. Nothing is undone:
	// the transcript keeps every card, and only the panel empties.
	ClearPlanTodos()
	// AgentPreset is the session role setting (balanced|delivery).
	AgentPreset() string
	// SetAgentPreset updates the role setting for subsequent turns without
	// rebuilding the controller.
	SetAgentPreset(preset string)
}

// SessionHistory covers checkpoint/rewind, branch/fork, and the log-restructuring
// operations (compact, summarize).
type SessionHistory interface {
	Checkpoints() []checkpoint.Meta
	CheckpointFileState(path string) (checkpoint.FileState, bool)
	CheckpointTurnsByMessageIndex() map[int]int
	CheckpointHasBoundary(turn int) bool
	Rewind(turn int, scope RewindScope) error
	PrepareRewind(turn int, scope RewindScope) (checkpoint.RewindPlan, error)
	CommitRewind(planID string) (checkpoint.RewindResult, error)
	UndoRewind(transactionID string) (checkpoint.RewindResult, error)
	PrepareFileRevert(path string) (checkpoint.RewindPlan, error)
	CommitFileRevert(planID string, resolution checkpoint.ConflictResolution) (checkpoint.RewindResult, error)
	Branch(name string) (string, error)
	Branches() ([]agent.BranchInfo, error)
	BranchTreeText() string
	SwitchBranch(ref string) (agent.BranchInfo, error)
	Compact(ctx context.Context, instructions string) error
	CompactRatio() float64
	ContextReport() (summary, detail string)
	SummarizeFrom(ctx context.Context, turn int) error
	SummarizeUpTo(ctx context.Context, turn int) error
}

// MemoryControl covers session/project memory reads and mutations.
type MemoryControl interface {
	Memory() *memory.Set
	QuickAdd(scope memory.Scope, note string) (string, error)
	SaveDoc(path, body string) (string, error)
	SaveMemory(m memory.Memory) (string, error)
	ForgetMemory(name string) error
	QueueMemory(note string)
	MemoryRevisions(ref string) []memory.Memory
	RestoreMemory(ref string, revision int) (memory.Memory, error)
	RestoreArchivedMemory(archivePath string) (memory.Memory, error)
	LastMemoryRecall() memory.RecallResult
}

// Capabilities covers the session's pluggable surface — MCP servers, skills,
// slash commands, hooks — and resolving prompt/command/skill inputs.
type Capabilities interface {
	Host() *plugin.Host
	Commands() []command.Command
	ReloadCommands(ctx context.Context) error
	Skills() []skill.Skill
	SlashSkills() []skill.Skill
	AllSkills() []skill.Skill
	DisabledSkills() []skill.Skill
	SkillEnabled(name string) bool
	SkillOverrideScope(name string) (config.ActivationScope, bool)
	SetSkillEnabled(name string, scope config.ActivationScope, enabled bool) error
	ClearSkillOverride(name string, scope config.ActivationScope) error
	ImplicitSkillInvocationEnabled() bool
	CreateSkill(name string, scope skill.Scope, content string) (string, error)
	UpdateSkill(name string, scope skill.Scope, content string) error
	DeleteSkill(name string, scope skill.Scope) error
	HookRunner() *hook.Runner
	InspectHooks() hook.Inspection
	SaveHooks(scope hook.Scope, settings hook.Settings) error
	DryRunHook(ctx context.Context, cfg hook.HookConfig, event hook.Event) (hook.DryRunResult, error)
	HookSettingsPath(scope hook.Scope) string
	NetworkSettings() NetworkSettings
	SaveNetworkSettings(in NetworkSettings, password string, clearPassword bool) error
	DiagnoseNetwork(ctx context.Context) []NetworkProbe
	ShellSettings() ShellSettings
	SaveShellSettings(prefer, path string) error
	PermissionRules() PermissionRules
	SavePermissionRules(in PermissionLists) error
	SandboxSettings() SandboxSettings
	SaveSandboxSettings(in SandboxSettings) error
	CustomCommand(input string) (sent string, found bool)
	MCPPrompt(ctx context.Context, input string) (sent string, found bool, err error)
	RunSkill(input string) (sent string, found bool)
	AddMCPServer(e config.PluginEntry) (int, error)
	ConnectMCPServer(e config.PluginEntry) (int, error)
	RegisterMCPServerOnDemand(e config.PluginEntry) (int, error)
	ConnectConfiguredMCPServer(name string) (int, error)
	InstallMCPServer(e config.PluginEntry, scope MCPScope) (plugin.MCPInstallResult, error)
	ReconnectMCPServer(name string) (int, error)
	MCPServerEnabled(name string) (bool, error)
	SetMCPServerEnabled(name string, scope config.ActivationScope, enabled bool) error
	ClearMCPServerOverride(name string, scope config.ActivationScope) error
	CapabilityScope() CapabilityScope
	DisconnectMCPServer(name string) bool
	RemoveMCPServer(name string) (disconnected bool, err error)
	ConfiguredMCPNames() []string
	ConfiguredMCPServers() []MCPServerState
	DisconnectedMCPNames() []string
	UnregisterMCPServerTools(name string) bool
	ImportMCPEntries(entries []config.PluginEntry) (total, added, updated, connected, failed, skipped int, err error)
	// Extension UI: enumerate handshake-declared extension actions, invoke one
	// by its public /<plugin>:<action> name, and deliver a published form's
	// values back to the owning sidecar. Nil hub → empty / error.
	ExtensionActions() []ExtensionActionView
	InvokeExtensionAction(ctx context.Context, name string, args map[string]string) (string, error)
	SubmitExtensionForm(ctx context.Context, pluginID, surfaceID string, values map[string]any) error
	// ProviderCatalog is the session's merged provider catalog — config/broker
	// base plus sidecar-declared extension providers (plugin/... refs). Nil
	// when no extension declared providers; frontends merge it into their
	// model pickers and skip nil.
	ProviderCatalog() []provider.Descriptor
}

// Status covers read-only run/usage/billing telemetry and task list state.
type Status interface {
	ContextSnapshot() (int, int)
	ContextBreakdown() agent.ContextBreakdown
	ContextMaintenanceSnapshot() agent.ContextMaintenanceSnapshot
	LastUsage() *provider.Usage
	Balance(ctx context.Context) (*billing.Balance, error)
	Jobs() []jobs.View
	Todos() []evidence.TodoItem
}

// SessionPersistence covers snapshotting a session and tearing down its on-disk
// state.
type SessionPersistence interface {
	Snapshot() error
	SnapshotForShutdown() error
	SnapshotActivity() error
	// SessionHasUnsavedChanges reports whether the in-memory transcript is
	// newer than the durable session file. Frontends use this to avoid
	// replacing a failed/contended save with stale disk history.
	SessionHasUnsavedChanges() bool
	SessionCache() (hit, miss int)
	BeginDestroySession(sessionPath string) SessionDestroyHandle
	CloseAfterDestroy()
	ReleaseResources()
}

// Input covers composing a turn's text (plan/goal/memory injection) and
// resolving @-references before submission — including what the composer can
// still offer to complete while the line is being typed.
type Input interface {
	Compose(text string) string
	ComposeSynthetic(text string) string
	ResolveRefs(ctx context.Context, line string) (block string, errs []string)
	HasRefs(line string) bool
	CompletionData() CompletionData
	ImageInputEnabled() bool
	DroppedRef(path string) (token, displayPath string, err error)
}

// Settings covers runtime session settings that don't fit a richer domain.
type Settings interface {
	SetResponseLanguage(lang string)
	SetReasoningLanguage(lang string)
	SetDisplayRecorder(fn func(content, display string))
}

// Schedules owns durable reminders scoped to the active conversation.
type Schedules interface {
	CreateSchedule(tool.ScheduleCreateRequest) (tool.ScheduleEntry, error)
	ScheduleSnapshot() tool.ScheduleSnapshot
	DeleteSchedule(id string) error
	DeleteAllSchedules() error
}

// SessionAPI is the full driving port — the composition of every sub-port, for
// a frontend that drives all of it: the TUI does, and the HTTP server all but
// one. Leaner frontends name GatewayAPI or EditorAPI instead.
type SessionAPI interface {
	Lifecycle
	TurnControl
	Approvals
	Goals
	SessionHistory
	MemoryControl
	Capabilities
	Status
	SessionPersistence
	Input
	Settings
	Inbox
	Schedules
}

// GatewayAPI is what a chat gateway drives: messages in, queued, run as turns,
// approvals answered. What it does not name is the point — no transcript, no
// memory pane, no checkpoint UI, so it cannot reach for them by accident.
type GatewayAPI interface {
	Lifecycle
	TurnControl
	Approvals
	Inbox
}

// EditorAPI is what an editor integration drives over ACP: a gateway's four,
// plus the capabilities, goals and persistence an editor puts on screen.
type EditorAPI interface {
	Lifecycle
	TurnControl
	Approvals
	Inbox
	Capabilities
	Goals
	SessionPersistence
}

// Compile-time proof that the concrete controller satisfies each sub-port and
// the full port, so frontend migrations to the interfaces are mechanical and can
// never silently drift from the implementation.
var (
	_ GatewayAPI         = (*Controller)(nil)
	_ EditorAPI          = (*Controller)(nil)
	_ Lifecycle          = (*Controller)(nil)
	_ TurnControl        = (*Controller)(nil)
	_ Approvals          = (*Controller)(nil)
	_ Goals              = (*Controller)(nil)
	_ SessionHistory     = (*Controller)(nil)
	_ MemoryControl      = (*Controller)(nil)
	_ Capabilities       = (*Controller)(nil)
	_ Status             = (*Controller)(nil)
	_ SessionPersistence = (*Controller)(nil)
	_ Input              = (*Controller)(nil)
	_ Settings           = (*Controller)(nil)
	_ Inbox              = (*Controller)(nil)
	_ SessionAPI         = (*Controller)(nil)
)
