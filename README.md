# Memos Book Club

Self-hosted book tracking that keeps each book as a memo in [Memos](https://github.com/usememos/memos).

## Screenshots

### Library grid

| Paper | Dark |
| --- | --- |
| ![Library grid, paper theme](docs/screenshots/library-grid-paper.png) | ![Library grid, dark theme](docs/screenshots/library-grid-dark.png) |

### Library list

| Paper | Dark |
| --- | --- |
| ![Library list, paper theme](docs/screenshots/library-list-paper.png) | ![Library list, dark theme](docs/screenshots/library-list-dark.png) |

### Book page

| Paper | Dark |
| --- | --- |
| ![Book page, paper theme](docs/screenshots/book-paper.png) | ![Book page, dark theme](docs/screenshots/book-dark.png) |

### Add a book

| Paper | Dark |
| --- | --- |
| ![Add a book, paper theme](docs/screenshots/add-paper.png) | ![Add a book, dark theme](docs/screenshots/add-dark.png) |

### Stats

| Paper | Dark |
| --- | --- |
| ![Stats, paper theme](docs/screenshots/stats-paper.png) | ![Stats, dark theme](docs/screenshots/stats-dark.png) |

### Settings

| Paper | Dark |
| --- | --- |
| ![Settings, paper theme](docs/screenshots/settings-paper.png) | ![Settings, dark theme](docs/screenshots/settings-dark.png) |

## About this project

This is more of a passion project than anything else. It was made with AI, so check the code yourself
before trusting it with anything important.

> **No support.** This is a personal project, shared as is. There is no support, no warranty and no
> promise of updates or bug fixes. Issues and pull requests may go unanswered. Use it at your own risk
> and keep backups. It is unofficial and not affiliated with the Memos project.

## What it does

- **Add books** by ISBN or title search, by hand, or by scanning the barcode (one at a time or a whole shelf)
- **Check before you buy:** scan or search a book to see whether it is already on your lists
- **Track reading** with status, rating, start and finish dates, an owned flag and notes
- **Browse** your library as a grid or list, with tabs, search and sorting, plus a "Want to Read" list
- **Sync both ways** with Memos. If the same field changed in both places, you choose which to keep
- **Import** a Goodreads export, and **export** your library as CSV
- **Book pages** show the cover, a synopsis (in English where available) and an English title where it differs
- **See stats:** books finished per month and year, average rating and average days to finish
- Light, dark and paper themes

## Requirements

- Docker with Docker Compose
- Memos with Spaces. This app was written against Memos 26.11.3; 0.x releases will not work
- HTTPS for the camera scanner (`localhost` also works)

## Install

**Before signing in, [make a separate Memos account](#make-a-separate-memos-account-first).**

```sh
git clone https://github.com/Jorulung/Memos-Book-Club.git memos-book-club
cd memos-book-club
cp .env.example .env
```

Then choose where Memos runs, by editing `.env`:

- **You already run Memos:** enter its address when you sign in. It must be reachable from the app's
  container, where `localhost` is the container itself. `MEMOS_URL` pre-fills the field.
- **You want Memos started too:** remove the `#` from `COMPOSE_PROFILES=with-memos` and keep
  `MEMOS_URL=http://memos:5230`.

Start it:

```sh
docker compose up -d --build
```

The app is on port 8080 and the bundled Memos on port 5230. If you started a new Memos, open it and
register your admin account right away, before anyone else can.

**Use HTTPS.** Put the app behind a reverse proxy such as Caddy, or use Tailscale. Plain HTTP works,
but sends your password unencrypted. Set `COOKIE_SECURE=true` to require HTTPS.

Do not expose it to the internet unless you need to. Unless you set `ALLOWED_MEMOS_URLS`, anyone who
can reach the app can sign in with any Memos server, and make the app connect to addresses on your
network.

**Upgrading:** back up the data volume, then set `MEMOS_URL` to the server you used before (the old
bundled default was `http://memos:5230`) before the first start, so accounts and books carry over.

## Install with Portainer

**Before signing in, [make a separate Memos account](#make-a-separate-memos-account-first).**

This uses the published image, so there is nothing to build.

1. In Portainer, choose **Stacks**, then **Add stack**, then **Web editor**.
2. Paste in the contents of [`portainer-compose.yml`](portainer-compose.yml).
3. No environment variables are required. If you already set `SECRET_KEY`, keep it.
4. Deploy the stack. Memos is on port 5230: open it first and register your admin account.
5. Open Book Club on port 8080.

The stack includes Memos. If you already run it, delete the `memos` service and the `memos-data` volume
from the file and enter your server's address when you sign in. To update, use **Update the stack** with image re-pulling turned on.

## Make a separate Memos account first

**Create a new Memos account just for Book Club and sign in with that, not your main account.**

The app holds an access token that can do anything that account can do, including reading and deleting
its memos. A separate account limits the damage if something goes wrong. Do not use an admin account.

To see the books from your main account:

1. Sign in to Book Club with the new account and create a space (for example "Books").
2. In Memos, signed in as the new account, open Settings, then Spaces, and invite your main account.
3. Sign in to Memos with your main account and accept the invitation.
4. Keep the visibility at `SPACE`, the default. With `PRIVATE`, your main account cannot see the books.

Edit book memos from the app, or in Memos while signed in as the Book Club account. The app only
imports memos written by the account it is signed in with.

## First run

1. Open the app and sign in with the Book Club account. If you use SSO, or password sign-in is turned
   off, create a personal access token in Memos and paste it instead.
2. Pick or create a space.
3. Choose who can see the book memos.
4. Add a book, or import your Goodreads library.

## Import from Goodreads

Export your library from Goodreads as CSV, then choose **Import CSV** at the bottom of the Library page.
Files must be under 10 MB. Books you already have are skipped. Each new book gets a memo, which space
members may see. Memos are created slowly to respect rate limits, so a large import takes a while.

The same page accepts a CSV exported from this app.

## Removing books

Press **Remove** on a book in the library or Want list, or **Remove book** at the bottom of its page.
The memo stays in Memos unless you tick **Also delete the memo**. A memo you keep is not imported again.

## Settings

Set these in `.env`.

| Name | Required | What it does |
| --- | --- | --- |
| `MEMOS_URL` | no | Pre-fills the server field. Required once when upgrading, to keep existing accounts |
| `ALLOWED_MEMOS_URLS` | no | Comma-separated servers people may sign in to. Empty allows any |
| `SECRET_KEY` | no | At least 32 characters. Empty: one is created in the data volume. Keep yours if you have one |
| `COMPOSE_PROFILES` | no | `with-memos` also starts Memos |
| `COOKIE_SECURE` | no | Empty: detected from each request. `true` requires HTTPS |
| `TRUSTED_PROXY_CIDRS` | no | Your reverse proxy's address, so the app can tell that visitors use HTTPS |
| `GOOGLE_BOOKS_KEY` | no | API key for Google Books (fallback search and synopses) |

### In the app

The **Settings** page has:

- Theme
- The "Want to Read" memo. The app owns this memo and overwrites edits made to it in Memos
- Who can see new book memos. Existing memos keep their setting
- Live updates from Memos, and how often to check in the background
- Your own Google Books API key

## Privacy

Book searches are sent to [Open Library](https://openlibrary.org), with Google Books as a fallback.
Opening a book page may send its title and author or ISBN to both, to fetch a synopsis.
Covers come from Open Library and the Internet Archive. Barcode images are decoded in your browser and
are not uploaded. Book memos include your notes, so anyone who can see the memo can read them.

## Backups and updates

The `bookclub-data` volume holds encrypted Memos tokens, your library and your notes in plain text.
Keep backups private: unless you set `SECRET_KEY`, the backup holds `secret.key`, which unlocks the stored
tokens. If you set it, keep a copy. If the key changes, everyone has to sign in again.

To back it up, stop the app and run:

```sh
docker run --rm -v bookclub-data:/data:ro -v "$PWD":/backup alpine \
  tar czf /backup/bookclub-data.tar.gz -C /data .
```

To update, back up first, then:

```sh
git pull
docker compose up -d --build
```

## Run without Docker

Needs Go 1.25 or newer.

```sh
MEMOS_URL=http://localhost:5230 DATA_DIR=./data COOKIE_SECURE=false \
  go run ./cmd/memos-book-club
```

On first start a secret key is created in `./data/secret.key`. Keep that folder private and backed up.

## Third-party code

Barcode scanning uses [`@zxing/browser`](https://github.com/zxing-js/browser) 0.2.1 (MIT) and
[`@zxing/library`](https://github.com/zxing-js/library) (Apache 2.0), bundled in `web/static/vendor/`
with their licences.

## License

See [LICENSE](LICENSE).