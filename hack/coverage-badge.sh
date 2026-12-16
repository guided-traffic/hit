#!/bin/sh
# Prints the shields.io badge for a Go coverage profile.
set -eu
total=$(go tool cover -func="$1" | awk '/^total:/ {print $3 + 0}')
color=$(awk -v t="$total" 'BEGIN {print (t >= 90 ? "brightgreen" : t >= 80 ? "green" : t >= 70 ? "yellow" : t >= 60 ? "orange" : "red")}')
printf '{"schemaVersion": 1, "label": "coverage", "message": "%s%%", "color": "%s"}\n' "$total" "$color"
