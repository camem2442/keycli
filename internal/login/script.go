package login

import "encoding/json"

// Page scripts used by the CDP fill. Each expression is a self-contained IIFE
// and returns only booleans, status flags or the URL string, never page text or
// field values. The leading markers let tests recognise the call without
// running a browser.

// jsFrames walks the top document and same-origin child frames (depth 3).
// Cross-origin frames are opaque to script, so they are only counted by
// crossFrame; their contents are never inspected.
const jsFrames = `
  const DOCS = (function () {
    const out = [];
    const walk = function (doc, depth) {
      if (!doc || depth > 3) return;
      for (let i = 0; i < out.length; i++) if (out[i] === doc) return;
      out.push(doc);
      let frames = [];
      try { frames = Array.prototype.slice.call(doc.querySelectorAll('iframe,frame')); } catch (e) { return; }
      for (let i = 0; i < frames.length; i++) {
        let child = null;
        try { child = frames[i].contentDocument; } catch (e) { child = null; }
        if (child) walk(child, depth + 1);
      }
    };
    walk(document, 0);
    return out;
  })();
  const isVisible = function (el) {
    if (!el || !el.ownerDocument || !el.ownerDocument.defaultView) return false;
    if (el.disabled || el.readOnly) return false;
    const s = el.ownerDocument.defaultView.getComputedStyle(el);
    if (s.display === 'none' || s.visibility === 'hidden' || Number(s.opacity) === 0) return false;
    // Split forms may keep a full-size input in a collapsed field group.
    // The input's own bounding box does not account for ancestor clipping.
    for (let p = el.parentElement; p; p = p.parentElement) {
      if (p.inert || (p.getAttribute && p.getAttribute('aria-hidden') === 'true')) return false;
      const a = el.ownerDocument.defaultView.getComputedStyle(p);
      if (a.display === 'none' || Number(a.opacity) === 0) return false;
      if ((p.clientHeight === 0 && /^(hidden|clip)$/.test(a.overflowY)) ||
          (p.clientWidth === 0 && /^(hidden|clip)$/.test(a.overflowX))) return false;
    }
    const r = el.getBoundingClientRect();
    return r.width > 0 && r.height > 0;
  };
  const crossFrame = function () {
    let cross = false;
    const walk = function (doc, depth) {
      if (!doc || depth > 3 || cross) return;
      let frames = [];
      try { frames = Array.prototype.slice.call(doc.querySelectorAll('iframe,frame')); } catch (e) { return; }
      for (let i = 0; i < frames.length; i++) {
        let child = null;
        try { child = frames[i].contentDocument; } catch (e) { child = null; }
        if (child) { walk(child, depth + 1); continue; }
        let src = '';
        try { src = frames[i].src || ''; } catch (e) { src = ''; }
        if (!src || src === 'about:blank') continue;
        // Only a frame big enough to hold the form counts. Google's sign-in
        // pages carry zero-size frames from other origins (accounts.youtube.com
        // among them); counting those handed off with iframe_cross_origin on a
        // page whose fields were right there in the top document.
        let w = 0, h = 0;
        try { w = frames[i].clientWidth || 0; h = frames[i].clientHeight || 0; } catch (e) { w = 0; h = 0; }
        if (w < 120 || h < 40) continue;
        cross = true;
      }
    };
    walk(document, 0);
    return cross;
  };
`

// hasLabelExpr builds a script that reports whether a visible control with the
// exact text is on the page. It is used to wait for a menu to render before
// clicking, without ever reading page text.
func hasLabelExpr(label string) string {
	quoted, _ := json.Marshal(label)
	return `/*KC_LOGIN_HAS*/ (() => {
` + jsFrames + `
  const want = ` + string(quoted) + `.trim().toLowerCase();
  if (!want) return false;
  const isWanted = function (text) {
    if (text === want) return true;
    return text.split('\n')[0].trim() === want;
  };
  for (let i = 0; i < DOCS.length; i++) {
    let nodes = [];
    try {
      nodes = Array.prototype.slice.call(DOCS[i].querySelectorAll('a,button,summary,[role="button"],[role="link"],[role="menuitem"],input[type="submit"],input[type="button"]'));
    } catch (e) { nodes = []; }
    for (let j = 0; j < nodes.length; j++) {
      const el = nodes[j];
      if (!isVisible(el)) continue;
      let text = '';
      try { text = (el.innerText || el.textContent || '').trim().toLowerCase(); } catch (e) { text = ''; }
      if (isWanted(text)) return true;
    }
  }
  return false;
})()`
}

