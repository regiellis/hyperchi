# Agent idiom eval results

## 2026-11-19, Claude Sonnet, two tasks, one run, plain-CSS scaffold

A light run after `hyperchi new` moved from Tailwind to plain CSS in `static/css/app.css` and
the agent guide gained its Styles section. Only the two tasks that write the most markup ran.

| Run | 1 signup form | 5 message counter | Pass rate |
| --- | --- | --- | --- |
| Scaffold with `AGENTS.md` | pass | pass | 2/2 |

Zero violations, 49 and 55 seconds. The grader does not look at styles, so both projects were
read by hand. Neither wrote a utility class, a `style` attribute, or a `<style>` block, and
neither added a second stylesheet. Both reused the scaffold's classes (`btn btn-primary`,
`input`, `demo-row`, `wrap`) and appended a commented section of semantic rules to `app.css`
that reads the tokens (`var(--ink-3)`, `var(--rule)`, `var(--radius-lg)`). The signup agent
needed an error color and added `--field-error` to both `:root` and `:root.dark`, as the
guide asks. Tasks 2 to 4 did not run, and there was no control run, so this shows the guide's
style rules were followed twice, not how often. A style check in the grader (utility classes,
inline styles) would let the full run cover it. Run directory:
`tmp/agent-eval/20261119-111258`.

## 2026-11-07, Claude Sonnet, five tasks, one run, browser code under the CSP

Run after the agent guide gained its Browser code section (components in `src/main.js`, no
inline `<script>`, `hc-data` calls the factory, the `.cspNonce` caveat) and the grader gained
the `inline_script` and `bare_hc_data` template checks.

| Run | 1 signup form | 2 search fragment | 3 JSON API | 4 live chat | 5 message counter | Pass rate |
| --- | --- | --- | --- | --- | --- | --- |
| Scaffold with `AGENTS.md` | pass | pass | pass | pass | pass | 5/5 |

Zero violations of any kind, 23 to 90 seconds per task. Tasks 1 to 4 wrote no browser code,
so they pass the new checks without testing them; task 5 was added because it needs local
state. Its agent registered `feedback` in `src/main.js` above `HyperChi.start()`, bound
`hc-data="feedback()"`, and wrote no inline script. Run with `ENVIRONMENT=production` and
driven in headless Chrome, the button was disabled while the message was empty, the counter
read 275 after five characters, and the post (CSRF token included) returned the thank-you,
with a clean console. No control run. Run directories: `tmp/agent-eval/20261107-091324`
(tasks 1 to 4) and `tmp/agent-eval/20261107-091534` (task 5).

## 2026-10-27, Claude Sonnet, four tasks, one run, Context helpers

Run after the agent guide gained the typed readers (`ParamInt64`, `ParamUUID`, `QueryBool`,
`FormValues`, ...) and the response helpers (`Back`, `Attachment`, `ETag`/`Fresh`/`NotModified`,
`WantsJSON`).

| Run | 1 signup form | 2 search fragment | 3 JSON API | 4 live chat | Pass rate |
| --- | --- | --- | --- | --- | --- |
| Scaffold with `AGENTS.md` | pass | pass | pass | pass | 4/4 |

Zero net/http fallbacks, and 22 to 56 seconds per task. No project called a new helper: none of the
four tasks needs a download, a referrer redirect, a conditional GET, or a UUID route. The run
shows the longer table did not pull agents back to net/http. It does not show agents adopt the
new helpers. A task that exercises them would. Run directory: `tmp/agent-eval/20261027-002008`.

## 2026-10-07, Claude Sonnet, four tasks, one run, v0.3.0

Run after the agent guide gained the CSRF rule (`AutoMiddleware` now refuses unsafe requests
without the token).

| Run | 1 signup form | 2 search fragment | 3 JSON API | 4 live chat | Pass rate |
| --- | --- | --- | --- | --- | --- |
| Scaffold with `AGENTS.md` | pass | pass | pass | pass | 4/4 |

Zero net/http fallbacks in every project; 33 to 108 seconds per task. The signup agent put
`<input type="hidden" name="csrf_token" value="{{.csrfToken}}">` in its form, as the guide
says. The grader checks code shape only, so the signup app was also run: a POST without the
token got 403, a bad email with the token 422 with the form re-rendered, and a valid signup
200. No control run this time; the October 5 control still describes what it can and cannot
show. Run directory: `tmp/agent-eval/20261007-143856`.

## 2026-10-05, Claude Sonnet, four tasks, one run each

| Run | 1 signup form | 2 search fragment | 3 JSON API | 4 live chat | Pass rate |
| --- | --- | --- | --- | --- | --- |
| Scaffold with `AGENTS.md` | pass | pass | pass | pass | 4/4 |
| Control, `AGENTS.md` and `CLAUDE.md` deleted | pass | pass | pass | pass | 4/4 |

Every project built with zero net/http fallbacks. Both runs used Context handlers throughout,
`hyperchi.Bind` with `FieldErrors` and a 422 fragment for the signup, `c.JSON` with
`hyperchi.NotFound`/`BadRequest` for the API, and `app.WebSocket` with `BindMessage`,
`s.Swap`, and `app.Room` for the chat. Agents took 31 to 108 seconds per task. The outputs
were read, not just graded: they are complete, idiomatic implementations.

**What the control does and does not show.** The control agents still found the framework's
guidance: the scaffolded `go.mod` replaces HyperChi with the local checkout, whose README,
package docs, examples, and `cmd/_scaffold/AGENTS.md` all teach the Context API (one control
agent says it followed "the scaffold's AGENTS.md" after reading it from the framework
source). So the control does not isolate the in-project guide. It shows that the framework's
own code and docs now steer agents correctly even without it, which is close to what a
module downloaded from the proxy would offer. Isolating `AGENTS.md` would need a framework
copy stripped of docs; not worth building while both variants pass.

Before the context-first API, the scaffold itself used `(w, r)` handlers rendering through
JSON, so a pass rate was not measurable in the same terms; that is the regression this eval
now guards. Run directories: `tmp/agent-eval/20261005-125740` (with guide) and
`tmp/agent-eval/20261005-125913` (control).
