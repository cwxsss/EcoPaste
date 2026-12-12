//! Windows 窗口管理：剪贴板窗口默认不可聚焦，输入控件编辑期间临时恢复可聚焦。

use std::sync::Mutex;

use tauri::AppHandle;
use windows::Win32::Foundation::HWND;
use windows::Win32::UI::WindowsAndMessaging::{GetForegroundWindow, IsWindow, SetForegroundWindow};

use super::{get_window, CLIPBOARD_WINDOW_LABEL};
use crate::core::Result;
use crate::{keyboard, mouse, uia::FocusCapture};

static PRE_EDIT: Mutex<Option<PasteTarget>> = Mutex::new(None);

/// 窗口和控件一起移交给本次粘贴，后续失焦、隐藏不会误清除它。
pub struct PasteTarget {
    target: isize,
    clipboard: isize,
    element: Option<FocusCapture>,
}

impl PasteTarget {
    /// 用户已切到其他应用时，不再激活旧目标。
    fn may_restore(&self, foreground: isize) -> bool {
        foreground == self.clipboard || foreground == self.target
    }

    /// 先恢复目标窗口，再按需恢复浏览器等应用内的具体控件。
    fn restore(&self) -> bool {
        let target = HWND(self.target);
        let foreground = unsafe { GetForegroundWindow() };
        if !self.may_restore(foreground.0) || !unsafe { IsWindow(target).as_bool() } {
            return false;
        }
        if foreground != target && !unsafe { SetForegroundWindow(target).as_bool() } {
            return false;
        }
        if !self.in_foreground() {
            return false;
        }
        if let Some(element) = &self.element {
            element.restore(self.target);
        }
        self.in_foreground()
    }

    fn in_foreground(&self) -> bool {
        unsafe { IsWindow(HWND(self.target)).as_bool() && GetForegroundWindow().0 == self.target }
    }

    /// 仅在需要恢复编辑控件时等待焦点切换，发送前再检查一次前台窗口。
    pub async fn ready_for_paste(&self) -> bool {
        if !self.restore() {
            return false;
        }
        if self.element.is_some() {
            tokio::time::sleep(std::time::Duration::from_millis(150)).await;
        }
        self.in_foreground()
    }
}

pub fn show_window(app_handle: &AppHandle, label: &str) -> Result<()> {
    let window = get_window(app_handle, label)?;
    if label == CLIPBOARD_WINDOW_LABEL {
        window
            .set_focusable(false)
            .map_err(|e| anyhow::anyhow!(e))?;
        take_pre_edit_target();
    }

    window.show().map_err(|e| anyhow::anyhow!(e))?;
    window.unminimize().map_err(|e| anyhow::anyhow!(e))?;

    if label == CLIPBOARD_WINDOW_LABEL {
        keyboard::enable_navigation_keys(app_handle);
        mouse::enable_outside_click_hide(app_handle);
    } else {
        window.set_focus().map_err(|e| anyhow::anyhow!(e))?;
    }

    Ok(())
}

pub fn set_clipboard_window_editing(app_handle: &AppHandle, editing: bool) -> Result<()> {
    let window = get_window(app_handle, CLIPBOARD_WINDOW_LABEL)?;
    let raw_hwnd = window.hwnd().map_err(|e| anyhow::anyhow!(e))?;
    let hwnd = HWND(raw_hwnd.0 as isize);

    if editing {
        remember_pre_edit_foreground(hwnd);
        keyboard::disable_navigation_keys();
        window.set_focusable(true).map_err(|e| anyhow::anyhow!(e))?;
        window.set_focus().map_err(|e| anyhow::anyhow!(e))?;

        return Ok(());
    }

    let target = take_pre_edit_target();
    window
        .set_focusable(false)
        .map_err(|e| anyhow::anyhow!(e))?;

    if window.is_visible().unwrap_or(false) {
        keyboard::enable_navigation_keys(app_handle);
        mouse::enable_outside_click_hide(app_handle);
    }

    if let Some(target) = target {
        target.restore();
    }

    Ok(())
}

pub fn hide_window(app_handle: &AppHandle, label: &str) -> Result<()> {
    let window = get_window(app_handle, label)?;
    window.hide().map_err(|e| anyhow::anyhow!(e))?;
    if label == CLIPBOARD_WINDOW_LABEL {
        if let Err(err) = window.set_focusable(false) {
            log::warn!("reset clipboard window focusable on hide failed: {err:?}");
        }
        take_pre_edit_target();
        keyboard::disable_navigation_keys();
        mouse::disable_outside_click_hide();
        crate::menu::context_window::hide(app_handle);
    }

    Ok(())
}

fn remember_pre_edit_foreground(clipboard_hwnd: HWND) {
    let mut guard = PRE_EDIT.lock().expect("pre edit foreground poisoned");
    if guard.is_some() {
        return;
    }

    let foreground = unsafe { GetForegroundWindow() };
    if foreground.0 == 0 || foreground == clipboard_hwnd {
        return;
    }
    *guard = Some(PasteTarget {
        target: foreground.0,
        clipboard: clipboard_hwnd.0,
        element: FocusCapture::remember(foreground.0),
    });
}

/// 每次编辑的焦点仅允许消费一次。
pub fn take_pre_edit_target() -> Option<PasteTarget> {
    PRE_EDIT
        .lock()
        .expect("pre edit foreground poisoned")
        .take()
}

pub fn show_taskbar_icon(app_handle: &AppHandle, visible: bool) -> Result<()> {
    let window = get_window(app_handle, CLIPBOARD_WINDOW_LABEL)?;
    window
        .set_skip_taskbar(!visible)
        .map_err(|e| anyhow::anyhow!(e))?;
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn focus_restore_only_accepts_original_or_clipboard_window() {
        let target = PasteTarget {
            target: 10,
            clipboard: 11,
            element: None,
        };
        assert!(target.may_restore(10));
        assert!(target.may_restore(11));
        assert!(!target.may_restore(12));
        assert!(!target.may_restore(0));
    }
}
