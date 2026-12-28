# Specification: Session Ring

## Overview

A user has a ring: `USER`, `MAINTAINER` or `ADMIN`. A maintainer reads everything, an admin does
everything. Holding a ring is not the same as acting with it: most of the time a maintainer or an
admin works on their own projects, like any user, and only needs their ring for a given task.

A signin session therefore acts as a regular user, and its ring is raised on purpose, only for the
time it is needed and only in the browser that raised it. The MFA a project requires and the MFA
admin requires are two separate windows: validating MFA to reach a protected project never makes a
session admin.

---

## 1 — MFA Windows

CDS asks the corporate SSO for MFA only when it needs it: a normal signin does not ask for it, and an
MFA the SSO reports without being asked does not count.

Validating MFA opens a window in the browser that asked for it:

- the **project window**, opened by any MFA validation, gives access to the projects that require
  MFA;
- the **admin window**, opened only by an MFA validation that asks for admin, lets the session act as
  admin.

A window stays open while the browser uses it: after 15 minutes without a request, it closes. A window
belongs to the browser that opened it: the same session used from another browser or another tool
has none open.

Validating MFA keeps the current session (step-up): the browser goes through the SSO and comes back
with the window open.

---

## 2 — Rings of a Session

A signin session (corporate SSO, local, LDAP, GitHub, GitLab, OpenID Connect) acts as `USER` unless the
browser chose another ring, whatever the user's ring. The user can choose any ring up to their own:

- `MAINTAINER` is chosen in one step and stays until it is changed or the session ends.
- `ADMIN` needs an open admin window: on corporate SSO it is chosen by validating MFA for it, on a
  driver without MFA in one step. When the admin window closes, the session is back to `USER`; a live
  connection opened as admin, such as the event stream, is closed within a minute and reconnects as
  `USER`.

The session can be lowered at any time; lowering from admin closes the admin window only, the project
window stays open.

A session acts with the lowest of the chosen ring and the user's ring: lowering a user's ring takes
effect at once on their sessions.

The ring and the windows are kept by the browser and checked by CDS on each request, never stored with
the session: a browser that has none acts as `USER`.

During a maintenance, a user holding the maintainer or admin ring can still make changes whatever ring
their session acts with, so that they can raise it or sign in `cdsctl`; each change still needs the
ring it requires.

---

## 3 — Builtin Consumers

A builtin consumer (a token used by `cdsctl`, a service or an automation) acts with its user's ring.
It has no ring to raise and no MFA window: its scopes and groups are what restrict it.

---

## 4 — Services Acting on Behalf of a Session

When a service such as CDN checks an access on behalf of a session, it forwards the ring and the admin
window of the browser it serves, and gets the ring the session acts with in that browser. An access
checked as admin is not kept by the service. What CDN lets only an admin do, such as reading an item
decrypted or refreshing the log cache, is logged as a sudo action with the user and the session, like
admin actions on the API.

---

## 5 — User Interface

The navigation bar shows the signed in user as an avatar with their initials, on a colour that stays
the same for each user, next to the administration menu. Small icons at opposite diagonals of the
avatar show the session as it acts in this browser: the ring's icon at the top right when it acts as
maintainer or admin, a shield at the bottom left when MFA is validated; a session acting as a
regular user without MFA shows the avatar alone. The avatar opens the account menu: the user's
name, the ring choice (saying which ring needs to validate MFA), MFA validation when it is not, then
the user's profile and logout. When a project requires MFA, the browser validates it for its current
session and keeps its ring.

When a regular user session opens a link to a project it can read neither through the as-code nor the
legacy permissions, and the user holds the maintainer or admin ring, the UI offers to switch the
session to maintainer. Accepting opens the page the link asked for. Declining leaves the session as
it is, on the current page or on the home page when there is none. CDS does not tell a project that
does not exist from one the session cannot read, so the offer mentions both. Reading a project never
needs more than maintainer, so admin is not offered.

In the project list, a project that requires MFA shows a padlock: open when MFA is validated in this
browser, closed when opening the project will ask for it.

The avatar is reachable from the keyboard and labelled for screen readers with the user, the ring
and the MFA state, and the menu states both as text.
