package browser

import (
	"fmt"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
	"github.com/ysmood/gson"
)

// GrantClipboard grants clipboard-read + clipboard-write to b's browser context,
// scoped to b.BrowserContextID (PASTE-02). It mirrors downloadBehaviorCtx: the
// grant applies ONLY to that incognito context in shared-isolation mode, so one
// session's clipboard permission never leaks into another context sharing the
// process (ISO-01); an empty BrowserContextID (process-per-session mode) targets
// the process's default context. It is the production twin of the CLIP-04 gate's
// grantClipboardCtx helper. Idempotent — safe to call before every paste.
//
// AllowWithoutSanitization is set on the descriptor so the async Clipboard API's
// read/write succeed without the sanitizing-write gate (the mechanism STACK.md
// empirically verified). The grant persists, so writeText/readText need no
// per-op transient activation (MDN Chromium rule).
func GrantClipboard(b *rod.Browser) error {
	if b == nil {
		return nil
	}
	for _, name := range []string{"clipboard-read", "clipboard-write"} {
		err := proto.BrowserSetPermission{
			Permission:       &proto.BrowserPermissionDescriptor{Name: name, AllowWithoutSanitization: true},
			Setting:          proto.BrowserPermissionSettingGranted,
			BrowserContextID: b.BrowserContextID,
		}.Call(b)
		if err != nil {
			return fmt.Errorf("grant %s: %w", name, err)
		}
	}
	return nil
}

// SeedClipboard writes text into page's async clipboard via
// navigator.clipboard.writeText, awaiting the returned promise (page.Eval awaits
// + returns by value). The page MUST be a secure context (loopback/https) with a
// prior GrantClipboard, else writeText rejects with NotAllowedError. It first
// enables focus emulation as headless focus hardening: the async Clipboard API
// requires document focus, and while --headless=new already reports
// document.hasFocus()==true on the target host (STACK.md), setFocusEmulationEnabled
// is the belt-and-suspenders guard so the seed never fails on a page that has not
// yet taken focus. Idempotent.
func SeedClipboard(page *rod.Page, text string) error {
	if page == nil {
		return nil
	}
	if err := (proto.EmulationSetFocusEmulationEnabled{Enabled: true}).Call(page); err != nil {
		return fmt.Errorf("focus emulation: %w", err)
	}
	// Set the per-page self-seed guard around the seed writeText so the COPY-01
	// copy hook's writeText wrapper does NOT echo this server-initiated seed back
	// as a clipboard_content (the self-seed suppression seam; NORM-02 / Phase 29
	// adds the full one-shot echo guard). The guard is set and cleared
	// synchronously around the wrapped writeText call, and the wrapper's
	// forward-check runs synchronously inside writeText (before the promise
	// resolves), so it observes the guard true and skips the echo. A page with no
	// copy hook installed just carries a harmless unused global. Idempotent.
	if _, err := page.Eval(`(t) => {
		window.__ggClipSeedGuard = true;
		try { return navigator.clipboard.writeText(t); }
		finally { window.__ggClipSeedGuard = false; }
	}`, text); err != nil {
		return fmt.Errorf("seed writeText: %w", err)
	}
	return nil
}

