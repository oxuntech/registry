# Oxunspace registry

The plugin catalog of Oxunspace: a JSON file that lists the plugins, and
their files in a folder. On every push to `main` the catalog is checked and
published as plain files at <https://oxuntech.github.io/registry>, which is
where the app looks by default. Accounts and publishing over HTTP are not
built: a plugin is added with `oxun plugin pack` and a pull request.

```sh
go run ./cmd/registry                 # serve it on http://127.0.0.1:8080
go run ./cmd/registry -addr :9000 -data data/plugins.json -packages data/packages
go run ./cmd/registry -export site    # write the plain files that get published
go test ./...
```

The published folder holds `v1/index.json` and
`v1/plugins/<name>/files/<file>`; the server answers the same two paths, so
the app does not care which one it talks to. The export refuses a file whose
size or SHA-256 digest differs from what the catalog lists.

| Request | Answer |
|---|---|
| `GET /healthz` | `{"status":"ok"}` |
| `GET /v1/index.json` | `{"plugins":[...]}`, every plugin with its files |
| `GET /v1/plugins?q=text` | `{"plugins":[...]}`, filtered by name or summary |
| `GET /v1/plugins/{name}` | one plugin with its files (name, size, SHA-256), or 404 |
| `GET /v1/plugins/{name}/files/{file}` | the file, if the catalog lists it |

Files are read from `<packages>/<name>/<version>/<file>`. A file that the
catalog does not list is never served.

## Adding a plugin

```sh
oxun plugin pack path/to/plugin data
```

copies the plugin into `data/packages` and writes its entry, with checksums,
into `data/plugins.json`. Commit both; the push publishes them.

A listed plugin runs on other people's machines. The app checks each file
against the catalog and runs the plugin in a sandbox with only the
permissions its manifest asks for, but the catalog is not signed: whoever can
push to this repository decides what is installed.
