"""Adapt supported Agent PreToolUse inputs to the shared, read-only release gate.

This hook covers explicit calls to this repository's build-release.ps1. The
packager and CI remain authoritative; shell interception cannot cover arbitrary
indirect calls, other clients, or manual server operations.
"""
from __future__ import annotations

import argparse
from dataclasses import dataclass
import io
import json
from pathlib import Path
import re
import shlex
import subprocess
import sys
from typing import Callable


REPOSITORY = Path(__file__).resolve().parent.parent
MAX_INPUT = 64 << 10
SHELL_TOOLS = {"Bash", "PowerShell", "powershell", "exec_command", "shell_command"}
REQUIRED = {"frontendbuilddir", "frontendbuildproof", "cdnmanifest", "cdnacceptance", "publiccdnorigin"}
OPTIONAL = {"outputroot", "backendgoexecutable", "backendcacheroot", "backendmodulecache", "backendtemproot", "backendallowedskips"}
READ_COMMANDS = {
    "get-content", "get-childitem", "get-item", "get-filehash", "test-path",
    "resolve-path", "select-string", "rg", "cat", "type", "echo", "write-output",
}
WRAPPERS = {"pwsh", "powershell"}
PIPE_EXECUTORS = {"invoke-expression", "iex", "bash", "sh", "pwsh", "powershell", "cmd", "python", "python3", "node"}
PINNED_CDN = re.compile(r"https://[a-f0-9]{8}\.yia-static-pilot\.pages\.dev\Z")


@dataclass(frozen=True)
class Decision:
    allowed: bool
    reason: str = ""


def deny(reason: str) -> Decision:
    return Decision(False, reason)


def _literal(token: str) -> str:
    if token[:1] in {"'", '"'}:
        if len(token) < 2 or token[-1] != token[0] or token[0] in token[1:-1]:
            raise ValueError("Unsupported quoted token")
        return token[1:-1]
    if "'" in token or '"' in token:
        raise ValueError("Unsupported concatenated token")
    return token


def _tokens(command: str) -> list[str]:
    lexer = shlex.shlex(command, posix=False, punctuation_chars=";&|()<>")
    lexer.whitespace_split = True
    lexer.commenters = ""
    return [_literal(token) for token in lexer]


def _basename(value: str) -> str:
    return value.replace("\\", "/").rsplit("/", 1)[-1].casefold()


def _path(value: str, cwd: Path) -> Path:
    path = Path(value)
    return (path if path.is_absolute() else cwd / path).resolve()


def _read_argument(tokens: list[str], target: int) -> bool:
    for index in range(target + 1, len(tokens)):
        if tokens[index] in {";", "&&", "||"}:
            break
        if tokens[index] == "|" and index + 1 < len(tokens) and \
                _basename(tokens[index + 1]).removesuffix(".exe") in PIPE_EXECUTORS:
            return False
    start = 0
    for index in range(target):
        if tokens[index] in {";", "&&", "||", "|"}:
            start = index + 1
    if start >= target:
        return False
    first = _basename(tokens[start]).removesuffix(".exe")
    return first in READ_COMMANDS or (first == "git" and start + 1 < target
                                    and tokens[start + 1] in {"diff", "show", "status", "log", "add"})


def check_inputs(parameters: dict[str, str], cwd: Path, repository: Path) -> Decision:
    """Invoke only the trusted local verifier; never execute the intercepted command."""
    gate = repository / "deploy" / "release_gate.py"
    if not gate.is_file() or gate.is_symlink():
        return deny("统一发布检查程序不存在或不是普通文件，请先完成本机发布保障。")
    command = [
        sys.executable, "-B", str(gate), "check-inputs",
        "--build-dir", str(_path(parameters["frontendbuilddir"], cwd)),
        "--build-proof", str(_path(parameters["frontendbuildproof"], cwd)),
        "--manifest", str(_path(parameters["cdnmanifest"], cwd)),
        "--cdn-acceptance", str(_path(parameters["cdnacceptance"], cwd)),
        "--cdn-origin", parameters["publiccdnorigin"],
    ]
    try:
        process = subprocess.run(
            command, capture_output=True, text=True, encoding="utf-8", timeout=15,
            cwd=repository, shell=False,
        )
        if len(process.stdout) > MAX_INPUT:
            return deny("发布检查返回异常，请直接运行统一发布检查并核对结果。")
        result = json.loads(process.stdout)
        if process.returncode == 0 and isinstance(result, dict) and result.get("passed") is True:
            return Decision(True)
    except (OSError, ValueError, subprocess.TimeoutExpired):
        return deny("无法完成本机发布输入检查，请先直接运行统一发布检查。")
    return deny("发布输入未通过统一检查：请核对当前构建、CDN 清单及真实资源验收回执。")


Validator = Callable[[dict[str, str], Path, Path], Decision]


