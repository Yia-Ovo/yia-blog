"""Windows 启动器隔离验证；编译和运行仅在执行本测试时发生。"""
import argparse
import ctypes
from ctypes import wintypes
import hashlib
import json
import os
from pathlib import Path
import secrets
import subprocess
import sys
import tempfile
import time
import unittest


HERE = Path(__file__).resolve().parent
HIDDEN = getattr(subprocess, 'CREATE_NO_WINDOW', 0)
LAUNCHER = None
COMPILER = None


FAKE_CLI_SOURCE = r'''
using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Reflection;
using System.Text;
using System.Threading;
using System.Web.Script.Serialization;

internal static class SyntheticCli
{
    private static readonly UTF8Encoding Utf8 = new UTF8Encoding(false);

    private static string Quote(string value)
    {
        StringBuilder output = new StringBuilder("\"");
        int slashes = 0;
        foreach (char character in value)
        {
            if (character == '\\') { slashes++; continue; }
            output.Append('\\', character == '"' ? slashes * 2 + 1 : slashes);
            slashes = 0;
            output.Append(character);
        }
        output.Append('\\', slashes * 2);
        output.Append('"');
        return output.ToString();
    }

    private static string FixtureFolder(string value)
    {
        string folder = Path.GetFullPath(value);
        string name = Path.GetFileName(folder.TrimEnd(Path.DirectorySeparatorChar, Path.AltDirectorySeparatorChar));
        if (!Directory.Exists(folder) || !name.StartsWith(".desktop-launcher-test-", StringComparison.Ordinal))
            throw new InvalidOperationException("Only the synthetic test directory may be used.");
        return folder;
    }

    private static void Marker(string folder, string name, int parent)
    {
        Dictionary<string, object> value = new Dictionary<string, object>();
        value["pid"] = Process.GetCurrentProcess().Id;
        value["parent_pid"] = parent;
        File.WriteAllText(Path.Combine(folder, name), new JavaScriptSerializer().Serialize(value), Utf8);
    }

    private static int Main(string[] args)
    {
        if (args.Length == 4 && args[0] == "--fixture-child")
        {
            string folder = FixtureFolder(args[1]);
            // 仅 finally 清理会触发退出事件，Job 验证期间一直保持未触发。
            // 父进程还未登记 PID 就失败时，未知 descendant 也不会永久残留。
            using (EventWaitHandle stop = EventWaitHandle.OpenExisting(args[3]))
            {
                Marker(folder, "descendant.json", Int32.Parse(args[2]));
                stop.WaitOne();
            }
            return 0;
        }
        if (args.Length == 3 && args[0] == "--fixture-hold")
        {
            string folder = FixtureFolder(args[1]);
            ProcessStartInfo start = new ProcessStartInfo();
            start.FileName = Assembly.GetExecutingAssembly().Location;
            start.Arguments = "--fixture-child " + Quote(folder) + " " + Process.GetCurrentProcess().Id.ToString() + " " + Quote(args[2]);
            start.UseShellExecute = false;
            start.CreateNoWindow = true;
            start.RedirectStandardInput = true;
            start.RedirectStandardOutput = true;
            start.RedirectStandardError = true;
            Process child = Process.Start(start);
            Marker(folder, "child.json", 0);
            // 输入写端由 Python 测试继续持有；结束 launcher 不会产生 EOF。
            using (Stream input = Console.OpenStandardInput())
            {
                byte[] chunk = new byte[4096];
                while (input.Read(chunk, 0, chunk.Length) != 0) { }
            }
            GC.KeepAlive(child);
            return 0;
        }
        byte[] payload;
        using (MemoryStream value = new MemoryStream())
        using (Stream input = Console.OpenStandardInput())
        {
            input.CopyTo(value);
            payload = value.ToArray();
        }
        Dictionary<string, object> report = new Dictionary<string, object>();
        report["argv"] = args;
        report["stdin_base64"] = Convert.ToBase64String(payload);
        byte[] header = Utf8.GetBytes(new JavaScriptSerializer().Serialize(report) + "\n");
        using (Stream output = Console.OpenStandardOutput())
        {
            output.Write(header, 0, header.Length);
            output.Write(payload, 0, payload.Length);
            output.Flush();
        }
        using (Stream error = Console.OpenStandardError())
        {
            byte[] prefix = Utf8.GetBytes("synthetic stderr\n");
            error.Write(prefix, 0, prefix.Length);
            error.WriteByte(0);
            error.WriteByte(255);
            error.Flush();
        }
        foreach (string argument in args)
            if (argument.StartsWith("--fixture-exit=", StringComparison.Ordinal))
                return Int32.Parse(argument.Substring("--fixture-exit=".Length));
        return 0;
    }
}
'''


