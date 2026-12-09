# Feature Specification: Agent API Tokens

**Feature Branch**: `027-agent-api-tokens`
**Created**: 2026-12-05
**Status**: Draft
**Input**: User description: "Personal API access tokens and a JSON API so AI agents (via a Claude skill) can read, write, and modify a user's notes and attach Excalidraw drawings. Out of scope for v1: shared notes, todos, archive/delete/history, tldraw drawings, token scopes."

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Create and revoke a personal access token (Priority: P1)

A signed-in user opens a settings page, creates a named token (optionally with an expiry), copies the value shown exactly once, and later revokes it when no longer needed.

**Why this priority**: Without a token no agent can reach the user's notes; everything else depends on it.

**Independent Test**: Create a token, see it listed (name, created, last used, expiry, never the value), revoke it, and confirm it no longer authenticates.

**Acceptance Scenarios**:

1. **Given** a signed-in user, **When** they create a token named "claude-laptop", **Then** the full token value is displayed once and the list shows the token by name and a short non-secret prefix.
2. **Given** an existing token, **When** the user revokes it, **Then** any request using it is rejected as unauthorized.
3. **Given** a token with an expiry in the past, **When** it is used, **Then** the request is rejected as unauthorized.
4. **Given** the user reloads the settings page, **Then** the token value is never shown again.

---

### User Story 2 - Agent reads and writes notes (Priority: P1)

An agent holding a token lists the user's notes (optionally by tag), reads a note's title, raw markdown, tags and attached drawings, creates new notes, and updates existing notes.

**Why this priority**: This is the core value — agents authoring and maintaining notes.

**Independent Test**: With only a token, create a note, read it back with identical markdown, update it, and confirm the change appears in the web UI and in the note's version history attributed to the user.

**Acceptance Scenarios**:

1. **Given** a valid token, **When** the agent lists notes filtered by tag "work", **Then** only the owner's active notes with that tag are returned.
2. **Given** a valid token, **When** the agent creates a note with a title and markdown body, **Then** the note is created with a generated slug and the response includes the slug.
3. **Given** an existing note, **When** the agent updates title and body, **Then** the stored markdown matches exactly and a version-history entry authored as the user is recorded.
4. **Given** a body larger than 5 MB or a user at the note-count limit, **When** the agent writes, **Then** the request is rejected with a clear, machine-readable error.
5. **Given** a slug belonging to another user, **When** the agent requests it, **Then** the response is "not found".

---

### User Story 3 - Agent attaches an Excalidraw drawing (Priority: P2)

An agent creates an Excalidraw drawing on a note, uploads the scene and an SVG preview, and places the returned marker into the note's markdown so the drawing renders inline.

**Why this priority**: Visual diagrams are a key differentiator of the skill, but depend on stories 1–2.

**Independent Test**: Create a drawing, upload scene and SVG, insert the marker into the note body, open the note in the browser and see the inline preview; open the drawing in the editor and see the same shapes.

**Acceptance Scenarios**:

1. **Given** an existing note, **When** the agent creates an Excalidraw drawing with a display name, **Then** the response contains the drawing ID and its embed marker.
2. **Given** a drawing, **When** the agent uploads scene data and later reads it, **Then** the returned scene is identical.
3. **Given** a drawing, **When** the agent uploads an SVG preview, **Then** the note's inline preview shows that SVG.
4. **Given** a request to create a drawing of a type other than Excalidraw, **Then** it is rejected in v1.

---

### User Story 4 - Agent searches notes and lists tags (Priority: P3)

An agent searches the user's notes by text (and by meaning when semantic search is available) and lists the user's tags to choose consistent tags for new notes.

**Why this priority**: Improves agent quality (finding the right note to edit, reusing tags) but not required for basic authoring.

**Independent Test**: Search for a word present in one note and confirm it is returned; list tags and confirm counts match the UI.

**Acceptance Scenarios**:

1. **Given** notes containing "kubernetes", **When** the agent searches "kubernetes", **Then** matching notes are returned with slug, title and a snippet.
2. **Given** semantic search is disabled on the server, **When** the agent searches, **Then** text results are still returned.
3. **Given** a valid token, **When** the agent lists tags, **Then** each of the user's tags is returned with its note count.

---

