BEGIN;

CREATE TABLE media_events (
    id BIGSERIAL PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    media_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('upload', 'delete')),
    size BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL DEFAULT current_timestamp
);

CREATE INDEX media_events_user_created_idx ON media_events (user_id, created_at);

-- past deletions weren't recorded, so only existing uploads can be backfilled
INSERT INTO media_events (user_id, media_id, kind, size, created_at)
SELECT user_id, id, 'upload', COALESCE(size, 0), COALESCE(date, current_timestamp)
FROM media
WHERE user_id IS NOT NULL;

CREATE FUNCTION log_media_event() RETURNS trigger AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.user_id IS NULL THEN
            RETURN NEW;
        END IF;

        INSERT INTO media_events (user_id, media_id, kind, size)
        VALUES (NEW.user_id, NEW.id, 'upload', COALESCE(NEW.size, 0));
        RETURN NEW;
    END IF;

    IF OLD.user_id IS NULL THEN
        RETURN OLD;
    END IF;

    -- skip if the owner is going away too (cascade), the event would violate the users fk
    INSERT INTO media_events (user_id, media_id, kind, size)
    SELECT OLD.user_id, OLD.id, 'delete', COALESCE(OLD.size, 0)
    WHERE EXISTS (SELECT 1 FROM users WHERE id = OLD.user_id);
    RETURN OLD;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER media_log_event
AFTER INSERT OR DELETE ON media
FOR EACH ROW
EXECUTE FUNCTION log_media_event();

COMMIT;
