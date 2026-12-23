-- +goose Up
-- Full-text and partial-word search. The search documents live in their own table, kept current by
-- triggers, so every writer (the app, the v1 data migration) maintains them without knowing they
-- exist, and the entity tables carry no extra column that every SELECT * would drag along.
--
-- The 'simple' configuration does not stem or drop stop words: Alur text is mixed Indonesian and
-- English, and a stemmer for one language would mangle the other. Partial words are handled by
-- prefix queries (the app asks for "depl:*") and by trigram indexes on titles.
--
-- Long text is cut before it is indexed: a tsvector cannot exceed 1 MiB, and a page may hold 1 MiB
-- of text, so an uncut document could make saving a page fail.

CREATE TABLE search_documents (
    kind         text NOT NULL CHECK (kind IN ('project', 'work_item', 'page')),
    id           uuid NOT NULL,
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    doc          tsvector NOT NULL,
    PRIMARY KEY (kind, id)
);
-- One index for every kind. Per-kind partial indexes were tried and the planner never chose them over
-- the primary key; the kind and workspace are applied as filters on the (few) rows the index returns.
CREATE INDEX search_documents_doc_idx ON search_documents USING gin (doc);
-- Searches always name a workspace. This keeps the text match to that workspace's documents when the
-- planner prefers it to the GIN index, as it does for unfinished words (prefix matches cost more).
CREATE INDEX search_documents_workspace_idx ON search_documents (workspace_id, kind);

-- The trigram operator class is looked up where the extension lives. On a fresh database that is
-- public. When v1 was restored first, its pg_trgm came along and sits in the schema that is now
-- called legacy, and CREATE EXTENSION would be skipped: use whichever schema has it.
-- +goose StatementBegin
DO $$
DECLARE
    ext_schema text;
BEGIN
    SELECT n.nspname INTO ext_schema
    FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace
    WHERE e.extname = 'pg_trgm';
    IF ext_schema IS NULL THEN
        CREATE EXTENSION pg_trgm SCHEMA public;
        ext_schema := 'public';
    END IF;
    EXECUTE format('CREATE INDEX projects_name_trgm_idx ON projects USING gin (name %I.gin_trgm_ops)', ext_schema);
    EXECUTE format('CREATE INDEX work_items_title_trgm_idx ON work_items USING gin (title %I.gin_trgm_ops)', ext_schema);
    EXECUTE format('CREATE INDEX pages_title_trgm_idx ON pages USING gin (title %I.gin_trgm_ops)', ext_schema);
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION search_index_project() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        DELETE FROM search_documents WHERE kind = 'project' AND id = OLD.id;
        RETURN OLD;
    END IF;
    INSERT INTO search_documents (kind, id, workspace_id, doc)
    VALUES ('project', NEW.id, NEW.workspace_id,
            setweight(to_tsvector('simple', NEW.identifier), 'A')
         || setweight(to_tsvector('simple', NEW.name), 'A')
         || setweight(to_tsvector('simple', left(NEW.description, 20000)), 'C'))
    ON CONFLICT (kind, id) DO UPDATE SET doc = EXCLUDED.doc, workspace_id = EXCLUDED.workspace_id;
    RETURN NEW;
END $$;

CREATE FUNCTION search_index_work_item() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        DELETE FROM search_documents WHERE kind = 'work_item' AND id = OLD.id;
        RETURN OLD;
    END IF;
    INSERT INTO search_documents (kind, id, workspace_id, doc)
    VALUES ('work_item', NEW.id, NEW.workspace_id,
            setweight(to_tsvector('simple', NEW.title), 'A')
         || setweight(to_tsvector('simple', left(NEW.description, 100000)), 'B'))
    ON CONFLICT (kind, id) DO UPDATE SET doc = EXCLUDED.doc, workspace_id = EXCLUDED.workspace_id;
    RETURN NEW;
END $$;

