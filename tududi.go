package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

var errUnauthorized = errors.New("tududi rejected the API key")

// Tududi is a minimal client for the parts of the tududi REST API the feed needs.
type Tududi struct {
	base string // e.g. https://todo.example.com (without /api)
	http *http.Client
}

func NewTududi(base string, hc *http.Client) *Tududi {
	return &Tududi{base: strings.TrimRight(base, "/"), http: hc}
}

type Profile struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Timezone string `json:"timezone"`
}

type Task struct {
	UID              string  `json:"uid"`
	Name             string  `json:"name"`
	Note             *string `json:"note"`
	Status           Status  `json:"status"`
	DueDate          *string `json:"due_date"`
	DueHasTime       bool    `json:"due_has_time"`
	DueTime          *string `json:"due_time"`
	EstimatedMinutes *int    `json:"estimated_minutes"`
	UpdatedAt        string  `json:"updated_at"`
	Project          *struct {
		Name string `json:"name"`
	} `json:"Project"`
	Tags      []Tag `json:"Tags"`
	TagsLower []Tag `json:"tags"`
}

type Tag struct {
	Name string `json:"name"`
}

func (t Task) TagNames() []string {
	src := t.Tags
	if len(src) == 0 {
		src = t.TagsLower
	}
	names := make([]string, 0, len(src))
	for _, tg := range src {
		if tg.Name != "" {
			names = append(names, tg.Name)
		}
	}
	return names
}

// Status accepts tududi's numeric status (0..6) as well as its string names.
type Status int

const (
	StatusNotStarted Status = 0
	StatusInProgress Status = 1
	StatusDone       Status = 2
	StatusArchived   Status = 3
	StatusWaiting    Status = 4
	StatusCancelled  Status = 5
	StatusPlanned    Status = 6
)

var statusNames = map[string]Status{
	"not_started": StatusNotStarted, "in_progress": StatusInProgress, "done": StatusDone,
	"archived": StatusArchived, "waiting": StatusWaiting, "cancelled": StatusCancelled, "planned": StatusPlanned,
}

func (s *Status) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*s = StatusNotStarted
		return nil
	}
	if n, err := strconv.Atoi(string(b)); err == nil {
		*s = Status(n)
		return nil
	}
	var name string
	if err := json.Unmarshal(b, &name); err != nil {
		return fmt.Errorf("status: %w", err)
	}
	if v, ok := statusNames[strings.ToLower(name)]; ok {
		*s = v
		return nil
	}
	if n, err := strconv.Atoi(name); err == nil {
		*s = Status(n)
		return nil
	}
	*s = StatusNotStarted
	return nil
}

func (s Status) Finished() bool {
	return s == StatusDone || s == StatusArchived || s == StatusCancelled
}

func (c *Tududi) Profile(ctx context.Context, apiKey string) (Profile, error) {
	var p Profile
	err := c.get(ctx, apiKey, "/api/v1/profile", nil, &p)
	return p, err
}

// Tasks returns all tasks visible to the API key, following tududi's limit/offset pagination.
func (c *Tududi) Tasks(ctx context.Context, apiKey string) ([]Task, error) {
	const pageSize, maxPages = 500, 40
	var all []Task
	for page := 0; page < maxPages; page++ {
		var resp struct {
			Tasks      []Task `json:"tasks"`
			Pagination *struct {
				HasMore bool `json:"hasMore"`
			} `json:"pagination"`
		}
		q := url.Values{"limit": {strconv.Itoa(pageSize)}, "offset": {strconv.Itoa(page * pageSize)}}
		if err := c.get(ctx, apiKey, "/api/v1/tasks", q, &resp); err != nil {
			return nil, err
		}
		all = append(all, resp.Tasks...)
		if resp.Pagination == nil || !resp.Pagination.HasMore || len(resp.Tasks) == 0 {
			return all, nil
		}
	}
	return all, nil
}

func (c *Tududi) get(ctx context.Context, apiKey, path string, q url.Values, out any) error {
	u := c.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "tududi-ics")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("tududi %s: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		io.Copy(io.Discard, resp.Body)
		return errUnauthorized
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("tududi %s: HTTP %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(out); err != nil {
		return fmt.Errorf("tududi %s: decoding response: %w", path, err)
	}
	return nil
}
