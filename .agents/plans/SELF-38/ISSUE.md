# SELF-38: Workload places chosen by the server

## Metadata

- Type: Feature / manifest, Device API, configuration
- Status: Validating (implemented and unit-tested; live host check pending; workload v0.12.0 with schema 6 pinned)
- Size / risk: Medium / medium (the server can now change which containers run)
- Builds on: [SELF-21](../SELF-21/DESIGN.md), [SELF-24](../SELF-24/DESIGN.md),
  [SELF-37](../SELF-37/ISSUE.md) (manifest v5)
- Companion delivery: amnezia-gpt/agent-workloads#78 (gateway and manifest generator). The server
  side is tracked outside this repository.
- Design: [DESIGN.md](DESIGN.md)
- Plan: [PLAN.md](PLAN.md)

## Problem

Every enrolled device runs every service of its workload release. The server must be able to
choose which groups of services ("places") a device runs. The workload release defines the set of
places, and it is open. The firmware must not learn what a place means.

## Desired Outcome

A workload release groups its services into places. The Device API client (the gateway) relays the
server's selection; the firmware keeps it per enrollment and converges the stack to the services of
the selected places. Services outside any place, the gateway among them, always run.

## Owner Decisions (2026-12-04)

1. The release declares its default selection (`default_places`); the firmware holds no place code.
2. `PUT` is asynchronous; `GET` reports the selection, the active places and the convergence state.
3. The selection lives next to the enrollment record and resets with a new enrollment.
4. Unknown codes are kept and ignored until a release declares them.
5. The schema forbids dependencies across places.

An empty selection is a normal state: only services outside places run.

## Scope

In scope: manifest schema 6, the selection record, `GET`/`PUT /v3/workload/places`, convergence,
`workload_places` diagnostics, documentation, schema and vectors for the workloads generator.

Out of scope: deciding which places a device may run (the server decides), gateway behaviour.

## Acceptance

- [x] Manifests 4, 5 and 6 parse; `place` and `default_places` exist only in 6; the place rules
  (client without place, no cross-place dependencies, defaults name declared places) hold.
- [x] A new enrollment under a release with places stores the release default; an enrollment without
  a stored selection runs every service; a new enrollment after unenroll resets the selection.
- [x] `PUT` validates and stores a selection without waiting for convergence and wakes the supervisor;
  `GET` reports `selected`, `active` and `state`; the capability is advertised.
- [x] Convergence starts missing services in dependency order, stops and removes services of
  deselected places, keeps their volumes and never touches services outside places.
- [x] An interrupted operation is recovered after the selection changed.
- [ ] Restart and release update apply the stored selection; installer rollback does not restore it.
- [x] `workload_places` events report `applied`, `unchanged`, `rejected`, `failed` with codes and a
  reason and nothing else.
- [ ] Live check on a disposable host with a v6 release: select, deselect, restart.

## Next Action

Workload release v0.14.0 (schema 6) is pinned for firmware v0.12.0. Run the live check on a
disposable host: select, deselect, restart.

## Evidence

Local, macOS arm64, 2026-12-04: `go test ./...`, `go vet ./...`, `CGO_ENABLED=0 go build ./...`,
`git diff --check` and `gofmt -l .` pass.

- `internal/workloadrelease`: v4, v5 and v6 vectors (17 v6 rejections), place listing, empty
  defaults, unchanged v4 canonical encoding.
- `internal/configuration`: default on new enrollment, no record for a release without places
  (every place effective), sorted storage with unknown codes kept and ignored, invalid
  selections, missing enrollment, pending removal, corrupt records, reset after a new
  enrollment, decommission directory check.
- `internal/workload`: selection keeps services outside places and all volumes; recovery of an
  unfinished create whose place was deselected and of a retirement whose place was selected again.
- `internal/deviceapi`: route, capability, strict body, methods, 200/202, 400/409/503.
- `internal/supervisor`: a wake starts the next cycle before the interval.
- `cmd/agent-firmware`: place service states `converging`/`applied`/`failed`, wake on change only,
  events and their bounded fields, empty selection, narrowing without a service.
- `validate-release` accepts the current v5 pin and the v6 fixture for linux/amd64 and
  linux/arm64; `validate` accepts the v6 fixture with the fixture profile.

Not proven: Docker convergence with real containers, the link after a failed cycle (needs a
real engine), restart and update on a host, installer rollback keeping the file (by
construction: the installer backs up only `profile.json`).

Pin, 2026-12-04: the published workload v0.12.0 manifest (schema 6) passes `validate-release`
and the `WORKLOAD_PUBLISHED_MANIFEST` byte comparison in `scripts/build-release.sh`; its place
code pattern matches this repository's.
