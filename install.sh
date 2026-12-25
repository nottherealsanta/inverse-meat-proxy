#!/bin/sh
# Installs imp from GitHub Releases on macOS and Linux.
#
#   curl -fsSL https://raw.githubusercontent.com/nottherealsanta/inverse-meat-proxy/main/install.sh | sh
#
# Environment:
#   IMP_VERSION      release tag to install, e.g. v0.1.0 (default: latest)
#   IMP_INSTALL_DIR  where to put the binary (default: ~/.local/bin)

set -eu

REPO="nottherealsanta/inverse-meat-proxy"

fail() {
	echo "imp install: $*" >&2
	exit 1
}

# Everything runs from main, called on the last line, so a partial download
# of this script does nothing.
main() {
	command -v curl >/dev/null 2>&1 || fail "curl is required"
	command -v tar >/dev/null 2>&1 || fail "tar is required"

	case "$(uname -s)" in
	Darwin) os=darwin ;;
	Linux) os=linux ;;
	*) fail "unsupported system $(uname -s); see https://github.com/$REPO/releases" ;;
	esac

	case "$(uname -m)" in
	x86_64 | amd64) arch=amd64 ;;
	arm64 | aarch64) arch=arm64 ;;
	*) fail "unsupported processor $(uname -m); see https://github.com/$REPO/releases" ;;
	esac

	version="${IMP_VERSION:-latest}"
	if [ "$version" = latest ]; then
		base="https://github.com/$REPO/releases/latest/download"
	else
		base="https://github.com/$REPO/releases/download/$version"
	fi

	if [ -n "${IMP_INSTALL_DIR:-}" ]; then
		dir="$IMP_INSTALL_DIR"
	else
		dir="${HOME:?HOME is not set; set IMP_INSTALL_DIR}/.local/bin"
	fi

	file="imp_${os}_${arch}.tar.gz"
	tmp="$(mktemp -d)"
	trap 'rm -rf "$tmp"' EXIT
	trap 'exit 1' HUP INT TERM

	echo "Downloading imp ($version, $os/$arch)..."
	curl -fsSL -o "$tmp/$file" "$base/$file" || fail "could not download $base/$file"
	curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt" || fail "could not download $base/checksums.txt"

	want="$(awk -v f="$file" '$2 == f { print $1 }' "$tmp/checksums.txt")"
	[ -n "$want" ] || fail "no checksum listed for $file"
	if command -v sha256sum >/dev/null 2>&1; then
		got="$(sha256sum "$tmp/$file" | awk '{ print $1 }')"
	elif command -v shasum >/dev/null 2>&1; then
		got="$(shasum -a 256 "$tmp/$file" | awk '{ print $1 }')"
	else
		fail "sha256sum or shasum is required to verify the download"
	fi
	[ "$want" = "$got" ] || fail "checksum mismatch for $file; nothing was installed"

	tar -xzf "$tmp/$file" -C "$tmp" imp
	mkdir -p "$dir" || fail "could not create $dir; set IMP_INSTALL_DIR to another folder"
	# Copy next to the target, then rename, so a running imp can be upgraded.
	cp "$tmp/imp" "$dir/.imp.new" || fail "could not write to $dir; set IMP_INSTALL_DIR to another folder"
	chmod 755 "$dir/.imp.new"
	mv -f "$dir/.imp.new" "$dir/imp"

	echo "Installed imp to $dir/imp"
	case ":${PATH:-}:" in
	*":$dir:"*) ;;
	*)
		echo
		echo "$dir is not on your PATH. Add this line to your shell profile (~/.zshrc or ~/.bashrc):"
		echo "  export PATH=\"$dir:\$PATH\""
		;;
	esac
}

main
