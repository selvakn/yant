#!/usr/bin/env python3
"""yant notes CLI for agents (stdlib only).

Config (environment):
  YANT_URL    base URL, e.g. https://notes.example.com   (default http://localhost:8080)
  YANT_TOKEN  personal access token (yant_...), created at <YANT_URL>/settings/tokens

Commands:
  me                                   check credentials
  list [--tag TAG]                     list active notes (JSON)
  get SLUG [--json] [-o FILE]          print raw markdown (or full JSON)
  create --title T [--body S | --body-file F]   create a note (body from stdin if neither)
  update SLUG [--title T] [--body S | --body-file F]
  append SLUG [--body S | --body-file F]        append markdown to the end of a note
  search QUERY                         search notes (JSON)
  tags                                 list tags with counts (JSON)
  drawing list SLUG
  drawing add SLUG --name N (--spec SPEC.json | --scene SCENE.json)
              [--placeholder TEXT | --no-insert]
      create an Excalidraw drawing, upload scene + SVG preview, and insert its
      ![[draw:id]] marker into the note (replacing TEXT if given, else appended)
  drawing get SLUG ID [-o FILE]        download scene JSON
  drawing update SLUG ID (--spec SPEC.json | --scene SCENE.json)
      replace a drawing's scene and refresh its SVG preview

Errors print the API's {"error": {...}} to stderr and exit 1.
"""
import argparse
import json
import os
import sys
import urllib.error
import urllib.parse
import urllib.request

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import excalidraw  # noqa: E402  (sibling script)


def die(msg, code=1):
    print(f"yant: {msg}", file=sys.stderr)
    sys.exit(code)


class Client:
    def __init__(self):
        self.base = os.environ.get("YANT_URL", "http://localhost:8080").rstrip("/")
        self.token = os.environ.get("YANT_TOKEN", "")
        if not self.token:
            die("YANT_TOKEN is not set. Create a token at "
                f"{self.base}/settings/tokens and export YANT_TOKEN=yant_...")

    def request(self, method, path, body=None, content_type="application/json", raw=False):
        data = None
        if body is not None:
            data = body if isinstance(body, bytes) else json.dumps(body).encode()
        req = urllib.request.Request(self.base + "/api/v1" + path, data=data, method=method)
        req.add_header("Authorization", "Bearer " + self.token)
        req.add_header("Accept", "application/json")
        if data is not None:
            req.add_header("Content-Type", content_type)
        try:
            with urllib.request.urlopen(req, timeout=60) as resp:
                payload = resp.read()
        except urllib.error.HTTPError as e:
            detail = e.read().decode(errors="replace")
            print(detail.strip() or f'{{"error":{{"code":"http_{e.code}"}}}}', file=sys.stderr)
            sys.exit(1)
        except urllib.error.URLError as e:
            die(f"cannot reach {self.base}: {e.reason}")
        if raw:
            return payload
        return json.loads(payload) if payload else None


def read_body(args, required=True):
    if getattr(args, "body", None) is not None:
        return args.body
    if getattr(args, "body_file", None):
        if args.body_file == "-":
            return read_stdin()
        # newline="" keeps CRLF/CR line endings exactly as they are in the file.
        with open(args.body_file, encoding="utf-8", newline="") as f:
            return f.read()
    if required:
        if sys.stdin.isatty():
            die("provide --body, --body-file, or pipe markdown on stdin")
        return read_stdin()
    return None


def read_stdin():
    # Read bytes so text-mode newline translation can't rewrite CRLF.
    return sys.stdin.buffer.read().decode("utf-8")


def write_stdout(text):
    sys.stdout.flush()
    sys.stdout.buffer.write(text.encode("utf-8"))
    sys.stdout.buffer.flush()


def out_json(v):
    json.dump(v, sys.stdout, indent=2, ensure_ascii=False)
    sys.stdout.write("\n")


def summary(note):
    keys = ("slug", "title", "tags", "archived", "url", "updated_at")
    s = {k: note[k] for k in keys if k in note}
    if "drawings" in note:
        s["drawings"] = [{k: d[k] for k in ("drawing_id", "display_name", "marker")} for d in note["drawings"]]
    return s


def q(slug):
    return urllib.parse.quote(slug, safe="")


def scene_from_args(args):
    if args.spec:
        return excalidraw.Builder(excalidraw.load_json(args.spec)).build()
    scene = excalidraw.load_json(args.scene)
    problems = excalidraw.validate(scene)
    if problems:
        die("scene is invalid:\n  " + "\n  ".join(problems))
    return scene


def upload_scene(c, slug, drawing_id, scene):
    path = f"/notes/{q(slug)}/drawings/{drawing_id}"
    c.request("PUT", path, json.dumps(scene).encode())
    svg = excalidraw.render_svg(scene).encode()
    c.request("PUT", path + "/svg", svg, content_type="image/svg+xml", raw=True)


