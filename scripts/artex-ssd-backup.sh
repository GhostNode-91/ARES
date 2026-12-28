#!/usr/bin/env bash
# Copy the ARTEX runtime data to the external SSD.
#
# The task workspaces (data/tasks/<task>/main, data/tasks/<task>/i<intent>,
# including database dumps) and the transcripts are copied incrementally:
# only new or changed files are transferred, so a run after each task is cheap.
#
# Safety:
#  - the copy is skipped when the SSD is not mounted, so nothing is ever
#    written onto the system disk by mistake;
#  - files are never deleted on the SSD (a task archived and removed locally
#    keeps its copy on the SSD);
#  - one run at a time (flock), so a slow copy is not started twice.
#
# Environment overrides: ARTEX_DATA (source), ARTEX_SSD (destination root).
set -euo pipefail

SRC="${ARTEX_DATA:-/home/popos/ARTEX/data}"
DEST_ROOT="${ARTEX_SSD:-/media/popos/VPS-BACKUP1/Artex}"
DEST="$DEST_ROOT/artex-data"
MOUNT_POINT="$(dirname "$DEST_ROOT")"
LOG="${ARTEX_BACKUP_LOG:-$HOME/.local/state/artex-ssd-backup.log}"

mkdir -p "$(dirname "$LOG")"
log() { printf '%s %s\n' "$(date -Is)" "$*" >>"$LOG"; }

if ! mountpoint -q "$MOUNT_POINT"; then
	log "skip: $MOUNT_POINT is not a mount point (SSD not mounted)"
	exit 0
fi
if [ ! -d "$SRC" ]; then
	log "skip: source $SRC does not exist"
	exit 0
fi

exec 9>"${TMPDIR:-/tmp}/artex-ssd-backup.lock"
if ! flock -n 9; then
	log "skip: a previous copy is still running"
	exit 0
fi

# The parts that hold the engagement output: task workspaces (main agent and
# one folder per worker, with the database dumps) and the transcripts.
# data/spill and data/exec-home are root-only and are not read as the host user.
SOURCES="tasks transcripts archives"

mkdir -p "$DEST"
log "start: $SRC -> $DEST"
for name in $SOURCES; do
	[ -d "$SRC/$name" ] || continue
	# -rltD: recursive, keep times, device/special files; no owner/group/permission
	# copy because the target is NTFS. --modify-window tolerates NTFS timestamp
	# granularity. No --delete: the SSD copy only grows.
	rsync -rltD --modify-window=2 --human-readable --stats \
		"$SRC/$name/" "$DEST/$name/" >>"$LOG" 2>&1 || log "rsync failed on $name (exit $?)"
done

# Root-only files (private keys, passwords written by the container itself)
# cannot be read as the host user. They are copied through the running
# container, which reads them as its own user. There are only a few of them.
PROJECT="${ARTEX_PROJECT:-/home/popos/ARTEX}"
COMPOSE="$PROJECT/docker-compose.yml"
if command -v docker >/dev/null 2>&1 && docker compose -f "$COMPOSE" ps --services --status running 2>/dev/null | grep -qx artex; then
	while IFS= read -r -d '' f; do
		rel="${f#"$SRC"/}"
		mkdir -p "$DEST/$(dirname "$rel")"
		# </dev/null: exec would otherwise eat the list this loop is reading.
		if docker compose -f "$COMPOSE" exec -T artex cat "/app/data/$rel" </dev/null >"$DEST/$rel.tmp" 2>/dev/null; then
			mv -f "$DEST/$rel.tmp" "$DEST/$rel"
		else
			rm -f "$DEST/$rel.tmp"
			log "container copy failed: $rel"
		fi
	done < <(find "$SRC/tasks" "$SRC/transcripts" -type f ! -readable -print0 2>/dev/null)
else
	log "container not running: root-only files were not copied"
fi

log "done: $(du -sh "$DEST" | cut -f1) on the SSD"
