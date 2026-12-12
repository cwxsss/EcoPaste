-- Keep the common clipboard list sorts in index order. The pinned flag is
-- always the first ordering key used by the list query.
CREATE INDEX IF NOT EXISTS idx_clipboard_items_list_created
    ON clipboard_items (is_pinned DESC, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_clipboard_items_list_updated
    ON clipboard_items (is_pinned DESC, updated_at DESC, created_at DESC);
