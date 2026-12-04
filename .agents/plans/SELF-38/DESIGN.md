# SELF-38 design: workload places

Accepted by the owner on 2026-12-04 (see [ISSUE.md](ISSUE.md)). The firmware treats a place code
as an opaque label from the manifest. It never decides which places a device may run: the server
decides, the gateway relays, the firmware converges.

## Manifest schema 6

Schema 5 plus two members. Schema: [workload-release-v6.schema.json](workload-release-v6.schema.json),
vectors: [workload-release-v6.vectors.json](workload-release-v6.vectors.json).

- `services.<name>.place`: optional code `^[a-z][a-z0-9_]{0,31}$`. A service without a place always
  runs.
- `default_places`: required array of at most 8 unique codes, each the place of some service. A new
  enrollment starts with it. It may be empty.
- The Device API client service has no place.
- A service without a place depends only on services without a place. A service with a place
  depends only on services without a place or of the same place. Selecting any subset of places
  therefore leaves every dependency of a running service running.

Schemas 4 and 5 stay accepted unchanged; their generations stay byte-identical. A release without
places runs every service whatever the selection says.

## Selection record

`/var/lib/agent-firmware/enrollment/places.json`, mode 0600, next to the enrollment record:

```json
{"schema_version": 1, "places": ["beta"]}
```

- At most 16 sorted unique codes of the place pattern. Codes the release does not declare are kept
  and ignored, so a later release can use them before the server sends the selection again.
- A new enrollment writes the release default before the enrollment directory is published, when
  the release declares at least one place. Unenroll and decommission remove the directory, so the
  next enrollment starts from the default again. Re-enrollment after a lost identity keeps the
  enrollment and its selection.
- No record means the enrollment predates places: every service runs. The first `PUT` creates it.
- Only `serve` writes the record after enrollment. It does not take the configuration writer lock,
  which a convergence cycle holds for minutes; it writes atomically into the opened enrollment
  directory, so a write that races with removal lands in the removed directory and is discarded.
  A mutex serializes writers inside the service.
- The installer backs up only the enrollment record, so a rollback keeps the current selection.

## Device API

Capability `urn:agent-firmware:device-service:workload-places:v1`. Only the link client can call it,
as for every Device API route.

`GET /v3/workload/places` and `PUT /v3/workload/places` with `{"places": [...]}` return:

```json
{"selected": ["alpha", "beta"], "active": ["beta"], "state": "converging"}
```

- `selected`: the stored codes; without a record, every place the release declares.
- `active`: the places of the last successfully applied stack (sorted). A failed cycle rolls the stack
  back, so the previous value stays.
- `state`: `applied` when the effective selection (selected codes the release declares) equals
  `active` after a successful cycle; `failed` when the last cycle for that effective selection
  failed; otherwise `converging`.

`PUT` validates the body (strict object, at most 16 unique codes of the pattern), stores the
selection, wakes the supervisor and replies without waiting: 202 for a new selection, 200 when it
equals the stored one. Failures: `400 invalid_request`, `409 not_enrolled` (no enrollment or removal
pending), `503 state_unavailable` (retryable).

## Convergence

Each cycle builds the stack from the release and removes the services of places outside the
effective selection. The existing executor then retires containers whose role left the stack
(policy off, stop, remove after commit) and creates missing ones in dependency order; volumes
are untouched. The gateway is never restarted by a place change because dependencies only point
towards services outside places.

An interrupted operation may be recovered against a stack whose selection changed. Recovery
therefore identifies a journal entry by its role, name and labels, not by the presence of its role
in the current stack.

## Diagnostics

`workload_places` service events, without identifiers:

| Outcome | When | Fields |
| --- | --- | --- |
| `applied` | a cycle converged on a new effective selection | `places`, `ignored` |
| `unchanged` | `PUT` repeated the stored selection | `places` |
| `rejected` | `PUT` was refused | `reason` |
| `failed` | a cycle failed for a new effective selection, once per reason | `places`, `reason` |

A full event queue drops events and reports `workload_places_events_dropped` with the cumulative
`dropped_count`, as for link events.

## Alternatives rejected

- A default place code in the firmware: the firmware would know what a workload does.
- Synchronous `PUT`: pulling images and health checks exceed the Device API request budget.
- The selection in the device record: it is a server decision for one enrollment.
- Dropping unknown codes: after a release update the device would wait until the server sends the
  selection again.
- Pulling dependencies across places automatically: hidden coupling between places.

## Risks

- A selected place whose service cannot start fails every cycle until the server changes the
  selection; previous containers stay through rollback. A failed cycle still opens the link to a
  running client that matches its spec, so the server can relay another selection after a
  service restart.
- A downgrade to a firmware without this feature refuses `decommission` while `places.json` exists
  (its strict directory check). Rollback during an update keeps the file as well. Reinstalling the
  current firmware or removing the file resolves it.
- The gateway must stay healthy when a service of an unselected place is absent
  (agent-workloads#78).
