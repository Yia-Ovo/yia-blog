using System;
using System.Collections.Generic;
using System.ComponentModel;
using System.IO;
using System.Runtime.InteropServices;
using System.Security.Cryptography;
using System.Text;
using System.Web.Script.Serialization;

// DesktopProxyLauncher 仅把真实桌面的 app-server 交给 stdio 代理，其余调用保留原 CLI。
internal static class DesktopProxyLauncher
{
    private const string DesktopPackageFamily = "OpenAI.Codex_2p2nqsd0c76g0";
    private const uint ProcessQueryLimitedInformation = 0x1000;
    private const uint Synchronize = 0x00100000;
    private const uint ExtendedStartupInfoPresent = 0x00080000;
    private const uint CreateNoWindow = 0x08000000;
    private const uint CreateSuspended = 0x00000004;
    private const uint JobObjectLimitKillOnJobClose = 0x00002000;
    private const uint StartfUseStdHandles = 0x00000100;
    private const uint StartfUseShowWindow = 0x00000001;
    private const uint DuplicateSameAccess = 2;
    private const uint WaitObject0 = 0;
    private const uint WaitTimeout = 258;
    private const uint Infinite = 0xffffffff;
    private static readonly IntPtr InvalidHandle = new IntPtr(-1);

    private sealed class LauncherFailure : Exception
    {
        internal readonly int ExitCode;
        internal LauncherFailure(string message, int exitCode) : base(message) { ExitCode = exitCode; }
    }

    private sealed class Settings
    {
        internal string Python;
        internal string RealCodex;
        internal string ProxyScript;
        internal string RegistryDirectory;
    }

    [STAThread]
    private static int Main(string[] args)
    {
        try
        {
            string launcherPath = GetImagePath(GetCurrentProcess());
            Settings settings = ReadSettings(launcherPath);
            uint desktopPid = 0;
            bool useProxy = IsAppServerCommand(args) && TryGetDesktopParent(out desktopPid);
            List<string> childArguments = new List<string>();
            string executable = settings.RealCodex;
            if (useProxy)
            {
                executable = settings.Python;
                childArguments.Add("-B");
                childArguments.Add(settings.ProxyScript);
                childArguments.Add("--real-codex");
                childArguments.Add(settings.RealCodex);
                childArguments.Add("--desktop-app-pid");
                childArguments.Add(desktopPid.ToString(System.Globalization.CultureInfo.InvariantCulture));
                childArguments.Add("--registry-dir");
                childArguments.Add(settings.RegistryDirectory);
                childArguments.Add("--");
            }
            childArguments.AddRange(args);
            return RunWithInheritedStdio(executable, childArguments, !useProxy, useProxy);
        }
        catch (LauncherFailure failure)
        {
            WriteFailure(failure.Message);
            return failure.ExitCode;
        }
        catch
        {
            // 错误不包含 argv、配置内容或配对信息。
            WriteFailure("The configured executable could not be started.");
            return 70;
        }
    }

    private static Settings ReadSettings(string launcherPath)
    {
        string configPath = Path.Combine(Path.GetDirectoryName(launcherPath), "launcher.json");
        if (!File.Exists(configPath) || new FileInfo(configPath).Length > 65536)
            throw new LauncherFailure("A valid launcher.json is required beside the launcher.", 78);
        Dictionary<string, object> config;
        try
        {
            config = new JavaScriptSerializer().Deserialize<Dictionary<string, object>>(File.ReadAllText(configPath, Encoding.UTF8));
        }
        catch { throw new LauncherFailure("launcher.json is not valid JSON.", 78); }
        if (config == null) throw new LauncherFailure("launcher.json must contain an object.", 78);
        Settings settings = new Settings();
        settings.Python = RequireFile(config, "python", ".exe");
        settings.RealCodex = RequireFile(config, "real_codex", ".exe");
        settings.ProxyScript = RequireFile(config, "proxy_script", ".py");
        settings.RegistryDirectory = RequirePath(config, "registry_dir");
        if (!Directory.Exists(settings.RegistryDirectory))
            throw new LauncherFailure("The configured registry directory is missing.", 78);
        string currentFile = GetCanonicalFilePath(launcherPath);
        if (String.Equals(currentFile, GetCanonicalFilePath(settings.RealCodex), StringComparison.OrdinalIgnoreCase)
            || String.Equals(currentFile, GetCanonicalFilePath(settings.Python), StringComparison.OrdinalIgnoreCase)
            || IsSameExecutable(launcherPath, settings.RealCodex)
            || IsSameExecutable(launcherPath, settings.Python)
            || String.Equals(GetCanonicalFilePath(settings.Python), GetCanonicalFilePath(settings.RealCodex), StringComparison.OrdinalIgnoreCase))
            throw new LauncherFailure("The configured executables would recurse.", 78);
        return settings;
    }

