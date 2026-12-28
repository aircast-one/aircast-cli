#!/bin/sh
set -eu

from="${AIRCAST_CLI_FROM:-https://github.com/aircast-one/aircast-cli/releases/latest/download}"
bin="${AIRCAST_CLI_BIN:-$HOME/.local/bin}"

fail() {
	echo "Not installed: $1" >&2
	exit 1
}

case "$(uname -s)" in
Darwin) os=darwin ;;
Linux) os=linux ;;
*) fail "there is no version for $(uname -s). On Windows, download the zip from https://github.com/aircast-one/aircast-cli/releases" ;;
esac
case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) fail "there is no version for $(uname -m)" ;;
esac

file="aircast-cli_${os}_${arch}.tar.gz"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

get() {
	case "$from" in
	http*) curl -fsSL "$from/$1" -o "$work/$1" || fail "could not download $from/$1" ;;
	*) cp "$from/$1" "$work/$1" || fail "there is no $from/$1" ;;
	esac
}

get "$file"
get checksums.txt

cd "$work"
grep " $file\$" checksums.txt >expected || fail "checksums.txt doesn't list $file"
if command -v sha256sum >/dev/null 2>&1; then
	sha256sum -c expected >/dev/null 2>&1 || fail "$file is damaged, try again"
else
	shasum -a 256 -c expected >/dev/null 2>&1 || fail "$file is damaged, try again"
fi
tar -xzf "$file" aircast-cli
mkdir -p "$bin"
mv aircast-cli "$bin/aircast-cli"

echo "✓ Installed $("$bin/aircast-cli" --version)"
case ":$PATH:" in
*":$bin:"*) echo "Start with: aircast-cli create @your-username/its-name" ;;
*) echo "Add it to your PATH: export PATH=\"$bin:\$PATH\"" ;;
esac
