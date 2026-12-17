# Individual operator accounts

Use OpenID Connect (OIDC) when support staff need different access by topic or you need to know who approved a replay. One sign-in opens the Protoflow console, including the [recipient delivery review](DESTINATIONS.md) when configured. Your application API keeps its own authentication. The console has its own hostname and policy.

| Choose | Who can inspect | Who can change the queue |
| --- | --- | --- |
| `--operations off` | No protected queue console | Nobody through the console |
| `--operations read` with OIDC | Accounts with a matching read grant | Nobody, even if a policy contains a replay grant. That policy fails validation |
| `--operations replay` with OIDC | Accounts with a matching read or replay grant | Only accounts with a replay grant for that topic |
| Default token login with read or replay enabled | Anyone with a valid operator token, across the service | Anyone with the replay token. Audit identifies the shared role |

Start with read access. Add replay only after you know how to check for previous side effects. Generating a replay-capable service still lets you start with **only read grants**.

## Start with your own topics

Use a service generated with `--target kubernetes` and an enabled dashboard. If you already have one, run `hatch cluster --oidc --json` from its root to see input names. For a new service, this example creates a business API and two independent inputs.

```sh
hatch init packing --target kubernetes --template minimal --with-api --operations replay
cd packing
hatch api add-resource Batch --path /batches --properties ref:string:required:nonblank --publish packing.batch
hatch add Record --type json --consume packing.batch
hatch add Label --type json --consume packing.label
hatch cluster --oidc --json
```

Use the generated project name, here `packing`. The Helm release, database name and `APP_NAME` do not change this policy identity. Dedicate one database to this service and environment. All dashboard replicas must use the same policy and PostgreSQL queue. A service name alone cannot isolate two applications sharing a queue.

## Register the console

1. Give the console a dedicated HTTPS origin, for example `https://ops.example.com`. Serve the entire console at `/`. Keep other applications and untrusted scripts off this origin.
2. Register a confidential web client with your identity provider. Set its exact redirect URI to `https://ops.example.com/api/auth/callback`. Enable authorization code, S256 PKCE, a signed ID token and a client secret. Require HTTPS discovery, token and signing-key endpoints. Use `client_secret_basic` or a provider advertising only `client_secret_post` for secret authentication.
3. Pick immutable subjects or a provider-managed array of group names in the **ID token**. Avoid user-editable attributes. Ask the provider which additional scope, if any, is needed for memberships. Only use an issuer and endpoints you trust with this client.
4. Configure your private TLS proxy to preserve the external `Host` including any non-default port. Preserve cookies, `Origin` and `X-Protoflow-*` headers. Disable caching. Redact callback queries, cookies, authentication headers and credentials from access logs and traces. The dashboard shell and guide text are visible before authentication.

## Prepare two private files

From the service root, create a private directory outside the project. Hatch creates new files without overwriting existing ones.

```sh
export PRIVATE_DIR="$HOME/.config/packing"
mkdir -p -m 700 "$PRIVATE_DIR"
hatch cluster --oidc --init "$PRIVATE_DIR/service.env"
hatch cluster --for oidc --init "$PRIVATE_DIR/oidc.env"
```

Open the files in a private editor. Use one literal `NAME=value` per line without shell quotes, interpolation or trailing comments. Keep both files out of version control, image builds and support tickets.

- **service.env** contains the application keys. Set `DATABASE_URL` following `deploy/README.md`, including `sslmode=verify-full` and any required private CA. Keep the generated API token private. The `--oidc` flag omits both operator tokens.
- **oidc.env** contains exactly two keys. Put the client secret from your provider in `HATCH_OIDC_CLIENT_SECRET`. Supply a separate confidential client secret without whitespace. Keep the policy in `HATCH_OIDC_CONFIG` as one line of JSON. The generated policy leaves identity fields empty and suggests the first registered topic. Review that suggestion.

For the example above, a single support group can read both topics. One subject may also change only `packing.batch`. Adapt the origin, issuer, client ID and identities to your organization. Remove the second grant for a read-only service. Here is the full **policy line**.

```text
HATCH_OIDC_CONFIG={"service":"packing","origin":"https://ops.example.com","issuer":"https://id.example.com/team","client_id":"packing-operations","group_claim":"teams","scopes":["groups"],"grants":[{"service":"packing","group":"support","role":"read","topics":["packing.batch","packing.label"]},{"service":"packing","subject":"00u17","role":"replay","topics":["packing.batch"]}]}
```

