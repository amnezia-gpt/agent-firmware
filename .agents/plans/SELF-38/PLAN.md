# Plan for SELF-38

- Issue: [ISSUE.md](ISSUE.md)
- Design: [DESIGN.md](DESIGN.md)
- Branch: `codex/self-38-workload-places`
- Phase: Validating
- Route: ready-for-implementation

## Implementation Tasks

1. [x] Manifest schema 6 in `internal/workloadrelease`: `place`, `default_places`, place rules,
   `Places()`. Test v4/v5 unchanged, v6 accepted, each rule rejected. Write the v6 JSON schema and
   vectors.
2. [x] Selection record in `internal/configuration`: read/validate `places.json`, write the release
   default in a new enrollment, `Store.SetPlaces` without the writer lock, decommission accepts the
   file. Test legacy, default, reset, removal race, corrupt record.
3. [x] Stack selection in `internal/workload`: filter services by the effective selection; recover
   journal entries whose role left the stack. Test filtering and recovery after deselection.
4. [x] Device API route and capability in `internal/deviceapi` behind a `Places` interface. Test
   methods, body validation, status codes, unchanged/new replies.
5. [x] Service wiring in `cmd/agent-firmware` and `internal/supervisor`: wake channel, place service
   with status and `workload_places` events, filtered stack in every cycle. Test PUT→wake→apply,
   failure keeps `active`, events.
6. [x] Documentation: `docs/device-api.md`, lifecycle notes, release README if it names schema
   versions.
7. [x] `go test ./...`, `go vet ./...`, `CGO_ENABLED=0 go build ./...`, `git diff --check`.
8. [x] Pin workload v0.12.0 (schema 6).
9. [ ] Live check on a disposable host with the pinned v6 release.

## Design changes during implementation

- The selection does not enter the stack generation. Recovery instead identifies a journal entry
  whose role left the stack by its role, name and labels (`operationSpec`), which also covers a
  release that drops a service between an interruption and its recovery.
- A failed cycle opens the link to a verified client, so a selection whose service never becomes
  healthy cannot cut the server off after a service restart.

## Validation

See [ISSUE.md](ISSUE.md#evidence). Remaining: task 9.
