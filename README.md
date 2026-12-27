# Oxunspace registry

The catalog of Oxunspace: plugins, skills and MCP servers. Three JSON files in
`data` list them, and the files of plugins and skills are in a folder. On every push to `main` the catalog is checked and
published as plain files at <https://oxuntech.github.io/registry>, which is
where the app looks by default. Accounts and publishing over HTTP are not
built: an entry is added with a pull request.

```sh
go run ./cmd/registry                 # serve it on http://127.0.0.1:8080
go run ./cmd/registry -addr :9000 -data data/plugins.json -packages data/packages
go run ./cmd/registry -export site    # write the plain files that get published
go test ./...
```

The published folder holds `v1/index.json`, `v1/plugins/<name>/files/<file>` and
`v1/skills/<name>/files/<path>`; the server answers the same paths, so
the app does not care which one it talks to. The export refuses a file whose
size or SHA-256 digest differs from what the catalog lists.

| Request | Answer |
|---|---|
| `GET /healthz` | `{"status":"ok"}` |
| `GET /v1/index.json` | `{"plugins":[...],"skills":[...],"servers":[...]}`, all of the catalog |
| `GET /v1/plugins?q=text` | `{"plugins":[...]}`, filtered by name or summary |
| `GET /v1/plugins/{name}` | one plugin with its files (name, size, SHA-256), or 404 |
| `GET /v1/plugins/{name}/files/{file}` | the file, if the catalog lists it |
| `GET /v1/skills/{name}/files/{path}` | the same for a file of a skill |

Files are read from `<packages>/<name>/<version>/<file>`, those of skills from
`<packages>/skills/<name>/<version>/<path>`. A file that the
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

## Adding a skill

```sh
oxun skill pack path/to/skill data 1.0.0 your-github-name https://github.com/your-github-name/skills
```

copies the folder into `data/packages/skills` and lists it in
`data/skills.json`. The folder has a `SKILL.md` with `name` and `description`
at its head. At most 60 files and 5 MB, no links. A source on GitHub must
belong to the publisher that is named.

## Adding an MCP server

Add an entry to `data/servers.json`. The registry holds none of the server's
files, only how it is started or reached:

```json
{
  "name": "tracker",
  "version": "2.1.0",
  "summary": "Issues of a team: find, read, create and move them.",
  "publisher": "example",
  "source": "https://github.com/example/tracker-mcp",
  "config": {
    "command": "npx",
    "args": ["-y", "@example/tracker-mcp@2.1.0"],
    "env": {"TRACKER_TOKEN": "${TRACKER_TOKEN}"}
  }
}
```

The tests refuse an entry without an exact version of the package, with a key
in it, or with an address that is not https.

## What is looked at in a pull request

- The source is that of the publisher, and what is packed is what lies there.
- A skill gives no orders beyond its summary: nothing about sending data out,
  hiding things from the person or turning checks off.
- A server passes `oxun mcp check`, and its marks (`readOnlyHint`,
  `openWorldHint`) are true.
- A new version is looked at as a new entry is.
