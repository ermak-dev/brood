// Copyright (c) 2026 Anton Ermak
// SPDX-License-Identifier: MIT

package glmquota

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// FEATURE: Ответ квоты в формате плагина.
// SPEC: Уровень берётся из ответа Z.ai; неизвестная подписка не выдумывается.
func TestFetch(t *testing.T) {
	const captured = `{"code":200,"msg":"Operation successful","data":{"limits":[{"type":"CREDIT_LIMIT","unit":3,"number":5,"usage":28000,"currentValue":0,"remaining":28000,"percentage":0},{"type":"CREDIT_LIMIT","unit":6,"number":1,"usage":140000,"currentValue":140092,"remaining":0,"percentage":100,"nextResetTime":1792750961999}],"level":"max"},"success":true}`
	for _, tc := range []struct{ name, body, want string }{
		{"captured windows", captured, `[{"window":"5h","remainingFraction":1},{"window":"weekly","remainingFraction":0,"resetTime":"2026-10-23T10:22:41Z"}]`},
		{"allowance is usage not window size", `{"data":{"limits":[{"unit":3,"number":5,"usage":2000,"remaining":500}]}}`, `[{"window":"5h","remainingFraction":0.25}]`},
		{"unknown unit and clamping", `{"data":{"limits":[{"type":"CREDIT_LIMIT","unit":99,"number":10,"usage":10,"remaining":11},{"unit":6,"number":2,"usage":10,"remaining":-1}]}}`, `[{"window":"CREDIT_LIMIT (unit 99 ×10)","remainingFraction":1},{"window":"2 weeks","remainingFraction":0}]`},
		{"distinct plan and level", `{"data":{"level":"pro","plan":"annual"}}`, `[]`},
		{"no usable limits", `{"data":{"limits":[{"usage":0,"remaining":0},{"usage":10}]}}`, `[]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := fetch(context.Background(), "test-key", roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" || r.URL.String() != "https://api.z.ai/api/monitor/usage/quota/limit" || r.Header.Get("Authorization") != "Bearer test-key" || r.Header.Get("Accept") != "application/json" {
					t.Fatal("unexpected quota request")
				}
				if _, ok := r.Context().Deadline(); !ok {
					t.Fatal("no request deadline")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			b, err := json.Marshal(got)
			subscription := ""
			if tc.name == "distinct plan and level" {
				subscription = `"subscription":{"tierName":"pro","plan":"annual"},`
			} else if tc.body == captured {
				subscription = `"subscription":{"tierName":"max","plan":"max"},`
			}
			want := `{` + subscription + `"groups":[{"displayName":"GLM Coding Plan","buckets":` + tc.want + `}]}`
			if err != nil || string(b) != want {
				t.Fatalf("got %s (%v), want %s", b, err, want)
			}
		})
	}
}

func TestFetchRefusals(t *testing.T) {
	const secret = "sensitive-value"
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"transport", 0, ""}, {"unauthorized", 401, secret}, {"redirect", 302, ""}, {"temporary redirect", 307, ""}, {"rejected", 200, `{"success":false,"message":"sensitive-value"}`}, {"invalid JSON", 200, secret}, {"oversize", 200, strings.Repeat(" ", 1<<20) + "{}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			_, err := fetch(context.Background(), secret, roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if tc.status == 0 {
					return nil, errors.New(secret)
				}
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": []string{"https://api.z.ai/" + secret}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			}))
			if err == nil || calls != 1 || strings.Contains(err.Error(), secret) {
				t.Fatal("expected one attempt and a sanitized error")
			}
		})
	}
}
