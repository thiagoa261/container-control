#!/bin/sh
# Baixa a CLI do Tailwind para tools/. No Windows, rode pelo Git Bash.
set -eu

version=v4.3.5
cd "$(dirname "$0")/.."

case "$(uname -s)-$(uname -m)" in
Linux-x86_64)
	file=tailwindcss-linux-x64-musl
	hash=bb050edd13f15006d872a9bb1772b908618a8df6806d30bf095cba26a09e640b
	;;
Linux-aarch64)
	file=tailwindcss-linux-arm64-musl
	hash=564dad3028c029b0c69042c66a7a79873ed7289b73fcb7b37973fbf79cb9a32f
	;;
MINGW*-x86_64)
	file=tailwindcss-windows-x64.exe
	hash=2803583268c53f4713e89943e211081fddb186c0a4a7d07b5c342c6ae853ec95
	;;
*)
	echo "Sistema não suportado: $(uname -s) $(uname -m)" >&2
	exit 1
	;;
esac

mkdir -p tools
wget -q -O tools/tailwindcss "https://github.com/tailwindlabs/tailwindcss/releases/download/$version/$file" 2>/dev/null ||
	curl -fsSL -o tools/tailwindcss "https://github.com/tailwindlabs/tailwindcss/releases/download/$version/$file"

echo "$hash  tools/tailwindcss" | sha256sum -c -
chmod +x tools/tailwindcss
