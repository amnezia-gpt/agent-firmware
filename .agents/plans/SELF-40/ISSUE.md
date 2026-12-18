# SELF-40: Name the cause of a failed Docker preflight

## Metadata

- Type: Bug / installer and supervisor diagnostics
- Status: Validating (implemented and unit-tested; released in firmware v0.12.4)
- Size / risk: Small / low (error codes only)

## Problem

The installer's preflight inspects the engine and downloads the workload
images. Every failure without its own code, including an unreachable engine, a
failed image download and a download that exceeded its time limit, was reported
as `docker_prerequisite_failed`. A user on a host whose engine could not reach
the image registry saw only that code; the cause needed manual inspection.

## Desired Outcome

The installer reports `engine_unavailable`, `engine_timeout`, `engine_failed`,
`workload_image_pull_failed` or `workload_image_pull_timeout`. The service's
cycle reports the two image codes as well. `docker_prerequisite_failed`
remains for errors without a code.

## Acceptance

- [x] A failed download reports `workload_image_pull_failed`; one that exceeds
  its limit reports `workload_image_pull_timeout`; a connection failure during
  a download reports `engine_unavailable`.
- [x] The installer passes these codes and the engine codes through.
- [x] The supervisor names the image codes in `failed` events.
- [x] README lists the codes and the manual pull check.

## Evidence

Local, macOS arm64, 2026-12-18: new tests in `internal/dockerengine`
(failed and timed-out pull), `internal/installer` (each code passes through)
and `internal/supervisor` failed before the change and pass after it;
`go test ./...`, `go vet ./...`, `CGO_ENABLED=0 go build ./...`, `gofmt -l .`
and `git diff --check` pass.

Not proven: the codes on a host with a blocked or slow registry (firmware v0.12.4).
