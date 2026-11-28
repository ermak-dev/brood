// Copyright (c) 2026 Anton Ermak
// SPDX-License-Identifier: MIT

// Package glmquota reads coding plan usage from Z.ai.
package glmquota

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const endpoint = "https://api.z.ai/api/monitor/usage/quota/limit"
const maxResponseBytes = 1 << 20

// Новый HTTP/1.1 канал для каждого запроса: транспорт не повторит GET при обрыве старого соединения.
var transport = func() *http.Transport {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	return &http.Transport{
		Protocols:              protocols,
		DisableKeepAlives:      true,
		MaxResponseHeaderBytes: 64 << 10,
	}
}()

// Bucket reports the available fraction of one provider quota window.
type Bucket struct {
	Window            string  `json:"window"`
	RemainingFraction float64 `json:"remainingFraction"`
	ResetTime         string  `json:"resetTime,omitempty"`
}

// Quota is a plugin quota response for one account.
type Quota struct {
	Subscription *Subscription `json:"subscription,omitempty"`
	Groups       []Group       `json:"groups"`
}

// Subscription identifies the coding plan reported by Z.ai.
type Subscription struct {
	TierName string `json:"tierName"`
	Plan     string `json:"plan"`
}

// Group contains the windows belonging to one quota allowance.
type Group struct {
	DisplayName string   `json:"displayName"`
	Buckets     []Bucket `json:"buckets"`
}

// Fetch reads quota once, using key only for the fixed Z.ai endpoint.
func Fetch(ctx context.Context, key string) (*Quota, error) { return fetch(ctx, key, transport) }

func fetch(ctx context.Context, key string, rt http.RoundTripper) (*Quota, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, errors.New("a Z.ai API key is required to read quota")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("could not prepare the Z.ai quota request")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	// RoundTrip выполняет один обмен и не следует перенаправлениям, даже на том же хосте.
	resp, err := rt.RoundTrip(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("could not reach the Z.ai quota endpoint")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Z.ai quota endpoint returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, errors.New("could not read the Z.ai quota response")
	}
	if len(body) > maxResponseBytes {
		return nil, errors.New("Z.ai quota response exceeds the size limit")
	}
	var wire struct {
		Success *bool `json:"success"`
		Data    struct {
			Level  string  `json:"level"`
			Plan   string  `json:"plan"`
			Limits []limit `json:"limits"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &wire) != nil {
		return nil, errors.New("Z.ai returned malformed quota data")
	}
	if wire.Success != nil && !*wire.Success {
		return nil, errors.New("Z.ai rejected the quota request")
	}
	buckets := make([]Bucket, 0, len(wire.Data.Limits))
	for _, l := range wire.Data.Limits {
		if b, ok := l.bucket(); ok {
			buckets = append(buckets, b)
		}
	}
	quota := &Quota{Groups: []Group{{DisplayName: "GLM Coding Plan", Buckets: buckets}}}
	level, plan := strings.TrimSpace(wire.Data.Level), strings.TrimSpace(wire.Data.Plan)
	if plan == "" {
		plan = level
	}
	if plan != "" {
		quota.Subscription = &Subscription{TierName: level, Plan: plan}
	}
	return quota, nil
}

type limit struct {
	Type          string      `json:"type"`
	Unit          json.Number `json:"unit"`
	Number        json.Number `json:"number"`
	Usage         json.Number `json:"usage"`
	Remaining     json.Number `json:"remaining"`
	NextResetTime json.Number `json:"nextResetTime"`
}

func (l limit) bucket() (Bucket, bool) {
	// number задаёт длину окна, а usage — доступный за это окно объём.
	total, e1 := l.Usage.Float64()
	remaining, e2 := l.Remaining.Float64()
	if e1 != nil || e2 != nil || total <= 0 {
		return Bucket{}, false
	}
	b := Bucket{Window: l.window(), RemainingFraction: min(1, max(0, remaining/total))}
	if ms, err := l.NextResetTime.Float64(); err == nil && ms > 0 {
		b.ResetTime = time.UnixMilli(int64(ms)).UTC().Format(time.RFC3339)
	}
	return b, true
}
func (l limit) window() string {
	unit, e1 := l.Unit.Float64()
	number, e2 := l.Number.Float64()
	label := strings.TrimSpace(l.Type)
	if label == "" {
		label = "window"
	}
	if e1 != nil || e2 != nil {
		return label
	}
	switch unit {
	case 3:
		return fmt.Sprintf("%gh", number)
	case 6:
		if number == 1 {
			return "weekly"
		}
		return fmt.Sprintf("%g weeks", number)
	}
	return fmt.Sprintf("%s (unit %g ×%g)", label, unit, number)
}
