package cdp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// PageTarget is one debuggable page reported by a loopback DevTools endpoint.
type PageTarget struct {
	ID    string
	Title string
	URL   string
	WSURL string
}

// targetListLimit bounds how much of /json/list keycli will read.
const targetListLimit = 1 << 20

// httpTimeout bounds the discovery request. Chrome answers immediately or not
// at all, so a short timeout is enough and keeps a hung browser from stalling
// the command.
const httpTimeout = 5 * time.Second

// ValidateEndpoint accepts a loopback DevTools HTTP endpoint with an explicit
// port. It returns the normalized base URL (no path) that ListTargets uses.
// Only http(s) on loopback is allowed: the broker must never talk to a remote
// browser.
func ValidateEndpoint(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("--cdp is not a valid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("--cdp endpoint must be an http:// or https:// URL")
	}
	if u.User != nil {
		return "", fmt.Errorf("--cdp must not contain userinfo")
	}
	host := strings.ToLower(u.Hostname())
	if !isLoopbackHost(host) {
		return "", fmt.Errorf("--cdp must point at a loopback browser")
	}
	if u.Port() == "" {
		return "", fmt.Errorf("--cdp must include the debugging port")
	}
	switch u.Path {
	case "", "/", "/json", "/json/list":
	default:
		return "", fmt.Errorf("--cdp endpoint path must be empty, /json or /json/list")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("--cdp endpoint must not contain a query or fragment")
	}
	return u.Scheme + "://" + u.Host, nil
}

// ListTargets fetches the page targets from a loopback DevTools endpoint. Only
// page targets whose WebSocket URL passes ValidateURL are returned; browser and
// worker targets are dropped because the broker attaches to pages only.
func ListTargets(ctx context.Context, endpoint string) ([]PageTarget, error) {
	base, err := ValidateEndpoint(endpoint)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/json/list", nil)
	if err != nil {
		return nil, fmt.Errorf("cannot build the target list request")
	}
	client := &http.Client{Timeout: httpTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cannot reach the browser debugging endpoint")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("browser debugging endpoint returned status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, targetListLimit))
	if err != nil {
		return nil, fmt.Errorf("cannot read the target list")
	}
	var raw []struct {
		ID        string `json:"id"`
		Title     string `json:"title"`
		URL       string `json:"url"`
		Type      string `json:"type"`
		WebSocket string `json:"webSocketDebuggerUrl"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("cannot parse the target list")
	}
	out := make([]PageTarget, 0, len(raw))
	for _, t := range raw {
		if t.Type != "page" || t.WebSocket == "" {
			continue
		}
		if ValidateURL(t.WebSocket) != nil {
			continue
		}
		out = append(out, PageTarget{ID: t.ID, Title: t.Title, URL: t.URL, WSURL: t.WebSocket})
	}
	return out, nil
}

// ResolvePageTarget returns the single page for which match reports true. It
// never guesses: zero or several matches are errors that list the candidates,
// so the caller can pass an explicit page WebSocket URL instead.
func ResolvePageTarget(ctx context.Context, endpoint string, match func(PageTarget) bool) (PageTarget, error) {
	targets, err := ListTargets(ctx, endpoint)
	if err != nil {
		return PageTarget{}, err
	}
	var hits []PageTarget
	for _, t := range targets {
		if match(t) {
			hits = append(hits, t)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		if len(targets) == 0 {
			return PageTarget{}, fmt.Errorf("the browser has no page targets; open the site first")
		}
		return PageTarget{}, fmt.Errorf("no open page belongs to this site; %s", describeTargets(targets, 5))
	default:
		return PageTarget{}, fmt.Errorf("%d pages belong to this site; pass --cdp with one webSocketDebuggerUrl: %s",
			len(hits), describeTargets(hits, 5))
	}
}

// describeTargets renders a short, value-free list for an error message. Page
// titles and URLs are safe to show; input values and credentials are not read.
func describeTargets(targets []PageTarget, limit int) string {
	parts := make([]string, 0, limit)
	for i, t := range targets {
		if i >= limit {
			parts = append(parts, "…")
			break
		}
		label := t.URL
		if label == "" {
			label = "(no url)"
		}
		if t.Title != "" {
			label += " — " + t.Title
		}
		parts = append(parts, label)
	}
	return strings.Join(parts, " | ")
}
