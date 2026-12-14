/*
 * JuiceFS, Copyright 2026 Juicedata, Inc.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package qos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// LeaseLevel is one tokenBucket of a grant request. The client sends the chain
// from the level being charged up to the tenant cap, with the rate of each
// level, so the counter does not need a copy of the policy tree.
type LeaseLevel struct {
	Ino  uint64 `json:"ino"`
	Rate uint64 `json:"rate"`
}

// LeaseClient asks a shared counter service for tokens. A counter guarantees
// that the sum of all grants never exceeds the tenant cap, which is what makes
// several mounts share one budget.
type LeaseClient interface {
	Grant(ctx context.Context, tenant string, levels []LeaseLevel, dim string, want int64) (int64, error)
}

// HTTPLeaseClient is the default LeaseClient: it talks to juicefs qosd.
type HTTPLeaseClient struct {
	URL     string
	Token   string
	HTTP    *http.Client
	Retries int
}

// NewHTTPLeaseClient creates a client for the counter service at url. An
// empty token means the service does not require authentication. retries is
// the number of retries after a failed request, in the same spirit as
// --io-retries (0 disables retrying).
func NewHTTPLeaseClient(url, token string, retries int) *HTTPLeaseClient {
	if retries < 0 {
		retries = 0
	}
	return &HTTPLeaseClient{
		URL:     strings.TrimRight(url, "/"),
		Token:   token,
		HTTP:    &http.Client{Timeout: 5 * time.Second},
		Retries: retries,
	}
}

type grantRequest struct {
	Tenant string       `json:"tenant"`
	Dim    string       `json:"dim"`
	Want   int64        `json:"want"`
	Levels []LeaseLevel `json:"levels"`
}

type grantResponse struct {
	Granted int64  `json:"granted"`
	Error   string `json:"error,omitempty"`
}

func (c *HTTPLeaseClient) Grant(ctx context.Context, tenant string, levels []LeaseLevel, dim string, want int64) (int64, error) {
	if want <= 0 || len(levels) == 0 {
		return 0, nil
	}
	body, err := json.Marshal(grantRequest{Tenant: tenant, Dim: dim, Want: want, Levels: levels})
	if err != nil {
		return 0, err
	}
	attempts := c.Retries + 1
	var lastErr error
	for i := 0; i < attempts; i++ {
		if i > 0 {
			wait := RetryDelay(i)
			logger.Warnf("qos: lease grant to %s failed: %s; retry %d/%d in %s", c.URL, lastErr, i, c.Retries, wait)
			if !sleepWithCancel(ctx, wait) {
				return 0, context.Canceled
			}
		}
		n, err := c.grantOnce(ctx, body)
		if err == nil {
			return n, nil
		}
		lastErr = err
		if !Retryable(err) {
			return 0, err
		}
	}
	logger.Warnf("qos: lease grant to %s failed after %d attempts: %s", c.URL, attempts, lastErr)
	return 0, fmt.Errorf("lease grant: %s (after %d attempts)", lastErr, attempts)
}

func (c *HTTPLeaseClient) grantOnce(ctx context.Context, body []byte) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+"/v1/grant", bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return 0, &HTTPError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(data))}
	}
	var out grantResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return 0, fmt.Errorf("lease grant: invalid response: %w", err)
	}
	if out.Error != "" {
		return 0, fmt.Errorf("lease grant: %s", out.Error)
	}
	return out.Granted, nil
}
