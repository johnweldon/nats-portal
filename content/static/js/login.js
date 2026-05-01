// One-shot login token exchange.
// The terminal prints http://127.0.0.1:<port>/_/login#<token>.
// We read the token from location.hash, POST it to /_/login,
// receive the session cookie, scrub the URL, and redirect home.
(function () {
	"use strict";
	var token = location.hash.replace(/^#/, "");
	if (!token) {
		document.body.textContent = "no token in URL fragment";
		return;
	}
	fetch("/_/login", {
		method: "POST",
		credentials: "same-origin",
		headers: { "Content-Type": "text/plain" },
		body: token,
	}).then(function (r) {
		if (!r.ok) {
			document.body.textContent = "login failed: " + r.status;
			return;
		}
		history.replaceState(null, "", "/");
		location.replace("/");
	}).catch(function (e) {
		document.body.textContent = "login error: " + e;
	});
})();
