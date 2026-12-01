// storage_roots.go — the closed set of directory roots the runtime writes into.
package config

import (
	"path/filepath"
	"slices"
	"sync"
)

// RootID names one storage root. The set is closed: every directory the runtime
// writes belongs to exactly one, so usage accounting, the storage panel, and
// relocation can enumerate roots instead of each keeping its own list of places
// to look.
type RootID string

const (
	// RootHome holds config.toml and the credentials .env — kilobytes that must
	// stay findable, so it is the one root a user cannot move: nothing can name
	// the location of the file that names locations.
	RootHome RootID = "home"
	// RootState holds transcripts, archives, stats, and per-project memory.
	RootState RootID = "state"
	// RootCache holds the listing catalogs and every other derived artefact.
	RootCache RootID = "cache"
	// RootWorktrees holds the isolated git worktrees Delivery checks out.
	RootWorktrees RootID = "worktrees"
	// RootLocks holds the cross-process locks two isolated runtimes must both
	// find, which is why it is pinned to the OS user rather than to a profile.
	RootLocks RootID = "locks"
)

// storageRoot declares one root. What separates roots — the variable that pins
// it, whether a user may move it, where it lands when nothing says — is data
// here, so resolveRoot below is the process's only precedence chain and a new
// root costs one entry rather than another resolver carrying its own fallbacks.
type storageRoot struct {
	id RootID
	// env pins this root from the environment. "" when no variable names it.
	env string
	// relocatable reports whether a user may move this root. False is a
	// contract, not an omission: locks must converge across instances, and home
	// cannot be named by the configuration it holds.
	relocatable bool
	// fallback answers when nothing overrides. It may read other roots; the
	// graph stays acyclic because home resolves without reading any.
	fallback func() string
	// owns names what this root may claim inside a directory it shares — state
	// falls back to home, so on Windows they are one folder and a move of one
	// must not carry the other's credentials away. Empty means sole occupancy.
	owns []string
}

// storageRootTable is the declaration. Order is stable so listings and
// diagnostics read the same way every time. It is built inside a function
// because entries resolve each other — a root that derives from another names
// it here instead of repeating its chain, and a package-level initializer
// cannot hold a table whose values reach back into it.
var (
	rootsOnce  sync.Once
	rootsTable []storageRoot
)

func storageRootTable() []storageRoot {
	rootsOnce.Do(func() {
		rootsTable = []storageRoot{
			{id: RootHome, env: "REASONIX_HOME", relocatable: false, fallback: defaultHomeDir},
			{id: RootState, env: "REASONIX_STATE_HOME", relocatable: true,
				owns: StateRootEntries,
				fallback: func() string {
					return storageRootDir(RootHome)
				}},
			{id: RootCache, env: "REASONIX_CACHE_HOME", relocatable: true, fallback: defaultCacheDir},
			{id: RootWorktrees, env: "", relocatable: true, fallback: defaultWorktreeDir},
			{id: RootLocks, env: "", relocatable: false, fallback: osCacheBase,
				owns: []string{"workspace-leases", "repair-mutation-locks"}},
		}
	})
	return rootsTable
}

// storageRootDir is the whole precedence chain: what the environment pins, then
// what the configuration chose, then the root's own default. Every root runs it,
// so relocation, isolation, and the OS defaults compose the same way for all of
// them instead of each resolver spelling out its own order.
func storageRootDir(id RootID) string {
	root, ok := lookupRoot(id)
	if !ok {
		return ""
	}
	if root.env != "" {
		if dir := cleanEnvDir(root.env); dir != "" {
			return dir
		}
	}
	if dir := configuredRootDir(id); dir != "" {
		return dir
	}
	return root.fallback()
}

func lookupRoot(id RootID) (storageRoot, bool) {
	table := storageRootTable()
	if i := slices.IndexFunc(table, func(r storageRoot) bool { return r.id == id }); i >= 0 {
		return table[i], true
	}
	return storageRoot{}, false
}

// RootIDs lists every declared root in table order. Usage accounting, the
// storage panel, and diagnostics enumerate this rather than each carrying a
// list, so declaring a root is the only edit a new one needs.
func RootIDs() []RootID {
	table := storageRootTable()
	out := make([]RootID, 0, len(table))
	for _, root := range table {
		out = append(out, root.id)
	}
	return out
}

// StateRootEntries is everything written under the state root. A move and a
// size report read it, so a directory missing from here is left behind by a
// relocation while the config still names what was in it — which is how a
// wallpaper and a theme pack came back gone from a moved install.
var StateRootEntries = []string{"sessions", "archive", "stats", "projects", "appearance", "themes", "repair", "browser-profiles"}

