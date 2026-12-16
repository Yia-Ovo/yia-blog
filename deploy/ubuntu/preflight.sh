#!/usr/bin/env bash
# 只读：不安装软件、不重启服务、不修改防火墙或数据库。
set -u
printf 'Architecture: '
uname -m
printf 'CPU: '
nproc
free -h
df -h /
ss -lnt
systemctl list-units --type=service --all nginx.service mysql.service redis-server.service --no-pager