    private static bool IsSameExecutable(string currentPath, string candidatePath)
    {
        // 相同长度时比较内容，同时拒绝 launcher 的硬链接或改名副本。
        if (new FileInfo(currentPath).Length != new FileInfo(candidatePath).Length) return false;
        using (SHA256 algorithm = SHA256.Create())
        using (FileStream current = File.OpenRead(currentPath))
        using (FileStream candidate = File.OpenRead(candidatePath))
        {
            byte[] left = algorithm.ComputeHash(current);
            byte[] right = algorithm.ComputeHash(candidate);
            for (int index = 0; index < left.Length; index++) if (left[index] != right[index]) return false;
            return true;
        }
    }

    private static string RequirePath(Dictionary<string, object> config, string key)
    {
        object raw;
        if (!config.TryGetValue(key, out raw) || !(raw is string) || String.IsNullOrWhiteSpace((string)raw))
            throw new LauncherFailure("launcher.json is missing a required absolute path.", 78);
        string value = (string)raw;
        bool absolute = value.StartsWith("\\\\", StringComparison.Ordinal)
            || (value.Length >= 3 && Char.IsLetter(value[0]) && value[1] == ':' && (value[2] == '\\' || value[2] == '/'));
        if (!absolute || value.IndexOf('\0') >= 0)
            throw new LauncherFailure("launcher.json requires absolute paths.", 78);
        return Path.GetFullPath(value);
    }

    private static string RequireFile(Dictionary<string, object> config, string key, string extension)
    {
        string value = RequirePath(config, key);
        if (!File.Exists(value) || !String.Equals(Path.GetExtension(value), extension, StringComparison.OrdinalIgnoreCase))
            throw new LauncherFailure("A configured executable or proxy file is missing or has an invalid type.", 78);
        return value;
    }

    private static string GetCanonicalFilePath(string path)
    {
        IntPtr file = CreateFile(path, 0, 7, IntPtr.Zero, 3, 0, IntPtr.Zero);
        if (file == InvalidHandle) throw new LauncherFailure("A configured file cannot be opened.", 78);
        try
        {
            StringBuilder result = new StringBuilder(32768);
            uint length = GetFinalPathNameByHandle(file, result, (uint)result.Capacity, 0);
            if (length == 0 || length >= result.Capacity)
                throw new LauncherFailure("A configured file cannot be resolved.", 78);
            return result.ToString();
        }
        finally { CloseHandle(file); }
    }

    private static bool IsAppServerCommand(string[] args)
    {
        // 只跳过 CLI 的已知全局选项，exec 的正文或未知选项不作为桌面入口。
        for (int index = 0; index < args.Length; index++)
        {
            string value = args[index];
            if (value == "app-server") return true;
            if (value == "--" || value == "--help" || value == "-h" || value == "--version" || value == "-V") return false;
            if (value == "-c" || value == "--config" || value == "--enable" || value == "--disable")
            {
                if (++index >= args.Length) return false;
                continue;
            }
            if (value.StartsWith("--config=", StringComparison.Ordinal)
                || value.StartsWith("--enable=", StringComparison.Ordinal)
                || value.StartsWith("--disable=", StringComparison.Ordinal)
                || (value.StartsWith("-c", StringComparison.Ordinal) && value.Length > 2)) continue;
            return false;
        }
        return false;
    }