REFLECTION_SOURCE = r'''
using System;
using System.Collections.Generic;
using System.Reflection;

internal static class SyntheticInvoker
{
    private static MethodInfo Method(string path)
    {
        Assembly assembly = Assembly.LoadFrom(path);
        Type type = assembly.GetType("DesktopProxyLauncher", true);
        if (assembly.EntryPoint == null || assembly.EntryPoint.DeclaringType != type)
            throw new InvalidOperationException("The prepared launcher entry point is not the expected type.");
        MethodInfo method = type.GetMethod("RunWithInheritedStdio",
            BindingFlags.NonPublic | BindingFlags.Static, null,
            new Type[] { typeof(string), typeof(IList<string>), typeof(bool), typeof(bool) }, null);
        if (method == null || method.ReturnType != typeof(int))
            throw new InvalidOperationException("The prepared launcher signature is unavailable.");
        return method;
    }

    private static int Main(string[] args)
    {
        try
        {
            if (args.Length == 2 && args[0] == "--inspect")
            {
                Method(args[1]);
                Console.WriteLine("validated-prepared-launcher");
                return 0;
            }
            if (args.Length != 5) return 64;
            bool ownLifetime = args[2] == "true";
            if (!ownLifetime && args[2] != "false") return 64;
            List<string> child = new List<string>();
            child.Add("--fixture-hold");
            child.Add(args[3]);
            child.Add(args[4]);
            // 绕过 Main 的真实桌面识别，仅执行同一个生产生命周期函数。
            return (int)Method(args[0]).Invoke(null,
                new object[] { args[1], child, !ownLifetime, ownLifetime });
        }
        catch (TargetInvocationException error)
        {
            Console.Error.WriteLine("Synthetic launcher invocation failed: " +
                (error.InnerException == null ? error.GetType().Name : error.InnerException.GetType().Name));
            return 70;
        }
        catch (Exception error)
        {
            Console.Error.WriteLine("Synthetic launcher inspection failed: " + error.GetType().Name);
            return 70;
        }
    }
}
'''


def temporary():
    value = tempfile.TemporaryDirectory(prefix='.desktop-launcher-test-', dir=HERE)
    folder = Path(value.name).resolve()
    if not folder.is_relative_to(HERE) or not folder.name.startswith('.desktop-launcher-test-'):
        value.cleanup()
        raise AssertionError('Test temporary directory escaped the workspace')
    return value, folder


def compiler_path():
    kernel = ctypes.WinDLL('kernel32', use_last_error=True)
    kernel.GetWindowsDirectoryW.argtypes = [wintypes.LPWSTR, wintypes.UINT]
    kernel.GetWindowsDirectoryW.restype = wintypes.UINT
    buffer = ctypes.create_unicode_buffer(32768)
    length = kernel.GetWindowsDirectoryW(buffer, len(buffer))
    if not length or length >= len(buffer):
        raise ctypes.WinError(ctypes.get_last_error())
    windows = Path(buffer.value).resolve()
    if COMPILER is not None:
        candidate = COMPILER.resolve()
        if candidate.name.lower() != 'csc.exe' or not candidate.is_file() or not candidate.is_relative_to(windows):
            raise AssertionError('--csc must select the system Windows compiler')
        return candidate
    for framework in ('Framework64', 'Framework'):
        candidate = windows / 'Microsoft.NET' / framework / 'v4.0.30319' / 'csc.exe'
        if candidate.is_file():
            return candidate
    raise AssertionError('The system .NET Framework csc.exe compiler is unavailable')


def compile_fixture(compiler, folder, name, source):
    cs = folder / (name + '.cs')
    executable = folder / (name + '.exe')
    cs.write_text(source, encoding='utf-8-sig')
    command = [str(compiler), '/nologo', '/utf8output', '/target:exe', '/platform:x64',
               '/reference:System.Web.Extensions.dll', '/out:' + str(executable), str(cs)]
    process = subprocess.Popen(command, cwd=folder, stdout=subprocess.PIPE, stderr=subprocess.PIPE, creationflags=HIDDEN)
    try:
        output, error = process.communicate(timeout=30)
    except subprocess.TimeoutExpired:
        process.kill()
        process.communicate()
        raise AssertionError('Synthetic C# fixture compilation timed out') from None
    if process.returncode != 0:
        diagnostic = (output + error)[:65536].decode('utf-8', errors='replace')
        raise AssertionError('Synthetic C# compilation failed:\n' + diagnostic)
    if not executable.is_file():
        raise AssertionError('The system compiler did not create its synthetic fixture')
    return executable


