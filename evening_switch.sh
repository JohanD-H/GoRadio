#!/usr/bin/env bash
STATE=$(cat)

# Optional: inspect remaining_sec using python3 (built into Linux/macOS, no jq needed)
REMAINING=$(echo "$STATE" | python3 -c "import sys, json; print(json.load(sys.stdin).get('remaining_sec', 0))")

if (( ${REMAINING%.*} < 900 )); then
  cat <<EOF
{"action":"insert_top","switch_rotation":"Evening Chill","tracks":[{"category":"Jingle"}]}
EOF
fi
