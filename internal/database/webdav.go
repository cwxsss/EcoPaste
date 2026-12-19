package database

import (
	"context"
	"fmt"
)

// ListItemsSince returns clipboard items created or updated after since.
// An empty since returns all items ordered by creation time.
func (d *DB) ListItemsSince(ctx context.Context, since string) ([]Item, error) {
	var (
		query string
		args  []any
	)
	if since == "" {
		query = "SELECT " + itemColumns + " FROM clipboard_items ORDER BY created_at ASC"
	} else {
		query = "SELECT " + itemColumns + " FROM clipboard_items WHERE created_at > ? OR updated_at > ? ORDER BY created_at ASC"
		args = []any{since, since}
	}
	rows, err := d.conn().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query clipboard items for sync: %w", err)
	}
	defer rows.Close()

	var items []Item
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, fmt.Errorf("scan clipboard item for sync: %w", err)
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read clipboard items for sync: %w", err)
	}
	return items, nil
}

// InsertOrIgnoreItem inserts a synced item when neither its ID nor content hash
// already exists. It reports whether a new row was inserted.
func (d *DB) InsertOrIgnoreItem(ctx context.Context, item *Item) (bool, error) {
	if item.ContentHash == "" {
		item.ContentHash = Hash(item.Kind, item.Content)
	}
	if item.ID == "" {
		item.ID = NewID()
	}
	if item.UseCount == 0 {
		item.UseCount = 1
	}
	const query = `INSERT OR IGNORE INTO clipboard_items
		(id, kind, sub_kind, group_id, source_app_id, content, content_hash, search_text,
		 summary, file_types, size, width, height, use_count, is_favorite, is_pinned,
		 is_sensitive, note, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	result, err := d.conn().ExecContext(ctx, query, itemArgs(item)...)
	if err != nil {
		return false, fmt.Errorf("insert synced clipboard item: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("check inserted synced clipboard item: %w", err)
	}
	return affected > 0, nil
}

// InsertOrIgnoreGroup inserts a synced group if its ID does not already exist.
func (d *DB) InsertOrIgnoreGroup(ctx context.Context, group Group) error {
	const query = `INSERT OR IGNORE INTO clipboard_groups (id, name, created_at, updated_at)
		VALUES (?, ?, ?, ?)`
	if _, err := d.conn().ExecContext(ctx, query, group.ID, group.Name, formatTime(group.CreatedAt), formatTime(group.UpdatedAt)); err != nil {
		return fmt.Errorf("insert synced clipboard group: %w", err)
	}
	return nil
}

// InsertOrIgnoreApp inserts a synced source app if its ID does not already exist.
func (d *DB) InsertOrIgnoreApp(ctx context.Context, app App) error {
	const query = `INSERT OR IGNORE INTO clipboard_apps (id, name, icon_file, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)`
	if _, err := d.conn().ExecContext(ctx, query, app.ID, app.Name, app.IconFile, formatTime(app.CreatedAt), formatTime(app.UpdatedAt)); err != nil {
		return fmt.Errorf("insert synced clipboard app: %w", err)
	}
	return nil
}
