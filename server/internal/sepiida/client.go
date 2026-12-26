// Package sepiida delegates Sepiida API calls to Octopus pkg/sepiida.
package sepiida

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	octsepiida "github.com/SchemaBio/Octopus/pkg/sepiida"
)

const maxWorkflowLogResponseBytes = 10 << 20

var ErrNotFound = octsepiida.ErrNotFound

type (
	HTTPStatusError = octsepiida.HTTPStatusError
	Client          = octsepiida.Client
)

// WorkflowLog mirrors the payload returned by GET /api/v1/workflow/log.
type WorkflowLog struct {
	WorkflowID string    `json:"workflow_id"`
	UUID       string    `json:"uuid"`
	AgentID    string    `json:"agent_id,omitempty"`
	Content    string    `json:"content"`
	ByteSize   int64     `json:"byte_size"`
	Truncated  bool      `json:"truncated,omitempty"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// LogClient queries workflow.log snapshots from Sepiida Server without requiring
// changes to the pinned upstream Octopus module.
type LogClient struct {
	baseURL    string
	queryKey   string
	httpClient *http.Client
}

func NewClient(baseURL, queryKey string) *Client {
	return octsepiida.NewClient(baseURL, queryKey)
}

func NewLogClient(baseURL, queryKey string) *LogClient {
	return &LogClient{
		baseURL:    strings.TrimSpace(baseURL),
		queryKey:   strings.TrimSpace(queryKey),
		httpClient: &http.Client{Timeout: 30 * time.Second},
	}
}

// GetWorkflowLog fetches workflow.log for a task UUID and optional agent attempt.
func (c *LogClient) GetWorkflowLog(ctx context.Context, uuid, agentID string) (*WorkflowLog, error) {
	if strings.TrimSpace(c.queryKey) == "" {
		return nil, fmt.Errorf("Sepiida query key is not configured")
	}
	query := url.Values{"uuid": {uuid}}
	if agentID != "" {
		query.Set("agent_id", agentID)
	}
	endpoint, err := joinURL(c.baseURL, "/api/v1/workflow/log?"+query.Encode())
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.queryKey)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxWorkflowLogResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}
	if resp.StatusCode >= 400 {
		if resp.StatusCode == http.StatusNotFound {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, resp.Status)
		}
		return nil, &HTTPStatusError{StatusCode: resp.StatusCode}
	}
	if int64(len(body)) > maxWorkflowLogResponseBytes {
		return nil, fmt.Errorf("Sepiida workflow log response exceeds limit")
	}

	var entry WorkflowLog
	if err := json.Unmarshal(body, &entry); err != nil {
		return nil, fmt.Errorf("failed to parse workflow log response: %w", err)
	}
	if agentID != "" && (entry.UUID != uuid || (entry.AgentID != "" && entry.AgentID != agentID)) {
		return nil, fmt.Errorf("Sepiida returned a workflow log for a different execution")
	}
	return &entry, nil
}

func joinURL(baseURL, endpointPath string) (string, error) {
	return octsepiida.JoinURL(baseURL, endpointPath)
}
