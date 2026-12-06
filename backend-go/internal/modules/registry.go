package modules

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/Phoenix7290/agy-mobile-gateway/backend-go/internal/events"
)

var validModuleIDRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)

// Spec defines the standardized contract for an optional package living under packages/<ID>/.
type Spec struct {
	ID          string // Folder name under packages/<ID>/ (e.g. "cockpit", "devhub")
	EnvFlag     string // Standardized env flag ENABLE_<MODULO> (defaults to derived from ID)
	PackageDir  string // Standardized relative folder packages/<ID> (defaults to derived from ID)
	Description string
	Enabled     bool // Opt-in default is always false unless explicitly enabled
	Register    func(bus *events.Bus) (cleanup func(), err error)
}

// Status is the public metadata exposed via /api/features for optional modules.
type Status struct {
	ID          string `json:"id"`
	EnvFlag     string `json:"env_flag"`
	PackageDir  string `json:"package_dir"`
	Description string `json:"description,omitempty"`
	Enabled     bool   `json:"enabled"`
	Registered  bool   `json:"registered"`
}

// EnvFlagFor derives the canonical opt-in env flag name for a module (ENABLE_<MODULO>).
func EnvFlagFor(moduleID string) string {
	clean := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(moduleID), "-", "_"))
	return "ENABLE_" + clean
}

// PackageDirFor derives the canonical package folder path for a module (packages/<modulo>).
func PackageDirFor(moduleID string) string {
	return "packages/" + strings.ToLower(strings.TrimSpace(moduleID))
}

// IsEnabled checks ENABLE_<MODULO> (opt-in false by default).
func IsEnabled(moduleID string) bool {
	raw := strings.TrimSpace(strings.ToLower(os.Getenv(EnvFlagFor(moduleID))))
	return raw == "1" || raw == "true" || raw == "yes" || raw == "on"
}

// Registry tracks standardized optional packages and attaches enabled modules to the Core Event Bus.
type Registry struct {
	bus      *events.Bus
	mu       sync.RWMutex
	statuses map[string]Status
	cleanups []func()
}

// NewRegistry initializes an optional module registry attached to bus.
func NewRegistry(bus *events.Bus) *Registry {
	return &Registry{
		bus:      bus,
		statuses: make(map[string]Status),
	}
}

// Register validates spec against the optional package contract and wires its Event Bus subscriptions when Enabled.
func (r *Registry) Register(spec Spec) error {
	id := strings.ToLower(strings.TrimSpace(spec.ID))
	if !validModuleIDRe.MatchString(id) {
		return fmt.Errorf("invalid optional module id %q", spec.ID)
	}
	envFlag := strings.TrimSpace(spec.EnvFlag)
	if envFlag == "" {
		envFlag = EnvFlagFor(id)
	}
	pkgDir := strings.TrimSpace(spec.PackageDir)
	if pkgDir == "" {
		pkgDir = PackageDirFor(id)
	}

	st := Status{
		ID:          id,
		EnvFlag:     envFlag,
		PackageDir:  pkgDir,
		Description: strings.TrimSpace(spec.Description),
		Enabled:     spec.Enabled,
	}

	if spec.Enabled && spec.Register != nil && r.bus != nil {
		cleanup, err := spec.Register(r.bus)
		if err != nil {
			return fmt.Errorf("register optional module %s: %w", id, err)
		}
		st.Registered = true
		if cleanup != nil {
			r.mu.Lock()
			r.cleanups = append(r.cleanups, cleanup)
			r.mu.Unlock()
		}
	}

	r.mu.Lock()
	r.statuses[id] = st
	r.mu.Unlock()
	return nil
}

// List returns deterministic sorted statuses for all declared optional modules.
func (r *Registry) List() []Status {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Status, 0, len(r.statuses))
	for _, st := range r.statuses {
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Map returns statuses keyed by module ID for /api/features serialization.
func (r *Registry) Map() map[string]Status {
	if r == nil {
		return map[string]Status{}
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]Status, len(r.statuses))
	for k, v := range r.statuses {
		out[k] = v
	}
	return out
}

// Close invokes cleanup hooks for all registered optional modules.
func (r *Registry) Close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	cleanups := r.cleanups
	r.cleanups = nil
	r.mu.Unlock()

	for i := len(cleanups) - 1; i >= 0; i-- {
		cleanups[i]()
	}
}
