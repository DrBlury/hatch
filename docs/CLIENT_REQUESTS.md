# Keep your client requests as tests

Already checked a request in [Hatch Starter](https://csr.sh/hatch#request)? Keep a few cases from your app and let `go test` compare them with the API on every change. You can do this in the extracted ZIP before starting the service.

**Use this for** a fixed POST path with a JSON body in a current Hatch project. The test runs APIWeaver’s request validation in memory. It uses the service’s embedded OpenAPI document and the byte limit in `.env.example`. It never submits the requests to your app or starts a server.

## Start with one file from your app

1. Save [client_requests_test.go](../examples/testdata/client_requests_test.go) in the generated service’s `api` folder next to `spec.go`. Use **Download raw file** on GitHub and keep the `_test.go` suffix. Check what’s already there before adding the file.
2. Run your own client with synthetic data. Pick one POST your application accepts. In your browser’s **Network** panel open the request payload. Copy only the JSON body and save it as `api/testdata/requests/accept/normal.json`. Create the folders as needed.
3. From the directory containing `go.mod`, run the following command. The first run may download Go modules.

```sh
go test -count=1 -v ./api
```

Look for `TestClientRequests/accept/normal.json` and `PASS`. With one matching POST the test selects the path for you. It prints the selected path and shared size limit. You can rename the JSON file to match the case.

**Now try one the app refuses.** Keep the first file. Put a second body in `api/testdata/requests/reject/invalid.json` and run the command again. Use an input rule such as a minimum quantity. A valid order that fails because a warehouse has run out of stock needs an application test.

```text
api/
├── spec.go
├── client_requests_test.go
└── testdata/requests/
    ├── accept/normal.json
    └── reject/invalid.json
```

Do not copy cookies, tokens, customer details or production captures. These files are ordinary source files. They can enter version control or a build context. Test logs identify files, routes and field names, so keep those names neutral too.

## Read the result

| Folder | What the check expects |
| --- | --- |
| `accept` | The request passes APIWeaver validation. Include at least one accepted case to catch an API that rejects everything. |
| `reject` | HTTP 400 for invalid input. This includes malformed JSON, extra keys on a closed object and duplicate keys. |
| `too-large` | HTTP 413 for a request over the shared byte limit. An unrelated 400 will fail this check. |

Keep only the folders you use. Save each body in its own `.json` file. The test reads the exact bytes, including spaces, trailing data and final newlines. For a size boundary, check the file length and line endings after checkout.

- **An accepted body fails.** Look for a hint such as `lines[].count` and `minimum`. Check the corresponding field in the service’s OpenAPI schema. When designing the service, use **Check a JSON body** in [Studio](STUDIO.md#when-the-preview-disagrees-with-your-app) and select **My app accepts this**.
- **An invalid body gets through.** Try it under **Check a JSON body** and choose **My app rejects this**. Review the missing rule. A business decision may belong in the handler.
- **The size result differs.** Compare the file’s byte count with `APP_SERVER_BODY_LIMIT` in `.env.example`. A running service can use a different local or deployment setting. The test leaves private `.env` files alone.

Changing a rule in the browser creates a new design. Keep the existing service and review any new output separately. Preserve local changes before updating your schema and handler.

## Keep the path stable

To catch a renamed route, save the exact path in `api/testdata/requests/path.txt`, even when the API has one POST. Use a single line such as `/v1/deliveries`, without a method, host or query. When the contract has several fixed JSON POSTs, the test lists the choices and asks you to pick one.

For several routes, put each set of cases in its own named folder. Give each folder a `path.txt` and at least one accepted body. Use the same command.

```text
api/testdata/requests/
├── deliveries/
│   ├── path.txt
│   ├── accept/normal.json
│   └── reject/zero-quantity.json
└── returns/
    ├── path.txt
    └── accept/partial.json
```

## Keep the checks in CI

Review and commit the Go test and the synthetic files together. The generated GitHub Actions workflow runs `go test` across the module and picks up this test automatically. When using [Hatch’s first GitHub push](GITHUB.md), publish the clean generated baseline first. Add these custom files through your normal Git review.

The check stops before application code. It uses a test credential and does not check the caller’s authentication, business logic, persistence, HTTP success code, response fields or delivery to a worker. For example, a calculator and a background intake can accept identical JSON while only the calculator returns a price. [Compare actual responses](https://csr.sh/hatch/guide#compare) and [try the request against the running service](CHARM_INTEGRATION.md#use-your-own-request) before changing a client.
