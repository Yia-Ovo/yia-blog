#!/usr/bin/env bash
# 只读状态报告；不打印配置、密码、JWT 或容器环境变量。
set -euo pipefail
free -h
df -h /
ss -lnt '( sport = :8081 or sport = :13306 or sport = :16379 or sport = :18080 )'
systemctl show yia-blog.service --property=ActiveState,SubState,MemoryCurrent,NRestarts --no-pager
docker inspect yia-blog-mysql yia-blog-redis --format '{{.Name}} status={{.State.Status}} health={{.State.Health.Status}} oom={{.State.OOMKilled}} restarts={{.RestartCount}}'
docker stats --no-stream --format 'table {{.Name}}\t{{.MemUsage}}\t{{.CPUPerc}}' yia-blog-mysql yia-blog-redis
/srv/yia-blog/current/devcheck -config /etc/yia-blog/config.prod.yaml -frontend http://127.0.0.1:18080
