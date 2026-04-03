package compiler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"
)

// RegisterViaAPI pushes all assets in a compiled bundle to the Matrix admin API.
// Order: skills → cells → nodes → workflows → room (FK dependency chain).
func RegisterViaAPI(room *ResolvedRoom, baseURL, outDir string) error {
	client := &http.Client{Timeout: 30 * time.Second}

	if outDir == "" {
		outDir = filepath.Join("build", room.Manifest.Room.RoomKey)
	}

	manifestPath := filepath.Join(outDir, "manifest.yaml")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("reading manifest for registration: %w", err)
	}

	var manifest struct {
		Assets struct {
			Skills    []string `yaml:"skills"`
			Cells     []string `yaml:"cells"`
			Nodes     []string `yaml:"nodes"`
			Workflows []string `yaml:"workflows"`
			Room      []string `yaml:"room"`
		} `yaml:"assets"`
	}
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		return fmt.Errorf("parsing manifest: %w", err)
	}

	// Endpoint path differs for node ("register-node-template", not "register-node").
	endpointMap := map[string]string{
		"skill":    "/api/admin/register-skill",
		"cell":     "/api/admin/register-cell",
		"node":     "/api/admin/register-node-template",
		"workflow": "/api/admin/register-workflow",
		"room":     "/api/admin/register-room",
	}

	order := []struct {
		assetType string
		paths     []string
	}{
		{"skill", manifest.Assets.Skills},
		{"cell", manifest.Assets.Cells},
		{"node", manifest.Assets.Nodes},
		{"workflow", manifest.Assets.Workflows},
		{"room", manifest.Assets.Room},
	}

	registered := 0
	skipped := 0
	for _, group := range order {
		endpoint := endpointMap[group.assetType]
		for _, relPath := range group.paths {
			absPath := filepath.Join(outDir, relPath)
			created, err := registerAsset(client, baseURL+endpoint, absPath)
			if err != nil {
				return fmt.Errorf("register %s %s: %w", group.assetType, filepath.Base(absPath), err)
			}
			if created {
				registered++
			} else {
				skipped++
			}
		}
	}

	fmt.Printf("registration complete: %d created, %d skipped (already exist)\n", registered, skipped)
	return nil
}

// registerAsset reads a YAML asset file, converts to JSON, and POSTs to the endpoint.
func registerAsset(client *http.Client, url, filePath string) (bool, error) {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return false, fmt.Errorf("reading %s: %w", filePath, err)
	}

	// YAML → generic map → JSON (admin API expects JSON).
	var obj interface{}
	if err := yaml.Unmarshal(raw, &obj); err != nil {
		return false, fmt.Errorf("parsing %s: %w", filePath, err)
	}
	obj = normalizeForJSON(obj)

	jsonData, err := json.Marshal(obj)
	if err != nil {
		return false, fmt.Errorf("marshaling %s to JSON: %w", filePath, err)
	}

	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(jsonData))
	if err != nil {
		return false, fmt.Errorf("creating request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return false, fmt.Errorf("cannot connect: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated:
		return true, nil
	case http.StatusConflict:
		return false, nil
	default:
		body, _ := io.ReadAll(resp.Body)
		return false, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}
}

// normalizeForJSON converts YAML-decoded values to JSON-compatible types.
// YAML decodes map keys as interface{}, JSON needs string keys.
func normalizeForJSON(v interface{}) interface{} {
	switch val := v.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(val))
		for k, v := range val {
			out[k] = normalizeForJSON(v)
		}
		return out
	case map[interface{}]interface{}:
		out := make(map[string]interface{}, len(val))
		for k, v := range val {
			out[fmt.Sprintf("%v", k)] = normalizeForJSON(v)
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(val))
		for i, v := range val {
			out[i] = normalizeForJSON(v)
		}
		return out
	default:
		return v
	}
}
