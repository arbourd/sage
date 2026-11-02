package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// CurrentSchemaVersion is the current sage.yaml schema version.
const CurrentSchemaVersion = 1

// Resource represents a tracked entry in the manifest (skill, agent, task, or memory).
// Remote resources set Repo (and optionally Ref); local resources set LocalPath instead.
// Path is the sub-path within the repo or local directory ("." when the root is the resource itself).
type Resource struct {
	Name      string   `yaml:"name"`
	Repo      string   `yaml:"repo"`
	Path      string   `yaml:"path"`
	Ref       string   `yaml:"ref,omitempty"`
	LocalPath string   `yaml:"local_path,omitempty"`
	Profiles  []string `yaml:"profiles,omitempty"`
}

// Skill is an alias for Resource, retained for backward compatibility.
type Skill = Resource

// ProfileSpec defines a named profile in sage.yaml, including optional
// parent profiles it includes and repository auto-detection rules.
type ProfileSpec struct {
	Description string   `yaml:"description,omitempty" json:"description,omitempty"`
	Includes    []string `yaml:"includes,omitempty" json:"includes,omitempty"`
	Agents      []string `yaml:"agents,omitempty" json:"agents,omitempty"`
	DetectFiles []string `yaml:"detect_files,omitempty" json:"detect_files,omitempty"`
	DetectGrep  []string `yaml:"detect_grep,omitempty" json:"detect_grep,omitempty"`
}

// Config represents the sage.yaml manifest.
type Config struct {
	SchemaVersion  int                    `yaml:"schema_version"`
	LastSyncedAt   string                 `yaml:"last_synced_at,omitempty"`
	ActiveProfiles []string               `yaml:"active_profiles,omitempty"`
	Profiles       map[string]ProfileSpec `yaml:"profiles,omitempty"`
	Skills         []Resource             `yaml:"skills,omitempty"`
	Agents         []Resource             `yaml:"agents,omitempty"`
	Tasks          []Resource             `yaml:"tasks,omitempty"`
	Memories       []Resource             `yaml:"memories,omitempty"`
	Commands       []Resource             `yaml:"commands,omitempty"`
}

// AddResource adds r as kind, replacing any entry with the same name.
func (c *Config) AddResource(kind ResourceKind, r Resource) error {
	switch kind {
	case KindSkill:
		return c.addResource(&c.Skills, kind, r)
	case KindAgent:
		return c.addResource(&c.Agents, kind, r)
	case KindTask:
		return c.addResource(&c.Tasks, kind, r)
	case KindMemory:
		return c.addResource(&c.Memories, kind, r)
	case KindCommand:
		return c.addResource(&c.Commands, kind, r)
	default:
		return fmt.Errorf("unknown resource kind %q", kind)
	}
}

// RemoveResource removes the entry named name of the given kind. It mirrors
// removeResource's exact+case-insensitive semantics.
func (c *Config) RemoveResource(kind ResourceKind, name string) (string, bool) {
	switch kind {
	case KindSkill:
		return removeResource(&c.Skills, name)
	case KindAgent:
		return removeResource(&c.Agents, name)
	case KindTask:
		return removeResource(&c.Tasks, name)
	case KindMemory:
		return removeResource(&c.Memories, name)
	case KindCommand:
		return removeResource(&c.Commands, name)
	default:
		return "", false
	}
}

// Resources returns the slice for kind (read-only view).
func (c *Config) Resources(kind ResourceKind) []Resource {
	switch kind {
	case KindSkill:
		return c.Skills
	case KindAgent:
		return c.Agents
	case KindTask:
		return c.Tasks
	case KindMemory:
		return c.Memories
	case KindCommand:
		return c.Commands
	default:
		return nil
	}
}

// LoadConfig reads the manifest from the given agents directory.
// Returns an empty config if the file doesn't exist.
// Fails closed if any resource entry in the manifest is invalid.
func LoadConfig(dir string) (*Config, error) {
	return loadConfig(dir, true)
}

