// Page bootstrap. Opens an SSE stream per declared source, listens for
// "value" events from the NATS KV watch on the server, and writes the
// extracted value into every element bound to that source.
//
// Bindings come from shortcode-emitted attributes:
//   <span data-text="$<id>(.<path>)?"></span>
// data-text contains a Datastar-style signal accessor. We parse it,
// not Datastar; v1 doesn't ship the Datastar runtime.
//
// Also opens /_/reload so author saves trigger location.reload(); does
// nothing if the server hasn't been started with a content override.
(function () {
	"use strict";

	// Track every EventSource so we can close them on pagehide / unload.
	// Without this, browsers may keep stale connections alive in
	// bfcache, eating per-origin connection slots and throttling
	// subsequent navigation.
	var streams = [];
	function track(es) {
		streams.push(es);
		return es;
	}
	function closeAll() {
		while (streams.length) {
			try { streams.pop().close(); } catch (_) {}
		}
	}
	window.addEventListener("pagehide", closeAll);
	window.addEventListener("beforeunload", closeAll);

	function parseSignal(spec) {
		// "$id" or "$id.path.to.field"
		var m = /^\$([a-z][a-z0-9_-]*)(?:\.(.+))?$/i.exec(spec);
		if (!m) return null;
		return { id: m[1], path: m[2] || "" };
	}

	function walkPath(value, path) {
		if (!path) return value;
		var parts = path.split(".");
		for (var i = 0; i < parts.length; i++) {
			if (value === null || typeof value !== "object") return undefined;
			value = value[parts[i]];
		}
		return value;
	}

	function applyValue(id, raw) {
		var data;
		try {
			data = JSON.parse(raw);
		} catch (_) {
			data = raw;
		}
		document.querySelectorAll('[data-text]').forEach(function (el) {
			var sig = parseSignal(el.getAttribute("data-text"));
			if (!sig || sig.id !== id) return;
			var v = walkPath(data, sig.path);
			el.textContent = v === undefined || v === null ? "" : String(v);
		});
		document.querySelectorAll('[data-show]').forEach(function (el) {
			var sig = parseSignal(el.getAttribute("data-show"));
			if (!sig || sig.id !== id) return;
			var v = walkPath(data, sig.path);
			el.style.display = v ? "" : "none";
		});
	}

	function collectIDs() {
		var ids = new Set();
		document.querySelectorAll('[data-text],[data-show]').forEach(function (el) {
			var spec =
				el.getAttribute("data-text") || el.getAttribute("data-show");
			var sig = parseSignal(spec);
			if (sig) ids.add(sig.id);
		});
		return ids;
	}

	function openValueStream(id) {
		var url =
			"/_/sse?page=" +
			encodeURIComponent(location.pathname) +
			"&id=" +
			encodeURIComponent(id);
		var es = track(new EventSource(url));
		es.addEventListener("value", function (e) {
			applyValue(id, e.data);
		});
		es.addEventListener("status", function (e) {
			console.warn("source", id, "status:", e.data);
		});
		// Browser auto-reconnects on transient drops; nothing else to do.
	}

	function openReloadStream() {
		// Only open the long-lived reload SSE when the server tells us
		// it's actually watching a content directory. Otherwise we'd
		// burn a browser HTTP/1.1 connection slot per page for an SSE
		// that can never fire, which throttles real navigation.
		if (!document.querySelector('meta[name="np-reload"]')) {
			return;
		}
		var es = track(new EventSource("/_/reload"));
		es.addEventListener("reload", function () {
			location.reload();
		});
	}

	// Intercept form submit on req-form shortcodes: POST as
	// multipart/form-data to the form's action URL, render the
	// responder's reply into a sibling <pre class="req-result">.
	// Without this handler the form would do a default GET to the
	// current page, which is not what anyone wants.
	function wireReqForms() {
		document.querySelectorAll("form.req-form").forEach(function (form) {
			form.addEventListener("submit", function (e) {
				e.preventDefault();
				var fd = new FormData(form);
				fetch(form.action, {
					method: "POST",
					body: fd,
					credentials: "same-origin",
				})
					.then(function (r) {
						return r.text().then(function (txt) {
							return { ok: r.ok, status: r.status, body: txt };
						});
					})
					.then(function (res) {
						var out = form.parentNode.querySelector(
							'pre.req-result[data-for="' + form.action + '"]'
						);
						if (!out) {
							out = document.createElement("pre");
							out.className = "req-result";
							out.setAttribute("data-for", form.action);
							form.parentNode.insertBefore(out, form.nextSibling);
						}
						out.textContent = res.ok
							? res.body
							: "[" + res.status + "] " + res.body;
					})
					.catch(function (err) {
						console.error("req-form submit:", err);
					});
			});
		});
	}

	function init() {
		collectIDs().forEach(openValueStream);
		openReloadStream();
		wireReqForms();
	}

	if (document.readyState === "loading") {
		document.addEventListener("DOMContentLoaded", init);
	} else {
		init();
	}
})();
