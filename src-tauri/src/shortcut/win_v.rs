//! Windows 专属：用低级键盘钩子接管 `Win+V`。
//!
//! `Win+V` 是 Windows 系统保留热键，`RegisterHotKey(MOD_WIN, V)`（全局快捷键插件底层）
//! 无法拦截、也无法阻止系统剪贴板历史面板弹出。因此这里装一颗 `WH_KEYBOARD_LL` 钩子，
//! 在 V 按下时若检测到 Win 键按住就吞掉该按键并 toggle 剪贴板窗口，使系统面板不再触发。
//!
//! 与 `keyboard/`（剪贴板窗口可见期间捕获导航键）不同：本钩子的生命周期由设置开关驱动，
//! 开启即常驻，与剪贴板窗口可见性无关。
//!
//! 常驻低级钩子有个隐蔽坑：回调一旦超过系统 `LowLevelHooksTimeout`（系统繁忙、休眠唤醒、
//! 内存换页时都可能发生），Windows 会**静默**摘除钩子且不给任何通知，此后 Win+V 回落到系统面板。
//! 使用线程定时器定期重装钩子，恢复系统静默摘除后的快捷键。

use std::cell::Cell;
use std::ptr::null_mut;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Mutex, OnceLock};

use tauri::AppHandle;
use winapi::shared::minwindef::{LPARAM, LRESULT, UINT, WPARAM};
use winapi::shared::windef::HHOOK;
use winapi::um::processthreadsapi::GetCurrentThreadId;
use winapi::um::winuser::{
    CallNextHookEx, GetAsyncKeyState, GetMessageW, KillTimer, PostThreadMessageW, SendInput,
    SetTimer, SetWindowsHookExW, UnhookWindowsHookEx, INPUT, INPUT_KEYBOARD, KBDLLHOOKSTRUCT,
    KEYBDINPUT, KEYEVENTF_KEYUP, MSG, VK_LWIN, VK_RWIN, WH_KEYBOARD_LL, WM_APP, WM_KEYDOWN,
    WM_KEYUP, WM_SYSKEYDOWN, WM_SYSKEYUP, WM_TIMER,
};

use crate::window::{self, CLIPBOARD_WINDOW_LABEL};

/// V 键的虚拟键码，winapi 未直接导出。
const VK_V: u32 = 0x56;
/// 注入给系统的占位键：`0xE8` 是未分配 VK（AutoHotkey 的 menu-mask key 同款），
/// 注入它无实际副作用，却能让 shell 认为 Win 按住期间有过其它输入，从而不弹开始菜单。
const VK_DUMMY: u16 = 0xE8;
/// 本模块注入按键时写入 `dwExtraInfo` 的标记，钩子据此识别并放行自己的注入。
const INJECTED_MARKER: usize = 0x4543_5056; // "ECPV"
/// 周期性重装钩子的间隔：钩子被系统静默摘除后，最多这么久恢复接管。
const REHOOK_INTERVAL_MS: u32 = 10_000;
/// 两次 V 按下间隔超过该值即视为新的一次按键，而非自动重复。
/// 系统键盘重复延迟最长 1s，留出余量；用于兜底 V 抬起丢失（锁屏/UAC 安全桌面、钩子被摘除）
/// 导致 `LAST_V_DOWN` 残留、后续 Win+V 被吞却不唤起窗口。
const V_REPEAT_GAP_MS: u32 = 1_500;

static ENABLED: AtomicBool = AtomicBool::new(false);
thread_local! {
    static LAST_V_DOWN: Cell<Option<u32>> = const { Cell::new(None) };
}
static HOOK_THREAD_ID: Mutex<Option<u32>> = Mutex::new(None);
static APP_HANDLE: OnceLock<AppHandle> = OnceLock::new();

/// 按设置开关启停 Win+V 接管钩子；幂等，可重复调用。
pub fn set_enabled(app: &AppHandle, enabled: bool) {
    if enabled {
        enable(app);
    } else {
        disable();
    }
}

fn enable(app: &AppHandle) {
    let _ = APP_HANDLE.set(app.clone());
    ENABLED.store(true, Ordering::Release);

    let mut worker = HOOK_THREAD_ID
        .lock()
        .expect("win_v hook thread id poisoned");
    if worker.is_some() {
        return;
    }
    // 预留启动槽，避免设置连续变化启动多个钩子线程。
    *worker = Some(0);
    std::thread::spawn(|| unsafe {
        let mut worker = HOOK_THREAD_ID
            .lock()
            .expect("win_v hook thread id poisoned");
        if !ENABLED.load(Ordering::Acquire) {
            *worker = None;
            return;
        }

        let timer = SetTimer(null_mut(), 0, REHOOK_INTERVAL_MS, None);
        let mut hook = rehook(null_mut());
        if timer == 0 {
            log::warn!("SetTimer for win+v rehook failed");
            if hook.is_null() {
                *worker = None;
                return;
            }
        }
        *worker = Some(GetCurrentThreadId());
        drop(worker);

        let mut msg: MSG = std::mem::zeroed();
        loop {
            let quit = GetMessageW(&mut msg, null_mut(), 0, 0) <= 0;
            if quit || !ENABLED.load(Ordering::Acquire) {
                let mut worker = HOOK_THREAD_ID
                    .lock()
                    .expect("win_v hook thread id poisoned");
                // 关闭后可能又迅速打开，复用仍在运行的线程。
                if quit || !ENABLED.load(Ordering::Acquire) {
                    if timer != 0 {
                        KillTimer(null_mut(), timer);
                    }
                    if !hook.is_null() {
                        UnhookWindowsHookEx(hook);
                    }
                    *worker = None;
                    break;
                }
            }
            if msg.message == WM_TIMER && msg.wParam == timer {
                hook = rehook(hook);
            }
        }
    });
}