// LoadConfigForRemove reads the manifest without requiring all entries to be valid,
// providing an escape hatch so invalid entries can be removed via the CLI.
func LoadConfigForRemove(dir string) (*Config, error) {
	return loadConfig(dir, false)
}

func loadConfig(dir string, validate bool) (*Config, error) {
	path := filepath.Join(dir, "sage.yaml")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &Config{SchemaVersion: CurrentSchemaVersion}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}

	var cfg Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		if errors.Is(err, io.EOF) {
			return &Config{SchemaVersion: CurrentSchemaVersion}, nil
		}
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}

	var extra any
	switch err := dec.Decode(&extra); {
	case errors.Is(err, io.EOF):
		// Exactly one document: expected.
	case err == nil:
		// A trailing "---" yields a null document, which is a normal editing
		// artifact; anything else is real extra content.
		if extra != nil {
			return nil, fmt.Errorf("parsing %s: multiple YAML documents not supported", path)
		}
	default:
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}

	if cfg.SchemaVersion == CurrentSchemaVersion {
		// Supported schema version.
	} else if cfg.SchemaVersion == 0 {
		// Distinguish between unversioned legacy manifest (absent key) and explicit schema_version: 0.
		var rawMap map[string]any
		if err := yaml.Unmarshal(data, &rawMap); err == nil && rawMap != nil {
			if _, exists := rawMap["schema_version"]; exists {
				return nil, fmt.Errorf("unsupported schema_version 0 in %s (supported: %d)", path, CurrentSchemaVersion)
			}
		}
		// Absent key: unversioned legacy manifest, treat as legacy version 1.
		cfg.SchemaVersion = CurrentSchemaVersion
	} else {
		return nil, fmt.Errorf("unsupported schema_version %d in %s (supported: %d)", cfg.SchemaVersion, path, CurrentSchemaVersion)
	}

	if validate {
		if err := cfg.Validate(); err != nil {
			return nil, fmt.Errorf("invalid manifest %s: %w", path, err)
		}
	}
	return &cfg, nil
}

var (
	testManifestWriteHook  func(f *os.File) error
	testManifestRenameHook func(oldpath, newpath string) error
)

// Save writes the manifest to the given agents directory.
func (c *Config) Save(dir string) error {
	path := filepath.Join(dir, "sage.yaml")
	if c.SchemaVersion == 0 {
		c.SchemaVersion = CurrentSchemaVersion
	}
	if c.SchemaVersion != CurrentSchemaVersion {
		return fmt.Errorf("unsupported schema_version %d (supported: %d)", c.SchemaVersion, CurrentSchemaVersion)
	}
	if err := c.Validate(); err != nil {
		return fmt.Errorf("invalid manifest %s: %w", path, err)
	}
	return c.saveTo(dir)
}

// SaveForRemove writes the manifest to the given agents directory without requiring
// all remaining entries to be valid, allowing incremental cleanup of invalid entries.
func (c *Config) SaveForRemove(dir string) error {
	if c.SchemaVersion == 0 {
		c.SchemaVersion = CurrentSchemaVersion
	}
	if c.SchemaVersion != CurrentSchemaVersion {
		return fmt.Errorf("unsupported schema_version %d (supported: %d)", c.SchemaVersion, CurrentSchemaVersion)
	}
	return c.saveTo(dir)
}