def read_marker(path):
    try:
        value = json.loads(path.read_text(encoding='utf-8'))
        if isinstance(value, dict) and type(value.get('pid')) is int and value['pid'] > 0:
            return value
    except (OSError, ValueError):
        pass
    return None


def wait_marker(path, helper, timeout=8):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        value = read_marker(path)
        if value is not None:
            return value
        if helper.poll() is not None:
            # 未登记 descendant 可能仍持有 stderr，不能在进入 finally 前等它 EOF。
            raise AssertionError('Synthetic reflection helper exited before its marker; exit=' + str(helper.returncode))
        time.sleep(0.025)
    raise AssertionError('Synthetic process marker was not published before the test deadline')


def cleanup_steps(actions):
    failures = []
    for action in actions:
        try:
            action()
        except BaseException as error:
            failures.append(error)
    if len(failures) == 1:
        raise failures[0]
    if failures:
        raise BaseExceptionGroup('Synthetic fixture cleanup failed', failures)


def cleanup_temporary(value, folder):
    resolved = folder.resolve()
    if not resolved.is_relative_to(HERE) or not resolved.name.startswith('.desktop-launcher-test-'):
        raise AssertionError('Refusing recursive cleanup outside the owned workspace fixture')
    value.cleanup()


def stop_helper(helper):
    if helper.poll() is not None:
        return
    failure = None
    try:
        helper.terminate()
    except OSError as error:
        failure = error
    try:
        helper.wait(timeout=3)
    except subprocess.TimeoutExpired:
        if failure is not None:
            raise failure
        helper.kill()
        helper.wait(timeout=3)


class OwnedProcess:
    """只持有经合成 exe 路径核对的进程句柄，清理不依赖可复用的 PID。"""
    def __init__(self, identity, executable):
        self.kernel = ctypes.WinDLL('kernel32', use_last_error=True)
        self.kernel.OpenProcess.argtypes = [wintypes.DWORD, wintypes.BOOL, wintypes.DWORD]
        self.kernel.OpenProcess.restype = wintypes.HANDLE
        self.kernel.WaitForSingleObject.argtypes = [wintypes.HANDLE, wintypes.DWORD]
        self.kernel.WaitForSingleObject.restype = wintypes.DWORD
        self.kernel.QueryFullProcessImageNameW.argtypes = [wintypes.HANDLE, wintypes.DWORD, wintypes.LPWSTR, ctypes.POINTER(wintypes.DWORD)]
        self.kernel.QueryFullProcessImageNameW.restype = wintypes.BOOL
        self.kernel.TerminateProcess.argtypes = [wintypes.HANDLE, wintypes.UINT]
        self.kernel.TerminateProcess.restype = wintypes.BOOL
        self.kernel.CloseHandle.argtypes = [wintypes.HANDLE]
        self.kernel.CloseHandle.restype = wintypes.BOOL
        self.handle = self.kernel.OpenProcess(0x101001, False, identity)
        if not self.handle:
            raise ctypes.WinError(ctypes.get_last_error())
        try:
            buffer = ctypes.create_unicode_buffer(32768)
            length = wintypes.DWORD(len(buffer))
            if not self.kernel.QueryFullProcessImageNameW(self.handle, 0, buffer, ctypes.byref(length)):
                raise ctypes.WinError(ctypes.get_last_error())
            if os.path.normcase(str(Path(buffer.value).resolve())) != os.path.normcase(str(executable.resolve())):
                raise AssertionError('Marker PID does not identify the owned synthetic executable')
        except BaseException:
            self.kernel.CloseHandle(self.handle)
            self.handle = None
            raise

    def exited(self, timeout=0):
        result = self.kernel.WaitForSingleObject(self.handle, int(timeout * 1000))
        if result == 0:
            return True
        if result == 258:
            return False
        raise ctypes.WinError(ctypes.get_last_error())

    def close(self):
        if self.handle is None:
            return
        def stop():
            if not self.exited():
                terminated = self.kernel.TerminateProcess(self.handle, 7)
                error_code = ctypes.get_last_error() if not terminated else 0
                # SetEvent 已让进程自然退出；Terminate 可能先报拒绝、句柄随后才变为 signaled。
                if not self.exited(3):
                    if not terminated:
                        raise ctypes.WinError(error_code)
                    raise AssertionError('Owned synthetic process did not exit during cleanup')
        def release():
            if not self.kernel.CloseHandle(self.handle):
                raise ctypes.WinError(ctypes.get_last_error())
        try:
            cleanup_steps((stop, release))
        finally:
            self.handle = None


