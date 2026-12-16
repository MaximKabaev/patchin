# UI contract

PatchIn lets an operator fix a Mac or Windows PC remotely. The operator sends a link; the
person downloads one small app, allows access for a limited time, and can watch and stop everything.

There are two separate UIs. Both are plain static files embedded into Go binaries with `go:embed`:
no build step, no framework, no CDN, no external requests of any kind.

Content-Security-Policy on both: `default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:;
font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'`.
So: no inline `<script>`, no inline `<style>`, no `style=""` attributes (setting `element.style` from JS is fine).

## 1. Website — `internal/relay/web/`

| URL | File served |
|---|---|
| `/` | `index.html` |
| `/{CODE}` (e.g. `/K7QX4M`) | `link.html` |
| `/assets/*` | `assets/*` |
| any other path | `404.html`, status 404 |

A code is 6 characters from `23456789ABCDEFGHJKMNPQRSTVWXYZ`, case-insensitive.

`GET /api/site`
```json
{"operator":"Alex","version":"v0.1.0","downloads":{
  "mac":{"available":true,"size":9100000,"signed":false},
  "windows":{"available":true,"size":8600000,"signed":false}}}
```
`GET /api/link/{CODE}` returns the same fields plus `"code"` and `"state"`:
`"ready"` (not used yet), `"used"` (already allowed on a computer, now active), `"ended"`, or `"missing"` (unknown or expired).
Always HTTP 200, except 429 for too many wrong codes from one address.

Downloads: `/dl/{CODE}/mac` gives `PatchIn K7QX4M.zip`, containing `PatchIn K7QX4M.app`.
`/dl/{CODE}/windows` gives `PatchIn-K7QX4M.exe`. The app reads the code from its own file name, so the person
normally types nothing. There is no iPhone, Android or Linux app: someone opening the link on a phone must
be told to open it on the computer that needs fixing (offer copying or sharing the link).

`signed:false` means the system warns before the first launch:
- Windows: "Windows protected your PC" → More info → Run anyway.
- macOS 15+: the first open is blocked → System Settings → Privacy & Security → Open Anyway.
- If `signed:true`, do not show those steps.

On the Mac the zip must be opened first, unless Safari already did it.

`index.html` is for people who arrive without a link: what PatchIn is, a field to enter a code (goes to `/{CODE}`),
and a short scam warning: only continue if you asked someone you know for help.

## 2. Helper app — `internal/helper/ui/`

The app runs on the person's computer, starts a web server on 127.0.0.1 and opens it in their default browser.
`/?t=TOKEN` → `index.html`, `/assets/*` → `assets/*`. Send the token on every API call: header `X-Patchin-Token`, or
`?t=` for the EventSource. Keep `t` in the page URL so a reload works.

**Closing the page ends the session** (after a 15 second grace period for reloads). Say so on the connected screen.

`GET /api/events?t=TOKEN` is an EventSource. Each message is the full state:
```json
{"phase":"start","code":"K7QX4M","operator":"Alex","computer":"Anna-MacBook","os":"macOS 15.2",
 "until":"2026-12-16T15:04:05Z","askEach":false,"error":"","endReason":"",
 "items":[{"id":"a1b2","time":"2026-12-16T14:10:00Z","kind":"exec","why":"Check the network settings",
   "cmd":"ipconfig /all","path":"","size":0,"admin":false,"rollback":"","state":"done","status":"ok","exit":0,"ms":420,"error":""}]}
```
`phase`:
- `start`: not allowed yet. `code` may be empty (file was renamed) and must then be typed. `error` may explain a refused
  code (already used, expired, ended, no internet); the person can correct the code and try again.
- `connecting`: Allow was clicked, first connection in progress.
- `connected`: access is live until `until`.
- `reconnecting`: access is still allowed, the network dropped, retrying automatically. Common while a VPN is being fixed.
- `ended`: over. `endReason` is a human sentence fragment such as "you stopped it", "the time was up", "closed by the helper".
  The app quits itself; the person can close the page and delete the download. When the EventSource dies after `ended`, keep showing this screen.
  If it dies in any other phase and does not come back within a few seconds, show that the app has closed and access is over.

`items` is oldest first. `kind`: `exec` (run a command), `put` (save a file here), `get` (copy a file from here).
`state`: `asking` (waits for the person), `running`, `done`. `status` when done: `ok` (it ran; `exit` ≠ 0 means the command reported a
problem, which is often normal), `denied`, `timeout`, `cancelled`, `error`, `rolled_back` (it cut the connection, so it was undone).
`why` is a plain-language reason and may be empty. `cmd` may be long and multi-line. `admin`: the system will ask for a password or approval.
All item text is untrusted: insert with `textContent` only.

POST endpoints (JSON body, reply `204`, or `400 {"error":"..."}`):
- `/api/allow` `{"code":"K7QX4M","minutes":60,"askEach":false}`: minutes is 30, 60 or 240; default 60.
- `/api/ask-each` `{"askEach":true}`: can be switched at any time while connected.
- `/api/decide` `{"id":"a1b2","allow":true}`: answers an item in state `asking`.
- `/api/stop` `{}`: ends access immediately and kills whatever is running.

What the person must understand before Allow, in plain words: they are giving `operator` access to this computer, which means running
commands, reading and copying files and making changes with the same access they have themselves; that they can watch every step here
and stop at any moment; and that access ends by itself. `askEach` is the choice to approve every step first.

Copy rule, for both UIs: frame it as giving access to `operator`. Do not mention AI, assistants or Claude. Do not claim either that a
person is typing the commands: describe what the access allows, not who or what performs each step.

## 3. Icon — `build/icon.png`

1024×1024 PNG with transparency, used for both the Mac and Windows app icon. Must be recognisable at 16×16.