func (c *Config) saveTo(dir string) error {
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return fmt.Errorf("creating directory %s: %w", dir, err)
	}

	data, err := yaml.Marshal(c)
	if err != nil {
		return fmt.Errorf("marshaling config: %w", err)
	}

	manifestPath := filepath.Join(dir, "sage.yaml")

	// Preserve an existing manifest's permissions instead of widening them.
	mode := fileMode
	if info, serr := os.Stat(manifestPath); serr == nil {
		mode = info.Mode().Perm()
	}

	tmpFile, err := os.CreateTemp(dir, "sage-*.yaml.tmp")
	if err != nil {
		return fmt.Errorf("creating temporary manifest in %s: %w", dir, err)
	}
	tmpPath := tmpFile.Name()
	tmpClosed := false
	tmpRemoved := false
	defer func() {
		if !tmpClosed {
			_ = tmpFile.Close()
		}
		if !tmpRemoved {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmpFile.Chmod(mode); err != nil {
		return fmt.Errorf("setting permissions on %s: %w", tmpPath, err)
	}

	if _, err := tmpFile.Write(data); err != nil {
		return fmt.Errorf("writing %s: %w", tmpPath, err)
	}

	if testManifestWriteHook != nil {
		if err := testManifestWriteHook(tmpFile); err != nil {
			return err
		}
	}

	if err := tmpFile.Sync(); err != nil {
		return fmt.Errorf("syncing %s: %w", tmpPath, err)
	}

	tmpClosed = true
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("closing %s: %w", tmpPath, err)
	}

	if testManifestRenameHook != nil {
		if err := testManifestRenameHook(tmpPath, manifestPath); err != nil {
			return fmt.Errorf("replacing %s: %w", manifestPath, err)
		}
	} else {
		if err := os.Rename(tmpPath, manifestPath); err != nil {
			return fmt.Errorf("replacing %s: %w", manifestPath, err)
		}
	}
	tmpRemoved = true

	syncDir(dir)

	return nil
}

func syncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	defer d.Close()
	_ = d.Sync()
}

// Validate validates all resource entries in the manifest, checking that every
// name is valid and that no two resources of the SAME kind sanitize or
// case-fold to the same portable name. Cross-kind collisions are rejected when
// a resource is added (see checkCollision), not on load: resources of different
// kinds live in different directories, so a pre-existing manifest must keep
// loading.
func (c *Config) Validate() error {
	if c.SchemaVersion != 0 && c.SchemaVersion != CurrentSchemaVersion {
		return fmt.Errorf("unsupported schema_version %d (supported: %d)", c.SchemaVersion, CurrentSchemaVersion)
	}

	kinds := []struct {
		kind      string
		resources []Resource
	}{
		{"skill", c.Skills},
		{"agent", c.Agents},
		{"task", c.Tasks},
		{"memory", c.Memories},
	}

	for _, k := range kinds {
		seen := make(map[string]string, len(k.resources))
		for _, r := range k.resources {
			if _, err := validateResourceName(r.Name); err != nil {
				return fmt.Errorf("invalid %s name %q: %w", k.kind, r.Name, err)
			}
			key := canonicalResourceName(r.Name)
			if existing, ok := seen[key]; ok {
				return fmt.Errorf("%s %q and %q sanitize or case-fold to the same portable name %q", k.kind, r.Name, existing, key)
			}
			seen[key] = r.Name
		}
	}

	// Commands are intentionally not validated here. They have no lifecycle
	// command group, so a legacy-invalid entry could not be removed through the
	// CLI and would brick list/sync/add. Command names are still validated when
	// they are added.
	//
	// Asymmetry, deliberate: duplicate command names are accepted on load (this
	// function skips them) but rejected on add (checkCollision covers them), so
	// a manifest can hold duplicates that cannot be re-added. Loading must not
	// fail on state the user cannot repair from the CLI.
	return nil
}

// AddSkill adds a skill to the config, replacing any existing entry with the same name.
func (c *Config) AddSkill(s Resource) error { return c.addResource(&c.Skills, KindSkill, s) }

// AddAgent adds an agent to the config, replacing any existing entry with the same name.
func (c *Config) AddAgent(a Resource) error { return c.addResource(&c.Agents, KindAgent, a) }

// AddTask adds a task to the config, replacing any existing entry with the same name.
func (c *Config) AddTask(t Resource) error { return c.addResource(&c.Tasks, KindTask, t) }

