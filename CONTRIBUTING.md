# Contributing

Thanks for helping. Bug reports, fixes and small features are welcome.

## Reporting

- **Bugs:** open an issue with your OS, the LatchAdmin version (`latchadmin --version`), the game and what you expected. Console lines help; remove tokens and keys first.
- **Security problems:** don't open an issue. See [SECURITY.md](SECURITY.md).

## Working on the code

```sh
cd ui && npm ci && npm run build && cd ..
go build -o latchadmin ./cmd/latchadmin
./latchadmin --data ./dev-data --host 127.0.0.1
```

For the interface, run `npm run dev` in `ui/` too: it serves on port 5190 with hot reload and sends `/api` to the panel on `127.0.0.1:40120` (or `LATCHADMIN_URL`).

Before sending a pull request:

```sh
gofmt -l .        # prints nothing
go vet ./...
go test ./...
cd ui && npm run build
```

## Ground rules

- **The network allow-list stays small.** A new outbound host in [`internal/netx/netx.go`](internal/netx/netx.go) needs a reason in the pull request, and a line in SECURITY.md. The only connection outside it is the database setup in [`internal/dbsetup`](internal/dbsetup/dbsetup.go), which needs every permission.
- **Nothing a remote server answers is run.** Version numbers and flags from Latch or MafiaHub are data; downloads come only from the allow-listed hosts, panel updates install only with a valid signature, and the Visual C++ installer runs only when Microsoft signed it.
- **Telemetry doesn't grow quietly.** A new field sent to Latch goes into [docs/TELEMETRY.md](docs/TELEMETRY.md) in the same pull request.
- **Every new action has a permission.** Add it to [`internal/perms`](internal/perms/perms.go) and check it in the route.
- **Text comes in every language the panel speaks.** Interface strings live in `ui/src/locales/` in eight files (`en`, `de`, `es`, `fr`, `it`, `pt`, `ru`, `tr`) with identical keys; a new string goes into all eight. Discord texts (`internal/notify`) and in-game restart warnings (`internal/bridge`) come in English and Turkish.

By contributing you agree that your work is released under the [MIT license](LICENSE).
