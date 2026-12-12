//! 双向无感剪贴板文本同步（电脑 <-> 手机）。
//! 在 WebDAV 远端维护极简的 `live_text.json`，实现手机复制电脑粘贴、电脑复制手机粘贴。

use std::sync::atomic::{AtomicI64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use anyhow::Context;
use chrono::Utc;
use clipboard_rs::{Clipboard, ClipboardContext};
use serde::{Deserialize, Serialize};
use tauri::{AppHandle, Emitter, Listener, Manager};
use tokio::sync::Notify;

use crate::clipboard::{WritebackGuard, CLIPBOARD_UPDATED_EVENT};
use crate::core::{AppError, Result};
use crate::db::items::{content_hash, find_item_by_content_hash, upsert_item};
use crate::db::models::{ClipboardItem, ClipboardKind, Platform};
use crate::settings::SettingsStore;
use crate::webdav::client::WebDavClient;
use crate::webdav::sync::normalize_dir;

pub const LIVE_TEXT_FILENAME: &str = "live_text.json";
const LIVE_PUSH_RETRY_DELAYS: [Duration; 2] = [Duration::from_millis(500), Duration::from_secs(2)];

/// 实时剪贴板数据传输载荷。
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct LiveClipboardPayload {
    pub text: String,
    pub device: String,
    pub timestamp: i64,
}

#[derive(Debug, Clone)]
struct DesktopCopyEvent {
    item_id: String,
    event_id: String,
    timestamp: i64,
}

/// 仅接收来自系统监听器的文本事件，排除恢复、回写和 UI 刷新。
fn parse_desktop_copy_event(payload: &str) -> Option<DesktopCopyEvent> {
    let payload: serde_json::Value = serde_json::from_str(payload).ok()?;
    let item_id = payload.get("id").and_then(serde_json::Value::as_str)?;
    if payload.get("kind").and_then(serde_json::Value::as_str) != Some("text") {
        return None;
    }
    let event_id = payload
        .get("eventId")
        .and_then(serde_json::Value::as_str)
        .filter(|value| !value.is_empty())?;
    let timestamp = payload
        .get("eventTimestamp")
        .and_then(serde_json::Value::as_i64)
        .unwrap_or_else(|| Utc::now().timestamp_millis());

    Some(DesktopCopyEvent {
        item_id: item_id.to_owned(),
        event_id: event_id.to_owned(),
        timestamp,
    })
}

/// 启动双向实时无感剪贴板同步服务。
pub fn spawn_live_sync(app: AppHandle) {
    let last_seen_remote_ts = Arc::new(AtomicI64::new(0));
    let last_local_copy_ts = Arc::new(AtomicI64::new(0));

    let push_notify = Arc::new(Notify::new());
    let push_pending = Arc::new(Mutex::new(None::<DesktopCopyEvent>));

    // 只接受 watcher 为真实 OS 复制生成的 eventId。手动刷新、恢复和远程写回事件没有该字段。
    {
        let notify = push_notify.clone();
        let pending = push_pending.clone();
        let local_copy_ts = last_local_copy_ts.clone();
        let app_handle = app.clone();
        app.listen(CLIPBOARD_UPDATED_EVENT, move |event| {
            if !is_live_sync_enabled(&app_handle) {
                return;
            }

            let Some(copy_event) = parse_desktop_copy_event(event.payload()) else {
                return;
            };
            if let Ok(mut slot) = pending.lock() {
                if copy_event.timestamp
                    < local_copy_ts.fetch_max(copy_event.timestamp, Ordering::AcqRel)
                {
                    return;
                }
                *slot = Some(copy_event);
            }
            notify.notify_one();
        });
    }

    // 电脑推送后台防抖任务（500ms 快速响应）。按事件 id 查行，保证 A -> B -> A 不会被“最新 created_at”误选成 B。
    {
        let app = app.clone();
        let notify = push_notify.clone();
        let pending = push_pending.clone();
        let local_copy_ts = last_local_copy_ts.clone();
        tauri::async_runtime::spawn(async move {
            let mut pushed_event = String::new();
            loop {
                notify.notified().await;
                tokio::time::sleep(Duration::from_millis(500)).await;
                let Some(copy_event) = pending.lock().ok().and_then(|mut slot| slot.take()) else {
                    continue;
                };

                if !is_live_sync_enabled(&app) {
                    continue;
                }
                if pushed_event == copy_event.event_id {
                    continue;
                }

                match push_desktop_live_text(&app, &copy_event, &local_copy_ts).await {
                    Ok(()) => pushed_event = copy_event.event_id,
                    Err(err) => {
                        log::debug!("webdav live text push skipped or failed: {err}");
                    }
                }
            }
        });
    }

    // 远端轮询拉取任务：定期检查 WebDAV 上是否有来自手机（HarmonyOS）的新文本。
    {
        let app = app.clone();
        let last_seen_ts = last_seen_remote_ts.clone();
        let local_copy_ts = last_local_copy_ts.clone();
        tauri::async_runtime::spawn(async move {
            let mut interval = tokio::time::interval(Duration::from_millis(2500));
            interval.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Skip);
            interval.tick().await;

            loop {
                interval.tick().await;

                if !is_live_sync_enabled(&app) {
                    continue;
                }

                if let Err(err) = pull_remote_live_text(&app, &last_seen_ts, &local_copy_ts).await {
                    log::trace!("webdav live text pull check: {err}");
                }
            }
        });
    }

    log::info!("webdav: live clipboard bidirectional synchronization spawned");
}

