package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	log "github.com/sirupsen/logrus"
)

// AuthError represents an authentication error (401)
type AuthError struct {
	StatusCode int
	Message    string
}

func (e *AuthError) Error() string {
	return fmt.Sprintf("authentication failed (status %d): %s", e.StatusCode, e.Message)
}

// IsAuthError checks if an error is an AuthError
func IsAuthError(err error) bool {
	_, ok := err.(*AuthError)
	return ok
}

// Client handles API communication
type Client struct {
	baseURL    string
	httpClient *http.Client
	token      string
}

// Device represents a device from the API
type Device struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	LastSeenAt   string `json:"last_seen_at"`
	RegisteredAt string `json:"registered_at"`
	Role         string `json:"role"`
	IsOnline     bool   `json:"-"` // Populated from status endpoint
}

// DeviceStatus represents device online status
type DeviceStatus struct {
	DeviceID    string `json:"device_id"`
	IsOnline    bool   `json:"is_online"`
	ConnectedAt *int64 `json:"connected_at,omitempty"`
}

// DeviceStatusResponse represents the status API response
type DeviceStatusResponse struct {
	Devices []DeviceStatus `json:"devices"`
	Summary struct {
		Total  int `json:"total"`
		Online int `json:"online"`
	} `json:"summary"`
}

// NewClient creates a new API client
func NewClient(baseURL, token string) *Client {
	return &Client{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
		token: token,
	}
}

// GetDevices fetches the list of devices with their online status
func (c *Client) GetDevices(ctx context.Context) ([]Device, error) {
	// Fetch devices list
	devicesURL := fmt.Sprintf("%s/v1/user/devices", c.baseURL)
	req, err := http.NewRequestWithContext(ctx, "GET", devicesURL, nil)
	if err != nil {
		return nil, err
	}

	// Add authentication - try both cookie and header
	req.AddCookie(&http.Cookie{
		Name:  "session",
		Value: c.token,
	})
	req.Header.Set("Authorization", "Bearer "+c.token)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, Unreachable(c.baseURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode == http.StatusUnauthorized {
			return nil, &AuthError{
				StatusCode: resp.StatusCode,
				Message:    string(body),
			}
		}
		return nil, fmt.Errorf("API error (status %d): %s", resp.StatusCode, string(body))
	}

	var devices []Device
	if err := json.NewDecoder(resp.Body).Decode(&devices); err != nil {
		return nil, fmt.Errorf("failed to parse devices response: %w", err)
	}

	// Fetch status for all devices
	statusURL := fmt.Sprintf("%s/v1/user/devices/status", c.baseURL)
	statusReq, err := http.NewRequestWithContext(ctx, "GET", statusURL, nil)
	if err != nil {
		log.Debugf("Failed to create status request: %v", err)
		return devices, nil // Return devices without status if status fetch fails
	}

	statusReq.AddCookie(&http.Cookie{
		Name:  "session",
		Value: c.token,
	})
	statusReq.Header.Set("Authorization", "Bearer "+c.token)

	statusResp, err := c.httpClient.Do(statusReq)
	if err != nil {
		log.Debugf("Failed to fetch status: %v", err)
		return devices, nil // Return devices without status
	}
	defer statusResp.Body.Close()

	log.Debugf("Status response code: %d", statusResp.StatusCode)

	if statusResp.StatusCode == http.StatusOK {
		body, _ := io.ReadAll(statusResp.Body)
		log.Debugf("Status response body: %s", string(body))

		var statusResponse DeviceStatusResponse
		if err := json.Unmarshal(body, &statusResponse); err == nil {
			log.Debugf("Parsed %d statuses (total: %d, online: %d)",
				len(statusResponse.Devices), statusResponse.Summary.Total, statusResponse.Summary.Online)

			// Create a map for quick lookup
			statusMap := make(map[string]bool)
			for _, s := range statusResponse.Devices {
				log.Debugf("Device %s is online: %v", s.DeviceID, s.IsOnline)
				statusMap[s.DeviceID] = s.IsOnline
			}

			// Update devices with status
			for i := range devices {
				if online, ok := statusMap[devices[i].ID]; ok {
					log.Debugf("Setting device %s online status to: %v", devices[i].ID, online)
					devices[i].IsOnline = online
				}
			}
		} else {
			log.Debugf("Failed to parse status: %v", err)
		}
	}

	return devices, nil
}

func (c *Client) SignOut(ctx context.Context) error {
	return c.revoke(ctx, "/v1/oauth2/user/sessions")
}

func (c *Client) SignOutEverywhere(ctx context.Context) error {
	return c.revoke(ctx, "/v1/oauth2/cli/sessions")
}

func (c *Client) revoke(ctx context.Context, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return Unreachable(c.baseURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusUnauthorized {
		return &AuthError{StatusCode: resp.StatusCode, Message: "signed out"}
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("the server answered %s", resp.Status)
	}
	return nil
}

func Unreachable(server string, err error) error {
	var failed *url.Error
	if errors.As(err, &failed) {
		err = failed.Err
	}
	return fmt.Errorf("could not reach %s, check your internet connection: %w", server, err)
}
