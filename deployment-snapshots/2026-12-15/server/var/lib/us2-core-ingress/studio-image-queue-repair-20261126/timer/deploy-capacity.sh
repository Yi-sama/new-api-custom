#!/bin/sh
set -eu
umask 077

stage=/var/lib/us2-core-ingress/studio-image-queue-repair-20261126/timer
capacity=/var/lib/us2-core-ingress/ui-20261124-runtime/capacity/capacity.json
stable=/opt/us-whitelist/ops/studio-image-capacity-us2
name=us2-studio-image-capacity
unitdir=/etc/systemd/system
backup=$stage/capacity.before.json
publisher=export-studio-capacity.py

[ "$(hostname -s)" = ser177572288603 ] && [ "$(id -u)" = 0 ]
[ "$(realpath "$stage")" = "$stage" ] && [ "$(realpath "$capacity")" = "$capacity" ]
cd "$stage"
sha256sum --quiet -c SHA256SUMS
exec 9>"$stage/deploy.lock"
flock -n 9

rollback() {
    [ -f "$backup" ] || return 1
    for suffix in service timer; do
        file=$unitdir/$name.$suffix
        if [ -e "$file" ] || [ -L "$file" ]; then
            cmp -s "$file" "$stage/$name.$suffix" || return 1
        fi
    done
    if [ -f "$unitdir/$name.timer" ]; then
        systemctl disable --now "$name.timer" || return 1
    fi
    if systemctl is-active --quiet "$name.service"; then
        systemctl stop "$name.service" || return 1
    fi
    tmp=$(mktemp "$(dirname "$capacity")/.restore-capacity-XXXXXX") || return 1
    install -p -m 0600 "$backup" "$tmp" && mv -T "$tmp" "$capacity" || return 1
    rm -f -- "$unitdir/$name.service" "$unitdir/$name.timer"
    systemctl daemon-reload || return 1
    printf '%s\n' 'Capacity timer disabled; previous snapshot restored; failed jobs remain failed.'
}

case "${1:-}" in
    rollback)
        rollback
        ;;
    apply)
        for file in "$backup" "$stable" "$unitdir/$name.service" "$unitdir/$name.timer"; do
            [ ! -e "$file" ] && [ ! -L "$file" ]
        done
        [ -f "$capacity" ] && [ ! -e "$(dirname "$capacity")/paused" ]
        python3 -B "$publisher" --check
        cp -p -- "$capacity" "$backup"
        cmp -s "$capacity" "$backup"
        trap 'rc=$?; if [ "$rc" -ne 0 ]; then rollback || printf "%s\n" "Rollback incomplete; inspect timer and snapshot." >&2; fi' EXIT
        mkdir -m 0700 -- "$stable"
        install -m 0600 "$publisher" "$stable/$publisher"
        install -m 0644 "$name.service" "$name.timer" "$unitdir"
        systemd-analyze verify "$unitdir/$name.service" "$unitdir/$name.timer"
        systemctl daemon-reload
        systemctl start "$name.service"
        systemctl enable --now "$name.timer"
        systemctl is-active --quiet "$name.timer"
        systemctl is-enabled "$name.timer"
        ;;
    *)
        printf '%s\n' 'Expected apply or rollback.' >&2
        exit 2
        ;;
esac
