# Oxunspace registry

Backend of the plugin marketplace. It serves a catalog from a JSON file and
the files of each plugin from a folder. Accounts and publishing over HTTP are
not built yet: a plugin is added with `oxun plugin pack`.

```sh
go run ./cmd/registry                 # http://127.0.0.1:8080
go run ./cmd/registry -addr :9000 -data data/plugins.json -packages data/packages
go test ./...
```

| Request | Answer |
|---|---|
| `GET /healthz` | `{"status":"ok"}` |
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
into `data/plugins.json`. Restart the registry to serve it.

The module path `github.com/oxuntech/registry` is a placeholder until the
repository exists.
