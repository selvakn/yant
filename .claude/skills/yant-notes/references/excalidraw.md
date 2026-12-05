# Excalidraw in yant

## Contents
1. Compact spec (preferred)
2. Raw scene format (when the spec can't express it)
3. Tips for readable diagrams

## 1. Compact spec

`scripts/excalidraw.py build SPEC.json` (and `yant.py drawing add/update --spec`) turns this into a full scene.

```jsonc
{
  "title": "Optional heading text above the diagram",
  "direction": "LR",          // "LR" (default) or "TB" — auto-layout flow direction
  "gap": 90,                  // space between layers (along direction)
  "gapCross": 50,             // space between nodes within a layer
  "font": "hand",             // "hand" (Excalidraw default), "normal", "code"
  "nodes": [
    {
      "id": "api",            // required, unique; edges refer to it
      "label": "API\nGateway",// optional; \n for line breaks
      "shape": "rectangle",   // "rectangle" (default) | "ellipse" | "diamond"
      "color": "blue",        // default|gray|red|pink|violet|blue|teal|green|yellow|orange
      "style": "solid",       // outline: "solid" | "dashed" | "dotted"
      "fill": "solid",        // "solid" | "hachure" | "cross-hatch"
      "w": 180, "h": 80,      // optional size (auto from label otherwise)
      "x": 0, "y": 0,         // optional fixed position (both needed); otherwise auto-layout
      "rank": 2,              // optional: force auto-layout layer
      "fontSize": 20
    }
  ],
  "edges": [
    {
      "from": "api", "to": "db",
      "label": "SQL",         // optional, drawn at the midpoint
      "arrow": "end",         // "end" (default) | "both" | "none" (plain line)
      "style": "dashed",      // "solid" | "dashed" | "dotted"
      "color": "gray"
    }
  ],
  "texts": [                  // free-floating text (absolute coordinates)
    {"text": "Legend: dashed = async", "x": 0, "y": 260, "size": 16, "color": "gray"}
  ]
}
```

How auto-layout works: each node's layer is the longest path from a source node, following edges. Layers are laid out along `direction`, and nodes within a layer go in spec order. Cycles are tolerated. For a hub-and-spoke diagram, list the hub first and give spokes the same `rank`. For a grid, set `x`/`y` explicitly; 220px horizontal and 130px vertical pitch works for default-sized nodes.

## 2. Raw scene format

yant stores exactly what Excalidraw's `serializeAsJSON` produces. The editor runs `restore()` on load, so missing optional fields get defaults. Still, include the fields below so the drawing behaves well. After writing a scene, run `excalidraw.py validate scene.json`.

```jsonc
{
  "type": "excalidraw", "version": 2, "source": "yant-notes-skill",
  "elements": [ /* see below */ ],
  "appState": {"viewBackgroundColor": "#ffffff", "gridSize": 20},
  "files": {}
}
```

Common element fields: `id` (unique string), `type`, `x`, `y`, `width`, `height`, `angle` (radians, 0), `strokeColor` ("#1e1e1e"), `backgroundColor` ("transparent" or hex), `fillStyle` ("solid"), `strokeWidth` (1/2/4), `strokeStyle` ("solid"|"dashed"|"dotted"), `roughness` (0 architect, 1 artist, 2 cartoonist), `opacity` (100), `groupIds` ([]), `frameId` (null), `roundness` (null or `{"type":3}` for rounded rectangles), `seed` (int), `version` (1), `versionNonce` (int), `isDeleted` (false), `boundElements` ([] or `[{"id","type":"text"|"arrow"}]`), `updated` (ms epoch), `link` (null), `locked` (false).

Type-specific fields:

- **rectangle / ellipse / diamond**: the common fields only.
- **text**: `text`, `originalText`, `fontSize` (16/20/28/36), `fontFamily` (5 = hand-drawn Excalifont, 2 = sans, 3 = code), `textAlign` ("left"|"center"|"right"), `verticalAlign` ("top"|"middle"), `containerId` (shape or arrow id, or null), `lineHeight` (1.25), `autoResize` (true). Size it as width ≈ chars × fontSize × 0.6 and height = lines × fontSize × 1.25.
  - **Label inside a shape**: set the text's `containerId` to the shape id, and add `{"id": textId, "type": "text"}` to the shape's `boundElements`.
- **arrow / line**: `points` (relative to x/y; first is `[0,0]`, e.g. `[[0,0],[200,0]]` or `[[0,0],[100,0],[100,80]]`), `lastCommittedPoint` (null), `startArrowhead` (null|"arrow"|"triangle"|"dot"|"bar"), `endArrowhead` ("arrow"), `startBinding`/`endBinding` (`{"elementId": shapeId, "focus": 0, "gap": 6}` or null), `elbowed` (false). Width and height are the extents of the points.
  - **Bound arrow**: set the bindings, and add `{"id": arrowId, "type": "arrow"}` to each bound shape's `boundElements`, so the arrow follows the shapes when they're moved.
- **frame**: `name`; children set `frameId` to the frame's id.

A practical approach: run `excalidraw.py build` on a spec that covers most of the diagram, then edit the resulting scene JSON to add what the spec can't, such as free lines, frames, or custom positions. Then upload it with `yant.py drawing add ... --scene scene.json`.

## 3. Tips for readable diagrams

- Stick to one idea per drawing. Split big systems into two or three drawings, each with a sentence of context in the note.
- Use labels of 1–4 words. Put explanation in the note's markdown, not in the boxes.
- Use colour for meaning: one colour per layer or owner, and grey for external systems. Explain the meaning in a `texts` legend if it isn't obvious.
- Use dashed edges for async or optional paths, and `arrow: "both"` for request/response pairs only when direction doesn't matter.
- The inline preview is a static SVG rendered by the skill. The user can open the drawing in yant to edit it, and yant regenerates the preview when they save.
