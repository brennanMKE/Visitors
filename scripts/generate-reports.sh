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
#
# Needs bash, goaccess (1.5+), python3, gzip. Works on Linux and macOS.
set -euo pipefail

usage() { echo "usage: $0 LOG_DIR REPORTS_DIR STATE_DIR" >&2; exit 2; }
[[ $# -eq 3 ]] || usage
LOG_DIR=$1 REPORTS_DIR=$2 STATE_DIR=$3
[[ -d $LOG_DIR ]] || { echo "no such log dir: $LOG_DIR" >&2; exit 1; }
command -v goaccess >/dev/null || { echo "goaccess not found" >&2; exit 1; }

EXCLUDE=${EXCLUDE-'"GET /sf/ical[ ?]'}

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
    }' | { if [[ -n $EXCLUDE ]]; then grep -E -v -- "$EXCLUDE" || true; else cat; fi; }
}

GOACCESS=(goaccess --no-global-config --log-format=VCOMBINED --ignore-crawlers --no-progress --no-parsing-spinner)
[[ ${ANONYMIZE_IP:-} == 1 ]] && GOACCESS+=(--anonymize-ip)

mkdir -p "$REPORTS_DIR" "$STATE_DIR"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

echo "week $WEEK ($START..$END)"
for site_dir in "$LOG_DIR"/*/; do
  site=$(basename "$site_dir")
  [[ $site =~ ^[a-z0-9.-]+\.[a-z]+$ ]] || continue
  [[ -f $site_dir/access_log ]] || continue

  week_lines "$site_dir" > "$tmp/week.log"
  lines=$(wc -l < "$tmp/week.log" | tr -d ' ')
  out="$REPORTS_DIR/$site"
  db="$STATE_DIR/$site"
  mkdir -p "$out" "$db"

  if [[ $lines -gt 0 ]]; then
    "${GOACCESS[@]}" --html-report-title="$site · $WEEK" -o "$tmp/week.html" -o "$tmp/week.json" "$tmp/week.log"
    mv -f "$tmp/week.json" "$out/$WEEK.json"
    mv -f "$tmp/week.html" "$out/$WEEK.html"
  fi

  # Feed the week to the all-time database once; otherwise just re-render it.
  stamp="$db/fed-weeks"
  touch "$stamp"
  if [[ $lines -gt 0 ]] && ! grep -qx -- "$WEEK" "$stamp"; then
    feed="$tmp/week.log"
  else
    feed="$tmp/empty.log"; : > "$feed"
  fi
  if [[ $feed != "$tmp/empty.log" || -n $(ls -A "$db" | grep -v '^fed-weeks$' || true) ]]; then
    "${GOACCESS[@]}" --persist --restore --db-path="$db" \
      --html-report-title="$site · all time" -o "$tmp/latest.html" -o "$tmp/latest.json" "$feed"
    mv -f "$tmp/latest.json" "$out/latest.json"
    mv -f "$tmp/latest.html" "$out/latest.html"
    [[ $feed == "$tmp/week.log" ]] && echo "$WEEK" >> "$stamp"
  fi

  echo "  $site: $lines lines"
done
