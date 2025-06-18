# Helm Edit Plugin

A Helm plugin that allows you to edit Helm release values in your `$EDITOR` and automatically upgrade the release with the new values.

> **Disclaimer**: ✨ Vibe-coded ✨

## ✨ Features

- 🎯 **Interactive Selection**: Use `fzf` to select releases from current namespace or all namespaces
- 🚀 **Smart Defaults**: Uses current kubectl context namespace by default
- 📝 **Clean Editing**: Removes Helm's "USER-SUPPLIED VALUES:" header for cleaner editing
- 🔄 **Seamless Upgrades**: Automatically upgrades using the same chart name and version
- 🛠️ **Flexible Arguments**: Support for `--namespace`/`-n` and `--all`/`-A` flags

## 📦 Install

```sh
curl -sSL https://raw.githubusercontent.com/kabooboo/helm-edit/main/install.sh | bash
```

## 🚀 Usage

```sh
# Edit a specific release in a specific namespace
helm edit my-release production

# Edit using namespace flag
helm edit my-release -n production
helm edit my-release --namespace production

# Interactive selection from current namespace (requires fzf)
helm edit

# Interactive selection from all namespaces (requires fzf)
helm edit -A
helm edit --all

# Interactive selection from specific namespace (requires fzf)
helm edit - production
helm edit - -n production
```

## 📋 Requirements

- [Helm](https://helm.sh/) 3.x
- `kubectl` configured with access to your cluster
- [jq](https://stedolan.github.io/jq/) for JSON processing
- [fzf](https://github.com/junegunn/fzf) *(optional, for interactive selection)*

## 🎯 How it Works

1. Retrieves current release information using `helm list`
2. Extracts current values using `helm get values`
3. Opens values in your `$EDITOR` (defaults to `vi`)
4. Upgrades the release using the same chart name/version with your modified values

## 🤝 Contributing

Feel free to open issues or submit pull requests!
