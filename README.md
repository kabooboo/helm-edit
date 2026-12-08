# Helm Edit Plugin

A Helm plugin that opens the values of a release in your `$EDITOR` and upgrades the release with them, like `kubectl edit` for Helm releases.

> **Disclaimer**: ✨ Vibe-coded ✨

## ✨ Features

- 🎯 **Interactive Selection**: built-in fuzzy finder with a values preview, in the current namespace or all of them
- 📦 **Same Chart, No Repo Needed**: upgrades with the chart stored in the release; subcharts are refetched at the versions pinned in its `Chart.lock`
- 🛡️ **Safe by Default**: refuses to upgrade when a subchart can't be rebuilt (instead of deleting its resources), keeps your edits on invalid YAML or a failed upgrade, cancels when nothing changed
- 🧰 **Single Binary**: written in Go on the Helm SDK, no `jq`, `kubectl` or `fzf` needed

## 📦 Install

```sh
# Helm 4
helm plugin install https://github.com/kabooboo/helm-edit --verify=false
# Helm 3
helm plugin install https://github.com/kabooboo/helm-edit
```

The install hook downloads the binary for your platform (Linux, macOS; amd64, arm64) from the GitHub release matching `plugin.yaml`'s version.

## 🚀 Usage

```sh
helm edit my-release                  # current namespace
helm edit my-release production       # namespace as 2nd argument
helm edit my-release -n production
helm edit my-release -A               # find it in any namespace

helm edit                             # fuzzy finder, current namespace
helm edit -A                          # fuzzy finder, all namespaces
helm edit - -n production             # fuzzy finder, given namespace
```

Global Helm flags (`--kube-context`, `--kubeconfig`, ...) work as with any Helm command.

## 🎯 How it Works

1. Loads the release (its latest deployed or failed revision) and its user-supplied values.
2. Rebuilds the chart: the release stores the parent chart only, so dependencies are downloaded again at the exact versions in the stored `Chart.lock`.
3. Opens the values in `$EDITOR` (defaults to `vi`). Invalid YAML reopens the editor with the error on top; saving it unchanged aborts.
4. Upgrades the release with exactly the edited values (`--reset-values` semantics), like `helm upgrade`, with server-side apply when the release uses it.

Charts whose subcharts can't be refetched (`file://` dependencies, subcharts vendored in `charts/` without a `Chart.lock` entry) are refused.

## 🛠️ Development

```sh
go test ./...
go build -o bin/helm-edit .
helm plugin install .   # the install hook keeps an existing bin/helm-edit
```

Releasing: bump `version` in `plugin.yaml`, then push the matching `v*` tag; the workflow builds and publishes the binaries.

## 🤝 Contributing

Feel free to open issues or submit pull requests!
