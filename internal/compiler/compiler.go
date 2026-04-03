package compiler

import (
	"fmt"
	"path/filepath"
	"time"
)

type CompileOptions struct {
	ManifestPath string
	OutputDir    string // default: build/{room_key}
	RegisterURL  string // empty = skip registration
	ValidateOnly bool
	JSON         bool // output results as JSON
}

type CompileResult struct {
	Room       *ResolvedRoom      `json:"room,omitempty"`
	Validation []ValidationResult `json:"validation"`
	OutputDir  string             `json:"output_dir,omitempty"`
	Registered bool               `json:"registered"`
	Duration   time.Duration      `json:"duration"`
}

func Compile(opts CompileOptions) (*CompileResult, error) {
	start := time.Now()

	// Stage 1: Parse
	manifest, err := Parse(opts.ManifestPath)
	if err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}

	// Resolve room_definition_path relative to manifest dir if not absolute.
	if manifest.RoomDefinitionPath != "" && !filepath.IsAbs(manifest.RoomDefinitionPath) {
		manifest.RoomDefinitionPath = filepath.Join(
			filepath.Dir(opts.ManifestPath), manifest.RoomDefinitionPath)
	}

	// Resolve skill_source relative to manifest dir if not absolute.
	if manifest.SkillSource != "" && !filepath.IsAbs(manifest.SkillSource) {
		manifest.SkillSource = filepath.Join(
			filepath.Dir(opts.ManifestPath), manifest.SkillSource)
	}

	// Resolve quality_profile_source relative to manifest dir if not absolute.
	if manifest.QualityProfileSource != "" && !filepath.IsAbs(manifest.QualityProfileSource) {
		manifest.QualityProfileSource = filepath.Join(
			filepath.Dir(opts.ManifestPath), manifest.QualityProfileSource)
	}

	// Stage 2: Validate
	results := Validate(manifest, manifest.SkillSource)
	if HasErrors(results) {
		return &CompileResult{
			Validation: results,
			Duration:   time.Since(start),
		}, fmt.Errorf("validation failed: %d errors", CountErrors(results))
	}
	if opts.ValidateOnly {
		return &CompileResult{
			Validation: results,
			Duration:   time.Since(start),
		}, nil
	}

	// Stage 3: Resolve
	room, err := Resolve(manifest, manifest.SkillSource)
	if err != nil {
		return nil, fmt.Errorf("resolve: %w", err)
	}

	// Stage 4: Emit
	outDir := opts.OutputDir
	if outDir == "" {
		outDir = filepath.Join("build", manifest.Room.RoomKey)
	}
	if err := Emit(room, results, outDir); err != nil {
		return nil, fmt.Errorf("emit: %w", err)
	}

	// Stage 5: Register (optional)
	registered := false
	if opts.RegisterURL != "" {
		if err := RegisterViaAPI(room, opts.RegisterURL, outDir); err != nil {
			return nil, fmt.Errorf("register: %w", err)
		}
		registered = true
	}

	return &CompileResult{
		Room:       room,
		Validation: results,
		OutputDir:  outDir,
		Registered: registered,
		Duration:   time.Since(start),
	}, nil
}
