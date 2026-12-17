# Publish the first service commit

For a [Kubernetes target](KUBERNETES.md), review the generated Helm files and workflow as part of the baseline. The generated workflow checks source and renders deployment templates. It needs no production credentials and performs no cluster install. Keep any Secret input files outside the repository.

Hatch can create a **new private GitHub.com repository** and push the generated service to `main`. Publishing is opt-in. Use the preview to review the paths, visibility and CI workflow. Replace `acme/warehouse` with an account or organization where you have repository creation rights.

## Preview offline

```sh
hatch init warehouse --scenario inventory --profile local \
  --transport sqlite --operations replay \
  --module github.com/acme/warehouse --github acme/warehouse --dry-run
```

The preview shows local files and the GitHub baseline separately. It writes nothing and invokes neither Go, Git nor the GitHub CLI. The preview leaves name availability and permissions for the publishing step. The optional `--module` sets the Go import path independently of the repository destination.

## Publish from init

Install Go, Git and the GitHub CLI (`gh`). Check the active account with `gh auth status --hostname github.com`. It needs permission to create the repository and push contents and workflows. A first push can start the generated [Service CI](https://github.com/DrBlury/hatch/blob/v1.0.0/internal/scaffold/templates/project/.github/workflows/ci.yml.tmpl) workflow.

```sh
hatch init warehouse --scenario inventory --profile local \
  --transport sqlite --operations replay \
  --module github.com/acme/warehouse --github acme/warehouse
```

This creates the local service first. The default visibility is private. Choose `--github-visibility public` explicitly to publish a public repository. Publishing requires dependency resolution for the committed `go.mod` and `go.sum`, so omit `--skip-tidy`.

## Publish a newly generated service later

Run these commands from inside a service created without `--github`. The first previews the generated baseline. The second explicitly publishes it.

```sh
hatch github acme/warehouse
hatch github acme/warehouse --publish
```

Both commands accept `--visibility private` or `--visibility public`. The standalone command rebuilds the baseline from `hatch.yaml`. It stops on changed or missing generated sources and extra source files. Use `hatch diff` to review generated changes. If you have handwritten work, use your normal Git review and publishing process to include it.

## What goes into Git

- Only files from a fresh render plus the resolved module files are staged. Hatch includes the recipe, generated source, contract documents, tests, Compose configuration, CI workflow and project guides.
- Local environment files, private keys, credentials and database files stay on your machine. Hatch generates a clean `.env.example` with blank secret fields, including the HTTP and dashboard tokens. It never uses your local copy of that example for the upload.
- Project settings, hostnames, topic names, application secret **names** and other recipe values are visible to repository readers. Keep private values out of the recipe and review the settings before publishing.
- Git runs in a disposable directory with an explicit file list. Hatch leaves the service directory and any parent checkout's Git index, remotes, hooks and history alone. It uses the authenticated account's GitHub no-reply address for the author. A successful push confirms the first commit. Check the Actions tab for the CI result.

Clone into a separate directory for ongoing Git work. Run [setup](SETUP.md) in each clone to generate its own local credentials.

```sh
gh repo clone acme/warehouse warehouse-checkout
cd warehouse-checkout
hatch setup
hatch validate
go test ./...
```

## Recover an interrupted first push

The local service survives publishing failures. Inspect GitHub before retrying. If repository creation failed and the name is still free, run `hatch github acme/warehouse --publish` from the generated service.

If GitHub confirmed creation but Hatch could not confirm the push, Hatch prints a recovery command containing `--publish --resume` and a code. Use that exact command only after checking that the repository is empty and the visibility is correct. The code ties the attempt to the repository ID, destination, visibility and generated file tree. Keep the same Hatch version and recipe. Changing the application, module files or repository requires a fresh review.

Hatch refuses to push to a repository with existing refs, including a previous successful upload. It never force-pushes, changes repository visibility or deletes a repository. If the first push already landed, clone the repository and continue there.
