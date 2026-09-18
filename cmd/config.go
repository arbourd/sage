package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Resource represents a tracked entry in the manifest (skill, agent, task, or memory).
// Remote resources set Repo (and optionally Ref); local resources set LocalPath instead.
// Path is the sub-path within the repo or local directory ("." when the root is the resource itself).
type Resource struct {
	Name      string `yaml:"name"`
	Repo      string `yaml:"repo"`
	Path      string `yaml:"path"`
	Ref       string `yaml:"ref,omitempty"`
	LocalPath string `yaml:"local_path,omitempty"`
}

// Skill is an alias for Resource, retained for backward compatibility.
type Skill = Resource

// Config represents the sage.yaml manifest.
type Config struct {
	Skills   []Resource `yaml:"skills,omitempty"`
	Agents   []Resource `yaml:"agents,omitempty"`
	Tasks    []Resource `yaml:"tasks,omitempty"`
	Memories []Resource `yaml:"memories,omitempty"`
	Commands []Resource `yaml:"commands,omitempty"`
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
		return &Config{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	if validate {
		if err := cfg.Validate(); err != nil {
			return nil, fmt.Errorf("invalid manifest %s: %w", path, err)
		}
	}
	return &cfg, nil
}

// Save writes the manifest to the given agents directory.
func (c *Config) Save(dir string) error {
	path := filepath.Join(dir, "sage.yaml")
	if err := c.Validate(); err != nil {
		return fmt.Errorf("invalid manifest %s: %w", path, err)
	}
	data, err := yaml.Marshal(c)
	if err != nil {
		return fmt.Errorf("marshaling config: %w", err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

// SaveForRemove writes the manifest to the given agents directory without requiring
// all remaining entries to be valid, allowing incremental cleanup of invalid entries.
func (c *Config) SaveForRemove(dir string) error {
	path := filepath.Join(dir, "sage.yaml")
	data, err := yaml.Marshal(c)
	if err != nil {
		return fmt.Errorf("marshaling config: %w", err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

// Validate validates all resource entries in the manifest, checking that every
// name is valid and that no two resources in the same collection sanitize or
// case-fold to the same portable name.
func (c *Config) Validate() error {
	if err := validateResourceSlice("skill", c.Skills); err != nil {
		return err
	}
	if err := validateResourceSlice("agent", c.Agents); err != nil {
		return err
	}
	if err := validateResourceSlice("task", c.Tasks); err != nil {
		return err
	}
	if err := validateResourceSlice("memory", c.Memories); err != nil {
		return err
	}
	// Commands are intentionally not validated here. They have no lifecycle
	// command group, so a legacy-invalid entry could not be removed through the
	// CLI and would brick list/sync/add. Command names are still validated when
	// they are added.
	return nil
}

func validateResourceSlice(kind string, resources []Resource) error {
	seen := make(map[string]string, len(resources))
	for _, r := range resources {
		if _, err := validateResourceName(r.Name); err != nil {
			return fmt.Errorf("invalid %s name %q: %w", kind, r.Name, err)
		}
		key := canonicalResourceName(r.Name)
		if existing, ok := seen[key]; ok {
			return fmt.Errorf("%s %q and %q sanitize or case-fold to the same portable name %q", kind, r.Name, existing, key)
		}
		seen[key] = r.Name
	}
	return nil
}

// AddSkill adds a skill to the config, replacing any existing entry with the same name.
func (c *Config) AddSkill(s Resource) error { return addResource(&c.Skills, s) }

// AddAgent adds an agent to the config, replacing any existing entry with the same name.
func (c *Config) AddAgent(a Resource) error { return addResource(&c.Agents, a) }

// AddTask adds a task to the config, replacing any existing entry with the same name.
func (c *Config) AddTask(t Resource) error { return addResource(&c.Tasks, t) }

// AddMemory adds a memory to the config, replacing any existing entry with the same name.
func (c *Config) AddMemory(m Resource) error { return addResource(&c.Memories, m) }

// AddCommand adds a command to the config, replacing any existing entry with the same name.
func (c *Config) AddCommand(cmd Resource) error { return addResource(&c.Commands, cmd) }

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

func addResource(slice *[]Resource, r Resource) error {
	if _, err := validateResourceName(r.Name); err != nil {
		return err
	}
	rKey := canonicalResourceName(r.Name)
	for i, existing := range *slice {
		if existing.Name == r.Name {
			(*slice)[i] = r
			return nil
		}
		if canonicalResourceName(existing.Name) == rKey {
			return fmt.Errorf("resource name %q collides with existing %q (same portable name)", r.Name, existing.Name)
		}
	}
	*slice = append(*slice, r)
	return nil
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
