#!/bin/sh
# Gera o código das telas e o CSS. Rode depois de mexer em .templ ou input.css.
set -eu

cd "$(dirname "$0")/.."
[ -x tools/tailwindcss ] || sh scripts/tools.sh

go tool templ generate
tools/tailwindcss -i internal/web/styles/input.css -o internal/web/static/app.css --minify
