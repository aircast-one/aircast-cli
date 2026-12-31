package publish

import (
	"encoding/json"
	"fmt"
	"slices"
)

var (
	Interpreters = []string{"python3", "node", "sh", "bash"}
	callsDrone   = []string{"drone", "network", "full"}
)

type Manifest struct {
	ID          string   `json:"id"`
	Version     string   `json:"version"`
	Name        string   `json:"name"`
	Run         []string `json:"run"`
	Port        int      `json:"port"`
	Permissions []string `json:"permissions"`
}

func (m Manifest) MayAskDrone() bool {
	return m.Port != 0 || slices.ContainsFunc(m.Permissions, func(name string) bool { return slices.Contains(callsDrone, name) })
}

func parseManifest(raw []byte) (Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return Manifest{}, fmt.Errorf("%s can't be read: %w", manifestFile, err)
	}
	return m, nil
}
