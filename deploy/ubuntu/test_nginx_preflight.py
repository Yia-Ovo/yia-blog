#!/usr/bin/env python3
"""模拟 /proc、systemd 和 Nginx；不发真实信号、不访问生产配置。"""
import contextlib
import importlib.util
import io
import json
from pathlib import Path, PurePosixPath
import shlex
import signal
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

SPEC = importlib.util.spec_from_file_location("nginx_preflight", Path(__file__).with_name("nginx-preflight.py"))
PREFLIGHT = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(PREFLIGHT)


class NginxPreflightTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix="yia-nginx-preflight-")
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.proc = self.root / "proc"
        self.proc.mkdir()
        self.main_config = self.root / "nginx.conf"
        self.site_config = PurePosixPath("/etc/nginx/conf.d/yia-blog.conf")
        self.main_config.write_text("events {}\nhttp { include /etc/nginx/conf.d/*.conf; }\n", encoding="utf-8")
        self.pid = 123
        self.add_master(self.pid)
        self.binary = self.proc / str(self.pid) / "exe"
        self.main_pid = str(self.pid)
        self.configured_path = str(self.main_config)
        self.extra_configs = {"/etc/nginx/mime.types": "types { text/html html; }\n"}
        self.failed_command = None
        self.after_dump = None
        self.calls = []
        for name, value in (("PROC_ROOT", self.proc), ("MAIN_CONFIG", self.main_config),
                            ("SITE_CONFIG", self.site_config)):
            patcher = mock.patch.object(PREFLIGHT, name, value)
            patcher.start()
            self.addCleanup(patcher.stop)
        patcher = mock.patch.object(PREFLIGHT.subprocess, "run", side_effect=self.run_command)
        patcher.start()
        self.addCleanup(patcher.stop)
        patcher = mock.patch.object(PREFLIGHT.shutil, "which", side_effect=self.which)
        patcher.start()
        self.addCleanup(patcher.stop)
        # Windows 没有 SIGHUP；补足常量后仍只调用 mock，Linux 行为不变。
        patcher = mock.patch.object(PREFLIGHT.signal, "SIGHUP", 1, create=True)
        patcher.start()
        self.addCleanup(patcher.stop)
        patcher = mock.patch.object(PREFLIGHT.os, "kill")
        self.kill = patcher.start()
        self.addCleanup(patcher.stop)

    def add_master(self, pid, arguments="-g daemon on; master_process on;", started="6789"):
        directory = self.proc / str(pid)
        directory.mkdir(exist_ok=True)
        (directory / "cmdline").write_bytes(("nginx: master process nginx " + arguments).strip().encode() + b"\0")
        (directory / "exe").write_text("fake executable", encoding="utf-8")
        self.set_start_time(pid, started)

    def set_start_time(self, pid, started):
        fields = ["S"] + ["0"] * 18 + [started]
        (self.proc / str(pid) / "stat").write_text(f"{pid} (nginx master) " + " ".join(fields), encoding="utf-8")

    def which(self, name):
        return str(self.binary) if name in ("nginx", str(self.binary)) else None

    def run_command(self, arguments, **options):
        self.calls.append(arguments)
        self.assertTrue(options["capture_output"])
        self.assertEqual(options["timeout"], 15)
        if arguments == ["systemctl", "show", "nginx.service", "--property=MainPID", "--value"]:
            return subprocess.CompletedProcess(arguments, 0, self.main_pid + "\n", "")
        self.assertEqual(arguments[0], str(self.binary))
        action = arguments[1]
        if action == self.failed_command:
            return subprocess.CompletedProcess(arguments, 1, "DO_NOT_LOG_SECRET", "DO_NOT_LOG_SECRET")
        if action == "-V":
            version = "nginx version: nginx/1.24.0\nconfigure arguments: --conf-path=" + shlex.quote(self.configured_path)
            return subprocess.CompletedProcess(arguments, 0, "", version)
        self.assertEqual(arguments[2:], ["-c", str(self.main_config)])
        if action == "-t":
            return subprocess.CompletedProcess(arguments, 0, "", "configuration test is successful")
        self.assertEqual(action, "-T")
        configs = {str(self.main_config): self.main_config.read_text(encoding="utf-8"), **self.extra_configs}
        expanded = "".join(f"# configuration file {path}:\n{content}\n" for path, content in configs.items())
        if self.after_dump:
            self.after_dump()
        return subprocess.CompletedProcess(arguments, 0, expanded, "")

    def install_blog(self):
        self.extra_configs[str(self.site_config)] = "server { listen 127.0.0.1:18080; }\n"

    def test_standard_single_instance_inspects_without_mutation(self):
        self.extra_configs["/etc/nginx/conf.d/existing.conf"] = "# DO_NOT_LOG_SECRET\n"
        state = PREFLIGHT.inspect_instance()
        self.assertEqual(state["instance"]["pid"], self.pid)
        self.assertEqual(state["instance"]["start_time"], "6789")
        self.assertNotIn("DO_NOT_LOG_SECRET", json.dumps(state))
        self.kill.assert_not_called()
        self.assertTrue(all(call[0] == "systemctl" or call[1] in ("-V", "-t", "-T") for call in self.calls))

    def test_explicit_default_config_and_standard_globals_are_supported(self):
        self.add_master(self.pid, "-c " + shlex.quote(str(self.main_config)) + " -g daemon on; master_process on;")
        PREFLIGHT.inspect_instance()
        self.kill.assert_not_called()

    def test_bare_default_launch_is_supported(self):
        self.add_master(self.pid, "")
        PREFLIGHT.inspect_instance()

    def test_multiple_masters_are_rejected_before_nginx_commands(self):
        self.add_master(456, "-c /etc/sing-box/nginx.conf")
        with self.assertRaises(PREFLIGHT.PreflightError):
            PREFLIGHT.inspect_instance()
        self.assertEqual(len(self.calls), 1)
        self.kill.assert_not_called()

    def test_missing_or_mismatched_systemd_pid_is_rejected(self):
        for pid in ("0", "456", "", "not-a-pid"):
            with self.subTest(pid=pid):
                self.main_pid = pid
                with self.assertRaises(PREFLIGHT.PreflightError):
                    PREFLIGHT.inspect_instance()
        self.kill.assert_not_called()

    def test_missing_master_is_rejected(self):
        (self.proc / str(self.pid) / "cmdline").unlink()
        with self.assertRaises(PREFLIGHT.PreflightError):
            PREFLIGHT.inspect_instance()
        self.kill.assert_not_called()

    def test_nondefault_launch_options_are_rejected(self):
        for arguments in ("-c /etc/sing-box/nginx.conf", "-p /custom-prefix",
                          "-g daemon off;", "-g pid /tmp/other.pid;",
                          "-g daemon on; daemon on;", "-g master_process off;", "-q"):
            with self.subTest(arguments=arguments):
                self.add_master(self.pid, arguments)
                with self.assertRaises(PREFLIGHT.PreflightError):
                    PREFLIGHT.inspect_instance()
        self.kill.assert_not_called()

    def test_path_binary_mismatch_is_rejected(self):
        with mock.patch.object(PREFLIGHT.shutil, "which", return_value=str(self.root / "another-nginx")):
            with self.assertRaises(PREFLIGHT.PreflightError):
                PREFLIGHT.inspect_instance()
        self.kill.assert_not_called()

    def test_nondefault_compiled_config_path_is_rejected(self):
        self.configured_path = "/usr/local/nginx/conf/nginx.conf"
        with self.assertRaises(PREFLIGHT.PreflightError):
            PREFLIGHT.inspect_instance()
        self.kill.assert_not_called()

    def test_comment_string_and_nested_include_do_not_qualify(self):
        configurations = (
            "# http { include /etc/nginx/conf.d/*.conf; }\nevents {}",
            'http { log_format fake "include /etc/nginx/conf.d/*.conf;"; }',
            "http { server { include /etc/nginx/conf.d/*.conf; } }",
            "include /etc/nginx/conf.d/*.conf;\nhttp {}",
            "http { include /etc/another-directory/*.conf; }",
        )
        for source in configurations:
            with self.subTest(source=source):
                self.main_config.write_text(source, encoding="utf-8")
                with self.assertRaises(PREFLIGHT.PreflightError):
                    PREFLIGHT.inspect_instance()
        self.kill.assert_not_called()

    def test_quoted_default_include_is_supported(self):
        self.main_config.write_text('events {}\nhttp { include "/etc/nginx/conf.d/*.conf"; }', encoding="utf-8")
        PREFLIGHT.inspect_instance()

    def test_baseline_verification_accepts_unchanged_state(self):
        expected = PREFLIGHT.inspect_instance()
        PREFLIGHT.verify_instance(expected)
        self.kill.assert_not_called()

    def test_reload_only_signals_the_confirmed_master_after_loaded_blog(self):
        expected = PREFLIGHT.inspect_instance()
        self.install_blog()
        PREFLIGHT.reload_instance(expected)
        self.kill.assert_called_once_with(self.pid, signal.SIGHUP)
        self.assertFalse(any(call[:2] == ["systemctl", "reload"] for call in self.calls))

    def test_unloaded_blog_never_signals_master(self):
        expected = PREFLIGHT.inspect_instance()
        with self.assertRaises(PREFLIGHT.PreflightError):
            PREFLIGHT.reload_instance(expected)
        self.kill.assert_not_called()

    def test_existing_blog_is_not_a_first_install_baseline(self):
        self.install_blog()
        expected = PREFLIGHT.inspect_instance()
        with self.assertRaises(PREFLIGHT.PreflightError):
            PREFLIGHT.reload_instance(expected)
        self.kill.assert_not_called()

    def test_syntax_or_dump_failure_never_signals_master(self):
        expected = PREFLIGHT.inspect_instance()
        self.install_blog()
        for flag in ("-t", "-T"):
            with self.subTest(flag=flag):
                self.failed_command = flag
                with self.assertRaises(PREFLIGHT.PreflightError):
                    PREFLIGHT.reload_instance(expected)
        self.kill.assert_not_called()

    def test_changed_existing_config_never_signals_master(self):
        expected = PREFLIGHT.inspect_instance()
        self.install_blog()
        self.extra_configs["/etc/nginx/mime.types"] += "# changed by another operator\n"
        with self.assertRaises(PREFLIGHT.PreflightError):
            PREFLIGHT.reload_instance(expected)
        self.kill.assert_not_called()

    def test_added_or_removed_unrelated_config_never_signals_master(self):
        expected = PREFLIGHT.inspect_instance()
        original = dict(self.extra_configs)
        for action in ("add", "remove"):
            with self.subTest(action=action):
                self.extra_configs = dict(original)
                self.install_blog()
                if action == "add":
                    self.extra_configs["/etc/nginx/conf.d/other.conf"] = "server {}\n"
                else:
                    del self.extra_configs["/etc/nginx/mime.types"]
                with self.assertRaises(PREFLIGHT.PreflightError):
                    PREFLIGHT.reload_instance(expected)
        self.kill.assert_not_called()

    def test_master_restarted_during_config_check_never_signals(self):
        expected = PREFLIGHT.inspect_instance()
        self.install_blog()
        self.after_dump = lambda: self.set_start_time(self.pid, "9999")
        with self.assertRaises(PREFLIGHT.PreflightError):
            PREFLIGHT.reload_instance(expected)
        self.kill.assert_not_called()

    def test_master_restarted_immediately_before_signal_is_rejected(self):
        expected = PREFLIGHT.inspect_instance()
        self.install_blog()
        real_identity = PREFLIGHT.instance_identity
        calls = 0
        def identity_with_restart():
            nonlocal calls
            calls += 1
            if calls == 3:
                self.set_start_time(self.pid, "9999")
            return real_identity()
        with mock.patch.object(PREFLIGHT, "instance_identity", side_effect=identity_with_restart):
            with self.assertRaises(PREFLIGHT.PreflightError):
                PREFLIGHT.reload_instance(expected)
        self.kill.assert_not_called()

    def test_cli_redacts_failed_diagnostics(self):
        self.failed_command = "-t"
        stderr = io.StringIO()
        with mock.patch.object(sys, "argv", ["nginx-preflight.py", "inspect"]), contextlib.redirect_stderr(stderr):
            self.assertEqual(PREFLIGHT.main(), 1)
        self.assertNotIn("DO_NOT_LOG_SECRET", stderr.getvalue())
        self.kill.assert_not_called()

    def test_cli_fails_closed_when_proc_is_unreadable(self):
        stderr = io.StringIO()
        with mock.patch.object(PREFLIGHT, "instance_identity", side_effect=PermissionError("DO_NOT_LOG_SECRET")):
            with mock.patch.object(sys, "argv", ["nginx-preflight.py", "inspect"]), contextlib.redirect_stderr(stderr):
                self.assertEqual(PREFLIGHT.main(), 1)
        self.assertNotIn("DO_NOT_LOG_SECRET", stderr.getvalue())
        self.kill.assert_not_called()

    def test_missing_main_marker_rejects_unverifiable_config_dump(self):
        with self.assertRaises(PREFLIGHT.PreflightError):
            PREFLIGHT.config_fingerprints("# configuration file /other/nginx.conf:\nevents {}\n")

    def test_unrelated_short_lived_process_does_not_block_inspection(self):
        (self.proc / "999").mkdir()
        worker = self.proc / "888"
        worker.mkdir()
        (worker / "cmdline").write_bytes(b"nginx: worker process\0")
        PREFLIGHT.inspect_instance()


if __name__ == "__main__":
    unittest.main(verbosity=2)
