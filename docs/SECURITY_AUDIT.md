# HyperChi security audit · 2026-11-30

This review covered the framework’s session and authentication paths, production middleware and request logging, the CLI’s environment and scaffold commands, and Studio’s editor, agent, filesystem, and preview boundaries on `feat/studio`. Dependency scans covered the framework, CLI, six optional Go modules, and all three tracked npm lockfiles.

## Findings and fixes

| Finding | Change verified in this checkout |
| --- | --- |
| A dirty request could recreate a session after a concurrent logout or rotation. | Updates now require the previously persisted session key to exist. Rotation replaces it in one storage transaction. A stale save fails after revocation. Memory, bbolt, and Badger implement the operation. [Session store](../hyperchi/kv_sessions.go) |
| Studio exposed a local app on the LAN by default and ran app scripts on the editor’s origin. | The editor binds to loopback. Select and Hand inspect script-disabled documents. Interactive Preview runs on a separate loopback origin. The opt-in LAN listener serves one paired snapshot over TLS, with server-side expiry and no proxy or editor routes. [Studio server](../cmd/hyperchi/internal/studio/server.go) · [Snapshot handler](../cmd/hyperchi/internal/studio/preview.go) |
| Project reads could follow links beyond the project, and whole-file Undo could erase later work. | Studio pins an OS directory handle, checks regular files, and performs replacements relative to that root. Edits and Undo check the on-disk contents, attempt rollback on partial failure, and preserve retryable history. [Project filesystem](../cmd/hyperchi/internal/studio/project_files.go) |
| Environment listings, child processes, request logs, and session error messages could expose credentials. | The CLI lists variable names by default. Each agent receives an allowlisted environment and scoped MCP token. The measuring browser receives no editor credential. Request logging omits raw query and referring URL fields, and storage failure messages omit session IDs. [Agent runner](../cmd/hyperchi/internal/studio/agent.go) · [Request logger](../hyperchi/logging/logger.go) |
| Standalone middleware could treat a production deployment as development, and login failures performed different amounts of password verification work. | Standalone middleware follows the framework’s environment precedence. Authentication performs a bcrypt comparison at the framework’s default cost for missing and inactive accounts. [Middleware](../hyperchi/middleware/htmx.go) · [Authentication](../hyperchi/security/helpers.go) |

The full starter can now be generated with `--strict-csp`. A production Chromium run verified the theme interaction and htmx fragment swap with zero reported CSP violations. The compatibility checker reports literal template patterns with file and line numbers. [Production configuration](PRODUCTION.md)

## Dependency results

- The Badger module had two reachable Go advisories. Updating its compression and OpenTelemetry dependencies cleared both. The final scans reported zero reachable advisories across the framework, CLI, and six optional modules. [Compression advisory](https://pkg.go.dev/vuln/GO-2026-6865) · [OpenTelemetry advisory](https://pkg.go.dev/vuln/GO-2026-6974)
- The framework and consuming modules now use `golang.org/x/crypto v0.59.0`, which removes the unmaintained OpenPGP packages flagged in the earlier module scan. [Go advisory](https://pkg.go.dev/vuln/GO-2026-5932)
- The frontend lockfile initially had two high-severity dependency entries. The streamer example had eleven entries, including two critical. Updated lockfiles and the example’s scoped selector-parser override brought `npm audit` to zero across the frontend, streamer, and showcase lockfiles. The frontend and streamer production bundles built successfully.

## Showcase production sites

The live showcase listed four sites. The release images were built from the local checkouts, scanned with the production Go toolchain, and exercised locally with read-only root filesystems. Previous images were verified in the private registry before each rollout.

| Site | Release | Application checks |
| --- | --- | --- |
| [Playlogic](https://playlogic.io/) | `6418dd1c3231` | The access logger omits query strings and referring URLs. Home, press, sitemap, stylesheet, and health checks passed. The deployment retained the existing writable newsletter volume. |
| [Dueling Dice](https://duelingdice.playlogic.io/) | `93a8a2005ebe` | The site applies CSP and HSTS, confines static files to their directory, enforces server timeouts, and omits private URL fields from logs. Browser checks covered the mode dialog, purchase destination, and branded error page. The trailer returned the requested byte range. |
| [Final State](https://final-state.playlogic.io/) | `3628170b65c0` | htmx fragment requests no longer disclose the browser’s current URL through logs or a response header. The devlog, activity log, post-jam page, stylesheet, and health checks passed. |
| [HyperChi](https://hyperchi.regiellis.com/showcase) | `32e187835ea4` | The showcase runs the session-revocation fix and discards the browser’s current URL at the HTTP boundary. The gallery, docs, waitlist, stylesheet, and health checks passed. Its interactive directive examples still use a CSP that permits JavaScript expression evaluation and inline styles. |

The image audit found older OpenSSL and zlib packages across all four runtime images. The Dockerfiles now refresh Alpine packages when building a new release. The rebuilt images contain OpenSSL libraries `3.5.9-r2` and zlib `1.4-r0`. Checking each image’s 21 installed packages against Alpine’s published fixes found no outstanding version updates. Go vulnerability scans also passed on each application’s source and on the compiled server extracted from each image. [Alpine security database](https://secdb.alpinelinux.org/)

After rollout, the public HTTPS homepages and health endpoints returned the expected release IDs. Each running container’s image ID matched the locally audited image. All four reported healthy, ran under an unprivileged user with a read-only root filesystem, dropped all Linux capabilities, and had privilege escalation disabled.

## Verification and remaining limits

Go race tests and vet passed for the framework, CLI, and each optional module. Lint passed for the framework and CLI. All 23 frontend tests passed. Studio browser checks covered selecting an issue and its source, interacting with the isolated live preview, pairing a TLS snapshot, and preserving an external edit through an Undo conflict. Pairing expiry and link reuse were checked separately in handler tests.

Custom session providers can implement `AtomicSessionStore` or supply their native transaction through `KVSessionConfig.ReplaceSession`. Existing records and cookies keep their format. All workers using the same storage must run the updated write path for revocation to hold across processes. Two independent SQLite connections tested concurrent rotation and stale writes. [Migration details](../specs/SECURITY.md)

Restarting Studio now invalidates the old editor URL and browser cookie. Each launch generates fresh credentials in memory.

Studio preserves the displaced file in a private recovery directory and installs the replacement with a no-overwrite hard link. An editor saving by rename keeps its new file. A late write through an already-open descriptor remains in the retained original. A reader can briefly see a missing path during publication. Recovery files persist until manually removed. [Recovery guide](STUDIO.md)

A recipient can keep a snapshot they viewed before expiry. Agent credential checks covered subprocess configuration and MCP authorization. Live provider billing and sign-in were outside this review.
