# AGENTS.md

## 1. Project
A self-hosted web app, run with Docker, for tracking books. Each book is saved as a Markdown memo in a chosen [Memos](https://github.com/usememos/memos) space.

**Principles:** simple flows, mobile first, few dependencies, secure by default.

## 2. Stack
Chosen to be fast, lightweight, and auditable.
- Go **1.25+** (pinned in `go.mod`), stdlib first. 1.25 is required for `http.CrossOriginProtection`; `crypto/hkdf` is available from 1.24.
- `net/http`, `html/template`, `log/slog`, `encoding/csv`, `embed`
- HTMX and plain CSS, no JS build step
- SQLite via `modernc.org/sqlite` (no CGO)
- `@zxing/browser` for barcodes (pinned, served from embedded assets)
- **Never** `text/template` for HTML. `html/template` only.
- Markdown rendering: only via a sanitizer allowlist (see §11.4). If no renderer is approved, display notes as escaped plain text.
- One binary, templates and static files embedded. No CDNs.

## 3. Structure
```
cmd/booktracker/main.go
internal/
  config/  store/       # env vars; schema, migrations, queries
  memos/                # ALL Memos API calls live here
  books/                # lookup, ISBN, memo formatting, sync
  lists/                # want-to-read list generation
  importer/  stats/     # Goodreads CSV; reading stats
  auth/  web/           # sessions, encryption; handlers
web/templates/  web/static/  web/embed.go
Dockerfile  docker-compose.yml  .env.example
```
A `testdata/` directory at the repo root holds fixtures (Goodreads sample, broken memos, XSS payloads, want-list golden files).

## 4. Commands
The scaffold must make these work:
```
go run ./cmd/booktracker
go test ./...
go vet ./... && gofmt -l .
govulncheck ./...                            # required before any phase is done
docker compose up -d                         # existing Memos
docker compose --profile with-memos up -d    # bundled Memos
```

## 5. Configuration
| Variable | Required | Meaning |
|---|---|---|
| `MEMOS_URL` | no | Default for the sign-in server field. Must be `http://` or `https://`, no userinfo. Bundled: `http://memos:5230` |
| `SECRET_KEY` | no, generated in `DATA_DIR/secret.key` | **At least 32 random bytes.** Used only as HKDF input, never directly as a cipher key |
| `DATA_DIR` | no | Default `/app/data`. Created `0700`; DB and covers inside are `0600` |
| `COOKIE_SECURE` | no | Default empty: detect HTTPS per request (`r.TLS` or `X-Forwarded-Proto`) |
| `MEMOS_PUBLIC_URL` | no | Browser address for "Open in Memos" links. Default `MEMOS_URL`. Must be `http(s)` |
| `TRUSTED_PROXY_CIDRS` | no | Comma-separated CIDRs allowed to set `X-Forwarded-Proto`. Default empty (trust nothing) |
| `GOOGLE_BOOKS_KEY` | no | Optional Google Books fallback key. Never logged, never sent to the browser |

Rules:
- Users enter their Memos server at sign-in; accounts are keyed on server and username. `ALLOWED_MEMOS_URLS` (optional) restricts the choice. Reject non-`http(s)` URLs, URLs with credentials and link-local addresses.
- Inside Docker, `localhost` means the container itself. Document this (`http://memos:5230` for bundled).
- If `COOKIE_SECURE=true` and the request is plain HTTP **and the proxy is not trusted**, show a clear banner explaining `COOKIE_SECURE=false` for local testing or to serve over HTTPS. Do not fail login silently.
- Trust `X-Forwarded-Proto` only when the peer is inside `TRUSTED_PROXY_CIDRS`.
- At startup, refuse to boot if `SECRET_KEY` is shorter than 32 bytes. Log a warning if the Memos version is untested.

## 6. Features and acceptance criteria

### 6.1 Login
- Sign in with Memos username and password, or paste a personal access token (needed for SSO users).
- After password sign-in, create a personal access token named `Book Tracker`. **Never store or log the password.** Send it only to `/api/auth/signin` on the chosen server; do not follow redirects on the auth call.
- Reuse a working stored token instead of creating one at each login.
- Logout ends this device's session only. A separate "Disconnect Memos" action revokes the app's token and stops syncing. If the revoke call fails, clear the token locally anyway and warn.
- Sessions last 30 days, renewed on use, with an **absolute cap of 90 days**. Rotate the session ID on login and on any privilege change (session-fixation defence).
- First run: log in, pick or create a space, confirm who can see memos, then add a book.
- A revoked or expired token sends the user to login without losing data. An undecryptable token is cleared and treated as disconnected.

### 6.2 Spaces
- List the user's spaces, select one, or create one (suggest "Books").
- Edit title and description. View, invite and remove members, and change roles.
- Show admin actions only to space admins. Handle 403 cleanly.
- **No space deletion.** It permanently deletes the memos inside.

### 6.3 Adding books
- By barcode, ISBN, or title/author search. Manual entry if nothing is found.
- Validate ISBN-10/13 checksums. Book barcodes are EAN-13 starting 978 or 979.
- The user confirms the match before saving.
- Warn about duplicates (same ISBN, or same title and author), but allow them.
- Continuous scan mode for adding a shelf of books. The scanner runs entirely client-side; no camera frames leave the browser.
- If the camera is denied or unavailable, focus the ISBN field.
- Validate all user-supplied strings for length before storing or sending to Memos.

### 6.4 Tracking
- Status: `to-read`, `reading`, `finished`, `dropped`
- Rating: 1 to 5, optional. Notes: Markdown, stored raw, **rendered only through the sanitizer**.
- Start and finish dates: editable. Prefill today on status change. Finish cannot precede start.
- Library list with status filter and search.
- Removing a book asks whether to delete the memo too. Default: keep it.
- Export the library as CSV. **Mitigate formula injection**: prefix cells that start with `=`, `+`, `-`, or `@` with a single quote.
- One read per book entry. A reread is added as a new entry.
- "Today" and stats use the user's time zone, not the server's.

### 6.5 Owned and Read
- Two independent toggles on every book, in the list and on the book page.
- **Owned** is its own field. **Read** means status is `finished`, so the two never disagree. `dropped` is never read.
- Turning Read on sets `finished` and prefills the finish date. Turning it off restores the previous status (default `to-read`) and clears the finish date after confirming.
- Library tabs: All, Owned, Read. Filters can combine them.
- Separation is by tabs and tags, not spaces.
- Stats include owned, and owned but unread.

### 6.6 Want to Read list
A dedicated, mobile-first view for **quick lookup in a bookstore or library**. No new status: it is exactly the set of books with `status = to-read`.

**Web page — `/want`**
- Single column, no cover images in the list (fast on phone data). Rows show: title (bold), author (muted), year, ISBN in monospace.
- Search box at the top: filters by title, author, or ISBN.
- Sort: author surname then title (default); also by date added and by title.
- Tap a row to expand: small cover, notes, actions — *Mark owned*, *Start reading*, *Remove from list*.
- Owned-but-unread books show an `owned` badge. A filter can hide owned items.
- "**Check ISBN**" mode: a button opens the camera (or focuses an ISBN field). After scanning or typing, show one of:
  - **On your want list** — with one-tap *Mark owned* or *Start reading*
  - **Already in your library** — with current status
  - **Not on any list** — with one-tap *Add to want to read* (runs the normal lookup + confirm flow)
- Works with `COOKIE_SECURE=true` over HTTPS; localhost is allowed for development.

**In Memos**
- Every book memo already carries `#book #to-read`, so filtering Memos by those tags shows the same set. Document this in the README and in the UI.
- **Aggregated "Want to Read" memo** (on by default, toggle in settings): a single memo titled `Want to Read`, tagged `#want-to-read #list`, containing a compact list:
  ```markdown
  ## Want to Read
  _Updated 2026-12-22 · 47 books_

  - **The Left Hand of Darkness** — Ursula K. Le Guin (1969) · ISBN 9780441478125
  - **Piranesi** — Susanna Clarke (2020) · ISBN 9781635575637
  - **The Dispossessed** — Ursula K. Le Guin (1974) · ISBN 9780061054884

  #want-to-read #list
  ```
- The list memo lives in the selected space and uses the user's default visibility. Warn about space visibility during first-run.
- The app owns this memo's content. Hand edits in Memos are overwritten on the next regeneration. Say so in the UI and in the memo itself (*"Generated by Book Tracker — edits may be overwritten"*).
- Regeneration trigger: any transition to or from `to-read` (add, status change, remove, restore from Memos). Debounce changes within 2 s into one update.
- If the list memo is deleted in Memos, recreate it on the next regeneration without asking (it is derived, not user data).
- Store list memo state in a `list_memos` table (§10). `memo_id` is generated before first create and checked before retry, same as a book memo.

**Acceptance**
- `/want` loads in under 200 ms for 500 to-read books with no covers fetched.
- Search by ISBN finds the book without leaving the page.
- Check mode reports the correct state for: not found, on want list, already reading, already finished, already owned.
- The aggregated memo text is byte-identical to the golden fixture in `testdata/` for a fixed set of books.
- Tag filtering in Memos by `#book #to-read` returns the same set as `/want`.

### 6.7 Goodreads import
- Upload the Goodreads CSV export. **Max 10 MB, max 50,000 rows**; reject larger files with a clear error. Parse with `encoding/csv`.
- Map: title, author, ISBN13 (else ISBN), My Rating (0 = none), Date Read to finish date, My Review to notes.
- Shelves: `to-read` to `to-read`, `currently-reading` to `reading`, `read` to `finished`. Ask about custom shelves.
- Strip the `="..."` wrapper around ISBNs. Leave start date empty.
- Set Owned if the export's Owned Copies is above 0.
- Preview first: show counts, duplicates and errors. **Escape all preview content**; never render raw CSV cells as HTML.
- Many rows have no ISBN. Also detect duplicates by Goodreads Book Id and title plus author, so re-importing is safe.
- Ask whether to create memos. Warn that many memos will appear to space members.
- Sync in a resumable background queue, rate limited to **1 memo create per 2s per user**; honor `Retry-After` on 429 up to 60s, then exponential backoff (2s, 4s, 8s, cap 60s). Progress and Retry.

### 6.8 Reading stats
- Books finished per year and month, counts by status, average rating, average days to finish.
- Computed from SQLite, per user. Skip books missing the needed dates.
- Charts are plain HTML and CSS bars.

## 7. Book lookup
- Primary: Open Library
  - Search: `https://openlibrary.org/search.json?q=` (URL-encode the query)
  - ISBN: `https://openlibrary.org/isbn/{isbn}.json` (validate ISBN format first)
  - Cover: `https://covers.openlibrary.org/b/id/{cover_id}-M.jpg` (validate `cover_id` is an integer)
- Send a descriptive User-Agent with a contact. Cache results. Set timeouts (5s connect, 10s total).
- Fallback: Google Books (`https://www.googleapis.com/books/v1/volumes`), only when Open Library has no match or is down.
- **SSRF guard**: outbound clients must reject loopback, link-local, private, and reserved IPs at dial time, and follow redirects only to allowlisted hosts. Allowlist is exactly: `openlibrary.org`, `covers.openlibrary.org`, `www.googleapis.com`. Do not fetch user-supplied URLs.
- Cap response bodies with `io.LimitReader` (2 MB for JSON, 2 MB for covers).
- Cache covers locally under `DATA_DIR/covers/{sha256(url)}.jpg`; serve via `/covers/{hash}`. Show a placeholder when missing.
- Never log Google Books keys or full upstream responses.

## 8. Memos API
Written against **26.11.3**. The API can change in any release.
Check https://usememos.com/docs/api/latest and the server's version before changing the client. Paths in this version have **no `/v1`**.

| Action | Call |
|---|---|
| Sign in | `POST /api/auth/signin` (`passwordCredentials`) |
| Current user | `GET /api/auth/me` |
| Create token | `POST /api/users/{user}/personalAccessTokens` |
| Revoke token | `DELETE /api/users/{user}/personalAccessTokens/{id}` |
| Spaces | `GET`, `POST /api/spaces` |
| One space | `GET`, `PATCH /api/spaces/{id}` |
| Members, invitations | See Space Service docs |
| Create memo | `POST /api/memos` (`content`, `visibility`, `space`) |
| Read, update, delete | `GET`, `PATCH`, `DELETE /api/memos/{id}` |

- Auth header: `Authorization: Bearer <token>`. Never log the header or the token.
- Updates need `updateMask=content`. Never send `visibility` or `space` on update.
- Lists are paginated (`pageSize`, `pageToken`).
- Default visibility is `SPACE` (space members). The user may choose `PRIVATE`, `PROTECTED` or `PUBLIC`.
- `SPACE` visibility requires the memo to be in a space, so require a space before syncing.
- Tell the user that space members can read their ratings and notes.
- The HTTP client must use TLS verification, a 10s timeout, and reject redirects to other hosts than the chosen server.
- Cap response bodies (5 MB). Never treat a non-2xx response or timeout as a deletion.

## 9. Memo format

### 9.1 Book memo
```markdown
## {title}
{authors} · {year}

**ISBN:** {isbn}
**Owned:** {Yes|No}
**Status:** {status}
**Rating:** {stars}
**Started:** {yyyy-mm-dd}
**Finished:** {yyyy-mm-dd}

![cover]({cover_url})

### Notes
{notes}

#book #{status} #owned
```
Omit empty fields. Add `#owned` only when owned.

Parsing (must survive hand editing):
- Read: title, authors, year, ISBN, owned, status, rating, dates, notes.
- Accept any field order, extra spaces and any letter case. Rating may be stars or a number 1 to 5.
- Notes run from `### Notes` to the final tag line.
- When writing, change only the affected lines. Keep the user's extra text and tags.
- A removed optional field clears it. A missing Status or Owned line keeps the current value.
- If the status or owned line and its tag disagree, the one that changed since last sync wins.
- Invalid values or a missing title: do not overwrite either side. Flag the book and show what to fix.

### 9.2 Want-to-read list memo
- Title line is always `## Want to Read`.
- Metadata line is always `_Updated {yyyy-mm-dd} · {count} books_`.
- One bullet per book, sorted by author surname then title:
  `- **{title}** — {authors} ({year}) · ISBN {isbn}`
  Omit `({year})` and `· ISBN {isbn}` when missing.
- Final tag line: `#want-to-read #list`.
- Footer line before the tags: `_Generated by Book Tracker — edits may be overwritten_`.
- Parsing this memo is not needed for sync; the app regenerates it and overwrites Memos on drift.

### 9.3 Rendering
- **Never** render raw memo content with `template.HTML`.
- Notes are stored as Markdown. Display as escaped plain text unless a sanitizer allowlist (e.g. goldmark + bluemonday) has been approved per §14. If rendered, allow only safe tags and `http(s)` links; strip scripts, events, and `javascript:` URLs.

## 10. Data and sync
Tables:
- `users`: `memos_user`, `token_encrypted` (nonce ‖ ciphertext ‖ tag), `token_name`, `app_created_token`, `space`, `visibility`, `tz`, `want_list_enabled`
- `sessions`: `id_hash` (SHA-256 hex), `user_id`, `expires_at`, `created_at`
- `books`: `user_id`, `isbn`, `title`, `authors`, `year`, `cover_url`, `owned`, `status`, `previous_status`, `rating`, `started_on`, `finished_on`, `notes`, `memo_id`, `memo_name`, `goodreads_id`, `synced_content`, `synced_at`, `sync_state`
- `list_memos`: `user_id`, `list_name` (e.g. `want-to-read`), `memo_id`, `memo_name`, `synced_content`, `synced_at`, `sync_state`
- `conflicts`: `user_id`, `entity` (`book`|`list_memo`), `entity_id`, `field`, `local_value`, `remote_value`, `detected_at`
- `imports`: `user_id`, `total`, `done`, `failed`, `state`

Two-way sync:
1. Save to SQLite first, then sync.
2. Pull when a book is opened, on "Sync now", and every 5 minutes for connected users. Pull before every push.
3. Merge field by field against `synced_content`, using three parsed snapshots: `base` (from `synced_content`), `local`, `remote`. If one side changed, take it. If both changed differently, store both in `conflicts` and let the user choose per field. A missing optional field in `remote` while present in `base` means "removed in Memos", not "unchanged".
4. A pull never triggers a push unless the app also has its own changes.
5. Memo deleted in Memos: mark the book unlinked and ask whether to recreate or remove it. Never delete automatically. **Never treat an API error or timeout as a deletion.**
6. Update content only, so visibility and space changes made in Memos are kept.
7. Generate `memo_id` (32 hex characters) before the first create, send it as the `memoId` query parameter, and check for it before retrying. If Memos fails, mark `pending` and offer Retry.

Want-list memo sync:
- The list memo is app-owned. On regeneration, compute the new content, compare to `synced_content`; push only if it differs.
- If `GET /api/memos/{id}` returns 404, recreate the memo (derived content, no user data lost).
- Debounce regeneration: multiple to-read changes within 2 s produce one update.
- Conflicts with the list memo are not surfaced; the app wins. Document in the UI.

Other rules:
- Changing the selected space affects new books only. Say so in the UI.
- On 403 (removed from space) or 413 (memo too long), keep the data and explain the fix.
- Changing `SECRET_KEY` makes stored tokens undecryptable: clear `token_encrypted`, mark the user disconnected, redirect to login, and keep books.
- **Every database query must include `user_id` in the predicate.** There is no row-level security in SQLite; isolation is enforced in code and verified by tests. Return 404, not 403, for another user's resource.
- SQLite file and WAL must be `0600`; `DATA_DIR` `0700`. Backups contain encrypted tokens and plaintext notes: treat as sensitive.

## 11. Security

### 11.1 Cryptography
- Derive separate keys from `SECRET_KEY` with HKDF-SHA256 (`crypto/hkdf`), using distinct `info` strings: `"session-v1"` and `"token-v1"`. Never use the raw env value as an AES key.
- Encrypt tokens with AES-256-GCM. Use a fresh random 12-byte nonce per encryption; store `nonce ‖ ciphertext ‖ tag`. Bind the ciphertext to the user with AAD (`user_id`).
- Session cookie holds a 32-byte random token (base64url). The database stores only `sha256(token)`. Compare in constant time where relevant.

### 11.2 Authentication and sessions
- Rate-limit login: **5 failed attempts per username per 15 minutes**, plus a global backstop of 60 requests/minute per auth endpoint. Return 429 with `Retry-After`. Use an in-memory sliding window keyed by lowercased username; clear on success. Responses must not reveal whether the username exists.
- Session cookie: `HttpOnly`, `Secure`, `SameSite=Lax`, `Path=/`. Use a `__Host-` prefix when `COOKIE_SECURE=true`.
- Rotate the session ID on login and privilege change. Delete the row on logout. Enforce a 30-day sliding expiry and a 90-day absolute cap.
- "Disconnect Memos" revokes the token via `DELETE` and clears `token_encrypted` even if revocation fails.
- Do not implement account lockout (rate limiting is sufficient); do not store passwords anywhere.

### 11.3 CSRF
- Use Go 1.25 `http.CrossOriginProtection` on all state-changing routes. It rejects cross-site browser requests using `Sec-Fetch-Site` and `Origin`.
- For clients that send neither header, fall back to a per-session random token in a hidden `_token` field or `X-CSRF-Token` header. Validate in constant time.
- HTMX requests must include the token (e.g. `hx-headers` on `<body>`).
- Login, logout, disconnect, book mutations, list regeneration, imports, and CSV upload are all protected.

### 11.4 XSS and output encoding
- Use `html/template` for all HTML. Never `text/template`. Let auto-escaping do its job; do not use `template.HTML` on user data.
- Markdown notes: display escaped plain text until a sanitizer is approved. If rendering, use a robust sanitizer (e.g. `github.com/microcosm-cc/bluemonday`) with a strict allowlist. Strip scripts, event attributes, `javascript:`/`data:` URLs, and dangerous tags.
- CSV preview, want-list search results, and any reflected input must be escaped.
- Error pages must not echo user input or internal errors.

### 11.5 SSRF and outbound requests
- Only fetch from the allowlisted hosts in §7. Validate URL components before building requests; never accept a user-supplied URL.
- Use a custom `net.Dialer.Control` (or equivalent) to reject loopback, link-local, private, and reserved IPs at connect time. Re-check on every redirect. This also catches DNS rebinding.
- Set connect/total timeouts and response-size caps on every outbound client.

### 11.6 Data isolation
- Every query takes `userID` and filters by it. The `store` package exposes only user-scoped methods; do not expose raw `*sql.DB` to handlers.
- Test with two users: user A cannot read, update, or delete user B's books, sessions, list memos, conflicts, or imports even with a crafted ID.
- `sessions` lookup is by `sha256(token)` then user; never trust a user ID from the cookie.

### 11.7 Input limits and uploads
- Apply `http.MaxBytesReader` to all POST bodies: 1 MB for forms, 10 MB for CSV upload.
- Limit text fields (title 500 bytes, authors 1 KB, notes 100 KB, ISBN 20 bytes). Reject oversized input before calling Memos.
- Reject multipart uploads that are not CSV by content type and extension. Do not write uploaded files to disk; parse in memory with a row cap.
- No directory listings. Serve embedded files through a handler that rejects directory paths.

### 11.8 HTTP headers and server hardening
- Set on every response: `X-Content-Type-Options: nosniff`, `Referrer-Policy: strict-origin-when-cross-origin`, `Permissions-Policy: camera=(self), microphone=(), geolocation=()`.
- CSP: `default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'self'`. Disable HTMX eval (`htmx.config.allowEval = false`). Adjust `style-src` only if fragment styles require it.
- `Cache-Control: no-store` on authenticated pages; hashed static assets may be cached.
- `http.Server` timeouts: `ReadHeaderTimeout: 5s`, `ReadTimeout: 30s`, `WriteTimeout: 30s`, `IdleTimeout: 120s`, `MaxHeaderBytes: 1<<20`.
- If TLS terminates in the app, set `MinVersion: tls.VersionTLS12` and optionally HSTS.
- `/healthz` returns 200/503 with no internal details.

### 11.9 Logging and secrets
- Never log passwords, tokens, cookies, note contents, memo content, CSV rows, or full upstream response bodies.
- Use structured `slog`; log user ID and event, not secrets.
- Do not log request bodies on auth or sync endpoints.
- `SECRET_KEY`, `GOOGLE_BOOKS_KEY`, and `.env` never appear in logs, errors, or the browser.

### 11.10 Dependencies and supply chain
- Pin Go dependencies in `go.mod`/`go.sum`. Pin Docker images by **digest**, not just tag.
- Run `govulncheck ./...` before calling a phase done.
- Before adding a dependency, check maintenance status, license, and known CVEs. Ask first per §14.
- `@zxing/browser` is embedded from a pinned version; no CDN.

### 11.11 Docker runtime hardening
- Distroless non-root final image (`gcr.io/distroless/static-debian12:nonroot`), `USER 65532`, no shell.
- `--read-only` root filesystem with `--tmpfs /tmp`; only the `./data` volume is writable and owned by 65532.
- Drop all Linux capabilities (`--cap-drop=ALL`) and set `--security-opt=no-new-privileges`.
- No secrets in build args, `ENV`, or image layers. Use BuildKit secret mounts if needed. `.dockerignore` excludes `.env`, `.git`, `data/`, and credential files.
- `-healthcheck` exits 0/1 within 3s with no sensitive output.

## 12. Docker
- Multi-stage build, `CGO_ENABLED=0`, distroless non-root final image.
- No shell in the image; the binary provides `-healthcheck`.
- `./data` volume must be writable by UID 65532. Document `chown -R 65532:65532 ./data`.
- `memos` service sits behind the `with-memos` profile, pinned to 26.11.3 by digest.
- Compose sets `read_only: true`, `tmpfs: /tmp`, `cap_drop: [ALL]`, `security_opt: [no-new-privileges:true]`.
- README covers both setups, HTTPS via Caddy/Tailscale, and backups (including the sensitivity of `data/`).

## 13. Testing
- Table tests: ISBN checks, memo formatting, want-list formatting against `testdata/` golden files, date rules, CSV mapping, stats, **three-way merge (base/local/remote) including missing-field = removed**.
- Parse → format → parse idempotence for every fixture, including hand-edited and broken memos.
- Fake Memos and Open Library with `httptest`. No live calls. Fault injection: 409 on duplicate `memoId`, 429 with `Retry-After`, 403 removed-from-space, 413 oversized memo, 404 on list memo, timeout (must not be treated as deletion).
- Security tests:
  - CSRF: state-changing POST without token/headers → 403; with token → succeeds.
  - XSS: notes containing `<script>`, `javascript:` links, event attributes render escaped or are stripped.
  - User isolation: A cannot read/update/delete B's book, session, list memo, or import by ID.
  - SSRF: outbound client refuses `127.0.0.1`, `169.254.169.254`, and non-allowlisted hosts.
  - Rate limit: 6th failed login for a username → 429; global backstop triggers.
  - Session fixation: session ID changes after login.
  - Token decrypt failure: clears token, redirects to login, books retained.
  - CSV export: formula injection is neutralized.
  - Upload: oversized CSV rejected; non-CSV rejected.
- Want-list tests: search by ISBN, check-mode states, owned badge, hide-owned filter, debounce merges multiple changes into one push, deleted list memo is recreated.
- Cover: login, token revocation, sync failure, edit conflict, resumed imports, time-zone stats.

## 14. Agent rules
- Build one phase at a time (sub-phases included). Run `go test ./...`, `go vet ./...`, `gofmt -l .`, and `govulncheck ./...` before calling a phase done.
- Ask before adding a dependency, changing the schema destructively, or changing the stack. For dependencies, check maintenance, license, and CVEs.
- Never commit secrets. Never test against a real Memos instance without permission.
- Do not guess API fields. Check the docs.
- Never log secrets, tokens, note contents, or request bodies on auth/sync routes.
- Never use `text/template` for HTML. Never use `template.HTML` on unsanitized user data.
- Every new query must be user-scoped and covered by an isolation test.
- Follow §17 for all Git operations.

## 15. Phases

Each phase is done only when its acceptance criteria pass, security tests are green, and `govulncheck` is clean.

### Phase 0 — Foundation
- **0.1** Repo scaffold, `go.mod` pinning Go 1.25+, directory layout, `embed` wiring
- **0.2** Config package: env parsing, validation (`SECRET_KEY` ≥ 32 bytes, URL checks), startup logging
- **0.3** Store package: schema DDL, migration runner, user-scoped query wrapper, file permissions (`0600`/`0700`)
- **0.4** HTTP server: middleware chain (recover, logging, headers, CSP, timeouts), `/healthz`, `-healthcheck` flag
- **0.5** Docker: multi-stage Dockerfile (distroless, nonroot, `CGO_ENABLED=0`), compose with `with-memos` profile, `.dockerignore`, README stub
- **0.6** Test harness: `httptest` fake Memos, fake Open Library, `testdata/` fixtures (Goodreads sample, broken memo, XSS payload, want-list golden)

### Phase 1 — Crypto and auth core
- **1.1** Key derivation (HKDF), AES-256-GCM with AAD, session token generation + SHA-256 hashing
- **1.2** Session store: create, lookup by hash, rotate, sliding + absolute expiry, delete
- **1.3** Password sign-in: call Memos signin, create PAT named `Book Tracker`, encrypt, store; never log password
- **1.4** Token sign-in: validate PAT against `/api/auth/me`, store encrypted
- **1.5** Cookie management: `__Host-` prefix when secure, flags, plain-HTTP banner
- **1.6** CSRF: `http.CrossOriginProtection` + fallback token, HTMX header wiring
- **1.7** Rate limiting: per-username sliding window + global backstop, 429 with `Retry-After`
- **1.8** Logout (session only) and Disconnect Memos (revoke token, clear locally even on failure)
- **1.9** Token decrypt failure handling: clear token, redirect to login, keep books

### Phase 2 — Spaces and onboarding
- **2.1** List user's spaces via Memos API
- **2.2** Select space, persist on `users.space`
- **2.3** Create space flow (suggest "Books"; reuse if it exists)
- **2.4** Visibility picker (`SPACE`/`PRIVATE`/`PROTECTED`/`PUBLIC`) with member-read warning
- **2.5** First-run onboarding: login → space → visibility → add first book
- **2.6** Edit space title/description (admin only)
- **2.7** Members view: list, invite, remove, role change; admin-only UI; 403 handling

### Phase 3 — Book lookup
- **3.1** ISBN validation: ISBN-10/13 checksums, EAN-13 978/979 check
- **3.2** Open Library client: search, ISBN, cover; SSRF guard, allowlist, timeouts, body caps
- **3.3** Google Books fallback: only when OL misses or errors; key never logged
- **3.4** Cover cache: `DATA_DIR/covers/{sha256}.jpg`, `/covers/{hash}` handler, placeholder
- **3.5** Search UI: query → results → confirm match
- **3.6** Manual entry form
- **3.7** Duplicate detection: same ISBN or same title + author; warn, allow

### Phase 4 — Memo format and local book store
- **4.1** Memo formatter (omit empty, `#owned` conditional)
- **4.2** Memo parser: field order/space/case tolerance, star or numeric rating, notes boundary, tag/line disagreement
- **4.3** Invalid/missing title handling: flag, never overwrite
- **4.4** `books` table CRUD, user-scoped, `previous_status` tracking
- **4.5** Local save → sync queue entry

### Phase 5 — Memos sync engine
- **5.1** Memos API client: auth header, TLS, 10s timeout, redirect policy, body cap
- **5.2** Create memo with `memoId` query param + pre-retry lookup
- **5.3** Push: content-only, `updateMask=content`
- **5.4** Pull: on book open, "Sync now", 5-min scheduler (one goroutine, jitter)
- **5.5** Three-way merge: base/local/remote, missing = removed, field-by-field
- **5.6** `conflicts` table + per-field resolution UI
- **5.7** Deleted memo handling: unlink, ask recreate/remove; never auto-delete
- **5.8** Error handling: 403, 413, timeout ≠ deletion, `pending` state + Retry
- **5.9** Space-changed affects new books only (UI notice)

### Phase 6 — Library views and tracking
- **6.1** Library list: status filter, search
- **6.2** Book detail page
- **6.3** Status changes: prefill today on change, finish ≥ start
- **6.4** Rating (1–5), notes (raw Markdown, sanitizer-gated render)
- **6.5** Dates: editable, validation
- **6.6** Owned toggle (own field)
- **6.7** Read toggle: status→`finished`, prefill finish, restore previous on off
- **6.8** Tabs: All, Owned, Read; combinable filters
- **6.9** Remove book: ask about memo, default keep
- **6.10** CSV export: formula-injection neutralization

### Phase 7 — Want to Read list
- **7.1** `/want` page: compact, mobile-first, no covers in list, ISBN prominent
- **7.2** Search/filter within want list (title/author/ISBN)
- **7.3** Sort: author surname, title, date added
- **7.4** Quick actions: mark owned, mark reading, remove
- **7.5** "Check ISBN" mode: scan or type → on list / in library / not found
- **7.6** One-tap add from check mode
- **7.7** `list_memos` table, generation logic, debounced regen on to-read changes, content-only updates, recreate on 404
- **7.8** Want-list memo formatter + golden fixtures
- **7.9** Settings toggle for want-list memo (on by default) + space-visibility warning
- **7.10** README note: `#book #to-read` tag filtering in Memos returns the same set

### Phase 8 — Barcode scanning
- **8.1** `@zxing/browser` embedded, scanner UI
- **8.2** Camera permission handling, fallback to ISBN field
- **8.3** HTTPS-only notice; localhost exception
- **8.4** Continuous scan mode (shelf adding)
- **8.5** Scan-to-check integration with `/want`

### Phase 9 — Goodreads import
- **9.1** CSV upload: 10 MB / 50k rows cap, content-type check, in-memory parse
- **9.2** Column mapping: ISBN13→ISBN, rating 0=none, Date Read→finished, review→notes, shelves→status
- **9.3** `="..."` stripping; custom-shelf prompt
- **9.4** Owned Copies > 0 → owned
- **9.5** Preview: counts, duplicates, errors; all escaped
- **9.6** Duplicate detection: Goodreads Book Id, title+author, ISBN
- **9.7** Resumable queue: 1 create/2s, `Retry-After`, backoff, progress, Retry
- **9.8** Prompt before creating memos; warn space visibility

### Phase 10 — Reading stats
- **10.1** Per-year and per-month finished counts
- **10.2** Status counts
- **10.3** Average rating, average days to finish
- **10.4** Skip books missing dates
- **10.5** CSS bar charts
- **10.6** Time-zone-aware bucketing (`users.tz`)

### Phase 11 — Hardening and docs
- **11.1** Full security test suite (§13)
- **11.2** Accessibility pass (labels, focus, contrast)
- **11.3** README: both setups, HTTPS (Caddy/Tailscale), backups, `data/` sensitivity
- **11.4** `docs/` for want-list memo behavior and tag filtering
- **11.5** Final `govulncheck`, `go vet`, `gofmt`

## 16. Out of scope (for now)
Page progress, other import sources, importing hand-written memos as new books, native mobile apps, space deletion, space member management.

## 17. Git autonomy
The workspace is linked to a Gitea repository. The agent may manage Git autonomously in this repository.

### Permitted
- Inspect: `git status`, `git diff`, `git log`, `git branch`
- Stage and commit: `git add`, `git commit`
- Synchronize: `git fetch`, `git pull --ff-only`, `git push`
- Branch: `git branch`, `git switch`, `git merge` (fast-forward when possible)
- Remote tracking: `git remote -v`, `git branch -vv`

### Workflow
Before a task:
1. `git status` — confirm clean, or note pre-existing changes
2. `git branch --show-current` — confirm the branch
3. `git remote -v` — confirm `origin`

After a task:
1. `git diff` — review all changes
2. `git add <files>` — stage only relevant changes; preserve unrelated user changes
3. `git commit -m "<descriptive message>"` — one logical change per commit
4. `git fetch origin`
5. `git pull --ff-only` — if this fails, stop and report
6. `git push origin <branch>`
7. Verify: `git status` shows up to date

### Never
- `git push --force` or `--force-with-lease`
- `git reset --hard`
- `git clean` (any form)
- `git branch -D` on remote branches
- Overwrite another contributor's changes
- Commit secrets, `.env`, tokens, or credentials
- Auto-resolve conflicts by discarding either side
- Create a new remote or clone another copy

### On failure
- Divergent history or merge conflict: stop, report the branch, the conflicting files, and the conflicting hunks. Do not attempt resolution.
- Push rejected: stop, report. Do not force.
- Unrelated dirty files present: preserve them, stage only task files.

### Report
- Files changed (paths)
- Commit hash and message
- Current branch
- Sync status (`origin/<branch>` up to date or behind/ahead by N)
- Any unresolved conflicts or skipped operations