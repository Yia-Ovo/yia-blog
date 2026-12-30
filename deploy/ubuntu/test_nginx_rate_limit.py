#!/usr/bin/env python3
"""Validate the real Nginx template in disposable, network-isolated containers.

Requires Docker and a local nginx:1.26-alpine image (or --image). Does not pull,
publish ports, use the real backend, or touch existing containers/volumes.
"""
import argparse
from pathlib import Path
import subprocess
import tempfile
import uuid

HTTP_CONFIG = r"""
worker_processes 1;
error_log /dev/stderr warn;
pid /tmp/nginx.pid;
events { worker_connections 64; }
http {
    access_log off;
    __REAL_IP__
    include /data-checks/site.conf;
    server {
        listen 127.0.0.1:8081;
        location / {
            default_type text/plain;
            return 200 "$request_method|$request_uri|$server_protocol|$http_host|$http_x_real_ip|$http_x_forwarded_for|$http_x_forwarded_proto|$http_connection";
        }
    }
}
"""

CHECKS = r"""#!/bin/sh
set -eu
nginx -t -c /data-checks/nginx.conf
nginx -c /data-checks/nginx.conf
trap 'nginx -s quit -c /data-checks/nginx.conf' EXIT
request() {
    expected="$1"; method="$2"; path="$3"; address="${4:-198.51.100.10}"
    status=$(curl --silent --show-error --max-time 3 --path-as-is \
        --request "$method" --header "X-Forwarded-For: $address" \
        --header "X-Real-IP: $address" --header "Connection: close" \
        --dump-header /tmp/response.headers --output /tmp/response.body \
        --write-out '%{http_code}' "http://127.0.0.1:18080$path")
    if [ "$status" != "$expected" ]; then
        printf 'FAIL: %s %s expected %s got %s\n' "$method" "$path" "$expected" "$status" >&2
        cat /tmp/response.headers /tmp/response.body >&2
        exit 1
    fi
}
assert_limited() {
    request 429 POST "$1" "${2:-203.0.113.20}"
    grep -qi '^Retry-After: 20' /tmp/response.headers
    grep -qi '^Cache-Control: no-store' /tmp/response.headers
    grep -qi '^Content-Type: application/json' /tmp/response.headers
    grep -q '"code":429' /tmp/response.body
}
# Neither CORS preflights nor normal article traffic should consume a bucket.
i=0
while [ "$i" -lt 12 ]; do
    request 200 OPTIONS /api/blog/v1/user/login
    request 200 OPTIONS /api/blog/v1/admin/login/
    request 200 OPTIONS /api/blog/v1/user/register
    request 200 POST /api/blog/v1/article
    i=$((i + 1))
done
request 200 POST /api/blog/v1/user/login
if [ "$1" = "default" ]; then
    expected='POST|/api/blog/v1/user/login|HTTP/1.1|127.0.0.1|127.0.0.1|127.0.0.1|http|'
    [ "$(cat /tmp/response.body)" = "$expected" ] || {
        printf 'FAIL: proxy headers changed\n' >&2
        cat /tmp/response.body >&2
        exit 1
    }
fi
request 200 POST /api/blog/v1/admin/login 198.51.100.11
request 200 POST /api/blog/v1/user/login 198.51.100.12
request 200 POST /api/blog/v1/admin/login 198.51.100.13
request 200 POST /api/blog/v1/user/login 198.51.100.14
# Both login routes share a bucket even with distinct forged XFF headers.
assert_limited /api/blog/v1/admin/login 198.51.100.15
assert_limited /api/blog/v1/user/login/
assert_limited /api/blog/v1/admin/login/
assert_limited /api/blog/v1/user/%6fther/../login
assert_limited /api/blog/v1/user/%6cogin
assert_limited //api/blog/v1/user/login
assert_limited /api/blog/v1/user/login?attempt=other
# Registration is independent; the full login bucket cannot block it.
request 200 POST /api/blog/v1/user/register
request 200 POST /api/blog/v1/user/register
request 200 POST /api/blog/v1/user/register
assert_limited /api/blog/v1/user/register
assert_limited /api/blog/v1/user/register/
request 200 OPTIONS /api/blog/v1/user/login
request 200 OPTIONS /api/blog/v1/user/register/
request 200 GET /api/blog/v1/admin/login
request 200 POST /api/blog/v1/article
# Retry-After is conservative for both refill rates, not a permanent IP ban.
if [ "$1" = "default" ]; then
    sleep 21
    request 200 POST /api/blog/v1/admin/login
    request 200 POST /api/blog/v1/user/register
fi
printf 'PASS: %s (syntax, proxy, methods, independent/shared buckets, normalization, 429, XFF)\n' "$1"
"""


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--image", default="nginx:1.26-alpine")
    args = parser.parse_args()
    # Never implicitly download an image when running the regression check.
    subprocess.run(["docker", "image", "inspect", args.image], check=True, stdout=subprocess.DEVNULL)
    template = Path(__file__).with_name("nginx.conf").read_text(encoding="utf-8")
    for mode in ("default", "inherited-real-ip"):
        with tempfile.TemporaryDirectory(prefix="yia-blog-nginx-check-") as directory:
            folder = Path(directory)
            real_ip = ""
            if mode == "inherited-real-ip":
                # A shared host may already trust forwarding headers globally.
                # Even then the limiter must use the original TCP peer address.
                real_ip = "set_real_ip_from 127.0.0.1; real_ip_header X-Forwarded-For;"
            (folder / "site.conf").write_text(template, encoding="utf-8", newline="\n")
            (folder / "nginx.conf").write_text(
                HTTP_CONFIG.replace("__REAL_IP__", real_ip),
                encoding="utf-8", newline="\n")
            (folder / "checks.sh").write_text(CHECKS, encoding="utf-8", newline="\n")
            name = f"yia-blog-nginx-check-{uuid.uuid4().hex}"
            try:
                subprocess.run([
                    "docker", "run", "--rm", "--network", "none", "--name", name,
                    "--mount", f"type=bind,src={folder},dst=/data-checks,readonly",
                    "--entrypoint", "/bin/sh", args.image, "/data-checks/checks.sh", mode,
                ], check=True, timeout=90)
            finally:
                # --rm handles normal exits. On timeout/interruption remove only
                # this uniquely named test container, never a user's service.
                subprocess.run(
                    ["docker", "container", "rm", "--force", name],
                    stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=15,
                )


if __name__ == "__main__":
    main()
