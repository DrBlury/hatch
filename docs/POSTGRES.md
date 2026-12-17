# Upgrade and verify a PostgreSQL service

Use this guide for a **shared** service or a **Kubernetes** release. Start in the generated service directory with the matching Hatch CLI. A new CLI cannot upgrade handwritten handlers, a running worker or an old chart by itself. [Compare the generated files first](UPGRADING.md).

**Shared server.** Use `cluster migrate`, `cluster grants`, `cluster preflight --database-only` and `cluster retention`. Prepare the owner and runtime login files below. The bare `hatch cluster` command, connection budget and Secret file helpers require a Kubernetes chart.

**Kubernetes.** Prepare the Secret files too. Use the same context, namespace, values and credential references for preflight and installation.

| Question | Command | Changes the target? |
| --- | --- | --- |
| What do I need to provision? | `hatch cluster` or `hatch cluster --budget 64` | Offline estimate for Kubernetes |
| Is the file complete? | `hatch cluster --check ../service.env` | Offline format check for Kubernetes |
| What schema is pending? | `hatch cluster migrate --database-file ../owner.env` | Reads the selected writer |
| Which permissions does the runtime need? | `hatch cluster grants --role orders_app` | Prints SQL for review |
| Is this deployment ready to try? | `hatch cluster preflight` with the flags below | Reads PostgreSQL and checks the chosen Kubernetes namespace |
| What would a retention policy affect? | `hatch cluster retention --database-file ../app.env` | Counts only |

Only `migrate --apply` issues schema changes. The examples below use operator-supplied names. For [OIDC access](OIDC.md), check recovery coverage separately with `hatch cluster --for oidc --check ../oidc.env --json`. Review `topics_without_replay_grant` with the owning teams before enabling automatic holds or recipient review. Use one database per service and environment, with `public` as the current application schema and `protoflow` for shared queue state. Use fresh private files **outside the checkout**. Keep hostnames, tokens, private keys and real connection strings out of Git, logs and shell history.

## 1. Prepare separate identities