/// 检查 WebDAV 配置是否开启且具备连接参数。
fn is_live_sync_enabled(app: &AppHandle) -> bool {
    let settings = match app.try_state::<SettingsStore>() {
        Some(s) => s.snapshot(),
        None => return false,
    };
    let webdav = &settings.webdav;
    webdav.enabled && !webdav.endpoint.trim().is_empty() && webdav.sync_text
}

/// 电脑端将指定真实复制事件的纯文本上传至 `live_text.json`。
async fn push_desktop_live_text(
    app: &AppHandle,
    copy_event: &DesktopCopyEvent,
    newest: &AtomicI64,
) -> Result<()> {
    let settings = match app.try_state::<SettingsStore>() {
        Some(s) => s.snapshot(),
        None => return Ok(()),
    };
    let webdav = &settings.webdav;
    let pool = app.state::<crate::db::DatabaseState>().pool().await;

    let row: Option<(String, Option<String>, Option<String>)> = sqlx::query_as(
        "SELECT content, sub_kind, search_text FROM clipboard_items WHERE id = ? AND kind = 'text'",
    )
    .bind(&copy_event.item_id)
    .fetch_optional(&pool)
    .await
    .context("failed to load copied text for live sync")?;

    let Some((content, sub_kind, search_text)) = row else {
        return Ok(());
    };
    let plain_content = match sub_kind.as_deref() {
        Some("html") | Some("rtf") => search_text
            .filter(|text| !text.trim().is_empty())
            .unwrap_or(content),
        _ => content,
    };
    if plain_content.trim().is_empty() {
        return Ok(());
    }

    let client = WebDavClient::new(&webdav.endpoint, &webdav.username, &webdav.password)?;
    let remote_dir = normalize_dir(&webdav.remote_dir);
    let remote_file_path = format!("{remote_dir}/{LIVE_TEXT_FILENAME}");
    let payload = LiveClipboardPayload {
        text: plain_content,
        device: "desktop".to_owned(),
        timestamp: copy_event.timestamp,
    };
    let json_bytes =
        serde_json::to_vec(&payload).context("failed to serialize live clipboard payload")?;

    let mut last_error = None;
    for (attempt, delay) in std::iter::once(None)
        .chain(LIVE_PUSH_RETRY_DELAYS.iter().copied().map(Some))
        .enumerate()
    {
        if let Some(delay) = delay {
            tokio::time::sleep(delay).await;
        }
        if !is_live_sync_enabled(app) || newest.load(Ordering::Acquire) > payload.timestamp {
            return Ok(());
        }
        // 探测和写入都可能因断网失败。新复制出现后不再重发旧值。
        match remote_payload_is_newer(&client, &remote_file_path, payload.timestamp).await {
            Ok(true) => return Ok(()),
            Ok(false) => {}
            Err(err) => {
                last_error = Some(err);
                continue;
            }
        }
        if !is_live_sync_enabled(app) || newest.load(Ordering::Acquire) > payload.timestamp {
            return Ok(());
        }
        match client
            .put(&remote_file_path, json_bytes.clone(), "application/json")
            .await
        {
            Ok(()) => {
                log::info!(
                    "webdav: live clipboard text pushed from desktop to WebDAV (attempt {})",
                    attempt + 1
                );
                return Ok(());
            }
            Err(err) => last_error = Some(err),
        }
    }

    Err(last_error.expect("live sync push attempts must produce a result"))
}

/// 重试前检查远端已有的较新复制，防止故障恢复后倒序覆盖。
async fn remote_payload_is_newer(
    client: &WebDavClient,
    remote_file_path: &str,
    local_timestamp: i64,
) -> Result<bool> {
    let Some(bytes) = client.get(remote_file_path).await? else {
        return Ok(false);
    };
    let Ok(payload) = serde_json::from_slice::<LiveClipboardPayload>(&bytes) else {
        return Ok(false);
    };
    Ok(payload.timestamp >= local_timestamp)
}

