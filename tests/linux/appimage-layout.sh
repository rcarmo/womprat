#!/usr/bin/env bash
# Disposable Fedora acceptance container only. Never run on the host: this
# deliberately changes /opt between empty-directory and Atomic symlink layouts.
set -euo pipefail
[[ $(id -u) == 0 && -f /.dockerenv && $# == 2 && $1 != 0 ]] || { echo 'Layout test requires root in Docker and a non-root acceptance UID/GID' >&2;exit 2; }
uid=$1 gid=$2
user=$(getent passwd "$uid" | cut -d: -f1)
[[ -n $user && -d /opt && ! -L /opt && -z $(ls -A /opt) ]] || { echo 'Layout test requires an existing acceptance user and empty directory /opt' >&2;ls -ld /opt >&2;ls -A /opt >&2;exit 2; }
# Parent already resolved/owns these paths as the acceptance UID. This root
# container helper must not rerun that UID's ownership resolver as root.
[[ $WOMPRAT_RUN_DIR == "$PROJECT_TMP_ROOT"/runs/* && ! -L $WOMPRAT_RUN_DIR && $(stat -c %u "$WOMPRAT_RUN_DIR") == "$uid" ]] || { echo 'Layout test run path is not owned by the acceptance UID' >&2;printf 'root=%s run=%s uid=%s\n' "$PROJECT_TMP_ROOT" "$WOMPRAT_RUN_DIR" "$uid" >&2;ls -ld "$WOMPRAT_RUN_DIR" >&2;exit 2; }
fixture=$(mktemp -d "$WOMPRAT_RUN_DIR/apprun-layout-XXXXXXXX")
cleanup(){
 local status=$?
 if [[ -L /opt ]];then rm /opt;mkdir /opt;fi
 rm -rf -- "$fixture"
 exit "$status"
}
trap cleanup EXIT
mkdir -p "$fixture/app/usr/bin"
cp "$WOMPRAT_RUN_DIR/source/scripts/appimage-apprun.sh" "$fixture/app/AppRun"
cp /usr/bin/xdg-dbus-proxy "$fixture/app/usr/bin/xdg-dbus-proxy"
printf 'layout sentinel\n' > "$fixture/app/sentinel"
cat > "$fixture/app/usr/bin/womprat" <<'STUB'
#!/bin/bash
set -euo pipefail
[[ $(id -u) != 0 && $# == 2 && $1 == 'argument with spaces' && $2 == '--flag' ]]
[[ $APPDIR == "$(readlink -f /opt)/womprat" && -r /opt/womprat/sentinel ]]
[[ $(cat /opt/womprat/sentinel) == 'layout sentinel' ]]
if [[ -n ${EXPECTED_CA_FILE:-} ]];then
 [[ -f /opt/womprat/etc/ca-bundle.crt && -r /opt/womprat/etc/ca-bundle.crt ]]
 cmp -s /opt/womprat/etc/ca-bundle.crt "$EXPECTED_CA_FILE"
fi
printf 'PASS AppRun reached payload exactly once as normal user\n'
STUB
chmod +x "$fixture/app/AppRun" "$fixture/app/usr/bin/womprat"
chown -R "$uid:$gid" "$fixture"
for layout in directory absolute-symlink relative-symlink;do
 case $layout in
  directory) ;;
  absolute-symlink) rmdir /opt;ln -s /var/opt /opt;;
  relative-symlink) rm /opt;ln -s var/opt /opt;;
 esac
 before=$(readlink -f /opt)
 timeout --kill-after=2 15 runuser -u "$user" -- "$fixture/app/AppRun" 'argument with spaces' --flag
 [[ $(readlink -f /opt) == "$before" && ! -e /opt/womprat ]]
 printf 'PASS AppRun %s layout: no host mount or recursion\n' "$layout"
done
# Adding the packaged baseline enables host CA selection. A custom regular file
# must overlay the mounted AppDir without changing either host-side file.
mkdir -p "$fixture/app/etc"
printf 'packaged CA sentinel\n' > "$fixture/app/etc/ca-bundle.crt"
printf 'custom host CA sentinel\n' > "$fixture/host-ca.crt"
timeout --kill-after=2 15 runuser -u "$user" -- env SSL_CERT_FILE="$fixture/host-ca.crt" EXPECTED_CA_FILE="$fixture/host-ca.crt" "$fixture/app/AppRun" 'argument with spaces' --flag
[[ $(cat "$fixture/host-ca.crt") == 'custom host CA sentinel' && $(cat "$fixture/app/etc/ca-bundle.crt") == 'packaged CA sentinel' ]]
# A directory is readable but is not a valid file bind. It must be ignored in
# favor of the same system candidate selection used by AppRun, or packaged CA.
mkdir -p "$fixture/ca-directory"
expected_ca_file="$fixture/app/etc/ca-bundle.crt"
for candidate in /etc/ssl/certs/ca-certificates.crt /etc/pki/tls/certs/ca-bundle.crt /etc/ssl/ca-bundle.pem /etc/pki/ca-trust/extracted/pem/tls-ca-bundle.crt;do
 [[ -f "$candidate" && -r "$candidate" ]] || continue
 expected_ca_file=$candidate;break
done
timeout --kill-after=2 15 runuser -u "$user" -- env SSL_CERT_FILE="$fixture/ca-directory" EXPECTED_CA_FILE="$expected_ca_file" "$fixture/app/AppRun" 'argument with spaces' --flag
[[ -d "$fixture/ca-directory" && $(cat "$fixture/app/etc/ca-bundle.crt") == 'packaged CA sentinel' ]]
printf 'PASS AppRun CA overlay accepts files and ignores directories\n'