// StateRootEntriesEarlyMovesLeft is what StateRootEntries did not hold when
// relocation shipped, so a move performed by those versions left them in the
// previous root. It is a fixed historical fact and does not grow with the list
// above; the recovery and the panel notice both read it.
var StateRootEntriesEarlyMovesLeft = []string{"appearance", "themes", "repair"}

// RootOwns names the entries a root may claim inside its directory, empty when
// it has the directory to itself. A move and a size report read this rather
// than assuming a root owns everything beneath it, because state shares a
// folder with home on a default Windows install.
func RootOwns(id RootID) []string {
	root, ok := lookupRoot(id)
	if !ok || len(root.owns) == 0 {
		return nil
	}
	return append([]string(nil), root.owns...)
}

// RootRelocatable reports whether a user may move this root. Callers that offer
// relocation read it rather than listing the immovable roots themselves.
func RootRelocatable(id RootID) bool {
	root, ok := lookupRoot(id)
	return ok && root.relocatable
}

// RootPinnedBy names the environment variable holding this root in place, or ""
// when none does. A surface that offers to move a root shows this instead of
// accepting an edit the environment would silently override.
func RootPinnedBy(id RootID) string {
	root, ok := lookupRoot(id)
	if !ok || root.env == "" {
		return ""
	}
	if cleanEnvDir(root.env) == "" {
		return ""
	}
	return root.env
}

// RootDir resolves one root's absolute directory, "" when it cannot be resolved
// (a machine with no usable home or cache location) — callers degrade rather
// than write to a relative path.
func RootDir(id RootID) string { return storageRootDir(id) }

// joinRoot appends sub to the first base that resolves, and answers "" when
// none does. The guard matters: filepath.Join("", "x") is the relative path
// "x", which would land runtime state in the working directory.
func joinRoot(base, sub string, more ...func() string) string {
	if base == "" {
		for _, next := range more {
			if base = next(); base != "" {
				break
			}
		}
	}
	if base == "" {
		return ""
	}
	return filepath.Join(base, sub)
}

// defaultHomeDir is where configuration lands when REASONIX_HOME is unset:
// the roaming profile on Windows, a dotfile directory elsewhere.
func defaultHomeDir() string {
	if runtimeGOOS == "windows" {
		if dir := osUserConfigDir(); dir != "" {
			return filepath.Join(dir, "reasonix")
		}
		if home, err := osUserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, "AppData", "Roaming", "reasonix")
		}
		return ""
	}
	if home, err := osUserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".reasonix")
	}
	if dir := osUserConfigDir(); dir != "" {
		return filepath.Join(dir, "reasonix")
	}
	return ""
}

// defaultCacheDir is where derived data lands when no variable names it. A
// pinned home takes its cache along as a subdirectory; otherwise the cache is
// the OS location itself, which on Windows is the profile that does not roam.
func defaultCacheDir() string {
	if home := cleanEnvDir("REASONIX_HOME"); home != "" {
		return filepath.Join(home, "cache")
	}
	return osCacheBase()
}

// osCacheBase is the OS user's cache location for this app. It reads no
// Reasonix variable on purpose: the locks root has to converge there even when
// two instances run under different profiles.
func osCacheBase() string {
	if dir := osUserCacheDir(); dir != "" {
		return filepath.Join(dir, "reasonix")
	}
	if runtimeGOOS == "windows" {
		if home, err := osUserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, "AppData", "Local", "reasonix")
		}
	}
	return ""
}

// defaultWorktreeDir places checkouts that are as large as the repositories
// they mirror. A state root someone pinned deliberately takes them along;
// otherwise Windows keeps them out of the roaming profile, where they would be
// copied between machines.
func defaultWorktreeDir() string {
	if dir := pinnedStateDir(); dir != "" {
		return filepath.Join(dir, "worktrees")
	}
	if runtimeGOOS == "windows" {
		return joinRoot(osCacheBase(), "worktrees")
	}
	return joinRoot(storageRootDir(RootState), "worktrees")
}

// pinnedStateDir is the state root only insofar as a variable holds it there:
// its own, or the home root it otherwise follows. Roots that inherit a
// deliberate relocation consult this rather than the resolved value, which
// cannot tell a chosen location from a default one.
func pinnedStateDir() string {
	if dir := cleanEnvDir("REASONIX_STATE_HOME"); dir != "" {
		return dir
	}
	return cleanEnvDir("REASONIX_HOME")
}
