#!/usr/bin/env bash
# 首次部署专用。已存在同名目录、容器、数据卷、账号或端口时停止，绝不覆盖。
set -euo pipefail
set +x

fail() { printf '停止：%s\n' "$*" >&2; exit 1; }
script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
release_dir=$(cd -- "$script_dir/../.." && pwd -P)
release_name=${release_dir##*/}
mode=${1:---check}
[[ "$mode" == --check || "$mode" == --install ]] || fail '用法：bash deploy/ubuntu/install.sh --check 或 --install'
[[ $EUID -eq 0 ]] || fail '请以 root 执行。'
[[ $(uname -m) == x86_64 ]] || fail '此发布包仅适用于 Linux x86_64。'
[[ "$release_name" =~ ^yia-blog-[0-9]{8}-[0-9]{6}-linux-amd64$ ]] || fail '请从完整发布包目录运行，不要从源码目录直接安装。'
[[ -f "$release_dir/blog-server" && -f "$release_dir/bootstrap-admin" && -f "$release_dir/devcheck" && -f "$release_dir/public/index.html" && -f "$release_dir/initial_schema.sql" ]] || fail '发布包不完整。'
for program in docker nginx systemctl python3 curl sha256sum getent useradd ss awk; do
    command -v "$program" >/dev/null || fail "缺少命令：$program；先检查环境，不自动安装或升级现有服务。"
done
python3 -c 'import grp, secrets' || fail '需要 Python 3 标准库。'
systemctl is-active --quiet docker || fail 'Docker 尚未运行。'
systemctl is-active --quiet nginx || fail 'Nginx 尚未运行；请先确认已有站点。'
docker info --format 'Docker {{.ServerVersion}}' || fail 'Docker 不可用。'
# 在下载镜像或创建资源前确认真实 master；快照仅包含进程信息和配置指纹。
nginx_snapshot=$(python3 "$script_dir/nginx-preflight.py" inspect) || fail 'Nginx 实例预检失败；尚未创建博客资源。'
(cd -- "$release_dir" && sha256sum --check SHA256SUMS) || fail '发布包文件校验失败。'

for path in /etc/yia-blog /srv/yia-blog /var/lib/yia-blog /var/log/yia-blog /etc/systemd/system/yia-blog.service /etc/nginx/conf.d/yia-blog.conf; do
    [[ ! -e "$path" && ! -L "$path" ]] || fail "已存在 $path；此脚本仅供首次安装，不删除或覆盖旧内容。"
done
getent passwd yia-blog >/dev/null && fail '系统账号 yia-blog 已存在。'
getent group yia-blog >/dev/null && fail '系统组 yia-blog 已存在。'
for name in yia-blog-mysql yia-blog-redis; do
    if docker container inspect "$name" >/dev/null 2>&1; then
        fail "容器 $name 已存在。"
    fi
done
for name in yia-blog-mysql-data yia-blog-redis-data; do
    if docker volume inspect "$name" >/dev/null 2>&1; then
        fail "数据卷 $name 已存在，须先检查其中的数据。"
    fi
done
for port in 8081 13306 16379 18080; do
    [[ -z $(ss -H -lnt "sport = :$port") ]] || fail "端口 $port 已占用。"
done
available_kb=$(awk '/^MemAvailable:/ {print $2}' /proc/meminfo)
swap_kb=$(awk '/^SwapTotal:/ {print $2}' /proc/meminfo)
disk_kb=$(df -Pk /srv | awk 'NR == 2 {print $4}')
(( available_kb >= 393216 )) || fail '可用内存不足 384 MiB；先评估已有服务或升级内存。'
(( swap_kb >= 524288 )) || fail '当前小内存方案需要已有至少 512 MiB swap；请先评估，不自动新增。'
(( disk_kb >= 3145728 )) || fail '可用磁盘不足 3 GiB。'
printf '预检通过：可用内存 %s KiB，swap %s KiB，可用磁盘 %s KiB。\n' "$available_kb" "$swap_kb" "$disk_kb"
[[ "$mode" == --install ]] || exit 0

# 镜像下载失败时不创建账号、配置或数据卷；不重启 Docker，不修改其配置。
docker pull mysql:8.4
docker pull redis:7.4-alpine
useradd --system --user-group --home-dir /var/lib/yia-blog --shell /usr/sbin/nologin yia-blog
install -d -m 0755 /srv/yia-blog /srv/yia-blog/releases
install -d -m 0750 -o root -g yia-blog /etc/yia-blog
install -d -m 0700 -o root -g root /etc/yia-blog/secrets
install -d -m 0750 -o yia-blog -g yia-blog /var/lib/yia-blog /var/log/yia-blog
cp -a -- "$release_dir" "/srv/yia-blog/releases/$release_name"
installed="/srv/yia-blog/releases/$release_name"
chown -R root:root "$installed"
find "$installed" -type d -exec chmod 0755 {} +
find "$installed" -type f -exec chmod 0644 {} +
chmod 0755 "$installed/blog-server" "$installed/bootstrap-admin" "$installed/devcheck"
ln -s -- "releases/$release_name" /srv/yia-blog/current
python3 "$installed/deploy/ubuntu/prepare-secrets.py"
install -m 0644 "$installed/deploy/ubuntu/mysql-low-memory.cnf" /etc/yia-blog/mysql.cnf

docker volume create --label io.yia-blog.service=mysql yia-blog-mysql-data
docker volume create --label io.yia-blog.service=redis yia-blog-redis-data
docker run --detach --name yia-blog-mysql --label io.yia-blog.service=mysql \
    --restart unless-stopped --network host --memory 320m --memory-swap 512m --pids-limit 128 \
    --log-opt max-size=10m --log-opt max-file=2 \
    --mount type=volume,src=yia-blog-mysql-data,dst=/var/lib/mysql \
    --mount type=bind,src=/etc/yia-blog/mysql.cnf,dst=/etc/yia-blog-mysql.cnf,readonly \
    --mount type=bind,src=/etc/yia-blog/secrets/mysql-root.txt,dst=/run/secrets/mysql-root.txt,readonly \
    --mount type=bind,src=/etc/yia-blog/secrets/mysql-app.txt,dst=/run/secrets/mysql-app.txt,readonly \
    --mount type=bind,src=/etc/yia-blog/secrets/mysql-client.cnf,dst=/run/secrets/mysql-client.cnf,readonly \
    --mount "type=bind,src=$installed/initial_schema.sql,dst=/docker-entrypoint-initdb.d/001-schema.sql,readonly" \
    --env MYSQL_ROOT_PASSWORD_FILE=/run/secrets/mysql-root.txt \
    --env MYSQL_PASSWORD_FILE=/run/secrets/mysql-app.txt \
    --env MYSQL_DATABASE=yia_blog --env MYSQL_USER=yia_blog --env TZ=Asia/Shanghai \
    --health-cmd 'mysql --defaults-extra-file=/run/secrets/mysql-client.cnf --protocol=TCP --host=127.0.0.1 --port=13306 --silent --execute="SELECT 1 FROM yia_blog.comment_like LIMIT 0" >/dev/null 2>&1' \
    --health-interval 5s --health-timeout 4s --health-retries 48 \
    mysql:8.4 --defaults-file=/etc/yia-blog-mysql.cnf

wait_healthy() {
    local name=$1 state
    for ((attempt=0; attempt<120; attempt++)); do
        state=$(docker inspect --format '{{.State.Health.Status}}' "$name")
        [[ "$state" != healthy ]] || return 0
        sleep 2
    done
    fail "$name 未在 240 秒内就绪。数据已保留；请发错误状态，不要删除数据卷或重复强行安装。"
}
wait_healthy yia-blog-mysql
# 应用仅需数据读写权限；结构变更由维护人员独立执行。
docker exec yia-blog-mysql mysql --defaults-extra-file=/run/secrets/mysql-client.cnf --execute="REVOKE ALL PRIVILEGES, GRANT OPTION FROM 'yia_blog'@'%'; GRANT SELECT, INSERT, UPDATE, DELETE ON yia_blog.* TO 'yia_blog'@'%';"

docker run --detach --name yia-blog-redis --label io.yia-blog.service=redis \
    --restart unless-stopped --network host --memory 96m --memory-swap 128m --pids-limit 64 \
    --log-opt max-size=5m --log-opt max-file=2 \
    --mount type=volume,src=yia-blog-redis-data,dst=/data \
    --mount type=bind,src=/etc/yia-blog/secrets/redis.conf,dst=/usr/local/etc/redis/redis.conf,readonly \
    --mount type=bind,src=/etc/yia-blog/secrets/redis-password.txt,dst=/run/secrets/redis-password,readonly \
    --health-cmd 'REDISCLI_AUTH="$(cat /run/secrets/redis-password)" redis-cli -h 127.0.0.1 -p 16379 ping | grep -qx PONG' \
    --health-interval 5s --health-timeout 4s --health-retries 12 \
    redis:7.4-alpine redis-server /usr/local/etc/redis/redis.conf
wait_healthy yia-blog-redis
install -m 0644 "$installed/deploy/ubuntu/yia-blog.service" /etc/systemd/system/yia-blog.service
systemctl daemon-reload
systemctl enable --now yia-blog.service
backend_ready=false
for ((attempt=0; attempt<30; attempt++)); do
    if curl --fail --silent --max-time 2 http://127.0.0.1:8081/ping >/dev/null; then
        backend_ready=true
        break
    fi
    sleep 1
done
[[ "$backend_ready" == true ]] || fail 'Go 服务尚未就绪，请检查 yia-blog.service 和 /var/log/yia-blog/server.log。'

python3 "$script_dir/nginx-preflight.py" verify --expected "$nginx_snapshot" || fail '安装期间 Nginx 实例或原配置变化，停止添加博客入口。'
[[ ! -e /etc/nginx/conf.d/yia-blog.conf && ! -L /etc/nginx/conf.d/yia-blog.conf ]] || fail '安装期间出现同名 Nginx 配置，停止以免覆盖。'
install -m 0644 "$installed/deploy/ubuntu/nginx.conf" /etc/nginx/conf.d/yia-blog.conf
if ! python3 "$script_dir/nginx-preflight.py" reload --expected "$nginx_snapshot"; then
    mv -- /etc/nginx/conf.d/yia-blog.conf /etc/yia-blog/nginx.failed.conf
    systemctl stop yia-blog.service
    fail 'Nginx 实例或新配置未通过复核；已撤下博客配置并停止博客 Go 服务，未重载。'
fi
# HUP 由 master 异步处理，给新 worker 一个有限的就绪窗口。
frontend_ready=false
for ((attempt=0; attempt<10; attempt++)); do
    if curl --fail --silent --max-time 2 http://127.0.0.1:18080/ >/dev/null; then
        frontend_ready=true
        break
    fi
    sleep 1
done
[[ "$frontend_ready" == true ]] || fail 'Nginx 的博客入口尚未就绪；保留资源供检查，不要重复安装。'
docker image inspect mysql:8.4 redis:7.4-alpine --format '{{join .RepoDigests "\n"}}' > /etc/yia-blog/image-digests.txt
printf '\n博客已在服务器本机启动；公网 80/443 的原站点保持原配置。\n'
printf '下一步：bash /srv/yia-blog/current/deploy/ubuntu/bootstrap-admin.sh\n'
printf '再执行：bash /srv/yia-blog/current/deploy/ubuntu/check.sh\n'