| Field | What to enter |
| --- | --- |
| `origin` | Exact HTTPS browser origin, without a path, trailing slash or query |
| `issuer` | Exact HTTPS issuer as returned by discovery, including any tenant path |
| `client_id` | The confidential client's identifier. Keep its secret in the other key |
| `group_claim` | Top-level claim containing provider-managed group names. Defaults to `groups` |
| `scopes` | Optional list of additional scopes. `openid` is automatic. Omit `offline_access` |
| `grants` | At least one grant. Each repeats the exact service name, selects one `subject` or `group`, specifies `read` or `replay` and lists physical topics |

Grants add together. `replay` includes read, hold, release, dead-letter replay and any enabled recipient review decisions. Use exact topic names. `["*"]` explicitly grants all current **and future** topics. Prefix wildcards are rejected. Add output topics explicitly for Live flow. Queue actions and their audit records are limited to registered inputs. A claim for the wrong service invalidates the policy.

```sh
hatch cluster --oidc --check "$PRIVATE_DIR/service.env"
hatch cluster --for oidc --check "$PRIVATE_DIR/oidc.env"
```

These checks run offline. They verify the input keys and policy syntax, including the generated service's permission ceiling. For a service with replay enabled, the policy check names registered inputs that have **no replay grant**. Add `--json` for the full `topics_without_replay_grant` list. This is advisory. Keep deliberate restrictions and establish who can recover held deliveries before enabling automatic holds. A grant on `orders.in` does not cover `orders.in.pfsub.billing`.

The checks compare the policy to the local recipe. They cannot verify a person's membership, the deployed policy, topics created outside the recipe, issuer availability or a working client secret. Keep the sign-in file owner-only, for example `chmod 600` on Unix.

## Mount credentials and route traffic

