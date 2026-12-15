package clientapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
)

type InboxMessage struct {
	ID                int64  `json:"id"`
	Project           string `json:"project"`
	Swarm             string `json:"swarm"`
	SwarmID           string `json:"swarm_id"`
	Agent             string `json:"agent"`
	Generation        int64  `json:"generation"`
	Message           string `json:"message"`
	CreatedAt         string `json:"created_at"`
	Read              bool   `json:"read"`
	ArtifactVersionID string `json:"artifact_version_id,omitempty"`
	ArtifactURL       string `json:"artifact_url,omitempty"`
}

func (c *Client) Inbox(ctx context.Context, before int64) ([]InboxMessage, error) {
	path := "/api/inbox"
	if before > 0 {
		path += "?before=" + strconv.FormatInt(before, 10)
	}
	var items []InboxMessage
	err := c.call(ctx, http.MethodGet, path, nil, &items)
	return items, err
}

func (c *Client) ReadInbox(ctx context.Context, id int64) (InboxMessage, error) {
	var item InboxMessage
	err := c.call(ctx, http.MethodPost, fmt.Sprintf("/api/inbox/%d/read", id), []byte("{}"), &item)
	return item, err
}

func (c *Client) ReplyInbox(ctx context.Context, id int64, text string) (string, error) {
	body, _ := json.Marshal(map[string]string{"message": text})
	var result struct {
		Outcome string `json:"outcome"`
	}
	err := c.call(ctx, http.MethodPost, fmt.Sprintf("/api/inbox/%d/reply", id), body, &result)
	var refusal *APIError
	if errors.As(err, &refusal) || errors.Is(err, ErrSessionExpired) {
		return "", err
	}
	if err != nil || result.Outcome != "queued" && result.Outcome != "delivered" && result.Outcome != "completed" {
		return "", errors.New("reply delivery unconfirmed; check the agent before resending")
	}
	return result.Outcome, nil
}
