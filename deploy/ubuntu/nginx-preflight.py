#!/usr/bin/env python3
"""仅支持唯一、由 systemd 管理且使用 Ubuntu 默认配置的 Nginx。"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import signal
import subprocess
import sys

PROC_ROOT = Path("/proc")
MAIN_CONFIG = Path("/etc/nginx/nginx.conf")
SITE_CONFIG = Path("/etc/nginx/conf.d/yia-blog.conf")
MASTER_PREFIX = "nginx: master process "


class PreflightError(Exception):
    pass


def command(arguments):
    # Nginx 诊断可能引用其他站点的配置；不把原始输出带入部署日志。
    try:
        result = subprocess.run(arguments, capture_output=True, text=True,
                                check=False, timeout=15)
    except (OSError, subprocess.TimeoutExpired) as error:
        raise PreflightError("无法执行 Nginx 实例检查，请在服务器本机检查。") from error
    if result.returncode:
        raise PreflightError("Nginx 实例或配置检查失败；未重载，请在服务器本机检查。")
    return result


def validate_arguments(title, executable):
    # /proc 中 Nginx 的进程标题会合并 argv。只识别默认启动方式，不尝试执行它。
    arguments = shlex.split(title[len(MASTER_PREFIX):])
    if not arguments:
        raise PreflightError("无法确认 Nginx 启动参数。")
    binary = shutil.which(arguments.pop(0))
    if not binary or Path(binary).resolve() != executable:
        raise PreflightError("Nginx 启动命令与运行中的可执行文件不一致。")
    configured = False
    while arguments:
        option = arguments.pop(0)
        if option == "-c" and not configured and arguments:
            if arguments.pop(0) != str(MAIN_CONFIG):
                raise PreflightError("发现自定义 Nginx 配置，须针对现有实例单独部署。")
            configured = True
        elif option == "-g":
            directives = [item.strip() for item in " ".join(arguments).split(";")]
            if directives[-1] or not directives[:-1]:
                raise PreflightError("无法确认 Nginx 全局启动参数。")
            normalized = [" ".join(item.split()) for item in directives[:-1]]
            if (len(normalized) != len(set(normalized)) or
                    any(item not in ("daemon on", "master_process on") for item in normalized)):
                raise PreflightError("发现非默认 Nginx 全局参数，须单独检查。")
            arguments.clear()
        else:
            raise PreflightError("发现非默认 Nginx 启动参数，须针对现有实例单独部署。")


def instance_identity():
    main_pid = command(["systemctl", "show", "nginx.service", "--property=MainPID", "--value"]).stdout.strip()
    if not main_pid.isdecimal() or int(main_pid) <= 0:
        raise PreflightError("nginx.service 没有有效的 MainPID。")
    masters = []
    for directory in PROC_ROOT.iterdir():
        if not directory.name.isdecimal():
            continue
        try:
            title = (directory / "cmdline").read_bytes().split(b"\0", 1)[0]
        except FileNotFoundError:
            continue  # 与预检无关的短进程可能刚好退出。
        if title.startswith(MASTER_PREFIX.encode()):
            masters.append((directory, title.decode("utf-8")))
    if len(masters) != 1 or masters[0][0].name != main_pid:
        raise PreflightError("自动首次安装仅支持唯一且匹配 nginx.service 的 Nginx master；须单独检查现有实例。")
    directory, title = masters[0]
    executable = (directory / "exe").resolve(strict=True)
    available_binary = shutil.which("nginx")
    if not available_binary or Path(available_binary).resolve() != executable:
        raise PreflightError("PATH 中的 Nginx 与运行中的实例不一致。")
    validate_arguments(title, executable)
    # stat 的 comm 字段可能含空格或括号；最后一个右括号后才是固定字段。
    stat_fields = (directory / "stat").read_text().rsplit(") ", 1)[1].split()
    start_time = stat_fields[19]
    if not start_time.isdecimal():
        raise PreflightError("无法确认 Nginx 进程启动时间。")
    return {"pid": int(main_pid), "start_time": start_time,
            "binary": str(executable), "command": title}


def has_default_include(source):
    # 检查 main 文件的 http 上下文；忽略注释和引号中的伪 include。
    lexer = shlex.shlex(source, posix=True, punctuation_chars="{};")
    lexer.whitespace_split = True
    scope, directive = [], []
    for token in lexer:
        tokens = list(token) if token and set(token) <= set("{};") else [token]
        for item in tokens:
            if item == "{":
                scope.append(directive[0] if directive else "")
                directive = []
            elif item == "}":
                if not scope:
                    return False
                scope.pop()
                directive = []
            elif item == ";":
                if scope == ["http"] and directive == ["include", str(SITE_CONFIG.parent / "*.conf")]:
                    return True
                directive = []
            else:
                directive.append(item)
    return False


def config_fingerprints(expanded):
    markers = list(re.finditer(r"^# configuration file (.+):$", expanded, re.MULTILINE))
    fingerprints = {}
    for index, marker in enumerate(markers):
        path = marker.group(1)
        if path in fingerprints:
            raise PreflightError("Nginx 配置被重复包含，须单独检查配置树。")
        end = markers[index + 1].start() if index + 1 < len(markers) else len(expanded)
        content = expanded[marker.end():end].strip("\r\n")
        fingerprints[path] = hashlib.sha256(content.encode()).hexdigest()
    if str(MAIN_CONFIG) not in fingerprints:
        raise PreflightError("无法确认 Nginx 实际加载的默认配置树。")
    return fingerprints


def inspect_instance():
    identity = instance_identity()
    if MAIN_CONFIG.is_symlink() or not has_default_include(MAIN_CONFIG.read_text()):
        raise PreflightError("默认 Nginx main 配置未直接包含 http 下的 conf.d/*.conf，须单独部署。")
    version = command([identity["binary"], "-V"])
    version_text = version.stdout + version.stderr
    build_arguments = shlex.split(version_text.split("configure arguments:", 1)[1])
    configured = [item.split("=", 1)[1] for item in build_arguments if item.startswith("--conf-path=")]
    if configured != [str(MAIN_CONFIG)]:
        raise PreflightError("Nginx 编译时的默认配置路径不匹配，须单独检查。")
    command([identity["binary"], "-t", "-c", str(MAIN_CONFIG)])
    expanded = command([identity["binary"], "-T", "-c", str(MAIN_CONFIG)]).stdout
    fingerprints = config_fingerprints(expanded)
    if instance_identity() != identity:
        raise PreflightError("检查期间 Nginx 实例发生变化；未重载，请重新检查。")
    return {"instance": identity, "configs": fingerprints}


def verify_instance(expected, with_blog=False):
    observed = inspect_instance()
    if with_blog:
        if str(SITE_CONFIG) in expected["configs"]:
            raise PreflightError("初始配置已包含博客，不能用于首次安装。")
        if observed["configs"].pop(str(SITE_CONFIG), None) is None:
            raise PreflightError("博客配置未进入实际 Nginx 配置树；未重载。")
    if observed != expected:
        raise PreflightError("预检后 Nginx 实例或已有配置发生变化；未重载，请单独检查。")


def reload_instance(expected):
    verify_instance(expected, with_blog=True)
    # 在发信号前重读 PID、启动时间和可执行文件，防止重载了检查之后替换的实例。
    if instance_identity() != expected["instance"]:
        raise PreflightError("重载前 Nginx 实例发生变化；未重载。")
    os.kill(expected["instance"]["pid"], signal.SIGHUP)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("inspect", "verify", "reload"))
    parser.add_argument("--expected")
    arguments = parser.parse_args()
    try:
        if arguments.action == "inspect":
            print(json.dumps(inspect_instance(), separators=(",", ":")))
        else:
            if not arguments.expected:
                raise PreflightError("校验或重载需要首次预检结果。")
            expected = json.loads(arguments.expected)
            if arguments.action == "verify":
                verify_instance(expected)
            else:
                reload_instance(expected)
    except (PreflightError, OSError, ValueError, IndexError, KeyError, TypeError) as error:
        message = str(error) if isinstance(error, PreflightError) else "无法可靠读取 Nginx 状态；未重载，请在服务器本机检查。"
        print("停止：" + message, file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
