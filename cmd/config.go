package cmd

import (
	"fmt"
	"os"
	"path/filepath"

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
func LoadConfig(dir string) (*Config, error) {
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
	return &cfg, nil
}

// Save writes the manifest to the given agents directory.
func (c *Config) Save(dir string) error {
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

// AddSkill adds a skill to the config, replacing any existing entry with the same name.
func (c *Config) AddSkill(s Resource) { addResource(&c.Skills, s) }

// AddAgent adds an agent to the config, replacing any existing entry with the same name.
func (c *Config) AddAgent(a Resource) { addResource(&c.Agents, a) }

// AddTask adds a task to the config, replacing any existing entry with the same name.
func (c *Config) AddTask(t Resource) { addResource(&c.Tasks, t) }

// AddMemory adds a memory to the config, replacing any existing entry with the same name.
func (c *Config) AddMemory(m Resource) { addResource(&c.Memories, m) }

// AddCommand adds a command to the config, replacing any existing entry with the same name.
func (c *Config) AddCommand(cmd Resource) { addResource(&c.Commands, cmd) }

// RemoveSkill removes a skill by name. Returns false if not found.
func (c *Config) RemoveSkill(name string) bool { return removeResource(&c.Skills, name) }

// RemoveAgent removes an agent by name. Returns false if not found.
func (c *Config) RemoveAgent(name string) bool { return removeResource(&c.Agents, name) }

// RemoveTask removes a task by name. Returns false if not found.
func (c *Config) RemoveTask(name string) bool { return removeResource(&c.Tasks, name) }

// RemoveMemory removes a memory by name. Returns false if not found.
func (c *Config) RemoveMemory(name string) bool { return removeResource(&c.Memories, name) }

// RemoveCommand removes a command by name. Returns false if not found.
func (c *Config) RemoveCommand(name string) bool { return removeResource(&c.Commands, name) }

func addResource(slice *[]Resource, r Resource) {
	for i, existing := range *slice {
		if existing.Name == r.Name {
			(*slice)[i] = r
			return
		}
	}
	*slice = append(*slice, r)
}

func removeResource(slice *[]Resource, name string) bool {
	for i, r := range *slice {
		if r.Name == name {
			*slice = append((*slice)[:i], (*slice)[i+1:]...)
			return true
		}
	}
	return false
}
