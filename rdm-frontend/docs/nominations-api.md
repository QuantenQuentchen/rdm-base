# Nominations, Cases, and Voting API (Proposed)

This document specifies the assumed backend API used by the frontend for nomination collection, assigned cases, the public ballot, and admin nominee/voting controls. These routes are **proposed frontend contracts**, not confirmed backend handlers. All routes below use the existing authenticated session-cookie mechanism; the backend must enforce authorization independently of frontend visibility.

## Conventions

- Base path: `/api` (combine with the configured API origin).
- Request and response bodies use JSON unless the response is `204 No Content`.
- Entity IDs may be strings or numbers. Treat them as opaque identifiers and compare consistently.
- The frontend sends requests with session credentials. Require a valid authenticated session for all routes below. “Public ballot” means available to all authenticated users, not anonymous internet access.
- Admin routes require an admin role checked on the server for every request.
- List responses may be a bare JSON array or a wrapper. The recommended wrapper keys are shown below.
- Suggested errors: `400` malformed request, `401` no valid session, `403` authenticated but not permitted, `404` unknown resource (also suitable to avoid revealing another user’s assignment), `409` invalid current phase/state, `422` field validation failure, and `429` rate limit. Error bodies may use `{ "error": "message" }`; do not include sensitive details.

## Lifecycle and access summary

1. An admin opens or closes nomination collection independently for each category.
2. Authenticated users submit category suggestions using the existing suggestion endpoints.
3. Admins create nominees, choose category, title, description and image links, and assign case writers from the category’s previous suggestion submitters.
4. An assigned writer may submit or update a case while case submissions are open. Cases contain 1–500 characters and optional image links.
5. Any authenticated user can read the ballot and submit votes for each category while that category’s voting phase is open.
6. Admins can start successive voting phases per category, adjusting the allowed vote count and excluding nominees. Excluded nominees remain visible but cannot receive votes in that phase.

The frontend expects case editing to be read-only once voting has begun. `isVotingOpen` in the season status response is the season-level signal used by the Cases view; keep it true once any category has entered voting (including between phases if cases must not reopen). `isNominationOpen` is category-scoped and returned by the category nomination-status endpoint. `voting.isOpen` on each ballot category is the authoritative per-category voting flag.

## User endpoints

### 1. Read season nomination/case status

`GET /api/awards/nomination-status`

Returns the season-wide case-submission lock status:

```json
{
  "isVotingOpen": false
}
```

- `isVotingOpen` signals that case editing is locked. Set it to true once voting has begun in any category and keep it true between voting phases.
- The response must not expose admin-only settings or user data.

### 1a. Read nomination collection status for a category

`GET /api/awards/categories/{categoryId}/nomination-status`

Returns:

```json
{
  "categoryId": "category-3",
  "isNominationOpen": true
}
```

- Available to authenticated users; return only the requested category's collection state.
- When `isNominationOpen` is false, users cannot create, edit, or delete their suggestions for that category.
- A category marked locked by its category configuration is always closed, regardless of this state.

### 2. List my assigned nominees and my cases

`GET /api/awards/cases/assignments/mine`

Recommended response:

```json
{
  "assignments": [
    {
      "id": "nominee-17",
      "categoryId": "category-3",
      "title": "Example nominee",
      "description": "A short admin-authored introduction.",
      "imageUrls": ["https://images.example.org/nominee.jpg"],
      "category": { "id": "category-3", "name": "Example category", "order": 1 },
      "myCase": {
        "id": "case-81",
        "nomineeId": "nominee-17",
        "text": "The nominee merits recognition because…",
        "imageUrls": []
      }
    }
  ]
}
```

- Return only nominees assigned to the authenticated user. `myCase` is that user’s case or `null` if not submitted.
- Do not accept a user ID in the query or body to select whose assignments are returned.
- `assignedUserIds` is not needed in this user-facing response.

### 3. Create or update my case for an assigned nominee

`PUT /api/awards/nominees/{nomineeId}/cases/mine`

Request:

```json
{
  "text": "A concise case for why this nominee deserves the award.",
  "imageUrls": ["https://images.example.org/supporting-image.jpg"]
}
```

Recommended success: `204 No Content` (the frontend does not consume a response body).

Validation and behaviour:

- Derive the author from the authenticated session; never accept an author ID from the caller.
- Require that the caller is assigned to `{nomineeId}`. Reject access to unassigned nominees; `404` may be used to avoid disclosing assignment existence.
- Permit create/update only while case submission is open. Reject writes after the voting lifecycle has locked cases, even if a stale client still shows an editable form.
- Trim text and require 1–500 characters. Enforce the limit server-side using a consistent character-counting rule.
- `imageUrls` must be an array of valid absolute `http` or `https` URLs. Empty arrays are allowed. Normalize or reject blank entries.
- The operation replaces the caller’s case text and image URL list for this nominee (upsert semantics); repeated requests should be safe.
- Escape case text on output; it is plain text, not HTML or Markdown executable content.

### 4. Read the ballot

