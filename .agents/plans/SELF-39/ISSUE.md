# SELF-39: Renewed enrollment reports user data as created

## Metadata

- Type: Bug / enroll command output
- Status: Validating (fixed and unit-tested; not yet in a release)
- Size / risk: Small / low (output only)
- Builds on: [SELF-30](../SELF-30/DESIGN.md), [SELF-32](../SELF-32/ISSUE.md)

## Problem

`enroll` on a device with an existing binding renews it and prints
`{"state":"enrolled","enrollment":"renewed","user_data":"created"}` when the
binding was first created without existing volumes. A renewal does not check
or create volumes; `user_data` repeated the `attached_user_data` flag stored at
the first enrollment. The output suggests the data was recreated although the
volumes and containers were untouched.

## Desired Outcome

A renewal reports `user_data: "kept"`. A new binding still reports `created` or
`attached` from its volume check.

## Acceptance

- [x] A renewal prints `user_data: "kept"` whatever the stored flag says.
- [x] A new binding keeps `created`/`attached`.
- [x] README describes the values.

## Evidence

Local, macOS arm64, 2026-12-18: the renewal cases in
`cmd/agent-firmware/reenroll_test.go` failed with `attached` before the change
(their binding stores `attached_user_data: true`) and pass with `kept`;
`go test ./...`, `go vet ./...`, `CGO_ENABLED=0 go build ./...`,
`git diff --check` and `gofmt -l .` pass.

Not proven: the output on a host; it ships with the next firmware release.
