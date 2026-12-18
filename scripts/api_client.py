#!/usr/bin/env python3
"""Small standard-library client for the Kanban Todo API."""

import argparse
import getpass
import json
import os
import sys
import tempfile
from pathlib import Path
from urllib.error import HTTPError, URLError
from urllib.request import Request, urlopen


def session_file():
    config_root = os.getenv("XDG_CONFIG_HOME")
    if config_root:
        return Path(config_root) / "todo-api" / "sessions.json"
    return Path.home() / ".config" / "todo-api" / "sessions.json"


def read_sessions():
    try:
        with session_file().open(encoding="utf-8") as file:
            sessions = json.load(file)
        return sessions if isinstance(sessions, dict) else {}
    except (OSError, json.JSONDecodeError):
        return {}


def save_token(base_url, token):
    path = session_file()
    path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    try:
        path.parent.chmod(0o700)
    except OSError:
        pass
    sessions = read_sessions()
    sessions[base_url.rstrip("/")] = token
    fd, temporary_path = tempfile.mkstemp(prefix="sessions-", dir=path.parent)
    try:
        os.fchmod(fd, 0o600)
        with os.fdopen(fd, "w", encoding="utf-8") as file:
            json.dump(sessions, file)
            file.write("\n")
        os.replace(temporary_path, path)
        try:
            path.chmod(0o600)
        except OSError:
            pass
    finally:
        if os.path.exists(temporary_path):
            os.unlink(temporary_path)


def load_token(base_url):
    return read_sessions().get(base_url.rstrip("/"))


def forget_token(base_url):
    path = session_file()
    sessions = read_sessions()
    sessions.pop(base_url.rstrip("/"), None)
    if sessions:
        path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        path.write_text(json.dumps(sessions) + "\n", encoding="utf-8")
        try:
            path.chmod(0o600)
        except OSError:
            pass
    else:
        try:
            path.unlink()
        except FileNotFoundError:
            pass


def send(base_url, path, method="GET", body=None, token=None):
    data = None if body is None else json.dumps(body).encode("utf-8")
    headers = {"Accept": "application/json"}
    if data is not None:
        headers["Content-Type"] = "application/json"
    if token:
        headers["Authorization"] = f"Bearer {token}"

    request = Request(f"{base_url.rstrip('/')}{path}", data=data, headers=headers, method=method)
    try:
        with urlopen(request, timeout=15) as response:
            raw = response.read()
    except HTTPError as error:
        raw = error.read()
        try:
            detail = json.loads(raw.decode("utf-8"))
        except (UnicodeDecodeError, json.JSONDecodeError):
            detail = raw.decode("utf-8", errors="replace")
        raise RuntimeError(f"HTTP {error.code}: {detail}") from error
    except URLError as error:
        raise RuntimeError(f"Could not reach API: {error.reason}") from error

    if not raw:
        return None
    return json.loads(raw.decode("utf-8"))


def main():
    parser = argparse.ArgumentParser(description="Send requests to the Kanban Todo API")
    parser.add_argument("--base-url", default=os.getenv("API_URL", "http://localhost:8080"))
    parser.add_argument("--token", default=os.getenv("API_TOKEN"), help="Bearer token; defaults to API_TOKEN")
    commands = parser.add_subparsers(dest="command", required=True)

    for name in ("register", "login"):
        command = commands.add_parser(name, help=f"{name} and receive a bearer token")
        command.add_argument("--email", required=True)

    commands.add_parser("board", help="Show the current user's board")

    column = commands.add_parser("create-column", help="Create a board column")
    column.add_argument("title")

    todo = commands.add_parser("create-todo", help="Create a todo card")
    todo.add_argument("title")
    todo.add_argument("--description", default="")
    todo.add_argument("--column", help="Column ID; defaults to the first column")

    move = commands.add_parser("move", help="Move a todo card to a column")
    move.add_argument("todo_id", type=int)
    move.add_argument("column_id")
    move.add_argument("--position", type=int, help="Zero-based position in the destination column")

    commands.add_parser("logout", help="Revoke and remove the saved bearer token")
    commands.add_parser("forget-token", help="Remove the saved token without contacting the API")

    args = parser.parse_args()
    try:
        if args.command in ("register", "login"):
            password = getpass.getpass("Password: ")
            result = send(args.base_url, f"/auth/{args.command}", "POST", {"email": args.email, "password": password})
            save_token(args.base_url, result["token"])
            result = {"user": result["user"], "token_saved": True}
        elif args.command == "forget-token":
            forget_token(args.base_url)
            result = {"token_removed": True}
        elif args.command == "board":
            result = send(args.base_url, "/board", token=get_token(args))
        elif args.command == "create-column":
            result = send(args.base_url, "/columns", "POST", {"title": args.title}, get_token(args))
        elif args.command == "create-todo":
            body = {"title": args.title, "description": args.description}
            if args.column:
                body["column"] = args.column
            result = send(args.base_url, "/todos", "POST", body, get_token(args))
        elif args.command == "move":
            body = {"column": args.column_id}
            if args.position is not None:
                body["position"] = args.position
            result = send(args.base_url, f"/todos/{args.todo_id}/move", "PATCH", body, get_token(args))
        else:
            result = send(args.base_url, "/auth/logout", "POST", token=get_token(args))
            forget_token(args.base_url)

        if result is not None:
            print(json.dumps(result, indent=2))
    except RuntimeError as error:
        print(error, file=sys.stderr)
        return 1
    return 0


def get_token(args):
    token = args.token or os.getenv("API_TOKEN") or load_token(args.base_url)
    if not token:
        raise RuntimeError("No saved token. Run login/register first, or pass --token.")
    return token


if __name__ == "__main__":
    raise SystemExit(main())