class CleanupSignal:
    """随机测试事件仅用于 finally 清理，断言期间不触发，不能替代被测 Job。"""
    def __init__(self):
        self.kernel = ctypes.WinDLL('kernel32', use_last_error=True)
        self.kernel.CreateEventW.argtypes = [ctypes.c_void_p, wintypes.BOOL, wintypes.BOOL, wintypes.LPCWSTR]
        self.kernel.CreateEventW.restype = wintypes.HANDLE
        self.kernel.SetEvent.argtypes = [wintypes.HANDLE]
        self.kernel.SetEvent.restype = wintypes.BOOL
        self.kernel.CloseHandle.argtypes = [wintypes.HANDLE]
        self.kernel.CloseHandle.restype = wintypes.BOOL
        self.name = 'Local\\YiaSyntheticLauncherCleanup-' + secrets.token_hex(24)
        self.handle = self.kernel.CreateEventW(None, True, False, self.name)
        if not self.handle:
            raise ctypes.WinError(ctypes.get_last_error())
        if ctypes.get_last_error() == 183:
            self.kernel.CloseHandle(self.handle)
            self.handle = None
            raise AssertionError('Refusing to use an existing named event')

    def signal(self):
        if not self.kernel.SetEvent(self.handle):
            raise ctypes.WinError(ctypes.get_last_error())

    def close(self):
        if self.handle is not None:
            try:
                if not self.kernel.CloseHandle(self.handle):
                    raise ctypes.WinError(ctypes.get_last_error())
            finally:
                self.handle = None


