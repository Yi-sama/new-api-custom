#!/bin/sh
set -eu
umask 077

release=/var/lib/us2-core-ingress/studio-video-retention-20261126-r1
name=us2-studio-video-retention
service=$name.service
timer=$name.timer
unitdir=/etc/systemd/system

test "$(hostname -s)" = ser177572288603
test "$(id -u)" = 0
test "$(realpath "$release")" = "$release"
cd "$release"
sha256sum --quiet -c SHA256SUMS
test ! -e enabled
test ! -L enabled

remove_installed_units() {
    for unit in "$service" "$timer"; do
        target=$unitdir/$unit
        if test -e "$target" || test -L "$target"; then
            test ! -L "$target" || return 1
            cmp -s "$unit" "$target" || return 1
        fi
    done
    rm -f -- "$unitdir/$service" "$unitdir/$timer" || return 1
    systemctl daemon-reload
}

case "${1:-}" in
    install)
        for unit in "$service" "$timer"; do
            test "$(systemctl show "$unit" -p LoadState --value)" = not-found
            test ! -e "$unitdir/$unit"
            test ! -L "$unitdir/$unit"
        done
        systemd-analyze verify "$release/$service" "$release/$timer"
        systemd-analyze calendar '*-*-* 20:15:00 UTC'
        stamp=$(date -u +%Y%m%dT%H%M%SZ)
        systemctl show "$service" "$timer" -p Id -p LoadState -p UnitFileState -p ActiveState > "units.before.$stamp"
        trap 'status=$?; if test "$status" -ne 0; then remove_installed_units || printf "%s\n" "Rollback incomplete; inspect the inactive unit files." >&2; fi' EXIT
        install -m 0644 -- "$service" "$timer" "$unitdir"
        systemctl daemon-reload
        test "$(systemctl show "$timer" -p UnitFileState --value)" = disabled
        test "$(systemctl show "$timer" -p ActiveState --value)" = inactive
        test "$(systemctl show "$service" -p ActiveState --value)" = inactive
        printf '%s\n' "Retention units installed and left disabled."
        ;;
    rollback)
        test "$(systemctl show "$timer" -p UnitFileState --value)" = disabled
        test "$(systemctl show "$timer" -p ActiveState --value)" = inactive
        test "$(systemctl show "$service" -p ActiveState --value)" = inactive
        remove_installed_units
        printf '%s\n' "Inactive retention units removed. No media files were changed."
        ;;
    *)
        printf '%s\n' 'Expected install or rollback.' >&2
        exit 2
        ;;
esac
