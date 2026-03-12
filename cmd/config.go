package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Skill represents a skill entry in the manifest.
type Skill struct {
	Name string `yaml:"name"`
	Repo string `yaml:"repo"`
	Path string `yaml:"path"`
	Ref  string `yaml:"ref,omitempty"`
}

// Config represents the sage.yaml manifest.
type Config struct {
	Skills []Skill `yaml:"skills,omitempty"`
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
func (c *Config) AddSkill(s Skill) {
	for i, existing := range c.Skills {
		if existing.Name == s.Name {
			c.Skills[i] = s
			return
		}
	}
	c.Skills = append(c.Skills, s)
}

// RemoveSkill removes a skill by name. Returns false if not found.
func (c *Config) RemoveSkill(name string) bool {
	for i, s := range c.Skills {
		if s.Name == name {
			c.Skills = append(c.Skills[:i], c.Skills[i+1:]...)
			return true
		}
	}
	return false
}
