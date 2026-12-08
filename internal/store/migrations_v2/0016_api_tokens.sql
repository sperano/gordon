-- API tokens (nextgen Gordon M6.3): what a native client (the SwiftUI
-- app, the TUI) authenticates with on the web mode's token listener,
-- minted by the owner in the web app through the forward-auth listener.
--
-- Only the token's SHA-256 digest is stored (token_hash); the token
-- itself is shown once and never written anywhere. A token belongs to the
-- owner who minted it (owner, the forward auth's username), always
-- expires, and once revoked stays revoked (the trigger below). Live
-- tokens' names (neither revoked nor expired) are unique per owner, so a
-- retried mint whose answer was lost is refused rather than leaving a
-- second, unseen token. A partial index cannot read now(), so the mint
-- checks it under an advisory lock (store.MintAPIToken); the index below
-- serves that check.
-- last_used_at moves at most once per the web mode's resolution, not on
-- every request.
CREATE TABLE api_tokens (
    id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner        text        NOT NULL CHECK (owner <> ''),
    name         text        NOT NULL CHECK (name <> '' AND octet_length(name) <= 100),
    token_hash   bytea       NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    last_used_at timestamptz,
    revoked_at   timestamptz,
    CHECK (expires_at > created_at)
);

CREATE INDEX api_tokens_unrevoked_name ON api_tokens (owner, name) WHERE revoked_at IS NULL;
CREATE INDEX api_tokens_owner ON api_tokens (owner, created_at DESC, id DESC);

-- A revocation is final: no update may clear or move revoked_at once set.
CREATE FUNCTION api_tokens_keep_revoked() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.revoked_at IS NOT NULL AND NEW.revoked_at IS DISTINCT FROM OLD.revoked_at THEN
        RAISE EXCEPTION 'api token % is revoked', OLD.id USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END
$$;

CREATE TRIGGER api_tokens_keep_revoked BEFORE UPDATE ON api_tokens
    FOR EACH ROW EXECUTE FUNCTION api_tokens_keep_revoked();
