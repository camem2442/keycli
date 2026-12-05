package login

// Page scripts used by the CDP fill. Each expression is a self-contained IIFE
// and returns only booleans (or the URL string), never page text or field
// values. The leading markers let tests recognise the call without running a
// browser.

const (
	exprLocation = `/*KC_LOGIN_LOCATION*/ (() => location.href)()`

	exprDetect = `/*KC_LOGIN_DETECT*/ (() => {
  const KEY = 'data-kc-login';
  const visible = (el) => {
    if (!(el instanceof HTMLElement)) return false;
    if (el.disabled || el.readOnly) return false;
    const s = getComputedStyle(el);
    if (s.display === 'none' || s.visibility === 'hidden' || Number(s.opacity) === 0) return false;
    const r = el.getBoundingClientRect();
    return r.width > 0 && r.height > 0;
  };
  const inputs = Array.from(document.querySelectorAll('input')).filter(visible);
  const pass = inputs.find((el) => el.type === 'password') || null;
  const hint = (el) => [el.name, el.id, el.placeholder, el.autocomplete, el.getAttribute('aria-label')].join(' ');
  const userOf = (list) => list.find((el) =>
    el.type === 'email' || el.autocomplete === 'username' ||
    /user|email|login|account|identifier/i.test(hint(el))
  ) || null;
  let user;
  if (pass) {
    const i = inputs.indexOf(pass);
    user = userOf(inputs.slice(0, i >= 0 ? i : inputs.length).reverse());
  } else {
    user = userOf(inputs);
  }
  const otp = inputs.find((el) => {
    const h = hint(el);
    if (/otp|totp|2fa|two.?factor|one.?time|verif/i.test(h)) return true;
    return /(^|\b)code(\b|$)/i.test(h) && (el.inputMode === 'numeric' || el.type === 'tel' || (el.maxLength > 0 && el.maxLength <= 8));
  }) || null;
  if (pass) pass.setAttribute(KEY, 'password');
  if (user) user.setAttribute(KEY, 'username');
  if (otp) otp.setAttribute(KEY, 'otp');
  const captcha = !!document.querySelector('iframe[src*="captcha" i], .g-recaptcha, .h-captcha, [data-sitekey], [id*="turnstile" i], [class*="turnstile" i]');
  const passkey = !pass && !!document.querySelector('[data-passkey], [autocomplete="webauthn"], button[data-testid*="passkey" i], a[href*="passkey" i]');
  return { user: !!user, pass: !!pass, otp: !!otp, captcha, passkey, top: window.top === window };
})()`

	exprFocusUsername = `/*KC_LOGIN_FOCUS:username*/ (() => {
  const el = document.querySelector('[data-kc-login="username"]');
  if (!el) return false;
  el.focus();
  if (el.select) el.select();
  return document.activeElement === el;
})()`

	exprFocusPassword = `/*KC_LOGIN_FOCUS:password*/ (() => {
  const el = document.querySelector('[data-kc-login="password"]');
  if (!el) return false;
  el.focus();
  if (el.select) el.select();
  return document.activeElement === el;
})()`

	exprFocusOTP = `/*KC_LOGIN_FOCUS:otp*/ (() => {
  const el = document.querySelector('[data-kc-login="otp"]');
  if (!el) return false;
  el.focus();
  if (el.select) el.select();
  return document.activeElement === el;
})()`

	exprChangeUsername = `/*KC_LOGIN_CHANGE:username*/ (() => {
  const el = document.querySelector('[data-kc-login="username"]');
  if (el) { el.dispatchEvent(new Event('input', {bubbles: true})); el.dispatchEvent(new Event('change', {bubbles: true})); }
  return true;
})()`

	exprChangePassword = `/*KC_LOGIN_CHANGE:password*/ (() => {
  const el = document.querySelector('[data-kc-login="password"]');
  if (el) { el.dispatchEvent(new Event('input', {bubbles: true})); el.dispatchEvent(new Event('change', {bubbles: true})); }
  return true;
})()`

	exprChangeOTP = `/*KC_LOGIN_CHANGE:otp*/ (() => {
  const el = document.querySelector('[data-kc-login="otp"]');
  if (el) { el.dispatchEvent(new Event('input', {bubbles: true})); el.dispatchEvent(new Event('change', {bubbles: true})); }
  return true;
})()`
)
