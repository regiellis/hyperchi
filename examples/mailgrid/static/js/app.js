// Mailgrid's page setup. Loaded after htmx, its SSE extension, and the
// HyperChi directives runtime.

// Every htmx request carries the CSRF token as an X-CSRF-Token header, read
// from the csrf_token cookie the middleware sets (it is not HttpOnly for
// this). One listener covers buttons such as Remove and Cancel that send no
// form, so no element needs its own token. Forms also render the token as a
// csrf_token field, which is what a post without JavaScript sends.
function csrfToken() {
  for (const part of document.cookie.split(";")) {
    const [name, ...rest] = part.trim().split("=");
    if (name === "csrf_token") return decodeURIComponent(rest.join("="));
  }
  return "";
}

document.addEventListener("htmx:config:request", (event) => {
  const token = csrfToken();
  if (token) event.detail.ctx.request.headers["X-CSRF-Token"] = token;
});

HyperChi.start();
