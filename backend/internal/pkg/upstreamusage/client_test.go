//go:build unit

package upstreamusage

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func reply(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestUpstreamGroupUsage(t *testing.T) {
	c := New("read-only")
	var n atomic.Int32
	c.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
		n.Add(1)
		if r.URL.Host != "4code.us" || r.URL.Scheme != "https" || r.Method != "GET" || r.Header.Get("x-api-key") != "read-only" {
			t.Errorf("unexpected upstream request")
		}
		switch r.URL.Path {
		case "/api/v1/admin/groups/all":
			return reply(200, `{"code":0,"data":[{"id":1,"name":"codex_b010","platform":"openai","status":"active"},{"id":9,"name":"codex_b01","platform":"openai","status":"active"}]}`), nil
		case "/api/v1/admin/accounts":
			if r.URL.Query().Get("group") != "9" {
				t.Error("expected upstream id 9")
			}
			if r.URL.Query().Get("page") == "1" {
				return reply(200, `{"code":0,"data":{"total":2,"items":[{"id":19,"group_ids":[9],"name":"private@example.net","credentials":{"api_key":"private"}}]}}`), nil
			}
			return reply(200, `{"code":0,"data":{"total":2,"items":[{"id":12,"group_ids":[9],"status":"active","schedulable":true}]}}`), nil
		case "/api/v1/admin/accounts/12/usage":
			return reply(200, `{"code":0,"data":{"five_hour":{"utilization":0},"seven_day":{"utilization":11,"resets_at":"2026-12-23T10:41:43+08:00"}}}`), nil
		case "/api/v1/admin/accounts/12/today-stats", "/api/v1/admin/accounts/19/today-stats":
			return reply(200, `{"code":0,"data":{"requests":12,"tokens":3000,"cost":300}}`), nil
		case "/api/v1/admin/accounts/19/usage":
			return reply(500, "private upstream error"), nil
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			return reply(404, ""), nil
		}
	})
	got, err := c.Lookup(context.Background(), "codex_b01")
	require.NoError(t, err)
	require.Len(t, got.Accounts, 2)
	require.True(t, got.Accounts[0].Active)
	require.Equal(t, float64(0), *got.Accounts[0].Quota.FiveHour.Utilization)
	require.Equal(t, float64(11), *got.Accounts[0].Quota.SevenDay.Utilization)
	require.NotNil(t, got.Accounts[0].Quota.SevenDay.ResetsAt)
	require.Nil(t, got.Accounts[1].Quota)
	require.Equal(t, int64(3000), got.Accounts[1].Today.Tokens)
	out, err := json.Marshal(got)
	require.NoError(t, err)
	for _, key := range []string{"private", "credentials", "cost", "group_ids", "read-only"} {
		require.NotContains(t, string(out), key)
	}
	_, err = c.Lookup(context.Background(), "codex_b01")
	require.NoError(t, err)
	require.Equal(t, int32(7), n.Load())
	_, err = c.Lookup(context.Background(), "codex_b02")
	require.ErrorIs(t, err, ErrNotFound)
}

func TestUpstreamGroupUsageRejectsWrongGroup(t *testing.T) {
	c := New("test")
	c.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
		return reply(200, `{"code":0,"data":{"total":1,"items":[{"id":1,"group_ids":[10]}]}}`), nil
	})
	_, err := c.members(context.Background(), 9)
	require.ErrorIs(t, err, errInvalid)
}
