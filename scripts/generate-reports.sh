#!/usr/bin/env bash
# generate-reports.sh — the weekly GoAccess run that feeds Visitors.
#
#   generate-reports.sh LOG_DIR REPORTS_DIR STATE_DIR
#
# LOG_DIR      per-site Apache logs: LOG_DIR/<site>/access_log plus rotated
#              access_log-YYYYMMDD[.gz] (photon: /var/log/httpd/sites)
# REPORTS_DIR  what Visitors serves: REPORTS_DIR/<site>/{latest,YYYY-Www}.html
# STATE_DIR    GoAccess's persistent databases, one per site, for latest.html
#
# For each site it writes:
#   <YYYY-Www>.html  that ISO week only (default: the week that just ended),
#                    with <YYYY-Www>.json beside it, GoAccess's data export
#   latest.html      all history, with latest.json: the week is added to the GoAccess
#                    database, which outlives logrotate's 14-day window
#
# A week is fed to the database once; re-running the same week rebuilds its
# report but does not count it twice. Run it after the week ends; photon runs
# it Saturday 04:00 Pacific, which needs 13+ days of retention (photon keeps 14).
#
# Environment:
#   WEEK=2026-W47       report that week instead of the last one
#   EXCLUDE='regex'     drop matching lines before counting (extended regex,
#                       default drops calendar polling of /sf/ical)
#   ANONYMIZE_IP=1      pass --anonymize-ip to GoAccess
#   AI_AGENTS=file      user-agent tokens of AI agents and crawlers
#                       (default: ai-agents.list beside this script)
#   AI_PATHS='regex'    request paths that are AI traffic whatever the
#                       User-Agent (extended regex, default: MCP endpoints)
#
# Each site's lines are split in two. People: everything not classified as AI,
# minus GoAccess's known crawlers (--ignore-crawlers). AI agents: lines whose
# User-Agent contains a token from AI_AGENTS, or whose path matches AI_PATHS;
# written as <report>-ai.html / -ai.json, with its own all-time database, and
# only once a site has some.
#
# Needs bash, goaccess (1.5+), python3, gzip. Works on Linux and macOS.
set -euo pipefail

