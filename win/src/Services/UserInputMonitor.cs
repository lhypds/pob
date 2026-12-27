// Tells the core when the person at the machine uses it.
//
// Every Pob instance on a machine clicks with its one pointer and types into
// its one focus, and so does the person sitting at it. They come first: the
// core stops a macro that is operating the machine when they take it back, and
// no instance starts operating until they have left it alone for a while
// (`user_idle` in settings.json). This is where that starts — a `user.input`
// notification for input Pob did not synthesise. The Windows counterpart of
// macos/Sources/Services/UserInputMonitor.swift.
//
// What counts is a press: a mouse button, a key, a turn of the wheel. Moving
// the pointer does not — a nudged mouse is not someone taking the machine
// back, and the press that follows a move that was meant is on its way.
//
// The presses come from low-level hooks, which see input whatever window it is
// meant for. They also see what SendInput puts in — this instance's clicks and
// any other's — and Windows marks those as injected, which is the whole of how
// a person is told from a program.
using System.Diagnostics;
using System.Runtime.InteropServices;

namespace Pob.Services;

internal static class UserInputMonitor
{
    private const int WH_KEYBOARD_LL = 13;
    private const int WH_MOUSE_LL = 14;

    private const int WM_QUIT = 0x0012;
    private const int WM_KEYDOWN = 0x0100;
    private const int WM_SYSKEYDOWN = 0x0104;
    private const int WM_LBUTTONDOWN = 0x0201;
    private const int WM_RBUTTONDOWN = 0x0204;
    private const int WM_MBUTTONDOWN = 0x0207;
    private const int WM_MOUSEWHEEL = 0x020A;
    private const int WM_XBUTTONDOWN = 0x020B;
    private const int WM_MOUSEHWHEEL = 0x020E;

    // LLMHF_INJECTED and LLKHF_INJECTED: the event was put in by a program.
    private const uint MouseInjected = 0x01;
    private const uint KeyInjected = 0x10;

    // As often as the core is told. It writes a time down and compares it
    // against seconds, so this only has to be well inside that.
    private const long ReportEveryMs = 250;

    [StructLayout(LayoutKind.Sequential)]
    private struct MSLLHOOKSTRUCT
    {
        public int X;
        public int Y;
        public uint MouseData;
        public uint Flags;
        public uint Time;
        public UIntPtr ExtraInfo;
    }

    [StructLayout(LayoutKind.Sequential)]
    private struct KBDLLHOOKSTRUCT
    {
        public uint VkCode;
        public uint ScanCode;
        public uint Flags;
        public uint Time;
        public UIntPtr ExtraInfo;
    }

    [StructLayout(LayoutKind.Sequential)]
    private struct MSG
    {
        public IntPtr Hwnd;
        public uint Message;
        public UIntPtr WParam;
        public IntPtr LParam;
        public uint Time;
        public int X;
        public int Y;
    }

    private delegate IntPtr HookProc(int code, IntPtr wParam, IntPtr lParam);

    [DllImport("user32.dll", SetLastError = true)]
    private static extern IntPtr SetWindowsHookEx(int idHook, HookProc lpfn, IntPtr hMod, uint dwThreadId);

    [DllImport("user32.dll")]
    [return: MarshalAs(UnmanagedType.Bool)]
    private static extern bool UnhookWindowsHookEx(IntPtr hhk);

    [DllImport("user32.dll")]
    private static extern IntPtr CallNextHookEx(IntPtr hhk, int nCode, IntPtr wParam, IntPtr lParam);

    [DllImport("user32.dll")]
    private static extern int GetMessage(out MSG lpMsg, IntPtr hWnd, uint wMsgFilterMin, uint wMsgFilterMax);

    [DllImport("user32.dll")]
    [return: MarshalAs(UnmanagedType.Bool)]
    private static extern bool PostThreadMessage(uint idThread, int msg, UIntPtr wParam, IntPtr lParam);

    [DllImport("kernel32.dll")]
    private static extern uint GetCurrentThreadId();

    [DllImport("kernel32.dll", CharSet = CharSet.Unicode)]
    private static extern IntPtr GetModuleHandle(string? lpModuleName);

    // Held for as long as the hooks are in: the system calls through these,
    // and a delegate nothing refers to is collected from under it.
    private static readonly HookProc MouseProc = OnMouse;
    private static readonly HookProc KeyProc = OnKey;

    private static Thread? _thread;
    private static uint _threadId;
    private static long _lastReport = -ReportEveryMs;
    private static readonly Stopwatch Clock = Stopwatch.StartNew();

    public static void Start()
    {
        if (_thread != null) return;
        // A thread of their own. A low-level hook is called on the thread that
        // installed it, in the path of every click and keystroke on the
        // machine, and Windows drops a hook that keeps it waiting: on the UI
        // thread, one slow layout would cost the whole machine its mouse for a
        // moment and Pob its hook for good.
        _thread = new Thread(Run) { IsBackground = true, Name = "UserInputMonitor" };
        _thread.Start();
    }

    public static void Stop()
    {
        if (_thread == null) return;
        if (_threadId != 0) PostThreadMessage(_threadId, WM_QUIT, UIntPtr.Zero, IntPtr.Zero);
        _thread = null;
    }

    private static void Run()
    {
        _threadId = GetCurrentThreadId();
        IntPtr module = GetModuleHandle(null);
        IntPtr mouse = SetWindowsHookEx(WH_MOUSE_LL, MouseProc, module, 0);
        IntPtr keys = SetWindowsHookEx(WH_KEYBOARD_LL, KeyProc, module, 0);
        if (mouse == IntPtr.Zero || keys == IntPtr.Zero)
        {
            AppLogger.Error("UserInput: no input hook — a macro will not stop when the mouse or keyboard is used");
        }
        // The hooks are called from inside this loop; it has nothing else to do.
        while (GetMessage(out _, IntPtr.Zero, 0, 0) > 0) { }
        if (mouse != IntPtr.Zero) UnhookWindowsHookEx(mouse);
        if (keys != IntPtr.Zero) UnhookWindowsHookEx(keys);
    }

    private static IntPtr OnMouse(int code, IntPtr wParam, IntPtr lParam)
    {
        if (code >= 0)
        {
            int message = wParam.ToInt32();
            bool press = message is WM_LBUTTONDOWN or WM_RBUTTONDOWN or WM_MBUTTONDOWN
                or WM_XBUTTONDOWN or WM_MOUSEWHEEL or WM_MOUSEHWHEEL;
            if (press && (Marshal.PtrToStructure<MSLLHOOKSTRUCT>(lParam).Flags & MouseInjected) == 0) Report();
        }
        return CallNextHookEx(IntPtr.Zero, code, wParam, lParam);
    }

    private static IntPtr OnKey(int code, IntPtr wParam, IntPtr lParam)
    {
        if (code >= 0)
        {
            int message = wParam.ToInt32();
            bool press = message is WM_KEYDOWN or WM_SYSKEYDOWN;
            if (press && (Marshal.PtrToStructure<KBDLLHOOKSTRUCT>(lParam).Flags & KeyInjected) == 0) Report();
        }
        return CallNextHookEx(IntPtr.Zero, code, wParam, lParam);
    }

    private static void Report()
    {
        long now = Clock.ElapsedMilliseconds;
        if (now - _lastReport < ReportEveryMs) return;
        _lastReport = now;
        // Off the hook's thread: the write to the core is a pipe, and the hook
        // has to be back before the system loses patience with it.
        ThreadPool.QueueUserWorkItem(_ => CoreBridge.UserInput());
    }
}
