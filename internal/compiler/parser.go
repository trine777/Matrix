package compiler

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

const CurrentCompilerVersion = "1.0.0"

func Parse(manifestPath string) (*Manifest, error) {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("manifest not found: %s", manifestPath)
		}
		return nil, fmt.Errorf("reading manifest: %w", err)
	}

	var m Manifest
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("yaml syntax error: %w", err)
	}

	// Trim all top-level string fields.
	m.CompilerVersion = strings.TrimSpace(m.CompilerVersion)
	m.Room.ID = strings.TrimSpace(m.Room.ID)
	m.Room.RoomKey = strings.TrimSpace(m.Room.RoomKey)
	m.SkillSource = strings.TrimSpace(m.SkillSource)
	m.RoomDefinitionPath = strings.TrimSpace(m.RoomDefinitionPath)

	if m.Room.ID == "" {
		return nil, fmt.Errorf("missing required field: room.id")
	}
	if m.Room.RoomKey == "" {
		return nil, fmt.Errorf("missing required field: room.room_key")
	}

	if m.CompilerVersion != "" {
		if err := checkVersionCompat(m.CompilerVersion); err != nil {
			return nil, err
		}
	}

	return &m, nil
}

func checkVersionCompat(declared string) error {
	dParts := strings.SplitN(declared, ".", 3)
	cParts := strings.SplitN(CurrentCompilerVersion, ".", 3)
	if len(dParts) == 0 || len(cParts) == 0 {
		return nil
	}
	if dParts[0] > cParts[0] {
		return fmt.Errorf("unsupported compiler version: manifest declares %s, compiler is %s",
			declared, CurrentCompilerVersion)
	}
	return nil
}
