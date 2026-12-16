#!/usr/bin/env bash
set -euo pipefail
set +x
[[ $EUID -eq 0 ]] || { printf '请以 root 执行。\n' >&2; exit 1; }
trap 'unset admin_password admin_password_again' EXIT
read -r -p '首位管理员账号（1–16 字符）: ' admin_name
read -r -s -p '密码（12–20 字符）: ' admin_password
printf '\n'
read -r -s -p '再次输入密码: ' admin_password_again
printf '\n'
[[ "$admin_password" == "$admin_password_again" ]] || { printf '两次密码不同，未执行初始化。\n' >&2; exit 1; }
printf '%s\n' "$admin_password" | runuser -u yia-blog -- env TZ=Asia/Shanghai \
    /srv/yia-blog/current/bootstrap-admin -config /etc/yia-blog/config.prod.yaml -name "$admin_name" -password-stdin
