---
name: yant-notes
description: Read, search, write, and edit notes in the user's yant notes app through its API, including writing markdown and generating Excalidraw diagrams that get attached to a note. Use this skill whenever the user mentions yant, "my notes", a note by name, or asks to save, jot down, capture, log, summarize into, update, append to, tag, find, or look something up in their notes. Also use it when they want a diagram, sketch, flowchart, or architecture drawing added to a note, even if they don't say "yant" or "Excalidraw" explicitly.
---

# yant notes

yant is a self-hosted markdown notes app. Each note is a markdown file with a title and slug. Tags, links, and todos are parsed from the body. Notes can also embed Excalidraw drawings. You work with it through a JSON API using the bundled CLI at `scripts/yant.py`, which needs only the Python standard library.

## Setup

The CLI reads two environment variables:

- `YANT_URL`: the server, e.g. `https://notes.example.com`. Defaults to `http://localhost:8080`.
- `YANT_TOKEN`: a personal access token starting with `yant_`.

If `YANT_TOKEN` is missing or `me` returns `unauthorized`, stop. Ask the user to create a token at `<YANT_URL>/settings/tokens` and export it. Never guess, print, or write the token into a note or file.

```bash
Y="python3 <skill-dir>/scripts/yant.py"
$Y me                      # check credentials: {"username": "..."}
```

## Core workflow

1. **Find before you write.** The user's notes are personal, and a duplicate note is worse than an edit to the right one. Unless they clearly asked for a new note, run `$Y search "<topic>"` or `$Y list --tag <tag>` first. If exactly one note clearly matches, edit it. If several might match, ask which one, or say which one you picked.
2. **Read the whole note before editing it.** Save it to a file, edit the file, and send the whole body back:
   ```bash
   $Y get <slug> -o /tmp/note.md     # raw markdown, byte-exact
   # ...edit /tmp/note.md with your file tools...
   $Y update <slug> --body-file /tmp/note.md
   ```
   `update` replaces the entire body. Keep the parts you didn't mean to change exactly as they were, including the user's own formatting, todos, and drawing markers. To add something at the end, `$Y append <slug> --body "..."` is simpler and safer.
3. **Create** with `$Y create --title "Title" --body-file note.md`. Markdown can also be piped on stdin. The response includes the `slug` you'll need for later calls.
4. **Report back** with the note title and a link: `<YANT_URL>` + `url` from the response.

Archived notes can be read but not edited; the API returns `note_archived`. Tell the user rather than recreating the note. Other API errors arrive as `{"error":{"code","message"}}` on stderr. Common ones are `note_limit_reached` (the user is at their note cap) and `note_too_large` (5 MB). Report them plainly.

## Writing yant markdown

yant renders GitHub-flavored markdown. It also parses a few conventions out of the body, so following them makes the note work properly in the app:

- **Tags** are `#word` tokens anywhere in the body: letters, digits, `-`, `_`. Put them on the last line, e.g. `#meeting #project-x`. Before inventing tags, run `$Y tags` and reuse the user's existing ones. Any `#word` becomes a tag, including inside code, so write "issue 42" rather than `#42` and avoid bare hex colors like `#fff` in prose.
- **Headings need a space** (`# Title`, `## Section`). `#Title` would be parsed as a tag.
- **Links to other notes** use `[[Exact Note Title]]`, the title rather than the slug.
- **Todos** use `- [ ] task` and `- [x] done`. A due date goes in as `@due(YYYY-MM-DD)`, e.g. `- [ ] send deck @due(2026-12-12)`. yant shows these on its cross-note todo page.
- **Mermaid** diagrams render from ```` ```mermaid ```` code blocks. They suit small sequence or flow diagrams that read fine as text.
- **Drawings** are embedded with a marker line, `![[draw:<id>]]`. Create these with the CLI as described below, never by hand. Don't delete or move existing markers unless asked.
- Don't repeat the title as an `# H1` unless that's the user's style; check a couple of their notes first. Keep the prose in the user's voice: plain, concise, and skimmable.

## Excalidraw drawings

Use Excalidraw when the user asks for a drawing, sketch, or architecture diagram, or anything they'll want to rearrange by hand later. A drawing is editable in yant's canvas, while Mermaid is not. Write a compact JSON **spec** and let the CLI do the rest:

```bash
cat > /tmp/spec.json <<'EOF'
{
  "title": "Checkout flow",
  "direction": "LR",
  "nodes": [
    {"id": "user", "label": "Customer", "shape": "ellipse", "color": "gray"},
    {"id": "web",  "label": "Web app", "color": "blue"},
    {"id": "pay",  "label": "Payment\nprovider", "color": "orange"},
    {"id": "ok",   "label": "Paid?", "shape": "diamond", "color": "yellow"}
  ],
  "edges": [
    {"from": "user", "to": "web", "label": "checkout"},
    {"from": "web", "to": "pay"},
    {"from": "pay", "to": "ok", "style": "dashed"}
  ]
}
EOF
# Put a placeholder line where the drawing should go, then:
$Y drawing add <slug> --name "Checkout flow" --spec /tmp/spec.json --placeholder "DRAWING_CHECKOUT"
```

`drawing add` runs the whole pipeline:

1. Builds a full Excalidraw scene from the spec.
2. Creates the drawing on the note.
3. Uploads the scene and an SVG preview, which is what yant shows inline.
4. Swaps the placeholder line for the `![[draw:id]]` marker, or appends the marker to the note if you didn't give one.

To place the drawing inside new content, write the note first with a unique placeholder line where the drawing belongs, then run `drawing add`. To change a drawing later, use `$Y drawing update <slug> <id> --spec /tmp/spec.json`. Get the ids from `$Y drawing list <slug>`.

Diagrams that work well:

- Use 3–12 nodes with short labels. Use `\n` to break long labels.
- Use `color` to group related things (`blue`, `green`, `orange`, `violet`, `red`, `yellow`, `teal`, `gray`, `pink`).
- Use `diamond` for decisions and `ellipse` for actors or start and end points.
- Lay out with `"direction": "LR"` (left to right) or `"TB"` (top to bottom).

Layout is automatic, ranked by edges. Pin a node with `"x"`/`"y"` only when you need something specific. For full spec options, and for hand-writing raw Excalidraw elements when the spec can't express something (free text, frames, custom lines), read `references/excalidraw.md`.

You can preview locally before uploading: `python3 scripts/excalidraw.py build spec.json -o scene.json && python3 scripts/excalidraw.py svg scene.json -o preview.svg`.

## Command reference

| Task | Command |
|------|---------|
| Check credentials | `$Y me` |
| List notes / by tag | `$Y list` / `$Y list --tag work` |
| Search (semantic if enabled) | `$Y search "query"` |
| Tags with counts | `$Y tags` |
| Read markdown / full JSON | `$Y get <slug>` / `$Y get <slug> --json` |
| Create | `$Y create --title T --body-file F` |
| Replace title and/or body | `$Y update <slug> [--title T] [--body-file F]` |
| Append | `$Y append <slug> --body "..."` |
| Add drawing | `$Y drawing add <slug> --name N --spec S.json [--placeholder P]` |
| List / get / update drawing | `$Y drawing list <slug>`, `drawing get <slug> <id>`, `drawing update <slug> <id> --spec S.json` |

For raw HTTP details (request and response shapes, error codes), see `references/api.md`.

## Not supported yet

Deleting, archiving, sharing, publishing, version history, and tldraw drawings are not available through the API. Tell the user to do these in the yant web UI rather than working around it.
