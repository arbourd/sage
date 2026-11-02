package cmd

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestExpandProfilesTransitiveAndCycleSafe(t *testing.T) {
	cfg := &Config{
		SchemaVersion: CurrentSchemaVersion,
		Profiles: map[string]ProfileSpec{
			"core":     {Description: "Baseline"},
			"go":       {Description: "Go engineering", Includes: []string{"core"}},
			"game-dev": {Description: "2D games", Includes: []string{"go", "cycle-a"}},
			"cycle-a":  {Includes: []string{"cycle-b"}},
			"cycle-b":  {Includes: []string{"cycle-a"}},
		},
	}

	got := cfg.ExpandProfiles([]string{"game-dev, go"})
	want := []string{"game-dev", "go", "core", "cycle-a", "cycle-b"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ExpandProfiles = %v, want %v", got, want)
	}
}

func TestValidateProfilesDidYouMean(t *testing.T) {
	cfg := &Config{
		SchemaVersion: CurrentSchemaVersion,
		Profiles: map[string]ProfileSpec{
			"core":     {},
			"go":       {},
			"game-dev": {},
			"writing":  {},
		},
	}

	valid, err := cfg.ValidateProfiles([]string{"Game-Dev", "go"})
	if err != nil {
		t.Fatalf("ValidateProfiles unexpected error: %v", err)
	}
	if !reflect.DeepEqual(valid, []string{"game-dev", "go"}) {
		t.Fatalf("ValidateProfiles = %v, want [game-dev go]", valid)
	}

	_, err = cfg.ValidateProfiles([]string{"gamedev"})
	if err == nil || !strings.Contains(err.Error(), `did you mean "game-dev"?`) {
		t.Fatalf("expected did-you-mean suggestion for gamedev, got: %v", err)
	}
}

func TestDetectProfilesFilesAndGrep(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module example.com/mygame\n\nrequire github.com/hajimehoshi/ebiten/v2 v2.8.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "GDD.md"), []byte("# Game Design Document\n"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := &Config{
		SchemaVersion: CurrentSchemaVersion,
		Profiles: map[string]ProfileSpec{
			"go": {
				DetectFiles: []string{"go.mod"},
			},
			"game-dev": {
				Includes:    []string{"go"},
				DetectFiles: []string{"GDD.md"},
				DetectGrep:  []string{"go.mod:github.com/hajimehoshi/ebiten"},
			},
			"writing": {
				DetectFiles: []string{"concept.md", "plan.md"},
			},
		},
	}

	matches, err := cfg.DetectProfiles(tmp)
	if err != nil {
		t.Fatalf("DetectProfiles: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches, got %+v", matches)
	}
	if matches[0].Profile != "game-dev" || len(matches[0].Reasons) != 2 {
		t.Fatalf("unexpected game-dev match: %+v", matches[0])
	}
	if matches[1].Profile != "go" || len(matches[1].Reasons) != 1 {
		t.Fatalf("unexpected go match: %+v", matches[1])
	}
}

func TestConfigPreservesProfilesOnRoundTripAndReAdd(t *testing.T) {
	tmp := t.TempDir()
	cfg := &Config{
		SchemaVersion:  CurrentSchemaVersion,
		ActiveProfiles: []string{"core"},
		Profiles: map[string]ProfileSpec{
			"core":     {Description: "Core skills"},
			"game-dev": {Description: "Game dev", Includes: []string{"go"}},
		},
	}
	if err := cfg.AddSkill(Resource{
		Name:      "balance-check",
		LocalPath: "~/code/steve-skills",
		Path:      "balance-check",
		Profiles:  []string{"game-dev"},
	}); err != nil {
		t.Fatalf("AddSkill: %v", err)
	}

	// Re-adding without Profiles must preserve existing Profiles.
	if err := cfg.AddSkill(Resource{
		Name:      "balance-check",
		LocalPath: "~/code/steve-skills",
		Path:      "balance-check",
	}); err != nil {
		t.Fatalf("re-AddSkill: %v", err)
	}
	if !reflect.DeepEqual(cfg.Skills[0].Profiles, []string{"game-dev"}) {
		t.Fatalf("expected Profiles [game-dev] to be preserved, got %v", cfg.Skills[0].Profiles)
	}

	if err := cfg.Save(tmp); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := LoadConfig(tmp)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !reflect.DeepEqual(loaded.ActiveProfiles, []string{"core"}) {
		t.Fatalf("loaded.ActiveProfiles = %v, want [core]", loaded.ActiveProfiles)
	}
	if !reflect.DeepEqual(loaded.Skills[0].Profiles, []string{"game-dev"}) {
		t.Fatalf("loaded.Skills[0].Profiles = %v, want [game-dev]", loaded.Skills[0].Profiles)
	}
}
