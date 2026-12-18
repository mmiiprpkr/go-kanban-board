# Kanban Todo API

A small Go REST API for a personal todo kanban board. Each account sees only its own cards. PostgreSQL stores users, sessions, and cards.

## Start

Start PostgreSQL with Docker Compose:

```sh
docker compose up -d
```

Run the API:

```sh
DATABASE_URL='postgres://todo:todo_dev_password@localhost:5432/todo?sslmode=disable' go run ./cmd/api
```

The API listens on `:8080`. The schema is created automatically at startup. The Compose volume keeps data when containers stop. `docker compose down -v` removes the database and its data.

## Authentication

Register or log in with JSON `{ "email": "you@example.com", "password": "at-least-8-characters" }` at `POST /auth/register` or `POST /auth/login`. Both return a bearer token and user. Passwords must be 8 to 72 bytes. Send `Authorization: Bearer <token>` on authenticated endpoints. Tokens expire after 30 days. `POST /auth/change-password` accepts `{ "current_password": "...", "new_password": "..." }`, updates the password, revokes existing sessions, and returns a fresh token. `POST /auth/logout` revokes the current token; `GET /auth/me` returns the current account.

## Board API

All board, column, and todo routes require authentication.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/board` | Board grouped into columns |
| `GET` | `/columns` | List this user's columns |
| `POST` | `/columns` | Create a column (`{"title":"Review"}`) |
| `GET` | `/todos` | List the current user's cards |
| `POST` | `/todos` | Create a card (`title`, optional `description` and `column`) |
| `PATCH` | `/todos/{id}/move` | Move a card (`column`, optional zero-based `position`) |
| `PATCH` | `/todos/{id}` | Edit `title`, `description`, `column`, and/or `position` |
| `DELETE` | `/todos/{id}` | Delete a card |
| `GET` | `/health` | Health check |

New accounts start with `todo`, `in_progress`, and `done` columns. Add more columns with `POST /columns`; each gets a generated ID. Use that ID as the card's `column` when creating or moving cards. To drag a card, call `PATCH /todos/{id}/move` with `{"column":"<column-id>","position":0}`. `position` is zero-based and optional; omitting it places the card at the end. The API updates the order of the other cards in the source and destination columns.

## Python client

The standard-library client in `scripts/api_client.py` can send requests to a running API. Register or log in once. The client saves the token in `~/.config/todo-api/sessions.json` with owner-only file permissions, then reuses it automatically:

```sh
python3 scripts/api_client.py register --email you@example.com
```

Then run authenticated commands without copying the token:

```sh
python3 scripts/api_client.py board
python3 scripts/api_client.py create-column Review
python3 scripts/api_client.py create-todo "Check the release"
python3 scripts/api_client.py move 1 COLUMN_ID --position 0
```

Use `python3 scripts/api_client.py logout` to revoke the API session and remove the saved token, or `forget-token` to remove it locally only. You can use `API_URL` to target a different server; sessions are saved separately per server. `--token` and `API_TOKEN` can override the saved token. The client prompts for passwords without echoing them.

## Go CLI (Cobra)

The Cobra CLI can be run directly from the repository:

```sh
go run ./cmd/todo-cli auth login --email you@example.com
go run ./cmd/todo-cli board
go run ./cmd/todo-cli columns create Review
go run ./cmd/todo-cli todos create "Check the release"
go run ./cmd/todo-cli todos move 1 COLUMN_ID --position 0
```

Use `auth register` for a new account and `logout` to revoke the session. The CLI remembers tokens per API server in the operating system's config directory. Password input is hidden in a terminal; set `TODO_API_PASSWORD` for non-interactive login. `--base-url` or `TODO_API_URL` selects the API server.

## Structure

```text
.
├── cmd/api/main.go          # Startup, database connection, and HTTP server
├── cmd/todo-cli/main.go     # Cobra CLI entry point
├── internal/cli/
│   ├── root.go              # Cobra commands and API client
│   └── session.go           # Per-server saved token handling
├── internal/api/
│   ├── auth.go              # Registration, login, sessions, password changes
│   ├── columns.go           # User-managed board columns and board view
│   ├── models.go            # User, todo card, and board response types
│   ├── server.go            # Shared routes, middleware, database setup, schema
│   ├── server_test.go       # API logic unit tests
│   └── todos.go             # Todo card CRUD and movement
├── scripts/api_client.py    # Python CLI for sending API requests
├── docker-compose.yml       # Local PostgreSQL
├── go.mod
└── README.md
```
