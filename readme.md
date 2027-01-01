[(en-US)](./readme.md) | [(ko-KR)](./readme-ko.md)

# openVectorWiki
[![Go 1.27+](https://img.shields.io/badge/go-%3E%3D1.27-blue.svg)](https://go.dev/)
[![LICENSE](https://img.shields.io/badge/license-BSD%203--Clause-lightgrey.svg)](./LICENSE)

openVectorWiki is a Go-based wiki engine built on [openNAMU](https://github.com/openNAMU/openNAMU). It supports Qdrant-based hybrid search (vector + BM25), along with MCP, Google sign-in and OpenID Connect (OIDC) sign-in.

## Changes in this fork

This fork adds features for a game wiki on top of the [openNAMU](https://github.com/openNAMU/openNAMU) `beta` branch (v4.24.1.2).

### Added

Google sign-in, OIDC sign-in, hybrid search and MCP are off by default. Configure them at `/setting/external`.

- **Google sign-in and registration:** Visitors register by choosing a nickname after Google authentication. Email addresses are not collected. The callback URL to register with Google is `https://<wiki address>/login/google/callback`.
- **OpenID Connect (OIDC) sign-in and registration:** Connects a standard OIDC provider such as Keycloak or Auth0. Enter the login button name, issuer URL, client ID, client secret and redirect URI. The callback URL to register with the provider is `https://<wiki address>/login/oidc/callback`. The provider must support discovery and the userinfo endpoint. Email addresses are not collected. Changing the issuer URL disconnects accounts linked through the previous one.
- **Qdrant hybrid search:** Full-text searches look up meaning (vectors) and keywords (BM25) together and merge the results. The default search page lists title matches first, followed by these results. Documents are split into chunks, not summarized. Requires Qdrant 1.17 or later and an OpenAI-compatible embedding API. Title search works as in the original.
- **Image search:** When the embedding model accepts images, uploaded JPEG, PNG and GIF files are indexed too. Search results show matching images, and opening an image shows its document and similar images.
- **Graph search:** Documents and categories are shown as connected nodes. Add any word as a node and the closest documents gather around it, larger when they match better.
- **Cloudflare R2 file storage:** Uploaded files can be kept in an R2 bucket instead of the database. See [File storage](#file-storage).
- **MCP server:** AI tools can search, read, create, edit and delete documents and upload images at `/api/mcp`. Connect by signing in to the wiki (OAuth) or with a bot key. The default limit is 60 requests per minute per user, of which 10 may create or edit. Owners and administrators are not limited. Creating and editing require the `api_edit` permission.
- **New default skin `gamewiki`:** Supports desktop and mobile, in light and dark modes. The original `ringo` skin can be selected in the main settings.

When hybrid search is on, the contents of all documents, including those with restricted access, and visitors' search terms are sent to the embedding server. Search results are filtered by read permission.

### Fixed

- **Passwords:** New passwords are stored with bcrypt. Existing accounts are converted at their next login, after which they can no longer log in on the original openNAMU.
- **SQLite:** Fixed `database is locked` errors under concurrent requests.
- **Editor:** Fixed the Monaco editor failing to load its language files.
- **Registration approval:** Names are checked again on approval so that an existing account cannot be overwritten.

## Getting Started

Versions after v0.1.16 are published only as a [Docker image](#docker). Binaries up to v0.1.16 are on the [Releases page](https://github.com/escon1004/openVectorWiki/releases); for a newer binary, run `go build` in the source folder.

| Operating system | Binary |
| --- | --- |
| Linux amd64 | main.amd64.bin |
| Linux arm64 | main.arm64.bin |
| Windows amd64 | main.amd64.exe |
| Windows arm64 | main.arm64.exe |
| macOS arm64 | main.mac.arm64.bin |

### Linux

```bash
./main.amd64.bin
```

### Docker

The image publishes `linux/amd64` and `linux/arm64` builds. The `latest` tag follows stable releases; use a version tag to pin a release.

```sh
docker run -d --name openvectorwiki --restart unless-stopped \
  -p 3000:3000 \
  -v openvectorwiki-data:/data \
  ghcr.io/escon1004/openvectorwiki:latest
```

The `/data` volume stores the database, `data/set.json`, uploaded files, and other runtime data. Keep it when replacing the container with a newer image. The image runs as UID/GID `10001`; named Docker volumes are ready to use, while a bind-mounted directory must be writable by that ID. Container upgrades should use a new image rather than enabling the in-place binary updater.

#### With Qdrant

[docker-compose.yml](./docker-compose.yml) runs the wiki together with Qdrant for hybrid search.

```sh
curl -O https://raw.githubusercontent.com/escon1004/openVectorWiki/beta/docker-compose.yml
docker compose up -d
```

Open `http://localhost:3000` and register first; the first account becomes the owner. Then enable Qdrant search at `/setting/external`, set the Qdrant URL to `http://qdrant:6333`, and enter the URL, model and API key of your embedding API. Qdrant is reachable only from the wiki and is not exposed to the host.

To update, run `docker compose pull` and then `docker compose up -d`. `docker compose down -v` deletes all wiki data.

#### Add-ons

Add-ons run in a container separate from the wiki. Put `ADDON_KEY=<a long random value>` in `.env` next to the `docker-compose.yml` above and run:

```sh
docker compose --profile addon up -d
```

The owner enters an add-on's Git URL at `/setting/addon` to install it. Updating, restarting, settings, turning off and deleting are on the same page. Add-ons never receive wiki login data, but they run code inside the container, so install only add-ons you trust.

An add-on repository needs an `addon.json` at its top level. See [openVectorWiki-steam](https://github.com/escon1004/openVectorWiki-steam).

### Alpine Linux

The prebuilt Linux binaries require glibc-compatible runtime libraries. Alpine Linux uses musl libc, so additional compatibility packages are required.

For SQLite:

```sh
apk add --no-cache gcompat
```

For To use PostgreSQL, set `db_type` to `postgres` and put the connection details in `data/postgres.json`. When the database does not exist the server creates it on startup, so the role needs `CREATEDB`.

```json
{"db_type":"postgres","db":"openNAMU"}
```

```json
{"host":"127.0.0.1","port":"5432","user":"opennamu","password":"password","sslmode":"disable"}
```

SQLite/MySQL syntax such as `?` placeholders, `limit ?, ?`, `collate nocase` and `id + 0` is translated automatically for PostgreSQL. Case-insensitive comparisons use a non-deterministic ICU collation (`opennamu_ci`), so PostgreSQL 12 or newer is required. Automatic backup (`back_up`) only works for local file databases.

Turso:

```sh
apk add --no-cache gcompat libgcc
```

After installing the required packages, run the standard Linux binary normally.

These instructions were verified on Alpine Linux 3.19 (amd64). Other Alpine versions and arm64 have not yet been verified.

### Windows

```powershell
.\main.amd64.exe
```

The default port is `3000`. It can be changed with the first argument.

```bash
./main.amd64.bin 3000
```

Add `--localhost` when the server should only be accessible from the same computer.

```bash
./main.amd64.bin --localhost
./main.amd64.bin 3000 --localhost
```

If the server cannot start normally, run the emergency tool mode.

```bash
./main.amd64.bin em
```

## For developers

Use this section when modifying the source code or building the project yourself.

### Clone

You can clone this repository by entering the following command at the terminal or command prompt:

- `git clone -b beta https://github.com/escon1004/openVectorWiki.git`

### Build and test

Go 1.27 or later is required to build from source.

```bash
./linux.sh linux_amd64
```

On Windows, use the following commands:

```powershell
.\windows.ps1 windows_amd64
```

You can also build the server directly:

```bash
go build -o main .
./main
```

Run the following checks before submitting changes:

```bash
go test ./...
go vet ./...
```

### Skin SCSS (optional)

If a skin has `.scss` (or `.sass`) next to the CSS path and no `.css` file exists, the server compiles it with a pure-Go Sass compiler at startup and when the source or an import changes.

- `@use`/`@import` is restricted to the skin's own directory.
- An existing `.css` file takes precedence.
- Skins using `.cache_vN` should bump the version when SCSS changes.
- Built-in skins embedded in the binary ship compiled CSS and are not targeted by this feature.

### Publishing a release (maintainers)

Set `r_ver` in `version.json` and push a tag with the same name, such as `v0.1.0`. The workflow does not run the tests, so run them before tagging. It publishes a multi-platform image to `ghcr.io/escon1004/openvectorwiki`. `latest` is only moved by tags without a prerelease suffix.

## Database configuration

The default database configuration is stored in `data/set.json`.

```json
{"db_type":"sqlite","db":"data"}
```

With this setting, SQLite uses `data.db` in the working directory. If no configuration exists, SQLite `data.db` is used by default.

To use MySQL, set `data/set.json` as follows and put the connection details in `data/mysql.json`.

```json
{"db_type":"mysql","db":"openNAMU"}
```

```json
{"user":"username","password":"password","host":"127.0.0.1","port":"3306"}
```

To use the Turso engine (local file), set `db_type` to `turso`. The file name is interpreted the same way as SQLite, and `data.db` is opened with the Turso embedded driver without any server or network connection.

```json
{"db_type":"turso","db":"data"}
```

Selecting `turso` enables the MVCC journal mode (`journal_mode = mvcc`) by default, which reduces concurrent write conflicts. However, MVCC is still an experimental feature, so back up important wiki data regularly. The automatic backup (`back_up`) supports both SQLite and Turso; Turso backup files can only be opened with the Turso driver. Limitations:

- After writing data with Turso, you must run a checkpoint before switching `db_type` back to `sqlite`, otherwise the changes are not visible.
- Do not open the database file with another process (e.g. the sqlite3 CLI) while the server is running.
- turso cannot be selected on windows/arm64 binaries (no prebuilt library).

Always back up the database and configuration files before migrating an existing installation.

## File storage

Uploaded files can be stored in the `database`, on `local disk` or in `Cloudflare R2`, selected in the admin setting `File storage`.

- New installations default to `database`. Existing installations keep `local disk` unless the setting is changed.
- Changing the storage mode does not migrate existing files, but files stored in the previous mode remain readable.
- Database storage increases size by about 33% due to base64 encoding, growing the database and its backups. When the SQLite/Turso automatic backup (`back_up`) is enabled, uploaded files are included in the backup.
- Wikis with large media (e.g. videos) should use `local disk` or `Cloudflare R2`.
- For R2, create a bucket and an R2 API token with Object Read & Write permission for it, then enter the S3 API endpoint, bucket name, access key ID and secret access key below `File storage`. Keep the bucket private; the wiki reads files from it and serves them after checking permissions.
- The storage mode and R2 values can also be set with environment variables: `NAMU_FILE_STORAGE` (`local`, `db` or `r2`), `NAMU_R2_ENDPOINT`, `NAMU_R2_BUCKET`, `NAMU_R2_ACCESS_KEY_ID` and `NAMU_R2_SECRET_ACCESS_KEY`. A variable takes precedence over the admin setting and is never written to the database.
- To move files already stored in the database to R2, select R2 and run `openNAMU em file_to_r2` (in Docker: `docker exec openvectorwiki openNAMU em file_to_r2`). The wiki stays available, each file is replaced only after its R2 copy is verified, and running the command again continues with the remaining files. Back up the database first.
- The automatic backup does not include files stored in R2. The database only keeps references to them, so keep both the bucket and the database.

## Current status

openNAMU is currently in beta.

- Runs as a single Go server.
- Supports SQLite, MySQL, and Turso (embedded).
- The default skins and language data are embedded in the binary.
- The NamuMark compatibility renderer is still being improved.
- Edit requests and section editing are currently unavailable.

## Reverse proxy / IP identification

openNAMU obtains the client address from the direct TCP connection or from a
forwarded header, chosen by the **Header to get IP** setting. The **Trusted
proxies** field (comma- or newline-separated IP addresses / CIDR networks) limits
which forwarded IPs are believed: a `X-Real-IP` or `CF-Connecting-IP` header is
honored only when the direct connecting peer is listed. List your reverse proxy
(not end clients). An empty list means no proxy is trusted and the direct peer is
always used. The catch-all `0.0.0.0/0` / `::/0` is rejected.

- **nginx**: add the nginx host IP to *Trusted proxies* and set *Header to get IP*
  to `HTTP_X_REAL_IP` (with `proxy_set_header X-Real-IP $remote_addr;`) to see the
  real client address. Without a trusted proxy, openNAMU sees the nginx IP.
- **Apache**: add the Apache host IP to *Trusted proxies* and set *Header to get IP*
  to `HTTP_X_REAL_IP`. In the virtual host use `ProxyPreserveHost On`,
  `RequestHeader set X-Real-IP "%{REMOTE_ADDR}s"`,
  `ProxyPass / http://127.0.0.1:3000/`, and
  `ProxyPassReverse / http://127.0.0.1:3000/` (requires `mod_proxy`,
  `mod_proxy_http`, and `mod_headers`). When Apache and openNAMU run on the same
  host, the trusted proxy is `127.0.0.1` (or `::1` for IPv6).
- **Cloudflare**: set *Header to get IP* to `HTTP_CF_CONNECTING_IP` and add your
  Cloudflare edge IP range to *Trusted proxies*.
- **Python WSGI (`app.py`)**: the bridge replaces client-supplied IP-forwarding
  headers with the validated WSGI `REMOTE_ADDR`. If a reverse proxy is in front
  of WSGI, configure the WSGI server/proxy middleware to put the client IP in
  `REMOTE_ADDR` only after validating the immediate proxy. Otherwise, openNAMU
  sees the WSGI peer address. Trust only the exact WSGI-to-Go peer in the Go
  backend (normally `127.0.0.1`) and use a forwarding-header mode for the bridge
  address to be applied. Without that trust entry, Go ignores the bridge headers
  and uses its peer address as the identity; do not trust the whole loopback range
  or grant elevated IP permissions to the bridge address.

Restart openNAMU after changing the setting.

## Contribute

openNAMU may contain untested bugs. Reporting them helps improve the project. [Create an Issue](https://github.com/openNAMU/openNAMU/issues/new).

openNAMU is an open source project. You can modify the code and submit a [Pull Request](https://github.com/openNAMU/openNAMU/compare).

## License

openNAMU is licensed under the [BSD 3-Clause License](./LICENSE). Please refer to the documentation for details.

### External Projects

- [Quotes icon - Dave Gandy](http://www.flaticon.com/free-icon/quote-left_25672)
- [highlight.js](https://highlightjs.org/)
- [KaTeX](https://katex.org/)
- [Feather](https://feathericons.com/)
- [go.mod](./go.mod)

### Contributors

- [Team Croatia](https://github.com/TeamCroatia)
- Basix
- Efrit
- Others

## Supported markup

- NamuMark
- Markdown
- MacroMark
- Raw

## Etc.

- Owner rights are granted to the first registrant.
- The default port is `3000`.
- [Contributors](https://github.com/openNAMU/openNAMU/graphs/contributors)
- [Old History 1](https://github.com/openNAMU/openNAMU-Backup)