def evaluate_command(command: str, cwd: Path, repository: Path,
                     validator: Validator = check_inputs) -> Decision:
    """Validate a fixed release invocation without interpreting shell expressions."""
    if "build-release.ps1" not in command.casefold():
        return Decision(True)
    try:
        tokens = _tokens(command)
    except ValueError:
        return deny("发布命令无法安全解析，请使用固定文件路径和字面参数调用 build-release.ps1。")
    if not tokens:
        return Decision(True)
    targets = [index for index, token in enumerate(tokens) if _basename(token) == "build-release.ps1"]
    if not targets:
        # An opaque -Command string can contain a release invocation. It is
        # intentionally not evaluated or recursively expanded by this hook.
        if _basename(tokens[0]).removesuffix(".exe") in WRAPPERS:
            return deny("请用 -File 显式调用发布入口，Hook 不展开 -Command 内的发布表达式。")
        return Decision(True)
    if all(_read_argument(tokens, target) for target in targets):
        return Decision(True)
    first = _basename(tokens[0]).removesuffix(".exe")
    if tokens[0] == "&":
        tokens = tokens[1:]
        targets = [index - 1 for index in targets]
    if not tokens or len(targets) != 1:
        return deny("一次只允许显式调用一个发布入口，请拆开复合命令。")
    target = targets[0]
    first = _basename(tokens[0]).removesuffix(".exe")
    if target != 0:
        if first not in WRAPPERS or target < 2 or tokens[target - 1].casefold() != "-file":
            return deny("发布调用格式无法确认，请直接调用 build-release.ps1 或使用 pwsh -File。")
        prefix = tokens[1:target - 1]
        index = 0
        while index < len(prefix):
            option = prefix[index].casefold()
            if option == "-executionpolicy" and index + 1 < len(prefix) and prefix[index + 1].casefold() in {
                "allsigned", "remotesigned", "restricted", "unrestricted", "bypass", "default",
            }:
                index += 2
            elif option in {"-noprofile", "-nologo", "-noninteractive"}:
                index += 1
            else:
                return deny("发布 Shell 启动参数无法确认，请使用固定 -File 调用和常规启动选项。")
    if any(re.search(r"[$`%*?\r\n{}]", token) or token in {";", "&&", "&", "|", "||", "(", ")", "<", ">"}
           for token in tokens):
        return deny("发布命令须使用固定字面路径和参数，不能包含变量、通配符或复合执行。")
    if _path(tokens[target], cwd) != (repository / "deploy" / "build-release.ps1").resolve():
        return deny("发布入口不属于当前项目，请使用本项目 deploy/build-release.ps1。")
    parameters: dict[str, str] = {}
    arguments = tokens[target + 1:]
    index = 0
    while index < len(arguments):
        argument = arguments[index]
        if not argument.startswith("-"):
            return deny("发布参数必须显式命名，不能使用位置参数。")
        name, separator, value = argument[1:].partition(":")
        name = name.casefold()
        if name not in REQUIRED | OPTIONAL or name in parameters:
            return deny("发布参数未知或重复，请使用发布文档中的固定参数。")
        if not separator:
            index += 1
            if index >= len(arguments) or arguments[index].startswith("-"):
                return deny("发布参数缺少明确值，请先填写本机候选和验收回执。")
            value = arguments[index]
        if not value:
            return deny("发布参数不能为空。")
        parameters[name] = value
        index += 1
    if not REQUIRED.issubset(parameters):
        return deny("发布必须提供 -FrontendBuildDir、-FrontendBuildProof、-CdnManifest、-CdnAcceptance 和 -PublicCdnOrigin。")
    if not PINNED_CDN.fullmatch(parameters["publiccdnorigin"]):
        return deny("发布必须使用已验收的八位部署域，不能使用会移动的 CDN 别名。")
    return validator(parameters, cwd, repository)


def evaluate_payload(payload: object, *, repository: Path = REPOSITORY,
                     validator: Validator = check_inputs) -> Decision:
    if not isinstance(payload, dict) or not isinstance(payload.get("tool_name"), str):
        return deny("Hook 输入格式无法确认，未执行发布命令。")
    if payload["tool_name"] not in SHELL_TOOLS:
        return Decision(True)
    values = payload.get("tool_input")
    if not isinstance(values, dict):
        return deny("Shell 工具输入缺失，无法核验发布调用。")
    command = values.get("command", values.get("cmd"))
    if not isinstance(command, str) or not command or len(command) > MAX_INPUT:
        return deny("Shell 命令缺失或过长，无法核验发布调用。")
    cwd = values.get("workdir", payload.get("cwd", str(repository)))
    if not isinstance(cwd, str) or not cwd:
        return deny("Hook 工作目录无法确认。")
    return evaluate_command(command, Path(cwd).resolve(), repository.resolve(), validator)


def output(decision: Decision) -> dict:
    # Codex and Claude document this PreToolUse deny shape. Empty JSON adds no
    # permission override, so the platform's normal policy continues to apply.
    return {} if decision.allowed else {"hookSpecificOutput": {
        "hookEventName": "PreToolUse", "permissionDecision": "deny",
        "permissionDecisionReason": decision.reason,
    }}


def main() -> None:
    for stream in (sys.stdin, sys.stdout):
        if isinstance(stream, io.TextIOWrapper):
            stream.reconfigure(encoding="utf-8")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--platform", choices=("codex", "claude"), required=True)
    parser.parse_args()
    try:
        raw = sys.stdin.read(MAX_INPUT + 1)
        if len(raw) > MAX_INPUT:
            raise ValueError("Hook input too large")
        decision = evaluate_payload(json.loads(raw))
    except (OSError, ValueError, TypeError):
        decision = deny("Hook 输入无法解析，未执行发布命令，请核对本端 Hook 配置。")
    print(json.dumps(output(decision), ensure_ascii=True))


if __name__ == "__main__":
    main()