fn disable() {
    ENABLED.store(false, Ordering::Release);
    let worker = HOOK_THREAD_ID
        .lock()
        .expect("win_v hook thread id poisoned");
    if let Some(tid) = *worker {
        if tid != 0 {
            unsafe {
                PostThreadMessageW(tid, WM_APP, 0, 0);
            }
        }
    }
}

/// 先装新钩子再摘旧钩子，保证切换期间不漏键；新钩子装失败时保留旧句柄等待下次重试。
///
/// 系统静默摘除钩子后旧句柄已失效，`UnhookWindowsHookEx` 返回失败属预期，无需处理。
unsafe fn rehook(old: HHOOK) -> HHOOK {
    let hook = SetWindowsHookExW(WH_KEYBOARD_LL, Some(hook_proc), null_mut(), 0);
    if hook.is_null() {
        log::warn!("reinstall win+v keyboard hook failed");
        return old;
    }

    if !old.is_null() {
        UnhookWindowsHookEx(old);
    }
    hook
}

unsafe extern "system" fn hook_proc(code: i32, wparam: WPARAM, lparam: LPARAM) -> LRESULT {
    if code < 0 || !ENABLED.load(Ordering::Relaxed) {
        return CallNextHookEx(null_mut(), code, wparam, lparam);
    }

    let kbd = &*(lparam as *const KBDLLHOOKSTRUCT);

    // 只放行自己注入的按键。不能按 LLKHF_INJECTED 一刀切：Logitech Options+、键位映射、
    // 输入法等软件会拦下物理按键再重新注入，此时用户真实按下的 Win+V 也带注入标记，
    // 一律放行会让系统剪贴板面板弹出。
    if kbd.dwExtraInfo == INJECTED_MARKER {
        return CallNextHookEx(null_mut(), code, wparam, lparam);
    }

    let vk = kbd.vkCode;
    if vk != VK_V {
        return CallNextHookEx(null_mut(), code, wparam, lparam);
    }

    let msg = wparam as UINT;

    if msg == WM_KEYDOWN || msg == WM_SYSKEYDOWN {
        let win_down = (GetAsyncKeyState(VK_LWIN) as u16) & 0x8000 != 0
            || (GetAsyncKeyState(VK_RWIN) as u16) & 0x8000 != 0;
        if !win_down {
            LAST_V_DOWN.set(None);
            return CallNextHookEx(null_mut(), code, wparam, lparam);
        }

        if is_repeat(LAST_V_DOWN.replace(Some(kbd.time)), kbd.time) {
            return 1;
        }

        suppress_start_menu();
        schedule_toggle();

        return 1;
    }

    if (msg == WM_KEYUP || msg == WM_SYSKEYUP) && LAST_V_DOWN.take().is_some() {
        // 配对吞掉 V 抬起：按下已被拦截，放行抬起会让前台应用收到孤立 KEYUP。
        return 1;
    }

    CallNextHookEx(null_mut(), code, wparam, lparam)
}

/// 以系统消息时间区分按住连发和丢失抬起后的下一次按键，兼容毫秒计数器回绕。
fn is_repeat(previous: Option<u32>, now: u32) -> bool {
    previous.is_some_and(|time| now.wrapping_sub(time) < V_REPEAT_GAP_MS)
}

/// 注入一次占位键的按下/抬起，打断「Win 单击」语义，阻止系统在 Win 抬起时弹开始菜单。
fn suppress_start_menu() {
    let mut inputs: [INPUT; 2] = unsafe { std::mem::zeroed() };

    inputs[0].type_ = INPUT_KEYBOARD;
    unsafe {
        *inputs[0].u.ki_mut() = KEYBDINPUT {
            wVk: VK_DUMMY,
            wScan: 0,
            dwFlags: 0,
            time: 0,
            dwExtraInfo: INJECTED_MARKER,
        };
    }
    inputs[1].type_ = INPUT_KEYBOARD;
    unsafe {
        *inputs[1].u.ki_mut() = KEYBDINPUT {
            wVk: VK_DUMMY,
            wScan: 0,
            dwFlags: KEYEVENTF_KEYUP,
            time: 0,
            dwExtraInfo: INJECTED_MARKER,
        };
    }

    let sent = unsafe {
        SendInput(
            inputs.len() as u32,
            inputs.as_mut_ptr(),
            std::mem::size_of::<INPUT>() as i32,
        )
    };
    if sent as usize != inputs.len() {
        log::warn!(
            "inject start-menu suppress key sent {sent}/{}",
            inputs.len()
        );
    }
}

/// 钩子线程不能直接操作窗口，回到主线程 toggle 剪贴板窗口。
fn schedule_toggle() {
    let Some(app) = APP_HANDLE.get() else {
        return;
    };

    let handle = app.clone();
    if let Err(err) = app.run_on_main_thread(move || {
        if let Err(err) = window::toggle_window(&handle, CLIPBOARD_WINDOW_LABEL) {
            log::warn!("toggle clipboard window via win+v failed: {err}");
        }
    }) {
        log::warn!("schedule win+v toggle failed: {err}");
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn long_gap_recovers_missing_key_up() {
        assert!(!is_repeat(None, 0));
        assert!(is_repeat(Some(10), 1010));
        assert!(!is_repeat(Some(10), 10 + V_REPEAT_GAP_MS));
    }

    #[test]
    fn repeat_handles_tick_wraparound() {
        assert!(is_repeat(Some(u32::MAX - 5), 10));
        assert!(!is_repeat(Some(u32::MAX - 5), 2000));
    }
}