// clickLabelExpr builds a script that clicks the visible control whose exact
// text matches label. It only runs on the page the broker already verified, and
// it returns a boolean: no text or URL leaves the browser.
func clickLabelExpr(label string) string {
	quoted, _ := json.Marshal(label)
	return `/*KC_LOGIN_CLICK*/ (() => {
` + jsFrames + `
  const want = ` + string(quoted) + `.trim().toLowerCase();
  if (!want) return false;
  // A list row carries a description under its title. The title line is the
  // control's own text, so an exact match there never presses a row that only
  // mentions the wanted words in its body.
  const isWanted = function (text) {
    if (text === want) return true;
    return text.split('\n')[0].trim() === want;
  };
  for (let i = 0; i < DOCS.length; i++) {
    let nodes = [];
    try {
      nodes = Array.prototype.slice.call(DOCS[i].querySelectorAll('a,button,summary,[role="button"],[role="link"],[role="menuitem"],input[type="submit"],input[type="button"]'));
    } catch (e) { nodes = []; }
    for (let j = 0; j < nodes.length; j++) {
      const el = nodes[j];
      if (!isVisible(el)) continue;
      let text = '';
      try { text = (el.innerText || el.textContent || '').trim().toLowerCase(); } catch (e) { text = ''; }
      if (!isWanted(text)) continue;
      try { el.click(); return true; } catch (e) { return false; }
    }
  }
  return false;
})()`
}

