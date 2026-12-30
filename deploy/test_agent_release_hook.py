"""Offline contracts for explicit release interception and trusted gate invocation."""
import importlib.util
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest import mock


SPEC = importlib.util.spec_from_file_location("agent_release_hook", Path(__file__).with_name("agent_release_hook.py"))
HOOK = importlib.util.module_from_spec(SPEC)
sys.modules[SPEC.name] = HOOK
SPEC.loader.exec_module(HOOK)


class ReleaseHookTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.repository = Path(self.temporary.name).resolve()
        (self.repository / "deploy").mkdir()
        (self.repository / "deploy" / "build-release.ps1").write_text("# fixture", encoding="utf-8")
        self.validated = []

    def validator(self, parameters, cwd, repository):
        self.validated.append((parameters, cwd, repository))
        return HOOK.Decision(True)

    def command(self, prefix="pwsh -NoProfile -File"):
        return (prefix + ' "deploy/build-release.ps1" -FrontendBuildDir "candidate with spaces" '
                '-FrontendBuildProof "evidence/build-proof.json" '
                '-CdnManifest "evidence/manifest.json" -CdnAcceptance "evidence/accepted.json" '
                '-PublicCdnOrigin https://1234abcd.yia-static-pilot.pages.dev')

    def evaluate(self, command, tool="Bash", field="command", validator=None):
        return HOOK.evaluate_payload({"tool_name": tool, "cwd": str(self.repository),
                                      "tool_input": {field: command}}, repository=self.repository,
                                     validator=validator or self.validator)

    def test_bash_literal_release_and_paths_with_spaces(self):
        result = self.evaluate(self.command())
        self.assertTrue(result.allowed)
        self.assertEqual(self.validated[0][0]["frontendbuilddir"], "candidate with spaces")

    def test_powershell_invocation_and_exec_command_cmd(self):
        for tool, field in (("PowerShell", "command"), ("exec_command", "cmd")):
            self.assertTrue(self.evaluate(self.command("&"), tool, field).allowed)
        self.assertEqual(len(self.validated), 2)

    def test_explicit_exec_workdir_is_used_for_literal_paths(self):
        nested = self.repository / "deploy"
        command = self.command().replace('"deploy/build-release.ps1"', '"build-release.ps1"')
        result = HOOK.evaluate_payload({"tool_name": "exec_command", "cwd": str(self.repository),
                                      "tool_input": {"cmd": command, "workdir": str(nested)}},
                                     repository=self.repository, validator=self.validator)
        self.assertTrue(result.allowed)
        self.assertEqual(self.validated[0][1], nested)

    def test_missing_required_and_moving_alias_rejected_before_gate(self):
        self.assertFalse(self.evaluate("pwsh -File deploy/build-release.ps1").allowed)
        self.assertFalse(self.evaluate(self.command().replace("1234abcd.", "")).allowed)
        self.assertFalse(self.evaluate(self.command().replace('-FrontendBuildProof "evidence/build-proof.json" ', "")).allowed)
        self.assertEqual(self.validated, [])

    def test_dynamic_value_and_opaque_command_rejected(self):
        self.assertFalse(self.evaluate(self.command().replace('"candidate with spaces"', "$candidate")).allowed)
        self.assertFalse(self.evaluate('pwsh -Command "& deploy/build-release.ps1 $arguments"').allowed)
        self.assertFalse(self.evaluate(self.command("pwsh -WorkingDirectory elsewhere -File")).allowed)
        self.assertEqual(self.validated, [])

    def test_compound_injection_never_executes_intercepted_command(self):
        marker = self.repository / "must-not-exist"
        with mock.patch.object(HOOK.subprocess, "run") as run:
            result = self.evaluate(self.command() + "; touch " + str(marker))
        self.assertFalse(result.allowed)
        run.assert_not_called()
        self.assertFalse(marker.exists())

    def test_duplicate_and_unknown_parameters_rejected(self):
        self.assertFalse(self.evaluate(self.command() + " -CdnManifest second.json").allowed)
        self.assertFalse(self.evaluate(self.command() + " -SkipChecks true").allowed)

    def test_backend_tool_paths_are_literal_parameters_without_bypassing_the_gate(self):
        command = self.command() + (' -BackendGoExecutable "tools/go.exe" '
            '-BackendCacheRoot "cache/build" -BackendModuleCache "cache/modules" -BackendTempRoot "cache/temp" '
            '-BackendAllowedSkips "checks/skips.json"')
        self.assertTrue(self.evaluate(command).allowed)
        self.assertEqual(self.validated[-1][0]['backendmodulecache'], 'cache/modules')
        self.assertEqual(self.validated[-1][0]['backendcacheroot'], 'cache/build')
        self.assertFalse(self.evaluate(command + ' -BackendModuleCache duplicate').allowed)
        self.assertFalse(self.evaluate(command + '; touch marker').allowed)

    def test_read_only_commands_and_unknown_tools_are_unaffected(self):
        for command in ("Get-Content -LiteralPath deploy/build-release.ps1",
                        "rg CDN deploy/build-release.ps1", "git diff -- deploy/build-release.ps1",
                        "ssh example.invalid", "npm run build"):
            self.assertTrue(self.evaluate(command).allowed)
        self.assertTrue(HOOK.evaluate_payload({"tool_name": "apply_patch", "tool_input": {}},
                                             repository=self.repository).allowed)
        self.assertEqual(self.validated, [])

    def test_read_then_release_compound_is_not_mistaken_for_read_only(self):
        self.assertFalse(self.evaluate("Get-Content deploy/build-release.ps1; " + self.command()).allowed)

    def test_compound_reads_and_read_pipeline_are_unaffected(self):
        self.assertTrue(self.evaluate("Get-Content deploy/build-release.ps1; rg CDN deploy/build-release.ps1").allowed)
        self.assertTrue(self.evaluate("Get-Content deploy/build-release.ps1 | Out-String").allowed)
        self.assertEqual(self.validated, [])

    def test_release_source_cannot_be_piped_to_known_executor(self):
        for executor in ("Invoke-Expression", "iex", "pwsh -Command -"):
            self.assertFalse(self.evaluate("Get-Content deploy/build-release.ps1 | " + executor).allowed)
        self.assertFalse(self.evaluate("Get-Content deploy/build-release.ps1 | Out-String | Invoke-Expression").allowed)
        self.assertEqual(self.validated, [])

    def test_foreign_script_is_not_validated_as_this_project(self):
        command = self.command().replace('"deploy/build-release.ps1"', '"../foreign/build-release.ps1"')
        self.assertFalse(self.evaluate(command).allowed)
        self.assertEqual(self.validated, [])

    def test_gate_failure_blocks_even_when_command_has_all_parameters(self):
        result = self.evaluate(self.command(), validator=lambda *_: HOOK.Decision(False, "fixture gate failed"))
        self.assertFalse(result.allowed)
        self.assertEqual(result.reason, "fixture gate failed")

    def test_only_fixed_gate_arguments_are_passed_to_subprocess(self):
        gate = self.repository / "deploy" / "release_gate.py"
        gate.write_text("# fixture", encoding="utf-8")
        with mock.patch.object(HOOK.subprocess, "run", return_value=subprocess.CompletedProcess([], 0, '{"passed":true}', "")) as run:
            self.assertTrue(self.evaluate(self.command(), validator=HOOK.check_inputs).allowed)
        args, kwargs = run.call_args
        self.assertEqual(args[0][:4], [sys.executable, "-B", str(gate), "check-inputs"])
        self.assertEqual(args[0][4:6], ["--build-dir", str(self.repository / "candidate with spaces")])
        self.assertFalse(kwargs["shell"])
        self.assertNotIn(self.command(), args[0])

    def test_gate_nonzero_invalid_json_and_timeout_are_rejected(self):
        (self.repository / "deploy" / "release_gate.py").write_text("# fixture", encoding="utf-8")
        for process in (subprocess.CompletedProcess([], 1, '{"passed":true}', ""),
                        subprocess.CompletedProcess([], 0, "invalid", ""),
                        subprocess.CompletedProcess([], 0, '{"passed":false}', "")):
            with mock.patch.object(HOOK.subprocess, "run", return_value=process):
                self.assertFalse(self.evaluate(self.command(), validator=HOOK.check_inputs).allowed)
        with mock.patch.object(HOOK.subprocess, "run", side_effect=subprocess.TimeoutExpired([], 15)):
            self.assertFalse(self.evaluate(self.command(), validator=HOOK.check_inputs).allowed)

    def test_both_platforms_emit_documented_deny_json_for_invalid_input(self):
        for platform in ("codex", "claude"):
            with mock.patch.object(sys, "argv", ["hook", "--platform", platform]), \
                 mock.patch.object(sys, "stdin", io.StringIO("{broken")), \
                 mock.patch.object(sys, "stdout", io.StringIO()) as stdout:
                HOOK.main()
            output = json.loads(stdout.getvalue())["hookSpecificOutput"]
            self.assertEqual(output["hookEventName"], "PreToolUse")
            self.assertEqual(output["permissionDecision"], "deny")
        self.assertEqual(HOOK.output(HOOK.Decision(True)), {})


if __name__ == "__main__":
    unittest.main()
