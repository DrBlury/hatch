# What if the client loses the first response?

A depot accepts a return for two cases at 1,299 cents each and a cable at 582 cents. The receiving desk sees a dropped connection. It needs to retry without granting a second credit.

[Hatch](../../README.md) generates the service from [this OpenAPI operation](openapi.yaml). [APIWeaver](https://github.com/DrBlury/apiweaver/tree/v1.0.0) validates the request. [Protoflow](https://github.com/DrBlury/protoflow/tree/v1.0.0) records the submission and delivers a copy to each of two named subscriptions. The [accounting consumer](accounting.go.example) increments depot totals. The [audit consumer](journal.go.example) appends an independent record with the original submission ID.

## Run the experiment

Use Linux or macOS, Bash, Go 1.26+, Python 3.10+, Docker Compose v2 and Hatch v1.0.0. Run the following from the root of an extracted native archive.

```sh
HATCH_BIN="$PWD/hatch" python3 -B examples/returns/check.py
```

From a source checkout, run `task returns` to build and use that revision. The [test client](check.py) creates a temporary project and a private Compose database on a loopback port. It stops only its own application processes, removes its Compose project and volume, then discards the generated files. The first run may download Go modules and the PostgreSQL 16 Alpine image.

| Step | What the check requires |
| --- | --- |
| 1. Reject invalid attempts | A dashboard reader token gets HTTP 401. Zero quantity gets 400. Neither consumes a request key. |
| 2. Lose the reply | A local gateway sees the real HTTP 202 and closes the client socket. After the API is killed, both deliveries are still in PostgreSQL. |
| 3. Retry after replacement | The same request and key return the original `Hatch-Submission-ID` with `Idempotency-Replayed: true`. |
| 4. Reuse the key incorrectly | A change to the depot, inspected flag, desk header or ticket returns 409. |
| 5. Check the records twice | Across two fresh processes the result stays at **one credit, three units, 3,180 cents and one audit row**. Both queues drain and the dead-letter table is empty. |

## Adapt it

To keep a copy of the generated code, run [build.sh](build.sh) from a directory without a `returns` subdirectory. Set `HATCH_BIN` to an absolute CLI path if necessary. This step builds the project and runs Go tests. It does not start PostgreSQL. Before sending traffic, create the two application tables from [schema.sql](schema.sql) in a disposable development database. The isolated `hatch try` runner cannot commit these SQL handlers.

For your own API, [review the import](../../docs/API_IMPORT.md#give-two-teams-the-same-submission), adapt validation and implement both handlers. The two effects commit in **separate** transactions. Each handler shares its transaction with the inbox entry for that delivery. The tables deliberately allow a repeated effect to show up in the totals.

The test assumes one authenticated application principal, the same request key, retained inbox records and a surviving database. It records an internal credit in cents. It never calls a payment provider. A new key can admit another return for the same ticket. Before deploying, define business uniqueness, tenant authorization, database migrations, retention and [external reconciliation](../../docs/DESTINATIONS.md).