Use your secret manager in production. For a private test, replace `staging` and `apps` with the target context and existing namespace. Verify both before creating Secrets. Follow [Kubernetes Secret guidance](https://kubernetes.io/docs/concepts/security/secrets-good-practices/) for access control and encryption at rest.

```sh
export CONTEXT=staging
export NS=apps
kubectl --context "$CONTEXT" get namespace "$NS"
kubectl --context "$CONTEXT" -n "$NS" create secret generic hatch-service --from-env-file="$PRIVATE_DIR/service.env"
kubectl --context "$CONTEXT" -n "$NS" create secret generic hatch-oidc --from-env-file="$PRIVATE_DIR/oidc.env"
```

Keep the OIDC Secret distinct from the database, TLS key, scaler and recipient Secrets. For a private issuer, create a ConfigMap with key `ca.crt` containing trusted PEM certificates and set `operations.oidc.ca` to its name. This bundle replaces the system roots **for issuer requests**. Include all roots needed by discovery, token and signing-key endpoints. Never mount a CA private key.

Prepare a values file such as `operators.yaml` containing only non-secret settings. Replace the proxy selectors with your real namespace and the proxy pods' `app.kubernetes.io/name` [label value](https://kubernetes.io/docs/concepts/overview/working-with-objects/labels/#syntax-and-character-set).

```yaml
operations:
  oidc:
    enabled: true
    existingSecret: hatch-oidc
    proxyNamespace: gateways
    proxyName: private-console
    # ca: identity-roots
worker:
  scaling:
    mode: fixed
```

- **Default loopback**. Omit both proxy selectors for a listener on `127.0.0.1:8081` without a dashboard Service. Use your own trusted TLS proxy in the pod or forward the port to a trusted local TLS proxy. Browsing plain HTTP through a port-forward cannot complete sign-in.
- **Dedicated proxy**. With both selectors, the chart adds an internal `<release>-operators` ClusterIP on port 8081 and an ingress NetworkPolicy for proxy pods matching both labels. Keep `networkPolicy.enabled=true`. Check that the cluster network plugin enforces [NetworkPolicy](https://kubernetes.io/docs/concepts/services-networking/network-policies/) and that no other policy allows unintended traffic. Policies are additive. Restrict who can create or relabel pods in that namespace.
- **Transport**. Route only the trusted HTTPS origin to the operator Service, including `/api/auth/callback`. Supply the certificate and proxy yourself. [Ingress TLS](https://kubernetes.io/docs/concepts/services-networking/ingress/#tls) normally terminates at the proxy. The operator listener speaks HTTP inside the cluster. Protect that hop, for example with an encrypted service mesh. The business API's `api.tlsSecret` applies only to its own listener.

Render and inspect the chart before installing. Use an actual image from the build steps in `deploy/README.md`. Keep `-f operators.yaml` on lint, install and upgrades, together with your database CA, scaling settings and any other required overrides.

```sh
helm template packing deploy/helm -n "$NS" -f operators.yaml \
  --set image.repository=registry.example.org/team/packing,image.tag=v1.0.0
```

For a live preflight use `hatch cluster preflight --context "$CONTEXT" --namespace "$NS" --service-file "$PRIVATE_DIR/service.env" --values operators.yaml` with your intended context. Use the same values on installation. This check reads the required Secret key names and inspects database access and migrations. Verify the policy separately with `hatch cluster --for oidc --check`. On a new database review pending migrations before deploying.

Only API pods receive the read-only [projected credentials](https://kubernetes.io/docs/concepts/storage/projected-volumes/). Split workers write shared activity history without operator keys or a console. For worker-only services, the workers host the console and receive its credentials. Scaling those workers to zero also stops the console. Keep one worker available if people need immediate access.

No operator bearer token is accepted in OIDC mode, including any left in a development `.env`. Use the browser for operator work. CLI tools that require a static operator token need token mode. A private CA or provider outage can block **new console replicas** at startup because discovery runs before the service starts. Allow outbound HTTPS to the trusted provider endpoints and test recovery.

### Test a service locally

The same generated code accepts file paths on a shared PostgreSQL service. Put only the JSON object in `config.json` and only the client secret in `client-secret`. Give the console process read access to these private files. For example, with the local database running, a separate HTTPS proxy targeting `127.0.0.1:8081` and a registered test origin, run this from a generated service with an API.

```sh
HATCH_ROLE=api \
HATCH_OIDC_CONFIG_FILE="$PRIVATE_DIR/config.json" \
HATCH_OIDC_CLIENT_SECRET_FILE="$PRIVATE_DIR/client-secret" \
go run .
```

Optionally set `HATCH_OIDC_CA_FILE` to the absolute path of a PEM bundle. The local operator listener stays on loopback. Keep the two raw Secret values out of the environment. Only the API role gets the files in a split service. Use `HATCH_ROLE=worker` for a worker-only service. These settings are read on startup. Projects generated before this option was added need an upgrade to their generated configuration, event setup and chart.

## Verify the rollout

1. Visit the HTTPS console in a private window. Use **Sign in with SSO**. Check **Live flow** and **Dead letters** with a read-only account. Confirm that unrelated topics and write actions are absent. An account with no grant should fail sign-in.
2. On disposable test data, sign in with a replay grant. Review the exact delivery, check for downstream side effects, address the cause, select a reason and confirm. Use **Interruptions** to hold or release a delivery. A hold requested during processing takes effect on a future attempt and cannot undo a commit.
3. Check **Audit log** for the issuer, subject, service, topic, queue ID, revision, reason and outcome. Successful queue changes and their audit records commit together in PostgreSQL. After a lost response, check the exact revision before retrying. A replay confirms requeueing. Verify the business result separately. Named HTTPS recipient decisions have their own [ledger](DESTINATIONS.md).
4. Sign out and confirm that protected data requires a new sign-in, even on a different replica. Sign-out revokes the console session across replicas. The provider can retain its own session.

Queue audit records cover submitted decisions. Passive views leave no entry, and the log cannot establish two-person approval. Failure records are best effort. Restrict direct database access, protect identity data in backups and define independent retention and archival controls. The database audit is mutable by privileged users.

Sessions expire at the earlier of ID-token expiry or 15 minutes. A provider membership change may take that long to apply. Roll every console replica after policy, client secret or CA changes. Old pods can still honor old grants. For urgent revocation see [Protoflow session management and audit](https://github.com/DrBlury/protoflow/blob/v1.0.0/docs/operations-access.md#session-lifetime-and-revocation).

## Run the integration check

From the Hatch repository on Linux or macOS with Docker Compose and Go, run the signed-provider test against a disposable PostgreSQL instance.

```sh
HATCH_TEST_STORES=postgres go test -race -count=1 -run '^TestClusterOIDCStack$' -timeout=6m ./internal/commands
```

This generates the custom service above, compiles it, starts a TLS test issuer and proxy, checks scope and bearer rejection, replays one delivery, kills and replaces the API process, then verifies the session, audit record, queue counts and logout. The test uses no production identity provider or cluster. Verify real claim mapping, network isolation and TLS on your own deployment.