CREATE FUNCTION search_index_page() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        DELETE FROM search_documents WHERE kind = 'page' AND id = OLD.id;
        RETURN OLD;
    END IF;
    INSERT INTO search_documents (kind, id, workspace_id, doc)
    VALUES ('page', NEW.id, NEW.workspace_id,
            setweight(to_tsvector('simple', NEW.title), 'A')
         || setweight(to_tsvector('simple', left(NEW.content, 200000)), 'B'))
    ON CONFLICT (kind, id) DO UPDATE SET doc = EXCLUDED.doc, workspace_id = EXCLUDED.workspace_id;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- An update re-indexes only when the indexed text changed, not on every state or date change.
CREATE TRIGGER projects_search_ins AFTER INSERT ON projects FOR EACH ROW EXECUTE FUNCTION search_index_project();
CREATE TRIGGER projects_search_upd AFTER UPDATE ON projects FOR EACH ROW
    WHEN (OLD.identifier IS DISTINCT FROM NEW.identifier OR OLD.name IS DISTINCT FROM NEW.name OR OLD.description IS DISTINCT FROM NEW.description)
    EXECUTE FUNCTION search_index_project();
CREATE TRIGGER projects_search_del AFTER DELETE ON projects FOR EACH ROW EXECUTE FUNCTION search_index_project();

CREATE TRIGGER work_items_search_ins AFTER INSERT ON work_items FOR EACH ROW EXECUTE FUNCTION search_index_work_item();
CREATE TRIGGER work_items_search_upd AFTER UPDATE ON work_items FOR EACH ROW
    WHEN (OLD.title IS DISTINCT FROM NEW.title OR OLD.description IS DISTINCT FROM NEW.description)
    EXECUTE FUNCTION search_index_work_item();
CREATE TRIGGER work_items_search_del AFTER DELETE ON work_items FOR EACH ROW EXECUTE FUNCTION search_index_work_item();

CREATE TRIGGER pages_search_ins AFTER INSERT ON pages FOR EACH ROW EXECUTE FUNCTION search_index_page();
CREATE TRIGGER pages_search_upd AFTER UPDATE ON pages FOR EACH ROW
    WHEN (OLD.title IS DISTINCT FROM NEW.title OR OLD.content IS DISTINCT FROM NEW.content)
    EXECUTE FUNCTION search_index_page();
CREATE TRIGGER pages_search_del AFTER DELETE ON pages FOR EACH ROW EXECUTE FUNCTION search_index_page();

-- Rows that exist before this migration (the v1 data migration runs after it, and its inserts fire the
-- triggers, but a database that already holds data needs the backfill).
INSERT INTO search_documents (kind, id, workspace_id, doc)
SELECT 'project', id, workspace_id,
       setweight(to_tsvector('simple', identifier), 'A') || setweight(to_tsvector('simple', name), 'A')
    || setweight(to_tsvector('simple', left(description, 20000)), 'C')
FROM projects;
INSERT INTO search_documents (kind, id, workspace_id, doc)
SELECT 'work_item', id, workspace_id,
       setweight(to_tsvector('simple', title), 'A') || setweight(to_tsvector('simple', left(description, 100000)), 'B')
FROM work_items;
INSERT INTO search_documents (kind, id, workspace_id, doc)
SELECT 'page', id, workspace_id,
       setweight(to_tsvector('simple', title), 'A') || setweight(to_tsvector('simple', left(content, 200000)), 'B')
FROM pages;

-- +goose Down
DROP TRIGGER pages_search_del ON pages;
DROP TRIGGER pages_search_upd ON pages;
DROP TRIGGER pages_search_ins ON pages;
DROP TRIGGER work_items_search_del ON work_items;
DROP TRIGGER work_items_search_upd ON work_items;
DROP TRIGGER work_items_search_ins ON work_items;
DROP TRIGGER projects_search_del ON projects;
DROP TRIGGER projects_search_upd ON projects;
DROP TRIGGER projects_search_ins ON projects;
DROP FUNCTION search_index_page();
DROP FUNCTION search_index_work_item();
DROP FUNCTION search_index_project();
DROP INDEX search_documents_workspace_idx, search_documents_doc_idx;
DROP INDEX pages_title_trgm_idx, work_items_title_trgm_idx, projects_name_trgm_idx;
DROP TABLE search_documents;