usage() { echo "usage: $0 LOG_DIR REPORTS_DIR STATE_DIR" >&2; exit 2; }
[[ $# -eq 3 ]] || usage
LOG_DIR=$1 REPORTS_DIR=$2 STATE_DIR=$3
[[ -d $LOG_DIR ]] || { echo "no such log dir: $LOG_DIR" >&2; exit 1; }
command -v goaccess >/dev/null || { echo "goaccess not found" >&2; exit 1; }

EXCLUDE=${EXCLUDE-'"GET /sf/ical[ ?]'}
AI_AGENTS=${AI_AGENTS:-$(dirname "$0")/ai-agents.list}
AI_PATHS=${AI_PATHS-'^/(admin/)?mcp([/?]|$)'}
[[ -f $AI_AGENTS ]] || { echo "no AI agent list: $AI_AGENTS" >&2; exit 1; }

# Week label and its [start, end) as YYYYMMDD, from python3 so GNU and BSD
# date differences do not matter.
read -r WEEK START END < <(python3 - "${WEEK:-}" <<'PY'
import datetime as dt, sys
arg = sys.argv[1]
if arg:
    y, w = arg.split("-W")
    monday = dt.date.fromisocalendar(int(y), int(w), 1)
else:
    today = dt.datetime.now(dt.timezone.utc).date()
    monday = today - dt.timedelta(days=today.weekday() + 7)
y, w, _ = monday.isocalendar()
print(f"{y}-W{w:02d}", monday.strftime("%Y%m%d"), (monday + dt.timedelta(days=7)).strftime("%Y%m%d"))
PY
)

# Lines whose timestamp falls in [START, END). Apache's %t is local time with
# an offset; photon runs UTC, so the date as written is the UTC date.
week_lines() {
  local site_dir=$1 f
  for f in "$site_dir"/access_log*; do
    [[ -f $f ]] || continue
    case $f in
      *.gz) gzip -dc -- "$f" ;;
      *) cat -- "$f" ;;
    esac
  done | awk -v start="$START" -v end="$END" '
    BEGIN { split("Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec", m, " "); for (i in m) mon[m[i]] = sprintf("%02d", i) }
    match($0, /\[[0-9][0-9]\/[A-Z][a-z][a-z]\/[0-9][0-9][0-9][0-9]:/) {
      d = substr($0, RSTART + 1, 11)                 # 24/Nov/2026
      key = substr(d, 8, 4) mon[substr(d, 4, 3)] substr(d, 1, 2)
      if (key >= start && key < end) print
    }' | { if [[ -n $EXCLUDE ]]; then grep -E -v -- "$EXCLUDE" || true; else cat; fi; } \
     | mask_invites
}

# Visitors invite links carry a secret token (/invite/<43 base64url chars>),
# also seen URL-encoded in /auth/login?return_to=. Reports can be shared with
# readers, so tokens are blanked before GoAccess sees them.
mask_invites() {
  sed -E 's#(/|%2[Ff])invite(/|%2[Ff])[A-Za-z0-9_-]{43}#\1invite\2<token>#g'
}

GOACCESS=(goaccess --no-global-config --log-format=VCOMBINED --no-progress --no-parsing-spinner)
[[ ${ANONYMIZE_IP:-} == 1 ]] && GOACCESS+=(--anonymize-ip)
PEOPLE_ARGS=(--ignore-crawlers)
# The list doubles as GoAccess's browser list, so the AI report names each agent.
AI_ARGS=(--browsers-file="$AI_AGENTS")

# split_ai IN PEOPLE AI: AI traffic to AI, the rest to PEOPLE. Tokens match the
# User-Agent (the line's last quoted field) as plain substrings, like GoAccess.
split_ai() {
  # Empty both first: awk only creates the files it writes to, and a stale one
  # from the previous site would otherwise be reported as this site's.
  : > "$2"; : > "$3"
  awk -v people="$2" -v ai="$3" -v paths="$AI_PATHS" '
    FNR == NR {
      if ($0 !~ /^#/ && index($0, "\t")) { n++; tok[n] = substr($0, 1, index($0, "\t") - 1) }
      next
    }
    {
      is_ai = 0
      if (match($0, /"[^"]*"$/)) {
        ua = substr($0, RSTART + 1, RLENGTH - 2)
        for (i = 1; i <= n && !is_ai; i++) if (index(ua, tok[i])) is_ai = 1
      }
      if (!is_ai && paths != "" && match($0, /"[A-Z]+ [^ "]+/)) {
        req = substr($0, RSTART + 1, RLENGTH - 1)
        path = substr(req, index(req, " ") + 1)
        if (path ~ paths) is_ai = 1
      }
      print > (is_ai ? ai : people)
    }' "$AI_AGENTS" "$1"
}

# render SITE KIND LOG: write <WEEK><suffix> and latest<suffix> for one kind
# ("people" or "ai") of one site's week. Prints the line count.
render() {
  local site=$1 kind=$2 log=$3 suffix="" title="" dbname=$1 args=("${PEOPLE_ARGS[@]}")
  if [[ $kind == ai ]]; then
    suffix="-ai" title=" · AI agents" dbname="$1@ai" args=("${AI_ARGS[@]}")
  fi
  local out="$REPORTS_DIR/$site" db="$STATE_DIR/$dbname" lines
  lines=$(wc -l < "$log" | tr -d ' ')
  # No AI traffic ever: no AI reports, no empty database.
  [[ $kind == ai && $lines -eq 0 && ! -d $db ]] && { echo 0; return; }
  mkdir -p "$out" "$db"

  if [[ $lines -gt 0 ]]; then
    "${GOACCESS[@]}" "${args[@]}" --html-report-title="$site · $WEEK$title" \
      -o "$tmp/week.html" -o "$tmp/week.json" "$log"
    mv -f "$tmp/week.json" "$out/$WEEK$suffix.json"
    mv -f "$tmp/week.html" "$out/$WEEK$suffix.html"
  fi

  # Feed the week to the all-time database once; otherwise just re-render it.
  local stamp="$db/fed-weeks" feed
  touch "$stamp"
  if [[ $lines -gt 0 ]] && ! grep -qx -- "$WEEK" "$stamp"; then
    feed=$log
  else
    feed="$tmp/empty.log"; : > "$feed"
  fi
  if [[ $feed != "$tmp/empty.log" || -n $(ls -A "$db" | grep -v '^fed-weeks$' || true) ]]; then
    "${GOACCESS[@]}" "${args[@]}" --persist --restore --db-path="$db" \
      --html-report-title="$site · all time$title" -o "$tmp/latest.html" -o "$tmp/latest.json" "$feed"
    mv -f "$tmp/latest.json" "$out/latest$suffix.json"
    mv -f "$tmp/latest.html" "$out/latest$suffix.html"
    if [[ $feed == "$log" ]]; then echo "$WEEK" >> "$stamp"; fi
  fi
  echo "$lines"
}

mkdir -p "$REPORTS_DIR" "$STATE_DIR"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

echo "week $WEEK ($START..$END)"
for site_dir in "$LOG_DIR"/*/; do
  site=$(basename "$site_dir")
  [[ $site =~ ^[a-z0-9.-]+\.[a-z]+$ ]] || continue
  [[ -f $site_dir/access_log ]] || continue

  week_lines "$site_dir" > "$tmp/week.log"
  split_ai "$tmp/week.log" "$tmp/people.log" "$tmp/ai.log"
  people=$(render "$site" people "$tmp/people.log")
  ai=$(render "$site" ai "$tmp/ai.log")
  echo "  $site: $people people, $ai AI lines"
done
