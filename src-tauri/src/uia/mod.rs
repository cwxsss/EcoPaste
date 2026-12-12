//! Windows UI Automation focus restoration for web-based input controls.
//!
//! UI Automation interfaces are COM objects and must stay on the apartment that
//! created them. The public functions below therefore only exchange plain
//! request/response messages with a dedicated MTA worker thread.

#![cfg(target_os = "windows")]

use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::mpsc::{self, Receiver, Sender};
use std::sync::OnceLock;
use std::thread;
use std::time::{Duration, Instant};
use windows::Win32::UI::WindowsAndMessaging::GetForegroundWindow;

use windows::core::{ComInterface, IUnknown};
use windows::Win32::System::Com::{
    CoCreateInstance, CoInitializeEx, CoUninitialize, CLSCTX_INPROC_SERVER, COINIT_MULTITHREADED,
};
use windows::Win32::UI::Accessibility::{CUIAutomation, IUIAutomation, IUIAutomationElement};

const REQUEST_TIMEOUT: Duration = Duration::from_millis(100);

enum Request {
    Remember(u64, isize, Sender<bool>),
    Focus(u64, isize, Instant, Sender<bool>),
    Dismiss(u64),
}

static WORKER: OnceLock<Option<Sender<Request>>> = OnceLock::new();

/// 只在第一次编辑时启动 UIA 线程。
fn worker_sender() -> Option<&'static Sender<Request>> {
    WORKER
        .get_or_init(|| {
            let (sender, receiver) = mpsc::channel();
            thread::Builder::new()
                .name("ecopaste-uia".to_string())
                .spawn(move || run_worker(receiver))
                .map(|_| sender)
                .ok()
        })
        .as_ref()
}

/// 调用方仅短暂等待，无响应时继续使用原生窗口焦点。
fn request_response(build: impl FnOnce(Sender<bool>) -> Request) -> bool {
    let Some(sender) = worker_sender() else {
        return false;
    };

    let (response_sender, response_receiver) = mpsc::channel();
    if sender.send(build(response_sender)).is_err() {
        return false;
    }

    response_receiver
        .recv_timeout(REQUEST_TIMEOUT)
        .unwrap_or(false)
}

/// 每次覆盖旧捕获，只有相同请求能恢复或释放对应的焦点。
fn run_worker(receiver: Receiver<Request>) {
    let initialized = unsafe { CoInitializeEx(None, COINIT_MULTITHREADED).is_ok() };
    if !initialized {
        log::warn!("UIA COM initialization failed on worker thread");
        return;
    }

    let automation = unsafe {
        let unknown: Option<IUnknown> =
            CoCreateInstance(&CUIAutomation, None, CLSCTX_INPROC_SERVER).ok();
        unknown.and_then(|unknown| unknown.cast::<IUIAutomation>().ok())
    };

    if automation.is_none() {
        log::warn!("UIA automation object creation failed");
    }

    let mut remembered: Option<(u64, IUIAutomationElement)> = None;
    while let Ok(request) = receiver.recv() {
        match request {
            Request::Remember(id, target, response) => {
                remembered = automation
                    .as_ref()
                    .filter(|_| unsafe { GetForegroundWindow().0 == target })
                    .and_then(|automation| unsafe { automation.GetFocusedElement().ok() })
                    .filter(|_| unsafe { GetForegroundWindow().0 == target })
                    .map(|element| (id, element));
                if response.send(remembered.is_some()).is_err() {
                    remembered = None;
                }
            }
            Request::Focus(id, target, deadline, response) => {
                let success = remembered.as_ref().is_some_and(|(saved, element)| {
                    *saved == id
                        && Instant::now() < deadline
                        && unsafe {
                            GetForegroundWindow().0 == target && element.SetFocus().is_ok()
                        }
                });
                let _ = response.send(success);
            }
            Request::Dismiss(id) => {
                if remembered.as_ref().is_some_and(|(saved, _)| *saved == id) {
                    remembered = None;
                }
            }
        }
    }

    drop(remembered);
    drop(automation);
    unsafe { CoUninitialize() };
}

/// 可随命令移动的令牌。UIA 元素始终留在创建它的 COM 线程。
pub struct FocusCapture(u64);

impl FocusCapture {
    /// 捕获前台窗口当前的输入控件，失败时仍可使用 HWND。
    pub fn remember(target: isize) -> Option<Self> {
        static NEXT: AtomicU64 = AtomicU64::new(1);
        let id = NEXT.fetch_add(1, Ordering::Relaxed);
        request_response(|reply| Request::Remember(id, target, reply)).then_some(Self(id))
    }

    /// 拒绝过期请求，避免阻塞的 UIA 操作结束后抢走新窗口焦点。
    pub fn restore(&self, target: isize) -> bool {
        let deadline = Instant::now() + REQUEST_TIMEOUT;
        request_response(|reply| Request::Focus(self.0, target, deadline, reply))
    }
}

impl Drop for FocusCapture {
    fn drop(&mut self) {
        if let Some(sender) = worker_sender() {
            let _ = sender.send(Request::Dismiss(self.0));
        }
    }
}
