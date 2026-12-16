# PatchIn

Fix a friend's or client's computer without asking them twenty questions. You send a link, they open one small app and
give access for an hour, and you work on the computer from your own server's command line. They see every step and can stop at any moment.

Works with Mac (12 or newer) and Windows (10 or newer). Nothing is installed on their computer, and they do not need
to change a router or firewall: the app connects out over HTTPS.

## Use it

```
$ patchin new "Anna, printer"
https://patchin.example.com/K7QX4M
$ patchin wait K7QX4M                         # returns when access is given
$ patchin exec K7QX4M --why "Check the network" -- ipconfig /all
$ patchin exec K7QX4M --why "Change DNS" --rollback "..." -- "..."
$ patchin push K7QX4M fix.ps1 Downloads/fix.ps1
$ patchin end K7QX4M
```

`patchin help` lists everything. Commands run in PowerShell on Windows and zsh on Mac.
`patchin support CODE` starts an isolated support session: tools for that one computer and none for your own machine.

## How it is kept safe

- Nothing runs until the person gives access in the app, and the app always shows what is happening. There is no silent mode.
- A link works once, on one computer, and expires after 24 hours if unused. Access ends after 30 minutes, 1 hour or 4 hours,
  when the person stops it, or when they close the page. Stopping also kills what is running.
- They can choose to approve every step. `--ask` requires approval for one step. Admin rights always go through the
  system's own prompt; PatchIn never sees a password.
- `--rollback` undoes a command by itself if the computer loses contact afterwards, for example while fixing a VPN.
- The operator API listens on loopback only and needs a token. Each session also has its own token that opens nothing else.
- The relay logs commands and result codes, not output.

**Whoever controls the relay controls the computers connected to it.** Protect that server. Output from a computer you
are fixing is untrusted input, especially if an automated tool reads it.

## Run your own

You need a Linux server, a domain and a TLS proxy ([example for Caddy](deploy/Caddyfile.example)).

1. Set the default `server` address in `cmd/patchin-helper/main.go` to your domain and push a `v*` tag. GitHub Actions tests
   on all three systems and publishes the apps.
2. Create `/etc/patchin/patchin.env` (mode 600):
   ```
   PATCHIN_URL=https://patchin.example.com
   PATCHIN_OPERATOR=Alex
   PATCHIN_OPERATOR_RU=Алекс
   PATCHIN_LISTEN=127.0.0.1:3400
   PATCHIN_TOKEN=<openssl rand -hex 32>
   ```
   and put the same token in `~/.config/patchin/token` (mode 600) for the `patchin` command.
3. Run `deploy/deploy.sh v0.1.0`.

### Signing the Mac app

Without these repository secrets the app is built unsigned and macOS asks for extra steps on first launch:
`MACOS_CERT_P12` (a Developer ID Application certificate, base64), `MACOS_CERT_PASSWORD`, `APPLE_API_KEY_P8`,
`APPLE_API_KEY_ID`, `APPLE_API_ISSUER`.

## Layout

`cmd/patchin-helper` the app · `cmd/patchin-server` the relay · `cmd/patchin` the operator's tool ·
`internal/e2e` tests that run all three together · [`docs/ui-contract.md`](docs/ui-contract.md) what the two UIs build on