// copyHookFn is the arrow function injected per-document (COPY-01) that observes
// what the user copies inside the isolated page and forwards it to Go through the
// exposed window.__ggCopyEmit binding. It hooks TWO capture points, both funneling
// to that single binding:
//
//	(a) capture-phase copy/cut listeners read the user's selection —
//	    activeElement.value[selectionStart..selectionEnd] for <input>/<textarea>
//	    (getSelection() is empty for form-field selections per spec), else
//	    getSelection().toString() for DOM/contenteditable.
//	(b) navigator.clipboard.writeText / .write(ClipboardItem) wrappers, because
//	    modern "Copy" buttons call writeText directly and fire NO copy event
//	    (folded MAJOR-1). The original is called first (page behaviour preserved),
//	    then the text is forwarded.
//
// window.__ggClipSeedGuard (set by SeedClipboard around the PASTE-02 seed) makes
// the seed's own writeText a no-echo — the self-seed suppression seam. The
// empty/whitespace no-op and the size cap are enforced at the single Go chokepoint
// (Session.pushClipboardContent), so the JS forwards verbatim and the policy stays
// central. The realm guard (window.__ggCopyHookInstalled) makes re-injection
// idempotent so writeText is never double-wrapped (which would double-emit).
const copyHookFn = `() => {
	if (window.__ggCopyHookInstalled) return;
	window.__ggCopyHookInstalled = true;
	var emit = function (t) {
		try {
			if (window.__ggCopyEmit) window.__ggCopyEmit(typeof t === "string" ? t : (t == null ? "" : String(t)));
		} catch (e) {}
	};
	var readSelection = function () {
		try {
			var el = document.activeElement;
			if (el && (el.tagName === "INPUT" || el.tagName === "TEXTAREA") &&
				typeof el.selectionStart === "number" && typeof el.selectionEnd === "number" &&
				el.selectionEnd > el.selectionStart) {
				return String(el.value).slice(el.selectionStart, el.selectionEnd);
			}
			var sel = window.getSelection && window.getSelection();
			return sel ? sel.toString() : "";
		} catch (e) { return ""; }
	};
	var onCopy = function () { emit(readSelection()); };
	document.addEventListener("copy", onCopy, true);
	document.addEventListener("cut", onCopy, true);
	try {
		var clip = navigator.clipboard;
		if (clip && typeof clip.writeText === "function") {
			var origWriteText = clip.writeText.bind(clip);
			clip.writeText = function (text) {
				var p = origWriteText(text);
				if (!window.__ggClipSeedGuard) emit(text);
				return p;
			};
		}
		if (clip && typeof clip.write === "function" && typeof ClipboardItem !== "undefined") {
			var origWrite = clip.write.bind(clip);
			clip.write = function (items) {
				var p = origWrite(items);
				try {
					if (!window.__ggClipSeedGuard && items) {
						for (var i = 0; i < items.length; i++) {
							var it = items[i];
							if (it && it.types && it.types.indexOf("text/plain") !== -1) {
								it.getType("text/plain").then(function (b) { return b.text(); }).then(function (txt) { emit(txt); }).catch(function () {});
							}
						}
					}
				} catch (e) {}
				return p;
			};
		}
	} catch (e) {}
}`

// InstallCopyHook injects the per-document copy/cut + writeText observation hook
// (COPY-01) on page and wires a JS->Go binding (page.Expose) that forwards each
// captured copy string to onText. It returns a stop func that removes the binding,
// the injected new-document script, and go-rod's Runtime.bindingCalled pump
// goroutine; the session layer records it and Manager.Close invokes it BEFORE the
// browser is killed so the copy-hook goroutine is reaped at teardown (INV-07 names
// it). The hook + binding are scoped to this page (this session's incognito
// BrowserContext / dedicated process), so no session can observe another's copies
// (session isolation). Nil-safe (a nil page or nil onText yields a no-op stop).
//
// The caller MUST install this ONLY when the clipboard is effective
// (Config.ClipboardEffective: clipboard.enabled && browser.isolation=="process"):
// under the default shared isolation the process-global clipboard buffer makes
// clipboard inert (D-27-clip04-fork Option 1), so no hook is installed there and
// nothing can push (INV-07).
func InstallCopyHook(page *rod.Page, onText func(string)) (func() error, error) {
	noop := func() error { return nil }
	if page == nil || onText == nil {
		return noop, nil
	}
	// window.__ggCopyEmit(text) -> onText(text). go-rod maps the stable name to a
	// random internal binding and pumps Runtime.bindingCalled through a background
	// EachEvent goroutine that unbind() cancels. The forwarded arg is the copy text
	// (the binding is always called with a single string).
	unbind, err := page.Expose("__ggCopyEmit", func(arg gson.JSON) (interface{}, error) {
		onText(arg.Str())
		return nil, nil
	})
	if err != nil {
		return noop, fmt.Errorf("expose copy binding: %w", err)
	}
	// Inject on every future document (survives navigations/reloads — the kiosk
	// nav loads the first real content) as a self-invoked IIFE.
	removeScript, err := page.EvalOnNewDocument("(" + copyHookFn + ")()")
	if err != nil {
		_ = unbind()
		return noop, fmt.Errorf("inject copy hook: %w", err)
	}
	// Also install on the current document (page.Eval calls the arrow function).
	// Best-effort: about:blank has nothing to copy, but a page already loaded
	// before install still gets the hook; the new-document injection covers the
	// kiosk navigation regardless, so a failure here is non-fatal.
	_, _ = page.Eval(copyHookFn)
	return func() error {
		e1 := removeScript()
		e2 := unbind()
		if e1 != nil {
			return e1
		}
		return e2
	}, nil
}
