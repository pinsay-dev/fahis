package benchsite

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type Round struct {
	ID       string      `json:"id"`
	Status   string      `json:"status"` // "measured" or "planned"
	Headline bool        `json:"headline"`
	Home     bool        `json:"home"` // the round the v2 pages' numbers quote; none = the headline round
	Date     string      `json:"date"`
	App      App         `json:"app"`
	Device   Device      `json:"device"`
	Tools    []RoundTool `json:"tools"`
	Report   string      `json:"report"`
	Kind     string      `json:"kind"`            // "" = the phone-round layout, "tv" = the Android TV layout, "authoring" = one AI-authoring round
	Agent    *RoundAgent `json:"agent,omitempty"` // the agent that authored the tests (authoring rounds)
	Sample   string      `json:"sample"`          // the scenario shown in the sample viewer (authoring rounds)
	Dir      string      `json:"-"`               // absolute folder of round.json
}

type App struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Commit  string `json:"commit"`
	URL     string `json:"url"`
}

type Device struct {
	Kind  string `json:"kind"`
	API   string `json:"api"`
	ABI   string `json:"abi"`
	Image string `json:"image"`
}

type RoundTool struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

type RoundAgent struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Model   string `json:"model"`
}

func LoadRounds(roundsDir string) ([]Round, error) {
	paths, err := filepath.Glob(filepath.Join(roundsDir, "*", "round.json"))
	if err != nil {
		return nil, err
	}
	var rounds []Round
	for _, path := range paths {
		r, err := loadRound(path)
		if err != nil {
			return nil, err
		}
		rounds = append(rounds, r)
	}
	headlines := 0
	for _, r := range rounds {
		if !r.Headline {
			continue
		}
		if r.Status != "measured" {
			return nil, fmt.Errorf("benchsite: round %s: a planned round cannot be the headline", r.ID)
		}
		headlines++
	}
	if headlines != 1 {
		return nil, fmt.Errorf("benchsite: %s: exactly one measured round must have \"headline\": true, found %d", roundsDir, headlines)
	}
	homes := 0
	for _, r := range rounds {
		if !r.Home {
			continue
		}
		if r.Status != "measured" || r.Kind != "" {
			return nil, fmt.Errorf("benchsite: round %s: the home round must be a measured phone round", r.ID)
		}
		homes++
	}
	if homes > 1 {
		return nil, fmt.Errorf("benchsite: %s: at most one round may have \"home\": true, found %d", roundsDir, homes)
	}
	slices.SortStableFunc(rounds, func(a, b Round) int {
		if a.Status != b.Status {
			if a.Status == "measured" {
				return -1
			}
			return 1
		}
		if a.Kind != b.Kind {
			if a.Kind == "" {
				return -1
			}
			if b.Kind == "" {
				return 1
			}
		}
		return strings.Compare(a.ID, b.ID)
	})
	return rounds, nil
}

func loadRound(path string) (Round, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Round{}, err
	}
	var r Round
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return Round{}, fmt.Errorf("%s: %w", path, err)
	}
	if dec.More() {
		return Round{}, fmt.Errorf("%s: more than one JSON value", path)
	}
	dir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return Round{}, err
	}
	folder := filepath.Base(dir)
	if r.ID != folder {
		return Round{}, fmt.Errorf("%s: id %q is not the folder name %q", path, r.ID, folder)
	}
	if r.Status != "measured" && r.Status != "planned" {
		return Round{}, fmt.Errorf("%s: status %q is not \"measured\" or \"planned\"", path, r.Status)
	}
	if r.Kind != "" && r.Kind != "tv" && r.Kind != "authoring" {
		return Round{}, fmt.Errorf("%s: kind %q is not \"\", \"tv\" or \"authoring\"", path, r.Kind)
	}
	seen := make(map[string]bool, len(r.Tools))
	for _, t := range r.Tools {
		if seen[t.ID] {
			return Round{}, fmt.Errorf("%s: tool %q twice", path, t.ID)
		}
		seen[t.ID] = true
	}
	if len(r.Tools) == 0 {
		return Round{}, fmt.Errorf("%s: no tool", path)
	}
	if r.Status == "measured" {
		if r.Report == "" {
			return Round{}, fmt.Errorf("%s: measured round without a report", path)
		}
		if _, err := os.Stat(filepath.Join(dir, r.Report)); err != nil {
			return Round{}, fmt.Errorf("%s: report %q: %w", path, r.Report, err)
		}
	}
	r.Dir = dir
	return r, nil
}