`GET /api/awards/ballot`

Recommended response:

```json
{
  "categories": [
    {
      "category": { "id": "category-3", "name": "Example category", "order": 1 },
      "nominees": [
        {
          "id": "nominee-17",
          "categoryId": "category-3",
          "title": "Example nominee",
          "description": "A short admin-authored introduction.",
          "imageUrls": ["https://images.example.org/nominee.jpg"],
          "cases": [
            {
              "id": "case-81",
              "nomineeId": "nominee-17",
              "text": "An anonymous case shown to voters.",
              "imageUrls": ["https://images.example.org/case-image.jpg"]
            }
          ]
        }
      ],
      "voting": {
        "phase": 1,
        "isOpen": true,
        "votesPerPerson": 2,
        "excludedNomineeIds": [],
        "myVoteIds": ["nominee-17"]
      }
    }
  ]
}
```

- `categories` may be returned as the top-level array, or under `categories`, `ballot`, or `data`; the frontend accepts these forms.
- Include each category’s nominees, admin description, nominee image links, and all submitted cases intended for voters.
- Case records in this response must be anonymous. Omit author IDs, display names, usernames, assignment lists, and any other identifying or correlatable author metadata. Do not expose such fields even if the storage record contains them.
- `voting` is per category. `phase` is the current phase number (use `0` before any phase if needed); `excludedNomineeIds` identifies nominees ineligible in that phase; `myVoteIds` contains only the authenticated caller’s selections for the current phase.
- Include excluded nominees in the returned nominees so the UI can render them greyed out. Do not disclose other users’ vote selections.
- The response is available to authenticated users; no admin role is required.

### 5. Replace my votes for a category and phase

`PUT /api/awards/categories/{categoryId}/votes`

Request:

```json
{
  "nomineeIds": ["nominee-17", "nominee-22"]
}
```

Recommended success: `204 No Content`.

Validation and behaviour:

- Require an authenticated user and an open voting phase for `{categoryId}`.
- Treat the request as the caller’s complete selection for the current phase, replacing their prior selection rather than appending to it.
- Require unique nominee IDs belonging to the specified category, none in `excludedNomineeIds`, and no more than `votesPerPerson`. Require at least one ID, matching the current UI’s submit behaviour.
- The server must enforce these constraints atomically against the active phase; do not rely on the client-side selection limit.
- A caller can update their own selections only. A vote in one category or phase must not change another category’s or phase’s votes.
- Persist the vote set transactionally so phase changes concurrent with a vote cannot accept a selection under stale rules. Rate-limit abuse without preventing ordinary vote updates.

## Admin endpoints

Every endpoint in this section requires an authenticated admin session. Hiding admin UI controls is not authorization.

### 6. List nominees for a category

`GET /api/admin/awards/nominees?categoryId={categoryId}`

Recommended response:

```json
{
  "nominees": [
    {
      "id": "nominee-17",
      "categoryId": "category-3",
      "title": "Example nominee",
      "description": "A short admin-authored introduction.",
      "imageUrls": ["https://images.example.org/nominee.jpg"],
      "assignedUserIds": ["user-4", "user-9"]
    }
  ]
}
```

Return the nominee records for the requested category, including assignment IDs for admin editing. Validate that the category exists; return an empty list when it has no nominees.

### 7. Create or update a nominee

`POST /api/admin/awards/nominees`

Request (create with `id: null`; update with the existing ID):

```json
{
  "id": null,
  "nominee": {
    "categoryId": "category-3",
    "title": "Example nominee",
    "description": "A short admin-authored introduction.",
    "imageUrls": ["https://images.example.org/nominee.jpg"],
    "assignedUserIds": ["user-4", "user-9"]
  }
}
```

Recommended success: `204 No Content` (the frontend reloads the category list).

- Require a non-blank title, valid category, string description, `imageUrls` array, and `assignedUserIds` array.
- Accept only valid absolute `http` or `https` image URLs; enforce reasonable length/count limits server-side.
- Every assigned ID must identify an eligible prior suggestion submitter from the applicable category’s suggestion pool. Deduplicate IDs and reject unknown or ineligible users.
- Do not allow the caller to assign arbitrary users by supplying IDs. Keep the category relationship consistent on updates.
- Apply any phase/editing restrictions consistently; never silently alter cast votes if an already-voted nominee is edited or moved.

### 8. Delete a nominee

`DELETE /api/admin/awards/nominees?id={nomineeId}`

Recommended success: `204 No Content`.

Require admin authorization and verify the nominee exists. If votes or phase records reference it, reject deletion with `409` or define a safe archival policy; do not silently corrupt tallies or historical ballots.

### 9. Open or close nomination collection for a category

`PATCH /api/admin/awards/categories/{categoryId}/nomination-state`

Request:

```json
{ "isNominationOpen": false }
```

Response:

```json
{ "categoryId": "category-3", "isNominationOpen": false }
```

