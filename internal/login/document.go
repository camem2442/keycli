package login

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

var errChanged = errors.New("approved document changed or is unavailable")

type loginFrame struct {
	Frame struct {
		ID     string `json:"id"`
		Loader string `json:"loaderId"`
		URL    string `json:"url"`
	} `json:"frame"`
	Children []loginFrame `json:"childFrames"`
}

func (c *cdp) snapshot(ctx context.Context) (string, string, error) {
	var out struct {
		Tree loginFrame `json:"frameTree"`
	}
	t, cancel := context.WithTimeout(ctx, cdpCallTimeout)
	defer cancel()
	if err := c.Call(t, "Page.getFrameTree", nil, &out); err != nil {
		return "", "", err
	}
	root := out.Tree.Frame
	if root.URL == "" || root.URL == "about:blank" || strings.HasPrefix(root.URL, "chrome-error:") {
		return root.URL, "", nil
	}
	origin := documentOrigin(root.URL)
	if origin == "" {
		return "", "", errChanged
	}
	var key strings.Builder
	key.WriteString(origin)
	var add func(loginFrame, int) error
	add = func(node loginFrame, depth int) error {
		f := node.Frame
		if depth > 3 || (depth > 0 && documentOrigin(f.URL) != origin) {
			return nil
		}
		if f.ID == "" || f.Loader == "" {
			return errChanged
		}
		key.WriteString("\x00" + f.ID + "\x00" + f.Loader)
		for _, ch := range node.Children {
			if err := add(ch, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := add(out.Tree, 0); err != nil {
		return "", "", err
	}
	return root.URL, key.String(), nil
}

func (c *cdp) guard(ctx context.Context) error {
	if c.changed || c.document == "" {
		c.changed = true
		return errChanged
	}
	_, id, err := c.snapshot(ctx)
	if err != nil || id != c.document {
		c.changed = true
		return errChanged
	}
	return nil
}

// A target-wide Input.insertText could land in another document immediately
// after focus. Resolve the exact focused node, recheck its frame loaders,
// and deliver only to that live object. Never interpolate values into scripts.
func (c *cdp) insertFocused(ctx context.Context, field, value string) error {
	t, cancel := context.WithTimeout(ctx, cdpCallTimeout)
	defer cancel()
	if field != "username" && field != "password" {
		return errChanged
	}
	var handle struct {
		Result struct {
			ID string `json:"objectId"`
		} `json:"result"`
	}
	expression := `/*KC_LOGIN_BOUND_FIELD*/ (() => {
 let doc=document;
 for(let i=0;i<4;i++){
   const el=doc.activeElement;
   if(!el)return null;
   if(el.tagName==='IFRAME'||el.tagName==='FRAME'){doc=el.contentDocument;if(!doc)return null;continue;}
   return el.isConnected && el.tagName==='INPUT' && el.getAttribute('data-kc-login')==='` + field + `' ? el:null;
 }
 return null;
})()`
	if err := c.Call(t, "Runtime.evaluate", map[string]any{"expression": expression, "returnByValue": false}, &handle); err != nil || handle.Result.ID == "" {
		c.changed = true
		return errChanged
	}
	defer c.Call(t, "Runtime.releaseObject", map[string]any{"objectId": handle.Result.ID}, nil)
	if err := c.guard(t); err != nil {
		return err
	}
	var result struct {
		Result struct {
			Value bool `json:"value"`
		} `json:"result"`
		Exception json.RawMessage `json:"exceptionDetails"`
	}
	const fn = `function(kind, text) {
 const doc=this.ownerDocument;
 if(!doc || !this.isConnected || doc.activeElement!==this || this.disabled || this.readOnly ||
    this.getAttribute('data-kc-login')!==kind || (this.type==='password')!==(kind==='password'))return false;
 let win=doc.defaultView;
 while(win!==win.top){if(!win.frameElement||win.parent.document.activeElement!==win.frameElement)return false;win=win.parent;}
 return doc.execCommand('insertText',false,text);
}`
	err := c.Call(t, "Runtime.callFunctionOn", map[string]any{"objectId": handle.Result.ID, "functionDeclaration": fn,
		"arguments": []map[string]string{{"value": field}, {"value": value}}, "returnByValue": true, "userGesture": true}, &result)
	if err != nil || len(result.Exception) > 0 || !result.Result.Value {
		c.changed = true
		return errChanged
	}
	return nil
}