// AddMemory adds a memory to the config, replacing any existing entry with the same name.
func (c *Config) AddMemory(m Resource) error { return c.addResource(&c.Memories, KindMemory, m) }

// AddCommand adds a command to the config, replacing any existing entry with the same name.
func (c *Config) AddCommand(cmd Resource) error { return c.addResource(&c.Commands, KindCommand, cmd) }

// RemoveSkill removes a skill by name. Returns the stored name and true if found, or ("", false) if not found.
func (c *Config) RemoveSkill(name string) (string, bool) { return removeResource(&c.Skills, name) }

// RemoveAgent removes an agent by name. Returns the stored name and true if found, or ("", false) if not found.
func (c *Config) RemoveAgent(name string) (string, bool) { return removeResource(&c.Agents, name) }

// RemoveTask removes a task by name. Returns the stored name and true if found, or ("", false) if not found.
func (c *Config) RemoveTask(name string) (string, bool) { return removeResource(&c.Tasks, name) }

// RemoveMemory removes a memory by name. Returns the stored name and true if found, or ("", false) if not found.
func (c *Config) RemoveMemory(name string) (string, bool) { return removeResource(&c.Memories, name) }

// RemoveCommand removes a command by name. Returns the stored name and true if found, or ("", false) if not found.
func (c *Config) RemoveCommand(name string) (string, bool) { return removeResource(&c.Commands, name) }

// canonicalRepo normalizes a repository reference so the same source expressed
// as a shorthand or a full URL with a .git suffix compares equal.
func canonicalRepo(repo string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimRight(strings.TrimSpace(repo), "/")), ".git")
}

// sameResource reports whether two entries describe the same source location, so
// a re-add is an update rather than a different resource reusing the name. The
// requested ref is a version selector, so changing it is still an update.
func sameResource(a, b Resource) bool {
	return canonicalRepo(a.Repo) == canonicalRepo(b.Repo) &&
		a.Path == b.Path &&
		portableLocalPath(a.LocalPath) == portableLocalPath(b.LocalPath)
}

// checkCollision reports an error if r collides with any existing resource in c.
// Re-adding an identical resource of the same kind is permitted as idempotent;
// reusing a name for a *different* source is a collision.
func (c *Config) checkCollision(kind ResourceKind, r Resource) error {
	rKey := canonicalResourceName(r.Name)
	slices := []struct {
		kind      ResourceKind
		resources []Resource
	}{
		{KindSkill, c.Skills},
		{KindAgent, c.Agents},
		{KindTask, c.Tasks},
		{KindMemory, c.Memories},
		{KindCommand, c.Commands},
	}

	for _, s := range slices {
		for _, existing := range s.resources {
			if canonicalResourceName(existing.Name) != rKey {
				continue
			}
			if s.kind == kind {
				if existing.Name == r.Name && sameResource(existing, r) {
					// Identical resource re-added: an unchanged entry introduces
					// no collision, so nothing else needs checking.
					return nil
				}
				if existing.Name == r.Name {
					if kind == KindCommand {
						return fmt.Errorf("command name %q already tracks a different source (%s); edit %s to change it", r.Name, describeSource(existing), "sage.yaml")
					}
					return fmt.Errorf("resource name %q already tracks a different source (%s); remove it first", r.Name, describeSource(existing))
				}
				return fmt.Errorf("resource name %q collides with existing %q (same portable name)", r.Name, existing.Name)
			}
			// Cross-kind collisions are rejected too, except when a command is
			// involved: commands have no CLI lifecycle, so such an entry could
			// not be cleared from the command line.
			if s.kind == KindCommand || kind == KindCommand {
				continue
			}
			return fmt.Errorf("resource name %q collides with existing %s %q (same portable name)", r.Name, s.kind, existing.Name)
		}
	}
	return nil
}