    private static bool TryGetDesktopParent(out uint desktopPid)
    {
        desktopPid = 0;
        ProcessBasicInformation basic;
        int returnedLength;
        if (NtQueryInformationProcess(GetCurrentProcess(), 0, out basic, Marshal.SizeOf(typeof(ProcessBasicInformation)), out returnedLength) != 0)
            return false;
        ulong candidate = basic.InheritedFromUniqueProcessId.ToUInt64();
        if (candidate == 0 || candidate > UInt32.MaxValue) return false;
        IntPtr parent = OpenProcess(ProcessQueryLimitedInformation | Synchronize, false, (uint)candidate);
        if (parent == IntPtr.Zero) return false;
        try
        {
            if (WaitForSingleObject(parent, 0) != WaitTimeout) return false;
            uint familyLength = 0;
            if (GetPackageFamilyName(parent, ref familyLength, null) != 122 || familyLength > 1024) return false;
            StringBuilder family = new StringBuilder((int)familyLength);
            if (GetPackageFamilyName(parent, ref familyLength, family) != 0
                || !String.Equals(family.ToString(), DesktopPackageFamily, StringComparison.Ordinal)) return false;
            string windowsApps = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles), "WindowsApps") + Path.DirectorySeparatorChar;
            string parentPath = GetImagePath(parent);
            if (!parentPath.StartsWith(windowsApps, StringComparison.OrdinalIgnoreCase)) return false;
            string[] components = parentPath.Substring(windowsApps.Length).Split(Path.DirectorySeparatorChar);
            if (components.Length != 3 || !components[0].StartsWith("OpenAI.Codex_", StringComparison.Ordinal)
                || !components[0].EndsWith("_x64__2p2nqsd0c76g0", StringComparison.Ordinal)
                || !String.Equals(components[1], "app", StringComparison.OrdinalIgnoreCase)
                || !String.Equals(components[2], "ChatGPT.exe", StringComparison.OrdinalIgnoreCase)) return false;
            ulong parentCreated, currentCreated, discarded1, discarded2, discarded3;
            if (!GetProcessTimes(parent, out parentCreated, out discarded1, out discarded2, out discarded3)
                || !GetProcessTimes(GetCurrentProcess(), out currentCreated, out discarded1, out discarded2, out discarded3)
                || parentCreated > currentCreated) return false;
            desktopPid = (uint)candidate;
            return true;
        }
        catch { return false; }
        finally { CloseHandle(parent); }
    }

    private static string GetImagePath(IntPtr process)
    {
        StringBuilder result = new StringBuilder(32768);
        uint length = (uint)result.Capacity;
        if (!QueryFullProcessImageName(process, 0, result, ref length))
            throw new LauncherFailure("The process executable cannot be resolved.", 70);
        return Path.GetFullPath(result.ToString());
    }

    private static string QuoteArgument(string value)
    {
        // Windows 的反斜杠仅在引号前加倍，末尾反斜杠保留其原始数量。
        StringBuilder result = new StringBuilder();
        result.Append('"');
        int slashes = 0;
        foreach (char character in value)
        {
            if (character == '\\') { slashes++; continue; }
            if (character == '"') result.Append('\\', checked(slashes * 2 + 1));
            else result.Append('\\', slashes);
            slashes = 0;
            result.Append(character);
        }
        result.Append('\\', checked(slashes * 2));
        result.Append('"');
        return result.ToString();
    }

    private static int RunWithInheritedStdio(string executable, IList<string> arguments, bool allowExistingConsole, bool ownChildLifetime)
    {
        StringBuilder command = new StringBuilder(QuoteArgument(executable));
        foreach (string argument in arguments) { command.Append(' '); command.Append(QuoteArgument(argument)); }
        if (command.Length >= 32767) throw new LauncherFailure("The command line exceeds the Windows limit.", 78);
        IntPtr[] handles = new IntPtr[3];
        IntPtr attributeList = IntPtr.Zero;
        IntPtr handleList = IntPtr.Zero;
        bool attributesInitialized = false;
        IntPtr childJob = IntPtr.Zero;
        bool childAssignedToJob = false;
        ProcessInformation child = new ProcessInformation();
        try
        {
            // 直接继承三个字节流，不把 JSON-RPC 转成文本，也不继承其它句柄。
            handles[0] = DuplicateStandardHandle(-10, true);
            handles[1] = DuplicateStandardHandle(-11, false);
            handles[2] = DuplicateStandardHandle(-12, false);
            bool hasConsole = GetConsoleWindow() != IntPtr.Zero;
            uint mode;
            if (allowExistingConsole && !hasConsole
                && (GetConsoleMode(handles[0], out mode) || GetConsoleMode(handles[1], out mode)))
                hasConsole = AttachConsole(UInt32.MaxValue);
            IntPtr size = IntPtr.Zero;
            InitializeProcThreadAttributeList(IntPtr.Zero, 1, 0, ref size);
            if (size == IntPtr.Zero) throw new Win32Exception();
            attributeList = Marshal.AllocHGlobal(size);
            if (!InitializeProcThreadAttributeList(attributeList, 1, 0, ref size)) throw new Win32Exception();
            attributesInitialized = true;
            handleList = Marshal.AllocHGlobal(IntPtr.Size * handles.Length);
            Marshal.Copy(handles, 0, handleList, handles.Length);
            if (!UpdateProcThreadAttribute(attributeList, 0, new IntPtr(0x00020002), handleList, new IntPtr(IntPtr.Size * handles.Length), IntPtr.Zero, IntPtr.Zero))
                throw new Win32Exception();
            StartupInfoEx startup = new StartupInfoEx();
            startup.StartupInfo.cb = Marshal.SizeOf(typeof(StartupInfoEx));
            startup.StartupInfo.dwFlags = StartfUseStdHandles | StartfUseShowWindow;
            startup.StartupInfo.hStdInput = handles[0];
            startup.StartupInfo.hStdOutput = handles[1];
            startup.StartupInfo.hStdError = handles[2];
            startup.AttributeList = attributeList;
            uint flags = ExtendedStartupInfoPresent | (hasConsole ? 0 : CreateNoWindow);
            if (ownChildLifetime)
            {
                // Job 只管理代理及其子进程寿命，不使用 breakaway 或改变既有 sandbox 约束。
                childJob = CreateJobObject(IntPtr.Zero, null);
                if (childJob == IntPtr.Zero) throw new Win32Exception();
                ExtendedJobLimitInformation limits = new ExtendedJobLimitInformation();
                limits.BasicLimitInformation.LimitFlags = JobObjectLimitKillOnJobClose;
                if (!SetInformationJobObject(childJob, 9, ref limits, (uint)Marshal.SizeOf(typeof(ExtendedJobLimitInformation))))
                    throw new Win32Exception();
                flags |= CreateSuspended;
            }
            // 环境与工作目录使用父进程原值，不注入或放宽 Codex 权限选项。
            if (!CreateProcess(executable, command, IntPtr.Zero, IntPtr.Zero, true, flags, IntPtr.Zero, null, ref startup, out child))
                throw new Win32Exception();
            if (ownChildLifetime)
            {
                // 暂停创建后先归属 Job，launcher 被终止时不会留下仍持有 writer 的代理。
                if (!AssignProcessToJobObject(childJob, child.Process)) throw new Win32Exception();
                childAssignedToJob = true;
                if (ResumeThread(child.Thread) == UInt32.MaxValue) throw new Win32Exception();
            }
            CloseHandle(child.Thread);
            child.Thread = IntPtr.Zero;
            foreach (IntPtr handle in handles) CloseHandle(handle);
            Array.Clear(handles, 0, handles.Length);
            if (WaitForSingleObject(child.Process, Infinite) != WaitObject0) throw new Win32Exception();
            uint exitCode;
            if (!GetExitCodeProcess(child.Process, out exitCode)) throw new Win32Exception();
            return unchecked((int)exitCode);
        }
        finally
        {
            if (ownChildLifetime && child.Process != IntPtr.Zero && !childAssignedToJob)
                TerminateProcess(child.Process, 70);
            if (childJob != IntPtr.Zero) CloseHandle(childJob);
            if (child.Thread != IntPtr.Zero) CloseHandle(child.Thread);
            if (child.Process != IntPtr.Zero) CloseHandle(child.Process);
            if (attributeList != IntPtr.Zero) { if (attributesInitialized) DeleteProcThreadAttributeList(attributeList); Marshal.FreeHGlobal(attributeList); }
            if (handleList != IntPtr.Zero) Marshal.FreeHGlobal(handleList);
            foreach (IntPtr handle in handles) if (handle != IntPtr.Zero && handle != InvalidHandle) CloseHandle(handle);
        }
    }

    private static IntPtr DuplicateStandardHandle(int standardHandle, bool input)
    {
        IntPtr original = GetStdHandle(standardHandle);
        IntPtr duplicate;
        if (original != IntPtr.Zero && original != InvalidHandle
            && DuplicateHandle(GetCurrentProcess(), original, GetCurrentProcess(), out duplicate, 0, true, DuplicateSameAccess)) return duplicate;
        // 没有重定向的句柄对应 NUL，不申请新的控制台窗口。
        SecurityAttributes attributes = new SecurityAttributes();
        attributes.Length = Marshal.SizeOf(typeof(SecurityAttributes));
        attributes.InheritHandle = true;
        duplicate = CreateInheritableFile("NUL", input ? 0x80000000u : 0x40000000u, 3, ref attributes, 3, 0, IntPtr.Zero);
        if (duplicate == InvalidHandle) throw new Win32Exception();
        return duplicate;
    }

    private static void WriteFailure(string message)
    {
        try { Console.Error.WriteLine("Codex desktop launcher: " + message); }
        catch { }
    }

    [StructLayout(LayoutKind.Sequential)] private struct ProcessBasicInformation
    { internal IntPtr Reserved1, PebBaseAddress, Reserved2a, Reserved2b; internal UIntPtr UniqueProcessId, InheritedFromUniqueProcessId; }
    [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)] private struct StartupInfo
    {
        internal int cb; internal string lpReserved, lpDesktop, lpTitle;
        internal uint dwX, dwY, dwXSize, dwYSize, dwXCountChars, dwYCountChars, dwFillAttribute, dwFlags;
        internal ushort wShowWindow, cbReserved2; internal IntPtr lpReserved2, hStdInput, hStdOutput, hStdError;
    }
    [StructLayout(LayoutKind.Sequential)] private struct StartupInfoEx { internal StartupInfo StartupInfo; internal IntPtr AttributeList; }
    [StructLayout(LayoutKind.Sequential)] private struct ProcessInformation { internal IntPtr Process, Thread; internal uint ProcessId, ThreadId; }
    [StructLayout(LayoutKind.Sequential)] private struct SecurityAttributes { internal int Length; internal IntPtr SecurityDescriptor; [MarshalAs(UnmanagedType.Bool)] internal bool InheritHandle; }
    [StructLayout(LayoutKind.Sequential)] private struct BasicJobLimitInformation
    {
        internal long PerProcessUserTimeLimit, PerJobUserTimeLimit;
        internal uint LimitFlags;
        internal UIntPtr MinimumWorkingSetSize, MaximumWorkingSetSize;
        internal uint ActiveProcessLimit;
        internal UIntPtr Affinity;
        internal uint PriorityClass, SchedulingClass;
    }
    [StructLayout(LayoutKind.Sequential)] private struct IoCounters
    { internal ulong ReadOperationCount, WriteOperationCount, OtherOperationCount, ReadTransferCount, WriteTransferCount, OtherTransferCount; }
    [StructLayout(LayoutKind.Sequential)] private struct ExtendedJobLimitInformation
    {
        internal BasicJobLimitInformation BasicLimitInformation;
        internal IoCounters IoInfo;
        internal UIntPtr ProcessMemoryLimit, JobMemoryLimit, PeakProcessMemoryUsed, PeakJobMemoryUsed;
    }

    [DllImport("ntdll.dll")] private static extern int NtQueryInformationProcess(IntPtr process, int informationClass, out ProcessBasicInformation information, int length, out int returnedLength);
    [DllImport("kernel32.dll")] private static extern IntPtr GetCurrentProcess();
    [DllImport("kernel32.dll", SetLastError = true)] private static extern IntPtr OpenProcess(uint access, [MarshalAs(UnmanagedType.Bool)] bool inherit, uint processId);
    [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)] [return: MarshalAs(UnmanagedType.Bool)] private static extern bool QueryFullProcessImageName(IntPtr process, uint flags, StringBuilder path, ref uint length);
    [DllImport("kernel32.dll", CharSet = CharSet.Unicode)] private static extern int GetPackageFamilyName(IntPtr process, ref uint length, StringBuilder name);
    [DllImport("kernel32.dll", SetLastError = true)] [return: MarshalAs(UnmanagedType.Bool)] private static extern bool GetProcessTimes(IntPtr process, out ulong created, out ulong exited, out ulong kernel, out ulong user);
    [DllImport("kernel32.dll", SetLastError = true)] private static extern uint WaitForSingleObject(IntPtr handle, uint milliseconds);
    [DllImport("kernel32.dll", SetLastError = true)] [return: MarshalAs(UnmanagedType.Bool)] private static extern bool GetExitCodeProcess(IntPtr process, out uint code);
    [DllImport("kernel32.dll")] private static extern IntPtr GetStdHandle(int standardHandle);
    [DllImport("kernel32.dll", SetLastError = true)] [return: MarshalAs(UnmanagedType.Bool)] private static extern bool DuplicateHandle(IntPtr sourceProcess, IntPtr source, IntPtr targetProcess, out IntPtr target, uint access, [MarshalAs(UnmanagedType.Bool)] bool inherit, uint options);
    [DllImport("kernel32.dll", EntryPoint = "CreateFileW", CharSet = CharSet.Unicode, SetLastError = true)] private static extern IntPtr CreateFile(string name, uint access, uint share, IntPtr attributes, uint disposition, uint flags, IntPtr template);
    [DllImport("kernel32.dll", EntryPoint = "CreateFileW", CharSet = CharSet.Unicode, SetLastError = true)] private static extern IntPtr CreateInheritableFile(string name, uint access, uint share, ref SecurityAttributes attributes, uint disposition, uint flags, IntPtr template);
    [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)] private static extern uint GetFinalPathNameByHandle(IntPtr file, StringBuilder path, uint length, uint flags);
    [DllImport("kernel32.dll", SetLastError = true)] [return: MarshalAs(UnmanagedType.Bool)] private static extern bool InitializeProcThreadAttributeList(IntPtr list, int count, uint flags, ref IntPtr size);
    [DllImport("kernel32.dll", SetLastError = true)] [return: MarshalAs(UnmanagedType.Bool)] private static extern bool UpdateProcThreadAttribute(IntPtr list, uint flags, IntPtr attribute, IntPtr value, IntPtr size, IntPtr previousValue, IntPtr returnSize);
    [DllImport("kernel32.dll")] private static extern void DeleteProcThreadAttributeList(IntPtr list);
    [DllImport("kernel32.dll", EntryPoint = "CreateProcessW", CharSet = CharSet.Unicode, SetLastError = true)] [return: MarshalAs(UnmanagedType.Bool)] private static extern bool CreateProcess(string application, StringBuilder command, IntPtr processAttributes, IntPtr threadAttributes, [MarshalAs(UnmanagedType.Bool)] bool inherit, uint flags, IntPtr environment, string directory, ref StartupInfoEx startup, out ProcessInformation process);
    [DllImport("kernel32.dll", SetLastError = true)] [return: MarshalAs(UnmanagedType.Bool)] private static extern bool CloseHandle(IntPtr handle);
    [DllImport("kernel32.dll")] private static extern IntPtr GetConsoleWindow();
    [DllImport("kernel32.dll", SetLastError = true)] [return: MarshalAs(UnmanagedType.Bool)] private static extern bool GetConsoleMode(IntPtr console, out uint mode);
    [DllImport("kernel32.dll", SetLastError = true)] [return: MarshalAs(UnmanagedType.Bool)] private static extern bool AttachConsole(uint processId);
    [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)] private static extern IntPtr CreateJobObject(IntPtr attributes, string name);
    [DllImport("kernel32.dll", SetLastError = true)] [return: MarshalAs(UnmanagedType.Bool)] private static extern bool SetInformationJobObject(IntPtr job, int informationClass, ref ExtendedJobLimitInformation information, uint length);
    [DllImport("kernel32.dll", SetLastError = true)] [return: MarshalAs(UnmanagedType.Bool)] private static extern bool AssignProcessToJobObject(IntPtr job, IntPtr process);
    [DllImport("kernel32.dll", SetLastError = true)] private static extern uint ResumeThread(IntPtr thread);
    [DllImport("kernel32.dll", SetLastError = true)] [return: MarshalAs(UnmanagedType.Bool)] private static extern bool TerminateProcess(IntPtr process, uint exitCode);
}
