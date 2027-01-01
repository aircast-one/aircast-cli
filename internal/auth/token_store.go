package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// TokenStore handles persistent storage of authentication tokens
type TokenStore struct {
	configDir string
}

type savedLogins struct {
	Logins map[string]string `json:"logins"`
}

// NewTokenStore creates a new token store
func NewTokenStore() (*TokenStore, error) {
	// Use ~/.aircast for config directory
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get home directory: %w", err)
	}

	configDir := filepath.Join(homeDir, ".aircast")

	// Create directory if it doesn't exist
	if err := os.MkdirAll(configDir, 0700); err != nil {
		return nil, fmt.Errorf("failed to create config directory: %w", err)
	}

	return &TokenStore{
		configDir: configDir,
	}, nil
}

// GetTokenPath returns the path to the token file
func (ts *TokenStore) GetTokenPath() string {
	return filepath.Join(ts.configDir, "token.json")
}

// SaveToken saves a token to disk
func (ts *TokenStore) SaveToken(apiURL, token string) error {
	logins, _ := ts.logins()
	logins[server(apiURL)] = token
	return ts.write(logins)
}

// LoadToken loads a token from disk
func (ts *TokenStore) LoadToken(apiURL string) (string, error) {
	logins, err := ts.logins()
	return logins[server(apiURL)], err
}

// DeleteToken deletes the stored token
func (ts *TokenStore) DeleteToken(apiURL string) error {
	logins, err := ts.logins()
	if err != nil {
		return err
	}
	delete(logins, server(apiURL))
	return ts.write(logins)
}

func server(apiURL string) string { return strings.TrimRight(apiURL, "/") }

func (ts *TokenStore) logins() (map[string]string, error) {
	data, err := os.ReadFile(ts.GetTokenPath())
	if os.IsNotExist(err) {
		return map[string]string{}, nil
	}
	if err != nil {
		return map[string]string{}, fmt.Errorf("failed to read token file: %w", err)
	}
	var saved savedLogins
	if err := json.Unmarshal(data, &saved); err != nil {
		return map[string]string{}, fmt.Errorf("failed to parse token file: %w", err)
	}
	if saved.Logins == nil {
		return map[string]string{}, nil
	}
	return saved.Logins, nil
}

func (ts *TokenStore) write(logins map[string]string) error {
	data, err := json.MarshalIndent(savedLogins{Logins: logins}, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal token: %w", err)
	}
	file, err := os.CreateTemp(ts.configDir, "token-*.json")
	if err != nil {
		return fmt.Errorf("failed to write token file: %w", err)
	}
	defer func() { _ = os.Remove(file.Name()) }()
	_, err = file.Write(data)
	if err = errors.Join(err, file.Close()); err != nil {
		return fmt.Errorf("failed to write token file: %w", err)
	}
	if err := os.Rename(file.Name(), ts.GetTokenPath()); err != nil {
		return fmt.Errorf("failed to write token file: %w", err)
	}
	return nil
}
