use anyhow::Context;
use sqlx::sqlite::{SqliteConnectOptions, SqliteJournalMode, SqlitePoolOptions, SqliteSynchronous};
use sqlx::ConnectOptions;
use sqlx::SqlitePool;
use tauri::AppHandle;

use crate::core::Result;
use crate::db::db_path;

pub async fn init(app: &AppHandle) -> Result<SqlitePool> {
    let path = db_path(app)?;

    let options = SqliteConnectOptions::new()
        .filename(&path)
        .create_if_missing(true)
        .journal_mode(SqliteJournalMode::Wal)
        .synchronous(SqliteSynchronous::Normal)
        .foreign_keys(true)
        .disable_statement_logging();

    let pool = SqlitePoolOptions::new()
        .connect_with(options)
        .await
        .with_context(|| format!("failed to open sqlite database at {path:?}"))?;

    sqlx::migrate!("./migrations")
        .run(&pool)
        .await
        .context("failed to run sqlite migrations")?;

    if let Err(err) = ensure_list_indexes(&pool).await {
        log::warn!("list indexes unavailable, using existing query plan: {err}");
    }

    log::info!("sqlite pool ready at {path:?}");
    Ok(pool)
}

/// 列表加速索引是可重建的。独立执行幂等迁移，避免旧版 SQLx 拒绝未知的迁移版本。
/// 表、字段与数据迁移仍须进入主迁移序列。
pub(super) async fn ensure_list_indexes(pool: &SqlitePool) -> Result<()> {
    sqlx::raw_sql(include_str!(
        "../../migrations/indexes/0001_clipboard_list_order_indexes.sql"
    ))
    .execute(pool)
    .await
    .context("failed to create clipboard list indexes")?;
    Ok(())
}
