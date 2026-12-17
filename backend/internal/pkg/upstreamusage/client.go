// Package upstreamusage reads the public subset of a 4code group's usage.
package upstreamusage

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	cache "github.com/patrickmn/go-cache"
	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"
)

const (
	adminURL       = "https://4code.us/api/v1/admin"
	requestTimeout = 8 * time.Second
	snapshotTTL    = 30 * time.Second
	pageSize       = 100
)

var (
	ErrDisabled = errors.New("upstream usage not configured")
	ErrNotFound = errors.New("upstream group not found")
	errInvalid  = errors.New("invalid upstream response")
)

type Client struct {
	key       string
	http      *http.Client
	snapshots *cache.Cache
	pending   singleflight.Group
}

func New(key string) *Client {
	return &Client{
		key:       strings.TrimSpace(key),
		http:      &http.Client{Timeout: requestTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		snapshots: cache.New(snapshotTTL, time.Minute),
	}
}

// Only these fields can reach the user. Do not return upstream account objects.
type Window struct {
	UtilizationUnknown bool       `json:"utilization_unknown,omitempty"`
	Utilization        *float64   `json:"utilization"`
	ResetsAt           *time.Time `json:"resets_at"`
}
type Quota struct {
	FiveHour  *Window    `json:"five_hour"`
	SevenDay  *Window    `json:"seven_day"`
	UpdatedAt *time.Time `json:"updated_at"`
}
type Today struct {
	Requests  int64      `json:"requests"`
	Tokens    int64      `json:"tokens"`
	UpdatedAt *time.Time `json:"updated_at"`
}
type Account struct {
	Active      bool   `json:"active"`
	Schedulable bool   `json:"schedulable"`
	Quota       *Quota `json:"quota"`
	Today       *Today `json:"today"`
}
type Snapshot struct {
	Group     string    `json:"group"`
	Accounts  []Account `json:"accounts"`
	FetchedAt time.Time `json:"fetched_at"`
}

func get[T any](ctx context.Context, c *Client, path string) (*T, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, adminURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-api-key", c.key)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream HTTP %d", resp.StatusCode)
	}
	var result struct {
		Code *int `json:"code"`
		Data *T   `json:"data"`
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&result); err != nil || result.Code == nil || *result.Code != 0 || result.Data == nil {
		return nil, errInvalid
	}
	return result.Data, nil
}

type group struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Status   string `json:"status"`
}

func (c *Client) groupID(ctx context.Context, name string) (int64, error) {
	groups, err := get[[]group](ctx, c, "/groups/all")
	if err != nil {
		return 0, err
	}
	var id int64
	for _, g := range *groups {
		if g.Name != name || g.Platform != "openai" || g.Status != "active" {
			continue
		}
		if id != 0 || g.ID <= 0 {
			return 0, errInvalid
		}
		id = g.ID
	}
	if id == 0 {
		return 0, ErrNotFound
	}
	return id, nil
}

type member struct {
	ID          int64   `json:"id"`
	GroupIDs    []int64 `json:"group_ids"`
	Status      string  `json:"status"`
	Schedulable bool    `json:"schedulable"`
}
type memberPage struct {
	Items []member `json:"items"`
	Total int      `json:"total"`
}

func (c *Client) members(ctx context.Context, id int64) ([]member, error) {
	var members []member
	seen := make(map[int64]bool)
	for page := 1; ; page++ {
		path := fmt.Sprintf("/accounts?group=%d&lite=1&page=%d&page_size=%d", id, page, pageSize)
		result, err := get[memberPage](ctx, c, path)
		if err != nil {
			return nil, err
		}
		for _, m := range result.Items {
			if m.ID <= 0 || seen[m.ID] || !slices.Contains(m.GroupIDs, id) {
				return nil, errInvalid
			}
			seen[m.ID] = true
			members = append(members, m)
		}
		if len(members) == result.Total {
			return members, nil
		}
		if len(result.Items) == 0 || len(members) > result.Total {
			return nil, errInvalid
		}
	}
}

func (c *Client) fetch(ctx context.Context, name string) (*Snapshot, error) {
	id, err := c.groupID(ctx, name)
	if err != nil {
		return nil, err
	}
	accounts, err := c.members(ctx, id)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(accounts, func(a, b member) int { return cmp.Compare(a.ID, b.ID) })
	result := &Snapshot{Group: name, Accounts: make([]Account, len(accounts))}
	var jobs errgroup.Group
	jobs.SetLimit(4)
	for i, m := range accounts {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		row := &result.Accounts[i]
		row.Active = m.Status == "active"
		row.Schedulable = m.Schedulable
		path := fmt.Sprintf("/accounts/%d/", m.ID)
		// The two sources can fail independently. Missing data must not appear as zero.
		jobs.Go(func() error { row.Quota, _ = get[Quota](ctx, c, path+"usage"); return nil })
		jobs.Go(func() error { row.Today, _ = get[Today](ctx, c, path+"today-stats"); return nil })
	}
	if err := jobs.Wait(); err != nil {
		return nil, err
	}
	result.FetchedAt = time.Now().UTC()
	return result, nil
}

// Lookup must only be called after checking the caller's subscription.
func (c *Client) Lookup(ctx context.Context, name string) (*Snapshot, error) {
	if c.key == "" {
		return nil, ErrDisabled
	}
	ch := c.pending.DoChan(name, func() (any, error) {
		if snapshot, ok := c.snapshots.Get(name); ok {
			return snapshot, nil
		}
		// Other users of the same group may still need the result after a client disconnects.
		shared, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		snapshot, err := c.fetch(shared, name)
		if err == nil {
			c.snapshots.SetDefault(name, snapshot)
		}
		return snapshot, err
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case result := <-ch:
		if result.Err != nil {
			return nil, result.Err
		}
		return result.Val.(*Snapshot), nil
	}
}