const (
	exprLocation = `/*KC_LOGIN_LOCATION*/ (() => location.href)()`

	exprDetect = `/*KC_LOGIN_DETECT*/ (() => {
` + jsFrames + `
  const hint = function (el) {
    return [el.name, el.id, el.placeholder, el.autocomplete, el.getAttribute('aria-label')].join(' ');
  };
  const userOf = function (list) {
    return list.find(function (el) {
      return el.type === 'email' || el.autocomplete === 'username' ||
        /user|email|login|account|identifier|(^|[\s_-])id([\s_-]|$)|아이디|전화번호/i.test(hint(el));
    }) || null;
  };
  // strictUserOf accepts only a strong account hint. It is used when no
  // password field is on the page, so a search or mailing form that happens to
  // expose an "id" field is not mistaken for a two-step login.
  const strictUserOf = function (list) {
    return list.find(function (el) {
      if (el.type === 'password') return false;
      return el.type === 'email' || el.autocomplete === 'username' ||
        /user|email|login|account|identifier|아이디|전화번호/i.test(hint(el));
    }) || null;
  };
  const isOTP = function (el) {
    const h = hint(el);
    // "passcode" and "mfa" are the words Oracle IDCS uses; they are specific
    // enough that a password field labelled "password" stays a password.
    if (/otp|totp|2fa|two.?factor|one.?time|passcode|mfa|verif/i.test(h)) return true;
    return /(^|\b)code(\b|$)/i.test(h) && (el.inputMode === 'numeric' || el.type === 'tel' || (el.maxLength > 0 && el.maxLength <= 8));
  };
  const perDoc = [];
  for (let d = 0; d < DOCS.length; d++) {
    let inputs = [];
    try {
      inputs = Array.prototype.slice.call(DOCS[d].querySelectorAll('input'));
      for (const input of inputs) {
        if (input.removeAttribute && input.hasAttribute('data-kc-login')) input.removeAttribute('data-kc-login');
      }
      inputs = inputs.filter(isVisible);
    } catch (e) { inputs = []; }
    const local = { pass: null, user: null, otp: null };
    for (let i = 0; i < inputs.length; i++) {
      const el = inputs[i];
      if (!local.pass && el.type === 'password') local.pass = el;
      if (!local.otp && isOTP(el)) local.otp = el;
    }
    if (local.pass) {
      const i = inputs.indexOf(local.pass);
      local.user = userOf(inputs.slice(0, i >= 0 ? i : inputs.length).reverse());
    } else {
      // A two-step login asks for the identifier before the password.
      local.user = strictUserOf(inputs);
    }
    perDoc.push(local);
  }
  let pick = null;
  for (let i = 0; i < perDoc.length; i++) if (perDoc[i].pass) { pick = perDoc[i]; break; }
  if (!pick) for (let i = 0; i < perDoc.length; i++) if (perDoc[i].user) { pick = perDoc[i]; break; }
  const pass = pick ? pick.pass : null;
  const user = pick ? pick.user : null;
  let otp = pick ? pick.otp : null;
  if (!otp) for (let i = 0; i < perDoc.length; i++) if (perDoc[i].otp) { otp = perDoc[i].otp; break; }
  if (pass) pass.setAttribute('data-kc-login', 'password');
  if (user) user.setAttribute('data-kc-login', 'username');
  if (otp) otp.setAttribute('data-kc-login', 'otp');
  let captcha = false;
  for (let i = 0; i < DOCS.length && !captcha; i++) {
    try {
      captcha = !!DOCS[i].querySelector('iframe[src*="captcha" i], iframe[src*="challenges.cloudflare.com"], .g-recaptcha, .h-captcha, .cf-turnstile, [data-sitekey], [id*="turnstile" i], [class*="turnstile" i]');
      // A site can serve its own image challenge instead of a third-party
      // widget: Naver renders <img id="captchaimg"> next to <input id="captcha">
      // only after a submit fails. Match the answer field or the image by name,
      // never a captcha-labelled container: those are often in the page from the
      // start and would force a handoff on an ordinary login form.
      if (!captcha) {
        const nodes = DOCS[i].querySelectorAll('input[id*="captcha" i], input[name*="captcha" i], img[id*="captcha" i], img[src*="captcha" i]');
        for (let j = 0; j < nodes.length && !captcha; j++) captcha = isVisible(nodes[j]);
      }
    } catch (e) { captcha = false; }
  }
  let passkey = false;
  if (!pass) {
    for (let i = 0; i < DOCS.length && !passkey; i++) {
      try {
        passkey = !!DOCS[i].querySelector('[data-passkey], [autocomplete="webauthn"], button[data-testid*="passkey" i], a[href*="passkey" i]');
      } catch (e) { passkey = false; }
    }
    // GitHub's second-factor step moves to a WebAuthn-only route without a
    // passkey button in the DOM. The route itself is the only reliable signal.
    if (!passkey) {
      let path = '';
      try { path = (location && location.pathname) || ''; } catch (e) { path = ''; }
      passkey = /(webauthn|security-key|securitykey|challenge\/pk)/i.test(path);
    }
  }
  // A split sign-in can leave the next step collapsed. Require a unique
  // current-password input nearby. A standalone email field is not evidence.
  let split = false;
  if (user && !pass && !otp && !captcha && !passkey) {
    let group = user.parentElement;
    for (let n = 0; group && n < 6 && group !== user.ownerDocument.body; n++, group = group.parentElement) {
      if (!group.querySelectorAll) continue;
      const candidates = group.querySelectorAll('input[type=password]');
      if (!candidates.length) continue;
      const candidate = candidates[0];
      split = candidates.length === 1 && candidate.autocomplete === 'current-password' &&
        candidate.tabIndex === -1 && !!candidate.closest('[aria-hidden="true"]') &&
        !isVisible(candidate);
      break;
    }
  }
  return { split: split, user: !!user, pass: !!pass, otp: !!otp, captcha: captcha, passkey: passkey,
    // A cross-origin frame only explains a missing form when no field was found
    // anywhere script can reach. If a code field is visible, this is a code
    // step, not an opaque form.
    cross: crossFrame() && !user && !pass && !otp };
})()`

	// jsOutcomeMarkers checks visible errors and generic session markers.
	// The expressions return only booleans.
	jsOutcomeMarkers = jsFrames + `
  let error = false;
  for (let i = 0; i < DOCS.length && !error; i++) {
    let nodes = [];
    try {
      nodes = Array.prototype.slice.call(DOCS[i].querySelectorAll('[role="alert"], [aria-live], [class*="error" i], [id*="error" i], [class*="alert" i], [data-error]'));
    } catch (e) { nodes = []; }
    for (let j = 0; j < nodes.length; j++) {
      if (!isVisible(nodes[j])) continue;
      let text = '';
      try { text = (nodes[j].innerText || nodes[j].textContent || '').slice(0, 500); } catch (e) { text = ''; }
      if (!text.trim()) continue;
      if (/(incorrect|invalid|wrong|failed|failure|not match|does not match|try again|unable to sign|denied|잘못|틀렸|실패)/i.test(text)) { error = true; break; }
    }
  }
  let session = false;
  for (let i = 0; i < DOCS.length && !session; i++) {
    let nodes = [];
    try { nodes = Array.prototype.slice.call(DOCS[i].querySelectorAll('a,button,[role="button"]')); } catch (e) { nodes = []; }
    for (let j = 0; j < nodes.length; j++) {
      if (!isVisible(nodes[j])) continue;
      let text = '';
      try { text = [nodes[j].innerText, nodes[j].getAttribute('aria-label'), nodes[j].getAttribute('href'), nodes[j].getAttribute('data-testid')].join(' ').slice(0, 300); } catch (e) { text = ''; }
      if (/(log\s*out|sign\s*out|logout|signout)/i.test(text)) { session = true; break; }
    }
  }
  // A logout control inside a collapsed menu is still a session marker. GitHub
  // keeps its sign-out form under the profile menu, so requiring visibility
  // made a signed-in dashboard look unknown. Only links and form actions are
  // accepted here, so a hidden label alone cannot claim a session.
  for (let i = 0; i < DOCS.length && !session; i++) {
    let nodes = [];
    try { nodes = Array.prototype.slice.call(DOCS[i].querySelectorAll('a[href], form[action]')); } catch (e) { nodes = []; }
    for (let j = 0; j < nodes.length; j++) {
      let ref = '';
      try { ref = [nodes[j].getAttribute('href'), nodes[j].getAttribute('action')].join(' ').slice(0, 300); } catch (e) { ref = ''; }
      if (/(log\s*out|sign\s*out|logout|signout)/i.test(ref)) { session = true; break; }
    }
  }
`
	jsOutcomeResult = `  return { error: error, session: session };
})()`

	exprOutcome = `/*KC_LOGIN_OUTCOME*/ (() => {
` + jsOutcomeMarkers + jsOutcomeResult

	// GitHub can omit sign-out controls on signed-in pages. Only session
	// observation uses the top document's class and account metadata together.
	exprSessionOutcome = `/*KC_LOGIN_OUTCOME*/ (() => {
` + jsOutcomeMarkers + `
  if (!session && window === window.top && location.origin === 'https://github.com') {
    const body = document.body;
    if (body && body.classList.contains('logged-in') && !body.classList.contains('logged-out')) {
      const meta = document.querySelector('head meta[name="user-login"]');
      session = !!(meta && (meta.getAttribute('content') || '').trim());
    }
  }
` + jsOutcomeResult

	// exprSubmit clicks the login form's submit control (or requests a form
	// submit) so a form inside a same-origin frame is submitted even when a key
	// event would be routed to the top document. It returns false when no form
	// holds the tagged field, leaving the caller to press Enter.
	exprSubmit = `/*KC_LOGIN_SUBMIT*/ (() => {
` + jsFrames + `
  const pick = function (kind) {
    for (let i = 0; i < DOCS.length; i++) {
      const el = DOCS[i].querySelector('[data-kc-login="' + kind + '"]');
      if (el) return el;
    }
    return null;
  };
  const el = pick('otp') || pick('password') || pick('username');
  if (!el) return false;
  // A page can hold several controls whose text contains a submit word, and a
  // passkey or SSO control often comes first in document order. Clicking it
  // never submits the password form, so those controls are refused by name and
  // an exact submit label is preferred over a containing one.
  const excluded = function (b) {
    const text = [b.innerText, b.value, b.getAttribute('aria-label')].join(' ').toLowerCase();
    return /with\s+(google|apple|microsoft|github|facebook|sso|saml)|passkey|security key|biometric|패스키|보안\s*키|생체/.test(text);
  };
  const intent = function (b) {
    if (excluded(b)) return false;
    const text = [b.innerText, b.value, b.getAttribute('aria-label')].join(' ').toLowerCase();
    return /(sign\s*in|log\s*in|login|continue|next|submit|verify|확인|로그인|계속|다음)/.test(text);
  };
  const form = el.form || (el.closest ? el.closest('form') : null);
  if (form) {
    let buttons = [];
    try {
      buttons = Array.prototype.slice.call(form.querySelectorAll('button, input[type="submit"], input[type="image"]'));
    } catch (e) { buttons = []; }
    const usable = buttons.filter(function (b) { return isVisible(b) && !b.disabled; });
    // Order matters: an exact submit label, then a real submit input, then a
    // control that merely contains a submit word. The last step still refuses a
    // passkey or SSO control so the password form is not abandoned.
    const strict = function (b) {
      const text = [b.innerText, b.value, b.getAttribute('aria-label')].join(' ').replace(/\s+/g, ' ').trim().toLowerCase();
      if (excluded(b)) return false;
      return /^(submit|sign in|log in|login|continue|next|verify|확인|로그인|계속|다음)(\s*(→|»|>))?$/.test(text);
    };
    const target = usable.find(strict) ||
      usable.find(function (b) { return !excluded(b) && (b.type || '').toLowerCase() === 'submit'; }) ||
      usable.find(intent) || null;
    if (target) {
      try { target.click(); return true; } catch (e) {}
    }
    if (form.requestSubmit) {
      try { form.requestSubmit(); return true; } catch (e) {}
    }
    if (usable.length > 0) {
      try { usable[0].click(); return true; } catch (e) {}
    }
    try { form.submit(); return true; } catch (e) {}
    return false;
  }
  // Many login pages have no <form>; a visible button runs the page's own
  // handler. Walk up from the password field and use the nearest container
  // that holds a matching button, so a page-level SSO or cookie-banner
  // "Continue" is not clicked. Only exact submit labels count here.
  const strictIntent = function (b) {
    const text = [b.innerText, b.value, b.getAttribute('aria-label')].join(' ').replace(/\s+/g, ' ').trim().toLowerCase();
    if (/with\s+(google|apple|microsoft|github|facebook|sso|saml)|passkey|security key|biometric/.test(text)) return false;
    return /^(submit|sign in|log in|login|continue|next|verify|확인|로그인|계속|다음)(\s*(→|»|>))?$/.test(text);
  };
  const usableButton = function (b) {
    if (b === el || !isVisible(b) || b.disabled) return false;
    if (b.getAttribute('aria-disabled') === 'true' || b.inert) return false;
    return strictIntent(b);
  };
  let container = el.parentElement;
  if (container) {
    const body = el.ownerDocument.body;
    while (container && container !== body) {
      let nodes = [];
      try {
        nodes = Array.prototype.slice.call(container.querySelectorAll('button, input[type="submit"], input[type="image"], [role="button"]'));
      } catch (e) { nodes = []; }
      const matches = nodes.filter(usableButton);
      if (matches.length > 0) {
        const after = matches.find(function (b) {
          try { return (el.compareDocumentPosition(b) & 4) !== 0; } catch (e) { return false; }
        });
        const target = after || matches[0];
        try { target.click(); return true; } catch (e) {}
      }
      container = container.parentElement;
    }
  }
  return false;
})()`
)