/// 从 WebDAV 拉取手机文本，并在剪贴板写入和历史入库都成功后确认时间戳。
async fn pull_remote_live_text(
    app: &AppHandle,
    last_seen_ts: &Arc<AtomicI64>,
    last_local_copy_ts: &Arc<AtomicI64>,
) -> Result<()> {
    let settings = match app.try_state::<SettingsStore>() {
        Some(s) => s.snapshot(),
        None => return Ok(()),
    };
    let webdav = &settings.webdav;
    let client = WebDavClient::new(&webdav.endpoint, &webdav.username, &webdav.password)?;
    let remote_dir = normalize_dir(&webdav.remote_dir);
    let remote_file_path = format!("{remote_dir}/{LIVE_TEXT_FILENAME}");
    let Some(bytes) = client.get(&remote_file_path).await? else {
        return Ok(());
    };
    let payload: LiveClipboardPayload =
        serde_json::from_slice(&bytes).context("failed to parse live clipboard payload")?;

    if !is_live_sync_enabled(app) || payload.device != "harmony" || payload.text.trim().is_empty() {
        return Ok(());
    }
    if payload.timestamp <= last_seen_ts.load(Ordering::Acquire)
        || payload.timestamp <= last_local_copy_ts.load(Ordering::Acquire)
    {
        return Ok(());
    }

    let text_hash = content_hash(ClipboardKind::Text, &payload.text);
    let clipboard = ClipboardContext::new().map_err(|err| AppError::Clipboard(err.to_string()))?;
    if let Some(guard) = app.try_state::<Arc<WritebackGuard>>() {
        guard.suppress(text_hash.clone());
    }
    clipboard
        .set_text(payload.text.clone())
        .map_err(|err| AppError::Clipboard(err.to_string()))?;

    let pool = app.state::<crate::db::DatabaseState>().pool().await;
    if find_item_by_content_hash(&pool, &text_hash)
        .await?
        .is_none()
    {
        let now = Utc::now();
        let item = ClipboardItem {
            id: uuid::Uuid::new_v4().to_string(),
            kind: ClipboardKind::Text,
            sub_kind: None,
            group_id: None,
            source_app_id: None,
            content: payload.text.clone(),
            content_hash: text_hash,
            search_text: Some(payload.text.clone()),
            summary: Some(payload.text.chars().take(256).collect()),
            file_types: None,
            size: Some(payload.text.len() as i64),
            width: None,
            height: None,
            use_count: 1,
            is_favorite: false,
            is_pinned: false,
            is_sensitive: false,
            #[cfg(target_os = "windows")]
            platform: Platform::Windows,
            #[cfg(target_os = "macos")]
            platform: Platform::Macos,
            note: Some("来自 HarmonyOS 鸿蒙手机".to_owned()),
            created_at: now,
            updated_at: now,
            source_app_name: None,
            source_app_icon_file: None,
            source_app_icon_path: None,
            image_thumbnail_path: None,
            file_entries: None,
            files_preview_kind: None,
            available_actions: Vec::new(),
            display_created_at: String::new(),
            color_preview: None,
        };
        upsert_item(&pool, &item).await?;
    }

    last_seen_ts.store(payload.timestamp, Ordering::Release);
    let _ = app.emit(CLIPBOARD_UPDATED_EVENT, serde_json::json!({ "live": true }));
    log::info!(
        "webdav: live clipboard text from HarmonyOS applied to desktop (len: {})",
        payload.text.len()
    );
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn live_payload_keeps_legacy_wire_shape() {
        let payload = LiveClipboardPayload {
            text: "hello".to_owned(),
            device: "harmony".to_owned(),
            timestamp: 123,
        };
        let value: serde_json::Value = serde_json::to_value(payload).expect("serialize payload");
        assert_eq!(value.as_object().expect("object").len(), 3);
        assert_eq!(value["device"], "harmony");
    }

    #[test]
    fn event_filter_requires_real_copy_identity() {
        assert!(parse_desktop_copy_event(r#"{"live":true}"#).is_none());
        assert!(
            parse_desktop_copy_event(r#"{"id":"item-a","kind":"image","eventId":"copy-a"}"#)
                .is_none()
        );

        let copy = parse_desktop_copy_event(
            r#"{"id":"item-a","kind":"text","eventId":"copy-a","eventTimestamp":123}"#,
        )
        .expect("real copy event");
        assert_eq!(copy.item_id, "item-a");
        assert_eq!(copy.event_id, "copy-a");
        assert_eq!(copy.timestamp, 123);
    }

    #[test]
    fn repeated_content_uses_distinct_copy_event_ids() {
        let events = [
            r#"{"id":"item-a","kind":"text","eventId":"copy-a1","eventTimestamp":1}"#,
            r#"{"id":"item-b","kind":"text","eventId":"copy-b","eventTimestamp":2}"#,
            r#"{"id":"item-a","kind":"text","eventId":"copy-a2","eventTimestamp":3}"#,
        ];
        let parsed = events
            .iter()
            .map(|payload| parse_desktop_copy_event(payload).expect("copy event"))
            .collect::<Vec<_>>();
        assert_eq!(parsed[0].item_id, parsed[2].item_id);
        assert_ne!(parsed[0].event_id, parsed[2].event_id);
    }
}
