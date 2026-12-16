#!/usr/bin/env python3
"""仅在服务器首次安装时生成凭据；不打印内容，也不覆盖已有配置。"""

import grp
import os
from pathlib import Path
import secrets
import sys


def main():
    if os.geteuid() != 0:
        raise SystemExit("请以 root 执行。")
    templates = Path(__file__).resolve().parent
    target = Path("/etc/yia-blog")
    secret_dir = target / "secrets"
    paths = [
        target / "config.prod.yaml",
        secret_dir / "mysql-root.txt",
        secret_dir / "mysql-app.txt",
        secret_dir / "mysql-client.cnf",
        secret_dir / "redis-password.txt",
        secret_dir / "redis.conf",
    ]
    if any(path.exists() or path.is_symlink() for path in paths):
        raise SystemExit("已有部署配置，拒绝重新生成密码；请先检查上次安装状态。")
    database_password, root_password, redis_password = (secrets.token_hex(32) for _ in range(3))
    replacements = {
        "REPLACE_WITH_DATABASE_PASSWORD": database_password,
        "REPLACE_WITH_REDIS_PASSWORD": redis_password,
        "REPLACE_WITH_RANDOM_USER_SECRET": secrets.token_hex(32),
        "REPLACE_WITH_DIFFERENT_RANDOM_ADMIN_SECRET": secrets.token_hex(32),
    }
    config = (templates / "config.prod.example.yaml").read_text(encoding="utf-8")
    for placeholder, value in replacements.items():
        if config.count(placeholder) != 1:
            raise SystemExit("配置模板与凭据生成器不一致。")
        config = config.replace(placeholder, value)
    redis_config = (templates / "redis-low-memory.conf").read_text(encoding="utf-8")
    if redis_config.count("REPLACE_WITH_REDIS_PASSWORD") != 1:
        raise SystemExit("Redis 模板缺少唯一密码占位符。")
    redis_config = redis_config.replace("REPLACE_WITH_REDIS_PASSWORD", redis_password)
    contents = [config, root_password + "\n", database_password + "\n",
                "[client]\nuser=root\npassword=" + root_password + "\nprotocol=socket\nsocket=/var/run/mysqld/mysqld.sock\nport=13306\n",
                redis_password + "\n", redis_config]
    group = grp.getgrnam("yia-blog").gr_gid
    for index, (path, content) in enumerate(zip(paths, contents)):
        # 单文件 bind mount 需要容器内 mysql/redis 用户可读；宿主 secrets 父目录为 root 0700。
        mode = 0o640 if index == 0 else 0o444
        fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, mode)
        with os.fdopen(fd, "w", encoding="utf-8", newline="\n") as stream:
            stream.write(content)
            stream.flush()
            os.fchmod(stream.fileno(), mode)
            os.fchown(stream.fileno(), 0, group if index == 0 else 0)
    print("数据库、Redis 和两套 JWT 凭据已在服务器生成，内容未输出。")


if __name__ == "__main__":
    try:
        main()
    except OSError:
        sys.exit("无法保存服务器配置，请检查目录及权限；没有输出凭据。")
