// Package cdp is a minimal Chrome DevTools Protocol client over a page target.
//
// It is single-request at a time: keycli never needs concurrency, and
// serialising keeps the request/response mapping simple. It is shared by the
// login broker and the passkey authenticator.
package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"

	"nhooyr.io/websocket"
)

// ErrTargetClosed reports that the page target is gone: the tab was closed,
// crashed, or is a detached target with no document. It is distinct from a
// slow page so a caller can name the cause instead of waiting out its budget.
var ErrTargetClosed = errors.New("page target is closed")

// Client is one CDP page target connection.
type Client struct {
	conn *websocket.Conn
	mu   sync.Mutex
	next int64
}

// ValidateURL rejects anything that is not a loopback page target. The broker
// must not be usable against a remote browser or a browser-level endpoint.
func ValidateURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("--cdp is not a valid URL")
	}
	if u.Scheme != "ws" && u.Scheme != "wss" {
		return fmt.Errorf("--cdp must be a ws:// or wss:// URL")
	}
	if u.User != nil {
		return fmt.Errorf("--cdp must not contain userinfo")
	}
	host := strings.ToLower(u.Hostname())
	if !isLoopbackHost(host) {
		return fmt.Errorf("--cdp must point at a loopback browser")
	}
	if u.Port() == "" {
		return fmt.Errorf("--cdp must include the debugging port")
	}
	if !strings.HasPrefix(u.Path, "/devtools/page/") {
		return fmt.Errorf("--cdp must be a page target, not a browser target")
	}
	return nil
}

// TargetID returns the page target id inside a validated ws:// page URL.
// Callers that hand a tab to a person record this id: an origin cannot tell
// two tabs in the same site apart.
func TargetID(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	target := strings.TrimPrefix(u.Path, "/devtools/page/")
	if target == u.Path || target == "" {
		return ""
	}
	return target
}

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Dial connects to a validated page target.
func Dial(ctx context.Context, raw string) (*Client, error) {
	if err := ValidateURL(raw); err != nil {
		return nil, err
	}
	conn, _, err := websocket.Dial(ctx, raw, nil)
	if err != nil {
		return nil, fmt.Errorf("cannot connect to the browser debugging endpoint")
	}
	conn.SetReadLimit(1 << 20)
	return &Client{conn: conn}, nil
}

// Close closes the connection without failing the caller.
func (c *Client) Close() {
	_ = c.conn.Close(websocket.StatusNormalClosure, "")
}

type reply struct {
	ID     int64           `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// Call sends one CDP command and decodes its result into out when non-nil.
func (c *Client) Call(ctx context.Context, method string, params any, out any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next++
	id := c.next
	req := map[string]any{"id": id, "method": method}
	if params != nil {
		req["params"] = params
	}
	data, err := json.Marshal(req)
	if err != nil {
		return err
	}
	if err := c.conn.Write(ctx, websocket.MessageText, data); err != nil {
		return fmt.Errorf("browser connection failed")
	}
	for {
		_, msg, err := c.conn.Read(ctx)
		if err != nil {
			// The read failed, so the target is unreachable for every later
			// call too. Name that instead of returning a generic failure that
			// would be retried as if the page were merely slow.
			return fmt.Errorf("%w: browser connection failed", ErrTargetClosed)
		}
		var r reply
		if err := json.Unmarshal(msg, &r); err != nil {
			continue
		}
		if r.ID != id {
			continue // protocol event
		}
		if r.Error != nil {
			return fmt.Errorf("browser command %s failed (code %d)", method, r.Error.Code)
		}
		if out != nil && len(r.Result) > 0 {
			if err := json.Unmarshal(r.Result, out); err != nil {
				return fmt.Errorf("browser response for %s was not understood", method)
			}
		}
		return nil
	}
}

// FrameURL returns the top frame's URL as the browser process reports it.
//
// The URL comes from Page.getFrameTree rather than Runtime.evaluate: during a
// navigation Chromium can run JavaScript in a stale execution context and
// return an empty value (chromium issue 41196874). The frame tree is served by
// the browser process and is not subject to that race, so it is the reliable
// source for which page a target is on.
func (c *Client) FrameURL(ctx context.Context) (string, error) {
	var out struct {
		FrameTree struct {
			Frame struct {
				URL string `json:"url"`
			} `json:"frame"`
		} `json:"frameTree"`
	}
	if err := c.Call(ctx, "Page.getFrameTree", nil, &out); err != nil {
		return "", err
	}
	return out.FrameTree.Frame.URL, nil
}

type evalResult struct {
	Result struct {
		Type  string          `json:"type"`
		Value json.RawMessage `json:"value"`
	} `json:"result"`
	ExceptionDetails json.RawMessage `json:"exceptionDetails"`
}

// Eval runs one JavaScript expression with a user gesture and returns its value.
func (c *Client) Eval(ctx context.Context, expression string) (json.RawMessage, error) {
	var res evalResult
	err := c.Call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": true,
		"awaitPromise":  true,
		"userGesture":   true,
	}, &res)
	if err != nil {
		return nil, err
	}
	if len(res.ExceptionDetails) > 0 && string(res.ExceptionDetails) != "null" {
		// The details can quote page text; never surface them.
		return nil, fmt.Errorf("page evaluation failed")
	}
	return res.Result.Value, nil
}

// EvalBool evaluates an expression and requires a boolean result.
func (c *Client) EvalBool(ctx context.Context, expression string) (bool, error) {
	raw, err := c.Eval(ctx, expression)
	if err != nil {
		return false, err
	}
	var ok bool
	if err := json.Unmarshal(raw, &ok); err != nil {
		return false, fmt.Errorf("page evaluation returned an unexpected value")
	}
	return ok, nil
}

// EvalString evaluates an expression and requires a string result.
func (c *Client) EvalString(ctx context.Context, expression string) (string, error) {
	raw, err := c.Eval(ctx, expression)
	if err != nil {
		return "", err
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", fmt.Errorf("page evaluation returned an unexpected value")
	}
	return s, nil
}

// InsertText types text into the focused element.
func (c *Client) InsertText(ctx context.Context, text string) error {
	return c.Call(ctx, "Input.insertText", map[string]any{"text": text}, nil)
}

// TypeText sends one key event per character. Segmented one-time-code inputs
// split digits into per-character boxes and ignore a single Input.insertText,
// but accept individual key events.
func (c *Client) TypeText(ctx context.Context, text string) error {
	for _, r := range text {
		ch := string(r)
		down := map[string]any{
			"type":           "keyDown",
			"key":            ch,
			"text":           ch,
			"unmodifiedText": ch,
		}
		if err := c.Call(ctx, "Input.dispatchKeyEvent", down, nil); err != nil {
			return err
		}
		up := map[string]any{"type": "keyUp", "key": ch}
		if err := c.Call(ctx, "Input.dispatchKeyEvent", up, nil); err != nil {
			return err
		}
	}
	return nil
}

// PressEnter sends an Enter key down/up pair.
func (c *Client) PressEnter(ctx context.Context) error {
	base := map[string]any{
		"key":                   "Enter",
		"code":                  "Enter",
		"windowsVirtualKeyCode": 13,
		"nativeVirtualKeyCode":  13,
	}
	down := map[string]any{"type": "keyDown", "text": "\r"}
	up := map[string]any{"type": "keyUp"}
	for k, v := range base {
		down[k] = v
		up[k] = v
	}
	if err := c.Call(ctx, "Input.dispatchKeyEvent", down, nil); err != nil {
		return err
	}
	return c.Call(ctx, "Input.dispatchKeyEvent", up, nil)
}