@unittest.skipUnless(os.name == 'nt', 'Windows native launcher verification')
class DesktopLauncherTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        if LAUNCHER is None or not LAUNCHER.is_absolute() or not LAUNCHER.is_file() or LAUNCHER.suffix.lower() != '.exe':
            raise AssertionError('--launcher must name the absolute prepared DesktopProxyLauncher.exe')
        cls.original_bytes = LAUNCHER.read_bytes()
        cls.original_hash = hashlib.sha256(cls.original_bytes).hexdigest()
        cls.temporary, cls.folder = temporary()
        try:
            compiler = compiler_path()
            cls.fake = compile_fixture(compiler, cls.folder, 'synthetic CLI 中文 spaced', FAKE_CLI_SOURCE)
            cls.invoker = compile_fixture(compiler, cls.folder, 'synthetic reflection helper', REFLECTION_SOURCE)
            # 只读原产物，副本与测试 launcher.json 全部在自己的临时目录。
            cls.launcher = cls.folder / 'DesktopProxyLauncher.exe'
            cls.launcher.write_bytes(cls.original_bytes)
            inspected = subprocess.run([str(cls.invoker), '--inspect', str(cls.launcher)], cwd=cls.folder,
                                       stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=10, creationflags=HIDDEN)
            if inspected.returncode != 0 or inspected.stdout.strip() != b'validated-prepared-launcher':
                raise AssertionError('The supplied artifact is not the expected prepared native launcher')
            proxy = cls.folder / 'unused-proxy.py'
            proxy.write_text('raise SystemExit(98)\n', encoding='utf-8')
            registry = cls.folder / 'unused-test-registry'
            registry.mkdir()
            config = {'python': str(Path(sys.executable).resolve()), 'real_codex': str(cls.fake),
                      'proxy_script': str(proxy), 'registry_dir': str(registry)}
            (cls.folder / 'launcher.json').write_text(json.dumps(config, ensure_ascii=False), encoding='utf-8')
        except BaseException:
            cls.temporary.cleanup()
            raise

    @classmethod
    def tearDownClass(cls):
        try:
            if hashlib.sha256(LAUNCHER.read_bytes()).hexdigest() != cls.original_hash:
                raise AssertionError('The prepared launcher artifact changed during the read-only test')
        finally:
            resolved = cls.folder.resolve()
            if not resolved.is_relative_to(HERE) or not resolved.name.startswith('.desktop-launcher-test-'):
                raise AssertionError('Refusing recursive cleanup outside the owned workspace fixture')
            cls.temporary.cleanup()

    def echo(self, executable, arguments, payload):
        process = subprocess.Popen([str(executable), *arguments], cwd=self.folder, stdin=subprocess.PIPE,
                                   stdout=subprocess.PIPE, stderr=subprocess.PIPE, creationflags=HIDDEN)
        try:
            output, error = process.communicate(payload, timeout=10)
        except subprocess.TimeoutExpired:
            process.kill()
            process.communicate()
            raise AssertionError('Synthetic echo process timed out') from None
        return process.returncode, output, error

    def test_argv_stdin_stdout_stderr_and_ordinary_exit_are_preserved(self):
        payload = bytes(range(256)) * 3 + '中文输入\n'.encode('utf-8')
        matrix = [
            ['exec', '--fixture-exit=0', '', '中文 空格', 'one two', '\t', 'plain'],
            ['--version', '--fixture-exit=23', '"quoted"', 'a\\"b', 'tail\\', 'tail\\\\'],
            ['exec', '--fixture-exit=37', 'C:\\synthetic path\\中文\\', '\\\\server\\synthetic share\\',
             '"', '\\', '\\\\', 'two\\\\\\"quotes', 'line\nbreak'],
        ]
        for arguments in matrix:
            with self.subTest(arguments=arguments):
                direct = self.echo(self.fake, arguments, payload)
                wrapped = self.echo(self.launcher, arguments, payload)
                self.assertEqual(wrapped, direct)
                header, raw = wrapped[1].split(b'\n', 1)
                self.assertEqual(json.loads(header)['argv'], arguments)
                self.assertEqual(raw, payload)
                self.assertEqual(wrapped[2], b'synthetic stderr\n\x00\xff')

    def lifetime(self, own_lifetime):
        value, folder = temporary()
        helper = None
        handles = []
        stop = None
        try:
            stop = CleanupSignal()
            helper = subprocess.Popen([str(self.invoker), str(self.launcher), str(self.fake),
                                       'true' if own_lifetime else 'false', str(folder), stop.name], cwd=folder,
                                      stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                      creationflags=HIDDEN)
            primary = wait_marker(folder / 'child.json', helper)
            handles.append(OwnedProcess(primary['pid'], self.fake))
            descendant = wait_marker(folder / 'descendant.json', helper)
            self.assertEqual(descendant['parent_pid'], primary['pid'])
            handles.append(OwnedProcess(descendant['pid'], self.fake))
            self.assertFalse(helper.stdin.closed)
            self.assertIsNone(helper.poll())
            helper.terminate()
            helper.wait(timeout=3)
            # Python 仍持有同一个 stdin 写端；这里必须测 Job，不能靠 EOF。
            self.assertFalse(helper.stdin.closed)
            if own_lifetime:
                self.assertTrue(handles[0].exited(3), 'Proxy child survived its synthetic launcher')
                self.assertTrue(handles[1].exited(3), 'Proxy descendant inherited or escaped the closing Job')
            else:
                self.assertFalse(handles[0].exited(0.25), 'Ordinary CLI incorrectly received proxy lifetime rules')
                self.assertFalse(handles[1].exited(0.25), 'Ordinary CLI descendant was incorrectly terminated')
        finally:
            # 断言已经完成或失败才发退出信号；未登记 descendant 也会退出。
            # 关闭 stdin 同样只在断言后发生，不能掩盖 Job 缺陷。
            actions = []
            if stop is not None:
                actions.append(stop.signal)
            if helper is not None and helper.stdin is not None and not helper.stdin.closed:
                actions.append(helper.stdin.close)
            for handle in reversed(handles):
                actions.append(handle.close)
            if helper is not None:
                actions.append(lambda: stop_helper(helper))
                for stream in (helper.stdin, helper.stdout, helper.stderr):
                    if stream is not None:
                        actions.append(stream.close)
            if stop is not None:
                actions.append(stop.close)
            actions.append(lambda: cleanup_temporary(value, folder))
            # 任一退出、CloseHandle、流或目录失败都不得跳过其余清理；最后保留全部错误。
            cleanup_steps(actions)

    def test_proxy_job_closes_child_and_descendant_even_with_stdin_held_open(self):
        self.lifetime(True)

    def test_ordinary_cli_does_not_inherit_proxy_only_job_lifetime(self):
        self.lifetime(False)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(allow_abbrev=False)
    parser.add_argument('--launcher', required=True, type=Path)
    parser.add_argument('--csc', type=Path)
    options, remaining = parser.parse_known_args()
    LAUNCHER, COMPILER = options.launcher, options.csc
    unittest.main(argv=[sys.argv[0], *remaining])