- Give the migration login permission to create the schema, tables and indexes and to alter the existing objects. It never belongs on the application pods.
- Create a dedicated service login with `CONNECT` and no administrative role flags. For KEDA, create a second restricted login in the same database. Restrict who can create objects on the application search path. Review existing and inherited [PostgreSQL grants](https://www.postgresql.org/docs/16/sql-grant.html).
- A `--database-file` contains exactly one line, `DATABASE_URL=postgres://...`. A `--service-file` is the full file created with `hatch cluster --init ../service.env`. For [OIDC](OIDC.md) use `--oidc` when preparing that file and supply the separate login policy. The two file options are mutually exclusive.
- Use regular files, owner-only permissions (`chmod 600` on Unix), unquoted values and a single explicit host, database, login, percent-encoded password and `sslmode=verify-full`. Use an editor or secret manager. A sample shape is `postgres://orders_app:PASSWORD@db.example.org:5432/orders?sslmode=verify-full`. Live checks deliberately reject extra connection options beyond `sslmode`, `sslrootcert`, `application_name` and `connect_timeout`. Unset ambient PostgreSQL service, credentials, trust and options variables.
- For private roots, pass `--ca ../db-ca.crt` on every live command. For Kubernetes also set `databaseCA` to the ConfigMap name containing `ca.crt` and include `&sslrootcert=/etc/hatch/db/ca.crt` in the pod connection string. A local tunnel can use `--via 127.0.0.1:15432`. This changes only the TCP destination. Keep the original database DNS name in the URL for certificate verification. The examples below use system trust.

## 2. Review and apply one migration

Take a consistent, restorable backup first. Pause old writers, background jobs and external publishers. Drain their transactions. Disable autoscaling during the cutover. Preserve the old image, migration tool and configuration. Run the new CLI from the **matching service**, with the original project name.

```sh
hatch cluster migrate --database-file ../owner.env
# Review the steps, hashes and target independently. Paste the displayed digest.
hatch cluster migrate --database-file ../owner.env --apply "$REVIEWED_DIGEST"
hatch cluster migrate --database-file ../owner.env
```

An empty database and a legacy database can both have pending steps. Inspect [the emitted application plan](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/dbplan/plan.go) and [the queue migrations](https://github.com/DrBlury/protoflow/blob/v1.0.0/docs/postgres-upgrades.md). Hatch binds the plan to the endpoint, current database, login, service and enabled components. A DNS name can still point to a different physical server. Verify the destination yourself.

Apply rechecks the digest under advisory locks and commits the queue, storage, delivery ledger and applicable sales or command tables in one transaction. Schema history, required columns and unique keys are checked. Custom tables, trigger behavior, data quality and every possible type or index change remain your responsibility. A changed plan requires another review. After a lost connection inspect again before retrying. If a legacy relation is incompatible, repair it through a reviewed migration on a restored copy first. Never edit history or delete pending rows just to make a check green. Use `--timeout 2m` if the default 45 seconds is too short. The maximum is five minutes.

## 3. Grant runtime access

```sh
hatch cluster grants --role orders_app > ../grants.sql
# For both KEDA and individual operator accounts, use this variant.
hatch cluster grants --role orders_app --scaler-role orders_scaler --oidc > ../team-grants.sql
```

Choose the variant matching the deployment. Review **one** file with the DBA and apply it through your normal database change process. The output covers generated tables, sequences, the general record store and columns needed for retention counts. It includes a [row-lock permission](https://www.postgresql.org/docs/16/sql-select.html) for OIDC session cleanup and only three message columns for the optional scaler. It never creates users, sets passwords or revokes stale access. Add grants for custom SQL. Regenerate after adding a subscription, a feature or a migration. Check permissions inherited through group roles and `PUBLIC`.

For managed rollouts use `transactions.requireSchema: true` in the chart, or `HATCH_REQUIRE_SCHEMA=1` in the shared runtime. Replicas then refuse a pending schema. The development default permits automatic migration when a login has the required rights. Leave that login out of production.

## 4. Check the actual target

For a shared service, put the **runtime** login in `../app.env` and run the first command. For Kubernetes prepare the namespace, Secrets and trusted ConfigMaps first. Use the same values file for both preflight and Helm.

```sh
hatch cluster preflight --database-only --database-file ../app.env
hatch cluster preflight --context staging --namespace orders \
  --service-file ../service.env --values ../staging.yaml
```

This example selects three workers and a pre-migrated database. Replace the sample repository and tag with your own image or use a digest. A full Kubernetes check requires an image reference.

```yaml
image:
  repository: registry.example.org/team/orders
  tag: v1.0.0
transactions:
  requireSchema: true
worker:
  replicas: 3
  scaling:
    mode: fixed
```

- **Connection and schema.** Checks [TLS](https://www.postgresql.org/docs/16/monitoring-stats.html), the login, the writer, [local commit settings](https://www.postgresql.org/docs/16/runtime-config-wal.html), migration history, service grants and sequences. This snapshot cannot prove that every new connection reaches the same server or that a promoted replica has received every commit.
- **Headroom.** Compares the configured pools, peak replicas and one surge per applicable deployment against [server reservations](https://www.postgresql.org/docs/16/runtime-config-connection.html), [role](https://www.postgresql.org/docs/16/catalog-pg-authid.html) and [database](https://www.postgresql.org/docs/16/catalog-pg-database.html) limits. Existing clients already count. Use `hatch cluster --budget 35 --yaml` for a copyable sizing example. Replace 35 with the capacity reserved for your rollout. Merge changed keys into your existing values, then recheck the complete file. An empty mapping means the generated defaults already fit. `--reserve` leaves five more connections free by default. Allow separately for slow termination, other jobs and KEDA. A shared check budgets one process. Plan for all shared replicas.
- **Routing.** Checks the chart input list, [named queues](WORKFLOWS.md), conflicting pending and dead deliveries at subscription cutover, and abandoned clock topics. Drain and reconcile the old topology before switching. Keep publisher traffic paused until every consumer is ready.
- **Kubernetes.** Requires an explicit context and namespace. Checks namespace state, selected [create permissions](https://kubernetes.io/docs/reference/kubectl/generated/kubectl_auth/kubectl_auth_can-i/), required nonempty Secret keys, [image pull Secret types](https://kubernetes.io/docs/concepts/containers/images/#specifying-imagepullsecrets-on-a-pod) and referenced CA material. `kubectl` requires read access to those Secrets. Hatch receives only key names. It cannot prove the credentials in the cluster match local files. For OIDC set `operations.oidc.enabled` and validate the policy with `hatch cluster --for oidc --check ../oidc.env`.
- **Autoscaling.** For `queue` or `idle` supply `--scaler-file ../scaler.env`. The check verifies [KEDA](https://keda.sh/docs/2.21/scalers/postgresql/) resources and external metrics access and runs the generated count query as a distinct restricted login. Verify operator networking, its trust store and a complete scale cycle separately.

`--database-only` never calls kubectl. Kubernetes checks merge the generated chart defaults and one plain YAML override mapping. Avoid aliases, custom tags, nulls and additional `--set` overrides. Always inspect the rendered manifest. Preflight cannot validate admission controls, every upgrade permission, the image, pod egress, readiness, external provider access, or your authorization rules. A failed check exits nonzero. Add `--json` for a machine-readable report.

## 5. Restore and verify before resuming

Use a **new isolated database**. Prevent outbound calls and do not connect production clients. Preserve the original database. For a logical drill with operator-managed PostgreSQL connection profiles, use a protected backup directory, a trusted [pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html) archive and [pg_restore](https://www.postgresql.org/docs/16/app-pgrestore.html) into a fresh empty database with the required roles already present.

```sh
umask 077
pg_dump --format=custom --file=../orders.dump 'service=orders_backup'
pg_restore --exit-on-error --single-transaction --dbname='service=orders_drill' ../orders.dump
```

1. Recheck migrations, database permissions and bindings using the restored endpoint and fresh private inputs. Restore the **whole** service together, including business tables, sequences, receipts, pending messages, subscription catalog, workflows, inbox, dead letters, journal, operator sessions, audit and external delivery records. Restrict access to restored operator data and invalidate any sessions that should no longer work.
2. With recipients isolated, retry an old key with identical input. Confirm the original response and unchanged financial or inventory totals. Change the input under that key and require a conflict. Complete a pending message and confirm one downstream outcome per subscriber.
3. Reconcile all admissions and external effects after the backup point against authoritative logs. An older restore can forget acknowledged requests, a charge, a completed delivery or a canceled timer. A schema rollback alone cannot undo those effects. Resume one writer only after reconciling the gap. Test your provider's actual failover and point-in-time recovery procedures.

For a reproducible local exercise with Docker, run this from the Hatch repository. It makes a real backup, restores into another database and tests the generated service with the printed grants.

```sh
HATCH_TEST_STORES=postgres go test -count=1 -v -timeout=10m \
  -run '^TestClusterRecoveryStack$' ./internal/commands
```

## 6. Measure retention without removing protection

```sh
hatch cluster retention --database-file ../app.env --older-than 720h --json
```

The age filter applies to inbox identities. Pending, held, dead, workflow, journal, audit and delivery counts describe the entire snapshot. Unknown legacy identities remain protected. The query may scan large tables. Test its cost on a restored copy. There is **no automatic deletion** and no safe age inferred from the counts. Keep identity records through the longest client retry, dead-letter, provider reconciliation and restore windows. Coordinate retention of payloads and private records with your own requirements.
