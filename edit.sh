#!/usr/bin/env bash

set -euo pipefail

usage() {
  cat <<EOF
Usage: helm edit [release] [namespace|--namespace|-n namespace] [--all|-A]

Examples:
  helm edit my-release default
  helm edit my-release -n default
  helm edit my-release --namespace default
  helm edit                    # Use fzf to select release in current namespace
  helm edit -A                 # Use fzf to select release from all namespaces
  helm edit - default          # Use fzf to select release in 'default' namespace
  helm edit - -n default       # Use fzf to select release in 'default' namespace
EOF
}


# Check if fzf is available
has_fzf() {
  command -v fzf >/dev/null 2>&1
}

# Select release using fzf
select_release_fzf() {
  local ns="$1"
  local ns_filter=""
  if [ -n "$ns" ]; then
    ns_filter="--namespace $ns"
  else
    ns_filter="--all-namespaces"
  fi
  
  helm list $ns_filter --output json | \
    jq -r '.[] | "\(.name)\t\(.namespace)\t\(.chart)\t\(.status)"' | \
    column -t -s $'\t' | \
    fzf --header "Select Helm Release (Name Namespace Chart Status)" \
        --preview 'release=$(echo {} | awk "{print \$1}"); ns=$(echo {} | awk "{print \$2}"); helm get values "$release" --namespace "$ns" 2>/dev/null || echo "Unable to preview values"' \
        --preview-window=right:50% | \
    awk '{print $1 "\t" $2}'
}

# Parse arguments
release=""
namespace=""
all_namespaces=false

while [[ $# -gt 0 ]]; do
  case $1 in
    -n|--namespace)
      namespace="$2"
      shift 2
      ;;
    -A|--all)
      all_namespaces=true
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      if [ -z "$release" ]; then
        release="$1"
      elif [ -z "$namespace" ]; then
        namespace="$1"
      else
        echo "Too many arguments"
        usage
        exit 1
      fi
      shift
      ;;
  esac
done

# Use current kubectl context namespace if none provided and not using --all
if [ -z "$namespace" ] && [ "$all_namespaces" = false ]; then
  namespace=$(kubectl config view --minify --output 'jsonpath={..namespace}')
  if [ -z "$namespace" ]; then
    namespace="default"
  fi
fi

# Handle interactive selection
if [ "$release" == "-" ] || ([ -z "$release" ] && has_fzf); then
  if ! has_fzf; then
    echo "fzf is not installed. Please install fzf or provide release and namespace arguments."
    usage
    exit 1
  fi
  
  # Pass empty namespace if --all is specified
  fzf_namespace=""
  if [ "$all_namespaces" = false ]; then
    fzf_namespace="$namespace"
  fi
  
  selected=$(select_release_fzf "$fzf_namespace")
  if [ -z "$selected" ]; then
    echo "No release selected"
    exit 1
  fi
  
  release=$(echo "$selected" | cut -f1)
  # If using --all, get namespace from selection
  if [ "$all_namespaces" = true ]; then
    namespace=$(echo "$selected" | cut -f2)
  fi
fi

# Validate arguments
if [ -z "$release" ]; then
  usage
  exit 1
fi
tmpfile="/tmp/helm-values-${release}-$(date +%s).yaml"

# Get chart info from helm list
release_info=$(helm list --namespace "$namespace" --output json | jq -r ".[] | select(.name == \"$release\")")
if [ -z "$release_info" ]; then
  echo "Release $release not found in namespace $namespace"
  exit 1
fi

# Get chart reference from release history
chart_ref=$(helm history "$release" --namespace "$namespace" --max 1 --output json | jq -r '.[0].chart')

if [ -z "$chart_ref" ]; then
  echo "Unable to determine chart reference for release $release"
  exit 1
fi

# Get current values
helm get values "$release" --namespace "$namespace" > "$tmpfile"
if [ $? -ne 0 ]; then
  echo "Failed to get current values"
  rm -f "$tmpfile"
  exit 1
fi

# Remove the "USER-SUPPLIED VALUES:" header
sed -i '' '/^USER-SUPPLIED VALUES:$/d' "$tmpfile"

# Edit the values file
${EDITOR:-vi} "$tmpfile"

echo "Upgrading $release using chart $chart_ref"
helm upgrade "$release" "$chart_ref" --namespace "$namespace" --values "$tmpfile"

# Uncomment if you want to remove the tempfile
# rm -f "$tmpfile"