### Edge Cases

- Token sent to a regular web (HTML) route: it is ignored; the route behaves as for an anonymous visitor.
- Session cookie sent to the agent API without a token: rejected as unauthorized (the agent API accepts tokens only).
- Owner account disabled by an admin: all of that user's tokens are rejected.
- Owner account deleted: all of that user's tokens stop working.
- Malformed or unknown token: rejected without revealing whether a token with that prefix exists.
- Concurrent update of the same note from the web editor and an agent: last write wins; both writes appear in version history.
- Drawing marker inserted for a drawing that does not exist on the note: the note still renders; the marker shows a missing-drawing placeholder (existing behaviour).
- Archived notes: not returned by list; reading one by slug returns it marked as archived; updating it is rejected.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Signed-in users MUST be able to create a named personal access token with an optional expiry date.
- **FR-002**: The full token value MUST be shown only once, at creation; afterwards only its name, non-secret prefix, creation time, last-used time and expiry are visible.
- **FR-003**: Token values MUST NOT be stored in recoverable form; only a one-way hash is retained.
- **FR-004**: Users MUST be able to list and revoke their own tokens; revocation takes effect immediately.
- **FR-005**: The system MUST record the last time each token was used.
- **FR-006**: Tokens MUST be accepted only on the dedicated agent API, never on web/HTML routes; the agent API MUST NOT accept session cookies.
- **FR-007**: A token MUST grant access only to its owner's own notes, drawings, tags and search results.
- **FR-008**: Requests with missing, unknown, revoked or expired tokens, or tokens of disabled users, MUST be rejected as unauthorized.
- **FR-009**: The agent API MUST allow listing the owner's active notes, optionally filtered by tag.
- **FR-010**: The agent API MUST allow reading a note's title, slug, raw markdown body, tags, timestamps, archived status and list of attached drawings.
- **FR-011**: The agent API MUST allow creating a note (title, markdown body) and updating a note's title and/or body.
- **FR-012**: Writes through the agent API MUST enforce the same limits as the web UI (note-count limit, 5 MB note size, drawing limits) and MUST create version-history entries authored as the token's owner.
- **FR-013**: The agent API MUST allow searching the owner's notes by text, including semantic results when that capability is enabled on the server.
- **FR-014**: The agent API MUST allow listing the owner's tags with note counts.
- **FR-015**: The agent API MUST allow creating an Excalidraw drawing on a note and return its drawing ID and embed marker.
- **FR-016**: The agent API MUST allow reading and replacing a drawing's scene data, and replacing its SVG preview.
- **FR-017**: All agent API responses, including errors, MUST be machine-readable with a stable error code and human-readable message.
- **FR-018**: Token creation and revocation MUST be recorded in the existing audit log.

### Key Entities

- **API Token**: belongs to one user; name, non-secret prefix, hashed secret, created time, optional expiry, last-used time, revoked state.
- **Note** (existing): title, slug, markdown body, tags, archived flag, owner.
- **Drawing** (existing): belongs to a note; drawing ID, display name, tool type (Excalidraw in v1), scene data, SVG preview.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: A user can create a token and make a first successful agent request in under 2 minutes.
- **SC-002**: An agent can create a note with an inline Excalidraw drawing that renders in the browser using only the agent API, in a single session with no manual steps in the UI.
- **SC-003**: 100% of requests using revoked, expired, unknown, or disabled-user tokens are rejected.
- **SC-004**: Markdown written through the agent API reads back byte-for-byte identical in 100% of round-trip tests.
- **SC-005**: Every note change made via a token appears in that note's version history attributed to the owner.
- **SC-006**: No token value can be recovered from stored data or from any page after creation.

## Assumptions

- Each token has full read-write access to its owner's notes; scoped/read-only tokens are out of scope for v1.
- Shared notes, todos, archive/restore/delete, version history browsing/revert, and tldraw drawings are out of scope for v1 (tldraw to follow).
- The agent client (the Claude skill) is responsible for producing the SVG preview for drawings it creates.
- No per-user cap on number of tokens beyond a reasonable default (e.g., 20) to limit abuse; existing request-size and rate defenses from feature 026 apply.
- Token prefix format follows `yant_` so leaked tokens are recognisable by secret scanners.
