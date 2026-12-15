package clientapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

type GatewayUsage struct {
	Input       int64  `json:"input_tokens"`
	Output      int64  `json:"output_tokens"`
	CacheRead   int64  `json:"cache_read_tokens"`
	CacheWrite  int64  `json:"cache_write_tokens"`
	Tokens      int64  `json:"tokens"`
	Requests    int64  `json:"requests"`
	Unavailable int64  `json:"unavailable"`
	Swarm       string `json:"swarm,omitempty"`
	Agent       string `json:"agent,omitempty"`
}

type BudgetReport struct {
	GatewayUsage
	Project string         `json:"project"`
	Limit   *string        `json:"limit"`
	Status  string         `json:"status"`
	Swarms  []GatewayUsage `json:"swarms"`
	Agents  []GatewayUsage `json:"agents"`
}

// ProjectBudget reads the budget or sets it to a decimal token count or "unlimited".
func (c *Client) ProjectBudget(ctx context.Context, id, limit string) (BudgetReport, error) {
	method := http.MethodGet
	var body []byte
	if limit != "" {
		method = http.MethodPut
		var value *string
		if limit != "unlimited" {
			value = &limit
		}
		body, _ = json.Marshal(map[string]*string{"limit": value})
	}
	var report BudgetReport
	err := c.call(ctx, method, "/api/projects/"+url.PathEscape(id)+"/budget", body, &report)
	return report, err
}