- Require admin authorization and a boolean value.
- Update only the requested category's suggestion-collection state and return its `CategoryNominationStatus` object (`categoryId`, `isNominationOpen`).
- When closed, reject suggestion creates/updates through the existing suggestion endpoint. Do not treat the UI's disabled state as enforcement.
- Starting the first voting phase for a category closes nomination collection for that category. Do not allow collection to reopen after voting has started in that category.

### 10. Read a category’s current voting phase and tallies

`GET /api/admin/awards/categories/{categoryId}/voting`

Response:

```json
{
  "categoryId": "category-3",
  "phase": 1,
  "isOpen": true,
  "votesPerPerson": 2,
  "excludedNomineeIds": [],
  "votesCast": 14,
  "nomineeVoteCounts": {
    "nominee-17": 9,
    "nominee-22": 5
  }
}
```

- `votesCast` is the number of unique voter ballots submitted in the current phase; `nomineeVoteCounts` maps each nominee ID to the number of selections received in that phase.
- Return the current phase settings and counts for the requested category. Before the first phase, return `phase: 0`, `isOpen: false`, `votesPerPerson: 0`, empty exclusions, and zero/empty counts, or document another consistent no-phase representation.
- This admin-only response may include aggregate counts, but must not expose voter identities or individual selections.

### 11. Start the next voting phase for a category

`POST /api/admin/awards/categories/{categoryId}/voting/phases`

Request:

```json
{
  "votesPerPerson": 2,
  "excludedNomineeIds": ["nominee-22"]
}
```

Response: the updated `AdminCategoryVotingState` shape from endpoint 10.

- Require admin authorization, a positive integer `votesPerPerson`, and an existing category.
- Start the next sequential phase. Reject starting a new phase while the current phase is open (`409`); close it first.
- Every excluded ID must be a nominee in the specified category. The configured vote allowance must be meaningful for the number of eligible nominees.
- Excluded nominees remain on the ballot but are greyed out and unselectable. Preserve earlier phase votes and tallies; each new phase has its own vote set and counts.
- Starting a voting phase closes suggestion collection for that category. Starting any category's first voting phase also closes case submission season-wide as described under endpoint 1.

### 12. End the current voting phase

`PATCH /api/admin/awards/categories/{categoryId}/voting/phases/current`

Request:

```json
{ "isOpen": false }
```

Response: the updated `AdminCategoryVotingState` shape from endpoint 10.

- Require admin authorization and an existing open phase. Only `false` is currently used by the frontend; reject unsupported values rather than accidentally opening a phase without its settings.
- Closing a phase prevents further votes in it. Preserve its votes and counts for admin review and later phases.

### 13. Reset a category's lifecycle state

`POST /api/admin/awards/categories/{categoryId}/reset`

Request: no body.

Recommended success: `204 No Content`.

- Require admin authorization and an existing category.
- Remove every voting phase, exclusion, ballot, and selection for this category, then reopen its nomination collection (the category's own lock still applies).
- Preserve the category's nominees, nominee assignments, submitted cases, and suggestions.
- Recompute the season-wide case-submission lock: keep it locked while any other category has voting phases; otherwise unlock case submissions.
- Perform the reset atomically. Return `404` for an unknown category and do not leave partial voting history if the operation fails.

## Security requirements

- **Authentication:** Validate the existing session cookie on every route, including reads. Use HTTPS in production; mark session cookies `HttpOnly`, `Secure`, and an appropriate `SameSite` value.
- **Authorization:** Derive user identity and role from the validated session. Enforce assignment ownership for case writes and admin role for all admin endpoints. Never trust a client-supplied user ID or a UI-only guard.
- **CSRF/CORS:** Since browser requests use cookies, protect state-changing routes against CSRF (for example, SameSite cookies plus a CSRF token or strict Origin validation). Restrict credentialed CORS to the frontend origin; never combine credentials with wildcard origins.
- **Privacy:** Do not return author identity in ballot case objects or other users’ votes. Limit assignment responses to the caller. Admin aggregates should not contain voter-level records unless separately authorized and explicitly required.
- **Validation:** Validate IDs, category membership, phase state, text length, URL scheme, array sizes, duplicate IDs, and assignment eligibility server-side. Reject malformed or excessive payloads and rate-limit writes.
- **Output safety:** Treat case text and descriptions as untrusted plain text and escape on rendering. Image links are external resources: do not fetch arbitrary submitted URLs from the backend (to avoid SSRF); apply a safe URL policy and consider a restrictive image `Content-Security-Policy`.
- **Consistency:** Use transactions or equivalent concurrency control for phase transitions and votes. Make vote replacement atomic, keep phase-specific tallies immutable after close, and avoid returning partially updated state.

## Not part of this contract

- Existing category and suggestion endpoints are unchanged and are not specified here.
- The earlier draft global nomination-state endpoint and global `PATCH /api/admin/awards/voting-state` route are superseded. Nomination collection uses endpoints 1a and 9; voting limits, exclusions, phases, and totals are maintained independently per category through endpoints 10–12.
- Frontend debug/mock modes do not change production authentication or authorization requirements.