// describeSource renders a resource's origin for collision errors.
func describeSource(r Resource) string {
	if r.LocalPath != "" {
		return fmt.Sprintf("local %s", filepath.Join(r.LocalPath, filepath.FromSlash(r.Path)))
	}
	repo := redactURL(r.Repo)
	if r.Ref != "" {
		return fmt.Sprintf("%s@%s", repo, r.Ref)
	}
	return repo
}

func (c *Config) addResource(slice *[]Resource, kind ResourceKind, r Resource) error {
	if _, err := validateResourceName(r.Name); err != nil {
		return err
	}
	if err := c.checkCollision(kind, r); err != nil {
		return err
	}
	for i, existing := range *slice {
		if existing.Name == r.Name {
			if len(r.Profiles) == 0 && len(existing.Profiles) > 0 {
				r.Profiles = existing.Profiles
			}
			(*slice)[i] = r
			return nil
		}
	}
	*slice = append(*slice, r)
	return nil
}

type batchItem struct {
	Kind     ResourceKind
	Resource Resource
}

func validateBatch(cfg *Config, items []batchItem) error {
	seenInBatch := make(map[string][]batchItem, len(items))
	for _, item := range items {
		if _, err := validateResourceName(item.Resource.Name); err != nil {
			return err
		}
		key := canonicalResourceName(item.Resource.Name)
		// Compare against every prior item sharing the key: a command between
		// two same-name non-command items must not mask their collision.
		for _, existing := range seenInBatch[key] {
			if existing.Kind == item.Kind {
				return fmt.Errorf("%s %q and %q in batch sanitize or case-fold to the same portable name %q",
					item.Kind, item.Resource.Name, existing.Resource.Name, key)
			}
			if existing.Kind != KindCommand && item.Kind != KindCommand {
				return fmt.Errorf("%s %q and %s %q in batch sanitize or case-fold to the same portable name %q",
					item.Kind, item.Resource.Name, existing.Kind, existing.Resource.Name, key)
			}
		}
		seenInBatch[key] = append(seenInBatch[key], item)

		if cfg != nil {
			if err := cfg.checkCollision(item.Kind, item.Resource); err != nil {
				return err
			}
		}
	}
	return nil
}

// partitionBatch splits items into those that may be installed and errors for
// those that may not. Every member of a within-batch canonical-name collision is
// rejected so neither side is written, while unrelated items still proceed.
func partitionBatch(cfg *Config, items []batchItem) ([]batchItem, []error) {
	rejected := make([]bool, len(items))
	for i := range items {
		for j := i + 1; j < len(items); j++ {
			if canonicalResourceName(items[i].Resource.Name) != canonicalResourceName(items[j].Resource.Name) {
				continue
			}
			// Mirror checkCollision: a cross-kind collision involving a command
			// is permitted (commands have no CLI removal path).
			if items[i].Kind != items[j].Kind && (items[i].Kind == KindCommand || items[j].Kind == KindCommand) {
				continue
			}
			rejected[i] = true
			rejected[j] = true
		}
	}

	var accepted []batchItem
	var errs []error
	for i, item := range items {
		if rejected[i] {
			errs = append(errs, fmt.Errorf(
				"resource name %q collides with another new resource in the same batch (portable name %q)",
				item.Resource.Name, canonicalResourceName(item.Resource.Name)))
			continue
		}
		if _, err := validateResourceName(item.Resource.Name); err != nil {
			errs = append(errs, err)
			continue
		}
		if cfg != nil {
			if err := cfg.checkCollision(item.Kind, item.Resource); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		accepted = append(accepted, item)
	}
	return accepted, errs
}

func removeResource(slice *[]Resource, name string) (string, bool) {
	for i, r := range *slice {
		if r.Name == name {
			storedName := r.Name
			*slice = append((*slice)[:i], (*slice)[i+1:]...)
			return storedName, true
		}
	}
	for i, r := range *slice {
		if strings.EqualFold(r.Name, name) {
			storedName := r.Name
			*slice = append((*slice)[:i], (*slice)[i+1:]...)
			return storedName, true
		}
	}
	return "", false
}
