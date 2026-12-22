-- The text SearchTasks looks for words in, kept with the row rather than
-- computed for every task at every search: the lowercased title and
-- description, an HTML description's tags replaced by spaces and its
-- entities (store.HTMLEntities, &amp; last) decoded. A generated column,
-- so every writer, older pods' included, keeps it current without naming
-- it. Its trigram index needs pg_trgm, which the schema owner may not be
-- allowed to create: Store.Migrate adds the index (tasks_search_trgm)
-- after the migrations, once the extension is there.
--
-- Adding a stored column rewrites the table under an exclusive lock, so
-- the migration gives up rather than queue behind readers and writers;
-- the next start retries it.
SET LOCAL lock_timeout = '500ms';
ALTER TABLE tasks ADD COLUMN search_text text GENERATED ALWAYS AS (
    lower(title || ' ' || CASE WHEN description_format = 'html'
        THEN replace(replace(replace(replace(replace(replace(
            regexp_replace(coalesce(description, ''), '<[^>]*>', ' ', 'g'),
            '&nbsp;', ' '), '&lt;', '<'), '&gt;', '>'), '&quot;', '"'), '&#39;', ''''), '&amp;', '&')
        ELSE coalesce(description, '') END)
) STORED;
