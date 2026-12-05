package login

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"

	"nhooyr.io/websocket"
)

// cdp is a minimal Chrome DevTools Protocol client. It is single-request at a
// time: login filling never needs concurrency, and serialising keeps the
// request/response mapping simple.
type cdp struct {
	conn *websocket.Conn
	mu   sync.Mutex
	next int64
}

// ValidateCDPURL rejects anything that is not a loopback page target. The
// broker must not be usable against a remote browser or a browser-level
// endpoint.
func ValidateCDPURL(raw string) error {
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

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func dialCDP(ctx context.Context, raw string) (*cdp, error) {
	if err := ValidateCDPURL(raw); err != nil {
		return nil, err
	}
	conn, _, err := websocket.Dial(ctx, raw, nil)
	if err != nil {
		return nil, fmt.Errorf("cannot connect to the browser debugging endpoint")
	}
	conn.SetReadLimit(1 << 20)
	return &cdp{conn: conn}, nil
}

func (c *cdp) close() {
	_ = c.conn.Close(websocket.StatusNormalClosure, "")
}

type cdpReply struct {
	ID     int64           `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (c *cdp) call(ctx context.Context, method string, params any, out any) error {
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
			return fmt.Errorf("browser connection failed")
		}
		var reply cdpReply
		if err := json.Unmarshal(msg, &reply); err != nil {
			continue
		}
		if reply.ID != id {
			continue // protocol event
		}
		if reply.Error != nil {
			return fmt.Errorf("browser command %s failed (code %d)", method, reply.Error.Code)
		}
		if out != nil && len(reply.Result) > 0 {
			if err := json.Unmarshal(reply.Result, out); err != nil {
				return fmt.Errorf("browser response for %s was not understood", method)
			}
		}
		return nil
	}
}

type evalResult struct {
	Result struct {
		Type  string          `json:"type"`
		Value json.RawMessage `json:"value"`
	} `json:"result"`
	ExceptionDetails json.RawMessage `json:"exceptionDetails"`
}

func (c *cdp) eval(ctx context.Context, expression string) (json.RawMessage, error) {
	var res evalResult
	err := c.call(ctx, "Runtime.evaluate", map[string]any{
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

func (c *cdp) evalBool(ctx context.Context, expression string) (bool, error) {
	raw, err := c.eval(ctx, expression)
	if err != nil {
		return false, err
	}
	var ok bool
	if err := json.Unmarshal(raw, &ok); err != nil {
		return false, fmt.Errorf("page evaluation returned an unexpected value")
	}
	return ok, nil
}

func (c *cdp) evalString(ctx context.Context, expression string) (string, error) {
	raw, err := c.eval(ctx, expression)
	if err != nil {
		return "", err
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", fmt.Errorf("page evaluation returned an unexpected value")
	}
	return s, nil
}

func (c *cdp) insertText(ctx context.Context, text string) error {
	return c.call(ctx, "Input.insertText", map[string]any{"text": text}, nil)
}

func (c *cdp) pressEnter(ctx context.Context) error {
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
	if err := c.call(ctx, "Input.dispatchKeyEvent", down, nil); err != nil {
		return err
	}
	return c.call(ctx, "Input.dispatchKeyEvent", up, nil)
}