// focusExpr returns a focus script for a tagged field. Focus is checked inside
// the element's own document so a field in a same-origin frame counts.
func focusExpr(kind string) string {
	return `/*KC_LOGIN_FOCUS:` + kind + `*/ (() => {
` + jsFrames + `
  for (let i = 0; i < DOCS.length; i++) {
    const el = DOCS[i].querySelector('[data-kc-login="` + kind + `"]');
    if (!el) continue;
    try { el.scrollIntoView({ block: 'center' }); } catch (e) {}
    el.focus();
    if (el.select) el.select();
    return el.ownerDocument.activeElement === el;
  }
  return false;
})()`
}

// changeExpr dispatches input/change events so client-side validation runs.
func changeExpr(kind string) string {
	return `/*KC_LOGIN_CHANGE:` + kind + `*/ (() => {
` + jsFrames + `
  for (let i = 0; i < DOCS.length; i++) {
    const el = DOCS[i].querySelector('[data-kc-login="` + kind + `"]');
    if (el) {
      el.dispatchEvent(new Event('input', { bubbles: true }));
      el.dispatchEvent(new Event('change', { bubbles: true }));
      return true;
    }
  }
  return false;
})()`
}

var (
	exprFocusUsername  = focusExpr("username")
	exprFocusPassword  = focusExpr("password")
	exprFocusOTP       = focusExpr("otp")
	exprChangeUsername = changeExpr("username")
	exprChangePassword = changeExpr("password")
	exprChangeOTP      = changeExpr("otp")
)

// Compare inside the approved page. Never return a field value to the caller.
func sameIdentifierExpr(origin, username string) string {
	expected, _ := json.Marshal(username)
	pinned, _ := json.Marshal(origin)
	return `/*KC_LOGIN_SAME_IDENTIFIER*/ (() => {
  if (location.origin !== ` + string(pinned) + `) return false;
` + jsFrames + `
  for (const doc of DOCS) {
    const user = doc.querySelector('[data-kc-login="username"]');
    if (!user) continue;
    const pass = doc.querySelector('[data-kc-login="password"]');
    return !!pass && isVisible(user) && isVisible(pass) && user.value === ` + string(expected) + `;
  }
  return false;
})()`
}