def cmd_drawing(c, args):
    if args.dcmd == "list":
        out_json(c.request("GET", f"/notes/{q(args.slug)}")["drawings"])
    elif args.dcmd == "get":
        data = c.request("GET", f"/notes/{q(args.slug)}/drawings/{args.id}", raw=True)
        if args.out and args.out != "-":
            with open(args.out, "wb") as f:
                f.write(data)
            print(args.out)
        else:
            sys.stdout.write(data.decode() + "\n")
    elif args.dcmd == "update":
        upload_scene(c, args.slug, args.id, scene_from_args(args))
        out_json({"ok": True, "drawing_id": args.id})
    elif args.dcmd == "add":
        scene = scene_from_args(args)  # fail before creating anything
        note = c.request("GET", f"/notes/{q(args.slug)}")
        d = c.request("POST", f"/notes/{q(args.slug)}/drawings", {"display_name": args.name, "tool_type": "excalidraw"})
        upload_scene(c, args.slug, d["drawing_id"], scene)
        inserted = None
        if not args.no_insert:
            body = note["body"]
            if args.placeholder and args.placeholder in body:
                body = body.replace(args.placeholder, d["marker"], 1)
                inserted = "placeholder"
            else:
                if args.placeholder:
                    print(f"yant: placeholder {args.placeholder!r} not found; appending marker", file=sys.stderr)
                body = body.rstrip("\n") + "\n\n" + d["marker"] + "\n"
                inserted = "appended"
            c.request("PUT", f"/notes/{q(args.slug)}", {"body": body})
        out_json({**d, "inserted": inserted, "note_url": note["url"]})


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)

    sub.add_parser("me")
    p = sub.add_parser("list")
    p.add_argument("--tag")
    p = sub.add_parser("get")
    p.add_argument("slug")
    p.add_argument("--json", action="store_true", help="print full note JSON instead of markdown")
    p.add_argument("-o", "--out", help="write markdown to FILE")

    def body_opts(p):
        g = p.add_mutually_exclusive_group()
        g.add_argument("--body")
        g.add_argument("--body-file")

    p = sub.add_parser("create")
    p.add_argument("--title", required=True)
    body_opts(p)
    p = sub.add_parser("update")
    p.add_argument("slug")
    p.add_argument("--title")
    body_opts(p)
    p = sub.add_parser("append")
    p.add_argument("slug")
    body_opts(p)
    p = sub.add_parser("search")
    p.add_argument("query")
    sub.add_parser("tags")

    d = sub.add_parser("drawing")
    dsub = d.add_subparsers(dest="dcmd", required=True)
    p = dsub.add_parser("list")
    p.add_argument("slug")
    p = dsub.add_parser("get")
    p.add_argument("slug")
    p.add_argument("id")
    p.add_argument("-o", "--out")

    def scene_opts(p):
        g = p.add_mutually_exclusive_group(required=True)
        g.add_argument("--spec", help="compact diagram spec (see references/excalidraw.md)")
        g.add_argument("--scene", help="full Excalidraw scene JSON")

    p = dsub.add_parser("add")
    p.add_argument("slug")
    p.add_argument("--name", required=True)
    scene_opts(p)
    g = p.add_mutually_exclusive_group()
    g.add_argument("--placeholder", help="text in the note body to replace with the drawing marker")
    g.add_argument("--no-insert", action="store_true", help="don't modify the note body")
    p = dsub.add_parser("update")
    p.add_argument("slug")
    p.add_argument("id")
    scene_opts(p)

    args = ap.parse_args()
    c = Client()

    if args.cmd == "me":
        out_json(c.request("GET", "/me"))
    elif args.cmd == "list":
        path = "/notes" + ("?tag=" + urllib.parse.quote(args.tag) if args.tag else "")
        out_json(c.request("GET", path)["notes"])
    elif args.cmd == "get":
        note = c.request("GET", f"/notes/{q(args.slug)}")
        if args.json:
            out_json(note)
        elif args.out:
            with open(args.out, "w", encoding="utf-8", newline="") as f:
                f.write(note["body"])
            out_json(summary(note) | {"saved_to": args.out})
        else:
            write_stdout(note["body"])
    elif args.cmd == "create":
        note = c.request("POST", "/notes", {"title": args.title, "body": read_body(args)})
        out_json(summary(note))
    elif args.cmd == "update":
        payload = {}
        if args.title is not None:
            payload["title"] = args.title
        body = read_body(args, required=False)
        if body is not None:
            payload["body"] = body
        if not payload:
            die("nothing to update: pass --title and/or --body/--body-file")
        out_json(summary(c.request("PUT", f"/notes/{q(args.slug)}", payload)))
    elif args.cmd == "append":
        extra = read_body(args)
        note = c.request("GET", f"/notes/{q(args.slug)}")
        body = note["body"].rstrip("\n") + "\n\n" + extra.strip("\n") + "\n"
        out_json(summary(c.request("PUT", f"/notes/{q(args.slug)}", {"body": body})))
    elif args.cmd == "search":
        res = c.request("GET", "/search?q=" + urllib.parse.quote(args.query))
        out_json(res)
    elif args.cmd == "tags":
        out_json(c.request("GET", "/tags")["tags"])
    elif args.cmd == "drawing":
        cmd_drawing(c, args)


if __name__ == "__main__":
    main()
